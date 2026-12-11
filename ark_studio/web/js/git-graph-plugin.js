// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Registration of the official Git Graph view.  It ships disabled: app.js
// calls registerGitGraphViewIfEnabled() on boot, and Settings › Plugins
// flips it with setGitGraphPluginEnabled().  Enabling adds the built-in view
// to the workbench layout like any other view; disabling removes the
// registration but keeps its stored slot (the shell simply shows nothing
// there, as for a disabled plugin).

import { t } from "./i18n.js";
import { registerBuiltinView, unregisterViewPlugin, registry } from "./plugin-host.js";
import { showView } from "./workbench.js";
import { createGitGraphPanel } from "./git-graph-view.js";
import { GIT_GRAPH_VIEW_ID, isGitGraphEnabled, setGitGraphEnabled } from "./git-graph-model.js";

let panel = null;

function gitGraphPanel() {
  panel ||= createGitGraphPanel();
  return panel;
}

export function isGitGraphViewRegistered() {
  return registry.has(GIT_GRAPH_VIEW_ID);
}

export function registerGitGraphView(ctx = null) {
  if (isGitGraphViewRegistered()) return;
  const view = gitGraphPanel();
  registerBuiltinView(GIT_GRAPH_VIEW_ID, {
    mount: (container) => container.appendChild(view.el),
    update: (state) => { if (state.reason === "show") view.shown(); },
  }, {
    applies: (state) => !["settings", "chat"].includes(state.tab),
    actions: () => [{ icon: "refresh", title: t("action.refresh"), onClick: () => view.refresh(true) }],
  });
}

export function unregisterGitGraphView() {
  if (isGitGraphViewRegistered()) unregisterViewPlugin(GIT_GRAPH_VIEW_ID);
}

/** Boot: register only when this browser enabled it. */
export function registerGitGraphViewIfEnabled(ctx = null) {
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
