// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// "Run with agent" / Quick Dispatch: hand an idea, question, task or claim to
// one of the person's sessions or start a new one (pure helpers for
// views/tasks.js and quick-dispatch.js; tests in tests/js/task_handoff_model.test.mjs).
// The sessions come from GET /api/task-handoff (server routes_taskhandoff.go), best first.

export const DISPATCHABLE_TYPES = new Set(["idea", "question", "task", "claim"]);
const TERMINAL_DISPATCH_STATUSES = new Set(["done", "abandoned", "archived"]);
const PRIMARY_DISPATCH_STATUSES = new Set(["inbox", "open", "blocked"]);
const LIVE_AGENT_SESSION_STATUSES = new Set(["running", "starting", "waiting", "idle", "working"]);

/** True when a live agent session currently owns, checks out, or actively works on this unit. */
export function hasActiveAgentOwner(unit) {
  if (!unit || typeof unit !== "object") return false;
  const co = unit.checkout;
  if (co && typeof co === "object" && (co.session_id || co.session) && co.session_alive !== false) {
    return true;
  }
  if (unit.owner_session_alive === true) return true;
  const ownerSession = String(unit.owner_session || "").trim();
  const workedBy = Array.isArray(unit.worked_by) ? unit.worked_by : [];
  for (const w of workedBy) {
    if (!w || typeof w !== "object") continue;
    const st = String(w.status || "").trim().toLowerCase();
    if (!LIVE_AGENT_SESSION_STATUSES.has(st)) continue;
    const writes = Number(w.writes || 0);
    const present = String(w.present || "").trim().toLowerCase();
    const wSession = String(w.session || w.session_id || "").trim();
    // Skip passive readers (writes === 0 && present === "reading") unless they own the unit.
    if (writes > 0 || present === "working" || (ownerSession && wSession === ownerSession)) {
      return true;
    }
  }
  return false;
}

/**
 * Three-tier dispatch visibility (D-0786 / Option A):
 * - "hidden": non-dispatchable type, archived, or terminal status (done/abandoned/archived).
 * - "primary": inbox/open/blocked (or empty) with no live owning agent -> show top-bar primary entry.
 * - "reassign": active/review or live owning agent -> hide primary button; keep overflow "Reassign".
 */
export function dispatchVisibility(unit) {
  if (!unit || typeof unit !== "object") return "hidden";
  const type = String(unit.type || "").trim().toLowerCase();
  if (!DISPATCHABLE_TYPES.has(type)) return "hidden";
  if (unit.archived === true) return "hidden";
  const st = String(unit.status || "").trim().toLowerCase();
  if (TERMINAL_DISPATCH_STATUSES.has(st)) return "hidden";
  if (st === "active" || st === "review" || hasActiveAgentOwner(unit)) return "reassign";
  if (!st || PRIMARY_DISPATCH_STATUSES.has(st)) return "primary";
  return "reassign";
}

export function isPrimaryDispatchUnit(unit) {
  return dispatchVisibility(unit) === "primary";
}

export function isReassignDispatchUnit(unit) {
  return dispatchVisibility(unit) === "reassign";
}

export function isDispatchableUnit(unit) {
  return dispatchVisibility(unit) !== "hidden";
}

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
  if (session?.match === "query") return t("tasks.handoff.match_query");
  return "";
}

/** Whether a session is actively mid-turn (can queue vs interrupt now). */
export function isRunningSession(session) {
  if (session?.status === "running" || session?.status === "starting") return true;
  return Boolean(session?.active && !session?.status);
}

/** Whether a session process is live (running or waiting) vs resting/stopped (wakeable). */
export function isActiveSession(session) {
  return Boolean(session?.active || isRunningSession(session));
}

/** The menu: the sessions (the server's order), then the new-session choices.
 *  Each entry is {kind: "session"|"new"|"new_dialog", id?, label, hint?, suggested?, resumable?}. */
export function handoffEntries(sessions, t) {
  const out = [];
  for (const s of sessions || []) {
    if (!s?.id) continue;
    const hint = matchHint(s, t) || (s.resumable ? t("dispatch.resumable_hint") : "");
    out.push({
      kind: "session",
      id: s.id,
      label: sessionLine(s, t),
      hint,
      suggested: Boolean(s.suggested),
      resumable: Boolean(s.resumable),
    });
  }
  out.push({ kind: "new", label: t("tasks.handoff.new") });
  out.push({ kind: "new_dialog", label: t("tasks.handoff.new_dialog") });
  return out;
}

/** Pick default dispatch target: suggested session (or first valid), else new_dialog / new. */
export function pickDefaultDispatchTarget(sessions, { canQuickStart = false } = {}) {
  const valid = (sessions || []).filter((s) => s?.id);
  if (valid.length) {
    const chosen = valid.find((s) => s.suggested) || valid[0];
    return { kind: "session", id: chosen.id };
  }
  return { kind: canQuickStart ? "new" : "new_dialog" };
}

/** Structured options for the Quick Dispatch target selector. */
export function dispatchTargetOptions(sessions, t) {
  const out = [];
  for (const s of sessions || []) {
    if (!s?.id) continue;
    const active = isActiveSession(s);
    const running = isRunningSession(s);
    const resumable = Boolean(s.resumable || !active);
    const hint = matchHint(s, t) || (resumable ? t("dispatch.resumable_hint") : "");
    out.push({
      value: `session:${s.id}`,
      kind: "session",
      id: s.id,
      label: sessionLine(s, t),
      hint,
      suggested: Boolean(s.suggested),
      active,
      running,
      resumable,
      session: s,
    });
  }
  out.push({ value: "new", kind: "new", label: t("tasks.handoff.new") });
  out.push({ value: "new_dialog", kind: "new_dialog", label: t("tasks.handoff.new_dialog") });
  out.push({ value: "none", kind: "none", label: t("dispatch.save_only") });
  return out;
}

/** Delivery mode hint for the chosen session (queue vs now when active; wake when resting/stopped). */
export function dispatchModeHint(session, mode, t) {
  if (!session) return "";
  if (isRunningSession(session)) {
    return t(mode === "now" ? "dispatch.mode_hint_now" : "dispatch.mode_hint_queue");
  }
  return t("dispatch.mode_hint_wake");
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
