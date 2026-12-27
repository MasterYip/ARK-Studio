// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Account-synced Token throughput curve preferences (T-1059).
// Mirrors Go `settings.TokenCurvePrefs` and Android `TokenCurveScale` 1:1.

export const TOKEN_CURVE_PREFS_KEY = "ark.tokenCurvePrefs.v1";
export const TOKEN_CURVE_Y_SCALES = Object.freeze(["linear", "sqrt", "log"]);
export const TOKEN_CURVE_STYLES = Object.freeze(["monotone", "linear"]);
export const TOKEN_CURVE_WINDOWS = Object.freeze(["6h", "24h", "3d", "7d"]);

export const DEFAULT_TOKEN_CURVE_PREFS = Object.freeze({
  smoothing: 0,
  y_scale: "linear",
  curve_style: "monotone",
  show_total: true,
  max_lines: 8,
  default_window: "6h",
});

const local = () => (typeof localStorage === "undefined" ? null : localStorage);
let listener = null;

export function normalizeTokenCurvePrefs(raw) {
  const src = raw && typeof raw === "object" && !Array.isArray(raw) ? raw : {};
  const smRaw = Number(src.smoothing);
  const smoothing = Number.isFinite(smRaw) ? Math.max(0, Math.min(0.95, Math.round(smRaw * 100) / 100)) : 0;
  const y_scale = TOKEN_CURVE_Y_SCALES.includes(src.y_scale) ? src.y_scale : "linear";
  const curve_style = TOKEN_CURVE_STYLES.includes(src.curve_style) ? src.curve_style : "monotone";
  const show_total = typeof src.show_total === "boolean" ? src.show_total : true;
  const mlRaw = Number(src.max_lines);
  const max_lines = Number.isFinite(mlRaw) ? Math.max(3, Math.min(12, Math.round(mlRaw))) : 8;
  const default_window = TOKEN_CURVE_WINDOWS.includes(src.default_window) ? src.default_window : "6h";
  return { smoothing, y_scale, curve_style, show_total, max_lines, default_window };
}

export function readTokenCurvePrefs(storage = local()) {
  try {
    const raw = storage?.getItem?.(TOKEN_CURVE_PREFS_KEY);
    if (raw) return normalizeTokenCurvePrefs(JSON.parse(raw));
  } catch { /* storage unavailable */ }
  return { ...DEFAULT_TOKEN_CURVE_PREFS };
}

export function writeTokenCurvePrefs(patch, storage = local(), { notify = true } = {}) {
  const next = normalizeTokenCurvePrefs({ ...readTokenCurvePrefs(storage), ...(patch || {}) });
  try { storage?.setItem?.(TOKEN_CURVE_PREFS_KEY, JSON.stringify(next)); } catch { /* ignore */ }
  if (notify) listener?.(next);
  return next;
}

export function adoptTokenCurvePrefs(prefs, storage = local()) {
  if (prefs && Object.hasOwn(prefs, "token_curve")) {
    const next = normalizeTokenCurvePrefs(prefs.token_curve);
    try {
      if (prefs.token_curve == null) storage?.removeItem?.(TOKEN_CURVE_PREFS_KEY);
      else storage?.setItem?.(TOKEN_CURVE_PREFS_KEY, JSON.stringify(next));
    } catch { /* ignore */ }
    return null;
  }
  try {
    if (storage?.getItem?.(TOKEN_CURVE_PREFS_KEY)) return readTokenCurvePrefs(storage);
  } catch { /* ignore */ }
  return null;
}

export function onTokenCurvePrefsChange(fn) {
  listener = typeof fn === "function" ? fn : null;
}

/** Causal EMA smoothing: s[i] = a*s[i-1] + (1-a)*x[i]. Returns original copy when a <= 0. */
export function smoothCurveValues(values = [], smoothing = 0) {
  const nums = (Array.isArray(values) ? values : []).map((v) => Math.max(0, Number(v) || 0));
  const a = Number(smoothing);
  if (!nums.length || !Number.isFinite(a) || a <= 0) return nums;
  const alpha = Math.min(0.95, a);
  const out = new Array(nums.length);
  out[0] = nums[0];
  for (let i = 1; i < nums.length; i++) {
    out[i] = alpha * out[i - 1] + (1 - alpha) * nums[i];
  }
  return out;
}

/** Normalizes a non-negative value onto [0, 1] using linear, sqrt, or log1p scaling. */
export function normalizeScaledValue(value, scaleMax, yScale = "linear") {
  const v = Math.max(0, Number(value) || 0);
  const max = Math.max(1, Number(scaleMax) || 1);
  if (yScale === "sqrt") return Math.sqrt(v) / Math.sqrt(max);
  if (yScale === "log") return Math.log1p(v) / Math.log1p(max);
  return v / max;
}

/** Inverse-maps a normalized ratio r in [0, 1] back into raw token units for tick labels. */
export function inverseScaledValue(ratio, scaleMax, yScale = "linear") {
  const r = Math.max(0, Math.min(1, Number(ratio) || 0));
  const max = Math.max(1, Number(scaleMax) || 1);
  if (yScale === "sqrt") {
    const s = r * Math.sqrt(max);
    return s * s;
  }
  if (yScale === "log") return Math.expm1(r * Math.log1p(max));
  return r * max;
}
