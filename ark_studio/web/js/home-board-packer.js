// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure adaptive row-packing and vertical compaction for the Home widget board
// (T-0873 / D-0749). Splits active widgets into upper (above feed), exclusive
// full-width feed band, and lower (below feed) zones, compacts vertical gaps
// to zero, auto-fills leftover horizontal space when siblings are hidden, and
// wraps rows whose minPxWidth sum exceeds the live board container width.

export const PACKER_COLUMNS = 12;
export const PACKER_MAX_ROWS = 400;

const clampInt = (value, min, max) => Math.max(min, Math.min(max, value));

/** Pixel width occupied by `cols` columns in a 12-column grid of `containerWidth`. */
export function columnsPixelWidth(cols, containerWidth, gap = 12) {
  const width = Math.max(0, Number(containerWidth) || 0);
  if (!width) return 0;
  const colPx = (width - gap * (PACKER_COLUMNS - 1)) / PACKER_COLUMNS;
  return Math.max(0, cols * colPx + Math.max(0, cols - 1) * gap);
}

/**
 * Effective minimum 12-column span for widget `def` at live `containerWidth`,
 * driven by actual pixel width (`def.minPxWidth`) rather than a fixed column count.
 */
export function minColsForWidth(def, containerWidth, gap = 12) {
  if (!def) return 2;
  if (def.exclusiveRow || def.builtInFullWidth) return PACKER_COLUMNS;
  const floorW = Math.max(1, def.minW || 2);
  const maxW = Math.min(def.maxW || PACKER_COLUMNS, PACKER_COLUMNS);
  const width = Number(containerWidth) || 0;
  const minPx = Number(def.minPxWidth) || 0;
  if (width <= 0 || minPx <= 0) return clampInt(floorW, 1, maxW);
  for (let cols = floorW; cols <= maxW; cols += 1) {
    if (columnsPixelWidth(cols, width, gap) + 2 >= minPx) return cols;
  }
  return maxW;
}

export function rectsOverlap(a, b) {
  return a.x < b.x + b.w && a.x + a.w > b.x && a.y < b.y + b.h && a.y + a.h > b.y;
}

/** Pack a single zone's visible widgets with zero overlaps and optional upward compaction. */
export function packWidgetGroup(items, { startY = 0, pinned = null, compact = true, orderOf } = {}) {
  const rank = orderOf || (() => 0);
  const ordered = [];
  const pinnedItem = pinned ? items.find((item) => item.id === pinned) : null;
  if (pinnedItem) ordered.push(pinnedItem);
  ordered.push(...items
    .filter((item) => !pinnedItem || item.id !== pinnedItem.id)
    .sort((a, b) => (a.y - b.y) || (a.x - b.x) || (rank(a.id) - rank(b.id))));
  const placed = [];
  for (const item of ordered) {
    if (item.y < startY) item.y = startY;
    let moved = true;
    let guard = 0;
    while (moved && guard < PACKER_MAX_ROWS) {
      moved = false;
      guard += 1;
      for (const other of placed) {
        if (rectsOverlap(item, other)) {
          const nextY = other.y + other.h;
          if (nextY > item.y) { item.y = nextY; moved = true; }
        }
      }
    }
    placed.push(item);
  }
  if (!compact) return placed;
  const byTop = [...placed].sort((a, b) => (a.y - b.y) || (a.x - b.x) || (rank(a.id) - rank(b.id)));
  // Collapse empty vertical gaps between horizontal bands while preserving
  // band separation so partial-width rows never pull lower rows up into holes.
  let cursor = startY;
  let i = 0;
  while (i < byTop.length) {
    const bandMinY = byTop[i].y;
    let bandMaxY = byTop[i].y + byTop[i].h;
    let j = i + 1;
    while (j < byTop.length && byTop[j].y < bandMaxY) {
      bandMaxY = Math.max(bandMaxY, byTop[j].y + byTop[j].h);
      j += 1;
    }
    const shift = bandMinY - cursor;
    if (shift > 0) {
      for (let k = i; k < j; k += 1) {
        byTop[k].y = Math.max(startY, byTop[k].y - shift);
      }
    }
    cursor = Math.min(PACKER_MAX_ROWS, cursor + (bandMaxY - bandMinY));
    i = j;
  }
  return byTop;
}

/** Partition a zone's visible items into vertically disjoint horizontal bands. */
export function splitZoneBands(items, orderOf) {
  const rank = orderOf || (() => 0);
  const sorted = [...items].sort((a, b) => (a.y - b.y) || (a.x - b.x) || (rank(a.id) - rank(b.id)));
  const bands = [];
  let i = 0;
  while (i < sorted.length) {
    let bandMaxY = sorted[i].y + sorted[i].h;
    let j = i + 1;
    while (j < sorted.length && sorted[j].y < bandMaxY) {
      bandMaxY = Math.max(bandMaxY, sorted[j].y + sorted[j].h);
      j += 1;
    }
    const band = sorted.slice(i, j).sort((a, b) => (a.x - b.x) || (a.y - b.y) || (rank(a.id) - rank(b.id)));
    bands.push(band);
    i = j;
  }
  return bands;
}

function layoutRowItems(ordered, draggedId, { autoFillWidth = true, targetX } = {}) {
  const hasExplicitX = !autoFillWidth && typeof targetX === "number" && Number.isFinite(targetX);
  if (hasExplicitX) {
    const idx = ordered.findIndex((item) => item.id === draggedId);
    if (idx >= 0) {
      const dragged = ordered[idx];
      const clampedX = clampInt(Math.round(targetX), 0, PACKER_COLUMNS - dragged.w);
      const left = ordered.slice(0, idx);
      const right = ordered.slice(idx + 1);
      const leftSum = left.reduce((s, item) => s + item.w, 0);
      const rightSum = right.reduce((s, item) => s + item.w, 0);
      const fitsLeft = leftSum <= clampedX;
      const fitsRight = clampedX + dragged.w + rightSum <= PACKER_COLUMNS;
      const overlapsSibling = ordered.some((item) => item.id !== draggedId
        && clampedX < item.x + item.w && clampedX + dragged.w > item.x);
      const preservesOrder = left.every((item) => item.x + item.w <= clampedX)
        && right.every((item) => item.x >= clampedX + dragged.w);
      if (fitsLeft && fitsRight && !overlapsSibling && preservesOrder) {
        dragged.x = clampedX;
        return ordered;
      }
    }
  }
  let cursor = 0;
  for (const item of ordered) {
    item.x = cursor;
    cursor += item.w;
  }
  return ordered;
}

function assignBandYs(bands, startY) {
  let cursor = startY;
  for (const band of bands) {
    if (!band.length) continue;
    const minY = Math.min(...band.map((item) => item.y));
    let maxBottom = 0;
    for (const item of band) {
      const relY = Math.max(0, item.y - minY);
      item.y = Math.min(cursor + relY, Math.max(0, PACKER_MAX_ROWS - item.h));
      maxBottom = Math.max(maxBottom, relY + item.h);
    }
    cursor = Math.min(PACKER_MAX_ROWS, cursor + maxBottom);
  }
  return cursor;
}

function findBandIndex(bands, intent, draggedId) {
  const anchorId = intent?.anchorId;
  if (anchorId && anchorId !== draggedId) {
    const idx = bands.findIndex((band) => band.some((item) => item.id === anchorId));
    if (idx >= 0) return idx;
  }
  if (Array.isArray(intent?.rowIds)) {
    for (const rid of intent.rowIds) {
      if (!rid || rid === draggedId) continue;
      const idx = bands.findIndex((band) => band.some((item) => item.id === rid));
      if (idx >= 0) return idx;
    }
  }
  return -1;
}

/**
 * Pure WYSIWYG drop placement across upper / lower zones (T-0980).
 * Supports `row-reorder`, `insert-row`, `append-zone`, and `cross-zone` alias.
 * Returns a fresh cloned widget array (or null if no-op / invalid).
 */
export function resolveBoardDrop(widgets, id, intent, { defOf, orderOf, autoFillWidth = true } = {}) {
  const rank = orderOf || (() => 0);
  const cloned = widgets.map((item) => ({ ...item }));
  const byId = new Map(cloned.map((item) => [item.id, item]));
  const dragged = byId.get(id);
  const feed = byId.get("feed");
  const def = defOf?.(id);
  if (!dragged || !feed || !def || def.exclusiveRow || def.builtInFullWidth || dragged.hidden) return null;

  const sourceZone = dragged.y < feed.y ? "upper" : "lower";
  const targetZone = (intent?.zone === "upper" || intent?.zone === "lower") ? intent.zone : sourceZone;
  let mode = intent?.mode || "insert-row";
  if (mode === "cross-zone") {
    if (intent?.insertIndex !== undefined || intent?.beforeId || intent?.afterId) mode = "row-reorder";
    else if (intent?.anchorId || (Array.isArray(intent?.rowIds) && intent.rowIds.length)) mode = "insert-row";
    else mode = "append-zone";
  }

  const upperVisible = [];
  const lowerVisible = [];
  for (const item of cloned) {
    if (item.id === "feed" || item.id === id || item.hidden) continue;
    if (item.y < feed.y) upperVisible.push(item);
    else lowerVisible.push(item);
  }
  const upperBands = splitZoneBands(upperVisible, rank);
  const lowerBands = splitZoneBands(lowerVisible, rank);
  const targetBands = targetZone === "upper" ? upperBands : lowerBands;

  const soloTargetX = () => {
    if (typeof intent?.targetX === "number" && Number.isFinite(intent.targetX)) {
      return clampInt(Math.round(intent.targetX), 0, PACKER_COLUMNS - dragged.w);
    }
    return autoFillWidth ? 0 : clampInt(dragged.x, 0, PACKER_COLUMNS - dragged.w);
  };

  let handled = false;
  if (mode === "row-reorder") {
    const bandIdx = findBandIndex(targetBands, intent, id);
    if (bandIdx >= 0) {
      const band = targetBands[bandIdx];
      const hasFixed = band.some((item) => {
        const d = defOf?.(item.id);
        return Boolean(d?.builtInFullWidth || d?.exclusiveRow);
      });
      const firstY = band[0]?.y;
      const isSingleRow = band.every((item) => item.y === firstY);
      const sumW = band.reduce((sum, item) => sum + item.w, 0);
      if (!hasFixed && isSingleRow && sumW + dragged.w <= PACKER_COLUMNS) {
        let idx = band.length;
        if (intent?.beforeId) {
          const found = band.findIndex((item) => item.id === intent.beforeId);
          idx = found >= 0 ? found : 0;
        } else if (intent?.afterId) {
          const found = band.findIndex((item) => item.id === intent.afterId);
          idx = found >= 0 ? found + 1 : band.length;
        } else if (typeof intent?.insertIndex === "number" && Number.isFinite(intent.insertIndex)) {
          idx = clampInt(Math.round(intent.insertIndex), 0, band.length);
        }
        const ordered = [...band.slice(0, idx), dragged, ...band.slice(idx)];
        layoutRowItems(ordered, id, { autoFillWidth, targetX: intent?.targetX });
        for (const item of ordered) item.y = 0;
        targetBands[bandIdx] = ordered;
        handled = true;
      } else {
        mode = "insert-row";
      }
    } else if (targetZone === sourceZone && intent?.anchorId === id) {
      // Hovering over own solo row: only allow horizontal shift when autoFillWidth is OFF.
      if (!autoFillWidth && typeof intent?.targetX === "number" && Number.isFinite(intent.targetX)) {
        const nextX = clampInt(Math.round(intent.targetX), 0, PACKER_COLUMNS - dragged.w);
        if (nextX === dragged.x) return null;
        dragged.x = nextX;
        return cloned;
      }
      return null;
    } else {
      mode = "append-zone";
    }
  }

  if (!handled && mode === "insert-row") {
    const bandIdx = findBandIndex(targetBands, intent, id);
    const pos = intent?.position || (intent?.insertIndex === 0 ? "before" : "after");
    if (bandIdx < 0) {
      if (targetZone === sourceZone && intent?.anchorId === id) return null;
      const insertAt = pos === "before" ? 0 : targetBands.length;
      dragged.x = soloTargetX();
      dragged.y = 0;
      targetBands.splice(insertAt, 0, [dragged]);
    } else {
      const insertAt = pos === "before" ? bandIdx : bandIdx + 1;
      dragged.x = soloTargetX();
      dragged.y = 0;
      targetBands.splice(insertAt, 0, [dragged]);
    }
    handled = true;
  }

  if (!handled) {
    dragged.x = soloTargetX();
    dragged.y = 0;
    if (intent?.position === "start") {
      targetBands.unshift([dragged]);
    } else if (targetZone === "upper") {
      // Keep trailing built-in edit-hidden banners (e.g. checklist) anchored directly above Feed.
      let insertAt = targetBands.length;
      while (insertAt > 0 && targetBands[insertAt - 1].every((item) => defOf?.(item.id)?.hideInEdit)) {
        insertAt -= 1;
      }
      targetBands.splice(insertAt, 0, [dragged]);
    } else {
      targetBands.push([dragged]);
    }
  }

  const upperBottom = assignBandYs(upperBands, 0);
  feed.x = 0;
  feed.w = PACKER_COLUMNS;
  feed.hidden = false;
  feed.y = Math.min(upperBottom, PACKER_MAX_ROWS - feed.h);
  assignBandYs(lowerBands, feed.y + feed.h);
  return cloned;
}

/** Proportionally distribute 12 columns across a horizontal row within each widget's live pixel minW..maxW. */
function distributeRowColumns(items, defOf, { containerWidth = 0, gap = 12 } = {}) {
  if (!items.length) return [];
  if (items.length === 1) {
    const def = defOf(items[0].id);
    const maxW = Math.min(def?.maxW || PACKER_COLUMNS, PACKER_COLUMNS);
    return [{ ...items[0], renderX: 0, renderW: Math.max(items[0].w, maxW) }];
  }
  const defs = items.map((item) => defOf(item.id) || { minW: 2, maxW: PACKER_COLUMNS });
  const minCols = defs.map((def) => minColsForWidth(def, containerWidth, gap));
  const rawSum = items.reduce((sum, item) => sum + item.w, 0);
  const maxSum = defs.reduce((sum, def) => sum + Math.min(def.maxW || PACKER_COLUMNS, PACKER_COLUMNS), 0);
  const minSum = minCols.reduce((sum, cols) => sum + cols, 0);
  const target = Math.min(PACKER_COLUMNS, maxSum);
  let widths;
  if (rawSum === target && items.every((item, idx) => item.w >= minCols[idx])) {
    widths = items.map((item) => item.w);
  } else if (minSum >= target) {
    widths = [...minCols];
  } else {
    const scale = target / Math.max(1, rawSum);
    widths = items.map((item, idx) => clampInt(
      Math.round(item.w * scale),
      minCols[idx],
      Math.min(defs[idx].maxW || PACKER_COLUMNS, PACKER_COLUMNS),
    ));
    let diff = target - widths.reduce((a, b) => a + b, 0);
    for (let guard = 0; diff !== 0 && guard < 48; guard += 1) {
      let changed = false;
      for (let i = 0; i < widths.length && diff !== 0; i += 1) {
        const minW = minCols[i];
        const maxW = Math.min(defs[i].maxW || PACKER_COLUMNS, PACKER_COLUMNS);
        if (diff > 0 && widths[i] < maxW) { widths[i] += 1; diff -= 1; changed = true; }
        else if (diff < 0 && widths[i] > minW) { widths[i] -= 1; diff += 1; changed = true; }
      }
      if (!changed) break;
    }
  }
  let cursor = 0;
  return items.map((item, idx) => {
    const out = { ...item, renderX: cursor, renderW: widths[idx] };
    cursor += widths[idx];
    return out;
  });
}

/** Keep each widget's configured x and w (clamped to live minCols..maxW without sibling overlap). */
function preserveRowColumns(items, defOf, { containerWidth = 0, gap = 12, wrapped = false } = {}) {
  if (!items.length) return [];
  const widths = items.map((item) => {
    const def = defOf(item.id);
    const minW = minColsForWidth(def, containerWidth, gap);
    const maxW = Math.min(def?.maxW || PACKER_COLUMNS, PACKER_COLUMNS);
    return clampInt(Math.max(item.w, minW), 1, maxW);
  });
  if (wrapped) {
    let cursor = 0;
    return items.map((item, idx) => {
      const renderW = Math.min(widths[idx], Math.max(1, PACKER_COLUMNS - cursor));
      const out = { ...item, renderX: cursor, renderW };
      cursor += renderW;
      return out;
    });
  }
  const xs = new Array(items.length);
  let cursor = 0;
  for (let i = 0; i < items.length; i += 1) {
    xs[i] = Math.max(cursor, clampInt(items[i].x, 0, PACKER_COLUMNS - widths[i]));
    cursor = xs[i] + widths[i];
  }
  let rightBound = PACKER_COLUMNS;
  for (let i = items.length - 1; i >= 0; i -= 1) {
    if (xs[i] + widths[i] > rightBound) xs[i] = Math.max(0, rightBound - widths[i]);
    rightBound = xs[i];
  }
  return items.map((item, idx) => ({ ...item, renderX: xs[idx], renderW: widths[idx] }));
}

function rowFitsWidth(items, containerWidth, gap, defOf, { autoFillWidth = true } = {}) {
  if (items.length <= 1 || !containerWidth || containerWidth <= 0) return true;
  if (items.some((item) => defOf(item.id)?.builtInFullWidth)) return false;
  const minPxSum = items.reduce((sum, item) => sum + (defOf(item.id)?.minPxWidth || 190), 0);
  if (minPxSum + gap * (items.length - 1) > containerWidth) return false;
  const minColsSum = items.reduce((sum, item) => sum + minColsForWidth(defOf(item.id), containerWidth, gap), 0);
  if (minColsSum > PACKER_COLUMNS) return false;
  if (!autoFillWidth) {
    const desiredSum = items.reduce((sum, item) => {
      const def = defOf(item.id);
      const minW = minColsForWidth(def, containerWidth, gap);
      const maxW = Math.min(def?.maxW || PACKER_COLUMNS, PACKER_COLUMNS);
      return sum + clampInt(Math.max(item.w, minW), 1, maxW);
    }, 0);
    return desiredSum <= PACKER_COLUMNS;
  }
  const dist = distributeRowColumns(items, defOf, { containerWidth, gap });
  return dist.every((item) => {
    const px = columnsPixelWidth(item.renderW, containerWidth, gap);
    return px + 2 >= (defOf(item.id)?.minPxWidth || 190);
  });
}

function wrapBandByWidth(items, containerWidth, gap, defOf, opts = {}) {
  if (items.length <= 1 || rowFitsWidth(items, containerWidth, gap, defOf, opts)) return [items];
  // Avoid 3+1 orphan when 4 equal-row cards can cleanly split 2+2.
  if (items.length === 4 && rowFitsWidth(items.slice(0, 2), containerWidth, gap, defOf, opts)
    && rowFitsWidth(items.slice(2, 4), containerWidth, gap, defOf, opts)) {
    return [items.slice(0, 2), items.slice(2, 4)];
  }
  const rows = [];
  let current = [];
  for (const item of items) {
    if (!current.length) { current.push(item); continue; }
    const candidate = [...current, item];
    if (rowFitsWidth(candidate, containerWidth, gap, defOf, opts)) current = candidate;
    else { rows.push(current); current = [item]; }
  }
  if (current.length) rows.push(current);
  return rows;
}

/** Project one zone's active widgets onto adaptive rows for the live containerWidth. */
export function projectAdaptiveZone(items, { containerWidth = 1200, gap = 12, defOf, orderOf, autoFillWidth = true } = {}) {
  if (!items.length) return { items: [], rowCount: 0, adapted: false };
  const fillW = autoFillWidth !== false;
  const rank = orderOf || (() => 0);
  const compacted = packWidgetGroup(items.map((w) => ({ ...w })), { startY: 0, compact: true, orderOf: rank });
  const sorted = [...compacted].sort((a, b) => (a.y - b.y) || (a.x - b.x) || (rank(a.id) - rank(b.id)));
  const clusters = [];
  let cluster = [];
  let bottom = 0;
  for (const item of sorted) {
    if (!cluster.length || item.y < bottom) {
      cluster.push(item);
      bottom = Math.max(bottom, item.y + item.h);
    } else {
      clusters.push(cluster);
      cluster = [item];
      bottom = item.y + item.h;
    }
  }
  if (cluster.length) clusters.push(cluster);

  const projected = [];
  let rowCursor = 0;
  let adapted = false;
  for (const group of clusters) {
    const firstY = group[0].y;
    const isSingleBand = group.every((item) => item.y === firstY);
    if (isSingleBand) {
      const byX = [...group].sort((a, b) => (a.x - b.x) || (rank(a.id) - rank(b.id)));
      const subRows = wrapBandByWidth(byX, containerWidth, gap, defOf, { autoFillWidth: fillW });
      const wrapped = subRows.length > 1;
      if (wrapped) adapted = true;
      for (const subRow of subRows) {
        const placed = fillW
          ? distributeRowColumns(subRow, defOf, { containerWidth, gap })
          : preserveRowColumns(subRow, defOf, { containerWidth, gap, wrapped });
        for (const item of placed) {
          if (item.renderW !== item.w || item.renderX !== item.x) adapted = true;
          projected.push({ ...item, renderRow: rowCursor, renderRowSpan: 1, heightMode: defOf(item.id)?.heightMode || "flow" });
        }
        rowCursor += 1;
      }
      continue;
    }
    const allFit = !containerWidth || group.every((item) => {
      const def = defOf(item.id);
      const px = columnsPixelWidth(item.w, containerWidth, gap);
      return px + 2 >= (def?.minPxWidth || 190);
    });
    if (allFit) {
      const minY = Math.min(...group.map((item) => item.y));
      const maxBottom = Math.max(...group.map((item) => item.y + item.h));
      for (const item of group) {
        projected.push({
          ...item, renderX: item.x, renderW: item.w,
          renderRow: rowCursor + (item.y - minY), renderRowSpan: item.h,
          heightMode: defOf(item.id)?.heightMode || "flow", is2D: true,
        });
      }
      rowCursor += (maxBottom - minY);
    } else {
      adapted = true;
      for (const subRow of wrapBandByWidth(group, containerWidth, gap, defOf, { autoFillWidth: fillW })) {
        const placed = fillW
          ? distributeRowColumns(subRow, defOf, { containerWidth, gap })
          : preserveRowColumns(subRow, defOf, { containerWidth, gap, wrapped: true });
        for (const item of placed) {
          projected.push({ ...item, renderRow: rowCursor, renderRowSpan: 1, heightMode: defOf(item.id)?.heightMode || "flow" });
        }
        rowCursor += 1;
      }
    }
  }
  return { items: projected, rowCount: rowCursor, adapted };
}

export const HOME_WIDGET_SCOPES = Object.freeze(["project", "global"]);
export const PLUGIN_HOME_WIDGET_ID_RE = /^plugin:[a-z][a-z0-9-]{1,28}[a-z0-9]:[a-z][a-z0-9_-]{0,31}$/;
const CUSTOM_HOME_WIDGET_ID_RE = /^[a-z][a-z0-9_-]{0,31}$/;
const clampIntLocal = (v, min, max) => Math.max(min, Math.min(max, v));
const toIntLocal = (v, fb) => (typeof v === "number" && Number.isFinite(v) ? Math.round(v) : fb);

function defaultCustomShapes(w, h, minW, maxW, minH, maxH) {
  const seen = new Set();
  const out = [];
  for (const [cw, ch] of [[w, h], [4, 4], [6, 4], [12, Math.min(maxH, Math.max(minH, h))], [minW, minH]]) {
    const rw = clampIntLocal(cw, minW, maxW);
    const rh = clampIntLocal(ch, minH, maxH);
    const key = `${rw}x${rh}`;
    if (!seen.has(key)) { seen.add(key); out.push([rw, rh]); }
  }
  return out;
}

/** Validate and normalize a custom or plugin Home widget definition (T-1008). */
export function normalizeCustomHomeWidgetSpec(spec, { isReserved } = {}) {
  if (!spec || typeof spec !== "object" || Array.isArray(spec)) throw new Error("home widget spec must be an object");
  const id = String(spec.id || "").trim();
  if (!id || isReserved?.(id)) throw new Error(`invalid or reserved home widget id: ${id}`);
  const isPlugin = PLUGIN_HOME_WIDGET_ID_RE.test(id);
  if (!isPlugin && !CUSTOM_HOME_WIDGET_ID_RE.test(id)) throw new Error(`invalid home widget id: ${id}`);
  const minW = clampIntLocal(toIntLocal(spec.minW, 2), 2, 12);
  const maxW = clampIntLocal(toIntLocal(spec.maxW, 12), minW, 12);
  const minH = clampIntLocal(toIntLocal(spec.minH, 2), 2, 12);
  const maxH = clampIntLocal(toIntLocal(spec.maxH, 12), minH, 12);
  const w = clampIntLocal(toIntLocal(spec.defaultW ?? spec.w, 4), minW, maxW);
  const h = clampIntLocal(toIntLocal(spec.defaultH ?? spec.h, 4), minH, maxH);
  const minPxWidth = clampIntLocal(toIntLocal(spec.minPxWidth, 220), 160, 800);
  const heightMode = spec.heightMode === "flow" ? "flow" : "scroll";
  const rawScopes = Array.isArray(spec.scopes) ? spec.scopes.filter((s) => HOME_WIDGET_SCOPES.includes(s)) : [];
  const scopes = Object.freeze(rawScopes.length ? [...new Set(rawScopes)] : ["project"]);
  const rawShapes = Array.isArray(spec.shapes) && spec.shapes.length
    ? spec.shapes.filter((s) => Array.isArray(s) && s.length === 2).map(([sw, sh]) => [clampIntLocal(toIntLocal(sw, w), minW, maxW), clampIntLocal(toIntLocal(sh, h), minH, maxH)])
    : defaultCustomShapes(w, h, minW, maxW, minH, maxH);
  return Object.freeze({
    id,
    custom: true,
    source: spec.source === "plugin" || isPlugin ? "plugin" : "custom",
    pluginId: String(spec.pluginId || ""),
    pluginName: String(spec.pluginName || ""),
    container: String(spec.container || "custom"),
    labelKey: String(spec.labelKey || ""),
    title: String(spec.title || ""),
    titles: spec.titles && typeof spec.titles === "object" ? Object.freeze({ ...spec.titles }) : Object.freeze({}),
    icon: String(spec.icon || "puzzle"),
    x: clampIntLocal(toIntLocal(spec.x, 0), 0, 12 - w),
    y: Math.max(0, toIntLocal(spec.y, 0)),
    w, h, minW, maxW, minH, maxH, minPxWidth, heightMode,
    hideable: true,
    exclusiveRow: false,
    builtInFullWidth: false,
    defaultHidden: spec.defaultHidden !== false,
    scopes,
    when: String(spec.when || ""),
    shapes: Object.freeze(rawShapes),
    build: typeof spec.build === "function" ? spec.build : null,
  });
}
