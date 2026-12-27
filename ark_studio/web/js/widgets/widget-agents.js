// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Layer 2A Agents home widget: agent list, token curve, and activity swimlane timeline.
import { h, relativeTime } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import {
  buildCurvePath, buildSwimlaneCells, curveXAxisTicks, curveYAxisTicks, fmtTokens,
  formatBucketTimeRange, groupTokenSeries, normalizeCurveWindow, normalizeTokenCurveGroup,
  selectCurveHighlightPoints, sessionSeriesColor,
} from "../home-widgets-model.js";
import { tokenSeriesSessionId } from "../token-series-session.js";
import {
  agentStateLabel, fmtCount, openDeckMenu, renderDeckMoreButton,
  statusDotClass, svgEl, variantSwitcher,
} from "./widget-shared.js";
import { buildAgentBoardMenuItems, buildAgentItemMenuItems } from "./widget-menus.js";
import {
  attachCurveHover, buildAxisGridElements, buildCurveCanvas, createTruePixelSvgBox,
  makeCurveWindowPill,
} from "./widget-curves.js";
import { sortTokenSeriesSessions } from "../token-series-store.js";
import { readTokenCurvePrefs } from "../token-curve-prefs.js";

// --------------------------------------------------------- Layer 2A: Agents
export function renderAgentList(pulse, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  onOpenSession,
  onOpenSessions,
  onOpenUnit,
  onLaunchSession,
  agentBoardMenuItems,
}) {
  const items = pulse.agents.items || [];
  if (!items.length) {
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, t("home.widget.agents_empty")),
      onLaunchSession ? h("button", {
        class: "btn sm ghost", type: "button",
        onclick: () => onLaunchSession(),
      }, icon("plus", "sm"), t("home.widget.launch_session")) : null);
  }
  const limit = rowLimit || (compact ? 3 : 8);
  const viewAll = onOpenSessions || (items[0] ? () => onOpenSession?.(items[0].id) : onLaunchSession);
  return h("div", { class: "hw-list" },
    ...items.slice(0, limit).map((item, idx) => {
      const dotCls = statusDotClass(item.state, item.stalled);
      const seriesColor = sessionSeriesColor(item.color_index ?? idx);
      const tokTotal = Number(item.tokens) || ((Number(item.tokens_in) || 0) + (Number(item.tokens_out) || 0));
      const metaParts = [];
      if (item.model) metaParts.push(item.model);
      else if (item.provider) metaParts.push(item.provider);
      if (item.subagents_running > 0) metaParts.push(t("home.widget.subagents_n", { n: item.subagents_running }));
      if (item.bg_tasks_running > 0) metaParts.push(t("home.widget.bg_tasks_n", { n: item.bg_tasks_running }));
      if (tokTotal > 0) metaParts.push(`${fmtTokens(tokTotal)} tok`);
      return h("div", {
        class: `hw-row hw-agent-row state-${dotCls}`,
        role: "button",
        tabindex: "0",
        dataset: { sessionId: item.id, state: item.state, colorIndex: String(item.color_index ?? idx) },
        style: { "--series-color": seriesColor },
        onclick: () => onOpenSession?.(item.id, item),
        onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenSession?.(item.id, item); } },
        oncontextmenu: (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, item, agentBoardMenuItems(), { onOpenSession })),
      },
        h("span", { class: "hw-agent-swatch", "aria-hidden": "true" }),
        h("span", { class: `hw-dot ${dotCls}`, title: agentStateLabel(item) }),
        h("div", { class: "hw-row-main" },
          h("div", { class: "hw-row-top" },
            h("span", { class: "hw-row-title", title: item.title || item.id }, item.title || item.id),
            item.project_name ? h("span", { class: "hw-proj-chip", title: item.project_name }, item.project_name) : null,
            item.child_sessions > 0 ? h("span", {
              class: "hw-child-badge",
              title: t("home.widget.child_sessions_n", { n: item.child_sessions }),
            }, `+${item.child_sessions}`) : null,
            item.remote_worker?.name ? h("span", { class: "hw-uid-chip", title: item.remote_worker.mirror_dir || "" }, item.remote_worker.name) : null,
            item.task_ref ? h("button", {
              class: "hw-uid-chip", type: "button",
              title: item.task_ref,
              onclick: (e) => { e.stopPropagation(); onOpenUnit?.(item.task_ref, item); },
            }, item.task_ref) : null),
          h("div", { class: "hw-row-meta muted" },
            h("span", { class: `hw-state-tag tone-${dotCls}` }, agentStateLabel(item)),
            metaParts.length ? h("span", null, ` · ${metaParts.join(" · ")}`) : null)),
        item.last_at ? h("span", { class: "hw-row-time muted" }, relativeTime(item.last_at)) : null);
    }),
    mobileDeck ? renderDeckMoreButton(items.length, limit, viewAll) : null);
}

/**
 * Renders gridlines, crisp Y-axis token unit ticks, and X-axis time ticks in true 1:1 CSS pixels.
 */

export function renderTokenCurve(pulse, {
  ctx,
  compact,
  touchCurve = false,
  curveGroup = "all",
  curveWindow = "1h",
  windowLoading = false,
  showGrid = true,
  smoothCurve = null,
  onSelectWindow = null,
  onSwitchCurveGroup = null,
  onOpenSession,
  agentBoardMenuItems = null,
}) {
  const buckets = pulse.token_series.buckets || [];
  const totals = buckets.map((b) => Number(b.total) || 0);
  const cached = buckets.map((b) => Number(b.cache_read) || 0);
  const sumTokens = totals.reduce((a, b) => a + b, 0);
  const sumEvents = buckets.reduce((a, b) => a + (Number(b.events) || 0), 0);
  const activeWindow = normalizeCurveWindow(curveWindow || pulse.token_series?.window_label || "1h");
  const bucketMin = pulse.token_series?.bucket_min || null;
  const singleH = compact ? 96 : 136;
  const subH = compact ? 74 : 92;

  const metaById = new Map((pulse.agents.items || []).map((it) => [it.id, it]));
  const allSeries = sortTokenSeriesSessions((pulse.token_series.sessions || []).map((s) => {
    const sid = tokenSeriesSessionId(s);
    const m = metaById.get(sid) || metaById.get(s.id);
    const bVals = Array.isArray(s.buckets) ? s.buckets : [];
    const tokWin = s.tokens_1h != null ? Math.max(0, Number(s.tokens_1h) || 0) : bVals.reduce((a, v) => a + (Number(v) || 0), 0);
    return {
      ...s,
      session_id: sid,
      provider: s.provider || m?.provider || m?.platform || "",
      platform: s.platform || m?.platform || "",
      model: s.model || m?.model || "",
      project_id: s.project_id || m?.project_id || "",
      project_name: s.project_name || m?.project_name || "",
      tokens_1h: tokWin,
    };
  }));
  const curvePrefs = readTokenCurvePrefs();
  const effectiveSmooth = smoothCurve != null ? Boolean(smoothCurve) : curvePrefs.curve_style !== "linear";
  const maxCurves = curvePrefs.max_lines || (compact ? 6 : 8);
  const maxLegend = Math.max(maxCurves, compact ? 10 : 16);
  const series = allSeries.slice(0, maxCurves);
  const legendSeries = allSeries.slice(0, maxLegend);
  const tokensWinLabel = t("home.widget.tokens_window", { w: activeWindow });
  const makeWindowPill = () => makeCurveWindowPill({ activeWindow, windowLoading, onSelectWindow });

  if (allSeries.length > 0) {
    const distinctProjects = new Set(allSeries.map((s) => s.project_id || s.project_name).filter(Boolean));
    const allowProject = distinctProjects.size > 1;
    const activeGroup = normalizeTokenCurveGroup(curveGroup, allowProject);
    const groupModes = allowProject ? ["all", "provider", "model", "project"] : ["all", "provider", "model"]; // i18n-ignore: mode ids, labels from t()
    const groupSwitch = onSwitchCurveGroup ? h("div", {
      class: "hw-curve-group-switch",
      role: "group",
      "aria-label": t("home.widget.curve_group.aria"),
    }, groupModes.map((g) => {
      const fullLabel = t(`home.widget.curve_group.${g}`);
      const shortLabel = t(`home.widget.curve_group_short.${g}`);
      return h("button", {
        class: `hw-cg-btn${activeGroup === g ? " is-active" : ""}`,
        type: "button",
        title: fullLabel,
        "aria-label": fullLabel,
        "aria-pressed": String(activeGroup === g),
        dataset: { curveGroup: g },
        onclick: (e) => { e?.stopPropagation?.(); if (activeGroup !== g) onSwitchCurveGroup(g); },
      },
        h("span", { class: "hw-cg-full" }, fullLabel),
        h("span", { class: "hw-cg-short", "aria-hidden": "true" }, shortLabel));
    })) : null;
    const tokenSummaryTitle = `${fmtTokens(sumTokens)} ${tokensWinLabel} · ${t("home.widget.events_n", { n: fmtCount(sumEvents) })}`;
    const tokenStatEl = h("span", { class: "hw-chart-stat", title: tokenSummaryTitle },
      h("b", null, fmtTokens(sumTokens)),
      h("span", { class: "hw-chart-stat-unit" }, ` ${t("home.widget.unit_tokens")}`),
      makeWindowPill());
    const eventsStatEl = h("span", { class: "hw-chart-stat hw-chart-stat-events muted" }, t("home.widget.events_n", { n: fmtCount(sumEvents) }));

    if (activeGroup !== "all") {
      const groups = groupTokenSeries(allSeries, activeGroup, {
        fallbackLabel: t("home.widget.curve_group.other"),
        bucketLen: Math.max(buckets.length, 12),
      });
      const subMaxCurves = compact ? 4 : 6;
      const subMaxLegend = compact ? 8 : 16;
      const stack = h("div", { class: "hw-curve-stack", dataset: { curveGroup: activeGroup } },
        groups.map((grp) => {
          const built = buildCurveCanvas({
            ctx,
            series: grp.sessions.slice(0, subMaxCurves),
            legendSeries: grp.sessions.slice(0, subMaxLegend),
            totals: grp.totals,
            bucketsMeta: buckets,
            bucketMin,
            compact,
            defaultW: 320,
            defaultH: subH,
            isSub: true,
            windowLabel: activeWindow,
            showGrid,
            smoothCurve: effectiveSmooth,
            smoothing: curvePrefs.smoothing,
            yScaleMode: curvePrefs.y_scale,
            touchCurve,
            onOpenSession,
            showTotalRef: grp.sessions.length > 1 && curvePrefs.show_total,
            agentBoardMenuItems,
          });
          const pane = h("div", { class: "hw-curve-pane", dataset: { groupKey: grp.key } },
            h("div", { class: "hw-curve-pane-head" },
              grp.running > 0 ? h("span", { class: "hw-dot ok" }) : null,
              h("b", { class: "hw-curve-pane-title" }, grp.label),
              h("span", { class: "hw-curve-pane-meta muted" },
                `${fmtTokens(grp.sumTokens)} · ${t("home.widget.peak")} ${fmtTokens(grp.peak)}`),
              grp.sessions.length > 1 ? h("span", { class: "hw-legend-total" },
                h("i", { class: "hw-legend-dash", "aria-hidden": "true" }),
                t("home.widget.curve_total")) : null),
            built.box,
            built.legend);
          built.bindHost(pane);
          return pane;
        }));
      return h("div", {
        class: `hw-chart-wrap is-grouped ${touchCurve ? "is-touch" : ""} ${windowLoading ? "is-loading" : ""}`.trim(),
        dataset: { curveGroup: activeGroup, curveWindow: activeWindow, showGrid: showGrid ? "1" : "0", curveSmooth: effectiveSmooth ? "1" : "0" },
      },
        h("div", { class: "hw-chart-stats hw-curve-toolbar" },
          h("div", { class: "hw-curve-metrics" },
            tokenStatEl,
            eventsStatEl),
          groupSwitch ? h("div", { class: "hw-curve-controls" }, groupSwitch) : null),
        stack);
    }

    const built = buildCurveCanvas({
      ctx,
      series,
      legendSeries,
      totals,
      bucketsMeta: buckets,
      bucketMin,
      compact,
      defaultW: 320,
      defaultH: singleH,
      isSub: false,
      windowLabel: activeWindow,
      showGrid,
      smoothCurve: effectiveSmooth,
      smoothing: curvePrefs.smoothing,
      yScaleMode: curvePrefs.y_scale,
      touchCurve,
      onOpenSession,
      showTotalRef: allSeries.length > 1 && curvePrefs.show_total,
      agentBoardMenuItems,
    });
    const wrap = h("div", {
      class: `hw-chart-wrap is-adaptive ${touchCurve ? "is-touch" : ""} ${windowLoading ? "is-loading" : ""}`.trim(),
      dataset: { curveGroup: "all", curveWindow: activeWindow, showGrid: showGrid ? "1" : "0", curveSmooth: effectiveSmooth ? "1" : "0" },
    },
      h("div", { class: "hw-chart-stats hw-curve-toolbar" },
        h("div", { class: "hw-curve-metrics" },
          tokenStatEl,
          eventsStatEl,
          h("span", { class: "hw-chart-stat hw-chart-stat-peak muted" }, `${t("home.widget.peak")} ${fmtTokens(built.peak)}`)),
        (groupSwitch || allSeries.length > 1) ? h("div", { class: "hw-curve-controls" },
          groupSwitch,
          allSeries.length > 1 ? h("span", { class: "hw-legend-total" },
            h("i", { class: "hw-legend-dash", "aria-hidden": "true" }),
            t("home.widget.curve_total")) : null) : null),
      built.box,
      built.legend);
    built.bindHost(wrap);
    return wrap;
  }

  // Legacy aggregate fallback when per-session series are absent or all zero.
  const rawPeak = Math.max(0, ...totals, ...cached);
  const yScale = curveYAxisTicks(rawPeak);
  const scaleMax = yScale.scaleMax;
  let legacyHoverGeo = null;
  let legacyHoverApi = null;
  const { box, svg } = createTruePixelSvgBox({
    defaultW: 320,
    defaultH: singleH,
    isSub: false,
    renderIntoSvg: (targetSvg, w, hgt) => {
      legacyHoverApi?.hide?.();
      const pad = showGrid
        ? { left: 38, right: 10, top: 10, bottom: 20 }
        : { left: 8, right: 8, top: 8, bottom: 8 };
      const pathOpts = {
        width: w,
        height: hgt,
        padLeft: pad.left,
        padRight: pad.right,
        padTop: pad.top,
        padBottom: pad.bottom,
        maxValue: scaleMax,
        smooth: effectiveSmooth,
      };
      const xTicks = curveXAxisTicks(activeWindow, {
        nowLabel: t("home.widget.curve.now"),
        compact: Boolean(compact || w < 360),
      });
      for (const el of buildAxisGridElements({ w, hgt, pad, yScale, xTicks, showGrid })) {
        targetSvg.appendChild(el);
      }
      const totalPath = buildCurvePath(totals, pathOpts);
      const cachePath = buildCurvePath(cached, pathOpts);
      if (totalPath.area) targetSvg.appendChild(svgEl("path", { class: "hw-curve-area primary", d: totalPath.area }));
      if (cachePath.line) targetSvg.appendChild(svgEl("path", { class: "hw-curve-line secondary", d: cachePath.line }));
      if (totalPath.line) targetSvg.appendChild(svgEl("path", { class: "hw-curve-line primary", d: totalPath.line }));
      for (const p of selectCurveHighlightPoints(totalPath.points)) {
        targetSvg.appendChild(svgEl("circle", { class: "hw-curve-dot primary", cx: p.x, cy: p.y, r: 2.5 }));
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
      const hd = svgEl("circle", {
        class: "hw-curve-hover-dot primary",
        cx: pad.left,
        cy: hgt - pad.bottom,
        r: 3.4,
        "aria-hidden": "true",
      });
      targetSvg.appendChild(hd);
      legacyHoverGeo = {
        w,
        hgt,
        plot: totalPath.plot,
        bucketCount: totalPath.points.length,
        crosshair,
        hoverDots: totalPath.points.length ? [{ el: hd, points: totalPath.points, id: "_total" }] : [],
        seriesCurves: [],
        totals,
        cached,
      };
    },
  });
  legacyHoverApi = attachCurveHover({
    box,
    svg,
    getGeometry: () => legacyHoverGeo,
    bucketsMeta: buckets,
    windowLabel: activeWindow,
    bucketMin,
    touchCurve,
  });

  const topSessions = (pulse.agents.items || []).slice(0, compact ? 2 : 3);
  return h("div", {
    class: `hw-chart-wrap is-adaptive ${windowLoading ? "is-loading" : ""}`.trim(),
    dataset: { curveWindow: activeWindow, showGrid: showGrid ? "1" : "0", curveSmooth: effectiveSmooth ? "1" : "0" },
  },
    h("div", { class: "hw-chart-stats" },
      h("span", { class: "hw-chart-stat" },
        h("b", null, fmtTokens(sumTokens)),
        h("span", { class: "hw-chart-stat-unit" }, ` ${t("home.widget.unit_tokens")}`),
        makeWindowPill()),
      h("span", { class: "hw-chart-stat muted" }, t("home.widget.events_n", { n: fmtCount(sumEvents) })),
      h("span", { class: "hw-chart-stat muted" }, `${t("home.widget.peak")} ${fmtTokens(Math.max(1, rawPeak))}`)),
    box,
    topSessions.length ? h("div", { class: "hw-chart-legend" }, topSessions.map((s, idx) => h("button", {
      class: "hw-legend-chip", type: "button",
      style: { "--series-color": sessionSeriesColor(s.color_index ?? idx) },
      onclick: () => onOpenSession?.(s.id, s),
      oncontextmenu: agentBoardMenuItems
        ? (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, s, agentBoardMenuItems(), { onOpenSession }))
        : undefined,
    }, h("span", { class: "hw-legend-swatch", "aria-hidden": "true" }), h("span", { class: "hw-legend-title" }, s.title || s.id)))) : null);
}

export function renderAgentTimeline(pulse, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  curveWindow = "1h",
  windowLoading = false,
  onSelectWindow = null,
  onOpenSession,
  onOpenSessions,
  agentBoardMenuItems,
}) {
  const activeWindow = normalizeCurveWindow(curveWindow || pulse.token_series?.window_label || "1h");
  const buckets = pulse.token_series?.buckets || [];
  const bucketMin = pulse.token_series?.bucket_min || null;
  const metaById = new Map((pulse.agents.items || []).map((it) => [it.id, it]));
  const rawSeries = sortTokenSeriesSessions((pulse.token_series?.sessions || []).map((s, idx) => {
    const sid = tokenSeriesSessionId(s);
    const m = metaById.get(sid) || metaById.get(s.id);
    const bVals = Array.isArray(s.buckets) ? s.buckets : [];
    const tokWin = s.tokens_1h != null ? Math.max(0, Number(s.tokens_1h) || 0) : bVals.reduce((a, v) => a + (Number(v) || 0), 0);
    return {
      ...s,
      session_id: sid,
      project_id: s.project_id || m?.project_id || "",
      project_name: s.project_name || m?.project_name || "",
      state: s.state || m?.state || "idle",
      stalled: Boolean(s.stalled || m?.stalled),
      child_sessions: Number(s.child_sessions ?? m?.child_sessions) || 0,
      color_index: s.color_index ?? m?.color_index ?? idx,
      tokens_1h: tokWin,
    };
  }));
  const hasBucketedSeries = rawSeries.length > 0 && rawSeries.some((s) => Array.isArray(s.buckets) && s.buckets.length > 0);
  const winPill = makeCurveWindowPill({ activeWindow, windowLoading, onSelectWindow });

  if (hasBucketedSeries) {
    const limit = rowLimit || (compact ? 4 : 6);
    const series = rawSeries.slice(0, limit);
    const isNarrow = Boolean(compact || mobileDeck);
    const { globalPeak, lanes } = buildSwimlaneCells(series, {
      bucketsMeta: buckets,
      windowLabel: activeWindow,
      bucketMin,
      compact: isNarrow,
    });
    const sumTokens = buckets.length
      ? buckets.reduce((a, b) => a + (Number(b.total) || 0), 0)
      : rawSeries.reduce((a, s) => a + (Number(s.tokens_1h) || 0), 0);
    const axisTicks = curveXAxisTicks(activeWindow, {
      nowLabel: t("home.widget.curve.now"),
      compact: true,
    });
    const viewAll = onOpenSessions || (series[0] ? () => onOpenSession?.(tokenSeriesSessionId(series[0]), series[0]) : null);

    return h("div", {
      class: `hw-timeline is-segmented ${isNarrow ? "is-narrow" : ""} ${windowLoading ? "is-loading" : ""}`.trim(),
      dataset: { curveWindow: activeWindow },
    },
      h("div", { class: "hw-lane-toolbar" },
        h("span", { class: "hw-chart-stat" },
          h("b", null, fmtTokens(sumTokens)),
          h("span", { class: "hw-chart-stat-unit" }, ` ${t("home.widget.unit_tokens")}`),
          winPill),
        h("span", { class: "hw-lane-peak muted" }, `${t("home.widget.peak")} ${fmtTokens(globalPeak)}`)),
      ...lanes.map(({ session: item, cells }, idx) => {
        const sid = tokenSeriesSessionId(item);
        const seriesColor = sessionSeriesColor(item.color_index ?? idx);
        const isRunning = String(item.state || "").toLowerCase() === "running";
        const cellSum = cells.reduce((a, c) => a + c.value, 0);
        const tok = Array.isArray(item.buckets) && item.buckets.length ? cellSum : (Number(item.tokens_1h) || 0);
        const modelTag = item.id !== sid && item.model && item.model !== "unknown" ? ` · ${item.model}` : "";
        const laneTitle = `${item.title || sid}${modelTag}`;
        const fullTitle = `${item.project_name ? `[${item.project_name}] ` : ""}${laneTitle}`;
        return h("button", {
          class: "hw-lane hw-lane-segmented",
          type: "button",
          dataset: { sessionId: sid, seriesId: item.id, colorIndex: String(item.color_index ?? idx), state: item.state },
          style: { "--series-color": seriesColor },
          onclick: () => onOpenSession?.(sid, item),
          oncontextmenu: (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, item, agentBoardMenuItems(), { onOpenSession })),
        },
          h("span", { class: "hw-lane-head" },
            h("span", { class: "hw-lane-label", title: fullTitle },
              h("span", { class: `hw-lane-dot ${isRunning ? "is-live" : ""}`.trim(), title: agentStateLabel(item) }),
              h("span", { class: "hw-lane-name" }, laneTitle),
              item.project_name ? h("span", { class: "hw-proj-chip", title: item.project_name }, item.project_name) : null,
              item.child_sessions > 0 ? h("span", {
                class: "hw-child-badge",
                title: t("home.widget.child_sessions_n", { n: item.child_sessions }),
              }, `+${item.child_sessions}`) : null),
            h("span", { class: "hw-lane-val muted" }, tok > 0 ? fmtTokens(tok) : agentStateLabel(item))),
          h("span", { class: "hw-lane-strip", "aria-hidden": "true" }, cells.map((cell, ci) => {
            const active = cell.value > 0;
            const rangeLabel = formatBucketTimeRange(
              { startAt: cell.startAt, endAt: cell.endAt },
              { windowLabel: activeWindow, spanMin: cell.spanMin },
            );
            const cellTitle = `${rangeLabel} · ${active ? `${fmtTokens(cell.value)} tokens` : "0"}`;
            return h("span", {
              class: `hw-lane-cell ${active ? "is-active" : "is-empty"}`,
              style: active ? { "--series-color": seriesColor, "--cell-alpha": `${cell.intensityPct}%` } : undefined,
              dataset: { cellIndex: String(ci), value: String(cell.value), intensity: String(cell.intensityPct) },
              title: cellTitle,
            });
          })));
      }),
      h("div", { class: "hw-lane-axis", "aria-hidden": "true" },
        axisTicks.map((tk) => h("span", { class: "hw-lane-tick" }, tk.label))),
      mobileDeck ? renderDeckMoreButton(rawSeries.length, limit, viewAll) : null);
  }

  // Graceful fallback when token_series.sessions is absent/empty (e.g. brand-new live sessions).
  const allItems = pulse.agents.items || [];
  const limit = rowLimit || (compact ? 4 : 6);
  const items = allItems.slice(0, limit);
  if (!items.length) return h("div", { class: "hw-empty muted" }, t("home.widget.agents_empty"));
  const maxTok = Math.max(1, ...items.map((i) => Number(i.tokens) || ((Number(i.tokens_in) || 0) + (Number(i.tokens_out) || 0))));
  const viewAll = onOpenSessions || (items[0] ? () => onOpenSession?.(items[0].id) : null);
  return h("div", { class: "hw-timeline", dataset: { curveWindow: activeWindow } },
    onSelectWindow ? h("div", { class: "hw-lane-toolbar" },
      h("span", { class: "hw-chart-stat muted" }, winPill)) : null,
    ...items.map((item, idx) => {
      const dotCls = statusDotClass(item.state, item.stalled);
      const seriesColor = sessionSeriesColor(item.color_index ?? idx);
      const tok = Number(item.tokens) || ((Number(item.tokens_in) || 0) + (Number(item.tokens_out) || 0));
      const widthPct = item.state === "running"
        ? Math.max(38, Math.round((tok / maxTok) * 100))
        : Math.max(16, Math.round((tok / maxTok) * 85));
      return h("button", {
        class: "hw-lane", type: "button",
        dataset: { sessionId: item.id, colorIndex: String(item.color_index ?? idx) },
        onclick: () => onOpenSession?.(item.id, item),
        oncontextmenu: (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, item, agentBoardMenuItems(), { onOpenSession })),
      },
        h("span", { class: "hw-lane-label", title: `${item.project_name ? `[${item.project_name}] ` : ""}${item.title || item.id}` },
          h("span", { class: `hw-dot ${dotCls}` }),
          h("span", { class: "hw-lane-name" }, item.title || item.id),
          item.project_name ? h("span", { class: "hw-proj-chip" }, item.project_name) : null),
        h("span", { class: "hw-lane-track" },
          h("span", {
            class: `hw-lane-bar is-session tone-${dotCls} ${item.state === "running" ? "is-live" : ""}`.trim(),
            style: { width: `${Math.min(100, widthPct)}%`, "--series-color": seriesColor },
          })),
        h("span", { class: "hw-lane-val muted" }, tok > 0 ? fmtTokens(tok) : agentStateLabel(item)));
    }),
    mobileDeck ? renderDeckMoreButton(allItems.length, limit, viewAll) : null);
}

export function renderAgentsWidget(pulse, variant, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  touchCurve = false,
  curveGroup = "all",
  curveWindow = "1h",
  windowLoading = false,
  showGrid = true,
  smoothCurve = null,
  onSelectWindow = null,
  onToggleGrid = null,
  onToggleSmooth = null,
  onSwitchCurveGroup = null,
  onOpenSession,
  onOpenSessions,
  onOpenUnit,
  onLaunchSession,
  onSwitchVariant,
  onRefresh,
}) {
  const ag = pulse.agents;
  const distinctProjects = new Set((pulse.token_series?.sessions || []).map((s) => s.project_id || s.project_name).filter(Boolean));
  const allowProject = distinctProjects.size > 1;
  const resolvedSmooth = smoothCurve != null ? Boolean(smoothCurve) : readTokenCurvePrefs().curve_style !== "linear";
  const agentBoardMenuItems = () => buildAgentBoardMenuItems({
    variant,
    curveWindow,
    curveGroup: normalizeTokenCurveGroup(curveGroup, allowProject),
    allowProject,
    showGrid,
    smoothCurve: resolvedSmooth,
    onSelectWindow,
    onSwitchCurveGroup,
    onSwitchVariant,
    onToggleGrid,
    onToggleSmooth,
    onRefresh,
  });

  const summary = ag.errored > 0
    ? t("home.widget.agents_sum_err", { r: ag.running, e: ag.errored })
    : t("home.widget.agents_sum", { r: ag.running, w: ag.waiting });
  const body = variant === "token-curve"
    ? renderTokenCurve(pulse, {
      ctx, compact, touchCurve, curveGroup, curveWindow, windowLoading, showGrid, smoothCurve,
      onSelectWindow, onSwitchCurveGroup, onOpenSession, agentBoardMenuItems,
    })
    : variant === "timeline"
      ? renderAgentTimeline(pulse, {
        ctx, compact, rowLimit, mobileDeck, curveWindow, windowLoading,
        onSelectWindow, onOpenSession, onOpenSessions, agentBoardMenuItems,
      })
      : renderAgentList(pulse, { ctx, compact, rowLimit, mobileDeck, onOpenSession, onOpenSessions, onOpenUnit, onLaunchSession, agentBoardMenuItems });

  return h("div", {
    class: "hw-card hw-agents-card",
    dataset: { widget: "agents", variant, curveWindow },
    oncontextmenu: (e) => openDeckMenu(e, agentBoardMenuItems()),
  },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("sparkles", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.agents")),
        h("span", { class: `hw-count-pill ${ag.errored ? "bad" : ag.running ? "ok" : ""}`.trim(), title: summary }, summary),
        ag.subagents_running > 0 ? h("span", { class: "hw-count-pill", dataset: { metric: "subagents" } }, t("home.widget.subagents_n", { n: ag.subagents_running })) : null,
        ag.bg_tasks_running > 0 ? h("span", { class: "hw-count-pill", dataset: { metric: "bg_tasks" } }, t("home.widget.bg_tasks_n", { n: ag.bg_tasks_running })) : null),
      variantSwitcher("agents", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

