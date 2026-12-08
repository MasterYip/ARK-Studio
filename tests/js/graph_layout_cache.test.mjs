// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  forceLayoutKey,
  nodePositionKey,
  loadForcePositions,
  saveForcePositions,
  clearForcePositions,
} from "../../ark_studio/web/js/graph-layout-cache.js";

function memoryStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
    keys: () => [...map.keys()],
  };
}

test("2D and 3D force positions round-trip cleanly with 0.1 rounding and separate namespaces", () => {
  const store = memoryStorage();
  assert.equal(forceLayoutKey("2d", "prj_1:map::graph"), "ark.forcePos.v1:2d:prj_1:map::graph");
  assert.equal(forceLayoutKey("3d", "prj_1:map::graph"), "ark.forcePos.v1:3d:prj_1:map::graph");
  assert.equal(forceLayoutKey("2d", ""), "");
  assert.equal(nodePositionKey({ id: 42, uid: "T-0042" }), "T-0042");
  assert.equal(nodePositionKey({ id: 42 }), "42");

  assert.equal(saveForcePositions("2d", "prj_1:map::graph", [
    ["T-0001", { x: 12.34, y: -45.67 }],
    ["T-0002", { x: 100, y: 200 }],
    ["BAD", { x: NaN, y: 10 }],
  ], store), true);

  assert.equal(saveForcePositions("3d", "prj_1:map::graph", [
    ["T-0001", { x: 1.25, y: 2.34, z: -3.49 }],
  ], store), true);

  const loaded2d = loadForcePositions("2d", "prj_1:map::graph", store);
  assert.deepEqual(loaded2d.get("T-0001"), { x: 12.3, y: -45.7 });
  assert.deepEqual(loaded2d.get("T-0002"), { x: 100, y: 200 });
  assert.equal(loaded2d.has("BAD"), false);

  const loaded3d = loadForcePositions("3d", "prj_1:map::graph", store);
  assert.deepEqual(loaded3d.get("T-0001"), { x: 1.3, y: 2.3, z: -3.5 });

  clearForcePositions("2d", "prj_1:map::graph", store);
  assert.equal(loadForcePositions("2d", "prj_1:map::graph", store).size, 0);
  assert.equal(loadForcePositions("3d", "prj_1:map::graph", store).size, 1);
});

test("LRU eviction caps stored graph snapshots", () => {
  const store = memoryStorage();
  saveForcePositions("2d", "g1", [["A", { x: 1, y: 2 }]], store, { maxEntries: 2, now: 100 });
  saveForcePositions("2d", "g2", [["B", { x: 3, y: 4 }]], store, { maxEntries: 2, now: 200 });
  saveForcePositions("2d", "g3", [["C", { x: 5, y: 6 }]], store, { maxEntries: 2, now: 300 });

  assert.equal(loadForcePositions("2d", "g1", store).size, 0);
  assert.equal(loadForcePositions("2d", "g2", store).size, 1);
  assert.equal(loadForcePositions("2d", "g3", store).size, 1);
});

test("out-of-bounds force coordinates (> 1e5) are dropped on save and load", () => {
  const store = memoryStorage();
  assert.equal(saveForcePositions("2d", "g_bounds", [
    ["OK", { x: 100000, y: -100000 }],
    ["HUGE", { x: 100001, y: 0 }],
    ["INF", { x: Infinity, y: 0 }],
  ], store), true);
  const loaded = loadForcePositions("2d", "g_bounds", store);
  assert.deepEqual(loaded.get("OK"), { x: 100000, y: -100000 });
  assert.equal(loaded.has("HUGE"), false);
  assert.equal(loaded.has("INF"), false);
  // Corrupt stored payload directly and verify load drops extreme/non-numeric values.
  store.setItem(forceLayoutKey("2d", "g_corrupt"), JSON.stringify({
    v: 1, t: 1, p: { OK: [10, 20], FAR: [2e5, 0], NAN: [null, 1], EMPTY: ["", 1], BOOL: [false, true], STR: ["10", 20] },
  }));
  const cleaned = loadForcePositions("2d", "g_corrupt", store);
  assert.deepEqual(cleaned.get("OK"), { x: 10, y: 20 });
  assert.equal(cleaned.has("FAR"), false);
  assert.equal(cleaned.has("NAN"), false);
  assert.equal(cleaned.has("EMPTY"), false);
  assert.equal(cleaned.has("BOOL"), false);
  assert.equal(cleaned.has("STR"), false);

  // 3D corrupt coordinates (including null z from JSON-stringified NaN) and saveForcePositions strict type check.
  store.setItem(forceLayoutKey("3d", "g_corrupt3d"), JSON.stringify({
    v: 1, t: 1, p: { OK3: [1, 2, 3], BADZ: [1, 2, null], BADX: [null, 2, 3] },
  }));
  const cleaned3d = loadForcePositions("3d", "g_corrupt3d", store);
  assert.deepEqual(cleaned3d.get("OK3"), { x: 1, y: 2, z: 3 });
  assert.equal(cleaned3d.has("BADZ"), false);
  assert.equal(cleaned3d.has("BADX"), false);

  assert.equal(saveForcePositions("2d", "g_nullsave", [
    ["GOOD", { x: 5, y: 6 }],
    ["NULLX", { x: null, y: 1 }],
    ["STRY", { x: 1, y: "" }],
    ["BOOLX", { x: false, y: 1 }],
  ], store), true);
  const savedStrict = loadForcePositions("2d", "g_nullsave", store);
  assert.deepEqual(savedStrict.get("GOOD"), { x: 5, y: 6 });
  assert.equal(savedStrict.has("NULLX"), false);
  assert.equal(savedStrict.has("STRY"), false);
  assert.equal(savedStrict.has("BOOLX"), false);
});
