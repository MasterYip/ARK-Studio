// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package costledger

import (
	"context"
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestEstimateCostReportedEstimatedUnpricedAndCacheDiscount(t *testing.T) {
	// 1. Reported native cost takes priority.
	native := 1.234567
	usd, src, _ := EstimateCost("claude-sonnet-4", 1000, 500, 0, 0, &native, nil)
	if src != SourceReported || math.Abs(usd-1.234567) > 1e-6 {
		t.Fatalf("reported: got (%v, %q), want (1.234567, reported)", usd, src)
	}

	// 2. Estimated with cache_read discount (90% off on Claude Sonnet 4: $3/M in, $15/M out, $0.30/M cache_read, $3.75/M cache_write).
	usd, src, matched := EstimateCost("anthropic/claude-sonnet-4-20260514", 1_000_000, 100_000, 1_000_000, 200_000, nil, nil)
	want := 3.0 + 1.5 + 0.30 + 0.75 // = 5.55
	if src != SourceEstimated || matched != "claude-sonnet-4" || math.Abs(usd-want) > 1e-6 {
		t.Fatalf("estimated: got (%v, %q, %q), want (%v, estimated, claude-sonnet-4)", usd, src, matched, want)
	}

	// 3. Unpriced unknown model returns 0 + unpriced.
	usd, src, matched = EstimateCost("mystery-local-llm-v9", 50000, 10000, 0, 0, nil, nil)
	if src != SourceUnpriced || usd != 0 || matched != "" {
		t.Fatalf("unpriced: got (%v, %q, %q), want (0, unpriced, '')", usd, src, matched)
	}

	// 4. Custom override prices a previously unknown model.
	ov := map[string]ModelPrice{
		"mystery-local-llm": {Model: "mystery-local-llm", InputPerM: 0.50, OutputPerM: 2.00, CacheReadPerM: 0.05},
	}
	usd, src, _ = EstimateCost("mystery-local-llm-v9", 1_000_000, 500_000, 1_000_000, 0, nil, ov)
	if src != SourceEstimated || math.Abs(usd-1.55) > 1e-6 {
		t.Fatalf("custom override: got (%v, %q), want (1.55, estimated)", usd, src)
	}
}

func TestLedgerBudgetCircuitBreakerAndOverrideFlow(t *testing.T) {
	ctx := context.Background()
	l, err := Open(filepath.Join(t.TempDir(), "cost.sqlite3"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer l.Close()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	// Configure unit budget: warn $2.00, hard limit $5.00.
	_, err = l.UpsertPolicy(ctx, BudgetPolicy{
		Scope: ScopeUnit, ProjectID: "prj_1", UnitUID: "T-100",
		Period: PeriodTotal, USDWarn: 2.0, USDHardLimit: 5.0, Enabled: true,
	})
	if err != nil {
		t.Fatalf("UpsertPolicy: %v", err)
	}

	// Record $3.00 spend (idempotent on EventKey).
	c1 := 3.0
	rec, usd, src, err := l.RecordUsage(ctx, UsageEvent{
		EventKey: "ev-1", ProjectID: "prj_1", UnitUID: "T-100", SessionID: "s_1",
		AccountID: "acct_1", Model: "claude-sonnet-4", InputTokens: 500_000, OutputTokens: 100_000,
		NativeCostUSD: &c1, CreatedAt: now,
	})
	if err != nil || !rec || usd != 3.0 || src != SourceReported {
		t.Fatalf("first RecordUsage: rec=%v usd=%v src=%q err=%v", rec, usd, src, err)
	}
	// Duplicate key must not double-count.
	recDup, _, _, err := l.RecordUsage(ctx, UsageEvent{
		EventKey: "ev-1", ProjectID: "prj_1", UnitUID: "T-100", SessionID: "s_1",
		Model: "claude-sonnet-4", InputTokens: 500_000, NativeCostUSD: &c1, CreatedAt: now,
	})
	if err != nil || recDup {
		t.Fatalf("duplicate RecordUsage should be ignored: rec=%v err=%v", recDup, err)
	}

	// Below hard limit ($3 / $5): allowed=true, warning=true.
	eval, err := l.EvaluateBudget(ctx, EvalRequest{ProjectID: "prj_1", UnitUID: "T-100", SessionID: "s_1", Now: now})
	if err != nil || !eval.Allowed || !eval.Warning {
		t.Fatalf("at $3/$5: want allowed=true warning=true, got %+v err=%v", eval, err)
	}

	// Push over hard limit (+$2.50 => $5.50 / $5.00).
	c2 := 2.5
	_, _, _, err = l.RecordUsage(ctx, UsageEvent{
		EventKey: "ev-2", ProjectID: "prj_1", UnitUID: "T-100", SessionID: "s_1",
		Model: "claude-sonnet-4", InputTokens: 100_000, NativeCostUSD: &c2, CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("second RecordUsage: %v", err)
	}

	eval, err = l.EvaluateBudget(ctx, EvalRequest{ProjectID: "prj_1", UnitUID: "T-100", SessionID: "s_1", Now: now})
	if err != nil || eval.Allowed || eval.BlockedBy == nil {
		t.Fatalf("at $5.50/$5.00: want blocked, got %+v err=%v", eval, err)
	}

	// Record open override decision & attach a second paused session idempotently.
	ov, err := l.RecordOpenOverride(ctx, "prj_1", ScopeUnit, ScopeIDForUnit("prj_1", "T-100"), "D-900", 5.0, 5.5, "s_1")
	if err != nil || ov.DecisionUID != "D-900" {
		t.Fatalf("RecordOpenOverride: %+v err=%v", ov, err)
	}
	ov2, err := l.RecordOpenOverride(ctx, "prj_1", ScopeUnit, ScopeIDForUnit("prj_1", "T-100"), "D-901", 5.0, 5.5, "s_2")
	if err != nil || ov2.DecisionUID != "D-900" || len(ov2.PausedSessions) != 2 {
		t.Fatalf("second RecordOpenOverride should reuse D-900 & attach s_2, got %+v err=%v", ov2, err)
	}

	// Approve +50% override -> effective cap rises above $5.50, unblocking synchronously.
	res, err := l.ResolveOverride(ctx, "prj_1", "D-900", "Approve +50% override and resume", "MasterYip", nil, nil, false)
	if err != nil || res == nil || res.Status != OverrideApproved {
		t.Fatalf("ResolveOverride: %+v err=%v", res, err)
	}
	evalAfter, err := l.EvaluateBudget(ctx, EvalRequest{ProjectID: "prj_1", UnitUID: "T-100", SessionID: "s_1", Now: now})
	if err != nil || !evalAfter.Allowed {
		t.Fatalf("after override approval: want allowed=true, got %+v err=%v", evalAfter, err)
	}

	// Summary & UnitSpendMap match recorded values.
	rep, err := l.Summary(ctx, SummaryQuery{ProjectID: "prj_1", Window: "30d", GroupBy: "unit", Now: now})
	if err != nil || math.Abs(rep.TotalUSD-5.5) > 1e-6 || len(rep.Rows) != 1 {
		t.Fatalf("Summary: %+v err=%v", rep, err)
	}
	unitMap, err := l.UnitSpendMap(ctx, "prj_1", now)
	if err != nil || math.Abs(unitMap["T-100"].CostUSD-5.5) > 1e-6 {
		t.Fatalf("UnitSpendMap: %+v err=%v", unitMap, err)
	}
}

func TestMultiProjectOverridesIsolatedAndLargeOvershootEmptyAnswer(t *testing.T) {
	ctx := context.Background()
	l, err := Open(filepath.Join(t.TempDir(), "cost_multi.sqlite3"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer l.Close()

	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	for _, pid := range []string{"prj_A", "prj_B"} {
		if _, err := l.UpsertPolicy(ctx, BudgetPolicy{
			Scope: ScopeUnit, ProjectID: pid, UnitUID: "T-0001",
			Period: PeriodTotal, USDWarn: 1.0, USDHardLimit: 2.0, Enabled: true,
		}); err != nil {
			t.Fatalf("UpsertPolicy(%s): %v", pid, err)
		}
		overshoot := 5.0 // Large single-turn overshoot ($5.00 vs $2.00 cap)
		if _, _, _, err := l.RecordUsage(ctx, UsageEvent{
			EventKey: "ev_" + pid, ProjectID: pid, UnitUID: "T-0001", SessionID: "s_" + pid,
			Model: "claude-sonnet-4", InputTokens: 1000, NativeCostUSD: &overshoot, CreatedAt: now,
		}); err != nil {
			t.Fatalf("RecordUsage(%s): %v", pid, err)
		}
		// Both projects independently number their first decision D-0001.
		if _, err := l.RecordOpenOverride(ctx, pid, ScopeUnit, ScopeIDForUnit(pid, "T-0001"), "D-0001", 2.0, 5.0, "s_"+pid); err != nil {
			t.Fatalf("RecordOpenOverride(%s, D-0001) failed: %v", pid, err)
		}
	}

	// Resolving D-0001 in prj_B with empty answer ("") must unblock prj_B (clearing $3.00 overshoot + 50% headroom)
	// while leaving prj_A's D-0001 completely untouched and blocked.
	resB, err := l.ResolveOverride(ctx, "prj_B", "D-0001", "", "MasterYip", nil, nil, false)
	if err != nil || resB == nil || resB.Status != OverrideApproved {
		t.Fatalf("ResolveOverride(prj_B, D-0001): %+v err=%v", resB, err)
	}
	evalB, err := l.EvaluateBudget(ctx, EvalRequest{ProjectID: "prj_B", UnitUID: "T-0001", Now: now})
	if err != nil || !evalB.Allowed {
		t.Fatalf("prj_B should be unblocked after empty-answer approval on $5/$2 overshoot, got %+v err=%v", evalB, err)
	}
	evalA, err := l.EvaluateBudget(ctx, EvalRequest{ProjectID: "prj_A", UnitUID: "T-0001", Now: now})
	if err != nil || evalA.Allowed || evalA.BlockedBy == nil || evalA.BlockedBy.OpenDecisionUID != "D-0001" {
		t.Fatalf("prj_A must remain blocked with open D-0001, got %+v err=%v", evalA, err)
	}
}
