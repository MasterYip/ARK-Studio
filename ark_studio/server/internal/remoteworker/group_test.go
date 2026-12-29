// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package remoteworker

import (
	"reflect"
	"testing"
)

func TestGroupWorkersAndCrossRootRouting(t *testing.T) {
	t.Parallel()
	wsProj := WorkerInfo{
		ID: "pc-a1b2c3d4e501", Name: "workstation-a", Owner: "bob", OS: "windows", Arch: "amd64",
		RootName: "projects", Online: true, AllowExec: false, ReadOnly: true, ActiveJobs: 1, SyncedFiles: 364,
		ClientVersion: "2.5.0",
		ConnectedAt:   "2026-12-27T15:06:42Z", LastSeenAt: "2026-12-28T01:00:00Z",
		Capabilities: &ComputeCapabilities{WorkRoots: []string{`C:\work\ARK Studio\projects`}},
	}
	wsStudio := WorkerInfo{
		ID: "pc-a1b2c3d4e501-a3c3d8", Name: "workstation-a", Owner: "bob", OS: "windows", Arch: "amd64",
		RootName: "ARK Studio", Online: true, AllowExec: true, ReadOnly: false, ActiveJobs: 2, SyncedFiles: 520,
		ClientVersion: "2.5.2",
		ConnectedAt:   "2026-12-27T15:06:42Z", LastSeenAt: "2026-12-28T01:05:00Z",
		Capabilities: &ComputeCapabilities{WorkRoots: []string{`C:\work\ARK Studio`}},
	}
	wsBackup := WorkerInfo{
		ID: "pc-a1b2c3d4e501-backup", Name: "workstation-a-backup", Owner: "bob", OS: "windows", Arch: "amd64",
		RootName: "backup", Online: true, AllowExec: false,
	}
	otherOwner := WorkerInfo{
		ID: "pc-a1b2c3d4e501-abcdef", Name: "workstation-a", Owner: "alice", OS: "windows", Arch: "amd64",
		RootName: "other", Online: true, AllowExec: true,
	}

	grouped := GroupWorkers([]WorkerInfo{wsProj, wsStudio, wsBackup, otherOwner})
	if len(grouped) != 3 {
		t.Fatalf("expected 3 groups (workstation-a, workstation-a-backup, alice workstation-a), got %d", len(grouped))
	}
	g := grouped[0]
	if g.Primary.ID != wsProj.ID || !g.Online || !g.AllowExec || g.AllOnlineReadOnly {
		t.Fatalf("unexpected group flags: %+v", g)
	}
	if g.ActiveJobs != 3 || g.SyncedFiles != 884 || g.HighestVersion != "2.5.2" {
		t.Fatalf("unexpected rollups: jobs=%d files=%d ver=%s", g.ActiveJobs, g.SyncedFiles, g.HighestVersion)
	}
	if g.LastSeenAt != "2026-12-28T01:05:00Z" {
		t.Fatalf("expected latest LastSeenAt, got %s", g.LastSeenAt)
	}
	if !reflect.DeepEqual(g.Roots, []string{"projects", "ARK Studio"}) {
		t.Fatalf("unexpected roots: %v", g.Roots)
	}

	// Exec routes from primary (allow_exec=false) to online sibling (allow_exec=true).
	if got := ResolveExecTarget(g, wsProj.ID, "", nil); got != wsStudio.ID {
		t.Fatalf("ResolveExecTarget = %s, want %s", got, wsStudio.ID)
	}
	// FS write to projects must NOT choose read-only primary; falls back to writable sibling covering parent C:\work\ARK Studio.
	if got := ResolveFSTarget(g, wsProj.ID, `c:/work/ark studio/projects/a.txt`, true, nil); got != wsStudio.ID {
		t.Fatalf("ResolveFSTarget write = %s, want writable covering sibling %s", got, wsStudio.ID)
	}
	// FS read on primary's own root keeps primary.
	if got := ResolveFSTarget(g, wsProj.ID, `C:\work\ARK Studio\projects\a.txt`, false, nil); got != wsProj.ID {
		t.Fatalf("ResolveFSTarget read own root = %s, want %s", got, wsProj.ID)
	}
	// Path outside every sibling root stays on requestedID (so error reports outside allowed roots).
	if got := ResolveFSTarget(g, wsProj.ID, `C:\Windows\System32\cmd.exe`, false, nil); got != wsProj.ID {
		t.Fatalf("ResolveFSTarget outside = %s, want %s", got, wsProj.ID)
	}
	// Prefix boundary check: C:\work\ARK Studio2 must NOT match C:\work\ARK Studio.
	if WorkerCoversPath(wsStudio, `C:\work\ARK Studio2\x`) {
		t.Fatalf("prefix boundary violated for sibling directory")
	}
}
