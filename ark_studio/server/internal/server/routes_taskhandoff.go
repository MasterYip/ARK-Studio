// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Task hand-off (Go only, 2026-11-29): "Run with agent" on a task can hand
// it to one of the person's existing sessions instead of starting a new one.
//
//	GET  /api/task-handoff?unit=<uid>       the person's sessions for the task, best first
//	POST /api/task-handoff {unit, session}  send the task into that session
//
// The sessions are the Inbox's (inbox_deliver.go): the person's own, not
// closed, running or active within inboxSessionRecent.  Best first: a
// session working on the task, then one on the task's line (branch tag),
// then running ones, then the most recent.  Sending goes through
// feedSession (steer a running session, continue a resting one, the text
// only) and its guards (write access, no task read token, the person's
// Linux account).  The hand-off is recorded on the task (activity
// task.handoff) and in the audit log.

import (
	"sort"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
)

const taskHandoffPath = "/api/task-handoff"

var taskHandoffGoOnly = []PortedRoute{{"goonly:exact:" + taskHandoffPath, "GET,HEAD,POST"}}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, taskHandoffGoOnly...) }

// taskHandoffGuard: a signed-in person (no agent or read tokens, no
// read-only phone) with write access to the current project.
func (c *reqCtx) taskHandoffGuard() (*project.Project, string, error) {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" {
		return nil, "", apiErr(403, "Only people signed in to ARK can hand tasks to sessions.", "HANDOFF_HUMAN_ONLY")
	}
	if c.mobileSession != nil && c.mobileSession.Permission == "read_only" {
		return nil, "", apiErr(403, "A read-only device cannot hand tasks to sessions.", "MOBILE_SCOPE")
	}
	user := c.actor()
	if user == "" {
		return nil, "", apiErr(401, "Sign in with an ARK account to continue.", "AUTH_REQUIRED")
	}
	p, err := c.require("write")
	if err != nil {
		return nil, "", err
	}
	if c.app.Sessions == nil {
		return nil, "", apiErr(503, "Agent sessions are not available on this server.", "SESSIONS_UNAVAILABLE")
	}
	return p, user, nil
}

// taskHandoffSessions are the person's sessions of p ranked for the task.
func (c *reqCtx) taskHandoffSessions(p *project.Project, user, uid string, unit *pyjson.Object) []any {
	lines := map[string]bool{}
	var tags []string
	switch v := unit.Value("tags").(type) {
	case []any:
		for _, t := range v {
			tags = append(tags, pyjson.Str(t))
		}
	case []string:
		tags = v
	}
	for _, t := range tags {
		if strings.HasPrefix(t, "branch:") {
			lines[t] = true
		}
	}
	list := c.app.inboxSessionsFor(c.ctx, user, p.ID())
	score := func(s inboxSession) (int, string) {
		for _, u := range s.Units {
			if strings.EqualFold(u, uid) {
				return 3, "task"
			}
		}
		for _, l := range s.Lines {
			if lines[l] {
				return 2, "line"
			}
		}
		if s.Active {
			return 1, ""
		}
		return 0, ""
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, _ := score(list[i])
		b, _ := score(list[j])
		if a != b {
			return a > b
		}
		return list[i].LastActivity.After(list[j].LastActivity)
	})
	out := []any{}
	for i, s := range list {
		_, why := score(s)
		o := s.public(p.ID()).Set("match", why).Set("suggested", i == 0)
		out = append(out, o)
	}
	return out
}

// taskHandoffText is what the session receives.
func taskHandoffText(p *project.Project, uid, title, host string) string {
	name := p.ID()
	if s, err := p.Summary(); err == nil {
		if n := pyjson.Str(s.Value("name")); n != "" {
			name = n
		}
	}
	link := webRoute("unit", uid)
	if host != "" {
		link = "http://" + host + "/" + link
	}
	text := "Task from ARK: " + uid + " " + singleLineText(title) + "\n" +
		"Project: " + name + " (" + p.ID() + "). Link: " + link + "\n\n" +
		"Please work on " + uid + " now: read it in ARK (body, links and comments), do the work, " +
		"and record progress and results on " + uid + "."
	text, _ = secretredact.Text(text, nil)
	return text
}

func (c *reqCtx) taskHandoff() error {
	p, user, err := c.taskHandoffGuard()
	if err != nil {
		return err
	}
	ref := pytext.Strip(c.query.First("unit", ""))
	if c.r.Method == "POST" {
		ref = pytext.Strip(pyjson.Str(orDefault(c.body.Value("unit"), "")))
	}
	if ref == "" {
		return apiErr(400, "unit is required", "HANDOFF_INVALID")
	}
	unit, err := p.Store.GetUnit(c.ctx, ref)
	if err != nil {
		return apiErr(404, "No such node in this project.", "UNIT_NOT_FOUND")
	}
	uid, title := pyjson.Str(unit.Value("uid")), pyjson.Str(unit.Value("title"))
	if c.r.Method != "POST" {
		c.ok(pyjson.NewObject("unit", uid, "sessions", c.taskHandoffSessions(p, user, uid, unit)))
		return nil
	}
	id := pytext.Strip(pyjson.Str(orDefault(c.body.Value("session"), "")))
	if !sessions.IDRe.MatchString(id) {
		return apiErr(400, "session must be a session id", "HANDOFF_INVALID")
	}
	sess, ok := c.app.inboxFindSessionForHandoff(c.ctx, user, p.ID(), id)
	if !ok {
		return apiErr(404, "That session is not one of your open sessions in this project.", "HANDOFF_SESSION_INVALID")
	}
	out := pyjson.NewObject("at", clock.UTCNow(), "uid", uid, "session", id, "session_title", sess.Title, "platform", sess.Platform)
	c.app.feedSession(c.ctx, p, user, c.r.Host, id, taskHandoffText(p, uid, title, c.r.Host), out)
	status := pyjson.Str(out.Value("status"))
	if status == "failed" {
		return apiErr(409, "The session did not take the task: "+pyjson.Str(out.Value("error")), "HANDOFF_FAILED")
	}
	// The session works on the task now: it is filed under the task's lines.
	if s, err := c.app.Sessions.Get(id); err == nil {
		linked, _ := c.app.Sessions.MetaValue(s, "linked_units").([]any)
		have := false
		for _, u := range linked {
			have = have || pyjson.Str(u) == uid
		}
		if !have && pyjson.Str(c.app.Sessions.MetaValue(s, "task_ref")) != uid {
			c.app.Sessions.SetMeta(s, "linked_units", append(linked, uid))
		}
	}
	detail := pyjson.NewObject("session", id, "session_title", sess.Title, "platform", sess.Platform,
		"how", out.Value("how"), "status", status)
	if unitID, _, _, err := p.Store.UnitBrief(c.ctx, uid); err == nil {
		_ = p.Store.LogActivity(c.ctx, "human:"+user, "task.handoff", unitID, detail)
	}
	if c.app.Org != nil {
		if userID, err := c.app.Org.UserIDFor(c.ctx, user); err == nil && userID != "" {
			_ = c.app.Org.Log(c.ctx, userID, "task.handoff", p.ID(), detail.Copy().Set("uid", uid))
		}
	}
	c.ok(pyjson.NewObject("handoff", out))
	return nil
}
