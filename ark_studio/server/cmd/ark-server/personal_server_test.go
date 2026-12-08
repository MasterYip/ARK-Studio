// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package main

import (
	"context"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/server"
)

// personalOrg is an organization with the owner alice (a password) and the
// server-mode option set to value ("" = no option).
func personalOrg(t *testing.T, value string) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "projects")
	m, err := org.Open(org.DefaultPath(root), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	hash, _ := auth.HashPassword("Correct-Horse-42", 1000)
	if err := m.Bootstrap(ctx, "alice", hash, false, nil); err != nil {
		t.Fatal(err)
	}
	if value != "" {
		if err := m.SetOption(ctx, "alice", server.PersonalServerOption, value, "", nil); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestPersonalServerAuth(t *testing.T) {
	t.Setenv("ARK_ORG_DB", "")
	t.Setenv("ARK_PUBLIC_URL", "")
	t.Setenv("ARK_AUTH_USER", "")

	// Server mode on: the owner's manager.
	root := personalOrg(t, `{"enabled":true,"owner":"alice"}`)
	handled, m, err := personalServerAuth(&options{root: root}, "127.0.0.1")
	if err != nil || !handled || m == nil || m.Username != "alice" {
		t.Fatalf("on: %v %v %v", handled, m, err)
	}
	// Turned off: local mode although the organization has a password.
	root = personalOrg(t, `{"enabled":false,"owner":"alice"}`)
	if handled, m, err := personalServerAuth(&options{root: root}, "127.0.0.1"); err != nil || !handled || m != nil {
		t.Fatalf("off: %v %v %v", handled, m, err)
	}
	// ...but only on a local server: anything else keeps the usual rule.
	for _, o := range []*options{{root: root, requireAuth: true}, {root: root, publicURL: "https://ark.example.com/"},
		{root: root, trustProxy: true}} {
		if handled, _, _ := personalServerAuth(o, "127.0.0.1"); handled {
			t.Fatalf("applied to %+v", o)
		}
	}
	if handled, _, _ := personalServerAuth(&options{root: root}, "0.0.0.0"); handled {
		t.Fatal("applied to a public bind")
	}
	if m, err := buildAuth(&options{root: root}); err != nil || m == nil {
		t.Fatalf("buildAuth must still refuse anonymous start: %v %v", m, err)
	}
	// No option: not handled (an ordinary server with accounts).
	root = personalOrg(t, "")
	if handled, _, _ := personalServerAuth(&options{root: root}, "127.0.0.1"); handled {
		t.Fatal("handled without the option")
	}
}
