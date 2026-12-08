// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Unified @ mention candidates (Go only, T-0327): returns both project
// members (users) and mentionable agents (generic @agent, active & recently
// wakeable ARK sessions visible to the caller, and online / recent external
// agents) in one payload for the web and mobile @ picker.
//
//   GET /api/project/mentions -> { ok, users, agents, me }
//
// Does NOT alter /api/project/assignees, which remains people-only for
// unit assignment.

import (
	"context"
	"regexp"
	"sort"
	"strings"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	projectMentionsPath        = "/api/project/mentions"
	projectMentionsExtMaxItems = 32
)

// projectMentionsGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var projectMentionsGoOnly = []PortedRoute{
	{"goonly:exact:" + projectMentionsPath, "GET,HEAD"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, projectMentionsGoOnly...) }

var validMentionHandleRe = regexp.MustCompile(`^[\p{L}\p{N}_.:/+-]+$`)

func validMentionHandle(s string) bool {
	s = strings.TrimSpace(s)
	if s == "" || strings.EqualFold(s, "agent") || strings.EqualFold(s, "agents") {
		return false
	}
	if !validMentionHandleRe.MatchString(s) {
		return false
	}
	return strings.TrimRight(s, ".:/+-") == s
}

// projectMentionsGet serves GET /api/project/mentions.
func (c *reqCtx) projectMentionsGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	data, err := c.projectMentions(p)
	if err != nil {
		return err
	}
	c.ok(data)
	return nil
}

func (c *reqCtx) projectMentions(p *project.Project) (*pyjson.Object, error) {
	users, err := c.memberNames(p)
	if err != nil {
		return nil, err
	}
	if users == nil {
		users = []*pyjson.Object{}
	}
	usedHandles := map[string]bool{
		"agent":  true,
		"agents": true,
	}
	for _, u := range users {
		if name := strings.ToLower(strings.TrimSpace(pyjson.Str(u.Value("username")))); name != "" {
			usedHandles[name] = true
		}
	}

	agents := []any{
		pyjson.NewObject("handle", "agent", "label", "Agent", "kind", "generic", "online", true),
	}

	// 1. Active & recently wakeable (<24h) ARK sessions visible to the caller.
	type sessCand struct {
		id       string
		title    string
		platform string
		status   string
		online   bool
		lastAt   string
	}
	var sessList []sessCand
	if c.app.Sessions != nil {
		for _, b := range c.app.Sessions.Brief() {
			sid := pyjson.Str(b.Value("id"))
			s, err := c.app.Sessions.Get(sid)
			if err != nil || c.app.Sessions.ProjectID(s) != p.ID() {
				continue
			}
			if c.app.Sessions.NudgeExcluded(s) {
				continue
			}
			owner, shared := c.app.Sessions.Owner(s)
			if !c.maySeeSession(p.ID(), owner, shared) {
				continue
			}
			isActive := c.app.Sessions.IsActive(s)
			if !isActive && !c.app.sessionWakeable(sid) {
				continue
			}
			title := strings.TrimSpace(strOrEmptyAny(b.Value("title")))
			if title == "" {
				title = shortSessionID(sid)
			}
			platform := strings.TrimSpace(strOrEmptyAny(b.Value("platform")))
			if platform == "" {
				platform = strings.TrimSpace(strOrEmptyAny(b.Value("agent")))
			}
			sessList = append(sessList, sessCand{
				id:       sid,
				title:    title,
				platform: platform,
				status:   strings.TrimSpace(strOrEmptyAny(b.Value("status"))),
				online:   isActive,
				lastAt:   strOrEmptyAny(b.Value("last_activity_at")),
			})
		}
	}
	sort.SliceStable(sessList, func(i, j int) bool {
		if sessList[i].online != sessList[j].online {
			return sessList[i].online
		}
		if sessList[i].lastAt != sessList[j].lastAt {
			return sessList[i].lastAt > sessList[j].lastAt
		}
		return sessList[i].id < sessList[j].id
	})
	for _, sc := range sessList {
		usedHandles[strings.ToLower(sc.id)] = true
		agents = append(agents, pyjson.NewObject(
			"handle", sc.id,
			"label", sc.title,
			"session", sc.id,
			"platform", sc.platform,
			"status", sc.status,
			"online", sc.online,
			"kind", "session",
		))
	}

	// 2. Online Presence agents and recent (7d) external agents seen on this project
	// (excluding duplicates already listed as ARK sessions).
	type extCand struct {
		actor      string
		tokenLabel string
		label      string
		hostName   string
		online     bool
		lastAt     string
	}
	extByActor := map[string]*extCand{}
	mergeExt := func(actor, tokenLabel, label, hostName string, online bool, lastAt string) {
		actor = strings.TrimSpace(actor)
		if !strings.HasPrefix(actor, "agent:") || strings.EqualFold(actor, "agent:api") {
			return
		}
		key := strings.ToLower(actor)
		cur := extByActor[key]
		if cur == nil {
			cur = &extCand{actor: actor}
			extByActor[key] = cur
		}
		if online {
			cur.online = true
		}
		if tokenLabel != "" && !strings.HasPrefix(strings.ToLower(tokenLabel), strings.ToLower(org.SessionTokenLabel)) && cur.tokenLabel == "" {
			cur.tokenLabel = tokenLabel
		}
		if label != "" && cur.label == "" {
			cur.label = label
		}
		if hostName != "" && cur.hostName == "" {
			cur.hostName = hostName
		}
		if lastAt > cur.lastAt {
			cur.lastAt = lastAt
		}
	}

	now := time.Now().UTC()
	since := now.Add(-agentSeenHideAfter)

	if c.app.Presence != nil {
		entries, _ := c.app.Presence.Snapshot(p.ID())
		for _, e := range entries {
			if e.Who.Session != "" || strings.HasPrefix(e.Actor, "task:") {
				continue
			}
			actor := e.Who.Agent
			if actor == "" {
				actor = e.Actor
			}
			hostName := ""
			if e.Who.Host != "" {
				hostName = c.app.knownHostName(p.ID(), e.Who.Host)
			}
			label := strings.TrimSpace(e.Label)
			if label == "" {
				label = agentLabel(actor)
			}
			mergeExt(actor, "", label, hostName, true, clock.Format(e.At))
		}
	}

	if viewer := c.actor(); viewer != "" {
		if seen, err := c.seenAgentsOf(p, viewer, since); err == nil {
			for _, a := range seen {
				c.app.noteHostName(p.ID(), a.Host, a.HostName)
				who := c.agentWho(p.ID(), a.Actor, store.Writer{AgentSession: a.AgentSession, Host: a.Host})
				mergeExt(a.Actor, strings.TrimSpace(a.Label), who.Label, strings.TrimSpace(a.HostName), a.online, a.LastSeen)
			}
		}
	}

	if writers, err := p.Store.SupportAgents(c.ctx, clock.Format(since), projectMentionsExtMaxItems); err == nil {
		for _, w := range writers {
			if strOrEmpty(w.Value("session_id")) != "" {
				continue // belongs to an ARK session, never list as external duplicate
			}
			actor := strOrEmpty(w.Value("actor"))
			host := strOrEmpty(w.Value("agent_host"))
			hostName := ""
			if host != "" {
				hostName = c.app.knownHostName(p.ID(), host)
			}
			who := c.agentWho(p.ID(), actor, store.Writer{AgentSession: strOrEmpty(w.Value("agent_session")), Host: host})
			mergeExt(actor, "", who.Label, hostName, false, strOrEmpty(w.Value("last_at")))
		}
	}

	extList := make([]*extCand, 0, len(extByActor))
	for _, e := range extByActor {
		extList = append(extList, e)
	}
	sort.SliceStable(extList, func(i, j int) bool {
		if extList[i].online != extList[j].online {
			return extList[i].online
		}
		if extList[i].lastAt != extList[j].lastAt {
			return extList[i].lastAt > extList[j].lastAt
		}
		return strings.ToLower(extList[i].actor) < strings.ToLower(extList[j].actor)
	})

	for _, e := range extList {
		cands := make([]string, 0, 4)
		if sub := agentSubName(e.actor); sub != "" {
			cands = append(cands, sub)
		} else if bare := strings.TrimPrefix(e.actor, "agent:"); bare != "" && !strings.EqualFold(bare, "api") {
			// Legacy server token with X-Agent-Name records "agent:<name>".
			// If bare is a member username (personal token without X-Agent-Name),
			// usedHandles already contains it so we fall through to tokenLabel/actor.
			cands = append(cands, bare)
		}
		cands = append(cands, e.tokenLabel, e.actor)
		handle := ""
		for _, cand := range cands {
			cand = strings.TrimSpace(cand)
			if validMentionHandle(cand) && !usedHandles[strings.ToLower(cand)] {
				handle = cand
				break
			}
		}
		if handle == "" {
			continue
		}
		usedHandles[strings.ToLower(handle)] = true
		label := e.label
		if label == "" {
			label = agentLabel(e.actor)
		}
		agents = append(agents, pyjson.NewObject(
			"handle", handle,
			"label", label,
			"actor", e.actor,
			"host_name", orNone(e.hostName),
			"online", e.online,
			"kind", "external",
		))
	}

	return pyjson.NewObject("users", users, "agents", agents, "me", c.actor()), nil
}

// canUserSeeSession mirrors reqCtx.maySeeSession for comment @s_<id> routing:
// a human author may only target their own sessions, shared sessions in the
// same project, or sessions they may view as a project admin.
func (a *App) canUserSeeSession(ctx context.Context, projectID, author, sessionID string) bool {
	if a.Sessions == nil || sessionID == "" {
		return false
	}
	s, err := a.Sessions.Get(sessionID)
	if err != nil {
		return false
	}
	sameProject := projectID == "" || a.Sessions.ProjectID(s) == projectID
	if a.Auth() == nil {
		return true
	}
	owner, shared := a.Sessions.Owner(s)
	if sameProject && shared {
		return true
	}
	user := strings.TrimPrefix(strings.TrimSpace(author), "human:")
	if user == "" {
		return false
	}
	if owner != "" && strings.EqualFold(owner, user) {
		return true
	}
	if !sameProject || a.Org == nil || projectID == "" {
		return false
	}
	perm, err := a.Org.ProjectPermission(ctx, user, projectID)
	return err == nil && sessions.CanView(owner, shared, user, perm == "admin")
}

// externalAgentHandleMatcher returns a fast lookup predicate for registered
// external agent handles in p whenever rows contains a human comment with '@',
// or nil when no '@' comment is present (zero overhead on normal batches).
func (a *App) externalAgentHandleMatcher(ctx context.Context, p *project.Project, rows []store.UpdateRow) func(string) bool {
	hasAt := false
	for _, r := range rows {
		if r.Action == "comment.create" && r.Comment != nil && !strings.HasPrefix(r.Comment.Author, "agent:") && strings.Contains(r.Comment.Body, "@") {
			hasAt = true
			break
		}
		if r.Action == "review.group.comment" && r.Detail != nil && pyjson.Str(r.Detail.Value("kind")) != "agent_reply" && strings.Contains(pyjson.Str(r.Detail.Value("body")), "@") {
			hasAt = true
			break
		}
	}
	if !hasAt || p == nil {
		return nil
	}
	humanNames := map[string]bool{}
	if a.Org != nil {
		if members, err := a.Org.Members(ctx); err == nil {
			for _, m := range members {
				if u := strings.ToLower(strings.TrimSpace(m.Str("username"))); u != "" {
					humanNames[u] = true
				}
			}
		}
	}
	handles := map[string]bool{}
	add := func(cand string) {
		cand = strings.TrimSpace(cand)
		lower := strings.ToLower(cand)
		if !validMentionHandle(cand) || humanNames[lower] || lower == "agent:api" ||
			strings.HasPrefix(lower, strings.ToLower(org.SessionTokenLabel)) ||
			strings.HasPrefix(lower, "ark session ") {
			return
		}
		handles[lower] = true
	}
	addActor := func(actor, tokenLabel string) {
		actor = strings.TrimSpace(actor)
		if !strings.HasPrefix(actor, "agent:") || strings.EqualFold(actor, "agent:api") {
			return
		}
		if sub := agentSubName(actor); sub != "" {
			add(sub)
		} else if bare := strings.TrimPrefix(actor, "agent:"); bare != "" {
			add(bare)
		}
		add(tokenLabel)
		add(actor)
	}
	if a.Presence != nil {
		entries, _ := a.Presence.Snapshot(p.ID())
		for _, e := range entries {
			if e.Who.Session != "" || strings.HasPrefix(e.Actor, "task:") {
				continue
			}
			actor := e.Who.Agent
			if actor == "" {
				actor = e.Actor
			}
			addActor(actor, "")
		}
	}
	since := clock.Format(time.Now().UTC().Add(-agentSeenHideAfter))
	if seen, err := p.Store.AgentsSeen(ctx, "", since, projectMentionsExtMaxItems); err == nil {
		for _, s := range seen {
			addActor(s.Actor, s.Label)
		}
	}
	if writers, err := p.Store.SupportAgents(ctx, since, projectMentionsExtMaxItems); err == nil {
		for _, w := range writers {
			if strOrEmpty(w.Value("session_id")) != "" {
				continue
			}
			addActor(strOrEmpty(w.Value("actor")), "")
		}
	}
	if len(handles) == 0 {
		return nil
	}
	return func(h string) bool {
		return handles[strings.ToLower(strings.TrimSpace(h))]
	}
}
