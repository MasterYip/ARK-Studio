// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home layout model v2 (T-0865 / T-0873 / D-0749):
// Dual-zone free-form 12-column widget board around an exclusive full-width
// single-column Feed band, strict per-widget minimum supported shapes,
// vertical zero-gap compaction and adaptive horizontal auto-layout (via
// home-board-packer.js). Pure: no DOM or network, tested in Node.
import {
  HOME_WIDGET_SCOPES, PLUGIN_HOME_WIDGET_ID_RE, columnsPixelWidth, minColsForWidth,
  normalizeCustomHomeWidgetSpec, packWidgetGroup, projectAdaptiveZone, rectsOverlap, resolveBoardDrop,
} from "./home-board-packer.js";

export { HOME_WIDGET_SCOPES, PLUGIN_HOME_WIDGET_ID_RE, columnsPixelWidth, minColsForWidth };

export const HOME_LAYOUT_KEY = "ark.homeLayout.v1";
export const HOME_LAYOUT_PENDING_KEY = "ark.homeLayout.pending.v1";
export const HOME_LAYOUT_VERSION = 2;
export const HOME_FEED_LAYOUTS = ["reading", "waterfall", "lines"];
export const LEGACY_FEED_LAYOUT_KEYS = Object.freeze({
  simple: "ark.simpleFeed.layout.v1",
  full: "ark.fullFeed.layout.v1",
});

export const HOME_GRID_COLUMNS = 12;
export const HOME_GRID_MAX_ROWS = 400;
export const HOME_GRID_MAX_HEIGHT = 24;
export const HOME_LAYOUT_HISTORY_LIMIT = 50;
const DORMANT_PLUGIN_DEF = Object.freeze({
  minW: 2, maxW: 12, minH: 2, maxH: 12, x: 0, y: 0, w: 4, h: 4,
  minPxWidth: 220, heightMode: "scroll", hideable: true, defaultHidden: true, custom: true, dormant: true,
});

export const HOME_WIDGETS = [
  { id: "hero", container: "top", labelKey: "home.layout.widget.hero", icon: "home", x: 0, y: 0, w: 7, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 5, minPxWidth: 250, heightMode: "flow", shapes: [[3, 2], [4, 3], [6, 3], [7, 4], [12, 3]] },
  { id: "pulse", container: "top", labelKey: "home.layout.widget.pulse", icon: "activity", x: 7, y: 0, w: 5, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 5, minPxWidth: 230, heightMode: "flow", shapes: [[3, 2], [4, 3], [5, 4], [6, 4], [12, 3]] },
  { id: "starter", container: "page", hideable: false, builtInFullWidth: true, hideInEdit: true, labelKey: "home.layout.widget.starter", icon: "terminal", x: 0, y: 4, w: 12, h: 3, minW: 12, maxW: 12, minH: 2, maxH: 5, minPxWidth: 260, heightMode: "flow", shapes: [[12, 3]] },
  { id: "agents", container: "monitors_grid", labelKey: "home.layout.widget.agents", icon: "cpu", x: 0, y: 7, w: 4, h: 4, minW: 2, maxW: 12, minH: 3, maxH: 8, minPxWidth: 220, heightMode: "scroll", shapes: [[3, 3], [4, 4], [6, 4], [4, 6], [6, 6], [12, 5]] },
  { id: "gpu", container: "monitors_grid", labelKey: "home.layout.widget.gpu", icon: "activity", x: 4, y: 7, w: 4, h: 4, minW: 2, maxW: 12, minH: 3, maxH: 8, minPxWidth: 220, heightMode: "scroll", shapes: [[3, 3], [4, 4], [6, 4], [4, 6], [6, 6], [12, 5]] },
  { id: "devices", container: "monitors_grid", labelKey: "home.layout.widget.devices", icon: "monitor", x: 8, y: 7, w: 4, h: 4, minW: 2, maxW: 12, minH: 3, maxH: 8, minPxWidth: 210, heightMode: "scroll", shapes: [[3, 3], [4, 4], [6, 4], [4, 6], [6, 6], [12, 5]] },
  { id: "quota_health", container: "monitors_strips", labelKey: "home.layout.widget.quota_health", icon: "target", x: 0, y: 11, w: 12, h: 2, minW: 2, maxW: 12, minH: 2, maxH: 3, minPxWidth: 220, heightMode: "flow", shapes: [[3, 2], [4, 2], [6, 2], [12, 2]] },
  { id: "cost_budget", container: "monitors_strips", labelKey: "home.layout.widget.cost_budget", icon: "activity", x: 0, y: 13, w: 12, h: 2, minW: 2, maxW: 12, minH: 2, maxH: 4, minPxWidth: 230, heightMode: "flow", defaultHidden: true, shapes: [[3, 2], [4, 2], [6, 3], [12, 2]] },
  { id: "checklist", container: "page", hideable: false, builtInFullWidth: true, hideInEdit: true, labelKey: "home.layout.widget.checklist", icon: "tasks", x: 0, y: 13, w: 12, h: 5, minW: 12, maxW: 12, minH: 3, maxH: 7, minPxWidth: 260, heightMode: "flow", shapes: [[12, 5]] },
  { id: "feed", container: "page", hideable: false, exclusiveRow: true, labelKey: "home.layout.widget.feed", icon: "inbox", x: 0, y: 18, w: 12, h: 6, minW: 12, maxW: 12, minH: 6, maxH: 12, minPxWidth: 320, heightMode: "flow", shapes: [[12, 6]] },
  { id: "pipeline", container: "side", labelKey: "home.layout.widget.pipeline", icon: "route", x: 0, y: 24, w: 6, h: 4, minW: 2, maxW: 12, minH: 3, maxH: 5, minPxWidth: 220, heightMode: "flow", shapes: [[3, 3], [4, 4], [6, 4], [12, 4]] },
  { id: "team", container: "side", labelKey: "home.layout.widget.team", icon: "user", x: 6, y: 24, w: 6, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 6, minPxWidth: 240, heightMode: "scroll", shapes: [[3, 2], [4, 3], [6, 4], [6, 5], [12, 4]] },
  { id: "due", container: "grid", labelKey: "home.layout.widget.due", icon: "clock", x: 0, y: 28, w: 3, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 7, minPxWidth: 190, heightMode: "scroll", shapes: [[2, 2], [3, 3], [3, 4], [4, 4], [6, 4], [6, 6]] },
  { id: "research", container: "grid", labelKey: "home.layout.widget.research", icon: "bulb", x: 3, y: 28, w: 3, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 6, minPxWidth: 190, heightMode: "scroll", shapes: [[2, 2], [3, 3], [3, 4], [4, 4], [6, 4], [12, 4]] },
  { id: "support", container: "grid", labelKey: "home.layout.widget.support", icon: "play", x: 6, y: 28, w: 3, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 6, minPxWidth: 190, heightMode: "scroll", shapes: [[2, 2], [3, 3], [3, 4], [4, 4], [6, 4], [12, 4]] },
  { id: "activity", container: "grid", labelKey: "home.layout.widget.activity", icon: "list", x: 9, y: 28, w: 3, h: 4, minW: 2, maxW: 12, minH: 2, maxH: 7, minPxWidth: 185, heightMode: "scroll", shapes: [[2, 2], [3, 3], [3, 4], [4, 4], [6, 4], [6, 6]] },
];

export const HOME_MONITOR_WIDGET_IDS = Object.freeze(["agents", "gpu", "devices", "quota_health", "cost_budget"]);
export const HOME_LEGACY_MONITOR_ID = "monitors";
export const HOME_LAYOUT_GROUPS = [
  { container: "top", labelKey: "home.layout.group.top" },
  { container: "page", labelKey: "home.layout.group.page" },
  { container: "monitors_grid", labelKey: "home.layout.group.monitors_grid" },
  { container: "monitors_strips", labelKey: "home.layout.group.monitors_strips" },
  { container: "side", labelKey: "home.layout.group.side" },
  { container: "grid", labelKey: "home.layout.group.grid" },
];

const WIDGET_BY_ID = new Map(HOME_WIDGETS.map((widget) => [widget.id, widget]));
const CUSTOM_WIDGETS = new Map();
const CUSTOM_WIDGET_LISTENERS = new Set();
const LEGACY_MONITORS_WIDGET = Object.freeze({
  id: HOME_LEGACY_MONITOR_ID, legacy: true, container: "page",
  labelKey: "home.layout.widget.monitors", icon: "activity", hideable: false,
});
export const HOME_WIDGET_IDS = Object.freeze(HOME_WIDGETS.map((widget) => widget.id));
export const DEFAULT_HOME_ORDER = HOME_WIDGET_IDS;
const V1_DEFAULT_ORDER = [
  "hero", "pulse", "starter", "monitors", "agents", "gpu", "devices",
  "quota_health", "cost_budget", "checklist", "feed", "pipeline", "team",
  "due", "research", "support", "activity",
];

const clampInt = (value, min, max) => Math.max(min, Math.min(max, value));
const toInt = (value, fallback) => (typeof value === "number" && Number.isFinite(value) ? Math.round(value) : fallback);
const DEFAULT_FEED = Object.freeze({ simple: "reading", full: "lines" });
const defOf = (id) => WIDGET_BY_ID.get(id) || CUSTOM_WIDGETS.get(id) || null;
export const isPluginHomeWidgetId = (id) => typeof id === "string" && PLUGIN_HOME_WIDGET_ID_RE.test(id);
const knownOrDormantDef = (id) => defOf(id) || (isPluginHomeWidgetId(id) ? { ...DORMANT_PLUGIN_DEF, id } : null);
const orderIndex = (id) => {
  const idx = HOME_WIDGET_IDS.indexOf(id);
  if (idx >= 0) return idx;
  let pos = 1000;
  for (const key of CUSTOM_WIDGETS.keys()) {
    if (key === id) return pos;
    pos += 1;
  }
  return 2000;
};

function notifyCustomWidgets(detail) {
  for (const fn of [...CUSTOM_WIDGET_LISTENERS]) {
    try { fn(detail); } catch { /* listener errors stay local */ }
  }
}

export function onHomeWidgetsChanged(fn) {
  if (typeof fn !== "function") return () => {};
  CUSTOM_WIDGET_LISTENERS.add(fn);
  return () => CUSTOM_WIDGET_LISTENERS.delete(fn);
}

export function registerHomeWidget(spec) {
  const def = normalizeCustomHomeWidgetSpec(spec, {
    isReserved: (id) => WIDGET_BY_ID.has(id) || id === HOME_LEGACY_MONITOR_ID,
  });
  CUSTOM_WIDGETS.set(def.id, def);
  notifyCustomWidgets({ action: "register", id: def.id, def });
  return () => {
    if (CUSTOM_WIDGETS.get(def.id) === def) unregisterHomeWidget(def.id);
  };
}

export function unregisterHomeWidget(id) {
  const key = String(id || "");
  if (!CUSTOM_WIDGETS.has(key)) return false;
  CUSTOM_WIDGETS.delete(key);
  notifyCustomWidgets({ action: "unregister", id: key });
  return true;
}

export function clearCustomHomeWidgets() {
  if (!CUSTOM_WIDGETS.size) return;
  const ids = [...CUSTOM_WIDGETS.keys()];
  CUSTOM_WIDGETS.clear();
  notifyCustomWidgets({ action: "clear", ids });
}

export function isHomeWidgetInScope(defOrId, scope = "project") {
  const def = typeof defOrId === "string" ? defOf(defOrId) : defOrId;
  if (!def) return false;
  if (!def.custom) return true;
  const s = HOME_WIDGET_SCOPES.includes(scope) ? scope : "project";
  return Array.isArray(def.scopes) ? def.scopes.includes(s) : s === "project";
}

export function listHomeWidgets({ scope = "" } = {}) {
  const all = [...HOME_WIDGETS, ...CUSTOM_WIDGETS.values()];
  return scope ? all.filter((def) => isHomeWidgetInScope(def, scope)) : all;
}

export function homeLayoutWidget(id) {
  return defOf(id) || (id === HOME_LEGACY_MONITOR_ID ? LEGACY_MONITORS_WIDGET : null);
}

export function minColsForWidget(id, containerWidth = 0, gap = 12) {
  return minColsForWidth(defOf(id), containerWidth, gap);
}

export function widgetShapesFor(id, { containerWidth = 0, gap = 12 } = {}) {
  const def = defOf(id);
  if (!def) return [];
  const effMinW = minColsForWidth(def, containerWidth, gap);
  const raw = (def.shapes || [[def.w, def.h]]).map(([w, h]) => ({ w, h }));
  if (!containerWidth || containerWidth <= 0) return raw;
  const filtered = raw.filter((shape) => shape.w >= effMinW);
  if (!filtered.some((shape) => shape.w === effMinW)) {
    filtered.unshift({ w: effMinW, h: def.minH });
  }
  return filtered;
}

function normalizeFeed(rawFeed, fallback = DEFAULT_FEED) {
  const raw = rawFeed && typeof rawFeed === "object" && !Array.isArray(rawFeed) ? rawFeed : {};
  return {
    simple: HOME_FEED_LAYOUTS.includes(raw.simple) ? raw.simple : fallback.simple,
    full: HOME_FEED_LAYOUTS.includes(raw.full) ? raw.full : fallback.full,
  };
}

const defaultWidgetFor = (def) => ({ id: def.id, x: def.x, y: def.y, w: def.w, h: def.h, hidden: Boolean(def.defaultHidden) });
const cloneWidget = (widget) => ({ id: widget.id, x: widget.x, y: widget.y, w: widget.w, h: widget.h, hidden: Boolean(widget.hidden) });

function canonicalWidgets(widgets) {
  const byId = new Map();
  const dormant = [];
  for (const widget of Array.isArray(widgets) ? widgets : []) {
    if (!widget || typeof widget.id !== "string" || byId.has(widget.id)) continue;
    if (defOf(widget.id)) byId.set(widget.id, widget);
    else if (isPluginHomeWidgetId(widget.id)) {
      byId.set(widget.id, widget);
      dormant.push(widget.id);
    }
  }
  const out = HOME_WIDGETS.map((def) => cloneWidget(byId.get(def.id) || defaultWidgetFor(def)));
  for (const def of CUSTOM_WIDGETS.values()) out.push(cloneWidget(byId.get(def.id) || defaultWidgetFor(def)));
  for (const id of dormant) out.push(cloneWidget(byId.get(id)));
  return out;
}

function readingOrder(widgets) {
  return [...widgets]
    .sort((a, b) => (a.y - b.y) || (a.x - b.x) || (orderIndex(a.id) - orderIndex(b.id)) || a.id.localeCompare(b.id))
    .map((widget) => widget.id);
}

const fillOptsOf = (layout) => ({
  autoFillWidth: layout?.autoFillWidth !== false,
  autoFillHeight: layout?.autoFillHeight !== false,
});

function makeLayout(widgets, feed, preset = "custom", { autoFillWidth = true, autoFillHeight = true } = {}) {
  const canon = canonicalWidgets(widgets);
  return {
    v: HOME_LAYOUT_VERSION,
    widgets: canon,
    feed: normalizeFeed(feed),
    preset: ["original", "current", "compact"].includes(preset) ? preset : "custom",
    autoFillWidth: autoFillWidth !== false,
    autoFillHeight: autoFillHeight !== false,
    order: readingOrder(canon),
    hidden: canon.filter((w) => w.hidden).map((w) => w.id),
  };
}

function freezeLayout(layout) {
  return Object.freeze({
    ...layout,
    widgets: Object.freeze(layout.widgets.map((widget) => Object.freeze({ ...widget }))),
    feed: Object.freeze({ ...layout.feed }),
    order: Object.freeze([...layout.order]),
    hidden: Object.freeze([...layout.hidden]),
  });
}

// ---------------------------------------------------------------- grid math
export function homeWidgetsOverlap(a, b) {
  return rectsOverlap(a, b);
}

export function clampHomeWidgetRect(widget, def = knownOrDormantDef(widget?.id)) {
  if (!def) return null;
  const fixedFull = Boolean(def.exclusiveRow || def.builtInFullWidth);
  const maxW = Math.min(def.maxW || HOME_GRID_COLUMNS, HOME_GRID_COLUMNS);
  const maxH = Math.min(def.maxH || HOME_GRID_MAX_HEIGHT, HOME_GRID_MAX_ROWS);
  const w = fixedFull ? HOME_GRID_COLUMNS : clampInt(toInt(widget.w, def.w), def.minW, maxW);
  const h = clampInt(toInt(widget.h, def.h), def.minH, maxH);
  const x = fixedFull ? 0 : clampInt(toInt(widget.x, def.x), 0, HOME_GRID_COLUMNS - w);
  const y = clampInt(toInt(widget.y, def.y), 0, HOME_GRID_MAX_ROWS - h);
  const hidden = def.hideable === false ? false : Boolean(widget.hidden);
  return { id: def.id, x, y, w, h, hidden };
}

export function resolveHomeWidgetOverlaps(widgets, { pinned = null, compact = true } = {}) {
  const entries = widgets.map((widget) => {
    const def = knownOrDormantDef(widget.id);
    return def ? clampHomeWidgetRect(widget, def) : { ...widget };
  });
  const byId = new Map(entries.map((widget) => [widget.id, widget]));
  const isDormant = (id) => !defOf(id) && isPluginHomeWidgetId(id);
  const feed = byId.get("feed");
  if (!feed) {
    packWidgetGroup(entries.filter((item) => !item.hidden && !isDormant(item.id)), {
      startY: 0, pinned: pinned && !byId.get(pinned)?.hidden ? pinned : null, compact, orderOf: orderIndex,
    });
    return widgets.map((widget) => byId.get(widget.id));
  }
  feed.x = 0;
  feed.w = HOME_GRID_COLUMNS;
  feed.hidden = false;
  const feedMid = feed.y + feed.h / 2;
  const upper = [];
  const lower = [];
  for (const item of entries) {
    if (item.id === "feed" || item.hidden || isDormant(item.id)) continue;
    if (item.id === pinned ? item.y < feedMid : item.y < feed.y) upper.push(item);
    else lower.push(item);
  }
  packWidgetGroup(upper, { startY: 0, pinned: upper.some((i) => i.id === pinned) ? pinned : null, compact, orderOf: orderIndex });
  const upperBottom = upper.reduce((max, item) => Math.max(max, item.y + item.h), 0);
  feed.y = Math.min(compact ? upperBottom : Math.max(upperBottom, feed.y), HOME_GRID_MAX_ROWS - feed.h);
  packWidgetGroup(lower, { startY: feed.y + feed.h, pinned: lower.some((i) => i.id === pinned) ? pinned : null, compact, orderOf: orderIndex });
  return widgets.map((widget) => byId.get(widget.id));
}

export function compactHomeWidgets(widgets) {
  return resolveHomeWidgetOverlaps(widgets, { compact: true });
}

export const DEFAULT_HOME_LAYOUT = freezeLayout(makeLayout(
  resolveHomeWidgetOverlaps(HOME_WIDGETS.map(defaultWidgetFor)),
  DEFAULT_FEED,
  "original",
));

const COMPACT_VISIBLE = new Set(["hero", "pulse", "starter", "checklist", "feed"]);
export const HOME_LAYOUT_PRESETS = Object.freeze({
  original: DEFAULT_HOME_LAYOUT,
  current: freezeLayout(makeLayout(
    resolveHomeWidgetOverlaps(HOME_WIDGETS.map((def) => ({ ...defaultWidgetFor(def), hidden: false }))),
    { simple: "reading", full: "reading" }, "current",
  )),
  compact: freezeLayout(makeLayout(
    resolveHomeWidgetOverlaps(HOME_WIDGETS.map((def) => ({ ...defaultWidgetFor(def), hidden: !COMPACT_VISIBLE.has(def.id) }))),
    { simple: "reading", full: "lines" }, "compact",
  )),
});
export const HOME_LAYOUT_PRESET_IDS = Object.freeze(["original", "current", "compact"]);

export function defaultHomeLayout() {
  return makeLayout(DEFAULT_HOME_LAYOUT.widgets.map(cloneWidget), DEFAULT_HOME_LAYOUT.feed, "original");
}

export function findFreeHomeSlot(widgets, w, h, { startY = 0 } = {}) {
  for (let y = Math.max(0, startY); y + h <= HOME_GRID_MAX_ROWS; y += 1) {
    for (let x = 0; x + w <= HOME_GRID_COLUMNS; x += 1) {
      const rect = { x, y, w, h };
      if (!widgets.some((widget) => !widget.hidden && rectsOverlap(rect, widget))) return { x, y };
    }
  }
  return { x: 0, y: startY };
}

export function snapHomeGridPosition({
  clientX = 0, clientY = 0, rect = {}, colWidth = 1, rowHeight = 1, gap = 0,
  offsetX = 0, offsetY = 0, w = 1, h = 1, maxRows = HOME_GRID_MAX_ROWS,
} = {}) {
  const stepX = Math.max(1, colWidth + gap);
  const stepY = Math.max(1, rowHeight + gap);
  const x = clampInt(Math.round((clientX - offsetX - (Number(rect.left) || 0)) / stepX), 0, HOME_GRID_COLUMNS - Math.max(1, w));
  const y = clampInt(Math.round((clientY - offsetY - (Number(rect.top) || 0)) / stepY), 0, Math.max(0, maxRows - Math.max(1, h)));
  return { x, y };
}

export function projectAdaptiveBoard(layout, { activeIds = null, containerWidth = 1200, gap = 12, editing = false, autoFillWidth } = {}) {
  const normalized = normalizeHomeLayout(layout);
  const fillW = autoFillWidth === undefined ? normalized.autoFillWidth : Boolean(autoFillWidth);
  const feed = normalized.widgets.find((item) => item.id === "feed") || defaultWidgetFor(WIDGET_BY_ID.get("feed"));
  const activeSet = activeIds instanceof Set ? activeIds : (Array.isArray(activeIds) ? new Set(activeIds) : null);
  const isActive = (item) => item.id === "feed" || (!item.hidden && (!activeSet || activeSet.has(item.id)));
  const upperRaw = [];
  const lowerRaw = [];
  for (const item of normalized.widgets) {
    if (item.id === "feed" || !isActive(item)) continue;
    if (item.y < feed.y) upperRaw.push(item);
    else lowerRaw.push(item);
  }
  const upper = projectAdaptiveZone(upperRaw, { containerWidth, gap, defOf, orderOf: orderIndex, editing, autoFillWidth: fillW });
  const lower = projectAdaptiveZone(lowerRaw, { containerWidth, gap, defOf, orderOf: orderIndex, editing, autoFillWidth: fillW });
  return {
    upper,
    feed: { ...feed, renderX: 0, renderW: HOME_GRID_COLUMNS, heightMode: "flow" },
    lower,
    adapted: upper.adapted || lower.adapted,
  };
}

export function homeWidgetZone(layout, id) {
  if (id === "feed") return "feed";
  const normalized = normalizeHomeLayout(layout);
  const feed = normalized.widgets.find((item) => item.id === "feed");
  const widget = normalized.widgets.find((item) => item.id === id);
  return !widget || !feed || widget.y < feed.y ? "upper" : "lower";
}

// ------------------------------------------------------ pure board operations
export function moveHomeWidget(layout, id, x, y) {
  const normalized = normalizeHomeLayout(layout);
  const widget = normalized.widgets.find((item) => item.id === id);
  const def = defOf(id);
  if (!widget || !def || def.exclusiveRow || def.builtInFullWidth) return normalized;
  const target = clampHomeWidgetRect({ ...widget, x: toInt(x, widget.x), y: toInt(y, widget.y) }, def);
  if (target.x === widget.x && target.y === widget.y) return normalized;
  const widgets = normalized.widgets.map((item) => (item.id === id ? { ...item, x: target.x, y: target.y } : { ...item }));
  return makeLayout(resolveHomeWidgetOverlaps(widgets, { pinned: id }), normalized.feed, "custom", fillOptsOf(normalized));
}

export function moveHomeWidgetBy(layout, id, dx, dy) {
  const normalized = normalizeHomeLayout(layout);
  const widget = normalized.widgets.find((item) => item.id === id);
  const def = defOf(id);
  if (!widget || !def || def.exclusiveRow || def.builtInFullWidth) return normalized;
  const feed = normalized.widgets.find((item) => item.id === "feed");
  const stepY = toInt(dy, 0);
  let nextY = widget.y + stepY;
  if (feed && stepY !== 0) {
    if (widget.y < feed.y && nextY + widget.h > feed.y && stepY > 0) nextY = feed.y + feed.h;
    else if (widget.y >= feed.y && nextY < feed.y + feed.h && stepY < 0) nextY = Math.max(0, feed.y - widget.h);
  }
  return moveHomeWidget(normalized, id, widget.x + toInt(dx, 0), nextY);
}

export function moveHomeWidgetToZone(layout, id, zone) {
  const normalized = normalizeHomeLayout(layout);
  const widget = normalized.widgets.find((item) => item.id === id);
  const feed = normalized.widgets.find((item) => item.id === "feed");
  const def = defOf(id);
  if (!widget || !feed || !def || def.exclusiveRow || def.builtInFullWidth) return normalized;
  if (zone === "upper") {
    const targetY = Math.max(0, feed.y - 1);
    const widgets = normalized.widgets.map((item) => {
      if (item.id === id) return { ...item, x: 0, y: targetY };
      if (item.id === "feed" || item.y >= feed.y) return { ...item, y: item.y + widget.h };
      return { ...item };
    });
    return makeLayout(resolveHomeWidgetOverlaps(widgets), normalized.feed, "custom", fillOptsOf(normalized));
  }
  if (zone === "lower") {
    const widgets = normalized.widgets.map((item) => {
      if (item.id === id) return { ...item, x: 0, y: feed.y + feed.h };
      if (item.y >= feed.y + feed.h) return { ...item, y: item.y + widget.h };
      return { ...item };
    });
    return makeLayout(resolveHomeWidgetOverlaps(widgets, { pinned: id }), normalized.feed, "custom", fillOptsOf(normalized));
  }
  return normalized;
}

/** Pure WYSIWYG drop resolver shared by live drag preview and pointerup commit (T-0980). */
export function dropHomeWidget(layout, id, intent = {}) {
  const normalized = normalizeHomeLayout(layout);
  const dropped = resolveBoardDrop(normalized.widgets, id, intent, {
    defOf,
    orderOf: orderIndex,
    autoFillWidth: normalized.autoFillWidth !== false,
  });
  if (!dropped) return normalized;
  const next = makeLayout(resolveHomeWidgetOverlaps(dropped), normalized.feed, "custom", fillOptsOf(normalized));
  return sameHomeLayout(next, normalized) ? normalized : next;
}

export function resizeHomeWidget(layout, id, w, h) {
  const normalized = normalizeHomeLayout(layout);
  const widget = normalized.widgets.find((item) => item.id === id);
  const def = defOf(id);
  if (!widget || !def || def.exclusiveRow || def.builtInFullWidth) return normalized;
  const maxW = Math.min(def.maxW || HOME_GRID_COLUMNS, HOME_GRID_COLUMNS);
  const nextW = clampInt(toInt(w, widget.w), def.minW, maxW);
  const target = clampHomeWidgetRect({ ...widget, x: Math.min(widget.x, HOME_GRID_COLUMNS - nextW), w: nextW, h: toInt(h, widget.h) }, def);
  if (target.x === widget.x && target.y === widget.y && target.w === widget.w && target.h === widget.h) return normalized;
  const widgets = normalized.widgets.map((item) => (item.id === id ? { ...target } : { ...item }));
  return makeLayout(resolveHomeWidgetOverlaps(widgets, { pinned: id }), normalized.feed, "custom", fillOptsOf(normalized));
}

export function applyHomeWidgetShape(layout, id, w, h) {
  return resizeHomeWidget(layout, id, w, h);
}

export function setHomeFillOptions(layout, { autoFillWidth, autoFillHeight } = {}) {
  const normalized = normalizeHomeLayout(layout);
  const nextW = autoFillWidth === undefined ? normalized.autoFillWidth : Boolean(autoFillWidth);
  const nextH = autoFillHeight === undefined ? normalized.autoFillHeight : Boolean(autoFillHeight);
  if (nextW === normalized.autoFillWidth && nextH === normalized.autoFillHeight) return normalized;
  return makeLayout(normalized.widgets, normalized.feed, "custom", {
    autoFillWidth: nextW,
    autoFillHeight: nextH,
  });
}

export function addHomeWidget(layout, id, rect = {}) {
  const normalized = normalizeHomeLayout(layout);
  const widget = normalized.widgets.find((item) => item.id === id);
  const def = defOf(id);
  if (!widget || !def) return normalized;
  if (!widget.hidden && !Object.keys(rect).length) return normalized;
  const target = clampHomeWidgetRect({
    ...widget, x: rect.x ?? widget.x, y: rect.y ?? widget.y, w: rect.w ?? widget.w, h: rect.h ?? widget.h, hidden: false,
  }, def);
  if (target.x === widget.x && target.y === widget.y && target.w === widget.w && target.h === widget.h && !widget.hidden) return normalized;
  const widgets = normalized.widgets.map((item) => (item.id === id ? target : { ...item }));
  return makeLayout(resolveHomeWidgetOverlaps(widgets, { pinned: id }), normalized.feed, "custom", fillOptsOf(normalized));
}

export function removeHomeWidget(layout, id) {
  const normalized = normalizeHomeLayout(layout);
  const widget = normalized.widgets.find((item) => item.id === id);
  const def = defOf(id);
  if (!widget || !def || def.hideable === false || widget.hidden) return normalized;
  const widgets = normalized.widgets.map((item) => (item.id === id ? { ...item, hidden: true } : { ...item }));
  return makeLayout(resolveHomeWidgetOverlaps(widgets), normalized.feed, "custom", fillOptsOf(normalized));
}

export function isWidgetVisible(layout, id) {
  if (id === "feed") return true;
  if (id === HOME_LEGACY_MONITOR_ID) return HOME_MONITOR_WIDGET_IDS.some((child) => isWidgetVisible(layout, child));
  const def = defOf(id);
  if (!def) return false;
  if (def.hideable === false) return true;
  return !normalizeHomeLayout(layout).widgets.find((widget) => widget.id === id)?.hidden;
}

export function setWidgetVisible(layout, id, visible) {
  const normalized = normalizeHomeLayout(layout);
  const def = defOf(id);
  if (!def || def.hideable === false) return normalized;
  return visible ? addHomeWidget(normalized, id) : removeHomeWidget(normalized, id);
}

export function restoreHomeLayout() {
  return defaultHomeLayout();
}

// ---------------------------------------------------------------- v1 -> v2
function expandV1Order(rawOrder) {
  const seen = new Set();
  const out = [];
  const push = (id) => { if (!seen.has(id)) { seen.add(id); out.push(id); } };
  const add = (id) => {
    if (id === HOME_LEGACY_MONITOR_ID) for (const monitor of HOME_MONITOR_WIDGET_IDS) push(monitor);
    else if (WIDGET_BY_ID.has(id)) push(id);
  };
  for (const id of Array.isArray(rawOrder) ? rawOrder : V1_DEFAULT_ORDER) if (typeof id === "string") add(id);
  if (!out.length) for (const id of V1_DEFAULT_ORDER) add(id);
  for (const id of HOME_WIDGET_IDS) push(id);
  return out;
}

function migrateV1HomeLayout(raw) {
  const ordered = expandV1Order(raw.order);
  const hiddenSet = new Set();
  for (const id of Array.isArray(raw.hidden) ? raw.hidden : []) {
    if (typeof id !== "string" || id === "feed") continue;
    if (id === HOME_LEGACY_MONITOR_ID) for (const monitor of HOME_MONITOR_WIDGET_IDS) hiddenSet.add(monitor);
    else if (WIDGET_BY_ID.has(id)) hiddenSet.add(id);
  }
  const feed = normalizeFeed(raw.feed, DEFAULT_HOME_LAYOUT.feed);
  const isDefault = ordered.join(",") === HOME_WIDGET_IDS.join(",")
    && hiddenSet.size === 1 && hiddenSet.has("cost_budget")
    && feed.simple === DEFAULT_HOME_LAYOUT.feed.simple && feed.full === DEFAULT_HOME_LAYOUT.feed.full;
  if (isDefault) return defaultHomeLayout();
  const feedIdx = ordered.indexOf("feed");
  const above = ordered.slice(0, feedIdx >= 0 ? feedIdx : ordered.length);
  const below = feedIdx >= 0 ? ordered.slice(feedIdx + 1) : [];
  const placed = [];
  const packIds = (ids, startY) => {
    const local = [];
    for (const id of ids) {
      const def = WIDGET_BY_ID.get(id);
      if (!def) continue;
      const hidden = hiddenSet.has(id);
      const slot = hidden ? { x: def.x, y: startY } : findFreeHomeSlot(local, def.w, def.h, { startY });
      local.push({ id, x: slot.x, y: slot.y, w: def.w, h: def.h, hidden });
    }
    placed.push(...local);
    return local.filter((item) => !item.hidden).reduce((max, item) => Math.max(max, item.y + item.h), startY);
  };
  const feedY = packIds(above, 0);
  const feedDef = WIDGET_BY_ID.get("feed");
  placed.push({ id: "feed", x: 0, y: feedY, w: HOME_GRID_COLUMNS, h: feedDef.h, hidden: false });
  packIds(below, feedY + feedDef.h);
  return makeLayout(resolveHomeWidgetOverlaps(placed), feed, "custom");
}

function normalizeV2HomeLayout(raw) {
  const entries = new Map();
  const dormantIds = [];
  let legacyHidden = false;
  for (const item of Array.isArray(raw.widgets) ? raw.widgets : []) {
    if (!item || typeof item !== "object" || Array.isArray(item)) continue;
    if (item.id === HOME_LEGACY_MONITOR_ID) { if (item.hidden) legacyHidden = true; continue; }
    if (typeof item.id !== "string" || entries.has(item.id)) continue;
    if (defOf(item.id)) {
      entries.set(item.id, item);
    } else if (isPluginHomeWidgetId(item.id)) {
      entries.set(item.id, item);
      dormantIds.push(item.id);
    }
  }
  const widgets = HOME_WIDGETS.map((def) => {
    const source = entries.get(def.id);
    if (!source) return { ...defaultWidgetFor(def), hidden: Boolean(def.defaultHidden) || (legacyHidden && HOME_MONITOR_WIDGET_IDS.includes(def.id)) };
    const hidden = def.id === "feed" ? false : Boolean(source.hidden) || (legacyHidden && HOME_MONITOR_WIDGET_IDS.includes(def.id));
    return clampHomeWidgetRect({ ...source, id: def.id, hidden }, def);
  });
  for (const def of CUSTOM_WIDGETS.values()) {
    const source = entries.get(def.id);
    widgets.push(source ? clampHomeWidgetRect({ ...source, id: def.id, hidden: Boolean(source.hidden) }, def) : defaultWidgetFor(def));
  }
  for (const id of dormantIds) {
    const source = entries.get(id);
    widgets.push(clampHomeWidgetRect({ ...source, id, hidden: Boolean(source.hidden) }, { ...DORMANT_PLUGIN_DEF, id }));
  }
  const preset = ["original", "current", "compact", "custom"].includes(raw.preset) ? raw.preset : "custom";
  const autoFillWidth = typeof raw.autoFillWidth === "boolean" ? raw.autoFillWidth : true;
  const autoFillHeight = typeof raw.autoFillHeight === "boolean" ? raw.autoFillHeight : true;
  return makeLayout(resolveHomeWidgetOverlaps(widgets), normalizeFeed(raw.feed, DEFAULT_HOME_LAYOUT.feed), preset, {
    autoFillWidth,
    autoFillHeight,
  });
}

export function normalizeHomeLayout(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return defaultHomeLayout();
  const hasVersion = raw.v !== undefined && raw.v !== null;
  const version = hasVersion ? Number(raw.v) : null;
  if (hasVersion && version !== 1 && version !== 2) return defaultHomeLayout();
  if (version === 1) return migrateV1HomeLayout(raw);
  if (version === 2 || Array.isArray(raw.widgets)) return normalizeV2HomeLayout(raw);
  if (Array.isArray(raw.order) || Array.isArray(raw.hidden) || raw.feed) return migrateV1HomeLayout(raw);
  return defaultHomeLayout();
}

const persistedWidgetsOf = (layout) => layout.widgets.filter((w) => WIDGET_BY_ID.has(w.id) || !w.hidden);

const layoutContentKey = (layout) => JSON.stringify({
  widgets: persistedWidgetsOf(layout),
  feed: layout.feed,
  autoFillWidth: layout.autoFillWidth !== false,
  autoFillHeight: layout.autoFillHeight !== false,
});
export const sameHomeLayout = (a, b) => layoutContentKey(normalizeHomeLayout(a)) === layoutContentKey(normalizeHomeLayout(b));
export const homeLayoutIsDefault = (layout) => sameHomeLayout(layout, DEFAULT_HOME_LAYOUT);

export function homeLayoutEntry(layout) {
  const normalized = normalizeHomeLayout(layout);
  if (homeLayoutIsDefault(normalized)) return null;
  const entry = {
    v: HOME_LAYOUT_VERSION,
    widgets: persistedWidgetsOf(normalized).map(cloneWidget),
    feed: { ...normalized.feed },
    autoFillWidth: normalized.autoFillWidth,
    autoFillHeight: normalized.autoFillHeight,
  };
  if (normalized.preset !== "custom") entry.preset = normalized.preset;
  return entry;
}

export function homeLayoutFromPrefs(prefs) {
  const stored = prefs && Object.hasOwn(prefs, "home_layout") ? prefs.home_layout : null;
  return stored && typeof stored === "object" && !Array.isArray(stored) ? normalizeHomeLayout(stored) : null;
}

export const layoutFeed = (layout, surface = "full") => (surface === "simple" ? normalizeHomeLayout(layout).feed.simple : normalizeHomeLayout(layout).feed.full);
export const orderForContainer = (layout, container) => normalizeHomeLayout(layout).order.filter((id) => defOf(id)?.container === container);
export const visibleContainerWidgets = (layout, container) => orderForContainer(layout, container).filter((id) => isWidgetVisible(layout, id));
export const moveWidget = (layout, id, direction) => moveHomeWidgetBy(layout, id, 0, Number(direction) < 0 ? -1 : 1);
export const presetHomeLayout = (name) => normalizeHomeLayout(HOME_LAYOUT_PRESETS[name] || HOME_LAYOUT_PRESETS.original);

export function activePreset(layout) {
  const normalized = normalizeHomeLayout(layout);
  for (const id of HOME_LAYOUT_PRESET_IDS) if (sameHomeLayout(normalized, HOME_LAYOUT_PRESETS[id])) return id;
  return "custom";
}

// ----------------------------------------------------- session undo / redo
export const createHomeLayoutHistory = (layout) => ({ past: [], present: normalizeHomeLayout(layout), future: [] });

export function commitHomeLayoutHistory(history, next) {
  const base = history && Array.isArray(history.past) && history.present ? history : createHomeLayoutHistory(history?.present);
  const present = normalizeHomeLayout(next);
  if (sameHomeLayout(base.present, present) && base.present.preset === present.preset) return base;
  return { past: [...base.past, base.present].slice(-HOME_LAYOUT_HISTORY_LIMIT), present, future: [] };
}

export const canUndoHomeLayoutHistory = (history) => Boolean(history?.past?.length);
export const canRedoHomeLayoutHistory = (history) => Boolean(history?.future?.length);

export function undoHomeLayoutHistory(history) {
  if (!canUndoHomeLayoutHistory(history)) return history;
  return {
    past: history.past.slice(0, -1),
    present: normalizeHomeLayout(history.past[history.past.length - 1]),
    future: [history.present, ...(history.future || [])],
  };
}

export function redoHomeLayoutHistory(history) {
  if (!canRedoHomeLayoutHistory(history)) return history;
  return {
    past: [...history.past, history.present],
    present: normalizeHomeLayout(history.future[0]),
    future: history.future.slice(1),
  };
}

// ------------------------------------------------------- legacy DOM ordering
export function orderElements(elements, layout, container = "") {
  const normalized = normalizeHomeLayout(layout);
  const rank = new Map(normalized.order.map((id, index) => [id, index]));
  const allowed = container ? new Set(orderForContainer(normalized, container)) : null;
  return Array.from(elements || [])
    .map((el, index) => ({ el, index, id: el?.dataset?.homeBlock || el?.getAttribute?.("data-home-block") || "" }))
    .filter((item) => item.id && (!allowed || allowed.has(item.id)))
    .sort((a, b) => ((rank.get(a.id) ?? 999) - (rank.get(b.id) ?? 999)) || a.index - b.index)
    .map((item) => item.el);
}

const attr = (el, key, datasetKey) => el?.dataset?.[datasetKey] || el?.getAttribute?.(key) || "";

export function applyHomeLayoutOrder(container, layout) {
  if (!container) return container;
  const kids = Array.from(container.children || []);
  const blocks = kids.filter((el) => attr(el, "data-home-block", "homeBlock"));
  if (blocks.length < 2) return container;
  const sorted = orderElements(blocks, layout, attr(container, "data-home-container", "homeContainer"));
  const before = new Map();
  const after = new Map();
  for (const el of kids) {
    const b = attr(el, "data-home-before", "homeBefore");
    if (b) (before.get(b) || before.set(b, []).get(b)).push(el);
    const a = attr(el, "data-home-after", "homeAfter");
    if (a) (after.get(a) || after.set(a, []).get(a)).push(el);
  }
  const movable = new Set(blocks);
  for (const list of before.values()) for (const el of list) movable.add(el);
  for (const list of after.values()) for (const el of list) movable.add(el);
  const sequence = [];
  for (const el of sorted) {
    const id = attr(el, "data-home-block", "homeBlock");
    sequence.push(...(before.get(id) || []), el, ...(after.get(id) || []));
  }
  const current = kids.filter((el) => movable.has(el));
  if (current.length === sequence.length && current.every((el, index) => el === sequence[index])) return container;
  let lastIndex = -1;
  kids.forEach((el, index) => { if (movable.has(el)) lastIndex = index; });
  const anchor = lastIndex >= 0 ? kids[lastIndex + 1] || null : null;
  for (const el of current) el.remove?.();
  for (const el of sequence) {
    if (anchor) container.insertBefore?.(el, anchor);
    else container.appendChild?.(el);
  }
  return container;
}

// --------------------------------------------------------------- local cache
export function readLocalHomeLayout(storage) {
  try { const raw = storage?.getItem?.(HOME_LAYOUT_KEY); return raw ? normalizeHomeLayout(JSON.parse(raw)) : null; } catch { return null; }
}
export function homeLayoutPending(storage) {
  try { return storage?.getItem?.(HOME_LAYOUT_PENDING_KEY) === "1"; } catch { return false; }
}
export function clearHomeLayoutPending(storage) {
  try { storage?.removeItem?.(HOME_LAYOUT_PENDING_KEY); } catch { /* noop */ }
}
export function clearLocalHomeLayout(storage) {
  try {
    storage?.removeItem?.(HOME_LAYOUT_KEY);
    storage?.removeItem?.(HOME_LAYOUT_PENDING_KEY);
    for (const key of Object.values(LEGACY_FEED_LAYOUT_KEYS)) storage?.removeItem?.(key);
  } catch { /* noop */ }
}
export function writeLocalHomeLayout(storage, layout, { pending = false } = {}) {
  const normalized = normalizeHomeLayout(layout);
  try {
    if (!homeLayoutEntry(normalized)) { clearLocalHomeLayout(storage); return normalized; }
    storage?.setItem?.(HOME_LAYOUT_KEY, JSON.stringify(normalized));
    if (pending) storage?.setItem?.(HOME_LAYOUT_PENDING_KEY, "1");
    else storage?.removeItem?.(HOME_LAYOUT_PENDING_KEY);
    storage?.setItem?.(LEGACY_FEED_LAYOUT_KEYS.simple, normalized.feed.simple);
    storage?.setItem?.(LEGACY_FEED_LAYOUT_KEYS.full, normalized.feed.full);
  } catch { /* noop */ }
  return normalized;
}
export function readLocalFeedLayouts(storage) {
  const out = { simple: null, full: null };
  try {
    for (const surface of ["simple", "full"]) {
      const value = storage?.getItem?.(LEGACY_FEED_LAYOUT_KEYS[surface]);
      if (HOME_FEED_LAYOUTS.includes(value)) out[surface] = value;
    }
  } catch { /* noop */ }
  return out;
}
export function homeLayoutMigration(prefs, storage) {
  const stored = prefs && Object.hasOwn(prefs, "home_layout") ? prefs.home_layout : null;
  if (stored && typeof stored === "object" && !Array.isArray(stored)) return null;
  const local = readLocalHomeLayout(storage);
  if (homeLayoutPending(storage) && local) {
    const value = homeLayoutEntry(local);
    if (value) return { value };
  }
  if (local) return null;
  const feeds = readLocalFeedLayouts(storage);
  if (feeds.simple || feeds.full) {
    const base = defaultHomeLayout();
    const value = homeLayoutEntry(normalizeHomeLayout({
      ...base, feed: { simple: feeds.simple || base.feed.simple, full: feeds.full || base.feed.full },
    }));
    if (value) return { value };
  }
  return null;
}
