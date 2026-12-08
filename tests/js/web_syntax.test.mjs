// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/web_syntax.test.mjs
// WebKit-only failures of the web app (macOS desktop app, Safari, WebKitGTK).
//
// 1. Regex lookbehind ((?<= / (?<!) is a SyntaxError in WebKit before Safari
//    16.4 (macOS 10.15 ends at Safari 15). In a regex literal the module does
//    not parse, so every module importing it fails and the app stays empty.
// 2. Rich text players: DOMPurify hands back a fragment of its own inert
//    document; a <video> moved through it never loads in WebKit (a black
//    box, networkState NETWORK_NO_SOURCE). dom.js takes the fragment into
//    the page's document first and starts each player's load again.
import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { readFile } from "node:fs/promises";
import { join, relative } from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import vm from "node:vm";

const ROOT = fileURLToPath(new URL("../../", import.meta.url));
const WEB = join(ROOT, "ark_studio", "web");
const SKIP_DIRS = new Set(["vendor", "node_modules"]);

function sources(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      if (!SKIP_DIRS.has(name)) sources(path, out);
    } else if (/\.(?:m?js|html)$/.test(name)) out.push(path);
  }
  return out;
}

test("no regex lookbehind in the web app or the desktop pages", () => {
  const files = [
    ...sources(WEB),
    ...sources(join(ROOT, "ark_studio", "desktop", "ui")),
    join(ROOT, "ark_studio", "desktop", "src-tauri", "src", "shell.js"),
  ];
  assert.ok(files.length > 100, "web sources found");
  const found = [];
  for (const file of files) {
    readFileSync(file, "utf8").split("\n").forEach((line, index) => {
      if (line.includes("(?<=") || line.includes("(?<!")) found.push(`${relative(ROOT, file)}:${index + 1}`);
    });
  }
  assert.deepEqual(found, [], "lookbehind fails to parse in WebKit before Safari 16.4");
});

// dom.js with every import replaced by a stub that exports the imported names.
async function loadDom(document) {
  const context = vm.createContext({ document, console, setTimeout: () => 0, clearTimeout: () => {} });
  const domUrl = new URL("../../ark_studio/web/js/dom.js", import.meta.url);
  const source = await readFile(domUrl, "utf8");
  const stubs = new Map();
  for (const m of source.matchAll(/import\s*\{([^}]*)\}\s*from\s*"([^"]+)"/g)) {
    const names = m[1].split(",").map((part) => part.trim().split(/\s+as\s+/)[0]).filter(Boolean);
    stubs.set(m[2], [...new Set([...(stubs.get(m[2]) || []), ...names])]);
  }
  for (const m of source.matchAll(/import\s+"([^"]+)"/g)) if (!stubs.has(m[1])) stubs.set(m[1], []);
  const module = new vm.SourceTextModule(source, { context, identifier: domUrl.href });
  await module.link((specifier) => new vm.SourceTextModule(
    (stubs.get(specifier) || []).map((name) => `export const ${name} = undefined;`).join("\n"), { context }));
  await module.evaluate();
  return module.namespace;
}

test("a fragment of another document is moved into the page's document", async () => {
  let adopted = 0;
  const page = { adoptNode: (node) => { adopted += 1; node.ownerDocument = page; return node; } };
  const { adoptIntoPage } = await loadDom(page);
  const inert = { ownerDocument: { inert: true } };
  assert.equal(adoptIntoPage(inert), inert, "the page's document by default");
  assert.equal(inert.ownerDocument, page);
  assert.equal(adopted, 1);
  assert.equal(adoptIntoPage({ ownerDocument: page }, page).ownerDocument, page);
  assert.equal(adopted, 1, "a fragment of this document stays as it is");
  const other = { ownerDocument: { inert: true } };
  assert.equal(adoptIntoPage(other, {}), other, "no adoptNode (fake DOMs): unchanged");
});

test("rich HTML is adopted before the players go in, and every player loads again", () => {
  const source = readFileSync(join(WEB, "js", "dom.js"), "utf8");
  const body = source.slice(source.indexOf("function htmlNodes("), source.indexOf("return fragment;", source.indexOf("function htmlNodes(")));
  const adopt = body.indexOf("adoptIntoPage(sanitizeRichHtml(source))");
  assert.ok(adopt > 0, "htmlNodes adopts DOMPurify's fragment");
  assert.ok(adopt < body.indexOf("slot.replaceWith"), "adopted before the slot players are inserted");
  assert.match(body.slice(body.indexOf('querySelectorAll("video,audio")')), /media\.load\?\.\(\)/);
});
