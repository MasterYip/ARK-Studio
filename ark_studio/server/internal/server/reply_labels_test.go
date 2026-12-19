// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Agent replies to people's messages carry the agent's session name
// (agent_labels.go): the reply keeps who wrote it (store.ReplyMessage) and
// every place that lists replies labels it.

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestAgentReplyLabels(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = projectID
	tok, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "laptop"))
	if err != nil {
		t.Fatal(err)
	}
	agent := func(extra map[string]string) map[string]string {
		out := map[string]string{"Authorization": "Bearer " + pyjson.Str(tok.Value("token")), "X-ARK-Project": projectID}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	send := func(body string) int64 {
		res := mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": body, "target": "mine"}, owner), "send")
		return int64(res.body["message"].(map[string]any)["id"].(float64))
	}
	reply := func(id int64, body string, headers map[string]string) {
		mustOK(t, gpuCall(t, app, "POST", fmt.Sprintf("/api/agent/v1/messages/%d/reply", id), map[string]any{"body": body}, headers), "reply")
	}
	// The agent's own session: token label and the end of the session id.
	withSession := send("How far is the sweep?")
	reply(withSession, "Epoch 6 of 8.", agent(map[string]string{AgentSessionHeader: "cc-session-0000abcd"}))
	// No session header: the token's label.
	tokenOnly := send("Are you idle?")
	reply(tokenOnly, "Yes.", agent(nil))
	// A reply stored before replies kept their writer: the person's name.
	p, err := (&reqCtx{app: app, ctx: ctx}).projectByID(projectID)
	if err != nil {
		t.Fatal(err)
	}
	legacy := send("Old one")
	if _, err := p.Store.ReplyMessage(ctx, legacy, "Done.", "agent:owner"); err != nil {
		t.Fatal(err)
	}
	want := map[int64]string{withSession: "owner/laptop·abcd", tokenOnly: "owner/laptop", legacy: ""}

	check := func(where string, id int64, row map[string]any) {
		t.Helper()
		label, _ := row["author_label"].(string)
		if label != want[id] {
			t.Fatalf("%s: reply to %d labelled %q, want %q: %v", where, id, label, want[id], row)
		}
		if id == withSession && row["agent_session"] != "cc-session-0000abcd" {
			t.Fatalf("%s: session id: %v", where, row)
		}
	}

	// The message list (the message dialog).
	msgs := mustOK(t, gpuCall(t, app, "GET", "/api/agent-messages", nil, owner), "messages").body["messages"].([]any)
	if len(msgs) != 3 {
		t.Fatalf("messages: %v", msgs)
	}
	for _, x := range msgs {
		m := x.(map[string]any)
		thread := m["thread"].([]any)
		if len(thread) != 1 {
			t.Fatalf("thread: %v", m)
		}
		check("messages", int64(m["id"].(float64)), thread[0].(map[string]any))
	}

	// The conversation thread.
	th := mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations/thread?target=mine", nil, owner), "thread")
	n := 0
	for _, x := range th.body["items"].([]any) {
		if it := x.(map[string]any); it["kind"] == "reply" {
			check("thread", int64(it["message_id"].(float64)), it)
			n++
		}
	}
	if n != 3 {
		t.Fatalf("thread replies: %s", th.raw)
	}

	// Needs you replies and the board.
	items := mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, owner), "replies").body["items"].([]any)
	if len(items) != 3 {
		t.Fatalf("needs replies: %v", items)
	}
	for _, x := range items {
		it := x.(map[string]any)
		check("needs", int64(it["id"].(float64)), it)
	}
	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "board")
	n = 0
	for _, pr := range board.body["projects"].([]any) {
		for _, x := range pr.(map[string]any)["groups"].(map[string]any)["reply"].([]any) {
			it := x.(map[string]any)
			check("board", int64(it["id"].(float64)), it)
			n++
		}
	}
	if n != 3 {
		t.Fatalf("board replies: %s", board.raw)
	}

	// The notification feed names the agent by session.
	found := false
	for _, it := range readFeed(t, app, "", owner).Items {
		if it.Kind == "reply" && strings.HasPrefix(it.Body, "owner/laptop·abcd: Epoch 6") {
			found = true
		}
	}
	if !found {
		t.Fatalf("feed: %+v", readFeed(t, app, "", owner).Items)
	}
}

func TestTokenLabelNamesAgentsWithoutSession(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	ctx := context.Background()
	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = projectID
	tok, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "lab desktop"))
	if err != nil {
		t.Fatal(err)
	}
	agent := map[string]string{"Authorization": "Bearer " + pyjson.Str(tok.Value("token")), "X-ARK-Project": projectID,
		AgentSessionHeader: "cc-session-1111beef"}
	r := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "Labelled"}, agent), "create")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	// Activity (动态) on Home and in the node.
	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, owner), "overview")
	foundAct := false
	for _, x := range ov.body["activity"].([]any) {
		o := x.(map[string]any)
		if o["action"] == "unit.create" && o["actor_label"] == "owner/lab desk…·beef" && o["agent_session"] == "cc-session-1111beef" {
			foundAct = true
		}
	}
	recent := ov.body["agents"].(map[string]any)["recent"].([]any)
	if !foundAct || len(recent) != 1 || recent[0].(map[string]any)["label"] != "owner/lab desk…·beef" {
		t.Fatalf("overview labels: activity %v agents %v", ov.body["activity"], recent)
	}
	unit := mustOK(t, gpuCall(t, app, "GET", "/api/units/"+uid, nil, owner), "unit").body["unit"].(map[string]any)
	if acts := unit["activity"].([]any); len(acts) == 0 || acts[0].(map[string]any)["actor_label"] != "owner/lab desk…·beef" {
		t.Fatalf("unit activity: %v", unit["activity"])
	}
	// The project picker's "updated by".
	if la, _ := listedAs(t, app, "owner")[projectID]["last_actor"].(map[string]any); la == nil || la["agent"] != "owner/lab desk…·beef" ||
		la["agent_session"] != "cc-session-1111beef" {
		t.Fatalf("last_actor: %v", la)
	}
}
