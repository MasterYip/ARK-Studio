package server

// Agent names by session (agent_labels.go): "Person/SessionShortName" in
// presence, activity, comments and the agent API's "worked_by", with the
// session ids beside the label.

import (
	"testing"
)

func TestSessionShortNames(t *testing.T) {
	if got := sessionShortName("Android APK update and release", "s_8c1d2e3f9b0a180a6"); got != "Android APK u…" || len([]rune(got)) >= 15 {
		t.Fatalf("clipped title: %q", got)
	}
	if got := sessionShortName("  Fonts  ", "s_8c1d2e3f9b0a180a6"); got != "Fonts" {
		t.Fatalf("short title: %q", got)
	}
	if got := sessionShortName("", "s_8c1d2e3f9b0a180a6"); got != "s_…a180a6" {
		t.Fatalf("untitled: %q", got)
	}
	if got := sessionShortName("视频字体与字幕的渲染和对齐问题排查", "s_x"); len([]rune(got)) != agentShortRunes {
		t.Fatalf("CJK title: %q", got)
	}
	if agentPerson("agent:MasterYip/视频字体") != "MasterYip" || agentPerson("agent:api") != "agent" || agentSubName("agent:ana/claude") != "claude" {
		t.Fatal("person / name split")
	}
}

func TestAgentSessionLabelsAcrossPayloads(t *testing.T) {
	app, _ := chatScopeApp(t)
	one := presenceAgentHeaders(app, "claude")
	one[AgentSessionHeader] = "cc-session-aaaa1111"
	two := presenceAgentHeaders(app, "claude")
	two[AgentSessionHeader] = "cc-session-bbbb2222"

	r := gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "Shared node"}, one)
	mustOK(t, r, "create")
	uid := r.body["unit"].(map[string]any)["uid"].(string)
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units/"+uid+"/comments", map[string]any{"body": "from two"}, two), "comment")

	// Presence: one entry per session, own label and colour, ids beside.
	got := presenceEntries(t, app, nil)
	if len(got) != 2 {
		t.Fatalf("want two session entries: %v", got)
	}
	labels := map[string]map[string]any{}
	for _, e := range got {
		labels[e["label"].(string)] = e
	}
	a, b := labels["claude/…1111"], labels["claude/…2222"]
	if a == nil || b == nil {
		t.Fatalf("labels: %v", got)
	}
	if a["color_key"] == b["color_key"] || a["agent_session"] != "cc-session-aaaa1111" || a["agent"] != "agent:claude" || a["person"] != "claude" {
		t.Fatalf("session identity: %v / %v", a, b)
	}

	// Activity and comments (the web unit payload).
	r = gpuCall(t, app, "GET", "/api/units/"+uid, nil, nil)
	mustOK(t, r, "unit")
	unit := r.body["unit"].(map[string]any)
	acts := unit["activity"].([]any)
	foundAct := false
	for _, x := range acts {
		o := x.(map[string]any)
		if o["action"] == "unit.create" {
			foundAct = o["actor_label"] == "claude/…1111" && o["agent_session"] == "cc-session-aaaa1111"
		}
	}
	if !foundAct {
		t.Fatalf("activity label: %v", acts)
	}
	comments := unit["comments"].([]any)
	if len(comments) != 1 || comments[0].(map[string]any)["author_label"] != "claude/…2222" ||
		comments[0].(map[string]any)["agent_session"] != "cc-session-bbbb2222" {
		t.Fatalf("comment label: %v", comments)
	}
	if _, ok := unit["worked_by"]; ok {
		t.Fatal("worked_by is for agents only")
	}

	// The agent API unit names who works on it.
	r = gpuCall(t, app, "GET", "/api/agent/v1/units/"+uid, nil, one)
	mustOK(t, r, "agent unit")
	worked, _ := r.body["unit"].(map[string]any)["worked_by"].([]any)
	if len(worked) != 2 {
		t.Fatalf("worked_by: %v", worked)
	}
	for _, x := range worked {
		o := x.(map[string]any)
		if o["person"] != "claude" || o["status"] != "external" || o["agent_session"] == nil || o["label"] == nil {
			t.Fatalf("worked_by row: %v", o)
		}
	}

	// Without a session the names stay as they were.
	plain := presenceAgentHeaders(app, "codex")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{"type": "task", "title": "Plain"}, plain), "plain create")
	r = gpuCall(t, app, "GET", "/api/activity", nil, nil)
	mustOK(t, r, "activity")
	for _, x := range r.body["activity"].([]any) {
		o := x.(map[string]any)
		if o["actor"] == "agent:codex" {
			if _, ok := o["actor_label"]; ok {
				t.Fatalf("plain write labelled: %v", o)
			}
		}
	}
}
