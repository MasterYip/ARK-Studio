// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Segmented lane labels for roadmap rows that host several sequential
// research lines (T-0857, D-0738). Each lane gets a label span over its
// temporal interval; its card sticks to the left rail edge while scrolled
// (same sticky pattern as the branch purpose badges) and scales with the
// canvas's transform-based zoom (T-0864). No imports, so the DOM-free layout
// tests and the fake-DOM view tests can exercise it directly.

export function diffKind(id, added, removed) {
  return added?.has(id) ? "added" : removed?.has(id) ? "removed" : "";
}

export function diffSig(hl) {
  if (!hl) return "";
  const part = (set) => (set?.size ? [...set].sort().join(",") : "");
  const parts = [part(hl.addedPointIds), part(hl.removedPointIds), part(hl.addedLaneIds), part(hl.removedLaneIds)];
  return parts.some(Boolean) ? parts.join("|") : "";
}

export function traceLineage(seedIds, edges) {
  const pointIds = new Set(seedIds), edgeIds = new Set();
  const inEdges = new Map(), outEdges = new Map();
  for (const edge of edges || []) {
    const fromId = edge.fromId || String(edge.id || "").split(">")[0];
    const toId = edge.toId || String(edge.id || "").split(">")[1];
    if (!inEdges.has(toId)) inEdges.set(toId, []);
    inEdges.get(toId).push({ ...edge, fromId, toId });
    if (!outEdges.has(fromId)) outEdges.set(fromId, []);
    outEdges.get(fromId).push({ ...edge, fromId, toId });
  }
  const up = [...seedIds], seenUp = new Set(seedIds);
  while (up.length) {
    const cur = up.pop();
    for (const edge of inEdges.get(cur) || []) {
      edgeIds.add(edge.id);
      if (!seenUp.has(edge.fromId)) { seenUp.add(edge.fromId); pointIds.add(edge.fromId); up.push(edge.fromId); }
    }
  }
  const down = [...seedIds], seenDown = new Set(seedIds);
  while (down.length) {
    const cur = down.pop();
    for (const edge of outEdges.get(cur) || []) {
      edgeIds.add(edge.id);
      if (!seenDown.has(edge.toId)) { seenDown.add(edge.toId); pointIds.add(edge.toId); down.push(edge.toId); }
    }
  }
  return { pointIds, edgeIds };
}

/** Rows from layoutRoadmap, with a fallback for simple layout fixtures. */
export function buildLaneRows(out) {
  if (Array.isArray(out.laneRows) && out.laneRows.length) return out.laneRows;
  return (out.lanes || []).map((lane, index) => ({
    index, y: lane.y, h: lane.h, shared: false, contentOffset: 0, labelHeight: 0,
    lanes: [lane], nowLane: lane,
  }));
}

/** Build the sticky span/pin/card elements for every lane on a shared row. */
export function laneLabelEntries(out, h, opts = {}) {
  const entries = [];
  const o = opts || {};
  const highlight = o.highlight || o;
  const stalledLabel = o.stalledLabel || "";
  const formatStalledHint = typeof o.formatStalledHint === "function" ? o.formatStalledHint : null;
  for (const row of buildLaneRows(out)) {
    if (!row.shared) continue;
    for (const lane of row.lanes) {
      if (!Number.isFinite(lane.labelLeft) || !Number.isFinite(lane.labelWidth)) continue;
      const subtitle = lane.subtitle || lane.question || "";
      const hint = lane.stalled && formatStalledHint ? formatStalledHint(lane) : "";
      const title = [lane.name, subtitle, hint].filter(Boolean).join(" — ");
      const diff = highlight?.addedLaneIds?.has(lane.id) ? " is-diff-added"
        : highlight?.removedLaneIds?.has(lane.id) ? " is-diff-removed" : "";
      const badge = lane.stalled && stalledLabel
        ? h("em", { class: "rm-stalled-badge", title: hint || stalledLabel }, stalledLabel)
        : null;
      const card = h("div", {
        class: `rm-lane-card${lane.stalled ? " is-stalled" : ""}${diff}`,
        "data-lane-id": lane.id, title,
        style: { "--rm": lane.color },
      },
      badge ? h("div", { class: "rm-lane-head" }, h("b", null, lane.name), badge) : h("b", null, lane.name),
      subtitle ? h("span", null, subtitle) : null);
      const pin = h("div", { class: "rm-lane-pin" }, card);
      const span = h("div", {
        class: "rm-lane-span", "data-lane-id": lane.id,
        style: { "--rm": lane.color },
      }, pin);
      entries.push({ lane, span, pin, card });
    }
  }
  return entries;
}

/** Apply the geometric scale to lane label spans (positions in viewport px). */
export function applyLaneLabelScale(entries, { scale, lanesWidth, transform }) {
  const cardMax = Math.max(48, lanesWidth - 1);
  for (const entry of entries) {
    const { lane, span, pin, card } = entry;
    const width = Math.min(lane.labelWidth, cardMax);
    span.style.left = `${lane.labelLeft * scale}px`;
    span.style.top = `${lane.labelTop * scale}px`;
    span.style.width = `${lane.labelWidth * scale}px`;
    span.style.height = `${lane.labelHeight * scale}px`;
    pin.style.left = "0px";
    pin.style.width = `${width * scale}px`;
    pin.style.height = `${lane.labelHeight * scale}px`;
    card.style.width = `${width}px`;
    card.style.transform = transform;
  }
}
