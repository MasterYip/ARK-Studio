// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/modelaccounts"
)

// A new project starts with the server's accounts as its own, the first per
// harness as its default; existing projects are not backfilled; the project
// manager can remove or replace them (T-0586, D-0391/D-0392).
func TestNewProjectGetsServerAccounts(t *testing.T) {
	modelAccountsTestEnv(t)
	writeCodexSignIn(t, filepath.Join(os.Getenv("HOME"), ".codex"), "host@example.com")
	app, team := authDesktopApp(t) // "Team" is made after the host entry
	ctx := context.Background()
	owner := sessionCookie(app, "owner")
	d, _ := app.modelAccountStore().Load(ctx)
	host, ok := d.HostAccountOf("codex")
	if !ok || d.Default(team, "codex") != host.ID {
		t.Fatalf("Team: %v %+v", ok, d.Defaults)
	}

	mk := func(body map[string]any) string {
		r := gpuCall(t, app, "POST", modelAccountsPath, body, owner)
		if r.code != 200 {
			t.Fatalf("create: %d %s", r.code, r.raw)
		}
		return r.body["account"].(map[string]any)["id"].(string)
	}
	relay := mk(map[string]any{"label": "Relay", "harness": "codex", "method": "api_key", "key_env": "RELAY_KEY",
		"all_members": true, "all_projects": true})
	elsewhere := mk(map[string]any{"label": "Elsewhere", "harness": "claude", "method": "api_key", "key_env": "RELAY_KEY",
		"all_members": true, "all_projects": false, "projects": []any{team}})
	dsh := mk(map[string]any{"label": "DSH", "harness": "dsh", "method": "api_key", "key_env": "RELAY_KEY",
		"all_members": true, "all_projects": true})

	two := newProjectFor(t, app, "owner", "Two")
	grant(t, app, two, "ana", "read")
	d, _ = app.modelAccountStore().Load(ctx)
	if got := d.ProjectAccountIDs(two); len(got) != 2 || got[0] != host.ID || got[1] != relay {
		t.Fatalf("Two's accounts: %v", got)
	}
	if d.Default(two, "codex") != host.ID || d.Default(two, "claude") != "" || d.Default(two, "dsh") != "" {
		t.Fatalf("Two's defaults: %+v", d.Defaults[two])
	}
	for _, id := range d.ProjectAccountIDs(team) {
		if id == relay {
			t.Fatal("an existing project was backfilled")
		}
	}
	_, _ = elsewhere, dsh
	ac := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: two}
	if got := ac.modelAccountDefault("ana", "codex"); got != host.ID {
		t.Fatalf("ana in Two: %q", got)
	}

	// The project's settings list them and can remove one: its default goes.
	ownerP := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": two}
	r := gpuCall(t, app, "GET", projectModelAccountsPath, nil, ownerP)
	if pa, _ := r.body["project_accounts"].([]any); r.code != 200 || len(pa) != 2 {
		t.Fatalf("GET: %d %s", r.code, r.raw)
	}
	anaP := map[string]string{"Cookie": sessionCookie(app, "ana")["Cookie"], "X-ARK-Project": two}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"accounts": []any{}}, anaP); r.code != 403 {
		t.Fatalf("a reader changed the list: %d", r.code)
	}
	r = gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"accounts": []any{relay}}, ownerP)
	if pa, _ := r.body["project_accounts"].([]any); r.code != 200 || len(pa) != 1 {
		t.Fatalf("remove: %d %s", r.code, r.raw)
	}
	if got := ac.modelAccountDefault("ana", "codex"); got != "" {
		t.Fatalf("default after the removal: %q", got)
	}
	// ... and replace the default.
	r = gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": relay}}, ownerP)
	if r.code != 200 || ac.modelAccountDefault("ana", "codex") != relay {
		t.Fatalf("replace: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"accounts": []any{elsewhere}}, ownerP); r.code != 400 {
		t.Fatalf("an account closed to the project: %d %s", r.code, r.raw)
	}
	// Made personal: no project holds it any more.
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+host.ID+"/personal", map[string]any{"owner": "owner"}, owner); r.code != 200 {
		t.Fatalf("to personal: %d %s", r.code, r.raw)
	}
	d, _ = app.modelAccountStore().Load(ctx)
	for pid := range d.ProjectAccounts {
		for _, id := range d.ProjectAccounts[pid] {
			if id == host.ID {
				t.Fatalf("%s still holds the personal account", pid)
			}
		}
	}
	if a, _ := d.Find(host.ID); a.EffectiveScope() != modelaccounts.ScopePersonal {
		t.Fatalf("scope: %+v", a)
	}
}
