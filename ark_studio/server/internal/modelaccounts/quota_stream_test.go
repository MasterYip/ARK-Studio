// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package modelaccounts

import (
	"testing"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/providers"
)

func TestRecordStreamQuotaAndProactiveCooldown(t *testing.T) {
	key := QuotaKey(HarnessClaude, "ma_streamtest")
	t.Cleanup(func() {
		ForgetQuota(key)
		NoteCooldown(key, time.Time{})
	})

	futureReset := float64(time.Now().Add(20 * time.Minute).Unix())
	ev := pyjson.NewObject(
		"type", "rate_limit_event",
		"rate_limit_info", pyjson.NewObject(
			"status", "rejected",
			"rateLimitType", "five_hour",
			"utilization", 1.0,
			"resetsAt", futureReset,
		),
	)
	rl := providers.RateLimitsFromEvent(ev, time.Now().UTC().Format(time.RFC3339))
	if rl == nil {
		t.Fatal("expected parsed Claude rate limit")
	}
	if !RecordStreamQuota(key, rl, "stream") {
		t.Fatal("expected RecordStreamQuota to accept fresher snapshot")
	}
	q, ok := CachedQuota(key)
	if !ok || q.Limits == nil || q.Source != "stream" {
		t.Fatalf("expected cached stream quota, got %+v ok=%v", q, ok)
	}
	if !pyjson.Truthy(q.Limits.Value("live_stream")) {
		t.Fatalf("expected live_stream=true on passive quota snapshot")
	}
	// Because status was rejected & resetsAt is in the future, cooldown must activate immediately!
	if until := CooldownUntil(key); until.IsZero() || until.Before(time.Now()) {
		t.Fatalf("expected proactive cooldown after rejected stream rate_limit_event, got until=%v", until)
	}
	// NewestQuotaLimits should prefer the fresher stream snapshot over an older disk snapshot.
	old := pyjson.NewObject("at", "2020-01-01T00:00:00Z", "source", "claude")
	merged := NewestQuotaLimits(old, key)
	if pyjson.Str(merged.Value("at")) == "2020-01-01T00:00:00Z" {
		t.Fatalf("expected NewestQuotaLimits to return fresher stream snapshot")
	}
}
