// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"
	"testing"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
)

func TestDSBotAdoptionFeaturesHTTP(t *testing.T) {
	t.Setenv("ARK_PRIVATE_DIR", t.TempDir())
	w := newJobWakeApp(t)
	app := w.app
	s1 := w.startSession(t, "hello")
	s2 := w.startSession(t, "hello")
	agent := agentAs(app, s1.ID, "")

	// 1. P0-1: Delivery Claim Verification on GET /review and /claim-checks
	created := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":  "artifact",
		"title": "Claim Test Report",
		"body":  "## Results {#results}\n- Missing unit: [[T-9999]]\n- Missing media: ![plot](media:88888)\n- Ignored code: `[[T-7777]]`\n",
	}, agent), "create unit")
	uid := created.body["unit"].(map[string]any)["uid"].(string)

	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid, map[string]any{
		"status":      "review",
		"review_note": "Verify [Results](#results) and [Broken](#missing-sec)",
	}, agent), "set review")

	rev := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+uid+"/review", nil, nil), "get unit review")
	cc, ok := rev.body["claim_checks"].(map[string]any)
	if !ok {
		t.Fatalf("expected claim_checks on GET /api/units/{uid}/review, got %s", rev.raw)
	}
	summary := cc["summary"].(map[string]any)
	if int(summary["errors"].(float64)) < 3 {
		t.Fatalf("expected >=3 errors (T-9999, media:88888, #missing-sec), got %v", summary)
	}

	standalone := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/units/"+uid+"/claim-checks", nil, agent), "agent claim-checks")
	if _, ok := standalone.body["claim_checks"].(map[string]any); !ok {
		t.Fatalf("expected claim_checks from /claim-checks endpoint, got %s", standalone.raw)
	}
	// Review groups inside GET /api/project needs_you must also include claim_checks for the Review UI.
	created2 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":  "task",
		"title": "Claim Test Task",
		"body":  "Task body",
	}, agent), "create second unit for review group")
	uid2 := created2.body["unit"].(map[string]any)["uid"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews", map[string]any{
		"title": "Claim Check Group",
		"members": []any{
			map[string]any{"uid": uid, "role": "deliverable"},
			map[string]any{"uid": uid2, "role": "task"},
		},
		"review_note": "Verify [Broken](#missing-sec)",
	}, nil), "create review group")
	projPayload := mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, nil), "get project payload")
	foundRGClaims := false
	foundUnitClaims := false
	for _, raw := range projPayload.body["needs_you"].([]any) {
		m, _ := raw.(map[string]any)
		if m["type"] == "review_group" {
			if _, ok := m["claim_checks"].(map[string]any); ok {
				foundRGClaims = true
			}
		}
		if m["uid"] == uid {
			if _, ok := m["claim_checks"].(map[string]any); ok {
				foundUnitClaims = true
			}
		}
	}
	if !foundRGClaims {
		t.Fatalf("expected claim_checks attached to review_group in GET /api/project needs_you")
	}
	// Standalone review unit (not in group) must also carry claim_checks in /api/project needs_you and /api/me/board.
	createdSolo := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type":  "artifact",
		"title": "Solo Feed Claim Unit",
		"body":  "## Note {#note}\nReferences [[T-9998]] and valid [[" + uid2 + "]]",
	}, agent), "create solo review unit")
	soloUID := createdSolo.body["unit"].(map[string]any)["uid"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+soloUID, map[string]any{
		"status":      "review",
		"review_note": "Please check [Note](#note) and verify referenced claims.",
	}, agent), "set solo review")
	projPayload2 := mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, nil), "get project payload with solo review")
	for _, raw := range projPayload2.body["needs_you"].([]any) {
		m, _ := raw.(map[string]any)
		if m["uid"] == soloUID {
			if _, ok := m["claim_checks"].(map[string]any); ok {
				foundUnitClaims = true
			}
		}
	}
	if !foundUnitClaims {
		t.Fatalf("expected claim_checks attached to single review unit %s in GET /api/project needs_you", soloUID)
	}
	boardResp := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, nil), "get /api/me/board with claim_checks")
	boardSoloClaims := false
	boardGroupClaims := false
	for _, rawProj := range boardResp.body["projects"].([]any) {
		pm, _ := rawProj.(map[string]any)
		groups, _ := pm["groups"].(map[string]any)
		revs, _ := groups["review"].([]any)
		for _, rawItem := range revs {
			im, _ := rawItem.(map[string]any)
			ccMap, hasCC := im["claim_checks"].(map[string]any)
			if !hasCC {
				continue
			}
			if im["uid"] == soloUID && ccMap["summary"] != nil {
				boardSoloClaims = true
			}
			if im["kind"] == "review_group" && ccMap["summary"] != nil {
				boardGroupClaims = true
			}
		}
	}
	if !boardSoloClaims || !boardGroupClaims {
		t.Fatalf("expected claim_checks in GET /api/me/board for both solo (%v) and review_group (%v)", boardSoloClaims, boardGroupClaims)
	}

	// 2. P0-4: Unit expected_hash optimistic lock (409) & real offset pagination
	unitRead := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/units/"+uid, nil, agent), "read unit")
	hash1, _ := unitRead.body["unit"].(map[string]any)["content_hash"].(string)
	if !strings.HasPrefix(hash1, "sha256:") {
		t.Fatalf("expected sha256 content_hash on agent unit read, got %q (%s)", hash1, unitRead.raw)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid, map[string]any{
		"body":          "## Results {#results}\nUpdated body cleanly.",
		"expected_hash": hash1,
	}, agent), "update with matching expected_hash")
	conflict := gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid, map[string]any{
		"body":          "## Results {#results}\nStale overwrite.",
		"expected_hash": hash1,
	}, agent)
	if conflict.code != 409 {
		t.Fatalf("expected 409 conflict for stale expected_hash, got %d: %s", conflict.code, conflict.raw)
	}

	// Create 2 more units and verify GET /api/agent/v1/units?limit=1&offset=1 really paginates.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "note", "title": "Page A"}, agent), "note A")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "note", "title": "Page B"}, agent), "note B")
	page0 := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/units?limit=1&offset=0", nil, agent), "page 0")
	page1 := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/units?limit=1&offset=1", nil, agent), "page 1")
	uid0 := page0.body["items"].([]any)[0].(map[string]any)["uid"].(string)
	uid1 := page1.body["items"].([]any)[0].(map[string]any)["uid"].(string)
	if uid0 == uid1 || int(page1.body["offset"].(float64)) != 1 {
		t.Fatalf("offset pagination did not advance: page0=%s page1=%s offset=%v", uid0, uid1, page1.body["offset"])
	}

	// 3. P0-3: Declarative Generic ACP Engines CRUD API
	listACP := mustOK(t, gpuCall(t, app, "GET", "/api/providers/acp-engines", nil, nil), "list acp engines")
	if int(listACP.body["total"].(float64)) < 10 {
		t.Fatalf("expected >=10 built-in ACP engines, got %v", listACP.body["total"])
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/providers/acp-engines", map[string]any{
		"id":            "lab-agent",
		"label":         "Lab ACP CLI",
		"command":       "echo",
		"args":          "--acp",
		"env_blocklist": "SECRET_A",
	}, nil), "register custom acp engine")
	// Agent tokens must not be allowed to register or delete host ACP executables.
	agentPostACP := gpuCall(t, app, "POST", "/api/providers/acp-engines", map[string]any{
		"id":      "rogue-agent",
		"command": "echo",
	}, agent)
	if agentPostACP.code != 403 {
		t.Fatalf("expected 403 when agent token posts custom ACP engine, got %d: %s", agentPostACP.code, agentPostACP.raw)
	}
	agentDelACP := gpuCall(t, app, "DELETE", "/api/providers/acp-engines/lab-agent", nil, agent)
	if agentDelACP.code != 403 {
		t.Fatalf("expected 403 when agent token deletes custom ACP engine, got %d: %s", agentDelACP.code, agentDelACP.raw)
	}
	listACP2 := mustOK(t, gpuCall(t, app, "GET", "/api/providers/acp-engines", nil, nil), "list acp engines after add")
	if !strings.Contains(listACP2.raw, `"acp:lab-agent"`) {
		t.Fatalf("expected acp:lab-agent in engines list, got %s", listACP2.raw)
	}
	mustOK(t, gpuCall(t, app, "DELETE", "/api/providers/acp-engines/lab-agent", nil, nil), "delete custom acp engine")

	// 4. P0-2 (Side Chat) & P1-2 (Zero-Wakeup Notes + Idempotency) on real session s2
	sid := s2.ID

	// Stub assistant config + sideAskCompleter so we verify the full HTTP flow without network.
	t.Setenv("DEEPSEEK_API_KEY", "sk-test-sideask")
	origCompleter := sideAskCompleter
	sideAskCompleter = func(_ context.Context, sysPrompt string, _ []chat.SideAskTurn, q string, _ *pyjson.Object, _ int, _ int) (string, string, int64, error) {
		if !strings.Contains(sysPrompt, "You have NO tools") || !strings.Contains(sysPrompt, sid) {
			t.Errorf("unexpected side-ask system prompt: %s", sysPrompt)
		}
		return "Read-only answer to: " + q, "deepseek-chat", 42, nil
	}
	t.Cleanup(func() { sideAskCompleter = origCompleter })

	saRes := mustOK(t, gpuCall(t, app, "POST", "/api/agent-sessions/"+sid+"/side-ask", map[string]any{
		"question": "What is this session doing?",
	}, nil), "post side-ask")
	if saRes.body["read_only"] != true {
		t.Fatalf("expected read_only=true, got %s", saRes.raw)
	}
	saList := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions/"+sid+"/side-asks", nil, nil), "get side-asks")
	if len(saList.body["items"].([]any)) != 1 {
		t.Fatalf("expected 1 side-ask item, got %s", saList.raw)
	}

	// Zero-wakeup notes via Web UI endpoint & Agent peer endpoint with idempotency_key.
	n1 := mustOK(t, gpuCall(t, app, "POST", "/api/agent-sessions/"+sid+"/notes", map[string]any{
		"body":            "Remember to run go test -race next time.",
		"idempotency_key": "note-race-1",
	}, nil), "post note")
	if n1.body["woken"] != false || n1.body["deduplicated"] != false {
		t.Fatalf("unexpected first note response: %s", n1.raw)
	}
	n1Dup := mustOK(t, gpuCall(t, app, "POST", "/api/agent-sessions/"+sid+"/notes", map[string]any{
		"body":            "Remember to run go test -race next time.",
		"idempotency_key": "note-race-1",
	}, nil), "duplicate note")
	if n1Dup.body["deduplicated"] != true {
		t.Fatalf("expected deduplicated=true on repeated idempotency_key: %s", n1Dup.raw)
	}

	// Agent peer message with delivery_mode="note" must NOT wake the stopped session.
	peerNote := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/sessions/"+sid+"/message", map[string]any{
		"body":            "Peer background hint from sibling agent.",
		"kind":            "fyi",
		"delivery_mode":   "note",
		"idempotency_key": "peer-k-1",
	}, agent), "agent peer note")
	del := peerNote.body["delivery"].(map[string]any)
	if del["delivery_mode"] != "note" || del["woken"] != false {
		t.Fatalf("expected zero-wakeup peer note delivery, got %s", peerNote.raw)
	}
	peerNoteDup := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/sessions/"+sid+"/message", map[string]any{
		"body":            "Peer background hint from sibling agent.",
		"kind":            "fyi",
		"delivery_mode":   "note",
		"idempotency_key": "peer-k-1",
	}, agent), "agent peer note dup")
	if peerNoteDup.body["deduplicated"] != true {
		t.Fatalf("expected deduplicated=true on peer retry, got %s", peerNoteDup.raw)
	}
}
