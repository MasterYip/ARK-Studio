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

func TestMCPCheckoutAndReleaseTools(t *testing.T) {
	var checkoutBody map[string]any
	released := false
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/api/agent/v1/units/T-0759/checkout":
			_ = json.NewDecoder(r.Body).Decode(&checkoutBody)
			_, _ = w.Write([]byte(`{"ok":true,"uid":"T-0759","checkout":{"session_id":"s_self","expires_at":"2026-12-18T03:00:00Z"},"renewed":false,"reclaimed":false}`))
		case r.Method == "POST" && r.URL.Path == "/api/agent/v1/units/T-0759/release":
			released = true
			_, _ = w.Write([]byte(`{"ok":true,"uid":"T-0759","released":true,"forced":false}`))
		case r.Method == "POST" && r.URL.Path == "/api/agent/v1/units/T-0760/checkout":
			w.WriteHeader(http.StatusConflict)
			_, _ = w.Write([]byte(`{"ok":false,"error":{"status":409,"code":"UNIT_CHECKED_OUT","message":"already checked out"},"checkout":{"session_id":"s_other"}}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	// Verify both tools are advertised.
	names := map[string]bool{}
	for _, td := range Tools() {
		names[td.Name] = true
	}
	if !names["ark_unit_checkout"] || !names["ark_unit_release"] {
		t.Fatalf("missing checkout/release MCP tools in Tools(): %+v", names)
	}

	client := &Client{BaseURL: ts.URL + "/api/agent/v1", Token: "tok", Project: "prj", SessionID: "s_self", HTTP: ts.Client()}
	srv := New(client, "test")
	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ark_unit_checkout","arguments":{"uid":"T-0759","ttl_seconds":900,"note":"implement lock"}}}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"ark_unit_release","arguments":{"uid":"T-0759"}}}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"ark_unit_checkout","arguments":{"uid":"T-0760"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := srv.Serve(context.Background(), strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 3 {
		t.Fatalf("expected 3 responses, got %d:\n%s", len(lines), out.String())
	}
	if checkoutBody["note"] != "implement lock" || checkoutBody["ttl_seconds"] != float64(900) {
		t.Fatalf("unexpected checkout payload: %+v", checkoutBody)
	}
	if !released {
		t.Fatalf("expected ark_unit_release to invoke POST /units/T-0759/release")
	}
	if !strings.Contains(lines[2], "409") || !strings.Contains(lines[2], "UNIT_CHECKED_OUT") {
		t.Fatalf("expected 409 UNIT_CHECKED_OUT error surfaced for T-0760, got: %s", lines[2])
	}
}
