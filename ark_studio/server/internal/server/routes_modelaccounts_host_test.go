// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/modelaccounts"
)

func presetOf(t *testing.T, app *App, headers map[string]string, id string) map[string]any {
	t.Helper()
	r := gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, headers)
	for _, p := range r.body["presets"].([]any) {
		if p.(map[string]any)["id"] == id {
			return p.(map[string]any)
		}
	}
	return nil
}

func hostCode(err error) string {
	var me *modelaccounts.Error
	if errors.As(err, &me) {
		return me.Code
	}
	return ""
}

func writeCodexSignIn(t *testing.T, dir, email string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"` + email + `"}`))
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(`{"tokens":{"id_token":"h.`+payload+`.s","access_token":"a","refresh_token":"r"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func listed(r gpuReply, id string) map[string]any {
	for _, a := range r.body["accounts"].([]any) {
		if m := a.(map[string]any); m["id"] == id {
			return m
		}
	}
	return nil
}

// D-0390: the server's own sign-in is an account entry (created at start-up),
// a session without a personal or project default is refused, the entry
// works when picked or set as a project default, and it moves to a person.
func TestModelAccountHostEntries(t *testing.T) {
	modelAccountsTestEnv(t)
	writeCodexSignIn(t, filepath.Join(os.Getenv("HOME"), ".codex"), "host@example.com")
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	ana := sessionCookie(app, "ana")
	ana["X-ARK-Project"] = projectID
	ownerP := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectID}
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	oc := &reqCtx{app: app, ctx: ctx, user: "owner", forcedProject: projectID}
	ac := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: projectID}
	if h := ac.sessionHooks(); h.ModelAccountFallback == nil {
		t.Fatal("hook not wired")
	}
	// "Team" was made after the entry and started with it as its default (D-0391);
	// clear the project default so Team starts with none while keeping the host
	// account bound to Team.
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": ""}}, ownerP); r.code != 200 {
		t.Fatalf("clear Team default: %d %s", r.code, r.raw)
	}

	// NewApp created the Codex entry only (no other sign-in in this home).
	d, _ := app.modelAccountStore().Load(ctx)
	host, ok := d.HostAccountOf("codex")
	if !ok || host.EffectiveScope() != modelaccounts.ScopeServer || !host.AllMembers ||
		host.ConfigDir != filepath.Join(os.Getenv("HOME"), ".codex") || len(d.Accounts) != 1 {
		t.Fatalf("entries: %+v", d.Accounts)
	}
	if added, err := EnsureHostAccounts(ctx, app.modelAccountStore(), "x", nil, false, modelAccountEnv); err != nil || len(added) != 0 {
		t.Fatalf("again: %v %v", added, err)
	}
	r := gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	item := listed(r, host.ID)
	if r.code != 200 || item == nil || item["host"] != true || item["login"].(map[string]any)["ready"] != true || r.body["server_defaults"] != nil {
		t.Fatalf("admin list: %d %s", r.code, r.raw)
	}
	for _, s := range r.body["default_setup"].([]any) {
		if s := s.(map[string]any); s["harness"] == "codex" && s["host_account"] != host.ID {
			t.Fatalf("setup row: %v", s)
		}
	}

	// No default: refused for a member and for an admin; dsh keeps its fallback.
	for _, c := range []*reqCtx{ac, oc} {
		if _, err := c.modelAccountFallback(c.user, "codex", false); hostCode(err) != "MODEL_ACCOUNT_REQUIRED" {
			t.Fatalf("%s: %v", c.user, err)
		}
		if got := c.modelAccountDefault(c.user, "codex"); got != "" {
			t.Fatalf("%s default: %q", c.user, got)
		}
	}
	if id, err := ac.modelAccountFallback("ana", "dsh", false); err != nil || id != "" {
		t.Fatalf("dsh: %q %v", id, err)
	}
	if p := presetOf(t, app, ana, "codex"); p != nil && p["account_server_allowed"] != false {
		t.Fatalf("preset: %v", p["account_server_allowed"])
	}
	grantUserCaps(t, app, projectID, "ana", "write", nil)
	r = gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{"platform": "codex", "prompt": "hi"}, ana)
	if r.code == 200 {
		t.Fatalf("ana started without an account: %s", r.raw)
	}
	if strings.Contains(r.raw, "is not installed") {
		t.Logf("codex is not installed here; the refusal is covered by the hook")
	} else if r.code != 409 || !strings.Contains(r.raw, "MODEL_ACCOUNT_REQUIRED") || !strings.Contains(r.raw, "Settings › Personal › My coding agents") {
		t.Fatalf("ana start: %d %s", r.code, r.raw)
	}

	// Picked by name (or "server"), it starts like the server's own setup.
	if id, err := ac.modelAccountFallback("ana", "codex", true); err != nil || id != host.ID {
		t.Fatalf("explicit server: %q %v", id, err)
	}
	if l, err := ac.modelAccountLaunch("ana", "codex", host.ID, false); err != nil || l.ID != host.ID || l.ConfigDir != "" || len(l.Env) != 0 {
		t.Fatalf("explicit launch: %+v %v", l, err)
	}
	// A round-robin pick is not a server-level default.
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"switching": map[string]any{"codex": map[string]any{"new_sessions": "round_robin"}}}, owner); r.code != 200 {
		t.Fatalf("switching: %d %s", r.code, r.raw)
	}
	if got := ac.modelAccountPick("ana", "codex"); got != "" {
		t.Fatalf("pick: %q", got)
	}
	// As the project's default ("server" means the entry), members start with it.
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": "server"}}, ownerP); r.code != 200 {
		t.Fatalf("project default: %d %s", r.code, r.raw)
	}
	if d, _ := app.modelAccountStore().Load(ctx); d.Default(projectID, "codex") != host.ID {
		t.Fatalf("stored project default: %+v", d.Defaults)
	}
	if got := ac.modelAccountDefault("ana", "codex"); got != host.ID {
		t.Fatalf("ana project default: %q", got)
	}

	// The removed and refused things.
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"defaults": map[string]any{"codex": host.ID}}, owner); r.code != 400 ||
		!strings.Contains(r.raw, "MODEL_ACCOUNT_SERVER_DEFAULT") {
		t.Fatalf("server default: %d %s", r.code, r.raw)
	}
	for _, action := range []string{"signout", "login"} {
		if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+host.ID+"/"+action, map[string]any{}, owner); r.code != 409 ||
			!strings.Contains(r.raw, "MODEL_ACCOUNT_HOST_SIGNIN") {
			t.Fatalf("%s: %d %s", action, r.code, r.raw)
		}
	}
	if _, err := os.Stat(filepath.Join(host.ConfigDir, "auth.json")); err != nil {
		t.Fatal("the server's own sign-in must stay")
	}

	// Moved to the owner: their default, gone from the admin list, in their
	// personal list only; the project default that named it is dropped.
	r = gpuCall(t, app, "POST", modelAccountsPath+"/"+host.ID+"/personal", map[string]any{"owner": "owner"}, owner)
	if r.code != 200 || listed(r, host.ID) != nil {
		t.Fatalf("to personal: %d %s", r.code, r.raw)
	}
	if got := oc.modelAccountDefault("owner", "codex"); got != host.ID {
		t.Fatalf("owner default: %q", got)
	}
	if l, err := oc.modelAccountLaunch("owner", "codex", host.ID, false); err != nil || l.ConfigDir != "" || l.Scope != modelaccounts.ScopePersonal {
		t.Fatalf("owner launch: %+v %v", l, err)
	}
	if got := ac.modelAccountDefault("ana", "codex"); got != "" {
		t.Fatalf("ana default after the move: %q", got)
	}
	if _, err := ac.modelAccountFallback("ana", "codex", true); hostCode(err) != "MODEL_ACCOUNT_REQUIRED" {
		t.Fatalf("ana explicit after the move: %v", err)
	}
	if _, err := ac.modelAccountLaunch("ana", "codex", host.ID, false); hostCode(err) != "MODEL_ACCOUNT_FORBIDDEN" {
		t.Fatalf("ana launch after the move: %v", err)
	}
	r = gpuCall(t, app, "GET", personalModelAccountsPath, nil, owner)
	if r.code != 200 || !strings.Contains(r.raw, host.ID) || !strings.Contains(r.raw, "host@example.com") {
		t.Fatalf("owner personal list: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, ana); strings.Contains(r.raw, host.ID) {
		t.Fatalf("ana personal list: %s", r.raw)
	}
	d, _ = app.modelAccountStore().Load(ctx)
	if a, _ := d.Find(host.ID); !a.Host || a.OwnerUserID != ownerID || d.Default(projectID, "codex") != "" {
		t.Fatalf("stored: %+v %+v", a, d.Defaults)
	}

	// Deleted, it stays deleted; host_accounts brings it back (a new id).
	if r := gpuCall(t, app, "DELETE", personalModelAccountsPath+"/"+host.ID, nil, owner); r.code != 200 {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
	if _, err := os.Stat(filepath.Join(host.ConfigDir, "auth.json")); err != nil {
		t.Fatal("deleting the entry keeps the folder")
	}
	if added, _ := EnsureHostAccounts(ctx, app.modelAccountStore(), "x", nil, false, modelAccountEnv); len(added) != 0 {
		t.Fatal("a deleted entry came back")
	}
	r = gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"host_accounts": []any{"codex"}}, owner)
	if r.code != 200 {
		t.Fatalf("host_accounts: %d %s", r.code, r.raw)
	}
	if d, _ := app.modelAccountStore().Load(ctx); func() bool { a, ok := d.HostAccountOf("codex"); return !ok || a.ID == host.ID }() {
		t.Fatalf("re-added: %+v", d.Accounts)
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"host_accounts": []any{"dsh"}}, owner); r.code != 400 {
		t.Fatalf("dsh has no sign-in: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"host_accounts": []any{"codex"}}, ana); r.code != 403 {
		t.Fatalf("member: %d %s", r.code, r.raw)
	}
	assertAudit(t, app, auditModelAccountHostEnsure)
	assertAudit(t, app, auditModelAccountToPersonal)
}

// T-0586: a server account becomes one user's personal account with the
// same id and folder; defaults follow; others lose it.
func TestModelAccountToPersonal(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	ana := sessionCookie(app, "ana")
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "RP_Relay", "harness": "codex", "method": "subscription",
		"all_members": true, "all_projects": true}, owner)
	if r.code != 200 {
		t.Fatalf("create: %d %s", r.code, r.raw)
	}
	id := r.body["account"].(map[string]any)["id"].(string)
	dir := filepath.Join(private, "model-accounts", id)
	writeCodexSignIn(t, dir, "relay@example.com")
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{
		"switching": map[string]any{"codex": map[string]any{"mode": "auto", "order": []any{id}}}}, owner); r.code != 200 {
		t.Fatalf("switching: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": id}},
		map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectID}); r.code != 200 {
		t.Fatalf("project default: %d %s", r.code, r.raw)
	}
	ac := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: projectID}
	if _, err := ac.modelAccountLaunch("ana", "codex", id, false); err != nil {
		t.Fatalf("before: ana may use it: %v", err)
	}
	if got := ac.modelAccountDefault("ana", "codex"); got != id {
		t.Fatalf("before: ana's project default: %q", got)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+id+"/personal", map[string]any{"owner": "owner"}, ana); r.code != 403 {
		t.Fatalf("member: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", modelAccountsPath+"/"+id+"/personal", map[string]any{"owner": "owner"}, owner)
	if r.code != 200 || r.body["personal"].(map[string]any)["owner"].(map[string]any)["id"] != ownerID {
		t.Fatalf("convert: %d %s", r.code, r.raw)
	}
	if listed(r, id) != nil {
		t.Fatal("a personal account is not on the admin list")
	}
	d, _ := app.modelAccountStore().Load(ctx)
	a, _ := d.Find(id)
	if a.EffectiveScope() != modelaccounts.ScopePersonal || a.OwnerUserID != ownerID ||
		d.Default(projectID, "codex") != "" || d.PersonalDefault(ownerID, "codex") != id || d.Switching["codex"].Order[0] != id {
		t.Fatalf("stored: %+v %+v", a, d)
	}
	if _, err := os.Stat(filepath.Join(dir, "auth.json")); err != nil {
		t.Fatal("the sign-in folder must stay")
	}
	// The owner launches with it without signing in again; ana may not.
	oc := &reqCtx{app: app, ctx: ctx, user: "owner", forcedProject: projectID}
	if l, err := oc.modelAccountLaunch("owner", "codex", id, false); err != nil || l.ConfigDir != dir {
		t.Fatalf("owner launch: %+v %v", l, err)
	}
	if got := oc.modelAccountDefault("owner", "codex"); got != id {
		t.Fatalf("owner default: %q", got)
	}
	if _, err := ac.modelAccountLaunch("ana", "codex", id, false); hostCode(err) != "MODEL_ACCOUNT_FORBIDDEN" {
		t.Fatalf("ana launch: %v", err)
	}
	if got := ac.modelAccountDefault("ana", "codex"); got != "" {
		t.Fatalf("ana default: %q", got)
	}
	if ac.accountUsable(d, "ana", "codex")(id) {
		t.Fatal("ana may not switch to it")
	}
	// It shows in the owner's personal list; twice is refused.
	r = gpuCall(t, app, "GET", personalModelAccountsPath, nil, owner)
	if r.code != 200 || !strings.Contains(r.raw, id) || !strings.Contains(r.raw, "relay@example.com") {
		t.Fatalf("personal list: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+id+"/personal", map[string]any{"owner": "owner"}, owner); r.code != 404 && r.code != 409 {
		t.Fatalf("again: %d %s", r.code, r.raw)
	}
	assertAudit(t, app, auditModelAccountToPersonal)
}

func assertAudit(t *testing.T, app *App, action string) {
	t.Helper()
	entries, err := app.Org.ListAudit(context.Background(), 200)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if m, ok := e.(interface{ Value(string) any }); ok && m.Value("action") == action {
			return
		}
	}
	t.Fatalf("audit lacks %s", action)
}
