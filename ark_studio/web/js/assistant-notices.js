// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The parts of a notice about something the person's own Assistant accepted or
// decided (T-0717): who it is from, and Undo.  The list rules are in
// assistant-notices-model.js.
import { h } from "./dom.js";
import { t } from "./i18n.js";
import { toast } from "./components.js";
import { listAutoApprovalRecords } from "./auto-approval-api.js";
import { openUndoAutoApprovalModal } from "./auto-approval-ui.js";

/** Who a notice is from: "Assistant" for the person's own, else `fallback`. */
export function noticeWho(reply, fallback) {
  return reply?.by_assistant ? t("needs.replies.assistant") : fallback;
}

/** "Undo" of what the Assistant did, or null for other notices. */
export function assistantUndoButton(ctx, reply, onUndone) {
  if (!reply?.by_assistant) return null;
  return h("button", { class: "link", type: "button", dataset: { replyAction: "undo" }, title: t("auto_approval.undo.title"),
    onclick: async (event) => {
      event.stopPropagation();
      const projectId = ctx.S.project?.id || "";
      try {
        const records = (await listAutoApprovalRecords({ limit: 80 }, projectId))?.records || [];
        const record = records.find((r) => r.status === "executed" && (r.target_ref === reply.uid || (r.member_uids || []).includes(reply.uid)));
        if (!record) { toast(t("needs.replies.undo_gone"), "err"); return; }
        openUndoAutoApprovalModal(record, { projectId, toast, onUndone });
      } catch (err) { toast(err.message, "err"); }
    } }, t("needs.replies.undo"));
}
