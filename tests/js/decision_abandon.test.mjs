// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for abandoning/dismissing obsolete decisions across Web and Android (T-1051 / D-0898).
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { resolve } from "node:path";

import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

const read = (rel) => readFileSync(resolve(process.cwd(), rel), "utf8");

test("T-1051: EN/ZH i18n keys exist for abandoning decisions", () => {
  for (const key of ["needs.abandon", "needs.abandon_title", "needs.abandon_reason", "needs.abandoned"]) {
    assert.ok(EN[key], `missing EN key ${key}`);
    assert.ok(ZH[key], `missing ZH key ${key}`);
  }
  assert.equal(ZH["needs.abandon"], "弃用");
});

test("T-1051: Web decision surfaces expose Dismiss/Abandon using sent_back + abandoned", () => {
  const needsUi = read("ark_studio/web/js/needs-ui.js");
  assert.ok(needsUi.includes('export const abandonDecisionUnit'));
  assert.ok(needsUi.includes('status: "abandoned"'));
  assert.ok(needsUi.includes('dataset: { needsAction: "abandon" }'));
  assert.ok(needsUi.includes('action: "abandon"'));

  const simpleHome = read("ark_studio/web/js/views/simple-home.js");
  assert.ok(simpleHome.includes('status: "abandoned"'));
  assert.ok(simpleHome.includes('abandonDecisionUnit(pCtx, raw)'));

  const boardUi = read("ark_studio/web/js/board-ui.js");
  assert.ok(boardUi.includes('await act.status(item.uid, "abandoned")'));
  assert.ok(boardUi.includes('data: "abandon"'));

  const comments = read("ark_studio/web/js/comments.js");
  assert.ok(comments.includes('unit.status === "abandoned"'));
  assert.ok(comments.includes('commentAction: "abandon"'));
  assert.ok(comments.includes('"sent_back", "abandoned", "needs.abandoned"'));
});

test("T-1051: Android decision surfaces wire SimpleDetailReviewActions abandon with sent_back + abandoned", () => {
  const helper = read("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/SimpleDetailReviewActions.java");
  assert.ok(helper.includes('"sent_back", "abandoned"'));
  assert.ok(helper.includes("R.string.needs_abandon"));
  assert.ok(read("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/SimpleFeedDetailActivity.java").includes("ACTION_ABANDON"));
  assert.ok(read("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/ZhihuReviewCardView.java").includes("SimpleDetailReviewActions.addCardDecisionFooter"));
  assert.ok(read("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/InlineReview.java").includes("R.string.needs_abandon"));
  assert.ok(read("ark_studio/android/app/src/main/java/com/masteryip/arkstudio/ReviewUi.java").includes("SimpleDetailReviewActions.reviewAbandonAction"));
});
