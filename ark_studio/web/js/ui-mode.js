// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure UI density mode (Simple vs Full/Advanced) and 3-step copy-prompt ->
// approve onboarding loop state (T-0271).  Pure logic so tests run in Node.
import { isHostOnlyUserDraft } from "./setup-review-model.js";

export const UI_MODES = ["simple", "full"];
export const DEFAULT_UI_MODE = "simple";
export const UI_MODE_CHANGED = "ark:ui-mode-changed";

const SIMPLE_WORKSPACES = new Set(["home", "map", "execute"]);

export function uiModeKey(user = "local") {
  return `ark.uiMode.v1:${encodeURIComponent(String(user || "local"))}`;
}

export function normalizeUiMode(mode) {
  return UI_MODES.includes(mode) ? mode : DEFAULT_UI_MODE;
}

export function getUiMode(user = "local", storage = typeof localStorage !== "undefined" ? localStorage : null) {
  try {
    return normalizeUiMode(storage?.getItem?.(uiModeKey(user)));
  } catch {
    return DEFAULT_UI_MODE;
  }
}

export function hasChosenUiMode(user = "local", storage = typeof localStorage !== "undefined" ? localStorage : null) {
  try {
    return UI_MODES.includes(storage?.getItem?.(uiModeKey(user)));
  } catch {
    return false;
  }
}

export function isSimpleMode(user = "local", storage = typeof localStorage !== "undefined" ? localStorage : null) {
  return getUiMode(user, storage) === "simple";
}

export function applyUiModeAttr(mode) {
  if (typeof document !== "undefined" && document.documentElement) {
    document.documentElement.dataset.uiMode = normalizeUiMode(mode);
  }
}

export function setUiMode(mode, user = "local", storage = typeof localStorage !== "undefined" ? localStorage : null) {
  const next = normalizeUiMode(mode);
  try {
    storage?.setItem?.(uiModeKey(user), next);
  } catch { /* storage unavailable */ }
  applyUiModeAttr(next);
  if (typeof window !== "undefined" && typeof CustomEvent === "function") {
    window.dispatchEvent(new CustomEvent(UI_MODE_CHANGED, { detail: { mode: next, user } }));
  }
  return next;
}

/** Filters top-level workspaces for the active UI mode (Simple keeps Home + Map + Sessions). */
export function visibleWorkspaces(workspaces = [], mode = "full") {
  const list = Array.isArray(workspaces) ? workspaces : [];
  if (normalizeUiMode(mode) !== "simple") return list;
  return list.filter((entry) => SIMPLE_WORKSPACES.has(Array.isArray(entry) ? entry[0] : entry?.id));
}

/** Label key for a top-level workspace tab (in Simple mode, Execute is shown as Sessions). */
export function workspaceLabelKey(id, mode = "full", fallbackKey = "") {
  if (normalizeUiMode(mode) === "simple" && id === "execute") return "nav.sessions";
  return fallbackKey;
}

/**
 * Desktop top-bar tabs: Simple Mode places Resources right after Sessions
 * while keeping visibleWorkspaces() strictly equal to real workspace IDs.
 */
export function desktopTopTabs(workspaces = [], mode = "full") {
  const list = visibleWorkspaces(workspaces, mode);
  if (normalizeUiMode(mode) !== "simple") return list;
  const out = [];
  for (const entry of list) {
    out.push(entry);
    const id = Array.isArray(entry) ? entry[0] : entry?.id;
    if (id === "execute") out.push(["resources", "resources.tab", "cpu"]);
  }
  return out;
}

/** Active-state check for desktop top-bar tabs (keeps Sessions & Resources mutually exclusive). */
export function isTopTabActive(tabId, activeWorkspace, taskView = "", mode = "full") {
  if (normalizeUiMode(mode) === "simple") {
    if (tabId === "resources") return activeWorkspace === "execute" && taskView === "resources";
    if (tabId === "execute") return activeWorkspace === "execute" && taskView !== "resources";
  }
  return tabId === activeWorkspace;
}

/**
 * Computes the universal 3-step zero-friction onboarding loop shared by both
 * Simple Mode and Full/Advanced Mode:
 *   1. copy    — Copy the "Set up this project" prompt into your AI tool
 *   2. approve — Approve the agent's proposed environment / import draft in ARK
 *   3. start   — Review results, decide, or ask the assistant in place
 */
export function onboardingLoopState({
  copied = false,
  setupState = null,
  needsConfirm = false,
  agentConnected = false,
  hasActivity = false,
} = {}) {
  const projState = setupState?.layers?.project?.state || setupState?.state || "unset";
  const mineState = setupState?.layers?.user?.state || "unset";
  const pending = new Set(["draft", "proposed", "stale"]);
  const setupProposed = Boolean(
    needsConfirm
    || (pending.has(projState) && setupState?.layers?.project?.valid !== false)
    || (pending.has(mineState) && setupState?.layers?.user?.valid !== false && !isHostOnlyUserDraft(setupState))
  );
  const setupConfirmed = projState === "confirmed" || projState === "verified";
  const step1Done = Boolean(copied || setupProposed || setupConfirmed || agentConnected);
  const step2Done = Boolean(setupConfirmed);
  const step3Done = Boolean(setupConfirmed && (agentConnected || hasActivity));

  const steps = [
    { id: "copy", done: step1Done, active: !step1Done },
    { id: "approve", done: step2Done, active: step1Done && !step2Done, waiting: setupProposed },
    { id: "start", done: step3Done, active: step2Done && !step3Done },
  ];
  const completed = steps.filter((s) => s.done).length;
  return {
    steps,
    completed,
    total: steps.length,
    allDone: completed === steps.length,
    waitingApproval: setupProposed,
    nextStep: steps.find((s) => !s.done)?.id || "done",
  };
}
