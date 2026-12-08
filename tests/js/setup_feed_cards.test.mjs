// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/setup_feed_cards.test.mjs
// Covers T-0330: setup confirmation cards in Reading & Waterfall feeds,
// cross-project openSetupReview targeting, simplified draft -> confirm UX,
// and symmetric EN/ZH i18n keys.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { onboardingLoopState } from "../../ark_studio/web/js/ui-mode.js";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const WEB_JS = path.resolve(HERE, "../../ark_studio/web/js");

test("T-0330: i18n-en.js and i18n-zh.js have identical setup & feed keys", () => {
  const enKeys = Object.keys(EN).sort();
  const zhKeys = Object.keys(ZH).sort();
  const missingInZh = enKeys.filter((k) => !(k in ZH));
  const missingInEn = zhKeys.filter((k) => !(k in EN));
  assert.deepEqual(missingInZh, [], `Keys missing in i18n-zh.js: ${missingInZh.join(", ")}`);
  assert.deepEqual(missingInEn, [], `Keys missing in i18n-en.js: ${missingInEn.join(", ")}`);
  for (const key of [
    "mb.badge.setup",
    "setupres.waiting_admin",
    "simple_feed.kind.setup",
    "simple_feed.setup.title_project",
    "simple_feed.setup.title_user",
    "simple_feed.setup.title_both",
  ]) {
    assert.ok(EN[key] && ZH[key], `Expected non-empty translation for ${key}`);
  }
});

test("T-0330: onboardingLoopState treats valid draft and stale setup layers as ready for approval", () => {
  const draft = onboardingLoopState({
    setupState: { layers: { project: { state: "draft", valid: true } } },
  });
  assert.equal(draft.waitingApproval, true);
  assert.equal(draft.steps[0].done, true);
  assert.equal(draft.steps[1].active, true);
  assert.equal(draft.steps[1].waiting, true);

  const stale = onboardingLoopState({
    setupState: { layers: { project: { state: "confirmed" }, user: { state: "stale", valid: true } } },
  });
  assert.equal(stale.waitingApproval, true);

  const invalid = onboardingLoopState({
    setupState: { layers: { project: { state: "draft", valid: false } } },
  });
  assert.equal(invalid.waitingApproval, false);
});

test("T-0330: simple-home.js renders Reading & Waterfall setup cards and opens cross-project openSetupReview", () => {
  const src = readFileSync(path.join(WEB_JS, "views/simple-home.js"), "utf8");
  assert.match(src, /import\s+\{\s*openSetupReview\s*\}\s+from\s+["']\.\/setup-resources\.js["']/);
  assert.match(src, /item\.targetKind\s*===\s*["']setup["']/);
  assert.match(src, /data-sf-target["']?\s*:\s*["']setup["']/);
  assert.match(src, /openSetupReview\s*\(\s*state\s*,[\s\S]*?\{\s*projectId:\s*pid\s*\}\s*\)/);
  assert.match(src, /action:\s*["']setup-review["']/);
  assert.match(src, /let\s+openingSetup\s*=\s*false[\s\S]*finally\s*\{\s*openingSetup\s*=\s*false;/);
  assert.match(src, /if\s*\(!externalBoard\)\s*loadFeed\(false\);/);
  assert.doesNotMatch(src, /if\s*\(!isLocal\s*&&\s*!externalBoard\)\s*loadFeed\(false\);/);
  const openItemIdx = src.indexOf("const openItem = async (item) => {");
  const openItemBlock = src.slice(openItemIdx, openItemIdx + 3500);
  assert.doesNotMatch(openItemBlock, /\bmkBtn\s*\(/, "dead mkBtn block removed from openItem()");
});

test("T-0330: setup-resources.js removes redundant propose buttons and routes cross-project openSetupReview through projectApi", () => {
  const src = readFileSync(path.join(WEB_JS, "views/setup-resources.js"), "utf8");
  assert.match(src, /import\s+\{\s*api,\s*projectApi\s*\}\s+from\s+["']\.\.\/api\.js["']/);
  assert.match(src, /export\s+function\s+openSetupReview\s*\(\s*initialState,\s*reload,\s*\{\s*projectId\s*=\s*["']["'],\s*setupApi\s*=\s*null\s*\}\s*=\s*\{\}\s*\)/);
  assert.match(src, /const\s+targetApi\s*=\s*setupApi\s*\|\|\s*\(projectId\s*\?\s*projectApi\(projectId\)\s*:\s*api\)/);
  assert.match(src, /targetApi\.setupConfirm/);
  assert.match(src, /targetApi\.setupState/);
  assert.doesNotMatch(src, /api\.setupAction\(["']propose["']/, "redundant Propose buttons removed from UI");
  assert.match(src, /setupres\.waiting_admin/);
});

test("T-0330: api.js projectApi exposes setupState, setupConfirm, and setupAction", () => {
  const src = readFileSync(path.join(WEB_JS, "api.js"), "utf8");
  const idx = src.indexOf("export function projectApi(project)");
  assert.ok(idx >= 0);
  const end = src.indexOf("\n}", idx);
  const block = src.slice(idx, end > idx ? end + 2 : idx + 2600);
  assert.match(block, /setupState:\s*\(\)\s*=>\s*call\(["']\/api\/skills\/setup\/state["']\)/);
  assert.match(block, /setupConfirm:\s*\(body\)\s*=>\s*call\(["']\/api\/skills\/setup\/confirm["']/);
  assert.match(block, /setupAction:\s*\(action,\s*body\s*=\s*\{\}\)\s*=>\s*call\(`\/api\/skills\/setup\//);
});

test("T-0330: board-ui.js handles setup confirmation cards without broken unit actions", () => {
  const src = readFileSync(path.join(WEB_JS, "board-ui.js"), "utf8");
  assert.match(src, /import\s+\{\s*openSetupReview\s*\}\s+from\s+["']\.\/views\/setup-resources\.js["']/);
  assert.match(src, /const\s+isSetup\s*=\s*item\.kind\s*===\s*["']setup["']/);
  assert.match(src, /mb\.badge\.setup/);
  assert.match(src, /openSetupReview\s*\(\s*state\s*,[\s\S]*?\{\s*projectId:\s*pid\s*\}\s*\)/);
  assert.match(src, /let\s+openingSetup\s*=\s*false[\s\S]*finally\s*\{\s*openingSetup\s*=\s*false;/);
  assert.match(src, /finally\s*\{\s*if\s*\(btn\)\s*btn\.disabled\s*=\s*false;\s*\}/);
});
