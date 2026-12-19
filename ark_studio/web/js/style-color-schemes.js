// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Preset colour schemes for the Style Design palette tab (T-0742, D-0624).
// A scheme is NOT a style: applying one only fills the current draft's Light +
// Dark colour fields so the owner has a starting point to edit. Structural
// tokens, dark-soft mode and Custom CSS are never touched. Pure module (no DOM)
// so it can be tested in Node. Every scheme passes WCAG AA (>= 4.5:1) for text,
// sub-text, primary-button ink and secondary accent in both modes.

/** Semantic status colours shared by every scheme (same as SEMANTIC_DEFAULTS). */
const SEMANTIC = Object.freeze({
  light: Object.freeze({
    success: "#15803d",
    warning: "#b45309",
    danger: "#dc2626",
    unread: "#c25400",
    running: "#0369a1",
    comment: "#7c3aed",
    assigned: "#0f766e",
  }),
  dark: Object.freeze({
    success: "#34d399",
    warning: "#f59e0b",
    danger: "#f87171",
    unread: "#fb923c",
    running: "#38bdf8",
    comment: "#a78bfa",
    assigned: "#2dd4bf",
  }),
});

// Order per mode: accent, accent2, accent_soft, background, surface, text, muted, line.
const BASE_KEYS = ["accent", "accent2", "accent_soft", "background", "surface", "text", "muted", "line"];

function scheme(id, light, dark) {
  const build = (mode, values) => Object.freeze({
    ...Object.fromEntries(BASE_KEYS.map((key, i) => [key, values[i]])),
    ...SEMANTIC[mode],
  });
  return Object.freeze({
    id,
    nameKey: `style.scheme.${id.replace(/-/g, "_")}`,
    light: build("light", light),
    dark: build("dark", dark),
  });
}

export const COLOR_SCHEMES = Object.freeze([
  scheme("ocean-blue",
    ["#1d64d8", "#174ea8", "#e8f0fd", "#f4f7fb", "#ffffff", "#13213a", "#4f5f78", "#dbe3ef"],
    ["#4b8ef5", "#8ab6fa", "#1a3358", "#0c1420", "#162236", "#e6eef9", "#93a6c1", "#24344d"]),
  scheme("indigo",
    ["#4f46e5", "#3730a3", "#eeedfd", "#f5f5fb", "#ffffff", "#1b1b3a", "#565879", "#e0e0f0"],
    ["#818cf8", "#a5b4fc", "#2a2a5a", "#0f0f1e", "#1b1b33", "#e9e8fb", "#a09fc6", "#2c2b4d"]),
  scheme("violet",
    ["#7c3aed", "#6025c5", "#f3ecfe", "#f8f5fc", "#ffffff", "#24163a", "#5f5277", "#e8e0f3"],
    ["#a78bfa", "#c4b5fd", "#33285a", "#140f1f", "#221933", "#efe8fb", "#ab9cc6", "#352850"]),
  scheme("rose",
    ["#db2777", "#a3195a", "#fdecf4", "#fcf5f8", "#ffffff", "#3a1426", "#74536a", "#f2dfe8"],
    ["#f472b6", "#f9a8d4", "#4a2238", "#1c0f16", "#2b1822", "#fbe8f1", "#c79fb4", "#482a3a"]),
  scheme("crimson",
    ["#c81e1e", "#9b1c1c", "#fdeceb", "#fcf5f5", "#ffffff", "#3a1414", "#765252", "#f1dfdf"],
    ["#f87171", "#fca5a5", "#4a2323", "#1c0f0f", "#2b1919", "#fbe9e9", "#c9a2a2", "#4a2a2a"]),
  scheme("tangerine",
    ["#c2410c", "#9a3412", "#fdefe5", "#fdf7f2", "#ffffff", "#3a2010", "#775a46", "#f1e3d6"],
    ["#fb923c", "#fdba74", "#4a2e17", "#1c130d", "#2b1f16", "#fbefe6", "#c9ab95", "#4a3424"]),
  scheme("amber",
    ["#b45309", "#92400e", "#fdf3df", "#fcf9f0", "#ffffff", "#33260a", "#6f5f3d", "#efe6cf"],
    ["#fbbf24", "#fcd34d", "#473713", "#1a150b", "#292114", "#fbf3e2", "#c8b48f", "#463a22"]),
  scheme("emerald",
    ["#047857", "#065f46", "#e3f4ec", "#f3f9f6", "#ffffff", "#10291e", "#4c6a5c", "#d9eae1"],
    ["#34d399", "#6ee7b7", "#164233", "#0b1713", "#13251e", "#e4f6ee", "#93bba9", "#21402f"]),
  scheme("teal",
    ["#0e7490", "#155e75", "#e0f3f6", "#f1f9fa", "#ffffff", "#0e2a2f", "#4a6a70", "#d6eaed"],
    ["#22d3ee", "#67e8f9", "#124048", "#0a1619", "#12242a", "#e1f5f8", "#8fbac2", "#1f3d44"]),
  scheme("slate",
    ["#475569", "#334155", "#eceff3", "#f5f6f7", "#ffffff", "#1c2026", "#555c66", "#e1e4e8"],
    ["#94a3b8", "#cbd5e1", "#2c333d", "#111316", "#1c1f24", "#e7e9ec", "#a0a6ae", "#2e3238"]),
  scheme("sepia",
    ["#8b5a2b", "#6f4520", "#f2e6d5", "#f6f0e6", "#fdf9f2", "#33271b", "#6b5946", "#e5d9c6"],
    ["#d4a373", "#e3bf98", "#3d2f21", "#19140f", "#261f18", "#f0e6d8", "#bba78f", "#3d3226"]),
  scheme("forest",
    ["#3f6b2a", "#2f5320", "#e7efe0", "#f2f5ef", "#fbfdf9", "#1a2616", "#52614b", "#dde5d6"],
    ["#8fbf6a", "#b5d69a", "#263a1f", "#0e140c", "#182215", "#e6efe0", "#a2b598", "#2a3a25"]),
]);

/** Every colour key a scheme writes into a palette mode. */
export const SCHEME_COLOR_KEYS = Object.freeze([...BASE_KEYS, ...Object.keys(SEMANTIC.light)]);

export function getColorScheme(id) {
  return COLOR_SCHEMES.find((s) => s.id === id) || null;
}

/**
 * Fill `palette.light` / `palette.dark` (mutated in place, also returned) with
 * a scheme's colours. Non-colour flags such as `*_locked` are cleared so the
 * explicit scheme values are used as-is; nothing outside the palette changes.
 */
export function applyColorScheme(palette, id) {
  const sch = getColorScheme(id);
  if (!sch || !palette || typeof palette !== "object") return null;
  palette.enabled = true;
  for (const mode of ["light", "dark"]) {
    palette[mode] = { ...sch[mode], preset: "custom" };
  }
  return palette;
}
