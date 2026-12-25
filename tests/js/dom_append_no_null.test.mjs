// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --test tests/js/dom_append_no_null.test.mjs
// T-0990 regression guard: browser-native Element.prototype.append / prepend /
// replaceChildren / before / after convert null, undefined, and false into
// literal text nodes ("null" / "undefined" / "false"), unlike our h() builder.
// This test scans every Web JS module so conditional null arguments can never
// slip back into native DOM insertion calls.
import assert from "node:assert/strict";
import { readdir, readFile } from "node:fs/promises";
import { join, relative } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const ROOT = fileURLToPath(new URL("../../", import.meta.url));
const WEB_JS_DIR = join(ROOT, "ark_studio/web/js");

async function walkJs(dir) {
  const out = [];
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const full = join(dir, entry.name);
    if (entry.isDirectory()) out.push(...(await walkJs(full)));
    else if (entry.name.endsWith(".js")) out.push(full);
  }
  return out.sort();
}

function skipComment(src, i) {
  if (src[i] === "/" && src[i + 1] === "/") {
    const nl = src.indexOf("\n", i + 2);
    return nl === -1 ? src.length : nl + 1;
  }
  if (src[i] === "/" && src[i + 1] === "*") {
    const end = src.indexOf("*/", i + 2);
    return end === -1 ? src.length : end + 2;
  }
  return i;
}

function topLevelSkeleton(expr) {
  let out = "";
  let depth = 0;
  let str = null;
  for (let i = 0; i < expr.length; i += 1) {
    const ch = expr[i];
    if (str) {
      if (ch === "\\") { i += 1; continue; }
      if (ch === str) str = null;
      continue;
    }
    const next = skipComment(expr, i);
    if (next !== i) { i = next - 1; continue; }
    if (ch === '"' || ch === "'" || ch === "`") { str = ch; continue; }
    if (ch === "(" || ch === "[" || ch === "{") {
      depth += 1;
      if (depth === 1) out += ch;
    } else if (ch === ")" || ch === "]" || ch === "}") {
      if (depth === 1) out += ch;
      depth = Math.max(0, depth - 1);
    } else if (depth === 0) {
      out += ch;
    }
  }
  return out;
}

function splitTopLevelArgs(argStr) {
  const args = [];
  let depth = 0;
  let str = null;
  let last = 0;
  for (let i = 0; i < argStr.length; i += 1) {
    const ch = argStr[i];
    if (str) {
      if (ch === "\\") { i += 1; continue; }
      if (ch === str) str = null;
      continue;
    }
    const next = skipComment(argStr, i);
    if (next !== i) { i = next - 1; continue; }
    if (ch === '"' || ch === "'" || ch === "`") { str = ch; continue; }
    if (ch === "(" || ch === "[" || ch === "{") depth += 1;
    else if (ch === ")" || ch === "]" || ch === "}") depth = Math.max(0, depth - 1);
    else if (ch === "," && depth === 0) {
      args.push(argStr.slice(last, i).trim());
      last = i + 1;
    }
  }
  const tail = argStr.slice(last).trim();
  if (tail) args.push(tail);
  return args;
}

function findNullableDomInsertions(src) {
  const hits = [];
  const callRe = /\.(?:append|prepend|replaceChildren|before|after)\s*\(/g;
  for (const m of src.matchAll(callRe)) {
    const prefix = src.slice(Math.max(0, m.index - 40), m.index);
    if (/(?:params|searchParams|form|fd|FormData|headers|URLSearchParams)\s*$/i.test(prefix)) continue;
    const start = m.index + m[0].length;
    let depth = 1;
    let str = null;
    let i = start;
    for (; i < src.length && depth > 0; i += 1) {
      const ch = src[i];
      if (str) {
        if (ch === "\\") { i += 1; continue; }
        if (ch === str) str = null;
        continue;
      }
      const next = skipComment(src, i);
      if (next !== i) { i = next - 1; continue; }
      if (ch === '"' || ch === "'" || ch === "`") { str = ch; continue; }
      if (ch === "(") depth += 1;
      else if (ch === ")") depth -= 1;
    }
    const argsStr = src.slice(start, i - 1);
    const line = src.slice(0, m.index).split("\n").length;
    for (const arg of splitTopLevelArgs(argsStr)) {
      const skel = topLevelSkeleton(arg).trim();
      if (
        /^(?:null|undefined|false)$/.test(skel)
        || /\?\s*(?:null|undefined|false)\b/.test(skel)
        || /:\s*(?:null|undefined|false)\b/.test(skel)
        || /(?:\|\||\?\?)\s*(?:null|undefined|false)\b/.test(skel)
        || (/&&/.test(skel) && !/\?/.test(skel))
      ) {
        hits.push({ line, call: m[0].trim(), arg: arg.replace(/\s+/g, " ").slice(0, 120) });
      }
    }
  }
  return hits;
}

test("scanner catches direct null literals and truthy-branch ternary nulls (T-0991)", () => {
  assert.equal(findNullableDomInsertions("el.append(a, null);").length, 1);
  assert.equal(findNullableDomInsertions("el.append(cond ? null : node);").length, 1);
  assert.equal(findNullableDomInsertions("el.append(cond ? node : undefined);").length, 1);
  assert.equal(findNullableDomInsertions("el.append(cond && node);").length, 1);
  assert.equal(findNullableDomInsertions("el.append(...[cond ? null : node].filter(Boolean));").length, 0);
});

test("no native DOM append/prepend/replaceChildren/before/after receives nullable top-level args", async () => {
  const files = await walkJs(WEB_JS_DIR);
  assert.ok(files.length > 50, "expected to scan Web JS source tree");
  const violations = [];
  for (const full of files) {
    const src = await readFile(full, "utf8");
    for (const hit of findNullableDomInsertions(src)) {
      violations.push(`${relative(ROOT, full)}:${hit.line} ${hit.call} -> ${hit.arg}`);
    }
  }
  assert.deepEqual(violations, [], `Found native DOM insertions that can stringify null/undefined/false:\n${violations.join("\n")}`);
});

test("regression: roadmap-run-ui and simple-home waterfall/hot cards never pass null to native append", async () => {
  const roadmapSrc = await readFile(join(WEB_JS_DIR, "roadmap-run-ui.js"), "utf8");
  assert.equal(findNullableDomInsertions(roadmapSrc).length, 0);
  const simpleHomeSrc = await readFile(join(WEB_JS_DIR, "views/simple-home.js"), "utf8");
  assert.equal(findNullableDomInsertions(simpleHomeSrc).length, 0);
});
