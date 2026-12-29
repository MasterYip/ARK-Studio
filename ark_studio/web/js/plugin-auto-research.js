// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Official built-in Auto-Research (RRSI) Cordis plugin (T-1127 / D-0962).
//
// ENABLED by default (zero regression for existing users). Toggling OFF in
// Settings › Plugins only disposes UI entry points and prevents launching new
// runs from the UI; it never deletes SQLite runs or disables backend safety checks.

import { t } from "./i18n.js";
import { pluginRegistry } from "./plugin-core.js";
import {
  AUTO_RESEARCH_PLUGIN_ID,
  getOfficialPluginSchema,
  resolvePluginConfig,
} from "./plugin-configs.js";
import {
  autoResearchLaunchAction,
  buildAutoResearchStrip,
  buildSessionAutoResearchStrip,
  buildSessionModeSelect,
  openAutoResearchSetupModal,
} from "./auto-research-ui.js";

export { AUTO_RESEARCH_PLUGIN_ID };
export const AUTO_RESEARCH_ENABLED_KEY = "ark.plugins.official.auto-research";
export const AUTO_RESEARCH_SETUP_CMD = "auto-research.setup";
export const AUTO_RESEARCH_UNIT_WHEN = "!crossProject && unitType in ['task', 'experiment']";

let activeScope = null;
let autoResearchHostCtx = null;

function storageOf(storage) {
  if (storage) return storage;
  try { return typeof localStorage !== "undefined" ? localStorage : null; } catch { return null; }
}

/** Whether the official Auto-Research (RRSI) plugin is enabled in this browser (default true). */
export function isAutoResearchEnabled(storage = null) {
  const store = storageOf(storage);
  if (!store) return true;
  try {
    const raw = store.getItem(AUTO_RESEARCH_ENABLED_KEY);
    return raw !== "0" && raw !== "false";
  } catch {
    return true;
  }
}

/** Persist the per-browser enable flag (removing the key when returning to default true). */
export function setAutoResearchEnabled(on, storage = null) {
  const enabled = Boolean(on);
  const store = storageOf(storage);
  if (!store) return enabled;
  try {
    if (enabled) store.removeItem(AUTO_RESEARCH_ENABLED_KEY);
    else store.setItem(AUTO_RESEARCH_ENABLED_KEY, "0");
  } catch { /* storage disabled */ }
  return enabled;
}

/**
 * Resolve normalized account-synced default parameters for new RRSI runs.
 * Existing open modals and persisted SQLite runs are never overwritten by
 * `PLUGIN_CONFIG_CHANGED`; `auto-research-setup-modal.js` reads these only on open.
 */
export function getAutoResearchDefaults(storage = undefined) {
  return resolvePluginConfig(
    AUTO_RESEARCH_PLUGIN_ID,
    getOfficialPluginSchema(AUTO_RESEARCH_PLUGIN_ID),
    storage,
  );
}

function resolveTargetUnit(ctx, unitArg) {
  if (unitArg && typeof unitArg === "object") return unitArg;
  const S = ctx?.S || {};
  return S.detail || (S.units || []).find((u) => u.id === S.selectedId) || null;
}

/**
 * Register or dispose all Auto-Research (RRSI) UI extensions inside a single
 * reversible Cordis `PluginScope`.
 */
export function syncAutoResearchPlugin(ctx, { registry = pluginRegistry, storage = null } = {}) {
  const isDefault = registry === pluginRegistry;
  if (isDefault) {
    autoResearchHostCtx = ctx || autoResearchHostCtx;
    if (activeScope) {
      activeScope.dispose();
      activeScope = null;
    }
  }
  if (!isAutoResearchEnabled(storage)) return null;

  const hostCtx = () => ctx || autoResearchHostCtx;
  const scope = registry.createScope(AUTO_RESEARCH_PLUGIN_ID);

  scope.registerCommand({
    id: AUTO_RESEARCH_SETUP_CMD,
    title: t("auto_research.menu.enable"),
    icon: "activity",
    category: t("plugins.auto_research.category"),
    when: "unitType in ['task', 'experiment']",
    handler: (unitArg) => {
      const c = hostCtx();
      const target = resolveTargetUnit(c, unitArg);
      if (!target || (target.type !== "task" && target.type !== "experiment")) return false;
      openAutoResearchSetupModal(c, target);
      return true;
    },
  });

  scope.registerMenu("node/context", {
    id: "auto-research-setup",
    command: AUTO_RESEARCH_SETUP_CMD,
    when: AUTO_RESEARCH_UNIT_WHEN,
    group: "research@20",
    title: t("auto_research.menu.enable"),
    icon: "activity",
    handler: (unitPayload) => {
      const c = hostCtx();
      if (!unitPayload || (unitPayload.type !== "task" && unitPayload.type !== "experiment")) return false;
      openAutoResearchSetupModal(c, unitPayload);
      return true;
    },
  });

  scope.registerSlot({
    id: "auto-research.inspector",
    target: "inspector.body",
    mode: "before",
    bare: true,
    when: "unitType in ['task', 'experiment']",
    render: ({ ctx: renderCtx, unit }) => buildAutoResearchStrip(renderCtx || hostCtx(), unit),
  });

  scope.registerSlot({
    id: "auto-research.composerMode",
    target: "session/composerMode",
    mode: "after",
    bare: true,
    render: ({ ctx: renderCtx, session, opts }) => buildSessionModeSelect(renderCtx || hostCtx(), session, opts),
  });

  scope.registerSlot({
    id: "auto-research.sessionDetails",
    target: "session/details",
    mode: "after",
    bare: true,
    render: ({ ctx: renderCtx, session }) => buildSessionAutoResearchStrip(renderCtx || hostCtx(), session),
  });

  scope.registerSlot({
    id: "auto-research.launchAction",
    target: "tasks/launchAction",
    mode: "after",
    bare: true,
    render: ({ ctx: renderCtx, getTask }) => autoResearchLaunchAction(renderCtx || hostCtx(), getTask),
  });

  if (isDefault) activeScope = scope;
  return scope;
}
