// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package sessions

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/modelaccounts"
)

func TestObserveGeminiLiveCooldownAndUsageInvalidation(t *testing.T) {
	oldNow := modelaccounts.Now
	now := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	modelaccounts.Now = func() time.Time { return now }
	t.Cleanup(func() { modelaccounts.Now = oldNow })

	dir := t.TempDir()
	mgr := &Manager{}
	acctID := "ma_gem_live1"
	key := modelaccounts.CooldownKey(modelaccounts.HarnessGemini, acctID)
	t.Cleanup(func() {
		modelaccounts.NoteCooldown(key, time.Time{})
		invalidateSessionUsageCache("sess_gem_live1")
	})

	s := &Session{
		ID:     "sess_gem_live1",
		Folder: dir,
		Meta: pyjson.NewObject(
			"platform", "gemini",
			"model_account", acctID,
		),
	}

	// 1. Non-quota error must NOT trigger cooldown.
	mgr.observeGemini(s, "stdout", `{"type":"result","status":"error","error":{"type":"FatalCancellationError","message":"cancelled"}}`)
	if modelaccounts.CoolingDown(key) {
		t.Fatalf("non-quota Gemini result error should not start cooldown")
	}

	// 2. Gemini result event with RESOURCE_EXHAUSTED + duration immediately sets cooldown.
	mgr.observeGemini(s, "stdout", `{"type":"result","status":"error","error":{"code":429,"status":"RESOURCE_EXHAUSTED","message":"Resource exhausted; try again in 90s"}}`)
	if until := modelaccounts.CooldownUntil(key); !until.Equal(now.Add(90 * time.Second)) {
		t.Fatalf("expected Gemini result cooldown +90s, got %v", until)
	}

	// 3. Gemini stderr quota error immediately sets cooldown (DefaultCooldown fallback).
	modelaccounts.NoteCooldown(key, time.Time{})
	mgr.observeGemini(s, "stderr", `[ERROR] API returned 429 RESOURCE_EXHAUSTED: quota exceeded`)
	if until := modelaccounts.CooldownUntil(key); !until.Equal(now.Add(modelaccounts.DefaultCooldown)) {
		t.Fatalf("expected Gemini stderr cooldown DefaultCooldown, got %v", until)
	}

	// 4. Gemini result.stats invalidates usageCache so reportedUsage re-reads fresh stats.
	logPath := filepath.Join(dir, "stdout.jsonl")
	initial := `{"t":"2026-12-14T14:00:00Z","kind":"stdout","line":"{\"type\":\"result\",\"status\":\"success\",\"stats\":{\"input_tokens\":100,\"output_tokens\":20,\"total_tokens\":120}}"}` + "\n"
	if err := os.WriteFile(logPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	u1, _ := reportedUsage(s)
	if got, _ := u1.Value("total_tokens").(int64); got != 120 {
		t.Fatalf("expected initial total_tokens=120, got %d", got)
	}
	// Replace file content with identical byte length so only explicit cache invalidation forces re-read.
	updated := `{"t":"2026-12-14T14:00:00Z","kind":"stdout","line":"{\"type\":\"result\",\"status\":\"success\",\"stats\":{\"input_tokens\":500,\"output_tokens\":40,\"total_tokens\":540}}"}` + "\n"
	if len(updated) != len(initial) {
		t.Fatalf("test invariant violated: len %d != %d", len(updated), len(initial))
	}
	if err := os.WriteFile(logPath, []byte(updated), 0o600); err != nil {
		t.Fatal(err)
	}
	mgr.observeGemini(s, "stdout", `{"type":"result","status":"success","stats":{"input_tokens":500,"output_tokens":40,"total_tokens":540}}`)
	u2, _ := reportedUsage(s)
	if got, _ := u2.Value("total_tokens").(int64); got != 540 {
		t.Fatalf("expected invalidated usageCache to pick up total_tokens=540, got %d", got)
	}
}

func TestObserveStreamRateLimitsGeminiAndOpenCodeLiveHooks(t *testing.T) {
	oldNow := modelaccounts.Now
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	modelaccounts.Now = func() time.Time { return now }
	t.Cleanup(func() { modelaccounts.Now = oldNow })

	mgr := &Manager{}

	// 1. Gemini result quota error via observeStreamRateLimits.
	gemAcct := "ma_gem_stream1"
	gemKey := modelaccounts.CooldownKey(modelaccounts.HarnessGemini, gemAcct)
	t.Cleanup(func() { modelaccounts.NoteCooldown(gemKey, time.Time{}) })
	gemSess := &Session{
		ID:   "sess_gem_stream1",
		Meta: pyjson.NewObject("platform", "gemini", "model_account", gemAcct),
	}
	if !mgr.observeStreamRateLimits(gemSess, `{"type":"result","status":"error","error":{"status":"RESOURCE_EXHAUSTED","message":"quota exceeded"}}`) {
		t.Fatal("expected observeStreamRateLimits to record Gemini result quota error")
	}
	if !modelaccounts.CoolingDown(gemKey) {
		t.Fatal("expected Gemini account to be cooling down after live result error")
	}

	// 2. OpenCode step_finish quota/rate-limit error via observeStreamRateLimits.
	ocAcct := "ma_oc_stream1"
	ocKey := modelaccounts.CooldownKey(modelaccounts.HarnessOpenCode, ocAcct)
	t.Cleanup(func() { modelaccounts.NoteCooldown(ocKey, time.Time{}) })
	ocSess := &Session{
		ID:   "sess_oc_stream1",
		Meta: pyjson.NewObject("platform", "opencode", "model_account", ocAcct),
	}
	if !mgr.observeStreamRateLimits(ocSess, `{"type":"step_finish","sessionID":"ses_1","part":{"type":"step-finish","reason":"rate_limit_exceeded","error":{"message":"HTTP 429 Too Many Requests; try again in 45s"}}}`) {
		t.Fatal("expected observeStreamRateLimits to record OpenCode step_finish quota error")
	}
	if until := modelaccounts.CooldownUntil(ocKey); !until.Equal(now.Add(45 * time.Second)) {
		t.Fatalf("expected OpenCode cooldown +45s, got %v", until)
	}

	// 3. OpenCode retry event with nextRetryAt sets cooldown to nextRetryAt.
	modelaccounts.NoteCooldown(ocKey, time.Time{})
	nextRetry := now.Add(3 * time.Minute)
	if !mgr.observeStreamRateLimits(ocSess, `{"type":"retry","sessionID":"ses_1","attempt":1,"nextRetryAt":"`+nextRetry.Format(time.RFC3339)+`","error":{"message":"429 Too Many Requests"}}`) {
		t.Fatal("expected observeStreamRateLimits to record OpenCode retry quota error")
	}
	if until := modelaccounts.CooldownUntil(ocKey); !until.Equal(nextRetry) {
		t.Fatalf("expected OpenCode cooldown=%v from nextRetryAt, got %v", nextRetry, until)
	}

	// 4. OpenCode normal step_finish without quota error returns false and does not set cooldown.
	modelaccounts.NoteCooldown(ocKey, time.Time{})
	if mgr.observeStreamRateLimits(ocSess, `{"type":"step_finish","sessionID":"ses_1","part":{"type":"step-finish","reason":"stop","tokens":{"input":100,"output":50}}}`) {
		t.Fatal("normal OpenCode step_finish should not trigger cooldown")
	}
	if modelaccounts.CoolingDown(ocKey) {
		t.Fatal("normal OpenCode step_finish must not start cooldown")
	}
}
