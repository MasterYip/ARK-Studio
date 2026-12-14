// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"testing"

	"arkstudio/go/internal/compat/pyjson"
)

func TestReportedUsageExtractsGeminiStatsAndMergesClaudeRateLimits(t *testing.T) {
	dir := t.TempDir()
	logPath := filepath.Join(dir, "stdout.jsonl")
	lines := `{"t":"2026-12-13T10:00:00Z","kind":"stdout","line":"{\"type\":\"result\",\"status\":\"success\",\"stats\":{\"input_tokens\":5100,\"output_tokens\":221,\"total_tokens\":5321,\"cached\":4096}}"}
{"t":"2026-12-13T10:01:00Z","kind":"stdout","line":"{\"type\":\"rate_limit_event\",\"rate_limit_info\":{\"status\":\"allowed\",\"rateLimitType\":\"five_hour\",\"resetsAt\":1765630000,\"utilization\":0.25}}"}
{"t":"2026-12-13T10:02:00Z","kind":"stdout","line":"{\"type\":\"rate_limit_event\",\"rate_limit_info\":{\"status\":\"allowed\",\"rateLimitType\":\"seven_day\",\"resetsAt\":1766000000,\"utilization\":0.60}}"}
`
	if err := os.WriteFile(logPath, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	s := &Session{ID: "sess_gemini_usage_test", Folder: dir}
	t.Cleanup(func() {
		usageCache.Lock()
		delete(usageCache.m, s.ID)
		usageCache.Unlock()
	})

	usage, limits := reportedUsage(s)
	if got, _ := usage.Value("input_tokens").(int64); got != 5100 {
		t.Fatalf("expected Gemini input_tokens=5100, got %d (%s)", got, pyjson.Dumps(usage))
	}
	if got, _ := usage.Value("output_tokens").(int64); got != 221 {
		t.Fatalf("expected Gemini output_tokens=221, got %d", got)
	}
	if got, _ := usage.Value("total_tokens").(int64); got != 5321 {
		t.Fatalf("expected Gemini total_tokens=5321, got %d", got)
	}
	if limits == nil {
		t.Fatal("expected merged rate limits")
	}
	windows, _ := limits.Value("windows").([]any)
	if len(windows) != 2 {
		t.Fatalf("expected 2 merged Claude windows, got %d: %s", len(windows), pyjson.Dumps(limits))
	}
}
