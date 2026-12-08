// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";

import {
  rememberRouteSubtab,
  rememberWorkspaceSubtab,
  savedWorkspaceSubtab,
} from "../../ark_studio/web/js/workspace-subtab-cache.js";

function memoryStorage() {
  const map = new Map();
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => { map.set(k, String(v)); },
    removeItem: (k) => { map.delete(k); },
  };
}

test("remembers last sub-tab independently for research, execute, and output", () => {
  const store = memoryStorage();
  assert.equal(savedWorkspaceSubtab("research", {}, store), null);
  assert.equal(savedWorkspaceSubtab("execute", {}, store), null);
  assert.equal(savedWorkspaceSubtab("output", {}, store), null);

  rememberRouteSubtab({ tab: "review", reviewView: "history" }, store);
  rememberRouteSubtab({ tab: "tasks", taskView: "gpu" }, store);
  rememberRouteSubtab({ tab: "distribution" }, store);

  assert.equal(savedWorkspaceSubtab("research", {}, store), "review/history");
  assert.equal(savedWorkspaceSubtab("execute", {}, store), "gpu");
  assert.equal(savedWorkspaceSubtab("output", {}, store), "distribution");

  // Simple mode keeps Execute pinned to Sessions.
  assert.equal(savedWorkspaceSubtab("execute", { simpleMode: true }, store), "sessions");

  // Updating one workspace never clobbers another.
  rememberRouteSubtab({ tab: "ideas" }, store);
  assert.equal(savedWorkspaceSubtab("research", {}, store), "idea");
  assert.equal(savedWorkspaceSubtab("execute", {}, store), "gpu");

  // Unknown sub-tabs are ignored.
  rememberWorkspaceSubtab("execute", "bogus", store);
  assert.equal(savedWorkspaceSubtab("execute", {}, store), "gpu");
});
