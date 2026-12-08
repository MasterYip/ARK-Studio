// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import test from "node:test";
import vm from "node:vm";

const context = vm.createContext({});
const modules = new Map();
async function load(url) {
  if (modules.has(url.href)) return modules.get(url.href);
  const module = new vm.SourceTextModule(await readFile(url, "utf8"), { context, identifier: url.href });
  modules.set(url.href, module);
  await module.link((specifier, parent) => load(new URL(specifier, parent.identifier)));
  return module;
}
const module = await load(new URL("../../ark_studio/web/js/markdown.js", import.meta.url));
await module.evaluate();
const { markdownTokens, markdownInlineTokens, bareUrlEnd, bareWebLinks, standaloneWebUrl } = module.namespace;

test("Marked handles combined and nested emphasis, escapes and punctuation", () => {
  for (const source of ["***both***", "**_both_**", "__*both*__"]) {
    const tokens = markdownInlineTokens(source);
    const all = JSON.stringify(tokens);
    assert.ok(all.includes('"type":"strong"'), source);
    assert.ok(all.includes('"type":"em"'), source);
    assert.equal(tokens[0].raw, source);
  }
  const source = "**Bold with *Figure R3* and *Figure R4***.";
  const tokens = markdownInlineTokens(source);
  assert.equal(tokens[0].type, "strong");
  assert.equal(tokens[0].tokens.filter((t) => t.type === "em").length, 2);
  assert.equal(markdownInlineTokens("`***literal***`")[0].type, "codespan");
});

test("ARK references, math, citations and media survive inside standard Markdown", () => {
  const tokens = markdownInlineTokens("**[[F-0045]]** $a*b$ [12] /api/media/7/raw \\[[C-0001]]");
  assert.equal(tokens[0].tokens[0].type, "arkReference");
  for (const type of ["arkMath", "arkCitation", "arkMedia", "arkLiteral"]) {
    assert.ok(tokens.some((token) => token.type === type), type);
  }
  assert.equal(markdownInlineTokens("[12](https://example.com)")[0].type, "link");
});

test("GFM nested lists, tasks, tables, reference links and block math are parsed", () => {
  const tokens = markdownTokens("- [x] Outer\n  - **Inner**\n\n| left | right |\n| :--- | ---: |\n| x | y |\n\n$$\na^2+b^2\n$$\n\n[link][1]\n\n[1]: https://example.com\n");
  assert.ok(tokens[0].items[0].task);
  assert.ok(tokens[0].items[0].tokens.some((t) => t.type === "list"));
  assert.ok(tokens.some((t) => t.type === "table"));
  assert.ok(tokens.some((t) => t.type === "arkMathBlock"));
  assert.ok(tokens.some((t) => t.type === "paragraph" && t.tokens[0].type === "link"));
});

const autoLinks = (src) => markdownInlineTokens(src).filter((t) => t.type === "link").map((t) => t.href).join(" | ");

test("bare URL stops at CJK and full-width punctuation", () => {
  assert.equal(autoLinks("备用地址：https://ark-bkp.example.com:8443（Let's Encrypt 证书"), "https://ark-bkp.example.com:8443");
  assert.equal(autoLinks("见 https://example.com/a，然后"), "https://example.com/a");
  assert.equal(autoLinks("打开https://example.com/x。"), "https://example.com/x");
  assert.equal(autoLinks("www.example.com中文"), "https://www.example.com");
  assert.equal(autoLinks("见www.example.com/docs和https://a.example.com/b。"), "https://www.example.com/docs | https://a.example.com/b");
});

test("ASCII bare URLs, bare domains and host:port become clickable links without matching filenames", () => {
  assert.equal(autoLinks("see https://example.com/a_(b) now"), "https://example.com/a_(b)");
  assert.equal(autoLinks("see https://example.com/path."), "https://example.com/path");
  assert.equal(autoLinks("[https://example.com/bracket]"), "https://example.com/bracket");
  assert.equal(autoLinks("访问 github.com/MasterYip/ARK-Studio 和 ark-staging.example.com:8443"), "https://github.com/MasterYip/ARK-Studio | https://ark-staging.example.com:8443");
  assert.equal(autoLinks("本地服务 localhost:8890 或 127.0.0.1:8890/api/health"), "http://localhost:8890 | http://127.0.0.1:8890/api/health");
  assert.equal(autoLinks("参考 arxiv.org 和 docs.python.org/3/"), "https://arxiv.org | https://docs.python.org/3/");
  assert.equal(autoLinks("files: app.js manifest.go README.md color-tokens.json model.ai data.py"), "");
  assert.equal(bareUrlEnd("https://x.example/a)。"), "https://x.example/a");
  assert.equal(bareUrlEnd("https://x.example/a]"), "https://x.example/a");
  assert.equal(standaloneWebUrl("https://ark-staging.example.com:8443"), "https://ark-staging.example.com:8443");
  assert.equal(standaloneWebUrl("github.com/MasterYip/ARK-Studio"), "https://github.com/MasterYip/ARK-Studio");
  assert.equal(standaloneWebUrl("app.js"), "");
  assert.equal(standaloneWebUrl("javascript:alert(1)"), "");
  const split = bareWebLinks("见https://a.example.com，再看github.com/x/y和T-0150");
  assert.equal(split.filter((p) => typeof p !== "string").map((p) => p.href).join("|"), "https://a.example.com|https://github.com/x/y");
});
test("a bare task: path is a link; a word ending in task: is not", () => {
  const tokens = markdownInlineTokens("see task:20261124_T-0117/artifacts/out.mp4。然后 multitask:x");
  const links = tokens.filter((t) => t.type === "link");
  assert.equal(links.length, 1);
  assert.equal(links[0].href, "task:20261124_T-0117/artifacts/out.mp4");
  const linked = markdownInlineTokens("[Task folder](task:20261124_T-0117/)").find((t) => t.type === "link");
  assert.equal(linked.href, "task:20261124_T-0117/");
});

test("prices stay text; real inline math still parses", () => {
  const math = (s) => JSON.parse(JSON.stringify(markdownInlineTokens(s).filter((t) => t.type === "arkMath").map((t) => t.text)));
  assert.deepEqual(math("its first policy for $0.44 and scored 0/6, capped at $15."), []);
  assert.deepEqual(math("costs $5 and $10 total"), []);
  assert.deepEqual(math("where $x^2 + y$ and $n$ hold"), ["x^2 + y", "n"]);
});

test("a Markdown link to a unit labelled with its uid becomes a unit capsule", () => {
  const link = (src) => markdownInlineTokens(src).find((token) => token.type === "link");
  assert.equal(module.namespace.unitLinkRef(link("见 [D-0059](D-0059#options)。")), "D-0059");
  assert.equal(module.namespace.unitLinkRef(link("[T-12](prj_ab12/T-12)")), "prj_ab12/T-12");
  assert.equal(module.namespace.unitLinkRef(link("[选项](D-0059#options)")), "");
  assert.equal(module.namespace.unitLinkRef(link("[D-1](https://example.com)")), "");
});

test("bare unit ids in text become capsules; paths, words and anchors stay text", () => {
  const refs = (s) => module.namespace.bareUnitRefs(s).filter((p) => typeof p !== "string").map((p) => p.ref);
  const eq = (a, b) => assert.equal(JSON.stringify(a), JSON.stringify(b));
  eq(refs("候选清单见 T-0150 任务文件夹，按 D-0059 选方案"), ["T-0150", "D-0059"]);
  eq(refs("见T-0150。(TP-0012) RUN-0003"), ["T-0150", "TP-0012", "RUN-0003"]);
  eq(refs("tasks/T-0150/a.md GPT-4 RTX-4070 #T-0150 X-12 T-0150a abc-T-0150"), []);
  eq(module.namespace.bareUnitRefs("a T-0150 b"), ["a ", { ref: "T-0150" }, " b"]);
});

test("CJK punctuation inside bold delimiters still parses as strong without eating code spans", () => {
  for (const [src, wantStrong] of [
    ["**结论：**整体健康", "结论："],
    ["**你好！**世界", "你好！"],
    ["这是**「测试」**内容", "「测试」"],
    ["**粗体（括号）**后面", "粗体（括号）"],
  ]) {
    const tokens = markdownInlineTokens(src);
    const strong = tokens.find((t) => t.type === "strong");
    assert.ok(strong, `expected strong in ${src}`);
    assert.equal(strong.text, wantStrong, src);
  }
  const code = markdownInlineTokens("`**结论：**`");
  assert.equal(code.length, 1);
  assert.equal(code[0].type, "codespan");
  const pair = markdownInlineTokens("**甲**，**乙**");
  assert.equal(pair.filter((t) => t.type === "strong").length, 2);
});
