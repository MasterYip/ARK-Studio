// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS="--experimental-vm-modules" node --test tests/js/style_presets.test.mjs

import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import { STYLE_PRESETS, getStylePreset, resolveStyleTokens } from "../../ark_studio/web/js/style-presets.js";
import { STYLE_PRESET_IDS, FONT_PRESETS } from "../../ark_studio/web/js/style-tokens-model.js";
import { contrast, paletteMode, paletteTokens } from "../../ark_studio/web/js/appearance.js";

const WEB = (rel) => readFileSync(new URL(`../../ark_studio/web/${rel}`, import.meta.url), "utf8");

test("all 6 curated presets exist with complete Light + Dark palettes and Layer 2 tokens", () => {
  assert.equal(STYLE_PRESETS.length, 6);
  assert.deepEqual(STYLE_PRESETS.map((p) => p.id), [...STYLE_PRESET_IDS]);
  for (const id of STYLE_PRESET_IDS) {
    const preset = getStylePreset(id);
    assert.equal(preset.id, id);
    assert.equal(paletteMode(preset.palette.light), "light", `${id}.light background must be light`);
    assert.equal(paletteMode(preset.palette.dark), "dark", `${id}.dark background must be dark`);
    const resolved = resolveStyleTokens({ preset: id });
    assert.ok(resolved.font_sans && resolved.font_display && resolved.font_mono);
    assert.ok(resolved.radius_scale && resolved.shadow_style && resolved.density);
  }
});

test("WCAG AA (>= 4.5:1) holds for all 6 presets across Light and Dark modes", () => {
  const semanticRoles = ["unread", "seen", "warn", "error", "ok", "running", "info", "comment", "assigned"];
  for (const preset of STYLE_PRESETS) {
    for (const mode of ["light", "dark"]) {
      const colors = preset.palette[mode];
      const tokens = paletteTokens(colors, false);
      const label = `${preset.id}.${mode}`;

      // Primary text on background and surface
      assert.ok(contrast(tokens["--ink"], tokens["--bg"]) >= 4.5, `${label} --ink on --bg`);
      assert.ok(contrast(tokens["--ink"], tokens["--card"]) >= 4.5, `${label} --ink on --card`);

      // Secondary text (--sub) on background and surface
      assert.ok(contrast(tokens["--sub"], tokens["--bg"]) >= 4.5, `${label} --sub on --bg`);
      assert.ok(contrast(tokens["--sub"], tokens["--card"]) >= 4.5, `${label} --sub on --card`);

      // Primary button (--accent-ink on --accent)
      assert.ok(contrast(tokens["--accent-ink"], tokens["--accent"]) >= 4.5, `${label} --accent-ink on --accent`);

      // Secondary accent links (--accent-2 on bg/card) and secondary button (--btn-ink on --btn)
      assert.ok(contrast(tokens["--accent-2"], tokens["--bg"]) >= 4.5, `${label} --accent-2 on --bg`);
      assert.ok(contrast(tokens["--accent-2"], tokens["--card"]) >= 4.5, `${label} --accent-2 on --card`);
      assert.ok(contrast(tokens["--btn-ink"], tokens["--btn"]) >= 4.5, `${label} --btn-ink on --btn`);

      // All 9 derived semantic roles
      for (const role of semanticRoles) {
        assert.ok(
          contrast(tokens[`--sem-${role}-solid`], tokens[`--sem-on-${role}`]) >= 4.5,
          `${label} --sem-${role}-solid vs --sem-on-${role}`,
        );
        assert.ok(
          contrast(tokens[`--sem-${role}`], tokens[`--sem-${role}-bg`]) >= 4.5,
          `${label} --sem-${role} vs --sem-${role}-bg`,
        );
      }
    }
  }
});

test("D-0565=A: pure system font stacks with zero external font URLs or @font-face", () => {
  for (const [name, stack] of Object.entries(FONT_PRESETS)) {
    for (const [role, val] of Object.entries(stack)) {
      assert.doesNotMatch(val, /url\(|http:|https:/i, `${name}.${role} must be pure system font stack`);
    }
  }
  for (const cssPath of ["css/style-tokens.css", "css/style-presets.css", "css/style-editor.css"]) {
    const css = WEB(cssPath);
    assert.doesNotMatch(css, /@font-face/i, `${cssPath} must not load WOFF2/@font-face`);
    assert.doesNotMatch(css, /@import/i, `${cssPath} must not use @import`);
  }
});

test("WebKitGTK blur gate: backdrop-filter blur is strictly scoped to soft-glass and excluded on WebKitGTK", () => {
  for (const cssPath of ["css/style-tokens.css", "css/style-editor.css"]) {
    const stripped = WEB(cssPath).replace(/\/\*[\s\S]*?\*\//g, "");
    assert.doesNotMatch(stripped, /backdrop-filter\s*:\s*[^;}]*blur/i, `${cssPath} must not use backdrop-filter blur`);
  }
  const presetsCss = WEB("css/style-presets.css").replace(/\/\*[\s\S]*?\*\//g, "");
  assert.match(presetsCss, /:not\(\[data-root-overscroll="auto"\]\)\[data-style-preset="soft-glass"\]\[data-surface-blur="on"\]/);
  assert.match(presetsCss, /@media\s*\(prefers-reduced-transparency:\s*reduce\)/);
});

test("style-tokens.css defines all 28 formerly undefined CSS aliases and new assets are wired in index.html & sw.js", () => {
  const tokensCss = WEB("css/style-tokens.css");
  const expectedAliases = [
    "--ok:", "--warn:", "--hover:", "--muted:", "--border:", "--panel:", "--err:", "--surface:",
    "--danger:", "--bg-soft:", "--bad:", "--line-strong:", "--sans:", "--serif:", "--r-sm:", "--r-md:",
    "--fg:", "--border-subtle:", "--surface-subtle:", "--surface-2:", "--ink-2:", "--panel-2:",
    "--bg1:", "--fs-h3:", "--fs-md:", "--shadow-md:", "--shadow-lg:", "--accent-glow:",
  ];
  for (const alias of expectedAliases) {
    assert.ok(tokensCss.includes(alias), `style-tokens.css missing alias ${alias}`);
  }

  const indexHtml = WEB("index.html");
  for (const href of ["./css/style-tokens.css", "./css/style-presets.css", "./css/style-editor.css"]) {
    assert.ok(indexHtml.includes(`href="${href}"`), `index.html missing preload for ${href}`);
  }

  const swJs = WEB("sw.js");
  const verMatch = swJs.match(/const CACHE_VERSION = "ark-shell-v(\d+)"/);
  assert.ok(verMatch && Number(verMatch[1]) >= 747, "sw.js CACHE_VERSION must be >= ark-shell-v747");
  for (const asset of [
    "./css/style-tokens.css",
    "./css/style-presets.css",
    "./css/style-editor.css",
    "./js/style-tokens-model.js",
    "./js/style-presets.js",
    "./js/style-custom-library.js",
    "./js/style-prompt-builder.js",
    "./js/style-palette-tab.js",
    "./js/style-tokens-tab.js",
    "./js/style-css-tab.js",
    "./js/style-gallery-modal.js",
    "./js/style-system.js",
    "./js/style-editor-panel.js",
  ]) {
    assert.ok(swJs.includes(`"${asset}"`), `sw.js SHELL_ASSETS missing ${asset}`);
  }
});
