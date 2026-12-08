// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { join, dirname } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const css = readFileSync(join(root, "ark_studio/web/css/app.css"), "utf8");

test("T-0356: Editor node page uses container queries and minmax(0, 1fr) to prevent horizontal clipping with both sidebars open", () => {
  assert.match(css, /\.nd-scroll\s*\{[^}]*overflow-x:\s*hidden[^}]*container-type:\s*inline-size[^}]*container-name:\s*ndscroll/);
  assert.match(css, /\.nd-page\s*\{[^}]*width:\s*100%[^}]*min-width:\s*0/);
  assert.match(css, /\.nd-link-cols\s*\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\)\s+minmax\(0,\s*1fr\)/);
  assert.match(css, /\.nd-link-cols\s*>\s*div\s*\{[^}]*min-width:\s*0/);
  assert.match(css, /@container\s+ndscroll\s*\(max-width:\s*900px\)\s*\{[\s\S]*?\.nd-link-cols\s*\{\s*grid-template-columns:\s*minmax\(0,\s*1fr\)/);
  assert.match(css, /@container\s+ndscroll\s*\(max-width:\s*720px\)\s*\{[\s\S]*?\.nd-body,\s*\.nd-body\.mode-split\s*\{\s*grid-template-columns:\s*minmax\(0,\s*1fr\)/);
  assert.match(css, /@container\s+edview\s*\(max-width:\s*760px\)/);
  assert.match(css, /\.nd-comments\s+\.comment-body[^}]*overflow-wrap:\s*anywhere/);
  assert.match(css, /\.nd-split-host\s*>\s*\.nd-scroll\s*\{[^}]*overflow-x:\s*hidden/);
});
