// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

const root = path.resolve("ark_studio/web/js");

test("T-0429: session-sidebar gear & more launch buttons pass reveal:'sidebar' and onLaunched callback to switch off New Session", () => {
  const src = fs.readFileSync(path.join(root, "session-sidebar.js"), "utf8");
  const idxList = [];
  let pos = 0;
  while (true) {
    const idx = src.indexOf("ctx.openSessionLaunch?.({", pos);
    if (idx < 0) break;
    idxList.push(idx);
    pos = idx + 1;
  }
  assert.ok(idxList.length >= 2, `expected at least 2 openSessionLaunch calls in session-sidebar.js, found ${idxList.length}`);
  for (const idx of idxList) {
    const snippet = src.slice(idx, idx + 450);
    assert.match(snippet, /reveal:\s*"sidebar"/, "openSessionLaunch from sidebar must request sidebar reveal");
    assert.match(snippet, /onLaunched:\s*onModalLaunched/, "openSessionLaunch from sidebar must pass onLaunched callback");
  }
  assert.match(src, /selected\(enriched\.id\)/, "onModalLaunched must switch selection to the newly created session");
  assert.match(src, /if \(selectedId === NEW_SESSION\) \{\s*dropDraft\(input\);[\s\S]*?setDraft\(draftKeyFor\(NEW_SESSION\), ""/, "onModalLaunched must clear the New Session draft");
});

test("T-0429: views/tasks.js openLaunchSession invokes onLaunched, supports cross-project prefill.project, and passes projectId to revealSession", () => {
  const src = fs.readFileSync(path.join(root, "views/tasks.js"), "utf8");
  assert.match(src, /function revealSession\(ctx, id, \{ projectId = "" \} = \{\}\)/);
  assert.match(src, /projectApi\(targetProjectId\)\.createSession\(body\)/);
  assert.match(src, /prefill\.onLaunched\?\.\(data\.session\)/);
  assert.match(src, /revealSession\(ctx, data\.session\.id, \{ projectId: targetProjectId \}\)/);
});

test("T-0429: app.js openAgentConversationRoute forwards projectId to sessionSidebar.openSession", () => {
  const src = fs.readFileSync(path.join(root, "app.js"), "utf8");
  assert.match(src, /sessionSidebar\.openSession\(route\.id,\s*\{\s*unit:\s*route\.unit \|\| "",\s*projectId:\s*route\.projectId \|\| ""\s*\}\)/);
});
