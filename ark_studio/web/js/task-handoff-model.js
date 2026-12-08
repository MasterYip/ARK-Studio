// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Run with agent" on a task: hand it to one of the person's open sessions
// or start a new one (pure helpers for views/tasks.js; tests in
// tests/js/task_handoff_model.test.mjs).  The sessions come from
// GET /api/task-handoff?unit= (server routes_taskhandoff.go), best first.

/** "SandBox · Claude Code · 运行中": title, provider and state. */
export function sessionLine(session, t) {
  const status = session?.status ? t(`tasks.status.${session.status}`) : "";
  return [session?.title || session?.id || "", session?.platform_label || session?.platform || "", status]
    .filter(Boolean).join(" · ");
}

/** Why a session is suggested first ("" when it is only the most recent). */
export function matchHint(session, t) {
  if (session?.match === "task") return t("tasks.handoff.match_task");
  if (session?.match === "line") return t("tasks.handoff.match_line");
  return "";
}

/** The menu: the sessions (the server's order), then the new-session choices.
 *  Each entry is {kind: "session"|"new"|"new_dialog", id?, label, hint?, suggested?}. */
export function handoffEntries(sessions, t) {
  const out = [];
  for (const s of sessions || []) {
    if (!s?.id) continue;
    out.push({ kind: "session", id: s.id, label: sessionLine(s, t), hint: matchHint(s, t), suggested: Boolean(s.suggested) });
  }
  out.push({ kind: "new", label: t("tasks.handoff.new") });
  out.push({ kind: "new_dialog", label: t("tasks.handoff.new_dialog") });
  return out;
}

/** Without open sessions there is nothing to choose: start as before. */
export function skipMenu(sessions) {
  return !(sessions || []).some((s) => s?.id);
}

/** The toast after a hand-off. */
export function handoffToast(handoff, t) {
  const title = handoff?.session_title || handoff?.session || "";
  return t(handoff?.status === "queued" ? "tasks.handoff.queued" : "tasks.handoff.done", { title });
}
