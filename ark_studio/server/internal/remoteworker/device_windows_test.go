// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package remoteworker

import (
	"context"
	"os/exec"
	"syscall"
	"testing"
)

func TestDeviceShellCmdAndDetachHideWindow(t *testing.T) {
	const createNoWindow = 0x08000000
	cmd := newDeviceShellCmd(context.Background(), "echo silent-ok")
	if cmd.SysProcAttr == nil || cmd.SysProcAttr.CreationFlags&createNoWindow == 0 || !cmd.SysProcAttr.HideWindow {
		t.Fatalf("newDeviceShellCmd must suppress Windows console popup: %+v", cmd.SysProcAttr)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("run hidden cmd: %v (%s)", err, string(out))
	}

	comp := exec.Command("cmd", "/C", "echo compute-ok")
	detachProcessGroup(comp)
	want := uint32(createNoWindow | syscall.CREATE_NEW_PROCESS_GROUP)
	if comp.SysProcAttr == nil || comp.SysProcAttr.CreationFlags&want != want || !comp.SysProcAttr.HideWindow {
		t.Fatalf("detachProcessGroup must set CREATE_NO_WINDOW|CREATE_NEW_PROCESS_GROUP and HideWindow: %+v", comp.SysProcAttr)
	}
}
