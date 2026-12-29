// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure editing model & undo/redo patch queue for XMind (.xmind) Phase 2 (T-1184 / D-0998).
//
// Zero DOM dependency so it runs identically in browser and Node VM tests.
// Every mutating operation maps 1:1 to an allow-listed op accepted by
// POST /api/media/{id}/xmind/patch.

const MAX_HISTORY = 100;
const MAX_TITLE_LEN = 512;
const MAX_NOTES_LEN = 16384;
const MAX_LABELS = 32;
const MAX_MARKERS = 32;
const MAX_DEPTH = 64;

/** Deep-clones a JSON-serializable XMind workbook object. */
export function cloneWorkbook(wb) {
  return JSON.parse(JSON.stringify(wb || { sheets: [] }));
}

/** Validates and normalizes an optional http(s) URL; returns "" when empty, null if unsafe. */
export function normalizeSafeHttpUrl(raw) {
  const s = String(raw ?? "").trim();
  if (!s) return "";
  try {
    const u = new URL(s);
    if (u.protocol === "http:" || u.protocol === "https:") return u.href;
  } catch { /* invalid */ }
  return null;
}

/** Generates a compact unique topic id matching the server's xm- prefix. */
export function randomTopicId() {
  if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
    const buf = new Uint8Array(6);
    crypto.getRandomValues(buf);
    return `xm-${Array.from(buf, (b) => b.toString(16).padStart(2, "0")).join("")}`;
  }
  let hex = "";
  for (let i = 0; i < 12; i += 1) hex += Math.floor(Math.random() * 16).toString(16);
  return `xm-${hex}`;
}

/** Finds a sheet by id, falling back to the first sheet when sheetId is empty. */
export function findSheet(wb, sheetId = "") {
  const sheets = Array.isArray(wb?.sheets) ? wb.sheets : [];
  if (!sheets.length) return null;
  const sid = String(sheetId || "").trim();
  if (!sid) return sheets[0];
  return sheets.find((s) => String(s?.id || "") === sid) || null;
}

/** Locates a topic inside a sheet's root_topic or floating_topics trees. */
export function findTopicLocation(sheet, topicId) {
  const target = String(topicId || "").trim();
  if (!sheet || !target) return null;

  const walk = (node, parent, list, index, isRoot, isFloating, depth) => {
    if (!node || typeof node !== "object") return null;
    if (String(node.id || "") === target) {
      return { node, parent, list, index, isRoot, isFloating, depth };
    }
    const kids = Array.isArray(node.children) ? node.children : null;
    if (!kids) return null;
    for (let i = 0; i < kids.length; i += 1) {
      const hit = walk(kids[i], node, kids, i, false, isFloating, depth + 1);
      if (hit) return hit;
    }
    return null;
  };

  if (sheet.root_topic) {
    const hit = walk(sheet.root_topic, null, null, -1, true, false, 0);
    if (hit) return hit;
  }
  if (Array.isArray(sheet.floating_topics)) {
    for (let i = 0; i < sheet.floating_topics.length; i += 1) {
      const hit = walk(sheet.floating_topics[i], null, sheet.floating_topics, i, false, true, 0);
      if (hit) return hit;
    }
  }
  return null;
}

/** Returns true if targetId appears anywhere in root's descendants. */
export function isDescendantTopic(root, targetId) {
  const tid = String(targetId || "").trim();
  if (!root || !tid || !Array.isArray(root.children)) return false;
  for (const ch of root.children) {
    if (String(ch?.id || "") === tid || isDescendantTopic(ch, tid)) return true;
  }
  return false;
}

function cleanList(rawList, maxItems, maxItemLen) {
  const out = [];
  for (const item of Array.isArray(rawList) ? rawList : []) {
    const s = String(item ?? "").trim().slice(0, maxItemLen);
    if (s) out.push(s);
    if (out.length > maxItems) break;
  }
  return out;
}

/** Splits a comma/Chinese-comma separated string into trimmed entries. */
export function parseTagInput(raw) {
  return String(raw ?? "")
    .split(/[,，]/)
    .map((s) => s.trim())
    .filter(Boolean);
}

/**
 * Purely validates and applies one allow-listed patch op to a cloned workbook.
 * Returns `{ ok: true, workbook, op, createdId? }` or `{ ok: false, error }`.
 */
export function applyLocalOp(workbook, rawOp) {
  if (!rawOp || typeof rawOp !== "object") return { ok: false, error: "XMIND_INVALID_OP" };
  const next = cloneWorkbook(workbook);
  const opName = String(rawOp.op || "").trim();
  const sheet = findSheet(next, rawOp.sheet_id);
  if (!sheet) return { ok: false, error: "XMIND_NOT_FOUND" };
  const sheetId = String(sheet.id || "");

  switch (opName) {
    case "add_topic": {
      const parentId = String(rawOp.parent_id || "").trim();
      const parentLoc = findTopicLocation(sheet, parentId);
      if (!parentLoc) return { ok: false, error: "XMIND_NOT_FOUND" };
      if (parentLoc.depth + 1 > MAX_DEPTH) return { ok: false, error: "XMIND_LIMIT_EXCEEDED" };
      const title = String(rawOp.title ?? "").trim();
      if (title.length > MAX_TITLE_LEN) return { ok: false, error: "XMIND_LIMIT_EXCEEDED" };
      const id = String(rawOp.id || "").trim() || randomTopicId();
      if (findTopicLocation(sheet, id)) return { ok: false, error: "XMIND_INVALID_OP" };
      if (!Array.isArray(parentLoc.node.children)) parentLoc.node.children = [];
      const kids = parentLoc.node.children;
      const hasIdx = Number.isInteger(rawOp.index) && rawOp.index >= 0 && rawOp.index < kids.length;
      const pos = hasIdx ? rawOp.index : kids.length;
      kids.splice(pos, 0, { id, title, children: [] });
      const op = { op: "add_topic", sheet_id: sheetId, parent_id: parentId, id, title };
      if (hasIdx) op.index = pos;
      return { ok: true, workbook: next, op, createdId: id };
    }

    case "rename_topic": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      const title = String(rawOp.title ?? "").trim();
      if (title.length > MAX_TITLE_LEN) return { ok: false, error: "XMIND_LIMIT_EXCEEDED" };
      loc.node.title = title;
      return { ok: true, workbook: next, op: { op: "rename_topic", sheet_id: sheetId, topic_id: topicId, title } };
    }

    case "delete_topic": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      if (loc.isRoot || !loc.list) return { ok: false, error: "XMIND_INVALID_OP" };
      loc.list.splice(loc.index, 1);
      return { ok: true, workbook: next, op: { op: "delete_topic", sheet_id: sheetId, topic_id: topicId } };
    }

    case "move_topic": {
      const topicId = String(rawOp.topic_id || "").trim();
      const parentId = String(rawOp.parent_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      if (loc.isRoot || !loc.list) return { ok: false, error: "XMIND_INVALID_OP" };
      const dst = findTopicLocation(sheet, parentId);
      if (!dst) return { ok: false, error: "XMIND_NOT_FOUND" };
      if (parentId === topicId || isDescendantTopic(loc.node, parentId)) {
        return { ok: false, error: "XMIND_CYCLE" };
      }
      const [moved] = loc.list.splice(loc.index, 1);
      if (!Array.isArray(dst.node.children)) dst.node.children = [];
      const kids = dst.node.children;
      const hasIdx = Number.isInteger(rawOp.index) && rawOp.index >= 0 && rawOp.index < kids.length;
      const pos = hasIdx ? rawOp.index : kids.length;
      kids.splice(pos, 0, moved);
      const op = { op: "move_topic", sheet_id: sheetId, topic_id: topicId, parent_id: parentId };
      if (hasIdx) op.index = pos;
      return { ok: true, workbook: next, op };
    }

    case "set_notes": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      const notes = String(rawOp.notes ?? "");
      if (notes.length > MAX_NOTES_LEN) return { ok: false, error: "XMIND_LIMIT_EXCEEDED" };
      if (!notes.trim()) delete loc.node.notes;
      else loc.node.notes = notes;
      return { ok: true, workbook: next, op: { op: "set_notes", sheet_id: sheetId, topic_id: topicId, notes } };
    }

    case "set_labels": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      const labels = cleanList(rawOp.labels, MAX_LABELS, 128);
      if (labels.length > MAX_LABELS) return { ok: false, error: "XMIND_LIMIT_EXCEEDED" };
      if (!labels.length) delete loc.node.labels;
      else loc.node.labels = labels;
      return { ok: true, workbook: next, op: { op: "set_labels", sheet_id: sheetId, topic_id: topicId, labels } };
    }

    case "set_markers": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      const markers = cleanList(rawOp.markers, MAX_MARKERS, 96);
      if (markers.length > MAX_MARKERS) return { ok: false, error: "XMIND_LIMIT_EXCEEDED" };
      if (!markers.length) delete loc.node.markers;
      else loc.node.markers = markers;
      return { ok: true, workbook: next, op: { op: "set_markers", sheet_id: sheetId, topic_id: topicId, markers } };
    }

    case "set_href": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      const href = normalizeSafeHttpUrl(rawOp.href);
      if (href === null) return { ok: false, error: "XMIND_UNSAFE_URL" };
      if (!href) delete loc.node.href;
      else loc.node.href = href;
      return { ok: true, workbook: next, op: { op: "set_href", sheet_id: sheetId, topic_id: topicId, href } };
    }

    case "set_folded": {
      const topicId = String(rawOp.topic_id || "").trim();
      const loc = findTopicLocation(sheet, topicId);
      if (!loc) return { ok: false, error: "XMIND_NOT_FOUND" };
      const folded = Boolean(rawOp.folded);
      loc.node.folded = folded;
      return { ok: true, workbook: next, op: { op: "set_folded", sheet_id: sheetId, topic_id: topicId, folded } };
    }

    default:
      return { ok: false, error: "XMIND_INVALID_OP" };
  }
}

/** Creates an undo/redo XMind editor state bound to an expected file revision. */
export function createXmindEditorModel(initialWorkbook, initialRevision = "") {
  let baseWorkbook = cloneWorkbook(initialWorkbook);
  let workbook = cloneWorkbook(initialWorkbook);
  let revision = String(initialRevision || "");
  let pendingOps = [];
  const undoStack = [];
  const redoStack = [];

  const snap = () => ({ workbook: cloneWorkbook(workbook), ops: cloneWorkbook(pendingOps) });

  return {
    getWorkbook: () => workbook,
    getRevision: () => revision,
    getPendingOps: () => cloneWorkbook(pendingOps),
    getDirtyCount: () => pendingOps.length,
    isDirty: () => pendingOps.length > 0,
    canUndo: () => undoStack.length > 0,
    canRedo: () => redoStack.length > 0,
    apply(rawOp) {
      const res = applyLocalOp(workbook, rawOp);
      if (!res.ok) return res;
      undoStack.push(snap());
      if (undoStack.length > MAX_HISTORY) undoStack.shift();
      redoStack.length = 0;
      workbook = res.workbook;
      pendingOps = pendingOps.concat([res.op]);
      return res;
    },
    undo() {
      if (!undoStack.length) return false;
      redoStack.push(snap());
      const prev = undoStack.pop();
      workbook = prev.workbook;
      pendingOps = prev.ops;
      return true;
    },
    redo() {
      if (!redoStack.length) return false;
      undoStack.push(snap());
      const next = redoStack.pop();
      workbook = next.workbook;
      pendingOps = next.ops;
      return true;
    },
    discard() {
      workbook = cloneWorkbook(baseWorkbook);
      pendingOps = [];
      undoStack.length = 0;
      redoStack.length = 0;
    },
    commitSaved(nextWorkbook, nextRevision = "") {
      baseWorkbook = cloneWorkbook(nextWorkbook);
      workbook = cloneWorkbook(nextWorkbook);
      revision = String(nextRevision || "");
      pendingOps = [];
      undoStack.length = 0;
      redoStack.length = 0;
    },
    buildPatchPayload() {
      return {
        expected_sha256: revision,
        ops: cloneWorkbook(pendingOps),
      };
    },
  };
}
