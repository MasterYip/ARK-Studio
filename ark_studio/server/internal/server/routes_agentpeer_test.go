// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"
	"testing"
)

func TestAgentPeerSessionsOwnershipAndMessaging(t *testing.T) {
	t.Parallel()
	w := newJobWakeApp(t)
	s1 := w.startSession(t, "hello")
	s2 := w.startSession(t, "hello")
	h1 := agentAs(w.app, s1.ID, "")
	h2 := agentAs(w.app, s2.ID, "")

	// 1. Peer discovery: GET /api/agent/v1/sessions lists sibling sessions in the same project.
	list := gpuCall(t, w.app, "GET", "/api/agent/v1/sessions", nil, h1)
	if list.code != 200 {
		t.Fatalf("list peer sessions: %d %s", list.code, list.raw)
	}
	if list.body["self_session"] != s1.ID {
		t.Fatalf("self_session = %v, want %s", list.body["self_session"], s1.ID)
	}
	sessArr, _ := list.body["sessions"].([]any)
	if len(sessArr) != 2 {
		t.Fatalf("expected 2 peer sessions, got %d: %s", len(sessArr), list.raw)
	}

	// 2. Ownership visibility in /context, /units/{id}, and ownership_warning on cross-session edit.
	uid := agentUnit(t, w.app, h1, map[string]any{"type": "task", "title": "Owned by S1", "status": "active"})
	ctx2 := gpuCall(t, w.app, "GET", "/api/agent/v1/context", nil, h2)
	if ctx2.code != 200 {
		t.Fatalf("context: %d %s", ctx2.code, ctx2.raw)
	}
	foundOwned := false
	for _, raw := range ctx2.body["active_tasks"].([]any) {
		item := raw.(map[string]any)
		if item["uid"] == uid {
			foundOwned = true
			if item["owner_session"] != s1.ID || item["owner_session_alive"] != true || item["owned_by_you"] != false {
				t.Fatalf("context ownership mismatch: %v", item)
			}
		}
	}
	if !foundOwned {
		t.Fatalf("expected %s in active_tasks: %s", uid, ctx2.raw)
	}
	if peers, _ := ctx2.body["active_sessions"].([]any); len(peers) != 2 {
		t.Fatalf("expected active_sessions in context, got %v", ctx2.body["active_sessions"])
	}

	uGet := gpuCall(t, w.app, "GET", "/api/agent/v1/units/"+uid, nil, h2)
	if uGet.code != 200 {
		t.Fatalf("get unit: %d %s", uGet.code, uGet.raw)
	}
	uObj := uGet.body["unit"].(map[string]any)
	if uObj["owner_session"] != s1.ID || uObj["owner_session_alive"] != true || uObj["owned_by_you"] != false {
		t.Fatalf("unit ownership mismatch: %v", uObj)
	}

	// Session s2 edits s1's active unit -> succeeds non-breakingly with ownership_warning.
	uEdit := gpuCall(t, w.app, "POST", "/api/agent/v1/units/"+uid, map[string]any{"body": "touched by s2"}, h2)
	if uEdit.code != 200 {
		t.Fatalf("edit unit: %d %s", uEdit.code, uEdit.raw)
	}
	warn, _ := uEdit.body["ownership_warning"].(string)
	if !strings.Contains(warn, s1.ID) || !strings.Contains(warn, "/api/agent/v1/sessions/"+s1.ID+"/message") {
		t.Fatalf("expected ownership_warning naming %s, got %q", s1.ID, warn)
	}

	// 3. Controlled cross-session messaging: s1 -> s2 handoff.
	send1 := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s2.ID+"/message", map[string]any{
		"body": "Please pick up " + uid + " on your module.",
		"kind": "handoff",
		"unit": uid,
	}, h1)
	if send1.code != 200 {
		t.Fatalf("peer message s1->s2: %d %s", send1.code, send1.raw)
	}
	deliv := send1.body["delivery"].(map[string]any)
	if deliv["target_session"] != s2.ID || deliv["hop"] != float64(1) || deliv["kind"] != "handoff" {
		t.Fatalf("unexpected delivery payload: %v", deliv)
	}
	waitUntil(t, "s2 receives peer envelope", func() bool {
		out := stdoutOf(t, w.app, s2.ID)
		return strings.Contains(out, "[ARK PEER MESSAGE | from session "+s1.ID) && strings.Contains(out, "Please pick up "+uid)
	})
	waitUntil(t, "s2 rests after peer message", func() bool {
		return w.app.Sessions.MetaValue(s2, "turn_state") == "waiting"
	})

	// 4. Guards: self-message & secret rejection.
	selfMsg := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s1.ID+"/message", map[string]any{"body": "hi self"}, h1)
	if selfMsg.code != 400 {
		t.Fatalf("expected 400 for self-message, got %d %s", selfMsg.code, selfMsg.raw)
	}
	secretMsg := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s2.ID+"/message", map[string]any{"body": "use sk-ant-api03-abcdefghijklmnopqrstuvwxyz123456"}, h1)
	if secretMsg.code != 400 {
		t.Fatalf("expected 400 for secret in peer message, got %d %s", secretMsg.code, secretMsg.raw)
	}

	// 5. Loop-guard (max 2 hops): s2 replies to s1 (hop 2 OK), then s1 bouncing back to s2 is blocked (hop 3 -> 429 PEER_LOOP_GUARD).
	reply2 := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s1.ID+"/message", map[string]any{
		"body": "Got it, taking over.",
		"kind": "message",
	}, h2)
	if reply2.code != 200 {
		t.Fatalf("hop 2 s2->s1 should succeed: %d %s", reply2.code, reply2.raw)
	}
	if reply2.body["delivery"].(map[string]any)["hop"] != float64(2) {
		t.Fatalf("expected hop=2, got %v", reply2.body["delivery"])
	}
	waitUntil(t, "s1 receives hop 2", func() bool {
		return strings.Contains(stdoutOf(t, w.app, s1.ID), "No reply needed; do not send a peer message back")
	})
	bounce3 := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s2.ID+"/message", map[string]any{
		"body": "Thanks again!",
	}, h1)
	errCode := func(r gpuReply) string {
		if e, ok := r.body["error"].(map[string]any); ok {
			if c, ok := e["code"].(string); ok {
				return c
			}
		}
		return ""
	}
	if bounce3.code != 429 || errCode(bounce3) != "PEER_LOOP_GUARD" {
		t.Fatalf("hop 3 must trigger PEER_LOOP_GUARD (429), got %d %s", bounce3.code, bounce3.raw)
	}

	// 6. Closed session rejected (409 SESSION_CLOSED).
	if _, err := w.app.Sessions.Close(s2.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "s2 closed", func() bool { return !w.app.Sessions.IsActive(s2) })
	closedRes := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s2.ID+"/message", map[string]any{"body": "still there?"}, h1)
	if closedRes.code != 409 {
		t.Fatalf("closed target session must return 409, got %d %s", closedRes.code, closedRes.raw)
	}
}

func TestAgentPeerMessagingRateLimit(t *testing.T) {
	t.Parallel()
	w := newJobWakeApp(t)
	s1 := w.startSession(t, "hello")
	s2 := w.startSession(t, "hello")
	h1 := agentAs(w.app, s1.ID, "")

	for i := 1; i <= peerMaxPerPair; i++ {
		r := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s2.ID+"/message", map[string]any{
			"body": "FYI update",
			"kind": "fyi",
		}, h1)
		if r.code != 200 {
			t.Fatalf("message %d should succeed: %d %s", i, r.code, r.raw)
		}
	}
	over := gpuCall(t, w.app, "POST", "/api/agent/v1/sessions/"+s2.ID+"/message", map[string]any{
		"body": "one too many",
		"kind": "fyi",
	}, h1)
	overCode := ""
	if e, ok := over.body["error"].(map[string]any); ok {
		overCode, _ = e["code"].(string)
	}
	if over.code != 429 || overCode != "PEER_RATE_LIMITED" {
		t.Fatalf("expected 429 PEER_RATE_LIMITED on %dth message, got %d %s", peerMaxPerPair+1, over.code, over.raw)
	}
}
