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
import {
  clampScale, clampScroll, dragScroll, fitWidthScale, panScroll, pinchScrollView,
  pinchWheelFactor, wheelFactor, wheelIntent, wheelPanDelta, zoomScrollAt,
} from "./roadmap-view-model.js";
import { svgEl } from "./widgets/widget-shared.js";

const KINDS = ["start", "ok", "fail", "turn"];
const shortDate = (date) => date.slice(5);

function mark(kind, x, y, color) {
  const at = { class: `rm-mark rm-${kind}`, style: `--rm:${color}` };
  if (kind === "turn") return svgEl("path", { ...at, d: `M${x} ${y - 9}l9 9-9 9-9-9z` });
  const dot = svgEl("circle", { ...at, cx: x, cy: y, r: 7.5 });
  return kind === "fail"
    ? svgEl("g", {}, dot, svgEl("path", { class: "rm-cross", d: `M${x - 3.2} ${y - 3.2}l6.4 6.4m0-6.4l-6.4 6.4` })) : dot;
}

const textEl = (attrs, text) => { const el = svgEl("text", attrs); el.textContent = text; return el; };

/** The roadmap element: { el, show(on), zoomBy, resetView, captureAnchor, restoreAnchor, destroy }. */
export function createRoadmap({ onSelect, onError, onOpenSettings, roadmapScope = "" }) {
  const head = h("div", { class: "graph-roadmap-head" });
  const scroll = h("div", { class: "graph-roadmap-scroll", tabindex: "0", role: "region", "aria-label": t("graph.layout_roadmap") });
  const detail = h("div", { class: "graph-roadmap-detail hidden", role: "status" });
  const root = h("div", { class: "graph-roadmap hidden" }, head, scroll, detail);
  let destroyed = false, on = false, revision = null, canvas = null, scale = 1, timer = 0, picked = "";
  let baseWidth = 0;
  // A preview document (Map > Roadmap suggestion review, T-0818) replaces the
  // loaded roadmap until cleared; null means show the stored roadmap.
  let overrideDoc = null, overrideOn = false;
  // Taking the element out of the page loses its scroll position.
  let at = null;
  scroll.addEventListener("scroll", () => { if (root.isConnected) at = { left: scroll.scrollLeft, top: scroll.scrollTop }; }, { passive: true });

  const currentView = () => ({ scale, left: scroll.scrollLeft, top: scroll.scrollTop });
  const pointInScroll = (event) => {
    const rect = scroll.getBoundingClientRect();
    return { x: event.clientX - rect.left, y: event.clientY - rect.top };
  };
  const maxScroll = () => ({
    left: Math.max(0, scroll.scrollWidth - scroll.clientWidth),
    top: Math.max(0, scroll.scrollHeight - scroll.clientHeight),
  });
  const setView = (view) => {
    scale = clampScale(view.scale);
    if (!canvas) return;
    canvas.style.zoom = String(scale);
    const bounds = maxScroll();
    const next = clampScroll({ scale, left: view.left, top: view.top }, bounds.left, bounds.top);
    scroll.scrollLeft = next.left;
    scroll.scrollTop = next.top;
    at = { left: scroll.scrollLeft, top: scroll.scrollTop };
  };

  // Wheel / trackpad --------------------------------------------------------
  let zoomPointer = null;
  let safariGesture = null;
  let gestureEndTimer = 0;
  const endSafariGesture = () => { safariGesture = null; zoomPointer = null; clearTimeout(gestureEndTimer); };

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
  let pan = null;
  const touches = new Map();
  let touchBase = null;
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
  const endPan = () => { pan = null; scroll.classList.remove("is-panning"); };
  const capture = (pointerId) => {
    try { scroll.setPointerCapture?.(pointerId); } catch { /* ignore */ }
  };

  const startTouchBase = () => {
    const entries = [...touches.entries()];
    if (!entries.length) { touchBase = null; return; }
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

  function showDetail(point, byId) {
    picked = point.id;
    for (const el of scroll.querySelectorAll(".rm-point")) el.classList.toggle("on", el.dataset.id === picked);
    const guessed = point.from.filter((id) => !(point.linked || []).includes(id)).map((id) => byId.get(id)?.label).filter(Boolean);
    clear(detail);
    detail.append(
      h("div", { class: "graph-roadmap-detail-head" },
        h("strong", null, point.label),
        h("span", null, [point.date, t(`graph.roadmap.kind.${point.kind}`), point.owner ? t("graph.roadmap.owner") : ""].filter(Boolean).join(" · ")),
        h("button", {
          class: "btn sm ghost", type: "button", "aria-label": t("graph.roadmap.close"),
          onclick: () => { picked = ""; detail.classList.add("hidden"); scroll.querySelector(".rm-point.on")?.classList.remove("on"); },
        }, "×")),
      point.note ? h("p", null, point.note) : "",
      guessed.length ? h("p", { class: "muted" }, t("graph.roadmap.unlinked", { steps: guessed.join(" / ") })) : "",
      h("div", { class: "graph-roadmap-sources" }, (point.units || []).map((unit) => (unit.found
        ? h("button", {
          class: "btn sm", type: "button", title: unit.title,
          onclick: (event) => onSelect?.({ id: unit.uid, uid: unit.uid }, false, event),
        }, h("b", null, unit.uid), h("span", null, unit.title))
        : h("span", { class: "muted" }, t("graph.roadmap.missing", { uid: unit.uid }))))));
    detail.classList.remove("hidden");
  }

  function pointEl(point, byId) {
    const open = () => showDetail(point, byId);
    const el = svgEl("g", {
      class: `rm-point${point.id === picked ? " on" : ""}`, "data-id": point.id, tabindex: 0, role: "button",
      "aria-label": `${point.date} ${t(`graph.roadmap.kind.${point.kind}`)} ${point.label}`,
    }, svgEl("rect", { class: "rm-hit", x: point.x - 12, y: point.y - 14, width: 120, height: 30 + point.lines.length * 15, rx: 5 }),
    mark(point.kind, point.x, point.y, point.color),
    point.lines.map((line, i) => textEl({ class: "rm-label", x: point.x - 9, y: point.y + 24 + i * 15 }, line)),
    point.owner ? textEl({ class: "rm-owner", x: point.x + 12, y: point.y - 7 }, t("graph.roadmap.owner_short")) : null);
    el.addEventListener("click", open);
    el.addEventListener("keydown", (event) => {
      if (event.key === "Enter" || event.key === " ") { event.preventDefault(); open(); }
    });
    return el;
  }

  function render(doc, derived) {
    clear(head); clear(scroll);
    canvas = null;
    baseWidth = 0;
    if (!doc) {
      detail.classList.add("hidden");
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
    const byId = new Map(out.points.map((point) => [point.id, point]));
    head.append(h("p", null, h("b", null, t("graph.roadmap.goal")), doc.goal),
      derived ? h("p", { class: "graph-roadmap-derived" }, t("graph.roadmap.derived")) : "",
      h("div", { class: "graph-roadmap-legend" },
        KINDS.map((kind) => h("span", null, svgEl("svg", { width: 20, height: 20, viewBox: "0 0 20 20", "aria-hidden": "true" }, mark(kind, 10, 10, "currentColor")), t(`graph.roadmap.kind.${kind}`))),
        out.points.some((point) => point.owner) ? h("span", null, h("i", { class: "rm-owner" }, t("graph.roadmap.owner_short")), t("graph.roadmap.owner_legend")) : null,
        out.edges.some((edge) => !edge.linked) ? h("span", null, h("i", { class: "rm-faint" }), t("graph.roadmap.faint")) : null));
    const svg = svgEl("svg", { width: out.width, height: out.height, viewBox: `0 0 ${out.width} ${out.height}` },
      out.lanes.map((lane) => svgEl("rect", { class: "rm-lane", x: 0, y: lane.y, width: out.width, height: lane.h })),
      out.bands.flatMap((band) => [
        svgEl("line", { class: "rm-rule", x1: band.x + 0.5, x2: band.x + 0.5, y1: 24, y2: out.height }),
        textEl({ class: "rm-date", x: band.x + 8, y: 19 }, band.from === band.to ? shortDate(band.from) : `${shortDate(band.from)} – ${shortDate(band.to)}`)]),
      svgEl("line", { class: "rm-rule rm-now-rule", x1: out.nowX, x2: out.nowX, y1: 24, y2: out.height }),
      textEl({ class: "rm-date", x: out.nowX + 24, y: 19 }, t("graph.roadmap.now_next")),
      out.lanes.filter((lane) => lane.last).map((lane) => svgEl("path", { class: "rm-edge rm-main", style: `--rm:${lane.color}`, d: `M${lane.last.x} ${lane.last.y}H${out.nowX + 6}` })),
      // Faint lines first, so a confirmed one is never hidden under them.
      [...out.edges].sort((a, b) => a.linked - b.linked).map((edge) => svgEl("path", {
        class: `rm-edge${edge.main ? " rm-main" : ""}${edge.linked ? "" : " rm-unlinked"}`, style: `--rm:${edge.color}`, d: edge.d,
      })),
      out.lanes.filter((lane) => lane.last).map((lane) => svgEl("path", { class: "rm-arrow", style: `--rm:${lane.color}`, d: `M${out.nowX + 5} ${lane.last.y - 7}l12 7-12 7z` })),
      out.points.map((point) => pointEl(point, byId)));
    const box = (lane) => ({ top: `${lane.y}px`, height: `${lane.h}px`, "--rm": lane.color });
    canvas = h("div", { class: "graph-roadmap-canvas", style: { height: `${out.height}px` } },
      h("div", { class: "graph-roadmap-lanes" }, out.lanes.map((lane) => h("div", { style: box(lane), title: lane.question },
        h("b", null, lane.name), h("span", null, lane.question)))),
      h("div", { class: "graph-roadmap-plot", style: { width: `${out.width}px` } }, svg,
        out.lanes.map((lane) => h("div", { class: "graph-roadmap-now", style: { ...box(lane), width: `${NOW_W - 26}px` } },
          lane.now ? h("p", null, t("graph.roadmap.now", { text: lane.now })) : null,
          lane.next ? h("p", null, h("b", null, t("graph.roadmap.next", { text: lane.next }))) : null))));
    scroll.append(canvas);
    // Measure the unscaled content width once, so fit works at any zoom.
    const restoreScale = scale;
    canvas.style.zoom = "1";
    baseWidth = canvas.offsetWidth || out.width + (canvas.firstElementChild?.offsetWidth || 182);
    setView({ scale: restoreScale, left: scroll.scrollLeft, top: scroll.scrollTop });
    if (picked && byId.has(picked)) showDetail(byId.get(picked), byId);
    else { picked = ""; detail.classList.add("hidden"); }
  }

  async function load() {
    if (overrideDoc !== null) {
      if (!on || overrideOn) return;
      const first = revision === null && !canvas, left = scroll.scrollLeft;
      render(overrideDoc, false);
      overrideOn = true;
      scroll.scrollLeft = first ? scroll.scrollWidth : left;
      return;
    }
    try {
      const data = await api.roadmap(roadmapScope);
      if (overrideDoc !== null) return; // a proposal preview took over while loading
      // A part of the project's roadmap has revision 0: it changes with the project's.
      const key = `${data.revision}:${data.project_revision || 0}`;
      if (destroyed || !on || key === revision && canvas && !overrideOn) return;
      const first = revision === null, left = scroll.scrollLeft;
      revision = key;
      overrideOn = false;
      render(data.roadmap, Boolean(roadmapScope) && data.own === false);
      // The newest steps and "now" are on the right.
      scroll.scrollLeft = first ? scroll.scrollWidth : left;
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
    show(next) {
      on = next;
      root.classList.toggle("hidden", !on);
      if (!on) return;
      if (at) requestAnimationFrame(() => { scroll.scrollLeft = at.left; scroll.scrollTop = at.top; });
      load();
    },
    zoomBy(factor) {
      const view = currentView();
      const next = zoomScrollAt(
        view, view.scale * factor,
        scroll.clientWidth / 2, scroll.clientHeight / 2,
      );
      setView(next);
    },
    // Show a preview document (or null to return to the stored roadmap).
    setDocument(doc) {
      const next = doc || null;
      if (destroyed || next === overrideDoc) return;
      overrideDoc = next;
      if (!on) return;
      if (next) {
        const first = revision === null && !canvas, left = scroll.scrollLeft;
        render(next, false);
        overrideOn = true;
        scroll.scrollLeft = first ? scroll.scrollWidth : left;
      } else {
        overrideOn = false;
        revision = null;
        load();
      }
    },
    // Whole width in view; pressed again, back to full size.
    resetView() {
      const fit = fitWidthScale(baseWidth, scroll.clientWidth);
      const target = Math.abs(scale - fit) < 0.01 ? 1 : fit;
      const next = zoomScrollAt(currentView(), target, scroll.clientWidth / 2, scroll.clientHeight / 2);
      setView(next);
    },
    // Keep the same content point centred across a viewport change (fullscreen).
    captureAnchor() {
      return {
        scale,
        x: (scroll.scrollLeft + scroll.clientWidth / 2) / scale,
        y: (scroll.scrollTop + scroll.clientHeight / 2) / scale,
      };
    },
    restoreAnchor(anchor) {
      if (!anchor || !canvas) return;
      const s = clampScale(anchor.scale || scale);
      setView({
        scale: s,
        left: anchor.x * s - scroll.clientWidth / 2,
        top: anchor.y * s - scroll.clientHeight / 2,
      });
    },
    destroy() {
      destroyed = true;
      clearTimeout(timer);
      clearTimeout(gestureEndTimer);
      clearTimeout(suppressTimer);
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
