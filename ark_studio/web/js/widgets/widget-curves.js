// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// True-pixel 1:1 SVG curve canvas, axis gridlines, hover inspector, and time-window pill.
import { h, clear } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import {
  CURVE_WINDOWS, buildCurvePath, curveBucketIndexFromX, curveXAxisTicks,
  curveYAxisTicks, fmtTokens, formatBucketTimeRange, selectCurveHighlightPoints,
  sessionSeriesColor,
} from "../home-widgets-model.js";
import { tokenSeriesSessionId } from "../token-series-session.js";
import { detectTouchCurve, openCurveWindowMenu, openDeckMenu, svgEl } from "./widget-shared.js";
import { buildAgentItemMenuItems } from "./widget-menus.js";
import { readTokenCurvePrefs, smoothCurveValues } from "../token-curve-prefs.js";

export function buildAxisGridElements({ w, hgt, pad, yScale, xTicks, showGrid }) {
  const els = [];
  const innerW = Math.max(1, w - pad.left - pad.right);
  const innerH = Math.max(1, hgt - pad.top - pad.bottom);
  const bottom = hgt - pad.bottom;

  if (!showGrid) {
    els.push(svgEl("line", {
      class: "hw-axis-base",
      x1: pad.left,
      y1: bottom,
      x2: w - pad.right,
      y2: bottom,
    }));
    return els;
  }

  for (const tk of yScale.ticks) {
    const y = Number((bottom - tk.ratio * innerH).toFixed(1));
    els.push(svgEl("line", {
      class: `hw-grid-line ${tk.ratio === 0 ? "is-base" : ""}`.trim(),
      x1: pad.left,
      y1: y,
      x2: w - pad.right,
      y2: y,
    }));
    els.push(svgEl("line", {
      class: "hw-axis-tick",
      x1: pad.left - 3,
      y1: y,
      x2: pad.left,
      y2: y,
    }));
    const lbl = svgEl("text", {
      class: "hw-axis-label hw-axis-y",
      x: pad.left - 5,
      y,
      "text-anchor": "end",
      "dominant-baseline": "middle",
    });
    lbl.textContent = tk.label;
    els.push(lbl);
  }

  for (const xt of xTicks) {
    const x = Number((pad.left + xt.pos * innerW).toFixed(1));
    if (xt.pos > 0 && xt.pos < 1) {
      els.push(svgEl("line", {
        class: "hw-grid-line is-vert",
        x1: x,
        y1: pad.top,
        x2: x,
        y2: bottom,
      }));
    }
    els.push(svgEl("line", {
      class: "hw-axis-tick",
      x1: x,
      y1: bottom,
      x2: x,
      y2: bottom + 3,
    }));
    const anchor = xt.pos <= 0 ? "start" : xt.pos >= 1 ? "end" : "middle";
    const xLbl = svgEl("text", {
      class: "hw-axis-label hw-axis-x",
      x,
      y: hgt - 5,
      "text-anchor": anchor,
    });
    xLbl.textContent = xt.label;
    els.push(xLbl);
  }

  return els;
}

/**
 * Mounts a 1:1 pixel SVG chart inside a responsive container using ResizeObserver
 * (never `preserveAspectRatio="none"` so circles, strokes, and tick text stay 100% crisp).
 */
export function createTruePixelSvgBox({ defaultW = 320, defaultH = 136, isSub = false, renderIntoSvg }) {
  const box = h("div", {
    class: `hw-svg-box ${isSub ? "is-sub" : ""}`.trim(),
  });
  let curW = defaultW;
  let curH = defaultH;
  const svg = svgEl("svg", {
    class: "hw-svg-chart",
    viewBox: `0 0 ${curW} ${curH}`,
    width: curW,
    height: curH,
    role: "img",
    "aria-label": t("home.widget.token_curve_aria"),
  });
  box.appendChild(svg);

  const paint = (w, hgt) => {
    const W = Math.max(140, Math.round(w || defaultW));
    const H = Math.max(64, Math.round(hgt || defaultH));
    curW = W;
    curH = H;
    svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
    svg.setAttribute("width", String(W));
    svg.setAttribute("height", String(H));
    clear(svg);
    renderIntoSvg(svg, W, H);
  };

  paint(curW, curH);

  if (typeof ResizeObserver === "function") {
    const ro = new ResizeObserver((entries) => {
      if (box.isConnected === false) {
        ro.disconnect();
        return;
      }
      const rect = entries?.[0]?.contentRect;
      const nextW = Math.round(rect?.width || box.clientWidth || 0);
      const nextH = Math.round(rect?.height || box.clientHeight || defaultH);
      if (nextW >= 100 && (nextW !== curW || nextH !== curH)) {
        paint(nextW, nextH);
      }
    });
    ro.observe(box);
  }

  return { box, svg, repaint: () => paint(curW, curH) };
}

export function makeCurveWindowPill({ activeWindow, windowLoading = false, onSelectWindow = null }) {
  const winPillLabel = `(${activeWindow})${windowLoading ? "…" : ""}`;
  const winSwitchTitle = t("home.widget.curve_window.switch_title", { w: t(`home.widget.curve_window.${activeWindow}`) });
  return onSelectWindow ? h("button", {
    class: `hw-curve-win-btn${windowLoading ? " is-loading" : ""}`,
    type: "button",
    title: winSwitchTitle,
    "aria-label": winSwitchTitle,
    "aria-haspopup": "menu",
    dataset: { curveWindowBtn: activeWindow },
    onclick: (e) => openCurveWindowMenu(e, { curveWindow: activeWindow, onSelectWindow }),
  }, winPillLabel) : h("span", { class: "hw-chart-stat-unit" }, ` ${winPillLabel}`);
}

/**
 * Wires a vertical crosshair line, active per-series hover dots, and an auto-flipping
 * floating detail tooltip onto a true-pixel SVG curve box. Safe on zero-data curves
 * and touch devices (ignores touch pointermove to avoid stuck hover states).
 */
export function attachCurveHover({
  box,
  svg,
  getGeometry,
  bucketsMeta = [],
  windowLabel = "1h",
  bucketMin = null,
  touchCurve = false,
}) {
  const tooltip = h("div", { class: "hw-curve-tooltip", "aria-hidden": "true" });
  box.appendChild(tooltip);
  let lastIdx = -1;
  let visible = false;
  let lastTouchAt = 0;

  const markTouch = () => {
    lastTouchAt = Date.now();
  };

  const hide = () => {
    lastIdx = -1;
    visible = false;
    const g = getGeometry();
    g?.crosshair?.classList?.toggle?.("is-visible", false);
    for (const hd of g?.hoverDots || []) {
      hd.el?.classList?.toggle?.("is-visible", false);
    }
    tooltip.classList?.toggle?.("is-visible", false);
    tooltip.dataset.bucketIndex = "";
  };

  const handleMove = (e, isMouseFallback = false) => {
    if (touchCurve) return;
    if (e?.pointerType === "touch") {
      markTouch();
      return;
    }
    if (isMouseFallback && lastTouchAt > 0 && Date.now() - lastTouchAt < 800) {
      return;
    }
    const g = getGeometry();
    if (!g || g.bucketCount <= 0) {
      hide();
      return;
    }
    const rect = svg.getBoundingClientRect?.() || { left: 0, width: g.w };
    const rectW = Number(rect.width) || g.w;
    const scaleX = rectW > 0 ? g.w / rectW : 1;
    const localX = (Number(e?.clientX) - (Number(rect.left) || 0)) * scaleX;
    if (!Number.isFinite(localX) || localX < g.plot.left - 14 || localX > g.plot.left + g.plot.width + 14) {
      hide();
      return;
    }
    const idx = curveBucketIndexFromX(localX, g.plot, g.bucketCount);
    if (idx === lastIdx && visible) return;
    lastIdx = idx;

    const ptX = g.bucketCount > 1
      ? Number((g.plot.left + (idx / (g.bucketCount - 1)) * g.plot.width).toFixed(1))
      : Number((g.plot.left + g.plot.width / 2).toFixed(1));
    if (g.crosshair) {
      g.crosshair.setAttribute("x1", String(ptX));
      g.crosshair.setAttribute("x2", String(ptX));
      g.crosshair.classList?.toggle?.("is-visible", true);
    }
    for (const hd of g.hoverDots || []) {
      const pt = hd.points?.[idx];
      if (pt) {
        hd.el.setAttribute("cx", String(pt.x));
        hd.el.setAttribute("cy", String(pt.y));
        hd.el.classList?.toggle?.("is-visible", true);
      } else {
        hd.el.classList?.toggle?.("is-visible", false);
      }
    }

    const metaBucket = Array.isArray(bucketsMeta) ? bucketsMeta[idx] : null;
    const timeRange = formatBucketTimeRange(metaBucket, {
      index: idx,
      count: g.bucketCount,
      windowLabel,
      bucketMin,
    });
    const seriesCurves = g.seriesCurves || [];
    let bucketTotal = 0;
    if (seriesCurves.length > 1) {
      bucketTotal = g.totals?.[idx] != null
        ? Number(g.totals[idx]) || 0
        : seriesCurves.reduce((acc, sc) => acc + (Number(sc.points?.[idx]?.value) || 0), 0);
    } else if (seriesCurves.length === 1) {
      bucketTotal = Number(seriesCurves[0].points?.[idx]?.value) || 0;
    } else {
      bucketTotal = Number(g.totals?.[idx]) || 0;
    }

    clear(tooltip);
    tooltip.appendChild(h("div", { class: "hw-tip-head" },
      h("span", { class: "hw-tip-time" }, timeRange),
      h("b", { class: "hw-tip-total" }, `${fmtTokens(bucketTotal)} ${t("home.widget.unit_tok")}`)));

    if (seriesCurves.length > 1) {
      const maxRows = g.hgt < 100 ? 3 : 5;
      const activeRows = seriesCurves
        .map((sc) => ({ sc, val: Number(sc.points?.[idx]?.value) || 0 }))
        .filter((x) => x.val > 0)
        .sort((a, b) => b.val - a.val)
        .slice(0, maxRows);
      for (const { sc, val } of activeRows) {
        tooltip.appendChild(h("div", { class: "hw-tip-row" },
          h("span", { class: "hw-tip-swatch", style: { "--series-color": sc.color } }),
          h("span", { class: "hw-tip-name" }, sc.title),
          h("span", { class: "hw-tip-val" }, fmtTokens(val))));
      }
    } else if (seriesCurves.length === 0) {
      const cacheVal = Number(g.cached?.[idx]) || 0;
      if (cacheVal > 0) {
        tooltip.appendChild(h("div", { class: "hw-tip-row" },
          h("span", { class: "hw-tip-name muted" }, t("home.widget.curve.cache")),
          h("span", { class: "hw-tip-val" }, fmtTokens(cacheVal))));
      }
    }

    const flipLeft = ptX > g.w * 0.56;
    tooltip.classList?.toggle?.("is-flip-left", flipLeft);
    const tipW = Math.min(210, Math.max(132, tooltip.offsetWidth || 168));
    const rawLeft = flipLeft ? ptX - tipW - 8 : ptX + 8;
    const clampedLeft = Math.max(4, Math.min(Math.max(4, g.w - tipW - 4), Math.round(rawLeft)));
    tooltip.style.right = "auto";
    tooltip.style.left = `${clampedLeft}px`;
    tooltip.dataset.bucketIndex = String(idx);
    tooltip.classList?.toggle?.("is-visible", true);
    visible = true;
  };

  svg.addEventListener("touchstart", markTouch, { passive: true });
  svg.addEventListener("pointerdown", (e) => {
    if (e?.pointerType === "touch") markTouch();
  });
  svg.addEventListener("pointermove", (e) => handleMove(e, false));
  svg.addEventListener("mousemove", (e) => handleMove(e, true));
  svg.addEventListener("pointerleave", hide);
  svg.addEventListener("mouseleave", hide);
  svg.addEventListener("pointercancel", hide);

  return { tooltip, reset: () => { lastIdx = -1; }, hide };
}

export function buildCurveCanvas({
  ctx,
  series,
  legendSeries = null,
  totals,
  bucketsMeta = [],
  bucketMin = null,
  compact = false,
  defaultW = 320,
  defaultH = 136,
  isSub = false,
  windowLabel = "1h",
  showGrid = true,
  smoothCurve = null,
  smoothing = null,
  yScaleMode = null,
  touchCurve,
  onOpenSession,
  showTotalRef = null,
  agentBoardMenuItems = null,
}) {
  const prefs = readTokenCurvePrefs();
  const effSmooth = smoothCurve != null ? Boolean(smoothCurve) : prefs.curve_style !== "linear";
  const effSmoothing = smoothing != null ? Number(smoothing) || 0 : prefs.smoothing;
  const effYScale = yScaleMode || prefs.y_scale || "linear";
  const effShowTotal = showTotalRef != null ? Boolean(showTotalRef) && prefs.show_total : Boolean(prefs.show_total);
  const seriesVals = series.flatMap((s) => s.buckets || []);
  const includeTotal = effShowTotal && (series.length > 1 || (Array.isArray(legendSeries) && legendSeries.length > 1));
  const smoothedSeriesVals = series.flatMap((s) => smoothCurveValues(s.buckets || [], effSmoothing));
  const smoothedTotalVals = includeTotal ? smoothCurveValues(totals || [], effSmoothing) : [];
  const rawPeak = Math.max(0, ...(includeTotal ? (totals || []) : []), ...seriesVals);
  const plottedPeak = Math.max(0, ...smoothedTotalVals, ...smoothedSeriesVals);
  const yScale = curveYAxisTicks(plottedPeak, { tight: true, yScale: effYScale });
  const scaleMax = yScale.scaleMax;

  const seriesEls = new Map();
  let hostEl = null;
  let pinnedId = null;
  let hoveredId = null;
  const chipEls = new Map();
  let hoverGeometry = null;
  let hoverApi = null;

  const applyHoverClasses = () => {
    if (!hostEl) return;
    const hasPlotted = Boolean(hoveredId && seriesEls.has(hoveredId));
    hostEl.classList.toggle("is-hovering", hasPlotted);
    for (const [sid, els] of seriesEls.entries()) {
      const on = hasPlotted && sid === hoveredId;
      for (const el of els) el.classList?.toggle?.("is-active", on);
    }
    for (const [sid, chipEl] of chipEls.entries()) {
      const on = hasPlotted && sid === hoveredId;
      chipEl.classList?.toggle?.("is-active", on);
      if (touchCurve) chipEl.setAttribute("aria-pressed", String(on));
    }
  };

  const setHovered = (activeId) => {
    hoveredId = activeId || null;
    applyHoverClasses();
  };

  const { box, svg } = createTruePixelSvgBox({
    defaultW,
    defaultH,
    isSub,
    renderIntoSvg: (targetSvg, w, hgt) => {
      seriesEls.clear();
      hoverApi?.hide?.();
      const pad = showGrid
        ? { left: isSub ? 36 : 38, right: isSub ? 8 : 10, top: isSub ? 8 : 10, bottom: isSub ? 18 : 20 }
        : { left: 8, right: 8, top: 8, bottom: 8 };
      const pathOpts = {
        width: w,
        height: hgt,
        padLeft: pad.left,
        padRight: pad.right,
        padTop: pad.top,
        padBottom: pad.bottom,
        maxValue: scaleMax,
        smooth: effSmooth,
        smoothing: effSmoothing,
        yScale: effYScale,
      };
      const xTicks = curveXAxisTicks(windowLabel, {
        nowLabel: t("home.widget.curve.now"),
        compact: Boolean(compact || isSub || w < 360),
      });
      for (const el of buildAxisGridElements({ w, hgt, pad, yScale, xTicks, showGrid })) {
        targetSvg.appendChild(el);
      }
      if (effShowTotal && (series.length > 1 || (Array.isArray(legendSeries) && legendSeries.length > 1))) {
        const totalRef = buildCurvePath(totals, pathOpts);
        if (totalRef.line) {
          targetSvg.appendChild(svgEl("path", { class: "hw-curve-line total-ref", d: totalRef.line }));
        }
      }
      const seriesCurves = [];
      let bucketCount = Array.isArray(totals) ? totals.length : 0;
      let plot = { left: pad.left, right: pad.right, top: pad.top, bottom: hgt - pad.bottom, width: Math.max(1, w - pad.left - pad.right), height: Math.max(1, hgt - pad.top - pad.bottom) };
      for (let idx = 0; idx < series.length; idx++) {
        const s = series[idx];
        const sid = tokenSeriesSessionId(s);
        const color = sessionSeriesColor(s.color_index ?? idx);
        const style = `--series-color:${color}`;
        const curve = buildCurvePath(s.buckets || [], pathOpts);
        if (curve.points.length > bucketCount) bucketCount = curve.points.length;
        if (curve.plot) plot = curve.plot;
        const els = [];
        if (series.length === 1 && curve.area) {
          const areaEl = svgEl("path", { class: "hw-curve-area is-session", d: curve.area, style, "data-session-id": sid });
          targetSvg.appendChild(areaEl);
          els.push(areaEl);
        }
        if (curve.line) {
          const lineEl = svgEl("path", { class: "hw-curve-line is-session", d: curve.line, style, "data-session-id": sid });
          targetSvg.appendChild(lineEl);
          els.push(lineEl);
        }
        for (const p of selectCurveHighlightPoints(curve.points)) {
          const dotEl = svgEl("circle", {
            class: `hw-curve-dot is-session${p.kind === "peak" ? " is-peak" : p.kind === "latest" ? " is-latest" : ""}`,
            cx: p.x,
            cy: p.y,
            r: isSub ? 2.2 : 2.6,
            style,
            "data-session-id": sid,
          });
          targetSvg.appendChild(dotEl);
          els.push(dotEl);
        }
        seriesEls.set(s.id, els);
        seriesCurves.push({ id: s.id, sessionId: sid, title: s.title || s.id, color, style, points: curve.points });
      }
      const crosshair = svgEl("line", {
        class: "hw-curve-crosshair",
        x1: pad.left,
        y1: pad.top,
        x2: pad.left,
        y2: hgt - pad.bottom,
        "aria-hidden": "true",
      });
      targetSvg.appendChild(crosshair);
      const hoverDots = [];
      for (const sc of seriesCurves) {
        const hd = svgEl("circle", {
          class: "hw-curve-hover-dot is-session",
          cx: pad.left,
          cy: hgt - pad.bottom,
          r: isSub ? 3.0 : 3.4,
          style: sc.style,
          "data-session-id": sc.sessionId || sc.id,
          "aria-hidden": "true",
        });
        targetSvg.appendChild(hd);
        hoverDots.push({ el: hd, points: sc.points, id: sc.id });
        const els = seriesEls.get(sc.id);
        if (els) els.push(hd);
      }
      hoverGeometry = { w, hgt, plot, bucketCount, crosshair, hoverDots, seriesCurves, totals };
      if (hoveredId) applyHoverClasses();
    },
  });

  hoverApi = attachCurveHover({
    box,
    svg,
    getGeometry: () => hoverGeometry,
    bucketsMeta,
    windowLabel,
    bucketMin,
    touchCurve,
  });

  if (touchCurve) {
    svg.addEventListener("click", () => {
      if (pinnedId) { pinnedId = null; setHovered(null); }
    });
  }

  const legendItems = Array.isArray(legendSeries) && legendSeries.length ? legendSeries : series;
  const legend = h("div", { class: "hw-chart-legend" }, legendItems.map((s, idx) => {
    const color = sessionSeriesColor(s.color_index ?? idx);
    const sid = tokenSeriesSessionId(s);
    const modelTag = s.id !== sid && s.model && s.model !== "unknown" ? ` · ${s.model}` : "";
    const label = `${s.title || sid}${modelTag}`;
    const plotted = seriesEls.has(s.id);
    const chipProps = {
      class: `hw-legend-chip${plotted ? "" : " is-legend-only"}`,
      type: "button",
      dataset: { sessionId: sid, seriesId: s.id, colorIndex: String(s.color_index ?? idx), state: String(s.state || "idle").toLowerCase() },
      style: { "--series-color": color },
      title: `${s.project_name ? `[${s.project_name}] ` : ""}${label} · ${fmtTokens(s.tokens_1h)}`,
      onclick: (e) => {
        e?.stopPropagation?.();
        if (touchCurve && plotted && pinnedId !== s.id) {
          pinnedId = s.id;
          setHovered(s.id);
          return;
        }
        onOpenSession?.(sid, s);
      },
      oncontextmenu: agentBoardMenuItems
        ? (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, s, agentBoardMenuItems(), { onOpenSession }))
        : undefined,
    };
    if (touchCurve) {
      chipProps["aria-pressed"] = "false";
    } else if (plotted) {
      chipProps.onmouseenter = () => setHovered(s.id);
      chipProps.onmouseleave = () => setHovered(null);
      chipProps.onfocus = () => setHovered(s.id);
      chipProps.onblur = () => setHovered(null);
    }
    const chip = h("button", chipProps,
      h("span", { class: "hw-legend-swatch", "aria-hidden": "true" }),
      String(s.state || "").toLowerCase() === "running"
        ? h("span", { class: "hw-dot ok hw-legend-live", title: t("home.widget.state.running") })
        : null,
      h("span", { class: "hw-legend-title" }, label),
      s.project_name ? h("span", { class: "hw-legend-proj" }, s.project_name) : null,
      s.child_sessions > 0 ? h("span", {
        class: "hw-legend-child",
        title: t("home.widget.child_sessions_n", { n: s.child_sessions }),
      }, `+${s.child_sessions}`) : null,
      h("span", { class: "hw-legend-val" }, fmtTokens(s.tokens_1h)));
    chipEls.set(s.id, chip);
    return chip;
  }));

  return { box, svg, legend, peak: Math.max(1, rawPeak), scaleMax, bindHost: (el) => { hostEl = el; } };
}

