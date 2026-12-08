// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";
import {
  terminalTheme, socketUrl, reconnectDelay, terminalKeyAction, tabLabel, nextActive, exitNotice, clampFontSize,
} from "../../ark_studio/web/js/terminal-model.js";

const key = (k, mods = {}) => ({ type: "keydown", key: k, ctrlKey: false, shiftKey: false, altKey: false, metaKey: false, ...mods });

test("socket URL: ws for http, wss for https, ticket and offset added, token kept", () => {
  assert.equal(socketUrl("http://127.0.0.1:8765/api/workspace/terminals/shells/sh_1/ws", "abc", 42),
    "ws://127.0.0.1:8765/api/workspace/terminals/shells/sh_1/ws?ticket=abc&offset=42");
  const u = new URL(socketUrl("https://ark.example/ark/api/x/ws?mobile_token=t", "k", -5));
  assert.equal(u.protocol, "wss:");
  assert.equal(u.pathname, "/ark/api/x/ws");
  assert.equal(u.searchParams.get("mobile_token"), "t");
  assert.equal(u.searchParams.get("offset"), "0");
});

test("reconnect backoff doubles up to 8 s", () => {
  assert.deepEqual([0, 1, 2, 3, 4, 9].map(reconnectDelay), [500, 1000, 2000, 4000, 8000, 8000]);
});

test("Ctrl+C copies only with a selection; Ctrl+Shift+C/V copy and paste", () => {
  assert.equal(terminalKeyAction(key("c", { ctrlKey: true })), "");
  assert.equal(terminalKeyAction(key("c", { ctrlKey: true }), { hasSelection: true }), "copy");
  assert.equal(terminalKeyAction(key("C", { ctrlKey: true, shiftKey: true })), "copy");
  assert.equal(terminalKeyAction(key("V", { ctrlKey: true, shiftKey: true })), "paste");
  assert.equal(terminalKeyAction(key("v", { ctrlKey: true })), "paste");
  assert.equal(terminalKeyAction(key("F", { ctrlKey: true, shiftKey: true })), "find");
  assert.equal(terminalKeyAction(key("d", { ctrlKey: true })), "");      // Ctrl+D reaches the shell
  assert.equal(terminalKeyAction(key("z", { ctrlKey: true })), "");      // Ctrl+Z too
  assert.equal(terminalKeyAction(key("f", { ctrlKey: true })), "");      // readline forward-char
  assert.equal(terminalKeyAction({ ...key("v", { ctrlKey: true }), type: "keyup" }), "");
  assert.equal(terminalKeyAction(key("c", { metaKey: true }), { mac: true, hasSelection: true }), "copy");
  assert.equal(terminalKeyAction(key("c", { ctrlKey: true }), { mac: true, hasSelection: true }), "");
});

test("theme follows the palette and has all ANSI colours", () => {
  const dark = terminalTheme(true, { "--bg2": " #010203 ", "--ink": "#fff" });
  assert.equal(dark.background, "#010203");
  assert.equal(dark.foreground, "#fff");
  const light = terminalTheme(false, {});
  assert.equal(light.background, "#ffffff");
  for (const theme of [dark, light]) {
    for (const name of ["black", "red", "green", "yellow", "blue", "magenta", "cyan", "white"]) {
      assert.ok(theme[name] && theme[`bright${name[0].toUpperCase()}${name.slice(1)}`], name);
    }
  }
});

test("tabs: labels, the next active tab, exit lines, font bounds", () => {
  assert.equal(tabLabel({ title: " build ", shell: "bash" }), "build");
  assert.equal(tabLabel({ shell: "pwsh" }), "pwsh");
  assert.equal(nextActive(["a", "b", "c"], "b", "b"), "c");
  assert.equal(nextActive(["a", "b", "c"], "c", "c"), "b");
  assert.equal(nextActive(["a", "b", "c"], "a", "c"), "c");
  assert.equal(nextActive(["a"], "a", "a"), "");
  const t = (k, p) => `${k}:${p ? p.code : ""}`;
  assert.equal(exitNotice(3, "exited", t), "terminal.exited:3");
  assert.equal(exitNotice(0, "detached", t), "terminal.ended_detached:");
  assert.equal(exitNotice(0, "server_shutdown", t), "terminal.ended_server:");
  assert.deepEqual([clampFontSize("x"), clampFontSize(2), clampFontSize(40), clampFontSize(14.4)], [13, 8, 28, 14]);
});
