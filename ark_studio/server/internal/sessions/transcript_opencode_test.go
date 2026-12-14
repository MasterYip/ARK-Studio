// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestOpenCodeJSONArgv(t *testing.T) {
	cases := []struct {
		in   []string
		want []string
	}{
		{
			in:   []string{"opencode", "run", "hello world"},
			want: []string{"opencode", "run", "--format", "json", "hello world"},
		},
		{
			in:   []string{"opencode", "run", "--model", "gemini-4-neon", "fix bug"},
			want: []string{"opencode", "run", "--format", "json", "--model", "gemini-4-neon", "fix bug"},
		},
		{
			in:   []string{"opencode", "run", "--format", "json", "hello"},
			want: []string{"opencode", "run", "--format", "json", "hello"},
		},
		{
			in:   []string{"opencode", "run", "--format=json", "hello"},
			want: []string{"opencode", "run", "--format=json", "hello"},
		},
		{
			in:   []string{"opencode", "run", "--format", "default", "hello"},
			want: []string{"opencode", "run", "--format", "default", "hello"},
		},
		{
			in:   []string{"opencode", "run"},
			want: []string{"opencode", "run", "--format", "json"},
		},
		{
			in:   []string{"custom-opencode-wrapper", "exec", "hello"},
			want: []string{"custom-opencode-wrapper", "exec", "hello"},
		},
	}
	for _, tc := range cases {
		got := opencodeJSONArgv(tc.in)
		if strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
			t.Errorf("opencodeJSONArgv(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestOpenCodeJSONStreamTranscript(t *testing.T) {
	at := "2026-12-13T10:00:00Z"
	sid := "ses_opencode_001"
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"step_start","timestamp":1765620000100,"sessionID":"`+sid+`","part":{"id":"prt_1","sessionID":"`+sid+`","messageID":"msg_1","type":"step-start","snapshot":"abc123"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"reasoning","timestamp":1765620000200,"sessionID":"`+sid+`","part":{"id":"prt_2","sessionID":"`+sid+`","messageID":"msg_1","type":"reasoning","text":"Checking ARK-PROMPT.md first."}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_use","timestamp":1765620000300,"sessionID":"`+sid+`","part":{"partID":"prt_3","sessionID":"`+sid+`","messageID":"msg_1","type":"tool","id":"call_read_1","tool":"read","state":{"status":"completed","input":{"filePath":"ARK-PROMPT.md"},"output":"# Prompt\nBuild feature","title":"ARK-PROMPT.md"}}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_use","timestamp":1765620000400,"sessionID":"`+sid+`","part":{"partID":"prt_4","sessionID":"`+sid+`","messageID":"msg_1","type":"tool","id":"call_bash_2","tool":"bash","state":{"status":"error","input":{"command":"false"},"error":"exit status 1","title":"false"}}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_use","timestamp":1765620000450,"sessionID":"`+sid+`","part":{"partID":"prt_4b","sessionID":"`+sid+`","messageID":"msg_1","type":"tool","id":"call_big_3","tool":"read","state":{"status":"completed","input":{"filePath":"huge.log"},"output":"very long truncated`),
		pyjson.NewObject("t", at, "line", `{"type":"retry","timestamp":1765620000500,"sessionID":"`+sid+`","messageID":"msg_1","attempt":1,"nextRetryAt":1765620002500,"error":{"message":"429 rate limited"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"background_wait","timestamp":1765620000600,"sessionID":"`+sid+`","jobs":[{"id":"job_1","kind":"bash","title":"go test"}]}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","timestamp":1765620000700,"sessionID":"`+sid+`","part":{"id":"prt_5","sessionID":"`+sid+`","messageID":"msg_1","type":"text","text":"All checks finished. Ready to proceed?"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"step_finish","timestamp":1765620000800,"sessionID":"`+sid+`","part":{"id":"prt_6","sessionID":"`+sid+`","messageID":"msg_1","type":"step-finish","reason":"stop","snapshot":"def456","cost":0.0125,"tokens":{"input":1200,"output":340,"reasoning":80,"cache":{"read":500,"write":100}}}}`),
		pyjson.NewObject("t", at, "line", `{"type":"error","timestamp":1765620000900,"sessionID":"`+sid+`","error":{"name":"APIError","message":"upstream timeout"}}`),
	}

	tr := BuildTranscript(TranscriptInput{
		SessionID: "s_opencode_json",
		Status:    "stopped",
		Platform:  "opencode",
		Prompt:    "Inspect workspace",
		PromptAt:  at,
		Stdout:    stdout,
	})
	assertNoLeakedProtocolJSON(t, tr)

	var reasonings, warnings, infos, assistants, errs []string
	tools := map[string]*pyjson.Object{}
	for _, it := range objects(tr.Value("items")) {
		switch it.Value("type") {
		case "message":
			if it.Value("role") == "assistant" {
				assistants = append(assistants, strOr(it.Value("text")))
			}
		case "tool":
			tools[strOr(it.Value("id"))] = it
		case "notice":
			switch it.Value("level") {
			case "reasoning":
				reasonings = append(reasonings, strOr(it.Value("text")))
			case "warning":
				warnings = append(warnings, strOr(it.Value("text")))
			default:
				infos = append(infos, strOr(it.Value("text")))
			}
		case "error":
			errs = append(errs, strOr(it.Value("text")))
		}
	}

	if len(reasonings) != 1 || !strings.Contains(reasonings[0], "Checking ARK-PROMPT.md first.") {
		t.Fatalf("unexpected reasoning notices: %v", reasonings)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "Retrying (attempt 1): 429 rate limited") {
		t.Fatalf("unexpected retry warnings: %v", warnings)
	}
	if len(infos) != 1 || !strings.Contains(infos[0], "Waiting for 1 background job: go test") {
		t.Fatalf("unexpected background_wait notices: %v", infos)
	}
	if len(assistants) != 1 || assistants[0] != "All checks finished. Ready to proceed?" {
		t.Fatalf("unexpected assistant messages: %v", assistants)
	}
	if len(errs) != 1 || errs[0] != "APIError: upstream timeout" {
		t.Fatalf("unexpected error cards: %v", errs)
	}

	readTool := tools["opencode-call_read_1"]
	if readTool == nil || readTool.Value("name") != "read" || readTool.Value("status") != "ok" ||
		!strings.Contains(strOr(readTool.Value("output")), "Build feature") {
		t.Fatalf("unexpected completed read tool: %s", pyjson.Dumps(readTool))
	}
	bashTool := tools["opencode-call_bash_2"]
	if bashTool == nil || bashTool.Value("name") != "bash" || bashTool.Value("status") != "error" ||
		!strings.Contains(strOr(bashTool.Value("output")), "exit status 1") {
		t.Fatalf("unexpected errored bash tool: %s", pyjson.Dumps(bashTool))
	}
	bigTool := tools["opencode-call_big_3"]
	if bigTool == nil || bigTool.Value("name") != "read" || bigTool.Value("status") != "ok" ||
		!strings.Contains(strOr(bigTool.Value("output")), "too long") {
		t.Fatalf("unexpected truncated tool_use salvage: %s", pyjson.Dumps(bigTool))
	}

	usage := tr.Value("usage").(*pyjson.Object)
	if usage.Value("source") != "reported" ||
		intOr(usage.Value("input_tokens"), 0) != 1200 ||
		intOr(usage.Value("output_tokens"), 0) != 340 ||
		intOr(usage.Value("reasoning_tokens"), 0) != 80 ||
		intOr(usage.Value("cache_read_input_tokens"), 0) != 500 ||
		intOr(usage.Value("cache_creation_input_tokens"), 0) != 100 ||
		intOr(usage.Value("total_tokens"), 0) != 2140 {
		t.Fatalf("unexpected usage: %s", pyjson.Dumps(usage))
	}
	reported := usage.Value("reported").(*pyjson.Object)
	if cost, ok := reported.Value("cost").(float64); !ok || cost < 0.0124 || cost > 0.0126 {
		t.Fatalf("expected reported.cost=0.0125, got %v", reported.Value("cost"))
	}

	// Verify reportedUsage and lastAssistantText on a clean finish (through step_finish),
	// and lastFailureText when a trailing error event is present.
	dir := t.TempDir()
	var cleanLines []string
	for _, row := range stdout[:len(stdout)-1] {
		cleanLines = append(cleanLines, string(pyjson.Dumps(row)))
	}
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(strings.Join(cleanLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	sess := &Session{ID: "s_opencode_json_disk", Folder: dir}
	ru, _ := reportedUsage(sess)
	if intOr(ru.Value("input_tokens"), 0) != 1200 || intOr(ru.Value("output_tokens"), 0) != 340 || intOr(ru.Value("total_tokens"), 0) != 2140 {
		t.Fatalf("reportedUsage missed OpenCode step_finish: %s", pyjson.Dumps(ru))
	}
	if got := lastAssistantText(sess); got != "All checks finished. Ready to proceed?" {
		t.Fatalf("lastAssistantText = %q, want assistant text", got)
	}
	errLines := append(cleanLines, string(pyjson.Dumps(stdout[len(stdout)-1])))
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(strings.Join(errLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := lastFailureText(sess); got != "APIError: upstream timeout" {
		t.Fatalf("lastFailureText = %q, want APIError: upstream timeout", got)
	}
}

func TestOpenCodeLegacyStderrTranscript(t *testing.T) {
	at := "2026-11-30T14:18:34Z"
	stderr := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", "\x1b[1m> build · gemini-4-neon\x1b[0m"),
		pyjson.NewObject("t", at, "line", "Thinking: Need to read the prompt and scaffold workspace."),
		pyjson.NewObject("t", at, "line", "→ Read ARK-PROMPT.md"),
		pyjson.NewObject("t", at, "line", "← Edit server/main.go"),
		pyjson.NewObject("t", at, "line", "✱ Glob *.go"),
		pyjson.NewObject("t", at, "line", "⚙ mcp.search transcript"),
		pyjson.NewObject("t", at, "line", "waiting for 1 background job"),
		pyjson.NewObject("t", at, "line", "! retrying (attempt 1)"),
		pyjson.NewObject("t", at, "line", `$ mkdir -p /tmp/opencode-demo && \`),
		pyjson.NewObject("t", at, "line", `  echo "hello from bash"`),
		pyjson.NewObject("t", at, "line", `hello from bash`),
		pyjson.NewObject("t", at, "line", `error: non-fatal shell stdout line inside bash output`),
		pyjson.NewObject("t", at, "line", "> build · gemini-4-neon"),
		pyjson.NewObject("t", at, "line", "Error: auth failed"),
	}
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", "2026-11-30T14:18:35Z", "line", "Finished legacy OpenCode run."),
	}

	tr := BuildTranscript(TranscriptInput{
		SessionID: "s_20261130141834b6c808",
		Status:    "errored",
		Platform:  "opencode",
		Prompt:    "Run build",
		PromptAt:  at,
		Stdout:    stdout,
		Stderr:    stderr,
	})

	var tools []*pyjson.Object
	var errs []string
	var sawThinking, sawWait, sawRetry bool
	for _, it := range objects(tr.Value("items")) {
		switch it.Value("type") {
		case "tool":
			tools = append(tools, it)
		case "error":
			errs = append(errs, strOr(it.Value("text")))
		case "notice":
			txt := strOr(it.Value("text"))
			if it.Value("level") == "reasoning" && strings.Contains(txt, "Need to read the prompt") {
				sawThinking = true
			}
			if strings.Contains(txt, "waiting for 1 background job") {
				sawWait = true
			}
			if it.Value("level") == "warning" && strings.Contains(txt, "! retrying (attempt 1)") {
				sawRetry = true
			}
		}
	}

	if len(errs) != 1 || errs[0] != "Error: auth failed" {
		t.Fatalf("expected exactly 1 real error card ('Error: auth failed'), got %v", errs)
	}
	if !sawThinking || !sawWait || !sawRetry {
		t.Fatalf("missing expected legacy notices: thinking=%v wait=%v retry=%v", sawThinking, sawWait, sawRetry)
	}
	if len(tools) != 5 {
		t.Fatalf("expected 5 parsed tools (Read, Edit, Glob, mcp.search, bash), got %d: %s", len(tools), itemsJSON(tr))
	}
	if tools[0].Value("name") != "Read" || tools[0].Value("status") != "ok" {
		t.Fatalf("unexpected Read tool: %s", pyjson.Dumps(tools[0]))
	}
	if in, _ := tools[0].Value("input").(*pyjson.Object); in == nil || in.Value("path") != "ARK-PROMPT.md" {
		t.Fatalf("expected Read input.path=ARK-PROMPT.md, got %s", pyjson.Dumps(tools[0]))
	}
	if tools[1].Value("name") != "Edit" || tools[1].Value("status") != "ok" {
		t.Fatalf("unexpected Edit tool: %s", pyjson.Dumps(tools[1]))
	}
	bash := tools[4]
	if bash.Value("name") != "bash" || bash.Value("status") != "ok" {
		t.Fatalf("unexpected bash tool: %s", pyjson.Dumps(bash))
	}
	bashIn, _ := bash.Value("input").(*pyjson.Object)
	cmd := strOr(bashIn.Value("command"))
	if !strings.Contains(cmd, "mkdir -p /tmp/opencode-demo && \\") || !strings.Contains(cmd, `echo "hello from bash"`) {
		t.Fatalf("multiline bash command not preserved: %q", cmd)
	}
	out := strOr(bash.Value("output"))
	if !strings.Contains(out, "hello from bash") || !strings.Contains(out, "error: non-fatal shell stdout line inside bash output") {
		t.Fatalf("bash output lines not captured into tool output: %q", out)
	}
}

func TestOpenCodeMixedHarnessSwitch(t *testing.T) {
	stdout := []*pyjson.Object{
		// Turn 1: Codex
		pyjson.NewObject("t", "2026-12-13T11:00:01Z", "line", `{"type":"thread.started","thread_id":"01999999-aaaa-7bbb-cccc-111111111111"}`),
		pyjson.NewObject("t", "2026-12-13T11:00:02Z", "line", `{"type":"item.completed","item":{"id":"cmd_1","type":"command_execution","command":"pwd","aggregated_output":"/work","exit_code":0,"status":"completed"}}`),
		pyjson.NewObject("t", "2026-12-13T11:00:03Z", "line", `{"type":"item.completed","item":{"id":"msg_1","type":"agent_message","text":"Codex turn 1 reply."}}`),
		pyjson.NewObject("t", "2026-12-13T11:00:04Z", "line", `{"type":"turn.completed","usage":{"input_tokens":100,"output_tokens":20}}`),
		// Turn 2: Claude
		pyjson.NewObject("t", "2026-12-13T11:01:00Z", "kind", "input", "line", "› Switch to Claude"),
		pyjson.NewObject("t", "2026-12-13T11:01:01Z", "line", `{"type":"system","subtype":"init","session_id":"cl-1","uuid":"u1"}`),
		pyjson.NewObject("t", "2026-12-13T11:01:02Z", "line", `{"type":"assistant","session_id":"cl-1","uuid":"u2","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"ls"}}]}}`),
		pyjson.NewObject("t", "2026-12-13T11:01:03Z", "line", `{"type":"user","session_id":"cl-1","uuid":"u3","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"main.go"}]}}`),
		pyjson.NewObject("t", "2026-12-13T11:01:04Z", "line", `{"type":"assistant","session_id":"cl-1","uuid":"u4","message":{"role":"assistant","content":[{"type":"text","text":"Claude turn 2 reply."}]}}`),
		pyjson.NewObject("t", "2026-12-13T11:01:05Z", "line", `{"type":"result","session_id":"cl-1","uuid":"u5","result":"Claude turn 2 reply.","usage":{"input_tokens":200,"output_tokens":30}}`),
		// Turn 3: OpenCode legacy stderr
		pyjson.NewObject("t", "2026-12-13T11:02:00Z", "kind", "input", "line", "› Switch to OpenCode legacy"),
		pyjson.NewObject("t", "2026-12-13T11:02:05Z", "line", "OpenCode legacy turn 3 reply."),
		// Turn 4: OpenCode JSON
		pyjson.NewObject("t", "2026-12-13T11:03:00Z", "kind", "input", "line", "› Switch to OpenCode JSON"),
		pyjson.NewObject("t", "2026-12-13T11:03:01Z", "line", `{"type":"step_start","timestamp":1765623781000,"sessionID":"ses_oc_4","part":{"id":"p1","sessionID":"ses_oc_4","messageID":"m1","type":"step-start"}}`),
		pyjson.NewObject("t", "2026-12-13T11:03:02Z", "line", `{"type":"tool_use","timestamp":1765623782000,"sessionID":"ses_oc_4","part":{"partID":"p2","sessionID":"ses_oc_4","messageID":"m1","type":"tool","id":"oc_call_4","tool":"grep","state":{"status":"completed","input":{"pattern":"TODO"},"output":"none"}}}`),
		pyjson.NewObject("t", "2026-12-13T11:03:03Z", "line", `{"type":"text","timestamp":1765623783000,"sessionID":"ses_oc_4","part":{"id":"p3","sessionID":"ses_oc_4","messageID":"m1","type":"text","text":"OpenCode JSON turn 4 reply."}}`),
		pyjson.NewObject("t", "2026-12-13T11:03:04Z", "line", `{"type":"step_finish","timestamp":1765623784000,"sessionID":"ses_oc_4","part":{"id":"p4","sessionID":"ses_oc_4","messageID":"m1","type":"step-finish","cost":0.005,"tokens":{"input":300,"output":50,"reasoning":0,"cache":{"read":0,"write":0}}}}`),
	}
	stderr := []*pyjson.Object{
		pyjson.NewObject("t", "2026-12-13T11:00:01Z", "line", `2026-12-13T11:00:01.000Z  WARN codex_core::state: benign trace`),
		pyjson.NewObject("t", "2026-12-13T11:01:01Z", "line", `[claude-code:unrecognized_model] custom-model`),
		pyjson.NewObject("t", "2026-12-13T11:02:01Z", "line", `> build · gemini-4-neon`),
		pyjson.NewObject("t", "2026-12-13T11:02:02Z", "line", `→ Read README.md`),
		pyjson.NewObject("t", "2026-12-13T11:02:03Z", "line", `$ echo ok`),
		pyjson.NewObject("t", "2026-12-13T11:02:04Z", "line", `ok`),
	}

	for _, plat := range []string{"opencode", "codex", "claude", "gemini", ""} {
		t.Run("platform_"+plat, func(t *testing.T) {
			tr := BuildTranscript(TranscriptInput{
				SessionID: "s_mixed_oc_" + plat,
				Status:    "stopped",
				Platform:  plat,
				Prompt:    "Start mixed session",
				PromptAt:  "2026-12-13T11:00:00Z",
				Stdout:    stdout,
				Stderr:    stderr,
			})
			assertNoLeakedProtocolJSON(t, tr)

			var assistants []string
			toolNames := map[string]bool{}
			for _, it := range objects(tr.Value("items")) {
				switch it.Value("type") {
				case "error":
					t.Fatalf("unexpected error card under platform=%q: %s", plat, pyjson.Dumps(it))
				case "message":
					if it.Value("role") == "assistant" {
						assistants = append(assistants, strOr(it.Value("text")))
					}
				case "tool":
					if it.Value("status") != "ok" {
						t.Fatalf("tool not ok under platform=%q: %s", plat, pyjson.Dumps(it))
					}
					toolNames[strOr(it.Value("name"))] = true
				}
			}

			joined := strings.Join(assistants, "\n")
			for _, want := range []string{
				"Codex turn 1 reply.",
				"Claude turn 2 reply.",
				"OpenCode legacy turn 3 reply.",
				"OpenCode JSON turn 4 reply.",
			} {
				if !strings.Contains(joined, want) {
					t.Fatalf("platform=%q missing reply %q in %v", plat, want, assistants)
				}
			}
			for _, wantTool := range []string{"command", "Bash", "Read", "bash", "grep"} {
				if !toolNames[wantTool] {
					t.Fatalf("platform=%q missing tool %q in %v", plat, wantTool, toolNames)
				}
			}
			usage := tr.Value("usage").(*pyjson.Object)
			// Codex (120) + Claude (230) + OpenCode (350) = 700
			if usage.Value("source") != "reported" || intOr(usage.Value("total_tokens"), 0) != 700 {
				t.Fatalf("platform=%q expected total_tokens=700, got %s", plat, pyjson.Dumps(usage))
			}
		})
	}
}

func TestOpenCodeContinueClearsStaleTurnEndAndReinspectsNewReply(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "fake-opencode.sh")
	// Sleep briefly so we can assert stale turn_end is cleared while running, then emit normal reply.
	body := "#!/bin/sh\nsleep 0.15\nprintf '{\"type\":\"step_start\",\"timestamp\":1765620000100,\"sessionID\":\"ses_oc_ok\",\"part\":{\"id\":\"p1\",\"type\":\"step-start\"}}\\n'\n" +
		"printf '{\"type\":\"text\",\"timestamp\":1765620000200,\"sessionID\":\"ses_oc_ok\",\"part\":{\"id\":\"p2\",\"type\":\"text\",\"text\":\"All checks passed cleanly.\"}}\\n'\n" +
		"printf '{\"type\":\"step_finish\",\"timestamp\":1765620000300,\"sessionID\":\"ses_oc_ok\",\"part\":{\"id\":\"p3\",\"type\":\"step-finish\",\"reason\":\"stop\"}}\\n'\n"
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Presets = []*pyjson.Object{
		pyjson.NewObject("id", "opencode", "label", "OpenCode", "command", []any{script, "run", "{prompt}"},
			"followup", false, "permission_modes", []any{"full_access"}),
	}

	inspectedAnswer := make(chan string, 1)
	m.TurnInspector = func(_ context.Context, in TurnInspectInput) (*TurnInspectResult, error) {
		select {
		case inspectedAnswer <- in.LastAnswerText:
		default:
		}
		return &TurnInspectResult{Outcome: "done", Reason: "completed normally"}, nil
	}

	// Seed a session that previously failed on Claude with a 429 budget error.
	s := makeTestSession(t, m, "s_ocrecover01", map[string]any{
		"platform":    "claude",
		"access_mode": "full_access",
		"status":      "errored",
		"error":       "API Error: Request rejected (429) · gemini daily API key budget exhausted",
		"turn_end": pyjson.NewObject(
			"at", "2026-12-13T09:00:00Z",
			"outcome", "error",
			"detail", "api_429_budget_exhausted",
			"reason", "API Error: Request rejected (429) · gemini daily API key budget exhausted",
			"inspected_by", "assistant",
			"text_hash", "oldhash",
		),
	})
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.appendEvent(s, "stdout", `{"type":"result","subtype":"success","is_error":true,"result":"API Error: Request rejected (429) · gemini daily API key budget exhausted"}`, "")

	pub, err := m.ContinueSession(nil, s.ID, "继续", ContinueOptions{Platform: "opencode", AccessMode: "full_access"})
	if err != nil {
		t.Fatalf("ContinueSession failed: %v", err)
	}
	// While OpenCode is running, stale error turn_end & quota_exhausted must be cleared.
	if pub.Value("turn_end") != nil {
		t.Fatalf("stale turn_end leaked while running: %s", pyjson.Dumps(pub.Value("turn_end")))
	}
	if pyjson.Truthy(pub.Value("quota_exhausted")) {
		t.Fatalf("stale quota_exhausted leaked while running on OpenCode")
	}

	waitUntil(t, 5*time.Second, func() bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		te := objOr(s.Meta.Value("turn_end"))
		return strOr(s.Meta.Value("status")) == "stopped" && strOr(te.Value("inspected_by")) == "assistant"
	})

	select {
	case ans := <-inspectedAnswer:
		if ans != "All checks passed cleanly." {
			t.Fatalf("TurnInspector received wrong answer: %q", ans)
		}
	default:
		t.Fatalf("TurnInspector was not called for OpenCode turn")
	}

	m.mu.Lock()
	te := objOr(s.Meta.Value("turn_end"))
	outcome := strOr(te.Value("outcome"))
	hash := strOr(te.Value("text_hash"))
	m.mu.Unlock()
	if outcome != "done" || hash == "oldhash" || hash == "" {
		t.Fatalf("unexpected final turn_end: outcome=%q text_hash=%q full=%s", outcome, hash, pyjson.Dumps(te))
	}
}

func TestOpenCodeNativeSessionIDFromLine(t *testing.T) {
	cases := []struct {
		name string
		line string
		want string
	}{
		{
			name: "step_start with hex ses id",
			line: `{"type":"step_start","timestamp":1765620000100,"sessionID":"ses_4d9e8a1b2c3d","part":{"id":"prt_1","type":"step-start"}}`,
			want: "ses_4d9e8a1b2c3d",
		},
		{
			name: "text with uuid-like ses id",
			line: `{"type":"text","timestamp":1765620000700,"sessionID":"ses_0195a1b2c3d4e5f6a7b8","part":{"id":"prt_5","type":"text","text":"ok"}}`,
			want: "ses_0195a1b2c3d4e5f6a7b8",
		},
		{
			name: "too short rejected",
			line: `{"type":"step_start","sessionID":"ses_1"}`,
			want: "",
		},
		{
			name: "invalid chars rejected",
			line: `{"type":"step_start","sessionID":"ses_bad id/path"}`,
			want: "",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NativeSessionIDFromLine(tc.line); got != tc.want {
				t.Errorf("NativeSessionIDFromLine(%s) = %q, want %q", tc.line, got, tc.want)
			}
		})
	}

	// Verify observeNativeID persists native_session_id for platform == "opencode".
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	s := makeTestSession(t, m, "s_oc_obs_01", map[string]any{"platform": "opencode", "status": "running"})
	if err := os.MkdirAll(s.Folder, 0o755); err != nil {
		t.Fatal(err)
	}
	m.observeNativeID(s, `{"type":"step_start","sessionID":"ses_4d9e8a1b2c3d","part":{"type":"step-start"}}`)
	if got := strOr(metaOf(m, s, "native_session_id")); got != "ses_4d9e8a1b2c3d" {
		t.Fatalf("observeNativeID did not save OpenCode sessionID: got %q", got)
	}
	if !m.Resumable(s) {
		t.Fatalf("expected OpenCode session with native_session_id to be Resumable")
	}
}

func TestOpenCodeResumeArgvAndJSONOrdering(t *testing.T) {
	cases := []struct {
		name string
		in   []string
		want []string
	}{
		{
			name: "resume then opencodeJSONArgv produces --format json --session <id>",
			in:   []string{"opencode", "run", "follow up prompt"},
			want: []string{"opencode", "run", "--format", "json", "--session", "ses_4d9e8a1b2c3d", "follow up prompt"},
		},
		{
			name: "preset with --format json already present",
			in:   []string{"opencode", "run", "--format", "json", "follow up prompt"},
			want: []string{"opencode", "run", "--session", "ses_4d9e8a1b2c3d", "--format", "json", "follow up prompt"},
		},
		{
			name: "existing --session not duplicated",
			in:   []string{"opencode", "run", "--session", "ses_existing_01", "hello"},
			want: []string{"opencode", "run", "--format", "json", "--session", "ses_existing_01", "hello"},
		},
		{
			name: "existing -s not duplicated",
			in:   []string{"opencode", "run", "-s", "ses_existing_01", "hello"},
			want: []string{"opencode", "run", "--format", "json", "-s", "ses_existing_01", "hello"},
		},
		{
			name: "existing --continue not overridden",
			in:   []string{"opencode", "run", "--continue", "hello"},
			want: []string{"opencode", "run", "--format", "json", "--continue", "hello"},
		},
		{
			name: "without run subcommand unchanged",
			in:   []string{"custom-opencode", "exec", "hello"},
			want: []string{"custom-opencode", "exec", "hello"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := opencodeJSONArgv(resumeArgv(tc.in, "opencode", "ses_4d9e8a1b2c3d", "follow up prompt"))
			if strings.Join(got, "\x00") != strings.Join(tc.want, "\x00") {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOpenCodeContinueAutoResumeAndWakeEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell mock script test runs on POSIX")
	}
	recordDir := t.TempDir()
	script := filepath.Join(t.TempDir(), "mock-opencode-resume.sh")
	body := `#!/bin/sh
set -eu
turn_file="` + recordDir + `/turn1.args"
env_file="` + recordDir + `/turn1.env"
if [ -f "$turn_file" ]; then
  turn_file="` + recordDir + `/turn2.args"
  env_file="` + recordDir + `/turn2.env"
fi
printf '%s\n' "$@" > "$turn_file"
printf 'ARK_WAKE=%s\n' "${ARK_WAKE:-}" > "$env_file"
printf '{"type":"step_start","timestamp":1765620000100,"sessionID":"ses_0195opencode01","part":{"id":"p1","type":"step-start"}}\n'
printf '{"type":"text","timestamp":1765620000200,"sessionID":"ses_0195opencode01","part":{"id":"p2","type":"text","text":"turn complete"}}\n'
printf '{"type":"step_finish","timestamp":1765620000300,"sessionID":"ses_0195opencode01","part":{"id":"p3","type":"step-finish","reason":"stop"}}\n'
`
	if err := os.WriteFile(script, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m.Presets = []*pyjson.Object{
		pyjson.NewObject(
			"id", "opencode", "label", "OpenCode", "available", true,
			"command", []any{script, "run", "{prompt}"},
			"prompt_mode", "arg", "followup", false,
			"permission_modes", []any{"read_only", "full_access"},
		),
	}
	projDir := t.TempDir()
	h := &Hooks{
		Project: func() (*pyjson.Object, error) {
			return pyjson.NewObject("id", "prj_oc", "name", "OpenCodeProj", "path", projDir), nil
		},
		CoreRules: func(pid, actor string) string {
			return "CORE RULES (rules r-oc-1): keep work in ARK."
		},
		CoreRulesVersion: func(string, string) string { return "r-oc-1" },
		WakesIdle:        func(string) bool { return true },
	}

	s, err := m.Start(h, pyjson.NewObject(
		"platform", "opencode", "prompt", "first opencode task", "access_mode", "full_access",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "opencode turn 1 finishes", func() bool { return !m.IsActive(s) })

	if got := strOr(metaOf(m, s, "native_session_id")); got != "ses_0195opencode01" {
		t.Fatalf("native_session_id = %q, want ses_0195opencode01", got)
	}
	if !m.Resumable(s) {
		t.Fatalf("expected stopped OpenCode session to be Resumable")
	}
	env1, err := os.ReadFile(filepath.Join(recordDir, "turn1.env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env1), "ARK_WAKE=ark") {
		t.Fatalf("turn 1 missing ARK_WAKE=ark: %q", string(env1))
	}
	args1, err := os.ReadFile(filepath.Join(recordDir, "turn1.args"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(args1), "ARK SESSION (added by ARK") || !strings.Contains(string(args1), "Provider workflow (OpenCode)") {
		t.Fatalf("turn 1 missing ARK session block / OpenCode guidance:\n%s", string(args1))
	}

	// ContinueSession WITHOUT explicit Resume: true must auto-resume via --session ses_0195opencode01.
	if _, err := m.ContinueSession(h, s.ID, "follow-up check", ContinueOptions{Actor: "alice"}); err != nil {
		t.Fatalf("ContinueSession auto-resume failed: %v", err)
	}
	waitFor(t, "opencode turn 2 finishes", func() bool { return !m.IsActive(s) })

	args2Bytes, err := os.ReadFile(filepath.Join(recordDir, "turn2.args"))
	if err != nil {
		t.Fatal(err)
	}
	args2 := string(args2Bytes)
	if !strings.Contains(args2, "run\n--format\njson\n--session\nses_0195opencode01\n") {
		t.Fatalf("turn 2 argv missing expected --format json --session ses_0195opencode01 sequence:\n%s", args2)
	}
	if !strings.Contains(args2, "follow-up check") {
		t.Fatalf("turn 2 missing follow-up prompt:\n%s", args2)
	}
	if strings.Contains(args2, "ARK SESSION (added by ARK") {
		t.Fatalf("resumed OpenCode turn duplicated ARK SESSION preamble:\n%s", args2)
	}
	env2, err := os.ReadFile(filepath.Join(recordDir, "turn2.env"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(env2), "ARK_WAKE=ark") {
		t.Fatalf("turn 2 missing ARK_WAKE=ark: %q", string(env2))
	}
}
