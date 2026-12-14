// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

import {
  HARNESSES,
  ACCOUNT_SERVER,
  accountRequest,
  accountStatus,
  whoLine,
  defaultInCount,
  groupAccountsByHarness,
  effectiveResolutionEntries,
  effectiveResolutionText,
} from "../../ark_studio/web/js/model-accounts-model.js";
import {
  projectDefaultChoices,
  unboundServerAccounts,
  projectModelAccountsSectionVisibility,
} from "../../ark_studio/web/js/model-accounts-project-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { SERVER_EN } from "../../ark_studio/web/js/i18n_server.js";
import { SERVER_ZH } from "../../ark_studio/web/js/i18n_server_zh.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const readRepo = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

function makeT(dict) {
  return (key, vars = {}) => {
    const template = dict[key];
    if (template === undefined) return key;
    return String(template).replace(/\{(\w+)\}/g, (_, k) => (vars[k] !== undefined ? String(vars[k]) : `{${k}}`));
  };
}

const tEn = makeT(EN);
const tZh = makeT(ZH);

test("defaultInCount reads numeric default_in_count and falls back to default_in array", () => {
  assert.equal(defaultInCount({ default_in_count: 3 }), 3);
  assert.equal(defaultInCount({ default_in_count: 0, default_in: ["p1", "p2"] }), 2);
  assert.equal(defaultInCount({ default_in: ["p1"] }), 1);
  assert.equal(defaultInCount({}), 0);
  assert.equal(defaultInCount(null), 0);
});

test("groupAccountsByHarness orders by canonical harness list and appends unknown harnesses", () => {
  const accounts = [
    { id: "a1", harness: "gemini", label: "My Gemini" },
    { id: "a2", harness: "claude", label: "My Claude" },
    { id: "a3", harness: "custom", label: "Custom" },
    { id: "a4", harness: "claude", label: "Backup Claude" },
  ];
  const groups = groupAccountsByHarness(accounts, HARNESSES);
  assert.deepEqual(groups.map((g) => g.harness), ["claude", "gemini", "custom"]);
  assert.deepEqual(groups[0].accounts.map((a) => a.id), ["a2", "a4"]);

  const withEmpty = groupAccountsByHarness(accounts, ["codex", "claude"], { includeEmpty: true });
  assert.deepEqual(withEmpty.map((g) => g.harness), ["codex", "claude", "gemini", "custom"]);
  assert.deepEqual(withEmpty[0].accounts, []);
});

test("effectiveResolutionEntries and effectiveResolutionText render active, personal-override, server_env, and none in EN and ZH", () => {
  const resolution = {
    claude: { account_id: "ma_p1", label: "我的 Claude", scope: "personal", reason: "personal_default" },
    codex: { account_id: "ma_prj1", label: "Team Codex", scope: "project", reason: "project_default" },
    cursor: { account_id: "", label: "", scope: "server", reason: "server_env" },
    gemini: { account_id: "", label: "", scope: "", reason: "none" },
  };
  const entries = effectiveResolutionEntries(resolution, ["claude", "codex", "cursor", "gemini"], {
    projectDefaults: { claude: "ma_team1", codex: "ma_prj1" },
    projectChoices: [
      { id: "ma_team1", label: "团队账号", harness: "claude", scope: "project" },
      { id: "ma_prj1", label: "Team Codex", harness: "codex", scope: "project" },
    ],
  });
  assert.deepEqual(entries.map((e) => e.harness), ["claude", "codex", "cursor", "gemini"]);

  // Personal default overriding project default
  assert.equal(entries[0].overridesLabel, "团队账号");
  assert.equal(entries[0].overridesScope, "project");
  assert.equal(effectiveResolutionText(entries[0], tZh), "对你生效：我的 Claude（个人）覆盖 团队账号（项目）");
  assert.equal(effectiveResolutionText(entries[0], tEn), "Active for you: 我的 Claude (Personal) overrides 团队账号 (Project)");

  // Project default active directly
  assert.equal(effectiveResolutionText(entries[1], tEn), "Active for you: Team Codex (Project)");

  // Key-only server_env fallback
  assert.equal(entries[2].serverEnv, true);
  assert.equal(entries[2].configured, true);
  assert.equal(effectiveResolutionText(entries[2], tEn), `Active for you: ${EN["model_accounts.option.server"]} (Server)`);

  // No default configured
  assert.equal(entries[3].configured, false);
  assert.equal(effectiveResolutionText(entries[3], tEn), EN["model_accounts.effective.none"]);
  assert.equal(effectiveResolutionText(entries[3], tZh), ZH["model_accounts.effective.none"]);

  // Explicit backend overrides_label also respected, plus array form
  const fromArray = effectiveResolutionEntries([
    { harness: "claude", account_id: "ma_p1", label: "Mine", scope: "personal", overrides_label: "Shared", overrides_scope: "server" },
  ], ["claude"]);
  assert.equal(effectiveResolutionText(fromArray[0], tEn), "Active for you: Mine (Personal) overrides Shared (Server)");

  // D-0403: identical label across different pools still reports the override clearly
  const sameLabel = effectiveResolutionEntries({
    claude: { account_id: "ma_pers_same", label: "Shared-Key", scope: "personal", reason: "personal_default" },
  }, ["claude"], {
    projectDefaults: { claude: "ma_proj_same" },
    projectChoices: [{ id: "ma_proj_same", label: "Shared-Key", harness: "claude", scope: "project" }],
  });
  assert.equal(effectiveResolutionText(sameLabel[0], tZh), "对你生效：Shared-Key（个人）覆盖 Shared-Key（项目）");
  assert.equal(effectiveResolutionText(sameLabel[0], tEn), "Active for you: Shared-Key (Personal) overrides Shared-Key (Project)");

  // Personal overriding project's "server" default
  const overServer = effectiveResolutionEntries(
    { cursor: { account_id: "ma_cur1", label: "My Cursor", scope: "personal", reason: "personal_default" } },
    ["cursor"],
    { projectDefaults: { cursor: ACCOUNT_SERVER }, projectChoices: [] },
  );
  assert.equal(
    effectiveResolutionText(overServer[0], tEn),
    `Active for you: My Cursor (Personal) overrides ${EN["model_accounts.option.server"]} (Server)`,
  );
});

test("projectDefaultChoices merges project-owned and bound server pools and excludes personal accounts", () => {
  const data = {
    project_owned_accounts: [
      { id: "ma_proj1", label: "Shared Claude", harness: "claude", scope: "project" },
    ],
    bound_server_accounts: [
      { id: "ma_srv1", label: "Shared Claude", harness: "claude", scope: "server" }, // same label across pools allowed (D-0403)
    ],
    choices: [
      { id: "ma_srv1", label: "Shared Claude", harness: "claude", scope: "server" }, // deduped
      { id: "ma_per1", label: "My Personal", harness: "claude", scope: "personal" }, // excluded
      { id: "ma_srv2", label: "Codex Server", harness: "codex", scope: "server" },
    ],
  };
  const claudeChoices = projectDefaultChoices(data, "claude");
  assert.deepEqual(claudeChoices.map((c) => [c.id, c.scope]), [
    ["ma_proj1", "project"],
    ["ma_srv1", "server"],
  ]);
  const codexChoices = projectDefaultChoices(data, "codex");
  assert.deepEqual(codexChoices.map((c) => [c.id, c.scope]), [["ma_srv2", "server"]]);
});

test("unboundServerAccounts excludes already-bound server accounts from bind picker", () => {
  const data = {
    bound_server_accounts: [{ id: "ma_s1", label: "S1", harness: "claude", scope: "server" }],
    available_server_accounts: [
      { id: "ma_s1", label: "S1", harness: "claude", scope: "server", bound: true },
      { id: "ma_s2", label: "S2", harness: "claude", scope: "server", bound: false },
      { id: "ma_s3", label: "S3", harness: "codex", scope: "server", bound: true },
      { id: "ma_s4", label: "S4", harness: "codex", scope: "server" },
    ],
  };
  assert.deepEqual(unboundServerAccounts(data).map((a) => a.id), ["ma_s2", "ma_s4"]);

  // Graceful fallback when available_server_accounts is absent
  const fallback = unboundServerAccounts({
    project_accounts: [{ id: "ma_s1", harness: "claude" }],
    choices: [
      { id: "ma_s1", harness: "claude", scope: "server" },
      { id: "ma_s2", harness: "claude", scope: "server" },
      { id: "ma_p1", harness: "claude", scope: "project" },
    ],
  });
  assert.deepEqual(fallback.map((a) => a.id), ["ma_s2"]);
});

test("accountRequest supports sealed secretMode for Personal and Project-owned pools with OAuth and encrypted API keys", () => {
  // Creating a sealed API-key account requires api_key and omits server-only fields
  const missingKey = accountRequest({
    secretMode: "sealed",
    editing: false,
    label: "My Claude Relay",
    harness: "claude",
    method: "api_key",
    apiKey: "",
  });
  assert.equal(missingKey.error, "personal_model_accounts.key_required");

  const createdKey = accountRequest({
    secretMode: "sealed",
    editing: false,
    label: "My Claude Relay",
    harness: "claude",
    method: "api_key",
    apiKey: "sk-ant-test-1234",
    baseUrl: "https://relay.example.com",
    keyKind: "auth_token",
    proxy: "http://127.0.0.1:7890",
    models: "claude-sonnet-4-6\nclaude-opus-4-6",
    setDefault: true,
  });
  assert.equal(createdKey.error, undefined);
  assert.deepEqual(createdKey.body, {
    label: "My Claude Relay",
    harness: "claude",
    method: "api_key",
    api_key: "sk-ant-test-1234",
    base_url: "https://relay.example.com",
    key_kind: "auth_token",
    models: ["claude-sonnet-4-6", "claude-opus-4-6"],
    proxy: "http://127.0.0.1:7890",
    set_default: true,
  });
  assert.equal("all_members" in createdKey.body, false);
  assert.equal("key_env" in createdKey.body, false);

  // Editing an existing sealed API-key account allows keeping existing sealed key
  const editedKey = accountRequest({
    secretMode: "sealed",
    editing: true,
    label: "My Claude Relay",
    currentMethod: "api_key",
    apiKey: "",
    baseUrl: "https://relay2.example.com",
    setDefault: false,
  });
  assert.equal(editedKey.error, undefined);
  assert.equal("api_key" in editedKey.body, false);
  assert.equal(editedKey.body.base_url, "https://relay2.example.com");
  assert.equal(editedKey.body.set_default, false);

  // Creating a sealed OAuth subscription account works across personal and project pools
  const createdSub = accountRequest({
    secretMode: "sealed",
    editing: false,
    label: "Team Codex Sub",
    harness: "codex",
    method: "subscription",
    setDefault: true,
  });
  assert.equal(createdSub.error, undefined);
  assert.deepEqual(createdSub.body, {
    label: "Team Codex Sub",
    harness: "codex",
    method: "subscription",
    set_default: true,
  });
});

test("whoLine and accountStatus handle rich DTO fields from personal and project pools", () => {
  const sealedKey = { harness: "claude", method: "api_key", key_hint: "sk-ant-***9a1f", base_url: "https://relay.example.com", signed_in: true };
  assert.equal(accountStatus(sealedKey).ready, true);
  assert.match(whoLine(sealedKey, tEn), /sk-ant-\*\*\*9a1f/);
  assert.match(whoLine(sealedKey, tEn), /relay\.example\.com/);

  const oauthNoLoginObj = { harness: "codex", method: "subscription", signed_in: true, who: "alice@example.com · Plus" };
  assert.equal(accountStatus(oauthNoLoginObj).ready, true);
  assert.equal(whoLine(oauthNoLoginObj, tEn), "alice@example.com · Plus");

  const signedOutSub = { harness: "codex", method: "subscription", signed_in: false };
  assert.equal(accountStatus(signedOutSub).ready, false);
  assert.equal(accountStatus(signedOutSub).key, "model_accounts.login.signed_out");
});

test("D-0402 / D-0403 UI contracts, legacy retirement, and MODEL_ACCOUNT_REQUIRED error text", () => {
  // Server error path fixed in EN & ZH
  assert.match(SERVER_EN["server.error.MODEL_ACCOUNT_REQUIRED"], /Settings › Personal › My coding agents/);
  assert.match(SERVER_ZH["server.error.MODEL_ACCOUNT_REQUIRED"], /设置 › 个人 › 我的编码智能体/);

  // Admin server panel removed cross-scope "set as this project's default" action and uses read-only defaultInCountBadge
  const panelSrc = readRepo("ark_studio/web/js/model-accounts-panel.js");
  assert.doesNotMatch(panelSrc, /model_accounts\.project_default["']/, "Server panel must not offer cross-scope set-project-default menu action");
  assert.match(panelSrc, /defaultInCount\(account\)/);
  assert.match(panelSrc, /unboundServerAccounts\(data\)/);
  assert.match(panelSrc, /projectModelAccountsSectionVisibility\(data,\s*harnesses\)/);
  assert.match(panelSrc, /data-project-owned-accounts/);
  assert.match(panelSrc, /data-project-bound-accounts/);
  assert.match(panelSrc, /data-pools-independent-hint/);

  // Shared primitives module supports all three pool adapters & login terminal
  const managerSrc = readRepo("ark_studio/web/js/model-account-manager.js");
  assert.match(managerSrc, /export function serverPoolAdapter\(/);
  assert.match(managerSrc, /export function personalPoolAdapter\(/);
  assert.match(managerSrc, /export function projectOwnedPoolAdapter\(/);
  assert.match(managerSrc, /export function openLoginDialog\(/);
  assert.match(managerSrc, /export function openAccountForm\(/);
  assert.match(managerSrc, /export function accountRow\(/);
  assert.match(managerSrc, /export function defaultInCountBadge\(/);

  // Settings view: projectAgents is an ON/OFF toggle strip without inline env form; personalAgents folds CLI commands & offers legacy secret migration
  const settingsSrc = readRepo("ark_studio/web/js/views/settings.js");
  assert.match(settingsSrc, /data-project-agent-strip/);
  assert.match(settingsSrc, /data-project-agent-toggle/);
  assert.match(settingsSrc, /data-project-agents-legacy-env/);
  assert.match(settingsSrc, /personal-cli-commands/);
  assert.match(settingsSrc, /data-legacy-personal-secrets-notice/);
  assert.doesNotMatch(settingsSrc, /data-agent-secret/, "Duplicate API key input removed from personalAgentsPanel");

  // Service worker precaches new module
  const swSrc = readRepo("ark_studio/web/sw.js");
  assert.match(swSrc, /\.\/js\/model-account-manager\.js/);

  // Android parity: SettingsAgentSections + SettingsModelAccountsSection no longer read removed server_defaults key
  const androidAgentSrc = readRepo("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/SettingsAgentSections.java");
  const androidModelAccountsSrc = readRepo("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/SettingsModelAccountsSection.java");
  assert.doesNotMatch(androidAgentSrc, /"server_defaults"/);
  assert.doesNotMatch(androidModelAccountsSrc, /"server_defaults"/);
  assert.match(androidModelAccountsSrc, /"bound_server_accounts"/);
  assert.match(androidModelAccountsSrc, /"project_owned_accounts"/);
  assert.match(androidModelAccountsSrc, /"effective_resolution"/);
});

test("bilingual EN and ZH i18n dictionaries maintain exact key parity", () => {
  const enKeys = new Set(Object.keys(EN));
  const zhKeys = new Set(Object.keys(ZH));
  const missingInZh = [...enKeys].filter((k) => !zhKeys.has(k));
  const missingInEn = [...zhKeys].filter((k) => !enKeys.has(k));
  assert.deepEqual(missingInZh, [], `Keys missing in i18n-zh.js: ${missingInZh.join(", ")}`);
  assert.deepEqual(missingInEn, [], `Keys missing in i18n-en.js: ${missingInEn.join(", ")}`);

  const sEnKeys = new Set(Object.keys(SERVER_EN));
  const sZhKeys = new Set(Object.keys(SERVER_ZH));
  assert.deepEqual([...sEnKeys].filter((k) => !sZhKeys.has(k)), []);
  assert.deepEqual([...sZhKeys].filter((k) => !sEnKeys.has(k)), []);
});

test("T-0667 projectModelAccountsSectionVisibility hides empty defaults & bound server shells", () => {
  // 1. Completely empty project (single-user / no server shared accounts): both hidden
  assert.deepEqual(projectModelAccountsSectionVisibility({
    can_edit: true,
    bound_server_accounts: [],
    available_server_accounts: [],
    project_owned_accounts: [],
    defaults: {},
  }), { showProjectDefaults: false, showBoundServer: false });

  // 2. Unbound server shared account exists: admin sees bound section (+ bind picker), non-editor does not
  assert.deepEqual(projectModelAccountsSectionVisibility({
    can_edit: true,
    bound_server_accounts: [],
    available_server_accounts: [{ id: "ma_s1", label: "Team Claude", harness: "claude", scope: "server", bound: false }],
    project_owned_accounts: [],
    defaults: {},
  }), { showProjectDefaults: false, showBoundServer: true });
  assert.deepEqual(projectModelAccountsSectionVisibility({
    can_edit: false,
    bound_server_accounts: [],
    available_server_accounts: [{ id: "ma_s1", label: "Team Claude", harness: "claude", scope: "server", bound: false }],
    project_owned_accounts: [],
    defaults: {},
  }), { showProjectDefaults: false, showBoundServer: false });

  // 3. Bound server account exists: both project defaults and bound server sections show
  assert.deepEqual(projectModelAccountsSectionVisibility({
    can_edit: false,
    bound_server_accounts: [{ id: "ma_s1", label: "Team Claude", harness: "claude", scope: "server" }],
    available_server_accounts: [],
    project_owned_accounts: [],
    defaults: {},
  }), { showProjectDefaults: true, showBoundServer: true });

  // 4. Project-owned account exists (no server accounts): project defaults shows, bound server stays hidden
  assert.deepEqual(projectModelAccountsSectionVisibility({
    can_edit: true,
    bound_server_accounts: [],
    available_server_accounts: [],
    project_owned_accounts: [{ id: "ma_p1", label: "Proj Key", harness: "codex", scope: "project" }],
    defaults: {},
  }), { showProjectDefaults: true, showBoundServer: false });
});
