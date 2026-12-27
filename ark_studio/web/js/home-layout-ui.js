// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home layout UI (T-0865 / T-0873 / T-1052): dual-column Settings › Appearance
// panel & Simple Mode dialog featuring a live 12-column wireframe preview plus
// compact spatial toggle chips (Above feed / Below feed / System fixed) and
// a one-click jump into Home's free-form drag/resize editor.
import { h } from "./dom.js";
import { t, getLang } from "./i18n.js";
import { homeWidgetDisplayTitle } from "./home-widget-registry.js";
import { icon } from "./icons.js";
import { openModal } from "./components.js";
import { homeLayoutFor, saveHomeLayout } from "./profile.js";
import { isSimpleMode } from "./ui-mode.js";
import {
  HOME_LAYOUT_PRESET_IDS, activePreset, applyHomeLayoutOrder, defaultHomeLayout,
  homeLayoutWidget, homeWidgetZone, isWidgetVisible, listHomeWidgets,
  normalizeHomeLayout, presetHomeLayout, setWidgetVisible,
} from "./home-layout-model.js";

/** Readable width share label replacing raw "w×h" grid coordinates (T-1052). */
export function widgetSpanLabel(w) {
  const n = Number(w) || 0;
  if (n >= 12) return t("home.layout.span_full");
  if (n === 6) return t("home.layout.span_half");
  if (n === 4) return t("home.layout.span_third");
  if (n === 3) return t("home.layout.span_quarter");
  return t("home.layout.span_cols", { w: Math.max(1, n) });
}

/** Apply a layout to the built Home DOM: order each container and hide hidden blocks. */
export function applyHomeLayout(root, layout, mode = "full") {
  if (!root) return root;
  const normalized = normalizeHomeLayout(layout);
  const containers = [];
  const blocks = [];
  const visit = (el) => {
    if (!el) return;
    if (el.dataset?.homeContainer || el.getAttribute?.("data-home-container")) containers.push(el);
    if (el.dataset?.homeBlock || el.getAttribute?.("data-home-block")) blocks.push(el);
    for (const child of Array.from(el.children || [])) visit(child);
  };
  visit(root);
  for (const container of containers) {
    applyHomeLayoutOrder(container, normalized);
    if ((container.dataset?.homeContainer || container.getAttribute?.("data-home-container")) === "top") {
      const shown = Array.from(container.children || []).filter((el) => {
        const id = el.dataset?.homeBlock || el.getAttribute?.("data-home-block");
        return id && isWidgetVisible(normalized, id);
      }).length;
      container.classList?.toggle("is-layout-single", shown === 1);
    }
  }
  for (const el of blocks) {
    const id = el.dataset?.homeBlock || el.getAttribute?.("data-home-block");
    if (!id || id === "feed") continue;
    if (!isWidgetVisible(normalized, id)) {
      el.hidden = true;
    } else if (id === "starter") {
      el.hidden = Boolean(el.classList?.contains?.("collapsed"));
    } else if (id === "pulse" && mode === "simple") {
      // Simple Mode hero toggle controls the pulse drawer; keep its current hidden state.
    } else {
      el.hidden = false;
    }
  }
  return root;
}

/** Pack preview wireframe blocks into rows with zero horizontal overlaps. */
export function packPreviewRows(rects) {
  const sorted = [...rects].sort((a, b) => (a.y - b.y) || (a.x - b.x));
  const occupied = [];
  const yFloor = new Map();
  let lastY = null;
  let bandRow = 0;
  return sorted.map((r) => {
    const start = Math.min(11, Math.max(0, Number(r.x) || 0));
    const span = Math.min(12 - start, Math.max(1, Number(r.w) || 4));
    const end = start + span;
    if (lastY === null) lastY = r.y;
    else if (r.y !== lastY) { bandRow = occupied.length; lastY = r.y; }
    const baseRow = yFloor.has(r.y) ? yFloor.get(r.y) : bandRow;
    yFloor.set(r.y, baseRow);
    let row = baseRow;
    while (occupied[row]?.some(([s, e]) => start < e && end > s)) row += 1;
    if (!occupied[row]) occupied[row] = [];
    occupied[row].push([start, end]);
    return { ...r, x: start, w: span, rowStart: row + 1 };
  });
}

function buildHomeLayoutEditor(ctx, { status = null, onChange = null, onSaved = null, debounceMs = 300, showHomeJump = false } = {}) {
  let layout = normalizeHomeLayout(homeLayoutFor());
  let timer = 0;
  const presets = h("div", { class: "home-layout-presets", role: "group", "aria-label": t("home.layout.presets") });
  const counter = h("span", { class: "home-layout-counter muted", dataset: { homeLayoutCount: "1" } });
  const jumpBtn = showHomeJump ? h("button", {
    class: "btn sm ghost", type: "button", dataset: { homeLayoutJump: "1" },
    onclick: () => {
      if (ctx?.S) ctx.S.openHomeLayoutEdit = true;
      if (ctx?.setTab) ctx.setTab("home");
      else if (ctx?.navigate) ctx.navigate("home");
      else if (typeof location !== "undefined") location.hash = "#/home";
    },
  }, icon("layers", "sm"), t("home.layout.customize_on_home")) : null;
  const resetBtn = h("button", {
    class: "btn sm ghost", type: "button", "data-home-layout-reset": "",
    title: t("home.layout.reset"), onclick: () => update(defaultHomeLayout()),
  }, icon("refresh", "sm"), t("home.layout.reset"));
  const preview = h("div", { class: "home-layout-preview", dataset: { homeLayoutPreview: "1" } });
  const zonesEl = h("div", { class: "home-layout-zones" });
  const element = h("div", { class: "home-layout-editor", "data-home-layout-editor": "" },
    h("div", { class: "home-layout-toolbar" },
      h("span", { class: "home-layout-toolbar-label" }, t("home.layout.presets")),
      presets,
      counter,
      jumpBtn,
      resetBtn),
    h("div", { class: "home-layout-split" }, preview, zonesEl));

  function save(next) {
    if (status) status.textContent = "";
    clearTimeout(timer);
    timer = setTimeout(async () => {
      try {
        await saveHomeLayout(next);
        if (status) status.textContent = t("home.layout.saved");
        onSaved?.(next);
      } catch (err) {
        if (status) status.textContent = err.message || String(err);
      }
    }, debounceMs);
  }

  function update(next) {
    layout = normalizeHomeLayout(next);
    draw();
    onChange?.(layout);
    save(layout);
  }

  function drawPresets() {
    const active = activePreset(layout);
    presets.replaceChildren(...HOME_LAYOUT_PRESET_IDS.map((id) => h("button", {
      class: `btn sm ${active === id ? "primary" : "ghost"}`.trim(), type: "button",
      "aria-pressed": active === id ? "true" : "false", dataset: { homeLayoutPreset: id },
      title: t(`home.layout.preset.${id}_hint`), onclick: () => update(presetHomeLayout(id)),
    }, t(`home.layout.preset.${id}`))));
  }

  function rectFor(id) {
    return layout.widgets.find((item) => item.id === id) || null;
  }

  function classifyWidgets() {
    const all = listHomeWidgets().filter((w) => !w.dormant);
    const upper = [];
    const lower = [];
    const fixed = [];
    for (const def of all) {
      if (def.hideable === false || def.builtInFullWidth || def.exclusiveRow) fixed.push(def);
      else if (homeWidgetZone(layout, def.id) === "lower") lower.push(def);
      else upper.push(def);
    }
    const byPos = (a, b) => {
      const ra = rectFor(a.id) || a;
      const rb = rectFor(b.id) || b;
      return (ra.y - rb.y) || (ra.x - rb.x);
    };
    upper.sort(byPos);
    lower.sort(byPos);
    return { all, upper, lower, fixed };
  }

  function drawPreview({ upper, lower }) {
    const renderZone = (items, cls) => {
      const positioned = packPreviewRows(items.map((def) => {
        const r = rectFor(def.id) || { x: def.x || 0, y: def.y || 0, w: def.w || 4, h: def.h || 3 };
        return { def, x: r.x, y: r.y, w: r.w, h: r.h };
      }));
      return h("div", { class: `home-layout-mini-grid ${cls}` },
        positioned.map(({ def, x, w, rowStart }) => {
          const vis = isWidgetVisible(layout, def.id);
          const label = homeWidgetDisplayTitle(def, { lang: getLang(), translate: t });
          return h("button", {
            class: `home-layout-mini-block ${vis ? "is-on" : "is-off"}`,
            type: "button",
            dataset: { homeLayoutPreviewBlock: def.id },
            "aria-pressed": vis ? "true" : "false",
            title: `${label} · ${widgetSpanLabel(w)} (${w}×${rectFor(def.id)?.h || def.h || 3})`,
            style: { gridColumn: `${Math.min(11, Math.max(0, x)) + 1} / span ${Math.min(12, Math.max(1, w))}`, gridRow: String(rowStart) },
            onclick: () => update(setWidgetVisible(layout, def.id, !vis)),
          }, h("span", null, label));
        }));
    };
    preview.replaceChildren(
      h("div", { class: "home-layout-preview-head" },
        h("span", null, t("home.layout.preview_title")),
        h("small", { class: "muted" }, t("home.layout.preview_hint"))),
      renderZone(upper, "is-upper"),
      h("div", { class: "home-layout-mini-feed", title: t("home.layout.feed_fixed") },
        icon("inbox", "sm"), h("span", null, t("home.layout.widget.feed"))),
      renderZone(lower, "is-lower"));
  }

  function widgetChip(def) {
    const id = def.id;
    const rect = rectFor(id);
    const visible = isWidgetVisible(layout, id);
    const fixed = def.hideable === false;
    const w = rect?.w ?? def.w ?? 4;
    const hVal = rect?.h ?? def.h ?? 3;
    const label = homeWidgetDisplayTitle(def, { lang: getLang(), translate: t });
    const checkbox = h("input", {
      type: "checkbox", checked: visible, disabled: fixed,
      "aria-label": t("home.layout.toggle", { name: label }),
      dataset: { homeLayoutToggle: id },
      onchange: () => update(setWidgetVisible(layout, id, checkbox.checked)),
    });
    return h("label", {
      class: `home-layout-chip ${visible ? "is-on" : "is-hidden"} ${fixed ? "is-fixed" : ""}`.trim(),
      dataset: { homeLayoutWidget: id },
      title: `${label} · ${w}×${hVal}`,
    },
      checkbox,
      icon(def.icon, "sm"),
      h("span", { class: "home-layout-chip-name" }, label),
      h("small", { class: "home-layout-chip-span muted" }, fixed ? t("home.layout.span_full") : widgetSpanLabel(w)));
  }

  function drawZones(classified) {
    const { all, upper, lower, fixed } = classified;
    const onCount = all.filter((def) => isWidgetVisible(layout, def.id)).length;
    counter.textContent = t("home.layout.enabled_count", { on: onCount, total: all.length });
    const makeZone = (key, titleKey, items, cls = "") => {
      const shown = items.filter((def) => isWidgetVisible(layout, def.id)).length;
      return h("div", { class: `home-layout-zone ${cls}`.trim(), dataset: { homeLayoutGroup: key } },
        h("div", { class: "home-layout-zone-head" },
          h("h4", { class: "home-layout-group-title" }, t(titleKey)),
          key !== "fixed" ? h("small", { class: "muted" }, `${shown}/${items.length}`) : null),
        h("div", { class: key === "fixed" ? "home-layout-fixed-row" : "home-layout-chips" },
          ...items.map(widgetChip)));
    };
    zonesEl.replaceChildren(
      makeZone("upper", "home.layout.zone_above", upper),
      makeZone("lower", "home.layout.zone_below", lower),
      makeZone("fixed", "home.layout.zone_fixed", fixed, "is-fixed-zone"));
  }

  function draw() {
    drawPresets();
    const classified = classifyWidgets();
    drawPreview(classified);
    drawZones(classified);
  }
  draw();
  return {
    element,
    value: () => layout,
    set: (next) => { layout = normalizeHomeLayout(next); draw(); },
    reset: () => update(defaultHomeLayout()),
  };
}

/** Settings › Personal › Appearance: the Home layout controls, saved on change. */
export function homeLayoutPanel(ctx) {
  const status = h("span", { class: "settings-status" });
  const editor = buildHomeLayoutEditor(ctx, { status, showHomeJump: !isSimpleMode(ctx?.S?.session?.user) });
  return h("section", { class: "panel settings-panel", "data-home-layout-settings": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("home.layout.title")),
      h("div", { class: "panel-head-actions" }, status)),
    h("p", { class: "settings-lead" }, t("home.layout.lead")),
    editor.element,
    h("p", { class: "settings-hint muted" }, t("home.layout.containers_hint")));
}

/** Home hero dialog (Simple Mode): presets, hide/show, applied to Home as you edit. */
export function openHomeLayoutDialog(ctx) {
  const status = h("span", { class: "settings-status" });
  const simple = isSimpleMode(ctx?.S?.session?.user);
  const editor = buildHomeLayoutEditor(ctx, {
    status,
    onChange: (next) => applyHomeLayout(document.querySelector(".ov-page") || document, next, simple ? "simple" : "full"),
    onSaved: () => ctx?.refresh?.(),
  });
  openModal({
    title: t("home.layout.title"),
    body: h("div", { class: "home-layout-dialog" },
      h("p", { class: "muted" }, t("home.layout.dialog_lead")),
      editor.element,
      h("p", { class: "settings-hint muted" }, t("home.layout.containers_hint")),
      h("div", { class: "home-layout-dialog-foot" }, status)),
    actions: [
      { label: t("home.layout.reset"), ghost: true, close: false, onClick: () => editor.reset() },
      { spacer: true },
      { label: t("home.layout.done"), primary: true },
    ],
  });
}
