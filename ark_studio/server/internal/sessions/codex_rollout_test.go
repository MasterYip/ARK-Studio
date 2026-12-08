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

const (
	testParent = "01a22bad-2dd7-7253-8190-b4f6601a1715"
	testChild1 = "01a22baf-779a-77e3-a640-9bf87f318879"
	testChild2 = "01a22baf-9bbd-76e1-a858-c149a3b0e35a"
)

func writeRollout(t *testing.T, home, thread string, lines ...string) {
	t.Helper()
	dir := filepath.Join(home, "sessions", "2026", "11", "30")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	name := filepath.Join(dir, "rollout-2026-11-30T17-00-49-"+thread+".jsonl")
	if err := os.WriteFile(name, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// The shape Codex 0.172 writes (abridged from a real session).
func fakeCodexHome(t *testing.T) string {
	home := t.TempDir()
	writeRollout(t, home, testParent,
		`{"timestamp":"2026-11-30T09:00:00.000Z","type":"session_meta","payload":{"id":"`+testParent+`","source":"exec"}}`,
		`{"timestamp":"2026-11-30T09:00:49.445Z","type":"response_item","payload":{"type":"function_call","name":"spawn_agent","arguments":"{\"task_name\":\"shell_home\",\"message\":\"gAAAA\"}","call_id":"call_a"}}`,
		`{"timestamp":"2026-11-30T09:00:49.477Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"`+testParent+`","item":{"type":"SubAgentActivity","model":"gpt-6.2-astra","reasoning_effort":"high","id":"call_a","kind":"started","agent_thread_id":"`+testChild1+`","agent_path":"/root/shell_home"}}}`,
		`{"timestamp":"2026-11-30T09:00:58.719Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"`+testParent+`","item":{"type":"SubAgentActivity","model":"gpt-6.2-astra","reasoning_effort":"high","id":"call_b","kind":"started","agent_thread_id":"`+testChild2+`","agent_path":"/root/nodes"}}}`,
		`{"timestamp":"2026-11-30T09:01:30.399Z","type":"event_msg","payload":{"type":"item_completed","thread_id":"`+testParent+`","item":{"type":"SubAgentActivity","model":null,"id":"call_c","kind":"interacted","agent_thread_id":"`+testChild2+`","agent_path":"/root/nodes"}}}`,
		`{"timestamp":"2026-11-30T09:01:39.900Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"three agents started"}}`)
	writeRollout(t, home, testChild1,
		`{"timestamp":"2026-11-30T09:00:49.445Z","type":"session_meta","payload":{"id":"`+testChild1+`","source":{"subagent":{"thread_spawn":{"parent_thread_id":"`+testParent+`","depth":1,"agent_path":"/root/shell_home","agent_nickname":"Erdos"}}},"agent_nickname":"Erdos"}}`,
		`{"timestamp":"2026-11-30T09:00:49.500Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"timestamp":"2026-11-30T09:01:20.000Z","type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Checking the home screen first."}]}}`,
		`{"timestamp":"2026-11-30T09:01:39.942Z","type":"event_msg","payload":{"type":"turn_aborted","reason":"interrupted"}}`)
	writeRollout(t, home, testChild2,
		`{"timestamp":"2026-11-30T09:00:58.700Z","type":"session_meta","payload":{"id":"`+testChild2+`","agent_nickname":"Herschel"}}`,
		`{"timestamp":"2026-11-30T09:00:58.800Z","type":"event_msg","payload":{"type":"task_started"}}`,
		`{"timestamp":"2026-11-30T09:01:10.000Z","type":"event_msg","payload":{"type":"task_complete","last_agent_message":"nodes done"}}`)
	return home
}

// Sub-agents of `codex exec` are read from the rollout files: one per
// spawn, with the state their own thread shows (an "interrupted" child was
// stopped when the parent's exec ended).
func TestCodexSubagentsFromRollouts(t *testing.T) {
	home := fakeCodexHome(t)
	got := codexSubagents(home, testParent)
	if len(got) != 2 {
		t.Fatalf("want 2 sub-agents, got %+v", got)
	}
	a, b := got[0], got[1]
	if a.CallID != "call_a" || a.Thread != testChild1 || a.Status != "stopped" || a.Reason != "interrupted" ||
		a.Nickname != "Erdos" || a.LastMessage != "Checking the home screen first." || a.EndedAt == "" {
		t.Fatalf("first: %+v", a)
	}
	if b.Status != "completed" || b.LastMessage != "nodes done" || b.Path != "/root/nodes" {
		t.Fatalf("second: %+v", b)
	}
	if codexSubagents(home, "01a22bad-0000-0000-0000-000000000000") != nil || codexSubagents("", testParent) != nil {
		t.Fatal("unknown thread or no home must give nothing")
	}
}

// The written line becomes a spawn_agent tool with a task the session panel
// lists under sub-agents; a later line with the same call id updates it.
func TestCodexSubagentTranscript(t *testing.T) {
	home := fakeCodexHome(t)
	agents := codexSubagents(home, testParent)
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	running := agents[1]
	running.Status, running.EndedAt, running.LastMessage = "running", "", ""
	for _, line := range []string{codexSubagentLine(agents[0], false), codexSubagentLine(running, true), codexSubagentLine(agents[1], false)} {
		if !b.codexEventLine(line, "2026-11-30T09:01:40+00:00") {
			t.Fatalf("line not taken: %s", line)
		}
	}
	var tools []*pyjson.Object
	for _, it := range b.items {
		if it.Value("type") == "tool" {
			tools = append(tools, it)
		}
	}
	if len(tools) != 2 {
		t.Fatalf("want 2 tool items, got %d", len(tools))
	}
	for i, want := range []string{"stopped", "completed"} {
		tool := tools[i]
		task, _ := tool.Value("task").(*pyjson.Object)
		if tool.Value("name") != "spawn_agent" || task == nil || task.Value("status") != want || task.Value("type") != "agent" {
			t.Fatalf("tool %d: %v task %v", i, pyjson.Str(tool), pyjson.Str(task))
		}
	}
	input := tools[0].Value("input").(*pyjson.Object)
	if input.Value("description") != "shell_home" {
		t.Fatalf("label: %v", pyjson.Str(input))
	}
	// The activity list keeps them (transcript_cache.go).
	if n := len(activityItems(b.items)); n != 2 {
		t.Fatalf("activity items: %d", n)
	}
}

// A command Codex leaves running while it goes on is a background task; it
// completes with its item, and one still open at the end of the turn was
// stopped with it (B-sub-1, 2026-11-30, abridged).
func TestCodexBackgroundTerminals(t *testing.T) {
	b := newTranscriptBuilder(TranscriptInput{Platform: "codex"})
	at := "2026-11-30T09:48:31+00:00"
	lines := []string{
		`{"type":"item.started","item":{"id":"item_3","type":"command_execution","command":"/bin/bash -lc 'sleep 20; date > out/bg.txt'","status":"in_progress"}}`,
		`{"type":"item.started","item":{"id":"item_4","type":"command_execution","command":"/bin/bash -lc 'ls out'","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"item_4","type":"command_execution","command":"/bin/bash -lc 'ls out'","aggregated_output":"sub1.txt\n","exit_code":0,"status":"completed"}}`,
		`{"type":"item.started","item":{"id":"item_5","type":"command_execution","command":"/bin/bash -lc 'sleep 600'","status":"in_progress"}}`,
		`{"type":"item.started","item":{"id":"item_6","type":"command_execution","command":"/bin/bash -lc 'cat out/bg.txt'","status":"in_progress"}}`,
		`{"type":"item.completed","item":{"id":"item_3","type":"command_execution","command":"/bin/bash -lc 'sleep 20; date > out/bg.txt'","aggregated_output":"","exit_code":0,"status":"completed"}}`,
		`{"type":"item.completed","item":{"id":"item_6","type":"command_execution","command":"/bin/bash -lc 'cat out/bg.txt'","aggregated_output":"Mon","exit_code":0,"status":"completed"}}`,
		`{"type":"turn.completed","usage":{"input_tokens":1,"output_tokens":1}}`,
	}
	for _, l := range lines {
		b.codexEventLine(l, at)
	}
	state := func(id string) string {
		tool := b.tools["codex-"+id]
		if tool == nil {
			t.Fatalf("no tool %s", id)
		}
		task, _ := tool.Value("task").(*pyjson.Object)
		if task == nil {
			return ""
		}
		return pyjson.Str(task.Value("status"))
	}
	if got := state("item_3"); got != "completed" {
		t.Fatalf("background command: %q", got)
	}
	if got := state("item_5"); got != "stopped" {
		t.Fatalf("command open at turn end: %q", got)
	}
	if state("item_4") != "" || state("item_6") != "" {
		t.Fatal("foreground commands must not become background tasks")
	}
}
