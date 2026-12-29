// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package mcp

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
)

type stubCaller struct {
	calls []string
}

func (s *stubCaller) Do(_ context.Context, method, path string, _ url.Values, _ any) ([]byte, int, error) {
	s.calls = append(s.calls, method+" "+path)
	return []byte(`{"ok":true}`), 200, nil
}

func TestCatalogHasAll33ToolsAndReadOnlyClassification(t *testing.T) {
	tools := Tools()
	if len(tools) != 33 {
		t.Fatalf("expected 33 MCP tools, got %d", len(tools))
	}
	if !IsReadOnlyTool("ark_context_read", nil) || !IsReadOnlyTool("ark_setup_read", nil) || !IsReadOnlyTool("ark_rules_read", nil) {
		t.Fatalf("context/setup/rules read tools must be classified read-only")
	}
	if !IsReadOnlyTool("ark_unit_read", nil) || !IsReadOnlyTool("ark_unit_list", nil) || !IsReadOnlyTool("ark_device_list", nil) || !IsReadOnlyTool("ark_providers_list", nil) || !IsReadOnlyTool("ark_sessions_list", nil) {
		t.Fatalf("read tools must be classified read-only")
	}
	if !IsReadOnlyTool("ark_device_fs", map[string]any{"op": "list"}) || !IsReadOnlyTool("ark_device_fs", map[string]any{"op": "read"}) {
		t.Fatalf("ark_device_fs stat/list/read must be read-only")
	}
	if IsReadOnlyTool("ark_device_fs", map[string]any{"op": "write"}) || IsReadOnlyTool("ark_device_exec", nil) {
		t.Fatalf("ark_device_fs write and ark_device_exec must require write scope")
	}
	if !IsReadOnlyTool("ark_device_job", map[string]any{"action": "poll"}) || IsReadOnlyTool("ark_device_job", map[string]any{"action": "launch"}) {
		t.Fatalf("ark_device_job read vs write classification mismatch")
	}
	if !IsReadOnlyTool("ark_auto_research_control", map[string]any{"action": "status"}) {
		t.Fatalf("auto-research status must be read-only")
	}
	if IsReadOnlyTool("ark_auto_research_control", map[string]any{"action": "pause"}) {
		t.Fatalf("auto-research pause must require write scope")
	}
	for _, w := range []string{"ark_ask", "ark_presence", "ark_media_upload", "ark_unit_create", "ark_unit_update", "ark_unit_checkout", "ark_unit_release", "ark_link_create", "ark_review_submit", "ark_comment_reply", "ark_gpu_submit", "ark_queue_submit", "ark_queue_watch_external", "ark_session_spawn", "ark_peer_message", "ark_device_exec"} {
		if IsReadOnlyTool(w, nil) {
			t.Fatalf("write tool %s must not be read-only", w)
		}
	}
	// Verify the 6 newly added core MCP tools dispatch to the expected REST paths.
	caller := &stubCaller{}
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"ark_context_read", nil, "GET /context"},
		{"ark_setup_read", nil, "GET /setup"},
		{"ark_rules_read", nil, "GET /rules"},
		{"ark_rules_read", map[string]any{"doc": "agents/working-mode-core.md"}, "GET /docs/agents/working-mode-core.md"},
		{"ark_ask", map[string]any{"question": "Pick A or B?"}, "POST /ask"},
		{"ark_presence", map[string]any{"state": "active"}, "POST /presence"},
		{"ark_media_upload", map[string]any{"unit": "X-0001", "filename": "a.png", "data": "iVBORw0KGgo="}, "POST /media/upload"},
		{"ark_providers_list", nil, "GET /providers"},
		{"ark_sessions_list", map[string]any{"include_stopped": true}, "GET /sessions"},
		{"ark_session_spawn", map[string]any{"platform": "codex", "title": "Sub", "prompt": "hi"}, "POST /sessions"},
	}
	for i, tc := range cases {
		if _, err := CallTool(context.Background(), caller, "s_1", tc.name, tc.args); err != nil {
			t.Fatalf("CallTool(%s) error: %v", tc.name, err)
		}
		if caller.calls[i] != tc.want {
			t.Fatalf("CallTool(%s) routed to %q, want %q", tc.name, caller.calls[i], tc.want)
		}
	}
}

func TestHandlerScopeEnforcementAndBatch(t *testing.T) {
	caller := &stubCaller{}
	hRead := NewHandler(Options{
		Caller:                 caller,
		Version:                "2.4.3-test",
		DefaultProtocolVersion: ProtocolVersionHTTP,
		AllowWrite:             false,
	})

	// Write tool denied under read-only scope before reaching Caller.
	out, notifOnly, denied, err := hRead.HandlePayload(context.Background(), []byte(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ark_unit_create","arguments":{"type":"task","title":"nope"}}}`,
	))
	if err != nil || notifOnly || !denied {
		t.Fatalf("expected scopeDenied=true, got notifOnly=%v denied=%v err=%v out=%s", notifOnly, denied, err, string(out))
	}
	if len(caller.calls) != 0 {
		t.Fatalf("caller must not be invoked on scope-denied tool: %v", caller.calls)
	}

	// Read tool succeeds under read-only scope.
	out, notifOnly, denied, err = hRead.HandlePayload(context.Background(), []byte(
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ark_unit_list","arguments":{"limit":5}}}`,
	))
	if err != nil || notifOnly || denied || !strings.Contains(string(out), `"isError":false`) {
		t.Fatalf("expected read tool ok, got denied=%v err=%v out=%s", denied, err, string(out))
	}

	// Notification-only returns nil body + notificationOnly=true.
	out, notifOnly, denied, err = hRead.HandlePayload(context.Background(), []byte(
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
	))
	if err != nil || !notifOnly || denied || len(out) != 0 {
		t.Fatalf("expected notificationOnly, got notifOnly=%v len=%d err=%v", notifOnly, len(out), err)
	}

	// Batch JSON-RPC.
	out, notifOnly, denied, err = hRead.HandlePayload(context.Background(), []byte(`[
		{"jsonrpc":"2.0","id":10,"method":"ping"},
		{"jsonrpc":"2.0","method":"notifications/initialized"},
		{"jsonrpc":"2.0","id":11,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}
	]`))
	if err != nil || notifOnly || denied {
		t.Fatalf("batch failed: err=%v notifOnly=%v denied=%v", err, notifOnly, denied)
	}
	var batchResp []Response
	if err := json.Unmarshal(out, &batchResp); err != nil || len(batchResp) != 2 {
		t.Fatalf("expected 2 batch responses, got %d (%v): %s", len(batchResp), err, string(out))
	}
}
