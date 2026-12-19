// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package workspace

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"arkstudio/go/internal/platform/procx"
)

func assistantPTYShellArgv(command string) []string {
	return []string{"/bin/sh", "-c", command}
}

func runAssistantDirectArgv(ctx context.Context, argv []string, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return ExecShellResult{ExitCode: -1}, errors.New("empty command argv")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	return runAssistantCmd(ctx, cmd, cwd, env, timeout, maxOut)
}

func runAssistantNonPTY(ctx context.Context, command, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	cmd := exec.Command("/bin/sh", "-c", command)
	return runAssistantCmd(ctx, cmd, cwd, env, timeout, maxOut)
}

func runAssistantCmd(ctx context.Context, cmd *exec.Cmd, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	cmd.Dir = cwd
	cmd.Env = env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if cmd.Cancel != nil {
		cmd.Cancel = func() error {
			if cmd.Process != nil {
				procx.GracefulKillTree(cmd.Process.Pid, 1500*time.Millisecond)
			}
			return nil
		}
		cmd.WaitDelay = 2 * time.Second
	}

	budget := &sharedBudget{remaining: maxOut}
	stdoutW := &boundedWriter{budget: budget}
	stderrW := &boundedWriter{budget: budget}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	if err := cmd.Start(); err != nil {
		return ExecShellResult{ExitCode: -1}, err
	}

	pgid := cmd.Process.Pid
	waitCh := make(chan error, 1)
	go func() {
		waitCh <- cmd.Wait()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	timedOut := false
	var waitErr error
	select {
	case waitErr = <-waitCh:
		// Reclaim any residual process-group descendants left after leader exit.
		if pgid > 1 && syscall.Kill(-pgid, 0) != syscall.ESRCH {
			procx.GracefulKillTree(pgid, time.Second)
		}
	case <-timer.C:
		timedOut = true
		procx.GracefulKillTree(pgid, 1500*time.Millisecond)
		select {
		case waitErr = <-waitCh:
		case <-time.After(2 * time.Second):
		}
	case <-ctx.Done():
		timedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		procx.GracefulKillTree(pgid, 1500*time.Millisecond)
		select {
		case waitErr = <-waitCh:
		case <-time.After(2 * time.Second):
		}
	}

	exitCode := 0
	if timedOut {
		exitCode = -1
	} else if cmd.ProcessState != nil {
		exitCode = procx.ExitCode(cmd.ProcessState)
	} else if waitErr != nil {
		exitCode = -1
	}
	return ExecShellResult{
		ExitCode:  exitCode,
		TimedOut:  timedOut,
		Stdout:    strings.ToValidUTF8(stdoutW.String(), ""),
		Stderr:    strings.ToValidUTF8(stderrW.String(), ""),
		Truncated: budget.isTruncated(),
	}, nil
}
