// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Activity mode of the Force graph: the opacity model (graph-activity-model.js)
// and its wiring into graph.js / graph3d.js.
// Run: node --test tests/js/graph_activity.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import { GraphFilterIndex } from "../../ark_studio/web/js/graph-filter.js";
import {
  ACTIVITY_FILTER, activityAgeDays, activityFilterValue, activityIgnoreTagsParam, activityScores, filterByActivity, setActivitySource,
  ACTIVITY_DEFAULTS, DAY_RANGE, DAY_SLIDER_STEPS, computeActivityAlphas, daysToSlider, sliderToDays, roundDays, decayAlpha, edgeActivityAlpha,
  effectiveActivityMs, focusAlpha, lastActivityMs, loadActivitySettings, mixAlpha, normalizeActivitySettings, normalizeIgnoredTagPrefixes,
  quantizeAlpha, saveActivitySettings,
} from "../../ark_studio/web/js/graph-activity-model.js";

const DAY = 86400000;
const near = (a, b, eps = 1e-9) => assert.ok(Math.abs(a - b) < eps, `${a} != ${b}`);

test("exponential decay halves every half-life down to the minimum", () => {
  const s = { curve: "exp", days: 7, min: 0.2 };
  near(decayAlpha(0, s), 1);
  near(decayAlpha(7 * DAY, s), 0.2 + 0.8 * 0.5);
  near(decayAlpha(14 * DAY, s), 0.2 + 0.8 * 0.25);
  assert.ok(decayAlpha(1000 * DAY, s) >= 0.2);
  near(decayAlpha(1000 * DAY, s), 0.2, 1e-6);
});

test("linear decay reaches the minimum at the window and stays there", () => {
  const s = { curve: "linear", days: 14, min: 0.1 };
  near(decayAlpha(7 * DAY, s), 0.1 + 0.9 * 0.5);
  near(decayAlpha(14 * DAY, s), 0.1);
  near(decayAlpha(40 * DAY, s), 0.1);
});

test("step decay is full inside the window and the minimum after", () => {
  const s = { curve: "step", days: 3, min: 0.3 };
  near(decayAlpha(3 * DAY - 1, s), 1);
  near(decayAlpha(3 * DAY + 1, s), 0.3);
});

test("now or a future time is opaque; a missing time is the minimum", () => {
  for (const curve of ["exp", "linear", "step"]) {
    const s = { curve, days: 7, min: 0.15 };
    near(decayAlpha(0, s), 1);
    near(decayAlpha(-5 * DAY, s), 1);
    near(decayAlpha(null, s), 0.15);
    near(decayAlpha(undefined, s), 0.15);
    near(decayAlpha(Number.NaN, s), 0.15);
  }
});

test("settings are clamped and fall back to the defaults", () => {
  assert.deepEqual(normalizeActivitySettings(null), { ...ACTIVITY_DEFAULTS });
  const s = normalizeActivitySettings({ on: true, min: 0.01, curve: "bogus", days: 5, source: "count", live: false });
  assert.equal(s.on, true);
  assert.equal(s.min, 0.08);
  assert.equal(s.curve, "exp");
  assert.equal(s.days, 5); // any whole day in 1 .. 30 is valid now
  assert.equal(s.source, "count");
  assert.equal(s.live, false);
  assert.equal(normalizeActivitySettings({ min: 0.9 }).min, 0.6);
  assert.equal(normalizeActivitySettings({ days: "bogus" }).days, 7);
  near(decayAlpha(1000 * DAY, { min: 0 }), 0.08, 1e-6); // the minimum clamp applies to the curve too
});

test("days slider: log scale from 1 to 30 days, whole days, round trip", () => {
  assert.deepEqual(DAY_RANGE, { min: 1, max: 30 });
  assert.equal(sliderToDays(0), 1);
  assert.equal(sliderToDays(DAY_SLIDER_STEPS), 30);
  assert.equal(sliderToDays(-50), 1);
  assert.equal(sliderToDays(DAY_SLIDER_STEPS * 2), 30);
  assert.equal(daysToSlider(1), 0);
  assert.equal(daysToSlider(30), DAY_SLIDER_STEPS);
  // Log scale: the middle of the track is about sqrt(30) days, not 15.
  assert.equal(sliderToDays(DAY_SLIDER_STEPS / 2), 5);
  // Every whole day is reachable and maps back onto itself.
  let prev = 0;
  for (let d = 1; d <= 30; d += 1) {
    const pos = daysToSlider(d);
    assert.ok(pos > prev || d === 1, `position of ${d}`);
    assert.equal(sliderToDays(pos), d);
    prev = pos;
  }
  // Positions only ever move forwards in days.
  let last = 1;
  for (let pos = 0; pos <= DAY_SLIDER_STEPS; pos += 1) {
    const d = sliderToDays(pos);
    assert.ok(Number.isInteger(d) && d >= last && d - last <= 1, `at ${pos}`);
    last = d;
  }
  assert.equal(roundDays(2.4), 2);
  assert.equal(roundDays(0.2), 1);
});

test("old saved days migrate onto the slider (90 clamps to 30)", () => {
  const map = new Map();
  const storage = { getItem: (k) => map.get(k) ?? null, setItem: (k, v) => map.set(k, v) };
  for (const [old, now] of [[1, 1], [3, 3], [7, 7], [14, 14], [30, 30], [90, 30]]) {
    map.set("ark.graphActivity.v1:ann", JSON.stringify({ on: true, days: old }));
    assert.equal(loadActivitySettings(storage, "ann").days, now, `saved ${old}`);
    assert.equal(sliderToDays(daysToSlider(now)), now);
  }
});

test("settings persist per user", () => {
  const map = new Map();
  const storage = { getItem: (k) => map.get(k) ?? null, setItem: (k, v) => map.set(k, v) };
  saveActivitySettings(storage, "ann", { on: true, days: 30 });
  assert.equal(loadActivitySettings(storage, "ann").on, true);
  assert.equal(loadActivitySettings(storage, "ann").days, 30);
  assert.equal(loadActivitySettings(storage, "bob").on, false);
  assert.equal(loadActivitySettings({ getItem: () => "{broken" }, "ann").on, false);
});

test("the last activity is the latest of the server time and the node's own times", () => {
  const node = { updated_at: "2026-11-20T00:00:00+00:00", created_at: "2026-11-01T00:00:00+00:00" };
  assert.equal(lastActivityMs(node, "2026-11-25T00:00:00+00:00"), Date.parse("2026-11-25T00:00:00Z"));
  assert.equal(lastActivityMs(node, "2026-11-10T00:00:00+00:00"), Date.parse("2026-11-20T00:00:00Z"));
  assert.equal(lastActivityMs({}, null), null);
  assert.equal(lastActivityMs({ updated_at: "not a date" }, undefined), null);
});

test("filtered activity trusts server timestamp over tag-bumped updated_at and normalizes ignore_tags (T-0606)", () => {
  assert.equal(ACTIVITY_DEFAULTS.ignoreMetaTags, true);
  assert.equal(activityIgnoreTagsParam(ACTIVITY_DEFAULTS), "1");
  assert.equal(activityIgnoreTagsParam({ ignoreMetaTags: false }), "0");
  assert.equal(normalizeIgnoredTagPrefixes(" Branch:, LINE, branch, custom: "), "branch, line, custom");
  assert.equal(activityIgnoreTagsParam({ ignoreMetaTags: true, ignoredTagPrefixes: "Branch:, custom" }), "branch,custom");

  const now = Date.parse("2026-12-13T12:00:00Z");
  const oldNodeReorged = { id: 10, created_at: "2026-11-01T00:00:00+00:00", updated_at: "2026-12-13T11:59:00+00:00" };
  const oldNodeNoRows = { id: 11, created_at: "2026-11-01T00:00:00+00:00", updated_at: "2026-12-13T11:59:00+00:00" };
  const freshNode = { id: 12, created_at: "2026-11-01T00:00:00+00:00", updated_at: "2026-12-13T11:59:00+00:00" };

  assert.equal(effectiveActivityMs(oldNodeReorged, "2026-11-01T00:00:00+00:00", true), Date.parse("2026-11-01T00:00:00Z"));
  assert.equal(effectiveActivityMs(oldNodeNoRows, null, true), Date.parse("2026-11-01T00:00:00Z"));

  const filteredData = {
    filtered: true,
    last: { 10: "2026-11-01T00:00:00+00:00", 12: "2026-12-13T11:59:00+00:00" },
    count: { 12: 1 },
  };
  const alphas = computeActivityAlphas([oldNodeReorged, oldNodeNoRows, freshNode], filteredData, { curve: "exp", days: 7, min: 0.15 }, now);
  assert.ok(alphas.get(10) < 0.2, `reorged old node should stay faded, got ${alphas.get(10)}`);
  assert.ok(alphas.get(11) < 0.2, `node without substantive rows should fall back to created_at, got ${alphas.get(11)}`);
  assert.ok(alphas.get(12) > 0.99, `fresh substantive node should stay opaque, got ${alphas.get(12)}`);

  // Turning off filtering (filtered: false) allows tag-bumped updated_at / server timestamp to brighten node 10.
  const unfilteredAlphas = computeActivityAlphas(
    [oldNodeReorged],
    { filtered: false, last: { 10: "2026-12-13T11:59:00+00:00" }, count: { 10: 1 } },
    { curve: "exp", days: 7, min: 0.15, ignoreMetaTags: false },
    now,
  );
  assert.ok(unfilteredAlphas.get(10) > 0.99);
});

test("computeActivityAlphas: last-activity source, missing times, live agents", () => {
  const now = Date.parse("2026-11-28T12:00:00Z");
  const nodes = [
    { id: 1, updated_at: "2026-11-01T00:00:00+00:00" },
    { id: 2, updated_at: "2026-11-01T00:00:00+00:00" },
    { id: 3 },
    { id: 4, updated_at: "2026-11-28T12:00:00+00:00" },
    { id: 5, updated_at: "2026-11-01T00:00:00+00:00" },
  ];
  // A comment on node 2 a moment ago (server activity), node 5 has an agent on it.
  const data = { last: { 2: "2026-11-28T12:00:00+00:00" }, count: {} };
  const alphas = computeActivityAlphas(nodes, data, { curve: "exp", days: 7, min: 0.15 }, now, new Set(["5"]));
  assert.ok(alphas.get(1) < 0.3);
  near(alphas.get(2), 1);
  near(alphas.get(3), 0.15);
  near(alphas.get(4), 1);
  near(alphas.get(5), 1);
  const noLive = computeActivityAlphas(nodes, data, { curve: "exp", days: 7, min: 0.15, live: false }, now, new Set(["5"]));
  assert.ok(noLive.get(5) < 0.3);
});

test("computeActivityAlphas: count source scales by the busiest node and recency", () => {
  const now = Date.parse("2026-11-28T12:00:00Z");
  const nodes = [{ id: 1 }, { id: 2 }, { id: 3 }];
  const data = { last: { 1: "2026-11-28T12:00:00+00:00", 2: "2026-11-28T12:00:00+00:00", 3: "2026-11-20T00:00:00+00:00" }, count: { 1: 20, 2: 2 } };
  const alphas = computeActivityAlphas(nodes, data, { source: "count", days: 7, min: 0.1 }, now);
  near(alphas.get(1), 1);
  assert.ok(alphas.get(2) > 0.1 && alphas.get(2) < alphas.get(1));
  near(alphas.get(3), 0.1);
});

test("selection, hover and search override the activity opacity", () => {
  near(focusAlpha(0.2, { selected: true }), 1);
  near(focusAlpha(0.2, { hovered: true }), 1);
  near(focusAlpha(0.2, { searched: true }), 1);
  near(focusAlpha(0.2, {}), 0.2);
  near(focusAlpha(undefined), 1);
});

test("edges take their more active end; quantise and the on/off fade", () => {
  near(edgeActivityAlpha(0.2, 0.9), 0.9);
  near(edgeActivityAlpha(undefined, 0.3), 1);
  near(quantizeAlpha(0.337), 0.35);
  near(quantizeAlpha(1.4), 1);
  near(mixAlpha(0.2, 0), 1);
  near(mixAlpha(0.2, 1), 0.2);
  near(mixAlpha(0.2, 0.5), 0.6);
});

test("graph.js and graph3d.js draw with the activity opacities", async () => {
  const graph = await readFile(new URL("../../ark_studio/web/js/graph.js", import.meta.url), "utf8");
  const g3d = await readFile(new URL("../../ark_studio/web/js/graph3d.js", import.meta.url), "utf8");
  // Loaded on demand: no static import that every graph test would need to mock.
  assert.match(graph, /import\("\.\/graph-activity\.js"\)/);
  assert.doesNotMatch(graph, /^import .*graph-activity/m);
  assert.match(graph, /_activity\?\.signature\(\)/); // scene tiles repaint on a change
  assert.match(graph, /_activity\?\.dataChanged\(\)/); // live sync refreshes the opacities
  assert.match(g3d, /attribute float aFade/);
  assert.match(g3d, /_activity\?\.prepare\(\)/);
  // The toolbar button is an icon only (title and aria-label carry the name).
  const btn = graph.slice(graph.indexOf("this.activityBtn = "), graph.indexOf(": null,", graph.indexOf("this.activityBtn = ")));
  assert.match(btn, /icon\("activity", "sm"\)\)/);
  assert.doesNotMatch(btn, /h\("span"/);
  assert.match(btn, /"aria-label": t\("graph\.activity\.title"\)/);
});

test("the topic page graph gets the activity mode, the menu a log days slider", async () => {
  const topics = await readFile(new URL("../../ark_studio/web/js/views/topics.js", import.meta.url), "utf8");
  const plan = await readFile(new URL("../../ark_studio/web/js/views/plan.js", import.meta.url), "utf8");
  const menu = await readFile(new URL("../../ark_studio/web/js/graph-activity.js", import.meta.url), "utf8");
  const ctor = topics.slice(topics.indexOf("new GraphView(canvasHost"), topics.indexOf("ctx.trackGraph(graph)"));
  assert.match(ctor, /\bactivity: true\b/);
  assert.match(plan, /\bactivity: true\b/);
  assert.match(menu, /max: DAY_SLIDER_STEPS/);
  assert.match(menu, /sliderToDays\(event\.target\.value\)/);
  assert.doesNotMatch(menu, /DAY_PRESETS/);
});

// ---- Filter rail > Time > Activity --------------------------------------

test("activity scores: the opacity model without the minimum floor, 0..1", () => {
  const now = Date.parse("2026-11-28T12:00:00Z");
  const nodes = [
    { id: 1, updated_at: "2026-11-28T12:00:00Z" }, // just now
    { id: 2, updated_at: "2026-11-21T12:00:00Z" }, // one half-life ago
    { id: 3, updated_at: "2026-11-14T12:00:00Z" }, // two half-lives ago
    { id: 4 }, // never
  ];
  const settings = { curve: "exp", days: 7, min: 0.4 };
  const scores = activityScores(nodes, null, settings, now);
  near(scores.get(1), 1);
  near(scores.get(2), 0.5);
  near(scores.get(3), 0.25);
  near(scores.get(4), 0);
  // The minimum opacity does not move the score; agents' presence is ignored.
  near(activityScores(nodes, null, { ...settings, min: 0.1, live: true }, now).get(2), 0.5);
  // Server activity counts like on the graph (a comment on node 4 a day ago).
  near(activityScores(nodes, { last: { 4: "2026-11-27T12:00:00Z" } }, settings, now).get(4), 0.5 ** (1 / 7));
});

test("activity threshold: values, filtering below it, and the age it stands for", () => {
  assert.equal(ACTIVITY_FILTER.initial, 0.3);
  assert.equal(activityFilterValue(0.42), 0.4);
  assert.equal(activityFilterValue(7), 1);
  assert.equal(activityFilterValue(-1), 0);
  assert.equal(activityFilterValue("x"), 0);
  const nodes = [{ id: 1 }, { id: 2 }, { id: 3 }];
  const scores = new Map([[1, 1], [2, 0.4], [3, 0.39]]);
  assert.deepEqual(filterByActivity(nodes, scores, 0.4).map((n) => n.id), [1, 2], "equal stays, lower goes");
  assert.deepEqual(filterByActivity(nodes, scores, 0).map((n) => n.id), [1, 2, 3], "0 keeps everything");
  assert.deepEqual(filterByActivity(nodes, scores, 1).map((n) => n.id), [1]);
  near(activityAgeDays(0.5, { curve: "exp", days: 7 }), 7);
  near(activityAgeDays(0.25, { curve: "exp", days: 7 }), 14);
  near(activityAgeDays(0.5, { curve: "linear", days: 10 }), 5);
  assert.equal(activityAgeDays(0.5, { curve: "step", days: 3 }), 3);
  assert.equal(activityAgeDays(1, { curve: "exp", days: 7 }), 0);
  assert.equal(activityAgeDays(0.5, { source: "count", days: 7 }), null, "counts have no single age");
  assert.equal(activityAgeDays(0, { days: 7 }), null);
});

test("GraphFilterIndex applies activity_min from the current activity source", () => {
  const now = Date.now();
  const iso = (days) => new Date(now - days * DAY).toISOString();
  const index = new GraphFilterIndex({ nodes: [
    { id: 1, title: "a", type: "claim", updated_at: iso(0), tags: [] },
    { id: 2, title: "b", type: "claim", updated_at: iso(7), tags: [] },
    { id: 3, title: "c", type: "claim", updated_at: iso(30), tags: [] },
  ] });
  const ids = (query) => index.filter(query, "", { all: true }).nodes.map((n) => n.id).sort();
  try {
    setActivitySource(() => ({ settings: { curve: "exp", days: 7 }, data: null }));
    assert.deepEqual(ids({}), [1, 2, 3]);
    assert.deepEqual(ids({ activity_min: 0.4 }), [1, 2]);
    assert.deepEqual(ids({ activity_min: 0.6 }), [1]);
    // Server activity revives node 3; a new data object is picked up.
    setActivitySource(() => ({ settings: { curve: "exp", days: 7 }, data: { last: { 3: iso(0) } } }));
    assert.deepEqual(ids({ activity_min: 0.6 }), [1, 3]);
    // Facets count with the threshold too.
    assert.equal(index.facets({ activity_min: 0.6 }).types.claim, 2);
    // A longer half-life lets more through.
    setActivitySource(() => ({ settings: { curve: "exp", days: 30 }, data: null }));
    assert.deepEqual(ids({ activity_min: 0.6 }), [1, 2]);
  } finally {
    setActivitySource(null);
  }
});
