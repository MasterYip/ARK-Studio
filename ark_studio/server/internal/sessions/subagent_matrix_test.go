// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func writeMatrixAgyChild(t *testing.T, geminiDir, convID string, lines ...string) string {
	t.Helper()
	p := filepath.Join(geminiDir, "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func appendMatrixLine(t *testing.T, path, line string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

func writeMatrixAgyParent(t *testing.T, geminiDir, convID string, lines ...string) string {
	t.Helper()
	p := filepath.Join(geminiDir, "antigravity-cli", "brain", convID, ".system_generated", "logs", "transcript_full.jsonl")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func newMatrixAgySession(t *testing.T, m *Manager, parentConv string) *Session {
	t.Helper()
	dir := t.TempDir()
	id := "s_20261228010000" + parentConv[len(parentConv)-6:]
	s := &Session{
		ID:     id,
		Folder: dir,
		Meta: pyjson.NewObject(
			"id", id,
			"platform", PlatformAntigravity,
			"status", "running",
			"native_session_id", parentConv,
			"started_at", "2026-12-28T01:00:00Z",
		),
	}
	s.proc = &process{}
	s.m = m
	m.sessions[s.ID] = s
	s.antigravity.native = parentConv
	return s
}

func agyStepLine(conv string, step int64, state, stepType, name string, params, out any) string {
	su := map[string]any{
		"conversation_id": conv,
		"step_index":      step,
		"state":           state,
		"step_type":       stepType,
	}
	if name != "" {
		su["tool_name"] = name
		ti := map[string]any{"name": name}
		if params != nil {
			ti["parameters"] = params
		}
		if out != nil {
			ti["output"] = out
		}
		su["tool_info"] = ti
	}
	raw, _ := json.Marshal(map[string]any{"event": "step_update", "step_update": su})
	return string(raw)
}

func TestAntigravitySendMessageWakesCompletedAndNotActiveSubagent(t *testing.T) {
	geminiDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", geminiDir)
	agyChildren = rolloutCache[agyChild]{}
	agyParentIndexes = rolloutCache[agyParentIndex]{}

	parent := "aaaa0000-1111-4222-8333-444444440001"
	child := "bbbb0000-1111-4222-8333-444444440001"
	t0 := "2026-12-28T01:00:01Z"
	t1 := "2026-12-28T01:00:10Z"
	t2 := "2026-12-28T01:00:20Z"
	t3 := "2026-12-28T01:00:25Z"

	childLog := writeMatrixAgyChild(t, geminiDir, child,
		`{"step_index":0,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+t0+`","content":"init"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+t1+`","content":"done once"}`,
	)
	writeMatrixAgyParent(t, geminiDir, parent,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+t0+`","tool_calls":[{"name":"invoke_subagent","args":{"Role":"\"Worker\"","TypeName":"\"self\""}}]}`,
		`{"step_index":2,"type":"GENERIC","status":"DONE","created_at":"`+t0+`","content":"{\"conversationId\":\"`+child+`\",\"logAbsoluteUri\":\"file://`+childLog+`\"}"}`,
		`{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+t1+`","tool_calls":[{"name":"manage_subagents","args":{"Action":"\"list\""}}]}`,
		`{"step_index":4,"type":"GENERIC","status":"DONE","created_at":"`+t1+`","content":"You have 0 active subagent(s):\n[]"}`,
	)

	m := &Manager{sessions: map[string]*Session{}}
	s := newMatrixAgySession(t, m, parent)

	// Initial invoke + completed child + list=0 -> running 0, total 1.
	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	b.antigravityEventLine(agyStepLine(parent, 1, "DONE", "subagent", "invoke_subagent",
		map[string]any{"Role": "Worker", "TypeName": "self", "Prompt": "go"}, nil), t0)
	b.antigravityEventLine(agyStepLine(parent, 2, "DONE", "tool", "manage_subagents",
		map[string]any{"Action": "list"}, "You have 0 active subagent(s):\n[]"), t1)
	m.antigravityReconcileTranscript(s, b)
	if got := busyFromItems(b.items); got.Subagents != 0 {
		t.Fatalf("after completion+list=0 want Subagents=0, got %+v", got)
	}

	// Negative case: send_message to parent itself or with no new child activity must NOT wake.
	b.antigravityEventLine(agyStepLine(parent, 3, "DONE", "tool", "send_message",
		map[string]any{"Recipient": parent, "Message": "self ping"}, "sent"), t2)
	b.antigravityEventLine(agyStepLine(parent, 4, "DONE", "tool", "send_message",
		map[string]any{"Recipient": child, "Message": "follow up"}, "sent"), t2)
	m.antigravityReconcileTranscript(s, b)
	if got := busyFromItems(b.items); got.Subagents != 0 {
		t.Fatalf("send_message without new child activity must not wake, got %+v", got)
	}

	// Verify live watcher tracks wakeup & clears Killed/Managed on send_message.
	liveSt := getAgyLiveState(s, s.proc)
	liveSt.mu.Lock()
	liveSt.convID = parent
	liveSt.byConv[child] = &agyTrackedSubagent{
		CallID:         agyToolKey(parent, 1),
		ConversationID: child,
		LogURI:         agyFileURI(childLog),
		Killed:         true,
		Managed:        agyManagedSubagentState{Status: "stopped", Detail: "not_active", ObservedAt: t1},
	}
	liveSt.agents = []*agyTrackedSubagent{liveSt.byConv[child]}
	liveSt.mu.Unlock()
	m.observeAntigravityActivity(s, agyStepLine(parent, 4, "DONE", "tool", "send_message",
		map[string]any{"Recipient": child, "Message": "wake"}, "sent"))
	liveSt.mu.Lock()
	tr := liveSt.byConv[child]
	killedAfter, managedAfter := tr.Killed, tr.Managed.Status
	liveSt.mu.Unlock()
	if killedAfter || managedAfter != "" {
		t.Fatalf("expected live watcher to clear Killed and terminal Managed, got killed=%v managed=%q", killedAfter, managedAfter)
	}
	agyLive.Delete(s)

	// Now child appends a real SYSTEM_MESSAGE wake -> reconciles to running (1), total === 1.
	appendMatrixLine(t, childLog, `{"step_index":2,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+t2+`","content":"follow up"}`)
	m.antigravityReconcileTranscript(s, b)
	if got := busyFromItems(b.items); got.Subagents != 1 {
		t.Fatalf("after real child wakeup want Subagents=1, got %+v", got)
	}
	subCount := 0
	for _, raw := range activityItems(b.items) {
		it := raw.(*pyjson.Object)
		if isSubagentToolItem(it) {
			subCount++
		}
		if pytextLower(strOr(it.Value("name"))) == "send_message" && isSubagentToolItem(it) {
			t.Fatalf("send_message must never classify as subagent tool item")
		}
	}
	if subCount != 1 {
		t.Fatalf("want total subagents=1 (no double count), got %d", subCount)
	}

	// Verify send_message slim input keeps Recipient in activityItems.
	foundSend := false
	for _, raw := range activityItems(b.items) {
		it := raw.(*pyjson.Object)
		if strOr(it.Value("name")) == "send_message" {
			foundSend = true
			if got := strOr(objOr(it.Value("input")).Value("Recipient")); got != child && got != parent {
				t.Fatalf("activityItems stripped Recipient: %+v", it.Value("input"))
			}
		}
	}
	if !foundSend {
		t.Fatalf("expected send_message in activityItems")
	}

	// Child finishes second turn -> running back to 0.
	appendMatrixLine(t, childLog, `{"step_index":3,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+t3+`","content":"done twice"}`)
	m.antigravityReconcileTranscript(s, b)
	if got := busyFromItems(b.items); got.Subagents != 0 {
		t.Fatalf("after second completion want Subagents=0, got %+v", got)
	}
}

func pytextLower(s string) string { return strings.ToLower(strings.TrimSpace(s)) }

func TestAntigravitySendMessageDiscoversOrphanChildWithoutInvoke(t *testing.T) {
	geminiDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", geminiDir)
	agyChildren = rolloutCache[agyChild]{}
	agyParentIndexes = rolloutCache[agyParentIndex]{}

	parent := "aaaa0000-1111-4222-8333-444444440002"
	orphan := "cccc0000-1111-4222-8333-444444440002"
	nowTS := time.Now().UTC().Format(time.RFC3339Nano)
	childLog := writeMatrixAgyChild(t, geminiDir, orphan,
		`{"step_index":0,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+nowTS+`","content":"orphan task"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+nowTS+`","content":"still working","tool_calls":[{"name":"read_file","args":{"Path":"\"a.go\""}}]}`,
	)

	m := &Manager{sessions: map[string]*Session{}}
	s := newMatrixAgySession(t, m, parent)
	// Write stdout.jsonl containing only send_message (no invoke_subagent).
	logLine := agyStepLine(parent, 1, "DONE", "tool", "send_message",
		map[string]any{"Recipient": orphan, "Message": "status?"}, "sent")
	entry, _ := json.Marshal(map[string]any{"t": nowTS, "line": logLine})
	if err := os.WriteFile(filepath.Join(s.Folder, "stdout.jsonl"), append(entry, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}

	page, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatalf("TranscriptPage: %v", err)
	}
	synthCount := 0
	var synthID string
	for _, it := range objects(page.Value("items")) {
		if it.Value("type") == "task" {
			task, _ := it.Value("task").(*pyjson.Object)
			if task != nil && strOr(task.Value("id")) == orphan {
				synthCount++
				synthID = strOr(it.Value("id"))
			}
		}
	}
	if synthCount != 1 {
		t.Fatalf("expected 1 synthesized {type:task} item for orphan %s, got %d (log=%s)", orphan, synthCount, childLog)
	}
	if busy := m.Busy(s); busy.Subagents != 1 {
		t.Fatalf("expected Busy().Subagents=1 for running orphan child, got %+v", busy)
	}
	agentTr, err := m.AgentTranscript(s.ID, synthID, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatalf("AgentTranscript(%s): %v", synthID, err)
	}
	if ag := objOr(agentTr.Value("agent")); strOr(ag.Value("conversation_id")) != orphan {
		t.Fatalf("AgentTranscript missing orphan conversation_id: %+v", ag)
	}
}

func TestAntigravityDispatchMatrixAllTools(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: PlatformAntigravity})
	parent := "aaaa0000-1111-4222-8333-444444440003"
	child := "dddd0000-1111-4222-8333-444444440003"
	at := "2026-12-28T01:10:00Z"

	b.antigravityEventLine(agyStepLine(parent, 1, "DONE", "subagent", "invoke_subagent",
		map[string]any{"Role": "Analyst", "TypeName": "research"}, nil), at)
	b.antigravityEventLine(`{"event":"ark_agy_subagent","call_id":"agy-`+parent+`-1","conversation_id":"`+child+`","role":"Analyst","type_name":"research","status":"running","live":true}`, at)
	b.antigravityEventLine(agyStepLine(parent, 2, "DONE", "tool", "send_message",
		map[string]any{"Recipient": child, "Message": "check more"}, "sent"), at)
	b.antigravityEventLine(agyStepLine(parent, 3, "ACTIVE", "tool", "run_workflow",
		map[string]any{"Description": "Parallel sweep"}, nil), at)
	b.antigravityEventLine(agyStepLine(parent, 4, "DONE", "tool", "swarm",
		map[string]any{"action": "add", "name": "worker-a", "brief": "audit"}, nil), at)
	b.antigravityEventLine(agyStepLine(parent, 5, "DONE", "tool", "define_subagent",
		map[string]any{"Name": "custom"}, "ok"), at)

	if got := busyFromItems(b.items); got.Subagents != 3 {
		t.Fatalf("running matrix want Subagents=3 (invoke+workflow+swarm), got %+v", got)
	}
	subItems := 0
	for _, it := range b.items {
		if isSubagentToolItem(it) {
			subItems++
		}
		if strOr(it.Value("name")) == "define_subagent" && isSubagentToolItem(it) {
			t.Fatalf("define_subagent must not count as subagent")
		}
	}
	if subItems != 3 {
		t.Fatalf("want 3 subagent items (no duplicate from send_message), got %d", subItems)
	}

	// Verify swarm: prefix recognized by isAgyOwnedItem.
	if swarmTask := b.tasks["swarm:worker-a"]; swarmTask == nil || !b.isAgyOwnedItem(nil, swarmTask) {
		t.Fatalf("expected swarm:worker-a task to be recognized as agy-owned")
	}

	// Settle all 3.
	b.antigravityEventLine(`{"event":"ark_agy_subagent","call_id":"agy-`+parent+`-1","conversation_id":"`+child+`","status":"completed"}`, at)
	b.antigravityEventLine(agyStepLine(parent, 3, "DONE", "tool", "run_workflow",
		map[string]any{"Description": "Parallel sweep"}, "Workflow done"), at)
	b.antigravityEventLine(agyStepLine(parent, 4, "DONE", "tool", "swarm",
		map[string]any{"action": "kill", "name": "worker-a"}, "killed"), at)
	if got := busyFromItems(b.items); got.Subagents != 0 {
		t.Fatalf("settled matrix want Subagents=0, got %+v", got)
	}
}

func TestClaudeSendMessageAndResumeClearsEndedAt(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: "claude"})
	t0 := "2026-12-28T02:00:00Z"
	t1 := "2026-12-28T02:00:10Z"
	t2 := "2026-12-28T02:00:20Z"
	t3 := "2026-12-28T02:00:30Z"
	b.addToolCall(pyjson.NewObject("id", "toolu_agent_1", "name", "Agent", "input", pyjson.NewObject("description", "Reviewer"), "status", "ok", "at", t0))
	b.claudeStreamObj(pyjson.NewObject("type", "system", "subtype", "task_started", "task_id", "ag_1", "tool_use_id", "toolu_agent_1", "task_type", "local_agent", "is_backgrounded", true), t0)
	b.claudeStreamObj(pyjson.NewObject("type", "system", "subtype", "task_notification", "task_id", "ag_1", "status", "completed", "summary", "first pass"), t1)
	if task := b.tasks["ag_1"]; strOr(task.Value("ended_at")) == "" || busyFromItems(b.items).Subagents != 0 {
		t.Fatalf("expected completed task with ended_at, got %+v", task)
	}

	// SendMessage must stay in activityOtherTools and NOT count as a subagent.
	b.addToolCall(pyjson.NewObject("id", "toolu_send_1", "name", "SendMessage", "input", pyjson.NewObject("to", "ag_1"), "status", "ok", "at", t2))
	if activityAgentTools["sendmessage"] || !activityOtherTools["sendmessage"] {
		t.Fatalf("SendMessage classification mismatch")
	}

	// task_started clears ended_at and resumes running.
	b.claudeStreamObj(pyjson.NewObject("type", "system", "subtype", "task_started", "task_id", "ag_1", "tool_use_id", "toolu_agent_1"), t2)
	if task := b.tasks["ag_1"]; task.Has("ended_at") || strOr(task.Value("status")) != "running" || busyFromItems(b.items).Subagents != 1 {
		t.Fatalf("task_started must clear ended_at and resume running: %+v", task)
	}

	// task_progress pulls completed task back to running.
	b.claudeStreamObj(pyjson.NewObject("type", "system", "subtype", "task_notification", "task_id", "ag_1", "status", "completed"), t2)
	b.claudeStreamObj(pyjson.NewObject("type", "system", "subtype", "task_progress", "task_id", "ag_1", "description", "continuing"), t3)
	if task := b.tasks["ag_1"]; task.Has("ended_at") || strOr(task.Value("status")) != "running" {
		t.Fatalf("task_progress must pull back to running: %+v", task)
	}

	// childLine assistant message pulls completed task back to running.
	b.claudeStreamObj(pyjson.NewObject("type", "system", "subtype", "task_notification", "task_id", "ag_1", "status", "completed"), t3)
	b.childLine("toolu_agent_1", pyjson.NewObject("type", "assistant", "message", pyjson.NewObject("content", []any{pyjson.NewObject("type", "text", "text", "still checking")})), t3)
	if task := b.tasks["ag_1"]; task.Has("ended_at") || strOr(task.Value("status")) != "running" || busyFromItems(b.items).Subagents != 1 {
		t.Fatalf("childLine must pull back to running: %+v", task)
	}
}

func TestCodexSendInputAndExecInteractedWake(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	t0 := "2026-12-28T02:10:00Z"
	t1 := "2026-12-28T02:10:10Z"
	t2 := "2026-12-28T02:10:20Z"
	b.codexCollab("sp1", pyjson.NewObject("tool", "spawn_agent", "receiver_thread_ids", []any{"thr_1"}, "description", "worker", "agent_status", "running"), "ok", t0)
	b.codexStopAgents(t1, false)
	if task := b.tasks["thr_1"]; !task.Has("ended_at") || !task.Has("reason") || !pyjson.Truthy(task.Value("turn_stopped")) {
		t.Fatalf("expected stopped task with ended_at/reason/turn_stopped, got %+v", task)
	}
	b.codexCollab("si1", pyjson.NewObject("tool", "send_input", "receiver_thread_ids", []any{"thr_1"}, "agent_status", "running"), "ok", t2)
	task := b.tasks["thr_1"]
	if strOr(task.Value("status")) != "running" || task.Has("ended_at") || task.Has("reason") || task.Has("turn_stopped") {
		t.Fatalf("codexCollab send_input running must clear ended_at/reason/turn_stopped, got %+v", task)
	}
	if activityAgentTools["codex.send_input"] || !activityOtherTools["codex.send_input"] {
		t.Fatalf("codex.send_input must be in activityOtherTools only")
	}

	// Exec rollout: interacted resets known agent to running so rescan sees new child turn.
	home := t.TempDir()
	parent := "01a22bad-2dd7-7253-8190-b4f6601a2222"
	child := "01a22baf-779a-77e3-a640-9bf87f312222"
	writeRollout(t, home, parent,
		`{"timestamp":"2026-12-28T02:10:00Z","type":"session_meta","payload":{"id":"`+parent+`","source":"exec"}}`,
		`{"timestamp":"2026-12-28T02:10:01Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"`+parent+`","item":{"type":"SubAgentActivity","id":"c1","kind":"started","agent_thread_id":"`+child+`","agent_path":"/root/w"}}}`,
		`{"timestamp":"2026-12-28T02:10:05Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"`+parent+`","item":{"type":"SubAgentActivity","id":"c1","kind":"completed","agent_thread_id":"`+child+`","agent_path":"/root/w"}}}`,
		`{"timestamp":"2026-12-28T02:10:10Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"`+parent+`","item":{"type":"SubAgentActivity","id":"c2","kind":"interacted","agent_thread_id":"`+child+`","agent_path":"/root/w"}}}`,
	)
	agents := codexSubagents(home, parent)
	if len(agents) != 1 || agents[0].Status != "running" || agents[0].EndedAt != "" {
		t.Fatalf("exec interacted must reactivate known agent without child terminal override: %+v", agents)
	}
}

func TestDSHResumeWakePreservesCatalog(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: "dsh"})
	t0 := "2026-12-28T02:20:00Z"
	t1 := "2026-12-28T02:20:10Z"
	// Cold resume: NO prior subagent tool_call in transcript.
	b.dshSubagentStartedEvent(pyjson.NewObject("childId", "dsh-child-1", "name", "alpha"), t0)
	if got := busyFromItems(b.items); got.Subagents != 1 {
		t.Fatalf("cold-resume started should synthesize running task (Subagents=1), got %+v", got)
	}
	b.dshSubagentSettled(pyjson.NewObject("childId", "dsh-child-1", "name", "alpha", "stopReason", "inactive"), t1)
	task := b.tasks["dsh-agent:alpha"]
	if task == nil || strOr(task.Value("status")) != "inactive" {
		t.Fatalf("expected settled inactive status, got %+v", task)
	}
	if got := busyFromItems(b.items); got.Subagents != 0 {
		t.Fatalf("inactive DSH task must settle to Subagents=0, got %+v", got)
	}
	// Wake again -> same task item, no duplicate.
	b.dshSubagentStartedEvent(pyjson.NewObject("childId", "dsh-child-1"), t1)
	if got := busyFromItems(b.items); got.Subagents != 1 {
		t.Fatalf("second wake must resume Subagents=1, got %+v", got)
	}
	taskCount := 0
	for _, it := range b.items {
		if it.Value("type") == "task" {
			taskCount++
		}
	}
	if taskCount != 1 {
		t.Fatalf("want 1 synthesized task item (no duplicate), got %d", taskCount)
	}
}
