// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
)

// tokenSeriesSessionIndex returns token_series.sessions keyed by session_id + model.
func tokenSeriesSessionIndex(ts map[string]any) map[string]map[string]any {
	out := map[string]map[string]any{}
	rawList, _ := ts["sessions"].([]any)
	for _, raw := range rawList {
		s, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		sid, _ := s["session_id"].(string)
		if sid == "" {
			sid, _ = s["id"].(string)
		}
		model, _ := s["model"].(string)
		out[sid+"::"+model] = s
	}
	return out
}

func tokenSeriesBucketSum(ts map[string]any) float64 {
	var sum float64
	rawList, _ := ts["buckets"].([]any)
	for _, raw := range rawList {
		b, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		sum += b["total"].(float64)
	}
	return sum
}

func assertSwitchedModelSeries(t *testing.T, label string, ts map[string]any, wantTotal float64) {
	t.Helper()
	if got := tokenSeriesBucketSum(ts); got != wantTotal {
		t.Fatalf("%s: token_series bucket sum = %v, want %v", label, got, wantTotal)
	}
	idx := tokenSeriesSessionIndex(ts)
	seriesA := idx["s_switch0001::model-a"]
	seriesB := idx["s_switch0001::model-b"]
	if seriesA == nil || seriesB == nil {
		t.Fatalf("%s: expected separate series for model-a/model-b, got %v", label, idx)
	}
	if seriesA["session_id"] != "s_switch0001" || seriesB["session_id"] != "s_switch0001" {
		t.Fatalf("%s: per-model series must retain session_id: %v / %v", label, seriesA, seriesB)
	}
	if seriesA["id"] != "s_switch0001::model:model-a" || seriesB["id"] != "s_switch0001::model:model-b" {
		t.Fatalf("%s: unexpected per-model series ids: %v / %v", label, seriesA["id"], seriesB["id"])
	}
	if seriesA["tokens_1h"] != float64(1500) || seriesB["tokens_1h"] != float64(3000) {
		t.Fatalf("%s: per-model tokens_1h got A=%v B=%v, want 1500/3000", label, seriesA["tokens_1h"], seriesB["tokens_1h"])
	}
	if seriesB["tokens_1h"] == float64(4500) {
		t.Fatalf("%s: model-b series absorbed model-a tokens: %v", label, seriesB)
	}
	if len(idx) != 2 {
		t.Fatalf("%s: expected exactly 2 series (no fabricated unknown bucket), got %d: %v", label, len(idx), idx)
	}
}

func TestDashboardTokenSeriesPreservesModelAttributionAcrossSwitch(t *testing.T) {
	app := homeApp(t)
	created := homeCreate(t, app, "SwitchModelProj", "")
	pid := created.ID()
	proj := map[string]any{"id": pid, "name": "SwitchModelProj"}
	agent := agentHeaders(app)
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "decision", "title": "Keep project on board", "body": "x", "status": "open",
	}, agent), "seed decision")

	now := clock.Now().UTC().Truncate(time.Minute)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })

	tA := now.Add(-40 * time.Minute).Format(time.RFC3339)
	tB := now.Add(-10 * time.Minute).Format(time.RFC3339)
	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")
	writeRollupSession(t, sessRoot, "s_switch0001", map[string]any{
		"title": "Switched A to B", "platform": "claude", "model": "model-b", "status": "stopped",
		"project": proj, "created_at": tA, "last_activity_at": tB,
		"usage": map[string]any{"input_tokens": 3000, "output_tokens": 1500, "total_tokens": 4500},
	}, []map[string]any{
		{"t": tA, "kind": "output", "line": `{"type":"result","model":"model-a","result":"ok","usage":{"input_tokens":1000,"output_tokens":500}}`},
		{"t": tB, "kind": "output", "line": `{"type":"result","model":"model-b","result":"ok","usage":{"input_tokens":2000,"output_tokens":1000}}`},
	})
	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	// 1. Overview runtime_pulse (initial dashboard payload).
	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=1h", nil, nil), "overview 1h")
	ovTS := ov.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any)
	assertSwitchedModelSeries(t, "overview runtime_pulse", ovTS, 4500)

	// 2. Lightweight per-model endpoint.
	rt := mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project="+pid+"&pulse_window=1h", nil, nil), "runtime series 1h")
	assertSwitchedModelSeries(t, "runtime token-series", rt.body["token_series"].(map[string]any), 4500)

	// 3. Global MyBoard project pulse and top-level aggregated token_series.
	mb := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1&pulse_window=1h", nil, nil), "me/board 1h")
	topTS, ok := mb.body["token_series"].(map[string]any)
	if !ok {
		t.Fatalf("missing top-level token_series in /api/me/board")
	}
	assertSwitchedModelSeries(t, "me/board top-level", topTS, 4500)
	foundPulse := false
	for _, raw := range mb.body["projects"].([]any) {
		p, _ := raw.(map[string]any)
		if p["id"] != pid {
			continue
		}
		pulse, _ := p["pulse"].(map[string]any)
		if pulse == nil {
			t.Fatalf("missing pulse for project in /api/me/board: %v", p)
		}
		assertSwitchedModelSeries(t, "me/board project pulse", pulse["token_series"].(map[string]any), 4500)
		foundPulse = true
	}
	if !foundPulse {
		t.Fatalf("project %s missing from /api/me/board projects[]", pid)
	}
}

func TestDashboardTokenSeriesLegacyUnmodeledNotReattributedToCurrentModel(t *testing.T) {
	app := homeApp(t)
	created := homeCreate(t, app, "LegacyModelProj", "")
	pid := created.ID()
	proj := map[string]any{"id": pid, "name": "LegacyModelProj"}

	now := clock.Now().UTC().Truncate(time.Minute)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })

	at := now.Add(-20 * time.Minute).Format(time.RFC3339)
	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")
	// Legacy usage event has no model metadata; session meta now says model-b after a switch.
	writeRollupSession(t, sessRoot, "s_legacy0001", map[string]any{
		"title": "Legacy Unmodeled", "platform": "claude", "model": "model-b", "status": "stopped",
		"project": proj, "created_at": at, "last_activity_at": at,
		"usage": map[string]any{"input_tokens": 400, "output_tokens": 200, "total_tokens": 600},
	}, []map[string]any{
		{"t": at, "kind": "output", "line": `{"type":"result","result":"ok","usage":{"input_tokens":400,"output_tokens":200}}`},
	})
	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	assertLegacy := func(label string, ts map[string]any) {
		t.Helper()
		if got := tokenSeriesBucketSum(ts); got != 600 {
			t.Fatalf("%s: legacy bucket sum = %v, want 600", label, got)
		}
		rawList, _ := ts["sessions"].([]any)
		if len(rawList) != 1 {
			t.Fatalf("%s: expected 1 legacy series, got %d: %v", label, len(rawList), rawList)
		}
		s := rawList[0].(map[string]any)
		if s["id"] != "s_legacy0001" {
			t.Fatalf("%s: legacy series id must stay plain session id, got %v", label, s["id"])
		}
		if s["model"] != "unknown" {
			t.Fatalf("%s: legacy series must not inherit current model, got model=%v (%v)", label, s["model"], s)
		}
		if s["session_id"] != "s_legacy0001" {
			t.Fatalf("%s: legacy series must expose session_id, got %v", label, s["session_id"])
		}
	}

	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=1h", nil, nil), "overview 1h")
	assertLegacy("overview runtime_pulse", ov.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any))

	rt := mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project="+pid+"&pulse_window=1h", nil, nil), "runtime series 1h")
	assertLegacy("runtime token-series", rt.body["token_series"].(map[string]any))

	mb := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1&pulse_window=1h", nil, nil), "me/board 1h")
	assertLegacy("me/board top-level", mb.body["token_series"].(map[string]any))
}
