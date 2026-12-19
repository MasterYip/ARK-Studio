// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/sessions"
)

func TestRuntimeTokenSeriesGoOnlyRouteRegistered(t *testing.T) {
	want := "goonly:exact:" + runtimeTokenSeriesPath
	for _, r := range GoOnlyRoutes {
		if r.ID == want {
			return
		}
	}
	t.Fatalf("%s missing from GoOnlyRoutes", want)
}

func TestRuntimeTokenSeriesAllSessionsNotCrowdedOutByRunning(t *testing.T) {
	app := homeApp(t)
	created := homeCreate(t, app, "CrowdProj", "")
	pid := created.ID()
	proj := map[string]any{"id": pid, "name": "CrowdProj"}

	now := clock.Now().UTC().Truncate(time.Minute)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })

	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")

	// Seed 8 running sessions with tiny traffic (100..800 tokens).
	// Under the old maxSeries=max(6, min(12, runningCount))=8 + running-first rule,
	// these 8 sessions completely crowded out every historical stopped session.
	var wantTotal float64
	for i := 1; i <= 8; i++ {
		tok := int64(i * 100)
		wantTotal += float64(tok)
		at := now.Add(-time.Duration(i) * time.Minute).Format(time.RFC3339)
		writeRollupSession(t, sessRoot, fmt.Sprintf("s_run000000%d", i), map[string]any{
			"title": fmt.Sprintf("Live %d", i), "platform": "claude", "status": "running",
			"project": proj, "created_at": at, "last_activity_at": at,
			"usage": map[string]any{"input_tokens": tok, "output_tokens": 0, "total_tokens": tok},
		}, []map[string]any{
			{"t": at, "line": fmt.Sprintf(`{"type":"result","result":"ok","usage":{"input_tokens":%d,"output_tokens":0}}`, tok)},
		})
	}
	// Seed 5 stopped historical sessions with heavy token usage (100k..500k) within 24h.
	for i := 1; i <= 5; i++ {
		tok := int64(i * 100_000)
		wantTotal += float64(tok)
		at := now.Add(-time.Duration(i+2) * time.Hour).Format(time.RFC3339)
		writeRollupSession(t, sessRoot, fmt.Sprintf("s_hist00000%d", i), map[string]any{
			"title": fmt.Sprintf("Hist Heavy %d", i), "platform": "codex", "status": "stopped",
			"project": proj, "created_at": at, "last_activity_at": at,
			"usage": map[string]any{"input_tokens": tok, "output_tokens": 0, "total_tokens": tok},
		}, []map[string]any{
			{"t": at, "line": fmt.Sprintf(`{"type":"result","result":"ok","usage":{"input_tokens":%d,"output_tokens":0}}`, tok)},
		})
	}

	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	// Keep the 8 running sessions marked running in memory (Open stops non-relayed sessions).
	for i := 1; i <= 8; i++ {
		if s, err := mgr.Get(fmt.Sprintf("s_run000000%d", i)); err == nil {
			s.Meta.Set("status", "running")
		}
	}
	app.Sessions = mgr

	checkTS := func(label string, ts map[string]any) {
		t.Helper()
		sessionsArr, _ := ts["sessions"].([]any)
		if len(sessionsArr) != 13 {
			t.Fatalf("%s: expected all 13 sessions (5 historical + 8 running), got %d", label, len(sessionsArr))
		}
		if ts["session_count"] != float64(13) || ts["running_count"] != float64(8) {
			t.Fatalf("%s: unexpected session_count=%v running_count=%v", label, ts["session_count"], ts["running_count"])
		}
		// Top 5 must be the 5 heavy stopped historical sessions in strictly descending order!
		for idx, wantID := range []string{"s_hist000005", "s_hist000004", "s_hist000003", "s_hist000002", "s_hist000001"} {
			got := sessionsArr[idx].(map[string]any)["id"]
			if got != wantID {
				t.Fatalf("%s: rank %d got %v, want %s (historical must not be crowded out)", label, idx, got, wantID)
			}
		}
		var sum float64
		for _, raw := range ts["buckets"].([]any) {
			sum += raw.(map[string]any)["total"].(float64)
		}
		if sum != wantTotal {
			t.Fatalf("%s: bucket sum got %v, want %v", label, sum, wantTotal)
		}
	}

	ov := mustOK(t, gpuCall(t, app, "GET", "/api/project/overview?pulse_window=24h", nil, nil), "ov 24h")
	checkTS("overview", ov.body["runtime_pulse"].(map[string]any)["token_series"].(map[string]any))

	rt := mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project="+pid+"&pulse_window=24h", nil, nil), "runtime 24h")
	checkTS("runtime-endpoint", rt.body["token_series"].(map[string]any))
}

func TestMyBoardTopLevelTokenSeriesAndBatchEndpointIncludeHistoricalOnlyProject(t *testing.T) {
	app := homeApp(t)
	pActive := homeCreate(t, app, "ActiveProj", "")
	pHist := homeCreate(t, app, "HistOnlyProj", "")
	agent := agentHeaders(app)

	// Give ActiveProj one open decision so it appears in /api/me/board projects[].
	// HistOnlyProj has 0 needs cards and 0 running agents -> omitted from projects[] cards,
	// yet its historical token usage MUST appear in board top-level token_series & /api/runtime/token-series.
	mustOK(t, gpuCall(t, app, "POST", "/api/agent/v1/units", map[string]any{
		"type": "decision", "title": "Active decision", "body": "pick", "status": "open",
	}, map[string]string{
		"Authorization": agent["Authorization"],
		"X-ARK-Project": pActive.ID(),
	}), "seed active decision")

	now := clock.Now().UTC().Truncate(time.Minute)
	pinned := now
	clock.SetReplay(&pinned)
	t.Cleanup(func() { clock.SetReplay(nil) })

	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")
	t1h := now.Add(-30 * time.Minute).Format(time.RFC3339)
	t12h := now.Add(-12 * time.Hour).Format(time.RFC3339)

	writeRollupSession(t, sessRoot, "s_act0000001", map[string]any{
		"title": "Active Recent", "platform": "claude", "status": "stopped",
		"project":    map[string]any{"id": pActive.ID(), "name": "ActiveProj"},
		"created_at": t1h, "last_activity_at": t1h,
		"usage": map[string]any{"input_tokens": 1000, "output_tokens": 500, "total_tokens": 1500},
	}, []map[string]any{
		{"t": t1h, "line": `{"type":"result","result":"ok","usage":{"input_tokens":1000,"output_tokens":500}}`},
	})
	writeRollupSession(t, sessRoot, "s_histproj01", map[string]any{
		"title": "HistOnly Stopped", "platform": "codex", "status": "stopped",
		"project":    map[string]any{"id": pHist.ID(), "name": "HistOnlyProj"},
		"created_at": t12h, "last_activity_at": t12h,
		"usage": map[string]any{"input_tokens": 200_000, "output_tokens": 50_000, "total_tokens": 250_000},
	}, []map[string]any{
		{"t": t12h, "line": `{"type":"result","result":"ok","usage":{"input_tokens":200000,"output_tokens":50000}}`},
	})

	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatal(err)
	}
	app.Sessions = mgr

	sumBuckets := func(ts map[string]any) float64 {
		var tot float64
		for _, raw := range ts["buckets"].([]any) {
			tot += raw.(map[string]any)["total"].(float64)
		}
		return tot
	}

	// 1. /api/me/board?pulse_window=24h omits HistOnlyProj from projects[] feed cards,
	//    but includes its 250,000 tokens in top-level token_series.
	mb := mustOK(t, gpuCall(t, app, "GET", "/api/me/board?fresh=1&pulse_window=24h", nil, nil), "me/board 24h")
	projs := mb.body["projects"].([]any)
	for _, raw := range projs {
		if raw.(map[string]any)["id"] == pHist.ID() {
			t.Fatalf("HistOnlyProj with 0 needs and 0 running should not clutter /api/me/board projects[]")
		}
	}
	topTS, ok := mb.body["token_series"].(map[string]any)
	if !ok {
		t.Fatalf("missing top-level token_series in /api/me/board: %s", mb.raw)
	}
	if got := sumBuckets(topTS); got != 251_500 {
		t.Fatalf("board top-level token_series 24h sum got %v, want 251500", got)
	}
	topSess := topTS["sessions"].([]any)
	if len(topSess) != 2 || topSess[0].(map[string]any)["id"] != "s_histproj01" || topSess[0].(map[string]any)["project_id"] != pHist.ID() {
		t.Fatalf("unexpected board top-level sessions: %v", topSess)
	}

	// 2. Batch multi-window endpoint returns all 4 scopes in one RTT.
	batch := mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project=all&windows=6h,24h,3d,7d&pulse_window=24h", nil, nil), "batch")
	wins, ok := batch.body["windows"].(map[string]any)
	if !ok {
		t.Fatalf("missing windows map in batch response: %s", batch.raw)
	}
	if _, ok := batch.body["token_series"].(map[string]any); !ok {
		t.Fatalf("expected token_series when pulse_window is also provided")
	}
	wantLens := map[string]int{"6h": 72, "24h": 96, "3d": 72, "7d": 84}
	wantSums := map[string]float64{"6h": 1500, "24h": 251_500, "3d": 251_500, "7d": 251_500}
	for k, wLen := range wantLens {
		ts, ok := wins[k].(map[string]any)
		if !ok {
			t.Fatalf("missing window %s in batch response", k)
		}
		if gotLen := len(ts["buckets"].([]any)); gotLen != wLen {
			t.Fatalf("window %s expected %d buckets, got %d", k, wLen, gotLen)
		}
		if gotSum := sumBuckets(ts); gotSum != wantSums[k] {
			t.Fatalf("window %s sum got %v, want %v", k, gotSum, wantSums[k])
		}
	}
}

func TestRuntimeTokenSeriesAuthAndProjectIsolation(t *testing.T) {
	app, ownerProjID := authDesktopApp(t)
	_ = createTestUser(t, app, "outsider", "member")

	// Unauthenticated -> 401.
	if r := gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project=all&windows=6h,24h", nil, nil); r.code != 401 {
		t.Fatalf("expected 401 for unauthenticated request, got %d %s", r.code, r.raw)
	}
	// Outsider without membership in ownerProjID -> 404.
	outsiderHdr := sessionCookie(app, "outsider")
	if r := gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project="+ownerProjID+"&pulse_window=6h", nil, outsiderHdr); r.code != 404 {
		t.Fatalf("expected 404 for inaccessible project, got %d %s", r.code, r.raw)
	}
	// Owner requesting own project -> 200.
	ownerHdr := sessionCookie(app, "owner")
	mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project="+ownerProjID+"&pulse_window=6h", nil, ownerHdr), "owner single project")

	// Paired mobile phones (both full and read_only) can GET /api/runtime/token-series
	// across visible projects and single project, while writes are rejected.
	app.Bind("0.0.0.0", 8765)
	grant(t, app, ownerProjID, "ana", "read")
	fullTok, _ := pairPhone(t, app, "ana", ownerProjID, "full")
	fullPhone := mobileHeader(fullTok)
	fullPhone["X-ARK-Project"] = ownerProjID
	mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project=all&windows=6h,24h,3d,7d", nil, fullPhone), "full phone batch")
	mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project="+ownerProjID+"&windows=6h,24h,3d,7d", nil, fullPhone), "full phone single")
	if r := gpuCall(t, app, "POST", runtimeTokenSeriesPath, map[string]any{}, fullPhone); r.code != 403 {
		t.Fatalf("expected 403 for POST %s from paired phone, got %d %s", runtimeTokenSeriesPath, r.code, r.raw)
	}

	roTok, _ := pairPhone(t, app, "ana", ownerProjID, "read_only")
	roPhone := mobileHeader(roTok)
	roPhone["X-ARK-Project"] = ownerProjID
	mustOK(t, gpuCall(t, app, "GET", runtimeTokenSeriesPath+"?project=all&windows=6h,24h,3d,7d", nil, roPhone), "read_only phone batch")
}
