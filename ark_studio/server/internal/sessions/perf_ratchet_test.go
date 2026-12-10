// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func buildPerfRatchetMixedTranscript(nClaude, nAgy int) []byte {
	var b strings.Builder
	b.Grow((nClaude + nAgy) * 280)
	ts := "2026-12-09T10:00:00Z"
	conv := "11111111-2222-3333-4444-555555555555"
	for i := 0; i < nAgy; i++ {
		step, _ := json.Marshal(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": conv,
				"step_index":      i + 1,
				"state":           "DONE",
				"step_type":       "subagent",
				"tool_name":       "invoke_subagent",
				"tool_info": map[string]any{
					"name":       "invoke_subagent",
					"parameters": map[string]any{"Role": fmt.Sprintf("Worker %d", i), "TypeName": "research"},
					"output":     fmt.Sprintf("done %d %s", i, strings.Repeat("x", 80)),
				},
			},
		})
		line, _ := json.Marshal(map[string]any{"t": ts, "line": string(step)})
		b.Write(line)
		b.WriteByte('\n')
	}
	for i := 0; i < nClaude; i++ {
		ev, _ := json.Marshal(map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"id":      fmt.Sprintf("msg_%05d", i),
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("step %d %s", i, strings.Repeat("y", 120))}},
				"usage":   map[string]any{"input_tokens": 1000, "output_tokens": 50, "cache_read_input_tokens": 500},
			},
		})
		line, _ := json.Marshal(map[string]any{"t": "2026-12-09T12:00:00Z", "line": string(ev)})
		b.Write(line)
		b.WriteByte('\n')
	}
	return []byte(b.String())
}

// TestPerfRatchetBusyCachingAndProctreeBudget guards against the T-0532/T-0520
// regression where warm Busy() rescanned thousands of transcript items,
// re-reconciled historical Antigravity turns on non-Antigravity sessions, and
// re-read all /proc entries on every poll.
func TestPerfRatchetBusyCachingAndProctreeBudget(t *testing.T) {
	oldInspect := inspectProcTree
	defer func() { inspectProcTree = oldInspect }()
	inspectProcTree = func(int) proctreeSnapshot { return proctreeSnapshot{Supported: true} }

	m, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "stdout.jsonl"), buildPerfRatchetMixedTranscript(2000, 80), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Session{
		ID:     "s_perf_ratchet_mixed",
		Folder: folder,
		m:      m,
		proc:   &process{},
		Meta: pyjson.NewObject(
			"id", "s_perf_ratchet_mixed",
			"platform", "claude",
			"status", "running",
			"turn_state", "running",
			"last_activity_at", time.Now().UTC().Format(time.RFC3339),
		),
	}
	// &process{} has exited==false, so activeProcessLocked(s) is true.

	// 1) Cold pass builds cache and performs initial historical Antigravity reconciliation.
	_ = m.Busy(s)
	c := m.transcriptCacheFor(s.ID)
	c.mu.Lock()
	if c.b == nil || !c.b.seenAgy {
		c.mu.Unlock()
		t.Fatalf("expected mixed transcript fixture to trigger seenAgy=true")
	}
	if !c.busyValid || !c.agyReconciled {
		c.mu.Unlock()
		t.Fatalf("expected Busy() to populate busyStats cache and agyReconciled flag (busyValid=%v agyReconciled=%v)", c.busyValid, c.agyReconciled)
	}
	firstReconciledAt := c.agyReconciledAt
	c.mu.Unlock()

	// 2) Warm calls must hit busyStats cache and skip redundant Antigravity reconciliation.
	const warmRuns = 20
	t0 := time.Now()
	for i := 0; i < warmRuns; i++ {
		_ = m.Busy(s)
	}
	avgMs := float64(time.Since(t0).Microseconds()) / 1000.0 / warmRuns
	c.mu.Lock()
	afterReconciledAt := c.agyReconciledAt
	c.mu.Unlock()
	if !afterReconciledAt.Equal(firstReconciledAt) {
		t.Fatalf("warm Busy() on non-Antigravity session re-ran antigravityReconcileTranscript (%v -> %v)", firstReconciledAt, afterReconciledAt)
	}
	if avgMs > 5.0 {
		t.Fatalf("RATChET FAIL: warm Busy() avg=%.2fms exceeds 5.0ms ceiling (busyStats/reconcile cache regression)", avgMs)
	}
	t.Logf("perf ratchet: warm Busy() 20x avg=%.3fms (ceiling 5.0ms)", avgMs)

	// 3) On Linux, verify /proc snapshot caching keeps 10 consecutive inspections well under 200ms.
	if runtime.GOOS == "linux" {
		pid := os.Getpid()
		_ = inspectSessionProcessTree(pid) // warm cache
		tp := time.Now()
		for i := 0; i < 10; i++ {
			snap := inspectSessionProcessTree(pid)
			if !snap.Supported {
				t.Fatalf("expected Linux proctree Supported=true")
			}
		}
		durMs := float64(time.Since(tp).Microseconds()) / 1000.0
		if durMs > 200.0 {
			t.Fatalf("RATCHET FAIL: 10x inspectSessionProcessTree took %.1fms (ceiling 200ms); Linux /proc cache regressed", durMs)
		}
		t.Logf("perf ratchet: 10x cached Linux inspectSessionProcessTree=%.2fms (ceiling 200ms)", durMs)
	}
}
