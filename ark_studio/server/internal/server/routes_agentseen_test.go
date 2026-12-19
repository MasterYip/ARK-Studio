// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// D-0060: external agents are listed from their first agent API call
// (routes_agentseen.go, store/agentseen.go).

import (
	"context"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

func seenConversations(t *testing.T, app *App, user, projectID string) []map[string]any {
	t.Helper()
	r := mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations", nil, asIn(app, user, projectID)), "conversations "+user)
	var out []map[string]any
	for _, x := range r.body["conversations"].([]any) {
		out = append(out, x.(map[string]any))
	}
	return out
}

func TestAgentSeenConversations(t *testing.T) {
	t.Parallel()
	app, teamID, _ := peopleApp(t) // ana: read on Team
	ctx := context.Background()
	p, err := (&reqCtx{app: app, ctx: ctx}).projectByID(teamID)
	if err != nil {
		t.Fatal(err)
	}
	ownerAgent := map[string]string{"Authorization": "Bearer " + issueTestToken(t, app, "owner"), "X-ARK-Project": teamID,
		"X-ARK-Host": "laptop-1", "X-ARK-Agent-Session": "cc-1"}
	anaAgent := map[string]string{"Authorization": "Bearer " + issueTestToken(t, app, "ana"), "X-ARK-Project": teamID,
		"X-Agent-Name": "copier"}

	if got := seenConversations(t, app, "owner", teamID); len(got) != 0 {
		t.Fatalf("no agent yet: %v", got)
	}
	// A watcher's first call (the feed start) makes the agent known.
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, ownerAgent), "owner watch")
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/messages", nil, anaAgent), "ana messages")
	rows, err := p.Store.AgentsSeen(ctx, "", "", 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows %v %v", rows, err)
	}

	// Each person sees only their own agents, ready to message.
	got := seenConversations(t, app, "owner", teamID)
	if len(got) != 1 || got[0]["target"] != "host:laptop-1" || got[0]["count"].(float64) != 0 || got[0]["last"] != nil ||
		got[0]["online"] != true || got[0]["last_seen"] == nil {
		t.Fatalf("owner list %v", got)
	}
	if a := got[0]["agents"].([]any); len(a) != 1 || a[0] != "agent:owner" {
		t.Fatalf("owner agents %v", got[0])
	}
	got = seenConversations(t, app, "ana", teamID)
	if len(got) != 1 || got[0]["target"] != "actor:agent:ana/copier" {
		t.Fatalf("ana list %v", got)
	}

	// The Home card lists the viewer's agent without a write, online.
	sup := mustOK(t, gpuCall(t, app, "GET", "/api/project/support", nil, asIn(app, "owner", teamID)), "support")
	ext := sup.body["agents"].(map[string]any)["external"].([]any)
	if len(ext) != 1 {
		t.Fatalf("support external %s", sup.raw)
	}
	if row := ext[0].(map[string]any); row["actor"] != "agent:owner" || row["online"] != true || row["writes"].(float64) != 0 ||
		row["target"] != "host:laptop-1" || row["last_seen"] == nil {
		t.Fatalf("support row %v", row)
	}

	// Throttled: a second call soon after writes nothing.
	old := clock.Format(time.Now().Add(-30 * time.Minute))
	setSeen := func(at string) {
		t.Helper()
		if err := p.Store.DB.Write(ctx, func(q sqlitedb.Querier) error {
			_, err := q.ExecContext(ctx, "UPDATE agent_seen SET last_seen=? WHERE owner='owner'", at)
			return err
		}, nil); err != nil {
			t.Fatal(err)
		}
	}
	setSeen(old)
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, ownerAgent), "owner watch again")
	if rows, _ := p.Store.AgentsSeen(ctx, "owner", "", 0); len(rows) != 1 || rows[0].LastSeen != old {
		t.Fatalf("throttled write %v", rows)
	}

	// Sending to the listed target reaches the agent.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent-messages", map[string]any{"body": "Status?", "target": "host:laptop-1"},
		asIn(app, "owner", teamID)), "send")
	m := mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/messages", nil, ownerAgent), "agent reads")
	if m.body["total"].(float64) != 1 {
		t.Fatalf("delivery %s", m.raw)
	}
	got = seenConversations(t, app, "owner", teamID)
	if len(got) != 1 || got[0]["count"].(float64) != 1 || got[0]["online"] != true {
		t.Fatalf("conversation replaces the seen row %v", got)
	}

	// After 7 days without a call an agent without messages is hidden; a
	// conversation stays.
	agentSeenHubs.Delete(app) // a restart: only the stored time counts
	week := clock.Format(time.Now().Add(-8 * 24 * time.Hour))
	if err := p.Store.DB.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, "UPDATE agent_seen SET last_seen=?", week)
		return err
	}, nil); err != nil {
		t.Fatal(err)
	}
	if got := seenConversations(t, app, "ana", teamID); len(got) != 0 {
		t.Fatalf("stale agent listed %v", got)
	}
	got = seenConversations(t, app, "owner", teamID)
	if len(got) != 1 || got[0]["count"].(float64) != 1 || got[0]["online"] != false || got[0]["last_seen"] != nil {
		t.Fatalf("old conversation %v", got)
	}
}

func TestAgentSeenOnlyExternalAgents(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	p := homeCreate(t, app, "Seen", "")
	// An ARK session's own token is that session, not an external agent.
	secret, _, err := app.Org.CreateSessionToken(context.Background(), org.LocalUsername, "s_abcdef12", "read", time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, map[string]string{"Authorization": "Bearer " + secret}), "session watch")
	// A person's request records nothing.
	mustOK(t, gpuCall(t, app, "GET", "/api/agent-conversations", nil, nil), "list")
	if rows, err := p.Store.AgentsSeen(context.Background(), "", "", 0); err != nil || len(rows) != 0 {
		t.Fatalf("person recorded %v %v", rows, err)
	}
	// The agent API records the agent.
	updatesCall(t, app, "")
	if rows, _ := p.Store.AgentsSeen(context.Background(), "", "", 0); len(rows) != 1 || rows[0].Actor != "agent:coder" {
		t.Fatalf("agent row %v", rows)
	}
}

func TestAgentSeenHub(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	h := &agentSeenHub{projects: map[string]map[string]*seenEntry{}, now: func() time.Time { return now }}
	a := store.AgentSeen{Owner: "ana", Token: "t1", Host: "pc", Actor: "agent:ana"}
	b := store.AgentSeen{Owner: "bob", Token: "t2", Actor: "agent:bob"}
	if w, c, l := h.touch("p", a); !w || !c || !l {
		t.Fatalf("first touch %v %v %v", w, c, l)
	}
	sig := h.signature("p", "ana")
	if !strings.HasSuffix(sig, "=1") {
		t.Fatalf("online sig %q", sig)
	}
	now = now.Add(10 * time.Second)
	if w, c, l := h.touch("p", a); w || c || l {
		t.Fatalf("throttled touch %v %v %v", w, c, l)
	}
	now = now.Add(agentSeenWriteEvery)
	if w, c, _ := h.touch("p", a); !w || c {
		t.Fatalf("due write %v %v", w, c)
	}
	// Another person's agent leaves ana's signature alone.
	h.touch("p", b)
	if h.signature("p", "ana") != sig {
		t.Fatal("bob's agent changed ana's signature")
	}
	// Offline after the window; a long poll keeps it online.
	now = now.Add(agentOnlineWindow + time.Second)
	if h.signature("p", "ana") == sig || h.online("p", a) {
		t.Fatal("still online")
	}
	h.poll("p", a, 1)
	now = now.Add(agentOnlineWindow * 2)
	if !h.online("p", a) {
		t.Fatal("long poll is online")
	}
	h.poll("p", a, -1)
	now = now.Add(agentOnlineWindow + time.Second)
	if _, c, _ := h.touch("p", a); !c {
		t.Fatal("back online is a change")
	}
	// Unknown to the hub: the stored time decides.
	c := store.AgentSeen{Owner: "ana", Token: "t3", Actor: "agent:ana", LastSeen: clock.Format(now.Add(-time.Minute))}
	if !h.online("p", c) {
		t.Fatal("stored recent call is online")
	}
	c.LastSeen = clock.Format(now.Add(-time.Hour))
	if h.online("p", c) {
		t.Fatal("stored old call is offline")
	}
}

func asObjects(t *testing.T, text string) []any {
	t.Helper()
	v, err := pyjson.Loads(text)
	if err != nil {
		t.Fatal(err)
	}
	return v.([]any)
}

func TestSeenTargetsAndMerge(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a    store.AgentSeen
		want string
	}{
		{store.AgentSeen{Host: "pc-1", Token: "t", Actor: "agent:ana/claude"}, "host:pc-1"},
		{store.AgentSeen{Token: "t", Actor: "agent:ana/claude"}, "actor:agent:ana/claude"},
		{store.AgentSeen{Token: "t", Actor: "agent:ana"}, "token:t"},
		{store.AgentSeen{Actor: "agent:api"}, "actor:agent:api"},
	}
	for _, tc := range cases {
		if got := seenTarget(tc.a); got != tc.want || !validMessageTarget(got) {
			t.Errorf("seenTarget(%+v) = %q, want %q", tc.a, got, tc.want)
		}
	}
	seen := []seenView{
		{AgentSeen: store.AgentSeen{Token: "t1", Host: "pc", Actor: "agent:ana", LastSeen: "2026-11-30T10:00:00+00:00", HostName: "Laptop"}, online: true, target: "host:pc"},
		{AgentSeen: store.AgentSeen{Token: "t1", Host: "pc", AgentSession: "s2", Actor: "agent:ana/codex", LastSeen: "2026-11-30T09:00:00+00:00"}, target: "host:pc"},
		{AgentSeen: store.AgentSeen{Token: "t2", Actor: "agent:ana/claude", LastSeen: "2026-11-30T11:00:00+00:00"}, target: "actor:agent:ana/claude"},
		{AgentSeen: store.AgentSeen{Token: "t3", Actor: "agent:ana", LastSeen: "2026-11-29T11:00:00+00:00"}, target: "token:t3"},
	}
	list := mergeSeenConversations(asObjects(t, `[{"target": "token:t3", "count": 2}, {"target": "mine", "count": 1}]`), seen)
	var targets []string
	for _, x := range list {
		o := objectOf(x)
		targets = append(targets, strOrEmpty(o.Value("target")))
	}
	// token:t3 has a conversation; "mine" reaches every agent but names none;
	// the rest, online first, one row per target.
	if got := strings.Join(targets, ","); got != "token:t3,mine,host:pc,actor:agent:ana/claude" {
		t.Fatalf("merged %s", got)
	}
	host := objectOf(list[2])
	if host.Value("online") != true || host.Value("host_name") != "Laptop" || host.Value("last_seen") != "2026-11-30T10:00:00+00:00" {
		t.Fatalf("host row %v", host)
	}
	if agents, _ := host.Value("agents").([]any); len(agents) != 2 {
		t.Fatalf("host agents %v", agents)
	}
	if mine := objectOf(list[1]); mine.Value("online") != true {
		t.Fatalf("mine online %v", mine)
	}
	if tok := objectOf(list[0]); tok.Value("online") != false || tok.Value("last_seen") != "2026-11-29T11:00:00+00:00" {
		t.Fatalf("token row %v", tok)
	}
}

func TestAgentSeenEvent(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	homeCreate(t, app, "Seen events", "")
	events := readEvents(t, app, "/api/events?presence=1", 12*time.Second, func() {
		time.Sleep(500 * time.Millisecond) // after the stream's first check
		gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, map[string]string{"Authorization": "Bearer " + app.AgentToken(),
			"X-ARK-Host": "desk-2"})
	}, func(name, _ string) bool { return name == "agents" })
	if len(events) == 0 || !strings.HasPrefix(events[len(events)-1], "agents ") {
		t.Fatalf("no agents event: %v", events)
	}
}
