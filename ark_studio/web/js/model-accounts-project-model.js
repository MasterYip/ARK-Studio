// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure helpers for the Project Model Accounts 3-pool settings panel (D-0403 / T-0667).

const str = (v) => (typeof v === "string" ? v.trim() : "");

/** Eligible accounts for a project's harness default (bound server + project-owned; never personal). */
export function projectDefaultChoices(data = {}, harness = "") {
  const h = str(harness);
  const seen = new Set();
  const out = [];
  const push = (item, fallbackScope) => {
    if (!item || !str(item.id) || (h && str(item.harness) !== h)) return;
    const scope = str(item.scope) || fallbackScope;
    if (scope === "personal" || seen.has(item.id)) return;
    seen.add(item.id);
    out.push({ ...item, scope });
  };
  const bound = Array.isArray(data.bound_server_accounts) ? data.bound_server_accounts
    : (Array.isArray(data.project_accounts) ? data.project_accounts : []);
  for (const item of (Array.isArray(data.project_owned_accounts) ? data.project_owned_accounts : [])) push(item, "project");
  for (const item of bound) push(item, "server");
  for (const item of (Array.isArray(data.choices) ? data.choices : [])) push(item, "server");
  return out;
}

/** Server accounts eligible for binding that are not yet bound to this project. */
export function unboundServerAccounts(data = {}) {
  const bound = Array.isArray(data.bound_server_accounts) ? data.bound_server_accounts
    : (Array.isArray(data.project_accounts) ? data.project_accounts : []);
  const boundIds = new Set(bound.map((item) => item && item.id).filter(Boolean));
  const pool = Array.isArray(data.available_server_accounts) ? data.available_server_accounts
    : (data.choices || []).filter((item) => item && item.scope === "server");
  return pool.filter((item) => item && item.id && !item.bound && !boundIds.has(item.id));
}

/**
 * Visibility rules for optional project model-account sections (T-0667):
 * - Hide "Project defaults" when no harness has any project-eligible account or saved default.
 * - Hide "Bound server accounts" when nothing is bound AND there is no bindable server account for this viewer.
 */
export function projectModelAccountsSectionVisibility(data = {}, harnesses = []) {
  const canEdit = Boolean(data && data.can_edit);
  const bound = Array.isArray(data && data.bound_server_accounts) ? data.bound_server_accounts
    : (Array.isArray(data && data.project_accounts) ? data.project_accounts : []);
  const availableServer = unboundServerAccounts(data);
  const list = Array.isArray(harnesses) && harnesses.length
    ? harnesses
    : [...new Set([
      ...Object.keys((data && data.defaults) || {}),
      ...projectDefaultChoices(data).map((item) => str(item.harness)).filter(Boolean),
    ])];
  let hasDefaults = false;
  for (const harness of list) {
    if (projectDefaultChoices(data, harness).length || (data && data.defaults && data.defaults[harness])) {
      hasDefaults = true;
      break;
    }
  }
  return {
    showProjectDefaults: hasDefaults,
    showBoundServer: bound.length > 0 || (canEdit && availableServer.length > 0),
  };
}

/** Caller's own personal accounts returned by GET /api/project/model-accounts for quick-import (T-0984). */
export function importablePersonalAccounts(data = {}) {
  const raw = Array.isArray(data && data.importable_personal_accounts) ? data.importable_personal_accounts : [];
  const seen = new Set();
  const out = [];
  for (const item of raw) {
    if (!item || !str(item.id) || !str(item.harness) || seen.has(item.id)) continue;
    seen.add(item.id);
    out.push(item);
  }
  return out;
}

/** Whether the project editor should see the "Import from personal" button. */
export function canImportPersonalAccounts(data = {}) {
  return Boolean(data && data.can_edit && importablePersonalAccounts(data).length > 0);
}

/** Group caller's importable personal accounts by harness in canonical order. */
export function groupImportablePersonalAccounts(data = {}, harnesses = []) {
  const items = importablePersonalAccounts(data);
  const byHarness = new Map();
  for (const item of items) {
    const h = str(item.harness);
    if (!byHarness.has(h)) byHarness.set(h, []);
    byHarness.get(h).push(item);
  }
  const ordered = [];
  const seen = new Set();
  for (const h of (Array.isArray(harnesses) ? harnesses : [])) {
    if (byHarness.has(h)) {
      ordered.push({ harness: h, accounts: byHarness.get(h) });
      seen.add(h);
    }
  }
  for (const [h, accounts] of byHarness.entries()) {
    if (!seen.has(h)) ordered.push({ harness: h, accounts });
  }
  return ordered;
}

/** Build validated request payload for POST /api/project/model-accounts/owned/import-personal. */
export function buildImportPersonalRequest(selectedIds = [], { setDefaultIfEmpty = true } = {}) {
  const seen = new Set();
  const account_ids = [];
  for (const raw of (Array.isArray(selectedIds) ? selectedIds : [])) {
    const id = str(raw);
    if (!id || seen.has(id)) continue;
    seen.add(id);
    account_ids.push(id);
  }
  if (!account_ids.length) return { error: "model_accounts.import_personal.empty" };
  return {
    body: {
      account_ids,
      set_default_if_empty: Boolean(setDefaultIfEmpty),
    },
  };
}
