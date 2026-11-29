// One token source for native themes, project palettes and reading preferences.
import { darkSoftPref, setDarkSoftActive, setDarkSoftPref, softTokens } from "./dark-soft.js";

const HEX = /^#[0-9a-f]{6}$/i;
const STORAGE_KEY = "ark.display";
let palette = null;
let applied = new Set();
let display = readDisplay();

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
  applyAppearance();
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

/** The colours of `value` ({enabled, light, dark}) for `mode`, or null. */
export function resolvePalette(value, mode) {
  if (!value?.enabled) return null;
  const colors = value[mode];
  return colors && Object.values(colors).filter(v => typeof v === "string" && HEX.test(v)).length ? colors : null;
}

export function paletteTokens(colors, highContrast = false) {
  const c = Object.fromEntries(Object.entries(colors).filter(([, v]) => typeof v === "string" && HEX.test(v)));
  if (!["background", "surface", "text", "muted", "accent", "line"].every(key => c[key])) return {};
  const bg = c.background, surface = c.surface;
  const surfaces = [bg, surface];
  const ink = highContrast ? readable(c.text, surfaces, 10) : c.text;
  const sub = highContrast ? readable(c.muted, surfaces, 10) : c.muted;
  const line = highContrast ? readable(c.line, surfaces, 3) : c.line;
  const accent = c.accent;
  const soft = c.accent_soft || mix(surface, accent, .12);
  return {
    "--bg": bg, "--bg2": mix(bg, surface, .3), "--bg3": mix(surface, bg, .15),
    "--lane": surface, "--card": surface, "--card2": mix(surface, bg, .25),
    "--ink": ink, "--sub": sub, "--mute": sub, "--line": line,
    "--line-soft": highContrast ? line : mix(surface, line, .65),
    "--accent": accent, "--accent-2": readable(c.accent2 || accent, surfaces),
    "--accent-ink": readable("#ffffff", [accent]), "--accent-soft": soft,
    "--blue": accent, "--blue-soft": soft,
    "--green": c.success, "--amber": c.warning, "--red": c.danger,
    "--input-bg": mix(surface, bg, .2), "--input-border": line,
    "--btn": soft, "--btn-ink": readable(accent, [soft]), "--btn-hover": mix(soft, accent, .12),
    "--tag-border": line, "--tag-hover-border": accent, "--tag-hover-ink": readable(accent, surfaces),
    "--chip-bg": mix(surface, bg, .35), "--chip-ink": sub,
    "--scroll": mix(surface, ink, .3), "--scroll-hover": mix(surface, ink, .5),
    "--dash": line, "--stripe": mix(surface, bg, .5),
    "--grid-line": mix(bg, line, .45),
  };
}

// The last inputs applied: a remote refresh re-applies the same palette on
// every live-sync change, and re-setting every root token restyles the whole
// page each time.  An unchanged palette, theme and display do nothing.
let appliedFor = "";

export function applyProjectPalette(value) {
  palette = value;
  const root = typeof document !== "undefined" ? document.documentElement : null;
  const key = JSON.stringify([palette || null, root?.dataset.theme || "", display, darkSoftPref()]);
  if (key === appliedFor) return;
  applyAppearance();
}

export function applyAppearance() {
  const root = document.documentElement;
  appliedFor = JSON.stringify([palette || null, root.dataset.theme || "", display, darkSoftPref()]);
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
    if (HEX.test(accent)) tokens["--accent-ink"] = readable("#ffffff", [accent]);
    const surfaces = [get("--bg"), get("--card")];
    if (display.high_contrast && surfaces.every(v => HEX.test(v))) {
      for (const key of ["--ink", "--sub", "--mute"]) tokens[key] = readable(get(key), surfaces, 10);
      for (const key of ["--line", "--line-soft", "--input-border"]) tokens[key] = readable(get(key), surfaces, 3);
    }
  }
  // Dark mode, softer colours: the one transform (dark-soft.js) over the
  // final tokens, whether they came from a project palette or the native
  // theme.  High contrast wins over it.
  const soft = mode === "dark" && darkSoftPref() && !display.high_contrast;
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
