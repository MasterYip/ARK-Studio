// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0583: the reading-feed card top pill shows the research line, else #project.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { feedCardTopPill } from "../../ark_studio/web/js/feed/feed-media.js";
import { feedCardTopPill as reexported } from "../../ark_studio/web/js/simple-feed-model.js";

test("no research line falls back to the #project pill", () => {
  const pill = feedCardTopPill({ projectName: "ARK", branches: [], tags: ["foo"] });
  assert.deepEqual(pill, { kind: "project", line: "", extra: 0, lines: [], project: "ARK" });
  assert.equal(feedCardTopPill({ projectName: "ARK" }, { projectScoped: true }).kind, "none");
  assert.equal(feedCardTopPill({}).kind, "none");
  assert.equal(reexported, feedCardTopPill);
});

test("one research line wins over the project, which stays as secondary text", () => {
  const pill = feedCardTopPill({ projectName: "ARK", branches: ["rp1"] });
  assert.equal(pill.kind, "line");
  assert.equal(pill.line, "rp1");
  assert.equal(pill.extra, 0);
  assert.equal(pill.project, "ARK");
  assert.equal(feedCardTopPill({ projectName: "ARK", branches: ["rp1"] }, { projectScoped: true }).project, "");
});

test("three lines show the first plus +2, deduped with branch: tags", () => {
  const pill = feedCardTopPill({ projectName: "ARK", branches: ["a", "b"], tags: ["branch:b", "branch:c/d", "x"] });
  assert.equal(pill.line, "a");
  assert.equal(pill.extra, 2);
  assert.deepEqual(pill.lines, ["a", "b", "c/d"]);
});

test("tags-only items still get a line pill", () => {
  const pill = feedCardTopPill({ projectName: "ARK", tags: ["Branch: intact"] });
  assert.equal(pill.kind, "line");
  assert.equal(pill.line, "intact");
});

test("review groups union their members' lines", () => {
  const members = [{ uid: "N-1", branches: ["x"] }, { uid: "N-2", tags: ["branch:y", "branch:x"] }, null];
  const pill = feedCardTopPill({ projectName: "ARK", branches: [] }, { members });
  assert.equal(pill.kind, "line");
  assert.deepEqual(pill.lines, ["x", "y"]);
  assert.equal(pill.extra, 1);
  const own = feedCardTopPill({ branches: ["g"] }, { members });
  assert.deepEqual(own.lines, ["g", "x", "y"]);
});

test("simple-home renders the pill through feedCardTopPill and applies the line filter", () => {
  const src = readFileSync(fileURLToPath(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url)), "utf8");
  assert.match(src, /feedCardTopPill\(item, \{ projectScoped, members \}\)/);
  assert.match(src, /e\.stopPropagation\(\); applyBranchFilter\(pill\.line\)/);
  assert.equal((src.match(/\.\.\.renderTopPill\(/g) || []).length, 3, "hot row, reading card and waterfall card");
  assert.doesNotMatch(src, /`#\$\{item\.projectName\}`/, "#project pill only via renderTopPill");
});
