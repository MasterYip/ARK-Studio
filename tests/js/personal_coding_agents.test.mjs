// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  SETTINGS_TABS,
  SIMPLE_SETTINGS_TAB_IDS,
  sectionScope,
  settingsTarget,
  visibleScopes,
} from "../../ark_studio/web/js/settings-tabs.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const readRepo = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

test("personalAgents is a top-level Personal tab available without an open project", () => {
  const tab = SETTINGS_TABS.find((item) => item.id === "personalAgents");
  assert.ok(tab, "personalAgents tab exists");
  assert.equal(tab.scope, "personal");
  assert.deepEqual(tab.sections, ["personalAgents", "sessionDefaults", "assistant", "assistantTaskBudget", "autoApproval", "personalAgentRules"]);
  assert.equal(sectionScope("personalAgents"), "personal");
  assert.equal(sectionScope("assistant"), "personal");
  assert.equal(sectionScope("sessionDefaults"), "personal");
  assert.equal(sectionScope("localWorker"), "device");
  assert.equal(sectionScope("personalAgentRules"), "personal");
  assert.equal(SIMPLE_SETTINGS_TAB_IDS.has("personalAgents"), true);

  // Available even when hasProject is false.
  const scopesNoProject = visibleScopes({ hasProject: false, orgAdmin: false });
  assert.ok(scopesNoProject.includes("personal"));
  assert.ok(!scopesNoProject.includes("project"));

  // Deep link resolves directly to the top-level Personal tab.
  assert.deepEqual(settingsTarget("personalAgents"), {
    tab: "personalAgents",
    section: "",
    view: "",
    scope: "personal",
  });

  // Project › Agents no longer hides personal sections behind a project-only Just me view.
  const projectAgentsTab = SETTINGS_TABS.find((item) => item.id === "agents");
  assert.ok(projectAgentsTab);
  assert.ok(!projectAgentsTab.sections.includes("personalAgents"));
  assert.equal(projectAgentsTab.mine, undefined);
});

test("settings.js does not restrict personalAgents to projectOnly and removes Linux account assignment UI", () => {
  const settingsSrc = readRepo("ark_studio/web/js/views/settings.js");
  assert.doesNotMatch(settingsSrc, /personalAgents\s*:\s*projectOnly\(/,
    "personalAgents must not be wrapped in projectOnly");
  assert.match(settingsSrc, /personalAgents\s*:\s*\[\s*personalModelAccountsPanel\(ctx\)\s*,\s*personalAgentsPanel\s*\]/,
    "personalAgents should mount personalModelAccountsPanel and personalAgentsPanel globally");

  // Linux account assignment panel removed from Profile/Project settings.
  assert.doesNotMatch(settingsSrc, /settings\.linux_account/,
    "settings.js must not render the Linux account assignment panel");
  assert.doesNotMatch(settingsSrc, /\blinuxPanel\b/,
    "linuxPanel must be removed from settings.js");
});

test("admin panel no longer exposes agent-session Linux account assignment", () => {
  const adminSrc = readRepo("ark_studio/web/js/admin-panel.js");
  assert.doesNotMatch(adminSrc, /data-admin-isolation|data-session-isolation|assignLinuxAccount/,
    "agent-session Linux isolation/assignment UI was removed");
});

test("personal-model-accounts-panel.js wires /api/personal/model-accounts and is precached in sw.js", () => {
  const panelSrc = readRepo("ark_studio/web/js/personal-model-accounts-panel.js");
  assert.match(panelSrc, /\/api\/personal\/model-accounts/);
  assert.match(panelSrc, /method:\s*"POST"/);
  assert.match(panelSrc, /method:\s*"PATCH"/);
  assert.match(panelSrc, /method:\s*"DELETE"/);
  assert.match(panelSrc, /\baccountRow\(/,
    "personal panel should reuse shared accountRow from model-account-manager.js (T-0590)");

  const managerSrc = readRepo("ark_studio/web/js/model-account-manager.js");
  assert.match(managerSrc, /\bwhoLine\(\{\s*\.\.\.account,\s*harness\s*\},\s*t\)/,
    "shared accountRow should render email + provider details via whoLine (T-0587/T-0590)");

  const swSrc = readRepo("ark_studio/web/sw.js");
  assert.match(swSrc, /\.\/js\/personal-model-accounts-panel\.js/);
  assert.match(swSrc, /\.\/js\/model-account-manager\.js/);
});
