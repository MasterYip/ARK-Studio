// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/session_view_teardown.test.mjs
// T-0191 (memory): every visit to Execute › Runs built a new session
// workspace that was never destroyed.  Its window/document listeners
// (popstate, ark:agents-changed, the activity chips' pointerdown) and its
// poll timer kept each old workspace, with its whole transcript DOM, in
// memory: ~10k DOM nodes and ~800 listeners more per round in a headless
// Chromium probe.  The project picker's board entry also kept one window
// listener (and the closed picker) per open.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

const src = (path) => readFileSync(new URL(`../../ark_studio/web/js/${path}`, import.meta.url), "utf8");

function body(source, start) {
  const at = source.indexOf(start);
  assert.ok(at >= 0, `missing ${start}`);
  let depth = 0;
  for (let i = source.indexOf("{", at); i < source.length; i++) {
    if (source[i] === "{") depth++;
    else if (source[i] === "}" && --depth === 0) return source.slice(at, i + 1);
  }
  throw new Error(`unbalanced ${start}`);
}

test("leaving the Runs page destroys its session workspace", () => {
  const view = body(src("views/tasks.js"), "function sessionsView(");
  const stop = body(view, "const stop = () =>");
  assert.match(stop, /unsubscribe\(\)/);
  assert.match(stop, /workspace\.destroy\(\)/);
  assert.match(view, /sessionsTimer = stop;/);
});

test("the session workspace's destroy removes every global listener it added", () => {
  const ws = src("session-workspace.js");
  const destroy = body(ws, "    destroy() {");
  assert.match(destroy, /if \(destroyed\) return;/, "destroy runs once");
  assert.match(destroy, /removeEventListener\("popstate", onHistory\)/);
  assert.match(destroy, /removeEventListener\(SESSION_NOTICES, onNotices\)/);
  assert.match(destroy, /external\.destroy\(\)/);
  assert.match(destroy, /activityChips\.destroy\(\)/);
  assert.match(destroy, /clearInterval\(externalTimer\)/);
});

test("the agent conversation and the activity chips can be torn down", () => {
  const conv = body(src("agent-conversation.js"), "    destroy() {");
  assert.match(conv, /removeEventListener\("ark:agents-changed", onAgents\)/);
  const chips = body(src("session-activity.js"), "    destroy() {");
  assert.match(chips, /removeEventListener\("pointerdown", onPointerDown, true\)/);
  assert.match(chips, /clearInterval\(ticker\)/);
});

test("the project picker's board entry stops listening once the picker closed", () => {
  const entry = body(src("board-ui.js"), "export function boardPickerEntry(");
  assert.match(entry, /removeEventListener\("ark:myboard", sync\)/);
});
