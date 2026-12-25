// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home & MyBoard live runtime command widgets orchestrator (modularized under ./widgets/, T-0455).
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import {
  CURVE_WINDOW_KEY, HOME_WIDGET_REGISTRY, defaultMobileDeckTab, healthMeta,
  loadCurveGridVisible, loadCurveSmooth, loadCurveWindow, loadDeckState,
  loadDeviceAliases, loadDevicesHideOffline, loadGpuServerFilter, loadRhythmOpen,
  loadWidgetVariants, mobileDeckSummary, normalizeCurveWindow, normalizePulse,
  normalizeTokenCurveGroup, resolveDeviceLabel, saveCurveGridVisible,
  saveCurveSmooth, saveDeckState, saveDeviceAliases, saveDevicesHideOffline,
  saveGpuServerFilter, saveWidgetVariant, setDeviceAlias,
} from "./home-widgets-model.js";
import {
  CURVE_SMOOTH_CHANGED, DEVICE_ALIASES_CHANGED, PULSE_WINDOW_CHANGED,
  deckStorageKey, detectMobileDeck, detectTouchCurve, fmtCount, getCurveWindow, notifyToast,
  openDeckMenu, persistDeviceAliasServer, renderActionWidget, rhythmKey, serverJSON,
  setCurveWindow, showDeviceRenameModal, storageKey,
} from "./widgets/widget-shared.js";
import { renderAgentsWidget } from "./widgets/widget-agents.js";
import { renderDevicesWidget, renderGpuWidget } from "./widgets/widget-gpu-devices.js";
import { renderQuotaHealthWidget } from "./widgets/widget-quota.js";
import { renderCostBudgetWidget } from "./pm-wave2-ui.js";
import {
  applyTokenSeriesToPulse, fetchTokenSeriesWindow, getCachedTokenSeries,
  resolveTokenSeriesScope, scheduleTokenSeriesPrefetch, seedTokenSeries,
} from "./token-series-store.js";

export {
  CURVE_SMOOTH_CHANGED, DEVICE_ALIASES_CHANGED, PULSE_WINDOW_CHANGED,
  getCurveWindow, setCurveWindow,
};

// --------------------------------------------------------- Main Container
export function runtimeCommandPanel(ctx, {
  pulse: rawPulse,
  ov = null,
  stats: explicitStats = null,
  projectId = "",
  compact = false,
  layout = "stacked",
  hiddenWidgets = null,
  widgetOrder = null,
  trendEl = null,
  mobileDeck = null,
  onOpenSession = null,
  onOpenSessions = null,
  onOpenUnit = null,
  onOpenGpu = null,
  onOpenDevices = null,
  onOpenDeviceSettings = null,
  onOpenReview = null,
  onOpenMap = null,
  onLaunchSession = null,
  onRefreshPulse = null,
  onTokenSeriesUpdated = null,
} = {}) {
  const normFallback = {
    review: ov?.kpis?.review?.now,
    blocked: ov?.kpis?.blocked?.now,
    overdue: ov?.kpis?.overdue?.now,
  };
  let pulse = normalizePulse(rawPulse, normFallback);
  const tsScope = resolveTokenSeriesScope(projectId, ctx);
  const key = storageKey(ctx, projectId, compact);
  const storage = typeof localStorage !== "undefined" ? localStorage : null;
  let variants = loadWidgetVariants(storage, key);
  const cgKey = `${key}:curveGroup`;
  let curveGroup = (() => {
    try { return storage?.getItem?.(cgKey) || "all"; } catch { return "all"; }
  })();
  const hasStoredCurveWindow = (() => {
    try { return storage?.getItem?.(CURVE_WINDOW_KEY) != null; } catch { return false; }
  })();
  let curveWindow = hasStoredCurveWindow
    ? loadCurveWindow(storage)
    : normalizeCurveWindow(pulse.token_series?.window_label || pulse.agents?.token_curve?.window_label || "1h");
  let pendingWindow = null;
  let refreshSeq = 0;
  let showGrid = loadCurveGridVisible(storage);
  let smoothCurve = loadCurveSmooth(storage);
  let gpuFilter = loadGpuServerFilter(storage);
  let hideOfflineDevices = loadDevicesHideOffline(storage);
  let deviceAliases = (() => {
    const local = loadDeviceAliases(storage);
    const serverAliases = pulse.devices?.aliases;
    if (serverAliases && Object.keys(serverAliases).length > 0) {
      return saveDeviceAliases(storage, { ...local, ...serverAliases });
    }
    return local;
  })();

  let isMobile = detectMobileDeck(mobileDeck);
  let touchCurve = detectTouchCurve(mobileDeck);
  const rKey = rhythmKey(ctx, projectId);
  let rhythmOpen = loadRhythmOpen(storage, rKey, { isMobile });

  const showSummary = layout === "stacked" || layout === "summary";
  const showMonitors = layout === "stacked" || layout === "monitors";
  const hiddenSet = hiddenWidgets instanceof Set ? hiddenWidgets : new Set(Array.isArray(hiddenWidgets) ? hiddenWidgets : []);
  const monitorDefaults = ["agents", "gpu", "devices", "quota_health", "cost_budget"];
  const globalOrder = Array.isArray(widgetOrder) ? widgetOrder : [];
  const monitorRank = (id) => {
    const index = globalOrder.indexOf(id);
    return index === -1 ? 1e9 : index;
  };
  const orderedMonitors = showMonitors
    ? monitorDefaults.filter((id) => !hiddenSet.has(id)).sort((a, b) =>
      (monitorRank(a) - monitorRank(b)) || (monitorDefaults.indexOf(a) - monitorDefaults.indexOf(b)))
    : [];
  const gridIds = orderedMonitors.filter((id) => id !== "quota_health" && id !== "cost_budget" && !(compact && id === "devices"));
  const stripIds = orderedMonitors.filter((id) => id === "quota_health" || id === "cost_budget");
  const showDevices = gridIds.includes("devices");
  const allowedDeckTabs = gridIds.length ? gridIds : ["agents"];
  const dKey = deckStorageKey(ctx, projectId, compact);
  let deckState = loadDeckState(storage, dKey, {
    defaultTab: defaultMobileDeckTab(pulse),
    defaultOpen: !compact,
    allowedTabs: allowedDeckTabs,
  });

  const root = h("section", {
    class: `ov-cmd ${compact ? "is-compact" : ""} ${layout === "summary" ? "is-summary" : ""} ${layout === "monitors" ? "is-monitors" : ""}`.trim(),
    "aria-label": layout === "monitors" ? t("home.widget.agents") : t("home.pulse"),
    dataset: { health: pulse.health, layout },
  });

  const applyWindowTokenSeries = (tokenSeries, cleanWin) => {
    pulse = normalizePulse(applyTokenSeriesToPulse(pulse, tokenSeries), normFallback);
    pendingWindow = null;
    if (root.isConnected !== false) render();
    onTokenSeriesUpdated?.(tokenSeries, cleanWin, pulse);
    scheduleTokenSeriesPrefetch(tsScope, { exclude: cleanWin });
  };

  const refreshPulseFallback = async (targetWindow, seq, { fresh = false } = {}) => {
    const win = normalizeCurveWindow(targetWindow || curveWindow);
    try {
      if (!fresh && tsScope.scopeKey) {
        const fast = await fetchTokenSeriesWindow(tsScope, win);
        if (seq !== refreshSeq) return;
        if (fast.supported && fast.tokenSeries) {
          applyWindowTokenSeries(fast.tokenSeries, win);
          return;
        }
      }
      const isUnified = String(projectId || "").startsWith("unified:");
      if (isUnified || compact) {
        const freshParam = fresh ? "fresh=1&" : "";
        const board = await serverJSON(`/api/me/board?${freshParam}pulse_window=${encodeURIComponent(win)}`);
        if (seq !== refreshSeq) return;
        const projs = Array.isArray(board?.projects) ? board.projects : [];
        if (compact && projectId) {
          const hit = projs.find((p) => p.id === projectId);
          if (hit?.pulse) {
            pulse = normalizePulse(hit.pulse, normFallback);
            render();
            return;
          }
        }
        if (isUnified && (projs.length || board?.token_series)) {
          const scope = String(projectId).slice("unified:".length);
          const wanted = scope && scope !== "all" ? new Set(scope.split(",").filter(Boolean)) : null;
          const scoped = wanted ? projs.filter((p) => wanted.has(p.id)) : projs;
          const pulsed = scoped.filter((p) => p?.pulse);
          const topTS = !wanted ? (board?.token_series || null) : null;
          if (pulsed.length || topTS) {
            const bm = await import("./board-model.js");
            if (seq !== refreshSeq) return;
            const agg = bm.aggregateRuntimePulse(pulsed, { tokenSeries: topTS });
            if (agg) {
              pulse = normalizePulse(agg, normFallback);
              render();
              return;
            }
          }
        }
      } else {
        const nextOv = await serverJSON(`/api/project/overview?pulse_window=${encodeURIComponent(win)}`);
        if (seq !== refreshSeq) return;
        if (nextOv?.runtime_pulse) {
          pulse = normalizePulse(nextOv.runtime_pulse, normFallback);
          render();
          return;
        }
      }
    } catch { /* ignore transient network failure */ }
  };

  const triggerRefresh = async (nextWindow = null, { fresh = false } = {}) => {
    const win = normalizeCurveWindow(nextWindow || curveWindow);
    const seq = ++refreshSeq;
    try {
      if (typeof onRefreshPulse === "function") {
        const res = await onRefreshPulse(fresh ? { window: win, fresh: true } : { window: win });
        if (seq === refreshSeq && res?.tokenSeries) {
          applyWindowTokenSeries(res.tokenSeries, win);
        }
        return;
      }
      await refreshPulseFallback(win, seq, { fresh });
    } finally {
      if (seq === refreshSeq && pendingWindow === win) {
        pendingWindow = null;
        if (root.isConnected !== false) render();
      }
    }
  };

  const selectCurveWindow = (nextWin) => {
    const clean = setCurveWindow(nextWin);
    curveWindow = clean;
    const cached = showMonitors && tsScope.scopeKey ? getCachedTokenSeries(tsScope, clean) : null;
    if (cached) {
      applyWindowTokenSeries(cached, clean);
      try {
        window.dispatchEvent?.(new CustomEvent(PULSE_WINDOW_CHANGED, {
          detail: { window: clean, handledInPlace: true, scopeKey: tsScope.scopeKey, tokenSeries: cached },
        }));
      } catch { /* headless */ }
      return;
    }
    pendingWindow = clean;
    render();
    try {
      window.dispatchEvent?.(new CustomEvent(PULSE_WINDOW_CHANGED, {
        detail: { window: clean, handledInPlace: true, scopeKey: tsScope.scopeKey },
      }));
    } catch { /* headless */ }
    triggerRefresh(clean, { fresh: false });
  };

  const switchCurveGroup = (nextGroup) => {
    curveGroup = nextGroup || "all";
    try { storage?.setItem?.(cgKey, curveGroup); } catch { /* storage unavailable */ }
    render();
  };

  const toggleGrid = (nextOn) => {
    showGrid = saveCurveGridVisible(storage, nextOn);
    render();
  };

  const toggleSmooth = (nextOn) => {
    smoothCurve = saveCurveSmooth(storage, nextOn);
    try {
      window.dispatchEvent?.(new CustomEvent(CURVE_SMOOTH_CHANGED, { detail: { smooth: smoothCurve } }));
    } catch { /* headless */ }
    render();
  };

  const selectGpuFilter = (nextFilter) => {
    gpuFilter = saveGpuServerFilter(storage, nextFilter);
    render();
  };

  const toggleHideOfflineDevices = (nextHide) => {
    hideOfflineDevices = saveDevicesHideOffline(storage, nextHide);
    render();
  };

  const applyDeviceAlias = async (device, nextAlias) => {
    const id = String(device?.id || "").trim();
    if (!id) return;
    const clean = String(nextAlias || "").trim();
    deviceAliases = setDeviceAlias(storage, id, clean);
    // Keep server-side alias field on pulse items in sync for immediate zero-flicker updates.
    for (const it of pulse.devices?.items || []) {
      if (it.id === id) {
        it.alias = clean;
        it.label = clean || it.default_label || it.id;
      }
    }
    try {
      window.dispatchEvent?.(new CustomEvent(DEVICE_ALIASES_CHANGED, { detail: { deviceId: id, alias: clean } }));
    } catch { /* headless */ }
    render();
    notifyToast(ctx, clean
      ? t("home.widget.toast.device_renamed", { name: clean })
      : t("home.widget.toast.device_restored"), "ok");
    const serverMap = await persistDeviceAliasServer(id, clean);
    if (serverMap) {
      deviceAliases = saveDeviceAliases(storage, serverMap);
    }
  };

  const handleRenameDevice = (device, resolved) => {
    showDeviceRenameModal(ctx, {
      device,
      currentLabel: resolved.label,
      defaultLabel: resolved.defaultLabel,
      hasAlias: resolved.hasAlias,
      onSave: (next) => applyDeviceAlias(device, next),
      onRestore: () => applyDeviceAlias(device, ""),
    });
  };

  const handleRestoreDevice = (device) => applyDeviceAlias(device, "");

  const switchVariant = (widgetId, nextVariant) => {
    variants = saveWidgetVariant(storage, key, widgetId, nextVariant);
    render();
  };

  const renderAgentsCard = (extra = {}) => renderAgentsWidget(pulse, variants.agents, {
    ctx, compact, touchCurve, curveGroup, curveWindow, windowLoading: Boolean(pendingWindow),
    showGrid, smoothCurve,
    onSelectWindow: selectCurveWindow,
    onToggleGrid: toggleGrid,
    onToggleSmooth: toggleSmooth,
    onSwitchCurveGroup: switchCurveGroup,
    onOpenSession, onOpenSessions, onOpenUnit, onLaunchSession,
    onSwitchVariant: (v) => switchVariant("agents", v),
    onRefresh: () => triggerRefresh(null, { fresh: true }),
    ...extra,
  });

  const renderGpuCard = (extra = {}) => renderGpuWidget(pulse, variants.gpu, {
    ctx, compact, gpuFilter,
    onSelectGpuFilter: selectGpuFilter,
    onOpenGpu, onOpenUnit,
    onSwitchVariant: (v) => switchVariant("gpu", v),
    onRefresh: () => triggerRefresh(null, { fresh: true }),
    ...extra,
  });

  const renderDevicesCard = (extra = {}) => renderDevicesWidget(pulse, variants.devices, {
    ctx, compact,
    deviceAliases, hideOffline: hideOfflineDevices,
    onToggleHideOffline: toggleHideOfflineDevices,
    onRenameDevice: handleRenameDevice,
    onRestoreDevice: handleRestoreDevice,
    onOpenDevices, onOpenDeviceSettings,
    onSwitchVariant: (v) => switchVariant("devices", v),
    onRefresh: () => triggerRefresh(null, { fresh: true }),
    ...extra,
  });

  const renderActiveDeckWidget = () => {
    const deckRowLimit = compact ? 3 : 4;
    if (deckState.tab === "gpu") return renderGpuCard({ rowLimit: deckRowLimit, mobileDeck: true });
    if (deckState.tab === "devices" && showDevices) return renderDevicesCard({ rowLimit: deckRowLimit, mobileDeck: true });
    return renderAgentsCard({ rowLimit: deckRowLimit, mobileDeck: true, onRefresh: () => triggerRefresh() });
  };

  const renderMobileDeck = () => {
    const summary = mobileDeckSummary(pulse);
    const tabs = allowedDeckTabs.map((id) => summary[id]);

    const tabList = h("div", {
      class: "hw-deck-tabs",
      role: "tablist",
      "aria-label": t("home.widget.deck.aria"),
    }, tabs.map((tab) => h("button", {
      class: `hw-deck-tab ${deckState.tab === tab.id ? "is-active" : ""} tone-${tab.tone}`.trim(),
      type: "button",
      role: "tab",
      "aria-selected": String(deckState.tab === tab.id),
      dataset: { deckTab: tab.id },
      onclick: () => {
        if (deckState.tab !== tab.id || !deckState.open) {
          deckState = saveDeckState(storage, dKey, { tab: tab.id, open: true }, { allowedTabs: allowedDeckTabs });
          render();
        }
      },
    },
      h("span", { class: `hw-dot ${tab.tone}` }),
      h("span", { class: "hw-deck-tab-label" }, t(tab.labelKey)),
      h("span", { class: "hw-deck-tab-count" }, tab.count))));

    if (compact) {
      const deck = h("div", {
        class: `hw-mobile-deck is-compact-deck ${deckState.open ? "is-open" : "is-collapsed"}`.trim(),
        dataset: { deckOpen: deckState.open ? "1" : "0", activeTab: deckState.tab },
      },
        h("button", {
          class: "hw-deck-summary",
          type: "button",
          "aria-expanded": String(deckState.open),
          "aria-label": t("home.widget.deck.summary_aria"),
          onclick: () => {
            deckState = saveDeckState(storage, dKey, { ...deckState, open: !deckState.open }, { allowedTabs: allowedDeckTabs });
            render();
          },
        },
          h("span", { class: "hw-deck-summary-items" },
            h("span", { class: `hw-deck-sum-item tone-${summary.agents.tone}` },
              h("span", { class: `hw-dot ${summary.agents.tone}` }),
              h("span", { class: "hw-deck-sum-label" }, t(summary.agents.labelKey)),
              h("b", { class: "hw-deck-sum-count" }, summary.agents.count)),
            h("span", { class: "dot-sep", "aria-hidden": "true" }, "·"),
            h("span", { class: `hw-deck-sum-item tone-${summary.gpu.tone}` },
              h("span", { class: `hw-dot ${summary.gpu.tone}` }),
              h("span", { class: "hw-deck-sum-label" }, t(summary.gpu.labelKey)),
              h("b", { class: "hw-deck-sum-count" }, summary.gpu.count))),
          h("span", { class: "hw-deck-summary-chev", "aria-hidden": "true" },
            icon(deckState.open ? "chevron" : "chevronRight", "sm"))));
      if (deckState.open) {
        deck.appendChild(h("div", { class: "hw-deck-bar" }, tabList));
        deck.appendChild(h("div", { class: "hw-deck-body", role: "tabpanel" }, renderActiveDeckWidget()));
      }
      return deck;
    }

    const deck = h("div", {
      class: `hw-mobile-deck ${deckState.open ? "is-open" : "is-collapsed"}`.trim(),
      dataset: { deckOpen: deckState.open ? "1" : "0", activeTab: deckState.tab },
    },
      h("div", { class: "hw-deck-bar" },
        tabList,
        h("button", {
          class: "hw-deck-toggle",
          type: "button",
          "aria-expanded": String(deckState.open),
          "aria-label": deckState.open ? t("home.widget.deck.collapse") : t("home.widget.deck.expand"),
          title: deckState.open ? t("home.widget.deck.collapse") : t("home.widget.deck.expand"),
          onclick: () => {
            deckState = saveDeckState(storage, dKey, { ...deckState, open: !deckState.open }, { allowedTabs: allowedDeckTabs });
            render();
          },
        }, icon(deckState.open ? "chevron" : "chevronRight", "sm"))));
    if (deckState.open) {
      deck.appendChild(h("div", { class: "hw-deck-body", role: "tabpanel" }, renderActiveDeckWidget()));
    }
    return deck;
  };

  let quotaWidget = null;
  let costWidget = null;
  const ensureQuotaWidget = () => {
    if (!showMonitors || hiddenSet.has("quota_health")) return null;
    if (!quotaWidget) quotaWidget = renderQuotaHealthWidget(ctx, { projectId, compact });
    return quotaWidget;
  };
  const ensureCostWidget = () => {
    if (!showMonitors || hiddenSet.has("cost_budget")) return null;
    if (!costWidget) costWidget = renderCostBudgetWidget(ctx, { projectId, compact });
    return costWidget;
  };

  const render = () => {
    clear(root);
    const stats = explicitStats || ctx?.S?.stats || {};
    if (showSummary) {
      root.appendChild(renderActionWidget(pulse, variants.action, {
        ov, stats, compact, onOpenReview, onOpenMap,
        onSwitchVariant: (v) => switchVariant("action", v),
      }));
    }
    if (showMonitors) {
      if (isMobile) {
        if (gridIds.length) root.appendChild(renderMobileDeck());
      } else if (gridIds.length) {
        const gridClass = ["hw-runtime-grid", showDevices && gridIds.length > 1 ? "has-devices" : "",
          gridIds.length === 1 ? "is-single" : ""].filter(Boolean).join(" ");
        root.appendChild(h("div", { class: gridClass },
          ...gridIds.map((id) => (id === "agents" ? renderAgentsCard()
            : id === "gpu" ? renderGpuCard() : renderDevicesCard()))));
      }
      for (const id of stripIds) {
        const widget = id === "quota_health" ? ensureQuotaWidget() : ensureCostWidget();
        if (widget) root.appendChild(widget);
      }
    }

    if (showSummary && !compact && ov) {
      const days = ov.days || [];
      const created14 = days.reduce((s, d) => s + (Number(d.created) || 0), 0);
      const done14 = days.reduce((s, d) => s + (Number(d.completed) || 0), 0);
      const activeNow = ov.kpis?.active?.now ?? 0;
      const openNow = ov.kpis?.open?.now ?? 0;
      const footer = h("div", { class: `hw-rhythm ${rhythmOpen ? "is-open" : ""}`.trim() },
        h("div", { class: "hw-rhythm-bar" },
          h("div", { class: "hw-rhythm-metrics muted" },
            h("button", { class: "hw-rhythm-link", type: "button", onclick: () => onOpenMap?.({ statuses: ["active"] }) },
              `${t("home.kpi.active")} `, h("b", null, fmtCount(activeNow))),
            h("span", { class: "dot-sep" }, "·"),
            h("button", { class: "hw-rhythm-link", type: "button", onclick: () => onOpenMap?.({ statuses: ["inbox", "open", "active", "review", "blocked"] }) },
              `${t("home.kpi.open")} `, h("b", null, fmtCount(openNow))),
            h("span", { class: "dot-sep" }, "·"),
            h("span", null, t("home.rhythm.delta_14", { c: fmtCount(created14), d: fmtCount(done14) }))),
          trendEl ? h("button", {
            class: "link hw-rhythm-toggle", type: "button", "aria-expanded": String(rhythmOpen),
            onclick: () => {
              rhythmOpen = !rhythmOpen;
              try { storage?.setItem?.(rKey, rhythmOpen ? "1" : "0"); } catch { /* noop */ }
              render();
            },
          }, rhythmOpen ? t("home.rhythm.hide") : t("home.rhythm.show")) : null));
      if (rhythmOpen && trendEl) footer.appendChild(h("div", { class: "hw-rhythm-body" }, trendEl));
      root.appendChild(footer);
    }
  };

  if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
    const onAliasSync = () => {
      if (root.isConnected === false) {
        window.removeEventListener?.(DEVICE_ALIASES_CHANGED, onAliasSync);
        return;
      }
      deviceAliases = loadDeviceAliases(storage);
      render();
    };
    window.addEventListener(DEVICE_ALIASES_CHANGED, onAliasSync);

    const onWindowSync = (e) => {
      if (root.isConnected === false) {
        window.removeEventListener?.(PULSE_WINDOW_CHANGED, onWindowSync);
        return;
      }
      const next = normalizeCurveWindow(e?.detail?.window || loadCurveWindow(storage));
      if (next === curveWindow) return;
      curveWindow = next;
      if (showMonitors && tsScope.scopeKey) {
        const cached = getCachedTokenSeries(tsScope, next);
        if (cached) {
          applyWindowTokenSeries(cached, next);
          return;
        }
        if (e?.detail?.handledInPlace && e?.detail?.scopeKey !== tsScope.scopeKey) {
          pendingWindow = next;
          render();
          triggerRefresh(next, { fresh: false });
          return;
        }
      }
      render();
    };
    window.addEventListener(PULSE_WINDOW_CHANGED, onWindowSync);

    if (showMonitors) {
      const onSmoothSync = (e) => {
        if (root.isConnected === false) {
          window.removeEventListener?.(CURVE_SMOOTH_CHANGED, onSmoothSync);
          return;
        }
        const next = e?.detail && typeof e.detail.smooth === "boolean"
          ? e.detail.smooth
          : loadCurveSmooth(storage);
        if (next === smoothCurve) return;
        smoothCurve = next;
        render();
      };
      window.addEventListener(CURVE_SMOOTH_CHANGED, onSmoothSync);
    }
  }

  if (mobileDeck == null && typeof window !== "undefined" && typeof window.matchMedia === "function") {
    const mql = window.matchMedia("(max-width: 760px)");
    if (mql?.addEventListener) {
      const onMediaChange = (e) => {
        if (root.isConnected === false) {
          mql.removeEventListener?.("change", onMediaChange);
          return;
        }
        const nextMobile = Boolean(e.matches);
        if (nextMobile === isMobile) return;
        isMobile = nextMobile;
        touchCurve = detectTouchCurve(null);
        rhythmOpen = loadRhythmOpen(storage, rKey, { isMobile });
        deckState = loadDeckState(storage, dKey, {
          defaultTab: defaultMobileDeckTab(pulse),
          defaultOpen: !compact,
          allowedTabs: allowedDeckTabs,
        });
        render();
      };
      mql.addEventListener("change", onMediaChange);
    }
  }

  if (showMonitors && tsScope.scopeKey && (pulse.token_series?.buckets?.length || pulse.token_series?.sessions?.length)) {
    seedTokenSeries(tsScope, pulse.token_series);
  }

  render();

  // If mounted on MyBoard without a custom onRefreshPulse and the persisted curve window
  // differs from the initial server payload (default 1h), fetch the matching window once;
  // otherwise schedule idle multi-window prefetch so switching windows is 0ms.
  if (showMonitors && typeof fetch === "function") {
    const payloadWin = normalizeCurveWindow(pulse.token_series?.window_label || "1h");
    if (!onRefreshPulse && curveWindow !== payloadWin) {
      const cached = tsScope.scopeKey ? getCachedTokenSeries(tsScope, curveWindow) : null;
      if (cached) {
        applyWindowTokenSeries(cached, curveWindow);
      } else {
        pendingWindow = curveWindow;
        render();
        triggerRefresh(curveWindow, { fresh: false });
      }
    } else if (tsScope.scopeKey) {
      scheduleTokenSeriesPrefetch(tsScope, { exclude: curveWindow });
    }
  }

  return root;
}

export { HOME_WIDGET_REGISTRY };
