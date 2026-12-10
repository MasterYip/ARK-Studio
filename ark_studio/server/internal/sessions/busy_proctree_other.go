// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
//go:build !linux && !darwin && !windows

package sessions

func processAlive(pid int) bool { return pid > 0 }

func inspectSessionProcessTree(rootPID int) proctreeSnapshot {
	return proctreeSnapshot{}
}
