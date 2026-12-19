// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Window: hardware acceleration Automatic / On / Off (webkit.rs)
// and the main window's rendering watchdog (shell.js heartbeat).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (rel) => readFileSync(new URL(`../../ark_studio/desktop/${rel}`, import.meta.url), "utf8");

test("the hardware acceleration choice has its markup and both translations", () => {
  const page = read("ui/index.html");
  const settings = read("ui/settings.js");
  const i18n = read("ui/i18n.js");
  const zhAt = i18n.indexOf("const ZH");
  for (const id of ["webkit-accel-row", "webkit-note", "webkit-restart", "webkit-diagnostics", "webkit-diagnostics-status"]) {
    assert.match(page, new RegExp(`id="${id}"`), id);
    assert.match(settings, new RegExp(`"${id}"`), id);
  }
  for (const value of ["auto", "on", "off"]) {
    assert.match(page, new RegExp(`name="webkit-accel" value="${value}"`), value);
  }
  const keys = new Set([
    ...[...page.matchAll(/data-i18n="(settings\.webkit_[a-z_]+)"/g)].map((m) => m[1]),
    ...[...settings.matchAll(/t\("(settings\.webkit_[a-z_]+)"/g)].map((m) => m[1]),
    // webkitNote builds the "In use" key from the status.
    ...["hardware", "compat", "software", "vm", "watchdog", "softgl"].map((a) => `settings.webkit_now_${a}`),
  ]);
  assert.ok(keys.size >= 13, [...keys].join(", "));
  for (const key of keys) {
    const en = i18n.indexOf(`"${key}":`);
    assert.ok(en > 0 && en < zhAt, `EN ${key}`);
    assert.ok(i18n.indexOf(`"${key}":`, zhAt) > zhAt, `ZH ${key}`);
  }
  assert.match(i18n, /"settings\.webkit_accel": "硬件加速"/);
  assert.match(i18n, /"settings\.webkit_auto": "自动"/);
  // The old switch is gone everywhere.
  assert.doesNotMatch(page + settings + i18n, /webkit-software|webkit_software\b|webkitSoftware:/);
  // The patch field matches the Rust setting (serde camelCase of webkit_accel).
  assert.match(settings, /patch: \{ webkitAccel: e\.target\.value \}/);
  assert.match(read("src-tauri/src/settings.rs"), /pub webkit_accel: String/);
  assert.match(read("src-tauri/src/commands_settings.rs"), /patch\.get\("webkitAccel"\)/);
});

test("the watchdog's heartbeat is a declared command every page may call", () => {
  const shell = read("src-tauri/src/shell.js");
  const lib = read("src-tauri/src/lib.rs");
  const windowNav = read("src-tauri/src/window_nav.rs");
  const settingsCmds = read("src-tauri/src/commands_settings.rs");
  assert.match(shell, /CFG\.heartbeat/);
  assert.match(shell, /invoke\("webview_heartbeat", \{ pause: !!pause \}\)/);
  assert.match(windowNav, /"heartbeat": label == MAIN && webkit::watching\(\)/);
  assert.match(read("src-tauri/build.rs"), /"webview_heartbeat"/);
  assert.match(read("src-tauri/capabilities/bundled.json"), /"allow-webview-heartbeat"/);
  const windowPerms = lib.slice(lib.indexOf("const WINDOW_PERMISSIONS"), lib.indexOf("];", lib.indexOf("const WINDOW_PERMISSIONS")));
  assert.match(windowPerms, /"allow-webview-heartbeat"/);
  const handlerStart = lib.indexOf("tauri::generate_handler![");
  assert.ok(handlerStart >= 0, "lib.rs must declare tauri::generate_handler![");
  const handlerBlock = lib.slice(handlerStart, lib.indexOf("])", handlerStart) + 2);
  for (const cmd of ["webview_heartbeat", "webview_renderer", "webview_frames", "desktop_diagnostics"]) {
    assert.match(handlerBlock, new RegExp(`\\b${cmd},`), `generate_handler! must include ${cmd}`);
  }
  // The software-GL check: once per origin, reported to webview_renderer.
  assert.match(shell, /CFG\.glProbe/);
  assert.match(shell, /invoke\("webview_renderer", \{ renderer: renderer, glMs: ms \}\)/);
  assert.match(settingsCmds, /fn webview_renderer\(app: AppHandle, webview: tauri::Webview, renderer: String, gl_ms: Option<f64>\)/);
  assert.match(windowPerms, /"allow-webview-renderer"/);
  assert.match(read("src-tauri/build.rs"), /"webview_renderer"/);
  assert.match(read("src-tauri/capabilities/bundled.json"), /"allow-webview-renderer"/);
  // Frame samples and the diagnostics text (Settings › Copy diagnostics).
  assert.match(shell, /CFG\.frameStats/);
  assert.match(shell, /invoke\("webview_frames"/);
  assert.match(windowPerms, /"allow-webview-frames"/);
  for (const cmd of ["webview_frames", "desktop_diagnostics"]) {
    assert.match(read("src-tauri/build.rs"), new RegExp(`"${cmd}"`), cmd);
    assert.match(lib, new RegExp(`\\b${cmd},`), cmd);
  }
  assert.match(read("src-tauri/capabilities/bundled.json"), /"allow-desktop-diagnostics"/);
  assert.doesNotMatch(windowPerms, /allow-desktop-diagnostics/);
  assert.match(read("ui/settings.js"), /invoke\("desktop_diagnostics"\)/);
});

test("the environment override and the WebKitGTK variables are documented in webkit.rs", () => {
  const rs = read("src-tauri/src/webkit.rs");
  assert.match(rs, /pub const ACCEL_ENV: &str = "ARK_WEBKIT_ACCEL"/);
  assert.match(rs, /WEBKIT_DISABLE_DMABUF_RENDERER/);
  assert.match(rs, /\/proc\/driver\/nvidia\/version/);
});
