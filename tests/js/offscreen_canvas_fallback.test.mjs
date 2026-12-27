// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for WKWebView / Safari OffscreenCanvas.getContext("2d") === null fallback (T-1039 / D-0895).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { SpriteCache } from "../../ark_studio/web/js/graph-sprites.js";

function makeFakeCtx() {
  const calls = [];
  return {
    calls,
    save() { calls.push("save"); },
    clearRect() {},
    beginPath() {},
    rect() {},
    clip() {},
    translate() {},
    scale() {},
    restore() { calls.push("restore"); },
  };
}

test("T-1039: SpriteCache falls back to DOM canvas when OffscreenCanvas.getContext('2d') returns null", () => {
  const prevOffscreen = globalThis.OffscreenCanvas;
  const prevDocument = globalThis.document;
  let domCreated = 0;
  const domCtx = makeFakeCtx();
  globalThis.OffscreenCanvas = class FakeOffscreen {
    constructor(w, h) { this.width = w; this.height = h; }
    getContext() { return null; }
  };
  globalThis.document = {
    createElement(tag) {
      if (tag === "canvas") {
        domCreated += 1;
        return { width: 0, height: 0, isDomFallback: true, getContext: () => domCtx };
      }
      return {};
    },
  };
  try {
    const cache = new SpriteCache();
    // Atlas-sized sprite (<= 256x128)
    let paintedAtlas = false;
    const e1 = cache.rasterise({ id: "n1", hash: "h1", bucket: 1, w: 64, h: 32, paint: () => { paintedAtlas = true; } });
    assert.ok(e1, "atlas sprite should be created via DOM fallback");
    assert.equal(paintedAtlas, true);
    assert.equal(e1.surface.isDomFallback, true);
    // Standalone large sprite (> 256x128)
    let paintedLarge = false;
    const e2 = cache.rasterise({ id: "n2", hash: "h2", bucket: 1, w: 320, h: 160, paint: () => { paintedLarge = true; } });
    assert.ok(e2, "large sprite should be created via DOM fallback");
    assert.equal(paintedLarge, true);
    assert.equal(e2.surface.isDomFallback, true);
    assert.ok(domCreated >= 2, `expected DOM fallback canvases, got ${domCreated}`);
  } finally {
    globalThis.OffscreenCanvas = prevOffscreen;
    globalThis.document = prevDocument;
  }
});

test("T-1039: SpriteCache returns null gracefully if both OffscreenCanvas and DOM canvas return null 2D ctx", () => {
  const prevDocument = globalThis.document;
  globalThis.document = { createElement: () => ({ getContext: () => null }) };
  try {
    const cache = new SpriteCache({ createSurface: () => ({ getContext: () => null }) });
    const e1 = cache.rasterise({ id: "n1", hash: "h1", bucket: 1, w: 40, h: 20, paint: () => { throw new Error("should not paint"); } });
    const e2 = cache.rasterise({ id: "n2", hash: "h2", bucket: 1, w: 320, h: 160, paint: () => { throw new Error("should not paint"); } });
    assert.equal(e1, null);
    assert.equal(e2, null);
  } finally {
    globalThis.document = prevDocument;
  }
});

test("T-1039: graph.js _renderSceneTile guards OffscreenCanvas.getContext('2d') returning null", () => {
  const src = readFileSync(resolve(process.cwd(), "ark_studio/web/js/graph.js"), "utf8");
  const start = src.indexOf("_renderSceneTile(set, i, j) {");
  const end = src.indexOf("_scheduleSceneTiles(", start);
  const fn = src.slice(start, end);
  assert.ok(fn.includes('canvas?.getContext?.("2d") || null'), "_renderSceneTile must null-check OffscreenCanvas context");
  assert.ok(fn.includes('document.createElement("canvas")'), "_renderSceneTile must fall back to DOM canvas");
  assert.ok(fn.includes("if (!tctx) return;"), "_renderSceneTile must exit cleanly if no 2D context is available");
});
