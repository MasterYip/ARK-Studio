// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import test from "node:test";
import { readFileSync } from "node:fs";
import path from "node:path";

globalThis.location ??= { href: "http://localhost/", search: "", pathname: "/", origin: "http://localhost", host: "localhost", hostname: "localhost" };
globalThis.localStorage ??= { getItem: () => null, setItem: () => {}, removeItem: () => {} };
globalThis.navigator ??= { language: "en" };
globalThis.document ??= { baseURI: "http://localhost/", documentElement: { lang: "en", dataset: {} } };

const { normalizeInlineOptionMarkdown } = await import("../../ark_studio/web/js/inline-md.js");
const { markdownInlineTokens } = await import("../../ark_studio/web/js/markdown.js");

test("normalizeInlineOptionMarkdown fixes trailing space before closing ** without touching code spans", () => {
  const optA = "**方案 A (推荐，快速安全)：迁移 2 处纯缓存/公网权重至 NAS（留软链），释放 ~26.2 GB**：`T-0161/downloads/Qwen2.5-7B-Instruct` (15.24 GB)";
  const optB = "**方案 B（彻底留足余量）：在方案 A 基础上，再迁移 2 处已完成冷数据 `T-0120/artifacts` (24.76 GB) 与 `T-0116/artifacts` (18.80 GB) 至 NAS（留软链），合计释放 ~69.8 GB**。";
  const optC = "**方案 C（人工处理）：由我自行清理 `/data`，清理完成后再启动 PredActorV2 (Phase 3) **；本次批准后可先执行 Phase 0。";

  for (const [label, raw] of [["A", optA], ["B", optB], ["C", optC]]) {
    const norm = normalizeInlineOptionMarkdown(raw);
    const toks = markdownInlineTokens(norm);
    assert.ok(toks.some((t) => t.type === "strong"), `option ${label} must parse bold as strong token: ${JSON.stringify(toks)}`);
  }

  // Code spans containing literal ** stay untouched.
  const withCode = "Run `**keep ** literal` and **bold **!";
  assert.equal(normalizeInlineOptionMarkdown(withCode), "Run `**keep ** literal` and **bold**!");
});

test("all 5 decision option renderers use optionMarkdownNodes", () => {
  const root = path.resolve(new URL("../../ark_studio/web/js", import.meta.url).pathname);
  for (const rel of ["views/simple-home.js", "board-ui.js", "needs-ui.js"]) {
    const src = readFileSync(path.join(root, rel), "utf8");
    assert.match(src, /optionMarkdownNodes\(/, `${rel} must render decision options with optionMarkdownNodes`);
  }
});

test("backtick-quoted standalone unit refs are promoted to clickable unit capsules in dom.js", () => {
  const root = path.resolve(new URL("../../ark_studio/web/js", import.meta.url).pathname);
  const domSrc = readFileSync(path.join(root, "dom.js"), "utf8");
  assert.match(domSrc, /bareUnitRefs\(String\(token\.text \|\| ""\)\.trim\(\)\)/);
  assert.match(domSrc, /unitReference\(uidParts\[0\]\.ref\)/);
});
