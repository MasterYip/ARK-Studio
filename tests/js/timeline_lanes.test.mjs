// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/timeline_lanes.test.mjs
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  TIMELINE_LANES_DEFAULTS,
  TIMELINE_FAMILY_HUES,
  normalizeTimelineLaneSettings,
  loadTimelineLaneSettings,
  saveTimelineLaneSettings,
  resolveFoldedLine,
  toggleTimelineLineFold,
  setTimelineMaxDepth,
  resetTimelineLaneSettings,
  applyTimelineLaneFolding,
  buildTimelineRootIndexMap,
  timelineLaneStyle,
  hitTestTimelineLaneHeader,
  timelineLaneBadge,
} from "../../ark_studio/web/js/timeline-lanes-model.js";

function memoryStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    size: () => map.size,
  };
}

const SAMPLE_LINES = [
  "misc/hoi-motion-gen/body-tracking",
  "misc/hoi-motion-gen/task-families",
  "misc/chair-traverse",
  "misc/chair-traverse/dex3-partymimic",
  "misc/chair-traverse/rp1-rphand",
  "rua/sandbox/infra",
  "rua/sandbox/agent-native",
  "rua/sandbox/repo",
  "rua/rl-finetune",
  "wm-hoi/plan",
  "wm-hoi/multiobj-policy",
  null,
];

test("defaults, normalization, and storage persistence round-trip", () => {
  assert.deepEqual(normalizeTimelineLaneSettings(null), { maxDepth: 0, collapsed: [], expanded: [] });
  assert.deepEqual(
    normalizeTimelineLaneSettings({ maxDepth: "2.9", collapsed: [" /rua/sandbox/ ", "rua/sandbox", ""], expanded: ["a/b"] }),
    { maxDepth: 2, collapsed: ["rua/sandbox"], expanded: ["a/b"] },
  );
  const store = memoryStorage();
  saveTimelineLaneSettings(store, "prj_1", { maxDepth: 2, collapsed: ["misc"], expanded: [] });
  assert.deepEqual(loadTimelineLaneSettings(store, "prj_1"), { maxDepth: 2, collapsed: ["misc"], expanded: [] });
  // Saving default/empty removes the key cleanly.
  saveTimelineLaneSettings(store, "prj_1", resetTimelineLaneSettings());
  assert.equal(store.size(), 0);
  assert.deepEqual(loadTimelineLaneSettings(store, "prj_1"), TIMELINE_LANES_DEFAULTS);
});

test("global maxDepth = 2 folds 3-level lines into 2nd-level including virtual intermediate lines", () => {
  const out = applyTimelineLaneFolding(SAMPLE_LINES, { maxDepth: 2 });
  assert.equal(out.maxLineDepth, 3);
  assert.equal(out.isFiltered, true);
  assert.deepEqual(out.lines, [
    "misc/hoi-motion-gen",
    "misc/hoi-motion-gen",
    "misc/chair-traverse",
    "misc/chair-traverse",
    "misc/chair-traverse",
    "rua/sandbox",
    "rua/sandbox",
    "rua/sandbox",
    "rua/rl-finetune",
    "wm-hoi/plan",
    "wm-hoi/multiobj-policy",
    null,
  ]);
  assert.deepEqual(out.laneMeta.get("rua/sandbox"), {
    foldedChildren: 3,
    hasChildren: false,
    collapsed: true,
    rawChildren: ["rua/sandbox/agent-native", "rua/sandbox/infra", "rua/sandbox/repo"],
  });
  assert.deepEqual(out.laneMeta.get("misc/chair-traverse"), {
    foldedChildren: 2,
    hasChildren: false,
    collapsed: true,
    rawChildren: ["misc/chair-traverse/dex3-partymimic", "misc/chair-traverse/rp1-rphand"],
  });
  assert.equal(out.laneMeta.get("wm-hoi/plan").collapsed, false);
});

test("global maxDepth = 1 rolls every nested line into top-level lines", () => {
  const out = applyTimelineLaneFolding(SAMPLE_LINES, { maxDepth: 1 });
  assert.deepEqual([...new Set(out.lines.filter(Boolean))], ["misc", "rua", "wm-hoi"]);
  assert.equal(out.laneMeta.get("misc").foldedChildren, 5);
  assert.equal(out.laneMeta.get("rua").foldedChildren, 4);
  assert.equal(out.laneMeta.get("wm-hoi").foldedChildren, 2);
  // Nested prefixes report hiddenByAncestor = true so the popover shows them dimmed.
  const sandboxItem = out.collapsible.find((item) => item.path === "rua/sandbox");
  assert.equal(sandboxItem.hiddenByAncestor, true);
  assert.equal(sandboxItem.collapsed, false);
});

test("per-line collapse folds only the selected 2nd-level line while keeping sibling trees expanded", () => {
  let settings = resetTimelineLaneSettings();
  settings = toggleTimelineLineFold(settings, "rua/sandbox", { currentlyCollapsed: false });
  assert.deepEqual(settings, { maxDepth: 0, collapsed: ["rua/sandbox"], expanded: [] });
  const out = applyTimelineLaneFolding(SAMPLE_LINES, settings);
  assert.equal(out.lines[5], "rua/sandbox");
  assert.equal(out.lines[6], "rua/sandbox");
  assert.equal(out.lines[7], "rua/sandbox");
  // Sibling 3rd-level lines stay expanded.
  assert.equal(out.lines[3], "misc/chair-traverse/dex3-partymimic");
  assert.equal(out.lines[4], "misc/chair-traverse/rp1-rphand");
  assert.equal(out.laneMeta.get("misc/chair-traverse").hasChildren, true);
  assert.equal(out.laneMeta.get("misc/chair-traverse").collapsed, false);
  // Toggling again expands rua/sandbox back.
  settings = toggleTimelineLineFold(settings, "rua/sandbox", { currentlyCollapsed: true });
  assert.deepEqual(settings, { maxDepth: 0, collapsed: [], expanded: [] });
});

test("local expand override works on top of maxDepth and cleanly re-folds without polluting collapsed", () => {
  let settings = setTimelineMaxDepth(resetTimelineLaneSettings(), 2);
  // Expand rua/sandbox locally while maxDepth stays 2.
  settings = toggleTimelineLineFold(settings, "rua/sandbox", { currentlyCollapsed: true });
  assert.deepEqual(settings, { maxDepth: 2, collapsed: [], expanded: ["rua/sandbox"] });
  assert.equal(resolveFoldedLine("rua/sandbox/infra", settings), "rua/sandbox/infra");
  assert.equal(resolveFoldedLine("misc/chair-traverse/dex3-partymimic", settings), "misc/chair-traverse");
  // Collapsing rua/sandbox back removes it from expanded and keeps collapsed empty.
  settings = toggleTimelineLineFold(settings, "rua/sandbox", { currentlyCollapsed: false });
  assert.deepEqual(settings, { maxDepth: 2, collapsed: [], expanded: [] });
  assert.equal(resolveFoldedLine("rua/sandbox/infra", settings), "rua/sandbox");
  assert.equal(timelineLaneBadge(settings, "zh"), "2层");
});

test("setTimelineMaxDepth keeps shallower explicit collapses and clears overrides", () => {
  const start = { maxDepth: 0, collapsed: ["misc", "rua/sandbox"], expanded: ["a/b"] };
  assert.deepEqual(setTimelineMaxDepth(start, 2), { maxDepth: 2, collapsed: ["misc"], expanded: [] });
  assert.equal(timelineLaneBadge({ maxDepth: 2, collapsed: ["misc"] }, "zh"), "2层·+1");
  assert.equal(timelineLaneBadge({ maxDepth: 2, collapsed: ["misc"] }, "en"), "L2·+1");
  assert.equal(timelineLaneBadge({ maxDepth: 0, collapsed: ["rua/sandbox"] }, "zh"), "折1");
  assert.equal(timelineLaneBadge(resetTimelineLaneSettings(), "zh"), "");
});

test("hitTestTimelineLaneHeader finds matching interactive box in order", () => {
  const hits = [
    { kind: "toggle", path: "misc/chair-traverse", x0: 10, y0: 20, x1: 28, y1: 38 },
    { kind: "segment", path: "misc", x0: 30, y0: 20, x1: 62, y1: 38 },
    { kind: "header", path: "misc/chair-traverse", x0: 10, y0: 20, x1: 180, y1: 38 },
  ];
  assert.equal(hitTestTimelineLaneHeader(hits, 15, 25).kind, "toggle");
  assert.equal(hitTestTimelineLaneHeader(hits, 45, 25).kind, "segment");
  assert.equal(hitTestTimelineLaneHeader(hits, 120, 25).kind, "header");
  assert.equal(hitTestTimelineLaneHeader(hits, 5, 5), null);
});

test("applyTimelineLaneFolding exposes subtree prefixNodeCount for virtual headers", () => {
  const out = applyTimelineLaneFolding(SAMPLE_LINES, resetTimelineLaneSettings());
  assert.equal(out.prefixNodeCount.get("misc"), 5);
  assert.equal(out.prefixNodeCount.get("misc/chair-traverse"), 3);
  assert.equal(out.prefixNodeCount.get("rua"), 4);
  assert.equal(out.prefixNodeCount.get("rua/sandbox"), 3);
  assert.equal(out.prefixNodeCount.get("wm-hoi"), 2);
});

test("timelineLaneStyle assigns distinct family hues, depth-graded tint, and 24px tab indents", () => {
  assert.ok(TIMELINE_FAMILY_HUES.length >= 8);
  const lanes = [
    { kind: "line_header", name: "rua", rootLine: "rua", depth: 0 },
    { kind: "line_header", name: "rua/sandbox", rootLine: "rua", depth: 1 },
    { kind: "line", name: "rua/sandbox/infra", rootLine: "rua", depth: 2 },
    { kind: "line", name: "rua/rl-finetune", rootLine: "rua", depth: 1 },
    { kind: "line_header", name: "misc", rootLine: "misc", depth: 0 },
    { kind: "line", name: "misc/chair-traverse", rootLine: "misc", depth: 1 },
    { kind: "line", name: "wm-hoi/plan", rootLine: "wm-hoi", depth: 1 },
    { kind: "loose", name: "", rootLine: "", depth: 0 },
  ];
  const rootIndexMap = buildTimelineRootIndexMap(lanes);
  assert.deepEqual([...rootIndexMap.entries()], [["rua", 0], ["misc", 1], ["wm-hoi", 2]]);

  for (const dark of [false, true]) {
    const h0 = timelineLaneStyle(lanes[0], { rootIndexMap, dark });
    const h1 = timelineLaneStyle(lanes[1], { rootIndexMap, dark });
    const l0 = timelineLaneStyle({ kind: "line", name: "rua", rootLine: "rua", depth: 0 }, { rootIndexMap, dark });
    const l1 = timelineLaneStyle(lanes[3], { rootIndexMap, dark });
    const l2 = timelineLaneStyle(lanes[2], { rootIndexMap, dark });
    const miscH0 = timelineLaneStyle(lanes[4], { rootIndexMap, dark });
    const miscL1 = timelineLaneStyle(lanes[5], { rootIndexMap, dark });
    const wmL1 = timelineLaneStyle(lanes[6], { rootIndexMap, dark });
    const loose = timelineLaneStyle(lanes[7], { rootIndexMap, dark });

    // Same family shares one hue; distinct roots get distinct hues.
    assert.equal(h0.accent, h1.accent);
    assert.equal(h0.accent, l2.accent);
    assert.equal(miscH0.accent, miscL1.accent);
    assert.notEqual(h0.accent, miscH0.accent);
    assert.notEqual(h0.accent, wmL1.accent);
    assert.notEqual(miscH0.accent, wmL1.accent);

    // Depth-graded bgAlpha and stripeAlpha strictly step lighter with depth.
    assert.ok(h0.bgAlpha > h1.bgAlpha && h1.bgAlpha > l2.bgAlpha);
    assert.ok(l0.bgAlpha > l1.bgAlpha && l1.bgAlpha > l2.bgAlpha);
    assert.ok(h0.stripeAlpha > l1.stripeAlpha && l1.stripeAlpha > l2.stripeAlpha);
    assert.equal(h0.stripeWidth, 3.5);
    assert.equal(l1.stripeWidth, 2.5);

    // 24px hierarchical tab indentation and stepped font weights.
    assert.equal(h0.indentPx, 0);
    assert.equal(h1.indentPx, 24);
    assert.equal(l2.indentPx, 48);
    assert.equal(h0.fontWeight, 700);
    assert.equal(l1.fontWeight, 620);
    assert.equal(l2.fontWeight, 520);

    // Loose/group lanes stay neutral without a family accent.
    assert.equal(loose.accent, null);
    assert.equal(loose.stripeWidth, 0);
    assert.equal(loose.indentPx, 0);
  }

  // Fallback deterministic hash when rootIndexMap is omitted.
  const a = timelineLaneStyle({ kind: "line", name: "alpha/one", depth: 1 });
  const b = timelineLaneStyle({ kind: "line", name: "alpha/two", depth: 1 });
  assert.equal(a.accent, b.accent);
  assert.ok(TIMELINE_FAMILY_HUES.includes(a.accent));
});
