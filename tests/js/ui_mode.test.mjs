// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { test } from "node:test";
import assert from "node:assert/strict";
import {
  getUiMode,
  hasChosenUiMode,
  isSimpleMode,
  normalizeUiMode,
  onboardingLoopState,
  setUiMode,
  visibleWorkspaces,
  workspaceLabelKey,
} from "../../ark_studio/web/js/ui-mode.js";
import { STARTER_PROMPTS } from "../../ark_studio/web/js/starter-prompts.js";

function memStorage() {
  const m = new Map();
  return {
    getItem: (k) => (m.has(k) ? m.get(k) : null),
    setItem: (k, v) => { m.set(k, String(v)); },
  };
}

test("ui-mode defaults to simple, persists simple/full per user, and filters workspaces in simple mode", () => {
  const st = memStorage();
  assert.equal(normalizeUiMode("invalid"), "simple");
  assert.equal(hasChosenUiMode("alice", st), false);
  assert.equal(getUiMode("alice", st), "simple");
  assert.equal(isSimpleMode("alice", st), true);

  setUiMode("full", "alice", st);
  assert.equal(hasChosenUiMode("alice", st), true);
  assert.equal(getUiMode("alice", st), "full");
  assert.equal(isSimpleMode("alice", st), false);
  assert.equal(getUiMode("bob", st), "simple");

  setUiMode("simple", "alice", st);
  assert.equal(getUiMode("alice", st), "simple");
  assert.equal(isSimpleMode("alice", st), true);

  const ws = [
    ["home", "nav.home"],
    ["research", "nav.research"],
    ["map", "nav.map"],
    ["execute", "nav.execute"],
    ["output", "nav.output"],
    ["editor", "nav.editor"],
  ];
  assert.deepEqual(visibleWorkspaces(ws, "simple").map((x) => x[0]), ["home", "map", "execute"]);
  assert.equal(workspaceLabelKey("execute", "simple", "nav.execute"), "nav.sessions");
  assert.equal(workspaceLabelKey("execute", "full", "nav.execute"), "nav.execute");
  assert.deepEqual(visibleWorkspaces(ws, "full").map((x) => x[0]), ["home", "research", "map", "execute", "output", "editor"]);
});

test("onboardingLoopState tracks copy -> approve -> start across simple and full modes", () => {
  const s0 = onboardingLoopState({});
  assert.equal(s0.nextStep, "copy");
  assert.equal(s0.completed, 0);

  const s1 = onboardingLoopState({ copied: true });
  assert.equal(s1.nextStep, "approve");
  assert.equal(s1.steps[0].done, true);
  assert.equal(s1.steps[1].active, true);
  assert.equal(s1.waitingApproval, false);

  const s2 = onboardingLoopState({
    copied: true,
    needsConfirm: true,
    setupState: { layers: { project: { state: "proposed" } } },
  });
  assert.equal(s2.waitingApproval, true);
  assert.equal(s2.steps[1].waiting, true);
  assert.equal(s2.nextStep, "approve");

  const s3 = onboardingLoopState({
    setupState: { layers: { project: { state: "confirmed" } } },
    agentConnected: true,
  });
  assert.equal(s3.allDone, true);
  assert.equal(s3.completed, 3);
  assert.equal(s3.nextStep, "done");
});

test("Set up this project prompt & description advertise existing third-party project import (EN + ZH)", () => {
  const setup = STARTER_PROMPTS.find((p) => p.id === "setup");
  assert.ok(setup);
  assert.match(setup.desc.zh, /第三方工程/);
  assert.match(setup.desc.en, /non-ARK project/i);
  const zhBody = setup.sections.setup.map((x) => x.zh).join("\n");
  const enBody = setup.sections.setup.map((x) => x.en).join("\n");
  assert.match(zhBody, /第三方工程/);
  assert.match(enBody, /non-ARK project/i);
});
