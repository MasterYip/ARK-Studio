// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"arkstudio/go/internal/platform/procx"
)

func newDeviceShellCmd(ctx context.Context, command string) *exec.Cmd {
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "cmd", "/C", command)
	} else {
		cmd = exec.CommandContext(ctx, "sh", "-c", command)
	}
	procx.HideWindow(cmd)
	return cmd
}

func (c *Client) runAsyncJob(parent context.Context, req ExecStartPayload, enqueue func(string, string, any)) {
	started := time.Now()
	if !c.allowExec() {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{
			JobID:    req.JobID,
			ExitCode: -1,
			Error:    "remote command execution is disabled (--no-exec)",
		})
		return
	}
	workDir, err := c.resolveDeviceWorkDir(req.CwdRel)
	if err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{
			JobID:    req.JobID,
			ExitCode: -1,
			Error:    err.Error(),
		})
		return
	}

	var jobCtx context.Context
	var cancel context.CancelFunc
	if req.TimeoutSec > 0 {
		jobCtx, cancel = context.WithTimeout(parent, time.Duration(req.TimeoutSec)*time.Second)
	} else {
		jobCtx, cancel = context.WithCancel(parent)
	}
	var killedByReq atomic.Bool
	cancelWrap := func() {
		killedByReq.Store(true)
		cancel()
	}

	c.jobsMu.Lock()
	c.jobs[req.JobID] = cancelWrap
	c.jobsMu.Unlock()
	defer func() {
		c.jobsMu.Lock()
		delete(c.jobs, req.JobID)
		c.jobsMu.Unlock()
		cancel()
	}()

	cmd := newDeviceShellCmd(jobCtx, req.Cmd)
	cmd.Dir = workDir
	if len(req.Env) > 0 {
		env := os.Environ()
		for k, v := range req.Env {
			env = append(env, k+"="+v)
		}
		cmd.Env = env
	}

	stdoutPipe, err := cmd.StdoutPipe()
	if err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{JobID: req.JobID, ExitCode: -1, Error: err.Error()})
		return
	}
	stderrPipe, err := cmd.StderrPipe()
	if err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{JobID: req.JobID, ExitCode: -1, Error: err.Error()})
		return
	}
	if err := cmd.Start(); err != nil {
		enqueue(MsgExecExit, req.JobID, ExecExitPayload{JobID: req.JobID, ExitCode: -1, Error: err.Error()})
		return
	}
	enqueue(MsgExecStarted, req.JobID, ExecStartedPayload{JobID: req.JobID, PID: cmd.Process.Pid})

	var wg sync.WaitGroup
	streamPipe := func(name string, r io.Reader) {
		defer wg.Done()
		buf := make([]byte, 8192)
		for {
			n, rerr := r.Read(buf)
			if n > 0 {
				enqueue(MsgExecOutput, req.JobID, ExecOutputPayload{
					JobID:  req.JobID,
					Stream: name,
					Data:   string(buf[:n]),
				})
			}
			if rerr != nil {
				return
			}
		}
	}
	wg.Add(2)
	go streamPipe("stdout", stdoutPipe)
	go streamPipe("stderr", stderrPipe)
	wg.Wait()

	waitErr := cmd.Wait()
	dur := time.Since(started).Milliseconds()
	exitPayload := ExecExitPayload{
		JobID:      req.JobID,
		DurationMS: dur,
	}
	if errors.Is(jobCtx.Err(), context.DeadlineExceeded) {
		exitPayload.TimedOut = true
		exitPayload.ExitCode = -1
		exitPayload.Error = "command timed out"
	} else if killedByReq.Load() {
		exitPayload.Killed = true
		exitPayload.ExitCode = -1
		exitPayload.Error = "killed by request"
	} else if waitErr != nil {
		var exitErr *exec.ExitError
		if errors.As(waitErr, &exitErr) {
			exitPayload.ExitCode = exitErr.ExitCode()
		} else {
			exitPayload.ExitCode = -1
			exitPayload.Error = waitErr.Error()
		}
	}
	enqueue(MsgExecExit, req.JobID, exitPayload)
}

func (c *Client) cancelAllJobs() {
	c.jobsMu.Lock()
	defer c.jobsMu.Unlock()
	for id, cancel := range c.jobs {
		cancel()
		delete(c.jobs, id)
	}
}
