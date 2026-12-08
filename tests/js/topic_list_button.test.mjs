// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Topics page header opens the topic list (side bar view), not the graph check.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../ark_studio/web/js/views/topics.js", import.meta.url), "utf8");

test("topic list button replaces the graph check", () => {
  assert.match(src, /classic \? null : h\("button", \{ class: "ghost-btn", "data-topic-list": "1", onclick: \(\) => showView\(TOPICS_VIEW, true\) \}/);
  assert.doesNotMatch(src, /ctx\.openAssistant\(\)/);
});
