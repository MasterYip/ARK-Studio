// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Node details: players survive the panel's rebuild on live updates.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { collectLiveMedia, mediaKey, reuseMedia } from "../../ark_studio/web/js/media-keep.js";

function element(localName, attrs = {}, drawer = null, dataset = {}) {
  const attributes = new Map(Object.entries(attrs));
  return {
    localName, dataset,
    getAttribute: (name) => (attributes.has(name) ? attributes.get(name) : null),
    setAttribute: (name, value) => attributes.set(name, String(value)),
    removeAttribute: (name) => attributes.delete(name),
    closest: (selector) => (selector === ".drawer" ? drawer : null),
  };
}
const drawer = (unitId) => ({ dataset: unitId == null ? {} : { unitId: String(unitId) } });
const root = (...els) => ({ querySelectorAll: () => els });

test("media key is element name and src", () => {
  assert.equal(mediaKey(element("video", { src: "/api/media/4/raw" })), "video /api/media/4/raw");
  assert.equal(mediaKey(element("audio", { src: "a.mp3" })), "audio a.mp3");
  assert.equal(mediaKey(element("video")), "");
});

test("players of the same node are kept in document order", () => {
  const d = drawer(7);
  const a = element("video", { src: "/v.mp4" }, d);
  const b = element("video", { src: "/v.mp4" }, d);
  const pool = collectLiveMedia([root(a, b)], 7);
  assert.equal(reuseMedia(pool, element("video", { src: "/v.mp4" })), a);
  assert.equal(reuseMedia(pool, element("video", { src: "/v.mp4" })), b);
  const third = element("video", { src: "/v.mp4" });
  assert.equal(reuseMedia(pool, third), third);
});

test("other nodes, previews and failed players are not reused", () => {
  const other = element("video", { src: "/v.mp4" }, drawer(8));
  const preview = element("video", { src: "/v.mp4" }, drawer(null));
  const failed = element("video", { src: "/v.mp4" }, drawer(7), { mediaFailed: "1" });
  const pool = collectLiveMedia([root(other, preview, failed)], 7);
  assert.equal(pool.size, 0);
  assert.equal(collectLiveMedia([root(other)], null).size, 0);
});

test("a changed src builds a new player", () => {
  const kept = element("video", { src: "/old.mp4" }, drawer(7));
  const pool = collectLiveMedia([root(kept)], 7);
  const fresh = element("video", { src: "/new.mp4" });
  assert.equal(reuseMedia(pool, fresh), fresh);
  assert.equal(reuseMedia(null, fresh), fresh);
});

test("a kept player takes the new label", () => {
  const kept = element("video", { src: "/v.mp4", title: "old" }, drawer(7));
  const pool = collectLiveMedia([root(kept)], 7);
  reuseMedia(pool, element("video", { src: "/v.mp4", title: "new" }));
  assert.equal(kept.getAttribute("title"), "new");
});

test("the inspector keeps players across its rebuild", () => {
  const src = readFileSync(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");
  const bodySrc = readFileSync(new URL("../../ark_studio/web/js/inspector-body.js", import.meta.url), "utf8");
  // Collected before the old panel is removed, used by body and thumbnails.
  assert.match(src, /const keptMedia = preview \? new Map\(\) : collectLiveMedia\(drawerRoots\(\), unit\.id\);\n\s+if \(!preview\) \{\n\s+for \(const item of drawerRoots\(\)\)/);
  assert.match(src, /preview \? \{ unitUid: String\(unit\.uid \|\| ""\) \} : \{ unitId: String\(unit\.id\), unitUid: String\(unit\.uid \|\| ""\) \}/);
  assert.match(src, /reuseMedia\(keptMedia, h\("video", \{ src: `\$\{mediaUrl\(item\)\}#t=0\.1`/);
  assert.match(bodySrc, /const media = fresh\.tagName === "IMG" \? fresh : reuseMedia\(keptMedia, fresh\);/);
  // The read view's body is only built in Read mode (no hidden second player in Edit).
  assert.match(src, /!hideBody && unit\.body && readOnly \? collapsibleReadBodySection\(unit, keptMedia\) : null/);
});
