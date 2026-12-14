// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Scrollbars stay inside their pane's layer.  In Chromium, scrollbar-width or
// scrollbar-color on an element replaces the ::-webkit-scrollbar styles with
// native scrollbars; in overlay mode (Edge and WebView2 on Windows, macOS)
// those are painted after the pane's positioned content, above menus,
// popovers and dialogs that should cover them.  Only scrollbar-width:none is
// allowed on single elements; thin/colour stay in the Firefox and touch blocks.
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const read = (name) => readFileSync(new URL(`../../ark_studio/web/css/${name}`, import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
const readDesktopUi = (name) => readFileSync(new URL(`../../ark_studio/desktop/ui/${name}`, import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
const FIREFOX = "@supports (-moz-appearance:none){*{scrollbar-width:thin;scrollbar-color:var(--scroll) transparent}}";
const TOUCH = "@media (hover:none) and (pointer:coarse){*{scrollbar-width:thin;scrollbar-color:var(--scroll) transparent}}";
const MOZ_SUPPORTS_RE = /@supports\s*\(\s*-moz-appearance\s*:\s*none\s*\)\s*\{(?:[^{}]|\{[^{}]*\})*\}/g;

test("app.css sets scrollbar thin/colour only for Firefox and touch screens", () => {
  const css = read("app.css");
  assert.ok(css.includes(FIREFOX));
  assert.ok(css.includes(TOUCH));
  const rest = css.replace(FIREFOX, "").replace(TOUCH, "");
  assert.deepEqual([...rest.matchAll(/scrollbar-color\s*:[^;}]*/g)].map((m) => m[0]), []);
  const widths = [...rest.matchAll(/scrollbar-width\s*:\s*([^;}]*)/g)].map((m) => m[1].trim());
  assert.deepEqual(widths.filter((v) => v !== "none"), []);
});

test("mobile.css only hides scrollbars", () => {
  const css = read("mobile.css");
  assert.deepEqual([...css.matchAll(/scrollbar-color\s*:[^;}]*/g)].map((m) => m[0]), []);
  const widths = [...css.matchAll(/scrollbar-width\s*:\s*([^;}]*)/g)].map((m) => m[1].trim());
  assert.deepEqual(widths.filter((v) => v !== "none"), []);
});

test("desktop scrollbars are styled ::-webkit-scrollbar ones", () => {
  const css = read("app.css");
  assert.match(css, /::-webkit-scrollbar\{width:10px;height:10px\}/);
  assert.match(css, /::-webkit-scrollbar-thumb\{background:var\(--scroll\);background-clip:padding-box;border:2px solid transparent/);
});

test("wrapping textareas and session sidebar prevent zoomed horizontal scrollbars", () => {
  const css = read("app.css");
  assert.match(css, /textarea:not\(\[wrap="off"\]\):not\(\.ed-textarea\)\{[^}]*overflow-x:hidden[^}]*overflow-wrap:break-word/);
  assert.match(css, /\.ssb-input\{[^}]*overflow-x:hidden[^}]*overflow-y:auto[^}]*overflow-wrap:break-word/);
  assert.match(css, /\.sw-composer-input\{[^}]*overflow-x:hidden[^}]*overflow-y:auto[^}]*overflow-wrap:break-word/);
  assert.match(css, /\.ai-composer-input\{[^}]*overflow-x:hidden[^}]*overflow-y:auto[^}]*overflow-wrap:break-word/);
  assert.match(css, /\.ssb\{[^}]*overflow-x:hidden/);
  assert.match(css, /\.wb-view:has\(>\.ssb\)\{overflow:hidden\}/);
});

test("desktop/ui CSS scopes scrollbar-width/color to Firefox and stabilizes WebView2 gutter", () => {
  for (const name of ["desktop.css", "downloads.css"]) {
    const css = readDesktopUi(name);
    assert.match(css, MOZ_SUPPORTS_RE, `${name} should keep Firefox scrollbar-width/color inside @supports (-moz-appearance: none)`);
    const rest = css.replace(MOZ_SUPPORTS_RE, "");
    assert.deepEqual([...rest.matchAll(/scrollbar-color\s*:[^;}]*/g)].map((m) => m[0]), [], `${name} leaks scrollbar-color outside Firefox guard`);
    const widths = [...rest.matchAll(/scrollbar-width\s*:\s*([^;}]*)/g)].map((m) => m[1].trim());
    assert.deepEqual(widths.filter((v) => v !== "none"), [], `${name} leaks scrollbar-width outside Firefox guard`);
  }
  const desktopCss = readDesktopUi("desktop.css");
  assert.match(desktopCss, /\.content\s*\{[^}]*overflow-x\s*:\s*hidden[^}]*scrollbar-gutter\s*:\s*stable/);
  assert.match(desktopCss, /\.content::-webkit-scrollbar\s*\{[^}]*width\s*:\s*10px/);
  const downloadsCss = readDesktopUi("downloads.css");
  assert.match(downloadsCss, /\.dl-list\s*\{[^}]*overflow-x\s*:\s*hidden[^}]*scrollbar-gutter\s*:\s*stable/);
  assert.match(downloadsCss, /\.dl-list::-webkit-scrollbar\s*\{[^}]*width\s*:\s*10px/);
});
