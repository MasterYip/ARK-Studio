// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/home_layout_model.test.mjs
// T-0865 / T-0873: Home layout model — v2 free-form 12-column board defaults
// (original three-column monitor deck, Full Feed lines, cost budget hidden on
// Home), v1 migration preserving hidden widgets, clamping, deterministic
// no-overlap resolution, move/resize/add/remove, presets, undo/redo, local
// cache and legacy feed migration.
import assert from "node:assert/strict";
import { test } from "node:test";

import {
  DEFAULT_HOME_LAYOUT, DEFAULT_HOME_ORDER, HOME_FEED_LAYOUTS, HOME_GRID_COLUMNS, HOME_LAYOUT_KEY,
  HOME_LAYOUT_PENDING_KEY, HOME_LAYOUT_PRESET_IDS, HOME_MONITOR_WIDGET_IDS, HOME_WIDGETS, HOME_WIDGET_IDS,
  LEGACY_FEED_LAYOUT_KEYS, activePreset, addHomeWidget, applyHomeLayoutOrder, applyHomeWidgetShape,
  canRedoHomeLayoutHistory, canUndoHomeLayoutHistory, clampHomeWidgetRect, clearLocalHomeLayout,
  commitHomeLayoutHistory, createHomeLayoutHistory, defaultHomeLayout, dropHomeWidget, findFreeHomeSlot, homeLayoutEntry,
  homeLayoutFromPrefs, homeLayoutIsDefault, homeLayoutMigration, homeLayoutPending, homeLayoutWidget,
  homeWidgetZone, homeWidgetsOverlap, isWidgetVisible, layoutFeed, minColsForWidget, moveHomeWidget, moveHomeWidgetBy,
  moveHomeWidgetToZone, moveWidget, normalizeHomeLayout, orderElements, orderForContainer, presetHomeLayout,
  projectAdaptiveBoard, readLocalFeedLayouts, readLocalHomeLayout, redoHomeLayoutHistory, removeHomeWidget,
  resizeHomeWidget, resolveHomeWidgetOverlaps, restoreHomeLayout, sameHomeLayout, setHomeFillOptions,
  setWidgetVisible, snapHomeGridPosition, undoHomeLayoutHistory, visibleContainerWidgets, widgetShapesFor,
  writeLocalHomeLayout,
} from "../../ark_studio/web/js/home-layout-model.js";

function memoryStorage(entries = {}) {
  const map = new Map(Object.entries(entries));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    map,
  };
}

function assertNoOverlap(layout) {
  const widgets = layout.widgets;
  for (const widget of widgets) {
    assert.ok(widget.x >= 0 && widget.y >= 0, `${widget.id} negative`);
    assert.ok(widget.w >= 1 && widget.w <= HOME_GRID_COLUMNS, `${widget.id} width ${widget.w}`);
    assert.ok(widget.x + widget.w <= HOME_GRID_COLUMNS, `${widget.id} out of columns`);
    assert.ok(widget.h >= 1, `${widget.id} height ${widget.h}`);
  }
  // Hidden widgets stay configured for the component library but do not
  // occupy grid cells, so only visible widgets must not overlap.
  const visible = widgets.filter((widget) => !widget.hidden);
  for (let i = 0; i < visible.length; i += 1) {
    for (let j = i + 1; j < visible.length; j += 1) {
      assert.equal(homeWidgetsOverlap(visible[i], visible[j]), false,
        `${visible[i].id} overlaps ${visible[j].id}`);
    }
  }
}

const widgetOf = (layout, id) => layout.widgets.find((widget) => widget.id === id);

test("v2 default layout is the original board: 12 columns, three-column monitors, Full lines, cost hidden", () => {
  assert.equal(DEFAULT_HOME_LAYOUT.v, 2);
  assert.equal(HOME_WIDGETS.length, 16);
  assert.equal(HOME_WIDGET_IDS.length, 16);
  assert.equal(new Set(HOME_WIDGET_IDS).size, 16);
  assert.deepEqual(DEFAULT_HOME_LAYOUT.order, DEFAULT_HOME_ORDER);
  assert.deepEqual(DEFAULT_HOME_LAYOUT.hidden, ["cost_budget"]);
  assert.deepEqual(DEFAULT_HOME_LAYOUT.feed, { simple: "reading", full: "lines" });
  assert.equal(HOME_FEED_LAYOUTS.join(","), "reading,waterfall,lines");
  for (const id of HOME_MONITOR_WIDGET_IDS) assert.ok(HOME_WIDGET_IDS.includes(id), id);
  assert.equal(homeLayoutWidget("monitors").legacy, true, "v1 monitors id stays a legacy alias");
  assert.ok(HOME_WIDGETS.every((w) => w.labelKey.startsWith("home.layout.widget.") && w.icon && w.container));
  assert.ok(HOME_WIDGETS.every((w) => w.minW >= 1 && w.minH >= 1 && w.w >= w.minW && w.h >= w.minH));
  assert.ok(HOME_WIDGETS.every((w) => w.w <= HOME_GRID_COLUMNS));
  assertNoOverlap(DEFAULT_HOME_LAYOUT);
  // Three-column monitor deck (agents / gpu / devices) on the same row.
  const agents = widgetOf(DEFAULT_HOME_LAYOUT, "agents");
  const gpu = widgetOf(DEFAULT_HOME_LAYOUT, "gpu");
  const devices = widgetOf(DEFAULT_HOME_LAYOUT, "devices");
  assert.deepEqual([agents.y, gpu.y, devices.y], [agents.y, agents.y, agents.y]);
  assert.deepEqual([agents.x, gpu.x, devices.x], [0, 4, 8]);
  assert.deepEqual([agents.w, gpu.w, devices.w], [4, 4, 4]);
  // Hero beside pulse, exclusive full-width single-column feed band (D-0749),
  // pipeline+team side-by-side below feed, and four bottom cards.
  assert.equal(widgetOf(DEFAULT_HOME_LAYOUT, "hero").y, widgetOf(DEFAULT_HOME_LAYOUT, "pulse").y);
  assert.equal(widgetOf(DEFAULT_HOME_LAYOUT, "hero").x, 0);
  assert.equal(widgetOf(DEFAULT_HOME_LAYOUT, "pulse").x + widgetOf(DEFAULT_HOME_LAYOUT, "pulse").w, 12);
  assert.equal(widgetOf(DEFAULT_HOME_LAYOUT, "feed").w, 12);
  assert.equal(widgetOf(DEFAULT_HOME_LAYOUT, "feed").x, 0);
  assert.equal(homeLayoutWidget("feed").exclusiveRow, true);
  assert.equal(homeLayoutWidget("feed").minW, 12);
  assert.equal(homeLayoutWidget("feed").minH, 6);
  assert.equal(widgetOf(DEFAULT_HOME_LAYOUT, "pipeline").y, widgetOf(DEFAULT_HOME_LAYOUT, "team").y);
  assert.ok(widgetOf(DEFAULT_HOME_LAYOUT, "pipeline").y >= widgetOf(DEFAULT_HOME_LAYOUT, "feed").y + widgetOf(DEFAULT_HOME_LAYOUT, "feed").h);
  assert.ok(HOME_WIDGETS.every((w) => w.minPxWidth >= 180 && Array.isArray(w.shapes) && w.shapes.length >= 1));
  assert.equal(homeLayoutWidget("starter").builtInFullWidth, true);
  assert.equal(homeLayoutWidget("starter").hideInEdit, true);
  assert.equal(homeLayoutWidget("checklist").builtInFullWidth, true);
  assert.equal(homeLayoutWidget("checklist").hideInEdit, true);
  assert.equal(isWidgetVisible(DEFAULT_HOME_LAYOUT, "cost_budget"), false);
  assert.equal(isWidgetVisible(DEFAULT_HOME_LAYOUT, "quota_health"), true);
  assert.equal(isWidgetVisible(DEFAULT_HOME_LAYOUT, "feed"), true);
  assert.equal(isWidgetVisible(DEFAULT_HOME_LAYOUT, "hero"), true);
  assert.deepEqual(homeLayoutEntry(DEFAULT_HOME_LAYOUT), null, "the default is absence of prefs.home_layout");
  assert.equal(homeLayoutIsDefault(defaultHomeLayout()), true);
  // A fresh copy does not share arrays/objects with the constant.
  const fresh = defaultHomeLayout();
  fresh.widgets[0].x = 5;
  fresh.hidden.push("hero");
  assert.equal(DEFAULT_HOME_LAYOUT.widgets[0].x, 0);
  assert.deepEqual(DEFAULT_HOME_LAYOUT.hidden, ["cost_budget"]);
  assert.equal(restoreHomeLayout().v, 2);
});

test("normalize v2 drops unknown ids, fills missing widgets, clamps and resolves overlaps without losing hidden", () => {
  const normalized = normalizeHomeLayout({
    v: 2,
    widgets: [
      { id: "hero", x: 0, y: 0, w: 7, h: 3 },
      { id: "pulse", x: 0, y: 0, w: 5, h: 3 },
      { id: "nope", x: 0, y: 0, w: 3, h: 3 },
      { id: "hero", x: 0, y: 0, w: 7, h: 3 },
      { id: "feed", x: -9, y: 999, w: 99, h: 99, hidden: true },
      "junk",
    ],
    feed: { simple: "waterfall", full: "bogus" },
    preset: "original",
  });
  assert.equal(normalized.v, 2);
  assert.equal(normalized.widgets.length, 16);
  assert.equal(new Set(normalized.widgets.map((w) => w.id)).size, 16);
  assertNoOverlap(normalized);
  assert.equal(isWidgetVisible(normalized, "feed"), true, "feed can never be hidden");
  assert.equal(widgetOf(normalized, "feed").w, HOME_GRID_COLUMNS);
  assert.equal(widgetOf(normalized, "feed").x, 0);
  assert.equal(isWidgetVisible(normalized, "cost_budget"), false, "missing cost_budget keeps its hidden default");
  assert.equal(isWidgetVisible(normalized, "quota_health"), true, "missing widgets keep their default visibility");
  assert.equal(widgetOf(normalized, "pulse").y >= 3, true, "overlap pushed pulse below hero");
  assert.deepEqual(normalized.feed, { simple: "waterfall", full: "lines" });
  // Null, junk and unknown versions read as the default.
  for (const raw of [null, undefined, "junk", [], { v: 3, widgets: [] }]) {
    assert.deepEqual(normalizeHomeLayout(raw), defaultHomeLayout());
  }
  // Overlap resolution is deterministic and keeps pinned widgets fixed.
  const overlap = [
    { id: "hero", x: 0, y: 0, w: 7, h: 3, hidden: false },
    { id: "pulse", x: 6, y: 0, w: 5, h: 3, hidden: false },
    { id: "feed", x: 0, y: 1, w: 12, h: 5, hidden: false },
  ];
  const a = resolveHomeWidgetOverlaps(overlap);
  const b = resolveHomeWidgetOverlaps(overlap);
  assert.deepEqual(a, b);
  for (let i = 0; i < a.length; i += 1) for (let j = i + 1; j < a.length; j += 1) {
    assert.equal(homeWidgetsOverlap(a[i], a[j]), false);
  }
  const pinned = resolveHomeWidgetOverlaps(overlap, { pinned: "pulse" });
  assert.deepEqual(widgetOf({ widgets: pinned }, "pulse"), { id: "pulse", x: 6, y: 0, w: 5, h: 3, hidden: false });
  assert.equal(widgetOf({ widgets: pinned }, "hero").y, 3);
  // Clamp helper enforces strict per-widget min/max shapes and exclusive feed band.
  const feed = clampHomeWidgetRect({ id: "feed", x: -4, y: 900, w: 1, h: 1, hidden: false });
  assert.deepEqual(feed, { id: "feed", x: 0, y: 400 - 6, w: 12, h: 6, hidden: false });
  const hero = clampHomeWidgetRect({ id: "hero", x: 20, y: 0, w: 99, h: 99 });
  assert.equal(hero.w, 12);
  assert.equal(hero.x, 0);
  assert.equal(hero.h, 5);
  const heroMin = clampHomeWidgetRect({ id: "hero", x: 0, y: 0, w: 1, h: 1 });
  assert.equal(heroMin.w, 2);
  assert.equal(heroMin.h, 2);
  const starterClamp = clampHomeWidgetRect({ id: "starter", x: 3, y: 0, w: 6, h: 3, hidden: true });
  assert.deepEqual(starterClamp, { id: "starter", x: 0, y: 0, w: 12, h: 3, hidden: false });
  // Free slot finder places a widget after occupied cells.
  assert.deepEqual(findFreeHomeSlot([{ x: 0, y: 0, w: 12, h: 2 }], 6, 2), { x: 0, y: 2 });
  // snapHomeGridPosition snaps pointer pixels to grid cells and clamps.
  const rect = { left: 100, top: 50, width: 1330 };
  assert.deepEqual(snapHomeGridPosition({
    clientX: 100 + 2 * 110 + 30, clientY: 50 + 3 * 86 + 10,
    rect, colWidth: 100, rowHeight: 76, gap: 10, w: 4, h: 3,
  }), { x: 2, y: 3 });
  assert.deepEqual(snapHomeGridPosition({
    clientX: -999, clientY: -999, rect, colWidth: 100, rowHeight: 76, gap: 10, w: 7, h: 3,
  }), { x: 0, y: 0 });
});

test("v1 migration expands monitors, preserves hidden blocks and feed modes, and packs without overlap", () => {
  const migrated = normalizeHomeLayout({
    v: 1,
    order: ["feed", "starter", "hero", "monitors", "agents", "pulse", "checklist"],
    hidden: ["cost_budget", "monitors", "support", "feed"],
    feed: { simple: "waterfall", full: "reading" },
  });
  assert.equal(migrated.v, 2);
  assert.equal(migrated.widgets.length, 16);
  assertNoOverlap(migrated);
  assert.deepEqual(migrated.feed, { simple: "waterfall", full: "reading" });
  for (const id of HOME_MONITOR_WIDGET_IDS) assert.equal(isWidgetVisible(migrated, id), false, `monitors hidden -> ${id}`);
  assert.equal(isWidgetVisible(migrated, "support"), false);
  assert.equal(isWidgetVisible(migrated, "feed"), true);
  assert.equal(widgetOf(migrated, "feed").y < widgetOf(migrated, "starter").y, true, "v1 order starts with feed");
  assert.equal(widgetOf(migrated, "starter").y < widgetOf(migrated, "hero").y, true);
  // The original v1 default migrates to the exact original v2 default.
  const v1Default = normalizeHomeLayout({
    v: 1,
    order: ["hero", "pulse", "starter", "monitors", "agents", "gpu", "devices", "quota_health", "cost_budget", "checklist", "feed", "pipeline", "team", "due", "research", "support", "activity"],
    hidden: ["cost_budget"],
    feed: { simple: "reading", full: "lines" },
  });
  assert.equal(homeLayoutIsDefault(v1Default), true);
  assert.equal(activePreset(v1Default), "original");
  // Old local v1 cache is normalized to v2 on read.
  const storage = memoryStorage({ [HOME_LAYOUT_KEY]: JSON.stringify({ v: 1, order: ["feed", "hero"], hidden: ["support"] }) });
  const cached = readLocalHomeLayout(storage);
  assert.equal(cached.v, 2);
  assert.equal(isWidgetVisible(cached, "support"), false);
  // home_layout from account prefs accepts both v1 and v2.
  assert.equal(homeLayoutFromPrefs({}), null);
  assert.equal(homeLayoutFromPrefs({ home_layout: null }), null);
  const fromV1 = homeLayoutFromPrefs({ home_layout: { v: 1, order: ["hero"], hidden: [] } });
  assert.equal(fromV1.v, 2);
  assert.equal(fromV1.widgets.length, 16);
  assert.equal(isWidgetVisible(fromV1, "cost_budget"), true);
  const fromV2 = homeLayoutFromPrefs({ home_layout: { v: 2, widgets: [{ id: "hero", x: 0, y: 0, w: 12, h: 3 }], feed: { simple: "reading", full: "reading" } } });
  assert.equal(fromV2.v, 2);
  assert.equal(fromV2.feed.full, "reading");
});

test("move, resize, add, remove, restore and undo/redo keep the board valid", () => {
  const base = defaultHomeLayout();
  // Moving onto another widget pins the moved widget and pushes others down.
  let moved = moveHomeWidget(base, "gpu", 0, 7);
  assert.deepEqual(widgetOf(moved, "gpu"), { id: "gpu", x: 0, y: 7, w: 4, h: 4, hidden: false });
  assert.ok(widgetOf(moved, "agents").y >= 11);
  assertNoOverlap(moved);
  // Clamping on drag to the extreme.
  moved = moveHomeWidget(base, "pulse", -99, -99);
  assert.equal(widgetOf(moved, "pulse").x, 0);
  assert.equal(widgetOf(moved, "pulse").y, 0);
  moved = moveHomeWidget(base, "pulse", 999, 999);
  assert.equal(widgetOf(moved, "pulse").x, 7);
  assert.equal(homeWidgetZone(moved, "pulse"), "lower");
  assertNoOverlap(moved);
  // Cross-zone move above/below exclusive feed band.
  const toUpper = moveHomeWidgetToZone(base, "pipeline", "upper");
  assert.equal(homeWidgetZone(toUpper, "pipeline"), "upper");
  assert.ok(widgetOf(toUpper, "pipeline").y < widgetOf(toUpper, "feed").y);
  const backLower = moveHomeWidgetToZone(toUpper, "pipeline", "lower");
  assert.equal(homeWidgetZone(backLower, "pipeline"), "lower");
  assert.ok(widgetOf(backLower, "pipeline").y >= widgetOf(backLower, "feed").y + widgetOf(backLower, "feed").h);
  // Nudge by one cell; clamped at the border.
  const nudged = moveHomeWidgetBy(base, "hero", -1, 0);
  assert.equal(widgetOf(nudged, "hero").x, 0);
  assert.equal(moveWidget(base, "hero", -1).widgets.length, 16);
  // Resize honours strict min/max supported shapes; feed stays exclusive 12 cols.
  let sized = resizeHomeWidget(base, "feed", 1, 1);
  assert.equal(widgetOf(sized, "feed").w, 12);
  assert.equal(widgetOf(sized, "feed").h, 6);
  sized = resizeHomeWidget(base, "hero", 99, 99);
  assert.equal(widgetOf(sized, "hero").w, 12);
  assert.equal(widgetOf(sized, "hero").h, 5);
  assertNoOverlap(sized);
  // Widening a right-aligned widget shifts x left to stay in 12 columns.
  const widerDevices = applyHomeWidgetShape(base, "devices", 6, 4);
  assert.equal(widgetOf(widerDevices, "devices").w, 6);
  assert.equal(widgetOf(widerDevices, "devices").x, 6);
  assert.ok(widgetShapesFor("devices").some((s) => s.w === 6 && s.h === 4));
  // Resizing a widget pushes colliding widgets down.
  sized = resizeHomeWidget(base, "hero", 12, 4);
  assert.equal(widgetOf(sized, "pulse").y >= 4, true);
  assertNoOverlap(sized);
  // Add a hidden widget back (cost budget) and remove it (coords stay).
  const added = addHomeWidget(base, "cost_budget");
  assert.equal(isWidgetVisible(added, "cost_budget"), true);
  assertNoOverlap(added);
  const removed = removeHomeWidget(added, "cost_budget");
  assert.equal(isWidgetVisible(removed, "cost_budget"), false);
  assert.equal(removeHomeWidget(base, "feed").widgets.length, 16);
  assert.equal(isWidgetVisible(removeHomeWidget(base, "feed"), "feed"), true);
  // Visibility toggle follows add/remove; feed stays visible.
  const shown = setWidgetVisible(base, "cost_budget", true);
  assert.equal(isWidgetVisible(shown, "cost_budget"), true);
  assert.equal(isWidgetVisible(setWidgetVisible(shown, "cost_budget", false), "cost_budget"), false);
  assert.equal(isWidgetVisible(setWidgetVisible(base, "feed", false), "feed"), true);
  assert.equal(homeLayoutWidget("nope"), null);
  assert.equal(isWidgetVisible(base, "nope"), false);
  // Undo / redo history.
  let history = createHomeLayoutHistory(base);
  assert.equal(canUndoHomeLayoutHistory(history), false);
  assert.equal(canRedoHomeLayoutHistory(history), false);
  const addCost = addHomeWidget(base, "cost_budget");
  history = commitHomeLayoutHistory(history, addCost);
  assert.equal(canUndoHomeLayoutHistory(history), true);
  assert.deepEqual(history.present, addCost);
  history = undoHomeLayoutHistory(history);
  assert.equal(homeLayoutIsDefault(history.present), true);
  assert.equal(canUndoHomeLayoutHistory(history), false);
  assert.equal(canRedoHomeLayoutHistory(history), true);
  history = redoHomeLayoutHistory(history);
  assert.equal(isWidgetVisible(history.present, "cost_budget"), true);
  const movedHistory = commitHomeLayoutHistory(history, moveHomeWidget(history.present, "hero", 2, 2));
  assert.equal(canRedoHomeLayoutHistory(movedHistory), false, "new edit clears the redo stack");
  assert.equal(commitHomeLayoutHistory(movedHistory, movedHistory.present), movedHistory, "no-op edits are not pushed");
});

test("presets: original, current, compact and custom", () => {
  assert.deepEqual(HOME_LAYOUT_PRESET_IDS, ["original", "current", "compact"]);
  assert.equal(activePreset(DEFAULT_HOME_LAYOUT), "original");
  assert.equal(activePreset(presetHomeLayout("current")), "current");
  assert.equal(activePreset(presetHomeLayout("compact")), "compact");
  const current = presetHomeLayout("current");
  assert.deepEqual(current.hidden, []);
  assert.deepEqual(current.feed, { simple: "reading", full: "reading" });
  assert.equal(isWidgetVisible(current, "cost_budget"), true);
  assertNoOverlap(current);
  const compact = presetHomeLayout("compact");
  for (const id of ["hero", "pulse", "starter", "checklist", "feed"]) assert.equal(isWidgetVisible(compact, id), true, id);
  for (const id of ["agents", "gpu", "devices", "quota_health", "cost_budget", "pipeline", "team", "due", "research", "support", "activity"]) {
    assert.equal(isWidgetVisible(compact, id), false, id);
  }
  assert.deepEqual(compact.feed, { simple: "reading", full: "lines" });
  assert.equal(widgetOf(compact, "feed").y, 12, "compact preset vertically compacts feed right under hero+pulse+starter+checklist with zero gap");
  assert.equal(presetHomeLayout("unknown").hidden.includes("cost_budget"), true);
  const custom = setWidgetVisible(defaultHomeLayout(), "hero", false);
  assert.equal(activePreset(custom), "custom");
  // Showing cost back stores a customized v2 layout (no derived order/hidden keys).
  const shownCost = setWidgetVisible(defaultHomeLayout(), "cost_budget", true);
  assert.deepEqual(shownCost.hidden, []);
  const entry = homeLayoutEntry(shownCost);
  assert.equal(entry.v, 2);
  assert.equal(entry.widgets.length, 16);
  assert.equal(Object.hasOwn(entry, "order"), false);
  assert.equal(Object.hasOwn(entry, "hidden"), false);
  assert.equal(Object.hasOwn(entry, "preset"), false, "custom layouts omit preset");
  assert.equal(homeLayoutEntry(presetHomeLayout("current")).preset, "current");
  assert.equal(isWidgetVisible(shownCost, "cost_budget"), true);
  // Group helpers use the grid reading order.
  assert.deepEqual(orderForContainer(DEFAULT_HOME_LAYOUT, "top"), ["hero", "pulse"]);
  assert.deepEqual(orderForContainer(DEFAULT_HOME_LAYOUT, "page"), ["starter", "checklist", "feed"]);
  assert.deepEqual(orderForContainer(DEFAULT_HOME_LAYOUT, "monitors_grid"), ["agents", "gpu", "devices"]);
  assert.deepEqual(orderForContainer(DEFAULT_HOME_LAYOUT, "monitors_strips"), ["quota_health", "cost_budget"]);
  assert.deepEqual(orderForContainer(DEFAULT_HOME_LAYOUT, "side"), ["pipeline", "team"]);
  assert.deepEqual(orderForContainer(DEFAULT_HOME_LAYOUT, "grid"), ["due", "research", "support", "activity"]);
  assert.deepEqual(visibleContainerWidgets(setWidgetVisible(DEFAULT_HOME_LAYOUT, "agents", false), "monitors_grid"), ["gpu", "devices"]);
  assert.equal(layoutFeed(DEFAULT_HOME_LAYOUT, "full"), "lines");
  assert.equal(layoutFeed(presetHomeLayout("current"), "full"), "reading");
});

function fakeContainer(children, container = "") {
  const make = (id, extra = {}) => ({
    dataset: { ...(id ? { homeBlock: id } : {}), ...extra },
    parent: null,
    remove() {
      if (!this.parent) return;
      const i = this.parent.children.indexOf(this);
      if (i >= 0) this.parent.children.splice(i, 1);
      this.parent = null;
    },
  });
  const el = { dataset: container ? { homeContainer: container } : {}, children: [] };
  el.appendChild = (child) => { child.parent = el; el.children.push(child); return child; };
  el.insertBefore = (child, ref) => {
    if (child.parent) child.remove();
    const i = ref ? el.children.indexOf(ref) : -1;
    child.parent = el;
    if (i < 0) el.children.push(child); else el.children.splice(i, 0, child);
    return child;
  };
  for (const item of children) {
    if (typeof item === "string") el.appendChild(make(item));
    else if (item && item.before) el.appendChild(make("", { homeBefore: item.before }));
    else if (item && item.fixed) el.appendChild({ dataset: {}, remove() {}, parent: null });
    else if (item && item.after) el.appendChild(make("", { homeAfter: item.after }));
  }
  return el;
}

test("legacy orderElements / applyHomeLayoutOrder sort by reading order and keep fixed children", () => {
  const container = fakeContainer([{ fixed: true }, "feed", { before: "feed" }, "starter", "checklist"], "page");
  const layout = defaultHomeLayout();
  const ordered = orderElements(container.children.filter((el) => el.dataset.homeBlock), layout, "page");
  assert.deepEqual(ordered.map((el) => el.dataset.homeBlock), ["starter", "checklist", "feed"]);
  applyHomeLayoutOrder(container, layout);
  assert.deepEqual(container.children.filter((el) => el.dataset.homeBlock || el.dataset.homeBefore).map((el) =>
    el.dataset.homeBlock || `before:${el.dataset.homeBefore}`),
  ["starter", "checklist", "before:feed", "feed"]);
  assert.equal(container.children[0].dataset.homeBlock, undefined, "fixed child stays first");
  const snapshot = container.children.slice();
  applyHomeLayoutOrder(container, layout);
  assert.deepEqual(container.children, snapshot);
  const single = fakeContainer(["hero"], "top");
  assert.equal(applyHomeLayoutOrder(single, defaultHomeLayout()), single);
  assert.deepEqual(single.children.map((el) => el.dataset.homeBlock), ["hero"]);
});

test("local cache roundtrip, pending marker and legacy feed key mirror", () => {
  const storage = memoryStorage();
  assert.equal(readLocalHomeLayout(storage), null);
  const custom = normalizeHomeLayout({ v: 2, widgets: [
    { id: "hero", x: 0, y: 0, w: 7, h: 3 },
    { id: "pulse", x: 7, y: 0, w: 5, h: 3 },
    { id: "feed", x: 0, y: 3, w: 12, h: 4 },
  ], feed: { simple: "waterfall", full: "reading" } });
  writeLocalHomeLayout(storage, custom, { pending: true });
  assert.deepEqual(readLocalHomeLayout(storage), custom);
  assert.equal(homeLayoutPending(storage), true);
  assert.equal(storage.getItem(LEGACY_FEED_LAYOUT_KEYS.simple), "waterfall");
  assert.equal(storage.getItem(LEGACY_FEED_LAYOUT_KEYS.full), "reading");
  writeLocalHomeLayout(storage, custom);
  assert.equal(homeLayoutPending(storage), false);
  writeLocalHomeLayout(storage, defaultHomeLayout());
  assert.equal(readLocalHomeLayout(storage), null);
  assert.equal(homeLayoutPending(storage), false);
  assert.equal(storage.map.size, 0);
  assert.equal(readLocalHomeLayout(memoryStorage({ [HOME_LAYOUT_KEY]: "{oops" })), null);
  const blocked = { getItem: () => { throw new Error("blocked"); }, setItem: () => { throw new Error("blocked"); }, removeItem: () => { throw new Error("blocked"); } };
  assert.equal(readLocalHomeLayout(blocked), null);
  assert.equal(readLocalFeedLayouts(blocked).full, null);
  writeLocalHomeLayout(blocked, custom);
  clearLocalHomeLayout(blocked);
  assert.equal(homeLayoutPending(blocked), false);
  storage.setItem(HOME_LAYOUT_PENDING_KEY, "1");
  assert.equal(homeLayoutPending(storage), true);
});

test("migration preserves explicit local feed layouts and pending offline layouts", () => {
  const storage = memoryStorage({ [LEGACY_FEED_LAYOUT_KEYS.full]: "reading" });
  assert.equal(homeLayoutMigration({ home_layout: defaultHomeLayout() }, storage), null);
  const migrated = homeLayoutMigration({}, storage);
  assert.equal(migrated.value.v, 2);
  assert.equal(migrated.value.feed.full, "reading");
  assert.equal(migrated.value.feed.simple, "reading");
  assert.equal(isWidgetVisible(migrated.value, "cost_budget"), false);
  assert.equal(activePreset(migrated.value), "custom");
  assert.equal(homeLayoutMigration({}, memoryStorage({
    [LEGACY_FEED_LAYOUT_KEYS.simple]: "reading", [LEGACY_FEED_LAYOUT_KEYS.full]: "lines",
  })), null);
  const both = homeLayoutMigration({ home_layout: null }, memoryStorage({
    [LEGACY_FEED_LAYOUT_KEYS.simple]: "waterfall", [LEGACY_FEED_LAYOUT_KEYS.full]: "reading",
  }));
  assert.deepEqual(both.value.feed, { simple: "waterfall", full: "reading" });
  const offline = memoryStorage();
  const custom = normalizeHomeLayout({ v: 2, widgets: [
    { id: "hero", x: 0, y: 0, w: 7, h: 3 },
    { id: "feed", x: 0, y: 3, w: 12, h: 4 },
  ], feed: { simple: "reading", full: "lines" } });
  writeLocalHomeLayout(offline, custom, { pending: true });
  offline.setItem(LEGACY_FEED_LAYOUT_KEYS.full, "waterfall");
  assert.deepEqual(homeLayoutMigration({}, offline).value, homeLayoutEntry(custom));
  assert.equal(homeLayoutMigration({}, memoryStorage()), null);
  assert.equal(homeLayoutMigration(null, memoryStorage()), null);
  const cleared = memoryStorage();
  writeLocalHomeLayout(cleared, normalizeHomeLayout({ v: 2, widgets: [
    { id: "hero", x: 0, y: 0, w: 7, h: 3 }, { id: "feed", x: 0, y: 3, w: 12, h: 6 },
  ] }));
  cleared.setItem(LEGACY_FEED_LAYOUT_KEYS.full, "reading");
  assert.equal(homeLayoutMigration({}, cleared), null);
  assert.equal(homeLayoutFromPrefs({ home_layout: undefined }), null);
  // v2 layout equality ignores derived order/hidden and the preset hint.
  assert.equal(sameHomeLayout(defaultHomeLayout(), { ...defaultHomeLayout(), preset: "custom" }), true);
});

test("projectAdaptiveBoard: auto-fills hidden gaps, wraps narrow rows by minPxWidth, balances 2+2, zero vertical holes", () => {
  const base = defaultHomeLayout();
  // 1. Wide desktop (1200px) with mature project (no checklist, no quota_health):
  // zero vertical holes and exact 7+5 / 4+4+4 / 6+6 / 3+3+3+3 proportions.
  const activeMature = new Set(["hero", "pulse", "starter", "agents", "gpu", "devices", "feed", "pipeline", "team", "due", "research", "support", "activity"]);
  const wide = projectAdaptiveBoard(base, { activeIds: activeMature, containerWidth: 1200 });
  const uById = (proj, id) => proj.upper.items.find((i) => i.id === id);
  const lById = (proj, id) => proj.lower.items.find((i) => i.id === id);
  assert.equal(wide.upper.rowCount, 3, "only 3 active rows above feed (hero/pulse, starter, 3 monitors)");
  assert.equal(uById(wide, "agents").renderRow, 2);
  assert.deepEqual([uById(wide, "agents").renderW, uById(wide, "gpu").renderW, uById(wide, "devices").renderW], [4, 4, 4]);
  assert.deepEqual([lById(wide, "pipeline").renderW, lById(wide, "team").renderW], [6, 6]);
  assert.deepEqual([lById(wide, "due").renderW, lById(wide, "research").renderW, lById(wide, "support").renderW, lById(wide, "activity").renderW], [3, 3, 3, 3]);
  assert.equal(wide.feed.renderW, 12);

  // 2. Hiding one monitor (devices) auto-fills agents + gpu to 6 + 6 (no right-side hole!).
  const noDevices = removeHomeWidget(base, "devices");
  const filled2 = projectAdaptiveBoard(noDevices, { activeIds: activeMature, containerWidth: 1200 });
  assert.deepEqual([uById(filled2, "agents").renderW, uById(filled2, "gpu").renderW], [6, 6]);
  assert.equal(uById(filled2, "gpu").renderX, 6);

  // 3. Hiding pulse auto-fills hero to full 12 columns.
  const noPulse = removeHomeWidget(base, "pulse");
  const filledHero = projectAdaptiveBoard(noPulse, { activeIds: activeMature, containerWidth: 1200 });
  assert.equal(uById(filledHero, "hero").renderW, 12);

  // 4. Hiding activity in bottom row auto-fills due/research/support to 4+4+4.
  const noActivity = removeHomeWidget(base, "activity");
  const filled3 = projectAdaptiveBoard(noActivity, { activeIds: activeMature, containerWidth: 1200 });
  assert.deepEqual([lById(filled3, "due").renderW, lById(filled3, "research").renderW, lById(filled3, "support").renderW], [4, 4, 4]);

  // 5. Narrower width with sidebars open (640px board):
  // 3 monitors (minPxWidth 220+220+210 + 24 = 674 > 640) wrap to 2+1 (6+6 and 12);
  // 4 bottom cards (minPxWidth 190*3+185 + 36 = 791 > 640) wrap cleanly into balanced 2+2 (6+6 and 6+6)!
  const med = projectAdaptiveBoard(base, { activeIds: activeMature, containerWidth: 640 });
  assert.equal(med.adapted, true);
  assert.deepEqual([uById(med, "agents").renderW, uById(med, "gpu").renderW, uById(med, "devices").renderW], [6, 6, 12]);
  assert.equal(uById(med, "agents").renderRow, uById(med, "gpu").renderRow);
  assert.equal(uById(med, "devices").renderRow, uById(med, "agents").renderRow + 1);
  assert.deepEqual([lById(med, "due").renderW, lById(med, "research").renderW, lById(med, "support").renderW, lById(med, "activity").renderW], [6, 6, 6, 6]);
  assert.equal(lById(med, "due").renderRow, lById(med, "research").renderRow);
  assert.equal(lById(med, "support").renderRow, lById(med, "activity").renderRow);
  assert.equal(lById(med, "support").renderRow, lById(med, "due").renderRow + 1);

  // 5b. Pixel-driven dynamic minimum columns scale with board width (D-0751):
  // hero (minPxWidth 250): 2 cols on ultrawide (1600px), 3 cols on 1200px, 5 cols with sidebars open (700px).
  assert.equal(minColsForWidget("hero", 1600), 2);
  assert.equal(minColsForWidget("hero", 1200), 3);
  assert.equal(minColsForWidget("hero", 700), 5);
  assert.equal(minColsForWidget("due", 1200), 2);
  assert.equal(minColsForWidget("due", 700), 4);
  assert.equal(minColsForWidget("starter", 1600), 12);
  assert.equal(minColsForWidget("checklist", 1600), 12);
  // Wide monitor with inspector open (820px): tighter minPxWidth keeps hero+pulse AND 3 monitors side-by-side!
  const sidebars820 = projectAdaptiveBoard(base, { activeIds: activeMature, containerWidth: 820 });
  assert.deepEqual([uById(sidebars820, "agents").renderW, uById(sidebars820, "gpu").renderW, uById(sidebars820, "devices").renderW], [4, 4, 4]);
  assert.equal(uById(sidebars820, "hero").renderRow, uById(sidebars820, "pulse").renderRow);

  // 6. Narrow/mobile width (360px): every card stacks 12 cols cleanly.
  const narrow = projectAdaptiveBoard(base, { activeIds: activeMature, containerWidth: 360 });
  assert.ok(narrow.upper.items.every((item) => item.renderW === 12));
  assert.ok(narrow.lower.items.every((item) => item.renderW === 12));
});

test("autoFillWidth and autoFillHeight toggles normalize, persist, preserve on edits, undo/redo, and control projection", () => {
  const base = defaultHomeLayout();
  assert.equal(base.autoFillWidth, true);
  assert.equal(base.autoFillHeight, true);

  // Toggling either flag makes layout non-default and persists in homeLayoutEntry.
  const noFillW = setHomeFillOptions(base, { autoFillWidth: false });
  assert.equal(noFillW.autoFillWidth, false);
  assert.equal(noFillW.autoFillHeight, true);
  assert.equal(homeLayoutIsDefault(noFillW), false);
  assert.equal(sameHomeLayout(base, noFillW), false);
  const entryW = homeLayoutEntry(noFillW);
  assert.equal(entryW.autoFillWidth, false);
  assert.equal(entryW.autoFillHeight, true);

  const noFillBoth = setHomeFillOptions(noFillW, { autoFillHeight: false });
  assert.equal(noFillBoth.autoFillWidth, false);
  assert.equal(noFillBoth.autoFillHeight, false);
  assert.equal(sameHomeLayout(noFillW, noFillBoth), false);

  // Round-trip through normalizeHomeLayout and local storage preserves both flags.
  const storage = memoryStorage();
  writeLocalHomeLayout(storage, noFillBoth);
  const loaded = readLocalHomeLayout(storage);
  assert.equal(loaded.autoFillWidth, false);
  assert.equal(loaded.autoFillHeight, false);
  assert.equal(sameHomeLayout(loaded, noFillBoth), true);

  // Missing or invalid fill flags default to true.
  const normalizedMissing = normalizeHomeLayout({ v: 2, widgets: base.widgets, feed: base.feed });
  assert.equal(normalizedMissing.autoFillWidth, true);
  assert.equal(normalizedMissing.autoFillHeight, true);
  const normalizedInvalid = normalizeHomeLayout({
    v: 2, widgets: base.widgets, feed: base.feed, autoFillWidth: "nope", autoFillHeight: 0,
  });
  assert.equal(normalizedInvalid.autoFillWidth, true);
  assert.equal(normalizedInvalid.autoFillHeight, true);

  // Layout mutations preserve both fill flags.
  const edited = removeHomeWidget(resizeHomeWidget(moveHomeWidget(noFillBoth, "gpu", 0, 7), "hero", 6, 3), "devices");
  assert.equal(edited.autoFillWidth, false);
  assert.equal(edited.autoFillHeight, false);

  // Presets and restore reset fill flags back to true.
  assert.equal(presetHomeLayout("original").autoFillWidth, true);
  assert.equal(presetHomeLayout("original").autoFillHeight, true);
  assert.equal(restoreHomeLayout().autoFillWidth, true);
  assert.equal(restoreHomeLayout().autoFillHeight, true);

  // Undo / redo history tracks fill toggle changes.
  let hist = createHomeLayoutHistory(base);
  hist = commitHomeLayoutHistory(hist, noFillW);
  hist = commitHomeLayoutHistory(hist, noFillBoth);
  assert.equal(hist.present.autoFillHeight, false);
  hist = undoHomeLayoutHistory(hist);
  assert.equal(hist.present.autoFillWidth, false);
  assert.equal(hist.present.autoFillHeight, true);
  hist = undoHomeLayoutHistory(hist);
  assert.equal(hist.present.autoFillWidth, true);
  hist = redoHomeLayoutHistory(hist);
  assert.equal(hist.present.autoFillWidth, false);

  // projectAdaptiveBoard respects layout.autoFillWidth=false on partial rows.
  const activeMature = new Set(["hero", "pulse", "starter", "agents", "gpu", "feed", "pipeline", "team", "due", "research", "support", "activity"]);
  const partialNoFill = setHomeFillOptions(removeHomeWidget(base, "devices"), { autoFillWidth: false });
  const projOff = projectAdaptiveBoard(partialNoFill, { activeIds: activeMature, containerWidth: 1200 });
  const agentsOff = projOff.upper.items.find((i) => i.id === "agents");
  const gpuOff = projOff.upper.items.find((i) => i.id === "gpu");
  assert.deepEqual([agentsOff.renderX, agentsOff.renderW], [0, 4]);
  assert.deepEqual([gpuOff.renderX, gpuOff.renderW], [4, 4]);
});

test("T-0980 dropHomeWidget: horizontal row-reorder swaps cleanly without kicking siblings down", () => {
  const base = defaultHomeLayout();

  // 1. hero <-> pulse side-by-side swap
  const swapHeroPulse = dropHomeWidget(base, "hero", { zone: "upper", mode: "row-reorder", anchorId: "pulse", insertIndex: 1 });
  assertNoOverlap(swapHeroPulse);
  assert.equal(widgetOf(swapHeroPulse, "pulse").y, 0);
  assert.equal(widgetOf(swapHeroPulse, "hero").y, 0);
  assert.equal(widgetOf(swapHeroPulse, "pulse").x, 0);
  assert.equal(widgetOf(swapHeroPulse, "hero").x, 5);
  assert.equal(sameHomeLayout(normalizeHomeLayout(swapHeroPulse), swapHeroPulse), true);

  // 2. agents <-> gpu <-> devices permutations
  const agentsEnd = dropHomeWidget(base, "agents", { zone: "upper", mode: "row-reorder", anchorId: "gpu", afterId: "devices" });
  assertNoOverlap(agentsEnd);
  assert.equal(widgetOf(agentsEnd, "gpu").y, widgetOf(agentsEnd, "devices").y);
  assert.equal(widgetOf(agentsEnd, "devices").y, widgetOf(agentsEnd, "agents").y);
  assert.deepEqual(
    [widgetOf(agentsEnd, "gpu").x, widgetOf(agentsEnd, "devices").x, widgetOf(agentsEnd, "agents").x],
    [0, 4, 8],
  );

  // 3. pipeline <-> team swap
  const swapPipeTeam = dropHomeWidget(base, "pipeline", { zone: "lower", mode: "row-reorder", anchorId: "team", insertIndex: 1 });
  assertNoOverlap(swapPipeTeam);
  assert.equal(widgetOf(swapPipeTeam, "team").y, widgetOf(swapPipeTeam, "pipeline").y);
  assert.deepEqual([widgetOf(swapPipeTeam, "team").x, widgetOf(swapPipeTeam, "pipeline").x], [0, 6]);

  // 4. due <-> research <-> support <-> activity swap
  const dueLast = dropHomeWidget(base, "due", { zone: "lower", mode: "row-reorder", anchorId: "research", afterId: "activity" });
  assertNoOverlap(dueLast);
  const rowY = widgetOf(dueLast, "research").y;
  assert.deepEqual(
    ["research", "support", "activity", "due"].map((id) => [widgetOf(dueLast, id).x, widgetOf(dueLast, id).y]),
    [[0, rowY], [3, rowY], [6, rowY], [9, rowY]],
  );

  // 5. Inserting a widget into a partial row (sum <= 12) places it inline without wrapping
  const withoutDevices = removeHomeWidget(base, "devices");
  const dueInMonitors = dropHomeWidget(withoutDevices, "due", {
    zone: "upper", mode: "row-reorder", anchorId: "agents", beforeId: "gpu",
  });
  assertNoOverlap(dueInMonitors);
  assert.equal(homeWidgetZone(dueInMonitors, "due"), "upper");
  assert.equal(widgetOf(dueInMonitors, "due").y, widgetOf(dueInMonitors, "agents").y);
  assert.deepEqual(
    [widgetOf(dueInMonitors, "agents").x, widgetOf(dueInMonitors, "due").x, widgetOf(dueInMonitors, "gpu").x],
    [0, 4, 7],
  );
});

test("T-0980 dropHomeWidget: downward & upward insert-row never snaps back and respects hideInEdit banners", () => {
  const base = defaultHomeLayout();

  // Bug A repro 1: pipeline dragged below due/research/support/activity stays below and never snaps back.
  const pipeBelow = dropHomeWidget(base, "pipeline", { zone: "lower", mode: "insert-row", anchorId: "due", position: "after" });
  assertNoOverlap(pipeBelow);
  assert.equal(sameHomeLayout(pipeBelow, base), false);
  assert.equal(sameHomeLayout(normalizeHomeLayout(pipeBelow), pipeBelow), true);
  assert.ok(widgetOf(pipeBelow, "team").y < widgetOf(pipeBelow, "due").y, "team stays above due row");
  assert.equal(widgetOf(pipeBelow, "due").y, widgetOf(pipeBelow, "research").y, "due/research do not float up next to team");
  assert.ok(widgetOf(pipeBelow, "pipeline").y >= widgetOf(pipeBelow, "due").y + widgetOf(pipeBelow, "due").h, "pipeline stays below due row");
  const projPipe = projectAdaptiveBoard(pipeBelow, { containerWidth: 1200, editing: true });
  const lRow = (id) => projPipe.lower.items.find((i) => i.id === id).renderRow;
  assert.equal(lRow("team"), 0);
  assert.equal(lRow("due"), 1);
  assert.equal(lRow("pipeline"), 2);

  // Bug A/B repro 2: agents dragged below quota_health stays below quota_health inside upper zone.
  const agentsBelowQuota = dropHomeWidget(base, "agents", { zone: "upper", mode: "insert-row", anchorId: "quota_health", position: "after" });
  assertNoOverlap(agentsBelowQuota);
  assert.equal(sameHomeLayout(normalizeHomeLayout(agentsBelowQuota), agentsBelowQuota), true);
  assert.equal(homeWidgetZone(agentsBelowQuota, "agents"), "upper");
  assert.ok(widgetOf(agentsBelowQuota, "agents").y >= widgetOf(agentsBelowQuota, "quota_health").y + widgetOf(agentsBelowQuota, "quota_health").h);
  assert.ok(widgetOf(agentsBelowQuota, "agents").y < widgetOf(agentsBelowQuota, "feed").y);

  // Bug A/B repro 3: hero dragged below agents/gpu/devices stays below monitors and above quota_health.
  const heroBelowMonitors = dropHomeWidget(base, "hero", { zone: "upper", mode: "insert-row", anchorId: "agents", position: "after" });
  assertNoOverlap(heroBelowMonitors);
  assert.equal(sameHomeLayout(normalizeHomeLayout(heroBelowMonitors), heroBelowMonitors), true);
  assert.ok(widgetOf(heroBelowMonitors, "pulse").y < widgetOf(heroBelowMonitors, "agents").y);
  assert.ok(widgetOf(heroBelowMonitors, "hero").y >= widgetOf(heroBelowMonitors, "agents").y + widgetOf(heroBelowMonitors, "agents").h);
  assert.ok(widgetOf(heroBelowMonitors, "hero").y < widgetOf(heroBelowMonitors, "quota_health").y);
  // In edit mode (starter/checklist hidden), agents must NOT float up beside pulse!
  const activeEdit = new Set(["hero", "pulse", "agents", "gpu", "devices", "quota_health", "feed"]);
  const projHero = projectAdaptiveBoard(heroBelowMonitors, { activeIds: activeEdit, containerWidth: 1200, editing: true });
  const uRow = (id) => projHero.upper.items.find((i) => i.id === id).renderRow;
  assert.equal(uRow("pulse"), 0);
  assert.equal(uRow("agents"), 1);
  assert.equal(uRow("hero"), 2);
  assert.equal(uRow("quota_health"), 3);

  // Upward insert: quota_health before hero/pulse lands at y=0.
  const quotaTop = dropHomeWidget(base, "quota_health", { zone: "upper", mode: "insert-row", anchorId: "hero", position: "before" });
  assertNoOverlap(quotaTop);
  assert.equal(widgetOf(quotaTop, "quota_health").y, 0);
  assert.ok(widgetOf(quotaTop, "hero").y >= widgetOf(quotaTop, "quota_health").h);
});

test("T-0980 dropHomeWidget: cross-zone exact row targeting, autoFillWidth=false, and fixed-widget guards", () => {
  const base = defaultHomeLayout();

  // Cross-zone lower -> upper before agents/gpu/devices.
  const pipeUpper = dropHomeWidget(base, "pipeline", { zone: "upper", mode: "insert-row", anchorId: "agents", position: "before" });
  assertNoOverlap(pipeUpper);
  assert.equal(homeWidgetZone(pipeUpper, "pipeline"), "upper");
  assert.ok(widgetOf(pipeUpper, "pipeline").y > widgetOf(pipeUpper, "hero").y);
  assert.ok(widgetOf(pipeUpper, "pipeline").y < widgetOf(pipeUpper, "agents").y);
  assert.ok(widgetOf(pipeUpper, "agents").y < widgetOf(pipeUpper, "feed").y);

  // Cross-zone upper -> lower between pipeline/team and due/research/support/activity.
  const agentsLower = dropHomeWidget(base, "agents", { zone: "lower", mode: "cross-zone", anchorId: "due", position: "before" });
  assertNoOverlap(agentsLower);
  assert.equal(homeWidgetZone(agentsLower, "agents"), "lower");
  assert.ok(widgetOf(agentsLower, "agents").y >= widgetOf(agentsLower, "pipeline").y + widgetOf(agentsLower, "pipeline").h);
  assert.ok(widgetOf(agentsLower, "due").y >= widgetOf(agentsLower, "agents").y + widgetOf(agentsLower, "agents").h);

  // autoFillWidth=false honours explicit targetX on insert-row.
  const noFill = setHomeFillOptions(base, { autoFillWidth: false });
  const offsetAgents = dropHomeWidget(noFill, "agents", {
    zone: "upper", mode: "insert-row", anchorId: "quota_health", position: "after", targetX: 4,
  });
  assertNoOverlap(offsetAgents);
  assert.equal(offsetAgents.autoFillWidth, false);
  assert.equal(widgetOf(offsetAgents, "agents").x, 4);
  const projNoFill = projectAdaptiveBoard(offsetAgents, {
    activeIds: new Set(["hero", "pulse", "agents", "gpu", "devices", "quota_health", "feed"]),
    containerWidth: 1200,
    editing: true,
  });
  const agentsProj = projNoFill.upper.items.find((i) => i.id === "agents");
  assert.equal(agentsProj.renderX, 4);
  assert.equal(agentsProj.renderW, 4);

  // Fixed widgets (feed, starter, checklist) are immovable no-ops.
  for (const fixedId of ["feed", "starter", "checklist"]) {
    assert.equal(sameHomeLayout(dropHomeWidget(base, fixedId, { zone: "lower", mode: "append-zone" }), base), true);
  }
});
