// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"arkstudio/go/internal/api"
	"arkstudio/go/internal/api/apitest"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

func buildDirtyIncident331Content(targetRunes int) string {
	phrase := "后台任务记录已清理，我查一下 ARK 侧的实现逻辑。\n\n\n\n"
	trimmedPhrase := "后台任务记录已清理，我查一下 ARK 侧的实现逻辑。"
	phraseRunes := utf8.RuneCountInString(phrase)
	trimmedRunes := utf8.RuneCountInString(trimmedPhrase)
	reps := (targetRunes - trimmedRunes) / phraseRunes
	var b strings.Builder
	b.Grow(reps*len(phrase) + len(trimmedPhrase) + 64)
	used := reps*phraseRunes + trimmedRunes
	if rem := targetRunes - used; rem > 0 {
		if rem == 1 {
			b.WriteString("头")
		} else {
			b.WriteString(strings.Repeat("头", rem-1))
			b.WriteByte('\n')
		}
	}
	for i := 0; i < reps; i++ {
		b.WriteString(phrase)
	}
	// End with non-whitespace so chat.CleanMessage preserves the exact 444,038 rune count.
	b.WriteString(trimmedPhrase)
	return b.String()
}

func openTestProject(t *testing.T) *project.Project {
	t.Helper()
	dir := t.TempDir()
	manifest := store.NewManifest(pyjson.NewObject("id", "p1", "name", "Demo"))
	s, err := store.Open(dir, manifest, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return &project.Project{Path: dir, Manifest: manifest, Store: s}
}

func TestAppendChatMessageSanitizesOversizedAssistantContent(t *testing.T) {
	p := openTestProject(t)
	h := &Handlers{}
	ctx := context.Background()

	dirty := buildDirtyIncident331Content(444_038)
	if got := utf8.RuneCountInString(dirty); got != 444_038 {
		t.Fatalf("expected 444038 runes, got %d", got)
	}

	stored, err := h.appendChatMessage(ctx, p, "alice", "assistant", dirty, nil, nil)
	if err != nil {
		t.Fatalf("appendChatMessage failed: %v", err)
	}
	gotContent := pyjson.Str(stored.Value("content"))
	if n := utf8.RuneCountInString(gotContent); n > chat.MaxStoredChatRunes {
		t.Fatalf("stored content exceeded MaxStoredChatRunes (%d): got %d runes", chat.MaxStoredChatRunes, n)
	}
	meta, ok := stored.Value("meta").(*pyjson.Object)
	if !ok || meta == nil {
		t.Fatalf("expected non-nil meta on sanitized stored row")
	}
	if !pyjson.Truthy(meta.Value("truncated")) {
		t.Fatalf("expected meta.truncated=true, got %v", meta.Value("truncated"))
	}
	if orig, ok := meta.Value("original_chars").(int64); !ok || orig != 444_038 {
		t.Fatalf("expected meta.original_chars=444038, got %v (%T)", meta.Value("original_chars"), meta.Value("original_chars"))
	}

	// Verify non-repeating oversized assistant content (> MaxStoredChatRunes) is also truncated <= cap.
	var unique strings.Builder
	for i := 0; utf8.RuneCountInString(unique.String()) < 150_000; i++ {
		unique.WriteString("entry-")
		unique.WriteString(strings.Repeat("x", 10))
		unique.WriteString(string(rune('A'+(i%26))) + string(rune('a'+((i/26)%26))) + " ")
	}
	uniqueText := string([]rune(unique.String())[:150_000])
	stored2, err := h.appendChatMessage(ctx, p, "alice", "assistant", uniqueText, nil, pyjson.NewObject("source", "test"))
	if err != nil {
		t.Fatalf("appendChatMessage (unique) failed: %v", err)
	}
	if n := utf8.RuneCountInString(pyjson.Str(stored2.Value("content"))); n > chat.MaxStoredChatRunes {
		t.Fatalf("stored non-repeating content exceeded MaxStoredChatRunes: got %d", n)
	}
	meta2 := stored2.Value("meta").(*pyjson.Object)
	if !pyjson.Truthy(meta2.Value("truncated")) || meta2.Value("original_chars") != int64(150_000) {
		t.Fatalf("unexpected meta2: %s", pyjson.Dumps(meta2))
	}

	// Verify normal assistant message is untouched.
	normal, err := h.appendChatMessage(ctx, p, "alice", "assistant", "hello normal reply", nil, pyjson.NewObject())
	if err != nil {
		t.Fatal(err)
	}
	if pyjson.Str(normal.Value("content")) != "hello normal reply" {
		t.Fatalf("normal message altered: %q", pyjson.Str(normal.Value("content")))
	}
	if normal.Value("meta").(*pyjson.Object).Has("truncated") {
		t.Fatalf("normal message should not have meta.truncated")
	}
}

func TestChatGetSanitizesPreSeededDirtyRowWithoutMutatingDB(t *testing.T) {
	p := openTestProject(t)
	ctx := context.Background()

	// Pre-seed normal messages and a 444,038-char dirty row directly into store (bypassing appendChatMessage).
	if _, err := p.Store.AddChat(ctx, "user", "normal question", nil, pyjson.NewObject(), "alice"); err != nil {
		t.Fatal(err)
	}
	dirty := buildDirtyIncident331Content(444_038)
	if got := utf8.RuneCountInString(dirty); got != 444_038 {
		t.Fatalf("expected 444038 runes, got %d", got)
	}
	if _, err := p.Store.AddChat(ctx, "assistant", dirty, nil, pyjson.NewObject(), "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Store.AddChat(ctx, "assistant", "normal follow-up reply", nil, pyjson.NewObject(), "alice"); err != nil {
		t.Fatal(err)
	}

	h := &Handlers{
		Effective:       func(api.Ctx) (*pyjson.Object, error) { return pyjson.NewObject(), nil },
		EffectivePublic: func(api.Ctx) (*pyjson.Object, error) { return pyjson.NewObject(), nil },
	}
	c := &apitest.Ctx{
		Ctx:     ctx,
		Project: p,
		User:    "alice",
	}
	handled, err := h.Get(c, "/api/chat")
	if err != nil || !handled {
		t.Fatalf("GET /api/chat failed: handled=%v err=%v", handled, err)
	}
	if c.Sent == nil {
		t.Fatalf("expected OK response body")
	}
	msgs, ok := c.Sent.Value("messages").([]any)
	if !ok || len(msgs) != 3 {
		t.Fatalf("expected 3 messages, got %d", len(msgs))
	}

	// Message 0: normal user message stays intact.
	m0 := msgs[0].(*pyjson.Object)
	if pyjson.Str(m0.Value("content")) != "normal question" {
		t.Fatalf("normal user message altered: %q", pyjson.Str(m0.Value("content")))
	}
	if m0.Value("meta").(*pyjson.Object).Has("display_truncated") {
		t.Fatalf("normal user message should not have display_truncated")
	}

	// Message 1: dirty 444,038-char row delivered <= MaxDeliveredChatRunes with display_truncated + original_chars.
	m1 := msgs[1].(*pyjson.Object)
	delivered := pyjson.Str(m1.Value("content"))
	if n := utf8.RuneCountInString(delivered); n > chat.MaxDeliveredChatRunes {
		t.Fatalf("delivered dirty message exceeded MaxDeliveredChatRunes (%d): got %d runes", chat.MaxDeliveredChatRunes, n)
	}
	meta1 := m1.Value("meta").(*pyjson.Object)
	if !pyjson.Truthy(meta1.Value("display_truncated")) {
		t.Fatalf("expected meta.display_truncated=true, got %v", meta1.Value("display_truncated"))
	}
	if orig, ok := meta1.Value("original_chars").(int64); !ok || orig != 444_038 {
		t.Fatalf("expected meta.original_chars=444038, got %v (%T)", meta1.Value("original_chars"), meta1.Value("original_chars"))
	}

	// Message 2: normal assistant message stays intact.
	m2 := msgs[2].(*pyjson.Object)
	if pyjson.Str(m2.Value("content")) != "normal follow-up reply" {
		t.Fatalf("normal assistant message altered: %q", pyjson.Str(m2.Value("content")))
	}
	if m2.Value("meta").(*pyjson.Object).Has("display_truncated") {
		t.Fatalf("normal assistant message should not have display_truncated")
	}

	// Confirm GET /api/chat never mutated the underlying database row.
	user := "alice"
	rawRows, err := p.Store.ChatHistory(ctx, 0, &user, false)
	if err != nil {
		t.Fatal(err)
	}
	if got := utf8.RuneCountInString(pyjson.Str(rawRows[1].Value("content"))); got != 444_038 {
		t.Fatalf("expected DB row untouched (444038 runes), got %d", got)
	}
}

func TestApplyGuardMetaCopiesFlags(t *testing.T) {
	meta := pyjson.NewObject()
	applyGuardMeta(meta, pyjson.NewObject("repetition_guard", true, "answer_truncated", false))
	if !pyjson.Truthy(meta.Value("repetition_guard")) || meta.Has("answer_truncated") {
		t.Fatalf("unexpected meta after repetition_guard: %s", pyjson.Dumps(meta))
	}
	meta2 := pyjson.NewObject()
	applyGuardMeta(meta2, pyjson.NewObject("answer_truncated", true))
	if !pyjson.Truthy(meta2.Value("answer_truncated")) || meta2.Has("repetition_guard") {
		t.Fatalf("unexpected meta after answer_truncated: %s", pyjson.Dumps(meta2))
	}
}
