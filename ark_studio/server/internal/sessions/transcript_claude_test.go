// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func streamFixture(t *testing.T, name string) []*pyjson.Object {
	t.Helper()
	f, err := os.Open(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []*pyjson.Object
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	i := 0
	for sc.Scan() {
		i++
		at := "2026-11-19T10:00:" + pad2(i) + "+00:00"
		out = append(out, pyjson.NewObject("t", at, "line", sc.Text()))
	}
	return out
}

func pad2(n int) string {
	return fmt.Sprintf("%02d", n)
}

func TestClaudeStreamSubagents(t *testing.T) {
	tr := BuildTranscript(TranscriptInput{SessionID: "s1", Status: "running", Prompt: "Do it", Platform: "claude",
		Stdout: streamFixture(t, "claude_stream_subagents.jsonl")})
	items := tr.Value("items").([]any)
	byID := map[string]*pyjson.Object{}
	var users, assistants []string
	for _, x := range items {
		it := x.(*pyjson.Object)
		byID[strOr(it.Value("id"))] = it
		switch {
		case it.Value("type") == "message" && it.Value("role") == "user":
			users = append(users, strOr(it.Value("text")))
		case it.Value("type") == "message":
			assistants = append(assistants, strOr(it.Value("text")))
		case it.Value("type") == "notice" && it.Value("level") != "reasoning":
			t.Errorf("bookkeeping or task event shown as a notice: %v", it.Value("text"))
		case it.Value("type") == "task":
			t.Errorf("every task in this stream has its call: %v", it)
		}
		if strings.Contains(strOr(it.Value("text")), `"type"`) {
			t.Errorf("raw JSON in the thread: %v", it.Value("text"))
		}
	}
	if len(users) != 1 || users[0] != "Do it" {
		t.Errorf("only the prompt is a user turn (sub-agent prompts are not): %q", users)
	}
	if got := assistants[len(assistants)-1]; got != "All done: tests pass." {
		t.Errorf("the closing result is not repeated: %q", got)
	}
	task := func(id string) *pyjson.Object {
		it := byID[id]
		if it == nil {
			t.Fatalf("no tool item %s", id)
		}
		tk, _ := it.Value("task").(*pyjson.Object)
		if tk == nil {
			t.Fatalf("tool %s has no task", id)
		}
		return tk
	}
	a := byID["toolu_A"]
	if a.Value("status") != "ok" || a.Value("children") != int64(1) || a.Value("last_output") != "session-model.js holds the helpers." {
		t.Fatalf("sub-agent A: %v", a)
	}
	if a.Value("child_tokens") != int64(2570) {
		t.Errorf("child tokens: %v", a.Value("child_tokens"))
	}
	if meta, _ := a.Value("meta").(*pyjson.Object); meta == nil || meta.Value("totalTokens") != int64(2570) {
		t.Errorf("tool_use_result meta: %v", a.Value("meta"))
	}
	if ta := task("toolu_A"); ta.Value("type") != "agent" || ta.Value("status") != "completed" || ta.Value("last") != "Searching for session" ||
		ta.Value("total_tokens") != int64(1230) || ta.Value("background") != false {
		t.Errorf("task A: %v", ta)
	}
	if byID["toolu_A1"] != nil {
		t.Error("a sub-agent's own tool calls stay out of the main thread")
	}
	if tb := task("toolu_B"); tb.Value("status") != "running" || byID["toolu_B"].Value("status") != "running" {
		t.Errorf("sub-agent B still runs: %v", tb)
	}
	if tg := task("toolu_G"); tg.Value("type") != "command" || tg.Value("background") != false || tg.Value("status") != "completed" {
		t.Errorf("foreground command task: %v", tg)
	}
	if tc := task("toolu_C"); tc.Value("id") != "bash_1" || tc.Value("background") != true || tc.Value("status") != "running" {
		t.Errorf("background command C (KillShell is applied by the client): %v", tc)
	}
	if td := task("toolu_D"); td.Value("background") != true || td.Value("status") != "completed" || !strings.Contains(strOr(td.Value("summary")), "exit code 0") {
		t.Errorf("command moved to the background: %v", td)
	}
	if tf := task("toolu_F"); tf.Value("id") != "agent_77" || tf.Value("status") != "failed" {
		t.Errorf("task-notification turn: %v", tf)
	}
	if h := byID["toolu_H"]; h == nil || !strings.HasPrefix(strOr(h.Value("output")), "The reward is 1 if xxx") {
		t.Errorf("a cut-off tool result is salvaged: %v", h)
	}
	if !strings.Contains(strOr(tr.Value("signature")), "|c") {
		t.Errorf("signature follows task progress: %v", tr.Value("signature"))
	}
	if usage := tr.Value("usage").(*pyjson.Object); usage.Value("source") != "reported" {
		t.Errorf("result usage still counts: %v", usage)
	}
	// The JS activity model is tested against this transcript.
	if os.Getenv("ARK_UPDATE_FIXTURES") == "1" {
		out := filepath.Join("..", "..", "..", "..", "tests", "js", "fixtures", "claude_subagents_transcript.json")
		if err := os.WriteFile(out, append(pyjson.Dumps(tr), 10), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestClaudeStreamOrphanTaskAndCaps(t *testing.T) {
	big := strings.Repeat("y", maxToolOutputChars+50)
	lines := []string{
		`{"type":"system","subtype":"task_notification","task_id":"bash_9","status":"completed","summary":"npm run watch","session_id":"s","uuid":"u1"}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"t1","name":"Write","input":{"file_path":"a","content":"` + big + `"}}]},"session_id":"s","uuid":"u2"}`,
		`{"type":"user","message":{"content":[{"type":"tool_result","tool_use_id":"t1","content":"` + big + `"}]},"session_id":"s","uuid":"u3"}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"unrelated cut`,
	}
	var stdout []*pyjson.Object
	for _, l := range lines {
		stdout = append(stdout, pyjson.NewObject("t", "2026-11-19T10:00:00+00:00", "line", l))
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s", Status: "running", Platform: "claude", Stdout: stdout})
	items := tr.Value("items").([]any)
	if len(items) != 2 {
		t.Fatalf("an orphan task and the tool, nothing for the cut assistant line: %d", len(items))
	}
	orphan := items[0].(*pyjson.Object)
	if orphan.Value("type") != "task" || orphan.Value("task").(*pyjson.Object).Value("status") != "completed" {
		t.Errorf("orphan task: %v", orphan)
	}
	tool := items[1].(*pyjson.Object)
	if tool.Value("output_truncated") != true || tool.Value("output_chars") != int64(maxToolOutputChars+50) {
		t.Errorf("output capped: %v %v", tool.Value("output_truncated"), tool.Value("output_chars"))
	}
	if c := strOr(tool.Value("input").(*pyjson.Object).Value("content")); len(c) > maxToolInputString+20 {
		t.Errorf("long input string capped: %d", len(c))
	}
}

func TestClaudeStreamArgs(t *testing.T) {
	if got := claudeStreamArgs([]string{"claude", "-p", "x"}); strings.Join(got, " ") != "--output-format stream-json --verbose --include-partial-messages" {
		t.Errorf("print mode: %v", got)
	}
	t.Setenv("ARK_CLAUDE_PARTIAL_STREAM", "0")
	if got := claudeStreamArgs([]string{"claude", "-p", "x"}); strings.Join(got, " ") != "--output-format stream-json --verbose" {
		t.Errorf("print mode with partial disabled: %v", got)
	}
	if got := claudeStreamArgs([]string{"claude", "-p", "--output-format", "text", "x"}); got != nil {
		t.Errorf("explicit format kept: %v", got)
	}
	if got := claudeStreamArgs([]string{"claude", "x"}); got != nil {
		t.Errorf("interactive mode untouched: %v", got)
	}
}

func TestClaudeSubagentCacheTokensStreamingDedupAndTaskNotificationUsage(t *testing.T) {
	lines := []string{
		`{"type":"assistant","session_id":"s1","uuid":"u1","message":{"content":[{"type":"tool_use","id":"toolu_A","name":"Agent","input":{"description":"Cache heavy worker"}},{"type":"tool_use","id":"toolu_B","name":"Agent","input":{"description":"XML notified worker"}}]}}`,
		`{"type":"system","subtype":"task_started","task_id":"tk_A","tool_use_id":"toolu_A","task_type":"local_agent","session_id":"s1","uuid":"u2"}`,
		// Three streaming chunks for the same message.id="msg_1" with identical cache tokens and growing output_tokens.
		`{"type":"assistant","parent_tool_use_id":"toolu_A","session_id":"s1","uuid":"u3","message":{"id":"msg_1","content":[{"type":"thinking","thinking":"plan"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":5}}}`,
		`{"type":"assistant","parent_tool_use_id":"toolu_A","session_id":"s1","uuid":"u4","message":{"id":"msg_1","content":[{"type":"text","text":"working"}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":45}}}`,
		`{"type":"assistant","parent_tool_use_id":"toolu_A","session_id":"s1","uuid":"u5","message":{"id":"msg_1","content":[{"type":"tool_use","id":"toolu_A1","name":"Read","input":{"file_path":"a.go"}}],"usage":{"input_tokens":3,"cache_creation_input_tokens":500,"cache_read_input_tokens":40000,"output_tokens":120}}}`,
		// Second distinct message.id="msg_2" adds 5 + 200 + 42000 + 80 = 42285 -> cumulative child_tokens = 82908.
		`{"type":"assistant","parent_tool_use_id":"toolu_A","session_id":"s1","uuid":"u6","message":{"id":"msg_2","content":[{"type":"text","text":"all checked"}],"usage":{"input_tokens":5,"cache_creation_input_tokens":200,"cache_read_input_tokens":42000,"output_tokens":80}}}`,
		// task_notification carries authoritative final usage (total_tokens, tool_uses, duration_ms).
		`{"type":"system","subtype":"task_notification","task_id":"tk_A","tool_use_id":"toolu_A","status":"completed","summary":"done","usage":{"total_tokens":85000,"tool_uses":4,"duration_ms":19000},"session_id":"s1","uuid":"u7"}`,
		// XML <task-notification> for toolu_B carrying <usage> block.
		`{"type":"user","session_id":"s1","uuid":"u8","message":{"role":"user","content":"<task-notification>\n<task-id>tk_B</task-id>\n<tool-use-id>toolu_B</tool-use-id>\n<status>completed</status>\n<summary>Finished XML task</summary>\n<usage>\ntotal_tokens: 21400\ntool_uses: 2\nduration_ms: 8500\n</usage>\n</task-notification>"}}`,
	}
	var stdout []*pyjson.Object
	for i, l := range lines {
		stdout = append(stdout, pyjson.NewObject("t", "2026-12-06T10:00:"+pad2(i+1)+"+00:00", "line", l))
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s_claude_dedup", Status: "stopped", Platform: "claude", Stdout: stdout})
	byID := map[string]*pyjson.Object{}
	for _, raw := range tr.Value("items").([]any) {
		it := raw.(*pyjson.Object)
		byID[strOr(it.Value("id"))] = it
	}
	a := byID["toolu_A"]
	if a == nil {
		t.Fatal("missing toolu_A")
	}
	if a.Value("child_tokens") != int64(82908) {
		t.Fatalf("expected deduplicated child_tokens=82908, got %v", a.Value("child_tokens"))
	}
	taskA, _ := a.Value("task").(*pyjson.Object)
	if taskA == nil || taskA.Value("total_tokens") != int64(85000) || taskA.Value("tool_uses") != int64(4) || taskA.Value("duration_ms") != int64(19000) {
		t.Fatalf("task_notification must copy usage onto task A: %v", taskA)
	}
	b := byID["toolu_B"]
	if b == nil {
		t.Fatal("missing toolu_B")
	}
	taskB, _ := b.Value("task").(*pyjson.Object)
	if taskB == nil || taskB.Value("total_tokens") != int64(21400) || taskB.Value("tool_uses") != int64(2) || taskB.Value("duration_ms") != int64(8500) {
		t.Fatalf("XML task-notification must copy usage onto task B: %v", taskB)
	}
	usage := tr.Value("usage").(*pyjson.Object)
	// Deduplicated subagent_tokens across toolu_A (max(82908, 85000)=85000) + toolu_B (21400) = 106400.
	if usage.Value("subagent_tokens") != int64(106400) {
		t.Fatalf("expected subagent_tokens=106400, got %v", usage.Value("subagent_tokens"))
	}
}

func TestClaudeStderrIgnoresUnrecognizedModelTelemetry(t *testing.T) {
	stderr := []*pyjson.Object{
		pyjson.NewObject("t", "2026-12-08T08:45:02+00:00", "line", `[claude-code:unrecognized_model] {"model":"gemini-4-neon","query_source":"sdk"}`),
		pyjson.NewObject("t", "2026-12-08T08:45:05+00:00", "line", "fatal: real stderr failure"),
	}
	tr := BuildTranscript(TranscriptInput{SessionID: "s_claude_stderr", Status: "running", Platform: "claude", Stderr: stderr})
	var errors []string
	for _, raw := range tr.Value("items").([]any) {
		it := raw.(*pyjson.Object)
		if strOr(it.Value("type")) == "error" {
			errors = append(errors, strOr(it.Value("text")))
		}
	}
	if len(errors) != 1 || errors[0] != "fatal: real stderr failure" {
		t.Fatalf("expected only real stderr error, got %v", errors)
	}
}
