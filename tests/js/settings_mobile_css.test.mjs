// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const ROOT = path.resolve(import.meta.dirname, "../..");
const APP_CSS = fs.readFileSync(path.join(ROOT, "ark_studio/web/css/app.css"), "utf8");
const MOBILE_CSS = fs.readFileSync(path.join(ROOT, "ark_studio/web/css/mobile.css"), "utf8");

function extractMediaBlocks(css, query) {
  const blocks = [];
  const escaped = query.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const re = new RegExp(`@media\\s*${escaped}\\s*\\{`, "g");
  let match;
  while ((match = re.exec(css)) !== null) {
    let depth = 1;
    let i = match.index + match[0].length;
    while (i < css.length && depth > 0) {
      if (css[i] === "{") depth += 1;
      else if (css[i] === "}") depth -= 1;
      i += 1;
    }
    blocks.push({ start: match.index, body: css.slice(match.index + match[0].length, i - 1) });
  }
  return blocks;
}

test("Settings <= 900px horizontal nav keeps .settings-simple-hint inline without vertical stretching (Bug A)", () => {
  const baseHintIdx = APP_CSS.indexOf(".settings-simple-hint{");
  assert.ok(baseHintIdx >= 0, "base .settings-simple-hint rule must exist in app.css");

  const media900 = extractMediaBlocks(APP_CSS, "(max-width:900px)");
  assert.ok(media900.length > 0, "app.css must have @media(max-width:900px) blocks");

  const navFootFixed = media900.some((b) =>
    /\.settings-nav-foot\{[^}]*flex:\s*0\s+0\s+auto/.test(b.body)
  );
  assert.ok(navFootFixed, ".settings-nav-foot must set flex:0 0 auto inside @media(max-width:900px)");

  const hintOverrideAfterBase = media900.some((b) =>
    b.start > baseHintIdx &&
    /\.settings-simple-hint\{[^}]*flex:\s*0\s+0\s+auto[^}]*flex-direction:\s*row[^}]*white-space:\s*nowrap/.test(b.body)
  );
  assert.ok(
    hintOverrideAfterBase,
    ".settings-simple-hint must have a @media(max-width:900px) override AFTER its base rule with flex:0 0 auto, flex-direction:row, and white-space:nowrap"
  );
});

test("Settings <= 900px active indicator matches desktop .settings-nav-items specificity (Bug B)", () => {
  // Desktop rule uses 4 classes (.settings-page .settings-nav-items .settings-nav-item.active::before)
  assert.match(
    APP_CSS,
    /\.settings-page\s+\.settings-nav-items\s+\.settings-nav-item\.active::before\{left:-9px;top:4px;bottom:4px\}/,
    "desktop vertical tree indicator for .settings-nav-items must remain intact"
  );

  const media900 = extractMediaBlocks(APP_CSS, "(max-width:900px)");
  const mobileIndicatorRule = media900.find((b) =>
    /\.settings-page\s+\.settings-nav-items\s+\.settings-nav-item\.active::before\s*\{[^}]*top:\s*auto/.test(b.body)
  );
  assert.ok(
    mobileIndicatorRule,
    "@media(max-width:900px) must override .settings-page .settings-nav-items .settings-nav-item.active::before with top:auto"
  );

  const ruleMatch = mobileIndicatorRule.body.match(
    /\.settings-page\s+\.settings-nav-items\s+\.settings-nav-item\.active::before\s*\{([^}]*)\}/
  );
  assert.ok(ruleMatch, "expected nested active::before declaration block");
  const decls = ruleMatch[1];
  assert.match(decls, /left:\s*\d+px/, "mobile indicator left must be non-negative");
  assert.match(decls, /right:\s*\d+px/, "mobile indicator right must be non-negative");
  assert.match(decls, /bottom:\s*\d+px/, "mobile indicator must anchor to bottom");
  assert.match(decls, /height:\s*2px/, "mobile indicator must be horizontal 2px bar");
});

test("Settings <= 560px column rows reset flex-basis so .settings-row-main never expands vertically", () => {
  const media560 = extractMediaBlocks(APP_CSS, "(max-width:560px)");
  assert.ok(
    media560.some((b) => /\.settings-row-main[^}]*flex:\s*0\s+0\s+auto/.test(b.body)),
    "@media(max-width:560px) must reset .settings-row-main flex to 0 0 auto when .settings-row switches to flex-direction:column"
  );
});

test("mobile.css aligns .settings-search and .settings-simple-hint with 40px nav pills", () => {
  assert.match(MOBILE_CSS, /\.settings-search\s*\{\s*height:\s*40px;/);
  assert.match(MOBILE_CSS, /\.settings-page\s+\.settings-simple-hint\s*\{\s*min-height:\s*40px;/);
});
