// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Layout of the Roadmap graph (graph-roadmap.js): pure, no DOM.
//
// Time runs left to right in up to MAX_BANDS date bands; inside a band a step
// stands right of the steps it comes from.  Each lane is one question; its
// side branches run below its main line.  The server suggests a size that
// grows slowly with the project and refuses only very large documents
// (store/roadmap.go: 40 lanes, 500 points, 6 side branches).
import { TIMELINE_FAMILY_HUES } from "./timeline-lanes-model.js";

export const COL_W = 128;
export const NOW_W = 250;
const TOP = 30, GAP = 5, FIRST = 22, MAX_BANDS = 8, LINE_H = 16, LABEL_H = 15;
const LABEL_UNITS = 8.6, LABEL_LINES = 4;

const unitsOf = (text) => [...text].reduce((sum, ch) => sum + (ch.charCodeAt(0) < 128 ? 0.56 : 1), 0);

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

function curve(a, b) {
  if (a.y === b.y) return `M${a.x} ${a.y}H${b.x}`;
  // Leave late: the line stays on its own row until just before the target.
  const r = Math.min(52, Math.max(24, (b.x - a.x) / 2)), mid = b.x - r;
  return `M${a.x} ${a.y}C${a.x + r} ${a.y} ${mid - 8} ${a.y} ${mid + 8} ${(a.y + b.y) / 2}S${b.x - 14} ${b.y} ${b.x} ${b.y}`;
}

/** @returns {{ width, height, nowX, bands, lanes, points, edges }} */
export function layoutRoadmap(doc) {
  const bands = dateBands(doc.points.map((point) => point.date));
  const points = new Map(doc.points.map((point) => [point.id, { ...point, branch: point.branch || 0, from: point.from || [] }]));
  const order = [...points.values()].sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
  // Column inside the band: after its inputs and after the row's last step.
  const nextFree = new Map(), placed = new Set();
  const place = (point) => {
    if (placed.has(point.id)) return;
    placed.add(point.id);
    for (const id of point.from) if (points.has(id)) place(points.get(id));
    point.band = bands.findIndex((band) => point.date <= band.to);
    const row = `${point.lane}:${point.branch}:${point.band}`;
    point.col = Math.max(nextFree.get(row) || 0,
      ...point.from.map((id) => points.get(id)).filter((p) => p?.band === point.band).map((p) => p.col + 1));
    nextFree.set(row, point.col + 1);
  };
  order.forEach(place);
  for (const point of order) point.lines = wrapText(point.label, LABEL_UNITS, LABEL_LINES);
  let x = 0;
  bands.forEach((band, i) => {
    band.x = x;
    x += COL_W * (1 + Math.max(0, ...order.filter((point) => point.band === i).map((point) => point.col)));
  });
  const nowX = x + 14;

  let y = TOP;
  const lanes = doc.lanes.map((lane, i) => {
    const own = order.filter((point) => point.lane === lane.id);
    // Each row (main line, side branches) is as high as its longest label.
    const rows = [];
    let used = 0;
    for (let r = 0; r <= Math.max(0, ...own.map((point) => point.branch)); r += 1) {
      rows.push(used + FIRST);
      used += FIRST + 14 + LABEL_H * Math.max(1, ...own.filter((point) => point.branch === r).map((point) => point.lines.length));
    }
    const text = 18 * wrapText(lane.name, 11).length + LINE_H * wrapText(lane.question, 13).length;
    const now = LINE_H * ((lane.now ? wrapText(lane.now, 16).length : 0) + (lane.next ? wrapText(lane.next, 16).length : 0) + 1);
    const out = { ...lane, color: TIMELINE_FAMILY_HUES[i % TIMELINE_FAMILY_HUES.length], y, h: Math.max(used, text + 16, now + 2), rows };
    y += out.h + GAP;
    return out;
  });
  const laneOf = new Map(lanes.map((lane) => [lane.id, lane]));
  for (const point of order) {
    const lane = laneOf.get(point.lane);
    point.x = bands[point.band].x + point.col * COL_W + 22;
    point.y = lane.y + lane.rows[point.branch];
    point.color = lane.color;
  }
  for (const lane of lanes) {
    const main = order.filter((point) => point.lane === lane.id && !point.branch).sort((a, b) => a.x - b.x);
    lane.last = main.length ? { x: main.at(-1).x, y: main.at(-1).y } : null;
  }
  const edges = order.flatMap((to) => to.from.filter((id) => points.has(id)).map((id) => {
    const from = points.get(id), same = from.lane === to.lane;
    return {
      id: `${id}>${to.id}`, d: curve(from, to), color: from.color,
      main: same && !from.branch && !to.branch, linked: (to.linked || []).includes(id),
    };
  }));
  return { width: nowX + NOW_W, height: y, nowX, bands, lanes, points: order, edges };
}
