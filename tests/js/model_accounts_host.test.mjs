// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/model_accounts_host.test.mjs
// T-0586 (D-0390): the server's own sign-in of an agent is an account entry;
// there is no "server" choice for those agents and no server-wide default.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function load(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: name });
  await module.link(() => { throw new Error(`${name} must stay dependency-free`); });
  await module.evaluate();
  return module.namespace;
}

const M = await load("model-accounts-model.js");
const t = (key, vars = {}) => `${key}${Object.keys(vars).length ? JSON.stringify(vars) : ""}`;

const options = [
  { id: "ma_own", label: "Mine", ready: true, method: "api_key" },
  { id: "ma_off", label: "Off", ready: false, method: "subscription" },
];

test("agents that only take a key keep the server choice", () => {
  const preset = { account_options: options, default_account: "" };
  assert.equal(M.serverSetupAllowed(preset), true);
  assert.equal(M.serverSetupAllowed({ ...preset, account_server_allowed: true }), true);
  assert.deepEqual(M.accountChoices(preset, t)[0], { value: "server", disabled: false, label: "model_accounts.option.server" });
  assert.equal(M.initialAccount(preset), "server");
});

test("without the server choice the dialog offers and starts with accounts only", () => {
  const preset = { account_options: options, default_account: "server", account_server_allowed: false };
  assert.equal(M.serverSetupAllowed(preset), false);
  const rows = M.accountChoices(preset, t);
  assert.deepEqual(rows.map((r) => r.value), ["ma_own", "ma_off"]);
  assert.equal(rows[1].disabled, true);
  assert.equal(M.initialAccount(preset, { prefill: "server", remembered: "server" }), "ma_own");
  assert.equal(M.initialAccount(preset, { remembered: "ma_own" }), "ma_own");
  // No ready account: the first one, whose start says to sign it in.
  assert.equal(M.initialAccount({ account_options: [options[1]], account_server_allowed: false }), "ma_off");
  // The composer keeps "follow policy" first.
  const composer = M.composerAccountChoices(preset, t);
  assert.equal(composer[0].value, "");
  assert.deepEqual(composer.slice(1).map((r) => r.value), ["ma_own", "ma_off"]);
});

test("host harnesses have no server setup row; their entry is an account", () => {
  assert.deepEqual(M.HOST_HARNESSES, ["codex", "claude", "gemini", "antigravity", "opencode"]);
  assert.equal(M.serverSetupRow("codex"), false);
  assert.equal(M.serverSetupRow("dsh"), true);
  assert.equal(M.serverSetupRow("cursor"), true);
  const groups = M.harnessGroups({ harnesses: ["codex", "dsh"], server_defaults: { codex: "ma_h" },
    accounts: [{ id: "ma_r", harness: "codex" }, { id: "ma_h", harness: "codex", host: true }] });
  assert.deepEqual(groups.map((g) => [g.harness, g.hostId, g.serverRow, g.defaultId]),
    [["codex", "ma_h", false, ""], ["dsh", "", true, ""]]);
});

test("accounts are listed by scope, the server sign-in first", () => {
  const out = M.scopeGroups([
    { id: "p1", scope: "personal" }, { id: "s1" }, { id: "h1", scope: "server", host: true },
    { id: "j1", scope: "project" }, { id: "x", scope: "bogus" }, null,
  ]);
  assert.deepEqual(out.map((g) => [g.scope, g.accounts.map((a) => a.id)]),
    [["server", ["h1", "s1", "x"]], ["project", ["j1"]], ["personal", ["p1"]]]);
  assert.deepEqual(M.scopeGroups([{ id: "p", scope: "personal" }]).map((g) => g.scope), ["personal"]);
  assert.deepEqual(M.scopeGroups(undefined), []);
});

test("the host access setting is gone; owner choices stay for Make personal", () => {
  assert.equal(M.HOST_MODES, undefined);
  assert.equal(M.hostAccessLabel, undefined);
  assert.equal(M.hostAccessRequest, undefined);
  assert.deepEqual(M.ownerChoices({ users: [
    { id: "usr_2", username: "zed", name: "zed" }, { id: "usr_1", username: "masteryip", name: "Raymon" }, { username: "noid" },
  ] }), [{ value: "usr_1", label: "Raymon (masteryip)" }, { value: "usr_2", label: "zed" }]);
  assert.deepEqual(M.ownerChoices({}), []);
});