// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Layout of the Roadmap graph (graph-roadmap.js): pure, no DOM.
//
// Time runs left to right in up to MAX_BANDS date bands; inside a band a step
// stands right of the steps it comes from. Each lane is a research line whose
// horizontal rows act as spatial tracks: row 0 is the main line and rows >= 1
// hold derived side branches (reusing free tracks when time spans do not
// overlap). Derived branches inherit an analogous hue from their parent line
// or branch, carry a start-of-branch purpose badge, fork early and merge late.
import { TIMELINE_FAMILY_HUES } from "./timeline-lanes-model.js";

export const COL_W = 128;
export const NOW_W = 250;
export const DEFAULT_ROADMAP_STALLED_DAYS = 14;
const TOP = 30, GAP = 5, FIRST = 22, MAX_BANDS = 8, LINE_H = 16, LABEL_H = 15;
const LABEL_UNITS = 8.6, LABEL_LINES = 4, BRANCH_TAG_H = 26, LANE_TAG_H = 52;
const LANE_RAIL_W = 182, LANE_CARD_CHROME_W = 23, LANE_TITLE_H = 18, LANE_CARD_PAD_V = 16;
const LANE_TITLE_UNITS = 11, LANE_SUB_UNITS = 13;
const ISO_DATE_RE = /^\d{4}-\d{2}-\d{2}$/;

function isoDate(value) {
  const raw = String(value || "").trim().slice(0, 10);
  return ISO_DATE_RE.test(raw) ? raw : "";
}

function parseUtcDate(value) {
  const s = isoDate(value);
  if (!s) return NaN;
  const [y, m, d] = s.split("-").map(Number);
  const ms = Date.UTC(y, m - 1, d);
  const dt = new Date(ms);
  if (dt.getUTCFullYear() !== y || dt.getUTCMonth() !== m - 1 || dt.getUTCDate() !== d) return NaN;
  return ms;
}

/** Whole UTC calendar days from `fromDate` to `toDate` (0 on invalid dates). */
export function daysBetweenDates(fromDate, toDate) {
  const a = parseUtcDate(fromDate), b = parseUtcDate(toDate);
  if (!Number.isFinite(a) || !Number.isFinite(b)) return 0;
  return Math.round((b - a) / 86400000);
}

const unitsOf = (text) => [...text].reduce((sum, ch) => sum + (ch.charCodeAt(0) < 128 ? 0.56 : 1), 0);

function wrappedLineCount(text, units) {
  if (!text) return 0;
  return wrapText(text, units).reduce((count, line) => count + Math.max(1, Math.ceil(unitsOf(line) / (units + 1))), 0);
}

function laneLabelNeedH(name, subtitle, cardWidth = LANE_RAIL_W - 1) {
  const stdInner = LANE_RAIL_W - 1 - LANE_CARD_CHROME_W;
  const width = Number.isFinite(cardWidth) ? cardWidth : LANE_RAIL_W - 1;
  const inner = Math.max(24, Math.min(LANE_RAIL_W - 1, width) - LANE_CARD_CHROME_W);
  const ratio = inner / stdInner;
  const titleLines = Math.max(1, wrappedLineCount(name, Math.max(1, LANE_TITLE_UNITS * ratio)));
  const subLines = wrappedLineCount(subtitle, Math.max(1.5, LANE_SUB_UNITS * ratio));
  return LANE_TITLE_H * titleLines + LINE_H * subLines + LANE_CARD_PAD_V;
}

/** Break text into lines of about `units` CJK characters, words kept whole. */
export function wrapText(text, units, maxLines = Infinity) {
  const lines = [""];
  let used = 0;
  for (const token of String(text || "").match(/[\x21-\x7e]+|[\s\S]/gu) || []) {
    const width = unitsOf(token);
    if (used && used + width > units && !/^[，。、：；）！？]$/.test(token)) { lines.push(""); used = 0; }
    if (!used && /^\s$/.test(token)) continue;
    lines[lines.length - 1] += token;
    used += width;
  }
  if (lines.length <= maxLines) return lines.map((line) => line.trimEnd());
  const kept = lines.slice(0, maxLines);
  kept[maxLines - 1] = `${kept[maxLines - 1].trimEnd()}…`;
  return kept;
}

/** Date bands: one per date, the sparsest neighbours merged down to `max`. */
export function dateBands(dates, max = MAX_BANDS) {
  const bands = [];
  for (const date of [...dates].sort()) {
    if (bands.at(-1)?.to === date) bands.at(-1).count += 1;
    else bands.push({ from: date, to: date, count: 1 });
  }
  while (bands.length > max) {
    let best = 0;
    for (let i = 1; i < bands.length - 1; i += 1) {
      if (bands[i].count + bands[i + 1].count < bands[best].count + bands[best + 1].count) best = i;
    }
    const [a, b] = bands.splice(best, 2);
    bands.splice(best, 0, { from: a.from, to: b.to, count: a.count + b.count });
  }
  return bands;
}

function hexToHsl(hex) {
  const raw = String(hex || "#3b82f6").replace(/^#/, "");
  const full = raw.length === 3 ? raw.split("").map((c) => c + c).join("") : raw.padEnd(6, "0").slice(0, 6);
  const r = parseInt(full.slice(0, 2), 16) / 255;
  const g = parseInt(full.slice(2, 4), 16) / 255;
  const b = parseInt(full.slice(4, 6), 16) / 255;
  const max = Math.max(r, g, b), min = Math.min(r, g, b), d = max - min;
  const l = (max + min) / 2;
  if (d === 0) return [0, 0, l];
  const s = l > 0.5 ? d / (2 - max - min) : d / (max + min);
  let h = 0;
  if (max === r) h = ((g - b) / d + (g < b ? 6 : 0)) / 6;
  else if (max === g) h = ((b - r) / d + 2) / 6;
  else h = ((r - g) / d + 4) / 6;
  return [h * 360, s, l];
}

function hslToHex(h, s, l) {
  const hue = ((h % 360) + 360) % 360 / 360;
  const sat = Math.max(0.28, Math.min(0.88, s));
  const lig = Math.max(0.36, Math.min(0.62, l));
  const q = lig < 0.5 ? lig * (1 + sat) : lig + sat - lig * sat;
  const p = 2 * lig - q;
  const ch = (t) => {
    let x = t;
    if (x < 0) x += 1;
    if (x > 1) x -= 1;
    if (x < 1 / 6) return p + (q - p) * 6 * x;
    if (x < 1 / 2) return q;
    if (x < 2 / 3) return p + (q - p) * (2 / 3 - x) * 6;
    return p;
  };
  const byte = (v) => Math.round(Math.max(0, Math.min(1, v)) * 255).toString(16).padStart(2, "0");
  return `#${byte(ch(hue + 1 / 3))}${byte(ch(hue))}${byte(ch(hue - 1 / 3))}`;
}

const HUE_OFFSETS = [14, -14, 24, -24, 34, -34];

/** Derive an analogous branch color from a parent line/branch hex color. */
export function deriveBranchColor(baseHex, depth = 1, siblingIndex = 0) {
  const [h, s, l] = hexToHsl(baseHex);
  const scale = depth > 1 ? 0.65 : 1;
  const dh = HUE_OFFSETS[Math.abs(siblingIndex) % HUE_OFFSETS.length] * scale;
  const dl = (siblingIndex % 2 === 0 ? 0.04 : -0.04) + (depth > 1 ? 0.03 : 0);
  const ds = depth > 1 ? -0.06 : -0.03;
  return hslToHex(h + dh, s + ds, l + dl);
}

/** Collect upstream ancestors and downstream descendants for hover/click trace. */
export function collectLineage(pointId, points, edges) {
  const pointIds = new Set(), edgeIds = new Set();
  if (!pointId) return { pointIds, edgeIds };
  const inEdges = new Map(), outEdges = new Map();
  for (const edge of edges || []) {
    if (!inEdges.has(edge.toId)) inEdges.set(edge.toId, []);
    inEdges.get(edge.toId).push(edge);
    if (!outEdges.has(edge.fromId)) outEdges.set(edge.fromId, []);
    outEdges.get(edge.fromId).push(edge);
  }
  const hasPoint = (points || []).some((p) => p.id === pointId);
  if (!hasPoint) return { pointIds, edgeIds };
  pointIds.add(pointId);
  const up = [pointId];
  while (up.length) {
    const cur = up.pop();
    for (const edge of inEdges.get(cur) || []) {
      edgeIds.add(edge.id);
      if (!pointIds.has(edge.fromId)) { pointIds.add(edge.fromId); up.push(edge.fromId); }
    }
  }
  const down = [pointId];
  const seenDown = new Set([pointId]);
  while (down.length) {
    const cur = down.pop();
    for (const edge of outEdges.get(cur) || []) {
      edgeIds.add(edge.id);
      if (!seenDown.has(edge.toId)) { seenDown.add(edge.toId); pointIds.add(edge.toId); down.push(edge.toId); }
    }
  }
  return { pointIds, edgeIds };
}

function edgeKindOf(from, to) {
  if (from.lane !== to.lane) return "cross";
  if (from.y === to.y) return "straight";
  return to.y > from.y ? "fork" : "merge";
}

function curve(a, b, kind) {
  if (kind === "straight" || a.y === b.y) return `M${a.x} ${a.y}H${b.x}`;
  const dx = Math.max(24, b.x - a.x);
  if (kind === "fork") {
    // Leave early: drop right after the fork point into the branch track.
    const bend = Math.min(64, Math.max(28, dx * 0.55));
    const endX = Math.min(b.x, a.x + bend);
    const c1x = a.x + (endX - a.x) * 0.52;
    const c2x = a.x + (endX - a.x) * 0.48;
    const base = `M${a.x} ${a.y}C${c1x} ${a.y} ${c2x} ${b.y} ${endX} ${b.y}`;
    return endX < b.x ? `${base}H${b.x}` : base;
  }
  if (kind === "merge") {
    // Leave late: travel along the branch track until just before the merge point.
    const bend = Math.min(64, Math.max(28, dx * 0.55));
    const startX = Math.max(a.x, b.x - bend);
    const c1x = startX + (b.x - startX) * 0.52;
    const c2x = startX + (b.x - startX) * 0.48;
    const prefix = startX > a.x ? `M${a.x} ${a.y}H${startX}` : `M${a.x} ${a.y}`;
    return `${prefix}C${c1x} ${a.y} ${c2x} ${b.y} ${b.x} ${b.y}`;
  }
  // Cross-line convergence: smooth full-span S-curve.
  const r = Math.min(92, Math.max(36, dx * 0.45));
  return `M${a.x} ${a.y}C${a.x + r} ${a.y} ${b.x - r} ${b.y} ${b.x} ${b.y}`;
}

function branchKeyOf(point) {
  const id = String(point.branch_id || "").trim();
  if (id) return `id:${id}`;
  const name = String(point.branch_name || "").trim();
  if (name && (point.branch || 0) > 0) return `name:${name}`;
  if ((point.branch || 0) > 0) return `slot:${point.branch}`;
  if (name) return `name:${name}`;
  return "";
}

function placePoints(order, points, bands, rowKeyOf) {
  const nextFree = new Map(), placed = new Set();
  const place = (point) => {
    if (placed.has(point.id)) return;
    placed.add(point.id);
    for (const id of point.from) if (points.has(id)) place(points.get(id));
    point.band = bands.findIndex((band) => point.date <= band.to);
    const row = rowKeyOf(point);
    point.col = Math.max(nextFree.get(row) || 0,
      ...point.from.map((id) => points.get(id)).filter((p) => p?.band === point.band).map((p) => p.col + 1));
    nextFree.set(row, point.col + 1);
  };
  order.forEach(place);
}

/**
 * Pack lanes into vertical row tracks by temporal interval: a finished lane
 * releases its row at endX, while an active lane (active=true, running to
 * NOW) holds its row to the right edge. Greedy interval packing returns one
 * row index per input span; ties keep input order, so layout is deterministic.
 */
export function packLaneRows(spans) {
  const entries = (spans || []).map((span, index) => ({
    index,
    start: Number.isFinite(span?.startX) ? span.startX : 0,
    end: span?.active ? Number.POSITIVE_INFINITY
      : Number.isFinite(span?.endX) ? span.endX : Number.POSITIVE_INFINITY,
  })).sort((a, b) => (a.start - b.start) || (a.index - b.index));
  const rows = [];
  const result = new Array(entries.length).fill(0);
  for (const entry of entries) {
    let row = 0;
    while (row < rows.length && !rows[row].every((other) => entry.start > other.end)) row += 1;
    if (row === rows.length) rows.push([]);
    rows[row].push(entry);
    result[entry.index] = row;
  }
  return result;
}

/** @returns {{ width, height, nowX, referenceDate, bands, lanes, laneRows, points, edges, branches, tails, stops }} */
export function layoutRoadmap(doc, opts = {}) {
  const stalledThreshold = Number.isFinite(Number(opts?.stalledDays)) && Number(opts.stalledDays) > 0
    ? Number(opts.stalledDays)
    : DEFAULT_ROADMAP_STALLED_DAYS;
  const bands = dateBands((doc.points || []).map((point) => point.date));
  const points = new Map((doc.points || []).map((point) => {
    const from = point.from || [];
    const isMerge = point.kind === "merge" || from.length >= 2;
    return [point.id, {
      ...point,
      branch: point.branch || 0,
      from,
      isMerge,
      displayKind: isMerge ? "merge" : point.kind,
      branchKey: branchKeyOf(point),
    }];
  }));
  const order = [...points.values()].sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
  const latestPointDate = order.reduce((max, p) => {
    const d = isoDate(p.date);
    return d && (!max || d > max) ? d : max;
  }, "");
  const docUpdated = isoDate(doc?.updated_at);
  const optRef = isoDate(opts?.referenceDate);
  const refDate = optRef
    || (docUpdated && latestPointDate ? (docUpdated >= latestPointDate ? docUpdated : latestPointDate) : (docUpdated || latestPointDate));

  // Pass 1: preliminary placement by logical branch to discover temporal spans.
  placePoints(order, points, bands, (p) => `${p.lane}:${p.branchKey || "main"}:${p.band}`);
  const bandOffsets = [];
  let prelimCol = 0;
  bands.forEach((_, i) => {
    bandOffsets.push(prelimCol);
    prelimCol += 1 + Math.max(0, ...order.filter((p) => p.band === i).map((p) => p.col));
  });
  const globalColOf = (p) => bandOffsets[p.band] + p.col;

  // Outgoing adjacency for merge/fork inference.
  const outgoing = new Map();
  for (const p of order) {
    for (const fid of p.from) {
      if (!points.has(fid)) continue;
      if (!outgoing.has(fid)) outgoing.set(fid, []);
      outgoing.get(fid).push(p);
    }
  }

  // Pass 2: group side branches per lane, pack named branches into free spatial
  // tracks, and derive family-related colors.
  const laneMeta = new Map((doc.lanes || []).map((lane, i) => [lane.id, {
    baseColor: TIMELINE_FAMILY_HUES[i % TIMELINE_FAMILY_HUES.length],
    branchMeta: new Map((lane.branches || []).map((b) => [b.id, b])),
  }]));

  const branchGroupsByLane = new Map();
  for (const lane of doc.lanes || []) {
    const meta = laneMeta.get(lane.id);
    const own = order.filter((p) => p.lane === lane.id);
    const groupsMap = new Map();
    for (const p of own) {
      if (!p.branchKey) { p.track = 0; continue; }
      if (!groupsMap.has(p.branchKey)) {
        const rawId = p.branchKey.startsWith("id:") ? p.branchKey.slice(3)
          : p.branchKey.startsWith("name:") ? p.branchKey.slice(5) : p.branchKey;
        const bm = meta.branchMeta.get(rawId) || null;
        groupsMap.set(p.branchKey, {
          key: p.branchKey,
          id: rawId,
          laneId: lane.id,
          named: !p.branchKey.startsWith("slot:"),
          name: bm?.name || "",
          purpose: bm?.purpose || "",
          explicitStatus: bm?.status || "",
          explicitStalled: Boolean(bm?.stalled),
          explicitStalledDays: Number(bm?.stalled_days || bm?.stalledDays) || 0,
          parentId: bm?.parent || "",
          explicitBranch: p.branch || 0,
          points: [],
        });
      }
      const g = groupsMap.get(p.branchKey);
      g.points.push(p);
      if (!g.name && p.branch_name) g.name = p.branch_name;
      if (!g.purpose && p.branch_purpose) g.purpose = p.branch_purpose;
      if (g.name || g.purpose) g.named = true;
      if (p.branch_status) g.explicitStatus = p.branch_status;
      if (p.branch_stalled) g.explicitStalled = true;
      if (!g.explicitBranch && p.branch) g.explicitBranch = p.branch;
    }

    const groups = [...groupsMap.values()];
    const byBranchId = new Map(groups.map((g) => [g.id, g]));
    // Infer parent branch for color kinship, status, and temporal interval.
    for (const g of groups) {
      g.points.sort((a, b) => globalColOf(a) - globalColOf(b));
      const first = g.points[0], last = g.points.at(-1);
      g.minCol = globalColOf(first);
      g.maxCol = globalColOf(last);
      if (!g.parentId) {
        for (const fid of first.from) {
          const parentPt = points.get(fid);
          if (parentPt && parentPt.lane === lane.id && parentPt.branchKey && parentPt.branchKey !== g.key) {
            const pg = groupsMap.get(parentPt.branchKey);
            if (pg) { g.parentId = pg.id; break; }
          }
        }
      }
      // Extend span to intra-lane merge target column and detect convergence.
      let mergeEndCol = g.maxCol;
      let feedsConvergence = false;
      g.mergeTargetIds = [];
      for (const p of g.points) {
        for (const to of outgoing.get(p.id) || []) {
          if (to.lane !== lane.id) { feedsConvergence = true; continue; }
          if (to.branchKey === g.key) continue;
          const toParentBranch = g.parentId && (to.branchKey === `id:${g.parentId}` || to.branchKey === `name:${g.parentId}`);
          if (to.isMerge || !to.branchKey || toParentBranch) {
            feedsConvergence = true;
            mergeEndCol = Math.max(mergeEndCol, globalColOf(to));
            g.mergeTargetIds.push(to.id);
          }
        }
      }
      g.spanEndCol = mergeEndCol;
      g.status = g.explicitStatus || (last.kind === "fail" ? "dropped" : feedsConvergence ? "merged" : "active");
      const branchLastDate = isoDate(last?.date);
      const branchIdleDays = branchLastDate && refDate ? Math.max(0, daysBetweenDates(branchLastDate, refDate)) : 0;
      const branchStalled = g.status === "active" && (g.explicitStalled || branchIdleDays >= stalledThreshold);
      g.lastDate = branchLastDate;
      g.idleDays = branchIdleDays;
      g.stalled = branchStalled;
      g.stalledDays = branchStalled ? (g.explicitStalledDays || branchIdleDays || stalledThreshold) : 0;
    }

    // Reserve fixed tracks for legacy unnamed slot branches.
    const occupied = new Map(); // track -> [{ lo, hi }]
    const reserve = (track, lo, hi) => {
      if (!occupied.has(track)) occupied.set(track, []);
      occupied.get(track).push({ lo, hi });
    };
    const fits = (track, lo, hi) => !(occupied.get(track) || []).some((seg) => lo <= seg.hi && hi >= seg.lo);
    const trackEndCol = (g) => (g.status === "active"
      ? Number.POSITIVE_INFINITY
      : g.spanEndCol > g.maxCol ? g.spanEndCol : g.maxCol + 0.5);

    for (const g of groups) {
      if (!g.named) {
        g.track = Math.max(1, g.explicitBranch || 1);
        reserve(g.track, g.minCol, trackEndCol(g));
      }
    }
    const namedGroups = groups.filter((g) => g.named)
      .sort((a, b) => (a.minCol - b.minCol) || (a.explicitBranch - b.explicitBranch) || a.id.localeCompare(b.id));
    for (const g of namedGroups) {
      const lo = g.minCol;
      const hi = trackEndCol(g);
      let track = 1;
      while (!fits(track, lo, hi)) track += 1;
      g.track = track;
      reserve(track, lo, hi);
    }

    // Derive kinship colors (depth + sibling index under parent).
    const siblingCount = new Map();
    const resolveColor = (g, visiting = new Set()) => {
      if (g.color) return g.color;
      if (!g.parentId || g.parentId === lane.id || !byBranchId.has(g.parentId) || visiting.has(g.id)) {
        const idx = siblingCount.get(lane.id) || 0;
        siblingCount.set(lane.id, idx + 1);
        g.depth = 1;
        g.color = deriveBranchColor(meta.baseColor, 1, idx);
        return g.color;
      }
      visiting.add(g.id);
      const parent = byBranchId.get(g.parentId);
      const parentColor = resolveColor(parent, visiting);
      const idx = siblingCount.get(parent.id) || 0;
      siblingCount.set(parent.id, idx + 1);
      g.depth = (parent.depth || 1) + 1;
      g.color = deriveBranchColor(parentColor, g.depth, idx);
      return g.color;
    };
    for (const g of groups) {
      resolveColor(g);
      for (const p of g.points) {
        p.track = g.track;
        p.branchColor = g.color;
        p.branchLabel = g.name || g.purpose || "";
        p.branchPurposeText = g.purpose || "";
      }
    }
    branchGroupsByLane.set(lane.id, groups);
  }

  // Local vertical layout per lane, then pack lanes into shared row tracks by
  // date interval: a final merge/stop releases the row, an active line holds it
  // to NOW. Columns on a shared row are allocated sequentially after packing.
  for (const point of order) point.lines = wrapText(point.label, LABEL_UNITS, LABEL_LINES);
  const dateValues = [...new Set(order.map((point) => point.date))].sort();
  const dateRank = new Map(dateValues.map((date, i) => [date, i]));
  const dateEnd = dateValues.length;
  const laneDrafts = (doc.lanes || []).map((lane, i) => {
    const own = order.filter((point) => point.lane === lane.id);
    const groups = branchGroupsByLane.get(lane.id) || [];
    const tracksWithBadge = new Set(groups.filter((g) => g.named && (g.name || g.purpose)).map((g) => g.track));
    const maxTrack = Math.max(0, ...own.map((point) => point.track));
    const rows = [];
    let used = 0;
    for (let r = 0; r <= maxTrack; r += 1) {
      if (tracksWithBadge.has(r)) used += BRANCH_TAG_H;
      rows.push(used + FIRST);
      used += FIRST + 14 + LABEL_H * Math.max(1, ...own.filter((point) => point.track === r).map((point) => point.lines.length));
    }
    const subtitle = lane.purpose || lane.question || "";
    const now = LINE_H * ((lane.now ? wrapText(lane.now, 16).length : 0) + (lane.next ? wrapText(lane.next, 16).length : 0) + 1);
    const ownSorted = [...own].sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
    let startTime = 0, endTime = dateEnd, active = true;
    if (ownSorted.length) {
      const first = ownSorted[0], last = ownSorted.at(-1);
      let mergeTargetTime = 0;
      for (const p of ownSorted) {
        for (const to of outgoing.get(p.id) || []) {
          if (to.lane !== lane.id && (to.isMerge || to.kind === "merge")) {
            mergeTargetTime = Math.max(mergeTargetTime, dateRank.get(to.date));
          }
        }
      }
      const atEnd = ownSorted.filter((p) => p.date === last.date);
      const mergesOut = atEnd.some((p) => (outgoing.get(p.id) || []).some((to) => to.isMerge || to.kind === "merge"));
      const terminal = last.isMerge || last.kind === "merge" || last.kind === "fail"
        || last.branchStatus === "merged" || last.branchStatus === "dropped" || mergesOut;
      const activeBranch = groups.some((g) => (g.status || "active") === "active");
      active = activeBranch || !terminal;
      startTime = dateRank.get(first.date);
      endTime = active ? dateEnd : Math.max(dateRank.get(last.date), mergeTargetTime);
    }
    const lastDate = isoDate(ownSorted.at(-1)?.date);
    const idleDays = lastDate && refDate ? Math.max(0, daysBetweenDates(lastDate, refDate)) : 0;
    const stalled = Boolean(active) && (Boolean(lane.stalled) || idleDays >= stalledThreshold);
    const stalledDays = stalled ? (Number(lane.stalled_days || lane.stalledDays) || idleDays || stalledThreshold) : 0;
    const text = laneLabelNeedH(lane.name, subtitle) + (stalled ? 22 : 0);
    return {
      lane, i, own, groups, rows, used, now, needH: Math.max(used, text, now + 2),
      subtitle, startTime, endTime, active, lastDate, idleDays, stalled, stalledDays,
    };
  });

  const rowIndices = packLaneRows(laneDrafts.map((d) => ({ startX: d.startTime, endX: d.endTime, active: d.active })));
  const rowGroups = [];
  laneDrafts.forEach((draft, i) => {
    draft.row = rowIndices[i];
    (rowGroups[draft.row] ||= []).push(draft);
  });
  const laneRows = [];
  const lanes = laneDrafts.map(() => null);
  for (const group of rowGroups) {
    const index = laneRows.length;
    const shared = group.length > 1;
    const row = { index, y: 0, h: 0, shared, contentOffset: 0, labelHeight: 0, lanes: [], nowLane: null };
    for (const d of group) {
      const lane = {
        ...d.lane,
        subtitle: d.subtitle,
        color: TIMELINE_FAMILY_HUES[d.i % TIMELINE_FAMILY_HUES.length],
        y: 0, h: 0,
        rows: d.rows,
        row: index,
        rowCount: group.length,
        shared,
        contentOffset: 0,
        startX: 0,
        endX: 0,
        active: d.active,
        lastDate: d.lastDate,
        idleDays: d.idleDays,
        stalled: d.stalled,
        stalledDays: d.stalledDays,
        labelTop: 0,
        labelHeight: 0,
        nowRelevant: false,
      };
      row.lanes.push(lane);
      lanes[d.i] = lane;
    }
    laneRows.push(row);
  }

  // Pass 3: final topological placement on packed (shared row, track, band)
  // rows, so sequential lines on one row never share a column.
  const laneRowOf = new Map(lanes.map((lane) => [lane.id, lane.row]));
  placePoints(order, points, bands, (p) => `${laneRowOf.get(p.lane)}:${p.track}:${p.band}`);
  let x = 0;
  bands.forEach((band, i) => {
    band.x = x;
    x += COL_W * (1 + Math.max(0, ...order.filter((point) => point.band === i).map((point) => point.col)));
  });
  const nowX = x + 14;
  for (const point of order) point.x = bands[point.band].x + point.col * COL_W + 22;

  for (const lane of lanes) {
    const ownSorted = order.filter((point) => point.lane === lane.id)
      .sort((a, b) => (a.x - b.x) || (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
    if (!ownSorted.length) {
      lane.startX = 0;
      lane.endX = nowX;
      continue;
    }
    const first = ownSorted[0], last = ownSorted.at(-1);
    let mergeTargetX = 0;
    for (const p of ownSorted) {
      for (const to of outgoing.get(p.id) || []) {
        if (to.lane !== lane.id && (to.isMerge || to.kind === "merge")) mergeTargetX = Math.max(mergeTargetX, to.x);
      }
    }
    lane.startX = first.x;
    lane.endX = lane.active ? nowX : Math.max(last.x, mergeTargetX);
  }
  for (const row of laneRows) {
    const activeLane = row.lanes.find((lane) => lane.active);
    row.nowLane = activeLane || row.lanes.reduce((best, lane) => (!best || lane.endX > best.endX ? lane : best), null);
    for (const lane of row.lanes) lane.nowRelevant = lane === row.nowLane;
  }

  // Segmented left-rail label spans on shared rows: each lane's label sits at
  // its temporal start and stops before the next lane on the same row.
  for (const row of laneRows) {
    const ordered = [...row.lanes].sort((a, b) => (a.startX - b.startX) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
    ordered.forEach((lane, i) => {
      const next = ordered[i + 1];
      lane.labelLeft = Math.max(4, lane.startX - 12);
      const maxRight = next ? next.startX - 12 : nowX - 6;
      const naturalRight = lane.active ? nowX - 6 : lane.endX + COL_W - 12;
      const right = Math.max(lane.labelLeft + 48, Math.min(naturalRight, maxRight, nowX - 6));
      lane.labelWidth = Math.max(48, right - lane.labelLeft);
    });
  }

  // Finalize vertical row geometry after labelWidth is known so shared-row
  // sticky lane titles wrap cleanly at full or narrow segment widths.
  let y = TOP;
  rowGroups.forEach((group, index) => {
    const row = laneRows[index];
    const labelHeight = row.shared
      ? Math.max(LANE_TAG_H, ...row.lanes.map((lane) => laneLabelNeedH(lane.name, lane.subtitle, lane.labelWidth)))
      : 0;
    const h = row.shared
      ? Math.max(labelHeight + Math.max(...group.map((d) => d.used)), Math.max(...group.map((d) => d.now + 2)))
      : Math.max(...group.map((d) => d.needH));
    row.y = y;
    row.h = h;
    row.contentOffset = labelHeight;
    row.labelHeight = labelHeight;
    for (const lane of row.lanes) {
      lane.y = y;
      lane.h = h;
      lane.contentOffset = labelHeight;
      lane.labelTop = y;
      lane.labelHeight = labelHeight;
    }
    y += h + GAP;
  });

  const laneOf = new Map(lanes.map((lane) => [lane.id, lane]));
  for (const point of order) {
    const lane = laneOf.get(point.lane);
    point.y = lane.y + lane.contentOffset + lane.rows[point.track];
    point.color = point.track > 0 && point.branchColor ? point.branchColor : lane.color;
  }
  for (const lane of lanes) {
    const main = order.filter((point) => point.lane === lane.id && point.track === 0).sort((a, b) => a.x - b.x);
    lane.last = main.length ? { x: main.at(-1).x, y: main.at(-1).y } : null;
  }

  // Finalize branch segments, statuses, sticky-badge spans, active tails, and stop bars.
  const branches = [], tails = [], stops = [];
  for (const lane of lanes) {
    const groups = branchGroupsByLane.get(lane.id) || [];
    const topY = lane.y + lane.contentOffset;
    const byTrack = new Map();
    for (const g of groups) {
      g.points.sort((a, b) => a.x - b.x);
      const first = g.points[0], last = g.points.at(-1);
      const status = g.status || "active";
      const mergeXs = (g.mergeTargetIds || []).map((id) => points.get(id)?.x).filter((v) => Number.isFinite(v));
      const seg = {
        id: g.id,
        key: g.key,
        laneId: lane.id,
        track: g.track,
        named: g.named,
        name: g.name,
        purpose: g.purpose,
        status,
        lastDate: g.lastDate,
        idleDays: g.idleDays,
        stalled: g.stalled,
        stalledDays: g.stalledDays,
        color: g.color,
        depth: g.depth || 1,
        parentId: g.parentId || lane.id,
        firstPointId: first.id,
        lastPointId: last.id,
        pointIds: g.points.map((p) => p.id),
        startX: first.x,
        endX: last.x,
        mergeX: mergeXs.length ? Math.max(...mergeXs) : null,
        y: topY + lane.rows[g.track],
        tagY: topY + lane.rows[g.track] - FIRST - BRANCH_TAG_H + 5,
      };
      for (const p of g.points) {
        p.branchStatus = status;
        p.branchStalled = g.stalled;
        p.branchStalledDays = g.stalledDays;
        p.branchLastDate = g.lastDate;
      }
      if (!byTrack.has(g.track)) byTrack.set(g.track, []);
      byTrack.get(g.track).push(seg);
      branches.push(seg);
      if (status === "active") {
        tails.push({
          id: `${lane.id}:${g.id}`, laneId: lane.id, branchId: g.id,
          fromX: last.x, toX: nowX + 6, y: seg.y, color: seg.color,
          stalled: g.stalled, stalledDays: g.stalledDays, lastDate: g.lastDate,
        });
      } else if (status === "dropped") {
        stops.push({ id: `${lane.id}:${g.id}`, laneId: lane.id, branchId: g.id, x: last.x + 18, y: seg.y, color: seg.color });
      }
    }
    // Compute non-overlapping horizontal spans for sticky start-of-branch purpose badges.
    for (const trackSegs of byTrack.values()) {
      trackSegs.sort((a, b) => a.startX - b.startX);
      for (let i = 0; i < trackSegs.length; i += 1) {
        const seg = trackSegs[i];
        const nextSeg = trackSegs[i + 1];
        const spanLeft = Math.max(4, seg.startX - 12);
        const naturalRight = seg.status === "active"
          ? nowX - 6
          : seg.mergeX
            ? Math.max(spanLeft + 140, seg.mergeX - 18)
            : Math.max(seg.endX + COL_W - 14, seg.startX + 200);
        const maxRight = nextSeg ? Math.max(spanLeft + 96, nextSeg.startX - 24) : nowX - 6;
        seg.spanLeft = spanLeft;
        seg.spanWidth = Math.max(96, Math.min(naturalRight, maxRight) - spanLeft);
      }
    }
  }

  const edges = order.flatMap((to) => to.from.filter((id) => points.has(id)).map((id) => {
    const from = points.get(id), same = from.lane === to.lane;
    const kind = edgeKindOf(from, to);
    return {
      id: `${id}>${to.id}`,
      fromId: id,
      toId: to.id,
      kind,
      d: curve(from, to, kind),
      color: kind === "fork" ? to.color : from.color,
      main: same && from.track === 0 && to.track === 0,
      cross: !same,
      isMergeIn: to.isMerge,
      linked: (to.linked || []).includes(id),
    };
  }));
  return { width: nowX + NOW_W, height: y, nowX, referenceDate: refDate, bands, lanes, laneRows, points: order, edges, branches, tails, stops };
}
