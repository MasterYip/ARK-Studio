// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure data model for the Session Fallback Chain visual modal editor (T-1186).
// Zero DOM or network imports so Node tests can import it directly.

export const FALLBACK_CHAIN_MAX_ITEMS = 16;
export const FALLBACK_CHAIN_MAX_RUNES = 4096;
export const FALLBACK_ACCESS_MODES = Object.freeze(["", "read_only", "plan", "ask", "accept_edits", "full_access"]);
export const FALLBACK_EFFORTS = Object.freeze(["", "low", "medium", "high", "xhigh"]);
export const FALLBACK_DEFAULT_PLATFORMS = Object.freeze(["claude", "codex", "gemini", "antigravity", "opencode", "cursor"]);
export const FALLBACK_FIELD_LIMITS = Object.freeze({
  model: 80,
  effort: 40,
  model_account: 40,
  access_mode: 20,
});

const CONTROL_CHAR_RE = /[\u0000-\u001f\u007f]/;

/** Unicode code point length matching Go's utf8.RuneCountInString. */
export function runeCount(value) {
  return [...String(value ?? "")].length;
}

function isPlainObject(value) {
  return Boolean(value && typeof value === "object" && !Array.isArray(value));
}

function cleanStr(value) {
  if (value === null || value === undefined) return "";
  return String(value).trim();
}

/** Return a blank editable fallback entry. */
export function emptyFallbackEntry(defaultPlatform = "") {
  return {
    platform: cleanStr(defaultPlatform).toLowerCase(),
    model: "",
    effort: "",
    model_account: "",
    access_mode: "",
  };
}

/** Normalize one entry object into the five editable string fields. */
export function normalizeFallbackEntry(entry) {
  const src = isPlainObject(entry) ? entry : {};
  return {
    platform: cleanStr(src.platform).toLowerCase(),
    model: cleanStr(src.model),
    effort: cleanStr(src.effort),
    model_account: cleanStr(src.model_account),
    access_mode: cleanStr(src.access_mode).toLowerCase(),
  };
}

/**
 * Parse a raw JSON string into editable entries without silently dropping
 * invalid fields (so validation can explain errors explicitly to the user).
 * Returns `{ entries, error, errorKey, errorParams, errorIndex }`.
 */
export function parseEditableFallbackChain(raw) {
  if (raw === null || raw === undefined) {
    return { entries: [], error: null, errorKey: "", errorParams: {}, errorIndex: -1 };
  }
  if (typeof raw !== "string") {
    return {
      entries: [],
      error: "invalid_json",
      errorKey: "plugins.fallback_chain.err.invalid_json",
      errorParams: {},
      errorIndex: -1,
    };
  }
  const text = raw.trim();
  if (!text) {
    return { entries: [], error: null, errorKey: "", errorParams: {}, errorIndex: -1 };
  }
  let parsed;
  try {
    parsed = JSON.parse(text);
  } catch {
    return {
      entries: [],
      error: "invalid_json",
      errorKey: "plugins.fallback_chain.err.invalid_json",
      errorParams: {},
      errorIndex: -1,
    };
  }
  if (!Array.isArray(parsed)) {
    return {
      entries: [],
      error: "not_array",
      errorKey: "plugins.fallback_chain.err.not_array",
      errorParams: {},
      errorIndex: -1,
    };
  }
  const entries = [];
  let badIndex = -1;
  for (let i = 0; i < parsed.length; i += 1) {
    const item = parsed[i];
    if (!isPlainObject(item)) {
      if (badIndex === -1) badIndex = i;
      continue;
    }
    entries.push(normalizeFallbackEntry(item));
  }
  if (badIndex !== -1) {
    return {
      entries,
      error: "invalid_entry",
      errorKey: "plugins.fallback_chain.err.invalid_entry",
      errorParams: { index: badIndex + 1 },
      errorIndex: badIndex,
    };
  }
  return { entries, error: null, errorKey: "", errorParams: {}, errorIndex: -1 };
}

/**
 * Serialize entries into compact JSON, omitting empty optional fields.
 * Returns `"[]"` when empty.
 */
export function serializeFallbackChain(entries) {
  if (!Array.isArray(entries) || entries.length === 0) return "[]";
  const list = entries.map((raw) => {
    const entry = normalizeFallbackEntry(raw);
    const out = { platform: entry.platform };
    if (entry.model) out.model = entry.model;
    if (entry.effort) out.effort = entry.effort;
    if (entry.model_account) out.model_account = entry.model_account;
    if (entry.access_mode) out.access_mode = entry.access_mode;
    return out;
  });
  return JSON.stringify(list);
}

/** Pretty-print entries for the advanced raw JSON box. */
export function formatFallbackChainJson(entries) {
  const compact = serializeFallbackChain(entries);
  if (compact === "[]") return "[]";
  return JSON.stringify(JSON.parse(compact), null, 2);
}

/**
 * Validate editable fallback entries against Go backend invariants
 * (`sessions/fallback_chain.go` and `settings/syncprefs.go`).
 * Returns `{ ok, errorKey, errorParams, errorIndex, json, runes, entries }`.
 */
export function validateFallbackChainEntries(entries) {
  if (!Array.isArray(entries)) {
    return {
      ok: false,
      errorKey: "plugins.fallback_chain.err.invalid_array",
      errorParams: {},
      errorIndex: -1,
      json: "[]",
      runes: 2,
      entries: [],
    };
  }
  const clean = [];
  for (let i = 0; i < entries.length; i += 1) {
    if (!isPlainObject(entries[i])) {
      return {
        ok: false,
        errorKey: "plugins.fallback_chain.err.invalid_entry",
        errorParams: { index: i + 1 },
        errorIndex: i,
        json: serializeFallbackChain(clean),
        runes: runeCount(serializeFallbackChain(clean)),
        entries: clean,
      };
    }
    clean.push(normalizeFallbackEntry(entries[i]));
  }
  const json = serializeFallbackChain(clean);
  const runes = runeCount(json);
  if (clean.length > FALLBACK_CHAIN_MAX_ITEMS) {
    return {
      ok: false,
      errorKey: "plugins.fallback_chain.err.too_many",
      errorParams: { max: FALLBACK_CHAIN_MAX_ITEMS, count: clean.length },
      errorIndex: FALLBACK_CHAIN_MAX_ITEMS,
      json,
      runes,
      entries: clean,
    };
  }
  for (let i = 0; i < clean.length; i += 1) {
    const entry = clean[i];
    if (!entry.platform) {
      return {
        ok: false,
        errorKey: "plugins.fallback_chain.err.empty_platform",
        errorParams: { index: i + 1 },
        errorIndex: i,
        json,
        runes,
        entries: clean,
      };
    }
    if (entry.platform === "shell") {
      return {
        ok: false,
        errorKey: "plugins.fallback_chain.err.shell_forbidden",
        errorParams: { index: i + 1 },
        errorIndex: i,
        json,
        runes,
        entries: clean,
      };
    }
    if (CONTROL_CHAR_RE.test(entry.platform)) {
      return {
        ok: false,
        errorKey: "plugins.fallback_chain.err.control_chars",
        errorParams: { index: i + 1, field: "platform" },
        errorIndex: i,
        json,
        runes,
        entries: clean,
      };
    }
    for (const [field, max] of Object.entries(FALLBACK_FIELD_LIMITS)) {
      const val = entry[field];
      if (!val) continue;
      if (CONTROL_CHAR_RE.test(val)) {
        return {
          ok: false,
          errorKey: "plugins.fallback_chain.err.control_chars",
          errorParams: { index: i + 1, field },
          errorIndex: i,
          json,
          runes,
          entries: clean,
        };
      }
      if (runeCount(val) > max) {
        return {
          ok: false,
          errorKey: "plugins.fallback_chain.err.field_too_long",
          errorParams: { index: i + 1, field, max },
          errorIndex: i,
          json,
          runes,
          entries: clean,
        };
      }
    }
  }
  if (runes > FALLBACK_CHAIN_MAX_RUNES) {
    return {
      ok: false,
      errorKey: "plugins.fallback_chain.err.too_long",
      errorParams: { max: FALLBACK_CHAIN_MAX_RUNES, len: runes },
      errorIndex: -1,
      json,
      runes,
      entries: clean,
    };
  }
  return {
    ok: true,
    errorKey: "",
    errorParams: {},
    errorIndex: -1,
    json,
    runes,
    entries: clean,
  };
}

/** Format a readable short summary label such as `codex · gpt-6.3-astra · high`. */
export function summarizeFallbackEntry(entry) {
  const norm = normalizeFallbackEntry(entry);
  const parts = [norm.platform || "—"];
  if (norm.model) parts.push(norm.model);
  if (norm.effort) parts.push(norm.effort);
  if (norm.model_account) parts.push(norm.model_account);
  return parts.join(" · ");
}

/** Return a new array with the entry at `fromIndex` moved to `toIndex`. */
export function moveFallbackEntry(entries, fromIndex, toIndex) {
  const list = Array.isArray(entries) ? [...entries] : [];
  if (list.length < 2) return list;
  const from = Math.trunc(Number(fromIndex));
  const to = Math.trunc(Number(toIndex));
  if (!Number.isFinite(from) || !Number.isFinite(to)) return list;
  if (from < 0 || from >= list.length) return list;
  const clampedTo = Math.max(0, Math.min(list.length - 1, to));
  if (from === clampedTo) return list;
  const [item] = list.splice(from, 1);
  list.splice(clampedTo, 0, item);
  return list;
}

/** Return a new array without the entry at `index`. */
export function removeFallbackEntry(entries, index) {
  const list = Array.isArray(entries) ? [...entries] : [];
  const i = Math.trunc(Number(index));
  if (!Number.isFinite(i) || i < 0 || i >= list.length) return list;
  list.splice(i, 1);
  return list;
}

function normalizeModelList(rawModels) {
  if (!Array.isArray(rawModels)) return [];
  const seen = new Set();
  const out = [];
  for (const item of rawModels) {
    const id = typeof item === "string"
      ? item.trim()
      : cleanStr(item?.id || item?.slug || item?.name);
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push(id);
  }
  return out;
}

/**
 * Build platform options from `api.providers()` (excluding `shell`), falling
 * back to `FALLBACK_DEFAULT_PLATFORMS` offline, while preserving any unknown
 * custom platform values already present in `existingPlatforms`.
 */
export function extractPlatformChoices(providersPayload, existingPlatforms = []) {
  const byId = new Map();
  const providers = Array.isArray(providersPayload?.providers) ? providersPayload.providers : [];
  if (providers.length > 0) {
    for (const p of providers) {
      const id = cleanStr(p?.id).toLowerCase();
      if (!id || id === "shell") continue;
      if (byId.has(id)) continue;
      byId.set(id, {
        id,
        label: cleanStr(p?.label) || id,
        models: normalizeModelList(p?.capabilities?.models || p?.models),
        custom: false,
      });
    }
  }
  if (byId.size === 0) {
    for (const id of FALLBACK_DEFAULT_PLATFORMS) {
      byId.set(id, { id, label: id, models: [], custom: false });
    }
  }
  for (const raw of Array.isArray(existingPlatforms) ? existingPlatforms : []) {
    const id = cleanStr(raw).toLowerCase();
    if (!id || byId.has(id)) continue;
    byId.set(id, { id, label: id, models: [], custom: true });
  }
  return [...byId.values()];
}

/**
 * Filter `api.modelAccounts()` results matching the given platform.
 * Returns `[{ id, label }]`.
 */
export function extractAccountChoices(accountsPayload, platform) {
  const target = cleanStr(platform).toLowerCase();
  if (!target) return [];
  const accounts = Array.isArray(accountsPayload?.accounts) ? accountsPayload.accounts : [];
  const seen = new Set();
  const out = [];
  for (const acct of accounts) {
    const harness = cleanStr(acct?.harness || acct?.platform).toLowerCase();
    if (harness !== target) continue;
    const id = cleanStr(acct?.id);
    if (!id || seen.has(id)) continue;
    seen.add(id);
    out.push({ id, label: cleanStr(acct?.label) || id });
  }
  return out;
}
