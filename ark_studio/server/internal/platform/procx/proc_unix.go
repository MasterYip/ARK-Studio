// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package procx

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"
)

// isolate puts the child in its own process group.
func isolate(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }

// killTree signals the whole process group.
func killTree(cmd *exec.Cmd) error {
	if cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	if pid > 1 && pid != syscall.Getpgrp() {
		_ = syscall.Kill(-pid, syscall.SIGKILL)
	}
	if err := cmd.Process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
		return err
	}
	return nil
}

func setCmdLine(*exec.Cmd, string) {}

func hideWindow(*exec.Cmd) {}

func setArgvCmdline(*exec.Cmd, []string) {}

func errnoText(errno syscall.Errno) string {
	return "[Errno " + itoa(int(errno)) + "] " + errno.Error()
}

// WinErrorText is only meaningful on Windows.
func WinErrorText(int) string { return "" }

func exitCode(state *os.ProcessState) int {
	if ws, ok := state.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
		return -int(ws.Signal())
	}
	return state.ExitCode()
}

func killProcessTree(pid int) {
	_ = gracefulKillTree(pid, 4*time.Second)
}

func gracefulKillTree(pid int, grace time.Duration) bool {
	if pid <= 1 || pid == os.Getpid() {
		return true
	}
	if grace <= 0 {
		grace = 4 * time.Second
	}
	selfPgrp := syscall.Getpgrp()
	pgid, err := syscall.Getpgid(pid)
	if err != nil {
		// Leader already exited; still probe whether -pid process group has survivors.
		if pid != selfPgrp && syscall.Kill(-pid, 0) != syscall.ESRCH {
			pgid = pid
		} else {
			return true
		}
	}
	if pgid <= 1 || pgid == selfPgrp {
		if err := syscall.Kill(pid, syscall.SIGTERM); errors.Is(err, syscall.ESRCH) {
			return true
		}
		if waitGoneFor(grace, func() error { return syscall.Kill(pid, 0) }) {
			return true
		}
		_ = syscall.Kill(pid, syscall.SIGKILL)
		return waitGoneFor(2*time.Second, func() error { return syscall.Kill(pid, 0) })
	}
	if err := syscall.Kill(-pgid, syscall.SIGTERM); err != nil {
		if errors.Is(err, syscall.ESRCH) && syscall.Kill(pid, 0) == syscall.ESRCH {
			return true
		}
		if errors.Is(err, syscall.EPERM) {
			_ = syscall.Kill(pid, syscall.SIGTERM)
			if waitGoneFor(grace, func() error { return syscall.Kill(pid, 0) }) {
				return true
			}
			_ = syscall.Kill(pid, syscall.SIGKILL)
			return waitGoneFor(2*time.Second, func() error { return syscall.Kill(pid, 0) })
		}
	}
	bothGone := func() error {
		if err := syscall.Kill(-pgid, 0); err != syscall.ESRCH {
			return err
		}
		return syscall.Kill(pid, 0)
	}
	if waitGoneFor(grace, bothGone) {
		return true
	}
	_ = syscall.Kill(-pgid, syscall.SIGKILL)
	_ = syscall.Kill(pid, syscall.SIGKILL)
	return waitGoneFor(2*time.Second, bothGone)
}

func waitGoneFor(timeout time.Duration, probe func() error) bool {
	deadline := time.Now().Add(timeout)
	for {
		if err := probe(); errors.Is(err, syscall.ESRCH) {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(50 * time.Millisecond)
	}
}
