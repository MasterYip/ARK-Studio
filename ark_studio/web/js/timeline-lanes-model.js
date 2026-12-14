// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, DOM-free lane-folding model for the Timeline Graph (T-0610).
// Supports both global fold-to-depth ("collapse to N levels") and per-line
// collapse/expand (including intermediate ancestors without direct nodes,
// such as "rua/sandbox" over "rua/sandbox/infra" + "rua/sandbox/repo").

export const TIMELINE_LANES_DEFAULTS = Object.freeze({
  maxDepth: 0, // 0 = all levels expanded; 1..N = fold deeper lines to level N
  collapsed: Object.freeze([]),
  expanded: Object.freeze([]),
});

const STORE_PREFIX = "ark.timelineLanes.v1";

function cleanPathList(raw) {
  if (!Array.isArray(raw)) return [];
  const seen = new Set();
  const out = [];
  for (const item of raw) {
    const p = String(item || "").trim().replace(/^\/+|\/+$/g, "");
    if (!p || seen.has(p)) continue;
    seen.add(p);
    out.push(p);
  }
  return out;
}

export function normalizeTimelineLaneSettings(raw) {
  const v = raw && typeof raw === "object" && !Array.isArray(raw) ? raw : {};
  const d = Number(v.maxDepth);
  const maxDepth = Number.isFinite(d) && d > 0 ? Math.min(20, Math.floor(d)) : 0;
  return {
    maxDepth,
    collapsed: cleanPathList(v.collapsed),
    expanded: cleanPathList(v.expanded),
  };
}

export function loadTimelineLaneSettings(storage, key) {
  if (!storage || !key) return normalizeTimelineLaneSettings(null);
  try {
    return normalizeTimelineLaneSettings(JSON.parse(storage.getItem(`${STORE_PREFIX}:${key}`) || "null"));
  } catch {
    return normalizeTimelineLaneSettings(null);
  }
}

export function saveTimelineLaneSettings(storage, key, settings) {
  const clean = normalizeTimelineLaneSettings(settings);
  if (!storage || !key) return clean;
  try {
    if (!clean.maxDepth && !clean.collapsed.length && !clean.expanded.length) {
      storage.removeItem(`${STORE_PREFIX}:${key}`);
    } else {
      storage.setItem(`${STORE_PREFIX}:${key}`, JSON.stringify(clean));
    }
  } catch { /* storage unavailable */ }
  return clean;
}

export function lineDepth(path) {
  return path ? String(path).split("/").filter(Boolean).length : 0;
}

export function isDescendantLine(child, ancestor) {
  return Boolean(child && ancestor && child !== ancestor && child.startsWith(`${ancestor}/`));
}

/** Resolve the effective lane path for a raw research line under `settings`. */
export function resolveFoldedLine(rawLine, settings) {
  if (!rawLine) return null;
  const s = normalizeTimelineLaneSettings(settings);
  const parts = String(rawLine).split("/").filter(Boolean);
  if (!parts.length) return null;
  const collapsedSet = new Set(s.collapsed);
  const expandedSet = new Set(s.expanded);

  // 1. Explicit per-line collapse wins (shallowest ancestor first).
  for (let k = 1; k < parts.length; k += 1) {
    const prefix = parts.slice(0, k).join("/");
    if (collapsedSet.has(prefix)) return prefix;
  }

  // 2. Global depth fold (unless locally expanded step-by-step).
  if (s.maxDepth > 0 && parts.length > s.maxDepth) {
    let target = s.maxDepth;
    while (target < parts.length && expandedSet.has(parts.slice(0, target).join("/"))) {
      target += 1;
    }
    return parts.slice(0, target).join("/");
  }

  return parts.join("/");
}

/** Toggle folding on a single line path (handles both explicit and depth-folded lanes). */
export function toggleTimelineLineFold(settings, linePath, { currentlyCollapsed = false } = {}) {
  const s = normalizeTimelineLaneSettings(settings);
  const target = String(linePath || "").trim().replace(/^\/+|\/+$/g, "");
  if (!target) return s;
  const collapsed = new Set(s.collapsed);
  const expanded = new Set(s.expanded);
  const depth = lineDepth(target);

  if (currentlyCollapsed) {
    collapsed.delete(target);
    if (s.maxDepth > 0 && depth >= s.maxDepth) expanded.add(target);
  } else {
    for (const p of [...expanded]) {
      if (p === target || isDescendantLine(p, target)) expanded.delete(p);
    }
    if (!(s.maxDepth > 0 && depth >= s.maxDepth)) collapsed.add(target);
  }
  return normalizeTimelineLaneSettings({
    maxDepth: s.maxDepth,
    collapsed: [...collapsed],
    expanded: [...expanded],
  });
}

/** Update global fold-to-depth (`0` = expand all levels) cleanly. */
export function setTimelineMaxDepth(settings, maxDepth) {
  const s = normalizeTimelineLaneSettings(settings);
  const d = Number(maxDepth);
  const nextDepth = Number.isFinite(d) && d > 0 ? Math.min(20, Math.floor(d)) : 0;
  // Keep explicit collapses shallower than nextDepth; clear local overrides.
  const collapsed = nextDepth > 0 ? s.collapsed.filter((p) => lineDepth(p) < nextDepth) : s.collapsed;
  return normalizeTimelineLaneSettings({ maxDepth: nextDepth, collapsed, expanded: [] });
}

export function resetTimelineLaneSettings() {
  return normalizeTimelineLaneSettings(null);
}

/**
 * Apply lane folding across `rawLines` (per-node raw research line or null)
 * and compute rich metadata for every rendered lane plus the collapsible tree
 * used by the toolbar popover.
 */
export function applyTimelineLaneFolding(rawLines = [], rawSettings = null) {
  const settings = normalizeTimelineLaneSettings(rawSettings);
  const foldedLines = new Array(rawLines.length);
  const rawSet = new Set();
  const prefixNodeCount = new Map();
  const prefixRawDescendants = new Map();
  const firstSeen = new Map();
  let maxLineDepth = 0;

  for (let i = 0; i < rawLines.length; i += 1) {
    const raw = rawLines[i];
    if (!raw) {
      foldedLines[i] = null;
      continue;
    }
    rawSet.add(raw);
    const parts = raw.split("/").filter(Boolean);
    if (parts.length > maxLineDepth) maxLineDepth = parts.length;
    for (let k = 1; k <= parts.length; k += 1) {
      const p = parts.slice(0, k).join("/");
      prefixNodeCount.set(p, (prefixNodeCount.get(p) || 0) + 1);
      if (!firstSeen.has(p)) firstSeen.set(p, i);
      if (k < parts.length) {
        if (!prefixRawDescendants.has(p)) prefixRawDescendants.set(p, new Set());
        prefixRawDescendants.get(p).add(raw);
      }
    }
    foldedLines[i] = resolveFoldedLine(raw, settings);
  }

  const foldedDistinct = new Set(foldedLines.filter(Boolean));
  const absorbedByLane = new Map();
  for (let i = 0; i < rawLines.length; i += 1) {
    const raw = rawLines[i];
    const folded = foldedLines[i];
    if (!raw || !folded || raw === folded) continue;
    if (!absorbedByLane.has(folded)) absorbedByLane.set(folded, new Set());
    absorbedByLane.get(folded).add(raw);
  }

  const laneMeta = new Map();
  for (const name of foldedDistinct) {
    const absorbed = absorbedByLane.get(name);
    const foldedChildren = absorbed ? absorbed.size : 0;
    let hasVisibleChildren = false;
    for (const other of foldedDistinct) {
      if (isDescendantLine(other, name)) {
        hasVisibleChildren = true;
        break;
      }
    }
    laneMeta.set(name, {
      foldedChildren,
      hasChildren: hasVisibleChildren,
      collapsed: foldedChildren > 0,
      rawChildren: absorbed ? [...absorbed].sort() : [],
    });
  }

  // Collapsible prefixes (every ancestor line that has at least 1 raw child line).
  const collapsible = [...prefixRawDescendants.entries()]
    .map(([path, descSet]) => {
      const absorbed = absorbedByLane.get(path);
      const foldedHere = Boolean(absorbed && absorbed.size > 0);
      const foldedByAncestor = !foldedDistinct.has(path)
        && [...foldedDistinct].some((l) => isDescendantLine(path, l));
      return {
        path,
        depth: lineDepth(path),
        childLines: descSet.size,
        nodeCount: prefixNodeCount.get(path) || 0,
        collapsed: foldedHere,
        hiddenByAncestor: foldedByAncestor,
        first: firstSeen.get(path) ?? 0,
      };
    })
    .sort((a, b) => a.path.localeCompare(b.path));

  return {
    lines: foldedLines,
    laneMeta,
    maxLineDepth,
    collapsible,
    prefixNodeCount,
    activeFoldCount: settings.collapsed.length,
    isFiltered: settings.maxDepth > 0 || settings.collapsed.length > 0,
  };
}

/** Curated harmonious ARK family accent hues for top-level research lines. */
export const TIMELINE_FAMILY_HUES = Object.freeze([
  "#3b82f6", // blue
  "#14b8a6", // teal
  "#8b5cf6", // violet
  "#d97706", // amber
  "#f43f5e", // rose
  "#6366f1", // indigo
  "#10b981", // emerald
  "#06b6d4", // cyan
]);

function hashLineFamily(name) {
  let h = 2166136261;
  const text = String(name || "");
  for (let i = 0; i < text.length; i += 1) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 16777619);
  }
  return h >>> 0;
}

/** Map each top-level `rootLine` to its deterministic order-of-appearance index. */
export function buildTimelineRootIndexMap(lanes = []) {
  const map = new Map();
  for (const lane of lanes || []) {
    if (!lane || (lane.kind !== "line" && lane.kind !== "line_header")) continue;
    const root = lane.rootLine || (lane.name ? String(lane.name).split("/")[0] : "");
    if (root && !map.has(root)) map.set(root, map.size);
  }
  return map;
}

/**
 * Compute family-hued, depth-graded visual tokens for a timeline lane.
 * Top-level `rootLine` gets a consistent family accent; deeper sub-lines step
 * lighter in background/stripe intensity and indent by 24px per depth level.
 */
export function timelineLaneStyle(lane, { rootIndexMap = null, dark = false } = {}) {
  const kind = lane?.kind || "loose";
  if (kind !== "line" && kind !== "line_header") {
    return {
      accent: null,
      bgAlpha: dark ? 0.05 : 0.04,
      stripeAlpha: 0,
      stripeWidth: 0,
      dividerAlpha: dark ? 0.24 : 0.22,
      guideAlpha: 0,
      fontWeight: 500,
      indentPx: 0,
    };
  }
  const root = lane.rootLine || (lane.name ? String(lane.name).split("/")[0] : "");
  let idx;
  if (rootIndexMap instanceof Map && rootIndexMap.has(root)) {
    idx = rootIndexMap.get(root);
  } else if (rootIndexMap && typeof rootIndexMap === "object" && Object.prototype.hasOwnProperty.call(rootIndexMap, root)) {
    idx = rootIndexMap[root];
  } else {
    idx = hashLineFamily(root);
  }
  const accent = TIMELINE_FAMILY_HUES[Math.abs(Number(idx) || 0) % TIMELINE_FAMILY_HUES.length];
  const depth = Math.max(0, Math.floor(Number(lane.depth) || 0));
  const isHeader = kind === "line_header";
  let bgAlpha;
  if (isHeader) {
    bgAlpha = depth === 0
      ? (dark ? 0.14 : 0.095)
      : depth === 1
        ? (dark ? 0.085 : 0.06)
        : (dark ? 0.05 : 0.035);
  } else {
    bgAlpha = depth === 0
      ? (dark ? 0.10 : 0.07)
      : depth === 1
        ? (dark ? 0.065 : 0.045)
        : (dark ? 0.035 : 0.024);
  }
  return {
    accent,
    bgAlpha,
    stripeAlpha: depth === 0 ? 0.82 : depth === 1 ? 0.52 : 0.30,
    stripeWidth: depth === 0 ? 3.5 : 2.5,
    dividerAlpha: dark ? 0.22 : 0.18,
    guideAlpha: dark ? 0.28 : 0.22,
    fontWeight: depth === 0 ? 700 : depth === 1 ? 620 : 520,
    indentPx: depth * 24,
  };
}

/** Hit-test a screen point against recorded timeline lane header interactive boxes. */
export function hitTestTimelineLaneHeader(hits = [], x = 0, y = 0) {
  for (const box of hits || []) {
    if (x >= box.x0 && x <= box.x1 && y >= box.y0 && y <= box.y1) return box;
  }
  return null;
}

/** Compact toolbar badge text when lane folding is active, else "". */
export function timelineLaneBadge(settings, lang = "zh") {
  const s = normalizeTimelineLaneSettings(settings);
  if (s.maxDepth > 0 && s.collapsed.length > 0) {
    return lang === "zh" ? `${s.maxDepth}层·+${s.collapsed.length}` : `L${s.maxDepth}·+${s.collapsed.length}`;
  }
  if (s.maxDepth > 0) return lang === "zh" ? `${s.maxDepth}层` : `L${s.maxDepth}`;
  if (s.collapsed.length > 0) return lang === "zh" ? `折${s.collapsed.length}` : `${s.collapsed.length}`;
  return "";
}
