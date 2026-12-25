// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package schedules

import (
	"context"
	"fmt"
	"math"
	"strings"
	"time"
)

// Target kinds for scheduled tasks (T-0763).
const (
	TargetAssistant = "assistant" // built-in project Assistant (default)
	TargetSession   = "session"   // coding-agent session heartbeat

	MaxDailyRunsCap      = 200
	DefaultCoalesceSecs  = 15
	MaxCoalesceWindowSec = 300
)

// BudgetDecision is returned by a BudgetGate check before dispatching a heartbeat.
type BudgetDecision struct {
	Allowed     bool
	Reason      string
	SpentUSD    float64
	LimitUSD    float64
	DecisionUID string
}

// BudgetGate lets the server plug P1-1's synchronous USD cost ledger into schedules.
type BudgetGate interface {
	CheckScheduleBudget(ctx context.Context, projectID, unitUID, sessionID string, taskDailyUSD, maxDailyUSD float64, now time.Time) BudgetDecision
}

// NormalizeTargetKind canonicalizes empty/unknown target kinds.
func NormalizeTargetKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case TargetSession:
		return TargetSession
	default:
		return TargetAssistant
	}
}

// IsSessionTarget reports whether t targets a coding-agent session heartbeat.
func (t Task) IsSessionTarget() bool {
	return NormalizeTargetKind(t.TargetKind) == TargetSession
}

// DailyDateFor returns the YYYY-MM-DD key in the task's local timezone (Spec.TZOffset).
func DailyDateFor(spec Spec, now time.Time) string {
	zone := time.FixedZone("task", spec.TZOffset*60)
	return now.UTC().In(zone).Format("2006-01-02")
}

// ResetDailyIfNeeded rolls daily counters over when the task's local date changes.
func ResetDailyIfNeeded(spec Spec, st State, now time.Time) State {
	today := DailyDateFor(spec, now)
	if st.DailyDate != today {
		st.DailyDate = today
		st.DailyRuns = 0
		st.DailyUSD = 0
	}
	return st
}

// GuardrailCheck summarizes whether a due task should run or skip without spending tokens.
type GuardrailCheck struct {
	Skip        bool
	Reason      string // "idle" | "max_daily_runs" | "max_daily_usd" | "budget_hard_limit"
	Detail      string
	DecisionUID string
}

// CheckGuardrails evaluates skip_when_idle, max_daily_runs, max_daily_usd, and
// any injected synchronous USD BudgetGate before a scheduled run begins.
func CheckGuardrails(
	ctx context.Context,
	t Task,
	st State,
	now time.Time,
	activityEpoch string,
	activityID int64,
	projectID string,
	gate BudgetGate,
) GuardrailCheck {
	st = ResetDailyIfNeeded(t.Spec, st, now)

	// 1. skip_when_idle: if there is no new non-schedule activity since last run/check, skip (0 tokens).
	if t.SkipWhenIdle && st.LastActivityEpoch != "" && st.LastActivityEpoch == activityEpoch && activityID <= st.LastActivityID {
		return GuardrailCheck{
			Skip:   true,
			Reason: "idle",
			Detail: "No new project activity since last heartbeat; skipped with 0 tokens.",
		}
	}

	// 2. max_daily_runs cap.
	if t.MaxDailyRuns > 0 && st.DailyRuns >= t.MaxDailyRuns {
		return GuardrailCheck{
			Skip:   true,
			Reason: "max_daily_runs",
			Detail: fmt.Sprintf("Daily run limit reached (%d/%d).", st.DailyRuns, t.MaxDailyRuns),
		}
	}

	// 3. max_daily_usd cap (task-local counter).
	if t.MaxDailyUSD > 0 && st.DailyUSD >= t.MaxDailyUSD {
		return GuardrailCheck{
			Skip:   true,
			Reason: "max_daily_usd",
			Detail: fmt.Sprintf("Daily USD limit reached ($%.4f / $%.4f).", st.DailyUSD, t.MaxDailyUSD),
		}
	}

	// 4. Synchronous P1-1 USD budget gate (checks project/unit/session hard limits & task daily USD).
	if gate != nil {
		dec := gate.CheckScheduleBudget(ctx, projectID, t.TaskRef, t.SessionID, st.DailyUSD, t.MaxDailyUSD, now)
		if !dec.Allowed {
			reason := dec.Reason
			if reason == "" {
				reason = "budget_hard_limit"
			}
			return GuardrailCheck{
				Skip:        true,
				Reason:      reason,
				Detail:      fmt.Sprintf("Blocked by synchronous USD budget gate ($%.4f / $%.4f).", dec.SpentUSD, dec.LimitUSD),
				DecisionUID: dec.DecisionUID,
			}
		}
	}

	return GuardrailCheck{}
}

// RecordSkip advances LastRunAt (so Due does not tight-loop every minute) and
// logs a zero-token skipped run without incrementing DailyRuns or Failures.
func RecordSkip(dir string, task Task, run Run, reason, detail, activityEpoch string, activityID int64, now time.Time) error {
	return Update(dir, func(f *File) error {
		st := ResetDailyIfNeeded(task.Spec, f.State[task.ID], now)
		st.RunningFrom = ""
		st.LastRunAt = now.UTC().Format(time.RFC3339)
		st.LastStatus = "skipped"
		st.LastSkipReason = reason
		st.LastRunID = run.ID
		st.LastError = ""
		if activityEpoch != "" {
			if st.LastActivityEpoch != activityEpoch || activityID > st.LastActivityID {
				st.LastActivityID = activityID
			}
			st.LastActivityEpoch = activityEpoch
		}
		f.State[task.ID] = st
		run.Status = "skipped"
		run.SkipReason = reason
		run.Summary = detail
		run.FinishedAt = now.UTC().Format(time.RFC3339)
		run.Tokens = 0
		run.CostUSD = 0
		f.Runs = append(f.Runs, run)
		return nil
	})
}

// RecordActivityMarker updates the task's non-schedule activity high-water mark
// and increments daily run/USD counters when a real run completes.
func RecordRunAccounting(dir string, task Task, costUSD float64, activityEpoch string, activityID int64, activeSessionID string, now time.Time) error {
	return Update(dir, func(f *File) error {
		st := ResetDailyIfNeeded(task.Spec, f.State[task.ID], now)
		st.DailyRuns++
		if costUSD > 0 && !math.IsNaN(costUSD) && !math.IsInf(costUSD, 0) {
			st.DailyUSD = math.Round((st.DailyUSD+costUSD)*1_000_000) / 1_000_000
		}
		if activityEpoch != "" {
			st.LastActivityEpoch = activityEpoch
			st.LastActivityID = activityID
		}
		if activeSessionID != "" {
			st.ActiveSessionID = activeSessionID
		}
		st.LastSkipReason = ""
		f.State[task.ID] = st
		return nil
	})
}
