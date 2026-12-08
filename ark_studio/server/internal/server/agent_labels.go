// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Agent names by session (Go only, 2026-11-30).  Every agent of a person
// writes as "agent:<person>" (or "agent:<person>/<name>"), so two sessions of
// the same person looked alike in presence, activity and comments.  An agent
// is now shown as "<Person>/<SessionShortName>":
//
//   ARK session          the session's title, at most agentShortRunes
//                        characters ("MasterYip/Android APK…"), else the
//                        short session id ("MasterYip/s_…a180a6")
//   own agent session    the agent's name or device and the end of its
//   (X-ARK-Agent-Session) session id ("MasterYip/lab-pc·a1b2")
//   device or token only the agent's name, device or personal token label
//                        ("MasterYip/lab-pc")
//   nothing known        as before ("MasterYip", "MasterYip/claude")
//
// Titles are read when a payload is built (sessions can be renamed), once
// per session and request.  Payloads carry the session ids next to the
// label ("session", "agent_session") because names can repeat.

import (
	"fmt"
	"strings"
	"sync"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/presence"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

// agentShortRunes is the longest session short name (fewer than 15).
const agentShortRunes = 14

// workedByLimit is the most sessions "worked_by" lists for a unit.
const workedByLimit = 8

// sessionBrief is what labels need of an ARK session.  title is "" when
// the viewer may not see the session (its short id names it then).
type sessionBrief struct {
	found     bool
	title     string
	owner     string
	projectID string
	active    bool
}

// sessionBriefOf reads a session's title, owner and state once per request.
// titles=false skips the title and the viewer check (inside a write).
func (c *reqCtx) sessionBriefOf(id string, titles bool) sessionBrief {
	key := id
	if !titles {
		key = "-" + id
	}
	if b, ok := c.sessBriefs[key]; ok {
		return b
	}
	var b sessionBrief
	if c.app.Sessions != nil && id != "" {
		if s, err := c.app.Sessions.Get(id); err == nil {
			b.found = true
			var shared bool
			b.owner, shared = c.app.Sessions.Owner(s)
			b.active = c.app.Sessions.IsActive(s)
			pid := c.app.Sessions.ProjectID(s)
			if titles && c.maySeeSession(pid, b.owner, shared) {
				b.title = strOr(c.app.Sessions.MetaValue(s, "title"))
				b.projectID = pid
			}
		}
	}
	if c.sessBriefs == nil {
		c.sessBriefs = map[string]sessionBrief{}
	}
	c.sessBriefs[key] = b
	return b
}

// maySeeSession is the session privacy rule (sessions.CanView) for the
// request's person: titles of private sessions of others stay hidden.
func (c *reqCtx) maySeeSession(projectID, owner string, shared bool) bool {
	if c.app.Auth() == nil || shared {
		return true
	}
	user := c.actor()
	if user == "" {
		return false
	}
	if owner != "" && strings.EqualFold(owner, user) {
		return true
	}
	if c.app.Org == nil || projectID == "" {
		return false
	}
	perm, err := c.app.Org.ProjectPermission(c.ctx, user, projectID)
	return err == nil && sessions.CanView(owner, shared, user, perm == "admin")
}

// shortSessionID is the start and end of a session id: "s_…a180a6".
func shortSessionID(id string) string {
	if len(id) <= 10 {
		return id
	}
	prefix := ""
	if strings.HasPrefix(id, "s_") {
		prefix = "s_"
	}
	return prefix + "…" + id[len(id)-6:]
}

// clipRunes keeps the first n characters of s, the last one "…" when cut.
func clipRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}

// sessionShortName is a session's short display name: its title, clipped,
// or its short id.
func sessionShortName(title, id string) string {
	title = strings.Join(strings.Fields(title), " ")
	if title == "" {
		return shortSessionID(id)
	}
	return clipRunes(title, agentShortRunes)
}

// agentPerson is the person of an "agent:..." actor: "agent:ana/claude" ->
// "ana", "agent:codex" -> "codex", "agent:api" -> "agent".
func agentPerson(actor string) string {
	person, _, _ := strings.Cut(strings.TrimPrefix(actor, "agent:"), "/")
	if person == "" || person == "api" {
		return "agent"
	}
	return person
}

// agentSubName is the agent's own name after the person ("" when none).
func agentSubName(actor string) string {
	_, name, _ := strings.Cut(strings.TrimPrefix(actor, "agent:"), "/")
	return name
}

// agentWho is an agent writer as people see it.
type agentWho struct {
	Key          string // unique per agent session (presence identity)
	Label        string // "Person/SessionShortName"
	Person       string
	Session      string // ARK session id
	AgentSession string // the agent's own session id
	Host         string // device id (X-ARK-Host)
}

// distinct reports whether the writer is told apart from the bare actor.
func (w agentWho) distinct(actor string) bool { return w.Key != actor }

// agentWho is the display identity of actor writing as w.
func (c *reqCtx) agentWho(projectID, actor string, w store.Writer) agentWho {
	return c.whoOf(projectID, actor, w, true)
}

// whoOf is agentWho; titles=false names ARK sessions by their short id
// (presence touches inside a write: GET /api/presence relabels them).
func (c *reqCtx) whoOf(projectID, actor string, w store.Writer, titles bool) agentWho {
	person := agentPerson(actor)
	who := agentWho{Key: actor, Label: agentLabel(actor), Person: person, Session: w.Session, AgentSession: w.AgentSession, Host: w.Host}
	name := agentSubName(actor)
	if name == "" && w.Host != "" {
		name = c.app.knownHostName(projectID, w.Host)
	}
	if name == "" && w.Token != "" && titles {
		name = c.tokenLabelOf(w.Token)
	}
	if name == "" {
		name = w.Host // the device id when it has no name
	}
	switch {
	case w.Session != "":
		who.Key = actor + "#" + w.Session
		b := c.sessionBriefOf(w.Session, titles)
		if b.owner != "" && person == "agent" {
			person, who.Person = b.owner, b.owner
		}
		who.Label = person + "/" + sessionShortName(b.title, w.Session)
	case w.AgentSession != "":
		who.Key = actor + "#" + w.AgentSession
		tail := w.AgentSession
		if len(tail) > 4 {
			tail = tail[len(tail)-4:]
		}
		short := "…" + tail
		if name != "" {
			short = clipRunes(name, agentShortRunes-len([]rune(tail))-1) + "·" + tail
		}
		who.Label = person + "/" + short
	case w.Host != "" || w.Token != "":
		who.Key = actor + "@" + w.Host
		if w.Host == "" {
			who.Key = actor + "~" + w.Token
		}
		if name != "" {
			who.Label = person + "/" + clipRunes(name, agentShortRunes)
		}
	}
	return who
}

// tokenLabelOf is the label of a personal agent token, once per request
// ("" for ARK session tokens and unknown ones).
func (c *reqCtx) tokenLabelOf(id string) string {
	if label, ok := c.tokenLabels[id]; ok {
		return label
	}
	label := ""
	if c.app.Org != nil {
		label = strings.TrimSpace(c.app.Org.AgentTokenLabel(c.ctx, id))
		if strings.HasPrefix(label, org.SessionTokenLabel) {
			label = ""
		}
	}
	if c.tokenLabels == nil {
		c.tokenLabels = map[string]string{}
	}
	c.tokenLabels[id] = label
	return label
}

// labelRow sets labelKey ("actor_label", "author_label", "by_label"),
// "session" and "agent_session" on o when actor is an agent told apart from
// its bare actor by w.  o's own "session" is replaced (it is w's).
func (c *reqCtx) labelRow(projectID string, o *pyjson.Object, actor, labelKey string, w store.Writer) {
	if o == nil || !strings.HasPrefix(actor, "agent:") {
		return
	}
	if who := c.agentWho(projectID, actor, w); who.distinct(actor) {
		setWho(o, labelKey, who)
	}
}

// labelWriterRow is labelRow for a row that carries its writer's keys
// itself (message replies, conversation items: store.WriterOf).
func (c *reqCtx) labelWriterRow(projectID string, o *pyjson.Object, actorKey, labelKey string) {
	if o == nil {
		return
	}
	c.labelRow(projectID, o, strOrEmpty(o.Value(actorKey)), labelKey, store.WriterOf(o))
}

// labelMessages labels the replies in the threads of message objects
// (store.messageObject): "author_label", "session", "agent_session".
func (c *reqCtx) labelMessages(projectID string, msgs ...any) {
	for _, m := range msgs {
		o, _ := m.(*pyjson.Object)
		if o == nil {
			continue
		}
		thread, _ := o.Value("thread").([]any)
		for _, e := range thread {
			r, _ := e.(*pyjson.Object)
			c.labelWriterRow(projectID, r, "by", "author_label")
		}
	}
}

// presenceWho is the presence form of who.
func (w agentWho) presenceWho(actor string) presence.Who {
	return presence.Who{Agent: actor, Person: w.Person, Session: w.Session, AgentSession: w.AgentSession, Host: w.Host}
}

// setWho adds the label and the session ids to an agent row under the
// given label key ("actor_label", "author_label", "label").
func setWho(o *pyjson.Object, labelKey string, w agentWho) {
	o.Set(labelKey, w.Label).Set("session", orNone(w.Session)).Set("agent_session", orNone(w.AgentSession))
}

// ---------------------------------------------------------- device names

// Device names of agents' X-ARK-Host ids, as the agent-seen lookup found
// them (routes_agentseen.go): labels must not build the setup payload.
var hostNames sync.Map // "<app ptr>|<project>|<host>" -> name

func hostNameKey(a *App, projectID, host string) string {
	return fmt.Sprintf("%p|%s|%s", a, projectID, host)
}

func (a *App) noteHostName(projectID, host, name string) {
	if host != "" && name != "" {
		hostNames.Store(hostNameKey(a, projectID, host), name)
	}
}

func (a *App) knownHostName(projectID, host string) string {
	if v, ok := hostNames.Load(hostNameKey(a, projectID, host)); ok {
		return v.(string)
	}
	return ""
}

// ------------------------------------------------------- unit payloads

// labelActivity gives agent activity rows whose writer is known
// "actor_label", "session" and "agent_session".
func (c *reqCtx) labelActivity(projectID string, items []any) {
	for _, x := range items {
		o, _ := x.(*pyjson.Object)
		if o == nil {
			continue
		}
		actor := strOrEmpty(o.Value("actor"))
		if !strings.HasPrefix(actor, "agent:") {
			continue
		}
		d, _ := o.Value("detail").(*pyjson.Object)
		if who := c.agentWho(projectID, actor, store.WriterOf(d)); who.distinct(actor) {
			setWho(o, "actor_label", who)
		}
	}
}

// labelComments gives agent comments whose writer is known "author_label",
// "session" and "agent_session" (from the comment.create rows in writes).
func (c *reqCtx) labelComments(projectID string, comments []any, writes []store.AgentWrite) {
	byComment := map[int64]store.AgentWrite{}
	for _, w := range writes {
		if w.Action != "comment.create" || w.Detail == nil {
			continue
		}
		if id, ok := w.Detail.Value("comment_id").(int64); ok {
			if _, seen := byComment[id]; !seen { // writes are latest first
				byComment[id] = w
			}
		}
	}
	for _, x := range comments {
		o, _ := x.(*pyjson.Object)
		if o == nil {
			continue
		}
		author := strOrEmpty(o.Value("author"))
		id, _ := o.Value("id").(int64)
		w, ok := byComment[id]
		if !strings.HasPrefix(author, "agent:") || !ok {
			continue
		}
		if who := c.agentWho(projectID, author, w.Writer); who.distinct(author) {
			setWho(o, "author_label", who)
		}
	}
}

// workedBy lists the agent sessions that wrote the unit or are on it now,
// latest first: who they are, their last action and whether the session
// still runs ("running", "finished", "external", "unknown").
func (c *reqCtx) workedBy(p *project.Project, unitID int64, writes []store.AgentWrite) []any {
	out := []any{}
	byKey := map[string]*pyjson.Object{}
	add := func(actor string, who agentWho) *pyjson.Object {
		if o := byKey[who.Key]; o != nil {
			return o
		}
		if len(out) >= workedByLimit {
			return nil
		}
		status := "external"
		if who.Session != "" {
			b := c.sessionBriefOf(who.Session, false)
			switch {
			case !b.found:
				status = "unknown"
			case b.active:
				status = "running"
			default:
				status = "finished"
			}
		}
		o := pyjson.NewObject("actor", actor, "person", who.Person, "label", who.Label,
			"session", orNone(who.Session), "agent_session", orNone(who.AgentSession), "status", status,
			"last_action", nil, "at", nil, "writes", int64(0), "present", nil)
		byKey[who.Key] = o
		out = append(out, o)
		return o
	}
	if c.app.Presence != nil {
		entries, _ := c.app.Presence.Snapshot(p.ID())
		for _, e := range entries {
			if e.Unit != unitID || !strings.HasPrefix(e.Who.Agent, "agent:") && !strings.HasPrefix(e.Actor, "agent:") {
				continue
			}
			actor := e.Who.Agent
			if actor == "" {
				actor = e.Actor
			}
			who := c.agentWho(p.ID(), actor, store.Writer{Session: e.Who.Session, AgentSession: e.Who.AgentSession, Host: e.Who.Host})
			who.Key = e.Actor
			if o := add(actor, who); o != nil {
				o.Set("present", e.State)
			}
		}
	}
	for _, w := range writes {
		who := c.agentWho(p.ID(), w.Actor, w.Writer)
		o := add(w.Actor, who)
		if o == nil {
			continue
		}
		if o.Value("at") == nil {
			o.Set("last_action", w.Action).Set("at", w.At)
		}
		n, _ := o.Value("writes").(int64)
		o.Set("writes", n+1)
	}
	return out
}

// unitSubmitter resolves the primary submitter/author of a unit for Web/Desktop
// cards and the Inspector (T-0486): latest review-submitting agent write, else
// latest primary agent write (create/update), else latest agent write, else the
// human creator from activity.
func (c *reqCtx) unitSubmitter(p *project.Project, unit *pyjson.Object, writes []store.AgentWrite) *pyjson.Object {
	isReviewWrite := func(w store.AgentWrite) bool {
		if w.Action == "unit.needs" || w.Action == "review.create" {
			return true
		}
		if w.Action == "unit.update" && w.Detail != nil {
			if st, ok := w.Detail.Value("status").(*pyjson.Object); ok && strOr(st.Value("to")) == "review" {
				return true
			}
			if w.Detail.Has("review_note") {
				return true
			}
		}
		return false
	}
	var picked *store.AgentWrite
	for i := range writes {
		if isReviewWrite(writes[i]) {
			picked = &writes[i]
			break
		}
	}
	if picked == nil {
		for i := range writes {
			if writes[i].Action == "unit.update" || writes[i].Action == "unit.create" {
				picked = &writes[i]
				break
			}
		}
	}
	if picked == nil && len(writes) > 0 {
		picked = &writes[0]
	}
	if picked != nil {
		who := c.agentWho(p.ID(), picked.Actor, picked.Writer)
		sessProj := ""
		if who.Session != "" {
			sessProj = c.sessionBriefOf(who.Session, true).projectID
		}
		return pyjson.NewObject(
			"actor", picked.Actor,
			"label", who.Label,
			"person", who.Person,
			"session", orNone(who.Session),
			"session_project", orNone(sessProj),
			"agent_session", orNone(who.AgentSession),
			"is_agent", true,
		)
	}
	items, _ := unit.Value("activity").([]any)
	fallbackActor := ""
	for _, x := range items {
		o, _ := x.(*pyjson.Object)
		if o == nil {
			continue
		}
		actor := strOr(o.Value("actor"))
		if actor == "" || strings.HasPrefix(strings.ToLower(actor), "system") {
			continue
		}
		if strOr(o.Value("action")) == "unit.create" {
			fallbackActor = actor
			break
		}
		if fallbackActor == "" {
			fallbackActor = actor
		}
	}
	if fallbackActor == "" {
		return nil
	}
	label := strings.TrimPrefix(fallbackActor, "human:")
	if label == "ui" {
		label = fallbackActor
	}
	return pyjson.NewObject(
		"actor", fallbackActor,
		"label", label,
		"person", strings.TrimPrefix(fallbackActor, "human:"),
		"session", nil,
		"session_project", nil,
		"agent_session", nil,
		"is_agent", false,
	)
}

// labelUnit labels the agent rows of a unit payload (activity, comments),
// resolves "submitter", and, for agents (worked=true), adds "worked_by".
// Errors leave the payload as it was.
func (c *reqCtx) labelUnit(p *project.Project, unit *pyjson.Object, worked bool) {
	if unit == nil || p == nil {
		return
	}
	id, _ := unit.Value("id").(int64)
	writes, err := p.Store.UnitAgentWrites(c.ctx, id, 400)
	if err != nil {
		return
	}
	if items, ok := unit.Value("activity").([]any); ok {
		c.labelActivity(p.ID(), items)
	}
	if items, ok := unit.Value("comments").([]any); ok {
		c.labelComments(p.ID(), items, writes)
	}
	if sub := c.unitSubmitter(p, unit, writes); sub != nil {
		unit.Set("submitter", sub)
	}
	if worked {
		unit.Set("worked_by", c.workedBy(p, id, writes))
	}
}

// labelCommentList labels a comment list of one unit (GET .../comments).
func (c *reqCtx) labelCommentList(p *project.Project, comments []any) {
	if p == nil || len(comments) == 0 {
		return
	}
	first, _ := comments[0].(*pyjson.Object)
	if first == nil {
		return
	}
	id, _ := first.Value("unit_id").(int64)
	writes, err := p.Store.UnitAgentWrites(c.ctx, id, 400)
	if err == nil {
		c.labelComments(p.ID(), comments, writes)
	}
}

// updateWorkedByUnits is the most units of one update batch that get
// "worked_by" (one index read each).
const updateWorkedByUnits = 20

// labelUpdateItems gives update feed items (GET /api/agent/v1/updates) of
// agent writes "actor_label", "session" and "agent_session", and items on
// a unit the unit's "worked_by", so an agent sees who else works there.
func (c *reqCtx) labelUpdateItems(p *project.Project, rows []store.UpdateRow, items []*pyjson.Object) {
	if len(items) == 0 {
		return
	}
	byID := map[string]store.UpdateRow{}
	for _, r := range rows {
		byID["a"+pyjson.Str(r.ID)] = r
	}
	worked := map[int64][]any{}
	for _, it := range items {
		r, ok := byID[strOrEmpty(it.Value("id"))]
		if !ok {
			continue
		}
		if strings.HasPrefix(r.Actor, "agent:") {
			if who := c.agentWho(p.ID(), r.Actor, store.WriterOf(r.Detail)); who.distinct(r.Actor) {
				setWho(it, "actor_label", who)
			}
		}
		if r.UnitID == 0 {
			continue
		}
		list, done := worked[r.UnitID]
		if !done {
			if len(worked) >= updateWorkedByUnits {
				continue
			}
			writes, err := p.Store.UnitAgentWrites(c.ctx, r.UnitID, 100)
			if err != nil {
				continue
			}
			list = c.workedBy(p, r.UnitID, writes)
			worked[r.UnitID] = list
		}
		if len(list) > 0 {
			it.Set("worked_by", list)
		}
	}
}

// labelOverview labels the agent rows of the Home overview: recent
// activity ("actor_label") and the agents that wrote ("label").  The store
// keeps the overview cached and its copy is shallow, so labelled rows are
// copies.
func (c *reqCtx) labelOverview(projectID string, data *pyjson.Object) {
	if data == nil {
		return
	}
	copyAgentRows := func(items []any) []any {
		out := make([]any, len(items))
		for i, x := range items {
			if o, _ := x.(*pyjson.Object); o != nil && strings.HasPrefix(strOrEmpty(o.Value("actor")), "agent:") {
				x = o.Copy()
			}
			out[i] = x
		}
		return out
	}
	if items, ok := data.Value("activity").([]any); ok {
		items = copyAgentRows(items)
		c.labelActivity(projectID, items)
		data.Set("activity", items)
	}
	if agents, ok := data.Value("agents").(*pyjson.Object); ok {
		recent, _ := agents.Value("recent").([]any)
		recent = copyAgentRows(recent)
		for _, x := range recent {
			o, _ := x.(*pyjson.Object)
			c.labelWriterRow(projectID, o, "actor", "label")
		}
		data.Set("agents", agents.Copy().Set("recent", recent))
	}
}
