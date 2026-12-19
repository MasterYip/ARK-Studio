// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Pure leaf model for T-0727 Assistant multi-model detection, autocomplete,
// 3-layer inheritance display, and client-side per-(user, base_url) selection.
// Zero local imports so tests and views can import without cycles.

export const MAX_MODEL_NAME_LEN = 120;
export const MAX_MODELS_COUNT = 100;
const STORAGE_PREFIX = "ark.assistant.model.v1:";

/* i18n-ignore-start */
export const API_PROVIDER_PRESETS = Object.freeze([
  {
    id: "openai",
    label: "OpenAI",
    baseUrl: "https://api.openai.com/v1",
    model: "gpt-4o",
    protocol: "openai",
    models: ["gpt-4o", "gpt-4o-mini", "gpt-4.1", "gpt-4.1-mini", "o3-mini", "o4-mini"],
  },
  {
    id: "deepseek",
    label: "DeepSeek",
    baseUrl: "https://api.deepseek.com/v1",
    model: "deepseek-chat",
    protocol: "openai",
    models: ["deepseek-chat", "deepseek-reasoner"],
  },
  {
    id: "openrouter",
    label: "OpenRouter",
    baseUrl: "https://openrouter.ai/api/v1",
    model: "openai/gpt-4o-mini",
    protocol: "openai",
    models: [
      "openai/gpt-4o",
      "openai/gpt-4o-mini",
      "anthropic/claude-sonnet-4",
      "google/gemini-2.5-pro",
      "deepseek/deepseek-chat",
      "deepseek/deepseek-r1",
    ],
  },
  {
    id: "dashscope",
    label: "Qwen / DashScope",
    baseUrl: "https://dashscope.aliyuncs.com/compatible-mode/v1",
    model: "qwen-plus",
    protocol: "openai",
    models: ["qwen-max", "qwen-plus", "qwen-turbo", "qwen3-coder-plus", "qwq-plus"],
  },
  {
    id: "anthropic",
    label: "Anthropic",
    baseUrl: "https://api.anthropic.com/v1",
    model: "claude-sonnet-4-6",
    protocol: "anthropic",
    models: ["claude-sonnet-4-6", "claude-opus-4-6", "claude-haiku-4-5"],
  },
  {
    id: "ollama",
    label: "Ollama",
    baseUrl: "http://127.0.0.1:11434/v1",
    model: "qwen2.5:14b",
    protocol: "openai",
    defaultKey: "ollama",
    models: ["qwen2.5:14b", "qwen2.5-coder:14b", "llama3.3:70b", "deepseek-r1:14b"],
  },
]);
/* i18n-ignore-end */

/** Trim and validate one model identifier; returns "" when invalid. */
export function normalizeModelName(raw) {
  const s = String(raw ?? "").trim();
  if (!s || s.length > MAX_MODEL_NAME_LEN) return "";
  for (let i = 0; i < s.length; i += 1) {
    const code = s.charCodeAt(i);
    if (code <= 0x20 || code === 0x7f) return "";
  }
  return s;
}

/** Validate, trim, and deduplicate model identifiers while preserving order. */
export function normalizeModelList(models, defaultModel = "", { includeDefaultWhenEmpty = false } = {}) {
  const out = [];
  const seen = new Set();
  if (Array.isArray(models)) {
    for (const item of models) {
      const id = normalizeModelName(item);
      if (!id || seen.has(id)) continue;
      seen.add(id);
      out.push(id);
      if (out.length >= MAX_MODELS_COUNT) break;
    }
  }
  const def = normalizeModelName(defaultModel);
  if (def && !seen.has(def) && (out.length > 0 || includeDefaultWhenEmpty)) {
    out.unshift(def);
  }
  return out;
}

export function addModelToList(models, rawName) {
  const name = normalizeModelName(rawName);
  if (!name) return { list: normalizeModelList(models), added: false, valid: false, name: "" };
  const cur = normalizeModelList(models);
  if (cur.includes(name)) return { list: cur, added: false, valid: true, name };
  if (cur.length >= MAX_MODELS_COUNT) return { list: cur, added: false, valid: false, name, limitReached: true };
  return { list: [...cur, name], added: true, valid: true, name };
}

export function removeModelFromList(models, name) {
  const target = normalizeModelName(name);
  return normalizeModelList(models).filter((m) => m !== target);
}

/** Canonicalize a base_url for localStorage keying (scheme+host lowercase, no trailing slash). */
export function normalizeBaseUrlKey(baseUrl) {
  const raw = String(baseUrl ?? "").trim().replace(/\/+$/, "");
  if (!raw) return "default";
  try {
    const u = new URL(raw);
    const path = u.pathname.replace(/\/+$/, "");
    return `${u.protocol.toLowerCase()}//${u.host.toLowerCase()}${path}`;
  } catch {
    return raw.toLowerCase();
  }
}

/** localStorage key scoped by (user, base_url) per D-0580. */
export function modelSelectionStorageKey(user, baseUrl) {
  const u = String(user ?? "").trim() || "local";
  const b = normalizeBaseUrlKey(baseUrl);
  return `${STORAGE_PREFIX}${encodeURIComponent(u)}:${encodeURIComponent(b)}`;
}

function defaultStorage() {
  try {
    return typeof globalThis !== "undefined" && globalThis.localStorage ? globalThis.localStorage : null;
  } catch {
    return null;
  }
}

/**
 * Load persisted composer model selection for (user, base_url).
 * Falls back to defaultModel (or first available model) when unset or no longer allowed.
 */
export function loadSelectedModel({
  user = "",
  baseUrl = "",
  availableModels = [],
  defaultModel = "",
  storage = defaultStorage(),
} = {}) {
  const list = normalizeModelList(availableModels, defaultModel, { includeDefaultWhenEmpty: true });
  const fallback = normalizeModelName(defaultModel) || list[0] || "";
  if (!storage) return fallback;
  try {
    const stored = normalizeModelName(storage.getItem(modelSelectionStorageKey(user, baseUrl)) || "");
    if (!stored) return fallback;
    if (list.length === 0 || list.includes(stored)) return stored;
    return fallback;
  } catch {
    return fallback;
  }
}

export function saveSelectedModel({ user = "", baseUrl = "", model = "", storage = defaultStorage() } = {}) {
  if (!storage) return false;
  const key = modelSelectionStorageKey(user, baseUrl);
  const clean = normalizeModelName(model);
  try {
    if (clean) storage.setItem(key, clean);
    else storage.removeItem(key);
    return true;
  } catch {
    return false;
  }
}

/** Suggest curated model IDs for a given Base URL (or popular defaults when unrecognized). */
export function suggestModelsForBaseUrl(baseUrl) {
  const low = String(baseUrl ?? "").trim().toLowerCase();
  if (low) {
    for (const preset of API_PROVIDER_PRESETS) {
      if (low.includes("deepseek") && preset.id === "deepseek") return preset.models.slice();
      if (low.includes("openrouter") && preset.id === "openrouter") return preset.models.slice();
      if ((low.includes("dashscope") || low.includes("aliyuncs")) && preset.id === "dashscope") return preset.models.slice();
      if (low.includes("anthropic") && preset.id === "anthropic") return preset.models.slice();
      if ((low.includes("11434") || low.includes("ollama")) && preset.id === "ollama") return preset.models.slice();
      if (low.includes("api.openai.com") && preset.id === "openai") return preset.models.slice();
    }
  }
  const merged = [];
  const seen = new Set();
  for (const preset of API_PROVIDER_PRESETS) {
    for (const m of preset.models.slice(0, 2)) {
      if (!seen.has(m)) {
        seen.add(m);
        merged.push(m);
      }
    }
  }
  return merged;
}

function matchScore(candidate, query) {
  if (!query) return 100;
  const low = candidate.toLowerCase();
  const q = query.toLowerCase();
  if (low === q) return 1000;
  if (low.startsWith(q)) return 800 - low.length;
  const subIdx = low.indexOf(q);
  if (subIdx >= 0) return 600 - subIdx * 2 - low.length * 0.1;
  const tokens = q.split(/[\s/_:-]+/).filter(Boolean);
  if (tokens.length > 1 && tokens.every((tok) => low.includes(tok))) {
    return 450 - low.length * 0.1;
  }
  // Ordered subsequence fuzzy match.
  let qi = 0;
  let gaps = 0;
  for (let i = 0; i < low.length && qi < q.length; i += 1) {
    if (low[i] === q[qi]) qi += 1;
    else if (qi > 0) gaps += 1;
  }
  if (qi === q.length) return 200 - gaps;
  return -1;
}

/**
 * Filter and rank model candidates (strings or `{ id }` objects) against query.
 */
export function filterModels(candidates, query = "") {
  const list = Array.isArray(candidates) ? candidates : [];
  const q = String(query ?? "").trim();
  if (!q) return list.slice();
  const scored = [];
  for (let idx = 0; idx < list.length; idx += 1) {
    const item = list[idx];
    const id = typeof item === "string" ? item : String(item?.id || "");
    if (!id) continue;
    const score = matchScore(id, q);
    if (score > 0) scored.push({ item, score, idx });
  }
  scored.sort((a, b) => (b.score - a.score) || (a.idx - b.idx));
  return scored.map((entry) => entry.item);
}

/**
 * Merge detected models, currently enabled models, and preset suggestions into
 * deduplicated autocomplete items ranked by query.
 */
export function buildAutocompleteOptions({ detected = [], enabled = [], baseUrl = "", query = "" } = {}) {
  const enabledSet = new Set(normalizeModelList(enabled));
  const seen = new Set();
  const combined = [];
  const push = (list, source) => {
    for (const raw of list || []) {
      const id = normalizeModelName(raw);
      if (!id || seen.has(id)) continue;
      seen.add(id);
      combined.push({ id, source, selected: enabledSet.has(id) });
    }
  };
  push(detected, "detected");
  push(enabled, "enabled");
  push(suggestModelsForBaseUrl(baseUrl), "preset");
  return filterModels(combined, query);
}

/** Extract the normalized selectable models list from Assistant store state. */
export function effectiveAvailableModels({ harness = null, assistantState = null } = {}) {
  const defaultModel = normalizeModelName(harness?.model || assistantState?.model || "");
  const raw = Array.isArray(harness?.models) && harness.models.length
    ? harness.models
    : (Array.isArray(assistantState?.models) && assistantState.models.length ? assistantState.models : []);
  return normalizeModelList(raw, defaultModel, { includeDefaultWhenEmpty: Boolean(defaultModel) });
}

/**
 * Resolve 3-layer models inheritance state for Settings list/summary cards
 * (mirrors backend resolveModelsList cross-base_url isolation).
 */
export function resolveLayerModelsState({
  layer = "personal", // "personal" | "project" | "global"
  ownModels = [],
  ownBaseUrl = "",
  projectAssistant = null,
  globalAssistant = null,
  effectiveAssistant = null,
  defaultModel = "",
} = {}) {
  const own = normalizeModelList(ownModels);
  const projModels = normalizeModelList(projectAssistant?.models);
  const globModels = normalizeModelList(globalAssistant?.models);
  const projBase = String(projectAssistant?.base_url || "").trim();
  const ownBase = String(ownBaseUrl || "").trim();

  if (layer === "global") {
    const active = normalizeModelList(own, defaultModel, { includeDefaultWhenEmpty: Boolean(defaultModel) });
    return {
      ownModels: own,
      inheritedModels: [],
      inheritedSource: "none",
      activeModels: active,
      activeSource: own.length ? "global" : "none",
      blockedByBaseUrl: false,
    };
  }

  if (layer === "project") {
    const blockedByBaseUrl = Boolean(ownBase && !own.length && globModels.length);
    const inheritedModels = ownBase ? [] : globModels;
    const inheritedSource = inheritedModels.length ? "global" : "none";
    const baseList = own.length ? own : inheritedModels;
    const active = normalizeModelList(baseList, defaultModel, { includeDefaultWhenEmpty: Boolean(defaultModel) });
    return {
      ownModels: own,
      inheritedModels,
      inheritedSource,
      activeModels: active,
      activeSource: own.length ? "project" : inheritedSource,
      blockedByBaseUrl,
    };
  }

  // Personal layer (inherits Project -> Global unless ownBaseUrl overrides base_url).
  let inheritedModels = [];
  let inheritedSource = "none";
  let blockedByBaseUrl = false;
  if (ownBase) {
    blockedByBaseUrl = Boolean(!own.length && (projModels.length || globModels.length));
  } else if (projModels.length) {
    inheritedModels = projModels;
    inheritedSource = "project";
  } else if (!projBase && globModels.length) {
    inheritedModels = globModels;
    inheritedSource = "global";
  } else if (!projBase && effectiveAssistant?.sources?.models && Array.isArray(effectiveAssistant.models)) {
    const effSrc = effectiveAssistant.sources.models;
    if (effSrc === "project" || effSrc === "global") {
      inheritedModels = normalizeModelList(effectiveAssistant.models);
      inheritedSource = effSrc;
    }
  }
  const baseList = own.length ? own : inheritedModels;
  const active = normalizeModelList(baseList, defaultModel, { includeDefaultWhenEmpty: Boolean(defaultModel) });
  return {
    ownModels: own,
    inheritedModels,
    inheritedSource,
    activeModels: active,
    activeSource: own.length ? "personal" : inheritedSource,
    blockedByBaseUrl,
  };
}
