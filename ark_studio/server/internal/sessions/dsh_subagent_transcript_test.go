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

	"github.com/klauspost/compress/zstd"

	"arkstudio/go/internal/compat/pyjson"
)

func dshTestJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func writeDSHTestLog(t *testing.T, path string, compressed bool, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	data := strings.Join(lines, "\n") + "\n"
	if !compressed {
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	out := enc.EncodeAll([]byte(data), nil)
	enc.Close()
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func dshTestChildLines(t *testing.T, childID, parentID, cwd, label, prompt string, base int64) []string {
	t.Helper()
	at := base
	return []string{
		dshTestJSON(t, map[string]any{"type": "session", "version": 4, "id": childID,
			"createdAt": at, "cwd": cwd, "parentSession": parentID, "isSeeded": false,
			"origin": "subagent", "delegationDepth": 1}),
		dshTestJSON(t, map[string]any{"type": "subagent/descriptor", "seq": 0, "time": at + 1,
			"data": map[string]any{"version": 3, "mode": "continuable", "provider": "spawn", "label": label}}),
		dshTestJSON(t, map[string]any{"type": "turn/start", "seq": 1, "time": at + 2, "data": map[string]any{"turn": 1}}),
		dshTestJSON(t, map[string]any{"type": "step/start", "seq": 2, "time": at + 3, "data": map[string]any{"turn": 1, "step": 1}}),
		dshTestJSON(t, map[string]any{"type": "user/message", "seq": 3, "time": at + 4,
			"data": map[string]any{"role": "user", "source": map[string]any{"kind": "user"},
				"content": []any{map[string]any{"type": "text", "text": prompt}}}}),
		dshTestJSON(t, map[string]any{"type": "user/message", "seq": 4, "time": at + 5,
			"data": map[string]any{"role": "user", "source": map[string]any{"kind": "runtime-context"},
				"content": []any{map[string]any{"type": "text", "text": "<system-reminder>ignored</system-reminder>"}}}}),
		dshTestJSON(t, map[string]any{"type": "assistant/message", "seq": 5, "time": at + 6,
			"data": map[string]any{
				"turn": 1, "step": 1,
				"message": map[string]any{"role": "assistant", "content": []any{
					map[string]any{"type": "reasoning", "text": "Checking files."},
					map[string]any{"type": "text", "text": "I will inspect the repo."},
					map[string]any{"type": "tool-call", "id": "dup", "name": "bash", "arguments": "{}"},
				}},
				"usage": map[string]any{"inputTokens": 10, "outputTokens": 5, "totalTokens": 15},
			}}),
		dshTestJSON(t, map[string]any{"type": "tool/call", "seq": 6, "time": at + 7,
			"data": map[string]any{"turn": 1, "step": 1, "callId": "c1", "name": "bash",
				"arguments": `{"command":"ls","description":"List files"}`}}),
		dshTestJSON(t, map[string]any{"type": "tool/result", "seq": 7, "time": at + 8, "surfaceOp": "append",
			"data": map[string]any{
				"turn": 1, "step": 1,
				"message": map[string]any{"role": "tool", "toolCallId": "c1", "isError": false,
					"content": []any{map[string]any{"type": "text", "text": "README.md\n"}}},
			}}),
		dshTestJSON(t, map[string]any{"type": "step/end", "seq": 8, "time": at + 9, "data": map[string]any{"turn": 1, "step": 1}}),
		dshTestJSON(t, map[string]any{"type": "step/start", "seq": 9, "time": at + 10, "data": map[string]any{"turn": 1, "step": 2}}),
		dshTestJSON(t, map[string]any{"type": "assistant/message", "seq": 10, "time": at + 11,
			"data": map[string]any{
				"turn": 1, "step": 2,
				"message": map[string]any{"role": "assistant", "content": []any{
					map[string]any{"type": "text", "text": "Alpha finished."},
				}},
				"usage": map[string]any{"inputTokens": 20, "outputTokens": 3, "totalTokens": 23},
			}}),
		dshTestJSON(t, map[string]any{"type": "step/end", "seq": 11, "time": at + 12, "data": map[string]any{"turn": 1, "step": 2}}),
		dshTestJSON(t, map[string]any{"type": "turn/end", "seq": 12, "time": at + 13, "data": map[string]any{"turn": 1, "reason": map[string]any{"kind": "completed"}}}),
	}
}

func newDSHTestSession(t *testing.T, parentID, parentStatus string, stdout []*pyjson.Object) (*Manager, *Session) {
	t.Helper()
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261219120000abcdef"
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "workspace"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &Session{ID: id, Folder: dir, m: m, Meta: pyjson.NewObject(
		"id", id, "status", parentStatus, "platform", "dsh", "prompt", "Run subagents",
		"native_session_id", parentID)}
	m.sessions[id] = s
	appendLog(t, dir, stdout)
	return m, s
}

func TestDSHSubagentTranscriptFromChildSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	parentID := "session-56a11a10-deff-49b3-a21f-831d38ebcedc"
	ws := "/tmp/ark-ws"
	projectDir := filepath.Join(home, "sessions", dshProjectKey(ws))
	// Build after the session folder exists so the workspace matches the DSH key.
	at := "2026-12-19T08:00:00Z"
	parentEvents := []map[string]any{
		{"type": "session", "sessionId": parentID, "cwd": ws},
		{"type": "tool_call", "callId": "call_alpha", "tool": "subagent",
			"input": map[string]any{"name": "alpha", "description": "Alpha task", "prompt": "Do alpha work."}},
		{"type": "tool_result", "callId": "call_alpha", "status": "completed", "result": "started subagent alpha"},
		{"type": "tool_call", "callId": "call_beta", "tool": "subagent",
			"input": map[string]any{"name": "beta", "description": "Beta task", "prompt": "Do beta work."}},
		{"type": "tool_result", "callId": "call_beta", "status": "completed", "result": "started subagent beta"},
	}
	var stdout []*pyjson.Object
	for i, ev := range parentEvents {
		stdout = append(stdout, pyjson.NewObject("t", at, "line", dshTestJSON(t, ev)))
		_ = i
	}
	m, s := newDSHTestSession(t, parentID, "running", stdout)
	// The session workspace is what dshParentSessionDir derives from.
	ws = s.Workspace()
	projectDir = filepath.Join(home, "sessions", dshProjectKey(ws))
	parentFile := filepath.Join(projectDir, parentID, "session.v4.jsonl.zstd")
	base := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC).UnixMilli()
	writeDSHTestLog(t, parentFile, true,
		dshTestJSON(t, map[string]any{"type": "session", "version": 4, "id": parentID, "createdAt": base, "cwd": ws}),
		dshTestJSON(t, map[string]any{"type": "subagent/catalog", "seq": 1, "time": base + 1,
			"data": map[string]any{"version": 3, "childId": "child-alpha", "name": "alpha", "label": "Alpha task"}}),
		dshTestJSON(t, map[string]any{"type": "subagent/catalog", "seq": 2, "time": base + 2,
			"data": map[string]any{"version": 3, "childId": "child-beta", "name": "beta", "label": "Beta task"}}),
	)
	childFile := filepath.Join(projectDir, "child-alpha", "session.v4.jsonl.zstd")
	writeDSHTestLog(t, childFile, true, dshTestChildLines(t, "child-alpha", parentID, ws, "Alpha task", "Do alpha work.", base+100)...)

	data, err := m.AgentTranscript(s.ID, "dsh-call_alpha", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	messages, _, notices, _ := transcriptTexts(data)
	wantMessages := []string{"user: Do alpha work.", "assistant: I will inspect the repo.", "assistant: Alpha finished."}
	if strings.Join(messages, "|") != strings.Join(wantMessages, "|") {
		t.Fatalf("messages = %q, want %q", messages, wantMessages)
	}
	if len(notices) != 1 || notices[0] != "Checking files." {
		t.Fatalf("notices = %q", notices)
	}
	items := objects(data.Value("items"))
	tools := byType(items, "tool")
	if len(tools) != 1 || tools[0].Value("id") != "dsh-c1" || !strings.Contains(strOr(tools[0].Value("output")), "README.md") {
		t.Fatalf("tools = %v", pyjson.Str(items))
	}
	agent := objOr(data.Value("agent"))
	if agent.Value("agent_name") != "alpha" || agent.Value("description") != "Alpha task" ||
		agent.Value("status") != "running" || agent.Value("session_id") != "child-alpha" {
		t.Fatalf("agent = %v", pyjson.Str(agent))
	}
	task, _ := agent.Value("task").(*pyjson.Object)
	if task == nil || task.Value("status") != "running" || task.Value("summary") != "Alpha finished." {
		t.Fatalf("agent task = %v", pyjson.Str(task))
	}
	if !strings.Contains(strOr(agent.Value("output")), "Alpha finished.") {
		t.Fatalf("agent output = %v", pyjson.Str(agent))
	}
	// Accumulated usage from the child's assistant messages is reported.
	usage := objOr(data.Value("usage"))
	if usage.Value("total_tokens") == int64(0) {
		t.Fatalf("usage = %v", pyjson.Str(usage))
	}

	// The known signature suppresses a rebuild.
	again, err := m.AgentTranscript(s.ID, "dsh-call_alpha", TranscriptOptions{Tail: 50, Known: strOr(data.Value("signature"))})
	if err != nil || !pyjson.Truthy(again.Value("unchanged")) {
		t.Fatalf("known signature: %v %v", err, pyjson.Str(again))
	}
	// Full output of one child tool.
	one, err := m.AgentTranscript(s.ID, "dsh-call_alpha", TranscriptOptions{Item: "dsh-c1"})
	if err != nil {
		t.Fatal(err)
	}
	if item, _ := one.Value("item").(*pyjson.Object); item == nil || !strings.Contains(strOr(item.Value("output")), "README.md") {
		t.Fatalf("item lookup = %v", pyjson.Str(one))
	}

	// Parent inactive settles a still-marked-running child.
	s.Meta.Set("status", "stopped")
	stopped, err := m.AgentTranscript(s.ID, "dsh-call_alpha", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	if got := objOr(stopped.Value("agent")).Value("status"); got != "stopped" {
		t.Fatalf("stopped status = %v", got)
	}

	// A sub-agent whose child file is missing still shows its prompt and a notice.
	missing, err := m.AgentTranscript(s.ID, "dsh-call_beta", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	messages, _, notices, _ = transcriptTexts(missing)
	if len(messages) != 1 || messages[0] != "user: Do beta work." {
		t.Fatalf("fallback messages = %q", messages)
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "DeepSeek Harness") {
		t.Fatalf("fallback notices = %q", notices)
	}
	if objOr(missing.Value("agent")).Value("status") == "running" {
		t.Fatalf("stopped parent fallback must not claim running: %v", pyjson.Str(missing))
	}

	if _, err := m.AgentTranscript(s.ID, "dsh-missing", TranscriptOptions{}); err == nil || !strings.Contains(err.Error(), "sub-agent not found") {
		t.Fatalf("unknown agent error = %v", err)
	}
}

func TestDSHSubagentTranscriptFallsBackToDescriptor(t *testing.T) {
	home := t.TempDir()
	t.Setenv("DSH_HOME", home)
	parentID := "session-parent-descriptor"
	base := time.Date(2026, 12, 19, 8, 0, 0, 0, time.UTC).UnixMilli()
	parentEv := []map[string]any{
		{"type": "session", "sessionId": parentID, "cwd": "/tmp/ws"},
		{"type": "tool_call", "callId": "call_gamma", "tool": "subagent",
			"input": map[string]any{"name": "gamma", "description": "Gamma task", "prompt": "Do gamma work."}},
		{"type": "tool_result", "callId": "call_gamma", "status": "completed", "result": "started subagent gamma"},
	}
	var stdout []*pyjson.Object
	for _, ev := range parentEv {
		stdout = append(stdout, pyjson.NewObject("t", "2026-12-19T08:00:00Z", "line", dshTestJSON(t, ev)))
	}
	m, s := newDSHTestSession(t, parentID, "stopped", stdout)
	projectDir := filepath.Join(home, "sessions", dshProjectKey(s.Workspace()))
	writeDSHTestLog(t, filepath.Join(projectDir, parentID, "session.v4.jsonl.zstd"), true,
		dshTestJSON(t, map[string]any{"type": "session", "version": 4, "id": parentID, "createdAt": base, "cwd": s.Workspace()}),
	)
	writeDSHTestLog(t, filepath.Join(projectDir, "child-gamma", "session.v4.jsonl.zstd"), true,
		dshTestJSON(t, map[string]any{"type": "session", "version": 4, "id": "child-gamma", "createdAt": base + 10,
			"cwd": s.Workspace(), "parentSession": parentID, "origin": "subagent", "delegationDepth": 1}),
		dshTestJSON(t, map[string]any{"type": "subagent/descriptor", "seq": 0, "time": base + 11,
			"data": map[string]any{"version": 3, "label": "Gamma task"}}),
		dshTestJSON(t, map[string]any{"type": "assistant/message", "seq": 1, "time": base + 12,
			"data": map[string]any{"turn": 1, "step": 1, "message": map[string]any{
				"role": "assistant", "content": []any{map[string]any{"type": "text", "text": "Gamma done."}}}}}),
	)
	data, err := m.AgentTranscript(s.ID, "dsh-call_gamma", TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatal(err)
	}
	messages, _, _, _ := transcriptTexts(data)
	if len(messages) != 2 || messages[0] != "user: Do gamma work." || messages[1] != "assistant: Gamma done." {
		t.Fatalf("descriptor fallback messages = %q", messages)
	}
}

func TestDSHProjectKeyAndTornZstdFrame(t *testing.T) {
	got := dshProjectKey("/work/ark/runtime/agent-sessions/s_demo/workspace")
	if got != "--work-ark-runtime-agent-sessions-s_demo-workspace--" {
		t.Fatalf("project key = %q", got)
	}
	if got := dshProjectKey("/tmp/a b"); !strings.HasPrefix(got, "--tmp-a~0020b--") {
		t.Fatalf("escaped project key = %q", got)
	}
	enc, err := zstd.NewWriter(nil)
	if err != nil {
		t.Fatal(err)
	}
	frame := enc.EncodeAll([]byte("hello\n"), nil)
	enc.Close()
	// A live writer's incomplete trailing frame is ignored.
	prefix := dshCompleteZstdPrefix(append(append([]byte{}, frame...), 0x28, 0xB5, 0x2F, 0xFD, 0x00))
	if string(prefix) != string(frame) {
		t.Fatalf("complete prefix = %d bytes, want %d", len(prefix), len(frame))
	}
}
