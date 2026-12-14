// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Terminals are off until the server switch is on (terminal_settings.go):
// the panel offers the switch to those who may flip it, Settings › Admin
// shows it, and the strings exist in both languages.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { SERVER_EN } from "../../ark_studio/web/js/i18n_server.js";
import { SERVER_ZH } from "../../ark_studio/web/js/i18n_server_zh.js";
import { exitNotice } from "../../ark_studio/web/js/terminal-model.js";

const web = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");

test("a terminal closed by the switch says so", () => {
  const t = (k) => k;
  assert.equal(exitNotice(0, "disabled", t), "terminal.ended_disabled");
});

test("the panel shows the off state and a switch only when the server allows it", () => {
  const src = web("js/terminal-panel.js");
  assert.match(src, /list\.enabled === false/);
  assert.match(src, /canEnable = Boolean\(list\.can_enable\)/);
  assert.match(src, /api\.saveTerminalSettings\(\{ enabled: true \}\)/);
  assert.match(src, /terminal\.off_ask/);
});

test("Settings › Admin › Server status has the terminal switch and account", () => {
  const src = web("js/views/server-settings.js");
  assert.match(src, /api\.terminalSettings\(\)/);
  assert.match(src, /data-terminal-enabled/);
  assert.match(src, /data-terminal-account/);
  assert.match(src, /data\.accounts_supported/);
  const adminSrc = web("js/admin-panel.js");
  assert.doesNotMatch(adminSrc, /api\.terminalSettings\(\)/, "server-wide terminal toggle moved out of Admin › Accounts");
  const api = web("js/api.js");
  assert.match(api, /terminalSettings: \(\) => request\("\/api\/org\/terminal"/);
  assert.match(api, /saveTerminalSettings: \(body\) => request\("\/api\/org\/terminal", \{ method: "POST"/);
});

test("terminal strings exist in English and Chinese", () => {
  const ui = [
    "terminal.ended_disabled", "terminal.off_enable", "terminal.off_ask",
    "admin.terminal.title", "admin.terminal.enable", "admin.terminal.enable_hint", "admin.terminal.account",
    "admin.terminal.account_placeholder", "admin.terminal.account_hint", "admin.terminal.save", "admin.terminal.root_warning",
  ];
  for (const key of ui) {
    assert.ok(EN[key], `EN ${key}`);
    assert.ok(ZH[key], `ZH ${key}`);
  }
  for (const code of ["TERMINAL_DISABLED", "TERMINAL_ROOT", "TERMINAL_ACCOUNT_UNSUPPORTED", "TERMINAL_SETTINGS_LOCAL_ONLY"]) {
    assert.ok(SERVER_EN[`server.error.${code}`], `SERVER_EN ${code}`);
    assert.ok(SERVER_ZH[`server.error.${code}`], `SERVER_ZH ${code}`);
  }
  assert.match(EN["terminal.ended_detached"], /2 minutes/);
});

test("xterm.js and its addons are precached by the service worker", () => {
  const sw = web("sw.js");
  for (const file of ["xterm.js", "xterm.css", "addon-fit.js", "addon-web-links.js", "addon-unicode11.js", "addon-search.js"]) {
    assert.match(sw, new RegExp(`"\\./vendor/xterm/${file.replace(".", "\\.")}"`), file);
  }
  assert.match(sw, /"\.\/js\/terminal-model\.js"/);
});
