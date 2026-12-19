// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func dshFixtureRows(t *testing.T, name string, lines []int) []*pyjson.Object {
	t.Helper()
	all := fixtureLines(t, name)
	if len(lines) == 0 {
		lines = make([]int, len(all))
		for i := range all {
			lines[i] = i
		}
	}
	rows := make([]*pyjson.Object, 0, len(lines))
	for _, i := range lines {
		if i < 0 || i >= len(all) {
			t.Fatalf("fixture line index %d out of range (%d lines)", i, len(all))
		}
		rows = append(rows, pyjson.NewObject("t", "2026-12-19T08:00:00Z", "line", all[i]))
	}
	return rows
}

func dshJobTaskOf(it *pyjson.Object) *pyjson.Object {
	if it == nil {
		return nil
	}
	task, _ := it.Value("task").(*pyjson.Object)
	return task
}

func TestDSHBackgroundJobLifecycle(t *testing.T) {
	lines := fixtureLines(t, dshJobLifecycleFixture)
	idx := func(substr string) int {
		return fixtureIndex(t, lines, substr)
	}
	registerBg := idx(`"phase":"registered","jobId":"bash-5b1adc4231da44d5"`)
	resultBg := idx(`"callId":"call_bg_1","status":"completed"`)
	registerPromoted := idx(`"phase":"registered","jobId":"bash-8e6701cfb026448b"`)
	resultPromoted := idx(`"callId":"call_fg_2","status":"completed"`)
	settleBgText := idx(`"status":"completed","cause":"producer"`)

	// 1. Background job registered before its receipt: running, counted once,
	//    attached to the bash tool item by callId.
	rows := dshFixtureRows(t, dshJobLifecycleFixture, []int{0, 1, 2, registerBg, resultBg})
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rows})
	items := objects(tr.Value("items"))
	bgTool := dshToolByID(items, "dsh-call_bg_1")
	task := dshJobTaskOf(bgTool)
	if task == nil {
		t.Fatalf("background job task missing on tool item: %s", pyjson.Dumps(bgTool))
	}
	if strOr(task.Value("id")) != "bash-5b1adc4231da44d5" || strOr(task.Value("status")) != "running" ||
		!pyjson.Truthy(task.Value("background")) || strOr(task.Value("description")) != "Start E2E in background" {
		t.Fatalf("background job task = %s", pyjson.Dumps(task))
	}
	if b := busyFromItems(items); b.Background != 1 || b.Subagents != 0 {
		t.Fatalf("busy with running background job = %+v, want Background=1", b)
	}
	act := activityItems(items)
	foundBg := false
	for _, raw := range act {
		it := raw.(*pyjson.Object)
		if strOr(it.Value("id")) == "dsh-call_bg_1" {
			if task := dshJobTaskOf(it); task != nil && strOr(task.Value("status")) == "running" {
				foundBg = true
			}
		}
	}
	if !foundBg {
		t.Fatalf("activityItems missing running background job task: %s", pyjson.Dumps(tr.Value("items")))
	}
	sigRunning := tr.Value("signature")

	// 2. Foreground command result (no job event) is neither a task nor busy.
	rows = append(rows, dshFixtureRows(t, dshJobLifecycleFixture, []int{5, 6})...)
	tr = BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rows})
	items = objects(tr.Value("items"))
	if task := dshJobTaskOf(dshToolByID(items, "dsh-call_fg_1")); task != nil {
		t.Fatalf("foreground command must not get a background task: %s", pyjson.Dumps(task))
	}
	if b := busyFromItems(items); b.Background != 1 {
		t.Fatalf("busy with foreground + background = %+v, want Background=1", b)
	}

	// 3. A foreground call promoted to background becomes a running task keyed
	//    by the job id named in its receipt.
	rows = append(rows, dshFixtureRows(t, dshJobLifecycleFixture, []int{7, registerPromoted, resultPromoted})...)
	tr = BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rows})
	items = objects(tr.Value("items"))
	promotedTool := dshToolByID(items, "dsh-call_fg_2")
	promotedTask := dshJobTaskOf(promotedTool)
	if promotedTask == nil || strOr(promotedTask.Value("id")) != "bash-8e6701cfb026448b" ||
		strOr(promotedTask.Value("status")) != "running" || !pyjson.Truthy(promotedTask.Value("background")) {
		t.Fatalf("promoted job task = %s", pyjson.Dumps(promotedTask))
	}
	if b := busyFromItems(items); b.Background != 2 {
		t.Fatalf("busy with background + promoted job = %+v, want Background=2", b)
	}

	// 4. Turn end alone does not settle DSH background jobs; they outlive the
	//    turn until DSH emits job/settled.
	rowsTurnEnd := append(append([]*pyjson.Object{}, rows...), dshFixtureRows(t, dshJobLifecycleFixture,
		[]int{12, 13})...)
	tr = BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rowsTurnEnd})
	items = objects(tr.Value("items"))
	if b := busyFromItems(items); b.Background != 2 {
		t.Fatalf("turn end must not settle running DSH jobs; busy = %+v", b)
	}

	// 5. Registered + settled before any receipt still settles by jobId.
	rowsSettleFirst := dshFixtureRows(t, dshJobLifecycleFixture,
		[]int{0, 1, 2, registerBg, settleBgText, resultBg})
	tr = BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rowsSettleFirst})
	items = objects(tr.Value("items"))
	task = dshJobTaskOf(dshToolByID(items, "dsh-call_bg_1"))
	if task == nil || strOr(task.Value("status")) != "completed" {
		t.Fatalf("job settled before receipt = %s, want completed", pyjson.Dumps(task))
	}
	if exit, ok := pyIntValue(task.Value("exit_code")); !ok || exit != 0 {
		t.Fatalf("job settled exit_code = %v, want 0", task.Value("exit_code"))
	}
	if b := busyFromItems(items); b.Any() {
		t.Fatalf("busy after settlement = %+v, want zero", b)
	}

	// 6. Full fixture: both jobs settle with completed/killed and advance the
	//    transcript signature so a live transcript refresh sees the change.
	rowsFull := dshFixtureRows(t, dshJobLifecycleFixture, nil)
	trFull := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rowsFull})
	itemsFull := objects(trFull.Value("items"))
	bgTask := dshJobTaskOf(dshToolByID(itemsFull, "dsh-call_bg_1"))
	if bgTask == nil || strOr(bgTask.Value("status")) != "completed" || strOr(bgTask.Value("summary")) != "exit code: 0" || !bgTask.Has("ended_at") {
		t.Fatalf("completed background job task = %s", pyjson.Dumps(bgTask))
	}
	killTask := dshJobTaskOf(dshToolByID(itemsFull, "dsh-call_fg_2"))
	if killTask == nil || strOr(killTask.Value("status")) != "killed" || strOr(killTask.Value("cause")) != "kill" || !killTask.Has("ended_at") {
		t.Fatalf("killed background job task = %s", pyjson.Dumps(killTask))
	}
	if b := busyFromItems(itemsFull); b.Any() {
		t.Fatalf("busy after all jobs settle = %+v, want zero", b)
	}
	if sigRunning == trFull.Value("signature") {
		t.Fatalf("transcript signature did not change across job lifecycle")
	}
}

const dshJobLifecycleFixture = "dsh_job_lifecycle.jsonl"

func TestDSHBackgroundJobProcessRestartSettlesDangling(t *testing.T) {
	lines := fixtureLines(t, dshJobLifecycleFixture)
	idx := func(substr string) int {
		return fixtureIndex(t, lines, substr)
	}
	// Turn 1 registers a background job and does not settle it.
	rows := make([]*pyjson.Object, 0, 5)
	for _, i := range []int{0, 1, 2, idx(`"phase":"registered","jobId":"bash-5b1adc4231da44d5"`), idx(`"callId":"call_bg_1","status":"completed"`)} {
		rows = append(rows, pyjson.NewObject("t", "2026-12-19T08:00:00Z", "line", lines[i]))
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rows})
	if b := busyFromItems(objects(tr.Value("items"))); b.Background != 1 {
		t.Fatalf("pre-restart busy = %+v, want Background=1", b)
	}
	// A new DSH stream process emits an opening `session` event; process-local
	// jobs cannot survive it, so the stale running task settles as stopped.
	rows = append(rows, pyjson.NewObject("t", "2026-12-19T08:05:00Z", "line",
		`{"type":"session","sessionId":"session-dsh-bg-1","cwd":"/work"}`))
	tr = BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "running", Platform: "dsh", Stdout: rows})
	items := objects(tr.Value("items"))
	task := dshJobTaskOf(dshToolByID(items, "dsh-call_bg_1"))
	if task == nil || strOr(task.Value("status")) != "stopped" || !task.Has("ended_at") {
		t.Fatalf("restarted session task = %s, want stopped + ended_at", pyjson.Dumps(task))
	}
	if b := busyFromItems(items); b.Any() {
		t.Fatalf("restarted session busy = %+v, want zero", b)
	}

	// Terminal session status also settles an unfinished background task.
	trStopped := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg", Status: "stopped", Platform: "dsh", Stdout: rows[:5]})
	taskStopped := dshJobTaskOf(dshToolByID(objects(trStopped.Value("items")), "dsh-call_bg_1"))
	if taskStopped == nil || strOr(taskStopped.Value("status")) != "stopped" {
		t.Fatalf("stopped session task = %s, want stopped", pyjson.Dumps(taskStopped))
	}
}

func TestDSHBackgroundJobKillToolSettles(t *testing.T) {
	at := "2026-12-19T08:00:00Z"
	rows := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-dsh-bg-2","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"call_bg","tool":"bash","input":{"command":"sleep 300","description":"Wait","run_in_background":true}}`),
		pyjson.NewObject("t", at, "line", `{"type":"job","phase":"registered","jobId":"bash-71c0311c761a4d36","kind":"bash","label":"sleep 300","startedAt":1797669602016,"toolCall":{"callId":"call_bg","rootCallId":"call_bg"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"call_bg","status":"completed","result":"started background job bash-71c0311c761a4d36"}`),
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg2", Status: "running", Platform: "dsh", Stdout: rows})
	if b := busyFromItems(objects(tr.Value("items"))); b.Background != 1 {
		t.Fatalf("busy before kill = %+v, want Background=1", b)
	}
	// job_kill names job_id; even before the settle event arrives, Busy must not
	// keep reporting the killed job.
	rowsKill := append(append([]*pyjson.Object{}, rows...),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"call_kill","tool":"job_kill","input":{"job_id":"bash-71c0311c761a4d36"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"call_kill","status":"completed","result":"requested cancellation of job bash-71c0311c761a4d36"}`),
	)
	trKill := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bg2", Status: "running", Platform: "dsh", Stdout: rowsKill})
	if b := busyFromItems(objects(trKill.Value("items"))); b.Background != 0 {
		t.Fatalf("busy after job_kill = %+v, want Background=0", b)
	}
}
