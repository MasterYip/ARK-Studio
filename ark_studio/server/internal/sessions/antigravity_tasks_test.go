// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

const testAgyConvID = "70997c21-a020-4387-a8db-7087c1871437"

func agyBrainPaths(t *testing.T, geminiDir, convID string) (transcriptPath, tasksDir string) {
	t.Helper()
	brain := filepath.Join(geminiDir, "antigravity-cli", "brain", convID, ".system_generated")
	logsDir := filepath.Join(brain, "logs")
	tasksDir = filepath.Join(brain, "tasks")
	if err := os.MkdirAll(logsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(tasksDir, 0o755); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(logsDir, "transcript.jsonl"), tasksDir
}

func appendFileLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func TestAntigravityTaskBrainScanIncrementalAndLogRedaction(t *testing.T) {
	geminiDir := t.TempDir()
	transcriptPath, tasksDir := agyBrainPaths(t, geminiDir, testAgyConvID)
	task14ID := testAgyConvID + "/task-14"
	task14Log := filepath.Join(tasksDir, "task-14.log")

	appendFileLine(t, transcriptPath,
		`{"step_index":14,"source":"MODEL","type":"GENERIC","status":"RUNNING","created_at":"2026-12-01T15:29:47Z","content":"Created At: 2026-12-01T15:29:47Z\nTool is running as a background task with task id: `+task14ID+`\nTask Description: Run integration suite"}`)
	if err := os.WriteFile(task14Log, []byte("booting worker\nAuthorization: Bearer super_secret_token_999999\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := agyBgTasks(geminiDir, testAgyConvID)
	if len(got) != 1 {
		t.Fatalf("want 1 task, got %+v", got)
	}
	t14 := got[0]
	if t14.StepIndex != 14 || t14.TaskID != task14ID || t14.Status != "running" || t14.Description != "Run integration suite" {
		t.Fatalf("task 14 mismatch: %+v", t14)
	}
	if t14.StartedAt != "2026-12-01T15:29:47Z" || t14.OutputFile != task14Log {
		t.Fatalf("task 14 metadata mismatch: %+v", t14)
	}
	if strings.Contains(t14.LastOutput, "super_secret_token_999999") || !strings.Contains(t14.LastOutput, "[REDACTED:bearer]") {
		t.Fatalf("expected redacted bearer token in LastOutput, got %q", t14.LastOutput)
	}

	// Append progress line to task-14.log and completion SYSTEM_MESSAGE to transcript.jsonl.
	appendFileLine(t, task14Log, "step 10/10 ok")
	appendFileLine(t, transcriptPath,
		`{"step_index":18,"source":"SYSTEM","type":"SYSTEM_MESSAGE","created_at":"2026-12-01T15:30:10Z","sender":"`+task14ID+`","content":"Task id \"`+task14ID+`\" finished with result:\nCommand exited with code 0.\n\nCommand output:\nall 10 tests passed"}`)

	// Also add task-20 failing via embedded [Message] SYSTEM_MESSAGE format, and task-25 failing via GENERIC ERROR.
	task20ID := testAgyConvID + "/task-20"
	task25ID := testAgyConvID + "/task-25"
	appendFileLine(t, transcriptPath,
		`{"step_index":20,"source":"MODEL","type":"GENERIC","status":"RUNNING","created_at":"2026-12-01T15:31:00Z","content":"Tool is running as a background task with task id: `+task20ID+`\nTask Description: Build binary"}`)
	appendFileLine(t, transcriptPath,
		`{"step_index":22,"source":"USER","type":"SYSTEM_MESSAGE","content":"[Message] timestamp=2026-12-01T15:31:25Z sender=`+task20ID+` priority=MESSAGE_PRIORITY_HIGH content=Task id \"`+task20ID+`\" finished with result:\nCommand exited with code 2.\n\nCommand output:\ncompile error"}`)
	appendFileLine(t, transcriptPath,
		`{"step_index":25,"source":"MODEL","type":"GENERIC","status":"RUNNING","created_at":"2026-12-01T15:32:00Z","content":"Tool is running as a background task with task id: `+task25ID+`"}`)
	appendFileLine(t, transcriptPath,
		`{"step_index":25,"source":"MODEL","type":"GENERIC","status":"ERROR","created_at":"2026-12-01T15:32:10Z","content":"Command timed out"}`)

	got = agyBgTasks(geminiDir, testAgyConvID)
	if len(got) != 3 {
		t.Fatalf("want 3 tasks, got %+v", got)
	}
	if got[0].Status != "completed" || got[0].ExitCode == nil || *got[0].ExitCode != 0 ||
		got[0].Summary != "all 10 tests passed" || got[0].LastOutput != "step 10/10 ok" || got[0].EndedAt != "2026-12-01T15:30:10Z" {
		t.Fatalf("task 14 completed mismatch: %+v", got[0])
	}
	if got[1].Status != "failed" || got[1].ExitCode == nil || *got[1].ExitCode != 2 ||
		got[1].Summary != "compile error" || got[1].EndedAt != "2026-12-01T15:31:25Z" {
		t.Fatalf("task 20 failed mismatch: %+v", got[1])
	}
	if got[2].Status != "failed" || got[2].Summary != "Command timed out" {
		t.Fatalf("task 25 error mismatch: %+v", got[2])
	}

	// Path traversal / invalid conversation id must yield nothing.
	if agyBgTasks(geminiDir, "../etc") != nil {
		t.Fatal("invalid convID must return nil")
	}
}

func TestAntigravityTaskEventAndPostTurnCleanup(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	at1 := "2026-12-01T15:29:47Z"
	at2 := "2026-12-01T15:30:05Z"
	stepLine := `{"event":"step_update","step_update":{"conversation_id":"` + testAgyConvID + `","step_index":14,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"go test ./...","toolSummary":"Unit tests"}}}}`
	if !b.antigravityEventLine(stepLine, at1) {
		t.Fatal("step_update line not handled")
	}

	bg := agyBgTask{
		ConvID:      testAgyConvID,
		StepIndex:   14,
		TaskID:      testAgyConvID + "/task-14",
		Description: "Unit tests",
		Status:      "running",
		StartedAt:   at1,
		LastOutput:  "running pkg 2/5",
		OutputFile:  "/tmp/task-14.log",
	}
	obj, ok := jsonLineObject(agyBgTaskLine(bg, true))
	if !ok || obj.Value("event") != "ark_agy_bg_task" {
		t.Fatalf("unexpected agyBgTaskLine: %v", pyjson.Str(obj))
	}
	applyAgyBgTaskEvent(b, obj, at1)

	tool := b.tools[agyToolKey(testAgyConvID, 14)]
	if tool == nil {
		t.Fatal("expected tool item agy-<conv>-14")
	}
	task, _ := tool.Value("task").(*pyjson.Object)
	if task == nil || task.Value("id") != bg.TaskID || task.Value("type") != "command" ||
		!pyjson.Truthy(task.Value("background")) || task.Value("status") != "running" ||
		task.Value("last") != "running pkg 2/5" || task.Value("output_file") != "/tmp/task-14.log" {
		t.Fatalf("attached task mismatch: %v", pyjson.Str(task))
	}
	if busy := busyFromItems(b.items); busy.Background != 1 || busy.Subagents != 0 {
		t.Fatalf("expected 1 running background task, got %+v", busy)
	}

	// Live progress update updates the same task in place.
	bg.LastOutput = "running pkg 4/5"
	obj2, _ := jsonLineObject(agyBgTaskLine(bg, true))
	applyAgyBgTaskEvent(b, obj2, at2)
	if len(b.items) != 1 || task.Value("last") != "running pkg 4/5" {
		t.Fatalf("expected in-place update, items=%d task=%v", len(b.items), pyjson.Str(task))
	}

	// Post-turn non-live line with status still "running" settles as "stopped".
	objEnd, _ := jsonLineObject(agyBgTaskLine(bg, false))
	applyAgyBgTaskEvent(b, objEnd, at2)
	if task.Value("status") != "stopped" || task.Value("ended_at") != at2 {
		t.Fatalf("expected stopped task at turn end, got %v", pyjson.Str(task))
	}
	if busy := busyFromItems(b.items); busy.Any() {
		t.Fatalf("stopped task must not count as busy: %+v", busy)
	}

	// Non-live line with completed status stays completed with exit code and summary.
	code := 0
	bgDone := bg
	bgDone.Status = "completed"
	bgDone.EndedAt = at2
	bgDone.Summary = "PASS"
	bgDone.ExitCode = &code
	objDone, _ := jsonLineObject(agyBgTaskLine(bgDone, false))
	applyAgyBgTaskEvent(b, objDone, at2)
	if task.Value("status") != "completed" || task.Value("summary") != "PASS" || task.Value("exit_code") != int64(0) {
		t.Fatalf("expected completed task, got %v", pyjson.Str(task))
	}
}

func TestAntigravityTaskManageTaskStatusAndKill(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	at0 := "2026-12-01T15:29:47Z"
	at1 := "2026-12-01T15:30:00Z"
	at2 := "2026-12-01T15:30:20Z"

	for _, step := range []string{"14", "15", "16"} {
		line := `{"event":"step_update","step_update":{"conversation_id":"` + testAgyConvID + `","step_index":` + step + `,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"sleep 60"}}}}`
		b.antigravityEventLine(line, at0)
	}

	// 1. manage_task status RUNNING -> attaches task directly to step 14.
	task14ID := testAgyConvID + "/task-14"
	applyAgyManageTask(b,
		pyjson.NewObject("Action", "status", "TaskId", task14ID),
		"Task: "+task14ID+"\nStatus: RUNNING\nLog: file:///tmp/brain/tasks/task-14.log\nLog output:\nstep 1\nstep 2/5\n",
		false, at1)
	t14, _ := b.tools[agyToolKey(testAgyConvID, 14)].Value("task").(*pyjson.Object)
	if t14 == nil || t14.Value("status") != "running" || t14.Value("last") != "step 2/5" ||
		t14.Value("output_file") != "/tmp/brain/tasks/task-14.log" {
		t.Fatalf("manage_task status RUNNING mismatch: %v", pyjson.Str(t14))
	}

	// 2. manage_task status DONE -> completes task 14.
	applyAgyManageTask(b,
		pyjson.NewObject("Action", "status", "TaskId", task14ID),
		"Task: "+task14ID+"\nStatus: DONE\nLog: file:///tmp/brain/tasks/task-14.log\nLog output:\nall done\n",
		false, at2)
	if t14.Value("status") != "completed" || t14.Value("summary") != "all done" || t14.Value("ended_at") != at2 {
		t.Fatalf("manage_task status DONE mismatch: %v", pyjson.Str(t14))
	}

	// 3. manage_task kill on step 15: failed call ignored, successful call stops it.
	task15ID := testAgyConvID + "/task-15"
	applyAgyManageTask(b, pyjson.NewObject("Action", "status", "TaskId", task15ID),
		"Task: "+task15ID+"\nStatus: RUNNING\nLog output:\nworking\n", false, at1)
	applyAgyManageTask(b, pyjson.NewObject("Action", "kill", "TaskId", task15ID),
		"error: permission denied", true, at2)
	t15, _ := b.tools[agyToolKey(testAgyConvID, 15)].Value("task").(*pyjson.Object)
	if t15.Value("status") != "running" {
		t.Fatalf("failed manage_task kill must not stop task: %v", pyjson.Str(t15))
	}
	applyAgyManageTask(b, pyjson.NewObject("Action", "kill", "TaskId", task15ID),
		`Task "`+task15ID+`" cancelled.`, false, at2)
	if t15.Value("status") != "stopped" || t15.Value("ended_at") != at2 || t15.Value("summary") != "Cancelled" {
		t.Fatalf("manage_task kill mismatch: %v", pyjson.Str(t15))
	}

	// 4. manage_task status FAILED and CANCELLED.
	task16ID := testAgyConvID + "/task-16"
	applyAgyManageTask(b, pyjson.NewObject("Action", "status", "TaskId", task16ID),
		"Task: "+task16ID+"\nStatus: FAILED\nLog output:\nboom\n", false, at2)
	t16, _ := b.tools[agyToolKey(testAgyConvID, 16)].Value("task").(*pyjson.Object)
	if t16.Value("status") != "failed" || t16.Value("summary") != "boom" {
		t.Fatalf("manage_task status FAILED mismatch: %v", pyjson.Str(t16))
	}
}

func TestAntigravityTaskScanSessionDedupAndPostTurn(t *testing.T) {
	geminiDir := t.TempDir()
	transcriptPath, tasksDir := agyBrainPaths(t, geminiDir, testAgyConvID)
	task14ID := testAgyConvID + "/task-14"
	task14Log := filepath.Join(tasksDir, "task-14.log")

	appendFileLine(t, transcriptPath,
		`{"step_index":14,"source":"MODEL","type":"GENERIC","status":"RUNNING","created_at":"2026-12-01T15:29:47Z","content":"Tool is running as a background task with task id: `+task14ID+`\nTask Description: Dev server"}`)
	if err := os.WriteFile(task14Log, []byte("listening :3000\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	m := &Manager{}
	s := &Session{
		ID:     "s_agy_scan",
		Folder: t.TempDir(),
		Meta:   pyjson.NewObject("platform", PlatformAntigravity, "native_session_id", testAgyConvID),
	}

	// Live scan 1 emits 1 event; live scan 2 with no change emits nothing.
	m.antigravityTasksScan(s, testAgyConvID, geminiDir, true)
	m.antigravityTasksScan(s, testAgyConvID, geminiDir, true)
	entries, _, _, _ := readNewEntries(s, "stdout", 0)
	if len(entries) != 1 {
		t.Fatalf("expected 1 deduplicated live event, got %d", len(entries))
	}
	ev1, _ := jsonLineObject(strOr(entries[0].Value("line")))
	if ev1.Value("event") != "ark_agy_bg_task" || ev1.Value("status") != "running" ||
		ev1.Value("last_output") != "listening :3000" || !pyjson.Truthy(ev1.Value("live")) {
		t.Fatalf("unexpected live event 1: %v", pyjson.Str(ev1))
	}

	// New log output triggers a 2nd live event.
	appendFileLine(t, task14Log, "GET /health 200")
	m.antigravityTasksScan(s, testAgyConvID, geminiDir, true)
	entries, _, _, _ = readNewEntries(s, "stdout", 0)
	if len(entries) != 2 {
		t.Fatalf("expected 2 live events after log update, got %d", len(entries))
	}
	ev2, _ := jsonLineObject(strOr(entries[1].Value("line")))
	if ev2.Value("last_output") != "GET /health 200" {
		t.Fatalf("unexpected live event 2: %v", pyjson.Str(ev2))
	}

	// Post-turn scan settles running task to stopped and deduplicates repeated calls.
	m.antigravityTasksScan(s, testAgyConvID, geminiDir, false)
	m.antigravityTasksScan(s, testAgyConvID, geminiDir, false)
	entries, _, _, _ = readNewEntries(s, "stdout", 0)
	if len(entries) != 3 {
		t.Fatalf("expected 3 total events after post-turn scan, got %d", len(entries))
	}
	ev3, _ := jsonLineObject(strOr(entries[2].Value("line")))
	if ev3.Value("status") != "stopped" || pyjson.Truthy(ev3.Value("live")) {
		t.Fatalf("unexpected post-turn event: %v", pyjson.Str(ev3))
	}
}

func TestBusyAntigravityToolsAndWatchers(t *testing.T) {
	items := []*pyjson.Object{
		// Running Antigravity sub-agent (counted as Subagents even without task.type="agent")
		tool("sa1", "invoke_subagent", pyjson.NewObject("Role", "Investigate"), pyjson.NewObject("id", "conv-sub-1", "status", "running")),
		// Sub-agent killed by manage_subagents
		tool("sa2", "invoke_subagent", pyjson.NewObject("Role", "Old worker"), pyjson.NewObject("id", "conv-sub-2", "type", "agent", "status", "running")),
		tool("kill-sa", "manage_subagents", pyjson.NewObject("Action", "KILL", "ConversationIds", []any{"conv-sub-2"}), nil),
		// Running Antigravity background command
		tool("cmd1", "run_command", pyjson.NewObject("CommandLine", "npm run build", "toolSummary", "Build app"),
			pyjson.NewObject("id", testAgyConvID+"/task-10", "type", "command", "background", true, "status", "running")),
		// Killed by manage_task
		tool("cmd2", "run_command", pyjson.NewObject("CommandLine", "sleep 600", "toolSummary", "Sleeper"),
			pyjson.NewObject("id", testAgyConvID+"/task-11", "type", "command", "background", true, "status", "running")),
		tool("kill-cmd2", "manage_task", pyjson.NewObject("Action", "kill", "TaskId", testAgyConvID+"/task-11"), nil),
		// Failed manage_task kill must NOT stop task-12
		tool("cmd3", "run_command", pyjson.NewObject("CommandLine", "go test ./...", "toolSummary", "Test runner"),
			pyjson.NewObject("id", testAgyConvID+"/task-12", "type", "command", "background", true, "status", "running")),
		pyjson.NewObject("id", "kill-cmd3-err", "type", "tool", "name", "manage_task", "status", "error",
			"input", pyjson.NewObject("Action", "kill", "TaskId", testAgyConvID+"/task-12")),
		// Watcher via CommandLine (must NOT count)
		tool("w1", "run_command", pyjson.NewObject("CommandLine", "bash scripts/ark-watch.sh", "toolSummary", "Background listener"),
			pyjson.NewObject("id", testAgyConvID+"/task-13", "type", "command", "background", true, "status", "running")),
		// Watcher via toolSummary (must NOT count)
		tool("w2", "run_command", pyjson.NewObject("CommandLine", "python listener.py", "toolSummary", "ARK wake feed (ark_wake)"),
			pyjson.NewObject("id", testAgyConvID+"/task-14", "type", "command", "background", true, "status", "running")),
	}
	b := busyFromItems(items)
	if b.Subagents != 1 || b.Background != 2 {
		t.Fatalf("busy = %+v, want Subagents=1 Background=2", b)
	}
	// Watchers alone must not be busy.
	if busyFromItems(items[8:10]).Any() {
		t.Fatal("Antigravity run_command watchers alone must not count as busy")
	}
}

func TestAntigravityBgTaskRejectsQuotedAndForeignIDsAndReconciles(t *testing.T) {
	geminiDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", geminiDir)
	transcriptPath, _ := agyBrainPaths(t, geminiDir, testAgyConvID)
	fullPath := filepath.Join(filepath.Dir(transcriptPath), "transcript_full.jsonl")
	realTaskID := testAgyConvID + "/task-41"
	foreignTaskID := "99999999-aaaa-4bbb-8ccc-dddddddddddd/task-27"

	// Compact transcript.jsonl is empty; transcript_full.jsonl has:
	// 1. A real GENERIC RUNNING background task launch, later finished via manage_task Status: DONE.
	// 2. A DONE run_command output quoting the background task phrase (including corrupted \nTask).
	// 3. A foreign conversation task ID.
	appendFileLine(t, fullPath,
		`{"step_index":41,"source":"MODEL","type":"GENERIC","status":"RUNNING","created_at":"2026-12-01T15:29:47Z","content":"Tool is running as a background task with task id: `+realTaskID+`\nTask Description: Run server build"}`)
	appendFileLine(t, fullPath,
		`{"step_index":42,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-01T15:30:00Z","content":"Command output:\nTool is running as a background task with task id: `+testAgyConvID+`/task-99\\nTask\nTool is running as a background task with task id: `+foreignTaskID+`"}`)
	appendFileLine(t, fullPath,
		`{"step_index":43,"source":"MODEL","type":"GENERIC","status":"DONE","created_at":"2026-12-01T15:30:10Z","content":"Task: `+realTaskID+`\nStatus: DONE\nLog: /tmp/task-41.log"}`)

	got := agyBgTasks(geminiDir, testAgyConvID)
	if len(got) != 1 {
		t.Fatalf("want exactly 1 valid bg task (no quoted/foreign tasks), got %+v", got)
	}
	if got[0].TaskID != realTaskID || got[0].Status != "completed" {
		t.Fatalf("real task mismatch: %+v", got[0])
	}

	// Historical malformed ark_agy_bg_task events in stdout.jsonl must be ignored.
	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	b.antigravityEventLine(`{"event":"ark_agy_bg_task","conversation_id":"`+testAgyConvID+`","task_id":"`+testAgyConvID+`/task-99\\nTask","status":"running","live":true}`, "2026-12-01T15:30:00Z")
	b.antigravityEventLine(`{"event":"ark_agy_bg_task","conversation_id":"`+testAgyConvID+`","task_id":"`+foreignTaskID+`","status":"running","live":true}`, "2026-12-01T15:30:01Z")
	b.antigravityEventLine(`{"event":"ark_agy_bg_task","conversation_id":"`+testAgyConvID+`","task_id":"`+realTaskID+`","description":"Run server build","status":"running","live":true,"started_at":"2026-12-01T15:29:47Z"}`, "2026-12-01T15:29:47Z")

	if len(b.items) != 1 {
		t.Fatalf("malformed/foreign ark_agy_bg_task events leaked into transcript: %d items", len(b.items))
	}

	// Reconcile against disk transcript_full.jsonl upgrades running -> completed!
	m := &Manager{sessions: map[string]*Session{}}
	s := &Session{
		ID: "s_agy_bg_rec", Folder: t.TempDir(), m: m,
		Meta: pyjson.NewObject("platform", PlatformAntigravity, "native_session_id", testAgyConvID),
	}
	m.antigravityReconcileTranscript(s, b)
	taskObj := objOr(b.items[0].Value("task"))
	if strOr(taskObj.Value("status")) != "completed" {
		t.Fatalf("reconciled bg task status = %q, want completed (%v)", strOr(taskObj.Value("status")), pyjson.Str(taskObj))
	}
}

func TestAntigravityBgTaskBeforeProcessStartSettled(t *testing.T) {
	procStart := maxRFC3339Time("2026-12-02T03:45:31+00:00", "2026-12-02T01:00:00Z")
	if !isBeforeProcessStart("2026-12-02T01:03:51Z", procStart) {
		t.Fatalf("expected task from earlier process run to be settled")
	}
	if isBeforeProcessStart("2026-12-02T03:45:29Z", procStart) {
		t.Fatalf("expected task within 5s clock-skew window not to be settled")
	}
	if isBeforeProcessStart("2026-12-02T04:00:00Z", procStart) {
		t.Fatalf("expected task started after process start to stay running")
	}
}

func TestAntigravityBgTaskCollisionAndMatchingOrder(t *testing.T) {
	at := "2026-12-06T03:00:00Z"

	// (a) Brain step_index collides with ACP read_file (step 2) and invoke_subagent (step 3);
	// real daemon run_command is at step 5. Neither read_file nor invoke_subagent may be polluted.
	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	b.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":2,"state":"DONE","step_type":"tool","tool_name":"read_file","tool_info":{"name":"read_file","parameters":{"Path":"main.go"},"output":"package main"}}}`, at)
	b.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":3,"state":"ACTIVE","step_type":"tool","tool_name":"invoke_subagent","tool_info":{"name":"invoke_subagent","parameters":{"Role":"Auditor"}}}}`, at)
	b.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":5,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"npm run dev","toolSummary":"Dev worker","IsDaemon":true}}}}`, at)

	objMatch, _ := jsonLineObject(agyBgTaskLine(agyBgTask{
		ConvID: testAgyConvID, StepIndex: 2, TaskID: testAgyConvID + "/task-2",
		Description: "Dev worker", Status: "running", StartedAt: at,
	}, true))
	applyAgyBgTaskEvent(b, objMatch, at)

	if b.tools[agyToolKey(testAgyConvID, 2)].Value("task") != nil {
		t.Fatalf("(a) read_file at step 2 was polluted with bg task: %v", pyjson.Str(b.tools[agyToolKey(testAgyConvID, 2)]))
	}
	devTask, _ := b.tools[agyToolKey(testAgyConvID, 5)].Value("task").(*pyjson.Object)
	if devTask == nil || strOr(devTask.Value("id")) != testAgyConvID+"/task-2" {
		t.Fatalf("(a) expected run_command step 5 to bind task-2, got %v", pyjson.Str(devTask))
	}

	// Second disk task colliding with invoke_subagent at step 3 with no other running bg tool
	// must NOT overwrite or pollute invoke_subagent's agent task.
	objOrphan, _ := jsonLineObject(agyBgTaskLine(agyBgTask{
		ConvID: testAgyConvID, StepIndex: 3, TaskID: testAgyConvID + "/task-3",
		Description: "Orphan job", Status: "running", StartedAt: at,
	}, true))
	applyAgyBgTaskEvent(b, objOrphan, at)
	subTask := objOr(b.tools[agyToolKey(testAgyConvID, 3)].Value("task"))
	if strOr(subTask.Value("type")) != "agent" || strOr(subTask.Value("id")) == testAgyConvID+"/task-3" || strOr(subTask.Value("description")) != "Auditor" {
		t.Fatalf("(a) invoke_subagent at step 3 was polluted with bg task: %v", pyjson.Str(subTask))
	}
	if b.tasks[testAgyConvID+"/task-3"] == nil || strOr(b.tasks[testAgyConvID+"/task-3"].Value("type")) != "command" {
		t.Fatalf("(a) orphan bg task-3 should exist as standalone command task, got %v", pyjson.Str(b.tasks[testAgyConvID+"/task-3"]))
	}

	// (b) Exact description match ("Training run") must beat substring match ("Training run 2")
	// even when "Training run 2" appears earlier in transcript order.
	bExact := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	bExact.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"train --v2","toolSummary":"Training run 2","IsDaemon":true}}}}`, at)
	bExact.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"train --v1","toolSummary":"Training run","IsDaemon":true}}}}`, at)
	objExact, _ := jsonLineObject(agyBgTaskLine(agyBgTask{
		ConvID: testAgyConvID, StepIndex: 10, TaskID: testAgyConvID + "/task-10",
		Description: "Training run", Status: "running", StartedAt: at,
	}, true))
	applyAgyBgTaskEvent(bExact, objExact, at)
	if strOr(objOr(bExact.tools[agyToolKey(testAgyConvID, 2)].Value("task")).Value("id")) != testAgyConvID+"/task-10" {
		t.Fatalf("(b) exact match 'Training run' should bind step 2, got step1=%v step2=%v",
			pyjson.Str(bExact.tools[agyToolKey(testAgyConvID, 1)].Value("task")),
			pyjson.Str(bExact.tools[agyToolKey(testAgyConvID, 2)].Value("task")))
	}

	// (c) Two concurrent identical-summary tasks bind oldest-first (FIFO): task-21 -> step 1, task-22 -> step 2.
	bFIFO := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	bFIFO.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":1,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"worker 1","toolSummary":"Worker job","IsDaemon":true}}}}`, at)
	bFIFO.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"worker 2","toolSummary":"Worker job","IsDaemon":true}}}}`, at)
	ev1, _ := jsonLineObject(agyBgTaskLine(agyBgTask{ConvID: testAgyConvID, StepIndex: 21, TaskID: testAgyConvID + "/task-21", Description: "Worker job", Status: "running", StartedAt: at}, true))
	ev2, _ := jsonLineObject(agyBgTaskLine(agyBgTask{ConvID: testAgyConvID, StepIndex: 22, TaskID: testAgyConvID + "/task-22", Description: "Worker job", Status: "running", StartedAt: at}, true))
	applyAgyBgTaskEvent(bFIFO, ev1, at)
	applyAgyBgTaskEvent(bFIFO, ev2, at)
	got1 := strOr(objOr(bFIFO.tools[agyToolKey(testAgyConvID, 1)].Value("task")).Value("id"))
	got2 := strOr(objOr(bFIFO.tools[agyToolKey(testAgyConvID, 2)].Value("task")).Value("id"))
	if got1 != testAgyConvID+"/task-21" || got2 != testAgyConvID+"/task-22" {
		t.Fatalf("(c) FIFO order violated: step1=%q step2=%q", got1, got2)
	}

	// (d) Completed foreground run_command (status=ok, task=nil, IsDaemon=false) must NOT be hijacked.
	bFg := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	bFg.antigravityEventLine(`{"event":"step_update","step_update":{"conversation_id":"`+testAgyConvID+`","step_index":1,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"echo build","toolSummary":"Echo build"},"output":"build"}}}`, at)
	evFg, _ := jsonLineObject(agyBgTaskLine(agyBgTask{ConvID: testAgyConvID, StepIndex: 30, TaskID: testAgyConvID + "/task-30", Description: "Echo build", Status: "running", StartedAt: at}, true))
	applyAgyBgTaskEvent(bFg, evFg, at)
	if bFg.tools[agyToolKey(testAgyConvID, 1)].Value("task") != nil {
		t.Fatalf("(d) completed foreground run_command was hijacked: %v", pyjson.Str(bFg.tools[agyToolKey(testAgyConvID, 1)]))
	}
}
