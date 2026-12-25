// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import {
  DEMO_PREVIEW_ALLOWED_TABS,
  DEMO_PREVIEW_ALLOWED_WORKSPACES,
  computeOnboardingFlow,
  enterDemoPreviewPatch,
  exitDemoPreviewPatch,
  isAllowedInDemoPreview,
  isMatureWorkspace,
  isNewAccount,
  isOnboardingDemoPreview,
  needsOnboardingAssistantKey,
  readOnboardingRecord,
  saveOnboardingRecord,
  adoptOnboardingRecord,
  onOnboardingChange,
  clearOnboardingRecord,
  clearDemoPreviewOnSignOut,
  reconcileFreshAccountStorage,
  onboardingKey,
} from "../../ark_studio/web/js/onboarding-flow-model.js";
import {
  ONBOARDING_SHOWCASE_SLIDES,
  nextShowcaseIndex,
  onboardingShowcaseSlide,
} from "../../ark_studio/web/js/views/onboarding-showcase-model.js";
import { getUiMode, uiModeKey } from "../../ark_studio/web/js/ui-mode.js";
import { isStarterToken } from "../../ark_studio/web/js/home-model.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";

function memStorage() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => { m.set(k, String(v)); },
    removeItem: (k) => { m.delete(k); },
  };
}

test("unified Phase 1 strictly walks Step 0 language -> Step 1 ARK config -> Step 2 create project -> Step 3 setup + approve -> Step 4 start team -> Phase 2 tour", () => {
  const arkNotReady = { mode: "local", ready: false, not_ready: ["agent_cli"], checks: [{ id: "agent_cli", ok: false, level: "required" }] };
  const arkReady = { mode: "local", ready: true, not_ready: [], checks: [{ id: "agent_cli", ok: true, level: "required" }] };
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const freshProj = { id: "prj_new", demo: false, name: "My Research" };

  // Step 0: language not chosen yet.
  const s0 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: false,
    arkStatus: arkNotReady,
    project: demo,
  });
  assert.equal(s0.locked, true);
  assert.equal(s0.step, "language");

  // Step 1: language chosen, ARK not ready.
  const s1 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: arkNotReady,
    project: demo,
  });
  assert.equal(s1.locked, true);
  assert.equal(s1.step, "ark_config");
  assert.equal(s1.arkReady, false);

  // Step 2: ARK ready, still on demo project -> create project.
  const s2 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: arkReady,
    project: demo,
  });
  assert.equal(s2.locked, true);
  assert.equal(s2.step, "create_project");
  assert.equal(s2.arkReady, true);
  assert.equal(s2.projectReady, false);

  // Step 3a: created blank project, setup unset -> copy setup prompt.
  const s3a = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: arkReady,
    project: freshProj,
    setupState: { layers: { project: { state: "unset" } } },
  });
  assert.equal(s3a.locked, true);
  assert.equal(s3a.step, "setup_project");
  assert.equal(s3a.waitingApproval, false);

  // Step 3b: agent proposed setup -> waitingApproval flips CTA to one-click Approve.
  const s3b = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: arkReady,
    project: freshProj,
    setupState: { layers: { project: { state: "proposed", valid: true } } },
  });
  assert.equal(s3b.locked, true);
  assert.equal(s3b.step, "setup_project");
  assert.equal(s3b.waitingApproval, true);

  // Step 4: setup confirmed -> start research team.
  const s4 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: arkReady,
    project: freshProj,
    setupState: { layers: { project: { state: "confirmed" } } },
  });
  assert.equal(s4.locked, true);
  assert.equal(s4.step, "start_team");
  assert.equal(s4.setupReady, true);

  // Completed Phase 1 -> unlocks Simple Home & signals Phase 2 interactive tour pending.
  const done = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: arkReady,
    project: freshProj,
    setupState: { layers: { project: { state: "confirmed" } } },
    record: { completedAt: "2026-12-07T09:40:00Z", tourPending: true },
  });
  assert.equal(done.locked, false);
  assert.equal(done.phase, "tour");
  assert.equal(done.tourPending, true);
});

test("remote non-admin users (arkStatus === null) auto-skip Step 1 straight to Step 2 Create Project", () => {
  const s = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: { id: "ark-demo", demo: true },
  });
  assert.equal(s.locked, true);
  assert.equal(s.arkReady, true);
  assert.equal(s.step, "create_project");
});

test("mature existing personal workspaces bypass Phase 1 lock unless explicitly forced from Settings", () => {
  const matureProject = { id: "prj_real", demo: false, name: "ARK_Develop" };
  assert.equal(isMatureWorkspace({ project: matureProject, stats: { total: 12, by_type: { topic: 1 } } }), true);
  assert.equal(isMatureWorkspace({ project: { id: "ark-demo", demo: true }, stats: { total: 40 } }), false);

  const unlocked = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: matureProject,
    stats: { total: 12, by_type: { topic: 1 } },
  });
  assert.equal(unlocked.locked, false);
  assert.equal(unlocked.step, "done");

  const forced = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: matureProject,
    stats: { total: 12, by_type: { topic: 1 } },
    setupState: { layers: { project: { state: "confirmed" } } },
    record: { forceShow: true },
  });
  assert.equal(forced.locked, true);
  assert.equal(forced.step, "start_team");
});

test("Full mode never locks to Phase 1 walkthrough; onboarding storage persists per user cleanly", () => {
  const st = memStorage();
  saveOnboardingRecord(st, "alice", { skippedArkAt: "2026-12-07T09:40:00Z" });
  assert.equal(readOnboardingRecord(st, "alice").skippedArkAt, "2026-12-07T09:40:00Z");
  assert.deepEqual(readOnboardingRecord(st, "bob"), {});
  clearOnboardingRecord(st, "alice");
  assert.deepEqual(readOnboardingRecord(st, "alice"), {});

  const full = computeOnboardingFlow({
    uiMode: "full",
    langChosen: false,
    arkStatus: { mode: "local", ready: false, checks: [] },
    project: { id: "ark-demo", demo: true },
  });
  assert.equal(full.locked, false);
});

test("shared onboarding starter token label is recognized by Home agent connection status", () => {
  assert.equal(isStarterToken({ label: "Home starter prompt (ark-onboarding) – 2026-12-07" }, "prj_any"), true);
  assert.equal(isStarterToken({ label: "Home starter prompt (prj_other) – 2026-12-07" }, "prj_any"), false);
});

test("brand-new server with zero projects (project === null, no_demo: true) still walks Step 0 -> Step 1 -> Step 2 cleanly", () => {
  const s0 = computeOnboardingFlow({ uiMode: "simple", langChosen: false, arkStatus: null, project: null, projects: [] });
  assert.equal(s0.locked, true);
  assert.equal(s0.step, "language");

  const s2 = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: null, project: null, projects: [] });
  assert.equal(s2.locked, true);
  assert.equal(s2.step, "create_project");
});

test("T-0446: allows navigating back through completed steps and forward again without jumping past autoStep", () => {
  const arkReady = { mode: "local", ready: true, not_ready: [], checks: [{ id: "agent_cli", ok: true, level: "required" }] };
  const freshProj = { id: "prj_new", demo: false, name: "My Research" };
  const confirmed = { layers: { project: { state: "confirmed" } } };

  // At Step 4 (start_team), can go back to setup_project, create_project, ark_config, language.
  const s4 = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkReady, project: freshProj, setupState: confirmed });
  assert.equal(s4.step, "start_team");
  assert.equal(s4.canGoBack, true);
  assert.equal(s4.prevStep, "setup_project");
  assert.equal(s4.canGoForward, false);
  assert.equal(s4.isRevisiting, false);

  const backToSetup = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkReady, project: freshProj, setupState: confirmed, viewStep: "setup_project" });
  assert.equal(backToSetup.step, "setup_project");
  assert.equal(backToSetup.prevStep, "create_project");
  assert.equal(backToSetup.canGoForward, true);
  assert.equal(backToSetup.nextStep, "start_team");
  assert.equal(backToSetup.isRevisiting, true);

  const backToArk = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkReady, project: freshProj, setupState: confirmed, viewStep: "ark_config" });
  assert.equal(backToArk.step, "ark_config");
  assert.equal(backToArk.prevStep, "language");
  assert.equal(backToArk.nextStep, "create_project");

  const backToLang = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkReady, project: freshProj, setupState: confirmed, viewStep: "language" });
  assert.equal(backToLang.step, "language");
  assert.equal(backToLang.canGoBack, false);
  assert.equal(backToLang.canGoForward, true);
  assert.equal(backToLang.nextStep, "ark_config");

  // Remote non-admin (arkStatus === null): going back from create_project skips ark_config straight to language.
  const remote = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: null, project: { id: "ark-demo", demo: true } });
  assert.equal(remote.step, "create_project");
  assert.equal(remote.canGoBack, true);
  assert.equal(remote.prevStep, "language");
  assert.equal(remote.visibleStepTotal, 3);
  assert.equal(remote.visibleStepNumber, 1);
  assert.deepEqual(remote.visibleSteps.map((s) => s.id), ["create_project", "setup_project", "start_team"]);

  const remoteSetup = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: freshProj,
    setupState: { layers: { project: { state: "unset" } } },
  });
  assert.equal(remoteSetup.step, "setup_project");
  assert.equal(remoteSetup.visibleStepTotal, 3);
  assert.equal(remoteSetup.visibleStepNumber, 2);

  // Cannot jump ahead past autoStep.
  const blockedForward = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkReady, project: { id: "ark-demo", demo: true }, viewStep: "start_team" });
  assert.equal(blockedForward.step, "create_project");
  assert.equal(blockedForward.isRevisiting, false);
});

test("T-0446: onboarding lock hides actual workbench sidebars, avoids spurious scrollbar, and wires back/next i18n", () => {
  const root = path.resolve(import.meta.dirname, "../..");
  const appCss = fs.readFileSync(path.join(root, "ark_studio/web/css/app.css"), "utf8");
  for (const sel of [".wb-activity", ".wb-container", ".wb-status", ".wb-sash", ".drawer", ".assistant-dock"]) {
    assert.ok(appCss.includes(`html[data-onboarding-lock="1"] ${sel}`), `missing lock hide selector for ${sel}`);
  }
  assert.match(appCss, /html\[data-onboarding-lock="1"\] body\s*\{\s*display:\s*flex;\s*flex-direction:\s*column;/);
  assert.ok(appCss.includes('html[data-onboarding-lock="1"] #app > .content'), "direct #app > .content must flex-grow for vertical centering");
  assert.ok(appCss.includes('html[data-onboarding-lock="1"] .workspace-view-host'), ".workspace-view-host must flex-grow for vertical centering");
  assert.ok(!appCss.includes("min-height: calc(100dvh - 80px)"), "spurious min-height causing scrollbar should be removed");

  const appJs = fs.readFileSync(path.join(root, "ark_studio/web/js/app.js"), "utf8");
  assert.match(appJs, /addEventListener\("ark:onboarding-lock"/);
  assert.match(appJs, /setImmersiveMode\(S\.tab === "myboard" \|\| S\.tab === "home" \|\| onboardingLocked\)/);

  for (const k of [
    "onboard.wt.back", "onboard.wt.next", "onboard.wt.step.jump_title",
    "onboard.wt.ark.skip", "onboard.wt.ark.skip_note",
    "onboard.wt.paste_single", "onboard.wt.paste_single_sub",
    "onboard.wt.copied_now_paste", "onboard.wt.copied_auto_wait",
    "onboard.wt.setup.prepare_hint",
  ]) {
    assert.ok(typeof ZH[k] === "string" && ZH[k].length > 0, `missing ZH ${k}`);
    assert.ok(typeof EN[k] === "string" && EN[k].length > 0, `missing EN ${k}`);
  }
  const wtJs = fs.readFileSync(path.join(root, "ark_studio/web/js/views/onboarding-walkthrough.js"), "utf8");
  assert.match(wtJs, /class:\s*"btn onboard-wt-skip-btn"/);
  assert.match(wtJs, /"data-wt-skip-ark":\s*"1"/);
  assert.match(wtJs, /"data-wt-setup-hint":\s*"1"/);
  assert.ok(!wtJs.includes("onboard-wt-callout-num"), "callout must be a single unified step without numbered blue dots");
  assert.match(appCss, /\.onboard-wt-title\s*\{[^}]*font-size:\s*var\(--fs-page\)/);
  assert.match(appCss, /\.onboard-wt-callout-title\s*\{[^}]*font-size:\s*var\(--fs-heading\)/);
  assert.match(appCss, /\.onboard-wt-callout-sub\s*\{[^}]*font-size:\s*var\(--fs-ui\)/);
  assert.match(appCss, /\.onboard-wt-setup-hint\s*\{[^}]*font-size:\s*var\(--fs-xs\)/);
  const onboardJs = fs.readFileSync(path.join(root, "ark_studio/web/js/views/onboarding.js"), "utf8");
  assert.match(onboardJs, /if \(offerArkConfig\(arkStatus\)\) cards\.appendChild\(card\(arkConfigEntry\(arkStatus\.mode\)/);
});

test("T-0567: invited new server user (<=7d, guidance=new) starts from Phase 1 Step 2 even on a mature project", () => {
  const now = Date.parse("2026-12-10T15:00:00Z");
  const newProfile = { username: "alice", created_at: "2026-12-09T10:00:00Z", prefs: {} };
  const matureProject = { id: "prj_invited", demo: false, name: "Team Project" };
  const matureStats = { total: 42, by_type: { task: 20, artifact: 10 } };
  const confirmedSetup = { layers: { project: { state: "confirmed" } } };

  assert.equal(isNewAccount({ profile: newProfile, now }), true);

  // Even though the invited project is mature and setup-confirmed, a new account starts at Phase 1.
  const s0 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: false,
    arkStatus: null,
    project: matureProject,
    projects: [matureProject],
    stats: matureStats,
    setupState: confirmedSetup,
    agentConnected: true,
    profile: newProfile,
    guidanceStatus: "new",
    now,
  });
  assert.equal(s0.locked, true);
  assert.equal(s0.step, "language");

  // After choosing language, lands on Step 2 (create_project) so the new user creates their own project.
  const s2 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: matureProject,
    projects: [matureProject],
    stats: matureStats,
    setupState: confirmedSetup,
    agentConnected: true,
    profile: newProfile,
    guidanceStatus: "new",
    now,
  });
  assert.equal(s2.locked, true);
  assert.equal(s2.step, "create_project");
  assert.equal(s2.projectReady, false);

  // Once the user creates their own project (record.projectPickedId matches), advances to Step 3 setup.
  const ownProj = { id: "prj_alice_own", demo: false, name: "Alice Lab" };
  const s3 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: ownProj,
    projects: [ownProj, matureProject],
    stats: { total: 1 },
    setupState: { layers: { project: { state: "unset" } } },
    record: { projectPickedId: "prj_alice_own" },
    profile: newProfile,
    guidanceStatus: "new",
    now,
  });
  assert.equal(s3.locked, true);
  assert.equal(s3.projectReady, true);
  assert.equal(s3.step, "setup_project");

  // Account-synced completion unlocks even with empty localStorage (e.g. another browser).
  const syncedDone = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: matureProject,
    stats: matureStats,
    record: {},
    profile: { ...newProfile, prefs: { onboarding: { completed_at: "2026-12-10T12:00:00Z" } } },
    guidanceStatus: "new",
    now,
  });
  assert.equal(syncedDone.locked, false);
  assert.equal(syncedDone.step, "done");
});

test("T-0567: legacy accounts (>7d) and accounts with completed/dismissed guidance are never forced into Phase 1", () => {
  const now = Date.parse("2026-12-10T15:00:00Z");
  const legacyProfile = { username: "veteran", created_at: "2026-11-20T00:00:00Z", prefs: {} };
  const newProfile = { username: "newbie", created_at: "2026-12-08T00:00:00Z", prefs: {} };
  const demo = { id: "ark-demo", demo: true, name: "Demo" };

  assert.equal(isNewAccount({ profile: legacyProfile, now }), false);

  // Legacy account (>7 days old) is not locked even on demo project with untouched guidance.
  const leg = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: demo,
    profile: legacyProfile,
    guidanceStatus: "new",
    now,
  });
  assert.equal(leg.locked, false);

  // New account that already dismissed/completed guidance is not locked.
  for (const st of ["dismissed", "completed"]) {
    const r = computeOnboardingFlow({
      uiMode: "simple",
      langChosen: true,
      arkStatus: null,
      project: demo,
      profile: { ...newProfile, prefs: { guidance: { status: st, step: 0 } } },
      guidanceStatus: st,
      now,
    });
    assert.equal(r.locked, false, `guidance=${st} should unlock`);
  }

  // Explicit restart (forceShow) still works for legacy accounts.
  const replayed = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: demo,
    profile: legacyProfile,
    record: { forceShow: true },
    now,
  });
  assert.equal(replayed.locked, true);
  assert.equal(replayed.step, "create_project");

  // Sync hook fires on completedAt save, and adoptOnboardingRecord writes locally without echoing.
  const st = memStorage();
  const synced = [];
  onOnboardingChange((val) => synced.push(val));
  try {
    adoptOnboardingRecord(st, "alice", { completed_at: "2026-12-10T14:00:00Z" });
    assert.equal(readOnboardingRecord(st, "alice").completedAt, "2026-12-10T14:00:00Z");
    assert.equal(synced.length, 0);

    saveOnboardingRecord(st, "bob", { completedAt: "2026-12-10T15:00:00Z" });
    assert.deepEqual(synced, [{ completed_at: "2026-12-10T15:00:00Z" }]);
  } finally {
    onOnboardingChange(null);
  }
});

test("T-0616: demoPreview unlocks read-only preview without completing onboarding and restores lock on exit", () => {
  const st = memStorage();
  const arkNotReady = { mode: "local", ready: false, not_ready: ["agent_cli"], checks: [{ id: "agent_cli", ok: false, level: "required" }] };
  const arkReady = { mode: "local", ready: true, not_ready: [], checks: [{ id: "agent_cli", ok: true, level: "required" }] };
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const freshProj = { id: "prj_new", demo: false, name: "My Research" };

  // Default locked and completed flows expose demoPreview === false.
  const lockedStep1 = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkNotReady, project: demo });
  assert.equal(lockedStep1.locked, true);
  assert.equal(lockedStep1.demoPreview, false);
  assert.equal(isOnboardingDemoPreview(lockedStep1), false);

  // Entering Demo preview never sets completedAt and never triggers account completion sync.
  const synced = [];
  onOnboardingChange((val) => synced.push(val));
  try {
    const enterPatch = enterDemoPreviewPatch("ark_config", { now: "2026-12-13T09:00:00Z" });
    assert.equal(enterPatch.demoPreview, true);
    assert.equal(enterPatch.demoPreviewSince, "2026-12-13T09:00:00.000Z");
    assert.equal(enterPatch.demoReturnStep, "ark_config");
    assert.equal(enterPatch.forceShow, false);
    assert.equal(Object.hasOwn(enterPatch, "completedAt"), false);

    const saved = saveOnboardingRecord(st, "alice", enterPatch);
    assert.equal(saved.completedAt ?? null, null);
    assert.equal(synced.length, 0);

    // Step 1 unfinished -> demo_preview phase remembers autoStep === "ark_config".
    const preview1 = computeOnboardingFlow({
      uiMode: "simple",
      langChosen: true,
      arkStatus: arkNotReady,
      project: demo,
      record: saved,
    });
    assert.equal(preview1.locked, false);
    assert.equal(preview1.demoPreview, true);
    assert.equal(preview1.phase, "demo_preview");
    assert.equal(preview1.step, "ark_config");
    assert.equal(preview1.completedAt, null);
    assert.equal(preview1.tourPending, false);
    assert.equal(isOnboardingDemoPreview(preview1), true);

    // Step 2 unfinished -> remembers autoStep === "create_project".
    const preview2 = computeOnboardingFlow({
      uiMode: "simple",
      langChosen: true,
      arkStatus: arkReady,
      project: demo,
      record: saved,
    });
    assert.equal(preview2.locked, false);
    assert.equal(preview2.demoPreview, true);
    assert.equal(preview2.phase, "demo_preview");
    assert.equal(preview2.step, "create_project");
    assert.equal(preview2.completedAt, null);
    assert.equal(preview2.tourPending, false);

    // Step 3 unfinished -> remembers autoStep === "setup_project".
    const preview3 = computeOnboardingFlow({
      uiMode: "simple",
      langChosen: true,
      arkStatus: arkReady,
      project: freshProj,
      setupState: { layers: { project: { state: "unset" } } },
      record: saved,
    });
    assert.equal(preview3.locked, false);
    assert.equal(preview3.demoPreview, true);
    assert.equal(preview3.phase, "demo_preview");
    assert.equal(preview3.step, "setup_project");

    // Exiting Demo preview restores Phase 1 lock while keeping completedAt null.
    const exitPatch = exitDemoPreviewPatch(saved);
    assert.deepEqual(exitPatch, { demoPreview: false, demoPreviewSince: null, forceShow: true });
    const restoredRec = saveOnboardingRecord(st, "alice", exitPatch);
    assert.equal(restoredRec.completedAt ?? null, null);

    const restoredFlow = computeOnboardingFlow({
      uiMode: "simple",
      langChosen: true,
      arkStatus: arkReady,
      project: demo,
      record: restoredRec,
    });
    assert.equal(restoredFlow.locked, true);
    assert.equal(restoredFlow.demoPreview, false);
    assert.equal(restoredFlow.phase, "setup");
    assert.equal(restoredFlow.step, "create_project");
  } finally {
    onOnboardingChange(null);
  }
});

test("T-0616: demoPreview is suppressed by completed onboarding, closed guidance, Full mode, or mature local workspace", () => {
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const matureProj = { id: "prj_mature", demo: false, name: "Mature" };
  const matureStats = { total: 20, by_type: { task: 10 } };
  const demoRec = enterDemoPreviewPatch("create_project");

  const completed = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: demo,
    record: { ...demoRec, completedAt: "2026-12-13T09:00:00Z" },
  });
  assert.equal(completed.locked, false);
  assert.equal(completed.demoPreview, false);
  assert.equal(completed.phase, "completed");

  const closedGuidance = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: demo,
    guidanceStatus: "dismissed",
    record: demoRec,
  });
  assert.equal(closedGuidance.demoPreview, false);
  assert.equal(closedGuidance.phase, "completed");

  const fullMode = computeOnboardingFlow({
    uiMode: "full",
    langChosen: true,
    arkStatus: null,
    project: demo,
    record: demoRec,
  });
  assert.equal(fullMode.locked, false);
  assert.equal(fullMode.demoPreview, false);

  const matureLocal = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: matureProj,
    stats: matureStats,
    record: demoRec,
  });
  assert.equal(matureLocal.demoPreview, false);
  assert.equal(matureLocal.phase, "completed");

  // Fresh server account (<=7d) still enters demo_preview even on a mature project.
  const now = Date.parse("2026-12-13T10:00:00Z");
  const freshAccount = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: null,
    project: matureProj,
    stats: matureStats,
    profile: { username: "newbie", created_at: "2026-12-12T10:00:00Z", prefs: {} },
    guidanceStatus: "new",
    now,
    record: demoRec,
  });
  assert.equal(freshAccount.locked, false);
  assert.equal(freshAccount.demoPreview, true);
  assert.equal(freshAccount.phase, "demo_preview");
});

test("T-0616: isAllowedInDemoPreview enforces strict workspace, tab, and action allowlists", () => {
  assert.deepEqual([...DEMO_PREVIEW_ALLOWED_WORKSPACES], ["home", "map", "execute"]);
  assert.deepEqual([...DEMO_PREVIEW_ALLOWED_TABS], ["overview", "home", "map", "tasks", "sessions"]);
  assert.equal(Object.isFrozen(DEMO_PREVIEW_ALLOWED_WORKSPACES), true);
  assert.equal(Object.isFrozen(DEMO_PREVIEW_ALLOWED_TABS), true);

  for (const ws of ["home", "map", "execute"]) {
    assert.equal(isAllowedInDemoPreview({ workspace: ws }), true, `workspace ${ws} should be allowed`);
  }
  for (const ws of ["settings", "assistant", "research", "deliver", "output", "editor"]) {
    assert.equal(isAllowedInDemoPreview({ workspace: ws }), false, `workspace ${ws} should be blocked`);
  }

  for (const tab of ["overview", "home", "map", "tasks", "sessions"]) {
    assert.equal(isAllowedInDemoPreview({ tab }), true, `tab ${tab} should be allowed`);
  }
  for (const tab of ["settings", "chat", "ideas", "plan", "production", "distribution", "myboard", "plugin"]) {
    assert.equal(isAllowedInDemoPreview({ tab }), false, `tab ${tab} should be blocked`);
  }

  for (const action of ["read", "open_unit", "filter_rail", "session_sidebar", "tutorial_chapter", "return_onboarding"]) {
    assert.equal(isAllowedInDemoPreview({ action }), true, `action ${action} should be allowed`);
  }
  for (const action of ["settings", "ui_mode", "project_switch", "project_create", "create_unit", "edit_unit", "delete_unit", "launch_session", "account_edit", "unknown_mutation"]) {
    assert.equal(isAllowedInDemoPreview({ action }), false, `action ${action} should be blocked`);
  }

  // Combined dimensions: every provided dimension must be allowed.
  assert.equal(isAllowedInDemoPreview({ workspace: "home", tab: "overview", action: "read" }), true);
  assert.equal(isAllowedInDemoPreview({ workspace: "home", action: "create_unit" }), false);
  assert.equal(isAllowedInDemoPreview({ workspace: "execute", tab: "settings" }), false);
});

test("RG-158: fresh server install clears stale localStorage (uiMode=full, demoPreview, completedAt, guidance) so user lands in forced onboarding instead of Demo", () => {
  const st = memStorage();
  const now = Date.parse("2026-12-13T10:05:00Z");
  const predactorDemo = { id: "prj_db1d589328", name: "PredActor", demo: true };
  const freshProfile = {
    id: "usr_new_fresh_1",
    username: "MasterYip",
    created_at: "2026-12-13T10:00:48+00:00",
    prefs: { seen_version: "2.3.10" },
  };

  // Seed browser localStorage with stale state from an earlier server on the same origin.
  st.setItem("ark.cache.identity", JSON.stringify({ id: "old_cache_id_999", schema: 1 }));
  st.setItem(uiModeKey("MasterYip"), "full");
  st.setItem(onboardingKey("MasterYip"), JSON.stringify({
    completedAt: "2026-12-13T08:00:00Z",
    demoPreview: true,
    demoPreviewSince: "2026-12-13T08:15:00Z",
    accountId: "usr_old_deleted",
  }));
  st.setItem("ark.guidance.v3:MasterYip", JSON.stringify({ status: "dismissed" }));

  // Even before reconcile, computeOnboardingFlow itself ignores stale completedAt/demoPreview predating profile.created_at.
  const guardedFlow = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: { mode: "local", ready: false, not_ready: ["agent_cli"], checks: [{ id: "agent_cli", ok: false, level: "required" }] },
    project: predactorDemo,
    projects: [predactorDemo],
    stats: { total: 92, by_type: { task: 14 } },
    profile: freshProfile,
    record: readOnboardingRecord(st, "MasterYip"),
    now,
  });
  assert.equal(guardedFlow.locked, true);
  assert.equal(guardedFlow.demoPreview, false);
  assert.equal(guardedFlow.step, "ark_config");

  // Reconcile runs on bootWorkbench/initProfilePrefs and resets stale uiMode/onboarding/guidance
  // as well as stale workbench sidebar layout keys when the fresh server account has no saved layout.
  st.setItem("ark.workbench.v1", JSON.stringify({ v: 1, containers: { left: { visible: true }, right: { visible: true } } }));
  st.setItem("ark.workbench.presets.v1", JSON.stringify({ presets: [], default: "", layout: { v: 1, containers: { left: { visible: true, size: 246 }, right: { visible: true, size: 354 } } }, layout_at: 1797166537891 }));
  st.setItem("ark.workbench.owner", "MasterYip");
  st.setItem("ark.workbench.layoutAt", "1700000000000");
  st.setItem("ark.filtersVisible", "1");
  st.setItem("ark.inspectorPane", "1");
  st.setItem("ark.sessionDock", "1");
  const firstBoot = reconcileFreshAccountStorage(st, {
    user: "MasterYip",
    profile: freshProfile,
    cacheId: "new_cache_id_abc",
    projects: [predactorDemo],
    now,
  });
  assert.equal(firstBoot.reset, true);
  assert.equal(getUiMode("MasterYip", st), "simple");
  assert.deepEqual(readOnboardingRecord(st, "MasterYip"), {});
  assert.equal(st.getItem("ark.guidance.v3:MasterYip"), null);
  assert.equal(st.getItem("ark.workbench.v1"), null);
  assert.equal(st.getItem("ark.workbench.presets.v1"), null);
  assert.equal(st.getItem("ark.workbench.owner"), null);
  assert.equal(st.getItem("ark.workbench.layoutAt"), null);
  assert.equal(st.getItem("ark.filtersVisible"), null);
  assert.equal(st.getItem("ark.inspectorPane"), null);
  assert.equal(st.getItem("ark.sessionDock"), null);

  // After reconcile, clicking "Try Demo" persists across reloads on the SAME fresh server instance.
  saveOnboardingRecord(st, "MasterYip", enterDemoPreviewPatch("ark_config", { now, accountId: freshProfile.id }));
  const secondBoot = reconcileFreshAccountStorage(st, {
    user: "MasterYip",
    profile: freshProfile,
    cacheId: "new_cache_id_abc",
    projects: [predactorDemo],
    now: now + 60_000,
  });
  assert.equal(secondBoot.reset, false);
  assert.equal(readOnboardingRecord(st, "MasterYip").demoPreview, true);

  // Signing out clears transient demoPreview without wiping completedAt.
  assert.equal(clearDemoPreviewOnSignOut(st, "MasterYip"), true);
  assert.equal(readOnboardingRecord(st, "MasterYip").demoPreview, false);

  // Existing mature server account is NEVER wiped by reconcileFreshAccountStorage.
  const stExisting = memStorage();
  stExisting.setItem(uiModeKey("alice"), "full");
  stExisting.setItem(onboardingKey("alice"), JSON.stringify({ completedAt: "2026-10-01T00:00:00Z" }));
  const existingProfile = {
    id: "usr_existing_1",
    username: "alice",
    created_at: "2026-10-01T00:00:00Z",
    prefs: { onboarding: { completed_at: "2026-10-01T00:05:00Z" } },
  };
  const existingRes = reconcileFreshAccountStorage(stExisting, {
    user: "alice",
    profile: existingProfile,
    cacheId: "prod_cache_1",
    projects: [{ id: "prj_real", demo: false }],
    now,
  });
  assert.equal(existingRes.reset, false);
  assert.equal(getUiMode("alice", stExisting), "full");
});

test("RG-158/RG-164: 4-scene live animated onboarding showcase covers all 4 official views, bilingual copy, and light/dark themes", () => {
  assert.equal(ONBOARDING_SHOWCASE_SLIDES.length, 4);
  assert.deepEqual(ONBOARDING_SHOWCASE_SLIDES.map((s) => s.id), ["sync", "team", "graph", "resources"]);
  assert.equal(nextShowcaseIndex(0, 1), 1);
  assert.equal(nextShowcaseIndex(3, 1), 0);
  assert.equal(nextShowcaseIndex(0, -1), 3);

  for (let i = 0; i < ONBOARDING_SHOWCASE_SLIDES.length; i += 1) {
    for (const lang of ["zh", "en"]) {
      for (const theme of ["light", "dark"]) {
        const slide = onboardingShowcaseSlide(i, lang, theme);
        assert.equal(slide.theme, theme);
        assert.equal(slide.lang, lang);
        const dict = lang === "zh" ? ZH : EN;
        assert.ok(dict[slide.titleKey], `missing ${lang} key ${slide.titleKey}`);
        assert.ok(dict[slide.descKey], `missing ${lang} key ${slide.descKey}`);
        assert.ok(dict[slide.altKey], `missing ${lang} key ${slide.altKey}`);
      }
    }
  }
});

test("T-0934: Step 1 stays visible when machine checks pass but assistant_key is missing, and advances once configured or skipped", () => {
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const readyWithoutAssistant = {
    mode: "server",
    ready: true,
    not_ready: [],
    checks: [
      { id: "agent_cli", ok: true, level: "required" },
      { id: "assistant_key", ok: false, level: "optional", state: "missing" },
    ],
  };
  const readyWithAssistant = {
    mode: "server",
    ready: true,
    not_ready: [],
    checks: [
      { id: "agent_cli", ok: true, level: "required" },
      { id: "assistant_key", ok: true, level: "optional", state: "set" },
    ],
  };

  assert.equal(needsOnboardingAssistantKey(readyWithoutAssistant), true);
  assert.equal(needsOnboardingAssistantKey(readyWithAssistant), false);
  assert.equal(needsOnboardingAssistantKey(null), false);

  // Machine checks are green, but assistant_key is missing -> keep Step 1 visible.
  const s1 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: readyWithoutAssistant,
    project: demo,
  });
  assert.equal(s1.locked, true);
  assert.equal(s1.step, "ark_config");
  assert.equal(s1.arkReady, false);
  assert.equal(s1.assistantKeyReady, false);

  // After configuring global assistant API -> assistant_key ok: true -> advances to Step 2.
  const s2 = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: readyWithAssistant,
    project: demo,
  });
  assert.equal(s2.locked, true);
  assert.equal(s2.step, "create_project");
  assert.equal(s2.arkReady, true);
  assert.equal(s2.assistantKeyReady, true);

  // Skipping Step 1 explicitly bypasses missing assistant_key too.
  const skipped = computeOnboardingFlow({
    uiMode: "simple",
    langChosen: true,
    arkStatus: readyWithoutAssistant,
    project: demo,
    record: { skippedArkAt: "2026-12-23T10:00:00Z" },
  });
  assert.equal(skipped.locked, true);
  assert.equal(skipped.step, "create_project");
  assert.equal(skipped.arkReady, true);
});

test("T-0934: initial path choice (choose_mode) gates quick vs 4-step full setup cleanly", () => {
  const demo = { id: "ark-demo", demo: true, name: "ARK Demo" };
  const arkNotReady = {
    mode: "server",
    ready: false,
    not_ready: ["agent_cli"],
    checks: [{ id: "agent_cli", ok: false, level: "required" }],
  };

  // Before language is chosen -> Step 0 language (no path choice yet).
  const langStep = computeOnboardingFlow({ uiMode: "simple", langChosen: false, arkStatus: arkNotReady, project: demo });
  assert.equal(langStep.step, "language");
  assert.equal(langStep.needsPathChoice, false);

  // After language is chosen with fresh record -> needsPathChoice is true.
  const choice = computeOnboardingFlow({ uiMode: "simple", langChosen: true, arkStatus: arkNotReady, project: demo });
  assert.equal(choice.locked, true);
  assert.equal(choice.needsPathChoice, true);
  assert.equal(choice.onboardingPath, null);

  // Choosing "quick" or "full" clears needsPathChoice and records the active path.
  const quick = computeOnboardingFlow({
    uiMode: "simple", langChosen: true, arkStatus: arkNotReady, project: demo,
    record: { onboardingPath: "quick" },
  });
  assert.equal(quick.onboardingPath, "quick");
  assert.equal(quick.needsPathChoice, false);

  const full = computeOnboardingFlow({
    uiMode: "simple", langChosen: true, arkStatus: arkNotReady, project: demo,
    record: { onboardingPath: "full" },
  });
  assert.equal(full.onboardingPath, "full");
  assert.equal(full.needsPathChoice, false);
  assert.equal(full.step, "ark_config");

  // Going back to "choose" even after creating a project stays on path choice.
  const backToChoose = computeOnboardingFlow({
    uiMode: "simple", langChosen: true, arkStatus: arkNotReady, project: { id: "prj_1", demo: false },
    record: { onboardingPath: "choose", projectPickedId: "prj_1" },
  });
  assert.equal(backToChoose.onboardingPath, null);
  assert.equal(backToChoose.needsPathChoice, true);

  // Legacy in-progress record (skippedArkAt without onboardingPath) resumes full setup.
  const legacyMid = computeOnboardingFlow({
    uiMode: "simple", langChosen: true, arkStatus: arkNotReady, project: demo,
    record: { skippedArkAt: "2026-12-23T10:00:00Z" },
  });
  assert.equal(legacyMid.onboardingPath, "full");
  assert.equal(legacyMid.needsPathChoice, false);
});


