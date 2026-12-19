// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/modelaccounts"
)

// T-0740: quota_summary.show_remaining is true only when ARK knows a real
// remaining value; an API-type account without one carries
// remaining_note=not_reported so every client hides the remaining bar.
func TestModelAccountsQuotaSummaryShowRemaining(t *testing.T) {
	private, vals := modelAccountsTestEnv(t)
	vals["NODATA_KEY"] = "sk-nodata-secret-1"
	vals["CREDIT_KEY"] = "sk-credit-secret-2"
	app, _ := authDesktopApp(t)
	owner := sessionCookie(app, "owner")

	modelaccounts.QuotaHTTPGet = func(raw string, headers [][2]string, proxy string, direct bool) (int, []byte, error) {
		switch raw {
		case "https://credit-relay.example/api/usage/token":
			return 200, []byte(`{"code":true,"data":{"total_granted":100.0,"total_used":25.0,"total_available":75.0}}`), nil
		case "https://api.anthropic.com/api/oauth/usage":
			return 200, []byte(`{"five_hour":{"utilization":20.0,"resets_at":"2099-01-01T00:00:00Z"}}`), nil
		}
		return 404, []byte(`not found`), nil
	}

	create := func(body map[string]any) string {
		t.Helper()
		r := gpuCall(t, app, "POST", modelAccountsPath, body, owner)
		if r.code != 200 {
			t.Fatalf("create %v: %d %s", body["label"], r.code, r.raw)
		}
		return r.body["account"].(map[string]any)["id"].(string)
	}
	refresh := func(id string) map[string]any {
		t.Helper()
		r := gpuCall(t, app, "POST", modelAccountsPath+"/"+id+"/quota", nil, owner)
		if r.code != 200 || strings.Contains(r.raw, "secret") {
			t.Fatalf("refresh %s: %d %s", id, r.code, r.raw)
		}
		sum, _ := r.body["account"].(map[string]any)["quota_summary"].(map[string]any)
		if sum == nil {
			t.Fatalf("refresh %s: no quota_summary: %s", id, r.raw)
		}
		return sum
	}

	// 1. API-key relay without any quota endpoint -> no remaining, not_reported note.
	noData := create(map[string]any{
		"label": "No-data relay", "harness": "claude", "method": "api_key",
		"key_env": "NODATA_KEY", "base_url": "https://nodata-relay.example/v1",
	})
	sum := refresh(noData)
	if sum["show_remaining"] != false || sum["remaining_note"] != "not_reported" || sum["short_label"] != "" {
		t.Fatalf("no-data relay: want show_remaining=false + not_reported, got %v", sum)
	}

	// 2. API-key relay with a credit endpoint -> remaining shown, no note.
	credit := create(map[string]any{
		"label": "Credit relay", "harness": "claude", "method": "api_key",
		"key_env": "CREDIT_KEY", "base_url": "https://credit-relay.example/v1",
	})
	sum = refresh(credit)
	if sum["show_remaining"] != true || sum["remaining_note"] != nil || sum["short_label"] != "$75.00" {
		t.Fatalf("credit relay: want show_remaining=true $75.00, got %v", sum)
	}

	// 3. Subscription with usage windows -> remaining shown, no note.
	sub := create(map[string]any{"label": "Claude Sub", "harness": "claude", "method": "subscription"})
	if err := os.WriteFile(filepath.Join(private, "model-accounts", sub, ".credentials.json"),
		[]byte(`{"claudeAiOauth":{"accessToken":"sk-ant-oat01-secret","subscriptionType":"pro"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	sum = refresh(sub)
	if sum["show_remaining"] != true || sum["remaining_note"] != nil || sum["short_label"] != "80%" {
		t.Fatalf("subscription: want show_remaining=true 80%%, got %v", sum)
	}

	// The list endpoint agrees with the refresh answer.
	r := gpuCall(t, app, "GET", modelAccountsPath, nil, owner)
	if r.code != 200 {
		t.Fatalf("list: %d %s", r.code, r.raw)
	}
	seen := 0
	for _, raw := range r.body["accounts"].([]any) {
		acc := raw.(map[string]any)
		s, _ := acc["quota_summary"].(map[string]any)
		switch acc["id"] {
		case noData:
			seen++
			if s == nil || s["show_remaining"] != false || s["remaining_note"] != "not_reported" {
				t.Fatalf("list no-data relay: %v", s)
			}
		case credit, sub:
			seen++
			if s == nil || s["show_remaining"] != true || s["remaining_note"] != nil {
				t.Fatalf("list %v: %v", acc["label"], s)
			}
		}
	}
	if seen != 3 {
		t.Fatalf("expected 3 accounts in list, saw %d: %s", seen, r.raw)
	}

	// The home quota widget does not count the no-data relay as monitored.
	r = gpuCall(t, app, "GET", modelAccountsQuotaSummaryPath, nil, owner)
	if r.code != 200 {
		t.Fatalf("quota-summary: %d %s", r.code, r.raw)
	}
	if got := r.body["summary"].(map[string]any)["monitored"]; got != float64(2) {
		t.Fatalf("quota-summary monitored: want 2, got %v (%s)", got, r.raw)
	}
}
