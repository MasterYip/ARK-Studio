// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Regression tests for T-1060: stale plan-approval shadow records must never
// leak onto delivery-acceptance cards when delivery_acceptance is disabled.
import test from "node:test";
import assert from "node:assert/strict";

import {
  effectiveRecordReviewKind,
  isRecordKindAllowed,
  liveItemReviewStage,
} from "../../ark_studio/web/js/auto-approval-model.js";

test("T-1060: liveItemReviewStage normalizes decision, approval, acceptance, and history items", () => {
  assert.equal(liveItemReviewStage({ targetKind: "decision", uid: "D-1" }), "decision");
  assert.equal(liveItemReviewStage({ unitUid: "T-1", reviewKind: "approval" }), "approval");
  assert.equal(liveItemReviewStage({ unitUid: "T-1", reviewKind: "acceptance" }), "acceptance");
  assert.equal(liveItemReviewStage({ targetKind: "review_group", reviewGroupId: "RG-1" }), "acceptance");
  assert.equal(liveItemReviewStage({ unitUid: "T-1", kind: "delivery" }), "acceptance");
  assert.equal(liveItemReviewStage({ unitUid: "T-1" }), "");
});

test("T-1060: stage mismatch suppresses prior-stage shadow redlines while preserving allowed stage", () => {
  const recApprovalShadow = {
    id: "aa_1",
    target_ref: "T-1055",
    target_kind: "unit",
    unit_type: "task",
    review_kind: "approval",
    status: "shadow",
    decision: "escalate_human",
  };
  const cfg = { mode: "auto", allowed_kinds: { plan_approval: true, delivery_acceptance: false, decision_recommended: true } };
  assert.equal(effectiveRecordReviewKind(recApprovalShadow), "approval");
  assert.equal(isRecordKindAllowed(cfg, recApprovalShadow), true);
  // On acceptance card, stage mismatches so shadow must not surface.
  const accStage = liveItemReviewStage({ unitUid: "T-1055", reviewKind: "acceptance" });
  assert.equal(accStage, "acceptance");
  assert.notEqual(effectiveRecordReviewKind(recApprovalShadow), accStage);
  // On approval card, stage matches and kind is allowed.
  const appStage = liveItemReviewStage({ unitUid: "T-1055", reviewKind: "approval" });
  assert.equal(effectiveRecordReviewKind(recApprovalShadow), appStage);
});
