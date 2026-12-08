// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Propose again" in the Inbox takes an optional note that steers the new
// suggestion (web/js/inbox.js againForm, web/js/inbox-model.js).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

import * as M from "../../ark_studio/web/js/inbox-model.js";

const read = (p) => readFileSync(new URL(`../../ark_studio/web/${p}`, import.meta.url), "utf8");

test("an empty note asks again as before; a note is trimmed and capped", () => {
  assert.deepEqual(M.againBody(""), {});
  assert.deepEqual(M.againBody("   \n "), {});
  assert.deepEqual(M.againBody(undefined), {});
  assert.deepEqual(M.againBody("  a task for the driver line \n"), { note: "a task for the driver line" });
  assert.equal(M.againBody("x".repeat(M.AGAIN_NOTE_MAX + 50)).note.length, M.AGAIN_NOTE_MAX);
});

test("draft key, recent notes and the submit key", () => {
  assert.equal(M.againDraftKey({ id: "inb_1" }), "inbox-again:inb_1");
  const item = { guidance: [{ note: "a" }, { note: " " }, { note: "b" }, { note: "c" }, { note: "d" }] };
  assert.deepEqual(M.recentGuidance(item).map((g) => g.note), ["b", "c", "d"]);
  assert.deepEqual(M.recentGuidance({}), []);
  assert.equal(M.isSubmitKey({ key: "Enter", ctrlKey: true }), true);
  assert.equal(M.isSubmitKey({ key: "Enter", metaKey: true }), true);
  assert.equal(M.isSubmitKey({ key: "Enter" }), false);
});

test("the Propose again button opens the note box instead of asking at once", () => {
  const src = read("js/inbox.js");
  assert.match(src, /"data-inbox-again": item\.id,\s+onclick: \(\) => \{ state\.again = item\.id; state\.editing = ""; againFocus = true; renderList\(\); \}/);
  // Focus moves to the note only when the box opens, not on later redraws.
  assert.match(src, /if \(againFocus\) \{ againFocus = false; setTimeout\(\(\) => area\.focus\(\), 0\); \}/);
  assert.doesNotMatch(src, /op\(item, "triage"\)/);
  assert.match(src, /else if \(asking\) tail = againForm\(item\);/);
  // The previous suggestion stays above the box.
  assert.match(src, /asking && item\.proposal \? h\("div", \{ class: "inbox-again-prev muted" \}, t\("inbox\.again_prev"\)\) : null,\s+proposalBox\(item\),/);
});

test("the note box keeps a draft, submits with Ctrl+Enter and sends the note", () => {
  const src = read("js/inbox.js");
  assert.match(src, /import \{ keepDraft, dropDraft \} from "\.\/drafts\.js";/);
  assert.match(src, /keepDraft\(area, againDraftKey\(item\), "inbox"\);/);
  assert.match(src, /if \(isSubmitKey\(event\)\) \{ event\.preventDefault\(\); event\.stopPropagation\(\); submit\(\); \}/);
  assert.match(src, /event\.key === "Escape"\) \{ event\.preventDefault\(\); event\.stopPropagation\(\); cancel\(\); \}/);
  assert.match(src, /= await api\.inboxItem\(item\.id, "triage", againBody\(area\.value\)\);\s+if \(res\?\.running\) toast\(t\("inbox\.again_running"\)\);\s+dropDraft\(area\);/);
  assert.match(src, /t\("action\.cancel"\)\),\s+go\)/);
  // Earlier notes are shown on the card.
  assert.match(src, /proposalBox\(item\),\s+guidanceList\(item\),/);
});

test("both languages name the note box", () => {
  const srcZh = read("js/i18n-zh.js");
  const srcEn = read("js/i18n-en.js");
  for (const key of ["inbox.again_prev", "inbox.again_label", "inbox.again_placeholder", "inbox.again_hint", "inbox.guidance.title", "inbox.guidance.by"]) {
    assert.ok(srcZh.includes(`"${key}":`), `zh ${key}`);
    assert.ok(srcEn.includes(`"${key}":`), `en ${key}`);
  }
  assert.ok(read("css/app.css").includes(".inbox-again-foot .inbox-edit-actions{width:100%}"), "phone layout");
});
