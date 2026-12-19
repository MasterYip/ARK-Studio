// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Runtime pulse & slim openProject tests (T-0237 / T-0238 / T-0241).

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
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
	if buckets, _ := ts["buckets"].([]any); len(buckets) != 60 {
		t.Fatalf("expected 60 token_series buckets, got %d", len(buckets))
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

func TestRuntimePulseWindowsAndDeviceAliases(t *testing.T) {
	app := homeApp(t)
	homeCreate(t, app, "WindowAliasProj", "")
	agent := agentHeaders(app)

	// Create 1 open decision so /api/me/board always lists this project.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "decision", "title": "Pick scale", "body": "A or B", "status": "open",
	}, agent), "decision")

	cases := []struct {
		query     string
		wantLabel string
		wantMin   float64
		wantBkt   float64
		wantCnt   int
	}{
		{"1h", "1h", 60, 1, 60},
		{"6h", "6h", 360, 5, 72},
		{"24h", "24h", 1440, 15, 96},
		{"3d", "3d", 4320, 60, 72},
		{"7d", "7d", 10080, 120, 84},
		{"30d", "30d", 43200, 360, 120},
		{"15m", "1h", 60, 1, 60},
		{"invalid", "1h", 60, 1, 60},
	}

	for _, tc := range cases {
		ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window="+tc.query, nil, nil), "ov "+tc.query)
		pulse := ov.body["runtime_pulse"].(map[string]any)
		ts := pulse["token_series"].(map[string]any)
		if ts["window_label"] != tc.wantLabel || ts["window_minutes"] != tc.wantMin || ts["bucket_min"] != tc.wantBkt {
			t.Fatalf("overview pulse_window=%s token_series mismatch: %v", tc.query, ts)
		}
		if bk, _ := ts["buckets"].([]any); len(bk) != tc.wantCnt {
			t.Fatalf("overview pulse_window=%s expected %d buckets, got %d", tc.query, tc.wantCnt, len(bk))
		}
		ag := pulse["agents"].(map[string]any)
		curveMeta := ag["token_curve"].(map[string]any)
		if curveMeta["window_label"] != tc.wantLabel || curveMeta["window_minutes"] != tc.wantMin {
			t.Fatalf("overview pulse_window=%s agents.token_curve mismatch: %v", tc.query, curveMeta)
		}

		// Verify /api/me/board honors pulse_window without cache collision across windows.
		mb := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?pulse_window="+tc.query, nil, nil), "board "+tc.query)
		projs := mb.body["projects"].([]any)
		if len(projs) == 0 {
			t.Fatalf("expected project in /api/me/board for %s", tc.query)
		}
		bp := projs[0].(map[string]any)["pulse"].(map[string]any)
		bts := bp["token_series"].(map[string]any)
		if bts["window_label"] != tc.wantLabel || bts["window_minutes"] != tc.wantMin {
			t.Fatalf("board pulse_window=%s token_series mismatch: %v", tc.query, bts)
		}
		if bk, _ := bts["buckets"].([]any); len(bk) != tc.wantCnt {
			t.Fatalf("board pulse_window=%s expected %d buckets, got %d", tc.query, tc.wantCnt, len(bk))
		}
	}

	// Verify device alias persistence API + GoOnlyRoutes registration.
	foundRoute := false
	for _, r := range GoOnlyRoutes {
		if r.ID == "goonly:exact:"+deviceAliasesPath {
			foundRoute = true
			break
		}
	}
	if !foundRoute {
		t.Fatalf("expected %s in GoOnlyRoutes", deviceAliasesPath)
	}

	initial := mustOK(t, gpuCall(t, app, "GET", deviceAliasesPath, nil, nil), "get initial aliases")
	if m, _ := initial.body["aliases"].(map[string]any); len(m) != 0 {
		t.Fatalf("expected empty aliases initially, got %v", m)
	}

	saved := mustOK(t, gpuCall(t, app, "POST", deviceAliasesPath, map[string]any{
		"device_id": "phone:android-1",
		"alias":     "Pixel 9 Pro",
	}, nil), "save alias")
	if saved.body["aliases"].(map[string]any)["phone:android-1"] != "Pixel 9 Pro" {
		t.Fatalf("unexpected saved aliases: %v", saved.body)
	}

	reloaded := mustOK(t, gpuCall(t, app, "GET", deviceAliasesPath, nil, nil), "reload aliases")
	if reloaded.body["aliases"].(map[string]any)["phone:android-1"] != "Pixel 9 Pro" {
		t.Fatalf("alias did not persist: %v", reloaded.body)
	}

	ovWithAlias := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview with alias")
	devs := ovWithAlias.body["runtime_pulse"].(map[string]any)["devices"].(map[string]any)
	if devs["aliases"].(map[string]any)["phone:android-1"] != "Pixel 9 Pro" {
		t.Fatalf("overview runtime_pulse.devices.aliases missing saved alias: %v", devs)
	}

	// Clearing alias reverts to empty.
	cleared := mustOK(t, gpuCall(t, app, "POST", deviceAliasesPath, map[string]any{
		"device_id": "phone:android-1",
		"alias":     "",
	}, nil), "clear alias")
	if m, _ := cleared.body["aliases"].(map[string]any); len(m) != 0 {
		t.Fatalf("expected cleared aliases, got %v", m)
	}
}

func TestRuntimePulseHistorical7dAnd30dSessions(t *testing.T) {
	app := homeApp(t)
	created := homeCreate(t, app, "HistPulseProj", "")
	pid := created.ID()
	proj := map[string]any{"id": pid, "name": "HistPulseProj"}

	now := clock.Now().UTC().Truncate(time.Minute)
	tRecent := now.Add(-15 * time.Minute).Format(time.RFC3339)
	t3Days := now.Add(-3 * 24 * time.Hour).Format(time.RFC3339)
	t20Days := now.Add(-20 * 24 * time.Hour).Format(time.RFC3339)

	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")

	writeRollupSession(t, sessRoot, "s_hist000001", map[string]any{
		"title": "Recent Session", "platform": "claude", "status": "stopped",
		"project": proj, "created_at": tRecent, "last_activity_at": tRecent,
		"usage": map[string]any{"input_tokens": 100, "output_tokens": 50, "total_tokens": 150},
	}, []map[string]any{
		{"t": tRecent, "line": `{"type":"result","result":"ok","usage":{"input_tokens":100,"output_tokens":50}}`},
	})
	writeRollupSession(t, sessRoot, "s_hist000003", map[string]any{
		"title": "Three Days Ago", "platform": "codex", "status": "stopped",
		"project": proj, "created_at": t3Days, "last_activity_at": t3Days,
		"usage": map[string]any{"input_tokens": 700, "output_tokens": 300, "total_tokens": 1000},
	}, []map[string]any{
		{"t": t3Days, "line": `{"type":"result","result":"ok","usage":{"input_tokens":700,"output_tokens":300}}`},
	})
	writeRollupSession(t, sessRoot, "s_hist000020", map[string]any{
		"title": "Twenty Days Ago", "platform": "gemini", "status": "stopped",
		"project": proj, "created_at": t20Days, "last_activity_at": t20Days,
		"usage": map[string]any{"input_tokens": 4000, "output_tokens": 1000, "total_tokens": 5000},
	}, []map[string]any{
		{"t": t20Days, "line": `{"type":"result","result":"ok","usage":{"input_tokens":4000,"output_tokens":1000}}`},
	})
	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	sumBuckets := func(ts map[string]any) float64 {
		var tot float64
		for _, raw := range ts["buckets"].([]any) {
			b := raw.(map[string]any)
			tot += b["total"].(float64)
		}
		return tot
	}
	sessIDs := func(ts map[string]any) map[string]bool {
		out := map[string]bool{}
		for _, raw := range ts["sessions"].([]any) {
			s := raw.(map[string]any)
			out[s["id"].(string)] = true
		}
		return out
	}

	ov1h := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=1h", nil, nil), "ov 1h")
	ts1h := ov1h.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any)
	if got := sumBuckets(ts1h); got != 150 {
		t.Fatalf("1h expected 150 tokens, got %v", got)
	}
	ids1h := sessIDs(ts1h)
	if !ids1h["s_hist000001"] || ids1h["s_hist000003"] || ids1h["s_hist000020"] {
		t.Fatalf("1h unexpected session set: %v", ids1h)
	}

	ov3d := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=3d", nil, nil), "ov 3d")
	ts3d := ov3d.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any)
	if len(ts3d["buckets"].([]any)) != 72 {
		t.Fatalf("3d expected 72 buckets, got %d", len(ts3d["buckets"].([]any)))
	}
	if ts3d["window_label"] != "3d" || ts3d["window_minutes"] != float64(4320) || ts3d["bucket_min"] != float64(60) {
		t.Fatalf("3d unexpected meta: %v", ts3d)
	}
	if ids3d := sessIDs(ts3d); !ids3d["s_hist000001"] || ids3d["s_hist000020"] {
		t.Fatalf("3d unexpected session set: %v", ids3d)
	}

	ov7d := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=7d", nil, nil), "ov 7d")
	ts7d := ov7d.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any)
	if len(ts7d["buckets"].([]any)) != 84 {
		t.Fatalf("7d expected 84 buckets, got %d", len(ts7d["buckets"].([]any)))
	}
	if got := sumBuckets(ts7d); got != 1150 {
		t.Fatalf("7d expected 1150 tokens (150+1000), got %v", got)
	}
	ids7d := sessIDs(ts7d)
	if !ids7d["s_hist000001"] || !ids7d["s_hist000003"] || ids7d["s_hist000020"] {
		t.Fatalf("7d unexpected session set: %v", ids7d)
	}

	ov30d := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=30d", nil, nil), "ov 30d")
	ts30d := ov30d.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any)
	if len(ts30d["buckets"].([]any)) != 120 {
		t.Fatalf("30d expected 120 buckets, got %d", len(ts30d["buckets"].([]any)))
	}
	if got := sumBuckets(ts30d); got != 6150 {
		t.Fatalf("30d expected 6150 tokens (150+1000+5000), got %v", got)
	}
	ids30d := sessIDs(ts30d)
	if !ids30d["s_hist000001"] || !ids30d["s_hist000003"] || !ids30d["s_hist000020"] {
		t.Fatalf("30d unexpected session set: %v", ids30d)
	}
	for _, raw := range ts30d["sessions"].([]any) {
		s := raw.(map[string]any)
		if bk := s["buckets"].([]any); len(bk) != 120 {
			t.Fatalf("30d session %v expected 120 buckets, got %d", s["id"], len(bk))
		}
	}
}

func TestRuntimePulsePendingSessionsFollowDoneUnreadPref(t *testing.T) {
	app := homeApp(t)
	created := homeCreate(t, app, "PulseDonePrefProj", "")
	pid := created.ID()
	now := time.Now().UTC().Truncate(time.Second)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })

	root := filepath.Join(filepath.Dir(app.Root), "sessions")
	proj := map[string]any{"id": pid, "name": "PulseDonePrefProj"}
	at := func(d time.Duration) string { return clock.Format(now.Add(d)) }
	writeSession(t, root, "s_done000001", map[string]any{
		"title": "Done session", "project": proj,
		"status": "stopped", "exit_code": 0, "ended_at": at(-time.Minute),
		"turn_end": map[string]any{"at": at(-time.Minute), "outcome": "done", "reason": ""},
	})
	writeSession(t, root, "s_err0000001", map[string]any{
		"title": "Errored session", "project": proj,
		"status": "errored", "ended_at": at(-2 * time.Minute), "error": "boom",
		"turn_end": map[string]any{"at": at(-2 * time.Minute), "outcome": "error", "reason": "boom"},
	})
	mgr, err := sessions.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	// Default (done_unread=false): top action strip counts only errored/waiting sessions, not finished ones.
	ovDefault := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview default")
	nbDefault := ovDefault.body["runtime_pulse"].(map[string]any)["needs_breakdown"].(map[string]any)
	if nbDefault["agent"] != float64(1) || nbDefault["agent_unread"] != float64(1) {
		t.Fatalf("expected agent=1/unread=1 with done_unread=false, got %v", nbDefault)
	}

	// Enable done_unread=true: top action strip now includes the unseen finished session.
	mustOK(t, gpuCall(t, app, "POST", sessionNoticesPath, map[string]any{
		"prefs": map[string]any{"done_unread": true},
	}, nil), "enable done_unread")
	ovOn := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview done_unread=true")
	nbOn := ovOn.body["runtime_pulse"].(map[string]any)["needs_breakdown"].(map[string]any)
	if nbOn["agent"] != float64(2) || nbOn["agent_unread"] != float64(2) {
		t.Fatalf("expected agent=2/unread=2 with done_unread=true, got %v", nbOn)
	}
}

func TestRuntimePulseSSHGPUNoNoneStringsAndTelemetryFallback(t *testing.T) {
	root := t.TempDir()
	cfgPath := filepath.Join(root, "gpu_servers.yaml")
	cfg := `enabled: true
defaults:
  user: alice
servers:
  - name: gpu-rich
    host: gpu.example.internal
  - name: ext-none
    backend: external_script
    backend_config:
      script: /usr/local/bin/mock-sched
      probe: false
      telemetry_level: none
queue:
  enabled: true
  poll_seconds: 300
`
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(root, "queue.sqlite3"))
	t.Setenv("ARK_GPU_PROBE", "")
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		NoDemo:       true,
		SessionsRoot: filepath.Join(root, "sessions"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	t.Cleanup(func() { app.gpu().Close() })
	app.Bind("127.0.0.1", 8765)

	svc := app.gpu()
	svc.Replay = true
	svc.Runner = func(_ *pyjson.Object, _ int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "0, RTX 4090, 24564, 1000, 10\n"}
	}
	svc.SystemRunner = func(_ *pyjson.Object, _ int) gpu.CommandResult {
		return gpu.CommandResult{Stdout: "__ARK_LOAD__\n0.5 0.4 0.3\n__ARK_NPROC__\n8\n__ARK_CPU__\n82.0 id\n"}
	}

	created := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "PulseGPU"}, nil), "create project")
	summary := created.body["summary"].(map[string]any)
	registerGPU(t, summary["path"].(string), "gpu-rich", "ext-none")

	// Warm probe cache for both servers and submit a queued job (empty group_id / external_id / external_state).
	mustOK(t, gpuCall(t, app, "POST", "/api/gpu/probe", map[string]any{"fresh": true}, nil), "probe")
	mustOK(t, gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server": "gpu-rich", "job": "pulse-check", "command": "echo hi",
	}, nil), "submit job")

	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview")
	pulse := ov.body["runtime_pulse"].(map[string]any)
	g := pulse["gpu"].(map[string]any)
	servers, _ := g["servers"].([]any)
	if len(servers) != 2 {
		t.Fatalf("expected 2 servers in runtime_pulse.gpu.servers, got %d (%v)", len(servers), g)
	}
	byName := map[string]map[string]any{}
	for _, raw := range servers {
		m := raw.(map[string]any)
		byName[m["name"].(string)] = m
	}
	richSrv := byName["gpu-rich"]
	if richSrv == nil {
		t.Fatalf("missing gpu-rich server in pulse: %v", byName)
	}
	if _, hasNote := richSrv["telemetry_note"]; hasNote {
		t.Fatalf("ssh_gpu server must omit telemetry_note when absent, got %q", richSrv["telemetry_note"])
	}
	if richSrv["backend"] != "ssh_gpu" || richSrv["telemetry_level"] != "rich" {
		t.Fatalf("ssh_gpu fallback mismatch: backend=%v telemetry_level=%v", richSrv["backend"], richSrv["telemetry_level"])
	}
	extSrv := byName["ext-none"]
	if extSrv == nil {
		t.Fatalf("missing ext-none server in pulse: %v", byName)
	}
	if extSrv["backend"] != "external_script" || extSrv["telemetry_level"] != "none" {
		t.Fatalf("external_script telemetry_level='none' must be preserved: %v", extSrv)
	}
	items, _ := g["items"].([]any)
	if len(items) == 0 {
		t.Fatalf("expected queued job in runtime_pulse.gpu.items, got %v", g)
	}
	job0 := items[0].(map[string]any)
	for _, field := range []string{"group_id", "external_id", "external_state"} {
		if job0[field] == "None" {
			t.Fatalf("runtime_pulse job.%s leaked literal 'None': %v", field, job0)
		}
	}
}

func TestComputeGPUSlotOwnershipDualKeyExternalIDAndEmptyIndices(t *testing.T) {
	srvJobs := []activeGPUJob{
		{
			id:         "gpu_a76b6f040cad4695",
			externalID: "j_20261215T013346_11184742",
			server:     "qz-h200-4x",
			gpuIndices: nil, // external_script before gpu_indices populated
			label:      "t0248-v5-4xh200-rlinf-r4",
		},
		{
			id:         "gpu_other",
			externalID: "ext_other",
			server:     "qz-h200-4x",
			gpuIndices: []int64{3},
			label:      "allocated-only-job",
		},
	}
	procs := []any{
		pyjson.NewObject("gpu_index", int64(1), "job_id", "j_20261215T013346_11184742", "memory_mb", int64(100000), "sm_pct", int64(94)),
		pyjson.NewObject("gpu_index", int64(1), "job_id", "gpu_a76b6f040cad4695", "memory_mb", int64(20000), "sm_pct", int64(4)),
	}

	// GPU 1: empty gpu_indices, matched via external_id + canonical id -> normalized, single label.
	own1 := computeGPUSlotOwnership(1, 98, 120000, 143771, procs, srvJobs, true)
	if !own1.isOurs || own1.ownMemMb != 120000 || own1.ownUtilPct != 98 || own1.utilEstimated {
		t.Fatalf("GPU 1 ownership mismatch: %+v", own1)
	}
	if len(own1.taskLabels) != 1 || own1.taskLabels[0] != "t0248-v5-4xh200-rlinf-r4" {
		t.Fatalf("GPU 1 taskLabels mismatch: %v", own1.taskLabels)
	}

	// GPU 3: no processes, allocated-only fallback preserved.
	own3 := computeGPUSlotOwnership(3, 50, 10000, 143771, procs, srvJobs, true)
	if !own3.isOurs || own3.ownMemMb != 0 || len(own3.taskLabels) != 1 || own3.taskLabels[0] != "allocated-only-job" {
		t.Fatalf("GPU 3 allocated-only mismatch: %+v", own3)
	}

	// GPU 0: neither process nor allocation -> not ours.
	own0 := computeGPUSlotOwnership(0, 10, 1000, 143771, procs, srvJobs, true)
	if own0.isOurs || len(own0.taskLabels) != 0 {
		t.Fatalf("GPU 0 should not be ours: %+v", own0)
	}
}

func TestRuntimePulseExternalScriptBlueBarWithEmptyGPUIndices(t *testing.T) {
	root := t.TempDir()
	scriptPath := filepath.Join(root, "mock-qz-adapter.sh")
	scriptBody := `#!/bin/sh
action="$1"
case "$action" in
  probe)
    cat <<'EOF'
{"ok":true,"telemetry_level":"rich","gpus":[{"index":0,"name":"H200","memory_total_mb":143771,"memory_used_mb":130000,"free_memory_mb":13771,"utilization_pct":98},{"index":1,"name":"H200","memory_total_mb":143771,"memory_used_mb":128000,"free_memory_mb":15771,"utilization_pct":96}],"system":{"process_util_available":true,"processes":[{"pid":101,"gpu_index":0,"memory_mb":125000,"sm_pct":95,"job_id":"j_20261215T013346_11184742"},{"pid":102,"gpu_index":1,"memory_mb":124000,"sm_pct":94,"job_id":"j_20261215T013346_11184742"}]}}
EOF
    ;;
  submit)
    cat <<'EOF'
{"ok":true,"external_id":"j_20261215T013346_11184742","status":"running","external_state":"RUNNING","telemetry_level":"rich"}
EOF
    ;;
  poll)
    cat <<'EOF'
{"ok":true,"external_id":"j_20261215T013346_11184742","status":"running","external_state":"RUNNING"}
EOF
    ;;
  *)
    echo '{"ok":true}'
    ;;
esac
`
	if err := os.WriteFile(scriptPath, []byte(scriptBody), 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(root, "gpu_servers.yaml")
	cfg := "enabled: true\nservers:\n  - name: qz-h200-4x\n    backend: external_script\n    backend_config:\n      script: " + scriptPath + "\n      timeout_seconds: 30\n      submit_timeout_seconds: 180\n      probe: true\nqueue:\n  enabled: true\n  poll_seconds: 300\n"
	if err := os.WriteFile(cfgPath, []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("ARK_GPU_SERVERS_CONFIG", cfgPath)
	t.Setenv("ARK_GPU_QUEUE_DB", filepath.Join(root, "queue.sqlite3"))
	t.Setenv("ARK_GPU_PROBE", "")
	app, err := NewApp(Config{
		Root:         filepath.Join(root, "projects"),
		NoDemo:       true,
		SessionsRoot: filepath.Join(root, "sessions"),
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(app.Close)
	t.Cleanup(func() { app.gpu().Close() })
	app.Bind("127.0.0.1", 8765)

	created := mustOK(t, gpuCall(t, app, "POST", "/api/projects", map[string]any{"name": "PulseExtBlue"}, nil), "create project")
	summary := created.body["summary"].(map[string]any)
	registerGPU(t, summary["path"].(string), "qz-h200-4x")

	// Probe and dispatch job (submit intentionally omits gpu_indices so gpu_jobs.gpu_indices stays []).
	mustOK(t, gpuCall(t, app, "POST", "/api/gpu/probe", map[string]any{"fresh": true}, nil), "probe")
	mustOK(t, gpuCall(t, app, "POST", "/api/gpu/jobs", map[string]any{
		"server": "qz-h200-4x", "job": "t0248-v5-4xh200-rlinf-r4", "command": "train.sh",
	}, nil), "submit job")
	q := app.gpu().QueueIfStarted()
	if q == nil {
		t.Fatal("expected gpu queue to be started after job submission")
	}
	// Tick() uses TryLock() and returns nil immediately if the background loop
	// already holds tickMu; poll briefly until dispatch records external_id.
	deadline := time.Now().Add(5 * time.Second)
	for {
		if err := q.Tick(); err != nil {
			t.Fatal(err)
		}
		jobsRes := mustOK(t, gpuCall(t, app, "GET", "/api/gpu/jobs", nil, nil), "list jobs")
		jobs, _ := jobsRes.body["jobs"].([]any)
		if len(jobs) > 0 {
			if j, ok := jobs[0].(map[string]any); ok && j["status"] == "running" {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("job did not reach running state within 5s: %s", jobsRes.raw)
		}
		time.Sleep(15 * time.Millisecond)
	}

	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview", nil, nil), "overview")
	pulse := ov.body["runtime_pulse"].(map[string]any)
	g := pulse["gpu"].(map[string]any)
	servers := g["servers"].([]any)
	if len(servers) != 1 {
		t.Fatalf("expected 1 server in pulse, got %d", len(servers))
	}
	srv := servers[0].(map[string]any)
	slots := srv["slots"].([]any)
	if len(slots) != 2 {
		t.Fatalf("expected 2 GPU slots, got %d", len(slots))
	}
	for i, raw := range slots {
		slot := raw.(map[string]any)
		if slot["ours"] != true || slot["state"] != "ours" {
			t.Fatalf("slot %d should be ours with empty gpu_indices: %v", i, slot)
		}
		if int64(slot["own_mem_pct"].(float64)) <= 0 || int64(slot["own_util_pct"].(float64)) <= 0 {
			t.Fatalf("slot %d missing blue bar shares: %v", i, slot)
		}
	}
}
