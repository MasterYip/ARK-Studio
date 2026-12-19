// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package blackbox

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

type fakeProject struct {
	id     string
	name   string
	folder string
	rev    string
	db     *sql.DB
}

func newFakeProject(t *testing.T, id, name string) *fakeProject {
	t.Helper()
	dir := t.TempDir()
	p := &fakeProject{id: id, name: name, folder: dir, rev: "rev-1"}
	p.openDB(t)
	if _, err := p.db.Exec(`
		CREATE TABLE units (id INTEGER PRIMARY KEY, title TEXT NOT NULL);
		CREATE TABLE unit_links (id INTEGER PRIMARY KEY, src INTEGER NOT NULL, dst INTEGER NOT NULL);
		INSERT INTO units(id, title) VALUES (1, 'alpha'), (2, 'beta');
		INSERT INTO unit_links(id, src, dst) VALUES (1, 1, 2);
	`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if p.db != nil {
			_ = p.db.Close()
		}
	})
	return p
}

func (p *fakeProject) openDB(t *testing.T) {
	t.Helper()
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(p.folder, "ark.sqlite3")))
	if err != nil {
		t.Fatal(err)
	}
	p.db = db
}

func (p *fakeProject) ID() string                                 { return p.id }
func (p *fakeProject) Name() string                               { return p.name }
func (p *fakeProject) Folder() string                             { return p.folder }
func (p *fakeProject) Revision(_ context.Context) (string, error) { return p.rev, nil }
func (p *fakeProject) Reopen(replace func() error) error {
	if p.db != nil {
		_ = p.db.Close()
		p.db = nil
	}
	if err := replace(); err != nil {
		return err
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(filepath.Join(p.folder, "ark.sqlite3")))
	if err != nil {
		return err
	}
	p.db = db
	p.rev = "rev-restored"
	return nil
}

func TestSafeIDSortPathsAndNewDefaults(t *testing.T) {
	t.Parallel()
	if got := SafeID("prj_123/../../bad name!"); got != "prj_123....badname" {
		t.Fatalf("SafeID = %q, want prj_123....badname", got)
	}
	if got := SafeID("///   !!!"); got != "project" {
		t.Fatalf("SafeID(empty-after-strip) = %q, want project", got)
	}
	if got := SafeID(strings.Repeat("a", 150)); len(got) != 120 {
		t.Fatalf("SafeID(long) len = %d, want 120", len(got))
	}

	// Component-wise ordering: "a/b" precedes "a-b/c" even though '/' > '-' in ASCII.
	paths := []string{"a-b/c", "a/b", "a/a/z", "a/a"}
	SortPaths(paths)
	want := []string{"a/a", "a/a/z", "a/b", "a-b/c"}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("SortPaths = %v, want %v", paths, want)
		}
	}

	bbDefault := New(t.TempDir(), 0, false, nil)
	if bbDefault.Interval != 900 {
		t.Fatalf("default Interval = %v, want 900", bbDefault.Interval)
	}
	bbClamped := New(t.TempDir(), 10, true, nil)
	if bbClamped.Interval != 60 {
		t.Fatalf("clamped Interval = %v, want 60", bbClamped.Interval)
	}
	// Start/Stop lifecycle is safe and idempotent.
	bbDefault.Start() // disabled no-op
	bbClamped.Start()
	bbClamped.Stop()
	bbClamped.Stop()
}

func TestSnapshotListGetAndPeriodicDedup(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newFakeProject(t, "prj_demo", "Demo Project")

	// Seed project.json and assets so Snapshot hashes and records them.
	if err := os.WriteFile(filepath.Join(p.Folder(), "project.json"), []byte(`{"id":"prj_demo"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(p.Folder(), "assets", "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Folder(), "assets", "sub", "img.bin"), []byte("png-bytes"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Disabled vault refuses snapshots.
	disabled := New(t.TempDir(), 60, false, nil)
	if _, err := disabled.Snapshot(ctx, p, "manual", true); err == nil {
		t.Fatal("disabled Snapshot succeeded, want ValueError")
	} else {
		var ve *ValueError
		if !errors.As(err, &ve) {
			t.Fatalf("disabled Snapshot err = %T (%v), want *ValueError", err, err)
		}
	}

	// Missing database returns OSError.
	bb := New(t.TempDir(), 60, true, nil)
	emptyProj := &fakeProject{id: "prj_empty", name: "Empty", folder: t.TempDir(), rev: "r0"}
	if _, err := bb.Snapshot(ctx, emptyProj, "manual", true); err == nil {
		t.Fatal("missing DB Snapshot succeeded, want OSError")
	} else {
		var oe *OSError
		if !errors.As(err, &oe) {
			t.Fatalf("missing DB Snapshot err = %T (%v), want *OSError", err, err)
		}
	}

	// First periodic snapshot creates archive, manifest, project.json, and assets.json.
	snap1, err := bb.Snapshot(ctx, p, "periodic", false)
	if err != nil {
		t.Fatalf("Snapshot(periodic #1): %v", err)
	}
	id1 := pyjson.Str(snap1.Value("id"))
	if id1 == "" || snap1.Value("integrity") != "ok" {
		t.Fatalf("unexpected snap1 manifest: %s", pyjson.Dumps(snap1))
	}
	if snap1.Value("unit_count") != int64(2) || snap1.Value("link_count") != int64(1) || snap1.Value("asset_count") != int64(1) {
		t.Fatalf("unexpected counts in snap1: %s", pyjson.Dumps(snap1))
	}
	snapDir := filepath.Join(bb.Root, SafeID(p.ID()), id1)
	for _, f := range []string{"ark.sqlite3.gz", "manifest.json", "assets.json", "project.json"} {
		if _, err := os.Stat(filepath.Join(snapDir, f)); err != nil {
			t.Fatalf("expected %s in snapshot dir: %v", f, err)
		}
	}

	// Same revision + periodic + !force returns existing snapshot without creating a new one.
	snapDup, err := bb.Snapshot(ctx, p, "periodic", false)
	if err != nil {
		t.Fatalf("Snapshot(periodic dedup): %v", err)
	}
	if pyjson.Str(snapDup.Value("id")) != id1 {
		t.Fatalf("dedup snapshot id = %q, want %q", pyjson.Str(snapDup.Value("id")), id1)
	}
	if got := bb.List(p); len(got) != 1 {
		t.Fatalf("List length after dedup = %d, want 1", len(got))
	}

	// Force snapshot creates a second snapshot (even within the same second via random suffix).
	snap2, err := bb.Snapshot(ctx, p, "periodic", true)
	if err != nil {
		t.Fatalf("Snapshot(forced): %v", err)
	}
	id2 := pyjson.Str(snap2.Value("id"))
	if id2 == id1 {
		t.Fatalf("forced snapshot reused id %q", id1)
	}
	if got := bb.List(p); len(got) != 2 {
		t.Fatalf("List length after forced snapshot = %d, want 2", len(got))
	}

	// Get finds existing snapshot and rejects unknown/traversal IDs.
	gotObj, ok := bb.Get(p, id1)
	if !ok || pyjson.Str(gotObj.Value("id")) != id1 {
		t.Fatalf("Get(%q) = (%v, %v)", id1, gotObj, ok)
	}
	if _, ok := bb.Get(p, "../does-not-exist"); ok {
		t.Fatal("Get(nonexistent) = true, want false")
	}

	// Hidden/incomplete directories are ignored by List.
	_ = os.MkdirAll(filepath.Join(bb.Root, SafeID(p.ID()), ".tmp-incomplete"), 0o755)
	_ = os.MkdirAll(filepath.Join(bb.Root, SafeID(p.ID()), "no-manifest"), 0o755)
	if got := bb.List(p); len(got) != 2 {
		t.Fatalf("List included invalid dirs: len = %d, want 2", len(got))
	}
}

func TestRestoreRollbackAndErrors(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := newFakeProject(t, "prj_restore", "Restore Project")
	bb := New(t.TempDir(), 60, true, nil)

	// Disabled vault refuses restore.
	disabled := New(t.TempDir(), 60, false, nil)
	if _, err := disabled.Restore(ctx, p, "any"); err == nil {
		t.Fatal("disabled Restore succeeded, want ValueError")
	} else {
		var ve *ValueError
		if !errors.As(err, &ve) {
			t.Fatalf("disabled Restore err = %T, want *ValueError", err)
		}
	}

	// Missing snapshot returns OSError.
	if _, err := bb.Restore(ctx, p, "missing-snap"); err == nil {
		t.Fatal("Restore(missing) succeeded, want OSError")
	} else {
		var oe *OSError
		if !errors.As(err, &oe) {
			t.Fatalf("Restore(missing) err = %T, want *OSError", err)
		}
	}

	// Capture baseline snapshot (2 units).
	baseSnap, err := bb.Snapshot(ctx, p, "manual", true)
	if err != nil {
		t.Fatalf("baseline Snapshot: %v", err)
	}
	baseID := pyjson.Str(baseSnap.Value("id"))

	// Mutate DB to 3 units and leave stale -wal/-shm sidecars.
	if _, err := p.db.Exec(`INSERT INTO units(id, title) VALUES (3, 'gamma')`); err != nil {
		t.Fatal(err)
	}
	p.rev = "rev-2"
	walPath := filepath.Join(p.Folder(), "ark.sqlite3-wal")
	shmPath := filepath.Join(p.Folder(), "ark.sqlite3-shm")
	_ = os.WriteFile(walPath, []byte("stale-wal"), 0o644)
	_ = os.WriteFile(shmPath, []byte("stale-shm"), 0o644)

	// Corrupt snapshot archive fails cleanly without touching live DB.
	corruptSnap, err := bb.Snapshot(ctx, p, "manual", true)
	if err != nil {
		t.Fatal(err)
	}
	corruptID := pyjson.Str(corruptSnap.Value("id"))
	corruptArchive := filepath.Join(bb.Root, SafeID(p.ID()), corruptID, "ark.sqlite3.gz")
	if err := os.WriteFile(corruptArchive, []byte("not-a-gzip-stream"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bb.Restore(ctx, p, corruptID); err == nil {
		t.Fatal("Restore(corrupt archive) succeeded, want error")
	}

	// Restore back to baseline snapshot.
	res, err := bb.Restore(ctx, p, baseID)
	if err != nil {
		t.Fatalf("Restore(baseID): %v", err)
	}
	if pyjson.Str(res.Value("revision")) != "rev-restored" {
		t.Fatalf("Restore revision = %v, want rev-restored", res.Value("revision"))
	}

	// Verify DB rolled back to 2 units and stale -wal/-shm were cleaned up.
	var count int
	if err := p.db.QueryRow(`SELECT COUNT(*) FROM units`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("restored units count = %d, want 2", count)
	}
	if _, err := os.Stat(walPath); !os.IsNotExist(err) {
		t.Fatalf("expected -wal to be removed during Restore, stat err=%v", err)
	}
	if _, err := os.Stat(shmPath); !os.IsNotExist(err) {
		t.Fatalf("expected -shm to be removed during Restore, stat err=%v", err)
	}

	// Verify a pre-restore safety snapshot was taken automatically.
	foundPreRestore := false
	for _, item := range bb.List(p) {
		if item.(*pyjson.Object).Value("reason") == "pre-restore" {
			foundPreRestore = true
			break
		}
	}
	if !foundPreRestore {
		t.Fatal("expected pre-restore safety snapshot to be created")
	}
}

func TestPruneRetentionPolicy(t *testing.T) {
	t.Parallel()
	bb := New(t.TempDir(), 60, true, nil)
	p := &fakeProject{id: "prj_prune", name: "Prune", folder: t.TempDir()}
	root := bb.projectRoot(p)

	mkSnap := func(name, reason, createdAt string) {
		t.Helper()
		dir := filepath.Join(root, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		m := pyjson.NewObject("reason", reason, "created_at", createdAt)
		if err := writeJSON(filepath.Join(dir, "manifest.json"), m); err != nil {
			t.Fatal(err)
		}
	}

	// 15 periodic snapshots in the same hour: only the newest 12 should survive.
	for i := 1; i <= 15; i++ {
		mkSnap(fmt.Sprintf("20261216T10%02d00Z-periodic", i), "periodic", fmt.Sprintf("2026-12-16T10:%02d:00Z", i))
	}
	// An older pre-agent snapshot (same hour) must be kept by the pre-agent quota.
	mkSnap("20261216T100001Z-pre-agent", "pre-agent", "2026-12-16T10:00:01Z")
	// An older periodic snapshot from a different day must be kept by the daily/hourly buckets.
	mkSnap("20261215T090000Z-periodic", "periodic", "2026-12-15T09:00:00Z")

	bb.prune(p)

	kept := map[string]bool{}
	for _, item := range bb.List(p) {
		kept[pyjson.Str(item.(*pyjson.Object).Value("id"))] = true
	}
	if !kept["20261216T100001Z-pre-agent"] {
		t.Error("pre-agent snapshot was unexpectedly pruned")
	}
	if !kept["20261215T090000Z-periodic"] {
		t.Error("prior-day periodic snapshot was unexpectedly pruned")
	}
	// Newest 12 of the 15 same-hour periodic snapshots (04..15) survive; 01..03 are pruned.
	for i := 4; i <= 15; i++ {
		id := fmt.Sprintf("20261216T10%02d00Z-periodic", i)
		if !kept[id] {
			t.Errorf("recent snapshot %s was pruned", id)
		}
	}
	for i := 1; i <= 3; i++ {
		id := fmt.Sprintf("20261216T10%02d00Z-periodic", i)
		if kept[id] {
			t.Errorf("old same-hour snapshot %s should have been pruned", id)
		}
	}
}
