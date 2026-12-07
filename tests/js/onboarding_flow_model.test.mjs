import { test } from "node:test";
import assert from "node:assert/strict";
import {
  computeOnboardingFlow,
  isMatureWorkspace,
  readOnboardingRecord,
  saveOnboardingRecord,
  clearOnboardingRecord,
} from "../../ark_studio/web/js/onboarding-flow-model.js";
import { isStarterToken } from "../../ark_studio/web/js/home-model.js";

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
