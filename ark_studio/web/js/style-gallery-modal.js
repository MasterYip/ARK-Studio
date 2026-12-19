// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Style Review Gallery modal (T-0723, D-0562, D-0587).
// Extracted from style-editor-panel.js to keep every UI module compact (<800L).

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openModal } from "./components.js";
import { contrast } from "./appearance.js";
import { normalizeStyleConfig } from "./style-tokens-model.js";
import { STYLE_PRESETS } from "./style-presets.js";
import { setTheme } from "./state.js";

function cloneDraft(raw) {
  const norm = normalizeStyleConfig(raw);
  if (!norm) return { preset: "ark-classic", dark_soft_mode: "inherit", tokens: {}, custom_css: "" };
  return {
    preset: norm.preset || "ark-classic",
    dark_soft_mode: norm.dark_soft_mode || "inherit",
    tokens: { ...(norm.tokens || {}) },
    custom_css: norm.custom_css || "",
  };
}

function readContrastSummary() {
  if (typeof document === "undefined" || typeof getComputedStyle !== "function") return [];
  const cs = getComputedStyle(document.documentElement);
  const read = (k) => cs.getPropertyValue(k).trim();
  const hex = /^#[0-9a-f]{6}$/i;
  const pairs = [
    [t("style.gallery.contrast_bg"), read("--ink"), read("--bg")],
    [t("style.gallery.contrast_card"), read("--ink"), read("--card")],
    [t("style.gallery.contrast_btn"), read("--accent-ink"), read("--accent")],
  ];
  return pairs
    .filter(([, a, b]) => hex.test(a) && hex.test(b))
    .map(([label, a, b]) => {
      const ratio = contrast(a, b);
      return { label, ratio, pass: ratio >= 4.5 };
    });
}

/**
 * Open the built-in Style Review Gallery modal so reviewers can compare all 6
 * presets across Light/Dark on buttons, cards, badges, forms, Markdown & code.
 */
export function openStyleReviewGallery({ getDraft, onPickPreset, onSave } = {}) {
  let workingDraft = cloneDraft(getDraft?.());
  const presetBtns = new Map();
  const contrastRow = h("div", { class: "style-contrast-strip", "data-gallery-contrast": "1" });
  const modeBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    "data-gallery-theme-toggle": "1",
    onclick: () => {
      const cur = document.documentElement.dataset.theme === "dark" ? "dark" : "light";
      setTheme(cur === "dark" ? "light" : "dark", { announce: false });
      syncGallery();
    },
  });

  const syncGallery = () => {
    const dark = document.documentElement.dataset.theme === "dark";
    clear(modeBtn);
    modeBtn.append(icon(dark ? "sun" : "moon", "sm"), t(dark ? "style.gallery.switch_light" : "style.gallery.switch_dark"));
    for (const [id, btn] of presetBtns) {
      const active = id === workingDraft.preset;
      btn.classList.toggle("primary", active);
      btn.setAttribute("aria-pressed", String(active));
    }
    clear(contrastRow);
    for (const item of readContrastSummary()) {
      contrastRow.appendChild(h("span", {
        class: `style-contrast-item ${item.pass ? "is-pass" : "is-fail"}`,
      }, `${item.label}: ${item.ratio.toFixed(2)}:1 ${item.pass ? t("style.gallery.wcag_aa") : "!"}`));
    }
  };

  const presetBar = h("div", { class: "style-gallery-presets", role: "group", "aria-label": t("style.presets.title") },
    ...STYLE_PRESETS.map((preset) => {
      const btn = h("button", {
        class: "btn sm",
        type: "button",
        "data-gallery-preset": preset.id,
        onclick: () => {
          workingDraft = { ...workingDraft, preset: preset.id, tokens: {} };
          onPickPreset?.(preset.id);
          syncGallery();
        },
      }, t(preset.nameKey));
      presetBtns.set(preset.id, btn);
      return btn;
    }));

  const body = h("div", { class: "style-gallery", "data-style-gallery": "1" },
    h("div", { class: "style-gallery-bar" },
      presetBar,
      h("div", { class: "style-actions-row" },
        modeBtn,
        onSave ? h("button", {
          class: "primary-btn",
          type: "button",
          onclick: async () => { await onSave(); },
        }, icon("save", "sm"), t("action.save")) : null)),
    contrastRow,
    h("div", { class: "style-gallery-grid" },
      h("section", { class: "style-gallery-section" },
        h("h4", null, t("style.gallery.buttons")),
        h("div", { class: "style-gallery-row" },
          h("button", { class: "primary-btn", type: "button" }, t("style.gallery.btn_primary")),
          h("button", { class: "btn", type: "button" }, t("style.gallery.btn_secondary")),
          h("button", { class: "ghost-btn", type: "button" }, t("style.gallery.btn_ghost")),
          h("button", { class: "btn danger", type: "button" }, t("style.gallery.btn_danger"))),
        h("div", { class: "style-gallery-row" },
          h("span", { class: "pill" }, t("style.gallery.pill")),
          h("span", { class: "chip on" }, t("style.gallery.chip_active")),
          h("span", { class: "chip" }, t("style.gallery.chip_idle")))),
      h("section", { class: "style-gallery-section" },
        h("h4", null, t("style.gallery.forms")),
        h("input", { class: "input", type: "text", value: t("style.gallery.input_sample"), "aria-label": t("style.gallery.forms") }),
        h("select", { class: "input", "aria-label": t("style.gallery.select_sample") },
          h("option", null, t("style.gallery.select_sample")),
          h("option", null, t("style.preset.editorial_paper.name")))),
      h("section", { class: "style-gallery-section" },
        h("h4", null, t("style.gallery.semantic")),
        h("div", { class: "style-gallery-row" },
          h("span", { class: "sem-preview-chip is-unread" }, t("settings.palette.preview_unread")),
          h("span", { class: "sem-preview-chip is-running" }, h("i", { class: "sem-preview-dot" }), t("settings.palette.preview_running")),
          h("span", { class: "sem-preview-chip is-ok" }, h("i", { class: "sem-preview-dot" }), t("settings.palette.preview_ok")),
          h("span", { class: "sem-preview-chip is-warn" }, t("settings.palette.preview_warn")),
          h("span", { class: "sem-preview-chip is-error" }, t("settings.palette.preview_error")),
          h("span", { class: "sem-preview-chip is-comment" }, t("settings.palette.preview_comment")),
          h("span", { class: "sem-preview-chip is-assigned" }, t("settings.palette.preview_assigned")))),
      h("section", { class: "style-gallery-section" },
        h("h4", null, t("style.gallery.feed_card")),
        h("article", { class: "sf-card" },
          h("div", { class: "sf-card-title" }, t("style.gallery.card_title")),
          h("p", { class: "style-preset-desc" }, t("style.gallery.card_body")),
          h("div", { class: "style-gallery-row" },
            h("span", { class: "pill" }, "T-0723"),
            h("span", { class: "source-chip" }, "ark.style.v1")))),
      h("section", { class: "style-gallery-section" },
        h("h4", null, t("style.gallery.markdown_code")),
        h("div", { class: "t-heading" }, t("style.gallery.heading_sample")),
        h("p", { class: "style-preset-desc" }, t("style.gallery.prose_sample")),
        h("pre", { class: "style-gallery-code" }, ":root {\n  --radius-lg: 11px;\n  --accent-ink: #ffffff;\n}"))));

  syncGallery();
  openModal({ title: t("style.gallery.title"), body, wide: true });
}
