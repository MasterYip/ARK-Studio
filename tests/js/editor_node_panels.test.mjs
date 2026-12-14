// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/editor_node_panels.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadPure(name) {
  const source = await readFile(new URL(`../../ark_studio/web/js/${name}`, import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: name });
  await module.link(() => { throw new Error(`${name} must stay dependency-free`); });
  await module.evaluate();
  return module.namespace;
}

const model = await loadPure("editor-node-panels-model.js");
const outline = await loadPure("outline-model.js");

function deferred() {
  let resolve, reject;
  const promise = new Promise((res, rej) => { resolve = res; reject = rej; });
  return { promise, resolve, reject };
}

test("outlineEmptyKey distinguishes node empty headings from file/code empty states", () => {
  assert.equal(model.outlineEmptyKey(null), "editor.outline.no_file");
  assert.equal(model.outlineEmptyKey({ loading: true, supported: true, items: [] }), "action.loading");
  assert.equal(model.outlineEmptyKey({ loading: false, supported: false, items: [] }), "editor.outline.unsupported");
  assert.equal(
    model.outlineEmptyKey({ viewer: "node", loading: false, supported: true, items: [] }),
    "editor.outline.node_no_headings",
  );
  assert.equal(
    model.outlineEmptyKey({ viewer: "markdown", loading: false, supported: true, items: [] }),
    "editor.outline.no_headings",
  );
  assert.equal(
    model.outlineEmptyKey({ viewer: "code", loading: false, supported: true, items: [] }),
    "editor.outline.no_symbols",
  );
  const items = outline.outlineFor("# Title {#top}\n## Child", { viewer: "node" });
  assert.equal(model.outlineEmptyKey({ viewer: "node", loading: false, supported: true, items }), "");
});

test("timelineTargetFor routes file tabs, node tabs, and unsupported tabs", () => {
  assert.deepEqual(model.timelineTargetFor(null), { kind: "none", cacheKey: "" });
  assert.deepEqual(
    model.timelineTargetFor({ viewer: "image", historyPath: "" }),
    { kind: "none", cacheKey: "" },
  );
  assert.deepEqual(
    model.timelineTargetFor({ viewer: "code", historyPath: "src/app.js", rev: "abc123" }),
    { kind: "file", cacheKey: "file:src/app.js", path: "src/app.js", rev: "abc123" },
  );
  const nodeTarget = model.timelineTargetFor({
    key: "unit:F-0124",
    viewer: "node",
    historyPath: "",
    nodeUid: "F-0124",
    nodeUnit: { uid: "F-0124", title: "Spec" },
    projectId: "proj-1",
    rev: "abc12345",
    dirty: true,
  });
  assert.deepEqual(nodeTarget, {
    kind: "node",
    cacheKey: "node:proj-1:F-0124",
    tabKey: "unit:F-0124",
    uid: "F-0124",
    projectId: "proj-1",
    unit: { uid: "F-0124", title: "Spec" },
    rev: "abc12345",
    dirty: true,
  });
});

test("classifyNodeHistoryMessage and classifyNodeHistoryActor parse backend values", () => {
  assert.equal(model.classifyNodeHistoryMessage("Enable history").labelKey, "editor.timeline.node_rev_enable");
  assert.equal(model.classifyNodeHistoryMessage("F-0001: Enable history").labelKey, "editor.timeline.node_rev_enable");
  assert.equal(model.classifyNodeHistoryMessage("Manual checkpoint").kind, "checkpoint");
  assert.equal(model.classifyNodeHistoryMessage("F-0124: Manual checkpoint").kind, "checkpoint");
  assert.equal(model.classifyNodeHistoryMessage("Save after editing pause").kind, "autosave");
  assert.equal(model.classifyNodeHistoryMessage("Save text").kind, "save");
  assert.equal(model.classifyNodeHistoryMessage("Move paths").kind, "move");
  assert.deepEqual(model.classifyNodeHistoryMessage("F-0124: Restore 1234567890ab"), {
    kind: "restore",
    labelKey: "editor.timeline.node_rev_restore",
    params: { rev: "12345678" },
    raw: "F-0124: Restore 1234567890ab",
  });
  assert.equal(model.classifyNodeHistoryMessage("T-0596: Apply hunk 1 of body.md").kind, "apply");
  assert.deepEqual(model.classifyNodeHistoryMessage("Custom note"), {
    kind: "other",
    labelKey: "",
    params: null,
    raw: "Custom note",
  });

  assert.deepEqual(model.classifyNodeHistoryActor("agent:claude"), {
    kind: "agent",
    name: "claude",
    raw: "agent:claude",
  });
  assert.deepEqual(model.classifyNodeHistoryActor("human:ui"), {
    kind: "human_ui",
    name: "ui",
    raw: "human:ui",
  });
  assert.deepEqual(model.classifyNodeHistoryActor("human:MasterYip"), {
    kind: "human",
    name: "MasterYip",
    raw: "human:MasterYip",
  });
  assert.deepEqual(model.classifyNodeHistoryActor("MasterYip"), {
    kind: "human",
    name: "MasterYip",
    raw: "MasterYip",
  });
});

test("nodeTimelineState handles enabled, disabled, empty, unavailable, loading, and error states", () => {
  assert.deepEqual(model.nodeTimelineState(null), { status: "idle" });
  assert.deepEqual(model.nodeTimelineState({ loading: true }), { status: "loading" });
  assert.deepEqual(model.nodeTimelineState({ error: "boom" }), { status: "error", error: "boom" });
  assert.deepEqual(model.nodeTimelineState({ data: { available: false, enabled: false } }), { status: "unavailable" });
  assert.deepEqual(
    model.nodeTimelineState({ data: { available: true, enabled: false, versions: [] } }),
    { status: "disabled", versions: [], head: "", hasMore: false },
  );
  assert.deepEqual(
    model.nodeTimelineState({ data: { available: true, enabled: true, versions: [], pending: true } }),
    { status: "empty", pending: true },
  );
  const ready = model.nodeTimelineState({
    data: {
      available: true,
      enabled: true,
      head: "rev2",
      pending: false,
      has_more: true,
      versions: [{ id: "rev2" }, { id: "rev1" }],
    },
  });
  assert.equal(ready.status, "ready");
  assert.equal(ready.versions.length, 2);
  assert.equal(ready.head, "rev2");
  assert.equal(ready.hasMore, true);
});

test("createTimelineStore transitions across file tab, enabled node, disabled node, and guards rapid races", async () => {
  const pending = new Map();
  const events = [];
  const store = model.createTimelineStore({
    loadFile: (target) => {
      const d = deferred();
      pending.set(`${target.cacheKey}#${pending.size}`, d);
      return d.promise;
    },
    loadNode: (target) => {
      const d = deferred();
      pending.set(`${target.cacheKey}#${pending.size}`, d);
      return d.promise;
    },
  });

  const fileTarget = model.timelineTargetFor({ viewer: "code", historyPath: "README.md" });
  const nodeEnabled = model.timelineTargetFor({ viewer: "node", nodeUid: "F-0124", projectId: "p1" });
  const nodeDisabled = model.timelineTargetFor({ viewer: "node", nodeUid: "F-0200", projectId: "p1" });

  // Rapid tab switch: File -> Node A (enabled) -> Node B (disabled)
  const pFile = store.load(fileTarget, { onStateChange: (k, e) => events.push([k, Boolean(e.loading), Boolean(e.data)]) });
  const pNodeA = store.load(nodeEnabled, { onStateChange: (k, e) => events.push([k, Boolean(e.loading), Boolean(e.data)]) });
  const pNodeB = store.load(nodeDisabled, { onStateChange: (k, e) => events.push([k, Boolean(e.loading), Boolean(e.data)]) });

  // Resolve out-of-order: Node B finishes first, then File, then Node A.
  const [dFile, dNodeA, dNodeB] = [...pending.values()];
  dNodeB.resolve({ available: true, enabled: false, versions: [] });
  const rNodeB = await pNodeB;
  assert.equal(rNodeB.stale, false);
  assert.equal(model.nodeTimelineState(store.get(nodeDisabled.cacheKey)).status, "disabled");

  dFile.resolve({ is_repo: true, entries: [{ rev: "111", subject: "init" }] });
  await pFile;
  assert.equal(store.get(fileTarget.cacheKey).data.entries.length, 1);

  // Before Node A's first request resolves, user clicks refresh (force: true).
  const pNodeA2 = store.load(nodeEnabled, { force: true });
  const dNodeA2 = [...pending.values()].at(-1);

  // Second request resolves first with 2 revisions.
  dNodeA2.resolve({ available: true, enabled: true, head: "r2", versions: [{ id: "r2" }, { id: "r1" }] });
  const rNodeA2 = await pNodeA2;
  assert.equal(rNodeA2.stale, false);

  // Stale first request resolves later with 1 revision — must be ignored!
  dNodeA.resolve({ available: true, enabled: true, head: "r1", versions: [{ id: "r1" }] });
  const rNodeA1 = await pNodeA;
  assert.equal(rNodeA1.stale, true);
  assert.equal(store.get(nodeEnabled.cacheKey).data.versions.length, 2);

  // Enabling history on disabled node via setData immediately updates cache and invalidates older inflight loads.
  const pOldDisableReload = store.load(nodeDisabled, { force: true });
  const dOldReload = [...pending.values()].at(-1);
  store.setData(nodeDisabled.cacheKey, { available: true, enabled: true, head: "e1", versions: [{ id: "e1", message: "Enable history" }] });
  dOldReload.resolve({ available: true, enabled: false, versions: [] });
  assert.equal((await pOldDisableReload).stale, true);
  assert.equal(model.nodeTimelineState(store.get(nodeDisabled.cacheKey)).status, "ready");

  // forgetNode drops node cache cleanly without affecting file cache.
  store.forgetNode("F-0124", "p1");
  assert.equal(store.get(nodeEnabled.cacheKey), null);
  assert.equal(store.get(fileTarget.cacheKey).data.entries.length, 1);
  assert.ok(events.length >= 3);
});

test("activeNodeBody syncs Outline headings with historical snapshot and restores live draft", () => {
  const liveBody = "# 概述\n\n## 第一版方案\n\n## 第二版补充说明\n";
  const v1Body = "# 概述\n\n## 第一版方案\n";
  const state = {
    unit: { uid: "F-0001", body: "# 旧正文" },
    draft: { title: "v2", body: liveBody },
    viewingRev: null,
  };
  const liveHeadings = outline.outlineFor(model.activeNodeBody(state), { viewer: "node" }).map((h) => h.text);
  assert.deepEqual(liveHeadings, ["概述", "第一版方案", "第二版补充说明"]);

  // Loading snapshot keeps live body until ready; ready snapshot switches outline to v1 headings.
  state.viewingRev = { id: "rev-v1", status: "loading", body: "" };
  assert.equal(model.activeNodeBody(state), liveBody);

  state.viewingRev = { id: "rev-v1", status: "ready", title: "v1", body: v1Body };
  const v1Headings = outline.outlineFor(model.activeNodeBody(state), { viewer: "node" }).map((h) => h.text);
  assert.deepEqual(v1Headings, ["概述", "第一版方案"]);

  // Returning to current restores unsaved live draft untouched.
  state.viewingRev = null;
  const restoredHeadings = outline.outlineFor(model.activeNodeBody(state), { viewer: "node" }).map((h) => h.text);
  assert.deepEqual(restoredHeadings, ["概述", "第一版方案", "第二版补充说明"]);
  assert.equal(state.draft.body, liveBody);
});

test("createNodeRevisionController handles in-place selection, toggle/clear, tab isolation, and async races", async () => {
  const requests = [];
  const changes = [];
  const ctrl = model.createNodeRevisionController({
    loadRevision: ({ uid, revision, projectId }) => {
      const d = deferred();
      requests.push({ uid, revision, projectId, d });
      return d.promise;
    },
  });

  const onChange = (tabKey, next) => changes.push([tabKey, next ? `${next.id}:${next.status}` : null]);
  const rev1 = { id: "rev11111", author: "human:ui", created_at: "2026-12-13T01:00:00Z" };
  const rev2 = { id: "rev22222", author: "agent:claude", created_at: "2026-12-13T02:00:00Z" };

  // Rapid clicks: rev1 -> rev2 before rev1 resolves.
  const p1 = ctrl.select("unit:F-0001", rev1, { uid: "F-0001", projectId: "p1", onChange });
  assert.equal(ctrl.get("unit:F-0001").status, "loading");
  assert.equal(ctrl.get("unit:F-0001").id, "rev11111");

  const p2 = ctrl.select("unit:F-0001", rev2, { uid: "F-0001", projectId: "p1", onChange });
  assert.equal(ctrl.get("unit:F-0001").id, "rev22222");

  // Resolve rev2 first, then stale rev1 later.
  requests[1].d.resolve({ revision: { id: "rev22222", title: "V2 Title", body: "# V2" } });
  const r2 = await p2;
  assert.equal(r2.stale, false);
  assert.equal(ctrl.get("unit:F-0001").status, "ready");
  assert.equal(ctrl.get("unit:F-0001").title, "V2 Title");
  assert.equal(ctrl.get("unit:F-0001").body, "# V2");

  requests[0].d.resolve({ revision: { id: "rev11111", title: "V1 Title", body: "# V1" } });
  const r1 = await p1;
  assert.equal(r1.stale, true);
  assert.equal(ctrl.get("unit:F-0001").id, "rev22222");
  assert.equal(ctrl.get("unit:F-0001").body, "# V2");

  // Clicking the already-active revision with toggle: true returns to live current version.
  const toggleRes = await ctrl.select("unit:F-0001", rev2, { uid: "F-0001", toggle: true, onChange });
  assert.equal(toggleRes.cleared, true);
  assert.equal(ctrl.get("unit:F-0001"), null);

  // Returning to current while a fetch is in-flight cancels the stale response.
  const p3 = ctrl.select("unit:F-0001", rev1, { uid: "F-0001", onChange });
  assert.equal(ctrl.clear("unit:F-0001", { onChange }), true);
  assert.equal(ctrl.get("unit:F-0001"), null);
  requests[2].d.resolve({ revision: { id: "rev11111", title: "Late", body: "# Late" } });
  assert.equal((await p3).stale, true);
  assert.equal(ctrl.get("unit:F-0001"), null);

  // Tab isolation & drop on tab close.
  const pA = ctrl.select("unit:F-0001", rev1, { uid: "F-0001", onChange });
  const pB = ctrl.select("unit:F-0002", rev2, { uid: "F-0002", onChange });
  ctrl.drop("unit:F-0001");
  requests[3].d.resolve({ revision: { id: "rev11111", title: "Closed", body: "" } });
  requests[4].d.reject(new Error("Revision missing"));
  assert.equal((await pA).stale, true);
  assert.equal(ctrl.get("unit:F-0001"), null);
  const rB = await pB;
  assert.equal(rB.stale, false);
  assert.equal(ctrl.get("unit:F-0002").status, "error");
  assert.equal(ctrl.get("unit:F-0002").error, "Revision missing");
  assert.ok(changes.length >= 5);
});
