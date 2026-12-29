// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

func TestIdempotentMigrationPreservesLegacyData(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	dbPath := filepath.Join(dir, dbFileName)

	legacySchema := `
CREATE TABLE auto_research_runs (
	run_id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	unit_uid TEXT NOT NULL,
	experiment_uid TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	current_round INTEGER NOT NULL DEFAULT 0,
	incumbent_score REAL NOT NULL DEFAULT 0,
	incumbent_cost REAL NOT NULL DEFAULT 0,
	best_score REAL NOT NULL DEFAULT 0,
	consecutive_no_accept INTEGER NOT NULL DEFAULT 0,
	elapsed_gpu_hours REAL NOT NULL DEFAULT 0,
	spent_tokens INTEGER NOT NULL DEFAULT 0,
	worktree_branch TEXT NOT NULL DEFAULT '',
	worktree_path TEXT NOT NULL DEFAULT '',
	active_session_id TEXT NOT NULL DEFAULT '',
	active_gpu_job_id TEXT NOT NULL DEFAULT '',
	decision_uid TEXT NOT NULL DEFAULT '',
	last_verdict TEXT NOT NULL DEFAULT '',
	stop_reason TEXT NOT NULL DEFAULT '',
	redline_hits_json TEXT NOT NULL DEFAULT '[]',
	auto_approved_rounds INTEGER NOT NULL DEFAULT 0,
	config_json TEXT NOT NULL DEFAULT '{}',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE auto_research_rounds (
	id TEXT PRIMARY KEY,
	run_id TEXT NOT NULL,
	round_index INTEGER NOT NULL,
	phase TEXT NOT NULL DEFAULT 'judging',
	variant TEXT NOT NULL DEFAULT '',
	hypothesis TEXT NOT NULL DEFAULT '',
	component TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT '',
	judge_session_id TEXT NOT NULL DEFAULT '',
	gpu_job_id TEXT NOT NULL DEFAULT '',
	worktree_branch TEXT NOT NULL DEFAULT '',
	commit_sha TEXT NOT NULL DEFAULT '',
	prev_score REAL NOT NULL DEFAULT 0,
	prev_cost REAL NOT NULL DEFAULT 0,
	score REAL,
	cost REAL,
	delta_score REAL,
	delta_cost REAL,
	verdict TEXT NOT NULL DEFAULT 'pending',
	auto_approved INTEGER NOT NULL DEFAULT 0,
	escalate_human INTEGER NOT NULL DEFAULT 0,
	stop_reason TEXT NOT NULL DEFAULT '',
	redline_hits_json TEXT NOT NULL DEFAULT '[]',
	changed_files_json TEXT NOT NULL DEFAULT '[]',
	diff_summary TEXT NOT NULL DEFAULT '',
	artifact_path TEXT NOT NULL DEFAULT '',
	log_path TEXT NOT NULL DEFAULT '',
	decision_uid TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(run_id, round_index)
);
INSERT INTO auto_research_runs (
	run_id, project_id, unit_uid, status, current_round, incumbent_score, best_score,
	config_json, created_at, updated_at
) VALUES ('ar_legacy', 'prj_1', 'T-LEG', 'proposing', 1, 0.8, 0.8,
	'{"metric":"acc","direction":"higher_is_better","eval_command":"pytest eval.py","readonly_paths":["eval.py"]}',
	'2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
INSERT INTO auto_research_rounds (
	id, run_id, round_index, variant, score, verdict, created_at, updated_at
) VALUES ('arr_legacy_1', 'ar_legacy', 1, 'r1_old', 0.8, 'keep', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');`

	rawDB, err := sqlitedb.Open(dbPath, sqlitedb.Options{Journal: "WAL", BusyTimeoutMS: 5000, Readers: 1, ForeignKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := rawDB.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, legacySchema)
		return err
	}, nil); err != nil {
		_ = rawDB.Close()
		t.Fatal(err)
	}
	_ = rawDB.Close()

	mgr := NewManager()
	run, rounds, err := mgr.GetByUnit(ctx, dir, "T-LEG")
	if err != nil {
		mgr.Close()
		t.Fatalf("first open/migrate failed: %v", err)
	}
	if run == nil || run.RunID != "ar_legacy" || len(rounds) != 1 || rounds[0].Variant != "r1_old" {
		mgr.Close()
		t.Fatalf("legacy data lost: run=%+v rounds=%+v", run, rounds)
	}
	mgr.Close()

	// Re-open to verify migration is fully idempotent.
	mgr2 := NewManager()
	defer mgr2.Close()
	out, err := mgr2.EvaluateAndAdvance(ctx, dir, "T-LEG", "owner", autoapprove.DefaultProjectPolicy(), RoundCandidate{
		RunID:          "ar_legacy",
		IdempotencyKey: "k-after-mig",
		Variant:        "r2_new",
		Score:          f64(0.85),
		GPUHours:       0.25,
		TokensSpent:    1200,
		Summary:        "post-migration round",
		StderrTail:     "warn: Authorization: Bearer secretTokenValue1234567890",
	})
	if err != nil {
		t.Fatalf("advance after migration failed: %v", err)
	}
	if out.Round.IdempotencyKey != "k-after-mig" || out.Round.GPUHours != 0.25 || out.Round.TokensSpent != 1200 {
		t.Fatalf("new columns not persisted: %+v", out.Round)
	}
	if strings.Contains(out.Round.StderrTail, "secretTokenValue1234567890") || !strings.Contains(out.Round.StderrTail, "[REDACTED:bearer]") {
		t.Fatalf("stderr tail not scrubbed: %q", out.Round.StderrTail)
	}
}

func TestRunMismatchIdempotencyAndGPUAntiDoubleCount(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	run, err := mgr.StartRun(ctx, dir, "prj_h", "T-H1", "owner", RunConfig{
		Metric:            "val_bpb",
		Direction:         "lower_is_better",
		EvalCommand:       "bash eval.sh",
		BaselineScore:     1.30,
		BaselineCost:      100,
		ReadonlyPaths:     []string{"eval.sh"},
		AutoApproveRounds: true,
		Budget:            BudgetConfig{MaxRounds: 6, MaxGPUHours: 8, MaxTokens: 1_000_000, StallWindow: 3, Delta: 0.005, Beta0: 0, Beta1: 0.5},
	})
	if err != nil {
		t.Fatal(err)
	}
	pol := autoapprove.DefaultProjectPolicy()

	// 1. RunID mismatch rejected before advancing.
	if _, err := mgr.EvaluateAndAdvance(ctx, dir, "T-H1", "owner", pol, RoundCandidate{
		RunID: "ar_stale_other",
		Score: f64(1.20),
	}); !errors.Is(err, ErrRunMismatch) {
		t.Fatalf("expected ErrRunMismatch, got %v", err)
	}

	// 2. First advance with idempotency_key + gpu_job_id persists round & emits run_id in ark-metrics.
	out1, err := mgr.EvaluateAndAdvance(ctx, dir, "T-H1", "owner", pol, RoundCandidate{
		RunID:          run.RunID,
		IdempotencyKey: "idem-001",
		Variant:        "r1_opt",
		Hypothesis:     "test hypothesis",
		ChangedFiles:   []string{"train.py"},
		Score:          f64(1.25),
		Cost:           f64(100),
		GPUHours:       0.4,
		TokensSpent:    3000,
		GPUJobID:       "job_001",
	})
	if err != nil {
		t.Fatal(err)
	}
	if out1.IdempotentReplay || out1.Run.CurrentRound != 1 || out1.Run.ElapsedGPUHours != 0.4 || out1.Run.SpentTokens != 3000 {
		t.Fatalf("unexpected first advance: replay=%v run=%+v", out1.IdempotentReplay, out1.Run)
	}
	entries, parseErrs := store.ParseArkMetrics(out1.ArkMetricsBlock)
	if len(parseErrs) != 0 || len(entries) != 1 || entries[0].RunID != run.RunID {
		t.Fatalf("FormatArkMetricsBlock missing run_id=%s: block=%s entries=%+v errs=%v", run.RunID, out1.ArkMetricsBlock, entries, parseErrs)
	}

	// 3. Replay by idempotency_key does not increment round, hours, or tokens.
	repKey, err := mgr.EvaluateAndAdvance(ctx, dir, "T-H1", "owner", pol, RoundCandidate{
		RunID:          run.RunID,
		IdempotencyKey: "idem-001",
		Variant:        "r1_opt_diff",
		Score:          f64(1.10),
		GPUHours:       9.9,
		TokensSpent:    99999,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !repKey.IdempotentReplay || repKey.Round.ID != out1.Round.ID || repKey.Run.CurrentRound != 1 || repKey.Run.ElapsedGPUHours != 0.4 || repKey.Run.SpentTokens != 3000 {
		t.Fatalf("idempotency_key replay mutated state: replay=%v round=%+v run=%+v", repKey.IdempotentReplay, repKey.Round, repKey.Run)
	}

	// 4. Replay by same gpu_job_id + same variant (and empty variant).
	for _, variant := range []string{"r1_opt", ""} {
		repJob, err := mgr.EvaluateAndAdvance(ctx, dir, "T-H1", "owner", pol, RoundCandidate{
			RunID:       run.RunID,
			Variant:     variant,
			GPUJobID:    "job_001",
			Score:       f64(1.01),
			GPUHours:    2.0,
			TokensSpent: 5000,
		})
		if err != nil {
			t.Fatal(err)
		}
		if !repJob.IdempotentReplay || repJob.Round.ID != out1.Round.ID || repJob.Run.CurrentRound != 1 {
			t.Fatalf("gpu_job_id replay (variant=%q) failed: replay=%v round=%+v run=%+v", variant, repJob.IdempotentReplay, repJob.Round, repJob.Run)
		}
	}

	// 5. Different variant with an already-accounted gpu_job_id advances round WITHOUT double-counting gpu_hours.
	out2, err := mgr.EvaluateAndAdvance(ctx, dir, "T-H1", "owner", pol, RoundCandidate{
		RunID:       run.RunID,
		Variant:     "r2_alt",
		GPUJobID:    "job_001",
		Score:       f64(1.24),
		Cost:        f64(100),
		GPUHours:    0.4,
		TokensSpent: 1500,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out2.IdempotentReplay || out2.Run.CurrentRound != 2 || out2.Run.ElapsedGPUHours != 0.4 || out2.Run.SpentTokens != 4500 {
		t.Fatalf("expected no double-count on job_001: replay=%v run=%+v", out2.IdempotentReplay, out2.Run)
	}
}

func TestSanitizeStderrTailAndSummary(t *testing.T) {
	raw := "prefix " + strings.Repeat("x", 1200) + " Authorization: Bearer superSecretBearerToken999 tail"
	got := SanitizeStderrTail(raw)
	if len([]rune(got)) > maxStderrTailRunes {
		t.Fatalf("expected stderr_tail <= %d runes, got %d", maxStderrTailRunes, len([]rune(got)))
	}
	if strings.Contains(got, "superSecretBearerToken999") || !strings.Contains(got, "[REDACTED:bearer]") {
		t.Fatalf("expected bearer token redacted in stderr_tail: %q", got)
	}
	sum := SanitizeSummary("key=sk-ant-api03-abcdefghijklmnop " + strings.Repeat("s", 700))
	if len([]rune(sum)) > maxSummaryRunes {
		t.Fatalf("expected summary <= %d runes, got %d", maxSummaryRunes, len([]rune(sum)))
	}
	if strings.Contains(sum, "sk-ant-api03-abcdefghijklmnop") {
		t.Fatalf("expected api key redacted in summary: %q", sum)
	}
}

func TestBindEvalJobAndUpdateConfigValidation(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	mgr := NewManager()
	defer mgr.Close()

	run, err := mgr.StartRun(ctx, dir, "prj_c", "T-C1", "owner", RunConfig{
		Metric:            "score",
		Direction:         "higher_is_better",
		EvalCommand:       "pytest eval.py",
		ServerEvalEnabled: true,
		ReadonlyPaths:     []string{"eval.py"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.BindEvalJob(ctx, dir, "T-C1", "wrong", "g1"); !errors.Is(err, ErrRunMismatch) {
		t.Fatalf("BindEvalJob mismatch: %v", err)
	}
	if _, err := mgr.BindEvalJob(ctx, dir, "T-C1", run.RunID, " "); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("BindEvalJob empty job: %v", err)
	}
	bound, err := mgr.BindEvalJob(ctx, dir, "T-C1", run.RunID, "gpu_job_42")
	if err != nil || bound.Status != StatusEvaluating || bound.ActiveGPUJobID != "gpu_job_42" {
		t.Fatalf("BindEvalJob failed: %+v err=%v", bound, err)
	}
	badCfg := run.Config
	badCfg.EvalCommand = "bash -c 'id'"
	if _, err := mgr.UpdateConfig(ctx, dir, "T-C1", run.RunID, badCfg); !errors.Is(err, ErrInvalidSpec) {
		t.Fatalf("UpdateConfig unsafe cmd should fail: %v", err)
	}
	goodCfg := run.Config
	goodCfg.EvalCommand = "pytest -q eval.py"
	goodCfg.EvalTimeoutSec = 180
	updated, err := mgr.UpdateConfig(ctx, dir, "T-C1", run.RunID, goodCfg)
	if err != nil || updated.Config.EvalTimeoutSec != 180 {
		t.Fatalf("UpdateConfig failed: %+v err=%v", updated, err)
	}
}
