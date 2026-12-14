/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.data.AccountSession;

import org.json.JSONObject;

/**
 * Fine-grained project capability resolution (T-0571), matching {@code web/js/capabilities.js}
 * and {@code server/internal/server/capabilities.go}.
 *
 * <p>Precedence:
 * <ol>
 *   <li>A read-only paired device ({@code session.permission == "read_only"}) never has write or
 *       management capabilities.
 *   <li>Single-user / local no-auth sessions ({@code session.local == true} or
 *       {@code session.required == false}) have full capabilities.
 *   <li>Explicit boolean flags in {@code project_capabilities} (or {@code capabilities}) are the
 *       source of truth when provided by the server.
 *   <li>Otherwise, falls back to the legacy {@code project_permission} rank ({@code read < write <
 *       admin}) for older servers that do not send {@code project_capabilities}.
 * </ol>
 *
 * <p>Project lifecycle operations (archive, unarchive, delete) are admin-only and are checked via
 * {@link #isProjectAdmin()} rather than {@code manage_project}.
 */
final class SettingsCapabilities {
    static final String CAP_EDIT_GRAPH = "edit_graph";
    static final String CAP_EDIT_FILES = "edit_files";
    static final String CAP_RUN_AGENTS = "run_agents";
    static final String CAP_USE_GPU = "use_gpu";
    static final String CAP_MANAGE_PROJECT = "manage_project";
    static final String CAP_MANAGE_MEMBERS = "manage_members";

    private final boolean deviceReadOnly;
    private final boolean local;
    private final String projectPermission;
    private final JSONObject rawCapabilities;

    private SettingsCapabilities(
            boolean deviceReadOnly,
            boolean local,
            String projectPermission,
            JSONObject rawCapabilities) {
        this.deviceReadOnly = deviceReadOnly;
        this.local = local;
        this.projectPermission = projectPermission == null ? "" : projectPermission;
        this.rawCapabilities = rawCapabilities;
    }

    /** Initial state derived solely from the stored device session before bootstrap arrives. */
    static SettingsCapabilities fromSession(AccountSession session) {
        boolean readOnly = session != null && "read_only".equals(session.permission);
        String perm = session == null ? "" : session.projectAccess;
        return new SettingsCapabilities(readOnly, false, perm, null);
    }

    /** Resolves capabilities from a {@code GET /api/bootstrap} payload. */
    static SettingsCapabilities fromBootstrap(AccountSession session, JSONObject bootstrap) {
        boolean readOnly = session != null && "read_only".equals(session.permission);
        String fallbackPerm = session == null ? "" : session.projectAccess;
        if (bootstrap == null) {
            return new SettingsCapabilities(readOnly, false, fallbackPerm, null);
        }
        JSONObject actor = bootstrap.optJSONObject("session");
        boolean isLocal =
                actor != null
                        && (actor.optBoolean("local", false)
                                || (actor.has("required") && !actor.optBoolean("required", true)));
        String perm = actor == null ? "" : nonEmpty(actor.optString("project_permission", ""));
        if (perm.isEmpty()) perm = fallbackPerm;
        JSONObject caps = extractCapabilitiesObject(actor, bootstrap);
        return new SettingsCapabilities(readOnly, isLocal, perm, caps);
    }

    /**
     * Merges any capability/session metadata included in a {@code GET /api/project} response on
     * top of the current resolved capabilities.
     */
    static SettingsCapabilities fromProjectResponse(
            SettingsCapabilities current, AccountSession session, JSONObject projectResp) {
        SettingsCapabilities base = current != null ? current : fromSession(session);
        if (projectResp == null) return base;
        JSONObject actor = projectResp.optJSONObject("session");
        JSONObject caps = extractCapabilitiesObject(actor, projectResp);
        boolean isLocal =
                base.local
                        || (actor != null
                                && (actor.optBoolean("local", false)
                                        || (actor.has("required")
                                                && !actor.optBoolean("required", true))));
        String perm =
                actor != null && !nonEmpty(actor.optString("project_permission", "")).isEmpty()
                        ? nonEmpty(actor.optString("project_permission", ""))
                        : nonEmpty(projectResp.optString("project_permission", ""));
        if (perm.isEmpty()) perm = base.projectPermission;
        JSONObject mergedCaps = caps != null ? caps : base.rawCapabilities;
        return new SettingsCapabilities(base.deviceReadOnly, isLocal, perm, mergedCaps);
    }

    boolean isDeviceReadOnly() {
        return deviceReadOnly;
    }

    boolean isLocal() {
        return local;
    }

    String projectPermission() {
        return projectPermission;
    }

    boolean can(String cap) {
        if (deviceReadOnly) return false;
        if (local) return true;
        if (rawCapabilities != null && cap != null && rawCapabilities.has(cap)) {
            Object raw = rawCapabilities.opt(cap);
            if (raw instanceof Boolean) {
                return (Boolean) raw;
            }
        }
        return permissionRank(projectPermission) >= capabilityFloorRank(cap);
    }

    boolean canEditGraph() {
        return can(CAP_EDIT_GRAPH);
    }

    boolean canEditFiles() {
        return can(CAP_EDIT_FILES);
    }

    boolean canRunAgents() {
        return can(CAP_RUN_AGENTS);
    }

    boolean canUseGpu() {
        return can(CAP_USE_GPU);
    }

    boolean canManageProject() {
        return can(CAP_MANAGE_PROJECT);
    }

    boolean canManageMembers() {
        return can(CAP_MANAGE_MEMBERS);
    }

    /** Restoring a deleted node requires {@code edit_graph}. */
    boolean canRestoreTrash() {
        return canEditGraph();
    }

    /** Permanently purging a node or emptying the bin requires {@code edit_graph + edit_files}. */
    boolean canPermanentDeleteTrash() {
        return canEditGraph() && canEditFiles();
    }

    /**
     * Admin-only project lifecycle check (archive, unarchive, delete), matching
     * {@code isProjectAdmin} in {@code web/js/capabilities.js}.
     */
    boolean isProjectAdmin() {
        if (deviceReadOnly) return false;
        if (local) return true;
        return permissionRank(projectPermission) >= 3;
    }

    boolean canEditProjectLifecycle(String projectId) {
        return isProjectAdmin() && !"ark-demo".equals(projectId);
    }

    boolean matches(SettingsCapabilities other) {
        if (other == null) return false;
        return deviceReadOnly == other.deviceReadOnly
                && local == other.local
                && projectPermission.equals(other.projectPermission)
                && canEditGraph() == other.canEditGraph()
                && canEditFiles() == other.canEditFiles()
                && canRunAgents() == other.canRunAgents()
                && canUseGpu() == other.canUseGpu()
                && canManageProject() == other.canManageProject()
                && canManageMembers() == other.canManageMembers();
    }

    private static JSONObject extractCapabilitiesObject(JSONObject actor, JSONObject root) {
        JSONObject caps = actor == null ? null : actor.optJSONObject("project_capabilities");
        if (caps != null) return caps;
        caps = root == null ? null : root.optJSONObject("project_capabilities");
        if (caps != null) return caps;
        caps = root == null ? null : root.optJSONObject("capabilities");
        if (caps != null) return caps;
        return actor == null ? null : actor.optJSONObject("capabilities");
    }

    private static int permissionRank(String perm) {
        if (perm == null) return 0;
        switch (perm) {
            case "owner":
            case "admin":
                return 3;
            case "write":
                return 2;
            case "read":
                return 1;
            default:
                return 0;
        }
    }

    private static int capabilityFloorRank(String cap) {
        if (CAP_MANAGE_PROJECT.equals(cap) || CAP_MANAGE_MEMBERS.equals(cap)) {
            return 3;
        }
        return 2;
    }

    private static String nonEmpty(String s) {
        return s == null ? "" : s.trim();
    }
}
