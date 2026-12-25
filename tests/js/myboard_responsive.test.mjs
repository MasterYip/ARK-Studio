// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const cssPath = path.join(ROOT, "ark_studio/web/css/myboard-responsive.css");
const css = fs.readFileSync(cssPath, "utf8");

test("myboard-responsive.css defines ov container on .myboard-page and prevents vertical segmented button crush", () => {
  assert.match(css, /\.myboard-page\s*\{[^}]*container:\s*ov\s*\/\s*inline-size/s);
  assert.match(css, /\.mb-view-switch\s+\.seg-btn\s*\{[^}]*white-space:\s*nowrap/s);
  assert.match(css, /@container\s+hero\s*\(max-width:\s*520px\)\s*\{[^}]*\.hero-actions\.ov-actions\.mb-hero-actions\s*\{[^}]*flex-wrap:\s*wrap/s);
});

test("myboard-responsive.css adapts MyBoard hero row, runtime monitors, and cards via container queries", () => {
  assert.match(css, /@container\s+ov\s*\(max-width:\s*860px\)\s*\{[^}]*\.mb-unified-top\s*\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\)/s);
  assert.match(css, /@container\s+ov\s*\(max-width:\s*1020px\)\s*\{[^}]*\.hw-runtime-grid\.has-devices\s*\{[^}]*grid-template-columns:\s*repeat\(2,\s*minmax\(0,\s*1fr\)\)/s);
  assert.match(css, /@container\s+ov\s*\(max-width:\s*660px\)\s*\{[^}]*\.hw-runtime-grid\.has-devices\s*\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\)/s);
  assert.match(css, /@container\s+hwcard\s*\(max-width:\s*400px\)\s*\{[^}]*\.hw-action-strip/s);
});
