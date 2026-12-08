// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// Pure (DOM-free) submitter / author session resolvers shared by feed parsers,
// Simple Feed cards, and the Inspector (T-0486, aligned with Android T-0386).

const RE_SESSION_ID = /^s_[0-9a-z]{8,}$/i;
const RE_HASH_SESSION = /#(s_[0-9a-z]{8,})\b/i;

function str(obj, key) {
  const v = obj?.[key];
  return typeof v === "string" ? v.trim() : "";
}

export function isArkSessionId(v) {
  return typeof v === "string" && RE_SESSION_ID.test(v.trim());
}

function hashSession(actor) {
  const m = String(actor || "").match(RE_HASH_SESSION);
  return m ? m[1] : "";
}

function pickWorkedBy(list, preferredSid = "") {
  if (!Array.isArray(list) || !list.length) return null;
  if (preferredSid) {
    const exact = list.find((w) => w && (str(w, "session") === preferredSid || str(w, "session_id") === preferredSid));
    if (exact) return exact;
  }
  const writer = list.find((w) => w && (Number(w.writes) > 0 || str(w, "last_action")) && (str(w, "session") || str(w, "session_id")));
  if (writer) return writer;
  return list.find((w) => w && (str(w, "session") || str(w, "session_id"))) || list[0];
}

function sessionFromActivityRow(row) {
  if (!row || typeof row !== "object") return "";
  const direct = str(row, "session") || str(row, "session_id");
  if (isArkSessionId(direct)) return direct;
  const detail = row.detail && typeof row.detail === "object" ? row.detail : null;
  if (detail) {
    const dSid = str(detail, "session") || str(detail, "session_id");
    if (isArkSessionId(dSid)) return dSid;
  }
  return hashSession(str(row, "actor"));
}

/**
 * Extracts the authoring/submitting ARK session ID (e.g. `s_2026...`) from a
 * parsed feed item, raw board/review-group payload, or unit detail JSON.
 */
export function extractSubmitterSessionId(item) {
  if (!item || typeof item !== "object") return "";
  const sub = item.submitter && typeof item.submitter === "object" ? item.submitter : null;
  if (sub) {
    const s = str(sub, "session") || str(sub, "session_id");
    if (isArkSessionId(s)) return s;
  }
  for (const k of ["authorSessionId", "owner_session", "session", "session_id", "run_id", "writer_session"]) {
    const v = str(item, k);
    if (isArkSessionId(v)) return v;
  }
  if (item.rawItem && typeof item.rawItem === "object") {
    const nested = extractSubmitterSessionId(item.rawItem);
    if (nested) return nested;
  }
  const bestW = pickWorkedBy(item.worked_by, "");
  if (bestW) {
    const s = str(bestW, "session") || str(bestW, "session_id");
    if (isArkSessionId(s)) return s;
  }
  if (Array.isArray(item.activity) && item.activity.length) {
    let fallback = "";
    for (const row of item.activity) {
      const s = sessionFromActivityRow(row);
      if (!s) continue;
      const act = str(row, "action").toLowerCase();
      if (act === "unit.needs" || act === "unit.update" || act === "unit.create" || act === "review.create") return s;
      if (!fallback) fallback = s;
    }
    if (fallback) return fallback;
  }
  if (Array.isArray(item.comments) && item.comments.length) {
    for (let i = item.comments.length - 1; i >= 0; i -= 1) {
      const c = item.comments[i];
      const s = str(c, "session") || str(c, "session_id");
      if (isArkSessionId(s)) return s;
    }
  }
  for (const k of ["actor", "by", "author", "writer"]) {
    const hSid = hashSession(str(item, k));
    if (hSid) return hSid;
  }
  if (Array.isArray(item.members) && item.members.length) {
    for (const m of item.members) {
      const s = extractSubmitterSessionId(m);
      if (s) return s;
    }
  }
  return "";
}

/** Extracts the submitter session's home project ID when explicitly provided. */
export function extractSubmitterSessionProject(item) {
  if (!item || typeof item !== "object") return "";
  return str(item.submitter, "session_project")
    || str(item, "authorSessionProjectId")
    || str(item, "session_project")
    || str(item.rawItem?.submitter, "session_project")
    || str(item.rawItem, "session_project")
    || "";
}

function defaultFormatActor(actor) {
  const s = String(actor || "").trim();
  if (!s) return "";
  if (s.startsWith("agent:")) return s.slice(6);
  if (s.startsWith("human:")) return s.slice(6);
  return s;
}

/**
 * Resolves the display label and clickable ARK session for a unit detail object
 * (Inspector `.read-facts` "Submitter" cell).
 */
export function resolveUnitSubmitter(unit, formatActor = defaultFormatActor) {
  if (!unit || typeof unit !== "object") {
    return { label: "", actor: "", sessionId: "", sessionProjectId: "", isAgent: false };
  }
  const sub = unit.submitter && typeof unit.submitter === "object" ? unit.submitter : null;
  if (sub && (str(sub, "label") || str(sub, "actor") || str(sub, "session"))) {
    const actor = str(sub, "actor");
    const rawLabel = str(sub, "label");
    const label = rawLabel && rawLabel !== "human:ui" ? rawLabel : formatActor(actor || rawLabel);
    const sid = str(sub, "session") || str(sub, "session_id");
    return {
      label,
      actor,
      sessionId: isArkSessionId(sid) ? sid : "",
      sessionProjectId: str(sub, "session_project"),
      isAgent: Boolean(sub.is_agent) || actor.startsWith("agent:") || isArkSessionId(sid),
    };
  }
  const bestW = pickWorkedBy(unit.worked_by, str(unit, "owner_session"));
  if (bestW) {
    const actor = str(bestW, "actor");
    const sid = str(bestW, "session") || str(bestW, "session_id");
    return {
      label: str(bestW, "label") || formatActor(actor),
      actor,
      sessionId: isArkSessionId(sid) ? sid : "",
      sessionProjectId: "",
      isAgent: true,
    };
  }
  if (Array.isArray(unit.activity) && unit.activity.length) {
    let primary = null;
    let secondary = null;
    let human = null;
    for (const row of unit.activity) {
      if (!row || typeof row !== "object") continue;
      const actor = str(row, "actor");
      const act = str(row, "action").toLowerCase();
      const rowLabel = str(row, "actor_label");
      const sid = sessionFromActivityRow(row);
      const isAg = actor.startsWith("agent:") || Boolean(sid) || rowLabel.includes("/");
      if (isAg) {
        const cand = { label: rowLabel || formatActor(actor), actor, sessionId: sid, sessionProjectId: "", isAgent: true };
        if (act === "unit.needs" || act === "review.create") { primary = cand; break; }
        if (!primary && (act === "unit.update" || act === "unit.create")) primary = cand;
        if (!secondary) secondary = cand;
      } else if (actor && !actor.toLowerCase().startsWith("system")) {
        const cand = { label: formatActor(actor), actor, sessionId: "", sessionProjectId: "", isAgent: false };
        if (act === "unit.create") human = cand;
        else if (!human) human = cand;
      }
    }
    if (primary) return primary;
    if (secondary) return secondary;
    if (human) return human;
  }
  const createdBy = str(unit, "created_by") || str(unit, "author") || str(unit, "by");
  const sid = extractSubmitterSessionId(unit);
  return {
    label: createdBy ? formatActor(createdBy) : "",
    actor: createdBy,
    sessionId: sid,
    sessionProjectId: "",
    isAgent: createdBy.startsWith("agent:") || Boolean(sid),
  };
}
