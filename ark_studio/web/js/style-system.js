// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Base C unified style engine (T-0723, D-0562, D-0563=A, D-0566=A):
//   - Applies Layer 1 (preset/custom palette via appearance.js),
//     Layer 2 (structural data-* attributes and CSS custom properties),
//     Layer 3 (sanitized <style id="ark-custom-style"> via textContent ONLY).
//   - Implements 3 escape hatches:
//     1) ?safe-style=1 / ?safe=1 boot bypass (preserves saved CSS draft)
//     2) 1-frame post-apply DOM visibility health check + auto-rollback
//     3) Ctrl+Alt+Shift+0 hotkey + Shadow DOM #ark-style-recovery-host banner
//   - Persists compact ark.styleBootCache for zero-flash startup & login pages.
//   - Strictly one-way import DAG: style-system.js -> appearance.js -> dark-soft.js.

import {
  DEFAULT_STYLE_CONFIG,
  normalizeStyleConfig,
  validateCustomCss,
} from "./style-tokens-model.js";
import { getStylePreset, resolveStyleTokens } from "./style-presets.js";
import {
  applyAppearance,
  applyProjectPalette,
  onColor,
  setDarkSoftMode,
} from "./appearance.js";

export const STYLE_BOOT_CACHE_KEY = "ark.styleBootCache";
export const CUSTOM_STYLE_EL_ID = "ark-custom-style";
export const RECOVERY_HOST_ID = "ark-style-recovery-host";

const LAYER2_PROPS = [
  "--font-sans",
  "--font-display",
  "--font-mono",
  "--border-width",
  "--border-width-strong",
  "--motion-scale",
  "--surface-blur",
  "--type-scale",
];

let safeStyleSuspended = false;
let safeStyleReason = "";
let activeConfig = { ...DEFAULT_STYLE_CONFIG };
let activeBasePalette = null;
let lastRollbackMessage = "";
let recoveryCallbacks = { onOpenEditor: null, onClearCss: null, onResume: null };
const previewLocks = new Set();
let hotkeyInstalled = false;

export function isSafeStyleUrl(search = typeof location !== "undefined" ? location.search : "") {
  try {
    const params = new URLSearchParams(search || "");
    return params.get("safe-style") === "1" || params.get("safe") === "1";
  } catch {
    return false;
  }
}

export function isSafeStyleActive() { return safeStyleSuspended; }
export function getSafeStyleReason() { return safeStyleReason; }
export function getLastStyleRollback() { return lastRollbackMessage; }

/** Prevent background Live-Sync from clobbering unsaved Settings previews (RC-2). */
export function setStylePreviewLock(owner, locked) {
  if (!owner) return;
  if (locked) previewLocks.add(String(owner));
  else previewLocks.delete(String(owner));
}

export function isStylePreviewLocked() {
  return previewLocks.size > 0;
}

export function configureStyleRecovery(callbacks = {}) {
  recoveryCallbacks = { ...recoveryCallbacks, ...callbacks };
}

function getOrCreateCustomStyleEl(doc) {
  let el = doc.getElementById(CUSTOM_STYLE_EL_ID);
  if (!el) {
    el = doc.createElement("style");
    el.id = CUSTOM_STYLE_EL_ID;
    el.setAttribute("data-ark-custom-style", "1");
    (doc.head || doc.documentElement).appendChild(el);
  }
  return el;
}

function clearCustomStyleEl(doc) {
  const el = doc?.getElementById?.(CUSTOM_STYLE_EL_ID);
  if (el) el.textContent = "";
}

function writeBootCache(doc, root, presetId, resolvedTokens) {
  if (typeof localStorage === "undefined" || !doc || !root) return;
  try {
    const cs = typeof getComputedStyle === "function" ? getComputedStyle(root) : null;
    const read = (k, fallback = "") => (cs ? cs.getPropertyValue(k).trim() : "") || fallback;
    const mode = root.dataset.theme === "dark" ? "dark" : "light";
    const preset = getStylePreset(presetId);
    const pal = preset.palette[mode];
    const bg = read("--bg", pal.background);
    const surface = read("--card", pal.surface);
    const ink = read("--ink", pal.text);
    const sub = read("--sub", pal.muted);
    const mute = read("--mute", pal.muted);
    const line = read("--line", pal.line);
    const accent = read("--accent", pal.accent);
    const accentInk = read("--accent-ink", onColor(accent));
    const snapshot = {
      v: 1,
      mode,
      preset: presetId,
      density: resolvedTokens.density || "default",
      radius_scale: resolvedTokens.radius_scale || "medium",
      shadow_style: resolvedTokens.shadow_style || "subtle",
      font_sans: resolvedTokens.font_sans || "",
      font_display: resolvedTokens.font_display || "",
      font_mono: resolvedTokens.font_mono || "",
      entry: { bg, surface, ink, sub, mute, line, accent, accentInk },
    };
    localStorage.setItem(STYLE_BOOT_CACHE_KEY, JSON.stringify(snapshot));
  } catch { /* private browsing or storage full */ }
}

/**
 * Inspect critical UI chrome after applying custom CSS.
 * Returns `{ ok: true }` or `{ ok: false, target, reason }`.
 */
export function checkCriticalUiHealth(doc = typeof document !== "undefined" ? document : null) {
  if (!doc || typeof getComputedStyle !== "function") return { ok: true };
  const selectors = ["#topbar", "#app", "[data-style-editor-root]", "[data-style-reset-btn]"];
  for (const sel of selectors) {
    const el = doc.querySelector?.(sel);
    if (!el || el.hidden || el.getAttribute?.("aria-hidden") === "true") continue;
    const cs = getComputedStyle(el);
    if (!cs) continue;
    if (cs.display === "none") return { ok: false, target: sel, reason: `${sel} has display: none` };
    if (cs.visibility === "hidden" || cs.visibility === "collapse") {
      return { ok: false, target: sel, reason: `${sel} has visibility: ${cs.visibility}` };
    }
    const opacity = parseFloat(cs.opacity);
    if (Number.isFinite(opacity) && opacity < 0.1) {
      return { ok: false, target: sel, reason: `${sel} has opacity ${opacity}` };
    }
    if (typeof el.getBoundingClientRect === "function") {
      const rect = el.getBoundingClientRect();
      if (rect && (rect.width <= 0 || rect.height <= 0)) {
        return { ok: false, target: sel, reason: `${sel} collapsed to ${Math.round(rect.width)}x${Math.round(rect.height)}` };
      }
    }
  }
  return { ok: true };
}

/**
 * Mount the isolated Shadow DOM recovery banner (#ark-style-recovery-host).
 * External custom CSS cannot pierce Shadow DOM to hide these controls.
 */
export function showStyleRecoveryBanner({
  reason = "",
  doc = typeof document !== "undefined" ? document : null,
} = {}) {
  if (!doc || !doc.body) return null;
  let host = doc.getElementById(RECOVERY_HOST_ID);
  if (!host) {
    host = doc.createElement("div");
    host.id = RECOVERY_HOST_ID;
    host.setAttribute("data-ark-style-recovery", "1");
    doc.body.appendChild(host);
  }
  const shadow = host.shadowRoot || (typeof host.attachShadow === "function" ? host.attachShadow({ mode: "open" }) : host);
  const zh = String(doc.documentElement?.lang || "").toLowerCase().startsWith("zh");
  /* i18n-ignore-start: isolated Shadow DOM emergency recovery fallback */
  const title = zh ? "样式安全恢复模式已启用" : "Style Safe Recovery Active";
  const detail = reason
    ? (zh ? `已暂停自定义样式（${reason}），已保存的 CSS 草稿仍保留。` : `Custom style paused (${reason}). Your saved CSS draft is preserved.`)
    : (zh ? "已跳过自定义样式和预设以保护界面可用，你的 CSS 草稿未被删除。" : "Custom style and preset were bypassed on boot. Your saved CSS draft was not deleted.");
  const lblOpen = zh ? "打开样式设置修复" : "Open Style Studio";
  const lblClear = zh ? "清空自定义 CSS" : "Clear Custom CSS";
  const lblResume = zh ? "恢复启用" : "Resume Style";
  const lblDismiss = zh ? "关闭提示" : "Dismiss";
  /* i18n-ignore-end */

  shadow.textContent = "";
  const styleEl = doc.createElement("style");
  styleEl.textContent = [
    ":host{all:initial!important;position:fixed!important;bottom:16px!important;right:16px!important;z-index:2147483647!important;display:block!important;visibility:visible!important;opacity:1!important;pointer-events:auto!important;font-family:system-ui,-apple-system,sans-serif!important}",
    ".bar{display:flex;flex-direction:column;gap:8px;max-width:420px;padding:12px 14px;border-radius:10px;background:#111827;color:#f9fafb;border:1px solid #f59e0b;box-shadow:0 12px 32px rgba(0,0,0,.45);font-size:var(--fs-ui,.82em);line-height:1.45}",
    ".hd{display:flex;align-items:center;justify-content:space-between;gap:8px;font-weight:700;color:#fbbf24}",
    ".msg{margin:0;color:#e5e7eb;font-size:var(--fs-sm,.78em)}",
    ".acts{display:flex;flex-wrap:wrap;gap:6px}",
    "button{cursor:pointer;border-radius:6px;padding:5px 10px;font:600 var(--fs-sm,.78em)/1.2 system-ui,sans-serif;border:1px solid #374151;background:#1f2937;color:#f9fafb}",
    "button:hover{background:#374151}",
    "button.primary{background:#2563eb;border-color:#2563eb;color:#ffffff}",
    "button.danger{background:#991b1b;border-color:#dc2626;color:#ffffff}",
  ].join("");

  const bar = doc.createElement("div");
  bar.className = "bar";
  bar.setAttribute("role", "alert");
  const hd = doc.createElement("div");
  hd.className = "hd";
  hd.textContent = title;
  const msg = doc.createElement("p");
  msg.className = "msg";
  msg.textContent = detail;
  const acts = doc.createElement("div");
  acts.className = "acts";

  const makeBtn = (label, cls, attr, fn) => {
    const b = doc.createElement("button");
    b.type = "button";
    if (cls) b.className = cls;
    b.setAttribute(attr, "1");
    b.textContent = label;
    b.addEventListener("click", fn);
    return b;
  };
  acts.append(
    makeBtn(lblOpen, "primary", "data-recovery-open", () => {
      if (recoveryCallbacks.onOpenEditor) recoveryCallbacks.onOpenEditor();
      else if (typeof location !== "undefined") location.hash = "#/settings?settings=display";
    }),
    makeBtn(lblClear, "danger", "data-recovery-clear", () => {
      clearCustomStyleEl(doc);
      if (recoveryCallbacks.onClearCss) recoveryCallbacks.onClearCss();
      hideStyleRecoveryBanner(doc);
    }),
    makeBtn(lblResume, "", "data-recovery-resume", () => {
      resumeCustomStyle({ doc });
    }),
    makeBtn(lblDismiss, "", "data-recovery-dismiss", () => hideStyleRecoveryBanner(doc)),
  );
  bar.append(hd, msg, acts);
  shadow.append(styleEl, bar);
  return host;
}

export function hideStyleRecoveryBanner(doc = typeof document !== "undefined" ? document : null) {
  doc?.getElementById?.(RECOVERY_HOST_ID)?.remove();
}

export function suspendCustomStyle(reason = "manual", { doc = typeof document !== "undefined" ? document : null } = {}) {
  safeStyleSuspended = true;
  safeStyleReason = String(reason || "safe-style");
  if (doc?.documentElement) {
    doc.documentElement.dataset.safeStyle = "1";
    clearCustomStyleEl(doc);
  }
  applyEffectiveStyle({ style: null, palette: activeBasePalette, doc, skipHealthCheck: true, preview: true });
  showStyleRecoveryBanner({ reason: safeStyleReason, doc });
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent("ark:style-safe-mode", { detail: { active: true, reason: safeStyleReason } }));
  }
}

export function resumeCustomStyle({ doc = typeof document !== "undefined" ? document : null } = {}) {
  safeStyleSuspended = false;
  safeStyleReason = "";
  lastRollbackMessage = "";
  if (doc?.documentElement) delete doc.documentElement.dataset.safeStyle;
  hideStyleRecoveryBanner(doc);
  applyEffectiveStyle({ style: activeConfig, palette: activeBasePalette, doc });
  if (recoveryCallbacks.onResume) recoveryCallbacks.onResume();
  if (typeof window !== "undefined") {
    window.dispatchEvent(new CustomEvent("ark:style-safe-mode", { detail: { active: false, reason: "" } }));
  }
}

/**
 * Apply Layer 1 (color palette) + Layer 2 (preset/tokens) + Layer 3 (Custom CSS).
 * Returns `{ ok, rolledBack, error, warnings }`.
 */
export function applyEffectiveStyle({
  style = null,
  palette = null,
  preview = false,
  doc = typeof document !== "undefined" ? document : null,
  skipHealthCheck = false,
  onRollback = null,
} = {}) {
  const root = doc?.documentElement;
  if (!root) return { ok: true, rolledBack: false, error: "", warnings: [] };

  const normalized = normalizeStyleConfig(style) || { ...DEFAULT_STYLE_CONFIG };
  if (!preview) {
    activeConfig = normalized;
    activeBasePalette = palette;
  }

  // If safe-style escape hatch is engaged, apply clean ARK Classic without custom CSS.
  if (safeStyleSuspended && !preview) {
    delete root.dataset.stylePreset;
    delete root.dataset.density;
    delete root.dataset.radiusScale;
    delete root.dataset.shadowStyle;
    delete root.dataset.cardMode;
    delete root.dataset.surfaceBlur;
    delete root.dataset.motion;
    delete root.dataset.styleActive;
    delete root.dataset.typeScale;
    for (const prop of LAYER2_PROPS) root.style.removeProperty(prop);
    clearCustomStyleEl(doc);
    setDarkSoftMode("inherit");
    applyProjectPalette(palette?.enabled ? palette : null);
    return { ok: true, rolledBack: false, error: "", warnings: [] };
  }

  const preset = getStylePreset(normalized.preset);
  const resolved = resolveStyleTokens(normalized);
  const isCustomOrPreset = preset.id !== "ark-classic"
    || Object.keys(normalized.tokens || {}).length > 0
    || Boolean(normalized.custom_css);

  // Layer 2: attributes & structural custom properties
  root.dataset.stylePreset = preset.id;
  root.dataset.density = resolved.density || "default";
  root.dataset.radiusScale = resolved.radius_scale || "medium";
  root.dataset.shadowStyle = resolved.shadow_style || "subtle";
  root.dataset.cardMode = resolved.card_bg_mode || "solid";
  root.dataset.surfaceBlur = Number(resolved.surface_blur) > 0 ? "on" : "off";
  root.dataset.motion = Number(resolved.motion_scale) === 0 ? "none" : "on";
  if (isCustomOrPreset) root.dataset.styleActive = "1";
  else delete root.dataset.styleActive;

  root.style.setProperty("--font-sans", resolved.font_sans);
  root.style.setProperty("--font-display", resolved.font_display);
  root.style.setProperty("--font-mono", resolved.font_mono);
  root.style.setProperty("--border-width", `${resolved.border_width}px`);
  root.style.setProperty("--border-width-strong", `${Math.min(3, Number((resolved.border_width + 0.5).toFixed(2)))}px`);
  root.style.setProperty("--motion-scale", String(resolved.motion_scale));
  root.style.setProperty("--surface-blur", `${resolved.surface_blur}px`);
  if (Math.abs(Number(resolved.type_scale) - 1) > 0.001) {
    root.style.setProperty("--type-scale", String(resolved.type_scale));
    root.dataset.typeScale = "custom";
  } else {
    root.style.removeProperty("--type-scale");
    delete root.dataset.typeScale;
  }

  // Layer 1: dark_soft_mode + effective palette (user/project enabled palette wins;
  // otherwise active saved custom style palette or preset palette applies).
  setDarkSoftMode(normalized.dark_soft_mode || "inherit");
  let effectivePalette = palette;
  if (!palette?.enabled) {
    const activeSaved = normalized.active_custom_id
      ? (normalized.saved_styles || []).find((s) => s.id === normalized.active_custom_id)
      : null;
    if (activeSaved?.palette?.light && activeSaved?.palette?.dark) {
      effectivePalette = { enabled: true, light: activeSaved.palette.light, dark: activeSaved.palette.dark };
    } else if (preset.id !== "ark-classic") {
      effectivePalette = { enabled: true, light: preset.palette.light, dark: preset.palette.dark };
    }
  }
  applyProjectPalette(effectivePalette);

  // Layer 3: High-freedom Custom CSS (textContent ONLY, sanitized)
  const cssCheck = validateCustomCss(normalized.custom_css || "");
  if (!cssCheck.ok) {
    clearCustomStyleEl(doc);
    return { ok: false, rolledBack: false, error: cssCheck.error, warnings: cssCheck.warnings };
  }
  if (cssCheck.css) {
    const el = getOrCreateCustomStyleEl(doc);
    el.textContent = cssCheck.css;
  } else {
    clearCustomStyleEl(doc);
  }

  // Escape Hatch #2: 1-frame post-apply DOM visibility health check + auto-rollback
  const verifyHealth = () => {
    const health = checkCriticalUiHealth(doc);
    if (!health.ok) {
      clearCustomStyleEl(doc);
      lastRollbackMessage = health.reason;
      showStyleRecoveryBanner({ reason: health.reason, doc });
      if (typeof onRollback === "function") onRollback(health);
      if (typeof window !== "undefined") {
        window.dispatchEvent(new CustomEvent("ark:style-rollback", { detail: health }));
      }
      return false;
    }
    return true;
  };
  if (cssCheck.css && !skipHealthCheck) {
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => verifyHealth());
    } else {
      verifyHealth();
    }
  }

  if (!preview) {
    writeBootCache(doc, root, preset.id, resolved);
  }
  return { ok: true, rolledBack: false, error: "", warnings: cssCheck.warnings };
}

/**
 * Initialize boot escape hatches (?safe-style=1 / ?safe=1 + Ctrl+Alt+Shift+0 hotkey)
 * and keep boot cache refreshed when theme mode flips.
 */
export function initStyleSystem({
  doc = typeof document !== "undefined" ? document : null,
  win = typeof window !== "undefined" ? window : null,
  search = typeof location !== "undefined" ? location.search : "",
  recovery = null,
} = {}) {
  if (recovery) configureStyleRecovery(recovery);
  if (isSafeStyleUrl(search)) {
    safeStyleSuspended = true;
    safeStyleReason = new URLSearchParams(search || "").get("safe-style") === "1" ? "?safe-style=1" : "?safe=1";
    if (doc?.documentElement) {
      doc.documentElement.dataset.safeStyle = "1";
      clearCustomStyleEl(doc);
    }
    const mountBanner = () => showStyleRecoveryBanner({ reason: safeStyleReason, doc });
    if (doc?.body) mountBanner();
    else doc?.addEventListener?.("DOMContentLoaded", mountBanner, { once: true });
  }
  if (!hotkeyInstalled && win && typeof win.addEventListener === "function") {
    hotkeyInstalled = true;
    win.addEventListener("keydown", (event) => {
      if (event.ctrlKey && event.altKey && event.shiftKey && (event.key === "0" || event.code === "Digit0")) {
        event.preventDefault();
        if (safeStyleSuspended) resumeCustomStyle({ doc });
        else suspendCustomStyle("Ctrl+Alt+Shift+0", { doc });
      }
    });
    win.addEventListener("ark:theme-applied", () => {
      if (!safeStyleSuspended && doc?.documentElement) {
        const resolved = resolveStyleTokens(activeConfig);
        writeBootCache(doc, doc.documentElement, activeConfig.preset || "ark-classic", resolved);
      }
    });
  }
  return { safeStyle: safeStyleSuspended, reason: safeStyleReason };
}

/** Force re-apply appearance after dark/light switch under active style. */
export function refreshActiveStyle({ doc = typeof document !== "undefined" ? document : null } = {}) {
  if (safeStyleSuspended) {
    applyAppearance();
    return;
  }
  applyEffectiveStyle({ style: activeConfig, palette: activeBasePalette, doc, skipHealthCheck: true });
}
