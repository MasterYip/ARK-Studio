// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Answer and review note boxes fit their text: no growth on focus, no resize handle.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");

test("note boxes auto-grow instead of resizing on focus", () => {
  for (const file of ["js/board-ui.js", "js/needs-ui.js"]) {
    const src = read(file);
    assert.doesNotMatch(src, /rows = 3/, file);
    assert.match(src, /autoGrowTextarea\((el|note), \{ max: 320 \}\)/, file);
  }
  const css = read("css/app.css");
  assert.match(css, /\.mb-input\{[^}]*resize:none/);
  assert.match(css, /\.needs-inline-input\{[^}]*resize:none/);
});
