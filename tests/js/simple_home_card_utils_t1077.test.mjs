// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";

import { simpleFeedOptions } from "../../ark_studio/web/js/simple-mode-ui.js";

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "../..");
const read = (rel) => fs.readFileSync(path.join(ROOT, rel), "utf8");

test("T-1077: Simple Mode never hides the comment button on 0-comment cards", () => {
  assert.equal(simpleFeedOptions(true).hideEmptyComments, false);
  assert.equal(simpleFeedOptions(false).hideEmptyComments, false);
  assert.equal(simpleFeedOptions(true).hideEmptyAttachments, true);
});

test("T-1077: simple-home keeps star/comment controls on review_group and Hot rows", () => {
  const src = read("ark_studio/web/js/views/simple-home.js");
  // buildCardUtils no longer short-circuits review_group items without unitUid
  assert.match(src, /resolveCardStarTarget\(item\)/);
  assert.match(src, /if \(!starTarget && !hasCommentTarget\) return \[\];/);
  // review_group star falls back to members[0].uid (never hits /units/RG-xxx)
  const commentsSrc = read("ark_studio/web/js/views/simple-home-comments.js");
  assert.match(commentsSrc, /item\?\.targetKind === "review_group"/);
  assert.match(commentsSrc, /!\/\^RG-\\d\+\$\/\.test\(mUid\)/);
  // openCommentsAttachmentsModal handles RG comment notice cards without unitUid
  assert.match(src, /const groupId = item\?\.reviewGroupId \|\| \(item\?\.targetKind === "review_group"/);
  // Hot row renders compact star button and 0-comment open-comments button
  assert.match(src, /hotStarBtn \? h\("div", \{ class: "sf-foot-utils is-compact" \}, hotStarBtn\) : null/);
  assert.match(src, /sf-meta-link-btn\$\{hotCommentCnt > 0 \? "" : " is-empty"\}/);

  assert.match(commentsSrc, /lbl = h\("span", \{ class: "sf-meta-link-lbl" \}\);/);
});

test("T-1086: Simple Mode always renders star and comment icons visibly on review_group cards", () => {
  const src = read("ark_studio/web/js/views/simple-home.js");
  const css = read("ark_studio/web/css/app.css");
  assert.doesNotMatch(src, /showGroupCommentIcon/);
  assert.match(src, /buildCardUtils\(item, \{ compact: false, onOpenModal: canOpenModal \? openModal : null \}\)/);
  assert.doesNotMatch(css, /\.sf-star-btn:not\(\.is-starred\)\{opacity:0/);
});
