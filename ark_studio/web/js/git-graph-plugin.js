// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Registration of the official Git Graph view and its `resource/context`
// plugin contribution (T-0559 / T-1017).  It ships disabled: app.js calls
// registerGitGraphViewIfEnabled() on boot, and Settings › Plugins flips it
// with setGitGraphPluginEnabled().  Enabling adds the built-in view to the
// workbench layout and registers the "Open in Git Graph" resource context
// menu entry inside a reversible Cordis PluginScope; disabling disposes the
// scope and removes the view with zero residue.

import { t } from "./i18n.js";
import { registerBuiltinView, unregisterViewPlugin, registry } from "./plugin-host.js";
import { pluginRegistry } from "./plugin-core.js";
import {
  OFFICIAL_PLUGINS_CHANGED,
  PLUGIN_CONFIG_CHANGED,
  getOfficialPluginSchema,
  resolvePluginConfig,
} from "./plugin-configs.js";
import { showView, isViewDisplayed, shellActive } from "./workbench.js";
import { createGitGraphPanel } from "./git-graph-view.js";
import { GIT_GRAPH_VIEW_ID, isGitGraphEnabled, setGitGraphEnabled } from "./git-graph-model.js";

export const GIT_GRAPH_PLUGIN_ID = "git-graph";
export const GIT_GRAPH_OPEN_RESOURCE_CMD = "gitgraph.openResource";
export const GIT_GRAPH_RESOURCE_WHEN = "resourceKind == 'repository' || resourceKind == 'task_space'";

let panel = null;
let activeScope = null;
let configWired = false;
let stateWired = false;
let lastHostCtx = null;

function gitGraphConfig() {
  return resolvePluginConfig(GIT_GRAPH_PLUGIN_ID, getOfficialPluginSchema(GIT_GRAPH_PLUGIN_ID));
}

function wireGitGraphConfig() {
  if (configWired || typeof window === "undefined") return;
  configWired = true;
  window.addEventListener(PLUGIN_CONFIG_CHANGED, (event) => {
    if (event?.detail?.pluginId !== GIT_GRAPH_PLUGIN_ID || !panel) return;
    const prev = panel;
    const parent = prev.el?.parentElement || null;
    const cfg = gitGraphConfig();
    if (parent) {
      panel = createGitGraphPanel({
        limit: cfg.defaultCommitLimit,
        initialShowRemotes: cfg.showRemoteBranches,
      });
      parent.replaceChild(panel.el, prev.el);
      prev.destroy?.();
      if (isViewDisplayed(GIT_GRAPH_VIEW_ID)) panel.shown?.();
    } else {
      prev.destroy?.();
      panel = null;
    }
  });
}

function gitGraphPanel() {
  wireGitGraphConfig();
  if (!panel) {
    const cfg = gitGraphConfig();
    panel = createGitGraphPanel({
      limit: cfg.defaultCommitLimit,
      initialShowRemotes: cfg.showRemoteBranches,
    });
  }
  return panel;
}

export function isGitGraphViewRegistered() {
  return registry.has(GIT_GRAPH_VIEW_ID);
}

/**
 * Open Git Graph (workbench panel when active, or full-screen modal fallback)
 * and focus the clicked repository (`repoKey` / `path`) and device (`hostId`).
 */
export function openGitGraphForResource(payload = null) {
  const view = gitGraphPanel();
  const target = {
    repoKey: String(payload?.repoKey || payload?.resource?.setup_key || ""),
    path: String(payload?.path || payload?.resource?.path || ""),
    hostId: payload?.hostId !== undefined && payload?.hostId !== null ? String(payload.hostId) : "",
  };
  view.focusRepo(target);
  if (shellActive() && isGitGraphViewRegistered()) {
    showView(GIT_GRAPH_VIEW_ID, true);
    if (!isViewDisplayed(GIT_GRAPH_VIEW_ID)) view.openFullscreen();
  } else {
    view.openFullscreen();
  }
  return view;
}

/**
 * Register or dispose the official Git Graph command + `resource/context` menu
 * contribution on a Cordis plugin registry.
 */
export function syncGitGraphMenuContributions({
  pluginReg = pluginRegistry,
  enabled = isGitGraphEnabled(),
  onOpen = openGitGraphForResource,
  translate = t,
} = {}) {
  const isDefault = pluginReg === pluginRegistry;
  if (isDefault && activeScope) {
    activeScope.dispose();
    activeScope = null;
  }
  if (!enabled) return null;
  const scope = pluginReg.createScope(GIT_GRAPH_PLUGIN_ID);
  scope.registerCommand({
    id: GIT_GRAPH_OPEN_RESOURCE_CMD,
    title: translate("gitgraph.open_in_git_graph"),
    icon: "git",
    category: translate("gitgraph.title"),
    handler: (payload) => onOpen(payload),
  });
  scope.registerMenu("resource/context", {
    command: GIT_GRAPH_OPEN_RESOURCE_CMD,
    when: GIT_GRAPH_RESOURCE_WHEN,
    group: "navigation@1",
    title: translate("gitgraph.open_in_git_graph"),
    icon: "git",
  });
  if (isDefault) activeScope = scope;
  return scope;
}

export function registerGitGraphView(ctx = null) {
  if (!isGitGraphViewRegistered()) {
    gitGraphPanel();
    registerBuiltinView(GIT_GRAPH_VIEW_ID, {
      mount: (container) => container.appendChild(gitGraphPanel().el),
      update: (state) => { if (state.reason === "show") gitGraphPanel().shown(); },
    }, {
      applies: (state) => !["settings", "chat"].includes(state.tab),
      actions: () => [{ icon: "refresh", title: t("action.refresh"), onClick: () => gitGraphPanel().refresh(true) }],
    });
  }
  syncGitGraphMenuContributions({ enabled: true });
}

export function unregisterGitGraphView() {
  syncGitGraphMenuContributions({ enabled: false });
  if (isGitGraphViewRegistered()) unregisterViewPlugin(GIT_GRAPH_VIEW_ID);
}

/** Boot: register only when enabled, and react to account/cross-tab toggle sync. */
export function registerGitGraphViewIfEnabled(ctx = null) {
  lastHostCtx = ctx || lastHostCtx;
  if (!stateWired && typeof window !== "undefined" && typeof window.addEventListener === "function") {
    stateWired = true;
    window.addEventListener(OFFICIAL_PLUGINS_CHANGED, () => {
      if (isGitGraphEnabled()) registerGitGraphView(lastHostCtx);
      else unregisterGitGraphView();
    });
  }
  if (isGitGraphEnabled()) registerGitGraphView(ctx);
}

/** Settings › Plugins toggle.  Persists per browser and places the view. */
export function setGitGraphPluginEnabled(ctx, on) {
  setGitGraphEnabled(Boolean(on));
  if (on) {
    registerGitGraphView(ctx);
    showView(GIT_GRAPH_VIEW_ID, true);
  } else {
    unregisterGitGraphView();
  }
  return Boolean(on);
}
