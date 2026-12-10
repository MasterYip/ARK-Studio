// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func tool(id, name string, input *pyjson.Object, task *pyjson.Object) *pyjson.Object {
	it := pyjson.NewObject("id", id, "type", "tool", "name", name, "status", "completed", "input", input)
	if task != nil {
		it.Set("task", task)
	}
	return it
}

func TestBusyCountsRunningWorkButNotTheWatcher(t *testing.T) {
	items := []*pyjson.Object{
		tool("a", "Task", pyjson.NewObject("description", "Survey"), pyjson.NewObject("id", "t1", "type", "agent", "status", "running")),
		tool("b", "Task", pyjson.NewObject("description", "Done"), pyjson.NewObject("id", "t2", "type", "agent", "status", "completed")),
		tool("c", "Bash", pyjson.NewObject("command", "npm run build", "run_in_background", true),
			pyjson.NewObject("id", "sh1", "type", "command", "status", "running")),
		tool("d", "Bash", pyjson.NewObject("command", "powershell -File ark-watch.ps1", "run_in_background", true),
			pyjson.NewObject("id", "sh2", "type", "command", "status", "running")),
		tool("e", "Bash", pyjson.NewObject("command", "sleep 600", "run_in_background", true),
			pyjson.NewObject("id", "sh3", "type", "command", "status", "running")),
		tool("f", "KillShell", pyjson.NewObject("shell_id", "sh3"), nil),
		pyjson.NewObject("id", "k1", "type", "task", "task", pyjson.NewObject("id", "t9", "type", "command", "status", "failed")),
	}
	b := busyFromItems(items)
	if b.Subagents != 1 || b.Background != 1 {
		t.Fatalf("busy = %+v, want 1 sub-agent and 1 background task", b)
	}
	if busyFromItems(items[3:4]).Any() {
		t.Fatal("the ARK watcher alone is not background work")
	}
	if !IsWatcher("", "Watch ARK updates (ark-watch.sh)") || IsWatcher("go test ./...") {
		t.Fatal("watcher detection")
	}
}

func TestBusyAndActivityParityAllProviders(t *testing.T) {
	items := []*pyjson.Object{
		// Gemini CLI built-in subagent (tool-only, running)
		pyjson.NewObject("id", "g-1", "type", "tool", "name", "codebase_investigator", "status", "running",
			"input", pyjson.NewObject("objective", "Map auth")),
		// Gemini CLI finished subagent (should be in activityItems, NOT counted as busy)
		pyjson.NewObject("id", "g-2", "type", "tool", "name", "generalist", "status", "ok",
			"input", pyjson.NewObject("prompt", "Refactor")),
		// Gemini CLI background shell command (running)
		pyjson.NewObject("id", "g-3", "type", "tool", "name", "run_shell_command", "status", "running",
			"input", pyjson.NewObject("command", "npm run dev", "is_background", true)),
		// Gemini CLI foreground shell command with "(none)" Background PIDs -> NOT background
		pyjson.NewObject("id", "g-4", "type", "tool", "name", "run_shell_command", "status", "ok",
			"input", pyjson.NewObject("command", "git status"),
			"output", "Command: git status\nExit Code: 0\nBackground PIDs: (none)"),
		// Antigravity swarm add (active worker) + swarm add (killed worker) + swarm status (ignored)
		pyjson.NewObject("id", "a-1", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "add", "name", "worker-1", "brief", "Verify API")),
		pyjson.NewObject("id", "a-2", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "add", "name", "worker-2", "brief", "Done work")),
		pyjson.NewObject("id", "a-3", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "kill", "name", "worker-2")),
		pyjson.NewObject("id", "a-4", "type", "tool", "name", "swarm", "status", "ok",
			"input", pyjson.NewObject("action", "status")),
		// Antigravity define_subagent -> NOT a running subagent
		pyjson.NewObject("id", "a-5", "type", "tool", "name", "define_subagent", "status", "ok",
			"input", pyjson.NewObject("Name", "reviewer")),
		// Antigravity run_workflow (running)
		pyjson.NewObject("id", "a-6", "type", "tool", "name", "run_workflow", "status", "running",
			"input", pyjson.NewObject("Description", "Fan out tests")),
		// Antigravity read_file whose contents mention "background task with task id:" -> NEVER false positive!
		pyjson.NewObject("id", "a-7", "type", "tool", "name", "read_file", "status", "ok",
			"input", pyjson.NewObject("Path", "antigravity_tasks.go"),
			"output", `// "Tool is running as a background task with task id: conv/task-14"`),
		// Foreground run_command that printed quoted log line -> NEVER false positive!
		pyjson.NewObject("id", "a-8", "type", "tool", "name", "run_command", "status", "ok",
			"input", pyjson.NewObject("CommandLine", "grep background antigravity_tasks.go"),
			"output", "Command exited with code 0.\nline 12: Tool is running as a background task with task id: x/task-1"),
		// Antigravity schedule (running) -> kept in activityItems AND counted in busy
		pyjson.NewObject("id", "a-9", "type", "tool", "name", "schedule", "status", "ok",
			"input", pyjson.NewObject("DurationSeconds", int64(300), "Prompt", "Check build"),
			"task", pyjson.NewObject("id", "conv/task-9", "type", "command", "background", true, "status", "running")),
	}

	b := busyFromItems(items)
	// Running subagents: g-1 (codebase_investigator), a-1 (swarm worker-1), a-6 (run_workflow) => 3
	// Running background: g-3 (run_shell_command is_background), a-9 (schedule) => 2
	if b.Subagents != 3 || b.NativeSubagents != 3 || b.Background != 2 {
		t.Fatalf("busyFromItems = %+v, want Subagents=3 NativeSubagents=3 Background=2", b)
	}

	act := activityItems(items)
	gotIDs := map[string]bool{}
	for _, raw := range act {
		o := raw.(*pyjson.Object)
		gotIDs[strOr(o.Value("id"))] = true
	}
	for _, want := range []string{"g-1", "g-2", "g-3", "a-1", "a-2", "a-3", "a-6", "a-9"} {
		if !gotIDs[want] {
			t.Errorf("activityItems missing %q; got %v", want, gotIDs)
		}
	}
	for _, drop := range []string{"g-4", "a-4", "a-5", "a-7", "a-8"} {
		if gotIDs[drop] {
			t.Errorf("activityItems should not include %q", drop)
		}
	}
}

func TestBusyAndActivityParityClaudeCodexGeminiAgy(t *testing.T) {
	items := []*pyjson.Object{
		// Claude: foreground Bash with task.background=false MUST NOT count in busy or activityItems.
		pyjson.NewObject("id", "c-fg", "type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "echo hi"),
			"task", pyjson.NewObject("id", "fg1", "type", "command", "background", false, "status", "running")),
		// Claude: background Bash (running) -> counted.
		pyjson.NewObject("id", "c-bg", "type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "pytest -q", "run_in_background", true),
			"task", pyjson.NewObject("id", "bg1", "type", "command", "background", true, "status", "running")),
		// Claude: watcher background Bash -> kept in activityItems, excluded from busy.Background.
		pyjson.NewObject("id", "c-watch", "type", "tool", "name", "Bash", "status", "ok",
			"input", pyjson.NewObject("command", "ark-server agent watch --until-update", "run_in_background", true),
			"task", pyjson.NewObject("id", "w1", "type", "command", "background", true, "status", "running")),
		// Claude: tool-only async Agent (meta.isAsync=true, no task object) -> counted in busy.Subagents!
		pyjson.NewObject("id", "c-async", "type", "tool", "name", "Agent", "status", "ok",
			"input", pyjson.NewObject("description", "Async audit", "run_in_background", true),
			"meta", pyjson.NewObject("isAsync", true, "agentId", "ag_async_1")),
		// Codex: spawned agent closed via codex.close_agent (tool-only receiver kill) -> NOT busy!
		pyjson.NewObject("id", "x-spawn", "type", "tool", "name", "spawn_agent", "status", "ok",
			"input", pyjson.NewObject("description", "Codex worker"),
			"task", pyjson.NewObject("id", "thr_1", "type", "agent", "status", "running")),
		pyjson.NewObject("id", "x-close", "type", "tool", "name", "codex.close_agent", "status", "ok",
			"input", pyjson.NewObject("receivers", []any{"thr_1"})),
		// Gemini: running codebase_investigator -> counted in busy.Subagents.
		pyjson.NewObject("id", "g-sub", "type", "tool", "name", "codebase_investigator", "status", "running",
			"input", pyjson.NewObject("objective", "Scan routes")),
		// Gemini: run_shell_command with active Background PIDs -> counted in busy.Background.
		pyjson.NewObject("id", "g-bg", "type", "tool", "name", "run_shell_command", "status", "ok",
			"input", pyjson.NewObject("command", "python3 -m http.server &"),
			"output", "Command: python3 -m http.server &\nExit Code: 0\nBackground PIDs: 4242"),
		// Antigravity: running invoke_subagent -> counted in busy.Subagents.
		pyjson.NewObject("id", "a-sub", "type", "tool", "name", "invoke_subagent", "status", "ok",
			"input", pyjson.NewObject("Role", "Telemetry Fixer"),
			"task", pyjson.NewObject("id", "conv-agy-1", "type", "agent", "background", true, "status", "running")),
	}

	b := busyFromItems(items)
	// Running subagents: c-async, g-sub, a-sub = 3 (x-spawn was closed by codex.close_agent!)
	// Running background: c-bg, g-bg = 2 (c-fg has background=false; c-watch is watcher!)
	if b.Subagents != 3 || b.NativeSubagents != 3 || b.Background != 2 {
		t.Fatalf("4-provider busyFromItems = %+v, want Subagents=3 NativeSubagents=3 Background=2", b)
	}

	act := activityItems(items)
	got := map[string]bool{}
	for _, raw := range act {
		got[strOr(raw.(*pyjson.Object).Value("id"))] = true
	}
	if got["c-fg"] {
		t.Errorf("activityItems must exclude foreground Bash c-fg")
	}
	for _, want := range []string{"c-bg", "c-watch", "c-async", "x-spawn", "x-close", "g-sub", "g-bg", "a-sub"} {
		if !got[want] {
			t.Errorf("activityItems missing %q (got %v)", want, got)
		}
	}

	// Verify Codex close_agent without agents_states settles task to stopped + advances signature,
	// and codexSubagentActivity handles errored/shutdown.
	cb := newTranscriptBuilder(TranscriptInput{SessionID: "s_codex_parity", Platform: "codex"})
	cb.codexCollab("c1", pyjson.NewObject("tool", "spawn_agent", "receiver_thread_ids", []any{"thr_a"}, "description", "Worker A"), "ok", "2026-12-06T01:00:00Z")
	cb.codexCollab("c2", pyjson.NewObject("tool", "spawn_agent", "receiver_thread_ids", []any{"thr_b"}, "description", "Worker B"), "ok", "2026-12-06T01:00:01Z")
	sigBefore := cb.finalize(TranscriptInput{SessionID: "s_codex_parity", Status: "running", Platform: "codex"}).Value("signature")
	cb.codexCollab("c3", pyjson.NewObject("tool", "close_agent", "receiver_thread_ids", []any{"thr_a"}), "ok", "2026-12-06T01:01:00Z")
	cb.codexSubagentActivity(pyjson.NewObject("thread", "thr_b", "kind", "errored", "message", "boom"), "2026-12-06T01:01:05Z")
	sigAfter := cb.finalize(TranscriptInput{SessionID: "s_codex_parity", Status: "running", Platform: "codex"}).Value("signature")
	if sigAfter == sigBefore {
		t.Fatalf("Codex task mutation must advance transcript signature (got %v)", sigAfter)
	}
	if strOr(cb.tasks["thr_a"].Value("status")) != "stopped" || !cb.tasks["thr_a"].Has("ended_at") {
		t.Fatalf("close_agent without agents_states must settle to stopped+ended_at, got %v", pyjson.Str(cb.tasks["thr_a"]))
	}
	if strOr(cb.tasks["thr_b"].Value("status")) != "failed" {
		t.Fatalf("codexSubagentActivity(errored) want failed, got %v", pyjson.Str(cb.tasks["thr_b"]))
	}

	// Verify Gemini run_shell_command completes cleanly when tool_result has no Background PIDs.
	gb := newTranscriptBuilder(TranscriptInput{SessionID: "s_gemini_parity", Platform: "gemini"})
	gb.feed(transcriptRows([]*pyjson.Object{
		pyjson.NewObject("t", "2026-12-06T01:00:00Z", "line", `{"type":"tool_use","tool_id":"t1","tool_name":"run_shell_command","parameters":{"command":"sleep 1","is_background":true}}`),
		pyjson.NewObject("t", "2026-12-06T01:00:02Z", "line", `{"type":"tool_result","tool_id":"t1","tool_name":"run_shell_command","status":"success","output":"Exit Code: 0\nBackground PIDs: (none)"}`),
	}, nil, 0, 0))
	if bGem := busyFromItems(gb.items); bGem.Background != 0 {
		t.Fatalf("Gemini run_shell_command without background PIDs must complete; busy=%+v", bGem)
	}
	if strOr(gb.tasks["gemini-t1"].Value("status")) != "completed" || !gb.tasks["gemini-t1"].Has("ended_at") {
		t.Fatalf("Gemini run_shell_command task = %v, want completed + ended_at", pyjson.Str(gb.tasks["gemini-t1"]))
	}
}

func TestBusyDoesNotCountIdleWaitingChildSession(t *testing.T) {
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	parent := &Session{
		ID: "s_parent_busy", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject("id", "s_parent_busy", "status", "running", "platform", "claude", "stream_input", true, "turn_state", "running"),
	}
	childActive := &Session{
		ID: "s_child_active", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject("id", "s_child_active", "parent_id", parent.ID, "status", "running", "platform", "claude", "stream_input", true, "turn_state", "running"),
	}
	childIdleWaiting := &Session{
		ID: "s_child_waiting", Folder: t.TempDir(), m: m, proc: &process{},
		Meta: pyjson.NewObject("id", "s_child_waiting", "parent_id", parent.ID, "status", "running", "platform", "claude", "stream_input", true, "turn_state", "waiting"),
	}
	m.sessions[parent.ID] = parent
	m.sessions[childActive.ID] = childActive
	m.sessions[childIdleWaiting.ID] = childIdleWaiting
	m.order = append(m.order, parent.ID, childActive.ID, childIdleWaiting.ID)

	b := m.Busy(parent)
	if b.Subagents != 1 {
		t.Fatalf("Busy(parent) = %+v, want Subagents=1 (must exclude parked idle waiting child session)", b)
	}
}

func TestBusyFromItemsAsyncMetaAndMetaTaskIDKill(t *testing.T) {
	// Tool-only background command identified via meta.isAsync=true (status "ok", no task object).
	bgAsync := pyjson.NewObject(
		"id", "tool_async_1", "type", "tool", "name", "Bash", "status", "ok",
		"input", pyjson.NewObject("command", "npm run watch"),
		"meta", pyjson.NewObject("isAsync", true, "task_id", "async-task-42"),
	)
	bgShell := pyjson.NewObject(
		"id", "tool_async_2", "type", "tool", "name", "Bash", "status", "ok",
		"input", pyjson.NewObject("command", "python3 worker.py"),
		"meta", pyjson.NewObject("isAsync", true, "backgroundTaskId", "bg-shell-99"),
	)
	if b := busyFromItems([]*pyjson.Object{bgAsync, bgShell}); b.Background != 2 || b.Subagents != 0 {
		t.Fatalf("meta.isAsync background commands: got %+v, want Background=2", b)
	}

	kill1 := pyjson.NewObject("id", "k1", "type", "tool", "name", "TaskStop", "status", "ok",
		"input", pyjson.NewObject("task_id", "async-task-42"))
	kill2 := pyjson.NewObject("id", "k2", "type", "tool", "name", "KillShell", "status", "ok",
		"input", pyjson.NewObject("shell_id", "bg-shell-99"))
	if b := busyFromItems([]*pyjson.Object{bgAsync, bgShell, kill1, kill2}); b.Any() {
		t.Fatalf("meta.task_id / meta.backgroundTaskId kills must settle async commands: got %+v", b)
	}
}
