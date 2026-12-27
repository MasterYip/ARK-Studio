// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/simple_home_comments_revalidate.test.mjs
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

if (!globalThis.location) globalThis.location = { href: "http://127.0.0.1:8890/", origin: "http://127.0.0.1:8890", search: "", hash: "", pathname: "/" };
if (!globalThis.localStorage) globalThis.localStorage = { getItem: () => null, setItem() {}, removeItem() {} };
if (!globalThis.navigator) globalThis.navigator = { language: "en" };
if (!globalThis.document) {
  globalThis.document = {
    baseURI: "http://127.0.0.1:8890/",
    documentElement: { lang: "en", style: { setProperty() {} }, dataset: {} },
    head: { appendChild() {} },
    body: { appendChild() {} },
    addEventListener() {},
    removeEventListener() {},
    querySelector: () => null,
    createElement: () => ({ style: {}, classList: { add() {}, toggle() {}, contains: () => false }, setAttribute() {}, appendChild() {} }),
  };
}
if (!globalThis.window) globalThis.window = globalThis;
const {
  applyRevalidatedUnit,
  commentsSignature,
} = await import("../../ark_studio/web/js/views/simple-home-comments.js");

test("commentsSignature detects added agent replies, resolved flips, and body edits", () => {
  const base = [
    { id: 508, reply_to: null, kind: "comment", resolved: false, resolved_at: null, body: "task_masking?" },
    { id: 509, reply_to: null, kind: "comment", resolved: false, resolved_at: null, body: "architecture?" },
    { id: 510, reply_to: null, kind: "comment", resolved: false, resolved_at: null, body: "push recovery?" },
  ];
  const same = base.map((c) => ({ ...c }));
  assert.equal(commentsSignature(base), commentsSignature(same));

  const resolved = [{ ...base[0], resolved: true, resolved_at: "2026-12-27T02:49:40Z" }, base[1], base[2]];
  assert.notEqual(commentsSignature(base), commentsSignature(resolved));

  const withReplies = [
    ...base.map((c) => ({ ...c, resolved: true, resolved_at: "2026-12-27T02:49:40Z" })),
    { id: 511, reply_to: 508, kind: "agent_reply", resolved: false, resolved_at: null, body: "reply 1" },
    { id: 512, reply_to: 509, kind: "agent_reply", resolved: false, resolved_at: null, body: "reply 2" },
    { id: 513, reply_to: 510, kind: "agent_reply", resolved: false, resolved_at: null, body: "reply 3" },
  ];
  assert.notEqual(commentsSignature(base), commentsSignature(withReplies));
});

test("applyRevalidatedUnit rerenders stale modal on new agent replies, skips when typing or staleWrite", () => {
  const stale = {
    uid: "T-0401",
    comments: [{ id: 508, kind: "comment", resolved: false, body: "q" }],
    media: [],
  };
  const fresh = {
    uid: "T-0401",
    comments: [
      { id: 508, kind: "comment", resolved: true, resolved_at: "2026-12-27T02:49:40Z", body: "q" },
      { id: 511, reply_to: 508, kind: "agent_reply", resolved: false, body: "answer" },
    ],
    media: [],
  };

  let synced = 0;
  let rerendered = 0;
  const didRerender = applyRevalidatedUnit({
    prevUnit: stale,
    freshUnit: fresh,
    onSync: () => { synced += 1; },
    onRerender: () => { rerendered += 1; },
  });
  assert.equal(didRerender, true);
  assert.equal(synced, 1);
  assert.equal(rerendered, 1);

  // Unchanged response syncs counts without redrawing.
  rerendered = 0;
  assert.equal(applyRevalidatedUnit({
    prevUnit: fresh,
    freshUnit: { ...fresh, comments: fresh.comments.map((c) => ({ ...c })) },
    onSync: () => { synced += 1; },
    onRerender: () => { rerendered += 1; },
  }), false);
  assert.equal(rerendered, 0);

  // Active textarea inside the modal suppresses destructive redraw while still syncing counts.
  const activeTextarea = { tagName: "TEXTAREA" };
  const modalEl = { contains: (el) => el === activeTextarea };
  synced = 0;
  rerendered = 0;
  assert.equal(applyRevalidatedUnit({
    prevUnit: stale,
    freshUnit: fresh,
    modalEl,
    activeEl: activeTextarea,
    onSync: () => { synced += 1; },
    onRerender: () => { rerendered += 1; },
  }), false);
  assert.equal(synced, 1);
  assert.equal(rerendered, 0);

  // Newer local write or closed modal drops stale response completely.
  synced = 0;
  rerendered = 0;
  assert.equal(applyRevalidatedUnit({
    prevUnit: stale,
    freshUnit: fresh,
    staleWrite: true,
    onSync: () => { synced += 1; },
    onRerender: () => { rerendered += 1; },
  }), false);
  assert.equal(synced, 0);
  assert.equal(rerendered, 0);
});

test("simple-home.js revalidates cached units when opening the comments modal", async () => {
  const src = await readFile(new URL("../../ark_studio/web/js/views/simple-home.js", import.meta.url), "utf8");
  assert.match(src, /const fetchFullUnit = async \(item, \{ force = false \} = \{\}\)/);
  assert.match(src, /if \(!force && unitDetailCache\.has\(key\)\)/);
  assert.match(src, /fetchFullUnit\(item, \{ force: true \}\)/);
  assert.match(src, /applyRevalidatedUnit\(/);
  assert.doesNotMatch(src, /\}\s*else if \(loadedUnit\)\s*\{/, "modal open must not stop at cached loadedUnit");
});
