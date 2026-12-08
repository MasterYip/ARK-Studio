// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Archived projects (Go only, 2026-11-30; store/archived.go).  The user:
// "提供一个归档项目的设置".
//
//   POST /api/project/archive    archive the open project
//   POST /api/project/unarchive  make it writable again
//
// Both need a project admin (organization admins are admins of every
// project) and are written to the organization audit log and the project's
// activity.  An archived project keeps all its data and stays readable:
// require() refuses every write to it with 409 PROJECT_ARCHIVED (units,
// links, comments, media, settings, the agent API, Assistant chat, session
// launches and messages), except unarchiving, deleting the project and
// stopping, closing or archiving its agent sessions.  Archiving closes the
// project's running ARK agent sessions; the scheduler and the session
// nudger skip archived projects.  Project lists carry "archived": true so
// the project picker can keep archived projects apart.

import (
	"context"
	"net/http"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/project"
	"arkstudio/go/internal/store"
)

const (
	projectArchivePath   = "/api/project/archive"
	projectUnarchivePath = "/api/project/unarchive"
)

var projectArchiveGoOnly = []PortedRoute{
	{"goonly:exact:" + projectArchivePath, "POST"},
	{"goonly:exact:" + projectUnarchivePath, "POST"},
}

func init() { GoOnlyRoutes = append(GoOnlyRoutes, projectArchiveGoOnly...) }

const projectArchivedMessage = "This project is archived and read-only. A project admin can unarchive it in Settings."

// archivedWriteAllowed are the writes an archived project still accepts.
func archivedWriteAllowed(method, path string) bool {
	switch {
	case path == projectArchivePath || path == projectUnarchivePath:
		return true
	case method == http.MethodDelete && path == "/api/project":
		return true
	case method == http.MethodPost && (reSessStop.MatchString(path) || reSessArchive.MatchString(path)):
		return true
	case method == http.MethodPatch && reAgentSession.MatchString(path): // close or rename a session
		return true
	}
	return false
}

// refuseArchivedWrite answers require(level) for an archived project: an
// error when the request writes to it.  GET / HEAD / OPTIONS and level
// "read" pass; work without an HTTP request (scheduled runs, Inbox
// deliveries) that needs write access is refused.
func (c *reqCtx) refuseArchivedWrite(p *project.Project, level string) error {
	if level == "read" || p == nil || !p.Store.Archived() {
		return nil
	}
	method := ""
	if c.r != nil {
		method = c.r.Method
	}
	switch method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return nil
	}
	if method != "" && archivedWriteAllowed(method, c.rawPath) {
		return nil
	}
	return apiErr(409, projectArchivedMessage, store.ArchivedCode)
}

// projectArchive answers both routes.
func (c *reqCtx) projectArchive(archive bool) error {
	p, err := c.require("admin")
	if err != nil {
		return err
	}
	if p.ID() == project.DemoID {
		return apiErr(403, "The tutorial project cannot be archived.", "DEMO_PROJECT_PROTECTED")
	}
	if c.token != nil {
		return apiErr(403, "Agent tokens cannot archive or unarchive projects.", "AGENT_TOKEN_FORBIDDEN")
	}
	actor := c.actor()
	if actor == "" {
		actor = "local"
	}
	changed := p.Store.Archived() != archive
	stopped := 0
	if changed {
		if err := p.Store.SetArchived(archive, actor); err != nil {
			return err
		}
		action := "project.unarchive"
		if archive {
			action = "project.archive"
			stopped = c.app.closeProjectSessions(p.ID())
		}
		detail := pyjson.NewObject("name", p.Name())
		if archive {
			detail.Set("sessions_closed", int64(stopped))
		}
		if err := p.Store.LogActivity(c.ctx, c.writeActor(), action, nil, detail); err != nil {
			return err
		}
		userID, err := c.app.Org.UserIDFor(c.ctx, c.actor())
		if err != nil {
			return err
		}
		if err := c.app.Org.Log(c.ctx, userID, action, p.ID(), detail); err != nil {
			return err
		}
	}
	summary, err := p.Summary()
	if err != nil {
		return err
	}
	c.ok(pyjson.NewObject("archived", archive, "changed", changed, "sessions_closed", int64(stopped), "summary", summary))
	return nil
}

// closeProjectSessions closes the project's live ARK agent sessions (as
// 关闭 does: the process ends and ARK does not wake them again) and
// returns how many.  Closing waits for each process, so it runs in the
// background.
func (a *App) closeProjectSessions(projectID string) int {
	if a.Sessions == nil {
		return 0
	}
	var ids []string
	for _, item := range a.Sessions.Brief() {
		ref, _ := item.Value("project").(*pyjson.Object)
		switch pyjson.Str(item.Value("status")) {
		case "starting", "running", "idle", "stopping":
		default:
			continue
		}
		if ref != nil && pyjson.Str(ref.Value("id")) == projectID {
			ids = append(ids, pyjson.Str(item.Value("id")))
		}
	}
	if len(ids) > 0 {
		go func() {
			for _, id := range ids {
				_, _ = a.Sessions.Close(id)
			}
		}()
	}
	return len(ids)
}

// projectArchivedID reports whether the project with this id is archived.
func (a *App) projectArchivedID(ctx context.Context, projectID string) bool {
	if projectID == "" {
		return false
	}
	p := a.nudgeProject(ctx, projectID)
	return p != nil && p.Store.Archived()
}
