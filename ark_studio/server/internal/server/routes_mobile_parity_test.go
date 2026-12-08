// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// A phone signed in to the account does what the person does on a computer:
// the whole Needs you (replies, mentions, assignments), My Board, messages
// to agents and the Inbox.  Pairing codes and personal agent tokens stay on
// the computer, and a read-only phone is refused writes.

import (
	"testing"
)

func TestPhoneHasTheDesktopWork(t *testing.T) {
	app, team := authDesktopApp(t) // ana: read on Team
	app.Bind("0.0.0.0", 8765)
	grant(t, app, team, "ana", "write")
	token, _ := pairPhone(t, app, "ana", team, "full")
	phone := mobileHeader(token)
	phone["X-ARK-Project"] = team

	for _, path := range []string{"/api/needs/replies", "/api/needs/assigned", "/api/needs/new", "/api/me/board",
		"/api/agent-conversations", "/api/reviews", "/api/prompts", "/api/inbox", "/api/inbox/count", "/api/worktrees"} {
		if r := gpuCall(t, app, "GET", path, nil, phone); r.code != 200 {
			t.Errorf("GET %s from the phone: %d %s", path, r.code, r.raw)
		}
	}
	m := gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "Rerun with seed 2", "target": "mine"}, phone)
	if m.code != 200 {
		t.Errorf("message an agent from the phone: %d %s", m.code, m.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/inbox", map[string]any{"title": "Read the new paper"}, phone); r.code != 200 {
		t.Errorf("add to the Inbox from the phone: %d %s", r.code, r.raw)
	}
	for _, c := range []struct{ method, path, code string }{
		{"GET", "/api/personal/agent-tokens", "MOBILE_SCOPE"},
		{"GET", "/api/personal/inbox-tokens", "MOBILE_SCOPE"},
		{"GET", "/api/providers", "MOBILE_SCOPE"},
		{"POST", "/api/mobile/pair", "MOBILE_SCOPE"},
	} {
		if r := gpuCall(t, app, c.method, c.path, map[string]any{}, phone); r.code != 403 || r.errCode() != c.code {
			t.Errorf("%s %s from the phone: %d %s", c.method, c.path, r.code, r.raw)
		}
	}

	// Read-only: reads work, messages to agents do not.
	ro, _ := pairPhone(t, app, "ana", team, "read_only")
	reader := mobileHeader(ro)
	reader["X-ARK-Project"] = team
	if r := gpuCall(t, app, "GET", "/api/needs/replies", nil, reader); r.code != 200 {
		t.Errorf("read-only Needs you: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "no", "target": "mine"}, reader); r.code != 403 {
		t.Errorf("read-only phone messages an agent: %d %s", r.code, r.raw)
	}
}
