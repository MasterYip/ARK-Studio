// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home Feed / Needs-You UI helpers for Assistant Auto-Approval:
//   - Right-click context menu entry "减少类似推送（自动审批）" + pre-filled learning modal
//   - Shadow recommendation pill, pending cooldown live countdown + [立即叫停],
//     and executed auto-approval banner + [撤回并改判]
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openModal } from "./components.js";
import { projectApi, api } from "./api.js";
import {
  suggestAutoApprovalPreference,
  createAutoApprovalPreference,
  listAutoApprovalRecords,
  cancelAutoApprovalRecord,
  undoAutoApprovalRecord,
} from "./auto-approval-api.js";
import {
  classifyRecordBadge,
  effectiveRecordReviewKind,
  filterVisibleRecords,
  formatCooldownRemaining,
  formatMatchChips,
  indexRecordsByTarget,
  isRecordKindAllowed,
  liveItemReviewStage,
  buildFallbackSuggestion,
  matchChosenDecisionOption,
  resolveSuggestedAction,
} from "./auto-approval-model.js";

export const AUTO_APPROVAL_CHANGED = "ark:auto-approval-changed";

export function emitAutoApprovalChanged(projectId = "") {
  try {
    document.dispatchEvent(new CustomEvent(AUTO_APPROVAL_CHANGED, { detail: { project: projectId } }));
  } catch { /* non-browser test env */ }
}

/**
 * Returns the Home/Needs-You right-click menu item: "减少类似推送（自动审批）".
 */
export function reduceSimilarMenuItem(ctx, item, { onApproved = null, onPreferenceSaved = null } = {}) {
  if (!item) return null;
  const ref = item.unitUid || (item.targetKind === "review_group" ? item.reviewGroupId : "") || "";
  if (!ref || item.targetKind === "setup") return null;
  return {
    id: "auto-approve-reduce-similar",
    label: t("auto_approval.menu.reduce_similar"),
    icon: "sparkles",
    onClick: () => openReduceSimilarModal(ctx, item, { onApproved, onPreferenceSaved }),
  };
}

/**
 * Opens the compact preference-learning modal pre-filled via
 * POST /api/auto-approval/preferences/suggest.
 */
export async function openReduceSimilarModal(ctx, item, { onApproved = null, onPreferenceSaved = null } = {}) {
  const projectId = item.projectId || ctx?.S?.project?.id || "";
  const isGroup = item.targetKind === "review_group" && Boolean(item.reviewGroupId);
  const ref = isGroup ? item.reviewGroupId : (item.unitUid || item.uid || "");
  if (!ref) return;

  let suggestion = buildFallbackSuggestion(item);
  try {
    const req = isGroup ? { review_id: ref } : { uid: ref };
    const res = await suggestAutoApprovalPreference(req, projectId);
    if (res && res.rule_text) suggestion = res;
  } catch {
    // Keep deterministic client fallback if offline or suggest fails.
  }

  const ruleInput = h("textarea", {
    class: "input aa-rule-textarea",
    rows: 3,
    "data-aa-pref-input": "1",
    placeholder: t("auto_approval.modal.rule_placeholder"),
  }, suggestion.rule_text || "");
  ruleInput.value = suggestion.rule_text || "";

  const chips = formatMatchChips(suggestion.match);
  const redlineHits = Array.isArray(suggestion.redline_hits) ? suggestion.redline_hits.filter(Boolean) : [];
  const toast = (msg, tone) => ctx?.toast?.(msg, tone);

  const savePreference = async () => {
    const text = ruleInput.value.trim();
    if (!text) {
      toast(t("auto_approval.modal.rule_required"), "err");
      return false;
    }
    await createAutoApprovalPreference({
      polarity: "positive",
      rule_text: text,
      source_uid: suggestion.source_uid || ref,
      match: suggestion.match || {},
      enabled: true,
    }, projectId);
    emitAutoApprovalChanged(projectId);
    onPreferenceSaved?.();
    return true;
  };

  const approveCurrent = async () => {
    if (typeof onApproved === "function") {
      await onApproved(item);
      return;
    }
    const pApi = projectId && projectId !== ctx?.S?.project?.id ? projectApi(projectId) : api;
    if (isGroup) {
      await pApi.decideReviewGroup(ref, { action: "accept", note: t("auto_approval.modal.approved_with_pref_note") });
    } else if (item.kind === "decision") {
      await pApi.addComment(ref, { body: t("auto_approval.modal.approved_with_pref_note"), kind: "decided" });
      await pApi.updateUnit(ref, { status: "done" });
    } else {
      const nextStatus = item.reviewKind === "approval" ? "active" : "done";
      await pApi.addComment(ref, { body: t("auto_approval.modal.approved_with_pref_note"), kind: "accepted" });
      await pApi.updateUnit(ref, { status: nextStatus });
    }
  };

  const modalBody = h("div", { class: "aa-modal-body", "data-aa-reduce-modal": "1" },
    h("p", { class: "aa-modal-lead" }, t("auto_approval.modal.lead")),
    h("div", { class: "aa-modal-source" },
      h("code", { class: "sf-uid" }, ref),
      h("span", { class: "aa-modal-source-title" }, suggestion.title || item.title || ref)),
    chips.length ? h("div", { class: "aa-chip-row" },
      ...chips.map((c) => h("span", { class: "aa-scope-chip" }, c))) : null,
    redlineHits.length ? h("div", { class: "aa-redline-warn", "data-aa-redline-warn": "1" },
      icon("shield", "xs"),
      h("span", null, t("auto_approval.modal.redline_notice", { hits: redlineHits.join(", ") }))) : null,
    h("label", { class: "aa-field-label" },
      h("span", null, t("auto_approval.modal.rule_label")),
      ruleInput),
    h("p", { class: "aa-modal-footnote muted" }, t("auto_approval.modal.redline_footnote")));

  openModal({
    title: t("auto_approval.modal.title"),
    body: modalBody,
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("auto_approval.modal.remember_only"),
        ghost: true,
        close: true,
        onClick: async () => {
          try {
            if (!(await savePreference())) return false;
            toast(t("auto_approval.toast.pref_saved"), "ok");
          } catch (err) {
            toast(err?.message || t("auto_approval.toast.error"), "err");
            return false;
          }
        },
      },
      {
        label: t("auto_approval.modal.remember_and_approve"),
        primary: true,
        close: true,
        onClick: async () => {
          try {
            if (!(await savePreference())) return false;
            await approveCurrent();
            toast(t("auto_approval.toast.pref_saved_and_approved"), "ok");
          } catch (err) {
            toast(err?.message || t("auto_approval.toast.error"), "err");
            return false;
          }
        },
      },
    ],
  });
}

/**
 * Opens the one-click Undo & Learn modal for an executed auto-approval record.
 */
export function openUndoAutoApprovalModal(record, { projectId = "", toast = null, onUndone = null, onClose = null } = {}) {
  const reasonInput = h("input", {
    class: "input",
    type: "text",
    "data-aa-undo-reason": "1",
    placeholder: t("auto_approval.undo.reason_placeholder"),
  });
  const body = h("div", { class: "aa-modal-body" },
    h("p", { class: "aa-modal-lead" }, t("auto_approval.undo.lead", { ref: record.target_ref || "" })),
    h("label", { class: "aa-field-label" },
      h("span", null, t("auto_approval.undo.reason_label")),
      reasonInput));

  openModal({
    title: t("auto_approval.undo.title"),
    body,
    onClose,
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("auto_approval.undo.confirm"),
        primary: true,
        close: true,
        onClick: async () => {
          try {
            await undoAutoApprovalRecord(record.id, { reason: reasonInput.value.trim() }, projectId);
            emitAutoApprovalChanged(projectId);
            toast?.(t("auto_approval.toast.undone"), "ok");
            await onUndone?.();
          } catch (err) {
            toast?.(err?.message || t("auto_approval.toast.error"), "err");
          }
        },
      },
    ],
  });
}

/**
 * Renders an inline status pill or countdown banner for a Home Feed / Needs-You card.
 */
export function renderAutoApprovalCardStrip(record, { projectId = "", toast = null, onChanged = null } = {}) {
  const badge = classifyRecordBadge(record);
  if (!badge) return null;

  if (badge.kind === "pending_cooldown") {
    const labelEl = h("span", { class: "aa-strip-text", "data-aa-countdown": "1" },
      t("auto_approval.badge.cooldown_countdown", { time: badge.remainingLabel }));
    const stopBtn = h("button", {
      type: "button",
      class: "aa-inline-btn is-danger",
      "data-aa-cancel-id": record.id,
      onclick: async (e) => {
        e.stopPropagation();
        stopBtn.disabled = true;
        try {
          await cancelAutoApprovalRecord(record.id, projectId);
          emitAutoApprovalChanged(projectId);
          toast?.(t("auto_approval.toast.cancelled"), "ok");
          onChanged?.();
        } catch (err) {
          stopBtn.disabled = false;
          toast?.(err?.message || t("auto_approval.toast.error"), "err");
        }
      },
    }, icon("stop", "xs"), h("span", null, t("auto_approval.action.cancel_now")));

    const strip = h("div", {
      class: "aa-card-strip is-cooldown",
      "data-aa-strip": "pending_cooldown",
      "data-aa-record-id": record.id,
      title: badge.rationale || "",
      onclick: (e) => e.stopPropagation(),
    },
    h("span", { class: "aa-strip-icon", "aria-hidden": "true" }, "🤖"),
    labelEl,
    h("span", { class: "aa-strip-conf" }, t("auto_approval.badge.confidence_short", { n: badge.confidence })),
    stopBtn);

    const timer = setInterval(() => {
      if (!strip.isConnected) {
        clearInterval(timer);
        return;
      }
      const next = formatCooldownRemaining(record.execute_at);
      if (next.expired) {
        labelEl.textContent = t("auto_approval.badge.executing");
        clearInterval(timer);
        setTimeout(() => {
          emitAutoApprovalChanged(projectId);
          onChanged?.();
        }, 1200);
      } else {
        labelEl.textContent = t("auto_approval.badge.cooldown_countdown", { time: next.label });
      }
    }, 1000);

    return strip;
  }

  if (badge.kind === "shadow_recommend") {
    return h("div", {
      class: "aa-card-strip is-shadow",
      "data-aa-strip": "shadow",
      "data-aa-record-id": record.id,
      title: badge.rationale || "",
      onclick: (e) => e.stopPropagation(),
    },
    h("span", { class: "aa-strip-icon", "aria-hidden": "true" }, "🤖"),
    h("span", { class: "aa-strip-text" },
      t("auto_approval.badge.shadow_recommend", { n: badge.confidence })),
    badge.chosenOption
      ? h("span", { class: "aa-strip-opt" }, badge.chosenOption)
      : null);
  }

  if (badge.kind === "redline_blocked") {
    const hitLabels = badge.redlineHits.map((code) => t(`auto_approval.redlines.short.${code}`)).join(" · ");
    return h("div", {
      class: "aa-card-strip is-redline",
      "data-aa-strip": "redline_blocked",
      "data-aa-record-id": record.id,
      title: badge.rationale || hitLabels,
      onclick: (e) => e.stopPropagation(),
    },
    icon("shield", "xs"),
    h("span", { class: "aa-strip-text" },
      t("auto_approval.badge.redline_blocked", { hits: hitLabels || badge.redlineHits.join(", ") })));
  }

  if (badge.kind === "shadow_escalate") {
    return h("div", {
      class: "aa-card-strip is-escalate",
      "data-aa-strip": "shadow_escalate",
      "data-aa-record-id": record.id,
      title: badge.rationale || "",
      onclick: (e) => e.stopPropagation(),
    },
    h("span", { class: "aa-strip-icon", "aria-hidden": "true" }, "🤖"),
    h("span", { class: "aa-strip-text" },
      t("auto_approval.badge.shadow_escalate", { n: badge.confidence })));
  }

  if (badge.kind === "executed") {
    const undoBtn = h("button", {
      type: "button",
      class: "aa-inline-btn is-undo",
      "data-aa-undo-id": record.id,
      onclick: (e) => {
        e.stopPropagation();
        openUndoAutoApprovalModal(record, { projectId, toast, onUndone: onChanged });
      },
    }, icon("reply", "xs"), h("span", null, t("auto_approval.action.undo")));

    return h("div", {
      class: "aa-card-strip is-executed",
      "data-aa-strip": "executed",
      "data-aa-record-id": record.id,
      title: badge.rationale || "",
      onclick: (e) => e.stopPropagation(),
    },
    h("span", { class: "aa-strip-icon", "aria-hidden": "true" }, "🤖"),
    h("span", { class: "aa-strip-text" }, t("auto_approval.badge.executed")),
    undoBtn);
  }

  if (badge.kind === "undone") {
    return h("div", {
      class: "aa-card-strip is-undone",
      "data-aa-strip": "undone",
      "data-aa-record-id": record.id,
      title: badge.undoReason || "",
    },
    h("span", { class: "aa-strip-text" }, t("auto_approval.badge.undone")));
  }

  return null;
}

/**
 * Decorates a decision option button when the assistant pre-selected it in
 * Shadow or Cooldown mode (T-0658).
 */
export function decorateDecisionOptionButton(btn, optionText, allOptions, record) {
  if (!btn || !record) return btn;
  const matched = matchChosenDecisionOption(allOptions, record);
  if (!matched || matched !== optionText) return btn;
  const sug = resolveSuggestedAction(record);
  btn.classList.add("is-aa-recommended");
  if (sug?.isCooldown) btn.classList.add("is-aa-cooldown");
  btn.dataset.aaRecommended = "1";
  const tip = sug?.rationale || t("auto_approval.preselect.option_tip", { n: sug?.confidence || 0 });
  btn.title = btn.title ? `${btn.title} — ${tip}` : tip;
  btn.appendChild(h("span", { class: "aa-rec-pill", "data-aa-rec-pill": "1" },
    sug?.isCooldown ? t("auto_approval.preselect.option_cooldown") : t("auto_approval.preselect.option_badge")));
  return btn;
}

/**
 * Decorates a primary approval/decision action button ("accept" | "decide")
 * when the assistant recommends or is counting down to auto-act (T-0658).
 */
export function decorateAutoApprovalActionButton(btn, actionName, record) {
  if (!btn || !record) return btn;
  const sug = resolveSuggestedAction(record);
  if (!sug || sug.targetAction !== actionName) return btn;
  btn.classList.add("is-aa-suggested");
  if (sug.isCooldown) btn.classList.add("is-aa-cooldown");
  btn.dataset.aaSuggested = sug.kind;
  const tip = sug.rationale
    ? `${t("auto_approval.preselect.action_tip", { n: sug.confidence })}：${sug.rationale}`
    : t("auto_approval.preselect.action_tip", { n: sug.confidence });
  btn.title = tip;
  btn.appendChild(h("span", { class: "aa-act-pill", "data-aa-act-pill": "1" },
    sug.isCooldown ? t("auto_approval.preselect.action_cooldown") : t("auto_approval.preselect.action_badge")));
  return btn;
}

/** Shared cross-view tracker used by Full-Mode Lines View, Review View & dialogs. */
export const sharedAutoApprovalTracker = createAutoApprovalRecordTracker();

/** Compact helper for needs-ui.js rows/cards: looks up record, decorates primary button, returns strip. */
export function attachNeedsAutoApproval(ctx, target, primaryBtn, actionName, { toast = null, onChanged = null } = {}) {
  const pid = ctx?.S?.project?.id || "";
  const rec = sharedAutoApprovalTracker.getForItem({ ...target, projectId: pid }, pid);
  if (!rec) return null;
  if (primaryBtn && actionName) decorateAutoApprovalActionButton(primaryBtn, actionName, rec);
  return renderAutoApprovalCardStrip(rec, { projectId: pid, toast, onChanged });
}

/** Compact helper for needs-ui.js option lists (inline composer & decision modal). */
export function decorateNeedsOptionButtons(ctx, uid, buttons, options) {
  const pid = ctx?.S?.project?.id || "";
  const rec = sharedAutoApprovalTracker.getForItem({ uid, projectId: pid }, pid);
  if (!rec || !Array.isArray(buttons)) return;
  buttons.forEach((btn, idx) => decorateDecisionOptionButton(btn, options[idx], options, rec));
}

/**
 * Lightweight per-project record cache used by Home Feed to annotate cards
 * with Shadow recommendations, active cooldown countdowns, and executed undo bars.
 */
export function createAutoApprovalRecordTracker() {
  const byProject = new Map(); // projectId -> { byRef: Map, records: [] }
  let inFlight = null;

  return {
    getForItem(item, fallbackProjectId = "") {
      if (!item) return null;
      const pid = String(item.projectId || fallbackProjectId || "");
      const ref = String(item.unitUid || (item.targetKind === "review_group" ? item.reviewGroupId : "") || item.uid || "").trim();
      if (!ref) return null;
      const entry = byProject.get(pid);
      if (!entry) return null;
      const liveStage = liveItemReviewStage(item);
      if (!liveStage) return entry.byRef?.get(ref) || null;
      const candidates = (entry.records || []).filter((r) => {
        if (!r || String(r.target_ref || "").trim() !== ref) return false;
        if (r.status === "shadow") {
          if (effectiveRecordReviewKind(r) !== liveStage) return false;
          if (entry.config && !isRecordKindAllowed(entry.config, r)) return false;
        }
        return true;
      });
      if (!candidates.length) return null;
      return indexRecordsByTarget(candidates).get(ref) || null;
    },
    recentExecuted(projectId = "") {
      const entry = byProject.get(String(projectId || ""));
      return (entry?.records || []).filter((r) => r.status === "executed" || r.status === "pending_cooldown");
    },
    async refresh(projectIds = []) {
      const ids = [...new Set((projectIds || []).map((x) => String(x || "")).filter(Boolean))];
      if (!ids.length) return false;
      if (inFlight) return inFlight;
      inFlight = (async () => {
        let changed = false;
        await Promise.all(ids.map(async (pid) => {
          try {
            const res = await listAutoApprovalRecords({ limit: 80 }, pid);
            const rawRecs = Array.isArray(res?.records) ? res.records : [];
            const recs = filterVisibleRecords(rawRecs, res?.config || null, res?.project_policy || null);
            const prevJson = JSON.stringify(byProject.get(pid)?.records || []);
            const nextJson = JSON.stringify(recs);
            if (prevJson !== nextJson) {
              byProject.set(pid, {
                records: recs,
                byRef: indexRecordsByTarget(recs),
                config: res?.config || null,
                projectPolicy: res?.project_policy || null,
              });
              changed = true;
            }
          } catch {
            // Non-fatal: auto-approval records are optional overlay badges.
          }
        }));
        inFlight = null;
        return changed;
      })();
      return inFlight;
    },
  };
}
