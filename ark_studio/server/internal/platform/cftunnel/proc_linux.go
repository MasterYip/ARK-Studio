// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build linux

package cftunnel

import (
	"os/exec"
	"syscall"
)

// prepare asks the kernel to end cloudflared when ark-server dies.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Pdeathsig: syscall.SIGTERM}
}

func adopt(*exec.Cmd) {}
