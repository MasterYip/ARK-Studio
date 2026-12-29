// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Account-synced per-plugin settings store (T-1066 / D-0911, VS Code Settings
// Sync model): stores only non-default overrides under `prefs.plugin_configs`
// with localStorage fallback (`ark.pluginConfigs.v1`), declarative schemas for
// official plugins, and `#/settings/plugins/<pluginId>` route helpers.
//
// Pure & DOM-free so Node's test runner can import it directly.

export const PLUGIN_CONFIGS_KEY = "ark.pluginConfigs.v1";
export const PLUGIN_CONFIG_CHANGED = "ark:plugin-config-changed";
export const PLUGIN_SETTINGS_SCOPES = Object.freeze(["user", "project"]);
export const GIT_GRAPH_PLUGIN_ID = "git-graph";
export const STICKY_NOTES_PLUGIN_ID = "sticky-notes";
export const AUTO_RESEARCH_PLUGIN_ID = "auto-research";
export const FALLBACK_CHAIN_PLUGIN_ID = "fallback-chain";

const PLUGIN_ID_RE = /^[a-z][a-z0-9-]{1,62}[a-z0-9]$/;
const CONFIG_KEY_RE = /^[A-Za-z0-9][A-Za-z0-9._-]{0,80}$/;

const PLUGIN_ID_ALIASES = Object.freeze({
  gitgraph: GIT_GRAPH_PLUGIN_ID,
});

// Declarative configuration schemas for official plugins (T-1066 / D-0911).
export const OFFICIAL_PLUGIN_SCHEMAS = Object.freeze({
  [STICKY_NOTES_PLUGIN_ID]: Object.freeze({
    titleKey: "plugins.detail.settings_title",
    properties: Object.freeze({
      refreshIntervalSec: Object.freeze({
        type: "select",
        default: 60,
        labelKey: "plugins.sticky_notes.cfg.refresh_interval",
        descriptionKey: "plugins.sticky_notes.cfg.refresh_interval_desc",
        options: Object.freeze([
          Object.freeze({ value: 30, labelKey: "plugins.sticky_notes.cfg.interval_30s" }),
          Object.freeze({ value: 60, labelKey: "plugins.sticky_notes.cfg.interval_60s" }),
          Object.freeze({ value: 300, labelKey: "plugins.sticky_notes.cfg.interval_300s" }),
          Object.freeze({ value: 0, labelKey: "plugins.sticky_notes.cfg.interval_manual" }),
        ]),
      }),
      defaultColor: Object.freeze({
        type: "enum",
        default: "neutral",
        labelKey: "plugins.sticky_notes.cfg.default_color",
        descriptionKey: "plugins.sticky_notes.cfg.default_color_desc",
        enum: Object.freeze(["neutral", "amber", "mint", "sky", "rose"]),
        optionLabelPrefix: "plugins.sticky_notes.color.",
      }),
      maxDesktopCols: Object.freeze({
        type: "select",
        default: 4,
        labelKey: "plugins.sticky_notes.cfg.max_desktop_cols",
        descriptionKey: "plugins.sticky_notes.cfg.max_desktop_cols_desc",
        options: Object.freeze([
          Object.freeze({ value: 2, label: "2" }),
          Object.freeze({ value: 3, label: "3" }),
          Object.freeze({ value: 4, label: "4" }),
        ]),
      }),
    }),
  }),
  [GIT_GRAPH_PLUGIN_ID]: Object.freeze({
    titleKey: "plugins.detail.settings_title",
    properties: Object.freeze({
      defaultCommitLimit: Object.freeze({
        type: "select",
        default: 100,
        labelKey: "plugins.git_graph.cfg.commit_limit",
        descriptionKey: "plugins.git_graph.cfg.commit_limit_desc",
        options: Object.freeze([
          Object.freeze({ value: 50, label: "50" }),
          Object.freeze({ value: 100, label: "100" }),
          Object.freeze({ value: 200, label: "200" }),
          Object.freeze({ value: 500, label: "500" }),
        ]),
      }),
      showRemoteBranches: Object.freeze({
        type: "boolean",
        default: true,
        labelKey: "plugins.git_graph.cfg.show_remotes",
        descriptionKey: "plugins.git_graph.cfg.show_remotes_desc",
      }),
    }),
  }),
  [AUTO_RESEARCH_PLUGIN_ID]: Object.freeze({
    titleKey: "plugins.detail.settings_title",
    properties: Object.freeze({
      defaultStallWindow: Object.freeze({
        type: "number",
        default: 3,
        min: 0,
        max: 999,
        step: 1,
        labelKey: "plugins.auto_research.cfg.default_stall_window",
        descriptionKey: "plugins.auto_research.cfg.default_stall_window_desc",
      }),
      defaultMaxRounds: Object.freeze({
        type: "number",
        default: 10,
        min: 1,
        max: 500,
        step: 1,
        labelKey: "plugins.auto_research.cfg.default_max_rounds",
        descriptionKey: "plugins.auto_research.cfg.default_max_rounds_desc",
      }),
      defaultMaxGPUHours: Object.freeze({
        type: "number",
        default: 8,
        min: 0.5,
        max: 1000,
        step: 0.5,
        labelKey: "plugins.auto_research.cfg.default_max_gpu_hours",
        descriptionKey: "plugins.auto_research.cfg.default_max_gpu_hours_desc",
      }),
      defaultMaxTokensM: Object.freeze({
        type: "number",
        default: 0,
        min: 0,
        max: 100000,
        step: 0.5,
        labelKey: "plugins.auto_research.cfg.default_max_tokens",
        descriptionKey: "plugins.auto_research.cfg.default_max_tokens_desc",
      }),
      defaultDelta: Object.freeze({
        type: "number",
        default: 0.005,
        min: 0,
        max: 100,
        step: 0.001,
        labelKey: "plugins.auto_research.cfg.default_delta",
        descriptionKey: "plugins.auto_research.cfg.default_delta_desc",
      }),
      defaultAutoApproveRounds: Object.freeze({
        type: "boolean",
        default: true,
        labelKey: "plugins.auto_research.cfg.default_auto_approve_rounds",
        descriptionKey: "plugins.auto_research.cfg.default_auto_approve_rounds_desc",
      }),
      defaultAllowStallAndTuning: Object.freeze({
        type: "boolean",
        default: false,
        labelKey: "plugins.auto_research.cfg.default_allow_stall_and_tuning",
        descriptionKey: "plugins.auto_research.cfg.default_allow_stall_and_tuning_desc",
      }),
      defaultAllowBudgetAndTarget: Object.freeze({
        type: "boolean",
        default: false,
        labelKey: "plugins.auto_research.cfg.default_allow_budget_and_target",
        descriptionKey: "plugins.auto_research.cfg.default_allow_budget_and_target_desc",
      }),
    }),
  }),
  [FALLBACK_CHAIN_PLUGIN_ID]: Object.freeze({
    titleKey: "plugins.detail.settings_title",
    properties: Object.freeze({
      apply_all: Object.freeze({
        type: "boolean",
        default: false,
        labelKey: "plugins.fallback_chain.cfg.apply_all",
        descriptionKey: "plugins.fallback_chain.cfg.apply_all_desc",
      }),
      trigger_quota: Object.freeze({
        type: "boolean",
        default: true,
        labelKey: "plugins.fallback_chain.cfg.trigger_quota",
        descriptionKey: "plugins.fallback_chain.cfg.trigger_quota_desc",
      }),
      trigger_error: Object.freeze({
        type: "boolean",
        default: true,
        labelKey: "plugins.fallback_chain.cfg.trigger_error",
        descriptionKey: "plugins.fallback_chain.cfg.trigger_error_desc",
      }),
      max_switches_per_hour: Object.freeze({
        type: "number",
        default: 3,
        min: 1,
        max: 20,
        step: 1,
        labelKey: "plugins.fallback_chain.cfg.max_switches",
        descriptionKey: "plugins.fallback_chain.cfg.max_switches_desc",
      }),
      resume_prompt: Object.freeze({
        type: "string",
        default: "",
        placeholderKey: "plugins.fallback_chain.cfg.resume_prompt_placeholder",
        labelKey: "plugins.fallback_chain.cfg.resume_prompt",
        descriptionKey: "plugins.fallback_chain.cfg.resume_prompt_desc",
      }),
      chain: Object.freeze({
        type: "fallback_chain",
        default: "[]",
        labelKey: "plugins.fallback_chain.cfg.chain",
        descriptionKey: "plugins.fallback_chain.cfg.chain_desc",
      }),
    }),
  }),
});

const defaultStorage = () => (typeof localStorage === "undefined" ? null : localStorage);
let changeListener = null;

export function canonicalPluginId(pluginId) {
  const id = String(pluginId || "").trim();
  return PLUGIN_ID_ALIASES[id] || id;
}

export function getOfficialPluginSchema(pluginId) {
  const id = canonicalPluginId(pluginId);
  return Object.hasOwn(OFFICIAL_PLUGIN_SCHEMAS, id) ? OFFICIAL_PLUGIN_SCHEMAS[id] : null;
}

/** Parse `#/settings/plugins/<pluginId>` and return canonical plugin id (or ""). */
export function parsePluginSettingsHash(hash = "") {
  const [path] = String(hash || "").split("?");
  const match = /^#?\/?settings\/plugins\/([^/?#]+)/.exec(path);
  if (!match) return "";
  try {
    return canonicalPluginId(decodeURIComponent(match[1]));
  } catch {
    return "";
  }
}

/** Build `#/settings/plugins` or `#/settings/plugins/<pluginId>`. */
export function pluginSettingsHash(pluginId = "") {
  const id = canonicalPluginId(pluginId);
  return id ? `#/settings/plugins/${encodeURIComponent(id)}` : "#/settings/plugins";
}

function isPlainObject(value) {
  return Boolean(value && typeof value === "object" && !Array.isArray(value));
}

function isValidScalar(value) {
  const t = typeof value;
  if (t === "boolean" || t === "string") return true;
  if (t === "number") return Number.isFinite(value);
  return false;
}

function optionValueOf(opt) {
  return isPlainObject(opt) && Object.hasOwn(opt, "value") ? opt.value : opt;
}

function clampNumeric(raw, prop, fallback) {
  if (typeof raw === "string" && !raw.trim()) return fallback;
  const n = Number(raw);
  if (!Number.isFinite(n)) return fallback;
  let out = n;
  if (Number.isFinite(Number(prop.min))) out = Math.max(Number(prop.min), out);
  if (Number.isFinite(Number(prop.max))) out = Math.min(Number(prop.max), out);
  if (prop.type === "slider" && Number.isFinite(Number(prop.step)) && Number(prop.step) > 0) {
    const step = Number(prop.step);
    const origin = Number.isFinite(Number(prop.min)) ? Number(prop.min) : 0;
    const snapped = origin + Math.round((out - origin) / step) * step;
    const decimals = Math.max(0, (String(step).split(".")[1] || "").length);
    out = Number(snapped.toFixed(decimals));
    if (Number.isFinite(Number(prop.max))) out = Math.min(Number(prop.max), out);
  }
  return Object.is(out, -0) ? 0 : out;
}

/** Normalize a value against a property schema supporting boolean/number/string/enum/select/slider. */
export function normalizeConfigPropValue(prop, raw) {
  if (!prop || typeof prop !== "object") return raw;
  const fallback = prop.default;
  if (raw === undefined || raw === null) return fallback;
  switch (prop.type) {
    case "boolean": {
      if (typeof raw === "boolean") return raw;
      if (raw === "true" || raw === "1") return true;
      if (raw === "false" || raw === "0") return false;
      return Boolean(fallback);
    }
    case "number": {
      return clampNumeric(raw, prop, typeof fallback === "number" ? fallback : 0);
    }
    case "slider": {
      const def = typeof fallback === "number" ? fallback : (Number.isFinite(Number(prop.min)) ? Number(prop.min) : 0);
      return clampNumeric(raw, prop, def);
    }
    case "select": {
      const options = Array.isArray(prop.options) ? prop.options : (Array.isArray(prop.enum) ? prop.enum : []);
      const vals = options.map(optionValueOf);
      const exact = vals.find((v) => v === raw);
      if (exact !== undefined) return exact;
      const byStr = vals.find((v) => String(v) === String(raw));
      if (byStr !== undefined) return byStr;
      return fallback !== undefined ? fallback : (vals[0] ?? "");
    }
    case "enum": {
      const list = Array.isArray(prop.enum) ? prop.enum : [];
      const s = String(raw);
      if (list.includes(s)) return s;
      return fallback !== undefined ? fallback : (list[0] ?? "");
    }
    default:
      return String(raw);
  }
}

export function isDefaultConfigValue(prop, value) {
  if (!prop || !Object.hasOwn(prop, "default") || prop.default === undefined) return false;
  return Object.is(normalizeConfigPropValue(prop, value), prop.default);
}

/** Return only valid scalar plugin override entries keyed by canonical plugin id. */
export function normalizePluginConfigsMap(raw) {
  if (!isPlainObject(raw)) return {};
  const out = {};
  for (const [rawId, entries] of Object.entries(raw)) {
    const id = canonicalPluginId(rawId);
    if (!PLUGIN_ID_RE.test(id) || !isPlainObject(entries)) continue;
    const clean = {};
    for (const [key, val] of Object.entries(entries)) {
      if (!CONFIG_KEY_RE.test(key) || !isValidScalar(val)) continue;
      clean[key] = val;
    }
    if (Object.keys(clean).length) out[id] = clean;
  }
  return out;
}

/** Extract only non-default overrides from a resolved config object (VS Code model). */
export function computeConfigOverrides(values, schema = null) {
  if (!isPlainObject(values)) return {};
  const props = isPlainObject(schema?.properties) ? schema.properties : null;
  const out = {};
  for (const [key, rawVal] of Object.entries(values)) {
    if (!CONFIG_KEY_RE.test(key) || !isValidScalar(rawVal)) continue;
    const prop = props?.[key];
    const val = prop ? normalizeConfigPropValue(prop, rawVal) : rawVal;
    if (prop && isDefaultConfigValue(prop, val)) continue;
    out[key] = val;
  }
  return out;
}

export function readAllPluginConfigs(storage = defaultStorage()) {
  try {
    const raw = storage?.getItem?.(PLUGIN_CONFIGS_KEY);
    if (!raw) return {};
    return normalizePluginConfigsMap(JSON.parse(raw));
  } catch {
    return {};
  }
}

function writeAllPluginConfigs(map, storage = defaultStorage(), { notify = true } = {}) {
  const clean = normalizePluginConfigsMap(map);
  try {
    storage?.setItem?.(PLUGIN_CONFIGS_KEY, JSON.stringify(clean));
  } catch { /* storage unavailable */ }
  if (notify) changeListener?.(clean);
  return clean;
}

/** Read non-default overrides for one plugin (`scope` hook reserved for future User vs Project). */
export function readPluginConfigOverrides(pluginId, storage = defaultStorage(), { scope = "user", projectOverrides = null } = {}) {
  const id = canonicalPluginId(pluginId);
  if (scope === "project" && isPlainObject(projectOverrides)) {
    return normalizePluginConfigsMap({ [id]: projectOverrides })[id] || {};
  }
  const all = readAllPluginConfigs(storage);
  return all[id] ? { ...all[id] } : {};
}

/** Resolve schema defaults merged with user overrides (and optional future project overrides). */
export function resolvePluginConfig(pluginId, schema = null, storage = defaultStorage(), { scope = "user", projectOverrides = null } = {}) {
  const props = isPlainObject(schema?.properties) ? schema.properties : {};
  const result = {};
  for (const [key, prop] of Object.entries(props)) {
    if (prop && Object.hasOwn(prop, "default") && prop.default !== undefined) result[key] = prop.default;
  }
  const userOverrides = readPluginConfigOverrides(pluginId, storage, { scope: "user" });
  for (const [key, val] of Object.entries(userOverrides)) {
    result[key] = props[key] ? normalizeConfigPropValue(props[key], val) : val;
  }
  if (scope === "project" && isPlainObject(projectOverrides)) {
    const scoped = normalizePluginConfigsMap({ [canonicalPluginId(pluginId)]: projectOverrides })[canonicalPluginId(pluginId)] || {};
    for (const [key, val] of Object.entries(scoped)) {
      result[key] = props[key] ? normalizeConfigPropValue(props[key], val) : val;
    }
  }
  return result;
}

export function readPluginConfigValue(pluginId, key, schema = null, storage = defaultStorage(), opts = {}) {
  const resolved = resolvePluginConfig(pluginId, schema, storage, opts);
  return key ? resolved[key] : resolved;
}

/**
 * Save a single setting value using the VS Code Settings Sync model:
 * only non-default overrides are kept; setting a value back to its schema
 * default removes the override (and removes empty plugin objects).
 */
export function writePluginConfigOverride(pluginId, key, value, schema = null, storage = defaultStorage(), { notify = true, scope = "user" } = {}) {
  const id = canonicalPluginId(pluginId);
  if (!id || !PLUGIN_ID_RE.test(id) || !CONFIG_KEY_RE.test(String(key || ""))) return null;
  const props = isPlainObject(schema?.properties) ? schema.properties : {};
  const prop = props[key] || null;
  const coerced = prop ? normalizeConfigPropValue(prop, value) : value;
  const isDefault = prop ? isDefaultConfigValue(prop, coerced) : false;

  const all = readAllPluginConfigs(storage);
  const nextForPlugin = { ...(all[id] || {}) };
  if (isDefault || coerced === undefined || coerced === null || !isValidScalar(coerced)) {
    delete nextForPlugin[key];
  } else {
    nextForPlugin[key] = coerced;
  }
  if (Object.keys(nextForPlugin).length) all[id] = nextForPlugin;
  else delete all[id];

  const allOverrides = writeAllPluginConfigs(all, storage, { notify: notify && scope === "user" });
  return {
    pluginId: id,
    key,
    value: coerced,
    isDefault,
    scope,
    overrides: allOverrides[id] ? { ...allOverrides[id] } : {},
    allOverrides,
    resolved: resolvePluginConfig(id, schema, storage, { scope }),
  };
}

/** Clear all non-default overrides for one plugin and notify account sync. */
export function resetPluginConfig(pluginId, schema = null, storage = defaultStorage(), { notify = true, scope = "user" } = {}) {
  const id = canonicalPluginId(pluginId);
  const all = readAllPluginConfigs(storage);
  const hadOverrides = Boolean(all[id] && Object.keys(all[id]).length);
  delete all[id];
  const allOverrides = writeAllPluginConfigs(all, storage, { notify: notify && scope === "user" });
  return {
    pluginId: id,
    hadOverrides,
    allOverrides,
    resolved: resolvePluginConfig(id, schema, storage, { scope }),
  };
}

/**
 * Adopt account `prefs.plugin_configs` from the server, or return the local
 * non-empty override map to upload once when the account has never stored it.
 */
export function adoptPluginConfigs(prefs, storage = defaultStorage()) {
  if (prefs && Object.hasOwn(prefs, "plugin_configs")) {
    try {
      if (prefs.plugin_configs == null) storage?.removeItem?.(PLUGIN_CONFIGS_KEY);
      else storage?.setItem?.(PLUGIN_CONFIGS_KEY, JSON.stringify(normalizePluginConfigsMap(prefs.plugin_configs)));
    } catch { /* ignore */ }
    return null;
  }
  try {
    const raw = storage?.getItem?.(PLUGIN_CONFIGS_KEY);
    if (raw) {
      const clean = normalizePluginConfigsMap(JSON.parse(raw));
      if (Object.keys(clean).length) return clean;
    }
  } catch { /* ignore */ }
  return null;
}

export function onPluginConfigsChange(fn) {
  changeListener = typeof fn === "function" ? fn : null;
}

/** Merge queued profile prefs patches so per-project/per-plugin edits never drop sibling keys within the debounce window. */
export function mergePrefsPatch(pending, patch) {
  const target = pending || {};
  for (const [k, v] of Object.entries(patch || {})) {
    if ((k === "sticky_notes" || k === "official_plugins") && isPlainObject(target[k]) && isPlainObject(v)) {
      target[k] = { ...target[k], ...v };
    } else {
      target[k] = v;
    }
  }
  return target;
}

// -------------------------------- official plugin enable states (T-1136 / D-0971)
export const OFFICIAL_PLUGINS_CHANGED = "ark:official-plugins-changed";
export const OFFICIAL_PLUGIN_KEY_PREFIX = "ark.plugins.official.";
export const OFFICIAL_PLUGIN_STATE_SPECS = Object.freeze({
  [AUTO_RESEARCH_PLUGIN_ID]: Object.freeze({ storageKey: `${OFFICIAL_PLUGIN_KEY_PREFIX}auto-research`, defaultEnabled: true }),
  [FALLBACK_CHAIN_PLUGIN_ID]: Object.freeze({ storageKey: `${OFFICIAL_PLUGIN_KEY_PREFIX}fallback-chain`, defaultEnabled: false }),
  [GIT_GRAPH_PLUGIN_ID]: Object.freeze({ storageKey: `${OFFICIAL_PLUGIN_KEY_PREFIX}git-graph`, defaultEnabled: false }),
  [STICKY_NOTES_PLUGIN_ID]: Object.freeze({ storageKey: `${OFFICIAL_PLUGIN_KEY_PREFIX}sticky-notes`, defaultEnabled: false }),
});

let officialStateListener = null;

function readOfficialStateFromStorage(spec, storage) {
  if (!spec || !storage) return Boolean(spec?.defaultEnabled);
  try {
    const raw = storage.getItem?.(spec.storageKey);
    if (spec.defaultEnabled) return raw !== "0" && raw !== "false";
    return raw === "1" || raw === "true";
  } catch {
    return Boolean(spec.defaultEnabled);
  }
}

function writeOfficialStateToStorage(spec, on, storage) {
  if (!spec || !storage) return;
  try {
    if (spec.defaultEnabled) {
      if (on) storage.removeItem?.(spec.storageKey);
      else storage.setItem?.(spec.storageKey, "0");
    } else if (on) {
      storage.setItem?.(spec.storageKey, "1");
    } else {
      storage.removeItem?.(spec.storageKey);
    }
  } catch { /* storage unavailable */ }
}

/** Read the effective enabled state of a known official optional plugin. */
export function readOfficialPluginEnabled(pluginId, storage = defaultStorage()) {
  const id = canonicalPluginId(pluginId);
  const spec = OFFICIAL_PLUGIN_STATE_SPECS[id];
  return spec ? readOfficialStateFromStorage(spec, storage) : false;
}

/** Return non-default local official plugin toggles for first-time account migration. */
export function readAllOfficialPluginStates(storage = defaultStorage()) {
  const out = {};
  for (const [id, spec] of Object.entries(OFFICIAL_PLUGIN_STATE_SPECS)) {
    const enabled = readOfficialStateFromStorage(spec, storage);
    if (enabled !== spec.defaultEnabled) out[id] = enabled;
  }
  return out;
}

/** Persist one official plugin's enabled flag locally and emit a per-plugin patch for account sync. */
export function setOfficialPluginEnabled(pluginId, on, storage = defaultStorage(), { notify = true } = {}) {
  const id = canonicalPluginId(pluginId);
  const enabled = Boolean(on);
  const spec = OFFICIAL_PLUGIN_STATE_SPECS[id];
  if (!spec || !PLUGIN_ID_RE.test(id)) return enabled;
  writeOfficialStateToStorage(spec, enabled, storage);
  if (notify) officialStateListener?.({ [id]: enabled });
  return enabled;
}

export function onOfficialPluginStateChange(fn) {
  officialStateListener = typeof fn === "function" ? fn : null;
}

/**
 * Adopt account `prefs.official_plugins` (server wins for present keys and
 * notifies live listeners only when a toggle actually changes), or return
 * non-default local toggles once when the server has never stored it.
 */
export function adoptOfficialPluginStates(prefs, storage = defaultStorage()) {
  if (prefs && Object.hasOwn(prefs, "official_plugins")) {
    const map = isPlainObject(prefs.official_plugins) ? prefs.official_plugins : {};
    const changed = {};
    for (const [id, spec] of Object.entries(OFFICIAL_PLUGIN_STATE_SPECS)) {
      if (!Object.hasOwn(map, id) || typeof map[id] !== "boolean") continue;
      const prev = readOfficialStateFromStorage(spec, storage);
      const next = map[id];
      if (prev === next) continue;
      writeOfficialStateToStorage(spec, next, storage);
      changed[id] = next;
    }
    if (Object.keys(changed).length && typeof window !== "undefined" && typeof CustomEvent === "function") {
      window.dispatchEvent(new CustomEvent(OFFICIAL_PLUGINS_CHANGED, { detail: { states: changed } }));
    }
    return null;
  }
  const local = readAllOfficialPluginStates(storage);
  return Object.keys(local).length ? local : null;
}

/**
 * Serialize account prefs writes (`PATCH /api/me`) and guard `GET /api/me`
 * refreshes against overwriting pending/in-flight local edits with stale
 * server snapshots. Pure & DOM-free for Node testing.
 */
export function createAccountPrefsSyncController({
  canPersist = () => true,
  persist = async () => null,
  fetchFresh = async () => null,
  onPersistSuccess = null,
  onPersistError = null,
  onAdopt = null,
  debounceMs = 400,
  setTimer = (fn, ms) => setTimeout(fn, ms),
  clearTimer = (id) => clearTimeout(id),
} = {}) {
  let pending = {};
  let timer = 0;
  let inFlight = null;
  let refreshing = null;
  let needsFlushAfterInFlight = false;
  let needsRefreshAfterPersist = false;
  let writeSeq = 0;

  const hasQueued = () => Object.keys(pending).length > 0;
  const hasPendingOrInFlight = () => Boolean(timer || inFlight || hasQueued());
  const safeCall = (fn, ...args) => {
    try { return Promise.resolve(fn(...args)); } catch (err) { return Promise.reject(err); }
  };

  const scheduleFlush = () => {
    clearTimer(timer);
    timer = setTimer(flush, debounceMs);
  };

  function queue(patch) {
    if (!canPersist()) return;
    writeSeq += 1;
    pending = mergePrefsPatch(pending, patch);
    scheduleFlush();
  }

  function flush() {
    if (timer) {
      clearTimer(timer);
      timer = 0;
    }
    if (!canPersist()) return Promise.resolve(false);
    if (inFlight) {
      needsFlushAfterInFlight = true;
      return inFlight;
    }
    if (!hasQueued()) {
      if (needsRefreshAfterPersist) {
        needsRefreshAfterPersist = false;
        refresh();
      }
      return Promise.resolve(true);
    }
    const patch = pending;
    pending = {};
    let failed = false;
    inFlight = safeCall(persist, patch).then(
      (data) => {
        onPersistSuccess?.(data);
        return true;
      },
      (err) => {
        failed = true;
        // Keep failed patch queued underneath newer edits so newer edits win on retry.
        pending = mergePrefsPatch(mergePrefsPatch({}, patch), pending);
        onPersistError?.(err, patch);
        return false;
      },
    ).finally(() => {
      inFlight = null;
      const shouldFlushMore = needsFlushAfterInFlight;
      needsFlushAfterInFlight = false;
      if (!failed && hasQueued()) {
        if (shouldFlushMore) flush();
        else if (!timer) scheduleFlush();
        return;
      }
      if (!failed && !timer && !hasQueued() && needsRefreshAfterPersist) {
        needsRefreshAfterPersist = false;
        refresh();
      }
    });
    return inFlight;
  }

  function refresh({ retryPending = false } = {}) {
    if (!canPersist()) return Promise.resolve(null);
    if (hasPendingOrInFlight()) {
      needsRefreshAfterPersist = true;
      if (retryPending && !timer && !inFlight && hasQueued()) {
        return flush();
      }
      return inFlight || Promise.resolve(null);
    }
    if (refreshing) return refreshing;
    const seq = writeSeq;
    refreshing = safeCall(fetchFresh).then((data) => {
      if (!data?.profile) return null;
      // Re-check after awaiting: a local edit queued mid-fetch invalidates this snapshot.
      if (hasPendingOrInFlight() || writeSeq !== seq) {
        needsRefreshAfterPersist = true;
        return null;
      }
      onAdopt?.(data.profile);
      return data.profile;
    }).catch(() => null).finally(() => {
      refreshing = null;
    });
    return refreshing;
  }

  return { queue, flush, refresh, hasPendingOrInFlight };
}

let autoRefreshState = null;

/**
 * Install foreground (`visibilitychange` / `focus` / `online`, throttled)
 * account prefs refresh and cross-tab `storage` relay for official plugin
 * enable toggles. Safe to call repeatedly; updates callbacks without
 * duplicating DOM listeners.
 */
export function installAccountPrefsAutoRefresh({
  shouldRefresh = null,
  refresh = null,
  cooldownMs = 15000,
  now = () => Date.now(),
} = {}) {
  if (!autoRefreshState) {
    const maybeRefresh = (source) => {
      if (!autoRefreshState) return;
      if (typeof document !== "undefined" && document.visibilityState !== undefined && document.visibilityState !== "visible") return;
      if (!autoRefreshState.shouldRefresh?.()) return;
      const ts = autoRefreshState.now();
      if (ts - autoRefreshState.lastPullAt < autoRefreshState.cooldownMs) return;
      autoRefreshState.lastPullAt = ts;
      autoRefreshState.refresh?.(source);
    };
    autoRefreshState = {
      shouldRefresh, refresh, cooldownMs, now, lastPullAt: now(),
      visFn: null, focusFn: null, onlineFn: null, storageFn: null,
    };
    if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
      autoRefreshState.visFn = () => maybeRefresh("visibilitychange");
      document.addEventListener("visibilitychange", autoRefreshState.visFn);
    }
    if (typeof window !== "undefined" && typeof window.addEventListener === "function") {
      autoRefreshState.focusFn = () => maybeRefresh("focus");
      autoRefreshState.onlineFn = () => maybeRefresh("online");
      autoRefreshState.storageFn = (event) => {
        const key = event?.key;
        if (key !== null && (typeof key !== "string" || !key.startsWith(OFFICIAL_PLUGIN_KEY_PREFIX))) return;
        if (typeof CustomEvent !== "function") return;
        window.dispatchEvent(new CustomEvent(OFFICIAL_PLUGINS_CHANGED, { detail: { fromStorage: true, key: key || "" } }));
      };
      window.addEventListener("focus", autoRefreshState.focusFn);
      window.addEventListener("online", autoRefreshState.onlineFn);
      window.addEventListener("storage", autoRefreshState.storageFn);
    }
  } else {
    autoRefreshState.shouldRefresh = shouldRefresh;
    autoRefreshState.refresh = refresh;
    autoRefreshState.cooldownMs = cooldownMs;
    autoRefreshState.now = now;
  }
  return () => {
    if (!autoRefreshState) return;
    if (autoRefreshState.visFn && typeof document !== "undefined") {
      document.removeEventListener?.("visibilitychange", autoRefreshState.visFn);
    }
    if (autoRefreshState.focusFn && typeof window !== "undefined") {
      window.removeEventListener?.("focus", autoRefreshState.focusFn);
    }
    if (autoRefreshState.onlineFn && typeof window !== "undefined") {
      window.removeEventListener?.("online", autoRefreshState.onlineFn);
    }
    if (autoRefreshState.storageFn && typeof window !== "undefined") {
      window.removeEventListener?.("storage", autoRefreshState.storageFn);
    }
    autoRefreshState = null;
  };
}
