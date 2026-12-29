// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package procx

import (
	"os/exec"
	"syscall"
	"testing"
)

func TestSetArgvCmdline(t *testing.T) {
	cmd := exec.Command("x")
	SetArgvCmdline(cmd, []string{"a b", `c"d`})
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CmdLine != `"a b" c\"d` {
		t.Fatalf("CmdLine = %+v", cmd.SysProcAttr)
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 || !cmd.SysProcAttr.HideWindow {
		t.Fatalf("SetArgvCmdline must hide console window on Windows: %+v", cmd.SysProcAttr)
	}
}

func TestHideWindowAndIsolateSuppressConsole(t *testing.T) {
	cmd := exec.Command("cmd", "/C", "echo ok")
	HideWindow(cmd)
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&createNoWindow == 0 || !cmd.SysProcAttr.HideWindow {
		t.Fatalf("HideWindow must set CREATE_NO_WINDOW and HideWindow: %+v", cmd.SysProcAttr)
	}

	iso := exec.Command("cmd", "/C", "echo ok")
	Isolate(iso)
	wantFlags := uint32(createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP)
	if iso.SysProcAttr == nil || iso.SysProcAttr.CreationFlags&wantFlags != wantFlags || !iso.SysProcAttr.HideWindow {
		t.Fatalf("Isolate must set CREATE_NO_WINDOW|CREATE_NEW_PROCESS_GROUP and HideWindow: %+v", iso.SysProcAttr)
	}
}
