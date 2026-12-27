// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure dependency-free model helpers for Assistant Auto-Approval (T-0598 / D-0423 Option A).

export const AUTO_APPROVAL_MODES = ["off", "shadow", "auto"];

export const AUTO_APPROVAL_SCOPE_MODES = ["assigned_or_owned", "assigned_only"];

export const THRESHOLD_PRESETS = [
  { id: "conservative", value: 90 },
  { id: "balanced", value: 75 },
  { id: "autonomous", value: 60 },
];

export const COOLDOWN_OPTIONS = [0, 60, 300];

export function defaultAutoApprovalConfig() {
  return {
    mode: "off",
    threshold: 75,
    allowed_kinds: {
      plan_approval: true,
      decision_recommended: true,
      delivery_acceptance: false,
    },
    cooldown_sec: 60,
    max_consecutive_auto: 10,
    consecutive_auto: 0,
    scope_mode: "assigned_or_owned",
  };
}

export function normalizeAutoApprovalConfig(raw = {}) {
  const def = defaultAutoApprovalConfig();
  const mode = AUTO_APPROVAL_MODES.includes(String(raw?.mode || "").toLowerCase())
    ? String(raw.mode).toLowerCase()
    : def.mode;
  const thresholdNum = Number(raw?.threshold);
  const threshold = Number.isFinite(thresholdNum)
    ? Math.max(0, Math.min(100, Math.round(thresholdNum)))
    : def.threshold;
  const cooldownNum = Number(raw?.cooldown_sec);
  const cooldown_sec = Number.isFinite(cooldownNum) && cooldownNum >= 0
    ? Math.min(3600, Math.round(cooldownNum))
    : def.cooldown_sec;
  const maxNum = Number(raw?.max_consecutive_auto);
  const max_consecutive_auto = Number.isFinite(maxNum) && maxNum >= 1
    ? Math.min(100, Math.round(maxNum))
    : def.max_consecutive_auto;
  const curNum = Number(raw?.consecutive_auto);
  const consecutive_auto = Number.isFinite(curNum) && curNum >= 0 ? Math.round(curNum) : 0;
  const rawScope = String(raw?.scope_mode || "").toLowerCase();
  const scope_mode = AUTO_APPROVAL_SCOPE_MODES.includes(rawScope) ? rawScope : def.scope_mode;
  const ak = raw?.allowed_kinds || {};
  return {
    mode,
    threshold,
    allowed_kinds: {
      plan_approval: ak.plan_approval !== undefined ? Boolean(ak.plan_approval) : def.allowed_kinds.plan_approval,
      decision_recommended: ak.decision_recommended !== undefined ? Boolean(ak.decision_recommended) : def.allowed_kinds.decision_recommended,
      delivery_acceptance: ak.delivery_acceptance !== undefined ? Boolean(ak.delivery_acceptance) : def.allowed_kinds.delivery_acceptance,
    },
    cooldown_sec,
    max_consecutive_auto,
    consecutive_auto,
    scope_mode,
  };
}

export function matchingThresholdPreset(threshold) {
  const n = Number(threshold);
  return THRESHOLD_PRESETS.find((p) => p.value === n)?.id || "";
}

/**
 * Computes remaining cooldown seconds from an ISO timestamp.
 * Returns `{ seconds, expired, label }`.
 */
export function formatCooldownRemaining(executeAtISO, nowMs = Date.now()) {
  if (!executeAtISO) return { seconds: 0, expired: true, label: "0s" };
  const target = Date.parse(executeAtISO);
  if (!Number.isFinite(target)) return { seconds: 0, expired: true, label: "0s" };
  const diffSec = Math.max(0, Math.ceil((target - nowMs) / 1000));
  if (diffSec <= 0) return { seconds: 0, expired: true, label: "0s" };
  if (diffSec >= 60) {
    const mins = Math.floor(diffSec / 60);
    const secs = diffSec % 60;
    return { seconds: diffSec, expired: false, label: secs ? `${mins}m ${secs}s` : `${mins}m` };
  }
  return { seconds: diffSec, expired: false, label: `${diffSec}s` };
}

/**
 * Maps an auto-approval record to a normalized UI badge descriptor.
 */
export function classifyRecordBadge(record, nowMs = Date.now()) {
  if (!record || typeof record !== "object") return null;
  const status = String(record.status || "");
  const redlineHits = Array.isArray(record.redline_hits) ? record.redline_hits.filter(Boolean) : [];
  const confidence = Number.isFinite(Number(record.confidence)) ? Math.round(Number(record.confidence)) : 0;

  if (status === "pending_cooldown") {
    const cd = formatCooldownRemaining(record.execute_at, nowMs);
    return {
      kind: "pending_cooldown",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      confidence,
      seconds: cd.seconds,
      remainingLabel: cd.label,
      expired: cd.expired,
      rationale: record.rationale || "",
      chosenOption: record.chosen_option || "",
      canCancel: true,
      canUndo: false,
    };
  }
  if (status === "executed") {
    return {
      kind: "executed",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      confidence,
      rationale: record.rationale || "",
      chosenOption: record.chosen_option || "",
      canCancel: false,
      canUndo: true,
    };
  }
  if (status === "shadow" && record.decision === "auto_act") {
    return {
      kind: "shadow_recommend",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      confidence,
      rationale: record.rationale || "",
      chosenOption: record.chosen_option || "",
      canCancel: false,
      canUndo: false,
    };
  }
  if (status === "shadow" && redlineHits.length > 0) {
    return {
      kind: "redline_blocked",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      confidence,
      redlineHits,
      rationale: record.rationale || "",
      canCancel: false,
      canUndo: false,
    };
  }
  if (status === "shadow" && record.decision === "escalate_human") {
    return {
      kind: "shadow_escalate",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      confidence,
      rationale: record.rationale || "",
      chosenOption: record.chosen_option || "",
      canCancel: false,
      canUndo: false,
    };
  }
  if (status === "undone") {
    return {
      kind: "undone",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      undoReason: record.undo_reason || "",
      canCancel: false,
      canUndo: false,
    };
  }
  if (status === "cancelled") {
    return {
      kind: "cancelled",
      recordId: record.id || "",
      targetRef: record.target_ref || "",
      canCancel: false,
      canUndo: false,
    };
  }
  return null;
}

const STATUS_PRIORITY = {
  pending_cooldown: 5,
  executed: 4,
  shadow: 3,
  undone: 2,
  cancelled: 1,
};

/**
 * Normalizes an auto-approval record into one of "decision", "approval", or
 * "acceptance" — matching Go `autoapprove.EffectiveReviewKind`.
 */
export function effectiveRecordReviewKind(record) {
  if (!record || typeof record !== "object") return "acceptance";
  const targetKind = String(record.target_kind || "").trim().toLowerCase();
  const unitType = String(record.unit_type || "").trim().toLowerCase();
  if (targetKind === "decision" || unitType === "decision") return "decision";
  const rk = String(record.review_kind || "").trim().toLowerCase();
  if (rk === "approval" || rk === "approve" || rk === "plan" || rk === "plan_approval") {
    return "approval";
  }
  return "acceptance";
}

/**
 * Infers the live review stage ("decision" | "approval" | "acceptance") of a
 * feed/needs item, or "" when the caller does not carry an active stage
 * (e.g. history audit views). Mirrors Go `liveReviewKindForUnit` (T-1060).
 */
export function liveItemReviewStage(item) {
  if (!item || typeof item !== "object") return "";
  const tKind = String(item.targetKind || item.target_kind || "").trim().toLowerCase();
  const uType = String(item.type || item.unitType || item.unit_type || "").trim().toLowerCase();
  const kind = String(item.kind || "").trim().toLowerCase();
  if (tKind === "decision" || uType === "decision" || kind === "decision") return "decision";
  const rk = String(item.reviewKind || item.review_kind || "").trim().toLowerCase();
  if (rk === "approval" || rk === "approve" || rk === "plan" || rk === "plan_approval" || kind === "approval" || kind === "plan_approval") {
    return "approval";
  }
  if (rk === "acceptance" || rk === "delivery" || rk === "accept" || kind === "acceptance" || kind === "delivery" || tKind === "review_group") {
    return "acceptance";
  }
  return "";
}

/**
 * Reports whether `config.allowed_kinds` permits evaluating/surfacing `record`
 * — matching Go `autoapprove.RecordKindAllowed`.
 */
export function isRecordKindAllowed(config, record) {
  const cfg = normalizeAutoApprovalConfig(config);
  const kind = effectiveRecordReviewKind(record);
  if (kind === "decision") return Boolean(cfg.allowed_kinds.decision_recommended);
  if (kind === "approval") return Boolean(cfg.allowed_kinds.plan_approval);
  return Boolean(cfg.allowed_kinds.delivery_acceptance);
}

/**
 * Filters out inactive or legacy disabled-kind `shadow` records according to
 * the effective personal `config` and `projectPolicy`, while always preserving
 * non-shadow records (`pending_cooldown`, `executed`, `undone`, `cancelled`)
 * so audit history and one-click Undo remain intact.
 */
export function filterVisibleRecords(records = [], config = null, projectPolicy = null) {
  const list = Array.isArray(records) ? records : [];
  const projDisabled = projectPolicy != null && projectPolicy.enabled === false;
  const hasCfg = config != null && typeof config === "object";
  const normCfg = hasCfg ? normalizeAutoApprovalConfig(config) : null;
  return list.filter((rec) => {
    if (!rec || typeof rec !== "object") return false;
    if (rec.status !== "shadow") return true;
    if (projDisabled) return false;
    if (normCfg && normCfg.mode === "off") return false;
    if (normCfg && !isRecordKindAllowed(normCfg, rec)) return false;
    const rationale = String(rec.rationale || "");
    if (rationale.includes("当前策略未开启") || rationale.toLowerCase().includes("not enabled in current policy")) {
      return false;
    }
    return true;
  });
}

/**
 * Indexes auto-approval records by `target_ref`, keeping the highest-priority
 * (or newest) record per target for card badges.
 */
export function indexRecordsByTarget(records = []) {
  const byRef = new Map();
  for (const rec of Array.isArray(records) ? records : []) {
    const ref = String(rec?.target_ref || "").trim();
    if (!ref) continue;
    const prev = byRef.get(ref);
    if (!prev) {
      byRef.set(ref, rec);
      continue;
    }
    const prevP = STATUS_PRIORITY[prev.status] || 0;
    const nextP = STATUS_PRIORITY[rec.status] || 0;
    const prevTime = Date.parse(prev.updated_at || prev.created_at || "") || 0;
    const nextTime = Date.parse(rec.updated_at || rec.created_at || "") || 0;
    if (nextP > prevP || (nextP === prevP && nextTime > prevTime)) {
      byRef.set(ref, rec);
    }
  }
  return byRef;
}

/**
 * Extracts compact human-readable scope chips from a preference `match` object.
 */
export function formatMatchChips(match = {}) {
  const chips = [];
  if (match?.review_kind) chips.push(`kind:${match.review_kind}`);
  if (match?.unit_type) chips.push(`type:${match.unit_type}`);
  for (const b of Array.isArray(match?.branches) ? match.branches : []) {
    if (b) chips.push(`branch:${String(b).replace(/^branch:/i, "")}`);
  }
  for (const tag of Array.isArray(match?.tags) ? match.tags : []) {
    if (tag) chips.push(String(tag));
  }
  return chips;
}

/**
 * Client-side fallback rule suggestion if server suggest is unavailable.
 */
export function buildFallbackSuggestion(item = {}) {
  const ref = String(item.unitUid || item.reviewGroupId || item.uid || "").trim();
  const branches = (Array.isArray(item.branches) ? item.branches : []).filter(Boolean);
  const reviewKind = item.kind === "decision"
    ? "decision"
    : (item.reviewKind === "approval" ? "approval" : "acceptance");
  const scope = branches.length ? `branch:${branches[0]}` : (item.title || ref || "similar items");
  return {
    rule_text: `Auto-approve low-risk ${reviewKind} items matching ${scope} (non-P0, no safety redlines)`,
    match: {
      unit_type: item.unitType || (item.kind === "decision" ? "decision" : ""),
      review_kind: reviewKind,
      branches,
      tags: [],
    },
    source_uid: ref,
    redline_hits: [],
  };
}

function normOptText(s) {
  return String(s || "")
    .replace(/[*_`~]/g, "")
    .replace(/\s+/g, " ")
    .trim()
    .toLowerCase();
}

/**
 * Matches a record's `chosen_option` against a list of rendered decision options.
 * Returns the exact option string from `options` if matched, else "".
 */
export function matchChosenDecisionOption(options = [], record = null) {
  if (!record || !Array.isArray(options) || !options.length) return "";
  const badge = classifyRecordBadge(record);
  if (!badge || (badge.kind !== "shadow_recommend" && badge.kind !== "pending_cooldown")) return "";
  const chosen = normOptText(record.chosen_option || badge.chosenOption || "");
  if (!chosen) return "";
  for (const opt of options) {
    if (normOptText(opt) === chosen) return opt;
  }
  for (const opt of options) {
    const n = normOptText(opt);
    if (n && (n.includes(chosen) || chosen.includes(n))) return opt;
  }
  const letter = chosen.match(/^(?:option\s+|方案\s*)?([a-h])(?:[.:：)\s]|$)/i)?.[1]?.toLowerCase();
  if (letter) {
    for (const opt of options) {
      const m = normOptText(opt).match(/^(?:option\s+|方案\s*)?([a-h])(?:[.:：)\s]|$)/i)?.[1]?.toLowerCase();
      if (m && m === letter) return opt;
    }
  }
  return "";
}

/**
 * Computes which action button ("accept" / "decide") should be highlighted as
 * the assistant's pre-selected suggestion for T-0658.
 */
export function resolveSuggestedAction(record = null) {
  const badge = classifyRecordBadge(record);
  if (!badge) return null;
  if (badge.kind !== "shadow_recommend" && badge.kind !== "pending_cooldown") return null;
  const action = String(record?.action || "").toLowerCase();
  const isDecision = record?.target_kind === "decision" || record?.review_kind === "decision" || action === "decide";
  return {
    kind: badge.kind,
    targetAction: isDecision ? "decide" : "accept",
    chosenOption: badge.chosenOption || "",
    confidence: badge.confidence || 0,
    rationale: badge.rationale || "",
    isCooldown: badge.kind === "pending_cooldown",
    remainingLabel: badge.remainingLabel || "",
  };
}
