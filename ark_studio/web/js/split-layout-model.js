// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Recursive binary-tree split layout data model (T-0289 / P1.2).
//
// Pure & DOM-free so Node's test runner can import it directly.
//
// Tree node shapes:
//   Split: { type: "split", id, direction: "horizontal" | "vertical",
//            ratio: 0.5, minRatio?: 0.15, maxRatio?: 0.85, first: Node, second: Node }
//   Pane:  { type: "pane", id, title?, widget?: { kind, unit?, html?, pluginId?, viewId? },
//            collapsed?: boolean, maximized?: boolean, tabs?: [...] }

export const SPLIT_DIRECTIONS = ["horizontal", "vertical"];
export const WIDGET_KINDS = ["body", "comments", "media", "review-bar", "outline", "custom"];
export const DEFAULT_MIN_RATIO = 0.15;
export const DEFAULT_MAX_RATIO = 0.85;
export const MAX_SPLIT_DEPTH = 12;
export const MAX_SPLIT_NODES = 64;

let idCounter = 0;

function nextId(prefix) {
  idCounter += 1;
  return `${prefix}-${idCounter}`;
}

export function clampRatio(ratio, minRatio = DEFAULT_MIN_RATIO, maxRatio = DEFAULT_MAX_RATIO) {
  const lo = Number.isFinite(Number(minRatio)) ? Math.max(0.05, Math.min(0.45, Number(minRatio))) : DEFAULT_MIN_RATIO;
  const hi = Number.isFinite(Number(maxRatio)) ? Math.min(0.95, Math.max(0.55, Number(maxRatio))) : DEFAULT_MAX_RATIO;
  const n = Number(ratio);
  if (!Number.isFinite(n)) return 0.5;
  return Math.round(Math.max(lo, Math.min(hi, n)) * 1000) / 1000;
}

function cleanWidget(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const kind = String(raw.kind || "");
  if (!WIDGET_KINDS.includes(kind)) return null;
  const out = { kind };
  if (typeof raw.unit === "string" && raw.unit.trim()) out.unit = raw.unit.trim();
  if (typeof raw.html === "string") out.html = raw.html;
  if (typeof raw.pluginId === "string" && raw.pluginId.trim()) out.pluginId = raw.pluginId.trim();
  if (typeof raw.viewId === "string" && raw.viewId.trim()) out.viewId = raw.viewId.trim();
  return out;
}

function cleanTabs(raw) {
  if (!Array.isArray(raw) || !raw.length) return undefined;
  const tabs = [];
  for (const item of raw.slice(0, 20)) {
    if (!item || typeof item !== "object") continue;
    const id = String(item.id || "").trim();
    if (!id) continue;
    tabs.push({
      id,
      title: String(item.title || id).slice(0, 80),
      ...(cleanWidget(item.widget) ? { widget: cleanWidget(item.widget) } : {}),
    });
  }
  return tabs.length ? tabs : undefined;
}

export function createPaneNode(spec = {}) {
  const id = String(spec.id || nextId("pane")).trim();
  const widget = cleanWidget(spec.widget);
  const tabs = cleanTabs(spec.tabs);
  const node = {
    type: "pane",
    id,
    ...(spec.title !== undefined && spec.title !== null ? { title: String(spec.title).slice(0, 80) } : {}),
    ...(widget ? { widget } : {}),
    collapsed: Boolean(spec.collapsed),
    ...(spec.maximized ? { maximized: true } : {}),
    ...(tabs ? { tabs } : {}),
  };
  return node;
}

export function createSplitNode(spec = {}) {
  const direction = SPLIT_DIRECTIONS.includes(spec.direction) ? spec.direction : "horizontal";
  const minRatio = Number.isFinite(Number(spec.minRatio)) ? Math.max(0.05, Math.min(0.45, Number(spec.minRatio))) : DEFAULT_MIN_RATIO;
  const maxRatio = Number.isFinite(Number(spec.maxRatio)) ? Math.min(0.95, Math.max(0.55, Number(spec.maxRatio))) : DEFAULT_MAX_RATIO;
  const ratio = clampRatio(spec.ratio ?? 0.5, minRatio, maxRatio);
  return {
    type: "split",
    id: String(spec.id || nextId("split")).trim(),
    direction,
    ratio,
    minRatio,
    maxRatio,
    first: spec.first,
    second: spec.second,
  };
}

export function findNode(tree, id) {
  if (!tree || !id) return null;
  if (tree.id === id) return tree;
  if (tree.type === "split") {
    return findNode(tree.first, id) || findNode(tree.second, id);
  }
  return null;
}

export function listPanes(tree, out = []) {
  if (!tree) return out;
  if (tree.type === "pane") {
    out.push(tree);
  } else if (tree.type === "split") {
    listPanes(tree.first, out);
    listPanes(tree.second, out);
  }
  return out;
}

export function countPanes(tree) {
  return listPanes(tree).length;
}

export function getMaximizedPane(tree) {
  return listPanes(tree).find((p) => Boolean(p.maximized)) || null;
}

function uniqueId(tree, preferred, prefix) {
  let candidate = String(preferred || "").trim() || nextId(prefix);
  while (findNode(tree, candidate)) {
    candidate = nextId(prefix);
  }
  return candidate;
}

export function splitPane(tree, paneId, options = {}) {
  if (!tree || !paneId) return tree;
  const {
    direction = "horizontal",
    ratio = 0.5,
    newPane = {},
    position = "after",
    splitId = "",
    minRatio = DEFAULT_MIN_RATIO,
    maxRatio = DEFAULT_MAX_RATIO,
  } = options || {};
  if (!findNode(tree, paneId)) return tree;

  const createdPane = createPaneNode({
    ...newPane,
    id: uniqueId(tree, newPane?.id, "pane"),
  });
  const sid = uniqueId(tree, splitId, "split");

  function walk(node) {
    if (!node) return node;
    if (node.type === "pane") {
      if (node.id !== paneId) return node;
      const existing = { ...node, collapsed: false };
      if (existing.maximized) delete existing.maximized;
      const first = position === "before" ? createdPane : existing;
      const second = position === "before" ? existing : createdPane;
      return createSplitNode({ id: sid, direction, ratio, minRatio, maxRatio, first, second });
    }
    if (node.type === "split") {
      const nextFirst = walk(node.first);
      const nextSecond = walk(node.second);
      if (nextFirst === node.first && nextSecond === node.second) return node;
      return { ...node, first: nextFirst, second: nextSecond };
    }
    return node;
  }

  return walk(tree);
}

export function closePane(tree, paneId, { keepLast = false } = {}) {
  if (!tree || !paneId) return tree;
  if (tree.type === "pane") {
    if (tree.id !== paneId) return tree;
    return keepLast ? tree : null;
  }
  function walk(node) {
    if (!node) return null;
    if (node.type === "pane") {
      return node.id === paneId ? null : node;
    }
    if (node.type === "split") {
      const first = walk(node.first);
      const second = walk(node.second);
      if (first === null && second === null) return null;
      if (first === null) return second;
      if (second === null) return first;
      if (first === node.first && second === node.second) return node;
      return { ...node, first, second };
    }
    return node;
  }
  const result = walk(tree);
  if (result === null && keepLast) return tree;
  return result;
}

export function resizeSplit(tree, splitId, ratio) {
  if (!tree || !splitId) return tree;
  function walk(node) {
    if (!node || node.type !== "split") return node;
    if (node.id === splitId) {
      const nextRatio = clampRatio(ratio, node.minRatio, node.maxRatio);
      if (nextRatio === node.ratio) return node;
      return { ...node, ratio: nextRatio };
    }
    const first = walk(node.first);
    const second = walk(node.second);
    if (first === node.first && second === node.second) return node;
    return { ...node, first, second };
  }
  return walk(tree);
}

export function swapPanes(tree, idA, idB) {
  if (!tree || !idA || !idB || idA === idB) return tree;
  const paneA = findNode(tree, idA);
  const paneB = findNode(tree, idB);
  if (!paneA || !paneB || paneA.type !== "pane" || paneB.type !== "pane") return tree;

  function walk(node) {
    if (!node) return node;
    if (node.type === "pane") {
      if (node.id === idA) return { ...paneB };
      if (node.id === idB) return { ...paneA };
      return node;
    }
    if (node.type === "split") {
      const first = walk(node.first);
      const second = walk(node.second);
      if (first === node.first && second === node.second) return node;
      return { ...node, first, second };
    }
    return node;
  }
  return walk(tree);
}

export function toggleCollapsePane(tree, paneId, force = undefined) {
  if (!tree || !paneId) return tree;
  function walk(node) {
    if (!node) return node;
    if (node.type === "pane") {
      if (node.id !== paneId) return node;
      const collapsed = force === undefined ? !node.collapsed : Boolean(force);
      if (collapsed === Boolean(node.collapsed)) return node;
      const next = { ...node, collapsed };
      if (collapsed && next.maximized) delete next.maximized;
      return next;
    }
    if (node.type === "split") {
      const first = walk(node.first);
      const second = walk(node.second);
      if (first === node.first && second === node.second) return node;
      return { ...node, first, second };
    }
    return node;
  }
  return walk(tree);
}

export function maximizePane(tree, paneId) {
  if (!tree || !paneId) return tree;
  const target = findNode(tree, paneId);
  if (!target || target.type !== "pane") return tree;
  const nextMax = !target.maximized;

  function walk(node) {
    if (!node) return node;
    if (node.type === "pane") {
      if (node.id === paneId) {
        const next = { ...node, collapsed: false };
        if (nextMax) next.maximized = true;
        else delete next.maximized;
        return next;
      }
      if (node.maximized) {
        const next = { ...node };
        delete next.maximized;
        return next;
      }
      return node;
    }
    if (node.type === "split") {
      const first = walk(node.first);
      const second = walk(node.second);
      if (first === node.first && second === node.second) return node;
      return { ...node, first, second };
    }
    return node;
  }
  return walk(tree);
}

export function updatePane(tree, paneId, patch = {}) {
  if (!tree || !paneId || !patch || typeof patch !== "object") return tree;
  function walk(node) {
    if (!node) return node;
    if (node.type === "pane") {
      if (node.id !== paneId) return node;
      const merged = { ...node, ...patch, id: node.id, type: "pane" };
      if (patch.widget !== undefined) {
        const cleaned = cleanWidget(patch.widget);
        if (cleaned) merged.widget = cleaned;
        else delete merged.widget;
      }
      return merged;
    }
    if (node.type === "split") {
      const first = walk(node.first);
      const second = walk(node.second);
      if (first === node.first && second === node.second) return node;
      return { ...node, first, second };
    }
    return node;
  }
  return walk(tree);
}

export function validateSplitTree(tree) {
  const errors = [];
  const seenIds = new Set();
  let nodeCount = 0;

  function walk(node, depth) {
    if (!node || typeof node !== "object" || Array.isArray(node)) {
      errors.push("node must be an object");
      return;
    }
    nodeCount += 1;
    if (nodeCount > MAX_SPLIT_NODES) {
      errors.push("too many nodes");
      return;
    }
    if (depth > MAX_SPLIT_DEPTH) {
      errors.push("max split depth exceeded");
      return;
    }
    const id = typeof node.id === "string" ? node.id.trim() : "";
    if (!id) {
      errors.push("node missing id");
    } else if (seenIds.has(id)) {
      errors.push(`duplicate node id: ${id}`);
    } else {
      seenIds.add(id);
    }

    if (node.type === "pane") {
      if (node.widget !== undefined && node.widget !== null) {
        if (typeof node.widget !== "object" || !WIDGET_KINDS.includes(node.widget.kind)) {
          errors.push(`invalid widget kind on pane ${id}`);
        }
      }
      return;
    }
    if (node.type === "split") {
      if (!SPLIT_DIRECTIONS.includes(node.direction)) {
        errors.push(`invalid direction on split ${id}`);
      }
      const r = Number(node.ratio);
      if (!Number.isFinite(r) || r <= 0 || r >= 1) {
        errors.push(`invalid ratio on split ${id}`);
      }
      if (!node.first || !node.second) {
        errors.push(`split ${id} requires first and second children`);
        return;
      }
      walk(node.first, depth + 1);
      walk(node.second, depth + 1);
      return;
    }
    errors.push(`unknown node type: ${String(node.type)}`);
  }

  walk(tree, 0);
  return { ok: errors.length === 0, errors };
}

function normalizeNode(node) {
  if (!node || typeof node !== "object") return null;
  if (node.type === "pane") return createPaneNode(node);
  if (node.type === "split") {
    const first = normalizeNode(node.first);
    const second = normalizeNode(node.second);
    if (!first || !second) return first || second;
    return createSplitNode({ ...node, first, second });
  }
  return null;
}

export function serializeSplitTree(tree) {
  const valid = validateSplitTree(tree);
  if (!valid.ok) throw new Error(`Invalid split tree: ${valid.errors.join("; ")}`);
  return JSON.stringify(normalizeNode(tree));
}

export function deserializeSplitTree(raw, fallback = null) {
  if (!raw) return fallback;
  try {
    const parsed = typeof raw === "string" ? JSON.parse(raw) : raw;
    const valid = validateSplitTree(parsed);
    if (!valid.ok) return fallback;
    return normalizeNode(parsed);
  } catch {
    return fallback;
  }
}
