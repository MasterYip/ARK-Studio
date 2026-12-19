// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0742 (D-0624): preset colour schemes for the Style Design palette tab.
// Run: NODE_OPTIONS="--experimental-vm-modules" node --test tests/js/style_color_schemes.test.mjs

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import {
  COLOR_SCHEMES,
  SCHEME_COLOR_KEYS,
  applyColorScheme,
  getColorScheme,
} from "../../ark_studio/web/js/style-color-schemes.js";
import { contrast, onColor, paletteMode, paletteTokens } from "../../ark_studio/web/js/appearance.js";
import { isStyleModified, presetToPaletteDraft, buildSavedStyleEntry } from "../../ark_studio/web/js/style-custom-library.js";
import { PALETTE_COLOR_KEYS } from "../../ark_studio/web/js/style-tokens-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const WEB = (rel) => readFileSync(new URL(`../../ark_studio/web/${rel}`, import.meta.url), "utf8");
const HEX = /^#[0-9a-f]{6}$/;
const SEM_ROLES = ["unread", "seen", "warn", "error", "ok", "running", "info", "comment", "assigned"];

test("10-12 schemes with unique ids, complete Light + Dark colours, and EN/ZH names", () => {
  assert.ok(COLOR_SCHEMES.length >= 10 && COLOR_SCHEMES.length <= 12);
  assert.equal(new Set(COLOR_SCHEMES.map((s) => s.id)).size, COLOR_SCHEMES.length);
  for (const key of SCHEME_COLOR_KEYS) assert.ok(PALETTE_COLOR_KEYS.includes(key), `${key} is a persisted palette key`);
  for (const sch of COLOR_SCHEMES) {
    assert.ok(EN[sch.nameKey] && ZH[sch.nameKey], `${sch.nameKey} has EN + ZH names`);
    assert.notEqual(EN[sch.nameKey], ZH[sch.nameKey]);
    for (const mode of ["light", "dark"]) {
      for (const key of SCHEME_COLOR_KEYS) assert.match(sch[mode][key], HEX, `${sch.id}.${mode}.${key}`);
      assert.equal(paletteMode(sch[mode]), mode, `${sch.id}.${mode} background matches its mode`);
    }
  }
  for (const key of ["style.scheme.title", "style.scheme.hint", "style.scheme.applied"]) {
    assert.ok(EN[key] && ZH[key], key);
  }
});

test("WCAG AA (>= 4.5:1) holds for every scheme in Light and Dark", () => {
  for (const sch of COLOR_SCHEMES) {
    for (const mode of ["light", "dark"]) {
      const c = sch[mode];
      const tk = paletteTokens({ ...c, preset: "custom" }, false);
      const label = `${sch.id}.${mode}`;
      const pairs = [
        ["text on background", c.text, c.background],
        ["text on surface", c.text, c.surface],
        ["sub-text on background", c.muted, c.background],
        ["sub-text on surface", c.muted, c.surface],
        ["on-colour over primary button", onColor(c.accent), c.accent],
        ["secondary on background", c.accent2, c.background],
        ["secondary on surface", c.accent2, c.surface],
        ["--accent-ink on --accent", tk["--accent-ink"], tk["--accent"]],
        ["--btn-ink on --btn", tk["--btn-ink"], tk["--btn"]],
      ];
      for (const role of SEM_ROLES) {
        pairs.push([`--sem-${role}-solid`, tk[`--sem-${role}-solid`], tk[`--sem-on-${role}`]]);
        pairs.push([`--sem-${role} on bg`, tk[`--sem-${role}`], tk[`--sem-${role}-bg`]]);
      }
      for (const [what, fg, bg] of pairs) {
        assert.ok(contrast(fg, bg) >= 4.5, `${label} ${what}: ${contrast(fg, bg).toFixed(2)}`);
      }
    }
  }
});

test("applyColorScheme only changes palette colours; tokens and Custom CSS stay put", () => {
  const style = {
    preset: "editorial-paper",
    dark_soft_mode: "on",
    tokens: { radius_scale: "large", font_preset: "serif" },
    custom_css: ".card { letter-spacing: .01em; }",
  };
  const styleBefore = JSON.stringify(style);
  const palette = presetToPaletteDraft("editorial-paper", { enabled: false });
  const out = applyColorScheme(palette, "emerald");
  assert.equal(out, palette);
  assert.equal(JSON.stringify(style), styleBefore);
  assert.equal(palette.enabled, true);
  const sch = getColorScheme("emerald");
  for (const mode of ["light", "dark"]) {
    assert.equal(palette[mode].preset, "custom");
    for (const key of SCHEME_COLOR_KEYS) assert.equal(palette[mode][key], sch[mode][key]);
  }
  assert.equal(applyColorScheme(palette, "no-such-scheme"), null);
  assert.equal(palette.light.accent, sch.light.accent);
});

test("applying a scheme shows the modified badge state; reset returns to the preset", () => {
  const style = { preset: "ark-classic", dark_soft_mode: "inherit", tokens: {}, custom_css: "" };
  const palette = presetToPaletteDraft("ark-classic", { enabled: false });
  assert.equal(isStyleModified({ style, palette }).modified, false);
  applyColorScheme(palette, "violet");
  const st = isStyleModified({ style, palette });
  assert.equal(st.modified, true);
  assert.deepEqual(st.reasons, ["palette"]);
  assert.equal(st.basePresetId, "ark-classic");
  assert.equal(isStyleModified({ style, palette: presetToPaletteDraft("ark-classic") }).modified, false);
});

test("applying a scheme on a saved custom style marks it modified without overwriting the entry", () => {
  const base = { preset: "linear-precision", dark_soft_mode: "inherit", tokens: { density: "default" }, custom_css: "" };
  const built = buildSavedStyleEntry({
    name: "Mine",
    style: base,
    palette: presetToPaletteDraft("linear-precision", { enabled: true }),
    existingIds: [],
  });
  assert.ok(built.ok);
  const saved = [built.entry];
  const savedSnapshot = JSON.stringify(saved);
  const style = { ...base, active_custom_id: built.entry.id, saved_styles: saved };
  const palette = JSON.parse(JSON.stringify(built.entry.palette));
  assert.equal(isStyleModified({ style, palette }).modified, false);
  applyColorScheme(palette, "amber");
  const st = isStyleModified({ style, palette });
  assert.equal(st.modified, true);
  assert.equal(st.activeSaved.id, built.entry.id);
  assert.deepEqual(st.reasons, ["palette"]);
  assert.equal(JSON.stringify(saved), savedSnapshot, "saved entry untouched until explicitly saved");
});

test("palette tab renders the scheme row and the shell caches the new module", () => {
  const tab = WEB("js/style-palette-tab.js");
  assert.match(tab, /from "\.\/style-color-schemes\.js"/);
  assert.match(tab, /data-palette-schemes/);
  assert.match(tab, /applyColorScheme\(curPal, sch\.id\)/);
  assert.match(WEB("sw.js"), /"\.\/js\/style-color-schemes\.js"/);
  assert.match(WEB("css/style-editor.css"), /\.palette-scheme-row\s*{[^}]*flex-wrap:\s*wrap/);
});
