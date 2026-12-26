// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Visual-row hit-testing, FLIP reflow animation, floating drag card and edge
// auto-scroll controller for the Home widget board (T-0980).
import { HOME_GRID_COLUMNS, dropHomeWidget, sameHomeLayout } from "./home-layout-model.js";

const DRAG_THRESHOLD_PX = 4;
const EDGE_SCROLL_PX = 64;
const EDGE_MAX_SPEED_PX = 16;
const CROSS_FEED_MAX_PX = 160;
const FLIP_DURATION_MS = 200;
const FLIP_EASING = "cubic-bezier(0.2, 0.8, 0.2, 1)";

const clampInt = (value, min, max) => Math.max(min, Math.min(max, value));

function prefersReducedMotion() {
  try {
    return Boolean(typeof window !== "undefined" && typeof window.matchMedia === "function"
      && window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  } catch {
    return false;
  }
}

export function findScrollContainer(el) {
  let cur = el?.parentElement || null;
  while (cur && cur !== document?.body && cur !== document?.documentElement) {
    try {
      const style = typeof getComputedStyle === "function" ? getComputedStyle(cur) : null;
      const oy = style?.overflowY || "";
      if ((oy === "auto" || oy === "scroll") && Number(cur.scrollHeight) > Number(cur.clientHeight) + 2) {
        return cur;
      }
    } catch { /* ignore */ }
    cur = cur.parentElement || null;
  }
  return null;
}

function readScrollOffset(scrollEl) {
  if (scrollEl) {
    return { x: Number(scrollEl.scrollLeft) || 0, y: Number(scrollEl.scrollTop) || 0 };
  }
  const winX = typeof window !== "undefined" ? Number(window.scrollX) : 0;
  const winY = typeof window !== "undefined" ? Number(window.scrollY) : 0;
  const docX = Number(document?.documentElement?.scrollLeft) || 0;
  const docY = Number(document?.documentElement?.scrollTop) || 0;
  return {
    x: Number.isFinite(winX) && winX ? winX : docX,
    y: Number.isFinite(winY) && winY ? winY : docY,
  };
}

function readRectDoc(el, scroll) {
  const raw = el?.getBoundingClientRect?.() || { left: 0, top: 0, right: 0, bottom: 0, width: 0, height: 0 };
  const left = (Number(raw.left) || 0) + scroll.x;
  const top = (Number(raw.top) || 0) + scroll.y;
  const width = Number(raw.width) || Math.max(0, (Number(raw.right) || 0) - (Number(raw.left) || 0));
  const height = Number(raw.height) || Math.max(0, (Number(raw.bottom) || 0) - (Number(raw.top) || 0));
  return { left, top, right: left + width, bottom: top + height, width, height, midX: left + width / 2, midY: top + height / 2 };
}

function captureZoneRows(zoneGrid, layout, dragId, scroll) {
  const byRow = new Map();
  const widgetMap = new Map((layout?.widgets || []).map((w) => [w.id, w]));
  for (const child of Array.from(zoneGrid?.children || [])) {
    const id = child?.dataset?.homeWidget;
    if (!id || child.hidden) continue;
    const widget = widgetMap.get(id);
    if (!widget || widget.hidden) continue;
    const rowIdx = Number.isFinite(Number(child.dataset.renderRow)) ? Number(child.dataset.renderRow) : 0;
    const rect = readRectDoc(child, scroll);
    const item = { id, ...rect, w: widget.w, h: widget.h };
    if (!byRow.has(rowIdx)) byRow.set(rowIdx, []);
    byRow.get(rowIdx).push(item);
  }
  const rows = [...byRow.entries()]
    .sort((a, b) => a[0] - b[0])
    .map(([renderRow, items]) => {
      items.sort((a, b) => (a.left - b.left));
      const top = Math.min(...items.map((it) => it.top));
      const bottom = Math.max(...items.map((it) => it.bottom));
      const totalW = items.reduce((sum, it) => (it.id === dragId ? sum : sum + it.w), 0);
      return {
        renderRow,
        top,
        bottom,
        midY: (top + bottom) / 2,
        ids: items.map((it) => it.id),
        items,
        totalW,
      };
    });
  return { gridRect: readRectDoc(zoneGrid, scroll), rows };
}

/** Snapshot real DOM visual row bands in scroll-invariant document coordinates. */
export function captureBoardDragSnapshot({ upperGrid, lowerGrid, feedSlot, layout, dragId, scrollEl = null }) {
  const scroll = readScrollOffset(scrollEl);
  return {
    upper: captureZoneRows(upperGrid, layout, dragId, scroll),
    lower: captureZoneRows(lowerGrid, layout, dragId, scroll),
    feedRect: readRectDoc(feedSlot, scroll),
    scrollEl,
  };
}

function intentKey(intent, autoFillWidth) {
  const xPart = autoFillWidth ? "" : `:x=${intent.targetX ?? ""}`;
  return [
    intent.zone,
    intent.mode,
    intent.anchorId || "",
    intent.position || "",
    intent.insertIndex ?? "",
    intent.beforeId || "",
    intent.afterId || "",
    xPart,
  ].join("|");
}

/** Pure hit-test: map pointer doc coords + visual-row snapshot to a drop intent. */
export function resolveDragIntent(snapshot, docX, docY, { dragId, dragW = 4, startZone = "upper", autoFillWidth = true } = {}) {
  const feedRect = snapshot.feedRect || { top: Infinity, bottom: Infinity, height: 0, midY: Infinity };
  const crossThreshold = Math.min(Math.max(0, feedRect.height) / 2, CROSS_FEED_MAX_PX);
  let targetZone = startZone;
  if (startZone === "upper" && docY >= feedRect.top + crossThreshold) targetZone = "lower";
  else if (startZone === "lower" && docY <= feedRect.bottom - crossThreshold) targetZone = "upper";

  const zoneSnap = snapshot[targetZone] || { gridRect: { left: 0, width: 1200 }, rows: [] };
  const rows = zoneSnap.rows || [];
  const colW = Math.max(1, (zoneSnap.gridRect.width || 1200) / HOME_GRID_COLUMNS);
  const targetX = clampInt(Math.round((docX - (zoneSnap.gridRect.left || 0)) / colW - dragW / 2), 0, HOME_GRID_COLUMNS - dragW);
  const make = (fields) => {
    const out = { zone: targetZone, targetX, ...fields };
    out.key = intentKey(out, autoFillWidth);
    return out;
  };

  if (!rows.length) {
    return make({ mode: "append-zone", position: "end" });
  }
  const first = rows[0];
  if (docY < first.top) {
    if (first.ids.length === 1 && first.ids[0] === dragId && targetZone === startZone) {
      return make({ mode: "row-reorder", anchorId: dragId, rowIds: first.ids, insertIndex: 0 });
    }
    return make({ mode: "insert-row", anchorId: first.ids[0], rowIds: first.ids, position: "before" });
  }
  const last = rows[rows.length - 1];
  if (docY > last.bottom) {
    if (last.ids.length === 1 && last.ids[0] === dragId && targetZone === startZone) {
      return make({ mode: "row-reorder", anchorId: dragId, rowIds: last.ids, insertIndex: 0 });
    }
    return make({ mode: "insert-row", anchorId: last.ids[0], rowIds: last.ids, position: "after" });
  }

  for (let i = 0; i < rows.length; i += 1) {
    const row = rows[i];
    if (docY >= row.top && docY <= row.bottom) {
      const siblings = row.items.filter((it) => it.id !== dragId);
      if (!siblings.length) {
        return make({ mode: "row-reorder", anchorId: dragId, rowIds: row.ids, insertIndex: 0 });
      }
      const canShareRow = row.totalW + dragW <= HOME_GRID_COLUMNS;
      const rowH = Math.max(1, row.bottom - row.top);
      const relY = (docY - row.top) / rowH;
      if (!canShareRow) {
        return make({
          mode: "insert-row",
          anchorId: siblings[0].id,
          rowIds: row.ids,
          position: relY < 0.5 ? "before" : "after",
        });
      }
      if (relY < 0.22) {
        return make({ mode: "insert-row", anchorId: siblings[0].id, rowIds: row.ids, position: "before" });
      }
      if (relY > 0.78) {
        return make({ mode: "insert-row", anchorId: siblings[0].id, rowIds: row.ids, position: "after" });
      }
      let insertIndex = 0;
      for (const sib of siblings) {
        if (docX >= sib.midX) insertIndex += 1;
      }
      const beforeId = siblings[insertIndex]?.id || "";
      const afterId = siblings[insertIndex - 1]?.id || "";
      return make({
        mode: "row-reorder",
        anchorId: siblings[0].id,
        rowIds: row.ids,
        insertIndex,
        beforeId: beforeId || undefined,
        afterId: afterId || undefined,
      });
    }
    const nextRow = rows[i + 1];
    if (nextRow && docY > row.bottom && docY < nextRow.top) {
      const rowOnlyDrag = row.ids.length === 1 && row.ids[0] === dragId;
      if (rowOnlyDrag) {
        return make({ mode: "insert-row", anchorId: nextRow.ids[0], rowIds: nextRow.ids, position: "before" });
      }
      return make({ mode: "insert-row", anchorId: row.ids[0], rowIds: row.ids, position: "after" });
    }
  }
  return make({ mode: "insert-row", anchorId: last.ids[0], rowIds: last.ids, position: "after" });
}

/** FLIP First: measure current viewport coordinates of visible sibling tiles. */
export function captureTileRects(entries, excludeId) {
  const rects = new Map();
  for (const [id, entry] of entries) {
    if (id === excludeId || id === "feed" || !entry?.wrapper || entry.wrapper.hidden || !entry.wrapper.parentNode) continue;
    const rect = entry.wrapper.getBoundingClientRect?.();
    if (!rect) continue;
    rects.set(id, { left: Number(rect.left) || 0, top: Number(rect.top) || 0 });
  }
  return rects;
}

/** Clear any active FLIP inline transform/transition before measuring final slot rects. */
export function resetFlipStyles(entries, excludeId) {
  for (const [id, entry] of entries) {
    if (id === excludeId || !entry?.wrapper) continue;
    const wrapper = entry.wrapper;
    if (wrapper._flipTimer) {
      clearTimeout(wrapper._flipTimer);
      wrapper._flipTimer = 0;
    }
    wrapper.classList?.remove?.("is-flipping");
    if (wrapper.style) {
      wrapper.style.transition = "";
      wrapper.style.transform = "";
    }
  }
}

/** FLIP Invert + Play: smoothly animate siblings from their old visual rect to their new grid slot. */
export function playFlipAnimation(entries, firstRects, excludeId) {
  if (!firstRects?.size || prefersReducedMotion()) return;
  const moved = [];
  for (const [id, first] of firstRects) {
    if (id === excludeId) continue;
    const wrapper = entries.get(id)?.wrapper;
    if (!wrapper || wrapper.hidden || !wrapper.parentNode) continue;
    const last = wrapper.getBoundingClientRect?.();
    if (!last) continue;
    const dx = first.left - (Number(last.left) || 0);
    const dy = first.top - (Number(last.top) || 0);
    if (Math.abs(dx) < 0.5 && Math.abs(dy) < 0.5) continue;
    wrapper.style.transition = "none";
    wrapper.style.transform = `translate3d(${dx}px, ${dy}px, 0)`;
    moved.push(wrapper);
  }
  if (!moved.length) return;
  // Single forced reflow before enabling transitions.
  void moved[0].offsetWidth;
  for (const wrapper of moved) {
    const finish = () => {
      if (wrapper._flipTimer) { clearTimeout(wrapper._flipTimer); wrapper._flipTimer = 0; }
      wrapper.removeEventListener?.("transitionend", onEnd);
      wrapper.classList?.remove?.("is-flipping");
      wrapper.style.transition = "";
      wrapper.style.transform = "";
    };
    const onEnd = (ev) => { if (!ev || ev.propertyName === "transform") finish(); };
    wrapper.classList?.add?.("is-flipping");
    wrapper.style.transition = `transform ${FLIP_DURATION_MS}ms ${FLIP_EASING}`;
    wrapper.style.transform = "translate3d(0, 0, 0)";
    wrapper.addEventListener?.("transitionend", onEnd);
    wrapper._flipTimer = setTimeout(finish, FLIP_DURATION_MS + 60);
  }
}

/**
 * Full pointer drag lifecycle controller (4px threshold, setPointerCapture,
 * floating card, 64px edge auto-scroll, visual-row live reflow + FLIP,
 * WYSIWYG commit on pointerup, clean rollback on Escape/pointercancel/blur).
 */
export function startBoardWidgetDrag({
  id,
  ev,
  entry,
  widget,
  baseLayout,
  startZone,
  boardEl,
  upperGrid,
  lowerGrid,
  feedSlot,
  entries,
  onBusyChange,
  onPreviewLayout,
  onCommit,
  onCancel,
}) {
  const startClientX = Number(ev?.clientX || 0);
  const startClientY = Number(ev?.clientY || 0);
  const pointerId = ev?.pointerId;
  const captureEl = ev?.currentTarget || entry.wrapper;
  const targetWin = typeof window !== "undefined" && typeof window.addEventListener === "function" ? window : document;

  let active = false;
  let cleaned = false;
  let snapshot = null;
  let scrollEl = null;
  let offsetX = 0;
  let offsetY = 0;
  let dragHeightPx = 120;
  let lastClientX = startClientX;
  let lastClientY = startClientY;
  let lastIntentKey = "";
  let previewLayout = baseLayout;
  let scrollRaf = 0;

  const updateFloatingPos = (cx, cy) => {
    const x = cx - offsetX;
    const y = cy - offsetY;
    entry.wrapper.style.transform = `translate3d(${x}px, ${y}px, 0) scale(1.015)`;
  };

  const evaluatePointer = (cx, cy) => {
    if (!snapshot) return;
    const scroll = readScrollOffset(scrollEl);
    const intent = resolveDragIntent(snapshot, cx + scroll.x, cy + scroll.y, {
      dragId: id,
      dragW: widget.w,
      startZone,
      autoFillWidth: baseLayout.autoFillWidth !== false,
    });
    if (intent.key === lastIntentKey) return;
    lastIntentKey = intent.key;
    previewLayout = dropHomeWidget(baseLayout, id, intent);
    onPreviewLayout(previewLayout, { dragHeightPx });
  };

  const stopAutoScroll = () => {
    if (scrollRaf && typeof cancelAnimationFrame === "function") cancelAnimationFrame(scrollRaf);
    scrollRaf = 0;
  };

  const computeAutoScrollDelta = (cy) => {
    const winH = Number(typeof window !== "undefined" ? window.innerHeight : 0) || 800;
    let topEdge = 0;
    let bottomEdge = winH;
    if (scrollEl) {
      const sRect = scrollEl.getBoundingClientRect?.();
      if (sRect) {
        topEdge = Math.max(0, Number(sRect.top) || 0);
        bottomEdge = Math.min(winH, Number(sRect.bottom) || winH);
      }
    }
    if (cy - topEdge < EDGE_SCROLL_PX) {
      const ratio = Math.max(0, Math.min(1, (EDGE_SCROLL_PX - (cy - topEdge)) / EDGE_SCROLL_PX));
      return -Math.max(1, Math.ceil(ratio * EDGE_MAX_SPEED_PX));
    }
    if (bottomEdge - cy < EDGE_SCROLL_PX) {
      const ratio = Math.max(0, Math.min(1, (EDGE_SCROLL_PX - (bottomEdge - cy)) / EDGE_SCROLL_PX));
      return Math.max(1, Math.ceil(ratio * EDGE_MAX_SPEED_PX));
    }
    return 0;
  };

  const stepAutoScroll = () => {
    scrollRaf = 0;
    if (!active || cleaned) return;
    const delta = computeAutoScrollDelta(lastClientY);
    if (!delta) return;
    const before = readScrollOffset(scrollEl).y;
    if (scrollEl) {
      scrollEl.scrollTop = Math.max(0, (Number(scrollEl.scrollTop) || 0) + delta);
    } else if (typeof window !== "undefined" && typeof window.scrollBy === "function") {
      window.scrollBy(0, delta);
    }
    const after = readScrollOffset(scrollEl).y;
    if (after !== before) evaluatePointer(lastClientX, lastClientY);
    if (typeof requestAnimationFrame === "function") {
      scrollRaf = requestAnimationFrame(stepAutoScroll);
    }
  };

  const ensureAutoScroll = () => {
    if (!active || cleaned) return;
    const delta = computeAutoScrollDelta(lastClientY);
    if (!delta) { stopAutoScroll(); return; }
    if (!scrollRaf && typeof requestAnimationFrame === "function") {
      scrollRaf = requestAnimationFrame(stepAutoScroll);
    }
  };

  const activateDrag = (cx, cy) => {
    active = true;
    onBusyChange?.(true);
    scrollEl = findScrollContainer(boardEl);
    const startRect = entry.wrapper.getBoundingClientRect?.() || { left: 0, top: 0, width: 320, height: 140 };
    offsetX = startClientX - (Number(startRect.left) || 0);
    offsetY = startClientY - (Number(startRect.top) || 0);
    dragHeightPx = Math.max(76, Math.round(Number(startRect.height) || 120));
    snapshot = captureBoardDragSnapshot({ upperGrid, lowerGrid, feedSlot, layout: baseLayout, dragId: id, scrollEl });

    if (pointerId !== undefined) {
      try { captureEl?.setPointerCapture?.(pointerId); } catch { /* ignore */ }
    }
    document?.body?.classList?.add?.("hw-is-dragging");
    boardEl?.classList?.add?.("is-dragging-board");
    entry.wrapper.classList.add("is-dragging");
    entry.wrapper.style.width = `${Math.round(Number(startRect.width) || 320)}px`;
    entry.wrapper.style.height = `${dragHeightPx}px`;
    updateFloatingPos(cx, cy);
    // Project initial preview slot immediately so the dragged card's hole is visible.
    onPreviewLayout(baseLayout, { dragHeightPx, animate: false });
  };

  const cleanup = () => {
    if (cleaned) return;
    cleaned = true;
    stopAutoScroll();
    targetWin.removeEventListener?.("pointermove", onMove);
    targetWin.removeEventListener?.("pointerup", onUp);
    targetWin.removeEventListener?.("pointercancel", onCancelEvent);
    targetWin.removeEventListener?.("keydown", onKeyDown);
    targetWin.removeEventListener?.("blur", onCancelEvent);
    document?.removeEventListener?.("keydown", onKeyDown);
    if (pointerId !== undefined) {
      try { captureEl?.releasePointerCapture?.(pointerId); } catch { /* ignore */ }
    }
    document?.body?.classList?.remove?.("hw-is-dragging");
    boardEl?.classList?.remove?.("is-dragging-board");
    entry.wrapper.classList.remove("is-dragging");
    entry.wrapper.style.width = "";
    entry.wrapper.style.height = "";
    entry.wrapper.style.transform = "";
    resetFlipStyles(entries, null);
    if (active) onBusyChange?.(false);
  };

  const onMove = (moveEv) => {
    if (cleaned) return;
    const cx = Number(moveEv?.clientX ?? lastClientX);
    const cy = Number(moveEv?.clientY ?? lastClientY);
    lastClientX = cx;
    lastClientY = cy;
    if (!active) {
      if (Math.hypot(cx - startClientX, cy - startClientY) < DRAG_THRESHOLD_PX) return;
      activateDrag(cx, cy);
    }
    updateFloatingPos(cx, cy);
    evaluatePointer(cx, cy);
    ensureAutoScroll();
  };

  const onCancelEvent = () => {
    const wasActive = active;
    cleanup();
    if (wasActive) onCancel?.(baseLayout);
  };

  const onKeyDown = (keyEv) => {
    if (keyEv?.key !== "Escape") return;
    keyEv.preventDefault?.();
    keyEv.stopPropagation?.();
    onCancelEvent();
  };

  const onUp = () => {
    const wasActive = active;
    const next = previewLayout;
    cleanup();
    if (!wasActive) return;
    if (next && !sameHomeLayout(next, baseLayout)) onCommit?.(next);
    else onCancel?.(baseLayout);
  };

  targetWin.addEventListener?.("pointermove", onMove);
  targetWin.addEventListener?.("pointerup", onUp);
  targetWin.addEventListener?.("pointercancel", onCancelEvent);
  targetWin.addEventListener?.("keydown", onKeyDown);
  targetWin.addEventListener?.("blur", onCancelEvent);
  if (document && document !== targetWin) document.addEventListener?.("keydown", onKeyDown);
}

/** Interactive corner-handle resize loop extracted from home-widget-board.js. */
export function startBoardWidgetResize({
  entry,
  widget,
  def,
  zoneGrid,
  gridMetrics,
  rowUnitPx,
  gapPx,
  maxCols,
  maxRows,
  maxHeight,
  columnsPixelWidth,
  minColsForWidth,
  atMinLabel,
  onBusyChange,
  onCommit,
  onCancel,
}) {
  onBusyChange?.(true);
  const maxW = Math.min(def.maxW || maxCols, maxCols);
  const maxH = Math.min(def.maxH || maxHeight, maxRows - widget.y);
  let target = { w: widget.w, h: widget.h };
  const startRect = entry.wrapper.getBoundingClientRect?.() || { left: 0, top: 0 };

  const applyLive = (size, metrics = gridMetrics(zoneGrid)) => {
    target = size;
    const liveX = Math.min(widget.x, maxCols - size.w);
    const effMinW = minColsForWidth(def, metrics.width, metrics.gap);
    const livePx = Math.round(columnsPixelWidth(size.w, metrics.width, metrics.gap));
    const liveH = size.h * rowUnitPx + Math.max(0, size.h - 1) * gapPx;
    entry.wrapper.style.gridColumn = `${liveX + 1} / span ${size.w}`;
    if (def.heightMode === "scroll") entry.wrapper.style.setProperty("--hw-scroll-h", `${liveH}px`);
    else if (size.h > (def.h || 0)) entry.wrapper.style.setProperty("--hw-flow-min-h", `${liveH}px`);
    else entry.wrapper.style.removeProperty("--hw-flow-min-h");
    if (entry.resizeGhost) {
      entry.resizeGhost.style.width = `${livePx}px`;
      entry.resizeGhost.style.height = `${liveH}px`;
      entry.resizeGhost.dataset.resizeCells = `${size.w}×${size.h}`;
      entry.resizeGhost.hidden = false;
    }
    entry.wrapper.dataset.widgetW = String(size.w);
    entry.wrapper.dataset.widgetH = String(size.h);
    const atMin = size.w <= effMinW || size.h <= def.minH;
    entry.sizeBadge.textContent = atMin
      ? `${size.w}×${size.h} (${livePx}×${liveH}px) · ${atMinLabel}`
      : `${size.w}×${size.h} (${livePx}×${liveH}px)`;
    entry.sizeBadge.classList.toggle("is-at-min", atMin);
    entry.sizeBadge.hidden = false;
  };

  entry.wrapper.classList.add("is-resizing");
  applyLive(target);

  const onMove = (moveEv) => {
    const metrics = gridMetrics(zoneGrid);
    const effMinW = minColsForWidth(def, metrics.width, metrics.gap);
    const stepX = metrics.colWidth + metrics.gap;
    const stepY = metrics.rowHeight + metrics.gap;
    const rawW = Math.round((Number(moveEv?.clientX || 0) - startRect.left + metrics.gap) / stepX);
    const rawH = Math.round((Number(moveEv?.clientY || 0) - startRect.top + metrics.gap) / stepY);
    const w = Math.max(effMinW, Math.min(maxW, rawW));
    const hVal = Math.max(def.minH, Math.min(maxH, rawH));
    if (w !== target.w || hVal !== target.h) applyLive({ w, h: hVal }, metrics);
  };
  const targetWin = typeof window !== "undefined" && typeof window.addEventListener === "function" ? window : document;
  const cleanup = () => {
    targetWin.removeEventListener?.("pointermove", onMove);
    targetWin.removeEventListener?.("pointerup", onUp);
    targetWin.removeEventListener?.("pointercancel", onUp);
    targetWin.removeEventListener?.("keydown", onKey);
    targetWin.removeEventListener?.("blur", onCancelEvent);
    entry.wrapper.classList.remove("is-resizing");
    if (entry.resizeGhost) entry.resizeGhost.hidden = true;
    entry.sizeBadge.hidden = true;
    onBusyChange?.(false);
  };
  const onCancelEvent = () => {
    cleanup();
    onCancel?.();
  };
  const onKey = (keyEv) => {
    if (keyEv?.key !== "Escape") return;
    keyEv.preventDefault?.();
    onCancelEvent();
  };
  const onUp = (upEv) => {
    const cancelled = upEv?.type === "pointercancel";
    cleanup();
    if (cancelled) { onCancel?.(); return; }
    onCommit?.(target);
  };
  targetWin.addEventListener?.("pointermove", onMove);
  targetWin.addEventListener?.("pointerup", onUp);
  targetWin.addEventListener?.("pointercancel", onUp);
  targetWin.addEventListener?.("keydown", onKey);
  targetWin.addEventListener?.("blur", onCancelEvent);
}
