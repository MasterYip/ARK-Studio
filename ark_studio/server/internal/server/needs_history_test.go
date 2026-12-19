// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: GET /api/needs/history (store/needshistory.go): replies,
// mentions and assignments the person dealt with, per person.

import (
	"context"
	"fmt"
	"testing"
	"time"

	"arkstudio/go/internal/platform/clock"
)

func TestNeedsHistory(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projectID, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	as := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = projectID
		return h
	}
	owner, ana := as("owner"), as("ana")
	unit := func(who map[string]string, body map[string]any) string {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/units", body, who), "create")
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	uid := unit(owner, map[string]any{"type": "task", "title": "Baseline", "body": "x", "tags": []any{"branch:sim/real"}})
	comment := func(who map[string]string, body string, replyTo any) float64 {
		payload := map[string]any{"body": body, "kind": "comment"}
		if replyTo != nil {
			payload["reply_to"] = replyTo
		}
		res := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", payload, who), "comment "+body)
		return res.body["comment"].(map[string]any)["id"].(float64)
	}
	history := func(who map[string]string) map[string]map[string]any {
		items := mustOK(t, gpuCall(t, app, "GET", "/api/needs/history", nil, who), "history").body["items"].([]any)
		out := map[string]map[string]any{}
		for _, it := range items {
			m := it.(map[string]any)
			out[m["key"].(string)] = m
		}
		return out
	}
	root := comment(owner, "Is the baseline fixed?", nil)
	answered := comment(ana, "Yes, see run-12.", root)
	readOne := comment(ana, "Also run-13.", root)
	_ = readOne
	mention := comment(ana, "@owner please check the plots", nil)
	assigned := unit(ana, map[string]any{"type": "task", "title": "Collect grasps", "assignee": "owner"})
	if h := history(owner); len(h) != 0 {
		t.Fatalf("nothing handled yet: %v", h)
	}
	// Owner answers the thread: both replies on it are answered.
	comment(owner, "Thanks.", answered)
	// Read the mention, clear the assignment.
	mKey, aKey := fmt.Sprintf("m:%d", int64(mention)), "a:"+assigned
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{mKey}}, owner), "read mention")
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"clear": []any{aKey}}, owner), "clear assignment")
	// Opening the Needs you list (the watermark) keeps the mention read.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"all": true, "items": []any{"u:" + uid}}, owner), "list seen")
	for _, it := range mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, owner), "replies").body["items"].([]any) {
		if m := it.(map[string]any); m["key"] == mKey && m["new"] != false {
			t.Fatalf("mention unread again after the list was seen: %v", m)
		}
	}
	h := history(owner)
	rKey := fmt.Sprintf("c:%d", int64(answered))
	if h[rKey]["state"] != "answered" || h[rKey]["kind"] != "reply" || h[rKey]["who"] != "ana" || h[rKey]["uid"] != uid {
		t.Fatalf("answered reply: %v", h[rKey])
	}
	if lines := h[rKey]["lines"].([]any); len(lines) != 1 || lines[0] != "sim/real" {
		t.Fatalf("lines: %v", h[rKey]["lines"])
	}
	// The other reply was not answered (owner answered the first one): it still waits.
	if _, ok := h[fmt.Sprintf("c:%d", int64(readOne))]; ok {
		t.Fatalf("unanswered, unread reply listed: %v", h)
	}
	if h[mKey]["state"] != "read" || h[mKey]["kind"] != "mention" || h[mKey]["at"] == "" {
		t.Fatalf("mention: %v", h[mKey])
	}
	if h[aKey]["state"] != "cleared" || h[aKey]["kind"] != "assigned" || h[aKey]["who"] != "ana" {
		t.Fatalf("assignment: %v", h[aKey])
	}
	// Per person: ana has none of these.
	if hb := history(ana); len(hb) != 0 {
		t.Fatalf("ana history: %v", hb)
	}
	// A unit assigned and closed counts as done.
	done := unit(ana, map[string]any{"type": "task", "title": "Label set", "assignee": "owner"})
	if _, ok := history(owner)["a:"+done]; ok {
		t.Fatal("open assignment listed")
	}
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+done, map[string]any{"status": "done"}, owner), "done")
	if got := history(owner)["a:"+done]; got["state"] != "done" {
		t.Fatalf("done assignment: %v", got)
	}
	// T-0653: read mentions report action_at = reply time (since), not mark-read time;
	// answered replies report action_at = user's reply time (at).
	if h[mKey]["action_at"] != h[mKey]["since"] {
		t.Fatalf("read mention action_at should match reply since: got %v want %v", h[mKey]["action_at"], h[mKey]["since"])
	}
	if h[rKey]["action_at"] != h[rKey]["at"] {
		t.Fatalf("answered reply action_at should match user answer at: got %v want %v", h[rKey]["action_at"], h[rKey]["at"])
	}

	// T-0653: accepted/decided units expose outcome_at pinned to the user's decision/acceptance
	// timestamp even when a subsequent edit changes updated_at.
	revUID := unit(ana, map[string]any{"type": "task", "title": "Accept timing", "body": "v1", "status": "review"})
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+revUID, map[string]any{"status": "done"}, owner), "accept")
	list1 := mustOK(t, gpuCall(t, app, "GET", "/api/units?tags=needs:accepted&slim=1", nil, owner), "list accepted 1")
	var firstOutcome string
	for _, raw := range list1.body["items"].([]any) {
		m := raw.(map[string]any)
		if m["uid"] == revUID {
			firstOutcome, _ = m["outcome_at"].(string)
		}
	}
	if firstOutcome == "" {
		t.Fatalf("accepted unit missing outcome_at: %v", list1.body["items"])
	}
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+revUID, map[string]any{"body": "v2 post-accept edit"}, ana), "post-accept edit")
	list2 := mustOK(t, gpuCall(t, app, "GET", "/api/units?tags=needs:accepted&slim=1", nil, owner), "list accepted 2")
	var secondOutcome string
	for _, raw := range list2.body["items"].([]any) {
		m := raw.(map[string]any)
		if m["uid"] == revUID {
			secondOutcome, _ = m["outcome_at"].(string)
		}
	}
	if secondOutcome != firstOutcome {
		t.Fatalf("outcome_at drifted after non-outcome body edit: %q -> %q", firstOutcome, secondOutcome)
	}
}

func TestNeedsHistoryReviewGroupsAndOutcomeSort(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	ownerID, _ := app.Org.UserIDFor(ctx, "owner")
	anaID, _ := app.Org.UserIDFor(ctx, "ana")
	if err := app.Org.SetProjectGrant(ctx, projectID, anaID, "write", ownerID); err != nil {
		t.Fatal(err)
	}
	as := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = projectID
		return h
	}
	owner, ana := as("owner"), as("ana")
	unit := func(who map[string]string, body map[string]any) string {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/units", body, who), "create")
		return r.body["unit"].(map[string]any)["uid"].(string)
	}

	// 1. P6-style review group: members are active/open (NOT status=review).
	mTask := unit(ana, map[string]any{"type": "task", "title": "Group task", "status": "active", "body": "# Report\nDetails", "tags": []any{"branch:review/hist"}})
	mArt := unit(ana, map[string]any{"type": "artifact", "title": "Group artifact", "status": "active", "body": "# Proof\nDone", "tags": []any{"branch:review/hist"}})
	rgRes := mustOK(t, gpuCall(t, app, "POST", "/api/reviews", map[string]any{
		"title":       "Delivery RG-1",
		"review_note": "Check [Report](" + mTask + "#report) and [Proof](" + mArt + "#proof).",
		"members":     []any{mTask, mArt},
	}, ana), "create review group")
	rgID := rgRes.body["review"].(map[string]any)["id"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rgID+"/decide", map[string]any{
		"action": "accept",
		"note":   "Looks solid",
	}, owner), "accept review group")

	// Both P6 non-review members must now carry needs:accepted and outcome_at.
	for _, uid := range []string{mTask, mArt} {
		got := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+uid, nil, owner), "get "+uid).body["unit"].(map[string]any)
		foundTag := false
		for _, rawTag := range got["tags"].([]any) {
			if rawTag == "needs:accepted" {
				foundTag = true
			}
		}
		if !foundTag {
			t.Fatalf("%s missing needs:accepted tag after review-group accept: %v", uid, got["tags"])
		}
	}

	// 2. Partial send-back + open decision member must NOT lose its pending needs:decision tag.
	pAcc := unit(ana, map[string]any{"type": "task", "title": "Partial accept", "status": "active", "body": "# A\n1"})
	pBack := unit(ana, map[string]any{"type": "task", "title": "Partial back", "status": "active", "body": "# B\n2"})
	pDec := unit(ana, map[string]any{"type": "decision", "title": "Open choice", "status": "open", "body": "# C\nChoose"})
	rg2Res := mustOK(t, gpuCall(t, app, "POST", "/api/reviews", map[string]any{
		"title":       "Mixed RG-2",
		"review_note": "Check [A](" + pAcc + "#a), [B](" + pBack + "#b), [C](" + pDec + "#c).",
		"members":     []any{pAcc, pBack, pDec},
	}, ana), "create partial review group")
	rg2ID := rg2Res.body["review"].(map[string]any)["id"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/reviews/"+rg2ID+"/decide", map[string]any{
		"action":  "accept",
		"note":    "Need revision on B",
		"members": map[string]any{pBack: "send_back"},
	}, owner), "partial decide")

	// Open decision keeps needs:decision; pBack gets needs:sent-back.
	decUnit := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+pDec, nil, owner), "get open decision").body["unit"].(map[string]any)
	hasDecTag := false
	for _, rawTag := range decUnit["tags"].([]any) {
		if rawTag == "needs:decision" {
			hasDecTag = true
		}
		if rawTag == "needs:accepted" {
			t.Fatalf("open decision should not have pending needs:decision overwritten: %v", decUnit["tags"])
		}
	}
	if !hasDecTag {
		t.Fatalf("open decision lost needs:decision tag: %v", decUnit["tags"])
	}
	backUnit := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+pBack, nil, owner), "get sent-back").body["unit"].(map[string]any)
	hasSentBack := false
	for _, rawTag := range backUnit["tags"].([]any) {
		if rawTag == "needs:sent-back" {
			hasSentBack = true
		}
	}
	if !hasSentBack {
		t.Fatalf("sent-back review-group member missing needs:sent-back: %v", backUnit["tags"])
	}

	// 3. GET /api/needs/history exposes review_groups in top-level field without polluting items.
	hist := mustOK(t, gpuCall(t, app, "GET", "/api/needs/history", nil, owner), "needs history").body
	if items, _ := hist["items"].([]any); len(items) != 0 {
		t.Fatalf("review groups must not pollute legacy items array: %v", items)
	}
	rgs, ok := hist["review_groups"].([]any)
	if !ok || len(rgs) != 2 {
		t.Fatalf("expected 2 review_groups in history, got %v", hist["review_groups"])
	}
	byID := map[string]map[string]any{}
	for _, raw := range rgs {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}
	if byID[rgID]["state"] != "accepted" {
		t.Fatalf("RG-1 state = %v, want accepted", byID[rgID]["state"])
	}
	if byID[rg2ID]["state"] != "partial" {
		t.Fatalf("RG-2 state = %v, want partial", byID[rg2ID]["state"])
	}
	if mems, _ := byID[rgID]["members"].([]any); len(mems) != 2 {
		t.Fatalf("RG-1 members len = %d, want 2", len(mems))
	}

	// 4. GET /api/units?sort=outcome sorts and paginates by outcome_at, immune to later updated_at edits and unit id order.
	// Create laterAccepted (smaller id) before earlierAccepted (larger id), accept earlierAccepted first,
	// accept laterAccepted strictly later, then mutate earlierAccepted so its updated_at is the newest of all.
	laterAccepted := unit(ana, map[string]any{"type": "task", "title": "Newer accepted (smaller id)", "status": "review", "body": "# New\nv1"})
	earlierAccepted := unit(ana, map[string]any{"type": "task", "title": "Older accepted (larger id)", "status": "review", "body": "# Old\nv1"})
	baseTime := time.Now().UTC().Truncate(time.Second)
	t.Cleanup(func() { clock.SetReplay(nil) })
	t1 := baseTime.Add(2 * time.Second)
	clock.SetReplay(&t1)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+earlierAccepted, map[string]any{"status": "done"}, owner), "accept earlierAccepted")
	t2 := baseTime.Add(4 * time.Second)
	clock.SetReplay(&t2)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+laterAccepted, map[string]any{"status": "done"}, owner), "accept laterAccepted")
	t3 := baseTime.Add(6 * time.Second)
	clock.SetReplay(&t3)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+earlierAccepted, map[string]any{"body": "# Old\nv2 post-accept edit"}, ana), "edit earlierAccepted")
	clock.SetReplay(nil)

	page1 := mustOK(t, gpuCall(t, app, "GET", "/api/units?tags=needs:accepted&sort=outcome&limit=1&offset=0&slim=1", nil, owner), "outcome page 1").body
	p1Items := page1["items"].([]any)
	if len(p1Items) != 1 || p1Items[0].(map[string]any)["uid"] != laterAccepted {
		t.Fatalf("sort=outcome page 1 want %s, got %v", laterAccepted, p1Items)
	}
	page2 := mustOK(t, gpuCall(t, app, "GET", "/api/units?tags=needs:accepted&sort=outcome&limit=1&offset=1&slim=1", nil, owner), "outcome page 2").body
	p2Items := page2["items"].([]any)
	if len(p2Items) != 1 || p2Items[0].(map[string]any)["uid"] != earlierAccepted {
		t.Fatalf("sort=outcome page 2 want %s, got %v", earlierAccepted, p2Items)
	}
	// Verify default sort=updated would put earlierAccepted first (confirming sort=outcome actually changed order).
	updPage1 := mustOK(t, gpuCall(t, app, "GET", "/api/units?tags=needs:accepted&sort=updated&limit=1&offset=0&slim=1", nil, owner), "updated page 1").body
	updItems := updPage1["items"].([]any)
	if len(updItems) != 1 || updItems[0].(map[string]any)["uid"] != earlierAccepted {
		t.Fatalf("sort=updated control page 1 want %s, got %v", earlierAccepted, updItems)
	}
}
