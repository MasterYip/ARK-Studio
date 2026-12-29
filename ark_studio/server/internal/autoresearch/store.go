// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package autoresearch

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"

	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/sqlitedb"
)

const dbFileName = ".ark_autoresearch.sqlite3"

const schemaSQL = `
CREATE TABLE IF NOT EXISTS auto_research_runs (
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
	accounted_gpu_jobs_json TEXT NOT NULL DEFAULT '[]',
	auto_approved_rounds INTEGER NOT NULL DEFAULT 0,
	config_json TEXT NOT NULL DEFAULT '{}',
	created_by TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_ar_runs_unit ON auto_research_runs(unit_uid, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_ar_runs_session ON auto_research_runs(active_session_id);
CREATE INDEX IF NOT EXISTS idx_ar_runs_gpujob ON auto_research_runs(active_gpu_job_id);

CREATE TABLE IF NOT EXISTS auto_research_rounds (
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
	idempotency_key TEXT NOT NULL DEFAULT '',
	worktree_branch TEXT NOT NULL DEFAULT '',
	commit_sha TEXT NOT NULL DEFAULT '',
	prev_score REAL NOT NULL DEFAULT 0,
	prev_cost REAL NOT NULL DEFAULT 0,
	score REAL,
	cost REAL,
	delta_score REAL,
	delta_cost REAL,
	gpu_hours REAL NOT NULL DEFAULT 0,
	tokens_spent INTEGER NOT NULL DEFAULT 0,
	verdict TEXT NOT NULL DEFAULT 'pending',
	auto_approved INTEGER NOT NULL DEFAULT 0,
	escalate_human INTEGER NOT NULL DEFAULT 0,
	stop_reason TEXT NOT NULL DEFAULT '',
	redline_hits_json TEXT NOT NULL DEFAULT '[]',
	changed_files_json TEXT NOT NULL DEFAULT '[]',
	diff_summary TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	stderr_tail TEXT NOT NULL DEFAULT '',
	artifact_path TEXT NOT NULL DEFAULT '',
	log_path TEXT NOT NULL DEFAULT '',
	decision_uid TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE(run_id, round_index)
);
CREATE INDEX IF NOT EXISTS idx_ar_rounds_run ON auto_research_rounds(run_id, round_index ASC);
CREATE INDEX IF NOT EXISTS idx_ar_rounds_session ON auto_research_rounds(session_id);
CREATE INDEX IF NOT EXISTS idx_ar_rounds_gpujob ON auto_research_rounds(gpu_job_id);
`

// Manager owns per-project SQLite databases for Auto-Research runs.
// When a project never activates Auto-Research, no DB file is opened until a
// write occurs (read checks return nil cleanly with zero background overhead).
type Manager struct {
	mu     sync.Mutex
	dbs    map[string]*sqlitedb.DB
	critic CriticHook
}

// SetCriticHook installs (or clears when nil) an optional clean-context
// CriticHook invoked on /screen and /advance.
func (m *Manager) SetCriticHook(h CriticHook) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.critic = h
	m.mu.Unlock()
}

// CriticHook returns the currently registered clean-context CriticHook.
func (m *Manager) CriticHook() CriticHook {
	if m == nil {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.critic
}

// NewManager creates an Auto-Research persistence manager.
func NewManager() *Manager {
	return &Manager{dbs: map[string]*sqlitedb.DB{}}
}

// Close closes every open per-project Auto-Research SQLite pool.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	dbs := m.dbs
	m.dbs = map[string]*sqlitedb.DB{}
	m.mu.Unlock()
	for _, db := range dbs {
		_ = db.Close()
	}
}

func (m *Manager) dbPath(projectDir string) string {
	return filepath.Join(projectDir, dbFileName)
}

func (m *Manager) open(ctx context.Context, projectDir string) (*sqlitedb.DB, error) {
	if strings.TrimSpace(projectDir) == "" {
		return nil, fmt.Errorf("autoresearch: projectDir is required")
	}
	clean := filepath.Clean(projectDir)
	m.mu.Lock()
	if db, ok := m.dbs[clean]; ok {
		m.mu.Unlock()
		return db, nil
	}
	m.mu.Unlock()

	db, err := sqlitedb.Open(m.dbPath(clean), sqlitedb.Options{
		Journal:       "WAL",
		BusyTimeoutMS: 5000,
		Readers:       2,
		ForeignKeys:   true,
	})
	if err != nil {
		return nil, err
	}
	if err := db.Write(ctx, func(q sqlitedb.Querier) error {
		if _, err := q.ExecContext(ctx, schemaSQL); err != nil {
			return err
		}
		return migrateSchema(ctx, q)
	}, nil); err != nil {
		_ = db.Close()
		return nil, err
	}

	m.mu.Lock()
	if existing, ok := m.dbs[clean]; ok {
		m.mu.Unlock()
		_ = db.Close()
		return existing, nil
	}
	m.dbs[clean] = db
	m.mu.Unlock()
	return db, nil
}

func nowISO() string {
	return clock.Now().UTC().Format("2006-01-02T15:04:05Z")
}

func newID(prefix string) string {
	return rnd.Hex(prefix+"_", 6)
}

func marshalJSON(v any, fallback string) string {
	b, err := json.Marshal(v)
	if err != nil || len(b) == 0 {
		return fallback
	}
	return string(b)
}

// UpsertRun saves a new or updated Run atomically.
func (m *Manager) UpsertRun(ctx context.Context, projectDir string, r *Run) error {
	db, err := m.open(ctx, projectDir)
	if err != nil {
		return err
	}
	if r.RunID == "" {
		r.RunID = newID("ar")
	}
	now := nowISO()
	if r.CreatedAt == "" {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	if r.RedlineHits == nil {
		r.RedlineHits = []RedlineHit{}
	}
	if r.AccountedGPUJobs == nil {
		r.AccountedGPUJobs = []string{}
	}
	return db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, `
INSERT INTO auto_research_runs (
	run_id, project_id, unit_uid, experiment_uid, status, current_round,
	incumbent_score, incumbent_cost, best_score, consecutive_no_accept,
	elapsed_gpu_hours, spent_tokens, worktree_branch, worktree_path,
	active_session_id, active_gpu_job_id, decision_uid, last_verdict,
	stop_reason, redline_hits_json, accounted_gpu_jobs_json, auto_approved_rounds, config_json,
	created_by, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(run_id) DO UPDATE SET
	experiment_uid=excluded.experiment_uid,
	status=excluded.status,
	current_round=excluded.current_round,
	incumbent_score=excluded.incumbent_score,
	incumbent_cost=excluded.incumbent_cost,
	best_score=excluded.best_score,
	consecutive_no_accept=excluded.consecutive_no_accept,
	elapsed_gpu_hours=excluded.elapsed_gpu_hours,
	spent_tokens=excluded.spent_tokens,
	worktree_branch=excluded.worktree_branch,
	worktree_path=excluded.worktree_path,
	active_session_id=excluded.active_session_id,
	active_gpu_job_id=excluded.active_gpu_job_id,
	decision_uid=excluded.decision_uid,
	last_verdict=excluded.last_verdict,
	stop_reason=excluded.stop_reason,
	redline_hits_json=excluded.redline_hits_json,
	accounted_gpu_jobs_json=excluded.accounted_gpu_jobs_json,
	auto_approved_rounds=excluded.auto_approved_rounds,
	config_json=excluded.config_json,
	updated_at=excluded.updated_at`,
			r.RunID, r.ProjectID, r.UnitUID, r.ExperimentUID, r.Status, r.CurrentRound,
			r.IncumbentScore, r.IncumbentCost, r.BestScore, r.ConsecutiveNoAccept,
			r.ElapsedGPUHours, r.SpentTokens, r.WorktreeBranch, r.WorktreePath,
			r.ActiveSessionID, r.ActiveGPUJobID, r.DecisionUID, r.LastVerdict,
			r.StopReason, marshalJSON(r.RedlineHits, "[]"), marshalJSON(r.AccountedGPUJobs, "[]"), r.AutoApprovedRounds,
			marshalJSON(r.Config, "{}"), r.CreatedBy, r.CreatedAt, r.UpdatedAt)
		return err
	}, nil)
}

// UpsertRound persists one Round record atomically.
func (m *Manager) UpsertRound(ctx context.Context, projectDir string, rd *Round) error {
	db, err := m.open(ctx, projectDir)
	if err != nil {
		return err
	}
	if rd.ID == "" {
		rd.ID = newID("arr")
	}
	now := nowISO()
	if rd.CreatedAt == "" {
		rd.CreatedAt = now
	}
	rd.UpdatedAt = now
	if rd.RedlineHits == nil {
		rd.RedlineHits = []RedlineHit{}
	}
	if rd.ChangedFiles == nil {
		rd.ChangedFiles = []string{}
	}
	return db.Write(ctx, func(q sqlitedb.Querier) error {
		_, err := q.ExecContext(ctx, `
INSERT INTO auto_research_rounds (
	id, run_id, round_index, phase, variant, hypothesis, component,
	session_id, judge_session_id, gpu_job_id, idempotency_key, worktree_branch, commit_sha,
	prev_score, prev_cost, score, cost, delta_score, delta_cost,
	gpu_hours, tokens_spent,
	verdict, auto_approved, escalate_human, stop_reason,
	redline_hits_json, changed_files_json, diff_summary, summary, stderr_tail,
	artifact_path, log_path, decision_uid, created_at, updated_at
) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(run_id, round_index) DO UPDATE SET
	phase=excluded.phase,
	variant=excluded.variant,
	hypothesis=excluded.hypothesis,
	component=excluded.component,
	session_id=excluded.session_id,
	judge_session_id=excluded.judge_session_id,
	gpu_job_id=excluded.gpu_job_id,
	idempotency_key=excluded.idempotency_key,
	worktree_branch=excluded.worktree_branch,
	commit_sha=excluded.commit_sha,
	prev_score=excluded.prev_score,
	prev_cost=excluded.prev_cost,
	score=excluded.score,
	cost=excluded.cost,
	delta_score=excluded.delta_score,
	delta_cost=excluded.delta_cost,
	gpu_hours=excluded.gpu_hours,
	tokens_spent=excluded.tokens_spent,
	verdict=excluded.verdict,
	auto_approved=excluded.auto_approved,
	escalate_human=excluded.escalate_human,
	stop_reason=excluded.stop_reason,
	redline_hits_json=excluded.redline_hits_json,
	changed_files_json=excluded.changed_files_json,
	diff_summary=excluded.diff_summary,
	summary=excluded.summary,
	stderr_tail=excluded.stderr_tail,
	artifact_path=excluded.artifact_path,
	log_path=excluded.log_path,
	decision_uid=excluded.decision_uid,
	updated_at=excluded.updated_at`,
			rd.ID, rd.RunID, rd.RoundIndex, rd.Phase, rd.Variant, rd.Hypothesis, rd.Component,
			rd.SessionID, rd.JudgeSessionID, rd.GPUJobID, rd.IdempotencyKey, rd.WorktreeBranch, rd.CommitSHA,
			rd.PrevScore, rd.PrevCost, nullFloat(rd.Score), nullFloat(rd.Cost), nullFloat(rd.DeltaScore), nullFloat(rd.DeltaCost),
			rd.GPUHours, rd.TokensSpent,
			rd.Verdict, boolToInt(rd.AutoApproved), boolToInt(rd.EscalateHuman), rd.StopReason,
			marshalJSON(rd.RedlineHits, "[]"), marshalJSON(rd.ChangedFiles, "[]"), rd.DiffSummary, rd.Summary, rd.StderrTail,
			rd.ArtifactPath, rd.LogPath, rd.DecisionUID, rd.CreatedAt, rd.UpdatedAt)
		return err
	}, nil)
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func nullFloat(f *float64) sql.NullFloat64 {
	if f == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *f, Valid: true}
}

func ptrFloat(nf sql.NullFloat64) *float64 {
	if !nf.Valid {
		return nil
	}
	v := nf.Float64
	return &v
}

const runSelectCols = `
	run_id, project_id, unit_uid, experiment_uid, status, current_round,
	incumbent_score, incumbent_cost, best_score, consecutive_no_accept,
	elapsed_gpu_hours, spent_tokens, worktree_branch, worktree_path,
	active_session_id, active_gpu_job_id, decision_uid, last_verdict,
	stop_reason, redline_hits_json, accounted_gpu_jobs_json, auto_approved_rounds, config_json,
	created_by, created_at, updated_at`

func scanRun(scanner interface{ Scan(...any) error }) (*Run, error) {
	var r Run
	var hitsJSON, jobsJSON, cfgJSON string
	err := scanner.Scan(
		&r.RunID, &r.ProjectID, &r.UnitUID, &r.ExperimentUID, &r.Status, &r.CurrentRound,
		&r.IncumbentScore, &r.IncumbentCost, &r.BestScore, &r.ConsecutiveNoAccept,
		&r.ElapsedGPUHours, &r.SpentTokens, &r.WorktreeBranch, &r.WorktreePath,
		&r.ActiveSessionID, &r.ActiveGPUJobID, &r.DecisionUID, &r.LastVerdict,
		&r.StopReason, &hitsJSON, &jobsJSON, &r.AutoApprovedRounds, &cfgJSON,
		&r.CreatedBy, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	r.RedlineHits = []RedlineHit{}
	r.AccountedGPUJobs = []string{}
	_ = json.Unmarshal([]byte(hitsJSON), &r.RedlineHits)
	_ = json.Unmarshal([]byte(jobsJSON), &r.AccountedGPUJobs)
	_ = json.Unmarshal([]byte(cfgJSON), &r.Config)
	r.Config = r.Config.Normalize()
	return &r, nil
}

const roundSelectCols = `
	id, run_id, round_index, phase, variant, hypothesis, component,
	session_id, judge_session_id, gpu_job_id, idempotency_key, worktree_branch, commit_sha,
	prev_score, prev_cost, score, cost, delta_score, delta_cost,
	gpu_hours, tokens_spent,
	verdict, auto_approved, escalate_human, stop_reason,
	redline_hits_json, changed_files_json, diff_summary, summary, stderr_tail,
	artifact_path, log_path, decision_uid, created_at, updated_at`

func scanRound(scanner interface{ Scan(...any) error }) (Round, error) {
	var rd Round
	var sc, co, ds, dc sql.NullFloat64
	var autoApp, esc int
	var hitsJSON, filesJSON string
	err := scanner.Scan(
		&rd.ID, &rd.RunID, &rd.RoundIndex, &rd.Phase, &rd.Variant, &rd.Hypothesis, &rd.Component,
		&rd.SessionID, &rd.JudgeSessionID, &rd.GPUJobID, &rd.IdempotencyKey, &rd.WorktreeBranch, &rd.CommitSHA,
		&rd.PrevScore, &rd.PrevCost, &sc, &co, &ds, &dc,
		&rd.GPUHours, &rd.TokensSpent,
		&rd.Verdict, &autoApp, &esc, &rd.StopReason,
		&hitsJSON, &filesJSON, &rd.DiffSummary, &rd.Summary, &rd.StderrTail,
		&rd.ArtifactPath, &rd.LogPath, &rd.DecisionUID, &rd.CreatedAt, &rd.UpdatedAt,
	)
	if err != nil {
		return Round{}, err
	}
	rd.Score = ptrFloat(sc)
	rd.Cost = ptrFloat(co)
	rd.DeltaScore = ptrFloat(ds)
	rd.DeltaCost = ptrFloat(dc)
	rd.AutoApproved = autoApp != 0
	rd.EscalateHuman = esc != 0
	rd.RedlineHits = []RedlineHit{}
	rd.ChangedFiles = []string{}
	_ = json.Unmarshal([]byte(hitsJSON), &rd.RedlineHits)
	_ = json.Unmarshal([]byte(filesJSON), &rd.ChangedFiles)
	return rd, nil
}

// GetByUnit loads the latest Auto-Research run (and its rounds) attached to unitUID,
// or also matching experiment_uid == unitUID. Returns (nil, nil, nil) when none exists.
func (m *Manager) GetByUnit(ctx context.Context, projectDir, unitUID string) (*Run, []Round, error) {
	if strings.TrimSpace(projectDir) == "" || strings.TrimSpace(unitUID) == "" {
		return nil, nil, nil
	}
	// Fast zero-overhead check: if no DB has been created for this project yet,
	// return (nil, nil, nil) without creating any file on disk.
	db, ok, err := m.openExisting(ctx, projectDir)
	if err != nil || !ok {
		return nil, nil, err
	}
	var run *Run
	var rounds []Round
	err = db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx,
			"SELECT "+runSelectCols+" FROM auto_research_runs WHERE unit_uid=? OR experiment_uid=? ORDER BY updated_at DESC LIMIT 1",
			unitUID, unitUID)
		r, err := scanRun(row)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		run = r
		rows, err := q.QueryContext(ctx,
			"SELECT "+roundSelectCols+" FROM auto_research_rounds WHERE run_id=? ORDER BY round_index ASC",
			r.RunID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			rd, err := scanRound(rows)
			if err != nil {
				return err
			}
			rounds = append(rounds, rd)
		}
		return rows.Err()
	})
	return run, rounds, err
}

// FindByGPUJob returns the run owning gpuJobID (used by GPU Wake callbacks).
func (m *Manager) FindByGPUJob(ctx context.Context, projectDir, gpuJobID string) (*Run, error) {
	if strings.TrimSpace(gpuJobID) == "" {
		return nil, nil
	}
	db, ok, err := m.openExisting(ctx, projectDir)
	if err != nil || !ok {
		return nil, err
	}
	var run *Run
	err = db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx,
			"SELECT "+runSelectCols+" FROM auto_research_runs WHERE active_gpu_job_id=? ORDER BY updated_at DESC LIMIT 1",
			gpuJobID)
		r, err := scanRun(row)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		run = r
		return nil
	})
	return run, err
}

// FindBySession returns the run owning sessionID (active or recorded in rounds).
func (m *Manager) FindBySession(ctx context.Context, projectDir, sessionID string) (*Run, error) {
	if strings.TrimSpace(sessionID) == "" {
		return nil, nil
	}
	db, ok, err := m.openExisting(ctx, projectDir)
	if err != nil || !ok {
		return nil, err
	}
	var run *Run
	err = db.Read(ctx, func(q sqlitedb.Querier) error {
		row := q.QueryRowContext(ctx, `
			SELECT `+runSelectCols+` FROM auto_research_runs
			WHERE active_session_id=?
			   OR run_id IN (SELECT run_id FROM auto_research_rounds WHERE session_id=? OR judge_session_id=?)
			ORDER BY updated_at DESC LIMIT 1`,
			sessionID, sessionID, sessionID)
		r, err := scanRun(row)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		run = r
		return nil
	})
	return run, err
}

// ListRuns returns all persisted Auto-Research runs in a project (newest first).
func (m *Manager) ListRuns(ctx context.Context, projectDir string) ([]Run, error) {
	db, ok, err := m.openExisting(ctx, projectDir)
	if err != nil || !ok {
		return nil, err
	}
	var out []Run
	err = db.Read(ctx, func(q sqlitedb.Querier) error {
		rows, err := q.QueryContext(ctx, "SELECT "+runSelectCols+" FROM auto_research_runs ORDER BY updated_at DESC LIMIT 100")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanRun(rows)
			if err != nil {
				return err
			}
			out = append(out, *r)
		}
		return rows.Err()
	})
	return out, err
}

func (m *Manager) openExisting(ctx context.Context, projectDir string) (*sqlitedb.DB, bool, error) {
	clean := filepath.Clean(projectDir)
	m.mu.Lock()
	if db, ok := m.dbs[clean]; ok {
		m.mu.Unlock()
		return db, true, nil
	}
	m.mu.Unlock()
	if !fileExists(m.dbPath(clean)) {
		return nil, false, nil
	}
	db, err := m.open(ctx, clean)
	return db, err == nil, err
}
