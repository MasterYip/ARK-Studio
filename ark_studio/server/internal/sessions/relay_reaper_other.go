// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

//go:build !linux && !windows

package sessions

// startOrphanReaper is a no-op off Linux: the relay is no subreaper there, so
// orphans of the agent go to init (see relay_reaper_linux.go).
func startOrphanReaper(int) (agentWaited func()) { return func() {} }
