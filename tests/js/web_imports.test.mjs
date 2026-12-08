// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Verifies every relative ESM import/re-export/dynamic import under
// ark_studio/web/js parses cleanly and resolves to an actual file and export
// in the target module so broken imports are caught in CI before deployment.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

const REPO_ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const JS_ROOT = path.join(REPO_ROOT, "ark_studio/web/js");

function walkJs(dir, out = []) {
  for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name);
    if (entry.isDirectory()) walkJs(full, out);
    else if (entry.name.endsWith(".js")) out.push(full);
  }
  return out;
}

function collectDirectExports(src) {
  const names = new Set();
  for (const m of src.matchAll(/\bexport\s+(?:async\s+)?(?:function\*?|const|let|var|class)\s+([A-Za-z_$][\w$]*)/g)) {
    names.add(m[1]);
  }
  for (const m of src.matchAll(/\bexport\s+(?:const|let|var)\s*\{([^}]+)\}\s*=/g)) {
    for (const part of m[1].split(",")) {
      const clean = part.trim().split("=")[0].trim();
      if (!clean) continue;
      const segs = clean.split(":");
      names.add((segs[1] || segs[0]).trim());
    }
  }
  for (const m of src.matchAll(/\bexport\s*\{([^}]+)\}(?:\s*from\s*["'][^"']+["'])?/g)) {
    for (const part of m[1].split(",")) {
      const clean = part.trim();
      if (!clean) continue;
      const segs = clean.split(/\s+as\s+/);
      names.add((segs[1] || segs[0]).trim());
    }
  }
  if (/\bexport\s+default\b/.test(src)) names.add("default");
  return names;
}

function stripComments(src) {
  return src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|[^:])\/\/.*$/gm, "$1");
}

test("all relative ESM imports, re-exports, dynamic imports and syntax under ark_studio/web/js are valid", () => {
  const files = walkJs(JS_ROOT);
  const sources = new Map(files.map((f) => [path.resolve(f), fs.readFileSync(f, "utf8")]));
  const directExports = new Map();
  for (const [f, src] of sources) directExports.set(f, collectDirectExports(src));

  const resolvedExports = (filePath, seen = new Set()) => {
    const abs = path.resolve(filePath);
    if (seen.has(abs)) return new Set();
    seen.add(abs);
    const out = new Set(directExports.get(abs) || []);
    const src = sources.get(abs) || "";
    for (const m of src.matchAll(/\bexport\s*\*\s*from\s*["'](\.[^"']+\.js)["']/g)) {
      const target = path.resolve(path.dirname(abs), m[1]);
      for (const name of resolvedExports(target, seen)) out.add(name);
    }
    return out;
  };

  const errors = [];
  const checkTargetExists = (fromFile, spec, kind) => {
    const target = path.resolve(path.dirname(fromFile), spec);
    if (!fs.existsSync(target)) {
      errors.push(`${path.relative(REPO_ROOT, fromFile)} ${kind} missing module ${spec}`);
      return null;
    }
    return target;
  };

  for (const [f, src] of sources) {
    // Parse syntax of every file using SourceTextModule (classic boot/login scripts also parse cleanly as modules unless they use strict-mode violations).
    if (typeof vm.SourceTextModule === "function" && !/(?:^|\/)(?:boot|login|startup-graph|vendor\/)/.test(path.relative(JS_ROOT, f))) {
      try {
        new vm.SourceTextModule(src, { identifier: f });
      } catch (err) {
        errors.push(`${path.relative(REPO_ROOT, f)} failed ESM parse: ${err.message}`);
      }
    }

    const cleanSrc = stripComments(src);

    // 1. Named static imports: import { a, b as c } from "./x.js"
    for (const m of cleanSrc.matchAll(/\bimport\s*(?:[A-Za-z_$][\w$]*\s*,\s*)?\{([^}]+)\}\s*from\s*["'](\.[^"']+\.js)["']/g)) {
      const target = checkTargetExists(f, m[2], "imports");
      if (!target || !target.startsWith(JS_ROOT)) continue;
      const ex = resolvedExports(target);
      for (const part of m[1].split(",")) {
        const clean = part.trim();
        if (!clean) continue;
        const orig = clean.split(/\s+as\s+/)[0].trim();
        if (!ex.has(orig)) {
          errors.push(`${path.relative(REPO_ROOT, f)} imports missing export '${orig}' from ${m[2]}`);
        }
      }
    }

    // 2. Default imports: import foo from "./x.js"
    for (const m of cleanSrc.matchAll(/\bimport\s+([A-Za-z_$][\w$]*)\s+from\s*["'](\.[^"']+\.js)["']/g)) {
      const target = checkTargetExists(f, m[2], "default-imports");
      if (!target || !target.startsWith(JS_ROOT)) continue;
      if (!resolvedExports(target).has("default")) {
        errors.push(`${path.relative(REPO_ROOT, f)} default-imports missing default export from ${m[2]}`);
      }
    }

    // 3. Namespace & side-effect imports: import * as x from "./x.js", import "./x.js"
    for (const m of cleanSrc.matchAll(/\bimport\s+\*\s+as\s+[A-Za-z_$][\w$]*\s+from\s*["'](\.[^"']+\.js)["']/g)) {
      checkTargetExists(f, m[1], "namespace-imports");
    }
    for (const m of cleanSrc.matchAll(/\bimport\s+["'](\.[^"']+\.js)["']/g)) {
      checkTargetExists(f, m[1], "side-effect-imports");
    }

    // 4. Re-exports: export { a } from "./x.js" and export * from "./x.js"
    for (const m of cleanSrc.matchAll(/\bexport\s*\{([^}]+)\}\s*from\s*["'](\.[^"']+\.js)["']/g)) {
      const target = checkTargetExists(f, m[2], "re-exports");
      if (!target || !target.startsWith(JS_ROOT)) continue;
      const ex = resolvedExports(target);
      for (const part of m[1].split(",")) {
        const clean = part.trim();
        if (!clean) continue;
        const orig = clean.split(/\s+as\s+/)[0].trim();
        if (!ex.has(orig)) {
          errors.push(`${path.relative(REPO_ROOT, f)} re-exports missing export '${orig}' from ${m[2]}`);
        }
      }
    }
    for (const m of cleanSrc.matchAll(/\bexport\s*\*\s*(?:as\s+[A-Za-z_$][\w$]*\s+)?from\s*["'](\.[^"']+\.js)["']/g)) {
      checkTargetExists(f, m[1], "star-re-exports");
    }

    // 5. Dynamic imports: import("./x.js")
    for (const m of cleanSrc.matchAll(/\bimport\s*\(\s*["'](\.[^"']+\.js)["']\s*\)/g)) {
      checkTargetExists(f, m[1], "dynamically imports");
    }
  }
  assert.deepEqual(errors, [], `Broken ESM imports/syntax:\n${errors.join("\n")}`);
});
