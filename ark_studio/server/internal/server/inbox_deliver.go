// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Inbox delivery (2026-11-29): a filed Inbox item goes straight to an agent
// session.  The triage proposes one of the person's sessions in the target
// project (or a new session, or none); on accept, by hand or automatically,
// the unit is created and its summary is sent into that session: queued or
// written to a running session (steer), a new turn for a resting or
// finished one (continue, text only: provider and access stay as they are).
//
// Rules:
//   - candidates are the person's own sessions of the project (in account
//     mode never someone else's, even for a project admin), not closed,
//     running or active within inboxSessionRecent;
//   - feeding a session goes through guardSessionFeed (write access, no
//     task read token, the person's Linux account: D-0043), starting one
//     through requireSessionLaunch;
//   - automatic filing never starts a new session (D-0049 pending): a "new
//     session" proposal is filed without a delivery;
//   - only the chosen session gets the item: when it cannot take it, the
//     item still is filed and the failure is kept on the item; an ARK
//     message goes out only to an agent target the person set.  Nothing
//     falls back to all of the person's agents, and the filing itself
//     wakes no other session (agentwatch: inbox filings are not for_you).

import (
	"context"
	"net/http"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/providers"
	"arkstudio/go/internal/secretredact"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/sqlitedb"
	"arkstudio/go/internal/store"
)

// inboxSessionRecent: a resting session older than this is not proposed.
var inboxSessionRecent = 7 * 24 * time.Hour

// inboxSessionMax is the number of sessions per project shown to the model.
const inboxSessionMax = 8

// inboxNewSession is the proposal's session value for "start a new one".
const inboxNewSession = "new"

// inboxSession is a session the person may hand an item to.
type inboxSession struct {
	sessions.Candidate
	Lines []string // the "branch:" tags of its units
}

func (s inboxSession) public(projectID string) *pyjson.Object {
	lines := make([]any, 0, len(s.Lines))
	for _, l := range s.Lines {
		lines = append(lines, l)
	}
	var last any
	if !s.LastActivity.IsZero() {
		last = s.LastActivity.UTC().Format(time.RFC3339)
	}
	return pyjson.NewObject("id", s.ID, "project", projectID, "title", s.Title, "platform", s.Platform,
		"platform_label", s.PlatformLabel, "status", s.Status, "active", s.Active, "task", s.TaskRef,
		"lines", lines, "last_activity_at", last)
}

// inboxOwnSession: the session is the person's (any session on a server
// without accounts).
func (a *App) inboxOwnSession(owner, user string) bool {
	if a.Auth() == nil {
		return true
	}
	return owner != "" && strings.EqualFold(owner, user)
}

// inboxSessionsFor are the sessions of a project the Inbox may propose to
// the person: theirs, not closed, running or recently active.
func (a *App) inboxSessionsFor(ctx context.Context, user, projectID string) []inboxSession {
	if a.Sessions == nil || projectID == "" {
		return nil
	}
	cutoff := clock.Now().Add(-inboxSessionRecent)
	var out []inboxSession
	for _, c := range a.Sessions.Candidates(projectID) {
		if c.Closed || !a.inboxOwnSession(c.Owner, user) || (!c.Active && c.LastActivity.Before(cutoff)) {
			continue
		}
		out = append(out, inboxSession{Candidate: c})
		if len(out) >= inboxSessionMax {
			break
		}
	}
	if len(out) == 0 {
		return out
	}
	if p := a.inboxOpenProject(ctx, projectID); p != nil {
		var lines map[string][]string
		if p.Store.DB.Read(ctx, func(q sqlitedb.Querier) error {
			var err error
			lines, err = store.BranchLines(ctx, q)
			return err
		}) == nil {
			for i := range out {
				seen := map[string]bool{}
				for _, uid := range out[i].Units {
					for _, l := range lines[uid] {
						if !seen[l] {
							seen[l] = true
							out[i].Lines = append(out[i].Lines, "branch:"+l)
						}
					}
				}
			}
		}
	}
	return out
}

// inboxFindSessionForHandoff resolves an explicit session id for a task
// handoff. Unlike the suggestion list it accepts a manually stopped session
// (the person explicitly asked to continue that one); ContinueSession reopens
// it. Ownership and project are still enforced.
func (a *App) inboxFindSessionForHandoff(ctx context.Context, user, projectID, id string) (inboxSession, bool) {
	if !sessions.IDRe.MatchString(id) {
		return inboxSession{}, false
	}
	for _, c := range a.Sessions.Candidates(projectID) {
		if c.ID == id && a.inboxOwnSession(c.Owner, user) {
			return inboxSession{Candidate: c}, true
		}
	}
	return inboxSession{}, false
}

// inboxFindSessionForExplicit resolves an explicit human-chosen session id for
// Inbox acceptance: it accepts a manually stopped (user_ended) session so
// ContinueSession can reopen it, while still rejecting explicitly closed
// sessions, another person's sessions, or sessions in another project.
func (a *App) inboxFindSessionForExplicit(ctx context.Context, user, projectID, id string) (inboxSession, bool) {
	if !sessions.IDRe.MatchString(id) {
		return inboxSession{}, false
	}
	if s, err := a.Sessions.Get(id); err != nil || a.Sessions.IsClosed(s) {
		return inboxSession{}, false
	}
	for _, c := range a.Sessions.Candidates(projectID) {
		if c.ID == id && a.inboxOwnSession(c.Owner, user) {
			return inboxSession{Candidate: c}, true
		}
	}
	return inboxSession{}, false
}

// inboxFindSession is one of the person's candidate sessions of a project.
func (a *App) inboxFindSession(ctx context.Context, user, projectID, id string) (inboxSession, bool) {
	if !sessions.IDRe.MatchString(id) {
		return inboxSession{}, false
	}
	for _, s := range a.inboxSessionsFor(ctx, user, projectID) {
		if s.ID == id {
			return s, true
		}
	}
	return inboxSession{}, false
}

// inboxProviders are the ids of the providers a new session can use, best
// first (the launcher's order: web/js/launch-dialog-model.js).
func (a *App) inboxProviders() []string {
	if a.Sessions == nil {
		return nil
	}
	order := []string{"claude", "codex", "gemini", "antigravity", "dsh", "opencode", "cursor"}
	rank := func(id string) int {
		for i, x := range order {
			if x == id {
				return i
			}
		}
		return len(order)
	}
	var ids []string
	for _, p := range a.Sessions.Presets {
		if pyjson.Truthy(p.Value("demo")) || !providers.Available(p) {
			continue
		}
		ids = append(ids, pyjson.Str(p.Value("id")))
	}
	for i := 1; i < len(ids); i++ { // stable insertion sort by rank
		for j := i; j > 0 && rank(ids[j]) < rank(ids[j-1]); j-- {
			ids[j], ids[j-1] = ids[j-1], ids[j]
		}
	}
	return ids
}

// inboxCanLaunch: the person may start a session in the project.
func (a *App) inboxCanLaunch(ctx context.Context, user, projectID string, provs []string) bool {
	if a.Sessions == nil || len(provs) == 0 || projectID == demoID || !a.inboxCanWrite(ctx, user, projectID) {
		return false
	}
	_, err := a.sessionLinuxFor(ctx, user)
	return err == nil
}

func inboxPickProvider(want string, provs []string) string {
	for _, p := range provs {
		if p == want {
			return p
		}
	}
	if len(provs) > 0 {
		return provs[0]
	}
	return ""
}

// inboxSessionCtx is a request context acting as the person in a project,
// with an empty request (no tokens) so the session guards apply as they
// do to the person's own browser.
func (a *App) inboxSessionCtx(ctx context.Context, p *project.Project, user, host string) *reqCtx {
	r, _ := http.NewRequestWithContext(ctx, "POST", "/api/inbox", nil)
	r.Host = host
	c := a.scheduleCtx(ctx, p, user)
	c.r = r
	return c
}

// inboxSessionText is what the session receives: the new unit, where to
// find it, and the item's summary (secrets removed).
func inboxSessionText(p *project.Project, uid, title, body string, row sqlitedb.Row, label, host string) string {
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
	var b strings.Builder
	b.WriteString("New from the ARK Inbox: " + uid + " " + singleLineText(title) + "\n")
	b.WriteString("Project: " + name + " (" + p.ID() + "). Link: " + link + "\n")
	from := []string{"via " + label}
	if ch := row.Str("channel"); ch != "" {
		from = append(from, ch)
	}
	if s := row.Str("sender"); s != "" {
		from = append(from, s)
	}
	b.WriteString("From: " + strings.Join(from, " · ") + "\n")
	if summary := strings.TrimSpace(body); summary != "" {
		b.WriteString("\n" + pytext.Prefix(summary, 1500) + "\n")
	}
	b.WriteString("\nRead " + uid + " in ARK and pick it up; record progress on that unit.")
	text, _ := secretredact.Text(b.String(), nil)
	return text
}

// inboxDelivery is the person's choice of where a filed item goes.
type inboxDelivery struct {
	session  string // "", "new" or a session id
	provider string // for "new"
	agent    string // the ARK message target (mine, label:…, token:…)
	host     string // the request's host ("" for automatic filing)
	auto     bool   // automatic filing
}

// inboxDeliver sends the filed unit to the chosen session, or leaves an
// ARK message to the agent target.  It returns the record kept on the item.
func (a *App) inboxDeliver(ctx context.Context, p *project.Project, user string, d inboxDelivery,
	uid, title, body string, row sqlitedb.Row, label string) *pyjson.Object {
	out := pyjson.NewObject("at", clock.UTCNow(), "uid", uid)
	text := inboxSessionText(p, uid, title, body, row, label, d.host)
	failed := func(why string) {
		out.Set("status", "failed").Set("error", pytext.Prefix(why, 300))
	}
	switch {
	case d.session == inboxNewSession && d.auto:
		out.Set("mode", "new_session").Set("status", "skipped").Set("error", "automatic filing does not start sessions")
	case d.session == inboxNewSession:
		out.Set("mode", "new_session")
		provs := a.inboxProviders()
		c := a.inboxSessionCtx(ctx, p, user, d.host)
		if !a.inboxCanLaunch(ctx, user, p.ID(), provs) {
			failed("you cannot start agent sessions in this project")
			break
		}
		if _, err := c.requireSessionLaunch(); err != nil {
			failed(errText(err))
			break
		}
		platform := inboxPickProvider(d.provider, provs)
		base := a.agentBaseURL(d.host, nil)
		s, err := a.Sessions.Start(c.sessionHooks(), pyjson.NewObject("platform", platform,
			"title", pytext.Prefix(singleLineText(title), 120), "prompt", text, "task", uid), base, user)
		if err != nil {
			failed(errText(err))
			break
		}
		a.seedSessionNudgeCursor(ctx, s)
		out.Set("status", "sent").Set("how", "start").Set("session", s.ID).Set("platform", platform).
			Set("session_title", pyjson.Str(a.Sessions.MetaValue(s, "title")))
	case d.session != "":
		out.Set("mode", "session").Set("session", d.session)
		var sess inboxSession
		var ok bool
		if d.auto {
			sess, ok = a.inboxFindSession(ctx, user, p.ID(), d.session)
		} else {
			sess, ok = a.inboxFindSessionForExplicit(ctx, user, p.ID(), d.session)
		}
		if !ok {
			failed("the session is not available in this project any more")
			break
		}
		out.Set("session_title", sess.Title).Set("platform", sess.Platform)
		a.feedSession(ctx, p, user, d.host, d.session, text, out)
	default:
		out.Set("mode", "none")
	}
	// Not delivered to a session: an ARK message to the agent target the
	// person set (never a fallback to all of their agents).
	target := d.agent
	if st := pyjson.Str(out.Value("status")); target != "" && st != "sent" && st != "queued" {
		if _, err := p.Store.CreateMessage(ctx, store.MessageInput{Sender: user, Owner: user, Target: target, Unit: uid,
			Body: "New from the Inbox: " + uid + " " + title + ". Please pick it up.", Actor: "human:" + user}); err == nil {
			out.Set("message", target)
		}
	}
	return out
}

func errText(err error) string {
	switch e := err.(type) {
	case *ApiError:
		return e.Message
	case *sessions.Error:
		return e.Message
	}
	return err.Error()
}

// inboxSessionList is every candidate session of the person's projects
// (GET /api/inbox: the editor's session choice and the card's live state).
func (a *App) inboxSessionList(ctx context.Context, user string, projects []inboxProject) []any {
	out := []any{}
	for _, p := range projects {
		for _, s := range a.inboxSessionsFor(ctx, user, p.ID) {
			out = append(out, s.public(p.ID))
		}
	}
	return out
}

// inboxSetSession validates a proposed session against the candidate and
// writes the session fields of a proposal.
func inboxSetSession(out *pyjson.Object, cand inboxCandidate, session, provider string, provs []string) {
	out.Set("session", "").Set("session_title", "").Set("session_platform", "").Set("session_status", "").Set("provider", "")
	switch {
	case session == "":
	case session == inboxNewSession:
		if cand.canLaunch {
			out.Set("session", inboxNewSession).Set("provider", inboxPickProvider(provider, provs))
		}
	default:
		for _, s := range cand.sessions {
			if s.ID == session {
				out.Set("session", s.ID).Set("session_title", s.Title).Set("session_platform", s.Platform).
					Set("session_platform_label", s.PlatformLabel).Set("session_status", s.Status)
			}
		}
	}
}

// inboxHeuristicSession: the most recent running session of the project on
// the proposal's line. A project match by itself cannot identify a session.
func inboxHeuristicSession(cand inboxCandidate, line string) string {
	if line != "" {
		for _, s := range cand.sessions {
			for _, l := range s.Lines {
				if l == line && s.Active {
					return s.ID
				}
			}
		}
	}
	return ""
}

// feedSession sends text into one of the person's sessions as the person:
// a running session is steered (queued until its turn ends, or written at
// once), a resting or finished one is continued with a new turn (the text
// only: provider and access stay).  It sets status (sent, queued, failed),
// how (steer, continue) and error on out.  The caller checked the session
// is one of the person's open sessions of p (inboxFindSession).
func (a *App) feedSession(ctx context.Context, p *project.Project, user, host, id, text string, out *pyjson.Object) {
	a.feedSessionWithOptions(ctx, p, user, host, id, text, sessions.SteerOptions{User: true}, out)
}

func (a *App) feedSessionWithOptions(ctx context.Context, p *project.Project, user, host, id, text string, opts sessions.SteerOptions, out *pyjson.Object) {
	failed := func(err error) { out.Set("status", "failed").Set("error", pytext.Prefix(errText(err), 300)) }
	c := a.inboxSessionCtx(ctx, p, user, host)
	if err := c.guardSessionFeed(id); err != nil {
		failed(err)
		return
	}
	s, err := a.Sessions.Get(id)
	if err != nil {
		failed(err)
		return
	}
	h := c.sessionHooks()
	if a.Sessions.IsActive(s) {
		opts.User = true
		res, err := a.Sessions.SteerWithOptions(h, id, text, nil, opts) // as the person (T-0733)
		if err != nil {
			failed(err)
			return
		}
		status := "sent"
		if st, _ := res.Value("steer").(*pyjson.Object); st != nil && pyjson.Str(st.Value("status")) == "queued" {
			status = "queued"
		}
		out.Set("status", status).Set("how", "steer")
		return
	}
	// The board's Continue: the text only (sessions keep provider and access).
	if _, err := a.Sessions.ContinueSession(h, id, text, sessions.ContinueOptions{Actor: user}); err != nil {
		failed(err)
		return
	}
	out.Set("status", "sent").Set("how", "continue")
}
