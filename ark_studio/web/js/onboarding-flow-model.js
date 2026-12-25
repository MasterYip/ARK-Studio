// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure state machine for the unified two-phase onboarding system (T-0427).
// Phase 1 (Setup Walkthrough, zero forks, Simple Mode default):
//   Step 0: language       (Choose Chinese / English — only when not yet chosen)
//   Step 1: ark_config     (Configure ARK machine/environment — auto-skipped for non-admin remote members)
//   Step 2: create_project (Create your project — or enter an existing personal project)
//   Step 3: setup_project  (Set up this project — new or existing third-party repo — + one-click approve)
//   Step 4: start_team     (Start your research team -> unlocks Simple Home & auto-starts Phase 2 Tour)
// Pure and DOM-free so Node tests cover every transition.
import { contentNodes } from "./home-model.js";
import { offerArkConfig } from "./setup-health-model.js";
import { isHostOnlyUserDraft } from "./setup-review-model.js";

export const ONBOARDING_STORAGE_PREFIX = "ark.unifiedOnboarding.v1:";
export const ACCOUNT_INSTANCE_PREFIX = "ark.account.instance.v1:";
export const PHASE1_STEPS = ["ark_config", "create_project", "setup_project", "start_team"];
export const ALL_PHASE1_STEPS = ["language", ...PHASE1_STEPS];
export const NEW_ACCOUNT_WINDOW_DAYS = 7;
export const NEW_ACCOUNT_WINDOW_MS = NEW_ACCOUNT_WINDOW_DAYS * 24 * 60 * 60 * 1000;

export const DEMO_PREVIEW_ALLOWED_WORKSPACES = Object.freeze(["home", "map", "execute"]);
export const DEMO_PREVIEW_ALLOWED_TABS = Object.freeze(["overview", "home", "map", "tasks", "sessions"]);
export const DEMO_PREVIEW_ALLOWED_ACTIONS = Object.freeze([
  "read",
  "open_unit",
  "filter_rail",
  "session_sidebar",
  "tutorial_chapter",
  "return_onboarding",
]);

const DEMO_PREVIEW_ALLOWED_WORKSPACES_SET = new Set(DEMO_PREVIEW_ALLOWED_WORKSPACES);
const DEMO_PREVIEW_ALLOWED_TABS_SET = new Set(DEMO_PREVIEW_ALLOWED_TABS);
const DEMO_PREVIEW_ALLOWED_ACTIONS_SET = new Set(DEMO_PREVIEW_ALLOWED_ACTIONS);

/** Whether the computed onboarding flow is currently in read-only Demo preview mode. */
export function isOnboardingDemoPreview(flow) {
  return Boolean(flow?.demoPreview);
}

/**
 * Pure allowlist guard for routes and actions during Phase 1 Demo preview.
 * Every provided dimension (`workspace`, `tab`, `action`) must be explicitly allowed.
 */
export function isAllowedInDemoPreview({ workspace, tab, action } = {}) {
  if (action !== undefined && action !== null && action !== "") {
    if (!DEMO_PREVIEW_ALLOWED_ACTIONS_SET.has(String(action))) return false;
  }
  if (workspace !== undefined && workspace !== null && workspace !== "") {
    if (!DEMO_PREVIEW_ALLOWED_WORKSPACES_SET.has(String(workspace))) return false;
  }
  if (tab !== undefined && tab !== null && tab !== "") {
    if (!DEMO_PREVIEW_ALLOWED_TABS_SET.has(String(tab))) return false;
  }
  return true;
}

/**
 * Storage patch to enter read-only Demo preview from an unfinished walkthrough step.
 * Intentionally does NOT set `completedAt` so onboarding remains incomplete.
 */
export function enterDemoPreviewPatch(currentStep = null, { now = new Date(), accountId = null } = {}) {
  const ts = now instanceof Date ? now.toISOString() : new Date(now).toISOString();
  return {
    demoPreview: true,
    demoPreviewSince: ts,
    demoReturnStep: currentStep || null,
    accountId: accountId || null,
    forceShow: false,
  };
}

/**
 * Storage patch to leave Demo preview and restore the Phase 1 walkthrough lock.
 */
export function exitDemoPreviewPatch(_record = null) {
  return {
    demoPreview: false,
    demoPreviewSince: null,
    forceShow: true,
  };
}

let syncHook = null;

/** profile.js: `fn(value)` runs when Phase 1 completion is saved so it follows the account. */
export function onOnboardingChange(fn) {
  syncHook = typeof fn === "function" ? fn : null;
}

export function onboardingKey(user = "local") {
  return `${ONBOARDING_STORAGE_PREFIX}${encodeURIComponent(String(user || "local"))}`;
}

export function accountInstanceKey(user = "local") {
  return `${ACCOUNT_INSTANCE_PREFIX}${encodeURIComponent(String(user || "local"))}`;
}

function readJsonStorage(storage, key) {
  try {
    const raw = storage?.getItem?.(key);
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

/**
 * Clears transient demoPreview flags on sign-out so re-entering an unfinished
 * onboarding session always returns cleanly to the forced walkthrough.
 */
export function clearDemoPreviewOnSignOut(storage, user = "local") {
  if (!storage) return false;
  const rec = readOnboardingRecord(storage, user);
  if (!rec.demoPreview) return false;
  try {
    storage.setItem?.(onboardingKey(user), JSON.stringify({
      ...rec,
      demoPreview: false,
      demoPreviewSince: null,
    }));
    return true;
  } catch {
    return false;
  }
}

/**
 * Detects stale browser-local onboarding / guidance / ui-mode state left over
 * from an earlier server instance or deleted account on the same origin (e.g.
 * a freshly reinstalled desktop app or reset test server).  When a brand-new
 * server account signs in with no completed server onboarding, resets stale
 * local flags so forced Phase 1 onboarding always runs instead of dropping
 * directly into Demo / Full mode.  Existing servers and same-instance reloads
 * are left untouched.
 */
export function reconcileFreshAccountStorage(storage, {
  user = "local",
  profile = null,
  cacheId = "",
  projects = [],
  now = Date.now(),
} = {}) {
  if (!storage || !profile || !profile.created_at) return { reset: false, reason: "no_server_account" };
  const resolvedUser = String(user || profile.username || "local");
  const instKey = accountInstanceKey(resolvedUser);
  const prevInstance = readJsonStorage(storage, instKey);
  const prevCache = readJsonStorage(storage, "ark.cache.identity");
  const currentId = String(profile.id || "").trim();
  const currentCacheId = String(cacheId || "").trim();
  const prevCacheId = String(prevInstance?.cache_id || prevCache?.id || "").trim();
  const fresh = isNewAccount({ profile, now });
  const personalProjects = (Array.isArray(projects) ? projects : []).filter((p) => p && !p.demo && !p.archived);
  const serverHasOnboarding = Boolean(profile.prefs?.onboarding?.completed_at);
  const serverHasGuidance = Boolean(profile.prefs?.guidance?.status && profile.prefs.guidance.status !== "new");

  const accountIdChanged = Boolean(prevInstance?.id && currentId && prevInstance.id !== currentId);
  const cacheIdChanged = Boolean(prevCacheId && currentCacheId && prevCacheId !== currentCacheId);
  const untrackedFreshInstall = Boolean(
    !prevInstance?.id && fresh && !serverHasOnboarding && !serverHasGuidance && personalProjects.length === 0,
  );
  const shouldReset = fresh && !serverHasOnboarding && (accountIdChanged || cacheIdChanged || untrackedFreshInstall);

  if (shouldReset) {
    const encodedUser = encodeURIComponent(resolvedUser);
    const keysToReset = [onboardingKey(resolvedUser), `ark.guidance.v3:${encodedUser}`, `ark.uiMode.v1:${encodedUser}`];
    if (!profile.prefs?.workbench?.layout) {
      keysToReset.push("ark.workbench.v1", "ark.workbench.presets.v1", "ark.workbench.layoutAt", "ark.workbench.owner", "ark.filtersVisible", "ark.inspectorPane", "ark.sessionDock");
    }
    for (const k of keysToReset) {
      try { storage.removeItem?.(k); } catch { /* ignore */ }
    }
  }
  try {
    storage.setItem?.(instKey, JSON.stringify({
      id: currentId,
      cache_id: currentCacheId,
      created_at: profile.created_at,
    }));
  } catch { /* storage unavailable */ }

  if (!shouldReset) return { reset: false, reason: "same_instance" };
  return {
    reset: true,
    reason: accountIdChanged ? "account_id_changed" : cacheIdChanged ? "cache_id_changed" : "fresh_install",
  };
}

export function readOnboardingRecord(storage, user = "local") {
  try {
    const raw = storage?.getItem?.(onboardingKey(user));
    if (!raw) return {};
    const parsed = JSON.parse(raw);
    return parsed && typeof parsed === "object" && !Array.isArray(parsed) ? parsed : {};
  } catch {
    return {};
  }
}

export function saveOnboardingRecord(storage, user = "local", patch = {}) {
  const next = { ...readOnboardingRecord(storage, user), ...(patch || {}) };
  try {
    storage?.setItem?.(onboardingKey(user), JSON.stringify(next));
  } catch { /* storage unavailable */ }
  if (patch && Object.hasOwn(patch, "completedAt") && typeof next.completedAt === "string" && next.completedAt) {
    try { syncHook?.({ completed_at: next.completedAt }); } catch { /* saved locally either way */ }
  }
  return next;
}

/** Write the account's saved onboarding completion into this browser without echoing back. */
export function adoptOnboardingRecord(storage, user = "local", value = null) {
  const completedAt = typeof value?.completed_at === "string" && value.completed_at.trim()
    ? value.completed_at.trim()
    : null;
  if (!completedAt) return readOnboardingRecord(storage, user);
  const next = { ...readOnboardingRecord(storage, user), completedAt };
  try {
    storage?.setItem?.(onboardingKey(user), JSON.stringify(next));
  } catch { /* storage unavailable */ }
  return next;
}

/** Adopt account prefs.onboarding or return an upload patch when only this browser has it. */
export function syncOnboardingPrefs(prefs, storage, user = "local") {
  if (prefs && Object.hasOwn(prefs, "onboarding")) {
    adoptOnboardingRecord(storage, user, prefs.onboarding);
    return null;
  }
  const local = readOnboardingRecord(storage, user);
  return typeof local?.completedAt === "string" && local.completedAt
    ? { onboarding: { completed_at: local.completedAt } }
    : null;
}

export function clearOnboardingRecord(storage, user = "local") {
  try {
    storage?.removeItem?.(onboardingKey(user));
  } catch { /* storage unavailable */ }
  return {};
}

/**
 * Whether a server account is within the new-user onboarding window (7 days since creation).
 * Accounts without `created_at` (e.g. local single-user mode) return false.
 */
export function isNewAccount({ profile = null, now = Date.now(), windowMs = NEW_ACCOUNT_WINDOW_MS } = {}) {
  const createdAt = profile?.created_at;
  if (!createdAt) return false;
  const ts = Date.parse(createdAt);
  if (!Number.isFinite(ts)) return false;
  const age = now - ts;
  return age >= -60_000 && age <= windowMs;
}

export function isProjectSetupConfirmed(setupState) {
  const projState = setupState?.layers?.project?.state || setupState?.state || "unset";
  return projState === "confirmed" || projState === "verified";
}

export function isProjectSetupWaitingApproval(setupState, needsConfirmFlag = false) {
  if (needsConfirmFlag) return true;
  const projState = setupState?.layers?.project?.state || setupState?.state || "unset";
  const mineState = setupState?.layers?.user?.state || "unset";
  const pending = new Set(["draft", "proposed", "stale"]);
  return Boolean(
    (pending.has(projState) && setupState?.layers?.project?.valid !== false)
    || (pending.has(mineState) && setupState?.layers?.user?.valid !== false && !isHostOnlyUserDraft(setupState)),
  );
}

/**
 * Whether GET /api/setup/status reports an unconfigured Assistant API key.
 * Keeps Step 1 (Configure ARK) visible for server operators / fresh installs
 * until either the global assistant API key is configured or the user skips Step 1.
 */
export function needsOnboardingAssistantKey(arkStatus) {
  if (!arkStatus || !Array.isArray(arkStatus.checks)) return false;
  const row = arkStatus.checks.find((c) => c && c.id === "assistant_key");
  return Boolean(row && row.ok !== true);
}

/**
 * Existing mature personal projects bypass the Phase 1 lock so returning users
 * with active work are never forced back into first-run onboarding.
 */
export function isMatureWorkspace({ project = null, stats = null, setupState = null, agentConnected = false } = {}) {
  if (!project || project.demo) return false;
  const nodes = contentNodes(stats);
  if (nodes >= 5) return true;
  if (agentConnected && nodes >= 1) return true;
  if (isProjectSetupConfirmed(setupState) && (agentConnected || nodes >= 2)) return true;
  return false;
}

/**
 * Computes the unified Phase 1 onboarding flow state.
 *
 * Returns:
 *   locked        whether Simple Home should lock to the single-path Walkthrough
 *   step          "language" | "ark_config" | "create_project" | "setup_project" | "start_team" | "done"
 *   stepIndex     0..3 for the 4 main setup steps (-1 on Step 0 language, 4 when done)
 *   steps         progress descriptor array for the 4 main setup steps
 *   arkReady      whether Step 1 (Configure ARK) is satisfied
 *   projectReady  whether Step 2 (Create project) is satisfied
 *   setupReady    whether Step 3 (Setup project) is confirmed
 *   waitingApproval whether Step 3 has a pending proposal ready for one-click confirm
 *   arkLoading    whether Step 1 is waiting for GET /api/setup/status to resolve
 *   tourPending   whether Phase 2 Interactive Tour should auto-start immediately after unlocking
 *   personalProjects non-demo projects already owned/visible to this user
 */
export function computeOnboardingFlow({
  uiMode = "simple",
  langChosen = true,
  arkStatus = undefined,
  project = null,
  projects = [],
  stats = null,
  setupState = null,
  needsSetupConfirm = false,
  agentConnected = false,
  record = null,
  profile = null,
  guidanceStatus = null,
  now = Date.now(),
  viewStep = null,
} = {}) {
  const rec = record && typeof record === "object" ? record : {};
  const personalProjects = (Array.isArray(projects) ? projects : []).filter((p) => p && !p.demo && !p.archived);
  const setupConfirmed = isProjectSetupConfirmed(setupState);
  const waitingApproval = !setupConfirmed && isProjectSetupWaitingApproval(setupState, needsSetupConfirm);
  const arkLoading = arkStatus === undefined && !rec.skippedArkAt;
  const assistantNeedsKey = arkStatus !== undefined && needsOnboardingAssistantKey(arkStatus);
  const arkNeedsConfig = arkStatus !== undefined
    && (offerArkConfig(arkStatus) || assistantNeedsKey)
    && !rec.skippedArkAt;
  const arkReady = !arkLoading && !arkNeedsConfig;
  const mature = isMatureWorkspace({ project, stats, setupState, agentConnected });
  const forced = Boolean(rec.forceShow);

  // Account-aware trigger gating (T-0567 / D-0359 / D-0360):
  // - Signed-in accounts registered within 7 days with untouched guidance ("new")
  //   and no completed onboarding always start from Phase 1 (even if invited into
  //   an existing mature project), so every new user creates their own project in
  //   clean Simple Mode.
  // - Legacy accounts (> 7 days old) or accounts that already completed/dismissed
  //   guidance or Phase 1 are never pulled back into onboarding automatically.
  // - Local single-user mode (no profile.created_at) keeps the mature-workspace bypass.
  const hasServerAccount = Boolean(profile && profile.created_at);
  const freshAccount = hasServerAccount && isNewAccount({ profile, now });
  const legacyAccount = hasServerAccount && !freshAccount;

  // Guard against stale browser localStorage records left over from an earlier
  // account or server instance on the same origin when this is a fresh account
  // whose server profile has not completed onboarding yet.
  const accountCreatedMs = hasServerAccount ? Date.parse(profile.created_at) : NaN;
  const serverCompletedAt = profile?.prefs?.onboarding?.completed_at || null;
  const recAccountMismatch = Boolean(freshAccount && !serverCompletedAt && rec.accountId && profile?.id && rec.accountId !== profile.id);
  const recCompletedMs = rec.completedAt ? Date.parse(rec.completedAt) : NaN;
  const recDemoMs = rec.demoPreviewSince ? Date.parse(rec.demoPreviewSince) : NaN;
  const staleLocalCompleted = Boolean(
    freshAccount && !serverCompletedAt && rec.completedAt
    && (recAccountMismatch || (Number.isFinite(accountCreatedMs) && Number.isFinite(recCompletedMs) && recCompletedMs < accountCreatedMs - 60_000)),
  );
  const staleLocalDemoPreview = Boolean(
    freshAccount && !serverCompletedAt && rec.demoPreview
    && (recAccountMismatch || (Number.isFinite(accountCreatedMs) && Number.isFinite(recDemoMs) && recDemoMs < accountCreatedMs - 60_000)),
  );

  const completedAt = serverCompletedAt || (staleLocalCompleted ? null : (rec.completedAt || null));
  const resolvedGuidance = guidanceStatus || profile?.prefs?.guidance?.status || null;
  const guidanceClosed = resolvedGuidance === "completed" || resolvedGuidance === "dismissed";

  const projectReady = freshAccount
    ? Boolean(project && !project.demo && rec.projectPickedId && rec.projectPickedId === project.id)
    : Boolean(project && !project.demo);

  const demoPreviewActive = uiMode === "simple"
    && Boolean(rec.demoPreview)
    && !staleLocalDemoPreview
    && !completedAt
    && !guidanceClosed
    && (forced || freshAccount || !mature);

  const rawPath = rec.onboardingPath === "quick" || rec.onboardingPath === "full" || rec.onboardingPath === "choose"
    ? rec.onboardingPath
    : null;
  const inProgressFull = Boolean(
    rec.projectPickedId
    || rec.skippedArkAt
    || projectReady
    || (rec.demoReturnStep && rec.demoReturnStep !== "choose_mode"),
  );
  const onboardingPath = rawPath === "choose" ? null : (rawPath || (inProgressFull ? "full" : null));

  // Full mode, completed onboarding, closed guidance, legacy server account,
  // or mature local workspace (unless explicitly re-triggered) -> unlocked.
  if (
    uiMode !== "simple"
    || (!forced && !demoPreviewActive && (completedAt || guidanceClosed || legacyAccount || (!freshAccount && mature)))
  ) {
    return {
      locked: false,
      demoPreview: false,
      phase: rec.tourPending ? "tour" : "completed",
      step: "done",
      autoStep: "done",
      onboardingPath,
      needsPathChoice: false,
      stepIndex: PHASE1_STEPS.length,
      steps: PHASE1_STEPS.map((id) => ({ id, done: true, active: false, reachable: false })),
      visibleSteps: PHASE1_STEPS.map((id, idx) => ({ id, index: idx, done: true, active: false, reachable: false })),
      visibleStepNumber: PHASE1_STEPS.length,
      visibleStepTotal: PHASE1_STEPS.length,
      availableSteps: [],
      canGoBack: false,
      prevStep: null,
      canGoForward: false,
      nextStep: null,
      isRevisiting: false,
      arkReady: true,
      assistantKeyReady: !assistantNeedsKey,
      projectReady: true,
      setupReady: true,
      waitingApproval: false,
      arkLoading: false,
      tourPending: Boolean(rec.tourPending && uiMode === "simple"),
      completedAt: completedAt || null,
      personalProjects,
    };
  }

  let autoStep = "start_team";
  if (!langChosen) autoStep = "language";
  else if (arkLoading || !arkReady) autoStep = "ark_config";
  else if (!projectReady) autoStep = "create_project";
  else if (!setupConfirmed) autoStep = "setup_project";
  else autoStep = "start_team";

  // Remote non-admin members (arkStatus === null) have no ARK machine config
  // step, so skip ark_config in their back/forward step chain.
  const includeArkConfig = arkStatus !== null;
  const availableSteps = ALL_PHASE1_STEPS.filter((id) => id !== "ark_config" || includeArkConfig);
  const autoAvailIdx = Math.max(0, availableSteps.indexOf(autoStep));
  const requestedIdx = viewStep ? availableSteps.indexOf(viewStep) : -1;
  const currentAvailIdx = requestedIdx >= 0 && requestedIdx <= autoAvailIdx ? requestedIdx : autoAvailIdx;
  const step = demoPreviewActive ? autoStep : (availableSteps[currentAvailIdx] || autoStep);
  const prevStep = currentAvailIdx > 0 ? availableSteps[currentAvailIdx - 1] : null;
  const nextStep = currentAvailIdx < autoAvailIdx ? availableSteps[currentAvailIdx + 1] : null;
  const isRevisiting = !demoPreviewActive && currentAvailIdx < autoAvailIdx;

  const stepIndex = PHASE1_STEPS.indexOf(step);
  const steps = PHASE1_STEPS.map((id, idx) => {
    let done = false;
    if (id === "ark_config") done = arkReady;
    else if (id === "create_project") done = projectReady;
    else if (id === "setup_project") done = setupConfirmed;
    else if (id === "start_team") done = Boolean(rec.completedAt);
    const availPos = availableSteps.indexOf(id);
    return {
      id,
      index: idx,
      done,
      active: step === id,
      waiting: id === "setup_project" && waitingApproval,
      reachable: availPos >= 0 && availPos <= autoAvailIdx && id !== step,
    };
  });

  const visibleSteps = steps
    .filter((s) => s.id !== "ark_config" || includeArkConfig)
    .map((s, idx) => ({ ...s, index: idx }));
  const visibleStepIdx = visibleSteps.findIndex((s) => s.id === step);
  const visibleStepNumber = visibleStepIdx >= 0 ? visibleStepIdx + 1 : 0;
  const visibleStepTotal = visibleSteps.length;

  const needsPathChoice = Boolean(!demoPreviewActive && step !== "language" && !viewStep && !onboardingPath);

  if (demoPreviewActive) {
    return {
      locked: false,
      demoPreview: true,
      phase: "demo_preview",
      step: autoStep,
      autoStep,
      onboardingPath,
      needsPathChoice: false,
      stepIndex: PHASE1_STEPS.indexOf(autoStep),
      steps,
      visibleSteps,
      visibleStepNumber,
      visibleStepTotal,
      availableSteps,
      canGoBack: false,
      prevStep: null,
      canGoForward: false,
      nextStep: null,
      isRevisiting: false,
      arkReady,
      assistantKeyReady: !assistantNeedsKey,
      projectReady,
      setupReady: setupConfirmed,
      waitingApproval,
      arkLoading,
      tourPending: false,
      completedAt: null,
      demoReturnStep: rec.demoReturnStep || autoStep,
      personalProjects,
    };
  }

  return {
    locked: true,
    demoPreview: false,
    phase: "setup",
    step,
    autoStep,
    onboardingPath,
    needsPathChoice,
    stepIndex,
    steps,
    visibleSteps,
    visibleStepNumber,
    visibleStepTotal,
    availableSteps,
    canGoBack: Boolean(prevStep),
    prevStep,
    canGoForward: Boolean(nextStep),
    nextStep,
    isRevisiting,
    arkReady,
    assistantKeyReady: !assistantNeedsKey,
    projectReady,
    setupReady: setupConfirmed,
    waitingApproval,
    arkLoading,
    tourPending: false,
    completedAt: null,
    personalProjects,
  };
}
