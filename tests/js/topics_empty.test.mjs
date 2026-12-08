// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Topics page: "no topics yet" only when the project has none.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../ark_studio/web/js/views/topics.js", import.meta.url), "utf8");

test("empty state depends on whether topics exist", () => {
  assert.match(src, /function topicsEmpty\(ctx, topics\)/);
  assert.match(src, /any \? t\("topic\.pick_title"\) : t\("topic\.empty_title"\)/);
  assert.doesNotMatch(src, /emptyState\(t\("topic\.empty_title"\), t\("topic\.empty_hint"\),\s*h\("button"/);
});
