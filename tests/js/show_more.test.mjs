// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/show_more.test.mjs
// Boards, Home and the review page grow with the page and fold long lists
// (show-more.js) instead of scrolling inside it (T-0165).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

async function loadShowMore() {
  const source = await readFile(new URL("../../ark_studio/web/js/show-more.js", import.meta.url), "utf8");
  const module = new vm.SourceTextModule(source, { identifier: "show-more.js" });
  await module.link((specifier) => {
    const stub = specifier.endsWith("dom.js") ? "export function h() { return null; }" : "export function t(k) { return k; }";
    return new vm.SourceTextModule(stub, { identifier: specifier });
  });
  await module.evaluate();
  return module.namespace;
}

test("visibleCount folds past the limit, never for one hidden row", async () => {
  const { visibleCount } = await loadShowMore();
  assert.equal(visibleCount(3, 6), 3);
  assert.equal(visibleCount(7, 6), 7);
  assert.equal(visibleCount(8, 6), 6);
  assert.equal(visibleCount(30, 6, true), 30);
});

test("message board, task board, Home feed and review diff have no inner scroll", async () => {
  const css = await readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  for (const sel of [".mb-col-cards", ".mb-lane-cards", ".board-body", ".board-col", ".ov-feed", ".review-diff"]) {
    const rules = [...css.matchAll(new RegExp(`(?:^|\\})\\s*${sel.replace(".", "\\.")}\\{([^}]*)\\}`, "gm"))].map((r) => r[1]);
    for (const body of rules) {
      assert.ok(!/overflow(-y)?:(auto|scroll)/.test(body) && !/max-height/.test(body), `${sel} scrolls inside the page: ${body}`);
    }
  }
});
