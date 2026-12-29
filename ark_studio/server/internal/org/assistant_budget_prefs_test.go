// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAssistantTaskBudgetPrefsSaveAndRead(t *testing.T) {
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

	updated, err := m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("assistant_task_budget", pyjson.NewObject("tier", "high")),
	))
	if err != nil {
		t.Fatalf("save object failed: %v", err)
	}
	prefs := updated.Value("prefs").(*pyjson.Object)
	if b, ok := prefs.Value("assistant_task_budget").(*pyjson.Object); !ok || b.Value("tier") != "high" {
		t.Fatalf("unexpected updated prefs: %s", pyjson.Dumps(prefs))
	}

	prof, err := m.Profile(ctx, "owner")
	if err != nil {
		t.Fatal(err)
	}
	readPrefs := prof.Value("prefs").(*pyjson.Object)
	if b, ok := readPrefs.Value("assistant_task_budget").(*pyjson.Object); !ok || b.Value("tier") != "high" {
		t.Fatalf("unexpected persisted prefs: %s", pyjson.Dumps(readPrefs))
	}

	// String tier normalizes to {"tier": "economy"}.
	updated, err = m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("assistant_task_budget", "economy"),
	))
	if err != nil {
		t.Fatalf("save string tier failed: %v", err)
	}
	if b, ok := updated.Value("prefs").(*pyjson.Object).Value("assistant_task_budget").(*pyjson.Object); !ok || b.Value("tier") != "economy" {
		t.Fatalf("expected normalized object tier=economy, got %s", pyjson.Dumps(updated.Value("prefs")))
	}

	// Invalid tier rejected with 400 PROFILE_INVALID.
	if _, err := m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("assistant_task_budget", pyjson.NewObject("tier", "invalid")),
	)); err == nil {
		t.Fatal("expected PROFILE_INVALID for unknown tier")
	}

	// Null clears preference.
	cleared, err := m.UpdateProfile(ctx, "owner", pyjson.NewObject(
		"prefs", pyjson.NewObject("assistant_task_budget", nil),
	))
	if err != nil {
		t.Fatalf("clearing assistant_task_budget with nil failed: %v", err)
	}
	if cleared.Value("prefs").(*pyjson.Object).Has("assistant_task_budget") {
		t.Fatalf("expected assistant_task_budget deleted after null patch, got %s", pyjson.Dumps(cleared.Value("prefs")))
	}
}
