// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { quadtree } from "../vendor/d3-quadtree/d3-quadtree.js";
import {
  applyExactRepulsion, applyExactCollision, FORCE_COLLISION_DEFAULTS,
  prepareCollisionState, resolveCollisionPair,
} from "./graph-core.js";

const MAX_FORCE_COORD = 1e5;
const QUADTREE_GRID = 1024; // 2^10: exact dyadic quantization prevents infinite splits in d3-quadtree
const QUANT_ERR = 1 / QUADTREE_GRID;
const QUAD_STACK = new Array(256);
const X0_STACK = new Float64Array(256);
const Y0_STACK = new Float64Array(256);
const X1_STACK = new Float64Array(256);
const Y1_STACK = new Float64Array(256);

function sanitizeForceNodes(nodes) {
  for (let i = 0; i < nodes.length; i++) {
    const node = nodes[i];
    if (!Number.isFinite(node.x)) {
      node.x = Math.cos(i * 2.399963) * (10 + Math.sqrt(i + 1) * 4);
      node.vx = 0;
    } else if (Math.abs(node.x) > MAX_FORCE_COORD) {
      node.x = Math.sign(node.x) * MAX_FORCE_COORD;
    }
    if (!Number.isFinite(node.y)) {
      node.y = Math.sin(i * 2.399963) * (10 + Math.sqrt(i + 1) * 4);
      node.vy = 0;
    } else if (Math.abs(node.y) > MAX_FORCE_COORD) {
      node.y = Math.sign(node.y) * MAX_FORCE_COORD;
    }
    if (!Number.isFinite(node.vx)) node.vx = 0;
    if (!Number.isFinite(node.vy)) node.vy = 0;
  }
}

function annotateQuad(quad, index, radii) {
  let mass = 0, x = 0, y = 0, maxR = 0, maxIdx = -1;
  let bx0 = Infinity, by0 = Infinity, bx1 = -Infinity, by1 = -Infinity;
  if (quad.length) {
    for (let k = 0; k < 4; k++) {
      const child = quad[k];
      if (!child) continue;
      annotateQuad(child, index, radii);
      mass += child.mass;
      x += child.cx * child.mass;
      y += child.cy * child.mass;
      if (radii) {
        if (child.maxR > maxR) maxR = child.maxR;
        if (child.maxIdx > maxIdx) maxIdx = child.maxIdx;
        if (child.bx0 < bx0) bx0 = child.bx0;
        if (child.by0 < by0) by0 = child.by0;
        if (child.bx1 > bx1) bx1 = child.bx1;
        if (child.by1 > by1) by1 = child.by1;
      }
    }
  } else {
    for (let leaf = quad; leaf; leaf = leaf.next) {
      const idx = index.get(leaf.data);
      leaf.i = idx;
      const lx = leaf.data.x, ly = leaf.data.y;
      mass++;
      x += lx;
      y += ly;
      if (radii) {
        const r = radii[idx];
        if (r > maxR) maxR = r;
        if (idx > maxIdx) maxIdx = idx;
        if (lx - r < bx0) bx0 = lx - r;
        if (ly - r < by0) by0 = ly - r;
        if (lx + r > bx1) bx1 = lx + r;
        if (ly + r > by1) by1 = ly + r;
      }
    }
  }
  quad.mass = mass;
  quad.cx = x / mass;
  quad.cy = y / mass;
  if (radii) {
    quad.maxR = maxR;
    quad.maxIdx = maxIdx;
    quad.bx0 = bx0; quad.by0 = by0; quad.bx1 = bx1; quad.by1 = by1;
  }
}

/**
 * Build a quantized quadtree over `nodes`.  Each node gets a leaf index `leaf.i`;
 * internal and leaf quads store Barnes-Hut `{ mass, cx, cy }` and, when `radii`
 * is provided, `{ maxR, maxIdx, bx0, by0, bx1, by1 }` (exact disc bounds and
 * maximum radius per quadtree node) for fast, exact spatial collision pruning.
 */
export function buildForceQuadtree(nodes, radii = null, slot = null) {
  const n = nodes.length;
  let index = slot;
  if (!index) {
    index = new Map();
    for (let i = 0; i < n; i++) index.set(nodes[i], i);
  }
  const quantize = (v) => Math.round(v * QUADTREE_GRID) / QUADTREE_GRID;
  const tree = quadtree(nodes, (node) => quantize(node.x), (node) => quantize(node.y));
  const root = tree.root();
  if (root) annotateQuad(root, index, radii);
  return tree;
}

export function applyRepulsion(nodes, strength, { theta = 0.55, exactThreshold = 400 } = {}) {
  const n = nodes.length;
  if (!strength || n < 2) return;
  sanitizeForceNodes(nodes);
  if (n <= exactThreshold) {
    applyExactRepulsion(nodes, strength);
    return;
  }
  const tree = buildForceQuadtree(nodes);
  const root = tree.root();
  const ext = tree.extent();
  if (!root || !ext) return;
  const rx0 = ext[0][0], ry0 = ext[0][1], rx1 = ext[1][0], ry1 = ext[1][1];
  const t2 = theta * theta;
  const ax = new Float64Array(n), ay = new Float64Array(n);
  let sumX = 0, sumY = 0;
  for (let i = 0; i < n; i++) {
    const node = nodes[i], nx = node.x, ny = node.y;
    let fx = 0, fy = 0, top = 0;
    QUAD_STACK[0] = root; X0_STACK[0] = rx0; Y0_STACK[0] = ry0; X1_STACK[0] = rx1; Y1_STACK[0] = ry1;
    top = 1;
    while (top) {
      top--;
      const quad = QUAD_STACK[top];
      if (!quad.mass) continue;
      if (quad.length) {
        const x0 = X0_STACK[top], y0 = Y0_STACK[top], x1 = X1_STACK[top], y1 = Y1_STACK[top];
        const dx = nx - quad.cx, dy = ny - quad.cy;
        const d2 = dx * dx + dy * dy, width = x1 - x0;
        const contains = nx >= x0 && nx < x1 && ny >= y0 && ny < y1;
        if (!contains && width * width < t2 * d2) {
          const factor = strength * quad.mass / (Math.max(64, d2) * Math.sqrt(d2));
          fx += dx * factor; fy += dy * factor;
          continue;
        }
        const xm = (x0 + x1) * 0.5, ym = (y0 + y1) * 0.5;
        let child;
        if ((child = quad[3])) { QUAD_STACK[top] = child; X0_STACK[top] = xm; Y0_STACK[top] = ym; X1_STACK[top] = x1; Y1_STACK[top] = y1; top++; }
        if ((child = quad[2])) { QUAD_STACK[top] = child; X0_STACK[top] = x0; Y0_STACK[top] = ym; X1_STACK[top] = xm; Y1_STACK[top] = y1; top++; }
        if ((child = quad[1])) { QUAD_STACK[top] = child; X0_STACK[top] = xm; Y0_STACK[top] = y0; X1_STACK[top] = x1; Y1_STACK[top] = ym; top++; }
        if ((child = quad[0])) { QUAD_STACK[top] = child; X0_STACK[top] = x0; Y0_STACK[top] = y0; X1_STACK[top] = xm; Y1_STACK[top] = ym; top++; }
      } else {
        for (let leaf = quad; leaf; leaf = leaf.next) if (leaf.data !== node) {
          const other = leaf.data, j = leaf.i;
          let dx = nx - other.x, dy = ny - other.y;
          let d2 = dx * dx + dy * dy;
          if (d2 < 0.000001) {
            const angle = (Math.min(i, j) * 31 + Math.max(i, j)) * 2.399963;
            const sign = i < j ? 1 : -1;
            dx = Math.cos(angle) * sign; dy = Math.sin(angle) * sign; d2 = 1;
          }
          const factor = strength / (Math.max(64, d2) * Math.sqrt(d2));
          fx += dx * factor; fy += dy * factor;
        }
      }
    }
    ax[i] = fx; ay[i] = fy;
    sumX += fx; sumY += fy;
  }
  // Approximation must not introduce a net translation of the graph.
  const meanX = sumX / n, meanY = sumY / n;
  for (let i = 0; i < n; i++) {
    nodes[i].vx += ax[i] - meanX; nodes[i].vy += ay[i] - meanY;
  }
  QUAD_STACK.fill(null);
}

/**
 * Deterministic 2D disc collision separation: exact O(n^2) for n <= exactThreshold
 * (default 400) and zero-allocation quadtree spatial query with per-quad `maxR`,
 * `maxIdx`, and tight disc-envelope bounds for larger graphs.
 */
export function applyCollision(nodes, opts = {}) {
  const n = nodes.length;
  if (n < 2) return { overlaps: 0, maxShift: 0 };
  sanitizeForceNodes(nodes);
  const exactThreshold = opts.exactThreshold ?? FORCE_COLLISION_DEFAULTS.exactThreshold;
  if (n <= exactThreshold) return applyExactCollision(nodes, opts);
  const { radii, invMass } = prepareCollisionState(nodes, opts);
  const baseStrength = Number.isFinite(opts.strength) ? Math.max(0.05, Math.min(1, opts.strength)) : FORCE_COLLISION_DEFAULTS.strength;
  const iterations = Math.max(1, Math.min(8, Math.round(opts.iterations ?? FORCE_COLLISION_DEFAULTS.iterations)));
  const finalizeExact = opts.strength === undefined && iterations > 1;
  const slot = new Map();
  for (let i = 0; i < n; i++) slot.set(nodes[i], i);
  const originX = new Float64Array(n), originY = new Float64Array(n);
  let totalOverlaps = 0, maxShift = 0;
  for (let iter = 0; iter < iterations; iter++) {
    const relax = finalizeExact && iter >= iterations - 2 ? 1 : baseStrength;
    for (let i = 0; i < n; i++) { originX[i] = nodes[i].x; originY[i] = nodes[i].y; }
    const tree = buildForceQuadtree(nodes, radii, slot);
    const root = tree.root();
    if (!root) break;
    let iterOverlaps = 0, passDrift = 0;
    const rev = (iter & 1) === 1;
    for (let step = 0; step < n; step++) {
      const i = rev ? n - 1 - step : step;
      const a = nodes[i], ra = radii[i], invA = invMass[i];
      let top = 0;
      QUAD_STACK[top++] = root;
      while (top) {
        const quad = QUAD_STACK[--top];
        if (!quad.mass || quad.maxIdx <= i) continue;
        const reach = ra + passDrift + QUANT_ERR;
        if (quad.bx0 > a.x + reach || quad.bx1 < a.x - reach || quad.by0 > a.y + reach || quad.by1 < a.y - reach) continue;
        if (quad.length) {
          for (let k = 3; k >= 0; k--) {
            const child = quad[k];
            if (child && child.maxIdx > i) QUAD_STACK[top++] = child;
          }
          continue;
        }
        for (let leaf = quad; leaf; leaf = leaf.next) {
          const j = leaf.i;
          if (j <= i) continue;
          const invB = invMass[j];
          if (!(invA + invB > 0)) continue;
          const b = leaf.data;
          const shift = resolveCollisionPair(a, b, i, j, ra + radii[j], invA, invB, relax, MAX_FORCE_COORD);
          if (shift > 0) {
            iterOverlaps++;
            if (shift > maxShift) maxShift = shift;
            const dA = Math.max(Math.abs(a.x - originX[i]), Math.abs(a.y - originY[i]));
            const dB = Math.max(Math.abs(b.x - originX[j]), Math.abs(b.y - originY[j]));
            if (dA > passDrift) passDrift = dA;
            if (dB > passDrift) passDrift = dB;
          }
        }
      }
    }
    totalOverlaps += iterOverlaps;
    if (!iterOverlaps) break;
  }
  QUAD_STACK.fill(null);
  return { overlaps: totalOverlaps, maxShift };
}

applyRepulsion.collide = applyCollision;
