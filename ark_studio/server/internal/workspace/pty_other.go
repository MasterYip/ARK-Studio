// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !darwin && !windows

package workspace

import (
	"errors"
	"os/exec"

	"arkstudio/go/internal/platform/cgroup"
)

// PTYAvailability reports no PTY backend on this platform.
func PTYAvailability() PTYInfo {
	return PTYInfo{
		Reason: "the Go server has no PTY backend on this platform",
		Hint:   "The stdio terminal keeps working. Interactive PTY terminals need ark-server on Linux.",
	}
}

type ptyProcess interface {
	handle
	read(buf []byte) (int, error)
	command() *exec.Cmd
}

func startPTY(string, string, []string, int, int) (ptyProcess, error) {
	return nil, errors.New("no PTY backend")
}

func startScopedPTY(cgroup.Spec, string, string, []string, int, int) (ptyProcess, cgroup.Scope, error) {
	return nil, cgroup.Scope{}, errors.New("no PTY backend")
}

func openShellPTY([]string, string, []string, int, int) (ptyConn, error) {
	return nil, errors.New("this platform has no pseudo-terminal support")
}
