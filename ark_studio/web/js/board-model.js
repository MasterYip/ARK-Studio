// Pure helpers for the message board (Execute › Board) and the personal
// board across projects (#/myboard), dependency-free (tests/js/board_model.test.mjs).
// Data: GET /api/me/board (server: internal/server/myboard.go).

/** Message kinds in board order (assignments are a kind of their own). */
export const MESSAGE_KINDS = ["decision", "review", "assigned", "reply", "session"];
/** Kinds the board can show. */
export const ALL_KINDS = MESSAGE_KINDS;

function time(value) {
  const t = Date.parse(value || "");
  return Number.isFinite(t) ? t : 0;
}

/** The time a message entered its state. */
export function messageAt(kind, item = {}) {
  if (kind === "session") return item.at || "";
  if (kind === "reply") return item.at || "";
  return item.since || "";
}

/**
 * One project's messages as a flat list, newest first with unseen ones
 * leading: `[{ kind, key, project, item, at, new, lines, title }]`.
 * Reply notices (replies and mentions) are listed only while unread, like
 * Needs you (2026-11-28).
 */
export function projectMessages(project = {}) {
  const groups = project.groups || {};
  const out = [];
  for (const kind of ALL_KINDS) {
    for (const item of Array.isArray(groups[kind]) ? groups[kind] : []) {
      if (!item || (kind === "reply" && !item.new)) continue;
      out.push({
        kind,
        source: kind,
        key: item.key || `${kind}:${item.id || item.uid}`,
        project: project.id || "",
        projectName: project.name || "",
        item,
        at: messageAt(kind, item),
        new: Boolean(item.new),
        lines: Array.isArray(item.lines) ? item.lines.filter(Boolean) : [],
        title: item.title || item.uid || (item.kind === "agent_reply" ? item.author_label || item.author_name || item.author : "") || item.id || "",
      });
    }
  }
  return sortMessages(out);
}

/** Unseen first, then newest first, then by key (stable). */
export function sortMessages(list = []) {
  return list.slice().sort((a, b) => (Number(b.new) - Number(a.new)) || (time(b.at) - time(a.at)) || String(a.key).localeCompare(String(b.key)));
}

/** `{ total, new, decision, review, reply, session }` of a message list. */
export function messageCounts(list = []) {
  const out = { total: list.length, new: 0 };
  for (const kind of MESSAGE_KINDS) out[kind] = 0;
  for (const m of list) {
    out[m.kind] = (out[m.kind] || 0) + 1;
    if (m.new) out.new += 1;
  }
  return out;
}

/** Only the messages of `kind` ("all" keeps every one). */
export function filterKind(list = [], kind = "all") {
  return kind && kind !== "all" ? list.filter((m) => m.kind === kind) : list;
}

/** `[{ kind, items }]` in MESSAGE_KINDS order, empty kinds kept (columns stay put). */
export function groupByKind(list = []) {
  return MESSAGE_KINDS.map((kind) => ({ kind, items: list.filter((m) => m.kind === kind) }));
}

/**
 * `[{ line, items }]` by the first line of each message ("" = no line, last).
 * Replies and sessions have no line of their own: they join the line of a
 * decision or review on the same unit when there is one.
 */
export function groupByLine(list = []) {
  const lineOfUid = new Map();
  for (const m of list) {
    const uid = m.item?.uid;
    if (uid && m.lines.length && !lineOfUid.has(uid)) lineOfUid.set(uid, m.lines[0]);
  }
  const lanes = new Map();
  for (const m of list) {
    const line = m.lines[0] || lineOfUid.get(m.item?.uid || m.item?.task_ref || "") || "";
    if (!lanes.has(line)) lanes.set(line, []);
    lanes.get(line).push(m);
  }
  return [...lanes.entries()]
    .map(([line, items]) => ({ line, items }))
    .sort((a, b) => {
      if (!a.line !== !b.line) return a.line ? -1 : 1;
      const an = a.items.filter((m) => m.new).length, bn = b.items.filter((m) => m.new).length;
      return (bn - an) || (time(b.items[0]?.at) - time(a.items[0]?.at)) || a.line.localeCompare(b.line);
    });
}

/** The inbox without one message (after an inline action), same shape. */
export function dropMessage(data = {}, projectId = "", source = "", key = "") {
  const projects = (data.projects || []).map((p) => {
    if (p.id !== projectId) return p;
    const groups = { ...(p.groups || {}) };
    groups[source] = (groups[source] || []).filter((item) => (item.key || `${source}:${item.id || item.uid}`) !== key);
    return { ...p, groups };
  });
  return { ...data, projects };
}

function hasActiveRuntime(p) {
  const pulse = p?.pulse;
  if (!pulse) return false;
  return Boolean(
    pulse.agents?.running || pulse.agents?.waiting || pulse.agents?.errored
    || pulse.gpu?.running || pulse.gpu?.queued || pulse.gpu?.failed,
  );
}

function healthRank(p) {
  switch (String(p?.pulse?.health || "").toLowerCase()) {
    case "alert": return 3;
    case "attention": return 2;
    case "healthy": return 1;
    default: return 0;
  }
}

/** Projects with messages or live runtime activity, unseen/alerts first (the global board). */
export function boardProjects(data = {}) {
  return (data.projects || [])
    .map((p) => ({ project: p, messages: projectMessages(p) }))
    .filter((entry) => entry.messages.length || hasActiveRuntime(entry.project))
    .sort((a, b) => (Number(b.messages.some((m) => m.new)) - Number(a.messages.some((m) => m.new)))
      || (healthRank(b.project) - healthRank(a.project))
      || (time(b.messages[0]?.at) - time(a.messages[0]?.at)));
}

/** Total and unseen messages of the inbox (topbar badge). */
export function boardTotals(data = {}) {
  let total = 0, fresh = 0;
  for (const p of data.projects || []) {
    const c = messageCounts(projectMessages(p));
    total += c.total;
    fresh += c.new;
  }
  return { total, new: fresh };
}

// ------------------------------------------------------------ task board
// Execute › Board: task columns with counts, progress and the latest update.

/** Board columns: statuses merged into five, in order. */
export const TASK_COLUMNS = [
  { id: "todo", statuses: ["inbox", "open"] },
  { id: "active", statuses: ["active"] },
  { id: "review", statuses: ["review"] },
  { id: "blocked", statuses: ["blocked"] },
  { id: "done", statuses: ["done"] },
];
export const DONE_RECENT_DAYS = 14;

/** The first line of a unit ("branch:" tag without the prefix), or "". */
export function unitLine(unit = {}) {
  const tag = (unit.tags || []).find((t) => typeof t === "string" && t.startsWith("branch:"));
  return tag ? tag.slice(7) : "";
}

/**
 * Progress of a task: its child units (`parents` names it) done of all, or,
 * with no children, the step its status stands for (todo 0, active 1,
 * review 2, done 3 of 3; blocked keeps the step it would have).
 */
export function taskProgress(unit = {}, childrenOf = new Map()) {
  const kids = childrenOf.get(unit.uid) || [];
  if (kids.length) {
    const done = kids.filter((k) => k.status === "done").length;
    return { mode: "children", done, total: kids.length, ratio: done / kids.length };
  }
  const step = { inbox: 0, open: 0, active: 1, blocked: 1, review: 2, done: 3 }[unit.status] ?? 0;
  return { mode: "steps", done: step, total: 3, ratio: step / 3 };
}

/** uid -> children, from every unit's `parents` list. */
export function childrenIndex(units = []) {
  const out = new Map();
  for (const u of units) {
    for (const p of Array.isArray(u.parents) ? u.parents : []) {
      const uid = typeof p === "string" ? p : p?.uid;
      if (!uid) continue;
      if (!out.has(uid)) out.set(uid, []);
      out.get(uid).push(u);
    }
  }
  return out;
}

/**
 * The board: `{ columns: [{ id, items, count }], hiddenDone, total, byStatus }`.
 * Done keeps the last DONE_RECENT_DAYS (`hiddenDone` older ones); items
 * are newest update first, high importance first within a day.
 */
export function taskBoard(tasks = [], { now = Date.now(), doneDays = DONE_RECENT_DAYS } = {}) {
  const imp = { p0: 0, p1: 1, p2: 2, p3: 3 };
  const order = (a, b) => (time(b.updated_at) - time(a.updated_at)) || ((imp[a.importance] ?? 2) - (imp[b.importance] ?? 2));
  let hiddenDone = 0;
  const columns = TASK_COLUMNS.map((col) => {
    let items = tasks.filter((u) => col.statuses.includes(u.status));
    if (col.id === "done") {
      const recent = items.filter((u) => now - time(u.updated_at) <= doneDays * 86400000);
      hiddenDone = items.length - recent.length;
      items = recent;
    }
    return { id: col.id, items: items.slice().sort(order), count: items.length };
  });
  const byStatus = {};
  for (const col of TASK_COLUMNS) byStatus[col.id] = tasks.filter((u) => col.statuses.includes(u.status)).length;
  return { columns, hiddenDone, total: tasks.length, byStatus };
}

/** Swimlanes: `[{ line, columns: [{ id, items }], total, done }]`, lines A-Z, no line last. */
export function taskLanes(board) {
  const lanes = new Map();
  for (const col of board.columns) {
    for (const u of col.items) {
      const line = unitLine(u);
      if (!lanes.has(line)) lanes.set(line, Object.fromEntries(TASK_COLUMNS.map((c) => [c.id, []])));
      lanes.get(line)[col.id].push(u);
    }
  }
  return [...lanes.entries()].map(([line, cols]) => {
    const columns = TASK_COLUMNS.map((c) => ({ id: c.id, items: cols[c.id] }));
    const total = columns.reduce((n, c) => n + c.items.length, 0);
    return { line, columns, total, done: cols.done.length };
  }).sort((a, b) => (!a.line !== !b.line ? (a.line ? -1 : 1) : a.line.localeCompare(b.line)));
}

/** The first meaningful line of a unit's excerpt (its latest note when it has dated lines). */
export function latestNote(unit = {}) {
  const text = String(unit.excerpt || "");
  const dated = text.match(/(?:^|\s)(20\d\d-\d\d-\d\d)[^\n]*$/);
  const source = dated ? text.slice(dated.index).trim() : text;
  return source.replace(/[#*_`>]+/g, "").replace(/\s+/g, " ").trim().slice(0, 140);
}

/**
 * Who put an item in its state, as a name: "agent:ana/codex" -> "codex",
 * "human:web:ana" -> "ana"; the browser's own actor ("human:ui") says
 * nothing, so the unit's assignee stands in.
 */
export function actorName(by = "", fallback = "") {
  let name = String(by || "");
  if (name.startsWith("agent:")) return name.slice(6).split("/").pop() || fallback;
  if (name.startsWith("human:")) name = name.split(":").pop();
  return name && name !== "ui" && name !== "web" ? name : fallback;
}
