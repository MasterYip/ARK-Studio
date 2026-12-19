// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package workspace

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/platform/procx"
)

const (
	// DefaultAssistantShellMaxOutput caps combined stdout+stderr returned by
	// controlled Assistant shell execution (T-0597).
	DefaultAssistantShellMaxOutput = 64 * 1024
)

// ExecShellOptions configures one controlled Assistant shell execution.
type ExecShellOptions struct {
	Command   string
	Argv      []string // when non-empty and !PTY, execute directly without /bin/sh -c
	Cwd       string
	Timeout   time.Duration
	PTY       bool
	MaxOutput int
	Env       []string
}

// ExecShellResult is the structured result of RunAssistantShell.
type ExecShellResult struct {
	ExitCode   int
	TimedOut   bool
	PTY        bool
	Cwd        string
	DurationMs int64
	Stdout     string
	Stderr     string
	Truncated  bool
}

type sharedBudget struct {
	mu        sync.Mutex
	remaining int
	truncated bool
}

func (b *sharedBudget) take(n int) int {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.remaining <= 0 {
		if n > 0 {
			b.truncated = true
		}
		return 0
	}
	if n > b.remaining {
		take := b.remaining
		b.remaining = 0
		b.truncated = true
		return take
	}
	b.remaining -= n
	return n
}

func (b *sharedBudget) isTruncated() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.truncated
}

type boundedWriter struct {
	budget *sharedBudget
	buf    bytes.Buffer
}

func (w *boundedWriter) Write(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	w.budget.mu.Lock()
	defer w.budget.mu.Unlock()
	if w.budget.remaining <= 0 {
		w.budget.truncated = true
		return len(p), nil
	}
	take := len(p)
	if take > w.budget.remaining {
		take = w.budget.remaining
		w.budget.truncated = true
	}
	w.budget.remaining -= take
	if take > 0 {
		w.buf.Write(p[:take])
	}
	return len(p), nil
}

func (w *boundedWriter) String() string {
	w.budget.mu.Lock()
	defer w.budget.mu.Unlock()
	return w.buf.String()
}

// RunAssistantShell executes a single command with either piped stdio (with
// process-group cleanup on timeout) or a pseudo-terminal (PTY), enforcing a
// hard timeout and combined output byte cap.
func RunAssistantShell(ctx context.Context, opt ExecShellOptions) (ExecShellResult, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	maxOut := opt.MaxOutput
	if maxOut <= 0 {
		maxOut = DefaultAssistantShellMaxOutput
	}
	timeout := opt.Timeout
	if timeout <= 0 {
		timeout = 120 * time.Second
	}
	env := opt.Env
	if len(env) == 0 {
		env = assistantShellEnv(opt.PTY)
	}
	start := time.Now()
	if opt.PTY {
		res, err := runAssistantPTY(ctx, opt.Command, opt.Cwd, env, timeout, maxOut)
		res.DurationMs = time.Since(start).Milliseconds()
		res.Cwd = opt.Cwd
		res.PTY = true
		return res, err
	}
	var (
		res ExecShellResult
		err error
	)
	if len(opt.Argv) > 0 {
		res, err = runAssistantDirectArgv(ctx, opt.Argv, opt.Cwd, env, timeout, maxOut)
	} else {
		res, err = runAssistantNonPTY(ctx, opt.Command, opt.Cwd, env, timeout, maxOut)
	}
	res.DurationMs = time.Since(start).Milliseconds()
	res.Cwd = opt.Cwd
	res.PTY = false
	return res, err
}

func assistantShellEnv(usePTY bool) []string {
	env := make([]string, 0, len(os.Environ())+2)
	hasTerm := false
	for _, kv := range os.Environ() {
		// Never leak server agent tokens or session IDs into assistant shell commands.
		if strings.HasPrefix(kv, "ARK_AGENT_TOKEN=") ||
			strings.HasPrefix(kv, "ARK_SERVER_AGENT_TOKEN=") ||
			strings.HasPrefix(kv, "ARK_ORG_SECRET_KEY=") {
			continue
		}
		if strings.HasPrefix(kv, "TERM=") {
			hasTerm = true
		}
		env = append(env, kv)
	}
	if usePTY && !hasTerm {
		env = append(env, "TERM=xterm-256color")
	}
	return env
}

func runAssistantPTY(ctx context.Context, command, cwd string, env []string, timeout time.Duration, maxOut int) (ExecShellResult, error) {
	conn, err := openShellPTY(assistantPTYShellArgv(command), cwd, env, 120, 40)
	if err != nil {
		return ExecShellResult{ExitCode: -1}, err
	}
	budget := &sharedBudget{remaining: maxOut}
	outW := &boundedWriter{budget: budget}

	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		buf := make([]byte, 4096)
		for {
			n, rerr := conn.Read(buf)
			if n > 0 {
				_, _ = outW.Write(buf[:n])
			}
			if rerr != nil {
				if errors.Is(rerr, io.EOF) || errors.Is(rerr, os.ErrClosed) {
					return
				}
				return
			}
		}
	}()

	waitCh := make(chan int, 1)
	go func() {
		waitCh <- conn.Wait()
	}()

	timer := time.NewTimer(timeout)
	defer timer.Stop()

	timedOut := false
	exitCode := -1
	select {
	case exitCode = <-waitCh:
		if pid := conn.Pid(); pid > 1 {
			procx.GracefulKillTree(pid, time.Second)
		}
	case <-timer.C:
		timedOut = true
		conn.Kill(300 * time.Millisecond)
		if pid := conn.Pid(); pid > 1 {
			procx.GracefulKillTree(pid, time.Second)
		}
		_ = conn.Close()
		select {
		case exitCode = <-waitCh:
		case <-time.After(2 * time.Second):
		}
	case <-ctx.Done():
		timedOut = errors.Is(ctx.Err(), context.DeadlineExceeded)
		conn.Kill(300 * time.Millisecond)
		if pid := conn.Pid(); pid > 1 {
			procx.GracefulKillTree(pid, time.Second)
		}
		_ = conn.Close()
		select {
		case exitCode = <-waitCh:
		case <-time.After(2 * time.Second):
		}
	}

	// Allow brief drain of final PTY bytes before closing master fd.
	select {
	case <-readDone:
	case <-time.After(250 * time.Millisecond):
		_ = conn.Close()
		select {
		case <-readDone:
		case <-time.After(500 * time.Millisecond):
		}
	}
	_ = conn.Close()

	return ExecShellResult{
		ExitCode:  exitCode,
		TimedOut:  timedOut,
		Stdout:    strings.ToValidUTF8(outW.String(), ""),
		Stderr:    "",
		Truncated: budget.isTruncated(),
	}, nil
}
