// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Run: NODE_OPTIONS=--experimental-vm-modules node --test tests/js/assistant_error_display.test.mjs
// Verifies T-0439: Assistant API errors stay visible in the chat window (both live
// and persisted across re-renders/reloads) and .chat-error respects [hidden].
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { test } from "node:test";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");

test("T-0439 assistant-store preserves meta.error on send and attach failures", () => {
  const src = fs.readFileSync(path.join(root, "ark_studio/web/js/assistant-store.js"), "utf8");
  assert.match(src, /err\.assistantMessage\s*=\s*event\.assistant/);
  assert.match(src, /meta:\s*state\.stopping\s*\?\s*\{\s*interrupted:\s*true\s*\}\s*:\s*\{\s*error:\s*errMsg\s*\}/);
  assert.match(src, /recordAttachError/);
  assert.match(src, /notify\(\{\s*type:\s*"live_error",\s*error:\s*errMsg,\s*message:\s*failed\s*\}\)/);
});

test("T-0439 assistant-response and app.css render alert icon, wrapping error text, and [hidden] hide rule", () => {
  const respSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/assistant-response.js"), "utf8");
  assert.match(respSrc, /failure\.replaceChildren\(icon\("alert",\s*"sm"\),\s*h\("span",\s*\{\s*class:\s*"chat-error-text"\s*\},\s*error\)\)/);

  const css = fs.readFileSync(path.join(root, "ark_studio/web/css/app.css"), "utf8");
  assert.match(css, /\.chat-error\[hidden\]\{display:none\}/);
  assert.match(css, /\.chat-error\{[^}]*white-space:pre-wrap;word-break:break-word/);
});
