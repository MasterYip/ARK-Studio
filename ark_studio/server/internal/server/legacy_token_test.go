// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// D-0050: GET /api/agent/token (the endpoint that revealed the server agent
// token) is gone; the token itself still authenticates the agent API where
// it did before (local and desktop modes; signed-in servers never accepted it
// without a session).

import "testing"

func TestLegacyTokenEndpointRemoved(t *testing.T) {
	t.Parallel()
	check := func(name string, app *App, viewer map[string]string, bearerWorks bool) {
		t.Helper()
		for _, method := range []string{"GET", "HEAD"} {
			r := gpuCall(t, app, method, "/api/agent/token", nil, viewer)
			if r.code != 404 {
				t.Errorf("%s %s /api/agent/token: %d %s, want 404", name, method, r.code, r.raw)
			}
			if r.errCode() == "NOT_PORTED" {
				t.Errorf("%s: removed route answered NOT_PORTED", name)
			}
		}
		if !bearerWorks {
			return
		}
		if r := gpuCall(t, app, "GET", "/api/agent/v1/context", nil,
			map[string]string{"Authorization": "Bearer " + app.AgentToken()}); r.code != 200 {
			t.Errorf("%s: legacy bearer on /api/agent/v1/context: %d %.300s", name, r.code, r.raw)
		}
		if r := gpuCall(t, app, "GET", "/api/agent/v1/context", nil,
			map[string]string{"X-ARK-Token": app.AgentToken()}); r.code != 200 {
			t.Errorf("%s: legacy X-ARK-Token on /api/agent/v1/context: %d %.300s", name, r.code, r.raw)
		}
	}
	check("local", homeApp(t), nil, true)
	authApp, _ := authDesktopApp(t)
	check("auth owner", authApp, sessionCookie(authApp, "owner"), false)
}
