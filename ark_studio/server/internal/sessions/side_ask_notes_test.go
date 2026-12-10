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

func newTestSessionForNotes(t *testing.T) (*Manager, *Session) {
	t.Helper()
	root := t.TempDir()
	m := &Manager{sessions: map[string]*Session{}}
	id := "s_20261209testnote"
	folder := filepath.Join(root, id)
	if err := os.MkdirAll(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	meta := pyjson.NewObject(
		"id", id,
		"title", "Long Training Session",
		"platform", "claude",
		"model", "claude-sonnet-4",
		"status", "stopped",
		"cwd", root,
	)
	s := &Session{ID: id, Folder: folder, Meta: meta}
	m.mu.Lock()
	m.sessions[id] = s
	m.saveLocked(s)
	m.mu.Unlock()
	return m, s
}

func TestPendingNotesZeroWakeupAndIdempotency(t *testing.T) {
	m, s := newTestSessionForNotes(t)

	// Append first note with idempotency key.
	n1, dup, err := m.AppendNote(s.ID, PendingNote{
		Author:         "s_parent",
		Kind:           "fyi",
		Unit:           "T-0518",
		Body:           "Use checkpoint epoch-12 instead of epoch-10.",
		IdempotencyKey: "k-ckpt-12",
	})
	if err != nil {
		t.Fatal(err)
	}
	if dup {
		t.Fatalf("first delivery should not be deduplicated")
	}
	if strOr(n1.Value("id")) == "" {
		t.Fatalf("expected generated note id")
	}

	// Duplicate delivery with same idempotency key must deduplicate.
	_, dup2, err := m.AppendNote(s.ID, PendingNote{
		Author:         "s_parent",
		Body:           "Use checkpoint epoch-12 instead of epoch-10.",
		IdempotencyKey: "k-ckpt-12",
	})
	if err != nil {
		t.Fatal(err)
	}
	if !dup2 {
		t.Fatalf("second delivery with same idempotency_key must deduplicate")
	}

	// Append second note without key, verify count is 2 and session is NOT active/woken.
	n2, dup3, err := m.AppendNote(s.ID, PendingNote{
		Author: "MasterYip",
		Body:   "Also keep batch_size=32.",
	})
	if err != nil || dup3 {
		t.Fatalf("unexpected err=%v dup=%v", err, dup3)
	}
	if m.IsActive(s) {
		t.Fatalf("AppendNote must never wake the session")
	}
	notes, err := m.ListNotes(s.ID)
	if err != nil || len(notes) != 2 {
		t.Fatalf("expected 2 pending notes, got %d (err=%v)", len(notes), err)
	}

	// Delete second note.
	removed, err := m.DeleteNote(s.ID, strOr(n2.Value("id")))
	if err != nil || !removed {
		t.Fatalf("expected note deletion to succeed, removed=%v err=%v", removed, err)
	}

	// ConsumePendingNotes attaches remaining note on next real wake and clears queue.
	merged, count := m.ConsumePendingNotes(s, "Proceed with validation.")
	if count != 1 {
		t.Fatalf("expected 1 consumed note, got %d", count)
	}
	if !strings.Contains(merged, "ARK ATTACHED NOTES (1)") ||
		!strings.Contains(merged, "epoch-12") ||
		!strings.Contains(merged, "Proceed with validation.") {
		t.Fatalf("unexpected merged prompt:\n%s", merged)
	}

	// After consumption, queue is empty, but idempotency key still prevents re-delivery!
	notesAfter, _ := m.ListNotes(s.ID)
	if len(notesAfter) != 0 {
		t.Fatalf("expected 0 pending notes after consume, got %d", len(notesAfter))
	}
	_, dupAfterConsume, err := m.AppendNote(s.ID, PendingNote{
		Body:           "Retry after consume",
		IdempotencyKey: "k-ckpt-12",
	})
	if err != nil || !dupAfterConsume {
		t.Fatalf("expected idempotency key to remain deduplicated after consume, dup=%v err=%v", dupAfterConsume, err)
	}
}

func TestSideAskPersistenceAndSnapshot(t *testing.T) {
	m, s := newTestSessionForNotes(t)

	// SideAskSnapshot must work without modifying session status or stdout.jsonl.
	snap, err := m.SideAskSnapshot(s.ID, 8000)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.SnapshotText, "Long Training Session") {
		t.Fatalf("expected title in snapshot, got: %s", snap.SnapshotText)
	}
	prompt := SideAskSystemPrompt(snap.SnapshotText)
	if !strings.Contains(prompt, "You have NO tools") {
		t.Fatalf("system prompt must forbid tool claims")
	}

	// Persist and list side-ask records.
	rec, all, err := m.AppendSideAsk(s.ID, SideAskRecord{
		Author:        "MasterYip",
		Question:      "What checkpoint is it using?",
		Answer:        "The transcript has not started training yet.",
		Model:         "deepseek-chat",
		SessionStatus: snap.Status,
	})
	if err != nil || len(all) != 1 || rec.ID == "" {
		t.Fatalf("AppendSideAsk failed: rec=%+v len=%d err=%v", rec, len(all), err)
	}
	if m.SideAskCount(s) != 1 {
		t.Fatalf("expected SideAskCount=1, got %d", m.SideAskCount(s))
	}
	if err := m.ClearSideAsks(s.ID); err != nil {
		t.Fatal(err)
	}
	if m.SideAskCount(s) != 0 {
		t.Fatalf("expected SideAskCount=0 after clear")
	}
}
