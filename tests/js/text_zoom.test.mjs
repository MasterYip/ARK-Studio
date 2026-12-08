// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Text size of the editor and Markdown displays (Ctrl+wheel over them) and
// the page zoom keys staying free for the browser / desktop shell.
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";
import {
  TEXT_ZOOM_KEY, TEXT_ZOOM_MAX, TEXT_ZOOM_MIN, TEXT_ZOOM_TARGETS, clampTextZoom, isResetKey, isTextZoomWheel,
  nextTextZoom, readTextZoom, wheelPixels, writeTextZoom,
} from "../../ark_studio/web/js/text-zoom-model.js";
import { matchChord, shortcutIsUsable, DEFAULT_SHORTCUTS } from "../../ark_studio/web/js/shortcuts.js";

const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");
const sw = readFileSync(new URL("../../ark_studio/web/sw.js", import.meta.url), "utf8");

function memStorage(init = {}) {
  const map = new Map(Object.entries(init));
  return {
    getItem: (k) => (map.has(k) ? map.get(k) : null),
    setItem: (k, v) => map.set(k, String(v)),
    removeItem: (k) => map.delete(k),
    map,
  };
}

test("text size stays within 70 % and 200 %, snapping near 100 %", () => {
  assert.equal(clampTextZoom(5), TEXT_ZOOM_MAX);
  assert.equal(clampTextZoom(0.1), TEXT_ZOOM_MIN);
  assert.equal(clampTextZoom("abc"), 1);
  assert.equal(clampTextZoom(-1), 1);
  assert.equal(clampTextZoom(1.012), 1);
  assert.equal(clampTextZoom(1.234), 1.23);
});

test("one wheel notch is a small step; up is larger text", () => {
  const up = nextTextZoom(1, -100);
  const down = nextTextZoom(1, 100);
  assert.ok(up > 1.08 && up < 1.13, `notch up ${up}`);
  assert.ok(down < 0.92 && down > 0.88, `notch down ${down}`);
  // A pinch sends many small events: they add up smoothly.
  let z = 1;
  for (let i = 0; i < 10; i++) z = nextTextZoom(z, -10);
  assert.ok(Math.abs(z - up) < 0.01, `ten pinch steps ${z} ~ one notch ${up}`);
  // One huge event cannot jump far, and the range holds.
  assert.ok(nextTextZoom(1, -5000) <= 1.17);
  let max = 1;
  for (let i = 0; i < 50; i++) max = nextTextZoom(max, -100);
  assert.equal(max, TEXT_ZOOM_MAX);
  let min = 1;
  for (let i = 0; i < 50; i++) min = nextTextZoom(min, 100);
  assert.equal(min, TEXT_ZOOM_MIN);
});

test("wheel line and page modes become pixels", () => {
  assert.equal(wheelPixels({ deltaY: 3, deltaMode: 1 }), 99);
  assert.equal(wheelPixels({ deltaY: 1, deltaMode: 2 }, 700), 700);
  assert.equal(wheelPixels({ deltaY: -40 }), -40);
  assert.equal(wheelPixels({}), 0);
});

test("only an unhandled Ctrl+wheel changes the text size", () => {
  assert.equal(isTextZoomWheel({ ctrlKey: true }), true);
  assert.equal(isTextZoomWheel({ ctrlKey: false }), false);
  // The graph (and the image viewer) handle their own Ctrl+wheel first.
  assert.equal(isTextZoomWheel({ ctrlKey: true, defaultPrevented: true }), false);
});

test("Ctrl+0 (Cmd+0 on macOS) resets, main row or numpad", () => {
  assert.equal(isResetKey({ ctrlKey: true, key: "0", code: "Digit0" }), true);
  assert.equal(isResetKey({ ctrlKey: true, key: "Insert", code: "Numpad0" }), true);
  assert.equal(isResetKey({ ctrlKey: true, key: "1", code: "Digit1" }), false);
  assert.equal(isResetKey({ key: "0", code: "Digit0" }), false);
  assert.equal(isResetKey({ ctrlKey: true, shiftKey: true, key: ")", code: "Digit0" }), false);
  assert.equal(isResetKey({ metaKey: true, key: "0", code: "Digit0" }, true), true);
  assert.equal(isResetKey({ ctrlKey: true, key: "0", code: "Digit0" }, true), false);
});

test("Ctrl+K Ctrl+0 in the Editor stays the fold chord", () => {
  // text-zoom.js skips the key after a chord prefix.
  const ctrlK = { ctrlKey: true, key: "k", code: "KeyK", altKey: false, shiftKey: false, metaKey: false };
  assert.equal(matchChord(ctrlK, DEFAULT_SHORTCUTS, "").type, "prefix");
  const zoom = readFileSync(new URL("../../ark_studio/web/js/text-zoom.js", import.meta.url), "utf8");
  assert.match(zoom, /if \(chordKey \|\| event\.defaultPrevented/);
});

test("the size is remembered; 100 % leaves no entry", () => {
  const store = memStorage();
  assert.equal(readTextZoom(store), 1);
  assert.equal(writeTextZoom(store, 1.25), 1.25);
  assert.equal(store.getItem(TEXT_ZOOM_KEY), "1.25");
  assert.equal(readTextZoom(store), 1.25);
  assert.equal(writeTextZoom(store, 1.005), 1);
  assert.equal(store.map.has(TEXT_ZOOM_KEY), false);
  assert.equal(readTextZoom(memStorage({ [TEXT_ZOOM_KEY]: "9" })), TEXT_ZOOM_MAX);
  assert.equal(readTextZoom({ getItem() { throw new Error("blocked"); } }), 1);
});

test("Markdown, the editor, the node body and comments scale; the graph does not", () => {
  for (const sel of [".rich", ".ed-code", ".ed-markdown", ".nd-body", ".comments-input", ".inspector-body-input"]) {
    assert.ok(TEXT_ZOOM_TARGETS.includes(sel), sel);
  }
  assert.doesNotMatch(TEXT_ZOOM_TARGETS, /graph|canvas/);
  assert.match(css, /\.rich\{font-size:calc\(var\(--fs-ui\) \* var\(--text-zoom,1\)\)/);
  assert.match(css, /\.ed-code \{[^}]*font: calc\(var\(--fs-ui\) \* var\(--text-zoom,1\)\)\/1\.6 var\(--mono\)/);
  assert.match(css, /\.nd-source-input \{[^}]*font: calc\(var\(--fs-ui\) \* var\(--text-zoom,1\)\)/);
  assert.match(css, /\.text-zoom-pill\{/);
  // Display › text size (--font-scale) is a separate setting.
  assert.match(css, /html\{height:100%;font-size:calc\(16px \* var\(--font-scale,1\)\)/);
  assert.match(sw, /"\.\/js\/text-zoom\.js"/);
  assert.match(sw, /"\.\/js\/text-zoom-model\.js"/);
});

test("page zoom keys cannot be taken by custom shortcuts", () => {
  for (const spec of ["Ctrl+=", "Ctrl+-", "Ctrl+0", "Meta+=", "Meta+-", "Meta+0"]) {
    assert.equal(shortcutIsUsable(spec, "palette"), false, spec);
  }
  // As the second key of a chord Ctrl+0 is still fine (fold all).
  assert.equal(shortcutIsUsable("Ctrl+K Ctrl+0", "editorFoldAll"), true);
});
