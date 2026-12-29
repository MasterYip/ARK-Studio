// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"reflect"
	"testing"

	"arkstudio/go/internal/remoteworker"
)

func TestGroupPulseWorkersAggregatesMultiRootAndUsesLastSeenAt(t *testing.T) {
	t.Parallel()
	workers := []remoteworker.WorkerInfo{
		{
			ID: "pc-a1b2c3d4e501", Name: "workstation-a", Owner: "alice", OS: "windows", Arch: "amd64",
			RootName: "projects", Online: false, ActiveJobs: 1,
			ConnectedAt: "2026-12-27T15:06:42Z", LastSyncAt: "2026-12-27T15:06:42Z",
			LastSeenAt: "2026-12-28T00:55:00Z",
		},
		{
			ID: "pc-a1b2c3d4e501-a3c3d8", Name: "workstation-a", Owner: "alice", OS: "windows", Arch: "amd64",
			RootName: "ARK Studio", Online: true, ActiveJobs: 2,
			ConnectedAt: "2026-12-27T15:06:42Z", LastSeenAt: "2026-12-28T00:58:12Z",
		},
		{
			ID: "pc-a1b2c3d4e501-e720ec", Name: "workstation-a", Owner: "alice", OS: "windows", Arch: "amd64",
			RootName: "Downloads", Online: false, ActiveJobs: 0,
			ConnectedAt: "2026-12-28T00:40:00Z", LastSeenAt: "2026-12-28T00:50:00Z",
		},
		// Named suffix must remain separate.
		{
			ID: "pc-a1b2c3d4e501-backup", Name: "workstation-a-backup", Owner: "alice", OS: "windows", Arch: "amd64",
			RootName: "backup", Online: true, ActiveJobs: 0,
			LastSeenAt: "2026-12-28T00:59:00Z",
		},
		// Same base prefix but different OS must NOT merge.
		{
			ID: "pc-a1b2c3d4e501-abcdef", Name: "workstation-a", Owner: "alice", OS: "linux", Arch: "amd64",
			RootName: "projects", Online: true,
		},
		// Explicit legacy_ids merge guarded by owner+os.
		{
			ID: "pc-a1b2c3d4e502", Name: "Mac", Owner: "alice", OS: "darwin",
			RootName: "projects", Online: true, LegacyIDs: []string{"pc-oldmac"},
			LastSeenAt: "2026-12-28T00:59:59Z",
		},
		{
			ID: "pc-oldmac", Name: "OldMac", Owner: "alice", OS: "darwin",
			RootName: "ARK", Online: false, ActiveJobs: 3,
		},
	}

	got := groupPulseWorkers(workers)
	if len(got) != 4 {
		t.Fatalf("expected 4 grouped devices (workstation-a, workstation-a-backup, linux workstation-a, Mac), got %d: %+v", len(got), got)
	}
	wsA := got[0]
	if wsA.primary.ID != "pc-a1b2c3d4e501" {
		t.Fatalf("expected canonical primary pc-a1b2c3d4e501, got %s", wsA.primary.ID)
	}
	if !wsA.online {
		t.Fatalf("workstation-a must be online when any derived root is online")
	}
	if wsA.activeJobs != 3 {
		t.Fatalf("workstation-a activeJobs = %d, want 3", wsA.activeJobs)
	}
	wantRoots := []string{"projects", "ARK Studio", "Downloads"}
	if !reflect.DeepEqual(wsA.roots, wantRoots) {
		t.Fatalf("workstation-a roots = %v, want %v", wsA.roots, wantRoots)
	}
	if wsA.lastSeenAt != "2026-12-28T00:58:12Z" {
		t.Fatalf("workstation-a lastSeenAt = %q, want 2026-12-28T00:58:12Z", wsA.lastSeenAt)
	}
	macDev := got[3]
	if macDev.primary.ID != "pc-a1b2c3d4e502" || macDev.activeJobs != 3 || !macDev.online {
		t.Fatalf("unexpected Mac legacy merge: %+v", macDev)
	}
}
