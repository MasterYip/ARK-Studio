// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/xmind_editor_model.test.mjs
import test from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import vm from "node:vm";

const WEB = new URL("../../ark_studio/web/js/", import.meta.url);

async function loadModel() {
  const context = vm.createContext({
    console, URL, Object, Array, String, Number, Boolean, Math, JSON, Uint8Array, crypto,
  });
  const mod = new vm.SourceTextModule(await readFile(new URL("xmind-editor-model.js", WEB), "utf8"), { context });
  await mod.link(() => { throw new Error("unexpected import"); });
  await mod.evaluate();
  return mod.namespace;
}

function sampleWorkbook() {
  return {
    sheets: [
      {
        id: "sh-1",
        title: "Plan",
        root_topic: {
          id: "root",
          title: "Root",
          children: [
            { id: "a", title: "Alpha", children: [{ id: "a1", title: "Alpha-1", children: [] }] },
            { id: "b", title: "Beta", children: [] },
          ],
        },
        floating_topics: [{ id: "f1", title: "Float", children: [] }],
      },
    ],
  };
}

test("editor model supports add/rename/move/metadata/delete with exact undo/redo", async () => {
  const { createXmindEditorModel, parseTagInput } = await loadModel();
  const model = createXmindEditorModel(sampleWorkbook(), "sha-initial");
  assert.equal(model.isDirty(), false);

  const addRes = model.apply({ op: "add_topic", sheet_id: "sh-1", parent_id: "a", id: "a2", title: "Alpha-2" });
  assert.equal(addRes.ok, true);
  assert.equal(addRes.createdId, "a2");
  assert.equal(model.getDirtyCount(), 1);

  assert.equal(model.apply({ op: "rename_topic", sheet_id: "sh-1", topic_id: "a2", title: "Alpha Two" }).ok, true);
  assert.equal(model.apply({ op: "set_notes", sheet_id: "sh-1", topic_id: "a2", notes: "Note line" }).ok, true);
  assert.equal(model.apply({ op: "set_labels", sheet_id: "sh-1", topic_id: "a2", labels: parseTagInput("mvp，p1, dev") }).ok, true);
  assert.equal(model.apply({ op: "set_markers", sheet_id: "sh-1", topic_id: "a2", markers: ["priority-1"] }).ok, true);
  assert.equal(model.apply({ op: "set_href", sheet_id: "sh-1", topic_id: "a2", href: "https://example.com/spec" }).ok, true);
  assert.equal(model.apply({ op: "set_folded", sheet_id: "sh-1", topic_id: "a", folded: true }).ok, true);
  assert.equal(model.apply({ op: "move_topic", sheet_id: "sh-1", topic_id: "a2", parent_id: "b" }).ok, true);
  assert.equal(model.getDirtyCount(), 8);

  const movedB = model.getWorkbook().sheets[0].root_topic.children[1];
  assert.equal(movedB.children[0].id, "a2");
  assert.equal(movedB.children[0].title, "Alpha Two");
  assert.deepEqual(JSON.parse(JSON.stringify(movedB.children[0].labels)), ["mvp", "p1", "dev"]);

  // Undo & redo keep workbook and pendingOps aligned
  assert.equal(model.undo(), true);
  assert.equal(model.getDirtyCount(), 7);
  assert.equal(model.getWorkbook().sheets[0].root_topic.children[1].children.length, 0);
  assert.equal(model.redo(), true);
  assert.equal(model.getDirtyCount(), 8);
  assert.equal(model.getWorkbook().sheets[0].root_topic.children[1].children[0].id, "a2");

  // Delete topic works; undo back to clean resets dirty=false
  assert.equal(model.apply({ op: "delete_topic", sheet_id: "sh-1", topic_id: "a2" }).ok, true);
  assert.equal(model.getWorkbook().sheets[0].root_topic.children[1].children.length, 0);

  const payload = JSON.parse(JSON.stringify(model.buildPatchPayload()));
  assert.equal(payload.expected_sha256, "sha-initial");
  assert.equal(payload.ops.length, 9);

  while (model.undo()) { /* unwind */ }
  assert.equal(model.isDirty(), false);
  assert.equal(model.getDirtyCount(), 0);
  assert.equal(model.getWorkbook().sheets[0].root_topic.children[0].children.length, 1);

  model.commitSaved(sampleWorkbook(), "sha-next");
  assert.equal(model.getRevision(), "sha-next");
  assert.equal(model.canRedo(), false);
});

test("editor model rejects root delete, cycles, duplicate ids, and unsafe URLs", async () => {
  const { createXmindEditorModel } = await loadModel();
  const model = createXmindEditorModel(sampleWorkbook(), "sha-1");

  assert.equal(model.apply({ op: "delete_topic", sheet_id: "sh-1", topic_id: "root" }).error, "XMIND_INVALID_OP");
  assert.equal(model.apply({ op: "move_topic", sheet_id: "sh-1", topic_id: "root", parent_id: "b" }).error, "XMIND_INVALID_OP");
  assert.equal(model.apply({ op: "move_topic", sheet_id: "sh-1", topic_id: "a", parent_id: "a1" }).error, "XMIND_CYCLE");
  assert.equal(model.apply({ op: "move_topic", sheet_id: "sh-1", topic_id: "a", parent_id: "a" }).error, "XMIND_CYCLE");
  assert.equal(model.apply({ op: "add_topic", sheet_id: "sh-1", parent_id: "root", id: "a", title: "Dup" }).error, "XMIND_INVALID_OP");
  assert.equal(model.apply({ op: "set_href", sheet_id: "sh-1", topic_id: "a", href: "javascript:alert(1)" }).error, "XMIND_UNSAFE_URL");
  assert.equal(model.apply({ op: "set_href", sheet_id: "sh-1", topic_id: "a", href: "data:text/html,hi" }).error, "XMIND_UNSAFE_URL");
  assert.equal(model.isDirty(), false);

  // Floating topic can be deleted or moved cleanly into root tree
  assert.equal(model.apply({ op: "move_topic", sheet_id: "sh-1", topic_id: "f1", parent_id: "b" }).ok, true);
  assert.equal(model.getWorkbook().sheets[0].floating_topics.length, 0);
  assert.equal(model.getWorkbook().sheets[0].root_topic.children[1].children[0].id, "f1");
  model.discard();
  assert.equal(model.isDirty(), false);
  assert.equal(model.getWorkbook().sheets[0].floating_topics.length, 1);
});
