// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unified dynamic Home widget registry facade (T-1008):
// Exposes registerHomeWidget / unregisterHomeWidget / listHomeWidgets across
// single-project Home and Global Board ("All unified"), emits a browser-level
// HOME_WIDGETS_CHANGED event on catalog mutations, resolves localized widget
// titles, and normalizes custom widget mount/destroy lifecycles.
import {
  HOME_WIDGET_SCOPES,
  PLUGIN_HOME_WIDGET_ID_RE,
  clearCustomHomeWidgets,
  homeLayoutWidget,
  isHomeWidgetInScope,
  isPluginHomeWidgetId,
  listHomeWidgets,
  onHomeWidgetsChanged,
  registerHomeWidget as registerModelWidget,
  unregisterHomeWidget as unregisterModelWidget,
} from "./home-layout-model.js";

export const HOME_WIDGETS_CHANGED = "ark:home-widgets-changed";

export {
  HOME_WIDGET_SCOPES,
  PLUGIN_HOME_WIDGET_ID_RE,
  clearCustomHomeWidgets,
  homeLayoutWidget,
  isHomeWidgetInScope,
  isPluginHomeWidgetId,
  listHomeWidgets,
  onHomeWidgetsChanged,
};

function emitChanged(detail) {
  try {
    if (typeof window !== "undefined" && typeof window.dispatchEvent === "function" && typeof CustomEvent === "function") {
      window.dispatchEvent(new CustomEvent(HOME_WIDGETS_CHANGED, { detail }));
    }
  } catch { /* ignore in non-DOM test runtimes */ }
}

onHomeWidgetsChanged((detail) => emitChanged(detail));

export function registerHomeWidget(spec) {
  return registerModelWidget(spec);
}

export function unregisterHomeWidget(id) {
  return unregisterModelWidget(id);
}

/** Resolve the localized display title for a built-in or custom/plugin widget. */
export function homeWidgetDisplayTitle(def, { lang = "en", translate = (k) => k } = {}) {
  if (!def) return "";
  if (def.labelKey) return translate(def.labelKey);
  const titles = def.titles && typeof def.titles === "object" ? def.titles : {};
  const base = String(lang || "en").split("-")[0];
  return titles[lang] || titles[base] || titles.en || def.title || Object.values(titles)[0] || def.id || "";
}

/** Mount a custom/plugin widget's builder and normalize its optional destroy hook. */
export function mountCustomHomeWidget(def, { ctx = null, boardScope = "project" } = {}) {
  if (!def || typeof def.build !== "function") return null;
  let built = null;
  try {
    built = def.build(ctx, { id: def.id, scope: boardScope, def });
  } catch (err) {
    console.error("[ark home-widget]", def.id, err);
    return null;
  }
  if (!built) return null;
  if (built && typeof built === "object" && "element" in built) {
    return built.element ? { element: built.element, destroy: typeof built.destroy === "function" ? built.destroy : null } : null;
  }
  return { element: built, destroy: null };
}
