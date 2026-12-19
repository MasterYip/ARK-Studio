// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: T-0730 / D-0589 reply, mention, owner_notice, agent_reply, and
// waiting session payloads on /api/needs/replies, /api/me/board, and
// /api/needs/history carry "to" and "assignee_effective" (including inherited
// part_of assignees and closed/done units not in needs_you).

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
)

func TestNeedsRepliesAndMeBoardEmitToAndAssigneeEffective(t *testing.T) {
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
	create := func(who map[string]string, body map[string]any) string {
		t.Helper()
		r := mustOK(t, gpuCall(t, app, "POST", "/api/units", body, who), "create unit")
		return r.body["unit"].(map[string]any)["uid"].(string)
	}
	comment := func(who map[string]string, uid, body, kind string, replyTo any) int64 {
		t.Helper()
		payload := map[string]any{"body": body, "kind": kind}
		if replyTo != nil {
			payload["reply_to"] = replyTo
		}
		res := mustOK(t, gpuCall(t, app, "POST", "/api/units/"+uid+"/comments", payload, who), "comment "+body)
		return int64(res.body["comment"].(map[string]any)["id"].(float64))
	}

	// 1. Done unit (not in needs_you) assigned directly to owner.
	uDoneOwn := create(owner, map[string]any{
		"type": "task", "title": "Done Owner Task", "status": "done", "assignee": "owner",
	})
	rootDone := comment(owner, uDoneOwn, "Can you verify metrics?", "comment", nil)
	repDone := comment(ana, uDoneOwn, "Verified on latest run.", "comment", rootDone)

	// 2. Active child unit (not in needs_you) inheriting assignee "ana" via part_of.
	uParent := create(owner, map[string]any{
		"type": "task", "title": "Ana Parent", "status": "active", "assignee": "ana",
	})
	uChild := create(owner, map[string]any{
		"type": "task", "title": "Active Inherited Child", "status": "active", "assignee": nil,
		"links": []any{map[string]any{"target": uParent, "relation": "part_of"}},
	})
	rootChild := comment(owner, uChild, "Need chart check", "comment", nil)
	repChild := comment(ana, uChild, "Chart looks crisp.", "comment", rootChild)
	mentionChild := comment(ana, uChild, "@owner please take a quick look", "comment", nil)

	// 3. Unassigned done unit.
	uUnassigned := create(owner, map[string]any{
		"type": "task", "title": "Unassigned Done", "status": "done", "assignee": nil,
	})
	rootUn := comment(owner, uUnassigned, "Any updates?", "comment", nil)
	repUn := comment(ana, uUnassigned, "Shipped!", "comment", rootUn)

	// 4. Cross-owner human action notice (owner_notice) on owner's unit.
	uNotice := create(owner, map[string]any{
		"type": "task", "title": "Review Target", "status": "review", "assignee": "owner",
	})
	opID := comment(ana, uNotice, "Accepted cleanly", "accepted", nil)
	mustOK(t, gpuCall(t, app, "PATCH", "/api/units/"+uNotice, map[string]any{"status": "done"}, ana), "accept notice unit")

	// 5. Agent reply (agent_reply) tied to uChild (inherits assignee "ana").
	tok, err := app.Org.CreateAgentToken(ctx, "owner", pyjson.NewObject("label", "worker1"))
	if err != nil {
		t.Fatal(err)
	}
	agent := map[string]string{
		"Authorization": "Bearer " + pyjson.Str(tok.Value("token")),
		"X-ARK-Project": projectID,
		"X-Agent-Name":  "coder",
	}
	msgRes := mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{
		"body": "Status on child?", "target": "label:worker1", "unit": uChild,
	}, owner), "send agent message")
	msgID := int64(msgRes.body["message"].(map[string]any)["id"].(float64))
	mustOK(t, gpuCall(t, app, "POST", fmt.Sprintf("/api/agent/v1/messages/%d/reply", msgID),
		map[string]any{"body": "Finished benchmark."}, agent), "agent reply")

	indexByKey := func(list []any) map[string]map[string]any {
		out := map[string]map[string]any{}
		for _, raw := range list {
			m := raw.(map[string]any)
			out[m["key"].(string)] = m
		}
		return out
	}

	expectMeta := func(src string, byKey map[string]map[string]any, key, wantKind, wantTo, wantAssignee string) {
		t.Helper()
		it := byKey[key]
		if it == nil {
			t.Fatalf("%s: missing key %q in %v", src, key, byKey)
		}
		if it["kind"] != wantKind {
			t.Fatalf("%s[%s]: kind=%v, want %q", src, key, it["kind"], wantKind)
		}
		if it["to"] != wantTo {
			t.Fatalf("%s[%s]: to=%v, want %q", src, key, it["to"], wantTo)
		}
		gotAssignee, _ := it["assignee_effective"].(string)
		if gotAssignee != wantAssignee {
			t.Fatalf("%s[%s]: assignee_effective=%q, want %q (item=%v)", src, key, gotAssignee, wantAssignee, it)
		}
	}

	// Verify GET /api/needs/replies.
	repliesBody := mustOK(t, gpuCall(t, app, "GET", "/api/needs/replies", nil, owner), "needs replies").body
	repByKey := indexByKey(repliesBody["items"].([]any))
	// Verify GET /api/me/board?fresh=1.
	boardBody := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "me board").body
	boardProjects := boardBody["projects"].([]any)
	if len(boardProjects) != 1 {
		t.Fatalf("expected 1 board project, got %v", boardProjects)
	}
	boardByKey := indexByKey(boardProjects[0].(map[string]any)["groups"].(map[string]any)["reply"].([]any))

	for _, check := range []struct {
		key, kind, to, assignee string
	}{
		{fmt.Sprintf("c:%d", repDone), "reply", "owner", "owner"},
		{fmt.Sprintf("c:%d", repChild), "reply", "owner", "ana"},
		{fmt.Sprintf("m:%d", mentionChild), "mention", "owner", "ana"},
		{fmt.Sprintf("c:%d", repUn), "reply", "owner", ""},
		{fmt.Sprintf("op:%d", opID), "owner_notice", "owner", "owner"},
		{fmt.Sprintf("am:%d", msgID), "agent_reply", "owner", "ana"},
	} {
		expectMeta("/api/needs/replies", repByKey, check.key, check.kind, check.to, check.assignee)
		expectMeta("/api/me/board", boardByKey, check.key, check.kind, check.to, check.assignee)
	}

	// Verify GET /api/needs/history also carries assignee_effective once a reply is read.
	childKey := fmt.Sprintf("c:%d", repChild)
	mustOK(t, gpuCall(t, app, "POST", "/api/needs/seen", map[string]any{"items": []any{childKey}}, owner), "mark read")
	histItems := mustOK(t, gpuCall(t, app, "GET", "/api/needs/history", nil, owner), "needs history").body["items"].([]any)
	histByKey := indexByKey(histItems)
	if histByKey[childKey] == nil || histByKey[childKey]["assignee_effective"] != "ana" {
		t.Fatalf("history[%s]: expected assignee_effective=ana, got %v", childKey, histByKey[childKey])
	}
}

func TestMeBoardWaitingSessionEmitsToAndAssigneeEffective(t *testing.T) {
	app, projectID := authDesktopApp(t)
	now := time.Now().UTC().Truncate(time.Second)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })
	at := func(d time.Duration) string { return clock.Format(now.Add(d)) }

	owner := sessionCookie(app, "owner")
	owner["X-ARK-Project"] = projectID

	parent := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Ana Epic", "assignee": "ana",
	}, owner), "create parent").body["unit"].(map[string]any)["uid"].(string)
	child := mustOK(t, gpuCall(t, app, "POST", "/api/units", map[string]any{
		"type": "task", "title": "Child Work", "assignee": nil,
		"links": []any{map[string]any{"target": parent, "relation": "part_of"}},
	}, owner), "create child").body["unit"].(map[string]any)["uid"].(string)

	root := filepath.Join(filepath.Dir(app.Root), "sessions")
	proj := map[string]any{"id": projectID, "name": "Demo"}
	writeSession(t, root, "s_waitassgn1", map[string]any{
		"title": "Waiting on child", "actor": "owner", "project": proj, "task_ref": child,
		"status": "stopped", "exit_code": 0, "ended_at": at(-2 * time.Minute),
		"turn_end": map[string]any{"at": at(-2 * time.Minute), "outcome": "waiting", "reason": "Pick option?", "questions": []any{"Pick option?"}},
	})
	writeSession(t, root, "s_waitbare01", map[string]any{
		"title": "Waiting bare", "actor": "owner", "project": proj,
		"status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute),
		"turn_end": map[string]any{"at": at(-time.Minute), "outcome": "waiting", "reason": "Continue?", "questions": []any{"Continue?"}},
	})
	mgr, err := sessions.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	board := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "me board").body
	projects := board["projects"].([]any)
	if len(projects) != 1 {
		t.Fatalf("expected 1 board project, got %v", projects)
	}
	sessList := projects[0].(map[string]any)["groups"].(map[string]any)["session"].([]any)
	byID := map[string]map[string]any{}
	for _, raw := range sessList {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}

	assigned := byID["s_waitassgn1"]
	if assigned == nil || assigned["to"] != "owner" || assigned["assignee_effective"] != "ana" {
		t.Fatalf("waiting session with task_ref=%s: got %v", child, assigned)
	}
	bare := byID["s_waitbare01"]
	if bare == nil || bare["to"] != "owner" {
		t.Fatalf("bare waiting session: got %v", bare)
	}
	if a, _ := bare["assignee_effective"].(string); a != "" {
		t.Fatalf("bare waiting session should have empty assignee_effective, got %q", a)
	}
}
