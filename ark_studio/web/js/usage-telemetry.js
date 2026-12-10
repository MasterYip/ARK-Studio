// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Opt-in client-side usage trajectory collector & localStorage store (T-0272).
// Records strictly sanitized navigation & UI interaction metadata locally.
// Never sends data over the network; never reads document content, titles, or form values.
import {
  TELEMETRY_CHANGED,
  TELEMETRY_ENABLED_KEY,
  TELEMETRY_MAX_EVENTS,
  TELEMETRY_STORAGE_KEY,
  MAX_DWELL_MS,
  appendTelemetryEvent,
  detectViewportBucket,
  sanitizeEvent,
  sanitizeRouteId,
} from "./usage-telemetry-model.js";

export { TELEMETRY_CHANGED };

let initialized = false;
let uiModeGetter = () => "full";
let activeVisit = null; // { target, enteredAt, activeSince, dwellMs }
let lastUiModeActionTs = 0;
const HISTORY_PATCHED = Symbol.for("ark.usageTelemetry.historyPatched");

function defaultStorage() {
  try {
    return typeof localStorage !== "undefined" ? localStorage : null;
  } catch {
    return null;
  }
}

function dispatchTelemetryChanged(detail = {}) {
  if (typeof window !== "undefined" && typeof CustomEvent === "function") {
    window.dispatchEvent(new CustomEvent(TELEMETRY_CHANGED, {
      detail: { enabled: isTelemetryEnabled(), ...detail },
    }));
  }
}

export function isTelemetryEnabled(storage = defaultStorage()) {
  try {
    return storage?.getItem?.(TELEMETRY_ENABLED_KEY) === "1";
  } catch {
    return false;
  }
}

export function getTelemetryEvents(storage = defaultStorage()) {
  try {
    const raw = storage?.getItem?.(TELEMETRY_STORAGE_KEY);
    if (!raw) return [];
    const parsed = JSON.parse(raw);
    if (!Array.isArray(parsed)) return [];
    const out = [];
    for (const item of parsed) {
      const clean = sanitizeEvent(item);
      if (clean) out.push(clean);
    }
    return out;
  } catch {
    return [];
  }
}

/**
 * Saves events to localStorage. If quota is exceeded, prunes the oldest 25%
 * iteratively until storage succeeds or the buffer is empty.
 */
export function saveTelemetryEvents(events, storage = defaultStorage()) {
  if (!storage || typeof storage.setItem !== "function") return false;
  let list = Array.isArray(events) ? events.slice() : [];
  if (list.length > TELEMETRY_MAX_EVENTS) {
    list = list.slice(list.length - TELEMETRY_MAX_EVENTS);
  }
  while (true) {
    try {
      storage.setItem(TELEMETRY_STORAGE_KEY, JSON.stringify(list));
      return true;
    } catch {
      if (!list.length) return false;
      const drop = Math.max(1, Math.ceil(list.length * 0.25));
      list = list.slice(drop);
    }
  }
}

export function clearTelemetryEvents(storage = defaultStorage()) {
  try {
    storage?.removeItem?.(TELEMETRY_STORAGE_KEY);
  } catch { /* storage disabled */ }
  activeVisit = null;
  if (initialized && isTelemetryEnabled(storage)) {
    startRouteVisit();
  }
  dispatchTelemetryChanged({ reason: "clear" });
}

function currentViewport() {
  const width = typeof window !== "undefined" ? window.innerWidth : 1280;
  return detectViewportBucket(width);
}

function currentUiMode() {
  try {
    const mode = uiModeGetter?.();
    return mode === "simple" ? "simple" : "full";
  } catch {
    return "full";
  }
}

function pauseActiveVisit(now = Date.now()) {
  if (!activeVisit) return;
  if (activeVisit.activeSince !== null) {
    const delta = Math.max(0, now - activeVisit.activeSince);
    activeVisit.dwellMs = Math.min(MAX_DWELL_MS, activeVisit.dwellMs + delta);
    activeVisit.activeSince = null;
  }
}

function resumeActiveVisit(now = Date.now()) {
  if (!activeVisit) return;
  if (activeVisit.activeSince === null) {
    activeVisit.activeSince = now;
  }
}

/**
 * Flushes accumulated dwell_ms of the currently active route visit into storage
 * without duplicating the visit entry.
 */
export function flushCurrentRouteDwell({ finalize = false, storage = defaultStorage(), now = Date.now() } = {}) {
  if (!activeVisit) return;
  const wasActive = activeVisit.activeSince !== null;
  pauseActiveVisit(now);

  const dwell = Math.min(MAX_DWELL_MS, Math.round(activeVisit.dwellMs));
  if (dwell > 0) {
    const events = getTelemetryEvents(storage);
    for (let i = events.length - 1; i >= 0; i -= 1) {
      const ev = events[i];
      if (ev.kind === "route_view" && ev.ts === activeVisit.enteredAt && ev.target === activeVisit.target) {
        if (ev.dwell_ms !== dwell) {
          events[i] = { ...ev, dwell_ms: dwell };
          saveTelemetryEvents(events, storage);
        }
        break;
      }
    }
  }

  if (finalize) {
    activeVisit = null;
  } else if (wasActive && (typeof document === "undefined" || !document.hidden)) {
    resumeActiveVisit(now);
  }
}

export function syncTelemetryRoute(
  hash = typeof location !== "undefined" ? location.hash : "",
  { storage = defaultStorage(), now = Date.now() } = {},
) {
  if (!isTelemetryEnabled(storage)) return false;
  const routeId = sanitizeRouteId(hash);
  const target = `route:${routeId}`;
  if (activeVisit && activeVisit.target === target) return false;

  if (activeVisit) {
    flushCurrentRouteDwell({ finalize: true, storage, now });
  }

  const hidden = typeof document !== "undefined" && Boolean(document.hidden);
  activeVisit = {
    target,
    enteredAt: now,
    activeSince: hidden ? null : now,
    dwellMs: 0,
  };

  const next = appendTelemetryEvent(getTelemetryEvents(storage), {
    ts: now,
    kind: "route_view",
    target,
    dwell_ms: 0,
    viewport: currentViewport(),
    ui_mode: currentUiMode(),
  }, TELEMETRY_MAX_EVENTS);
  saveTelemetryEvents(next, storage);
  dispatchTelemetryChanged({ reason: "route", target });
  return true;
}

function startRouteVisit(hash = typeof location !== "undefined" ? location.hash : "") {
  syncTelemetryRoute(hash);
}

export function setTelemetryEnabled(enabled, storage = defaultStorage()) {
  const next = Boolean(enabled);
  const prev = isTelemetryEnabled(storage);
  if (!next && prev) {
    flushCurrentRouteDwell({ finalize: true, storage });
  }
  try {
    storage?.setItem?.(TELEMETRY_ENABLED_KEY, next ? "1" : "0");
  } catch { /* storage disabled */ }
  if (next && !prev && initialized) {
    startRouteVisit();
  }
  dispatchTelemetryChanged({ enabled: next, reason: "toggle" });
  return next;
}

export function recordTelemetryAction(target, variant = "", { storage = defaultStorage() } = {}) {
  if (!isTelemetryEnabled(storage)) return false;
  const cleanTarget = typeof target === "string" ? target.trim() : "";
  if (!cleanTarget) return false;
  const raw = {
    ts: Date.now(),
    kind: "ui_action",
    target: cleanTarget,
    dwell_ms: 0,
    viewport: currentViewport(),
    ui_mode: currentUiMode(),
  };
  if (variant && typeof variant === "string") {
    raw.variant = variant;
  }
  const validated = sanitizeEvent(raw);
  if (!validated) return false;
  const next = appendTelemetryEvent(getTelemetryEvents(storage), validated, TELEMETRY_MAX_EVENTS);
  saveTelemetryEvents(next, storage);
  dispatchTelemetryChanged({ reason: "action", target: validated.target });
  return true;
}

function cleanSlug(value) {
  if (typeof value !== "string") return "";
  return value.trim().toLowerCase().replace(/[^a-z0-9:_-]+/g, "_").replace(/^_+|_+$/g, "").slice(0, 48);
}

/**
 * Resolves a clicked DOM element to a semantic telemetry action + optional variant slug.
 * Strictly inspects structural attributes & CSS classes — never reads text or user content.
 */
export function resolveClickTelemetry(element) {
  if (!element || typeof element.closest !== "function") return null;

  // 1. Explicit data-telemetry hook always takes precedence
  const explicit = element.closest("[data-telemetry]");
  if (explicit) {
    const target = String(explicit.dataset?.telemetry || "").trim();
    if (target) {
      return {
        target,
        variant: cleanSlug(explicit.dataset?.telemetryVariant || ""),
      };
    }
  }

  // 2. MyBoard view mode switcher
  const mbView = element.closest(".mb-view-btn, .mb-view-switch [data-view-mode]");
  if (mbView) {
    return {
      target: "action:myboard:view_mode",
      variant: cleanSlug(mbView.dataset?.viewMode || mbView.dataset?.mode || ""),
    };
  }

  // 3. MyBoard project filter controls
  const mbFilter = element.closest(".mb-filter-btn, .mb-proj-filter-btn, .mb-proj-quick-btn, .mb-proj-only");
  if (mbFilter) {
    return { target: "action:myboard:filter_project", variant: "" };
  }

  // 4. NeedsYou & MyBoard card actions (accept / send-back / decide / reply / open)
  const cardAction = element.closest("[data-mb-action], [data-inline-action], [data-action], [data-bulk]");
  if (cardAction) {
    const code = String(
      cardAction.dataset?.mbAction
      || cardAction.dataset?.inlineAction
      || cardAction.dataset?.action
      || cardAction.dataset?.bulk
      || ""
    ).trim().toLowerCase();
    if (code === "accept") return { target: "action:needs:accept", variant: "" };
    if (code === "send-back" || code === "send_back") return { target: "action:needs:send_back", variant: "" };
    if (code === "decide") return { target: "action:needs:decide", variant: "" };
    if (code === "reply" || code === "comment") return { target: "action:needs:reply", variant: "" };
    if (code === "open") return { target: "action:myboard:open_inspector", variant: "" };
  }

  // 5. MyBoard card title -> opens inspector / detail
  if (element.closest(".mb-card-title")) {
    return { target: "action:myboard:open_inspector", variant: "" };
  }

  // 6. NeedsYou bulk accept
  if (element.closest(".needs-bulk, [data-needs-bulk]")) {
    return { target: "action:needs:bulk_accept", variant: "" };
  }

  // 6b. Simple Feed interactive controls (Phase 0 T-0511)
  const sfAction = element.closest("[data-sf-action]");
  if (sfAction) {
    const code = String(sfAction.dataset?.sfAction || "").trim().toLowerCase();
    if (code === "accept") return { target: "action:needs:accept", variant: "simple_feed" };
    if (code === "send-back" || code === "send_back") return { target: "action:needs:send_back", variant: "simple_feed" };
    if (code === "decide") return { target: "action:needs:decide", variant: "simple_feed" };
    if (code === "reply" || code === "comment") return { target: "action:needs:reply", variant: "simple_feed" };
    if (code === "mark-read" || code === "mark_read") return { target: "action:feed:mark_read", variant: "" };
    if (code === "open-comments") return { target: "action:feed:open_comments", variant: "" };
    if (code === "open-attachments") return { target: "action:feed:open_attachments", variant: "" };
    if (code === "toggle-marker") return { target: "action:feed:toggle_bookmark", variant: "" };
    if (code) return { target: "action:feed:action", variant: cleanSlug(code) };
  }

  if (element.closest(".sf-card-title, .sf-wf-title, .sf-hot-title")) {
    return { target: "action:feed:open_detail", variant: "" };
  }

  const sfChannel = element.closest("[data-sf-channel]");
  if (sfChannel) {
    return {
      target: "action:feed:channel",
      variant: cleanSlug(sfChannel.dataset?.sfChannel || ""),
    };
  }

  // Match interactive layout switch buttons only (never the outer .sf-feed-region container).
  const sfLayout = element.closest("button[data-sf-layout], .sf-layout-btn[data-sf-layout]");
  if (sfLayout) {
    return {
      target: "action:feed:layout",
      variant: cleanSlug(sfLayout.dataset?.sfLayout || ""),
    };
  }

  if (element.closest("[data-sf-ai-toggle]")) {
    return { target: "action:feed:ai_search_toggle", variant: "" };
  }

  const sfFilterBtn = element.closest("[data-sf-filter-dd] button, .sf-filter-dd-btn");
  if (sfFilterBtn) {
    const sfFilterWrap = sfFilterBtn.closest("[data-sf-filter-dd]");
    return {
      target: "action:feed:filter",
      variant: cleanSlug(sfFilterWrap?.dataset?.sfFilterDd || sfFilterBtn.dataset?.sfFilterDd || ""),
    };
  }

  // 7. Home monitor widget variant switcher (ignore already-active duplicate clicks)
  const hwVar = element.closest(".hw-mode-btn, .hw-var-btn");
  if (hwVar) {
    if (hwVar.classList?.contains("is-active")) return null;
    return {
      target: "action:widget:switch_variant",
      variant: cleanSlug(hwVar.dataset?.variant || hwVar.dataset?.mode || ""),
    };
  }

  // 8. Home monitor widget curve group switcher (ignore already-active duplicate clicks)
  const hwSub = element.closest(".hw-sub-btn, .hw-cg-btn");
  if (hwSub) {
    if (hwSub.classList?.contains("is-active")) return null;
    return {
      target: "action:widget:curve_group",
      variant: cleanSlug(hwSub.dataset?.curveGroup || hwSub.dataset?.group || ""),
    };
  }

  // 9. Workbench layout pane toggles
  const paneToggle = element.closest(".wb-status-toggle, .layout-toggle");
  if (paneToggle) {
    return {
      target: "action:wb:toggle_pane",
      variant: cleanSlug(paneToggle.dataset?.layout || ""),
    };
  }

  // 10. Workbench activity bar tabs (split footer About / Settings / Account from workspace tabs)
  const wbAct = element.closest(".wb-act");
  if (wbAct) {
    const inFoot = Boolean(wbAct.closest(".wb-activity-foot"))
      || Boolean(wbAct.classList?.contains("wb-foot-btn"))
      || Boolean(wbAct.classList?.contains("about-act-btn"))
      || Boolean(wbAct.classList?.contains("account-btn"))
      || wbAct.dataset?.aboutButton !== undefined;
    if (inFoot) {
      if (wbAct.classList?.contains("about-act-btn") || wbAct.dataset?.aboutButton !== undefined) {
        return { target: "action:nav:about", variant: "" };
      }
      if (wbAct.classList?.contains("account-btn")) {
        return { target: "action:nav:account", variant: "" };
      }
      if (cleanSlug(wbAct.dataset?.workspace || "") === "settings") {
        return { target: "action:nav:settings", variant: "" };
      }
    }
    return {
      target: "action:wb:activity_tab",
      variant: cleanSlug(wbAct.dataset?.workspace || wbAct.dataset?.viewIcon || wbAct.dataset?.view || ""),
    };
  }

  // 11. UI mode switch (Simple vs Full, incl. Settings footer link)
  const uiModeBtn = element.closest(".ui-mode-settings-card, .settings-simple-switch, [data-ui-mode-option], [data-ui-mode-pick]");
  if (uiModeBtn) {
    const modeSlug = cleanSlug(
      uiModeBtn.dataset?.uiModeOption
      || uiModeBtn.dataset?.uiMode
      || (uiModeBtn.classList?.contains("settings-simple-switch") ? "full" : ""),
    );
    return {
      target: "action:ui_mode:switch",
      variant: modeSlug,
    };
  }

  // 12. Command palette trigger
  if (element.closest(".search-btn, [data-open-palette]")) {
    return { target: "action:palette:open", variant: "" };
  }

  // 13. Create new item
  if (element.closest("[data-create-unit], [data-new-unit], .create-btn, .btn-new")) {
    return { target: "action:create:new", variant: "" };
  }

  return null;
}

/**
 * Idempotent singleton startup hook. Wires hashchange, visibilitychange, pagehide,
 * and a single passive delegated document click listener.
 */
export function initUsageTelemetry({ getUiMode } = {}) {
  if (typeof getUiMode === "function") {
    uiModeGetter = getUiMode;
  }
  if (initialized) return;
  initialized = true;

  if (typeof window === "undefined" || typeof document === "undefined") return;

  window.addEventListener("hashchange", () => {
    if (!isTelemetryEnabled()) return;
    startRouteVisit(location.hash);
  });

  window.addEventListener("popstate", () => {
    if (!isTelemetryEnabled()) return;
    startRouteVisit(location.hash);
  });

  // Patch history.pushState / replaceState once so SPA tab switches that update
  // the hash without firing hashchange still settle dwell_ms and log route_view.
  if (typeof history !== "undefined" && !history[HISTORY_PATCHED]) {
    try {
      for (const method of ["pushState", "replaceState"]) {
        const orig = history[method];
        if (typeof orig !== "function") continue;
        history[method] = function patchedHistoryState(...args) {
          const out = orig.apply(this, args);
          try {
            if (isTelemetryEnabled()) startRouteVisit(location.hash);
          } catch { /* never interfere with navigation */ }
          return out;
        };
      }
      history[HISTORY_PATCHED] = true;
    } catch { /* read-only history in restricted environments */ }
  }

  window.addEventListener("ark:ui-mode-changed", (event) => {
    if (!isTelemetryEnabled()) return;
    if (Date.now() - lastUiModeActionTs < 250) return;
    recordTelemetryAction("action:ui_mode:switch", cleanSlug(event?.detail?.mode || ""));
  });

  document.addEventListener("visibilitychange", () => {
    if (!isTelemetryEnabled() || !activeVisit) return;
    if (document.hidden) {
      flushCurrentRouteDwell({ finalize: false });
    } else {
      resumeActiveVisit(Date.now());
    }
  });

  window.addEventListener("pagehide", () => {
    if (!isTelemetryEnabled()) return;
    flushCurrentRouteDwell({ finalize: true });
  });

  document.addEventListener("click", (event) => {
    if (!isTelemetryEnabled()) return;
    const hit = resolveClickTelemetry(event.target);
    if (!hit) return;
    if (hit.target === "action:ui_mode:switch") lastUiModeActionTs = Date.now();
    recordTelemetryAction(hit.target, hit.variant);
  }, { passive: true, capture: true });

  if (isTelemetryEnabled()) {
    startRouteVisit(location.hash);
  }
}
