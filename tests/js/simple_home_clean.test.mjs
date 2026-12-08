// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { builtinPresetLayout, parseWorkbench } from "../../ark_studio/web/js/workbench-model.js";
import { loadSimpleFeedLayout } from "../../ark_studio/web/js/feed/feed-storage.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

test("T-0487: fresh install defaults to reading feed with both left and right sidebars collapsed", () => {
  const fresh = parseWorkbench(null, {});
  const def = builtinPresetLayout("default");
  assert.deepEqual(fresh, def);
  assert.equal(fresh.containers.left.visible, false);
  assert.equal(fresh.containers.right.visible, false);
  assert.equal(fresh.containers.bottom.visible, false);

  const emptyStorage = { getItem: () => null };
  assert.equal(loadSimpleFeedLayout(emptyStorage), "reading");

  const overviewSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/overview.js"), "utf8");
  const myboardSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/myboard.js"), "utf8");
  assert.match(overviewSrc, /defaultLayout:\s*"reading"/);
  assert.match(myboardSrc, /defaultLayout:\s*"reading"/);
});

test("T-0488 / D-0292: startPanel uses streamlined header in both Simple and Full modes (Full keeps only Preview button)", () => {
  const onboardingSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/onboarding.js"), "utf8");
  const overviewSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/overview.js"), "utf8");
  const connectSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/agent-connect.js"), "utf8");

  assert.match(onboardingSrc, /simpleMode\s*=\s*false/);
  assert.match(onboardingSrc, /connectionStatus\(ctx,\s*\{\s*compact:\s*true\s*\}\)/);
  assert.doesNotMatch(onboardingSrc, /agentMessageButton/);
  assert.doesNotMatch(onboardingSrc, /data-start-toggle/);
  assert.match(onboardingSrc, /moreHeadSlot\.appendChild\(moreBtn\)/);
  assert.match(onboardingSrc, /simpleMode\s*\?\s*null\s*:\s*h\("button",[^)]*start-preview-btn/);
  assert.match(onboardingSrc, /if\s*\(!confirm\)\s*return;/);

  assert.match(connectSrc, /home\.connect\.compact_connected/);

  assert.match(overviewSrc, /startPanel\(ctx,\s*\{[^}]*simpleMode:\s*true/);
  assert.match(overviewSrc, /heroCard\(ctx,\s*ov,\s*\{[^}]*simpleMode:\s*true[^}]*pulseOpen/);
  assert.match(overviewSrc, /data-hero-pulse-toggle/);
  assert.match(overviewSrc, /hero-pulse-btn icon-only/);
  assert.match(overviewSrc, /pulseEl\.hidden\s*=\s*!pulseOpen/);
  assert.match(overviewSrc, /host\.hidden \|\| host\.parentElement\?\.classList\.contains\("is-single"\)\) next\.hidden = true/);

  const appCssSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/css/app.css"), "utf8");
  assert.match(appCssSrc, /\.ov-cmd\[hidden\],\.ov-top\.is-single>\.ov-cmd\.is-summary\{display:none\}/);
});

test("T-0512: Home defaults to collapsed left/right sidebars (immersive) and keeps collapsible/closable checklist in Simple Mode", () => {
  const appSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/app.js"), "utf8");
  const overviewSrc = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/overview.js"), "utf8");
  assert.match(appSrc, /setImmersiveMode\(S\.tab === "myboard" \|\| S\.tab === "home" \|\| onboardingLocked\)/);
  assert.match(overviewSrc, /starter,\s*checklistPanel\(ctx,\s*ov\)/);
  assert.match(overviewSrc, /data-checklist-toggle/);
  assert.match(overviewSrc, /ov-checklist-close/);
});
