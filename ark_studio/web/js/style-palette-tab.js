// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unified Light/Dark Color & Semantic Palette tab inside Style Design (T-0723 Phase 4, D-0587).

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import {
  SEMANTIC_DEFAULTS,
  deriveAccent2,
  deriveAccentSoft,
  deriveSemanticTokens,
  displayPrefs,
  paletteMode,
  paletteTokens,
} from "./appearance.js";
import { COLOR_SCHEMES, SCHEME_COLOR_KEYS, applyColorScheme } from "./style-color-schemes.js";

const HEX = /^#[0-9a-f]{6}$/i;

function semanticDefaultValue(draftMode, mode, key) {
  const raw = draftMode?.[key];
  if (typeof raw === "string" && HEX.test(raw)) return raw;
  const defaults = SEMANTIC_DEFAULTS[mode === "dark" ? "dark" : "light"];
  const presetName = typeof draftMode?.preset === "string" ? draftMode.preset.toLowerCase() : "";
  if (key === "unread" && (presetName === "sunset" || presetName === "sunset-light")) {
    return mode === "dark" ? "#fb7185" : "#be123c";
  }
  const roleMap = { success: "ok", warning: "warn", danger: "error" };
  return defaults[roleMap[key] || key] || "#000000";
}

/**
 * Create Tab 1 (Colors & Semantic Status Colors) mounted inside the unified
 * Style Design panel. Any color edit marks the active style as customized.
 */
export function createStylePaletteTab({
  ctx,
  getPalette,
  onChange,
  onPreviewMode,
  onResetColors,
} = {}) {
  let editMode = (typeof document !== "undefined" && document.documentElement?.dataset?.theme === "dark")
    ? "dark"
    : "light";
  let autoDerive = true;

  const basePaletteFields = [
    ["accent", t("settings.palette.accent")],
    ["accent2", t("settings.palette.accent2")],
    ["background", t("settings.palette.background")],
    ["surface", t("settings.palette.surface")],
    ["text", t("settings.palette.text")],
    ["muted", t("settings.palette.muted")],
    ["line", t("settings.palette.line")],
  ];
  const semanticPaletteFields = [
    ["unread", t("settings.palette.unread")],
    ["warning", t("settings.palette.warning")],
    ["danger", t("settings.palette.danger")],
    ["success", t("settings.palette.success")],
    ["running", t("settings.palette.running")],
    ["comment", t("settings.palette.comment")],
    ["assigned", t("settings.palette.assigned")],
  ];
  const semanticPreviewItems = [
    ["unread", "settings.palette.preview_unread", false],
    ["seen", "settings.palette.preview_seen", false],
    ["running", "settings.palette.preview_running", true],
    ["ok", "settings.palette.preview_ok", true],
    ["warn", "settings.palette.preview_warn", false],
    ["error", "settings.palette.preview_error", false],
    ["comment", "settings.palette.preview_comment", false],
    ["assigned", "settings.palette.preview_assigned", false],
  ];

  const modeButtons = new Map();
  const modeTabs = h("div", {
    class: "segmented palette-mode-tabs",
    role: "group",
    "aria-label": t("profile.theme"),
  });
  const paletteInputs = new Map();
  const paletteGrid = h("div", { class: "palette-grid" });
  const semanticGrid = h("div", { class: "palette-grid", "data-semantic-grid": "" });

  const semPreviewBar = h("div", {
    class: "sem-preview-bar",
    role: "group",
    "data-sem-preview-bar": "",
    "aria-label": t("settings.palette.preview_label"),
  },
  h("span", { class: "sem-preview-label" }, t("settings.palette.preview_label")),
  ...semanticPreviewItems.map(([role, key, withDot]) => h("span", {
    class: `sem-preview-chip is-${role}`,
    "data-sem-preview": role,
  }, withDot ? h("i", { class: "sem-preview-dot", "aria-hidden": "true" }) : null, t(key))));

  const syncSemanticPreview = () => {
    const pal = getPalette();
    const active = pal?.[editMode] || {};
    const highContrast = displayPrefs().high_contrast;
    const baseToks = paletteTokens(active, highContrast);
    const semToks = deriveSemanticTokens(active, { mode: editMode, highContrast });
    for (const key of ["--bg2", "--line-soft", "--mute"]) {
      if (baseToks[key]) semPreviewBar.style.setProperty(key, baseToks[key]);
    }
    for (const [key, val] of Object.entries(semToks)) {
      if (val) semPreviewBar.style.setProperty(key, val);
    }
  };

  const appendColorField = (container, key, label) => {
    const pal = getPalette();
    const input = h("input", {
      type: "color",
      class: "palette-color",
      value: semanticDefaultValue(pal?.[editMode], editMode, key),
      "data-palette-key": key,
      "aria-label": label,
    });
    input.addEventListener("input", () => {
      const curPal = getPalette();
      const modeObj = curPal[editMode];
      if (key === "background" && paletteMode({ background: input.value }) !== editMode) {
        input.value = modeObj.background;
        ctx.toast(t("settings.palette.mode_mismatch"), "err");
        return;
      }
      modeObj[key] = input.value.toLowerCase();
      modeObj.preset = "custom";
      curPal.enabled = true;
      if (key === "accent" && autoDerive) {
        const bgFallback = editMode === "dark" ? "#0f141c" : "#f5f6f8";
        const surfFallback = editMode === "dark" ? "#1d2532" : "#ffffff";
        modeObj.accent_soft = deriveAccentSoft(modeObj.surface || surfFallback, input.value, editMode);
        modeObj.accent2 = deriveAccent2(input.value, [modeObj.background || bgFallback, modeObj.surface || surfFallback], editMode);
        if (paletteInputs.has("accent2")) paletteInputs.get("accent2").value = modeObj.accent2;
      }
      syncSemanticPreview();
      renderSchemes();
      onChange?.(curPal);
    });
    paletteInputs.set(key, input);
    container.appendChild(h("label", { class: "palette-field" }, h("span", null, label), input));
  };

  for (const [key, label] of basePaletteFields) appendColorField(paletteGrid, key, label);
  for (const [key, label] of semanticPaletteFields) appendColorField(semanticGrid, key, label);

  // T-0742 (D-0624): preset colour schemes only fill the draft's Light + Dark colours.
  const schemeRow = h("div", {
    class: "palette-scheme-row",
    role: "group",
    "data-palette-schemes": "1",
    "aria-label": t("style.scheme.title"),
  });
  const schemeMatches = (sch, pal) => ["light", "dark"].every((mode) =>
    SCHEME_COLOR_KEYS.every((key) => String(pal?.[mode]?.[key] || "").toLowerCase() === sch[mode][key]));
  const renderSchemes = () => {
    schemeRow.replaceChildren();
    const pal = getPalette();
    for (const sch of COLOR_SCHEMES) {
      const c = sch[editMode];
      const name = t(sch.nameKey);
      const on = schemeMatches(sch, pal);
      schemeRow.appendChild(h("button", {
        class: `palette-scheme-chip${on ? " is-active" : ""}`,
        type: "button",
        title: name,
        "aria-pressed": String(on),
        "data-palette-scheme": sch.id,
        onclick: () => {
          const curPal = getPalette();
          applyColorScheme(curPal, sch.id);
          sync();
          onChange?.(curPal);
          ctx.toast(t("style.scheme.applied", { name }), "ok");
        },
      },
      h("span", { class: "palette-scheme-swatch", "aria-hidden": "true" },
        h("i", { style: { background: c.accent } }),
        h("i", { style: { background: c.background } }),
        h("i", { style: { background: c.surface } })),
      h("span", { class: "palette-scheme-name" }, name)));
    }
  };

  const semanticDetails = h("details", { class: "sem-group-details", "data-semantic-colors": "" },
    h("summary", null, t("settings.palette.semantic_group")),
    h("p", { class: "sem-group-hint" }, t("settings.palette.semantic_hint")),
    semanticGrid);

  const sync = () => {
    const pal = getPalette();
    const modeObj = pal?.[editMode] || {};
    for (const [field, input] of paletteInputs) {
      input.value = semanticDefaultValue(modeObj, editMode, field);
    }
    for (const [mode, button] of modeButtons) {
      const on = mode === editMode;
      button.classList.toggle("active", on);
      button.setAttribute("aria-pressed", String(on));
    }
    syncSemanticPreview();
    renderSchemes();
  };

  for (const mode of ["light", "dark"]) {
    const btn = h("button", {
      type: "button",
      "data-palette-mode": mode,
      onclick: () => {
        editMode = mode;
        onPreviewMode?.(mode);
        sync();
      },
    }, icon(mode === "dark" ? "moon" : "sun", "sm"), t(`settings.palette.edit_${mode}`));
    modeButtons.set(mode, btn);
    modeTabs.appendChild(btn);
  }

  const autoDeriveBox = h("input", {
    type: "checkbox",
    checked: true,
    "data-no-dirty": "",
    "data-palette-auto-derive": "1",
    onchange: () => { autoDerive = autoDeriveBox.checked; },
  });

  const syncOtherBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    "data-palette-sync-other": "1",
    onclick: () => {
      const curPal = getPalette();
      const other = editMode === "dark" ? "light" : "dark";
      const src = curPal[editMode];
      const dst = curPal[other];
      const bgFallback = other === "dark" ? "#0f141c" : "#f5f6f8";
      const surfFallback = other === "dark" ? "#1d2532" : "#ffffff";
      dst.accent = src.accent;
      dst.accent_soft = deriveAccentSoft(dst.surface || surfFallback, src.accent, other);
      dst.accent2 = deriveAccent2(src.accent, [dst.background || bgFallback, dst.surface || surfFallback], other);
      dst.preset = "custom";
      curPal.enabled = true;
      renderSchemes();
      onChange?.(curPal);
      ctx.toast(t("settings.palette.synced_other", { mode: t(`profile.theme_${other}`) }), "ok");
    },
  }, icon("refresh", "sm"), t("settings.palette.sync_other"));

  const resetColorsBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    "data-palette-reset-colors": "1",
    onclick: () => { onResetColors?.(); },
  }, icon("refresh", "sm"), t("style.palette.reset_colors"));

  const el = h("div", { class: "style-palette-tab", "data-style-palette-tab": "1" },
    h("div", { class: "palette-scheme-head" },
      h("span", { class: "style-sub-title" }, t("style.scheme.title")),
      h("span", { class: "muted small" }, t("style.scheme.hint"))),
    schemeRow,
    h("div", { class: "palette-toolbar" },
      modeTabs,
      h("div", { class: "style-actions-row" }, syncOtherBtn, resetColorsBtn)),
    h("div", { class: "palette-sync-bar" },
      h("label", { class: "settings-toggle-row", style: { padding: "0" } },
        autoDeriveBox,
        h("span", { class: "muted small" }, t("settings.palette.auto_derive")))),
    semPreviewBar,
    paletteGrid,
    semanticDetails);

  sync();

  return {
    el,
    sync,
    getEditMode: () => editMode,
    setEditMode: (mode) => {
      if (mode !== "light" && mode !== "dark") return;
      editMode = mode;
      sync();
    },
  };
}
