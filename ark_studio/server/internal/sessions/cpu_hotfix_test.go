// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func resetOutputTailCache() {
	outputTailCache.mu.Lock()
	outputTailCache.seq = 0
	outputTailCache.m = nil
	outputTailCache.mu.Unlock()
}

func TestOutputTailCacheLifecycleAndBound(t *testing.T) {
	resetOutputTailCache()
	t.Cleanup(resetOutputTailCache)

	dir := t.TempDir()
	path := filepath.Join(dir, "bg.log")
	content1 := "hello password=hunter2abc9\n"
	if err := os.WriteFile(path, []byte(content1), 0o600); err != nil {
		t.Fatal(err)
	}
	want1 := "hello password=[REDACTED:credential]\n"
	if got := outputTail(path); got != want1 {
		t.Fatalf("cold outputTail = %q, want %q", got, want1)
	}
	outputTailCache.mu.Lock()
	firstEntry, ok := outputTailCache.m[filepath.Clean(path)]
	firstSeq := firstEntry.usedAt
	outputTailCache.mu.Unlock()
	if !ok {
		t.Fatal("expected cache entry after cold outputTail")
	}

	// Cache hit bumps usedAt without changing entry contents.
	if got := outputTail(path); got != want1 {
		t.Fatalf("warm outputTail = %q, want %q", got, want1)
	}
	outputTailCache.mu.Lock()
	hitEntry := outputTailCache.m[filepath.Clean(path)]
	outputTailCache.mu.Unlock()
	if hitEntry.usedAt <= firstSeq {
		t.Fatalf("expected cache hit to advance LRU seq (%d -> %d)", firstSeq, hitEntry.usedAt)
	}

	// Append invalidates cache.
	content2 := content1 + "second line\n"
	if err := os.WriteFile(path, []byte(content2), 0o600); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Second)
	_ = os.Chtimes(path, future, future)
	want2 := want1 + "second line\n"
	if got := outputTail(path); got != want2 {
		t.Fatalf("after append outputTail = %q, want %q", got, want2)
	}

	// Truncate to empty invalidates cache.
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	future2 := future.Add(2 * time.Second)
	_ = os.Chtimes(path, future2, future2)
	if got := outputTail(path); got != "" {
		t.Fatalf("after truncate outputTail = %q, want empty", got)
	}

	// File removal evicts cache entry safely.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := outputTail(path); got != "" {
		t.Fatalf("after remove outputTail = %q, want empty", got)
	}
	outputTailCache.mu.Lock()
	_, stillCached := outputTailCache.m[filepath.Clean(path)]
	outputTailCache.mu.Unlock()
	if stillCached {
		t.Fatal("expected removed file to be evicted from outputTailCache")
	}

	// Non-regular path (directory) returns empty.
	if got := outputTail(dir); got != "" {
		t.Fatalf("directory outputTail = %q, want empty", got)
	}

	// Cache size stays bounded at outputTailCacheMax.
	for i := 0; i < outputTailCacheMax+40; i++ {
		p := filepath.Join(dir, fmt.Sprintf("f_%03d.log", i))
		if err := os.WriteFile(p, []byte("ok\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := outputTail(p); got != "ok\n" {
			t.Fatalf("outputTail(%s) = %q, want ok\\n", p, got)
		}
	}
	outputTailCache.mu.Lock()
	cacheLen := len(outputTailCache.m)
	_, oldestKept := outputTailCache.m[filepath.Clean(filepath.Join(dir, "f_000.log"))]
	outputTailCache.mu.Unlock()
	if cacheLen > outputTailCacheMax {
		t.Fatalf("outputTailCache grew to %d > %d", cacheLen, outputTailCacheMax)
	}
	if oldestKept {
		t.Fatal("expected oldest entry f_000.log to be evicted")
	}
}

func TestTranscriptPageThrottlesAgyReconcile(t *testing.T) {
	geminiDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", geminiDir)
	agyChildren = rolloutCache[agyChild]{}
	agyParentIndexes = rolloutCache[agyParentIndex]{}

	parent := "dddd0000-1111-4222-8333-444444440001"
	m := &Manager{sessions: map[string]*Session{}}
	s := newMatrixAgySession(t, m, parent)
	nowTS := time.Now().UTC().Format(time.RFC3339Nano)
	logLine := agyStepLine(parent, 1, "DONE", "tool", "run_command",
		map[string]any{"CommandLine": "echo hi"}, "hi")
	entry, _ := json.Marshal(map[string]any{"t": nowTS, "line": logLine})
	stdoutPath := filepath.Join(s.Folder, "stdout.jsonl")
	if err := os.WriteFile(stdoutPath, append(entry, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20}); err != nil {
		t.Fatal(err)
	}
	c := m.transcriptCacheFor(s.ID)
	c.mu.Lock()
	if !c.agyReconciled {
		c.mu.Unlock()
		t.Fatal("expected first TranscriptPage to run antigravityReconcileTranscript")
	}
	firstAt := c.agyReconciledAt
	firstOff := c.agyReconciledOutOff
	c.mu.Unlock()

	// Immediate second poll with unchanged stdout and status must be throttled.
	if _, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	secondAt := c.agyReconciledAt
	c.mu.Unlock()
	if !secondAt.Equal(firstAt) {
		t.Fatalf("expected second TranscriptPage to be throttled (%v -> %v)", firstAt, secondAt)
	}

	// Process exit bypasses throttle immediately.
	s.proc.exited.Store(true)
	if _, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	thirdAt := c.agyReconciledAt
	c.mu.Unlock()
	if !thirdAt.After(secondAt) {
		t.Fatalf("expected process exit to bypass throttle (%v -> %v)", secondAt, thirdAt)
	}

	// Appending stdout bypasses throttle immediately.
	line2 := agyStepLine(parent, 2, "DONE", "tool", "run_command",
		map[string]any{"CommandLine": "echo bye"}, "bye")
	entry2, _ := json.Marshal(map[string]any{"t": nowTS, "line": line2})
	f, err := os.OpenFile(stdoutPath, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.Write(append(entry2, '\n'))
	_ = f.Close()
	if _, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	fourthAt := c.agyReconciledAt
	fourthOff := c.agyReconciledOutOff
	c.mu.Unlock()
	if !fourthAt.After(thirdAt) || fourthOff <= firstOff {
		t.Fatalf("expected stdout append to bypass throttle (at %v -> %v, off %d -> %d)", thirdAt, fourthAt, firstOff, fourthOff)
	}

	// Expiring TTL bypasses throttle even without new stdout bytes.
	c.mu.Lock()
	c.agyReconciledAt = time.Now().Add(-agyBusyReconcileTTL - 50*time.Millisecond)
	expiredAt := c.agyReconciledAt
	c.mu.Unlock()
	if _, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20}); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	fifthAt := c.agyReconciledAt
	c.mu.Unlock()
	if !fifthAt.After(expiredAt.Add(agyBusyReconcileTTL)) {
		t.Fatalf("expected expired TTL to trigger reconcile (%v -> %v)", expiredAt, fifthAt)
	}
}

func TestAgyAllowChildRereadSkipsUnchangedWokenTerminalChild(t *testing.T) {
	geminiDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", geminiDir)
	agyChildren = rolloutCache[agyChild]{}

	child := "eeee0000-1111-4222-8333-444444440001"
	t0 := "2026-12-28T01:00:01Z"
	t1 := "2026-12-28T01:00:10Z"
	t2 := "2026-12-28T01:00:20Z"
	childLog := writeMatrixAgyChild(t, geminiDir, child,
		`{"step_index":0,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+t0+`","content":"init"}`,
		`{"step_index":1,"type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+t1+`","content":"done"}`,
	)
	task := pyjson.NewObject("status", "completed", "ended_at", t1)

	// Before first sync, reread must be allowed so agyChild learns size/modTime.
	if !agyAllowChildReread("completed", "", t2, childLog, child, "init", task) {
		t.Fatal("expected reread before initial child sync")
	}

	c := agyChildFor(childLog, child)
	c.mu.Lock()
	c.sync("init")
	c.mu.Unlock()

	// After sync with identical file and no activity past ended_at, skip reread.
	if agyAllowChildReread("completed", "", t2, childLog, child, "init", task) {
		t.Fatal("expected unchanged woken terminal child to skip reread")
	}

	// If child file grows (real wake activity), reread must be allowed again.
	appendMatrixLine(t, childLog, `{"step_index":2,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+t2+`","content":"wake"}`)
	if !agyAllowChildReread("completed", "", t2, childLog, child, "init", task) {
		t.Fatal("expected changed woken terminal child to allow reread")
	}

	// Even if another caller already synced the new line into agyChild, lastActiveAt > ended_at must allow reread.
	c.mu.Lock()
	c.sync("init")
	lastActive := c.lastActiveAt
	c.mu.Unlock()
	if !agyAllowChildReread("completed", "", t2, childLog, child, "init", task) {
		t.Fatal("expected already-synced child with activity after ended_at to allow reread")
	}
	if !strings.Contains(lastActive, t2) {
		t.Fatalf("unexpected lastActiveAt=%q, want %q", lastActive, t2)
	}
}

func TestTranscriptPageDetectsChildAppendWithinThrottleWindow(t *testing.T) {
	geminiDir := t.TempDir()
	t.Setenv("AGY_GEMINI_DIR", geminiDir)
	agyChildren = rolloutCache[agyChild]{}
	agyParentIndexes = rolloutCache[agyParentIndex]{}

	parent := "ffff0000-1111-4222-8333-444444440001"
	child := "ffff0000-1111-4222-8333-444444440002"
	t0 := time.Now().UTC().Format(time.RFC3339)
	t1 := time.Now().UTC().Add(time.Second).Format(time.RFC3339)

	childLog := writeMatrixAgyChild(t, geminiDir, child,
		`{"step_index":0,"type":"SYSTEM_MESSAGE","status":"DONE","created_at":"`+t0+`","content":"work"}`,
	)
	m := &Manager{sessions: map[string]*Session{}}
	s := newMatrixAgySession(t, m, parent)
	logLine := agyStepLine(parent, 1, "DONE", "tool", "invoke_subagent",
		map[string]any{"conversation_id": child, "log_uri": "file://" + childLog, "Role": "Alpha", "Prompt": "work"},
		"launched")
	entry, _ := json.Marshal(map[string]any{"t": t0, "line": logLine})
	if err := os.WriteFile(filepath.Join(s.Folder, "stdout.jsonl"), append(entry, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}

	p1, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20})
	if err != nil {
		t.Fatal(err)
	}
	sig1 := strOr(p1.Value("signature"))
	if b := m.Busy(s); b.Subagents != 1 {
		t.Fatalf("expected busy subagents=1 while child active, got %+v", b)
	}
	c := m.transcriptCacheFor(s.ID)
	c.mu.Lock()
	firstAt := c.agyReconciledAt
	c.mu.Unlock()

	// Unchanged poll inside TTL stays throttled.
	p2, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20, Known: sig1})
	if err != nil {
		t.Fatal(err)
	}
	if !pyjson.Truthy(p2.Value("unchanged")) {
		t.Fatalf("expected unchanged poll to report unchanged=true, got %v", p2)
	}
	c.mu.Lock()
	secondAt := c.agyReconciledAt
	c.mu.Unlock()
	if !secondAt.Equal(firstAt) {
		t.Fatalf("expected unchanged child poll to stay throttled (%v -> %v)", firstAt, secondAt)
	}

	// Appending DONE to only the child transcript MUST bypass throttle immediately.
	appendMatrixLine(t, childLog,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"`+t1+`","total_tokens":1800,"content":"Alpha done."}`)
	p3, err := m.TranscriptPage(s.ID, TranscriptOptions{Tail: 20, Known: sig1})
	if err != nil {
		t.Fatal(err)
	}
	if pyjson.Truthy(p3.Value("unchanged")) {
		t.Fatalf("expected child append within throttle window to return unchanged=false (sig=%s)", sig1)
	}
	sig3 := strOr(p3.Value("signature"))
	if sig3 == sig1 {
		t.Fatalf("expected signature to advance after child append (still %s)", sig1)
	}
	c.mu.Lock()
	thirdAt := c.agyReconciledAt
	c.mu.Unlock()
	if !thirdAt.After(secondAt) {
		t.Fatalf("expected child append to bypass throttle (%v -> %v)", secondAt, thirdAt)
	}
	if b := m.Busy(s); b.Subagents != 0 {
		t.Fatalf("expected busy subagents=0 after child completed, got %+v", b)
	}
}
