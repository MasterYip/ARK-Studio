// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// drafts.js: an answer box keeps its text until it is sent.
import test from "node:test";
import assert from "node:assert/strict";

const store = new Map();
globalThis.localStorage = {
  getItem: (k) => (store.has(k) ? store.get(k) : null),
  setItem: (k, v) => store.set(k, String(v)),
  removeItem: (k) => store.delete(k),
  key: (i) => [...store.keys()][i] ?? null,
  get length() { return store.size; },
};
const { keepDraft, dropDraft, draftText, draftOwnerFrom } = await import("../../ark_studio/web/js/drafts.js");

function box(value = "") {
  const handlers = {};
  return {
    value, dataset: {},
    addEventListener: (type, fn) => { handlers[type] = fn; },
    fire: (type) => handlers[type]?.(),
  };
}

test("typed text survives a rebuilt box and is dropped once sent", () => {
  const a = keepDraft(box(), "board:reply:T-1:7", "prj_a");
  a.value = "half an answer";
  a.fire("blur");
  assert.equal(draftText("board:reply:T-1:7", "prj_a"), "half an answer");
  assert.equal(draftText("board:reply:T-1:7", "prj_b"), "", "per project");
  const b = keepDraft(box(), "board:reply:T-1:7", "prj_a");
  assert.equal(b.value, "half an answer");
  dropDraft(b);
  b.fire("blur");
  assert.equal(draftText("board:reply:T-1:7", "prj_a"), "");
  const c = keepDraft(box(), "board:reply:T-1:7", "prj_a");
  assert.equal(c.value, "");
});

test("an emptied box forgets its draft; old drafts expire", () => {
  const a = keepDraft(box(), "comment:T-2", "prj_a");
  a.value = "x";
  a.fire("blur");
  a.value = "   ";
  a.fire("blur");
  assert.equal(draftText("comment:T-2", "prj_a"), "");
  store.set("ark.draft.prj_a:comment:T-3", JSON.stringify({ text: "stale", at: Date.now() - 30 * 24 * 3600 * 1000 }));
  assert.equal(draftText("comment:T-3", "prj_a"), "");
});

test("sending empties the box and any redrawn copy of it", () => {
  const live = [];
  globalThis.document = { querySelectorAll: () => live };
  const old = keepDraft(box(), "note:review:T-9", "prj_a");
  old.value = "accepted, nice";
  old.fire("blur");
  // A live refresh rebuilt the card while the request ran: the new box
  // restored the draft.
  const fresh = keepDraft(box(), "note:review:T-9", "prj_a");
  assert.equal(fresh.value, "accepted, nice");
  live.push(old, fresh);
  dropDraft(old);
  assert.equal(old.value, "");
  assert.equal(fresh.value, "");
  fresh.fire("blur");
  assert.equal(draftText("note:review:T-9", "prj_a"), "");
  delete globalThis.document;
});

test("drafts are per account: a switched-to account never sees another's text", () => {
  let owner = "alice";
  draftOwnerFrom(() => owner);
  try {
    const a = keepDraft(box(), "board:reply:T-9:1", "prj_a");
    a.value = "alice's answer";
    a.fire("blur");
    owner = "bob";
    assert.equal(draftText("board:reply:T-9:1", "prj_a"), "");
    assert.equal(keepDraft(box(), "board:reply:T-9:1", "prj_a").value, "");
    owner = "alice";
    assert.equal(draftText("board:reply:T-9:1", "prj_a"), "alice's answer");
  } finally {
    draftOwnerFrom(() => "");
  }
});
