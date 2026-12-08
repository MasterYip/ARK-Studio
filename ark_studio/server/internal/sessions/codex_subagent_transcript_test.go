// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

const (
	testSubParent = "01a22c42-0000-7000-8000-000000000001"
	testSubChild  = "01a22c45-0000-7000-8000-000000000002"
)

// The shape Codex 0.172 writes for a spawned sub-agent (abridged): the
// parent's history first, then the sub-agent's own thread.
var testChildHead = []string{
	`{"timestamp":"2026-11-30T11:44:42.800Z","type":"session_meta","payload":{"id":"` + testSubChild + `","forked_from_id":"` + testSubParent + `","source":{"subagent":{"thread_spawn":{"parent_thread_id":"` + testSubParent + `","depth":1,"agent_path":"/root/keyboard","agent_nickname":"Lorentz"}}}}}`,
	`{"timestamp":"2026-11-30T11:44:42.801Z","type":"session_meta","payload":{"id":"` + testSubParent + `","source":"exec"}}`,
	`{"timestamp":"2026-11-30T11:44:42.801Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t1"}}`,
	`{"timestamp":"2026-11-30T11:44:42.802Z","type":"response_item","payload":{"type":"message","id":"msg_parent","role":"assistant","content":[{"type":"output_text","text":"Parent says hello."}]}}`,
	`{"timestamp":"2026-11-30T11:44:42.803Z","type":"event_msg","payload":{"type":"turn_aborted","reason":"interrupted"}}`,
	`{"timestamp":"2026-11-30T11:44:42.817Z","type":"event_msg","payload":{"type":"thread_settings_applied","thread_id":"` + testSubChild + `"}}`,
	`{"timestamp":"2026-11-30T11:44:42.820Z","type":"event_msg","payload":{"type":"task_started","turn_id":"t2"}}`,
	`{"timestamp":"2026-11-30T11:44:44.330Z","type":"response_item","payload":{"type":"agent_message","author":"/root","recipient":"/root/keyboard","content":[{"type":"input_text","text":"Message Type: NEW_TASK\nTask name: /root/keyboard\nSender: /root\nPayload:\n"},{"type":"encrypted_content","encrypted_content":"gAAAA"}]}}`,
	`{"timestamp":"2026-11-30T11:44:50.914Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"AgentMessage","id":"msg_1","content":[{"type":"Text","text":"Checking the input bar first."}],"phase":"commentary"}}}`,
	`{"timestamp":"2026-11-30T11:44:50.920Z","type":"response_item","payload":{"type":"message","id":"msg_1","role":"assistant","content":[{"type":"output_text","text":"Checking the input bar first."}]}}`,
	`{"timestamp":"2026-11-30T11:44:51.000Z","type":"response_item","payload":{"type":"custom_tool_call","call_id":"call_x","name":"exec","input":"text(await tools.exec_command({cmd:'ls -la'}))"}}`,
	`{"timestamp":"2026-11-30T11:44:56.061Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"CommandExecution","id":"exec-1","command":["/bin/bash","-lc","ls -la"],"status":"completed","aggregated_output":"total 8\nfile.txt\n","exit_code":0}}}`,
	`{"timestamp":"2026-11-30T11:44:56.070Z","type":"response_item","payload":{"type":"custom_tool_call_output","call_id":"call_x","output":[{"type":"input_text","text":"Script completed"}]}}`,
	`{"timestamp":"2026-11-30T11:44:58.930Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"Reasoning","id":"rs_1","summary_text":["Looking at the layout."],"raw_content":[]}}}`,
	`{"timestamp":"2026-11-30T11:44:59.000Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"Reasoning","id":"rs_2","summary_text":[],"raw_content":[]}}}`,
}

var testChildTail = []string{
	`{"timestamp":"2026-11-30T11:45:05.655Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"CommandExecution","id":"exec-2","command":["/bin/bash","-lc","cat missing"],"status":"failed","aggregated_output":"cat: missing: No such file","exit_code":1}}}`,
	`{"timestamp":"2026-11-30T11:45:06.000Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"CollabAgentToolCall","id":"call_w","tool":"wait","status":"completed","receiver_thread_ids":[],"agents_states":{}}}}`,
	`{"timestamp":"2026-11-30T11:46:00.000Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"` + testSubChild + `","item":{"type":"AgentMessage","id":"msg_2","content":[{"type":"Text","text":"The keyboard check passed."}],"phase":"final_answer"}}}`,
	`{"timestamp":"2026-11-30T11:46:00.010Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"The keyboard check passed."}}`,
}

func writeChildRollout(t *testing.T, home string, lines []string) string {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "11", "30")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "rollout-2026-11-30T19-44-42-"+testSubChild+".jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendLines(t *testing.T, path string, lines []string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(strings.Join(lines, "\n") + "\n"); err != nil {
		t.Fatal(err)
	}
}

func transcriptTexts(data *pyjson.Object) (messages []string, commands []string, notices []string, tools []string) {
	for _, raw := range data.Value("items").([]any) {
		it := raw.(*pyjson.Object)
		switch it.Value("type") {
		case "message":
			messages = append(messages, pyjson.Str(it.Value("role"))+": "+pyjson.Str(it.Value("text")))
		case "notice":
			notices = append(notices, pyjson.Str(it.Value("text")))
		case "tool":
			tools = append(tools, pyjson.Str(it.Value("name")))
			if it.Value("name") == "command" {
				in := it.Value("input").(*pyjson.Object)
				commands = append(commands, pyjson.Str(in.Value("command"))+" => "+pyjson.Str(it.Value("status"))+" "+pyjson.Str(it.Value("output")))
			}
		}
	}
	return
}

// A sub-agent's own rollout becomes its transcript: without the parent's
// history, one block per item (the response_item copies do not repeat),
// encrypted reasoning left out; the file is followed as it grows.
func TestCodexChildTranscriptFromRollout(t *testing.T) {
	home := t.TempDir()
	path := writeChildRollout(t, home, testChildHead)
	c := codexChildFor(path, testSubChild)
	c.mu.Lock()
	c.sync("")
	st := c.state()
	data := c.b.finalize(TranscriptInput{SessionID: "s_test", Status: "running", Platform: "codex"})
	c.mu.Unlock()
	if st.Status != "running" || st.Nickname != "Lorentz" || st.Path != "/root/keyboard" {
		t.Fatalf("state: %+v", st)
	}
	messages, commands, notices, tools := transcriptTexts(data)
	if len(messages) != 1 || messages[0] != "assistant: Checking the input bar first." {
		t.Fatalf("messages: %q", messages)
	}
	if len(commands) != 1 || !strings.HasPrefix(commands[0], "ls -la => ok total 8") {
		t.Fatalf("commands: %q (tools %q)", commands, tools)
	}
	if len(notices) != 1 || notices[0] != "Looking at the layout." {
		t.Fatalf("notices: %q", notices)
	}

	appendLines(t, path, testChildTail)
	c.mu.Lock()
	off := c.tail.off
	c.sync("")
	st = c.state()
	data = c.b.finalize(TranscriptInput{SessionID: "s_test", Status: "stopped", Platform: "codex"})
	c.mu.Unlock()
	if off == 0 || st.Status != "completed" || st.LastMessage != "The keyboard check passed." || st.EndedAt == "" {
		t.Fatalf("after growth: %+v (offset %d)", st, off)
	}
	messages, commands, _, tools = transcriptTexts(data)
	if len(messages) != 2 || len(commands) != 2 || !strings.Contains(commands[1], "cat missing => error") {
		t.Fatalf("after growth: %q %q", messages, commands)
	}
	if !strings.Contains(strings.Join(tools, ","), "codex.wait") {
		t.Fatalf("collab call missing: %q", tools)
	}
}

// Older Codex rollouts have no items: messages and tool calls come from the
// response items.
func TestCodexChildTranscriptLegacy(t *testing.T) {
	home := t.TempDir()
	path := writeChildRollout(t, home, []string{
		`{"timestamp":"2026-11-30T09:00:00.000Z","type":"session_meta","payload":{"id":"` + testSubChild + `"}}`,
		`{"timestamp":"2026-11-30T09:00:01.000Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"}]}}`,
		`{"timestamp":"2026-11-30T09:00:01.100Z","type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Count the files."}]}}`,
		`{"timestamp":"2026-11-30T09:00:02.000Z","type":"response_item","payload":{"type":"function_call","name":"shell","arguments":"{\"command\":[\"bash\",\"-lc\",\"ls | wc -l\"]}","call_id":"c1"}}`,
		`{"timestamp":"2026-11-30T09:00:03.000Z","type":"response_item","payload":{"type":"function_call_output","call_id":"c1","output":"{\"output\":\"3\\n\",\"metadata\":{\"exit_code\":0}}"}}`,
		`{"timestamp":"2026-11-30T09:00:04.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Three files."}]}}`,
	})
	c := codexChildFor(path, testSubChild)
	c.mu.Lock()
	c.sync("")
	data := c.b.finalize(TranscriptInput{SessionID: "s_test", Status: "stopped", Platform: "codex"})
	c.mu.Unlock()
	messages, commands, _, _ := transcriptTexts(data)
	if len(messages) != 2 || messages[0] != "user: Count the files." || messages[1] != "assistant: Three files." {
		t.Fatalf("messages: %q", messages)
	}
	if len(commands) != 1 || commands[0] != "ls | wc -l => ok 3" {
		t.Fatalf("commands: %q", commands)
	}
}

// A sub-agent whose rollout ends without a task_complete is running only
// while the Codex process that started it runs.
func TestCodexEffectiveStatus(t *testing.T) {
	turn := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		status, lastAt string
		alive          bool
		want, reason   string
	}{
		{"completed", "", false, "completed", ""},
		{"running", "2026-11-30T12:00:30.000Z", true, "running", ""},
		{"running", "2026-11-30T12:00:30.000Z", false, "stopped", "interrupted"},
		{"running", "2026-11-30T11:52:28.039Z", true, "stopped", "interrupted"}, // an earlier turn's sub-agent
		{"", "", true, "running", ""},
	}
	for _, c := range cases {
		got, reason := codexEffectiveStatus(c.status, c.lastAt, c.alive, turn)
		if got != c.want || reason != c.reason {
			t.Errorf("%+v: got %s %s", c, got, reason)
		}
	}
}

// Opening a Codex sub-agent tab serves the sub-agent's rollout; a line ARK
// wrote after an earlier turn that still says "running" shows as stopped.
func TestAgentTranscriptCodexSubagent(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", home)
	writeChildRollout(t, home, testChildHead)
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261130114140abcdef"
	s := &Session{ID: id, Folder: t.TempDir(), m: m, Meta: pyjson.NewObject("id", id, "status", "stopped", "platform", "codex",
		"prompt", "Build the APK")}
	m.sessions[id] = s
	stale := codexSubagent{CallID: "call_k", Thread: testSubChild, Path: "/root/keyboard", Nickname: "Lorentz", Status: "running",
		LastMessage: "Checking the input bar first.", StartedAt: "2026-11-30T11:44:42.822Z"}
	line := codexSubagentLine(stale, false)
	// The line as written before this change (no "live" mark, no stop).
	entry := pyjson.NewObject("t", "2026-11-30T11:52:30+00:00", "line", line)
	if err := os.WriteFile(filepath.Join(s.Folder, "stdout.jsonl"), []byte(string(pyjson.Dumps(entry))+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	main, err := m.TranscriptPage(id, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	var task *pyjson.Object
	for _, raw := range main.Value("items").([]any) {
		if it := raw.(*pyjson.Object); it.Value("id") == "codex-call_k" {
			task, _ = it.Value("task").(*pyjson.Object)
		}
	}
	if task == nil || task.Value("status") != "stopped" || task.Value("reason") != "interrupted" {
		t.Fatalf("main transcript task: %v", pyjson.Str(task))
	}
	data, err := m.AgentTranscript(id, "codex-call_k", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	messages, commands, _, _ := transcriptTexts(data)
	if len(messages) != 1 || len(commands) != 1 {
		t.Fatalf("sub-agent transcript: %q %q", messages, commands)
	}
	agent := data.Value("agent").(*pyjson.Object)
	if agent.Value("status") != "stopped" || agent.Value("reason") != "interrupted" || agent.Value("thread_id") != testSubChild {
		t.Fatalf("agent: %v", pyjson.Str(agent))
	}
	// Unchanged: the client's signature is enough.
	again, _ := m.AgentTranscript(id, "codex-call_k", TranscriptOptions{Tail: 50, Known: pyjson.Str(data.Value("signature"))})
	if !pyjson.Truthy(again.Value("unchanged")) {
		t.Fatalf("second fetch should be unchanged: %v", pyjson.Str(again))
	}
	// One tool's full output.
	one, _ := m.AgentTranscript(id, "codex-call_k", TranscriptOptions{Item: "codex-exec-1"})
	if item, _ := one.Value("item").(*pyjson.Object); item == nil || !strings.Contains(pyjson.Str(item.Value("output")), "file.txt") {
		t.Fatalf("item: %v", pyjson.Str(one))
	}
}

// The panel shows the last line of a summary: a long final answer is folded
// to one line and cut with "…", never ending in a "[truncated]" marker.
func TestCodexSummary(t *testing.T) {
	long := strings.Repeat("word ", 200) + "\n\nlast paragraph"
	got := codexSummary(long)
	if strings.Contains(got, "\n") || strings.Contains(got, "[truncated]") || !strings.HasSuffix(got, "…") || len([]rune(got)) > maxTaskText {
		t.Fatalf("summary: %q", got)
	}
	if got := codexSummary("Done.\n\nAll **checks** passed.\n…[truncated]"); got != "Done. All **checks** passed." {
		t.Fatalf("old marker: %q", got)
	}
	// A line logged before: its summary loses the marker.
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	b.codexEventLine(`{"type":"item.completed","item":{"id":"call_s","type":"collab_tool_call","tool":"spawn_agent","status":"completed","receiver_thread_ids":["`+testSubChild+`"],"agent_status":"completed","agent_status_reason":"","last_message":"The check passed.\n…[truncated]"}}`, "2026-11-30T12:00:00+00:00")
	task := b.tools["codex-call_s"].Value("task").(*pyjson.Object)
	if task.Value("summary") != "The check passed." || task.Value("status") != "completed" {
		t.Fatalf("task: %v", pyjson.Str(task))
	}
}

// Sub-agents and background terminals still shown running end with the
// Codex process: when the session has stopped, and when a new `codex exec`
// starts its thread.
func TestCodexSettleStaleTasks(t *testing.T) {
	at := "2026-11-30T12:00:00+00:00"
	live := `{"type":"item.completed","item":{"id":"call_k","type":"collab_tool_call","tool":"spawn_agent","status":"completed","receiver_thread_ids":["` + testSubChild + `"],"agent_status":"running","agent_status_reason":"","live":true}}`
	bg := []string{
		`{"type":"item.started","item":{"id":"item_1","type":"command_execution","command":"sleep 600","status":"in_progress"}}`,
		`{"type":"item.started","item":{"id":"item_2","type":"command_execution","command":"ls","status":"in_progress"}}`,
	}
	state := func(b *transcriptBuilder, id string) string {
		task, _ := b.tools[id].Value("task").(*pyjson.Object)
		return pyjson.Str(task.Value("status"))
	}
	feed := func(b *transcriptBuilder, lines ...string) {
		for _, l := range lines {
			b.codexEventLine(l, at)
		}
	}
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	feed(b, append([]string{live}, bg...)...)
	running := b.finalize(TranscriptInput{SessionID: "s_x", Status: "running", Platform: "codex"})
	if state(b, "codex-call_k") != "running" || state(b, "codex-item_1") != "running" || len(activityItems(objects(running.Value("items")))) != 2 {
		t.Fatalf("while running: %s %s", state(b, "codex-call_k"), state(b, "codex-item_1"))
	}
	b.finalize(TranscriptInput{SessionID: "s_x", Status: "stopped", Platform: "codex"})
	if state(b, "codex-call_k") != "stopped" || state(b, "codex-item_1") != "stopped" {
		t.Fatalf("after stop: %s %s", state(b, "codex-call_k"), state(b, "codex-item_1"))
	}

	b = newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	feed(b, append([]string{live}, bg...)...)
	feed(b, `{"type":"thread.started","thread_id":"`+testSubParent+`"}`)
	if state(b, "codex-call_k") != "stopped" || state(b, "codex-item_1") != "stopped" {
		t.Fatalf("after a new thread: %s %s", state(b, "codex-call_k"), state(b, "codex-item_1"))
	}
}

// While the turn runs, ARK lists the sub-agents from the rollouts (live
// lines, written when a state changes); when it ends, one still running is
// written as stopped.
func TestCodexSubagentsScan(t *testing.T) {
	home := fakeCodexHome(t)
	t.Setenv("CODEX_HOME", home)
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261130090000abcdef"
	s := &Session{ID: id, Folder: t.TempDir(), m: m, Meta: pyjson.NewObject("id", id, "status", "running", "platform", "codex"),
		codexThreads: []string{testParent}}
	m.sessions[id] = s
	// testChild1 has no end yet: it runs.
	writeRollout(t, home, testChild1,
		`{"timestamp":"2026-11-30T09:00:49.445Z","type":"session_meta","payload":{"id":"`+testChild1+`"}}`,
		`{"timestamp":"`+time.Now().UTC().Format(time.RFC3339Nano)+`","type":"event_msg","payload":{"type":"task_started"}}`)
	m.codexSubagentsScan(s, true, time.Now().Add(-time.Minute))
	m.codexSubagentsScan(s, true, time.Now().Add(-time.Minute)) // nothing changed: no new lines
	raw, _ := os.ReadFile(filepath.Join(s.Folder, "stdout.jsonl"))
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `\"agent_status\":\"running\"`) || !strings.Contains(lines[0], `\"live\":true`) {
		t.Fatalf("live lines: %q", lines)
	}
	m.codexSubagentsScan(s, false, time.Time{})
	raw, _ = os.ReadFile(filepath.Join(s.Folder, "stdout.jsonl"))
	lines = strings.Split(strings.TrimSpace(string(raw)), "\n")
	last := lines[len(lines)-2] // the first sub-agent's final line
	if len(lines) != 4 || !strings.Contains(last, `\"agent_status\":\"stopped\"`) || !strings.Contains(last, `\"agent_status_reason\":\"interrupted\"`) {
		t.Fatalf("final lines: %q", lines)
	}
}

// Under the app server a sub-agent runs while its parent's turn runs or it
// reports items; when the turn ends without its completion it is stopped,
// and an item of its thread after that shows it running again.
func TestCodexAppSubagentTurnLifecycle(t *testing.T) {
	at := "2026-11-30T12:00:00+00:00"
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	feed := func(lines ...string) {
		for _, l := range lines {
			b.codexEventLine(l, at)
		}
	}
	state := func() string {
		task, _ := b.tools["codex-c1"].Value("task").(*pyjson.Object)
		return pyjson.Str(task.Value("status"))
	}
	feed(`{"type":"thread.started","thread_id":"`+testSubParent+`"}`,
		`{"type":"item.completed","item":{"id":"c1","type":"collab_tool_call","tool":"spawn_agent","status":"completed","receiver_thread_ids":["k1"],"agents_states":{"k1":{"status":"running"}}}}`,
		`{"type":"item.started","item":{"id":"bg","type":"command_execution","command":"sleep 600","status":"in_progress"}}`,
		`{"type":"item.started","item":{"id":"fg","type":"command_execution","command":"ls","status":"in_progress"}}`)
	if state() != "running" {
		t.Fatalf("during the turn: %s", state())
	}
	feed(`{"type":"turn.completed","usage":{},"app":true}`)
	if state() != "stopped" {
		t.Fatalf("after the turn: %s", state())
	}
	if task, _ := b.tools["codex-bg"].Value("task").(*pyjson.Object); task == nil || task.Value("status") != "running" {
		t.Fatalf("the app server keeps its background terminals: %v", pyjson.Str(task))
	}
	feed(`{"type":"item.completed","item":{"id":"k-1","type":"agent_message","text":"still at it"},"parent_tool_use_id":"codex-c1"}`)
	if state() != "running" {
		t.Fatalf("after its own item: %s", state())
	}
	feed(`{"type":"item.completed","item":{"id":"a1","type":"subagent_activity","kind":"completed","thread":"k1"}}`)
	feed(`{"type":"item.completed","item":{"id":"k-2","type":"agent_message","text":"late"},"parent_tool_use_id":"codex-c1"}`)
	if state() != "completed" {
		t.Fatalf("after its completion: %s", state())
	}
	feed(`{"type":"session.ended"}`)
	if task, _ := b.tools["codex-bg"].Value("task").(*pyjson.Object); task.Value("status") != "stopped" {
		t.Fatalf("background terminal after the app server ended: %v", pyjson.Str(task))
	}
}

// App-server sessions report their sub-agents themselves: the rollout scan
// writes nothing for them (no double entries).
func TestCodexSubagentsScanSkipsAppServer(t *testing.T) {
	home := fakeCodexHome(t)
	t.Setenv("CODEX_HOME", home)
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261130090000abcdee"
	s := &Session{ID: id, Folder: t.TempDir(), m: m, Meta: pyjson.NewObject("id", id, "status", "running", "platform", "codex",
		"stream_input", true, "codex_app", pyjson.NewObject("thread", testParent)), codexThreads: []string{testParent}}
	m.sessions[id] = s
	m.codexSubagentsScan(s, false, time.Time{})
	if _, err := os.Stat(filepath.Join(s.Folder, "stdout.jsonl")); err == nil {
		t.Fatal("the scan wrote lines for an app-server session")
	}
}
