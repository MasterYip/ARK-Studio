// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Review requests over HTTP (Go only, routes_reviews.go): review_note on
// the agent and web unit writes, GET .../review, review groups and the
// agent update feed items for them.

import (
	"strconv"
	"strings"
	"testing"
)

func TestReviewNoteRoundTrip(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Reviews", "")
	agent := agentHeaders(app)
	created := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units",
		map[string]any{"type": "experiment", "title": "Ablation", "body": "# Results\nacc 0.5"}, agent), "create")
	uid := created.body["unit"].(map[string]any)["uid"].(string)
	// Agent API: status review with a note; a bad anchor comes back as a warning.
	r := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid,
		map[string]any{"status": "review", "review_note": "See [Results](#results) and [x](#missing)"}, agent), "review")
	warnings, _ := r.body["review_warnings"].([]any)
	if len(warnings) != 1 || !strings.Contains(warnings[0].(map[string]any)["problem"].(string), "missing") {
		t.Fatalf("warnings: %s", r.raw)
	}
	// Not in review: rejected.
	other := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "note", "title": "n"}, agent), "other")
	ouid := other.body["unit"].(map[string]any)["uid"].(string)
	if r := gpuCall(t, app, "POST", "/api/agent/v1/units/"+ouid, map[string]any{"review_note": "x"}, agent); r.code != 400 {
		t.Fatalf("note without review: %d %s", r.code, r.raw)
	}
	// The project payload's needs_you item carries it.
	p := mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, nil), "project")
	var item map[string]any
	for _, it := range p.body["needs_you"].([]any) {
		if it.(map[string]any)["uid"] == uid {
			item = it.(map[string]any)
		}
	}
	if item == nil || item["review_round"] != float64(1) || !strings.Contains(item["review_note"].(string), "Results") {
		t.Fatalf("needs item: %v", item)
	}
	// Web API: a person edits the note; GET /api/units/{uid}/review and the agent variant.
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uid, map[string]any{"review_note": "Only the table"}, nil), "web note")
	for _, path := range []string{"/api/units/" + uid + "/review", "/api/agent/v1/units/" + uid + "/review"} {
		var headers map[string]string
		if strings.Contains(path, "/agent/") {
			headers = agent
		}
		info := mustOK(t, gpuCall(t, app, "GET", path, nil, headers), path)
		if info.body["note"] != "Only the table" || info.body["round"] != float64(1) || info.body["in_review"] != true {
			t.Fatalf("%s: %s", path, info.raw)
		}
	}
}

func TestReviewGroupRoutes(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Groups", "")
	agent := agentHeaders(app)
	var uids []string
	for _, title := range []string{"Claim A", "Claim B"} {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units",
			map[string]any{"type": "evidence", "title": title, "body": "# Claim\n" + title}, agent), "create")
		uids = append(uids, r.body["unit"].(map[string]any)["uid"].(string))
	}
	feed := updatesCall(t, app, "")
	cursor := feed.body["cursor"].(string)
	// One member: rejected with a pointer to review_note.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{"title": "x", "members": []any{uids[0]}}, agent); r.code != 400 ||
		!strings.Contains(r.raw, "review_note") {
		t.Fatalf("single member: %d %s", r.code, r.raw)
	}
	if r := gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{"members": uids}, agent); r.code != 400 {
		t.Fatalf("no title: %d %s", r.code, r.raw)
	}
	r := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title": "Delivery 1", "summary": "Two claims", "review_note": "[A](" + uids[0] + "#claim) and media:999",
		"members": []any{map[string]any{"uid": uids[0], "note": "[claim](#claim)"}, uids[1]}}, agent), "create group")
	group := r.body["review"].(map[string]any)
	ref := group["id"].(string)
	if len(r.body["warnings"].([]any)) != 1 {
		t.Fatalf("warnings (media 999): %s", r.raw)
	}
	// Agents may not decide.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/reviews/"+ref, map[string]any{"action": "accept"}, agent); r.code != 403 {
		t.Fatalf("agent decide: %d %s", r.code, r.raw)
	}
	// The person comments and sends one member back.
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+ref+"/comments", map[string]any{"body": "Which seed?"}, nil), "comment")
	out := mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+ref+"/decide", map[string]any{
		"action": "accept", "note": "B lacks a baseline", "members": map[string]any{uids[1]: "send_back"}}, nil), "decide")
	if out.body["review"].(map[string]any)["status"] != "sent-back" {
		t.Fatalf("decide: %s", out.raw)
	}
	kinds := itemKinds(updatesCall(t, app, "?since="+cursor))
	joined := strings.Join(kinds, ",")
	if !strings.Contains(joined, "comment") || !strings.Contains(joined, "sent_back") {
		t.Fatalf("feed kinds: %v", kinds)
	}
	// Resubmit, accept the rest: the group is gone.
	if r := gpuCall(t, app, "POST", "/api/agent/v1/reviews/"+ref, map[string]any{"status": "review"}, agent); r.code != 422 ||
		!strings.Contains(r.raw, "REVIEW_NOTE_REQUIRED") {
		t.Fatalf("resubmit without a note: %d %s", r.code, r.raw)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews/"+ref, map[string]any{"status": "review",
		"review_note": "Added the baseline to [B](" + uids[1] + "#claim) as asked."}, agent), "resubmit")
	done := mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+ref+"/decide", map[string]any{"action": "accept"}, nil), "accept")
	if done.body["closed"] != true {
		t.Fatalf("accept all: %s", done.raw)
	}
	if r := gpuCall(t, app, "GET", "/api/reviews/"+ref, nil, nil); r.code == 200 {
		t.Fatalf("closed group still there: %s", r.raw)
	}
	list := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/reviews", nil, agent), "list")
	if len(list.body["reviews"].([]any)) != 0 {
		t.Fatalf("list: %s", list.raw)
	}
	// Never a unit: search and the graph do not know it.
	if s := gpuCall(t, app, "GET", "/api/units?q=Delivery", nil, nil); strings.Contains(s.raw, "Delivery 1") {
		t.Fatalf("listed as unit: %s", s.raw)
	}
}

// TestReviewGroupCommentsPersistAndSearchAfterClose (T-0997, P12 standing gate)
// verifies end-to-end HTTP persistence of review group comments and acceptance
// notes on members[0], single agentwatch delivery, and full-text discovery via
// /api/search/nodes after the review group closes.
func TestReviewGroupCommentsPersistAndSearchAfterClose(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "RGCommentPersist", "")
	agent := agentHeaders(app)

	mk := func(kind, title string) string {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
			"type": kind, "title": title, "body": "## Details\nok",
		}, agent), "create "+title)
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	u1 := mk("task", "Main Delivery Task")
	u2 := mk("artifact", "Supporting Report")

	rgRes := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title":       "T-0997 Persistent Comments Batch",
		"summary":     "Check persistence on members[0]",
		"review_note": "Inspect [Details](" + u1 + "#details)",
		"members":     []string{u1, u2},
	}, agent), "create group")
	rgID := rgRes.body["review"].(map[string]any)["id"].(string)
	cursor := updatesCall(t, app, "").body["cursor"].(string)

	// 1. Human comments on review group -> lands on u1, triggers single agent update.
	cmtRes := mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/comments", map[string]any{
		"body": "Keep_Unique_Token_Alpha997 for post-merge audit",
	}, nil), "rg comment")
	cmts := cmtRes.body["review"].(map[string]any)["comments"].([]any)
	if len(cmts) != 1 {
		t.Fatalf("expected 1 comment in review payload, got %s", cmtRes.raw)
	}
	cid := int64(cmts[0].(map[string]any)["id"].(float64))

	upd := updatesCall(t, app, "?since="+cursor)
	updItems := upd.body["items"].([]any)
	commentUpdates := 0
	for _, raw := range updItems {
		it := raw.(map[string]any)
		if it["kind"] == "comment" {
			commentUpdates++
			if it["uid"] != u1 {
				t.Fatalf("expected agent update uid=%s, got %v", u1, it)
			}
			rev, _ := it["review"].(map[string]any)
			if rev == nil || rev["id"] != rgID {
				t.Fatalf("expected review context %s on comment update, got %v", rgID, it)
			}
		}
	}
	if commentUpdates != 1 {
		t.Fatalf("expected exactly 1 comment wakeup, got %d (%s)", commentUpdates, upd.raw)
	}

	// 2. Resolve comment via review group endpoint, then accept with note -> group closes.
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/comments/"+strconv.FormatInt(cid, 10)+"/resolve", map[string]any{
		"resolved": true,
	}, nil), "resolve rg comment")

	done := mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/decide", map[string]any{
		"action": "accept",
		"note":   "Accept_Unique_Note_Beta997 deploy now",
	}, nil), "accept group")
	if done.body["closed"] != true {
		t.Fatalf("expected closed=true, got %s", done.raw)
	}

	// 3. After group closure, comments + accept note remain on u1 with review_group_id=rgID.
	u1Res := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+u1, nil, nil), "get u1 after close")
	u1Cmts := u1Res.body["unit"].(map[string]any)["comments"].([]any)
	if len(u1Cmts) != 2 {
		t.Fatalf("expected 2 comments persisted on %s after close, got %d: %s", u1, len(u1Cmts), u1Res.raw)
	}
	for _, raw := range u1Cmts {
		m := raw.(map[string]any)
		if m["review_group_id"] != rgID {
			t.Fatalf("expected review_group_id=%s on %v", rgID, m)
		}
	}

	// 4. Both the discussion comment and acceptance note are discoverable via /api/search/nodes.
	for _, q := range []string{"Keep_Unique_Token_Alpha997", "Accept_Unique_Note_Beta997"} {
		sres := mustOK(t, gpuCall(t, app, "GET", "/api/search/nodes?q="+q, nil, nil), "search "+q)
		if !strings.Contains(sres.raw, u1) {
			t.Fatalf("expected /api/search/nodes?q=%s to match %s, got %s", q, u1, sres.raw)
		}
	}
}

func TestReviewKindHTTPRoutes(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "ReviewKind", "")
	agent := agentHeaders(app)
	cursor := updatesCall(t, app, "").body["cursor"].(string)

	// 1. Single task submitted for plan approval over agent API.
	c1 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "Plan A", "body": "# Plan\nstep 1", "status": "review",
		"review_kind": "approval", "review_note": "Approve [Plan](#plan) before starting.",
	}, agent), "create approval task")
	u1 := c1.body["unit"].(map[string]any)["uid"].(string)
	if c1.body["unit"].(map[string]any)["review_kind"] != "approval" {
		t.Fatalf("unit review_kind = %v", c1.body["unit"])
	}

	// Visible in /api/project needs_you, /api/units/<uid>/review, and /api/me/board.
	p := mustOK(t, gpuCall(t, app, "GET", "/api/project", nil, nil), "project")
	var found map[string]any
	for _, it := range p.body["needs_you"].([]any) {
		if m := it.(map[string]any); m["uid"] == u1 {
			found = m
		}
	}
	if found == nil || found["review_kind"] != "approval" {
		t.Fatalf("needs_you item = %v", found)
	}
	rev := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+u1+"/review", nil, nil), "unit review")
	if rev.body["review_kind"] != "approval" {
		t.Fatalf("unit review_kind = %v", rev.body)
	}
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, nil), "me/board")
	projs := board.body["projects"].([]any)
	var boardFound map[string]any
	for _, pr := range projs {
		groups := pr.(map[string]any)["groups"].(map[string]any)
		for _, it := range groups["review"].([]any) {
			if m := it.(map[string]any); m["uid"] == u1 {
				boardFound = m
			}
		}
	}
	if boardFound == nil || boardFound["review_kind"] != "approval" {
		t.Fatalf("me/board review item = %v", boardFound)
	}

	// 2. Approval review group: approving moves members to active, not done.
	c2 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "Plan B", "body": "# Plan\nstep 2", "status": "open",
	}, agent), "create open task")
	u2 := c2.body["unit"].(map[string]any)["uid"].(string)
	rg := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title": "Plan approval batch", "review_kind": "approval",
		"review_note": "Approve [Plan A](" + u1 + "#plan) and [Plan B](" + u2 + "#plan).",
		"members":     []any{u1, u2},
	}, agent), "create approval group")
	ref := rg.body["review"].(map[string]any)["id"].(string)
	if rg.body["review"].(map[string]any)["review_kind"] != "approval" {
		t.Fatalf("group review_kind = %v", rg.body["review"])
	}
	dec := mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+ref+"/decide", map[string]any{
		"action": "accept", "note": "Go ahead",
	}, nil), "approve group")
	if dec.body["closed"] != true || dec.body["review"].(map[string]any)["review_kind"] != "approval" {
		t.Fatalf("decide reply = %s", dec.raw)
	}
	for _, uid := range []string{u1, u2} {
		u := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+uid, nil, nil), "get "+uid)
		if got := u.body["unit"].(map[string]any)["status"]; got != "active" {
			t.Fatalf("%s status after approval = %v, want active", uid, got)
		}
	}
	upd := updatesCall(t, app, "?since="+cursor)
	if !strings.Contains(upd.raw, "approved review group") || !strings.Contains(upd.raw, `"review_kind": "approval"`) {
		t.Fatalf("agentwatch approval update missing fields: %s", upd.raw)
	}
}

// T-0573: Partial send-back followed by unit resubmission or group resubmission
// immediately invalidates /api/me/board cache (no 4s stale window) and surfaces
// the reopened approval review group on /api/me/board without ?fresh=1.
func TestReviewGroupPartialSendBackInvalidatesBoardCache(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "GroupCache", "")
	agent := agentHeaders(app)

	c1 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "File A", "body": "# Plan\nA v1", "status": "open",
	}, agent), "create A")
	u1 := c1.body["unit"].(map[string]any)["uid"].(string)
	c2 := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "File B", "body": "# Plan\nB v1", "status": "open",
	}, agent), "create B")
	u2 := c2.body["unit"].(map[string]any)["uid"].(string)

	rg := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/reviews", map[string]any{
		"title": "Two-file plan approval", "review_kind": "approval",
		"review_note": "Check [A](" + u1 + "#plan) and [B](" + u2 + "#plan).",
		"members":     []any{u1, u2},
	}, agent), "create group")
	ref := rg.body["review"].(map[string]any)["id"].(string)

	// Partial send-back: accept u1, send back u2.
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+ref+"/decide", map[string]any{
		"action": "accept", "note": "Revise B", "members": map[string]any{u2: "send_back"},
	}, nil), "partial send-back")

	// Prime /api/me/board cache while group is sent-back (should NOT contain ref).
	b1 := mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, nil), "me/board while sent-back")
	if strings.Contains(b1.raw, ref) {
		t.Fatalf("sent-back group should not appear in /api/me/board: %s", b1.raw)
	}

	// Agent revises u2 and only patches u2 to status=review (no review_kind, no explicit group resubmit).
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+u2, map[string]any{
		"body": "# Plan\nB v2 revised", "status": "review", "review_note": "Revised [Plan](#plan) as requested.",
	}, agent), "resubmit u2")

	// Immediately read /api/me/board WITHOUT ?fresh=1 (within 4s boardCacheTTL):
	// cache must have been invalidated and RG must reappear as approval!
	b2 := mustOK(t, gpuCall(t, app, "GET", "/api/me/board", nil, nil), "me/board after resubmit")
	var found map[string]any
	for _, pr := range b2.body["projects"].([]any) {
		groups := pr.(map[string]any)["groups"].(map[string]any)
		for _, it := range groups["review"].([]any) {
			if m := it.(map[string]any); m["uid"] == ref {
				found = m
			}
		}
	}
	if found == nil || found["review_kind"] != "approval" || found["kind"] != "review_group" {
		t.Fatalf("reopened approval group missing from cached /api/me/board: %s", b2.raw)
	}
}
