// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Top bar: refresh left of the inbox; the board across projects highlights
// its own button, not the Home tab.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const app = readFileSync(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");

test("sync sits before the inbox and Simple Mode hides topbar & project switcher inbox buttons", () => {
  assert.match(app, /    sync,\n    uiMode === "simple" \? null : inboxButton\(ctx\),\n    S\.session\?\.local \? null : syncBoardButton\(boardButton\(\)\),/);
  assert.match(app, /getUiMode\(S\.session\?\.user\) === "simple" \? null : h\("button", \{ class: "btn ghost", type: "button", "data-menu-action": "inbox"/);
  assert.match(app, /getUiMode\(S\.session\?\.user\) === "simple" \? null : h\("button", \{ class: "btn ghost", onclick: act\(\(\) => openInbox\(ctx\)\) \}/);
});

test("myboard highlights the board button, not Home", () => {
  assert.match(app, /function topTabWorkspace\(\) \{\n  return S\.tab === "myboard" \? "" : workspaceForTab\(S\.tab\);/);
  assert.match(app, /class: `tab \$\{isTopTabActive\(id, topTabWorkspace\(\), S\.taskView, uiMode\) \? "active" : ""\}`/);
  assert.match(app, /const activeWorkspace = topTabWorkspace\(\);/);
});
