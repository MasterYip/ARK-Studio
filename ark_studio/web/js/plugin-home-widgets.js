// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Plugin Home dashboard widget bridge (T-1008):
// Connects Manifest v2 `contributes.homeWidgets` to the unified dynamic Home
// widget registry (`home-widget-registry.js`), mounting each plugin widget
// inside a sandboxed `plugin-frame.html` iframe with reversible Cordis scope
// disposal and automatic iframe cleanup on hide/unregister/board teardown.
import { h } from "./dom.js";
import { registerHomeWidget } from "./home-widget-registry.js";

const WIDGET_MIN_HEIGHT = 112;
const WIDGET_MAX_HEIGHT = 960;
let widgetMountSeq = 0;

export function pluginHomeWidgetId(pluginId, widgetId) {
  return `plugin:${String(pluginId || "").trim()}:${String(widgetId || "").trim()}`;
}

function clampWidgetHeight(height) {
  const n = Number(height);
  if (!Number.isFinite(n)) return 0;
  return Math.max(WIDGET_MIN_HEIGHT, Math.min(WIDGET_MAX_HEIGHT, Math.round(n)));
}

/**
 * Register all `contributes.homeWidgets` entries of an enabled user plugin into
 * the unified Home widget registry and bind cleanup to its Cordis PluginScope.
 */
export function registerPluginHomeWidgets(item, scope, { mountPluginFrame, resolvePluginEntryHtml, safely } = {}) {
  const pid = String(item?.manifest?.id || "").trim();
  const list = Array.isArray(item?.manifest?.contributes?.homeWidgets) ? item.manifest.contributes.homeWidgets : [];
  if (!pid || !list.length || !scope) return [];
  const registered = [];
  for (const hw of list) {
    if (!hw?.id) continue;
    const fullId = pluginHomeWidgetId(pid, hw.id);
    const activeMounts = new Set();
    const unregister = registerHomeWidget({
      id: fullId,
      source: "plugin",
      pluginId: pid,
      pluginName: item.manifest.name || pid,
      title: hw.title || "",
      titles: hw.titles || {},
      icon: hw.icon || item.manifest.icon || "puzzle",
      defaultW: hw.defaultW,
      defaultH: hw.defaultH,
      minW: hw.minW,
      maxW: hw.maxW,
      minH: hw.minH,
      maxH: hw.maxH,
      minPxWidth: hw.minPxWidth,
      heightMode: hw.heightMode || "scroll",
      scopes: Array.isArray(hw.scopes) && hw.scopes.length ? hw.scopes : ["project"],
      when: hw.when || "",
      defaultHidden: true,
      build: (_ctx, info = {}) => {
        const html = resolvePluginEntryHtml ? resolvePluginEntryHtml(item, hw.entry) : (item.html || "");
        if (!html || typeof mountPluginFrame !== "function") return null;
        const mountId = ++widgetMountSeq;
        const frameKey = `hw:${pid}:${hw.id}:${mountId}`;
        const host = h("div", {
          class: `plugin-home-widget-host${hw.heightMode === "flow" ? " is-flow" : ""}`,
          dataset: { pluginId: pid, pluginHomeWidget: hw.id, boardScope: info.scope || "project" },
        });
        const ctl = mountPluginFrame(host, item, {
          frameKey,
          html,
          location: "main",
          showGrantBar: false,
          isStandalone: true,
          extraState: {
            visible: true,
            homeWidget: { id: hw.id, fullId, scope: info.scope || "project" },
          },
          onResize: (height) => {
            if (hw.heightMode !== "flow") return;
            const px = clampWidgetHeight(height);
            if (px > 0) ctl.frame.style.height = `${px}px`;
          },
        });
        ctl.frame.classList.add("plugin-home-widget-frame");
        let disposed = false;
        const destroy = () => {
          if (disposed) return;
          disposed = true;
          activeMounts.delete(destroy);
          if (typeof safely === "function") safely(() => ctl.unmount());
          else ctl.unmount();
          host.remove();
        };
        activeMounts.add(destroy);
        return { element: host, destroy };
      },
    });
    scope.onDispose(() => {
      for (const fn of [...activeMounts]) fn();
      activeMounts.clear();
      unregister();
    });
    registered.push(fullId);
  }
  return registered;
}
