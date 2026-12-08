// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Official Showcase Plugin: VS Code Multi-Pane Review Studio (T-0289 / P1.3).
//
// DISABLED by default (Decision D-0121: zero default layout impact).
// When enabled via Settings > Plugins, registers a Cordis `PluginScope`
// contributing:
//   - Command (`multi-pane-review.open`) in Ctrl+K command palette
//   - Inspector header action (`inspector/title`)
//   - Node right-click context menu entry (`node/context`)
//   - Keyboard shortcut (`Ctrl+Shift+M` / `Cmd+Shift+M` when `inspectorOpen`)
//   - Status bar item (`Review Studio`)
//   - Plugin configuration schema (`defaultSplitRatio`, `showMediaPane`, `showOutlinePane`)
//
// Disabling invokes `scope.dispose()` and closes any open workspace overlay
// with ZERO residue.

import { t } from "./i18n.js";
import { api } from "./api.js";
import { toast } from "./components.js";
import { pluginRegistry, loadPluginConfig } from "./plugin-core.js";
import { openSplitWorkspace, closeAllSplitWorkspacesForPlugin } from "./split-layout-ui.js";
import { clampRatio } from "./split-layout-model.js";

export const SHOWCASE_PLUGIN_ID = "multi-pane-review";
export const SHOWCASE_ENABLED_KEY = "ark.plugins.official.multi-pane-review";
const LAYOUT_STORAGE_KEY = "ark.plugin.multi-pane-review.layout.v1";

export const SHOWCASE_CONFIG_SCHEMA = {
  title: "plugins.showcase.review.config_title",
  properties: {
    defaultSplitRatio: {
      type: "number",
      default: 0.55,
      label: "plugins.showcase.review.cfg_ratio",
      description: "plugins.showcase.review.cfg_ratio_desc",
    },
    showMediaPane: {
      type: "boolean",
      default: true,
      label: "plugins.showcase.review.cfg_media",
      description: "plugins.showcase.review.cfg_media_desc",
    },
    showOutlinePane: {
      type: "boolean",
      default: true,
      label: "plugins.showcase.review.cfg_outline",
      description: "plugins.showcase.review.cfg_outline_desc",
    },
  },
};

export function isShowcaseReviewEnabled(storage = null) {
  const store = storage || (() => { try { return localStorage; } catch { return null; } })();
  if (!store) return false;
  try { return store.getItem(SHOWCASE_ENABLED_KEY) === "1"; } catch { return false; }
}

export function setShowcaseReviewEnabled(on, storage = null) {
  const store = storage || (() => { try { return localStorage; } catch { return null; } })();
  if (!store) return;
  try {
    if (on) store.setItem(SHOWCASE_ENABLED_KEY, "1");
    else store.removeItem(SHOWCASE_ENABLED_KEY);
  } catch { /* storage disabled */ }
}

export function buildShowcaseSplitTree(config = {}) {
  const ratio = clampRatio(config.defaultSplitRatio ?? 0.55, 0.2, 0.8);
  const showMedia = config.showMediaPane !== false;
  const showOutline = config.showOutlinePane !== false;

  const mainSplit = {
    type: "split",
    id: "mpr-main",
    direction: "horizontal",
    ratio,
    minRatio: 0.2,
    maxRatio: 0.8,
    first: { type: "pane", id: "mpr-body", widget: { kind: "body" } },
    second: { type: "pane", id: "mpr-comments", widget: { kind: "comments" } },
  };

  const topRow = showOutline ? {
    type: "split",
    id: "mpr-top",
    direction: "horizontal",
    ratio: 0.24,
    minRatio: 0.15,
    maxRatio: 0.45,
    first: { type: "pane", id: "mpr-outline", widget: { kind: "outline" } },
    second: mainSplit,
  } : mainSplit;

  return showMedia ? {
    type: "split",
    id: "mpr-root",
    direction: "vertical",
    ratio: 0.74,
    minRatio: 0.45,
    maxRatio: 0.88,
    first: topRow,
    second: { type: "pane", id: "mpr-media", widget: { kind: "media" } },
  } : topRow;
}

let activeScope = null;

async function resolveUnitForStudio(ctx, unitArg) {
  if (unitArg && typeof unitArg === "object" && unitArg.uid) {
    if (unitArg.body !== undefined && Array.isArray(unitArg.comments)) return unitArg;
    try { const data = await api.unit(unitArg.uid); return data?.unit || data || unitArg; } catch { return unitArg; }
  }
  const ref = typeof unitArg === "string" && unitArg.trim()
    ? unitArg.trim()
    : (ctx?.S?.detail?.uid || (ctx?.S?.units || []).find((u) => u.id === ctx?.S?.selectedId)?.uid || (ctx?.S?.units || [])[0]?.uid || "");
  if (!ref) return null;
  if (ctx?.S?.detail?.uid === ref && ctx.S.detail.body !== undefined) return ctx.S.detail;
  try {
    const data = await api.unit(ref);
    return data?.unit || data || null;
  } catch {
    return ctx?.S?.detail || null;
  }
}

export async function openMultiPaneReviewStudio(ctx, unitArg = null) {
  const unit = await resolveUnitForStudio(ctx, unitArg);
  if (!unit) {
    toast(t("plugins.showcase.review.no_unit"), "info");
    return null;
  }
  const cfg = loadPluginConfig(SHOWCASE_PLUGIN_ID, SHOWCASE_CONFIG_SCHEMA);
  const tree = buildShowcaseSplitTree(cfg);
  return openSplitWorkspace({
    id: "multi-pane-review-studio",
    title: t("plugins.showcase.review.title"),
    tree,
    defaultTree: tree,
    unit,
    ctx,
    storageKey: LAYOUT_STORAGE_KEY,
    pluginId: SHOWCASE_PLUGIN_ID,
  });
}

export function syncShowcaseReviewPlugin(ctx, { registry = pluginRegistry } = {}) {
  if (activeScope) {
    activeScope.dispose();
    activeScope = null;
  }
  closeAllSplitWorkspacesForPlugin(SHOWCASE_PLUGIN_ID);

  if (!isShowcaseReviewEnabled()) return null;

  const scope = registry.createScope(SHOWCASE_PLUGIN_ID);
  const runOpen = (unitArg) => openMultiPaneReviewStudio(ctx, unitArg);

  scope.registerCommand({
    id: "multi-pane-review.open",
    title: t("plugins.showcase.review.cmd_open"),
    icon: "columns",
    category: t("plugins.showcase.review.category"),
    handler: runOpen,
  });

  scope.registerMenu("inspector/title", {
    command: "multi-pane-review.open",
    icon: "columns",
    title: t("plugins.showcase.review.inspector_btn"),
    handler: runOpen,
  });

  scope.registerMenu("node/context", {
    command: "multi-pane-review.open",
    icon: "columns",
    title: t("plugins.showcase.review.cmd_open"),
    handler: runOpen,
  });

  scope.registerKeybinding({
    command: "multi-pane-review.open",
    key: "Ctrl+Shift+M",
    mac: "Cmd+Shift+M",
    when: "inspectorOpen",
  });

  scope.registerStatusBar({
    id: "multi-pane-review.status",
    text: t("plugins.showcase.review.status_text"),
    tooltip: t("plugins.showcase.review.status_tooltip"),
    command: "multi-pane-review.open",
    alignment: "right",
    priority: 50,
  });

  scope.registerConfig({
    title: t("plugins.showcase.review.config_title"),
    properties: {
      defaultSplitRatio: {
        type: "number",
        default: 0.55,
        label: t("plugins.showcase.review.cfg_ratio"),
        description: t("plugins.showcase.review.cfg_ratio_desc"),
      },
      showMediaPane: {
        type: "boolean",
        default: true,
        label: t("plugins.showcase.review.cfg_media"),
        description: t("plugins.showcase.review.cfg_media_desc"),
      },
      showOutlinePane: {
        type: "boolean",
        default: true,
        label: t("plugins.showcase.review.cfg_outline"),
        description: t("plugins.showcase.review.cfg_outline_desc"),
      },
    },
  });

  scope.onDispose(() => {
    closeAllSplitWorkspacesForPlugin(SHOWCASE_PLUGIN_ID);
  });

  activeScope = scope;
  return scope;
}
