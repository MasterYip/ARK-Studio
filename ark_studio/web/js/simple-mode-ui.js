// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure policy & layout rules for Simple Mode dialogs, feeds, menus and
// navigation guardrails (T-0978). Full Mode always keeps every control intact.

import { isSimpleMode } from "./ui-mode.js";

export function simpleModeActive(ctx = null, storage = undefined) {
  return isSimpleMode(ctx?.S?.session?.user, storage);
}

/**
 * Computes which fields of `openLaunchSession` appear at top level vs inside
 * the collapsible "Advanced" section, plus auxiliary buttons.
 */
export function launchDialogPlan({
  simpleMode = false,
  prefill = {},
  draftExtra = "",
  hasSelectedTask = false,
  startNeedsAttention = false,
  hasOnlineWorkers = false,
} = {}) {
  const hasPreferred = Array.isArray(prefill?.preferred_devices) && prefill.preferred_devices.length > 0;
  if (!simpleMode) {
    return {
      topKeys: ["type", "worker", "platform", "account", "model", "effort", "task", "start", "access", "preferred_devices", "prompt"],
      advancedKeys: ["title", "worktree", "cwd", "agent", "extra"],
      advancedOpen: Boolean(draftExtra || prefill?.cwd || prefill?.title),
      showPlatformExtras: true,
      showAutoResearch: true,
      showSafetyMore: true,
      showPreferredDevices: true,
    };
  }
  const taskAtTop = Boolean(prefill?.task || hasSelectedTask);
  const startAtTop = Boolean(prefill?.start || startNeedsAttention);
  const showPreferredDevices = Boolean(hasOnlineWorkers || hasPreferred);
  const topKeys = ["type", "worker", "platform", "account", "model"];
  if (taskAtTop) topKeys.push("task");
  if (startAtTop) topKeys.push("start");
  topKeys.push("prompt");

  const advancedKeys = [];
  if (!taskAtTop) advancedKeys.push("task");
  advancedKeys.push("effort");
  if (!startAtTop) advancedKeys.push("start");
  advancedKeys.push("access");
  if (showPreferredDevices) advancedKeys.push("preferred_devices");
  advancedKeys.push("title", "worktree", "cwd", "agent", "extra");

  return {
    topKeys,
    advancedKeys,
    advancedOpen: Boolean(draftExtra || prefill?.cwd || prefill?.title || hasPreferred),
    showPlatformExtras: false,
    showAutoResearch: false,
    showSafetyMore: false,
    showPreferredDevices,
  };
}

/** In Simple Mode, `openCreateUnit` defaults to the compact quick-create layout unless explicitly opted out. */
export function defaultCreateQuick(defaults = {}, simpleMode = false) {
  if (typeof defaults?.quick === "boolean") return defaults.quick;
  return Boolean(simpleMode || defaults?.type === "idea");
}

/** Visibility flags for Simple Home / MyBoard feed chrome based on 21-day telemetry. */
export function simpleFeedOptions(simpleMode = false) {
  const simple = Boolean(simpleMode);
  return {
    showAiSearch: true,
    showMarkReadBtn: !simple,
    showBulkAccept: !simple,
    showLinesLayout: !simple,
    hideEmptyComments: simple,
    hideEmptyAttachments: simple,
    showReduceSimilar: !simple,
  };
}

/** Visibility flags for Session Workspace & Sidebar composer/header controls. */
export function simpleSessionUiOptions(simpleMode = false, session = null) {
  const simple = Boolean(simpleMode);
  const hasRemoteWorker = Boolean(session?.remote_worker?.id);
  return {
    inlineAccessChip: !simple,
    showHeaderModeToggle: !simple,
    showSideChatMenuItem: !simple,
    showWorkerConfig: !simple || hasRemoteWorker,
  };
}

const SIMPLE_HIDDEN_UNIT_MENU_IDS = new Set(["auto-research-setup", "project-split"]);

export function filterUnitMenuItems(items = [], simpleMode = false) {
  const list = Array.isArray(items) ? items : [];
  if (!simpleMode) return list;
  return list.filter((item) => !item || !SIMPLE_HIDDEN_UNIT_MENU_IDS.has(item.id));
}

const SIMPLE_HIDDEN_PALETTE_IDS = new Set([
  "ideas",
  "plan",
  "tasks",
  "production",
  "distribution",
  "editor",
  "editor-open",
  "import",
  "export",
  "project-split",
  "project-merge",
]);

export function filterPaletteCommands(commands = [], simpleMode = false) {
  const list = Array.isArray(commands) ? commands : [];
  if (!simpleMode) return list;
  return list.filter((cmd) => {
    const id = String(cmd?.id || "");
    if (SIMPLE_HIDDEN_PALETTE_IDS.has(id)) return false;
    if (id.startsWith("preset:") || id.startsWith("layout-")) return false;
    return true;
  });
}

const SIMPLE_MOBILE_WORKSPACES = new Set(["home", "map", "execute", "assistant", "settings"]);

export function filterMobileMenuItems(items = [], simpleMode = false) {
  const list = Array.isArray(items) ? items : [];
  if (!simpleMode) return list;
  return list.filter((item) => SIMPLE_MOBILE_WORKSPACES.has(item?.workspace || item?.id));
}
