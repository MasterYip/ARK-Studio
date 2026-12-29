// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0978: Simple Mode dialog decluttering, zero-touch
// feed cleanup, heavy context-menu hiding, and navigation leak prevention.

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  defaultCreateQuick,
  filterMobileMenuItems,
  filterPaletteCommands,
  filterUnitMenuItems,
  launchDialogPlan,
  simpleFeedOptions,
  simpleModeActive,
  simpleSessionUiOptions,
} from "../../ark_studio/web/js/simple-mode-ui.js";
import { uiModeKey } from "../../ark_studio/web/js/ui-mode.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const read = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

test("T-0978: launchDialogPlan simplifies Simple Mode while keeping Full Mode identical", () => {
  const full = launchDialogPlan({ simpleMode: false });
  assert.deepEqual(full.topKeys, [
    "type", "worker", "platform", "account", "model",
    "effort", "task", "start", "access", "preferred_devices", "prompt",
  ]);
  assert.deepEqual(full.advancedKeys, ["title", "worktree", "cwd", "agent", "extra"]);
  assert.equal(full.showPlatformExtras, true);
  assert.equal(full.showAutoResearch, true);
  assert.equal(full.showSafetyMore, true);
  assert.equal(full.advancedOpen, false);

  // Simple mode generic launch (no prefilled task, no online workers): minimal top-level fields.
  const simple = launchDialogPlan({ simpleMode: true });
  assert.deepEqual(simple.topKeys, ["type", "worker", "platform", "account", "model", "prompt"]);
  assert.ok(simple.advancedKeys.includes("task"));
  assert.ok(simple.advancedKeys.includes("effort"));
  assert.ok(simple.advancedKeys.includes("start"));
  assert.ok(simple.advancedKeys.includes("access"));
  assert.ok(!simple.advancedKeys.includes("preferred_devices"), "hide empty preferred_devices when 0 online workers");
  assert.equal(simple.showPlatformExtras, false);
  assert.equal(simple.showAutoResearch, false);
  assert.equal(simple.showSafetyMore, false);
  assert.equal(simple.advancedOpen, false);

  // Simple mode with task prefill + online workers keeps task at top and puts preferred_devices in advanced.
  const simpleTask = launchDialogPlan({
    simpleMode: true,
    prefill: { task: "T-0978" },
    hasOnlineWorkers: true,
  });
  assert.ok(simpleTask.topKeys.includes("task"));
  assert.ok(!simpleTask.advancedKeys.includes("task"));
  assert.ok(simpleTask.advancedKeys.includes("preferred_devices"));

  // Simple mode with explicit start prompt / setup attention surfaces start at top.
  const simpleSetup = launchDialogPlan({
    simpleMode: true,
    startNeedsAttention: true,
    prefill: { preferred_devices: ["pc-1"] },
  });
  assert.ok(simpleSetup.topKeys.includes("start"));
  assert.equal(simpleSetup.advancedOpen, true);
});

test("T-0978: defaultCreateQuick defaults to quick mode in Simple Mode unless explicitly overridden", () => {
  assert.equal(defaultCreateQuick({}, true), true);
  assert.equal(defaultCreateQuick({ type: "task" }, true), true);
  assert.equal(defaultCreateQuick({ type: "note", quick: false }, true), false);

  assert.equal(defaultCreateQuick({}, false), false);
  assert.equal(defaultCreateQuick({ type: "idea" }, false), true);
  assert.equal(defaultCreateQuick({ type: "task", quick: true }, false), true);
});

test("T-0978: simpleFeedOptions hides 0-touch and empty controls in Simple Mode while keeping AI search toggle", () => {
  const simple = simpleFeedOptions(true);
  assert.deepEqual(simple, {
    showAiSearch: true,
    showMarkReadBtn: false,
    showBulkAccept: false,
    showLinesLayout: false,
    hideEmptyComments: false,
    hideEmptyAttachments: true,
    showReduceSimilar: false,
  });

  const full = simpleFeedOptions(false);
  assert.deepEqual(full, {
    showAiSearch: true,
    showMarkReadBtn: true,
    showBulkAccept: true,
    showLinesLayout: true,
    hideEmptyComments: false,
    hideEmptyAttachments: false,
    showReduceSimilar: true,
  });
});

test("T-0978: simpleSessionUiOptions folds access chip & raw toggle in Simple Mode and preserves bound remote workers", () => {
  const simpleServer = simpleSessionUiOptions(true, { id: "s1" });
  assert.deepEqual(simpleServer, {
    inlineAccessChip: false,
    showHeaderModeToggle: false,
    showSideChatMenuItem: false,
    showWorkerConfig: false,
  });

  const simpleRemote = simpleSessionUiOptions(true, { id: "s2", remote_worker: { id: "pc-1" } });
  assert.equal(simpleRemote.showWorkerConfig, true);
  assert.equal(simpleRemote.inlineAccessChip, false);

  const full = simpleSessionUiOptions(false, { id: "s1" });
  assert.deepEqual(full, {
    inlineAccessChip: false,
    showHeaderModeToggle: true,
    showSideChatMenuItem: true,
    showWorkerConfig: true,
  });
});

test("T-0978: unit menu, command palette, and mobile nav filters block Full-only clutter in Simple Mode", () => {
  const menu = [
    { id: "open-details" },
    { id: "auto-research-setup" },
    { id: "project-split" },
    { label: "Copy UID" },
  ];
  assert.deepEqual(filterUnitMenuItems(menu, true).map((i) => i.id || i.label), ["open-details", "Copy UID"]);
  assert.equal(filterUnitMenuItems(menu, false).length, 4);

  const cmds = [
    { id: "overview" },
    { id: "ideas" },
    { id: "map" },
    { id: "tasks" },
    { id: "production" },
    { id: "distribution" },
    { id: "editor" },
    { id: "import" },
    { id: "export" },
    { id: "project-split" },
    { id: "preset:research" },
    { id: "layout-reset" },
    { id: "ui-mode" },
    { id: "new" },
  ];
  assert.deepEqual(filterPaletteCommands(cmds, true).map((c) => c.id), ["overview", "map", "ui-mode", "new"]);
  assert.equal(filterPaletteCommands(cmds, false).length, cmds.length);

  const mobileTabs = [
    { id: "overview", workspace: "home" },
    { id: "plan", workspace: "research" },
    { id: "map", workspace: "map" },
    { id: "tasks", workspace: "execute" },
    { id: "assistant", workspace: "assistant" },
    { id: "settings", workspace: "settings" },
    { id: "production", workspace: "output" },
  ];
  assert.deepEqual(
    filterMobileMenuItems(mobileTabs, true).map((i) => i.id),
    ["overview", "map", "tasks", "assistant", "settings"],
  );
  assert.equal(filterMobileMenuItems(mobileTabs, false).length, 7);
});

test("T-0978: simpleModeActive respects per-user storage and defaults to simple", () => {
  const map = new Map();
  const storage = { getItem: (k) => map.get(k) ?? null };
  const ctx = { S: { session: { user: "alice" } } };
  assert.equal(simpleModeActive(ctx, storage), true);
  map.set(uiModeKey("alice"), "full");
  assert.equal(simpleModeActive(ctx, storage), false);
});

test("T-0978: static wiring across views, menus, sw.js, and CSS", () => {
  const sw = read("ark_studio/web/sw.js");
  assert.ok(sw.includes('"./js/simple-mode-ui.js"'), "sw.js SHELL_ASSETS must precache simple-mode-ui.js");

  const tasksSrc = read("ark_studio/web/js/views/tasks.js");
  assert.match(tasksSrc, /launchDialogPlan/);
  assert.match(tasksSrc, /data-launch-ui-mode/);
  assert.match(tasksSrc, /launchPlan\.showAutoResearch/);
  assert.match(tasksSrc, /docked \|\| simpleModeActive\(ctx\)/);

  const compSrc = read("ark_studio/web/js/components.js");
  assert.match(compSrc, /defaultCreateQuick\(defaults,\s*simpleModeActive\(ctx\)\)/);

  const swSrc = read("ark_studio/web/js/session-workspace.js");
  assert.match(swSrc, /simpleSessionUiOptions\(simpleModeActive\(ctx\),\s*session\)/);
  assert.match(swSrc, /composerUi\.inlineAccessChip \? accessChip : null/);

  const ssbSrc = read("ark_studio/web/js/session-sidebar.js");
  assert.match(ssbSrc, /simpleSessionUiOptions\(simpleModeActive\(ctx\),\s*session\)\.showWorkerConfig/);

  const feedSrc = read("ark_studio/web/js/views/simple-home.js");
  assert.match(feedSrc, /simpleFeedOptions\(simpleModeActive\(ctx\)\)/);
  assert.match(feedSrc, /feedUi\.showAiSearch \? aiToggleBtn : null/);
  assert.match(feedSrc, /feedUi\.showMarkReadBtn/);
  assert.match(feedSrc, /feedUi\.hideEmptyComments/);
  assert.match(feedSrc, /feedUi\.hideEmptyAttachments/);
  assert.match(feedSrc, /feedUi\.showReduceSimilar/);

  const hcSrc = read("ark_studio/web/js/home-center.js");
  assert.match(hcSrc, /simpleFeedOptions\(simpleModeActive\(ctx\)\)\.showBulkAccept/);

  const umSrc = read("ark_studio/web/js/unit-menu.js");
  assert.match(umSrc, /filterUnitMenuItems\(/);

  const pmSrc = read("ark_studio/web/js/project-move.js");
  assert.match(pmSrc, /id:\s*"project-split"/);

  const appSrc = read("ark_studio/web/js/app.js");
  assert.match(appSrc, /filterMobileMenuItems\(/);
  assert.match(appSrc, /filterPaletteCommands\(/);
  assert.match(appSrc, /uiMode === "simple" \? null : h\("button",[\s\S]{0,120}layout-presets-btn/);

  const cssSrc = read("ark_studio/web/css/app.css");
  // T-1086 overrides T-0978 hover-only hiding: unstarred star stays visible in Simple Mode.
  assert.doesNotMatch(cssSrc, /\[data-ui-mode="simple"\] \.sf-card \.sf-star-btn:not\(\.is-starred\)\{opacity:0/);
});
