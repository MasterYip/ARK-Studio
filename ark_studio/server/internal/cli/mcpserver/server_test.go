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
