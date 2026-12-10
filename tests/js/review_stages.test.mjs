// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import {
  reviewKindOf, isApprovalReview, reviewAcceptStatus, reviewSendBackStatus,
  reviewChipKey, reviewAcceptLabelKey, reviewAcceptTitleKey, reviewAcceptNoteKey,
  reviewAcceptedToastKey, reviewGroupChipKey, reviewOutcomeLabelKey,
} from "../../ark_studio/web/js/review-model.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";

test("reviewKindOf defaults to acceptance and recognizes approval", () => {
  assert.equal(reviewKindOf(null), "acceptance");
  assert.equal(reviewKindOf({}), "acceptance");
  assert.equal(reviewKindOf({ review_kind: "" }), "acceptance");
  assert.equal(reviewKindOf({ review_kind: "acceptance" }), "acceptance");
  assert.equal(reviewKindOf({ review_kind: "approval" }), "approval");
  assert.equal(reviewKindOf({ review_kind: " APPROVAL " }), "approval");
  assert.equal(isApprovalReview({ review_kind: "approval" }), true);
  assert.equal(isApprovalReview({ review_kind: "acceptance" }), false);
  assert.equal(isApprovalReview({}), false);
});

test("approval stage transitions: approve -> active, send back -> open", () => {
  const item = { uid: "T-0228", status: "review", review_kind: "approval" };
  assert.equal(reviewAcceptStatus(item), "active");
  assert.equal(reviewSendBackStatus(item), "open");
  assert.equal(reviewChipKey(item), "needs.kind.approval");
  assert.equal(reviewAcceptLabelKey(item), "needs.approve");
  assert.equal(reviewAcceptTitleKey(item), "needs.approve_title");
  assert.equal(reviewAcceptNoteKey(item), "needs.approve_note");
  assert.equal(reviewAcceptedToastKey(item), "needs.approved");
  assert.equal(reviewGroupChipKey(item), "review_req.group_approval");
});

test("acceptance stage transitions (and omitted default): accept -> done, send back -> active", () => {
  for (const item of [{ uid: "T-0219", status: "review", review_kind: "acceptance" }, { uid: "T-0219", status: "review" }]) {
    assert.equal(reviewAcceptStatus(item), "done");
    assert.equal(reviewSendBackStatus(item), "active");
    assert.equal(reviewChipKey(item), "needs.kind.acceptance");
    assert.equal(reviewAcceptLabelKey(item), "needs.accept");
    assert.equal(reviewAcceptTitleKey(item), "needs.accept_title");
    assert.equal(reviewAcceptNoteKey(item), "needs.accept_note");
    assert.equal(reviewAcceptedToastKey(item), "needs.accepted");
    assert.equal(reviewGroupChipKey(item), "review_req.group_acceptance");
  }
});

test("dual-stage review i18n keys exist in both EN and ZH", () => {
  const keys = [
    "needs.kind.review", "needs.kind.approval", "needs.kind.acceptance",
    "needs.accept", "needs.approve", "needs.accept_title", "needs.approve_title",
    "needs.accept_note", "needs.approve_note", "needs.accepted", "needs.approved",
    "needs.value.accepted", "needs.value.approved", "needs.value.sent-back",
    "review_req.group_approval", "review_req.group_acceptance",
    "review_req.group_approve_hint", "review_req.group_accept_hint",
    "review_req.group_approve_send_back_hint", "review_req.group_send_back_hint",
    "review_req.group_approved", "review_req.group_closed",
  ];
  for (const key of keys) {
    assert.ok(typeof EN[key] === "string" && EN[key].length > 0, `EN missing ${key}`);
    assert.ok(typeof ZH[key] === "string" && ZH[key].length > 0, `ZH missing ${key}`);
  }
});

test("reviewOutcomeLabelKey distinguishes approved plan rounds from accepted delivery rounds", () => {
  assert.equal(reviewOutcomeLabelKey("accepted", { review_kind: "approval" }), "needs.value.approved");
  assert.equal(reviewOutcomeLabelKey("accepted", "approval"), "needs.value.approved");
  assert.equal(reviewOutcomeLabelKey("accepted", { status: "active" }), "needs.value.approved");
  assert.equal(reviewOutcomeLabelKey("sent-back", { review_kind: "approval" }), "needs.value.sent-back");
  assert.equal(reviewOutcomeLabelKey("accepted", { review_kind: "acceptance" }), "needs.value.accepted");
  assert.equal(reviewOutcomeLabelKey("accepted", { status: "done" }), "needs.value.accepted");
  assert.equal(reviewOutcomeLabelKey("sent-back", { review_kind: "acceptance" }), "needs.value.sent-back");
});
