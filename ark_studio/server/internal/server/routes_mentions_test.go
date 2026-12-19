// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"os"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/presence"
	"arkstudio/go/internal/sessions"
)

func TestProjectMentionsGoOnlyListed(t *testing.T) {
	t.Parallel()
	found := false
	for _, r := range GoOnlyRoutes {
		if r.ID == "goonly:exact:/api/project/mentions" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("goonly:exact:/api/project/mentions missing from GoOnlyRoutes")
	}
}

func TestProjectMentionsEndpointAndPrivacy(t *testing.T) {
	t.Parallel()
	w := newJobWakeApp(t)
	sActive := w.startSession(t, "hello")
	w.app.Sessions.SetMeta(sActive, "title", "视频字体优化")
	w.app.Sessions.SetMeta(sActive, "platform", "claude")

	sClosed := w.startSession(t, "hello")
	w.app.Sessions.SetMeta(sClosed, "title", "Closed Session")
	if _, err := w.app.Sessions.Close(sClosed.ID); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, "closed session ended", func() bool { return !w.app.Sessions.IsActive(sClosed) })

	// Presence external agent + ARK-session-linked presence entry (must not duplicate).
	w.app.Presence.Record(w.pid, presence.Touch{
		Actor:  "agent:local/claude-lab",
		Label:  "local/claude-lab",
		Unit:   1,
		Action: "update",
		Who:    presence.Who{Agent: "agent:local/claude-lab", Person: "local"},
	})
	w.app.Presence.Record(w.pid, presence.Touch{
		Actor:  "agent:local#" + sActive.ID,
		Label:  "local/视频字体优化",
		Unit:   1,
		Action: "update",
		Who:    presence.Who{Agent: "agent:local", Person: "local", Session: sActive.ID},
	})

	// External agent write (not linked to an ARK session).
	extHeaders := agentAs(w.app, "", "ext-sess-1")
	extHeaders["X-Agent-Name"] = "reviewer"
	agentUnit(t, w.app, extHeaders, map[string]any{"type": "task", "title": "External agent task"})

	// Verify /api/project/assignees is untouched (people only, no agents key).
	ar := gpuCall(t, w.app, "GET", "/api/project/assignees", nil, nil)
	if ar.code != 200 {
		t.Fatalf("assignees: %d %s", ar.code, ar.raw)
	}
	if _, hasAgents := ar.body["agents"]; hasAgents {
		t.Fatalf("/api/project/assignees must not be altered with agents: %s", ar.raw)
	}

	// Verify /api/project/mentions returns users + generic + active session + external agents.
	r := gpuCall(t, w.app, "GET", "/api/project/mentions", nil, nil)
	if r.code != 200 || r.body["ok"] != true {
		t.Fatalf("mentions: %d %s", r.code, r.raw)
	}
	users, _ := r.body["users"].([]any)
	if len(users) == 0 {
		t.Fatalf("expected users in mentions payload: %s", r.raw)
	}
	agents, _ := r.body["agents"].([]any)
	byHandle := map[string]map[string]any{}
	for _, raw := range agents {
		a := raw.(map[string]any)
		byHandle[a["handle"].(string)] = a
	}
	if g := byHandle["agent"]; g == nil || g["kind"] != "generic" || g["online"] != true {
		t.Fatalf("missing built-in generic agent: %v", byHandle)
	}
	if sc := byHandle[sActive.ID]; sc == nil || sc["kind"] != "session" || sc["label"] != "视频字体优化" || sc["platform"] != "claude" || sc["online"] != true {
		t.Fatalf("active session missing or malformed: %v", sc)
	}
	if byHandle[sClosed.ID] != nil {
		t.Fatalf("closed session must not appear in mentions: %v", byHandle[sClosed.ID])
	}
	if ext := byHandle["claude-lab"]; ext == nil || ext["kind"] != "external" || ext["online"] != true || ext["actor"] != "agent:local/claude-lab" {
		t.Fatalf("presence external agent missing or malformed: %v", ext)
	}
	if rev := byHandle["reviewer"]; rev == nil || rev["kind"] != "external" || rev["actor"] != "agent:reviewer" {
		t.Fatalf("recent external agent missing or malformed: %v (all=%v)", rev, byHandle)
	}
}

func startAuthFakeSession(t *testing.T, app *App, projectID, owner, title string, shared bool) *sessions.Session {
	t.Helper()
	m := app.Sessions
	exe, _ := os.Executable()
	m.Presets = []*pyjson.Object{pyjson.NewObject("id", "claude", "label", "Claude Code", "available", true,
		"command", []any{exe, "fake-claude-stream", "-p", "{prompt}"}, "prompt_mode", "arg", "followup", false)}
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello", "title", title), "http://127.0.0.1:1", owner)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = m.Close(s.ID)
		waitUntil(t, "session ended", func() bool { return !m.IsActive(s) })
	})
	m.SetMeta(s, "project", pyjson.NewObject("id", projectID, "name", "Team"))
	m.SetMeta(s, "shared", shared)
	waitUntil(t, "rest", func() bool { return m.MetaValue(s, "turn_state") == "waiting" })
	return s
}

func TestProjectMentionsRespectsSessionPrivacy(t *testing.T) {
	t.Parallel()
	app, projectID := authDesktopApp(t)
	sPriv := startAuthFakeSession(t, app, projectID, "owner", "Owner private session", false)
	sShared := startAuthFakeSession(t, app, projectID, "owner", "Shared team session", true)

	headers := func(user string) map[string]string {
		h := sessionCookie(app, user)
		h["X-ARK-Project"] = projectID
		return h
	}
	// Owner sees both private and shared sessions.
	rOwner := gpuCall(t, app, "GET", "/api/project/mentions", nil, headers("owner"))
	if rOwner.code != 200 {
		t.Fatalf("owner mentions: %d %s", rOwner.code, rOwner.raw)
	}
	if !strings.Contains(rOwner.raw, sPriv.ID) || !strings.Contains(rOwner.raw, sShared.ID) {
		t.Fatalf("owner should see both sessions: %s", rOwner.raw)
	}
	// Member ana sees shared session, NOT owner's private session.
	rAna := gpuCall(t, app, "GET", "/api/project/mentions", nil, headers("ana"))
	if rAna.code != 200 {
		t.Fatalf("ana mentions: %d %s", rAna.code, rAna.raw)
	}
	if strings.Contains(rAna.raw, sPriv.ID) {
		t.Fatalf("private session leaked to another member: %s", rAna.raw)
	}
	if !strings.Contains(rAna.raw, sShared.ID) {
		t.Fatalf("shared session missing for member: %s", rAna.raw)
	}
	// Non-member cannot read /api/project/mentions.
	ctx := context.Background()
	if _, err := app.Org.CreateUser(ctx, "owner", pyjson.NewObject("username", "outsider",
		"password", desktopPassword, "role", "member")); err != nil {
		t.Fatal(err)
	}
	if rOut := gpuCall(t, app, "GET", "/api/project/mentions", nil, headers("outsider")); rOut.code == 200 && strings.Contains(rOut.raw, sShared.ID) {
		t.Fatalf("non-member saw project mentions: %s", rOut.raw)
	}
}

func TestMentionRoutingEndToEndSessionAndExternal(t *testing.T) {
	t.Parallel()
	w, s1, s2, n := twoSessions(t)
	uid := agentUnit(t, w.app, agentAs(w.app, s1.ID, ""), map[string]any{"type": "task", "title": "Owned by s1"})

	// External agent watcher starts at current head.
	extHeaders := agentAs(w.app, "", "ext-coder-1")
	extHeaders["X-Agent-Name"] = "coder"
	head := gpuCall(t, w.app, "GET", "/api/agent/v1/updates", nil, extHeaders)
	cursor, _ := head.body["cursor"].(string)
	if head.code != 200 || cursor == "" {
		t.Fatalf("head: %d %s", head.code, head.raw)
	}

	// 1. @s2 on s1's unit wakes ONLY s2, not s1.
	personComment(t, w.app, uid, map[string]any{"body": "@" + s2.ID + " please check this"})
	tickRested(t, w.app, n, s2.ID)
	if out := stdoutOf(t, w.app, s1.ID); strings.Contains(out, "ARK UPDATE") {
		t.Fatalf("owner s1 should not wake on @s2 mention:\n%s", out)
	}

	// 2. @coder on s1's unit reaches external agent coder with mine=1&for_you=1 (not hijacked by s1).
	personComment(t, w.app, uid, map[string]any{"body": "@coder please check lint"})
	r := gpuCall(t, w.app, "GET", "/api/agent/v1/updates?mine=1&for_you=1&since="+cursor, nil, extHeaders)
	if r.code != 200 {
		t.Fatalf("external updates: %d %s", r.code, r.raw)
	}
	items, _ := r.body["items"].([]any)
	foundMention := false
	for _, raw := range items {
		it := raw.(map[string]any)
		if it["kind"] == "mention" && it["for_you"] == true && it["audience"] == "session" {
			foundMention = true
		}
	}
	if !foundMention {
		t.Fatalf("external agent @coder did not receive for_you mention on s1's unit: %s", r.raw)
	}
}
