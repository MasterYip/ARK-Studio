// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"arkstudio/go/internal/compat/pyjson"
)

func TestHandoffPreservesBoundaryToolsAndAncestors(t *testing.T) {
	m := &Manager{}
	newSession := func(id string) *Session {
		s := &Session{ID: id, Folder: t.TempDir(), Meta: pyjson.NewObject("prompt", "original intake", "platform", "claude", "read_token", "original-private-token")}
		if err := os.Mkdir(s.Workspace(), 0700); err != nil {
			t.Fatal(err)
		}
		return s
	}
	parent, child, grandchild := newSession("parent"), newSession("child"), newSession("grandchild")
	toolResult := "old-tool-response " + strings.Repeat("审批", 8000) + " command-result-end"
	m.appendEvent(parent, "stdout", toolResult, "tool")
	m.appendEvent(parent, "stderr", "original-private-token error-tail", "")
	m.recordMedia(parent, []*pyjson.Object{pyjson.NewObject("kind", "text", "text", "attached text body")})
	if err := os.WriteFile(filepath.Join(parent.Workspace(), "photo.png"), []byte("image bytes"), 0600); err != nil {
		t.Fatal(err)
	}
	m.recordMedia(parent, []*pyjson.Object{pyjson.NewObject("kind", "media", "path", "photo.png")})
	seed, err := m.handoffContext(parent, child.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seed, "next_offset") || strings.Contains(seed, toolResult) {
		t.Fatal("long histories must be paged")
	}
	m.appendEvent(parent, "stdout", "after-fork", "input")
	children, err := m.handoffContext(child, grandchild.Folder)
	if err != nil || !strings.Contains(children, "next_offset") {
		t.Fatal(err)
	}
	attachment, err := os.ReadFile(filepath.Join(grandchild.Workspace(), "ARK-fork-media", "parent", "photo.png"))
	if err != nil || string(attachment) != "image bytes" {
		t.Fatal("missing inherited attachment", err)
	}
	var content strings.Builder
	for offset := int64(0); ; {
		page, err := HandoffPage(grandchild, "fork", offset)
		if err != nil {
			t.Fatal(err)
		}
		piece := strOr(page.Value("text"))
		if !utf8.ValidString(piece) {
			t.Fatal("page split a rune")
		}
		content.WriteString(piece)
		if page.Value("done") == true {
			break
		}
		offset = intOr(page.Value("next_offset"), 0)
	}
	for _, want := range []string{"original intake", toolResult, "error-tail", "attached text body"} {
		if !strings.Contains(content.String(), want) {
			t.Fatalf("snapshot missing %s", cutMarked(want, 30))
		}
	}
	for _, excluded := range []string{"after-fork", "original-private-token"} {
		if strings.Contains(content.String(), excluded) {
			t.Fatal("unexpected data", excluded)
		}
	}
	if _, err := HandoffPage(parent, "fork", 0); err == nil {
		t.Fatal("parent could read child's private snapshot")
	}
	if _, err := HandoffPage(child, "../meta.json", 0); err == nil {
		t.Fatal("accepted invalid snapshot name")
	}
	locals, err := filepath.Glob(filepath.Join(grandchild.Workspace(), "ARK-history-*.txt"))
	if err != nil || len(locals) != 1 {
		t.Fatal(locals, err)
	}
	b, err := os.ReadFile(locals[0])
	if err != nil || string(b) != content.String() {
		t.Fatal("workspace file differs from paged snapshot", err)
	}
}

func TestHandoffSwitchBoundsLargeStdoutAndSkipsBgTaskNoise(t *testing.T) {
	t.Parallel()
	m := &Manager{}
	s := &Session{
		ID:     "s_big_switch",
		Folder: t.TempDir(),
		Meta:   pyjson.NewObject("prompt", "initial big task", "platform", PlatformAntigravity, "read_token", "secret-rt"),
	}
	if err := os.Mkdir(s.Workspace(), 0700); err != nil {
		t.Fatal(err)
	}

	// Head conversation turn
	m.appendEvent(s, "stdout", "› early head decision", "input")
	m.appendEvent(s, "stdout", `{"event":"result","result":{"status":"SUCCESS","response":"early head reply"}}`, "")

	// Write > 6 MiB of stdout directly (mixing ark_agy_bg_task noise bursts and bulky tool output)
	fh, err := os.OpenFile(filepath.Join(s.Folder, "stdout.jsonl"), os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	bgLine := pyjson.Dumps(pyjson.NewObject(
		"t", "2026-12-08T10:00:01Z",
		"line", `{"event":"ark_agy_bg_task","conversation_id":"conv-1","task_id":"conv-1/task-1","description":"bg-noise-snapshot","status":"running","live":true}`,
	))
	bgLine = append(bgLine, '\n')
	bgCount, bulkRepeat, bulkCount := 2000, 120, 2500
	if testing.Short() {
		bgCount, bulkRepeat, bulkCount = 200, 600, 500
	}
	for i := 0; i < bgCount; i++ {
		if _, err := fh.Write(bgLine); err != nil {
			t.Fatal(err)
		}
	}
	bulkPayload := strings.Repeat("MIDDLE_TOOL_LOG_CHUNK_", bulkRepeat)
	bulkLine := pyjson.Dumps(pyjson.NewObject(
		"t", "2026-12-08T10:00:02Z",
		"line", `{"type":"user","message":{"content":[{"type":"tool_result","content":"`+bulkPayload+`"}]}}`,
	))
	bulkLine = append(bulkLine, '\n')
	for i := 0; i < bulkCount; i++ { // ~6.5 MiB
		if _, err := fh.Write(bulkLine); err != nil {
			t.Fatal(err)
		}
	}
	if err := fh.Close(); err != nil {
		t.Fatal(err)
	}

	// Tail conversation turn + user message literally mentioning ark_agy_bg_task
	m.appendEvent(s, "stdout", "› please inspect ark_agy_bg_task handling", "input")
	m.appendEvent(s, "stdout", "› latest tail decision", "input")
	m.appendEvent(s, "stdout", `{"event":"result","result":{"status":"SUCCESS","response":"latest tail reply"}}`, "")

	rawInfo, err := os.Stat(filepath.Join(s.Folder, "stdout.jsonl"))
	if err != nil || rawInfo.Size() < 6*1024*1024 {
		t.Fatalf("expected >6 MiB stdout fixture, got %v err=%v", rawInfo, err)
	}

	seed, err := m.handoffContext(s, s.Folder)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seed, "next_offset") {
		t.Fatalf("expected paged handoff seed, got %q", cutMarked(seed, 200))
	}
	switches, err := filepath.Glob(filepath.Join(s.Folder, "handoff-switch-*.txt"))
	if err != nil || len(switches) != 1 {
		t.Fatalf("expected 1 switch handoff file, got %v err=%v", switches, err)
	}
	fi, err := os.Stat(switches[0])
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > maxHandoffBytes+64*1024 {
		t.Fatalf("handoff-switch file not bounded: got %d bytes (limit %d)", fi.Size(), maxHandoffBytes)
	}
	data, err := os.ReadFile(switches[0])
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"early head decision",
		"latest tail decision",
		"latest tail reply",
		"please inspect ark_agy_bg_task handling",
		"omitted to bound handoff size",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("bounded handoff missing %q", want)
		}
	}
	if strings.Contains(text, "bg-noise-snapshot") {
		t.Fatal("ark_agy_bg_task telemetry snapshots should be skipped from handoff")
	}
}

func TestContinueSwitchDropsIncompatibleCarriedModel(t *testing.T) {
	t.Setenv("ARK_ANTIGRAVITY_ACP", "0")
	agy := echoPreset(PlatformAntigravity, "{model}", "{prompt}").Set("models", []any{"gemini-4-neon", "claude-opus-4-6"})
	claude := echoPreset("claude", "{model}", "{prompt}").Set("models", []any{"claude-sonnet-4-6", "claude-opus-4-6"})
	m, report := echoManager(t, agy, claude)

	s, err := m.Start(nil, pyjson.NewObject("platform", PlatformAntigravity, "model", "gemini-4-neon", "prompt", "turn 1"), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "turn 1 done", func() bool { return !m.IsActive(s) })
	_ = os.Remove(report)

	// Client switches to Claude while echoing previous session.model ("gemini-4-neon").
	if _, err := m.ContinueSession(nil, s.ID, "switch to claude", ContinueOptions{
		Platform: "claude",
		Model:    "gemini-4-neon",
		Actor:    "alice",
	}); err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "turn 2 done", func() bool { return !m.IsActive(s) })
	if got := strOr(m.MetaValue(s, "model")); got != "" {
		t.Fatalf("incompatible carried model should reset to empty, got %q", got)
	}
	_ = os.Remove(report)

	// Explicitly choosing a new custom relay model on switch is preserved.
	if _, err := m.ContinueSession(nil, s.ID, "switch back with custom model", ContinueOptions{
		Platform: PlatformAntigravity,
		Model:    "my-custom-relay",
		Actor:    "alice",
	}); err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "turn 3 done", func() bool { return !m.IsActive(s) })
	if got := strOr(m.MetaValue(s, "model")); got != "my-custom-relay" {
		t.Fatalf("explicit custom model should be kept, got %q", got)
	}
	_ = os.Remove(report)

	// Carrying a model supported by BOTH platforms ("claude-opus-4-6") preserves it.
	m.SetMeta(s, "model", "claude-opus-4-6")
	if _, err := m.ContinueSession(nil, s.ID, "switch with shared model", ContinueOptions{
		Platform: "claude",
		Model:    "claude-opus-4-6",
		Actor:    "alice",
	}); err != nil {
		t.Fatal(err)
	}
	readReport(t, report)
	waitFor(t, "turn 4 done", func() bool { return !m.IsActive(s) })
	if got := strOr(m.MetaValue(s, "model")); got != "claude-opus-4-6" {
		t.Fatalf("compatible shared model should be kept, got %q", got)
	}
}
