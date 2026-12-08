// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The wheel scrolls a preview strip sideways until its end, then the page.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../ark_studio/web/js/needs-ui.js", import.meta.url), "utf8");
const body = src.match(/export function stripWheel\(strip, event\) \{[^]*?\n\}/)[0].replace("export ", "");
const stripWheel = new Function(`${body}; return stripWheel;`)();

const wheel = (deltaY, extra = {}) => {
  const e = { deltaY, deltaX: 0, deltaMode: 0, ctrlKey: false, prevented: false, ...extra };
  e.preventDefault = () => { e.prevented = true; };
  return e;
};

test("wheel moves the strip sideways and stops at its ends", () => {
  const strip = { scrollWidth: 500, clientWidth: 200, scrollLeft: 0 };
  let e = wheel(100);
  assert.equal(stripWheel(strip, e), true);
  assert.equal(strip.scrollLeft, 100);
  assert.ok(e.prevented);
  stripWheel(strip, wheel(1000));
  assert.equal(strip.scrollLeft, 300);
  e = wheel(100); // at the end: the page scrolls
  assert.equal(stripWheel(strip, e), false);
  assert.ok(!e.prevented);
  assert.equal(stripWheel({ scrollWidth: 500, clientWidth: 200, scrollLeft: 0 }, wheel(-50)), false);
});

test("a strip that fits, a sideways swipe or Ctrl+wheel are left alone", () => {
  assert.equal(stripWheel({ scrollWidth: 200, clientWidth: 200, scrollLeft: 0 }, wheel(100)), false);
  assert.equal(stripWheel({ scrollWidth: 500, clientWidth: 200, scrollLeft: 0 }, wheel(10, { deltaX: 40 })), false);
  assert.equal(stripWheel({ scrollWidth: 500, clientWidth: 200, scrollLeft: 0 }, wheel(100, { ctrlKey: true })), false);
});

test("the strip listens for the wheel", () => {
  assert.match(src, /strip\.addEventListener\("wheel", \(event\) => stripWheel\(strip, event\), \{ passive: false \}\)/);
});
