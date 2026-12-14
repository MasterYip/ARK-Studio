// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";

import {
  THRESHOLD_PRESETS,
  COOLDOWN_OPTIONS,
  defaultAutoApprovalConfig,
  normalizeAutoApprovalConfig,
  matchingThresholdPreset,
  formatCooldownRemaining,
  classifyRecordBadge,
  indexRecordsByTarget,
  formatMatchChips,
  buildFallbackSuggestion,
} from "../../ark_studio/web/js/auto-approval-model.js";
import { ZH } from "../../ark_studio/web/js/i18n-zh.js";
import { EN } from "../../ark_studio/web/js/i18n-en.js";

test("auto-approval default config is opt-in safe with D-0423 Option A 60s cooldown", () => {
  const cfg = defaultAutoApprovalConfig();
  assert.equal(cfg.mode, "off");
  assert.equal(cfg.threshold, 75);
  assert.equal(cfg.cooldown_sec, 60);
  assert.equal(cfg.max_consecutive_auto, 10);
  assert.deepEqual(cfg.allowed_kinds, {
    plan_approval: true,
    decision_recommended: true,
    delivery_acceptance: false,
  });
  assert.deepEqual(THRESHOLD_PRESETS.map((p) => p.value), [90, 75, 60]);
  assert.deepEqual(COOLDOWN_OPTIONS, [0, 60, 300]);
  assert.equal(matchingThresholdPreset(90), "conservative");
  assert.equal(matchingThresholdPreset(75), "balanced");
  assert.equal(matchingThresholdPreset(60), "autonomous");
  assert.equal(matchingThresholdPreset(82), "");
});

test("normalizeAutoApprovalConfig clamps out-of-range values safely", () => {
  const cfg = normalizeAutoApprovalConfig({
    mode: "invalid",
    threshold: 140,
    cooldown_sec: -5,
    max_consecutive_auto: 0,
    allowed_kinds: { plan_approval: false, decision_recommended: true, delivery_acceptance: true },
  });
  assert.equal(cfg.mode, "off");
  assert.equal(cfg.threshold, 100);
  assert.equal(cfg.cooldown_sec, 60);
  assert.equal(cfg.max_consecutive_auto, 10);
  assert.deepEqual(cfg.allowed_kinds, {
    plan_approval: false,
    decision_recommended: true,
    delivery_acceptance: true,
  });
});

test("formatCooldownRemaining formats seconds and minutes cleanly", () => {
  const base = Date.parse("2026-12-13T10:00:00Z");
  assert.deepEqual(formatCooldownRemaining("2026-12-13T10:00:48Z", base), {
    seconds: 48, expired: false, label: "48s",
  });
  assert.deepEqual(formatCooldownRemaining("2026-12-13T10:02:15Z", base), {
    seconds: 135, expired: false, label: "2m 15s",
  });
  assert.deepEqual(formatCooldownRemaining("2026-12-13T09:59:50Z", base), {
    seconds: 0, expired: true, label: "0s",
  });
});

test("classifyRecordBadge handles shadow, cooldown, redline, executed, and undone states", () => {
  const now = Date.parse("2026-12-13T10:00:00Z");

  const shadow = classifyRecordBadge({
    id: "aa_1", status: "shadow", decision: "auto_act", confidence: 88,
    target_ref: "T-0010", rationale: "Low risk plan",
  }, now);
  assert.equal(shadow.kind, "shadow_recommend");
  assert.equal(shadow.confidence, 88);
  assert.equal(shadow.canCancel, false);
  assert.equal(shadow.canUndo, false);

  const cooldown = classifyRecordBadge({
    id: "aa_2", status: "pending_cooldown", decision: "auto_act", confidence: 84,
    target_ref: "T-0011", execute_at: "2026-12-13T10:00:45Z",
  }, now);
  assert.equal(cooldown.kind, "pending_cooldown");
  assert.equal(cooldown.remainingLabel, "45s");
  assert.equal(cooldown.canCancel, true);
  assert.equal(cooldown.canUndo, false);

  const redline = classifyRecordBadge({
    id: "aa_3", status: "shadow", decision: "escalate_human", confidence: 0,
    target_ref: "T-0012", redline_hits: ["p0_importance", "high_risk_domain"],
  }, now);
  assert.equal(redline.kind, "redline_blocked");
  assert.deepEqual(redline.redlineHits, ["p0_importance", "high_risk_domain"]);

  const executed = classifyRecordBadge({
    id: "aa_4", status: "executed", decision: "auto_act", confidence: 91, target_ref: "T-0013",
  }, now);
  assert.equal(executed.kind, "executed");
  assert.equal(executed.canUndo, true);
  assert.equal(executed.canCancel, false);

  const undone = classifyRecordBadge({
    id: "aa_5", status: "undone", target_ref: "T-0014", undo_reason: "manual check needed",
  }, now);
  assert.equal(undone.kind, "undone");
  assert.equal(undone.undoReason, "manual check needed");
});

test("indexRecordsByTarget prefers active pending_cooldown over older shadow record", () => {
  const byRef = indexRecordsByTarget([
    { id: "aa_old", target_ref: "T-0100", status: "shadow", updated_at: "2026-12-13T09:00:00Z" },
    { id: "aa_cd", target_ref: "T-0100", status: "pending_cooldown", updated_at: "2026-12-13T09:05:00Z" },
    { id: "aa_other", target_ref: "D-0200", status: "executed", updated_at: "2026-12-13T09:10:00Z" },
  ]);
  assert.equal(byRef.get("T-0100").id, "aa_cd");
  assert.equal(byRef.get("D-0200").id, "aa_other");
});

test("preference match chips and fallback suggestion format cleanly", () => {
  const chips = formatMatchChips({
    unit_type: "task",
    review_kind: "approval",
    branches: ["frontend", "branch:docs"],
    tags: ["topic:ui"],
  });
  assert.deepEqual(chips, ["kind:approval", "type:task", "branch:frontend", "branch:docs", "topic:ui"]);

  const fallback = buildFallbackSuggestion({
    unitUid: "T-0598",
    kind: "review",
    reviewKind: "approval",
    branches: ["frontend"],
    title: "UI cleanup",
  });
  assert.equal(fallback.source_uid, "T-0598");
  assert.equal(fallback.match.review_kind, "approval");
  assert.match(fallback.rule_text, /branch:frontend/);
});

test("i18n symmetry, sw.js shell registration, and Home card right-click wiring", () => {
  const zhKeys = Object.keys(ZH).filter((k) => k.startsWith("auto_approval.") || k === "settings.section.autoApproval");
  const enKeys = Object.keys(EN).filter((k) => k.startsWith("auto_approval.") || k === "settings.section.autoApproval");
  assert.ok(zhKeys.length >= 40, "expected rich auto_approval i18n keys");
  assert.deepEqual(zhKeys.sort(), enKeys.sort(), "ZH and EN auto_approval keys must be symmetric");

  const root = path.resolve(import.meta.dirname, "../..");
  const swSrc = fs.readFileSync(path.join(root, "ark_studio/web/sw.js"), "utf8");
  for (const asset of [
    "./css/auto-approval.css",
    "./js/auto-approval-model.js",
    "./js/auto-approval-api.js",
    "./js/auto-approval-ui.js",
    "./js/views/auto-approval-panel.js",
  ]) {
    assert.ok(swSrc.includes(asset), `sw.js SHELL_ASSETS must include ${asset}`);
  }

  const homeSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/views/simple-home.js"), "utf8");
  assert.match(homeSrc, /reduceSimilarMenuItem/, "simple-home.js must wire reduceSimilarMenuItem into card right-click menu");
  assert.match(homeSrc, /renderAutoApprovalCardStrip/, "simple-home.js must wire renderAutoApprovalCardStrip");

  for (const key of zhKeys) {
    assert.doesNotMatch(String(ZH[key] || ""), /\b[DTFN]-\d{4}\b/, `ZH ${key} must not leak internal unit IDs`);
    assert.doesNotMatch(String(EN[key] || ""), /\b[DTFN]-\d{4}\b/, `EN ${key} must not leak internal unit IDs`);
  }

  const panelSrc = fs.readFileSync(path.join(root, "ark_studio/web/js/views/auto-approval-panel.js"), "utf8");
  assert.doesNotMatch(panelSrc, /\bD-0423\b/, "auto-approval-panel.js must not leak D-0423");
  assert.match(panelSrc, /data-aa-details-btn/, "auto-approval-panel.js must expose View Details button");
  assert.match(panelSrc, /data-aa-details-modal/, "auto-approval-panel.js must render View Details modal");
  assert.match(panelSrc, /data-aa-config-card/, "auto-approval-panel.js must group active config in compact card");
});
