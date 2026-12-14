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

func TestWaitingOnPositive(t *testing.T) {
	cases := []struct {
		name, text string
		want       []string // substrings of the questions, in order
	}{
		{"screenshot 1 (en, inline section)",
			"Deployed 2.1.9 to prod; the gate passed and the docs are updated.\n\n" +
				"Waiting on you: Q-0005 … 4 questions; 2.1.10: should I release it?…",
			[]string{"2.1.10: should I release it?"}},
		{"screenshot 2 (en, inline section with three questions)",
			"Folders are cleaned up and the T-0057 body has the inventory.\n\n" +
				"**Still open:** Environment folders: register the three in ARK, or move them? T-0057: merge the duplicate folder? " +
				"Recova: add the recovery arm to line A?",
			[]string{"register the three in ARK, or move them?", "T-0057: merge the duplicate folder?", "Recova: add the recovery arm to line A?"}},
		{"heading and list (en)",
			"Summary of the run.\n\n## Open questions\n- Keep the old cache?\n- Which seed range to use\n\nI'll continue once you answer.",
			[]string{"Keep the old cache?", "Which seed range to use"}},
		{"zh section",
			"已经部署到生产环境，测试全部通过。\n\n**待你决定：**\n1. 是否发布 2.1.10？\n2. 重复的文件夹要合并吗？",
			[]string{"是否发布 2.1.10？", "重复的文件夹要合并吗？"}},
		{"zh heading with suffix",
			"本轮完成。\n\n### 需要你确认的事项\n- 环境目录登记到 ARK 还是移走？",
			[]string{"环境目录登记到 ARK 还是移走？"}},
		{"last paragraph question lines",
			"I fixed the parser and added tests.\n\nShould I also bump the version?\nOr wait for the next batch?",
			[]string{"Should I also bump the version?", "Or wait for the next batch?"}},
		{"explicit should-I sentence mid-line",
			"All green. Should I deploy to prod? I can do it right away.",
			[]string{"Should I deploy to prod?"}},
		{"zh 要不要",
			"测试已通过。要不要现在合并到 main？我等你回复。",
			[]string{"要不要现在合并到 main？"}},
		{"decision uids listed",
			"Plan is in T-0101.\n\nWaiting on you: D-0012, D-0013 (in Needs you).",
			[]string{"D-0012, D-0013 (in Needs you)."}},
	}
	for _, c := range cases {
		w := WaitingOn(c.text)
		if w == nil {
			t.Errorf("%s: not waiting", c.name)
			continue
		}
		if len(w.Questions) != len(c.want) {
			t.Errorf("%s: questions %q", c.name, w.Questions)
			continue
		}
		for i, want := range c.want {
			if !strings.Contains(w.Questions[i], want) {
				t.Errorf("%s: question %d = %q, want %q", c.name, i, w.Questions[i], want)
			}
		}
	}
	if w := WaitingOn("Plan is in T-0101.\n\nWaiting on you: D-0012, D-0013, D-0012."); w == nil || strings.Join(w.Decisions, ",") != "D-0012,D-0013" {
		t.Errorf("decisions: %+v", w)
	}
}

func TestWaitingOnNegative(t *testing.T) {
	cases := map[string]string{
		"plain summary":                    "Deployed 2.1.9.\n\n- gate passed\n- docs updated\n\nAll done; nothing left for you.",
		"rhetorical question mid-text":     "Why did the cache miss? Because the key had the version in it. Fixed, tests pass.",
		"question earlier, statement last": "Should I bump the version? I checked: the policy says yes, so I bumped it.\n\nDone, 2.1.10 is out.",
		"code block with ?":                "Here is the regex:\n\n```go\nre := regexp.MustCompile(`a?b?`)\nok := x == nil ? 1 : 2 // why?\n```",
		"unclosed code fence":              "Output:\n```\nContinue? [y/N]",
		"quoted line":                      "The user asked:\n> Should we ship today?\n\nShipped.",
		"question in quotes":               "Renamed the button to \"Ready to send?\" as asked.",
		"inline code":                      "Added the flag `--yes?` to the script.",
		"open questions none":              "Work is done.\n\nOpen questions: none.",
		"zh summary":                       "已完成部署，所有测试通过。没有需要你处理的事。",
		"empty":                            "",
		"still open to text":               "The PR is still open to review by others; nothing needed from you.",
	}
	for name, text := range cases {
		if w := WaitingOn(text); w != nil {
			t.Errorf("%s: waiting %+v", name, w)
		}
	}
}

func TestWaitingOnReadsOnlyTheEnd(t *testing.T) {
	head := "Should I do this?\n\n" + strings.Repeat("A long report line without questions.\n", 80)
	if w := WaitingOn(head + "Done."); w != nil {
		t.Fatalf("an early question counted: %+v", w)
	}
	if w := WaitingOn(head + "\nShould I release it?"); w == nil {
		t.Fatal("the last question was missed")
	}
	// At most five questions, each kept short.
	many := "Questions for you:\n"
	for i := 0; i < 8; i++ {
		many += "- " + strings.Repeat("q", 100) + "?\n"
	}
	if w := WaitingOn(many); w == nil || len(w.Questions) != waitMaxItems {
		t.Fatalf("at most five: %+v", w)
	}
	if w := WaitingOn("Questions for you:\n- " + strings.Repeat("q", 300) + "?"); w == nil || len(w.Questions[0]) != waitItemMax {
		t.Fatalf("short items: %+v", w)
	}
}

func TestTurnEndWaiting(t *testing.T) {
	s := &Session{Meta: pyjson.NewObject()}
	setTurnEndDoneLocked(s, "All tests pass.")
	if te := s.Meta.Value("turn_end").(*pyjson.Object); te.Value("outcome") != "done" || te.Value("questions") != nil {
		t.Fatalf("done: %v", te)
	}
	setTurnEndDoneLocked(s, "Deployed.\n\nWaiting on you: D-0012 — should I release 2.1.10?")
	te := s.Meta.Value("turn_end").(*pyjson.Object)
	if te.Value("outcome") != "waiting" || !strings.Contains(strOr(te.Value("reason")), "should I release 2.1.10?") {
		t.Fatalf("waiting: %v", te)
	}
	f := finishOf("s_1", pyjson.NewObject("turn_end", te), "stopped", "stopped")
	if f.Outcome != "waiting" || len(f.Questions) != 1 || len(f.Decisions) != 1 || f.Decisions[0] != "D-0012" {
		t.Fatalf("finish: %+v", f)
	}
	// Errored afterwards: the error wins, no questions.
	f = finishOf("s_1", pyjson.NewObject("turn_end", te, "error", "boom", "ended_at", "2026-11-28T10:00:00Z"), "errored", "errored")
	if f.Outcome != "error" || f.Questions != nil {
		t.Fatalf("errored: %+v", f)
	}
}

func TestLastAssistantText(t *testing.T) {
	dir := t.TempDir()
	s := &Session{Folder: dir, Meta: pyjson.NewObject()}
	lines := []string{
		`{"type":"assistant","message":{"content":[{"type":"text","text":"working"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"tool_use","id":"toolu_1","name":"Task","input":{}}]}}`,
		`{"type":"assistant","parent_tool_use_id":"toolu_1","message":{"content":[{"type":"text","text":"sub-agent: should I?"}]}}`,
		`{"type":"assistant","message":{"content":[{"type":"text","text":"Done. Should I release it?"}]}}`,
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(string(pyjson.Dumps(pyjson.NewObject("t", "2026-11-28T10:00:00Z", "line", l))) + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := lastAssistantText(s); got != "Done. Should I release it?" {
		t.Fatalf("last text %q", got)
	}
	// A Claude result line wins.
	b.WriteString(string(pyjson.Dumps(pyjson.NewObject("line", `{"type":"result","subtype":"success","result":"Final answer."}`))) + "\n")
	_ = os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(b.String()), 0o644)
	if got := lastAssistantText(s); got != "Final answer." {
		t.Fatalf("result text %q", got)
	}
}

func TestLastAssistantTextTurnBoundaryAndOpenCodeFallback(t *testing.T) {
	writeStdout := func(t *testing.T, rows ...*pyjson.Object) *Session {
		t.Helper()
		dir := t.TempDir()
		var b strings.Builder
		for _, r := range rows {
			b.WriteString(string(pyjson.Dumps(r)) + "\n")
		}
		if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), []byte(b.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return &Session{Folder: dir, Meta: pyjson.NewObject()}
	}
	at := "2026-12-13T10:00:00Z"
	claude429 := pyjson.NewObject("t", at, "line", `{"type":"result","subtype":"success","is_error":true,"result":"API Error: Request rejected (429) · gemini daily API key budget exhausted"}`)
	userContinue := pyjson.NewObject("t", at, "kind", "input", "line", "› 继续")
	sid := "ses_opencode_turn2"

	t.Run("claude 429 then plain-text opencode reply", func(t *testing.T) {
		s := writeStdout(t,
			claude429,
			userContinue,
			pyjson.NewObject("t", at, "line", "## 检查结果"),
			pyjson.NewObject("t", at, "line", "所有测试均已通过，构建正常。"),
			pyjson.NewObject("t", at, "line", ""),
			pyjson.NewObject("t", at, "line", "要不要现在合并到 main？"),
		)
		got := lastAssistantText(s)
		want := "## 检查结果\n所有测试均已通过，构建正常。\n\n要不要现在合并到 main？"
		if got != want {
			t.Fatalf("lastAssistantText = %q, want %q", got, want)
		}
		w := WaitingOn(got)
		if w == nil || len(w.Questions) != 1 || !strings.Contains(w.Questions[0], "要不要现在合并到 main？") {
			t.Fatalf("WaitingOn(%q) = %+v, want trailing question detected", got, w)
		}
	})

	t.Run("plain-text opencode preserves paragraph break for WaitingOn negative", func(t *testing.T) {
		s := writeStdout(t,
			claude429,
			userContinue,
			pyjson.NewObject("t", at, "line", "Should I bump the version? Checked policy and bumped it."),
			pyjson.NewObject("t", at, "line", ""),
			pyjson.NewObject("t", at, "line", "Done, everything passed."),
		)
		got := lastAssistantText(s)
		if strings.Contains(got, "429") {
			t.Fatalf("stale 429 leaked: %q", got)
		}
		if w := WaitingOn(got); w != nil {
			t.Fatalf("expected non-waiting after paragraph break, got %+v (text=%q)", w, got)
		}
	})

	t.Run("claude 429 then opencode json text", func(t *testing.T) {
		s := writeStdout(t,
			claude429,
			userContinue,
			pyjson.NewObject("t", at, "line", `{"type":"step_start","timestamp":1765620000100,"sessionID":"`+sid+`","part":{"id":"p1","type":"step-start"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_use","timestamp":1765620000200,"sessionID":"`+sid+`","part":{"id":"c1","tool":"bash","type":"tool","state":{"status":"completed","output":"ok"}}}`),
			pyjson.NewObject("t", at, "line", `{"type":"text","timestamp":1765620000300,"sessionID":"`+sid+`","part":{"id":"p2","type":"text","text":"OpenCode JSON reply completed cleanly."}}`),
			pyjson.NewObject("t", at, "line", `{"type":"step_finish","timestamp":1765620000400,"sessionID":"`+sid+`","part":{"id":"p3","type":"step-finish","reason":"stop"}}`),
		)
		if got := lastAssistantText(s); got != "OpenCode JSON reply completed cleanly." {
			t.Fatalf("lastAssistantText = %q, want OpenCode JSON text", got)
		}
	})

	t.Run("claude 429 then opencode json without text", func(t *testing.T) {
		s := writeStdout(t,
			claude429,
			userContinue,
			pyjson.NewObject("t", at, "line", `{"type":"step_start","timestamp":1765620000100,"sessionID":"`+sid+`","part":{"id":"p1","type":"step-start"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_use","timestamp":1765620000200,"sessionID":"`+sid+`","part":{"id":"c1","tool":"bash","type":"tool","state":{"status":"completed","output":"ok"}}}`),
			pyjson.NewObject("t", at, "line", `{"type":"step_finish","timestamp":1765620000400,"sessionID":"`+sid+`","part":{"id":"p3","type":"step-finish","reason":"stop"}}`),
		)
		if got := lastAssistantText(s); got != "" {
			t.Fatalf("lastAssistantText = %q, want empty (must not leak stale 429)", got)
		}
	})

	t.Run("claude 429 directly followed by opencode json without input marker", func(t *testing.T) {
		s := writeStdout(t,
			claude429,
			pyjson.NewObject("t", at, "line", `{"type":"step_start","timestamp":1765620000100,"sessionID":"`+sid+`","part":{"id":"p1","type":"step-start"}}`),
			pyjson.NewObject("t", at, "line", `{"type":"tool_use","timestamp":1765620000200,"sessionID":"`+sid+`","part":{"id":"c1","tool":"bash","type":"tool","state":{"status":"completed","output":"ok"}}}`),
			pyjson.NewObject("t", at, "line", `{"type":"step_finish","timestamp":1765620000400,"sessionID":"`+sid+`","part":{"id":"p3","type":"step-finish","reason":"stop"}}`),
		)
		if got := lastAssistantText(s); got != "" {
			t.Fatalf("lastAssistantText = %q, want empty when OpenCode JSON starts without input row", got)
		}
	})

	t.Run("lastFailureText resets across input turn boundary", func(t *testing.T) {
		s := writeStdout(t,
			claude429,
			userContinue,
			pyjson.NewObject("t", at, "line", "OpenCode plain stdout line"),
		)
		if got := lastFailureText(s); got != "" {
			t.Fatalf("lastFailureText = %q, want empty across user input boundary", got)
		}
	})
}

func TestStreamTurnEndsWaiting(t *testing.T) {
	m := streamManager(t)
	s, err := m.Start(nil, pyjson.NewObject("platform", "claude", "prompt", "hello", "title", "WM-HOI"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	defer killSession(m, s)
	waitFor(t, "first turn", func() bool { return finishByID(m, s.ID).Outcome == "done" })
	if _, err := m.Steer(nil, s.ID, "ask: Still open: should I release 2.1.10?", nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "waiting turn", func() bool { return finishByID(m, s.ID).Outcome == "waiting" })
	f := finishByID(m, s.ID)
	if f.Busy || len(f.Questions) != 1 || f.Questions[0] != "should I release 2.1.10?" {
		t.Fatalf("waiting finish: %+v", f)
	}
}
