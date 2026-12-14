// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

func TestClaudeRateLimitMergeMultipleWindows(t *testing.T) {
	ev5h, _ := pyjson.LoadsObject(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","resetsAt":1764500000,"utilization":0.28}}`)
	ev7d, _ := pyjson.LoadsObject(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed_warning","rateLimitType":"seven_day","resetsAt":1764900000,"utilization":0.85}}`)

	rl5 := RateLimitsFromEvent(ev5h, "2026-12-13T10:00:00Z")
	rl7 := RateLimitsFromEvent(ev7d, "2026-12-13T10:01:00Z")
	merged := MergeRateLimits(rl5, rl7)
	if merged == nil {
		t.Fatal("expected merged rate limits")
	}
	windows, _ := merged.Value("windows").([]any)
	if len(windows) != 2 {
		t.Fatalf("expected 2 merged windows (five_hour + seven_day), got %d: %s", len(windows), pyjson.Dumps(merged))
	}
	w0 := windows[0].(*pyjson.Object)
	w1 := windows[1].(*pyjson.Object)
	if w0.Value("name") != "five_hour" || w0.Value("window_minutes") != int64(300) || w0.Value("remaining_percent") != 72.0 {
		t.Fatalf("unexpected five_hour window: %s", pyjson.Dumps(w0))
	}
	if w1.Value("name") != "seven_day" || w1.Value("window_minutes") != int64(10080) || w1.Value("remaining_percent") != 15.0 {
		t.Fatalf("unexpected seven_day window: %s", pyjson.Dumps(w1))
	}
	if merged.Value("status") != "allowed_warning" {
		t.Fatalf("expected allowed_warning, got %v", merged.Value("status"))
	}

	// Updating five_hour later must keep seven_day intact.
	ev5h2, _ := pyjson.LoadsObject(`{"type":"rate_limit_event","rate_limit_info":{"status":"allowed","rateLimitType":"five_hour","resetsAt":1764500000,"utilization":0.40}}`)
	merged2 := MergeRateLimits(merged, RateLimitsFromEvent(ev5h2, "2026-12-13T10:05:00Z"))
	win2, _ := merged2.Value("windows").([]any)
	if len(win2) != 2 {
		t.Fatalf("expected 2 windows after update, got %d", len(win2))
	}
	if win2[0].(*pyjson.Object).Value("used_percent") != 40.0 || win2[1].(*pyjson.Object).Value("used_percent") != 85.0 {
		t.Fatalf("expected updated five_hour + preserved seven_day: %s", pyjson.Dumps(merged2))
	}
}

func TestParseClaudeOAuthUsage(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	body := []byte(`{
		"five_hour": {"utilization": 32.5, "resets_at": "2026-12-13T15:00:00Z"},
		"seven_day": {"utilization": 55.0, "resets_at": "2026-12-18T00:00:00Z"},
		"seven_day_opus": {"utilization": 10.0, "resets_at": "2026-12-18T00:00:00Z"}
	}`)
	rl := ParseClaudeOAuthUsage(body, now)
	if rl == nil {
		t.Fatal("expected parsed Claude OAuth usage")
	}
	if rl.Value("source") != "claude" || rl.Value("status") != "allowed" {
		t.Fatalf("unexpected header: %s", pyjson.Dumps(rl))
	}
	windows, _ := rl.Value("windows").([]any)
	if len(windows) != 3 {
		t.Fatalf("expected 3 windows, got %d", len(windows))
	}
	w0 := windows[0].(*pyjson.Object)
	if w0.Value("name") != "five_hour" || w0.Value("used_percent") != 32.5 || w0.Value("remaining_percent") != 67.5 || w0.Value("window_minutes") != int64(300) {
		t.Fatalf("unexpected five_hour: %s", pyjson.Dumps(w0))
	}
}

func TestParseCodexWhamUsage(t *testing.T) {
	now := time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC)
	body := []byte(`{
		"plan_type": "pro",
		"rate_limit": {
			"allowed": true,
			"limit_reached": false,
			"primary_window": {"used_percent": 18, "limit_window_seconds": 18000, "reset_after_seconds": 3600},
			"secondary_window": {"used_percent": 62.4, "limit_window_seconds": 604800, "reset_at": 1766000000}
		}
	}`)
	rl := ParseCodexWhamUsage(body, now)
	if rl == nil {
		t.Fatal("expected parsed Codex WHAM usage")
	}
	if rl.Value("source") != "codex" || rl.Value("plan") != "pro" || rl.Value("status") != "allowed" {
		t.Fatalf("unexpected codex header: %s", pyjson.Dumps(rl))
	}
	windows, _ := rl.Value("windows").([]any)
	if len(windows) != 2 {
		t.Fatalf("expected 2 windows, got %d", len(windows))
	}
	w0 := windows[0].(*pyjson.Object)
	if w0.Value("name") != "primary" || w0.Value("remaining_percent") != 82.0 || w0.Value("window_minutes") != int64(300) || w0.Value("resets_at") != "2026-12-13T13:00:00Z" {
		t.Fatalf("unexpected primary window: %s", pyjson.Dumps(w0))
	}
	w1 := windows[1].(*pyjson.Object)
	if w1.Value("name") != "secondary" || w1.Value("remaining_percent") != 37.6 || w1.Value("window_minutes") != int64(10080) {
		t.Fatalf("unexpected secondary window: %s", pyjson.Dumps(w1))
	}
}
