// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Load test: every stylesheet and local script referenced by index.html must
// exist, be listed in the service worker shell precache, and not duplicate.
// Run: node --test tests/js/index_assets.test.mjs
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";

const WEB = new URL("../../ark_studio/web/", import.meta.url);

function shellAssets() {
  const source = fs.readFileSync(new URL("sw.js", WEB), "utf8");
  const match = source.match(/const SHELL_ASSETS = \[([\s\S]*?)\];/);
  assert.ok(match, "sw.js SHELL_ASSETS must exist");
  return [...match[1].matchAll(/"([^"]+)"/g)].map((m) => m[1]);
}

test("index.html stylesheets and scripts exist and are precached exactly once", () => {
  const html = fs.readFileSync(new URL("index.html", WEB), "utf8");
  const assets = shellAssets();
  assert.equal(new Set(assets).size, assets.length, "SHELL_ASSETS has duplicates");
  const styles = [...html.matchAll(/<link\b[^>]*\bdata-ark-style\b[^>]*>/g)].map((m) => {
    const href = m[0].match(/\bhref="([^"]+)"/);
    assert.ok(href, `style link without href: ${m[0]}`);
    return href[1];
  });
  assert.ok(styles.length >= 20, "index.html should declare its stylesheets");
  const scripts = [...html.matchAll(/<script\b[^>]*\bsrc="([^"]+)"/g)].map((m) => m[1]);
  for (const asset of [...styles, ...scripts]) {
    assert.ok(asset.startsWith("./"), `asset must be relative: ${asset}`);
    const file = path.join(WEB.pathname, asset.slice(2));
    assert.ok(fs.existsSync(file), `missing file for ${asset}`);
    assert.ok(assets.includes(asset), `sw.js SHELL_ASSETS is missing ${asset}`);
  }
  // And every CSS precached by the service worker must exist on disk.
  for (const asset of assets.filter((a) => a.endsWith(".css"))) {
    assert.ok(fs.existsSync(path.join(WEB.pathname, asset.slice(2))), `missing precached stylesheet ${asset}`);
  }
  // T-0873: the free-form widget board module is part of the shell precache.
  assert.ok(assets.includes("./js/home-widget-board.js"), "sw.js SHELL_ASSETS is missing the widget board module");
  assert.ok(fs.existsSync(path.join(WEB.pathname, "js/home-widget-board.js")));
});
