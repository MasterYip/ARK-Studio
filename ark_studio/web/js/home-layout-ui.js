// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home layout UI (T-0865 / T-0873): the Settings › Personal › Appearance
// panel, the Simple Mode Home dialog, and applyHomeLayout(root, layout, mode)
// for the legacy safe-container blocks (Simple Mode and its Feed). Full Home
// uses the free-form widget board in home-widget-board.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openModal } from "./components.js";
import { homeLayoutFor, saveHomeLayout } from "./profile.js";
import { isSimpleMode } from "./ui-mode.js";
import {
  HOME_LAYOUT_GROUPS, HOME_LAYOUT_PRESET_IDS, activePreset, applyHomeLayoutOrder, defaultHomeLayout,
  homeLayoutWidget, isWidgetVisible, normalizeHomeLayout, orderForContainer, presetHomeLayout,
  setWidgetVisible,
} from "./home-layout-model.js";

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

function buildHomeLayoutEditor(ctx, { status = null, onChange = null, onSaved = null, debounceMs = 300 } = {}) {
  let layout = normalizeHomeLayout(homeLayoutFor());
  let timer = 0;
  const presets = h("div", { class: "home-layout-presets", role: "group", "aria-label": t("home.layout.presets") });
  const resetBtn = h("button", {
    class: "ghost-btn sm", type: "button", "data-home-layout-reset": "",
    title: t("home.layout.reset"), onclick: () => update(defaultHomeLayout()),
  }, icon("refresh", "sm"), t("home.layout.reset"));
  const groups = h("div", { class: "home-layout-groups" });
  const element = h("div", { class: "home-layout-editor", "data-home-layout-editor": "" },
    h("div", { class: "home-layout-toolbar" },
      h("span", { class: "home-layout-toolbar-label" }, t("home.layout.presets")), presets, resetBtn),
    groups);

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

  function widgetRow(id) {
    const widget = homeLayoutWidget(id);
    const rect = layout.widgets.find((item) => item.id === id);
    const visible = isWidgetVisible(layout, id);
    const checkbox = h("input", {
      type: "checkbox", checked: visible, disabled: widget.hideable === false,
      "aria-label": t("home.layout.toggle", { name: t(widget.labelKey) }),
      dataset: { homeLayoutToggle: id },
      onchange: () => update(setWidgetVisible(layout, id, checkbox.checked)),
    });
    return h("div", {
      class: `home-layout-widget ${visible ? "" : "is-hidden"}`.trim(),
      dataset: { homeLayoutWidget: id },
    },
      h("label", { class: "home-layout-widget-main" },
        checkbox, icon(widget.icon, "sm"), h("span", null, t(widget.labelKey)),
        rect ? h("small", { class: "muted" }, `${rect.w}×${rect.h}`) : null,
        widget.builtInFullWidth
          ? h("small", { class: "muted" }, t("home.layout.builtin_full"))
          : (widget.hideable === false ? h("small", { class: "muted" }, t("home.layout.feed_fixed")) : null)));
  }

  function drawGroups() {
    groups.replaceChildren(...HOME_LAYOUT_GROUPS.map((group) => h("div", {
      class: "home-layout-group", dataset: { homeLayoutGroup: group.container },
    },
      h("h4", { class: "home-layout-group-title" }, t(group.labelKey)),
      h("div", { class: "home-layout-widgets" },
        ...orderForContainer(layout, group.container).map((id) => widgetRow(id))))));
  }

  function draw() {
    drawPresets();
    drawGroups();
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
  const editor = buildHomeLayoutEditor(ctx, { status });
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
