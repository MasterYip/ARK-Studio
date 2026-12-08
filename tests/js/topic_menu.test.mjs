// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Node right-click "Open topic…": one picker with own topic, containing topics and lines.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../ark_studio/web/js/topic-menu.js", import.meta.url), "utf8");
const fn = (name) => {
  const start = src.indexOf(`export function ${name}(`);
  const end = src.indexOf("\n}\n", start);
  return src.slice(start, end + 2).replace("export ", "");
};
const lib = new Function(`${fn("nodeLineTags")}\n${fn("topicPickEntries")}\nreturn { nodeLineTags, topicPickEntries };`)();

test("line tags", () => {
  assert.deepEqual(lib.nodeLineTags({ tags: ["branch:ark/auth", "type:x", "branch:", "branch:gcrl"] }), ["branch:ark/auth", "branch:gcrl"]);
});

test("picker entries: own topic, containing topics, lines; no duplicates", () => {
  const e = lib.topicPickEntries({ uid: "T-1", type: "task", tags: ["branch:ark"] },
    [{ uid: "TP-1", title: "Perf" }, { uid: "TP-1", title: "Perf" }]);
  assert.deepEqual(e.map((x) => [x.kind, x.ref]), [["topic", "TP-1"], ["line", "branch:ark"]]);
  const own = lib.topicPickEntries({ uid: "TP-8", type: "topic", title: "Desktop", tags: [] });
  assert.deepEqual(own.map((x) => x.kind), ["self"]);
});

test("graph menu offers it", () => {
  const graph = readFileSync(new URL("../../ark_studio/web/js/graph.js", import.meta.url), "utf8");
  assert.match(graph, /openTopicMenuItem\(node, event\)/);
});
