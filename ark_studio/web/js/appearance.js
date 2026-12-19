// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// One token source for native themes, project palettes and reading preferences.
import { darkSoftPref, setDarkSoftActive, setDarkSoftPref, softTokens } from "./dark-soft.js";

const HEX = /^#[0-9a-f]{6}$/i;
const STORAGE_KEY = "ark.display";
export const DEFAULT_ACCENT = { light: "#2563eb", dark: "#3b82f6" };
export const DEFAULT_ACCENT2 = { light: "#1d4ed8", dark: "#60a5fa" };
export const DEFAULT_ACCENT_SOFT = { light: "#eaf1ff", dark: "#172554" };
let palette = null;
let applied = new Set();
let display = readDisplay();
let darkSoftMode = "inherit"; // "inherit" | "off" | "on" (D-0566)

export function getDarkSoftMode() { return darkSoftMode; }
export function setDarkSoftMode(mode) {
  const next = mode === "on" || mode === "off" ? mode : "inherit";
  if (next === darkSoftMode) return;
  darkSoftMode = next;
  if (typeof document !== "undefined" && document.documentElement) {
    if (next === "inherit") delete document.documentElement.dataset.darkSoftMode;
    else document.documentElement.dataset.darkSoftMode = next;
  }
  applyAppearance();
}

export function normalizeDisplay(value = {}) {
  const scale = Number(value.font_scale);
  return {
    font_scale: Number.isFinite(scale) ? Math.max(1, Math.min(1.5, scale)) : 1,
    high_contrast: value.high_contrast === true,
  };
}

function readDisplay() {
  try { return normalizeDisplay(JSON.parse(localStorage.getItem(STORAGE_KEY)) || {}); }
  catch { return normalizeDisplay(); }
}

// dark_soft (softer colours in dark mode) is a device preference kept next
// to the account's display prefs; the server's display object only has
// font_scale and high_contrast.
export function displayPrefs() { return { ...display, dark_soft: darkSoftPref() }; }

export function setDisplayPrefs(patch, { announce = true } = {}) {
  if (typeof patch?.dark_soft === "boolean") setDarkSoftPref(patch.dark_soft);
  display = normalizeDisplay({ ...display, ...patch });
  try { localStorage.setItem(STORAGE_KEY, JSON.stringify(display)); } catch { /* private browsing */ }
  applyAppearance({ emit: false });
  if (announce) window.dispatchEvent(new CustomEvent("ark:pref-change", { detail: { display } }));
  window.dispatchEvent(new CustomEvent("ark:theme-applied"));
}

function rgb(hex) { return [1, 3, 5].map(i => parseInt(hex.slice(i, i + 2), 16)); }
function hex(values) { return "#" + values.map(v => Math.round(v).toString(16).padStart(2, "0")).join(""); }
export function mix(a, b, weight) { return hex(rgb(a).map((v, i) => v * (1 - weight) + rgb(b)[i] * weight)); }
export function luminance(color) {
  return rgb(color).map(v => v / 255).map(v => v <= .04045 ? v / 12.92 : ((v + .055) / 1.055) ** 2.4)
    .reduce((sum, v, i) => sum + v * [.2126, .7152, .0722][i], 0);
}
export function paletteMode(colors) { return luminance(colors.background || "#0f141c") > .179 ? "light" : "dark"; }
export function contrast(a, b) { const x = luminance(a), y = luminance(b); return (Math.max(x, y) + .05) / (Math.min(x, y) + .05); }

export function readable(color, surfaces, minimum = 4.5) {
  if (surfaces.every(bg => contrast(color, bg) >= minimum)) return color;
  const score = fg => Math.min(...surfaces.map(bg => contrast(fg, bg)));
  const target = score("#000000") > score("#ffffff") ? "#000000" : "#ffffff";
  for (let step = 1; step <= 100; step++) {
    const next = mix(color, target, step / 100);
    if (score(next) >= minimum) return next;
  }
  return target;
}

export const SEMANTIC_PALETTE_KEYS = ["unread", "running", "comment", "assigned"];

export const SEMANTIC_DEFAULTS = {
  light: {
    unread: "#c25400",
    seen: "#475569",
    warn: "#b45309",
    error: "#dc2626",
    ok: "#15803d",
    running: "#0369a1",
    info: "#2563eb",
    comment: "#7c3aed",
    assigned: "#0f766e",
  },
  dark: {
    unread: "#fb923c",
    seen: "#93a2b6",
    warn: "#f59e0b",
    error: "#f87171",
    ok: "#34d399",
    running: "#38bdf8",
    info: "#60a5fa",
    comment: "#a78bfa",
    assigned: "#2dd4bf",
  },
};

// Saturated deep fills for dark-mode solid badges whose text foreground is bright.
const DARK_SOLID_FALLBACKS = {
  "#fb923c": "#c25400",
  "#fdba74": "#c25400",
  "#fb7185": "#be123c",
  "#f87171": "#dc2626",
  "#ef4444": "#dc2626",
  "#fecaca": "#dc2626",
  "#60a5fa": "#2563eb",
  "#3b82f6": "#2563eb",
  "#a78bfa": "#7c3aed",
  "#c4b5fd": "#7c3aed",
};

const DARK_WHITE_SOLID_ROLES = new Set(["unread", "error", "info", "comment"]);

/** Pick a contrast-safe foreground (#ffffff or dark ink) on `bgHex`. */
export function onColor(bgHex, minimum = 4.5, highContrast = false) {
  if (typeof bgHex !== "string" || !HEX.test(bgHex)) return "#ffffff";
  const darkInk = highContrast ? "#000000" : "#0b1017";
  const w = contrast("#ffffff", bgHex);
  const d = contrast(darkInk, bgHex);
  if (w >= d) return w >= minimum ? "#ffffff" : (contrast("#000000", bgHex) > w ? "#000000" : "#ffffff");
  return d >= minimum ? darkInk : "#000000";
}

function deriveSoftBg(base, surface, mode, minimum, highContrast) {
  let weight = mode === "dark" ? (highContrast ? 0.22 : 0.18) : (highContrast ? 0.08 : 0.11);
  let bg = mix(surface, base, weight);
  while (weight > 0.01 && contrast(base, bg) < minimum) {
    weight = Math.max(0, weight - 0.02);
    bg = mix(surface, base, weight);
  }
  return bg;
}

/**
 * Derive a full 5-token semantic role (`base`, `solid`, `on`, `bg`, `border`)
 * from an arbitrary hex color with WCAG contrast guarantees.
 */
export function deriveSemanticRole(role, rawColor, {
  mode = "light",
  surfaces = mode === "dark" ? ["#0f141c", "#1d2532"] : ["#f5f6f8", "#ffffff"],
  line = mode === "dark" ? "#273243" : "#d6dce5",
  highContrast = false,
} = {}) {
  const defaults = SEMANTIC_DEFAULTS[mode === "dark" ? "dark" : "light"];
  const color = typeof rawColor === "string" && HEX.test(rawColor) ? rawColor.toLowerCase() : (defaults[role] || defaults.info);
  const minContrast = highContrast ? 7.0 : 4.5;
  const surface = surfaces[surfaces.length - 1] || (mode === "dark" ? "#1d2532" : "#ffffff");
  const base = readable(color, surfaces, minContrast);
  const bg = deriveSoftBg(base, surface, mode, minContrast, highContrast);
  const border = highContrast ? base : mix(line, base, mode === "dark" ? 0.45 : 0.35);

  let solid;
  let on;
  if (role === "seen") {
    solid = mode === "dark"
      ? (highContrast ? "#e2e8f0" : "#334155")
      : base;
    on = onColor(solid, minContrast, highContrast);
    if (contrast(solid, on) < minContrast) solid = readable(solid, [on], minContrast);
  } else if (mode === "light") {
    solid = readable(color, ["#ffffff"], minContrast);
    on = onColor(solid, minContrast, highContrast);
  } else if (highContrast) {
    solid = base;
    on = onColor(solid, minContrast, true);
    if (contrast(solid, on) < minContrast) solid = readable(solid, [on], minContrast);
  } else {
    const mapped = DARK_WHITE_SOLID_ROLES.has(role) ? DARK_SOLID_FALLBACKS[color] : null;
    solid = mapped || color;
    on = onColor(solid, minContrast, false);
    if (contrast(solid, on) < minContrast) solid = readable(solid, [on], minContrast);
  }

  return { base, solid, on, bg, border };
}

/**
 * Derive all `--sem-*`, `--sem-*-solid`, `--sem-on-*`, `--sem-*-bg`,
 * `--sem-*-soft`, and `--sem-*-border` CSS custom properties for a palette.
 */
export function deriveSemanticTokens(colors = {}, { mode = null, highContrast = false } = {}) {
  const c = Object.fromEntries(Object.entries(colors || {}).filter(([, v]) => typeof v === "string" && HEX.test(v)));
  const resolvedMode = mode === "dark" || mode === "light" ? mode : paletteMode(c);
  const defaults = SEMANTIC_DEFAULTS[resolvedMode];
  const bg = c.background || (resolvedMode === "dark" ? "#0f141c" : "#f5f6f8");
  const surface = c.surface || (resolvedMode === "dark" ? "#1d2532" : "#ffffff");
  const line = c.line || (resolvedMode === "dark" ? "#273243" : "#d6dce5");
  const surfaces = [bg, surface];
  const presetName = typeof colors?.preset === "string" ? colors.preset.toLowerCase() : "";
  const unreadFallback = (presetName === "sunset" || presetName === "sunset-light")
    ? (resolvedMode === "dark" ? "#fb7185" : "#be123c")
    : defaults.unread;

  const inputs = {
    unread: c.unread || unreadFallback,
    seen: c.muted || defaults.seen,
    warn: c.warning || defaults.warn,
    error: c.danger || defaults.error,
    ok: c.success || defaults.ok,
    running: c.running || defaults.running,
    info: c.accent || defaults.info,
    comment: c.comment || defaults.comment,
    assigned: c.assigned || defaults.assigned,
  };

  const out = {};
  for (const [role, raw] of Object.entries(inputs)) {
    const derived = deriveSemanticRole(role, raw, { mode: resolvedMode, surfaces, line, highContrast });
    out[`--sem-${role}`] = derived.base;
    out[`--sem-${role}-solid`] = derived.solid;
    out[`--sem-on-${role}`] = derived.on;
    out[`--sem-${role}-bg`] = derived.bg;
    out[`--sem-${role}-soft`] = derived.bg;
    out[`--sem-${role}-border`] = derived.border;
  }
  out["--sem-seen-ink"] = out["--sem-seen"];
  return out;
}

/** The colours of `value` ({enabled, light, dark}) for `mode`, or null. */
export function resolvePalette(value, mode) {
  if (!value?.enabled) return null;
  const colors = value[mode];
  return colors && Object.values(colors).filter(v => typeof v === "string" && HEX.test(v)).length ? colors : null;
}

/** Derive a soft accent surface tint from the active card surface and accent. */
export function deriveAccentSoft(surface, accent, mode = "light") {
  if (!HEX.test(surface) || !HEX.test(accent)) return DEFAULT_ACCENT_SOFT[mode === "dark" ? "dark" : "light"];
  return mix(surface, accent, mode === "dark" ? 0.22 : 0.11);
}

/** Derive a contrast-safe secondary accent (links, active eyebrows, gradients). */
export function deriveAccent2(accent, surfaces, mode = "light", minimum = 4.5) {
  if (!HEX.test(accent)) return DEFAULT_ACCENT2[mode === "dark" ? "dark" : "light"];
  const base = mode === "dark" ? mix(accent, "#ffffff", 0.24) : mix(accent, "#000000", 0.16);
  return readable(base, surfaces, minimum);
}

export function paletteTokens(colors, highContrast = false) {
  const c = Object.fromEntries(Object.entries(colors).filter(([, v]) => typeof v === "string" && HEX.test(v)));
  if (!["background", "surface", "text", "muted", "accent", "line"].every(key => c[key])) return {};
  const bg = c.background, surface = c.surface;
  const surfaces = [bg, surface];
  const mode = paletteMode(c);
  const dark = mode === "dark";
  const minContrast = highContrast ? 7.0 : 4.5;
  const ink = highContrast ? readable(c.text, surfaces, 10) : c.text;
  const sub = highContrast ? readable(c.muted, surfaces, 10) : c.muted;
  const mute = highContrast ? sub : mix(sub, dark ? bg : surface, dark ? 0.24 : 0.22);
  const line = highContrast ? readable(c.line, surfaces, 3) : c.line;
  const accent = c.accent;
  const accentLower = accent.toLowerCase();
  const isCustom = String(colors?.preset || "").toLowerCase() === "custom";
  const staleSoft = isCustom && !colors?.accent_soft_locked
    && accentLower !== DEFAULT_ACCENT[mode]
    && (!c.accent_soft || c.accent_soft.toLowerCase() === DEFAULT_ACCENT_SOFT[mode]);
  const soft = (!c.accent_soft || staleSoft) ? deriveAccentSoft(surface, accent, mode) : c.accent_soft;
  const staleAccent2 = isCustom && !colors?.accent2_locked
    && accentLower !== DEFAULT_ACCENT[mode]
    && (!c.accent2 || c.accent2.toLowerCase() === DEFAULT_ACCENT2[mode]);
  const accent2 = (!c.accent2 || staleAccent2)
    ? deriveAccent2(accent, surfaces, mode, minContrast)
    : readable(c.accent2, surfaces, minContrast);
  const accentInk = onColor(accent, minContrast, highContrast);
  const semantic = deriveSemanticTokens(colors, { mode, highContrast });
  const [tr, tg, tb] = rgb(ink);
  const shadow = dark ? "0 16px 44px rgba(0,0,0,.38)" : `0 18px 50px rgba(${tr},${tg},${tb},.13)`;
  const shadowSm = dark ? "0 4px 16px rgba(0,0,0,.2)" : `0 4px 14px rgba(${tr},${tg},${tb},.07)`;
  return {
    "--bg": bg,
    "--bg2": dark ? mix(bg, "#000000", 0.25) : mix(bg, line, 0.35),
    "--bg3": mix(surface, bg, 0.15),
    "--lane": dark ? mix(bg, surface, 0.55) : surface,
    "--card": surface,
    "--card2": dark ? mix(surface, "#ffffff", 0.06) : mix(surface, bg, 0.45),
    "--ink": ink, "--sub": sub, "--mute": mute, "--line": line,
    "--line-soft": highContrast ? line : mix(surface, line, 0.65),
    "--accent": accent, "--accent-2": accent2,
    "--accent-ink": accentInk, "--accent-soft": soft,
    "--accent-glow": `color-mix(in srgb, ${accent} 26%, transparent)`,
    "--accent-border": `color-mix(in srgb, ${accent} 36%, ${line})`,
    "--blue": accent, "--blue-soft": soft,
    "--green": c.success, "--amber": c.warning, "--red": c.danger,
    "--violet": c.comment || (dark ? "#a78bfa" : "#7c3aed"),
    "--pink": dark ? "#f472b6" : "#db2777",
    "--ov-created": accent, "--ov-done": c.success || semantic["--sem-ok"],
    "--sem-rank-1": dark ? "#f59e0b" : "#b45309",
    "--sem-rank-2": dark ? "#94a3b8" : "#475569",
    "--sem-rank-3": dark ? "#d97706" : "#9a3412",
    "--shadow": shadow, "--shadow-sm": shadowSm,
    "--input-bg": mix(surface, bg, 0.2), "--input-border": line,
    "--btn": soft, "--btn-ink": readable(accent, [soft], minContrast), "--btn-hover": mix(soft, accent, 0.12),
    "--tag-border": line, "--tag-hover-border": accent, "--tag-hover-ink": readable(accent, surfaces, minContrast),
    "--chip-bg": mix(surface, bg, 0.35), "--chip-ink": sub,
    "--scroll": mix(surface, ink, 0.3), "--scroll-hover": mix(surface, ink, 0.5),
    "--dash": line, "--stripe": mix(surface, bg, 0.5),
    "--grid-line": mix(bg, line, 0.45),
    ...semantic,
  };
}

// The last inputs applied: a remote refresh re-applies the same palette on
// every live-sync change, and re-setting every root token restyles the whole
// page each time.  An unchanged palette, theme and display do nothing.
let appliedFor = "";

function appearanceCacheKey(root) {
  const dsMode = darkSoftMode !== "inherit" ? darkSoftMode : (root?.dataset.darkSoftMode || "inherit");
  return JSON.stringify([palette || null, root?.dataset.theme || "", root?.dataset.stylePreset || "", dsMode, display, darkSoftPref()]);
}

export function applyProjectPalette(value) {
  palette = value;
  const root = typeof document !== "undefined" ? document.documentElement : null;
  if (appearanceCacheKey(root) === appliedFor) return;
  applyAppearance();
}

export function applyAppearance({ emit = true } = {}) {
  const root = document.documentElement;
  appliedFor = appearanceCacheKey(root);
  const mode = root.dataset.theme === "dark" ? "dark" : "light";
  for (const key of applied) root.style.removeProperty(key);
  applied = new Set();
  root.style.colorScheme = mode;
  root.style.setProperty("--font-scale", String(display.font_scale));
  root.dataset.contrast = display.high_contrast ? "high" : "normal";
  root.dataset.textSize = display.font_scale > 1 ? "large" : "normal";
  const colors = resolvePalette(palette, mode);
  const tokens = colors ? paletteTokens(colors, display.high_contrast) : {};
  if (colors) root.dataset.projectPalette = colors.preset || "custom";
  else delete root.dataset.projectPalette;
  if (!colors) {
    const native = getComputedStyle(root);
    const get = key => native.getPropertyValue(key).trim();
    const accent = get("--accent");
    if (HEX.test(accent)) tokens["--accent-ink"] = onColor(accent, display.high_contrast ? 7.0 : 4.5, display.high_contrast);
    const surfaces = [get("--bg"), get("--card")];
    if (display.high_contrast && surfaces.every(v => HEX.test(v))) {
      for (const key of ["--ink", "--sub", "--mute"]) tokens[key] = readable(get(key), surfaces, 10);
      for (const key of ["--line", "--line-soft", "--input-border"]) tokens[key] = readable(get(key), surfaces, 3);
    }
  }
  // Dark mode, softer colours (D-0566): tri-state dark_soft_mode
  // ("inherit" | "off" | "on"). Under "inherit", preserve custom palette and
  // non-Classic style preset accents by default; high contrast always wins.
  const effectiveSoftMode = (darkSoftMode === "on" || darkSoftMode === "off")
    ? darkSoftMode
    : (root.dataset.darkSoftMode === "on" || root.dataset.darkSoftMode === "off"
      ? root.dataset.darkSoftMode : "inherit");
  const stylePreset = root.dataset.stylePreset || "";
  const preserveCustomAccent = (colors?.preset === "custom")
    || (Boolean(stylePreset) && stylePreset !== "ark-classic");
  let soft = false;
  if (mode === "dark" && !display.high_contrast) {
    if (effectiveSoftMode === "on") soft = true;
    else if (effectiveSoftMode === "off") soft = false;
    else soft = darkSoftPref() && !preserveCustomAccent;
  }
  const style = getComputedStyle(root);
  const current = key => tokens[key] || style.getPropertyValue(key).trim() || "";
  const surfaces = [current("--bg"), current("--card")].filter(v => HEX.test(v));
  setDarkSoftActive(soft, surfaces);
  root.dataset.darkSoft = soft ? "on" : "off";
  if (soft) Object.assign(tokens, softTokens(current, surfaces, readable));
  for (const [key, value] of Object.entries(tokens)) {
    if (value) { root.style.setProperty(key, value); applied.add(key); }
  }
  const meta = document.querySelector('meta[name="theme-color"]');
  if (meta) meta.content = getComputedStyle(root).getPropertyValue("--bg").trim() || (mode === "dark" ? "#0f141c" : "#f5f6f8");
  if (emit && typeof window !== "undefined" && typeof window.dispatchEvent === "function") {
    window.dispatchEvent(new CustomEvent("ark:theme-applied", {
      detail: { mode, preset: stylePreset || "ark-classic", palette: root.dataset.projectPalette || "" },
    }));
  }
}

// ------------------------------------------------------ theme preference
// "system", "light" or "dark".  A signed-in account's prefs.theme is the
// source of truth (profile.js); this browser keeps one copy,
// "ark.themePref", for the pages before sign-in and the first paint.  The
// light/dark theme in use is derived from it at runtime.  startup-graph.js
// (a classic script, the first one on every page) repeats readThemePref
// inline.

export const THEME_PREF_KEY = "ark.themePref";
export const THEME_PREFS = ["system", "light", "dark"];
// Copies kept by earlier versions (resolved light/dark): read when
// THEME_PREF_KEY is missing, then removed.
export const OLD_THEME_KEYS = ["ark.loginTheme", "ark.theme"];

/** The stored preference, or null when this browser has none. */
export function readThemePref(storage) {
  try {
    let pref = storage?.getItem(THEME_PREF_KEY);
    if (!THEME_PREFS.includes(pref)) {
      pref = null;
      for (const key of OLD_THEME_KEYS) {
        const old = storage?.getItem(key);
        if (!pref && (old === "light" || old === "dark")) pref = old;
      }
      if (pref) storage.setItem(THEME_PREF_KEY, pref);
    }
    for (const key of OLD_THEME_KEYS) storage?.removeItem(key);
    return pref;
  } catch { return null; }
}

export function writeThemePref(storage, pref) {
  const value = THEME_PREFS.includes(pref) ? pref : "light";
  try { storage?.setItem(THEME_PREF_KEY, value); } catch { /* storage unavailable */ }
  return value;
}

export function systemPrefersDark() {
  try { return Boolean(globalThis.matchMedia?.("(prefers-color-scheme: dark)")?.matches); } catch { return false; }
}

/** The light/dark theme for a preference (no preference: light). */
export function resolveTheme(pref, prefersDark = systemPrefersDark()) {
  return pref === "dark" || (pref === "system" && prefersDark) ? "dark" : "light";
}
