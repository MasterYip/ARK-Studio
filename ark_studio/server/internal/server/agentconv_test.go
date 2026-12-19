// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: conversations with agents ARK did not start
// (routes_agentconv.go, store/agentconv.go; go_only.py ROUTES).

import (
	"net/url"
	"strconv"
	"strings"
	"testing"
)

func threadCall(t *testing.T, app *App, target, query string) gpuReply {
	t.Helper()
	return mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations/thread?target="+url.QueryEscape(target)+query, nil, nil), "thread "+target)
}

func threadKinds(r gpuReply) []string {
	var out []string
	items, _ := r.body["items"].([]any)
	for _, it := range items {
		out = append(out, it.(map[string]any)["kind"].(string))
	}
	return out
}

func TestAgentConversations(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Conversations", "")
	created := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units",
		map[string]any{"type": "task", "title": "Sweep"}, agentHeaders(app)), "create")
	uid := created.body["unit"].(map[string]any)["uid"].(string)
	other := mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units",
		map[string]any{"type": "task", "title": "Plots"}, agentHeaders(app)), "create 2")
	uid2 := other.body["unit"].(map[string]any)["uid"].(string)
	// The agent comments before the conversation names the unit: not part of it.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/comments", map[string]any{"body": "early note"}, agentHeaders(app)), "early comment")
	cursor := updatesCall(t, app, "").body["cursor"].(string)

	// No conversations yet: only the agent that called ARK (D-0060).
	if r := mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations", nil, nil), "list"); r.body["total"].(float64) != 1 {
		t.Fatalf("seen agent only %s", r.raw)
	} else if c := r.body["conversations"].([]any)[0].(map[string]any); c["target"] != "actor:agent:coder" || c["count"].(float64) != 0 ||
		c["last"] != nil || c["online"] != true || c["last_seen"] == nil {
		t.Fatalf("seen agent row %s", r.raw)
	}
	if r := threadCall(t, app, "mine", ""); len(threadKinds(r)) != 0 {
		t.Fatalf("empty thread %s", r.raw)
	}

	// The person sends with two unit references.
	sent := mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages",
		map[string]any{"body": "Stop the sweep at epoch 8", "refs": []any{uid, uid2, uid}}, nil), "send")
	msg := sent.body["message"].(map[string]any)
	if refs := msg["refs"].([]any); len(refs) != 2 || refs[0] != uid || refs[1] != uid2 || msg["unit"].(map[string]any)["uid"] != uid {
		t.Fatalf("refs %s", sent.raw)
	}
	id := int64(msg["id"].(float64))
	path := "/api/agent/v1/messages/" + strconv.FormatInt(id, 10)

	th := threadCall(t, app, "mine", "")
	first := th.body["items"].([]any)[0].(map[string]any)
	if first["kind"] != "message" || first["status"] != "queued" || first["seen_at"] != nil {
		t.Fatalf("queued %s", th.raw)
	}
	version := th.body["version"].(string)
	if r := threadCall(t, app, "mine", "&known="+version); r.body["unchanged"] != true {
		t.Fatalf("known version %s", r.raw)
	}

	// Delivered by the feed, then seen when the agent comes back.
	r := updatesCall(t, app, "?since="+cursor)
	item := r.body["items"].([]any)[0].(map[string]any)
	if refs := item["message"].(map[string]any)["refs"].([]any); len(refs) != 2 {
		t.Fatalf("feed refs %v", item)
	}
	th = threadCall(t, app, "mine", "&known="+version)
	if th.body["unchanged"] == true {
		t.Fatal("delivery did not change the version")
	}
	if m := th.body["items"].([]any)[0].(map[string]any); m["status"] != "delivered" || m["seen_at"] != nil {
		t.Fatalf("delivered %s", th.raw)
	}
	updatesCall(t, app, "?since="+r.body["cursor"].(string))
	th = threadCall(t, app, "mine", "")
	if m := th.body["items"].([]any)[0].(map[string]any); m["status"] != "delivered" || m["seen_at"] == nil {
		t.Fatalf("seen %s", th.raw)
	}

	// Reply, a comment on a referenced unit and a question: in time order,
	// the reply linked to its message.
	mustOK(t, gpuCall(t, app, "POST", path+"/reply", map[string]any{"body": "Stopping at 8."}, agentHeaders(app)), "reply")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid2+"/comments", map[string]any{"body": "Plots updated."}, agentHeaders(app)), "comment")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/ask", map[string]any{"task": uid,
		"questions": []any{map[string]any{"title": "Keep the checkpoints?", "options": []any{"Yes", "No"}}}}, agentHeaders(app)), "ask")
	th = threadCall(t, app, "mine", "")
	if got := strings.Join(threadKinds(th), ","); got != "message,reply,comment,ask" {
		t.Fatalf("kinds %s: %s", got, th.raw)
	}
	items := th.body["items"].([]any)
	reply := items[1].(map[string]any)
	if reply["message_id"].(float64) != float64(id) || reply["body"] != "Stopping at 8." || !strings.HasPrefix(reply["by"].(string), "agent:") {
		t.Fatalf("reply %v", reply)
	}
	if c := items[2].(map[string]any); c["unit"].(map[string]any)["uid"] != uid2 || c["body"] != "Plots updated." {
		t.Fatalf("comment %v", c)
	}
	if a := items[3].(map[string]any); a["task"] != uid || a["unit"].(map[string]any)["status"] != "open" {
		t.Fatalf("ask %v", a)
	}
	agents := th.body["agents"].([]any)
	if len(agents) != 1 || agents[0] != reply["by"] {
		t.Fatalf("agents %v", agents)
	}

	// A second conversation; the list is latest first with unread replies.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages",
		map[string]any{"body": "Which GPU are you on?", "target": "actor:agent:someone/coder"}, nil), "send 2")
	list := mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations", nil, nil), "list").body["conversations"].([]any)
	// The two conversations, then the agent that has none of its own.
	if len(list) != 3 || list[0].(map[string]any)["target"] != "actor:agent:someone/coder" || list[1].(map[string]any)["target"] != "mine" ||
		list[2].(map[string]any)["count"].(float64) != 0 || list[1].(map[string]any)["online"] != true || list[0].(map[string]any)["online"] != false {
		t.Fatalf("order %v", list)
	}
	mine := list[1].(map[string]any)
	if mine["unread"].(float64) != 1 || mine["last"].(map[string]any)["from"] != "agent" || mine["count"].(float64) != 1 {
		t.Fatalf("mine %v", mine)
	}
	threadCall(t, app, "mine", "&seen=1")
	list = mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations", nil, nil), "list").body["conversations"].([]any)
	if list[1].(map[string]any)["unread"].(float64) != 0 {
		t.Fatalf("after seen %v", list[1])
	}

	// Paging: the latest page first, older ones by before.
	for i := 0; i < 4; i++ {
		mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "page " + strconv.Itoa(i), "target": "label:laptop"}, nil), "page")
	}
	page := threadCall(t, app, "label:laptop", "&limit=3")
	if page.body["more"] != true || len(threadKinds(page)) != 3 || page.body["items"].([]any)[2].(map[string]any)["body"] != "page 3" {
		t.Fatalf("page 1 %s", page.raw)
	}
	before := strconv.Itoa(int(page.body["before"].(float64)))
	older := threadCall(t, app, "label:laptop", "&limit=3&before="+before)
	if older.body["more"] != false || len(threadKinds(older)) != 1 || older.body["items"].([]any)[0].(map[string]any)["body"] != "page 0" {
		t.Fatalf("page 2 %s", older.raw)
	}

	// Permissions and targets.
	if s := gpuCall(t, app, "GET", "/api/agent-conversations", nil, agentHeaders(app)); s.code != 403 {
		t.Fatalf("agent token list: %d", s.code)
	}
	if s := gpuCall(t, app, "GET", "/api/agent-conversations/thread?target=mine", nil, agentHeaders(app)); s.code != 403 {
		t.Fatalf("agent token thread: %d", s.code)
	}
	if s := gpuCall(t, app, "GET", "/api/agent-conversations/thread?target=everyone", nil, nil); s.code != 400 {
		t.Fatalf("bad target: %d", s.code)
	}
	if s := gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "x", "refs": "T-1"}, nil); s.code != 400 {
		t.Fatalf("bad refs: %d", s.code)
	}
	if s := gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "x", "refs": []any{"T-99999"}}, nil); s.code < 400 {
		t.Fatalf("unknown ref: %d", s.code)
	}
}
