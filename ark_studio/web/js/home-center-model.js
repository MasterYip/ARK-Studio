// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure parts of Home as the message center (home-center.js): everything that
// waits for the person in the open project as one list of entries, by
// research line or by kind.  Dependency-free (tests/js/home_center_model.test.mjs).
//
// Sources (all already loaded by Home): Needs you (decisions and reviews,
// GET /api/project needs_you), units assigned to the person
// (GET /api/needs/assigned), unread replies to their comments
// (GET /api/needs/replies) and their agent sessions that wait
// (GET /api/me/board?project=, "session" group).

/**
 * The five kinds, in display order.  Mentions ("@you" in a comment) are
 * listed with the replies (sub "mention"): both are someone writing to you
 * in a comment, read and answered the same way.
 */
export const CENTER_KINDS = ["decision", "review", "assigned", "reply", "session"];
export const CENTER_MODES = ["line", "kind"]; // by research line (default) or by kind

const KIND_RANK = { decision: 0, review: 1, assigned: 2, reply: 3, session: 4 };

function time(value) {
  const t = Date.parse(value || "");
  return Number.isFinite(t) ? t : 0;
}

/** uid -> the unit's lines (its "branch:" tags), from the project's units. */
export function unitLinesIndex(units = []) {
  const out = new Map();
  for (const u of Array.isArray(units) ? units : []) {
    if (!u?.uid) continue;
    const lines = (u.tags || []).filter((t) => typeof t === "string" && t.startsWith("branch:") && t.length > 7).map((t) => t.slice(7));
    if (lines.length) out.set(u.uid, [...new Set(lines)]);
  }
  return out;
}

/** "decision" | "review" of a Needs you item (needs-model.js needsKind). */
function needsKind(item = {}) {
  if (item.kind === "decision" || item.kind === "review") return item.kind;
  return item.type === "decision" ? "decision" : "review";
}

/**
 * Every waiting thing as `{ key, kind, sub, uid, branches, at, new, data }`:
 * kind one of CENTER_KINDS; sub "mention" or "agent_reply" for a reply notice that is a
 * mention or an agent's reply to a message, the session state for a session.
 * `branches` are the lines the entry sits under: the item's own, else its
 * unit's (`linesOf`, unitLinesIndex), so replies and sessions join the line
 * of the node they are about.  `isNew(item)` says whether a Needs you item
 * is still unopened (the per-person seen store).
 */
export function centerEntries({ needs = [], assigned = [], replies = [], sessions = [], linesOf = new Map(), isNew = () => false } = {}) {
  const out = [];
  const lines = (own, uid) => {
    const list = (Array.isArray(own) ? own : []).filter((b) => typeof b === "string" && b);
    return list.length ? [...new Set(list)] : (linesOf.get(uid) || []).slice();
  };
  const listed = new Set();
  for (const item of Array.isArray(needs) ? needs : []) {
    if (!item?.uid) continue;
    listed.add(item.uid);
    out.push({ key: `n:${item.uid}`, kind: needsKind(item), sub: "", uid: item.uid, branches: lines(item.branches, item.uid),
      at: item.review_since || item.updated_at || "", new: Boolean(isNew(item)), data: item });
  }
  for (const batch of Array.isArray(assigned) ? assigned : []) {
    for (const unit of batch?.units || []) {
      if (!unit?.uid || listed.has(unit.uid)) continue; // already waiting for review or a decision
      listed.add(unit.uid);
      out.push({ key: `a:${unit.uid}`, kind: "assigned", sub: "", uid: unit.uid, branches: lines(unit.branches, unit.uid),
        at: unit.since || batch.at || "", new: Boolean(unit.new), data: { ...unit, by: batch.by, by_name: batch.by_name, by_label: batch.by_label || "",
          session: batch.session || "", agent_session: batch.agent_session || "", batch: batch.batch, entry: batch } });
    }
  }
  for (const reply of Array.isArray(replies) ? replies : []) {
    if (!reply?.key || !(reply.new || reply.kept)) continue; // read ones leave the list (kept: at the next page, assistant-notices.js)
    const sub = reply.kind === "mention" || reply.kind === "agent_reply"
      ? reply.kind
      : (reply.kind === "owner_notice" && ["accepted", "sent_back", "decided"].includes(reply.action)
        ? `owner_${reply.action}` : "");
    out.push({ key: reply.key, kind: "reply", sub, uid: reply.uid || "", branches: lines(null, reply.uid),
      at: reply.at || "", new: Boolean(reply.new), data: reply });
  }
  for (const s of Array.isArray(sessions) ? sessions : []) {
    if (!s?.id) continue;
    const st = String(s.state || s.status || "").toLowerCase();
    if (st === "done" || st === "completed") continue;
    const ref = s.task_ref || "";
    out.push({ key: s.key || `s:${s.id}`, kind: "session", sub: s.state || "", uid: ref, branches: lines(s.lines, ref),
      at: s.at || "", new: s.new !== false, data: s });
  }
  return out;
}

/** Kind order, then unseen first, then newest first, then key (stable). */
export function sortEntries(list = []) {
  return list.slice().sort((a, b) => (KIND_RANK[a.kind] - KIND_RANK[b.kind]) || (Number(b.new) - Number(a.new))
    || (time(b.at) - time(a.at)) || String(a.key).localeCompare(String(b.key)));
}

/** Only `kind` ("all" keeps every entry). */
export function filterEntries(list = [], kind = "all") {
  return CENTER_KINDS.includes(kind) ? list.filter((e) => e.kind === kind) : list;
}

/** `{ all, new, mention, <kind>, <kind>_new }` of a list. */
export function entryCounts(list = []) {
  const out = { all: list.length, new: 0, mention: 0 };
  for (const k of CENTER_KINDS) { out[k] = 0; out[`${k}_new`] = 0; }
  for (const e of list) {
    out[e.kind] += 1;
    if (e.sub === "mention") out.mention += 1;
    if (e.new) { out.new += 1; out[`${e.kind}_new`] += 1; }
  }
  return out;
}

/** `[{ kind, items }]` in CENTER_KINDS order, empty kinds left out. */
export function groupEntriesByKind(list = []) {
  return CENTER_KINDS.map((kind) => ({ kind, items: sortEntries(list.filter((e) => e.kind === kind)) })).filter((g) => g.items.length);
}

/** A stored kind filter or mode, or the default. */
export function normalizeKind(value) { return CENTER_KINDS.includes(value) ? value : "all"; }
export function normalizeMode(value) { return CENTER_MODES.includes(value) ? value : "line"; }

/** Index after moving `step` (j / k) from `at` among `n` cards, clamped; -1 starts at the top. */
export function stepIndex(at, step, n) {
  if (!n) return -1;
  if (at < 0) return step > 0 ? 0 : n - 1;
  return Math.max(0, Math.min(n - 1, at + step));
}

/**
 * Entries kept by Needs you's filter (type / 种类 / assignee / line; the
 * groups hold the hidden values).  Decisions and reviews are judged on all
 * groups (`needsValues(item, group)`, needs-model.js needsFacetValues);
 * the other kinds have only a type (when known) and lines, so the other
 * groups let them through.
 */
export function filterByNeedsFilter(list = [], filter = {}, needsValues = () => [""]) {
  const groups = Object.keys(filter || {}).filter((g) => Array.isArray(filter[g]) && filter[g].length);
  if (!groups.length) return list;
  const valuesOf = (e, group) => {
    if (e.kind === "decision" || e.kind === "review") return needsValues(e.data, group);
    if (group === "branch") return e.branches.length ? e.branches : [""];
    if (group === "type" && e.data?.type) return [String(e.data.type)];
    return null; // not applicable: kept
  };
  return list.filter((e) => groups.every((g) => {
    const values = valuesOf(e, g);
    return !values || values.some((v) => !filter[g].includes(v));
  }));
}
