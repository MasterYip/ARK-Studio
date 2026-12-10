// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestSessionIsolationDefaultsOff(t *testing.T) {
	ctx := context.Background()
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := m.Bootstrap(ctx, "owner", hash, false, []*pyjson.Object{}); err != nil {
		t.Fatal(err)
	}
	enforced, err := m.SessionIsolationEnforced(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if enforced {
		t.Fatal("session_linux_isolation should default to false (off)")
	}
	if err := m.SetSessionIsolation(ctx, "owner", true); err != nil {
		t.Fatal(err)
	}
	if enforced, err = m.SessionIsolationEnforced(ctx); err != nil || !enforced {
		t.Fatalf("after opt-in: enforced=%v err=%v", enforced, err)
	}
	if err := m.SetSessionIsolation(ctx, "owner", false); err != nil {
		t.Fatal(err)
	}
	if enforced, err = m.SessionIsolationEnforced(ctx); err != nil || enforced {
		t.Fatalf("after opt-out: enforced=%v err=%v", enforced, err)
	}
}

func TestSessionIsolationMigrationDisablesLegacyOptIn(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "org.sqlite3")
	m, err := Open(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := m.Bootstrap(ctx, "owner", hash, false, []*pyjson.Object{}); err != nil {
		t.Fatal(err)
	}
	if len(AvatarColors) == 0 {
		AvatarColors = []string{"#4f46e5"}
	}
	if _, err := m.CreateUser(ctx, "owner", pyjson.NewObject(
		"username", "member", "password", "Member-Pass-77", "role", "member")); err != nil {
		t.Fatal(err)
	}
	if err := m.SetSessionIsolation(ctx, "owner", true); err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	// Reopening an org that predates the T-0527 opt-in must keep isolation on.
	m, err = Open(path, 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	enforced, err := m.SessionIsolationEnforced(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if enforced {
		t.Fatal("retired session_linux_isolation must be reset to off")
	}
}
