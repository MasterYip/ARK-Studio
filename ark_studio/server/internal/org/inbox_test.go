// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestParseInboxInput(t *testing.T) {
	in, err := ParseInboxInput(pyjson.NewObject("title", "  Buy   GPUs ", "kind", "todo", "source", "InfoHub",
		"source_ref", "unit:9", "due_at", "2026-12-03T10:00:00+08:00", "tags", []any{"ops", " "}))
	if err != nil {
		t.Fatal(err)
	}
	if in.Title != "Buy GPUs" || in.Kind != "task" || in.Source != "infohub" || in.DueAt != "2026-12-03" ||
		in.IdemKey != "infohub:unit:9" || len(in.Tags) != 1 {
		t.Fatalf("%+v", in)
	}
	for _, bad := range []*pyjson.Object{
		pyjson.NewObject(),
		pyjson.NewObject("title", strings.Repeat("x", 201)),
		pyjson.NewObject("title", "x", "kind", "rocket"),
		pyjson.NewObject("title", "x", "source_url", "javascript:alert(1)"),
		pyjson.NewObject("title", "x", "due_at", "soon"),
		pyjson.NewObject("title", "x", "tags", "a,b"),
		pyjson.NewObject("title", 5),
	} {
		if _, err := ParseInboxInput(bad); err == nil {
			t.Errorf("accepted %s", pyjson.Dumps(bad))
		}
	}
}

func TestInboxTokensAndItems(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	if err := m.Bootstrap(ctx, "", "", false, nil); err != nil {
		t.Fatal(err)
	}
	out, err := m.CreateInboxToken(ctx, LocalUsername, "InfoHub", "")
	if err != nil {
		t.Fatal(err)
	}
	secret := pyjson.Str(out.Value("token"))
	tok, ok, err := m.AuthenticateInboxToken(ctx, secret, false)
	if err != nil || !ok || tok.Label != "InfoHub" {
		t.Fatalf("auth: %v %v", ok, err)
	}
	if _, ok, _ := m.AuthenticateInboxToken(ctx, "arka_"+secret[5:], false); ok {
		t.Fatal("an agent-token prefix passed")
	}
	if _, _, ok, _ := m.AuthenticateToken(ctx, secret); ok {
		t.Fatal("a push token passed the agent token check")
	}
	in, _ := ParseInboxInput(pyjson.NewObject("title", "a", "idempotency_key", "k1"))
	r1, dup1, err := m.CreateInboxItem(ctx, tok.UserID, tok.ID, in)
	if err != nil || dup1 {
		t.Fatal(err)
	}
	r2, dup2, _ := m.CreateInboxItem(ctx, tok.UserID, tok.ID, in)
	if !dup2 || r2.Str("id") != r1.Str("id") {
		t.Fatal("idempotency")
	}
	if ok, _ := m.FileInboxItem(ctx, tok.UserID, r1.Str("id"), "prj_x", "T-0001", "local"); !ok {
		t.Fatal("file")
	}
	if ok, _ := m.RejectInboxItem(ctx, tok.UserID, r1.Str("id"), "local", "", false); ok {
		t.Fatal("rejected a filed item")
	}
	if _, err := m.RevokeInboxToken(ctx, LocalUsername, tok.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := m.AuthenticateInboxToken(ctx, secret, false); ok {
		t.Fatal("revoked token works")
	}
}

func TestInboxThresholdUpgradePreservesExistingUser(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	if err := m.Bootstrap(ctx, "owner", "correct horse battery", true, nil); err != nil {
		t.Fatal(err)
	}
	owner, err := m.UserIDFor(ctx, "owner")
	if err != nil || owner == "" {
		t.Fatalf("owner: %v", err)
	}
	if err := m.exec(ctx, "DELETE FROM meta WHERE key='inbox_default_080'"); err != nil {
		t.Fatal(err)
	}
	if err := migrateInbox(ctx, m.DB); err != nil {
		t.Fatal(err)
	}
	prefs, err := m.GetInboxPrefs(ctx, owner)
	if err != nil || !prefs.AutoApply || prefs.Threshold != 0.85 {
		t.Fatalf("existing owner: %+v %v", prefs, err)
	}
	if len(AvatarColors) == 0 {
		AvatarColors = []string{"#4f46e5"}
		t.Cleanup(func() { AvatarColors = nil })
	}
	if _, err := m.CreateUser(ctx, "owner", pyjson.NewObject("username", "later", "password", "correct horse battery", "role", "member")); err != nil {
		t.Fatal(err)
	}
	later, _ := m.UserIDFor(ctx, "later")
	if err := migrateInbox(ctx, m.DB); err != nil {
		t.Fatal(err)
	}
	prefs, err = m.GetInboxPrefs(ctx, later)
	if err != nil || prefs.Threshold != 0.80 {
		t.Fatalf("new member: %+v %v", prefs, err)
	}
}
