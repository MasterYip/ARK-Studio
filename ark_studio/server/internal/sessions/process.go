// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"arkstudio/go/internal/secretredact"
	"bufio"
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/platform/cgroup"
	"arkstudio/go/internal/platform/textfile"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pyos"
	"arkstudio/go/internal/compat/pyurl"
	"arkstudio/go/internal/platform/procx"
)

// process is the subprocess.Popen of one turn.  A relayed process (relay
// set, relay.go) runs under `ark-server session-relay` and outlives the
// server; cmd and the pipes are nil then.
type process struct {
	cmd            *exec.Cmd
	stdin          *os.File
	stdout, stderr *os.File
	relay          *relayClient
	childPID       int
	scope          cgroup.Scope
	exited         atomic.Bool
	stdinClosed    atomic.Bool
	done           chan struct{} // closed once the monitor has finished the session
}

func (p *process) running() bool { return !p.exited.Load() }

func (p *process) pid() int {
	if p == nil {
		return 0
	}
	if p.relay != nil {
		return p.childPID
	}
	if p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

func (p *process) closeStdin() {
	if p.stdinClosed.CompareAndSwap(false, true) {
		if p.relay != nil {
			_, _ = p.relay.call(relayRequest{Op: "close"}, relayCallTimeout)
			return
		}
		_ = p.stdin.Close()
	}
}

func (p *process) writeStdin(payload []byte) error {
	if p.relay != nil {
		return p.relay.write(payload)
	}
	_, err := p.stdin.Write(payload)
	return err
}

// killTree ends the process and its descendants (full scope + /dev/shm).
func (p *process) killTree() {
	if p.relay != nil {
		p.relay.kill(p.childPID)
		if p.scope.Unit != "" || p.scope.CgroupPath != "" || p.scope.SHMDir != "" || p.scope.LinuxAccount != "" {
			cgroup.Reclaim(context.Background(), p.scope, stopReclaimGrace)
		}
		return
	}
	sc := p.scope
	if sc.FallbackPID <= 1 {
		sc.FallbackPID = p.pid()
	}
	res := cgroup.Reclaim(context.Background(), sc, stopReclaimGrace)
	if !res.Empty && p.cmd != nil {
		if err := procx.KillTree(p.cmd); err != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	}
}

func envPath(env []string) string {
	for i := len(env) - 1; i >= 0; i-- {
		if k, v, ok := strings.Cut(env[i], "="); ok && strings.EqualFold(k, "PATH") {
			return v
		}
	}
	return os.Getenv("PATH")
}

// startProcess is subprocess.Popen(argv, cwd, env, stdin/stdout/stderr=PIPE)
// in a new process group / session without a console window.
func startProcess(argv []string, dir string, env []string) (*process, error) {
	name, err := lookProgram(argv[0], env)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(name, argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	procx.Isolate(cmd)
	if runtime.GOOS == "windows" {
		procx.SetCmdLine(cmd, pyos.List2Cmdline(argv))
	}
	var files []*os.File
	pipe := func() (*os.File, *os.File, error) {
		r, w, err := os.Pipe()
		if err == nil {
			files = append(files, r, w)
		}
		return r, w, err
	}
	closeAll := func() {
		for _, f := range files {
			f.Close()
		}
	}
	inR, inW, err := pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := pipe()
	if err != nil {
		closeAll()
		return nil, err
	}
	errR, errW, err := pipe()
	if err != nil {
		closeAll()
		return nil, err
	}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	if err := cmd.Start(); err != nil {
		closeAll()
		return nil, err
	}
	inR.Close()
	outW.Close()
	errW.Close()
	return &process{cmd: cmd, stdin: inW, stdout: outR, stderr: errR, done: make(chan struct{})}, nil
}

// osErrorText is str(OSError) for a failed Popen.
func osErrorText(err error, program string) string {
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, exec.ErrNotFound) {
		if runtime.GOOS == "windows" {
			return "[WinError 2] " + procx.WinErrorText(2)
		}
		return "[Errno 2] No such file or directory: " + pyjson.Repr(program)
	}
	return err.Error()
}

// decodeLine is raw.decode("utf-8"), else "mbcs" with replace (Windows),
// else utf-8 with replace.
func decodeLine(raw []byte) string {
	if utf8.Valid(raw) {
		return string(raw)
	}
	if s, ok := decodeANSI(raw); ok {
		return s
	}
	return pyurl.DecodeReplace(raw)
}

// startProcess starts one turn's process: relayed (it survives a server
// restart in its own independent cgroup scope) when the manager runs relays,
// else with pipes owned by the server inside a transient scope when available.
func (m *Manager) startProcess(s *Session, argv []string, dir string, env []string) (*process, error) {
	if runtime.GOOS == "windows" { // an npm-installed CLI (npmshim.go)
		argv = npmShimArgv(argv, func(name string) (string, error) { return lookProgram(name, env) },
			func(name string) string { return pathFile(name, env) })
	}
	spec := m.nextScopeSpec(s.ID)
	acct := m.sessionLinuxAccount(s)
	owner := m.scopeOwnerTag()
	var (
		p   *process
		err error
	)
	if m.Relay {
		p, err = startRelayWithOpts(s.Folder, s.ID, argv, dir, env, relayLaunchOpts{
			Spec:         spec,
			LinuxAccount: acct,
			OwnerTag:     owner,
		})
	} else {
		p, err = startScopedProcess(spec, acct, owner, argv, dir, env)
	}
	if err != nil {
		return nil, err
	}
	m.recordScopeMeta(s, p.scope)
	return p, nil
}

func (m *Manager) startReaders(s *Session, p *process) {
	var wg sync.WaitGroup
	if p.relay != nil {
		for _, name := range []string{"stdout", "stderr"} {
			wg.Add(1)
			go func(name string) {
				defer wg.Done()
				m.tailStream(s, name, func() bool { return !p.running() })
			}(name)
		}
		go m.monitorRelay(s, p, &wg)
		return
	}
	for _, item := range []struct {
		name string
		f    *os.File
	}{{"stdout", p.stdout}, {"stderr", p.stderr}} {
		wg.Add(1)
		go func(name string, f *os.File) {
			defer wg.Done()
			m.readStream(s, name, f)
		}(item.name, item.f)
	}
	go m.monitor(s, p, &wg)
}

func (m *Manager) readStream(s *Session, name string, f *os.File) {
	r := bufio.NewReaderSize(f, 64*1024)
	for {
		raw, err := r.ReadBytes('\n')
		if len(raw) > 0 {
			m.handleLine(s, name, raw)
		}
		if err != nil {
			return
		}
	}
}

// handleLine records one output line and follows what it reports.
func (m *Manager) handleLine(s *Session, name string, raw []byte) {
	text := decodeLine(raw)
	if name == "stdout" && m.isCodexApp(s) {
		// The app server's JSON-RPC, recorded as Codex exec events (codex_app.go).
		m.touch(s, len(raw))
		func() {
			defer func() { _ = recover() }()
			m.observeThroughputRaw(s, "codex_app", text)
		}()
		var lines []string
		var after func()
		func() {
			defer func() { _ = recover() }()
			lines, after = m.codexAppLine(s, text)
		}()
		for _, line := range lines {
			m.appendEvent(s, name, line, "")
			func() {
				defer func() { _ = recover() }()
				m.observeNativeID(s, line)
				m.observeStreamRateLimits(s, line)
			}()
		}
		if after != nil {
			func() {
				defer func() { _ = recover() }()
				after()
			}()
		}
		return
	}
	if name == "stdout" && m.isAntigravityACP(s) {
		// The Antigravity ACP server's JSON-RPC, recorded as agy stream-json events (antigravity_acp.go).
		m.touch(s, len(raw))
		func() {
			defer func() { _ = recover() }()
			m.observeThroughputRaw(s, "acp", text)
		}()
		var lines []string
		var after func()
		func() {
			defer func() { _ = recover() }()
			lines, after = m.antigravityACPLine(s, text)
		}()
		for _, line := range lines {
			m.appendEvent(s, name, line, "")
			func() {
				defer func() { _ = recover() }()
				m.observeAntigravity(s, name, line)
				m.observeAntigravityActivity(s, line)
			}()
		}
		if after != nil {
			func() {
				defer func() { _ = recover() }()
				after()
			}()
		}
		return
	}
	if name == "stdout" && isClaudeStreamEventLine(text) {
		// Claude `--include-partial-messages` stream_event: consume in memory only (0 stdout.jsonl bloat).
		func() {
			defer func() { _ = recover() }()
			m.observeThroughputRaw(s, "claude_stream", text)
			m.observeSteerStreamEvent(s, text) // a new API call (steer_uptake.go)
		}()
		m.touch(s, len(raw))
		return
	}
	m.appendEvent(s, name, text, "")
	m.touch(s, len(raw))
	if name == "stdout" {
		func() {
			defer func() { _ = recover() }()
			m.observeThroughputRaw(s, "", text)
		}()
	}
	func() {
		defer func() { _ = recover() }()
		m.observeNativeID(s, text)
		m.observeCodexThread(s, text) // codex_rollout.go
	}()
	func() {
		defer func() { _ = recover() }()
		m.observeGemini(s, name, text) // gemini.go
	}()
	func() {
		defer func() { _ = recover() }()
		m.observeAntigravity(s, name, text) // antigravity.go
		if name == "stdout" {
			m.observeAntigravityActivity(s, text) // antigravity_subagents.go + antigravity_tasks.go
		}
	}()
	func() {
		defer func() { _ = recover() }()
		m.observeDSH(s, name, text) // dsh.go
	}()
	if name == "stdout" {
		func() {
			defer func() { _ = recover() }()
			m.observeOutputLine(s, text)
			m.observeCodexExecStall(s, text) // codex_stall.go
			m.observeStreamRateLimits(s, text)
			m.observeStreamUsage(s, text)
		}()
		func() {
			defer func() { _ = recover() }()
			m.observeStreamLine(s, text)
		}()
	}
}

func (m *Manager) monitor(s *Session, p *process, wg *sync.WaitGroup) {
	err := p.cmd.Wait()
	var code *int
	if p.cmd.ProcessState != nil {
		c := procx.ExitCode(p.cmd.ProcessState)
		code = &c
	} else {
		_ = err
	}
	p.exited.Store(true)
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	m.afterAgentExit(s, p)
	select {
	case <-done:
	case <-time.After(300 * time.Millisecond):
		// A background child the agent left running may still hold the
		// stdout/stderr pipes: close our ends so the readers finish.
		_ = p.stdout.Close()
		_ = p.stderr.Close()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	}
	p.closeStdin()
	_ = p.stdout.Close()
	_ = p.stderr.Close()
	m.finish(s, code)
	close(p.done)
}

// appendEvent is ManagedSession.append_event.
func (m *Manager) appendEvent(s *Session, stream, line, kind string) {
	line = strings.TrimRight(line, "\r\n")
	// JSON event lines (stream-json tool results) get a larger limit: cut
	// short they cannot be parsed any more.
	max := maxLogLine
	if strings.HasPrefix(line, "{") {
		max = maxJSONLogLine
	}
	if kind == "input" { // a message to the agent is kept whole (it is at most maxPrompt)
		max = maxPrompt + maxLogLine
	}
	if strings.Contains(line, "arka_") || (s.agentSecret != "" && strings.Contains(line, s.agentSecret)) {
		var extra []string
		if s.agentSecret != "" {
			extra = []string{s.agentSecret}
		}
		line, _ = secretredact.Text(line, extra)
	}
	now := NowISO()
	var full *pyjson.Object
	if utf8.RuneCountInString(line) > max {
		full = pyjson.NewObject("t", now, "stream", stream, "kind", kind, "full_line", line)
		line = limit(line, max) + " …[truncated]"
	}
	entry := pyjson.NewObject("t", now, "line", line)
	if kind != "" {
		entry.Set("kind", kind)
	}
	s.logMu.Lock()
	if full != nil {
		appendHandoffRecord(s, full)
	}
	if fh, err := os.OpenFile(filepath.Join(s.Folder, stream+".jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		_, _ = fh.Write(textfile.Encode(string(pyjson.Dumps(entry)) + "\n"))
		if stream == "stdout" && kind == "input" {
			if stat, e := fh.Stat(); e == nil {
				s.lastInputEnd = stat.Size()
			}
		}
		_ = fh.Close()
	}
	s.logMu.Unlock()
	m.mu.Lock()
	counts := m.countsLocked(s)
	counts.Set(stream, intOr(counts.Value(stream), 0)+1)
	m.mu.Unlock()
	if stream == "stdout" && kind == "" {
		m.observeContextStreamLine(s, line)
	}
}

func (m *Manager) countsLocked(s *Session) *pyjson.Object {
	counts, ok := s.Meta.Value("counts").(*pyjson.Object)
	if !ok {
		counts = pyjson.NewObject("stdout", int64(0), "stderr", int64(0))
		s.Meta.Set("counts", counts)
	}
	return counts
}

// touch is ManagedSession.touch.
func (m *Manager) touch(s *Session, nbytes int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.Meta.Set("last_activity_at", NowISO())
	counts := m.countsLocked(s)
	counts.Set("bytes", intOr(counts.Value("bytes"), 0)+int64(nbytes))
	if now := time.Now(); now.Sub(s.lastSave) >= 1500*time.Millisecond {
		s.lastSave = now
		m.saveLocked(s)
	}
}

// writeInput is ManagedSession.write_input (display nil = the text).
func (m *Manager) writeInput(s *Session, text string, record bool, display *string) error {
	m.mu.Lock()
	p := s.proc
	m.mu.Unlock()
	if p == nil || !p.running() {
		return serr("session is not running", 409, "")
	}
	if p.stdinClosed.Load() {
		return serr("session stdin is closed", 409, "")
	}
	payload := []byte(strings.TrimRight(text, "\r\n") + "\n")
	s.stdinMu.Lock()
	err := p.writeStdin(payload)
	s.stdinMu.Unlock()
	if err != nil {
		return serr("session stdin is closed", 409, "")
	}
	if record {
		shown := text
		if display != nil {
			shown = *display
		}
		m.appendEvent(s, "stdout", "› "+strings.TrimRight(shown, "\r\n"), "input")
	}
	m.touch(s, len(payload))
	return nil
}

// expirePendingLocked is expire_pending_approvals (caller holds m.mu).
func (m *Manager) expirePendingLocked(s *Session, reason string) int {
	count := 0
	now := NowISO()
	for _, r := range objects(s.Meta.Value("approvals")) {
		if r.Value("status") != "pending" {
			continue
		}
		r.Set("status", "expired").Set("message", reason).Set("decided_at", now).Set("decided_by", "system")
		count++
	}
	if count > 0 {
		s.Meta.Set("last_activity_at", now)
	}
	return count
}

// finish is ManagedSession.finish.
func (m *Manager) finish(s *Session, code *int) {
	// Read stderr before the status changes: the session must not show as
	// ended while stream mode is still on and its error still the generic
	// one (a new session started in that window would use the rejected
	// flags again).
	rejected := (code == nil || *code != 0) && m.stderrRejectsStream(s)
	m.settleUptakeOnExit(s) // steers of a turn that never ended (steer_uptake.go)
	if m.isAntigravityACP(s) {
		// An ACP server that never opened its session: fall back to `agy -p`.
		if retry := m.antigravityACPFallback(s); retry != nil {
			go retry()
			return
		}
		func() {
			defer func() { _ = recover() }()
			m.antigravityAfterTurn(s)
		}()
	} else if m.isCodexApp(s) {
		// An app server that never opened its thread: the turn runs with
		// codex exec (codex_app.go).
		if retry := m.codexFallback(s); retry != nil {
			m.appendEvent(s, "stdout", codexLine("type", "item.completed", "item", pyjson.NewObject("type", "error",
				"message", "The Codex app server did not start; this turn runs with codex exec.")), "")
			go retry()
			return
		}
		m.mu.Lock()
		active := activeStatuses[strOr(s.Meta.Value("status"))]
		m.mu.Unlock()
		if active {
			m.appendEvent(s, "stdout", codexLine("type", "session.ended"), "")
		}
	} else if m.isDSHStream(s) {
		// A DSH stream bridge that exited before emitting `session`: retry with one-shot `dsh headless`.
		if retry := m.dshStreamFallback(s); retry != nil {
			go retry()
			return
		}
	} else {
		// Codex sub-agents of `codex exec` are only in its rollout files (codex_rollout.go),
		// and Antigravity sub-agents / background tasks are in its brain logs (antigravity_subagents.go).
		func() {
			defer func() { _ = recover() }()
			m.codexSubagentsAfterTurn(s)
		}()
		func() {
			defer func() { _ = recover() }()
			m.antigravityAfterTurn(s)
		}()
	}
	// The last answer, for "waiting on you" (waiting.go); read before m.mu.
	lastText, failText := "", ""
	if code != nil && *code == 0 {
		lastText = lastAssistantText(s)
	} else if code != nil {
		failText = lastFailureText(s) // account_switch.go
	}
	m.mu.Lock()
	if !activeStatuses[strOr(s.Meta.Value("status"))] {
		m.mu.Unlock()
		return
	}
	s.codexWait, s.codexRetry, s.codexFallbackPreamble = nil, nil, ""
	s.agyACPWait, s.agyACPRetry = nil, nil
	s.dsh.streamRetry, s.dsh.initialPrompt = nil, ""
	m.expirePendingLocked(s, "the process ended before a decision")
	turnWas := strOr(s.Meta.Value("turn_state"))
	stalled := s.codexStalled // the watchdog ended it (codex_stall.go)
	s.codexStalled = ""
	s.Meta.Delete("codex_stall")
	stopped := (s.stopRequested || (code != nil && *code == 0)) && stalled == ""
	if stopped {
		s.Meta.Set("status", "stopped")
	} else {
		s.Meta.Set("status", "errored")
	}
	if s.stopRequested || code == nil {
		s.Meta.Set("exit_code", nil)
	} else {
		s.Meta.Set("exit_code", int64(*code))
	}
	now := NowISO()
	s.Meta.Set("ended_at", now).Set("last_activity_at", now)
	if code != nil && *code != 0 && !s.stopRequested {
		s.Meta.Set("error", "process exited with code "+pyjson.Str(int64(*code)))
	}
	if failText != "" && !stopped && !s.stopRequested {
		s.Meta.Set("error", failText) // what the agent said beats the exit code
	}
	if stalled != "" {
		s.Meta.Set("error", stalled)
	}
	if isStream(s) {
		s.Meta.Set("turn_state", "")
	}
	stderrCount := intOr(objOr(s.Meta.Value("counts")).Value("stderr"), 0)
	platform := strings.ToLower(strOr(s.Meta.Value("platform")))
	transcript := platform == "codex" || platform == "gemini" || platform == PlatformAntigravity || platform == "dsh" || platform == "opencode"
	// A Gemini, Antigravity, or DSH turn says why it failed (gemini.go,
	// antigravity.go, dsh.go); that beats the exit code.
	geminiFailed := ""
	if platform == "gemini" && !s.stopRequested {
		if geminiFailed = s.gemini.failure(code); geminiFailed != "" && !stopped {
			s.Meta.Set("error", geminiFailed)
		}
	}
	if platform == PlatformAntigravity && !s.stopRequested {
		if geminiFailed = s.antigravity.failure(code); geminiFailed != "" && !stopped {
			s.Meta.Set("error", geminiFailed)
		}
	}
	if platform == "dsh" && !s.stopRequested {
		if geminiFailed = s.dsh.failure(code); geminiFailed != "" && !stopped {
			s.Meta.Set("error", geminiFailed)
		}
	}
	if !stopped && stderrCount > 0 && !transcript && !pyjson.Truthy(s.Meta.Value("error")) {
		s.Meta.Set("error", "process exited with errors")
	}
	if platform == "claude" && !stopped && rejected && isStream(s) {
		m.disableStream()
		s.Meta.Set("error", "This Claude Code version does not take stream input; send the message again to run it as a one-shot turn.")
	}
	// How the turn ended (finish.go): a stream process that waited keeps the
	// turn_end of its last result; the person stopping a turn clears it.
	switch {
	case !stopped:
		setTurnEndLocked(s, "error", strOr(s.Meta.Value("error")))
	case s.stopRequested:
		if !isStream(s) || turnWas != "waiting" {
			s.Meta.Delete("turn_end")
		}
	case geminiFailed != "": // exit code 0 after a failed result
		setTurnEndLocked(s, "error", geminiFailed)
	case !isStream(s) || turnWas != "waiting":
		setTurnEndDoneLocked(s, lastText)
	}
	revokeReadTokenLocked(s)
	if tpSum := m.finishThroughput(s, !stopped || s.stopRequested || stalled != ""); tpSum != nil {
		s.Meta.Set("throughput_summary", tpSum)
	}
	// Messages queued during the turn start the next one (queue_drain.go).
	// After a stalled Codex turn too (D-0067).
	next := (stopped || stalled != "") && !s.stopRequested && geminiFailed == "" && queuedNextLocked(s)
	m.saveLocked(s)
	m.mu.Unlock()
	m.guardAfterTurn(s)
	m.notify(s, EventProcessExited)
	m.afterQuotaTurn(s)
	if next {
		go m.runQueuedTurn(s)
	}
}

// terminate is SessionManager._terminate. Even when !p.running(), any recorded
// scope or /dev/shm directory is still reclaimed so background children cannot
// outlive a stop (A1).
func (m *Manager) terminate(p *process) {
	if p == nil {
		return
	}
	if !p.running() {
		if p.scope.Unit != "" || p.scope.CgroupPath != "" || p.scope.SHMDir != "" || p.scope.FallbackPID > 1 {
			cgroup.Reclaim(context.Background(), p.scope, stopReclaimGrace)
		}
		return
	}
	p.killTree()
	deadline := time.Now().Add(6 * time.Second)
	for p.running() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if p.running() {
		if p.relay != nil {
			p.relay.kill(p.childPID)
		} else if p.cmd != nil && p.cmd.Process != nil {
			_ = p.cmd.Process.Kill()
		}
	}
	if p.scope.Unit != "" || p.scope.CgroupPath != "" || p.scope.SHMDir != "" || p.scope.FallbackPID > 1 {
		cgroup.Reclaim(context.Background(), p.scope, stopReclaimGrace)
	}
}
