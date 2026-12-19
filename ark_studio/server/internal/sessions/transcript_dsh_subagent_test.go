// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func dshToolByID(items []*pyjson.Object, id string) *pyjson.Object {
	for _, it := range items {
		if it.Value("type") == "tool" && strOr(it.Value("id")) == id {
			return it
		}
	}
	return nil
}

func dshTaskStatus(it *pyjson.Object) string {
	if it == nil {
		return ""
	}
	if task, _ := it.Value("task").(*pyjson.Object); task != nil {
		return strOr(task.Value("status"))
	}
	return ""
}

func TestDSHSubagentRunningStateReconcilesFromListAgents(t *testing.T) {
	at := "2026-12-19T08:00:00Z"
	base := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-dsh-sub","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"c1","tool":"subagent","input":{"name":"alpha","description":"Alpha task","prompt":"do alpha"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"c1","status":"completed","result":"started subagent alpha"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"c2","tool":"subagent","input":{"name":"beta","description":"Beta task","prompt":"do beta"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"c2","status":"completed","result":"started subagent beta"}`),
	}
	build := func(extra ...*pyjson.Object) []*pyjson.Object {
		rows := append(append([]*pyjson.Object{}, base...), extra...)
		tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_sub", Status: "running", Platform: "dsh", Stdout: rows})
		return objects(tr.Value("items"))
	}

	// Both subagent calls are accepted immediately (tool_result completed) but
	// the children keep running: list_agents reports alpha running, beta inactive.
	snapshot1 := pyjson.NewObject("t", at, "line",
		`{"type":"tool_call","callId":"c3","tool":"list_agents","input":{}}`)
	result1 := pyjson.NewObject("t", at, "line",
		`{"type":"tool_result","callId":"c3","status":"completed","result":"lead [running] — root agent\nalpha [running] — Alpha task\nbeta [inactive] — Beta task"}`)
	items := build(snapshot1, result1)
	alpha, beta := dshToolByID(items, "dsh-c1"), dshToolByID(items, "dsh-c2")
	if got := dshTaskStatus(alpha); got != "running" {
		t.Fatalf("alpha task status = %q, want running", got)
	}
	if got := dshTaskStatus(beta); got != "inactive" {
		t.Fatalf("beta task status = %q, want inactive", got)
	}
	if b := busyFromItems(items); b.Subagents != 1 || b.NativeSubagents != 1 || b.Background != 0 {
		t.Fatalf("busy with alpha running = %+v, want Subagents=1 NativeSubagents=1", b)
	}
	for _, raw := range activityItems(items) {
		it := raw.(*pyjson.Object)
		if strOr(it.Value("id")) == "dsh-c1" {
			task, _ := it.Value("task").(*pyjson.Object)
			if task == nil || task.Value("status") != "running" {
				t.Fatalf("activityItems lost running task on alpha: %s", pyjson.Dumps(it))
			}
		}
	}

	// A later snapshot flips which child runs; re-activating an inactive child works.
	snapshot2 := pyjson.NewObject("t", "2026-12-19T08:00:01Z", "line",
		`{"type":"tool_call","callId":"c4","tool":"list_agents","input":{}}`)
	result2 := pyjson.NewObject("t", "2026-12-19T08:00:01Z", "line",
		`{"type":"tool_result","callId":"c4","status":"completed","result":"lead [running] — root agent\nalpha [inactive] — Alpha task\nbeta [running] — Beta task"}`)
	items = build(snapshot1, result1, snapshot2, result2)
	if dshTaskStatus(dshToolByID(items, "dsh-c1")) != "inactive" || dshTaskStatus(dshToolByID(items, "dsh-c2")) != "running" {
		t.Fatalf("snapshot flip failed: alpha=%q beta=%q", dshTaskStatus(dshToolByID(items, "dsh-c1")), dshTaskStatus(dshToolByID(items, "dsh-c2")))
	}
	if b := busyFromItems(items); b.Subagents != 1 {
		t.Fatalf("busy after flip = %+v, want Subagents=1", b)
	}

	// All inactive settles the subagents; incomplete/unparseable snapshots keep state.
	snapshot3 := pyjson.NewObject("t", "2026-12-19T08:00:02Z", "line",
		`{"type":"tool_call","callId":"c5","tool":"list_agents","input":{}}`)
	result3 := pyjson.NewObject("t", "2026-12-19T08:00:02Z", "line",
		`{"type":"tool_result","callId":"c5","status":"completed","result":"lead [running] — root agent\nalpha [inactive] — Alpha task\nbeta [inactive] — Beta task"}`)
	items = build(snapshot1, result1, snapshot2, result2, snapshot3, result3)
	if b := busyFromItems(items); b.Any() {
		t.Fatalf("busy with all inactive = %+v, want zero", b)
	}
	broken := build(snapshot1, result1, snapshot2, result2, pyjson.NewObject("t", "2026-12-19T08:00:03Z", "line",
		`{"type":"tool_call","callId":"c6","tool":"list_agents","input":{}}`), pyjson.NewObject("t", "2026-12-19T08:00:03Z", "line",
		`{"type":"tool_result","callId":"c6","status":"completed","result":"lead [running] — root agent\ngarbled row"}`))
	if dshTaskStatus(dshToolByID(broken, "dsh-c2")) != "running" {
		t.Fatalf("malformed list_agents output must not settle running subagent, got %q", dshTaskStatus(dshToolByID(broken, "dsh-c2")))
	}

	// Unnamed subagent resolves its name from the start receipt; an absent row
	// in a complete tree snapshot settles it.
	unnamed := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-dsh-sub2","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"g1","tool":"subagent","input":{"description":"Gamma task","prompt":"do gamma"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"g1","status":"completed","result":"started subagent gamma"}`),
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_sub2", Status: "running", Platform: "dsh", Stdout: unnamed})
	unnamedItems := objects(tr.Value("items"))
	gamma := dshToolByID(unnamedItems, "dsh-g1")
	if gamma == nil || dshTaskStatus(gamma) != "running" || !strings.HasSuffix(strOr(gamma.Value("task").(*pyjson.Object).Value("id")), ":gamma") {
		t.Fatalf("unnamed subagent task = %s", pyjson.Dumps(gamma))
	}
	tr2 := BuildTranscript(TranscriptInput{SessionID: "s_dsh_sub2", Status: "running", Platform: "dsh", Stdout: append(append([]*pyjson.Object{}, unnamed...),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"g2","tool":"list_agents","input":{}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"g2","status":"completed","result":"lead [running] — root agent"}`),
	)})
	if got := dshTaskStatus(dshToolByID(objects(tr2.Value("items")), "dsh-g1")); got != "inactive" {
		t.Fatalf("absent subagent in complete snapshot task status = %q, want inactive", got)
	}
}
