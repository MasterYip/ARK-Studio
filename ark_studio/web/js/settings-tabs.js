// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { canCap, isProjectAdmin } from "./capabilities.js";
// Settings navigation model: the four scopes (where a setting applies and who
// may change it), the categories of each and their sections, which settings
// have a "Just me" layer, and how ids used before (deep links
// ?settings=<id> or #/settings/<id>, localStorage ark.settingsTab /
// ark.settingsScope) resolve to a category, section and view.  Pure data so
// tests can check it without a DOM.
//
//   personal — your account on this server (every device you sign in on);
//   project  — the open project, shared with everyone who has access;
//   admin    — the organization and the machine ARK runs on (org admins,
//              everyone in local mode);
//   device   — this browser, or the desktop app on this computer.
// Two entries are not scopes: "common" (the few things people look for
// first, the landing page) above the four, and About ARK Studio below them.
export const SETTINGS_SCOPES = ["personal", "project", "admin", "device"];

// Each setting is defined once.  Settings cascade server -> project ->
// person; only the few that really need more than one layer have one.  A
// category with `mine` sections has two views: "project" (the project's
// value, shared) and "mine" (your own value on top of it, for every project
// on this server).  Graph display settings
// live under Appearance by graph type (T-0036).  
export const SETTINGS_TABS = [
  { id: "common", scope: "home", sections: ["common"] },
  // Personal
  { id: "profile", scope: "personal", sections: ["profile", "account", "environment"] },
  { id: "personalAgents", scope: "personal", sections: ["personalAgents", "sessionDefaults", "assistant", "assistantTaskBudget", "autoApproval", "personalAgentRules"] },
  // Appearance and graphs are yours (N-0004 second round): a project's old
  // palette and graph values only fill in what you have not set.
  { id: "display", scope: "personal", sections: ["display", "homeLayout", "uiTheme", "homeFilter"] },
  { id: "graphs", scope: "personal", sections: ["graph"] },
  { id: "notifications", scope: "personal", sections: ["notifications", "othersReviews"] },
  { id: "input", scope: "personal", sections: ["shortcuts", "guidance", "experimental"] },
  { id: "projects", scope: "personal", sections: ["myProjects"] },
  { id: "tokens", scope: "personal", sections: ["agentAccess"] },
  { id: "mobile", scope: "personal", sections: ["mobile"] },
  { id: "plugins", scope: "personal", sections: ["plugins"] },
  // Project
  { id: "projectInfo", scope: "project", sections: ["projectInfo", "archiveProject", "deleteProject"] },
  { id: "lines", scope: "project", sections: ["lines", "markers"] },
  { id: "schedules", scope: "project", sections: ["schedules"] },
  { id: "budgets", scope: "project", sections: ["budgets"] },
  { id: "webhooks", scope: "project", sections: ["webhooks"] },
  { id: "sharing", scope: "project", sections: ["publicShares", "templates"] },
  { id: "agents", scope: "project", sections: ["projectAgents", "projectModelAccounts", "projectAssistant", "projectAutoApprovalPolicy", "agentRules", "skills", "worktrees"] },
  { id: "data", scope: "project", sections: ["data", "sessionUploads", "blackbox"] },
  { id: "trash", scope: "project", sections: ["trash"] },
  { id: "members", scope: "project", sections: ["members"] },
  { id: "resources", scope: "project", sections: ["setupResources"], mine: ["personalResources"] },
  // Admin: organization, then server
  { id: "admin", scope: "admin", sections: ["admin", "inviteSignup"] },
  { id: "storage", scope: "admin", sections: ["projectStorage", "allProjects"] },
  // Server status: the dependency check, server environment, terminal switch, and global Assistant.
  { id: "health", scope: "admin", sections: ["health", "serverEnv", "serverTerminal", "globalAssistant"] },
  // Agent providers: the CLIs found on the server and the model accounts (D-0064).
  { id: "providers", scope: "admin", sections: ["providers"] },
  { id: "gpu", scope: "admin", sections: ["gpu"] },
  // A personal ARK as a small server: accounts and Cloudflare Tunnel unified (remote-access-panel.js + mobile-tunnel-panel.js).
  { id: "remoteAccess", scope: "admin", sections: ["remoteAccess", "tunnel"] },
  // This device
  { id: "app", scope: "device", sections: ["app"] },
  { id: "browser", scope: "device", sections: ["notifyPermission", "cache", "localWorker", "remote"] },
  // Below the scopes
  { id: "about", scope: "about", sections: ["about"] },
];

export const DEFAULT_SETTINGS_TAB = "common";

// Tabs shown in Simple Mode: everyday personal, project, device, and about
// controls; hides advanced graph physics, plugins, tokens, cron schedules,
// server admin plumbing (including Cloudflare tunnel admin settings, since
// local phone pairing manages the tunnel inline under Personal › Mobile),
// and browser internals unless the user switches to Full Mode.
export const SIMPLE_SETTINGS_TAB_IDS = new Set([
  "common",
  "profile",
  "personalAgents",
  "display",
  "notifications",
  "projects",
  "mobile",
  "projectInfo",
  "resources",
  "agents",
  "members",
  "app",
  "about",
]);

export const SIMPLE_HIDDEN_SECTION_IDS = new Set([
  "assistantTaskBudget",
  "autoApproval",
  "projectAutoApprovalPolicy",
  "agentRules",
  "personalAgentRules",
  "skills",
  "worktrees",
  "homeFilter",
]);

export function isTabVisibleInMode(tabId, simpleMode = false) {
  return !simpleMode || SIMPLE_SETTINGS_TAB_IDS.has(String(tabId || ""));
}

export function isSectionVisibleInMode(sectionId, simpleMode = false) {
  return !simpleMode || !SIMPLE_HIDDEN_SECTION_IDS.has(String(sectionId || ""));
}

// The section that owns the graph Save/Discard/Reset controls.
export const GRAPH_SECTION = "graph";

// Ids that no longer exist, and the id they open now.  "access" held pairing
// (Personal › Phone) and session uploads; "overview" was the first screen
// (now Common); T-0185 had "personalAI" (now Personal › My coding agents),
// "serverAssistant" (now part of Server status) and "browserTheme" (the
// theme is a personal setting).
const LEGACY_IDS = {
  access: "mobile", setup: "setupResources", overview: DEFAULT_SETTINGS_TAB,
  personalAI: "assistant", serverAssistant: "globalAssistant", browserTheme: "display",
  // Project › Appearance is gone: the palette is your interface theme and
  // graphs are yours (Personal), node markers sit with lines of work.
  appearance: "uiTheme", appearanceOverride: "uiTheme", graphOverride: "graph", myOverrides: "display",
  // The "show advanced features" switch is gone; its panel keeps the experiments.
  advanced: "experimental",
};

// Scope ids used before: Organization and Server are now Admin; the old
// Overview screen opens Personal.
const LEGACY_SCOPES = { org: "admin", server: "admin", overview: "personal" };

// What a project section needs to be changed (the server's check), shown
// in the page header instead of one note for the whole scope.  Sections not
// listed can be used by everyone who can open the project.  "mine" sections
// never need a project permission.
export const SECTION_PERMISSION = {
  projectInfo: "admin", markers: "admin", lines: "write", schedules: "admin", budgets: "admin", webhooks: "admin", publicShares: "admin", templates: "admin",
  projectAgents: "admin", projectModelAccounts: "admin", agentRules: "admin", projectAssistant: "admin", projectAutoApprovalPolicy: "admin", worktrees: "admin",
  sessionUploads: "admin", blackbox: "admin", archiveProject: "admin", deleteProject: "admin",
  trash: "write", members: "admin",
};

const SECTION_CAPABILITY = {
  projectInfo: "manage_project", markers: "manage_project", schedules: "manage_project", budgets: "manage_project", webhooks: "manage_project", publicShares: "manage_project", templates: "manage_project",
  projectAgents: "manage_project", projectModelAccounts: "manage_project", agentRules: "manage_project",
  projectAssistant: "manage_project", projectAutoApprovalPolicy: "manage_project", worktrees: "manage_project", sessionUploads: "manage_project",
  blackbox: "manage_project",
  lines: "edit_graph", trash: "edit_graph", members: "manage_members",
};

// Sections an admin policy sets for everyone (D-0053: no policies yet; the
// row shows "Set by your admin" for any section listed here).
export const SECTION_POLICY = {};

// The personal appearance groups (appearance-overrides.js) a person can set
// for themselves on top of the project.
export const OVERRIDE_GROUPS = ["palette", "graph", "arrows", "graph_display"];

const sectionsOf = (tab) => [...tab.sections, ...(tab.mine || [])];
const SECTION_TAB = new Map(SETTINGS_TABS.flatMap((tab) => sectionsOf(tab).map((section) => [section, tab.id])));
const MINE_SECTIONS = new Set(SETTINGS_TABS.flatMap((tab) => tab.mine || []));
const TAB_IDS = new Set(SETTINGS_TABS.map((tab) => tab.id));
const own = (map, key) => Object.prototype.hasOwnProperty.call(map, key);

/** Every section of a category, both views. */
export function tabSections(id) {
  const tab = SETTINGS_TABS.find((item) => item.id === id);
  return tab ? sectionsOf(tab) : [];
}

/** True when a category has a "Just me" view. */
export function tabHasViews(id) {
  return Boolean(SETTINGS_TABS.find((item) => item.id === id)?.mine?.length);
}

/** "mine" for a section of a "Just me" view, otherwise "project". */
export function sectionView(section) {
  return MINE_SECTIONS.has(String(section || "")) ? "mine" : "project";
}

/**
 * Resolve a requested id (category id, section id or an older id) to
 * `{ tab, section, view }`.  `section` is set when the id named a section
 * that is not the first one shown, so the caller can scroll it into view;
 * `view` is "mine" when the id named a "Just me" section, else "".
 * Unknown ids resolve to `null`.
 */
export function resolveSettingsTab(id) {
  let key = String(id || "");
  if (!key) return null;
  if (own(LEGACY_IDS, key)) key = LEGACY_IDS[key];
  const tabId = SECTION_TAB.get(key) || (TAB_IDS.has(key) ? key : "");
  if (!tabId) return null;
  const tab = SETTINGS_TABS.find((item) => item.id === tabId);
  const view = MINE_SECTIONS.has(key) ? "mine" : "";
  const first = view ? tab.mine[0] : tab.sections[0];
  const section = SECTION_TAB.has(key) && first !== key ? key : "";
  return { tab: tabId, section, view };
}

export function settingsTabScope(id) {
  return SETTINGS_TABS.find((tab) => tab.id === id)?.scope || "";
}

/** A scope id, older names mapped ("org"/"server" -> "admin"); "" when unknown. */
export function normalizeSettingsScope(scope) {
  const key = String(scope || "");
  const mapped = own(LEGACY_SCOPES, key) ? LEGACY_SCOPES[key] : key;
  return SETTINGS_SCOPES.includes(mapped) ? mapped : "";
}

/** The scope a section belongs to ("" when unknown). */
export function sectionScope(section) {
  return settingsTabScope(SECTION_TAB.get(String(section || "")) || "");
}

/**
 * Where to open Settings for `id` (a category or section id):
 * `{ tab, scope, section, view }` for ark.settingsTab / ark.settingsScope,
 * or null for unknown ids.
 */
export function settingsTarget(id) {
  const resolved = resolveSettingsTab(id);
  return resolved ? { ...resolved, scope: settingsTabScope(resolved.tab) } : null;
}

/**
 * What a Settings link asks for: `{ id, scope }` from `?settings=<id>` and
 * `?scope=<scope>` (in the query or after the hash) or `#/settings/<id>`.
 * Values are returned as given (scope normalised); the caller resolves them.
 */
export function settingsLink(search = "", hash = "") {
  const query = (text) => {
    try { return new URLSearchParams(text); } catch { return new URLSearchParams(); }
  };
  const [path, hashQuery = ""] = String(hash || "").split("?");
  const fromSearch = query(String(search || ""));
  const fromHash = query(hashQuery);
  const segment = /^#?\/?settings\/([^/?#]+)/.exec(path)?.[1] || "";
  let pathId = "";
  try { pathId = decodeURIComponent(segment); } catch { pathId = ""; }
  return {
    id: fromSearch.get("settings") || fromHash.get("settings") || pathId || "",
    scope: normalizeSettingsScope(fromSearch.get("scope") || fromHash.get("scope") || ""),
  };
}

/**
 * The scopes a session sees: Project needs an open project; Admin needs an
 * organization admin or owner (everyone in local mode) and is hidden in
 * Simple Mode because no admin tabs are exposed there (local phone pairing
 * manages Cloudflare Tunnel inline under Personal › Mobile).
 */
export function visibleScopes({ hasProject = true, orgAdmin = false, simpleMode = false } = {}) {
  return SETTINGS_SCOPES.filter((scope) => (scope === "project" ? hasProject
    : scope === "admin" ? (orgAdmin && !simpleMode) : true));
}

/**
 * The permission note of a project section for this session:
 * `{ need, ok }` (need: "admin" | "write"), or null when the section has no
 * requirement or the session is local (everyone may change everything).
 */
export function sectionPermission(section, session) {
  const need = SECTION_PERMISSION[section];
  if (!need || !session || session.local) return null;
  const cap = SECTION_CAPABILITY[section];
  // Sections with no capability (archiveProject, deleteProject) stay
  // admin-only: isProjectAdmin, not manage_project (contract T-0571).
  return { need, ok: cap ? canCap(session, cap) : isProjectAdmin(session) };
}

/**
 * The sections of `sections` this session may change.  Settings a person
 * cannot change are not shown at all (no read-only view, no permission
 * note); the server still rejects such writes.
 */
export function visibleSections(sections, session, { simpleMode = false } = {}) {
  return (sections || []).filter((section) => {
    if (!isSectionVisibleInMode(section, simpleMode)) return false;
    const need = sectionPermission(section, session);
    return !need || need.ok;
  });
}

/**
 * The view a category with "Just me" opens in: people who cannot change the
 * project's values start on their own; everyone else on the project.
 */
export function defaultView(session) {
  if (!session || session.local) return "project";
  return canCap(session, "manage_project") ? "project" : "mine";
}

/** The appearance groups this person set for themselves (non-empty values). */
export function overriddenGroups(overrides) {
  const value = overrides || {};
  return OVERRIDE_GROUPS.filter((group) => {
    const item = value[group];
    if (!item || typeof item !== "object") return false;
    return Object.keys(item).length > 0;
  });
}

/** Lower-cased search terms of a query ("" -> []). */
export function searchTerms(query) {
  return String(query || "").toLowerCase().split(/\s+/).filter(Boolean);
}

/** True when `text` contains every term (case-insensitive). */
export function matchesSearch(text, terms) {
  if (!terms.length) return true;
  const haystack = String(text || "").toLowerCase();
  return terms.every((term) => haystack.includes(term));
}
