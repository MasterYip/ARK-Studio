// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMCPStdioServerLifecycleAndTools(t *testing.T) {
	var seenHeaders http.Header
	var seenPeerBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenHeaders = r.Header.Clone()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/api/agent/v1/units/T-0518":
			_, _ = w.Write([]byte(`{"ok":true,"unit":{"uid":"T-0518","title":"Demo","content_hash":"sha256:abc123"}}`))
		case r.Method == "POST" && r.URL.Path == "/api/agent/v1/sessions/s_target/message":
			_ = json.NewDecoder(r.Body).Decode(&seenPeerBody)
			_, _ = w.Write([]byte(`{"ok":true,"delivery":{"status":"queued_note","delivery_mode":"note","woken":false}}`))
		case r.Method == "GET" && r.URL.Path == "/api/agent/v1/updates":
			_, _ = w.Write([]byte(`{"ok":true,"count":0,"items":[]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := &Client{
		BaseURL:   ts.URL + "/api/agent/v1",
		Token:     "tok_test_secret",
		Project:   "prj_demo",
		SessionID: "s_self",
		HTTP:      ts.Client(),
	}
	srv := New(client, "2.3.6-test")

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ark_unit_read","arguments":{"uid":"T-0518"}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ark_peer_message","arguments":{"session_id":"s_target","body":"bg hint","delivery_mode":"note","idempotency_key":"k1"}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"resources/read","params":{"uri":"ark://updates"}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 5 {
		t.Fatalf("expected 5 JSON-RPC responses (notification produces none), got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"ark-server-mcp"`) {
		t.Fatalf("initialize response missing serverInfo: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"ark_unit_update"`) || !strings.Contains(lines[1], `"ark_claim_checks"`) {
		t.Fatalf("tools/list missing expected tools: %s", lines[1])
	}
	if !strings.Contains(lines[2], `sha256:abc123`) {
		t.Fatalf("ark_unit_read did not return content_hash: %s", lines[2])
	}
	if seenPeerBody["delivery_mode"] != "note" || seenPeerBody["idempotency_key"] != "k1" {
		t.Fatalf("ark_peer_message did not forward delivery_mode/idempotency_key: %+v", seenPeerBody)
	}
	if seenHeaders.Get("Authorization") != "Bearer tok_test_secret" || seenHeaders.Get("X-Ark-Project") != "prj_demo" {
		t.Fatalf("missing auth/project headers: %+v", seenHeaders)
	}
	if !strings.Contains(lines[4], `ark://updates`) {
		t.Fatalf("resources/read did not return ark://updates: %s", lines[4])
	}
}

func TestMCPGPUSubmitForwardsIdempotencyFields(t *testing.T) {
	var seenBody map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && r.URL.Path == "/api/agent/v1/gpu/jobs" {
			_ = json.NewDecoder(r.Body).Decode(&seenBody)
			_, _ = w.Write([]byte(`{"job":{"id":"gpu_mcp_12345678","status":"queued","idempotency_key":"mcp-idem-1"}}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer ts.Close()

	client := &Client{
		BaseURL:   ts.URL + "/api/agent/v1",
		Token:     "tok_test_secret",
		Project:   "prj_demo",
		SessionID: "s_self",
		HTTP:      ts.Client(),
	}
	srv := New(client, "2.3.6-test")

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ark_gpu_submit","arguments":{"job":"train-1","command":"python train.py","work_dir":"/tmp","idempotency_key":"mcp-idem-1","job_id":"gpu_mcp_12345678","dedupe_active_name":true}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("expected 2 responses, got %d:\n%s", len(lines), out.String())
	}
	for _, want := range []string{`"idempotency_key"`, `"job_id"`, `"dedupe_active_name"`} {
		if !strings.Contains(lines[0], want) {
			t.Fatalf("tools/list ark_gpu_submit schema missing %s: %s", want, lines[0])
		}
	}
	if seenBody["idempotency_key"] != "mcp-idem-1" || seenBody["job_id"] != "gpu_mcp_12345678" || seenBody["dedupe_active_name"] != true {
		t.Fatalf("ark_gpu_submit did not forward idempotency fields: %+v", seenBody)
	}
	if seenBody["session"] != "s_self" {
		t.Fatalf("ark_gpu_submit did not populate default session: %+v", seenBody)
	}
}

func TestMCPRRSIAndAutoResearchTools(t *testing.T) {
	var paths []string
	var bodies []map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		paths = append(paths, r.Method+" "+r.URL.Path)
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		switch r.URL.Path {
		case "/api/agent/v1/skills/rrsi/leakage":
			_, _ = w.Write([]byte(`{"ok":true,"findings":[]}`))
		case "/api/agent/v1/skills/auto-research/decide":
			_, _ = w.Write([]byte(`{"result":{"verdict":"keep","winner":"v1"}}`))
		case "/api/agent/v1/skills/auto-research/validate":
			_, _ = w.Write([]byte(`{"ok":true,"errors":[]}`))
		case "/api/agent/v1/units/T-0708/auto-research":
			_, _ = w.Write([]byte(`{"ok":true,"enabled":true,"run":{"status":"proposing"}}`))
		case "/api/agent/v1/units/T-0708/auto-research/pause":
			_, _ = w.Write([]byte(`{"ok":true,"run":{"status":"paused"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := &Client{
		BaseURL:   ts.URL + "/api/agent/v1",
		Token:     "arka_test_token",
		Project:   "prj_demo",
		SessionID: "s_self",
		HTTP:      ts.Client(),
	}
	srv := New(client, "2.4.1-test")

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ark_rrsi_eval","arguments":{"action":"leakage","payload":{"text":"clean diff"}}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ark_auto_research_decide","arguments":{"direction":"lower_is_better","incumbent":{"score":1.25},"candidates":[{"variant":"v1","score":1.20}]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ark_auto_research_decide","arguments":{"action":"validate","payload":{"kind":"spec","metric":"val_bpb"}}}}`,
		`{"jsonrpc":"2.0","id":5,"method":"tools/call","params":{"name":"ark_rrsi_eval","arguments":{"action":"../setup/confirm"}}}`,
		`{"jsonrpc":"2.0","id":6,"method":"tools/call","params":{"name":"ark_auto_research_control","arguments":{"uid":"T-0708","action":"status"}}}`,
		`{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"ark_auto_research_control","arguments":{"uid":"T-0708","action":"pause"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 7 {
		t.Fatalf("expected 7 responses, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"ark_rrsi_eval"`) || !strings.Contains(lines[0], `"ark_auto_research_decide"`) || !strings.Contains(lines[0], `"ark_auto_research_control"`) {
		t.Fatalf("tools/list missing new RRSI/auto-research tools: %s", lines[0])
	}
	if len(paths) != 5 {
		t.Fatalf("expected exactly 5 HTTP calls (traversal action must be rejected client-side), got %v", paths)
	}
	if paths[3] != "GET /api/agent/v1/units/T-0708/auto-research" || paths[4] != "POST /api/agent/v1/units/T-0708/auto-research/pause" {
		t.Fatalf("unexpected ark_auto_research_control calls: %v", paths[3:])
	}
	if paths[0] != "POST /api/agent/v1/skills/rrsi/leakage" || bodies[0]["text"] != "clean diff" {
		t.Fatalf("unexpected ark_rrsi_eval call: %s %+v", paths[0], bodies[0])
	}
	if paths[1] != "POST /api/agent/v1/skills/auto-research/decide" || bodies[1]["direction"] != "lower_is_better" {
		t.Fatalf("unexpected ark_auto_research_decide default call: %s %+v", paths[1], bodies[1])
	}
	if paths[2] != "POST /api/agent/v1/skills/auto-research/validate" || bodies[2]["kind"] != "spec" {
		t.Fatalf("unexpected ark_auto_research_decide validate call: %s %+v", paths[2], bodies[2])
	}
	if !strings.Contains(lines[4], `"isError":true`) {
		t.Fatalf("expected invalid action to return MCP tool error, got: %s", lines[4])
	}
}

func TestMCPRepoMaintenanceTool(t *testing.T) {
	var paths []string
	var bodies []map[string]any
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		paths = append(paths, r.Method+" "+r.URL.Path)
		var b map[string]any
		_ = json.NewDecoder(r.Body).Decode(&b)
		bodies = append(bodies, b)
		switch r.URL.Path {
		case "/api/agent/v1/skills/repo-maintenance/validate":
			_, _ = w.Write([]byte(`{"ok":true,"errors":[],"warnings":[]}`))
		case "/api/agent/v1/skills/repo-maintenance/render":
			_, _ = w.Write([]byte(`{"skill":"repo-maintenance","template":"preflight_report.md","text":"# Preflight"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	client := &Client{
		BaseURL:   ts.URL + "/api/agent/v1",
		Token:     "arka_test_token",
		Project:   "prj_demo",
		SessionID: "s_self",
		HTTP:      ts.Client(),
	}
	srv := New(client, "2.4.1-test")

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ark_repo_maintenance_validate","arguments":{"mode":"pr","head_sha":"eb0e7929","branch":"feat/test","exit_code":0,"steps":[{"name":"spdx-headers","status":"PASS","command":"check"}]}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ark_repo_maintenance_validate","arguments":{"action":"render","payload":{"template":"preflight_report.md"}}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"ark_repo_maintenance_validate","arguments":{"action":"../setup/confirm"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 responses, got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"ark_repo_maintenance_validate"`) {
		t.Fatalf("tools/list missing ark_repo_maintenance_validate: %s", lines[0])
	}
	if len(paths) != 2 {
		t.Fatalf("expected exactly 2 HTTP calls (traversal must be rejected client-side), got %v", paths)
	}
	if paths[0] != "POST /api/agent/v1/skills/repo-maintenance/validate" || bodies[0]["head_sha"] != "eb0e7929" {
		t.Fatalf("unexpected validate call: %s %+v", paths[0], bodies[0])
	}
	if paths[1] != "POST /api/agent/v1/skills/repo-maintenance/render" || bodies[1]["template"] != "preflight_report.md" {
		t.Fatalf("unexpected render call: %s %+v", paths[1], bodies[1])
	}
	if !strings.Contains(lines[3], `"isError":true`) {
		t.Fatalf("expected traversal action to return MCP error, got: %s", lines[3])
	}
}
