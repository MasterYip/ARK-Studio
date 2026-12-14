// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
	"arkstudio/go/internal/org"
)

// installFakeCodexCLI puts a tiny executable `codex` on PATH for PTY login tests.
func installFakeCodexCLI(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	path := filepath.Join(bin, "codex")
	script := "#!/bin/sh\necho 'fake codex login'\nsleep 30\n"
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

// wsCall performs a GET request with optional Origin header (used to test WS route guards).
func wsCall(t *testing.T, app *App, path string, headers map[string]string) gpuReply {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765"+path, nil)
	req.Host = "127.0.0.1:8765"
	req.RemoteAddr = "127.0.0.1:43210"
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	app.ServeHTTP(w, req)
	r := gpuReply{code: w.Code, raw: w.Body.String()}
	_ = parseJSONInto(w.Body.Bytes(), &r.body)
	return r
}

func parseJSONInto(raw []byte, out *map[string]any) error {
	if len(raw) == 0 {
		return nil
	}
	obj, ok := pyjson.LoadsObject(string(raw))
	if !ok {
		return nil
	}
	*out = toStdMap(obj)
	return nil
}

func toStdMap(obj *pyjson.Object) map[string]any {
	if obj == nil {
		return nil
	}
	m := map[string]any{}
	for _, k := range obj.Keys() {
		m[k] = toStdVal(obj.Value(k))
	}
	return m
}

func toStdVal(v any) any {
	switch x := v.(type) {
	case *pyjson.Object:
		return toStdMap(x)
	case []any:
		out := make([]any, len(x))
		for i := range x {
			out[i] = toStdVal(x[i])
		}
		return out
	default:
		return v
	}
}

func TestPersonalModelAccountsParityAndSecurity(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	installFakeCodexCLI(t)
	app, projectID := permApp(t)
	ctx := context.Background()

	anaCookie := sessionCookie(app, "ana")
	ownerCookie := sessionCookie(app, "owner")
	anaProj := map[string]string{"Cookie": anaCookie["Cookie"], "X-ARK-Project": projectID}

	// 1. Create personal subscription account (no api_key required) with proxy + models.
	r := gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Codex Sub", "harness": "codex", "method": "subscription",
		"proxy": "http://proxy.personal.example:8080", "models": []any{"gpt-5.4"}, "set_default": true,
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("create personal sub: %d %s", r.code, r.raw)
	}
	subAcc := r.body["account"].(map[string]any)
	subID := subAcc["id"].(string)
	subDir := filepath.Join(private, "model-accounts", subID)
	if fi, err := os.Stat(subDir); err != nil || !fi.IsDir() {
		t.Fatalf("personal sub dir missing: %v", err)
	}
	if subAcc["method"] != "subscription" || subAcc["signed_in"] != false || subAcc["effective_proxy"] != "http://proxy.personal.example:8080" {
		t.Fatalf("personal sub DTO: %v", subAcc)
	}

	// Sign in folder -> signed_in true, who populated -> signout clears it.
	writeCodexSignIn(t, subDir, "ana@personal.example")
	r = gpuCall(t, app, "GET", personalModelAccountsPath+"?project="+projectID, nil, anaCookie)
	if r.code != 200 {
		t.Fatalf("GET personal: %d %s", r.code, r.raw)
	}
	gotSub := personalAccountInList(t, app, anaCookie, subID)
	if gotSub["signed_in"] != true || !strings.Contains(gotSub["who"].(string), "ana@personal.example") {
		t.Fatalf("signed in personal DTO: %v", gotSub)
	}
	for _, field := range []string{"method", "signed_in", "who", "usage", "rate_limits", "quota", "problem", "cooldown_until", "effective_proxy", "models", "key_kind", "proxy", "base_url", "key_hint"} {
		if _, exists := gotSub[field]; !exists {
			t.Fatalf("personal DTO missing field %q: %v", field, gotSub)
		}
	}
	effRes := r.body["effective_resolution"].(map[string]any)
	codexRes := effRes["codex"].(map[string]any)
	if codexRes["account_id"] != subID || codexRes["scope"] != "personal" || codexRes["reason"] != "personal_default" {
		t.Fatalf("effective_resolution codex: %v", codexRes)
	}

	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/"+subID+"/signout", map[string]any{}, anaCookie)
	if r.code != 200 || r.body["account"].(map[string]any)["signed_in"] != false {
		t.Fatalf("personal signout: %d %s", r.code, r.raw)
	}
	if _, err := os.Stat(filepath.Join(subDir, "auth.json")); !os.IsNotExist(err) {
		t.Fatal("signout did not remove auth.json")
	}

	// 2. Personal API-key account + /models refresh.
	oldGet := modelaccounts.HTTPGet
	modelaccounts.HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 200, []byte(`{"data":[{"id":"gpt-5.4-personal","display_name":"GPT Personal"}]}`), nil
	}
	t.Cleanup(func() { modelaccounts.HTTPGet = oldGet })

	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Relay", "harness": "codex", "method": "api_key",
		"api_key": "sk-personal-SECRET-4242", "base_url": "https://relay.ana.example/v1",
		"models": []any{"custom-model"},
	}, anaCookie)
	if r.code != 200 || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("create personal api_key: %d %s", r.code, r.raw)
	}
	apiAcc := r.body["account"].(map[string]any)
	apiID := apiAcc["id"].(string)
	if apiAcc["key_hint"] != "...4242" || apiAcc["signed_in"] != true || !strings.Contains(apiAcc["who"].(string), "...4242") {
		t.Fatalf("personal api_key DTO: %v", apiAcc)
	}
	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/"+apiID+"/models", map[string]any{}, anaCookie)
	if r.code != 200 || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("personal /models: %d %s", r.code, r.raw)
	}
	if modelsObj, ok := r.body["models"].(map[string]any); !ok || len(modelsObj["listed"].([]any)) != 1 {
		t.Fatalf("personal /models response: %s", r.raw)
	}

	// 3. Personal quota check (Antigravity + Codex supported; Gemini subscription unsupported -> 400).
	oldAgy := modelaccounts.AgyUsage
	modelaccounts.AgyUsage = func(dir, proxy string, direct bool) ([]byte, string) {
		return []byte(`{"status":"SUCCESS","num_turns":0,"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-5h","window":"5h","remaining_fraction":0.85,"reset_time":"2099-01-01T00:00:00Z"}]}]}}}`), ""
	}
	t.Cleanup(func() { modelaccounts.AgyUsage = oldAgy })
	oldQuotaHTTP := modelaccounts.QuotaHTTPGet
	modelaccounts.QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 404, []byte(`{"error":"not found"}`), nil
	}
	t.Cleanup(func() { modelaccounts.QuotaHTTPGet = oldQuotaHTTP })

	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Gemini Sub", "harness": "gemini", "method": "subscription",
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("create personal gemini sub: %d %s", r.code, r.raw)
	}
	gemSubID := r.body["account"].(map[string]any)["id"].(string)
	if r := gpuCall(t, app, "POST", personalModelAccountsPath+"/"+gemSubID+"/quota", map[string]any{}, anaCookie); r.code != 400 {
		t.Fatalf("unsupported gemini subscription quota must fail 400: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Agy", "harness": "antigravity", "method": "subscription",
	}, anaCookie)
	if r.code != 200 {
		t.Fatalf("create personal agy: %d %s", r.code, r.raw)
	}
	agyID := r.body["account"].(map[string]any)["id"].(string)
	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/"+agyID+"/quota", map[string]any{}, anaCookie)
	if r.code != 200 || r.body["quota"] == nil {
		t.Fatalf("personal agy /quota: %d %s", r.code, r.raw)
	}

	// 4. PTY Login + root guard + cross-user isolation + token rejection.
	oldRoot := serverIsRoot
	serverIsRoot = func() bool { return true }
	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/"+subID+"/login", map[string]any{"mode": "device"}, anaCookie)
	serverIsRoot = oldRoot
	if r.code != 403 || r.errCode() != "TERMINAL_ROOT" {
		t.Fatalf("personal login root guard: %d %s", r.code, r.raw)
	}

	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/"+subID+"/login", map[string]any{"mode": "device", "cols": 80, "rows": 24}, anaCookie)
	if r.code != 200 {
		t.Fatalf("personal login spawn: %d %s", r.code, r.raw)
	}
	tid, _ := r.body["id"].(string)
	ticket, _ := r.body["ticket"].(string)
	wsPath, _ := r.body["ws_path"].(string)
	if tid == "" || ticket == "" || wsPath != personalModelAccountsPath+"/login/"+tid+"/ws" || r.body["command"] == "" {
		t.Fatalf("personal login shape: %s", r.raw)
	}
	t.Cleanup(func() {
		_ = gpuCall(t, app, "POST", personalModelAccountsPath+"/login/"+tid+"/kill", map[string]any{}, anaCookie)
	})

	// Cross-user isolation: owner (even org owner!) CANNOT act on ana's account or login terminal.
	for _, action := range []string{"login", "signout", "models", "quota"} {
		if r := gpuCall(t, app, "POST", personalModelAccountsPath+"/"+subID+"/"+action, map[string]any{}, ownerCookie); r.code != 404 {
			t.Fatalf("owner personal %s on ana account: %d %s", action, r.code, r.raw)
		}
	}
	if r := gpuCall(t, app, "POST", personalModelAccountsPath+"/login/"+tid+"/ticket", map[string]any{}, ownerCookie); r.code != 404 {
		t.Fatalf("owner ticket on ana terminal: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", personalModelAccountsPath+"/login/"+tid+"/kill", map[string]any{}, ownerCookie); r.code != 404 {
		t.Fatalf("owner kill on ana terminal: %d %s", r.code, r.raw)
	}
	if r := wsCall(t, app, wsPath+"?ticket="+ticket, map[string]string{
		"Cookie": ownerCookie["Cookie"], "Origin": "http://127.0.0.1:8765",
	}); r.code != 404 && r.code != 403 {
		t.Fatalf("owner ws attach on ana terminal: %d %s", r.code, r.raw)
	}

	// Agent/session/read/mobile tokens strictly denied with 403 on all personal action/login routes.
	sessTok, _, err := app.Org.CreateSessionToken(ctx, "ana", "s_t0590", "write", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	sessHdr := map[string]string{"Authorization": "Bearer " + sessTok}
	for _, path := range []string{
		personalModelAccountsPath + "/" + subID + "/login",
		personalModelAccountsPath + "/" + subID + "/signout",
		personalModelAccountsPath + "/" + subID + "/models",
		personalModelAccountsPath + "/" + agyID + "/quota",
		personalModelAccountsPath + "/login/" + tid + "/ticket",
		personalModelAccountsPath + "/login/" + tid + "/kill",
	} {
		if r := gpuCall(t, app, "POST", path, map[string]any{}, sessHdr); r.code != 403 {
			t.Fatalf("session token on %s: %d %s", path, r.code, r.raw)
		}
	}
	if r := wsCall(t, app, wsPath+"?ticket="+ticket, map[string]string{
		"Authorization": "Bearer " + sessTok, "Origin": "http://127.0.0.1:8765",
	}); r.code != 403 {
		t.Fatalf("session token on personal ws: %d %s", r.code, r.raw)
	}

	// Owner (ana) CAN reissue ticket and kill her own login terminal (and WS without Upgrade returns 426).
	if r := wsCall(t, app, wsPath+"?ticket="+ticket, map[string]string{
		"Cookie": anaCookie["Cookie"], "Origin": "http://127.0.0.1:8765",
	}); r.code != 426 {
		t.Fatalf("ana ws valid ticket (no upgrade): got %d (%s), want 426", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/login/"+tid+"/ticket", map[string]any{}, anaProj)
	if r.code != 200 || r.body["ticket"] == "" || r.body["ws_path"] != wsPath {
		t.Fatalf("ana ticket reissue: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", personalModelAccountsPath+"/login/"+tid+"/kill", map[string]any{}, anaCookie)
	if r.code != 200 || r.body["closed"] != true {
		t.Fatalf("ana kill: %d %s", r.code, r.raw)
	}
}

func TestProjectOwnedPoolCRUDAndSecurity(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	installFakeCodexCLI(t)
	app, projectA := permApp(t)
	ctx := context.Background()
	projectB := newProjectFor(t, app, "owner", "Project B")

	// Create non-admin member bob; give ana manage_project on projectA, and bob manage_project on projectB.
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "bob",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	grantUserCaps(t, app, projectA, "ana", "write", map[string]any{org.CapManageProject: true})
	grant(t, app, projectA, "bob", "read")
	grantUserCaps(t, app, projectB, "bob", "write", map[string]any{org.CapManageProject: true})

	ownerA := map[string]string{"Cookie": sessionCookie(app, "owner")["Cookie"], "X-ARK-Project": projectA}
	anaA := map[string]string{"Cookie": sessionCookie(app, "ana")["Cookie"], "X-ARK-Project": projectA}
	bobA := map[string]string{"Cookie": sessionCookie(app, "bob")["Cookie"], "X-ARK-Project": projectA}
	bobB := map[string]string{"Cookie": sessionCookie(app, "bob")["Cookie"], "X-ARK-Project": projectB}

	// Non-manager (bob on projectA) gets 403.
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "NoPerm", "harness": "codex", "method": "api_key", "api_key": "sk-12345678",
	}, bobA); r.code != 403 {
		t.Fatalf("non-manager create: %d %s", r.code, r.raw)
	}

	// Non-admin manager cannot reference key_env (403 MODEL_ACCOUNT_KEY_ENV_ADMIN).
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "EnvDenied", "harness": "codex", "method": "api_key", "key_env": "RELAY_KEY",
	}, anaA); r.code != 403 || r.errCode() != "MODEL_ACCOUNT_KEY_ENV_ADMIN" {
		t.Fatalf("non-admin key_env: %d %s", r.code, r.raw)
	}

	// Org admin CAN create a project-owned account using key_env.
	r := gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "Admin Env Proj", "harness": "claude", "method": "api_key", "key_env": "RELAY_KEY",
	}, ownerA)
	if r.code != 200 {
		t.Fatalf("admin key_env create: %d %s", r.code, r.raw)
	}
	adminEnvID := r.body["account"].(map[string]any)["id"].(string)

	// Project manager (ana) creates sealed api_key project-owned account + sets as default.
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "Team Sealed Codex", "harness": "codex", "method": "api_key",
		"api_key": "sk-proj-SECRET-7777", "base_url": "https://relay.team.example/v1",
		"proxy": "http://proxy.team.example:8080", "models": []any{"gpt-5.4-team"}, "set_default": true,
	}, anaA)
	if r.code != 200 || strings.Contains(r.raw, "SECRET") {
		t.Fatalf("project owned api_key create: %d %s", r.code, r.raw)
	}
	apiAcc := r.body["account"].(map[string]any)
	apiID := apiAcc["id"].(string)
	if apiAcc["scope"] != "project" || apiAcc["project_id"] != projectA || apiAcc["key_hint"] != "...7777" ||
		apiAcc["signed_in"] != true || apiAcc["is_default"] != true {
		t.Fatalf("project owned api DTO: %v", apiAcc)
	}
	// Verify choices includes project-owned account and defaults points to it.
	if r.body["defaults"].(map[string]any)["codex"] != apiID {
		t.Fatalf("defaults after set_default: %v", r.body["defaults"])
	}
	foundChoice := false
	for _, ch := range r.body["choices"].([]any) {
		if ch.(map[string]any)["id"] == apiID {
			foundChoice = true
		}
	}
	if !foundChoice {
		t.Fatalf("choices missing project-owned account: %v", r.body["choices"])
	}
	// Any project member (bob) can launch a session using project-owned sealed key!
	bobCtx := &reqCtx{app: app, ctx: ctx, user: "bob", forcedProject: projectA}
	l, err := bobCtx.modelAccountLaunch("bob", "codex", apiID, false)
	if err != nil || !launchEnv(l, "OPENAI_API_KEY", "sk-proj-SECRET-7777") {
		t.Fatalf("member launch of project-owned sealed account: %+v %v", l, err)
	}

	// Update via POST, PATCH, and PUT.
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+apiID, map[string]any{"label": "Team POST"}, anaA); r.code != 200 ||
		r.body["account"].(map[string]any)["label"] != "Team POST" {
		t.Fatalf("owned POST update: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PATCH", projectModelAccountsOwnedPath+"/"+apiID, map[string]any{"label": "Team PATCH"}, anaA); r.code != 200 ||
		r.body["account"].(map[string]any)["label"] != "Team PATCH" {
		t.Fatalf("owned PATCH update: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "PUT", projectModelAccountsOwnedPath+"/"+apiID, map[string]any{"label": "Team PUT"}, anaA); r.code != 200 ||
		r.body["account"].(map[string]any)["label"] != "Team PUT" {
		t.Fatalf("owned PUT update: %d %s", r.code, r.raw)
	}

	// Models refresh on project-owned account.
	oldGet := modelaccounts.HTTPGet
	modelaccounts.HTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		return 200, []byte(`{"data":[{"id":"gpt-5.4-team-relay"}]}`), nil
	}
	t.Cleanup(func() { modelaccounts.HTTPGet = oldGet })
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+apiID+"/models", map[string]any{}, anaA)
	if r.code != 200 || r.body["models"] == nil {
		t.Fatalf("owned /models: %d %s", r.code, r.raw)
	}

	// Create project-owned subscription account + sign in + signout + PTY login + cross-project isolation.
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "Team Codex Sub", "harness": "codex", "method": "subscription",
	}, anaA)
	if r.code != 200 {
		t.Fatalf("owned sub create: %d %s", r.code, r.raw)
	}
	subID := r.body["account"].(map[string]any)["id"].(string)
	subDir := filepath.Join(private, "model-accounts", subID)
	writeCodexSignIn(t, subDir, "team@projecta.example")

	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, anaA)
	if r.code != 200 || !strings.Contains(r.raw, "team@projecta.example") {
		t.Fatalf("GET project owned sub: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+subID+"/signout", map[string]any{}, anaA)
	if r.code != 200 || r.body["account"].(map[string]any)["signed_in"] != false {
		t.Fatalf("owned signout: %d %s", r.code, r.raw)
	}

	// Root guard on project login PTY.
	oldRoot := serverIsRoot
	serverIsRoot = func() bool { return true }
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+subID+"/login", map[string]any{}, anaA)
	serverIsRoot = oldRoot
	if r.code != 403 || r.errCode() != "TERMINAL_ROOT" {
		t.Fatalf("project login root guard: %d %s", r.code, r.raw)
	}

	// Spawn login PTY on projectA.
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+subID+"/login", map[string]any{"mode": "device"}, anaA)
	if r.code != 200 {
		t.Fatalf("project login spawn: %d %s", r.code, r.raw)
	}
	tid := r.body["id"].(string)
	wsPath := r.body["ws_path"].(string)
	if wsPath != projectModelAccountsPath+"/login/"+tid+"/ws" {
		t.Fatalf("project login ws_path: %q", wsPath)
	}
	t.Cleanup(func() {
		_ = gpuCall(t, app, "POST", projectModelAccountsPath+"/login/"+tid+"/kill", map[string]any{}, anaA)
	})

	// Cross-project isolation: bob (manager of projectB) CANNOT touch projectA's owned account or terminal.
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+subID, map[string]any{"label": "Hijack"}, bobB); r.code != 404 {
		t.Fatalf("cross-project update: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "DELETE", projectModelAccountsOwnedPath+"/"+subID, nil, bobB); r.code != 404 {
		t.Fatalf("cross-project delete: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath+"/login/"+tid+"/ticket", map[string]any{}, bobB); r.code != 404 {
		t.Fatalf("cross-project terminal ticket: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath+"/login/"+tid+"/kill", map[string]any{}, bobB); r.code != 404 {
		t.Fatalf("cross-project terminal kill: %d %s", r.code, r.raw)
	}
	// Non-manager on projectA gets 403 on terminal ticket/kill/ws.
	if r := gpuCall(t, app, "POST", projectModelAccountsPath+"/login/"+tid+"/ticket", map[string]any{}, bobA); r.code != 403 {
		t.Fatalf("non-manager terminal ticket: %d %s", r.code, r.raw)
	}
	if r := wsCall(t, app, wsPath+"?ticket=bogus", map[string]string{
		"Cookie": bobA["Cookie"], "X-ARK-Project": projectA, "Origin": "http://127.0.0.1:8765",
	}); r.code != 403 {
		t.Fatalf("non-manager terminal ws: %d %s", r.code, r.raw)
	}
	// Manager ana can ticket & kill.
	if r := gpuCall(t, app, "POST", projectModelAccountsPath+"/login/"+tid+"/ticket", map[string]any{}, anaA); r.code != 200 {
		t.Fatalf("manager terminal ticket: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath+"/login/"+tid+"/kill", map[string]any{}, anaA); r.code != 200 {
		t.Fatalf("manager terminal kill: %d %s", r.code, r.raw)
	}

	// Delete via POST .../delete and DELETE ... cleans defaults & dir.
	if r := gpuCall(t, app, "POST", projectModelAccountsOwnedPath+"/"+apiID+"/delete", map[string]any{}, anaA); r.code != 200 ||
		r.body["defaults"].(map[string]any)["codex"] != nil {
		t.Fatalf("POST delete owned api: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "DELETE", projectModelAccountsOwnedPath+"/"+subID, nil, anaA); r.code != 200 {
		t.Fatalf("DELETE owned sub: %d %s", r.code, r.raw)
	}
	if _, err := os.Stat(subDir); !os.IsNotExist(err) {
		t.Fatal("project-owned sub folder not removed on delete")
	}
	if r := gpuCall(t, app, "DELETE", projectModelAccountsOwnedPath+"/"+adminEnvID, nil, anaA); r.code != 200 {
		t.Fatalf("DELETE adminEnvID: %d %s", r.code, r.raw)
	}
}

func TestCrossPoolIndependenceAndServerDefaultInCount(t *testing.T) {
	private, _ := modelAccountsTestEnv(t)
	app, projectA := permApp(t)
	projectB := newProjectFor(t, app, "owner", "Project B")

	owner := sessionCookie(app, "owner")
	ownerA := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectA}
	ownerB := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": projectB}
	ana := sessionCookie(app, "ana")

	// Same label, harness, and identical API key across all 3 pools (and twice in personal) MUST succeed!
	sameKey := "sk-same-credential-across-pools-9999"
	rSrv := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
		"label": "Shared Key", "harness": "codex", "method": "api_key", "key_env": "RELAY_KEY",
		"all_members": true, "all_projects": true,
	}, owner)
	if rSrv.code != 200 {
		t.Fatalf("server create: %d %s", rSrv.code, rSrv.raw)
	}
	srvID := rSrv.body["account"].(map[string]any)["id"].(string)

	for _, tc := range []struct {
		name string
		path string
		hdr  map[string]string
	}{
		{"projA", projectModelAccountsOwnedPath, ownerA},
		{"projB", projectModelAccountsOwnedPath, ownerB},
		{"ana1", personalModelAccountsPath, ana},
		{"ana2", personalModelAccountsPath, ana},
		{"ownerPers", personalModelAccountsPath, owner},
	} {
		r := gpuCall(t, app, "POST", tc.path, map[string]any{
			"label": "Shared Key", "harness": "codex", "method": "api_key", "api_key": sameKey,
		}, tc.hdr)
		if r.code != 200 {
			t.Fatalf("cross-pool %s create failed: %d %s", tc.name, r.code, r.raw)
		}
	}

	// Same signed-in email across server, project, and personal pools MUST succeed with independent folders!
	subIDs := []string{}
	for _, tc := range []struct {
		path string
		hdr  map[string]string
	}{
		{modelAccountsPath, owner},
		{projectModelAccountsOwnedPath, ownerA},
		{personalModelAccountsPath, ana},
	} {
		r := gpuCall(t, app, "POST", tc.path, map[string]any{
			"label": "Same Email Sub", "harness": "codex", "method": "subscription",
		}, tc.hdr)
		if r.code != 200 {
			t.Fatalf("sub create on %s: %d %s", tc.path, r.code, r.raw)
		}
		id := r.body["account"].(map[string]any)["id"].(string)
		writeCodexSignIn(t, filepath.Join(private, "model-accounts", id), "same@example.com")
		subIDs = append(subIDs, id)
	}
	if subIDs[0] == subIDs[1] || subIDs[1] == subIDs[2] || subIDs[0] == subIDs[2] {
		t.Fatalf("expected distinct IDs across pools: %v", subIDs)
	}

	// Same server account bound to BOTH projectA and projectB simultaneously + default_in_count == 2!
	for _, hdr := range []map[string]string{ownerA, ownerB} {
		if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{
			"accounts": []any{srvID}, "defaults": map[string]any{"codex": srvID},
		}, hdr); r.code != 200 {
			t.Fatalf("bind+default: %d %s", r.code, r.raw)
		}
	}
	r := gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	item := listed(r, srvID)
	if item == nil || item["default_in_count"] != float64(2) {
		t.Fatalf("expected default_in_count=2 on server DTO: %v", item)
	}
}

func TestProjectAccountsEnforcementAndEffectiveResolution(t *testing.T) {
	modelAccountsTestEnv(t)
	app, projectA := permApp(t)
	ctx := context.Background()
	owner := sessionCookie(app, "owner")
	ana := sessionCookie(app, "ana")

	// Create 2 server accounts S1, S2 and a new project P1 that seeds both.
	mkSrv := func(label string) string {
		r := gpuCall(t, app, "POST", modelAccountsPath, map[string]any{
			"label": label, "harness": "codex", "method": "api_key", "key_env": "RELAY_KEY",
			"all_members": true, "all_projects": true,
		}, owner)
		if r.code != 200 {
			t.Fatalf("create %s: %d %s", label, r.code, r.raw)
		}
		return r.body["account"].(map[string]any)["id"].(string)
	}
	s1 := mkSrv("Srv1")
	s2 := mkSrv("Srv2")
	_ = projectA

	p1 := newProjectFor(t, app, "owner", "Enforced")
	grant(t, app, p1, "ana", "write")
	ownerP1 := map[string]string{"Cookie": owner["Cookie"], "X-ARK-Project": p1}
	anaP1 := map[string]string{"Cookie": ana["Cookie"], "X-ARK-Project": p1}

	// Restrict P1 to [s1] only: s2 is unbound and MUST be blocked from launch/options/default.
	r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"accounts": []any{s1}}, ownerP1)
	if r.code != 200 || len(r.body["bound_server_accounts"].([]any)) != 1 || len(r.body["available_server_accounts"].([]any)) != 2 {
		t.Fatalf("bind [s1]: %d %s", r.code, r.raw)
	}
	anaCtx := &reqCtx{app: app, ctx: ctx, user: "ana", forcedProject: p1}
	if _, err := anaCtx.modelAccountLaunch("ana", "codex", s2, false); hostCode(err) != "MODEL_ACCOUNT_FORBIDDEN" {
		t.Fatalf("unbound s2 launch should fail 403: %v", err)
	}
	if _, err := anaCtx.modelAccountLaunch("ana", "codex", s1, false); err != nil {
		t.Fatalf("bound s1 launch should succeed: %v", err)
	}
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": s2}}, ownerP1); r.code != 400 {
		t.Fatalf("unbound s2 as project default should fail 400: %d %s", r.code, r.raw)
	}
	if p := presetOf(t, app, anaP1, "codex"); p == nil || len(p["account_options"].([]any)) != 1 {
		t.Fatalf("presets account_options should only show s1: %v", p)
	}

	// Empty allowlist: 0 server accounts bound -> s1 blocked too, effective_resolution = "none" for codex, "server_env" for dsh!
	r = gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"accounts": []any{}}, ownerP1)
	if r.code != 200 || len(r.body["bound_server_accounts"].([]any)) != 0 {
		t.Fatalf("empty allowlist: %d %s", r.code, r.raw)
	}
	if _, err := anaCtx.modelAccountLaunch("ana", "codex", s1, false); hostCode(err) != "MODEL_ACCOUNT_FORBIDDEN" {
		t.Fatalf("s1 after empty allowlist must be denied: %v", err)
	}
	eff := r.body["effective_resolution"].(map[string]any)
	if eff["codex"].(map[string]any)["reason"] != "none" || eff["dsh"].(map[string]any)["reason"] != "server_env" {
		t.Fatalf("effective_resolution empty project: codex=%v dsh=%v", eff["codex"], eff["dsh"])
	}

	// Add a project-owned account P_OWN (usable even with 0 server accounts bound) + test auto_pick!
	r = gpuCall(t, app, "POST", projectModelAccountsOwnedPath, map[string]any{
		"label": "ProjOwn", "harness": "codex", "method": "api_key", "api_key": "test-proj-own-1234",
	}, ownerP1)
	if r.code != 200 {
		t.Fatalf("proj owned: %d %s", r.code, r.raw)
	}
	pOwnID := r.body["account"].(map[string]any)["id"].(string)

	// Enable round_robin new_sessions -> effective_resolution reports reason "auto_pick".
	if r := gpuCall(t, app, "POST", modelAccountsSettingsPath, map[string]any{
		"switching": map[string]any{"codex": map[string]any{"new_sessions": "round_robin"}},
	}, owner); r.code != 200 {
		t.Fatalf("switching: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, anaP1)
	if codex := r.body["effective_resolution"].(map[string]any)["codex"].(map[string]any); codex["account_id"] != pOwnID || codex["reason"] != "auto_pick" {
		t.Fatalf("auto_pick resolution: %v", codex)
	}

	// Set P_OWN as project default, then create personal account for ana and verify prefer_personal true vs false!
	if r := gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": pOwnID}}, ownerP1); r.code != 200 {
		t.Fatalf("set project default: %d %s", r.code, r.raw)
	}
	r = gpuCall(t, app, "POST", personalModelAccountsPath, map[string]any{
		"label": "Ana Pers", "harness": "codex", "method": "api_key", "api_key": "sk-ana-pers-5678", "set_default": true,
	}, ana)
	persID := r.body["account"].(map[string]any)["id"].(string)

	// prefer_personal=true -> personal_default
	r = gpuCall(t, app, "GET", personalModelAccountsPath+"?project="+p1, nil, ana)
	if codex := r.body["effective_resolution"].(map[string]any)["codex"].(map[string]any); codex["account_id"] != persID || codex["reason"] != "personal_default" {
		t.Fatalf("prefer_personal=true: %v", codex)
	}
	// prefer_personal=false -> project_default
	_ = gpuCall(t, app, "PATCH", personalModelAccountsPath, map[string]any{"prefer_personal": false}, ana)
	r = gpuCall(t, app, "GET", projectModelAccountsPath, nil, anaP1)
	if codex := r.body["effective_resolution"].(map[string]any)["codex"].(map[string]any); codex["account_id"] != pOwnID || codex["reason"] != "project_default" {
		t.Fatalf("prefer_personal=false with project default: %v", codex)
	}
	// Clear project default with prefer_personal=false -> personal_fallback
	_ = gpuCall(t, app, "POST", projectModelAccountsPath, map[string]any{"defaults": map[string]any{"codex": ""}}, ownerP1)
	r = gpuCall(t, app, "GET", personalModelAccountsPath+"?project="+p1, nil, ana)
	if codex := r.body["effective_resolution"].(map[string]any)["codex"].(map[string]any); codex["account_id"] != persID || codex["reason"] != "personal_fallback" {
		t.Fatalf("prefer_personal=false no project default: %v", codex)
	}
}

func TestT0590GoOnlyRoutesRegistered(t *testing.T) {
	want := map[string]bool{}
	for _, r := range append(append([]PortedRoute(nil), personalModelAccountsOpsGoOnly...), projectModelAccountsCrudGoOnly...) {
		want[r.ID] = true
	}
	for _, r := range GoOnlyRoutes {
		delete(want, r.ID)
	}
	if len(want) != 0 {
		t.Fatalf("T-0590 routes missing from GoOnlyRoutes: %v", want)
	}
}
