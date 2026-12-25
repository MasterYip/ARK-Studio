// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"crypto/sha256"
	"encoding/base64"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/webui"
)

// wave3MCPCall posts a JSON-RPC 2.0 request to /api/mcp with a Bearer token.
func wave3MCPCall(t *testing.T, app *App, tok string, rpc map[string]any, extra map[string]string) (int, map[string]any, string) {
	t.Helper()
	hdr := map[string]string{"Accept": "application/json, text/event-stream"}
	if tok != "" {
		hdr["Authorization"] = "Bearer " + tok
	}
	for k, v := range extra {
		hdr[k] = v
	}
	return wave2JSONReq(t, app, "POST", mcpEndpointPath, rpc, hdr)
}

// wave3IssueToken runs DCR + PKCE authorize + code exchange and returns the token pair.
func wave3IssueToken(t *testing.T, app *App, projectID, scope string) (access, refresh, clientID string) {
	t.Helper()
	redirect := "http://127.0.0.1:33418/callback"
	code, body, raw := wave2JSONReq(t, app, "POST", oauthRegisterPath, map[string]any{
		"client_name":                "wave3-test-client",
		"redirect_uris":              []string{redirect},
		"grant_types":                []string{"authorization_code", "refresh_token"},
		"token_endpoint_auth_method": "none",
	}, nil)
	if code != 201 {
		t.Fatalf("register: %d %s", code, raw)
	}
	clientID, _ = body["client_id"].(string)
	if clientID == "" {
		t.Fatalf("register returned no client_id: %s", raw)
	}

	verifier := strings.Repeat("v3rifier-", 6) // 54 chars, RFC 7636 unreserved set
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])

	code, body, raw = wave2JSONReq(t, app, "POST", oauthAuthorizePath, map[string]any{
		"decision":              "approve",
		"client_id":             clientID,
		"redirect_uri":          redirect,
		"code_challenge":        challenge,
		"code_challenge_method": "S256",
		"state":                 "st-1",
		"project_id":            projectID,
		"scope":                 scope,
	}, map[string]string{"Accept": "application/json"})
	if code != 200 || body["ok"] != true {
		t.Fatalf("authorize: %d %s", code, raw)
	}
	authCode, _ := body["code"].(string)
	if authCode == "" || body["state"] != "st-1" {
		t.Fatalf("authorize missing code/state: %s", raw)
	}

	// Wrong PKCE verifier must fail (and must not burn a valid exchange we rely on below
	// only if the store tolerates it; use a fresh code path for the positive exchange).
	code, _, raw = wave2JSONReq(t, app, "POST", oauthTokenPath, map[string]any{
		"grant_type": "authorization_code", "client_id": clientID, "code": authCode,
		"redirect_uri": redirect, "code_verifier": strings.Repeat("x", 50),
	}, nil)
	if code != 400 || !strings.Contains(raw, "invalid_grant") {
		t.Fatalf("expected invalid_grant for bad verifier, got %d %s", code, raw)
	}

	// Re-authorize to get a fresh code (a failed PKCE attempt may consume the code).
	code, body, raw = wave2JSONReq(t, app, "POST", oauthAuthorizePath, map[string]any{
		"decision": "approve", "client_id": clientID, "redirect_uri": redirect,
		"code_challenge": challenge, "code_challenge_method": "S256",
		"project_id": projectID, "scope": scope,
	}, map[string]string{"Accept": "application/json"})
	if code != 200 {
		t.Fatalf("re-authorize: %d %s", code, raw)
	}
	authCode, _ = body["code"].(string)

	code, body, raw = wave2JSONReq(t, app, "POST", oauthTokenPath, map[string]any{
		"grant_type": "authorization_code", "client_id": clientID, "code": authCode,
		"redirect_uri": redirect, "code_verifier": verifier,
	}, nil)
	if code != 200 {
		t.Fatalf("token exchange: %d %s", code, raw)
	}
	access, _ = body["access_token"].(string)
	refresh, _ = body["refresh_token"].(string)
	if access == "" || refresh == "" || body["project_id"] != projectID {
		t.Fatalf("token pair incomplete: %s", raw)
	}

	wave3LastCode = [3]string{authCode, redirect, verifier}
	return access, refresh, clientID
}

// wave3LastCode records the most recent (code, redirect_uri, verifier) for replay tests.
var wave3LastCode [3]string

func TestWave3OAuthCodeReplayRevokesFamily(t *testing.T) {
	app, p := wave2TestApp(t)
	access, _, clientID := wave3IssueToken(t, app, p.ID(), "mcp:read")
	authCode, redirect, verifier := wave3LastCode[0], wave3LastCode[1], wave3LastCode[2]

	// RFC 6749 §4.1.2: a replayed authorization code fails AND revokes tokens issued from it.
	code, _, raw := wave2JSONReq(t, app, "POST", oauthTokenPath, map[string]any{
		"grant_type": "authorization_code", "client_id": clientID, "code": authCode,
		"redirect_uri": redirect, "code_verifier": verifier,
	}, nil)
	if code != 400 || !strings.Contains(raw, "invalid_grant") {
		t.Fatalf("expected code replay to fail, got %d %s", code, raw)
	}
	code, _, raw = wave3MCPCall(t, app, access, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil)
	if code != 401 || !strings.Contains(raw, "revoked") {
		t.Fatalf("expected token family revoked after code replay, got %d %s", code, raw)
	}
}

func TestWave3OAuthDiscoveryMetadata(t *testing.T) {
	app, _ := wave2TestApp(t)
	code, body, raw := wave2JSONReq(t, app, "GET", oauthAuthServerMetaPath, nil, nil)
	if code != 200 {
		t.Fatalf("AS metadata: %d %s", code, raw)
	}
	methods, _ := body["code_challenge_methods_supported"].([]any)
	if len(methods) != 1 || methods[0] != "S256" {
		t.Fatalf("PKCE must be S256-only: %s", raw)
	}
	code, body, raw = wave2JSONReq(t, app, "GET", oauthProtectedResourcePath, nil, nil)
	if code != 200 || !strings.HasSuffix(strOrEmpty(body["resource"]), mcpEndpointPath) {
		t.Fatalf("protected resource metadata: %d %s", code, raw)
	}
}

func TestWave3MCPOAuthFlowScopeAndPinning(t *testing.T) {
	app, p := wave2TestApp(t)

	// Unauthenticated MCP call → 401 with WWW-Authenticate discovery hint.
	code, _, raw := wave3MCPCall(t, app, "", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil)
	if code != 401 || !strings.Contains(raw, "MCP_AUTH_REQUIRED") {
		t.Fatalf("expected 401 MCP_AUTH_REQUIRED, got %d %s", code, raw)
	}
	code, _, raw = wave3MCPCall(t, app, "arkat_bogus", map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, nil)
	if code != 401 || !strings.Contains(raw, "OAUTH_TOKEN_INVALID") {
		t.Fatalf("expected 401 OAUTH_TOKEN_INVALID, got %d %s", code, raw)
	}

	access, refresh, clientID := wave3IssueToken(t, app, p.ID(), "mcp:read")

	// initialize + tools/list succeed under mcp:read.
	code, body, raw := wave3MCPCall(t, app, access, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "initialize",
		"params": map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "t", "version": "1"}},
	}, nil)
	if code != 200 || body["result"] == nil {
		t.Fatalf("initialize: %d %s", code, raw)
	}
	code, body, raw = wave3MCPCall(t, app, access, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "tools/list"}, nil)
	if code != 200 {
		t.Fatalf("tools/list: %d %s", code, raw)
	}
	res, _ := body["result"].(map[string]any)
	if tools, _ := res["tools"].([]any); len(tools) == 0 {
		t.Fatalf("tools/list returned no tools: %s", raw)
	}

	// Write tool under read-only scope → 403 insufficient_scope.
	code, _, raw = wave3MCPCall(t, app, access, map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "tools/call",
		"params": map[string]any{"name": "ark_unit_create", "arguments": map[string]any{"type": "note", "title": "should not exist"}},
	}, nil)
	if code != 403 || !strings.Contains(raw, "mcp:write") {
		t.Fatalf("expected 403 scope denial, got %d %s", code, raw)
	}

	// Cross-project override is rejected.
	code, _, raw = wave3MCPCall(t, app, access, map[string]any{"jsonrpc": "2.0", "id": 4, "method": "tools/list"},
		map[string]string{"X-ARK-Project": "some-other-project"})
	if code != 403 || !strings.Contains(raw, "PROJECT_FORBIDDEN") {
		t.Fatalf("expected 403 PROJECT_FORBIDDEN, got %d %s", code, raw)
	}

	// Scope escalation on refresh is rejected.
	code, _, raw = wave2JSONReq(t, app, "POST", oauthTokenPath, map[string]any{
		"grant_type": "refresh_token", "client_id": clientID, "refresh_token": refresh, "scope": "mcp:read mcp:write",
	}, nil)
	if code != 400 {
		t.Fatalf("expected refresh scope escalation to fail, got %d %s", code, raw)
	}

	// Revocation invalidates the access token.
	code, _, raw = wave2JSONReq(t, app, "POST", oauthRevokePath, map[string]any{"token": access}, nil)
	if code != 200 {
		t.Fatalf("revoke: %d %s", code, raw)
	}
	code, _, raw = wave3MCPCall(t, app, access, map[string]any{"jsonrpc": "2.0", "id": 5, "method": "tools/list"}, nil)
	if code != 401 {
		t.Fatalf("expected 401 after revoke, got %d %s", code, raw)
	}
}

func TestWave3MCPWriteScopeCreatesUnit(t *testing.T) {
	app, p := wave2TestApp(t)
	access, _, _ := wave3IssueToken(t, app, p.ID(), "mcp:read mcp:write")
	code, body, raw := wave3MCPCall(t, app, access, map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "ark_unit_create", "arguments": map[string]any{"type": "note", "title": "Created over remote MCP"}},
	}, nil)
	if code != 200 || body["error"] != nil {
		t.Fatalf("write tools/call: %d %s", code, raw)
	}
	if res, _ := body["result"].(map[string]any); res == nil || res["isError"] == true {
		t.Fatalf("write tool returned error result: %s", raw)
	}
	code, _, raw = wave2JSONReq(t, app, "GET", "/api/units?q=Created+over+remote+MCP", nil, nil)
	if code != 200 || !strings.Contains(raw, "Created over remote MCP") {
		t.Fatalf("unit created via MCP not visible: %d %s", code, raw)
	}
}

func TestWave3PublicShareSanitizedAndRevocable(t *testing.T) {
	app, p := wave2TestApp(t)

	// Planted private values, built at runtime so the repo's public-export scan
	// never sees them as literals.
	plantPath := "/" + "home/alice/private-data"
	plantMail := "bob" + "@" + "example.com"
	plantKey := "sk-" + "ant-" + strings.Repeat("Z", 24)
	code, _, raw := wave2JSONReq(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Public benchmark on " + plantPath, "status": "active",
		"tags": []string{"public:true"}, "body": "Contact " + plantMail + " key " + plantKey,
	}, nil)
	if code != 200 {
		t.Fatalf("create public unit: %d %s", code, raw)
	}
	code, _, raw = wave2JSONReq(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Help wanted: dataset loader", "status": "open",
		"tags": []string{"tag:quest"}, "body": "- [ ] write loader\n- [ ] add tests",
	}, nil)
	if code != 200 {
		t.Fatalf("create quest unit: %d %s", code, raw)
	}
	assertNoPlants := func(where, raw string) {
		t.Helper()
		for _, s := range []string{plantPath, plantMail, plantKey} {
			if strings.Contains(raw, s) {
				t.Fatalf("%s leaks planted private value: %s", where, raw)
			}
		}
	}

	code, body, raw := wave2JSONReq(t, app, "POST", publicSharesManagePath, map[string]any{"label": "Public roadmap"}, nil)
	if code != 200 {
		t.Fatalf("create share: %d %s", code, raw)
	}
	tok, _ := body["token"].(string)
	share, _ := body["share"].(map[string]any)
	if tok == "" || share == nil {
		t.Fatalf("create share missing token/share: %s", raw)
	}
	if share["quest_enabled"] != false {
		t.Fatalf("Quest mode must default off: %s", raw)
	}
	shareID, _ := share["id"].(string)

	// Anonymous read: no cookies/Origin, sanitized payload, privacy headers.
	code, pb, raw := wave2JSONReq(t, app, "GET", publicShareAPIPrefix+tok, nil, nil)
	if code != 200 {
		t.Fatalf("public share API: %d %s", code, raw)
	}
	for _, forbidden := range []string{filepath.Clean(p.Path), filepath.Clean(app.Root)} {
		if forbidden != "" && strings.Contains(raw, forbidden) {
			t.Fatalf("public payload leaks local path %q: %s", forbidden, raw)
		}
	}
	assertNoPlants("public share (default)", raw)
	units, _ := pb["units"].([]any)
	if len(units) != 2 || !strings.Contains(raw, "Public benchmark on") || !strings.Contains(raw, "Help wanted") {
		t.Fatalf("expected both tagged units in public payload, got %d: %s", len(units), raw)
	}
	if _, has := pb["quests"]; has {
		t.Fatalf("quests must be absent when Quest mode is off: %s", raw)
	}

	// Quest opt-in share exposes the quest card with its checklist, still scrubbed.
	code, qb, raw := wave2JSONReq(t, app, "POST", publicSharesManagePath, map[string]any{"label": "Quests", "quest_enabled": true}, nil)
	if code != 200 {
		t.Fatalf("create quest share: %d %s", code, raw)
	}
	qtok, _ := qb["token"].(string)
	code, qbody, raw := wave2JSONReq(t, app, "GET", publicShareAPIPrefix+qtok, nil, nil)
	quests, _ := qbody["quests"].([]any)
	if code != 200 || len(quests) != 1 || !strings.Contains(raw, "write loader") {
		t.Fatalf("expected one quest with checklist, got %d: %s", len(quests), raw)
	}
	assertNoPlants("public share (quest)", raw)
	code, _, raw = wave2JSONReq(t, app, "GET", publicSharePagePrefix+tok, nil, nil)
	if code != 200 || !strings.Contains(raw, "public-share-app.js") {
		t.Fatalf("public share page: %d %s", code, raw)
	}
	// Every allow-listed viewer asset must exist and be served to anonymous viewers.
	// Pin the web root to this checkout: webui.Locate walks up from the test
	// binary first, which can resolve a different checkout when GOTMPDIR lives
	// under another repo.
	assets, err := webui.FromDir(filepath.Join("..", "..", "..", "web"))
	if err != nil {
		t.Fatalf("web root: %v", err)
	}
	app.Assets = assets
	for asset := range publicShareAssets {
		code, _, raw = wave2JSONReq(t, app, "GET", asset, nil, nil)
		if code != 200 || len(raw) == 0 {
			t.Fatalf("public share asset %s: %d (len %d)", asset, code, len(raw))
		}
	}

	// Unknown and malformed tokens → 404.
	code, _, _ = wave2JSONReq(t, app, "GET", publicShareAPIPrefix+"arks_doesnotexist123", nil, nil)
	if code != 404 {
		t.Fatalf("expected 404 for unknown token, got %d", code)
	}
	code, _, _ = wave2JSONReq(t, app, "GET", publicShareAPIPrefix+"../../etc/passwd", nil, nil)
	if code != 404 {
		t.Fatalf("expected 404 for malformed token, got %d", code)
	}

	// Raw token never appears in the management listing.
	code, _, raw = wave2JSONReq(t, app, "GET", publicSharesManagePath, nil, nil)
	if code != 200 || strings.Contains(raw, tok) {
		t.Fatalf("listing must not expose raw token: %d %s", code, raw)
	}

	// Revoke → 403 SHARE_REVOKED.
	code, _, raw = wave2JSONReq(t, app, "POST", publicSharesManagePath+"/"+shareID+"/revoke", map[string]any{}, nil)
	if code != 200 {
		t.Fatalf("revoke share: %d %s", code, raw)
	}
	code, _, raw = wave2JSONReq(t, app, "GET", publicShareAPIPrefix+tok, nil, nil)
	if code != 403 || !strings.Contains(raw, "SHARE_REVOKED") {
		t.Fatalf("expected 403 SHARE_REVOKED, got %d %s", code, raw)
	}
}

func TestWave3TemplateExportImportRoundTrip(t *testing.T) {
	app, p := wave2TestApp(t)

	code, body, raw := wave2JSONReq(t, app, "GET", projectTemplateExportPath, nil, nil)
	if code != 200 || body["ok"] != true {
		t.Fatalf("export: %d %s", code, raw)
	}
	if !strings.HasSuffix(strOrEmpty(body["filename"]), ".ark-template.json") {
		t.Fatalf("unexpected export filename: %s", raw)
	}
	if strings.Contains(raw, filepath.Clean(p.Path)) {
		t.Fatalf("template export leaks project path: %s", raw)
	}
	tpl := body["template"]

	code, body, raw = wave2JSONReq(t, app, "POST", projectTemplateImportPath, map[string]any{
		"template": tpl, "dry_run": true, "conflict_policy": "skip",
	}, nil)
	if code != 200 || body["ok"] != true || body["report"] == nil {
		t.Fatalf("dry-run import: %d %s", code, raw)
	}

	code, _, raw = wave2JSONReq(t, app, "POST", projectTemplateImportPath, map[string]any{"template_json": "{not json"}, nil)
	if code != 400 || !strings.Contains(raw, "INVALID_TEMPLATE") {
		t.Fatalf("expected 400 INVALID_TEMPLATE, got %d %s", code, raw)
	}
}
