// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Node details: a video attachment shows its first frame, not a file icon.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

const src = readFileSync(new URL("../../ark_studio/web/js/inspector.js", import.meta.url), "utf8");

test("video media get a frame thumbnail", () => {
  assert.match(src, /const isVideo = !isImg && \(item\.kind === "video"/);
  assert.match(src, /h\("video", \{ src: `\$\{mediaUrl\(item\)\}#t=0\.1`, muted: true, playsinline: true, preload: "metadata" \}\)/);
});
