// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func newTestThroughputSession(t *testing.T, platform, model string) (*Manager, *Session, *throughputTracker, *time.Time) {
	t.Helper()
	root := t.TempDir()
	m, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	id := "s_20261215120000" + strings.ReplaceAll(strings.ReplaceAll(platform, ":", ""), "_", "")
	if len(id) > 26 {
		id = id[:26]
	}
	folder := filepath.Join(root, id)
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	meta := pyjson.NewObject(
		"id", id,
		"platform", platform,
		"model", model,
		"status", "running",
		"prompt", "test prompt",
		"counts", pyjson.NewObject("stdout", int64(0), "stderr", int64(0), "bytes", int64(0)),
	)
	s := &Session{ID: id, Folder: folder, Meta: meta, m: m}
	m.mu.Lock()
	m.sessions[id] = s
	m.order = append(m.order, id)
	m.saveLocked(s)
	m.mu.Unlock()

	now := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	tr.nowFn = func() time.Time { return now }
	tr.mu.Unlock()
	return m, s, tr, &now
}

func assertNear(t *testing.T, name string, got, want, tol float64) {
	t.Helper()
	if math.Abs(got-want) > tol {
		t.Errorf("%s = %.3f, want %.3f (±%.3f)", name, got, want, tol)
	}
}

func TestThroughputClaudePartialZeroBloatAndToolFreeze(t *testing.T) {
	m, s, tr, now := newTestThroughputSession(t, "claude", "claude-opus-4-6")
	m.throughputTurnStart(s)

	// TTFT = 600ms
	*now = now.Add(600 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_1","model":"claude-opus-4-6"}}}`+"\n"))
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Analyzing the architecture carefully for real-time throughput."}}}`+"\n"))

	*now = now.Add(500 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Implementing the server-side monotonic-clock state machine now."}}}`+"\n"))

	*now = now.Add(500 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"command\":\"pytest -q\"}"}}}`+"\n"))

	snapLive := tr.snapshot(*now)
	if snapLive == nil {
		t.Fatal("expected live snapshot during Claude partial streaming")
	}
	if strOr(snapLive.Value("phase")) != "generating" {
		t.Errorf("phase = %v, want generating", snapLive.Value("phase"))
	}
	if strOr(snapLive.Value("live_source")) != "estimated" {
		t.Errorf("live_source = %v, want estimated", snapLive.Value("live_source"))
	}
	if !pyjson.Truthy(snapLive.Value("ttft_exact")) || intOr(snapLive.Value("ttft_ms"), 0) != 600 {
		t.Errorf("ttft = (%v, exact=%v), want (600, true)", snapLive.Value("ttft_ms"), snapLive.Value("ttft_exact"))
	}
	if live, ok := pyFloatValue(snapLive.Value("live_tps")); !ok || live <= 0 {
		t.Errorf("expected positive estimated live_tps, got %v", snapLive.Value("live_tps"))
	}

	// message_delta reports exact output_tokens (80) and signals tool_use; huge input/cache must NEVER pollute numerator.
	*now = now.Add(500 * time.Millisecond) // 1.5s of active generation so far
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"input_tokens":100000,"cache_read_input_tokens":250000,"cache_creation_input_tokens":50000,"output_tokens":80}}}`+"\n"))
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_stop"}}`+"\n"))

	// Normal assistant message arrives with the same output_tokens: must NOT double-count because claudeSawPartial=true.
	m.handleLine(s, "stdout", []byte(`{"type":"assistant","message":{"id":"msg_1","model":"claude-opus-4-6","content":[{"type":"tool_use","id":"toolu_1","name":"Bash","input":{"command":"pytest -q"}}],"usage":{"input_tokens":100000,"cache_read_input_tokens":250000,"output_tokens":80}}}`+"\n"))

	// Wait 15 seconds while Bash tool executes: rate MUST stay frozen and not decay to 0!
	*now = now.Add(15 * time.Second)
	snapTool := tr.snapshot(*now)
	if strOr(snapTool.Value("phase")) != "tool_executing" {
		t.Errorf("during tool wait phase = %v, want tool_executing", snapTool.Value("phase"))
	}
	if strOr(snapTool.Value("live_source")) != "reported" {
		t.Errorf("during tool wait live_source = %v, want reported", snapTool.Value("live_source"))
	}
	frozenTPS, ok := pyFloatValue(snapTool.Value("live_tps"))
	if !ok || frozenTPS <= 0 {
		t.Errorf("expected frozen positive live_tps during tool wait, got %v", snapTool.Value("live_tps"))
	}
	if n, ok := pyIntValue(snapTool.Value("stalled_ms")); !ok || n != 0 {
		t.Errorf("tool_executing must not report stalled_ms, got %v", snapTool.Value("stalled_ms"))
	}
	if intOr(snapTool.Value("tool_wait_ms"), 0) != 15000 {
		t.Errorf("tool_wait_ms = %v, want 15000", snapTool.Value("tool_wait_ms"))
	}

	// Tool completes -> second LLM step streams for 1.5s and emits 120 more tokens (turn total = 200).
	m.handleLine(s, "stdout", []byte(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_1","content":"ok"}]}}`+"\n"))
	*now = now.Add(200 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_start","message":{"id":"msg_2","model":"claude-opus-4-6"}}}`+"\n"))
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"All tests pass and throughput tracking is verified."}}}`+"\n"))
	*now = now.Add(1500 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":120}}}`+"\n"))
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_stop"}}`+"\n"))
	m.handleLine(s, "stdout", []byte(`{"type":"result","subtype":"success","is_error":false,"duration_ms":19000,"usage":{"input_tokens":120000,"cache_read_input_tokens":280000,"cache_creation_input_tokens":50000,"output_tokens":200}}`+"\n"))

	snapSettled := tr.snapshot(*now)
	if strOr(snapSettled.Value("phase")) != "settled" {
		t.Errorf("phase = %v, want settled", snapSettled.Value("phase"))
	}
	if intOr(snapSettled.Value("turn_output_tokens"), 0) != 200 {
		t.Errorf("turn_output_tokens = %v, want 200 (output-only)", snapSettled.Value("turn_output_tokens"))
	}
	// Total active generation = 1500ms + 1500ms = 3000ms (15s tool wait excluded!) -> 200 / 3.0s = 66.7 tok/s.
	if intOr(snapSettled.Value("active_gen_ms"), 0) != 3000 {
		t.Errorf("active_gen_ms = %v, want 3000", snapSettled.Value("active_gen_ms"))
	}
	if intOr(snapSettled.Value("tool_wait_ms"), 0) != 15000 {
		t.Errorf("tool_wait_ms = %v, want 15000", snapSettled.Value("tool_wait_ms"))
	}
	lastTPS, _ := pyFloatValue(snapSettled.Value("last_turn_tps"))
	assertNear(t, "last_turn_tps", lastTPS, 66.7, 0.2)
	if strOr(snapSettled.Value("last_turn_source")) != "reported" {
		t.Errorf("last_turn_source = %v, want reported", snapSettled.Value("last_turn_source"))
	}

	// Verify ZERO stream_event bloat in stdout.jsonl!
	rawLog, err := os.ReadFile(filepath.Join(s.Folder, "stdout.jsonl"))
	if err != nil {
		t.Fatalf("read stdout.jsonl: %v", err)
	}
	if strings.Contains(string(rawLog), "stream_event") {
		t.Fatalf("stdout.jsonl must NOT contain stream_event lines:\n%s", string(rawLog))
	}
	if !strings.Contains(string(rawLog), `\"type\":\"result\"`) {
		t.Errorf("expected normal result line in stdout.jsonl:\n%s", string(rawLog))
	}
}

func TestThroughputClaudeBlockFallbackDedup(t *testing.T) {
	m, s, tr, now := newTestThroughputSession(t, "claude", "claude-sonnet-4-6")
	m.throughputTurnStart(s)

	// Without partial streaming: system:thinking_tokens + repeated assistant message.id with growing output_tokens.
	*now = now.Add(400 * time.Millisecond)
	m.observeThroughputRaw(s, "", `{"type":"system","subtype":"thinking_tokens","estimated_tokens_delta":30}`)
	*now = now.Add(600 * time.Millisecond)
	m.observeThroughputRaw(s, "", `{"type":"assistant","message":{"id":"msg_a","usage":{"input_tokens":5000,"output_tokens":40},"content":[{"type":"text","text":"part 1"}]}}`)
	*now = now.Add(1000 * time.Millisecond)
	// Same message.id growing 40 -> 100 must only add delta 60, not 100!
	m.observeThroughputRaw(s, "", `{"type":"assistant","message":{"id":"msg_a","usage":{"input_tokens":5000,"output_tokens":100},"content":[{"type":"text","text":"part 2"}]}}`)
	m.observeThroughputRaw(s, "", `{"type":"result","is_error":false,"usage":{"input_tokens":5000,"output_tokens":100}}`)

	snap := tr.snapshot(*now)
	if intOr(snap.Value("turn_output_tokens"), 0) != 100 {
		t.Errorf("turn_output_tokens = %v, want 100", snap.Value("turn_output_tokens"))
	}
	if strOr(snap.Value("last_turn_source")) != "reported" {
		t.Errorf("last_turn_source = %v, want reported", snap.Value("last_turn_source"))
	}
}

func TestThroughputCodexAppServerAndExec(t *testing.T) {
	// 1) Codex app-server with item/*/delta, approval wait, tool freeze, sub-agent ignore, and thread/tokenUsage/updated.
	m, s, tr, now := newTestThroughputSession(t, "codex", "gpt-5.4")
	m.mu.Lock()
	s.Meta.Set("codex_app", pyjson.NewObject("thread", "thr_main"))
	m.mu.Unlock()

	m.observeThroughputRaw(s, "codex_app", `{"method":"turn/started","params":{"threadId":"thr_main"}}`)
	*now = now.Add(500 * time.Millisecond)
	m.observeThroughputRaw(s, "codex_app", `{"method":"item/reasoning/textDelta","params":{"threadId":"thr_main","delta":"Thinking about the diff and checking invariants."}}`)
	*now = now.Add(500 * time.Millisecond)
	m.observeThroughputRaw(s, "codex_app", `{"method":"item/agentMessage/delta","params":{"threadId":"thr_main","delta":"Running tests before finishing the change."}}`)

	// Sub-agent thread events must be ignored.
	m.observeThroughputRaw(s, "codex_app", `{"method":"thread/tokenUsage/updated","params":{"threadId":"thr_sub","tokenUsage":{"last":{"outputTokens":9999}}}}`)

	// Approval wait + commandExecution tool wait (12s total) must be excluded.
	*now = now.Add(500 * time.Millisecond) // 1.0s active gen so far
	m.observeThroughputRaw(s, "codex_app", `{"id":42,"method":"item/commandExecution/requestApproval","params":{"threadId":"thr_main"}}`)
	*now = now.Add(4 * time.Second)
	m.observeThroughputRaw(s, "codex_app", `{"method":"serverRequest/resolved","params":{"threadId":"thr_main","requestId":42}}`)
	m.observeThroughputRaw(s, "codex_app", `{"method":"item/started","params":{"threadId":"thr_main","item":{"id":"cmd_1","type":"commandExecution"}}}`)
	*now = now.Add(8 * time.Second)
	m.observeThroughputRaw(s, "codex_app", `{"method":"item/completed","params":{"threadId":"thr_main","item":{"id":"cmd_1","type":"commandExecution"}}}`)

	// Second step streams 1.0s then reports outputTokens=120 (including reasoningOutputTokens=40 -> must NOT double-count!).
	*now = now.Add(200 * time.Millisecond)
	m.observeThroughputRaw(s, "codex_app", `{"method":"item/agentMessage/delta","params":{"threadId":"thr_main","delta":"Done with tests, everything passed cleanly."}}`)
	*now = now.Add(1000 * time.Millisecond)
	m.observeThroughputRaw(s, "codex_app", `{"method":"thread/tokenUsage/updated","params":{"threadId":"thr_main","tokenUsage":{"last":{"inputTokens":80000,"cachedInputTokens":60000,"outputTokens":120,"reasoningOutputTokens":40,"totalTokens":80120}}}}`)
	m.observeThroughputRaw(s, "codex_app", `{"method":"turn/completed","params":{"threadId":"thr_main","turn":{"id":"t1","status":"completed"}}}`)

	snap := tr.snapshot(*now)
	if intOr(snap.Value("turn_output_tokens"), 0) != 120 {
		t.Errorf("codex app turn_output_tokens = %v, want 120 (no reasoning double-count or sub-agent leak)", snap.Value("turn_output_tokens"))
	}
	if intOr(snap.Value("active_gen_ms"), 0) != 2000 {
		t.Errorf("codex app active_gen_ms = %v, want 2000", snap.Value("active_gen_ms"))
	}
	if intOr(snap.Value("tool_wait_ms"), 0) != 12000 {
		t.Errorf("codex app tool_wait_ms = %v, want 12000", snap.Value("tool_wait_ms"))
	}
	tps, _ := pyFloatValue(snap.Value("last_turn_tps"))
	assertNear(t, "codex app last_turn_tps", tps, 60.0, 0.2)

	// 2) Codex exec --json + transcript.go reasoning_output_tokens alias.
	m2, s2, tr2, now2 := newTestThroughputSession(t, "codex", "gpt-5.4")
	m2.observeThroughputRaw(s2, "", `{"type":"turn.started"}`)
	*now2 = now2.Add(1 * time.Second)
	m2.observeThroughputRaw(s2, "", `{"type":"item.completed","item":{"id":"m1","type":"agent_message","text":"Checking repo."}}`)
	m2.observeThroughputRaw(s2, "", `{"type":"item.started","item":{"id":"c1","type":"command_execution"}}`)
	*now2 = now2.Add(10 * time.Second)
	m2.observeThroughputRaw(s2, "", `{"type":"item.completed","item":{"id":"c1","type":"command_execution"}}`)
	*now2 = now2.Add(2 * time.Second)
	m2.observeThroughputRaw(s2, "", `{"type":"turn.completed","usage":{"input_tokens":50000,"cached_input_tokens":40000,"output_tokens":150,"reasoning_output_tokens":50}}`)

	snap2 := tr2.snapshot(*now2)
	if intOr(snap2.Value("turn_output_tokens"), 0) != 150 {
		t.Errorf("codex exec turn_output_tokens = %v, want 150", snap2.Value("turn_output_tokens"))
	}
	if intOr(snap2.Value("tool_wait_ms"), 0) != 10000 {
		t.Errorf("codex exec tool_wait_ms = %v, want 10000", snap2.Value("tool_wait_ms"))
	}
	if intOr(snap2.Value("active_gen_ms"), 0) != 3000 {
		t.Errorf("codex exec active_gen_ms = %v, want 3000", snap2.Value("active_gen_ms"))
	}
	tps2, _ := pyFloatValue(snap2.Value("last_turn_tps"))
	assertNear(t, "codex exec last_turn_tps", tps2, 50.0, 0.2)

	u := usageNumbers(pyjson.NewObject("output_tokens", int64(150), "reasoning_output_tokens", int64(50)))
	if intOr(u.Value("reasoning_tokens"), 0) != 50 {
		t.Errorf("usageAliases reasoning_output_tokens -> reasoning_tokens = %v, want 50", u.Value("reasoning_tokens"))
	}
}

func TestThroughputGeminiNativeTimestampsExcludesToolWallTime(t *testing.T) {
	m, s, tr, _ := newTestThroughputSession(t, "gemini", "gemini-2.5-pro")
	lines := []string{
		`{"type":"init","model":"gemini-2.5-pro","timestamp":"2026-12-15T10:00:00.000Z"}`,
		`{"type":"message","role":"user","content":"check tests","timestamp":"2026-12-15T10:00:00.000Z"}`,
		`{"type":"message","role":"assistant","content":"Checking the test suite now.","delta":true,"timestamp":"2026-12-15T10:00:00.800Z"}`,
		`{"type":"message","role":"assistant","content":" Let me invoke bash.","delta":true,"timestamp":"2026-12-15T10:00:01.800Z"}`,
		`{"type":"tool_use","tool_id":"call_1","tool_name":"bash","timestamp":"2026-12-15T10:00:01.800Z"}`,
		// 20 seconds spent inside tool execution!
		`{"type":"tool_result","tool_id":"call_1","status":"success","timestamp":"2026-12-15T10:00:21.800Z"}`,
		`{"type":"message","role":"assistant","content":"All 42 tests passed cleanly.","delta":true,"timestamp":"2026-12-15T10:00:22.000Z"}`,
		`{"type":"message","role":"assistant","content":" Summary complete.","delta":true,"timestamp":"2026-12-15T10:00:23.000Z"}`,
		// stats.duration_ms includes the 20s tool time (23000ms); active gen is ONLY 2000ms!
		`{"type":"result","status":"success","timestamp":"2026-12-15T10:00:23.000Z","stats":{"input_tokens":30000,"cached":25000,"output_tokens":120,"total_tokens":30120,"duration_ms":23000}}`,
	}
	for _, l := range lines {
		m.observeThroughputRaw(s, "", l)
	}
	snap := tr.snapshot(tr.now())
	if intOr(snap.Value("ttft_ms"), 0) != 800 || !pyjson.Truthy(snap.Value("ttft_exact")) {
		t.Errorf("gemini ttft = (%v, exact=%v), want (800, true)", snap.Value("ttft_ms"), snap.Value("ttft_exact"))
	}
	if intOr(snap.Value("active_gen_ms"), 0) != 2000 {
		t.Errorf("gemini active_gen_ms = %v, want 2000", snap.Value("active_gen_ms"))
	}
	if intOr(snap.Value("tool_wait_ms"), 0) != 20000 {
		t.Errorf("gemini tool_wait_ms = %v, want 20000", snap.Value("tool_wait_ms"))
	}
	tps, _ := pyFloatValue(snap.Value("last_turn_tps"))
	assertNear(t, "gemini last_turn_tps", tps, 60.0, 0.2)
}

func TestThroughputOpenCodeReasoningRuleAndWaits(t *testing.T) {
	// Verify reasoning self-consistency helper directly.
	sep := pyjson.NewObject("input", int64(100), "output", int64(40), "reasoning", int64(20),
		"cache", pyjson.NewObject("read", int64(10), "write", int64(0)), "total", int64(170))
	if got := openCodeEffectiveOutput(sep); got != 60 {
		t.Errorf("opencode separate reasoning = %d, want 60", got)
	}
	inc := pyjson.NewObject("input", int64(100), "output", int64(60), "reasoning", int64(20), "total", int64(160))
	if got := openCodeEffectiveOutput(inc); got != 60 {
		t.Errorf("opencode included reasoning = %d, want 60", got)
	}

	m, s, tr, _ := newTestThroughputSession(t, "opencode", "deepseek-r1")
	base := int64(1765620000000)
	lines := []string{
		fmt.Sprintf(`{"type":"step_start","timestamp":%d,"part":{}}`, base),
		fmt.Sprintf(`{"type":"retry","timestamp":%d,"part":{}}`, base+500),
		// 5s rate-limit retry wait excluded!
		fmt.Sprintf(`{"type":"reasoning","timestamp":%d,"part":{"text":"Planning the patch"}}`, base+5500),
		fmt.Sprintf(`{"type":"text","timestamp":%d,"part":{"text":"Running tool"}}`, base+6500),
		fmt.Sprintf(`{"type":"background_wait","timestamp":%d,"part":{}}`, base+6500),
		// 4s background_wait excluded!
		fmt.Sprintf(`{"type":"step_finish","timestamp":%d,"part":{"reason":"stop","tokens":{"input":500,"output":90,"reasoning":30,"cache":{"read":100,"write":0},"total":720}}}`, base+10500),
	}
	for _, l := range lines {
		m.observeThroughputRaw(s, "", l)
	}
	snap := tr.snapshot(tr.now())
	// Separate reasoning: 500 + 90 + 30 + 100 = 720 == total -> effective output = 120.
	if intOr(snap.Value("turn_output_tokens"), 0) != 120 {
		t.Errorf("opencode turn_output_tokens = %v, want 120", snap.Value("turn_output_tokens"))
	}
	// Total wall = 10500ms, retry=5000ms + background_wait=4000ms = 9000ms -> active = 1500ms -> 80.0 tok/s!
	if intOr(snap.Value("tool_wait_ms"), 0) != 9000 {
		t.Errorf("opencode tool_wait_ms = %v, want 9000", snap.Value("tool_wait_ms"))
	}
	if intOr(snap.Value("active_gen_ms"), 0) != 1500 {
		t.Errorf("opencode active_gen_ms = %v, want 1500", snap.Value("active_gen_ms"))
	}
	tps, _ := pyFloatValue(snap.Value("last_turn_tps"))
	assertNear(t, "opencode last_turn_tps", tps, 80.0, 0.2)
}

func TestThroughputAntigravityACPAndStreamCumulativeDiff(t *testing.T) {
	// 1) Antigravity ACP: agent_thought_chunk gives exact TTFT, thoughtTokens not double-counted.
	m, s, tr, now := newTestThroughputSession(t, PlatformAntigravity, "gemini-3-pro")
	m.mu.Lock()
	s.Meta.Set("antigravity_acp", pyjson.NewObject("pending", pyjson.NewObject("7", pyjson.NewObject("method", "session/prompt"))))
	m.mu.Unlock()
	m.throughputTurnStart(s)

	*now = now.Add(450 * time.Millisecond)
	m.observeThroughputRaw(s, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"agent_thought_chunk","content":{"text":"Reasoning step one in ACP."}}}}`)
	*now = now.Add(1000 * time.Millisecond)
	m.observeThroughputRaw(s, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"text":"Here is the answer."}}}}`)
	m.observeThroughputRaw(s, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"tool_call","toolCallId":"tc_1","status":"in_progress"}}}`)
	*now = now.Add(6 * time.Second)
	m.observeThroughputRaw(s, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"tool_call_update","toolCallId":"tc_1","status":"completed"}}}`)
	*now = now.Add(100 * time.Millisecond)
	m.observeThroughputRaw(s, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"text":"Finished verification."}}}}`)
	*now = now.Add(1000 * time.Millisecond)
	m.observeThroughputRaw(s, "acp", `{"id":7,"result":{"stopReason":"end_turn","usage":{"inputTokens":10000,"outputTokens":200,"thoughtTokens":80,"totalTokens":10200}}}`)

	snap := tr.snapshot(*now)
	if intOr(snap.Value("ttft_ms"), 0) != 450 || !pyjson.Truthy(snap.Value("ttft_exact")) {
		t.Errorf("acp ttft = (%v, exact=%v), want (450, true)", snap.Value("ttft_ms"), snap.Value("ttft_exact"))
	}
	if intOr(snap.Value("turn_output_tokens"), 0) != 200 {
		t.Errorf("acp turn_output_tokens = %v, want 200 (thoughtTokens already included)", snap.Value("turn_output_tokens"))
	}
	if intOr(snap.Value("tool_wait_ms"), 0) != 6000 {
		t.Errorf("acp tool_wait_ms = %v, want 6000", snap.Value("tool_wait_ms"))
	}
	tps, _ := pyFloatValue(snap.Value("last_turn_tps"))
	assertNear(t, "acp last_turn_tps", tps, 100.0, 0.2)

	// 2) Antigravity `-p` cumulative result.usage diff + thinking_tokens dedup across 2 turns.
	m2, s2, tr2, now2 := newTestThroughputSession(t, PlatformAntigravity, "gemini-3-pro")
	m2.observeThroughputRaw(s2, "", `{"event":"step_update","step_update":{"step_index":1,"step_type":"user_input","state":"DONE"}}`)
	*now2 = now2.Add(300 * time.Millisecond)
	m2.observeThroughputRaw(s2, "", `{"event":"step_update","step_update":{"step_index":2,"step_type":"agent_response","state":"ACTIVE","text_delta":"Turn 1 streaming output..."}}`)
	*now2 = now2.Add(5 * time.Second)
	m2.observeThroughputRaw(s2, "", `{"event":"step_update","step_update":{"step_index":2,"step_type":"agent_response","state":"DONE","duration_seconds":5.0,"usage":{"input_tokens":10418,"output_tokens":589,"thinking_tokens":551,"total_tokens":11007}}}`)
	m2.observeThroughputRaw(s2, "", `{"event":"result","result":{"conversation_id":"conv_1","status":"SUCCESS","usage":{"input_tokens":10418,"output_tokens":600,"thinking_tokens":551,"total_tokens":11018}}}`)

	snapT1 := tr2.snapshot(*now2)
	if intOr(snapT1.Value("turn_output_tokens"), 0) != 600 {
		t.Errorf("agy -p turn 1 output = %v, want 600", snapT1.Value("turn_output_tokens"))
	}
	tpsT1, _ := pyFloatValue(snapT1.Value("last_turn_tps"))
	assertNear(t, "agy -p turn 1 last_turn_tps", tpsT1, 120.0, 0.2)

	// Turn 2: result.usage is CUMULATIVE (900 total across conversation -> delta MUST be 300!).
	*now2 = now2.Add(2 * time.Second)
	m2.observeThroughputRaw(s2, "", `{"event":"step_update","step_update":{"step_index":3,"step_type":"user_input","state":"DONE"}}`)
	*now2 = now2.Add(200 * time.Millisecond)
	m2.observeThroughputRaw(s2, "", `{"event":"step_update","step_update":{"step_index":4,"step_type":"agent_response","state":"ACTIVE","text_delta":"Turn 2 reply..."}}`)
	*now2 = now2.Add(3 * time.Second)
	m2.observeThroughputRaw(s2, "", `{"event":"result","result":{"conversation_id":"conv_1","status":"SUCCESS","usage":{"input_tokens":15000,"output_tokens":900,"thinking_tokens":700,"total_tokens":15900}}}`)

	snapT2 := tr2.snapshot(*now2)
	if intOr(snapT2.Value("turn_output_tokens"), 0) != 300 {
		t.Errorf("agy -p turn 2 diff output = %v, want 300 (900-600)", snapT2.Value("turn_output_tokens"))
	}
	if intOr(snapT2.Value("session_output_tokens"), 0) != 900 {
		t.Errorf("agy -p session_output_tokens = %v, want 900", snapT2.Value("session_output_tokens"))
	}
	tpsT2, _ := pyFloatValue(snapT2.Value("last_turn_tps"))
	assertNear(t, "agy -p turn 2 last_turn_tps", tpsT2, 100.0, 0.2)
}

func TestThroughputDSHAndGenericACPEstimatedFallback(t *testing.T) {
	// 1) DSH step_start -> step_end + tool_call/tool_result freeze (outputTokens includes reasoningTokens).
	m, s, tr, now := newTestThroughputSession(t, "dsh", "deepseek-v3.2")
	m.observeThroughputRaw(s, "", `{"type":"status","phase":"turn_start"}`)
	m.observeThroughputRaw(s, "", `{"type":"status","phase":"step_start"}`)
	*now = now.Add(1 * time.Second)
	m.observeThroughputRaw(s, "", `{"type":"status","phase":"step_end","usage":{"inputTokens":200,"outputTokens":50,"totalTokens":250,"reasoningTokens":15}}`)
	m.observeThroughputRaw(s, "", `{"type":"tool_call","callId":"d1"}`)
	*now = now.Add(8 * time.Second)
	m.observeThroughputRaw(s, "", `{"type":"tool_result","callId":"d1"}`)
	m.observeThroughputRaw(s, "", `{"type":"status","phase":"step_start"}`)
	*now = now.Add(1 * time.Second)
	m.observeThroughputRaw(s, "", `{"type":"status","phase":"step_end","usage":{"inputTokens":300,"outputTokens":70,"totalTokens":370,"reasoningTokens":20}}`)
	m.observeThroughputRaw(s, "", `{"type":"status","phase":"turn_end","reason":{"kind":"completed"}}`)

	snap := tr.snapshot(*now)
	if intOr(snap.Value("turn_output_tokens"), 0) != 120 {
		t.Errorf("dsh turn_output_tokens = %v, want 120", snap.Value("turn_output_tokens"))
	}
	if intOr(snap.Value("tool_wait_ms"), 0) != 8000 {
		t.Errorf("dsh tool_wait_ms = %v, want 8000", snap.Value("tool_wait_ms"))
	}
	tps, _ := pyFloatValue(snap.Value("last_turn_tps"))
	assertNear(t, "dsh last_turn_tps", tps, 60.0, 0.2)

	// 2) Generic ACP (acp:kimi) without usage in session/prompt response stays honestly "estimated".
	m2, s2, tr2, now2 := newTestThroughputSession(t, "acp:kimi", "kimi-k2")
	m2.mu.Lock()
	s2.Meta.Set("antigravity_acp", pyjson.NewObject("pending", pyjson.NewObject("11", pyjson.NewObject("method", "session/prompt"))))
	m2.mu.Unlock()
	m2.throughputTurnStart(s2)

	*now2 = now2.Add(400 * time.Millisecond)
	m2.observeThroughputRaw(s2, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"text":"这是一个支持中文与 English 混合估算的通用 ACP 引擎输出流。"}}}}`)
	*now2 = now2.Add(1 * time.Second)
	m2.observeThroughputRaw(s2, "acp", `{"method":"session/update","params":{"update":{"sessionUpdate":"agent_message_chunk","content":{"text":"Second chunk arriving smoothly over ACP stdio."}}}}`)
	*now2 = now2.Add(500 * time.Millisecond)
	m2.observeThroughputRaw(s2, "acp", `{"id":11,"result":{"stopReason":"end_turn"}}`)

	snap2 := tr2.snapshot(*now2)
	if strOr(snap2.Value("last_turn_source")) != "estimated" || strOr(snap2.Value("session_source")) != "estimated" {
		t.Errorf("generic ACP without usage must keep estimated source, got last=%v session=%v",
			snap2.Value("last_turn_source"), snap2.Value("session_source"))
	}
	if v, ok := pyFloatValue(snap2.Value("last_turn_tps")); !ok || v <= 0 {
		t.Errorf("generic ACP expected positive estimated last_turn_tps, got %v", snap2.Value("last_turn_tps"))
	}
}

func TestThroughputEstimatorCalibrationSpikeGuardStallAndPartialStop(t *testing.T) {
	// CJK / ASCII mixed estimator.
	asciiEst := estimateTokensRaw("12345678") // 8/4 = 2.0
	assertNear(t, "asciiEst", asciiEst, 2.0, 0.01)
	cjkEst := estimateTokensRaw("你好世界测试数据") // 8 * 0.85 = 6.8
	assertNear(t, "cjkEst", cjkEst, 6.8, 0.01)

	// Spike guard (< 300ms && < 8 tok suppressed) + stall detection (> 5s no event).
	m, s, tr, now := newTestThroughputSession(t, "gemini", "gemini-2.5-flash")
	m.throughputTurnStart(s)
	*now = now.Add(100 * time.Millisecond)
	m.observeThroughputRaw(s, "", `{"type":"message","role":"assistant","content":"Done.","delta":true}`)
	*now = now.Add(50 * time.Millisecond) // active_gen = 50ms < 300ms, tokens ~1.25 < 8
	snapTiny := tr.snapshot(*now)
	if snapTiny.Value("live_tps") != nil {
		t.Errorf("spike guard should suppress tiny live_tps, got %v", snapTiny.Value("live_tps"))
	}

	// Enough tokens and time -> live_tps appears; after >5s silence -> stalled_ms > 5000.
	*now = now.Add(400 * time.Millisecond)
	m.observeThroughputRaw(s, "", `{"type":"message","role":"assistant","content":"Now generating plenty of output tokens so spike guard is satisfied cleanly.","delta":true}`)
	*now = now.Add(6 * time.Second)
	snapStall := tr.snapshot(*now)
	if intOr(snapStall.Value("stalled_ms"), 0) < 5500 {
		t.Errorf("expected stalled_ms >= 5500 after 6s silence, got %v", snapStall.Value("stalled_ms"))
	}

	// Partial settlement on Stop / crash.
	sum := m.finishThroughput(s, true)
	if sum == nil || !pyjson.Truthy(sum.Value("partial")) {
		t.Errorf("expected partial=true summary on finishThroughput(partial=true), got %v", sum)
	}
	if strOr(tr.snapshot(*now).Value("phase")) != "settled" {
		t.Errorf("phase after finishThroughput = %v, want settled", tr.snapshot(*now).Value("phase"))
	}

	// Calibration factor convergence & clamping.
	tr.mu.Lock()
	tr.calibFactor = 1.0
	for i := 0; i < 6; i++ {
		tr.calibrateLocked(150, 100.0) // true ratio 1.5
	}
	cf := tr.calibFactor
	tr.calibrateLocked(1000, 50.0) // huge ratio clamped to 2.0
	cfClamped := tr.calibFactor
	tr.mu.Unlock()
	if cf <= 1.35 || cf > 1.55 {
		t.Errorf("calibFactor did not converge toward 1.5: got %.3f", cf)
	}
	if cfClamped > tpCalibMax || cfClamped < tpCalibMin {
		t.Errorf("calibFactor escaped clamp bounds: %.3f", cfClamped)
	}
}

func TestThroughputPublicTranscriptUnchangedAndRestartPersistence(t *testing.T) {
	m, s, tr, now := newTestThroughputSession(t, "claude", "claude-opus-4-6")
	m.throughputTurnStart(s)

	// Write one transcript line so transcript has a stable signature.
	m.handleLine(s, "stdout", []byte(`{"type":"assistant","message":{"id":"m1","content":[{"type":"text","text":"Working..."}]}}`+"\n"))
	page1, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 50})
	if err != nil {
		t.Fatalf("TranscriptPage 1: %v", err)
	}
	sig := strOr(page1.Value("signature"))

	// Push memory-only partial stream events (stdout.jsonl & signature DO NOT change!).
	*now = now.Add(500 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Streaming live tokens in memory without touching stdout.jsonl."}}}`+"\n"))
	*now = now.Add(500 * time.Millisecond)
	m.handleLine(s, "stdout", []byte(`{"type":"stream_event","event":{"type":"message_delta","delta":{},"usage":{"output_tokens":75}}}`+"\n"))

	// Poll /transcript with known=<sig>: MUST return unchanged=true AND carry fresh throughput!
	page2, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 50, Known: sig})
	if err != nil {
		t.Fatalf("TranscriptPage unchanged: %v", err)
	}
	if !pyjson.Truthy(page2.Value("unchanged")) {
		t.Fatalf("expected unchanged=true when only stream_event arrived")
	}
	tp2 := objOr(page2.Value("throughput"))
	if strOr(tp2.Value("phase")) != "generating" || intOr(tp2.Value("turn_output_tokens"), 0) != 75 {
		t.Errorf("unchanged transcript throughput = %v, want phase=generating turn_output_tokens=75", tp2)
	}

	// Public() also includes throughput.
	pub := m.Public(s, true)
	if objOr(pub.Value("throughput")).Len() == 0 {
		t.Fatalf("Public() missing throughput payload")
	}

	// Settle turn and persist to meta.json, then simulate server restart with a fresh Manager!
	*now = now.Add(1 * time.Second)
	m.handleLine(s, "stdout", []byte(`{"type":"result","subtype":"success","is_error":false,"usage":{"input_tokens":1000,"output_tokens":150}}`+"\n"))
	m.mu.Lock()
	m.saveLocked(s)
	m.mu.Unlock()
	if tr.snapshot(*now).Value("last_turn_tps") == nil {
		t.Fatal("expected settled last_turn_tps before restart")
	}

	// Open a brand new Manager on the same root directory (fresh memory, no registry entry).
	mRestart, err := Open(m.Root)
	if err != nil {
		t.Fatalf("Open after restart: %v", err)
	}
	sRestart, err := mRestart.Get(s.ID)
	if err != nil {
		t.Fatalf("restarted manager did not load session %s: %v", s.ID, err)
	}
	pubAfter := mRestart.Public(sRestart, true)
	tpAfter := objOr(pubAfter.Value("throughput"))
	if strOr(tpAfter.Value("phase")) != "settled" {
		t.Errorf("after restart phase = %v, want settled", tpAfter.Value("phase"))
	}
	if intOr(tpAfter.Value("turn_output_tokens"), 0) != 150 || intOr(tpAfter.Value("session_output_tokens"), 0) != 150 {
		t.Errorf("after restart tokens = (turn=%v, session=%v), want (150, 150)",
			tpAfter.Value("turn_output_tokens"), tpAfter.Value("session_output_tokens"))
	}
	if v, ok := pyFloatValue(tpAfter.Value("last_turn_tps")); !ok || v <= 0 {
		t.Errorf("after restart last_turn_tps = %v, want > 0", tpAfter.Value("last_turn_tps"))
	}
	if v, ok := pyFloatValue(tpAfter.Value("session_avg_tps")); !ok || v <= 0 {
		t.Errorf("after restart session_avg_tps = %v, want > 0", tpAfter.Value("session_avg_tps"))
	}
}

func TestThroughputConcurrentRaceSafety(t *testing.T) {
	m, s, _, _ := newTestThroughputSession(t, "claude", "claude-opus-4-6")
	// Use real clock for race stress.
	tr := m.getThroughputTracker(s, true)
	tr.mu.Lock()
	tr.nowFn = nil
	tr.mu.Unlock()

	var wg sync.WaitGroup
	wg.Add(3)
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			m.observeThroughputRaw(s, "claude_stream", `{"type":"stream_event","event":{"type":"content_block_delta","delta":{"type":"text_delta","text":"concurrent token stream chunk "}}}`)
			if i%25 == 0 {
				m.observeThroughputRaw(s, "claude_stream", fmt.Sprintf(`{"type":"stream_event","event":{"type":"message_delta","delta":{},"usage":{"output_tokens":%d}}}`, i+10))
			}
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 100; i++ {
			_ = m.Public(s, false)
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 20; i++ {
			_, _ = m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20, Known: "dummy"})
		}
	}()
	wg.Wait()
	_ = m.finishThroughput(s, false)
}
