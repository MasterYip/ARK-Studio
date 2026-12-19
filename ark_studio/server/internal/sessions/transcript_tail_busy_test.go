// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

// T-0541: a huge stdout.jsonl must not be rebuilt in full on every poll.
func TestReadNewEntriesTailsOversizedLog(t *testing.T) {
	oldTail := transcriptLiveTailBytes
	transcriptLiveTailBytes = 2048
	defer func() { transcriptLiveTailBytes = oldTail }()

	dir := t.TempDir()
	raw := buildPerfRatchetMixedTranscript(80, 0)
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Session{Folder: dir}
	entries, off, ok, tailFrom := readNewEntries(s, "stdout", 0)
	if !ok {
		t.Fatal("readNewEntries failed")
	}
	if tailFrom <= 0 {
		t.Fatalf("expected a tail read for a %d-byte log, got tailFrom=0", len(raw))
	}
	if len(entries) == 0 || len(entries) >= 80 {
		t.Fatalf("expected a bounded tail, got %d of 80 entries", len(entries))
	}
	if off <= tailFrom {
		t.Fatalf("new offset %d must be past the tail start %d", off, tailFrom)
	}
	end, _ := pyIntValue(entries[0].Value("_record_end"))
	if end <= tailFrom {
		t.Fatalf("first kept record ends at %d, not past tail start %d", end, tailFrom)
	}
}

func TestCachedTranscriptMarksTailTruncation(t *testing.T) {
	oldTail := transcriptLiveTailBytes
	transcriptLiveTailBytes = 4096
	defer func() { transcriptLiveTailBytes = oldTail }()

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	raw := buildPerfRatchetMixedTranscript(120, 0)
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_t0541_tail",
		Folder: dir,
		m:      m,
		proc:   &process{},
		Meta: pyjson.NewObject(
			"id", "s_t0541_tail",
			"platform", "claude",
			"status", "running",
			"turn_state", "running",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	tr, _ := m.cachedTranscript(s, TranscriptInput{SessionID: s.ID, Status: "running", Platform: "claude"}, "")
	if tr == nil || !pyjson.Truthy(tr.Value("truncated")) {
		t.Fatal("expected the oversized transcript reply to be marked truncated")
	}
	if tr.Value("log_path") == "" {
		t.Fatal("expected the truncated reply to name the full log path")
	}
}

// T-0541: Busy() must scan only a bounded tail, so a 150 MB session stays
// under the 50 ms acceptance ceiling.
func TestBusyWindowBoundsScan(t *testing.T) {
	oldWindow := busyScanWindow
	busyScanWindow = 200
	defer func() { busyScanWindow = oldWindow }()

	items := make([]*pyjson.Object, 50000)
	for i := range items {
		items[i] = pyjson.NewObject("type", "message", "role", "assistant", "text", "x")
	}
	items[len(items)-1] = pyjson.NewObject(
		"type", "tool", "name", "Bash", "status", "running",
		"input", pyjson.NewObject("command", "sleep 1", "run_in_background", true),
		"task", pyjson.NewObject("id", "t1", "status", "running", "background", true),
	)
	start := time.Now()
	stats := busyStatsFromItems(busyWindow(items))
	elapsed := time.Since(start)
	if elapsed > 50*time.Millisecond {
		t.Fatalf("windowed Busy scan took %v, over the 50ms ceiling", elapsed)
	}
	if stats.busy.Background != 1 {
		t.Fatalf("expected the recent background task to count, got %+v", stats.busy)
	}
}

// T-0541 acceptance: an oversized live transcript still answers a new line
// under 50 ms; the old code rescanned every item (~200 ms for 150 MB).
func TestBusyLargeTranscriptWarmUnder50ms(t *testing.T) {
	t.Parallel()
	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	lines := 30000
	if testing.Short() {
		lines = 4000
	}
	raw := buildPerfRatchetMixedTranscript(lines, 0)
	if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_t0541_large",
		Folder: dir,
		m:      m,
		proc:   &process{},
		Meta: pyjson.NewObject(
			"id", "s_t0541_large",
			"platform", "claude",
			"status", "running",
			"turn_state", "running",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	_ = m.Busy(s) // cold build over the whole log
	next := buildPerfRatchetMixedTranscript(1, 0)
	fh, err := os.OpenFile(filepath.Join(dir, "stdout.jsonl"), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fh.Write(next); err != nil {
		fh.Close()
		t.Fatal(err)
	}
	fh.Close()
	start := time.Now()
	_ = m.Busy(s)
	elapsed := time.Since(start)
	if elapsed > 50*time.Millisecond {
		t.Fatalf("warm Busy on a 30k-line transcript took %v, over the 50ms ceiling", elapsed)
	}
	t.Logf("warm Busy after append on %d-byte transcript: %v", len(raw), elapsed)
}

// T-0541 acceptance follow-up: the live tail must not touch the agent's own
// context.  ARK's stdout.jsonl is only the display transcript; a Claude
// session resumes through its native session id and its own JSONL.  This test
// checks the log is byte-identical after a truncated read and that the next
// stream recycle still passes --resume <native_session_id>.
func TestTranscriptTailDoesNotTouchAgentContext(t *testing.T) {
	m, argsFile := claudeLaunchManager(t, nil)
	s, err := m.Start(nil, pyjson.NewObject(
		"platform", "claude", "prompt", "turn one", "access_mode", "read_only",
	), "http://127.0.0.1:1", "alice")
	if err != nil {
		t.Fatal(err)
	}
	waitFor(t, "turn one waiting", func() bool { return m.IsActive(s) && m.streamTurnState(s) == "waiting" })
	native := strOr(metaOf(m, s, "native_session_id"))
	if native == "" {
		t.Fatal("fake Claude did not record a native session id")
	}
	logPath := filepath.Join(s.Folder, "stdout.jsonl")
	before, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	beforeSum := sha256.Sum256(before)

	oldTail := transcriptLiveTailBytes
	transcriptLiveTailBytes = 1 // force every read through the tail path
	defer func() { transcriptLiveTailBytes = oldTail }()
	page, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 5})
	if err != nil {
		t.Fatal(err)
	}
	if !pyjson.Truthy(page.Value("truncated")) {
		t.Fatal("expected the forced tail read to mark the page truncated")
	}
	after, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(after) != beforeSum {
		t.Fatal("the tail read changed stdout.jsonl; the display transcript must stay read-only")
	}
	if len(after) != len(before) {
		t.Fatalf("stdout.jsonl size changed from %d to %d", len(before), len(after))
	}

	// Recycle the stream (access-mode switch) so the next process resumes
	// natively.  The context comes from the CLI's own file, not the tail.
	if _, err := m.ContinueSession(nil, s.ID, "turn two", ContinueOptions{
		Actor: "alice", Platform: "claude", AccessMode: "full_access",
	}); err != nil {
		t.Fatalf("ContinueSession: %v", err)
	}
	waitFor(t, "turn two waiting", func() bool {
		return m.IsActive(s) && m.streamTurnState(s) == "waiting" && strOr(metaOf(m, s, "access_mode")) == "full_access"
	})
	if got := strOr(metaOf(m, s, "native_session_id")); got != native {
		t.Fatalf("native session id changed from %q to %q", native, got)
	}
	args := readFakeClaudeArgs(t, argsFile)
	if !hasFlagPair(args, "--resume", native) {
		t.Fatalf("turn two must resume the same native session %q, args=%v", native, args)
	}
}
