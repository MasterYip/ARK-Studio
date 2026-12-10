// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Mode-adaptive interactive onboarding guide model.
// - Simple mode (5 steps): Connect agent -> Home feed -> Map -> Sessions -> Connect phone.
// - Full / Advanced mode (6 steps): Capture & connect -> Plan & topics -> Evidence & map ->
//   Execute & resources -> Review & accept -> Connect phone.
// Pure and dependency-free so Node tests can import it directly.

export const SIMPLE_GUIDANCE_STEPS = [
  { id: "connect_agent", workspace: "home", target: ".start-panel, [data-hero-starter-toggle], .ov-top" },
  { id: "simple_feed", workspace: "home", target: ".sf-feed-shell" },
  { id: "simple_map", workspace: "map" },
  { id: "simple_sessions", workspace: "execute" },
  { id: "connect_phone", workspace: "settings", settingsTab: "mobile", target: ".mobile-panel, [data-tunnel-section], .settings-content" },
];

export const FULL_GUIDANCE_STEPS = [
  { id: "capture", workspace: "home", target: ".start-panel, .ov-top" },
  { id: "plan", workspace: "research" },
  { id: "evidence", workspace: "map" },
  { id: "execute", workspace: "execute" },
  { id: "review", workspace: "home", target: ".needs-panel, .sf-feed-shell" },
  { id: "connect_phone", workspace: "settings", settingsTab: "mobile", target: ".mobile-panel, [data-tunnel-section], .settings-content" },
];

// Default export kept for backwards compatibility (Full mode steps).
export const GUIDANCE_STEPS = FULL_GUIDANCE_STEPS;

export function normalizeGuidanceMode(mode) {
  return mode === "simple" ? "simple" : "full";
}

/** Returns the ordered interactive guide steps for the active UI mode ("simple" | "full"). */
export function guidanceStepsForMode(mode = "full") {
  return normalizeGuidanceMode(mode) === "simple" ? SIMPLE_GUIDANCE_STEPS : FULL_GUIDANCE_STEPS;
}

// The tutorial project (ARK Studio Demo).
export const TUTORIAL_PROJECT_ID = "ark-demo";

/**
 * What finishing the last step does: in the tutorial project it opens the
 * tutorial topic graph ("tutorial-topic"); elsewhere the guide just ends ("done").
 */
export function guidanceFinish(project) {
  return project?.id === TUTORIAL_PROJECT_ID ? "tutorial-topic" : "done";
}

const STATUSES = new Set(["new", "paused", "dismissed", "completed"]);

export function guidanceKey(user = "local") {
  return `ark.guidance.v3:${encodeURIComponent(String(user || "local"))}`;
}

export function guidanceState(value, mode = "full") {
  const steps = guidanceStepsForMode(mode);
  if (!value || typeof value !== "object" || !STATUSES.has(value.status)) return { status: "new", step: 0 };
  return {
    status: value.status,
    step: Number.isInteger(value.step)
      ? Math.max(0, Math.min(steps.length - 1, value.step))
      : 0,
  };
}

export function readGuidance(storage, key, mode = "full") {
  try { return guidanceState(JSON.parse(storage.getItem(key)), mode); }
  catch { return guidanceState(null, mode); }
}

// A signed-in account keeps the progress in prefs.guidance ({status, step});
// profile.js adopts it at sign-in (adoptGuidance) and saves every change
// (onGuidanceChange).  This browser's storage stays the cache and the only
// copy without an account.
let syncHook = null;

/** profile.js: `fn(state)` runs after every saved change. */
export function onGuidanceChange(fn) { syncHook = typeof fn === "function" ? fn : null; }

export function saveGuidance(storage, key, state, mode = "full") {
  const value = guidanceState(state, mode);
  try { storage.setItem(key, JSON.stringify(value)); } catch { /* private browsing */ }
  try { syncHook?.(value); } catch { /* saved locally either way */ }
  return value;
}

/** Write the account copy into this browser (no echo back). */
export function adoptGuidance(storage, key, value, mode = "full") {
  const state = guidanceState(value, mode);
  try { storage.setItem(key, JSON.stringify(state)); } catch { /* private browsing */ }
  return state;
}

/** Whether this browser holds progress beyond a fresh start. */
export function hasGuidanceProgress(storage, key) {
  try { return storage.getItem(key) !== null && readGuidance(storage, key).status !== "new"; } catch { return false; }
}

/**
 * Returns true when Phase 1 setup walkthrough or the Full-mode Welcome layer
 * currently owns the screen, so Phase 2 interactive guidance (both the active
 * tour overlay and its corner invitation) must stay suppressed.
 */
export function isPhase2Suppressed({ onboardingLock = false, hasWalkthrough = false, hasWelcome = false } = {}) {
  return Boolean(onboardingLock || hasWalkthrough || hasWelcome);
}
