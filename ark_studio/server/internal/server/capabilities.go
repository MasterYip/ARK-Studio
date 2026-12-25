// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"strings"

	"arkstudio/go/internal/auth"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
)

// Fine-grained project member capability enforcement for HTTP routes (T-0495, D-0297).

const codeCapabilityForbidden = "CAPABILITY_FORBIDDEN"

func capabilityDeniedMessage(cap string) string {
	switch cap {
	case org.CapEditGraph:
		return "Your project access does not include editing the knowledge graph (edit_graph)."
	case org.CapEditFiles:
		return "Your project access does not include editing workspace files (edit_files)."
	case org.CapRunAgents:
		return "Your project access does not include running or steering agent sessions (run_agents)."
	case org.CapUseGPU:
		return "Your project access does not include using GPU servers (use_gpu)."
	case org.CapManageProject:
		return "Your project access does not include managing project settings (manage_project)."
	case org.CapManageMembers:
		return "Your project access does not include managing project members (manage_members)."
	default:
		return "Your project access does not include the required capability (" + cap + ")."
	}
}

// projectCaps returns the caller's effective capabilities on the current project.
func (c *reqCtx) projectCaps() org.Capabilities {
	if c.app.Auth() == nil {
		return org.AllCapabilities()
	}
	if c.task != nil {
		return org.NoneCapabilities()
	}
	if c.mobileSession != nil && c.mobileSession.Permission == "read_only" {
		return org.NoneCapabilities()
	}
	if c.token != nil && c.tokenBelow("write") {
		return org.NoneCapabilities()
	}
	p, err := c.currentProject()
	if err != nil || p == nil {
		return org.NoneCapabilities()
	}
	return c.projectCapsFor(p.ID())
}

// rawProjectCapsFor resolves the underlying account's project capabilities
// before applying mobile/token management-capability clamps.
func (c *reqCtx) rawProjectCapsFor(projectID string) org.Capabilities {
	if c.app.Auth() == nil {
		return org.AllCapabilities()
	}
	if c.task != nil {
		return org.NoneCapabilities()
	}
	if c.mobileSession != nil && c.mobileSession.Permission == "read_only" {
		return org.NoneCapabilities()
	}
	if c.token != nil && c.tokenBelow("write") {
		return org.NoneCapabilities()
	}
	user := c.actor()
	if user == "" || projectID == "" {
		return org.NoneCapabilities()
	}
	if projectID == demoID {
		role, ok, err := c.app.Org.RoleFor(c.ctx, user)
		if err != nil || !ok || role == "viewer" {
			return org.NoneCapabilities()
		}
		if org.RoleRank[role] >= org.RoleRank["admin"] {
			return org.AllCapabilities()
		}
		return org.DefaultCapabilities("write")
	}
	got, err := c.app.Org.ProjectCapabilities(c.ctx, user, projectID)
	if err != nil {
		return org.NoneCapabilities()
	}
	return got
}

// projectCapsFor returns the caller's effective capabilities on projectID.
func (c *reqCtx) projectCapsFor(projectID string) org.Capabilities {
	caps := c.rawProjectCapsFor(projectID)
	// A write-scoped personal agent token or paired mobile device (D-0366)
	// cannot perform project/member management capabilities.
	if (c.token != nil && c.tokenBelow("admin")) || c.mobileSession != nil {
		caps.ManageProject = false
		caps.ManageMembers = false
	}
	return caps
}

// mobileProjectManageCapsFor resolves capabilities for project routes where
// non-read-only paired phones retain their underlying account's manage_project
// capability (auto-approval config under D-0431, scheduled tasks under D-0814),
// while read_only phones, write-scoped agent tokens, and member management stay
// strictly restricted.
func (c *reqCtx) mobileProjectManageCapsFor(projectID string) org.Capabilities {
	caps := c.rawProjectCapsFor(projectID)
	if c.token != nil && c.tokenBelow("admin") {
		caps.ManageProject = false
		caps.ManageMembers = false
	} else if c.mobileSession != nil {
		caps.ManageMembers = false
	}
	return caps
}

// autoApprovalConfigCapsFor resolves capabilities specifically for
// GET/PATCH /api/auto-approval/config (D-0431 Option A).
func (c *reqCtx) autoApprovalConfigCapsFor(projectID string) org.Capabilities {
	return c.mobileProjectManageCapsFor(projectID)
}

// requireAutoApprovalConfigEdit enforces manage_project for /api/auto-approval/config
// under D-0431 Option A.
func (c *reqCtx) requireAutoApprovalConfigEdit(p *project.Project) error {
	if c.app.Auth() == nil {
		return nil
	}
	if p == nil || !c.autoApprovalConfigCapsFor(p.ID()).Has(org.CapManageProject) {
		return apiErr(403, capabilityDeniedMessage(org.CapManageProject), codeCapabilityForbidden)
	}
	return nil
}

// requireMobileProjectManage enforces project readability plus manage_project
// via mobileProjectManageCapsFor (allowing non-read-only paired phones of
// project admins to manage scheduled tasks without per-action if/else patches,
// D-0814).
func (c *reqCtx) requireMobileProjectManage() (*project.Project, error) {
	p, err := c.require("read")
	if err != nil {
		return nil, err
	}
	if c.app.Auth() != nil && !c.mobileProjectManageCapsFor(p.ID()).Has(org.CapManageProject) {
		return nil, apiErr(403, capabilityDeniedMessage(org.CapManageProject), codeCapabilityForbidden)
	}
	return p, nil
}

// projectCapsForSession resolves project_capabilities for /api/auth/session,
// which runs before guardPublicAuth binds c.session / c.user.
func (c *reqCtx) projectCapsForSession(s *auth.Session) any {
	if c.app.Auth() == nil {
		return org.AllCapabilities().Object()
	}
	if s == nil {
		return nil
	}
	prevSession, prevUser, prevResolved, prevProject := c.session, c.user, c.resolved, c.project
	if c.session == nil {
		c.session, c.user = s, s.Username
		c.resolved, c.project = false, nil
	}
	defer func() {
		c.session, c.user, c.resolved, c.project = prevSession, prevUser, prevResolved, prevProject
	}()
	p, err := c.currentProject()
	if err != nil || p == nil {
		return nil
	}
	return c.projectCapsFor(p.ID()).Object()
}

// hasCap reports whether the caller holds cap on the current project.
func (c *reqCtx) hasCap(cap string) bool {
	if c.app.Auth() == nil {
		return true
	}
	return c.projectCaps().Has(cap)
}

// requireCap enforces cap on the current project, returning 403 CAPABILITY_FORBIDDEN when denied.
func (c *reqCtx) requireCap(cap string) error {
	if c.app.Auth() == nil {
		return nil
	}
	if !c.hasCap(cap) {
		return apiErr(403, capabilityDeniedMessage(cap), codeCapabilityForbidden)
	}
	return nil
}

// requireProjectCap enforces cap on a specific projectID (used by /api/org/projects/{id}/... routes).
func (c *reqCtx) requireProjectCap(projectID, cap string) error {
	if c.app.Auth() == nil {
		return nil
	}
	user := c.actor()
	if user == "" {
		return apiErr(401, "Sign in with an ARK account to continue.", "AUTH_REQUIRED")
	}
	perm, err := c.app.Org.ProjectPermission(c.ctx, user, projectID)
	if err != nil {
		return err
	}
	if perm == "" {
		return apiErr(404, "Project not found or not accessible for this account.", "PROJECT_NOT_ACCESSIBLE")
	}
	if !c.projectCapsFor(projectID).Has(cap) {
		return apiErr(403, capabilityDeniedMessage(cap), codeCapabilityForbidden)
	}
	return nil
}

// checkSessionProjectAccess checks project permission and, for writes, run_agents capability.
func (c *reqCtx) checkSessionProjectAccess(p *project.Project, level string) error {
	if err := c.guardSessionWriteCaller(level); err != nil {
		return err
	}
	if c.app.Auth() == nil {
		return nil
	}
	if err := c.checkProjectAccess(p, level); err != nil {
		return err
	}
	if level != "read" && !c.projectCapsFor(p.ID()).Has(org.CapRunAgents) {
		return apiErr(403, capabilityDeniedMessage(org.CapRunAgents), codeCapabilityForbidden)
	}
	return nil
}

// orgWriteGuard blocks agent tokens, task read tokens, paired mobile devices,
// and non-interactive callers from organization and project member administration routes.
func (c *reqCtx) orgWriteGuard() error {
	if c.token != nil || c.agentToken() != "" || c.header("X-ARK-Read-Token") != "" {
		return apiErr(403, "Agent and task tokens cannot manage organization or project members.", "AGENT_TOKEN_FORBIDDEN")
	}
	if c.mobileSession != nil || c.mobileToken() != "" {
		return apiErr(403, "A paired device cannot manage organization or project members.", "MOBILE_ORG_BLOCKED")
	}
	if c.app.Auth() != nil && c.session == nil && !c.personalLocalOwner() {
		return apiErr(401, "Sign in with an ARK account to continue.", "AUTH_REQUIRED")
	}
	return nil
}

// isGlobalGPUAdminPath reports org-level GPU administration routes that do not
// require an open or unarchived project (routes_gpu.go enforces gpuAdmin).
func isGlobalGPUAdminPath(path string) bool {
	return path == "/api/gpu/admin/servers" || path == "/api/gpu/servers/upsert" || path == "/api/gpu/servers/toggle"
}

// isReadScopedPost reports POST endpoints that are read-only probes or self-scoped
// writes; guardProjectScope checks "read" and the handler enforces its exact policy.
func isReadScopedPost(path string) bool {
	switch path {
	case "/api/gpu/probe", "/api/gpu/dispatch/prepare", "/api/agent-rules",
		"/api/resources/connect", "/api/skills/setup/discover", "/api/skills/setup/verify":
		return true
	}
	return isReadOnlyComputeSkillPost(path) ||
		isAutoResearchScreenPost(path) ||
		strings.HasPrefix(path, "/api/resources/devices/") ||
		strings.HasPrefix(path, "/api/resources/connect/") ||
		reSessValidate.MatchString(path)
}
