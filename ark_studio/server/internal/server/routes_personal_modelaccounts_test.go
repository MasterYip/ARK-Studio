// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

func TestPersonalModelAccountsAuthAndTokens(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := permApp(t)
	ctx := context.Background()

	anaCookie := sessionCookie(app, "ana")
	ownerCookie := sessionCookie(app, "owner")

	// 1. Unauthenticated -> 401.
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, nil); r.code != 401 {
		t.Fatalf("unauth GET: %d %s", r.code, r.raw)
	}

	// 2. Session-scoped ARK_AGENT_TOKEN (CreateSessionToken) -> strictly 403.
	sessSecret, _, err := app.Org.CreateSessionToken(ctx, "ana", "s_test1234", "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sessAgentHeaders := map[string]string{"Authorization": "Bearer " + sessSecret}
	for _, method := range []string{"GET", "POST", "PATCH", "PUT"} {
		var body map[string]any
		if method != "GET" {
			body = map[string]any{"label": "bad", "harness": "codex", "api_key": "sk-12345678"}
		}
		if r := gpuCall(t, app, method, personalModelAccountsPath, body, sessAgentHeaders); r.code != 403 {
			t.Fatalf("session ARK_AGENT_TOKEN %s: got %d (%s), want 403", method, r.code, r.raw)
		}
	}

	// 3. Regular write/read agent token (without settings:write / admin) -> strictly 403.
	writeTok, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "cli-write", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil,
		map[string]string{"Authorization": "Bearer " + pyjson.Str(writeTok.Value("token"))}); r.code != 403 {
		t.Fatalf("write-scope agent token: got %d (%s), want 403", r.code, r.raw)
	}

	// 4. ARK_READ_TOKEN (via X-ARK-Read-Token and Authorization: Bearer) -> strictly 403.
	sess := startEcho(t, app, as(app, "ana", projectID), nil)
	readToken := sess["read_token"].(string)
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, map[string]string{"X-ARK-Read-Token": readToken}); r.code != 403 {
		t.Fatalf("ARK_READ_TOKEN header: got %d (%s), want 403", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, map[string]string{"Authorization": "Bearer " + readToken}); r.code != 403 {
		t.Fatalf("ARK_READ_TOKEN bearer: got %d (%s), want 403", r.code, r.raw)
	}

	// 5. Legacy server agent token (X-ARK-Token, X-ARK-Agent-Token, Bearer) -> strictly 403.
	for _, hdr := range []map[string]string{
		{"X-ARK-Token": app.AgentToken()},
		{"X-ARK-Agent-Token": app.AgentToken()},
		{"Authorization": "Bearer " + app.AgentToken()},
	} {
		if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, hdr); r.code != 403 {
			t.Fatalf("legacy server agent token (%v): got %d (%s), want 403", hdr, r.code, r.raw)
		}
	}

	// 6. Browser session cookie works globally (no X-ARK-Project header needed).
	r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label":       "Ana Claude",
		"harness":     "claude",
		"method":      "api_key",
		"api_key":     "sk-ant-ana-SECRET-9876",
		"base_url":    "https://relay.ana.example",
		"set_default": true,
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("browser cookie POST: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, "SECRET") {
		t.Fatalf("response leaked secret: %s", r.raw)
	}
	acct := r.body["account"].(map[string]any)
	acctID := acct["id"].(string)
	if acct["scope"] != "personal" || acct["has_api_key"] != true || acct["api_key_hint"] != "...9876" || acct["is_default"] != true {
		t.Fatalf("unexpected account payload: %v", acct)
	}

	// 7. PAT with settings:write scope can GET, PATCH, PUT, POST, DELETE.
	pat, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "settings-pat", "scope", "settings:write"))
	if err != nil {
		t.Fatal(err)
	}
	patHeaders := map[string]string{"Authorization": "Bearer " + pyjson.Str(pat.Value("token"))}
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, patHeaders); r.code != 200 || len(r.body["accounts"].([]any)) != 1 {
		t.Fatalf("PAT GET: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "PATCH", personalModelAccountsPath+"/"+acctID, map[string]any{"label": "Ana Claude Updated"}, patHeaders)
	if r.code != 200 {
		t.Fatalf("PAT PATCH: %d %s", r.code, r.raw)
	}
	if r.body["account"].(map[string]any)["label"] != "Ana Claude Updated" {
		t.Fatalf("PATCH did not update label: %s", r.raw)
	}
	r = gpuCall(t, app, "PUT", personalModelAccountsPath+"/"+acctID, map[string]any{"label": "Ana Claude PUT"}, patHeaders)
	if r.code != 200 {
		t.Fatalf("PAT PUT: %d %s", r.code, r.raw)
	}
	if r.body["account"].(map[string]any)["label"] != "Ana Claude PUT" {
		t.Fatalf("PUT did not update label: %s", r.raw)
	}

	// 8. Admin-scoped PAT works for an org admin, but a member cannot mint one (AUD-08).
	if _, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "member-admin-pat", "scope", "admin")); err == nil {
		t.Fatal("member ana must not mint an admin-scoped token")
	}
	adminPat, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "admin-pat", "scope", "admin"))
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil,
		map[string]string{"Authorization": "Bearer " + pyjson.Str(adminPat.Value("token"))}); r.code != 200 {
		t.Fatalf("admin PAT GET: %d %s", r.code, r.raw)
	}

	// 9. Owner isolation: another user (even org owner) cannot see, edit, or delete ana's personal account.
	if r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, ownerCookie); r.code != 200 || len(r.body["accounts"].([]any)) != 0 {
		t.Fatalf("owner should not see ana personal accounts: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", personalModelAccountsPath+"/"+acctID, map[string]any{"label": "hijack"}, ownerCookie); r.code != 404 {
		t.Fatalf("owner PATCH ana account: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "DELETE", personalModelAccountsPath+"/"+acctID, nil, ownerCookie); r.code != 404 {
		t.Fatalf("owner DELETE ana account: %d %s", r.code, r.raw)
	}

	// 10. DELETE by owner via PAT succeeds.
	if r := gpuCall(t, app, "DELETE", personalModelAccountsPath+"/"+acctID, nil, patHeaders); r.code != 200 || len(r.body["accounts"].([]any)) != 0 {
		t.Fatalf("PAT DELETE: %d %s", r.code, r.raw)
	}
}

func TestPersonalProjectServerPrecedence(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := permApp(t)
	ctx := context.Background()
	owner := sessionCookie(app, "owner")
	ana := as(app, "ana", projectID)

	// Server-wide account; it can no longer be a server-wide default.
	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Server Codex", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "all_members": true, "all_projects": true,
	}, owner)
	if r.code != 200 {
		t.Fatalf("server account: %d %s", r.code, r.raw)
	}
	srvID := r.body["account"].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"defaults": map[string]any{"codex": srvID}}, owner); r.code != 400 {
		t.Fatalf("server default: %d %s", r.code, r.raw)
	}

	// Project-shared account + project default.
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Project Codex", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "scope": "project", "project_id": projectID,
	}, owner)
	if r.code != 200 {
		t.Fatalf("project account: %d %s", r.code, r.raw)
	}
	projID := r.body["account"].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": projID}},
		map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectID}); r.code != 200 {
		t.Fatalf("project default: %d %s", r.code, r.raw)
	}

	// Personal account + personal default for ana.
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Codex", "harness": "codex", "method": "api_key",
		"api_key": "sk-ana-codex-SECRET-4321", "set_default": true,
	}, ana)
	if r.code != 200 {
		t.Fatalf("personal account: %d %s", r.code, r.raw)
	}
	persID := r.body["account"].(map[string]any)["id"].(string)

	anaCtx := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: projectID}
	ownerCtx := &reqCtx{app: app, ctx: ctx, user: "owner", forcedProject: projectID}

	// 1. Personal default beats project default (prefer_personal defaults to true).
	if got := anaCtx.modelAccountDefault("ana", "codex"); got != persID {
		t.Fatalf("ana default = %q, want personal %q", got, persID)
	}
	// 2. Owner (no personal default) gets the project shared default.
	if got := ownerCtx.modelAccountDefault("owner", "codex"); got != projID {
		t.Fatalf("owner default = %q, want project %q", got, projID)
	}
	// 3. When ana disables prefer_personal, project default wins over personal default.
	if r := gpuCall(t, app, "PATCH", personalModelAccountsPath, map[string]any{"prefer_personal": false}, ana); r.code != 200 {
		t.Fatalf("prefer_personal=false: %d %s", r.code, r.raw)
	}
	if got := anaCtx.modelAccountDefault("ana", "codex"); got != projID {
		t.Fatalf("ana default with prefer_personal=false = %q, want project %q", got, projID)
	}
	// 4. Launch of ana's personal account resolves sealed key; owner cannot launch ana's personal account.
	l, err := anaCtx.modelAccountLaunch("ana", "codex", persID, false)
	if err != nil || !launchEnv(l, "OPENAI_API_KEY", "sk-ana-codex-SECRET-4321") {
		t.Fatalf("ana personal launch: %+v %v", l, err)
	}
	if _, err := ownerCtx.modelAccountLaunch("owner", "codex", persID, false); err == nil {
		t.Fatal("owner must not be allowed to launch ana's personal account")
	}
}

// personalAccountInList returns the caller's listed personal account with id.
func personalAccountInList(t *testing.T, app *App, headers map[string]string, id string) map[string]any {
	t.Helper()
	r := gpuCall(t, app, "GET", personalModelAccountsPath, nil, headers)
	if r.code != 200 {
		t.Fatalf("GET personal model accounts: %d %s", r.code, r.raw)
	}
	for _, item := range r.body["accounts"].([]any) {
		acct := item.(map[string]any)
		if acct["id"] == id {
			return acct
		}
	}
	return nil
}

// AUD-03: a member's POST to the personal endpoint cannot persist a
// server-wide or project account, whatever scope/filter fields it sends.
// AUD-04: personal accounts cannot name a server environment variable.
func TestPersonalModelAccountScopeAndKeyEnvPinning(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectID := permApp(t)
	ctx := context.Background()
	anaID, err := app.Org.UserIDFor(ctx, "ana")
	if err != nil || anaID == "" {
		t.Fatalf("ana id: %q %v", anaID, err)
	}
	ana := as(app, "ana", projectID) // write member, not an org admin
	owner := sessionCookie(app, "owner")

	// A crafted body asks for a server-wide account and tries to pollute the
	// caller's personal default.  It must be stored as the caller's personal
	// account instead.
	r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Escalated", "harness": "codex", "method": "api_key",
		"api_key": "sk-ana-scope-SECRET-1111",
		"scope":   "server", "all_members": true, "all_projects": true,
		"project_id": projectID, "members": []any{"owner"}, "projects": []any{projectID},
		"set_default": true,
	}, ana)
	if r.code != 200 {
		t.Fatalf("personal POST with forged scope: %d %s", r.code, r.raw)
	}
	acctID, _ := r.body["account"].(map[string]any)["id"].(string)
	if acctID == "" {
		t.Fatalf("no account in POST reply: %s", r.raw)
	}
	acct := personalAccountInList(t, app, ana, acctID)
	if acct == nil {
		t.Fatalf("created account %s not in the personal list", acctID)
	}
	if acct["scope"] != "personal" || acct["owner_user_id"] != anaID || acct["project_id"] != "" ||
		acct["all_members"] != false || acct["all_projects"] != true {
		t.Fatalf("POST did not re-pin scope/owner/filters: %v", acct)
	}
	d, err := app.modelAccountStore().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok := d.Find(acctID)
	if !ok {
		t.Fatalf("account %s not stored", acctID)
	}
	if stored.Scope != modelaccounts.ScopePersonal || stored.OwnerUserID != anaID || stored.ProjectID != "" ||
		stored.AllMembers || len(stored.Members) != 0 || !stored.AllProjects || len(stored.Projects) != 0 || stored.KeyEnv != "" {
		t.Fatalf("stored account not pinned to personal: %+v", stored)
	}
	// It must not show up in the org admin's server-wide pool either.
	r = gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	if r.code != 200 {
		t.Fatalf("server accounts GET: %d %s", r.code, r.raw)
	}
	for _, item := range r.body["accounts"].([]any) {
		if item.(map[string]any)["id"] == acctID {
			t.Fatalf("personal account leaked into the server pool: %s", r.raw)
		}
	}

	// A server environment variable name is refused and creates nothing.
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Env Leak", "harness": "codex", "method": "api_key",
		"key_env": "AWS_SECRET_ACCESS_KEY",
	}, ana)
	if r.code != 400 || r.errCode() != "MODEL_ACCOUNT_KEY_ENV_PERSONAL" {
		t.Fatalf("personal POST key_env: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "GET", personalModelAccountsPath, nil, ana)
	if r.code != 200 || len(r.body["accounts"].([]any)) != 1 {
		t.Fatalf("key_env POST created an account: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, "Env Leak") {
		t.Fatalf("refused account was stored: %s", r.raw)
	}

	// PATCH also refuses key_env and changes nothing.
	r = gpuCall(t, app, "PATCH", personalModelAccountsPath+"/"+acctID,
		map[string]any{"label": "Should Not Apply", "key_env": "GITHUB_TOKEN"}, ana)
	if r.code != 400 || r.errCode() != "MODEL_ACCOUNT_KEY_ENV_PERSONAL" {
		t.Fatalf("personal PATCH key_env: %d %s", r.code, r.raw)
	}
	acct = personalAccountInList(t, app, ana, acctID)
	if acct == nil || acct["label"] != "Ana Escalated" || acct["key_env"] != "" {
		t.Fatalf("refused PATCH changed the account: %v", acct)
	}

	// PATCH with a forged scope/filters is accepted but re-pinned.
	r = gpuCall(t, app, "PATCH", personalModelAccountsPath+"/"+acctID, map[string]any{
		"label": "Ana Pinned", "scope": "server", "project_id": projectID,
		"all_members": true, "members": []any{"owner"},
		"all_projects": false, "projects": []any{projectID},
	}, ana)
	if r.code != 200 {
		t.Fatalf("personal PATCH with forged scope: %d %s", r.code, r.raw)
	}
	acct = r.body["account"].(map[string]any)
	if acct["scope"] != "personal" || acct["owner_user_id"] != anaID || acct["project_id"] != "" ||
		acct["all_members"] != false || acct["all_projects"] != true {
		t.Fatalf("PATCH did not re-pin scope/owner/filters: %v", acct)
	}
	d, err = app.modelAccountStore().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stored, ok = d.Find(acctID)
	if !ok || stored.Scope != modelaccounts.ScopePersonal || stored.OwnerUserID != anaID || stored.ProjectID != "" ||
		stored.AllMembers || len(stored.Members) != 0 || !stored.AllProjects || len(stored.Projects) != 0 || stored.KeyEnv != "" {
		t.Fatalf("PATCH stored account not pinned to personal: %+v", stored)
	}
}

// AUD-04 defense in depth: even a legacy personal row that still has key_env
// must not become ready or resolve the server's environment at launch.
func TestPersonalModelAccountKeyEnvNeverResolved(t *testing.T) {
	modelAccountsTestEnv(t)
	t.Setenv("AWS_SECRET_ACCESS_KEY", "sk-aws-SECRET-LEAK-9999")
	app, projectID := permApp(t)
	ctx := context.Background()
	anaID, err := app.Org.UserIDFor(ctx, "ana")
	if err != nil || anaID == "" {
		t.Fatalf("ana id: %q %v", anaID, err)
	}
	legacyID := modelaccounts.NewID()
	legacy := modelaccounts.Account{
		ID: legacyID, Label: "Legacy env", Harness: "codex", Method: modelaccounts.MethodAPIKey,
		Scope: modelaccounts.ScopePersonal, OwnerUserID: anaID, KeyEnv: "AWS_SECRET_ACCESS_KEY",
		AllProjects: true, CreatedAt: modelaccounts.Now().Format(time.RFC3339),
	}
	if _, err := app.modelAccountStore().Update(ctx, "test", "test", pyjson.NewObject(), func(d *modelaccounts.Data) error {
		d.Accounts = append(d.Accounts, legacy)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	ana := as(app, "ana", projectID)
	acct := personalAccountInList(t, app, ana, legacyID)
	if acct == nil {
		t.Fatalf("legacy personal account not listed: %s", legacyID)
	}
	login := acct["login"].(map[string]any)
	if login["ready"] != false || login["key_set"] != false || login["key_env"] != "" {
		t.Fatalf("personal list disclosed the server env: %v", login)
	}
	anaCtx := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: projectID}
	if _, err := anaCtx.modelAccountLaunch("ana", "codex", legacyID, false); err == nil {
		t.Fatal("launch resolved a server environment variable for a personal account")
	} else if me, ok := err.(*modelaccounts.Error); !ok || me.Code != "MODEL_ACCOUNT_KEY_ENV_PERSONAL" {
		t.Fatalf("launch refusal code: %v", err)
	}
}
