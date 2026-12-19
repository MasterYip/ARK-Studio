// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

const dshSubagentLifecycleFixture = "dsh_subagent_lifecycle.jsonl"

// T-0831: DSH persists and emits subagent/catalog + subagent settlement edges,
// which the stream bridge forwards as `subagent` records. A finished child must
// settle without any later list_agents snapshot; an active child stays running;
// a new DSH process (`session`), tree quiescence (`final`) or a stopped parent
// settles any still-running child tasks.
func TestDSHSubagentLifecycleSettlesWithoutListAgents(t *testing.T) {
	// Prefix before the two settlement records: all four children still run.
	activeRows := dshFixtureRows(t, dshSubagentLifecycleFixture, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13})
	activeTr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh", Stdout: activeRows})
	activeItems := objects(activeTr.Value("items"))
	if b := busyFromItems(activeItems); b.Subagents != 4 || b.NativeSubagents != 4 || b.Background != 0 {
		t.Fatalf("busy before settlements = %+v, want 4 native subagents", b)
	}

	// Full fixture: alpha completed, gamma failed, beta + unnamed delta still
	// run, with no list_agents call anywhere in the stream.
	rows := dshFixtureRows(t, dshSubagentLifecycleFixture, nil)
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh", Stdout: rows})
	items := objects(tr.Value("items"))
	alpha := dshToolByID(items, "dsh-call_alpha")
	beta := dshToolByID(items, "dsh-call_beta")
	gamma := dshToolByID(items, "dsh-call_gamma")
	delta := dshToolByID(items, "dsh-call_delta")
	if got := dshTaskStatus(alpha); got != "completed" {
		t.Fatalf("alpha status = %q, want completed", got)
	}
	if got := dshTaskStatus(gamma); got != "failed" {
		t.Fatalf("gamma status = %q, want failed", got)
	}
	if got := dshTaskStatus(beta); got != "running" {
		t.Fatalf("beta status = %q, want running", got)
	}
	if got := dshTaskStatus(delta); got != "running" {
		t.Fatalf("unnamed delta status = %q, want running", got)
	}
	for _, tc := range []struct {
		name string
		it   *pyjson.Object
		want string
	}{
		{"alpha", alpha, "completed"},
		{"gamma", gamma, "failed"},
	} {
		task := dshJobTaskOf(tc.it)
		if task == nil {
			t.Fatalf("%s task missing", tc.name)
		}
		if !task.Has("ended_at") || strOr(task.Value("ended_at")) == "" {
			t.Fatalf("%s settled task missing ended_at: %s", tc.name, pyjson.Dumps(task))
		}
		if strOr(task.Value("child_id")) != "child-"+tc.name {
			t.Fatalf("%s child_id = %v", tc.name, task.Value("child_id"))
		}
		if strOr(task.Value("stop_reason")) == "" || strOr(task.Value("summary")) == "" {
			t.Fatalf("%s missing stop_reason/summary: %s", tc.name, pyjson.Dumps(task))
		}
	}
	deltaTask := dshJobTaskOf(delta)
	if deltaTask == nil || strOr(deltaTask.Value("child_id")) != "child-delta" ||
		!strings.HasSuffix(strOr(deltaTask.Value("id")), ":agent-1") {
		t.Fatalf("unnamed delta task = %s", pyjson.Dumps(deltaTask))
	}
	if b := busyFromItems(items); b.Subagents != 2 || b.NativeSubagents != 2 || b.Background != 0 {
		t.Fatalf("busy after alpha/gamma settled = %+v, want 2 running subagents", b)
	}
	// Activity data carries the same settled statuses so sidebar/busy/Android agree.
	for _, raw := range activityItems(items) {
		it := raw.(*pyjson.Object)
		if strOr(it.Value("id")) == "dsh-call_alpha" && dshTaskStatus(it) != "completed" {
			t.Fatalf("activityItems alpha = %s", pyjson.Dumps(it))
		}
	}
	if tr.Value("signature") == activeTr.Value("signature") {
		t.Fatal("signature must change after subagent settlement")
	}
	// Cold-resume `started` without a name reactivates alpha via the catalog
	// childId mapping; a childId-only settlement settles the unnamed delta.
	extra := []*pyjson.Object{
		pyjson.NewObject("t", "2026-12-19T08:00:01Z", "line", `{"type":"subagent","phase":"started","childId":"child-alpha"}`),
		pyjson.NewObject("t", "2026-12-19T08:00:02Z", "line", `{"type":"subagent","phase":"settled","childId":"child-delta","stopReason":"aborted"}`),
	}
	tr2 := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh",
		Stdout: append(append([]*pyjson.Object{}, rows...), extra...)})
	items2 := objects(tr2.Value("items"))
	if got := dshTaskStatus(dshToolByID(items2, "dsh-call_alpha")); got != "running" {
		t.Fatalf("alpha after started = %q, want running", got)
	}
	if task := dshJobTaskOf(dshToolByID(items2, "dsh-call_alpha")); task == nil || task.Has("ended_at") {
		t.Fatalf("reactivated alpha kept ended_at: %s", pyjson.Dumps(task))
	}
	if got := dshTaskStatus(dshToolByID(items2, "dsh-call_delta")); got != "stopped" {
		t.Fatalf("delta after childId settlement = %q, want stopped", got)
	}
	if b := busyFromItems(items2); b.Subagents != 2 {
		t.Fatalf("busy after reactivation = %+v, want 2 (alpha + beta)", b)
	}
}

func TestDSHSubagentLifecycleSettlesOnSessionBoundaryAndFinal(t *testing.T) {
	base := dshFixtureRows(t, dshSubagentLifecycleFixture, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13})
	appendRow := func(rows []*pyjson.Object, line string) []*pyjson.Object {
		return append(rows, pyjson.NewObject("t", "2026-12-19T08:00:05Z", "line", line))
	}

	// A fresh DSH `session` event means the old process (and all its children)
	// is gone: remaining running subagent tasks settle to stopped.
	nextSession := appendRow(append([]*pyjson.Object{}, base...),
		`{"type":"session","sessionId":"session-dsh-sub-1","cwd":"/work"}`)
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh", Stdout: nextSession})
	items := objects(tr.Value("items"))
	for _, id := range []string{"dsh-call_alpha", "dsh-call_beta", "dsh-call_gamma", "dsh-call_delta"} {
		if got := dshTaskStatus(dshToolByID(items, id)); got != "stopped" {
			t.Fatalf("%s after new session = %q, want stopped", id, got)
		}
	}
	if b := busyFromItems(items); b.Any() {
		t.Fatalf("busy after new session = %+v, want zero", b)
	}

	// ARK's stream bridge only writes `final` after DSH waitForTreeWork returns
	// false (tree quiescent), so any still-marked-running child at final is stale.
	finalRows := appendRow(append([]*pyjson.Object{}, base...),
		`{"type":"final","sessionId":"session-dsh-sub-1","reason":{"kind":"completed"},"text":"Done."}`)
	trFinal := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh", Stdout: finalRows})
	finalItems := objects(trFinal.Value("items"))
	if got := dshTaskStatus(dshToolByID(finalItems, "dsh-call_beta")); got != "inactive" {
		t.Fatalf("beta after final = %q, want inactive", got)
	}
	if b := busyFromItems(finalItems); b.Any() {
		t.Fatalf("busy after final = %+v, want zero", b)
	}
}

func TestDSHSubagentLifecycleParentStopAndLateReceipt(t *testing.T) {
	base := dshFixtureRows(t, dshSubagentLifecycleFixture, []int{0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13})
	stopped := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "stopped", Platform: "dsh", Stdout: base})
	stoppedItems := objects(stopped.Value("items"))
	for _, id := range []string{"dsh-call_alpha", "dsh-call_beta", "dsh-call_gamma", "dsh-call_delta"} {
		if got := dshTaskStatus(dshToolByID(stoppedItems, id)); got != "stopped" {
			t.Fatalf("%s in stopped parent = %q, want stopped", id, got)
		}
	}
	if b := busyFromItems(stoppedItems); b.Any() {
		t.Fatalf("busy in stopped parent = %+v, want zero", b)
	}

	// A duplicated/replayed start receipt arriving after settlement must not
	// flip the finished task back to running.
	rows := dshFixtureRows(t, dshSubagentLifecycleFixture, []int{0, 2, 3, 4})
	rows = append(rows,
		pyjson.NewObject("t", "2026-12-19T08:00:01Z", "line",
			`{"type":"subagent","phase":"settled","childId":"child-alpha","name":"alpha","stopReason":"completed"}`),
		pyjson.NewObject("t", "2026-12-19T08:00:02Z", "line",
			`{"type":"tool_result","callId":"call_alpha","status":"completed","result":"started subagent alpha"}`),
	)
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh", Stdout: rows})
	alpha := dshToolByID(objects(tr.Value("items")), "dsh-call_alpha")
	if got := dshTaskStatus(alpha); got != "completed" {
		t.Fatalf("late start receipt resurrected alpha = %q, want completed", got)
	}
	if b := busyFromItems(objects(tr.Value("items"))); b.Any() {
		t.Fatalf("busy after late receipt = %+v, want zero", b)
	}

	// An unnamed child settles before its start receipt reveals its catalog
	// name: the receipt must apply the remembered settlement instead of
	// resurrecting it as running.
	unnamed := dshFixtureRows(t, dshSubagentLifecycleFixture, []int{0, 11, 12})
	unnamed = append(unnamed,
		pyjson.NewObject("t", "2026-12-19T08:00:01Z", "line",
			`{"type":"subagent","phase":"settled","childId":"child-delta","name":"agent-1","stopReason":"completed"}`),
		pyjson.NewObject("t", "2026-12-19T08:00:02Z", "line",
			`{"type":"tool_result","callId":"call_delta","status":"completed","result":"started subagent agent-1"}`),
	)
	trUnnamed := BuildTranscript(TranscriptInput{SessionID: "s_dsh_life", Status: "running", Platform: "dsh", Stdout: unnamed})
	delta := dshToolByID(objects(trUnnamed.Value("items")), "dsh-call_delta")
	if got := dshTaskStatus(delta); got != "completed" {
		t.Fatalf("early settlement of unnamed child = %q, want completed", got)
	}
	if task := dshJobTaskOf(delta); task == nil || strOr(task.Value("child_id")) != "child-delta" {
		t.Fatalf("early-settled unnamed child task = %s", pyjson.Dumps(task))
	}
	if b := busyFromItems(objects(trUnnamed.Value("items"))); b.Any() {
		t.Fatalf("busy after early unnamed settlement = %+v, want zero", b)
	}
}
