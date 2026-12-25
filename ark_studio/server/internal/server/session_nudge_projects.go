// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Cross-project session nudge tracking (Go only, T-0481 / T-0894):
// A session launched in project B may create or submit deliverables in project A.
// When an ARK session writes to a non-home project, or when a person reviews /
// comments / decides on a pre-existing deliverable whose active owner is a
// wakeable cross-project session, that project is recorded in the session's
// meta ("nudge_projects") with its own {epoch, after, touched_at} cursor.
// Entries are kept without an inactivity time limit (D-0759 / T-0894); every
// cross-project poll still re-checks archive state and real-time read
// permission for the session owner.

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/agentwatch"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const nudgeProjectsKey = "nudge_projects"

type observedActivity struct {
	project *project.Project
	event   store.ActivityEvent
	session string
}

var (
	reCrossSessionMention = regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.+@-])@(s_[0-9]{14}[0-9a-f]{6,10})\b`)
	reCrossFencedCode     = regexp.MustCompile("(?s)```.*?(```|$)")
	reCrossInlineCode     = regexp.MustCompile("`[^`\n]*`")
)

func (a *App) userCanReadProject(ctx context.Context, user, projectID string) bool {
	if projectID == "" {
		return false
	}
	if a.Auth() == nil {
		return true
	}
	if strings.TrimSpace(user) == "" || a.Org == nil {
		return false
	}
	perm, err := a.Org.ProjectPermission(ctx, user, projectID)
	return err == nil && perm != ""
}

func parseNudgeInt64(v any) (int64, bool) {
	switch x := v.(type) {
	case int64:
		return x, true
	case int:
		return int64(x), true
	case float64:
		return int64(x), true
	default:
		return 0, false
	}
}

func nudgeEntryExpired(entry *pyjson.Object, _ time.Time) bool {
	return entry == nil
}

func pruneNudgeProjectsMap(m *pyjson.Object, homeID string, now time.Time) bool {
	if m == nil {
		return false
	}
	var drop []string
	for _, k := range m.Keys() {
		if k == "" || k == homeID {
			drop = append(drop, k)
			continue
		}
		entry, _ := m.Value(k).(*pyjson.Object)
		if nudgeEntryExpired(entry, now) {
			drop = append(drop, k)
		}
	}
	for _, k := range drop {
		m.Delete(k)
	}
	return len(drop) > 0
}

// registerNudgeProject records projectID in sessionID's cross-project nudge map
// if it is not the session's home project. If an active entry already exists,
// its cursor is preserved (never skipping unread events) and touched_at is
// refreshed to extend the retention window.
func (a *App) registerNudgeProject(sessionID, projectID, epoch string, after int64) {
	if a.Sessions == nil || sessionID == "" || projectID == "" || epoch == "" {
		return
	}
	s, err := a.Sessions.Get(sessionID)
	if err != nil || a.Sessions.ProjectID(s) == projectID {
		return
	}
	if after < 0 {
		after = 0
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	a.nudgeProjMu.Lock()
	defer a.nudgeProjMu.Unlock()

	m, _ := a.Sessions.MetaValue(s, nudgeProjectsKey).(*pyjson.Object)
	if m == nil {
		m = pyjson.NewObject()
	}
	homeID := a.Sessions.ProjectID(s)
	pruneNudgeProjectsMap(m, homeID, now)

	if cur, ok := m.Value(projectID).(*pyjson.Object); ok && cur != nil {
		if pyjson.Str(cur.Value("epoch")) == "" {
			cur.Set("epoch", epoch).Set("after", after)
		}
		cur.Set("touched_at", nowStr)
	} else {
		m.Set(projectID, pyjson.NewObject("epoch", epoch, "after", after, "touched_at", nowStr))
	}
	a.Sessions.SetMeta(s, nudgeProjectsKey, m)
}

func (a *App) loadNudgeProjectCursor(sessionID, projectID string) (string, int64, bool) {
	if a.Sessions == nil || sessionID == "" {
		return "", 0, false
	}
	s, err := a.Sessions.Get(sessionID)
	if err != nil {
		return "", 0, false
	}
	homeID := a.Sessions.ProjectID(s)
	if projectID == "" || projectID == homeID {
		c, _ := a.Sessions.MetaValue(s, nudgeCursorKey).(*pyjson.Object)
		if c == nil {
			return "", 0, false
		}
		after, ok := parseNudgeInt64(c.Value("after"))
		epoch := pyjson.Str(c.Value("epoch"))
		return epoch, after, ok && epoch != ""
	}
	a.nudgeProjMu.Lock()
	defer a.nudgeProjMu.Unlock()

	m, _ := a.Sessions.MetaValue(s, nudgeProjectsKey).(*pyjson.Object)
	if m == nil {
		return "", 0, false
	}
	entry, _ := m.Value(projectID).(*pyjson.Object)
	if entry == nil || nudgeEntryExpired(entry, time.Now().UTC()) {
		return "", 0, false
	}
	after, ok := parseNudgeInt64(entry.Value("after"))
	epoch := pyjson.Str(entry.Value("epoch"))
	return epoch, after, ok && epoch != ""
}

func (a *App) saveNudgeProjectCursor(sessionID, projectID, epoch string, after int64) {
	if a.Sessions == nil || sessionID == "" || epoch == "" {
		return
	}
	s, err := a.Sessions.Get(sessionID)
	if err != nil {
		return
	}
	homeID := a.Sessions.ProjectID(s)
	if projectID == "" || projectID == homeID {
		a.Sessions.SetMeta(s, nudgeCursorKey, pyjson.NewObject("epoch", epoch, "after", after))
		return
	}
	now := time.Now().UTC()
	nowStr := now.Format(time.RFC3339)

	a.nudgeProjMu.Lock()
	defer a.nudgeProjMu.Unlock()

	m, _ := a.Sessions.MetaValue(s, nudgeProjectsKey).(*pyjson.Object)
	if m == nil {
		m = pyjson.NewObject()
	}
	pruneNudgeProjectsMap(m, homeID, now)
	touched := nowStr
	if cur, ok := m.Value(projectID).(*pyjson.Object); ok && cur != nil {
		if prev := pyjson.Str(cur.Value("touched_at")); prev != "" {
			touched = prev
		}
	}
	m.Set(projectID, pyjson.NewObject("epoch", epoch, "after", after, "touched_at", touched))
	a.Sessions.SetMeta(s, nudgeProjectsKey, m)
}

// sessionExtraNudgeProjects returns sorted, non-home projects currently tracked
// for s after applying TTL pruning, archive filtering, and real-time read
// permission checks.
func (a *App) sessionExtraNudgeProjects(ctx context.Context, s *sessions.Session, owner string) []string {
	if a.Sessions == nil || s == nil {
		return nil
	}
	raw, _ := a.Sessions.MetaValue(s, nudgeProjectsKey).(*pyjson.Object)
	if raw == nil || raw.Len() == 0 {
		return nil
	}
	now := time.Now().UTC()
	homeID := a.Sessions.ProjectID(s)
	var out []string
	needsPrune := false
	for _, pid := range raw.Keys() {
		if pid == "" || pid == homeID {
			needsPrune = true
			continue
		}
		entry, _ := raw.Value(pid).(*pyjson.Object)
		if nudgeEntryExpired(entry, now) {
			needsPrune = true
			continue
		}
		if a.projectArchivedID(ctx, pid) || !a.userCanReadProject(ctx, owner, pid) {
			continue
		}
		out = append(out, pid)
	}
	if needsPrune {
		a.nudgeProjMu.Lock()
		if latest, ok := a.Sessions.MetaValue(s, nudgeProjectsKey).(*pyjson.Object); ok && latest != nil {
			if pruneNudgeProjectsMap(latest, homeID, now) {
				a.Sessions.SetMeta(s, nudgeProjectsKey, latest)
			}
		}
		a.nudgeProjMu.Unlock()
	}
	sort.Strings(out)
	return out
}

func (a *App) hasWakeableCrossProjectSession(projectID string) bool {
	if a.Sessions == nil || projectID == "" {
		return false
	}
	for _, s := range a.Sessions.All() {
		if s.ID == "" || !a.sessionWakeable(s.ID) {
			continue
		}
		if a.Sessions.ProjectID(s) != projectID {
			return true
		}
	}
	return false
}

// flushCrossProjectNudge runs after an HTTP write commits (handler.go):
//  1. Records cross-project agent writes into the session's nudge_projects.
//  2. Backfills nudge_projects when a human acts on a pre-existing deliverable
//     whose active owner (or explicitly @-mentioned session) is a wakeable
//     session belonging to another project.
func (c *reqCtx) flushCrossProjectNudge() {
	if len(c.observed) == 0 || c.app == nil || c.app.Sessions == nil {
		return
	}
	events := c.observed
	c.observed = nil

	type writeKey struct{ sid, pid string }
	type writeInfo struct {
		proj  *project.Project
		maxID int64
	}
	agentWrites := map[writeKey]*writeInfo{}
	var humanEvents []observedActivity

	for _, obs := range events {
		if obs.project == nil {
			continue
		}
		if strings.HasPrefix(obs.event.Actor, "agent:") {
			if obs.session == "" {
				continue
			}
			s, err := c.app.Sessions.Get(obs.session)
			if err != nil || c.app.Sessions.ProjectID(s) == obs.project.ID() {
				continue
			}
			k := writeKey{sid: obs.session, pid: obs.project.ID()}
			info := agentWrites[k]
			if info == nil {
				info = &writeInfo{proj: obs.project}
				agentWrites[k] = info
			}
			if obs.event.ID > info.maxID {
				info.maxID = obs.event.ID
			}
			continue
		}
		if agentwatch.IsHuman(obs.event.Actor) && obs.event.ID > 0 &&
			(obs.event.Unit > 0 || strings.HasPrefix(obs.event.Action, "review.group.")) {
			humanEvents = append(humanEvents, obs)
		}
	}

	for k, info := range agentWrites {
		epoch, top, err := info.proj.Store.ActivityHead(c.ctx)
		if err != nil || epoch == "" {
			continue
		}
		after := info.maxID
		if after <= 0 || after > top {
			after = top
		}
		c.app.registerNudgeProject(k.sid, k.pid, epoch, after)
	}

	if len(humanEvents) == 0 {
		return
	}
	checkedProj := map[string]bool{}
	for _, obs := range humanEvents {
		pid := obs.project.ID()
		if c.app.projectArchivedID(c.ctx, pid) {
			continue
		}
		hasOther, seen := checkedProj[pid]
		if !seen {
			hasOther = c.app.hasWakeableCrossProjectSession(pid) || c.app.hasUncursoredHomeSession(pid)
			checkedProj[pid] = hasOther
		}
		if !hasOther {
			continue
		}
		c.app.backfillCrossProjectWatch(c.ctx, obs.project, obs.event.ID)
	}
}

func (a *App) hasUncursoredHomeSession(projectID string) bool {
	if a.Sessions == nil || projectID == "" {
		return false
	}
	for _, s := range a.Sessions.All() {
		if a.Sessions.ProjectID(s) != projectID {
			continue
		}
		if a.Sessions.MetaValue(s, nudgeCursorKey) == nil && a.sessionWakeable(s.ID) {
			return true
		}
	}
	return false
}

func (a *App) backfillCrossProjectWatch(ctx context.Context, p *project.Project, eventID int64) {
	if p == nil || eventID <= 0 {
		return
	}
	batch, err := p.Store.UpdatesSince(ctx, eventID-1, 1)
	if err != nil || len(batch.Rows) == 0 || batch.Rows[0].ID != eventID || batch.Epoch == "" {
		return
	}
	row := batch.Rows[0]
	targets := a.crossProjectRowTargets(ctx, p.ID(), row)
	for _, sid := range targets {
		s, err := a.Sessions.Get(sid)
		if err != nil {
			continue
		}
		if a.Sessions.ProjectID(s) == p.ID() {
			// Legacy home-project session with no saved cursor yet: seed just
			// before this human event so the next nudger tick delivers it
			// instead of jumping to Top (T-0894).
			if a.Sessions.MetaValue(s, nudgeCursorKey) == nil {
				a.saveNudgeProjectCursor(sid, p.ID(), batch.Epoch, eventID-1)
			}
			continue
		}
		owner, _ := a.Sessions.Owner(s)
		if !a.userCanReadProject(ctx, owner, p.ID()) {
			continue
		}
		a.registerNudgeProject(sid, p.ID(), batch.Epoch, eventID-1)
	}
}

func (a *App) crossProjectRowTargets(ctx context.Context, projectID string, row store.UpdateRow) []string {
	// 1. Explicit @s_... mention in a human comment takes highest precedence.
	body, author := "", ""
	switch row.Action {
	case "comment.create":
		if row.Comment != nil && !strings.HasPrefix(row.Comment.Author, "agent:") {
			body, author = row.Comment.Body, row.Comment.Author
		}
	case "review.group.comment":
		if row.Detail != nil && pyjson.Str(row.Detail.Value("kind")) != "agent_reply" {
			body = pyjson.Str(row.Detail.Value("body"))
			author = pyjson.Str(row.Detail.Value("author"))
		}
	}
	if author == "" {
		author = strings.TrimPrefix(strings.TrimSpace(row.Actor), "human:")
	}
	if body != "" && strings.Contains(body, "@") {
		clean := body
		if strings.Contains(clean, "`") {
			clean = reCrossInlineCode.ReplaceAllString(reCrossFencedCode.ReplaceAllString(clean, " "), " ")
		}
		if matches := reCrossSessionMention.FindAllStringSubmatch(clean, -1); len(matches) > 0 {
			seen := map[string]bool{}
			var out []string
			for _, m := range matches {
				sid := m[1]
				if seen[sid] || !a.sessionWakeable(sid) || !a.canUserSeeSession(ctx, projectID, author, sid) {
					continue
				}
				seen[sid] = true
				out = append(out, sid)
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	// 2. Otherwise route to the single active owner session matching agentwatch precedence.
	uw := row.Writers
	if uw == nil {
		return nil
	}
	if row.Comment != nil && row.Comment.ReplyTo != 0 && row.Action == "comment.create" {
		if w, ok := uw.Comments[row.Comment.ReplyTo]; ok && w.Session != "" && a.sessionWakeable(w.Session) {
			return []string{w.Session}
		}
	}
	for _, w := range []store.Writer{uw.Review, uw.Edited, uw.Created} {
		if !w.Known() {
			continue
		}
		if w.Session == "" {
			return nil // active external agent owns this unit; do not hijack to an older session
		}
		if a.sessionWakeable(w.Session) {
			return []string{w.Session}
		}
	}
	return nil
}
