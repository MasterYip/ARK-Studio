// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Softer colours for dark mode ("深色模式降低亮度").
//
// One transform, applied in one place, to every colour that is painted on a
// dark surface: the theme tokens (native or a project palette), node type
// colours, status and importance colours, and custom node colours.  It works
// in OKLCH so a colour keeps its hue (types stay recognisable) while its
// lightness and chroma come down; a contrast floor against the dark surfaces
// is then restored by raising lightness again, so text stays WCAG AA.
//
// Light mode is never touched: `displayColor` is the identity unless the
// page is in dark mode with the setting on (appearance.js decides).

const HEX = /^#[0-9a-f]{6}$/i;
const STORAGE_KEY = "ark.darkSoft";

export const DARK_SURFACES = ["#0f141c", "#1d2532"]; // native --bg, --card

// Per role: lightness scale and cap (OKLab L, 0..1), chroma scale, and the
// minimum contrast against every dark surface.
export const SOFT_ROLES = {
  hue:  { lscale: 0.92, lmax: 0.74, cscale: 0.7,  floor: 4.5 }, // type/status colours, also used as small text
  fill: { lscale: 0.9,  lmax: 0.6,  cscale: 0.72, floor: 3 },   // large fills: the accent / primary button
  link: { lscale: 0.96, lmax: 0.8,  cscale: 0.75, floor: 4.5 }, // coloured text: links, button ink
  text: { lscale: 1,    lmax: 0.9,  cscale: 0.8,  floor: 4.5 }, // body text: off-white, not white
};

// ------------------------------------------------------------ colour maths
function srgbToLinear(v) { v /= 255; return v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4; }
function linearToSrgb(v) {
  const s = v <= 0.0031308 ? v * 12.92 : 1.055 * v ** (1 / 2.4) - 0.055;
  return Math.round(Math.max(0, Math.min(1, s)) * 255);
}

export function hexToOklch(hex) {
  const [r, g, b] = [1, 3, 5].map((i) => srgbToLinear(parseInt(hex.slice(i, i + 2), 16)));
  const l = Math.cbrt(0.4122214708 * r + 0.5363325363 * g + 0.0514459929 * b);
  const m = Math.cbrt(0.2119034982 * r + 0.6806995451 * g + 0.1073969566 * b);
  const s = Math.cbrt(0.0883024619 * r + 0.2817188376 * g + 0.6299787005 * b);
  const L = 0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s;
  const A = 1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s;
  const B = 0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s;
  return { l: L, c: Math.hypot(A, B), h: Math.atan2(B, A) };
}

export function oklchToHex({ l, c, h }) {
  const A = c * Math.cos(h), B = c * Math.sin(h);
  const l_ = (l + 0.3963377774 * A + 0.2158037573 * B) ** 3;
  const m_ = (l - 0.1055613458 * A - 0.0638541728 * B) ** 3;
  const s_ = (l - 0.0894841775 * A - 1.291485548 * B) ** 3;
  const rgb = [
    4.0767416621 * l_ - 3.3077115913 * m_ + 0.2309699292 * s_,
    -1.2684380046 * l_ + 2.6097574011 * m_ - 0.3413193965 * s_,
    -0.0041960863 * l_ - 0.7034186147 * m_ + 1.707619799 * s_,
  ];
  return "#" + rgb.map((v) => linearToSrgb(v).toString(16).padStart(2, "0")).join("");
}

function luminance(hex) {
  const [r, g, b] = [1, 3, 5].map((i) => srgbToLinear(parseInt(hex.slice(i, i + 2), 16)));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

export function contrastRatio(a, b) {
  const x = luminance(a), y = luminance(b);
  return (Math.max(x, y) + 0.05) / (Math.min(x, y) + 0.05);
}

/**
 * The dark-mode version of `hex` for `role`: lower lightness and chroma, same
 * hue, then at least `floor`:1 against every surface.  Never brighter than
 * the input unless the floor demands it.
 */
export function softenColor(hex, role = "hue", surfaces = DARK_SURFACES) {
  if (typeof hex !== "string" || !HEX.test(hex)) return hex;
  const spec = typeof role === "object" ? role : SOFT_ROLES[role] || SOFT_ROLES.hue;
  const src = hexToOklch(hex.toLowerCase());
  const next = { l: Math.min(src.l * spec.lscale, spec.lmax), c: src.c * spec.cscale, h: src.h };
  if (next.l > src.l) next.l = src.l;
  let out = oklchToHex(next);
  const ok = (color) => surfaces.every((bg) => !HEX.test(bg) || contrastRatio(color, bg) >= spec.floor);
  // Raise lightness until the floor holds (or the colour is as light as it was).
  for (let step = 0; !ok(out) && step < 60; step++) {
    next.l = Math.min(1, next.l + 0.01);
    out = oklchToHex(next);
    if (next.l >= 1) break;
  }
  return out;
}

// Theme tokens and the role each one gets.  Surfaces, lines and the derived
// soft backgrounds are already dark and stay as they are.
export const SEMANTIC_SOFT_ROLES = [
  "unread", "warn", "error", "ok", "running", "info", "comment", "assigned",
];

export const TOKEN_ROLES = {
  "--ink": "text",
  "--accent": "fill", "--blue": "fill",
  "--accent-2": "link", "--btn-ink": "link", "--tag-hover-ink": "link",
  "--green": "hue", "--amber": "hue", "--red": "hue", "--violet": "hue", "--pink": "hue",
  "--sem-unread": "hue", "--sem-warn": "hue", "--sem-error": "hue",
  "--sem-ok": "hue", "--sem-running": "hue", "--sem-info": "hue",
  "--sem-comment": "hue", "--sem-assigned": "hue",
  "--sem-unread-solid": "fill", "--sem-warn-solid": "fill", "--sem-error-solid": "fill",
  "--sem-ok-solid": "fill", "--sem-running-solid": "fill", "--sem-info-solid": "fill",
  "--sem-comment-solid": "fill", "--sem-assigned-solid": "fill",
};

function contrastInk(bgHex) {
  const w = contrastRatio("#ffffff", bgHex);
  const d = contrastRatio("#0b1017", bgHex);
  if (w >= d) return w >= 4.5 ? "#ffffff" : "#000000";
  return d >= 4.5 ? "#0b1017" : "#000000";
}

function mixHex(a, b, weight) {
  const pa = [1, 3, 5].map((i) => parseInt(a.slice(i, i + 2), 16));
  const pb = [1, 3, 5].map((i) => parseInt(b.slice(i, i + 2), 16));
  return "#" + pa.map((v, i) => Math.round(v * (1 - weight) + pb[i] * weight).toString(16).padStart(2, "0")).join("");
}

/**
 * Softened values for the theme tokens.  `get(name)` returns the current
 * value; non-hex values are skipped.  `surfaces` are the active dark
 * background and card.  `--accent-soft`, `--btn`, `--btn-hover`, `--btn-ink`,
 * `--accent-ink` and `--sem-on-*` follow the softened fills together.
 */
export function softTokens(get, surfaces = DARK_SURFACES, readable = null) {
  const out = {};
  for (const [name, role] of Object.entries(TOKEN_ROLES)) {
    const value = String(get(name) || "").trim();
    if (HEX.test(value)) out[name] = softenColor(value, role, surfaces);
  }
  if (out["--accent"]) {
    out["--accent-ink"] = contrastInk(out["--accent"]);
    const cardSurface = surfaces[surfaces.length - 1];
    if (HEX.test(cardSurface)) {
      const softBg = mixHex(cardSurface, out["--accent"], 0.22);
      out["--accent-soft"] = softBg;
      out["--blue-soft"] = softBg;
      out["--btn"] = softBg;
      out["--btn-hover"] = mixHex(softBg, out["--accent"], 0.14);
      out["--btn-ink"] = readable
        ? readable(out["--accent"], [softBg], 4.5)
        : softenColor(out["--accent"], "link", [softBg]);
    }
  }
  for (const role of SEMANTIC_SOFT_ROLES) {
    const solid = out[`--sem-${role}-solid`];
    if (solid) out[`--sem-on-${role}`] = contrastInk(solid);
  }
  return out;
}

// ------------------------------------------------------------- live state
let active = false;
let surfaces = DARK_SURFACES;
let cache = new Map();

/** The person's preference on this device (on unless turned off). */
export function darkSoftPref() {
  try { return localStorage.getItem(STORAGE_KEY) !== "off"; } catch { return true; }
}

export function setDarkSoftPref(on) {
  try { localStorage.setItem(STORAGE_KEY, on ? "on" : "off"); } catch { /* private browsing */ }
}

/** Called by appearance.js on every theme/palette change. */
export function setDarkSoftActive(on, activeSurfaces = DARK_SURFACES) {
  const next = activeSurfaces.filter((v) => HEX.test(v));
  const key = next.join(",");
  if (on !== active || key !== surfaces.join(",")) cache = new Map();
  active = Boolean(on);
  surfaces = next.length ? next : DARK_SURFACES;
}

export function darkSoftActive() { return active; }

/** The colour to paint: softened in dark mode with the setting on, else unchanged. */
export function displayColor(hex, role = "hue") {
  if (!active || typeof hex !== "string") return hex;
  const key = `${role}:${hex}`;
  let out = cache.get(key);
  if (out === undefined) {
    out = softenColor(hex, role, surfaces);
    cache.set(key, out);
  }
  return out;
}
