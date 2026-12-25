// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The project's roadmap (T-0754): its few turning points as routes that fork,
// join and stop.  Shown by the Map page's Roadmap view (views/map.js) and by
// the graph's Roadmap layout, over the canvas of a GraphView (attachRoadmap,
// loaded on demand by graph.js).  The document comes from
// GET /api/project/roadmap and agents keep it (store/roadmap.go).  A topic or
// line page passes roadmapScope (T-0772): its own roadmap, or the part of the
// project's that comes from its units.
//
// Viewing (T-0833): mouse wheel zooms around the cursor, right-drag (or
// left-drag on touch) pans, trackpad two-finger scroll pans, Ctrl/Cmd+wheel
// or a WebKit pinch zooms around the cursor and can pan in the same gesture,
// and the panel can go full screen.  Pure view maths: roadmap-view-model.js.
import { api } from "./api.js";
import { clear, h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { layoutRoadmap, NOW_W } from "./graph-roadmap-model.js";
import { applyLaneLabelScale, buildLaneRows, diffKind, diffSig, laneLabelEntries, traceLineage } from "./graph-roadmap-lane-labels.js";
import {
  clampScale, clampScroll, dragScroll, fitWidthScale, panScroll, pinchScrollView,
  pinchWheelFactor, wheelFactor, wheelIntent, wheelPanDelta, zoomScrollAt,
} from "./roadmap-view-model.js";
import { svgEl } from "./widgets/widget-shared.js";

const KINDS = ["start", "ok", "merge", "turn", "fail"];
const DATES_H = 26;
const shortDate = (date) => date.slice(5);
const bandLabel = (band) => (band.from === band.to ? shortDate(band.from) : `${shortDate(band.from)} – ${shortDate(band.to)}`);

function mark(kind, x, y, color) {
  const at = { class: `rm-mark rm-${kind}`, style: `--rm:${color}` };
  if (kind === "turn") return svgEl("path", { ...at, d: `M${x} ${y - 9}l9 9-9 9-9-9z` });
  if (kind === "merge") {
    return svgEl("g", { class: "rm-merge-group", style: `--rm:${color}` },
      svgEl("circle", { class: "rm-mark rm-merge-outer", cx: x, cy: y, r: 8.5 }),
      svgEl("circle", { class: "rm-merge-core", cx: x, cy: y, r: 3.8 }));
  }
  const dot = svgEl("circle", { ...at, cx: x, cy: y, r: 7.5 });
  return kind === "fail"
    ? svgEl("g", {}, dot, svgEl("path", { class: "rm-cross", d: `M${x - 3.2} ${y - 3.2}l6.4 6.4m0-6.4l-6.4 6.4` })) : dot;
}

const textEl = (attrs, text) => { const el = svgEl("text", attrs); el.textContent = text; return el; };
const stalledHint = (item) => t("graph.roadmap.stalled_hint", { days: item.stalledDays || 0, date: item.lastDate || "" });
const stalledBadge = (item) => (item?.stalled
  ? h("em", { class: "rm-stalled-badge", title: stalledHint(item) }, t("graph.roadmap.stalled_badge"))
  : null);

/** The roadmap element: { el, show(on), zoomBy, resetView, captureAnchor, restoreAnchor, destroy }. */
export function createRoadmap({ onSelect, onError, onOpenSettings, roadmapScope = "", renderEmpty = null }) {
  const head = h("div", { class: "graph-roadmap-head" });
  const scroll = h("div", { class: "graph-roadmap-scroll", tabindex: "0", role: "region", "aria-label": t("graph.layout_roadmap") });
  const detail = h("div", { class: "graph-roadmap-detail hidden", role: "status" });
  const root = h("div", { class: "graph-roadmap hidden" }, head, scroll, detail);
  let destroyed = false, on = false, revision = null, canvas = null, scale = 1, timer = 0, picked = "";
  let baseWidth = 0, applyScale = null, hasPositioned = false, rendering = false;
  let renderedDocKey = "", renderedDerived = false, pendingSync = false;
  // Preview doc (Map > Roadmap review, T-0818) overrides stored roadmap until null.
  let overrideDoc = null, overrideKey = "", overrideOn = false, overrideHighlight = null, overrideSig = "", at = null;
  const docKey = (doc, sig = "") => (doc ? `${JSON.stringify(doc)}\x00${sig}` : "");
  scroll.addEventListener("scroll", () => {
    if (rendering || !root.isConnected || !canvas) return;
    at = { left: scroll.scrollLeft, top: scroll.scrollTop };
    hasPositioned = true;
  }, { passive: true });

  const currentView = () => ({ scale, left: scroll.scrollLeft, top: scroll.scrollTop });
  const captureViewportTarget = () => {
    const pos = root.isConnected && canvas ? { left: scroll.scrollLeft, top: scroll.scrollTop } : (at || { left: 0, top: 0 });
    return { first: !hasPositioned, left: pos.left, top: pos.top };
  };
  const pointInScroll = (event) => { const r = scroll.getBoundingClientRect(); return { x: event.clientX - r.left, y: event.clientY - r.top }; };
  const maxScroll = () => ({ left: Math.max(0, scroll.scrollWidth - scroll.clientWidth), top: Math.max(0, scroll.scrollHeight - scroll.clientHeight) });
  const setView = (view) => {
    scale = clampScale(view.scale);
    if (!canvas) return;
    applyScale?.(scale);
    if (!root.isConnected) {
      if (Number.isFinite(view.left) && Number.isFinite(view.top)) at = { left: view.left, top: view.top };
      return;
    }
    const bounds = maxScroll();
    const next = clampScroll({ scale, left: view.left, top: view.top }, bounds.left, bounds.top);
    scroll.scrollLeft = next.left; scroll.scrollTop = next.top;
    at = { left: scroll.scrollLeft, top: scroll.scrollTop };
    hasPositioned = true;
  };

  // Wheel / trackpad --------------------------------------------------------
  let zoomPointer = null, safariGesture = null, gestureEndTimer = 0, pan = null, touchBase = null;
  const touches = new Map();
  const isGesturing = () => pan !== null || touchBase !== null || safariGesture !== null;
  const flushPendingSync = () => { if (!pendingSync || isGesturing() || destroyed || !on) return; pendingSync = false; load(); };
  const endSafariGesture = () => { safariGesture = null; zoomPointer = null; clearTimeout(gestureEndTimer); flushPendingSync(); };

  scroll.addEventListener("wheel", (event) => {
    if (!canvas) return;
    if (safariGesture) { event.preventDefault(); return; } // handled by gesturechange
    const intent = wheelIntent(event);
    if (intent === "none") return;
    event.preventDefault(); // the page never scrolls under the roadmap
    const height = scroll.clientHeight;
    if (intent === "pan") {
      zoomPointer = null;
      const pan = wheelPanDelta(event.deltaX, event.deltaY, event.deltaMode, height);
      if (pan.x || pan.y) setView(panScroll(currentView(), pan.x, pan.y));
      return;
    }
    const p = pointInScroll(event), view = currentView();
    if (intent === "zoom") {
      zoomPointer = null;
      const factor = wheelFactor(event.deltaY, event.deltaMode, height);
      if (factor !== 1) setView(zoomScrollAt(view, view.scale * factor, p.x, p.y));
      return;
    }
    // Trackpad pinch (Ctrl/Cmd+wheel): zoom around the cursor and follow the
    // moving cursor / horizontal wheel part so one gesture can also pan.
    const factor = pinchWheelFactor(event.deltaY, event.deltaMode, height);
    const pan = wheelPanDelta(event.deltaX, 0, event.deltaMode, height);
    const now = Date.now();
    const moved = zoomPointer && now - zoomPointer.t < 250 ? p : null;
    let next = factor === 1 ? view : zoomScrollAt(view, view.scale * factor, p.x, p.y);
    const dx = pan.x - (moved ? p.x - moved.x : 0);
    const dy = moved ? -(p.y - moved.y) : 0;
    if (dx || dy) next = panScroll(next, dx, dy);
    setView(next);
    zoomPointer = { x: p.x, y: p.y, t: now };
  }, { passive: false });

  // WebKit/macOS trackpad GestureEvents carry scale and the moving midpoint,
  // so one pinch can zoom around the fingers and pan with the midpoint.
  scroll.addEventListener("gesturestart", (event) => {
    if (!canvas) return;
    event.preventDefault();
    clearTimeout(gestureEndTimer);
    safariGesture = { view: currentView(), mid: pointInScroll(event) };
    zoomPointer = null;
  }, { passive: false });
  scroll.addEventListener("gesturechange", (event) => {
    if (!canvas || !safariGesture) return;
    event.preventDefault();
    const nextScale = Number.isFinite(event.scale) && event.scale > 0 ? event.scale : 1;
    setView(pinchScrollView(safariGesture.view, 1, nextScale, safariGesture.mid, pointInScroll(event)));
  }, { passive: false });
  scroll.addEventListener("gestureend", (event) => {
    if (!canvas) return;
    event.preventDefault();
    clearTimeout(gestureEndTimer);
    gestureEndTimer = setTimeout(endSafariGesture, 120);
  }, { passive: false });

  // Pointer: right-drag pans, touch drags and pinches -----------------------
  let suppressClick = false, suppressTimer = 0;
  const armSuppressClick = () => {
    suppressClick = true;
    clearTimeout(suppressTimer);
    suppressTimer = setTimeout(() => { suppressClick = false; }, 400);
  };
  const beginPan = (event, mouseFallback = false) => {
    pan = {
      id: mouseFallback ? null : event.pointerId, mouseFallback,
      startX: event.clientX, startY: event.clientY, start: currentView(), moved: false,
    };
    scroll.classList.add("is-panning");
  };
  const movePan = (event) => {
    const dx = event.clientX - pan.startX, dy = event.clientY - pan.startY;
    if (!pan.moved && Math.abs(dx) + Math.abs(dy) <= 2) return;
    pan.moved = true;
    setView(dragScroll(pan.start, dx, dy));
  };
  const endPan = () => { pan = null; scroll.classList.remove("is-panning"); flushPendingSync(); };
  const capture = (pointerId) => {
    try { scroll.setPointerCapture?.(pointerId); } catch { /* ignore */ }
  };

  const startTouchBase = () => {
    const entries = [...touches.entries()];
    if (!entries.length) { touchBase = null; flushPendingSync(); return; }
    if (entries.length >= 2) {
      const [id1, a] = entries[0], [id2, b] = entries[1];
      touchBase = {
        kind: "pinch", start: currentView(), dist: Math.hypot(a.x - b.x, a.y - b.y),
        mid: { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 },
      };
      armSuppressClick();
      capture(id1); capture(id2);
    } else {
      const [id, from] = entries[0];
      touchBase = { kind: "pan", id, start: currentView(), from: { ...from }, moved: false };
    }
  };
  const moveTouchBase = () => {
    if (!touchBase) return;
    const pts = [...touches.values()];
    if (touchBase.kind === "pinch" && pts.length >= 2) {
      const dist = Math.hypot(pts[0].x - pts[1].x, pts[0].y - pts[1].y);
      const mid = { x: (pts[0].x + pts[1].x) / 2, y: (pts[0].y + pts[1].y) / 2 };
      armSuppressClick();
      setView(pinchScrollView(touchBase.start, touchBase.dist, dist, touchBase.mid, mid));
      return;
    }
    if (touchBase.kind === "pan" && pts.length === 1) {
      const dx = pts[0].x - touchBase.from.x, dy = pts[0].y - touchBase.from.y;
      if (!touchBase.moved) {
        if (Math.abs(dx) + Math.abs(dy) <= 4) return;
        touchBase.moved = true;
        armSuppressClick();
        capture(touchBase.id);
      }
      setView(dragScroll(touchBase.start, dx, dy));
    }
  };

  scroll.addEventListener("pointerdown", (event) => {
    if (!canvas) return;
    const type = event.pointerType || "mouse";
    if (type === "mouse") {
      if (event.button !== 2) return;
      event.preventDefault();
      beginPan(event);
      capture(event.pointerId);
      return;
    }
    if (type === "touch") {
      if (event.button !== undefined && event.button !== 0) return;
      if (!touches.size) { suppressClick = false; clearTimeout(suppressTimer); }
      touches.set(event.pointerId, pointInScroll(event));
      startTouchBase();
    }
  });
  scroll.addEventListener("pointermove", (event) => {
    if (!canvas) return;
    if (pan && pan.id === event.pointerId) { movePan(event); return; }
    if (event.pointerType === "touch" && touches.has(event.pointerId)) {
      touches.set(event.pointerId, pointInScroll(event));
      moveTouchBase();
    }
  });
  const endPointer = (event) => {
    if (pan && pan.id === event.pointerId) {
      endPan();
      try { scroll.releasePointerCapture?.(event.pointerId); } catch { /* ignore */ }
      return;
    }
    if (touches.delete(event.pointerId)) startTouchBase();
  };
  scroll.addEventListener("pointerup", endPointer);
  scroll.addEventListener("pointercancel", endPointer);
  scroll.addEventListener("lostpointercapture", (event) => {
    if (pan && pan.id === event.pointerId) endPan();
  });

  // Some browser/OS gesture stacks consume right-button pointermove. Keep a
  // mouse-event fallback for right-drag panning (graph.js does the same).
  scroll.addEventListener("mousedown", (event) => {
    if (!canvas || event.button !== 2 || pan) return;
    event.preventDefault();
    beginPan(event, true);
    const move = (ev) => { if (pan?.mouseFallback) movePan(ev); };
    const up = (ev) => {
      if (ev.button !== 2) return;
      window.removeEventListener("mousemove", move, true);
      window.removeEventListener("mouseup", up, true);
      if (pan?.mouseFallback) endPan();
    };
    window.addEventListener("mousemove", move, true);
    window.addEventListener("mouseup", up, true);
  });
  scroll.addEventListener("contextmenu", (event) => event.preventDefault());
  scroll.addEventListener("auxclick", (event) => { if (event.button === 2) event.preventDefault(); });
  scroll.addEventListener("dragstart", (event) => event.preventDefault());
  scroll.addEventListener("selectstart", (event) => event.preventDefault());
  // A touch pan/pinch must not also click the step it started on.
  scroll.addEventListener("click", (event) => {
    if (!suppressClick) return;
    suppressClick = false;
    clearTimeout(suppressTimer);
    event.preventDefault();
    event.stopPropagation();
  }, true);

  let currentSvg = null, currentEdges = [];
  function applyTrace(seedIds) {
    if (!currentSvg) return;
    if (!seedIds || !seedIds.length) {
      currentSvg.classList.remove("rm-tracing");
      for (const el of currentSvg.querySelectorAll(".is-hi")) el.classList.remove("is-hi");
      return;
    }
    const { pointIds, edgeIds } = traceLineage(seedIds, currentEdges);
    currentSvg.classList.add("rm-tracing");
    for (const el of currentSvg.querySelectorAll(".rm-point")) el.classList.toggle("is-hi", pointIds.has(el.dataset.id));
    for (const el of currentSvg.querySelectorAll(".rm-edge[data-edge-id]")) el.classList.toggle("is-hi", edgeIds.has(el.dataset.edgeId));
  }

  function showDetail(point, byId, out) {
    picked = point.id;
    for (const el of scroll.querySelectorAll(".rm-point")) el.classList.toggle("on", el.dataset.id === picked);
    applyTrace([picked]);
    const guessed = (point.from || []).filter((id) => !(point.linked || []).includes(id)).map((id) => byId.get(id)?.label).filter(Boolean);
    const kindKey = point.displayKind || point.kind;
    const parents = (point.from || []).map((id) => byId.get(id)).filter(Boolean);
    const children = (out?.points || []).filter((p) => (p.from || []).includes(point.id));
    const branchInfo = (point.branchLabel || point.branchPurposeText) ? h("div", { class: "graph-roadmap-detail-branch", style: `--rm:${point.color}` },
      h("span", { class: "rm-branch-dot" }),
      point.branchLabel ? h("strong", null, point.branchLabel) : null,
      point.branchPurposeText && point.branchPurposeText !== point.branchLabel ? h("span", { class: "muted" }, point.branchPurposeText) : null,
      point.branchStalled
        ? h("span", { class: "rm-branch-state is-stalled" }, t("graph.roadmap.stalled_badge"))
        : point.branchStatus ? h("span", { class: `rm-branch-state is-${point.branchStatus}` }, t(`graph.roadmap.branch_${point.branchStatus}`)) : null) : null;
    const jumpRow = (labelKey, list) => (list.length ? h("div", { class: "graph-roadmap-relations" },
      h("span", { class: "muted" }, t(labelKey)),
      list.map((target) => h("button", {
        class: "btn sm ghost rm-rel-chip", type: "button", style: `--rm:${target.color}`,
        onclick: () => showDetail(target, byId, out),
      }, h("i", { class: "rm-rel-dot" }), target.label))) : null);
    const diff = diffKind(point.id, overrideHighlight?.addedPointIds, overrideHighlight?.removedPointIds);
    clear(detail);
    detail.append(...[
      h("div", { class: "graph-roadmap-detail-head" },
        h("strong", null, point.label),
        diff ? h("span", { class: `rm-diff-badge is-diff-${diff}`, "data-roadmap-diff-badge": diff },
          t(diff === "added" ? "graph.roadmap.diff_added_badge" : "graph.roadmap.diff_removed_badge")) : null,
        h("span", null, [point.date, t(`graph.roadmap.kind.${kindKey}`), point.owner ? t("graph.roadmap.owner") : ""].filter(Boolean).join(" · ")),
        h("button", {
          class: "btn sm ghost", type: "button", "aria-label": t("graph.roadmap.close"),
          onclick: () => {
            picked = "";
            detail.classList.add("hidden");
            scroll.querySelector(".rm-point.on")?.classList.remove("on");
            applyTrace([]);
          },
        }, "×")),
      branchInfo,
      point.note ? h("p", null, point.note) : null,
      jumpRow(parents.length >= 2 ? "graph.roadmap.merged_from" : "graph.roadmap.from_step", parents),
      jumpRow("graph.roadmap.next_steps", children),
      guessed.length ? h("p", { class: "muted" }, t("graph.roadmap.unlinked", { steps: guessed.join(" / ") })) : null,
      h("div", { class: "graph-roadmap-sources" }, (point.units || []).map((unit) => (unit.found
        ? h("button", {
          class: "btn sm", type: "button", title: unit.title,
          onclick: (event) => onSelect?.({ id: unit.uid, uid: unit.uid }, false, event),
        }, h("b", null, unit.uid), h("span", null, unit.title))
        : h("span", { class: "muted" }, t("graph.roadmap.missing", { uid: unit.uid }))))),
    ].filter(Boolean));
    detail.classList.remove("hidden");
  }

  function pointEl(point, byId, out) {
    const open = () => showDetail(point, byId, out);
    const kindKey = point.displayKind || point.kind;
    const diff = diffKind(point.id, overrideHighlight?.addedPointIds, overrideHighlight?.removedPointIds);
    const el = svgEl("g", {
      class: `rm-point${point.id === picked ? " on" : ""}${diff ? ` is-diff-${diff}` : ""}`, "data-id": point.id, tabindex: 0, role: "button",
      "aria-label": `${point.date} ${t(`graph.roadmap.kind.${kindKey}`)} ${point.label}`,
    },
    diff ? svgEl("rect", { class: `rm-diff-bg is-diff-${diff}`, x: point.x - 14, y: point.y - 16, width: 124, height: 34 + point.lines.length * 15, rx: 8 }) : null,
    svgEl("rect", { class: "rm-hit", x: point.x - 12, y: point.y - 14, width: 120, height: 30 + point.lines.length * 15, rx: 5 }),
    mark(kindKey, point.x, point.y, point.color),
    point.lines.map((line, i) => textEl({ class: "rm-label", x: point.x - 9, y: point.y + 24 + i * 15 }, line)),
    point.owner ? textEl({ class: "rm-owner", x: point.x + 12, y: point.y - 7 }, t("graph.roadmap.owner_short")) : null);
    el.addEventListener("click", open);
    el.addEventListener("mouseenter", () => { if (!picked) applyTrace([point.id]); });
    el.addEventListener("mouseleave", () => { if (!picked) applyTrace([]); });
    el.addEventListener("keydown", (event) => {
      if (event.key === "Enter" || event.key === " ") { event.preventDefault(); open(); }
    });
    return el;
  }

  function render(doc, derived, target = null) {
    rendering = true;
    try {
      clear(head); clear(scroll);
      canvas = null;
      applyScale = null;
      currentSvg = null;
      currentEdges = [];
      baseWidth = 0;
      if (!doc) {
        detail.classList.add("hidden");
        const customEmpty = typeof renderEmpty === "function" ? renderEmpty({ scope: roadmapScope }) : null;
        if (customEmpty) { scroll.append(customEmpty); return; }
        const empty = roadmapScope
          ? [h("strong", null, t("graph.roadmap.empty_scoped")), h("p", null, t("graph.roadmap.empty_scoped_help"))]
          : [h("strong", null, t("graph.roadmap.empty")), h("p", null, t("graph.roadmap.empty_help"))];
        if (onOpenSettings) empty.push(h("button", {
          class: "btn sm primary graph-roadmap-settings", type: "button",
          onclick: () => onOpenSettings(),
        }, icon("clock", "sm"), t("graph.roadmap.open_settings")));
        scroll.append(h("div", { class: "graph-roadmap-empty" }, empty));
        return;
      }
      const out = layoutRoadmap(doc);
      const branches = out.branches || [];
      const tails = out.tails || [];
      const stops = out.stops || [];
      const hasStalled = out.lanes.some((lane) => lane.stalled) || tails.some((tail) => tail.stalled);
      const byId = new Map(out.points.map((point) => [point.id, point]));
      const laneRows = buildLaneRows(out);
      const hl = overrideHighlight;
      const hasAdded = Boolean(hl && (out.points.some((p) => hl.addedPointIds?.has(p.id)) || out.lanes.some((l) => hl.addedLaneIds?.has(l.id))));
      const hasRemoved = Boolean(hl && (out.points.some((p) => hl.removedPointIds?.has(p.id)) || out.lanes.some((l) => hl.removedLaneIds?.has(l.id))));
      head.append(h("p", null, h("b", null, t("graph.roadmap.goal")), doc.goal),
        derived ? h("p", { class: "graph-roadmap-derived" }, t("graph.roadmap.derived")) : "",
        h("div", { class: "graph-roadmap-legend" },
          KINDS.map((kind) => h("span", null, svgEl("svg", { width: 20, height: 20, viewBox: "0 0 20 20", "aria-hidden": "true" }, mark(kind, 10, 10, "currentColor")), t(`graph.roadmap.kind.${kind}`))),
          out.points.some((point) => point.owner) ? h("span", null, h("i", { class: "rm-owner" }, t("graph.roadmap.owner_short")), t("graph.roadmap.owner_legend")) : null,
          tails.some((tail) => !tail.stalled) ? h("span", null, h("i", { class: "rm-legend-dash" }), t("graph.roadmap.active_tail_legend")) : null,
          hasStalled ? h("span", { class: "rm-legend-stalled-item" }, h("i", { class: "rm-legend-stalled" }), t("graph.roadmap.stalled_legend")) : null,
          out.edges.some((edge) => edge.cross) ? h("span", null, h("i", { class: "rm-legend-cross" }), t("graph.roadmap.cross_legend")) : null,
          out.edges.some((edge) => !edge.linked) ? h("span", null, h("i", { class: "rm-faint" }), t("graph.roadmap.faint")) : null,
          hasAdded ? h("span", { class: "rm-legend-diff is-diff-added", "data-roadmap-diff-legend": "added" }, h("i", { class: "rm-legend-swatch is-diff-added" }), t("graph.roadmap.diff_added_legend")) : null,
          hasRemoved ? h("span", { class: "rm-legend-diff is-diff-removed", "data-roadmap-diff-legend": "removed" }, h("i", { class: "rm-legend-swatch is-diff-removed" }), t("graph.roadmap.diff_removed_legend")) : null));
      const activeLanes = out.lanes.filter((lane) => lane.last && lane.active !== false);
      const svg = svgEl("svg", { width: out.width, height: out.height, viewBox: `0 0 ${out.width} ${out.height}` },
        laneRows.map((row) => {
          const laneDiff = !row.shared && row.lanes[0] ? diffKind(row.lanes[0].id, hl?.addedLaneIds, hl?.removedLaneIds) : "";
          return svgEl("rect", { class: `rm-lane${laneDiff ? ` is-diff-${laneDiff}` : ""}`, x: 0, y: row.y, width: out.width, height: row.h });
        }),
        out.bands.map((band) => svgEl("line", { class: "rm-rule", x1: band.x + 0.5, x2: band.x + 0.5, y1: 24, y2: out.height })),
        svgEl("line", { class: "rm-rule rm-now-rule", x1: out.nowX, x2: out.nowX, y1: 24, y2: out.height }),
        activeLanes.map((lane) => svgEl("path", { class: lane.stalled ? "rm-edge rm-main is-stalled" : "rm-edge rm-main", style: `--rm:${lane.color}`, d: `M${lane.last.x} ${lane.last.y}H${out.nowX + 6}` })),
        tails.flatMap((tail) => [
          svgEl("path", { class: tail.stalled ? "rm-edge rm-branch-tail is-stalled" : "rm-edge rm-branch-tail", style: `--rm:${tail.color}`, d: `M${tail.fromX} ${tail.y}H${tail.toX}` }),
          tail.stalled
            ? svgEl("path", { class: "rm-stalled-bar is-branch", d: `M${out.nowX + 7} ${tail.y - 4.5}v9M${out.nowX + 11} ${tail.y - 4.5}v9` })
            : svgEl("path", { class: "rm-branch-tail-arrow", style: `--rm:${tail.color}`, d: `M${out.nowX + 4} ${tail.y - 4.5}l8 4.5-8 4.5` }),
        ]),
        stops.flatMap((stop) => [
          svgEl("path", { class: "rm-edge rm-stop-stub", style: `--rm:${stop.color}`, d: `M${stop.x - 18} ${stop.y}H${stop.x}` }),
          svgEl("path", { class: "rm-stop-bar", style: `--rm:${stop.color}`, d: `M${stop.x} ${stop.y - 6}V${stop.y + 6}` }),
        ]),
        // Faint lines first, so a confirmed one is never hidden under them.
        [...out.edges].sort((a, b) => a.linked - b.linked).map((edge) => svgEl("path", {
          class: `rm-edge${edge.main ? " rm-main" : ""}${edge.cross ? " rm-edge-cross" : ""}${edge.kind ? ` rm-edge-${edge.kind}` : ""}${edge.linked ? "" : " rm-unlinked"}`,
          "data-edge-id": edge.id,
          style: `--rm:${edge.color}`,
          d: edge.d,
        })),
        activeLanes.map((lane) => (lane.stalled
          ? svgEl("path", { class: "rm-stalled-bar", d: `M${out.nowX + 7} ${lane.last.y - 6}v12M${out.nowX + 12} ${lane.last.y - 6}v12` })
          : svgEl("path", { class: "rm-arrow", style: `--rm:${lane.color}`, d: `M${out.nowX + 5} ${lane.last.y - 7}l12 7-12 7z` }))),
        out.points.map((point) => pointEl(point, byId, out)));
      currentSvg = svg;
      currentEdges = out.edges || [];
      const box = (lane) => ({ top: `${lane.y}px`, height: `${lane.h}px`, "--rm": lane.color });
      const branchEntries = branches.filter((b) => b.named && (b.name || b.purpose)).map((b) => {
        const title = [b.name, b.purpose, b.stalled ? stalledHint(b) : ""].filter(Boolean).join(" — ");
        const badge = h("button", {
          class: `rm-branch-badge is-${b.status || "active"}${b.stalled ? " is-stalled" : ""}`,
          type: "button",
          title: title || t("graph.roadmap.branch_purpose"),
          "data-branch-id": b.id,
          style: { maxWidth: `${b.spanWidth}px` },
          onclick: () => {
            const first = byId.get(b.firstPointId);
            if (first) showDetail(first, byId, out);
          },
        },
        h("i", { class: "rm-branch-dot" }),
        b.name ? h("b", null, b.name) : null,
        b.purpose && b.purpose !== b.name ? h("span", { class: "rm-branch-purpose" }, b.purpose) : null,
        b.stalled
          ? h("em", { class: "rm-branch-state is-stalled", title: stalledHint(b) }, t("graph.roadmap.stalled_badge"))
          : b.status ? h("em", { class: `rm-branch-state is-${b.status}` }, t(`graph.roadmap.branch_${b.status}`)) : null);
        badge.addEventListener("mouseenter", () => { if (!picked) applyTrace(b.pointIds || [b.firstPointId]); });
        badge.addEventListener("mouseleave", () => { if (!picked) applyTrace([]); });
        const pin = h("div", { class: "rm-branch-pin" }, badge);
        const span = h("div", { class: "rm-branch-span", style: { "--rm": b.color } }, pin);
        return { b, badge, pin, span, baseW: 0 };
      });
      const lanesCap = h("div", { class: "graph-roadmap-lanes-cap", "aria-hidden": "true" });
      const lanesInner = h("div", { class: "graph-roadmap-lanes-inner", style: { height: `${out.height}px` } },
        laneRows.filter((row) => !row.shared && row.lanes[0]).map((row) => {
          const lane = row.lanes[0];
          const laneDiff = diffKind(lane.id, hl?.addedLaneIds, hl?.removedLaneIds);
          const subtitle = lane.subtitle || lane.question || "";
          const title = lane.stalled ? [subtitle, stalledHint(lane)].filter(Boolean).join(" · ") : subtitle;
          const cls = [lane.stalled ? "is-stalled" : "", laneDiff ? `is-diff-${laneDiff}` : ""].filter(Boolean).join(" ");
          return h("div", {
            class: cls || undefined, "data-lane-id": lane.id, style: box(lane), title,
          },
          h("div", { class: "rm-lane-head" }, h("b", null, lane.name), stalledBadge(lane)),
          h("span", null, subtitle));
        }));
      const lanesEl = h("div", { class: "graph-roadmap-lanes" },
        h("div", { class: "graph-roadmap-lanes-clip" }, lanesInner),
        lanesCap);
      const stage = h("div", { class: "graph-roadmap-stage", style: { width: `${out.width}px`, height: `${out.height}px` } },
        svg,
        laneRows.filter((row) => row.nowLane).map((row) => {
          const lane = row.nowLane;
          return h("div", { class: "graph-roadmap-now", style: { ...box(lane), width: `${NOW_W - 26}px` } },
            lane.now ? h("p", null, t("graph.roadmap.now", { text: lane.now })) : null,
            lane.next ? h("p", null, h("b", null, t("graph.roadmap.next", { text: lane.next }))) : null);
        }));
      const datesInner = h("div", { class: "graph-roadmap-dates-inner", style: { width: `${out.width}px` } },
        out.bands.map((band) => h("span", { class: "rm-date-tick", style: { left: `${band.x}px` } }, bandLabel(band))),
        h("span", { class: "rm-date-tick rm-date-now", style: { left: `${out.nowX}px` } }, t("graph.roadmap.now_next")));
      const datesEl = h("div", { class: "graph-roadmap-dates" }, datesInner);
      const laneLabelItems = laneLabelEntries(out, h, {
        highlight: hl, stalledLabel: t("graph.roadmap.stalled_badge"), formatStalledHint: stalledHint,
      });
      const plotEl = h("div", { class: "graph-roadmap-plot" },
        h("div", { class: "graph-roadmap-stage-clip" }, stage),
        branchEntries.map((entry) => entry.span),
        laneLabelItems.map((entry) => entry.span),
        datesEl);
      canvas = h("div", { class: "graph-roadmap-canvas" }, lanesEl, plotEl);
      scroll.append(canvas);
      for (const entry of branchEntries) {
        entry.baseW = Math.min(entry.b.spanWidth, entry.badge.offsetWidth || entry.b.spanWidth);
      }
      // Scale via CSS 2D transform rather than CSS `zoom`, so HTML text in lanes,
      // NOW summaries, and branch badges never hits browser minimum-font-size
      // clamping while line-height shrinks (T-0864).
      applyScale = (s) => {
        const lw = lanesInner.offsetWidth || 182;
        baseWidth = lw + out.width;
        const tf = s === 1 ? "" : `scale(${s})`;
        canvas.dataset.scale = String(s);
        canvas.style.width = `${baseWidth * s}px`;
        canvas.style.height = `${out.height * s}px`;
        lanesEl.style.width = `${lw * s}px`;
        lanesEl.style.height = `${out.height * s}px`;
        lanesCap.style.height = `${DATES_H * s}px`;
        lanesInner.style.transform = tf;
        plotEl.style.width = `${out.width * s}px`;
        plotEl.style.height = `${out.height * s}px`;
        datesEl.style.height = `${DATES_H * s}px`;
        datesInner.style.transform = tf;
        stage.style.transform = tf;
        for (const entry of branchEntries) {
          const bw = entry.baseW || Math.min(entry.b.spanWidth, entry.badge.offsetWidth || entry.b.spanWidth);
          entry.span.style.left = `${entry.b.spanLeft * s}px`;
          entry.span.style.top = `${entry.b.tagY * s}px`;
          entry.span.style.width = `${entry.b.spanWidth * s}px`;
          entry.span.style.height = `${22 * s}px`;
          entry.pin.style.left = `${(lw + 8) * s}px`;
          entry.pin.style.width = `${bw * s}px`;
          entry.pin.style.height = `${22 * s}px`;
          entry.badge.style.transform = tf;
        }
        applyLaneLabelScale(laneLabelItems, { scale: s, lanesWidth: lw, transform: tf });
      };
      const first = target ? target.first : !hasPositioned;
      // Initial render jumps right to "now"; later renders keep (scale, left, top).
      setView({ scale, left: first ? scroll.scrollWidth : (target?.left ?? at?.left ?? 0), top: first ? 0 : (target?.top ?? at?.top ?? 0) });
      if (picked && byId.has(picked)) showDetail(byId.get(picked), byId, out);
      else { picked = ""; clear(detail); detail.classList.add("hidden"); }
    } finally { rendering = false; }
  }
  const renderDoc = (doc, derived, key) => { render(doc, derived, captureViewportTarget()); renderedDocKey = key; renderedDerived = derived; };

  async function load() {
    if (overrideDoc !== null) {
      if (!on || (overrideOn && overrideKey === renderedDocKey && canvas)) return;
      if (isGesturing()) { pendingSync = true; return; }
      if (overrideKey === renderedDocKey && canvas) { overrideOn = true; return; }
      renderDoc(overrideDoc, false, overrideKey);
      overrideOn = true;
      return;
    }
    if (isGesturing()) { pendingSync = true; return; }
    try {
      const data = await api.roadmap(roadmapScope);
      if (destroyed || !on || overrideDoc !== null) return;
      // A part of the project's roadmap has revision 0: it changes with the project's.
      const key = `${data.revision}:${data.project_revision || 0}`;
      if (key === revision && canvas && !overrideOn) return;
      if (isGesturing()) { pendingSync = true; return; }
      const doc = data.roadmap && data.updated_at && !data.roadmap.updated_at ? { ...data.roadmap, updated_at: data.updated_at } : data.roadmap;
      const derived = Boolean(roadmapScope) && data.own === false, nextKey = docKey(doc);
      revision = key; overrideOn = false;
      if (canvas && nextKey === renderedDocKey && derived === renderedDerived) return;
      renderDoc(doc, derived, nextKey);
    } catch (err) {
      if (!destroyed) onError?.(err);
    }
  }
  const refresh = () => {
    if (!on || !root.isConnected || document.hidden) return;
    clearTimeout(timer);
    timer = setTimeout(load, 800);
  };
  // Any change of the project: a roadmap write touches no unit.
  window.addEventListener("ark:revision", refresh);
  document.addEventListener("visibilitychange", refresh);

  return {
    el: root,
    load() {
      if (destroyed || !on) return;
      revision = null;
      return load();
    },
    show(next) {
      on = next;
      root.classList.toggle("hidden", !on);
      if (!on) return;
      if (at) requestAnimationFrame(() => { if (!destroyed && on && canvas && at && root.isConnected) setView({ scale, left: at.left, top: at.top }); });
      load();
    },
    zoomBy(factor) {
      const view = currentView();
      setView(zoomScrollAt(view, view.scale * factor, scroll.clientWidth / 2, scroll.clientHeight / 2));
    },
    // Show a preview document (or null to return to the stored roadmap).
    setDocument(doc, opts = null) {
      if (destroyed) return;
      const next = doc || null;
      const nextHighlight = next ? (opts?.highlight || null) : null;
      const nextSig = diffSig(nextHighlight);
      const nextKey = docKey(next, nextSig);
      if (next) {
        if (nextKey === overrideKey && overrideOn && canvas) { overrideDoc = next; overrideHighlight = nextHighlight; overrideSig = nextSig; return; }
        if (nextKey === renderedDocKey && canvas) { overrideDoc = next; overrideHighlight = nextHighlight; overrideSig = nextSig; overrideKey = nextKey; overrideOn = true; pendingSync = false; return; }
        overrideDoc = next; overrideHighlight = nextHighlight; overrideSig = nextSig; overrideKey = nextKey; overrideOn = false;
        if (!on) return;
        if (isGesturing()) { pendingSync = true; return; }
        renderDoc(next, false, nextKey);
        overrideOn = true;
      } else {
        if (overrideDoc === null && !overrideOn && !overrideSig && canvas) return;
        overrideDoc = null; overrideHighlight = null; overrideSig = ""; overrideKey = ""; overrideOn = false;
        if (!on) return;
        revision = null;
        load();
      }
    },
    // Whole width in view; pressed again, back to full size.
    resetView() {
      const fit = fitWidthScale(baseWidth, scroll.clientWidth);
      const target = Math.abs(scale - fit) < 0.01 ? 1 : fit;
      setView(zoomScrollAt(currentView(), target, scroll.clientWidth / 2, scroll.clientHeight / 2));
    },
    // Keep the same content point centred across a viewport change (fullscreen).
    captureAnchor() { return { scale, x: (scroll.scrollLeft + scroll.clientWidth / 2) / scale, y: (scroll.scrollTop + scroll.clientHeight / 2) / scale }; },
    restoreAnchor(anchor) {
      if (!anchor || !canvas) return;
      const s = clampScale(anchor.scale || scale);
      setView({ scale: s, left: anchor.x * s - scroll.clientWidth / 2, top: anchor.y * s - scroll.clientHeight / 2 });
    },
    destroy() {
      destroyed = true; clearTimeout(timer); clearTimeout(gestureEndTimer); clearTimeout(suppressTimer);
      window.removeEventListener("ark:revision", refresh);
      document.removeEventListener("visibilitychange", refresh);
      root.remove();
    },
  };
}

/** The Roadmap layout of a GraphView, over its canvas. */
export function attachRoadmap(view) {
  const roadmap = createRoadmap(view.opts), { host } = view;
  let on = false;
  host.append(roadmap.el);
  // Keys typed here are not graph shortcuts (Delete, Tab, ...); Escape still
  // leaves fullscreen.
  roadmap.el.addEventListener("keydown", (event) => { if (event.key !== "Escape") event.stopPropagation(); });
  const guard = (event) => {
    if (on && event.target === host && event.key !== "Escape") event.stopImmediatePropagation();
  };
  host.addEventListener("keydown", guard, true);
  const layoutChanged = () => {
    const next = view.layout === "roadmap";
    if (next === on) return;
    on = next;
    host.classList.toggle("graph-is-roadmap", on);
    roadmap.show(on);
  };
  layoutChanged();
  return {
    ...roadmap,
    layoutChanged,
    destroy() {
      host.removeEventListener("keydown", guard, true);
      host.classList.remove("graph-is-roadmap");
      roadmap.destroy();
    },
  };
}

/** The roadmap with its own zoom/fullscreen buttons, for a page without a graph. */
export function roadmapPanel(options) {
  const roadmap = createRoadmap(options);
  const tool = (key, glyph, run, name) => h("button", {
    type: "button", title: t(key), "aria-label": t(key), "data-roadmap-tool": name, onclick: run,
  }, icon(glyph, "sm"));
  const fullscreenBtn = h("button", {
    class: "graph-fullscreen-btn", type: "button", title: t("graph.fullscreen"),
    "aria-label": t("graph.fullscreen"), "data-roadmap-tool": "fullscreen", "aria-pressed": "false",
    onclick: () => { toggleFullscreen(); },
  }, icon("expand", "sm"));
  const panel = h("div", { class: "graph-panel roadmap-panel" }, h("div", { class: "graph-host" }, roadmap.el,
    h("div", { class: "graph-tools" },
      tool("graph.zoom_in", "zoomIn", () => roadmap.zoomBy(1.2), "zoom-in"),
      tool("graph.zoom_out", "zoomOut", () => roadmap.zoomBy(1 / 1.2), "zoom-out"),
      tool("graph.fit", "fit", () => roadmap.resetView(), "fit"),
      fullscreenBtn)));

  // Full screen: the panel itself is the fullscreen element, so its toolbar
  // and roadmap stay together.  Without the Fullscreen API (or if the browser
  // refuses it) a fixed-position CSS fallback fills the window.
  let fallback = false, pendingAnchor = null, destroyedPanel = false;
  const fullscreenOn = () => document.fullscreenElement === panel || fallback;
  const updateFullscreenButton = (on) => {
    const label = t(on ? "graph.exit_fullscreen" : "graph.fullscreen");
    fullscreenBtn.title = label;
    fullscreenBtn.setAttribute("aria-label", label);
    fullscreenBtn.setAttribute("aria-pressed", String(on));
    fullscreenBtn.replaceChildren(icon(on ? "shrink" : "expand", "sm"));
  };
  function syncFullscreen() {
    if (destroyedPanel) return;
    const on = fullscreenOn();
    const was = panel.classList.contains("roadmap-is-fullscreen");
    panel.classList.toggle("roadmap-is-fullscreen", on);
    panel.classList.toggle("roadmap-fullscreen-fallback", fallback && on);
    updateFullscreenButton(on);
    if (on !== was) {
      const anchor = pendingAnchor;
      pendingAnchor = null;
      if (anchor) requestAnimationFrame(() => { if (!destroyedPanel) roadmap.restoreAnchor?.(anchor); });
    }
  }
  const onFallbackKey = (event) => {
    if (event.key !== "Escape" || !fallback) return;
    event.preventDefault();
    event.stopPropagation();
    pendingAnchor = roadmap.captureAnchor();
    setFallback(false);
  };
  function setFallback(on) {
    if (fallback === on) { syncFullscreen(); return; }
    fallback = on;
    if (on) document.addEventListener("keydown", onFallbackKey, true);
    else document.removeEventListener("keydown", onFallbackKey, true);
    syncFullscreen();
  }
  async function toggleFullscreen() {
    if (fallback) { pendingAnchor = roadmap.captureAnchor(); setFallback(false); return; }
    if (document.fullscreenElement === panel) {
      pendingAnchor = roadmap.captureAnchor();
      try { await document.exitFullscreen?.(); } catch { /* ignore */ }
      syncFullscreen();
      return;
    }
    pendingAnchor = roadmap.captureAnchor();
    const canApi = typeof panel.requestFullscreen === "function" && document.fullscreenEnabled !== false;
    if (canApi) {
      try {
        if (document.fullscreenElement) {
          try { await document.exitFullscreen?.(); } catch { /* ignore */ }
        }
        await panel.requestFullscreen();
        syncFullscreen();
        return;
      } catch { /* use the CSS fallback */ }
    }
    setFallback(true);
  }
  document.addEventListener("fullscreenchange", syncFullscreen);
  syncFullscreen();

  return {
    ...roadmap,
    panel,
    toggleFullscreen,
    isFullscreen: fullscreenOn,
    destroy() {
      destroyedPanel = true;
      document.removeEventListener("fullscreenchange", syncFullscreen);
      document.removeEventListener("keydown", onFallbackKey, true);
      if (document.fullscreenElement === panel) {
        try { document.exitFullscreen?.()?.catch?.(() => {}); } catch { /* ignore */ }
      }
      panel.classList.remove("roadmap-is-fullscreen", "roadmap-fullscreen-fallback");
      roadmap.destroy();
    },
  };
}
