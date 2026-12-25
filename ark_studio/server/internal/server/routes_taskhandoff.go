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
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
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

type handoffRankInput struct {
	uid            string
	tags           []string
	query          string
	includeStopped bool
}

func unitTagsOf(unit *pyjson.Object) []string {
	if unit == nil {
		return nil
	}
	var tags []string
	switch v := unit.Value("tags").(type) {
	case []any:
		for _, t := range v {
			if s := pytext.Strip(pyjson.Str(t)); s != "" {
				tags = append(tags, s)
			}
		}
	case []string:
		for _, t := range v {
			if s := pytext.Strip(t); s != "" {
				tags = append(tags, s)
			}
		}
	}
	return tags
}

func (c *reqCtx) handoffCandidateSessions(p *project.Project, user string, includeStopped bool) []inboxSession {
	list := c.app.inboxSessionsFor(c.ctx, user, p.ID())
	if !includeStopped || len(list) >= inboxSessionMax {
		return list
	}
	seen := make(map[string]bool, len(list))
	for _, s := range list {
		seen[s.ID] = true
	}
	added := 0
	for _, cand := range c.app.Sessions.Candidates(p.ID()) {
		if seen[cand.ID] || !c.app.inboxOwnSession(cand.Owner, user) {
			continue
		}
		if s, err := c.app.Sessions.Get(cand.ID); err != nil || c.app.Sessions.IsClosed(s) {
			continue
		}
		list = append(list, inboxSession{Candidate: cand})
		seen[cand.ID] = true
		added++
		if len(list) >= inboxSessionMax {
			break
		}
	}
	if added > 0 {
		var lines map[string][]string
		if p.Store.DB.Read(c.ctx, func(q sqlitedb.Querier) error {
			var err error
			lines, err = store.BranchLines(c.ctx, q)
			return err
		}) == nil {
			for i := len(list) - added; i < len(list); i++ {
				lineSeen := map[string]bool{}
				for _, uid := range list[i].Units {
					for _, l := range lines[uid] {
						if !lineSeen[l] {
							lineSeen[l] = true
							list[i].Lines = append(list[i].Lines, "branch:"+l)
						}
					}
				}
			}
		}
	}
	return list
}

// taskHandoffSessions are the person's sessions of p ranked for the unit or query.
func (c *reqCtx) taskHandoffSessions(p *project.Project, user string, in handoffRankInput) []any {
	lines := map[string]bool{}
	for _, t := range in.tags {
		if strings.HasPrefix(t, "branch:") {
			lines[t] = true
		}
	}
	qLower := strings.ToLower(strings.TrimSpace(in.query))
	list := c.handoffCandidateSessions(p, user, in.includeStopped)
	score := func(s inboxSession) (int, string) {
		if in.uid != "" {
			for _, u := range s.Units {
				if strings.EqualFold(u, in.uid) {
					return 4, "task"
				}
			}
		}
		for _, l := range s.Lines {
			if lines[l] {
				return 3, "line"
			}
		}
		if qLower != "" {
			if strings.Contains(strings.ToLower(s.Title), qLower) || strings.Contains(strings.ToLower(s.TaskRef), qLower) {
				return 2, "query"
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
		o := s.public(p.ID()).Set("match", why).Set("suggested", i == 0).Set("resumable", s.Closed || !s.Active)
		out = append(out, o)
	}
	return out
}

func (c *reqCtx) handoffDefaultLaunch(p *project.Project, user string) *pyjson.Object {
	provs := c.app.inboxProviders()
	canLaunch := c.app.inboxCanLaunch(c.ctx, user, p.ID(), provs)
	provAny := make([]any, 0, len(provs))
	for _, pr := range provs {
		provAny = append(provAny, pr)
	}
	return pyjson.NewObject("can_launch", canLaunch, "provider", inboxPickProvider("", provs), "providers", provAny)
}

// taskHandoffText is what the session receives.
func taskHandoffText(p *project.Project, unitType, uid, title, note, host string) string {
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
	prefix := "Node from ARK: "
	switch strings.ToLower(strings.TrimSpace(unitType)) {
	case "", "task":
		prefix = "Task from ARK: "
	case "idea":
		prefix = "New idea from ARK: "
	case "question":
		prefix = "Question from ARK: "
	}
	text := prefix + uid + " " + singleLineText(title) + "\n" +
		"Project: " + name + " (" + p.ID() + "). Link: " + link + "\n\n" +
		"Please work on " + uid + " now: read it in ARK (body, links and comments), do the work, " +
		"and record progress and results on " + uid + "."
	if n := strings.TrimSpace(note); n != "" {
		text += "\n\nAdditional note: " + n
	}
	text, _ = secretredact.Text(text, nil)
	return text
}

func parseHandoffCreatePayload(raw *pyjson.Object) (*pyjson.Object, error) {
	title := pytext.Strip(pyjson.Str(orDefault(raw.Value("title"), "")))
	if title == "" {
		return nil, apiErr(400, "create.title is required", "HANDOFF_INVALID")
	}
	unitType := pytext.Strip(pyjson.Str(orDefault(raw.Value("type"), "")))
	if unitType == "" {
		unitType = "idea"
	}
	status := pytext.Strip(pyjson.Str(orDefault(raw.Value("status"), "")))
	if status == "" {
		status = "open"
	}
	importance := pytext.Strip(pyjson.Str(orDefault(raw.Value("importance"), "")))
	if importance == "" {
		importance = "p2"
	}
	payload := pyjson.NewObject("type", unitType, "title", title, "status", status, "importance", importance)
	for _, k := range []string{"body", "tags", "start_at", "end_at"} {
		if raw.Has(k) {
			payload.Set(k, raw.Value(k))
		}
	}
	return payload, nil
}

func parseHandoffMode(raw any) (sessions.SteerOptions, error) {
	mode := strings.ToLower(pytext.Strip(pyjson.Str(orDefault(raw, ""))))
	switch mode {
	case "", "auto":
		return sessions.SteerOptions{User: true}, nil
	case "queue":
		return sessions.SteerOptions{User: true, Queue: true}, nil
	case "now":
		return sessions.SteerOptions{User: true, Now: true}, nil
	default:
		return sessions.SteerOptions{}, apiErr(400, "mode must be auto, queue, or now", "HANDOFF_INVALID")
	}
}

func (c *reqCtx) taskHandoff() error {
	p, user, err := c.taskHandoffGuard()
	if err != nil {
		return err
	}
	if c.r.Method != "POST" {
		ref := pytext.Strip(c.query.First("unit", ""))
		in := handoffRankInput{
			query:          pytext.Strip(c.query.First("q", "")),
			includeStopped: c.query.First("include_stopped", "") == "1" || strings.EqualFold(c.query.First("include_stopped", ""), "true"),
		}
		if rawTags := pytext.Strip(c.query.First("tags", "")); rawTags != "" {
			for _, part := range strings.Split(rawTags, ",") {
				if tag := pytext.Strip(part); tag != "" {
					in.tags = append(in.tags, tag)
				}
			}
		}
		if ref != "" {
			unit, err := p.Store.GetUnit(c.ctx, ref)
			if err != nil {
				return apiErr(404, "No such node in this project.", "UNIT_NOT_FOUND")
			}
			in.uid = pyjson.Str(unit.Value("uid"))
			in.tags = append(unitTagsOf(unit), in.tags...)
		}
		c.ok(pyjson.NewObject("unit", in.uid, "sessions", c.taskHandoffSessions(p, user, in),
			"default_launch", c.handoffDefaultLaunch(p, user)))
		return nil
	}

	ref := pytext.Strip(pyjson.Str(orDefault(c.body.Value("unit"), "")))
	createRaw, hasCreate := c.body.Value("create").(*pyjson.Object)
	if ref == "" && !hasCreate {
		return apiErr(400, "unit or create is required", "HANDOFF_INVALID")
	}
	steerOpts, err := parseHandoffMode(c.body.Value("mode"))
	if err != nil {
		return err
	}
	note := pytext.Strip(pyjson.Str(orDefault(c.body.Value("note"), "")))

	var unit *pyjson.Object
	var createPayload *pyjson.Object
	if ref != "" {
		unit, err = p.Store.GetUnit(c.ctx, ref)
		if err != nil {
			return apiErr(404, "No such node in this project.", "UNIT_NOT_FOUND")
		}
	} else {
		if err := c.requireCap(org.CapEditGraph); err != nil {
			return err
		}
		createPayload, err = parseHandoffCreatePayload(createRaw)
		if err != nil {
			return err
		}
	}

	id := pytext.Strip(pyjson.Str(orDefault(c.body.Value("session"), "")))
	if !sessions.IDRe.MatchString(id) {
		return apiErr(400, "session must be a session id", "HANDOFF_INVALID")
	}
	sess, ok := c.app.inboxFindSessionForHandoff(c.ctx, user, p.ID(), id)
	if !ok {
		return apiErr(404, "That session is not one of your open sessions in this project.", "HANDOFF_SESSION_INVALID")
	}

	created := false
	if unit == nil {
		if err := c.app.inboxSessionCtx(c.ctx, p, user, c.r.Host).guardSessionFeed(id); err != nil {
			return apiErr(409, "The session did not take the task: "+errText(err), "HANDOFF_FAILED")
		}
		unit, err = p.Store.CreateUnit(c.ctx, createPayload, c.writer, c.who(p))
		if err != nil {
			return err
		}
		invalidateBoardCache()
		c.app.onUnitNeedsReview(p, unit, c.actor())
		created = true
	}

	uid := pyjson.Str(unit.Value("uid"))
	title := pyjson.Str(unit.Value("title"))
	unitType := pyjson.Str(unit.Value("type"))
	out := pyjson.NewObject("at", clock.UTCNow(), "uid", uid, "session", id, "session_title", sess.Title, "platform", sess.Platform)
	c.app.feedSessionWithOptions(c.ctx, p, user, c.r.Host, id, taskHandoffText(p, unitType, uid, title, note, c.r.Host), steerOpts, out)
	status := pyjson.Str(out.Value("status"))
	if status == "failed" {
		return apiErr(409, "The session did not take the task: "+pyjson.Str(out.Value("error")), "HANDOFF_FAILED")
	}
	// The session works on the unit now: it is filed under the unit's lines.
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
	reply := pyjson.NewObject("handoff", out)
	if created {
		reply.Set("unit", unit)
	}
	c.ok(reply)
	return nil
}
