// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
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

func TestProjectModelAccountImportPersonal(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	app, projectA := permApp(t)
	ctx := context.Background()

	// Create member bob (read-only on projectA) and grant ana manage_project on projectA.
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "bob",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	grantUserCaps(t, app, projectA, "ana", "write", map[string]any{org.CapManageProject: true})
	grant(t, app, projectA, "bob", "read")

	anaCookie := sessionCookie(app, "ana")
	bobCookie := sessionCookie(app, "bob")
	anaA := map[string]string{"Cookie": anaCookie["Cookie"], "X-ARK-Project": projectA}
	bobA := map[string]string{"Cookie": bobCookie["Cookie"], "X-ARK-Project": projectA}

	// Ana creates a personal API-key account and a personal subscription account.
	r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label":    "Ana Relay",
		"harness":  "claude",
		"method":   "api_key",
		"api_key":  "sk-ant-ana-SECRET-4321",
		"base_url": "https://relay.ana.example",
		"key_kind": "auth_token",
		"proxy":    "http://proxy.ana.example:8080",
		"models":   []any{"claude-sonnet-4-6"},
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("ana personal api create: %d %s", r.code, r.raw)
	}
	anaAPIID := r.body["account"].(map[string]any)["id"].(string)

	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label":   "Ana Codex Sub",
		"harness": "codex",
		"method":  "subscription",
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("ana personal sub create: %d %s", r.code, r.raw)
	}
	anaSubID := r.body["account"].(map[string]any)["id"].(string)
	anaSubDir := filepath.Join(private, "model-accounts", anaSubID)
	writeCodexSignIn(t, anaSubDir, "ana@example.com")
	// Drop a symlink pointing outside the credential folder + a lock file: neither may be copied!
	outsideSecret := filepath.Join(t.TempDir(), "host-secret.txt")
	if err := os.WriteFile(outsideSecret, []byte("TOP-SECRET"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSecret, filepath.Join(anaSubDir, "escape.link")); err != nil {
		t.Fatal(err)
	}
	// Place synthetic private Codex conversation histories alongside auth.json;
	// importing into a shared project account MUST NOT migrate any history (T-0991).
	if err := os.MkdirAll(filepath.Join(anaSubDir, "sessions", "2026", "12"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(anaSubDir, "sessions", "2026", "12", "rollout-private.jsonl"),
		[]byte(`{"role":"user","text":"ANA_PRIVATE_CONVERSATION"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(anaSubDir, "history.jsonl"),
		[]byte(`{"prompt":"ANA_PRIVATE_HISTORY"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	// Personal Codex config.toml containing MCP/hooks must NOT be copied to project clones (T-0992).
	if err := os.WriteFile(filepath.Join(anaSubDir, "config.toml"),
		[]byte("[mcp_servers.ana_private]\ncommand = \"node\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(anaSubDir, "session.lock"), []byte("12345"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Bob also creates a personal account that must NEVER be visible or importable by Ana (AUD-04).
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label":   "Bob Secret",
		"harness": "claude",
		"method":  "api_key",
		"api_key": "sk-bob-PRIVATE-9999",
	}, bobCookie)
	if r.code != 200 {
		t.Fatalf("bob personal api create: %d %s", r.code, r.raw)
	}
	bobAPIID := r.body["account"].(map[string]any)["id"].(string)

	// 1. GET /api/project/model-accounts exposes ONLY Ana's own personal accounts (never Bob's, never plaintext keys).
	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, anaA)
	if r.code != 200 {
		t.Fatalf("GET project model accounts: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, "SECRET") || strings.Contains(r.raw, "PRIVATE") || strings.Contains(r.raw, "api_key_sealed") {
		t.Fatalf("GET leaked secret material: %s", r.raw)
	}
	importable, ok := r.body["importable_personal_accounts"].([]any)
	if !ok || len(importable) != 2 {
		t.Fatalf("expected 2 importable personal accounts for ana, got %v", r.body["importable_personal_accounts"])
	}
	foundAnaAPI, foundAnaSub := false, false
	for _, raw := range importable {
		item := raw.(map[string]any)
		id := item["id"].(string)
		if id == bobAPIID {
			t.Fatalf("AUD-04 violation: bob personal account leaked to ana: %v", item)
		}
		if id == anaAPIID {
			foundAnaAPI = true
			if item["api_key_hint"] != "...4321" || item["base_url"] != "https://relay.ana.example" ||
				item["model"] != "claude-sonnet-4-6" || item["signed_in"] != true {
				t.Fatalf("unexpected importable API DTO: %v", item)
			}
		}
		if id == anaSubID {
			foundAnaSub = true
			loginMap := item["login"].(map[string]any)
			if loginMap["email"] != "ana@example.com" || item["signed_in"] != true {
				t.Fatalf("unexpected importable Sub DTO: %v", item)
			}
		}
	}
	if !foundAnaAPI || !foundAnaSub {
		t.Fatalf("missing expected importable accounts: api=%v sub=%v", foundAnaAPI, foundAnaSub)
	}

	// Read-only member (bob) gets empty importable_personal_accounts.
	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, bobA)
	if r.code != 200 {
		t.Fatalf("bob GET: %d %s", r.code, r.raw)
	}
	if bobImp, _ := r.body["importable_personal_accounts"].([]any); len(bobImp) != 0 {
		t.Fatalf("non-editor should get empty importable_personal_accounts, got %v", bobImp)
	}

	// 2. Ana batch-imports both her API-key and Subscription personal accounts (set_default_if_empty defaults to true).
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{anaAPIID, anaSubID, anaAPIID}, // duplicates deduplicated
	}, anaA)
	if r.code != 200 {
		t.Fatalf("import-personal: %d %s", r.code, r.raw)
	}
	if strings.Contains(r.raw, "SECRET") {
		t.Fatalf("import response leaked plaintext key: %s", r.raw)
	}
	if r.body["imported_count"] != float64(2) {
		t.Fatalf("expected imported_count=2, got %v", r.body["imported_count"])
	}
	importedIDs := r.body["imported_ids"].([]any)
	clonedAPIID := importedIDs[0].(string)
	clonedSubID := importedIDs[1].(string)
	if clonedAPIID == anaAPIID || clonedSubID == anaSubID {
		t.Fatalf("cloned accounts must have fresh IDs: %v", importedIDs)
	}

	// Verify defaults were set because projectA had no defaults for claude/codex yet.
	defaults := r.body["defaults"].(map[string]any)
	if defaults["claude"] != clonedAPIID || defaults["codex"] != clonedSubID {
		t.Fatalf("expected defaults set_default_if_empty: %v", defaults)
	}

	// Verify cloned accounts stored with independent project scope and original personal accounts untouched.
	d, err := app.modelAccountStore().Load(ctx)
	if err != nil {
		t.Fatal(err)
	}
	origAPI, ok1 := d.Find(anaAPIID)
	clonedAPI, ok2 := d.Find(clonedAPIID)
	if !ok1 || !ok2 {
		t.Fatalf("missing original or cloned API account: %v %v", ok1, ok2)
	}
	if origAPI.EffectiveScope() != modelaccounts.ScopePersonal || origAPI.OwnerUserID == "" {
		t.Fatalf("original personal account mutated: %+v", origAPI)
	}
	if clonedAPI.EffectiveScope() != modelaccounts.ScopeProject || clonedAPI.ProjectID != projectA ||
		clonedAPI.OwnerUserID != "" || clonedAPI.APIKeySealed == origAPI.APIKeySealed ||
		clonedAPI.BaseURL != origAPI.BaseURL || clonedAPI.Proxy != origAPI.Proxy || clonedAPI.KeyKind != origAPI.KeyKind {
		t.Fatalf("unexpected cloned API account: %+v", clonedAPI)
	}

	// Another project member (bob) can IMMEDIATELY launch with the imported project API-key account!
	bobCtx := &reqCtx{app: app, ctx: ctx, user: "bob", forcedProject: projectA}
	l, err := bobCtx.modelAccountLaunch("bob", "claude", clonedAPIID, false)
	if err != nil || !launchEnv(l, "ANTHROPIC_AUTH_TOKEN", "sk-ant-ana-SECRET-4321") {
		t.Fatalf("bob launch with imported API account failed: %+v %v", l, err)
	}
	// Original personal API key still opens under Ana's owner AAD.
	if plain, err := modelaccounts.OpenAPIKey(origAPI); err != nil || plain != "sk-ant-ana-SECRET-4321" {
		t.Fatalf("original personal key broken after import: %q %v", plain, err)
	}

	// Verify cloned subscription credential folder copied ONLY allowlisted auth.json
	// (no config.toml MCP/hooks, conversation history, symlinks, or locks; personal source untouched).
	clonedSubDir := filepath.Join(private, "model-accounts", clonedSubID)
	if _, err := os.Stat(filepath.Join(clonedSubDir, "auth.json")); err != nil {
		t.Fatalf("cloned sub missing auth.json: %v", err)
	}
	for _, forbidden := range []string{"config.toml", "sessions", "history.jsonl", "escape.link", "session.lock"} {
		if _, err := os.Lstat(filepath.Join(clonedSubDir, forbidden)); !os.IsNotExist(err) {
			t.Fatalf("private history or forbidden file %s leaked into cloned project folder: err=%v", forbidden, err)
		}
	}
	if _, err := os.Stat(filepath.Join(anaSubDir, "auth.json")); err != nil {
		t.Fatalf("original personal sub folder disturbed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(anaSubDir, "sessions", "2026", "12", "rollout-private.jsonl")); err != nil {
		t.Fatalf("original personal conversation history disturbed: %v", err)
	}
	if lSub, err := bobCtx.modelAccountLaunch("bob", "codex", clonedSubID, false); err != nil || !launchEnv(lSub, "CODEX_HOME", clonedSubDir) {
		t.Fatalf("bob launch with imported sub account failed: %+v %v", lSub, err)
	}

	// 3. Re-importing same personal account deduplicates label ("Ana Relay (2)") and preserves existing project default.
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids":          []any{anaAPIID},
		"set_default_if_empty": true,
	}, anaA)
	if r.code != 200 {
		t.Fatalf("second import: %d %s", r.code, r.raw)
	}
	secondAcc := r.body["account"].(map[string]any)
	if secondAcc["label"] != "Ana Relay (2)" {
		t.Fatalf("expected deduplicated label 'Ana Relay (2)', got %v", secondAcc["label"])
	}
	if r.body["defaults"].(map[string]any)["claude"] != clonedAPIID {
		t.Fatalf("existing project default was overwritten: %v", r.body["defaults"])
	}

	// 4. Audit entry recorded.
	assertAudit(t, app, auditProjectModelAccountImportPersonal)
}

func TestProjectModelAccountImportPersonalSecurityAndCleanup(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	app, projectA := permApp(t)
	ctx := context.Background()

	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "bob",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	grantUserCaps(t, app, projectA, "ana", "write", map[string]any{org.CapManageProject: true})
	grant(t, app, projectA, "bob", "read")

	ownerCookie := sessionCookie(app, "owner")
	anaCookie := sessionCookie(app, "ana")
	bobCookie := sessionCookie(app, "bob")
	ownerA := map[string]string{"Cookie": ownerCookie["Cookie"], "X-ARK-Project": projectA}
	anaA := map[string]string{"Cookie": anaCookie["Cookie"], "X-ARK-Project": projectA}
	bobA := map[string]string{"Cookie": bobCookie["Cookie"], "X-ARK-Project": projectA}

	// Create Bob's personal account and Ana's personal subscription account.
	r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Bob Private", "harness": "claude", "method": "api_key", "api_key": "sk-bob-12345678",
	}, bobCookie)
	if r.code != 200 {
		t.Fatalf("bob personal create: %d %s", r.code, r.raw)
	}
	bobID := r.body["account"].(map[string]any)["id"].(string)

	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Sub", "harness": "codex", "method": "subscription",
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("ana sub create: %d %s", r.code, r.raw)
	}
	anaSubID := r.body["account"].(map[string]any)["id"].(string)
	writeCodexSignIn(t, filepath.Join(private, "model-accounts", anaSubID), "ana@example.com")

	// Inject a legacy KeyEnv-based personal account for Ana AND one for Owner directly in store.
	anaOwnerID := (&reqCtx{app: app, ctx: ctx, user: "ana"}).personalOwnerID("ana")
	ownerOwnerID := (&reqCtx{app: app, ctx: ctx, user: "owner"}).personalOwnerID("owner")
	anaEnvID := modelaccounts.NewID()
	ownerEnvID := modelaccounts.NewID()
	if _, err := app.modelAccountStore().Update(ctx, "owner", "test.seed", pyjson.NewObject(), func(d *modelaccounts.Data) error {
		d.Accounts = append(d.Accounts,
			modelaccounts.Account{
				ID: anaEnvID, Label: "Ana Legacy Env", Harness: "claude", Method: modelaccounts.MethodAPIKey,
				KeyEnv: "RELAY_KEY", Scope: modelaccounts.ScopePersonal, OwnerUserID: anaOwnerID, AllProjects: true,
			},
			modelaccounts.Account{
				ID: ownerEnvID, Label: "Owner Legacy Env", Harness: "claude", Method: modelaccounts.MethodAPIKey,
				KeyEnv: "RELAY_KEY", Scope: modelaccounts.ScopePersonal, OwnerUserID: ownerOwnerID, AllProjects: true,
			},
		)
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	// 1. AUD-04: Ana cannot import Bob's personal account (404).
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{bobID},
	}, anaA); r.code != 404 {
		t.Fatalf("AUD-04 cross-user import should fail 404: %d %s", r.code, r.raw)
	}

	// 2. Empty account_ids -> 400.
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{},
	}, anaA); r.code != 400 {
		t.Fatalf("empty account_ids should fail 400: %d %s", r.code, r.raw)
	}

	// 3. Non-admin importing a KeyEnv personal account is rejected with 403 MODEL_ACCOUNT_KEY_ENV_ADMIN,
	//    AND any subscription dir created earlier in the same batch is cleaned up!
	beforeEntries, _ := os.ReadDir(filepath.Join(private, "model-accounts"))
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{anaSubID, anaEnvID},
	}, anaA)
	if r.code != 403 || r.errCode() != "MODEL_ACCOUNT_KEY_ENV_ADMIN" {
		t.Fatalf("non-admin KeyEnv import should fail 403 MODEL_ACCOUNT_KEY_ENV_ADMIN: %d %s", r.code, r.raw)
	}
	afterEntries, _ := os.ReadDir(filepath.Join(private, "model-accounts"))
	if len(afterEntries) != len(beforeEntries) {
		t.Fatalf("orphan subscription dir left behind after failed batch: before=%d after=%d", len(beforeEntries), len(afterEntries))
	}

	// 4. Org admin CAN import their own KeyEnv personal account, and set_default_if_empty=false leaves default empty.
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids":          []any{ownerEnvID},
		"set_default_if_empty": false,
	}, ownerA)
	if r.code != 200 {
		t.Fatalf("admin KeyEnv import failed: %d %s", r.code, r.raw)
	}
	if r.body["defaults"].(map[string]any)["claude"] != nil {
		t.Fatalf("set_default_if_empty=false should not set default: %v", r.body["defaults"])
	}

	// 5. Read-only member, agent token, task read token, and mobile token are all rejected with 403.
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{bobID},
	}, bobA); r.code != 403 {
		t.Fatalf("read-only member should get 403: %d %s", r.code, r.raw)
	}
	tok, err := app.Org.CreateAgentToken(ctx, "ana", pyjson.NewObject("label", "agent-write", "scope", "write"))
	if err != nil {
		t.Fatal(err)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{anaSubID},
	}, map[string]string{
		"Cookie":        anaCookie["Cookie"],
		"Authorization": "Bearer " + pyjson.Str(tok.Value("token")),
		"X-ARK-Project": projectA,
	}); r.code != 403 || r.errCode() != "AGENT_TOKEN_FORBIDDEN" {
		t.Fatalf("agent token should get 403 AGENT_TOKEN_FORBIDDEN: %d %s", r.code, r.raw)
	}
	sess := startEcho(t, app, as(app, "ana", projectA), nil)
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{anaSubID},
	}, map[string]string{
		"Cookie":           anaCookie["Cookie"],
		"X-ARK-Read-Token": sess["read_token"].(string),
		"X-ARK-Project":    projectA,
	}); r.code != 403 || r.errCode() != "AGENT_TOKEN_FORBIDDEN" {
		t.Fatalf("task read token should get 403 AGENT_TOKEN_FORBIDDEN: %d %s", r.code, r.raw)
	}
	app.Bind("0.0.0.0", 8765)
	pairToken, _ := pairPhone(t, app, "owner", projectA, "full")
	mobHdr := mobileHeader(pairToken)
	mobHdr["X-ARK-Project"] = projectA
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedImportPersonalPath, map[string]any{
		"account_ids": []any{ownerEnvID},
	}, mobHdr); r.code != 403 {
		t.Fatalf("mobile token should get 403: %d %s", r.code, r.raw)
	}
}
