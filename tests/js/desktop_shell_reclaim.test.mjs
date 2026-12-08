// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The desktop shell's one automatic retry on the local gate's "not the app"
// page (ark_studio/desktop/src-tauri/src/shell.js, reclaimTarget).
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

const source = readFileSync(new URL("../../ark_studio/desktop/src-tauri/src/shell.js", import.meta.url), "utf8");
const block = source.match(/\/\/ reclaim:begin\r?\n([\s\S]*?)\/\/ reclaim:end/);
assert.ok(block, "shell.js keeps reclaimTarget between reclaim markers");
const reclaimTarget = new Function(`${block[1]}; return reclaimTarget;`)();

const loc = (href) => new URL(href);
const NOW = 1_800_000_000_000;

test("the refused main window reopens the same path once", () => {
  assert.equal(reclaimTarget("main", true, loc("http://127.0.0.1:18890/#/units/u1"), null, NOW), "/#/units/u1");
  assert.equal(reclaimTarget("main", true, loc("http://127.0.0.1:18890/settings?x=1"), "", NOW), "/settings?x=1");
  // a refused claim address: its next, never the claim again
  const claim = "http://127.0.0.1:18890/__ark_desktop/api/claim?t=1.n.s&next=%2F%23%2Fgraph";
  assert.equal(reclaimTarget("main", true, loc(claim), null, NOW), "/#/graph");
  assert.equal(reclaimTarget("main", true, loc("http://127.0.0.1:18890/__ark_desktop/claim?t=1"), null, NOW), "/");
});

test("no loop: a second refusal within a minute stays on the page", () => {
  assert.equal(reclaimTarget("main", true, loc("http://127.0.0.1:18890/"), String(NOW - 5000), NOW), "");
  assert.equal(reclaimTarget("main", true, loc("http://127.0.0.1:18890/"), String(NOW - 61000), NOW), "/");
});

test("other pages and windows are left alone", () => {
  assert.equal(reclaimTarget("main", false, loc("http://127.0.0.1:18890/"), null, NOW), "");
  assert.equal(reclaimTarget("settings", true, loc("http://127.0.0.1:18890/"), null, NOW), "");
});
