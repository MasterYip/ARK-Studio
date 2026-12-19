// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tasks by status wraps instead of scrolling sideways; the overall board folds
// projects and research lines like Needs you; Execute's tab is "Tasks".
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");
const css = read("css/app.css");
const board = read("js/board-ui.js");

test("status columns wrap, no horizontal scroll", () => {
  assert.match(css, /\.board\.board-v2\{flex-wrap:wrap;overflow-x:visible\}/);
  assert.match(css, /\.board-lanes\{overflow-x:visible\}/);
});

test("overall board: projects fold (remembered), lines fold inside as in Needs you", () => {
  assert.match(board, /ark\.globalBoardFold:/);
  assert.match(board, /needs-fold-bar mb-fold-bar/);
  // Each project shows Home's panel: its line tree, fold bar and L1 / L2.
  assert.match(board, /homeCenterPanel\(p, \{\s*onlyUnread\s*\}\)/);
});

test("Execute tab is named Tasks", () => {
  assert.match(read("js/i18n-zh.js"), /"view\.board": "任务"/);
  assert.match(read("js/i18n-en.js"), /"view\.board": "Tasks"/);
});
