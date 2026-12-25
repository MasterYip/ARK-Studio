// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure DOM chrome builders for the Home widget board (T-0873 / T-0890):
// edit toolbar (presets, adaptive fill toggles, undo/redo, library, reset,
// done), widget context menu, and widget library entries.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import {
  HOME_GRID_COLUMNS, HOME_GRID_MAX_HEIGHT, HOME_GRID_MAX_ROWS, HOME_LAYOUT_PRESET_IDS,
  HOME_WIDGETS, minColsForWidth, widgetShapesFor,
} from "./home-layout-model.js";

const FILL_TOGGLE_SPECS = Object.freeze([
  {
    key: "autoFillWidth",
    labelKey: "home.layout.auto_fill_width",
    hintKey: "home.layout.auto_fill_width_hint",
  },
  {
    key: "autoFillHeight",
    labelKey: "home.layout.auto_fill_height",
    hintKey: "home.layout.auto_fill_height_hint",
  },
]);

export function shapeLabel(w, hVal) {
  if (w === HOME_GRID_COLUMNS) return `${t("home.layout.width_full")} (${w}×${hVal})`;
  if (w === 6) return `${t("home.layout.width_half")} (${w}×${hVal})`;
  if (w === 4) return `${t("home.layout.width_third")} (${w}×${hVal})`;
  if (w === 8) return `${t("home.layout.width_twothirds")} (${w}×${hVal})`;
  return `${w}×${hVal}`;
}

export function buildBoardToolbar({
  statusText = "",
  onPreset,
  onToggleFill,
  onUndo,
  onRedo,
  onToggleLibrary,
  onReset,
  onDone,
  onCloseLibrary,
}) {
  const presetButtons = new Map();
  const fillButtons = new Map();

  const statusEl = h("span", {
    class: "hw-board-status",
    dataset: { homeBoardStatus: "1" },
    role: "status",
    "aria-live": "polite",
  }, statusText);

  const presetGroup = h("div", {
    class: "hw-board-toolbar-group",
    role: "group",
    "aria-label": t("home.layout.presets"),
  });
  for (const presetId of HOME_LAYOUT_PRESET_IDS) {
    const btn = h("button", {
      class: "btn sm ghost",
      type: "button",
      dataset: { homeBoardPreset: presetId },
      title: t(`home.layout.preset.${presetId}_hint`),
      "aria-pressed": "false",
      onclick: () => onPreset(presetId),
    }, t(`home.layout.preset.${presetId}`));
    presetButtons.set(presetId, btn);
    presetGroup.appendChild(btn);
  }

  const fillGroup = h("div", {
    class: "hw-board-toolbar-group hw-fill-toggles",
    role: "group",
    "aria-label": t("home.layout.fill_toggles"),
  });
  for (const spec of FILL_TOGGLE_SPECS) {
    const btn = h("button", {
      class: "btn sm ghost hw-toggle-btn",
      type: "button",
      dataset: { homeBoardToggle: spec.key },
      title: t(spec.hintKey),
      "aria-pressed": "true",
      onclick: () => onToggleFill(spec.key),
    }, h("span", { class: "hw-toggle-indicator", "aria-hidden": "true" }), t(spec.labelKey));
    fillButtons.set(spec.key, btn);
    fillGroup.appendChild(btn);
  }

  const undoBtn = h("button", {
    class: "icon-btn sm", type: "button", dataset: { homeBoardUndo: "1" },
    title: t("home.layout.undo"), "aria-label": t("home.layout.undo"),
    disabled: true, onclick: () => onUndo(),
  }, icon("arrowLeft", "sm"));
  const redoBtn = h("button", {
    class: "icon-btn sm", type: "button", dataset: { homeBoardRedo: "1" },
    title: t("home.layout.redo"), "aria-label": t("home.layout.redo"),
    disabled: true, onclick: () => onRedo(),
  }, icon("arrowRight", "sm"));
  const libraryBtn = h("button", {
    class: "btn sm ghost", type: "button", dataset: { homeBoardLibraryToggle: "1" },
    "aria-expanded": "false", "aria-controls": "hw-widget-library",
    onclick: () => onToggleLibrary(),
  }, icon("plus", "sm"), t("home.layout.add_widget"));
  const resetBtn = h("button", {
    class: "btn sm ghost", type: "button", dataset: { homeBoardReset: "1" },
    title: t("home.layout.reset"), onclick: () => onReset(),
  }, icon("refresh", "sm"), t("home.layout.reset"));
  const doneBtn = h("button", {
    class: "btn sm primary", type: "button", dataset: { homeBoardDone: "1" },
    onclick: () => onDone(),
  }, icon("check", "sm"), t("home.layout.done"));

  const libraryList = h("div", { class: "hw-library-list", dataset: { homeWidgetLibraryList: "1" } });
  const library = h("section", {
    class: "hw-library", id: "hw-widget-library",
    dataset: { homeWidgetLibrary: "1" }, "aria-label": t("home.layout.library"), hidden: true,
  },
    h("div", { class: "hw-library-head" },
      h("b", null, icon("layers", "sm"), t("home.layout.library")),
      h("button", {
        class: "icon-btn sm", type: "button", title: t("action.close"),
        "aria-label": t("action.close"), dataset: { homeWidgetLibraryClose: "1" },
        onclick: () => onCloseLibrary(),
      }, icon("x", "sm"))),
    h("p", { class: "hw-library-hint muted" }, t("home.layout.library_hint")), libraryList);
  library.hidden = true;

  const toolbar = h("div", {
    class: "hw-board-toolbar", dataset: { homeBoardToolbar: "1" }, hidden: true,
  },
    h("div", { class: "hw-board-toolbar-main" },
      h("span", { class: "hw-board-title" }, icon("layers", "sm"), t("home.layout.edit_title")),
      statusEl),
    presetGroup,
    fillGroup,
    h("div", { class: "hw-board-toolbar-group" }, undoBtn, redoBtn, libraryBtn),
    h("div", { class: "hw-board-toolbar-group" }, resetBtn, doneBtn),
    h("p", { class: "hw-board-hint" }, t("home.layout.edit_hint")),
    library);
  toolbar.hidden = true;

  return {
    toolbar, statusEl, presetButtons, fillButtons,
    undoBtn, redoBtn, libraryBtn, library, libraryList,
  };
}

export function buildWidgetMenuSections({
  id, def, widget, zone, containerWidth, gap,
  onMove, onMoveZone, onApplyShape, onRemove,
}) {
  const effMinW = minColsForWidth(def, containerWidth, gap);
  const shapes = widgetShapesFor(id, { containerWidth, gap });
  const action = (label, iconName, dataset, onclick, { disabled = false, title = label } = {}) => h("button", {
    class: "btn sm ghost", type: "button", title, "aria-label": title, disabled, dataset, onclick,
  }, iconName ? icon(iconName, "sm") : null, label);

  const sections = [
    h("div", { class: "hw-widget-menu-section" },
      h("span", { class: "hw-widget-menu-label" }, t("home.layout.move")),
      action(t("home.layout.move_up"), "arrowUp", { homeWidgetMove: "up" }, () => onMove(0, -1)),
      action(t("home.layout.move_down"), "arrowDown", { homeWidgetMove: "down" }, () => onMove(0, 1)),
      action(t("home.layout.move_left"), "arrowLeft", { homeWidgetMove: "left" }, () => onMove(-1, 0)),
      action(t("home.layout.move_right"), "arrowRight", { homeWidgetMove: "right" }, () => onMove(1, 0))),
    h("div", { class: "hw-widget-menu-section", role: "group", "aria-label": t("home.layout.zone") },
      h("span", { class: "hw-widget-menu-label" }, t("home.layout.zone")),
      h("button", {
        class: `btn sm ${zone === "upper" ? "primary" : "ghost"}`.trim(), type: "button",
        dataset: { homeWidgetZoneMove: "upper" },
        onclick: () => onMoveZone("upper"),
      }, t("home.layout.to_upper")),
      h("button", {
        class: `btn sm ${zone === "lower" ? "primary" : "ghost"}`.trim(), type: "button",
        dataset: { homeWidgetZoneMove: "lower" },
        onclick: () => onMoveZone("lower"),
      }, t("home.layout.to_lower"))),
  ];

  if (shapes.length) {
    const maxW = Math.min(def.maxW || HOME_GRID_COLUMNS, HOME_GRID_COLUMNS);
    const maxH = Math.min(def.maxH || HOME_GRID_MAX_HEIGHT, HOME_GRID_MAX_ROWS);
    const wInput = h("input", {
      class: "hw-size-input", type: "number", min: String(effMinW), max: String(maxW), step: "1",
      value: String(widget.w), "aria-label": t("home.layout.width"), dataset: { homeWidgetCustomW: id },
    });
    const hInput = h("input", {
      class: "hw-size-input", type: "number", min: String(def.minH), max: String(maxH), step: "1",
      value: String(widget.h), "aria-label": t("home.layout.height"), dataset: { homeWidgetCustomH: id },
    });
    const applyCustom = () => {
      const w = Math.max(effMinW, Math.min(maxW, Math.round(Number(wInput.value) || widget.w)));
      const hVal = Math.max(def.minH, Math.min(maxH, Math.round(Number(hInput.value) || widget.h)));
      onApplyShape(w, hVal);
    };
    const onKey = (ev) => { if (ev?.key === "Enter") { ev.preventDefault?.(); applyCustom(); } };
    wInput.addEventListener?.("keydown", onKey);
    hInput.addEventListener?.("keydown", onKey);
    sections.push(h("div", { class: "hw-widget-menu-section", role: "group", "aria-label": t("home.layout.shape") },
      h("span", { class: "hw-widget-menu-label" },
        `${t("home.layout.shape")} · ${t("home.layout.min_px_shape", { px: def.minPxWidth, w: effMinW, h: def.minH })}`),
      ...shapes.map((shape) => {
        const active = widget.w === shape.w && widget.h === shape.h;
        return h("button", {
          class: `btn sm ${active ? "primary" : "ghost"}`.trim(), type: "button",
          dataset: {
            homeWidgetShape: `${shape.w}x${shape.h}`,
            homeWidgetWidth: String(shape.w),
            homeWidgetHeight: String(shape.h),
          },
          onclick: () => onApplyShape(shape.w, shape.h),
        }, shapeLabel(shape.w, shape.h));
      }),
      h("div", { class: "hw-size-custom", dataset: { homeWidgetCustomSize: id } },
        wInput, h("span", { class: "muted", "aria-hidden": "true" }, "×"), hInput,
        h("button", {
          class: "btn sm primary", type: "button",
          dataset: { homeWidgetCustomApply: id },
          onclick: applyCustom,
        }, t("home.layout.apply_size")))));
  }

  sections.push(h("div", { class: "hw-widget-menu-section" },
    action(t("home.layout.remove"), "trash", { homeWidgetRemove: id }, () => onRemove(), {
      disabled: def.hideable === false,
      title: def.hideable === false ? t("home.layout.feed_fixed") : t("home.layout.remove"),
    })));
  return sections;
}

export function buildWidgetTile({
  id, def, editing = false, onOpenMenu,
}) {
  const body = h("div", { class: "hw-widget-body", dataset: { homeWidgetBody: id } });
  const sizeBadge = h("span", { class: "hw-size-badge", dataset: { homeSizeBadge: id }, hidden: true });
  sizeBadge.hidden = true;
  const isExclusive = Boolean(def.exclusiveRow);
  const isFixed = isExclusive || Boolean(def.builtInFullWidth);
  const menu = h("div", { class: "hw-widget-menu", role: "menu", dataset: { homeWidgetMenuPanel: id }, hidden: true });
  menu.hidden = true;
  const grip = isFixed ? null : h("span", {
    class: "hw-widget-grip", dataset: { homeWidgetDrag: id }, title: t("home.layout.drag"), "aria-hidden": "true",
  }, icon("more", "sm"));
  const menuBtn = isFixed ? null : h("button", {
    class: "icon-btn sm hw-widget-menu-btn", type: "button",
    title: t("home.layout.widget_menu", { name: t(def.labelKey) }),
    "aria-label": t("home.layout.widget_menu", { name: t(def.labelKey) }),
    "aria-haspopup": "menu", "aria-expanded": "false", dataset: { homeWidgetMenu: id },
    onclick: (ev) => { ev?.stopPropagation?.(); onOpenMenu(id); },
  }, icon("more", "sm"));
  const barMeta = isExclusive
    ? h("span", { class: "hw-widget-pill" }, t("home.layout.feed_exclusive"))
    : (isFixed ? null : h("span", { class: "hw-widget-actions" }, menuBtn));
  const bar = def.builtInFullWidth ? null : h("header", { class: "hw-widget-bar", dataset: { homeWidgetBar: id } },
    grip,
    h("span", { class: "hw-widget-title" }, icon(def.icon, "sm"), h("span", null, t(def.labelKey))),
    barMeta);
  const resize = isFixed ? null : h("span", {
    class: "hw-widget-resize", dataset: { homeWidgetResize: id }, role: "button",
    title: t("home.layout.resize"), "aria-label": t("home.layout.resize"),
  });
  const resizeGhost = isFixed ? null : h("div", {
    class: "hw-resize-ghost", dataset: { homeResizeGhost: id }, hidden: true,
  });
  if (resizeGhost) resizeGhost.hidden = true;
  const wrapper = h("section", {
    class: `hw-widget${isExclusive ? " is-exclusive-band" : ""}${def.builtInFullWidth ? " is-builtin-banner" : ""}`.trim(),
    dataset: { homeWidget: id, heightMode: def.heightMode || "flow" },
    "aria-label": t(def.labelKey),
  }, bar, body, resize, resizeGhost, sizeBadge, menu);
  if (editing && !isFixed) wrapper.setAttribute("tabindex", "0");
  return { isFixed, wrapper, bar, body, resize, resizeGhost, sizeBadge, menu, menuBtn };
}

export function buildLibraryItems({ layout, onAdd, supportedWidgets = null }) {
  const supported = supportedWidgets == null
    ? null
    : (supportedWidgets instanceof Set ? supportedWidgets : new Set(supportedWidgets));
  return HOME_WIDGETS.filter((def) => !def.hideInEdit && (!supported || supported.has(def.id))).map((def) => {
    const widget = layout.widgets.find((item) => item.id === def.id);
    const visible = def.id === "feed" || !widget?.hidden;
    return h("div", {
      class: `hw-library-item${visible ? " is-on-board" : ""}`.trim(),
      dataset: { homeWidgetLibraryItem: def.id },
    },
      icon(def.icon, "sm"),
      h("span", { class: "hw-library-item-name" }, t(def.labelKey)),
      h("small", { class: "muted hw-library-min" }, `≥${def.minPxWidth}px`),
      h("button", {
        class: `btn sm ${visible ? "ghost" : "primary"}`.trim(), type: "button",
        disabled: visible, dataset: { homeWidgetAdd: def.id },
        onclick: () => onAdd(def.id),
      }, visible ? t("home.layout.on_board") : t("home.layout.add")));
  });
}
