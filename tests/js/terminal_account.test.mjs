// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// A member's own Linux account for terminals (terminal_account.go): linked
// in Settings › Profile & account, approved by admins when another member
// already uses it; terminals sign in with the account's password.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { SERVER_EN } from "../../ark_studio/web/js/i18n_server.js";
import { SERVER_ZH } from "../../ark_studio/web/js/i18n_server_zh.js";
import { exitNotice } from "../../ark_studio/web/js/terminal-model.js";

const web = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");

test("a failed or abandoned sign-in says why the terminal closed", () => {
  const t = (k) => k;
  assert.equal(exitNotice(1, "signin_failed", t), "terminal.ended_signin_failed");
  assert.equal(exitNotice(0, "signin_timeout", t), "terminal.ended_signin_timeout");
});

test("the personal panel saves only an account name", () => {
  const src = web("js/views/terminal-account-panel.js");
  assert.match(src, /api\.saveTerminalAccount\(\{ account \}\)/);
  assert.doesNotMatch(src, /type: "password"/);
  assert.doesNotMatch(src, /password:/);
  const settings = web("js/views/settings.js");
  assert.match(settings, /environment: !sessionInfo\.local && sessionInfo\.authenticated \? \[terminalAccountPanel\(\)\] : \[\]/);
  const api = web("js/api.js");
  assert.match(api, /terminalAccount: \(\) => request\("\/api\/personal\/terminal-account"/);
  assert.match(api, /saveTerminalAccount: \(body\) => request\("\/api\/personal\/terminal-account", \{ method: "POST"/);
  assert.match(web("sw.js"), /"\.\/js\/views\/terminal-account-panel\.js"/);
});

test("Settings › Admin › Server status lists linked accounts with approve and remove", () => {
  const src = web("js/views/server-settings.js");
  assert.match(src, /data\.links/);
  assert.match(src, /data-terminal-approve/);
  assert.match(src, /data-terminal-remove/);
  assert.match(src, /data\.server_can_sudo/);
});

test("own-account strings exist in English and Chinese", async () => {
  const { terminalAccountStatus } = await import("../../ark_studio/web/js/views/terminal-account-panel.js").catch(() => ({}));
  if (terminalAccountStatus) {
    assert.equal(terminalAccountStatus({}).key, "settings.terminal_account.none");
    assert.equal(terminalAccountStatus({ account: "bob", status: "pending" }).key, "settings.terminal_account.pending");
    assert.equal(terminalAccountStatus({ account: "bob", status: "linked" }).kind, "ok");
  }
  const keys = Object.keys(EN).filter((k) => k.startsWith("settings.terminal_account.") ||
    k.startsWith("admin.terminal.link") || k === "admin.terminal.sudo_warning" || k.startsWith("terminal.ended_signin"));
  assert.ok(keys.length >= 25, `${keys.length} keys`);
  for (const key of keys) assert.ok(ZH[key], `ZH ${key}`);
  for (const code of ["TERMINAL_SERVER_PRIVILEGED", "TERMINAL_SIGNIN_LOCKED", "TERMINAL_SIGNIN_PENDING",
    "TERMINAL_SIGNIN_UNAVAILABLE", "TERMINAL_ACCOUNT_RATE_LIMITED", "TERMINAL_LINK_NOT_FOUND"]) {
    assert.ok(SERVER_EN[`server.error.${code}`], `SERVER_EN ${code}`);
    assert.ok(SERVER_ZH[`server.error.${code}`], `SERVER_ZH ${code}`);
  }
  assert.match(SERVER_EN["server.error.TERMINAL_SIGNIN_LOCKED"], /\{n\} min\./);
});
