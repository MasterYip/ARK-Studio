// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"net/url"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/sessions"
)

func TestAgentSessionThroughputHTTPAndUnchangedShortCircuit(t *testing.T) {
	t.Parallel()
	app, proj := authDesktopApp(t)
	setIsolation(t, app, map[string]any{"enforced": false})
	hdr := as(app, "owner", proj)

	sid := "s_20261215164500tp0001"
	tAt := time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)
	sessRoot := filepath.Join(filepath.Dir(app.Root), "sessions")
	writeRollupSession(t, sessRoot, sid, map[string]any{
		"title":            "Throughput API check",
		"platform":         "claude",
		"status":           "stopped",
		"owner":            "owner",
		"project":          map[string]any{"id": proj, "name": "Team"},
		"created_at":       tAt,
		"last_activity_at": tAt,
		"throughput_summary": map[string]any{
			"last_turn_tps":         64.2,
			"last_turn_source":      "reported",
			"session_avg_tps":       61.5,
			"session_source":        "reported",
			"ttft_ms":               820,
			"ttft_exact":            true,
			"active_gen_ms":         12400,
			"tool_wait_ms":          3100,
			"turn_output_tokens":    796,
			"session_output_tokens": 1520,
			"calib_factor":          1.04,
			"harness":               "claude",
			"updated_ms":            1765810000000,
		},
	}, []map[string]any{
		{"t": tAt, "line": `{"type":"assistant","uuid":"u1","session_id":"s1","message":{"content":[{"type":"text","text":"Verified throughput payload."}]}}`},
		{"t": tAt, "line": `{"type":"result","uuid":"u2","session_id":"s1","result":"ok","usage":{"input_tokens":1000,"output_tokens":796}}`},
	})

	mgr, err := sessions.Open(sessRoot)
	if err != nil {
		t.Fatalf("sessions.Open: %v", err)
	}
	app.Sessions = mgr

	// 1. Session list (Public) includes hydrated throughput from meta.json.
	listResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions", nil, hdr), "list sessions")
	byID := sessionIDSet(t, listResp.body)
	pub := byID[sid]
	if pub == nil {
		t.Fatalf("session %s not in list", sid)
	}
	tpPub, _ := pub["throughput"].(map[string]any)
	if tpPub == nil || tpPub["phase"] != "settled" || tpPub["last_turn_tps"] != 64.2 || tpPub["last_turn_source"] != "reported" {
		t.Fatalf("unexpected Public() throughput: %v", pub["throughput"])
	}

	// 2. Single-session detail includes throughput.
	detResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions/"+sid, nil, hdr), "session detail")
	detSess, _ := detResp.body["session"].(map[string]any)
	tpDet, _ := detSess["throughput"].(map[string]any)
	if tpDet == nil || tpDet["session_avg_tps"] != 61.5 || tpDet["ttft_exact"] != true {
		t.Fatalf("unexpected detail throughput: %v", detSess["throughput"])
	}

	// 3. /transcript full payload includes throughput and signature.
	trResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions/"+sid+"/transcript", nil, hdr), "full transcript")
	sig, _ := trResp.body["signature"].(string)
	if sig == "" {
		t.Fatalf("expected non-empty transcript signature: %v", trResp.body)
	}
	tpFull, _ := trResp.body["throughput"].(map[string]any)
	if tpFull == nil || tpFull["last_turn_tps"] != 64.2 || tpFull["tool_wait_ms"] != float64(3100) {
		t.Fatalf("unexpected full transcript throughput: %v", trResp.body["throughput"])
	}

	// 4. /transcript?known=<sig> returns unchanged:true AND throughput for in-place UI polling.
	shortResp := mustOK(t, gpuCall(t, app, "GET", "/api/agent-sessions/"+sid+"/transcript?known="+url.QueryEscape(sig), nil, hdr), "unchanged transcript")
	if shortResp.body["unchanged"] != true {
		t.Fatalf("expected unchanged=true, got %v", shortResp.body)
	}
	tpShort, _ := shortResp.body["throughput"].(map[string]any)
	if tpShort == nil || tpShort["last_turn_tps"] != 64.2 || tpShort["phase"] != "settled" {
		t.Fatalf("expected throughput on unchanged:true short-circuit, got %v", shortResp.body)
	}
}
