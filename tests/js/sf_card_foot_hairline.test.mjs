// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression test for removing redundant button-bar top hairlines on Simple Home cards (T-1054).
import fs from "node:fs";
import test from "node:test";
import assert from "node:assert/strict";

const appCss = fs.readFileSync(new URL("../../ark_studio/web/css/app.css", import.meta.url), "utf8");

test("T-1054: .sf-card-foot and .sf-wf-actions omit border-top while expanded sticky footer keeps it", () => {
  const foot = appCss.match(/^\.sf-card-foot\{([^}]+)\}/m);
  assert.ok(foot, "missing .sf-card-foot rule");
  assert.match(foot[1], /border-top:\s*0\b/);

  const wf = appCss.match(/^\.sf-wf-actions\{([^}]+)\}/m);
  assert.ok(wf, "missing .sf-wf-actions rule");
  assert.match(wf[1], /border-top:\s*0\b/);

  const sticky = appCss.match(/^\.sf-card-foot\.is-sticky\{([^}]+)\}/m);
  assert.ok(sticky, "missing .sf-card-foot.is-sticky rule");
  assert.match(sticky[1], /border-top:\s*1px solid var\(--line\)/);
});
