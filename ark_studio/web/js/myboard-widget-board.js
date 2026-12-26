// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// MyBoard unified-view adaptive widget board (T-0986 / D-0841):
// Mounts the shared per-user Home widget board inside #/myboard's Full Mode
// "unified" display mode, restricted to MyBoard-supported widgets, with in-place
// live content refreshes that never destroy the board or interrupt edit mode.
import { h, fmtDate } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { PROFILE_REFRESHED, homeLayoutFor, saveHomeFeedLayout } from "./profile.js";
import { HOME_MONITOR_WIDGET_IDS, layoutFeed } from "./home-layout-model.js";
import { createHomeWidgetBoard } from "./home-widget-board.js";
import { runtimeCommandPanel } from "./home-widgets.js";
import { homeSupportCard } from "./support-panel.js";

export const MYBOARD_WIDGET_IDS = Object.freeze([
  "hero",
  "pulse",
  "agents",
  "gpu",
  "devices",
  "quota_health",
  "cost_budget",
  "feed",
  "support",
]);

const LIVE_REFRESH_IDS = Object.freeze([
  "hero",
  "pulse",
  "agents",
  "gpu",
  "devices",
  "quota_health",
  "cost_budget",
]);

const fmtNum = (n) => Number(n || 0).toLocaleString(getLang() === "zh" ? "zh-CN" : "en-US");
const barPct = (value, max) => (!value ? 0 : Math.max(8, Math.round((value / max) * 100)));

export function unifiedTrendEl(ov, onOpenMap) {
  const days = ov?.days || [];
  if (!days.length) return null;
  const max = Math.max(1, ...days.map((d) => Math.max(d.created || 0, d.completed || 0)));
  const totalCreated = days.reduce((s, d) => s + (Number(d.created) || 0), 0);
  const totalDone = days.reduce((s, d) => s + (Number(d.completed) || 0), 0);
  const bars = h("div", {
    class: "ov-bars", role: "img",
    "aria-label": t("home.trend_aria", { c: totalCreated, d: totalDone }),
  }, days.map((d) => h("div", {
    class: "ov-day", title: t("home.day_tip", { date: fmtDate(d.date), c: d.created || 0, d: d.completed || 0 }),
    dataset: { date: d.date },
  },
    h("span", { class: "ov-bar created", style: { height: `${barPct(d.created, max)}%` } }),
    h("span", { class: "ov-bar done", style: { height: `${barPct(d.completed, max)}%` } }))));
  const first = days[0]?.date;
  return h("button", {
    class: "ov-trend", type: "button", dataset: { kpi: "trend" },
    title: t("home.trend_title_14"),
    onclick: () => onOpenMap?.(),
  },
    h("div", { class: "ov-trend-head" },
      h("span", { class: "ov-kpi-k" }, t("home.trend")),
      h("span", { class: "ov-legend" },
        h("span", { class: "ov-key created" }), t("home.created"),
        h("b", { dataset: { total: "created" } }, fmtNum(totalCreated)),
        h("span", { class: "ov-key done" }), t("home.completed"),
        h("b", { dataset: { total: "done" } }, fmtNum(totalDone)))),
    bars,
    h("div", { class: "ov-axis" }, h("span", null, first ? fmtDate(first) : ""), h("span", null, t("home.today"))));
}

export function unifiedHeroBackdrop() {
  const ns = "http://www.w3.org/2000/svg";
  const el = (tag, attrs = {}) => {
    const n = document.createElementNS(ns, tag);
    for (const [k, v] of Object.entries(attrs)) n.setAttribute(k, String(v));
    return n;
  };
  const pts = [
    [250, 26, 7, "var(--accent)"], [305, 58, 9, "var(--accent)"], [368, 34, 7, "var(--green)"],
    [415, 76, 10, "var(--accent)"], [282, 114, 8, "var(--purple, #8b5cf6)"], [352, 104, 11, "var(--accent)"],
    [430, 134, 8, "var(--green)"], [322, 162, 9, "var(--amber)"], [392, 174, 8, "var(--accent)"],
    [258, 166, 6, "var(--green)"], [456, 48, 6, "var(--purple, #8b5cf6)"], [464, 104, 7, "var(--amber)"],
  ];
  const edges = [
    [0, 1], [1, 2], [1, 5], [2, 3], [3, 5], [3, 6], [4, 5], [4, 7],
    [5, 6], [5, 7], [5, 8], [6, 8], [7, 8], [7, 9], [2, 10], [3, 11], [6, 11],
  ];
  const svg = el("svg", { class: "mb-hero-svg", viewBox: "0 0 490 205", preserveAspectRatio: "xMaxYMid slice", "aria-hidden": "true" });
  for (const [a, b] of edges) {
    svg.appendChild(el("line", {
      x1: pts[a][0], y1: pts[a][1], x2: pts[b][0], y2: pts[b][1],
      stroke: "var(--accent)", "stroke-opacity": "0.18", "stroke-width": "1.3",
    }));
  }
  for (const [cx, cy, r, col] of pts) {
    svg.appendChild(el("circle", { cx, cy, r: r + 3.5, fill: col, "fill-opacity": "0.11" }));
    svg.appendChild(el("circle", { cx, cy, r, fill: "var(--card)", stroke: col, "stroke-opacity": "0.55", "stroke-width": "1.5" }));
    svg.appendChild(el("circle", { cx, cy, r: Math.max(2, r * 0.32), fill: col, "fill-opacity": "0.7" }));
  }
  return h("div", { class: "hero-graph mb-hero-backdrop", "aria-hidden": "true", inert: true }, svg);
}

export function createMyBoardWidgetBoard(ctx, {
  createSimpleFeed = null,
  initialHeroCard = null,
  initialRuntimeOpts = null,
  initialUnifiedPanel = null,
  initialLayout = null,
  saveLayout = undefined,
  onLayoutChange = null,
} = {}) {
  const latest = {
    heroCard: initialHeroCard,
    sharedRuntimeOpts: initialRuntimeOpts,
  };
  const topBarSlot = h("div", { class: "ov-feed-topbar-slot", dataset: { homeBefore: "feed" } });
  const needsHost = h("div", { class: "ov-needs-host" });
  const linesSlot = h("div", { class: "mb-simple-lines-slot" });
  if (initialUnifiedPanel) linesSlot.replaceChildren(initialUnifiedPanel);

  let simpleFeedEl = null;
  let feedMounted = false;
  let board = null;

  const ensureFeed = () => {
    if (feedMounted) return;
    feedMounted = true;
    if (typeof createSimpleFeed === "function") {
      simpleFeedEl = createSimpleFeed({
        topBarSlot,
        renderLinesView: () => linesSlot,
        defaultLayout: layoutFeed(initialLayout || homeLayoutFor(), "full"),
        onLayoutChange: (mode) => {
          needsHost.classList.toggle("is-feed-mode", mode !== "lines");
          board?.syncFeedMode?.(mode, "full");
          saveHomeFeedLayout(mode, "full").catch(() => {});
        },
      });
      needsHost.appendChild(simpleFeedEl);
    } else {
      needsHost.appendChild(linesSlot);
    }
  };

  const buildMonitor = (id) => {
    if (!latest.sharedRuntimeOpts || !HOME_MONITOR_WIDGET_IDS.includes(id)) return null;
    const hidden = new Set(HOME_MONITOR_WIDGET_IDS.filter((other) => other !== id));
    return runtimeCommandPanel(ctx, {
      ...latest.sharedRuntimeOpts,
      layout: "monitors",
      mobileDeck: false,
      hiddenWidgets: hidden,
      widgetOrder: [id],
    });
  };

  const buildWidget = (id) => {
    if (id === "hero") return latest.heroCard || null;
    if (id === "pulse") {
      if (!latest.sharedRuntimeOpts) return null;
      const el = runtimeCommandPanel(ctx, { ...latest.sharedRuntimeOpts, layout: "summary" });
      if (el) el.dataset.homeBlock = "pulse";
      return el;
    }
    if (HOME_MONITOR_WIDGET_IDS.includes(id)) return buildMonitor(id);
    if (id === "feed") {
      ensureFeed();
      return h("div", { class: "hw-feed-widget" }, topBarSlot, needsHost);
    }
    if (id === "support") return homeSupportCard(ctx);
    return null;
  };

  const boardOpts = {
    supportedWidgets: MYBOARD_WIDGET_IDS,
    boardScope: "global",
    buildWidget,
    onLayoutChange,
  };
  if (saveLayout) boardOpts.saveLayout = saveLayout;

  board = createHomeWidgetBoard(ctx, initialLayout || homeLayoutFor(), boardOpts);
  const element = h("div", {
    class: "mb-unified-wrap mb-unified-home ov-page mb-full-feed-wrap",
    dataset: { myboardWidgetBoard: "1" },
  }, board.element);

  const onProfileRefreshed = () => {
    if (!element.isConnected) {
      window.removeEventListener?.(PROFILE_REFRESHED, onProfileRefreshed);
      return;
    }
    if (board.syncExternalLayout(homeLayoutFor())) {
      onLayoutChange?.(board.layout());
    }
  };
  window.addEventListener?.(PROFILE_REFRESHED, onProfileRefreshed);

  const update = ({ heroCard = null, sharedRuntimeOpts = null, unifiedPanel = null, syncFeedPayload = null } = {}) => {
    latest.heroCard = heroCard;
    latest.sharedRuntimeOpts = sharedRuntimeOpts;
    ensureFeed();
    if (unifiedPanel) linesSlot.replaceChildren(unifiedPanel);
    board.refreshWidgets(LIVE_REFRESH_IDS);
    if (syncFeedPayload) simpleFeedEl?.syncExternalBoard?.(syncFeedPayload);
  };

  const destroy = () => {
    window.removeEventListener?.(PROFILE_REFRESHED, onProfileRefreshed);
    board.setEditing(false);
    board.destroy?.();
  };

  return {
    element,
    board,
    simpleFeed: () => simpleFeedEl,
    layout: () => board.layout(),
    isEditing: () => board.isEditing(),
    setEditing: (next) => board.setEditing(next),
    toggleEdit: (force) => board.toggleEdit(force),
    syncExternalLayout: (next) => board.syncExternalLayout(next),
    update,
    destroy,
  };
}
