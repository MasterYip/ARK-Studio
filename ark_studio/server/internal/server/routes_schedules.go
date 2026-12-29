// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Scheduled Assistant tasks (Go only, 2026-11-26; internal/schedules,
// chat/scheduled.go).  The user: "对于日常维护，可以使用assistant的api.
// 比如建立一些定时任务（在设置里面）定时任务有固定的提示词，让assistant去维护这个图。"
//
//   GET  /api/project/schedules             tasks with state and next run,
//   GET  /api/agent/v1/schedules            recent runs, templates, failing
//                                           tasks (read access)
//   POST /api/project/schedules             {action: save, task} | {action:
//   POST /api/agent/v1/schedules            delete, id} | {action: run, id}
//                                           (project admins; "owner" is
//                                           the admin who saved it last)
//   GET  /api/project/schedules/transcript  ?run=<id>: one run's messages
//
// A task runs with the project's Assistant (D-0049): the project and global
// settings for the model, and the project's key, read from the server
// environment variable the project names (api_key_env, allowlisted), or the
// server's global Assistant key when the project names none (D-0671).  No
// one's personal key or access is used; writes are logged as
// "assistant:schedule:<id>".  Without a usable project key a task cannot be
// switched on or run, and saved tasks that are on wait (the payload's
// project_key and each task's "blocked" say why).  Suggest mode (the
// default) changes nothing and files its proposals as one review unit;
// roadmap proposals (save_roadmap) always stage a human-confirmed acceptance
// card even in apply mode (T-0866).  The scheduler (StartSchedules) looks at
// every project once a minute; a task never runs twice at once, and after a
// restart a missed task runs once.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/assistcfg"
	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/rnd"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/store"
)

const (
	schedulesPath       = "/api/project/schedules"
	scheduleTranscript  = "/api/project/schedules/transcript"
	agentSchedulesPath  = "/api/agent/v1/schedules"
	scheduleActorPrefix = "assistant:schedule:"
	// scheduleNeedsKey is the error code of a task that cannot be switched
	// on or run without a project Assistant key.
	scheduleNeedsKey = "SCHEDULE_NEEDS_PROJECT_KEY"
	// scheduleBlocked is a task's "blocked" value while it waits for one.
	scheduleBlocked = "no_project_key"
)

var scheduleRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + schedulesPath, "GET,HEAD,POST"},
	{"goonly:exact:" + scheduleTranscript, "GET,HEAD"},
	{"goonly:exact:" + agentSchedulesPath, "GET,HEAD,POST"},
}

// scheduleRunner is swapped in tests (nil: the Assistant runs).
var scheduleRunner func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error)

// schedulesGet answers both GET routes.
func (c *reqCtx) schedulesGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	// Roadmap suggestions have a before/after preview and dedicated acceptance
	// (Map > Roadmap, T-0818).
	if pyjson.Str(c.query.First("action", "")) == "roadmap_preview" {
		return c.roadmapPreviewGet(p)
	}
	f, err := schedules.Load(p.Path)
	if err != nil {
		return err
	}
	_, reason, env, err := scheduleAssistant(p)
	if err != nil {
		return err
	}
	canEdit := c.refuseArchivedWrite(p, "write") == nil && c.sessionScheduleManageCapsFor(p.ID()).Has(org.CapManageProject)
	payload := c.schedulesPayloadWithRoadmap(c.ctx, p, f, canEdit, reason, env, clock.Now())
	c.app.attachHeartbeatQueue(payload, p.ID())
	c.ok(payload)
	return nil
}

// scheduleAssistant is the Assistant configuration a scheduled task of p
// runs with, why it cannot run (org.ProjectKeyReady when it can) and the
// key variable the project names ("" none).
func scheduleAssistant(p *project.Project) (*pyjson.Object, string, string, error) {
	summary, err := p.Summary()
	if err != nil {
		return nil, "", "", err
	}
	global, err := assistcfg.Load()
	if err != nil {
		return nil, "", "", err
	}
	config, reason := org.ResolveProjectAssistant(summary, global)
	return config, reason, pyjson.Str(orDefault(config.Value("api_key_env"), "")), nil
}

func scheduleNeedsKeyErr(reason string) error {
	msg := "Scheduled tasks run with the project Assistant key. "
	switch reason {
	case org.ProjectKeyNotAllowed:
		msg += "The key variable named in Settings › Project › Agents & AI › Assistant (project) is not allowed on this server; a server admin must allow it."
	case org.ProjectKeyUnset:
		msg += "The key variable named in Settings › Project › Agents & AI › Assistant (project) is not set on the server; a server admin must set it."
	default:
		msg += "Neither the project nor the server has an Assistant key: name a key variable in Settings › Project › Agents & AI › Assistant (project) and have a server admin set it, or have a server admin set the server's Assistant key."
	}
	return apiErr(409, msg, scheduleNeedsKey)
}

func scheduleJSON(v any) any {
	raw, _ := json.Marshal(v)
	out, err := pyjson.Loads(string(raw))
	if err != nil {
		return nil
	}
	return out
}

func schedulesPayload(f *schedules.File, canEdit bool, keyReason, keyEnv string, now time.Time) *pyjson.Object {
	return schedulesPayloadMerged(f, canEdit, keyReason, keyEnv, now, nil, nil, nil)
}

func schedulesPayloadMerged(f *schedules.File, canEdit bool, keyReason, keyEnv string, now time.Time,
	pending []roadmapPendingProposal, unitInfo map[string]roadmapUnitInfo, proposalStatus map[string]string) *pyjson.Object {
	tasks := []any{}
	for _, t := range f.Tasks {
		st := f.State[t.ID]
		_, next := schedules.Due(t, st, now)
		o := scheduleJSON(t).(*pyjson.Object)
		o.Set("state", scheduleJSON(st)).Set("next_at", next.UTC().Format(time.RFC3339))
		if t.Enabled && !t.IsSessionTarget() && keyReason != org.ProjectKeyReady {
			o.Set("blocked", scheduleBlocked)
		}
		tasks = append(tasks, o)
	}
	runs := buildRoadmapRuns(f, pending, unitInfo, proposalStatus)
	failing := []any{}
	for _, t := range f.Failing() {
		st := f.State[t.ID]
		failing = append(failing, pyjson.NewObject("id", t.ID, "name", t.Name, "error", st.LastError, "at", st.LastRunAt,
			"failures", int64(st.Failures)))
	}
	// Built-in tasks not saved yet: shown as off, one click switches them on.
	builtin := []any{}
	for _, tpl := range schedules.Templates {
		if !tpl.Builtin {
			continue
		}
		saved := false
		for _, t := range f.Tasks {
			saved = saved || t.Template == tpl.ID
		}
		if !saved {
			builtin = append(builtin, scheduleJSON(tpl))
		}
	}
	return pyjson.NewObject("tasks", tasks, "builtin", builtin, "runs", runs, "failing", failing, "templates", scheduleJSON(schedules.Templates),
		"can_edit", canEdit, "project_key", pyjson.NewObject("ready", keyReason == org.ProjectKeyReady, "reason", keyReason, "env", keyEnv), "limits", pyjson.NewObject("max_steps", int64(schedules.MaxSteps), "max_writes", int64(schedules.MaxWrites),
			"max_tokens", int64(schedules.MaxTokens)))
}

// schedulesPost answers both POST routes (project admins, including non-read-only
// paired phones of project admins under D-0814; graph editors may also accept
// roadmap suggestions under T-0822).
func (c *reqCtx) schedulesPost(body *pyjson.Object) error {
	action := pyjson.Str(body.Value("action"))
	p, err := c.require("read")
	canEdit := err == nil && (c.app.Auth() == nil || c.sessionScheduleManageCapsFor(p.ID()).Has(org.CapManageProject))
	if err == nil && !canEdit {
		err = apiErr(403, capabilityDeniedMessage(org.CapManageProject), codeCapabilityForbidden)
	}
	if err != nil && action == "accept_roadmap" && c.hasCap(org.CapEditGraph) {
		// T-0822: graph editors without manage_project may still accept a roadmap suggestion.
		p, err = c.require("read")
	}
	if err != nil {
		return err
	}
	owner := c.actor()
	now := clock.Now().UTC()
	_, keyReason, keyEnv, err := scheduleAssistant(p)
	if err != nil {
		return err
	}
	var applied, acceptedUnit *pyjson.Object
	switch action {
	case "save":
		raw := pyjson.Dumps(body.Value("task"))
		var t schedules.Task
		if err := json.Unmarshal(raw, &t); err != nil {
			return apiErr(400, "task: "+err.Error(), "")
		}
		if err := schedules.Normalize(&t); err != nil {
			return apiErr(400, err.Error(), "")
		}
		if t.Enabled && !t.IsSessionTarget() && keyReason != org.ProjectKeyReady {
			return scheduleNeedsKeyErr(keyReason)
		}
		var saved schedules.Task
		err := schedules.Update(p.Path, func(f *schedules.File) error {
			stamp := now.Format(time.RFC3339)
			t.Owner = owner // the admin who saved it last (it runs with the project key)
			t.UpdatedAt = stamp
			if t.ID == "" {
				if len(f.Tasks) >= schedules.MaxTasks {
					return apiErr(400, fmt.Sprintf("at most %d scheduled tasks per project", schedules.MaxTasks), "")
				}
				t.ID = "st_" + rnd.Hex("schedule", 4)
				t.CreatedAt = stamp
				f.Tasks = append(f.Tasks, t)
			} else {
				_, old := f.Find(t.ID)
				if old == nil {
					return apiErr(404, "scheduled task not found: "+t.ID, "")
				}
				t.CreatedAt = old.CreatedAt
				*old = t
			}
			saved = t
			return nil
		})
		if err != nil {
			return err
		}
		if err := p.Store.LogActivity(c.ctx, c.writeActor(), "schedule.save", nil,
			pyjson.NewObject("id", saved.ID, "name", saved.Name, "mode", saved.Mode, "enabled", saved.Enabled)); err != nil {
			return err
		}
	case "delete":
		id := pyjson.Str(body.Value("id"))
		err := schedules.Update(p.Path, func(f *schedules.File) error {
			i, t := f.Find(id)
			if t == nil {
				return apiErr(404, "scheduled task not found: "+id, "")
			}
			f.Tasks = append(f.Tasks[:i], f.Tasks[i+1:]...)
			delete(f.State, id)
			return nil
		})
		if err != nil {
			return err
		}
		if err := p.Store.LogActivity(c.ctx, c.writeActor(), "schedule.delete", nil, pyjson.NewObject("id", id)); err != nil {
			return err
		}
	case "run":
		id := pyjson.Str(body.Value("id"))
		f, err := schedules.Load(p.Path)
		if err != nil {
			return err
		}
		_, t := f.Find(id)
		if t == nil {
			return apiErr(404, "scheduled task not found: "+id, "")
		}
		if !t.IsSessionTarget() && keyReason != org.ProjectKeyReady {
			return scheduleNeedsKeyErr(keyReason)
		}
		run, started, err := c.app.beginSchedule(p, *t, "manual")
		if err != nil {
			return err
		}
		if !started {
			return apiErr(409, "this task is running already", "SCHEDULE_RUNNING")
		}
		go c.app.runSchedule(context.Background(), p, *t, run)
	case "apply_roadmap":
		var aerr error
		applied, aerr = c.applyRoadmapProposal(p, pyjson.Str(body.Value("run")))
		if aerr != nil {
			return aerr
		}
	case "accept_roadmap":
		var aerr error
		applied, acceptedUnit, aerr = c.acceptRoadmapProposal(p, pyjson.Str(body.Value("run")), pyjson.Str(body.Value("unit")))
		if aerr != nil {
			return aerr
		}
	case "wake", "cancel_wake":
		if err := c.schedulesWakeAction(p, pyjson.Str(body.Value("action")), body); err != nil {
			return err
		}
	default:
		return apiErr(400, `action must be "save", "delete", "run", "apply_roadmap", "accept_roadmap", "wake" or "cancel_wake"`, "")
	}
	f, err := schedules.Load(p.Path)
	if err != nil {
		return err
	}
	payload := c.schedulesPayloadWithRoadmap(c.ctx, p, f, canEdit && c.refuseArchivedWrite(p, "write") == nil, keyReason, keyEnv, now)
	c.app.attachHeartbeatQueue(payload, p.ID())
	if applied != nil {
		payload.Set("applied", applied)
	}
	if acceptedUnit != nil {
		payload.Set("unit", acceptedUnit)
	}
	c.ok(payload)
	return nil
}

// scheduleTranscriptGet is GET /api/project/schedules/transcript?run=.
func (c *reqCtx) scheduleTranscriptGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	id := c.query.First("run", "")
	if !strings.HasPrefix(id, "sr_") || strings.ContainsAny(id, `/\.`) {
		return apiErr(400, "run is required", "")
	}
	tPath := filepath.Join(p.Path, "logs", "schedules", id+".json")
	if c.app.Auth() != nil {
		f, _ := schedules.Load(p.Path)
		found := false
		if f != nil {
			for _, run := range f.Runs {
				if run.ID == id {
					found = true
					if run.OwnerOnly && !sameActor(c.actor(), run.Owner) {
						return apiErr(404, "no transcript for this run", "")
					}
					break
				}
			}
		}
		// If an owner-only run was pruned past MaxRuns, its transcript keeps mode 0600.
		if !found {
			if fi, serr := os.Stat(tPath); serr == nil && fi.Mode().Perm()&0o077 == 0 {
				return apiErr(404, "no transcript for this run", "")
			}
		}
	}
	raw, err := os.ReadFile(tPath)
	if err != nil {
		return apiErr(404, "no transcript for this run", "")
	}
	data, err := pyjson.Loads(string(raw))
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("run", id, "transcript", data))
	return nil
}

// ------------------------------------------------------------ running

func (a *App) beginSchedule(p *project.Project, t schedules.Task, trigger string) (schedules.Run, bool, error) {
	now := clock.Now().UTC()
	run := schedules.Run{ID: "sr_" + rnd.Hex("schedule-run", 6), Task: t.ID, Name: t.Name, Trigger: trigger, Mode: t.Mode,
		Owner: t.Owner, StartedAt: now.Format(time.RFC3339)}
	started, err := schedules.Begin(p.Path, t, run, now)
	return run, started, err
}

// scheduleCtx is a request context acting as user (the Inbox files items
// with it, routes_inbox.go).
func (a *App) scheduleCtx(ctx context.Context, p *project.Project, user string) *reqCtx {
	return &reqCtx{app: a, ctx: ctx, user: user, project: p, resolved: true}
}

// scheduleWho resolves assignees for a run's writes.  No account is the
// creator: a run's units are not assigned to whoever saved the task.
func (a *App) scheduleWho(ctx context.Context, p *project.Project) store.Who {
	c := &reqCtx{app: a, ctx: ctx, project: p, resolved: true}
	pid := p.ID()
	return store.Who{
		Resolve: func(name string) (string, error) { return c.resolveAssignee(name, pid) },
		Creator: func() string { return "" },
	}
}

// runSchedule runs one begun task and records the result.
func (a *App) runSchedule(ctx context.Context, p *project.Project, t schedules.Task, run schedules.Run) {
	if t.IsSessionTarget() {
		a.runSessionSchedule(ctx, p, t, run)
		return
	}
	now := clock.Now().UTC()
	actEpoch, actID, _ := p.Store.ActivityHeadExcluding(ctx, "schedule.")
	if f, err := schedules.Load(p.Path); err == nil {
		tCheck := t
		if run.Trigger == "manual" {
			tCheck.SkipWhenIdle = false
		}
		guard := schedules.CheckGuardrails(ctx, tCheck, f.State[t.ID], now, actEpoch, actID, p.ID(), scheduleBudgetGate{app: a})
		if guard.Skip {
			_ = schedules.RecordSkip(p.Path, t, run, guard.Reason, guard.Detail, actEpoch, actID, now)
			return
		}
	}
	result, err := a.executeSchedule(ctx, p, t, &run)
	now = clock.Now().UTC()
	run.FinishedAt = now.Format(time.RFC3339)
	switch {
	case err != nil:
		run.Status, run.Error = "failed", truncate(err.Error(), 600)
	case result.Stopped != "":
		run.Status = "stopped"
	default:
		run.Status = "ok"
	}
	if result != nil {
		run.Summary = truncate(result.Message, 2000)
		run.Touched, run.Steps, run.Tokens = result.Touched, result.Steps, result.Tokens
		run.Writes, run.Proposals, run.Stopped, run.Model = len(result.Writes), len(result.Proposals), result.Stopped, result.Model
		if dir := filepath.Join(p.Path, "logs", "schedules"); os.MkdirAll(dir, 0o755) == nil {
			if raw := pyjson.Dumps(result.Transcript); len(raw) > 0 {
				perm := os.FileMode(0o644)
				if run.OwnerOnly {
					perm = 0o600
				}
				_ = os.WriteFile(filepath.Join(dir, run.ID+".json"), raw, perm)
			}
		}
	}
	_ = schedules.Finish(p.Path, run, now)
	if run.Status == "ok" || run.Status == "stopped" {
		_ = schedules.RecordRunAccounting(p.Path, t, run.CostUSD, actEpoch, actID, "", now)
	}
	actDetail := pyjson.NewObject("id", t.ID, "name", t.Name,
		"run", run.ID, "status", run.Status, "mode", t.Mode, "touched", int64(len(run.Touched)), "review", run.Review)
	if run.OwnerOnly {
		actDetail.Set("private", true)
		if run.Error != "" {
			actDetail.Set("error_redacted", true)
		}
	} else {
		actDetail.Set("error", run.Error)
	}
	_ = p.Store.LogActivity(ctx, scheduleActorPrefix+t.ID, "schedule.run", nil, actDetail)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

func (a *App) executeSchedule(ctx context.Context, p *project.Project, t schedules.Task, run *schedules.Run) (*chat.ScheduledResult, error) {
	config, reason, _, err := scheduleAssistant(p)
	if err != nil {
		return nil, err
	}
	if reason != org.ProjectKeyReady {
		return nil, scheduleNeedsKeyErr(reason)
	}
	if t.Template == schedules.InboxTemplate { // the saving admin's Inbox, not this project (inbox_triage.go)
		userID, err := a.Org.UserIDFor(ctx, t.Owner)
		if err != nil || userID == "" {
			return nil, fmt.Errorf("the account %s is not available", t.Owner)
		}
		return a.triageInboxWith(ctx, userID, nil, t.Prompt, config)
	}
	actor := scheduleActorPrefix + t.ID
	who := a.scheduleWho(ctx, p)
	env := &chat.Env{Ctx: ctx, Store: p.Store, ProjectID: p.ID(), ProjectName: p.Name(), ProjectPath: p.Path, Config: config,
		AgentToken: a.AgentToken(), Who: who, Actor: actor}
	extra := scheduleTools(ctx, p.Store, actor, who)
	sessTools, sessBridge := scheduleSessionToolsWithBridge(ctx, a, p, t, actor)
	extra = append(extra, sessTools...)
	req := chat.ScheduledRequest{Name: t.Name, Prompt: t.Prompt, Suggest: t.Mode != "apply", MaxSteps: t.MaxSteps,
		MaxWrites: t.MaxWrites, MaxTokens: t.MaxTokens, Extra: extra}
	if isRoadmapScheduleTask(t) {
		req.WrapUpPrompt = roadmapSuggestWrapUpPrompt
		req.MinProposals = 1
	}
	runner := scheduleRunner
	if runner == nil {
		runner = func(env *chat.Env, req chat.ScheduledRequest) (*chat.ScheduledResult, error) {
			return env.ScheduledRun(req)
		}
	}
	result, err := runner(env, req)
	if sessBridge.isPrivateRun() {
		run.OwnerOnly = true
	}
	if err != nil {
		if result == nil {
			return nil, err
		}
		return result, err
	}
	if run.OwnerOnly {
		// Never copy details derived from private (shared=false) sessions into
		// project-wide artifacts or roadmap review cards visible to other readers.
		if req.Suggest && len(result.Proposals) > 0 {
			run.ProposalSummary = truncate(summarizeProposals(result.Proposals), 600)
			run.CanApplyRoadmap = false
			saveRunProposals(p.Path, run.ID, result.Proposals)
		}
	} else if hasRoadmapProposal(result.Proposals) {
		run.ProposalSummary = truncate(summarizeProposals(result.Proposals), 600)
		backfillLegacyRoadmapProposals(ctx, p)
		staged, serr := stageScheduledRoadmapProposal(ctx, p, t, *run, result, actor, who)
		if serr != nil {
			return result, serr
		}
		if staged != nil && staged.Proposal != nil {
			saveRunProposals(p.Path, run.ID, result.Proposals)
			run.Review = staged.Proposal.ReviewUnit
			// A deduplicated run updates the older pending card in place; keep
			// this new run as history so only one pending candidate appears.
			run.CanApplyRoadmap = staged.Proposal.ID == run.ID
			invalidateBoardCache()
			a.onUnitNeedsReview(p, staged.Unit, t.Owner)
		}
	} else if req.Suggest && len(result.Proposals) > 0 {
		run.ProposalSummary = truncate(summarizeProposals(result.Proposals), 600)
		run.CanApplyRoadmap = false
		uid, err := fileProposals(ctx, p.Store, t, *run, result, actor, who)
		if err != nil {
			return result, err
		}
		saveRunProposals(p.Path, run.ID, result.Proposals)
		run.Review = uid
		if u, uerr := p.Store.GetUnit(ctx, uid); uerr == nil && u != nil {
			a.onUnitNeedsReview(p, u, t.Owner)
		}
	}
	return result, nil
}

// fileProposals writes a dry run's proposals as one review unit.
func fileProposals(ctx context.Context, st *store.Store, t schedules.Task, run schedules.Run, r *chat.ScheduledResult, actor string, who store.Who) (string, error) {
	var b strings.Builder
	b.WriteString("## 建议的改动 {#changes}\n\n")
	for i, op := range r.Proposals {
		b.WriteString(fmt.Sprintf("%d. %s\n", i+1, proposalLine(op)))
		writeRoadmapProposalPreview(&b, op)
	}
	b.WriteString("\n## 总结 {#summary}\n\n")
	b.WriteString(strings.TrimSpace(r.Message))
	b.WriteString(fmt.Sprintf("\n\n## 运行 {#run}\n\n定时任务「%s」（%s），用项目 Assistant 试运行（只建议，不改动）；运行 %s，%d 次模型调用、%d tokens。\n\n```json\n",
		t.Name, t.ID, run.ID, r.Steps, r.Tokens))
	raw := pyjson.Dumps(r.Proposals)
	b.Write(raw)
	b.WriteString("\n```\n")
	title := fmt.Sprintf("定时任务建议：%s · %s", t.Name, clock.Now().UTC().Format("2006-01-02"))
	note := fmt.Sprintf("看 [建议的改动](#changes)：定时任务「%s」提出 %d 项改动，都还没有执行；接受后由人或 agent 照此修改。", t.Name, len(r.Proposals))
	data := pyjson.NewObject("type", "artifact", "title", title, "body", b.String(), "status", "review",
		"importance", "p3", "origin", "schedule", "review_note", note)
	if hasRoadmapProposal(r.Proposals) {
		note = fmt.Sprintf("看 [建议的改动](#changes)：定时任务「%s」生成了路线图更新建议（尚未写入）；请到「地图 › 路线图」页对照当前与建议路线图，点击「接受并更新路线图」一键写入；退回或批注可通过该审阅节点进行。", t.Name)
		data.Set("review_note", note)
		if meta := roadmapProposalMetaForRun(t, run, r.Proposals); meta != nil {
			data.Set("meta", pyjson.NewObject("roadmap_proposal", meta))
		}
		if assignee := scheduleOwnerAssignee(t.Owner, who); assignee != "" {
			data.Set("assignee", assignee)
		}
	}
	unit, err := st.CreateUnit(ctx, data, actor, who)
	if err != nil {
		return "", err
	}
	return pyjson.Str(unit.Value("uid")), nil
}

func proposalLine(v any) string {
	o, _ := v.(*pyjson.Object)
	if o == nil {
		return pyjson.Str(v)
	}
	switch pyjson.Str(o.Value("op")) {
	case "create":
		return fmt.Sprintf("新建 %s「%s」（%s）", pyjson.Str(o.Value("type")), pyjson.Str(o.Value("title")), pyjson.Str(o.Value("ref")))
	case "update":
		return fmt.Sprintf("修改 %s：%s", pyjson.Str(o.Value("uid")), string(pyjson.Dumps(o)))
	case "link":
		return fmt.Sprintf("关联 %s —%s→ %s", pyjson.Str(o.Value("source")), pyjson.Str(o.Value("relation")), pyjson.Str(o.Value("target")))
	case "add_tags":
		args, _ := o.Value("args").(*pyjson.Object)
		return fmt.Sprintf("给 %s 加标签 %s", pyjson.Str(args.Value("ref")), string(pyjson.Dumps(args.Value("tags"))))
	case "save_roadmap":
		args, _ := o.Value("args").(*pyjson.Object)
		doc, _ := args.Value("roadmap").(*pyjson.Object)
		var lanes, points []any
		if doc != nil {
			lanes, _ = doc.Value("lanes").([]any)
			points, _ = doc.Value("points").([]any)
		}
		base, _ := args.Value("base_revision").(int64)
		where := "路线图"
		if scope := singleLineText(roadmapScopeArg(args)); scope != "" {
			where = fmt.Sprintf("路线图（%s）", strings.ReplaceAll(scope, "`", "'"))
		}
		return fmt.Sprintf("更新%s：%d 行、%d 个点（基于修订 %d；可到「地图 › 路线图」页对照预览并点击「接受并更新路线图」写入，完整文档见下方 JSON）",
			where, len(lanes), len(points), base)
	case "message_agent_session":
		args, _ := o.Value("args").(*pyjson.Object)
		cleanMD := func(s string) string {
			return strings.ReplaceAll(singleLineText(s), "`", "'")
		}
		sid := cleanMD(pyjson.Str(args.Value("session_id")))
		kind := cleanMD(pyjson.Str(args.Value("kind")))
		if kind == "" {
			kind = "patrol"
		}
		unit := cleanMD(pyjson.Str(args.Value("unit")))
		body := truncate(cleanMD(pyjson.Str(args.Value("body"))), 120)
		if unit != "" {
			return fmt.Sprintf("向会话 `%s` 发送 %s 消息（关联 %s）：%s", sid, kind, unit, body)
		}
		return fmt.Sprintf("向会话 `%s` 发送 %s 消息：%s", sid, kind, body)
	}
	return string(pyjson.Dumps(o))
}

// scheduleTools are the extra tools of a run: the line helpers, a tag writer
// that only adds, and the roadmap (read, and replace as a whole).
func scheduleTools(ctx context.Context, st *store.Store, actor string, who store.Who) []chat.ExtraTool {
	spec := func(name, desc string, props *pyjson.Object, required ...any) *pyjson.Object {
		params := pyjson.NewObject("type", "object", "properties", props)
		if len(required) > 0 {
			params.Set("required", required)
		}
		return pyjson.NewObject("type", "function", "function", pyjson.NewObject("name", name, "description", desc, "parameters", params))
	}
	str := pyjson.NewObject("type", "string")
	return []chat.ExtraTool{
		{Name: "branch_status", Spec: spec("branch_status", "List the project's lines of work (line tags such as branch:<name>; the tag namespace is prefix): size, open units, waiting items, last activity, status (active, quiet, stalled, done) and their topic. open, pending, last_activity and status cover the line and every line below it (a parent is done only when its whole subtree is); own_open, own_pending, own_last_activity and own_status are the line's own units.", pyjson.NewObject()),
			Run: func(*pyjson.Object) (*pyjson.Object, error) { return st.Branches(ctx) }},
		{Name: "suggest_line_tags", Spec: spec("suggest_line_tags", "Line tags proposed for units without one, from part_of links: inherit (the nearest tagged ancestor's tags) and new_lines (an untagged goal with several units below it). Read only.", pyjson.NewObject()),
			Run: func(*pyjson.Object) (*pyjson.Object, error) {
				out, err := st.BranchSuggestions(ctx, store.BranchSuggestOptions{Limit: 80})
				return out, err
			}},
		{Name: "orphan_units", Spec: spec("orphan_units", "Units (not topics) without a part_of or derived_from parent, newest first.", pyjson.NewObject("limit", pyjson.NewObject("type", "integer", "minimum", 1, "maximum", 200))),
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				n, _ := args.Value("limit").(int64)
				return st.OrphanUnits(ctx, int(n))
			}},
		{Name: "add_tags", Write: true, Spec: spec("add_tags", "Add tags to one unit (other tags stay). Use for line tags.", pyjson.NewObject("ref", str, "tags", pyjson.NewObject("type", "array", "items", str)), "ref", "tags"),
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				var tags []string
				list, _ := args.Value("tags").([]any)
				for _, x := range list {
					if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
						tags = append(tags, strings.TrimSpace(s))
					}
				}
				ref := strings.TrimSpace(pyjson.Str(args.Value("ref")))
				if ref == "" || len(tags) == 0 {
					return pyjson.NewObject("error", "ref and tags are required"), nil
				}
				if _, err := st.BatchUpdate(ctx, []store.BatchItem{{Ref: ref, TagsAdd: tags}}, "", actor, who); err != nil {
					return nil, err
				}
				return pyjson.NewObject("uid", ref, "added", list), nil
			}},
		{Name: "get_roadmap", Spec: spec("get_roadmap", "A roadmap (Roadmap view): {scope, revision, roadmap: {goal, lanes, points}, limits, warnings, own}. Without scope it is the project's, and scoped lists the topics and lines that keep their own. scope topic:<uid> or line:<line tag> reads that topic's or line's; one without its own (own false) shows the part of the project's that comes from its units, with revision 0. limits is the soft size suited to the scope (lanes, points, side branches; grows linearly up to knee=400 evidence units [scale_mode=linear] and smoothly switches to sqrt growth past knee [scale_mode=sqrt]) with hard ceilings under max; warnings say where the current roadmap exceeds limits and recommend condensing non-critical intermediate points rather than deleting nodes. Each lane is a research line with id, name, question/purpose, now, next and optional branches [{id, name, purpose, status, parent}]. Each point has id, lane, branch, date, kind (start, ok, fail, turn, merge), label, note, sources (unit uids), from (earlier point ids), and optional branch_id, branch_name, branch_purpose, branch_status.", pyjson.NewObject("scope", str)),
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				out, err := st.ScopedRoadmap(ctx, roadmapScopeArg(args))
				if err != nil {
					return pyjson.NewObject("error", err.Error()), nil
				}
				return out, nil
			}},
		{Name: "save_roadmap", Write: true, ProposalOnly: true, Spec: spec("save_roadmap", "Propose a complete new roadmap document for a person to confirm on Map > Roadmap. This never changes the live roadmap directly, even in apply mode: every call stages a human-confirmed roadmap acceptance card. base_revision is the revision get_roadmap returned (0 when there is none). Each lane: id, name (<=24 chars), question or purpose (<=60), now, next, optional branches [{id, name, purpose, status (active|merged|dropped), parent}]. Each point: id, lane, branch (0 main line, 1-6 side track), date YYYY-MM-DD, kind (start, ok, fail, turn, merge; merge requires >=2 ids in from), label (<=30 CJK chars), note, sources (1-8 unit uids), from (point ids not later than it), optional branch_id, branch_name (<=24), branch_purpose (<=60), branch_status (active|merged|dropped). Do not delete existing points to stay under limits; when exceeding limits (especially in scale_mode=sqrt), condense consecutive non-critical intermediate points into summary milestones while keeping topology and from links intact. The answer lists warnings when it is larger than limits. scope as in get_roadmap (empty: the project's).",
			pyjson.NewObject("base_revision", pyjson.NewObject("type", "integer", "minimum", 0), "roadmap", pyjson.NewObject("type", "object"), "scope", str), "base_revision", "roadmap"),
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				doc, base, msg := roadmapArgs(args)
				if msg != "" {
					return pyjson.NewObject("error", msg), nil
				}
				checked, err := st.CheckScopedRoadmap(ctx, roadmapScopeArg(args), doc, base)
				if err != nil {
					return pyjson.NewObject("error", err.Error()), nil
				}
				return pyjson.NewObject("proposed", true, "scope", checked.Scope, "warnings", roadmapWarnings(checked.Warnings)), nil
			},
			Check: func(args *pyjson.Object) *pyjson.Object {
				doc, base, msg := roadmapArgs(args)
				if msg != "" {
					return pyjson.NewObject("error", msg)
				}
				checked, err := st.CheckScopedRoadmap(ctx, roadmapScopeArg(args), doc, base)
				if err != nil {
					return pyjson.NewObject("error", err.Error())
				}
				return pyjson.NewObject("warnings", roadmapWarnings(checked.Warnings))
			}},
	}
}

func roadmapScopeArg(args *pyjson.Object) string {
	scope, _ := args.Value("scope").(string)
	return scope
}

func roadmapArgs(args *pyjson.Object) (*pyjson.Object, int64, string) {
	doc, ok := args.Value("roadmap").(*pyjson.Object)
	if !ok {
		return nil, 0, "roadmap is required: {goal, lanes, points}"
	}
	base, ok := args.Value("base_revision").(int64)
	if !ok {
		return nil, 0, "base_revision is required: the revision get_roadmap returned (0 when there is none)"
	}
	return doc, base, ""
}

// ------------------------------------------------------------ scheduler

var scheduleLoopOnce sync.Once

// StartSchedules checks every project for due tasks every `every` until ctx
// ends.  Runs left "running" by a stopped server are closed first.
func (a *App) StartSchedules(ctx context.Context, every time.Duration) {
	scheduleLoopOnce.Do(func() {
		go func() {
			a.scheduleTick(ctx, true)
			ticker := time.NewTicker(every)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
					a.scheduleTick(ctx, false)
				}
			}
		}()
	})
}

// scheduleTick starts the due tasks of every project (recover: first tick).
func (a *App) scheduleTick(ctx context.Context, recover bool) {
	rows, err := a.Org.ListProjects(ctx)
	if err != nil {
		return
	}
	now := clock.Now().UTC()
	for _, row := range rows {
		path := row.Str("path")
		if path == "" || !schedules.Exists(path) {
			continue
		}
		if recover {
			_ = schedules.RecoverStale(path, now)
		}
		f, err := schedules.Load(path)
		if err != nil || len(f.Tasks) == 0 {
			continue
		}
		var p *project.Project
		var keyChecked, keyReady bool
		for _, t := range f.Tasks {
			if due, _ := schedules.Due(t, f.State[t.ID], now); !due {
				continue
			}
			if p == nil {
				if p = a.nudgeProject(ctx, row.Str("id")); p == nil || p.Store.Archived() {
					break // archived projects run nothing (routes_projectarchive.go)
				}
			}
			// Assistant tasks require a ready project Assistant key; coding-session
			// heartbeat tasks bypass the Assistant key gate (T-0763).
			if !t.IsSessionTarget() {
				if !keyChecked {
					_, reason, _, err := scheduleAssistant(p)
					keyReady = err == nil && reason == org.ProjectKeyReady
					keyChecked = true
				}
				if !keyReady {
					continue
				}
			}
			run, started, err := a.beginSchedule(p, t, "schedule")
			if err != nil || !started {
				continue
			}
			go a.runSchedule(ctx, p, t, run)
		}
	}
}
