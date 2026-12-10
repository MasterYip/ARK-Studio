// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build windows

package sessions

import (
	"os"
	"os/exec"
	"testing"

	"arkstudio/go/internal/platform/procx"
)

func spawnNestedBgChild(t *testing.T) (cmd *exec.Cmd, expectedSubstr string, cleanup func()) {
	t.Helper()
	// Nested cmd.exe wrapping ping.exe tests Windows Toolhelp32 traversal,
	// conhost.exe sidecar plumbing filtering, and wrapper cmd.exe deduplication.
	cmd = exec.Command("cmd.exe", "/d", "/s", "/c", "cmd.exe /d /s /c ping -n 30 127.0.0.1 >nul")
	procx.Isolate(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	return cmd, "ping", func() {
		_ = procx.KillTree(cmd)
		_ = cmd.Wait()
	}
}

func killProcessForTest(pid int) {
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
