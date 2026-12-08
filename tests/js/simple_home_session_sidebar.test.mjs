// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";

test("clicking a waiting/comment session in simple-home opens the side session bar by default", async () => {
  const [simpleHomeSrc, appSrc] = await Promise.all([
    readFile(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url), "utf8"),
    readFile(new URL("../../ark_studio/web/js/app.js", import.meta.url), "utf8"),
  ]);
  const openItemStart = simpleHomeSrc.indexOf("const openItem = async (item) => {");
  assert.ok(openItemStart > 0, "openItem must exist in simple-home.js");
  const openItemBody = simpleHomeSrc.slice(openItemStart, simpleHomeSrc.indexOf("const toggleInlineReply =", openItemStart));
  const sessStart = openItemBody.indexOf('if (item.targetKind === "session" && item.sessionId)');
  const reviewStart = openItemBody.indexOf('if (item.targetKind === "review_group"');
  assert.ok(sessStart > 0 && reviewStart > sessStart, "session branch must exist inside openItem");
  const sessBlock = openItemBody.slice(sessStart, reviewStart);
  assert.match(
    sessBlock,
    /ctx\.openSessionInSidebar\?\.\(item\.sessionId,\s*\{\s*projectId:\s*item\.projectId \|\| currentProjectId,\s*unit:\s*item\.unitUid \|\| ""\s*\}\)/,
  );
  assert.ok(
    sessBlock.indexOf("ctx.openSessionInSidebar") < sessBlock.indexOf("#/execute/sessions"),
    "simple-home must switch the side session bar before falling back to main Sessions page",
  );
  assert.match(
    appSrc,
    /if \(isSession && shellActive\(\) && sessionSidebar && !sessionSidebar\.listMode\) \{\s*openSessionInSidebar\(route\.id, \{ projectId: route\.projectId, unit: route\.unit \|\| "" \}\);/,
  );
});
