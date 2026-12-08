// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: an agent's reply to a person's message is a reply notice in
// Needs you, on the board and in the feed ("am:<id>", store/replies.go),
// read with its own key or by reading the conversation (routes_agentconv.go).

import (
	"context"
	"fmt"
	"net/url"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
)

func TestAgentRepliesOnTheBoard(t *testing.T) {
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = projectID
	tok, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "laptop"))
	if err != nil {
		t.Fatal(err)
	}
	agent := map[string]string{"Authorization": "Bearer " + pyjson.Str(tok.Value("token")),
		"X-ARK-Project": projectID, "X-Agent-Name": "coder"}
	r := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{"type": "task", "title": "Sweep", "tags": []any{"branch:ark/sessions"}}, owner), "create")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	replies := func() []any {
		return mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, owner), "replies").body["items"].([]any)
	}
	send := func(body, unit string) int64 {
		payload := map[string]any{"body": body, "target": "label:laptop"}
		if unit != "" {
			payload["unit"] = unit
		}
		res := mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages", payload, owner), "send")
		return int64(res.body["message"].(map[string]any)["id"].(float64))
	}
	reply := func(id int64, body string) {
		mustOK(t, gpuCall(t, app, "POST", fmt.Sprintf("/api/agent/v1/messages/%d/reply", id), map[string]any{"body": body}, agent), "reply")
	}
	withUnit := send("How far is the sweep?", uid)
	bare := send("Are you idle?", "")
	if got := replies(); len(got) != 0 {
		t.Fatalf("before replies: %v", got)
	}
	reply(withUnit, "Epoch 6 of 8.")
	reply(bare, "Yes.")
	got := replies()
	if len(got) != 2 {
		t.Fatalf("replies: %v", got)
	}
	byKey := map[string]map[string]any{}
	for _, x := range got {
		item := x.(map[string]any)
		byKey[item["key"].(string)] = item
	}
	first := byKey[fmt.Sprintf("am:%d", withUnit)]
	if first == nil || first["kind"] != "agent_reply" || first["uid"] != uid || first["body"] != "Epoch 6 of 8." ||
		first["target"] != "label:laptop" || first["new"] != true || first["parent"].(map[string]any)["body"] != "How far is the sweep?" ||
		first["author_name"] != "owner/coder" {
		t.Fatalf("agent reply item: %v", first)
	}
	if second := byKey[fmt.Sprintf("am:%d", bare)]; second == nil || second["uid"] != "" {
		t.Fatalf("reply without a unit: %v", second)
	}
	// Counted in the badge and the feed.
	if p := listedAs(t, app, "owner")[projectID]; p["review_new"] != float64(2) {
		t.Fatalf("badge: %v", p["review_new"])
	}
	if k := kinds(readFeed(t, app, "", owner).Items); k["reply"] != 2 {
		t.Fatalf("feed kinds: %v", k)
	}
	// On the board under the unit's line; the bare one has no line.
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "board")
	lines := map[string]any{}
	for _, p := range board.body["projects"].([]any) {
		for _, x := range p.(map[string]any)["groups"].(map[string]any)["reply"].([]any) {
			item := x.(map[string]any)
			lines[item["key"].(string)] = item["lines"]
		}
	}
	if l, _ := lines[fmt.Sprintf("am:%d", withUnit)].([]any); len(l) != 1 || l[0] != "ark/sessions" {
		t.Fatalf("lines: %v", lines)
	}
	if l, _ := lines[fmt.Sprintf("am:%d", bare)].([]any); len(l) != 0 {
		t.Fatalf("bare lines: %v", lines)
	}
	// Read with its own key.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{fmt.Sprintf("am:%d", bare)}}, owner), "read")
	if p := listedAs(t, app, "owner")[projectID]; p["review_new"] != float64(1) {
		t.Fatalf("badge after reading one: %v", p["review_new"])
	}
	// Reading the conversation reads the rest.
	mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations/thread?seen=1&target="+url.QueryEscape("label:laptop"), nil, owner), "thread")
	for _, x := range replies() {
		if item := x.(map[string]any); item["new"] != false {
			t.Fatalf("after reading the conversation: %v", item)
		}
	}
	if p := listedAs(t, app, "owner")[projectID]; p["review_new"] != float64(0) {
		t.Fatalf("badge after the conversation: %v", p["review_new"])
	}
	// A new reply makes it new again; the list watermark keeps the marks.
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"all": true}, owner), "watermark")
	if got := replies(); got[0].(map[string]any)["new"] != false || got[1].(map[string]any)["new"] != false {
		t.Fatalf("watermark: %v", got)
	}
	// Marks are to the second: the next reply comes a second later.
	later := time.Now().Add(2 * time.Second)
	clock.SetReplay(&later)
	t.Cleanup(func() { clock.SetReplay(nil) })
	reply(bare, "Now busy.")
	fresh := 0
	for _, x := range replies() {
		if item := x.(map[string]any); item["new"] == true {
			fresh++
			if item["body"] != "Now busy." {
				t.Fatalf("latest reply: %v", item)
			}
		}
	}
	if fresh != 1 {
		t.Fatalf("new again: %d", fresh)
	}
}
