// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { test } from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { decisionOptions, stripDecisionOptions } from "../../ark_studio/web/js/needs-model.js";

test("T-0431: decisionOptions parses English and Chinese Options headings without false positives", () => {
  const enBody = [
    "Please authorize OAuth device code DSAC-EHBE.",
    "",
    "## Options",
    "- 已完成浏览器 OAuth 授权，请立即验通 qz_server 与 campus-relay-sync",
    "- 设备码已过期或需重发，请重新生成新的 OAuth 设备码",
    "",
    "## Notes",
    "- Not an option",
  ].join("\n");
  assert.deepEqual(decisionOptions(enBody), [
    "已完成浏览器 OAuth 授权，请立即验通 qz_server 与 campus-relay-sync",
    "设备码已过期或需重发，请重新生成新的 OAuth 设备码",
  ]);

  const zhBody = [
    "背景说明",
    "",
    "## 可选方案",
    "1. 方案 A：彻底止损",
    "2. 方案 B：仅收敛指纹",
  ].join("\n");
  assert.deepEqual(decisionOptions(zhBody), [
    "方案 A：彻底止损",
    "方案 B：仅收敛指纹",
  ]);

  assert.deepEqual(decisionOptions("## Optional Notes\n- not an option"), []);
});

test("T-0431: stripDecisionOptions removes matched Options section while preserving surrounding body", () => {
  const body = [
    "Intro paragraph.",
    "",
    "## Options",
    "- Choice 1",
    "- Choice 2",
    "",
    "## Extra",
    "Keep this.",
  ].join("\n");
  assert.equal(stripDecisionOptions(body), "Intro paragraph.\n\n## Extra\nKeep this.");
  assert.equal(stripDecisionOptions("Plain text with no options"), "Plain text with no options");
});

test("T-0431: simple-home.js wires clickable Options buttons into composer.fillText and deduplicates expanded markdown", () => {
  const src = fs.readFileSync(path.resolve("ark_studio/web/js/views/simple-home.js"), "utf8");
  assert.match(src, /decisionOptions,\s*stripDecisionOptions/);
  assert.match(src, /composer\.fillText\(opt\)/);
  assert.match(src, /wfComposer\.fillText\(opt\)/);
  assert.match(src, /renderFullMarkdown\(unit,\s*\{\s*stripOptions:\s*Boolean\(optEl\)\s*\}\)/);
});
