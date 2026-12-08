// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Guardrail: keep ark_studio/web/js/ free of static ES module import cycles
// and prevent large dynamic-import strongly connected components (SCCs) from
// regrowing.  Phase 1 P0 eliminated the 4 static SCCs (max size 17) and broke
// the 37-file static+dynamic SCC down to two intentional size-2 lazy loaders.

import test from "node:test";
import assert from "node:assert/strict";
import { readdirSync, readFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

const HERE = path.dirname(fileURLToPath(import.meta.url));
const JS_ROOT = path.resolve(HERE, "../../ark_studio/web/js");

function walkJs(dir, base = dir, out = []) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walkJs(full, base, out);
    else if (entry.isFile() && entry.name.endsWith(".js")) {
      out.push(path.relative(base, full).split(path.sep).join("/"));
    }
  }
  return out.sort();
}

function stripComments(source) {
  return source
    .replace(/\/\*[\s\S]*?\*\//g, "")
    .replace(/(^|[^:\\])\/\/[^\n]*/g, "$1");
}

function buildGraph(files, { includeDynamic = false } = {}) {
  const fileSet = new Set(files);
  const graph = new Map(files.map((f) => [f, new Set()]));
  const staticRe = /(?:(?:from|import)\s+)["'](\.[^"']+\.js)["']/g;
  const dynamicRe = /\bimport\s*\(\s*["'](\.[^"']+\.js)["']\s*\)/g;

  for (const rel of files) {
    const src = stripComments(readFileSync(path.join(JS_ROOT, rel), "utf8"));
    const dir = path.posix.dirname(rel);
    const addTarget = (spec) => {
      const target = path.posix.normalize(dir === "." ? spec : path.posix.join(dir, spec));
      if (fileSet.has(target)) graph.get(rel).add(target);
    };
    for (const m of src.matchAll(staticRe)) addTarget(m[1]);
    if (includeDynamic) {
      for (const m of src.matchAll(dynamicRe)) addTarget(m[1]);
    }
  }
  return graph;
}

function findNonTrivialSccs(graph) {
  let index = 0;
  const stack = [];
  const onStack = new Set();
  const indices = new Map();
  const lowlink = new Map();
  const sccs = [];

  function strongconnect(v) {
    indices.set(v, index);
    lowlink.set(v, index);
    index += 1;
    stack.push(v);
    onStack.add(v);

    for (const w of [...graph.get(v)].sort()) {
      if (!indices.has(w)) {
        strongconnect(w);
        lowlink.set(v, Math.min(lowlink.get(v), lowlink.get(w)));
      } else if (onStack.has(w)) {
        lowlink.set(v, Math.min(lowlink.get(v), indices.get(w)));
      }
    }

    if (lowlink.get(v) === indices.get(v)) {
      const scc = [];
      let w;
      do {
        w = stack.pop();
        onStack.delete(w);
        scc.push(w);
      } while (w !== v);
      if (scc.length > 1 || graph.get(v).has(v)) {
        sccs.push(scc.sort());
      }
    }
  }

  for (const v of [...graph.keys()].sort()) {
    if (!indices.has(v)) strongconnect(v);
  }
  return sccs;
}

test("ark_studio/web/js has zero static import cycles", () => {
  const files = walkJs(JS_ROOT);
  assert.ok(files.length > 100, `expected >100 JS modules, got ${files.length}`);
  const sccs = findNonTrivialSccs(buildGraph(files, { includeDynamic: false }));
  assert.deepEqual(sccs, [], `static import cycles found: ${JSON.stringify(sccs)}`);
});

test("ark_studio/web/js static+dynamic import graph stays below Phase-1 watermark (max SCC <= 2, count <= 2)", () => {
  const files = walkJs(JS_ROOT);
  const sccs = findNonTrivialSccs(buildGraph(files, { includeDynamic: true }));
  const maxSize = sccs.reduce((m, s) => Math.max(m, s.length), 0);
  assert.ok(maxSize <= 2, `max static+dynamic SCC size ${maxSize} exceeds 2: ${JSON.stringify(sccs)}`);
  assert.ok(sccs.length <= 2, `static+dynamic SCC count ${sccs.length} exceeds 2: ${JSON.stringify(sccs)}`);
});

test("board-ui.js imports NEEDS_CHANGED directly instead of using a TDZ literal workaround", () => {
  const src = readFileSync(path.join(JS_ROOT, "board-ui.js"), "utf8");
  assert.match(src, /\bNEEDS_CHANGED\b[\s\S]*from\s+["']\.\/needs-ui\.js["']/);
  assert.match(src, /document\.addEventListener\(\s*NEEDS_CHANGED\s*,/);
  assert.doesNotMatch(src, /document\.addEventListener\(\s*["']ark:needs-changed["']/);
});
