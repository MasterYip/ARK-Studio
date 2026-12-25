// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { drawStatusIcon } from "./icons.js";
import { displayColor, darkSoftActive } from "./dark-soft.js";

// The Force and Mind renderers take the dark-mode colour transform from here.
export { displayColor, darkSoftActive };

// Public, data-free primitives shared by the Force map and entry background.
export const TYPE_COLORS = {
  idea: "#f59e0b", question: "#38bdf8", claim: "#a78bfa", evidence: "#34d399",
  story: "#fb7185", related_work: "#2dd4bf", topic: "#6366f1", method: "#fb923c", experiment: "#c084fc",
  run: "#94a3b8", task: "#60a5fa", milestone: "#818cf8", artifact: "#22d3ee",
  resource: "#4ade80", agent: "#facc15", host: "#a3a3a3", production: "#e879f9",
  outreach: "#f87171", decision: "#fcd34d", source: "#7dd3fc", note: "#cbd5e1",
};
// Softened in dark mode when the setting is on (dark-soft.js).
export function typeColor(type) { return displayColor(TYPE_COLORS[type] || "#94a3b8"); }

export const GRAPH_DEFAULTS = {
  repulsion: 3286.0639999999985,
  distance: 0,
  gravity: 0.011506123058542407,
  damping: 0.3,
};

export function focusNeighborhood(edges, seeds, visibleRelations) {
  if (!seeds.size) return null;
  const neighbors = new Set(seeds);
  for (const edge of edges) {
    if (!visibleRelations.has(edge.relation)) continue;
    if (seeds.has(edge.source)) neighbors.add(edge.target);
    if (seeds.has(edge.target)) neighbors.add(edge.source);
  }
  return neighbors;
}

export function applyExactRepulsion(nodes, strength) {
  for (let i = 0; i < nodes.length; i++) for (let j = i + 1; j < nodes.length; j++) {
    const a = nodes[i], b = nodes[j];
    let dx = a.x - b.x, dy = a.y - b.y, d2 = dx * dx + dy * dy;
    if (d2 < 0.000001) {
      const angle = (i * 31 + j) * 2.399963;
      dx = -Math.cos(angle); dy = -Math.sin(angle); d2 = 1;
    }
    const factor = strength / (Math.max(64, d2) * Math.sqrt(d2));
    const x = dx * factor, y = dy * factor;
    a.vx += x; a.vy += y; b.vx -= x; b.vy -= y;
  }
}

// Optional "cluster by type" forces (graph setting `cluster`).  Off by
// default; when on, two terms are added on top of the usual forces, O(n + k²)
// per tick for k groups (no pairwise node term):
//   same group:   F_i = a · w(n_g) · (C_g − x_i)       a = attract · ATTRACT
//   other groups: every member of g gets the same push
//                 P_g = Σ_h b · n_h · (C_g − C_h) / |C_g − C_h| / (|C_g − C_h|² + s_g² + s_h²)
//                                                      b = repel · REPEL · repulsion
// C_g is the centroid and n_g the size of a group, w(n) = min(1, (n − 1) / 3)
// so tiny groups pull gently, s_g ≈ the radius of group g (softening).  The
// push moves whole groups apart instead of scattering their members.  Each
// group's push is capped, the net force and torque are removed (no drift,
// no spin), and `ramp` (0..1) fades the terms in when the mode turns on.
// Links within a group get a little stronger, across groups weaker.
export const CLUSTER_TUNING = Object.freeze({
  attract: 0.06, repel: 1.5, soft: 40, softPerNode: 8, cap: 3, linkSame: 0.2, linkCross: 0.5,
});
export const CLUSTER_GROUPINGS = ["type", "status", "tag"];

/** The group a node belongs to for `by` ("type", "status", "tag"); null: none. */
export function clusterKey(node, by = "type") {
  if (by === "tag") {
    const tags = Array.isArray(node.tags) ? node.tags : [];
    const first = tags.find((tag) => typeof tag === "string" && tag);
    return first || null;
  }
  const value = by === "status" ? node.status : node.type;
  return value === undefined || value === null || value === "" ? null : String(value);
}

/**
 * Centroids of the node groups: `{ gid, cx, cy, count, k }`, where gid[i]
 * is node i's group index (−1: no group) and k the number of groups.
 */
export function clusterCentroids(nodes, by = "type") {
  const n = nodes.length;
  const gid = new Int32Array(n);
  const index = new Map();
  const sx = [], sy = [], count = [];
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    const key = clusterKey(node, by);
    if (key === null) { gid[i] = -1; continue; }
    let g = index.get(key);
    if (g === undefined) { g = sx.length; index.set(key, g); sx.push(0); sy.push(0); count.push(0); }
    gid[i] = g; sx[g] += node.x; sy[g] += node.y; count[g]++;
  }
  const k = count.length;
  const cx = new Float64Array(k), cy = new Float64Array(k);
  for (let g = 0; g < k; g++) { cx[g] = sx[g] / count[g]; cy[g] = sy[g] / count[g]; }
  return { gid, cx, cy, count, k, keys: [...index.keys()] };
}

const unit01 = (value, fallback) => {
  const n = Number(value);
  return Number.isFinite(n) ? Math.max(0, Math.min(1, n)) : fallback;
};

/** Add the clustering terms to node velocities; returns the centroids (or null). */
export function applyClusterForces(nodes, cfg, ramp = 1, tuning = CLUSTER_TUNING) {
  const n = nodes.length;
  if (n < 2 || !(ramp > 0)) return null;
  const groups = clusterCentroids(nodes, cfg.cluster_by || "type");
  const { gid, cx, cy, count, k } = groups;
  if (!k) return groups;
  const a = unit01(cfg.cluster_attract, 0.5) * tuning.attract * ramp;
  const b = k > 1 ? unit01(cfg.cluster_repel, 0.5) * tuning.repel * (Number(cfg.repulsion) || 0) * ramp : 0;
  const soft2 = new Float64Array(k);
  for (let g = 0; g < k; g++) {
    const s = tuning.soft + tuning.softPerNode * Math.sqrt(count[g]);
    soft2[g] = s * s;
  }
  // Group-to-group push, applied to every member alike: groups move apart
  // as units instead of each node being shoved off on its own.
  const cap = tuning.cap * ramp, cap2 = cap * cap;
  const gx = new Float64Array(k), gy = new Float64Array(k);
  if (b) for (let g = 0; g < k; g++) for (let h = g + 1; h < k; h++) {
    let dx = cx[g] - cx[h], dy = cy[g] - cy[h];
    let d2 = dx * dx + dy * dy;
    if (d2 < 1e-6) {
      // Coincident centres: a fixed direction per pair keeps it deterministic.
      const angle = (g * 31 + h) * 2.399963;
      dx = Math.cos(angle); dy = Math.sin(angle); d2 = 1;
    }
    const f = b / ((d2 + soft2[g] + soft2[h]) * Math.sqrt(d2));
    gx[g] += dx * f * count[h]; gy[g] += dy * f * count[h];
    gx[h] -= dx * f * count[g]; gy[h] -= dy * f * count[g];
  }
  for (let g = 0; g < k; g++) {
    const m2 = gx[g] * gx[g] + gy[g] * gy[g];
    if (m2 > cap2) { const c = cap / Math.sqrt(m2); gx[g] *= c; gy[g] *= c; }
  }
  const fx = new Float64Array(n), fy = new Float64Array(n);
  let sumX = 0, sumY = 0, grouped = 0;
  for (let i = 0; i < n; i++) {
    const g = gid[i];
    if (g < 0) continue;
    const node = nodes[i];
    const w = Math.min(1, (count[g] - 1) / 3);
    const x = a * w * (cx[g] - node.x) + gx[g], y = a * w * (cy[g] - node.y) + gy[g];
    fx[i] = x; fy[i] = y; sumX += x; sumY += y; grouped++;
  }
  if (!grouped) return groups;
  // Capped pushes are no longer equal and opposite: remove the net force
  // and net torque so the layout neither drifts nor spins.
  const meanX = sumX / grouped, meanY = sumY / grouped;
  let ox = 0, oy = 0;
  for (let i = 0; i < n; i++) if (gid[i] >= 0) { ox += nodes[i].x; oy += nodes[i].y; }
  ox /= grouped; oy /= grouped;
  let torque = 0, inertia = 0;
  for (let i = 0; i < n; i++) {
    if (gid[i] < 0) continue;
    const rx = nodes[i].x - ox, ry = nodes[i].y - oy;
    fx[i] -= meanX; fy[i] -= meanY;
    torque += rx * fy[i] - ry * fx[i];
    inertia += rx * rx + ry * ry;
  }
  const spin = inertia > 1e-9 ? torque / inertia : 0;
  for (let i = 0; i < n; i++) {
    if (gid[i] < 0) continue;
    const rx = nodes[i].x - ox, ry = nodes[i].y - oy;
    nodes[i].vx += fx[i] + spin * ry; nodes[i].vy += fy[i] - spin * rx;
  }
  return groups;
}

export const FORCE_COLLISION_DEFAULTS = Object.freeze({
  pad: 5,
  linkPad: 4,
  strength: 0.85,
  iterations: 4,
  exactThreshold: 400,
});

const MAX_FORCE_COORD = 1e5;
const COLLISION_EPS = 1e-4;

/**
 * Resolve one overlapping pair of 2D discs `(a, b)` in place with inverse-area
 * mass weighting (large hubs stay stable while small neighbors glide outward),
 * deterministic separation for exact `d === 0`, and inelastic normal-velocity
 * cancellation (zero bounce / zero jitter).  Returns max shift applied (0 when clear).
 */
export function resolveCollisionPair(a, b, i, j, rSum, invA, invB, relax = FORCE_COLLISION_DEFAULTS.strength, maxCoord = MAX_FORCE_COORD) {
  const invSum = invA + invB;
  if (!(invSum > 0) || !(rSum > 0)) return 0;
  let dx = b.x - a.x, dy = b.y - a.y;
  let d2 = dx * dx + dy * dy;
  if (d2 >= rSum * rSum) return 0;
  let d, nx, ny;
  if (d2 < 1e-12) {
    const lo = i < j ? i : j, hi = i < j ? j : i;
    const angle = (lo * 31 + hi) * 2.399963;
    const sign = i < j ? 1 : -1;
    nx = Math.cos(angle) * sign; ny = Math.sin(angle) * sign; d = 0;
  } else {
    d = Math.sqrt(d2); nx = dx / d; ny = dy / d;
  }
  const push = (rSum - d + (relax >= 1 ? COLLISION_EPS : 0)) * relax;
  const wA = invA / invSum, wB = invB / invSum;
  const shiftA = push * wA, shiftB = push * wB;
  if (wA > 0) {
    a.x = Math.max(-maxCoord, Math.min(maxCoord, a.x - nx * shiftA));
    a.y = Math.max(-maxCoord, Math.min(maxCoord, a.y - ny * shiftA));
  }
  if (wB > 0) {
    b.x = Math.max(-maxCoord, Math.min(maxCoord, b.x + nx * shiftB));
    b.y = Math.max(-maxCoord, Math.min(maxCoord, b.y + ny * shiftB));
  }
  const avx = Number.isFinite(a.vx) ? a.vx : 0, avy = Number.isFinite(a.vy) ? a.vy : 0;
  const bvx = Number.isFinite(b.vx) ? b.vx : 0, bvy = Number.isFinite(b.vy) ? b.vy : 0;
  const vn = (bvx - avx) * nx + (bvy - avy) * ny;
  if (vn < 0) {
    if (wA > 0) { a.vx = avx + nx * vn * wA; a.vy = avy + ny * vn * wA; }
    if (wB > 0) { b.vx = bvx - nx * vn * wB; b.vy = bvy - ny * vn * wB; }
  }
  return Math.max(shiftA, shiftB);
}

/** Prepare collision radii, fixed mask, and inverse-area mass arrays for `nodes`. */
export function prepareCollisionState(nodes, { radii = null, fixed = null, sizeOpts = null, pad = FORCE_COLLISION_DEFAULTS.pad, dragged = null, held = null } = {}) {
  const n = nodes.length;
  const rArr = radii && radii.length === n ? radii : new Float64Array(n);
  if (rArr !== radii) for (let i = 0; i < n; i++) rArr[i] = nodeCollisionRadius(nodes[i], sizeOpts, pad);
  const fArr = fixed && fixed.length === n ? fixed : new Uint8Array(n);
  if (fArr !== fixed) {
    for (let i = 0; i < n; i++) {
      const node = nodes[i];
      fArr[i] = (node === dragged || node.fixed || (held && (held.has(node.id) || held.has(node)))) ? 1 : 0;
    }
  }
  const invMass = new Float64Array(n);
  for (let i = 0; i < n; i++) {
    const r = Math.max(1, rArr[i]);
    invMass[i] = fArr[i] ? 0 : 1 / r;
  }
  return { radii: rArr, fixed: fArr, invMass };
}

/**
 * Exact O(n^2) deterministic 2D disc collision separation (used for n <= 400).
 * Symmetric Gauss-Seidel passes with early exit resolve multi-ring hub contacts
 * cleanly with zero overlap and zero jitter.
 */
export function applyExactCollision(nodes, opts = {}) {
  const n = nodes.length;
  if (n < 2) return { overlaps: 0, maxShift: 0 };
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    if (!Number.isFinite(node.x)) node.x = Math.cos(i * 2.399963) * (10 + Math.sqrt(i + 1) * 4);
    if (!Number.isFinite(node.y)) node.y = Math.sin(i * 2.399963) * (10 + Math.sqrt(i + 1) * 4);
    if (!Number.isFinite(node.vx)) node.vx = 0;
    if (!Number.isFinite(node.vy)) node.vy = 0;
  }
  const { radii, invMass } = prepareCollisionState(nodes, opts);
  const baseStrength = Number.isFinite(opts.strength) ? Math.max(0.05, Math.min(1, opts.strength)) : FORCE_COLLISION_DEFAULTS.strength;
  const iterations = Math.max(1, Math.min(12, Math.round(opts.iterations ?? FORCE_COLLISION_DEFAULTS.iterations)));
  const finalizeExact = opts.strength === undefined && iterations > 1;
  let totalOverlaps = 0, maxShift = 0;
  for (let iter = 0; iter < iterations; iter++) {
    const relax = finalizeExact && iter >= iterations - 2 ? 1 : baseStrength;
    let iterOverlaps = 0;
    const rev = (iter & 1) === 1;
    for (let step = 0; step < n; step++) {
      const i = rev ? n - 1 - step : step;
      const a = nodes[i], ra = radii[i], invA = invMass[i];
      for (let j = i + 1; j < n; j++) {
        const invB = invMass[j];
        if (!(invA + invB > 0)) continue;
        const shift = resolveCollisionPair(a, nodes[j], i, j, ra + radii[j], invA, invB, relax);
        if (shift > 0) { iterOverlaps++; if (shift > maxShift) maxShift = shift; }
      }
    }
    totalOverlaps += iterOverlaps;
    if (!iterOverlaps) break;
  }
  return { overlaps: totalOverlaps, maxShift };
}

export function stepForce(nodes, edges, byId, cfg, visibleRelations, dragged = null, repel = applyExactRepulsion, clusterRamp = 1, opts = null) {
  const n = nodes.length;
  if (!n) return { mean: 0, max: 0 };
  const collideOpt = opts?.collide;
  const collideEnabled = collideOpt !== false && cfg?.collide !== false && cfg?.collide !== 0;
  const sizeOpts = opts?.sizeOpts || cfg?.sizeOpts || null;
  const pad = Number.isFinite(opts?.pad) ? opts.pad : (Number.isFinite(cfg?.collisionPad) ? cfg.collisionPad : FORCE_COLLISION_DEFAULTS.pad);
  const linkPad = Number.isFinite(opts?.linkPad) ? opts.linkPad : FORCE_COLLISION_DEFAULTS.linkPad;
  const held = opts?.held || null;
  const prevX = new Float64Array(n), prevY = new Float64Array(n);
  const fixed = new Uint8Array(n);
  const radii = collideEnabled ? new Float64Array(n) : null;
  const nodeIndex = collideEnabled ? new Map() : null;
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    prevX[i] = node.x; prevY[i] = node.y;
    fixed[i] = (node === dragged || node.fixed || (held && (held.has(node.id) || held.has(node)))) ? 1 : 0;
    if (collideEnabled) {
      radii[i] = nodeCollisionRadius(node, sizeOpts, pad);
      nodeIndex.set(node, i);
    }
  }
  repel(nodes, cfg.repulsion);
  for (const a of nodes) { a.vx -= a.x * cfg.gravity; a.vy -= a.y * cfg.gravity; }
  // Link strength per group pair (only with clustering on).
  let same = 1, cross = 1, grouped = false;
  if (cfg.cluster && clusterRamp > 0) {
    const groups = applyClusterForces(nodes, cfg, clusterRamp);
    if (groups && groups.k > 1) {
      same = 1 + CLUSTER_TUNING.linkSame * unit01(cfg.cluster_attract, 0.5) * clusterRamp;
      cross = 1 - CLUSTER_TUNING.linkCross * unit01(cfg.cluster_repel, 0.5) * clusterRamp;
      grouped = true;
      for (let i = 0; i < n; i++) nodes[i]._cluster = groups.gid[i];
    }
  }
  const baseDist = Number(cfg.distance) || 0;
  for (const edge of edges) {
    if (visibleRelations && !visibleRelations.has(edge.relation)) continue;
    const a = byId.get(edge.source), b = byId.get(edge.target);
    if (!a || !b) continue;
    const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1;
    let rest = baseDist;
    if (collideEnabled) {
      const ia = nodeIndex.get(a), ib = nodeIndex.get(b);
      const ra = ia !== undefined ? radii[ia] : nodeCollisionRadius(a, sizeOpts, pad);
      const rb = ib !== undefined ? radii[ib] : nodeCollisionRadius(b, sizeOpts, pad);
      const surfaceRest = ra + rb + linkPad;
      if (surfaceRest > rest) rest = surfaceRest;
    }
    let f = (d - rest) * 0.02;
    if (grouped) {
      const ga = a._cluster, gb = b._cluster;
      if (ga >= 0 && gb >= 0) f *= ga === gb ? same : cross;
    }
    a.vx += dx / d * f; a.vy += dy / d * f;
    b.vx -= dx / d * f; b.vy -= dy / d * f;
  }
  const damp = Number.isFinite(cfg.damping) ? 1 - cfg.damping : 0.7;
  const cool = Number.isFinite(opts?.cool) ? Math.max(0, Math.min(1, opts.cool)) : 1;
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    if (fixed[i]) { node.vx = node.vy = 0; continue; }
    const vx = Number.isFinite(node.vx) ? node.vx : 0;
    const vy = Number.isFinite(node.vy) ? node.vy : 0;
    node.vx = Math.max(-30, Math.min(30, vx * damp)) * cool;
    node.vy = Math.max(-30, Math.min(30, vy * damp)) * cool;
    const nx = node.x + node.vx;
    const ny = node.y + node.vy;
    node.x = Number.isFinite(nx) ? Math.max(-MAX_FORCE_COORD, Math.min(MAX_FORCE_COORD, nx)) : Math.cos(i * 2.399963) * 10;
    node.y = Number.isFinite(ny) ? Math.max(-MAX_FORCE_COORD, Math.min(MAX_FORCE_COORD, ny)) : Math.sin(i * 2.399963) * 10;
  }
  if (collideEnabled && n >= 2) {
    const collideFn = typeof collideOpt === "function" ? collideOpt
      : typeof repel?.collide === "function" ? repel.collide
      : applyExactCollision;
    collideFn(nodes, {
      radii, fixed, sizeOpts, pad,
      strength: opts?.collisionStrength ?? cfg?.collideStrength,
      iterations: opts?.collisionIterations ?? cfg?.collideIterations,
      exactThreshold: opts?.exactThreshold,
    });
  }
  let sum = 0, max = 0;
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    if (fixed[i]) continue;
    const dx = node.x - prevX[i], dy = node.y - prevY[i];
    const moved = Number.isFinite(dx) && Number.isFinite(dy) ? Math.hypot(dx, dy) : Math.hypot(node.vx || 0, node.vy || 0);
    sum += moved;
    if (moved > max) max = moved;
  }
  return { mean: sum / n, max };
}

// When the Force simulation stops: once the nodes have settled, i.e. the
// motion per tick in screen pixels stays below `mean` on average and below
// `max` for every node, for `ticks` consecutive ticks.  Below `coolFrom`
// alpha the velocities are cooled with alpha so every graph does settle;
// `tickCap` ticks or alpha under `alphaFloor` stop a graph that never does.
export const FORCE_SETTLE = { mean: 0.1, max: 0.5, ticks: 20, coolFrom: 0.02, alphaFloor: 1e-4, tickCap: 3000 };

/**
 * One tick of the stop rule.  `state` = { ticks, quiet } (mutated);
 * `motion` = { mean, max } displacement this tick in world units; `zoom`
 * screen px per world unit; `held` (a node is being dragged) never settles.
 * Returns "run", "settled" or "cap".
 */
export function forceSettleStep(state, motion, zoom, alpha, held = false, rule = FORCE_SETTLE) {
  state.ticks = (state.ticks || 0) + 1;
  const still = !held && motion.mean * zoom < rule.mean && motion.max * zoom < rule.max;
  state.quiet = still ? (state.quiet || 0) + 1 : 0;
  if (state.quiet >= rule.ticks) return "settled";
  if (!held && (state.ticks >= rule.tickCap || alpha < rule.alphaFloor)) return "cap";
  return "run";
}

// Force ticks for one animation frame.  Settling is counted in ticks, so a
// canvas that takes 40-100 ms per frame (rasterized on the CPU) would take
// 3-6x longer to settle than at 60 fps.  A slow frame runs the ticks it
// missed (at most `maxTicks`), as long as the extra physics stays within
// `budgetMs` (6 ms: a fixed cap, so the extra physics never feeds back into
// ever slower frames); a 60 fps frame runs exactly one.  `frameMs`: time since the
// last frame (0 for the first); `tickMs`: recent cost of one tick.
export const FORCE_CATCHUP = Object.freeze({ frameMs: 1000 / 60, maxTicks: 4, budgetMs: 6 });

export function forceTicksForFrame(frameMs, tickMs, rule = FORCE_CATCHUP) {
  if (!(frameMs > 0) || !Number.isFinite(frameMs)) return 1;
  const missed = Math.min(rule.maxTicks, Math.round(frameMs / rule.frameMs)) - 1;
  if (missed <= 0) return 1;
  const affordable = tickMs > 0 ? Math.floor(rule.budgetMs / tickMs) : missed;
  return 1 + Math.max(0, Math.min(missed, affordable));
}

// A canvas rasterized on the CPU (WebKitGTK without a GPU canvas) pays for
// every row a stroked path crosses, twice over at devicePixelRatio 2: the
// thin links of a moving Force graph are the largest part of such a frame.
// `slowCanvas` notes moving frames; after `frames` in a row over `frameMs`
// the canvas counts as slow (it stays so).  `thinLink` then draws a 1 px link
// as a one-device-pixel line with the alpha raised by the same factor (the
// same amount of ink), which CPU canvases draw at a fraction of the cost.
export const SLOW_CANVAS = Object.freeze({ frameMs: 34, frames: 6 });

export function slowCanvas(state, frameMs, rule = SLOW_CANVAS) {
  if (state.slow) return true;
  if (!(frameMs > 0) || !Number.isFinite(frameMs)) return false;
  state.run = frameMs > rule.frameMs ? (state.run || 0) + 1 : 0;
  if (state.run >= rule.frames) state.slow = true;
  return Boolean(state.slow);
}

/** Width and alpha for a link of `width` CSS px at `alpha` (see slowCanvas). */
export function thinLink(width, alpha, dpr, slow) {
  if (!slow || width !== 1 || !(dpr > 1.2)) return { width, alpha };
  return { width: 1 / dpr, alpha: Math.min(1, alpha * dpr) };
}

// The Home header's decorative graph: at most `limit` nodes (the best
// connected; ties keep server order) and the links among them.  Every node of
// a large project would run a full force layout behind the header for
// seconds, on every visit and project switch.
export const BACKDROP_NODE_LIMIT = 300;

export function backdropSample(nodes = [], edges = [], limit = BACKDROP_NODE_LIMIT) {
  if (nodes.length <= limit) return { nodes, edges };
  const keep = nodes.map((node, index) => ({ node, index }))
    .sort((a, b) => (Number(b.node.degree) || 0) - (Number(a.node.degree) || 0) || a.index - b.index)
    .slice(0, limit)
    .sort((a, b) => a.index - b.index)
    .map((item) => item.node);
  const ids = new Set(keep.map((node) => node.id));
  const end = (value) => (value && typeof value === "object" ? value.id : value);
  return { nodes: keep, edges: edges.filter((edge) => ids.has(end(edge.source)) && ids.has(end(edge.target))) };
}

const IMPORTANCE_WEIGHT = { p0: 16, p1: 9, p2: 4, p3: 1 };

/**
 * Recompute total, incoming and outgoing degrees on `nodes` from `edges`
 * and return the peak value per node-size metric for smooth radius scaling.
 */
export function syncGraphDegrees(nodes, edges) {
  const total = new Map(), inDeg = new Map(), outDeg = new Map();
  const end = (value) => (value && typeof value === "object" ? value.id : value);
  for (const edge of edges || []) {
    const s = end(edge.source), t = end(edge.target);
    if (s !== undefined) { total.set(s, (total.get(s) || 0) + 1); outDeg.set(s, (outDeg.get(s) || 0) + 1); }
    if (t !== undefined) { total.set(t, (total.get(t) || 0) + 1); inDeg.set(t, (inDeg.get(t) || 0) + 1); }
  }
  let maxDegree = 0, maxIn = 0, maxOut = 0;
  for (const node of nodes || []) {
    node.degree = total.get(node.id) || 0;
    node.inDegree = inDeg.get(node.id) || 0;
    node.outDegree = outDeg.get(node.id) || 0;
    if (node.degree > maxDegree) maxDegree = node.degree;
    if (node.inDegree > maxIn) maxIn = node.inDegree;
    if (node.outDegree > maxOut) maxOut = node.outDegree;
  }
  return { degree: maxDegree, in_degree: maxIn, out_degree: maxOut, importance: 16, uniform: 1 };
}

export function nodeSizeMetricValue(node, metric = "degree") {
  if (metric === "uniform") return 0;
  if (metric === "in_degree") return Math.max(0, Number(node?.inDegree ?? node?.in_degree ?? 0) || 0);
  if (metric === "out_degree") return Math.max(0, Number(node?.outDegree ?? node?.out_degree ?? 0) || 0);
  if (metric === "importance") return IMPORTANCE_WEIGHT[String(node?.importance || "p2").toLowerCase()] ?? 4;
  return Math.max(0, Number(node?.degree ?? 0) || 0);
}

/**
 * World-space base radius of a Force/3D node under configurable metric and
 * mapping function (T-0926).  Default settings preserve the original formula.
 */
export function forceNodeBaseRadius(node, opts = null) {
  if (node?.radius) return node.radius;
  const compact = Boolean(opts?.compact);
  const metric = opts?.nodeSizeMetric || opts?.metric || "degree";
  const scale = opts?.nodeSizeScale || opts?.scale || "sqrt";
  const minR = Number.isFinite(opts?.nodeSizeMin) ? opts.nodeSizeMin : (Number.isFinite(opts?.min) ? opts.min : 7);
  const maxR = Math.max(minR, Number.isFinite(opts?.nodeSizeMax) ? opts.nodeSizeMax : (Number.isFinite(opts?.max) ? opts.max : 28));
  const contrast = Math.max(0.5, Math.min(2.5, Number.isFinite(opts?.nodeSizeContrast) ? opts.nodeSizeContrast : (Number.isFinite(opts?.contrast) ? opts.contrast : 1)));
  const lo = compact ? Math.max(3, minR * 0.785) : minR;
  const hi = compact ? Math.max(lo, maxR * 0.8) : maxR;
  if (metric === "uniform") return lo;
  const raw = nodeSizeMetricValue(node, metric);
  const isDefault = metric === "degree" && scale === "sqrt" && minR === 7 && maxR === 28 && contrast === 1;
  if (isDefault) return Math.min(hi, (compact ? 5.5 : 7) + Math.sqrt(raw) * 2.1);
  const stats = opts?.sizeStats || null;
  const refFloor = metric === "importance" ? 16 : 20;
  const refMax = Math.max(Number(stats?.[metric] || opts?.maxMetric || 0), refFloor);
  const norm = Math.max(0, Math.min(1, raw / refMax));
  let mapped = 0;
  if (scale === "linear") mapped = Math.min(1, norm * contrast);
  else if (scale === "log") mapped = Math.log1p(raw * contrast) / Math.log1p(refMax * contrast);
  else if (scale === "power") mapped = Math.pow(norm, contrast);
  else mapped = Math.min(1, Math.sqrt(norm) * contrast);
  return Math.max(lo, Math.min(hi, lo + (hi - lo) * mapped));
}

export function forceNodeRadius(node, zoom = 1, compact = false, opts = null) {
  if (!opts) {
    const base = node.radius || (compact ? 5.5 : 7) + Math.sqrt(node.degree || 0) * 2.1;
    return Math.max(3.5, Math.min(28, base * Math.min(zoom, 1.4)));
  }
  const base = forceNodeBaseRadius(node, { ...opts, compact });
  const hi = Math.max(28, (Number.isFinite(opts.nodeSizeMax) ? opts.nodeSizeMax : 28) * 1.4);
  return Math.max(3, Math.min(hi, base * Math.min(zoom, 1.4)));
}

/** Compact signature of the T-0926 Force node-size settings for change detection. */
export function nodeSizeSignature(ms) {
  return `${ms?.nodeSizeMetric || ""}|${ms?.nodeSizeScale || ""}|${ms?.nodeSizeMin ?? ""}|${ms?.nodeSizeMax ?? ""}|${ms?.nodeSizeContrast ?? ""}`;
}

/**
 * World-space effective collision radius of a Force node: T-0926 base radius
 * plus visual padding (`pad`, default 5 px) for outer rings & status markers.
 */
export function nodeCollisionRadius(node, sizeOpts = null, pad = undefined) {
  const base = forceNodeBaseRadius(node, sizeOpts);
  const rawPad = pad !== undefined ? pad : sizeOpts?.collisionPad;
  const extra = Number.isFinite(rawPad) ? Math.max(0, rawPad) : FORCE_COLLISION_DEFAULTS.pad;
  return Math.max(1, Number.isFinite(base) ? base : 7) + extra;
}

function forceLayerTier(node, selectedIds, selectedId, hoverId) {
  if (hoverId !== null && hoverId !== undefined && node.id === hoverId) return 3;
  if (selectedId !== null && selectedId !== undefined && node.id === selectedId) return 2;
  if (selectedIds?.has(node.id)) return 1;
  return 0;
}

function resolveLayerRadiusFn(opts) {
  if (typeof opts?.radiusOf === "function") return opts.radiusOf;
  const sizeOpts = opts?.sizeOpts || null;
  if (opts?.zoom !== undefined || opts?.compact !== undefined) {
    const zoom = opts?.zoom ?? 1;
    const compact = Boolean(opts?.compact);
    return (node) => forceNodeRadius(node, zoom, compact, sizeOpts);
  }
  return (node) => forceNodeBaseRadius(node, sizeOpts);
}

/**
 * Order 2D Force nodes for anti-occlusion rendering (bottom to top):
 * normal < selected < primary selected < hovered; within each tier, largest
 * radius first so small nodes always paint on top of large hubs.
 */
export function orderForceNodesForDraw(nodes, opts = {}) {
  const n = nodes?.length || 0;
  if (!n) return [];
  if (n === 1) return [nodes[0]];
  const radiusOf = resolveLayerRadiusFn(opts);
  const { selectedIds = null, selectedId = null, hoverId = null } = opts;
  const radii = new Float64Array(n);
  const tiers = new Uint8Array(n);
  const order = new Int32Array(n);
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    order[i] = i;
    const r = radiusOf(node);
    radii[i] = Number.isFinite(r) ? r : 0;
    tiers[i] = forceLayerTier(node, selectedIds, selectedId, hoverId);
  }
  order.sort((a, b) => (tiers[a] - tiers[b]) || (radii[b] - radii[a]) || (a - b));
  const out = new Array(n);
  for (let i = 0; i < n; i++) out[i] = nodes[order[i]];
  return out;
}

/**
 * 2D Force pointer hit-test in exact reverse draw order (hovered > selected >
 * smallest radius > largest radius, ties favor later array index).  Single O(n)
 * zero-allocation scan matching `orderForceNodesForDraw` in reverse.
 */
export function hitTestForceNodes(nodes, px, py, tr = { x: 0, y: 0, z: 1 }, opts = {}) {
  const n = nodes?.length || 0;
  if (!n) return null;
  const z = tr?.z ?? 1, ox = tr?.x ?? 0, oy = tr?.y ?? 0;
  const radiusOf = typeof opts?.radiusOf === "function"
    ? opts.radiusOf
    : resolveLayerRadiusFn({ ...opts, zoom: opts?.zoom ?? z });
  const { selectedIds = null, selectedId = null, hoverId = null } = opts;
  const hitPad = Number.isFinite(opts?.hitPad) ? opts.hitPad : 8;
  const minRadius = Number.isFinite(opts?.minRadius) ? opts.minRadius : 4;
  let best = null, bestTier = -1, bestR = Infinity, bestIdx = -1;
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    const sx = node.x * z + ox, sy = node.y * z + oy;
    if (!Number.isFinite(sx) || !Number.isFinite(sy)) continue;
    const rawR = radiusOf(node);
    const r = Number.isFinite(rawR) ? rawR : 0;
    const hitR = Math.max(minRadius, r) + hitPad;
    const dx = px - sx, dy = py - sy;
    if (dx * dx + dy * dy > hitR * hitR) continue;
    const tier = forceLayerTier(node, selectedIds, selectedId, hoverId);
    if (tier > bestTier || (tier === bestTier && (r < bestR || (r === bestR && i > bestIdx)))) {
      best = node;
      bestTier = tier;
      bestR = r;
      bestIdx = i;
    }
  }
  return best;
}

export function drawForceNode(ctx, node, x, y, radius, color, background) {
  ctx.beginPath(); ctx.arc(x, y, radius, 0, Math.PI * 2);
  ctx.fillStyle = color; ctx.fill();
  ctx.strokeStyle = background; ctx.lineWidth = 1.4; ctx.stroke();
  drawStatusIcon(ctx, node.status, x, y, radius, color);
  if (node.status === "blocked" || node.status === "done") {
    const blocked = node.status === "blocked";
    ctx.beginPath(); ctx.arc(x, y, radius + (blocked ? 3 : 1.5), 0, Math.PI * 2);
    ctx.strokeStyle = blocked ? "rgba(239,68,68,.85)" : "rgba(20,184,166,.55)";
    ctx.lineWidth = blocked ? 1.5 : 1; ctx.stroke();
  }
  if (node.for_me) {
    ctx.beginPath(); ctx.arc(x, y, radius + 2.5, 0, Math.PI * 2);
    ctx.strokeStyle = displayColor("#fbbf24"); ctx.lineWidth = 2; ctx.stroke();
  }
}

// Line-end settings live in arrows.js; the renderer imports them from here.
export {
  ARROW_HEADS, ARROW_PLACEMENTS, ARROW_SIZE_RANGE, ARROW_SIZE_PRESETS, UNDIRECTED_RELATIONS,
  relationIsDirected, defaultArrowSettings, normalizeArrowSettings, resolveArrowStyle, arrowResolver,
} from "./arrows.js";

// Arrowhead length in screen px: grows with the stroke, follows zoom gently,
// and stays inside a legible band at any zoom.  `scale` is the user's size.
export function arrowSize(lineWidth, zoom = 1, scale = 1) {
  const z = Math.max(0.75, Math.min(1.3, zoom || 1));
  return Math.max(6, Math.min(14, (5 + 2.5 * lineWidth) * z)) * (scale || 1);
}

// How each head is painted: "fill" in the edge colour, "stroke" as an open
// line, "hollow" filled with the background and outlined in the edge colour.
export const ARROW_PAINT = {
  triangle: "fill", stealth: "fill", diamond_filled: "fill", circle: "fill",
  open: "stroke", bar: "stroke", diamond: "hollow",
};

// Distance behind the tip at which the edge line should stop so it does not
// show through or past the head.
export function arrowInset(head, size) {
  switch (head) {
    case "triangle": return size * 0.7;
    case "stealth": return size * 0.6;
    case "diamond": case "diamond_filled": return size * 1.2;
    case "circle": return size * 0.76;
    default: return 0;
  }
}

// Append one arrowhead to `path` (Path2D or a 2D context).  The tip sits at
// (x, y), touching the node; (ux, uy) is the unit direction of travel into
// the tip.  Every head stays within `size * 1.2` behind the tip.
export function addArrowhead(path, x, y, ux, uy, size, head = "triangle") {
  const nx = -uy, ny = ux;
  const back = (d, side) => [x - ux * d + nx * side, y - uy * d + ny * side];
  switch (head) {
    case "open": {
      const h = size * 0.5;
      path.moveTo(...back(size, h));
      path.lineTo(x, y);
      path.lineTo(...back(size, -h));
      return;
    }
    case "stealth": {
      const h = size * 0.5;
      path.moveTo(x, y);
      path.lineTo(...back(size, h));
      path.lineTo(...back(size * 0.6, 0));
      path.lineTo(...back(size, -h));
      path.closePath();
      return;
    }
    case "diamond": case "diamond_filled": {
      const h = size * 0.36, l = size * 1.2;
      path.moveTo(x, y);
      path.lineTo(...back(l / 2, h));
      path.lineTo(...back(l, 0));
      path.lineTo(...back(l / 2, -h));
      path.closePath();
      return;
    }
    case "circle": {
      const r = size * 0.38, [cx, cy] = back(r, 0);
      path.moveTo(cx + r, cy);
      path.arc(cx, cy, r, 0, Math.PI * 2);
      path.closePath();
      return;
    }
    case "bar": {
      const h = size * 0.55;
      path.moveTo(...back(0, h));
      path.lineTo(...back(0, -h));
      return;
    }
    default: {
      const half = size * 0.48;
      path.moveTo(x, y);
      path.lineTo(...back(size, half));
      path.lineTo(...back(size, -half));
      path.closePath();
    }
  }
}

// Paint one batched path of heads (see ARROW_PAINT).  `path` may be the
// context itself when the head was traced directly into it.
export function paintArrowheads(ctx, path, head, color, background, lineWidth = 1.5) {
  const mode = ARROW_PAINT[head] || "fill";
  const direct = path === ctx;
  if (mode === "fill") {
    ctx.fillStyle = color;
    if (direct) ctx.fill(); else ctx.fill(path);
    return;
  }
  ctx.save();
  if (mode === "hollow") {
    ctx.fillStyle = background;
    if (direct) ctx.fill(); else ctx.fill(path);
  }
  ctx.strokeStyle = color;
  ctx.lineWidth = lineWidth;
  ctx.lineJoin = "round";
  ctx.lineCap = "round";
  ctx.setLineDash?.([]);
  if (direct) ctx.stroke(); else ctx.stroke(path);
  ctx.restore();
}

// What Delete / Backspace act on in a graph view: "edge" (the selected link),
// "nodes" (the selected nodes, edit mode, Delete only), "none" (the key is
// the graph's but does nothing) or null (not a delete key, or the user is
// typing).  Selecting a link clears the node selection and selecting a node
// clears the link, so the most recent selection wins.  Backspace never
// deletes nodes; on a selected link it does, after the same confirmation.
export function graphDeleteTarget({ key, typing = false, mode = "read", readOnly = false,
  selectedEdge = null, nodeCount = 0, canDeleteEdge = false, canDeleteNodes = false } = {}) {
  if (key !== "Delete" && key !== "Backspace") return null;
  if (typing) return null;
  if (readOnly) return "none";
  if (selectedEdge && canDeleteEdge) return "edge";
  if (key === "Delete" && mode === "edit" && nodeCount > 0 && canDeleteNodes) return "nodes";
  return "none";
}

/** Start positions on a circle around the origin. */
export function circlePositions(nodes, radius = 240) {
  const n = Math.max(1, nodes.length);
  nodes.forEach((node, i) => {
    const a = (Math.PI * 2 * i) / n - Math.PI / 2;
    node.x = Math.cos(a) * radius;
    node.y = Math.sin(a) * radius;
  });
}
