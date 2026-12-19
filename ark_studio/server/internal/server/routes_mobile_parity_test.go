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
	t.Parallel()
	app, team := authDesktopApp(t) // ana: read on Team
	app.Bind("0.0.0.0", 8765)
	grant(t, app, team, "ana", "write")
	token, _ := pairPhone(t, app, "ana", team, "full")
	phone := mobileHeader(token)
	phone["X-ARK-Project"] = team

	for _, path := range []string{"/api/needs/replies", "/api/needs/assigned", "/api/needs/new", "/api/me/board",
		"/api/runtime/token-series?project=all&windows=6h,24h,3d,7d",
		"/api/auto-approval/config", "/api/auto-approval/preferences", "/api/auto-approval/records",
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

// TestPhoneAutoApprovalPermissionsD0431 verifies D-0431 Option A:
//   - Paired full phone of a manage_project user can read/edit /api/auto-approval/config
//     and manage preferences/records, while all other D-0366 management routes stay blocked.
//   - Paired full phone of a write-only collaborator (no manage_project) gets can_edit=false
//     and 403 CAPABILITY_FORBIDDEN on PATCH /api/auto-approval/config, while preference CRUD works.
//   - Paired read-only phone of an admin can read config/records (can_edit=false) but cannot write.
func TestPhoneAutoApprovalPermissionsD0431(t *testing.T) {
	t.Parallel()
	app, team := authDesktopApp(t) // owner: admin on Team; ana: read on Team
	app.Bind("0.0.0.0", 8765)
	grant(t, app, team, "ana", "write")

	// 1. Admin's full phone: can_edit=true and PATCH /api/auto-approval/config succeeds.
	adminTok, _ := pairPhone(t, app, "owner", team, "full")
	adminPhone := mobileHeader(adminTok)
	adminPhone["X-ARK-Project"] = team

	cfgResp := gpuCall(t, app, "GET", "/api/auto-approval/config", nil, adminPhone)
	if cfgResp.code != 200 || cfgResp.body["can_edit"] != true {
		t.Fatalf("admin full phone GET /api/auto-approval/config: code=%d raw=%s", cfgResp.code, cfgResp.raw)
	}
	patchResp := gpuCall(t, app, "PATCH", "/api/auto-approval/config", map[string]any{
		"mode":         "shadow",
		"threshold":    80,
		"cooldown_sec": 60,
	}, adminPhone)
	if patchResp.code != 200 {
		t.Fatalf("admin full phone PATCH /api/auto-approval/config: code=%d raw=%s", patchResp.code, patchResp.raw)
	}
	// D-0366 guard must stay intact on other manage_project routes (e.g. /api/project/settings).
	otherMgmt := gpuCall(t, app, "PATCH", "/api/project/settings", map[string]any{"assistant": map[string]any{"model": "x"}}, adminPhone)
	if otherMgmt.code != 403 || otherMgmt.errCode() != codeCapabilityForbidden {
		t.Fatalf("D-0366 regression: admin full phone PATCH /api/project/settings should be 403 CAPABILITY_FORBIDDEN, got %d %s", otherMgmt.code, otherMgmt.raw)
	}

	// 2. Write-only collaborator's full phone: CAN edit their own personal
	//    auto-approval config & preferences (T-0663), CANNOT toggle project-policy.
	anaTok, _ := pairPhone(t, app, "ana", team, "full")
	anaPhone := mobileHeader(anaTok)
	anaPhone["X-ARK-Project"] = team

	anaCfg := gpuCall(t, app, "GET", "/api/auto-approval/config", nil, anaPhone)
	if anaCfg.code != 200 || anaCfg.body["can_edit"] != true {
		t.Fatalf("write-only full phone GET /api/auto-approval/config: expected can_edit=true, got %d %s", anaCfg.code, anaCfg.raw)
	}
	anaPatch := gpuCall(t, app, "PATCH", "/api/auto-approval/config", map[string]any{"mode": "shadow"}, anaPhone)
	if anaPatch.code != 200 {
		t.Fatalf("write-only full phone PATCH personal /api/auto-approval/config: expected 200, got %d %s", anaPatch.code, anaPatch.raw)
	}
	anaProjPolicy := gpuCall(t, app, "PATCH", "/api/auto-approval/project-policy", map[string]any{"enabled": false}, anaPhone)
	if anaProjPolicy.code != 403 || anaProjPolicy.errCode() != codeCapabilityForbidden {
		t.Fatalf("write-only full phone PATCH /api/auto-approval/project-policy: expected 403 CAPABILITY_FORBIDDEN, got %d %s", anaProjPolicy.code, anaProjPolicy.raw)
	}
	prefCreate := gpuCall(t, app, "POST", "/api/auto-approval/preferences", map[string]any{
		"polarity":  "positive",
		"rule_text": "Auto-approve minor doc tweaks",
	}, anaPhone)
	if prefCreate.code != 200 {
		t.Fatalf("write-only full phone POST /api/auto-approval/preferences: code=%d raw=%s", prefCreate.code, prefCreate.raw)
	}

	// 3. Admin's read_only phone: reads succeed with can_edit=false, all writes blocked.
	roTok, _ := pairPhone(t, app, "owner", team, "read_only")
	roPhone := mobileHeader(roTok)
	roPhone["X-ARK-Project"] = team

	roCfg := gpuCall(t, app, "GET", "/api/auto-approval/config", nil, roPhone)
	if roCfg.code != 200 || roCfg.body["can_edit"] != false {
		t.Fatalf("admin read_only phone GET /api/auto-approval/config: expected can_edit=false, got %d %s", roCfg.code, roCfg.raw)
	}
	roRecs := gpuCall(t, app, "GET", "/api/auto-approval/records", nil, roPhone)
	if roRecs.code != 200 {
		t.Fatalf("admin read_only phone GET /api/auto-approval/records: code=%d raw=%s", roRecs.code, roRecs.raw)
	}
	if r := gpuCall(t, app, "PATCH", "/api/auto-approval/config", map[string]any{"mode": "off"}, roPhone); r.code != 403 {
		t.Fatalf("admin read_only phone PATCH /api/auto-approval/config: expected 403, got %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/auto-approval/preferences", map[string]any{"rule_text": "nope"}, roPhone); r.code != 403 {
		t.Fatalf("admin read_only phone POST /api/auto-approval/preferences: expected 403, got %d %s", r.code, r.raw)
	}
}
