// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

type perfRatchetBaseline struct {
	CeilingsMS struct {
		MeBoardFresh14ProjP50MS float64 `json:"me_board_fresh_14proj_p50_ms"`
		MeBoard8xBurstWallMS    float64 `json:"me_board_8x_burst_wall_ms"`
		AgentUpdatesP50MS       float64 `json:"agent_updates_p50_ms"`
		AgentSessionsP50MS      float64 `json:"agent_sessions_p50_ms"`
		AgentContextP50MS       float64 `json:"agent_context_p50_ms"`
	} `json:"ceilings_ms"`
}

func loadPerfRatchetBaseline(t *testing.T) perfRatchetBaseline {
	t.Helper()
	var b perfRatchetBaseline
	b.CeilingsMS.MeBoardFresh14ProjP50MS = 250
	b.CeilingsMS.MeBoard8xBurstWallMS = 350
	b.CeilingsMS.AgentUpdatesP50MS = 60
	b.CeilingsMS.AgentSessionsP50MS = 60
	b.CeilingsMS.AgentContextP50MS = 150
	p := filepath.Join("..", "..", "..", "..", "scripts", "dev", "perf_ratchet_baseline.json")
	if raw, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(raw, &b)
	}
	return b
}

func writePerfMixedStdout(t *testing.T, path string, nClaude, nAgy int) {
	t.Helper()
	var sb strings.Builder
	conv := "11111111-2222-3333-4444-555555555555"
	for i := 0; i < nAgy; i++ {
		st, _ := json.Marshal(map[string]any{
			"event": "step_update",
			"step_update": map[string]any{
				"conversation_id": conv,
				"step_index":      i + 1,
				"state":           "DONE",
				"step_type":       "subagent",
				"tool_name":       "invoke_subagent",
				"tool_info":       map[string]any{"name": "invoke_subagent", "parameters": map[string]any{"Role": fmt.Sprintf("W%d", i)}, "output": "ok"},
			},
		})
		l, _ := json.Marshal(map[string]any{"t": "2026-12-09T10:00:00Z", "line": string(st)})
		sb.Write(l)
		sb.WriteByte('\n')
	}
	for i := 0; i < nClaude; i++ {
		ev, _ := json.Marshal(map[string]any{
			"type": "assistant",
			"message": map[string]any{
				"id":      fmt.Sprintf("msg_%04d", i),
				"role":    "assistant",
				"content": []map[string]any{{"type": "text", "text": fmt.Sprintf("step %d output", i)}},
				"usage":   map[string]any{"input_tokens": 1000, "output_tokens": 40, "cache_read_input_tokens": 400},
			},
		})
		l, _ := json.Marshal(map[string]any{"t": "2026-12-09T12:00:00Z", "line": string(ev)})
		sb.Write(l)
		sb.WriteByte('\n')
	}
	if err := os.WriteFile(path, []byte(sb.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

func p50ms(samples []time.Duration) float64 {
	cp := append([]time.Duration(nil), samples...)
	sort.Slice(cp, func(i, j int) bool { return cp[i] < cp[j] })
	return float64(cp[len(cp)/2].Microseconds()) / 1000.0
}

// TestPerfRatchetBoardAndAgentAPIs enforces latency ratchets on multi-project
// /api/me/board (14 projects), 8-way concurrent board singleflight, and
// /api/agent/v1/{updates,sessions,context} so regressions like T-0540 are
// caught in the consistency gate before deploy.
func TestPerfRatchetBoardAndAgentAPIs(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping wall-clock latency ratchet in -short mode")
	}
	base := loadPerfRatchetBaseline(t)
	app, firstPID := authDesktopApp(t)
	owner := sessionCookie(app, "owner")

	// Create 13 more projects (14 total) with active/review/decision units.
	projIDs := []string{firstPID}
	for i := 1; i < 14; i++ {
		r := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": fmt.Sprintf("PerfProj_%02d", i)}, owner), "create proj")
		pid, _ := r.body["id"].(string)
		if pid == "" {
			if p, _ := r.body["project"].(map[string]any); p != nil {
				pid, _ = p["id"].(string)
			}
		}
		projIDs = append(projIDs, pid)
	}
	tokR := mustOK(t, gpuCall(t, app, "POST", "/api/personal/agent-tokens", map[string]any{"label": "perf-ratchet", "scope": "write"}, owner), "token")
	tok, _ := tokR.body["token"].(string)
	if tok == "" {
		if it, _ := tokR.body["item"].(map[string]any); it != nil {
			tok, _ = it["token"].(string)
		}
	}
	if tok == "" {
		t.Fatalf("missing agent token in response: %v", tokR.body)
	}

	for _, pid := range projIDs {
		ah := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Project": pid}
		mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
			"type": "task", "title": "Active task " + pid, "status": "active", "body": "## goal\nwork",
		}, ah), "active task")
		mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
			"type": "artifact", "title": "Review artifact " + pid, "status": "review",
			"review_note": "Check [goal](#goal): perf ratchet artifact review note.", "body": "## goal\nartifact",
		}, ah), "review artifact")
		mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
			"type": "decision", "title": "Open decision " + pid, "status": "open", "body": "## Options\n- A\n- B",
		}, ah), "decision")
	}

	// Seed 3 sessions with large mixed-harness transcripts across projects 0..2.
	for i := 0; i < 3; i++ {
		h := sessionCookie(app, "owner")
		h["X-ARK-Project"] = projIDs[i]
		sr := gpuCall(t, app, "POST", "/api/agent-sessions", map[string]any{
			"platform": "echo",
			"prompt":   fmt.Sprintf("perf session %d", i),
			"title":    fmt.Sprintf("Perf Session %d", i),
		}, h)
		if sr.code == 200 || sr.code == 201 {
			sid, _ := sr.body["id"].(string)
			if sid == "" {
				if so, _ := sr.body["session"].(map[string]any); so != nil {
					sid, _ = so["id"].(string)
				}
			}
			if sid != "" {
				if s, err := app.Sessions.Get(sid); err == nil {
					writePerfMixedStdout(t, filepath.Join(s.Folder, "stdout.jsonl"), 1200, 40)
				}
			}
		}
	}

	ah0 := map[string]string{"Authorization": "Bearer " + tok, "X-ARK-Project": firstPID}
	// Warm caches once.
	mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, owner), "warm board")
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/updates", nil, ah0), "warm updates")
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/sessions", nil, ah0), "warm sessions")
	mustOK(t, gpuCall(t, app, "GET", "/api/agent/v1/context", nil, ah0), "warm context")

	measure := func(name, path string, hdr map[string]string, n int, ceilingMS float64) {
		t.Helper()
		var times []time.Duration
		for i := 0; i < n; i++ {
			t0 := time.Now()
			mustOK(t, gpuCall(t, app, "GET", path, nil, hdr), name)
			times = append(times, time.Since(t0))
		}
		got := p50ms(times)
		t.Logf("perf ratchet: %s p50=%.2fms (ceiling %.1fms)", name, got, ceilingMS)
		if raceEnabled() {
			// The race detector slows every memory access by an order of
			// magnitude; the official perf gate runs without -race.  Keep
			// exercising the endpoints, but do not enforce wall-clock ceilings.
			t.Logf("perf ratchet: %s wall-clock ceiling %.1fms not enforced under -race (T-0827)", name, ceilingMS)
			return
		}
		if got > ceilingMS {
			t.Fatalf("RATCHET FAIL: %s p50=%.2fms exceeds ceiling %.1fms", name, got, ceilingMS)
		}
	}

	measure("me_board_fresh_14proj", "/api/me/board?fresh=1", owner, 5, base.CeilingsMS.MeBoardFresh14ProjP50MS)
	measure("agent_updates", "/api/agent/v1/updates", ah0, 7, base.CeilingsMS.AgentUpdatesP50MS)
	measure("agent_sessions", "/api/agent/v1/sessions", ah0, 7, base.CeilingsMS.AgentSessionsP50MS)
	measure("agent_context", "/api/agent/v1/context", ah0, 5, base.CeilingsMS.AgentContextP50MS)

	// 8-way concurrent burst after cache invalidation verifies singleflight dedup.
	invalidateBoardCache()
	tBurst := time.Now()
	var wg sync.WaitGroup
	errs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := gpuCall(t, app, "GET", "/api/me/board", nil, owner)
			if r.code != 200 {
				errs <- fmt.Sprintf("status=%d raw=%s", r.code, r.raw)
			}
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Fatalf("burst board call failed: %s", e)
	}
	burstMS := float64(time.Since(tBurst).Microseconds()) / 1000.0
	t.Logf("perf ratchet: me_board_8x_burst wall=%.2fms (ceiling %.1fms)", burstMS, base.CeilingsMS.MeBoard8xBurstWallMS)
	if raceEnabled() {
		t.Logf("perf ratchet: me_board_8x_burst wall-clock ceiling %.1fms not enforced under -race (T-0827)", base.CeilingsMS.MeBoard8xBurstWallMS)
	} else if burstMS > base.CeilingsMS.MeBoard8xBurstWallMS {
		t.Fatalf("RATCHET FAIL: me_board_8x_burst wall=%.2fms exceeds ceiling %.1fms", burstMS, base.CeilingsMS.MeBoard8xBurstWallMS)
	}
}
