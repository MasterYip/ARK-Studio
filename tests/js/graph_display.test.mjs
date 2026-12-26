// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0036: graph display settings by graph type (classification, migration
// from browser storage, project default + personal override resolution) and
// the per-project Mind node state.
// Run: node --test tests/js/graph_display.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

import {
  FORCE_NODE_SIZE_PRESETS, GRAPH_DISPLAY_TABS, GRAPH_DISPLAY_DEFAULTS, GRAPH_STORAGE_CLASSES,
  normalizeGraphDisplay, resolveGraphDisplay, setGraphDisplayValue, clearGraphDisplayTab, toMindSettings,
} from "../../ark_studio/web/js/graph-display.js";
import { resolveAppearance, mergeOverrides } from "../../ark_studio/web/js/appearance-overrides.js";
import {
  adoptLegacy, createMindNodeStore, toServerEntry, fromServerEntry, normalizeMindNodeState,
  LEGACY_WIDTHS_KEY, LEGACY_PINNED_KEY,
} from "../../ark_studio/web/js/mind-node-state.js";
import { loadLocalOptions, storableOptions } from "../../ark_studio/web/js/local-graph-model.js";

const repo = new URL("../../", import.meta.url);

// Every value the old "ark.mind.v1" record held (mind-settings.js before T-0036).
const OLD_MIND_KEYS = ["align", "autoLayout", "markerScale", "markerGap", "markerArc", "mindMarkerScale",
  "showMindImages", "nodeTransitions"];

test("classification: every old browser setting has a home", () => {
  assert.equal(GRAPH_STORAGE_CLASSES["ark.mind.v1"].category, "a");
  assert.equal(GRAPH_STORAGE_CLASSES[LEGACY_WIDTHS_KEY].category, "b");
  assert.equal(GRAPH_STORAGE_CLASSES[LEGACY_PINNED_KEY].category, "b");
  for (const key of ["ark.mindImageSizes", "ark.mindPinnedMedia", "ark.graphMode"]) {
    assert.equal(GRAPH_STORAGE_CLASSES[key].category, "retired", key);
  }
  for (const key of ["ark.graphHeight", "ark.infoHubPath", "ark.remote*"]) assert.equal(GRAPH_STORAGE_CLASSES[key].category, "c", key);
  for (const entry of Object.values(GRAPH_STORAGE_CLASSES)) assert.ok(["a", "b", "c", "retired"].includes(entry.category));
  // The camelCase view keeps the old names, so graph.js reads the same fields.
  const view = toMindSettings(GRAPH_DISPLAY_DEFAULTS);
  for (const key of OLD_MIND_KEYS) assert.ok(key in view, key);
  assert.deepEqual(
    {
      ...view,
      imageSize: undefined, localDepth: undefined, localRings: undefined, agentPresence: undefined, rememberPositions: undefined,
      nodeSizeMetric: undefined, nodeSizeScale: undefined, nodeSizeMin: undefined, nodeSizeMax: undefined, nodeSizeContrast: undefined,
    },
    {
      align: "left", autoLayout: true, markerScale: 1.35, markerGap: 0.55, markerArc: 0.4, mindMarkerScale: 0.7,
      showMindImages: true, nodeTransitions: true, imageSize: undefined, localDepth: undefined, localRings: undefined,
      agentPresence: undefined, rememberPositions: undefined,
      nodeSizeMetric: undefined, nodeSizeScale: undefined, nodeSizeMin: undefined, nodeSizeMax: undefined, nodeSizeContrast: undefined,
    },
    "built-in defaults are the old MIND_DEFAULTS");
  // T-0043: agent activity on the graphs is on by default.
  assert.equal(view.agentPresence, true);
  // T-0344: remembering graph positions & view is on by default.
  assert.equal(view.rememberPositions, true);
  // T-0926 / T-1006: configurable force/3D node size defaults use the "hubs" preset.
  assert.deepEqual(
    [view.nodeSizeMetric, view.nodeSizeScale, view.nodeSizeMin, view.nodeSizeMax, view.nodeSizeContrast],
    ["degree", "linear", 4, 34, 0.9],
  );
  assert.deepEqual(
    Object.fromEntries(Object.keys(FORCE_NODE_SIZE_PRESETS.hubs).map((k) => [k, GRAPH_DISPLAY_DEFAULTS.force[k]])),
    FORCE_NODE_SIZE_PRESETS.hubs,
    "built-in force node-size defaults match the hubs preset",
  );
  assert.equal(Object.keys(FORCE_NODE_SIZE_PRESETS)[0], "hubs", "hubs preset listed first");
});

test("the client table matches the Go validation (graphdisplay.go)", async () => {
  const go = await readFile(new URL("ark_studio/server/internal/settings/graphdisplay.go", repo), "utf8");
  for (const tab of GRAPH_DISPLAY_TABS) {
    assert.ok(go.includes(`{"${tab.id}", []gdField{`), tab.id);
    for (const field of tab.fields) {
      const kind = { bool: "gdBool", number: "gdNumber", int: "gdInt", choice: "gdChoice" }[field.kind];
      const range = field.min !== undefined ? `, min: ${field.min}, max: ${field.max}` : "";
      const choices = field.choices ? `, choices: []string{${field.choices.map((c) => `"${c}"`).join(", ")}}` : "";
      assert.ok(go.includes(`{key: "${field.key}", kind: ${kind}${range}${choices}}`), `${tab.id}.${field.key}`);
      assert.equal(field.default, GRAPH_DISPLAY_DEFAULTS[tab.id][field.key]);
    }
  }
});

test("normalize keeps a sparse, valid override", () => {
  assert.deepEqual(normalizeGraphDisplay({
    mind: { align: "center", show_images: "no", image_size: 300, depth: 2 }, force: {}, tree: { a: 1 },
    local: { depth: 2.5, rings: false },
  }), { mind: { align: "center", image_size: 300 }, local: { rings: false } });
  assert.deepEqual(normalizeGraphDisplay(null), {});
  assert.deepEqual(normalizeGraphDisplay([]), {});
});

test("resolution is per setting: personal, then project, then built-in", () => {
  const project = { mind: { show_images: false, align: "center" }, local: { depth: 3 } };
  const personal = { mind: { align: "left" } };
  const { values, source } = resolveGraphDisplay(project, personal);
  assert.equal(values.mind.align, "left");
  assert.equal(source.mind.align, "personal");
  assert.equal(values.mind.show_images, false);
  assert.equal(source.mind.show_images, "project");
  assert.equal(values.local.depth, 3);
  assert.equal(values.mind.auto_layout, true);
  assert.equal(source.mind.auto_layout, "default");
  // Without a project default the built-in value applies to everyone.
  assert.deepEqual(resolveGraphDisplay(null, null).values, JSON.parse(JSON.stringify(GRAPH_DISPLAY_DEFAULTS)));
  // T-0344: general.remember_positions supports project default + personal override.
  const projOff = resolveGraphDisplay({ general: { remember_positions: false } }, {});
  assert.equal(projOff.values.general.remember_positions, false);
  assert.equal(projOff.source.general.remember_positions, "project");
  assert.equal(toMindSettings(projOff.values).rememberPositions, false);
  const personalOn = resolveGraphDisplay({ general: { remember_positions: false } }, { general: { remember_positions: true } });
  assert.equal(personalOn.values.general.remember_positions, true);
  assert.equal(personalOn.source.general.remember_positions, "personal");
  assert.equal(toMindSettings(personalOn.values).rememberPositions, true);
});

test("a project default reaches everyone who has not overridden it", () => {
  const project = { graph_display: { force: { marker_scale: 2 } } };
  const other = resolveAppearance(project, {});
  assert.equal(other.graph_display.values.force.marker_scale, 2);
  assert.equal(other.source.graph_display, "project");
  const me = resolveAppearance(project, { graph_display: { force: { marker_scale: 0.8 } } });
  assert.equal(me.graph_display.values.force.marker_scale, 0.8);
  assert.equal(me.source.graph_display, "personal");
  // Other groups are unaffected.
  assert.equal(me.source.graph, "project");
});

test("reset to project default: per setting and per tab", () => {
  let mine = setGraphDisplayValue({}, "mind", "align", "center");
  mine = setGraphDisplayValue(mine, "mind", "auto_layout", false);
  mine = setGraphDisplayValue(mine, "local", "rings", false);
  assert.deepEqual(mine, { mind: { align: "center", auto_layout: false }, local: { rings: false } });
  mine = setGraphDisplayValue(mine, "mind", "align", null);
  assert.deepEqual(mine, { mind: { auto_layout: false }, local: { rings: false } });
  mine = clearGraphDisplayTab(mine, "mind");
  assert.deepEqual(mine, { local: { rings: false } });
  // Invalid values and unknown settings do not become overrides.
  assert.deepEqual(setGraphDisplayValue({}, "mind", "align", "up"), {});
  assert.deepEqual(setGraphDisplayValue({}, "mind", "zoom", 1), {});
  // The account store: an empty group clears it.
  assert.deepEqual(mergeOverrides({ graph_display: { local: { rings: false } } }, { graph_display: {} }), {});
  assert.deepEqual(mergeOverrides({}, { graph_display: mine }), { graph_display: mine });
});

test("Mind node state: server shape, bounds and lazy adoption of the old maps", () => {
  const state = normalizeMindNodeState({
    widths: { "U-1": 240.4, "U-2": 20, "": 300 },
    pinned: { "U-1": { mediaId: 7, side: "middle", w: 260, h: 130, aspect: 2 }, "U-3": { mediaId: null, w: 1, h: 1 } },
  });
  assert.deepEqual(state, { widths: { "U-1": 240 }, pinned: { "U-1": { mediaId: 7, side: "right", w: 260, h: 130, aspect: 2 } } });
  const entry = toServerEntry(state);
  assert.deepEqual(entry, { widths: { "U-1": 240 }, pinned_images: { "U-1": { media_id: 7, side: "right", w: 260, h: 130, aspect: 2 } } });
  assert.deepEqual(fromServerEntry(entry), state);
  assert.equal(toServerEntry({}), null);

  const legacy = { widths: { "U-1": 300, "U-9": 200, "U-5": 100 }, pinned: { "U-9": { mediaId: "m", w: 50, h: 50 } } };
  const moved = adoptLegacy({ widths: { "U-1": 250 } }, legacy, ["U-1", "U-9", "U-5"]);
  assert.equal(moved.changed, true);
  // The project's own value wins; widths under 126 px were ignored before and stay so.
  assert.deepEqual(moved.state.widths, { "U-1": 250, "U-9": 200 });
  assert.deepEqual(moved.state.pinned, { "U-9": { mediaId: "m", side: "right", w: 50, h: 50 } });
  assert.deepEqual(moved.legacy, { widths: {}, pinned: {} });
});

test("Mind node store: per project, saved once per change", async () => {
  const storage = new Map([
    [LEGACY_WIDTHS_KEY, JSON.stringify({ "U-1": 300, "U-2": 200 })],
  ]);
  const local = { getItem: (k) => storage.get(k) ?? null, setItem: (k, v) => storage.set(k, v), removeItem: (k) => storage.delete(k) };
  const saved = [];
  let project = "p1";
  const server = { p2: { widths: { "U-7": 222 } } };
  const store = createMindNodeStore({
    projectId: () => project, loadEntry: (id) => server[id] || null,
    saveEntry: (id, value) => saved.push([id, value]), storage: local, delay: 0,
  });
  // p1 shows U-1 only: it is adopted, U-2 waits for its project.
  assert.deepEqual(store.get(["U-1"]).widths, { "U-1": 300 });
  assert.deepEqual(JSON.parse(storage.get(LEGACY_WIDTHS_KEY)), { "U-2": 200 });
  store.update({ widths: { "U-3": 180 }, pinned: { "U-1": { mediaId: 1, side: "left", w: 100, h: 50 } } });
  await new Promise((resolve) => setTimeout(resolve, 5));
  assert.deepEqual(saved, [["p1", {
    widths: { "U-1": 300, "U-3": 180 }, pinned_images: { "U-1": { media_id: 1, side: "left", w: 100, h: 50 } },
  }]]);
  // Another project has its own state.
  project = "p2";
  assert.deepEqual(store.get(["U-7"]).widths, { "U-7": 222 });
  store.update({ widths: { "U-7": null } });
  await new Promise((resolve) => setTimeout(resolve, 5));
  assert.deepEqual(saved.at(-1), ["p2", null]);
  // Adopting a fresher profile sends a pending change first, never an empty entry.
  const slow = createMindNodeStore({ projectId: () => "p3", loadEntry: () => null,
    saveEntry: (id, value) => saved.push([id, value]), storage: null, delay: 60_000 });
  slow.update({ widths: { "U-4": 300 } });
  slow.reset();
  assert.deepEqual(saved.at(-1), ["p3", { widths: { "U-4": 300 } }]);
  slow.reset();
  assert.equal(saved.at(-1)[0], "p3");
  assert.deepEqual(slow.get(["U-4"]).widths, {});
});

test("Local graph: the default depth applies until a depth is picked", () => {
  let loaded = loadLocalOptions(null, 3);
  assert.deepEqual([loaded.options.depth, loaded.depthChosen], [3, false]);
  loaded = loadLocalOptions(JSON.stringify({ layout: "mind" }), 3);
  assert.deepEqual([loaded.options.depth, loaded.options.layout, loaded.depthChosen], [3, "mind", false]);
  loaded = loadLocalOptions(JSON.stringify({ depth: 1 }), 3);
  assert.deepEqual([loaded.options.depth, loaded.depthChosen], [1, true]);
  // a depth equal to the default reads as not chosen
  assert.equal(loadLocalOptions(JSON.stringify({ depth: 3 }), 3).depthChosen, false);
  assert.equal(loadLocalOptions("not json", 2).options.depth, 2);
  // v3 stores depth only when chosen.
  assert.equal("depth" in storableOptions({ depth: 3, direction: "both" }, false), false);
  assert.equal(storableOptions({ depth: 1 }, true).depth, 1);
  loaded = loadLocalOptions(JSON.stringify({ direction: "out" }), 2);
  assert.deepEqual([loaded.options.depth, loaded.options.direction, loaded.depthChosen], [2, "out", false]);
  loaded = loadLocalOptions(JSON.stringify({ depth: 3 }), 2);
  assert.deepEqual([loaded.options.depth, loaded.depthChosen], [3, true]);
});

test("T-0926: force node size settings normalize, resolve per layer, and presets stay valid", () => {
  for (const [name, preset] of Object.entries(FORCE_NODE_SIZE_PRESETS)) {
    const clean = normalizeGraphDisplay({ force: preset });
    assert.deepEqual(clean.force, preset, `preset ${name} should survive normalizeGraphDisplay`);
  }
  assert.deepEqual(FORCE_NODE_SIZE_PRESETS.hubs, {
    node_size_metric: "degree",
    node_size_scale: "linear",
    node_size_min: 4,
    node_size_max: 34,
    node_size_contrast: 0.9,
  });
  const invalid = normalizeGraphDisplay({
    force: {
      node_size_metric: "pagerank",
      node_size_scale: "exp",
      node_size_min: 1,
      node_size_max: 200,
      node_size_contrast: 9,
    },
  });
  assert.deepEqual(invalid, {});
  const resolved = resolveGraphDisplay(
    { force: { node_size_metric: "in_degree", node_size_max: 56 } },
    { force: { node_size_scale: "power", node_size_contrast: 1.8 } },
  );
  assert.equal(resolved.values.force.node_size_metric, "in_degree");
  assert.equal(resolved.source.force.node_size_metric, "project");
  assert.equal(resolved.values.force.node_size_scale, "power");
  assert.equal(resolved.source.force.node_size_scale, "personal");
  assert.equal(resolved.values.force.node_size_min, 4);
  assert.equal(resolved.source.force.node_size_min, "default");
  const mind = toMindSettings(resolved.values);
  assert.deepEqual(
    [mind.nodeSizeMetric, mind.nodeSizeScale, mind.nodeSizeMin, mind.nodeSizeMax, mind.nodeSizeContrast],
    ["in_degree", "power", 4, 56, 1.8],
  );
  const cleared = resolveGraphDisplay({}, clearGraphDisplayTab({ force: { node_size_scale: "sqrt", node_size_min: 7 } }, "force"));
  assert.deepEqual(
    [cleared.values.force.node_size_metric, cleared.values.force.node_size_scale, cleared.values.force.node_size_min, cleared.values.force.node_size_max, cleared.values.force.node_size_contrast],
    ["degree", "linear", 4, 34, 0.9],
  );
});
