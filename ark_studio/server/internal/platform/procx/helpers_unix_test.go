// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !windows

package procx

import (
	"os/exec"
	"syscall"
	"testing"
	"time"
)

func TestGracefulKillTreeEscalatesAndConfirms(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `trap "" TERM; sleep 300 & wait`)
	Isolate(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	go func() { _ = cmd.Wait() }()
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
	time.Sleep(100 * time.Millisecond)

	if !GracefulKillTree(pid, 200*time.Millisecond) {
		t.Fatalf("GracefulKillTree(%d) failed to confirm exit", pid)
	}
	if err := syscall.Kill(-pid, 0); err != syscall.ESRCH {
		t.Fatalf("process group -%d survived GracefulKillTree (err=%v)", pid, err)
	}
}
