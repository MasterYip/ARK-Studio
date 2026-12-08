// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for conversations with agents (agent-conversation.js, the
// Sessions sidebar; tests/js/agent_conversation_model.test.mjs).
//
// "Message agent" goes where the agent is: an agent session ARK runs opens
// in the Sessions sidebar (its composer steers or continues it); an agent
// that reads ARK through the agent API (a token, a host, "any of my agents")
// gets a conversation in the same sidebar, kept by the server as messages
// to one target (GET /api/agent-conversations, .../thread; sending is
// POST /api/agent-messages).  Design: docs/development/agent-messaging.md.

import { agentDisplay, labelledRow } from "./agent-names.js";

/** Session states that take a message as a steer or a continue (session-model.js activeStatuses). */
export const LIVE_SESSION = new Set(["starting", "running", "idle"]);
/** Switcher values of conversations start with this. */
export const EXTERNAL_PREFIX = "ext:";
/** How often an open conversation is read again (ms), with the session list tick. */
export const THREAD_POLL_MS = 2500;
/** How often the conversation list is read again while the view shows (ms). */
export const LIST_POLL_MS = 15000;
export const MAX_REFS = 10;
/** Fired after the view read a conversation (its reply notices are read on the server). */
export const CONVERSATION_READ = "ark:conversation-read";

const TARGET = /^(mine|token:.+|label:.+|actor:agent:.+|host:[A-Za-z0-9][A-Za-z0-9._:-]{0,99})$/;

/** A target the server accepts (routes_agentwatch.go validMessageTarget). */
export function validTarget(target) {
  return TARGET.test(String(target || "")) && String(target).length <= 120;
}

export function externalValue(target) {
  return `${EXTERNAL_PREFIX}${target}`;
}

/** "ext:<target>" -> "<target>" (else ""). */
export function externalTarget(value) {
  const text = String(value || "");
  return text.startsWith(EXTERNAL_PREFIX) ? text.slice(EXTERNAL_PREFIX.length) : "";
}

/** "agent:owner/coder" -> "owner/coder"; anything else as given. */
export function agentName(actor) {
  return String(actor || "").replace(/^agent:/, "");
}

/**
 * Kind and label of a conversation target: `{ kind, label, key }` where key
 * is the i18n key for the label template.  tokens: GET
 * /api/personal/agent-tokens rows; hosts: { deviceId: label }.
 */
export function targetLabel(target, { tokens = [], hosts = {} } = {}) {
  const value = String(target || "");
  if (value === "mine" || !value) return { kind: "mine", label: "", key: "conv.target.mine" };
  const [kind, ...rest] = value.split(":");
  const ref = rest.join(":");
  if (kind === "token") {
    const tok = (Array.isArray(tokens) ? tokens : []).find((x) => String(x?.id) === ref);
    return { kind, label: String(tok?.label || tok?.prefix || ref), key: "conv.target.token" };
  }
  if (kind === "label") return { kind: "token", label: ref, key: "conv.target.token" };
  if (kind === "actor") return { kind: "agent", label: agentName(ref), key: "conv.target.agent" };
  if (kind === "host") return { kind, label: String(hosts?.[ref] || ref), key: "conv.target.host" };
  return { kind: "other", label: value, key: "conv.target.agent" };
}

/**
 * The delivery state of one of the person's messages, for its tick marks:
 * "sent" (stored), "delivered" (an agent fetched it), "seen" (the agent
 * came back for more after that, or acknowledged it), "replied".
 */
export function messageState(message = {}) {
  if (message.status === "answered") return "replied";
  if (message.status === "read" || message.seen_at) return "seen";
  if (message.status === "delivered") return "delivered";
  return "sent";
}

/**
 * Who wrote an agent item: by is the server's "Person/SessionShortName"
 * (author_label) or the actor's name, byRow its session ids (null without
 * a label).
 */
function byOf(item) {
  return { by: agentDisplay(item.by, item.author_label), byRow: labelledRow(item) };
}

/**
 * Thread items (GET .../thread) as blocks for the view, oldest first:
 * `{ key, kind: "user" | "agent" | "comment" | "ask", at, text, by, byRow, unit, refs, state, message }`.
 * Items the view cannot show are left out.
 */
export function threadBlocks(items = []) {
  const out = [];
  for (const item of Array.isArray(items) ? items : []) {
    if (!item?.key) continue;
    if (item.kind === "message") {
      out.push({ key: item.key, kind: "user", at: item.at || item.created_at || "", text: String(item.body || ""),
        refs: refList(item), state: messageState(item), message: item.id, by: "", unit: null,
        deliveredTo: item.delivered_to || "" });
    } else if (item.kind === "reply") {
      out.push({ key: item.key, kind: "agent", at: item.at || "", text: String(item.body || ""), ...byOf(item),
        message: item.message_id, unit: null, refs: [] });
    } else if (item.kind === "comment") {
      out.push({ key: item.key, kind: "comment", at: item.at || "", text: String(item.body || ""), ...byOf(item),
        unit: item.unit || null, refs: [], comment: item.comment_id });
    } else if (item.kind === "ask") {
      out.push({ key: item.key, kind: "ask", at: item.at || "", text: String(item.unit?.title || ""), ...byOf(item),
        unit: item.unit || null, task: item.task || "", refs: [] });
    }
  }
  return out;
}

function refList(item) {
  const refs = Array.isArray(item.refs) ? item.refs.filter(Boolean).map(String) : [];
  const uid = item.unit?.uid;
  if (uid && !refs.includes(uid)) refs.unshift(uid);
  return refs;
}

/** A signature of a block (repaint when it changes). */
export function blockSignature(block) {
  return [block.key, block.kind, block.state || "", block.text.length, block.unit?.status || "", block.by || ""].join("|");
}

/**
 * Older pages go before the current one: `older` (a page read with
 * before=) joined to `items`, without repeats.
 */
export function prependPage(items = [], older = []) {
  const seen = new Set(items.map((x) => x?.key));
  return [...older.filter((x) => x?.key && !seen.has(x.key)), ...items];
}

/**
 * The conversation list of the switcher: the server's (latest first) with
 * `pending` (targets opened from a menu that have no message yet) first.
 */
export function conversationList(list = [], pending = []) {
  const out = Array.isArray(list) ? list.filter((x) => x?.target) : [];
  const known = new Set(out.map((x) => x.target));
  const extra = (Array.isArray(pending) ? pending : []).filter((t) => t && !known.has(t))
    .map((target) => ({ target, count: 0, last: null, unread: 0, pending: true }));
  return [...extra, ...out];
}

/** Device names the server sent with host conversations: { deviceId: name }. */
export function hostNames(list = []) {
  const out = {};
  for (const c of Array.isArray(list) ? list : []) {
    const target = String(c?.target || "");
    if (target.startsWith("host:") && c.host_name) out[target.slice(5)] = String(c.host_name);
  }
  return out;
}

/**
 * Presence of the agents a conversation reaches (GET /api/agent-conversations
 * "online", "last_seen"): `{ online, lastSeen }`, or null when the server
 * did not see any of them in the last days.
 */
export function conversationPresence(c = {}) {
  if (c?.online === true) return { online: true, lastSeen: String(c.last_seen || "") };
  if (c?.last_seen) return { online: false, lastSeen: String(c.last_seen) };
  return null;
}

/**
 * Whether a conversation waits on something: replies the person has not
 * read, or the person's last message has no reply yet.
 */
export function conversationActive(c = {}) {
  return Number(c.unread || 0) > 0 || (c.last?.from === "person" && c.last.status !== "answered");
}

/**
 * The conversations Execute › Runs lists under the session filters
 * (session-workspace.js): `filter` all | active | completed | subagents
 * (none: conversations have no sub-agents), `query` against the label, the
 * agents and the last entry.  `label(target)` is the shown name.
 */
export function filterConversations(list = [], { query = "", filter = "all", label = (x) => x } = {}) {
  if (filter === "subagents") return [];
  const needle = String(query || "").trim().toLowerCase();
  return (Array.isArray(list) ? list : []).filter((c) => {
    if (!c?.target) return false;
    if (filter === "active" && !conversationActive(c)) return false;
    if (filter === "completed" && conversationActive(c)) return false;
    if (!needle) return true;
    const text = [label(c.target), c.target, ...(c.agents || []).map(agentName), c.last?.body || ""].join(" ").toLowerCase();
    return text.includes(needle);
  });
}

/** Client-side check before sending; returns an i18n key or "". */
export function sendProblem(text, max = 4000) {
  const body = String(text || "").trim();
  if (!body) return "agent_msg.empty";
  if (body.length > max) return "agent_msg.too_long";
  return "";
}

/** The POST /api/agent-messages body for the composer. */
export function sendPayload(target, text, refs = []) {
  const list = [...new Set((Array.isArray(refs) ? refs : []).filter(Boolean).map(String))].slice(0, MAX_REFS);
  const body = { body: String(text || "").trim(), target: target || "mine" };
  if (list.length) {
    body.unit = list[0];
    body.refs = list;
  }
  return body;
}

function linkedTo(session, uid) {
  if (!uid) return false;
  return (Array.isArray(session?.linked_units) ? session.linked_units : [])
    .some((u) => (typeof u === "string" ? u : u?.uid) === uid) || session?.task_ref === uid;
}

/**
 * Where a "Message agent" entry goes:
 *   { to: "session", id, unit }       an agent session ARK runs (Sessions sidebar)
 *   { to: "conversation", target, unit, label }  an agent that reads ARK
 *   { to: "dialog", preset, unit }    the target is not one ARK can message
 * preset: a row target (agent-messages-model.js rowTarget) or null;
 * unitUid: the node of a node menu; sessions: the session list (for the
 * node menu: a live session working on the node takes the message).  Both
 * open in the Sessions sidebar, or on Execute › Runs (narrow windows, or
 * when the sidebar holds the Runs list).
 */
export function routeMessage({ preset = null, unitUid = "", sessions = [], projectId = "" } = {}) {
  const unit = String(unitUid || "");
  let out = null;
  if (preset?.kind === "session" && preset.value?.startsWith("session:")) {
    out = { to: "session", id: preset.value.slice(8), unit };
  } else if (preset && (preset.kind === "actor" || preset.kind === "host" || preset.kind === "token" || preset.kind === "mine")) {
    const target = preset.kind === "mine" ? "mine" : String(preset.value || "");
    out = { to: "conversation", target, unit, label: preset.label || "" };
  } else if (!preset) {
    const live = (Array.isArray(sessions) ? sessions : [])
      .filter((s) => s?.id && LIVE_SESSION.has(s.status) && (!projectId || !s.project?.id || s.project.id === projectId))
      .filter((s) => linkedTo(s, unit));
    out = live.length ? { to: "session", id: live[0].id, unit } : { to: "conversation", target: "mine", unit, label: "" };
  }
  if (!out) return { to: "dialog", preset, unit };
  if (out.to === "conversation" && !validTarget(out.target)) return { to: "dialog", preset, unit };
  return out;
}

/** Text for the unit references of a message (chips under a bubble). */
export function refLabel(uid, units = []) {
  const unit = (Array.isArray(units) ? units : []).find((u) => u?.uid === uid);
  return unit?.title ? `${uid} · ${unit.title}` : uid;
}
