// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Guard against literal "null"/"None"/"undefined" leaking into card text.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (p) => readFileSync(new URL(`../../${p}`, import.meta.url), "utf8");

test("time/assignee/line helpers treat literal null words as empty", () => {
  assert.match(read("ark_studio/web/js/dom-core.js"), /\["null", "none", "undefined"\]/,
    "relativeTime must reject literal null words");
  assert.match(read("ark_studio/web/js/assignee.js"), /\["null", "none", "undefined"\]/,
    "assigneeChip must treat literal null as unassigned");
  assert.match(read("ark_studio/web/js/needs-ui.js"), /lines \|\| \[\]\)\.filter/,
    "lineChips must filter literal null names");
});
