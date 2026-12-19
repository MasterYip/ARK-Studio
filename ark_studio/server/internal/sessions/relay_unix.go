// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package sessions

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"arkstudio/go/internal/platform/cgroup"
	"arkstudio/go/internal/platform/procx"
)

type relayLaunchOpts struct {
	Spec         cgroup.Spec
	LinuxAccount string
	OwnerTag     string
}

// relaySupported: relays run by default on Linux; ARK_SESSION_RELAY=0
// turns them off, =1 turns them on elsewhere (macOS).
func relaySupported() bool {
	switch os.Getenv("ARK_SESSION_RELAY") {
	case "0":
		return false
	case "1":
		return true
	}
	return runtime.GOOS == "linux"
}

// relayExe resolves the running server binary; concrete path (never raw
// "/proc/self/exe") when available so `systemd-run --scope -- <exe>` executes
// ark-server rather than itself.
func relayExe() (string, bool) {
	if exe, err := cgroup.ResolveSelfExecutable(); err == nil && exe != "" && exe != "/proc/self/exe" {
		return exe, true
	}
	if runtime.GOOS == "linux" {
		return "/proc/self/exe", false
	}
	exe, _ := os.Executable()
	return exe, exe != ""
}

// relaySocketPath is <session>/relay.sock, or a short path under the temp
// folder when that is too long for a unix socket.
func relaySocketPath(folder, id string) (string, error) {
	p := filepath.Join(folder, "relay.sock")
	if len(p) <= 100 {
		return p, nil
	}
	dir := filepath.Join(os.TempDir(), "ark-relay-"+strconv.Itoa(os.Getuid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return filepath.Join(dir, id+".sock"), nil
}

func killGroup(pid int) {
	if pid <= 1 {
		return
	}
	if err := syscall.Kill(-pid, syscall.SIGKILL); err != nil {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

// startRelay starts argv under a relay in its own session and waits until
// the agent runs (or failed to start).
func startRelay(folder, id string, argv []string, dir string, env []string) (*process, error) {
	return startRelayWithOpts(folder, id, argv, dir, env, relayLaunchOpts{})
}

func startRelayWithOpts(folder, id string, argv []string, dir string, env []string, opts relayLaunchOpts) (*process, error) {
	name, err := lookProgram(argv[0], env)
	if err != nil {
		return nil, err
	}
	if err := resetRelayFiles(folder); err != nil {
		return nil, err
	}
	sock, err := relaySocketPath(folder, id)
	if err != nil {
		return nil, err
	}
	logf, err := os.OpenFile(filepath.Join(folder, relayLogFile), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	defer logf.Close()

	exe, concreteExe := relayExe()
	childEnv := append([]string(nil), env...)
	shmDir := cgroup.EnsureSHMDir(opts.Spec.SHMDir)
	opts.Spec.SHMDir = shmDir
	if shmDir != "" {
		childEnv = cgroup.WithEnvVar(childEnv, cgroup.SHMDirEnvKey, shmDir)
	}
	if opts.OwnerTag != "" {
		childEnv = cgroup.WithEnvVar(childEnv, cgroup.OwnerEnvKey, opts.OwnerTag)
	}

	buildRelayArgs := func(sc cgroup.Scope) []string {
		a := []string{"session-relay", "--id", id, "--dir", folder, "--sock", sock}
		if sc.Slice != "" {
			a = append(a, "--slice", sc.Slice)
		}
		if sc.Unit != "" {
			a = append(a, "--scope", sc.Unit)
		}
		if sc.CgroupPath != "" {
			a = append(a, "--cgroup", sc.CgroupPath)
		}
		if opts.LinuxAccount != "" {
			a = append(a, "--linux-account", opts.LinuxAccount)
		}
		if shmDir != "" {
			a = append(a, "--shm-dir", shmDir)
		}
		a = append(a, "--", name)
		return append(a, argv[1:]...)
	}

	runHandshake := func(cmdArgv []string, cmdEnv []string) (string, error) {
		cmd := exec.Command(cmdArgv[0], cmdArgv[1:]...)
		cmd.Dir, cmd.Env = dir, cmdEnv
		cmd.Stderr = logf
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		hs, herr := cmd.StdoutPipe()
		if herr != nil {
			return "", herr
		}
		if serr := cmd.Start(); serr != nil {
			return "", serr
		}
		lines := make(chan string, 1)
		go func() {
			l, _ := bufio.NewReader(hs).ReadString('\n')
			lines <- strings.TrimRight(l, "\r\n")
		}()
		var line string
		select {
		case line = <-lines:
		case <-time.After(20 * time.Second):
			_ = cmd.Process.Kill()
			line = <-lines
		}
		go func() { _ = cmd.Wait() }() // reaps the relay while this server runs
		return line, nil
	}

	var (
		line   string
		scope  cgroup.Scope
		scoped bool
	)
	if concreteExe && opts.Spec.Unit != "" && cgroup.SystemdUserAvailable() {
		expectedScope := cgroup.Scope{
			Slice:        opts.Spec.Slice,
			Unit:         cgroup.NormalizeUnit(opts.Spec.Unit),
			CgroupPath:   cgroup.ScopeCgroupPath(opts.Spec.Slice, opts.Spec.Unit),
			LinuxAccount: opts.LinuxAccount,
			SHMDir:       shmDir,
			StartedAt:    time.Now(),
		}
		relayArgv := append([]string{exe}, buildRelayArgs(expectedScope)...)
		wrapped, wrappedScope, used := cgroup.WrapCommand(opts.Spec, relayArgv)
		if used {
			wrappedScope.LinuxAccount = opts.LinuxAccount
			wrappedScope.SHMDir = shmDir
			l, rerr := runHandshake(wrapped, cgroup.EnsureSystemdEnv(childEnv))
			if rerr == nil && (strings.HasPrefix(l, "ok ") || strings.HasPrefix(l, "err ")) {
				line, scope, scoped = l, wrappedScope, true
			} else {
				fmt.Fprintf(logf, "session relay: scope launch fallback (%v, handshake=%q)\n", rerr, l)
				_ = resetRelayFiles(folder)
			}
		}
	}
	if !scoped {
		scope = cgroup.Scope{
			Slice:        opts.Spec.Slice,
			LinuxAccount: opts.LinuxAccount,
			SHMDir:       shmDir,
			StartedAt:    time.Now(),
		}
		directArgv := append([]string{exe}, buildRelayArgs(scope)...)
		l, rerr := runHandshake(directArgv, childEnv)
		if rerr != nil {
			return nil, rerr
		}
		line = l
	}
	if rest, ok := strings.CutPrefix(line, "ok "); ok {
		pid, _ := strconv.Atoi(rest)
		scope.FallbackPID = pid
		if info, ok := readRelayInfo(folder); ok {
			if info.ScopeUnit != "" {
				scope.Unit = cgroup.NormalizeUnit(info.ScopeUnit)
			}
			if info.CgroupPath != "" {
				scope.CgroupPath = info.CgroupPath
			}
		}
		return &process{relay: &relayClient{sock: sock}, childPID: pid, scope: scope, done: make(chan struct{})}, nil
	}
	if rest, ok := strings.CutPrefix(line, "err "); ok {
		return nil, errors.New(rest)
	}
	return nil, errors.New("the session relay did not start (see " + filepath.Join(folder, relayLogFile) + ")")
}

// RelayMain is `ark-server session-relay`:
//
//	session-relay --id ID --dir FOLDER --sock PATH [--scope UNIT ...] -- PROGRAM ARGS...
//	session-relay stop-all SESSIONS-ROOT
func RelayMain(args []string) int {
	if len(args) > 0 && args[0] == "stop-all" {
		return relayStopAll(args[1:])
	}
	fs := flag.NewFlagSet("session-relay", flag.ContinueOnError)
	id := fs.String("id", "", "session id")
	dir := fs.String("dir", "", "session folder")
	sock := fs.String("sock", "", "unix socket path")
	sliceName := fs.String("slice", "", "systemd slice name")
	scopeUnit := fs.String("scope", "", "systemd scope unit")
	cgPath := fs.String("cgroup", "", "cgroup v2 directory path")
	linuxAccount := fs.String("linux-account", "", "linux isolation account")
	shmDir := fs.String("shm-dir", "", "per-session /dev/shm directory")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	argv := fs.Args()
	if *id == "" || *dir == "" || *sock == "" || len(argv) == 0 {
		fmt.Fprintln(os.Stderr, "usage: ark-server session-relay --id ID --dir FOLDER --sock PATH -- PROGRAM [ARGS...]")
		return 2
	}
	// A write to a closed handshake pipe must not kill the relay.
	signal.Notify(make(chan os.Signal, 1), syscall.SIGPIPE, syscall.SIGHUP)
	r := &relay{
		id:           *id,
		folder:       *dir,
		slice:        *sliceName,
		scopeUnit:    cgroup.NormalizeUnit(*scopeUnit),
		cgroupPath:   *cgPath,
		linuxAccount: *linuxAccount,
		shmDir:       *shmDir,
		startedAt:    time.Now(),
		exited:       make(chan struct{}),
	}
	return r.run(*sock, argv)
}

type relay struct {
	id, folder   string
	slice        string
	scopeUnit    string
	cgroupPath   string
	linuxAccount string
	shmDir       string
	startedAt    time.Time
	mu           sync.Mutex
	stdin        *os.File
	stdinClosed  bool
	cmd          *exec.Cmd
	code         *int
	exited       chan struct{}
	replies      sync.WaitGroup
}

func (r *relay) reclaimScope() cgroup.Scope {
	childPID := 0
	if r.cmd != nil && r.cmd.Process != nil {
		childPID = r.cmd.Process.Pid
	}
	return cgroup.Scope{
		Slice:        r.slice,
		Unit:         r.scopeUnit,
		CgroupPath:   r.cgroupPath,
		FallbackPID:  childPID,
		LinuxAccount: r.linuxAccount,
		SHMDir:       r.shmDir,
		StartedAt:    r.startedAt,
		ExcludeSelf:  true,
	}
}

func (r *relay) run(sock string, argv []string) int {
	_ = cgroup.EnableSubreaper()
	if actualCg := cgroup.SelfCgroupPath(); actualCg != "" {
		if r.scopeUnit != "" && strings.HasSuffix(actualCg, "/"+r.scopeUnit) {
			r.cgroupPath = actualCg
		}
	}
	handshake := func(line string) {
		fmt.Fprintln(os.Stdout, line)
		_ = os.Stdout.Close()
	}
	open := func(stream string) (*os.File, error) {
		return os.OpenFile(rawPath(r.folder, stream), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	}
	out, err := open("stdout")
	if err != nil {
		handshake("err " + err.Error())
		return 1
	}
	errf, err := open("stderr")
	if err != nil {
		handshake("err " + err.Error())
		return 1
	}
	_ = os.Remove(sock)
	ln, err := net.Listen("unix", sock)
	if err != nil {
		handshake("err session relay: " + err.Error())
		return 1
	}
	_ = os.Chmod(sock, 0o600)
	defer func() {
		ln.Close()
		_ = os.Remove(sock)
	}()
	inR, inW, err := os.Pipe()
	if err != nil {
		handshake("err " + err.Error())
		return 1
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, out, errf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		handshake("err " + osErrorText(err, argv[0]))
		return 1
	}
	agentWaited := startOrphanReaper(cmd.Process.Pid) // adopted orphans (T-0736)
	inR.Close()
	out.Close()
	errf.Close()
	r.cmd, r.stdin = cmd, inW
	info := relayInfo{
		V:            2,
		Session:      r.id,
		Sock:         sock,
		RelayPID:     os.Getpid(),
		ChildPID:     cmd.Process.Pid,
		StartedAt:    NowISO(),
		ScopeUnit:    r.scopeUnit,
		CgroupPath:   r.cgroupPath,
		LinuxAccount: r.linuxAccount,
		SHMDir:       r.shmDir,
	}
	raw, _ := json.Marshal(info)
	if err := writeFileAtomic(filepath.Join(r.folder, relayInfoFile), raw); err != nil {
		fmt.Fprintln(os.Stderr, "session relay: relay.json:", err)
	}
	handshake("ok " + strconv.Itoa(cmd.Process.Pid))
	go r.serve(ln)
	_ = cmd.Wait()
	agentWaited()
	code := procx.ExitCode(cmd.ProcessState)
	r.mu.Lock()
	r.code = &code
	r.closeStdinLocked()
	r.mu.Unlock()
	raw, _ = json.Marshal(relayExit{Code: &code, EndedAt: NowISO()})
	if err := writeFileAtomic(filepath.Join(r.folder, relayExitFile), raw); err != nil {
		fmt.Fprintln(os.Stderr, "session relay: exit.json:", err)
	}
	close(r.exited)
	// Let the waiting servers read the answer.
	done := make(chan struct{})
	go func() { r.replies.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
	// Background jobs the agent started (nohup/setsid) keep running: the
	// server reclaims the scope only when a person stops, closes or deletes
	// the session (D-0651).
	return 0
}

func (r *relay) closeStdinLocked() {
	if !r.stdinClosed {
		r.stdinClosed = true
		_ = r.stdin.Close()
	}
}

func (r *relay) serve(ln net.Listener) {
	for {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		go r.handle(conn)
	}
}

func (r *relay) isExited() bool {
	select {
	case <-r.exited:
		return true
	default:
		return false
	}
}

func (r *relay) handle(conn net.Conn) {
	defer conn.Close()
	raw, err := bufio.NewReaderSize(conn, 64*1024).ReadBytes('\n')
	if err != nil && !(errors.Is(err, io.EOF) && len(raw) > 0) {
		return
	}
	var req relayRequest
	if json.Unmarshal(raw, &req) != nil {
		return
	}
	reply := relayReply{OK: true, Session: r.id}
	switch req.Op {
	case "ping":
	case "write":
		r.mu.Lock()
		closed := r.stdinClosed
		r.mu.Unlock()
		if closed {
			reply = relayReply{Error: "session stdin is closed"}
			break
		}
		// Outside the lock: a full pipe must not block close or kill.
		if _, err := r.stdin.Write([]byte(req.Data)); err != nil {
			reply = relayReply{Error: "session stdin is closed"}
		}
	case "close":
		r.mu.Lock()
		r.closeStdinLocked()
		r.mu.Unlock()
	case "kill":
		cgroup.Reclaim(context.Background(), r.reclaimScope(), stopReclaimGrace)
	case "wait":
		r.replies.Add(1)
		defer r.replies.Done()
		<-r.exited
	default:
		reply = relayReply{Error: "unknown op"}
	}
	r.mu.Lock()
	reply.ChildPID = r.cmd.Process.Pid
	reply.StdinClosed = r.stdinClosed
	reply.Code = r.code
	r.mu.Unlock()
	reply.ScopeUnit = r.scopeUnit
	reply.CgroupPath = r.cgroupPath
	reply.Exited = r.isExited()
	line, _ := json.Marshal(reply)
	_, _ = conn.Write(append(line, '\n'))
}

// relayStopAll ends every relayed agent under a sessions root: stdin is
// closed first (an agent waiting for input ends cleanly), processes still
// running after 15 s are killed.  A running server records the endings.
func relayStopAll(args []string) int {
	if len(args) != 1 {
		fmt.Fprintln(os.Stderr, "usage: ark-server session-relay stop-all SESSIONS-ROOT")
		return 2
	}
	entries, err := os.ReadDir(args[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	type liveRelay struct {
		client *relayClient
		info   relayInfo
	}
	var live []liveRelay
	for _, e := range entries {
		info, ok := readRelayInfo(filepath.Join(args[0], e.Name()))
		if !ok {
			continue
		}
		c := &relayClient{sock: info.Sock}
		if r, err := c.call(relayRequest{Op: "close"}, 3*time.Second); err == nil && r.OK && !r.Exited {
			live = append(live, liveRelay{client: c, info: info})
		}
	}
	deadline := time.Now().Add(15 * time.Second)
	killed := 0
	for _, item := range live {
		for time.Now().Before(deadline) {
			if r, err := item.client.call(relayRequest{Op: "ping"}, 3*time.Second); err != nil || r.Exited {
				break
			}
			time.Sleep(200 * time.Millisecond)
		}
		if r, err := item.client.call(relayRequest{Op: "ping"}, 3*time.Second); err == nil && !r.Exited {
			item.client.kill(r.ChildPID)
			killed++
		}
		if item.info.ScopeUnit != "" || item.info.CgroupPath != "" || item.info.SHMDir != "" {
			cgroup.Reclaim(context.Background(), cgroup.Scope{
				Slice:        cgroup.SessionsSlice,
				Unit:         item.info.ScopeUnit,
				CgroupPath:   item.info.CgroupPath,
				FallbackPID:  item.info.ChildPID,
				LinuxAccount: item.info.LinuxAccount,
				SHMDir:       item.info.SHMDir,
			}, stopReclaimGrace)
		}
	}
	fmt.Printf("stopped %d session(s), %d killed after the grace period\n", len(live), killed)
	return 0
}
