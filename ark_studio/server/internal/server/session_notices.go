// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only: finished sessions the person has not looked at yet, for the
// bubbles on Execute and Runs, the session list's unseen marks and the
// browser/desktop notifications (web/js/session-notices.js).
//
//   GET  /api/agent-sessions/notices   the current project's unseen finishes
//   POST /api/agent-sessions/notices   {"seen": ["s_..."]} marks sessions seen
//                                      (their current finish); {"prefs":
//                                      {"done": bool, "error": bool,
//                                      "waiting": bool}} saves the
//                                      notification switches
//
// Both answer {items: [{id, title, outcome, at, reason[, questions,
// decisions]}], done, errors, waiting, prefs: {done, error, waiting}}.  A
// finish is a session's turn_end (sessions/finish.go): the main
// conversation's turn ended cleanly ("done"), ended cleanly but its last
// message asks the person something ("waiting", sessions/waiting.go), or
// failed ("error").  A waiting item carries questions (up to 5 lines read
// from that message; reason is the first) and decisions: [{uid, title,
// open}], the decision units of this project the message names (D-…; the
// agent rule asks agents to put each question there), so a client can say
// "2 decisions already in Needs you" instead of repeating them.  It counts for the session's owner while no new turn runs,
// until they open the session (org/sessionseen.go keeps what they saw per
// person, so every device agrees).  The phone feed (notifications.go) reads
// the same finishes and seen marks.

import (
	"sort"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	sessionNoticesPath = "/api/agent-sessions/notices"
	sessionSeenMax     = 200
)

var sessionNoticesGoOnly = []PortedRoute{{"goonly:exact:" + sessionNoticesPath, "GET,HEAD"},
	{"goonly:exact:" + sessionNoticesPath, "POST"}}

// unseenFinishes are the finishes of project (all projects when empty) that
// wait for user: theirs (any session without sign-in), main conversations
// only, no turn running, not closed, newer than what they have seen.
func unseenFinishes(all []sessions.Finish, projectID, user string, auth bool, seen map[string]string) []sessions.Finish {
	var out []sessions.Finish
	for _, f := range all {
		if f.Outcome == "" || f.At == "" || !f.Main || f.Busy || f.Closed {
			continue
		}
		if projectID != "" && f.ProjectID != projectID {
			continue
		}
		if auth && !sameActor(f.Owner, user) {
			continue
		}
		at := store.ParseTime(f.At)
		if at.IsZero() {
			continue
		}
		if mark := seen[f.ID]; mark != "" {
			if s := store.ParseTime(mark); !s.IsZero() && !at.After(s) {
				continue
			}
		}
		out = append(out, f)
	}
	sort.SliceStable(out, func(i, j int) bool { return store.ParseTime(out[i].At).After(store.ParseTime(out[j].At)) })
	return out
}

// filterFinishesByPrefs hides cleanly finished ("done") sessions from unread
// notice counts unless the user opted in via prefs.DoneUnread.
func filterFinishesByPrefs(list []sessions.Finish, prefs org.SessionNotifyPrefs) []sessions.Finish {
	if prefs.DoneUnread {
		return list
	}
	out := make([]sessions.Finish, 0, len(list))
	for _, f := range list {
		if f.Outcome == "done" {
			continue
		}
		out = append(out, f)
	}
	return out
}

// sessionNoticesPayload is the reply of both routes.
// decide looks up a decision uid of the project (nil: none such).
func sessionNoticesPayload(list []sessions.Finish, prefs org.SessionNotifyPrefs, decide func(uid string) *pyjson.Object) *pyjson.Object {
	items := []any{}
	done, errs, waiting := 0, 0, 0
	for _, f := range list {
		switch f.Outcome {
		case "error":
			errs++
		case "waiting":
			waiting++
		default:
			done++
		}
		item := pyjson.NewObject("id", f.ID, "title", f.Title, "outcome", f.Outcome, "at", f.At, "reason", f.Reason)
		if f.Outcome == "waiting" {
			qs, ds := []any{}, []any{}
			for _, q := range f.Questions {
				qs = append(qs, q)
			}
			for _, uid := range f.Decisions {
				if decide == nil {
					break
				}
				if d := decide(uid); d != nil {
					ds = append(ds, d)
				}
			}
			item.Set("questions", qs).Set("decisions", ds)
		}
		items = append(items, item)
	}
	return pyjson.NewObject("items", items, "done", int64(done), "errors", int64(errs), "waiting", int64(waiting),
		"prefs", pyjson.NewObject(
			"done", prefs.Done,
			"error", prefs.Error,
			"waiting", prefs.Waiting,
			"done_unread", prefs.DoneUnread,
			"show_done_unread", prefs.ShowDoneUnread,
		))
}

// decisionLookup finds the decision units a waiting message names in the
// project's store: {uid, title, open}.
func (c *reqCtx) decisionLookup(st *store.Store) func(string) *pyjson.Object {
	if st == nil {
		return nil
	}
	return func(uid string) *pyjson.Object {
		u, err := st.GetUnit(c.ctx, uid)
		if err != nil || u == nil || pyjson.Str(u.Value("type")) != "decision" {
			return nil
		}
		return pyjson.NewObject("uid", pyjson.Str(u.Value("uid")), "title", pyjson.Str(u.Value("title")),
			"open", store.IsOpenDecision("decision", pyjson.Str(u.Value("status"))) && !pyjson.Truthy(u.Value("archived")))
	}
}

func (c *reqCtx) sessionNotices(projectID string, st *store.Store) (*pyjson.Object, error) {
	user := c.actor()
	seen, prefs, err := c.app.Org.SessionSeen(c.ctx, user)
	if err != nil {
		return nil, err
	}
	var all []sessions.Finish
	if c.app.Sessions != nil {
		all = c.app.Sessions.Finishes()
	}
	visible := filterFinishesByPrefs(unseenFinishes(all, projectID, user, c.app.Auth() != nil, seen), prefs)
	visible = filterWaitingCoveredByStore(c.ctx, st, projectID, visible)
	return sessionNoticesPayload(visible, prefs, c.decisionLookup(st)), nil
}

// noticesProject is the project whose finishes the notices list.  Without
// an open project (an account with no project yet) the switches still load
// and save, so Settings › Personal shows them; the list is then empty.
func (c *reqCtx) noticesProject() (*project.Project, error) {
	if cur, err := c.currentProject(); err == nil && cur == nil {
		if c.app.Auth() != nil && c.actor() == "" {
			return nil, apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
		}
		return nil, nil
	}
	return c.require("read")
}

// getSessionNotices answers GET /api/agent-sessions/notices.
func (c *reqCtx) getSessionNotices() error {
	p, err := c.noticesProject()
	if err != nil {
		return err
	}
	if p == nil {
		_, prefs, err := c.app.Org.SessionSeen(c.ctx, c.actor())
		if err == nil {
			c.ok(sessionNoticesPayload(nil, prefs, nil))
		}
		return err
	}
	out, err := c.sessionNotices(p.ID(), p.Store)
	if err == nil {
		c.ok(out)
	}
	return err
}

// postSessionNotices answers POST /api/agent-sessions/notices.
func (c *reqCtx) postSessionNotices() error {
	p, err := c.noticesProject() // only the person's own marks
	if err != nil {
		return err
	}
	user := c.actor()
	if c.app.Auth() != nil && user == "" {
		return apiErr(401, "Sign in with the ARK account to continue.", "AUTH_REQUIRED")
	}
	body := c.body
	if body == nil {
		body = pyjson.NewObject()
	}
	now := clock.Format(clock.Now().UTC())
	if raw := body.Value("seen"); raw != nil && p != nil {
		ids, ok := raw.([]any)
		if !ok || len(ids) > sessionSeenMax {
			return apiErr(400, "seen must be a list of session ids", "")
		}
		at := map[string]string{}
		if c.app.Sessions != nil {
			for _, f := range c.app.Sessions.Finishes() {
				at[f.ID] = f.At
			}
		}
		for _, v := range ids {
			id, _ := v.(string)
			if !sessions.IDRe.MatchString(id) {
				return apiErr(400, "seen must be a list of session ids", "")
			}
			if at[id] == "" {
				continue // nothing finished yet
			}
			if err := c.guardSessionAccess(id, "read"); err != nil {
				return err
			}
			if err := c.app.Org.MarkSessionSeen(c.ctx, user, id, at[id], now); err != nil {
				return err
			}
		}
	}
	if raw, ok := body.Value("prefs").(*pyjson.Object); ok {
		_, prefs, err := c.app.Org.SessionSeen(c.ctx, user)
		if err != nil {
			return err
		}
		if v, ok := raw.Value("done").(bool); ok {
			prefs.Done = v
		}
		if v, ok := raw.Value("error").(bool); ok {
			prefs.Error = v
		}
		if v, ok := raw.Value("waiting").(bool); ok {
			prefs.Waiting = v
		}
		doneUnreadSet, doneUnreadVal := false, false
		if v, ok := raw.Value("done_unread").(bool); ok {
			doneUnreadSet, doneUnreadVal = true, v
			prefs.DoneUnread = v
		}
		if v, ok := raw.Value("show_done_unread").(bool); ok {
			prefs.ShowDoneUnread = v
			if v && !(doneUnreadSet && !doneUnreadVal) {
				prefs.DoneUnread = true
			}
		}
		if !prefs.DoneUnread {
			prefs.ShowDoneUnread = false
		}
		if err := c.app.Org.SetSessionNotifyPrefs(c.ctx, user, prefs, now); err != nil {
			return err
		}
	}
	if p == nil {
		_, prefs, err := c.app.Org.SessionSeen(c.ctx, user)
		if err == nil {
			c.ok(sessionNoticesPayload(nil, prefs, nil))
		}
		return err
	}
	out, err := c.sessionNotices(p.ID(), p.Store)
	if err == nil {
		c.ok(out)
	}
	return err
}

// finishWithin: the finish happened in the last d (the phone feed's window).
func finishWithin(f sessions.Finish, now time.Time, d time.Duration) bool {
	at := store.ParseTime(f.At)
	return !at.IsZero() && now.Sub(at) <= d
}

// sessionUnreadCounts holds per-project unread finished session counts
// (waiting for reply, errored, and optionally cleanly done when done_unread is on).
type sessionUnreadCounts struct {
	waiting, errors, done, total int
}

// sessionUnreadFinishesByProject loads this user's unread session finishes
// across all projects in a single org query and session scan, filtered by
// prefs (by default done_unread is false, so only waiting and error count).
func (c *reqCtx) sessionUnreadFinishesByProject(user string) map[string][]sessions.Finish {
	if user == "" || c.app.Org == nil || c.app.Sessions == nil {
		return nil
	}
	seen, prefs, err := c.app.Org.SessionSeen(c.ctx, user)
	if err != nil {
		return nil
	}
	visible := filterFinishesByPrefs(unseenFinishes(c.app.Sessions.Finishes(), "", user, c.app.Auth() != nil, seen), prefs)
	if len(visible) == 0 {
		return nil
	}
	out := map[string][]sessions.Finish{}
	for _, f := range visible {
		if f.ProjectID != "" {
			out[f.ProjectID] = append(out[f.ProjectID], f)
		}
	}
	return out
}

// countSessionUnread buckets a project's unread session finishes, omitting
// regex-fallback waiting notices already covered by open Needs-you cards.
func countSessionUnread(list []sessions.Finish, cards []store.NeedsCard) sessionUnreadCounts {
	var sc sessionUnreadCounts
	for _, f := range list {
		if f.Outcome == "waiting" && waitingCoveredByCards(f, cards) {
			continue
		}
		switch f.Outcome {
		case "waiting":
			sc.waiting++
		case "error":
			sc.errors++
		default:
			sc.done++
		}
		sc.total++
	}
	return sc
}

// sessionUnreadByProject returns per-project unread session counts for user.
func (c *reqCtx) sessionUnreadByProject(user string) map[string]sessionUnreadCounts {
	byProj := c.sessionUnreadFinishesByProject(user)
	if len(byProj) == 0 {
		return nil
	}
	out := make(map[string]sessionUnreadCounts, len(byProj))
	for pid, list := range byProj {
		if sc := countSessionUnread(list, nil); sc.total > 0 {
			out[pid] = sc
		}
	}
	return out
}
