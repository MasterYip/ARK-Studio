// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Finished sessions the person has not opened yet (server: GET/POST
// /api/agent-sessions/notices, session_notices.go): the bubbles on Execute
// and Runs, the unseen marks of the session list and what to notify.  Pure
// so tests/js/session_notices.test.mjs covers it; the runtime is
// session-notices.js.
//
// A notice is {id, title, outcome: "done" | "waiting" | "error", at, reason,
// questions, decisions}: the main conversation's turn ended cleanly (the
// agent waits for the person), ended cleanly but its last message asks the
// person something (questions: up to 5 lines, decisions: [{uid, title,
// open}] the decision units it names; server sessions/waiting.go), or
// failed.  Done and error notices stay until the person opens the session;
// a waiting one stays until they answer (a new turn) or mark it handled.

const OUTCOMES = new Set(["done", "waiting", "error"]);

/** The notices of a reply, cleaned: known outcomes and ids only. */
export function noticeItems(data) {
  const items = Array.isArray(data?.items) ? data.items : [];
  return items.filter((item) => item && typeof item.id === "string" && item.id && OUTCOMES.has(item.outcome))
    .map((item) => {
      const out = { id: item.id, title: String(item.title || ""), outcome: item.outcome, at: String(item.at || ""),
        reason: String(item.reason || "") };
      if (item.outcome === "waiting") {
        out.questions = (Array.isArray(item.questions) ? item.questions : []).map(String).filter(Boolean).slice(0, 5);
        out.decisions = (Array.isArray(item.decisions) ? item.decisions : [])
          .filter((d) => d && typeof d.uid === "string" && d.uid)
          .map((d) => ({ uid: d.uid, title: String(d.title || ""), open: d.open !== false }));
      }
      return out;
    });
}

/** The notification switches (done/error/waiting default on; done_unread & show_done_unread default off). */
export function noticePrefs(data) {
  const prefs = data?.prefs || {};
  return {
    done: prefs.done !== false,
    error: prefs.error !== false,
    waiting: prefs.waiting !== false,
    done_unread: prefs.done_unread === true,
    show_done_unread: prefs.show_done_unread === true,
  };
}

/**
 * The count bubble of Execute and Runs: hidden without notices, red while a
 * failed session waits, orange otherwise (a session waiting on the person
 * counts like a finished one; finished "done" sessions only count when
 * `prefs.done_unread` is on if `prefs` is provided).
 */
export function noticeBubble(items = [], prefs = null) {
  const visible = prefs && !prefs.done_unread ? items.filter((item) => item.outcome !== "done") : items;
  const errors = visible.filter((item) => item.outcome === "error").length;
  const waiting = visible.filter((item) => item.outcome === "waiting").length;
  const n = visible.length;
  return { n, errors, waiting, done: n - errors - waiting, state: !n ? "none" : errors ? "error" : "new",
    text: n > 99 ? "99+" : String(n) };
}

/** id -> outcome of the unseen sessions (the list's marks). */
export function unseenById(items = []) {
  return new Map(items.map((item) => [item.id, item.outcome]));
}

const noticeKey = (item) => `${item.id}@${item.at}`;

/**
 * The notices that were not there before (`known`: keys of the previous
 * reply, null on the first reply of a project, which only records them).
 */
export function freshNotices(known, items = []) {
  if (!known) return [];
  return items.filter((item) => !known.has(noticeKey(item)));
}

export function noticeKeys(items = []) {
  return new Set(items.map(noticeKey));
}

/**
 * Whether opening the session clears its notice: yes for done and error;
 * a waiting one stays until the person answers or marks it handled.
 */
export function clearsOnView(item) {
  return !!item && item.outcome !== "waiting";
}

/**
 * What to do with a fresh notice: "seen" when the person is looking at that
 * session (mark it, no notification; a waiting one is only not notified),
 * "" when their switch is off, else "toast" while the page has focus and
 * "system" when it does not.
 */
export function noticeAction(item, { prefs = { done: true, error: true, waiting: true, done_unread: false, show_done_unread: false }, viewing = "", visible = true, focused = true } = {}) {
  if (viewing && viewing === item.id && visible && focused) return clearsOnView(item) ? "seen" : "";
  const doneAllowed = Boolean(prefs.done) && (prefs.done_unread === undefined ? true : Boolean(prefs.done_unread)) && (prefs.show_done_unread === undefined ? true : Boolean(prefs.show_done_unread));
  const on = item.outcome === "error" ? prefs.error : item.outcome === "waiting" ? prefs.waiting !== false : doneAllowed;
  if (!on) return "";
  return visible && focused ? "toast" : "system";
}

/**
 * The notification text: {title, body, line} ("WM-HOI 已完成一轮，等待你回复",
 * "WM-HOI 等你回复：要发布 2.1.10 吗？", "WM-HOI 出错停止：API Error: 529");
 * line is the one-line toast.
 */
export function noticeText(item, t) {
  const name = item.title || item.id;
  if (item.outcome === "error") {
    const reason = item.reason || t("session.notice.error_unknown");
    return { title: t("session.notice.error_title", { name }), body: reason, line: t("session.notice.error", { name, reason }) };
  }
  if (item.outcome === "waiting") {
    const question = item.questions?.[0] || item.reason || "";
    return { title: t("session.notice.waiting_title", { name }), body: question, line: t("session.notice.waiting", { name, question }) };
  }
  const line = t("session.notice.done", { name });
  return { title: line, body: "", line };
}

/**
 * A waiting session as a Home "Needs you" item (kind "agent question"):
 * captures direct chat questions or unpushed approvals. Sessions whose
 * questions are already represented by open decision cards on Home are omitted
 * so Home never repeats the same todo twice (T-0477).
 */
export function agentQuestionEntries(items = []) {
  const out = [];
  for (const item of items) {
    if (item?.outcome !== "waiting") continue;
    const open = (item.decisions || []).filter((d) => d.open);
    if (open.length) continue;
    const questions = (item.questions?.length ? item.questions : [item.reason].filter(Boolean)).slice(0, 5);
    out.push({ id: item.id, title: item.title || item.id, at: item.at, questions, decisions: [] });
  }
  return out;
}
