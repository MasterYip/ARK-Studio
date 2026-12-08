// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Assistant -> Agent Session bridge (T-0363):
// Connects both the interactive Assistant (/api/chat, /api/chat/stream) and
// Scheduled Assistant tasks (routes_schedules.go) to ARK's managed agent
// sessions with strict ownership & D-0174 shared-session isolation, archived
// project & Desktop-Link guards, secret redaction, atomic per-run & per-target
// rate limiting (with rollback on failed delivery), unforgeable envelopes, and
// durable activity auditing.

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/mobile"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
)

const (
	assistantMsgMaxRunes      = 4000
	assistantMsgMaxPerRun     = 8
	assistantMsgOwnerWindow   = 5 * time.Minute
	assistantMsgOwnerLimit    = 12
	assistantMsgTargetWindow  = 10 * time.Minute
	assistantMsgTargetLimit   = 2
	assistantSessionStallSpan = 15 * time.Minute
	assistantTailTextMaxRunes = 320
)

// assistantMsgLimiter guards against runaway Assistant loops or rapid patrol
// spam across both interactive turns and scheduled runs.
type assistantMsgLimiter struct {
	mu     sync.Mutex
	owner  map[string][]time.Time // ownerKey -> timestamps
	target map[string][]time.Time // ownerKey->sessionID -> timestamps
}

var assistantMsgLimiters sync.Map // *App -> *assistantMsgLimiter

func (a *App) assistantMsgLimiter() *assistantMsgLimiter {
	v, _ := assistantMsgLimiters.LoadOrStore(a, &assistantMsgLimiter{
		owner:  map[string][]time.Time{},
		target: map[string][]time.Time{},
	})
	return v.(*assistantMsgLimiter)
}

func (l *assistantMsgLimiter) reserve(ownerKey, targetID string, now time.Time) (rollback func(), err error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	oCut := now.Add(-assistantMsgOwnerWindow)
	oList := pruneTimes(l.owner[ownerKey], oCut)
	if len(oList) == 0 {
		delete(l.owner, ownerKey)
	}
	if len(oList) >= assistantMsgOwnerLimit {
		retry := int(oList[0].Add(assistantMsgOwnerWindow).Sub(now).Seconds()) + 1
		if retry < 1 {
			retry = 1
		}
		return nil, &pyerr.ValueError{Message: fmt.Sprintf(
			"Assistant agent-message rate limit reached (%d per %d min). Wait %ds before messaging more sessions.",
			assistantMsgOwnerLimit, int(assistantMsgOwnerWindow.Minutes()), retry,
		)}
	}
	tKey := ownerKey + "->" + targetID
	tCut := now.Add(-assistantMsgTargetWindow)
	tList := pruneTimes(l.target[tKey], tCut)
	if len(tList) == 0 {
		delete(l.target, tKey)
	}
	if len(tList) >= assistantMsgTargetLimit {
		retry := int(tList[0].Add(assistantMsgTargetWindow).Sub(now).Seconds()) + 1
		if retry < 1 {
			retry = 1
		}
		return nil, &pyerr.ValueError{Message: fmt.Sprintf(
			"Cooldown active for session %s (%d messages per %d min). Wait %ds before messaging it again.",
			targetID, assistantMsgTargetLimit, int(assistantMsgTargetWindow.Minutes()), retry,
		)}
	}
	l.owner[ownerKey] = append(oList, now)
	l.target[tKey] = append(tList, now)
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.owner[ownerKey] = removeLastTime(l.owner[ownerKey], now)
		if len(l.owner[ownerKey]) == 0 {
			delete(l.owner, ownerKey)
		}
		l.target[tKey] = removeLastTime(l.target[tKey], now)
		if len(l.target[tKey]) == 0 {
			delete(l.target, tKey)
		}
	}, nil
}

func removeLastTime(list []time.Time, target time.Time) []time.Time {
	for i := len(list) - 1; i >= 0; i-- {
		if list[i].Equal(target) {
			return append(list[:i], list[i+1:]...)
		}
	}
	return list
}

type assistantSessionBridge struct {
	app           *App
	owner         string // signed-in user or schedule task owner ("" allowed only in local no-auth mode)
	actorLabel    string // e.g. "assistant:MasterYip" or "assistant:schedule:sch_..."
	hostHeader    string
	perRunMax     int
	sharedOnly    bool   // true for scheduled tasks in auth mode: never leak private sessions into project-readable logs
	lockedProject string // non-empty when locked to a single project (Desktop Link, task token, scheduled task)
	resolve       func(ctx context.Context, projectID, level string) (*project.Project, string, error)
	mu            sync.Mutex
	sentInRun     int
}

// assistantSessionBridge builds the interactive Assistant's SessionBridge for
// request c, bound to runCtx (detached from HTTP request cancellation). Uses
// the same project permission checks as assistantScope, plus Desktop-Link
// forcedProject, task-read-token, and archived-project checks.
func (c *reqCtx) assistantSessionBridge(runCtx context.Context, cur *project.Project) chat.SessionBridge {
	if c.app == nil || c.app.Sessions == nil || cur == nil {
		return nil
	}
	owner := c.actor()
	actor := "assistant:local"
	if owner != "" {
		actor = "assistant:" + owner
	}
	host := ""
	if c.r != nil {
		host = c.r.Host
	}
	// Evaluate task-read-token guard and single-project lock synchronously while
	// c.r is still valid so detached background calls never touch the completed
	// *http.Request. Match routes_providers.go: QR-paired phones cover all
	// projects their account can access; only Desktop Link (SourceDesktop) and
	// non-mobile forcedProject tokens stay locked to one project.
	taskReadErr := c.rejectTaskReadToken("steer agent sessions")
	lockedProject := ""
	if s := c.mobileSession; s != nil {
		source := "qr"
		if c.app != nil && c.app.Mobile != nil {
			if r := c.app.Mobile.PairingFor(s); r != nil {
				source = r.Source
			}
		}
		if source == mobile.SourceDesktop {
			lockedProject = s.ProjectID
		}
	} else if c.forcedProject != "" {
		lockedProject = c.forcedProject
	}
	base := c.detached(runCtx)
	return &assistantSessionBridge{
		app:           c.app,
		owner:         owner,
		actorLabel:    actor,
		hostHeader:    host,
		perRunMax:     assistantMsgMaxPerRun,
		lockedProject: lockedProject,
		resolve: func(ctx context.Context, projectID, level string) (*project.Project, string, error) {
			rc := base
			if ctx != nil {
				rc = base.detached(ctx)
			}
			pid := strings.TrimSpace(projectID)
			if pid == "" {
				pid = cur.ID()
			}
			if lockedProject != "" && pid != lockedProject {
				return nil, "", &pyerr.ValueError{Message: "This session is scoped to its linked project; cross-project agent session access is not allowed."}
			}
			if level == "write" && taskReadErr != nil {
				return nil, "", &pyerr.ValueError{Message: errText(taskReadErr)}
			}
			role, err := rc.assistantRole(pid)
			if err != nil {
				return nil, "", err
			}
			if role == "" {
				return nil, "", &pyerr.ValueError{Message: "Project not found or not accessible for this account."}
			}
			if !chat.RoleAllows(role, level) {
				return nil, "", &pyerr.ValueError{Message: "Your access to this project is " + role + "; this action needs " + level + " access."}
			}
			p := cur
			if pid != cur.ID() {
				if p, err = rc.projectByID(pid); err != nil {
					return nil, "", err
				}
				if p == nil || p.ID() != pid {
					return nil, "", &pyerr.ValueError{Message: "Project not found or not accessible for this account."}
				}
			}
			if level == "write" && p.Store.Archived() {
				return nil, "", &pyerr.ValueError{Message: "Project " + p.Name() + " is archived; messaging agent sessions in an archived project is not allowed."}
			}
			return p, role, nil
		},
	}
}

// scheduleSessionBridge builds a single-project SessionBridge scoped strictly
// to the scheduled task's saving owner (t.Owner), re-checking live project
// permissions & archived status on every call when auth is enabled.
// Because schedule summaries, proposals, and transcripts are visible to all
// project readers, auth-mode scheduled tasks only access shared=true sessions
// (never leaking t.Owner's private sessions into project-wide schedule logs).
func (a *App) scheduleSessionBridge(p *project.Project, t schedules.Task, actor string) *assistantSessionBridge {
	if a == nil || a.Sessions == nil || p == nil {
		return nil
	}
	maxSend := t.MaxWrites
	if maxSend <= 0 || maxSend > assistantMsgMaxPerRun {
		maxSend = assistantMsgMaxPerRun
	}
	owner := strings.TrimSpace(t.Owner)
	return &assistantSessionBridge{
		app:           a,
		owner:         owner,
		actorLabel:    actor,
		hostHeader:    "",
		perRunMax:     maxSend,
		sharedOnly:    a.Auth() != nil,
		lockedProject: p.ID(),
		resolve: func(ctx context.Context, projectID, level string) (*project.Project, string, error) {
			pid := strings.TrimSpace(projectID)
			if pid != "" && pid != p.ID() {
				return nil, "", &pyerr.ValueError{Message: "Scheduled tasks can only access sessions in their own project."}
			}
			if level == "write" && p.Store.Archived() {
				return nil, "", &pyerr.ValueError{Message: "Project " + p.Name() + " is archived; scheduled tasks cannot message sessions in it."}
			}
			role := "admin"
			if a.Auth() != nil {
				if owner == "" {
					return nil, "", &pyerr.ValueError{Message: "Scheduled task has no authenticated owner."}
				}
				perm, err := a.Org.ProjectPermission(ctx, owner, p.ID())
				if err != nil {
					return nil, "", err
				}
				if perm == "" || !chat.RoleAllows(perm, level) {
					return nil, "", &pyerr.ValueError{Message: "Scheduled task owner " + owner + " no longer has " + level + " access to this project."}
				}
				role = perm
			}
			return p, role, nil
		},
	}
}

// canAccessSession enforces D-0174 + schedule transcript privacy:
// - local no-auth mode: allowed;
// - scheduled task in auth mode (sharedOnly=true): only shared=true sessions
//   (own shared sessions, or any teammate's shared session if role=="admin"),
//   so private sessions are never leaked into project-readable schedule logs;
// - interactive Assistant in auth mode: own sessions (private or shared), plus
//   teammates' shared=true sessions when caller has admin role.
// Private sessions of OTHER accounts are NEVER accessible.
func (b *assistantSessionBridge) canAccessSession(s *sessions.Session, role string) bool {
	if b.app.Auth() == nil {
		return true
	}
	owner, shared := b.app.Sessions.Owner(s)
	if b.sharedOnly && !shared {
		return false
	}
	if owner != "" && sameActor(owner, b.owner) {
		return true
	}
	return shared && role == "admin"
}

func (b *assistantSessionBridge) ownerKey() string {
	if b.owner != "" {
		return strings.ToLower(b.owner)
	}
	return "local"
}

func (b *assistantSessionBridge) ensureOwnerAllowed() error {
	if b.app.Auth() != nil && b.owner == "" {
		return &pyerr.ValueError{Message: "An authenticated account owner is required to access agent sessions."}
	}
	return nil
}

func (b *assistantSessionBridge) extraSecretTokens() []string {
	if tok := strings.TrimSpace(b.app.AgentToken()); tok != "" {
		return []string{tok}
	}
	return nil
}

func (b *assistantSessionBridge) redactForLLM(s string) string {
	if s == "" {
		return ""
	}
	redacted, _ := secretredact.Text(s, b.extraSecretTokens())
	return redacted
}

func (b *assistantSessionBridge) ListSessions(ctx context.Context, projectID string, includeStopped bool) (*pyjson.Object, error) {
	if err := b.ensureOwnerAllowed(); err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(projectID)
	if strings.EqualFold(trimmed, "all") || trimmed == "*" {
		if b.lockedProject != "" {
			return b.ListSessions(ctx, b.lockedProject, includeStopped)
		}
		now := clock.Now().UTC()
		out := []any{}
		type projCache struct {
			proj *project.Project
			role string
			ok   bool
		}
		seen := map[string]projCache{}
		for _, brief := range b.app.Sessions.Brief() {
			sid := pyjson.Str(brief.Value("id"))
			s, err := b.app.Sessions.Get(sid)
			if err != nil {
				continue
			}
			spid := strings.TrimSpace(b.app.Sessions.ProjectID(s))
			if spid == "" {
				continue
			}
			pc, cached := seen[spid]
			if !cached {
				p, role, rerr := b.resolve(ctx, spid, "read")
				pc = projCache{proj: p, role: role, ok: rerr == nil && p != nil}
				seen[spid] = pc
			}
			if !pc.ok || !b.canAccessSession(s, pc.role) {
				continue
			}
			if b.app.Sessions.NudgeExcluded(s) {
				continue
			}
			active := b.app.Sessions.IsActive(s)
			wakeable := b.app.sessionWakeable(sid)
			if !active && !wakeable && !includeStopped {
				continue
			}
			item := b.sessionSummaryObj(pc.proj.ID(), s, brief, active, wakeable, now)
			item.Set("project_name", pc.proj.Name())
			out = append(out, item)
		}
		return pyjson.NewObject(
			"scope", "all",
			"sessions", out,
			"total", int64(len(out)),
		), nil
	}
	p, role, err := b.resolve(ctx, trimmed, "read")
	if err != nil {
		return nil, err
	}
	now := clock.Now().UTC()
	out := []any{}
	for _, brief := range b.app.Sessions.Brief() {
		sid := pyjson.Str(brief.Value("id"))
		s, err := b.app.Sessions.Get(sid)
		if err != nil {
			continue
		}
		if b.app.Sessions.ProjectID(s) != p.ID() || !b.canAccessSession(s, role) {
			continue
		}
		if b.app.Sessions.NudgeExcluded(s) {
			continue
		}
		active := b.app.Sessions.IsActive(s)
		wakeable := b.app.sessionWakeable(sid)
		if !active && !wakeable && !includeStopped {
			continue
		}
		item := b.sessionSummaryObj(p.ID(), s, brief, active, wakeable, now)
		item.Set("project_name", p.Name())
		out = append(out, item)
	}
	return pyjson.NewObject(
		"project_id", p.ID(),
		"project_name", p.Name(),
		"sessions", out,
		"total", int64(len(out)),
	), nil
}

func (b *assistantSessionBridge) sessionSummaryObj(projectID string, s *sessions.Session, brief *pyjson.Object, active, wakeable bool, now time.Time) *pyjson.Object {
	status := strOrEmptyAny(brief.Value("status"))
	turnState := strOrEmptyAny(brief.Value("turn_state"))
	lastAt := strOrEmptyAny(brief.Value("last_activity_at"))
	owner, shared := b.app.Sessions.Owner(s)
	manuallyStopped := b.app.Sessions.IsManuallyStopped(s)
	resumable := b.app.Sessions.Resumable(s)
	standby := !active && !manuallyStopped && status != "errored"
	var subN, bgN int64
	if busy, ok := brief.Value("busy").(*pyjson.Object); ok && busy != nil {
		subN, bgN = int64Of(busy.Value("subagents")), int64Of(busy.Value("bg_tasks"))
	}
	stalled := false
	if (status == "running" || status == "starting") && subN == 0 && bgN == 0 && lastAt != "" {
		if ts, err := time.Parse(time.RFC3339Nano, lastAt); err == nil && now.Sub(ts) >= assistantSessionStallSpan {
			stalled = true
		}
	}
	return pyjson.NewObject(
		"id", s.ID, "session_id", s.ID, "project_id", projectID,
		"title", b.redactForLLM(strOrEmptyAny(brief.Value("title"))),
		"owner", owner, "shared", shared,
		"platform", strOrEmptyAny(brief.Value("platform")), "model", strOrEmptyAny(brief.Value("model")),
		"status", status, "turn_state", turnState, "active", active, "standby", standby,
		"wakeable", wakeable, "resumable", resumable,
		"manually_stopped", manuallyStopped, "nudge_excluded", manuallyStopped,
		"task_ref", strOrEmptyAny(brief.Value("task_ref")), "last_activity_at", lastAt,
		"subagents_running", subN, "bg_tasks_running", bgN, "stalled", stalled,
		"parent_session", strOrEmptyAny(brief.Value("parent_session")),
	)
}

func (b *assistantSessionBridge) ReadSessionStatus(ctx context.Context, projectID, sessionID string, tailItems int) (*pyjson.Object, error) {
	if err := b.ensureOwnerAllowed(); err != nil {
		return nil, err
	}
	target, err := b.app.Sessions.Get(sessionID)
	if err != nil {
		return nil, &pyerr.ValueError{Message: "Session not found: " + sessionID}
	}
	resolvedPID := strings.TrimSpace(projectID)
	if resolvedPID == "" {
		resolvedPID = strings.TrimSpace(b.app.Sessions.ProjectID(target))
	}
	p, role, err := b.resolve(ctx, resolvedPID, "read")
	if err != nil {
		return nil, err
	}
	if b.app.Sessions.ProjectID(target) != p.ID() {
		return nil, &pyerr.ValueError{Message: "Session " + sessionID + " does not belong to project " + p.Name() + "."}
	}
	if !b.canAccessSession(target, role) {
		return nil, &pyerr.ValueError{Message: "You cannot inspect a private session owned by another account."}
	}
	if tailItems <= 0 {
		tailItems = 6
	}
	if tailItems > 20 {
		tailItems = 20
	}
	var brief *pyjson.Object
	for _, item := range b.app.Sessions.Brief() {
		if pyjson.Str(item.Value("id")) == sessionID {
			brief = item
			break
		}
	}
	if brief == nil {
		brief = b.app.Sessions.Public(target, false)
	}
	now := clock.Now().UTC()
	summary := b.sessionSummaryObj(p.ID(), target, brief, b.app.Sessions.IsActive(target), b.app.sessionWakeable(sessionID), now)

	tail := []any{}
	pendingApprovals := int64(0)
	hasStatsPending := false
	var sessErr, transcriptErr string
	if tr, terr := b.app.Sessions.TranscriptPage(sessionID, sessions.TranscriptOptions{Tail: tailItems}); terr != nil {
		transcriptErr = truncate(b.redactForLLM(errText(terr)), 300)
	} else if tr != nil {
		sessErr = b.redactForLLM(strOrEmptyAny(tr.Value("error")))
		if stats, ok := tr.Value("stats").(*pyjson.Object); ok && stats != nil {
			if _, present := stats.Get("pending_permissions"); present {
				pendingApprovals = int64Of(stats.Value("pending_permissions"))
				hasStatsPending = true
			}
		}
		if items, ok := tr.Value("items").([]any); ok {
			for _, raw := range items {
				it, ok := raw.(*pyjson.Object)
				if !ok || it == nil {
					continue
				}
				typ := strOrEmptyAny(it.Value("type"))
				if !hasStatsPending && typ == "permission" && strOrEmptyAny(it.Value("status")) == "pending" {
					pendingApprovals++
				}
				compact := pyjson.NewObject("type", typ)
				if at := strOrEmptyAny(it.Value("at")); at != "" {
					compact.Set("at", at)
				}
				if st := strOrEmptyAny(it.Value("status")); st != "" {
					compact.Set("status", st)
				}
				if name := strOrEmptyAny(it.Value("name")); name != "" {
					compact.Set("name", name)
				}
				txt := strOrEmptyAny(it.Value("text"))
				if txt == "" {
					txt = strOrEmptyAny(it.Value("summary"))
				}
				if txt == "" {
					if tObj, ok := it.Value("task").(*pyjson.Object); ok && tObj != nil {
						txt = firstNonEmptyStr(strOrEmptyAny(tObj.Value("summary")), strOrEmptyAny(tObj.Value("last")), strOrEmptyAny(tObj.Value("description")))
					}
				}
				if txt != "" {
					compact.Set("text", truncate(b.redactForLLM(strings.TrimSpace(txt)), assistantTailTextMaxRunes))
				}
				tail = append(tail, compact)
			}
		}
	}
	summary.Set("pending_approvals", pendingApprovals)
	if sessErr != "" {
		summary.Set("error", truncate(sessErr, 300))
	}
	if transcriptErr != "" {
		summary.Set("transcript_error", transcriptErr)
	}
	summary.Set("recent_items", tail)
	return summary, nil
}

func firstNonEmptyStr(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func (b *assistantSessionBridge) SendSessionMessage(ctx context.Context, req chat.SessionMessageReq) (*pyjson.Object, error) {
	if err := b.ensureOwnerAllowed(); err != nil {
		return nil, err
	}
	targetID := strings.TrimSpace(req.SessionID)
	if targetID == "" {
		return nil, &pyerr.ValueError{Message: "session_id is required."}
	}
	target, err := b.app.Sessions.Get(targetID)
	if err != nil {
		return nil, &pyerr.ValueError{Message: "Target session not found: " + targetID}
	}
	resolvedPID := strings.TrimSpace(req.ProjectID)
	if resolvedPID == "" {
		resolvedPID = strings.TrimSpace(b.app.Sessions.ProjectID(target))
	}
	p, role, err := b.resolve(ctx, resolvedPID, "write")
	if err != nil {
		return nil, err
	}
	text := strings.TrimSpace(req.Body)
	if text == "" {
		return nil, &pyerr.ValueError{Message: "Message body is required."}
	}
	if utf8.RuneCountInString(text) > assistantMsgMaxRunes {
		return nil, &pyerr.ValueError{Message: fmt.Sprintf("Message body exceeds %d characters.", assistantMsgMaxRunes)}
	}
	if _, n := secretredact.Text(text, b.extraSecretTokens()); n > 0 {
		return nil, &pyerr.ValueError{Message: "The message looks like it contains a secret; send a reference (env:NAME) instead."}
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = "patrol"
	}
	switch kind {
	case "patrol", "message", "handoff", "fyi":
	default:
		return nil, &pyerr.ValueError{Message: "kind must be patrol, message, handoff, or fyi."}
	}

	var unitID any
	unitUID := strings.TrimSpace(req.UnitUID)
	if unitUID != "" {
		u, uerr := p.Store.GetUnit(ctx, unitUID)
		if uerr != nil {
			return nil, &pyerr.ValueError{Message: "Unit not found in project " + p.Name() + ": " + unitUID}
		}
		unitUID = pyjson.Str(u.Value("uid"))
		unitID = u.Value("id")
	}

	if b.app.Sessions.ProjectID(target) != p.ID() {
		return nil, &pyerr.ValueError{Message: "Target session does not belong to project " + p.Name() + "."}
	}
	if !b.canAccessSession(target, role) {
		return nil, &pyerr.ValueError{Message: "Cannot message another account's private session (admins may message shared sessions in the same project)."}
	}
	if b.app.Sessions.IsManuallyStopped(target) {
		return nil, &pyerr.ValueError{Message: "Target session was manually stopped or closed; it is excluded from assistant patrol and wake-ups."}
	}
	active := b.app.Sessions.IsActive(target)
	if !active {
		if !req.WakeStopped {
			return nil, &pyerr.ValueError{Message: "Target session is stopped; pass wake_stopped=true to resume it if needed."}
		}
		if !b.app.Sessions.Resumable(target) {
			return nil, &pyerr.ValueError{Message: "Target session is stopped and cannot be resumed."}
		}
	}

	targetTitle := strings.TrimSpace(strOrEmptyAny(b.app.Sessions.MetaValue(target, "title")))
	if req.DryRun {
		return pyjson.NewObject(
			"valid", true,
			"target_session", targetID,
			"target_title", targetTitle,
			"project_id", p.ID(),
			"kind", kind,
			"unit", unitUID,
			"will_resume", !active,
		), nil
	}

	// Atomically reserve per-run slot and global rate-limit slot; roll both back
	// if delivery fails so transient errors never burn quota or leak slots.
	b.mu.Lock()
	if b.perRunMax > 0 && b.sentInRun >= b.perRunMax {
		b.mu.Unlock()
		return nil, &pyerr.ValueError{Message: fmt.Sprintf("Per-turn agent message cap reached (%d). Summarize your patrol and stop.", b.perRunMax)}
	}
	b.sentInRun++
	b.mu.Unlock()
	releaseRunSlot := func() {
		b.mu.Lock()
		if b.sentInRun > 0 {
			b.sentInRun--
		}
		b.mu.Unlock()
	}

	rollbackLimiter, lerr := b.app.assistantMsgLimiter().reserve(b.ownerKey(), targetID, clock.Now().UTC())
	if lerr != nil {
		releaseRunSlot()
		return nil, lerr
	}

	envelope := formatAssistantEnvelope(b.actorLabel, b.owner, kind, unitUID, text)
	// Always execute delivery/resume under the authorized caller (b.owner) when
	// present so an admin messaging a teammate's shared session NEVER impersonates
	// the teammate's Linux account, model account, or credentials.
	callerActor := b.owner
	if callerActor == "" {
		callerActor, _ = b.app.Sessions.Owner(target)
	}
	deliverCtx := b.app.inboxSessionCtx(ctx, p, callerActor, b.hostHeader)
	h := deliverCtx.sessionHooks()

	how, status := "", "sent"
	if active {
		res, derr := b.app.Sessions.Steer(h, targetID, envelope, nil)
		if derr != nil {
			rollbackLimiter()
			releaseRunSlot()
			return nil, &pyerr.ValueError{Message: "Failed to deliver message to session " + targetID + ": " + errText(derr)}
		}
		how = "steer"
		if st, _ := res.Value("steer").(*pyjson.Object); st != nil && pyjson.Str(st.Value("status")) == "queued" {
			status = "queued"
		}
	} else {
		if _, derr := b.app.Sessions.ContinueSession(h, targetID, envelope, sessions.ContinueOptions{Resume: true, Actor: callerActor}); derr != nil {
			rollbackLimiter()
			releaseRunSlot()
			return nil, &pyerr.ValueError{Message: "Failed to resume and deliver message to session " + targetID + ": " + errText(derr)}
		}
		how = "continue"
		status = "resumed"
	}

	detail := pyjson.NewObject(
		"session_id", targetID,
		"session_title", targetTitle,
		"kind", kind,
		"unit", unitUID,
		"how", how,
		"status", status,
		"excerpt", truncate(text, 200),
	)
	_ = p.Store.LogActivity(ctx, b.actorLabel, "assistant.session.message", unitID, detail)

	out := pyjson.NewObject(
		"ok", true,
		"session_id", targetID,
		"session_title", targetTitle,
		"project_id", p.ID(),
		"kind", kind,
		"how", how,
		"status", status,
		"excerpt", truncate(text, 160),
	)
	if unitUID != "" {
		out.Set("unit", unitUID)
	}
	return out, nil
}

func cleanHeaderField(s string) string {
	s = singleLineText(s)
	s = strings.ReplaceAll(s, "]", "")
	s = strings.ReplaceAll(s, "[", "")
	return strings.TrimSpace(s)
}

func formatAssistantEnvelope(actorLabel, owner, kind, unitUID, body string) string {
	safeActor := cleanHeaderField(actorLabel)
	safeKind := cleanHeaderField(kind)
	safeUnit := cleanHeaderField(unitUID)
	header := fmt.Sprintf("[ARK ASSISTANT MESSAGE | from %s | kind=%s", safeActor, safeKind)
	if safeUnit != "" {
		header += " | unit=" + safeUnit
	}
	header += "]"
	onBehalf := "the project user"
	if safeOwner := cleanHeaderField(owner); safeOwner != "" {
		onBehalf = safeOwner
	}
	var b strings.Builder
	b.WriteString(header + "\n")
	b.WriteString(fmt.Sprintf("(Sent by the ARK Studio Assistant on behalf of %s.)\n\n", onBehalf))
	b.WriteString(body + "\n\n")
	b.WriteString("Handle this check-in or instruction and record durable updates in ARK. Do not loop messages back to the Assistant.")
	return b.String()
}

// scheduleSessionTools exposes the same 3 Agent Session patrol/messaging tools
// to Scheduled Assistant tasks. In suggest mode (dry run), message_agent_session
// is vetted via Check (DryRun: true) and recorded as a proposal rather than sent.
func scheduleSessionTools(ctx context.Context, a *App, p *project.Project, t schedules.Task, actor string) []chat.ExtraTool {
	bridge := a.scheduleSessionBridge(p, t, actor)
	if bridge == nil {
		return nil
	}
	specs := map[string]*pyjson.Object{}
	for _, raw := range chat.SessionToolSpecs(false) {
		o, _ := raw.(*pyjson.Object)
		if o == nil {
			continue
		}
		fn, _ := o.Value("function").(*pyjson.Object)
		if fn != nil {
			specs[pyjson.Str(fn.Value("name"))] = o
		}
	}
	parseReq := func(args *pyjson.Object, dryRun bool) chat.SessionMessageReq {
		return chat.SessionMessageReq{
			ProjectID:   p.ID(),
			SessionID:   strings.TrimSpace(strOrEmptyAny(args.Value("session_id"))),
			Body:        strings.TrimSpace(strOrEmptyAny(args.Value("body"))),
			Kind:        strings.TrimSpace(strOrEmptyAny(args.Value("kind"))),
			UnitUID:     strings.TrimSpace(strOrEmptyAny(args.Value("unit"))),
			WakeStopped: pyjson.Truthy(args.Value("wake_stopped")),
			DryRun:      dryRun,
		}
	}
	return []chat.ExtraTool{
		{
			Name: "list_agent_sessions",
			Spec: specs["list_agent_sessions"],
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				return bridge.ListSessions(ctx, p.ID(), pyjson.Truthy(args.Value("include_stopped")))
			},
		},
		{
			Name: "get_agent_session_status",
			Spec: specs["get_agent_session_status"],
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				sid := strings.TrimSpace(strOrEmptyAny(args.Value("session_id")))
				n := int(int64Of(args.Value("tail_items")))
				return bridge.ReadSessionStatus(ctx, p.ID(), sid, n)
			},
		},
		{
			Name:  "message_agent_session",
			Spec:  specs["message_agent_session"],
			Write: true,
			Check: func(args *pyjson.Object) *pyjson.Object {
				out, err := bridge.SendSessionMessage(ctx, parseReq(args, true))
				if err != nil {
					return pyjson.NewObject("error", err.Error())
				}
				return out
			},
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				return bridge.SendSessionMessage(ctx, parseReq(args, false))
			},
		},
	}
}
