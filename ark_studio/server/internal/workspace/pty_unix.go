// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux || darwin

package workspace

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"arkstudio/go/internal/platform/cgroup"
	"arkstudio/go/internal/platform/procx"
)

// PTYAvailability is pty_availability() on Linux and macOS: the posix backend.
func PTYAvailability() PTYInfo {
	return PTYInfo{Available: true, Backend: "posix"}
}

type ptyProcess interface {
	handle
	read(buf []byte) (int, error)
	command() *exec.Cmd
}

type posixPTY struct {
	cmd    *exec.Cmd
	master *os.File
}

// startPTY is _PosixPtyHandle: the one-command terminal of the old
// Terminal view, `$SHELL -lc text` on a pseudo-terminal.
func startPTY(text, dir string, env []string, cols, rows int) (ptyProcess, error) {
	return startPosixPTY(shellArgv(text), dir, env, cols, rows)
}

func startScopedPTY(spec cgroup.Spec, text, dir string, env []string, cols, rows int) (ptyProcess, cgroup.Scope, error) {
	argv := shellArgv(text)
	if cgroup.SystemdUserAvailable() && len(argv) > 0 {
		if err := verifyExecutableExists(argv[0]); err != nil {
			return nil, cgroup.Scope{}, err
		}
		wrapped, sc, used := cgroup.WrapCommand(spec, argv)
		if used {
			p, err := startPosixPTY(wrapped, dir, cgroup.EnsureSystemdEnv(env), cols, rows)
			if err == nil {
				sc.FallbackPID = p.pid()
				return p, sc, nil
			}
		}
	}
	p, err := startPosixPTY(argv, dir, env, cols, rows)
	if err != nil {
		return nil, cgroup.Scope{}, err
	}
	return p, cgroup.Scope{
		Slice:       spec.Slice,
		FallbackPID: p.pid(),
		SHMDir:      spec.SHMDir,
		StartedAt:   time.Now(),
	}, nil
}

// startPosixPTY opens a pseudo-terminal pair (ptmx_*.go) and starts argv as
// a session leader that adopts the slave as its controlling terminal.
func startPosixPTY(argv []string, dir string, env []string, cols, rows int) (*posixPTY, error) {
	fd, slaveName, err := openPTMX()
	if err != nil {
		return nil, err
	}
	slave, err := os.OpenFile(slaveName, os.O_RDWR|syscall.O_NOCTTY, 0)
	if err != nil {
		unix.Close(fd)
		return nil, err
	}
	defer slave.Close()
	ws := &unix.Winsize{Row: uint16(rows), Col: uint16(cols)}
	if err := unix.IoctlSetWinsize(int(slave.Fd()), unix.TIOCSWINSZ, ws); err != nil {
		unix.Close(fd)
		return nil, err
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir, cmd.Env = dir, env
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	if err := cmd.Start(); err != nil {
		unix.Close(fd)
		return nil, err
	}
	unix.SetNonblock(fd, true) //nolint:errcheck // lets Close interrupt a blocked read
	return &posixPTY{cmd: cmd, master: os.NewFile(uintptr(fd), "/dev/ptmx")}, nil
}

func (p *posixPTY) pid() int           { return p.cmd.Process.Pid }
func (p *posixPTY) command() *exec.Cmd { return p.cmd }
func (p *posixPTY) close()             { p.master.Close() }

func (p *posixPTY) read(buf []byte) (int, error) {
	n, err := p.master.Read(buf)
	if errors.Is(err, syscall.EIO) {
		err = os.ErrClosed // the slave side is gone: EOF
	}
	return n, err
}

func (p *posixPTY) write(data []byte) error {
	_, err := p.master.Write(data)
	return err
}

func (p *posixPTY) resize(cols, rows int) error {
	conn, err := p.master.SyscallConn()
	if err != nil {
		return err
	}
	var ioErr error
	err = conn.Control(func(fd uintptr) {
		ioErr = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Row: uint16(rows), Col: uint16(cols)})
	})
	if err != nil {
		return err
	}
	return ioErr
}

// ------------------------------------------------- interactive shells

// shellPTY adapts posixPTY to ptyConn (shell.go).
type shellPTY struct{ *posixPTY }

func openShellPTY(argv []string, dir string, env []string, cols, rows int) (ptyConn, error) {
	p, err := startPosixPTY(argv, dir, env, cols, rows)
	if err != nil {
		return nil, err
	}
	return shellPTY{p}, nil
}

func (s shellPTY) Read(b []byte) (int, error)  { return s.read(b) }
func (s shellPTY) Write(b []byte) (int, error) { return s.master.Write(b) }
func (s shellPTY) Resize(cols, rows int) error { return s.resize(cols, rows) }
func (s shellPTY) Pid() int                    { return s.pid() }
func (s shellPTY) Close() error                { return s.master.Close() }

func (s shellPTY) Wait() int {
	state, _ := s.cmd.Process.Wait()
	if state == nil {
		return -1
	}
	return procx.ExitCode(state)
}

// Kill hangs up the shell's session like closing a terminal window: SIGHUP
// to its process group (a shell passes it on to its jobs), then SIGKILL
// for whatever is still there after a grace period (confirming the whole
// process group is gone, not just the leader PID).
func (s shellPTY) Kill(grace time.Duration) {
	pid := s.pid()
	if pid <= 1 {
		return
	}
	syscall.Kill(-pid, syscall.SIGHUP) //nolint:errcheck
	syscall.Kill(pid, syscall.SIGHUP)  //nolint:errcheck
	bothGone := func() bool {
		return syscall.Kill(-pid, 0) == syscall.ESRCH && syscall.Kill(pid, 0) == syscall.ESRCH
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if bothGone() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	syscall.Kill(-pid, syscall.SIGKILL) //nolint:errcheck
	syscall.Kill(pid, syscall.SIGKILL)  //nolint:errcheck
	confirm := time.Now().Add(time.Second)
	for time.Now().Before(confirm) && !bothGone() {
		time.Sleep(25 * time.Millisecond)
	}
}
