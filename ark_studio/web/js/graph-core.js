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

export function stepForce(nodes, edges, byId, cfg, visibleRelations, dragged = null, repel = applyExactRepulsion, clusterRamp = 1) {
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
      for (let i = 0; i < nodes.length; i++) nodes[i]._cluster = groups.gid[i];
    }
  }
  for (const edge of edges) {
    if (visibleRelations && !visibleRelations.has(edge.relation)) continue;
    const a = byId.get(edge.source), b = byId.get(edge.target);
    if (!a || !b) continue;
    const dx = b.x - a.x, dy = b.y - a.y, d = Math.hypot(dx, dy) || 1;
    let f = (d - cfg.distance) * 0.02;
    if (grouped) {
      const ga = a._cluster, gb = b._cluster;
      if (ga >= 0 && gb >= 0) f *= ga === gb ? same : cross;
    }
    a.vx += dx / d * f; a.vy += dy / d * f;
    b.vx -= dx / d * f; b.vy -= dy / d * f;
  }
  for (let i = 0; i < nodes.length; i++) {
    const node = nodes[i];
    if (node === dragged) { node.vx = node.vy = 0; continue; }
    const vx = Number.isFinite(node.vx) ? node.vx : 0;
    const vy = Number.isFinite(node.vy) ? node.vy : 0;
    const damp = Number.isFinite(cfg.damping) ? 1 - cfg.damping : 0.7;
    node.vx = Math.max(-30, Math.min(30, vx * damp));
    node.vy = Math.max(-30, Math.min(30, vy * damp));
    const nx = node.x + node.vx;
    const ny = node.y + node.vy;
    node.x = Number.isFinite(nx) ? Math.max(-1e5, Math.min(1e5, nx)) : Math.cos(i * 2.399963) * 10;
    node.y = Number.isFinite(ny) ? Math.max(-1e5, Math.min(1e5, ny)) : Math.sin(i * 2.399963) * 10;
  }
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

export function forceNodeRadius(node, zoom = 1, compact = false) {
  const base = node.radius || (compact ? 5.5 : 7) + Math.sqrt(node.degree || 0) * 2.1;
  return Math.max(3.5, Math.min(28, base * Math.min(zoom, 1.4)));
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
