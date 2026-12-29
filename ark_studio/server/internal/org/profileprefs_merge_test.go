// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestProfilePrefsMergesStickyNotesAndOfficialPlugins(t *testing.T) {
	t.Parallel()
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := m.Bootstrap(ctx, "owner", hash, false, nil); err != nil {
		t.Fatal(err)
	}

	// Device A pins in prj_a and enables sticky-notes.
	if _, err := m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject(
			"sticky_notes", pyjson.NewObject("prj_a", pyjson.NewObject("version", int64(1), "items", []any{
				pyjson.NewObject("uid", "T-0101", "title", "Course note"),
			})),
			"official_plugins", pyjson.NewObject("sticky-notes", true),
		),
	)); err != nil {
		t.Fatal(err)
	}

	// Device B pins in prj_b and disables auto-research: Device A's entries stay intact.
	updated, err := m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject(
			"sticky_notes", pyjson.NewObject("prj_b", pyjson.NewObject("version", int64(1), "items", []any{
				pyjson.NewObject("uid", "F-0023", "title", "DOPT04"),
			})),
			"official_plugins", pyjson.NewObject("auto-research", false),
		),
	))
	if err != nil {
		t.Fatal(err)
	}
	prefs := updated.Value("prefs").(*pyjson.Object)
	sn := prefs.Value("sticky_notes").(*pyjson.Object)
	if !sn.Has("prj_a") || !sn.Has("prj_b") {
		t.Fatalf("expected both prj_a and prj_b after concurrent merge, got %s", pyjson.Dumps(sn))
	}
	op := prefs.Value("official_plugins").(*pyjson.Object)
	if op.Value("sticky-notes") != true || op.Value("auto-research") != false {
		t.Fatalf("expected both official plugin toggles preserved, got %s", pyjson.Dumps(op))
	}

	// Explicit null entry deletes only prj_a; prj_b remains.
	updated, err = m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject(
			"sticky_notes", pyjson.NewObject("prj_a", nil),
			"official_plugins", pyjson.NewObject("auto-research", nil),
		),
	))
	if err != nil {
		t.Fatal(err)
	}
	prefs = updated.Value("prefs").(*pyjson.Object)
	sn = prefs.Value("sticky_notes").(*pyjson.Object)
	if sn.Has("prj_a") || !sn.Has("prj_b") {
		t.Fatalf("expected prj_a deleted and prj_b preserved, got %s", pyjson.Dumps(sn))
	}
	op = prefs.Value("official_plugins").(*pyjson.Object)
	if op.Has("auto-research") || op.Value("sticky-notes") != true {
		t.Fatalf("expected auto-research cleared and sticky-notes kept, got %s", pyjson.Dumps(op))
	}

	// Top-level null clears both maps cleanly.
	updated, err = m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("sticky_notes", nil, "official_plugins", nil),
	))
	if err != nil {
		t.Fatal(err)
	}
	prefs = updated.Value("prefs").(*pyjson.Object)
	if prefs.Has("sticky_notes") || prefs.Has("official_plugins") {
		t.Fatalf("expected top-level null to clear maps, got %s", pyjson.Dumps(prefs))
	}

	// Invalid official_plugins value returns 400 PROFILE_INVALID.
	if _, err := m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("official_plugins", pyjson.NewObject("sticky-notes", "bad")),
	)); err == nil {
		t.Fatalf("expected PROFILE_INVALID for non-bool official_plugins entry")
	}
}
