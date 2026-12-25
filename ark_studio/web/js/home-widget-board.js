// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home free-form widget board v2 (T-0873 / D-0749 / D-0751): dual-zone 12-col
// board around exclusive full-width Feed, pixel-driven min widths, built-in
// full-width onboarding banners (hidden in edit mode), drag/resize & undo/redo.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { homeLayoutFor, saveHomeLayout } from "./profile.js";
import {
  HOME_GRID_COLUMNS, HOME_GRID_MAX_HEIGHT, HOME_GRID_MAX_ROWS,
  activePreset, addHomeWidget, applyHomeWidgetShape, canRedoHomeLayoutHistory,
  canUndoHomeLayoutHistory, columnsPixelWidth, commitHomeLayoutHistory, createHomeLayoutHistory,
  dropHomeWidget, homeLayoutWidget, homeWidgetZone, minColsForWidth, moveHomeWidget, moveHomeWidgetBy,
  moveHomeWidgetToZone, normalizeHomeLayout, presetHomeLayout, projectAdaptiveBoard,
  redoHomeLayoutHistory, removeHomeWidget, resizeHomeWidget, sameHomeLayout, setHomeFillOptions,
  snapHomeGridPosition, undoHomeLayoutHistory,
} from "./home-layout-model.js";
import { captureTileRects, playFlipAnimation, resetFlipStyles, startBoardWidgetDrag } from "./home-board-dnd.js";
import { buildBoardToolbar, buildLibraryItems, buildWidgetMenuSections, buildWidgetTile } from "./home-widget-board-chrome.js";

const ROW_UNIT_PX = 56;
const GAP_PX = 12;

function widgetOf(layout, id) {
  return layout.widgets.find((widget) => widget.id === id) || null;
}

function isInteractiveTarget(target) {
  const tag = String(target?.tagName || "").toUpperCase();
  if (["BUTTON", "INPUT", "SELECT", "TEXTAREA", "A"].includes(tag)) return true;
  return Boolean(target?.closest?.("button, input, select, textarea, a, .hw-widget-menu, .hw-widget-resize"));
}

function isDragExcludedTarget(target) {
  return Boolean(target?.closest?.(".hw-widget-menu, .hw-widget-menu-btn, .hw-widget-resize, [data-home-widget-menu], [data-home-widget-resize]"));
}

/** Check whether a mounted widget's inner content is self-hidden (e.g. collapsed starter / empty quota). */
function isContentSelfHidden(entry) {
  if (!entry || entry.skipped) return true;
  const child = entry.body?.firstElementChild;
  if (!child) return true;
  if (child.hidden || child.classList?.contains?.("collapsed")) return true;
  // Monitor wrapper around a single hidden strip (quota_health with 0 accounts).
  if (entry.def?.id === "quota_health") {
    const strip = child.querySelector?.(".hw-quota-strip");
    if (strip && strip.hidden) return true;
  }
  return false;
}

/** Build the Full Home dual-zone adaptive widget board. */
export function createHomeWidgetBoard(ctx, initialLayout, { buildWidget, onLayoutChange = null, saveLayout = saveHomeLayout, debounceMs = 350, supportedWidgets = null } = {}) {
  const supportedSet = supportedWidgets == null
    ? null
    : (supportedWidgets instanceof Set ? supportedWidgets : new Set(supportedWidgets));
  const isSupported = (id) => !supportedSet || supportedSet.has(id);
  let layout = normalizeHomeLayout(initialLayout || homeLayoutFor());
  let history = createHomeLayoutHistory(layout);
  let editing = false;
  let libraryOpen = false;
  let menuFor = null;
  let timer = 0;
  let saveSeq = 0;
  let statusText = "";
  let measuredWidth = 1200;
  let relayoutRaf = 0;
  let interactionBusy = false;
  let pendingRelayout = false;
  const entries = new Map();

  const {
    toolbar, statusEl, presetButtons, fillButtons,
    undoBtn, redoBtn, libraryBtn, library, libraryList,
  } = buildBoardToolbar({
    statusText,
    onPreset: (presetId) => { closeMenu(); commit(presetHomeLayout(presetId)); },
    onToggleFill: (key) => toggleFill(key),
    onUndo: () => undo(),
    onRedo: () => redo(),
    onToggleLibrary: () => setLibraryOpen(!libraryOpen),
    onReset: () => { closeMenu(); commit(presetHomeLayout("original")); },
    onDone: () => setEditing(false),
    onCloseLibrary: () => setLibraryOpen(false),
  });

  const upperPreview = h("div", { class: "hw-drop-preview", dataset: { homeDropPreview: "upper" }, hidden: true });
  upperPreview.hidden = true;
  const lowerPreview = h("div", { class: "hw-drop-preview", dataset: { homeDropPreview: "lower" }, hidden: true });
  lowerPreview.hidden = true;
  const upperGrid = h("div", { class: "hw-board-grid hw-zone-grid", dataset: { homeBoardGrid: "upper" } }, upperPreview);
  const lowerGrid = h("div", { class: "hw-board-grid hw-zone-grid", dataset: { homeBoardGrid: "lower" } }, lowerPreview);
  const upperZone = h("div", { class: "hw-zone", dataset: { homeZone: "upper" } },
    h("div", { class: "hw-zone-head", dataset: { homeZoneHead: "upper" } }, icon("layers", "sm"), h("span", null, t("home.layout.zone_upper"))), upperGrid);
  const feedSlot = h("div", { class: "hw-feed-band", dataset: { homeFeedBand: "1" } });
  const lowerZone = h("div", { class: "hw-zone", dataset: { homeZone: "lower" } },
    h("div", { class: "hw-zone-head", dataset: { homeZoneHead: "lower" } }, icon("layers", "sm"), h("span", null, t("home.layout.zone_lower"))), lowerGrid);
  const element = h("div", { class: "hw-board", dataset: { homeBoard: "1", homeBoardLayoutVersion: "2", editing: "0" } }, toolbar, upperZone, feedSlot, lowerZone);

  function closeMenu() {
    if (!menuFor) return;
    const entry = entries.get(menuFor);
    if (entry) {
      entry.menu.hidden = true;
      entry.menuBtn.setAttribute("aria-expanded", "false");
      entry.wrapper.classList.remove("is-menu-open");
    }
    upperZone.classList.remove("has-menu-open");
    lowerZone.classList.remove("has-menu-open");
    menuFor = null;
  }

  function buildMenu(id, def, widget) {
    return buildWidgetMenuSections({
      id,
      def,
      widget,
      zone: homeWidgetZone(layout, id),
      containerWidth: currentContainerWidth(),
      gap: GAP_PX,
      onMove: (dx, dy) => commit(moveHomeWidgetBy(layout, id, dx, dy)),
      onMoveZone: (targetZone) => commit(moveHomeWidgetToZone(layout, id, targetZone)),
      onApplyShape: (w, hVal) => commit(applyHomeWidgetShape(layout, id, w, hVal)),
      onRemove: () => commit(removeHomeWidget(layout, id)),
    });
  }

  function openMenu(id) {
    if (menuFor === id) { closeMenu(); return; }
    closeMenu();
    const entry = entries.get(id);
    const def = homeLayoutWidget(id);
    const widget = widgetOf(layout, id);
    if (!entry || !def || !widget || def.exclusiveRow || def.builtInFullWidth) return;
    entry.menu.replaceChildren(...buildMenu(id, def, widget));
    entry.menu.hidden = false;
    entry.menuBtn.setAttribute("aria-expanded", "true");
    entry.wrapper.classList.add("is-menu-open");
    const zone = homeWidgetZone(layout, id);
    upperZone.classList.toggle("has-menu-open", zone === "upper");
    lowerZone.classList.toggle("has-menu-open", zone === "lower");
    // Flip horizontal anchor when near the left edge so menu stays inside viewport.
    const rect = entry.wrapper.getBoundingClientRect?.();
    const boardRect = element.getBoundingClientRect?.();
    const nearLeft = rect && boardRect && (rect.left - boardRect.left) < 260;
    entry.menu.classList.toggle("is-align-left", Boolean(nearLeft));
    menuFor = id;
  }

  function watchContentVisibility(entry, id) {
    if (typeof MutationObserver !== "function" || !["starter", "quota_health", "checklist"].includes(id)) return;
    if (entry.observer) return;
    const obs = new MutationObserver(() => scheduleRelayout());
    obs.observe(entry.body, { attributes: true, attributeFilter: ["hidden", "class"], subtree: true, childList: true });
    entry.observer = obs;
  }

  function widgetNode(id) {
    const existing = entries.get(id);
    if (existing) return existing;
    const def = homeLayoutWidget(id);
    if (!def || def.legacy) return null;
    const { isFixed, wrapper, bar, body, resize, resizeGhost, sizeBadge, menu, menuBtn } = buildWidgetTile({
      id, def, editing, onOpenMenu: openMenu,
    });
    if (!isFixed) attachHandlers(wrapper, bar, resize, id);
    const entry = { def, wrapper, body, menu, menuBtn, resizeGhost, sizeBadge, contentBuilt: false, skipped: false, observer: null };
    entries.set(id, entry);
    return entry;
  }

  function ensureContent(entry, id) {
    if (entry.contentBuilt && !entry.skipped) return true;
    const content = typeof buildWidget === "function" ? buildWidget(id) : null;
    entry.contentBuilt = true;
    if (!content) {
      entry.skipped = true;
      return false;
    }
    entry.skipped = false;
    entry.body.replaceChildren(content);
    watchContentVisibility(entry, id);
    return true;
  }

  function placeProjectedWidget(entry, proj, stored) {
    const style = entry.wrapper.style;
    style.gridColumn = `${proj.renderX + 1} / span ${proj.renderW}`;
    style.gridRow = `${proj.renderRow + 1} / span ${proj.renderRowSpan || 1}`;
    style.setProperty("--hw-h-units", String(stored.h));
    const targetPx = stored.h * ROW_UNIT_PX + Math.max(0, stored.h - 1) * GAP_PX;
    if (proj.heightMode === "scroll") {
      style.setProperty("--hw-scroll-h", `${targetPx}px`);
      style.removeProperty("--hw-flow-min-h");
    } else {
      style.removeProperty("--hw-scroll-h");
      if (!entry.def?.exclusiveRow && !entry.def?.builtInFullWidth && stored.h > (entry.def?.h || 0)) {
        style.setProperty("--hw-flow-min-h", `${targetPx}px`);
      } else {
        style.removeProperty("--hw-flow-min-h");
      }
    }
    entry.wrapper.dataset.widgetX = String(stored.x);
    entry.wrapper.dataset.widgetY = String(stored.y);
    entry.wrapper.dataset.widgetW = String(stored.w);
    entry.wrapper.dataset.widgetH = String(stored.h);
    entry.wrapper.dataset.renderW = String(proj.renderW);
    entry.wrapper.dataset.renderRow = String(proj.renderRow);
    entry.wrapper.classList.toggle("is-2d-span", Boolean(proj.is2D));
  }

  function currentContainerWidth() {
    const w = Number(element.getBoundingClientRect?.()?.width) || 0;
    if (w > 0) measuredWidth = w;
    return measuredWidth;
  }

  function syncZoneChildren(zoneGrid, previewEl, projectedItems, selfHiddenNodes = []) {
    const desired = [];
    for (const proj of projectedItems) {
      const entry = entries.get(proj.id);
      const stored = widgetOf(layout, proj.id);
      if (!entry || !stored) continue;
      entry.wrapper.hidden = false;
      placeProjectedWidget(entry, proj, stored);
      desired.push(entry.wrapper);
    }
    for (const node of selfHiddenNodes) { node.hidden = true; desired.push(node); }
    const desiredSet = new Set(desired);
    for (const child of Array.from(zoneGrid.children || [])) {
      if (child !== previewEl && !desiredSet.has(child)) zoneGrid.removeChild(child);
    }
    for (const node of desired) {
      if (node.parentNode !== zoneGrid) zoneGrid.insertBefore(node, previewEl);
    }
    if (previewEl.parentNode !== zoneGrid) zoneGrid.appendChild(previewEl);
  }

  function drawLibrary() {
    libraryList.replaceChildren(...buildLibraryItems({
      layout,
      supportedWidgets: supportedSet,
      onAdd: (id) => commit(addHomeWidget(layout, id)),
    }));
  }

  function toggleFill(key) {
    if (key !== "autoFillWidth" && key !== "autoFillHeight") return;
    commit(setHomeFillOptions(layout, { [key]: layout[key] === false }));
  }

  function updateToolbar() {
    const active = activePreset(layout);
    for (const [id, btn] of presetButtons) {
      const on = active === id;
      btn.classList.toggle("primary", on);
      btn.classList.toggle("ghost", !on);
      btn.setAttribute("aria-pressed", on ? "true" : "false");
    }
    for (const [key, btn] of fillButtons) {
      const on = layout[key] !== false;
      btn.setAttribute("aria-pressed", on ? "true" : "false");
      btn.classList.toggle("is-active", on);
    }
    undoBtn.disabled = !canUndoHomeLayoutHistory(history);
    redoBtn.disabled = !canRedoHomeLayoutHistory(history);
    libraryBtn.setAttribute("aria-expanded", libraryOpen ? "true" : "false");
    libraryBtn.classList.toggle("primary", libraryOpen);
    libraryBtn.classList.toggle("ghost", !libraryOpen);
    statusEl.textContent = statusText;
  }

  function applyLayout(next) {
    layout = normalizeHomeLayout(next);
    element.classList.toggle("is-no-height-fill", layout.autoFillHeight === false);
    element.dataset.autoFillWidth = layout.autoFillWidth ? "1" : "0";
    element.dataset.autoFillHeight = layout.autoFillHeight ? "1" : "0";
    const activeIds = new Set(["feed"]);
    const selfHiddenUpper = [];
    const selfHiddenLower = [];
    for (const widget of layout.widgets) {
      if (!isSupported(widget.id)) {
        const existing = entries.get(widget.id);
        if (existing?.wrapper?.parentNode) existing.wrapper.parentNode.removeChild(existing.wrapper);
        continue;
      }
      if (widget.hidden && widget.id !== "feed") {
        const existing = entries.get(widget.id);
        if (existing?.wrapper?.parentNode) existing.wrapper.parentNode.removeChild(existing.wrapper);
        continue;
      }
      const entry = widgetNode(widget.id);
      if (!entry) continue;
      if (!ensureContent(entry, widget.id)) {
        if (entry.wrapper.parentNode) entry.wrapper.parentNode.removeChild(entry.wrapper);
        continue;
      }
      const hiddenInEdit = Boolean(entry.def?.hideInEdit && editing);
      const selfHidden = widget.id !== "feed" && isContentSelfHidden(entry);
      entry.wrapper.classList.toggle("is-self-hidden", selfHidden);
      if (hiddenInEdit || (selfHidden && !editing)) {
        if (homeWidgetZone(layout, widget.id) === "lower") selfHiddenLower.push(entry.wrapper);
        else selfHiddenUpper.push(entry.wrapper);
        continue;
      }
      activeIds.add(widget.id);
    }
    const projected = projectAdaptiveBoard(layout, { activeIds, containerWidth: currentContainerWidth(), gap: GAP_PX, editing });
    syncZoneChildren(upperGrid, upperPreview, projected.upper.items, selfHiddenUpper);
    syncZoneChildren(lowerGrid, lowerPreview, projected.lower.items, selfHiddenLower);
    upperZone.classList.toggle("is-empty", !projected.upper.items.length);
    lowerZone.classList.toggle("is-empty", !projected.lower.items.length);
    const feedEntry = entries.get("feed");
    if (feedEntry) {
      const storedFeed = widgetOf(layout, "feed");
      feedEntry.wrapper.hidden = false;
      feedEntry.wrapper.dataset.widgetX = "0";
      feedEntry.wrapper.dataset.widgetY = String(storedFeed?.y ?? 0);
      feedEntry.wrapper.dataset.widgetW = String(HOME_GRID_COLUMNS);
      feedEntry.wrapper.dataset.widgetH = String(storedFeed?.h ?? 6);
      if (feedEntry.wrapper.parentNode !== feedSlot) feedSlot.replaceChildren(feedEntry.wrapper);
    }
    if (menuFor && (!widgetOf(layout, menuFor) || widgetOf(layout, menuFor).hidden)) closeMenu();
    updateToolbar();
    drawLibrary();
  }

  function activeIdsFor(targetLayout) {
    const activeIds = new Set(["feed"]);
    for (const widget of targetLayout.widgets) {
      if (!isSupported(widget.id)) continue;
      if (widget.hidden && widget.id !== "feed") continue;
      const entry = entries.get(widget.id);
      if (!entry || entry.skipped) continue;
      const hiddenInEdit = Boolean(entry.def?.hideInEdit && editing);
      const selfHidden = widget.id !== "feed" && isContentSelfHidden(entry);
      if (hiddenInEdit || (selfHidden && !editing)) continue;
      activeIds.add(widget.id);
    }
    return activeIds;
  }

  function applyLiveDragPreview(previewLayout, dragId, { dragHeightPx = 120, animate = true } = {}) {
    const firstRects = animate ? captureTileRects(entries, dragId) : null;
    if (animate) resetFlipStyles(entries, dragId);
    const activeIds = activeIdsFor(previewLayout);
    activeIds.add(dragId);
    const projected = projectAdaptiveBoard(previewLayout, {
      activeIds,
      containerWidth: currentContainerWidth(),
      gap: GAP_PX,
      editing: true,
    });
    const updateZoneSiblings = (projectedItems) => {
      for (const proj of projectedItems) {
        if (proj.id === dragId) continue;
        const entry = entries.get(proj.id);
        const stored = widgetOf(previewLayout, proj.id);
        if (!entry || !stored) continue;
        placeProjectedWidget(entry, proj, stored);
      }
    };
    updateZoneSiblings(projected.upper.items);
    updateZoneSiblings(projected.lower.items);

    const upperDrag = projected.upper.items.find((item) => item.id === dragId);
    const lowerDrag = projected.lower.items.find((item) => item.id === dragId);
    const dragProj = upperDrag || lowerDrag;
    const dragZone = upperDrag ? "upper" : "lower";
    upperPreview.hidden = !dragProj || dragZone !== "upper";
    lowerPreview.hidden = !dragProj || dragZone !== "lower";
    if (dragProj) {
      const activePreview = dragZone === "upper" ? upperPreview : lowerPreview;
      const storedDrag = widgetOf(previewLayout, dragId);
      activePreview.style.gridColumn = `${dragProj.renderX + 1} / span ${dragProj.renderW}`;
      activePreview.style.gridRow = `${dragProj.renderRow + 1} / span ${dragProj.renderRowSpan || 1}`;
      activePreview.style.minHeight = `${dragHeightPx}px`;
      activePreview.dataset.previewSize = `${dragProj.renderW}×${storedDrag?.h ?? 4}`;
    }
    upperZone.classList.toggle("is-empty", !projected.upper.items.length);
    lowerZone.classList.toggle("is-empty", !projected.lower.items.length);
    if (animate && firstRects) playFlipAnimation(entries, firstRects, dragId);
  }

  function scheduleRelayout() {
    if (interactionBusy) { pendingRelayout = true; return; }
    if (relayoutRaf) return;
    if (typeof requestAnimationFrame === "function") {
      relayoutRaf = requestAnimationFrame(() => {
        relayoutRaf = 0;
        if (interactionBusy) { pendingRelayout = true; return; }
        if (element.isConnected) applyLayout(layout);
      });
    } else {
      applyLayout(layout);
    }
  }

  function scheduleSave() {
    statusText = t("home.layout.saving");
    updateToolbar();
    clearTimeout(timer);
    timer = setTimeout(() => { timer = 0; saveNow(); }, debounceMs);
  }

  async function saveNow() {
    const seq = ++saveSeq;
    const snapshot = layout;
    try {
      const saved = await saveLayout(snapshot);
      if (seq !== saveSeq) return;
      if (saved && saved.v === 2 && !sameHomeLayout(saved, snapshot)) {
        layout = normalizeHomeLayout(saved);
        history = { ...history, present: layout };
        if (interactionBusy) pendingRelayout = true;
        else applyLayout(layout);
      }
      statusText = t("home.layout.saved");
    } catch (err) {
      if (seq === saveSeq) statusText = err?.message || t("home.layout.save_failed");
    }
    updateToolbar();
  }

  function flushSave() {
    if (!timer) return;
    clearTimeout(timer);
    timer = 0;
    saveNow();
  }

  function commit(next, { save = true } = {}) {
    closeMenu();
    const normalized = normalizeHomeLayout(next);
    const updated = commitHomeLayoutHistory(history, normalized);
    if (updated === history) { applyLayout(layout); return; }
    history = updated;
    layout = history.present;
    applyLayout(layout);
    onLayoutChange?.(layout);
    if (save) scheduleSave();
  }

  function undo() {
    closeMenu();
    const next = undoHomeLayoutHistory(history);
    if (next === history) return;
    history = next;
    layout = history.present;
    applyLayout(layout);
    onLayoutChange?.(layout);
    scheduleSave();
  }

  function redo() {
    closeMenu();
    const next = redoHomeLayoutHistory(history);
    if (next === history) return;
    history = next;
    layout = history.present;
    applyLayout(layout);
    onLayoutChange?.(layout);
    scheduleSave();
  }

  function setLibraryOpen(open) {
    libraryOpen = Boolean(open);
    if (libraryOpen) closeMenu();
    library.hidden = !libraryOpen;
    drawLibrary();
    updateToolbar();
  }

  function setEditing(next) {
    editing = next === undefined ? !editing : Boolean(next);
    element.classList.toggle("is-editing", editing);
    upperGrid.classList.toggle("is-editing", editing);
    lowerGrid.classList.toggle("is-editing", editing);
    element.dataset.editing = editing ? "1" : "0";
    toolbar.hidden = !editing;
    for (const entry of entries.values()) {
      if (entry.def?.exclusiveRow || entry.def?.builtInFullWidth) continue;
      if (editing) entry.wrapper.setAttribute("tabindex", "0");
      else entry.wrapper.removeAttribute("tabindex");
    }
    if (!editing) {
      closeMenu();
      setLibraryOpen(false);
      flushSave();
    }
    applyLayout(layout);
    return editing;
  }

  function gridMetrics(gridEl) {
    const rect = gridEl.getBoundingClientRect?.() || { left: 0, top: 0, width: 0, bottom: 0 };
    const style = typeof getComputedStyle === "function" ? getComputedStyle(gridEl) : null;
    const gap = parseFloat(style?.columnGap || style?.gap || "") || GAP_PX;
    const width = Number(rect?.width) || measuredWidth || 1200;
    const colWidth = Math.max(1, (width - gap * (HOME_GRID_COLUMNS - 1)) / HOME_GRID_COLUMNS);
    return { rect, gap, width, rowHeight: ROW_UNIT_PX, colWidth };
  }

  function isNarrow() {
    try {
      if (typeof window !== "undefined" && typeof window.matchMedia === "function") {
        return Boolean(window.matchMedia("(max-width: 760px)").matches);
      }
      if (typeof window !== "undefined" && Number(window.innerWidth) > 0) {
        return window.innerWidth <= 760;
      }
      return false;
    } catch { return false; }
  }

  function pointerTarget() {
    return typeof window !== "undefined" && typeof window.addEventListener === "function" ? window : document;
  }

  function hideDropPreviews() {
    upperPreview.hidden = true;
    lowerPreview.hidden = true;
    upperPreview.style.minHeight = "";
    lowerPreview.style.minHeight = "";
  }

  function startDrag(id, ev) {
    if (!editing || isNarrow() || interactionBusy) return;
    if (ev?.button !== undefined && ev.button !== 0) return;
    if (isDragExcludedTarget(ev?.target)) return;
    const entry = entries.get(id);
    const widget = widgetOf(layout, id);
    const feed = widgetOf(layout, "feed");
    if (!entry || !widget || !feed) return;
    ev?.preventDefault?.();
    closeMenu();
    const baseLayout = layout;
    const startZone = homeWidgetZone(baseLayout, id);
    startBoardWidgetDrag({
      id,
      ev,
      entry,
      widget,
      baseLayout,
      startZone,
      boardEl: element,
      upperGrid,
      lowerGrid,
      feedSlot,
      entries,
      onBusyChange: (busy) => { interactionBusy = busy; },
      onPreviewLayout: (previewLayout, opts) => applyLiveDragPreview(previewLayout, id, opts),
      onCommit: (nextLayout) => {
        hideDropPreviews();
        const shouldRefresh = pendingRelayout;
        pendingRelayout = false;
        commit(nextLayout);
        if (shouldRefresh) refreshWidgets();
      },
      onCancel: (restoreLayout) => {
        hideDropPreviews();
        const shouldRefresh = pendingRelayout;
        pendingRelayout = false;
        applyLayout(restoreLayout);
        if (shouldRefresh) refreshWidgets();
      },
    });
  }

  function startResize(id, ev) {
    if (!editing || isNarrow() || interactionBusy) return;
    if (ev?.button !== undefined && ev.button !== 0) return;
    const entry = entries.get(id);
    const widget = widgetOf(layout, id);
    const def = homeLayoutWidget(id);
    if (!entry || !widget || !def || def.exclusiveRow || def.builtInFullWidth) return;
    ev?.preventDefault?.();
    ev?.stopPropagation?.();
    closeMenu();
    interactionBusy = true;
    const zoneGrid = homeWidgetZone(layout, id) === "lower" ? lowerGrid : upperGrid;
    const maxW = Math.min(def.maxW || HOME_GRID_COLUMNS, HOME_GRID_COLUMNS);
    const maxH = Math.min(def.maxH || HOME_GRID_MAX_HEIGHT, HOME_GRID_MAX_ROWS - widget.y);
    let target = { w: widget.w, h: widget.h };
    const startRect = entry.wrapper.getBoundingClientRect?.() || { left: 0, top: 0 };

    const applyLive = (size, metrics = gridMetrics(zoneGrid)) => {
      target = size;
      const liveX = Math.min(widget.x, HOME_GRID_COLUMNS - size.w);
      const effMinW = minColsForWidth(def, metrics.width, metrics.gap);
      const livePx = Math.round(columnsPixelWidth(size.w, metrics.width, metrics.gap));
      const liveH = size.h * ROW_UNIT_PX + Math.max(0, size.h - 1) * GAP_PX;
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
        ? `${size.w}×${size.h} (${livePx}×${liveH}px) · ${t("home.layout.at_min")}`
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
    const targetWin = pointerTarget();
    const cleanup = () => {
      targetWin.removeEventListener?.("pointermove", onMove);
      targetWin.removeEventListener?.("pointerup", onUp);
      targetWin.removeEventListener?.("pointercancel", onUp);
      targetWin.removeEventListener?.("keydown", onKey);
      targetWin.removeEventListener?.("blur", onCancel);
      entry.wrapper.classList.remove("is-resizing");
      if (entry.resizeGhost) entry.resizeGhost.hidden = true;
      entry.sizeBadge.hidden = true;
      interactionBusy = false;
    };
    const onCancel = () => {
      cleanup();
      pendingRelayout = false;
      applyLayout(layout);
    };
    const onKey = (keyEv) => {
      if (keyEv?.key !== "Escape") return;
      keyEv.preventDefault?.();
      onCancel();
    };
    const onUp = (upEv) => {
      const cancelled = upEv?.type === "pointercancel";
      cleanup();
      pendingRelayout = false;
      if (cancelled) { applyLayout(layout); return; }
      if (target.w !== widget.w || target.h !== widget.h) commit(resizeHomeWidget(layout, id, target.w, target.h));
      else applyLayout(layout);
    };
    targetWin.addEventListener("pointermove", onMove);
    targetWin.addEventListener("pointerup", onUp);
    targetWin.addEventListener("pointercancel", onUp);
    targetWin.addEventListener?.("keydown", onKey);
    targetWin.addEventListener?.("blur", onCancel);
  }

  function onWidgetKey(id, ev) {
    if (!editing || isInteractiveTarget(ev?.target)) return;
    const delta = { ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [0, -1], ArrowDown: [0, 1] }[ev?.key];
    if (!delta) return;
    ev?.preventDefault?.();
    commit(moveHomeWidgetBy(layout, id, delta[0], delta[1]));
  }

  function attachHandlers(wrapper, _bar, resize, id) {
    wrapper.addEventListener?.("pointerdown", (ev) => startDrag(id, ev));
    resize.addEventListener?.("pointerdown", (ev) => startResize(id, ev));
    wrapper.addEventListener?.("keydown", (ev) => onWidgetKey(id, ev));
  }

  function detachGlobal() {
    document.removeEventListener?.("pointerdown", onDocPointer);
    document.removeEventListener?.("keydown", onDocKey);
    resizeObs?.disconnect?.();
    for (const entry of entries.values()) entry.observer?.disconnect?.();
  }

  const onDocPointer = (ev) => {
    if (!element.isConnected) { detachGlobal(); return; }
    if (!menuFor && !libraryOpen) return;
    const target = ev?.target;
    if (target?.closest?.(".hw-widget-menu, [data-home-widget-menu], [data-home-widget-menu-panel], .hw-library, [data-home-board-library-toggle]")) return;
    closeMenu();
    if (libraryOpen) setLibraryOpen(false);
  };
  const onDocKey = (ev) => {
    if (!element.isConnected) { detachGlobal(); return; }
    if (ev?.key !== "Escape") return;
    if (menuFor) { closeMenu(); return; }
    if (libraryOpen) setLibraryOpen(false);
  };
  document.addEventListener?.("pointerdown", onDocPointer);
  document.addEventListener?.("keydown", onDocKey);

  let resizeObs = null;
  if (typeof ResizeObserver === "function") {
    resizeObs = new ResizeObserver((obsEntries) => {
      const width = Number(obsEntries?.[0]?.contentRect?.width) || 0;
      if (width > 0 && Math.abs(width - measuredWidth) >= 8) {
        measuredWidth = width;
        scheduleRelayout();
      }
    });
    resizeObs.observe(element);
  }

  /** Keep board's in-memory layout.feed synced when Feed switches reading/waterfall/lines. */
  function syncFeedMode(mode, surface = "full") {
    if (!["reading", "waterfall", "lines"].includes(mode)) return;
    const key = surface === "simple" ? "simple" : "full";
    if (layout.feed?.[key] === mode) return;
    layout = normalizeHomeLayout({ ...layout, feed: { ...layout.feed, [key]: mode } });
    history = { ...history, present: layout };
    updateToolbar();
  }

  /** Refresh mounted widget bodies in place without rebuilding the board or exiting edit mode. */
  function refreshWidgets(ids = null) {
    const targetIds = ids ? new Set(ids) : null;
    let relayoutNeeded = false;
    for (const widget of layout.widgets) {
      if (!isSupported(widget.id) || (targetIds && !targetIds.has(widget.id))) continue;
      const entry = entries.get(widget.id);
      if (!entry) continue;
      if (widget.hidden && widget.id !== "feed") { entry.contentBuilt = false; entry.skipped = false; continue; }
      if (interactionBusy) { pendingRelayout = true; continue; }
      const wasSkipped = entry.skipped;
      const wasSelfHidden = widget.id !== "feed" && isContentSelfHidden(entry);
      const content = typeof buildWidget === "function" ? buildWidget(widget.id) : null;
      entry.contentBuilt = true;
      if (!content) {
        entry.skipped = true;
        entry.body.replaceChildren();
        if (!wasSkipped) relayoutNeeded = true;
      } else {
        entry.skipped = false;
        entry.body.replaceChildren(content);
        watchContentVisibility(entry, widget.id);
        if (wasSkipped || (widget.id !== "feed" && isContentSelfHidden(entry)) !== wasSelfHidden) relayoutNeeded = true;
      }
    }
    if (relayoutNeeded && !interactionBusy) applyLayout(layout);
  }

  /** Adopt an external layout update (e.g. PROFILE_REFRESHED) without interrupting editing or drag. */
  function syncExternalLayout(nextLayout) {
    if (editing || interactionBusy) return false;
    const normalized = normalizeHomeLayout(nextLayout || homeLayoutFor());
    if (sameHomeLayout(normalized, layout)) return false;
    layout = normalized;
    history = createHomeLayoutHistory(layout);
    applyLayout(layout);
    return true;
  }

  applyLayout(layout);

  return {
    element,
    layout: () => layout,
    history: () => history,
    setEditing,
    toggleEdit: (force) => setEditing(force === undefined ? !editing : force),
    isEditing: () => editing,
    applyLayout,
    syncExternalLayout,
    refreshWidgets,
    destroy: detachGlobal,
    relayout: () => (interactionBusy ? (pendingRelayout = true) : applyLayout(layout)),
    scheduleRelayout,
    dropWidget: (id, intent) => commit(dropHomeWidget(layout, id, intent)),
    syncFeedMode,
    setLibraryOpen,
    openMenu,
    closeMenu,
    undo,
    redo,
    flushSave,
    moveWidget: (id, dx, dy) => commit(moveHomeWidgetBy(layout, id, dx, dy)),
    moveWidgetToZone: (id, zone) => commit(moveHomeWidgetToZone(layout, id, zone)),
    resizeWidget: (id, w, hVal) => commit(resizeHomeWidget(layout, id, w, hVal)),
    addWidget: (id) => commit(addHomeWidget(layout, id)),
    removeWidget: (id) => commit(removeHomeWidget(layout, id)),
    applyPreset: (id) => { closeMenu(); commit(presetHomeLayout(id)); },
    setFillOptions: (opts) => commit(setHomeFillOptions(layout, opts)),
  };
}
