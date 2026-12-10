// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func assertNoRawEventJSONMessages(t *testing.T, tr *pyjson.Object) {
	t.Helper()
	for _, it := range objects(tr.Value("items")) {
		if it.Value("type") != "message" || it.Value("role") != "assistant" {
			continue
		}
		txt := strings.TrimSpace(strOr(it.Value("text")))
		for _, bad := range []string{`{"event":`, `{"type":"step_update"`, `{"type":"session"`, `{"type":"status"`, `{"type":"init"`, `{"type":"tool_use"`, `{"type":"tool_result"`, `{"type":"final"`} {
			if strings.Contains(txt, bad) {
				t.Fatalf("raw event JSON leaked into assistant message: %s", cutMarked(txt, 200))
			}
		}
	}
}

func TestMixedHarnessAntigravityRenderedUnderClaude(t *testing.T) {
	at := "2026-12-08T10:00:00Z"
	conv := "edb1c8c1-50ba-4f3f-87eb-412d0e9d47c3"
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"event":"init","conversation_id":"`+conv+`","init":{"cwd":"/work","tools":["run_command"],"permission_mode":"always-proceed"}}`),
		pyjson.NewObject("t", at, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":0,"state":"DONE","step_type":"user_input"}}`),
		pyjson.NewObject("t", at, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":1,"state":"ACTIVE","step_type":"agent_response","text_delta":"Checking "}}`),
		pyjson.NewObject("t", at, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":1,"state":"DONE","step_type":"agent_response","text_delta":"repository status.\n"}}`),
		pyjson.NewObject("t", at, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":2,"state":"ACTIVE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"git status"}}}}`),
		pyjson.NewObject("t", at, "line", `{"event":"ark_agy_bg_task","conversation_id":"`+conv+`","task_id":"`+conv+`/task-2","description":"git status","status":"running","live":true}`),
		pyjson.NewObject("t", at, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":2,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"git status"},"output":"On branch main\n"}}}`),
		pyjson.NewObject("t", at, "line", `{"event":"result","result":{"conversation_id":"`+conv+`","status":"SUCCESS","response":"Checking repository status.\n","usage":{"input_tokens":500,"output_tokens":60,"total_tokens":560}}}`),
	}

	got := BuildTranscript(TranscriptInput{
		SessionID: "s_mixed_agy_claude",
		Status:    "stopped",
		Platform:  "claude",
		Prompt:    "Check git status",
		PromptAt:  at,
		Stdout:    stdout,
	})
	assertNoRawEventJSONMessages(t, got)

	items := objects(got.Value("items"))
	var assistantTexts []string
	var toolNames []string
	for _, it := range items {
		switch it.Value("type") {
		case "message":
			if it.Value("role") == "assistant" {
				assistantTexts = append(assistantTexts, strings.TrimSpace(strOr(it.Value("text"))))
			}
		case "tool":
			toolNames = append(toolNames, strOr(it.Value("name"))+":"+strOr(it.Value("status")))
		}
	}
	if len(assistantTexts) != 1 || assistantTexts[0] != "Checking repository status." {
		t.Fatalf("unexpected assistant messages: %v", assistantTexts)
	}
	if len(toolNames) != 1 || toolNames[0] != "run_command:ok" {
		t.Fatalf("unexpected tools: %v", toolNames)
	}
	usage := got.Value("usage").(*pyjson.Object)
	if usage.Value("source") != "reported" || usage.Value("total_tokens") != int64(560) {
		t.Fatalf("unexpected usage: %s", pyjson.Dumps(usage))
	}
}

func TestMixedHarnessClaudeAntigravityClaudeRoundTrip(t *testing.T) {
	at := "2026-12-08T10:00:00Z"
	conv := "c0ffee12-3456-4789-abcd-111111111111"
	stdout := []*pyjson.Object{
		// Turn 1: Claude Code
		pyjson.NewObject("t", "2026-12-08T10:00:01Z", "line", `{"type":"system","subtype":"init","session_id":"claude-s1","uuid":"u1"}`),
		pyjson.NewObject("t", "2026-12-08T10:00:02Z", "line", `{"type":"assistant","session_id":"claude-s1","uuid":"u2","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"pwd"}}]}}`),
		pyjson.NewObject("t", "2026-12-08T10:00:03Z", "line", `{"type":"user","session_id":"claude-s1","uuid":"u3","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"/work"}]}}`),
		pyjson.NewObject("t", "2026-12-08T10:00:04Z", "line", `{"type":"assistant","session_id":"claude-s1","uuid":"u3b","message":{"role":"assistant","content":[{"type":"text","text":"Claude turn 1 answer."}]}}`),
		pyjson.NewObject("t", "2026-12-08T10:00:05Z", "line", `{"type":"result","session_id":"claude-s1","uuid":"u4","result":"Claude turn 1 answer.","usage":{"input_tokens":100,"output_tokens":20}}`),
		// Switch to Antigravity
		pyjson.NewObject("t", "2026-12-08T10:01:00Z", "kind", "input", "line", "› Switch to Antigravity"),
		pyjson.NewObject("t", "2026-12-08T10:01:01Z", "line", `{"event":"init","conversation_id":"`+conv+`","init":{"cwd":"/work"}}`),
		pyjson.NewObject("t", "2026-12-08T10:01:02Z", "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":0,"state":"DONE","step_type":"user_input"}}`),
		pyjson.NewObject("t", "2026-12-08T10:01:03Z", "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":1,"state":"DONE","step_type":"tool","tool_name":"view_file","tool_info":{"name":"view_file","parameters":{"Path":"main.go"},"output":"package main"}}}`),
		pyjson.NewObject("t", "2026-12-08T10:01:04Z", "line", `{"event":"ark_agy_bg_task","conversation_id":"`+conv+`","task_id":"`+conv+`/task-9","description":"bg poll 1","status":"running","live":true}`),
		pyjson.NewObject("t", "2026-12-08T10:01:05Z", "line", `{"event":"ark_agy_bg_task","conversation_id":"`+conv+`","task_id":"`+conv+`/task-9","description":"bg poll 2","status":"completed","live":false}`),
		pyjson.NewObject("t", "2026-12-08T10:01:06Z", "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"Antigravity turn 2 answer."}}`),
		pyjson.NewObject("t", "2026-12-08T10:01:07Z", "line", `{"event":"result","result":{"conversation_id":"`+conv+`","status":"SUCCESS","response":"Antigravity turn 2 answer.","usage":{"input_tokens":200,"output_tokens":30,"total_tokens":230}}}`),
		// Switch back to Claude Code
		pyjson.NewObject("t", "2026-12-08T10:02:00Z", "kind", "input", "line", "› Switch back to Claude"),
		pyjson.NewObject("t", "2026-12-08T10:02:01Z", "line", `{"type":"system","subtype":"init","session_id":"claude-s2","uuid":"u5"}`),
		pyjson.NewObject("t", "2026-12-08T10:02:02Z", "line", `{"type":"assistant","session_id":"claude-s2","uuid":"u6","message":{"role":"assistant","content":[{"type":"text","text":"Claude turn 3 answer."}]}}`),
		pyjson.NewObject("t", "2026-12-08T10:02:03Z", "line", `{"type":"result","session_id":"claude-s2","uuid":"u7","result":"Claude turn 3 answer.","usage":{"input_tokens":150,"output_tokens":25}}`),
	}

	for _, plat := range []string{"claude", PlatformAntigravity} {
		got := BuildTranscript(TranscriptInput{
			SessionID: "s_mixed_rt_" + plat,
			Status:    "stopped",
			Platform:  plat,
			Prompt:    "Start task",
			PromptAt:  at,
			Stdout:    stdout,
		})
		assertNoRawEventJSONMessages(t, got)

		var assistants, tools []string
		for _, it := range objects(got.Value("items")) {
			switch it.Value("type") {
			case "message":
				if it.Value("role") == "assistant" {
					assistants = append(assistants, strings.TrimSpace(strOr(it.Value("text"))))
				}
			case "tool":
				tools = append(tools, strOr(it.Value("name")))
			}
		}
		if strings.Join(assistants, " | ") != "Claude turn 1 answer. | Antigravity turn 2 answer. | Claude turn 3 answer." {
			t.Fatalf("platform=%s assistants = %v", plat, assistants)
		}
		if strings.Join(tools, ",") != "Bash,view_file" {
			t.Fatalf("platform=%s tools = %v", plat, tools)
		}
	}

	// Verify cachedTranscript rebuilds cleanly when Platform changes.
	dir := t.TempDir()
	appendLog(t, dir, stdout)
	m := &Manager{}
	s := &Session{ID: "s_cache_switch", Folder: dir}
	trAgy, _ := m.cachedTranscript(s, TranscriptInput{SessionID: s.ID, Status: "stopped", Prompt: "Start task", PromptAt: at, Platform: PlatformAntigravity}, "")
	assertNoRawEventJSONMessages(t, trAgy)
	trClaude, _ := m.cachedTranscript(s, TranscriptInput{SessionID: s.ID, Status: "stopped", Prompt: "Start task", PromptAt: at, Platform: "claude"}, "")
	assertNoRawEventJSONMessages(t, trClaude)
	if itemsJSON(trAgy) != itemsJSON(trClaude) {
		t.Fatalf("cachedTranscript differed across platform switch:\n%s\n---\n%s", itemsJSON(trAgy), itemsJSON(trClaude))
	}
}

func TestMixedHarnessGeminiAndDSHUnderClaude(t *testing.T) {
	at := "2026-12-08T11:00:00Z"
	stdout := []*pyjson.Object{
		// Historical Gemini turn
		pyjson.NewObject("t", "2026-12-08T11:00:01Z", "line", `{"type":"init","session_id":"gem-12345678","model":"gemini-2.5-pro"}`),
		pyjson.NewObject("t", "2026-12-08T11:00:02Z", "line", `{"type":"message","role":"user","content":"Echoed prompt that should be dropped"}`),
		pyjson.NewObject("t", "2026-12-08T11:00:03Z", "line", `{"type":"tool_use","tool_name":"read_file","tool_id":"g1","parameters":{"path":"README.md"}}`),
		pyjson.NewObject("t", "2026-12-08T11:00:04Z", "line", `{"type":"tool_result","tool_id":"g1","status":"success","output":"# Repo"}`),
		pyjson.NewObject("t", "2026-12-08T11:00:05Z", "line", `{"type":"message","role":"assistant","content":"Gemini ","delta":true}`),
		pyjson.NewObject("t", "2026-12-08T11:00:06Z", "line", `{"type":"message","role":"assistant","content":"reply.","delta":true}`),
		pyjson.NewObject("t", "2026-12-08T11:00:07Z", "line", `{"type":"result","status":"success","stats":{"input_tokens":50,"output_tokens":10,"total_tokens":60}}`),
		// Historical DSH turn
		pyjson.NewObject("t", "2026-12-08T11:01:00Z", "kind", "input", "line", "› Continue with DSH"),
		pyjson.NewObject("t", "2026-12-08T11:01:01Z", "line", `{"type":"session","sessionId":"dsh-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", "2026-12-08T11:01:02Z", "line", `{"type":"status","phase":"turn_start","turn":1}`),
		pyjson.NewObject("t", "2026-12-08T11:01:03Z", "line", `{"type":"thinking","text":"Checking tests."}`),
		pyjson.NewObject("t", "2026-12-08T11:01:04Z", "line", `{"type":"tool_call","callId":"d1","tool":"run_shell","input":{"cmd":"go test"}}`),
		pyjson.NewObject("t", "2026-12-08T11:01:05Z", "line", `{"type":"tool_result","callId":"d1","status":"completed","result":"PASS"}`),
		pyjson.NewObject("t", "2026-12-08T11:01:06Z", "line", `{"type":"text","text":"DSH reply."}`),
		pyjson.NewObject("t", "2026-12-08T11:01:07Z", "line", `{"type":"final","sessionId":"dsh-01abc234","reason":{"kind":"completed"},"text":"DSH reply."}`),
		// Switched to Claude
		pyjson.NewObject("t", "2026-12-08T11:02:00Z", "kind", "input", "line", "› Finish with Claude"),
		pyjson.NewObject("t", "2026-12-08T11:02:01Z", "line", `{"type":"assistant","session_id":"cl-1","uuid":"cu1","message":{"role":"assistant","content":[{"type":"text","text":"Claude final reply."}]}}`),
		pyjson.NewObject("t", "2026-12-08T11:02:02Z", "line", `{"type":"result","session_id":"cl-1","uuid":"cu2","result":"Claude final reply.","usage":{"input_tokens":40,"output_tokens":10}}`),
	}

	got := BuildTranscript(TranscriptInput{
		SessionID: "s_mixed_gem_dsh",
		Status:    "stopped",
		Platform:  "claude",
		Prompt:    "Initial prompt",
		PromptAt:  at,
		Stdout:    stdout,
	})
	assertNoRawEventJSONMessages(t, got)

	var users, assistants, tools []string
	for _, it := range objects(got.Value("items")) {
		switch it.Value("type") {
		case "message":
			if it.Value("role") == "user" {
				users = append(users, strings.TrimSpace(strOr(it.Value("text"))))
			} else if it.Value("role") == "assistant" {
				assistants = append(assistants, strings.TrimSpace(strOr(it.Value("text"))))
			}
		case "tool":
			tools = append(tools, strOr(it.Value("name")))
		}
	}
	if strings.Join(users, " | ") != "Initial prompt | Continue with DSH | Finish with Claude" {
		t.Fatalf("unexpected users (echoed Gemini prompt should be dropped): %v", users)
	}
	if strings.Join(assistants, " | ") != "Gemini reply. | DSH reply. | Claude final reply." {
		t.Fatalf("unexpected assistants: %v", assistants)
	}
	if strings.Join(tools, ",") != "read_file,run_shell" {
		t.Fatalf("unexpected tools: %v", tools)
	}
}
