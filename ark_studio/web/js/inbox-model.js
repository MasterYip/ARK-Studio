// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// The Inbox (pure helpers for inbox.js; tests in tests/js/inbox_model.test.mjs).
// Items come from GET /api/inbox: things pushed to ARK from outside (InfoHub,
// chat, scripts) that wait until the person files them into a project.

/** Status groups of the filter tabs (server ?status=). */
export const INBOX_GROUPS = ["open", "filed", "rejected"];

/** Known sources and how they are named. */
const SOURCE_NAMES = { infohub: "InfoHub", wechat: "WeChat", feishu: "Feishu", lark: "Lark", ark: "ARK", api: "API", email: "Email" }; // i18n-ignore: product names

export function sourceName(source) {
  const key = String(source || "").toLowerCase();
  return SOURCE_NAMES[key] || (key ? key : "API"); // i18n-ignore: product name
}

/** Item kind to the unit type it files as (server org.InboxKinds). */
export const KIND_TO_TYPE = {
  task: "task", idea: "idea", note: "note", question: "question", event: "milestone",
  decision: "decision", link: "resource", resource: "resource",
};

export const FILE_TYPES = ["task", "idea", "note", "question", "milestone", "decision", "resource"];

export function isOpen(item) {
  return item?.status === "pending" || item?.status === "proposed";
}

/** Items matching the filters, newest first. */
export function filterItems(items, { source = "", project = "", query = "" } = {}) {
  const q = String(query || "").trim().toLowerCase();
  return (items || []).filter((item) => {
    if (source && item.source !== source) return false;
    if (project) {
      const target = item.proposal?.project || item.project || item.filed_project || "";
      if (target !== project) return false;
    }
    if (q) {
      const text = `${item.title || ""}\n${item.body || ""}\n${item.channel || ""}\n${item.sender || ""}`.toLowerCase();
      if (!text.includes(q)) return false;
    }
    return true;
  }).sort((a, b) => String(b.received_at || "").localeCompare(String(a.received_at || "")));
}

/** Open items that can be accepted as proposed (a project is known). */
export function acceptable(items) {
  return (items || []).filter((item) => isOpen(item) && !item.proposal?.unrelated && (item.proposal?.project || item.project));
}

/** The values the accept form starts from: the proposal, else the item. */
export function draftFor(item) {
  const p = item?.proposal || {};
  return {
    project: p.project || item?.project || "",
    parent: p.parent || "",
    line: p.line || "",
    type: p.type || KIND_TO_TYPE[item?.kind] || "note",
    title: p.title || item?.title || "",
    agent: p.agent || "",
    session: p.session || "",
    provider: p.provider || "",
  };
}

/** The accept request body: only the fields that differ from the proposal,
 *  so an unchanged form files exactly what was proposed. */
export function acceptBody(item, draft) {
  const base = draftFor(item);
  const out = {};
  for (const key of Object.keys(base)) {
    const value = String(draft?.[key] ?? "").trim();
    if (value !== base[key]) out[key] = value;
  }
  if (!base.project && draft?.project) out.project = String(draft.project).trim();
  return out;
}

/** Confidence 0–1 as a whole percent (null when unknown). */
export function confidencePercent(value) {
  if (value === null || value === undefined || value === "") return null;
  const n = Number(value);
  if (!Number.isFinite(n)) return null;
  return Math.round(Math.max(0, Math.min(1, n)) * 100);
}

/** The auto-apply threshold slider: 40% to 100% in steps of 5. */
export const THRESHOLD = { min: 40, max: 100, step: 5, default: 80 };

/** A threshold (0–1 or a percent) as a slider percent. */
export function thresholdPercent(value) {
  let n = Number(value);
  if (!Number.isFinite(n) || n <= 0) return THRESHOLD.default;
  if (n <= 1) n *= 100;
  n = Math.round(n / THRESHOLD.step) * THRESHOLD.step;
  return Math.max(THRESHOLD.min, Math.min(THRESHOLD.max, n));
}

/** What happens to a proposal under the person's settings:
 *  "rule" a word match (never automatic), "manual" a kept or partial
 *  suggestion or one with a new line (never automatic), "off" auto-apply
 *  is off, "auto" at or above the threshold (filed and sent), "below" below it. */
export function autoOutcome(proposal, prefs) {
  if (!proposal) return "";
  if (proposal.by === "heuristic") return "rule";
  if (proposal.issue || proposal.new_line || proposal.session === "new" || proposal.unrelated) return "manual";
  if (!prefs?.auto_apply) return "off";
  const threshold = Number(prefs.threshold) || THRESHOLD.default / 100;
  return Number(proposal.confidence) >= threshold ? "auto" : "below";
}

/** The sessions of one project, running ones first, then by last activity. */
export function sessionsFor(sessions, project) {
  return (sessions || []).filter((s) => s && s.project === project)
    .sort((a, b) => (b.active ? 1 : 0) - (a.active ? 1 : 0)
      || String(b.last_activity_at || "").localeCompare(String(a.last_activity_at || "")));
}

/** The session a proposal names, with its live state from the list when
 *  it is still there: {id, title, platform, platform_label, status} or null. */
export function proposedSession(proposal, sessions) {
  const id = proposal?.session;
  if (!id || id === "new") return null;
  const live = (sessions || []).find((s) => s.id === id);
  return {
    id, title: live?.title || proposal.session_title || id, platform: live?.platform || proposal.session_platform || "",
    platform_label: live?.platform_label || proposal.session_platform_label || "", status: live?.status || proposal.session_status || "",
    gone: !live,
  };
}

/** Confidence as a level for the pill: high, medium or low. */
export function confidenceLevel(value) {
  const n = Number(value);
  if (!Number.isFinite(n)) return "low";
  if (n >= 0.8) return "high";
  if (n >= 0.5) return "medium";
  return "low";
}

/** The badge text of the top-bar Inbox button ("" hides it). */
export function badgeText(unseen) {
  const n = Number(unseen) || 0;
  if (n <= 0) return "";
  return n > 99 ? "99+" : String(n); // i18n-ignore: number
}

/**
 * The top-bar badge: coloured with the unread count while something is not
 * read yet, grey with the open count once every open item was read but some
 * are not filed or rejected, hidden when nothing is open.
 */
export function badgeState(unseen, open) {
  const u = Number(unseen) || 0;
  const o = Number(open) || 0;
  if (u > 0) return { state: "new", n: u, text: badgeText(u) };
  if (o > 0) return { state: "seen", n: o, text: badgeText(o) };
  return { state: "", n: 0, text: "" };
}

/**
 * Read state of one item: "new" (coloured dot), "seen" (grey dot: read but
 * still open), "" once it is filed or rejected.
 */
export function readState(item) {
  if (!isOpen(item)) return "";
  return item.seen ? "seen" : "new";
}

/** Item ids from a ?inbox=<id> link. */
export function linkedItem(search) {
  try {
    const id = new URLSearchParams(search || "").get("inbox") || "";
    return /^inb_[0-9a-f]{1,32}$/.test(id) ? id : "";
  } catch { return ""; }
}

/** Counts per source of the open items, for the source filter. */
export function sourceCounts(items) {
  const out = {};
  for (const item of items || []) out[item.source || "api"] = (out[item.source || "api"] || 0) + 1;
  return out;
}

/** Longest note sent with "Propose again" (server org.InboxMaxGuidance). */
export const AGAIN_NOTE_MAX = 2000;

/** Body of POST …/triage: the note when there is one, else nothing (as before). */
export function againBody(note) {
  const text = String(note || "").trim();
  return text ? { note: text.slice(0, AGAIN_NOTE_MAX) } : {};
}

/** Draft key of the "Propose again" note of an item (drafts.js). */
export function againDraftKey(item) {
  return `inbox-again:${item?.id || ""}`;
}

/** The latest notes of an item, oldest first (server keeps up to ten). */
export function recentGuidance(item, n = 3) {
  const list = Array.isArray(item?.guidance) ? item.guidance.filter((g) => g && String(g.note || "").trim()) : [];
  return list.slice(-n);
}

/** Ctrl+Enter or Cmd+Enter. */
export function isSubmitKey(event) {
  return event?.key === "Enter" && !!(event.ctrlKey || event.metaKey);
}

/** Codes of proposal.issue (server inboxIssue) that have a card text. */
const ISSUE_CODES = new Set(["no_model", "model_error", "no_answer", "rejected", "line_missing", "parent_missing"]);

/**
 * Why a suggestion is not (only) the Assistant's answer to the latest
 * request, as card text: {key, vars} for t(), plus kept when the previous
 * suggestion was kept; null when there is nothing to say.
 */
export function issueText(proposal) {
  const issue = proposal?.issue;
  if (!issue || !ISSUE_CODES.has(issue.code)) return null;
  return { key: `inbox.issue.${issue.code}`, vars: { detail: String(issue.detail || "") }, kept: !!issue.kept };
}

/** The i18n key of a word-match reason (server reason_code), or "". */
export function reasonKey(proposal) {
  const code = proposal?.reason_code;
  return ["words", "only", "note"].includes(code) ? `inbox.reason.${code}` : "";
}
