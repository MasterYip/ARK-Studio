// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Official built-in Sticky Notes Board plugin (T-1061 / D-0909).
//
// DISABLED by default. When enabled via Settings › Plugins:
//   - Registers `node/context` & `resource/context` entries to pin/unpin items
//   - Registers project-scoped Home widget `plugin:sticky-notes:board`
//   - Smart dense bento grid packing (`packStickyBento`) with responsive cols
//   - Single-click opens detail (debounced), double-click opens Editor
//   - Drag-and-drop WYSIWYG reorder, right-click size/color/refresh/unpin menu
//   - Automatic living-doc refresh while visible; full cleanup on disable

import { h, clear, relativeTime } from "./dom.js";
import { t, statusLabel, typeLabel } from "./i18n.js";
import { icon } from "./icons.js";
import { api, projectApi } from "./api.js";
import { toast } from "./components.js";
import { openContextMenu } from "./context-menu.js";
import { pluginRegistry } from "./plugin-core.js";
import {
  PLUGIN_CONFIG_CHANGED,
  getOfficialPluginSchema,
  resolvePluginConfig,
} from "./plugin-configs.js";
import { registerHomeWidget } from "./home-widget-registry.js";
import {
  STICKY_COLORS,
  STICKY_PLUGIN_ID,
  STICKY_SIZES,
  STICKY_WIDGET_ID,
  isStickyNotesEnabled,
  isStickyPinned,
  packStickyBento,
  parseStickyExcerptBlocks,
  pinStickyItem,
  readStickyNotes,
  reorderStickyItems,
  stickyItemFromResource,
  stickyItemFromUnit,
  unpinStickyItem,
  updateStickyItem,
  writeStickyNotes,
} from "./sticky-notes-model.js";

export {
  STICKY_PLUGIN_ID,
  STICKY_WIDGET_ID,
  isStickyNotesEnabled,
  setStickyNotesEnabled,
} from "./sticky-notes-model.js";

export const STICKY_NOTES_CHANGED = "ark:sticky-notes-changed";
const CLICK_DELAY_MS = 220;

let activeScope = null;
let boardHostCtx = null;

function stickyConfig() {
  return resolvePluginConfig(STICKY_PLUGIN_ID, getOfficialPluginSchema(STICKY_PLUGIN_ID));
}

function projectIdOf(ctx) {
  return String(ctx?.S?.project?.id || boardHostCtx?.S?.project?.id || "default").trim() || "default";
}

function emitStickyChanged(projectId) {
  try {
    window.dispatchEvent(new CustomEvent(STICKY_NOTES_CHANGED, { detail: { projectId } }));
  } catch { /* non-DOM test runtimes */ }
}

async function fetchFullUnit(uid, pid, fallback = null) {
  if (!uid) return fallback;
  try {
    const client = pid && pid !== "default" ? projectApi(pid) : api;
    const data = await client.unit(uid);
    const unit = data?.unit || data || null;
    if (!unit) return fallback;
    const unitUid = String(unit.uid || unit.id || "").trim();
    if (unitUid && unitUid !== String(uid).trim()) return fallback;
    if (unit.project_id && pid && pid !== "default" && String(unit.project_id).trim() !== String(pid).trim()) return fallback;
    return unit;
  } catch {
    return fallback;
  }
}

export async function toggleStickyPinForUnit(ctx, unitArg = null) {
  const c = ctx || boardHostCtx;
  const pid = projectIdOf(c);
  const raw = unitArg && typeof unitArg === "object"
    ? unitArg
    : (c?.S?.detail || (c?.S?.units || []).find((u) => u.uid === unitArg || u.id === c?.S?.selectedId) || null);
  const uid = String(raw?.uid || raw?.id || (typeof unitArg === "string" ? unitArg : "") || "").trim();
  if (!uid) {
    toast(t("plugins.sticky_notes.no_unit"), "info");
    return false;
  }
  const state = readStickyNotes(pid);
  if (isStickyPinned(state, uid)) {
    writeStickyNotes(pid, unpinStickyItem(state, uid));
    emitStickyChanged(pid);
    toast(t("plugins.sticky_notes.unpinned_toast", { id: uid }), "ok");
    return false;
  }
  const existing = state.items.find((it) => it.uid === uid) || null;
  const seed = stickyItemFromUnit(raw?.title ? raw : { uid }, existing);
  if (seed) {
    const defColor = stickyConfig().defaultColor;
    if (!existing && defColor && defColor !== "neutral") seed.color = defColor;
    writeStickyNotes(pid, pinStickyItem(state, seed));
    emitStickyChanged(pid);
  }
  toast(t("plugins.sticky_notes.pinned_toast", { id: uid }), "ok");
  if (!raw?.body) {
    const full = await fetchFullUnit(uid, pid, raw);
    if (full && full !== raw) {
      const latest = readStickyNotes(pid);
      if (isStickyPinned(latest, uid)) {
        writeStickyNotes(pid, pinStickyItem(latest, stickyItemFromUnit(full, latest.items.find((it) => it.uid === uid))));
        emitStickyChanged(pid);
      }
    }
  }
  return true;
}

export function toggleStickyPinForResource(ctx, payload = null) {
  const c = ctx || boardHostCtx;
  const pid = projectIdOf(c);
  const item = stickyItemFromResource(payload);
  if (!item) {
    toast(t("plugins.sticky_notes.no_unit"), "info");
    return false;
  }
  const state = readStickyNotes(pid);
  if (isStickyPinned(state, item.uid)) {
    writeStickyNotes(pid, unpinStickyItem(state, item.uid));
    emitStickyChanged(pid);
    toast(t("plugins.sticky_notes.unpinned_toast", { id: item.title }), "ok");
    return false;
  }
  const defColor = stickyConfig().defaultColor;
  if (defColor && defColor !== "neutral") item.color = defColor;
  writeStickyNotes(pid, pinStickyItem(state, item));
  emitStickyChanged(pid);
  toast(t("plugins.sticky_notes.pinned_toast", { id: item.title }), "ok");
  return true;
}

async function refreshStickyUnits(pid, { onlyLiving = false, targetUid = "" } = {}) {
  const state = readStickyNotes(pid);
  const targets = state.items.filter((it) => {
    if (it.kind !== "unit") return false;
    if (targetUid) return it.uid === targetUid;
    return onlyLiving ? it.livingDoc : true;
  });
  if (!targets.length) return false;
  let changed = false;
  await Promise.all(targets.map(async (it) => {
    const full = await fetchFullUnit(it.uid, pid, null);
    if (!full) return;
    const fullUid = String(full.uid || full.id || "").trim();
    if (fullUid && fullUid !== it.uid) return;
    if (full.project_id && pid && pid !== "default" && String(full.project_id).trim() !== String(pid).trim()) return;
    const latest = readStickyNotes(pid);
    if (!isStickyPinned(latest, it.uid)) return;
    const cur = latest.items.find((x) => x.uid === it.uid);
    if (!cur) return;
    const nextItem = stickyItemFromUnit(full, cur);
    if (!nextItem) return;
    if (nextItem.title !== cur.title || nextItem.excerpt !== cur.excerpt || nextItem.status !== cur.status || nextItem.livingDoc !== cur.livingDoc) {
      writeStickyNotes(pid, pinStickyItem(latest, nextItem));
      changed = true;
    } else {
      writeStickyNotes(pid, updateStickyItem(latest, cur.uid, { updatedAt: Date.now() }), null, { notify: false });
    }
  }));
  if (changed) emitStickyChanged(pid);
  return changed;
}

function colsForWidth(width, maxDesktopCols = 4) {
  const cap = Math.max(2, Math.min(4, Number(maxDesktopCols) || 4));
  let cols = 4;
  if (width > 0 && width < 440) cols = 1;
  else if (width > 0 && width < 760) cols = 2;
  else if (width > 0 && width < 1020) cols = 3;
  return Math.min(cap, cols);
}

function linesForSpan(w, h) {
  if (h >= 2 && w >= 2) return 7;
  if (h >= 2) return 6;
  return 3;
}

function openStickyInEditor(ctx, item) {
  const uid = String(item?.uid || "").trim();
  if (!uid || typeof ctx?.openInEditor !== "function") return false;
  ctx.openInEditor(item?.title ? { kind: "unit", uid, title: item.title } : { kind: "unit", uid });
  return true;
}

function openNoteContextMenu(event, ctx, pid, item, rerender) {
  event.preventDefault();
  event.stopPropagation();
  const isUnit = item.kind === "unit";
  const applySize = (size) => {
    writeStickyNotes(pid, updateStickyItem(readStickyNotes(pid), item.uid, { size }));
    emitStickyChanged(pid);
    rerender();
  };
  const applyColor = (color) => {
    writeStickyNotes(pid, updateStickyItem(readStickyNotes(pid), item.uid, { color }));
    emitStickyChanged(pid);
    rerender();
  };
  const items = [
    ...(isUnit ? [
      { label: t("unit_menu.open_details"), icon: "search", onClick: () => ctx?.openUnit?.(item.uid) },
      { label: t("editor.open_in_editor"), icon: "edit", onClick: () => openStickyInEditor(ctx, item) },
      { label: t("plugins.sticky_notes.refresh_one"), icon: "refresh", onClick: () => refreshStickyUnits(pid, { targetUid: item.uid }) },
      { separator: true },
    ] : []),
    ...STICKY_SIZES.map((sz) => ({
      label: `${item.size === sz ? "✓ " : ""}${t(`plugins.sticky_notes.size.${sz}`)}`,
      icon: "layers",
      onClick: () => applySize(sz),
    })),
    { separator: true },
    ...STICKY_COLORS.map((col) => ({
      label: `${item.color === col ? "✓ " : ""}${t(`plugins.sticky_notes.color.${col}`)}`,
      icon: "palette",
      onClick: () => applyColor(col),
    })),
    { separator: true },
    {
      label: t("plugins.sticky_notes.unpin"),
      icon: "x",
      onClick: () => {
        writeStickyNotes(pid, unpinStickyItem(readStickyNotes(pid), item.uid));
        emitStickyChanged(pid);
        rerender();
      },
    },
  ];
  openContextMenu({ x: event.clientX, y: event.clientY, items, target: event.currentTarget });
}

function stickyStatusTone(status) {
  const s = String(status || "").toLowerCase();
  if (s === "done" || s === "online" || s === "accepted" || s === "decided") return "ok";
  if (s === "active" || s === "open") return "active";
  if (s === "review" || s === "pending") return "warn";
  if (s === "blocked" || s === "abandoned" || s === "failed") return "bad";
  return "muted";
}

function renderStickyRichExcerpt(item, maxBlocks) {
  const blocks = parseStickyExcerptBlocks(item.excerpt, item.title).slice(0, maxBlocks);
  if (!blocks.length) return null;
  return h("div", { class: "sn-card-body" }, ...blocks.map((b) => {
    if (b.kind === "meta") {
      return h("div", { class: "sn-meta-strip" },
        ...b.pairs.slice(0, 4).map((p) => h("span", { class: "sn-meta-chip" }, p)));
    }
    if (b.kind === "heading") {
      return h("div", { class: "sn-sec-head" }, b.text);
    }
    if (b.kind === "bullet") {
      return h("div", { class: "sn-bullet" },
        h("span", { class: "sn-bullet-dot", "aria-hidden": "true" }),
        h("span", { class: "sn-bullet-txt" },
          b.label ? h("b", { class: "sn-bullet-key" }, `${b.label}：`) : null,
          b.text));
    }
    return h("p", { class: "sn-para" }, b.text);
  }));
}

export function renderStickyNotesWidget(ctx) {
  const hostCtx = ctx || boardHostCtx;
  const pid = projectIdOf(hostCtx);
  const root = h("section", { class: "panel sn-board", dataset: { stickyBoard: pid } });
  const grid = h("div", { class: "sn-grid" });
  const countEl = h("span", { class: "sn-count" }, "0");
  let dragUid = "";
  let cfg = stickyConfig();
  let currentCols = cfg.maxDesktopCols;
  let pendingClickTimer = 0;
  let refreshTimer = 0;
  let disposed = false;
  let everConnected = false;

  const isDetached = () => {
    if (root.isConnected === true) {
      everConnected = true;
      return false;
    }
    return everConnected && root.isConnected === false;
  };

  const cancelClick = () => {
    if (pendingClickTimer) {
      clearTimeout(pendingClickTimer);
      pendingClickTimer = 0;
    }
  };

  const renderCard = (placement) => {
    const { item, col, row, w, h: rowSpan } = placement;
    const isUnit = item.kind === "unit";
    const card = h("article", {
      class: `sn-card tone-${item.color || "neutral"}`,
      tabindex: "0",
      draggable: "true",
      dataset: { stickyUid: item.uid, stickySize: item.size || "auto", stickyLiving: item.livingDoc ? "1" : "0" },
      style: {
        gridColumn: `${col + 1} / span ${w}`,
        gridRow: `${row + 1} / span ${rowSpan}`,
        "--sn-lines": String(linesForSpan(w, rowSpan)),
      },
      onclick: (e) => {
        if (e.target instanceof Element && e.target.closest(".sn-unpin-btn")) return;
        cancelClick();
        pendingClickTimer = setTimeout(() => {
          pendingClickTimer = 0;
          if (!disposed && isUnit) hostCtx?.openUnit?.(item.uid);
        }, CLICK_DELAY_MS);
      },
      ondblclick: (e) => {
        if (e.target instanceof Element && e.target.closest(".sn-unpin-btn")) return;
        e.preventDefault();
        cancelClick();
        if (isUnit) openStickyInEditor(hostCtx, item);
      },
      onkeydown: (e) => {
        if (e.key === "Enter") {
          e.preventDefault();
          if (isUnit) hostCtx?.openUnit?.(item.uid);
        }
      },
      oncontextmenu: (e) => openNoteContextMenu(e, hostCtx, pid, item, paint),
      ondragstart: (e) => {
        dragUid = item.uid;
        card.classList.add("is-dragging");
        try { e.dataTransfer.setData("text/plain", item.uid); e.dataTransfer.effectAllowed = "move"; } catch { /* ignore */ }
      },
      ondragend: () => {
        dragUid = "";
        card.classList.remove("is-dragging");
        for (const el of grid.querySelectorAll(".is-drop-target")) el.classList.remove("is-drop-target");
      },
      ondragover: (e) => {
        if (!dragUid || dragUid === item.uid) return;
        e.preventDefault();
        card.classList.add("is-drop-target");
      },
      ondragleave: () => card.classList.remove("is-drop-target"),
      ondrop: (e) => {
        e.preventDefault();
        card.classList.remove("is-drop-target");
        const from = dragUid || e.dataTransfer?.getData("text/plain") || "";
        if (!from || from === item.uid) return;
        writeStickyNotes(pid, reorderStickyItems(readStickyNotes(pid), from, item.uid));
        emitStickyChanged(pid);
        paint();
      },
    },
      h("div", { class: "sn-card-head" },
        h("div", { class: "sn-card-meta" },
          h("span", { class: "sn-uid" }, isUnit ? item.uid : t("plugins.sticky_notes.resource_tag")),
          isUnit && item.type ? h("span", { class: "sn-type-tag" }, typeLabel(item.type)) : null,
          item.livingDoc ? h("span", { class: "sn-live-pill" },
            h("span", { class: "sn-live-dot", "aria-hidden": "true" }),
            t("plugins.sticky_notes.living_badge")) : null),
        h("button", {
          class: "sn-unpin-btn",
          type: "button",
          title: t("plugins.sticky_notes.unpin"),
          "aria-label": t("plugins.sticky_notes.unpin"),
          onclick: (e) => {
            e.stopPropagation();
            writeStickyNotes(pid, unpinStickyItem(readStickyNotes(pid), item.uid));
            emitStickyChanged(pid);
            paint();
          },
        }, icon("x", "sm"))),
      h("div", { class: "sn-card-title", title: item.title }, item.title),
      item.excerpt ? renderStickyRichExcerpt(item, rowSpan >= 2 ? 6 : 3) : null,
      h("div", { class: "sn-card-foot" },
        item.status
          ? h("span", { class: `sn-status tone-${stickyStatusTone(item.status)}` },
            h("span", { class: "sn-status-dot", "aria-hidden": "true" }),
            statusLabel(item.status))
          : h("span", null, item.type ? typeLabel(item.type) : ""),
        h("span", { class: "sn-time" }, item.updatedAt ? relativeTime(new Date(item.updatedAt).toISOString()) : "")));
    return card;
  };

  const paint = () => {
    if (disposed) return;
    const state = readStickyNotes(pid);
    countEl.textContent = String(state.items.length);
    if (!state.items.length) {
      clear(grid);
      grid.style.setProperty("--sn-cols", "1");
      grid.appendChild(h("div", { class: "sn-empty" },
        icon("pin", "sm"),
        h("div", null, t("plugins.sticky_notes.empty")),
        h("small", null, t("plugins.sticky_notes.empty_hint"))));
      return;
    }
    const packed = packStickyBento(state.items, currentCols);
    grid.style.setProperty("--sn-cols", String(packed.cols));
    clear(grid);
    for (const p of packed.placements) grid.appendChild(renderCard(p));
  };

  const refreshBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    title: t("plugins.sticky_notes.refresh_all"),
    onclick: () => refreshStickyUnits(pid, { onlyLiving: false }),
  }, icon("refresh", "sm"), t("plugins.sticky_notes.refresh"));

  const pinCurrentBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    title: t("plugins.sticky_notes.pin_current"),
    onclick: () => toggleStickyPinForUnit(hostCtx),
  }, icon("plus", "sm"), t("plugins.sticky_notes.pin_current"));

  root.appendChild(h("div", { class: "panel-head sn-head" },
    h("h3", { class: "sn-title-row" },
      icon("pin", "sm"),
      h("span", null, t("plugins.sticky_notes.widget_title")),
      countEl),
    h("div", { class: "panel-head-actions sn-actions" }, refreshBtn, pinCurrentBtn)));
  root.appendChild(grid);

  const onChanged = (e) => {
    if (disposed || isDetached()) { destroy(); return; }
    if (!e?.detail?.projectId || e.detail.projectId === pid) paint();
  };
  window.addEventListener(STICKY_NOTES_CHANGED, onChanged);

  let ro = null;
  if (typeof ResizeObserver === "function") {
    ro = new ResizeObserver((entries) => {
      const w = entries?.[0]?.contentRect?.width || 0;
      const nextCols = colsForWidth(w, cfg.maxDesktopCols);
      if (nextCols !== currentCols) {
        currentCols = nextCols;
        paint();
      }
    });
    ro.observe(root);
  } else {
    currentCols = colsForWidth(typeof window !== "undefined" ? window.innerWidth : 1024, cfg.maxDesktopCols);
  }

  const scheduleRefreshTimer = () => {
    if (refreshTimer) {
      clearInterval(refreshTimer);
      refreshTimer = 0;
    }
    const sec = Number(cfg.refreshIntervalSec);
    if (!Number.isFinite(sec) || sec <= 0) return;
    refreshTimer = setInterval(() => {
      if (disposed || isDetached() || projectIdOf(boardHostCtx) !== pid) {
        destroy();
        return;
      }
      if (typeof document !== "undefined" && document.visibilityState === "visible") {
        refreshStickyUnits(pid, { onlyLiving: true }).catch(() => {});
      }
    }, sec * 1000);
  };

  const onConfigChanged = (e) => {
    if (disposed || isDetached()) { destroy(); return; }
    if (e?.detail?.pluginId && e.detail.pluginId !== STICKY_PLUGIN_ID) return;
    cfg = stickyConfig();
    const width = root.getBoundingClientRect?.().width || (typeof window !== "undefined" ? window.innerWidth : 1024);
    currentCols = colsForWidth(width, cfg.maxDesktopCols);
    scheduleRefreshTimer();
    paint();
  };
  window.addEventListener(PLUGIN_CONFIG_CHANGED, onConfigChanged);

  paint();
  refreshStickyUnits(pid, { onlyLiving: true }).catch(() => {});
  scheduleRefreshTimer();

  const destroy = () => {
    if (disposed) return;
    disposed = true;
    cancelClick();
    if (refreshTimer) clearInterval(refreshTimer);
    ro?.disconnect?.();
    window.removeEventListener(STICKY_NOTES_CHANGED, onChanged);
    window.removeEventListener(PLUGIN_CONFIG_CHANGED, onConfigChanged);
  };
  return { element: root, destroy };
}

export function syncStickyNotesPlugin(ctx, { registry = pluginRegistry } = {}) {
  boardHostCtx = ctx || boardHostCtx;
  if (activeScope) {
    activeScope.dispose();
    activeScope = null;
  }
  if (!isStickyNotesEnabled()) return null;

  const scope = registry.createScope(STICKY_PLUGIN_ID);
  const runToggleUnit = (payload) => toggleStickyPinForUnit(ctx, payload);
  const runToggleResource = (payload) => toggleStickyPinForResource(ctx, payload);
  const runRefresh = () => refreshStickyUnits(projectIdOf(ctx), { onlyLiving: false });

  scope.registerCommand({
    id: "sticky-notes.toggle-pin",
    title: t("plugins.sticky_notes.cmd_toggle"),
    icon: "pin",
    category: t("plugins.sticky_notes.category"),
    handler: (payload) => (payload?.kind === "resource" || (payload?.path && !payload?.uid)
      ? runToggleResource(payload)
      : runToggleUnit(payload)),
  });

  scope.registerCommand({
    id: "sticky-notes.refresh",
    title: t("plugins.sticky_notes.refresh_all"),
    icon: "refresh",
    category: t("plugins.sticky_notes.category"),
    handler: runRefresh,
  });

  scope.registerMenu("node/context", {
    command: "sticky-notes.toggle-pin",
    icon: "pin",
    title: (payload) => {
      const uid = String(payload?.uid || payload?.id || (typeof payload === "string" ? payload : "") || "").trim();
      return t(uid && isStickyPinned(readStickyNotes(projectIdOf(ctx)), uid)
        ? "plugins.sticky_notes.menu_unpin_action"
        : "plugins.sticky_notes.menu_pin_action");
    },
    group: "notes@10",
    handler: runToggleUnit,
  });

  scope.registerMenu("resource/context", {
    command: "sticky-notes.toggle-pin",
    icon: "pin",
    title: (payload) => {
      const item = stickyItemFromResource(payload);
      return t(item && isStickyPinned(readStickyNotes(projectIdOf(ctx)), item.uid)
        ? "plugins.sticky_notes.menu_unpin_action"
        : "plugins.sticky_notes.menu_pin_action");
    },
    group: "notes@10",
    handler: runToggleResource,
  });

  const unregisterWidget = registerHomeWidget({
    id: STICKY_WIDGET_ID,
    source: "plugin",
    pluginId: STICKY_PLUGIN_ID,
    pluginName: t("plugins.sticky_notes.title"),
    labelKey: "plugins.sticky_notes.widget_title",
    title: t("plugins.sticky_notes.widget_title"),
    titles: {
      en: "Sticky Notes", // i18n-ignore: localized manifest title fallback
      zh: "便签看板", // i18n-ignore: localized manifest title fallback
    },
    icon: "pin",
    defaultW: 12,
    defaultH: 4,
    minW: 3,
    maxW: 12,
    minH: 2,
    maxH: 10,
    minPxWidth: 280,
    heightMode: "flow",
    scopes: ["project"],
    defaultHidden: false,
    build: (widgetCtx) => renderStickyNotesWidget(widgetCtx || ctx),
  });

  scope.onDispose(() => {
    unregisterWidget();
  });

  activeScope = scope;
  return scope;
}
