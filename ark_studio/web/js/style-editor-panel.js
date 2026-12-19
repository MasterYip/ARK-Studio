// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Unified "Style Design (风格设计)" studio panel (T-0723 Phase 4, D-0587):
// One theme = complete Light/Dark color palette + structural CSS tokens + Custom CSS,
// with automatic Custom Style badge on modification, Saved Custom Styles library,
// and an Agent Style Customization Prompt generator.

import { h, clear, download } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { confirmDialog, openModal } from "./components.js";
import { onColor } from "./appearance.js";
import {
  DEFAULT_STYLE_CONFIG,
  FONT_PRESETS,
  MAX_SAVED_STYLES,
  MAX_SAVED_STYLE_NAME_LEN,
  exportStylePack,
  normalizeSavedStyles,
  normalizeStyleConfig,
} from "./style-tokens-model.js";
import { STYLE_PRESETS, getStylePreset, resolveStyleTokens } from "./style-presets.js";
import {
  applySavedStyleToDraft,
  buildSavedStyleEntry,
  deleteSavedStyle,
  isStyleModified,
  presetToPaletteDraft,
  renameSavedStyle,
  upsertSavedStyle,
} from "./style-custom-library.js";
import { createStylePaletteTab } from "./style-palette-tab.js";
import { createStyleTokensTab } from "./style-tokens-tab.js";
import { createStyleCssTab } from "./style-css-tab.js";
import { openStyleReviewGallery } from "./style-gallery-modal.js";
import {
  applyEffectiveStyle,
  isSafeStyleActive,
  resumeCustomStyle,
  setStylePreviewLock,
} from "./style-system.js";
import { appearanceOverrides, APPEARANCE_CHANGED } from "./appearance-overrides.js";
import { saveAppearanceOverride } from "./profile.js";

const RADIUS_PREVIEW_PX = { sharp: "2px", small: "5px", medium: "8px", large: "13px", pill: "16px" };
const SHADOW_PREVIEW = {
  none: "none",
  subtle: "0 2px 6px rgba(0,0,0,.12)",
  elevated: "0 6px 16px rgba(0,0,0,.22)",
  ambient: "0 8px 20px rgba(2,119,182,.2)",
  hard: "2px 2px 0 currentColor",
};

function cloneStyleDraft(raw) {
  const norm = normalizeStyleConfig(raw);
  if (!norm) {
    return {
      preset: "ark-classic",
      dark_soft_mode: "inherit",
      tokens: {},
      custom_css: "",
      active_custom_id: "",
      saved_styles: [],
    };
  }
  return {
    preset: norm.preset || "ark-classic",
    dark_soft_mode: norm.dark_soft_mode || "inherit",
    tokens: { ...(norm.tokens || {}) },
    custom_css: norm.custom_css || "",
    active_custom_id: norm.active_custom_id || "",
    saved_styles: normalizeSavedStyles(norm.saved_styles).map((s) => JSON.parse(JSON.stringify(s))),
  };
}

function initPaletteFromState(styleCfg, personalPalette) {
  if (personalPalette?.enabled && personalPalette.light?.background && personalPalette.dark?.background) {
    return { enabled: true, light: { ...personalPalette.light }, dark: { ...personalPalette.dark } };
  }
  const activeSaved = styleCfg.active_custom_id
    ? (styleCfg.saved_styles || []).find((s) => s.id === styleCfg.active_custom_id)
    : null;
  if (activeSaved?.palette?.light?.background && activeSaved?.palette?.dark?.background) {
    return { enabled: true, light: { ...activeSaved.palette.light }, dark: { ...activeSaved.palette.dark } };
  }
  return presetToPaletteDraft(styleCfg.preset, { enabled: false });
}

function renderThumbMarkup(pal, tokens) {
  const font = FONT_PRESETS[tokens.font_preset] || FONT_PRESETS.system;
  const thumbStyle = {
    "--sp-bg": pal.background,
    "--sp-surface": pal.surface,
    "--sp-ink": pal.text,
    "--sp-line": pal.line,
    "--sp-accent": pal.accent,
    "--sp-accent-ink": onColor(pal.accent),
    "--sp-font": tokens.font_sans || font.sans,
    "--sp-display": tokens.font_display || font.display,
    "--sp-rad": RADIUS_PREVIEW_PX[tokens.radius_scale] || "8px",
    "--sp-bw": `${tokens.border_width ?? 1}px`,
    "--sp-shadow": SHADOW_PREVIEW[tokens.shadow_style] || "none",
  };
  return h("div", { class: "style-preset-thumb", style: thumbStyle, "aria-hidden": "true" },
    h("div", { class: "style-preset-thumb-bar" },
      h("span", { class: "style-preset-thumb-sample" }, "Aa"), // i18n-ignore: typography glyph specimen
      h("span", { class: "style-preset-thumb-dots" },
        h("i", { style: { background: pal.accent } }),
        h("i", { style: { background: pal.success || pal.accent } }),
        h("i", { style: { background: pal.warning || pal.accent2 || pal.accent } }))),
    h("div", { class: "style-preset-thumb-card" },
      h("span", null, "ARK"),
      h("span", { class: "style-preset-thumb-btn" }, t("style.preset.thumb_action"))));
}

/**
 * Unified "Style Design (风格设计)" studio panel.
 * Replaces the previous dual Style Studio + Personal Palette stack with one cohesive panel.
 */
export function styleEditorPanel(ctx, { registerSave, setDirty } = {}) {
  const initialOv = appearanceOverrides();
  let savedStyle = cloneStyleDraft(initialOv.style);
  let savedPalette = initPaletteFromState(savedStyle, initialOv.palette);
  let draft = cloneStyleDraft(savedStyle);
  let paletteDraft = JSON.parse(JSON.stringify(savedPalette));
  let previewing = false;
  let previewModeOverridden = false;
  let activeSubTab = "palette";
  const LOCK_ID = "style-studio";

  const currentMode = () => (document.documentElement.dataset.theme === "dark" ? "dark" : "light");
  const modStatus = () => isStyleModified({ style: draft, palette: paletteDraft, savedStyles: draft.saved_styles });
  const activeDisplayName = () => {
    const st = modStatus();
    return st.activeSaved ? st.activeSaved.name : t(getStylePreset(draft.preset).nameKey);
  };

  let previewWatch = null;
  const ensurePreviewCleanup = () => {
    if (previewWatch) return;
    previewWatch = setInterval(() => {
      if (panel.isConnected) return;
      clearInterval(previewWatch);
      previewWatch = null;
      setStylePreviewLock(LOCK_ID, false);
      if (previewModeOverridden) {
        previewModeOverridden = false;
        document.documentElement.dataset.theme = ctx.S.theme;
      }
      if (previewing) {
        previewing = false;
        ctx.applyAppearance?.();
      }
      for (const graph of ctx.graphs || []) graph._draw?.();
    }, 400);
  };

  const markChanged = (dirty = true) => {
    previewing = dirty;
    setStylePreviewLock(LOCK_ID, dirty);
    if (dirty) ensurePreviewCleanup();
    setDirty?.("override-style", dirty);
  };

  const applyDraftPreview = ({ skipHealthCheck = true } = {}) => {
    const res = applyEffectiveStyle({
      style: draft,
      palette: paletteDraft?.enabled ? paletteDraft : null,
      preview: true,
      skipHealthCheck,
      onRollback: (health) => ctx.toast(t("style.css.rollback", { reason: health.reason }), "err"),
    });
    for (const graph of ctx.graphs || []) graph._draw?.();
    return res;
  };

  const previewThemeMode = (mode) => {
    if (mode !== "light" && mode !== "dark") return;
    previewModeOverridden = mode !== ctx.S.theme;
    document.documentElement.dataset.theme = mode;
    setStylePreviewLock(LOCK_ID, true);
    ensurePreviewCleanup();
    applyDraftPreview({ skipHealthCheck: true });
    paletteTab.setEditMode(mode);
    syncModeToggle();
    renderPresetCards();
    renderCustomCards();
  };

  const modeToggleBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    "data-style-mode-toggle": "1",
    onclick: () => previewThemeMode(currentMode() === "dark" ? "light" : "dark"),
  });
  const syncModeToggle = () => {
    const dark = currentMode() === "dark";
    clear(modeToggleBtn);
    modeToggleBtn.append(icon(dark ? "sun" : "moon", "sm"), t(dark ? "style.gallery.switch_light" : "style.gallery.switch_dark"));
  };

  const statusBadge = h("span", { class: "style-status-badge", "data-style-status-badge": "1" });
  const statusDetail = h("span", { class: "style-status-detail" });
  const updateCustomBtn = h("button", {
    class: "btn sm",
    type: "button",
    hidden: true,
    "data-style-update-custom": "1",
    onclick: () => overwriteActiveCustomStyle(),
  }, icon("save", "sm"), t("style.custom.update_btn"));
  const saveCustomBtn = h("button", {
    class: "btn sm",
    type: "button",
    "data-style-save-custom": "1",
    onclick: () => openSaveCustomModal(),
  }, icon("plus", "sm"), t("style.custom.save_btn"));

  const reasonLabels = {
    palette: "style.reason.palette",
    tokens: "style.reason.tokens",
    dark_soft_mode: "style.reason.dark_soft",
    custom_css: "style.reason.css",
    preset: "style.reason.preset",
  };

  const syncStatusBar = () => {
    const st = modStatus();
    const baseName = t(getStylePreset(st.basePresetId).nameKey);
    statusBadge.className = "style-status-badge";
    statusBadge.removeAttribute("data-style-custom-badge");
    statusBadge.removeAttribute("data-style-saved-badge");
    if (st.modified) {
      statusBadge.classList.add("is-custom");
      statusBadge.setAttribute("data-style-custom-badge", "1");
      statusBadge.textContent = st.activeSaved
        ? t("style.custom.badge_modified_saved", { name: st.activeSaved.name })
        : t("style.custom.badge_modified_preset", { base: baseName });
      const parts = st.reasons.map((r) => (reasonLabels[r] ? t(reasonLabels[r]) : r));
      statusDetail.textContent = parts.length ? t("style.custom.modified_parts", { parts: parts.join(" · ") }) : "";
      saveCustomBtn.className = "primary-btn sm";
      updateCustomBtn.hidden = !st.activeSaved;
    } else if (st.activeSaved) {
      statusBadge.classList.add("is-saved");
      statusBadge.setAttribute("data-style-saved-badge", "1");
      statusBadge.textContent = t("style.custom.badge_saved", { name: st.activeSaved.name });
      statusDetail.textContent = t("style.custom.based_on", { base: baseName });
      saveCustomBtn.className = "btn sm";
      updateCustomBtn.hidden = true;
    } else {
      statusBadge.textContent = t("style.custom.badge_preset", { base: baseName });
      statusDetail.textContent = "";
      saveCustomBtn.className = "btn sm";
      updateCustomBtn.hidden = true;
    }
  };

  const selectPreset = (presetId) => {
    draft.preset = presetId;
    draft.dark_soft_mode = "inherit";
    draft.tokens = {};
    draft.custom_css = "";
    draft.active_custom_id = "";
    paletteDraft = presetToPaletteDraft(presetId, { enabled: false });
    syncControls();
    applyDraftPreview();
    markChanged(true);
  };

  const presetGrid = h("div", { class: "style-preset-grid", "data-style-presets-grid": "1" });
  const renderPresetCards = () => {
    clear(presetGrid);
    const mode = currentMode();
    const st = modStatus();
    for (const preset of STYLE_PRESETS) {
      const active = !draft.active_custom_id && draft.preset === preset.id;
      const modifiedOnThis = active && st.modified;
      presetGrid.appendChild(h("button", {
        class: `style-preset-card${active ? " is-active" : ""}${modifiedOnThis ? " is-modified" : ""}`,
        type: "button",
        "data-style-preset-card": preset.id,
        "aria-pressed": String(active),
        onclick: () => selectPreset(preset.id),
      },
      renderThumbMarkup(preset.palette[mode], preset.tokens),
      h("div", { class: "style-preset-meta" },
        h("div", { class: "style-preset-title-row" },
          h("span", { class: "style-preset-name" }, t(preset.nameKey)),
          h("span", { class: `style-preset-tag${modifiedOnThis ? " is-custom" : ""}` },
            modifiedOnThis ? t("style.custom.short_tag") : t(preset.tagKey))),
        h("p", { class: "style-preset-desc" }, t(preset.descKey)))));
    }
  };

  const customCountPill = h("span", { class: "style-control-val", "data-style-custom-count": "1" });
  const customGrid = h("div", { class: "style-preset-grid", "data-style-custom-grid": "1" });
  const customEmptyHint = h("p", { class: "style-custom-empty" }, t("style.custom.empty_hint"));

  const applyCustomStyle = (id) => {
    const applied = applySavedStyleToDraft(draft.saved_styles, id);
    if (!applied) return;
    draft = cloneStyleDraft(applied.style);
    paletteDraft = JSON.parse(JSON.stringify(applied.palette));
    syncControls();
    applyDraftPreview({ skipHealthCheck: false });
    markChanged(true);
  };

  const persistLibraryChange = async (nextStyle, nextPalette, toastMsg) => {
    try {
      const normStyle = normalizeStyleConfig(nextStyle);
      await saveAppearanceOverride({ style: normStyle || null, palette: nextPalette });
      savedStyle = cloneStyleDraft(normStyle);
      savedPalette = initPaletteFromState(savedStyle, nextPalette);
      draft = cloneStyleDraft(savedStyle);
      paletteDraft = JSON.parse(JSON.stringify(savedPalette));
      markChanged(false);
      applyEffectiveStyle({ style: savedStyle, palette: savedPalette?.enabled ? savedPalette : null, skipHealthCheck: false });
      syncControls();
      if (toastMsg) ctx.toast(toastMsg, "ok");
      return true;
    } catch (err) {
      ctx.toast(err.message || String(err), "err");
      return false;
    }
  };

  const computeNextPaletteForPersist = (styleCfg, palCfg) => {
    const st = isStyleModified({ style: styleCfg, palette: palCfg, savedStyles: styleCfg.saved_styles });
    if (palCfg?.enabled && (st.reasons.includes("palette") || Boolean(styleCfg.active_custom_id))) {
      return { enabled: true, light: { ...palCfg.light }, dark: { ...palCfg.dark } };
    }
    if (ctx.S.project?.settings?.palette?.enabled) {
      const basePal = getStylePreset(styleCfg.preset).palette;
      return { enabled: false, light: { ...basePal.light }, dark: { ...basePal.dark } };
    }
    return null;
  };

  const overwriteActiveCustomStyle = async () => {
    const st = modStatus();
    if (!st.activeSaved) return openSaveCustomModal();
    const built = buildSavedStyleEntry({
      id: st.activeSaved.id,
      name: st.activeSaved.name,
      style: draft,
      palette: paletteDraft,
      existingIds: draft.saved_styles.map((s) => s.id),
    });
    if (!built.ok) { ctx.toast(built.error, "err"); return false; }
    const res = upsertSavedStyle(draft.saved_styles, built.entry);
    if (!res.ok) { ctx.toast(t("style.custom.limit_err", { max: MAX_SAVED_STYLES }), "err"); return false; }
    return persistLibraryChange(
      { ...draft, saved_styles: res.saved_styles, active_custom_id: built.entry.id },
      built.entry.palette,
      t("style.custom.updated", { name: built.entry.name }),
    );
  };

  const openSaveCustomModal = () => {
    const check = cssTab.syncCssStatus();
    if (!check.ok) { ctx.toast(check.error, "err"); return; }
    const st = modStatus();
    const baseName = t(getStylePreset(draft.preset).nameKey);
    const defaultName = st.activeSaved
      ? `${st.activeSaved.name} ${t("style.custom.copy_suffix")}`
      : `${baseName} · ${t("style.custom.default_suffix")}`;
    const nameInput = h("input", {
      class: "input",
      type: "text",
      maxlength: String(MAX_SAVED_STYLE_NAME_LEN),
      value: defaultName.slice(0, MAX_SAVED_STYLE_NAME_LEN),
      placeholder: t("style.custom.name_placeholder"),
      "aria-label": t("style.custom.name_label"),
      "data-custom-style-name": "1",
    });
    let modalRef = null;
    const doSaveNew = async () => {
      const name = nameInput.value.trim();
      if (!name) { nameInput.focus(); return; }
      const built = buildSavedStyleEntry({
        name,
        style: draft,
        palette: paletteDraft,
        existingIds: draft.saved_styles.map((s) => s.id),
      });
      if (!built.ok) { ctx.toast(built.error, "err"); return; }
      const res = upsertSavedStyle(draft.saved_styles, built.entry);
      if (!res.ok) { ctx.toast(t("style.custom.limit_err", { max: MAX_SAVED_STYLES }), "err"); return; }
      const ok = await persistLibraryChange(
        { ...draft, saved_styles: res.saved_styles, active_custom_id: built.entry.id },
        built.entry.palette,
        t("style.custom.saved_toast", { name: built.entry.name }),
      );
      if (ok) modalRef?.close?.();
    };
    nameInput.addEventListener("keydown", (event) => {
      if (event.key === "Enter") { event.preventDefault(); doSaveNew(); }
    });
    modalRef = openModal({
      title: t("style.custom.save_modal_title"),
      body: h("div", { class: "stack" },
        h("p", { class: "settings-lead" }, t("style.custom.save_modal_hint")),
        h("label", { class: "field" }, h("span", null, t("style.custom.name_label")), nameInput),
        h("div", { class: "style-actions-row" },
          st.activeSaved && st.modified ? h("button", {
            class: "btn",
            type: "button",
            "data-custom-style-overwrite": "1",
            onclick: async () => { if (await overwriteActiveCustomStyle()) modalRef?.close?.(); },
          }, icon("save", "sm"), t("style.custom.overwrite_existing", { name: st.activeSaved.name })) : null,
          h("button", {
            class: "primary-btn",
            type: "button",
            "data-custom-style-confirm": "1",
            onclick: doSaveNew,
          }, icon("save", "sm"), t("style.custom.save_confirm")))),
    });
    setTimeout(() => { nameInput.focus(); nameInput.select(); }, 0);
  };

  const openRenameCustomModal = (entry) => {
    const input = h("input", {
      class: "input",
      type: "text",
      maxlength: String(MAX_SAVED_STYLE_NAME_LEN),
      value: entry.name,
      "aria-label": t("style.custom.name_label"),
      "data-custom-rename-input": "1",
    });
    let modalRef = null;
    const submit = async () => {
      const nextName = input.value.trim();
      if (!nextName) { input.focus(); return; }
      const res = renameSavedStyle(draft.saved_styles, entry.id, nextName);
      if (!res.ok) return;
      draft.saved_styles = res.saved_styles;
      savedStyle.saved_styles = res.saved_styles.map((s) => JSON.parse(JSON.stringify(s)));
      try {
        await saveAppearanceOverride({ style: normalizeStyleConfig(savedStyle) || null });
        syncControls();
        ctx.toast(t("style.custom.renamed", { name: nextName }), "ok");
        modalRef?.close?.();
      } catch (err) { ctx.toast(err.message || String(err), "err"); }
    };
    input.addEventListener("keydown", (event) => {
      if (event.key === "Enter") { event.preventDefault(); submit(); }
    });
    modalRef = openModal({
      title: t("style.custom.rename_title"),
      body: h("div", { class: "stack" },
        h("label", { class: "field" }, h("span", null, t("style.custom.name_label")), input),
        h("div", { class: "style-actions-row" },
          h("button", { class: "primary-btn", type: "button", "data-custom-rename-confirm": "1", onclick: submit }, t("action.save")))),
    });
    setTimeout(() => { input.focus(); input.select(); }, 0);
  };

  const removeCustomStyle = async (entry) => {
    const ok = await confirmDialog(t("style.custom.delete_confirm", { name: entry.name }), {
      title: t("action.delete"),
      confirmLabel: t("action.delete"),
      danger: true,
    });
    if (!ok) return;
    const { saved_styles: nextList } = deleteSavedStyle(draft.saved_styles, entry.id);
    draft.saved_styles = nextList;
    if (draft.active_custom_id === entry.id) draft.active_custom_id = "";
    savedStyle.saved_styles = nextList.map((s) => JSON.parse(JSON.stringify(s)));
    if (savedStyle.active_custom_id === entry.id) savedStyle.active_custom_id = "";
    try {
      await saveAppearanceOverride({ style: normalizeStyleConfig(savedStyle) || null });
      syncControls();
      ctx.toast(t("style.custom.deleted", { name: entry.name }), "ok");
    } catch (err) { ctx.toast(err.message || String(err), "err"); }
  };

  const exportSavedStyleEntry = (entry) => {
    const pack = exportStylePack({
      meta: { id: entry.id, name: entry.name, author: ctx.S.session?.user || "" },
      style: {
        preset: entry.base_preset,
        dark_soft_mode: entry.dark_soft_mode || "inherit",
        tokens: entry.tokens || {},
        custom_css: entry.custom_css || "",
      },
      palette: entry.palette || getStylePreset(entry.base_preset).palette,
    });
    download(`${entry.id || "custom-style"}.ark-style.json`, JSON.stringify(pack, null, 2), "application/json");
  };

  const renderCustomCards = () => {
    clear(customGrid);
    const list = draft.saved_styles || [];
    customCountPill.textContent = `${list.length} / ${MAX_SAVED_STYLES}`;
    customEmptyHint.hidden = list.length > 0;
    customGrid.hidden = list.length === 0;
    if (!list.length) return;
    const mode = currentMode();
    const st = modStatus();
    for (const entry of list) {
      const basePreset = getStylePreset(entry.base_preset);
      const resolvedToks = resolveStyleTokens({ preset: basePreset.id, tokens: entry.tokens });
      const pal = entry.palette?.[mode] || basePreset.palette[mode];
      const active = draft.active_custom_id === entry.id;
      const modifiedOnThis = active && st.modified;
      customGrid.appendChild(h("div", {
        class: `style-preset-card style-custom-card${active ? " is-active" : ""}${modifiedOnThis ? " is-modified" : ""}`,
        "data-style-custom-card": entry.id,
      },
      h("button", {
        class: "style-custom-card-main",
        type: "button",
        "data-style-apply-custom": entry.id,
        "aria-pressed": String(active),
        onclick: () => applyCustomStyle(entry.id),
      },
      renderThumbMarkup(pal, resolvedToks),
      h("div", { class: "style-preset-meta" },
        h("div", { class: "style-preset-title-row" },
          h("span", { class: "style-preset-name", title: entry.name }, entry.name),
          h("span", { class: `style-preset-tag${modifiedOnThis ? " is-custom" : ""}` },
            modifiedOnThis ? t("style.custom.short_tag") : (entry.custom_css ? "CSS" : t("style.custom.saved_tag")))),
        h("p", { class: "style-preset-desc" }, t("style.custom.based_on", { base: t(basePreset.nameKey) })))),
      h("div", { class: "style-custom-card-actions" },
        modifiedOnThis ? h("button", {
          class: "ghost-btn sm",
          type: "button",
          "data-custom-update": entry.id,
          title: t("style.custom.update_btn"),
          onclick: (e) => { e.stopPropagation(); overwriteActiveCustomStyle(); },
        }, icon("save", "sm"), t("style.custom.update_short")) : null,
        h("button", {
          class: "icon-btn sm",
          type: "button",
          "data-custom-rename": entry.id,
          title: t("style.custom.rename_title"),
          "aria-label": t("style.custom.rename_title"),
          onclick: (e) => { e.stopPropagation(); openRenameCustomModal(entry); },
        }, icon("edit", "sm")),
        h("button", {
          class: "icon-btn sm",
          type: "button",
          "data-custom-export": entry.id,
          title: t("style.pack.download"),
          "aria-label": t("style.pack.download"),
          onclick: (e) => { e.stopPropagation(); exportSavedStyleEntry(entry); },
        }, icon("download", "sm")),
        h("button", {
          class: "icon-btn sm",
          type: "button",
          "data-custom-delete": entry.id,
          title: t("action.delete"),
          "aria-label": t("action.delete"),
          onclick: (e) => { e.stopPropagation(); removeCustomStyle(entry); },
        }, icon("trash", "sm")))));
    }
  };

  const onAnyEdit = ({ applyPreview = true } = {}) => {
    syncStatusBar();
    renderPresetCards();
    renderCustomCards();
    if (applyPreview) applyDraftPreview();
    markChanged(true);
  };

  const paletteTab = createStylePaletteTab({
    ctx,
    getPalette: () => paletteDraft,
    onChange: () => onAnyEdit({ applyPreview: true }),
    onPreviewMode: (mode) => previewThemeMode(mode),
    onResetColors: () => {
      const st = modStatus();
      paletteDraft = st.activeSaved?.palette?.light && st.activeSaved?.palette?.dark
        ? JSON.parse(JSON.stringify(st.activeSaved.palette))
        : presetToPaletteDraft(draft.preset, { enabled: false });
      paletteTab.sync();
      onAnyEdit({ applyPreview: true });
    },
  });

  const tokensTab = createStyleTokensTab({
    getDraft: () => draft,
    onChange: () => onAnyEdit({ applyPreview: true }),
  });

  const cssTab = createStyleCssTab({
    ctx,
    getDraft: () => draft,
    getPalette: () => paletteDraft,
    getActiveName: activeDisplayName,
    isModified: () => modStatus().modified,
    onCssChange: ({ applyPreview = false } = {}) => onAnyEdit({ applyPreview }),
    onPreviewCss: () => applyDraftPreview({ skipHealthCheck: false }),
    onImportPack: (res) => {
      const preservedSaved = draft.saved_styles.map((s) => JSON.parse(JSON.stringify(s)));
      draft = cloneStyleDraft({ ...res.style, active_custom_id: "", saved_styles: preservedSaved });
      paletteDraft = res.palette
        ? { enabled: res.palette.enabled !== false, light: { ...res.palette.light }, dark: { ...res.palette.dark } }
        : presetToPaletteDraft(draft.preset, { enabled: false });
      syncControls();
      applyDraftPreview({ skipHealthCheck: false });
      markChanged(true);
    },
  });

  const tabDefs = [
    { id: "palette", labelKey: "style.tab.palette", panel: paletteTab.el },
    { id: "tokens", labelKey: "style.tab.tokens", panel: tokensTab.el },
    { id: "css", labelKey: "style.tab.css", panel: cssTab.el },
  ];
  const tabBtns = new Map();
  const selectSubTab = (id) => {
    activeSubTab = id;
    for (const def of tabDefs) {
      const on = def.id === id;
      const btn = tabBtns.get(def.id);
      if (btn) { btn.classList.toggle("is-on", on); btn.setAttribute("aria-selected", String(on)); }
      def.panel.hidden = !on;
    }
  };
  const tabStrip = h("div", { class: "style-tabs-bar", role: "tablist", "data-style-tabs": "1" },
    ...tabDefs.map((def) => {
      const btn = h("button", {
        class: "style-tab-btn",
        type: "button",
        role: "tab",
        "data-style-tab": def.id,
        "aria-selected": String(def.id === activeSubTab),
        onclick: () => selectSubTab(def.id),
      }, t(def.labelKey));
      tabBtns.set(def.id, btn);
      return btn;
    }));
  const tabBody = h("div", { class: "style-tab-body" }, ...tabDefs.map((d) => d.panel));
  selectSubTab(activeSubTab);

  const safeNotice = h("div", { class: "style-sub-box", hidden: !isSafeStyleActive() },
    h("div", { class: "style-sub-head" },
      h("span", { class: "style-sub-title" }, t("style.safe.active")),
      h("button", {
        class: "btn sm",
        type: "button",
        onclick: () => { resumeCustomStyle(); safeNotice.hidden = true; },
      }, t("style.safe.resume"))));

  const save = async () => {
    const check = cssTab.syncCssStatus();
    if (!check.ok) { ctx.toast(check.error, "err"); return false; }
    return persistLibraryChange(draft, computeNextPaletteForPersist(draft, paletteDraft), t("style.saved"));
  };

  const resetAll = async () => {
    const preservedSaved = draft.saved_styles.map((s) => JSON.parse(JSON.stringify(s)));
    const nextStyle = cloneStyleDraft({ ...DEFAULT_STYLE_CONFIG, saved_styles: preservedSaved });
    const nextPalette = ctx.S.project?.settings?.palette?.enabled
      ? presetToPaletteDraft("ark-classic", { enabled: false })
      : null;
    await persistLibraryChange(nextStyle, nextPalette, t("style.reset_done"));
  };

  const discard = () => {
    draft = cloneStyleDraft(savedStyle);
    paletteDraft = JSON.parse(JSON.stringify(savedPalette));
    if (previewModeOverridden) {
      previewModeOverridden = false;
      document.documentElement.dataset.theme = ctx.S.theme;
    }
    syncControls();
    markChanged(false);
    ctx.applyAppearance?.();
  };

  const syncControls = () => {
    syncModeToggle();
    syncStatusBar();
    renderPresetCards();
    renderCustomCards();
    paletteTab.sync();
    tokensTab.sync();
    cssTab.sync();
    safeNotice.hidden = !isSafeStyleActive();
  };

  const agentPromptTopBtn = h("button", {
    class: "btn sm",
    type: "button",
    "data-style-agent-prompt": "1",
    onclick: () => cssTab.copyAgentPrompt(),
  }, icon("sparkles", "sm"), t("style.agent.top_btn"));

  const galleryBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    "data-style-gallery-btn": "1",
    onclick: () => openStyleReviewGallery({ getDraft: () => draft, onPickPreset: selectPreset, onSave: save }),
  }, icon("palette", "sm"), t("style.gallery.open"));

  const resetBtn = h("button", {
    class: "ghost-btn sm",
    type: "button",
    "data-style-reset-btn": "1",
    onclick: resetAll,
  }, icon("refresh", "sm"), t("style.reset"));

  const panel = h("section", {
    class: "panel settings-panel style-studio-panel",
    "data-style-editor-root": "1",
  },
  h("div", { class: "panel-head" },
    h("h3", null, t("style.design.title")),
    h("div", { class: "panel-head-actions" }, modeToggleBtn, agentPromptTopBtn, galleryBtn, resetBtn)),
  h("p", { class: "settings-lead" }, t("style.design.lead")),
  h("div", { class: "style-status-bar", "data-style-status-bar": "1" },
    h("div", { class: "style-status-copy" }, statusBadge, statusDetail),
    h("div", { class: "style-actions-row" }, updateCustomBtn, saveCustomBtn)),
  safeNotice,
  presetGrid,
  h("div", { class: "style-custom-section", "data-style-custom-section": "1" },
    h("div", { class: "style-sub-head" },
      h("span", { class: "style-sub-title" }, t("style.custom.library_title")),
      customCountPill),
    customEmptyHint,
    customGrid),
  tabStrip,
  tabBody);

  syncControls();

  const onThemeChange = () => {
    if (!panel.isConnected) { window.removeEventListener("ark:theme-applied", onThemeChange); return; }
    syncModeToggle();
    paletteTab.setEditMode(currentMode());
    renderPresetCards();
    renderCustomCards();
  };
  const onOverrides = () => {
    if (!panel.isConnected) { window.removeEventListener(APPEARANCE_CHANGED, onOverrides); return; }
    if (!previewing) {
      const ov = appearanceOverrides();
      savedStyle = cloneStyleDraft(ov.style);
      savedPalette = initPaletteFromState(savedStyle, ov.palette);
      draft = cloneStyleDraft(savedStyle);
      paletteDraft = JSON.parse(JSON.stringify(savedPalette));
      syncControls();
    }
  };
  window.addEventListener("ark:theme-applied", onThemeChange);
  window.addEventListener(APPEARANCE_CHANGED, onOverrides);

  registerSave?.("override-style", {
    section: "uiTheme",
    label: t("style.design.title"),
    save,
    discard,
    root: panel,
  });

  return { panel, save, discard, getDraft: () => draft, getPaletteDraft: () => paletteDraft };
}
