// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The context menu is appended to <body>; it must paint above the image
// lightbox overlay. Regression for the "right-click menu disappeared" report.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");

function zIndex(selector) {
  const match = new RegExp(selector.replace(/[.*+?^${}()|[\]\\]/g, "\\$&") + "\\s*\\{[^}]*z-index:\\s*(\\d+)").exec(css);
  return match ? Number(match[1]) : null;
}

test("context menu paints above the image lightbox overlay", () => {
  const menu = zIndex(".graph-menu");
  const overlay = zIndex(".iv-overlay");
  assert.ok(menu !== null, ".graph-menu must declare a z-index");
  assert.ok(overlay !== null, ".iv-overlay must declare a z-index");
  assert.ok(menu > overlay, `context menu z-index ${menu} must exceed lightbox ${overlay}`);
});
