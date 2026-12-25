// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Agent presence (Go only, T-0043): which agent is on which node, live.
// internal/presence holds the entries (memory only); this file feeds it and
// serves it.
//
//   implicit   every activity row an agent's write logs (create, update,
//              status, comment, media, link, history) and every single-unit
//              read through the agent API (GET /api/agent/v1/units/{id},
//              GET /api/task-agent/v1/units/{id}) moves the agent's cursor
//              there (30 s)
//   POST /api/agent/v1/presence {"unit", "state": "working"|"done", "note"?}
//              an agent announces what it works on (5 min unless refreshed)
//   GET  /api/presence
//              the project's live entries (project members, read access)
//   GET  /api/events?presence=1
//              the event stream adds "event: presence" frames with the same
//              payload, at most 4 per second per project; without the
//              parameter the stream is unchanged
//
// Only agents are tracked: agent tokens, personal agent tokens (with or
// without X-Agent-Name) and task agents.  People's own edits are not.

import (
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
	"arkstudio/go/internal/platform/clock"
	"arkstudio/go/internal/presence"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/sessions"
	"arkstudio/go/internal/store"
)

const (
	presencePath         = "/api/presence"
	presenceAnnouncePath = "/api/agent/v1/presence"
)

// presenceRoutesGoOnly are the Go-only ids of this file (GoOnlyRoutes).
var presenceRoutesGoOnly = []PortedRoute{
	{"goonly:exact:" + presencePath, "GET,HEAD"},
	{"goonly:exact:" + presenceAnnouncePath, "POST"},
}

// agentLabel is the display hierarchy of an "agent:..." actor:
// "agent:MasterYip/视频字体" -> "MasterYip/视频字体", "agent:codex" -> "codex".
func agentLabel(actor string) string {
	name := strings.TrimPrefix(actor, "agent:")
	if name == "" || name == "api" {
		return "agent"
	}
	return name
}

// presenceColorKey keeps sub-agents visually grouped under their parent while
// preserving the full actor as the identity used for entries and aggregation.
func presenceColorKey(actor string) string {
	if i := strings.IndexByte(actor, '/'); i > 0 {
		return actor[:i]
	}
	return actor
}

// taskPresenceActor is a task agent's identity and label: the session's
// person and short name (agent_labels.go).
func (c *reqCtx) taskPresenceActor(s *sessions.Session) (string, string, presence.Who) {
	b := c.sessionBriefOf(s.ID, true)
	person := b.owner
	if person == "" {
		person = strOr(c.app.Sessions.MetaValue(s, "agent"))
	}
	if person == "" {
		person = "task"
	}
	return "task:" + s.ID, person + "/" + sessionShortName(b.title, s.ID), presence.Who{Agent: "task:" + s.ID, Person: person, Session: s.ID}
}

// presenceTouch is the request's agent as a presence touch (Actor "" for
// people): one identity, label and colour per agent session.
func (c *reqCtx) presenceTouch(projectID string) presence.Touch {
	if c.task != nil {
		actor, label, who := c.taskPresenceActor(c.task)
		return presence.Touch{Actor: actor, Label: label, ColorKey: actor, Who: who}
	}
	actor := c.writeActor()
	if !strings.HasPrefix(actor, "agent:") {
		return presence.Touch{}
	}
	return c.agentTouch(projectID, actor, c.agentSelf())
}

// agentTouch is the presence touch of actor writing as w.
func (c *reqCtx) agentTouch(projectID, actor string, w store.Writer) presence.Touch {
	who := c.whoOf(projectID, actor, w, false)
	color := presenceColorKey(actor)
	if who.distinct(actor) {
		color = who.Key // two sessions of one person: two colours
	}
	return presence.Touch{Actor: who.Key, Label: who.Label, ColorKey: color, Who: who.presenceWho(actor)}
}

// presenceAction is the short action of an activity row.
func presenceAction(ev store.ActivityEvent) string {
	switch {
	case ev.Status != "":
		return "status"
	case strings.HasPrefix(ev.Action, "comment."):
		return "comment"
	case strings.HasPrefix(ev.Action, "media."):
		return "media"
	case strings.HasPrefix(ev.Action, "link."):
		return "link"
	}
	if i := strings.IndexByte(ev.Action, '.'); i >= 0 {
		return ev.Action[i+1:]
	}
	return ev.Action
}

// observeActivity is the request's store activity observer: every write
// names the project's latest writer, and an agent's write moves its
// presence cursor to the unit.
func (c *reqCtx) observeActivity(ev store.ActivityEvent) {
	p := c.routeProject
	if p == nil {
		p = c.project
	}
	if p == nil {
		return
	}
	// Go only: the project picker's "updated by" (project_people.go).
	c.app.noteWriter(p.ID(), c.actor(), ev.Actor, c.agentSelf())
	if c.app.Sessions != nil {
		sid, _ := c.agentSessionLink()
		c.observed = append(c.observed, observedActivity{project: p, event: ev, session: sid})
	}
	if c.app.Presence == nil || ev.Unit == 0 || !strings.HasPrefix(ev.Actor, "agent:") {
		return
	}
	t := c.agentTouch(p.ID(), ev.Actor, c.agentSelf())
	t.Unit, t.UID, t.Title, t.Action = ev.Unit, ev.UID, ev.Title, presenceAction(ev)
	c.app.Presence.Record(p.ID(), t)
}

// presenceRead notes an agent's read of one unit.
func (c *reqCtx) presenceRead(p *project.Project, unit *pyjson.Object, task *sessions.Session) {
	if c.app.Presence == nil || unit == nil || c.r.Method != "GET" {
		return
	}
	t := c.presenceTouch(p.ID())
	if task != nil {
		actor, label, who := c.taskPresenceActor(task)
		t = presence.Touch{Actor: actor, Label: label, ColorKey: actor, Who: who}
	}
	if t.Actor == "" {
		return
	}
	t.Unit, _ = unit.Value("id").(int64)
	t.UID, _ = unit.Value("uid").(string)
	t.Title, _ = unit.Value("title").(string)
	t.Action = "read"
	c.app.Presence.Record(p.ID(), t)
}

// presencePayload is the project's presence as GET /api/presence and the
// presence event send it.
func (c *reqCtx) presencePayload(projectID string) *pyjson.Object {
	entries, _ := c.app.Presence.Snapshot(projectID)
	items := make([]any, 0, len(entries))
	c.sessBriefs = nil // titles as they are now (a stream sends many payloads)
	for _, e := range entries {
		if e.Who.Session != "" || e.Who.AgentSession != "" {
			// Session titles as this viewer may see them, renamed or not.
			if strings.HasPrefix(e.Actor, "task:") {
				e.Label = e.Who.Person + "/" + sessionShortName(c.sessionBriefOf(e.Who.Session, true).title, e.Who.Session)
			} else {
				e.Label = c.agentWho(projectID, e.Who.Agent, store.Writer{Session: e.Who.Session, AgentSession: e.Who.AgentSession, Host: e.Who.Host}).Label
			}
		}
		item := pyjson.NewObject("actor", e.Actor, "label", e.Label, "color_actor", e.ColorKey, "color_key", e.ColorKey, "kind", e.Kind, "state", e.State,
			"unit", e.Unit, "uid", e.UID, "title", e.Title, "action", e.Action, "note", e.Note,
			"at", clock.Format(e.At), "expires_at", clock.Format(e.Expires))
		// Who is behind the agent (agent_labels.go): names can repeat, so
		// the session ids travel with the label.
		item.Set("agent", orNone(e.Who.Agent)).Set("person", orNone(e.Who.Person)).
			Set("session", orNone(e.Who.Session)).Set("agent_session", orNone(e.Who.AgentSession))
		items = append(items, item)
	}
	return pyjson.NewObject("project", projectID, "entries", items, "now", clock.Format(c.app.Presence.Now()),
		"ttl", pyjson.NewObject("cursor", int64(c.app.Presence.CursorTTL.Seconds()),
			"working", int64(c.app.Presence.WorkingTTL.Seconds())))
}

// presenceGet is GET /api/presence.
func (c *reqCtx) presenceGet() error {
	p, err := c.require("read")
	if err != nil {
		return err
	}
	c.ok(c.presencePayload(p.ID()))
	return nil
}

// presenceAnnounce is POST /api/agent/v1/presence.
func (c *reqCtx) presenceAnnounce(body *pyjson.Object) error {
	if err := c.requireAgent(); err != nil {
		return err
	}
	p, err := c.require("read")
	if err != nil {
		return err
	}
	state := pytext.Strip(strOrEmptyAny(body.Value("state")))
	if state == "" {
		state = presence.StateWorking
	}
	if state != presence.StateWorking && state != "done" {
		return apiErr(400, `state must be "working" or "done"`, "PRESENCE_STATE")
	}
	ref := pytext.Strip(strOrEmptyAny(body.Value("unit")))
	if n, ok := body.Value("unit").(int64); ok {
		ref = pyjson.Str(n)
	}
	if ref == "" && state == presence.StateWorking {
		return apiErr(400, "unit is required", "PRESENCE_UNIT")
	}
	t := c.presenceTouch(p.ID())
	if t.Actor == "" {
		t = presence.Touch{Actor: "agent:api", Label: "agent", ColorKey: "agent:api"}
	}
	t.Note = pytext.Strip(strOrEmptyAny(body.Value("note")))
	if ref != "" {
		id, uid, title, err := p.Store.UnitBrief(c.ctx, ref)
		if err != nil {
			if _, missing := err.(*store.Error); missing {
				return apiErr(404, "unit not found: "+ref, "UNIT_NOT_FOUND")
			}
			return err
		}
		t.Unit, t.UID, t.Title = id, uid, title
	}
	c.app.Presence.Announce(p.ID(), t, state)
	if state == "done" {
		c.autoReleasePresenceDone(p, t.UID, body, t.Actor) // routes_checkout.go (T-0759)
	}
	c.ok(c.presencePayload(p.ID()))
	return nil
}
