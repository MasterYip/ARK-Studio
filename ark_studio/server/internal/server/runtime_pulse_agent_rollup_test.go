// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
)

func writeRollupSession(t *testing.T, root, id string, meta map[string]any, stdoutLines []map[string]any) {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, ok := meta["id"]; !ok {
		meta["id"] = id
	}
	raw, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if len(stdoutLines) > 0 {
		var buf []byte
		for _, entry := range stdoutLines {
			b, err := json.Marshal(entry)
			if err != nil {
				t.Fatal(err)
			}
			buf = append(buf, b...)
			buf = append(buf, '\n')
		}
		if err := os.WriteFile(filepath.Join(dir, "stdout.jsonl"), buf, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRuntimePulseAgentChildRollupAndTokenSeries(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	created := homeCreate(t, app, "RollupProj", "")
	pid := created.ID()
	proj := map[string]any{"id": pid, "name": "RollupProj"}

	now := clock.Now().UTC().Truncate(time.Minute)
	tMinus35 := now.Add(-35 * time.Minute).Format(time.RFC3339)
	tMinus20 := now.Add(-20 * time.Minute).Format(time.RFC3339)
	tMinus10 := now.Add(-10 * time.Minute).Format(time.RFC3339)
	tMinus3 := now.Add(-3 * time.Minute).Format(time.RFC3339)
	tMinus1 := now.Add(-1 * time.Minute).Format(time.RFC3339)

	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")

	// Main session 1: idle parent with 2 turns in stdout.jsonl + native subagent tokens (deduplicated)
	// plus an active child (parent_id) + grandchild (side_chat_of) + forked child (forked_from).
	writeRollupSession(t, sessRoot, "s_main000001", map[string]any{
		"title":            "Main Alpha",
		"platform":         "claude",
		"agent":            "claude",
		"model":            "claude-opus",
		"status":           "stopped",
		"project":          proj,
		"created_at":       tMinus35,
		"last_activity_at": tMinus20,
		"usage": map[string]any{
			"input_tokens":            1000,
			"output_tokens":           500,
			"cache_read_input_tokens": 150,
			"total_tokens":            1650,
			"subagent_tokens":         800,
		},
	}, []map[string]any{
		{"t": tMinus35, "line": `{"type":"result","result":"ok","usage":{"input_tokens":400,"output_tokens":200,"cache_read_input_tokens":100}}`},
		{"t": tMinus20, "line": `{"type":"result","result":"done","usage":{"input_tokens":600,"output_tokens":300,"cache_read_input_tokens":50}}`},
		// Claude native subagent: child message (500) + task_progress (600) + tool_use_result (800) => total delta 800 (no double count).
		{"t": tMinus20, "line": `{"type":"system","subtype":"task_started","task_id":"tk1","tool_use_id":"call_sub1"}`},
		{"t": tMinus20, "line": `{"type":"assistant","parent_tool_use_id":"call_sub1","message":{"usage":{"input_tokens":300,"output_tokens":200},"content":[{"type":"text","text":"working"}]}}`},
		{"t": tMinus20, "line": `{"type":"system","subtype":"task_progress","task_id":"tk1","usage":{"total_tokens":600}}`},
		{"t": tMinus20, "line": `{"type":"user","tool_use_result":{"totalTokens":800},"message":{"content":[{"type":"tool_result","tool_use_id":"call_sub1","content":"done"}]}}`},
	})

	// Direct child (parent_id -> s_main000001), currently running!
	writeRollupSession(t, sessRoot, "s_child00001", map[string]any{
		"title":            "Child Worker",
		"platform":         "claude",
		"status":           "stopped",
		"parent_id":        "s_main000001",
		"relation":         "subagent",
		"depth":            1,
		"project":          proj,
		"created_at":       tMinus10,
		"last_activity_at": tMinus1,
		"usage": map[string]any{
			"input_tokens":  2000,
			"output_tokens": 1000,
			"total_tokens":  3000,
		},
	}, []map[string]any{
		{"t": tMinus10, "line": `{"type":"result","result":"part1","usage":{"input_tokens":1200,"output_tokens":600}}`},
		{"t": tMinus1, "line": `{"type":"result","result":"part2","usage":{"input_tokens":800,"output_tokens":400}}`},
	})

	// Grandchild via side_chat_of -> s_child00001 (must roll all the way up to s_main000001!)
	writeRollupSession(t, sessRoot, "s_grand00001", map[string]any{
		"title":            "Side Chat Grandchild",
		"platform":         "codex",
		"status":           "stopped",
		"side_chat_of":     "s_child00001",
		"relation":         "side_chat",
		"depth":            2,
		"project":          proj,
		"created_at":       tMinus3,
		"last_activity_at": tMinus3,
		"usage": map[string]any{
			"input_tokens":  400,
			"output_tokens": 100,
			"total_tokens":  500,
		},
	}, []map[string]any{
		{"t": tMinus3, "line": `{"type":"turn.completed","usage":{"input_tokens":400,"output_tokens":100}}`},
	})

	// Forked child via forked_from -> s_main000001 with meta usage only (no stdout.jsonl -> fallback bucket!).
	writeRollupSession(t, sessRoot, "s_fork000001", map[string]any{
		"title":            "Forked Branch",
		"platform":         "gemini",
		"status":           "stopped",
		"forked_from":      "s_main000001",
		"relation":         "fork",
		"depth":            1,
		"project":          proj,
		"created_at":       tMinus10,
		"last_activity_at": tMinus10,
		"usage": map[string]any{
			"input_tokens":  300,
			"output_tokens": 100,
			"total_tokens":  400,
		},
	}, nil)

	// Main session 2: waiting on approval while its child is running => root MUST stay "waiting"!
	writeRollupSession(t, sessRoot, "s_main000002", map[string]any{
		"title":            "Approval Gate",
		"platform":         "claude",
		"status":           "waiting_approval",
		"project":          proj,
		"created_at":       tMinus20,
		"last_activity_at": tMinus10,
		"usage": map[string]any{
			"input_tokens":  900,
			"output_tokens": 300,
			"total_tokens":  1200,
		},
	}, []map[string]any{
		{"t": tMinus10, "line": `{"type":"result","result":"need ok","usage":{"input_tokens":900,"output_tokens":300}}`},
	})
	writeRollupSession(t, sessRoot, "s_child00002", map[string]any{
		"title":            "Child Under Approval",
		"platform":         "claude",
		"status":           "stopped",
		"parent_id":        "s_main000002",
		"project":          proj,
		"created_at":       tMinus3,
		"last_activity_at": tMinus3,
		"usage": map[string]any{
			"input_tokens":  200,
			"output_tokens": 100,
			"total_tokens":  300,
		},
	}, nil)

	// Cycle pair: s_cycle00001 <-> s_cycle00002 (must terminate cleanly without dropping either!).
	writeRollupSession(t, sessRoot, "s_cycle00001", map[string]any{
		"title":            "Cycle Root",
		"platform":         "claude",
		"status":           "stopped",
		"parent_id":        "s_cycle00002",
		"project":          proj,
		"created_at":       tMinus20,
		"last_activity_at": tMinus20,
		"usage":            map[string]any{"input_tokens": 100, "output_tokens": 50, "total_tokens": 150},
	}, nil)
	writeRollupSession(t, sessRoot, "s_cycle00002", map[string]any{
		"title":            "Cycle Child",
		"platform":         "claude",
		"status":           "stopped",
		"parent_id":        "s_cycle00001",
		"project":          proj,
		"created_at":       tMinus10,
		"last_activity_at": tMinus10,
		"usage":            map[string]any{"input_tokens": 50, "output_tokens": 50, "total_tokens": 100},
	}, nil)

	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	// Mark child sessions running after Open (Open stops non-relayed sessions on load).
	for _, id := range []string{"s_child00001", "s_child00002"} {
		s, err := mgr.Get(id)
		if err != nil {
			t.Fatal(err)
		}
		mgr.SetMeta(s, "status", "running", "last_activity_at", tMinus1)
	}
	app.Sessions = mgr

	// 1. Verify Brief() includes lineage fields.
	briefByID := map[string]*pyjson.Object{}
	for _, b := range mgr.Brief() {
		briefByID[pyjson.Str(b.Value("id"))] = b
	}
	if pyjson.Str(briefByID["s_child00001"].Value("parent_id")) != "s_main000001" ||
		pyjson.Str(briefByID["s_child00001"].Value("relation")) != "subagent" ||
		int64Of(briefByID["s_child00001"].Value("depth")) != 1 {
		t.Fatalf("Brief() missing lineage fields on child: %v", briefByID["s_child00001"])
	}
	if pyjson.Str(briefByID["s_grand00001"].Value("side_chat_of")) != "s_child00001" ||
		pyjson.Str(briefByID["s_fork000001"].Value("forked_from")) != "s_main000001" {
		t.Fatalf("Brief() missing side_chat_of/forked_from")
	}

	// 2. Verify runtime_pulse rolls up all descendants into main session groups!
	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview")
	pulse := ov.body["runtime_pulse"].(map[string]any)
	agents := pulse["agents"].(map[string]any)

	// 3 main session groups: s_main000001 (running via child), s_main000002 (waiting on approval), s_cycle00001 (done).
	if agents["total"] != float64(3) {
		t.Fatalf("expected 3 rolled-up main groups, got %v (agents=%v)", agents["total"], agents)
	}
	if agents["running"] != float64(1) || agents["waiting"] != float64(1) {
		t.Fatalf("expected running=1 waiting=1, got running=%v waiting=%v", agents["running"], agents["waiting"])
	}
	// Aggregate subagents_running across s_main000001 (1 running child) + s_main000002 (1 running child) = 2!
	if agents["subagents_running"] != float64(2) || agents["bg_tasks_running"] != float64(0) {
		t.Fatalf("expected agents.subagents_running=2 bg_tasks_running=0, got sub=%v bg=%v", agents["subagents_running"], agents["bg_tasks_running"])
	}

	items := agents["items"].([]any)
	byID := map[string]map[string]any{}
	for _, raw := range items {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}

	m1 := byID["s_main000001"]
	if m1 == nil {
		t.Fatalf("missing s_main000001 in agents.items: %v", items)
	}
	if m1["state"] != "running" {
		t.Fatalf("expected s_main000001 state=running (child is running), got %v", m1["state"])
	}
	if m1["child_sessions"] != float64(3) || m1["child_sessions_running"] != float64(1) {
		t.Fatalf("expected child_sessions=3, child_sessions_running=1, got %v / %v", m1["child_sessions"], m1["child_sessions_running"])
	}
	if m1["subagents_running"] != float64(1) {
		t.Fatalf("expected subagents_running=1, got %v", m1["subagents_running"])
	}
	// Total rolled-up tokens: main (1650 incl. 150 cache_read + 800 subagent) + child (3000) + grand (500) + fork (400) = 6350!
	if m1["tokens"] != float64(6350) {
		t.Fatalf("expected rolled-up tokens=6350, got %v", m1["tokens"])
	}
	if m1["last_at"] != tMinus1 {
		t.Fatalf("expected rolled-up last_at=%s (from child), got %v", tMinus1, m1["last_at"])
	}
	if _, hasColor := m1["color_index"]; !hasColor {
		t.Fatalf("missing color_index on agents.items entry")
	}

	m2 := byID["s_main000002"]
	if m2 == nil || m2["state"] != "waiting" || m2["child_sessions"] != float64(1) || m2["child_sessions_running"] != float64(1) {
		t.Fatalf("approval-waiting root must stay waiting even with running child: %v", m2)
	}
	if m2["tokens"] != float64(1500) {
		t.Fatalf("expected s_main000002 rolled-up tokens=1500, got %v", m2["tokens"])
	}

	cyc := byID["s_cycle00001"]
	if cyc == nil || cyc["child_sessions"] != float64(1) || cyc["tokens"] != float64(250) {
		t.Fatalf("cycle group should roll up cleanly to canonical root: %v", cyc)
	}

	// 3. Verify token_series.buckets (aggregate) and token_series.sessions (per-session multi-bucket curves).
	ts := pulse["token_series"].(map[string]any)
	aggBuckets := ts["buckets"].([]any)
	if len(aggBuckets) != 60 {
		t.Fatalf("expected 60 aggregate buckets, got %d", len(aggBuckets))
	}
	sessCurves := ts["sessions"].([]any)
	if len(sessCurves) != 3 {
		t.Fatalf("expected 3 per-session curves, got %d (%v)", len(sessCurves), sessCurves)
	}
	curveByID := map[string]map[string]any{}
	for _, raw := range sessCurves {
		m := raw.(map[string]any)
		curveByID[m["id"].(string)] = m
	}
	c1 := curveByID["s_main000001"]
	if c1 == nil {
		t.Fatalf("missing s_main000001 in token_series.sessions")
	}
	if c1["color_index"] != m1["color_index"] {
		t.Fatalf("color_index mismatch between agents.items (%v) and token_series.sessions (%v)", m1["color_index"], c1["color_index"])
	}
	if c1["tokens_1h"] != float64(6350) || c1["total_tokens"] != float64(6350) || c1["child_sessions"] != float64(3) {
		t.Fatalf("unexpected s_main000001 curve summary: %v", c1)
	}
	c1Buckets := c1["buckets"].([]any)
	if len(c1Buckets) != 60 {
		t.Fatalf("expected 60 buckets on session curve, got %d", len(c1Buckets))
	}
	nonZeroBuckets := 0
	var c1Sum float64
	for _, bv := range c1Buckets {
		v := bv.(float64)
		c1Sum += v
		if v > 0 {
			nonZeroBuckets++
		}
	}
	if nonZeroBuckets < 3 {
		t.Fatalf("expected real multi-bucket curve (>=3 non-zero buckets), got %d (%v)", nonZeroBuckets, c1Buckets)
	}
	if c1Sum != 6350 {
		t.Fatalf("sum of session buckets = %v, want 6350", c1Sum)
	}

	// Verify aggregate bucket totals equal sum across all per-session curves.
	for i := 0; i < 60; i++ {
		var sessSum float64
		for _, raw := range sessCurves {
			sessSum += raw.(map[string]any)["buckets"].([]any)[i].(float64)
		}
		aggTot := aggBuckets[i].(map[string]any)["total"].(float64)
		if aggTot != sessSum {
			t.Fatalf("bucket[%d] aggregate total=%v != sum(sessions)=%v", i, aggTot, sessSum)
		}
	}
}

func TestRuntimePulseTranscriptSubagentTokensAndBuckets(t *testing.T) {
	t.Parallel()
	// 1. Verify BuildTranscript deduplicates subagent_tokens across meta.totalTokens, task.total_tokens, child_tokens.
	lines := []*pyjson.Object{
		pyjson.NewObject("t", "2026-12-03T10:00:00Z", "line", `{"type":"assistant","uuid":"u1","session_id":"s1","message":{"content":[{"type":"tool_use","id":"call_a","name":"Agent","input":{"description":"Sub A"}}]}}`),
		pyjson.NewObject("t", "2026-12-03T10:00:05Z", "line", `{"type":"system","subtype":"task_progress","uuid":"u2","session_id":"s1","task_id":"t_a","tool_use_id":"call_a","usage":{"total_tokens":1230}}`),
		pyjson.NewObject("t", "2026-12-03T10:00:10Z", "line", `{"type":"assistant","uuid":"u3","session_id":"s1","parent_tool_use_id":"call_a","message":{"usage":{"input_tokens":1500,"output_tokens":500},"content":[{"type":"text","text":"sub progress"}]}}`),
		pyjson.NewObject("t", "2026-12-03T10:00:15Z", "line", `{"type":"user","uuid":"u4","session_id":"s1","tool_use_result":{"totalTokens":2570},"message":{"content":[{"type":"tool_result","tool_use_id":"call_a","content":"ok"}]}}`),
		pyjson.NewObject("t", "2026-12-03T10:00:20Z", "line", `{"type":"result","uuid":"u5","session_id":"s1","result":"done","usage":{"input_tokens":100,"output_tokens":50}}`),
	}
	tr := sessions.BuildTranscript(sessions.TranscriptInput{
		SessionID: "s_subtok0001", Status: "stopped", Platform: "claude", Stdout: lines,
	})
	usage := tr.Value("usage").(*pyjson.Object)
	if got := int64Of(usage.Value("subagent_tokens")); got != 2570 {
		t.Fatalf("expected deduplicated subagent_tokens=2570, got %d (usage=%v)", got, usage)
	}

	// 2. Verify SessionTokenBuckets byte-estimate fallback on active turn + incremental update + Antigravity deltas.
	dir := t.TempDir()
	base := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	writeRollupSession(t, dir, "s_active0001", map[string]any{
		"title":            "Active Stream",
		"platform":         "antigravity",
		"status":           "stopped",
		"created_at":       base.Format(time.RFC3339),
		"last_activity_at": base.Add(22 * time.Minute).Format(time.RFC3339),
	}, []map[string]any{
		// Bucket 1 (+6m): Antigravity result #1 (cumulative 1000).
		{"t": base.Add(6 * time.Minute).Format(time.RFC3339), "line": `{"event":"result","result":{"conversation_id":"c1","usage":{"input_tokens":800,"output_tokens":200,"total_tokens":1000}}}`},
		// Bucket 2 (+12m): Antigravity result #2 (cumulative 1600 -> delta 600).
		{"t": base.Add(12 * time.Minute).Format(time.RFC3339), "line": `{"event":"result","result":{"conversation_id":"c1","usage":{"input_tokens":1200,"output_tokens":400,"total_tokens":1600}}}`},
		// Bucket 4 (+21m): In-flight streaming text (no result yet -> byte-estimate fallback!).
		{"t": base.Add(21 * time.Minute).Format(time.RFC3339), "line": "Streaming a long live analysis response while the turn is still running without a closing result event yet."},
	})
	mgr, err := sessions.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b := mgr.SessionTokenBuckets("s_active0001", base, 5*time.Minute, 12)
	if b[1].Total != 1000 {
		t.Fatalf("bucket[1] total=%d, want 1000", b[1].Total)
	}
	if b[2].Total != 600 {
		t.Fatalf("bucket[2] delta total=%d, want 600", b[2].Total)
	}
	if b[4].Total <= 0 {
		t.Fatalf("bucket[4] should have positive byte-estimate fallback for active turn, got %+v", b[4])
	}
}

func TestRuntimePulseSubagentTokensMergedWhenMetaUsageExists(t *testing.T) {
	t.Parallel()
	app := homeApp(t)
	created := homeCreate(t, app, "SubTokProj", "")
	pid := created.ID()
	proj := map[string]any{"id": pid, "name": "SubTokProj"}

	now := clock.Now().UTC().Truncate(time.Minute)
	tAt := now.Add(-2 * time.Minute).Format(time.RFC3339)
	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")

	// Session whose meta.usage ALREADY exists (e.g. from main turn result) WITHOUT subagent_tokens,
	// while its transcript contains native subagent tokens (3200).
	writeRollupSession(t, sessRoot, "s_metasubtok01", map[string]any{
		"title":            "Meta Plus Subagent",
		"platform":         "claude",
		"status":           "stopped",
		"project":          proj,
		"created_at":       tAt,
		"last_activity_at": tAt,
		"usage": map[string]any{
			"input_tokens":  1000,
			"output_tokens": 500,
			"total_tokens":  1500,
		},
	}, []map[string]any{
		{"t": tAt, "line": `{"type":"assistant","uuid":"u1","session_id":"s1","message":{"content":[{"type":"tool_use","id":"call_sub","name":"Agent","input":{"description":"Deep audit"}}]}}`},
		{"t": tAt, "line": `{"type":"user","uuid":"u2","session_id":"s1","tool_use_result":{"totalTokens":3200},"message":{"content":[{"type":"tool_result","tool_use_id":"call_sub","content":"done"}]}}`},
		{"t": tAt, "line": `{"type":"result","uuid":"u3","session_id":"s1","result":"ok","usage":{"input_tokens":1000,"output_tokens":500}}`},
	})

	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	// Populate transcript cache once so cachedUsage(id) has subagent_tokens=3200.
	if _, err := mgr.TranscriptPage("s_metasubtok01", sessions.TranscriptOptions{Tail: 50}); err != nil {
		t.Fatal(err)
	}

	// Brief() MUST merge subagent_tokens=3200 into meta.usage!
	var briefItem *pyjson.Object
	for _, b := range mgr.Brief() {
		if pyjson.Str(b.Value("id")) == "s_metasubtok01" {
			briefItem = b
			break
		}
	}
	if briefItem == nil {
		t.Fatal("missing s_meta_subtok in Brief()")
	}
	u, _ := briefItem.Value("usage").(*pyjson.Object)
	if u == nil || int64Of(u.Value("subagent_tokens")) != 3200 {
		t.Fatalf("Brief() must merge subagent_tokens=3200 when meta.usage exists, got %v", u)
	}

	// Runtime pulse MUST roll up 1500 + 3200 = 4700 tokens and report aggregate counters!
	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview")
	pulse := ov.body["runtime_pulse"].(map[string]any)
	agents := pulse["agents"].(map[string]any)
	if _, hasSub := agents["subagents_running"]; !hasSub {
		t.Fatalf("runtime_pulse.agents missing subagents_running: %v", agents)
	}
	if _, hasBg := agents["bg_tasks_running"]; !hasBg {
		t.Fatalf("runtime_pulse.agents missing bg_tasks_running: %v", agents)
	}
	items := agents["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected 1 agent item, got %d", len(items))
	}
	row := items[0].(map[string]any)
	if row["tokens"] != float64(4700) {
		t.Fatalf("expected rolled-up tokens=4700 (1500 main + 3200 subagent), got %v", row["tokens"])
	}
}
