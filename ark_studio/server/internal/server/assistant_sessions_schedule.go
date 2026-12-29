// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"

	"arkstudio/go/internal/chat"
	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
)

// scheduleSessionBridge builds a single-project SessionBridge scoped strictly
// to the scheduled task's saving owner (t.Owner), re-checking live project
// permissions & archived status on every call when auth is enabled.
// Session visibility matches the interactive Assistant (D-0174 / T-1088):
//   - t.Owner's own sessions (private or shared)
//   - teammates' shared=true sessions when t.Owner is a project admin
//   - NEVER another account's private (shared=false) sessions.
//
// In auth mode ownerOnly=true marks the run private (owner_only: true) as soon
// as any non-shared session is touched, keeping run summaries, transcripts, and
// suggestions strictly visible only to t.Owner and omitting titles/excerpts
// from project-wide activity logs.
func (a *App) scheduleSessionBridge(p *project.Project, t schedules.Task, actor string) *assistantSessionBridge {
	if a == nil || a.Sessions == nil || p == nil {
		return nil
	}
	maxSend := t.MaxWrites
	if maxSend <= 0 || maxSend > assistantMsgMaxPerRun {
		maxSend = assistantMsgMaxPerRun
	}
	owner := strings.TrimSpace(t.Owner)
	return &assistantSessionBridge{
		app:           a,
		owner:         owner,
		actorLabel:    actor,
		hostHeader:    "",
		perRunMax:     maxSend,
		ownerOnly:     a.Auth() != nil,
		lockedProject: p.ID(),
		resolve: func(ctx context.Context, projectID, level string) (*project.Project, string, error) {
			pid := strings.TrimSpace(projectID)
			if pid != "" && pid != p.ID() {
				return nil, "", &pyerr.ValueError{Message: "Scheduled tasks can only access sessions in their own project."}
			}
			if level == "write" && p.Store.Archived() {
				return nil, "", &pyerr.ValueError{Message: "Project " + p.Name() + " is archived; scheduled tasks cannot message sessions in it."}
			}
			role := "admin"
			if a.Auth() != nil {
				if owner == "" {
					return nil, "", &pyerr.ValueError{Message: "Scheduled task has no authenticated owner."}
				}
				perm, err := a.Org.ProjectPermission(ctx, owner, p.ID())
				if err != nil {
					return nil, "", err
				}
				if perm == "" {
					return nil, "", &pyerr.ValueError{Message: "Scheduled task owner " + owner + " no longer has " + level + " access to this project."}
				}
				if level != "read" {
					caps, cerr := a.Org.ProjectCapabilities(ctx, owner, p.ID())
					if cerr != nil {
						return nil, "", cerr
					}
					if !caps.RunAgents {
						return nil, "", &pyerr.ValueError{Message: "Scheduled task owner " + owner + " no longer has run_agents access to this project."}
					}
				}
				role = perm
			}
			return p, role, nil
		},
	}
}

// scheduleSessionTools exposes the same 3 Agent Session patrol/messaging tools
// to Scheduled Assistant tasks. In suggest mode (dry run), message_agent_session
// is vetted via Check (DryRun: true) and recorded as a proposal rather than sent.
func scheduleSessionTools(ctx context.Context, a *App, p *project.Project, t schedules.Task, actor string) []chat.ExtraTool {
	tools, _ := scheduleSessionToolsWithBridge(ctx, a, p, t, actor)
	return tools
}

func scheduleSessionToolsWithBridge(ctx context.Context, a *App, p *project.Project, t schedules.Task, actor string) ([]chat.ExtraTool, *assistantSessionBridge) {
	bridge := a.scheduleSessionBridge(p, t, actor)
	if bridge == nil {
		return nil, nil
	}
	specs := map[string]*pyjson.Object{}
	for _, raw := range chat.SessionToolSpecs(false) {
		o, _ := raw.(*pyjson.Object)
		if o == nil {
			continue
		}
		fn, _ := o.Value("function").(*pyjson.Object)
		if fn != nil {
			specs[pyjson.Str(fn.Value("name"))] = o
		}
	}
	parseReq := func(args *pyjson.Object, dryRun bool) chat.SessionMessageReq {
		return chat.SessionMessageReq{
			ProjectID:   p.ID(),
			SessionID:   strings.TrimSpace(strOrEmptyAny(args.Value("session_id"))),
			Body:        strings.TrimSpace(strOrEmptyAny(args.Value("body"))),
			Kind:        strings.TrimSpace(strOrEmptyAny(args.Value("kind"))),
			UnitUID:     strings.TrimSpace(strOrEmptyAny(args.Value("unit"))),
			WakeStopped: pyjson.Truthy(args.Value("wake_stopped")),
			DryRun:      dryRun,
		}
	}
	return []chat.ExtraTool{
		{
			Name: "list_agent_sessions",
			Spec: specs["list_agent_sessions"],
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				return bridge.ListSessions(ctx, p.ID(), pyjson.Truthy(args.Value("include_stopped")))
			},
		},
		{
			Name: "get_agent_session_status",
			Spec: specs["get_agent_session_status"],
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				sid := strings.TrimSpace(strOrEmptyAny(args.Value("session_id")))
				n := int(int64Of(args.Value("tail_items")))
				return bridge.ReadSessionStatus(ctx, p.ID(), sid, n)
			},
		},
		{
			Name:  "message_agent_session",
			Spec:  specs["message_agent_session"],
			Write: true,
			Check: func(args *pyjson.Object) *pyjson.Object {
				out, err := bridge.SendSessionMessage(ctx, parseReq(args, true))
				if err != nil {
					return pyjson.NewObject("error", err.Error())
				}
				return out
			},
			Run: func(args *pyjson.Object) (*pyjson.Object, error) {
				return bridge.SendSessionMessage(ctx, parseReq(args, false))
			},
		},
	}, bridge
}
