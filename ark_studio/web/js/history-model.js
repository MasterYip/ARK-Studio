// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for Review & Approval History (Simple Home History panel and
// Research › Review › History). Kept dependency-free to avoid JS import cycles.

const NEEDS_LIFECYCLE = ["review", "decision", "accepted", "sent-back", "decided", "dismissed"];
const GROUP_FOLD_WINDOW_MS = 5000;

export const HISTORY_KINDS = ["decision", "review", "assigned", "reply"]; // i18n-ignore: kind ids, labels come from t()

export function historyTimestampMs(v) {
  const s = String(v || "").trim();
  const ms = s ? Date.parse(s) : 0;
  return Number.isFinite(ms) ? ms : 0;
}

function needsOutcomeOf(tags = []) {
  const values = (Array.isArray(tags) ? tags : [])
    .map((tag) => (typeof tag === "string" ? tag : tag?.tag || tag?.name || ""))
    .filter((tag) => tag.startsWith("needs:"))
    .map((tag) => tag.slice(6));
  for (const value of ["review", "decision"]) if (values.includes(value)) return value;
  return [...values].sort((a, b) => NEEDS_LIFECYCLE.indexOf(b) - NEEDS_LIFECYCLE.indexOf(a))[0] || "";
}

export function historyFromUnit(unit = {}) {
  const value = needsOutcomeOf(unit.tags);
  return {
    kind: unit.type === "decision" ? "decision" : "review",
    key: `u:${unit.uid}`,
    uid: unit.uid,
    title: unit.title || "",
    type: unit.type || "",
    status: unit.status || "",
    review_kind: unit.review_kind || "",
    state: value,
    at: unit.outcome_at || unit.updated_at || "",
    who: unit.assignee_effective || unit.assignee || "",
    assignee_effective: unit.assignee_effective || unit.assignee || "",
    branches: (unit.tags || []).filter((tag) => typeof tag === "string" && tag.startsWith("branch:")).map((tag) => tag.slice(7)),
  };
}

export function historyFromNotice(item = {}) {
  const kind = item.kind === "assigned" ? "assigned" : "reply";
  const state = String(item.state || "").toLowerCase();
  const at = item.action_at || (kind === "reply" && (state === "read" || state === "cleared") ? (item.since || item.at || "") : (item.at || item.since || ""));
  const rawCid = item.comment_id ?? item.id;
  const commentId = kind === "reply" && rawCid != null && rawCid !== "" && Number(rawCid) > 0 ? Number(rawCid) : null;
  return {
    kind,
    sub: item.kind === "mention" ? "mention" : "",
    commentId,
    key: item.key || "",
    uid: item.uid || "",
    title: item.title || "",
    type: item.type || "",
    state: item.state || "",
    at,
    who: item.who || "",
    whoName: item.who_label || item.who_name || item.who || "",
    body: item.body || "",
    whoRow: item.who_label ? { session: item.session || "", agent_session: item.agent_session || "" } : null,
    assignee_effective: item.assignee_effective || item.assignee || "",
    branches: Array.isArray(item.lines) ? item.lines : [],
  };
}

export function historyFromReviewGroup(group = {}) {
  const rgId = String(group.review_group_id || group.id || group.uid || "").trim();
  const state = String(group.state || group.outcome || "accepted").trim().toLowerCase().replace("sent_back", "sent-back");
  const members = (Array.isArray(group.members) ? group.members : [])
    .filter((m) => m && String(m.uid || "").trim())
    .map((m) => ({
      uid: String(m.uid || "").trim(),
      title: String(m.title || "").trim(),
      type: String(m.type || "").trim(),
      status: String(m.status || "").trim(),
      outcome: String(m.outcome || "").trim().toLowerCase().replace("sent_back", "sent-back"),
      archived: Boolean(m.archived),
    }));
  return {
    kind: "review",
    sub: "review_group",
    key: String(group.key || (rgId ? `rg:${rgId}` : "")),
    uid: rgId,
    reviewGroupId: rgId,
    title: String(group.title || rgId),
    type: "review_group",
    status: state,
    review_kind: String(group.review_kind || "acceptance").trim(),
    state,
    outcome: state,
    round: Number(group.round) || 1,
    at: String(group.action_at || group.at || ""),
    who: String(group.who || ""),
    whoName: String(group.who_label || group.who_name || group.who || ""),
    decidedBy: String(group.decided_by || ""),
    decidedByName: String(group.decided_by_name || ""),
    whoRow: group.who_label ? { session: group.session || "", agent_session: group.agent_session || "" } : null,
    body: String(group.note || group.body || group.summary || ""),
    members,
    assignee_effective: "",
    branches: Array.isArray(group.lines) ? group.lines : [],
  };
}

/**
 * Merges handled units, handled notices (replies/mentions/assigned), and
 * decided review groups into one chronological list (newest first).
 *
 * Units whose latest review outcome happened as part of a review-group decision
 * (same member UID within GROUP_FOLD_WINDOW_MS) are folded into that review
 * group's aggregated card to avoid duplicate entries (D-0540 Option A), while
 * standalone later reviews and decisions remain separate cards.
 */
export function mergeHistory(units = [], notices = [], reviewGroups = []) {
  const groupEntries = (Array.isArray(reviewGroups) ? reviewGroups : []).map(historyFromReviewGroup);
  const coveredByUid = new Map();
  for (const g of groupEntries) {
    const gMs = historyTimestampMs(g.at);
    for (const m of g.members || []) {
      if (!m?.uid) continue;
      if (!coveredByUid.has(m.uid)) coveredByUid.set(m.uid, []);
      coveredByUid.get(m.uid).push({ group: g, member: m, ms: gMs });
    }
  }
  const unitEntries = [];
  for (const raw of Array.isArray(units) ? units : []) {
    const u = historyFromUnit(raw);
    const hits = u.kind === "review" && u.uid ? coveredByUid.get(u.uid) : null;
    if (hits && hits.length) {
      const uMs = historyTimestampMs(u.at);
      let folded = false;
      for (const hit of hits) {
        if (!hit.member.title && u.title) hit.member.title = u.title;
        if (!hit.member.type && u.type) hit.member.type = u.type;
        if (!hit.member.status && u.status) hit.member.status = u.status;
        if (uMs > 0 && hit.ms > 0 && Math.abs(uMs - hit.ms) <= GROUP_FOLD_WINDOW_MS) {
          folded = true;
        }
      }
      if (folded) continue;
    }
    unitEntries.push(u);
  }
  const noticeEntries = (Array.isArray(notices) ? notices : []).map(historyFromNotice);
  return [...unitEntries, ...groupEntries, ...noticeEntries]
    .sort((a, b) => (historyTimestampMs(b.at) - historyTimestampMs(a.at)) || String(b.at || "").localeCompare(String(a.at || "")));
}

/** Counts for the kind chips: `{ all, <kind>, mention, review_group }`. */
export function historyCounts(entries = []) {
  const out = { all: entries.length, mention: 0 };
  for (const k of HISTORY_KINDS) out[k] = 0;
  for (const e of entries) {
    out[e.kind] = (out[e.kind] || 0) + 1;
    if (e.sub === "mention") out.mention += 1;
  }
  return out;
}

export function normalizeHistoryKind(value) {
  return HISTORY_KINDS.includes(value) ? value : "all";
}
