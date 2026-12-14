// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package providers

import (
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
)

const agyUsageStream = `{"event":"command_result","command":{}}
{"event":"result","result":{"conversation_id":"","status":"SUCCESS","num_turns":0,"command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","name":"Weekly Limit Remaining","window":"weekly","remaining_fraction":0.9573,"reset_time":"2026-12-08T06:04:58Z"},{"id":"gemini-5h","window":"5h","remaining_fraction":0.9694,"reset_time":"2026-12-01T16:04:58Z"}]},{"name":"Claude and GPT models","buckets":[{"id":"3p-5h","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}}`

const agyUsageJSON = `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[{"name":"Gemini Models","buckets":[{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.9573,"reset_time":"2026-12-08T06:04:58Z"}]}]}}}`

func TestAntigravityUsage(t *testing.T) {
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, out := range []string{agyUsageStream, agyUsageJSON} {
		got := AntigravityUsage([]byte(out), at)
		if got == nil {
			t.Fatalf("no quota: %s", out)
		}
		w := got.Value("windows").([]any)[0].(*pyjson.Object)
		if got.Value("source") != "antigravity" || got.Value("status") != "allowed" || w.Value("group") != "Gemini" ||
			w.Value("window_minutes") != int64(10080) || w.Value("remaining_percent") != 95.7 || w.Value("used_percent") != 4.3 ||
			w.Value("resets_at") != "2026-12-08T06:04:58Z" {
			t.Fatalf("parsed: %s", pyjson.Dumps(got))
		}
	}
	got := AntigravityUsage([]byte(agyUsageStream), at)
	ws := got.Value("windows").([]any)
	last := ws[len(ws)-1].(*pyjson.Object)
	if len(ws) != 3 || last.Value("group") != "Claude/GPT" || last.Value("resets_at") != nil {
		t.Fatalf("an untouched bucket has no reset time: %s", pyjson.Dumps(got))
	}
	if AntigravityUsage([]byte("Error: not signed in"), at) != nil {
		t.Fatal("no quota in an error")
	}
}

func TestAntigravityUsageMultiGroupPartialVsFullExhaustion(t *testing.T) {
	at := time.Date(2026, 12, 13, 14, 40, 0, 0, time.UTC)
	// Partial exhaustion: Claude/GPT 7d is 0%, Gemini 7d (86%) and 5h (92%) are healthy.
	partial := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
		`{"name":"Gemini Models","buckets":[` +
		`{"id":"gemini-weekly","window":"weekly","remaining_fraction":0.86,"reset_time":"2026-12-20T06:32:00Z"},` +
		`{"id":"gemini-5h","window":"5h","remaining_fraction":0.92,"reset_time":"2026-12-13T18:17:00Z"}]},` +
		`{"name":"Claude and GPT models","buckets":[` +
		`{"id":"3p-weekly","window":"weekly","remaining_fraction":0,"reset_time":"2026-12-16T02:40:00Z"},` +
		`{"id":"3p-5h","window":"5h","remaining_fraction":1,"reset_time":"1970-01-01T00:00:00Z"}]}]}}}`
	got := AntigravityUsage([]byte(partial), at)
	if got == nil {
		t.Fatal("expected quota object")
	}
	if got.Value("status") != "allowed_warning" {
		t.Fatalf("partial multi-group exhaustion must be allowed_warning, got %v (%s)", got.Value("status"), pyjson.Dumps(got))
	}

	// Full exhaustion: both Gemini and Claude/GPT have an exhausted bucket.
	full := `{"status":"SUCCESS","command":{"name":"usage","data":{"groups":[` +
		`{"name":"Gemini Models","buckets":[` +
		`{"id":"gemini-weekly","window":"weekly","remaining_fraction":0,"reset_time":"2026-12-20T06:32:00Z"}]},` +
		`{"name":"Claude and GPT models","buckets":[` +
		`{"id":"3p-weekly","window":"weekly","remaining_fraction":0,"reset_time":"2026-12-16T02:40:00Z"}]}]}}}`
	gotFull := AntigravityUsage([]byte(full), at)
	if gotFull == nil || gotFull.Value("status") != "rejected" {
		t.Fatalf("all-groups exhaustion must be rejected, got %s", pyjson.Dumps(gotFull))
	}
}
