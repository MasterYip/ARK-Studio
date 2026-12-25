// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0764 / P2-1): In-process Streamable HTTP Remote MCP endpoint (/api/mcp).
// Reuses all 18 ARK MCP tools via internal/mcp with zero TCP/127.0.0.1 loopback,
// enforcing OAuth 2.1 S256-PKCE bearer tokens, strict project pinning, read/write
// scope enforcement, and per-grant concurrency & rate limits.
//
//   POST    /api/mcp   JSON-RPC 2.0 single or batch MCP request
//   GET     /api/mcp   Streamable HTTP SSE stream
//   DELETE  /api/mcp   Terminate MCP session
//   OPTIONS /api/mcp   CORS preflight

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mcp"
	"arkstudio/go/internal/oauth"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/sqlitedb"
)

const (
	mcpEndpointPath  = "/api/mcp"
	maxMCPBodyBytes  = 4 * 1024 * 1024 // 4 MiB
	mcpSessionPrefix = "mcps_"
)

var mcpRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + mcpEndpointPath, "GET,POST,DELETE,OPTIONS"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, mcpRoutesGoOnly...) }

// authenticateMCPBearer verifies the OAuth 2.1 bearer token, enforces project
// pinning, verifies live user/project status, and returns the active grant.
func (c *reqCtx) authenticateMCPBearer() (oauth.Grant, sqlitedb.Row, bool) {
	c.writeOAuthCORS()
	origin := c.requestOrigin()
	wwwAuth := fmt.Sprintf(`Bearer resource_metadata="%s%s"`, origin, oauthProtectedResourcePath)

	authHdr := strings.TrimSpace(c.header("Authorization"))
	if !strings.HasPrefix(strings.ToLower(authHdr), "bearer ") {
		c.w.Header().Set("WWW-Authenticate", wwwAuth)
		c.writeOAuthJSON(http.StatusUnauthorized, map[string]any{
			"ok": false,
			"error": map[string]any{
				"status":  401,
				"code":    "MCP_AUTH_REQUIRED",
				"message": "OAuth 2.1 Bearer token required for /api/mcp",
			},
		})
		return oauth.Grant{}, sqlitedb.Row{}, false
	}
	rawTok := strings.TrimSpace(authHdr[7:])
	st, err := c.app.oauthStore()
	if err != nil {
		c.writeOAuthJSON(http.StatusInternalServerError, map[string]any{"ok": false, "error": map[string]any{"status": 500, "message": "OAuth store unavailable"}})
		return oauth.Grant{}, sqlitedb.Row{}, false
	}
	grant, err := st.VerifyAccessToken(c.ctx, rawTok, !c.app.Cfg.ReadOnly)
	if err != nil {
		c.w.Header().Set("WWW-Authenticate", wwwAuth+`, error="invalid_token"`)
		c.writeOAuthJSON(http.StatusUnauthorized, map[string]any{
			"ok": false,
			"error": map[string]any{
				"status":  401,
				"code":    "OAUTH_TOKEN_INVALID",
				"message": err.Error(),
			},
		})
		return oauth.Grant{}, sqlitedb.Row{}, false
	}

	// Enforce project pinning: reject explicit cross-project X-ARK-Project override.
	if reqProj := strings.TrimSpace(c.header("X-ARK-Project")); reqProj != "" && reqProj != grant.ProjectID {
		c.writeOAuthJSON(http.StatusForbidden, map[string]any{
			"ok": false,
			"error": map[string]any{
				"status":  403,
				"code":    "PROJECT_FORBIDDEN",
				"message": "OAuth token is pinned to a different project",
			},
		})
		return oauth.Grant{}, sqlitedb.Row{}, false
	}

	// Verify pinned project still exists.
	if p, err := c.projectByID(grant.ProjectID); err != nil || p == nil {
		c.writeOAuthJSON(http.StatusForbidden, map[string]any{
			"ok": false,
			"error": map[string]any{
				"status":  403,
				"code":    "PROJECT_FORBIDDEN",
				"message": "Pinned project is unavailable",
			},
		})
		return oauth.Grant{}, sqlitedb.Row{}, false
	}

	// In auth mode, verify the owning account is still enabled and holds project access.
	var userRow sqlitedb.Row
	if c.app.Auth() != nil {
		row, ok, err := c.app.Org.UserByName(c.ctx, grant.UserID)
		if err != nil || !ok || pyjson.Truthy(row.Get("disabled")) {
			c.w.Header().Set("WWW-Authenticate", wwwAuth+`, error="invalid_token"`)
			c.writeOAuthJSON(http.StatusUnauthorized, map[string]any{
				"ok": false,
				"error": map[string]any{
					"status":  401,
					"code":    "USER_DISABLED",
					"message": "Account associated with OAuth token is disabled",
				},
			})
			return oauth.Grant{}, sqlitedb.Row{}, false
		}
		perm, err := c.app.Org.ProjectPermission(c.ctx, grant.UserID, grant.ProjectID)
		if err != nil || org.PermissionRank[perm] < org.PermissionRank["read"] {
			c.writeOAuthJSON(http.StatusForbidden, map[string]any{
				"ok": false,
				"error": map[string]any{
					"status":  403,
					"code":    "PROJECT_FORBIDDEN",
					"message": "Account no longer has access to the pinned project",
				},
			})
			return oauth.Grant{}, sqlitedb.Row{}, false
		}
		userRow = row
	}
	return grant, userRow, true
}

func (c *reqCtx) ensureMCPSessionID() string {
	sid := strings.TrimSpace(c.header("Mcp-Session-Id"))
	if sid == "" {
		var b [12]byte
		_, _ = rand.Read(b[:])
		sid = mcpSessionPrefix + base64.RawURLEncoding.EncodeToString(b[:])
	}
	c.app.oauthState.sessionsMu.Lock()
	if c.app.oauthState.mcpSessions == nil {
		c.app.oauthState.mcpSessions = map[string]time.Time{}
	}
	c.app.oauthState.mcpSessions[sid] = time.Now().UTC()
	c.app.oauthState.sessionsMu.Unlock()
	return sid
}

// handleMCPPost serves Streamable HTTP JSON-RPC 2.0 MCP requests completely in-process.
func (c *reqCtx) handleMCPPost() error {
	grant, userRow, ok := c.authenticateMCPBearer()
	if !ok {
		return nil
	}
	limitKey := "mcp:" + grant.FamilyID
	if !c.app.oauthState.mcpLimiter.Allow(limitKey) {
		c.w.Header().Set("Retry-After", "60")
		c.writeOAuthJSON(http.StatusTooManyRequests, map[string]any{
			"ok":    false,
			"error": map[string]any{"status": 429, "code": "MCP_RATE_LIMITED", "message": "MCP rate limit exceeded"},
		})
		return nil
	}
	rel, acquired := c.app.oauthState.mcpLimiter.Acquire(limitKey)
	if !acquired {
		c.w.Header().Set("Retry-After", "5")
		c.writeOAuthJSON(http.StatusTooManyRequests, map[string]any{
			"ok":    false,
			"error": map[string]any{"status": 429, "code": "MCP_CONCURRENCY_LIMIT", "message": "Too many concurrent MCP calls"},
		})
		return nil
	}
	defer rel()

	raw, err := io.ReadAll(io.LimitReader(c.r.Body, maxMCPBodyBytes+1))
	if err != nil || len(raw) > maxMCPBodyBytes {
		c.writeOAuthJSON(http.StatusRequestEntityTooLarge, map[string]any{
			"ok":    false,
			"error": map[string]any{"status": 413, "code": "PAYLOAD_TOO_LARGE", "message": "MCP payload exceeds 4 MiB limit"},
		})
		return nil
	}

	caller := &inProcessMCPCaller{
		app:      c.app,
		grant:    grant,
		userRow:  userRow,
		origHost: c.r.Host,
	}
	ver := c.app.Cfg.ReleaseVersion
	if ver == "" {
		ver = "2.4.3-dev"
	}
	handler := mcp.NewHandler(mcp.Options{
		Caller:                 caller,
		DefaultSessionID:       "mcp_" + grant.ID,
		Version:                ver,
		DefaultProtocolVersion: mcp.ProtocolVersionHTTP,
		AllowWrite:             grant.AllowsWrite(),
	})

	out, notifOnly, scopeDenied, _ := handler.HandlePayload(c.ctx, raw)
	sid := c.ensureMCPSessionID()
	c.w.Header().Set("MCP-Protocol-Version", mcp.ProtocolVersionHTTP)
	c.w.Header().Set("Mcp-Session-Id", sid)
	c.w.Header().Set("Cache-Control", "no-store")

	if scopeDenied {
		c.w.Header().Set("WWW-Authenticate", fmt.Sprintf(`Bearer error="insufficient_scope", scope="%s"`, oauth.ScopeMCPWrite))
		c.w.Header().Set("Content-Type", "application/json")
		c.w.WriteHeader(http.StatusForbidden)
		_, _ = c.w.Write(out)
		return nil
	}
	if notifOnly {
		c.w.WriteHeader(http.StatusAccepted)
		return nil
	}
	c.w.Header().Set("Content-Type", "application/json")
	c.w.WriteHeader(http.StatusOK)
	_, _ = c.w.Write(out)
	return nil
}

// handleMCPGet serves Streamable HTTP SSE stream for server-initiated notifications.
func (c *reqCtx) handleMCPGet() error {
	_, _, ok := c.authenticateMCPBearer()
	if !ok {
		return nil
	}
	if !strings.Contains(strings.ToLower(c.header("Accept")), "text/event-stream") {
		c.writeOAuthJSON(http.StatusMethodNotAllowed, map[string]any{
			"ok":    false,
			"error": map[string]any{"status": 405, "message": "Accept: text/event-stream required for GET /api/mcp"},
		})
		return nil
	}
	sid := c.ensureMCPSessionID()
	c.detachFromRequestLimits()
	c.w.Header().Set("Content-Type", "text/event-stream")
	c.w.Header().Set("Cache-Control", "no-cache, no-store")
	c.w.Header().Set("Connection", "keep-alive")
	c.w.Header().Set("MCP-Protocol-Version", mcp.ProtocolVersionHTTP)
	c.w.Header().Set("Mcp-Session-Id", sid)
	c.w.WriteHeader(http.StatusOK)
	flusher, _ := c.w.(http.Flusher)
	_, _ = fmt.Fprintf(c.w, ": ark-mcp-stream ready\n\n")
	if flusher != nil {
		flusher.Flush()
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return nil
		case <-c.app.Streams.Done():
			return nil
		case <-ticker.C:
			_, _ = fmt.Fprintf(c.w, ": keepalive\n\n")
			if flusher != nil {
				flusher.Flush()
			}
		}
	}
}

// handleMCPDelete closes an active Streamable HTTP MCP session.
func (c *reqCtx) handleMCPDelete() error {
	_, _, ok := c.authenticateMCPBearer()
	if !ok {
		return nil
	}
	if sid := strings.TrimSpace(c.header("Mcp-Session-Id")); sid != "" {
		c.app.oauthState.sessionsMu.Lock()
		delete(c.app.oauthState.mcpSessions, sid)
		c.app.oauthState.sessionsMu.Unlock()
	}
	c.w.Header().Set("Cache-Control", "no-store")
	c.w.WriteHeader(http.StatusNoContent)
	return nil
}

// inProcessMCPCaller implements mcp.Caller by dispatching /api/agent/v1 calls
// directly into App.ServeHTTP in memory — ZERO TCP sockets, ZERO 127.0.0.1 loopback.
type inProcessMCPCaller struct {
	app      *App
	grant    oauth.Grant
	userRow  sqlitedb.Row
	origHost string
}

func (m *inProcessMCPCaller) Do(ctx context.Context, method, path string, query url.Values, body any) ([]byte, int, error) {
	target := "/api/agent/v1/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	var rawBody []byte
	if body != nil {
		var err error
		rawBody, err = json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
	}

	tokenScope := "read"
	if m.grant.AllowsWrite() {
		tokenScope = "write"
	}
	synUser := m.userRow
	if len(synUser.Cols) == 0 {
		synUser = sqlitedb.Row{
			Cols: []string{"id", "username"},
			Vals: []any{"oauth:" + m.grant.UserID, m.grant.UserID},
		}
	}
	synTok := &personalToken{
		row: sqlitedb.Row{
			Cols: []string{"id", "label", "scope"},
			Vals: []any{"oauth_" + m.grant.ID, "oauth:" + m.grant.ClientName, tokenScope},
		},
		user: synUser,
	}
	ds := &assistantDispatchState{
		user:          m.grant.UserID,
		token:         synTok,
		forcedProject: m.grant.ProjectID,
		actorLabel:    "agent:" + m.grant.UserID + "/mcp",
		trustedLocal:  true,
	}
	dispatchCtx := context.WithValue(ctx, assistantDispatchCtxKey{}, ds)

	var bodyReader io.Reader
	if len(rawBody) > 0 {
		bodyReader = bytes.NewReader(rawBody)
	}
	// Relative URL (as inbox_deliver.go): the request never leaves the process; Host is set below.
	req, err := http.NewRequestWithContext(dispatchCtx, method, target, bodyReader)
	if err != nil {
		return nil, 0, err
	}
	req.RequestURI = target
	if m.origHost != "" {
		req.Host = m.origHost
	} else {
		req.Host = "127.0.0.1"
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-ARK-Project", m.grant.ProjectID)
	req.Header.Set("X-Agent-Name", "mcp:"+m.grant.ClientName)
	if len(rawBody) > 0 {
		req.ContentLength = int64(len(rawBody))
		req.Header.Set("Content-Length", strconv.Itoa(len(rawBody)))
		req.Header.Set("Content-Type", "application/json")
	}

	rec := newAssistantResponseRecorder()
	m.app.ServeHTTP(rec, req)
	data := rec.body.Bytes()
	if rec.code >= 400 {
		return data, rec.code, fmt.Errorf("ARK API %s %s returned HTTP %d: %s", method, path, rec.code, strings.TrimSpace(string(data)))
	}
	return data, rec.code, nil
}
