// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

package server

// Go only (T-0763 / P1-3): generalized coding-session heartbeat dispatcher,
// coalesced (session_id, unit_uid) wake queue, P0-1 checkout lock + P1-1 USD
// budget gate integration, and session lifecycle hooks.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/costledger"
	"arkstudio/go/internal/heartbeat"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/sessions"
)

// scheduleBudgetGate adapts App.CostLedger to schedules.BudgetGate (P1-1 <-> P1-3).
type scheduleBudgetGate struct{ app *App }

func (g scheduleBudgetGate) CheckScheduleBudget(
	ctx context.Context,
	projectID, unitUID, sessionID string,
	taskDailyUSD, maxDailyUSD float64,
	now time.Time,
) schedules.BudgetDecision {
	l := g.app.costLedger()
	if l == nil {
		if maxDailyUSD > 0 && taskDailyUSD >= maxDailyUSD {
			return schedules.BudgetDecision{Allowed: false, Reason: "max_daily_usd", SpentUSD: taskDailyUSD, LimitUSD: maxDailyUSD}
		}
		return schedules.BudgetDecision{Allowed: true}
	}
	if maxDailyUSD > 0 {
		projDaily, _ := l.ProjectDailyUSD(ctx, projectID, now)
		spent := taskDailyUSD
		if projDaily > spent {
			spent = projDaily
		}
		if spent >= maxDailyUSD {
			return schedules.BudgetDecision{Allowed: false, Reason: "max_daily_usd", SpentUSD: spent, LimitUSD: maxDailyUSD}
		}
	}
	eval, err := l.EvaluateBudget(ctx, costledger.EvalRequest{
		ProjectID: projectID,
		UnitUID:   unitUID,
		SessionID: sessionID,
		Now:       now,
	})
	if err == nil && !eval.Allowed && eval.BlockedBy != nil {
		return schedules.BudgetDecision{
			Allowed:     false,
			Reason:      "budget_hard_limit",
			SpentUSD:    eval.BlockedBy.SpentUSD,
			LimitUSD:    eval.BlockedBy.EffectiveLimitUSD,
			DecisionUID: eval.BlockedBy.OpenDecisionUID,
		}
	}
	return schedules.BudgetDecision{Allowed: true}
}

// heartbeatQueue lazily initializes App's coalesced heartbeat wake queue with
// P0-1 checkout-lock check, P1-1 synchronous USD budget gate, and coding-session delivery.
func (a *App) heartbeatQueue() *heartbeat.Queue {
	if a == nil {
		return nil
	}
	a.heartbeatOnce.Do(func() {
		a.Heartbeat = heartbeat.NewQueue(heartbeat.Deps{
			Now:         func() time.Time { return clock.Now().UTC() },
			PersistPath: filepath.Join(a.Root, ".heartbeat-queue.json"),
			CheckCheckout: func(ctx context.Context, entry heartbeat.WakeEntry) heartbeat.GateResult {
				return a.checkHeartbeatCheckout(ctx, entry)
			},
			CheckBudget: func(ctx context.Context, entry heartbeat.WakeEntry) heartbeat.GateResult {
				return a.checkHeartbeatBudget(ctx, entry)
			},
			Deliver: func(ctx context.Context, entry heartbeat.WakeEntry, mergedPrompt string) error {
				return a.deliverHeartbeatWake(ctx, entry, mergedPrompt)
			},
		})
	})
	return a.Heartbeat
}

func (a *App) checkHeartbeatCheckout(ctx context.Context, entry heartbeat.WakeEntry) heartbeat.GateResult {
	if strings.TrimSpace(entry.UnitUID) == "" || strings.TrimSpace(entry.ProjectID) == "" {
		return heartbeat.GateResult{Allowed: true}
	}
	p := a.nudgeProject(ctx, entry.ProjectID)
	if p == nil || p.Store.Archived() {
		return heartbeat.GateResult{Allowed: false, Drop: true, Reason: "project_unavailable"}
	}
	lease, err := p.Store.GetCheckout(ctx, entry.UnitUID)
	if err != nil || lease == nil {
		return heartbeat.GateResult{Allowed: true}
	}
	if lease.ManagedSession && lease.SessionID != "" && a.Sessions != nil && !a.sessionCheckoutAlive(lease.SessionID) {
		return heartbeat.GateResult{Allowed: true}
	}
	// If another live session holds the checkout lock, defer cleanly without clobbering it.
	if entry.SessionID == "" || lease.SessionID != entry.SessionID {
		return heartbeat.GateResult{
			Allowed:  false,
			Defer:    true,
			DeferFor: 60 * time.Second,
			Reason:   "unit_checked_out:" + lease.SessionID,
		}
	}
	return heartbeat.GateResult{Allowed: true}
}

func (a *App) checkHeartbeatBudget(ctx context.Context, entry heartbeat.WakeEntry) heartbeat.GateResult {
	denied := a.checkTurnBudgetSync(ctx, sessions.PreTurnRequest{
		SessionID: entry.SessionID,
		ProjectID: entry.ProjectID,
		UnitUID:   entry.UnitUID,
		Action:    "heartbeat",
	})
	if denied != nil {
		if a.Sessions != nil && entry.SessionID != "" {
			if s, err := a.Sessions.Get(entry.SessionID); err == nil && s != nil {
				a.Sessions.PauseForBudget(s, denied)
			}
		}
		return heartbeat.GateResult{
			Allowed: false,
			Drop:    true,
			Reason:  "budget_hard_limit:" + denied.DecisionUID,
		}
	}
	return heartbeat.GateResult{Allowed: true}
}

// deliverHeartbeatWake sends the merged heartbeat prompt to the target coding session
// (SendInjection if active/idle, ContinueSession if resumable stopped, or Start new).
func (a *App) deliverHeartbeatWake(ctx context.Context, entry heartbeat.WakeEntry, mergedPrompt string) error {
	if a.heartbeatDeliverOverride != nil {
		return a.heartbeatDeliverOverride(ctx, entry, mergedPrompt)
	}
	if a.Sessions == nil {
		return fmt.Errorf("sessions manager not available")
	}
	p := a.nudgeProject(ctx, entry.ProjectID)
	if p == nil || p.Store.Archived() {
		return fmt.Errorf("project %s unavailable", entry.ProjectID)
	}
	var task *schedules.Task
	if entry.ScheduleID != "" {
		if f, err := schedules.Load(p.Path); err == nil {
			_, task = f.Find(entry.ScheduleID)
		}
	}
	owner := ""
	if task != nil {
		owner = task.Owner
	}
	sid := strings.TrimSpace(entry.SessionID)
	if sid == "" && task != nil {
		sid = strings.TrimSpace(task.SessionID)
	}
	if sid != "" {
		s, err := a.Sessions.Get(sid)
		if err != nil {
			return err
		}
		if a.Sessions.NudgeExcluded(s) {
			return fmt.Errorf("session %s is excluded from automatic wakes (closed, manually stopped, or budget paused)", sid)
		}
		_, st := a.Sessions.MetaSnapshot(s)
		if st == "stopped" {
			hooks := a.sessionTurnHooks(s)
			_, err := a.Sessions.ContinueSession(hooks, sid, mergedPrompt, sessions.ContinueOptions{Resume: true, Actor: owner})
			return err
		}
		_, err = a.Sessions.SendInjection(nil, sid, mergedPrompt)
		return err
	}
	// No explicit session_id: start a bounded coding session for this scheduled task.
	if p.ID() == demoID {
		return fmt.Errorf("coding-session heartbeats cannot launch in demo project")
	}
	c := a.inboxSessionCtx(ctx, p, owner, "")
	if _, err := c.requireSessionLaunch(); err != nil {
		return err
	}
	platform := "claude"
	accessMode := "plan"
	model := ""
	title := "Heartbeat"
	if task != nil {
		if task.Platform != "" {
			platform = task.Platform
		}
		if task.AccessMode != "" {
			accessMode = task.AccessMode
		}
		model = task.Model
		title = "Heartbeat · " + task.Name
	}
	body := pyjson.NewObject(
		"platform", platform,
		"title", title,
		"prompt", mergedPrompt,
		"access_mode", accessMode,
	)
	if model != "" {
		body.Set("model", model)
	}
	if entry.UnitUID != "" {
		body.Set("task_ref", entry.UnitUID)
	}
	if err := c.prepareSessionLaunch(p, body); err != nil {
		return err
	}
	base := fmt.Sprintf("http://127.0.0.1:%d", a.Port)
	if a.Port <= 0 {
		base = "http://127.0.0.1:8765"
	}
	h := c.sessionHooks()
	s, err := a.Sessions.Start(h, body, base, owner)
	if err == nil {
		a.seedSessionNudgeCursor(ctx, s)
	}
	return err
}

// runSessionSchedule executes a coding-session heartbeat task with full
// skip_when_idle, max_daily_runs, max_daily_usd, P0-1 checkout lock, and P1-1
// USD budget gate enforcement.
func (a *App) runSessionSchedule(ctx context.Context, p *project.Project, t schedules.Task, run schedules.Run) {
	now := clock.Now().UTC()
	run.TargetKind = schedules.TargetSession
	run.SessionID = t.SessionID

	f, err := schedules.Load(p.Path)
	if err != nil {
		run.Status, run.Error, run.FinishedAt = "failed", truncate(err.Error(), 600), now.Format(time.RFC3339)
		_ = schedules.Finish(p.Path, run, now)
		return
	}
	st := f.State[t.ID]
	actEpoch, actID, _ := p.Store.ActivityHeadExcluding(ctx, "schedule.")

	tCheck := t
	if run.Trigger == "manual" {
		tCheck.SkipWhenIdle = false
	}
	guard := schedules.CheckGuardrails(ctx, tCheck, st, now, actEpoch, actID, p.ID(), scheduleBudgetGate{app: a})
	if guard.Skip {
		_ = schedules.RecordSkip(p.Path, t, run, guard.Reason, guard.Detail, actEpoch, actID, now)
		return
	}

	// Enqueue into the coalesced heartbeat queue (immediate drain for scheduled/manual runs unless coalesced).
	q := a.heartbeatQueue()
	win := time.Duration(t.CoalesceWindowSec) * time.Second
	if run.Trigger == "manual" || run.Trigger == "schedule" {
		win = -1 // immediate delivery for explicit scheduled slot or manual Run now
	}
	entry, coalesced := q.Enqueue(heartbeat.WakeRequest{
		ProjectID:      p.ID(),
		ScheduleID:     t.ID,
		SessionID:      t.SessionID,
		UnitUID:        t.TaskRef,
		Source:         run.Trigger,
		Summary:        fmt.Sprintf("Heartbeat %s (%s)", t.Name, run.Trigger),
		Prompt:         t.Prompt,
		CoalesceWindow: win,
	})
	run.CoalescedEvents = entry.CoalescedCount
	if win < 0 {
		stats := q.Drain(ctx)
		entryStatus, ok := q.StatusOf(entry.ID)
		switch {
		case (ok && entryStatus == heartbeat.StatusDelivered) || (!ok && stats.Delivered > 0):
			run.Status = "ok"
			run.Summary = fmt.Sprintf("Dispatched coding-session heartbeat (%d coalesced event(s)).", entry.CoalescedCount)
			_ = schedules.RecordRunAccounting(p.Path, t, 0, actEpoch, actID, t.SessionID, now)
		case (ok && entryStatus == heartbeat.StatusDeferred) || (!ok && stats.Deferred > 0):
			run.Status = "skipped"
			run.SkipReason = "deferred"
			run.Summary = "Deferred by checkout lock or transient backoff; remains queued."
		case (ok && entryStatus == heartbeat.StatusCancelled) || (!ok && stats.Dropped > 0):
			run.Status = "skipped"
			run.SkipReason = "budget_hard_limit"
			run.Summary = "Blocked by synchronous USD budget hard limit (0 tokens spent)."
		default:
			run.Status = "failed"
			run.Error = "Heartbeat delivery failed; bounded retries will apply if pending."
		}
	} else {
		run.Status = "queued"
		if coalesced {
			run.Summary = fmt.Sprintf("Coalesced into pending wake %s (%d events).", entry.ID, entry.CoalescedCount)
		} else {
			run.Summary = fmt.Sprintf("Queued wake %s (coalesce window %ds).", entry.ID, t.CoalesceWindowSec)
		}
	}
	run.FinishedAt = clock.Now().UTC().Format(time.RFC3339)
	_ = schedules.Finish(p.Path, run, clock.Now().UTC())
	_ = p.Store.LogActivity(ctx, scheduleActorPrefix+t.ID, "schedule.run", nil, pyjson.NewObject(
		"id", t.ID, "name", t.Name, "run", run.ID, "status", run.Status, "target_kind", schedules.TargetSession))
}

// schedulesWakeAction handles POST /api/project/schedules {action: "wake" | "cancel_wake"}.
func (c *reqCtx) schedulesWakeAction(p *project.Project, action string, body *pyjson.Object) error {
	q := c.app.heartbeatQueue()
	switch action {
	case "wake":
		sid := optStr(body, "session_id")
		uid := optStr(body, "unit_uid")
		schedID := optStr(body, "schedule_id")
		prompt := optStr(body, "prompt")
		summary := optStr(body, "summary")
		winSec := int(int64Of(body.Value("coalesce_window_sec")))
		win := time.Duration(winSec) * time.Second
		if pyjson.Truthy(body.Value("immediate")) {
			win = -1
		}
		if sid == "" && schedID == "" {
			return apiErr(400, "session_id or schedule_id is required for wake", "HEARTBEAT_WAKE_INVALID")
		}
		entry, _ := q.Enqueue(heartbeat.WakeRequest{
			ProjectID:      p.ID(),
			ScheduleID:     schedID,
			SessionID:      sid,
			UnitUID:        uid,
			Source:         firstNonEmptyStr(optStr(body, "source"), "manual"),
			Summary:        summary,
			Prompt:         prompt,
			CoalesceWindow: win,
		})
		if win < 0 {
			q.Drain(c.ctx)
		}
		_ = p.Store.LogActivity(c.ctx, c.writeActor(), "schedule.wake", nil, pyjson.NewObject(
			"wake_id", entry.ID, "session_id", sid, "unit_uid", uid, "coalesced_count", int64(entry.CoalescedCount)))
		return nil
	case "cancel_wake":
		id := optStr(body, "id")
		if id == "" || !q.CancelInProject(p.ID(), id) {
			return apiErr(404, "pending wake entry not found: "+id, "HEARTBEAT_WAKE_NOT_FOUND")
		}
		return nil
	}
	return nil
}

// attachHeartbeatQueue adds pending/recent coalesced wakes and available sessions to GET /api/project/schedules.
func (a *App) attachHeartbeatQueue(payload *pyjson.Object, projectID string) {
	if a == nil || payload == nil {
		return
	}
	q := a.heartbeatQueue()
	if q != nil {
		payload.Set("heartbeat_queue", pyjson.NewObject(
			"pending", toPyJSON(q.Pending(projectID)),
			"history", toPyJSON(q.History(projectID, 20)),
		))
	}
	if a.Sessions != nil {
		var sessOpts []any
		for _, item := range a.Sessions.Brief() {
			proj, _ := item.Value("project").(*pyjson.Object)
			if proj == nil || pyjson.Str(proj.Value("id")) != projectID {
				continue
			}
			sessOpts = append(sessOpts, pyjson.NewObject(
				"id", item.Value("id"),
				"title", item.Value("title"),
				"platform", item.Value("platform"),
				"status", item.Value("status"),
			))
		}
		payload.Set("sessions", sessOpts)
	}
}

// StartHeartbeat runs the periodic coalesced heartbeat drain and persistent
// outbound webhook retry worker until ctx ends.
func (a *App) StartHeartbeat(ctx context.Context, every time.Duration) {
	if every <= 0 {
		every = 5 * time.Second
	}
	a.heartbeatLoopOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			tick := 0
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					if q := a.heartbeatQueue(); q != nil {
						q.Drain(ctx)
					}
					tick++
					if tick%6 == 0 { // every ~30s drain persistent outbound webhook retries
						a.tickWebhookRetries(ctx)
					}
				}
			}
		}()
	})
}

// onSessionLifecycleHooks runs both Wave 1 checkout-lease auto-release and
// Wave 2 heartbeat wake queue re-evaluation on session lifecycle transitions
// (replaces a.onSessionCheckoutCleanup in routes_sessions.go with 0 net lines).
func (a *App) onSessionLifecycleHooks(p *project.Project, s *sessions.Session, event sessions.SessionEvent) {
	a.onSessionCheckoutCleanup(p, s, event)
	if event == sessions.EventTurnEnded || event == sessions.EventProcessExited {
		if q := a.heartbeatQueue(); q != nil && len(q.Pending(p.ID())) > 0 {
			go q.Drain(context.Background())
		}
	}
}

// nextWebhookRuleID generates a short random hex suffix for webhook rule IDs.
func nextWebhookRuleHex() string { return rnd.Hex("webhook-rule", 6) }
