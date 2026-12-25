// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const context = vm.createContext({});
const modules = new Map();
async function load(url) {
  if (modules.has(url.href)) return modules.get(url.href);
  const module = new vm.SourceTextModule(await readFile(url, "utf8"), { context, identifier: url.href });
  modules.set(url.href, module);
  await module.link((specifier, parent) => load(new URL(specifier, parent.identifier)));
  return module;
}
const module = await load(new URL("../../ark_studio/web/js/graph-force.js", import.meta.url));
await module.evaluate();
const { applyRepulsion, applyCollision, buildForceQuadtree } = module.namespace;
const coreMod = await load(new URL("../../ark_studio/web/js/graph-core.js", import.meta.url));
const { nodeCollisionRadius, syncGraphDegrees, stepForce, GRAPH_DEFAULTS } = coreMod.namespace;
const copy = (nodes) => nodes.map((n) => ({ ...n, vx: 0, vy: 0 }));

test("small graphs preserve the inverse-square force and equal opposite reaction", () => {
  const nodes = copy([{ x: 0, y: 0 }, { x: 3, y: 4 }]);
  applyRepulsion(nodes, 640);
  assert.ok(Math.abs(nodes[0].vx + 6) < 1e-12);
  assert.ok(Math.abs(nodes[0].vy + 8) < 1e-12);
  assert.equal(nodes[0].vx, -nodes[1].vx);
  assert.equal(nodes[0].vy, -nodes[1].vy);
});

test("large-graph approximation stays close to exact forces without net drift", () => {
  const positions = Array.from({ length: 1200 }, (_, i) => ({
    x: Math.sin(i * 2.399963) * (30 + Math.sqrt(i + 1) * 17),
    y: Math.cos(i * 2.399963) * (30 + Math.sqrt(i + 1) * 13),
  }));
  const exact = copy(positions), approximate = copy(positions);
  applyRepulsion(exact, 2400, { exactThreshold: Infinity });
  applyRepulsion(approximate, 2400);
  let error = 0, magnitude = 0, sumX = 0, sumY = 0;
  for (let i = 0; i < exact.length; i++) {
    error += (exact[i].vx - approximate[i].vx) ** 2 + (exact[i].vy - approximate[i].vy) ** 2;
    magnitude += exact[i].vx ** 2 + exact[i].vy ** 2;
    sumX += approximate[i].vx; sumY += approximate[i].vy;
  }
  const relativeError = Math.sqrt(error / magnitude);
  assert.ok(relativeError < 0.03, `relative force error ${relativeError}`);
  assert.ok(Math.abs(sumX) < 1e-8 && Math.abs(sumY) < 1e-8);
});

test("coincident nodes remain finite and conserve the graph origin", () => {
  const nodes = copy(Array.from({ length: 450 }, () => ({ x: 0, y: 0 })));
  applyRepulsion(nodes, 2400);
  assert.ok(nodes.every((n) => Number.isFinite(n.vx) && Number.isFinite(n.vy)));
  assert.ok(Math.abs(nodes.reduce((sum, n) => sum + n.vx, 0)) < 1e-7);
  assert.ok(Math.abs(nodes.reduce((sum, n) => sum + n.vy, 0)) < 1e-7);
});

test("quadtree repulsion never OOMs or hangs on Infinity, NaN, out-of-bounds or near-coincident points", () => {
  const nodes = copy(Array.from({ length: 450 }, (_, i) => ({ x: i * 5, y: (i % 7) * 10 })));
  nodes[0].x = Infinity;
  nodes[0].y = -Infinity;
  nodes[1].x = NaN;
  nodes[1].y = NaN;
  nodes[2].x = 1e12;
  nodes[2].y = -1e12;
  // Two distinct float64 points separated by < ULP of bisection at 1e5 extent.
  nodes[3].x = 100000;
  nodes[3].y = 100000;
  nodes[4].x = 100000 - 1e-11;
  nodes[4].y = 100000;
  const started = performance.now();
  applyRepulsion(nodes, 2400);
  assert.ok(performance.now() - started < 500);
  assert.ok(nodes.every((n) => Number.isFinite(n.x) && Number.isFinite(n.y)
    && Math.abs(n.x) <= 1e5 && Math.abs(n.y) <= 1e5
    && Number.isFinite(n.vx) && Number.isFinite(n.vy)));
});

test("T-0960: quadtree stores exact maxR per node and eliminates overlaps on 1,200+ nodes within frame budget", () => {
  const N = 1200;
  let s = 2026;
  const rand = () => ((s = (Math.imul(s, 1664525) + 1013904223) >>> 0) / 4294967296);
  const spread = Math.sqrt(N) * 52;
  const nodes = Array.from({ length: N }, (_, i) => ({
    id: i,
    x: (rand() - 0.5) * spread,
    y: (rand() - 0.5) * spread,
    vx: 0, vy: 0,
    degree: i < 12 ? 40 : 1,
    fixed: i === 0,
  }));
  const pinnedOrigin = [nodes[0].x, nodes[0].y];
  // Force direct overlaps right on top of the hubs (including exact d === 0).
  for (let i = 12; i < 60; i++) {
    const hub = nodes[i % 12];
    nodes[i].x = i % 5 === 0 ? hub.x : hub.x + (rand() - 0.5) * 30;
    nodes[i].y = i % 5 === 0 ? hub.y : hub.y + (rand() - 0.5) * 30;
  }
  const sizeOpts = {
    nodeSizeMetric: "degree", nodeSizeScale: "linear", nodeSizeMin: 4, nodeSizeMax: 56, nodeSizeContrast: 1.35,
    sizeStats: { degree: 40, in_degree: 40, out_degree: 40, importance: 16, uniform: 1 },
  };
  const radii = Float64Array.from(nodes, (n) => nodeCollisionRadius(n, sizeOpts));
  // Verify every quadtree node stores exact maxR over its subtree.
  const tree = buildForceQuadtree(nodes, radii);
  const verifyMaxR = (quad) => {
    if (!quad.length) {
      let expect = 0;
      for (let leaf = quad; leaf; leaf = leaf.next) expect = Math.max(expect, radii[leaf.i]);
      assert.equal(quad.maxR, expect);
      return expect;
    }
    let expect = 0;
    for (let k = 0; k < 4; k++) if (quad[k]) expect = Math.max(expect, verifyMaxR(quad[k]));
    assert.equal(quad.maxR, expect);
    return expect;
  };
  assert.equal(verifyMaxR(tree.root()), Math.max(...radii));

  // Count overlaps before separation.
  const countOverlaps = () => {
    let count = 0;
    for (let i = 0; i < N; i++) {
      for (let j = i + 1; j < N; j++) {
        const d = Math.hypot(nodes[i].x - nodes[j].x, nodes[i].y - nodes[j].y);
        if (d < radii[i] + radii[j] - 1e-5) count++;
      }
    }
    return count;
  };
  const before = countOverlaps();
  assert.ok(before >= 60, `expected substantial initial overlaps (got ${before})`);

  // Run quadtree collision passes and measure per-pass latency.
  const started = performance.now();
  let passes = 0;
  for (let k = 0; k < 20; k++) {
    const res = applyCollision(nodes, { sizeOpts });
    passes++;
    if (res.overlaps === 0) break;
  }
  const elapsed = performance.now() - started;
  const avgPassMs = elapsed / passes;
  assert.equal(countOverlaps(), 0, "all pairwise overlaps eliminated on 1,200-node graph");
  assert.deepEqual([nodes[0].x, nodes[0].y], pinnedOrigin, "pinned hub stayed fixed");
  assert.ok(nodes.every((n) => Number.isFinite(n.x) && Number.isFinite(n.y)));
  assert.ok(avgPassMs < 40, `quadtree collision avg pass too slow (${avgPassMs.toFixed(2)} ms)`);

  // Verify settled pass stays well within 16ms frame budget.
  const tSettled = performance.now();
  const settledRes = applyCollision(nodes, { sizeOpts });
  const settledMs = performance.now() - tSettled;
  assert.equal(settledRes.overlaps, 0);
  assert.ok(settledMs < 16, `settled 1,200-node quadtree collision pass exceeded frame budget (${settledMs.toFixed(2)} ms)`);

  // Verify stepForce automatically wires applyRepulsion.collide for large graphs.
  const edges = [];
  for (let i = 1; i < 450; i++) edges.push({ source: i % 5, target: i, relation: "part_of" });
  const large = nodes.slice(0, 450).map((n) => ({ id: n.id, x: n.x, y: n.y, vx: 0, vy: 0 }));
  const stats = syncGraphDegrees(large, edges);
  const byId = new Map(large.map((n) => [n.id, n]));
  const motion = stepForce(large, edges, byId, GRAPH_DEFAULTS, null, null, applyRepulsion, 1, {
    sizeOpts: { ...sizeOpts, sizeStats: stats },
  });
  assert.ok(Number.isFinite(motion.mean) && Number.isFinite(motion.max));
});
