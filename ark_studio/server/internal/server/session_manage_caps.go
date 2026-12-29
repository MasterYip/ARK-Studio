// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

// Fine-grained session management capabilities (T-1107, D-0948, D-0949).
//
// Two narrowly scoped carve-outs extend ARK-launched full_access sessions
// without ever granting scope=admin or relaxing any B/C human-only redline:
//   - D-0948: verified full_access session tokens (write or write:manage) may
//     manage scheduled tasks (save/delete/toggle/run, never accept_roadmap /
//     apply_roadmap) when the launching account itself holds manage_project.
//   - D-0949: verified opt-in session tokens (write:manage) may also manage
//     A-class project configuration routes (project settings/info, branches,
//     webhooks, public shares, worktrees, and non-restore blackbox snapshots)
//     when the launching account itself holds manage_project.

import (
	"regexp"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/project"
)

const scopeSessionWriteManage = "write:manage"

var (
	reWebhookRuleID         = regexp.MustCompile(`^/api/project/webhooks/rules/[^/]+$`)
	rePublicShareRevokePath = regexp.MustCompile(`^/api/project/public-shares/[^/]+/revoke$`)
)

func (c *reqCtx) tokenScope() string {
	if c.token == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(pyjson.Str(c.token.row.Get("scope"))))
}

// isVerifiedSessionToken reports whether c.token was minted by ARK for a live
// session (backed by session_token_secrets, immune to manual PAT label spoofing).
func (c *reqCtx) isVerifiedSessionToken() bool {
	if c.token == nil || c.app.Org == nil {
		return false
	}
	return c.app.Org.IsSessionTokenID(c.ctx, pyjson.Str(c.token.row.Get("id")))
}

func (c *reqCtx) isSessionWriteManageToken() bool {
	return c.tokenScope() == scopeSessionWriteManage && c.isVerifiedSessionToken()
}

// isSessionManageAllowedPath enumerates the exact A-class routes accessible to
// an opt-in write:manage session token (D-0949). Every B/C redline (including
// POST /api/blackbox/{id}/restore, auto-approval, agent-rules, prompts, cost,
// model accounts, roadmap acceptance, members, org, invites, tokens, terminals,
// isolation, storage, archive/delete/split/merge) stays strictly excluded.
func isSessionManageAllowedPath(method, path string) bool {
	if rest, ok := strings.CutPrefix(path, "/api/agent/v1/"); ok {
		path = "/api/" + rest
	}
	m := strings.ToUpper(strings.TrimSpace(method))
	read := m == "GET" || m == "HEAD"
	switch path {
	case "/api/project", "/api/project/settings":
		return read || m == "PATCH"
	case "/api/project/branches":
		return read || m == "POST"
	case "/api/project/branches/rename":
		return m == "POST"
	case "/api/project/webhooks", "/api/project/webhooks/rules":
		return read || m == "POST"
	case "/api/project/public-shares":
		return read || m == "POST"
	case "/api/worktrees":
		return read
	case "/api/worktrees/create", "/api/worktrees/remove":
		return m == "POST"
	case "/api/blackbox":
		return read || m == "POST"
	}
	if m == "DELETE" && reWebhookRuleID.MatchString(path) {
		return true
	}
	if m == "POST" && (reWebhookDeliveryRetry.MatchString(path) || rePublicShareRevokePath.MatchString(path)) {
		return true
	}
	return false
}

// sessionScheduleManageCapsFor resolves capabilities for /api/(agent/v1/)?schedules
// under D-0814 (paired phones) and D-0948 (verified full_access session tokens).
func (c *reqCtx) sessionScheduleManageCapsFor(projectID string) org.Capabilities {
	caps := c.rawProjectCapsFor(projectID)
	if c.token != nil && c.tokenBelow("admin") {
		sc := c.tokenScope()
		allowSessionSched := (sc == "write" || sc == scopeSessionWriteManage) && c.isVerifiedSessionToken()
		if !allowSessionSched {
			caps.ManageProject = false
		}
		caps.ManageMembers = false
	} else if c.mobileSession != nil {
		caps.ManageMembers = false
	}
	return caps
}

// sessionProjectManageCapsFor resolves capabilities for A-class routes under
// D-0949 (opt-in verified write:manage session tokens only; paired phones stay
// restricted on these routes).
func (c *reqCtx) sessionProjectManageCapsFor(projectID string) org.Capabilities {
	caps := c.rawProjectCapsFor(projectID)
	if c.token != nil && c.tokenBelow("admin") {
		if !c.isSessionWriteManageToken() {
			caps.ManageProject = false
		}
		caps.ManageMembers = false
	} else if c.mobileSession != nil {
		caps.ManageProject = false
		caps.ManageMembers = false
	}
	return caps
}

func (c *reqCtx) requireSessionManageCap() error {
	if c.app.Auth() == nil {
		return nil
	}
	p, err := c.currentProject()
	if err != nil || p == nil || !c.sessionProjectManageCapsFor(p.ID()).Has(org.CapManageProject) {
		return apiErr(403, capabilityDeniedMessage(org.CapManageProject), codeCapabilityForbidden)
	}
	return nil
}

func (c *reqCtx) requireSessionManage() (*project.Project, error) {
	p, err := c.require("read")
	if err != nil {
		return nil, err
	}
	if c.app.Auth() != nil && !c.sessionProjectManageCapsFor(p.ID()).Has(org.CapManageProject) {
		return nil, apiErr(403, capabilityDeniedMessage(org.CapManageProject), codeCapabilityForbidden)
	}
	return p, nil
}

// clampSessionProjectManage strips project_manage=true whenever the caller does
// not hold manage_project on p or when access_mode is not full_access.
func (c *reqCtx) clampSessionProjectManage(p *project.Project, body *pyjson.Object) {
	if body == nil || !body.Has("project_manage") {
		return
	}
	if !pyjson.Truthy(body.Value("project_manage")) {
		body.Set("project_manage", false)
		return
	}
	if c.app.Auth() != nil && (p == nil || !c.projectCapsFor(p.ID()).Has(org.CapManageProject)) {
		body.Set("project_manage", false)
	}
}
