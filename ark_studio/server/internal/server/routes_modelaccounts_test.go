// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

func modelAccountsTestEnv(t *testing.T) (string, map[string]string) {
	t.Helper()
	private := t.TempDir()
	t.Setenv("ARK_PRIVATE_DIR", private)
	// Never the real CLI folders of this machine.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("GEMINI_CLI_HOME", "")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", "")
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	// Nor this machine's key variables (they would make a host entry appear).
	for _, h := range modelaccounts.Harnesses {
		spec, _ := modelaccounts.SpecOf(h)
		for _, name := range spec.SetupKeys {
			t.Setenv(name, "")
		}
	}
	// No relay is asked for its models or quota: tests answer for it.
	oldGet := modelaccounts.HTTPGet
	modelaccounts.HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 403, []byte(`{"error":{"message":"API key group platform is not gemini"}}`), nil
	}
	t.Cleanup(func() { modelaccounts.HTTPGet = oldGet })
	oldQuotaGet := modelaccounts.QuotaHTTPGet
	modelaccounts.QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 404, []byte(`{"error":"mocked"}`), nil
	}
	modelaccounts.ResetQuotaCache()
	t.Cleanup(func() {
		modelaccounts.QuotaHTTPGet = oldQuotaGet
		modelaccounts.ResetQuotaCache()
	})
	vals := map[string]string{"RELAY_KEY": "sk-relay-SECRET-value-0123456789"}
	old := modelAccountEnv
	modelAccountEnv = func(k string) string {
		if v, ok := vals[k]; ok {
			return v
		}
		return os.Getenv(k)
	}
	t.Cleanup(func() { modelAccountEnv = old })
	return private, vals
}

// Settings › Agent providers › Model accounts: org admins manage them;
// no reply carries a key or token; members see only what they may use.
func TestModelAccountsRoutes(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	ana := sessionCookie(app, "ana")
	ana["X-ARK-Project"] = projectID

	r := gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	if r.code != 200 || len(r.body["accounts"].([]any)) != 0 || len(r.body["default_setup"].([]any)) != 7 {
		t.Fatalf("empty list: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "GET", modelAccountsPath, nil, ana); r.code != 403 {
		t.Fatalf("member: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "x", "harness": "codex", "method": "subscription"}, ana); r.code != 403 {
		t.Fatalf("member create: %d %s", r.code, r.raw)
	}
	// A key value in the variable field is refused.
	if r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Bad", "harness": "codex", "method": "api_key",
		"key_env": "sk-relay-SECRET-value-0123456789"}, owner); r.code != 400 || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("key as name: %d %s", r.code, r.raw)
	}

	// An API-key relay account for everyone, a subscription account for ana only.
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Relay", "harness": "codex", "method": "api_key",
		"key_env": "RELAY_KEY", "base_url": "https://relay.example/v1", "all_members": true, "all_projects": true,
		"proxy": "http://proxy.example:3128"}, owner)
	if r.code != 200 {
		t.Fatalf("create relay: %d %s", r.code, r.raw)
	}
	relay := r.body["account"].(map[string]any)
	relayID := relay["id"].(string)
	login := relay["login"].(map[string]any)
	if login["state"] != "key_set" || login["key_env"] != "RELAY_KEY" || login["ready"] != true || relay["proxy"] != "http://proxy.example:3128" {
		t.Fatalf("relay: %s", r.raw)
	}
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Team", "harness": "codex", "method": "subscription",
		"all_members": false, "members": []any{"ana"}, "all_projects": false, "projects": []any{projectID}}, owner)
	if r.code != 200 {
		t.Fatalf("create team: %d %s", r.code, r.raw)
	}
	teamID := r.body["account"].(map[string]any)["id"].(string)
	dir := filepath.Join(private, "model-accounts", teamID)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		t.Fatalf("account folder: %v", err)
	}
	// Signed in by the CLI (here: its file written directly).
	payload := base64.RawURLEncoding.EncodeToString([]byte(`{"email":"team@example.com","https://api.openai.com/auth":{"chatgpt_plan_type":"team"}}`))
	auth := `{"tokens":{"id_token":"h.` + payload + `.s","access_token":"tok-SECRET-access-0123456789","refresh_token":"tok-SECRET-refresh"}}`
	if err := os.WriteFile(filepath.Join(dir, "auth.json"), []byte(auth), 0o600); err != nil {
		t.Fatal(err)
	}
	r = gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	if strings.Contains(r.raw, "SECRET") || strings.Contains(r.raw, "sk-relay") {
		t.Fatalf("a secret leaked: %s", r.raw)
	}
	if !strings.Contains(r.raw, "team@example.com") || !strings.Contains(r.raw, `"plan": "team"`) {
		t.Fatalf("login shown: %s", r.raw)
	}

	// The project default, set by a project admin (the owner here).
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": relayID}},
		map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectID}); r.code != 200 {
		t.Fatalf("default: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": relayID}}, ana); r.code != 403 {
		t.Fatalf("member default: %d %s", r.code, r.raw)
	}

	// ana sees both, the launch options say which is the default.
	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, ana)
	if r.code != 200 || len(r.body["accounts"].([]any)) != 2 || r.body["can_edit"] != false ||
		r.body["defaults"].(map[string]any)["codex"] != relayID || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("project accounts: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "GET", "/api/agent-sessions/presets", nil, ana)
	var codex map[string]any
	for _, p := range r.body["presets"].([]any) {
		if p.(map[string]any)["id"] == "codex" {
			codex = p.(map[string]any)
		}
	}
	if codex == nil || codex["default_account"] != relayID || len(codex["account_options"].([]any)) != 2 || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("presets: %s", r.raw)
	}

	// The launch hook: env and arguments for each account, permissions enforced.
	ctx := context.Background()
	c := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: projectID}
	l, err := c.modelAccountLaunch("ana", "codex", teamID, false)
	if err != nil || l.ConfigDir != dir || !launchEnv(l, "CODEX_HOME", dir) {
		t.Fatalf("team launch: %+v %v", l, err)
	}
	l, err = c.modelAccountLaunch("ana", "codex", relayID, true)
	if err != nil || !launchEnv(l, "RELAY_KEY", "sk-relay-SECRET-value-0123456789") || !launchEnv(l, "HTTPS_PROXY", "http://proxy.example:3128") ||
		!strings.Contains(strings.Join(l.Args, " "), "relay.example") {
		t.Fatalf("relay launch: %+v %v", l, err)
	}
	if _, err := c.modelAccountLaunch("ana", "codex", teamID, true); err == nil || !strings.Contains(err.Error(), "Linux account") {
		t.Fatalf("isolated subscription: %v", err)
	}
	if _, err := c.modelAccountLaunch("ana", "claude", teamID, false); err == nil {
		t.Fatal("wrong harness")
	}
	vic := &reqCtx{app: app, ctx: ctx, user: "vic", forcedProject: projectID}
	if _, err := vic.modelAccountLaunch("vic", "codex", teamID, false); err == nil || !strings.Contains(err.Error(), "may not use") {
		t.Fatalf("not listed: %v", err)
	}
	if got := vic.modelAccountDefault("vic", "codex"); got != relayID {
		t.Fatalf("vic default: %q", got)
	}
	opts, _ := vic.modelAccountOptions("vic", "codex")
	if len(opts) != 1 {
		t.Fatalf("vic options: %v", opts)
	}

	// Default proxy, sign-out, removal (the folder ARK made goes with it).
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"proxy": "http://u:p@proxy.example:1"}, owner); r.code != 400 {
		t.Fatalf("proxy with password: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"proxy": "http://proxy.example:8080"}, owner); r.code != 200 || r.body["proxy"] != "http://proxy.example:8080" {
		t.Fatalf("proxy: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+teamID+"/signout", map[string]any{}, owner); r.code != 200 {
		t.Fatalf("sign out: %d %s", r.code, r.raw)
	}
	if _, err := os.Stat(filepath.Join(dir, "auth.json")); !os.IsNotExist(err) {
		t.Fatal("auth.json kept")
	}
	if _, err := c.modelAccountLaunch("ana", "codex", teamID, false); err == nil || !strings.Contains(err.Error(), "not signed in") {
		t.Fatalf("signed out launch: %v", err)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+teamID+"/delete", map[string]any{}, owner); r.code != 200 {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("folder kept")
	}
	if _, err := c.modelAccountLaunch("ana", "codex", teamID, false); err == nil || !strings.Contains(err.Error(), "no longer exists") {
		t.Fatalf("removed launch: %v", err)
	}

	// Every change is in the audit log.
	entries, err := app.Org.ListAudit(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, e := range entries {
		m := e.(interface{ Value(string) any })
		if s, ok := m.Value("action").(string); ok {
			seen[s] = true
		}
	}
	for _, action := range []string{auditModelAccountAdd, auditModelAccountDefault, auditModelAccountProxy,
		auditModelAccountSignout, auditModelAccountRemove} {
		if !seen[action] {
			t.Errorf("audit lacks %s: %v", action, seen)
		}
	}
}

// A folder that is already signed in can be registered; ARK never deletes it.
func TestModelAccountImportDir(t *testing.T) {
	modelAccountsTestEnv(t)
	home := os.Getenv("HOME")
	existing := filepath.Join(home, ".codex-team")
	if err := os.MkdirAll(existing, 0o755); err != nil {
		t.Fatal(err)
	}
	app, _ := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	if r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Default", "harness": "codex",
		"method": "subscription", "config_dir": "~/.codex"}, owner); r.code != 400 {
		t.Fatalf("the default folder stays the server's own: %d %s", r.code, r.raw)
	}
	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Second", "harness": "codex",
		"method": "subscription", "config_dir": "~/.codex-team"}, owner)
	if r.code != 200 {
		t.Fatalf("import: %d %s", r.code, r.raw)
	}
	acct := r.body["account"].(map[string]any)
	if acct["imported"] != true {
		t.Fatalf("imported: %s", r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Again", "harness": "codex",
		"method": "subscription", "config_dir": existing}, owner); r.code != 409 {
		t.Fatalf("same folder twice: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+acct["id"].(string)+"/delete", map[string]any{}, owner); r.code != 200 {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
	if _, err := os.Stat(existing); err != nil {
		t.Fatal("an imported folder was deleted")
	}
}

func TestModelAccountRoutesAreGoOnly(t *testing.T) {
	want := map[string]bool{}
	for _, r := range modelAccountsGoOnly {
		want[r.ID] = true
	}
	for _, r := range GoOnlyRoutes {
		delete(want, r.ID)
	}
	if len(want) != 0 {
		t.Fatalf("missing from GoOnlyRoutes: %v", want)
	}
	if !reModelAccount.MatchString("/api/server/model-accounts/ma_0123456789/login") ||
		reModelAccount.MatchString("/api/server/model-accounts/settings") ||
		!reModelAccountSocket.MatchString("/api/server/model-accounts/login/sh_0123456789abcdef/ws") {
		t.Fatal("route patterns")
	}
}

func launchEnv(l *modelaccounts.Launch, k, v string) bool {
	for _, kv := range l.Env {
		if kv[0] == k && kv[1] == v {
			return true
		}
	}
	return false
}

// A registered folder whose auth.json holds an API key and whose
// config.toml names a relay is an API-key account with that relay; its key
// never leaves the server.  There is no server-wide default: only a project
// (or personal) default picks it.
func TestModelAccountImportedKeyFolderAndServerDefault(t *testing.T) {
	modelAccountsTestEnv(t)
	home := os.Getenv("HOME")
	relayDir := filepath.Join(home, ".codex-accounts", "relay")
	if err := os.MkdirAll(relayDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(relayDir, "auth.json"),
		[]byte(`{"auth_mode":"apikey","OPENAI_API_KEY":"sk-SECRET-relay-0123456789abcdef","tokens":null}`), 0o600)
	_ = os.WriteFile(filepath.Join(relayDir, "config.toml"), []byte("model_provider = \"relay\"\n\n[model_providers.relay]\n"+
		"name = \"Relay\"\nbase_url = \"https://relay.example/v1?token=SECRET\"\nwire_api = \"responses\"\n"), 0o600)
	app, projectID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Relay folder", "harness": "codex",
		"method": "subscription", "config_dir": "~/.codex-accounts/relay"}, owner)
	if r.code != 200 {
		t.Fatalf("import: %d %s", r.code, r.raw)
	}
	acct := r.body["account"].(map[string]any)
	id := acct["id"].(string)
	login := acct["login"].(map[string]any)
	if acct["kind"] != "api_key" || login["kind"] != "api_key" || login["method"] != "api_key" || login["ready"] != true ||
		login["base_url"] != "https://relay.example/v1" || login["provider"] != "Relay" || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("relay folder: %s", r.raw)
	}

	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"defaults": map[string]any{"codex": id}}, owner); r.code != 400 ||
		!strings.Contains(r.raw, "MODEL_ACCOUNT_SERVER_DEFAULT") {
		t.Fatalf("no server-wide default: %d %s", r.code, r.raw)
	}
	c := &reqCtx{app: app, ctx: context.Background(), user: "owner", forcedProject: projectID}
	if got := c.modelAccountDefault("owner", "codex"); got != "" {
		t.Fatalf("no fallback without a personal or project default: %q", got)
	}
	projectHeaders := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectID}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": id}}, projectHeaders); r.code != 200 ||
		r.body["defaults"].(map[string]any)["codex"] != id {
		t.Fatalf("project default: %d %s", r.code, r.raw)
	}
	if got := c.modelAccountDefault("owner", "codex"); got != id {
		t.Fatalf("project default used: %q", got)
	}
	opts, def := c.modelAccountOptions("owner", "codex")
	optsJSON := string(pyjson.Dumps(opts))
	if def != id || len(opts) != 1 || strings.Contains(optsJSON, "SECRET") || !strings.Contains(optsJSON, "api_key") ||
		!strings.Contains(optsJSON, "relay.example") {
		t.Fatalf("options: %s %q", optsJSON, def)
	}
	l, err := c.modelAccountLaunch("owner", "codex", id, false)
	if err != nil || l.ConfigDir == "" || !launchEnv(l, "CODEX_HOME", l.ConfigDir) {
		t.Fatalf("launch: %+v %v", l, err)
	}
	if r := gpuCall(t, app, "POST", modelAccountsPath+"/"+id+"/delete", map[string]any{}, owner); r.code != 200 {
		t.Fatalf("delete: %d %s", r.code, r.raw)
	}
	if got := c.modelAccountDefault("owner", "codex"); got != "" {
		t.Fatalf("delete clears the project default: %q", got)
	}
}

// Gemini accounts: both ways in, extra models, the relay's refusal on the row.
func TestModelAccountsGemini(t *testing.T) {
	_, _ = modelAccountsTestEnv(t)
	app, _ := authDesktopApp(t)
	owner := sessionCookie(app, "owner")

	r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Gemini relay", "harness": "gemini", "method": "api_key",
		"key_env": "RELAY_KEY", "base_url": "https://relay.example", "models": []any{"gemini-4-carbon", "gemini-4-neon"},
		"all_members": true, "all_projects": true}, owner)
	if r.code != 200 {
		t.Fatalf("create: %d %s", r.code, r.raw)
	}
	acct := r.body["account"].(map[string]any)
	id := acct["id"].(string)
	if extra := acct["models"].([]any); len(extra) != 2 || extra[1] != "gemini-4-neon" {
		t.Fatalf("extra models: %s", r.raw)
	}
	r = gpuCall(t, app, "POST", modelAccountsPath+"/"+id+"/models", map[string]any{}, owner)
	acct = r.body["account"].(map[string]any)
	info := acct["models_info"].(map[string]any)
	problem, _ := acct["problem"].(map[string]any)
	if r.code != 200 || !strings.Contains(info["error"].(string), "API key group platform is not gemini") ||
		problem == nil || problem["code"] != modelaccounts.ProblemRelayPlatform || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("relay refusal on the row: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", modelAccountsPath, map[string]any{"label": "Google", "harness": "gemini", "method": "subscription"}, owner)
	if r.code != 200 || r.body["account"].(map[string]any)["login"].(map[string]any)["state"] != "signed_out" {
		t.Fatalf("google account: %d %s", r.code, r.raw)
	}
	gid := r.body["account"].(map[string]any)["id"].(string)
	modelaccounts.NoteProblem(gid, modelaccounts.ProblemOf("This client is no longer supported for Gemini Code Assist for individuals.", "login"))
	t.Cleanup(func() { modelaccounts.NoteProblem(gid, nil) })
	r = gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	found := false
	for _, x := range r.body["accounts"].([]any) {
		a := x.(map[string]any)
		if a["id"] == gid {
			p, _ := a["problem"].(map[string]any)
			found = p != nil && p["code"] == modelaccounts.ProblemGoogleRetired
		}
	}
	if !found {
		t.Fatalf("login problem on the row: %s", r.raw)
	}
	// No server-wide default for Gemini either, and an unknown harness refused.
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"defaults": map[string]any{"gemini": id}}, owner); r.code != 400 {
		t.Fatalf("gemini default: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{"defaults": map[string]any{"shell": id}}, owner); r.code != 400 {
		t.Fatalf("shell has no accounts: %d %s", r.code, r.raw)
	}
}
