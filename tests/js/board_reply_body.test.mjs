// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Home card's reply to an agent sends the answer only: a running session
// refuses provider or access changes, and the reply must not change them.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../ark_studio/web/js/board-ui.js", import.meta.url), "utf8");
const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
const ws = readFileSync(new URL("../../ark_studio/web/js/session-workspace.js", import.meta.url), "utf8");

test("board reply posts only the text", () => {
  const m = src.match(/continueSession: \(sid, text\) => call\([^]*?\}\),/);
  assert.ok(m, "continueSession helper");
  assert.match(m[0], /body: \{ text \}/);
  assert.doesNotMatch(m[0], /access_mode|platform|model/);
});

test("session preview: clamped only while folded, end visible", () => {
  assert.doesNotMatch(css, /,\.mb-preview\{max-height/);
  assert.match(css, /\.mb-preview\.folded\{[^}]*justify-content:flex-end/);
});

test("docked session pane has no height grip", () => {
  assert.match(ws, /const resizer = docked \? null :/);
});

test("continuing a finished session clears its answer box", () => {
  const m = src.match(/const next = input\(t\("mb\.continue_placeholder"\)\);[^]*?onDone\(m\);/);
  assert.ok(m, "continue block");
  assert.match(m[0], /sent\(\);/);
});
