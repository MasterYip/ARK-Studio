// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure custom saved styles library & preset modification detector (T-0723 Phase 4, D-0587).
// Zero DOM imports so it can be tested cleanly in Node without a browser.

import {
  MAX_SAVED_STYLES,
  MAX_SAVED_STYLE_NAME_LEN,
  PALETTE_COLOR_KEYS,
  normalizeSavedStyleEntry,
  normalizeSavedStyles,
  normalizeStyleTokens,
  validateCustomCss,
} from "./style-tokens-model.js";
import { getStylePreset, resolveStyleTokens } from "./style-presets.js";

const HEX = /^#[0-9a-f]{6}$/i;
const RESOLVED_TOKEN_KEYS = [
  "font_preset",
  "font_sans",
  "font_display",
  "font_mono",
  "type_scale",
  "radius_scale",
  "border_width",
  "shadow_style",
  "density",
  "motion_scale",
  "surface_blur",
  "card_bg_mode",
];
const CORE_PALETTE_KEYS = [
  "accent", "accent2", "accent_soft", "background", "surface", "text", "muted", "line",
  "success", "warning", "danger",
];
const OPTIONAL_SEMANTIC_KEYS = ["unread", "running", "comment", "assigned"];

function cloneModeColors(modeObj) {
  if (!modeObj || typeof modeObj !== "object") return {};
  const out = {};
  if (typeof modeObj.preset === "string" && modeObj.preset.trim()) out.preset = modeObj.preset.trim().toLowerCase();
  for (const key of PALETTE_COLOR_KEYS) {
    if (typeof modeObj[key] === "string" && HEX.test(modeObj[key].trim())) {
      out[key] = modeObj[key].trim().toLowerCase();
    }
  }
  return out;
}

/** Build a clean palette draft seeded from a built-in style preset. */
export function presetToPaletteDraft(presetId, { enabled = false } = {}) {
  const preset = getStylePreset(presetId);
  return {
    enabled: Boolean(enabled),
    light: cloneModeColors(preset.palette.light),
    dark: cloneModeColors(preset.palette.dark),
  };
}

/**
 * Resolve the effective Light + Dark palette represented by a (style, palette) pair.
 * Guarantees a complete `{ enabled, light, dark }` object for previews, diffs, and saving.
 */
export function resolveEffectivePaletteForStyle(style = null, palette = null) {
  if (palette && palette.enabled && palette.light?.background && palette.dark?.background) {
    return {
      enabled: true,
      light: cloneModeColors(palette.light),
      dark: cloneModeColors(palette.dark),
    };
  }
  const savedList = Array.isArray(style?.saved_styles) ? style.saved_styles : [];
  const activeSaved = style?.active_custom_id
    ? savedList.find((item) => item.id === style.active_custom_id) || null
    : null;
  if (activeSaved?.palette?.light?.background && activeSaved?.palette?.dark?.background) {
    return {
      enabled: true,
      light: cloneModeColors(activeSaved.palette.light),
      dark: cloneModeColors(activeSaved.palette.dark),
    };
  }
  const preset = getStylePreset(style?.preset);
  return {
    enabled: preset.id !== "ark-classic",
    light: cloneModeColors(preset.palette.light),
    dark: cloneModeColors(preset.palette.dark),
  };
}

function normHex(v) {
  return typeof v === "string" && HEX.test(v.trim()) ? v.trim().toLowerCase() : "";
}

function modeColorsEqual(a, b) {
  for (const key of CORE_PALETTE_KEYS) {
    if (normHex(a?.[key]) !== normHex(b?.[key])) return false;
  }
  for (const key of OPTIONAL_SEMANTIC_KEYS) {
    if (normHex(a?.[key]) !== normHex(b?.[key])) return false;
  }
  return true;
}

export function palettesEqual(a, b) {
  if (!a || !b) return false;
  return modeColorsEqual(a.light, b.light) && modeColorsEqual(a.dark, b.dark);
}

function tokenValEqual(a, b) {
  if (typeof a === "number" && typeof b === "number") return Math.abs(a - b) < 1e-4;
  return String(a ?? "") === String(b ?? "");
}

function resolvedTokensEqual(a, b) {
  for (const key of RESOLVED_TOKEN_KEYS) {
    if (!tokenValEqual(a?.[key], b?.[key])) return false;
  }
  return true;
}

/**
 * Determine whether the active style draft has been modified relative to its
 * baseline (either its active saved custom style or its built-in preset).
 * Returns `{ modified, kind, basePresetId, activeSaved, reasons }`.
 */
export function isStyleModified({ style = null, palette = null, savedStyles = null } = {}) {
  const list = Array.isArray(savedStyles)
    ? savedStyles
    : (Array.isArray(style?.saved_styles) ? style.saved_styles : []);
  const activeSaved = style?.active_custom_id
    ? list.find((item) => item && item.id === style.active_custom_id) || null
    : null;
  const currentPresetId = getStylePreset(style?.preset).id;
  const reasons = [];

  if (activeSaved) {
    const savedPresetId = getStylePreset(activeSaved.base_preset).id;
    if (currentPresetId !== savedPresetId) reasons.push("preset");
    if ((style?.dark_soft_mode || "inherit") !== (activeSaved.dark_soft_mode || "inherit")) {
      reasons.push("dark_soft_mode");
    }
    const curTokens = resolveStyleTokens({ preset: currentPresetId, tokens: style?.tokens });
    const baseTokens = resolveStyleTokens({ preset: savedPresetId, tokens: activeSaved.tokens });
    if (!resolvedTokensEqual(curTokens, baseTokens)) reasons.push("tokens");
    if (String(style?.custom_css || "").trim() !== String(activeSaved.custom_css || "").trim()) {
      reasons.push("custom_css");
    }
    const curPalette = resolveEffectivePaletteForStyle(style, palette);
    const basePalette = activeSaved.palette?.light && activeSaved.palette?.dark
      ? activeSaved.palette
      : getStylePreset(savedPresetId).palette;
    if (!palettesEqual(curPalette, basePalette)) reasons.push("palette");
    return {
      modified: reasons.length > 0,
      kind: "saved",
      basePresetId: savedPresetId,
      activeSaved,
      reasons,
    };
  }

  const preset = getStylePreset(currentPresetId);
  if ((style?.dark_soft_mode || "inherit") !== "inherit") reasons.push("dark_soft_mode");
  const curTokens = resolveStyleTokens({ preset: preset.id, tokens: style?.tokens });
  const baseTokens = resolveStyleTokens({ preset: preset.id });
  if (!resolvedTokensEqual(curTokens, baseTokens)) reasons.push("tokens");
  if (String(style?.custom_css || "").trim()) reasons.push("custom_css");
  if (palette && palette.enabled && palette.light?.background && palette.dark?.background) {
    if (!palettesEqual(palette, preset.palette)) reasons.push("palette");
  }
  return {
    modified: reasons.length > 0,
    kind: "preset",
    basePresetId: preset.id,
    activeSaved: null,
    reasons,
  };
}

/** Generate a safe unique ASCII identifier for a saved custom style. */
export function createSavedStyleId(name = "", existingIds = []) {
  const taken = new Set(Array.isArray(existingIds) ? existingIds : []);
  const slug = String(name || "")
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 28);
  const stamp = Date.now().toString(36).slice(-5);
  const prefix = slug ? `custom-${slug}` : `custom-style`;
  let candidate = `${prefix}-${stamp}`.slice(0, 64);
  let seq = 1;
  while (taken.has(candidate)) {
    seq += 1;
    candidate = `${prefix}-${stamp}-${seq}`.slice(0, 64);
  }
  return candidate;
}

/** Compact token overrides against a base preset so stored JSON stays minimal. */
function diffTokensAgainstPreset(presetId, rawTokens) {
  const clean = normalizeStyleTokens(rawTokens);
  const base = resolveStyleTokens({ preset: presetId });
  const out = {};
  for (const [key, val] of Object.entries(clean)) {
    if (!tokenValEqual(val, base[key])) out[key] = val;
  }
  return out;
}

/**
 * Snapshot the active style + palette into a self-contained saved custom style entry.
 * Returns `{ ok, error, entry }`.
 */
export function buildSavedStyleEntry({
  id = "",
  name = "",
  style = null,
  palette = null,
  existingIds = [],
  now = new Date().toISOString(),
} = {}) {
  const cleanName = String(name || "").trim();
  if (!cleanName) return { ok: false, error: "empty_name", entry: null };
  if (cleanName.length > MAX_SAVED_STYLE_NAME_LEN) return { ok: false, error: "name_too_long", entry: null };
  const cssCheck = validateCustomCss(typeof style?.custom_css === "string" ? style.custom_css : "");
  if (!cssCheck.ok) return { ok: false, error: cssCheck.error, entry: null };

  const basePreset = getStylePreset(style?.preset).id;
  const effPal = resolveEffectivePaletteForStyle(style, palette);
  const fullPal = {
    enabled: true,
    light: { preset: "custom", ...cloneModeColors(effPal.light) },
    dark: { preset: "custom", ...cloneModeColors(effPal.dark) },
  };
  const entryId = id && /^[A-Za-z0-9_-]{1,64}$/.test(id) ? id : createSavedStyleId(cleanName, existingIds);
  const candidate = {
    id: entryId,
    name: cleanName,
    base_preset: basePreset,
    dark_soft_mode: style?.dark_soft_mode || "inherit",
    tokens: diffTokensAgainstPreset(basePreset, style?.tokens),
    palette: fullPal,
    custom_css: cssCheck.css,
    updated_at: String(now || "").slice(0, 40),
  };
  const normalized = normalizeSavedStyleEntry(candidate);
  if (!normalized) return { ok: false, error: "invalid_entry", entry: null };
  return { ok: true, error: "", entry: normalized };
}

/** Add a new saved style or overwrite an existing one with the same id. */
export function upsertSavedStyle(savedStyles, entry) {
  const list = normalizeSavedStyles(savedStyles);
  const clean = normalizeSavedStyleEntry(entry);
  if (!clean) return { ok: false, error: "invalid_entry", saved_styles: list, entry: null };
  const idx = list.findIndex((item) => item.id === clean.id);
  if (idx >= 0) {
    const next = list.slice();
    next[idx] = clean;
    return { ok: true, error: "", saved_styles: next, entry: clean };
  }
  if (list.length >= MAX_SAVED_STYLES) {
    return { ok: false, error: "limit_reached", saved_styles: list, entry: null };
  }
  return { ok: true, error: "", saved_styles: [...list, clean], entry: clean };
}

/** Rename an existing saved custom style by id. */
export function renameSavedStyle(savedStyles, id, newName) {
  const list = normalizeSavedStyles(savedStyles);
  const cleanName = String(newName || "").trim();
  if (!cleanName) return { ok: false, error: "empty_name", saved_styles: list };
  if (cleanName.length > MAX_SAVED_STYLE_NAME_LEN) return { ok: false, error: "name_too_long", saved_styles: list };
  const idx = list.findIndex((item) => item.id === id);
  if (idx < 0) return { ok: false, error: "not_found", saved_styles: list };
  const updated = normalizeSavedStyleEntry({ ...list[idx], name: cleanName, updated_at: new Date().toISOString() });
  if (!updated) return { ok: false, error: "invalid_name", saved_styles: list };
  const next = list.slice();
  next[idx] = updated;
  return { ok: true, error: "", saved_styles: next, entry: updated };
}

/** Remove a saved custom style by id. */
export function deleteSavedStyle(savedStyles, id) {
  const list = normalizeSavedStyles(savedStyles);
  const next = list.filter((item) => item.id !== id);
  return { removed: next.length !== list.length, saved_styles: next };
}

/** Build a complete (style, palette) draft by applying a saved custom style. */
export function applySavedStyleToDraft(savedStyles, id) {
  const list = normalizeSavedStyles(savedStyles);
  const entry = list.find((item) => item.id === id) || null;
  if (!entry) return null;
  const preset = getStylePreset(entry.base_preset);
  const palette = entry.palette?.light && entry.palette?.dark
    ? {
      enabled: true,
      light: cloneModeColors(entry.palette.light),
      dark: cloneModeColors(entry.palette.dark),
    }
    : presetToPaletteDraft(preset.id, { enabled: preset.id !== "ark-classic" });
  return {
    entry,
    style: {
      preset: preset.id,
      dark_soft_mode: entry.dark_soft_mode || "inherit",
      tokens: { ...(entry.tokens || {}) },
      custom_css: entry.custom_css || "",
      active_custom_id: entry.id,
      saved_styles: list,
    },
    palette,
  };
}
