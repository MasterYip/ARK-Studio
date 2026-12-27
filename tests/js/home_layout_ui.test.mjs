// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/home_layout_ui.test.mjs
// T-0865 / T-0873: Home layout wiring — Settings › Display includes the Home
// layout panel (also in Simple Mode), Home uses the free-form widget board
// with the Customize Home edit mode, overview skips hidden widgets at build
// time, and the EN/ZH strings are complete and paired.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import {
  SETTINGS_TABS, SIMPLE_HIDDEN_SECTION_IDS, isSectionVisibleInMode, resolveSettingsTab,
} from "../../ark_studio/web/js/settings-tabs.js";
import {
  DEFAULT_HOME_LAYOUT, HOME_LAYOUT_GROUPS, HOME_LAYOUT_PRESET_IDS, HOME_WIDGETS, isWidgetVisible,
} from "../../ark_studio/web/js/home-layout-model.js";

const read = (name) => readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");

test("Settings › Personal › Appearance includes Home layout, visible in Simple Mode too", async () => {
  const display = SETTINGS_TABS.find((tab) => tab.id === "display");
  assert.ok(display.sections.includes("homeLayout"));
  assert.equal(resolveSettingsTab("homeLayout").tab, "display");
  assert.equal(isSectionVisibleInMode("homeLayout", true), true);
  assert.equal(SIMPLE_HIDDEN_SECTION_IDS.has("homeLayout"), false);
  const settings = await read("views/settings.js");
  assert.match(settings, /import \{ homeLayoutPanel \} from "\.\.\/home-layout-ui\.js"/);
  assert.match(settings, /homeLayout: \[homeLayoutPanel\(ctx\)(?:,\s*tokenCurveSettingsPanel\(\))?\]/);
  assert.match(settings, /homeLayout: "settings\.personal\.home_layout"/);
});

test("Home hero toggles the free-form board edit mode; overview builds visible widgets only", async () => {
  const overview = await read("views/overview.js");
  assert.match(overview, /import \{ applyHomeLayout, openHomeLayoutDialog \} from "\.\.\/home-layout-ui\.js"/);
  assert.match(overview, /import \{ createHomeWidgetBoard \} from "\.\.\/home-widget-board\.js"/);
  assert.match(overview, /import \{ HOME_MONITOR_WIDGET_IDS, isWidgetVisible, layoutFeed, orderElements \} from "\.\.\/home-layout-model\.js"/);
  assert.match(overview, /const layout = homeLayoutFor\(\);/);
  assert.match(overview, /const visible = \(id\) => isWidgetVisible\(layout, id\);/);
  assert.match(overview, /"data-home-layout-open": "1"/);
  assert.match(overview, /onCustomize/);
  assert.match(overview, /openHomeLayoutDialog\(ctx\)/);
  assert.match(overview, /boardController = createHomeWidgetBoard\(ctx, layout,/);
  assert.match(overview, /boardController\.toggleEdit\(\)/);
  // Default Full Home uses the layout's feed mode (lines by default) and saves changes.
  assert.match(overview, /defaultLayout: layoutFeed\(layout, "full"\)/);
  assert.match(overview, /defaultLayout: layoutFeed\(layout, "simple"\)/);
  assert.match(overview, /saveHomeFeedLayout\(mode, "full"\)/);
  assert.match(overview, /saveHomeFeedLayout\(mode, "simple"\)/);
  // Hidden blocks are skipped on demand by createHomeWidgetBoard (no DOM or requests
  // until added back); Simple Mode still guards inline blocks with visible().
  assert.match(overview, /visible\("starter"\) \? startPanel/);
  assert.match(overview, /visible\("checklist"\) \? checklistPanel\(ctx, ov\)/);
  assert.match(overview, /support: \(\) => homeSupportCard\(ctx\)/);
  assert.match(overview, /due: \(\) => duePanel\(ctx, ov\)/);
  assert.match(overview, /research: \(\) => researchPanel\(ctx, ov\)/);
  assert.match(overview, /activity: \(\) => activityPanel\(ctx, ov\)/);
  assert.match(overview, /agents: \(\) => monitorWidgetPanel\(ctx, ov, "agents"\)/);
  assert.match(overview, /quota_health: \(\) => monitorWidgetPanel\(ctx, ov, "quota_health"\)/);
  assert.match(overview, /cost_budget: \(\) => monitorWidgetPanel\(ctx, ov, "cost_budget"\)/);
  // The single monitor widget panel receives the hidden set and order.
  assert.match(overview, /hiddenWidgets: hidden,/);
  assert.match(overview, /widgetOrder: \[id\],/);
  // Layout DOM markers and the Simple Mode apply call.
  assert.match(overview, /dataset: \{ homeContainer: "page" \}/);
  assert.match(overview, /dataset: \{ homeBefore: "feed" \}/);
  assert.match(overview, /applyHomeLayout\(simplePage, layout, "simple"\)/);
  // Feed shell is tagged without adding lines to simple-home.js.
  const simpleHome = await read("views/simple-home.js");
  assert.match(simpleHome, /class: "sf-feed-shell", dataset: \{ homeBlock: "feed" \}/);
});

test("runtimeCommandPanel accepts hidden widgets/order without changing existing callers", async () => {
  const widgets = await read("home-widgets.js");
  assert.match(widgets, /hiddenWidgets = null,/);
  assert.match(widgets, /widgetOrder = null,/);
  assert.match(widgets, /const hiddenSet = hiddenWidgets instanceof Set/);
  assert.match(widgets, /hiddenSet\.has\("cost_budget"\)\) return null/);
  assert.match(widgets, /hiddenSet\.has\("quota_health"\)\) return null/);
  assert.match(widgets, /monitorDefaults\.filter\(\(id\) => !hiddenSet\.has\(id\)\)/);
  // MyBoard / project cards call runtimeCommandPanel without hiddenWidgets.
  const board = await read("board-ui.js");
  assert.doesNotMatch(board, /hiddenWidgets/);
  assert.doesNotMatch(board, /widgetOrder/);
});

test("home-layout-ui, home-widget-board and profile expose the panel, board, apply and sync helpers", async () => {
  const ui = await read("home-layout-ui.js");
  assert.match(ui, /export function homeLayoutPanel\(ctx\)/);
  assert.match(ui, /export function openHomeLayoutDialog\(ctx\)/);
  assert.match(ui, /export function applyHomeLayout\(root, layout, mode = "full"\)/);
  assert.match(ui, /data-home-layout-settings/);
  assert.match(ui, /homeLayoutPreset: id/);
  assert.match(ui, /homeLayoutToggle: id/);
  assert.match(ui, /data-home-layout-reset/);
  assert.match(ui, /saveHomeLayout\(next\)/);
  assert.match(ui, /homeLayoutPreview: "1"/);
  assert.match(ui, /homeLayoutPreviewBlock: def\.id/);
  assert.match(ui, /homeLayoutJump: "1"/);
  assert.match(ui, /home\.layout\.zone_above/);
  assert.match(ui, /home\.layout\.zone_below/);
  assert.match(ui, /home\.layout\.zone_fixed/);
  assert.match(ui, /home\.layout\.containers_hint/);
  const board = await read("home-widget-board.js");
  const chrome = await read("home-widget-board-chrome.js");
  assert.match(board, /export function createHomeWidgetBoard\(ctx, initialLayout/);
  assert.match(chrome, /homeWidgetDrag: id/);
  assert.match(chrome, /homeWidgetResize: id/);
  assert.match(chrome, /homeWidgetMenu: id/);
  assert.match(chrome, /homeWidgetShape: `\$\{shape\.w\}x\$\{shape\.h\}`/);
  assert.match(chrome, /homeWidgetZoneMove: "upper"/);
  assert.match(chrome, /homeWidgetRemove: id/);
  assert.match(chrome, /homeWidgetAdd: def\.id/);
  assert.match(chrome, /homeBoardUndo: "1"/);
  assert.match(chrome, /homeBoardRedo: "1"/);
  assert.match(chrome, /homeBoardPreset: presetId/);
  assert.match(chrome, /homeBoardToggle: spec\.key/);
  assert.match(chrome, /homeBoardReset: "1"/);
  assert.match(chrome, /homeBoardStatus: "1"/);
  assert.match(board, /homeDropPreview: "upper"/);
  assert.match(board, /upperGrid\.classList\.toggle\("is-editing", editing\)/);
  assert.match(board, /is-no-height-fill/);
  assert.match(board, /projectAdaptiveBoard/);
  assert.match(board, /saveLayout = saveHomeLayout/);
  assert.match(board, /undoHomeLayoutHistory/);
  assert.match(board, /redoHomeLayoutHistory/);
  assert.match(board, /snapHomeGridPosition/);
  const profile = await read("profile.js");
  assert.match(profile, /export function homeLayoutFor\(\)/);
  assert.match(profile, /export async function saveHomeLayout\(layout\)/);
  assert.match(profile, /export async function saveHomeFeedLayout\(mode, surface = "full"\)/);
  assert.match(profile, /homeLayoutMigration\(prefs, storage\)/);
  assert.match(profile, /queuePersist\(\{ home_layout: homeLayoutUpload \}\)/);
  assert.match(profile, /if \(!HOME_FEED_LAYOUTS\.includes\(mode\) \|\| current\.feed\[key\] === mode\) return current;/);
});

test("home.layout.* strings exist in EN and ZH with matching placeholders", async () => {
  const keys = new Set([
    "home.layout.button", "home.layout.title", "home.layout.lead", "home.layout.dialog_lead",
    "home.layout.presets", "home.layout.reset", "home.layout.saved", "home.layout.done",
    "home.layout.containers_hint", "home.layout.toggle", "home.layout.move_up", "home.layout.move_down",
    "home.layout.feed_fixed", "home.layout.parent_hidden",
  ]);
  for (const group of HOME_LAYOUT_GROUPS) keys.add(group.labelKey);
  for (const widget of HOME_WIDGETS) keys.add(widget.labelKey);
  for (const id of HOME_LAYOUT_PRESET_IDS) {
    keys.add(`home.layout.preset.${id}`);
    keys.add(`home.layout.preset.${id}_hint`);
  }
  // Also every literal home.layout.* key used by the UI modules and model.
  for (const file of ["home-layout-ui.js", "home-layout-model.js", "home-widget-board.js", "home-widget-board-chrome.js", "views/overview.js"]) {
    const source = await read(file);
    for (const match of source.matchAll(/["'](home\.layout\.[a-z0-9_.]+)["']/g)) keys.add(match[1]);
  }
  const vars = (text) => [...String(text).matchAll(/\{([a-zA-Z0-9_]+)\}/g)].map((m) => m[1]).sort();
  for (const key of keys) {
    assert.equal(typeof EN[key], "string", `missing EN key: ${key}`);
    assert.equal(typeof ZH[key], "string", `missing ZH key: ${key}`);
    assert.ok(EN[key].length > 0, `empty EN: ${key}`);
    assert.ok(ZH[key].length > 0, `empty ZH: ${key}`);
    assert.deepEqual(vars(EN[key]), vars(ZH[key]), `placeholder mismatch: ${key}`);
  }
  const allHomeLayout = Object.keys(EN).filter((key) => key.startsWith("home.layout."));
  const zhHomeLayout = Object.keys(ZH).filter((key) => key.startsWith("home.layout."));
  assert.deepEqual([...allHomeLayout].sort(), [...zhHomeLayout].sort());
  assert.equal(EN["home.layout.button"], "Customize Home");
  assert.equal(ZH["home.layout.button"], "自定义主页");
  // Default layout: quota health stays, cost budget is hidden on Home.
  assert.equal(DEFAULT_HOME_LAYOUT.hidden.includes("cost_budget"), true);
  assert.equal(isWidgetVisible(DEFAULT_HOME_LAYOUT, "quota_health"), true);
  assert.equal(isWidgetVisible(DEFAULT_HOME_LAYOUT, "cost_budget"), false);
});

test("T-0968: Simple Mode hides the Home hero Customize Home button while Full Mode keeps it", async () => {
  const overview = await read("views/overview.js");
  // The Customize Home button in heroCard is gated with simpleMode ? null : like adjacent full-mode hero actions.
  assert.match(overview, /simpleMode\s*\?\s*null\s*:\s*h\("button",\s*\{[^}]*"data-home-layout-open":\s*"1"/);
  // Simple Mode invokes heroCard with simpleMode: true (no onCustomize callback).
  const simpleLine = overview.split("\n").find((line) => line.includes("heroCard(ctx, ov,") && line.includes("simpleMode: true"));
  assert.ok(simpleLine, "expected simpleMode heroCard call in renderOverview");
  assert.doesNotMatch(simpleLine, /onCustomize/);
  // Full Mode invokes heroCard without simpleMode: true and wires onCustomize.
  const fullCall = overview.match(/hero:\s*\(\)\s*=>\s*heroCard\(ctx,\s*ov,\s*\{[\s\S]*?onCustomize,[\s\S]*?\}\)/);
  assert.ok(fullCall, "expected Full Mode heroCard builder in renderOverview");
  assert.doesNotMatch(fullCall[0], /simpleMode:\s*true/);
});

test("T-1064: packPreviewRows prevents horizontal overlap when hidden/plugin blocks share the same y", async () => {
  const src = await read("home-layout-ui.js");
  const start = src.indexOf("export function packPreviewRows(");
  assert.ok(start >= 0, "packPreviewRows must be exported");
  const end = src.indexOf("\n}\n", start);
  const fnSrc = src.slice(start, end + 2).replace("export function ", "function ");
  const packPreviewRows = new Function(`${fnSrc}; return packPreviewRows;`)();
  const rows = packPreviewRows([
    { id: "hero", x: 0, y: 0, w: 7, h: 4 },
    { id: "pulse", x: 7, y: 0, w: 5, h: 4 },
    { id: "sticky", x: 0, y: 0, w: 12, h: 4 },
    { id: "agents", x: 0, y: 7, w: 4, h: 4 },
    { id: "gpu", x: 4, y: 7, w: 4, h: 4 },
    { id: "devices", x: 8, y: 7, w: 4, h: 4 },
    { id: "cost_budget", x: 0, y: 7, w: 12, h: 2 },
    { id: "quota_health", x: 0, y: 11, w: 12, h: 2 },
  ]);
  for (let i = 0; i < rows.length; i += 1) {
    for (let j = i + 1; j < rows.length; j += 1) {
      const a = rows[i];
      const b = rows[j];
      if (a.rowStart === b.rowStart) {
        const overlap = a.x < b.x + b.w && a.x + a.w > b.x;
        assert.equal(overlap, false, `${a.id} overlaps ${b.id} on row ${a.rowStart}`);
      }
    }
  }
  const byId = Object.fromEntries(rows.map((r) => [r.id, r]));
  assert.equal(byId.hero.rowStart, byId.pulse.rowStart);
  assert.ok(byId.sticky.rowStart > byId.hero.rowStart);
  assert.equal(byId.agents.rowStart, byId.gpu.rowStart);
  assert.equal(byId.agents.rowStart, byId.devices.rowStart);
  assert.ok(byId.cost_budget.rowStart > byId.agents.rowStart);
  assert.ok(byId.quota_health.rowStart > byId.cost_budget.rowStart);
});
