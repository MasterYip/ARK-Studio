// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

// T-0376 (D-0181 Option A): cross-owner human action notifications via
// /api/needs/replies, /api/me/board, /api/notifications, and /api/needs/seen.
func TestCrossOwnerActionNotifications(t *testing.T) {
	t.Parallel()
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

	createUnit := func(who map[string]string, payload map[string]any) string {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/units", payload, who), "create unit")
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	replies := func(who map[string]string) []map[string]any {
		var out []map[string]any
		for _, raw := range mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, who), "replies").body["items"].([]any) {
			out = append(out, raw.(map[string]any))
		}
		return out
	}
	findByUID := func(list []map[string]any, uid string) []map[string]any {
		var out []map[string]any
		for _, it := range list {
			if it["uid"] == uid {
				out = append(out, it)
			}
		}
		return out
	}

	// 1. Cross-owner accept WITH comment.
	uAccept := createUnit(owner, map[string]any{
		"type": "task", "title": "Cross Accept", "body": "metrics", "status": "review",
	})
	cRes := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uAccept+"/comments", map[string]any{
		"body": "Great metrics, approved!", "kind": "accepted",
	}, ana), "accept comment")
	cAcceptID := int64(cRes.body["comment"].(map[string]any)["id"].(float64))
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uAccept, map[string]any{"status": "done"}, ana), "accept status")

	// 2. Cross-owner status-only accept (NO comment).
	uStatusOnly := createUnit(owner, map[string]any{
		"type": "task", "title": "Silent Accept", "body": "ok", "status": "review",
	})
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uStatusOnly, map[string]any{"status": "done"}, ana), "status-only accept")

	// 3. Cross-owner send_back WITH comment.
	uBack := createUnit(owner, map[string]any{
		"type": "task", "title": "Needs Fix", "body": "draft", "status": "review",
	})
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uBack+"/comments", map[string]any{
		"body": "Please add ablation", "kind": "sent_back",
	}, ana), "send_back comment")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uBack, map[string]any{"status": "active"}, ana), "send_back status")

	// 4. Cross-owner decide WITH comment.
	uDec := createUnit(owner, map[string]any{
		"type": "decision", "title": "Pick Arch", "body": "A vs B", "status": "open",
	})
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uDec+"/comments", map[string]any{
		"body": "Go with Option A", "kind": "decided",
	}, ana), "decided comment")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uDec, map[string]any{"status": "done"}, ana), "decided status")

	// 5. Self-action by owner must NOT notify owner.
	uSelf := createUnit(owner, map[string]any{
		"type": "task", "title": "My Own Review", "body": "ok", "status": "review",
	})
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uSelf+"/comments", map[string]any{
		"body": "Self accepted", "kind": "accepted",
	}, owner), "self comment")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uSelf, map[string]any{"status": "done"}, owner), "self status")

	// 6. Dedup with @owner mention in an accepted comment.
	uMention := createUnit(owner, map[string]any{
		"type": "task", "title": "Mention Accept", "body": "ok", "status": "review",
	})
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uMention+"/comments", map[string]any{
		"body": "@owner merged and accepted!", "kind": "accepted",
	}, ana), "mention accept comment")
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uMention, map[string]any{"status": "done"}, ana), "mention accept status")

	// Verify /api/needs/replies for owner.
	got := replies(owner)
	if len(findByUID(got, uSelf)) != 0 {
		t.Fatalf("self-action should not appear in /api/needs/replies: %v", findByUID(got, uSelf))
	}
	if items := findByUID(got, uMention); len(items) != 1 || items[0]["kind"] != "mention" {
		t.Fatalf("@owner accepted comment should dedup to 1 mention, got %v", items)
	}

	acceptItems := findByUID(got, uAccept)
	wantAcceptKey := fmt.Sprintf("op:%d", cAcceptID)
	if len(acceptItems) != 1 || acceptItems[0]["key"] != wantAcceptKey || acceptItems[0]["kind"] != "owner_notice" ||
		acceptItems[0]["action"] != "accepted" || acceptItems[0]["author"] != "ana" || acceptItems[0]["new"] != true {
		t.Fatalf("unexpected accept notice: %v", acceptItems)
	}

	silentItems := findByUID(got, uStatusOnly)
	if len(silentItems) != 1 || silentItems[0]["kind"] != "owner_notice" || silentItems[0]["action"] != "accepted" ||
		silentItems[0]["no_comment"] != true || !strings.HasPrefix(silentItems[0]["key"].(string), "op:") {
		t.Fatalf("unexpected status-only accept notice: %v", silentItems)
	}
	silentKey := silentItems[0]["key"].(string)

	backItems := findByUID(got, uBack)
	if len(backItems) != 1 || backItems[0]["kind"] != "owner_notice" || backItems[0]["action"] != "sent_back" {
		t.Fatalf("unexpected sent_back notice: %v", backItems)
	}
	decItems := findByUID(got, uDec)
	if len(decItems) != 1 || decItems[0]["kind"] != "owner_notice" || decItems[0]["action"] != "decided" {
		t.Fatalf("unexpected decided notice: %v", decItems)
	}

	// Collaborator ana gets zero notices for actions she performed.
	if anaGot := replies(ana); len(anaGot) != 0 {
		t.Fatalf("actor ana should get 0 notices, got %v", anaGot)
	}

	// Verify /api/notifications carries kind="reply" with id="op:<project>:<id>" and readable body.
	feed := readFeed(t, app, "", owner)
	byID := map[string]feedItem{}
	for _, it := range feed.Items {
		byID[it.ID] = it
	}
	notifAcceptID := fmt.Sprintf("op:%s:%d", projectID, cAcceptID)
	na, ok := byID[notifAcceptID]
	if !ok {
		t.Fatalf("expected notification %q in feed, got ids: %v", notifAcceptID, byID)
	}
	if na.Kind != "reply" || !strings.Contains(na.Body, "accepted "+uAccept) ||
		!strings.Contains(na.Body, "Great metrics") {
		t.Fatalf("unexpected accept notification payload: %+v", na)
	}
	silentSuffix := strings.TrimPrefix(silentKey, "op:")
	notifSilentID := fmt.Sprintf("op:%s:%s", projectID, silentSuffix)
	ns, ok := byID[notifSilentID]
	if !ok || ns.Kind != "reply" || !strings.Contains(ns.Body, "accepted "+uStatusOnly) {
		t.Fatalf("unexpected status-only notification payload: %+v (want id=%q)", ns, notifSilentID)
	}

	// Verify /api/me/board?fresh=1 includes owner_notice items under groups.reply.
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "board").body
	proj := board["projects"].([]any)[0].(map[string]any)
	boardReplies := proj["groups"].(map[string]any)["reply"].([]any)
	foundOnBoard := false
	for _, raw := range boardReplies {
		m := raw.(map[string]any)
		if m["key"] == wantAcceptKey && m["kind"] == "owner_notice" && m["action"] == "accepted" {
			foundOnBoard = true
		}
	}
	if !foundOnBoard {
		t.Fatalf("expected %s owner_notice on /api/me/board, got %v", wantAcceptKey, boardReplies)
	}

	// Verify /api/needs/seen marks op:<id> read and list watermark (all:true) preserves op: marks.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{
		"items": []any{wantAcceptKey, silentKey},
	}, owner), "mark op read")
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{
		"all": true,
	}, owner), "list watermark")

	afterSeen := replies(owner)
	if items := findByUID(afterSeen, uAccept); len(items) != 1 || items[0]["new"] != false {
		t.Fatalf("after marking read + list watermark, accept notice should stay new=false: %v", items)
	}
	if items := findByUID(afterSeen, uStatusOnly); len(items) != 1 || items[0]["new"] != false {
		t.Fatalf("after marking read + list watermark, status-only notice should stay new=false: %v", items)
	}
	// Notification feed drops read op:<id>.
	feedAfter := readFeed(t, app, "", owner)
	for _, it := range feedAfter.Items {
		if it.ID == notifAcceptID || it.ID == notifSilentID {
			t.Fatalf("read owner notice %s should drop from /api/notifications", it.ID)
		}
	}

	// Unopened restores new=true; clear removes it completely.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{
		"unopened": []any{wantAcceptKey},
	}, owner), "mark op unread")
	if items := findByUID(replies(owner), uAccept); len(items) != 1 || items[0]["new"] != true {
		t.Fatalf("unopened should restore new=true: %v", items)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{
		"clear": []any{wantAcceptKey},
	}, owner), "clear op")
	if items := findByUID(replies(owner), uAccept); len(items) != 0 {
		t.Fatalf("clear should hide owner notice: %v", items)
	}
}
