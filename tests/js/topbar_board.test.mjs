// Top bar: refresh left of the inbox; the board across projects highlights
// its own button, not the Home tab.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const app = readFileSync(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8");

test("sync sits before the inbox", () => {
  assert.match(app, /    sync,\n    inboxButton\(ctx\),\n    S\.session\?\.local \? null : syncBoardButton\(boardButton\(\)\),/);
});

test("myboard highlights the board button, not Home", () => {
  assert.match(app, /function topTabWorkspace\(\) \{\n  return S\.tab === "myboard" \? "" : workspaceForTab\(S\.tab\);/);
  assert.match(app, /class: `tab \$\{topTabWorkspace\(\) === id \? "active" : ""\}`/);
  assert.match(app, /const activeWorkspace = topTabWorkspace\(\);/);
});
