// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/color_tokens.test.mjs
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";
import {
  contrast, deriveSemanticRole, deriveSemanticTokens, onColor, paletteTokens, readable,
} from "../../ark_studio/web/js/appearance.js";
import { DARK_SURFACES, contrastRatio, softTokens } from "../../ark_studio/web/js/dark-soft.js";
import { buildColorTokensCss } from "../../scripts/gen_color_tokens.mjs";

const SPEC_URL = new URL("../../design/color-tokens.json", import.meta.url);
const CSS_URL = new URL("../../ark_studio/web/css/color-tokens.css", import.meta.url);
const SETTINGS_URL = new URL("../../ark_studio/web/js/views/settings.js", import.meta.url);
const STYLE_PALETTE_TAB_URL = new URL("../../ark_studio/web/js/style-palette-tab.js", import.meta.url);

const REQUIRED_ROLES = [
  "unread", "seen", "warn", "error", "ok", "running", "info", "comment", "assigned",
];
const HEX = /^#[0-9a-f]{6}$/i;

const spec = JSON.parse(readFileSync(SPEC_URL, "utf8"));
const generatedCss = readFileSync(CSS_URL, "utf8");

test("design/color-tokens.json parses cleanly, covers all semantic roles & Android handoff mappings", () => {
  assert.equal(spec.version, "1.0.0");
  assert.ok(Array.isArray(spec.decisions) && spec.decisions.includes("D-0113") && spec.decisions.includes("D-0114"));
  for (const role of REQUIRED_ROLES) {
    const meta = spec.roles[role];
    assert.ok(meta, `missing role metadata: ${role}`);
    assert.ok(meta.android, `missing Android mapping for ${role}`);
    for (const key of ["base", "solid", "on", "bg", "border"]) {
      assert.match(meta.android[key], /^ark_sem_/, `Android resource name for ${role}.${key}`);
    }
  }
  for (const themeName of ["light", "dark", "dark-soft", "high-contrast", "high-contrast-dark"]) {
    assert.ok(spec.themes[themeName], `missing theme: ${themeName}`);
    for (const role of REQUIRED_ROLES) {
      const tok = spec.themes[themeName].roles[role];
      assert.ok(tok, `missing ${themeName}.${role}`);
      for (const field of ["base", "solid", "on", "bg", "border"]) {
        assert.match(tok[field], HEX, `invalid hex at ${themeName}.${role}.${field}: ${tok[field]}`);
      }
    }
  }
});

const stripSpdxHeader = (css) => css.replace(/^\/\*\n \* Copyright \(c\) \d{4}[^\n]*\n \* SPDX-License-Identifier: [^\n]*\n \*\/\n\n/, "");

test("ark_studio/web/css/color-tokens.css matches generator output and obeys CSS hygiene", () => {
  assert.equal(
    stripSpdxHeader(generatedCss),
    stripSpdxHeader(buildColorTokensCss(spec)),
    "color-tokens.css is stale; run node scripts/gen_color_tokens.mjs",
  );
  for (const selector of [
    ":root,",
    ':root[data-theme="light"]',
    ':root[data-theme="dark"]',
    ':root[data-theme="dark"][data-dark-soft="on"]',
    ':root[data-contrast="high"]',
    ':root[data-theme="high-contrast"]',
    ".sem-preview-bar",
    ".sem-preview-chip",
    ".sem-group-details",
  ]) {
    assert.ok(generatedCss.includes(selector), `missing CSS selector: ${selector}`);
  }
  const stripped = generatedCss.replace(/\/\*[\s\S]*?\*\//g, "");
  assert.doesNotMatch(stripped, /font-size\s*:\s*[\d.]+(?:px|rem)/i, "no raw px/rem font-size allowed");
  assert.doesNotMatch(stripped, /backdrop-filter\s*:\s*[^;}]*blur/i, "no backdrop-filter blur allowed");
});

test("WCAG contrast holds for every semantic role across Light, Dark, Dark-Soft, and High-Contrast", () => {
  for (const [themeName, theme] of Object.entries(spec.themes)) {
    const min = theme.min_contrast || (themeName.startsWith("high-contrast") ? 7.0 : 4.5);
    const card = theme.surfaces.card;
    for (const role of REQUIRED_ROLES) {
      const tok = theme.roles[role];
      const solidOn = contrast(tok.solid, tok.on);
      const baseCard = contrast(tok.base, card);
      const baseSoftBg = contrast(tok.base, tok.bg);
      assert.ok(
        solidOn >= min,
        `${themeName}.${role}: solid (${tok.solid}) vs on (${tok.on}) = ${solidOn.toFixed(2)} < ${min}`,
      );
      assert.ok(
        baseCard >= min,
        `${themeName}.${role}: base (${tok.base}) vs card (${card}) = ${baseCard.toFixed(2)} < ${min}`,
      );
      assert.ok(
        baseSoftBg >= min,
        `${themeName}.${role}: base (${tok.base}) vs bg (${tok.bg}) = ${baseSoftBg.toFixed(2)} < ${min}`,
      );
      if (themeName === "light" || themeName === "high-contrast") {
        const baseOn = contrast(tok.base, tok.on);
        assert.ok(baseOn >= min, `${themeName}.${role}: base vs on = ${baseOn.toFixed(2)} < ${min}`);
      }
    }
  }
});

test("onColor selects contrast-safe white or dark foreground automatically", () => {
  assert.equal(onColor("#c25400"), "#ffffff");
  assert.equal(onColor("#bc5100"), "#ffffff");
  assert.equal(onColor("#dc2626"), "#ffffff");
  assert.equal(onColor("#15803d"), "#ffffff");
  assert.equal(onColor("#0369a1"), "#ffffff");
  assert.equal(onColor("#f59e0b"), "#0b1017");
  assert.equal(onColor("#34d399"), "#0b1017");
  assert.equal(onColor("#38bdf8"), "#0b1017");
  assert.equal(onColor("#fde047", 7.0, true), "#000000");
  // Any arbitrary hex gets >= 4.5:1 foreground automatically.
  for (const sample of ["#000000", "#ffffff", "#ff7700", "#808080", "#123456", "#abcdef", "#e11d48", "#84cc16"]) {
    const fg = onColor(sample);
    assert.ok(contrast(fg, sample) >= 4.5, `onColor(${sample}) -> ${fg} contrast ${contrast(fg, sample).toFixed(2)}`);
  }
});

test("deriveSemanticRole enforces AA/AAA contrast even for extreme custom hex inputs", () => {
  const lightSurfaces = ["#f5f6f8", "#ffffff"];
  const darkSurfaces = ["#0f141c", "#1d2532"];
  for (const raw of ["#ffff00", "#111111", "#888888", "#c2410c", "#00ff88"]) {
    const light = deriveSemanticRole("unread", raw, { mode: "light", surfaces: lightSurfaces, highContrast: false });
    assert.ok(contrast(light.solid, light.on) >= 4.5);
    assert.ok(contrast(light.base, light.bg) >= 4.5);
    for (const s of lightSurfaces) assert.ok(contrast(light.base, s) >= 4.5);

    const dark = deriveSemanticRole("running", raw, { mode: "dark", surfaces: darkSurfaces, highContrast: false });
    assert.ok(contrast(dark.solid, dark.on) >= 4.5);
    assert.ok(contrast(dark.base, dark.bg) >= 4.5);
    for (const s of darkSurfaces) assert.ok(contrast(dark.base, s) >= 4.5);

    const hc = deriveSemanticRole("error", raw, { mode: "light", surfaces: lightSurfaces, highContrast: true });
    assert.ok(contrast(hc.solid, hc.on) >= 7.0);
    assert.ok(contrast(hc.base, hc.bg) >= 7.0);
    for (const s of lightSurfaces) assert.ok(contrast(hc.base, s) >= 7.0);
    assert.equal(hc.border, hc.base);
  }
});

test("deriveSemanticTokens & paletteTokens emit all semantic vars and respect sunset preset & overrides", () => {
  const lightPalette = {
    preset: "ark-light",
    background: "#f5f6f8", surface: "#ffffff", text: "#1a2231", muted: "#5b6474",
    line: "#d6dce5", accent: "#2563eb", success: "#15803d", warning: "#b45309", danger: "#dc2626",
  };
  const tokens = paletteTokens(lightPalette);
  assert.equal(tokens["--green"], "#15803d");
  assert.equal(tokens["--amber"], "#b45309");
  assert.equal(tokens["--red"], "#dc2626");
  for (const role of REQUIRED_ROLES) {
    assert.match(tokens[`--sem-${role}`], HEX);
    assert.match(tokens[`--sem-${role}-solid`], HEX);
    assert.match(tokens[`--sem-on-${role}`], HEX);
    assert.match(tokens[`--sem-${role}-bg`], HEX);
    assert.match(tokens[`--sem-${role}-soft`], HEX);
    assert.match(tokens[`--sem-${role}-border`], HEX);
    assert.ok(contrast(tokens[`--sem-${role}-solid`], tokens[`--sem-on-${role}`]) >= 4.5, role);
  }
  assert.equal(tokens["--sem-unread"], "#bc5100");
  assert.equal(tokens["--sem-unread-solid"], "#c25400");
  assert.equal(tokens["--sem-on-unread"], "#ffffff");

  // Sunset preset uses rose unread to avoid colliding with orange accent.
  const sunsetTokens = deriveSemanticTokens({ ...lightPalette, preset: "sunset-light", accent: "#c2410c" });
  assert.equal(sunsetTokens["--sem-unread"], "#be123c");

  // Explicit custom semantic overrides take precedence.
  const custom = deriveSemanticTokens({
    ...lightPalette, preset: "custom", unread: "#9333ea", running: "#0f766e", comment: "#be185d", assigned: "#1d4ed8",
  });
  assert.equal(custom["--sem-unread"], "#9333ea");
  assert.equal(custom["--sem-running"], "#0f766e");
  assert.equal(custom["--sem-comment"], "#be185d");
  assert.equal(custom["--sem-assigned"], "#1d4ed8");
});

test("dark-soft softens semantic tokens and preserves >= 4.5:1 solid/on contrast", () => {
  const darkPalette = {
    preset: "ark",
    background: "#0f141c", surface: "#1d2532", text: "#e8eef6", muted: "#93a2b6",
    line: "#273243", accent: "#3b82f6", success: "#34d399", warning: "#f59e0b", danger: "#ef4444",
  };
  const base = paletteTokens(darkPalette);
  const softened = softTokens((key) => base[key], DARK_SURFACES, readable);
  for (const role of ["unread", "warn", "error", "ok", "running", "info", "comment", "assigned"]) {
    assert.match(softened[`--sem-${role}`], HEX, `softened --sem-${role}`);
    assert.match(softened[`--sem-${role}-solid`], HEX, `softened --sem-${role}-solid`);
    assert.match(softened[`--sem-on-${role}`], HEX, `softened --sem-on-${role}`);
    assert.ok(
      contrastRatio(softened[`--sem-${role}-solid`], softened[`--sem-on-${role}`]) >= 4.5,
      `softened ${role} solid/on contrast`,
    );
    for (const bg of DARK_SURFACES) {
      assert.ok(contrastRatio(softened[`--sem-${role}`], bg) >= 4.5, `softened ${role} on ${bg}`);
    }
  }
});

test("unified style palette tab exposes collapsible semantic color group and live preview bar", () => {
  const paletteSrc = readFileSync(STYLE_PALETTE_TAB_URL, "utf8");
  const settingsSrc = readFileSync(SETTINGS_URL, "utf8");
  assert.match(paletteSrc, /class:\s*"sem-group-details"/);
  assert.match(paletteSrc, /class:\s*"sem-preview-bar"/);
  for (const key of ["unread", "running", "comment", "assigned"]) {
    assert.match(paletteSrc, new RegExp(`"${key}",\\s*t\\("settings\\.palette\\.${key}"\\)`));
  }
  assert.doesNotMatch(settingsSrc, /\(\?<[=!]/, "settings.js must not use regex lookbehinds");
  assert.doesNotMatch(paletteSrc, /\(\?<[=!]/, "style-palette-tab.js must not use regex lookbehinds");
});

test("app.css routes all desktop unread bubbles and unseen dots through --sem-unread tokens (zero ghost amber/#1f1300)", () => {
  const appCss = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  assert.doesNotMatch(appCss, /#1f1300/i, "legacy #1f1300 unread badge ink must not remain in app.css");
  const mustUseUnread = [
    /\.project-new-dot\{[^}]*--sem-unread\b/,
    /\.project-card-new\{[^}]*--sem-unread-solid[^}]*--sem-on-unread/,
    /\.top-subtab \.tab-badge,\.mobile-tab \.tab-badge\{[^}]*--sem-unread-solid[^}]*--sem-on-unread/,
    /\.sw-unseen-dot\{[^}]*--sem-unread\b/,
    /\.needs-unseen-dot\{[^}]*--sem-unread\b/,
    /\.inbox-card\.unseen\{[^}]*--sem-unread\b/,
    /\.mb-new\{[^}]*--sem-unread-solid[^}]*--sem-on-unread/,
    /\.mb-dot\{[^}]*--sem-unread\b/,
    /\.board-top-btn \.board-badge\{[^}]*--sem-unread-solid[^}]*--sem-on-unread/,
    /\.hc-chip-dot\{[^}]*--sem-unread\b/,
  ];
  for (const re of mustUseUnread) {
    assert.match(appCss, re, `expected unified --sem-unread token for ${re}`);
  }
});
