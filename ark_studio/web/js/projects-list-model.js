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
    return {
      id: p.id,
      name: p.name || p.id,
      status,
      permission,
      lastActive: p.my_last_active_at || p.updated || p.created || "",
      members: memberCount(p),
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
