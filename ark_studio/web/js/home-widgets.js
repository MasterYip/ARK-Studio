// Home & MyBoard live runtime command widgets (T-0237 / T-0239 / T-0240 / D-0099 / T-0275).
// Renders pluggable, multi-variant widgets backed by HOME_WIDGET_REGISTRY:
//   - Action / Health widget: action-strip | health-grid
//   - Agent Activity widget:  list | token-curve | timeline
//   - GPU Queue widget:       queue-list | gpu-curve | gpu-slots
//   - Devices widget:         device-list | device-grid
// Includes true-pixel 1:1 SVG token curves (ResizeObserver, gridlines, Y-units, X-time ticks),
// selectable curve time ranges (1h/6h/24h/7d/30d), native right-click context menus, and device rename.
import { h, clear, relativeTime, copyText } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { openContextMenu } from "./context-menu.js";
import {
  CURVE_WINDOW_KEY,
  CURVE_WINDOWS,
  HOME_WIDGET_REGISTRY,
  buildCurvePath,
  buildSwimlaneCells,
  curveBucketIndexFromX,
  curveXAxisTicks,
  curveYAxisTicks,
  defaultMobileDeckTab,
  filterDevicesList,
  filterGpuServers,
  fmtTokens,
  formatBucketTimeRange,
  groupTokenSeries,
  healthMeta,
  loadCurveGridVisible,
  loadCurveSmooth,
  loadCurveWindow,
  loadDeckState,
  loadDeviceAliases,
  loadDevicesHideOffline,
  loadGpuServerFilter,
  loadRhythmOpen,
  loadWidgetVariants,
  mobileDeckSummary,
  normalizeCurveWindow,
  normalizePulse,
  normalizeTokenCurveGroup,
  resolveDeviceLabel,
  saveCurveGridVisible,
  saveCurveSmooth,
  saveCurveWindow,
  saveDeckState,
  saveDeviceAliases,
  saveDevicesHideOffline,
  saveGpuServerFilter,
  saveWidgetVariant,
  selectCurveHighlightPoints,
  sessionSeriesColor,
  setDeviceAlias,
  widgetDef,
} from "./home-widgets-model.js";

const SVG_NS = "http://www.w3.org/2000/svg";
export const PULSE_WINDOW_CHANGED = "ark:pulse-window-changed";
export const CURVE_SMOOTH_CHANGED = "ark:curve-smooth-changed";
export const DEVICE_ALIASES_CHANGED = "ark:device-aliases-changed";

function svgEl(tag, attrs = {}, ...children) {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v != null) el.setAttribute(k, String(v));
  }
  for (const child of children.flat()) {
    if (child != null) el.appendChild(child);
  }
  return el;
}

function fmtCount(n) {
  return Number(n || 0).toLocaleString(getLang() === "zh" ? "zh-CN" : "en-US");
}

export function getCurveWindow() {
  const storage = typeof localStorage !== "undefined" ? localStorage : null;
  return loadCurveWindow(storage);
}

export function setCurveWindow(win) {
  const storage = typeof localStorage !== "undefined" ? localStorage : null;
  return saveCurveWindow(storage, win);
}

function storageKey(ctx, projectId, compact) {
  const user = ctx?.S?.session?.user || "local";
  const scope = compact ? `myboard:${projectId || "all"}` : (projectId || ctx?.S?.project?.id || "default");
  return `ark.homeWidgets:${user}:${scope}`;
}

function rhythmKey(ctx, projectId) {
  const user = ctx?.S?.session?.user || "local";
  return `ark.homeRhythmOpen:${user}:${projectId || ctx?.S?.project?.id || "default"}`;
}

function deckStorageKey(ctx, projectId, compact) {
  const user = ctx?.S?.session?.user || "local";
  const scope = compact ? `myboard:${projectId || "all"}` : (projectId || ctx?.S?.project?.id || "default");
  return `ark.homeDeckState:${user}:${scope}`;
}

function detectMobileDeck(explicit) {
  if (explicit != null) return Boolean(explicit);
  return Boolean(typeof window !== "undefined" && window.matchMedia?.("(max-width: 760px)")?.matches);
}

function detectTouchCurve(explicitMobile) {
  if (explicitMobile != null) return Boolean(explicitMobile);
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return Boolean(
    window.matchMedia("(max-width: 760px)")?.matches
    || window.matchMedia("(pointer: coarse)")?.matches
    || window.matchMedia("(hover: none)")?.matches
  );
}

async function notifyToast(ctx, message, kind = "ok") {
  if (!message) return;
  if (typeof ctx?.toast === "function") {
    ctx.toast(message, kind);
    return;
  }
  if (typeof document === "undefined" || !document.getElementById?.("toast-root")) return;
  try {
    const mod = await import("./components.js");
    mod?.toast?.(message, kind);
  } catch { /* headless / test shim */ }
}

async function copyWithToast(ctx, text, toastMsg) {
  if (!text) return;
  try {
    await copyText(text);
    notifyToast(ctx, toastMsg || t("home.widget.toast.copied"), "ok");
  } catch {
    notifyToast(ctx, t("home.widget.toast.copy_failed"), "err");
  }
}

async function serverJSON(path, { method = "GET", body = null } = {}) {
  if (typeof fetch !== "function") return null;
  const base = (typeof document !== "undefined" && document.baseURI) ? document.baseURI : "http://127.0.0.1/";
  const url = new URL(path.replace(/^\//, ""), new URL("./", base)).toString();
  const headers = { Accept: "application/json" };
  try {
    const token = localStorage.getItem("ark.mobile.token") || "";
    if (token) headers["X-ARK-Mobile-Token"] = token;
  } catch { /* ignore */ }
  try {
    const tabProj = sessionStorage.getItem("ark.tabProject") || "";
    if (tabProj) headers["X-ARK-Project"] = tabProj;
  } catch { /* ignore */ }
  if (body != null) headers["Content-Type"] = "application/json";
  const res = await fetch(url, {
    method,
    credentials: "same-origin",
    headers,
    body: body != null ? JSON.stringify(body) : undefined,
  });
  if (!res.ok) throw new Error(`HTTP ${res.status}`);
  return res.json();
}

async function persistDeviceAliasServer(deviceId, alias) {
  try {
    const reply = await serverJSON("/api/me/device-aliases", {
      method: "POST",
      body: { device_id: deviceId, alias: alias || "" },
    });
    return reply?.aliases && typeof reply.aliases === "object" ? reply.aliases : null;
  } catch {
    return null;
  }
}

async function showDeviceRenameModal(ctx, { device, currentLabel, defaultLabel, hasAlias, onSave, onRestore }) {
  const input = h("input", {
    class: "input",
    type: "text",
    maxlength: 80,
    value: currentLabel || "",
    placeholder: defaultLabel || device.id,
    "aria-label": t("home.widget.device.rename_label"),
  });
  const body = h("div", { class: "stack" },
    h("p", { class: "settings-lead" }, t("home.widget.device.rename_lead", { id: device.id, def: defaultLabel })),
    input);
  const actions = [
    hasAlias ? {
      label: t("home.widget.menu.restore_device_name"),
      ghost: true,
      onClick: async () => { await onRestore?.(); return true; },
    } : null,
    { spacer: true },
    { label: t("action.cancel"), ghost: true },
    {
      label: t("action.save"),
      primary: true,
      onClick: async () => {
        const next = input.value.trim();
        if (!next) { input.focus(); return false; }
        await onSave?.(next);
        return true;
      },
    },
  ].filter(Boolean);
  if (typeof document !== "undefined" && document.getElementById?.("overlay-root")) {
    try {
      const mod = await import("./components.js");
      if (typeof mod?.openModal === "function") {
        mod.openModal({
          title: t("home.widget.device.rename_title"),
          body,
          enterConfirm: true,
          actions,
        });
        if (typeof requestAnimationFrame === "function") {
          requestAnimationFrame(() => { input.focus(); input.select?.(); });
        }
        return;
      }
    } catch { /* fallback below */ }
  }
  if (typeof window !== "undefined" && typeof window.prompt === "function") {
    const next = window.prompt(t("home.widget.device.rename_title"), currentLabel || "");
    if (next != null && next.trim()) await onSave?.(next.trim());
  }
}

function openDeckMenu(event, items, menuClass = "hw-ctx-menu") {
  event.preventDefault();
  event.stopPropagation();
  const x = Number(event.clientX) || 0;
  const y = Number(event.clientY) || 0;
  return openContextMenu({
    x,
    y,
    items,
    className: menuClass,
    returnFocus: event.currentTarget || null,
  });
}

function openCurveWindowMenu(event, { curveWindow, onSelectWindow }) {
  event.preventDefault();
  event.stopPropagation();
  const btn = event.currentTarget;
  const rect = btn?.getBoundingClientRect?.();
  const x = rect && (rect.left || rect.width) ? Math.round(rect.left) : (Number(event.clientX) || 0);
  const y = rect && (rect.bottom || rect.height) ? Math.round(rect.bottom + 4) : (Number(event.clientY) || 0);
  return openContextMenu({
    x,
    y,
    items: [
      { heading: t("home.widget.menu.curve_window") },
      ...CURVE_WINDOWS.map((win) => ({
        id: `curve-window:${win}`,
        label: t(`home.widget.curve_window.${win}`),
        checked: curveWindow === win,
        onClick: () => onSelectWindow?.(win),
      })),
    ],
    className: "hw-ctx-menu",
    returnFocus: btn || null,
  });
}

function renderDeckMoreButton(totalCount, limit, onViewAll) {
  if (!onViewAll || totalCount <= 0) return null;
  const label = totalCount > limit
    ? t("home.widget.deck.view_all_n", { n: fmtCount(totalCount) })
    : t("home.widget.deck.view_all");
  return h("button", {
    class: "hw-deck-more",
    type: "button",
    onclick: (e) => { e?.stopPropagation?.(); onViewAll(); },
  }, h("span", null, label), icon("chevronRight", "sm"));
}

function variantSwitcher(widgetId, activeVariant, onChange) {
  const def = widgetDef(widgetId);
  if (!def || def.variants.length < 2) return null;
  return h("div", { class: "hw-variants", role: "group", "aria-label": t(def.labelKey) },
    def.variants.map((v) => {
      const fullLabel = t(v.labelKey);
      const shortLabel = t(v.shortLabelKey || v.labelKey);
      return h("button", {
        class: `hw-var-btn ${v.id === activeVariant ? "is-active" : ""}`.trim(),
        type: "button",
        title: fullLabel,
        "aria-label": fullLabel,
        "aria-pressed": String(v.id === activeVariant),
        dataset: { widget: widgetId, variant: v.id },
        onclick: (e) => { e.stopPropagation(); if (v.id !== activeVariant) onChange(v.id); },
      },
        v.icon ? h("span", { class: "hw-var-ic", "aria-hidden": "true" }, icon(v.icon, "sm")) : null,
        h("span", { class: "hw-var-full" }, fullLabel),
        h("span", { class: "hw-var-short", "aria-hidden": "true" }, shortLabel));
    }));
}

function statusDotClass(state, stalled = false) {
  if (stalled) return "warn";
  switch (String(state || "").toLowerCase()) {
    case "running":
    case "working":
    case "active":
      return "ok";
    case "waiting":
    case "queued":
      return "warn";
    case "error":
    case "errored":
    case "failed":
      return "bad";
    default:
      return "idle";
  }
}

function agentStateLabel(item) {
  if (item.stalled) return t("home.widget.state.stalled");
  switch (String(item.state || "").toLowerCase()) {
    case "running": return t("home.widget.state.running");
    case "waiting": return t("home.widget.state.waiting");
    case "error": return t("home.widget.state.error");
    case "done": return t("home.widget.state.done");
    default: return t("home.widget.state.idle");
  }
}

function gpuJobStateLabel(status) {
  switch (String(status || "").toLowerCase()) {
    case "running": return t("home.widget.state.running");
    case "starting": return t("home.widget.state.starting");
    case "queued":
    case "pending": return t("home.widget.state.queued");
    case "failed":
    case "error":
    case "errored": return t("home.widget.state.failed");
    default: return status || t("home.widget.state.idle");
  }
}

function deviceKindLabel(kind) {
  switch (String(kind || "").toLowerCase()) {
    case "worker": return t("home.widget.device.kind.worker");
    case "gpu-server": return t("home.widget.device.kind.gpu");
    case "ark": return t("home.widget.device.kind.ark");
    case "phone": return t("home.widget.device.kind.phone");
    case "compute": return t("home.widget.device.kind.compute");
    default: return t("home.widget.device.kind.host");
  }
}

function deviceStateLabel(state) {
  switch (String(state || "").toLowerCase()) {
    case "online": return t("home.widget.device.state.online");
    case "stale": return t("home.widget.device.state.stale");
    case "offline": return t("home.widget.device.state.offline");
    default: return t("home.widget.device.state.unknown");
  }
}

function deviceStateTone(state) {
  switch (String(state || "").toLowerCase()) {
    case "online": return "ok";
    case "stale": return "warn";
    case "offline": return "bad";
    default: return "idle";
  }
}

function gpuLoadBarColor(pct) {
  const n = Number(pct) || 0;
  if (n >= 85) return "danger";
  if (n >= 55) return "warn";
  return "ok";
}

function fmtGpuMemGb(usedMb, totalMb) {
  if (!totalMb) return "";
  return `${(usedMb / 1024).toFixed(1)}/${(totalMb / 1024).toFixed(0)}G`;
}

// --------------------------------------------------------- Layer 1: Action
function renderActionWidget(pulse, variant, { ov, stats, compact, onOpenReview, onOpenMap, onSwitchVariant }) {
  const nb = pulse.needs_breakdown;
  const hm = healthMeta(pulse.health);
  const needsSummary = nb.total > 0
    ? (nb.unread !== nb.total
      ? t("home.widget.needs_unread_total", { u: fmtCount(nb.unread), t: fmtCount(nb.total) })
      : t("home.widget.needs_total", { n: fmtCount(nb.total) }))
    : t("home.widget.needs_clear");
  const head = h("div", { class: "hw-head hw-head-action" },
    h("div", { class: "hw-title-row" },
      h("span", { class: `hw-health-badge tone-${hm.tone}`, dataset: { health: hm.id } },
        h("span", { class: `hw-dot ${hm.tone}` }),
        t(hm.labelKey)),
      h("span", { class: "hw-sub muted" }, needsSummary)),
    !compact && ov?.kpis ? variantSwitcher("action", variant, onSwitchVariant) : null);

  if (!compact && variant === "health-grid" && ov?.kpis) {
    const k = ov.kpis || {};
    const tiles = [
      { key: "active", ic: "play", val: k.active?.now ?? 0, delta: k.active?.delta, tone: "", onclick: () => onOpenMap?.({ statuses: ["active"] }) },
      { key: "review", ic: "check", val: k.review?.now ?? (nb.approval + nb.acceptance), delta: k.review?.delta, tone: (nb.approval + nb.acceptance) ? "info" : "", onclick: () => onOpenReview?.("acceptance") },
      { key: "blocked", ic: "alert", val: k.blocked?.now ?? nb.blocked, delta: k.blocked?.delta, tone: (k.blocked?.now ?? nb.blocked) ? "warn" : "", onclick: () => onOpenMap?.({ statuses: ["blocked"] }) },
      { key: "overdue", ic: "clock", val: k.overdue?.now ?? nb.overdue, delta: k.overdue?.delta, tone: (k.overdue?.now ?? nb.overdue) ? "bad" : "", onclick: () => onOpenMap?.({ timeMode: "overdue" }) },
      { key: "open", ic: "tasks", val: k.open?.now ?? 0, tone: "", onclick: () => onOpenMap?.({ statuses: ["inbox", "open", "active", "review", "blocked"] }) },
      { key: "nodes", ic: "node", val: stats?.total ?? 0, tone: "", onclick: () => onOpenMap?.(null) },
    ];
    return h("div", { class: "hw-card hw-action-card", dataset: { widget: "action", variant } },
      head,
      h("div", { class: "hw-health-grid" }, tiles.map((tile) => h("button", {
        class: `hw-mini-tile ${tile.tone}`.trim(),
        type: "button",
        dataset: { kpi: tile.key, count: String(tile.val) },
        onclick: tile.onclick,
      },
        h("span", { class: "hw-mini-k" }, icon(tile.ic, "sm"), t(`home.kpi.${tile.key}`)),
        h("span", { class: "hw-mini-v" }, fmtCount(tile.val),
          tile.delta != null && tile.delta !== 0
            ? h("small", { class: "hw-mini-d" }, `${tile.delta > 0 ? "+" : "−"}${Math.abs(tile.delta)}`)
            : null)))));
  }

  const pills = [
    { key: "approval", ic: "route", unread: nb.approval_unread, total: nb.approval, tone: nb.approval_unread ? "info" : "", onclick: () => onOpenReview?.("approval") },
    { key: "acceptance", ic: "check", unread: nb.acceptance_unread, total: nb.acceptance, tone: nb.acceptance_unread ? "info" : "", onclick: () => onOpenReview?.("acceptance") },
    { key: "decision", ic: "target", unread: nb.decision_unread, total: nb.decision, tone: nb.decision_unread ? "warn" : "", onclick: () => onOpenReview?.("decision") },
    { key: "replies", ic: "message", unread: nb.replies_unread, total: nb.replies_total, tone: nb.replies_unread ? "info" : "", onclick: () => onOpenReview?.("replies") },
    { key: "agent", ic: "cpu", unread: nb.agent_unread, total: nb.agent, tone: nb.agent_unread ? "warn" : "", onclick: () => onOpenReview?.("session") },
    { key: "assigned", ic: "user", unread: nb.assigned_unread, total: nb.assigned, tone: nb.assigned_unread ? "info" : "", onclick: () => onOpenReview?.("assigned") },
  ];
  const pillCountEl = (p) => {
    const u = Number(p.unread) || 0;
    const tot = Number(p.total) || 0;
    if (tot === 0 && u === 0) return h("b", { class: "hw-pill-num" }, "0");
    if (u === tot) return h("b", { class: "hw-pill-num" }, fmtCount(tot));
    return h("span", { class: "hw-pill-ratio", title: t("home.widget.unread_of_total", { u: fmtCount(u), t: fmtCount(tot) }) },
      h("b", { class: "hw-pill-num" }, fmtCount(u)),
      h("span", { class: "hw-pill-sep" }, "/"),
      h("span", { class: "hw-pill-tot" }, fmtCount(tot)));
  };
  return h("div", { class: "hw-card hw-action-card", dataset: { widget: "action", variant: "action-strip" } },
    head,
    h("div", { class: "hw-action-strip" }, pills.map((p) => {
      const hasAny = (Number(p.total) || 0) > 0 || (Number(p.unread) || 0) > 0;
      const hasUnread = (Number(p.unread) || 0) > 0;
      return h("button", {
        class: `hw-action-pill ${p.tone} ${hasUnread ? "has-unread has-count" : (hasAny ? "has-count" : "is-zero")}`.trim(),
        type: "button",
        dataset: { actionKind: p.key, unread: String(p.unread || 0), count: String(p.total || 0) },
        onclick: p.onclick,
      },
        icon(p.ic, "sm"),
        h("span", { class: "hw-pill-label" }, t(`home.widget.pill.${p.key}`)),
        pillCountEl(p));
    })));
}

// --------------------------------------------------------- Context Menu Builders
function buildAgentBoardMenuItems({
  variant,
  curveWindow,
  curveGroup,
  allowProject,
  showGrid,
  smoothCurve = true,
  onSelectWindow,
  onSwitchCurveGroup,
  onSwitchVariant,
  onToggleGrid,
  onToggleSmooth,
  onRefresh,
}) {
  const groupModes = allowProject ? ["all", "provider", "model", "project"] : ["all", "provider", "model"];
  const def = widgetDef("agents");
  return [
    { heading: t("home.widget.menu.curve_window") },
    ...CURVE_WINDOWS.map((win) => ({
      id: `curve-window:${win}`,
      label: t(`home.widget.curve_window.${win}`),
      checked: curveWindow === win,
      onClick: () => onSelectWindow?.(win),
    })),
    { separator: true },
    { heading: t("home.widget.menu.curve_group") },
    ...groupModes.map((g) => ({
      id: `curve-group:${g}`,
      label: t(`home.widget.curve_group.${g}`),
      checked: curveGroup === g,
      onClick: () => {
        if (variant !== "token-curve") onSwitchVariant?.("token-curve");
        onSwitchCurveGroup?.(g);
      },
    })),
    { separator: true },
    { heading: t("home.widget.menu.view_mode") },
    ...(def?.variants || []).map((v) => ({
      id: `agent-variant:${v.id}`,
      label: t(v.labelKey),
      checked: variant === v.id,
      onClick: () => onSwitchVariant?.(v.id),
    })),
    { separator: true },
    {
      id: "curve-grid-toggle",
      label: t("home.widget.menu.show_grid"),
      checked: Boolean(showGrid),
      onClick: () => onToggleGrid?.(!showGrid),
    },
    {
      id: "curve-smooth-toggle",
      label: t("home.widget.menu.smooth_curve"),
      checked: Boolean(smoothCurve),
      onClick: () => onToggleSmooth?.(!smoothCurve),
    },
    {
      id: "agents-refresh",
      label: t("home.widget.menu.refresh"),
      icon: "refresh",
      onClick: () => onRefresh?.(),
    },
  ];
}

function buildAgentItemMenuItems(ctx, item, boardMenuItems, { onOpenSession }) {
  return [
    {
      id: "agent-open-session",
      label: t("home.widget.menu.open_session"),
      icon: "external",
      onClick: () => onOpenSession?.(item.id, item),
    },
    {
      id: "agent-copy-id",
      label: t("home.widget.menu.copy_session_id"),
      icon: "copy",
      hint: item.id,
      onClick: () => copyWithToast(ctx, item.id, t("home.widget.toast.copied_session_id")),
    },
    { separator: true },
    ...boardMenuItems,
  ];
}

function buildGpuBoardMenuItems({ variant, gpuFilter, onSwitchVariant, onSelectGpuFilter, onOpenGpu, onRefresh }) {
  const def = widgetDef("gpu");
  return [
    { heading: t("home.widget.menu.view_mode") },
    ...(def?.variants || []).map((v) => ({
      id: `gpu-variant:${v.id}`,
      label: t(v.labelKey),
      checked: variant === v.id,
      onClick: () => onSwitchVariant?.(v.id),
    })),
    { separator: true },
    { heading: t("home.widget.menu.gpu_filter") },
    {
      id: "gpu-filter:all",
      label: t("home.widget.menu.gpu_filter_all"),
      checked: gpuFilter === "all",
      onClick: () => onSelectGpuFilter?.("all"),
    },
    {
      id: "gpu-filter:free",
      label: t("home.widget.menu.gpu_filter_free"),
      checked: gpuFilter === "free",
      onClick: () => onSelectGpuFilter?.("free"),
    },
    {
      id: "gpu-filter:running",
      label: t("home.widget.menu.gpu_filter_running"),
      checked: gpuFilter === "running",
      onClick: () => onSelectGpuFilter?.("running"),
    },
    { separator: true },
    onOpenGpu ? {
      id: "gpu-open-page",
      label: t("home.widget.menu.open_gpu_page"),
      icon: "cpu",
      onClick: () => onOpenGpu?.(),
    } : null,
    {
      id: "gpu-refresh",
      label: t("home.widget.menu.refresh"),
      icon: "refresh",
      onClick: () => onRefresh?.(),
    },
  ].filter(Boolean);
}

function buildGpuServerMenuItems(ctx, srv, boardMenuItems, { onOpenGpu }) {
  const srvName = srv.name || srv.id || "GPU";
  const slots = srv.slots || [];
  const total = srv.total_gpus || slots.length;
  const freeN = srv.free_gpus ?? slots.filter((s) => s.free).length;
  const statusSummary = `${srvName}: ${freeN}/${total} free (util ${srv.avg_util_pct || 0}%, mem ${srv.avg_mem_pct || 0}%)`;
  return [
    {
      id: "gpu-copy-server",
      label: t("home.widget.menu.copy_server_name"),
      icon: "copy",
      hint: srvName,
      onClick: () => copyWithToast(ctx, srvName, t("home.widget.toast.copied_server_name")),
    },
    {
      id: "gpu-copy-status",
      label: t("home.widget.menu.copy_gpu_status"),
      icon: "copy",
      onClick: () => copyWithToast(ctx, statusSummary, t("home.widget.toast.copied_gpu_status")),
    },
    onOpenGpu ? {
      id: "gpu-item-open-page",
      label: t("home.widget.menu.open_gpu_page"),
      icon: "cpu",
      onClick: () => onOpenGpu?.(),
    } : null,
    { separator: true },
    ...boardMenuItems,
  ].filter(Boolean);
}

function buildDevicesBoardMenuItems({ variant, hideOffline, onSwitchVariant, onToggleHideOffline, onOpenDeviceSettings, onRefresh }) {
  const def = widgetDef("devices");
  return [
    { heading: t("home.widget.menu.view_mode") },
    ...(def?.variants || []).map((v) => ({
      id: `devices-variant:${v.id}`,
      label: t(v.labelKey),
      checked: variant === v.id,
      onClick: () => onSwitchVariant?.(v.id),
    })),
    { separator: true },
    {
      id: "devices-hide-offline",
      label: t("home.widget.menu.hide_offline_devices"),
      checked: Boolean(hideOffline),
      onClick: () => onToggleHideOffline?.(!hideOffline),
    },
    { separator: true },
    onOpenDeviceSettings ? {
      id: "devices-open-settings",
      label: t("home.widget.menu.open_device_settings"),
      icon: "globe",
      onClick: () => onOpenDeviceSettings?.(),
    } : null,
    {
      id: "devices-refresh",
      label: t("home.widget.menu.refresh"),
      icon: "refresh",
      onClick: () => onRefresh?.(),
    },
  ].filter(Boolean);
}

function buildDeviceItemMenuItems(ctx, device, resolved, boardMenuItems, { onRenameDevice, onRestoreDevice, onOpenDeviceSettings }) {
  const copyVal = resolved.label && device.id && resolved.label !== device.id
    ? `${resolved.label} (${device.id})`
    : (resolved.label || device.id);
  return [
    {
      id: "device-rename",
      label: t("home.widget.menu.rename_device"),
      icon: "edit",
      onClick: () => onRenameDevice?.(device, resolved),
    },
    resolved.hasAlias ? {
      id: "device-restore-name",
      label: t("home.widget.menu.restore_device_name"),
      icon: "refresh",
      hint: resolved.defaultLabel,
      onClick: () => onRestoreDevice?.(device, resolved),
    } : null,
    {
      id: "device-copy-info",
      label: t("home.widget.menu.copy_device_info"),
      icon: "copy",
      onClick: () => copyWithToast(ctx, copyVal, t("home.widget.toast.copied_device_info")),
    },
    onOpenDeviceSettings ? {
      id: "device-open-settings",
      label: t("home.widget.menu.open_device_settings"),
      icon: "globe",
      onClick: () => onOpenDeviceSettings?.(),
    } : null,
    { separator: true },
    ...boardMenuItems,
  ].filter(Boolean);
}

// --------------------------------------------------------- Layer 2A: Agents
function renderAgentList(pulse, {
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
function buildAxisGridElements({ w, hgt, pad, yScale, xTicks, showGrid }) {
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
function createTruePixelSvgBox({ defaultW = 320, defaultH = 136, isSub = false, renderIntoSvg }) {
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

function makeCurveWindowPill({ activeWindow, windowLoading = false, onSelectWindow = null }) {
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
function attachCurveHover({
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
      h("b", { class: "hw-tip-total" }, `${fmtTokens(bucketTotal)} tok`)));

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

function buildCurveCanvas({
  ctx,
  series,
  totals,
  bucketsMeta = [],
  bucketMin = null,
  compact = false,
  defaultW = 320,
  defaultH = 136,
  isSub = false,
  windowLabel = "1h",
  showGrid = true,
  smoothCurve = true,
  touchCurve,
  onOpenSession,
  showTotalRef = true,
  agentBoardMenuItems = null,
}) {
  const seriesVals = series.flatMap((s) => s.buckets || []);
  const rawPeak = Math.max(0, ...(showTotalRef && series.length > 1 ? totals : []), ...seriesVals);
  const yScale = curveYAxisTicks(rawPeak, { tight: true });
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
    hostEl.classList.toggle("is-hovering", Boolean(hoveredId));
    for (const [sid, els] of seriesEls.entries()) {
      const on = sid === hoveredId;
      for (const el of els) el.classList?.toggle?.("is-active", on);
      const chipEl = chipEls.get(sid);
      if (chipEl) {
        chipEl.classList?.toggle?.("is-active", on);
        if (touchCurve) chipEl.setAttribute("aria-pressed", String(on));
      }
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
        smooth: Boolean(smoothCurve),
      };
      const xTicks = curveXAxisTicks(windowLabel, {
        nowLabel: t("home.widget.curve.now"),
        compact: Boolean(compact || isSub || w < 360),
      });
      for (const el of buildAxisGridElements({ w, hgt, pad, yScale, xTicks, showGrid })) {
        targetSvg.appendChild(el);
      }
      if (showTotalRef && series.length > 1) {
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
        const color = sessionSeriesColor(s.color_index ?? idx);
        const style = `--series-color:${color}`;
        const curve = buildCurvePath(s.buckets || [], pathOpts);
        if (curve.points.length > bucketCount) bucketCount = curve.points.length;
        if (curve.plot) plot = curve.plot;
        const els = [];
        if (series.length === 1 && curve.area) {
          const areaEl = svgEl("path", { class: "hw-curve-area is-session", d: curve.area, style, "data-session-id": s.id });
          targetSvg.appendChild(areaEl);
          els.push(areaEl);
        }
        if (curve.line) {
          const lineEl = svgEl("path", { class: "hw-curve-line is-session", d: curve.line, style, "data-session-id": s.id });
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
            "data-session-id": s.id,
          });
          targetSvg.appendChild(dotEl);
          els.push(dotEl);
        }
        seriesEls.set(s.id, els);
        seriesCurves.push({ id: s.id, title: s.title || s.id, color, style, points: curve.points });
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
          "data-session-id": sc.id,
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

  const legend = h("div", { class: "hw-chart-legend" }, series.map((s, idx) => {
    const color = sessionSeriesColor(s.color_index ?? idx);
    const chipProps = {
      class: "hw-legend-chip",
      type: "button",
      dataset: { sessionId: s.id, colorIndex: String(s.color_index ?? idx) },
      style: { "--series-color": color },
      title: `${s.project_name ? `[${s.project_name}] ` : ""}${s.title || s.id} · ${fmtTokens(s.tokens_1h)}`,
      onclick: (e) => {
        e?.stopPropagation?.();
        if (touchCurve && pinnedId !== s.id) {
          pinnedId = s.id;
          setHovered(s.id);
          return;
        }
        onOpenSession?.(s.id, s);
      },
      oncontextmenu: agentBoardMenuItems
        ? (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, s, agentBoardMenuItems(), { onOpenSession }))
        : undefined,
    };
    if (touchCurve) {
      chipProps["aria-pressed"] = "false";
    } else {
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
      h("span", { class: "hw-legend-title" }, s.title || s.id),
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

function renderTokenCurve(pulse, {
  ctx,
  compact,
  touchCurve = false,
  curveGroup = "all",
  curveWindow = "1h",
  windowLoading = false,
  showGrid = true,
  smoothCurve = true,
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
  const allSeries = (pulse.token_series.sessions || []).map((s) => {
    const m = metaById.get(s.id);
    return m ? {
      ...s,
      provider: s.provider || m.provider || m.platform || "",
      platform: s.platform || m.platform || "",
      model: s.model || m.model || "",
      project_id: s.project_id || m.project_id || "",
      project_name: s.project_name || m.project_name || "",
    } : s;
  });
  const runningN = allSeries.filter((s) => String(s.state || "").toLowerCase() === "running").length;
  const maxSeries = Math.max(compact ? 4 : 6, Math.min(12, runningN));
  const series = allSeries.slice(0, maxSeries);
  const tokensWinLabel = t("home.widget.tokens_window", { w: activeWindow });
  const makeWindowPill = () => makeCurveWindowPill({ activeWindow, windowLoading, onSelectWindow });

  if (series.length > 0) {
    const distinctProjects = new Set(series.map((s) => s.project_id || s.project_name).filter(Boolean));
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
      h("span", { class: "hw-chart-stat-unit" }, " tokens"),
      makeWindowPill());
    const eventsStatEl = h("span", { class: "hw-chart-stat hw-chart-stat-events muted" }, t("home.widget.events_n", { n: fmtCount(sumEvents) }));

    if (activeGroup !== "all") {
      const groups = groupTokenSeries(series, activeGroup, {
        fallbackLabel: t("home.widget.curve_group.other"),
        bucketLen: Math.max(buckets.length, 12),
      });
      const stack = h("div", { class: "hw-curve-stack", dataset: { curveGroup: activeGroup } },
        groups.map((grp) => {
          const built = buildCurveCanvas({
            ctx,
            series: grp.sessions,
            totals: grp.totals,
            bucketsMeta: buckets,
            bucketMin,
            compact,
            defaultW: 320,
            defaultH: subH,
            isSub: true,
            windowLabel: activeWindow,
            showGrid,
            smoothCurve,
            touchCurve,
            onOpenSession,
            showTotalRef: grp.sessions.length > 1,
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
        dataset: { curveGroup: activeGroup, curveWindow: activeWindow, showGrid: showGrid ? "1" : "0", curveSmooth: smoothCurve ? "1" : "0" },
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
      totals,
      bucketsMeta: buckets,
      bucketMin,
      compact,
      defaultW: 320,
      defaultH: singleH,
      isSub: false,
      windowLabel: activeWindow,
      showGrid,
      smoothCurve,
      touchCurve,
      onOpenSession,
      showTotalRef: true,
      agentBoardMenuItems,
    });
    const wrap = h("div", {
      class: `hw-chart-wrap is-adaptive ${touchCurve ? "is-touch" : ""} ${windowLoading ? "is-loading" : ""}`.trim(),
      dataset: { curveGroup: "all", curveWindow: activeWindow, showGrid: showGrid ? "1" : "0", curveSmooth: smoothCurve ? "1" : "0" },
    },
      h("div", { class: "hw-chart-stats hw-curve-toolbar" },
        h("div", { class: "hw-curve-metrics" },
          tokenStatEl,
          eventsStatEl,
          h("span", { class: "hw-chart-stat hw-chart-stat-peak muted" }, `${t("home.widget.peak")} ${fmtTokens(built.peak)}`)),
        (groupSwitch || series.length > 1) ? h("div", { class: "hw-curve-controls" },
          groupSwitch,
          series.length > 1 ? h("span", { class: "hw-legend-total" },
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
        smooth: Boolean(smoothCurve),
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
    dataset: { curveWindow: activeWindow, showGrid: showGrid ? "1" : "0", curveSmooth: smoothCurve ? "1" : "0" },
  },
    h("div", { class: "hw-chart-stats" },
      h("span", { class: "hw-chart-stat" },
        h("b", null, fmtTokens(sumTokens)),
        h("span", { class: "hw-chart-stat-unit" }, " tokens"),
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

function renderAgentTimeline(pulse, {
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
  const rawSeries = (pulse.token_series?.sessions || []).map((s, idx) => {
    const m = metaById.get(s.id);
    return {
      ...s,
      project_id: s.project_id || m?.project_id || "",
      project_name: s.project_name || m?.project_name || "",
      state: s.state || m?.state || "idle",
      stalled: Boolean(s.stalled || m?.stalled),
      child_sessions: Number(s.child_sessions ?? m?.child_sessions) || 0,
      color_index: s.color_index ?? m?.color_index ?? idx,
    };
  });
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
    const viewAll = onOpenSessions || (series[0] ? () => onOpenSession?.(series[0].id, series[0]) : null);

    return h("div", {
      class: `hw-timeline is-segmented ${isNarrow ? "is-narrow" : ""} ${windowLoading ? "is-loading" : ""}`.trim(),
      dataset: { curveWindow: activeWindow },
    },
      h("div", { class: "hw-lane-toolbar" },
        h("span", { class: "hw-chart-stat" },
          h("b", null, fmtTokens(sumTokens)),
          h("span", { class: "hw-chart-stat-unit" }, " tokens"),
          winPill),
        h("span", { class: "hw-lane-peak muted" }, `${t("home.widget.peak")} ${fmtTokens(globalPeak)}`)),
      ...lanes.map(({ session: item, cells }, idx) => {
        const seriesColor = sessionSeriesColor(item.color_index ?? idx);
        const isRunning = String(item.state || "").toLowerCase() === "running";
        const cellSum = cells.reduce((a, c) => a + c.value, 0);
        const tok = Array.isArray(item.buckets) && item.buckets.length ? cellSum : (Number(item.tokens_1h) || 0);
        const fullTitle = `${item.project_name ? `[${item.project_name}] ` : ""}${item.title || item.id}`;
        return h("button", {
          class: "hw-lane hw-lane-segmented",
          type: "button",
          dataset: { sessionId: item.id, colorIndex: String(item.color_index ?? idx), state: item.state },
          style: { "--series-color": seriesColor },
          onclick: () => onOpenSession?.(item.id, item),
          oncontextmenu: (e) => openDeckMenu(e, buildAgentItemMenuItems(ctx, item, agentBoardMenuItems(), { onOpenSession })),
        },
          h("span", { class: "hw-lane-head" },
            h("span", { class: "hw-lane-label", title: fullTitle },
              h("span", { class: `hw-lane-dot ${isRunning ? "is-live" : ""}`.trim(), title: agentStateLabel(item) }),
              h("span", { class: "hw-lane-name" }, item.title || item.id),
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

function renderAgentsWidget(pulse, variant, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  touchCurve = false,
  curveGroup = "all",
  curveWindow = "1h",
  windowLoading = false,
  showGrid = true,
  smoothCurve = true,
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
  const agentBoardMenuItems = () => buildAgentBoardMenuItems({
    variant,
    curveWindow,
    curveGroup: normalizeTokenCurveGroup(curveGroup, allowProject),
    allowProject,
    showGrid,
    smoothCurve,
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

// --------------------------------------------------------- Layer 2B: GPU
function renderGpuQueueList(pulse, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  gpuFilter = "all",
  onSelectGpuFilter,
  onOpenGpu,
  onOpenUnit,
  gpuBoardMenuItems,
}) {
  const gp = pulse.gpu;
  const allItems = gp.items || [];
  let items = allItems;
  if (gpuFilter === "running") {
    items = allItems.filter((j) => {
      const st = String(j.status || "").toLowerCase();
      return st === "running" || st === "starting";
    });
  } else if (gpuFilter === "free") {
    const freeServerNames = new Set(
      filterGpuServers(gp.servers || [], "free").map((s) => String(s.name || s.id || "").toLowerCase())
    );
    if (freeServerNames.size > 0) {
      items = allItems.filter((j) => !j.server_name || freeServerNames.has(String(j.server_name).toLowerCase()));
    } else if ((gp.servers || []).length > 0) {
      items = [];
    }
  }

  if (!items.length) {
    if (gpuFilter !== "all" && allItems.length > 0) {
      return h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.gpu_filter_empty")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onSelectGpuFilter?.("all") }, t("home.widget.menu.gpu_filter_all")));
    }
    const msg = gp.configured ? t("home.widget.gpu_idle") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  const srvByName = new Map((gp.servers || []).map((s) => [String(s.name || s.id || "").toLowerCase(), s]));
  const limit = rowLimit || (compact ? 3 : 8);
  return h("div", { class: "hw-list" },
    ...items.slice(0, limit).map((job) => {
      const dotCls = statusDotClass(job.status);
      const primaryTitle = job.task_title || job.name || job.command_summary || job.id;
      const descParts = [];
      if (job.task_title && job.name && job.name.toLowerCase() !== job.task_title.toLowerCase()) {
        descParts.push(job.name);
      }
      if (job.command_summary && job.command_summary !== primaryTitle) {
        descParts.push(job.command_summary);
      }
      const placeParts = [];
      if (job.server_name) placeParts.push(job.server_name);
      else if (job.status === "queued" || job.status === "pending") placeParts.push(t("home.widget.gpu_waiting_slot"));
      if (job.gpu_indices?.length) placeParts.push(`GPU ${job.gpu_indices.join(",")}`);
      else if (job.gpus > 0) placeParts.push(`${job.gpus} GPU`);
      const metaText = [descParts[0], ...placeParts].filter(Boolean).join(" · ");
      const matchedSrv = job.server_name
        ? (srvByName.get(String(job.server_name).toLowerCase()) || { id: job.server_name, name: job.server_name, slots: [], free_gpus: 0, total_gpus: job.gpus || 0 })
        : null;
      return h("div", {
        class: `hw-row hw-gpu-row state-${dotCls}`,
        role: "button",
        tabindex: "0",
        dataset: { jobId: job.id, status: job.status, serverName: job.server_name || "" },
        title: [primaryTitle, job.command_summary, placeParts.join(" · ")].filter(Boolean).join("\n"),
        onclick: () => onOpenGpu?.(job),
        onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenGpu?.(job); } },
        oncontextmenu: matchedSrv
          ? (e) => openDeckMenu(e, buildGpuServerMenuItems(ctx, matchedSrv, gpuBoardMenuItems(), { onOpenGpu }))
          : undefined,
      },
        h("span", { class: `hw-dot ${dotCls}`, title: gpuJobStateLabel(job.status) }),
        h("div", { class: "hw-row-main" },
          h("div", { class: "hw-row-top" },
            h("span", { class: "hw-row-title", title: primaryTitle }, primaryTitle),
            job.project_name ? h("span", { class: "hw-proj-chip", title: job.project_name }, job.project_name) : null,
            job.task_ref ? h("button", {
              class: "hw-uid-chip", type: "button",
              title: job.task_title ? `${job.task_ref} · ${job.task_title}` : job.task_ref,
              onclick: (e) => { e.stopPropagation(); onOpenUnit?.(job.task_ref, job); },
            }, job.task_ref) : null),
          h("div", { class: "hw-row-meta muted" },
            h("span", { class: `hw-state-tag tone-${dotCls}` }, gpuJobStateLabel(job.status)),
            metaText ? h("span", null, ` · ${metaText}`) : null)),
        job.updated_at ? h("span", { class: "hw-row-time muted" }, relativeTime(job.updated_at)) : null);
    }),
    mobileDeck ? renderDeckMoreButton(items.length, limit, onOpenGpu) : null);
}

function selectGpuDisplayServers(gp, { activeFallback = false, gpuFilter = "all" } = {}) {
  const activeServerNames = new Set(
    (gp.items || [])
      .filter((j) => {
        const st = String(j.status || "").toLowerCase();
        return st === "running" || st === "starting";
      })
      .map((j) => String(j.server_name || j.server || "").toLowerCase())
      .filter(Boolean)
  );
  const rawServers = gp.servers || [];
  const servers = filterGpuServers(rawServers, gpuFilter, { activeServerNames });
  const filteredOut = gpuFilter !== "all" && rawServers.length > 0 && servers.length === 0;
  if (gpuFilter === "free") {
    const entries = servers.map((srv) => ({
      srv,
      slots: (srv.slots || []).length ? srv.slots : [],
      isOurs: Boolean(srv.occupied_by_us || (srv.ours_gpus || 0) > 0),
    })).filter((x) => x.slots.length > 0);
    return { entries, showingOurs: entries.some((x) => x.isOurs), filteredOut };
  }
  const ours = [];
  for (const srv of servers) {
    const oursSlots = (srv.slots || []).filter((s) => s.ours);
    if (oursSlots.length) ours.push({ srv, slots: oursSlots, isOurs: true });
  }
  if (ours.length) return { entries: ours, showingOurs: true, filteredOut };
  if (activeFallback) {
    const busy = [];
    for (const srv of servers) {
      const busySlots = (srv.slots || []).filter((s) => !s.free);
      if (busySlots.length) busy.push({ srv, slots: busySlots, isOurs: false });
    }
    if (busy.length) return { entries: busy, showingOurs: false, filteredOut };
  }
  const all = [];
  for (const srv of servers) {
    const slots = srv.slots || [];
    if (slots.length) all.push({ srv, slots, isOurs: false });
  }
  return { entries: all, showingOurs: false, filteredOut };
}

function gpuSlotTileClass(slot) {
  if (slot.ours) return "ours";
  if (slot.state === "busy") return "hot";
  return slot.free ? "free" : "busy";
}

function renderGpuLoadBars(pulse, { ctx, compact, gpuFilter = "all", onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems }) {
  const gp = pulse.gpu;
  const { entries, showingOurs, filteredOut } = selectGpuDisplayServers(gp, { activeFallback: true, gpuFilter });
  if (!entries.length) {
    if (filteredOut) {
      return h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.gpu_filter_empty")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onSelectGpuFilter?.("all") }, t("home.widget.menu.gpu_filter_all")));
    }
    const msg = gp.configured ? t("home.widget.gpu_no_probe") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  const flatSlots = entries.flatMap((x) => x.slots);
  const avgUtil = Math.round(flatSlots.reduce((s, x) => s + (x.util_pct || 0), 0) / flatSlots.length);
  const avgOwnUtil = Math.round(flatSlots.reduce((s, x) => s + (x.own_util_pct || 0), 0) / flatSlots.length);
  const avgMem = Math.round(flatSlots.reduce((s, x) => s + (x.mem_pct || 0), 0) / flatSlots.length);
  const avgOwnMem = Math.round(flatSlots.reduce((s, x) => s + (x.own_mem_pct || 0), 0) / flatSlots.length);

  const meter = (label, totalPct, ownPct) => h("div", { class: "hw-gpu-bar-row" },
    h("span", { class: "hw-gpu-bar-lbl" }, label),
    h("div", { class: "hw-gpu-bar-track" },
      h("i", { class: `hw-gpu-bar-total tone-${gpuLoadBarColor(totalPct)}`, style: { width: `${Math.max(0, Math.min(100, totalPct))}%` } }),
      ownPct > 0 ? h("i", { class: "hw-gpu-bar-ours", style: { width: `${Math.max(0, Math.min(100, ownPct))}%` } }) : null));

  return h("div", {
    class: "hw-gpu-bars-wrap",
    role: "button",
    tabindex: "0",
    "aria-label": t("home.widget.gpu_curve_aria"),
    onclick: () => onOpenGpu?.(),
    onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenGpu?.(); } },
  },
    h("div", { class: "hw-gpu-legend-bar" },
      h("span", { class: "hw-chart-stat" },
        `${t("home.widget.gpu_util")} `, h("b", null, `${avgUtil}%`),
        avgOwnUtil > 0 ? h("span", { class: "hw-ours-val" }, ` (${t("home.widget.gpu_ours")} ${avgOwnUtil}%)`) : null),
      h("span", { class: "hw-chart-stat muted" },
        `${t("home.widget.gpu_mem")} ${avgMem}%`,
        avgOwnMem > 0 ? h("span", { class: "hw-ours-val" }, ` (${avgOwnMem}%)`) : null),
      h("span", { class: "hw-gpu-swatches" },
        h("span", { class: "hw-swatch-item" }, h("i", { class: "hw-swatch total" }), t("home.widget.gpu_total")),
        showingOurs ? h("span", { class: "hw-swatch-item" }, h("i", { class: "hw-swatch ours" }), t("home.widget.gpu_ours")) : null)),
    h("div", { class: "hw-gpu-bar-servers" }, entries.slice(0, compact ? 2 : 6).map(({ srv, slots, isOurs }) => h("div", {
      class: `hw-gpu-bar-srv ${isOurs ? "is-ours" : ""}`.trim(),
      dataset: { serverName: srv.name || srv.id },
      oncontextmenu: (e) => openDeckMenu(e, buildGpuServerMenuItems(ctx, srv, gpuBoardMenuItems(), { onOpenGpu })),
    },
      h("div", { class: "hw-slot-srv-head" },
        h("span", { class: "hw-slot-srv-name" },
          srv.name || srv.id,
          isOurs ? h("span", { class: "hw-ours-badge" }, t("home.widget.gpu_ours_n", { n: slots.length })) : null),
        h("span", { class: "muted" }, isOurs
          ? t("home.widget.gpu_occupied_ratio", { n: slots.length, t: srv.total_gpus || slots.length })
          : t("home.widget.gpu_free_ratio", { f: srv.free_gpus ?? slots.filter((s) => s.free).length, t: srv.total_gpus || slots.length }))),
      h("div", { class: `hw-gpu-chip-grid ${slots.length === 1 ? "is-single" : ""}`.trim() }, slots.map((slot) => {
        const memTxt = fmtGpuMemGb(slot.mem_used_mb, slot.mem_total_mb) || `${slot.mem_pct}%`;
        const taskLabel = slot.tasks?.[0] || "";
        const tip = [
          `${srv.name || srv.id} · GPU ${slot.index}${slot.name ? ` · ${slot.name}` : ""}`,
          `UTIL ${slot.util_pct}%${slot.own_util_pct > 0 ? ` (${t("home.widget.gpu_ours")} ${slot.own_util_pct}%)` : ""}`,
          `MEM ${slot.mem_pct}% (${memTxt})${slot.own_mem_pct > 0 ? ` (${t("home.widget.gpu_ours")} ${slot.own_mem_pct}%)` : ""}`,
          taskLabel ? `${t("home.widget.gpu_ours")}: ${slot.tasks.join(", ")}` : "",
        ].filter(Boolean).join(" · ");
        return h("div", { class: `hw-gpu-mini-card ${slot.ours ? "is-ours" : ""}`.trim(), title: tip },
          h("div", { class: "hw-gpu-mini-head" },
            h("b", null, `G${slot.index}`),
            h("span", { class: "muted" }, `${slot.util_pct}% · ${memTxt}`)),
          meter(slot.util_estimated ? "U~" : "U", slot.util_pct, slot.own_util_pct),
          meter("M", slot.mem_pct, slot.own_mem_pct),
          taskLabel ? h("div", { class: "hw-gpu-mini-task", title: taskLabel }, taskLabel) : null);
      }))))));
}

function renderGpuSlots(pulse, { ctx, compact, gpuFilter = "all", onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems }) {
  const gp = pulse.gpu;
  const { entries, filteredOut } = selectGpuDisplayServers(gp, { activeFallback: false, gpuFilter });
  if (!entries.length) {
    if (filteredOut) {
      return h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.gpu_filter_empty")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onSelectGpuFilter?.("all") }, t("home.widget.menu.gpu_filter_all")));
    }
    const msg = gp.configured ? t("home.widget.gpu_no_probe") : t("home.widget.gpu_unconfigured");
    return h("div", { class: "hw-empty" },
      h("span", { class: "muted" }, msg),
      h("button", { class: "btn sm ghost", type: "button", onclick: () => onOpenGpu?.() }, t("home.widget.open_gpu")));
  }
  return h("div", { class: "hw-slot-servers" }, entries.slice(0, compact ? 2 : 6).map(({ srv, slots, isOurs }) => h("button", {
    class: `hw-slot-server ${isOurs ? "is-ours" : ""}`.trim(),
    type: "button",
    dataset: { serverName: srv.name || srv.id },
    onclick: () => onOpenGpu?.(),
    oncontextmenu: (e) => openDeckMenu(e, buildGpuServerMenuItems(ctx, srv, gpuBoardMenuItems(), { onOpenGpu })),
  },
    h("div", { class: "hw-slot-srv-head" },
      h("span", { class: "hw-slot-srv-name" },
        srv.name || srv.id,
        isOurs ? h("span", { class: "hw-ours-badge" }, t("home.widget.gpu_ours_n", { n: slots.length })) : null),
      h("span", { class: "muted" }, isOurs
        ? t("home.widget.gpu_occupied_ratio", { n: slots.length, t: srv.total_gpus || slots.length })
        : t("home.widget.gpu_free_ratio", { f: srv.free_gpus ?? slots.filter((s) => s.free).length, t: srv.total_gpus || slots.length }))),
    h("div", { class: "hw-slot-grid" }, slots.map((slot) => {
      const taskLabel = slot.tasks?.[0] || "";
      const ownInfo = slot.own_util_pct > 0 || slot.own_mem_pct > 0
        ? ` (${t("home.widget.gpu_ours")} ${slot.own_util_pct}%/${slot.own_mem_pct}%)`
        : "";
      return h("span", {
        class: `hw-slot-tile ${gpuSlotTileClass(slot)}`,
        title: `${srv.name || srv.id} · GPU ${slot.index}${slot.name ? ` · ${slot.name}` : ""} · ${slot.util_pct}% util · ${slot.mem_pct}% mem${ownInfo}${taskLabel ? ` · ${slot.tasks.join(", ")}` : ""}`, // i18n-ignore: technical GPU telemetry tooltip
      },
        `G${slot.index}`,
        h("small", { class: "hw-slot-pct" }, `${slot.util_pct}%`),
        taskLabel ? h("small", { class: "hw-slot-task" }, taskLabel) : null);
    })))));
}

function renderGpuWidget(pulse, variant, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  gpuFilter = "all",
  onSelectGpuFilter,
  onOpenGpu,
  onOpenUnit,
  onSwitchVariant,
  onRefresh,
}) {
  const gp = pulse.gpu;
  const gpuBoardMenuItems = () => buildGpuBoardMenuItems({
    variant,
    gpuFilter,
    onSwitchVariant,
    onSelectGpuFilter,
    onOpenGpu,
    onRefresh,
  });
  const badgeText = gp.ours_gpus > 0
    ? t("home.widget.gpu_sum_ours", { r: gp.running, q: gp.queued, n: gp.ours_gpus })
    : (gp.total_gpus != null && gp.total_gpus > 0 && gp.free_gpus != null)
      ? t("home.widget.gpu_sum_slots", { r: gp.running, q: gp.queued, f: gp.free_gpus, t: gp.total_gpus })
      : t("home.widget.gpu_sum", { r: gp.running, q: gp.queued });
  const body = variant === "gpu-curve"
    ? renderGpuLoadBars(pulse, { ctx, compact, gpuFilter, onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems })
    : variant === "gpu-slots"
      ? renderGpuSlots(pulse, { ctx, compact, gpuFilter, onSelectGpuFilter, onOpenGpu, gpuBoardMenuItems })
      : renderGpuQueueList(pulse, { ctx, compact, rowLimit, mobileDeck, gpuFilter, onSelectGpuFilter, onOpenGpu, onOpenUnit, gpuBoardMenuItems });

  return h("div", {
    class: "hw-card hw-gpu-card",
    dataset: { widget: "gpu", variant, gpuFilter },
    oncontextmenu: (e) => openDeckMenu(e, gpuBoardMenuItems()),
  },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("cpu", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.gpu")),
        h("span", { class: `hw-count-pill ${gp.failed ? "bad" : gp.running ? "ok" : ""}`.trim(), title: badgeText }, badgeText)),
      variantSwitcher("gpu", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

// --------------------------------------------------------- Layer 2C: Devices
function renderDevicesWidget(pulse, variant, {
  ctx,
  compact,
  rowLimit = null,
  mobileDeck = false,
  deviceAliases = {},
  hideOffline = false,
  onToggleHideOffline,
  onRenameDevice,
  onRestoreDevice,
  onOpenDevices,
  onOpenDeviceSettings,
  onSwitchVariant,
  onRefresh,
}) {
  const dev = pulse.devices || { online: 0, stale: 0, offline: 0, unknown: 0, workers: 0, total: 0, items: [] };
  const allItems = dev.items || [];
  const items = filterDevicesList(allItems, { hideOffline });
  const openSettings = onOpenDeviceSettings || onOpenDevices;
  const devicesBoardMenuItems = () => buildDevicesBoardMenuItems({
    variant,
    hideOffline,
    onSwitchVariant,
    onToggleHideOffline,
    onOpenDeviceSettings: openSettings,
    onRefresh,
  });
  const badgeText = dev.workers > 0
    ? t("home.widget.devices_sum_workers", { on: dev.online, tot: dev.total, w: dev.workers })
    : t("home.widget.devices_sum", { on: dev.online, tot: dev.total });

  let body;
  if (!items.length) {
    if (hideOffline && allItems.length > 0) {
      body = h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.devices_all_hidden")),
        h("button", { class: "btn sm ghost", type: "button", onclick: () => onToggleHideOffline?.(false) }, t("home.widget.devices_show_all")));
    } else {
      body = h("div", { class: "hw-empty" },
        h("span", { class: "muted" }, t("home.widget.devices_empty")),
        openSettings ? h("button", { class: "btn sm ghost", type: "button", onclick: () => openSettings() }, t("home.widget.open_devices")) : null);
    }
  } else if (variant === "device-grid") {
    const tiles = [
      { key: "online", tone: dev.online ? "ok" : "", val: dev.online },
      { key: "workers", tone: dev.workers ? "info" : "", val: dev.workers },
      { key: "stale", tone: dev.stale ? "warn" : "", val: dev.stale },
      { key: "offline", tone: dev.offline ? "bad" : "", val: dev.offline },
    ];
    body = h("div", { class: "hw-dev-grid-wrap", role: "button", tabindex: "0", onclick: () => onOpenDevices?.() },
      h("div", { class: "hw-dev-stats" }, tiles.map((tl) => h("div", { class: `hw-dev-stat ${tl.tone}`.trim() },
        h("span", { class: "muted" }, t(`home.widget.device.stat.${tl.key}`)),
        h("b", null, fmtCount(tl.val))))),
      h("div", { class: "hw-dev-chips" }, items.slice(0, compact ? 6 : 12).map((d) => {
        const tone = deviceStateTone(d.state);
        const resolved = resolveDeviceLabel(d, deviceAliases);
        return h("span", {
          class: `hw-dev-chip tone-${tone}`,
          dataset: { deviceId: d.id, aliased: resolved.hasAlias ? "1" : "0" },
          title: [resolved.label, deviceKindLabel(d.kind), deviceStateLabel(d.state), d.reason].filter(Boolean).join(" · "),
          oncontextmenu: (e) => openDeckMenu(e, buildDeviceItemMenuItems(ctx, d, resolved, devicesBoardMenuItems(), {
            onRenameDevice, onRestoreDevice, onOpenDeviceSettings: openSettings,
          })),
        },
          h("span", { class: `hw-dot ${tone}` }),
          h("span", { class: "hw-dev-chip-name" }, resolved.label));
      })));
  } else {
    const limit = rowLimit || (compact ? 4 : 12);
    body = h("div", { class: "hw-list" },
      ...items.slice(0, limit).map((d) => {
        const tone = deviceStateTone(d.state);
        const resolved = resolveDeviceLabel(d, deviceAliases);
        const metrics = [];
        if (d.running_jobs > 0) metrics.push(t("home.widget.device.jobs_n", { n: d.running_jobs }));
        if (d.load1 != null) metrics.push(`${t("home.widget.device.load")} ${d.load1}`);
        if (d.disk_pct != null) metrics.push(`${t("home.widget.device.disk")} ${Math.round(d.disk_pct)}%`);
        if (d.cpu_pct != null) metrics.push(`CPU ${Math.round(d.cpu_pct)}%`);
        if (d.ram_pct != null) metrics.push(`RAM ${Math.round(d.ram_pct)}%`);
        if (!metrics.length && d.owner) metrics.push(d.owner);
        if (!metrics.length && d.platform) metrics.push(d.platform);
        if (!metrics.length && d.reason) metrics.push(d.reason);
        return h("div", {
          class: `hw-row hw-dev-row state-${tone}`,
          role: "button",
          tabindex: "0",
          dataset: { deviceId: d.id, state: d.state, kind: d.kind, aliased: resolved.hasAlias ? "1" : "0" },
          title: [resolved.label, deviceKindLabel(d.kind), deviceStateLabel(d.state), d.owner, d.reason].filter(Boolean).join(" · "),
          onclick: () => onOpenDevices?.(),
          onkeydown: (e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpenDevices?.(); } },
          oncontextmenu: (e) => openDeckMenu(e, buildDeviceItemMenuItems(ctx, d, resolved, devicesBoardMenuItems(), {
            onRenameDevice, onRestoreDevice, onOpenDeviceSettings: openSettings,
          })),
        },
          h("span", { class: `hw-dot ${tone}`, title: deviceStateLabel(d.state) }),
          h("div", { class: "hw-row-main" },
            h("div", { class: "hw-row-top" },
              h("span", { class: "hw-row-title", title: resolved.label }, resolved.label),
              h("span", { class: `hw-uid-chip hw-dev-kind kind-${d.kind}` }, deviceKindLabel(d.kind))),
            h("div", { class: "hw-row-meta muted" },
              h("span", { class: `hw-state-tag tone-${tone}` }, deviceStateLabel(d.state)),
              metrics.length ? h("span", null, ` · ${metrics.join(" · ")}`) : null)),
          d.last_seen_at ? h("span", { class: "hw-row-time muted" }, relativeTime(d.last_seen_at)) : null);
      }),
      mobileDeck ? renderDeckMoreButton(items.length, limit, onOpenDevices) : null);
  }

  return h("div", {
    class: "hw-card hw-devices-card",
    dataset: { widget: "devices", variant, hideOffline: hideOffline ? "1" : "0" },
    oncontextmenu: (e) => openDeckMenu(e, devicesBoardMenuItems()),
  },
    h("div", { class: "hw-head" },
      h("div", { class: "hw-title-row" },
        icon("globe", "sm"),
        h("b", { class: "hw-title" }, t("home.widget.devices")),
        h("span", { class: `hw-count-pill ${dev.offline ? "bad" : dev.online ? "ok" : ""}`.trim(), title: badgeText }, badgeText)),
      variantSwitcher("devices", variant, onSwitchVariant)),
    h("div", { class: "hw-body" }, body));
}

// --------------------------------------------------------- Main Container
export function runtimeCommandPanel(ctx, {
  pulse: rawPulse,
  ov = null,
  stats: explicitStats = null,
  projectId = "",
  compact = false,
  layout = "stacked",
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
} = {}) {
  const normFallback = {
    review: ov?.kpis?.review?.now,
    blocked: ov?.kpis?.blocked?.now,
    overdue: ov?.kpis?.overdue?.now,
  };
  let pulse = normalizePulse(rawPulse, normFallback);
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
  const showDevices = !compact && showMonitors;
  const allowedDeckTabs = showDevices ? ["agents", "gpu", "devices"] : ["agents", "gpu"];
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

  const refreshPulseFallback = async (targetWindow, seq) => {
    const win = normalizeCurveWindow(targetWindow || curveWindow);
    try {
      const isUnified = String(projectId || "").startsWith("unified:");
      if (isUnified || compact) {
        const board = await serverJSON(`/api/me/board?fresh=1&pulse_window=${encodeURIComponent(win)}`);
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
        if (isUnified && projs.length) {
          const scope = String(projectId).slice("unified:".length);
          const wanted = scope && scope !== "all" ? new Set(scope.split(",").filter(Boolean)) : null;
          const scoped = wanted ? projs.filter((p) => wanted.has(p.id)) : projs;
          const pulsed = scoped.filter((p) => p?.pulse);
          if (pulsed.length) {
            const bm = await import("./board-model.js");
            if (seq !== refreshSeq) return;
            const agg = bm.aggregateRuntimePulse(pulsed);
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
        await onRefreshPulse(fresh ? { window: win, fresh: true } : { window: win });
        return;
      }
      await refreshPulseFallback(win, seq);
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
    pendingWindow = clean;
    render();
    try {
      window.dispatchEvent?.(new CustomEvent(PULSE_WINDOW_CHANGED, { detail: { window: clean } }));
    } catch { /* headless */ }
    triggerRefresh(clean, { fresh: true });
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

  const renderActiveDeckWidget = () => {
    const deckRowLimit = compact ? 3 : 4;
    if (deckState.tab === "gpu") {
      return renderGpuWidget(pulse, variants.gpu, {
        ctx, compact, rowLimit: deckRowLimit, mobileDeck: true, gpuFilter,
        onSelectGpuFilter: selectGpuFilter,
        onOpenGpu, onOpenUnit,
        onSwitchVariant: (v) => switchVariant("gpu", v),
        onRefresh: () => triggerRefresh(),
      });
    }
    if (deckState.tab === "devices" && showDevices) {
      return renderDevicesWidget(pulse, variants.devices, {
        ctx, compact, rowLimit: deckRowLimit, mobileDeck: true,
        deviceAliases, hideOffline: hideOfflineDevices,
        onToggleHideOffline: toggleHideOfflineDevices,
        onRenameDevice: handleRenameDevice,
        onRestoreDevice: handleRestoreDevice,
        onOpenDevices, onOpenDeviceSettings,
        onSwitchVariant: (v) => switchVariant("devices", v),
        onRefresh: () => triggerRefresh(),
      });
    }
    return renderAgentsWidget(pulse, variants.agents, {
      ctx, compact, rowLimit: deckRowLimit, mobileDeck: true, touchCurve, curveGroup,
      curveWindow, windowLoading: Boolean(pendingWindow), showGrid, smoothCurve,
      onSelectWindow: selectCurveWindow,
      onToggleGrid: toggleGrid,
      onToggleSmooth: toggleSmooth,
      onSwitchCurveGroup: switchCurveGroup,
      onOpenSession, onOpenSessions, onOpenUnit, onLaunchSession,
      onSwitchVariant: (v) => switchVariant("agents", v),
      onRefresh: () => triggerRefresh(),
    });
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
        root.appendChild(renderMobileDeck());
      } else {
        root.appendChild(h("div", { class: `hw-runtime-grid ${showDevices ? "has-devices" : ""}`.trim() },
          renderAgentsWidget(pulse, variants.agents, {
            ctx, compact, touchCurve, curveGroup, curveWindow, windowLoading: Boolean(pendingWindow), showGrid, smoothCurve,
            onSelectWindow: selectCurveWindow,
            onToggleGrid: toggleGrid,
            onToggleSmooth: toggleSmooth,
            onSwitchCurveGroup: switchCurveGroup,
            onOpenSession, onOpenSessions, onOpenUnit, onLaunchSession,
            onSwitchVariant: (v) => switchVariant("agents", v),
            onRefresh: () => triggerRefresh(),
          }),
          renderGpuWidget(pulse, variants.gpu, {
            ctx, compact, gpuFilter,
            onSelectGpuFilter: selectGpuFilter,
            onOpenGpu, onOpenUnit,
            onSwitchVariant: (v) => switchVariant("gpu", v),
            onRefresh: () => triggerRefresh(),
          }),
          showDevices ? renderDevicesWidget(pulse, variants.devices, {
            ctx, compact, deviceAliases, hideOffline: hideOfflineDevices,
            onToggleHideOffline: toggleHideOfflineDevices,
            onRenameDevice: handleRenameDevice,
            onRestoreDevice: handleRestoreDevice,
            onOpenDevices, onOpenDeviceSettings,
            onSwitchVariant: (v) => switchVariant("devices", v),
            onRefresh: () => triggerRefresh(),
          }) : null));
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

  render();

  // If mounted on MyBoard without a custom onRefreshPulse and the persisted curve window
  // differs from the initial server payload (default 1h), fetch the matching window once.
  if (showMonitors && !onRefreshPulse && typeof fetch === "function") {
    const payloadWin = normalizeCurveWindow(pulse.token_series?.window_label || "1h");
    if (curveWindow !== payloadWin) {
      pendingWindow = curveWindow;
      render();
      triggerRefresh(curveWindow, { fresh: true });
    }
  }

  return root;
}

export { HOME_WIDGET_REGISTRY };
