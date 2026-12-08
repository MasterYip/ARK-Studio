// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package org

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

// D-0048: project admins manage their project's grants in Settings ›
// Project › Members; org admins and owners keep full control in
// Settings › Organization.
func TestProjectAdminGrants(t *testing.T) {
	m, err := Open(filepath.Join(t.TempDir(), "org.sqlite3"), 2)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	ctx := context.Background()
	hash := "pbkdf2_sha256$1000$c2FsdHNhbHRzYWx0$" + "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"
	if err := m.Bootstrap(ctx, "Boss", hash, false, []*pyjson.Object{pyjson.NewObject("id", "prj_1", "name", "P", "path", "/tmp/p.ark")}); err != nil {
		t.Fatal(err)
	}
	if len(AvatarColors) == 0 {
		AvatarColors = []string{"#4f46e5"}
	}
	for name, role := range map[string]string{"adam": "admin", "pam": "member", "mia": "member", "rob": "member"} {
		if _, err := m.CreateUser(ctx, "Boss", pyjson.NewObject("username", name, "password", "correct horse battery", "role", role)); err != nil {
			t.Fatal(err)
		}
	}
	grant := func(actor, user, perm string) error {
		_, err := m.GrantProject(ctx, actor, "prj_1", pyjson.NewObject("user", user, "permission", perm))
		return err
	}
	revoke := func(actor, user string) error {
		_, err := m.RevokeProject(ctx, actor, "prj_1", pyjson.NewObject("user", user))
		return err
	}
	code := func(err error) string {
		var oe *Error
		if errors.As(err, &oe) {
			return oe.Code
		}
		if err != nil {
			return err.Error()
		}
		return ""
	}
	// The owner makes pam a project admin and rob a writer.
	for _, g := range [][3]string{{"Boss", "pam", "admin"}, {"Boss", "rob", "write"}} {
		if err := grant(g[0], g[1], g[2]); err != nil {
			t.Fatal(err)
		}
	}
	// pam: grant, raise and revoke plain members, up to her own access.
	if err := grant("pam", "mia", "write"); err != nil {
		t.Fatalf("project admin grants write: %v", err)
	}
	if err := grant("pam", "mia", "admin"); err != nil {
		t.Fatalf("project admin grants admin: %v", err)
	}
	if perm, _ := m.ProjectPermission(ctx, "mia", "prj_1"); perm != "admin" {
		t.Fatalf("mia: %q", perm)
	}
	if err := revoke("pam", "mia"); err != nil {
		t.Fatalf("project admin revokes: %v", err)
	}
	if perm, _ := m.ProjectPermission(ctx, "mia", "prj_1"); perm != "" {
		t.Fatalf("mia after revoke: %q", perm)
	}
	// ...but never an org admin's or the owner's grant, nor her own.
	for _, c := range []struct {
		err  error
		want string
	}{
		{grant("pam", "Boss", "read"), "GRANT_ORG_ADMIN"},
		{grant("pam", "adam", "read"), "GRANT_ORG_ADMIN"},
		{revoke("pam", "adam"), "GRANT_ORG_ADMIN"},
		{revoke("pam", "pam"), "GRANT_SELF"},
		{grant("pam", "pam", "read"), "GRANT_SELF"},
		// A writer cannot change grants at all.
		{grant("rob", "mia", "read"), "PROJECT_FORBIDDEN"},
		{revoke("rob", "pam"), "PROJECT_FORBIDDEN"},
	} {
		if got := code(c.err); got != c.want {
			t.Errorf("got %q, want %q", got, c.want)
		}
	}
	// An org admin changes any grant, a project admin's included.
	if err := grant("adam", "pam", "write"); err != nil {
		t.Fatalf("org admin: %v", err)
	}
	if err := revoke("adam", "pam"); err != nil {
		t.Fatalf("org admin revokes: %v", err)
	}
	// Team grants go through the same door.
	team, err := m.CreateTeam(ctx, "Boss", pyjson.NewObject("name", "crew"))
	if err != nil {
		t.Fatal(err)
	}
	if err := grant("Boss", "pam", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := m.GrantProject(ctx, "pam", "prj_1", pyjson.NewObject("team", pyjson.Str(team.Value("id")), "permission", "write")); err != nil {
		t.Fatalf("project admin grants a team: %v", err)
	}
	// Every change is audited with the door it came through.
	rows, err := m.rows(ctx, "SELECT action, detail_json FROM audit WHERE project_id='prj_1' AND action LIKE 'project.%' ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	var via []string
	for _, r := range rows {
		detail := r.Str("detail_json")
		switch {
		case strings.Contains(detail, `"via": "project_admin"`) || strings.Contains(detail, `"via":"project_admin"`):
			via = append(via, r.Str("action")+":project_admin")
		case strings.Contains(detail, `"via": "org_admin"`) || strings.Contains(detail, `"via":"org_admin"`):
			via = append(via, r.Str("action")+":org_admin")
		}
	}
	want := []string{"project.grant.user:org_admin", "project.grant.user:org_admin", "project.grant.user:project_admin",
		"project.grant.user:project_admin", "project.revoke.user:project_admin", "project.grant.user:org_admin",
		"project.revoke.user:org_admin", "project.grant.user:org_admin", "project.grant.team:project_admin"}
	if strings.Join(via, ",") != strings.Join(want, ",") {
		t.Errorf("audit:\n got %v\nwant %v", via, want)
	}
}

func TestGrantAboveOwn(t *testing.T) {
	g := grantActor{perm: "write"}
	if err := g.checkPermission("admin"); err == nil {
		t.Fatal("write may not grant admin")
	}
	if err := g.checkPermission("write"); err != nil {
		t.Fatal(err)
	}
	if err := (grantActor{perm: "write", orgAdmin: true}).checkPermission("admin"); err != nil {
		t.Fatal(err)
	}
}
