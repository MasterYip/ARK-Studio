// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"

	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
)

// routeCapabilities names the atomic capabilities (any one is enough) that a
// write to a project-scoped path needs (T-0571).  guardProjectScope enforces
// them, and checkProjectAccess lets a read grant past the coarse "write" gate
// only when it holds one of them.  Unlisted paths need edit_graph, so a new
// route is never open to an unrelated capability.  nil means no capability:
// the coarse level and the handler's own check decide.
func routeCapabilities(path string) []string {
	agentSchedules := path == "/api/agent/v1/schedules"
	if rest, ok := strings.CutPrefix(path, "/api/agent/v1/"); ok {
		path = "/api/" + rest
	}
	under := func(prefixes ...string) bool {
		for _, p := range prefixes {
			if path == p || strings.HasPrefix(path, p+"/") {
				return true
			}
		}
		return false
	}
	switch {
	case under("/api/presence", "/api/project/archive", "/api/project/unarchive", "/api/project-move",
		"/api/projects", "/api/local", "/api/shells", "/api/workspace/terminals", "/api/prompts", "/api/chat"):
		return nil
	case under("/api/workspace", "/api/task-space"):
		return []string{org.CapEditFiles}
	case under("/api/agent-sessions", "/api/sessions", "/api/messages", "/api/agent-messages",
		"/api/agent-conversations", "/api/session-contexts", "/api/plugins/ai", "/api/task-handoff"):
		return []string{org.CapRunAgents}
	case under("/api/gpu"):
		return []string{org.CapUseGPU, org.CapManageProject}
	case strings.Contains(path, "/auto-research"):
		return []string{org.CapRunAgents, org.CapEditGraph}
	case path == "/api/project/branches/assign":
		return []string{org.CapEditGraph}
	case path == "/api/project/schedules" || (agentSchedules && path == "/api/schedules"):
		// T-0822 / T-0866: accepting a roadmap suggestion only writes the roadmap
		// (edit_graph); other schedule mutations still require manage_project in
		// schedulesPost, and /api/agent/v1/schedules rejects accept/apply outright.
		return []string{org.CapManageProject, org.CapEditGraph}
	case path == "/api/project" || path == autoApprovalProjectPolicyPath || isUnitPublicSharePath(path) || under("/api/project/settings", "/api/schedules",
		"/api/project/branches", "/api/project/model-accounts", "/api/project/webhooks",
		"/api/project/public-shares", "/api/project/template",
		"/api/cost/budgets", "/api/cost/pricing", "/api/cost/events", "/api/cost/overrides",
		"/api/blackbox", "/api/worktrees", "/api/agent-rules"):
		return []string{org.CapManageProject}
	}
	return []string{org.CapEditGraph}
}

// holdsRouteCapability reports whether the caller holds a capability the
// current write route accepts on projectID.
func (c *reqCtx) holdsRouteCapability(projectID string) bool {
	caps := c.projectCapsFor(projectID)
	if c.path == autoApprovalProjectPolicyPath {
		caps = c.mobileProjectManageCapsFor(projectID)
	} else if c.path == schedulesPath || c.path == agentSchedulesPath {
		caps = c.sessionScheduleManageCapsFor(projectID)
	} else if isSessionManageAllowedPath(c.r.Method, c.path) {
		caps = c.sessionProjectManageCapsFor(projectID)
	}
	for _, name := range routeCapabilities(c.path) {
		if caps.Has(name) {
			return true
		}
	}
	return false
}

// requireRouteCapability enforces routeCapabilities on the current project.
func (c *reqCtx) requireRouteCapability() error {
	names := routeCapabilities(c.path)
	// GPU writes: the handler's own policy decides, because a person's own
	// servers and workers need no use_gpu (gpu_servers.yaml scope).
	gpu := strings.HasPrefix(c.path, "/api/gpu/") || strings.HasPrefix(c.path, "/api/agent/v1/gpu/")
	if c.app.Auth() == nil || len(names) == 0 || gpu {
		return nil
	}
	caps := c.projectCaps()
	if c.path == autoApprovalProjectPolicyPath {
		if p, err := c.currentProject(); err == nil && p != nil {
			caps = c.mobileProjectManageCapsFor(p.ID())
		} else {
			caps = org.NoneCapabilities()
		}
	} else if c.path == schedulesPath || c.path == agentSchedulesPath {
		if p, err := c.currentProject(); err == nil && p != nil {
			caps = c.sessionScheduleManageCapsFor(p.ID())
		} else {
			caps = org.NoneCapabilities()
		}
	} else if isSessionManageAllowedPath(c.r.Method, c.path) {
		if p, err := c.currentProject(); err == nil && p != nil {
			caps = c.sessionProjectManageCapsFor(p.ID())
		} else {
			caps = org.NoneCapabilities()
		}
	}
	for _, name := range names {
		if caps.Has(name) {
			return nil
		}
	}
	return apiErr(403, capabilityDeniedMessage(names[0]), codeCapabilityForbidden)
}

// requireManage is require for routine project configuration: readability plus
// manage_project (D-0366).  Writes already passed guardProjectScope, which
// refuses archived projects.
func (c *reqCtx) requireManage() (*project.Project, error) {
	p, err := c.require("read")
	if err != nil {
		return nil, err
	}
	if err := c.requireCap(org.CapManageProject); err != nil {
		return nil, err
	}
	return p, nil
}
