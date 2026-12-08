// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Agents & AI: coding agents as an "add to enable" list.  Pure
// helpers so tests can check the mapping without a DOM.
//
// Project (settings.agents.providers): an agent is listed when the project
// has not switched it off (a missing entry means on, as on the server,
// routes_sessions.go).  Removing it stores {enabled: false}; a listed agent
// without credential names is stored as nothing (on by default).
//
// Personal (personal settings "agents"): an agent is listed when this person
// set something for it (a command, a credential, or switched it off).

export const AGENT_IDS = ["dsh", "claude", "codex", "opencode", "cursor", "gemini", "antigravity"];

export const AGENT_ENV_DEFAULT = {
  claude: "ANTHROPIC_API_KEY", codex: "OPENAI_API_KEY", dsh: "TENCENTHUB_API_KEY",
  gemini: "GEMINI_API_KEY", antigravity: "GEMINI_API_KEY", cursor: "CURSOR_API_KEY",
};

const entry = (providers, id) => (providers && typeof providers[id] === "object" && providers[id]) || {};

/** Agent ids the project uses (not switched off), in catalog order. */
export function projectListed(providers, ids = AGENT_IDS) {
  return ids.filter((id) => entry(providers, id).enabled !== false);
}

/** Split "A, B ,,C" into credential variable names. */
export function envNameList(text) {
  return String(text || "").split(",").map((name) => name.trim()).filter(Boolean);
}

/**
 * The project PATCH for `rows` ({id: "NAME, NAME"} for every listed agent):
 * listed with names -> {env_names, enabled: true}; listed without -> null
 * (default on); not listed -> {env_names: [], enabled: false}.
 */
export function projectPayload(rows, ids = AGENT_IDS) {
  const providers = {};
  for (const id of ids) {
    if (!Object.prototype.hasOwnProperty.call(rows, id)) {
      providers[id] = { env_names: [], enabled: false };
      continue;
    }
    const names = envNameList(rows[id]);
    providers[id] = names.length ? { env_names: names, enabled: true } : null;
  }
  return providers;
}

/** Agent ids this person set something for, in catalog order. */
export function personalListed(providers, ids = AGENT_IDS) {
  return ids.filter((id) => {
    const item = entry(providers, id);
    const command = Array.isArray(item.command) ? item.command.join(" ") : String(item.command || "");
    return Boolean(command.trim()) || Object.keys(item.env_hints || {}).length > 0
      || (item.env_names || []).length > 0 || item.enabled === false;
  });
}

/** The agents of the catalog not in `listed`, for the "Add" menu. */
export function addable(listed, ids = AGENT_IDS) {
  return ids.filter((id) => !listed.includes(id));
}
