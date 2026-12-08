// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/setup_health.test.mjs
// Settings › Server: the ARK health check (GET /api/setup/status) rows,
// their i18n keys in both languages, the summary, and the Copy of the
// "ARK & dependency config" prompt.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const WEB = new URL("../../ark_studio/web/", import.meta.url);
const read = (path) => readFile(new URL(path, WEB), "utf8");
const source = await read("js/setup-health-model.js");
const mod = new vm.SourceTextModule(source, { identifier: "setup-health-model.js" });
await mod.link(async (specifier) => { throw new Error(`setup-health-model.js must stay DOM-free (imports ${specifier})`); });
await mod.evaluate();
const M = mod.namespace;

const STATUS = {
  ready: false,
  mode: "local",
  checks: [
    { id: "agent_cli", label: "Agent CLI", ok: false, level: "required", state: "unauthenticated", detail: "", fix: "Sign in", fix_by: "person" },
    { id: "cli.claude", label: "Claude Code", ok: false, level: "optional", state: "missing", detail: "", fix: "x", fix_by: "agent" },
    { id: "cli.codex", label: "Codex", ok: true, level: "optional", state: "ready", detail: "Codex ready", fix: "", fix_by: "agent" },
    { id: "tool.git", label: "git", ok: true, level: "recommended", state: "found", detail: "", fix: "", fix_by: "agent" },
    { id: "tool.ffmpeg", label: "ffmpeg", ok: false, level: "optional", state: "missing", detail: "", fix: "Install", fix_by: "agent" },
    { id: "network", label: "Network", ok: false, level: "recommended", state: "unreachable", detail: "", fix: "proxy", fix_by: "person" },
    { id: "updates", label: "Updates", ok: true, level: "recommended", state: "current", detail: "", fix: "", fix_by: "person" },
    { id: "assistant_key", label: "Assistant key", ok: false, level: "optional", state: "missing", detail: "", fix: "key", fix_by: "person" },
    { id: "project_setup", label: "Project setup", ok: false, level: "recommended", state: "proposed", detail: "", fix: "", fix_by: "person" },
    { id: "future_check", label: "Future", ok: false, level: "recommended", state: "x", detail: "", fix: "Server fix text", fix_by: "agent" },
  ],
};

test("rows: tone, i18n keys, server text for unknown checks", () => {
  const rows = M.healthRows(STATUS);
  const by = Object.fromEntries(rows.map((r) => [r.id, r]));
  assert.equal(by.agent_cli.tone, "warn");
  assert.equal(by.agent_cli.labelKey, "setup.health.agent_cli");
  assert.equal(by.agent_cli.fixKey, "setup.health.fix.agent_cli_login");
  assert.equal(by["cli.claude"].tone, "");
  assert.equal(by["cli.claude"].labelKey, "");
  assert.equal(by["cli.claude"].label, "Claude Code");
  assert.equal(by["cli.claude"].fixKey, "setup.health.fix.cli_missing");
  assert.deepEqual(by["cli.claude"].fixVars, { name: "Claude Code" });
  assert.equal(by["cli.codex"].tone, "ok");
  assert.equal(by["cli.codex"].fixKey, "");
  assert.equal(by["tool.ffmpeg"].fixKey, "setup.health.fix.tool");
  // The proxy is set in the app window on a desktop, in the service on a server.
  assert.equal(by.network.fixKey, "setup.health.fix.network_local");
  assert.equal(M.healthRows({ ...STATUS, mode: "server" }).find((r) => r.id === "network").fixKey,
    "setup.health.fix.network_server");
  assert.equal(by.project_setup.fixKey, "setup.health.fix.project_proposed");
  assert.equal(by.future_check.fixKey, "");
  assert.equal(by.future_check.fix, "Server fix text");
  assert.equal(M.checkFamily("tool.rg"), "tool");
  assert.deepEqual(M.healthRows(null), []);
});

test("summary and order: failing required and recommended checks first", () => {
  assert.deepEqual(M.healthSummary(STATUS), { ready: false, failing: 4, total: STATUS.checks.length });
  const order = M.orderedRows(STATUS).map((r) => r.id);
  assert.deepEqual(order.slice(0, 4), ["agent_cli", "network", "project_setup", "future_check"]);
  assert.deepEqual(M.healthSummary({ ready: true, checks: [{ id: "updates", ok: true, level: "recommended" }] }),
    { ready: true, failing: 0, total: 1 });
});

test("every key the model and the card use exists in English and Chinese", async () => {
  const en = await read("js/i18n-en.js");
  const zh = await read("js/i18n-zh.js");
  const keys = new Set([...source.matchAll(/"(setup\.health\.[\w.]+)"/g)].map((m) => m[1]));
  const view = await read("js/views/setup-health.js");
  for (const m of view.matchAll(/t\("(setup\.health\.[\w.]+)"/g)) keys.add(m[1]);
  assert.ok(keys.size > 20, `${keys.size} keys`);
  for (const key of keys) {
    assert.ok(en.includes(`"${key}": `), `en ${key}`);
    const line = zh.split("\n").find((l) => l.includes(`"${key}": `));
    assert.ok(line && /[一-鿿]/.test(line), `zh ${key}`);
  }
});

test("the ARK config prompt is offered only while the machine is not ready", () => {
  assert.equal(M.offerArkConfig(STATUS), true);
  assert.equal(M.offerArkConfig(null), false, "403 for non-operators: no status");
  const healthy = { ready: true, mode: "server", not_ready: [], checks: [{ id: "agent_cli", ok: true, level: "required" }] };
  assert.equal(M.offerArkConfig(healthy), false);
  assert.equal(M.offerArkConfig({ ...healthy, not_ready: ["project_setup"] }), false, "the project setup has its own prompt");
  assert.equal(M.offerArkConfig({ ...healthy, not_ready: ["network"] }), true);
  assert.deepEqual(M.machineNotReady({ not_ready: ["project_setup", "updates"] }), ["updates"]);
});

test("the card checks, refreshes and copies the ARK & dependency config prompt", async () => {
  const view = await read("js/views/setup-health.js");
  assert.match(view, /api\.setupStatus\(refresh\)/);
  assert.match(view, /copyPromptWithToken\(\s*\(token\) => entryPromptText\(arkConfigEntry\(mode\), project/);
  assert.match(view, /copyBtn\.hidden = !offerArkConfig\(status\)/);
  assert.match(view, /card\.hidden = true; \/\/ not an operator/);
  const home = await read("js/views/onboarding.js");
  assert.match(home, /if \(offerArkConfig\(arkStatus\)\) cards\.appendChild\(card\(arkConfigEntry\(arkStatus\.mode\), \{ inLibrary: false \}\)\)/);
  assert.match(view, /"data-health-copy": ""/);
  assert.match(view, /"data-health-refresh": "", onclick: \(\) => load\(true\)/);
  // Settings › Server › ARK & dependencies, for operators only; the card
  // leaves out the person's key and the project's setup.
  const settings = await read("js/views/settings.js");
  assert.match(settings, /health: operator\(\[h\("section", \{ class: "panel settings-panel settings-health-panel" \}, setupHealthCard\(ctx\)\)\]\)/);
  assert.match(view, /render\(serverStatus\(await api\.setupStatus\(refresh\)\)\)/);
  const api = await read("js/api.js");
  assert.match(api, /setupStatus: \(refresh = false\) => request\(`\/api\/setup\/status\$\{refresh \? "\?refresh=1" : ""\}`\)/);
  const sw = await read("sw.js");
  for (const file of ["./js/setup-health-model.js", "./js/views/setup-health.js"]) assert.ok(sw.includes(`"${file}"`), file);
});

test("Settings › Server checks only the server machine", () => {
  const server = M.serverStatus(STATUS);
  assert.deepEqual(server.checks.map((c) => c.id).filter((id) => ["assistant_key", "project_setup"].includes(id)), []);
  assert.equal(server.checks.length, STATUS.checks.length - 2);
  assert.ok(!server.not_ready.includes("project_setup") && !server.not_ready.includes("assistant_key"));
  assert.equal(server.ready, false, "agent_cli is required and failing");
  const onlyProject = { ready: false, mode: "server", not_ready: ["project_setup"], checks: [
    { id: "agent_cli", ok: true, level: "required" }, { id: "project_setup", ok: false, level: "required" }] };
  assert.equal(M.serverStatus(onlyProject).ready, true);
  assert.equal(M.offerArkConfig(M.serverStatus(onlyProject)), false);
  assert.equal(M.serverStatus(null), null);
  assert.deepEqual([...M.NOT_SERVER_CHECKS], ["assistant_key", "project_setup"]);
});
