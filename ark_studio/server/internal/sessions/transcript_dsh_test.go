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

func TestDSHTranscriptJSONStream(t *testing.T) {
	at := "2026-12-06T03:00:00Z"
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"turn_start","turn":1}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_start","turn":1,"step":1}`),
		pyjson.NewObject("t", at, "line", `{"type":"thinking","text":"Let me inspect main.go first."}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"call_1","tool":"read_file","input":{"path":"main.go"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"call_1","status":"completed","result":"package main\nfunc main() {}"}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","turn":1,"step":1,"usage":{"inputTokens":200,"outputTokens":50,"totalTokens":250,"cacheReadTokens":80,"reasoningTokens":15}}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_start","turn":1,"step":2}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"call_2","tool":"run_shell","input":{"cmd":"rm -rf /"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","callId":"call_2","status":"error","result":"","error":{"name":"PolicyError","code":"AUTO_REVIEW_DENIED","reason":"destructive command blocked"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"All checks complete."}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","turn":1,"step":2,"usage":{"inputTokens":300,"outputTokens":40,"totalTokens":340,"cacheReadTokens":120}}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"turn_end","turn":1,"reason":{"kind":"completed"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"completed"},"text":"All checks complete."}`),
	}

	got := BuildTranscript(TranscriptInput{
		SessionID: "s_dsh_1",
		Status:    "stopped",
		Platform:  "dsh",
		Prompt:    "Check main.go",
		PromptAt:  at,
		Stdout:    stdout,
	})
	items := objects(got.Value("items"))
	var kinds []string
	for _, it := range items {
		kinds = append(kinds, strOr(it.Value("type"))+":"+strOr(or(it.Value("level"), or(it.Value("role"), it.Value("name")))))
	}
	want := "message:user notice:reasoning tool:read_file tool:run_shell message:assistant"
	if strings.Join(kinds, " ") != want {
		t.Fatalf("items:\n got  %s\n want %s", strings.Join(kinds, " "), want)
	}

	// Verify no duplicate assistant text from `text` + `final`.
	assistants := 0
	for _, it := range items {
		if it.Value("type") == "message" && it.Value("role") == "assistant" {
			assistants++
			if strOr(it.Value("text")) != "All checks complete." {
				t.Errorf("assistant text = %q", strOr(it.Value("text")))
			}
		}
	}
	if assistants != 1 {
		t.Fatalf("assistant messages = %d, want 1", assistants)
	}

	// Verify tool pairing & structured tool_result.error rendering.
	tools := byType(items, "tool")
	if len(tools) != 2 {
		t.Fatalf("tools = %d, want 2", len(tools))
	}
	if tools[0].Value("id") != "dsh-call_1" || tools[0].Value("status") != "ok" || !strings.Contains(strOr(tools[0].Value("output")), "package main") {
		t.Errorf("tool 0 = %s", pyjson.Dumps(tools[0]))
	}
	if tools[1].Value("id") != "dsh-call_2" || tools[1].Value("status") != "error" ||
		!strings.Contains(strOr(tools[1].Value("output")), "AUTO_REVIEW_DENIED: destructive command blocked") {
		t.Errorf("tool 1 = %s", pyjson.Dumps(tools[1]))
	}

	// Verify summed usage across steps.
	usage := got.Value("usage").(*pyjson.Object)
	if usage.Value("source") != "reported" ||
		usage.Value("input_tokens") != int64(500) ||
		usage.Value("output_tokens") != int64(90) ||
		usage.Value("total_tokens") != int64(590) ||
		usage.Value("cache_read_input_tokens") != int64(200) ||
		usage.Value("reasoning_tokens") != int64(15) {
		t.Fatalf("usage = %s", pyjson.Dumps(usage))
	}
}

func TestDSHTranscriptTruncatedTextAndMinimalFinal(t *testing.T) {
	at := "2026-12-06T03:00:00Z"

	// 1. Truncated `text` event replaced in-place by lossless `final.text` (no duplicate).
	stdoutTrunc := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"Hello wor","truncated":true}`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"completed"},"text":"Hello world, full lossless answer!"}`),
	}
	gotTrunc := BuildTranscript(TranscriptInput{SessionID: "s_dsh_t", Status: "stopped", Platform: "dsh", Stdout: stdoutTrunc})
	itemsTrunc := objects(gotTrunc.Value("items"))
	if len(itemsTrunc) != 1 || strOr(itemsTrunc[0].Value("text")) != "Hello world, full lossless answer!" {
		t.Fatalf("truncated replacement items = %s", pyjson.Dumps(gotTrunc.Value("items")))
	}

	// 2. Minimal stream with only `session` + `final` still displays `final.text`.
	stdoutMin := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":"end_turn","text":"Done 1"}`),
	}
	gotMin := BuildTranscript(TranscriptInput{SessionID: "s_dsh_m", Status: "stopped", Platform: "dsh", Stdout: stdoutMin})
	itemsMin := objects(gotMin.Value("items"))
	if len(itemsMin) != 1 || strOr(itemsMin[0].Value("text")) != "Done 1" {
		t.Fatalf("minimal final items = %s", pyjson.Dumps(gotMin.Value("items")))
	}
}

func TestDSHTranscriptErrorDeduplicationAndFailedFinal(t *testing.T) {
	at := "2026-12-06T03:00:00Z"

	// Direct-driver error on stdout + matching `dsh:` line on stderr + meta Error -> shown once.
	gotErr := BuildTranscript(TranscriptInput{
		SessionID: "s_dsh_e",
		Status:    "errored",
		Platform:  "dsh",
		Stdout:    []*pyjson.Object{pyjson.NewObject("t", at, "line", `{"type":"error","message":"session \"x\" does not exist"}`)},
		Stderr:    []*pyjson.Object{pyjson.NewObject("t", at, "line", `dsh: session "x" does not exist`)},
		Error:     `session "x" does not exist`,
	})
	errs := byType(objects(gotErr.Value("items")), "error")
	if len(errs) != 1 || strOr(errs[0].Value("text")) != `session "x" does not exist` {
		t.Fatalf("direct error items = %s", pyjson.Dumps(gotErr.Value("items")))
	}

	// Failed `final.reason` + matching `dsh: CODE: msg` stderr -> shown once.
	gotFinalErr := BuildTranscript(TranscriptInput{
		SessionID: "s_dsh_fe",
		Status:    "errored",
		Platform:  "dsh",
		Stdout: []*pyjson.Object{
			pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234"}`),
			pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"error","error":{"code":"AUTH_ERROR","message":"invalid key"}},"text":""}`),
		},
		Stderr: []*pyjson.Object{pyjson.NewObject("t", at, "line", `dsh: AUTH_ERROR: invalid key`)},
		Error:  "AUTH_ERROR: invalid key",
	})
	errs2 := byType(objects(gotFinalErr.Value("items")), "error")
	if len(errs2) != 1 || strOr(errs2[0].Value("text")) != "AUTH_ERROR: invalid key" {
		t.Fatalf("final error items = %s", pyjson.Dumps(gotFinalErr.Value("items")))
	}
}

func TestDSHTranscriptLegacyPlainTextPreserved(t *testing.T) {
	got := BuildTranscript(TranscriptInput{
		SessionID: "s_dsh_legacy",
		Status:    "stopped",
		Platform:  "dsh",
		Stdout: []*pyjson.Object{
			pyjson.NewObject("t", "2026-01-02T03:04:04Z", "line", "Plain final answer"),
		},
		Stderr: []*pyjson.Object{
			pyjson.NewObject("t", "2026-01-02T03:04:00Z", "line", "dsh: reasoning:"),
			pyjson.NewObject("t", "2026-01-02T03:04:01Z", "line", "first thought"),
			pyjson.NewObject("t", "2026-01-02T03:04:02Z", "line", "dsh: tool: run"),
		},
	})
	items := objects(got.Value("items"))
	if len(items) != 3 {
		t.Fatalf("legacy items = %s", pyjson.Dumps(got.Value("items")))
	}
	if items[0].Value("type") != "notice" || items[0].Value("level") != "reasoning" || strOr(items[0].Value("text")) != "first thought" {
		t.Errorf("item 0 = %s", pyjson.Dumps(items[0]))
	}
	if items[1].Value("type") != "error" || strOr(items[1].Value("text")) != "dsh: tool: run" {
		t.Errorf("item 1 = %s", pyjson.Dumps(items[1]))
	}
	if items[2].Value("type") != "message" || items[2].Value("role") != "assistant" || strOr(items[2].Value("text")) != "Plain final answer" {
		t.Errorf("item 2 = %s", pyjson.Dumps(items[2]))
	}
}

func TestDSHLastAssistantTextWaitingDetection(t *testing.T) {
	dir := t.TempDir()
	line := pyjson.NewObject("t", "2026-12-06T03:00:00Z", "line",
		`{"type":"final","sessionId":"session-dsh-1","reason":{"kind":"completed"},"text":"Waiting on you: should I deploy to staging?"}`)
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), append(pyjson.Dumps(line), '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
	text := lastAssistantText(&Session{Folder: dir})
	if w := WaitingOn(text); w == nil || len(w.Questions) == 0 {
		t.Fatalf("expected WaitingOn to detect question in DSH final.text, got text=%q waiting=%+v", text, w)
	}
}

func TestDSHTranscriptTruncatedBoundJSONLine(t *testing.T) {
	at := "2026-12-06T03:00:00Z"

	// (a1) boundJsonLine-downgraded text/tool_call/tool_result must not leak raw JSON.
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","truncated":true}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","truncated":true}`),
		// Normal tool_call whose huge tool_result was downgraded to {"type":"tool_result","truncated":true}.
		pyjson.NewObject("t", at, "line", `{"type":"tool_call","callId":"call_big","tool":"run_shell","input":{"cmd":"cat huge.log"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"tool_result","truncated":true}`),
		// Huge text event downgraded to {"type":"text","truncated":true}, with no final yet (in-flight).
		pyjson.NewObject("t", at, "line", `{"type":"text","truncated":true}`),
	}
	got := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bound", Status: "running", Platform: "dsh", Stdout: stdout})
	items := objects(got.Value("items"))
	for _, it := range items {
		for _, field := range []string{"text", "output", "input"} {
			if s := strOr(it.Value(field)); strings.Contains(s, `"truncated"`) || strings.Contains(s, `{"type":`) {
				t.Fatalf("raw JSON leaked into item %s: %s", field, pyjson.Dumps(it))
			}
		}
	}
	tools := byType(items, "tool")
	if len(tools) != 1 || tools[0].Value("id") != "dsh-call_big" || tools[0].Value("status") != "ok" ||
		!strings.Contains(strOr(tools[0].Value("output")), "output too long") {
		t.Fatalf("expected running tool settled by truncated tool_result, got tools = %s", pyjson.Dumps(tools))
	}
	var assistants []string
	for _, it := range items {
		if it.Value("type") == "message" && it.Value("role") == "assistant" {
			assistants = append(assistants, strOr(it.Value("text")))
		}
	}
	if len(assistants) != 1 || !strings.Contains(assistants[0], "output too long") {
		t.Fatalf("expected placeholder assistant message for truncated text, got %q", assistants)
	}

	// (a2) When lossless `final.text` follows `{"type":"text","truncated":true}`, it replaces the placeholder in place.
	stdoutWithFinal := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","truncated":true}`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"completed"},"text":"Complete lossless final response."}`),
	}
	gotFinal := BuildTranscript(TranscriptInput{SessionID: "s_dsh_bound_final", Status: "stopped", Platform: "dsh", Stdout: stdoutWithFinal})
	itemsFinal := objects(gotFinal.Value("items"))
	if len(itemsFinal) != 1 || strOr(itemsFinal[0].Value("text")) != "Complete lossless final response." {
		t.Fatalf("expected final.text to replace truncated text placeholder in place, got %s", pyjson.Dumps(itemsFinal))
	}
}

func TestDSHTranscriptBrokenOver64KiBLines(t *testing.T) {
	at := "2026-12-06T03:00:00Z"
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","usage":{"inputTokens":100`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"Visible reply."}`),
		pyjson.NewObject("t", at, "line", `{"type":"error","message":"truncated error payload without closing quote`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"completed"},"text":"very long truncated final...`),
	}
	got := BuildTranscript(TranscriptInput{SessionID: "s_dsh_broken", Status: "stopped", Platform: "dsh", Stdout: stdout})
	items := objects(got.Value("items"))
	if len(items) != 1 || items[0].Value("type") != "message" || strOr(items[0].Value("text")) != "Visible reply." {
		t.Fatalf("broken >64 KiB DSH lines leaked into transcript: %s", pyjson.Dumps(items))
	}
}

func TestDSHTranscriptMultiStepTextSeparationAndFinalDedup(t *testing.T) {
	at := "2026-12-06T03:00:00Z"

	// Consecutive steps with `text` blocks (no tools in between) must become separate
	// assistant messages on `step_start`, while `final.text` matching the last step is still deduplicated.
	stdout := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"turn_start","turn":1}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_start","turn":1,"step":1}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"First step summary."}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","turn":1,"step":1,"usage":{"inputTokens":100,"outputTokens":20,"totalTokens":120}}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_start","turn":1,"step":2}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"Second step answer."}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","turn":1,"step":2,"usage":{"inputTokens":150,"outputTokens":25,"totalTokens":175}}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"turn_end","turn":1,"reason":{"kind":"completed"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"completed"},"text":"Second step answer."}`),
	}
	got := BuildTranscript(TranscriptInput{SessionID: "s_dsh_steps", Status: "stopped", Platform: "dsh", Stdout: stdout})
	items := objects(got.Value("items"))
	var texts []string
	for _, it := range items {
		if it.Value("type") == "message" && it.Value("role") == "assistant" {
			texts = append(texts, strOr(it.Value("text")))
		}
	}
	if len(texts) != 2 || texts[0] != "First step summary." || texts[1] != "Second step answer." {
		t.Fatalf("multi-step assistant messages = %q, want [\"First step summary.\" \"Second step answer.\"]", texts)
	}

	// Truncated text in the final step followed by step_end + turn_end must still be replaced in place by final.text.
	stdoutTrunc := []*pyjson.Object{
		pyjson.NewObject("t", at, "line", `{"type":"session","sessionId":"session-01abc234","cwd":"/work"}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"turn_start","turn":1}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_start","turn":1,"step":1}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"Step 1 intro."}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","turn":1,"step":1,"usage":{"inputTokens":50,"outputTokens":10,"totalTokens":60}}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_start","turn":1,"step":2}`),
		pyjson.NewObject("t", at, "line", `{"type":"text","text":"Long ans","truncated":true}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"step_end","turn":1,"step":2,"usage":{"inputTokens":60,"outputTokens":20,"totalTokens":80}}`),
		pyjson.NewObject("t", at, "line", `{"type":"status","phase":"turn_end","turn":1,"reason":{"kind":"completed"}}`),
		pyjson.NewObject("t", at, "line", `{"type":"final","sessionId":"session-01abc234","reason":{"kind":"completed"},"text":"Long answer with full lossless body."}`),
	}
	gotTrunc := BuildTranscript(TranscriptInput{SessionID: "s_dsh_steps_trunc", Status: "stopped", Platform: "dsh", Stdout: stdoutTrunc})
	var truncTexts []string
	for _, it := range objects(gotTrunc.Value("items")) {
		if it.Value("type") == "message" && it.Value("role") == "assistant" {
			truncTexts = append(truncTexts, strOr(it.Value("text")))
		}
	}
	if len(truncTexts) != 2 || truncTexts[0] != "Step 1 intro." || truncTexts[1] != "Long answer with full lossless body." {
		t.Fatalf("multi-step truncated replacement = %q, want [\"Step 1 intro.\" \"Long answer with full lossless body.\"]", truncTexts)
	}
}
