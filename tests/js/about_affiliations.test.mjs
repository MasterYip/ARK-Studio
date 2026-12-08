// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › About: the current one-line description and the affiliation logos.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, existsSync } from "node:fs";

const web = (p) => new URL(`../../ark_studio/web/${p}`, import.meta.url);

test("about shows affiliations with local logos", () => {
  const src = readFileSync(web("js/views/settings.js"), "utf8");
  assert.match(src, /aboutAffiliations\(\)/);
  for (const logo of ["roboparty", "hit", "sii", "sftr"]) {
    assert.ok(existsSync(web(`brand/logos/${logo}.svg`)), logo);
    assert.match(readFileSync(web("sw.js"), "utf8"), new RegExp(`brand/logos/${logo}\.svg`));
  }
  assert.doesNotMatch(readFileSync(web("js/i18n-zh.js"), "utf8"), /本地优先的研究工作台/);
});
