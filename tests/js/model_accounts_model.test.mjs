// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/model_accounts_model.test.mjs
// Model accounts (D-0064): login lines without secrets, the Run dialog's
// account choice, the usage-limit prompt, the add/edit request body and the
// usage-limit lines.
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

test("login lines name the account or the key variable, never a value", () => {
  assert.equal(M.loginSummary({ state: "signed_in", email: "a@example.com", plan: "plus" }, { t }),
    'model_accounts.login.signed_in_as{"who":"a@example.com"} · plus');
  assert.equal(M.loginSummary({ state: "signed_out" }, { t }), "model_accounts.login.signed_out");
  assert.equal(M.loginSummary({ state: "key_set", key_env: "RELAY_KEY", key_set: true, base_url: "https://relay.example/v1" },
    { t, method: "api_key" }), 'model_accounts.login.key_set{"name":"RELAY_KEY"} · https://relay.example/v1');
  assert.equal(M.loginSummary({ state: "key_missing", key_env: "RELAY_KEY", key_set: false }, { t, method: "api_key" }),
    'model_accounts.login.key_missing{"name":"RELAY_KEY"}');
  assert.equal(M.loginSummary({ state: "signed_in", method: "api_key" }, { t }), "model_accounts.login.signed_in_key");
  assert.equal(M.loginSummary({ state: "expired" }, { t }), "model_accounts.login.expired");
  assert.ok(M.loginReady({ ready: true }));
  assert.ok(!M.loginReady({ state: "key_missing" }));
});

test("the Run dialog offers the server's setup and the usable accounts", () => {
  const preset = { id: "codex", default_account: "ma_b", account_options: [
    { id: "ma_a", label: "Team", ready: true, email: "t@example.com" },
    { id: "ma_b", label: "Relay", ready: true },
    { id: "ma_c", label: "Off", ready: false, reason: "signed_out" },
  ] };
  const rows = M.accountChoices(preset, t);
  assert.deepEqual(rows.map((r) => r.value), ["server", "ma_a", "ma_b", "ma_c"]);
  assert.equal(rows[1].label, "Team — t@example.com");
  assert.equal(rows[3].disabled, true);
  assert.equal(rows[3].label, 'model_accounts.option.signed_out{"label":"Off"}');
  assert.deepEqual(M.accountChoices({ account_options: [] }, t), []);
  // Prefill, then remembered, then the project default; never an unusable one.
  assert.equal(M.initialAccount(preset), "ma_b");
  assert.equal(M.initialAccount(preset, { remembered: "ma_a" }), "ma_a");
  assert.equal(M.initialAccount(preset, { prefill: "server", remembered: "ma_a" }), "server");
  assert.equal(M.initialAccount(preset, { remembered: "ma_c" }), "ma_b");
  assert.equal(M.initialAccount({ ...preset, default_account: "" }, { remembered: "gone" }), "server");
  assert.equal(M.initialAccount({}), "");
});

test("a session that ran out of usage is offered the other usable accounts", () => {
  const preset = { account_options: [{ id: "ma_a", ready: true }, { id: "ma_b", ready: true }, { id: "ma_c", ready: false }] };
  assert.deepEqual(M.alternativeAccounts({ quota_exhausted: true, model_account: "ma_a" }, preset).map((a) => a.id), ["ma_b"]);
  assert.deepEqual(M.alternativeAccounts({ quota_exhausted: false, model_account: "ma_a" }, preset), []);
  assert.deepEqual(M.alternativeAccounts({ quota_exhausted: true, model_account: "" }, preset).map((a) => a.id), ["ma_a", "ma_b"]);
});

test("the request body carries names, never key values, and checks its fields", () => {
  assert.deepEqual(M.accountRequest({ label: "" }), { error: "model_accounts.form.label_required" });
  assert.deepEqual(M.accountRequest({ label: "K", method: "api_key", keyEnv: "sk-abc123" }), { error: "model_accounts.form.key_env_invalid" });
  assert.deepEqual(M.accountRequest({ label: "K", method: "api_key", keyEnv: "RELAY_KEY", baseUrl: "ftp://x" }),
    { error: "model_accounts.form.base_url_invalid" });
  assert.deepEqual(M.accountRequest({ label: "K", method: "subscription", proxy: "http://user:pw@host:1" }),
    { error: "model_accounts.form.proxy_invalid" });
  const ok = M.accountRequest({ label: " Relay ", harness: "codex", method: "api_key", keyEnv: "RELAY_KEY",
    baseUrl: "https://relay.example/v1", allMembers: false, members: "ann, bob\nann", allProjects: true, projects: ["p1"], proxy: "" });
  assert.deepEqual(ok.body, { label: "Relay", harness: "codex", method: "api_key", key_env: "RELAY_KEY",
    base_url: "https://relay.example/v1", proxy: "", all_members: false, members: ["ann", "bob"], all_projects: true, projects: [] });
  const imported = M.accountRequest({ label: "Second", harness: "codex", method: "subscription", configDir: "~/.codex-team",
    allMembers: true, allProjects: false, projects: ["p1", ""], proxy: "direct" });
  assert.equal(imported.body.config_dir, "~/.codex-team");
  assert.equal(imported.body.proxy, "direct");
  assert.deepEqual(imported.body.projects, ["p1"]);
  assert.equal(imported.body.key_env, undefined);
});

test("usage limits and token counts read well", () => {
  assert.equal(M.formatTokens(0), "0");
  assert.equal(M.formatTokens(12345), "12.3k");
  assert.equal(M.formatTokens(4_000_000), "4M");
  assert.equal(M.windowLabel(300), "5h");
  assert.equal(M.windowLabel(10080), "7d");
  assert.equal(M.windowLabel(45), "45m");
  const lines = M.rateLimitLines({ status: "allowed", windows: [
    { name: "primary", used_percent: 41.6, window_minutes: 300, resets_at: "2026-11-30T12:00:00Z" },
    { name: "seven_day", used_percent: 3 },
  ] }, { t, when: (iso) => iso.slice(11, 16) });
  assert.deepEqual(lines, ['5h · model_accounts.limits.used{"pct":42} · model_accounts.limits.resets{"time":"12:00"}',
    'seven day · model_accounts.limits.used{"pct":3}']);
  assert.equal(M.rateLimitLines({ status: "rejected", windows: [] }, { t }).length, 1);
  assert.deepEqual(M.rateLimitLines(null, { t }), []);
});

test("access lines name members and projects", () => {
  assert.equal(M.accessSummary({ all_members: true, all_projects: true }, { t }),
    'model_accounts.access.line{"members":"model_accounts.access.all_members","projects":"model_accounts.access.all_projects"}');
  assert.equal(M.accessSummary({ members: ["ann"], projects: ["p1"] }, { t, projectName: () => "Paper" }),
    'model_accounts.access.line{"members":"ann","projects":"Paper"}');
});

test("a folder whose CLI uses a stored key is an API-key login with its relay", () => {
  const folder = { id: "ma_f", harness: "codex", method: "subscription", config_dir: "/home/u/.codex-accounts/relay",
    kind: "api_key", login: { state: "signed_in", method: "api_key", kind: "api_key", base_url: "https://relay.example/v1", provider: "Relay" } };
  assert.equal(M.accountKind(folder), "api_key");
  assert.equal(M.whoLine(folder, t), "model_accounts.who.stored_key · relay.example");
  // Without a server-sent kind the login method still decides.
  assert.equal(M.accountKind({ harness: "codex", method: "subscription", login: { state: "signed_in", method: "api_key" } }), "api_key");
  assert.equal(M.accountKind({ harness: "codex", method: "subscription", login: { state: "signed_in", method: "chatgpt" } }), "chatgpt");
  assert.equal(M.accountKind({ harness: "claude", method: "subscription" }), "claude_ai");
  assert.equal(M.accountKind({ harness: "codex", login: { state: "signed_out" } }), "");
  const env = { harness: "codex", method: "api_key", key_env: "RELAY_KEY", login: { state: "key_missing", key_set: false } };
  assert.equal(M.whoLine(env, t), 'model_accounts.who.key_unset{"name":"RELAY_KEY"} · model_accounts.who.official_api');
  const chatgpt = { harness: "codex", method: "subscription", login: { state: "signed_in", email: "a@example.com", plan: "plus" } };
  assert.equal(M.whoLine(chatgpt, t), "a@example.com · plus");
  assert.equal(M.hostOf("https://user@relay.example:8443/v1?x=1"), "relay.example:8443");
  assert.equal(M.hostOf(""), "");
  assert.deepEqual(M.accountStatus({ login: { state: "key_missing" } }), { ready: false, key: "model_accounts.status.key_missing" });
  assert.deepEqual(M.accountStatus({ login: { ready: true } }), { ready: true, key: "model_accounts.ready" });
});

test("the Run dialog labels say what each account signs in with", () => {
  const rows = M.accountChoices({ account_options: [
    { id: "ma_a", label: "Team", ready: true, kind: "chatgpt", email: "t@example.com" },
    { id: "ma_b", label: "Relay", ready: true, kind: "api_key", base_url: "https://relay.example/v1" },
  ] }, t);
  assert.equal(rows[1].label, "Team — model_accounts.kind_short.chatgpt · t@example.com");
  assert.equal(rows[2].label, "Relay — model_accounts.kind_short.api_key · relay.example");
});

test("accounts are grouped under their harness, with no server-wide default", () => {
  const groups = M.harnessGroups({ harnesses: ["codex", "claude"], server_defaults: { codex: "ma_b", claude: "gone" },
    default_setup: [{ harness: "codex", config_dir: "~/.codex" }],
    accounts: [{ id: "ma_a", harness: "claude" }, { id: "ma_b", harness: "codex" }] });
  assert.deepEqual(groups.map((g) => [g.harness, g.accounts.map((a) => a.id), g.defaultId, g.setup.config_dir || ""]),
    [["codex", ["ma_b"], "", "~/.codex"], ["claude", ["ma_a"], "", ""]]);
  assert.deepEqual(M.harnessGroups({}).map((g) => g.harness), ["codex", "claude", "gemini", "antigravity", "opencode", "cursor", "dsh"]);
});

test("an existing folder needs its path and is sent as a subscription folder", () => {
  assert.deepEqual(M.accountRequest({ label: "Relay", harness: "codex", method: "folder", configDir: "" }),
    { error: "model_accounts.form.config_dir_required" });
  const out = M.accountRequest({ label: "Relay", harness: "codex", method: "folder", configDir: "~/.codex-accounts/relay",
    allMembers: true, allProjects: true });
  assert.equal(out.body.method, "subscription");
  assert.equal(out.body.config_dir, "~/.codex-accounts/relay");
});

test("every harness with accounts gets its own group, Gemini and OpenCode included", () => {
  const data = {
    harnesses: ["codex", "claude", "gemini", "opencode", "cursor", "dsh"],
    default_setup: [{ harness: "gemini", login: { state: "signed_in", email: "g@example.com" } }],
    accounts: [
      { id: "ma_1", harness: "gemini", method: "api_key" },
      { id: "ma_2", harness: "gemini", method: "subscription" },
      { id: "ma_3", harness: "cursor", method: "api_key" },
    ],
    server_defaults: { gemini: "ma_2" },
  };
  const groups = M.harnessGroups(data);
  assert.deepEqual(groups.map((g) => g.harness), data.harnesses);
  const gemini = groups.find((g) => g.harness === "gemini");
  assert.equal(gemini.accounts.length, 2);
  assert.equal(gemini.defaultId, "");
  assert.equal(gemini.setup.login.email, "g@example.com");
  assert.equal(groups.find((g) => g.harness === "dsh").accounts.length, 0);
  assert.ok(M.HARNESSES.includes("gemini") && M.HARNESSES.includes("opencode"));
  assert.ok(!M.HARNESSES.includes("echo") && !M.HARNESSES.includes("shell"));
});

test("what each harness offers comes from harness_info, with defaults", () => {
  assert.equal(M.harnessInfo({}, "gemini").subscription, true);
  assert.deepEqual(M.harnessInfo({}, "gemini").key_targets, ["GEMINI_API_KEY"]);
  assert.equal(M.harnessInfo({}, "cursor").subscription, false);
  assert.equal(M.harnessInfo({ harness_info: [{ id: "dsh", subscription: false, key_targets: ["X_KEY"], base_url: false }] }, "dsh").key_targets[0], "X_KEY");
  // DSH takes a base URL and lists relay models by default.
  assert.equal(M.harnessInfo({}, "dsh").base_url, true);
  assert.equal(M.harnessInfo({}, "dsh").lists_models, true);
  assert.deepEqual(M.harnessInfo({}, "dsh").key_targets, ["DEEPSEEK_API_KEY", "TENCENTHUB_API_KEY", "DSH_API_KEY"]);
});

test("a Google sign-in is its own kind; an OpenCode sign-in names its providers", () => {
  assert.equal(M.accountKind({ harness: "gemini", method: "subscription" }), "google");
  assert.equal(M.accountKind({ harness: "gemini", method: "api_key" }), "api_key");
  assert.equal(M.accountKind({ harness: "opencode", login: { state: "signed_in" } }), "opencode");
  assert.equal(M.whoLine({ harness: "opencode", method: "subscription", kind: "opencode", login: { state: "signed_in", provider: "anthropic, openai" } }, t),
    "anthropic, openai");
  // OpenCode v2.5+ opencode.db OAuth sign-in shows both email and provider list, not stored-key text (T-0587).
  const ocOAuth = {
    harness: "opencode",
    method: "subscription",
    kind: "opencode",
    login: { state: "signed_in", method: "opencode", kind: "opencode", email: "oauth@example.com", provider: "anthropic, google, google-ai-plan" },
  };
  assert.equal(M.accountKind(ocOAuth), "opencode");
  assert.equal(M.whoLine(ocOAuth, t), "oauth@example.com · anthropic, google, google-ai-plan");
  assert.equal(
    M.accountOptionLabel({ id: "ma_oc1", label: "Server sign-in (OpenCode)", harness: "opencode", ready: true, kind: "opencode", email: "oauth@example.com", provider: "anthropic, google, google-ai-plan" }, t),
    "Server sign-in (OpenCode) — model_accounts.kind_short.opencode · oauth@example.com",
  );
  assert.equal(
    M.accountOptionLabel({ id: "ma_oc2", label: "Work OpenCode", harness: "opencode", ready: true, kind: "opencode", provider: "github-copilot" }, t),
    "Work OpenCode — model_accounts.kind_short.opencode · github-copilot",
  );
});

test("problems the account hit become its status", () => {
  const retired = { login: { state: "signed_in" }, problem: { code: "google_individual_retired", message: "This client is no longer supported" } };
  assert.deepEqual(M.accountStatus(retired), { ready: false, key: "model_accounts.problem.google_individual_retired", problem: true });
  const zh = (key, vars) => ({ "model_accounts.problem.google_individual_retired": "账号不可用：Google 已停止个人版 Code Assist",
    "model_accounts.problem.relay_platform": `账号不可用：${vars?.message}` })[key] || key;
  assert.equal(M.accountProblem(retired, zh).text, "账号不可用：Google 已停止个人版 Code Assist");
  assert.equal(M.accountProblem({ problem: { code: "relay_platform", message: "API key group platform is not gemini" } }, zh).text,
    "账号不可用：API key group platform is not gemini");
  assert.equal(M.accountProblem({ problem: { code: "new_code", message: "m" } }, t).text, 'model_accounts.problem.other{"message":"m"}');
  assert.equal(M.accountProblem({ problem: null }, t), null);
  assert.equal(M.accountStatus({ login: { state: "signed_in" } }).ready, true);
});

test("the model list follows the account: the relay's list, plus extra models marked manual", () => {
  const base = [{ id: "auto", label: "auto", default: true }, { id: "pro", label: "pro" }, { id: "gemini-4-carbon", label: "gemini-4-carbon", efforts: ["low"] }];
  assert.equal(M.accountModelOptions(base, null, t), base);
  assert.equal(M.accountModelOptions(base, { id: "ma_1", models: { listed: [], extra: [] } }, t), base);
  const relay = { id: "ma_1", models: { replace: true, listed: [{ id: "gemini-4-carbon" }, { id: "gemini-4-neon", label: "Gemini 4 Neon" }], extra: ["gemini-4-hydrogen", "gemini-4-neon"] } };
  const rows = M.accountModelOptions(base, relay, t);
  assert.deepEqual(rows.map((r) => r.id), ["gemini-4-carbon", "gemini-4-neon", "gemini-4-hydrogen"]);
  assert.deepEqual(rows[0].efforts, ["low"]); // what the agent knows of the same id stays
  assert.equal(rows[1].label, "Gemini 4 Neon · model_accounts.models.manual_tag");
  assert.equal(rows[2].label, "model_accounts.models.manual_tag");
  assert.equal(rows[2].source, "manual");
  // A sign-in account (no relay list): the agent's list plus the extra ones.
  const sub = M.accountModelOptions(base, { id: "ma_2", models: { replace: false, listed: [], extra: ["gemini-4-neon"] } }, t);
  assert.deepEqual(sub.map((r) => r.id), ["auto", "pro", "gemini-4-carbon", "gemini-4-neon"]);
  assert.equal(base.length, 3, "the agent's rows are not changed");
  const preset = { account_options: [{ id: "ma_1" }] };
  assert.equal(M.chosenAccountOption(preset, "ma_1").id, "ma_1");
  assert.equal(M.chosenAccountOption(preset, "server"), null);
});

test("account rows say how many models and the relay's refusal", () => {
  assert.deepEqual(M.modelsLine({ models_info: { lists: true, listed: [{ id: "a" }, { id: "b" }], extra: ["c"] } }, t),
    { text: 'model_accounts.models.listed{"n":2} · model_accounts.models.extra{"n":1}', error: "" });
  assert.deepEqual(M.modelsLine({ models_info: { lists: true, listed: [], extra: [], error: "HTTP 403: API key group platform is not gemini" } }, t),
    { text: "", error: "HTTP 403: API key group platform is not gemini" });
  assert.equal(M.modelsLine({ models_info: { lists: true, listed: [], extra: [] } }, t).text, "model_accounts.models.not_read");
  assert.equal(M.modelsLine({}, t).text, "");
});

test("the request carries extra models and the key variable choice of any harness", () => {
  const { body } = M.accountRequest({ label: "Relay", harness: "gemini", method: "api_key", keyEnv: "TEAM_GEMINI",
    baseUrl: "https://relay.example", models: "gemini-4-carbon\ngemini-4-neon, gemini-4-carbon\n-bad!", allMembers: true, allProjects: true });
  assert.deepEqual(body.models, ["gemini-4-carbon", "gemini-4-neon"]);
  assert.equal(body.base_url, "https://relay.example");
  const dsh = M.accountRequest({ label: "D", harness: "dsh", method: "api_key", keyEnv: "TEAM_KEY", keyKind: "TENCENTHUB_API_KEY", allMembers: true, allProjects: true });
  assert.equal(dsh.body.key_kind, "TENCENTHUB_API_KEY");
  assert.deepEqual(M.parseModels(["a", "a", " b "]), ["a", "b"]);
});

test("Antigravity quota lines show what is left per group and window", () => {
  const lines = M.rateLimitLines({ source: "antigravity", status: "allowed", windows: [
    { name: "Gemini 5h", group: "Gemini", window_minutes: 300, used_percent: 3.1, remaining_percent: 96.9, resets_at: "2026-12-01T16:04:58Z" },
    { name: "Claude/GPT weekly", group: "Claude/GPT", window_minutes: 10080, used_percent: 0, remaining_percent: 100 },
  ] }, { t, when: (iso) => iso.slice(11, 16) });
  assert.deepEqual(lines, ['Gemini 5h · model_accounts.limits.left{"pct":97} · model_accounts.limits.resets{"time":"16:04"}',
    'Claude/GPT 7d · model_accounts.limits.left{"pct":100}']);
});

test("switching state lists the candidates in the server's order and builds the request", () => {
  const data = {
    accounts: [{ id: "ma_a", harness: "codex", label: "A" }, { id: "ma_b", harness: "codex", label: "B" }, { id: "ma_c", harness: "claude", label: "C" }],
    switching: {
      default: { mode: "never", new_sessions: "least_used" },
      codex: { mode: "auto", order: ["ma_b"], exclude: ["server"], effective_mode: "auto", effective_new_sessions: "least_used",
        candidates: ["ma_b", "ma_a"] },
    },
  };
  const st = M.switchState(data, "codex", { serverLabel: "Server" });
  assert.equal(st.mode, "auto");
  assert.equal(st.ownNewSessions, "");
  assert.equal(st.newSessions, "least_used");
  assert.equal(st.defaultMode, "never");
  assert.deepEqual(st.rows.map((r) => `${r.id}:${r.label}:${r.excluded}`), ["ma_b:B:false", "ma_a:A:false", "server:Server:true"]);
  const moved = M.moveItem(st.rows, 2, 0);
  assert.deepEqual(moved.map((r) => r.id), ["server", "ma_b", "ma_a"]);
  assert.deepEqual(M.moveItem([1, 2, 3], 0, 9), [2, 3, 1]);
  assert.deepEqual(M.switchRequest("codex", { mode: "", newSessions: "round_robin", rows: moved }),
    { switching: { codex: { mode: "", new_sessions: "round_robin", order: ["server", "ma_b", "ma_a"], exclude: ["server"] } } });
  // Without anything stored: ask, the server's own setup first.
  const empty = M.switchState({ accounts: data.accounts }, "claude");
  assert.equal(empty.mode, "ask");
  assert.deepEqual(empty.rows.map((r) => r.id), ["server", "ma_c"]);
});

test("the fork offer is hidden when the agent never switches", () => {
  const preset = { account_options: [{ id: "ma_a", ready: true }, { id: "ma_b", ready: true }] };
  assert.equal(M.alternativeAccounts({ quota_exhausted: true, model_account: "ma_a" }, preset).length, 1);
  assert.equal(M.alternativeAccounts({ quota_exhausted: true, model_account: "ma_a", account_switch_mode: "never" }, preset).length, 0);
});

test("cooldown lines only while the account cools down", () => {
  const now = Date.parse("2026-12-01T10:00:00Z");
  assert.equal(M.cooldownLine({ cooldown_until: "2026-12-01T12:00:00Z" }, { t, when: (iso) => iso.slice(11, 16), now }),
    'model_accounts.cooldown{"time":"12:00"}');
  assert.equal(M.cooldownLine({ cooldown_until: "2026-12-01T09:00:00Z" }, { t, now }), "");
  assert.equal(M.cooldownLine({}, { t, now }), "");
});

test("provider details list the CLI, models with efforts and every account", () => {
  const provider = { id: "codex", command: "codex", version: "0.99.0", installed: true, auth: { state: "authenticated", sources: ["~/.codex/auth.json"] },
    capabilities: { efforts: ["low", "high"], permission_modes: ["read_only", "full"], streaming: "line_buffered", approval: { supported: false },
      model_options: [{ id: "gpt-x", label: "GPT X", efforts: ["medium"] }, { id: "gpt-y" }] } };
  const group = { harness: "codex",
    setup: { harness: "codex", login: { state: "signed_in", ready: true }, usage: { sessions: 2, recent_sessions: 1 } },
    accounts: [{ id: "ma_a", label: "Team", harness: "codex", login: { state: "key_set", ready: true }, usage: { sessions: 3, recent_sessions: 2, total_tokens: 12000 },
      problem: { code: "other", message: "usage limit reached" }, cooldown_until: "2999-01-01T00:00:00Z",
      rate_limits: { windows: [{ window_minutes: 300, used_percent: 100 }] } }] };
  const out = M.providerDetails(provider, group, { t, when: (iso) => iso.slice(0, 4) });
  assert.deepEqual(out.map((s) => s.section), ["providers.details.cli", "providers.details.capabilities", "providers.details.models", "providers.details.accounts"]);
  assert.deepEqual(out[0].rows[1], ["providers.details.version", "0.99.0"]);
  assert.deepEqual(out[2].rows, [["gpt-x (GPT X)", "medium"], ["gpt-y", "low / high"]]);
  const accounts = out[3];
  assert.equal(accounts.recent, 3);
  assert.equal(accounts.rows[0][0], "model_accounts.server_row");
  assert.match(accounts.rows[1][1], /providers\.details\.sessions\{"n":3\}/);
  assert.match(accounts.rows[1][1], /12k tokens/);
  assert.match(accounts.rows[1][1], /model_accounts\.cooldown\{"time":"2999"\}/);
  assert.match(accounts.rows[1][1], /usage limit reached/);
  assert.equal(M.providerDetails({ id: "echo" }).length, 3);
});

test("Google AI Studio / Gemini API quota pool labels, options and Antigravity base_url (T-0244 / Plan A)", async () => {
  const { ZH } = await load("i18n-zh.js");
  const { EN } = await load("i18n-en.js");
  const zh = (k) => ZH[k] || k;
  const en = (k) => EN[k] || k;
  assert.equal(M.harnessInfo({}, "antigravity").base_url, true);
  assert.equal(M.isAIStudioHarness("antigravity"), true);
  assert.equal(M.isAIStudioHarness("gemini"), true);
  assert.equal(M.isAIStudioHarness("codex"), false);
  assert.equal(M.quotaPoolHintKey("antigravity", "api_key"), "model_accounts.form.ai_studio_hint");
  assert.equal(M.quotaPoolHintKey("gemini", "api_key"), "model_accounts.form.ai_studio_hint");
  assert.equal(M.quotaPoolHintKey("antigravity", "subscription"), "");

  assert.equal(M.kindLabel(M.KIND_API, zh, "antigravity"), "Google AI Studio");
  assert.equal(M.kindLabel(M.KIND_GOOGLE, zh, "antigravity"), "Antigravity 订阅");
  assert.equal(M.kindLabel(M.KIND_API, en, "gemini"), "Google AI Studio");
  assert.equal(M.kindLabel(M.KIND_API, zh, "codex"), "API key");

  assert.equal(
    M.whoLine({ harness: "antigravity", method: "api_key", key_env: "GEMINI_API_KEY", login: { state: "key_set", key_set: true } }, zh),
    "GEMINI_API_KEY · Google AI Studio / Gemini API",
  );
  assert.equal(
    M.accountOptionLabel({ id: "ma_ai", label: "My Studio", harness: "antigravity", method: "api_key", ready: true }, zh),
    "My Studio — AI Studio",
  );
  assert.equal(
    M.accountOptionLabel({ id: "ma_sub", label: "Work", harness: "antigravity", method: "subscription", ready: true, email: "u@example.com" }, zh),
    "Work — Antigravity · u@example.com",
  );
  for (const key of [
    "model_accounts.kind.ai_studio", "model_accounts.kind.antigravity_oauth",
    "model_accounts.kind_short.ai_studio", "model_accounts.kind_short.antigravity",
    "model_accounts.who.ai_studio_api", "model_accounts.method.sign_in_antigravity",
    "model_accounts.method.api_key_ai_studio", "model_accounts.form.ai_studio_hint",
  ]) {
    assert.ok(EN[key], `missing EN ${key}`);
    assert.ok(ZH[key], `missing ZH ${key}`);
  }
});

test("accountOptionLabel appends localized pool scope suffix to disambiguate personal/project/server accounts (T-0628)", async () => {
  const { ZH } = await load("i18n-zh.js");
  const { EN } = await load("i18n-en.js");
  const zh = (k, vars = {}) => (ZH[k] || k).replace(/\{(\w+)\}/g, (_, n) => vars[n] ?? "");
  const en = (k, vars = {}) => (EN[k] || k).replace(/\{(\w+)\}/g, (_, n) => vars[n] ?? "");
  const pers = { id: "ma_p", label: "Main", scope: "personal", harness: "codex", method: "api_key", ready: true, base_url: "https://relay.example/v1" };
  const proj = { id: "ma_j", label: "Main", scope: "project", harness: "codex", method: "api_key", ready: true, base_url: "https://relay.example/v1" };
  const srv = { id: "ma_s", label: "Main", scope: "server", harness: "codex", method: "subscription", ready: false, reason: "signed_out" };
  assert.equal(M.accountOptionLabel(pers, zh), "Main — API · relay.example [个人]");
  assert.equal(M.accountOptionLabel(proj, zh), "Main — API · relay.example [项目]");
  assert.equal(M.accountOptionLabel(pers, en), "Main — API · relay.example [Personal]");
  assert.equal(M.accountOptionLabel(proj, en), "Main — API · relay.example [Project]");
  assert.equal(M.accountOptionLabel(srv, en), "Main (not signed in) [Server]");
  assert.notEqual(M.accountOptionLabel(pers, zh), M.accountOptionLabel(proj, zh));
});

test("T-0732: a key folder is labelled API key via its relay; a ChatGPT folder is not", () => {
  const keyFolder = {
    method: "subscription", harness: "codex", kind: M.KIND_API,
    login: { state: "signed_in", method: "api_key", base_url: "https://relay.example.com/v1", kind: M.KIND_API },
  };
  assert.equal(M.keyFolderRelay(keyFolder), "relay.example.com");
  assert.equal(M.signInLabel(keyFolder, t, "codex"), 'model_accounts.kind.api_key_relay{"host":"relay.example.com"}');
  const chatgpt = { method: "subscription", harness: "codex", kind: M.KIND_CHATGPT, login: { state: "signed_in", method: "chatgpt" } };
  assert.equal(M.keyFolderRelay(chatgpt), "");
  assert.equal(M.signInLabel(chatgpt, t, "codex"), M.kindLabel(M.KIND_CHATGPT, t, "codex"));
  // An API-key account (not a folder) keeps the plain label; a key folder on OpenAI itself too.
  assert.equal(M.keyFolderRelay({ method: "api_key", kind: M.KIND_API, base_url: "https://relay.example/v1" }), "");
  assert.equal(M.signInLabel({ ...keyFolder, login: { ...keyFolder.login, base_url: "" } }, t, "codex"), M.kindLabel(M.KIND_API, t, "codex"));
  // The relay's models are counted on the row.
  assert.equal(M.modelsLine({ models_info: { lists: true, key_folder: true, listed: [{ id: "gpt-6.3-astra" }] } }, t).text,
    'model_accounts.models.listed{"n":1}');
});

test("T-0735: a Claude Code folder with a settings.json env key is labelled API key via its relay", () => {
  const claudeKey = {
    method: "subscription", harness: "claude", kind: M.KIND_API,
    login: { state: "signed_in", method: "api_key", base_url: "https://api-claude.relay.example", kind: M.KIND_API },
  };
  assert.equal(M.keyFolderRelay(claudeKey), "api-claude.relay.example");
  assert.equal(M.signInLabel(claudeKey, t, "claude"), 'model_accounts.kind.api_key_relay{"host":"api-claude.relay.example"}');
  const claudeAI = { method: "subscription", harness: "claude", kind: M.KIND_CLAUDE, login: { state: "signed_in", method: "claude_ai" } };
  assert.equal(M.keyFolderRelay(claudeAI), "");
  assert.equal(M.signInLabel(claudeAI, t, "claude"), M.kindLabel(M.KIND_CLAUDE, t, "claude"));
});
