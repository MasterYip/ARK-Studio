// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  DARK_SURFACES, SOFT_ROLES, contrastRatio, displayColor, hexToOklch, setDarkSoftActive, softTokens, softenColor,
} from "../../ark_studio/web/js/dark-soft.js";
import { TYPE_COLORS, typeColor } from "../../ark_studio/web/js/graph-core.js";
import { readable } from "../../ark_studio/web/js/appearance.js";

const hueDistance = (a, b) => {
  const d = Math.abs(hexToOklch(a).h - hexToOklch(b).h) % (2 * Math.PI);
  return Math.min(d, 2 * Math.PI - d);
};

test("light mode and the setting off leave every colour unchanged", () => {
  setDarkSoftActive(false);
  for (const [type, color] of Object.entries(TYPE_COLORS)) assert.equal(typeColor(type), color);
  assert.equal(displayColor("#fbbf24"), "#fbbf24");
});

test("dark mode lowers lightness and chroma of bright type colours and keeps their hue", () => {
  setDarkSoftActive(true);
  try {
    for (const [type, color] of Object.entries(TYPE_COLORS)) {
      const soft = typeColor(type);
      const a = hexToOklch(color), b = hexToOklch(soft);
      assert.ok(b.c <= a.c + 1e-6, `${type} chroma`);
      if (a.l > 0.7) assert.ok(b.l < a.l, `${type} lightness`);
      if (a.c > 0.05) assert.ok(hueDistance(color, soft) < 0.12, `${type} hue`);
    }
  } finally { setDarkSoftActive(false); }
});

test("the contrast floor holds on both dark surfaces", () => {
  for (const color of [...Object.values(TYPE_COLORS), "#6366f1", "#b45309", "#64748b", "#ef4444"]) {
    for (const role of ["hue", "link", "text"]) {
      const soft = softenColor(color, role);
      for (const bg of DARK_SURFACES) assert.ok(contrastRatio(soft, bg) >= SOFT_ROLES[role].floor, `${color} ${role} on ${bg}`);
    }
    const fill = softenColor(color, "fill");
    assert.ok(contrastRatio(fill, DARK_SURFACES[0]) >= 3, `${color} fill`);
  }
});

test("text becomes off-white and stays above AA", () => {
  const ink = softenColor("#e8eef6", "text");
  assert.notEqual(ink, "#e8eef6");
  assert.ok(hexToOklch(ink).l < hexToOklch("#e8eef6").l);
  for (const bg of DARK_SURFACES) assert.ok(contrastRatio(ink, bg) >= 7);
  assert.ok(hexToOklch(softenColor("#ffffff", "text")).l <= 0.901);
});

test("custom palette colours get the same transform against their own surfaces", () => {
  const palette = { "--bg": "#101222", "--card": "#1c1f36", "--ink": "#ffffff", "--accent": "#ff00aa", "--green": "#00ff66" };
  const surfaces = [palette["--bg"], palette["--card"]];
  const tokens = softTokens((key) => palette[key], surfaces, readable);
  assert.equal(tokens["--accent"], softenColor("#ff00aa", "fill", surfaces));
  assert.equal(tokens["--green"], softenColor("#00ff66", "hue", surfaces));
  assert.ok(hexToOklch(tokens["--accent"]).c < hexToOklch("#ff00aa").c);
  assert.ok(hexToOklch(tokens["--ink"]).l < 0.95);
  assert.ok(contrastRatio(tokens["--accent-ink"], tokens["--accent"]) >= 4.5);
  for (const bg of surfaces) assert.ok(contrastRatio(tokens["--green"], bg) >= 4.5);
  assert.equal(tokens["--bg"], undefined, "surfaces are left alone");

  // A custom node colour (displayColor) follows the active surfaces too.
  setDarkSoftActive(true, surfaces);
  try { assert.equal(displayColor("#00ff66"), softenColor("#00ff66", "hue", surfaces)); }
  finally { setDarkSoftActive(false); }
});

test("non-hex values pass through", () => {
  assert.equal(softenColor("rgba(1,2,3,.5)"), "rgba(1,2,3,.5)");
  assert.deepEqual(softTokens(() => "var(--x)"), {});
});

async function appearanceIn(theme, stored = null) {
  const { readFile } = await import("node:fs/promises");
  const vm = await import("node:vm");
  const props = {};
  const root = {
    dataset: { theme },
    style: { colorScheme: "", setProperty(key, value) { props[key] = value; }, removeProperty(key) { delete props[key]; } },
  };
  const context = vm.createContext({
    document: { documentElement: root, querySelector: () => null },
    getComputedStyle: () => ({ getPropertyValue: (key) => props[key] || "" }),
    localStorage: { getItem: (key) => (key === "ark.darkSoft" ? stored : null), setItem() {} },
    window: { dispatchEvent() {} }, CustomEvent: class {},
  });
  const load = async (name) => new vm.SourceTextModule(
    await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8"), { context });
  const darkSoft = await load("dark-soft.js");
  await darkSoft.link(() => { throw new Error("no imports"); });
  const appearance = await load("appearance.js");
  await appearance.link(() => darkSoft);
  await appearance.evaluate();
  return { props, root, api: appearance.namespace };
}

const PROJECT = {
  enabled: true,
  dark: { background: "#101222", surface: "#1c1f36", text: "#ffffff", muted: "#a5a3c4", line: "#303456", accent: "#ff3b6b", success: "#22ff88" },
  light: { background: "#f6f5fb", surface: "#ffffff", text: "#24213b", muted: "#625c7b", line: "#dcd8eb", accent: "#4f46e5", success: "#059669" },
};

test("a project palette is softened in dark mode and untouched in light mode", async () => {
  const dark = await appearanceIn("dark");
  dark.api.applyProjectPalette(PROJECT);
  const surfaces = [PROJECT.dark.background, PROJECT.dark.surface];
  assert.equal(dark.root.dataset.darkSoft, "on");
  assert.equal(dark.props["--accent"], softenColor("#ff3b6b", "fill", surfaces));
  assert.equal(dark.props["--green"], softenColor("#22ff88", "hue", surfaces));
  assert.equal(dark.props["--ink"], softenColor("#ffffff", "text", surfaces));
  assert.equal(dark.props["--bg"], "#101222");

  const light = await appearanceIn("light");
  light.api.applyProjectPalette(PROJECT);
  assert.equal(light.root.dataset.darkSoft, "off");
  assert.equal(light.props["--accent"], "#4f46e5");
  assert.equal(light.props["--green"], "#059669");
  assert.equal(light.props["--ink"], "#24213b");

  const off = await appearanceIn("dark", "off");
  off.api.applyProjectPalette(PROJECT);
  assert.equal(off.root.dataset.darkSoft, "off");
  assert.equal(off.props["--accent"], "#ff3b6b");
});
