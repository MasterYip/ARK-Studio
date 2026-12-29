// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"fmt"
	"strings"

	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sqlitedb"
)

const (
	maxStderrTailRunes = 1000
	maxSummaryRunes    = 500
)

type tableColSpec struct {
	table string
	name  string
	ddl   string
}

var additiveColumns = []tableColSpec{
	{"auto_research_runs", "accounted_gpu_jobs_json", "TEXT NOT NULL DEFAULT '[]'"},
	{"auto_research_rounds", "idempotency_key", "TEXT NOT NULL DEFAULT ''"},
	{"auto_research_rounds", "stderr_tail", "TEXT NOT NULL DEFAULT ''"},
	{"auto_research_rounds", "summary", "TEXT NOT NULL DEFAULT ''"},
	{"auto_research_rounds", "gpu_hours", "REAL NOT NULL DEFAULT 0"},
	{"auto_research_rounds", "tokens_spent", "INTEGER NOT NULL DEFAULT 0"},
}

func migrateSchema(ctx context.Context, q sqlitedb.Querier) error {
	existing := map[string]map[string]bool{}
	for _, table := range []string{"auto_research_runs", "auto_research_rounds"} {
		rows, err := q.QueryContext(ctx, "PRAGMA table_info("+table+")")
		if err != nil {
			return err
		}
		cols := map[string]bool{}
		for rows.Next() {
			var cid, notNull, pk int
			var name, colType string
			var dflt any
			if err := rows.Scan(&cid, &name, &colType, &notNull, &dflt, &pk); err != nil {
				_ = rows.Close()
				return err
			}
			cols[name] = true
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return err
		}
		_ = rows.Close()
		existing[table] = cols
	}
	for _, spec := range additiveColumns {
		if existing[spec.table][spec.name] {
			continue
		}
		stmt := fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", spec.table, spec.name, spec.ddl)
		if _, err := q.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	_, err := q.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS idx_ar_rounds_idem ON auto_research_rounds(run_id, idempotency_key)")
	return err
}

// HasAccountedGPUJob reports whether jobID has already been counted in ElapsedGPUHours.
func (r *Run) HasAccountedGPUJob(jobID string) bool {
	jid := strings.TrimSpace(jobID)
	if r == nil || jid == "" {
		return false
	}
	for _, existing := range r.AccountedGPUJobs {
		if existing == jid {
			return true
		}
	}
	return false
}

// RecordAccountedGPUJob marks jobID as counted in ElapsedGPUHours, returning
// true if newly added and false if empty or already present.
func (r *Run) RecordAccountedGPUJob(jobID string) bool {
	jid := strings.TrimSpace(jobID)
	if r == nil || jid == "" || r.HasAccountedGPUJob(jid) {
		return false
	}
	r.AccountedGPUJobs = append(r.AccountedGPUJobs, jid)
	return true
}

// SanitizeStderrTail redacts secrets via secretredact.Text before keeping at
// most maxStderrTailRunes trailing runes.
func SanitizeStderrTail(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s, _ = secretredact.Text(s, nil)
	rs := []rune(s)
	if len(rs) > maxStderrTailRunes {
		return string(rs[len(rs)-maxStderrTailRunes:])
	}
	return s
}

// SanitizeSummary redacts secrets and caps length at maxSummaryRunes runes.
func SanitizeSummary(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s, _ = secretredact.Text(s, nil)
	rs := []rune(s)
	if len(rs) > maxSummaryRunes {
		return string(rs[:maxSummaryRunes])
	}
	return s
}

func findIdempotentRound(rounds []Round, cand RoundCandidate) *Round {
	idem := strings.TrimSpace(cand.IdempotencyKey)
	gpuJob := strings.TrimSpace(cand.GPUJobID)
	variant := strings.TrimSpace(cand.Variant)
	if idem != "" {
		for i := len(rounds) - 1; i >= 0; i-- {
			if rounds[i].IdempotencyKey != "" && rounds[i].IdempotencyKey == idem {
				cp := rounds[i]
				return &cp
			}
		}
	}
	if gpuJob != "" {
		for i := len(rounds) - 1; i >= 0; i-- {
			if rounds[i].GPUJobID == gpuJob && (variant == "" || rounds[i].Variant == variant) {
				cp := rounds[i]
				return &cp
			}
		}
	}
	return nil
}

// BindEvalJob attaches an asynchronous GPU job to a non-terminal run and
// transitions it into StatusEvaluating for Wake completion handling.
func (m *Manager) BindEvalJob(ctx context.Context, projectDir, unitUID, runID, gpuJobID string) (*Run, error) {
	run, _, err := m.GetByUnit(ctx, projectDir, unitUID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(runID) != "" && strings.TrimSpace(runID) != run.RunID {
		return nil, ErrRunMismatch
	}
	if run.IsTerminal() {
		return nil, fmt.Errorf("%w: run is already %s", ErrInvalidState, run.Status)
	}
	jid := strings.TrimSpace(gpuJobID)
	if jid == "" {
		return nil, fmt.Errorf("%w: gpu_job_id is required", ErrInvalidSpec)
	}
	run.ActiveGPUJobID = jid
	run.Status = StatusEvaluating
	if err := m.UpsertRun(ctx, projectDir, run); err != nil {
		return nil, err
	}
	return run, nil
}

// UpdateConfig validates and persists an updated RunConfig for an active run,
// verifying optional runID against the current run.
func (m *Manager) UpdateConfig(ctx context.Context, projectDir, unitUID, runID string, next RunConfig) (*Run, error) {
	run, _, err := m.GetByUnit(ctx, projectDir, unitUID)
	if err != nil {
		return nil, err
	}
	if run == nil {
		return nil, ErrNotFound
	}
	if strings.TrimSpace(runID) != "" && strings.TrimSpace(runID) != run.RunID {
		return nil, ErrRunMismatch
	}
	norm := next.Normalize()
	if errs, _ := ValidateConfig(norm); len(errs) > 0 {
		return nil, fmt.Errorf("%w: %s", ErrInvalidSpec, strings.Join(errs, "; "))
	}
	if err := ValidateEvalCwdRel(norm.EvalCwd); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrInvalidSpec, err.Error())
	}
	run.Config = norm
	if norm.ExperimentUID != "" {
		run.ExperimentUID = norm.ExperimentUID
	}
	if err := m.UpsertRun(ctx, projectDir, run); err != nil {
		return nil, err
	}
	return run, nil
}
