// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/login_assets.test.mjs
// The login page is served before sign-in, and only the paths in
// LOGIN_ASSETS (static_gen.go) are public. Every module the login page
// imports, directly or through other modules, must be on that list, or the
// browser gets the login redirect instead of JavaScript (a "module MIME type"
// error on every sign-in; dark-soft.js, 2026-11-28).
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";

const root = new URL("../../", import.meta.url);
const read = (rel) => readFile(new URL(rel, root), "utf8");

async function loginAssets() {
  const go = await read("ark_studio/server/internal/server/static_gen.go");
  const line = go.split("\n").find((l) => l.startsWith("var loginAssets = set("));
  assert.ok(line, "loginAssets in static_gen.go");
  return new Set([...line.matchAll(/"([^"]+)"/g)].map((m) => m[1]));
}

async function importsOf(path) {
  const src = await read(`ark_studio/web${path}`);
  const out = [];
  // Static imports, side-effect imports and dynamic import("./x.js").
  const re = /^\s*import\s[^;]*?from\s+["'](\.\/[^"']+)["']|^\s*import\s+["'](\.\/[^"']+)["']|import\(\s*["'](\.\/[^"']+)["']\s*\)/gm;
  for (const m of src.matchAll(re)) {
    const rel = m[1] || m[2] || m[3];
    out.push(new URL(rel, `http://x${path}`).pathname);
  }
  return out;
}

test("every module the login page loads is a public login asset", async () => {
  const assets = await loginAssets();
  const html = await read("ark_studio/web/login.html").catch(() => "");
  const entries = new Set(["/js/login.js"]);
  for (const m of html.matchAll(/src="\.?(\/js\/[^"?]+)/g)) entries.add(m[1]);
  const seen = new Set();
  const queue = [...entries];
  while (queue.length) {
    const path = queue.shift();
    if (seen.has(path)) continue;
    seen.add(path);
    for (const dep of await importsOf(path)) queue.push(dep);
  }
  const missing = [...seen].filter((p) => !assets.has(p));
  assert.deepEqual(missing, [], `login page modules not in LOGIN_ASSETS: ${missing.join(", ")}`);
  assert.ok(seen.has("/js/dark-soft.js"), "graph-core.js pulls in dark-soft.js");
});
