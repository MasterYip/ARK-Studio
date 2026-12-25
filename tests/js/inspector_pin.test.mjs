// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/inspector_pin.test.mjs
// Inspector Pin button on a floating drawer auto-opens a closed right sidebar
// and brings the Details view forward even when another view was active.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import {
  createWorkbench,
  activateView,
  setContainerVisible,
  moveView,
  displayedViews,
  toggleSectionCollapsed,
} from "../../ark_studio/web/js/workbench-model.js";

const inspectorSrc = await readFile(
  new URL("../../ark_studio/web/js/inspector.js", import.meta.url),
  "utf8",
);

test("inspector.js imports showView and calls showView('details', true) when options.revealPane is true", () => {
  assert.match(
    inspectorSrc,
    /import\s*\{[^}]*\bshowView\b[^}]*\}\s*from\s*["']\.\/workbench\.js["']/,
    "inspector.js must import showView from ./workbench.js",
  );
  const start = inspectorSrc.indexOf("export async function openInspector");
  const end = inspectorSrc.indexOf("export function closeInspector", start);
  assert.ok(start >= 0 && end > start, "openInspector block found");
  const openBody = inspectorSrc.slice(start, end);
  assert.match(
    openBody,
    /if\s*\(\s*docked\s*&&\s*shellActive\(\)\s*\)\s*\{\s*if\s*\(\s*options\.revealPane\s*\)\s*showView\(\s*["']details["']\s*,\s*true\s*\);/,
    "openInspector must call showView('details', true) when options.revealPane is true",
  );
  assert.match(
    openBody,
    /else\s+revealView\(\s*["']details["']\s*,\s*\{\s*unless:\s*\[\s*["']localgraph["']\s*,\s*["']sessions["']\s*\]\s*\}\s*\);/,
    "non-explicit opens must keep revealView with unless: ['localgraph', 'sessions']",
  );
});

test("T-0974: Inspector header removes pin/share buttons and exposes icon-only Open in Editor button", () => {
  assert.ok(!inspectorSrc.includes("const pinBtn = h("), "pinBtn must be removed from inspector.js");
  assert.ok(!inspectorSrc.includes("inspectorUnitShareBtn"), "share button must be removed from inspector.js topbar");
  const start = inspectorSrc.indexOf("const openEditorBtn =");
  const end = inspectorSrc.indexOf("const enterEdit =", start);
  assert.ok(start >= 0 && end > start, "openEditorBtn block found");
  const btnBlock = inspectorSrc.slice(start, end);
  assert.match(btnBlock, /"data-inspector-open-editor":\s*"1"/);
  assert.match(btnBlock, /class:\s*"icon-btn inspector-open-editor"/);
  assert.match(btnBlock, /title:\s*t\("editor\.open_in_editor"\)/);
  assert.match(btnBlock, /openUnitInEditor\(ctx,\s*unit\)/);
  assert.match(btnBlock, /icon\("edit",\s*"sm"\)\)\s*:\s*null;/);
  assert.match(inspectorSrc, /inspectorDispatchBtn\(ctx,\s*unit,\s*preview\),\s*openEditorBtn,\s*jumpCommentsBtn/);
});

test("activateView(layout, 'details') opens a closed right sidebar and activates details over localgraph or sessions", () => {
  // Case 1: 'localgraph' active in right sidebar, then right sidebar closed.
  let layout = createWorkbench();
  layout = activateView(layout, "localgraph");
  layout = setContainerVisible(layout, "right", false);
  assert.equal(layout.containers.right.visible, false);
  assert.equal(layout.containers.right.active, "localgraph");

  const openedFromLocalGraph = activateView(layout, "details");
  assert.equal(openedFromLocalGraph.containers.right.visible, true);
  assert.equal(openedFromLocalGraph.containers.right.active, "details");
  assert.equal(openedFromLocalGraph.containers.right.sections[0].active, "details");
  assert.deepEqual(displayedViews(openedFromLocalGraph, "right"), ["details"]);

  // Case 2: 'sessions' placed in right sidebar and active, then right sidebar closed.
  let withSessions = moveView(createWorkbench(), "sessions", "right");
  withSessions = activateView(withSessions, "sessions");
  withSessions = setContainerVisible(withSessions, "right", false);
  assert.equal(withSessions.containers.right.visible, false);
  assert.equal(withSessions.containers.right.active, "sessions");

  const openedFromSessions = activateView(withSessions, "details");
  assert.equal(openedFromSessions.containers.right.visible, true);
  assert.equal(openedFromSessions.containers.right.active, "details");
  assert.equal(openedFromSessions.containers.right.sections[0].active, "details");
  assert.deepEqual(displayedViews(openedFromSessions, "right"), ["details"]);

  // Case 3: collapsed details section in a closed right sidebar is expanded and shown.
  let collapsed = toggleSectionCollapsed(layout, "right", 0, true);
  const expanded = activateView(collapsed, "details");
  assert.equal(expanded.containers.right.visible, true);
  assert.equal(expanded.containers.right.active, "details");
  assert.equal(expanded.containers.right.sections[0].collapsed, undefined);
});
