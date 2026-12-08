// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// A comment in the details panel refreshes the Needs you counts without
// redrawing the page under the panel.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (p) => readFileSync(new URL(`../../ark_studio/web/js/${p}`, import.meta.url), "utf8");

test("comments update counts with render: false", () => {
  assert.match(read("comments.js"), /ctx\.applyProject\(data, \{ render: false \}\)/);
  const app = read("app.js");
  assert.match(app, /function applyProject\(data, \{ render = true \} = \{\}\)/);
  assert.match(app, /if \(render\) renderRoute\(\{ keepScroll: true \}\);/);
  assert.match(app, /applyProject: \(data, opts\) => applyProject\(data, opts\)/);
});

test("Accept / Send back / Mark decided in the details panel drop the draft", () => {
  const src = read("comments.js");
  assert.match(src, /commentActionButtons\(review, addBtn, \(\) => input\.value\.trim\(\), \(\) => dropDraft\(input\)\)/);
  assert.match(src, /unit\.status = "done";\n\s+dropDraft\(input\);/);
});
