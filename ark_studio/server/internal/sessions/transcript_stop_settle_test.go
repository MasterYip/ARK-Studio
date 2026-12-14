// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestFinalizeSettlesRunningToolsOnStoppedAndPreservesCacheForResume(t *testing.T) {
	dir := t.TempDir()
	m := &Manager{}
	s := &Session{ID: "s_stop_tool", Folder: dir}

	toolUse := pyjson.NewObject("t", "2026-12-13T09:00:01+00:00", "line",
		`{"type":"assistant","session_id":"s_stop_tool","uuid":"u1","message":{"id":"m1","content":[{"type":"tool_use","id":"toolu_cmd","name":"Bash","input":{"command":"sleep 60"}}]}}`)
	taskStarted := pyjson.NewObject("t", "2026-12-13T09:00:02+00:00", "line",
		`{"type":"system","subtype":"task_started","task_id":"tk_cmd","tool_use_id":"toolu_cmd","task_type":"bash","description":"sleep 60","session_id":"s_stop_tool","uuid":"u2"}`)
	appendLog(t, dir, []*pyjson.Object{toolUse, taskStarted})

	// 1. Active running session keeps tool.status == "running" and streaming == true.
	runningTr, _ := m.cachedTranscript(s, TranscriptInput{
		SessionID: s.ID, Status: "running", Prompt: "run sleep", Platform: "claude",
	}, "")
	runTool := findItemByID(runningTr, "toolu_cmd")
	if runTool == nil {
		t.Fatal("missing toolu_cmd in running transcript")
	}
	if runTool.Value("status") != "running" {
		t.Fatalf("running session tool status = %v, want running", runTool.Value("status"))
	}
	if runTool.Value("streaming") != true {
		t.Fatalf("running session last tool streaming = %v, want true", runTool.Value("streaming"))
	}
	if task, _ := runTool.Value("task").(*pyjson.Object); task == nil || task.Value("status") != "running" {
		t.Fatalf("running session task status = %v, want running", task)
	}

	// 2. Manually stopped session settles running tool and its task to "stopped", clears streaming.
	stoppedTr, _ := m.cachedTranscript(s, TranscriptInput{
		SessionID: s.ID, Status: "stopped", Prompt: "run sleep", Platform: "claude",
	}, "")
	stopTool := findItemByID(stoppedTr, "toolu_cmd")
	if stopTool == nil {
		t.Fatal("missing toolu_cmd in stopped transcript")
	}
	if stopTool.Value("status") != "stopped" {
		t.Fatalf("stopped session tool status = %v, want stopped", stopTool.Value("status"))
	}
	if stopTool.Has("streaming") {
		t.Fatalf("stopped session tool must not have streaming flag: %v", stopTool.Value("streaming"))
	}
	if task, _ := stopTool.Value("task").(*pyjson.Object); task == nil || task.Value("status") != "stopped" {
		t.Fatalf("stopped session task status = %v, want stopped", task)
	}

	// Errored session also settles running tool to "stopped".
	erroredTr, _ := m.cachedTranscript(s, TranscriptInput{
		SessionID: s.ID, Status: "errored", Prompt: "run sleep", Platform: "claude",
	}, "")
	errTool := findItemByID(erroredTr, "toolu_cmd")
	if errTool == nil || errTool.Value("status") != "stopped" {
		t.Fatalf("errored session tool status = %v, want stopped", errTool)
	}

	// 3. Cached b.items was NOT destructively mutated: resuming and feeding tool_result completes cleanly.
	c := m.tcache.m[s.ID]
	if c == nil || c.b.tools["toolu_cmd"] == nil {
		t.Fatal("expected cached builder tool entry")
	}
	if c.b.tools["toolu_cmd"].Value("status") != "running" {
		t.Fatalf("cached b.items tool mutated to %v, want running", c.b.tools["toolu_cmd"].Value("status"))
	}
	if task, _ := c.b.tools["toolu_cmd"].Value("task").(*pyjson.Object); task == nil || task.Value("status") != "running" {
		t.Fatalf("cached b.items task mutated to %v, want running", task)
	}

	toolResult := pyjson.NewObject("t", "2026-12-13T09:00:05+00:00", "line",
		`{"type":"user","session_id":"s_stop_tool","uuid":"u3","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_cmd","content":"finished"}]}}`)
	appendLog(t, dir, []*pyjson.Object{toolResult})
	resumedTr, _ := m.cachedTranscript(s, TranscriptInput{
		SessionID: s.ID, Status: "running", Prompt: "run sleep", Platform: "claude",
	}, "")
	resumedTool := findItemByID(resumedTr, "toolu_cmd")
	if resumedTool == nil || resumedTool.Value("status") != "ok" || resumedTool.Value("output") != "finished" {
		t.Fatalf("resumed tool did not complete cleanly: %v", resumedTool)
	}
}

func TestFinalizeIdleWaitingSettlesRegularToolKeepsBackgroundTask(t *testing.T) {
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", "2026-12-13T09:00:01+00:00", "line",
			`{"type":"assistant","session_id":"s_idle","uuid":"u1","message":{"id":"m1","content":[{"type":"tool_use","id":"toolu_fg","name":"Bash","input":{"command":"make build"}},{"type":"tool_use","id":"toolu_bg","name":"Bash","input":{"command":"npm run dev","run_in_background":true}}]}}`),
		pyjson.NewObject("t", "2026-12-13T09:00:02+00:00", "line",
			`{"type":"system","subtype":"task_started","task_id":"tk_bg","tool_use_id":"toolu_bg","task_type":"bash","description":"npm run dev","session_id":"s_idle","uuid":"u2"}`),
	}
	tr := BuildTranscript(TranscriptInput{
		SessionID: "s_idle",
		Status:    "idle",
		Waiting:   true,
		Platform:  "claude",
		Stdout:    stdout,
	})
	fg := findItemByID(tr, "toolu_fg")
	bg := findItemByID(tr, "toolu_bg")
	if fg == nil || bg == nil {
		t.Fatalf("expected both fg and bg tools, got fg=%v bg=%v", fg, bg)
	}
	if fg.Value("status") != "stopped" {
		t.Fatalf("idle waiting foreground tool status = %v, want stopped", fg.Value("status"))
	}
	if bg.Value("status") != "running" {
		t.Fatalf("idle waiting background tool status = %v, want running", bg.Value("status"))
	}
	if task, _ := bg.Value("task").(*pyjson.Object); task == nil || task.Value("status") != "running" {
		t.Fatalf("idle waiting background task status = %v, want running", task)
	}

	// Same transcript under an active turn keeps both running.
	activeTr := BuildTranscript(TranscriptInput{
		SessionID: "s_idle",
		Status:    "running",
		Waiting:   false,
		Platform:  "claude",
		Stdout:    stdout,
	})
	if got := findItemByID(activeTr, "toolu_fg"); got == nil || got.Value("status") != "running" {
		t.Fatalf("active session foreground tool status = %v, want running", got)
	}
	if tr.Value("signature") == activeTr.Value("signature") {
		t.Fatalf("idle waiting signature should differ from active signature")
	}
}

func TestFinalizeSettlesToolsForFailedAndArchivedSessions(t *testing.T) {
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", "2026-12-13T09:00:01+00:00", "line",
			`{"type":"assistant","session_id":"s_term","uuid":"u1","message":{"id":"m1","content":[{"type":"tool_use","id":"toolu_term","name":"Bash","input":{"command":"pytest","run_in_background":true}}]}}`),
		pyjson.NewObject("t", "2026-12-13T09:00:02+00:00", "line",
			`{"type":"system","subtype":"task_started","task_id":"tk_term","tool_use_id":"toolu_term","task_type":"bash","description":"pytest","session_id":"s_term","uuid":"u2"}`),
	}
	for _, status := range []string{"failed", "archived"} {
		tr := BuildTranscript(TranscriptInput{
			SessionID: "s_term",
			Status:    status,
			Platform:  "claude",
			Stdout:    stdout,
		})
		tool := findItemByID(tr, "toolu_term")
		if tool == nil {
			t.Fatalf("status=%s: missing toolu_term", status)
		}
		if tool.Value("status") != "stopped" {
			t.Fatalf("status=%s: tool status = %v, want stopped", status, tool.Value("status"))
		}
		if tool.Has("streaming") {
			t.Fatalf("status=%s: tool must not have streaming flag", status)
		}
		if task, _ := tool.Value("task").(*pyjson.Object); task == nil || task.Value("status") != "stopped" {
			t.Fatalf("status=%s: task status = %v, want stopped", status, task)
		}
	}
}

func TestSettleToolItemsRecognizesAllRunningTaskStatuses(t *testing.T) {
	for _, taskStatus := range []string{"running", "started", "in_progress", "pending", "queued", "async_launched", "launched"} {
		origTask := pyjson.NewObject("id", "tk_1", "type", "agent", "status", taskStatus, "background", true)
		origTool := pyjson.NewObject("id", "toolu_1", "type", "tool", "status", "ok", "task", origTask)

		settled := settleToolItems([]*pyjson.Object{origTool}, true, false)
		gotTask, _ := settled[0].Value("task").(*pyjson.Object)
		if gotTask == nil || gotTask.Value("status") != "stopped" {
			t.Fatalf("taskStatus=%s: settled task status = %v, want stopped", taskStatus, gotTask)
		}
		// Original item/task must not be mutated.
		if origTask.Value("status") != taskStatus {
			t.Fatalf("taskStatus=%s: original task mutated to %v", taskStatus, origTask.Value("status"))
		}
	}
}

func findItemByID(tr *pyjson.Object, id string) *pyjson.Object {
	raw, _ := tr.Value("items").([]any)
	for _, entry := range raw {
		if obj, ok := entry.(*pyjson.Object); ok && strOr(obj.Value("id")) == id {
			return obj
		}
	}
	return nil
}
