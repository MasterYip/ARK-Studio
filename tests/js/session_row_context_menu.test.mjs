// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

test("session-menu.js sessionRowMenuItems binds to the hovered session and toasts copied ID", async () => {
  const menuSrc = await readFile(new URL("../../ark_studio/web/js/session-menu.js", import.meta.url), "utf8");
  assert.match(menuSrc, /export function sessionRowMenuItems\(/);
  assert.match(menuSrc, /label \? \{ heading: label \} : null/);
  assert.match(menuSrc, /const ok = await copyText\(session\.id\);/);
  assert.match(menuSrc, /ctx\.toast\?\.\(ok \? `\$\{t\("action\.copied"\)\} \$\{session\.id\}` : t\("action\.copy"\), ok \? "ok" : "err"\)/);
});

test("context-menu.js marks ctx-target and executes onClick before closing to keep clipboard gesture", async () => {
  const ctxMenuSrc = await readFile(new URL("../../ark_studio/web/js/context-menu.js", import.meta.url), "utf8");
  assert.match(ctxMenuSrc, /targetEl\?\.classList\?\.add\("ctx-target"\)/);
  assert.match(ctxMenuSrc, /marked\?\.classList\?\.remove\("ctx-target"\)/);
  assert.match(ctxMenuSrc, /try \{\s*item\.onClick\?\.\(\);\s*\} finally \{\s*close\(\);\s*\}/);
});

test("session-workspace.js binds row & tab right-click to hovered session without switching, and freezes hover repaints", async () => {
  const [wsSrc, cssSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/session-workspace.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8"),
  ]);
  assert.match(wsSrc, /let hoveringList = false;/);
  assert.match(wsSrc, /onpointerenter: \(\) => \{ hoveringList = true; \}/);
  assert.match(wsSrc, /if \(!force && held\(true\)\) return;/);
  assert.match(wsSrc, /target: event\.currentTarget,\s*items: sessionRowMenuItems\(ctx, session,/);
  assert.match(wsSrc, /function openSessionMenu\(x, y, returnFocus = null, targetSession = null\)/);
  assert.doesNotMatch(wsSrc, /if \(item\?\.kind === "session" && selectedId !== id\) \{ event\.currentTarget\.click\(\); return; \}/);
  assert.match(cssSrc, /\.sw-session\.ctx-target\{/);
});
