package server

// Runtime pulse & slim openProject tests (T-0237 / T-0238 / T-0241).

import (
	"testing"
)

func TestRuntimePulseOverviewBoardAndSlimOpen(t *testing.T) {
	app := homeApp(t)
	created := homeCreate(t, app, "PulseProj", "")
	pid := created.ID()
	agent := agentHeaders(app)

	// Create 1 approval task, 1 acceptance task, 1 open decision, 1 blocked task.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "Plan approval", "body": "# Plan\nstep 1",
		"status": "review", "review_kind": "approval", "review_note": "Approve [Plan](#plan).",
	}, agent), "approval")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "Final result", "body": "# Results\nok",
		"status": "review", "review_kind": "acceptance", "review_note": "Check [Results](#results).",
	}, agent), "acceptance")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "decision", "title": "Pick option", "body": "## Options\n- A\n- B", "status": "open",
	}, agent), "decision")
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "task", "title": "Blocked work", "body": "stuck", "status": "blocked",
	}, agent), "blocked")

	// 1. Overview carries runtime_pulse with exact stage breakdown & time-series buckets.
	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview")
	pulse, ok := ov.body["runtime_pulse"].(map[string]any)
	if !ok {
		t.Fatalf("missing runtime_pulse in overview: %s", ov.raw)
	}
	if pulse["health"] != "alert" || pulse["health_reason"] != "blocked" {
		t.Fatalf("unexpected health: %v (%v)", pulse["health"], pulse["health_reason"])
	}
	nb := pulse["needs_breakdown"].(map[string]any)
	if nb["approval"] != float64(1) || nb["acceptance"] != float64(1) || nb["decision"] != float64(1) || nb["blocked"] != float64(1) {
		t.Fatalf("needs_breakdown mismatch: %v", nb)
	}
	ts := pulse["token_series"].(map[string]any)
	if buckets, _ := ts["buckets"].([]any); len(buckets) != 12 {
		t.Fatalf("expected 12 token_series buckets, got %d", len(buckets))
	}
	gs := pulse["gpu_series"].(map[string]any)
	if buckets, _ := gs["buckets"].([]any); len(buckets) < 1 {
		t.Fatalf("expected >=1 gpu_series bucket, got %d", len(buckets))
	}
	dev, ok := pulse["devices"].(map[string]any)
	if !ok {
		t.Fatalf("expected devices object in runtime_pulse: %v", pulse)
	}
	if _, hasItems := dev["items"].([]any); !hasItems {
		t.Fatalf("expected devices.items array: %v", dev)
	}
	if got := summarizeGPUCommand("cd /data/proj && export FOO=1 && python train.py --epochs 10"); got != "python train.py --epochs 10" {
		t.Fatalf("unexpected summarizeGPUCommand: %q", got)
	}

	// 2. Global board carries per-project pulse.
	mb := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1", nil, nil), "myboard")
	projs, _ := mb.body["projects"].([]any)
	if len(projs) == 0 {
		t.Fatalf("expected project in /api/me/board, got %s", mb.raw)
	}
	p0 := projs[0].(map[string]any)
	if _, hasPulse := p0["pulse"].(map[string]any); !hasPulse {
		t.Fatalf("missing pulse on /api/me/board project: %v", p0)
	}

	// 3. POST /api/projects/open returns global_etag and elides static globals on match.
	full := mustOK(t, gpuCall(t, app, "POST", "/api/projects/open", map[string]any{"id": pid}, nil), "open full")
	etag, _ := full.body["global_etag"].(string)
	if etag == "" {
		t.Fatalf("expected non-empty global_etag: %s", full.raw)
	}
	if _, hasVocab := full.body["vocabulary"]; !hasVocab {
		t.Fatalf("full open should include vocabulary")
	}
	slim := mustOK(t, gpuCall(t, app, "POST", "/api/projects/open", map[string]any{"id": pid, "global_etag": etag}, nil), "open slim")
	if slim.body["global_unchanged"] != true {
		t.Fatalf("expected global_unchanged=true, got %s", slim.raw)
	}
	if _, hasVocab := slim.body["vocabulary"]; hasVocab {
		t.Fatalf("slim open should omit vocabulary")
	}
	if _, hasPresets := slim.body["palette_presets"]; hasPresets {
		t.Fatalf("slim open should omit palette_presets")
	}
	if slim.body["summary"].(map[string]any)["id"] != pid {
		t.Fatalf("slim open must still return project summary")
	}
}
