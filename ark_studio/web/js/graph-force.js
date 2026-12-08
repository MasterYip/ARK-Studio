// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { quadtree } from "../vendor/d3-quadtree/d3-quadtree.js";
import { applyExactRepulsion } from "./graph-core.js";

const MAX_FORCE_COORD = 1e5;
const QUADTREE_GRID = 1024; // 2^10: exact dyadic quantization prevents infinite splits in d3-quadtree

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

export function applyRepulsion(nodes, strength, { theta = 0.55, exactThreshold = 400 } = {}) {
  const n = nodes.length;
  if (!strength || n < 2) return;
  sanitizeForceNodes(nodes);
  if (n <= exactThreshold) {
    applyExactRepulsion(nodes, strength);
    return;
  }
  // Each node's index, for the tie-break of coincident nodes (a typed
  // array lookup instead of a Map: this runs for every pair of neighbours).
  const slot = new Map();
  for (let i = 0; i < n; i++) slot.set(nodes[i], i);
  const quantize = (v) => Math.round(v * QUADTREE_GRID) / QUADTREE_GRID;
  const tree = quadtree(nodes, (node) => quantize(node.x), (node) => quantize(node.y));
  tree.visit((quad) => {
    if (!quad.length) for (let leaf = quad; leaf; leaf = leaf.next) leaf.i = slot.get(leaf.data);
    return false;
  });
  tree.visitAfter((quad) => {
    let mass = 0, x = 0, y = 0;
    if (quad.length) {
      for (const child of quad) if (child) {
        mass += child.mass; x += child.cx * child.mass; y += child.cy * child.mass;
      }
    } else {
      for (let leaf = quad; leaf; leaf = leaf.next) {
        mass++; x += leaf.data.x; y += leaf.data.y;
      }
    }
    quad.mass = mass; quad.cx = x / mass; quad.cy = y / mass;
  });
  const ax = new Float64Array(n), ay = new Float64Array(n);
  let sumX = 0, sumY = 0;
  for (let i = 0; i < n; i++) {
    const node = nodes[i];
    tree.visit((quad, x0, y0, x1, y1) => {
      if (!quad.mass) return true;
      if (quad.length) {
        const dx = node.x - quad.cx, dy = node.y - quad.cy;
        const d2 = dx * dx + dy * dy, width = x1 - x0;
        const contains = node.x >= x0 && node.x < x1 && node.y >= y0 && node.y < y1;
        if (!contains && width * width < theta * theta * d2) {
          const factor = strength * quad.mass / (Math.max(64, d2) * Math.sqrt(d2));
          ax[i] += dx * factor; ay[i] += dy * factor;
          return true;
        }
      } else {
        for (let leaf = quad; leaf; leaf = leaf.next) if (leaf.data !== node) {
          const other = leaf.data, j = leaf.i;
          let dx = node.x - other.x, dy = node.y - other.y;
          let d2 = dx * dx + dy * dy;
          if (d2 < 0.000001) {
            const angle = (Math.min(i, j) * 31 + Math.max(i, j)) * 2.399963;
            const sign = i < j ? 1 : -1;
            dx = Math.cos(angle) * sign; dy = Math.sin(angle) * sign; d2 = 1;
          }
          const factor = strength / (Math.max(64, d2) * Math.sqrt(d2));
          ax[i] += dx * factor; ay[i] += dy * factor;
        }
      }
      return false;
    });
    sumX += ax[i]; sumY += ay[i];
  }
  // Approximation must not introduce a net translation of the graph.
  const meanX = sumX / n, meanY = sumY / n;
  for (let i = 0; i < n; i++) {
    nodes[i].vx += ax[i] - meanX; nodes[i].vy += ay[i] - meanY;
  }
}
