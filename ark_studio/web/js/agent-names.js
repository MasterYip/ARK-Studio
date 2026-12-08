// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Agent names by session (pure, DOM-free; tests/js/agent_names.test.mjs).
// The server names an agent "Person/SessionShortName"
// (ark_studio/server/internal/server/agent_labels.go) and sends the session
// ids with it ("session" for an ARK session, "agent_session" for the
// agent's own one), because names can repeat.  These helpers show the id
// next to the name.

/** "s_8c1d2e3fa180a6" -> "s_…a180a6"; short ids as given. */
export function shortSessionId(id = "") {
  const text = String(id || "");
  if (text.length <= 10) return text;
  return `${text.startsWith("s_") ? "s_" : ""}…${text.slice(-6)}`;
}

/** The ARK session id of a row ("" when none). */
export function arkSessionOf(row = {}) {
  const id = row?.session ?? row?.session_id ?? "";
  return typeof id === "string" && /^s_[a-z0-9]{8,32}$/.test(id) ? id : "";
}

/** The session id to show for a row: the ARK one, else the agent's own. */
export function sessionIdOf(row = {}) {
  return arkSessionOf(row) || String(row?.agent_session || "");
}

/** Name plus the short session id: "ana/Android APK… · s_…a180a6". */
export function agentNameWithSession(label = "", row = {}) {
  const id = sessionIdOf(row);
  return id ? `${label} · ${shortSessionId(id)}` : String(label || "");
}

/** Tooltip: the name and the full session id. */
export function agentTitle(label = "", row = {}) {
  const id = sessionIdOf(row);
  return id ? `${label}\n${id}` : String(label || "");
}

/**
 * An actor's name: the server's label of an agent row ("actor_label",
 * "author_label", "by_label") when there is one, else the actor without
 * "agent:" ("agent:ana/claude" -> "ana/claude").
 */
export function agentDisplay(actor = "", label = "") {
  const text = String(actor || "");
  if (label && text.startsWith("agent:")) return String(label);
  return text.replace(/^agent:/, "");
}

/** The session ids of a row with a label (agentNameEl's row), or null. */
export function labelledRow(row = {}, labelKey = "author_label") {
  if (!row?.[labelKey]) return null;
  return { session: row.session || "", agent_session: row.agent_session || "" };
}
