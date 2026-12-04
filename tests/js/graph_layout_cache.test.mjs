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
