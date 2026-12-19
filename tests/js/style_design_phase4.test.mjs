// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0723 Phase 4 (D-0587) unit tests:
// - Modified-state detection (isStyleModified) for presets, saved custom styles, and legacy palettes
// - Saved custom styles CRUD, persistence normalization, and 20-item cap
// - Agent Style Customization Prompt generation (ZH & EN, CSS dictionary, snapshot, safety rules)
// - Unified Style Design integration in Settings (no duplicate palette panel, EN/ZH i18n parity)

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import {
  MAX_SAVED_STYLES,
  STYLE_SCHEMA_VERSION,
  normalizeSavedStyles,
  normalizeStyleConfig,
} from "../../ark_studio/web/js/style-tokens-model.js";
import { getStylePreset } from "../../ark_studio/web/js/style-presets.js";
import {
  applySavedStyleToDraft,
  buildSavedStyleEntry,
  deleteSavedStyle,
  isStyleModified,
  presetToPaletteDraft,
  renameSavedStyle,
  upsertSavedStyle,
} from "../../ark_studio/web/js/style-custom-library.js";
import {
  ARK_STYLE_CSS_TOKENS,
  buildAgentStylePrompt,
} from "../../ark_studio/web/js/style-prompt-builder.js";
import { normalizeOverrides } from "../../ark_studio/web/js/appearance-overrides.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const WEB = (rel) => readFileSync(new URL(`../../ark_studio/web/${rel}`, import.meta.url), "utf8");

test("isStyleModified detects palette, structural token, dark_soft_mode, and Custom CSS edits on a preset", () => {
  const baseStyle = { preset: "editorial-paper", dark_soft_mode: "inherit", tokens: {}, custom_css: "" };
  const basePal = presetToPaletteDraft("editorial-paper", { enabled: false });

  // Unmodified preset
  const clean = isStyleModified({ style: baseStyle, palette: basePal });
  assert.equal(clean.modified, false);
  assert.equal(clean.kind, "preset");
  assert.equal(clean.basePresetId, "editorial-paper");
  assert.deepEqual(clean.reasons, []);

  // Modifying a structural token marks modified -> reverting to preset default clears it
  const modToken = isStyleModified({
    style: { ...baseStyle, tokens: { radius_scale: "large" } },
    palette: basePal,
  });
  assert.equal(modToken.modified, true);
  assert.ok(modToken.reasons.includes("tokens"));

  const revertedToken = isStyleModified({
    style: { ...baseStyle, tokens: { radius_scale: "small" } }, // editorial-paper default is "small"
    palette: basePal,
  });
  assert.equal(revertedToken.modified, false);

  // Modifying dark_soft_mode marks modified
  const modSoft = isStyleModified({ style: { ...baseStyle, dark_soft_mode: "off" }, palette: basePal });
  assert.equal(modSoft.modified, true);
  assert.ok(modSoft.reasons.includes("dark_soft_mode"));

  // Adding Custom CSS marks modified
  const modCss = isStyleModified({ style: { ...baseStyle, custom_css: ".sf-card { border-width: 2px; }" }, palette: basePal });
  assert.equal(modCss.modified, true);
  assert.ok(modCss.reasons.includes("custom_css"));

  // Modifying palette color marks modified (including legacy personal palette on ark-classic)
  const customPal = presetToPaletteDraft("editorial-paper", { enabled: true });
  customPal.light.accent = "#7c3aed";
  const modPal = isStyleModified({ style: baseStyle, palette: customPal });
  assert.equal(modPal.modified, true);
  assert.ok(modPal.reasons.includes("palette"));

  // Backward compatibility: existing user with personal palette override and no style config
  const legacyPal = presetToPaletteDraft("ark-classic", { enabled: true });
  legacyPal.light.accent = "#047857";
  const legacyCheck = isStyleModified({ style: null, palette: legacyPal });
  assert.equal(legacyCheck.modified, true);
  assert.equal(legacyCheck.basePresetId, "ark-classic");
  assert.ok(legacyCheck.reasons.includes("palette"));
});

test("saved custom styles CRUD: save, apply, detect drift, update, rename, delete, and persist via normalizeOverrides", () => {
  const pal = presetToPaletteDraft("editorial-paper", { enabled: true });
  pal.light.accent = "#9333ea";
  pal.dark.accent = "#c084fc";
  const draftStyle = {
    preset: "editorial-paper",
    dark_soft_mode: "off",
    tokens: { radius_scale: "large", border_width: 1.5 },
    custom_css: ".sf-card { border-width: 1.5px; }",
  };

  // 1. Build & save new custom style
  const built = buildSavedStyleEntry({ name: "暖光紫韵", style: draftStyle, palette: pal, now: "2026-12-16T09:30:00Z" });
  assert.equal(built.ok, true);
  assert.equal(built.entry.name, "暖光紫韵");
  assert.equal(built.entry.base_preset, "editorial-paper");
  assert.equal(built.entry.palette.light.accent, "#9333ea");
  assert.equal(built.entry.palette.dark.accent, "#c084fc");

  const added = upsertSavedStyle([], built.entry);
  assert.equal(added.ok, true);
  assert.equal(added.saved_styles.length, 1);

  // 2. Persist through appearance-overrides normalization
  const persisted = normalizeOverrides({
    style: { ...draftStyle, active_custom_id: built.entry.id, saved_styles: added.saved_styles },
    palette: built.entry.palette,
  });
  assert.equal(persisted.style.active_custom_id, built.entry.id);
  assert.equal(persisted.style.saved_styles.length, 1);
  assert.equal(persisted.style.saved_styles[0].name, "暖光紫韵");

  // 3. Apply saved custom style -> unmodified relative to itself
  const applied = applySavedStyleToDraft(persisted.style.saved_styles, built.entry.id);
  assert.ok(applied);
  assert.equal(applied.style.active_custom_id, built.entry.id);
  assert.equal(applied.palette.light.accent, "#9333ea");
  const atRest = isStyleModified({ style: applied.style, palette: applied.palette });
  assert.equal(atRest.modified, false);
  assert.equal(atRest.kind, "saved");
  assert.equal(atRest.activeSaved.id, built.entry.id);

  // 4. Modify applied saved style -> detected as modified relative to saved style
  const tweaked = isStyleModified({
    style: { ...applied.style, tokens: { ...applied.style.tokens, density: "compact" } },
    palette: applied.palette,
  });
  assert.equal(tweaked.modified, true);
  assert.equal(tweaked.kind, "saved");
  assert.ok(tweaked.reasons.includes("tokens"));

  // 5. Overwrite/update in place
  const updatedBuild = buildSavedStyleEntry({
    id: built.entry.id,
    name: built.entry.name,
    style: { ...applied.style, tokens: { ...applied.style.tokens, density: "compact" } },
    palette: applied.palette,
  });
  const overwritten = upsertSavedStyle(persisted.style.saved_styles, updatedBuild.entry);
  assert.equal(overwritten.ok, true);
  assert.equal(overwritten.saved_styles.length, 1);
  assert.equal(overwritten.saved_styles[0].tokens.density, "compact");

  // 6. Rename saved custom style
  const renamed = renameSavedStyle(overwritten.saved_styles, built.entry.id, "京都夜读");
  assert.equal(renamed.ok, true);
  assert.equal(renamed.saved_styles[0].name, "京都夜读");

  // 7. Delete saved custom style & ensure dangling active_custom_id is stripped by normalizeStyleConfig
  const deleted = deleteSavedStyle(renamed.saved_styles, built.entry.id);
  assert.equal(deleted.removed, true);
  assert.equal(deleted.saved_styles.length, 0);
  const afterDelete = normalizeStyleConfig({
    preset: "ark-classic",
    active_custom_id: built.entry.id,
    saved_styles: deleted.saved_styles,
  });
  assert.equal(afterDelete, null, "empty defaults + no saved styles should normalize to null");
});

test("saved_styles enforces MAX_SAVED_STYLES (20) cap, deduplicates ids, and keeps ark-classic style when library non-empty", () => {
  const many = [];
  for (let i = 0; i < MAX_SAVED_STYLES + 5; i += 1) {
    many.push({ id: `s_${i}`, name: `Style ${i}`, base_preset: "ark-classic" });
  }
  const normalized = normalizeSavedStyles(many);
  assert.equal(normalized.length, MAX_SAVED_STYLES);

  // Upserting a 21st distinct item returns limit_reached
  const extra = buildSavedStyleEntry({ name: "Overflow", style: { preset: "ark-classic" }, existingIds: normalized.map((s) => s.id) });
  assert.equal(extra.ok, true);
  const res = upsertSavedStyle(normalized, extra.entry);
  assert.equal(res.ok, false);
  assert.equal(res.error, "limit_reached");

  // Default ark-classic preset with saved_styles is NOT dropped to null
  const kept = normalizeStyleConfig({ preset: "ark-classic", saved_styles: [normalized[0]] });
  assert.ok(kept);
  assert.equal(kept.saved_styles.length, 1);
});

test("buildAgentStylePrompt outputs complete ZH and EN prompts with CSS dictionary, snapshot, and safety rules", () => {
  const style = {
    preset: "soft-glass",
    tokens: { radius_scale: "large", surface_blur: 14 },
    custom_css: ".sf-card { border-width: 1.5px; }",
  };
  const palette = getStylePreset("soft-glass").palette;

  const requiredTokens = [
    "--bg", "--bg-soft", "--card", "--ink", "--sub", "--line",
    "--accent", "--accent-2", "--accent-soft",
    "--sem-unread", "--sem-running", "--sem-ok", "--sem-warn", "--sem-error",
    "--radius-xs", "--shadow-xs", "--font-sans", "--font-display", "--font-mono", "--surface-blur",
  ];
  assert.ok(ARK_STYLE_CSS_TOKENS.surfaces.length >= 6);

  const zhPrompt = buildAgentStylePrompt({
    lang: "zh",
    style,
    palette: { enabled: true, ...palette },
    activeName: "柔雾磨砂",
    isModified: true,
    userGoal: "京都茶室低饱和磨砂风格",
  });
  assert.match(zhPrompt, /ARK Studio 风格定制协作 Prompt/);
  assert.match(zhPrompt, /京都茶室低饱和磨砂风格/);
  assert.ok(zhPrompt.includes(STYLE_SCHEMA_VERSION));
  assert.match(zhPrompt, /"base_preset": "soft-glass"/);
  assert.match(zhPrompt, /#topbar/);
  assert.match(zhPrompt, /@import/);
  assert.match(zhPrompt, /WCAG AA/);
  for (const tok of requiredTokens) {
    assert.ok(zhPrompt.includes(tok), `ZH prompt missing CSS token ${tok}`);
  }

  const enPrompt = buildAgentStylePrompt({
    lang: "en",
    style,
    palette: { enabled: true, ...palette },
    activeName: "Soft Glass",
    isModified: false,
    userGoal: "Nordic high-contrast workspace",
  });
  assert.match(enPrompt, /ARK Studio Style Customization Prompt/);
  assert.match(enPrompt, /Nordic high-contrast workspace/);
  assert.ok(enPrompt.includes(STYLE_SCHEMA_VERSION));
  assert.match(enPrompt, /"base_preset": "soft-glass"/);
  assert.match(enPrompt, /#topbar/);
  assert.match(enPrompt, /WCAG AA/);
  for (const tok of requiredTokens) {
    assert.ok(enPrompt.includes(tok), `EN prompt missing CSS token ${tok}`);
  }
});

test("Settings uiTheme mounts single unified Style Design panel with zero duplicate palette panel and EN/ZH i18n parity", () => {
  const settingsSrc = WEB("js/views/settings.js");
  assert.match(settingsSrc, /uiTheme:\s*\[styleEditorPanel\(ctx,\s*\{\s*registerSave,\s*setDirty\s*\}\)\.panel\]/);
  assert.doesNotMatch(settingsSrc, /personalPaletteEditor/, "legacy duplicate personalPaletteEditor must be removed");
  assert.doesNotMatch(settingsSrc, /buildPaletteEditor/, "legacy buildPaletteEditor must be removed from settings.js");

  const editorSrc = WEB("js/style-editor-panel.js");
  assert.doesNotMatch(editorSrc, /\bwindow\.(confirm|prompt)\(/, "style-editor-panel must not use raw window.confirm/prompt");
  assert.match(editorSrc, /data-style-custom-badge/);
  assert.match(editorSrc, /data-style-save-custom/);
  assert.match(editorSrc, /data-style-agent-prompt/);

  assert.equal(ZH["style.design.title"], "风格设计");
  assert.equal(EN["style.design.title"], "Style Design");
  assert.equal(ZH["settings.override.palette_title"], "风格设计");
  assert.equal(EN["settings.override.palette_title"], "Style Design");

  const enKeys = Object.keys(EN).filter((k) => k.startsWith("style."));
  const zhKeys = Object.keys(ZH).filter((k) => k.startsWith("style."));
  assert.deepEqual(enKeys.filter((k) => !(k in ZH)), [], "style.* keys missing in ZH");
  assert.deepEqual(zhKeys.filter((k) => !(k in EN)), [], "style.* keys missing in EN");
});
