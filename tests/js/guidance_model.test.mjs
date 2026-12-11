// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { test } from "node:test";
import {
  GUIDANCE_STEPS,
  SIMPLE_GUIDANCE_STEPS,
  FULL_GUIDANCE_STEPS,
  guidanceStepsForMode,
  guidanceFinish,
  guidanceKey,
  guidanceState,
  readGuidance,
  saveGuidance,
  isPhase2Suppressed,
} from "../../ark_studio/web/js/guidance-model.js";

test("resume survives a reload without leaking progress between accounts", () => {
  const data = new Map();
  const storage = { getItem: (k) => data.get(k) ?? null, setItem: (k, v) => data.set(k, v) };
  const first = guidanceKey("Alice"), second = guidanceKey("Bob");
  saveGuidance(storage, first, { status: "paused", step: 3 });
  assert.deepEqual(readGuidance(storage, first), { status: "paused", step: 3 });
  assert.deepEqual(readGuidance(storage, second), { status: "new", step: 0 });
  saveGuidance(storage, first, { status: "completed", step: GUIDANCE_STEPS.length - 1 });
  assert.equal(readGuidance(storage, first).status, "completed");
});

test("corrupt or unavailable storage leaves a usable guide and clamps per active UI mode", () => {
  assert.deepEqual(readGuidance({ getItem: () => "invalid JSON" }, "k"), { status: "new", step: 0 });
  assert.deepEqual(readGuidance(null, "k"), { status: "new", step: 0 });
  assert.deepEqual(saveGuidance(null, "k", { status: "paused", step: 4 }), { status: "paused", step: 4 });
  for (const input of [null, [], { status: "broken" }, "completed"]) {
    assert.deepEqual(guidanceState(input), { status: "new", step: 0 });
  }
  assert.equal(guidanceState({ status: "paused", step: -100 }).step, 0);
  assert.equal(guidanceState({ status: "paused", step: 999 }, "full").step, FULL_GUIDANCE_STEPS.length - 1);
  assert.equal(guidanceState({ status: "paused", step: 999 }, "simple").step, SIMPLE_GUIDANCE_STEPS.length - 1);
  assert.equal(guidanceState({ status: "paused", step: 1.5 }).step, 0);
});

test("Simple mode walks 5 Simple-mode steps (never dead-ending on research or .needs-panel) and ends with Connect phone", () => {
  const steps = guidanceStepsForMode("simple");
  assert.deepEqual(steps.map((s) => s.id), ["connect_agent", "simple_feed", "simple_map", "simple_sessions", "connect_phone"]);
  assert.deepEqual(steps.map((s) => s.workspace), ["home", "home", "map", "execute", "settings"]);
  assert.equal(steps[0].target, ".start-panel, [data-hero-starter-toggle], .ov-top");
  assert.equal(steps[1].target, ".sf-feed-shell");
  assert.equal(steps[4].settingsTab, "mobile");
  assert.equal(steps[4].target, ".mobile-panel, [data-tunnel-section], .settings-content");
});

test("Full mode walks 6 core-loop steps including Connect phone", () => {
  const steps = guidanceStepsForMode("full");
  assert.equal(steps, GUIDANCE_STEPS);
  assert.deepEqual(steps.map((s) => s.id), ["capture", "plan", "evidence", "execute", "review", "connect_phone"]);
  assert.deepEqual(steps.map((s) => s.workspace), ["home", "research", "map", "execute", "home", "settings"]);
  assert.equal(steps[0].target, ".start-panel, .ov-top");
  assert.equal(steps[4].target, ".needs-panel, .sf-feed-shell");
  assert.equal(steps[5].settingsTab, "mobile");
  assert.equal(steps[5].target, ".mobile-panel, [data-tunnel-section], .settings-content");
});

test("the last step opens the tutorial graph in the tutorial project only", () => {
  assert.equal(guidanceFinish({ id: "ark-demo", demo: true }), "tutorial-topic");
  assert.equal(guidanceFinish({ id: "prj_123", demo: true }), "done");
  assert.equal(guidanceFinish({ id: "prj_456" }), "done");
  assert.equal(guidanceFinish(null), "done");
});

test("finishing the final guidance step navigates back to Home on regular projects", async () => {
  const { readFileSync } = await import("node:fs");
  const src = readFileSync(new URL("../../ark_studio/web/js/guidance.js", import.meta.url), "utf8");
  assert.match(src, /close\("completed"\)[\s\S]*?navigateWorkspace\("home"\)/);
});

test("T-0533: Phase 2 guidance is strictly suppressed whenever Phase 1 walkthrough is active", async () => {
  assert.equal(isPhase2Suppressed(), false);
  assert.equal(isPhase2Suppressed({ onboardingLock: true }), true);
  assert.equal(isPhase2Suppressed({ hasWalkthrough: true }), true);

  const { readFileSync, existsSync } = await import("node:fs");
  const src = readFileSync(new URL("../../ark_studio/web/js/guidance.js", import.meta.url), "utf8");
  const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  assert.match(src, /addEventListener\("ark:onboarding-lock"/);
  assert.match(src, /async function start\([^)]*\)\s*\{[\s\S]*?if \(isSuppressed\(\)\)/);
  assert.match(src, /function tick\(\)\s*\{[\s\S]*?if \(isSuppressed\(\)\)/);
  assert.ok(css.includes('html[data-onboarding-lock="1"] .guidance-layer'));
  assert.ok(css.includes('html[data-onboarding-lock="1"] .guidance-invite'));

  // T-0565: legacy Welcome modal (views/welcome.js) is retired and app.js has no dangling references.
  assert.equal(existsSync(new URL("../../ark_studio/web/js/views/welcome.js", import.meta.url)), false);
  const appSrc = readFileSync(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");
  assert.doesNotMatch(appSrc, /\b(?:openWelcome|maybeShowWelcome)\b/);
  assert.match(appSrc, /id:\s*"onboarding"[\s\S]*?palette\.cmd\.onboarding/);
});

test("T-0533 R2: Full-mode tour never appends literal null when step has no tips and uses unified typography tokens", async () => {
  const { readFileSync } = await import("node:fs");
  const src = readFileSync(new URL("../../ark_studio/web/js/guidance.js", import.meta.url), "utf8");
  const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  assert.doesNotMatch(src, /coach\.append\([\s\S]*?:\s*null\b/, "coach.append() must never receive null (DOM append stringifies null to literal 'null')");
  assert.match(css, /\.guidance-coach h2\s*\{[^}]*font-size:\s*var\(--fs-heading\)/);
  assert.match(css, /\.guidance-task,\s*\.guidance-invite p\s*\{[^}]*font-size:\s*var\(--fs-body\)/);
});
