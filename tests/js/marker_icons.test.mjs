// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: node --experimental-vm-modules --test tests/js/marker_icons.test.mjs
// Verifies every built-in node marker and group resolves to a registered 24x24 SVG icon in icons.js.
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { test } from "node:test";
import vm from "node:vm";

import { DEFAULT_BOOKMARK_GROUPS } from "../../ark_studio/web/js/bookmarks-model.js";

const context = vm.createContext({
  document: {
    createElementNS: (_ns, tag) => {
      const attrs = {};
      const children = [];
      return {
        tagName: tag,
        attrs,
        children,
        setAttribute: (k, v) => { attrs[k] = String(v); },
        appendChild: (c) => { children.push(c); return c; },
      };
    },
    createElement: (tag) => ({
      tagName: tag,
      className: "",
      textContent: "",
      attrs: {},
      setAttribute(k, v) { this.attrs[k] = String(v); },
    }),
  },
});

const iconsSource = await readFile(new URL("../../ark_studio/web/js/icons.js", import.meta.url), "utf8");
const iconsMod = new vm.SourceTextModule(iconsSource, { context, identifier: "icons.js" });
await iconsMod.link(() => { throw new Error("icons.js must stay dependency-free"); });
await iconsMod.evaluate();
const I = iconsMod.namespace;

test("every built-in marker and marker group maps to a registered 24x24 SVG icon", () => {
  for (const group of DEFAULT_BOOKMARK_GROUPS) {
    const groupIcon = I.markerGroupIconName(group.id);
    assert.ok(I.hasIcon(groupIcon), `missing group icon for ${group.id}: ${groupIcon}`);
    for (const marker of group.markers) {
      const name = I.markerIconName(marker);
      assert.ok(name, `built-in marker ${marker.id} must resolve to an SVG icon name`);
      assert.ok(I.hasIcon(name), `icons.js PATHS missing ${name} for marker ${marker.id}`);
      const el = I.markerIconEl(marker, "bm-mk-ic");
      assert.equal(el.tagName, "svg");
      assert.equal(el.attrs.viewBox, "0 0 24 24");
      assert.ok(el.children.length > 0, `SVG for ${marker.id} must contain paths`);
    }
  }
});

test("custom bookmark folders use monochrome folder SVG while user-defined text glyphs fall back cleanly", () => {
  assert.equal(I.markerIconName({ id: "重要报告", custom: true }), "folder");
  const folderSvg = I.markerIconEl({ id: "重要报告", custom: true }, "xs");
  assert.equal(folderSvg.tagName, "svg");

  assert.equal(I.markerIconName({ id: "mood-happy", glyph: "☺" }), "");
  const fallback = I.markerIconEl({ id: "mood-happy", glyph: "☺" }, "xs");
  assert.equal(fallback.tagName, "span");
  assert.equal(fallback.textContent, "☺");
});
