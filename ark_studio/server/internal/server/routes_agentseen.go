// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Go only (D-0060): external agents are known from their first agent API
// call, not only from their first write or the first message to them.
//
// Every agent API request of a token agent ARK did not start (no task
// session, no session token, no checked X-ARK-Session) records the agent
// in the project's agent_seen table (store/agentseen.go), keyed by token,
// X-ARK-Host and X-ARK-Agent-Session, at most once per agentSeenWriteEvery
// per agent.  An in-memory hub per App keeps the wall-clock last call and
// the running long polls, so "online" (a long poll now, or a call within
// agentOnlineWindow) needs no database read.
//
// Readers:
//   - GET /api/agent-conversations appends the viewer's agents seen in the
//     last agentSeenHideAfter that no conversation covers yet (count 0), and
//     gives every conversation "online" and "last_seen".
//   - GET /api/project/support lists them on the Home card (online first).
//   - GET /api/events?presence=1 sends "event: agents" when one of the
//     viewer's agents appears or goes online or offline.

import (
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const (
	agentSeenWriteEvery  = 45 * time.Second   // database writes per agent at most this often
	agentOnlineWindow    = 2 * time.Minute    // an agent that called this recently is online
	agentSeenHideAfter   = 7 * 24 * time.Hour // agents without messages drop off the list after this
	agentSeenListLimit   = 20                 // conversation rows for agents without messages
	agentSeenPerProject  = 256                // agents kept in memory per project
	agentSeenSupportRows = 10                 // external agents on the Home card
)

// ------------------------------------------------------------------ hub

type seenEntry struct {
	owner     string
	lastSeen  time.Time
	lastWrite time.Time
	polling   int
	named     bool // the device name was looked up
}

func (e *seenEntry) online(now time.Time) bool {
	return e.polling > 0 || now.Sub(e.lastSeen) <= agentOnlineWindow
}

// agentSeenHub is the in-memory side of agent_seen.
type agentSeenHub struct {
	mu       sync.Mutex
	projects map[string]map[string]*seenEntry
	now      func() time.Time
}

var agentSeenHubs sync.Map // *App -> *agentSeenHub

func (a *App) agentSeen() *agentSeenHub {
	v, _ := agentSeenHubs.LoadOrStore(a, &agentSeenHub{projects: map[string]map[string]*seenEntry{}, now: time.Now})
	return v.(*agentSeenHub)
}

func (h *agentSeenHub) entries(projectID string) map[string]*seenEntry {
	m := h.projects[projectID]
	if m == nil {
		m = map[string]*seenEntry{}
		h.projects[projectID] = m
	}
	return m
}

// touch notes a call of agent a now.  write: the database row is due;
// changed: the agent is new here or was offline; lookup: its device name
// was not looked up yet.
func (h *agentSeenHub) touch(projectID string, a store.AgentSeen) (write, changed, lookup bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	m := h.entries(projectID)
	key := a.Key()
	e := m[key]
	if e == nil {
		if len(m) >= agentSeenPerProject {
			h.dropOldest(m, now)
		}
		e = &seenEntry{owner: a.Owner}
		m[key] = e
		write, changed = true, true
	} else {
		changed = !e.online(now)
		write = now.Sub(e.lastWrite) >= agentSeenWriteEvery
	}
	e.lastSeen = now
	if write {
		e.lastWrite = now
	}
	lookup = !e.named
	e.named = true
	return write, changed, lookup
}

// dropOldest forgets the agent seen longest ago (the database keeps it).
func (h *agentSeenHub) dropOldest(m map[string]*seenEntry, now time.Time) {
	oldest := ""
	var at time.Time
	for k, e := range m {
		if e.online(now) {
			continue
		}
		if oldest == "" || e.lastSeen.Before(at) {
			oldest, at = k, e.lastSeen
		}
	}
	if oldest != "" {
		delete(m, oldest)
	}
}

// writeFailed makes the next call write again.
func (h *agentSeenHub) writeFailed(projectID string, a store.AgentSeen) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if e := h.projects[projectID][a.Key()]; e != nil {
		e.lastWrite = time.Time{}
	}
}

// poll counts a running long poll of agent a (delta +1 or -1).
func (h *agentSeenHub) poll(projectID string, a store.AgentSeen, delta int) {
	h.mu.Lock()
	defer h.mu.Unlock()
	e := h.projects[projectID][a.Key()]
	if e == nil {
		return
	}
	e.polling = max(0, e.polling+delta)
	e.lastSeen = h.now()
}

// online reports whether agent a is online: from the hub when it saw the
// agent, else from the stored last call.
func (h *agentSeenHub) online(projectID string, a store.AgentSeen) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	if e := h.projects[projectID][a.Key()]; e != nil {
		return e.online(now)
	}
	t, err := time.Parse(time.RFC3339, a.LastSeen)
	return err == nil && now.Sub(t) <= agentOnlineWindow
}

// signature is the viewer's agents with their online state ("" viewer:
// every agent); it changes when one appears or goes on- or offline.
func (h *agentSeenHub) signature(projectID, viewer string) string {
	h.mu.Lock()
	defer h.mu.Unlock()
	now := h.now()
	parts := []string{}
	for k, e := range h.projects[projectID] {
		if viewer != "" && !strings.EqualFold(e.owner, viewer) {
			continue
		}
		mark := "0"
		if e.online(now) {
			mark = "1"
		}
		parts = append(parts, k+"="+mark)
	}
	sort.Strings(parts)
	return strings.Join(parts, "|")
}

// ------------------------------------------------------------ recording

// seenAgent is the request's agent as agent_seen records it; ok is false
// for requests that are not an external agent's (task agents, ARK session
// tokens and checked X-ARK-Session headers are ARK sessions, listed as
// such).
func (c *reqCtx) seenAgent() (store.AgentSeen, bool) {
	if c.task != nil {
		return store.AgentSeen{}, false
	}
	if id, _ := c.agentSessionLink(); id != "" {
		return store.AgentSeen{}, false
	}
	owner := c.actor()
	if owner == "" {
		return store.AgentSeen{}, false
	}
	w := c.agentWriter()
	a := store.AgentSeen{Owner: owner, Token: w.Token, Host: w.Host, AgentSession: w.AgentSession,
		Actor: agentActor(c.writeActor())}
	if c.token != nil {
		a.Label = pytext.Prefix(strOrEmptyAny(c.token.row.Get("label")), 80)
	}
	return a, true
}

// noteAgentSeen records the request's external agent in project p (errors
// are dropped: a failed note never fails the request).
func (c *reqCtx) noteAgentSeen(p *project.Project) {
	if p == nil {
		return
	}
	a, ok := c.seenAgent()
	if !ok {
		return
	}
	hub := c.app.agentSeen()
	write, changed, lookup := hub.touch(p.ID(), a)
	if write && !c.app.Cfg.ReadOnly { // a standby keeps the primary's rows (readonly.go)
		if lookup && a.Host != "" {
			a.HostName = c.deviceName(p, a.Host)
			c.app.noteHostName(p.ID(), a.Host, a.HostName) // agent labels (agent_labels.go)
		}
		if err := p.Store.NoteAgentSeen(c.ctx, a, clock.UTCNow()); err != nil {
			hub.writeFailed(p.ID(), a)
		}
	}
	if changed {
		invalidateSupportCache(c.app, p.ID())
	}
}

// pollingAgent counts the request's long poll as the agent's; the result
// ends it.
func (c *reqCtx) pollingAgent(p *project.Project) func() {
	a, ok := c.seenAgent()
	if !ok {
		return func() {}
	}
	hub := c.app.agentSeen()
	hub.poll(p.ID(), a, 1)
	return func() { hub.poll(p.ID(), a, -1) }
}

// deviceName is the name of the owner's setup device id ("" when unknown).
func (c *reqCtx) deviceName(p *project.Project, id string) string {
	v, err := c.setupViewer(p, nil, false)
	if err != nil {
		return ""
	}
	payload, err := c.setupPayloadFor(p, v, false)
	if err != nil || payload == nil {
		return ""
	}
	for _, d := range objectList(payload.Value("devices")) {
		if strOrEmpty(d.Value("id")) == id {
			return pytext.Prefix(strOrEmpty(d.Value("label")), 80)
		}
	}
	return ""
}

// invalidateSupportCache drops the kept /api/project/support answers of
// the project (an agent appeared or changed its online state).
func invalidateSupportCache(app *App, projectID string) {
	prefix := fmt.Sprintf("%p|%s|", app, projectID)
	supportCache.Range(func(k, _ any) bool {
		if s, ok := k.(string); ok && strings.HasPrefix(s, prefix) {
			supportCache.Delete(k)
		}
		return true
	})
}

// ------------------------------------------------------------ reading

type seenView struct {
	store.AgentSeen
	online bool
	target string
}

// seenAgentsOf lists owner's agents seen since `since`, latest first, with
// their online state and message target.
func (c *reqCtx) seenAgentsOf(p *project.Project, owner string, since time.Time) ([]seenView, error) {
	rows, err := p.Store.AgentsSeen(c.ctx, owner, clock.Format(since), store.MaxAgentsSeen)
	if err != nil {
		return nil, err
	}
	hub := c.app.agentSeen()
	out := make([]seenView, 0, len(rows))
	for _, r := range rows {
		out = append(out, seenView{AgentSeen: r, online: hub.online(p.ID(), r), target: seenTarget(r)})
	}
	return out, nil
}

// seenTarget is the message target (validMessageTarget) that reaches the
// agent: its device, else its name, else its token.
func seenTarget(a store.AgentSeen) string {
	_, name, named := strings.Cut(strings.TrimPrefix(a.Actor, "agent:"), "/")
	switch {
	case a.Host != "" && validMessageTarget("host:"+a.Host):
		return "host:" + a.Host
	case named && name != "" && pytext.Len(a.Actor) <= 110:
		return "actor:" + a.Actor
	case a.Token != "":
		return "token:" + a.Token
	}
	return "actor:" + a.Actor
}

// seenMatches reports whether a message to target reaches agent a (the
// rules of agentwatch.Viewer.MessageFor).
func seenMatches(target string, a store.AgentSeen) bool {
	switch {
	case target == "mine":
		return true
	case strings.HasPrefix(target, "token:"):
		return a.Token != "" && target[len("token:"):] == a.Token
	case strings.HasPrefix(target, "label:"):
		return a.Label != "" && strings.EqualFold(target[len("label:"):], a.Label)
	case strings.HasPrefix(target, "actor:"):
		return strings.EqualFold(target[len("actor:"):], a.Actor)
	case strings.HasPrefix(target, "host:"):
		return a.Host != "" && target[len("host:"):] == a.Host
	}
	return false
}

// mergeSeenConversations gives each conversation "online" and "last_seen"
// (of the agents its messages reach) and appends the agents no
// conversation reaches yet, one row per target: count 0, no last entry.
func mergeSeenConversations(list []any, seen []seenView) []any {
	covered := make([]bool, len(seen))
	for _, x := range list {
		conv := x.(*pyjson.Object)
		target := strOrEmpty(conv.Value("target"))
		online, last, hostName := false, "", ""
		for i, a := range seen {
			if !seenMatches(target, a.AgentSeen) {
				continue
			}
			if target != "mine" {
				covered[i] = true
			}
			online = online || a.online
			if a.LastSeen > last {
				last = a.LastSeen
			}
			if strings.HasPrefix(target, "host:") && hostName == "" {
				hostName = a.HostName
			}
		}
		conv.Set("online", online).Set("last_seen", orNone(last)).Set("host_name", orNone(hostName))
	}
	type row struct {
		obj    *pyjson.Object
		online bool
		last   string
		agents map[string]bool
	}
	var extra []*row
	byTarget := map[string]*row{}
	for i, a := range seen {
		if covered[i] {
			continue
		}
		r := byTarget[a.target]
		if r == nil {
			if len(extra) >= agentSeenListLimit {
				continue
			}
			r = &row{agents: map[string]bool{}, obj: pyjson.NewObject("target", a.target, "count", int64(0), "last_at", nil,
				"last", nil, "agents", []any{}, "unread", int64(0), "read_at", nil, "online", false, "last_seen", nil,
				"host_name", nil, "first_seen", a.FirstSeen)}
			byTarget[a.target] = r
			extra = append(extra, r)
		}
		r.agents[a.Actor] = true
		r.online = r.online || a.online
		if a.LastSeen > r.last {
			r.last = a.LastSeen
		}
		if a.HostName != "" && strings.HasPrefix(a.target, "host:") && r.obj.Value("host_name") == nil {
			r.obj.Set("host_name", a.HostName)
		}
		if a.FirstSeen < strOrEmpty(r.obj.Value("first_seen")) {
			r.obj.Set("first_seen", a.FirstSeen)
		}
	}
	sort.SliceStable(extra, func(i, j int) bool {
		if extra[i].online != extra[j].online {
			return extra[i].online
		}
		return extra[i].last > extra[j].last
	})
	for _, r := range extra {
		names := make([]string, 0, len(r.agents))
		for n := range r.agents {
			names = append(names, n)
		}
		sort.Strings(names)
		agents := make([]any, len(names))
		for i, n := range names {
			agents[i] = n
		}
		r.obj.Set("agents", agents).Set("online", r.online).Set("last_seen", orNone(r.last))
		list = append(list, r.obj)
	}
	return list
}

// orNone is nil for "".
func orNone(s string) any {
	if s == "" {
		return nil
	}
	return s
}
