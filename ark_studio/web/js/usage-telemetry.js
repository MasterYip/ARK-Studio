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
export function flushCurrentRouteDwell({ finalize = false, storage = defaultStorage() } = {}) {
  if (!activeVisit) return;
  const now = Date.now();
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
  } else if (wasActive && typeof document !== "undefined" && !document.hidden) {
    resumeActiveVisit(now);
  }
}

function startRouteVisit(hash = typeof location !== "undefined" ? location.hash : "") {
  if (!isTelemetryEnabled()) return;
  const routeId = sanitizeRouteId(hash);
  const target = `route:${routeId}`;
  if (activeVisit && activeVisit.target === target) return;

  if (activeVisit) {
    flushCurrentRouteDwell({ finalize: true });
  }

  const now = Date.now();
  const hidden = typeof document !== "undefined" && Boolean(document.hidden);
  activeVisit = {
    target,
    enteredAt: now,
    activeSince: hidden ? null : now,
    dwellMs: 0,
  };

  const next = appendTelemetryEvent(getTelemetryEvents(), {
    ts: now,
    kind: "route_view",
    target,
    dwell_ms: 0,
    viewport: currentViewport(),
    ui_mode: currentUiMode(),
  }, TELEMETRY_MAX_EVENTS);
  saveTelemetryEvents(next);
  dispatchTelemetryChanged({ reason: "route", target });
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

  // 7. Home monitor widget variant switcher
  const hwVar = element.closest(".hw-mode-btn, .hw-var-btn");
  if (hwVar) {
    return {
      target: "action:widget:switch_variant",
      variant: cleanSlug(hwVar.dataset?.variant || hwVar.dataset?.mode || ""),
    };
  }

  // 8. Home monitor widget curve group switcher
  const hwSub = element.closest(".hw-sub-btn, .hw-cg-btn");
  if (hwSub) {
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

  // 10. Workbench activity bar tabs
  const wbAct = element.closest(".wb-act");
  if (wbAct) {
    return {
      target: "action:wb:activity_tab",
      variant: cleanSlug(wbAct.dataset?.workspace || wbAct.dataset?.viewIcon || wbAct.dataset?.view || ""),
    };
  }

  // 11. UI mode switch (Simple vs Full)
  const uiModeBtn = element.closest(".ui-mode-settings-card, [data-ui-mode-option], [data-ui-mode-pick]");
  if (uiModeBtn) {
    return {
      target: "action:ui_mode:switch",
      variant: cleanSlug(uiModeBtn.dataset?.uiModeOption || uiModeBtn.dataset?.uiMode || ""),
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
    recordTelemetryAction(hit.target, hit.variant);
  }, { passive: true, capture: true });

  if (isTelemetryEnabled()) {
    startRouteVisit(location.hash);
  }
}
