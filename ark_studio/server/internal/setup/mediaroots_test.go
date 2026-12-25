// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package setup

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestConfirmedMediaRootsFilteringAndAliases(t *testing.T) {
	e := testEnv(t)
	host := MachineFingerprint()
	if host == "" {
		t.Fatal("empty machine fingerprint")
	}

	root := t.TempDir()
	tsDir := filepath.Join(root, "confirmed-ts")
	storeDir := filepath.Join(root, "confirmed-storage")
	repoDir := filepath.Join(root, "confirmed-repo")
	crossDir := filepath.Join(root, "cross-layer-ts")
	unconfirmedDir := filepath.Join(root, "unconfirmed-ts")
	otherHostDir := filepath.Join(root, "other-host-ts")
	computeDir := filepath.Join(root, "compute-dir")
	trackerDir := filepath.Join(root, "tracker-dir")

	alice := NewViewer(Viewer{User: "alice", Admin: true, CanWrite: true, HostID: host, HostSource: "server"})
	bob := NewViewer(Viewer{User: "bob", CanWrite: true, HostID: host, HostSource: "server"})
	carol := NewViewer(Viewer{User: "carol", CanWrite: true, HostID: host, HostSource: "server"})
	remote := NewViewer(Viewer{User: "alice", Admin: true, CanWrite: true, HostID: "remote-laptop-99", HostSource: "header"})

	// 1. Confirmed project layer: repository + storage + compute + issue-tracker task_space.
	projRaw := pyjson.NewObject("resources", []any{
		pyjson.NewObject("id", "main-repo", "kind", "repository", "name", "Main",
			"details", pyjson.NewObject("role", "primary", "access", "read-write"), "path_or_ref", repoDir),
		pyjson.NewObject("id", "data-store", "kind", "storage", "name", "Data",
			"details", pyjson.NewObject("kind", "artifacts"), "path_or_ref", storeDir),
		pyjson.NewObject("id", "local-gpu", "kind", "compute", "name", "GPU",
			"details", pyjson.NewObject("kind", "local"), "path_or_ref", computeDir),
		pyjson.NewObject("id", "gh-issues", "kind", "task_space", "name", "Tracker",
			"details", pyjson.NewObject("kind", "issue-tracker"), "path_or_ref", trackerDir),
	})
	pr := mustSave(t, e, alice, "project", projRaw, true)
	if _, err := e.ConfirmLayer(alice, "project", "human:alice", str(pr.Value("digest")), ""); err != nil {
		t.Fatal(err)
	}

	// 2. Confirmed user layer (alice): own task_space + location on another host.
	aliceRaw := resourceRaw("my-ts", "task_space", "Alice TS",
		map[string]any{"kind": "ark", "access": "read-write"}, tsDir)
	ar := mustSave(t, e, alice, "user", aliceRaw, true)
	if _, err := e.ConfirmLayer(alice, "user", "human:alice", str(ar.Value("digest")), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.AddLocation(remote, "u:alice/my-ts", otherHostDir, "agent:alice", "remote-laptop-99", "laptop", ""); err != nil {
		t.Fatal(err)
	}

	// 3. Confirmed user layer (bob) defines a task_space; alice's confirmed layer maps it on this host.
	bobRaw := resourceRaw("shared-ts", "task_space", "Shared TS",
		map[string]any{"kind": "other", "access": "read-only"}, "/other/machine/ts")
	bobOther := NewViewer(Viewer{User: "bob", CanWrite: true, HostID: "bob-laptop", HostSource: "header"})
	br := mustSave(t, e, bobOther, "user", bobRaw, true)
	if _, err := e.ConfirmLayer(bob, "user", "human:bob", str(br.Value("digest")), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := e.AddLocation(alice, "u:bob/shared-ts", crossDir, "agent:alice", host, "server", ""); err != nil {
		t.Fatal(err)
	}

	// 4. Proposed (unconfirmed) user layer (carol): must NEVER be returned.
	carolRaw := resourceRaw("draft-ts", "task_space", "Carol Draft",
		map[string]any{"kind": "ark", "access": "read-write"}, unconfirmedDir)
	mustSave(t, e, carol, "user", carolRaw, true)

	got := e.ConfirmedMediaRoots("")
	for _, want := range []string{repoDir, storeDir, tsDir, crossDir} {
		if !slices.Contains(got, want) {
			t.Errorf("missing expected confirmed root %q in %v", want, got)
		}
	}
	for _, deny := range []string{unconfirmedDir, otherHostDir, computeDir, trackerDir, "/other/machine/ts"} {
		if slices.Contains(got, deny) {
			t.Errorf("unexpected root %q in %v", deny, got)
		}
	}

	// 5. Host alias resolves locations stored under an older host id.
	aliasedDir := filepath.Join(root, "aliased-ts")
	oldViewer := NewViewer(Viewer{User: "alice", Admin: true, CanWrite: true, HostID: "old-host-001", HostSource: "header"})
	if _, err := e.AddLocation(oldViewer, "u:alice/my-ts", aliasedDir, "agent:alice", "old-host-001", "old", ""); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(e.ConfirmedMediaRoots(""), aliasedDir) {
		t.Fatalf("unaliased old host path should not be included yet")
	}
	if _, err := e.AddAlias(alice, "old-host-001", "human:alice"); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(e.ConfirmedMediaRoots(""), aliasedDir) {
		t.Fatalf("aliased host path should be included after AddAlias: %v", e.ConfirmedMediaRoots(""))
	}

	// 6. Tampered confirmation digest makes a layer stale -> excluded.
	alicePath := e.userFile("alice")
	rawBytes, err := os.ReadFile(alicePath)
	if err != nil {
		t.Fatal(err)
	}
	doc := mapOf(mustLoads(t, string(rawBytes)))
	doc.Set("confirmation", pyjson.NewObject("by", "human:alice", "at", utcNow(), "digest", "deadbeef00000000", "note", ""))
	if err := os.WriteFile(alicePath, append(pyjson.DumpsIndent(doc, 2), '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	afterTamper := e.ConfirmedMediaRoots("")
	if slices.Contains(afterTamper, tsDir) || slices.Contains(afterTamper, crossDir) {
		t.Fatalf("tampered digest layer must be excluded, got %v", afterTamper)
	}
	if !slices.Contains(afterTamper, repoDir) {
		t.Fatalf("confirmed project layer should remain, got %v", afterTamper)
	}
}

func mustLoads(t *testing.T, s string) any {
	t.Helper()
	v, err := pyjson.Loads(s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}
