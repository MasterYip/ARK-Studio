// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// app.css uses no backdrop-filter blur: every layer that had one sat over a
// scrolling page or a graph canvas that redraws each frame, and the blur cost
// 3-4x the frame time without a GPU, most in WebKitGTK (the Linux desktop app).
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";

test("app.css has no backdrop-filter blur", () => {
  const css = readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");
  const found = [...css.matchAll(/backdrop-filter\s*:\s*([^;}]*)/g)].map((m) => m[1].trim()).filter((v) => v !== "none" && !v.startsWith("none"));
  assert.deepEqual(found, []);
});
