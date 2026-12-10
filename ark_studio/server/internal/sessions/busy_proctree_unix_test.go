// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build linux || darwin

package sessions

import (
	"os/exec"
	"syscall"
	"testing"
)

func spawnNestedBgChild(t *testing.T) (cmd *exec.Cmd, expectedSubstr string, cleanup func()) {
	t.Helper()
	cmd = exec.Command("sh", "-c", "sh -c 'sleep 30' & echo $! ; wait")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, "sleep", func() {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		_ = cmd.Wait()
	}
}

func killProcessForTest(pid int) {
	_ = syscall.Kill(pid, syscall.SIGKILL)
}
