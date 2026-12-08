// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Submitter session UI helpers for Simple Feed cards and the Inspector (T-0486).

import { api } from "./api.js";
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { actorLabel, openAgentSession, toast } from "./components.js";
import {
  extractSubmitterSessionId,
  extractSubmitterSessionProject,
  isArkSessionId,
  resolveUnitSubmitter,
} from "./submitter-model.js";

export { extractSubmitterSessionId, extractSubmitterSessionProject, resolveUnitSubmitter };

function openSessionDirect(ctx, sessionId, { sessionProjectId = "", unitUid = "" } = {}) {
  if (!ctx || !sessionId) return false;
  if (typeof ctx.openSessionInSidebar === "function") {
    const opened = ctx.openSessionInSidebar(sessionId, { projectId: sessionProjectId || "", unit: unitUid || "" });
    if (opened !== false) return true;
  }
  if (typeof ctx.openAgentSession === "function") {
    ctx.openAgentSession(sessionId);
    return true;
  }
  openAgentSession(ctx, sessionId);
  return true;
}

/**
 * Opens the submitter's ARK session in the right-hand Session sidebar (falling
 * back to the Sessions view on narrow screens). When a feed card does not carry
 * `sessionId` yet, lazily resolves it from `GET /api/units/{uid}` without
 * switching the user's active project.
 */
export async function openSubmitterSession(ctx, { sessionId = "", sessionProjectId = "", projectId = "", unitUid = "", isAgent = false } = {}) {
  if (!ctx) return false;
  const direct = isArkSessionId(sessionId) ? sessionId.trim() : "";
  if (direct) return openSessionDirect(ctx, direct, { sessionProjectId, unitUid });
  if (!isAgent || !unitUid) return false;
  try {
    const pid = String(projectId || "").trim();
    const curPid = String(ctx.S?.project?.id || "").trim();
    const opts = pid && pid !== curPid ? { headers: { "X-ARK-Project": pid } } : undefined;
    const res = await api(`/api/units/${encodeURIComponent(unitUid)}`, opts);
    const unit = res?.unit || res;
    const sub = resolveUnitSubmitter(unit, (a) => actorLabel(a));
    if (sub.sessionId) {
      return openSessionDirect(ctx, sub.sessionId, { sessionProjectId: sub.sessionProjectId, unitUid });
    }
    toast(t("simple_feed.submitter_no_session"), "info");
  } catch (err) {
    toast(err?.message || t("simple_feed.submitter_no_session"), "err");
  }
  return false;
}

/** Renders the Inspector `.read-facts` value for the unit's Submitter cell. */
export function renderInspectorSubmitter(ctx, unit) {
  const sub = resolveUnitSubmitter(unit, (a) => actorLabel(a));
  const label = sub.label || "—";
  if (!sub.sessionId) return label;
  return h("button", {
    class: "read-fact-link",
    type: "button",
    "data-inspector-submitter-session": sub.sessionId,
    title: t("simple_feed.open_submitter_session"),
    onclick: (e) => {
      e.stopPropagation();
      openSubmitterSession(ctx, {
        sessionId: sub.sessionId,
        sessionProjectId: sub.sessionProjectId,
        projectId: ctx?.S?.project?.id || "",
        unitUid: unit?.uid || "",
        isAgent: true,
      });
    },
  }, label);
}
