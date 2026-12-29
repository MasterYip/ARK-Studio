// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package workspace

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"arkstudio/go/internal/platform/procx"
)

func assistantPTYShellArgv(command string) []string {
	return []string{cmdExe(), "/d", "/s", "/c", command}
}

func runAssistantDirectArgv(ctx context.Context, argv []string, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return ExecShellResult{ExitCode: -1}, errors.New("empty command argv")
	}
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...)
	procx.HideWindow(cmd)
	return runAssistantCmd(ctx, cmd, cwd, env, timeout, maxOut)
}

func runAssistantNonPTY(ctx context.Context, command, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	return runAssistantCmd(ctx, shellCommand(command), cwd, env, timeout, maxOut)
}

func runAssistantCmd(ctx context.Context, cmd *exec.Cmd, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	cmd.Dir = cwd
	cmd.Env = env

	budget := &sharedBudget{remaining: maxOut}
	stdoutW := &boundedWriter{budget: budget}
	stderrW := &boundedWriter{budget: budget}
	cmd.Stdout = stdoutW
	cmd.Stderr = stderrW

	if err := cmd.Start(); err != nil {
		return ExecShellResult{ExitCode: -1}, err
	}

	pid := cmd.Process.Pid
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
	case <-timer.C:
		timedOut = true
		procx.KillProcessTree(pid)
		select {
		case waitErr = <-waitCh:
		case <-time.After(2 * time.Second):
		}
	case <-ctx.Done():
		timedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		procx.KillProcessTree(pid)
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
