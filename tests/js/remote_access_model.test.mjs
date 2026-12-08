// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";

import {
  PASSWORD_MIN, passwordProblem, passwordStrength, usernameProblem, accountFormProblem,
  isLoopbackHostname, remoteAccessOffered, remoteAccessView, remoteAddress,
} from "../../ark_studio/web/js/remote-access-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

// The same answers as PasswordProblem in remote_access.go (remote_access_test.go).
test("password rules mirror the server", () => {
  assert.equal(PASSWORD_MIN, 12);
  const cases = {
    "short1A!": "PASSWORD_TOO_SHORT",
    lowercasewords: "PASSWORD_WEAK",
    aaaaaaaaaaaaaaaa: "PASSWORD_REPETITIVE",
    "Alice-2026-secret": "PASSWORD_HAS_USERNAME",
    "MyPassword-2026!": "PASSWORD_COMMON",
    "Correct-Horse-42": "",
    "four random words here": "",
    "Zq9-wbx-Lmn": "PASSWORD_TOO_SHORT",
  };
  for (const [pw, code] of Object.entries(cases)) assert.equal(passwordProblem("alice", pw), code, pw);
  assert.equal(passwordProblem("alice", "x".repeat(600) + "é".repeat(300)), "PASSWORD_TOO_LONG");
  // Letters that are neither upper nor lower case count as "other".
  assert.equal(passwordProblem("alice", "远程访问密码abcdef12"), "PASSWORD_COMMON");
  assert.equal(passwordProblem("alice", "远程访问密码xyzw12"), "");
});

test("strength meter and form", () => {
  assert.deepEqual(passwordStrength("alice", ""), { level: 0, code: "" });
  assert.equal(passwordStrength("alice", "short").level, 1);
  assert.equal(passwordStrength("alice", "Correct-Horse-42").level, 3);
  assert.equal(passwordStrength("alice", "Corr3ct-Hors!").level, 2);
  assert.equal(usernameProblem("alice"), "");
  assert.equal(usernameProblem("Local"), "INVALID_USERNAME");
  assert.equal(usernameProblem("has space"), "INVALID_USERNAME");
  assert.equal(accountFormProblem({ username: "alice", password: "Correct-Horse-42", confirm: "Correct-Horse-42" }), "");
  assert.equal(accountFormProblem({ username: "alice", password: "Correct-Horse-42", confirm: "Correct-Horse-43" }), "PASSWORD_MISMATCH");
  assert.equal(accountFormProblem({ username: "", password: "Correct-Horse-42", confirm: "Correct-Horse-42" }), "INVALID_USERNAME");
});

test("the page is offered on a local ARK only", () => {
  assert.ok(isLoopbackHostname("127.0.0.1") && isLoopbackHostname("localhost") && isLoopbackHostname("[::1]"));
  assert.ok(!isLoopbackHostname("ark.example.com"));
  assert.ok(remoteAccessOffered({ local: true }));
  assert.ok(!remoteAccessOffered({ hostname: "ark.example.com", local: false }));
  assert.ok(remoteAccessOffered({ hostname: "127.0.0.1" }));
  assert.ok(!remoteAccessOffered({ hostname: "ark.example.com" }));
});

test("view steps", () => {
  assert.equal(remoteAccessView(null).step, "unavailable");
  assert.equal(remoteAccessView({ available: false, reason: "accounts" }).step, "unavailable");
  assert.equal(remoteAccessView({ available: true, accounts: { enabled: false } }).step, "account");
  assert.equal(remoteAccessView({ available: true, accounts: { enabled: true }, tunnel: { enabled: false } }).step, "ready");
  const starting = remoteAccessView({ available: true, accounts: { enabled: true }, tunnel: { enabled: true, state: "downloading" } });
  assert.deepEqual(starting, { step: "on", stateKey: "settings.remote_access.state_starting", tone: "warn", busy: true });
  const running = { available: true, accounts: { enabled: true }, tunnel: { enabled: true, state: "running", url: "https://a-b.trycloudflare.com/" } };
  assert.equal(remoteAccessView(running).tone, "ok");
  assert.equal(remoteAddress(running), "https://a-b.trycloudflare.com/");
  assert.equal(remoteAddress({ tunnel: { enabled: true, state: "starting", url: "https://x/" } }), "");
});

test("every remote access string exists in both languages", () => {
  const panel = readFileSync(new URL("../../ark_studio/web/js/views/remote-access-panel.js", import.meta.url), "utf8");
  const model = readFileSync(new URL("../../ark_studio/web/js/remote-access-model.js", import.meta.url), "utf8");
  const used = new Set([...`${panel}\n${model}`.matchAll(/"(settings\.remote_access\.[a-z_0-9.]+)"/g)].map((m) => m[1]));
  for (const code of ["INVALID_USERNAME", "PASSWORD_TOO_SHORT", "PASSWORD_TOO_LONG", "PASSWORD_REPETITIVE",
    "PASSWORD_HAS_USERNAME", "PASSWORD_COMMON", "PASSWORD_WEAK", "PASSWORD_MISMATCH"]) used.add(`settings.remote_access.problem.${code}`);
  for (const key of ["off", "starting", "running", "error", "local"]) used.add(`settings.remote_access.state_${key}`);
  used.add("settings.remote_access.strength_2").add("settings.remote_access.strength_3").add("settings.tab.remote_access_hint");
  for (const key of used) {
    assert.ok(EN[key], `missing en: ${key}`);
    assert.ok(ZH[key], `missing zh: ${key}`);
  }
  const ours = (table) => Object.keys(table).filter((k) => k.startsWith("settings.remote_access.")).sort();
  assert.deepEqual(ours(EN), ours(ZH));
});
