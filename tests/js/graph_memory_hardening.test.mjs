// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0344: graph position/view memory toggle, one-click memory clear,
// coordinate/camera sanitization, and EN/ZH i18n parity.
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/graph_memory_hardening.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";
import {
  loadGraphCore, loadNodeGraphLayout, loadNodeCard, loadGraphSprites, loadMindLayout, loadGraphChange,
} from "./load_graph_core.mjs";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const plain = (value) => JSON.parse(JSON.stringify(value));

function memoryStorage(entries = {}) {
  const map = new Map(Object.entries(entries));
  return {
    get length() { return map.size; },
    key: (i) => [...map.keys()][i] ?? null,
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    has: (k) => map.has(k),
    map,
  };
}

let sharedGraphModule = null;

async function loadGraphModule({ localStorage = null } = {}) {
  if (sharedGraphModule) {
    sharedGraphModule.context.localStorage = localStorage;
    sharedGraphModule.settings.rememberPositions = true;
    sharedGraphModule.settings.mindMarkerScale = 0.7;
    sharedGraphModule.settings.showMindImages = false;
    sharedGraphModule.ns.seedGraphCameras({});
    return sharedGraphModule;
  }
  const settings = { rememberPositions: true, mindMarkerScale: 0.7, showMindImages: false };
  const context = vm.createContext({
    window: {},
    document: {},
    localStorage,
    setTimeout,
    clearTimeout,
    requestAnimationFrame: (cb) => setTimeout(() => cb(Date.now()), 0),
    cancelAnimationFrame: (id) => clearTimeout(id),
    performance: { now: () => Date.now() },
  });
  const core = await loadGraphCore(context);
  const graphModule = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/graph.js", import.meta.url), "utf8"),
    { context },
  );
  const imports = {
    "./dom.js": {
      h() {}, clear() {}, copyText() {}, typeColor: () => "#60a5fa", statusColor: () => "#14b8a6",
      clamp: (n, min, max) => Math.max(min, Math.min(max, n)),
    },
    "./i18n.js": { t: (s) => s, hasKey: () => false, typeLabel: (s) => s, statusLabel() {}, relLabel() {} },
    "./icons.js": { icon() {}, drawStatusIcon() {} },
    "./physics.js": { normalizeGraphPhysics: (s) => s, GRAPH_DEFAULTS: {} },
    "./mind-settings.js": { getMindSettings: () => settings },
    "./shortcuts.js": { getTagShortcuts: () => ({}), shortcutMatches() {} },
    "./context-menu.js": { openContextMenu() {} },
    "./image-copy.js": { imageCopyMenuItems: () => [] },
    "./api.js": { authenticatedUrl: (u) => u },
    "./graph-force.js": { applyRepulsion() {} },
    "./graph-layout-cache.js": {
      loadForcePositions: () => new Map(),
      saveForcePositions: () => false,
      clearForcePositions: () => {},
      nodePositionKey: (n) => n?.uid || String(n?.id ?? ""),
    },
    "./assign-menu.js": { assignMenuItem() {} },
    "./export-menu.js": { exportBundleMenuItem() {} },
    "./node-history.js": { historyMenuItem() {} },
    "./locate-map.js": { locateInMapItem: () => null, isLocateShortcut: () => false, locateShortcut: () => "Alt+M", locateUnit: () => false },
    "./topic-menu.js": { openTopicMenuItem: () => null },
    "./locate-map-model.js": { locateCamera: (node, zoom) => ({ zoom, pan: { x: -node.x * zoom, y: -node.y * zoom } }) },
    "./presence-ui.js": { attachPresenceOverlay: () => null, createPresenceChip: () => ({ el: null, destroy() {} }) },
    "./read-edit-mode.js": { rememberMode() {}, savedMode: () => "read" },
    "./graph-viewport-model.js": { pointsOnScreen: () => 1, viewportAction: () => "keep", anchorShift: () => null },
    "./users.js": { currentUsername: () => "alice" },
    "./components.js": { toast() {} },
    "./graph3d-model.js": {
      loadViewChoice: () => "3d", saveViewChoice() {}, loadGraph3DSettings: () => ({}), saveGraph3DSettings() {}, graph3DAvailable: () => false,
    },
  };
  const i18n = new vm.SyntheticModule(Object.keys(imports["./i18n.js"]), function () {
    for (const [name, value] of Object.entries(imports["./i18n.js"])) this.setExport(name, value);
  }, { context });
  const markers = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/markers.js", import.meta.url), "utf8"),
    { context },
  );
  await markers.link(() => i18n);
  const nodeLayout = await loadNodeGraphLayout(context);
  const nodeCard = await loadNodeCard(context);
  const graphSprites = await loadGraphSprites(context);
  const mindLayoutModule = await loadMindLayout(context, nodeCard);
  const graphChange = await loadGraphChange(context);
  const selectionModel = new vm.SourceTextModule(
    await readFile(new URL("../../ark_studio/web/js/selection-model.js", import.meta.url), "utf8"),
    { context },
  );
  await selectionModel.link(() => { throw new Error("selection-model.js has no imports"); });
  await graphModule.link((specifier) => (
    specifier === "./selection-model.js" ? selectionModel
      : specifier === "./graph-change.js" ? graphChange
        : specifier === "./graph-core.js" ? core
          : specifier === "./node-graph-layout.js" ? nodeLayout
            : specifier === "./node-card.js" ? nodeCard
              : specifier === "./graph-sprites.js" ? graphSprites
                : specifier === "./mind-layout.js" ? mindLayoutModule
                  : specifier === "./markers.js" ? markers
                    : specifier === "./i18n.js" ? i18n
                      : new vm.SyntheticModule(Object.keys(imports[specifier]), function () {
                        for (const [name, value] of Object.entries(imports[specifier])) this.setExport(name, value);
                      }, { context })
  ));
  await graphModule.evaluate();
  sharedGraphModule = { ns: graphModule.namespace, settings, context };
  return sharedGraphModule;
}

test("clearSavedGraphMemory removes graph storage keys and clears projectState cameras while keeping non-graph state", async () => {
  const { ns } = await loadGraphModule();
  ns.seedGraphCameras({ "p1:map": { zoom: 1.5, pan: { x: 10, y: 20 }, layout: "force" } });
  assert.equal(ns.graphCameraEntries().length, 1);

  const storage = memoryStorage({
    "ark.nodeGraph.v1:proj:map": JSON.stringify({ positions: { A: { x: 1, y: 2 } } }),
    "ark.graph3d.view.v1.alice": JSON.stringify({ "p1:map": "3d" }),
    "ark.resourcesGraph.positions": JSON.stringify({ host1: { x: 10, top: 20 } }),
    "ark.forcePos.v1:2d:p1:map": JSON.stringify({ v: 1, t: 1, p: { A: [1, 2] } }),
    "ark.forcePos.v1:__index": JSON.stringify([{ k: "ark.forcePos.v1:2d:p1:map", t: 1 }]),
    "ark.projectState.v1.alice": JSON.stringify({
      v: 1,
      projects: {
        p1: {
          v: 1,
          route: "#/map",
          cameras: { "p1:map": { zoom: 2, pan: { x: 10, y: 20 }, layout: "force" } },
          scrollY: 120,
        },
        p2: {
          v: 1,
          route: "#/tasks",
          cameras: {},
          scrollY: 50,
        },
      },
    }),
    "ark.unrelated.key": "keep-me",
  });

  const cleared = ns.clearSavedGraphMemory({ storage });
  assert.equal(cleared, 6);
  assert.equal(ns.graphCameraEntries().length, 0);
  assert.equal(storage.has("ark.nodeGraph.v1:proj:map"), false);
  assert.equal(storage.has("ark.graph3d.view.v1.alice"), false);
  assert.equal(storage.has("ark.resourcesGraph.positions"), false);
  assert.equal(storage.has("ark.forcePos.v1:2d:p1:map"), false);
  assert.equal(storage.has("ark.forcePos.v1:__index"), false);
  assert.equal(storage.getItem("ark.unrelated.key"), "keep-me");

  const ps = JSON.parse(storage.getItem("ark.projectState.v1.alice"));
  assert.deepEqual(ps.projects.p1.cameras, {});
  assert.equal(ps.projects.p1.route, "#/map", "non-graph route is preserved");
  assert.equal(ps.projects.p1.scrollY, 120, "non-graph scrollY is preserved");
  assert.equal(ps.projects.p2.route, "#/tasks");
});

test("seedGraphCameras and graphCameraEntries enforce bounds and respect rememberPositions toggle", async () => {
  const { ns, settings } = await loadGraphModule();

  ns.seedGraphCameras({
    "p1:good": { zoom: 1.2, pan: { x: 50, y: -50 }, layout: "force" },
    "p1:huge_pan": { zoom: 1, pan: { x: ns.MAX_GRAPH_COORD + 1, y: 0 }, layout: "force" },
    "p1:nan_pan": { zoom: 1, pan: { x: NaN, y: 0 }, layout: "force" },
    "p1:bad_zoom_hi": { zoom: 20, pan: { x: 0, y: 0 }, layout: "force" },
    "p1:bad_zoom_lo": { zoom: 0.01, pan: { x: 0, y: 0 }, layout: "force" },
  });
  assert.deepEqual(plain(ns.graphCameraEntries().map(([k]) => k)), ["p1:good"]);

  // Disabling rememberPositions suppresses camera read/write.
  settings.rememberPositions = false;
  assert.equal(ns.rememberGraphPositionsEnabled(), false);
  assert.deepEqual(plain(ns.graphCameraEntries()), []);
  ns.clearGraphMemoryCache();
  ns.seedGraphCameras({ "p1:ignored": { zoom: 1, pan: { x: 0, y: 0 }, layout: "force" } });
  settings.rememberPositions = true;
  assert.deepEqual(plain(ns.graphCameraEntries()), []);
});

test("_loadNodeGraphState and _saveNodeGraphState filter bad coords and respect rememberPositions", async () => {
  const store = memoryStorage({
    "ark.nodeGraph.test": JSON.stringify({
      positions: {
        OK: { x: 10, y: -20 },
        HUGE: { x: 2e5, y: 0 },
        NAN: { x: NaN, y: 5 },
        NULL: { x: null, y: 5 },
        STR: { x: "10", y: 5 },
      },
      bends: {
        e1: { x: 50, y: 60 },
        e2: { x: -2e5, y: 0 },
        e3: { x: Infinity, y: 1 },
      },
      widths: { OK: 240 },
    }),
  });
  const { ns, settings } = await loadGraphModule({ localStorage: store });
  const fakeGraph = {
    layout: "node",
    nodeGraphKey: "ark.nodeGraph.test",
    opts: {},
    nodes: [
      { id: 1, uid: "A", x: 100, y: 200, nodeW: 260 },
      { id: 2, uid: "B", x: 5e5, y: 10, nodeW: null },
      { id: 3, uid: "C", x: NaN, y: 10, nodeW: null },
    ],
    edges: [
      { id: 10, routeBend: { x: 30, y: 40 } },
      { id: 11, routeBend: { x: 5e5, y: 40 } },
    ],
  };

  const loaded = plain(ns.GraphView.prototype._loadNodeGraphState.call(fakeGraph));
  assert.deepEqual(loaded.positions, { OK: { x: 10, y: -20 } });
  assert.deepEqual(loaded.bends, { e1: { x: 50, y: 60 } });
  assert.deepEqual(loaded.widths, { OK: 240 });

  ns.GraphView.prototype._saveNodeGraphState.call(fakeGraph);
  const saved = JSON.parse(store.getItem("ark.nodeGraph.test"));
  assert.deepEqual(saved.positions, { A: { x: 100, y: 200 } });
  assert.deepEqual(saved.bends, { 10: { x: 30, y: 40 } });

  // When rememberPositions is false: load returns empty, save is a no-op (even with nodeLayoutStore).
  settings.rememberPositions = false;
  let storeSaved = false;
  fakeGraph.opts = {
    nodeLayoutStore: {
      load: () => ({ positions: { X: { x: 1, y: 2 } }, bends: {}, widths: {} }),
      save: () => { storeSaved = true; },
    },
  };
  assert.deepEqual(plain(ns.GraphView.prototype._loadNodeGraphState.call(fakeGraph)), { positions: {}, bends: {}, widths: {} });
  ns.GraphView.prototype._saveNodeGraphState.call(fakeGraph);
  assert.equal(storeSaved, false);

  // _forceCacheEnabled and _saved3D both return false when rememberPositions is false.
  const forceGraph = { cameraKey: "p1:map", opts: {}, view3dBtn: {}, _view3dPage: () => "p1:map" };
  assert.equal(ns.GraphView.prototype._forceCacheEnabled.call(forceGraph), false);
  assert.equal(ns.GraphView.prototype._saved3D.call(forceGraph), false);
});

test("destroy refuses to save camera when unfitted, corrupted, or rememberPositions is off", async () => {
  const { ns, settings } = await loadGraphModule();
  const makeDestroyable = (overrides) => ({
    layout: "force",
    nodes: [],
    opts: {},
    cameraKey: "p1:map",
    _fitted: true,
    zoom: 1.5,
    pan: { x: 10, y: 20 },
    _hideGhost() {},
    _closeEditor() {},
    _unwatchLineDrag() {},
    _cancelCameraAnimation() {},
    _cancelWheelSmoothing() {},
    ...overrides,
  });

  // Unfitted graph is skipped.
  ns.GraphView.prototype.destroy.call(makeDestroyable({ _fitted: false, cameraKey: "p1:unfitted" }));
  // Out-of-bounds pan is skipped.
  ns.GraphView.prototype.destroy.call(makeDestroyable({ pan: { x: 2e5, y: 0 }, cameraKey: "p1:huge" }));
  // NaN zoom is skipped.
  ns.GraphView.prototype.destroy.call(makeDestroyable({ zoom: NaN, cameraKey: "p1:nan" }));
  // Valid fitted graph is saved.
  ns.GraphView.prototype.destroy.call(makeDestroyable({ cameraKey: "p1:valid" }));
  assert.deepEqual(plain(ns.graphCameraEntries().map(([k]) => k)), ["p1:valid"]);

  // Disabled rememberPositions skips saving.
  settings.rememberPositions = false;
  ns.GraphView.prototype.destroy.call(makeDestroyable({ cameraKey: "p1:off" }));
  settings.rememberPositions = true;
  assert.deepEqual(plain(ns.graphCameraEntries().map(([k]) => k)), ["p1:valid"]);
});

test("EN and ZH i18n dictionaries have zero key diff and include all T-0344 keys", () => {
  const enKeys = new Set(Object.keys(EN));
  const zhKeys = new Set(Object.keys(ZH));
  const onlyEn = [...enKeys].filter((k) => !zhKeys.has(k));
  const onlyZh = [...zhKeys].filter((k) => !enKeys.has(k));
  assert.deepEqual(onlyEn, [], `EN-only keys: ${onlyEn.join(", ")}`);
  assert.deepEqual(onlyZh, [], `ZH-only keys: ${onlyZh.join(", ")}`);
  for (const key of [
    "settings.graphs.general.remember_positions",
    "settings.graphs.general.remember_positions_hint",
    "settings.graphs.general.clear_memory",
    "settings.graphs.general.clear_memory_hint",
    "settings.graphs.general.clear_memory_done",
  ]) {
    assert.ok(enKeys.has(key), `missing EN key ${key}`);
    assert.ok(zhKeys.has(key), `missing ZH key ${key}`);
  }
});
