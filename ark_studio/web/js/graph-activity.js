// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Activity mode of the Force graph (2D and 3D): the toolbar's Activity menu
// and the per-node opacities the GraphView draws with.  Loaded on demand by
// graph.js (_loadActivity) for graphs of project units; the opacity model is
// graph-activity-model.js.
//
// Opacities are computed once per change (data, settings, server activity,
// agent presence, and once a minute as time passes), never per frame:
// prepare() recomputes only when something changed and the draw code reads
// the cached map.
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { loadActivityData } from "./activity-data.js";
import { currentUsername } from "./users.js";
import { presenceStore } from "./presence-ui.js";
import {
  DAY_SLIDER_STEPS, DEFAULT_IGNORED_TAG_PREFIXES, MIN_OPACITY, activityIgnoreTagsParam, computeActivityAlphas,
  edgeActivityAlpha, focusAlpha, loadActivitySettings, daysToSlider, mixAlpha, normalizeActivitySettings,
  quantizeAlpha, saveActivitySettings, sliderToDays,
} from "./graph-activity-model.js";

const FADE_MS = 280;
const TICK_MS = 60000;
const FETCH_DELAY_MS = 600;

export function attachActivity(view) {
  const storage = globalThis.localStorage;
  const user = currentUsername();
  let settings = loadActivitySettings(storage, user);
  let mix = settings.on ? 1 : 0;
  let alphas = new Map();
  let stale = true;
  let gen = 0;
  let data = null; // the last /api/graph/activity reply
  let fetchedFor = ""; // days|data generation of that reply
  let fetchTimer = 0;
  let fadeFrame = 0;
  let destroyed = false;

  const menu = h("div", { class: "graph-edge-filter graph-activity-menu hidden", role: "dialog", "aria-label": t("graph.activity.title") });
  view.host.appendChild(menu);
  const button = () => view.activityBtn;

  const redraw = () => { if (!destroyed) view._draw(); };

  const liveUnits = () => {
    if (!settings.live) return null;
    let model;
    try { model = presenceStore.enabled() ? presenceStore.model() : null; } catch { model = null; }
    if (!model?.entries?.size) return null;
    const out = new Set();
    for (const entry of model.entries.values()) {
      if (entry.leaving) continue;
      if (entry.unit != null) out.add(String(entry.unit));
      if (entry.uid) out.add(String(entry.uid));
    }
    // Presence can name a unit by uid: map those to node ids.
    if (out.size) for (const node of view.nodes || []) if (node.uid && out.has(String(node.uid))) out.add(String(node.id));
    return out;
  };

  const recompute = () => {
    alphas = computeActivityAlphas(view.nodes || [], data, settings, Date.now(), liveUnits());
    stale = false;
    gen += 1;
  };

  // A new node, link, timestamp or tag-exclusion filter asks the server again.
  const fetchKey = () => {
    let latest = "";
    for (const node of view.nodes || []) {
      const at = String(node.updated_at || "");
      if (at > latest) latest = at;
    }
    return `${settings.days}|${activityIgnoreTagsParam(settings)}|${view._dataGen || 0}|${(view.nodes || []).length}|${latest}`;
  };

  const scheduleFetch = (delay = FETCH_DELAY_MS) => {
    if (destroyed || !settings.on || fetchTimer) return;
    fetchTimer = setTimeout(async () => {
      fetchTimer = 0;
      if (destroyed || !settings.on) return;
      const key = fetchKey();
      if (key === fetchedFor) return;
      try {
        // Shared with the other graphs and the filter rail (activity-data.js):
        // the first reply may come from that cache, later ones (the nodes
        // changed) are fresh.
        const load = view.opts.loadActivityData || loadActivityData;
        const ignoreTags = activityIgnoreTagsParam(settings);
        const prevParts = fetchedFor ? fetchedFor.split("|") : [];
        const sameQuery = prevParts[0] === String(settings.days) && prevParts[1] === ignoreTags;
        const reply = await load(settings.days, { fresh: Boolean(fetchedFor) && sameQuery, ignoreTags });
        if (destroyed) return;
        data = reply && typeof reply === "object" ? reply : null;
        fetchedFor = key;
        stale = true;
        redraw();
      } catch { /* offline: updated_at still drives the mode */ }
    }, delay);
  };

  const syncButton = () => {
    const btn = button();
    if (!btn) return;
    btn.classList.toggle("on", settings.on);
    btn.setAttribute("aria-pressed", String(settings.on));
  };

  const animateTo = (target) => {
    if (fadeFrame) cancelAnimationFrame(fadeFrame);
    const reduced = Boolean(globalThis.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches);
    const from = mix;
    if (reduced || from === target) { mix = target; redraw(); return; }
    const start = performance.now();
    const step = (now) => {
      fadeFrame = 0;
      if (destroyed) return;
      const k = Math.min(1, (now - start) / FADE_MS);
      mix = from + (target - from) * (1 - (1 - k) ** 2);
      redraw();
      if (k < 1) fadeFrame = requestAnimationFrame(step);
    };
    fadeFrame = requestAnimationFrame(step);
  };

  const update = (patch) => {
    const before = settings;
    settings = normalizeActivitySettings({ ...settings, ...patch });
    saveActivitySettings(storage, user, settings);
    // The filter rail's Time > Activity mode scores with these settings too.
    try { globalThis.dispatchEvent?.(new CustomEvent("ark:activity-settings")); } catch { /* non-browser */ }
    stale = true;
    syncButton();
    if (settings.on !== before.on) animateTo(settings.on ? 1 : 0);
    else redraw();
    // The fetch key holds the days: a new window (also one previewed while
    // dragging) asks the server, anything else is a no-op there.
    if (settings.on) scheduleFetch(0);
    renderMenu();
  };

  const select = (value, options, onChange) => h("select", {
    class: "input graph-activity-select",
    onchange: (event) => onChange(event.target.value),
  }, options.map(([v, label]) => h("option", { value: String(v), selected: String(v) === String(value) ? true : undefined }, label)));

  const dayText = (n) => t(n === 1 ? "graph.activity.day_one" : "graph.activity.day_n", { n });

  const field = (label, control) => h("label", { class: "graph-edge-filter-primary graph-activity-field" }, h("span", null, label), control);

  function renderMenu() {
    if (menu.classList.contains("hidden")) return;
    clear(menu);
    const exp = settings.curve === "exp";
    const minValue = h("em", null, `${Math.round(settings.min * 100)}%`);
    const daysLabel = t(exp ? "graph.activity.days_exp" : "graph.activity.days_window");
    const daysValue = h("em", { class: "graph-activity-days" }, dayText(settings.days));
    menu.append(...[
      h("div", { class: "graph-edge-filter-head" },
        h("b", null, t("graph.activity.button")),
        h("button", { class: "icon-btn", type: "button", title: t("action.close"), onclick: () => toggleMenu(false) }, icon("x", "sm"))),
      h("label", { class: "graph-edge-filter-row all" },
        h("input", { type: "checkbox", checked: settings.on ? true : undefined, "data-activity-on": "", onchange: (event) => update({ on: event.target.checked }) }),
        h("span", null, t("graph.activity.on"))),
      field(t("graph.activity.source"), select(settings.source, [
        ["last", t("graph.activity.source_last")], ["count", t("graph.activity.source_count")],
      ], (source) => update({ source }))),
      field(t("graph.activity.curve"), select(settings.curve, [
        ["exp", t("graph.activity.curve_exp")], ["linear", t("graph.activity.curve_linear")], ["step", t("graph.activity.curve_step")],
      ], (curve) => update({ curve }))),
      h("label", { class: "graph-edge-filter-primary graph-activity-field" },
        h("span", null, daysLabel),
        h("input", {
          type: "range", min: 0, max: DAY_SLIDER_STEPS, step: 1, value: daysToSlider(settings.days),
          "aria-label": daysLabel, "aria-valuetext": dayText(settings.days), "data-activity-days": "",
          // Log scale, live preview while dragging; saved (and the count
          // window fetched) on release.
          oninput: (event) => {
            const days = sliderToDays(event.target.value);
            event.target.setAttribute("aria-valuetext", dayText(days));
            daysValue.textContent = dayText(days);
            if (days === settings.days) return;
            settings = normalizeActivitySettings({ ...settings, days });
            stale = true;
            redraw();
          },
          onchange: (event) => update({ days: sliderToDays(event.target.value) }),
        }),
        daysValue),
      h("label", { class: "graph-edge-filter-primary graph-activity-field" },
        h("span", null, t("graph.activity.min")),
        h("input", {
          type: "range", min: MIN_OPACITY.min, max: MIN_OPACITY.max, step: MIN_OPACITY.step, value: settings.min,
          "aria-label": t("graph.activity.min"),
          // Live preview while dragging; saved on release.
          oninput: (event) => {
            settings = normalizeActivitySettings({ ...settings, min: Number(event.target.value) });
            minValue.textContent = `${Math.round(settings.min * 100)}%`;
            stale = true;
            redraw();
          },
          onchange: (event) => update({ min: Number(event.target.value) }),
        }),
        minValue),
      h("label", { class: "graph-edge-filter-row" },
        h("input", { type: "checkbox", checked: settings.live ? true : undefined, onchange: (event) => update({ live: event.target.checked }) }),
        h("span", { class: "graph-activity-live" }, t("graph.activity.live"))),
      h("label", { class: "graph-edge-filter-row" },
        h("input", {
          type: "checkbox", checked: settings.ignoreMetaTags ? true : undefined,
          "data-activity-ignore-meta": "",
          onchange: (event) => update({ ignoreMetaTags: event.target.checked }),
        }),
        h("span", { class: "graph-activity-live" }, t("graph.activity.ignore_meta_tags"))),
      settings.ignoreMetaTags ? h("label", { class: "graph-edge-filter-primary graph-activity-field" },
        h("span", null, t("graph.activity.ignore_prefixes")),
        h("input", {
          type: "text", class: "input graph-activity-input",
          value: settings.ignoredTagPrefixes || "",
          placeholder: DEFAULT_IGNORED_TAG_PREFIXES,
          "aria-label": t("graph.activity.ignore_prefixes"),
          "data-activity-ignore-prefixes": "",
          onchange: (event) => update({ ignoredTagPrefixes: event.target.value }),
          onkeydown: (event) => { if (event.key === "Enter") { event.preventDefault(); update({ ignoredTagPrefixes: event.target.value }); } },
        })) : null,
      h("div", { class: "graph-edge-filter-note" }, t("graph.activity.note")),
    ].filter(Boolean));
  }

  function toggleMenu(force = null) {
    const show = force === null ? menu.classList.contains("hidden") : Boolean(force);
    if (show && view.layout !== "force") return;
    if (show) view._toggleEdgeFilter?.(false);
    menu.classList.toggle("hidden", !show);
    if (show && view.tools) menu.style.top = `${view.tools.offsetTop + view.tools.offsetHeight + 6}px`;
    button()?.setAttribute("aria-expanded", String(show));
    renderMenu();
  }

  const outside = (event) => {
    if (menu.classList.contains("hidden")) return;
    if (menu.contains(event.target) || button()?.contains(event.target)) return;
    toggleMenu(false);
  };
  document.addEventListener("pointerdown", outside, true);
  const unsubscribe = presenceStore.subscribe?.(() => {
    if (!settings.on || !settings.live) return;
    stale = true;
    redraw();
  }) || (() => {});
  const ticker = setInterval(() => {
    if (!settings.on) return;
    stale = true;
    redraw();
  }, TICK_MS);

  syncButton();
  if (settings.on) scheduleFetch(0);

  return {
    get settings() { return settings; },
    toggleMenu,
    /** True when the current frame should draw with activity opacities. */
    prepare() {
      if (destroyed || view.layout !== "force" || mix <= 0) return false;
      if (stale) recompute();
      return true;
    },
    /** A node's opacity (focus overrides and the on/off fade applied). */
    nodeAlpha(node, focus) {
      return mixAlpha(focusAlpha(alphas.get(node.id) ?? 1, focus), mix);
    },
    /** A link's opacity: its more active end, in 0.05 steps. */
    edgeAlpha(a, b) {
      return quantizeAlpha(mixAlpha(edgeActivityAlpha(alphas.get(a.id) ?? 1, alphas.get(b.id) ?? 1), mix));
    },
    /** Part of the scene-tile signature (graph.js _sceneSignature). */
    signature() { return mix > 0 && view.layout === "force" ? `${gen}:${stale ? 1 : 0}:${mix.toFixed(3)}` : ""; },
    /** The view's nodes changed (setData, a patched node, live sync). */
    dataChanged() {
      stale = true;
      if (settings.on) scheduleFetch();
    },
    /** The layout changed: the menu belongs to Force only. */
    layoutChanged() {
      const force = view.layout === "force";
      button()?.classList.toggle("hidden", !force);
      if (!force) toggleMenu(false);
    },
    destroy() {
      destroyed = true;
      clearTimeout(fetchTimer);
      clearInterval(ticker);
      if (fadeFrame) cancelAnimationFrame(fadeFrame);
      document.removeEventListener("pointerdown", outside, true);
      unsubscribe();
      menu.remove();
    },
  };
}
