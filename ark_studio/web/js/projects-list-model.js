// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Personal › My projects and Admin › Project storage: the
// projects a person can see, with their state, the person's permission and
// last activity, and only the actions they may take.  Pure so tests can
// check it without a DOM.

const RANK = { owner: 4, admin: 3, write: 2, read: 1 };

/** "archived", "demo" or "active". */
export function projectStatus(project) {
  if (project?.archived) return "archived";
  if (project?.demo || project?.id === "ark-demo") return "demo";
  return "active";
}

/** Members: user grants plus team grants, or null when the list hides them. */
export function memberCount(project) {
  const users = Array.isArray(project?.grants) ? project.grants.length : null;
  const teams = Array.isArray(project?.team_grants) ? project.team_grants.length : 0;
  return users === null ? null : users + teams;
}

/** Human-readable byte size ("0 B", "428 KB", "14.3 MB", "1.25 GB"). */
export function formatBytes(bytes) {
  if (bytes === null || bytes === undefined || bytes === "") return "—";
  const n = Number(bytes);
  if (!Number.isFinite(n) || n < 0) return "—";
  if (n < 1024) return `${Math.round(n)} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let val = n / 1024;
  let u = 0;
  while (val >= 1024 && u < units.length - 1) {
    val /= 1024;
    u += 1;
  }
  const fixed = val >= 100 ? val.toFixed(0) : val >= 10 ? val.toFixed(1) : val.toFixed(2);
  return `${fixed.replace(/\.0+$/, "").replace(/(\.\d*[1-9])0+$/, "$1")} ${units[u]}`;
}

/**
 * Rows for the list.  `admin` (Admin › Project storage) adds the folder;
 * `local` (one shared current project) limits archiving to the open project,
 * because a request there always acts on it.  Sorted: in use first by last
 * activity, then archived; the open project first among equals.
 */
export function projectRows(projects, { admin = false, local = false, openId = "" } = {}) {
  const rows = (projects || []).filter((p) => p && p.id).map((p) => {
    const permission = p.permission || (local ? "admin" : "read");
    const status = projectStatus(p);
    const isAdmin = (RANK[permission] || 0) >= RANK.admin;
    const dbBytes = typeof p.db_bytes === "number" && Number.isFinite(p.db_bytes) ? p.db_bytes : null;
    const attachmentsBytes = typeof p.attachments_bytes === "number" && Number.isFinite(p.attachments_bytes) ? p.attachments_bytes : null;
    const sizeBytes = typeof p.size_bytes === "number" && Number.isFinite(p.size_bytes)
      ? p.size_bytes
      : (dbBytes !== null || attachmentsBytes !== null ? (dbBytes || 0) + (attachmentsBytes || 0) : null);
    return {
      id: p.id,
      name: p.name || p.id,
      status,
      permission,
      lastActive: p.my_last_active_at || p.updated || p.created || "",
      members: memberCount(p),
      dbBytes,
      attachmentsBytes,
      sizeBytes,
      location: admin ? (p.path || p.folder || "") : "",
      open: p.id === openId,
      actions: {
        open: p.id !== openId,
        export: (RANK[permission] || 0) >= RANK.read,
        archive: isAdmin && status !== "demo" && (!local || p.id === openId),
      },
    };
  });
  const time = (row) => Date.parse(row.lastActive) || 0;
  return rows.sort((a, b) => (a.status === "archived") - (b.status === "archived")
    || (b.open - a.open) || (time(b) - time(a)) || a.name.localeCompare(b.name));
}
