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

type harnessFixture struct {
	name            string
	platform        string
	replyText       string
	toolName        string
	truncatedTool   string
	stdoutTurn      func(tag, t0 string) []*pyjson.Object
	stderrNoise     func(t0 string) []*pyjson.Object
	truncatedStdout func(tag, t0 string) []*pyjson.Object
}

func allSixHarnesses() []harnessFixture {
	return []harnessFixture{
		{
			name:          "claude",
			platform:      "claude",
			replyText:     "Claude reply",
			toolName:      "Bash",
			truncatedTool: "Read",
			stdoutTurn: func(tag, t0 string) []*pyjson.Object {
				sid := "claude-sess-" + tag
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"system","subtype":"init","session_id":"`+sid+`","uuid":"u1-`+tag+`"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"control_response","subtype":"success","response":{"request_id":"req-`+tag+`"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"assistant","session_id":"`+sid+`","uuid":"u2-`+tag+`","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_`+tag+`","name":"Bash","input":{"command":"echo ok"}}]}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"user","session_id":"`+sid+`","uuid":"u3-`+tag+`","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_`+tag+`","content":"ok"}]}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"assistant","session_id":"`+sid+`","uuid":"u4-`+tag+`","message":{"role":"assistant","content":[{"type":"text","text":"Claude reply `+tag+`."}]}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"result","session_id":"`+sid+`","uuid":"u5-`+tag+`","result":"Claude reply `+tag+`.","usage":{"input_tokens":50,"output_tokens":10}}`),
				}
			},
			stderrNoise: func(t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `[claude-code:unrecognized_model] custom-relay-model`),
				}
			},
			truncatedStdout: func(tag, t0 string) []*pyjson.Object {
				sid := "claude-sess-" + tag
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"assistant","session_id":"`+sid+`","uuid":"ut1-`+tag+`","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_tr_`+tag+`","name":"Read","input":{"file_path":"big.txt"}}]}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"user","session_id":"`+sid+`","uuid":"ut2-`+tag+`","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_tr_`+tag+`","content":"truncated payload`),
				}
			},
		},
		{
			name:          "codex",
			platform:      "codex",
			replyText:     "Codex reply",
			toolName:      "command",
			truncatedTool: "command",
			stdoutTurn: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"thread.started","thread_id":"01999999-aaaa-7bbb-cccc-`+tag+`"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"turn.started"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"item.started","item":{"id":"cmd_`+tag+`","type":"command_execution","command":"pwd","status":"in_progress"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"item.completed","item":{"id":"cmd_`+tag+`","type":"command_execution","command":"pwd","aggregated_output":"/work","exit_code":0,"status":"completed"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"item.completed","item":{"id":"msg_`+tag+`","type":"agent_message","text":"Codex reply `+tag+`."}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"turn.completed","usage":{"input_tokens":80,"output_tokens":20}}`),
				}
			},
			stderrNoise: func(t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `2026-12-08T10:00:00.123456Z  WARN codex_core::state: benign tracing line`),
					pyjson.NewObject("t", t0, "line", `Reading prompt from stdin...`),
				}
			},
			truncatedStdout: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"item.started","item":{"id":"cmdtr_`+tag+`","type":"command_execution","command":"cat big","status":"in_progress"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"item.completed","item":{"id":"cmdtr_`+tag+`","type":"command_execution","aggregated_output":"truncated`),
				}
			},
		},
		{
			name:          "antigravity",
			platform:      PlatformAntigravity,
			replyText:     "Agy reply",
			toolName:      "run_command",
			truncatedTool: "",
			stdoutTurn: func(tag, t0 string) []*pyjson.Object {
				conv := "11111111-2222-4333-8444-555555555555"
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"event":"init","conversation_id":"`+conv+`","init":{"cwd":"/work"}}`),
					pyjson.NewObject("t", t0, "line", `{"event":"warning","message":"pre-step warning"}`),
					pyjson.NewObject("t", t0, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":0,"state":"DONE","step_type":"user_input"}}`),
					pyjson.NewObject("t", t0, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":1,"state":"DONE","step_type":"tool","tool_name":"run_command","tool_info":{"name":"run_command","parameters":{"CommandLine":"ls"},"output":"ok"}}}`),
					pyjson.NewObject("t", t0, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":2,"state":"DONE","step_type":"agent_response","text_delta":"Agy reply `+tag+`."}}`),
					pyjson.NewObject("t", t0, "line", `{"event":"result","result":{"conversation_id":"`+conv+`","status":"SUCCESS","response":"Agy reply `+tag+`.","usage":{"input_tokens":70,"output_tokens":15,"total_tokens":85}}}`),
				}
			},
			stderrNoise: func(t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `AGY_ERROR: {"code":429,"message":"transient"}`),
					pyjson.NewObject("t", t0, "line", `Fetching available models...`),
				}
			},
			truncatedStdout: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"event":"step_update","step_update":{"step_index":9,"text_delta":"very long truncated`),
				}
			},
		},
		{
			name:          "gemini",
			platform:      "gemini",
			replyText:     "Gemini reply",
			toolName:      "read_file",
			truncatedTool: "read_file",
			stdoutTurn: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"init","session_id":"gem-`+tag+`","model":"gemini-2.5-pro"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"message","timestamp":"`+t0+`","role":"user","content":"echoed prompt"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"tool_use","tool_name":"read_file","tool_id":"g_`+tag+`","parameters":{"path":"a.go"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"tool_result","tool_id":"g_`+tag+`","status":"success","output":"package a"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"message","role":"assistant","content":"Gemini reply `+tag+`.","delta":true}`),
					pyjson.NewObject("t", t0, "line", `{"type":"result","status":"success","stats":{"input_tokens":60,"output_tokens":12,"total_tokens":72}}`),
				}
			},
			stderrNoise: func(t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `Loaded cached credentials.`),
					pyjson.NewObject("t", t0, "line", `YOLO mode is enabled. All tool calls will be automatically approved.`),
				}
			},
			truncatedStdout: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"tool_use","tool_name":"read_file","tool_id":"gtr_`+tag+`","parameters":{"path":"big.go"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"tool_result","tool_id":"gtr_`+tag+`","status":"success","output":"huge truncated`),
				}
			},
		},
		{
			name:          "dsh",
			platform:      "dsh",
			replyText:     "DSH reply",
			toolName:      "run_shell",
			truncatedTool: "run_shell",
			stdoutTurn: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"session","sessionId":"dsh-`+tag+`","cwd":"/work"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"status","phase":"turn_start","turn":1}`),
					pyjson.NewObject("t", t0, "line", `{"type":"tool_call","callId":"d_`+tag+`","tool":"run_shell","input":{"cmd":"echo hi"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"tool_result","callId":"d_`+tag+`","status":"completed","result":"hi"}`),
					pyjson.NewObject("t", t0, "line", `{"type":"status","phase":"step_end","step":1,"usage":{"inputTokens":40,"outputTokens":10,"totalTokens":50}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"text","text":"DSH reply `+tag+`."}`),
					pyjson.NewObject("t", t0, "line", `{"type":"final","sessionId":"dsh-`+tag+`","reason":{"kind":"completed"},"text":"DSH reply `+tag+`."}`),
				}
			},
			stderrNoise: func(t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `dsh: reasoning:`),
					pyjson.NewObject("t", t0, "line", `thinking step inside dsh`),
				}
			},
			truncatedStdout: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `{"type":"tool_call","callId":"dtr_`+tag+`","tool":"run_shell","input":{"cmd":"cat big"}}`),
					pyjson.NewObject("t", t0, "line", `{"type":"tool_result","callId":"dtr_`+tag+`","status":"completed","result":"huge truncated`),
				}
			},
		},
		{
			name:          "generic",
			platform:      "",
			replyText:     "Generic reply",
			toolName:      "custom_tool",
			truncatedTool: "",
			stdoutTurn: func(tag, t0 string) []*pyjson.Object {
				return []*pyjson.Object{
					pyjson.NewObject("t", t0, "line", `[[ark-event]] {"type":"tool_call","id":"gen_`+tag+`","name":"custom_tool","input":{"q":"x"}}`),
					pyjson.NewObject("t", t0, "line", `[[ark-event]] {"type":"tool_result","id":"gen_`+tag+`","name":"custom_tool","output":"done","status":"ok"}`),
					pyjson.NewObject("t", t0, "line", `[[ark-event]] {"type":"message","role":"assistant","text":"Generic reply `+tag+`."}`),
					pyjson.NewObject("t", t0, "line", `{"type":"result","usage":{"input_tokens":30,"output_tokens":5}}`),
				}
			},
			stderrNoise: func(t0 string) []*pyjson.Object {
				return nil
			},
			truncatedStdout: func(tag, t0 string) []*pyjson.Object {
				return nil
			},
		},
	}
}

func assertNoLeakedProtocolJSON(t *testing.T, tr *pyjson.Object) {
	t.Helper()
	assertNoRawEventJSONMessages(t, tr)
	for _, it := range objects(tr.Value("items")) {
		if it.Value("type") != "message" || it.Value("role") != "assistant" {
			continue
		}
		txt := strings.TrimSpace(strOr(it.Value("text")))
		for _, bad := range []string{
			`{"type":"control_response"`,
			`{"type":"item.`,
			`{"type":"thread.started"`,
			`{"type":"turn.`,
			`{"type":"error"`,
			`{"type":"result"`,
			`{"type":"message"`,
			`{"type":"tool_call"`,
			`{"type":"text"`,
			`{"event":"warning"`,
			`{"event":"result"`,
		} {
			if strings.Contains(txt, bad) {
				t.Fatalf("raw protocol JSON leaked into assistant message: %s", cutMarked(txt, 200))
			}
		}
	}
}

func TestMixedHarnessAllPairsMatrix(t *testing.T) {
	harnesses := allSixHarnesses()
	for _, a := range harnesses {
		for _, b := range harnesses {
			t.Run(a.name+"_to_"+b.name, func(t *testing.T) {
				t1 := "2026-12-08T12:00:01Z"
				t1Trunc := "2026-12-08T12:00:05Z"
				tSwitch := "2026-12-08T12:01:00Z"
				t2 := "2026-12-08T12:01:02Z"
				tSwitchBack := "2026-12-08T12:02:00Z"
				t3 := "2026-12-08T12:02:02Z"

				var stdout, stderr []*pyjson.Object
				stdout = append(stdout, a.stdoutTurn("t1", t1)...)
				stderr = append(stderr, a.stderrNoise(t1)...)
				stdout = append(stdout, a.truncatedStdout("t1", t1Trunc)...)
				stdout = append(stdout, pyjson.NewObject("t", tSwitch, "kind", "input", "line", "› Switch to "+b.name))
				stdout = append(stdout, b.stdoutTurn("t2", t2)...)
				stderr = append(stderr, b.stderrNoise(t2)...)
				stdout = append(stdout, pyjson.NewObject("t", tSwitchBack, "kind", "input", "line", "› Return to "+a.name))
				stdout = append(stdout, a.stdoutTurn("t3", t3)...)

				tr := BuildTranscript(TranscriptInput{
					SessionID: "s_nxn_" + a.name + "_" + b.name,
					Status:    "stopped",
					Platform:  b.platform,
					Prompt:    "Initial prompt",
					PromptAt:  "2026-12-08T12:00:00Z",
					Stdout:    stdout,
					Stderr:    stderr,
				})
				assertNoLeakedProtocolJSON(t, tr)

				var assistants []string
				var errors []string
				runningTools := 0
				foundToolA, foundToolB := false, false
				for _, it := range objects(tr.Value("items")) {
					switch it.Value("type") {
					case "message":
						if it.Value("role") == "assistant" {
							assistants = append(assistants, strings.TrimSpace(strOr(it.Value("text"))))
						}
					case "tool":
						name := strOr(it.Value("name"))
						if name == a.toolName {
							foundToolA = true
						}
						if name == b.toolName {
							foundToolB = true
						}
						if strOr(it.Value("status")) == "running" {
							runningTools++
						}
					case "error":
						errors = append(errors, strOr(it.Value("text")))
					}
				}
				joined := strings.Join(assistants, "\n")
				for _, want := range []string{a.replyText + " t1.", b.replyText + " t2.", a.replyText + " t3."} {
					if !strings.Contains(joined, want) {
						t.Fatalf("missing assistant reply %q in %v", want, assistants)
					}
				}
				if !foundToolA || !foundToolB {
					t.Fatalf("missing tools for %s->%s (foundA=%v foundB=%v)", a.name, b.name, foundToolA, foundToolB)
				}
				if runningTools != 0 {
					t.Fatalf("expected 0 running tools after truncated/normal turns, got %d", runningTools)
				}
				if len(errors) != 0 {
					t.Fatalf("stderr noise leaked into error cards for %s->%s: %v", a.name, b.name, errors)
				}
				usage := tr.Value("usage").(*pyjson.Object)
				if usage.Value("source") != "reported" || intOr(usage.Value("total_tokens"), 0) == 0 {
					t.Fatalf("expected reported usage > 0 for %s->%s, got %s", a.name, b.name, pyjson.Dumps(usage))
				}
			})
		}
	}
}

func TestMixedHarnessStdoutCollisionsS1ToS10(t *testing.T) {
	at := "2026-12-08T13:00:00Z"

	t.Run("S1_claude_and_generic_result_under_gemini", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", at, "line", `{"type":"tool_use","tool_name":"run_shell_command","tool_id":"g1","parameters":{"command":"sleep 10","is_background":true}}`),
			pyjson.NewObject("t", at, "line", `{"type":"result","usage":{"input_tokens":120,"output_tokens":30}}`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_s1", Status: "running", Platform: "gemini", Stdout: stdout})
		assertNoLeakedProtocolJSON(t, tr)
		usage := tr.Value("usage").(*pyjson.Object)
		if intOr(usage.Value("total_tokens"), 0) != 150 {
			t.Fatalf("Claude/generic result usage lost under gemini: %s", pyjson.Dumps(usage))
		}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "tool" && strOr(it.Value("id")) == "gemini-g1" {
				task := it.Value("task").(*pyjson.Object)
				if strOr(task.Value("status")) != "running" {
					t.Fatalf("non-Gemini result prematurely settled Gemini running task: %s", pyjson.Dumps(task))
				}
			}
		}
	})

	t.Run("S2_dsh_under_gemini", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"dsh-1","cwd":"/work"}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"c1","tool":"run_shell","input":{"cmd":"ls"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"c1","status":"completed","result":"ok"}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"c2","tool":"run_shell","input":{"cmd":"cat huge"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"c2","status":"completed","result":"truncated`),
			pyjson.NewObject("t", at, "line", `{"type":"error","message":"dsh fatal error"}`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_s2", Status: "stopped", Platform: "gemini", Stdout: stdout})
		assertNoLeakedProtocolJSON(t, tr)
		sawErr := false
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "tool" && strOr(it.Value("status")) != "ok" {
				t.Fatalf("DSH tool stuck under gemini: %s", pyjson.Dumps(it))
			}
			if it.Value("type") == "error" && strings.Contains(strOr(it.Value("text")), "dsh fatal error") {
				sawErr = true
			}
		}
		if !sawErr {
			t.Fatalf("DSH error was downgraded or dropped under gemini: %s", itemsJSON(tr))
		}
	})

	t.Run("S3_codex_and_generic_under_gemini", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", at, "line", `{"type":"message","role":"assistant","text":"generic text only"}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_use","id":"gen_u1","name":"search","input":{"q":"abc"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_result","tool_use_id":"gen_u1","content":"found"}`),
			pyjson.NewObject("t", at, "line", `{"type":"error","message":"generic hard failure"}`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_s3", Status: "stopped", Platform: "gemini", Stdout: stdout})
		assertNoLeakedProtocolJSON(t, tr)
		sawMsg, sawTool, sawErr := false, false, false
		for _, it := range objects(tr.Value("items")) {
			switch it.Value("type") {
			case "message":
				if strings.Contains(strOr(it.Value("text")), "generic text only") {
					sawMsg = true
				}
			case "tool":
				if strOr(it.Value("id")) == "gen_u1" && strOr(it.Value("status")) == "ok" {
					sawTool = true
				}
			case "error":
				if strings.Contains(strOr(it.Value("text")), "generic hard failure") {
					sawErr = true
				}
			}
		}
		if !sawMsg || !sawTool || !sawErr {
			t.Fatalf("S3 failed (msg=%v tool=%v err=%v): %s", sawMsg, sawTool, sawErr, itemsJSON(tr))
		}
	})

	t.Run("S4_gemini_codex_generic_under_dsh", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", at, "line", `{"type":"error","severity":"warning","message":"gemini mild warning"}`),
			pyjson.NewObject("t", at, "line", `{"type":"error","will_retry":true,"message":"Reconnecting... 1/5"}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_use","tool_name":"read_file","tool_id":"gt1","parameters":{"path":"big"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_result","tool_id":"gt1","status":"success","output":"truncated`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_call","id":"gen_c1","name":"lookup","input":{"k":"v"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_result","id":"gen_c1","output":"val"}`),
			pyjson.NewObject("t", at, "line", `{"type":"thinking","content":"generic thought content"}`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_s4", Status: "stopped", Platform: "dsh", Stdout: stdout})
		assertNoLeakedProtocolJSON(t, tr)
		sawGemTool, sawGenTool, sawReason := false, false, false
		for _, it := range objects(tr.Value("items")) {
			switch it.Value("type") {
			case "error":
				t.Fatalf("warning/retry upgraded to error under dsh: %s", pyjson.Dumps(it))
			case "tool":
				if strOr(it.Value("id")) == "gemini-gt1" && strOr(it.Value("status")) == "ok" {
					sawGemTool = true
				}
				if strOr(it.Value("id")) == "gen_c1" && strOr(it.Value("status")) == "ok" {
					sawGenTool = true
				}
			case "notice":
				if it.Value("level") == "reasoning" && strings.Contains(strOr(it.Value("text")), "generic thought content") {
					sawReason = true
				}
			}
		}
		if !sawGemTool || !sawGenTool || !sawReason {
			t.Fatalf("S4 failed (gem=%v gen=%v reason=%v): %s", sawGemTool, sawGenTool, sawReason, itemsJSON(tr))
		}
	})

	t.Run("S6_S7_S8_S9_S10_cross_platform_edge_events", func(t *testing.T) {
		stdout := []*pyjson.Object{
			// S6: Codex retry warning without codexMode
			pyjson.NewObject("t", at, "line", `{"type":"error","will_retry":true,"message":"Reconnecting... 2/5"}`),
			// S7: Claude bare control_response without uuid/session_id
			pyjson.NewObject("t", at, "line", `{"type":"control_response","subtype":"success","response":{"ok":true}}`),
			// S8: Windowed Gemini echoed user message (with timestamp) and error result without stats
			pyjson.NewObject("t", at, "line", `{"type":"message","timestamp":"`+at+`","role":"user","content":"echoed gemini prompt"}`),
			pyjson.NewObject("t", at, "line", `{"type":"result","status":"error","error":{"type":"QuotaError","message":"gemini quota exceeded"}}`),
			// S9: Windowed DSH text/truncated/final without prior session
			pyjson.NewObject("t", at, "line", `{"type":"text","truncated":true}`),
			pyjson.NewObject("t", at, "line", `{"type":"final","reason":{"kind":"completed"},"text":"dsh final answer"}`),
			// S10: Antigravity warning after init before step_update + non-agy result with type field
			pyjson.NewObject("t", at, "line", `{"event":"init","conversation_id":"22222222-3333-4444-8555-666666666666","init":{}}`),
			pyjson.NewObject("t", at, "line", `{"event":"warning","message":"agy pre-step warning"}`),
		}
		for _, plat := range []string{"claude", "codex", PlatformAntigravity, "gemini", "dsh", ""} {
			tr := BuildTranscript(TranscriptInput{SessionID: "s_s6_10_" + plat, Status: "stopped", Platform: plat, Stdout: stdout})
			assertNoLeakedProtocolJSON(t, tr)
			sawQuotaErr, sawDSHFinal := false, false
			for _, it := range objects(tr.Value("items")) {
				if it.Value("type") == "message" && it.Value("role") == "user" && strings.Contains(strOr(it.Value("text")), "echoed gemini prompt") {
					t.Fatalf("platform=%s S8 echoed Gemini user prompt leaked", plat)
				}
				if it.Value("type") == "error" {
					txt := strOr(it.Value("text"))
					if strings.Contains(txt, "Reconnecting") {
						t.Fatalf("platform=%s S6 Codex retry became error card", plat)
					}
					if strings.Contains(txt, "gemini quota exceeded") {
						sawQuotaErr = true
					}
				}
				if it.Value("type") == "message" && it.Value("role") == "assistant" && strings.Contains(strOr(it.Value("text")), "dsh final answer") {
					sawDSHFinal = true
				}
			}
			if !sawQuotaErr || !sawDSHFinal {
				t.Fatalf("platform=%s missing expected items (quota=%v dshFinal=%v): %s", plat, sawQuotaErr, sawDSHFinal, itemsJSON(tr))
			}
		}
	})
}

func TestMixedHarnessStderrAndTurnResetE1ToE7(t *testing.T) {
	t1 := "2026-12-08T14:00:01Z"
	t2 := "2026-12-08T14:01:00Z"
	t3 := "2026-12-08T14:01:02Z"

	t.Run("E1_to_E5_universal_noise_and_dsh_dedup", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", t1, "line", `{"type":"session","sessionId":"dsh-e5","cwd":"/work"}`),
			pyjson.NewObject("t", t1, "line", `{"type":"error","message":"dsh duplicate boom"}`),
		}
		stderr := []*pyjson.Object{
			pyjson.NewObject("t", t1, "line", `2026-11-30T11:41:40.000Z  WARN codex_core::foo: trace`),
			pyjson.NewObject("t", t1, "line", `Reading prompt from stdin...`),
			pyjson.NewObject("t", t1, "line", `[claude-code:unrecognized_model] custom-model`),
			pyjson.NewObject("t", t1, "line", `AGY_ERROR: {"code":500}`),
			pyjson.NewObject("t", t1, "line", `Waiting for authentication in browser...`),
			pyjson.NewObject("t", t1, "line", `Loaded cached credentials.`),
			pyjson.NewObject("t", t1, "line", `YOLO mode is enabled.`),
			pyjson.NewObject("t", t1, "line", `dsh: dsh duplicate boom`),
			pyjson.NewObject("t", t1, "line", `dsh: reasoning:`),
			pyjson.NewObject("t", t1, "line", `internal dsh thought`),
		}
		for _, plat := range []string{"claude", "codex", PlatformAntigravity, "gemini", "dsh", ""} {
			tr := BuildTranscript(TranscriptInput{SessionID: "s_e1_5_" + plat, Status: "stopped", Platform: plat, Stdout: stdout, Stderr: stderr})
			errCount := 0
			sawReason := false
			for _, it := range objects(tr.Value("items")) {
				if it.Value("type") == "error" {
					errCount++
					if strOr(it.Value("text")) != "dsh duplicate boom" {
						t.Fatalf("platform=%s unexpected stderr error: %s", plat, pyjson.Dumps(it))
					}
				}
				if it.Value("type") == "notice" && it.Value("level") == "reasoning" && strings.Contains(strOr(it.Value("text")), "internal dsh thought") {
					sawReason = true
				}
			}
			if errCount != 1 || !sawReason {
				t.Fatalf("platform=%s expected 1 deduped error and reasoning notice, got errCount=%d sawReason=%v", plat, errCount, sawReason)
			}
		}
	})

	t.Run("E6_codex_done_reset_across_input_boundary", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", t2, "kind", "input", "line", "› Second turn"),
		}
		stderr := []*pyjson.Object{
			pyjson.NewObject("t", t1, "line", `OpenAI Codex v0.1.0`),
			pyjson.NewObject("t", t1, "line", `tokens used`),
			pyjson.NewObject("t", t1, "line", `1,234`),
			pyjson.NewObject("t", t3, "line", `Error: fatal codex crash on turn 2`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_e6", Status: "errored", Platform: "codex", Stdout: stdout, Stderr: stderr})
		sawErr := false
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "error" && strings.Contains(strOr(it.Value("text")), "fatal codex crash on turn 2") {
				sawErr = true
			}
		}
		if !sawErr {
			t.Fatalf("E6 failed: turn 2 Codex error was swallowed by stale codexDone: %s", itemsJSON(tr))
		}
	})

	t.Run("E7_turn_harness_stderr_dispatch_after_switch", func(t *testing.T) {
		// Turn 1 is Claude (emits real stderr error), Turn 2 switches to Codex/Gemini/Antigravity.
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", t1, "line", `{"type":"system","subtype":"init","session_id":"cl-e7","uuid":"u1"}`),
			pyjson.NewObject("t", t2, "kind", "input", "line", "› Switch engine"),
		}
		stderr := []*pyjson.Object{
			pyjson.NewObject("t", "2026-12-08T14:00:02Z", "line", `API authentication failed cleanly`),
		}
		for _, target := range []string{"codex", "gemini", PlatformAntigravity} {
			tr := BuildTranscript(TranscriptInput{SessionID: "s_e7_" + target, Status: "stopped", Platform: target, Stdout: stdout, Stderr: stderr})
			sawErr := false
			for _, it := range objects(tr.Value("items")) {
				if it.Value("type") == "error" && strings.Contains(strOr(it.Value("text")), "API authentication failed cleanly") {
					sawErr = true
				}
			}
			if !sawErr {
				t.Fatalf("E7 failed for target=%s: Claude turn stderr error was downgraded/dropped: %s", target, itemsJSON(tr))
			}
		}
	})
}

func TestMixedHarnessFinalizeAndSubagentsF1ToF5(t *testing.T) {
	t1 := "2026-12-08T15:00:01Z"
	t2 := "2026-12-08T15:01:00Z"
	t3 := "2026-12-08T15:01:02Z"

	t.Run("F1_F2_F3_scoped_settlement_preserves_active_new_harness_tasks", func(t *testing.T) {
		conv := "33333333-4444-4555-8666-777777777777"
		childConv := "44444444-5555-4666-8777-888888888888"
		codexThread := "01999999-bbbb-7ccc-dddd-eeeeeeeeeeee"
		stdout := []*pyjson.Object{
			// Historical Codex turn with running sub-agent & bg command
			pyjson.NewObject("t", t1, "line", `{"type":"thread.started","thread_id":"01999999-aaaa-7bbb-cccc-111111111111"}`),
			pyjson.NewObject("t", t1, "line", `{"type":"item.started","item":{"id":"bg_1","type":"command_execution","command":"sleep 99","status":"in_progress"}}`),
			pyjson.NewObject("t", t1, "line", `{"type":"item.completed","item":{"id":"sp_1","type":"collab_tool_call","tool":"spawn_agent","receiver_thread_ids":["`+codexThread+`"],"agents_states":{"`+codexThread+`":{"status":"running"}}}}`),
			// Historical Antigravity turn with running sub-agent
			pyjson.NewObject("t", t1, "kind", "input", "line", "› Switch to agy"),
			pyjson.NewObject("t", t1, "line", `{"event":"init","conversation_id":"`+conv+`","init":{}}`),
			pyjson.NewObject("t", t1, "line", `{"event":"step_update","step_update":{"conversation_id":"`+conv+`","step_index":1,"state":"ACTIVE","step_type":"subagent","tool_name":"invoke_subagent","tool_info":{"name":"invoke_subagent","parameters":{"Role":"Researcher","conversation_id":"`+childConv+`"}}}}`),
			// Historical Gemini turn with running background command (interrupted before result)
			pyjson.NewObject("t", t1, "kind", "input", "line", "› Switch to gemini"),
			pyjson.NewObject("t", t1, "line", `{"type":"init","session_id":"gem-f3","model":"gemini-2.5-pro"}`),
			pyjson.NewObject("t", t1, "line", `{"type":"tool_use","tool_name":"run_shell_command","tool_id":"gbg1","parameters":{"command":"sleep 99","is_background":true}}`),
			// Active Claude turn with its own running background sub-agent
			pyjson.NewObject("t", t2, "kind", "input", "line", "› Switch to claude"),
			pyjson.NewObject("t", t3, "line", `{"type":"system","subtype":"init","session_id":"cl-f","uuid":"uf1"}`),
			pyjson.NewObject("t", t3, "line", `{"type":"assistant","session_id":"cl-f","uuid":"uf2","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_active_claude","name":"Agent","input":{"description":"Live claude agent","run_in_background":true}}]}}`),
			pyjson.NewObject("t", t3, "line", `{"type":"system","subtype":"task_started","session_id":"cl-f","uuid":"uf3","task_id":"task_claude_live","tool_use_id":"toolu_active_claude","task_type":"local_agent","description":"Live claude agent"}`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_f123", Status: "running", Platform: "claude", Stdout: stdout})

		statuses := map[string]string{}
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") != "tool" {
				continue
			}
			task, _ := it.Value("task").(*pyjson.Object)
			if task != nil {
				statuses[strOr(it.Value("id"))] = strOr(task.Value("status"))
			}
		}
		if statuses["codex-sp_1"] != "stopped" {
			t.Fatalf("F1: historical Codex sub-agent not settled: %v", statuses)
		}
		if statuses["gemini-gbg1"] != "stopped" {
			t.Fatalf("F3: historical Gemini task not settled: %v", statuses)
		}
		foundAgyStopped := false
		for id, st := range statuses {
			if strings.HasPrefix(id, "agy-") {
				if st != "stopped" {
					t.Fatalf("F2: historical Antigravity task %s not settled: %v", id, statuses)
				}
				foundAgyStopped = true
			}
		}
		if !foundAgyStopped {
			t.Fatalf("F2: missing Antigravity task in %v", statuses)
		}
		if statuses["toolu_active_claude"] != "running" {
			t.Fatalf("F1/F2/F3 regression: active Claude task was wrongly settled: %v", statuses)
		}
	})

	t.Run("F4_cross_turn_open_message_reset", func(t *testing.T) {
		stdout := []*pyjson.Object{
			pyjson.NewObject("t", t1, "line", `{"type":"init","session_id":"gem-f4","model":"gemini-2.5-pro"}`),
			pyjson.NewObject("t", t1, "line", `{"type":"message","role":"assistant","content":"Turn 1 Gemini","delta":true}`),
			pyjson.NewObject("t", t2, "kind", "input", "line", "› Turn 2"),
			pyjson.NewObject("t", t3, "line", `{"type":"message","role":"assistant","content":"Turn 2 Gemini","delta":true}`),
		}
		tr := BuildTranscript(TranscriptInput{SessionID: "s_f4", Status: "stopped", Platform: "gemini", Stdout: stdout})
		var assistants []string
		for _, it := range objects(tr.Value("items")) {
			if it.Value("type") == "message" && it.Value("role") == "assistant" {
				assistants = append(assistants, strings.TrimSpace(strOr(it.Value("text"))))
			}
		}
		if len(assistants) != 2 || assistants[0] != "Turn 1 Gemini" || assistants[1] != "Turn 2 Gemini" {
			t.Fatalf("F4 failed: cross-turn Gemini messages merged: %v", assistants)
		}
	})

	t.Run("F5_historical_antigravity_and_codex_subagent_tabs_under_claude", func(t *testing.T) {
		childConv := "55555555-6666-4777-8888-999999999999"
		codexThread := "01999999-cccc-7ddd-eeee-ffffffffffff"

		// Guard checks on antigravityChildRef & codexChildThread across platforms.
		agyCall := pyjson.NewObject("id", "agy-parent-1", "name", "invoke_subagent",
			"input", pyjson.NewObject("conversation_id", childConv, "Role", "Auditor"),
			"task", pyjson.NewObject("id", childConv, "type", "agent", "status", "completed"))
		if ref, ok := antigravityChildRef("claude", agyCall); !ok || ref.convID != childConv {
			t.Fatalf("F5: antigravityChildRef rejected historical agy call under claude: ok=%v ref=%+v", ok, ref)
		}
		claudeCall := pyjson.NewObject("id", "toolu_123", "name", "Agent",
			"input", pyjson.NewObject("description", "Claude sub"),
			"task", pyjson.NewObject("id", "task_1", "type", "agent", "status", "completed"))
		if _, ok := antigravityChildRef("claude", claudeCall); ok {
			t.Fatalf("F5: antigravityChildRef hijacked Claude Agent call")
		}
		codexCall := pyjson.NewObject("id", "codex-sp1", "name", "spawn_agent",
			"input", pyjson.NewObject("message", "inspect"),
			"task", pyjson.NewObject("id", codexThread, "type", "agent", "subagent_type", "Codex sub-agent", "status", "completed"))
		if _, ok := antigravityChildRef("claude", codexCall); ok {
			t.Fatalf("F5: antigravityChildRef hijacked Codex spawn_agent call")
		}
		if got := codexChildThread("claude", codexCall); got != codexThread {
			t.Fatalf("F5: codexChildThread rejected historical Codex call under claude: got %q", got)
		}

		// End-to-end Manager.AgentTranscript opens historical Antigravity child after switching to Claude.
		home := t.TempDir()
		t.Setenv("HOME", home)
		childDir := filepath.Join(home, ".gemini", "antigravity-cli", "brain", childConv, ".system_generated", "logs")
		if err := os.MkdirAll(childDir, 0o755); err != nil {
			t.Fatal(err)
		}
		childLog := filepath.Join(childDir, "transcript.jsonl")
		if err := os.WriteFile(childLog, []byte(
			`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","created_at":"2026-12-08T15:00:01Z","content":"Audit parser"}`+"\n"+
				`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-12-08T15:00:02Z","content":"Historical Antigravity subagent report."}`+"\n",
		), 0o644); err != nil {
			t.Fatal(err)
		}

		sessDir := t.TempDir()
		parentConv := "66666666-7777-4888-8999-aaaaaaaaaaaa"
		appendLog(t, sessDir, []*pyjson.Object{
			pyjson.NewObject("t", t1, "line", `{"event":"init","conversation_id":"`+parentConv+`","init":{}}`),
			pyjson.NewObject("t", t1, "line", `{"event":"step_update","step_update":{"conversation_id":"`+parentConv+`","step_index":1,"state":"DONE","step_type":"subagent","tool_name":"invoke_subagent","tool_info":{"name":"invoke_subagent","parameters":{"Role":"Auditor","conversation_id":"`+childConv+`","log_uri":"file://`+childLog+`"},"output":"done"}}}`),
			pyjson.NewObject("t", t2, "kind", "input", "line", "› Switched to Claude"),
			pyjson.NewObject("t", t3, "line", `{"type":"system","subtype":"init","session_id":"cl-f5","uuid":"uf5"}`),
		})
		s := &Session{
			ID:     "s_20261208150000abcdef",
			Folder: sessDir,
			Meta: pyjson.NewObject(
				"id", "s_20261208150000abcdef",
				"status", "stopped",
				"platform", "claude",
				"native_session_id", "cl-f5",
			),
		}
		m := &Manager{sessions: map[string]*Session{s.ID: s}}

		// Verify antigravityProcessAlive returns false when platform != antigravity.
		if alive, _ := m.antigravityProcessAlive(s); alive {
			t.Fatalf("F2: antigravityProcessAlive returned true under claude")
		}

		agentID := agyToolKey(parentConv, 1)
		subTr, err := m.AgentTranscript(s.ID, agentID, TranscriptOptions{})
		if err != nil {
			t.Fatalf("F5: AgentTranscript failed for historical Antigravity subagent under claude: %v", err)
		}
		foundChildText := false
		for _, it := range objects(subTr.Value("items")) {
			if strings.Contains(strOr(it.Value("text")), "Historical Antigravity subagent report.") {
				foundChildText = true
			}
		}
		if !foundChildText {
			t.Fatalf("F5: historical Antigravity child transcript missing content: %s", itemsJSON(subTr))
		}
	})
}
