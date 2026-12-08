// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Downloads in the desktop app (ark_studio/desktop/src-tauri/src/shell.js and
// downloads.rs): the app saves every page download to the download folder;
// since 2.1.12 the download manager (tray, Downloads window, notification)
// shows the progress and the result, the page only a short note. Browsers
// have no shell and keep their own download handling.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const shell = readFileSync(new URL("../../ark_studio/desktop/src-tauri/src/shell.js", import.meta.url), "utf8");
const lib = readFileSync(new URL("../../ark_studio/desktop/src-tauri/src/lib.rs", import.meta.url), "utf8");
const downloadsCmds = readFileSync(new URL("../../ark_studio/desktop/src-tauri/src/commands_downloads.rs", import.meta.url), "utf8");
const windowNav = readFileSync(new URL("../../ark_studio/desktop/src-tauri/src/window_nav.rs", import.meta.url), "utf8");
const build = readFileSync(new URL("../../ark_studio/desktop/src-tauri/build.rs", import.meta.url), "utf8");
const block = shell.match(/\/\/ download-notice:begin\r?\n([\s\S]*?)\/\/ download-notice:end/);
assert.ok(block, "shell.js keeps downloadNotice between download-notice markers");
const downloadNotice = new Function(`${block[1]}; return downloadNotice;`)();

test("a started download gets a short note that leads to the Downloads window", () => {
  assert.deepEqual(downloadNotice({ state: "started", name: "Demo-2026-11-22.zip" }, false),
    { text: "Download started · view it in Downloads", open: "Downloads", name: "Demo-2026-11-22.zip" });
  assert.deepEqual(downloadNotice({ state: "started", name: "a.zip" }, true),
    { text: "已开始下载 · 在下载管理中查看", open: "下载管理", name: "a.zip" });
  assert.match(shell, /invoke\("open_downloads"\)/);
});

test("the result is the manager's (tray, notification): no card in the page", () => {
  for (const ev of [{ state: "done", name: "a.zip" }, { state: "failed", name: "a.zip" }, { state: "unknown" }, {}, null]) {
    assert.equal(downloadNotice(ev, false), null);
  }
  // the webview's own downloads are recorded in the manager
  assert.match(downloadsCmds, /DownloadEvent::Requested[\s\S]*?download_tasks::webview_started\(/);
  assert.match(downloadsCmds, /DownloadEvent::Finished[\s\S]*?download_tasks::webview_finished\(/);
});

test("the app routes every window's downloads through its handler", () => {
  assert.match(windowNav, /fn base_builder[\s\S]*?\.on_download\(/, "base_builder (main and settings windows) sets on_download");
  assert.match(downloadsCmds, /window\.__ARK_DOWNLOAD_EVENT__/, "the handler reports to the shell");
  assert.match(shell, /defineProperty\(window, "__ARK_DOWNLOAD_EVENT__"/);
  // Pages reveal a finished download by id; the command is registered and granted.
  assert.match(build, /"show_download"/);
  assert.match(lib, /"allow-show-download"/);
  assert.match(lib, /generate_handler!\[[\s\S]*show_download,/);
});

test("the shell's link rule still leaves download links to the webview", () => {
  assert.match(shell, /a\.hasAttribute\("download"\)\) return;/);
});

test("2.1.7: pages save through the app's Save as dialog", () => {
  for (const cmd of ["save_download", "save_bytes", "cancel_download"]) {
    assert.match(build, new RegExp(`"${cmd}"`), `build.rs declares ${cmd}`);
    assert.match(lib, new RegExp(`"allow-${cmd.replace(/_/g, "-")}"`), `server pages may call ${cmd}`);
    assert.match(lib, new RegExp(`generate_handler!\\[[\\s\\S]*${cmd},`), `${cmd} is registered`);
  }
  assert.match(shell, /saveDownload: function \(url, opts\)/);
  assert.match(shell, /invoke\("save_bytes", bytes, \{ headers:/);
  // Progress of a page's own download goes back to the page, not a shell card.
  assert.match(shell, /if \(ev\.ticket\) \{\s*window\.dispatchEvent\(new CustomEvent\("ark-download-progress"/);
  // Only files of the page's own server, with its cookies.
  assert.match(downloadsCmds, /fn save_download[\s\S]*?same_origin\(&page, &target\)[\s\S]*?cookies_for_url/);
  // 2.1.12: the Save as route shows up in the download manager too.
  assert.match(downloadsCmds, /fn save_download[\s\S]*?download_tasks::track\([\s\S]*?download_tasks::finish\(/);
  // T-0351: on_download preserves user-chosen custom Save As folders via downloads::webview_target,
  // with home_dir()/Downloads fallback and canonical/case-insensitive same_dir comparison.
  assert.match(downloadsCmds, /DownloadEvent::Requested[\s\S]*?\.download_dir\(\)[\s\S]*?\.or_else\([\s\S]*?\.home_dir\(\)[\s\S]*?\.join\("Downloads"\)[\s\S]*?downloads::webview_target\(/);
  const downloadsRs = readFileSync(new URL("../../ark_studio/desktop/src-tauri/src/downloads.rs", import.meta.url), "utf8");
  assert.match(downloadsRs, /fn same_dir\(a: &Path, b: &Path\) -> bool/);
  assert.match(downloadsRs, /std::fs::canonicalize/);
  assert.match(downloadsRs, /pub fn webview_target\([\s\S]*?!same_dir\(parent, download_dir\)[\s\S]*?!same_dir\(parent, sd\)/);
  assert.match(downloadsRs, /fn webview_target_redirects_canonical_and_symlinked_default_dirs\(/);
});
