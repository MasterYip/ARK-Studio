// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build windows

package remoteworker

import (
	"os"
	"os/exec"

	"arkstudio/go/internal/platform/procx"
)

func detachProcessGroup(cmd *exec.Cmd) {
	procx.Isolate(cmd)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	_, err := os.FindProcess(pid)
	return err == nil
}

func processGroupAlive(pgid int) bool {
	return processAlive(pgid)
}

func jobProcessGroupAlive(pgid int, _ string) bool {
	return processAlive(pgid)
}

func processAliveForJob(pid int, _ string) bool {
	return processAlive(pid)
}

func terminateProcessGroup(pid int) error {
	if pid <= 0 {
		return nil
	}
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

func killProcessGroup(pid int) error {
	return terminateProcessGroup(pid)
}

func diskFreeStats(path string) (totalGB, freeGB, usedPct float64, ok bool) {
	return 0, 0, 0, false
}
