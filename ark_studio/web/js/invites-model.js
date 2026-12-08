// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Project invite links: pure helpers for Settings › Project › Members and
// the Join dialog (invites.js).  Labels are returned as i18n keys with
// parameters, so the model needs no DOM and no loaded dictionary.

export const INVITE_PERMISSIONS = ["read", "write", "admin"];
export const CAPABILITY_KEYS = ["edit_graph", "edit_files", "run_agents", "use_gpu", "manage_project", "manage_members"];
export const DEFAULT_CAPABILITIES = {
  read: { edit_graph: false, edit_files: false, run_agents: false, use_gpu: false, manage_project: false, manage_members: false, allowed_gpu_servers: [] },
  write: { edit_graph: true, edit_files: true, run_agents: true, use_gpu: false, manage_project: false, manage_members: false, allowed_gpu_servers: [] },
  admin: { edit_graph: true, edit_files: true, run_agents: true, use_gpu: true, manage_project: true, manage_members: true, allowed_gpu_servers: [] },
};

/** Resolve effective capabilities from a preset permission plus optional overrides. */
export function resolvePresetCapabilities(permission, overrides = null) {
  const base = { ...(DEFAULT_CAPABILITIES[permission] || DEFAULT_CAPABILITIES.read), allowed_gpu_servers: [] };
  if (!overrides || typeof overrides !== "object") return base;
  for (const key of CAPABILITY_KEYS) {
    if (typeof overrides[key] === "boolean") base[key] = overrides[key];
  }
  if (Array.isArray(overrides.allowed_gpu_servers)) {
    base.allowed_gpu_servers = overrides.allowed_gpu_servers.map((s) => String(s || "").trim()).filter(Boolean);
  }
  return base;
}

/** Compute minimal capability overrides relative to preset defaults (null if default). */
export function diffCapabilitiesFromPreset(permission, caps) {
  const defaults = DEFAULT_CAPABILITIES[permission] || DEFAULT_CAPABILITIES.read;
  const out = {};
  for (const key of CAPABILITY_KEYS) {
    if (typeof caps?.[key] === "boolean" && caps[key] !== defaults[key]) out[key] = caps[key];
  }
  const servers = Array.isArray(caps?.allowed_gpu_servers)
    ? caps.allowed_gpu_servers.map((s) => String(s || "").trim()).filter(Boolean)
    : [];
  if (servers.length) out.allowed_gpu_servers = servers;
  return Object.keys(out).length ? out : null;
}

/** Compact summary badges describing non-default or notable capabilities. */
export function capabilityBadges(permission, caps) {
  const eff = resolvePresetCapabilities(permission, caps);
  const badges = [];
  if (eff.use_gpu) {
    badges.push(eff.allowed_gpu_servers.length
      ? ["cap.badge.gpu_subset", { servers: eff.allowed_gpu_servers.join(", ") }, "ok"]
      : ["cap.badge.gpu_on", {}, "ok"]);
  } else if (permission === "write") {
    badges.push(["cap.badge.gpu_off", {}, ""]);
  }
  if (permission !== "read") {
    if (!eff.edit_graph) badges.push(["cap.badge.no_graph", {}, "warn"]);
    if (!eff.edit_files) badges.push(["cap.badge.no_files", {}, "warn"]);
    if (!eff.run_agents) badges.push(["cap.badge.no_agents", {}, "warn"]);
  }
  if (permission === "write" && eff.manage_project) badges.push(["cap.badge.manage_project", {}, "accent"]);
  if (permission === "write" && eff.manage_members) badges.push(["cap.badge.manage_members", {}, "accent"]);
  return badges;
}
export const INVITE_EXPIRY_DAYS = [1, 7, 30, 90];
export const INVITE_MAX_USES = [1, 5, 10, 25, 0]; // 0 = no limit
export const INVITE_DEFAULTS = { permission: "write", expires_days: 7, max_uses: 1, allow_signup: true };
export const JOIN_STATES = ["invalid", "expired", "revoked", "used_up"];

const JOIN_RE = /^#\/?join\/([A-Za-z0-9_-]{16,128})(?:[/?&].*)?$/;

/** The invite token of a `#/join/<token>` hash, or "". */
export function parseJoinHash(hash) {
  const match = JOIN_RE.exec(String(hash || ""));
  return match ? match[1] : "";
}

/** [key, params] of a permission label. */
export function permissionKey(permission) {
  return INVITE_PERMISSIONS.includes(permission) ? [`invite.perm.${permission}`, {}] : ["", { text: String(permission || "") }];
}

/** [key, params] of a max-uses choice. */
export function maxUsesKey(n) {
  const value = Number(n) || 0;
  if (!value) return ["invite.uses_unlimited", {}];
  return value === 1 ? ["invite.uses_one", {}] : ["invite.uses_n", { n: value }];
}

/** [key, params] of an expiry choice. */
export function expiryKey(days) {
  return Number(days) === 1 ? ["invite.day1", {}] : ["invite.days", { n: Number(days) }];
}

/** The parts of one invite row's summary line, as [key, params]. */
export function inviteSummaryParts(invite) {
  const parts = [permissionKey(invite.permission)];
  const uses = Number(invite.uses) || 0;
  const max = Number(invite.max_uses) || 0;
  parts.push(max ? ["invite.used", { uses, max }] : ["invite.used_unlimited", { uses }]);
  if (invite.state === "valid" && invite.expires_at) parts.push(["invite.expires_on", { date: invite.expires_at }]);
  if (invite.allow_signup === false) parts.push(["invite.no_signup_badge", {}]);
  const by = invite.created_by?.display_name || invite.created_by?.username;
  if (by) parts.push(["invite.by", { name: by }]);
  return parts;
}

/** Usable links first, newest first within each group. */
export function sortInvites(list) {
  return [...(list || [])].sort((a, b) => (a.state === "valid" ? 0 : 1) - (b.state === "valid" ? 0 : 1)
    || String(b.created_at || "").localeCompare(String(a.created_at || "")));
}

/**
 * What the Join dialog shows for a preview reply.
 * kind: "unusable" (message key), "member" (already has access), "join"
 * (signed in, can join) or "signin" (not signed in).
 */
export function joinModel(preview) {
  const state = preview?.state || "invalid";
  if (state !== "valid") {
    return { kind: "unusable", message: `join.state.${JOIN_STATES.includes(state) ? state : "invalid"}` }; // i18n-ignore: state id
  }
  const project = preview.project || {};
  const base = {
    project: project.name || project.id || "",
    projectId: project.id || "",
    inviter: preview.inviter?.display_name || preview.inviter?.username || "",
    permission: preview.permission || "",
    signup: Boolean(preview.signup),
  };
  if (!preview.signed_in) return { ...base, kind: "signin" };
  if (preview.viewer?.member) return { ...base, kind: "member", user: preview.viewer.username || "" };
  return { ...base, kind: "join", user: preview.viewer?.username || "" };
}

/** Whether Settings shows the Members tab for this session and project. */
export function canManageInvites(session, project) {
  if (!session || session.local) return false;
  if (project?.demo || project?.id === "ark-demo") return false;
  if (session.project_capabilities && typeof session.project_capabilities.manage_members === "boolean") {
    return session.project_capabilities.manage_members;
  }
  return session.project_permission === "admin";
}

const ROLE_RANK = { viewer: 0, member: 1, admin: 2, owner: 3 };
const PERM_RANK = { read: 1, write: 2, admin: 3 };

/** Whether a session is an organization admin or owner (everyone in local mode). */
export function isOrgAdminSession(session) {
  return Boolean(session?.local || session?.is_admin || session?.role === "owner" || session?.role === "admin");
}

/**
 * Settings › Project › Members (D-0048): whether this session may change one
 * user's grant on the project, and why not.  Organization admins and owners
 * change every grant; a project admin who is not one changes others' grants
 * up to their own permission, but never their own and never an organization
 * admin's or owner's (the server checks the same, org/admin.go grantGuard).
 * Returns { editable, reason } with reason "" | "self" | "org_admin".
 */
export function grantRowRules(session, username, orgRole) {
  if (isOrgAdminSession(session)) return { editable: true, reason: "" };
  if (String(username || "").toLowerCase() === String(session?.user || "").toLowerCase()) {
    return { editable: false, reason: "self" };
  }
  if ((ROLE_RANK[orgRole] ?? -1) >= ROLE_RANK.admin) return { editable: false, reason: "org_admin" };
  return { editable: true, reason: "" };
}

/** The permissions this session may grant on the project. */
export function grantablePermissions(session) {
  if (isOrgAdminSession(session)) return [...INVITE_PERMISSIONS];
  const own = PERM_RANK[session?.project_permission] || 0;
  return INVITE_PERMISSIONS.filter((perm) => PERM_RANK[perm] <= own);
}

/**
 * Who can still be given a direct grant: organization members without one,
 * minus those this session may not change (itself, org admins for a project
 * admin).  `members` are org users ({username, role, disabled}).
 */
export function grantCandidates(session, members, grants) {
  const granted = new Set((grants || []).map((grant) => String(grant.username || "").toLowerCase()));
  return (members || []).filter((member) => !member.disabled
    && !granted.has(String(member.username || "").toLowerCase())
    && grantRowRules(session, member.username, member.role).editable);
}
