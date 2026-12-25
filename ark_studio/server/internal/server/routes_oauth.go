// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0764 / P2-1): OAuth 2.1 authorization server + RFC 9728/8414
// metadata discovery + RFC 7591 dynamic client registration + S256 PKCE
// consent/token/refresh-rotation/revocation + Web UI grant management.
//
//   GET  /.well-known/oauth-protected-resource    RFC 9728 MCP protected resource metadata
//   GET  /.well-known/oauth-authorization-server  RFC 8414 OAuth 2.1 server metadata
//   POST /api/oauth/register                      RFC 7591 dynamic client registration
//   GET  /api/oauth/authorize                     interactive HTML consent screen
//   POST /api/oauth/authorize                     consent approval/denial -> S256 PKCE code
//   POST /api/oauth/token                         authorization_code & refresh_token exchange
//   POST /api/oauth/revoke                        RFC 7009 token family revocation
//   GET  /api/personal/mcp/oauth                  authenticated UI grant list & endpoints
//   POST /api/personal/mcp/oauth/revoke           authenticated UI grant family revocation

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mcp"
	"arkstudio/go/internal/oauth"
	"arkstudio/go/internal/org"
)

const (
	oauthProtectedResourcePath = "/.well-known/oauth-protected-resource"
	oauthAuthServerMetaPath    = "/.well-known/oauth-authorization-server"
	oauthRegisterPath          = "/api/oauth/register"
	oauthAuthorizePath         = "/api/oauth/authorize"
	oauthTokenPath             = "/api/oauth/token"
	oauthRevokePath            = "/api/oauth/revoke"
	personalMCPOAuthPath       = "/api/personal/mcp/oauth"
	personalMCPOAuthRevokePath = "/api/personal/mcp/oauth/revoke"
	maxOAuthBodyBytes          = 64 * 1024
)

var oauthRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + oauthProtectedResourcePath, "GET,HEAD"},
	{"goonly:exact:" + oauthAuthServerMetaPath, "GET,HEAD"},
	{"goonly:exact:" + oauthRegisterPath, "POST"},
	{"goonly:exact:" + oauthAuthorizePath, "GET,HEAD,POST"},
	{"goonly:exact:" + oauthTokenPath, "POST"},
	{"goonly:exact:" + oauthRevokePath, "POST"},
	{"goonly:exact:" + personalMCPOAuthPath, "GET,HEAD"},
	{"goonly:exact:" + personalMCPOAuthRevokePath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, oauthRoutesGoOnly...) }

type oauthCSRFEntry struct {
	user    string
	expires time.Time
}

type oauthRuntimeState struct {
	once        sync.Once
	store       *oauth.Store
	openErr     error
	limiter     *oauth.Limiter
	mcpLimiter  *oauth.Limiter
	csrfMu      sync.Mutex
	csrfTokens  map[string]oauthCSRFEntry
	sessionsMu  sync.Mutex
	mcpSessions map[string]time.Time
}

func (a *App) oauthStore() (*oauth.Store, error) {
	a.oauthState.once.Do(func() {
		a.oauthState.limiter = oauth.NewLimiter(60, time.Minute, 16)
		a.oauthState.mcpLimiter = oauth.NewLimiter(120, time.Minute, 8)
		a.oauthState.csrfTokens = map[string]oauthCSRFEntry{}
		a.oauthState.mcpSessions = map[string]time.Time{}
		a.oauthState.store, a.oauthState.openErr = oauth.Open(filepath.Join(a.Root, ".oauth.sqlite3"))
	})
	return a.oauthState.store, a.oauthState.openErr
}

func (a *App) closeOAuth() {
	if a.oauthState.store != nil {
		_ = a.oauthState.store.Close()
	}
}

func (a *App) issueOAuthCSRF(user string) string {
	var b [24]byte
	_, _ = rand.Read(b[:])
	tok := base64.RawURLEncoding.EncodeToString(b[:])
	now := time.Now()
	a.oauthState.csrfMu.Lock()
	if a.oauthState.csrfTokens == nil {
		a.oauthState.csrfTokens = map[string]oauthCSRFEntry{}
	}
	for k, v := range a.oauthState.csrfTokens {
		if now.After(v.expires) {
			delete(a.oauthState.csrfTokens, k)
		}
	}
	a.oauthState.csrfTokens[tok] = oauthCSRFEntry{user: user, expires: now.Add(15 * time.Minute)}
	a.oauthState.csrfMu.Unlock()
	return tok
}

func (a *App) consumeOAuthCSRF(user, tok string) bool {
	if tok == "" {
		return false
	}
	a.oauthState.csrfMu.Lock()
	defer a.oauthState.csrfMu.Unlock()
	ent, ok := a.oauthState.csrfTokens[tok]
	if !ok {
		return false
	}
	delete(a.oauthState.csrfTokens, tok)
	return ent.user == user && time.Now().Before(ent.expires)
}

// requestOrigin computes the canonical external origin for OAuth metadata & WWW-Authenticate.
func (c *reqCtx) requestOrigin() string {
	if c.app.publicURL != "" {
		return strings.TrimRight(c.app.publicURL, "/")
	}
	scheme := "http"
	if c.r.TLS != nil || strings.EqualFold(c.header("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(c.r.Host)
	if host == "" {
		host = fmt.Sprintf("127.0.0.1:%d", c.app.Port)
	}
	return scheme + "://" + host
}

func (c *reqCtx) writeOAuthCORS() {
	origin := strings.TrimSpace(c.header("Origin"))
	if origin == "" {
		origin = "*"
	}
	c.w.Header().Set("Access-Control-Allow-Origin", origin)
	c.w.Header().Set("Vary", "Origin")
	c.w.Header().Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
	c.w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, Accept, MCP-Protocol-Version, Mcp-Session-Id, X-ARK-Project")
	c.w.Header().Set("Access-Control-Expose-Headers", "Mcp-Session-Id, MCP-Protocol-Version, WWW-Authenticate")
	c.w.Header().Set("Access-Control-Max-Age", "600")
}

func isOAuthOrMCPOptionsPath(path string) bool {
	return path == mcpEndpointPath || path == oauthProtectedResourcePath ||
		path == oauthAuthServerMetaPath || path == oauthRegisterPath ||
		path == oauthTokenPath || path == oauthRevokePath
}

func (c *reqCtx) oauthOptions() {
	c.writeOAuthCORS()
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.WriteHeader(http.StatusNoContent)
}

func (c *reqCtx) writeOAuthJSON(status int, v any) {
	c.writeOAuthCORS()
	c.w.Header().Set("Content-Type", "application/json")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.Header().Set("Pragma", "no-cache")
	c.w.WriteHeader(status)
	_ = json.NewEncoder(c.w).Encode(v)
}

func (c *reqCtx) writeOAuthError(status int, errCode, desc string) {
	c.writeOAuthJSON(status, map[string]string{
		"error":             errCode,
		"error_description": desc,
	})
}

// handleOAuthGet serves RFC 9728 / RFC 8414 discovery metadata and the interactive consent page.
func (c *reqCtx) handleOAuthGet() (bool, error) {
	switch c.path {
	case oauthProtectedResourcePath:
		origin := c.requestOrigin()
		c.writeOAuthJSON(http.StatusOK, map[string]any{
			"resource":                 origin + mcpEndpointPath,
			"authorization_servers":    []string{origin},
			"scopes_supported":         []string{oauth.ScopeMCPRead, oauth.ScopeMCPWrite},
			"bearer_methods_supported": []string{"header"},
			"resource_name":            "ARK Studio Remote MCP",
		})
		return true, nil
	case oauthAuthServerMetaPath:
		origin := c.requestOrigin()
		c.writeOAuthJSON(http.StatusOK, map[string]any{
			"issuer":                                origin,
			"authorization_endpoint":                origin + oauthAuthorizePath,
			"token_endpoint":                        origin + oauthTokenPath,
			"registration_endpoint":                 origin + oauthRegisterPath,
			"revocation_endpoint":                   origin + oauthRevokePath,
			"response_types_supported":              []string{"code"},
			"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
			"code_challenge_methods_supported":      []string{"S256"},
			"token_endpoint_auth_methods_supported": []string{"none", "client_secret_post"},
			"scopes_supported":                      []string{oauth.ScopeMCPRead, oauth.ScopeMCPWrite},
		})
		return true, nil
	case oauthAuthorizePath:
		return true, c.oauthAuthorizeGet()
	}
	return false, nil
}

// handleOAuthPost serves DCR, OAuth consent submit, token exchange/refresh, and revocation.
func (c *reqCtx) handleOAuthPost() (bool, error) {
	switch c.rawPath {
	case oauthRegisterPath:
		return true, c.oauthRegisterPost()
	case oauthTokenPath:
		return true, c.oauthTokenPost()
	case oauthRevokePath:
		return true, c.oauthRevokePost()
	case oauthAuthorizePath:
		return true, c.oauthAuthorizePost()
	}
	return false, nil
}

func (c *reqCtx) oauthRegisterPost() error {
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	if !c.app.oauthState.limiter.Allow("reg:" + c.clientIP()) {
		c.writeOAuthError(http.StatusTooManyRequests, "temporarily_unavailable", "Too many registration requests")
		return nil
	}
	raw, err := io.ReadAll(io.LimitReader(c.r.Body, maxOAuthBodyBytes+1))
	if err != nil || len(raw) > maxOAuthBodyBytes {
		c.writeOAuthError(http.StatusBadRequest, "invalid_client_metadata", "Invalid registration payload")
		return nil
	}
	var req oauth.RegisterClientRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		c.writeOAuthError(http.StatusBadRequest, "invalid_client_metadata", "Registration body must be JSON")
		return nil
	}
	client, secret, err := st.RegisterClient(c.ctx, req)
	if err != nil {
		c.writeOAuthError(http.StatusBadRequest, "invalid_client_metadata", err.Error())
		return nil
	}
	resp := map[string]any{
		"client_id":                  client.ClientID,
		"client_name":                client.ClientName,
		"redirect_uris":              client.RedirectURIs,
		"grant_types":                client.GrantTypes,
		"token_endpoint_auth_method": client.TokenEndpointAuthMethod,
		"client_id_issued_at":        time.Now().Unix(),
	}
	if secret != "" {
		resp["client_secret"] = secret
	}
	c.writeOAuthJSON(http.StatusCreated, resp)
	return nil
}

// resolveOAuthBrowserUser resolves the authenticated human user for /api/oauth/authorize.
func (c *reqCtx) resolveOAuthBrowserUser() (string, bool, error) {
	if c.app.Auth() == nil {
		return org.LocalUsername, true, nil
	}
	sess, err := c.authSession()
	if err != nil {
		return "", false, err
	}
	if sess != nil {
		c.session, c.user = sess, sess.Username
		return sess.Username, true, nil
	}
	if c.personalLocalOwner() {
		return c.actor(), true, nil
	}
	return "", false, nil
}

func (c *reqCtx) accessibleProjectsForUser(user string) []map[string]string {
	var out []map[string]string
	for _, s := range c.app.Projects.ListProjects() {
		pid := pyjson.Str(s.Value("id"))
		name := pyjson.Str(s.Value("name"))
		if pid == "" {
			continue
		}
		if c.app.Auth() != nil {
			perm, err := c.app.Org.ProjectPermission(c.ctx, user, pid)
			if err != nil || org.PermissionRank[perm] < org.PermissionRank["read"] {
				continue
			}
		}
		out = append(out, map[string]string{"id": pid, "name": name})
	}
	return out
}

func (c *reqCtx) oauthAuthorizeGet() error {
	user, signedIn, err := c.resolveOAuthBrowserUser()
	if err != nil {
		return err
	}
	if !signedIn {
		c.redirect(c.loginLocation(nil), http.StatusFound, nil)
		return nil
	}
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	q := c.r.URL.Query()
	clientID := strings.TrimSpace(q.Get("client_id"))
	redirectURI := strings.TrimSpace(q.Get("redirect_uri"))
	responseType := strings.TrimSpace(q.Get("response_type"))
	codeChallenge := strings.TrimSpace(q.Get("code_challenge"))
	codeChallengeMethod := strings.TrimSpace(q.Get("code_challenge_method"))
	state := q.Get("state")
	resource := strings.TrimSpace(q.Get("resource"))
	reqProject := strings.TrimSpace(q.Get("project_id"))

	if responseType != "code" {
		return apiErr(400, "response_type must be 'code'", "INVALID_REQUEST")
	}
	client, err := st.GetClient(c.ctx, clientID)
	if err != nil {
		return apiErr(400, "Unknown OAuth client_id", "INVALID_CLIENT")
	}
	validRedir := false
	for _, u := range client.RedirectURIs {
		if u == redirectURI {
			validRedir = true
			break
		}
	}
	if !validRedir {
		return apiErr(400, "redirect_uri is not registered for this client", "INVALID_REDIRECT")
	}
	if codeChallengeMethod != "S256" || len(codeChallenge) < 43 {
		return apiErr(400, "PKCE S256 code_challenge is mandatory", "INVALID_PKCE")
	}
	scope, err := oauth.NormalizeScope(q.Get("scope"))
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_SCOPE")
	}

	projects := c.accessibleProjectsForUser(user)
	if reqProject == "" && len(projects) > 0 {
		reqProject = projects[0]["id"]
	}
	csrf := c.app.issueOAuthCSRF(user)

	var opts strings.Builder
	for _, pr := range projects {
		sel := ""
		if pr["id"] == reqProject {
			sel = " selected"
		}
		fmt.Fprintf(&opts, `<option value="%s"%s>%s (%s)</option>`,
			htmlEscape(pr["id"]), sel, htmlEscape(pr["name"]), htmlEscape(pr["id"]))
	}
	html := fmt.Sprintf(`<!doctype html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow">
<title>Authorize Remote MCP — ARK Studio</title>
<style>
body{margin:0;font-family:system-ui,-apple-system,sans-serif;background:#0e1116;color:#e6edf3;display:grid;place-items:center;min-height:100vh;padding:24px}
.card{max-width:460px;width:100%%;background:#161b22;border:1px solid #30363d;border-radius:12px;padding:24px;box-shadow:0 12px 32px rgba(0,0,0,.4)}
h1{font-size:18px;margin:0 0 8px}p{font-size:13px;color:#8b949e;line-height:1.5;margin:0 0 16px}
label{display:block;font-size:12px;font-weight:600;margin:12px 0 6px;color:#c9d1d9}
select{width:100%%;padding:8px 10px;border-radius:8px;border:1px solid #30363d;background:#0d1117;color:#e6edf3;font-size:13px}
.pill{display:inline-block;padding:2px 8px;border-radius:999px;background:#1f6feb26;color:#58a6ff;font-size:12px;margin-right:6px}
.actions{display:flex;gap:10px;margin-top:20px}
button{flex:1;padding:10px 14px;border-radius:8px;border:1px solid transparent;font-size:13px;font-weight:600;cursor:pointer}
.approve{background:#238636;color:#fff}.deny{background:transparent;border-color:#30363d;color:#c9d1d9}
</style></head><body><div class="card">
<h1>Authorize Remote MCP Client</h1>
<p><strong>%s</strong> requests project-pinned MCP access as <strong>%s</strong>.</p>
<div><span class="pill">PKCE S256</span><span class="pill">%s</span></div>
<form method="POST" action="%s">
<input type="hidden" name="csrf" value="%s">
<input type="hidden" name="client_id" value="%s">
<input type="hidden" name="redirect_uri" value="%s">
<input type="hidden" name="code_challenge" value="%s">
<input type="hidden" name="code_challenge_method" value="S256">
<input type="hidden" name="state" value="%s">
<input type="hidden" name="resource" value="%s">
<label for="project_id">Pin to project</label>
<select id="project_id" name="project_id" required>%s</select>
<label for="scope">Permission scope</label>
<select id="scope" name="scope">
<option value="mcp:read"%s>Read-only (mcp:read)</option>
<option value="mcp:read mcp:write"%s>Read &amp; Write (mcp:read mcp:write)</option>
</select>
<div class="actions">
<button class="deny" type="submit" name="decision" value="deny">Deny</button>
<button class="approve" type="submit" name="decision" value="approve">Authorize</button>
</div></form></div></body></html>`,
		htmlEscape(client.ClientName), htmlEscape(user), htmlEscape(scope),
		oauthAuthorizePath, htmlEscape(csrf), htmlEscape(clientID), htmlEscape(redirectURI),
		htmlEscape(codeChallenge), htmlEscape(state), htmlEscape(resource), opts.String(),
		selectedIf(scope == oauth.ScopeMCPRead), selectedIf(strings.Contains(scope, oauth.ScopeMCPWrite)),
	)
	c.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.Header().Set("X-Frame-Options", "DENY")
	c.w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; form-action 'self'; frame-ancestors 'none'")
	c.w.WriteHeader(http.StatusOK)
	_, _ = c.w.Write([]byte(html))
	return nil
}

func selectedIf(b bool) string {
	if b {
		return " selected"
	}
	return ""
}

func (c *reqCtx) parseOAuthParams() (map[string]string, bool, error) {
	raw, err := io.ReadAll(io.LimitReader(c.r.Body, maxOAuthBodyBytes+1))
	if err != nil || len(raw) > maxOAuthBodyBytes {
		return nil, false, errors.New("request body too large")
	}
	ct := strings.ToLower(strings.TrimSpace(strings.Split(c.header("Content-Type"), ";")[0]))
	out := map[string]string{}
	if ct == "application/json" {
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return nil, true, errors.New("invalid JSON body")
		}
		for k, v := range m {
			if s, ok := v.(string); ok {
				out[k] = s
			}
		}
		return out, true, nil
	}
	vals, err := url.ParseQuery(string(raw))
	if err != nil {
		return nil, false, errors.New("invalid form body")
	}
	for k := range vals {
		out[k] = vals.Get(k)
	}
	return out, false, nil
}

func (c *reqCtx) oauthAuthorizePost() error {
	if !c.sameOrigin() {
		return apiErr(403, "Cross-origin authorization requests are rejected", "CROSS_ORIGIN")
	}
	user, signedIn, err := c.resolveOAuthBrowserUser()
	if err != nil {
		return err
	}
	if !signedIn {
		return apiErr(401, "Sign in to authorize an OAuth client.", "AUTH_REQUIRED")
	}
	params, isJSON, err := c.parseOAuthParams()
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_REQUEST")
	}
	if !isJSON && !c.app.consumeOAuthCSRF(user, params["csrf"]) {
		return apiErr(403, "Invalid or expired consent token", "CSRF_INVALID")
	}
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	clientID := strings.TrimSpace(params["client_id"])
	redirectURI := strings.TrimSpace(params["redirect_uri"])
	state := params["state"]
	wantJSON := isJSON && strings.Contains(strings.ToLower(c.header("Accept")), "application/json")
	client, err := st.GetClient(c.ctx, clientID)
	if err != nil {
		return apiErr(400, "Unknown OAuth client_id", "INVALID_CLIENT")
	}
	validRedir := false
	for _, u := range client.RedirectURIs {
		if u == redirectURI {
			validRedir = true
			break
		}
	}
	if !validRedir {
		return apiErr(400, "redirect_uri is not registered for this client", "INVALID_REDIRECT")
	}

	if strings.EqualFold(params["decision"], "deny") {
		if wantJSON {
			c.writeOAuthJSON(http.StatusOK, map[string]any{"ok": false, "error": "access_denied", "state": state})
			return nil
		}
		c.redirect(appendQueryParams(redirectURI, map[string]string{"error": "access_denied", "state": state}), http.StatusFound, nil)
		return nil
	}

	projectID := strings.TrimSpace(params["project_id"])
	if projectID == "" {
		return apiErr(400, "project_id is required", "INVALID_REQUEST")
	}
	p, err := c.projectByID(projectID)
	if err != nil || p == nil {
		return apiErr(404, "Target project not found", "PROJECT_NOT_FOUND")
	}
	scope, err := oauth.NormalizeScope(params["scope"])
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_SCOPE")
	}
	if c.app.Auth() != nil {
		perm, err := c.app.Org.ProjectPermission(c.ctx, user, p.ID())
		if err != nil {
			return err
		}
		need := "read"
		if strings.Contains(scope, oauth.ScopeMCPWrite) {
			need = "write"
		}
		if org.PermissionRank[perm] < org.PermissionRank[need] {
			return apiErr(403, "You do not have "+need+" permission on the selected project.", "PROJECT_FORBIDDEN")
		}
	}

	code, err := st.CreateAuthCode(c.ctx, oauth.AuthCodeRequest{
		ClientID:            strings.TrimSpace(params["client_id"]),
		UserID:              user,
		ProjectID:           p.ID(),
		Scope:               scope,
		RedirectURI:         redirectURI,
		CodeChallenge:       strings.TrimSpace(params["code_challenge"]),
		CodeChallengeMethod: strings.TrimSpace(params["code_challenge_method"]),
		Resource:            strings.TrimSpace(params["resource"]),
	})
	if err != nil {
		return apiErr(400, err.Error(), "INVALID_REQUEST")
	}
	if wantJSON {
		c.writeOAuthJSON(http.StatusOK, map[string]any{
			"ok":           true,
			"code":         code,
			"state":        state,
			"redirect_uri": redirectURI,
			"project_id":   p.ID(),
			"scope":        scope,
		})
		return nil
	}
	c.redirect(appendQueryParams(redirectURI, map[string]string{"code": code, "state": state}), http.StatusFound, nil)
	return nil
}

func appendQueryParams(base string, kv map[string]string) string {
	u, err := url.Parse(base)
	if err != nil {
		return base
	}
	q := u.Query()
	for k, v := range kv {
		if v != "" {
			q.Set(k, v)
		}
	}
	u.RawQuery = q.Encode()
	return u.String()
}

func (c *reqCtx) oauthTokenPost() error {
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	if !c.app.oauthState.limiter.Allow("tok:" + c.clientIP()) {
		c.writeOAuthError(http.StatusTooManyRequests, "temporarily_unavailable", "Too many token requests")
		return nil
	}
	params, _, err := c.parseOAuthParams()
	if err != nil {
		c.writeOAuthError(http.StatusBadRequest, "invalid_request", err.Error())
		return nil
	}
	grantType := strings.TrimSpace(params["grant_type"])
	switch grantType {
	case "authorization_code":
		pair, _, err := st.ExchangeAuthCode(c.ctx, oauth.ExchangeCodeRequest{
			ClientID:     strings.TrimSpace(params["client_id"]),
			ClientSecret: params["client_secret"],
			Code:         strings.TrimSpace(params["code"]),
			RedirectURI:  strings.TrimSpace(params["redirect_uri"]),
			CodeVerifier: strings.TrimSpace(params["code_verifier"]),
		})
		if err != nil {
			code := "invalid_grant"
			if errors.Is(err, oauth.ErrInvalidPKCE) {
				code = "invalid_grant"
			}
			c.writeOAuthError(http.StatusBadRequest, code, err.Error())
			return nil
		}
		c.writeOAuthJSON(http.StatusOK, pair)
		return nil
	case "refresh_token":
		pair, _, err := st.RotateRefreshToken(c.ctx, oauth.RefreshRequest{
			ClientID:     strings.TrimSpace(params["client_id"]),
			ClientSecret: params["client_secret"],
			RefreshToken: strings.TrimSpace(params["refresh_token"]),
			Scope:        strings.TrimSpace(params["scope"]),
		})
		if err != nil {
			code := "invalid_grant"
			if errors.Is(err, oauth.ErrInvalidScope) {
				code = "invalid_scope"
			}
			c.writeOAuthError(http.StatusBadRequest, code, err.Error())
			return nil
		}
		c.writeOAuthJSON(http.StatusOK, pair)
		return nil
	default:
		c.writeOAuthError(http.StatusBadRequest, "unsupported_grant_type", "grant_type must be authorization_code or refresh_token")
		return nil
	}
}

func (c *reqCtx) oauthRevokePost() error {
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	if !c.app.oauthState.limiter.Allow("rev:" + c.clientIP()) {
		c.writeOAuthError(http.StatusTooManyRequests, "temporarily_unavailable", "Too many revoke requests")
		return nil
	}
	params, _, err := c.parseOAuthParams()
	if err != nil {
		c.writeOAuthError(http.StatusBadRequest, "invalid_request", err.Error())
		return nil
	}
	_ = st.RevokeToken(c.ctx, params["token"])
	c.writeOAuthJSON(http.StatusOK, map[string]any{"ok": true})
	return nil
}

// personalMCPOAuthGet returns remote MCP endpoints and active OAuth grants for Settings › Agent Access.
func (c *reqCtx) personalMCPOAuthGet() error {
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	user := c.actor()
	if user == "" {
		user = org.LocalUsername
	}
	filterUser := user
	if c.app.Auth() == nil {
		filterUser = ""
	}
	grants, err := st.ListGrants(c.ctx, filterUser)
	if err != nil {
		return err
	}
	curProj := ""
	if p, err := c.currentProject(); err == nil && p != nil {
		curProj = p.ID()
	}
	origin := c.requestOrigin()
	projNames := map[string]string{}
	for _, s := range c.app.Projects.ListProjects() {
		projNames[pyjson.Str(s.Value("id"))] = pyjson.Str(s.Value("name"))
	}
	grantItems := make([]any, 0, len(grants))
	for _, g := range grants {
		grantItems = append(grantItems, pyjson.NewObject(
			"id", g.ID,
			"family_id", g.FamilyID,
			"client_id", g.ClientID,
			"client_name", g.ClientName,
			"project_id", g.ProjectID,
			"project_name", projNames[g.ProjectID],
			"scope", g.Scope,
			"access_hint", g.AccessHint,
			"access_expires_at", g.AccessExpiresAt,
			"refresh_expires_at", g.RefreshExpiresAt,
			"revoked_at", g.RevokedAt,
			"created_at", g.CreatedAt,
			"last_used_at", g.LastUsedAt,
		))
	}
	c.ok(pyjson.NewObject(
		"endpoint", origin+mcpEndpointPath,
		"discovery_resource", origin+oauthProtectedResourcePath,
		"discovery_auth_server", origin+oauthAuthServerMetaPath,
		"authorize_url", origin+oauthAuthorizePath,
		"token_url", origin+oauthTokenPath,
		"register_url", origin+oauthRegisterPath,
		"current_project_id", curProj,
		"tool_count", int64(len(mcp.Tools())),
		"scopes_supported", []any{oauth.ScopeMCPRead, oauth.ScopeMCPWrite},
		"grants", grantItems,
	))
	return nil
}

// personalMCPOAuthRevokePost revokes an OAuth grant family from the Web UI.
func (c *reqCtx) personalMCPOAuthRevokePost() error {
	st, err := c.app.oauthStore()
	if err != nil {
		return err
	}
	grantID := strings.TrimSpace(strOrEmpty(c.body.Value("grant_id")))
	if grantID == "" {
		grantID = strings.TrimSpace(strOrEmpty(c.body.Value("family_id")))
	}
	if grantID == "" {
		return apiErr(400, "grant_id is required", "INVALID_REQUEST")
	}
	user := c.actor()
	if user == "" {
		user = org.LocalUsername
	}
	allowAny := c.app.Auth() == nil
	if !allowAny {
		if role, _, err := c.app.Org.RoleFor(c.ctx, user); err == nil && (role == "owner" || role == "admin") {
			allowAny = true
		}
	}
	if err := st.RevokeGrant(c.ctx, user, grantID, allowAny); err != nil {
		if errors.Is(err, oauth.ErrGrantNotFound) {
			return apiErr(404, "OAuth grant not found", "GRANT_NOT_FOUND")
		}
		return err
	}
	c.ok(pyjson.NewObject("revoked", true, "grant_id", grantID))
	return nil
}
