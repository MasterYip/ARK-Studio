// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure Style System model: schema, validation, Custom CSS sanitizer (D-0563=A),
// WCAG contrast helper, and ark.style.v1 JSON pack import/export.
// Zero module imports so every layer (overrides, presets, engine, tests) can
// import it cleanly without cycles.

export const STYLE_SCHEMA_VERSION = "ark.style.v1";
export const MAX_CUSTOM_CSS_BYTES = 32 * 1024;
export const MAX_FONT_STACK_LEN = 240;
export const MAX_SAVED_STYLES = 20;
export const MAX_SAVED_STYLE_NAME_LEN = 64;
export const MAX_SAVED_STYLE_UPDATED_AT_LEN = 40;

export const STYLE_PRESET_IDS = Object.freeze([
  "ark-classic",
  "linear-precision",
  "soft-glass",
  "editorial-paper",
  "terminal-mono",
  "nordic-minimal",
]);

export const DARK_SOFT_MODES = Object.freeze(["inherit", "off", "on"]);
export const RADIUS_SCALES = Object.freeze(["sharp", "small", "medium", "large", "pill"]);
export const SHADOW_STYLES = Object.freeze(["none", "subtle", "elevated", "ambient", "hard"]);
export const DENSITIES = Object.freeze(["compact", "default", "comfortable"]);
export const CARD_BG_MODES = Object.freeze(["solid", "elevated", "tinted", "frosted", "bordered", "flat"]);

// Pure system font stacks (D-0565=A: zero WOFF2, strict font-src 'self' data: CSP).
export const FONT_PRESETS = Object.freeze({
  system: Object.freeze({
    sans: 'system-ui, -apple-system, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei UI", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
    display: 'system-ui, -apple-system, "Segoe UI", "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei UI", sans-serif',
    mono: '"JetBrains Mono", "Cascadia Mono", SFMono-Regular, Menlo, Consolas, ui-monospace, "Liberation Mono", monospace',
  }),
  geometric: Object.freeze({
    sans: '"SF Pro Text", "Segoe UI Variable", system-ui, -apple-system, "PingFang SC", "Noto Sans CJK SC", sans-serif',
    display: '"SF Pro Display", "Segoe UI Variable Display", system-ui, -apple-system, "PingFang SC", sans-serif',
    mono: '"SF Mono", "JetBrains Mono", "Cascadia Mono", ui-monospace, Menlo, Consolas, monospace',
  }),
  editorial: Object.freeze({
    sans: 'system-ui, -apple-system, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
    display: 'Georgia, "Times New Roman", "Songti SC", "Noto Serif CJK SC", "STSong", "SimSun", serif',
    mono: 'ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
  }),
  mono: Object.freeze({
    sans: '"JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, "PingFang SC", "Microsoft YaHei", monospace',
    display: '"JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, "PingFang SC", monospace',
    mono: '"JetBrains Mono", "Cascadia Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, "Liberation Mono", monospace',
  }),
});

export const FONT_PRESET_IDS = Object.freeze(Object.keys(FONT_PRESETS));

export const DEFAULT_STYLE_CONFIG = Object.freeze({
  preset: "ark-classic",
  dark_soft_mode: "inherit",
  tokens: Object.freeze({}),
  custom_css: "",
  active_custom_id: "",
  saved_styles: Object.freeze([]),
});

const HEX = /^#[0-9a-f]{6}$/i;
const SAVED_STYLE_ID_RE = /^[A-Za-z0-9_-]{1,64}$/;
const SAFE_FONT_STACK_RE = /^[A-Za-z0-9 ,"'_\-.]+$/;
const CSS_URL_RE = /\burl\s*\(([^)]*)\)/gi;
const CSS_ESCAPE_RE = /\\([0-9a-fA-F]{1,6})\s?|\\([^\r\n\f])/g;
export const PALETTE_COLOR_KEYS = Object.freeze([
  "accent", "accent2", "accent_soft", "background", "surface", "text", "muted", "line",
  "success", "warning", "danger", "unread", "running", "comment", "assigned",
]);

export function utf8ByteLength(str) {
  const s = String(str ?? "");
  if (typeof TextEncoder !== "undefined") return new TextEncoder().encode(s).length;
  return unescape(encodeURIComponent(s)).length;
}

function decodeCssEscapes(str) {
  return str.replace(CSS_ESCAPE_RE, (tok, hexCode, escapedChar) => {
    if (escapedChar !== undefined) return escapedChar;
    const cp = parseInt(hexCode, 16);
    if (!Number.isFinite(cp) || cp <= 0 || cp > 0x10ffff) return "";
    try { return String.fromCodePoint(cp); } catch { return ""; }
  });
}

/* i18n-ignore-start: pure zero-import validation & schema diagnostics */
function scanAndStripCss(raw) {
  let out = "";
  let depth = 0;
  let quote = "";
  let line = 1;
  let openBraceLine = 1;
  for (let i = 0; i < raw.length; i++) {
    const ch = raw[i];
    if (ch === "\n") line += 1;
    if (quote) {
      out += ch;
      if (ch === "\\" && i + 1 < raw.length) {
        i += 1;
        out += raw[i];
        if (raw[i] === "\n") line += 1;
        continue;
      }
      if (ch === "\n" || ch === "\r") {
        return { ok: false, error: "Unclosed string literal in custom CSS", line };
      }
      if (ch === quote) quote = "";
      continue;
    }
    if (ch === "/" && raw[i + 1] === "*") {
      const startLine = line;
      const end = raw.indexOf("*/", i + 2);
      if (end < 0) return { ok: false, error: "Unclosed /* comment in custom CSS", line: startLine };
      const chunk = raw.slice(i, end + 2);
      for (let j = 0; j < chunk.length; j++) if (chunk[j] === "\n") line += 1;
      i = end + 1;
      continue;
    }
    if (ch === "*" && raw[i + 1] === "/") {
      return { ok: false, error: "Unexpected */ comment terminator in custom CSS", line };
    }
    if (ch === '"' || ch === "'") {
      quote = ch;
      out += ch;
      continue;
    }
    if (ch === "{") {
      if (depth === 0) openBraceLine = line;
      depth += 1;
    } else if (ch === "}") {
      depth -= 1;
      if (depth < 0) return { ok: false, error: "Unmatched closing brace } in custom CSS", line };
    }
    out += ch;
  }
  if (quote) return { ok: false, error: "Unclosed string literal in custom CSS", line };
  if (depth !== 0) return { ok: false, error: "Unclosed brace { in custom CSS", line: openBraceLine };
  return { ok: true, stripped: out };
}

function validateCssUrlArg(arg) {
  const trimmed = String(arg || "").trim().replace(/^["']|["']$/g, "").trim();
  if (!trimmed) return "Empty url() is not allowed in custom CSS";
  const compact = trimmed.replace(/\s+/g, "").toLowerCase();
  if (compact.startsWith("http://") || compact.startsWith("https://") || compact.startsWith("//")) {
    return `External url() is blocked in custom CSS: ${trimmed}`;
  }
  if (compact.startsWith("javascript:") || compact.startsWith("vbscript:") || compact.startsWith("file:")) {
    return "Unsafe url() scheme is blocked in custom CSS";
  }
  if (compact.startsWith("data:")) {
    if (compact.startsWith("data:image/")) return "";
    return "Only data:image/ URLs are allowed for data: in custom CSS";
  }
  if (compact.startsWith("./")) {
    if (compact.includes("..")) return "Relative url() cannot traverse parent directories";
    return "";
  }
  return "url() in custom CSS must use data:image/ or a relative ./ path";
}

/**
 * Validate personal Custom CSS (D-0563=A).
 * Returns `{ ok, css, error, line, warnings }`.
 */
export function validateCustomCss(raw) {
  if (raw == null || raw === "") return { ok: true, css: "", error: "", line: 0, warnings: [] };
  if (typeof raw !== "string") return { ok: false, css: "", error: "custom_css must be a string", line: 0, warnings: [] };
  const bytes = utf8ByteLength(raw);
  if (bytes > MAX_CUSTOM_CSS_BYTES) {
    return { ok: false, css: "", error: `Custom CSS exceeds ${MAX_CUSTOM_CSS_BYTES} byte limit (${bytes} bytes)`, line: 0, warnings: [] };
  }
  if (!raw.trim()) return { ok: true, css: "", error: "", line: 0, warnings: [] };
  for (let i = 0; i < raw.length; i++) {
    const code = raw.charCodeAt(i);
    if ((code < 0x20 && code !== 0x09 && code !== 0x0a && code !== 0x0d) || code === 0x7f) {
      return { ok: false, css: "", error: "Custom CSS contains forbidden control characters", line: 0, warnings: [] };
    }
  }
  const scanned = scanAndStripCss(raw);
  if (!scanned.ok) return { ok: false, css: "", error: scanned.error, line: scanned.line, warnings: [] };
  const decoded = decodeCssEscapes(scanned.stripped);
  const lower = decoded.toLowerCase();
  const rawLower = raw.toLowerCase();
  for (const seq of ["</style", "<!--"]) {
    if (rawLower.includes(seq) || lower.includes(seq)) {
      return { ok: false, css: "", error: `Custom CSS contains forbidden sequence: ${seq}`, line: 0, warnings: [] };
    }
  }
  const blocked = ["@import", "@charset", "expression(", "-moz-binding", "behavior:", "javascript:", "vbscript:"];
  for (const rule of blocked) {
    if (lower.includes(rule)) {
      return { ok: false, css: "", error: `Custom CSS disallows ${rule}`, line: 0, warnings: [] };
    }
  }
  CSS_URL_RE.lastIndex = 0;
  let match;
  while ((match = CSS_URL_RE.exec(decoded)) !== null) {
    const err = validateCssUrlArg(match[1]);
    if (err) return { ok: false, css: "", error: err, line: 0, warnings: [] };
  }
  const warnings = [];
  if (/(?:^|[},;\s])(?:html|body|#app|#topbar)\b[^{]*\{[^}]*(?:display\s*:\s*none|visibility\s*:\s*hidden|opacity\s*:\s*0(?:\.0+)?\b)/i.test(decoded)) {
    warnings.push("Rule may hide critical app chrome (#topbar / #app / body); safety rollback will guard recovery.");
  }
  return { ok: true, css: raw, error: "", line: 0, warnings };
}

export function isSafeFontStack(value) {
  if (typeof value !== "string") return false;
  const s = value.trim();
  if (!s || s.length > MAX_FONT_STACK_LEN) return false;
  if (!SAFE_FONT_STACK_RE.test(s)) return false;
  const lower = s.toLowerCase();
  return !lower.includes("url(") && !lower.includes("expression(");
}

function clampNum(raw, min, max) {
  const n = typeof raw === "string" ? Number(raw.replace(/px$/i, "").trim()) : Number(raw);
  if (!Number.isFinite(n) || n < min || n > max) return null;
  return Math.round(n * 1000) / 1000;
}

export function normalizeStyleTokens(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  const out = {};
  if (FONT_PRESET_IDS.includes(raw.font_preset)) out.font_preset = raw.font_preset;
  for (const key of ["font_sans", "font_display", "font_mono"]) {
    if (typeof raw[key] === "string" && isSafeFontStack(raw[key])) out[key] = raw[key].trim();
  }
  const ts = clampNum(raw.type_scale, 0.92, 1.12);
  if (ts !== null) out.type_scale = ts;
  if (RADIUS_SCALES.includes(raw.radius_scale)) out.radius_scale = raw.radius_scale;
  const bw = clampNum(raw.border_width, 0.5, 2.5);
  if (bw !== null) out.border_width = bw;
  if (SHADOW_STYLES.includes(raw.shadow_style)) out.shadow_style = raw.shadow_style;
  if (DENSITIES.includes(raw.density)) out.density = raw.density;
  const ms = clampNum(raw.motion_scale, 0, 1.5);
  if (ms !== null) out.motion_scale = ms;
  const sb = clampNum(raw.surface_blur, 0, 20);
  if (sb !== null) out.surface_blur = sb;
  if (CARD_BG_MODES.includes(raw.card_bg_mode)) out.card_bg_mode = raw.card_bg_mode;
  return out;
}

function hasControlChars(str) {
  for (let i = 0; i < str.length; i++) {
    const code = str.charCodeAt(i);
    if (code < 0x20 || code === 0x7f) return true;
  }
  return false;
}

function cleanSavedPalette(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const light = cleanPackPaletteMode(raw.light);
  const dark = cleanPackPaletteMode(raw.dark);
  if (!light || !dark) return null;
  if (hexLuminance(light.background) <= 0.179 || hexLuminance(dark.background) > 0.179) return null;
  return {
    enabled: raw.enabled !== false,
    light: { preset: light.preset || "custom", ...light },
    dark: { preset: dark.preset || "custom", ...dark },
  };
}

/** Normalize one saved custom style entry; returns null if invalid. */
export function normalizeSavedStyleEntry(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const id = typeof raw.id === "string" ? raw.id.trim() : "";
  if (!SAVED_STYLE_ID_RE.test(id)) return null;
  const name = typeof raw.name === "string" ? raw.name.trim() : "";
  if (!name || name.length > MAX_SAVED_STYLE_NAME_LEN || hasControlChars(name)) return null;
  const basePreset = STYLE_PRESET_IDS.includes(raw.base_preset) ? raw.base_preset : "ark-classic";
  const darkSoftMode = DARK_SOFT_MODES.includes(raw.dark_soft_mode) ? raw.dark_soft_mode : "inherit";
  const tokens = normalizeStyleTokens(raw.tokens);
  const palette = cleanSavedPalette(raw.palette);
  const cssCheck = validateCustomCss(typeof raw.custom_css === "string" ? raw.custom_css : "");
  const customCss = cssCheck.ok ? cssCheck.css : "";
  const updatedAtRaw = typeof raw.updated_at === "string" ? raw.updated_at.trim() : "";
  const updatedAt = updatedAtRaw && updatedAtRaw.length <= MAX_SAVED_STYLE_UPDATED_AT_LEN && !hasControlChars(updatedAtRaw)
    ? updatedAtRaw
    : "";
  const out = { id, name, base_preset: basePreset };
  if (darkSoftMode !== "inherit") out.dark_soft_mode = darkSoftMode;
  if (Object.keys(tokens).length) out.tokens = tokens;
  if (palette) out.palette = palette;
  if (customCss) out.custom_css = customCss;
  if (updatedAt) out.updated_at = updatedAt;
  return out;
}

/** Normalize and cap saved custom styles (max MAX_SAVED_STYLES, unique ids). */
export function normalizeSavedStyles(raw) {
  if (!Array.isArray(raw)) return [];
  const out = [];
  const seen = new Set();
  for (const item of raw) {
    if (out.length >= MAX_SAVED_STYLES) break;
    const clean = normalizeSavedStyleEntry(item);
    if (!clean || seen.has(clean.id)) continue;
    seen.add(clean.id);
    out.push(clean);
  }
  return out;
}

export function isDefaultStyleConfig(cfg) {
  if (!cfg || typeof cfg !== "object") return true;
  const preset = cfg.preset || "ark-classic";
  const dsMode = cfg.dark_soft_mode || "inherit";
  const tokens = cfg.tokens && typeof cfg.tokens === "object" ? cfg.tokens : {};
  const css = typeof cfg.custom_css === "string" ? cfg.custom_css.trim() : "";
  const saved = normalizeSavedStyles(cfg.saved_styles);
  return preset === "ark-classic" && dsMode === "inherit" && Object.keys(tokens).length === 0 && !css && saved.length === 0;
}

/**
 * Normalize a personal style config for storage/runtime.
 * Returns null when all fields are empty or at defaults (keeps JSON omitted).
 */
export function normalizeStyleConfig(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return null;
  const preset = STYLE_PRESET_IDS.includes(raw.preset) ? raw.preset : "ark-classic";
  const darkSoftMode = DARK_SOFT_MODES.includes(raw.dark_soft_mode) ? raw.dark_soft_mode : "inherit";
  const tokens = normalizeStyleTokens(raw.tokens);
  const cssCheck = validateCustomCss(typeof raw.custom_css === "string" ? raw.custom_css : "");
  const customCss = cssCheck.ok ? cssCheck.css : "";
  const savedStyles = normalizeSavedStyles(raw.saved_styles);
  const activeCustomRaw = typeof raw.active_custom_id === "string" ? raw.active_custom_id.trim() : "";
  const activeCustomId = activeCustomRaw && savedStyles.some((s) => s.id === activeCustomRaw) ? activeCustomRaw : "";
  if (preset === "ark-classic" && darkSoftMode === "inherit" && Object.keys(tokens).length === 0 && !customCss && savedStyles.length === 0) {
    return null;
  }
  const out = { preset };
  if (darkSoftMode !== "inherit") out.dark_soft_mode = darkSoftMode;
  if (Object.keys(tokens).length) out.tokens = tokens;
  if (customCss) out.custom_css = customCss;
  if (activeCustomId) out.active_custom_id = activeCustomId;
  if (savedStyles.length) out.saved_styles = savedStyles;
  return out;
}

// -------------------------------------------------- WCAG contrast helpers
function hexLuminance(hex) {
  const ch = [1, 3, 5].map((i) => {
    const v = parseInt(hex.slice(i, i + 2), 16) / 255;
    return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * ch[0] + 0.7152 * ch[1] + 0.0722 * ch[2];
}

export function hexContrast(a, b) {
  if (!HEX.test(a || "") || !HEX.test(b || "")) return 0;
  const x = hexLuminance(a), y = hexLuminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

export function checkPaletteContrast(palette) {
  const warnings = [];
  if (!palette || typeof palette !== "object") return warnings;
  for (const mode of ["light", "dark"]) {
    const m = palette[mode];
    if (!m || typeof m !== "object") continue;
    if (HEX.test(m.text || "") && HEX.test(m.background || "")) {
      const ratio = hexContrast(m.text, m.background);
      if (ratio < 4.5) warnings.push(`${mode}: text/background contrast ${ratio.toFixed(2)}:1 is below WCAG AA (4.5:1)`);
    }
    if (HEX.test(m.text || "") && HEX.test(m.surface || "")) {
      const ratio = hexContrast(m.text, m.surface);
      if (ratio < 4.5) warnings.push(`${mode}: text/surface contrast ${ratio.toFixed(2)}:1 is below WCAG AA (4.5:1)`);
    }
    if (HEX.test(m.accent || "")) {
      const best = Math.max(hexContrast("#ffffff", m.accent), hexContrast("#0b1017", m.accent));
      if (best < 4.5) warnings.push(`${mode}: accent button text contrast ${best.toFixed(2)}:1 is below WCAG AA (4.5:1)`);
    }
  }
  return warnings;
}

function cleanPackPaletteMode(raw) {
  if (!raw || typeof raw !== "object") return null;
  const out = {};
  if (typeof raw.preset === "string" && raw.preset.trim()) out.preset = raw.preset.trim().toLowerCase();
  for (const key of PALETTE_COLOR_KEYS) {
    if (typeof raw[key] === "string" && HEX.test(raw[key].trim())) out[key] = raw[key].trim().toLowerCase();
  }
  return out.background ? out : null;
}

/** Build a shareable ark.style.v1 JSON object from current style & palette. */
export function exportStylePack({ meta = {}, style = null, palette = null } = {}) {
  const norm = normalizeStyleConfig(style) || { preset: "ark-classic" };
  const cleanMeta = {
    id: String(meta.id || norm.preset || "custom-style").slice(0, 64),
    name: String(meta.name || "Custom ARK Style").slice(0, 80),
    author: String(meta.author || "").slice(0, 64),
    description: String(meta.description || "").slice(0, 240),
  };
  const pack = {
    schema: STYLE_SCHEMA_VERSION,
    meta: cleanMeta,
    base_preset: norm.preset || "ark-classic",
    dark_soft_mode: norm.dark_soft_mode || "inherit",
    tokens: { ...(norm.tokens || {}) },
  };
  if (palette && palette.light && palette.dark) {
    const light = cleanPackPaletteMode(palette.light);
    const dark = cleanPackPaletteMode(palette.dark);
    if (light && dark) {
      pack.palette = { enabled: palette.enabled !== false, light, dark };
    }
  }
  if (norm.custom_css) pack.custom_css = norm.custom_css;
  return pack;
}

/** Validate and import an ark.style.v1 JSON pack (string or object). */
export function importStylePack(input, { contrastCheck = true } = {}) {
  let raw = input;
  if (typeof raw === "string") {
    try { raw = JSON.parse(raw); } catch {
      return { ok: false, error: "Invalid JSON syntax", style: null, palette: null, meta: null, warnings: [] };
    }
  }
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) {
    return { ok: false, error: "Style pack must be a JSON object", style: null, palette: null, meta: null, warnings: [] };
  }
  if (raw.schema !== STYLE_SCHEMA_VERSION) {
    return { ok: false, error: `Unsupported style pack schema (expected "${STYLE_SCHEMA_VERSION}")`, style: null, palette: null, meta: null, warnings: [] };
  }
  const preset = STYLE_PRESET_IDS.includes(raw.base_preset)
    ? raw.base_preset
    : (STYLE_PRESET_IDS.includes(raw.preset) ? raw.preset : "ark-classic");
  const dsModeRaw = raw.dark_soft_mode || raw.palette?.dark_soft_override || "inherit";
  const darkSoftMode = DARK_SOFT_MODES.includes(dsModeRaw) ? dsModeRaw : "inherit";
  const cssResult = validateCustomCss(typeof raw.custom_css === "string" ? raw.custom_css : "");
  if (!cssResult.ok) {
    return { ok: false, error: cssResult.error, style: null, palette: null, meta: null, warnings: [] };
  }
  const tokens = normalizeStyleTokens(raw.tokens);
  const style = normalizeStyleConfig({
    preset,
    dark_soft_mode: darkSoftMode,
    tokens,
    custom_css: cssResult.css,
  }) || { preset: "ark-classic" };
  let palette = null;
  if (raw.palette && typeof raw.palette === "object") {
    const light = cleanPackPaletteMode(raw.palette.light);
    const dark = cleanPackPaletteMode(raw.palette.dark);
    if (light && dark) {
      palette = {
        enabled: raw.palette.enabled !== false,
        light: { preset: light.preset || "custom", ...light },
        dark: { preset: dark.preset || "custom", ...dark },
      };
    }
  }
  const warnings = [...cssResult.warnings];
  if (contrastCheck && palette) warnings.push(...checkPaletteContrast(palette));
  const meta = {
    id: String(raw.meta?.id || preset).slice(0, 64),
    name: String(raw.meta?.name || preset).slice(0, 80),
    author: String(raw.meta?.author || "").slice(0, 64),
    description: String(raw.meta?.description || "").slice(0, 240),
  };
  return { ok: true, error: "", style, palette, meta, warnings };
}
/* i18n-ignore-end */
