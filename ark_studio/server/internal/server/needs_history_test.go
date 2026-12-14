// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: GET /api/needs/history (store/needshistory.go): replies,
// mentions and assignments the person dealt with, per person.

import (
	"context"
	"fmt"
	"testing"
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
