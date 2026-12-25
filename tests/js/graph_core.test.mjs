// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import vm from "node:vm";
import { readFile } from "node:fs/promises";
import { loadGraphCore } from "./load_graph_core.mjs";
import { existsSync } from "node:fs";
// These cases compare against the frozen Python server's sources; trees
// without ark_studio/python (the public export) skip them.
const noPython = !existsSync(new URL("../../ark_studio/python/arkstudio/", import.meta.url))
  && "the Python reference sources are not in this tree";

test("shared entry/map integrator preserves the pre-extraction trajectory", async () => {
  const { stepForce, GRAPH_DEFAULTS } = (await loadGraphCore(vm.createContext({}))).namespace;
  const nodes = [{ id: 1, x: 0, y: 0, vx: 0, vy: 0 }, { id: 2, x: 0, y: 0, vx: 5, vy: -2 },
    { id: 3, x: 130, y: -90, vx: -30, vy: 100 }];
  const edges = [{ source: 1, target: 2, relation: "part_of" }, { source: 2, target: 3, relation: "supports" },
    { source: 8, target: 1, relation: "part_of" }];
  const byId = new Map(nodes.map((node) => [node.id, node]));
  for (let i = 0; i < 30; i++) stepForce(nodes, edges, byId, { ...GRAPH_DEFAULTS, distance: 36 }, new Set(["part_of"]), nodes[2]);
  // Golden positions from 8842cde's GraphView._physics: coincident pair, hidden spring, dragged node.
  const expected = [[16.17140722885055, -18.79038971520185, -0.006741063846699918, -0.11459886920753211],
    [-25.267480316330538, 25.402376818096382, -0.3073743180116533, 0.3063478443921687], [130, -90, 0, 0]];
  nodes.forEach((node, i) => ["x", "y", "vx", "vy"].forEach((key, j) => assert.ok(Math.abs(node[key] - expected[i][j]) < 1e-10)));
});

test("focus neighborhoods retain direct visible neighbors without transitive expansion", async () => {
  const { focusNeighborhood } = (await loadGraphCore(vm.createContext({}))).namespace;
  const edges = [
    { source: 1, target: 2, relation: "part_of" },
    { source: 2, target: 3, relation: "part_of" },
    { source: 1, target: 4, relation: "supports" },
    { source: 5, target: 1, relation: "part_of" },
    { source: 1, target: 1, relation: "part_of" },
  ];
  assert.equal(focusNeighborhood(edges, new Set(), new Set(["part_of"])), null);
  const seeds = new Set([1]);
  assert.deepEqual([...focusNeighborhood(edges, seeds, new Set(["part_of"]))].sort(), [1, 2, 5]);
  assert.deepEqual([...seeds], [1]);
  assert.deepEqual([...focusNeighborhood(edges, new Set([1, 3]), new Set(["supports"]))].sort(), [1, 3, 4]);
  assert.deepEqual([...focusNeighborhood(edges, new Set([99]), new Set())], [99]);
});

test("focus rendering inspects edges once even when every node is selected", async () => {
  const { focusNeighborhood } = (await loadGraphCore(vm.createContext({}))).namespace;
  const seeds = new Set(Array.from({ length: 10000 }, (_, i) => i));
  let reads = 0;
  const edges = Array.from(seeds, source => ({ source, target: (source + 1) % seeds.size,
    get relation() { reads++; return "part_of"; } }));
  assert.equal(focusNeighborhood(edges, seeds, new Set(["part_of"])).size, seeds.size);
  assert.equal(reads, edges.length);
});

test("only symmetric relations from tags.py are drawn without an arrow", { skip: noPython }, async () => {
  const { relationIsDirected, UNDIRECTED_RELATIONS } = (await loadGraphCore(vm.createContext({}))).namespace;
  const tags = await readFile(new URL("../../ark_studio/python/arkstudio/tags.py", import.meta.url), "utf8");
  const rows = [...tags.matchAll(/\("([a-z_]+)", \{"label": "([^"]+)", "reverse": "([^"]+)"\}\)/g)];
  assert.ok(rows.length >= 17);
  const symmetric = rows.filter(([, , label, reverse]) => label === reverse).map(([, id]) => id).sort();
  assert.deepEqual([...UNDIRECTED_RELATIONS].sort(), symmetric);
  for (const [, id] of rows) assert.equal(relationIsDirected(id), !symmetric.includes(id), id);
});

test("arrowheads scale with stroke and zoom inside a legible band", async () => {
  const { arrowSize, addArrowhead } = (await loadGraphCore(vm.createContext({}))).namespace;
  assert.ok(arrowSize(2.6, 1) > arrowSize(1, 1));
  assert.ok(arrowSize(1, 1.2) > arrowSize(1, 1));
  assert.equal(arrowSize(1, 0.05), 6);
  assert.equal(arrowSize(3, 40), 14);
  const calls = [];
  const path = { moveTo: (x, y) => calls.push([x, y]), lineTo: (x, y) => calls.push([x, y]), closePath() {} };
  addArrowhead(path, 100, 50, 1, 0, 10);
  assert.deepEqual(calls[0], [100, 50]);
  assert.ok(calls.slice(1).every(([x]) => x === 90), "base sits behind the tip");
  assert.ok(Math.abs(calls[1][1] - calls[2][1] - 9.6) < 1e-9);
});

test("the Force simulation stops once motion stays under the threshold, or at the safety cap", async () => {
  const { forceSettleStep, FORCE_SETTLE } = (await loadGraphCore(vm.createContext({}))).namespace;
  const run = (motions, zoom = 1, alpha = 0.5, held = false) => {
    const state = {};
    const verdicts = motions.map((m) => forceSettleStep(state, m, zoom, alpha, held));
    return { verdicts, state };
  };
  const still = { mean: 0.05, max: 0.3 };
  const moving = { mean: 0.5, max: 2 };
  // Settles only after FORCE_SETTLE.ticks consecutive quiet ticks.
  let r = run(Array(FORCE_SETTLE.ticks - 1).fill(still));
  assert.ok(r.verdicts.every((v) => v === "run"), "19 quiet ticks are not enough");
  r = run(Array(FORCE_SETTLE.ticks).fill(still));
  assert.equal(r.verdicts.at(-1), "settled");
  // A single moving tick (mean or max) resets the count.
  r = run([...Array(15).fill(still), moving, ...Array(15).fill(still)]);
  assert.ok(r.verdicts.every((v) => v === "run"));
  r = run([...Array(15).fill(still), { mean: 0.01, max: 0.8 }, ...Array(FORCE_SETTLE.ticks).fill(still)]);
  assert.equal(r.verdicts.indexOf("settled"), 15 + FORCE_SETTLE.ticks, "one node above max resets too");
  // Screen pixels: the same world motion is still at zoom 0.1, moving at zoom 4.
  assert.equal(run(Array(FORCE_SETTLE.ticks).fill({ mean: 0.5, max: 3 }), 0.1).verdicts.at(-1), "settled");
  assert.equal(run(Array(FORCE_SETTLE.ticks).fill(still), 4).verdicts.at(-1), "run");
  // A drag never settles.
  assert.equal(run(Array(40).fill(still), 1, 0.5, true).verdicts.at(-1), "run");
  // Safety: an oscillating graph stops at the tick cap or when alpha is spent.
  r = run(Array(FORCE_SETTLE.tickCap).fill(moving));
  assert.equal(r.verdicts.at(-1), "cap");
  assert.equal(r.verdicts.slice(0, -1).includes("cap"), false);
  assert.equal(run([moving], 1, FORCE_SETTLE.alphaFloor / 2).verdicts[0], "cap");
});

test("Home backdrop keeps the best-connected nodes of a large project and their links", async () => {
  const { backdropSample, BACKDROP_NODE_LIMIT } = (await loadGraphCore(vm.createContext({}))).namespace;
  const small = { nodes: [{ id: 1, degree: 0 }, { id: 2, degree: 1 }], edges: [{ source: 1, target: 2 }] };
  const same = backdropSample(small.nodes, small.edges);
  assert.equal(same.nodes, small.nodes);
  assert.equal(same.edges, small.edges);

  const nodes = Array.from({ length: 5000 }, (_, i) => ({ id: i + 1, degree: i % 97 }));
  const edges = Array.from({ length: 8000 }, (_, i) => ({ source: (i % 5000) + 1, target: ((i * 7) % 5000) + 1 }));
  const { nodes: kept, edges: links } = backdropSample(nodes, edges);
  assert.equal(kept.length, BACKDROP_NODE_LIMIT);
  const minKept = Math.min(...kept.map((node) => node.degree));
  assert.ok(nodes.filter((node) => !kept.includes(node)).every((node) => node.degree <= minKept));
  // Server order is kept; only links between kept nodes remain.
  assert.deepEqual(kept.map((node) => node.id), [...kept.map((node) => node.id)].sort((a, b) => a - b));
  const ids = new Set(kept.map((node) => node.id));
  assert.ok(links.length > 0);
  assert.ok(links.every((edge) => ids.has(edge.source) && ids.has(edge.target)));
  // Links already bound to node objects (a GraphView reused the data) count too.
  const bound = edges.map((edge) => ({ source: { id: edge.source }, target: { id: edge.target } }));
  assert.equal(backdropSample(nodes, bound).edges.length, links.length);
});

test("graphDeleteTarget: Delete/Backspace act on the selected link, nodes only with Delete in Edit mode", async () => {
  const { graphDeleteTarget: target } = (await loadGraphCore(vm.createContext({}))).namespace;
  const edge = { id: 7, source: 1, target: 2, relation: "supports" };
  const base = { canDeleteEdge: true, canDeleteNodes: true };
  for (const key of ["Delete", "Backspace"]) {
    for (const mode of ["read", "edit"]) {
      assert.equal(target({ ...base, key, mode, selectedEdge: edge }), "edge", `${key} ${mode}`);
    }
    assert.equal(target({ ...base, key, selectedEdge: edge, typing: true }), null, `${key} while typing`);
    assert.equal(target({ ...base, key, selectedEdge: edge, readOnly: true }), "none", `${key} read-only graph`);
    assert.equal(target({ ...base, key, selectedEdge: edge, canDeleteEdge: false }), "none", `${key} no handler`);
  }
  assert.equal(target({ ...base, key: "Delete", mode: "edit", nodeCount: 2 }), "nodes");
  assert.equal(target({ ...base, key: "Delete", mode: "read", nodeCount: 2 }), "none", "nodes need Edit mode");
  assert.equal(target({ ...base, key: "Backspace", mode: "edit", nodeCount: 2 }), "none", "Backspace never deletes nodes");
  // A selected link wins over stale node state (selecting a link clears the nodes).
  assert.equal(target({ ...base, key: "Delete", mode: "edit", nodeCount: 1, selectedEdge: edge }), "edge");
  assert.equal(target({ ...base, key: "Enter", selectedEdge: edge }), null);
  assert.equal(target(), null);
});

test("slow frames run the force ticks they missed, within a time budget", async () => {
  const { forceTicksForFrame, FORCE_CATCHUP } = (await loadGraphCore(vm.createContext({}))).namespace;
  // 60 fps, the first frame and nonsense intervals: one tick.
  for (const frame of [0, 8, 16.7, 20, NaN, -5]) assert.equal(forceTicksForFrame(frame, 1), 1, String(frame));
  // 30 fps: two ticks; 40-60 ms: three; slower: capped at maxTicks.
  assert.equal(forceTicksForFrame(33, 0.5), 2);
  assert.equal(forceTicksForFrame(44, 0.5), 3);
  assert.equal(forceTicksForFrame(170, 0.5), FORCE_CATCHUP.maxTicks);
  assert.equal(forceTicksForFrame(Infinity, 0.5), 1);
  // Expensive ticks: only what fits in budgetMs (6 ms) is added, however
  // slow the frame (no feedback into slower frames).
  assert.equal(FORCE_CATCHUP.budgetMs, 6);
  assert.equal(forceTicksForFrame(44, 5.4), 2);
  assert.equal(forceTicksForFrame(170, 3), 3);
  assert.equal(forceTicksForFrame(170, 2), 4);
  assert.equal(forceTicksForFrame(250, 7), 1);
  // No tick cost known yet: the missed ticks, capped.
  assert.equal(forceTicksForFrame(50, 0), 3);
});

test("a canvas counts as slow after six slow moving frames in a row, and stays so", async () => {
  const { slowCanvas, SLOW_CANVAS } = (await loadGraphCore(vm.createContext({}))).namespace;
  assert.equal(SLOW_CANVAS.frameMs, 34);
  const state = {};
  for (let i = 0; i < 5; i++) assert.equal(slowCanvas(state, 80), false);
  // A fast frame resets the run; nonsense intervals neither count nor reset.
  assert.equal(slowCanvas(state, 16.7), false);
  for (let i = 0; i < 5; i++) assert.equal(slowCanvas(state, 50), false);
  assert.equal(slowCanvas(state, NaN), false);
  assert.equal(slowCanvas(state, 0), false);
  assert.equal(slowCanvas(state, 50), true);
  assert.equal(slowCanvas(state, 16.7), true);
});

test("thin links keep their ink: one device pixel at a proportionally higher alpha", async () => {
  const { thinLink } = (await loadGraphCore(vm.createContext({}))).namespace;
  // Fast canvases, 1x screens and wider (active) links are unchanged.
  assert.deepEqual({ ...thinLink(1, 0.28, 2, false) }, { width: 1, alpha: 0.28 });
  assert.deepEqual({ ...thinLink(1, 0.28, 1, true) }, { width: 1, alpha: 0.28 });
  assert.deepEqual({ ...thinLink(1, 0.28, 1.2, true) }, { width: 1, alpha: 0.28 });
  assert.deepEqual({ ...thinLink(1.6, 0.85, 2, true) }, { width: 1.6, alpha: 0.85 });
  const thin = thinLink(1, 0.28, 2, true);
  assert.equal(thin.width, 0.5);
  assert.ok(Math.abs(thin.alpha - 0.56) < 1e-9);
  assert.ok(Math.abs(thin.width * thin.alpha - 0.28) < 1e-9);
  assert.equal(thinLink(1, 0.6, 2.5, true).alpha, 1);
});

test("stepForce keeps coordinates finite and clamped within world bounds", async () => {
  const { stepForce, GRAPH_DEFAULTS } = (await loadGraphCore(vm.createContext({}))).namespace;
  const nodes = [
    { id: 1, x: NaN, y: Infinity, vx: NaN, vy: Infinity },
    { id: 2, x: 5e6, y: -5e6, vx: 100, vy: -100 },
  ];
  const byId = new Map(nodes.map((node) => [node.id, node]));
  stepForce(nodes, [{ source: 1, target: 2, relation: "part_of" }], byId, GRAPH_DEFAULTS, new Set(["part_of"]));
  for (const node of nodes) {
    assert.ok(Number.isFinite(node.x) && Number.isFinite(node.y));
    assert.ok(Math.abs(node.x) <= 1e5 && Math.abs(node.y) <= 1e5);
    assert.ok(Number.isFinite(node.vx) && Number.isFinite(node.vy));
  }
});

test("T-0926: syncGraphDegrees and configurable forceNodeBaseRadius / forceNodeRadius", async () => {
  const { syncGraphDegrees, nodeSizeMetricValue, forceNodeBaseRadius, forceNodeRadius } = (await loadGraphCore(vm.createContext({}))).namespace;
  const nodes = [
    { id: "hub", importance: "p0" },
    { id: "mid", importance: "p1" },
    { id: "leaf", importance: "p3" },
  ];
  const edges = [
    { source: "mid", target: "hub" },
    { source: "leaf", target: "hub" },
    { source: "hub", target: "mid" },
  ];
  const stats = syncGraphDegrees(nodes, edges);
  assert.deepEqual([nodes[0].degree, nodes[0].inDegree, nodes[0].outDegree], [3, 2, 1]);
  assert.deepEqual([nodes[1].degree, nodes[1].inDegree, nodes[1].outDegree], [2, 1, 1]);
  assert.deepEqual([nodes[2].degree, nodes[2].inDegree, nodes[2].outDegree], [1, 0, 1]);
  assert.deepEqual([stats.degree, stats.in_degree, stats.out_degree], [3, 2, 1]);

  // Legacy default parity: default opts matches omitting opts.
  const defaults = { nodeSizeMetric: "degree", nodeSizeScale: "sqrt", nodeSizeMin: 7, nodeSizeMax: 28, nodeSizeContrast: 1, sizeStats: stats };
  for (const n of nodes) {
    assert.equal(forceNodeRadius(n, 1, false, defaults), forceNodeRadius(n, 1, false));
    assert.equal(forceNodeRadius(n, 1, true, defaults), forceNodeRadius(n, 1, true));
  }

  // Uniform mode makes every node equal to minR.
  const uniformOpts = { nodeSizeMetric: "uniform", nodeSizeScale: "sqrt", nodeSizeMin: 9, nodeSizeMax: 48, nodeSizeContrast: 1, sizeStats: stats };
  assert.deepEqual(nodes.map((n) => forceNodeBaseRadius(n, uniformOpts)), [9, 9, 9]);

  // Metrics & scales respect ordering and [min, max] bounds.
  for (const metric of ["degree", "in_degree", "importance"]) {
    assert.ok(nodeSizeMetricValue(nodes[0], metric) > nodeSizeMetricValue(nodes[2], metric), metric);
    for (const scale of ["sqrt", "linear", "log", "power"]) {
      const opts = { nodeSizeMetric: metric, nodeSizeScale: scale, nodeSizeMin: 4, nodeSizeMax: 56, nodeSizeContrast: 1.4, sizeStats: stats };
      const rHub = forceNodeBaseRadius(nodes[0], opts);
      const rLeaf = forceNodeBaseRadius(nodes[2], opts);
      assert.ok(rHub >= 4 && rHub <= 56 && rLeaf >= 4 && rLeaf <= 56, `${metric}/${scale} in bounds`);
      assert.ok(rHub > rLeaf, `${metric}/${scale}: hub (${rHub}) > leaf (${rLeaf})`);
    }
  }

  // High-contrast hubs preset separates a 40-edge hub from a 1-edge leaf more strongly than default.
  const bigHub = { id: "big", degree: 40, inDegree: 30, outDegree: 10, importance: "p0" };
  const smallLeaf = { id: "small", degree: 1, inDegree: 0, outDegree: 1, importance: "p3" };
  const bigStats = { degree: 40, in_degree: 30, out_degree: 10, importance: 16, uniform: 1 };
  const defaultSpan = forceNodeRadius(bigHub, 1, false, { ...defaults, sizeStats: bigStats })
    - forceNodeRadius(smallLeaf, 1, false, { ...defaults, sizeStats: bigStats });
  const hubsOpts = { nodeSizeMetric: "degree", nodeSizeScale: "linear", nodeSizeMin: 4, nodeSizeMax: 56, nodeSizeContrast: 1.35, sizeStats: bigStats };
  const hubsSpan = forceNodeRadius(bigHub, 1, false, hubsOpts) - forceNodeRadius(smallLeaf, 1, false, hubsOpts);
  assert.ok(hubsSpan > defaultSpan * 2, `hubs span (${hubsSpan}) should exceed 2x default (${defaultSpan})`);
});

test("T-0960: 2D high-contrast hub with 36 small neighbors settles with zero overlap and clean decay", async () => {
  const {
    stepForce, forceSettleStep, syncGraphDegrees, nodeCollisionRadius,
    GRAPH_DEFAULTS, FORCE_SETTLE, FORCE_COLLISION_DEFAULTS,
  } = (await loadGraphCore(vm.createContext({}))).namespace;
  const nodes = [{ id: "hub", x: 0, y: 0, vx: 0, vy: 0 }];
  const edges = [];
  for (let i = 0; i < 36; i++) {
    const a = i * 2.399963;
    nodes.push({ id: `leaf-${i}`, x: Math.cos(a) * 6, y: Math.sin(a) * 6, vx: 0, vy: 0 });
    edges.push({ source: "hub", target: `leaf-${i}`, relation: "part_of" });
  }
  const stats = syncGraphDegrees(nodes, edges);
  const sizeOpts = {
    nodeSizeMetric: "degree", nodeSizeScale: "linear", nodeSizeMin: 4, nodeSizeMax: 56, nodeSizeContrast: 1.35, sizeStats: stats,
  };
  const rHub = nodeCollisionRadius(nodes[0], sizeOpts);
  const rLeaf = nodeCollisionRadius(nodes[1], sizeOpts);
  assert.equal(rHub, 56 + FORCE_COLLISION_DEFAULTS.pad);
  assert.ok(rHub > rLeaf * 4, `hub collision radius (${rHub}) >> leaf (${rLeaf})`);

  const byId = new Map(nodes.map((n) => [n.id, n]));
  const settle = { ticks: 0, quiet: 0 };
  let alpha = 1, verdict = "run", firstKE = 0, lastKE = 0, lastMotion = { mean: 0, max: 0 };
  const tailMax = [];
  for (let tick = 0; tick < 400 && verdict === "run"; tick++) {
    const cool = alpha < FORCE_SETTLE.coolFrom ? alpha / FORCE_SETTLE.coolFrom : 1;
    lastMotion = stepForce(nodes, edges, byId, GRAPH_DEFAULTS, null, null, undefined, 1, { cool, sizeOpts });
    alpha *= 0.985;
    verdict = forceSettleStep(settle, lastMotion, 1, alpha, false);
    const ke = nodes.reduce((sum, n) => sum + 0.5 * (n.vx * n.vx + n.vy * n.vy), 0);
    if (tick === 0) firstKE = ke;
    lastKE = ke;
    tailMax.push(lastMotion.max);
    if (tailMax.length > 20) tailMax.shift();
  }
  assert.equal(verdict, "settled", `should settle cleanly (ticks=${settle.ticks}, lastMax=${lastMotion.max})`);
  assert.ok(lastKE < firstKE * 1e-3, `kinetic energy decayed (${firstKE.toFixed(2)} -> ${lastKE.toFixed(4)})`);
  assert.ok(tailMax.every((m) => m < FORCE_SETTLE.max), `zero jitter in final 20 ticks: max=${Math.max(...tailMax)}`);
  // Inverse-mass weighting keeps the heavy hub stable near its starting point.
  assert.ok(Math.hypot(nodes[0].x, nodes[0].y) < 10, `hub stayed stable (${Math.hypot(nodes[0].x, nodes[0].y).toFixed(2)}px)`);

  // Every pairwise center distance must satisfy d >= r_i + r_j (zero overlap).
  const radii = nodes.map((n) => nodeCollisionRadius(n, sizeOpts));
  for (let i = 0; i < nodes.length; i++) {
    for (let j = i + 1; j < nodes.length; j++) {
      const d = Math.hypot(nodes[i].x - nodes[j].x, nodes[i].y - nodes[j].y);
      assert.ok(d >= radii[i] + radii[j] - 1e-6, `pair (${nodes[i].id},${nodes[j].id}) d=${d.toFixed(4)} < ${radii[i] + radii[j]}`);
    }
  }
});

test("T-0960: collision respects pinned/dragged nodes, exact d===0 determinism, and surface-aware link distance", async () => {
  const {
    stepForce, applyExactCollision, nodeCollisionRadius, GRAPH_DEFAULTS,
  } = (await loadGraphCore(vm.createContext({}))).namespace;
  const sizeOpts = {
    nodeSizeMetric: "degree", nodeSizeScale: "linear", nodeSizeMin: 4, nodeSizeMax: 56, nodeSizeContrast: 1.35,
    sizeStats: { degree: 40, in_degree: 40, out_degree: 40, importance: 16, uniform: 1 },
  };
  // Pinned/dragged hub stays fixed while overlapping small leaf glides outside.
  const pinnedHub = { id: "hub", degree: 40, x: 10, y: -20, vx: 0, vy: 0, fixed: true };
  const leaf = { id: "leaf", degree: 1, x: 10, y: -20, vx: 0, vy: 0 }; // exact d === 0
  const rSum = nodeCollisionRadius(pinnedHub, sizeOpts) + nodeCollisionRadius(leaf, sizeOpts);
  applyExactCollision([pinnedHub, leaf], { sizeOpts });
  assert.deepEqual([pinnedHub.x, pinnedHub.y], [10, -20], "pinned hub must not move");
  assert.ok(Number.isFinite(leaf.x) && Number.isFinite(leaf.y), "d===0 produces finite coordinates");
  assert.ok(Math.hypot(leaf.x - pinnedHub.x, leaf.y - pinnedHub.y) >= rSum - 1e-6, "leaf separated cleanly outside hub");

  // Determinism on exact d === 0 pile.
  const runPile = () => {
    const pile = Array.from({ length: 12 }, (_, i) => ({ id: i, degree: i === 0 ? 40 : 1, x: 0, y: 0, vx: 0, vy: 0 }));
    for (let k = 0; k < 10; k++) applyExactCollision(pile, { sizeOpts });
    return pile.map((n) => [n.x, n.y]);
  };
  const a = runPile(), b = runPile();
  assert.deepEqual(a, b, "coincident separation must be deterministic");
  assert.ok(a.every(([x, y]) => Number.isFinite(x) && Number.isFinite(y)));

  // Surface-to-surface link resting distance: even with distance=0 and repulsion=0,
  // a linked hub-leaf pair settles outside r_hub + r_leaf with zero spring-vs-collision fighting.
  const hub2 = { id: "h", degree: 40, x: 0, y: 0, vx: 0, vy: 0, fixed: true };
  const leaf2 = { id: "l", degree: 1, x: 25, y: 0, vx: 0, vy: 0 };
  const byId = new Map([[hub2.id, hub2], [leaf2.id, leaf2]]);
  const edges = [{ source: "h", target: "l", relation: "part_of" }];
  const cfg = { ...GRAPH_DEFAULTS, repulsion: 0, distance: 0, gravity: 0, damping: 0.3 };
  let motion;
  for (let t = 0; t < 120; t++) motion = stepForce([hub2, leaf2], edges, byId, cfg, null, null, undefined, 1, { sizeOpts });
  const finalD = Math.hypot(leaf2.x - hub2.x, leaf2.y - hub2.y);
  assert.ok(finalD >= rSum, `surface-aware link settles outside collision shell (${finalD.toFixed(2)} >= ${rSum})`);
  assert.ok(motion.max < 1e-3, `zero spring-vs-collision oscillation (max=${motion.max})`);
});

test("T-0960: draw order renders large hubs before small nodes and selected/hovered on top; hit-test reverses order", async () => {
  const { orderForceNodesForDraw, hitTestForceNodes } = (await loadGraphCore(vm.createContext({}))).namespace;
  const hub = { id: "hub", degree: 40, x: 0, y: 0 };
  const mid = { id: "mid", degree: 10, x: 5, y: 0 };
  const smallA = { id: "smallA", degree: 1, x: 8, y: 0 };
  const smallB = { id: "smallB", degree: 1, x: 8, y: 0 };
  const sizeOpts = {
    nodeSizeMetric: "degree", nodeSizeScale: "linear", nodeSizeMin: 4, nodeSizeMax: 56, nodeSizeContrast: 1.35,
    sizeStats: { degree: 40, in_degree: 40, out_degree: 40, importance: 16, uniform: 1 },
  };
  const nodes = [smallA, hub, smallB, mid];

  // Normal state: largest radius drawn first, smallest last (ties preserve original array order).
  const normal = orderForceNodesForDraw(nodes, { sizeOpts });
  assert.deepEqual(Array.from(normal, (n) => n.id), ["hub", "mid", "smallA", "smallB"]);

  // Selected and hovered nodes promoted to the top (hovered above primary selected above multi-selected).
  const layered = orderForceNodesForDraw(nodes, {
    sizeOpts, selectedIds: new Set(["hub", "mid"]), selectedId: "mid", hoverId: "hub",
  });
  assert.deepEqual(Array.from(layered, (n) => n.id), ["smallA", "smallB", "mid", "hub"]);

  const selectedOnly = orderForceNodesForDraw(nodes, {
    sizeOpts, selectedIds: new Set(["hub", "mid"]), selectedId: "hub",
  });
  assert.deepEqual(Array.from(selectedOnly, (n) => n.id), ["smallA", "smallB", "mid", "hub"]);

  // Hit-testing at the overlap center picks topmost/smallest node over the large hub.
  const tr = { x: 100, y: 100, z: 1 };
  assert.equal(hitTestForceNodes(nodes, 108, 100, tr, { sizeOpts })?.id, "smallB");
  assert.equal(hitTestForceNodes([smallA, hub], 108, 100, tr, { sizeOpts })?.id, "smallA");
  // Clicking only inside the giant hub's outer perimeter (outside smallA) still hits the hub (> 28px!).
  assert.equal(hitTestForceNodes([smallA, hub], 145, 100, tr, { sizeOpts })?.id, "hub");
  // Hovering/selecting a node prioritizes it at the top of hit-testing (exact reverse draw order).
  assert.equal(hitTestForceNodes(nodes, 108, 100, tr, { sizeOpts, selectedIds: new Set(["mid"]), selectedId: "mid" })?.id, "mid");
  assert.equal(hitTestForceNodes(nodes, 108, 100, tr, { sizeOpts, selectedIds: new Set(["mid"]), selectedId: "mid", hoverId: "hub" })?.id, "hub");
  assert.equal(hitTestForceNodes(nodes, 500, 500, tr, { sizeOpts }), null);
});
