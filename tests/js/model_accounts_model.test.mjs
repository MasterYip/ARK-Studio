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

test("accounts are grouped under their harness with the server default first", () => {
  const groups = M.harnessGroups({ harnesses: ["codex", "claude"], server_defaults: { codex: "ma_b", claude: "gone" },
    default_setup: [{ harness: "codex", config_dir: "~/.codex" }],
    accounts: [{ id: "ma_a", harness: "claude" }, { id: "ma_b", harness: "codex" }] });
  assert.deepEqual(groups.map((g) => [g.harness, g.accounts.map((a) => a.id), g.defaultId, g.setup.config_dir || ""]),
    [["codex", ["ma_b"], "ma_b", "~/.codex"], ["claude", ["ma_a"], "", ""]]);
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
  assert.equal(gemini.defaultId, "ma_2");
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
});

test("a Google sign-in is its own kind; an OpenCode sign-in names its providers", () => {
  assert.equal(M.accountKind({ harness: "gemini", method: "subscription" }), "google");
  assert.equal(M.accountKind({ harness: "gemini", method: "api_key" }), "api_key");
  assert.equal(M.accountKind({ harness: "opencode", login: { state: "signed_in" } }), "opencode");
  assert.equal(M.whoLine({ harness: "opencode", method: "subscription", kind: "opencode", login: { state: "signed_in", provider: "anthropic, openai" } }, t),
    "anthropic, openai");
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
