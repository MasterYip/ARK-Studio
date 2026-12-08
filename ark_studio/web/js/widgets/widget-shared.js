// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared SVG, storage, context-menu, toast, label helpers, and Layer 1 Action widget.
import { h, copyText } from "../dom.js";
import { t, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import { openContextMenu } from "../context-menu.js";
import {
  CURVE_WINDOWS, healthMeta, loadCurveWindow, normalizeCurveWindow,
  saveCurveWindow, widgetDef,
} from "../home-widgets-model.js";

const SVG_NS = "http://www.w3.org/2000/svg";
export const PULSE_WINDOW_CHANGED = "ark:pulse-window-changed";
export const CURVE_SMOOTH_CHANGED = "ark:curve-smooth-changed";
export const DEVICE_ALIASES_CHANGED = "ark:device-aliases-changed";

export function svgEl(tag, attrs = {}, ...children) {
  const el = document.createElementNS(SVG_NS, tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v != null) el.setAttribute(k, String(v));
  }
  for (const child of children.flat()) {
    if (child != null) el.appendChild(child);
  }
  return el;
}

export function fmtCount(n) {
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

export function storageKey(ctx, projectId, compact) {
  const user = ctx?.S?.session?.user || "local";
  const scope = compact ? `myboard:${projectId || "all"}` : (projectId || ctx?.S?.project?.id || "default");
  return `ark.homeWidgets:${user}:${scope}`;
}

export function rhythmKey(ctx, projectId) {
  const user = ctx?.S?.session?.user || "local";
  return `ark.homeRhythmOpen:${user}:${projectId || ctx?.S?.project?.id || "default"}`;
}

export function deckStorageKey(ctx, projectId, compact) {
  const user = ctx?.S?.session?.user || "local";
  const scope = compact ? `myboard:${projectId || "all"}` : (projectId || ctx?.S?.project?.id || "default");
  return `ark.homeDeckState:${user}:${scope}`;
}

export function detectMobileDeck(explicit) {
  if (explicit != null) return Boolean(explicit);
  return Boolean(typeof window !== "undefined" && window.matchMedia?.("(max-width: 760px)")?.matches);
}

export function detectTouchCurve(explicitMobile) {
  if (explicitMobile != null) return Boolean(explicitMobile);
  if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
  return Boolean(
    window.matchMedia("(max-width: 760px)")?.matches
    || window.matchMedia("(pointer: coarse)")?.matches
    || window.matchMedia("(hover: none)")?.matches
  );
}

export async function notifyToast(ctx, message, kind = "ok") {
  if (!message) return;
  if (typeof ctx?.toast === "function") {
    ctx.toast(message, kind);
    return;
  }
  if (typeof document === "undefined" || !document.getElementById?.("toast-root")) return;
  try {
    const mod = await import("../components.js");
    mod?.toast?.(message, kind);
  } catch { /* headless / test shim */ }
}

export async function copyWithToast(ctx, text, toastMsg) {
  if (!text) return;
  try {
    await copyText(text);
    notifyToast(ctx, toastMsg || t("home.widget.toast.copied"), "ok");
  } catch {
    notifyToast(ctx, t("home.widget.toast.copy_failed"), "err");
  }
}

export async function serverJSON(path, { method = "GET", body = null } = {}) {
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

export async function persistDeviceAliasServer(deviceId, alias) {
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

export async function showDeviceRenameModal(ctx, { device, currentLabel, defaultLabel, hasAlias, onSave, onRestore }) {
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
      const mod = await import("../components.js");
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

export function openDeckMenu(event, items, menuClass = "hw-ctx-menu") {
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

export function openCurveWindowMenu(event, { curveWindow, onSelectWindow }) {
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

export function renderDeckMoreButton(totalCount, limit, onViewAll) {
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

export function variantSwitcher(widgetId, activeVariant, onChange) {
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

export function statusDotClass(state, stalled = false) {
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

export function agentStateLabel(item) {
  if (item.stalled) return t("home.widget.state.stalled");
  switch (String(item.state || "").toLowerCase()) {
    case "running": return t("home.widget.state.running");
    case "waiting": return t("home.widget.state.waiting");
    case "error": return t("home.widget.state.error");
    case "done": return t("home.widget.state.done");
    default: return t("home.widget.state.idle");
  }
}

export function gpuJobStateLabel(status) {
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

export function deviceKindLabel(kind) {
  switch (String(kind || "").toLowerCase()) {
    case "worker": return t("home.widget.device.kind.worker");
    case "gpu-server": return t("home.widget.device.kind.gpu");
    case "ark": return t("home.widget.device.kind.ark");
    case "phone": return t("home.widget.device.kind.phone");
    case "compute": return t("home.widget.device.kind.compute");
    default: return t("home.widget.device.kind.host");
  }
}

export function deviceStateLabel(state) {
  switch (String(state || "").toLowerCase()) {
    case "online": return t("home.widget.device.state.online");
    case "stale": return t("home.widget.device.state.stale");
    case "offline": return t("home.widget.device.state.offline");
    default: return t("home.widget.device.state.unknown");
  }
}

export function deviceStateTone(state) {
  switch (String(state || "").toLowerCase()) {
    case "online": return "ok";
    case "stale": return "warn";
    case "offline": return "bad";
    default: return "idle";
  }
}

export function gpuLoadBarColor(pct) {
  const n = Number(pct) || 0;
  if (n >= 85) return "danger";
  if (n >= 55) return "warn";
  return "ok";
}

export function fmtGpuMemGb(usedMb, totalMb) {
  if (!totalMb) return "";
  return `${(usedMb / 1024).toFixed(1)}/${(totalMb / 1024).toFixed(0)}G`;
}

// --------------------------------------------------------- Layer 1: Action
export function renderActionWidget(pulse, variant, { ov, stats, compact, onOpenReview, onOpenMap, onSwitchVariant }) {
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

