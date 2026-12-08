// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package chat

// Assistant Agent Session patrol & messaging tools (T-0363):
//   - list_agent_sessions      (read)  discover live/wakeable ARK agent sessions
//   - get_agent_session_status (read)  inspect a session's status and compact tail
//   - message_agent_session    (write) send a controlled check-in/patrol/instruction
//
// The actual session lookup, ownership enforcement, rate-limiting, secret
// redaction, delivery (Steer / ContinueSession) and activity auditing are
// supplied by internal/server via the SessionBridge interface on Env.

import (
	"context"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/compat/pytext"
)

// SessionMessageReq describes one Assistant -> Agent session message.
type SessionMessageReq struct {
	ProjectID   string
	SessionID   string
	Body        string
	Kind        string // "patrol" | "message" | "handoff" | "fyi"
	UnitUID     string
	WakeStopped bool
	DryRun      bool // validate permissions/target/body without delivering or counting quota
}

// SessionBridge lets the Assistant inspect and message ARK agent sessions
// within the caller's authorized scope.
type SessionBridge interface {
	ListSessions(ctx context.Context, projectID string, includeStopped bool) (*pyjson.Object, error)
	ReadSessionStatus(ctx context.Context, projectID, sessionID string, tailItems int) (*pyjson.Object, error)
	SendSessionMessage(ctx context.Context, req SessionMessageReq) (*pyjson.Object, error)
}

func boolean() *pyjson.Object { return pyjson.NewObject("type", "boolean") }

// SessionToolSpecs returns the OpenAI-style function tool schemas for Agent
// session discovery, status inspection, and controlled messaging.
// When scoped is true, each tool accepts an optional "project" argument.
func SessionToolSpecs(scoped bool) []any {
	props := func(kv ...any) *pyjson.Object {
		o := pyjson.NewObject(kv...)
		if scoped {
			o.Set("project", projectParam())
		}
		return o
	}
	read, write := "", ""
	if scoped {
		read = " Uses the current project unless project names another one you can read (or omit project on get_agent_session_status to resolve by session_id across accessible projects)."
		write = " Uses the current project unless project names another one you can write (or omit project to auto-resolve the session's project across accessible projects)."
	}
	kinds := enum([]any{"patrol", "message", "handoff", "fyi"})
	listProps := props("include_stopped", boolean())
	listDesc := "List visible ARK agent sessions in this project (your own sessions, plus teammates' shared=true sessions when you are a project admin; returns id, title, owner, shared, platform, model, status, turn_state, active, standby, wakeable, manually_stopped, task_ref, last_activity_at, subagents_running, bg_tasks_running, stalled). Manually stopped or closed sessions (manually_stopped=true) are automatically excluded from patrol; normal finished turns remain in standby. Call this first before patrolling or messaging agents."
	if scoped {
		listProps.Set("all_projects", boolean())
		listDesc += " Pass all_projects=true (or project=\"all\") to list sessions across all accessible projects, or pass project to inspect a specific project."
	}
	return []any{
		fnSpec("list_agent_sessions", listDesc, params(listProps)),
		fnSpec("get_agent_session_status",
			"Read a compact status summary and recent tail items for one ARK agent session (busy subagents/bg tasks, pending approvals, errors, recent replies/tools) so you can inspect progress before deciding whether to message it."+read,
			params(props("session_id", str(), "tail_items", integer(1, 20)), "session_id")),
		fnSpec("message_agent_session",
			"Send a controlled message or patrol check-in to an authorized ARK agent session (your own session, or a teammate's shared=true session in the target project if you are a project admin; private sessions of other users are never allowed). Manually stopped or closed sessions (manually_stopped=true) are never patrolled or woken. Active sessions receive it via steer (runs now if idle, queues if busy); standby sessions whose process exited cleanly are NOT woken unless wake_stopped=true and resumable. Never include secrets."+write,
			params(props(
				"session_id", str(),
				"body", str(),
				"kind", kinds,
				"unit", str(),
				"wake_stopped", boolean(),
			), "session_id", "body")),
	}
}

func (e *Env) listAgentSessions(t *Target, args *pyjson.Object) (*pyjson.Object, error) {
	if e.Sessions == nil {
		return nil, valueErr("Agent sessions are not available in this Assistant context.")
	}
	includeStopped := pyjson.Truthy(args.Value("include_stopped"))
	if t == nil {
		if e.Scope == nil {
			return nil, valueErr("Only the current project is available here.")
		}
		return e.Sessions.ListSessions(e.Ctx, "all", includeStopped)
	}
	out, err := e.Sessions.ListSessions(e.Ctx, t.Ref.ID, includeStopped)
	if err != nil {
		return nil, err
	}
	return e.withProject(t, out), nil
}

func (e *Env) getAgentSessionStatus(t *Target, args *pyjson.Object) (*pyjson.Object, error) {
	if e.Sessions == nil {
		return nil, valueErr("Agent sessions are not available in this Assistant context.")
	}
	sid := pytext.Strip(orEmpty(args.Value("session_id")))
	if sid == "" {
		return nil, valueErr("session_id is required")
	}
	tailN, err := intArg(args.Value("tail_items"), 6)
	if err != nil {
		return nil, err
	}
	pid := ""
	if t != nil {
		pid = t.Ref.ID
	}
	out, err := e.Sessions.ReadSessionStatus(e.Ctx, pid, sid, int(clampInt(tailN, 1, 20)))
	if err != nil {
		return nil, err
	}
	if t != nil {
		return e.withProject(t, out), nil
	}
	return out, nil
}

func (e *Env) messageAgentSession(t *Target, args *pyjson.Object) (*pyjson.Object, error) {
	if e.Sessions == nil {
		return nil, valueErr("Agent sessions are not available in this Assistant context.")
	}
	sid := pytext.Strip(orEmpty(args.Value("session_id")))
	if sid == "" {
		return nil, valueErr("session_id is required")
	}
	body := pytext.Strip(orEmpty(args.Value("body")))
	if body == "" {
		return nil, valueErr("body is required")
	}
	pid := ""
	if t != nil {
		pid = t.Ref.ID
	}
	req := SessionMessageReq{
		ProjectID:   pid,
		SessionID:   sid,
		Body:        body,
		Kind:        pytext.Strip(orEmpty(args.Value("kind"))),
		UnitUID:     pytext.Strip(orEmpty(args.Value("unit"))),
		WakeStopped: pyjson.Truthy(args.Value("wake_stopped")),
	}
	out, err := e.Sessions.SendSessionMessage(e.Ctx, req)
	if err != nil {
		return nil, err
	}
	if t != nil {
		return e.withProject(t, out), nil
	}
	return out, nil
}
