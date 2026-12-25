// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Topics view (a workbench view; a drawer on the topic page without the
// shell): stacked sections for Topics, Lines and the open topic's Outline,
// like the Editor's Explorer.
// This module keeps the trees, the search filter, the fold commands and the
// panel's stored state; pure and DOM-free (tests/js/topic_explorer_model.test.mjs).
import { sectionsModel } from "./explorer-sections-model.js";

export const EXPLORER_KEY = "ark.topic.explorer.v1";

export const sections = sectionsModel({
  ids: ["topics", "lines", "outline"],
  sizes: { topics: 260, lines: 180, outline: 320 },
  collapsed: { topics: false, lines: false, outline: false },
});

/** Section layout with Simple-mode awareness (hides Outline and avoids a maximized Outline collapsing Topics/Lines). */
export function explorerSectionLayout(sectionsState, { simple = false } = {}) {
  const effective = simple && sectionsState?.max === "outline" ? { ...sectionsState, max: "" } : sectionsState;
  return sections.sectionLayout(effective).map((item) => ({ ...item, hidden: Boolean(simple && item.id === "outline") }));
}

/** The view's stored state: the sections and the folded tree rows. */
export function parseExplorer(text) {
  let raw = null;
  try { raw = JSON.parse(text || "null"); } catch { raw = null; }
  const src = raw && typeof raw === "object" ? raw : {};
  return {
    sections: sections.normalizeSections(src.sections),
    folded: {
      topics: stringList(src.folded?.topics),
      lines: stringList(src.folded?.lines),
    },
  };
}

function stringList(value) {
  return Array.isArray(value) ? value.filter((item) => typeof item === "string").slice(0, 500) : [];
}

// ------------------------------------------------------------------- trees
// A tree is a flat pre-order list of rows { key, depth, parent, children }.

/**
 * Topics nested by part_of: a topic whose parents include another listed
 * topic sits under the first such parent.  Built-in topics stay first; the
 * order of the list is kept among siblings.  Cycles fall back to top level.
 */
export function topicTree(topics = []) {
  const list = (Array.isArray(topics) ? topics : []).filter((topic) => topic?.uid);
  const byUid = new Map(list.map((topic) => [topic.uid, topic]));
  const parentOf = new Map();
  for (const topic of list) {
    const parent = (topic.parents || []).map((item) => item?.uid).find((uid) => uid && uid !== topic.uid && byUid.has(uid));
    if (parent) parentOf.set(topic.uid, parent);
  }
  // Break cycles: a topic whose parent chain comes back to it is top level.
  for (const topic of list) {
    const seen = new Set([topic.uid]);
    for (let up = parentOf.get(topic.uid); up; up = parentOf.get(up)) {
      if (seen.has(up)) { parentOf.delete(topic.uid); break; }
      seen.add(up);
    }
  }
  const kids = new Map();
  for (const topic of list) {
    const parent = parentOf.get(topic.uid) || "";
    if (!kids.has(parent)) kids.set(parent, []);
    kids.get(parent).push(topic);
  }
  const rows = [];
  const walk = (parent, depth) => {
    for (const topic of kids.get(parent) || []) {
      rows.push({ key: topic.uid, depth, parent: parent || null, children: (kids.get(topic.uid) || []).length, topic });
      walk(topic.uid, depth + 1);
    }
  };
  walk("", 0);
  return rows;
}

/**
 * Lines of work as a tree by their path ("a/b/c" under "a/b" under "a").  A
 * path that is only the parent of other lines still gets a row (line: null).
 * Rows are sorted by name; `count` adds up the line's nodes and those of the
 * lines below it (what opening the line shows).
 */
export function lineTree(lines = []) {
  const list = (Array.isArray(lines) ? lines : []).filter((line) => line?.name);
  const byName = new Map();
  for (const line of list) if (!byName.has(line.name)) byName.set(line.name, line);
  const names = new Set();
  for (const name of byName.keys()) {
    const parts = name.split("/");
    for (let i = 1; i <= parts.length; i += 1) names.add(parts.slice(0, i).join("/"));
  }
  const sorted = [...names].sort((a, b) => a.localeCompare(b));
  const childCount = new Map();
  for (const name of sorted) {
    const parent = name.includes("/") ? name.slice(0, name.lastIndexOf("/")) : "";
    if (parent) childCount.set(parent, (childCount.get(parent) || 0) + 1);
  }
  // Pre-order: sorting by path segments keeps children right after their parent.
  sorted.sort((a, b) => {
    const x = a.split("/"), y = b.split("/");
    for (let i = 0; i < Math.min(x.length, y.length); i += 1) {
      if (x[i] !== y[i]) return x[i].localeCompare(y[i]);
    }
    return x.length - y.length;
  });
  const total = (name) => {
    let sum = 0;
    for (const [other, line] of byName) {
      if (other === name || other.startsWith(`${name}/`)) sum += Number(line.units) || 0;
    }
    return sum;
  };
  const rows = sorted.map((name) => {
    const line = byName.get(name) || null;
    const parent = name.includes("/") ? name.slice(0, name.lastIndexOf("/")) : null;
    return {
      key: name, depth: name.split("/").length - 1, parent, children: childCount.get(name) || 0,
      // The subtree size from the server counts a node with several of these
      // tags once, like the line view; the sum is the fallback.
      label: name.split("/").at(-1), line, count: line?.subtree || total(name),
      // The server rolls status and last activity up over the line and the
      // lines below it; a path-only row combines its child rows.
      status: line ? line.status || "active" : "", last: line ? line.last || "" : "",
    };
  });
  for (const row of [...rows].reverse()) {
    if (row.line) continue;
    const kids = rows.filter((other) => other.parent === row.key);
    row.status = combineLineStatus(kids.map((kid) => kid.status));
    row.last = kids.reduce((a, kid) => (kid.last > a ? kid.last : a), "");
  }
  return rows;
}

/**
 * The status of lines taken together (a path-only row, from its child rows):
 * stalled if any is, done only if all are, otherwise active if any is.
 */
export function combineLineStatus(list = []) {
  const all = list.filter(Boolean);
  if (!all.length) return "active";
  if (all.includes("stalled")) return "stalled";
  if (all.every((status) => status === "done")) return "done";
  return all.includes("active") ? "active" : "quiet";
}

/**
 * What a line row shows besides its name: `badge` the status when it is
 * not plain active (done / stalled / quiet), `last` the rolled-up last
 * activity ("" when unknown).
 */
export function lineRowMeta(row) {
  const status = row?.status || "active";
  return { badge: status === "active" ? null : status, last: row?.last || "" };
}

// ------------------------------------------------------- lines and topics
// A line and a topic are separate things.  A line opens as the line view
// (its tag: every node carrying it); a topic opens with its own members.  A
// line may be associated with a topic (needs-model.js branchTopicEntries:
// `topic`, via its rule or the tag it carries); each side links the other.

/** The ref a line row opens: the line's tag; a path that only holds other lines opens by its tag too. */
export function lineRowRef(row, lines = []) {
  if (row?.line) return row.line.tag || row.line.ref;
  const tagged = (Array.isArray(lines) ? lines : []).find((line) => String(line?.tag || "").includes(":"));
  const prefix = String(tagged?.tag || "branch:").split(":")[0];
  return `${prefix}:${row?.key || ""}`;
}

/**
 * The associations both ways: `topicOf` maps a line name to its topic
 * ({ uid, title, via }), `linesOf` a topic uid to its lines (by name).
 */
export function lineAssociations(lines = []) {
  const topicOf = new Map();
  const linesOf = new Map();
  for (const line of Array.isArray(lines) ? lines : []) {
    const uid = line?.topic?.uid;
    if (!line?.name || !uid) continue;
    topicOf.set(line.name, line.topic);
    if (!linesOf.has(uid)) linesOf.set(uid, []);
    linesOf.get(uid).push(line);
  }
  for (const list of linesOf.values()) list.sort((a, b) => a.name.localeCompare(b.name));
  return { topicOf, linesOf };
}

/**
 * Whether a row is the open one.  Topic rows match by uid, line rows by
 * tag, so a line and its associated topic never light up together.
 */
export function rowActive(kind, row, activeRef, lines = []) {
  if (!activeRef || !row) return false;
  return kind === "lines" ? lineRowRef(row, lines) === activeRef : row.key === activeRef;
}

// ------------------------------------------------------ several lines
// Ctrl/Cmd+click (or a long press on a phone) picks several lines; the page
// then shows their combined view: one ref, the tags joined by spaces (a tag
// holds no whitespace), which is also what the URL carries.  The server's
// combined page (GET /api/project/branch-topic with name repeated) uses the
// same ref as its topic uid.

/** Whether a ref names several lines (their combined view). */
export function isCombinedRef(ref) {
  return /\S\s+\S/.test(String(ref || "").trim());
}

/** The line tags a ref names: one for a line, several for a combined view. */
export function lineRefs(ref) {
  const out = [];
  for (const part of String(ref || "").trim().split(/\s+/)) {
    if (part.includes(":") && !out.includes(part)) out.push(part);
  }
  return out;
}

/** The ref of a set of lines: "" for none, the tag for one, else the tags in order joined by a space. */
export function combinedRef(refs = []) {
  const out = [];
  for (const ref of refs || []) {
    const tag = String(ref || "").trim();
    if (tag && !/\s/.test(tag) && !out.includes(tag)) out.push(tag);
  }
  return out.join(" ");
}

/** Ctrl/Cmd+click: the selection with `ref` added or taken out (the order of picking is kept). */
export function toggleLineSelection(selected = [], ref) {
  const list = (selected || []).filter(Boolean);
  if (!ref) return list;
  return list.includes(ref) ? list.filter((item) => item !== ref) : [...list, ref];
}

/**
 * Shift+click: the lines from `anchor` to `ref` in the order the rows show
 * (`rowRefs`), added to `selected`.  Without an anchor among the rows only
 * `ref` is added.
 */
export function rangeLineSelection(rowRefs = [], anchor, ref, selected = []) {
  const at = rowRefs.indexOf(ref);
  const from = rowRefs.indexOf(anchor);
  const pick = at < 0 ? [] : from < 0 ? [ref] : rowRefs.slice(Math.min(at, from), Math.max(at, from) + 1);
  const out = (selected || []).filter(Boolean);
  for (const item of pick) if (!out.includes(item)) out.push(item);
  return out;
}

/**
 * Where a multi-selection starts: the lines of the open ref (a combined
 * view, or the single open line), else nothing.
 */
export function selectionBase(selected = [], activeRef = "") {
  if (selected?.length) return [...selected];
  return lineRefs(activeRef);
}

/**
 * Whether a line row is part of the selection: a combined view lights up
 * each of its lines.
 */
export function rowSelected(row, selected = [], lines = []) {
  return Boolean(row) && (selected || []).includes(lineRowRef(row, lines));
}

/**
 * The line names a timeline graph gives lanes to in a combined view (the
 * names behind each tag), or null outside one.
 */
export function laneLines(ref) {
  if (!isCombinedRef(ref)) return null;
  return lineRefs(ref).map((tag) => tag.slice(tag.indexOf(":") + 1));
}

/** Rows shown under the fold state: descendants of a folded row are hidden. */
export function visibleRows(rows = [], folded = new Set()) {
  const out = [];
  let hideBelow = Infinity;
  for (const row of rows) {
    if (row.depth > hideBelow) continue;
    hideBelow = Infinity;
    out.push(row);
    if (folded.has(row.key) && row.children) hideBelow = row.depth;
  }
  return out;
}

/**
 * Rows whose text matches `query` (case-insensitive, every word), with the
 * rows above them so the tree still reads.  An empty query keeps every row.
 */
export function searchRows(rows = [], query = "", textOf = (row) => row.key) {
  const words = String(query || "").toLowerCase().split(/\s+/).filter(Boolean);
  if (!words.length) return rows;
  const byKey = new Map(rows.map((row) => [row.key, row]));
  const keep = new Set();
  for (const row of rows) {
    const text = String(textOf(row) || "").toLowerCase();
    if (!words.every((word) => text.includes(word))) continue;
    for (let at = row; at && !keep.has(at.key); at = byKey.get(at.parent)) keep.add(at.key);
  }
  return rows.filter((row) => keep.has(row.key));
}

/** The keys from the root down to `key` (to unfold the way to a row). */
export function ancestorKeys(rows = [], key) {
  const byKey = new Map(rows.map((row) => [row.key, row]));
  const out = [];
  const seen = new Set([key]);
  for (let at = byKey.get(byKey.get(key)?.parent); at; at = byKey.get(at.parent)) {
    if (seen.has(at.key)) break;
    seen.add(at.key);
    out.unshift(at.key);
  }
  return out;
}

// ----------------------------------------------------------------- outline
/** A topic's members as outline rows (members arrive in pre-order with member.depth/parent). */
export function outlineRows(members = []) {
  const list = Array.isArray(members) ? members : [];
  return list.map((unit, index) => {
    const depth = unit.member?.depth || 0;
    let children = 0;
    for (let next = index + 1; next < list.length; next += 1) {
      const d = list[next].member?.depth || 0;
      if (d <= depth) break;
      if (d === depth + 1) children += 1;
    }
    return { key: unit.id, depth, parent: unit.member?.parent ?? null, children, unit };
  });
}

/**
 * One fold command over outline rows (the Ctrl+K chords, the buttons):
 * returns the new folded set.  `foldable` limits which keys can be folded;
 * `focus` is the row the per-row commands act on.
 */
export function foldCommand(rows = [], folded = new Set(), command = {}, { foldable = null, focus = null } = {}) {
  const can = foldable || new Set(rows.filter((row) => row.children).map((row) => row.key));
  let next = new Set(folded);
  const subtree = (key) => {
    const at = rows.findIndex((row) => row.key === key);
    if (at < 0) return [];
    const out = [key];
    for (let i = at + 1; i < rows.length && rows[i].depth > rows[at].depth; i += 1) out.push(rows[i].key);
    return out;
  };
  switch (command.cmd) {
    case "unfoldAll": next = new Set(); break;
    case "foldAll": next = new Set(can); break;
    case "foldLevel": for (const row of rows) if (row.depth === (command.level || 1) - 1) next.add(row.key); break;
    case "showLevel":
      next = new Set(rows.filter((row) => row.depth >= (command.level || 1) - 1 && can.has(row.key)).map((row) => row.key));
      break;
    case "foldRecursive": for (const key of subtree(focus)) next.add(key); break;
    case "unfoldRecursive": for (const key of subtree(focus)) next.delete(key); break;
    case "fold": if (focus != null) next.add(focus); break;
    case "unfold": if (focus != null) next.delete(focus); break;
    case "toggle":
      if (focus != null) { if (next.has(focus)) next.delete(focus); else next.add(focus); }
      break;
    default: return next;
  }
  return new Set([...next].filter((key) => can.has(key)));
}

// ------------------------------------------------------- line row menu
// Right-click on a line row: copy its path or tag, rename / move it (people
// who may write; the server moves the lines below it along), open it, or add
// it to the combined view of the open lines.

/**
 * The menu of a line row: `[{ id, label (i18n key), icon, disabled?, hint?,
 * copy? } | { separator: true }]`.  `ref` is the row's tag (lineRowRef),
 * `canRename` whether the person may write, `openRefs` the lines open now.
 */
export function lineMenuItems(row, { ref = "", canRename = false, openRefs = [], allowCombine = true } = {}) {
  const name = String(row?.key || "");
  const tag = String(ref || "");
  const open = Array.isArray(openRefs) ? openRefs : [];
  const shown = open.includes(tag);
  const items = [
    { id: "copy-name", label: "topic.ex.menu.copy_name", icon: "copy", copy: name, hint: name },
    { id: "copy-tag", label: "topic.ex.menu.copy_tag", icon: "copy", copy: tag, hint: tag },
    { separator: true },
    { id: "rename", label: "lines.rename", icon: "edit", disabled: !canRename || !name,
      ...(canRename ? {} : { title: "topic.ex.menu.rename_denied" }) },
    { separator: true },
    { id: "open", label: "topic.ex.menu.open", icon: "external" },
  ];
  if (allowCombine) {
    items.push({ id: "combine", label: "topic.ex.menu.combine", icon: "layers", disabled: !open.length || shown });
  }
  return items;
}
