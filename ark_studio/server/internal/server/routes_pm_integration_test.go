// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"arkstudio/go/internal/org"
)

func TestPMIntegrationRouteCapabilitiesAndTunnelGate(t *testing.T) {
	// T-0822 x Wave 2/3: /api/project/schedules keeps CapEditGraph for mobile accept_roadmap,
	// while all new Wave 2/3 admin routes strictly require CapManageProject.
	schedCaps := routeCapabilities("/api/project/schedules")
	hasManage, hasEdit := false, false
	for _, c := range schedCaps {
		if c == org.CapManageProject {
			hasManage = true
		}
		if c == org.CapEditGraph {
			hasEdit = true
		}
	}
	if !hasManage || !hasEdit {
		t.Fatalf("expected /api/project/schedules to allow manage_project and edit_graph, got %v", schedCaps)
	}
	for _, path := range []string{
		"/api/project/webhooks",
		"/api/project/public-shares",
		"/api/project/template",
		"/api/cost/budgets",
		"/api/cost/pricing",
		"/api/cost/events",
		"/api/cost/overrides",
	} {
		caps := routeCapabilities(path)
		if len(caps) != 1 || caps[0] != org.CapManageProject {
			t.Fatalf("route %s: expected [%s], got %v", path, org.CapManageProject, caps)
		}
	}

	// Tunnel gate: OAuth authorize GET and well-known CORS preflight OPTIONS are allowed.
	app := &App{}
	for _, tc := range []struct {
		method string
		path   string
		want   bool
	}{
		{http.MethodGet, oauthAuthorizePath, true},
		{http.MethodPost, oauthAuthorizePath, false},
		{http.MethodOptions, oauthProtectedResourcePath, true},
		{http.MethodOptions, oauthAuthServerMetaPath, true},
		{http.MethodGet, publicShareAPIPrefix + "arks_demo1234", true},
		{http.MethodPost, mcpEndpointPath, true},
	} {
		req := httptest.NewRequest(tc.method, "https://example.com"+tc.path, nil)
		if got := app.tunnelAllowed(req); got != tc.want {
			t.Fatalf("tunnelAllowed(%s %s) = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestOAuthAuthorizeDenyRejectsUnregisteredRedirect(t *testing.T) {
	app, _ := wave2TestApp(t)

	// Register a valid client with a loopback redirect URI.
	code, regObj, raw := wave2JSONReq(t, app, "POST", oauthRegisterPath, map[string]any{
		"client_name":   "DenyCheck",
		"redirect_uris": []string{"http://127.0.0.1:41234/cb"},
	}, nil)
	if code != http.StatusCreated {
		t.Fatalf("register failed: %d %s", code, raw)
	}
	clientID, _ := regObj["client_id"].(string)

	// Deny POST with an unregistered external redirect_uri must return 400 INVALID_REDIRECT, never 302.
	code, _, raw = wave2JSONReq(t, app, "POST", oauthAuthorizePath, map[string]any{
		"client_id":    clientID,
		"redirect_uri": "https://evil.example.invalid/phish",
		"decision":     "deny",
		"state":        "s1",
	}, map[string]string{"Accept": "application/json"})
	if code != http.StatusBadRequest || !strings.Contains(raw, "INVALID_REDIRECT") {
		t.Fatalf("expected 400 INVALID_REDIRECT for unregistered deny redirect_uri, got %d %s", code, raw)
	}
}
