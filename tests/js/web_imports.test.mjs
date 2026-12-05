// Verifies every relative ESM named import under ark_studio/web/js resolves to an
// actual export in the target module so broken imports (e.g. wrong module path)
// are caught in CI before deployment.
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import test from "node:test";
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
  for (const m of src.matchAll(/\bexport\s+(?:async\s+)?(?:function|const|let|var|class)\s+([A-Za-z_$][\w$]*)/g)) {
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

test("all relative ESM named imports under ark_studio/web/js match real exports", () => {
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
  for (const [f, src] of sources) {
    // Strip block & single-line comments to avoid false matches in docstrings.
    const cleanSrc = src.replace(/\/\*[\s\S]*?\*\//g, "").replace(/(^|\s)\/\/.*$/gm, "");
    for (const m of cleanSrc.matchAll(/\bimport\s*\{([^}]+)\}\s*from\s*["'](\.[^"']+\.js)["']/g)) {
      const target = path.resolve(path.dirname(f), m[2]);
      if (!target.startsWith(JS_ROOT)) {
        assert.ok(fs.existsSync(target), `Missing vendor module imported by ${path.relative(REPO_ROOT, f)}: ${m[2]}`);
        continue;
      }
      if (!sources.has(target)) {
        errors.push(`${path.relative(REPO_ROOT, f)} imports missing module ${m[2]}`);
        continue;
      }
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
  }
  assert.deepEqual(errors, [], `Broken ESM named imports:\n${errors.join("\n")}`);
});
