// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Project capability helpers (T-0571).  The server sends project_capabilities
// (booleans edit_graph, edit_files, run_agents, use_gpu, manage_project,
// manage_members, plus allowed_gpu_servers) alongside project_permission
// (read|write|admin) and role (owner|admin|member|viewer).  Capabilities are
// the single source of truth for the features they name; project_permission
// is only a rank used as a fallback for sessions the server has not yet
// attached capabilities to (older server, or a synthetic cross-project
// session built from a project-list rank).  Local/single-user sessions, and
// sessions with no project_capabilities at all, keep full functionality.
//
// Archive/unarchive/delete/split/merge project and the interactive shell are
// NOT covered by any capability (they stay admin-only); use isProjectAdmin
// for those instead of canCap.
const PERMISSION_RANK = { read: 1, write: 2, admin: 3 };

// The permission rank a capability falls back to when a session has no
// project_capabilities (or the named capability is missing from it).
const CAPABILITY_FLOOR = {
  edit_graph: "write",
  edit_files: "write",
  run_agents: "write",
  use_gpu: "write",
  manage_project: "admin",
  manage_members: "admin",
};

/**
 * Whether `session` has capability `cap`.  True for local/single-user
 * sessions and when `session` is absent; otherwise the server's boolean when
 * present, else the project_permission rank against the capability's floor.
 */
export function canCap(session, cap) {
  if (!session || session.local) return true;
  const caps = session.project_capabilities;
  if (caps && typeof caps[cap] === "boolean") return caps[cap];
  const need = CAPABILITY_FLOOR[cap] || "write";
  return (PERMISSION_RANK[session.project_permission] || 0) >= (PERMISSION_RANK[need] || 0);
}

/**
 * Whether `session` is a project admin: local/single-user sessions, else
 * project_permission === "admin".  For archive/unarchive/delete/split/merge
 * and the interactive shell, which are admin-only and not a capability.
 */
export function isProjectAdmin(session) {
  if (!session) return false;
  if (session.local) return true;
  return session.project_permission === "admin";
}
