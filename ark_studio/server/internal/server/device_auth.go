// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
package server

import (
	"context"
	"strings"

	"arkstudio/go/internal/compat/pyjson"
	"arkstudio/go/internal/org"
	"arkstudio/go/internal/remoteworker"
)

// isOrgViewer reports whether actor is an org viewer or unknown/disabled
// account when auth is enabled (fail-closed).
func (a *App) isOrgViewer(ctx context.Context, actor string) bool {
	if a.Auth() == nil {
		return false
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || a.Org == nil {
		return true
	}
	role, ok, err := a.Org.RoleFor(ctx, actor)
	if err != nil || !ok {
		return true
	}
	return role == "viewer"
}

// userHasOrgDeviceAccess reports whether actor may access scope="org" external
// tunnel devices: local no-auth mode, org owner/admin, or a non-viewer member
// who holds run_agents or use_gpu on at least one visible project (T-0985).
func (a *App) userHasOrgDeviceAccess(ctx context.Context, actor string) (bool, error) {
	if a.Auth() == nil {
		return true, nil
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || a.Org == nil {
		return false, nil
	}
	role, ok, err := a.Org.RoleFor(ctx, actor)
	if err != nil || !ok {
		return false, err
	}
	if rank, known := org.RoleRank[role]; known && rank >= org.RoleRank["admin"] {
		return true, nil
	}
	if role == "viewer" {
		return false, nil
	}
	visible, err := a.Org.VisibleProjectIDs(ctx, actor)
	if err != nil {
		return false, err
	}
	for pid := range visible {
		caps, err := a.Org.ProjectCapabilities(ctx, actor, pid)
		if err != nil {
			continue
		}
		if caps.RunAgents || caps.UseGPU {
			return true, nil
		}
	}
	return false, nil
}

// requireDeviceCallerAllowed enforces baseline caller authorization on
// /api/devices/* and /api/agent/v1/devices/* (T-0985):
//   - task read tokens are rejected;
//   - read-only paired mobile sessions are rejected on write;
//   - read-only agent tokens (scope != "write" && scope != "admin") are rejected on write;
//   - org viewer accounts are rejected on both read and write.
func (c *reqCtx) requireDeviceCallerAllowed(forWrite bool) error {
	if c.task != nil {
		return apiErr(403, "Read-only task sessions cannot access external devices.", "DEVICE_WRITE_FORBIDDEN")
	}
	if c.mobileSession != nil && c.mobileSession.Permission == "read_only" && forWrite {
		return apiErr(403, "Read-only paired devices cannot execute commands or write files on external devices.", "DEVICE_WRITE_FORBIDDEN")
	}
	if c.token != nil && forWrite {
		scope := strings.ToLower(strings.TrimSpace(pyjson.Str(c.token.row.Get("scope"))))
		if scope != "write" && scope != "admin" {
			return apiErr(403, "Read-only agent sessions cannot execute commands or write files on external devices.", "DEVICE_WRITE_FORBIDDEN")
		}
	}
	if c.app.Auth() != nil && c.app.isOrgViewer(c.ctx, c.actor()) {
		return apiErr(403, "Read-only viewer accounts cannot access external devices.", "DEVICE_FORBIDDEN")
	}
	return nil
}

// validateDeviceProjectID verifies that the caller genuinely has access to pid
// before granting scope="project" device visibility. Never trusts X-ARK-Project
// blindly (T-0985).
func (c *reqCtx) validateDeviceProjectID(pid string, forWrite bool) string {
	pid = strings.TrimSpace(pid)
	if pid == "" {
		return ""
	}
	if c.app.Auth() == nil {
		return pid
	}
	actor := strings.TrimSpace(c.actor())
	if actor == "" || c.app.Org == nil || c.app.isOrgViewer(c.ctx, actor) {
		return ""
	}
	perm, err := c.app.Org.ProjectPermission(c.ctx, actor, pid)
	if err != nil || perm == "" {
		return ""
	}
	if forWrite {
		if org.PermissionRank[perm] < org.PermissionRank["write"] || !c.projectCapsFor(pid).Has(org.CapRunAgents) {
			return ""
		}
	}
	return pid
}

// deviceAccessScopeFor computes the authoritative DeviceAccessScope for HTTP
// device and worker requests.
func (c *reqCtx) deviceAccessScopeFor(projectID string, forWrite bool) remoteworker.DeviceAccessScope {
	rawPID := strings.TrimSpace(projectID)
	if rawPID == "" {
		rawPID = strings.TrimSpace(c.header("X-ARK-Project"))
	}
	if rawPID == "" {
		rawPID = strings.TrimSpace(c.forcedProject)
	}
	if c.app.Auth() == nil {
		serverAgent := c.trustedLoopbackServerAgent()
		return remoteworker.DeviceAccessScope{
			Actor:     c.workerRequestOwner(serverAgent),
			ProjectID: rawPID,
			AllowOrg:  true,
			NoAuth:    true,
		}
	}
	actor := strings.TrimSpace(c.actor())
	if actor == "" || c.task != nil || c.app.isOrgViewer(c.ctx, actor) {
		return remoteworker.DeviceAccessScope{}
	}
	validPID := c.validateDeviceProjectID(rawPID, forWrite)
	allowOrg := false
	readOnlyToken := c.token != nil && c.tokenBelow("write")
	readOnlyMobile := c.mobileSession != nil && c.mobileSession.Permission == "read_only"
	if !readOnlyToken && !readOnlyMobile {
		allowOrg, _ = c.app.userHasOrgDeviceAccess(c.ctx, actor)
	}
	return remoteworker.DeviceAccessScope{
		Actor:     actor,
		ProjectID: validPID,
		AllowOrg:  allowOrg,
		NoAuth:    false,
	}
}

// sessionDeviceAccessScope resolves DeviceAccessScope for session preamble /
// ARK-TASK.md device discovery when no HTTP request is attached (T-0985).
func (a *App) sessionDeviceAccessScope(ctx context.Context, actor, projectID string) remoteworker.DeviceAccessScope {
	if a.Auth() == nil {
		return remoteworker.DeviceAccessScope{
			Actor:     strings.TrimSpace(actor),
			ProjectID: strings.TrimSpace(projectID),
			AllowOrg:  true,
			NoAuth:    true,
		}
	}
	actor = strings.TrimSpace(actor)
	if actor == "" || a.Org == nil || a.isOrgViewer(ctx, actor) {
		return remoteworker.DeviceAccessScope{}
	}
	validPID := ""
	if pid := strings.TrimSpace(projectID); pid != "" {
		if perm, err := a.Org.ProjectPermission(ctx, actor, pid); err == nil && perm != "" {
			validPID = pid
		}
	}
	allowOrg, _ := a.userHasOrgDeviceAccess(ctx, actor)
	return remoteworker.DeviceAccessScope{
		Actor:     actor,
		ProjectID: validPID,
		AllowOrg:  allowOrg,
		NoAuth:    false,
	}
}

// requireDeviceTargetAllowed returns a clear 403 error when a caller in auth
// mode targets a device they are not authorized for (instead of silently
// succeeding or leaking across projects/scopes).
func (c *reqCtx) requireDeviceTargetAllowed(sc remoteworker.DeviceAccessScope, deviceID string, forWrite bool) error {
	if c.app.Auth() == nil || c.app.Workers == nil {
		return nil
	}
	if _, ok := c.app.Workers.LookupVisibleWorker(sc, deviceID); ok {
		return nil
	}
	owner, scope, projID, exists := c.app.Workers.WorkerMeta(deviceID)
	if !exists {
		return nil
	}
	switch scope {
	case remoteworker.ScopeOrg:
		if forWrite {
			return apiErr(403, "Executing commands or writing files on organization devices requires agent execution or GPU permission.", "DEVICE_WRITE_FORBIDDEN")
		}
		return apiErr(403, "Accessing organization devices requires agent execution or GPU permission.", "DEVICE_FORBIDDEN")
	case remoteworker.ScopeProject:
		if forWrite {
			if perm, err := c.app.Org.ProjectPermission(c.ctx, c.actor(), projID); err == nil && perm != "" {
				return apiErr(403, "Executing commands or writing files on project devices requires write access and run_agents permission.", "DEVICE_WRITE_FORBIDDEN")
			}
		}
		if strings.TrimSpace(c.header("X-ARK-Project")) != "" {
			return apiErr(403, "You do not have permission to access devices for the requested project.", "DEVICE_PROJECT_FORBIDDEN")
		}
		return apiErr(404, "device not found", "DEVICE_NOT_FOUND")
	default:
		if owner != "" && !strings.EqualFold(owner, strings.TrimSpace(c.actor())) {
			return apiErr(403, "device belongs to another user", "DEVICE_FORBIDDEN")
		}
		return apiErr(404, "device not found", "DEVICE_NOT_FOUND")
	}
}

// serverAgentWorkerAllowed checks whether a loopback server-agent request in
// multi-user auth mode may access workerID. It preserves internal compute
// adapters accessing org-admin workers while blocking impersonation of
// non-admin members' personal workers via X-ARK-Worker-Owner (T-0985).
func (c *reqCtx) serverAgentWorkerAllowed(workerID string) (string, bool) {
	if c.app.Auth() == nil {
		return strings.TrimSpace(c.header("X-ARK-Worker-Owner")), true
	}
	reqOwner := strings.TrimSpace(c.header("X-ARK-Worker-Owner"))
	if reqOwner != "" {
		admin, err := c.app.isOrgAdmin(c.ctx, reqOwner)
		if err != nil || !admin {
			return "", false
		}
		return reqOwner, true
	}
	owner, _, _, exists := c.app.Workers.WorkerMeta(workerID)
	if !exists {
		return "", false
	}
	admin, err := c.app.isOrgAdmin(c.ctx, owner)
	if err != nil || !admin {
		return "", false
	}
	return owner, true
}

// filterServerAgentWorkers filters worker listing for loopback server-agent
// callers in multi-user auth mode to org-admin-owned workers only (and matching
// X-ARK-Worker-Owner if specified).
func (c *reqCtx) filterServerAgentWorkers(items []remoteworker.WorkerInfo) []remoteworker.WorkerInfo {
	if c.app.Auth() == nil {
		return items
	}
	reqOwner := strings.TrimSpace(c.header("X-ARK-Worker-Owner"))
	if reqOwner != "" {
		admin, err := c.app.isOrgAdmin(c.ctx, reqOwner)
		if err != nil || !admin {
			return []remoteworker.WorkerInfo{}
		}
	}
	out := make([]remoteworker.WorkerInfo, 0, len(items))
	for _, w := range items {
		if reqOwner != "" && !strings.EqualFold(w.Owner, reqOwner) {
			continue
		}
		if admin, err := c.app.isOrgAdmin(c.ctx, w.Owner); err == nil && admin {
			out = append(out, w)
		}
	}
	return out
}
