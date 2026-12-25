// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure, DOM-free Wave 3 PM helpers for the Settings panels:
//   T-0764 remote MCP OAuth grants, T-0765 public share links,
//   T-0766 portable workflow templates.
// Dependency-free; unit-tested in tests/js/pm_wave3_ui.test.mjs.

/** Template file format id (mirrors projecttemplate.Format on the server). */
export const TEMPLATE_FORMAT = "ark-studio-workflow-template";
/** Conflict policies accepted by POST /api/project/template/import. */
export const TEMPLATE_CONFLICT_POLICIES = ["rename", "skip"];
/** Expiry presets (days) offered when creating a public share; 0 = never. */
export const SHARE_EXPIRY_DAYS = [0, 7, 30, 90];

function parseTime(value) {
  const raw = String(value || "").trim();
  if (!raw) return NaN;
  return Date.parse(raw);
}

/** Share link lifecycle: "revoked" | "expired" | "active". */
export function shareLinkState(link = {}, now = Date.now()) {
  if (String(link?.revoked_at || "").trim()) return "revoked";
  const exp = parseTime(link?.expires_at);
  if (Number.isFinite(exp) && exp <= now) return "expired";
  return "active";
}

/** Build the public viewer URL from the server's share_base_url (or origin) and a raw token. */
export function shareUrlFor(base, token) {
  const tok = String(token || "").trim();
  if (!/^arks_[A-Za-z0-9_-]{8,96}$/.test(tok)) return "";
  let b = String(base || "").trim();
  if (!b) return "";
  if (!/\/share\/$/.test(b)) b = `${b.replace(/\/+$/, "")}/share/`;
  return `${b}${tok}`;
}

/**
 * Convert an expiry preset (days from now; 0/empty = never) to the RFC3339
 * timestamp the server expects, or "" for no expiry.
 */
export function shareExpiryISO(days, now = Date.now()) {
  const n = Number(days);
  if (!Number.isFinite(n) || n <= 0) return "";
  return new Date(now + Math.round(n) * 86_400_000).toISOString().replace(/\.\d{3}Z$/, "Z");
}

/** Normalize the create-share form into the POST body (Quest strictly opt-in). */
export function shareCreateBody(form = {}, now = Date.now()) {
  return {
    label: String(form.label || "").trim().slice(0, 120),
    include_roadmap: form.include_roadmap !== false,
    include_public_units: form.include_public_units !== false,
    quest_enabled: form.quest_enabled === true,
    expires_at: shareExpiryISO(form.expiry_days, now),
  };
}

/** Default options for creating a single-unit public share link (D-0798 Option A). */
export const UNIT_SHARE_DEFAULTS = Object.freeze({
  include_attachments: true,
  include_comments: false,
  scrub_sensitive: true,
  expiry_days: 30,
});

/** Normalize the single-unit create-share form into the POST body (D-0798 Option A). */
export function unitShareCreateBody(form = {}, now = Date.now()) {
  return {
    label: String(form.label || "").trim().slice(0, 120),
    include_attachments: form.include_attachments !== false,
    include_comments: form.include_comments === true,
    scrub_sensitive: form.scrub_sensitive !== false,
    expires_at: shareExpiryISO(form.expiry_days, now),
  };
}

/** Sort share links: active first, then newest created. */
export function sortShareLinks(links = [], now = Date.now()) {
  const rank = { active: 0, expired: 1, revoked: 2 };
  return [...(Array.isArray(links) ? links : [])].sort((a, b) => {
    const ra = rank[shareLinkState(a, now)];
    const rb = rank[shareLinkState(b, now)];
    if (ra !== rb) return ra - rb;
    return String(b?.created_at || "").localeCompare(String(a?.created_at || ""));
  });
}

/**
 * Parse pasted/uploaded template JSON text. Returns { ok: true, template }
 * or { ok: false, error: "empty" | "json" | "format" }.
 */
export function parseTemplateText(text) {
  const raw = String(text || "").trim();
  if (!raw) return { ok: false, error: "empty" };
  let obj;
  try { obj = JSON.parse(raw); } catch { return { ok: false, error: "json" }; }
  if (!obj || typeof obj !== "object" || Array.isArray(obj) || obj.format !== TEMPLATE_FORMAT) {
    return { ok: false, error: "format" };
  }
  return { ok: true, template: obj };
}

/** Count template sections for a compact preview. */
export function templateContentCounts(tpl = {}) {
  const len = (v) => (Array.isArray(v) ? v.length : 0);
  const rules = tpl?.agent_rules || {};
  const ruleMap = rules.rules && typeof rules.rules === "object" && !Array.isArray(rules.rules) ? rules.rules : {};
  const ruleCount = len(rules.custom) + Object.keys(ruleMap).length;
  return {
    topics: len(tpl?.topics),
    schedules: len(tpl?.schedules),
    prompts: len(tpl?.prompts),
    autoresearch: len(tpl?.autoresearch_specs),
    rules: ruleCount,
    branchPrefix: String(tpl?.branches?.prefix || ""),
  };
}

/** Summarize a scrub report: total redactions and whether the export was clean. */
export function scrubSummary(rep = {}) {
  const secrets = Math.max(0, Number(rep?.secrets_redacted) || 0);
  const paths = Math.max(0, Number(rep?.paths_scrubbed) || 0);
  return { secrets, paths, total: secrets + paths, clean: secrets + paths === 0 };
}

/**
 * Summarize an import report (dry-run or applied): totals plus per-category
 * counts of create/rename/skip/update actions, categories sorted by name.
 */
export function summarizeImportReport(rep = {}) {
  const items = Array.isArray(rep?.items) ? rep.items : [];
  const byCategory = new Map();
  for (const it of items) {
    const cat = String(it?.category || "other");
    const act = String(it?.action || "create");
    if (!byCategory.has(cat)) byCategory.set(cat, { category: cat, create: 0, rename: 0, skip: 0, update: 0 });
    const row = byCategory.get(cat);
    if (act in row) row[act] += 1;
  }
  return {
    dryRun: Boolean(rep?.dry_run),
    policy: String(rep?.conflict_policy || "rename"),
    created: Number(rep?.created) || 0,
    renamed: Number(rep?.renamed) || 0,
    skipped: Number(rep?.skipped) || 0,
    conflicts: Number(rep?.conflicts) || 0,
    total: items.length,
    categories: [...byCategory.values()].sort((a, b) => a.category.localeCompare(b.category)),
  };
}

/** Safe download filename for an exported template. */
export function templateFilename(name) {
  const slug = String(name || "").toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-+|-+$/g, "").slice(0, 48)
    .replace(/-+$/, "");
  return `${slug || "ark-workflow"}.ark-template.json`;
}

/** OAuth grant lifecycle: "revoked" | "expired" | "active" (refresh expiry bounds the family). */
export function oauthGrantState(grant = {}, now = Date.now()) {
  if (String(grant?.revoked_at || "").trim()) return "revoked";
  const exp = parseTime(grant?.refresh_expires_at);
  if (Number.isFinite(exp) && exp <= now) return "expired";
  return "active";
}

/** "write" when the scope string grants mcp:write, else "read". */
export function oauthScopeLevel(scope) {
  return String(scope || "").split(/\s+/).includes("mcp:write") ? "write" : "read";
}

/** Group grants by token family so a rotated refresh chain shows once (newest row wins). */
export function dedupeGrantFamilies(grants = []) {
  const byFam = new Map();
  for (const g of Array.isArray(grants) ? grants : []) {
    const key = String(g?.family_id || g?.id || "");
    if (!key) continue;
    const prev = byFam.get(key);
    if (!prev || String(g?.created_at || "") > String(prev?.created_at || "")) byFam.set(key, g);
  }
  return [...byFam.values()].sort((a, b) => String(b?.created_at || "").localeCompare(String(a?.created_at || "")));
}

/** A ready-to-paste remote MCP client config snippet (no secrets: OAuth handles auth). */
export function mcpClientConfig(endpoint, name = "ark-studio") {
  const url = String(endpoint || "").trim();
  if (!/^https?:\/\//.test(url)) return "";
  return JSON.stringify({ mcpServers: { [name]: { type: "http", url } } }, null, 2);
}
