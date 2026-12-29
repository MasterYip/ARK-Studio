// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Compact session compliance status badges and per-session auto-correction
// toggle (T-1141). Reuses existing .sw-config-note / .pill styles so app.css
// stays unchanged, and calls projectRequest from api.js so api.js stays unchanged.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { projectRequest, tabProjectId } from "./api.js";

const VIOLATION_META = Object.freeze({
  unpushed_question: { key: "session.compliance.unpushed_question", tone: "warn" },
  unpushed_review: { key: "session.compliance.unpushed_review", tone: "warn" },
  announcement_only: { key: "session.compliance.announcement_only", tone: "warn" },
});

/** Pure list of compliance badge descriptors for a session's last turn_end. */
export function complianceBadgeDescriptors(session) {
  const te = session?.turn_end;
  if (!te || typeof te !== "object") return [];
  const badges = [];
  const vk = String(te.violation_kind || "").trim().toLowerCase();
  if (VIOLATION_META[vk]) {
    badges.push({ id: vk, key: VIOLATION_META[vk].key, tone: VIOLATION_META[vk].tone, icon: "alert" });
  }
  if (te.rule_warning === "edit_without_approval") {
    badges.push({ id: "edit_without_approval", key: "session.compliance.edit_without_approval", tone: "warn", icon: "shield" });
  }
  if (te.auto_correcting === true) {
    badges.push({ id: "auto_correcting", key: "session.compliance.auto_correcting", tone: "info", icon: "refresh" });
  }
  if (te.compliance_escalated === true) {
    badges.push({ id: "compliance_escalated", key: "session.compliance.escalated", tone: "bad", icon: "alert" });
  }
  return badges;
}

/**
 * Render compliance status pills/notes for a session row or detail panel.
 * Returns null when there are no active compliance flags.
 */
export function renderComplianceBadges(session, { compact = false } = {}) {
  const badges = complianceBadgeDescriptors(session);
  if (!badges.length) return null;
  if (compact) {
    const first = badges[0];
    const pillClass = first.tone === "bad" ? "pill bad" : first.tone === "warn" ? "pill warn" : "pill";
    const extra = badges.length > 1 ? ` +${badges.length - 1}` : "";
    const title = badges.map((b) => t(b.key)).join(" · ");
    return h("span", { class: pillClass, title, dataset: { complianceBadge: first.id } }, `${t(first.key)}${extra}`);
  }
  return h("div", { class: "stack", style: { gap: "4px" }, dataset: { complianceBadges: "" } },
    badges.map((b) => {
      const noteClass = b.tone === "bad" ? "sw-config-note error" : b.tone === "warn" ? "sw-config-note warn" : "sw-config-note";
      return h("div", { class: noteClass, dataset: { complianceBadge: b.id } },
        icon(b.icon, "sm"), h("span", null, t(b.key)));
    }));
}

function defaultPatchCompliance(id, projectId, body) {
  return projectRequest(projectId, `/api/agent-sessions/${encodeURIComponent(id)}`, { method: "PATCH", body });
}

/**
 * Render the session-level `compliance_auto_correct` checkbox toggle.
 * Defaults to checked unless `session.compliance_auto_correct === false`.
 */
export function renderComplianceToggle(session, { onChanged = null, patchFn = defaultPatchCompliance, toast = null } = {}) {
  if (!session?.id) return null;
  const enabled = session.compliance_auto_correct !== false;
  const checkbox = h("input", {
    type: "checkbox",
    checked: enabled,
    "data-compliance-auto-correct": session.id,
    onchange: async () => {
      const next = Boolean(checkbox.checked);
      const pid = String(session.project?.id || session.project_id || tabProjectId() || "").trim();
      checkbox.disabled = true;
      try {
        const res = await patchFn(session.id, pid, { compliance_auto_correct: next });
        const updated = res?.session || { ...session, compliance_auto_correct: next };
        onChanged?.(updated);
        toast?.(t("session.compliance.auto_correct_saved"), "ok");
      } catch (err) {
        checkbox.checked = !next;
        toast?.(err?.message || String(err), "err");
      } finally {
        checkbox.disabled = false;
      }
    },
  });
  return h("label", { class: "sw-config-note", style: { cursor: "pointer", alignItems: "flex-start" } },
    checkbox,
    h("span", null,
      h("b", null, t("session.compliance.auto_correct_label")),
      h("div", { style: { opacity: "0.78", marginTop: "2px" } }, t("session.compliance.auto_correct_hint"))));
}

/** Overview rail section bundling compliance badges and the auto-correct toggle. */
export function sessionComplianceSection(ctx, session, sideSection, onChanged = null) {
  if (!session?.id) return null;
  const badges = renderComplianceBadges(session, { compact: false });
  const toggle = renderComplianceToggle(session, { onChanged, toast: ctx?.toast });
  if (!badges && !toggle) return null;
  return sideSection(t("session.compliance.section_title"),
    h("div", { class: "stack", style: { gap: "6px" } }, badges, toggle));
}
