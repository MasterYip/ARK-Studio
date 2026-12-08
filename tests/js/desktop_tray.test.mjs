// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { MAX_DOWNLOADS, MAX_SERVERS, trayModel } from "../../ark_studio/desktop/ui/tray-model.js";

const t = (key, vars = {}) => `${key}${Object.keys(vars).length ? JSON.stringify(vars) : ""}`;
const ids = (model) => model.items.filter((i) => i.kind === "item").map((i) => i.id);
const readDesktop = (rel) => readFileSync(new URL(`../../ark_studio/desktop/${rel}`, import.meta.url), "utf8");

test("stopped local server: Start, no Stop, no update entry", () => {
  const model = trayModel({ version: "2.0.1", local: null, servers: [], update: { available: null } }, t);
  assert.deepEqual(model.head, { version: "2.0.1", running: false, status: "local.stopped", remote: "" });
  assert.deepEqual(ids(model), ["open", "local", "downloads", "connect", "browser", "start", "settings", "data", "log", "quit"]);
});

test("running server, saved servers and an update", () => {
  const model = trayModel({
    version: "2.0.1",
    local: { port: 18890 },
    servers: [{ url: "https://a.example/", label: "a.example" }, { url: "https://b.example/x/", label: "b.example/x" }],
    update: { available: "2.1.0" },
  }, t);
  assert.equal(model.head.status, 'local.running{"port":18890}');
  assert.deepEqual(ids(model), [
    "open", "local", "update", "downloads", "server:https://a.example/", "server:https://b.example/x/", "connect",
    "browser", "stop", "settings", "data", "log", "quit",
  ]);
  const server = model.items.find((i) => i.id === "server:https://a.example/");
  assert.equal(server.label, "a.example");
  assert.equal(model.items.find((i) => i.id === "quit").tone, "danger");
});

test("Switch to local server is always available and accented while on a remote server", () => {
  const onLocal = trayModel({ local: { port: 18890 }, current: { kind: "local" }, servers: [] }, t);
  const localRow = onLocal.items.find((i) => i.id === "local");
  assert.equal(localRow.label, "tray.local");
  assert.equal(localRow.icon, "home");
  assert.equal(localRow.tone, undefined);

  const onRemote = trayModel({
    local: { port: 18890 },
    current: { kind: "remote", url: "https://a.example/" },
    servers: [{ url: "https://a.example/", label: "a.example" }],
  }, t);
  const remoteRow = onRemote.items.find((i) => i.id === "local");
  assert.equal(remoteRow.label, "tray.local");
  assert.equal(remoteRow.icon, "home");
  assert.equal(remoteRow.tone, "accent");
});

test("no state (get_state failed) still offers the basic entries", () => {
  const model = trayModel(null, t);
  assert.equal(model.head.running, false);
  assert.ok(ids(model).includes("open") && ids(model).includes("local") && ids(model).includes("quit"));
});

test("long server lists are capped", () => {
  const servers = Array.from({ length: MAX_SERVERS + 3 }, (_, i) => ({ url: `https://s${i}.example/`, label: `s${i}` }));
  const model = trayModel({ servers }, t);
  assert.equal(ids(model).filter((id) => id.startsWith("server:")).length, MAX_SERVERS);
});

test("separators never sit next to each other or at the ends", () => {
  for (const state of [null, { local: { port: 1 }, servers: [], update: { available: "9.0.0" } }]) {
    const kinds = trayModel(state, t).items.map((i) => i.kind);
    assert.notEqual(kinds[0], "sep");
    assert.notEqual(kinds.at(-1), "sep");
    kinds.forEach((k, i) => assert.ok(!(k === "sep" && kinds[i + 1] === "sep")));
  }
});

test("Downloads, with the running downloads and their progress under it", () => {
  const model = trayModel({
    servers: [],
    downloads: { active: [{ id: 7, label: "ARK_Develop.ark.zip · 45%" }, { id: 9, label: "run.log · 等待中" }] },
  }, t);
  assert.deepEqual(ids(model).slice(0, 5), ["open", "local", "downloads", "download:7", "download:9"]);
  const row = model.items.find((i) => i.id === "download:7");
  assert.equal(row.label, "ARK_Develop.ark.zip · 45%");
  assert.equal(row.tone, "indent");
  assert.equal(model.items.find((i) => i.id === "downloads").label, "tray.downloads");
  const many = Array.from({ length: MAX_DOWNLOADS + 2 }, (_, i) => ({ id: i, label: `f${i}` }));
  assert.equal(ids(trayModel({ downloads: { active: many } }, t)).filter((id) => id.startsWith("download:")).length, MAX_DOWNLOADS);
});

test("remote access of the local server shows under the status", () => {
  const remote = { on: true, url: "https://able-baker.trycloudflare.com/" };
  assert.equal(trayModel({ local: { port: 18890 }, remote }, t).head.remote, "tray.remote_on");
  // A stopped server has no remote access, whatever a stale state says.
  assert.equal(trayModel({ local: null, remote }, t).head.remote, "");
  assert.equal(trayModel({ local: { port: 18890 }, remote: null }, t).head.remote, "");
});

test("Switch to local server is localized and wired in both tray UI and Rust", () => {
  const i18n = readDesktop("ui/i18n.js");
  const [en, zh] = i18n.split("const ZH = {");
  assert.match(en, /"tray\.local": "Switch to local server"/);
  assert.match(zh, /"tray\.local": "回到本地服务器"/);

  const trayJs = readDesktop("ui/tray.js");
  assert.match(trayJs, /\bhome:\s*'<path /);

  const trayRs = readDesktop("src-tauri/src/tray_wiring.rs");
  const settingsCmds = readDesktop("src-tauri/src/commands_settings.rs");
  assert.match(trayRs, /"local"\s*=>\s*if zh \{ "回到本地服务器" \} else \{ "Switch to local server" \}/);
  assert.match(trayRs, /let local = MenuItem::with_id\(app, "local", tray_text\("local"\), true, None::<&str>\)\?;/);
  assert.match(trayRs, /&open,\s*&local,\s*&downloads_item,/);
  assert.match(trayRs, /menu\.insert\(item, 5 \+ i\)\?;/);
  assert.match(trayRs, /menu\.insert\(&item, 4\)\?;/);
  assert.match(trayRs, /"local"\s*=>\s*off_main\(app, go_local\),/);
  assert.match(settingsCmds, /"current":\s*current,/);
});
