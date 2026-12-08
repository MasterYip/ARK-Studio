// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Page zoom in the desktop app (ark_studio/desktop/src-tauri/src/shell.js,
// page_zoom in lib.rs): the webviews have no zoom keys of their own.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const read = (p) => readFileSync(new URL(`../../ark_studio/desktop/src-tauri/${p}`, import.meta.url), "utf8");
const shell = read("src/shell.js");
const lib = read("src/lib.rs");
const windowNav = read("src/window_nav.rs");
const build = read("build.rs");
const settings = read("src/settings.rs");
const bundled = JSON.parse(read("capabilities/bundled.json"));
const block = shell.match(/\/\/ page-zoom:begin\r?\n([\s\S]*?)\/\/ page-zoom:end/);
assert.ok(block, "shell.js keeps the page zoom rules between page-zoom markers");
const { pageZoomKey, pageZoomWheel } = new Function(`${block[1]}; return { pageZoomKey, pageZoomWheel };`)();

const key = (k, code, extra = {}) => ({ key: k, code, ctrlKey: true, metaKey: false, altKey: false, shiftKey: false, ...extra });

test("Ctrl+= / Ctrl++ / numpad + zoom in", () => {
  assert.equal(pageZoomKey(key("=", "Equal")), "in");
  assert.equal(pageZoomKey(key("+", "Equal", { shiftKey: true })), "in");
  assert.equal(pageZoomKey(key("+", "NumpadAdd")), "in");
  // Layouts with "+" on another key (German).
  assert.equal(pageZoomKey(key("+", "BracketRight")), "in");
});

test("Ctrl+- / numpad - zoom out, Ctrl+0 resets", () => {
  assert.equal(pageZoomKey(key("-", "Minus")), "out");
  assert.equal(pageZoomKey(key("-", "NumpadSubtract")), "out");
  assert.equal(pageZoomKey(key("0", "Digit0")), "reset");
  assert.equal(pageZoomKey(key("0", "Numpad0")), "reset");
});

test("other keys and modifiers are left to the page", () => {
  assert.equal(pageZoomKey(key("1", "Digit1")), "");
  assert.equal(pageZoomKey(key("=", "Equal", { ctrlKey: false })), "");
  assert.equal(pageZoomKey(key("=", "Equal", { altKey: true })), "");
});

test("macOS uses Cmd", () => {
  assert.equal(pageZoomKey(key("=", "Equal", { ctrlKey: false, metaKey: true }), true), "in");
  assert.equal(pageZoomKey(key("=", "Equal"), true), "");
});

test("a wheel notch is one level; a pinch adds up first", () => {
  assert.deepEqual(pageZoomWheel(0, { deltaY: -100 }), { acc: 0, op: "in" });
  assert.deepEqual(pageZoomWheel(0, { deltaY: 100 }), { acc: 0, op: "out" });
  assert.deepEqual(pageZoomWheel(0, { deltaY: 3, deltaMode: 1 }), { acc: 0, op: "out" });
  let acc = 0;
  const ops = [];
  for (let i = 0; i < 10; i++) {
    const r = pageZoomWheel(acc, { deltaY: -8 });
    acc = r.acc;
    if (r.op) ops.push(r.op);
  }
  assert.deepEqual(ops, ["in"]);
});

test("the shell leaves keys and wheels the page handled (graph, text size)", () => {
  assert.match(shell, /addEventListener\("keydown", function \(e\) \{\s*if \(e\.defaultPrevented\) return;/);
  assert.match(shell, /addEventListener\("wheel", function \(e\) \{\s*if \(!e\.ctrlKey \|\| e\.defaultPrevented\) return;/);
  assert.match(shell, /invoke\("page_zoom", \{ op: "apply" \}\)/);
});

test("page_zoom is registered, granted and remembered per window", () => {
  assert.match(build, /"page_zoom"/);
  assert.match(lib, /generate_handler!\[[\s\S]*page_zoom,/);
  assert.match(lib, /const WINDOW_PERMISSIONS[^;]*"allow-page-zoom"/);
  assert.ok(bundled.permissions.includes("allow-page-zoom"));
  assert.match(windowNav, /fn page_zoom\([\s\S]*?webview\.set_zoom\(level\)/);
  assert.match(settings, /pub page_zoom: std::collections::BTreeMap<String, f64>/);
});
