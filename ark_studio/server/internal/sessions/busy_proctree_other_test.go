// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build !linux && !darwin && !windows

package sessions

import (
	"os/exec"
	"testing"
)

func spawnNestedBgChild(t *testing.T) (*exec.Cmd, string, func()) {
	t.Helper()
	t.Skip("real OS proctree inspection is implemented for linux, darwin, and windows")
	return nil, "", func() {}
}

func killProcessForTest(int) {}
