// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";

const read = (path) => fs.readFileSync(new URL(path, import.meta.url), "utf8");

test("roadmap empty state exposes the scheduled-task settings action", () => {
  const roadmap = read("../../ark_studio/web/js/graph-roadmap.js");
  assert.match(roadmap, /onOpenSettings/);
  assert.match(roadmap, /graph-roadmap-settings/);
  assert.match(roadmap, /graph\.roadmap\.open_settings/);
});

test("inspector tag editor uses the floating tag picker and add button (T-1021)", () => {
  const inspector = read("../../ark_studio/web/js/inspector.js");
  assert.doesNotMatch(inspector, /class: "tag-input"/);
  assert.match(inspector, /class: "btn sm ghost tag-add"/);
  assert.match(inspector, /openTagPicker\(/);
});
