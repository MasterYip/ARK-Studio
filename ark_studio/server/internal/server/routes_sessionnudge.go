// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Session nudges (Go only, T-0053): wiring of internal/sessionnudge.  A
// session ARK launched that is idle gets one input turn listing people's
// replies in ARK since its last look.  People's replies always reach the
// sessions ARK launched (T-0109); settings.sessions.nudge_idle is accepted
// from older clients and dropped (D-0055).

import (
	"context"
	"strings"
	"time"

	"arkstudio/go/internal/agentwatch"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/gpu"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessionnudge"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

// nudgeCursorKey: session meta key with the nudger's feed cursor
// {epoch, after}, so a server restart does not drop updates held back
// while a turn ran.
const nudgeCursorKey = "nudge_cursor"

// seedSessionNudgeCursor initializes a newly launched session's home-project
// nudge cursor at the current activity head so even a very short one-shot run
// that finishes before the first nudger tick never skips subsequent send-backs
// (T-0894).
func (a *App) seedSessionNudgeCursor(ctx context.Context, s *sessions.Session) {
	if a == nil || a.Sessions == nil || s == nil {
		return
	}
	if a.Sessions.MetaValue(s, nudgeCursorKey) != nil {
		return
	}
	pid := a.Sessions.ProjectID(s)
	if pid == "" {
		return
	}
	p := a.nudgeProject(ctx, pid)
	if p == nil {
		return
	}
	epoch, top, err := p.Store.ActivityHead(ctx)
	if err != nil || epoch == "" {
		return
	}
	a.saveNudgeProjectCursor(s.ID, pid, epoch, top)
}

// startProjectSession launches a session and seeds its initial home-project
// nudge cursor so short runs never miss subsequent send-backs (T-0894).
func (c *reqCtx) startProjectSession(h *sessions.Hooks, body *pyjson.Object) (*sessions.Session, error) {
	s, err := c.app.Sessions.Start(h, body, c.hostBaseURL(), c.actor())
	if err != nil {
		return nil, err
	}
	c.app.seedSessionNudgeCursor(c.ctx, s)
	return s, nil
}

func (a *App) nudgeProject(ctx context.Context, id string) *project.Project {
	c := &reqCtx{app: a, ctx: ctx}
	p, err := c.projectByID(id)
	if err != nil {
		return nil
	}
	return p
}

// NudgeDeps connects the nudger to this app.
func (a *App) NudgeDeps() sessionnudge.Deps {
	return sessionnudge.Deps{
		Sessions: func() []sessionnudge.Session {
			var out []sessionnudge.Session
			for _, s := range a.Sessions.All() {
				_, status := a.Sessions.MetaSnapshot(s)
				if a.Sessions.NudgeExcluded(s) {
					continue // ended or closed by a person: ARK leaves it alone
				}
				if a.projectArchivedID(context.Background(), a.Sessions.ProjectID(s)) {
					continue // an archived project's sessions stay asleep (routes_projectarchive.go)
				}
				stopped := false
				switch status {
				case "idle", "running":
				case "stopped", "errored": // finished or errored runs that are natively resumable (no time window cap, D-0759 / T-0894)
					stopped = a.Sessions.Resumable(s)
					if !stopped {
						continue
					}
				default:
					continue
				}
				owner, _ := a.Sessions.Owner(s)
				watching := false // a watcher the session started itself (before ARK_WAKE=ark)
				for _, id := range a.Sessions.AgentTokenIDs(s) {
					watching = watching || a.tokenLongPolling(id)
				}
				out = append(out, sessionnudge.Session{
					ID:            s.ID,
					ProjectID:     a.Sessions.ProjectID(s),
					ExtraProjects: a.sessionExtraNudgeProjects(context.Background(), s, owner),
					User:          owner,
					Idle:          status == "idle",
					Accepts:       true,
					LiveSteer:     status == "running" && a.Sessions.CanLiveSteer(s),
					Stopped:       stopped,
					Watching:      watching,
				})
			}
			return out
		},
		ProjectName: func(id string) string {
			if p := a.nudgeProject(context.Background(), id); p != nil {
				return pyjson.Str(orDefault(p.Manifest.Get("name"), ""))
			}
			return ""
		},
		Top: func(ctx context.Context, id string) (string, int64, error) {
			p := a.nudgeProject(ctx, id)
			if p == nil {
				return "", 0, context.Canceled
			}
			return p.Store.ActivityHead(ctx)
		},
		Since: func(ctx context.Context, s sessionnudge.Session, after int64) (sessionnudge.Batch, error) {
			return a.nudgeSinceProject(ctx, s, s.ProjectID, after)
		},
		SinceProject: func(ctx context.Context, s sessionnudge.Session, projectID string, after int64) (sessionnudge.Batch, error) {
			return a.nudgeSinceProject(ctx, s, projectID, after)
		},
		Background: func(s sessionnudge.Session) ([]sessionnudge.Notice, func()) {
			ss, err := a.Sessions.Get(s.ID)
			if err != nil {
				return nil, nil
			}
			done := a.Sessions.RestingBackgroundDone(ss, bgNoticeGrace)
			if len(done) == 0 {
				return nil, nil
			}
			notices := make([]sessionnudge.Notice, len(done))
			ids := make([]string, len(done))
			for i, d := range done {
				notices[i], ids[i] = sessionnudge.Notice{Line: d.Line(), Tail: d.Tail}, d.ID
			}
			return notices, func() { a.Sessions.MarkBackgroundTold(ss, ids) }
		},
		Load: func(id string) (string, int64, bool) {
			return a.loadNudgeProjectCursor(id, "")
		},
		Save: func(id, epoch string, after int64) {
			a.saveNudgeProjectCursor(id, "", epoch, after)
		},
		LoadProject: func(id, projectID string) (string, int64, bool) {
			return a.loadNudgeProjectCursor(id, projectID)
		},
		SaveProject: func(id, projectID, epoch string, after int64) {
			a.saveNudgeProjectCursor(id, projectID, epoch, after)
		},
		Send: func(s sessionnudge.Session, text string) error {
			if s.Stopped {
				// The owner's agent settings and session project (so hooks like
				// CoreRules / CoreRulesVersion resolve the session's own project,
				// not the server's default).
				var hooks *sessions.Hooks
				if ss, err := a.Sessions.Get(s.ID); err == nil && ss != nil {
					hooks = a.sessionTurnHooks(ss)
				} else {
					hooks = (&reqCtx{app: a, ctx: context.Background(), user: s.User}).sessionHooks()
				}
				_, err := a.Sessions.ContinueSession(hooks, s.ID, text,
					sessions.ContinueOptions{Resume: true, Actor: s.User})
				return err
			}
			_, err := a.Sessions.SendInjection(nil, s.ID, text) // waits while a person's steer is pending (T-0733)
			if err != nil && strings.Contains(err.Error(), "does not accept") {
				return nil // a one-shot session: nothing to wake, move on
			}
			return err
		},
	}
}

// nudgeSinceProject reads updates in projectID after cursor `after` for session s.
// For cross-project polls (projectID != s.ProjectID), archive status and real-time
// read permissions are re-checked and only audience=="session" items are kept.
func (a *App) nudgeSinceProject(ctx context.Context, s sessionnudge.Session, projectID string, after int64) (sessionnudge.Batch, error) {
	if projectID == "" {
		projectID = s.ProjectID
	}
	crossProject := projectID != "" && s.ProjectID != "" && projectID != s.ProjectID
	if crossProject {
		if a.projectArchivedID(ctx, projectID) || !a.userCanReadProject(ctx, s.User, projectID) {
			return sessionnudge.Batch{}, context.Canceled
		}
	}
	p := a.nudgeProject(ctx, projectID)
	if p == nil {
		return sessionnudge.Batch{}, context.Canceled
	}
	batch, err := p.Store.UpdatesSince(ctx, after, 200)
	if err != nil {
		return sessionnudge.Batch{}, err
	}
	// Only what is meant for this session (agentwatch routing): answers on
	// units it wrote or is bound to; in multi-session projects (and always
	// on cross-project polls) never broadcast unowned/dead-owner items.
	v := agentwatch.Viewer{
		User:                  s.User,
		AnyAgent:              a.Auth() == nil || s.User == "",
		Mine:                  true,
		Session:               s.ID,
		Self:                  store.Writer{Session: s.ID},
		SessionAlive:          a.sessionWakeable,
		TaskSessions:          func(uid string) []string { return a.taskBoundSessions(projectID, s.User, uid) },
		MultiSession:          crossProject || a.projectHasMultiSessions(projectID, s.User),
		CanMentionSession:     func(author, sid string) bool { return a.canUserSeeSession(ctx, projectID, author, sid) },
		IsExternalAgentHandle: a.externalAgentHandleMatcher(ctx, p, batch.Rows),
		ForYou:                true,
	}
	items := agentwatch.Items(batch.Rows, v, nil)
	if crossProject && len(items) > 0 {
		filtered := items[:0]
		for _, it := range items {
			if pyjson.Str(it.Value("audience")) == agentwatch.AudienceSession {
				filtered = append(filtered, it)
			}
		}
		items = filtered
	}
	a.addGPULogTails(items)
	if err := withAttachments(ctx, p.Store, items); err != nil { // projectmedia.go (D-0062)
		return sessionnudge.Batch{}, err
	}
	return sessionnudge.Batch{Items: items, Epoch: batch.Epoch, Top: batch.Top, More: batch.More}, nil
}

// bgNoticeGrace: a background task that finished while its session rests
// is reported only when the CLI did not take it up itself by then.
var bgNoticeGrace = 15 * time.Second

// addGPULogTails adds the stored log tail (the last lines of a failed job)
// to gpu_job_done and queue_job_event items, for the message to the session.
func (a *App) addGPULogTails(items []*pyjson.Object) {
	var q *gpu.Queue
	for _, it := range items {
		kind := pyjson.Str(it.Value("kind"))
		if kind != agentwatch.KindGPUJobDone && kind != agentwatch.KindQueueJobEvent {
			continue
		}
		if q == nil {
			if q = a.gpu().QueueIfStarted(); q == nil {
				return
			}
		}
		job, _ := it.Value("job").(*pyjson.Object)
		if job == nil {
			continue
		}
		if full, err := q.Get(pyjson.Str(job.Value("job"))); err == nil {
			if tail := strOrEmptyAny(full.Value("log_tail")); tail != "" {
				it.Set("log_tail", tail)
			}
		}
	}
}

// StartSessionNudge runs the nudger every `every` until ctx ends.
func (a *App) StartSessionNudge(ctx context.Context, every time.Duration) {
	if a.Sessions == nil {
		return
	}
	n := &sessionnudge.Nudger{D: a.NudgeDeps()}
	go n.Run(ctx, every)
}
