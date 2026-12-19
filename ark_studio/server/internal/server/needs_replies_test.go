// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: replies to a person's comments in Needs you and the notification
// feed (store/replies.go, project_reviews.go GET /api/needs/replies).

import (
	"context"
	"fmt"
	"testing"
)

func TestNeedsRepliesToPeople(t *testing.T) {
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
	r := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Baseline", "body": "x"}, owner), "create")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	comment := func(who map[string]string, body string, replyTo any) float64 {
		payload := map[string]any{"body": body, "kind": "comment"}
		if replyTo != nil {
			payload["reply_to"] = replyTo
		}
		res := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", payload, who), "comment "+body)
		return res.body["comment"].(map[string]any)["id"].(float64)
	}
	replies := func(who map[string]string) []any {
		return mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, who), "replies").body["items"].([]any)
	}
	root := comment(owner, "Is the **baseline** fixed?", nil)
	if got := replies(owner); len(got) != 0 {
		t.Fatalf("no reply yet: %v", got)
	}
	reply := comment(ana, "Yes, see `run-12`.", root)
	got := replies(owner)
	if len(got) != 1 {
		t.Fatalf("owner replies: %v", got)
	}
	item := got[0].(map[string]any)
	key := fmt.Sprintf("c:%d", int64(reply))
	if item["key"] != key || item["uid"] != uid || item["author"] != "ana" || item["new"] != true ||
		item["parent"].(map[string]any)["id"] != root {
		t.Fatalf("reply item: %v", item)
	}
	// Ana's own reply does not wait for her.
	if got := replies(ana); len(got) != 0 {
		t.Fatalf("ana replies: %v", got)
	}
	// The feed carries it, and the picker badge counts it.
	if k := kinds(readFeed(t, app, "", owner).Items); k["reply"] != 1 {
		t.Fatalf("feed kinds: %v", k)
	}
	if p := listedAs(t, app, "owner")[projectID]; p["review_new"] != float64(1) {
		t.Fatalf("badge: %v", p["review_new"])
	}
	// Opening (or seeing) the unit does not read the reply: only its own
	// notice does.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{"u:" + uid}, "opened": []any{"u:" + uid}}, owner), "opened")
	if got := replies(owner); len(got) != 1 || got[0].(map[string]any)["new"] != true {
		t.Fatalf("after opening the unit: %v", got)
	}
	if k := kinds(readFeed(t, app, "", owner).Items); k["reply"] != 1 {
		t.Fatalf("feed after opening the unit: %v", k)
	}
	// Reading the notice: still listed, no longer new or in the feed.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{key}}, owner), "read")
	if got := replies(owner); len(got) != 1 || got[0].(map[string]any)["new"] != false || got[0].(map[string]any)["kind"] != "reply" {
		t.Fatalf("after reading: %v", got)
	}
	if k := kinds(readFeed(t, app, "", owner).Items); k["reply"] != 0 {
		t.Fatalf("feed after reading: %v", k)
	}
	if p := listedAs(t, app, "owner")[projectID]; p["review_new"] != float64(0) || p["review_total"] != float64(0) {
		t.Fatalf("badge after reading: %v / %v", p["review_new"], p["review_total"])
	}
	// Mark unread brings the notice back; reading it again takes it away.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"unopened": []any{key}}, owner), "unread")
	if got := replies(owner); len(got) != 1 || got[0].(map[string]any)["new"] != true {
		t.Fatalf("after mark unread: %v", got)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{key}}, owner), "read again")
	if got := replies(owner); got[0].(map[string]any)["new"] != false {
		t.Fatalf("after reading again: %v", got)
	}
	// Answering on the thread takes it off the list.
	comment(owner, "Thanks.", reply)
	if got := replies(owner); len(got) != 0 {
		t.Fatalf("after answering: %v", got)
	}
	// ... and "Thanks." now waits for ana; clearing it hides it.
	got = replies(ana)
	if len(got) != 1 {
		t.Fatalf("ana after answer: %v", got)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"clear": []any{got[0].(map[string]any)["key"]}}, ana), "clear")
	if got := replies(ana); len(got) != 0 {
		t.Fatalf("ana after clearing: %v", got)
	}
	// Resolving the thread closes a reply too.
	second := comment(ana, "One more thing.", root)
	if got := replies(owner); len(got) != 1 {
		t.Fatalf("second reply: %v", got)
	}
	mustOK(t, gpuCall(t, app, "POST", fmt.Sprintf("/api/units/%s/comments/%d/resolve", uid, int64(root)), map[string]any{"resolved": true}, owner), "resolve")
	if got := replies(owner); len(got) != 0 {
		t.Fatalf("after resolving: %v", got)
	}
	_ = second
	// The one who answers resolves the person's comment with the answer (as
	// agents do): the answer still waits for the person.
	ask := comment(owner, "Which seed range?", nil)
	answer := comment(ana, "0-9, see the sweep.", ask)
	mustOK(t, gpuCall(t, app, "POST", fmt.Sprintf("/api/units/%s/comments/%d/resolve", uid, int64(ask)), map[string]any{"resolved": true}, ana), "resolve by replier")
	got = replies(owner)
	if len(got) != 1 || got[0].(map[string]any)["key"] != fmt.Sprintf("c:%d", int64(answer)) {
		t.Fatalf("answer resolved by the replier: %v", got)
	}
}

func TestNeedsMentions(t *testing.T) {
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
	r := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Sweep", "body": "x", "tags": []any{"branch:sweep/seeds"}}, owner), "create")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	comment := func(who map[string]string, body string, replyTo any) float64 {
		payload := map[string]any{"body": body, "kind": "comment"}
		if replyTo != nil {
			payload["reply_to"] = replyTo
		}
		res := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", payload, who), "comment "+body)
		return res.body["comment"].(map[string]any)["id"].(float64)
	}
	notices := func(who map[string]string) []map[string]any {
		var out []map[string]any
		for _, it := range mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, who), "replies").body["items"].([]any) {
			out = append(out, it.(map[string]any))
		}
		return out
	}
	// Code and e-mail addresses do not mention; the owner's own mention neither.
	comment(owner, "Logs in `@ana` and mail ana@example.com; ping @owner", nil)
	if got := notices(ana); len(got) != 0 {
		t.Fatalf("no mention for ana yet: %v", got)
	}
	m := comment(owner, "@Ana can you check the seed 3 curve?", nil)
	got := notices(ana)
	key := fmt.Sprintf("m:%d", int64(m))
	if len(got) != 1 || got[0]["key"] != key || got[0]["kind"] != "mention" || got[0]["author"] != "owner" || got[0]["new"] != true {
		t.Fatalf("ana mention: %v", got)
	}
	if p := listedAs(t, app, "ana")[projectID]; p["review_new"] != float64(1) {
		t.Fatalf("ana badge: %v", p["review_new"])
	}
	// The board lists it with the replies.
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, ana), "board").body
	proj := board["projects"].([]any)[0].(map[string]any)
	boardReplies := proj["groups"].(map[string]any)["reply"].([]any)
	if len(boardReplies) != 1 {
		t.Fatalf("board replies: %v", boardReplies)
	}
	// ... under the line of its unit.
	if lines, _ := boardReplies[0].(map[string]any)["lines"].([]any); len(lines) != 1 || lines[0] != "sweep/seeds" {
		t.Fatalf("board reply lines: %v", boardReplies[0])
	}
	// Seeing the unit does not read it; its own key does.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{"u:" + uid}}, ana), "unit seen")
	if got := notices(ana); got[0]["new"] != true {
		t.Fatalf("after unit seen: %v", got)
	}
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{key}}, ana), "read")
	if got := notices(ana); got[0]["new"] != false {
		t.Fatalf("after reading: %v", got)
	}
	// Answering on the thread takes it off the list.
	comment(ana, "Looks fine.", m)
	if got := notices(ana); len(got) != 0 {
		t.Fatalf("after answering: %v", got)
	}
	// A reply to ana's comment that also mentions her is listed once, as the reply.
	root := comment(ana, "Is the sweep done?", nil)
	comment(owner, "@ana yes, all five seeds.", root)
	got = notices(ana)
	if len(got) != 1 || got[0]["kind"] != "reply" {
		t.Fatalf("reply and mention: %v", got)
	}
}

func TestNeedsMentionsOnlyProjectMembers(t *testing.T) {
	t.Parallel()
	app, _ := authDesktopApp(t)
	owner := sessionCookie(app, "owner")
	// A second project nobody else was given.
	created := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "Private"}, owner), "project")
	projectID := created.body["summary"].(map[string]any)["id"].(string)
	owner["X-ARK-Project"] = projectID
	r := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Private", "body": "x"}, owner), "create")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", map[string]any{"body": "@ana have a look", "kind": "comment"}, owner), "mention")
	// ana has no grant on the project: nothing on her board, and the project's list is closed to her.
	ana := sessionCookie(app, "ana")
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, ana), "board").body
	for _, p := range board["projects"].([]any) {
		if p.(map[string]any)["id"] == projectID {
			t.Fatalf("non-member sees the project: %v", p)
		}
	}
	ana["X-ARK-Project"] = projectID
	if res := gpuCall(t, app, "GET", "/api/needs/replies", nil, ana); res.code == 200 {
		if items, _ := res.body["items"].([]any); len(items) != 0 {
			t.Fatalf("non-member mention listed: %v", items)
		}
	}
}
