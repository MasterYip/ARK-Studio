// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAgentTokenProjectCaps(t *testing.T) {
	if got := TokenProjectCap("settings:write"); got != PermissionRank["read"] {
		t.Fatalf("settings:write project cap = %d, want read", got)
	}
	if got := TokenProjectCap("admin"); got != PermissionRank["admin"] {
		t.Fatalf("admin project cap = %d, want admin", got)
	}
	if got := TokenProjectCap("write"); got != PermissionRank["write"] {
		t.Fatalf("write project cap = %d, want write", got)
	}
	if got := TokenSetupRank("settings:write"); got < PermissionRank["write"] {
		t.Fatalf("settings:write setup rank = %d, want at least write", got)
	}
}

func TestAdminTokenRequiresOrgAdmin(t *testing.T) {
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
	if len(AvatarColors) == 0 {
		AvatarColors = []string{"#4f46e5"}
	}
	if _, err := m.CreateUser(ctx, "owner", pyjson.NewObject(
		"username", "member", "password", "Member-Pass-77", "role", "member")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateAgentToken(ctx, "member", pyjson.NewObject("scope", "admin")); err == nil {
		t.Fatal("member must not mint an admin-scoped token")
	}
	if _, err := m.CreateAgentToken(ctx, "owner", pyjson.NewObject("scope", "admin")); err != nil {
		t.Fatalf("owner admin token: %v", err)
	}
}
