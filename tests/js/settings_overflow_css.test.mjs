// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const ROOT = path.resolve(import.meta.dirname, "../..");
const APP_CSS = fs.readFileSync(path.join(ROOT, "ark_studio/web/css/app.css"), "utf8");
const SETTINGS_JS = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/settings.js"), "utf8");
const SETTINGS_LAYOUT_JS = fs.readFileSync(path.join(ROOT, "ark_studio/web/js/views/settings-layout-model.js"), "utf8");

function extractContainerBlocks(css, header) {
  const blocks = [];
  const escaped = header.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const re = new RegExp(`@container\\s+${escaped}\\s*\\{`, "g");
  let match;
  while ((match = re.exec(css)) !== null) {
    let depth = 1;
    let i = match.index + match[0].length;
    while (i < css.length && depth > 0) {
      if (css[i] === "{") depth += 1;
      else if (css[i] === "}") depth -= 1;
      i += 1;
    }
    blocks.push(css.slice(match.index + match[0].length, i - 1));
  }
  return blocks;
}

test("Settings shell and content declare CSS inline-size containers and block horizontal drift", () => {
  assert.match(APP_CSS, /\.settings-page\{[^}]*container-type:\s*inline-size[^}]*container-name:\s*settings-page/);
  assert.match(APP_CSS, /\.settings-page\s+\.settings-content\{[^}]*container-type:\s*inline-size[^}]*container-name:\s*settings-content/);
  assert.match(APP_CSS, /\.settings-page\.settings-panes\s+\.settings-content\{[^}]*overflow-y:\s*auto[^}]*overflow-x:\s*hidden/);
});

test("Mobile pairing code, URL and action bar styles exist in app.css for all viewport widths", () => {
  assert.match(APP_CSS, /\.mobile-pair-code,\s*\.mobile-tunnel-command\{[^}]*word-break:\s*break-all[^}]*overflow-wrap:\s*anywhere/);
  assert.match(APP_CSS, /\.mobile-pair-url\{[^}]*word-break:\s*break-all[^}]*overflow-wrap:\s*anywhere/);
  assert.match(APP_CSS, /\.mobile-actions\{[^}]*display:\s*flex[^}]*flex-wrap:\s*wrap/);
});

test("Settings container queries adapt narrow 3-column workbench panes", () => {
  const page860 = extractContainerBlocks(APP_CSS, "settings-page (max-width:860px)");
  assert.ok(page860.some((b) => /\.settings-page\s+\.settings-shell\{[^}]*grid-template-columns:\s*180px\s+minmax\(0,\s*1fr\)/.test(b)));

  const page639 = extractContainerBlocks(APP_CSS, "settings-page (max-width:639px)");
  assert.ok(page639.some((b) =>
    /\.settings-page\s+\.settings-shell\{[^}]*display:\s*block/.test(b) &&
    /\.settings-page\s+\.settings-nav\{[^}]*flex-direction:\s*row/.test(b) &&
    /\.settings-page\s+\.settings-nav-group\{[^}]*width:\s*auto/.test(b)
  ));

  const content720 = extractContainerBlocks(APP_CSS, "settings-content (max-width:720px)");
  assert.ok(content720.some((b) =>
    /\.projects-row\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\)\s+auto/.test(b) &&
    /\.settings-grid\{[^}]*grid-template-columns:\s*1fr/.test(b)
  ));

  const content600 = extractContainerBlocks(APP_CSS, "settings-content (max-width:600px)");
  assert.ok(content600.some((b) =>
    /\.mobile-qr-card\{[^}]*grid-template-columns:\s*1fr/.test(b) &&
    /\.settings-grid-3\{[^}]*grid-template-columns:\s*1fr/.test(b) &&
    /\.worktree-create\{[^}]*grid-template-columns:\s*1fr/.test(b)
  ));

  const content480 = extractContainerBlocks(APP_CSS, "settings-content (max-width:480px)");
  assert.ok(content480.some((b) =>
    /\.arrow-relation-row\{[^}]*grid-template-columns:\s*repeat\(2,\s*minmax\(0,\s*1fr\)\)/.test(b) &&
    /\.settings-kv\{[^}]*grid-template-columns:\s*1fr/.test(b)
  ));
});

test("Settings fitShell checks container width and observes page resize", () => {
  assert.match(SETTINGS_LAYOUT_JS, /SETTINGS_MIN_PANES_WIDTH\s*=\s*640/);
  assert.match(SETTINGS_LAYOUT_JS, /pageResizeObserver\s*=\s*new RO\(/);
  assert.match(SETTINGS_LAYOUT_JS, /pageResizeObserver\.observe\(page\)/);
  assert.match(SETTINGS_JS, /mountSettingsShellLayout\(/);
});
