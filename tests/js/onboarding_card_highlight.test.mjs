// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-0979: highlighting Home "Connect your agent" starter
// cards when ARK server/dependencies are not ready or a project has never been configured.

import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import { starterCardHighlight } from "../../ark_studio/web/js/setup-health-model.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const read = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

test("T-0979: ark-config card highlights warn when required checks fail, accent when only recommended fail, null when ready", () => {
  const unready = {
    ready: false,
    checks: [{ id: "agent_cli", ok: false, level: "required" }],
    not_ready: ["agent_cli"],
  };
  assert.deepEqual(starterCardHighlight("ark-config", { arkStatus: unready }), {
    kind: "ark-config",
    tone: "warn",
    badgeKey: "start.badge.needs_setup",
    failing: 1,
  });

  const recommendedOnly = {
    ready: true,
    checks: [{ id: "assistant_key", ok: false, level: "recommended" }],
    not_ready: ["assistant_key"],
  };
  assert.deepEqual(starterCardHighlight("ark-config", { arkStatus: recommendedOnly }), {
    kind: "ark-config",
    tone: "accent",
    badgeKey: "start.badge.needs_setup",
    failing: 1,
  });

  const allReady = {
    ready: true,
    checks: [{ id: "agent_cli", ok: true, level: "required" }],
    not_ready: ["project_setup"], // project_setup belongs to the project card, not machine
  };
  assert.equal(starterCardHighlight("ark-config", { arkStatus: allReady }), null);
  assert.equal(starterCardHighlight("ark-config", { arkStatus: null }), null);
  assert.equal(starterCardHighlight("ark-config", { arkStatus: unready, isDemo: true }), null);
});

test("T-0979: setup card highlights only when project has never been configured (unset without prior confirmation)", () => {
  // Brand-new project: state=unset, no confirmation -> highlight
  assert.deepEqual(
    starterCardHighlight("setup", { setupState: { layers: { project: { state: "unset" } } } }),
    {
      kind: "setup",
      tone: "accent",
      badgeKey: "start.badge.never_configured",
      failing: 0,
    },
  );
  // Minimal payload without layers wrapper
  assert.deepEqual(
    starterCardHighlight("setup", { setupState: { state: "unset" } }),
    {
      kind: "setup",
      tone: "accent",
      badgeKey: "start.badge.never_configured",
      failing: 0,
    },
  );

  // Not yet loaded -> null (no flicker)
  assert.equal(starterCardHighlight("setup", { setupState: null }), null);
  // Demo project -> never highlight
  assert.equal(starterCardHighlight("setup", { setupState: { state: "unset" }, isDemo: true }), null);

  // Already has draft/proposed/confirmed/verified -> no longer "never configured"
  for (const state of ["draft", "proposed", "stale", "confirmed", "verified"]) {
    assert.equal(
      starterCardHighlight("setup", { setupState: { layers: { project: { state } } } }),
      null,
      `state=${state} should not highlight`,
    );
  }
  // Has prior confirmation metadata -> never highlight even if state string were unset
  assert.equal(
    starterCardHighlight("setup", {
      setupState: { layers: { project: { state: "unset", confirmation: { at: "2026-12-01T00:00:00Z" } } } },
    }),
    null,
  );
  assert.equal(
    starterCardHighlight("setup", {
      setupState: { layers: { project: { state: "unset", changes: { baseline: "confirmed" } } } },
    }),
    null,
  );

  // Unrelated prompt cards never highlight
  assert.equal(
    starterCardHighlight("team", {
      arkStatus: { ready: false, checks: [], not_ready: ["agent_cli"] },
      setupState: { state: "unset" },
    }),
    null,
  );
});

test("T-0979: static wiring in onboarding.js, app.css, and paired EN/ZH i18n keys", () => {
  const ob = read("ark_studio/web/js/views/onboarding.js");
  assert.match(ob, /starterCardHighlight/);
  assert.match(ob, /data-start-highlight/);
  assert.match(ob, /data-start-badge/);
  assert.match(ob, /renderStatus\(\);\s*renderCards\(\);/);

  const css = read("ark_studio/web/css/app.css");
  assert.match(css, /\.start-card\.is-highlighted\.is-highlight-accent/);
  assert.match(css, /\.start-card\.is-highlighted\.is-highlight-warn/);
  assert.match(css, /\.start-card-badge\.is-warn/);

  const en = read("ark_studio/web/js/i18n-en.js");
  const zh = read("ark_studio/web/js/i18n-zh.js");
  for (const key of ["start.badge.needs_setup", "start.badge.never_configured"]) {
    assert.ok(en.includes(`"${key}"`), `i18n-en missing ${key}`);
    assert.ok(zh.includes(`"${key}"`), `i18n-zh missing ${key}`);
  }
});
