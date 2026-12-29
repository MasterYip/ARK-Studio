// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Server-managed Auto-Research / RRSI loop HTTP routes, GPU Wake callback,
// and T-0598 auto-approval + hard-redline integration (T-0711 / T-0712).
//
// Human & Agent routes:
//   GET  /api/(agent/v1/)?units/{uid}/auto-research
//   GET  /api/(agent/v1/)?units/{uid}/auto-research/rounds
//   POST /api/(agent/v1/)?units/{uid}/auto-research             (start / configure)
//   POST /api/(agent/v1/)?units/{uid}/auto-research/pause
//   POST /api/(agent/v1/)?units/{uid}/auto-research/resume
//   POST /api/(agent/v1/)?units/{uid}/auto-research/stop
//   POST /api/(agent/v1/)?units/{uid}/auto-research/screen      (zero-compute redline check)
//   POST /api/(agent/v1/)?units/{uid}/auto-research/eval-job    (bind async GPU job)
//   POST /api/(agent/v1/)?units/{uid}/auto-research/config      (safe operational hot-update)
//   POST /api/(agent/v1/)?units/{uid}/auto-research/advance     (judge & advance round)
//   POST /api/(agent/v1/)?units/{uid}/auto-research/rollback    (one-click undo last Keep)
//   GET  /api/auto-research/runs                                (list project runs)

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"arkstudio/go/internal/autoapprove"
	"arkstudio/go/internal/autoresearch"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const autoResearchRunsPath = "/api/auto-research/runs"

var (
	reUnitAutoResearch      = pyRe(`^/api/units/([^/]+)/auto-research(?:/([a-z-]+))?$`, false)
	reAgentUnitAutoResearch = pyRe(`^/api/agent/v1/units/([^/]+)/auto-research(?:/([a-z-]+))?$`, false)
)

func isAutoResearchScreenPost(path string) bool {
	if m := reUnitAutoResearch.FindStringSubmatch(path); m != nil && m[2] == "screen" {
		return true
	}
	if m := reAgentUnitAutoResearch.FindStringSubmatch(path); m != nil && m[2] == "screen" {
		return true
	}
	return false
}

func isAutoResearchGetPath(path string) bool {
	return path == autoResearchRunsPath || reUnitAutoResearch.MatchString(path) || reAgentUnitAutoResearch.MatchString(path)
}

func isAutoResearchPostPath(path string) bool {
	return reUnitAutoResearch.MatchString(path)
}

func (c *reqCtx) okStruct(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.okEncoded(b)
	return nil
}

func (c *reqCtx) statusStruct(status int, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.send(status, b, jsonType, nil, true)
	return nil
}

func (c *reqCtx) autoResearchProjPolicy(p *project.Project) autoapprove.ProjectPolicy {
	if c.app.AutoApprove == nil || c.app.AutoApprove.store == nil || p == nil {
		return autoapprove.DefaultProjectPolicy()
	}
	st, err := c.app.AutoApprove.store.Load(p.Path)
	if err != nil {
		return autoapprove.DefaultProjectPolicy()
	}
	return st.EffectiveProjectPolicy()
}

func (c *reqCtx) autoResearchGet(path string) error {
	if strings.HasPrefix(path, "/api/agent/v1/") {
		if err := c.requireAgent(); err != nil {
			return err
		}
	}
	p, err := c.require("read")
	if err != nil {
		return err
	}
	if path == autoResearchRunsPath {
		runs, err := c.app.AutoResearch.ListRuns(c.ctx, p.Path)
		if err != nil {
			return err
		}
		if runs == nil {
			runs = []autoresearch.Run{}
		}
		return c.okStruct(map[string]any{"ok": true, "runs": runs, "presets": autoresearch.DefaultPresets()})
	}
	if m := reAgentUnitAutoResearch.FindStringSubmatch(path); m != nil {
		c.noteAgentSeen(p)
		return c.autoResearchUnitGet(p, m[1], m[2])
	}
	m := reUnitAutoResearch.FindStringSubmatch(path)
	if m == nil {
		return apiErr(404, "Unknown auto-research endpoint: "+path, "")
	}
	return c.autoResearchUnitGet(p, m[1], m[2])
}

func (c *reqCtx) autoResearchUnitGet(p *project.Project, uid, sub string) error {
	if sub != "" && sub != "rounds" {
		return apiErr(404, "Unknown auto-research sub-route: "+sub, "")
	}
	u, err := p.Store.GetUnit(c.ctx, uid)
	if err != nil {
		return err
	}
	run, rounds, err := c.app.AutoResearch.GetByUnit(c.ctx, p.Path, uid)
	if err != nil {
		return err
	}
	if rounds == nil {
		rounds = []autoresearch.Round{}
	}
	if sub == "rounds" {
		runID := ""
		if run != nil {
			runID = run.RunID
		}
		return c.okStruct(map[string]any{"ok": true, "unit_uid": uid, "run_id": runID, "rounds": rounds})
	}
	// Parse structured ark-metrics from the unit (and linked Experiment unit if any).
	rawMetrics, _ := store.ParseArkMetrics(pyjson.Str(u.Value("body")))
	if run != nil && run.ExperimentUID != "" && run.ExperimentUID != uid {
		if expU, err := p.Store.GetUnit(c.ctx, run.ExperimentUID); err == nil && expU != nil {
			expM, _ := store.ParseArkMetrics(pyjson.Str(expU.Value("body")))
			if len(expM) > len(rawMetrics) {
				rawMetrics = expM
			}
		}
	}
	var metrics []store.ArkMetricEntry
	metricsSource := "markdown"
	legacyMetricsCount := 0
	if run != nil && len(rounds) > 0 {
		metrics = buildAuthoritativeRoundMetrics(run, rounds)
		metricsSource = "rounds"
		legacyMetricsCount = countLegacyMarkdownMetrics(rawMetrics, run.RunID)
	} else {
		metrics, legacyMetricsCount = filterAndDedupMarkdownMetrics(rawMetrics, run)
	}
	if metrics == nil {
		metrics = []store.ArkMetricEntry{}
	}
	return c.okStruct(map[string]any{
		"ok":                   true,
		"enabled":              run != nil,
		"unit_uid":             uid,
		"run":                  run,
		"rounds":               rounds,
		"metrics":              metrics,
		"metrics_source":       metricsSource,
		"legacy_metrics_count": legacyMetricsCount,
		"presets":              autoresearch.DefaultPresets(),
	})
}

func (c *reqCtx) autoResearchPost(path string, body *pyjson.Object, actor string) error {
	m := reUnitAutoResearch.FindStringSubmatch(path)
	if m == nil {
		return apiErr(404, "Unknown auto-research endpoint: "+path, "")
	}
	return c.autoResearchUnitPost(m[1], m[2], body, actor)
}

func (c *reqCtx) agentAutoResearchPost(p *project.Project, path string, body *pyjson.Object, actor string) (bool, error) {
	m := reAgentUnitAutoResearch.FindStringSubmatch(path)
	if m == nil {
		return false, nil
	}
	_ = p
	return true, c.autoResearchUnitPost(m[1], m[2], body, actor)
}

func decodePyObj(body *pyjson.Object, dst any) error {
	if body == nil {
		return nil
	}
	return json.Unmarshal(pyjson.Dumps(body), dst)
}

func (c *reqCtx) autoResearchUnitPost(uid, action string, body *pyjson.Object, actor string) error {
	level := "write"
	if action == "screen" {
		level = "read"
	}
	p, err := c.require(level)
	if err != nil {
		return err
	}
	u, err := p.Store.GetUnit(c.ctx, uid)
	if err != nil {
		return err
	}
	if body == nil {
		body = pyjson.NewObject()
	}

	switch action {
	case "":
		return c.autoResearchStart(p, u, body, actor)
	case "pause":
		run, err := c.app.AutoResearch.TransitionStatus(c.ctx, p.Path, uid, autoresearch.StatusPaused, strOrEmpty(body.Value("reason")))
		if err != nil {
			return mapAutoResearchErr(err)
		}
		return c.okStruct(map[string]any{"ok": true, "run": run})
	case "resume":
		run, err := c.app.AutoResearch.TransitionStatus(c.ctx, p.Path, uid, autoresearch.StatusProposing, "")
		if err != nil {
			return mapAutoResearchErr(err)
		}
		var launchedSession any
		if pyjson.Truthy(body.Value("launch_session")) {
			if sid, pub, err := c.launchAutoResearchSession(p, run, run.CurrentRound+1, false, "", ""); err == nil && sid != "" {
				run.ActiveSessionID = sid
				_ = c.app.AutoResearch.UpsertRun(c.ctx, p.Path, run)
				launchedSession = pub
			}
		}
		return c.okStruct(map[string]any{"ok": true, "run": run, "session": launchedSession})
	case "stop":
		reason := strOrEmpty(body.Value("reason"))
		if reason == "" {
			reason = "stopped by " + c.actor()
		}
		run, err := c.app.AutoResearch.TransitionStatus(c.ctx, p.Path, uid, autoresearch.StatusStopped, reason)
		if err != nil {
			return mapAutoResearchErr(err)
		}
		return c.okStruct(map[string]any{"ok": true, "run": run})
	case "screen":
		run, rounds, err := c.app.AutoResearch.GetByUnit(c.ctx, p.Path, uid)
		if err != nil {
			return err
		}
		if run == nil {
			return apiErr(404, "Auto-Research is not enabled on "+uid, "NOT_FOUND")
		}
		var cand autoresearch.RoundCandidate
		if err := decodePyObj(body, &cand); err != nil {
			return apiErr(400, "Invalid screening payload: "+err.Error(), "")
		}
		passed, hits, constraints := autoresearch.ScreenCandidateWithHistory(c.ctx, c.app.AutoResearch.CriticHook(), run, rounds, cand)
		if hits == nil {
			hits = []autoresearch.RedlineHit{}
		}
		return c.statusStruct(200, map[string]any{
			"ok":           passed,
			"passed":       passed,
			"redline_hits": hits,
			"constraints":  constraints,
		})
	case "eval-job":
		return c.autoResearchEvalJob(p, uid, body)
	case "config":
		return c.autoResearchConfigUpdate(p, uid, body)
	case "advance":
		return c.autoResearchAdvance(p, u, body, actor)
	case "rollback":
		reason := strOrEmpty(body.Value("reason"))
		run, rd, err := c.app.AutoResearch.RollbackLastKeep(c.ctx, p.Path, uid, reason)
		if err != nil {
			return mapAutoResearchErr(err)
		}
		return c.okStruct(map[string]any{"ok": true, "run": run, "round": rd})
	default:
		return apiErr(404, "Unknown auto-research action: "+action, "")
	}
}

func (c *reqCtx) autoResearchStart(p *project.Project, unit *pyjson.Object, body *pyjson.Object, actor string) error {
	uid := pyjson.Str(unit.Value("uid"))
	var cfg autoresearch.RunConfig
	if rawCfg, ok := body.Value("config").(*pyjson.Object); ok {
		if err := decodePyObj(rawCfg, &cfg); err != nil {
			return apiErr(400, "Invalid auto-research config: "+err.Error(), "")
		}
	} else {
		if err := decodePyObj(body, &cfg); err != nil {
			return apiErr(400, "Invalid auto-research config: "+err.Error(), "")
		}
	}
	// Preserve existing auto_approve_rounds=true default only when explicitly set;
	// if caller omitted auto_approve_rounds, default to true for isolated exp/* loops.
	if _, has := body.Get("auto_approve_rounds"); !has {
		if rawCfg, ok := body.Value("config").(*pyjson.Object); !ok {
			cfg.AutoApproveRounds = true
		} else if _, has2 := rawCfg.Get("auto_approve_rounds"); !has2 {
			cfg.AutoApproveRounds = true
		}
	}

	// Ensure a canonical Experiment unit exists for ark-metrics writeback when starting on a task.
	if cfg.ExperimentUID == "" {
		if pyjson.Str(unit.Value("type")) == "experiment" {
			cfg.ExperimentUID = uid
		} else if pyjson.Truthy(orDefault(body.Value("create_experiment"), true)) {
			expTags := copyBranchTags(unit)
			expTags = append(expTags, "auto-research", "rrsi")
			expBody := fmt.Sprintf("# Auto-Research Experiment Ledger — %s\n\n- **Metric**: `%s` (`%s`)\n- **Eval command**: `%s`\n- **Baseline**: `%g`\n",
				uid, cfg.Metric, cfg.Direction, cfg.EvalCommand, cfg.BaselineScore)
			expU, err := p.Store.CreateUnit(c.ctx, pyjson.NewObject(
				"type", "experiment",
				"title", fmt.Sprintf("[Auto-Research] %s 实验记录（%s）", uid, cfg.Metric),
				"status", "active",
				"importance", "p1",
				"tags", toAnyStrings(expTags),
				"body", expBody,
			), actor, c.who(p))
			if err == nil && expU != nil {
				expUID := pyjson.Str(expU.Value("uid"))
				cfg.ExperimentUID = expUID
				_, _ = p.Store.CreateLink(c.ctx, expUID, uid, "part_of", nil, actor)
			}
		}
	}

	run, err := c.app.AutoResearch.StartRun(c.ctx, p.Path, p.ID(), uid, c.actor(), cfg)
	if err != nil {
		return mapAutoResearchErr(err)
	}

	// Optionally create an isolated exp/* Git worktree when requested and git repo is available.
	if pyjson.Truthy(body.Value("create_worktree")) && c.app.Worktrees != nil {
		wtMgr := c.app.Worktrees.For(func() (string, error) { return p.Path, nil })
		if wtRes, wtErr := wtMgr.Create(pyjson.NewObject("branch", run.WorktreeBranch, "base", cfg.WorktreeBase)); wtErr == nil && wtRes != nil {
			if wtObj, ok := wtRes.Value("worktree").(*pyjson.Object); ok {
				run.WorktreePath = pyjson.Str(wtObj.Value("path"))
				_ = c.app.AutoResearch.UpsertRun(c.ctx, p.Path, run)
			}
		}
	}

	// Optionally bind an existing session or launch Round 1 standard ARK session.
	var launchedSession any
	if sid := strOrEmpty(body.Value("session_id")); sid != "" {
		run.ActiveSessionID = sid
		_ = c.app.AutoResearch.UpsertRun(c.ctx, p.Path, run)
	} else if pyjson.Truthy(body.Value("launch_session")) {
		if sid, pub, err := c.launchAutoResearchSession(p, run, 1, false, "", ""); err == nil && sid != "" {
			run.ActiveSessionID = sid
			_ = c.app.AutoResearch.UpsertRun(c.ctx, p.Path, run)
			launchedSession = pub
		}
	}

	return c.okStruct(map[string]any{"ok": true, "run": run, "session": launchedSession})
}

func (c *reqCtx) autoResearchAdvance(p *project.Project, unit *pyjson.Object, body *pyjson.Object, actor string) error {
	uid := pyjson.Str(unit.Value("uid"))
	var cand autoresearch.RoundCandidate
	if err := decodePyObj(body, &cand); err != nil {
		return apiErr(400, "Invalid advance payload: "+err.Error(), "")
	}
	pol := c.autoResearchProjPolicy(p)
	out, err := c.app.AutoResearch.EvaluateAndAdvance(c.ctx, p.Path, uid, c.actor(), pol, cand)
	if err != nil {
		var pe *autoresearch.PolicyRejectError
		if errors.As(err, &pe) {
			return c.statusStruct(400, map[string]any{
				"ok":           false,
				"code":         pe.Code,
				"error":        pe.Message,
				"redline_hits": pe.RedlineHits,
				"constraints":  pe.Constraints,
			})
		}
		var ee *autoresearch.EvalFailedError
		if errors.As(err, &ee) {
			return c.statusStruct(400, map[string]any{
				"ok":          false,
				"code":        ee.Code,
				"error":       ee.Message,
				"stdout_tail": ee.StdoutTail,
				"stderr_tail": ee.StderrTail,
				"timed_out":   ee.TimedOut,
			})
		}
		return mapAutoResearchErr(err)
	}

	var decisionUID string
	if out.IdempotentReplay {
		if out.Round != nil {
			decisionUID = out.Round.DecisionUID
		}
	} else {
		// 1. Append edit_history.jsonl into project folder's autoresearch ledger.
		ledgerDir := filepath.Join(p.Path, "autoresearch")
		if err := os.MkdirAll(ledgerDir, 0o700); err == nil {
			f, fErr := os.OpenFile(filepath.Join(ledgerDir, fmt.Sprintf("%s_edit_history.jsonl", uid)), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
			if fErr == nil {
				_, _ = f.WriteString(out.EditHistoryLine + "\n")
				_ = f.Close()
			}
		}

		// 2. Write rich round summary + fenced ```ark-metrics block back to canonical Experiment unit (or task unit).
		targetExpUID := out.Run.ExperimentUID
		if targetExpUID == "" {
			targetExpUID = uid
		}
		if expU, err := p.Store.GetUnit(c.ctx, targetExpUID); err == nil && expU != nil {
			prevBody := strings.TrimRight(pyjson.Str(expU.Value("body")), "\n")
			section := formatExperimentRoundSection(out.Run, out.Round, out.ArkMetricsBlock)
			_, _ = p.Store.UpdateUnit(c.ctx, targetExpUID, pyjson.NewObject("body", prevBody+section), actor, c.who(p))
		}

		// 3. When escalated (hard redline / budget / stall / target / human approval required),
		// automatically create a Decision unit with `needs:human` so it pushes to Web & Android Needs-You!
		if out.NeedDecision && out.DecisionTitle != "" {
			decTags := copyBranchTags(unit)
			decTags = append(decTags, "auto-research", "rrsi", "auto-approve:never")
			decU, err := p.Store.CreateUnit(c.ctx, pyjson.NewObject(
				"type", "decision",
				"title", out.DecisionTitle,
				"status", "open",
				"importance", "p1",
				"tags", toAnyStrings(decTags),
				"body", out.DecisionBody,
			), actor, c.who(p))
			if err == nil && decU != nil {
				decisionUID = pyjson.Str(decU.Value("uid"))
				_, _ = p.Store.CreateLink(c.ctx, decisionUID, uid, "derived_from", nil, actor)
				out.Run.DecisionUID = decisionUID
				out.Round.DecisionUID = decisionUID
				_ = c.app.AutoResearch.UpsertRun(c.ctx, p.Path, out.Run)
				_ = c.app.AutoResearch.UpsertRound(c.ctx, p.Path, out.Round)
				c.app.onUnitNeedsReview(p, decU, c.actor())
			}
		}
	}

	resp := map[string]any{
		"ok":                true,
		"idempotent_replay": out.IdempotentReplay,
		"run":               out.Run,
		"round":             out.Round,
		"approval":          out.Approval,
		"decision_uid":      decisionUID,
	}
	if out.EvalResult != nil {
		resp["eval_result"] = out.EvalResult
	}
	return c.okStruct(resp)
}

func (c *reqCtx) launchAutoResearchSession(p *project.Project, run *autoresearch.Run, nextRound int, judge bool, gpuJobID, logPath string) (string, *pyjson.Object, error) {
	if c.app.Sessions == nil || p.ID() == demoID {
		return "", nil, nil
	}
	platform := run.Config.Platform
	if platform == "" {
		platform = "claude"
	}
	_, rounds, _ := c.app.AutoResearch.GetByUnit(c.ctx, p.Path, run.UnitUID)
	prompt := autoresearch.BuildProposerPromptWithHistory(run, rounds, nextRound)
	title := fmt.Sprintf("[Auto-Research %s] Round %d/%d", run.UnitUID, nextRound, run.Config.Budget.MaxRounds)
	if judge {
		prompt = autoresearch.BuildJudgePrompt(run, nextRound, gpuJobID, logPath)
		title = fmt.Sprintf("[Auto-Research Judge %s] Round %d", run.UnitUID, nextRound)
	}
	launchBody := pyjson.NewObject(
		"platform", platform,
		"title", title,
		"prompt", prompt,
		"task_ref", run.UnitUID,
		"access_mode", "accept_edits",
	)
	if run.Config.Model != "" {
		launchBody.Set("model", run.Config.Model)
	}
	if run.WorktreePath != "" {
		launchBody.Set("work_dir", run.WorktreePath)
	}
	s, err := c.app.Sessions.Start(c.sessionHooks(), launchBody, c.hostBaseURL(), c.actor())
	if err != nil {
		return "", nil, err
	}
	c.app.seedSessionNudgeCursor(c.ctx, s)
	return s.ID, c.app.Sessions.Public(s, true), nil
}

// onAutoResearchGPUJobDone hooks into gpuJobFinished (Wake) so an active
// Auto-Research run linked to this GPU job immediately transitions from
// evaluating -> judging and accumulates GPU hours.
func (a *App) onAutoResearchGPUJobDone(p *project.Project, job *pyjson.Object) {
	if a.AutoResearch == nil || p == nil || job == nil {
		return
	}
	jobID := pyjson.Str(job.Value("id"))
	if jobID == "" {
		return
	}
	ctx := context.Background()
	run, err := a.AutoResearch.FindByGPUJob(ctx, p.Path, jobID)
	if err != nil || run == nil || run.IsTerminal() {
		return
	}
	if !run.HasAccountedGPUJob(jobID) {
		run.ElapsedGPUHours += gpu.JobDuration(job).Hours()
		run.RecordAccountedGPUJob(jobID)
	}
	run.ActiveGPUJobID = ""
	st := strings.ToLower(pyjson.Str(job.Value("status")))
	if st == "errored" || st == "failed" || st == "canceled" {
		run.Status = autoresearch.StatusWaitingHuman
		run.StopReason = fmt.Sprintf("GPU job %s ended with status %s", jobID, st)
	} else {
		run.Status = autoresearch.StatusJudging
	}
	_ = a.AutoResearch.UpsertRun(ctx, p.Path, run)
}

func mapAutoResearchErr(err error) error {
	switch {
	case errors.Is(err, autoresearch.ErrNotFound):
		return apiErr(404, err.Error(), "NOT_FOUND")
	case errors.Is(err, autoresearch.ErrRunMismatch):
		return apiErr(409, err.Error(), "RUN_MISMATCH")
	case errors.Is(err, autoresearch.ErrInvalidSpec), errors.Is(err, autoresearch.ErrInvalidState):
		return apiErr(400, err.Error(), "BAD_REQUEST")
	default:
		return err
	}
}

func copyBranchTags(unit *pyjson.Object) []string {
	var out []string
	if unit == nil {
		return out
	}
	if tags, ok := unit.Value("tags").([]any); ok {
		for _, raw := range tags {
			s := pyjson.Str(raw)
			if strings.HasPrefix(s, "branch:") || strings.HasPrefix(s, "line:") {
				out = append(out, s)
			}
		}
	}
	return out
}

func toAnyStrings(ss []string) []any {
	out := make([]any, 0, len(ss))
	for _, s := range ss {
		out = append(out, s)
	}
	return out
}
