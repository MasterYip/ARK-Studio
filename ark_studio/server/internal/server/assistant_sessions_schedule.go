// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"

	"arkstudio/go/internal/platform/pyerr"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/schedules"
)

// scheduleSessionBridge builds a single-project SessionBridge scoped strictly
// to the scheduled task's saving owner (t.Owner), re-checking live project
// permissions & archived status on every call when auth is enabled.
// Because schedule summaries, proposals, and transcripts are visible to all
// project readers, auth-mode scheduled tasks only access shared=true sessions
// (never leaking t.Owner's private sessions into project-wide schedule logs).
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
		sharedOnly:    a.Auth() != nil,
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
