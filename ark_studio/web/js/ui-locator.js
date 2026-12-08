// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Direct UI locator, spotlight highlight & Assistant action chips (T-0336).
// Kept free of heavy UI imports so assistant-response, chat and session-dock
// can import it without cycles.
import { h } from "./dom-core.js";
import { t, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { isSimpleMode, setUiMode } from "./ui-mode.js";

const VALID_TARGET_ID = /^[a-z0-9]+(?:\.[a-z0-9_]+)+$/;
const SAFE_SELECTORS = [
  /^\[data-ui-target="[a-z0-9_.-]+"\]$/,
  /^\[data-settings-section="[a-zA-Z0-9_.-]+"\]$/,
  /^\[data-settings-pane="[a-zA-Z0-9_.-]+"\]$/,
  /^\[data-workspace="[a-z0-9_-]+"\]$/,
  /^\[data-workspace-view="[a-z0-9_-]+"\]$/,
  /^#[a-zA-Z][a-zA-Z0-9_-]*$/,
  /^\.[a-zA-Z][a-zA-Z0-9_-]*$/,
];

let activeSpotlightEl = null;
let activeSpotlightTimer = 0;
let locateSeq = 0;
let cancelActiveWait = null;

export function isSafeSelector(selector) {
  if (selector == null || selector === "") return true;
  if (typeof selector !== "string") return false;
  return SAFE_SELECTORS.some((re) => re.test(selector));
}

export function isValidUiAction(action) {
  if (!action || typeof action !== "object") return false;
  if (typeof action.target_id !== "string" || !VALID_TARGET_ID.test(action.target_id)) return false;
  const kind = action.kind;
  if (kind !== "workspace" && kind !== "tab" && kind !== "settings") return false;
  if (kind === "settings" && !action.settings_tab) return false;
  if (kind === "workspace" && !action.workspace) return false;
  if (kind === "tab" && !action.tab) return false;
  if (!isSafeSelector(action.selector)) return false;
  return true;
}

export function resolveActionLabel(action, lang = getLang()) {
  if (!action || typeof action !== "object") return "";
  const zh = String(lang || "").toLowerCase().startsWith("zh");
  return zh
    ? (action.label_zh || action.label_en || action.target_id || "")
    : (action.label_en || action.label_zh || action.target_id || "");
}

export function resolveActionBreadcrumb(action, lang = getLang()) {
  if (!action || typeof action !== "object") return "";
  const zh = String(lang || "").toLowerCase().startsWith("zh");
  return zh
    ? (action.breadcrumb_zh || action.label_zh || action.breadcrumb_en || action.label_en || action.target_id || "")
    : (action.breadcrumb_en || action.label_en || action.breadcrumb_zh || action.label_zh || action.target_id || "");
}

export function clearUiSpotlight() {
  if (activeSpotlightTimer) {
    clearTimeout(activeSpotlightTimer);
    activeSpotlightTimer = 0;
  }
  if (activeSpotlightEl) {
    activeSpotlightEl.classList?.remove("ark-ui-spotlight");
    activeSpotlightEl = null;
  }
}

export function highlightUiElement(el, { durationMs = 2500 } = {}) {
  clearUiSpotlight();
  if (!el) return false;
  try {
    el.scrollIntoView?.({ behavior: "smooth", block: "center" });
  } catch { /* ignore scroll errors in non-browser envs */ }
  el.classList?.remove("ark-ui-spotlight");
  // Force reflow when available so consecutive clicks replay the pulse animation.
  try { void el.offsetWidth; } catch { /* ignore */ }
  el.classList?.add("ark-ui-spotlight");
  activeSpotlightEl = el;
  const ms = Math.max(0, Number(durationMs) || 0);
  if (ms > 0) {
    activeSpotlightTimer = setTimeout(() => {
      if (activeSpotlightEl === el) {
        el.classList?.remove("ark-ui-spotlight");
        activeSpotlightEl = null;
      }
      activeSpotlightTimer = 0;
    }, ms);
  }
  return true;
}

const HIDDEN_ANCESTOR_SELECTOR = ".hidden, .view-hidden, .search-hidden, [hidden]";

function isHiddenNode(el) {
  if (!el) return true;
  if (el.hidden === true) return true;
  if (el.closest?.(HIDDEN_ANCESTOR_SELECTOR)) return true;
  let cur = el.parentElement;
  while (cur) {
    if (cur.hidden === true) return true;
    cur = cur.parentElement;
  }
  return false;
}

function findVisibleMatch(root, selector) {
  if (!root) return null;
  if (typeof root.querySelectorAll === "function") {
    const list = root.querySelectorAll(selector);
    for (const el of list) {
      if (!isHiddenNode(el)) return el;
    }
    return null;
  }
  const single = root.querySelector?.(selector) || null;
  if (!single || isHiddenNode(single)) return null;
  return single;
}

export function waitForSelector(selector, {
  timeoutMs = 1500,
  root = typeof document !== "undefined" ? document : null,
  onRegisterCancel = null,
} = {}) {
  if (!selector || !isSafeSelector(selector) || !root) return Promise.resolve(null);
  const immediate = findVisibleMatch(root, selector);
  if (immediate) return Promise.resolve(immediate);
  const ms = Math.max(0, Number(timeoutMs) || 0);
  if (ms === 0 || typeof MutationObserver !== "function") return Promise.resolve(null);
  const target = root === document ? (document.body || document.documentElement) : root;
  if (!target) return Promise.resolve(null);
  return new Promise((resolve) => {
    let done = false;
    let timer = 0;
    let observer = null;
    const finish = (el) => {
      if (done) return;
      done = true;
      if (timer) clearTimeout(timer);
      observer?.disconnect();
      resolve(el || null);
    };
    if (typeof onRegisterCancel === "function") {
      onRegisterCancel(() => finish(null));
    }
    observer = new MutationObserver(() => {
      const hit = findVisibleMatch(root, selector);
      if (hit) finish(hit);
    });
    try {
      observer.observe(target, {
        childList: true,
        subtree: true,
        attributes: true,
        attributeFilter: ["class", "hidden"],
      });
    } catch {
      finish(null);
      return;
    }
    timer = setTimeout(() => finish(findVisibleMatch(root, selector)), ms);
  });
}

export function isSessionAdmin(ctx) {
  if (typeof ctx?.isAdmin === "function") return Boolean(ctx.isAdmin());
  const session = ctx?.S?.session;
  if (!session) return true;
  if (session.local) return true;
  return Boolean(session.is_admin || session.role === "owner" || session.role === "admin");
}

async function notifyUser(ctx, message, kind = "info") {
  if (typeof ctx?.toast === "function") {
    ctx.toast(message, kind);
    return;
  }
  try {
    const mod = await import("./components.js");
    mod.toast?.(message, kind);
  } catch { /* non-browser test environment */ }
}

async function askConfirm(ctx, opts, message, dialogOptions) {
  if (typeof opts?.confirm === "function") return Boolean(await opts.confirm(message, dialogOptions));
  if (typeof ctx?.confirmDialog === "function") return Boolean(await ctx.confirmDialog(message, dialogOptions));
  try {
    const mod = await import("./components.js");
    if (typeof mod.confirmDialog === "function") return Boolean(await mod.confirmDialog(message, dialogOptions));
  } catch { /* fallback below */ }
  return false;
}

export async function locateUiTarget(ctx, action, opts = {}) {
  if (!isValidUiAction(action)) return { ok: false, reason: "invalid" };
  if (cancelActiveWait) {
    const cancel = cancelActiveWait;
    cancelActiveWait = null;
    cancel();
  }
  const seq = ++locateSeq;
  const lang = opts.lang || getLang();
  const label = resolveActionBreadcrumb(action, lang);

  if (action.requires_admin && !isSessionAdmin(ctx)) {
    await notifyUser(ctx, t("ui_locator.need_admin"), "err");
    return { ok: false, reason: "admin_required" };
  }

  const user = ctx?.S?.session?.user || "local";
  if (action.full_mode_only && isSimpleMode(user, opts.storage)) {
    const ok = await askConfirm(
      ctx,
      opts,
      t("ui_locator.simple_mode_confirm", { target: label }),
      {
        title: t("ui_locator.simple_mode_title"),
        confirmLabel: t("ui_locator.simple_mode_switch"),
      },
    );
    if (seq !== locateSeq) return { ok: false, reason: "superseded" };
    if (!ok) return { ok: false, reason: "cancelled_simple_mode" };
    setUiMode("full", user, opts.storage);
  }

  if (typeof opts.onBeforeNavigate === "function") {
    opts.onBeforeNavigate(action);
  }

  if (action.kind === "settings" || action.settings_tab) {
    ctx?.openSettingsAt?.(action.settings_tab);
  } else if (action.workspace) {
    ctx?.navigateWorkspace?.(action.workspace, action.detail || null);
  } else if (action.tab) {
    ctx?.navigate?.(action.tab, action.detail || null);
  }

  if (action.selector) {
    let myCancel = null;
    const el = await waitForSelector(action.selector, {
      timeoutMs: opts.timeoutMs ?? 1500,
      root: opts.root,
      onRegisterCancel: (fn) => {
        myCancel = fn;
        cancelActiveWait = fn;
      },
    });
    if (myCancel && cancelActiveWait === myCancel) {
      cancelActiveWait = null;
    }
    if (seq !== locateSeq) return { ok: false, reason: "superseded" };
    if (el) {
      highlightUiElement(el, { durationMs: opts.durationMs ?? 2500 });
      return { ok: true, highlighted: true, element: el };
    }
    if (!opts.silent) {
      await notifyUser(ctx, t("ui_locator.not_found"), "info");
    }
    return { ok: true, highlighted: false };
  }
  return { ok: true, highlighted: false };
}

export function renderUiActionChips(actions, ctx, opts = {}) {
  if (!Array.isArray(actions) || !actions.length) return null;
  const lang = opts.lang || getLang();
  const seen = new Set();
  const valid = [];
  for (const action of actions) {
    if (!isValidUiAction(action)) continue;
    if (seen.has(action.target_id)) continue;
    seen.add(action.target_id);
    valid.push(action);
  }
  if (!valid.length) return null;
  const onClick = typeof opts.onLocate === "function"
    ? (action) => opts.onLocate(action)
    : (action) => locateUiTarget(ctx, action);

  return h(
    "div",
    { class: "chat-ui-actions", role: "group", "aria-label": t("ui_locator.group_label") },
    ...valid.map((action) => {
      const crumb = resolveActionBreadcrumb(action, lang);
      const tip = action.reason || t("ui_locator.locate", { target: crumb });
      return h(
        "button",
        {
          class: "chat-ui-action-btn",
          type: "button",
          title: tip,
          "data-locate-target": action.target_id,
          onclick: () => { onClick(action); },
        },
        icon("target", "sm"),
        h("span", { class: "chat-ui-action-label" }, crumb),
        action.full_mode_only
          ? h("span", { class: "chat-ui-action-badge" }, t("ui_locator.badge_full_mode"))
          : null,
        action.requires_admin
          ? h("span", { class: "chat-ui-action-badge is-admin" }, t("ui_locator.badge_admin"))
          : null,
        icon("arrowUpRight", "sm"),
      );
    }),
  );
}
