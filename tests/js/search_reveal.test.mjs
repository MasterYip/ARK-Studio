// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Search: a node hit opens the node details at the comment or body text it is in.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

const source = await readFile(new URL("../../ark_studio/web/js/search-model.js", import.meta.url), "utf8");
const mod = new vm.SourceTextModule(source, { identifier: "search-model.js" });
await mod.link(() => { throw new Error("dependency-free"); });
await mod.evaluate();
const { bodyMatchKey } = mod.namespace;

test("body key: the hit with a little context, Markdown removed", () => {
  const text = "- 账号：**alice**（密码在 `~/.ark`）";
  const at = text.indexOf("alice");
  const key = bodyMatchKey({ text, ranges: [[at, at + 5]] });
  assert.ok(key.includes("alice"), key);
  assert.ok(!/[*`]/.test(key), key);
  assert.equal(bodyMatchKey({ text: "abc", ranges: [] }), "");
});

test("the view reveals comment and body hits", async () => {
  const view = await readFile(new URL("../../ark_studio/web/js/search-view.js", import.meta.url), "utf8");
  assert.match(view, /ctx\.openUnit\?\.\(item\.uid \|\| item\.id\);\n\s+revealNodeMatch\(match\);/);
  assert.match(view, /revealComment\(match\.comment_id\)/);
  const css = await readFile(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
  assert.match(css, /\.wb-search-row\.match\{[^}]*align-items:baseline/);
});
