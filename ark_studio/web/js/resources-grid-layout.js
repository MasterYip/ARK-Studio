// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Compact 2D Hub-Grid layout, trunk/bus edge routing, and fold/expand tween
// helpers for Execute › Resources. Pure (no DOM) so tests run in Node.

export const GRID_LAYOUT_THRESHOLD = 12;
export const AUTO_COLLAPSE_THRESHOLD = 12;
export const FOLD_ANIM_MS = 180;

const STATE_RANK = { online: 0, stale: 1, offline: 2, unknown: 3 };
const DEFAULT_W = 280;
const DEFAULT_H = 82;
const BUS_HEADROOM = 28;
const TRUNK_OFFSET = 38;
const BUS_RADIUS = 10;

const clamp01 = (v) => Math.max(0, Math.min(1, v));
const lerp = (a, b, t) => a + (b - a) * t;
const line = (x0, y0, x1, y1) => [
  x0, y0,
  x0 + (x1 - x0) / 3, y0 + (y1 - y0) / 3,
  x0 + (2 * (x1 - x0)) / 3, y0 + (2 * (y1 - y0)) / 3,
  x1, y1,
];

export const easeOutCubic = (t) => 1 - (1 - clamp01(t)) ** 3;

export function normalizeLayoutMode(mode) {
  return mode === "layered" ? "layered" : mode === "grid" ? "grid" : null;
}

export function isComputeCard(card) {
  const kind = card?.device?.kind || card?.kind || "";
  return kind === "gpu-server" || kind === "compute";
}

export function isHubCard(card) {
  const kind = card?.device?.kind || card?.kind || "";
  return kind === "ark";
}

export function isClientCard(card) {
  if (isHubCard(card) || isComputeCard(card)) return false;
  const kind = card?.device?.kind || card?.kind || "";
  return Boolean(card?.personal || card?.device?.scope === "personal" || kind === "phone" || kind === "host");
}

export function defaultResourcesLayout(cards = []) {
  let computeCount = 0;
  for (const card of cards || []) if (isComputeCard(card)) computeCount += 1;
  return computeCount >= GRID_LAYOUT_THRESHOLD ? "grid" : "layered";
}

export function shouldAutoCollapse(devices = []) {
  return Array.isArray(devices) && devices.length >= AUTO_COLLAPSE_THRESHOLD;
}

function stateRank(card) {
  const state = card?.device?.status?.state || card?.state || "unknown";
  return Object.prototype.hasOwnProperty.call(STATE_RANK, state) ? STATE_RANK[state] : 3;
}

function sortCards(list) {
  return list.slice().sort((a, b) => (
    stateRank(a) - stateRank(b)
    || String(a?.device?.label ?? a?.label ?? a?.id ?? "").localeCompare(
      String(b?.device?.label ?? b?.label ?? b?.id ?? ""),
      undefined,
      { numeric: true, sensitivity: "base" },
    )
    || String(a?.id ?? "").localeCompare(String(b?.id ?? ""))
  ));
}

function stackColumn(cards, centerX, startTop, gapY, positions) {
  let y = startTop;
  let maxW = 0;
  for (let i = 0; i < cards.length; i += 1) {
    const c = cards[i];
    const h = c.h || DEFAULT_H;
    const w = c.w || DEFAULT_W;
    maxW = Math.max(maxW, w);
    positions.set(c.id, { x: centerX, y: y + h / 2 });
    y += h + (i + 1 < cards.length ? gapY : 0);
  }
  return { width: maxW, height: cards.length ? y - startTop : 0 };
}

function measureComputeGrid(computes, cols, gapX, gapY) {
  const safeCols = Math.max(1, Math.min(computes.length || 1, cols));
  const rows = Math.ceil(computes.length / safeCols);
  const colWidths = new Array(safeCols).fill(0);
  const colHeights = new Array(safeCols).fill(0);
  for (let i = 0; i < computes.length; i += 1) {
    const col = i % safeCols;
    const w = computes[i].w || DEFAULT_W;
    const h = computes[i].h || DEFAULT_H;
    colWidths[col] = Math.max(colWidths[col], w);
    colHeights[col] += h + (i >= safeCols ? gapY : 0);
  }
  const width = colWidths.reduce((s, w) => s + w, 0) + Math.max(0, safeCols - 1) * gapX;
  const height = colHeights.length ? Math.max(...colHeights) : 0;
  return { cols: safeCols, rows, colWidths, colHeights, width, height };
}

function chooseComputeCols(computes, { aspect, fixedCols, gapX, gapY, leftW, leftH, centerW, centerH, zoneGap, hubGap }) {
  const n = computes.length;
  if (!n) return 1;
  if (Number.isFinite(fixedCols) && fixedCols >= 1) return Math.max(1, Math.min(n, Math.round(fixedCols)));
  const target = Math.max(0.75, Math.min(2.8, Number(aspect) || 1.6));
  const prefixW = (leftW ? leftW + zoneGap : 0) + (centerW ? centerW + hubGap : 0);
  let bestCols = 1;
  let bestScore = -Infinity;
  for (let cols = 1; cols <= n; cols += 1) {
    const m = measureComputeGrid(computes, cols, gapX, gapY);
    const totalW = Math.max(1, prefixW + m.width);
    const totalH = Math.max(1, Math.max(leftH, centerH, m.height + BUS_HEADROOM));
    const fitNorm = Math.min(target / totalW, 1 / totalH);
    const trailingEmpty = m.cols * m.rows - n;
    // Slight preference for wider balanced grids over skinny tall stacks when fit zoom is nearly tied.
    const balance = m.rows <= m.cols + 2 ? 1.04 : 1.0;
    const fillBonus = 1 - Math.min(0.03, (trailingEmpty / Math.max(1, m.cols * m.rows)) * 0.08);
    const score = fitNorm * balance * fillBonus;
    if (score > bestScore) {
      bestScore = score;
      bestCols = cols;
    }
  }
  return bestCols;
}

/**
 * Lay out cards in a compact 3-zone hub-and-matrix arrangement:
 *   Left zone:   personal / client devices (1-2 cols, centered vertically)
 *   Center zone: ARK hub(s) + attached storage/git/group cards beneath
 *   Right zone:  compute / GPU servers sorted by state in a balanced matrix
 */
export function gridLayout(cards = [], _links = [], options = {}) {
  const gapX = options.gapX ?? 40;
  const gapY = options.gapY ?? 24;
  const zoneGap = options.zoneGap ?? 74;
  const hubGap = options.hubGap ?? 82;
  const aspect = options.aspect ?? 1.6;
  const fixedCols = options.fixedCols ?? null;
  const positions = new Map();

  const hubs = [];
  const attaches = [];
  const clients = [];
  const computes = [];
  for (const card of cards || []) {
    if (isHubCard(card)) hubs.push(card);
    else if (isComputeCard(card)) computes.push(card);
    else if (isClientCard(card)) clients.push(card);
    else attaches.push(card);
  }
  const sortedHubs = sortCards(hubs);
  const sortedAttaches = sortCards(attaches);
  const sortedClients = sortCards(clients);
  const sortedComputes = sortCards(computes);

  const clientCols = sortedClients.length > 8 ? 2 : 1;
  const clientColGroups = Array.from({ length: clientCols }, () => []);
  sortedClients.forEach((c, i) => {
    const col = clientCols === 1 ? 0 : Math.floor((i * clientCols) / sortedClients.length);
    clientColGroups[col].push(c);
  });
  const leftColWidths = clientColGroups.map((g) => g.reduce((m, c) => Math.max(m, c.w || DEFAULT_W), 0));
  const leftColHeights = clientColGroups.map((g) => g.reduce((s, c, i) => s + (c.h || DEFAULT_H) + (i ? gapY : 0), 0));
  const leftW = sortedClients.length ? leftColWidths.reduce((s, w) => s + w, 0) + (clientCols - 1) * gapX : 0;
  const leftH = leftColHeights.length ? Math.max(...leftColHeights) : 0;

  const centerCards = [...sortedHubs, ...sortedAttaches];
  const centerW = centerCards.reduce((m, c) => Math.max(m, c.w || DEFAULT_W), 0);
  const centerH = centerCards.reduce((s, c, i) => s + (c.h || DEFAULT_H) + (i ? gapY : 0), 0);

  const cols = chooseComputeCols(sortedComputes, {
    aspect, fixedCols, gapX, gapY, leftW, leftH, centerW, centerH, zoneGap, hubGap,
  });
  const grid = measureComputeGrid(sortedComputes, cols, gapX, gapY);

  // Place zones horizontally starting at x = 0.
  let cursorX = 0;
  const leftStartX = cursorX;
  const leftRight = leftW ? leftStartX + leftW : leftStartX;
  if (leftW) cursorX = leftRight + zoneGap;

  const hubLeft = cursorX;
  const hubRight = centerW ? hubLeft + centerW : hubLeft;
  if (centerW) cursorX = hubRight + hubGap;

  const rightStartX = cursorX;

  // Vertical anchor: center all zones around y = 0.
  const leftTop = -leftH / 2;
  let lx = leftStartX;
  for (let c = 0; c < clientColGroups.length; c += 1) {
    if (!clientColGroups[c].length) continue;
    const colTop = -leftColHeights[c] / 2;
    stackColumn(clientColGroups[c], lx + leftColWidths[c] / 2, colTop, gapY, positions);
    lx += leftColWidths[c] + gapX;
  }

  const centerCenterX = centerW ? hubLeft + centerW / 2 : hubLeft;
  const hubTotalH = sortedHubs.reduce((s, c, i) => s + (c.h || DEFAULT_H) + (i ? gapY : 0), 0);
  if (sortedHubs.length) {
    stackColumn(sortedHubs, centerCenterX, -hubTotalH / 2, gapY, positions);
  }
  if (sortedAttaches.length) {
    const attachTop = sortedHubs.length ? hubTotalH / 2 + gapY : -centerH / 2;
    stackColumn(sortedAttaches, centerCenterX, attachTop, gapY, positions);
  }

  // Right zone: row-major column assignment preserves state order left-to-right,
  // while column-local stacking avoids huge dead gaps when card heights differ.
  const colXs = [];
  const colLefts = [];
  let rx = rightStartX;
  for (let c = 0; c < grid.cols; c += 1) {
    colLefts.push(rx);
    colXs.push(rx + grid.colWidths[c] / 2);
    rx += grid.colWidths[c] + gapX;
  }
  const rightTop = Number.isFinite(options.anchorTop) ? options.anchorTop : -grid.height / 2;
  const colNextY = new Array(grid.cols).fill(rightTop);
  const computeColOf = new Map();
  for (let i = 0; i < sortedComputes.length; i += 1) {
    const card = sortedComputes[i];
    const col = i % grid.cols;
    const h = card.h || DEFAULT_H;
    positions.set(card.id, { x: colXs[col], y: colNextY[col] + h / 2 });
    colNextY[col] += h + gapY;
    computeColOf.set(card.id, col);
  }

  // Keep trunkX safely right of the hub and left of column 0's gutter drop.
  const col0Gutter = colLefts.length ? colLefts[0] - gapX / 2 : rightStartX;
  const trunkX = centerW && sortedComputes.length
    ? Math.min(col0Gutter, hubRight + Math.min(TRUNK_OFFSET, Math.max(18, (col0Gutter - hubRight) * 0.65)))
    : col0Gutter;

  const meta = {
    leftIds: new Set(sortedClients.map((c) => c.id)),
    hubIds: new Set(sortedHubs.map((c) => c.id)),
    attachIds: new Set(sortedAttaches.map((c) => c.id)),
    computeIds: new Set(sortedComputes.map((c) => c.id)),
    computeColOf,
    cols: grid.cols,
    rows: grid.rows,
    colXs,
    colLefts,
    colWidths: grid.colWidths,
    leftRight,
    hubLeft,
    hubRight,
    trunkX,
    busY: rightTop - BUS_HEADROOM,
    gapX,
    gapY,
    leftTop,
    rightTop,
  };

  return {
    positions,
    meta,
    stats: {
      clients: sortedClients.length,
      hubs: sortedHubs.length,
      attaches: sortedAttaches.length,
      computes: sortedComputes.length,
      cols: grid.cols,
      rows: grid.rows,
    },
  };
}

// Convert a polyline into cubic segments with rounded orthogonal corners.
function roundedPolyline(points, radius = BUS_RADIUS) {
  const clean = [points[0]];
  for (let i = 1; i < points.length; i += 1) {
    const prev = clean[clean.length - 1];
    if (Math.hypot(points[i].x - prev.x, points[i].y - prev.y) > 0.5) clean.push(points[i]);
  }
  if (clean.length < 2) return [line(points[0].x, points[0].y, points[0].x, points[0].y)];
  if (clean.length === 2) return [line(clean[0].x, clean[0].y, clean[1].x, clean[1].y)];
  const segs = [];
  let from = clean[0];
  for (let i = 1; i < clean.length - 1; i += 1) {
    const a = clean[i - 1];
    const b = clean[i];
    const c = clean[i + 1];
    const l1 = Math.hypot(b.x - a.x, b.y - a.y);
    const l2 = Math.hypot(c.x - b.x, c.y - b.y);
    const r = Math.min(radius, l1 / 2, l2 / 2);
    if (r < 0.8) {
      segs.push(line(from.x, from.y, b.x, b.y));
      from = b;
      continue;
    }
    const u1 = { x: (b.x - a.x) / l1, y: (b.y - a.y) / l1 };
    const u2 = { x: (c.x - b.x) / l2, y: (c.y - b.y) / l2 };
    const s1 = { x: b.x - u1.x * r, y: b.y - u1.y * r };
    const s2 = { x: b.x + u2.x * r, y: b.y + u2.y * r };
    if (Math.hypot(s1.x - from.x, s1.y - from.y) > 0.5) segs.push(line(from.x, from.y, s1.x, s1.y));
    const k = 0.5523 * r;
    segs.push([s1.x, s1.y, s1.x + u1.x * k, s1.y + u1.y * k, s2.x - u2.x * k, s2.y - u2.y * k, s2.x, s2.y]);
    from = s2;
  }
  const last = clean[clean.length - 1];
  segs.push(line(from.x, from.y, last.x, last.y));
  return segs;
}

function directSCurve(p1, p2) {
  const dx = Math.abs(p2.x - p1.x);
  const k = Math.max(24, dx * 0.5);
  return [[p1.x, p1.y, p1.x + k, p1.y, p2.x - k, p2.y, p2.x, p2.y]];
}

/**
 * Clean trunk/bus edge routing for the 3-zone Hub-Grid layout:
 *   - Client -> Hub: ordered horizontal S-curves (zero crossing).
 *   - Hub -> Compute: shared vertical trunk + top horizontal spine + per-column
 *     vertical gutter drop wires tapping straight into each card's left port.
 *     Immune to card height changes during fold/expand transitions.
 *   - Hub -> Attach (below hub): clean left-gutter rounded stub.
 */
export function routeGridEdges(cards = [], links = [], meta = null, fallbackRouter = null) {
  if (!meta) return fallbackRouter ? fallbackRouter(cards, links) : new Map();
  const byId = new Map(cards.map((c) => [c.id, c]));
  const routes = new Map();
  const fallbackLinks = [];
  const gapX = meta.gapX ?? 40;

  // Dynamic bus top derived from live card tops so fold/expand animation stays clear.
  let minComputeTop = Infinity;
  const liveColLeft = new Map();
  for (const card of cards) {
    if (!meta.computeIds?.has(card.id)) continue;
    const h = card.h || DEFAULT_H;
    const w = card.w || DEFAULT_W;
    minComputeTop = Math.min(minComputeTop, card.y - h / 2);
    const col = meta.computeColOf?.get(card.id);
    if (col !== undefined) {
      const prev = liveColLeft.get(col);
      const left = card.x - w / 2;
      liveColLeft.set(col, prev === undefined ? left : Math.min(prev, left));
    }
  }
  const busY = Number.isFinite(minComputeTop) ? minComputeTop - BUS_HEADROOM : (meta.busY ?? 0);

  // Ordered hub input port slots for client -> hub links.
  const hubIns = new Map();
  for (const link of links) {
    if (!byId.has(link.source) || !byId.has(link.target) || link.source === link.target) continue;
    if (meta.leftIds?.has(link.source) && meta.hubIds?.has(link.target)) {
      if (!hubIns.has(link.target)) hubIns.set(link.target, []);
      hubIns.get(link.target).push(link);
    }
  }
  const inSlotY = new Map();
  for (const [hubId, list] of hubIns) {
    const hub = byId.get(hubId);
    const h = hub.h || DEFAULT_H;
    list.sort((a, b) => (byId.get(a.source).y - byId.get(b.source).y) || String(a.id).localeCompare(String(b.id)));
    const spacing = list.length > 1 ? Math.min(11, Math.max(4, (h - 22) / (list.length - 1))) : 0;
    list.forEach((link, idx) => {
      inSlotY.set(link.id, hub.y + (idx - (list.length - 1) / 2) * spacing);
    });
  }

  for (const link of links) {
    const s = byId.get(link.source);
    const t = byId.get(link.target);
    if (!s || !t || link.source === link.target) continue;
    const sw = s.w || DEFAULT_W;
    const tw = t.w || DEFAULT_W;
    const p1 = { x: s.x + sw / 2, y: s.y };
    const p2 = { x: t.x - tw / 2, y: t.y };

    const isClientToHub = meta.leftIds?.has(link.source) && meta.hubIds?.has(link.target);
    const isHubToCompute = meta.hubIds?.has(link.source) && meta.computeIds?.has(link.target);
    const isHubToAttach = meta.hubIds?.has(link.source) && meta.attachIds?.has(link.target);

    if (isClientToHub && p2.x - p1.x >= 16) {
      const targetPort = { x: p2.x, y: inSlotY.get(link.id) ?? p2.y };
      const segments = directSCurve(p1, targetPort);
      routes.set(link.id, {
        segments,
        start: p1,
        end: targetPort,
        mid: { x: (p1.x + targetPort.x) / 2, y: (p1.y + targetPort.y) / 2 },
        bus: true,
      });
      continue;
    }

    if (isHubToCompute && p2.x > p1.x + 12) {
      const col = meta.computeColOf?.get(t.id) ?? 0;
      const colLeft = liveColLeft.get(col) ?? p2.x;
      const gutterX = colLeft - Math.max(14, gapX / 2);
      const trunkX = Math.max(p1.x + 18, Math.min(gutterX, meta.trunkX ?? (p1.x + TRUNK_OFFSET)));
      const points = col === 0 && Math.abs(gutterX - trunkX) < 14
        ? [p1, { x: gutterX, y: p1.y }, { x: gutterX, y: p2.y }, p2]
        : [p1, { x: trunkX, y: p1.y }, { x: trunkX, y: busY }, { x: gutterX, y: busY }, { x: gutterX, y: p2.y }, p2];
      const segments = roundedPolyline(points, BUS_RADIUS);
      routes.set(link.id, {
        segments,
        start: p1,
        end: p2,
        mid: { x: gutterX - 24, y: p2.y - 12 },
        bus: true,
      });
      continue;
    }

    if (isHubToAttach) {
      const stubX = Math.min(s.x - sw / 2, t.x - tw / 2) - 24;
      const startLeft = { x: s.x - sw / 2, y: s.y };
      const segments = roundedPolyline([startLeft, { x: stubX, y: startLeft.y }, { x: stubX, y: p2.y }, p2], 10);
      routes.set(link.id, { segments, start: startLeft, end: p2, mid: { x: stubX, y: (startLeft.y + p2.y) / 2 } });
      continue;
    }

    fallbackLinks.push(link);
  }

  if (fallbackLinks.length && fallbackRouter) {
    const extra = fallbackRouter(cards, fallbackLinks);
    for (const [id, route] of extra) routes.set(id, route);
  }
  return routes;
}

/**
 * Snapshot the currently displayed card geometry so rapid fold/expand clicks
 * smoothly reverse mid-flight instead of snapping back.
 */
export function captureVisualMap(cards, foldAnim = null) {
  const out = new Map();
  const k = foldAnim ? clamp01(foldAnim.progress ?? 0) : 1;
  for (const card of cards || []) {
    const from = foldAnim?.from?.get(card.id);
    const visual = from ? interpolateCard(from, card, k) : card;
    out.set(card.id, {
      id: card.id,
      x: visual.x,
      y: visual.y,
      w: card.w,
      h: visual.h,
      rows: visual.drawRows ?? card.rows,
      rowTops: visual.drawRowTops ?? card.rowTops,
      rowHeights: visual.drawRowHeights ?? card.rowHeights,
      collapsed: card.collapsed,
      summary: card.summary,
    });
  }
  return out;
}

/**
 * Interpolate a card between `from` and `to` at progress `k` (0..1).
 * Detail rows clip to the animated height and fade smoothly.
 */
export function interpolateCard(from, to, k) {
  const t = clamp01(k);
  if (!from || t >= 1) return { ...to, drawRows: to.rows, drawRowTops: to.rowTops, drawRowHeights: to.rowHeights, rowAlpha: 1, animating: false };
  const e = easeOutCubic(t);
  const expanding = (to.rows?.length || 0) >= (from.rows?.length || 0);
  const rowAlpha = expanding
    ? ((to.rows?.length || 0) === (from.rows?.length || 0) ? 1 : clamp01((e - 0.1) / 0.9))
    : clamp01(1 - t * 1.45);
  return {
    ...to,
    x: lerp(from.x, to.x, e),
    y: lerp(from.y, to.y, e),
    h: lerp(from.h, to.h, e),
    drawRows: expanding ? to.rows : (from.rows || []),
    drawRowTops: expanding ? to.rowTops : (from.rowTops || []),
    drawRowHeights: expanding ? to.rowHeights : (from.rowHeights || []),
    rowAlpha,
    animating: true,
  };
}

/** Style parameters for rendering one link (dims dense bus trunks until hovered). */
export function linkDrawStyle(link, route, { hoverDevice = null, denseBus = false } = {}) {
  const touched = Boolean(hoverDevice && (link.source === hoverDevice || link.target === hoverDevice));
  const quietBus = Boolean(route?.bus && denseBus && !touched);
  const alpha = hoverDevice && !touched ? (quietBus ? 0.14 : 0.25) : link.dashed ? (quietBus ? 0.4 : 0.7) : (quietBus ? 0.5 : 0.92);
  const width = touched ? 2.6 : quietBus ? 1.4 : 1.8;
  return { touched, quietBus, alpha, width };
}

/**
 * Pure fold/expand tween controller (rAF/clock injected for DOM-free tests).
 * Rapid toggles seamlessly reverse mid-flight from the current visual frame.
 */
export function createFoldAnimator({ draw, onDone, raf, cancelRaf, now, isReducedMotion, duration = FOLD_ANIM_MS }) {
  let anim = null;
  return {
    get active() { return anim; },
    cancel(notify = false) {
      if (!anim) return;
      cancelRaf(anim.raf);
      anim = null;
      if (notify) onDone?.();
    },
    start(from) {
      this.cancel(false);
      if (!from || !from.size || isReducedMotion?.()) { draw(); return; }
      const current = { from, start: now(), duration, progress: 0, raf: 0 };
      anim = current;
      const step = (ts) => {
        if (anim !== current) return;
        current.progress = Math.min(1, Math.max(0, (ts - current.start) / current.duration));
        if (current.progress >= 1) { anim = null; onDone?.(); draw(); return; }
        draw();
        current.raf = raf(step);
      };
      current.raf = raf(step);
      draw();
    },
  };
}
