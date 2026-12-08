// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The desktop download manager (2.1.12): the Downloads window's rows
// (ark_studio/desktop/ui/downloads-model.js) and how the app wires it up
// (download_tasks.rs commands, capabilities, the tray, Settings). The list
// and its state machine are tested in Rust (download_manager.rs).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import { formatSize, listView, rowView, updateView } from "../../ark_studio/desktop/ui/downloads-model.js";

const t = (key, vars = {}) => `${key}${Object.keys(vars).length ? JSON.stringify(vars) : ""}`;
const read = (rel) => readFileSync(new URL(`../../ark_studio/desktop/${rel}`, import.meta.url), "utf8");
const acts = (row) => row.actions.map((a) => a.id);

const base = { id: 3, name: "ARK_Develop.ark.zip", source: "ARK_Develop", origin: "https://ark.example.com:8443", path: "D:\\dl\\ARK_Develop.ark.zip", retryable: true, pausable: true, cancellable: true };

test("a running download: bar, size of total, speed, Pause and Cancel", () => {
  const row = rowView({ ...base, status: "downloading", received: 5 * 1048576, total: 10 * 1048576, percent: 50, speed: 1048576 }, t);
  assert.equal(row.bar, "run");
  assert.equal(row.percent, 50);
  assert.equal(row.meta, 'dl.of{"done":"5.0 MB","total":"10.0 MB"} · dl.speed{"speed":"1.0 MB"}');
  assert.equal(row.source, "ARK_Develop · ark.example.com:8443");
  assert.equal(row.title, "D:\\dl\\ARK_Develop.ark.zip");
  assert.deepEqual(acts(row), ["pause", "cancel"]);
  // size unknown: a moving bar, no percent
  const open = rowView({ ...base, status: "downloading", received: 2048, total: null, percent: null }, t);
  assert.equal(open.bar, "wait");
  assert.equal(open.meta, "2.0 KB");
  // the page's Save as route cannot pause; the webview's own download cannot stop
  assert.deepEqual(acts(rowView({ ...base, status: "downloading", pausable: false }, t)), ["cancel"]);
  assert.deepEqual(acts(rowView({ ...base, status: "downloading", pausable: false, cancellable: false }, t)), []);
});

test("waiting and paused downloads", () => {
  const q = rowView({ ...base, status: "queued" }, t);
  assert.equal(q.meta, "dl.queued");
  assert.deepEqual(acts(q), ["cancel"]);
  const p = rowView({ ...base, status: "paused", received: 300, total: 1000, percent: 30 }, t);
  assert.equal(p.bar, "still");
  assert.equal(p.meta, 'dl.paused · dl.of{"done":"300 B","total":"1000 B"}');
  assert.deepEqual(acts(p), ["resume", "cancel"]);
});

test("finished downloads: Open, Show in folder, Remove; Retry after a failure", () => {
  const done = rowView({ ...base, status: "done", received: 2048, total: 2048, percent: 100, exists: true }, t);
  assert.equal(done.tone, "ok");
  assert.deepEqual(acts(done), ["open", "reveal", "remove"]);
  assert.equal(done.actions.at(-1).icon, true, "Remove is the × button (labelled)");
  assert.equal(done.actions.at(-1).label, "dl.remove");
  const moved = rowView({ ...base, status: "done", exists: false }, t);
  assert.equal(moved.meta, "dl.missing");
  assert.deepEqual(acts(moved), ["remove"]);
  const failed = rowView({ ...base, status: "failed", error: "Project not found or not accessible for this account." }, t);
  assert.equal(failed.tone, "err");
  assert.equal(failed.meta, 'dl.failed{"error":"Project not found or not accessible for this account."}');
  assert.deepEqual(acts(failed), ["retry", "remove"]);
  assert.equal(rowView({ ...base, status: "failed", error: "interrupted" }, t).meta, "dl.interrupted");
  assert.deepEqual(acts(rowView({ ...base, status: "cancelled", retryable: false }, t)), ["remove"]);
  assert.deepEqual(acts(rowView({ ...base, status: "cancelled" }, t)), ["retry", "remove"]);
});

test("the list: count of running ones, Clear finished, the app update read-only on top", () => {
  const data = {
    downloads: [
      { ...base, id: 1, status: "downloading" },
      { ...base, id: 2, status: "queued" },
      { ...base, id: 3, status: "paused" },
    ],
    folder: "C:\\Users\\me\\Downloads",
    customFolder: false,
    update: { phase: "downloading", version: "2.1.12", downloaded: 1048576, total: 4194304, speed: 0 },
  };
  const view = listView(data, t);
  assert.equal(view.count, 'dl.active{"count":2}');
  assert.equal(view.canClear, false);
  assert.equal(view.rows[0].id, "update");
  assert.deepEqual(view.rows[0].actions, []);
  assert.equal(view.rows[0].percent, 25);
  assert.equal(view.folder, "C:\\Users\\me\\Downloads");
  data.downloads.push({ ...base, id: 4, status: "done", exists: true });
  assert.equal(listView(data, t).canClear, true);
  assert.equal(updateView({ phase: "idle" }, t), null);
  assert.equal(updateView({ phase: "installing", version: "2.1.12" }, t).bar, "wait");
  const empty = listView({}, t);
  assert.deepEqual([empty.rows.length, empty.count, empty.canClear], [0, "", false]);
});

test("sizes", () => {
  assert.equal(formatSize(0), "0 B");
  assert.equal(formatSize(1536), "1.5 KB");
  assert.equal(formatSize(250 * 1048576), "250 MB");
});

test("the strings exist in both languages", () => {
  const i18n = read("ui/i18n.js");
  const [en, zh] = i18n.split("const ZH = {");
  const keys = [...new Set([...read("ui/downloads-model.js").matchAll(/t\("(dl\.[a-z_]+)"/g)].map((m) => m[1]))];
  keys.push("dl.window_title", "dl.title", "dl.clear", "dl.empty", "dl.folder", "dl.change", "dl.reset", "tray.downloads",
    "settings.downloads", "settings.downloads_lead", "settings.download_folder", "settings.download_ask", "settings.download_open");
  for (const k of keys) {
    assert.match(en, new RegExp(`"${k.replace(".", "\\.")}":`), `en: ${k}`);
    assert.match(zh, new RegExp(`"${k.replace(".", "\\.")}":`), `zh: ${k}`);
  }
  assert.match(zh, /"dl\.remove": "从列表移除"/);
  assert.match(zh, /"dl\.clear": "清除已完成"/);
});

test("the app wires the manager: commands, capabilities, window, tray", () => {
  const lib = read("src-tauri/src/lib.rs");
  const windowNav = read("src-tauri/src/window_nav.rs");
  const trayRs = read("src-tauri/src/tray_wiring.rs");
  const tasks = read("src-tauri/src/download_tasks.rs");
  const build = read("src-tauri/build.rs");
  const bundled = JSON.parse(read("src-tauri/capabilities/bundled.json"));
  const shell = read("src-tauri/src/shell.js");
  const commands = ["queue_download", "queue_download_bytes", "open_downloads", "downloads_list", "download_action", "downloads_clear", "choose_download_dir"];
  for (const cmd of commands) {
    assert.match(build, new RegExp(`"${cmd}"`), `build.rs declares ${cmd}`);
    assert.match(lib, new RegExp(`generate_handler!\\[[\\s\\S]*download_tasks::${cmd},`), `${cmd} is registered`);
    assert.match(tasks, new RegExp(`pub (async )?fn ${cmd}\\(`));
    readFileSync(new URL(`../../ark_studio/desktop/src-tauri/permissions/autogenerated/${cmd}.toml`, import.meta.url));
  }
  // ARK pages hand downloads over and open the window; only the app's own
  // pages see the list (local paths) and change it.
  for (const cmd of ["queue_download", "queue_download_bytes", "open_downloads"]) {
    assert.match(lib, new RegExp(`SERVER_PERMISSIONS[\\s\\S]*"allow-${cmd.replace(/_/g, "-")}"[\\s\\S]*LOCAL_PERMISSIONS`));
  }
  for (const cmd of ["downloads_list", "download_action", "downloads_clear", "choose_download_dir"]) {
    assert.doesNotMatch(lib, new RegExp(`"allow-${cmd.replace(/_/g, "-")}"`), `${cmd}: not for server pages`);
    assert.ok(bundled.permissions.includes(`allow-${cmd.replace(/_/g, "-")}`), `${cmd}: bundled pages`);
    assert.match(tasks, new RegExp(`fn ${cmd}\\([\\s\\S]*?require_bundled\\(`), `${cmd} checks the caller`);
  }
  assert.ok(bundled.windows.includes("downloads"));
  assert.match(tasks, /fn queue_download\([\s\S]*?same_origin\(&page, &target\)/, "only files of the page's own server");
  // the window only hides; the tray opens it; the shell gives it minimize and close
  assert.match(windowNav, /if label == download_tasks::LABEL \{[\s\S]*?w\.hide\(\);[\s\S]*?return;/);
  assert.match(trayRs, /"downloads" => off_main\(app, download_tasks::show\)/);
  assert.match(windowNav, /label == SETTINGS \|\| label == download_tasks::LABEL/);
  assert.match(shell, /downloadManager: Object\.freeze\(\{/);
  assert.match(shell, /invoke\("queue_download", \{/);
  // the list file and the jobs survive the page: the app's async runtime, not the page
  assert.match(tasks, /tauri::async_runtime::spawn\(async move \{\s*let outcome = fetch\(/);
  assert.match(tasks, /data_dir\(\)\.join\("downloads\.json"\)/);
});

test("Settings › Downloads: folder, ask each time, open the window", () => {
  const html = read("ui/index.html");
  for (const id of ["sec-downloads", "download-dir", "download-dir-change", "download-dir-reset", "download-ask", "open-downloads"]) {
    assert.match(html, new RegExp(`id="${id}"`));
  }
  const settings = read("ui/settings.js");
  assert.match(settings, /invoke\("choose_download_dir", \{ reset: false \}\)/);
  assert.match(settings, /downloadAsk: e\.target\.checked/);
  const settingsCmds = read("src-tauri/src/commands_settings.rs");
  assert.match(settingsCmds, /patch\.get\("downloadDir"\)/);
  assert.match(settingsCmds, /patch\.get\("downloadAsk"\)/);
});
