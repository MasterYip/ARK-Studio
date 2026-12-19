// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Model accounts (D-0064): pure helpers for the account lists under the
// harness cards of Settings › Agent providers (model-accounts-panel.js), the Run
// dialog's account choice and the usage-limit prompt of a session.  The
// server never sends a secret: an API-key account names its variable and
// says whether the server has it; a subscription account the e-mail and
// plan its CLI recorded.
// No DOM and no imports (tests load it in a bare VM).

// Every agent with accounts (the server's `harnesses` wins when it sends one).
export const HARNESSES = ["codex", "claude", "gemini", "antigravity", "opencode", "cursor", "dsh"];
// What each harness offers when the server does not say (`harness_info`).
const DEFAULT_INFO = {
  codex: { subscription: true, key_targets: ["OPENAI_API_KEY"], base_url: true, login_modes: true, lists_models: true },
  claude: { subscription: true, key_targets: ["ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN"], base_url: true, lists_models: true },
  gemini: { subscription: true, key_targets: ["GEMINI_API_KEY"], base_url: true, lists_models: true },
  antigravity: { subscription: true, key_targets: ["GEMINI_API_KEY"], base_url: true, lists_models: true },
  opencode: { subscription: true, key_targets: ["ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "DEEPSEEK_API_KEY", "GROQ_API_KEY"] },
  cursor: { subscription: false, key_targets: ["CURSOR_API_KEY"] },
  dsh: { subscription: false, key_targets: ["DEEPSEEK_API_KEY", "TENCENTHUB_API_KEY", "DSH_API_KEY"], base_url: true, lists_models: true },
};
export const METHODS = ["subscription", "api_key"];
// The launch request's value for "the server's own setup" (no account).
export const ACCOUNT_SERVER = "server";

const str = (value) => (value === null || value === undefined ? "" : String(value)).trim();

/**
 * What a harness offers: { id, subscription, key_targets, base_url,
 * login_modes, lists_models }, from the server's `harness_info`.
 */
export function harnessInfo(data = {}, harness = "") {
  const list = Array.isArray(data && data.harness_info) ? data.harness_info : [];
  const sent = list.find((item) => item && item.id === harness);
  const base = DEFAULT_INFO[harness] || { subscription: false, key_targets: [] };
  return { id: harness, ...base, ...(sent || {}), key_targets: (sent && Array.isArray(sent.key_targets) ? sent.key_targets : base.key_targets) || [] };
}

/** "Codex" / "Claude Code" for a harness id. */
export function harnessLabel(harness, t = (key) => key) {
  const key = `model_accounts.harness.${harness}`;
  const text = t(key);
  return text === key ? str(harness) : text;
}

/** 12 345 -> "12.3k", 4 500 000 -> "4.5M". */
export function formatTokens(n) {
  const value = Number(n) || 0;
  if (value >= 1e9) return `${(value / 1e9).toFixed(1).replace(/\.0$/, "")}B`;
  if (value >= 1e6) return `${(value / 1e6).toFixed(1).replace(/\.0$/, "")}M`;
  if (value >= 1e3) return `${(value / 1e3).toFixed(1).replace(/\.0$/, "")}k`;
  return String(Math.round(value));
}

/**
 * One line on who an account (or the server's own setup) uses:
 * "Signed in as a@b.c · plus", "Not signed in", "OPENAI_API_KEY · set".
 * `login` is the server's login object; `method` the account's method
 * ("" for the server's own setup).
 */
export function loginSummary(login = {}, { t = (key) => key, method = "" } = {}) {
  const state = str(login.state);
  if (method === "api_key" || state === "key_set" || state === "key_missing") {
    const name = str(login.key_env);
    const base = str(login.base_url);
    const key = login.key_set ? "model_accounts.login.key_set" : "model_accounts.login.key_missing";
    const text = t(key, { name });
    return base ? `${text} · ${base}` : text;
  }
  if (state === "signed_in") {
    const who = str(login.email);
    const plan = str(login.plan);
    const org = str(login.organization);
    const extra = [plan, org].filter(Boolean).join(" · ");
    if (who) return t("model_accounts.login.signed_in_as", { who }) + (extra ? ` · ${extra}` : "");
    if (login.method === "api_key" || login.method === "console") return t("model_accounts.login.signed_in_key");
    return t("model_accounts.login.signed_in") + (extra ? ` · ${extra}` : "");
  }
  if (state === "expired") return t("model_accounts.login.expired");
  if (state === "unreadable") return t("model_accounts.login.unreadable");
  return t("model_accounts.login.signed_out");
}

/** Whether a login object says the account can start sessions. */
export function loginReady(login = {}) {
  if (login.ready !== undefined) return Boolean(login.ready);
  return login.state === "signed_in" || login.state === "key_set";
}

// What an account signs in with (the server's `kind`).
export const KIND_CHATGPT = "chatgpt";
export const KIND_CLAUDE = "claude_ai";
export const KIND_GOOGLE = "google";
export const KIND_OPENCODE = "opencode";
export const KIND_API = "api_key";

// The kind of an account sign-in per harness.
const SIGN_IN_KIND = { codex: KIND_CHATGPT, claude: KIND_CLAUDE, gemini: KIND_GOOGLE, antigravity: KIND_GOOGLE, opencode: KIND_OPENCODE };

/**
 * The kind of an account, the server's own setup or a Run dialog option:
 * "chatgpt", "claude_ai", "api_key" or "" (not signed in, unknown).  A
 * registered folder whose CLI uses a stored key is "api_key".
 */
export function accountKind(item = {}) {
  const login = (item && item.login) || {};
  const kind = str(item && item.kind) || str(login.kind);
  if (kind) return kind;
  const method = str(item && item.method);
  if (method === "api_key" || ["api_key", "console"].includes(str(login.method))
    || ["key_set", "key_missing"].includes(str(login.state))) return KIND_API;
  const signIn = SIGN_IN_KIND[str(item && item.harness)] || KIND_API;
  if (method === "subscription") return signIn;
  if (str(login.state) === "signed_in") return signIn;
  return "";
}

/** True for harnesses whose API-key accounts bill against Google AI Studio / Gemini API. */
export function isAIStudioHarness(harness = "") {
  const id = str(harness);
  return id === "antigravity" || id === "gemini";
}

/** Optional contextual hint key for independent quota pools in the account form. */
export function quotaPoolHintKey(harness = "", method = "") {
  if (isAIStudioHarness(harness) && str(method) === "api_key") return "model_accounts.form.ai_studio_hint";
  return "";
}

/** "ChatGPT", "Claude", "Google AI Studio", "API key" for a kind ("" when unknown). */
export function kindLabel(kind, t = (key) => key, harness = "") {
  if (!str(kind)) return "";
  if (isAIStudioHarness(harness) && kind === KIND_API) {
    const aiKey = "model_accounts.kind.ai_studio";
    const aiText = t(aiKey);
    if (aiText !== aiKey) return aiText;
  }
  if (str(harness) === "antigravity" && kind === KIND_GOOGLE) {
    const agyKey = "model_accounts.kind.antigravity_oauth";
    const agyText = t(agyKey);
    if (agyText !== agyKey) return agyText;
  }
  const key = `model_accounts.kind.${kind}`;
  const text = t(key);
  return text === key ? str(kind) : text;
}

/** T-0732: the relay host of a subscription folder that signs in with a stored key ("" otherwise). */
export function keyFolderRelay(item = {}) {
  if (str(item && item.method) !== "subscription" || accountKind(item) !== KIND_API) return "";
  return hostOf((item.login && item.login.base_url) || item.base_url);
}

/** Row label of a sign-in: "API key via relay (host)" for a key folder, else kindLabel. */
export function signInLabel(item = {}, t = (key) => key, harness = "") {
  const relay = keyFolderRelay(item);
  return relay ? t("model_accounts.kind.api_key_relay", { host: relay }) : kindLabel(accountKind(item), t, harness);
}

/** "relay.example" for "https://relay.example/v1" ("" when none). */
export function hostOf(url) {
  const match = /^[a-z][a-z0-9+.-]*:\/\/(?:[^@/?#]*@)?([^/?#]+)/i.exec(str(url));
  return match ? match[1].toLowerCase() : "";
}

/**
 * Who or what an account (or the server's own setup) uses, short:
 * "a@b.c · plus" for an account sign-in; "RELAY_KEY · relay.example" or
 * "auth.json · relay.example" for a key (never its value).
 */
export function whoLine(item = {}, t = (key) => key) {
  const login = (item && item.login) || {};
  const kind = accountKind(item);
  if (kind === KIND_API) {
    const parts = [];
    const keyEnv = str(item.key_env) || str(login.key_env);
    const keyHint = str(item.api_key_hint) || str(item.key_hint);
    if (str(item.method) === "api_key" && keyEnv) {
      parts.push(login.key_set === false ? t("model_accounts.who.key_unset", { name: keyEnv }) : keyEnv);
    } else if (keyHint) {
      parts.push(keyHint);
    } else {
      const stored = { claude: "model_accounts.who.stored_key_claude", gemini: "model_accounts.who.stored_key_gemini", opencode: "model_accounts.who.stored_key_opencode" };
      parts.push(t(stored[str(item.harness)] || "model_accounts.who.stored_key"));
    }
    const base = str(login.base_url) || str(item.base_url);
    const provider = str(login.provider) || str(item.provider);
    const defaultApi = isAIStudioHarness(item.harness)
      ? t("model_accounts.who.ai_studio_api")
      : t("model_accounts.who.official_api");
    parts.push(hostOf(base) || provider || defaultApi);
    return parts.join(" · ");
  }
  const state = str(login.state);
  if (state === "signed_in") {
    const who = [str(login.email), str(login.plan), str(login.organization), str(item.harness) === "opencode" ? str(login.provider) : ""].filter(Boolean);
    return who.length ? who.join(" · ") : (str(item.who) || t("model_accounts.login.signed_in"));
  }
  if (!state && item.signed_in) return str(item.who) || t("model_accounts.login.signed_in");
  return loginSummary(login, { t, method: str(item.method) });
}

/**
 * A problem the account hit (the server's `problem`: Google stopped the
 * individual Code Assist sign-in, a relay key of another platform):
 * { code, text, detail } or null.  `text` is the row's status.
 */
export function accountProblem(item = {}, t = (key) => key) {
  const problem = item && item.problem;
  if (!problem || !str(problem.code)) return null;
  const key = `model_accounts.problem.${problem.code}`;
  const vars = { message: str(problem.message) };
  const text = t(key) === key ? t("model_accounts.problem.other", vars) : t(key, vars);
  return { code: str(problem.code), text, detail: str(problem.message), source: str(problem.source) };
}

/** The Run dialog's label of an account option: "Team — ChatGPT · a@b.c [Personal]". */
export function accountOptionLabel(option = {}, t = (key) => key) {
  const label = str(option.label) || str(option.id);
  const scope = SCOPES.includes(str(option.scope)) ? str(option.scope) : "";
  const tag = (base) => (scope ? `${base} [${t(`model_accounts.scope_short.${scope}`)}]` : base);
  if (option.ready) {
    const kind = accountKind(option);
    const harness = str(option.harness);
    const shortKey = kind === KIND_API && isAIStudioHarness(harness)
      ? "model_accounts.kind_short.ai_studio"
      : (kind === KIND_GOOGLE && harness === "antigravity"
        ? "model_accounts.kind_short.antigravity"
        : (kind ? `model_accounts.kind_short.${kind}` : ""));
    const short = shortKey ? t(shortKey) : "";
    const detail = kind === KIND_API
      ? [short, hostOf(option.base_url) || str(option.provider)]
      : [short, str(option.email) || (harness === "opencode" ? str(option.provider) : "")];
    const coolAt = str(option.cooldown_until) ? Date.parse(option.cooldown_until) : NaN;
    const sumLabel = str(option.quota_summary && option.quota_summary.short_label);
    const badge = Number.isFinite(coolAt) && coolAt > Date.now() ? t("model_accounts.quota.badge_cooldown")
      : (sumLabel.endsWith("%") ? t("model_accounts.quota.badge_left", { pct: sumLabel }) : sumLabel);
    if (badge) detail.push(badge);
    const text = detail.filter(Boolean).join(" · ");
    return tag(text ? `${label} — ${text}` : label);
  }
  const reason = str(option.reason) || "signed_out";
  return tag(t(`model_accounts.option.${reason}`, { label }));
}

/**
 * The agents whose server sign-in (~/.codex, ~/.claude, ...) is a normal
 * account entry (modelaccounts.HostHarness): they have no "server's own
 * setup" row, the entry stands for it.
 */
export const HOST_HARNESSES = ["codex", "claude", "gemini", "antigravity", "opencode"];

/** Whether new sessions of harness may run on the server's own setup without an account. */
export const serverSetupRow = (harness) => !HOST_HARNESSES.includes(str(harness));

/** The order account scopes are listed in. */
export const SCOPES = ["server", "project", "personal"];
const scopeOf = (item = {}) => (SCOPES.includes(str(item.scope)) ? str(item.scope) : "server");

/**
 * The accounts of one harness by scope, in SCOPES order, empty scopes left
 * out: [{ scope, accounts }].  Within a scope the server's sign-in entry
 * comes first.
 */
export function scopeGroups(accounts = []) {
  const list = Array.isArray(accounts) ? accounts.filter(Boolean) : [];
  return SCOPES.map((scope) => ({
    scope,
    accounts: list.filter((item) => scopeOf(item) === scope)
      .sort((a, b) => Number(Boolean(b.host)) - Number(Boolean(a.host))),
  })).filter((group) => group.accounts.length);
}

/**
 * The accounts of each harness for the provider cards: the server's own
 * setup (agents that only take a key) and the accounts.  There is no
 * server-wide default (T-0586): sessions use the person's personal default,
 * else the project's; `hostId` is the server's sign-in entry, if any.
 */
export function harnessGroups(data = {}) {
  const harnesses = Array.isArray(data && data.harnesses) && data.harnesses.length ? data.harnesses : HARNESSES;
  const setups = Array.isArray(data && data.default_setup) ? data.default_setup : [];
  const accounts = Array.isArray(data && data.accounts) ? data.accounts : [];
  return harnesses.map((harness) => {
    const list = accounts.filter((item) => item && item.harness === harness);
    const host = list.find((item) => item.host);
    return { harness, setup: setups.find((item) => item && item.harness === harness) || { harness }, accounts: list,
      defaultId: "", hostId: host ? host.id : "", serverRow: serverSetupRow(harness) };
  });
}
/** The status of an account row: { ready, key } (key: an i18n key). */
export function accountStatus(item = {}) {
  const login = (item && item.login) || {};
  if (item && item.problem && str(item.problem.code)) {
    return { ready: false, key: `model_accounts.problem.${item.problem.code}`, problem: true };
  }
  const hasLogin = login.ready !== undefined || Boolean(str(login.state));
  const ready = hasLogin ? loginReady(login)
    : (Boolean(item && item.signed_in)
      || (str(item && item.method) === "api_key" && Boolean(item.has_api_key || str(item.api_key_hint) || str(item.key_hint))));
  if (ready) return { ready, key: "model_accounts.ready" };
  const state = str(login.state);
  if (state === "key_missing" || (!hasLogin && str(item && item.method) === "api_key")) return { ready, key: "model_accounts.status.key_missing" };
  if (state === "expired") return { ready, key: "model_accounts.login.expired" };
  if (state === "unreadable") return { ready, key: "model_accounts.login.unreadable" };
  return { ready, key: "model_accounts.login.signed_out" };
}

/**
 * The Run dialog's rows for a provider: the server's own setup first, then
 * the accounts (unusable ones disabled).  Empty when the provider has no
 * accounts (the field is hidden).
 */
export function accountChoices(preset = {}, t = (key) => key) {
  const list = Array.isArray(preset && preset.account_options) ? preset.account_options : [];
  if (!list.length) return [];
  // Agents whose server sign-in is an account entry offer no "server" choice (T-0586).
  const serverAllowed = serverSetupAllowed(preset);
  return [
    ...(serverAllowed ? [{ value: ACCOUNT_SERVER, disabled: false, label: t("model_accounts.option.server") }] : []),
    ...list.filter((item) => item && item.id).map((item) => ({
      value: item.id, label: accountOptionLabel(item, t), disabled: !item.ready,
    })),
  ];
}
/**
 * Compact label for the Settings policy default account of `preset` ("" when
 * dynamic or unknown).
 */
export function policyAccountLabel(preset = {}, t = (key) => key) {
  const list = Array.isArray(preset && preset.account_options) ? preset.account_options : [];
  const defId = str(preset && preset.default_account);
  if (defId === ACCOUNT_SERVER) return t("model_accounts.option.server");
  const found = defId ? list.find((item) => item && item.id === defId) : null;
  if (found) return str(found.label) || str(found.id);
  return "";
}

/**
 * Composer account choices: "Follow settings policy" first (value "") so
 * new/switched turns inherit the Settings strategy by default, followed by
 * explicit Server default and each configured account for manual override.
 */
export function composerAccountChoices(preset = {}, t = (key) => key) {
  const base = accountChoices(preset, t);
  if (!base.length) return [];
  const defLabel = policyAccountLabel(preset, t);
  const policyLabel = defLabel
    ? t("session.composer.account_policy_named", { label: defLabel })
    : t("session.composer.account_policy");
  return [{ value: "", label: policyLabel, disabled: false }, ...base];
}

/**
 * The account the dialog starts with: what the caller asks for, else the
 * one last used here, else the project's default, else the server's own
 * setup; never an account that cannot be used now.
 */
export function initialAccount(preset = {}, { prefill = "", remembered = "" } = {}) {
  const list = Array.isArray(preset && preset.account_options) ? preset.account_options : [];
  if (!list.length) return "";
  const serverAllowed = serverSetupAllowed(preset);
  const usable = (id) => (id === ACCOUNT_SERVER ? serverAllowed : list.some((item) => item.id === id && item.ready));
  for (const candidate of [prefill, remembered, preset.default_account]) {
    const id = str(candidate);
    if (id && usable(id)) return id;
  }
  if (serverAllowed) return ACCOUNT_SERVER;
  const first = list.find((item) => item && item.id && item.ready);
  return first ? first.id : (list.find((item) => item && item.id)?.id || "");
}

/**
 * Whether the person may start on the server's own sign-in of the preset's
 * agent without naming an account (presets' account_server_allowed; missing
 * = yes).  False for the agents whose server sign-in is an account entry.
 */
export function serverSetupAllowed(preset = {}) {
  return !(preset && preset.account_server_allowed === false);
}

/**
 * Other accounts a session that ran out of usage can continue with: the
 * usable accounts of its provider except the one it used.
 */
export function alternativeAccounts(session = {}, preset = {}) {
  if (!session || !session.quota_exhausted || session.account_switch_mode === "never") return [];
  const list = Array.isArray(preset && preset.account_options) ? preset.account_options : [];
  const current = str(session.model_account);
  return list.filter((item) => item && item.id && item.ready && item.id !== current);
}

/** Model ids from "a, b\nc" (order kept, duplicates dropped). */
export function parseModels(text = "") {
  const out = [];
  for (const part of (Array.isArray(text) ? text : String(text || "").split(/[\s,;]+/))) {
    const value = str(part);
    if (value && /^[A-Za-z0-9][A-Za-z0-9._:/@+-]{0,127}$/.test(value) && !out.includes(value)) out.push(value);
  }
  return out;
}

/**
 * The model rows of the Run dialog for an account: `base` are the agent's
 * own rows (modelOptions); an account whose relay listed models offers
 * those instead (keeping what the agent knows of the same ids), and every
 * account adds its extra models, marked "manual".  `account` is the
 * account option (account_options[i]) or null for the server's own setup.
 */
export function accountModelOptions(base = [], account = null, t = (key) => key) {
  const models = (account && account.models) || {};
  const listed = Array.isArray(models.listed) ? models.listed : [];
  const extra = Array.isArray(models.extra) ? models.extra : [];
  if (!listed.length && !extra.length) return base;
  const byId = new Map(base.map((item) => [item.id, item]));
  const out = [];
  const seen = new Set();
  const push = (row) => {
    if (!row || !row.id || seen.has(row.id)) return;
    seen.add(row.id);
    out.push(row);
  };
  if (models.replace && listed.length) {
    // The provider's default row stays first when the relay has it.
    for (const item of listed) {
      const known = byId.get(str(item.id));
      push(known ? { ...known } : { id: str(item.id), label: str(item.label) || str(item.id), source: "detected" });
    }
  } else {
    for (const item of base) push({ ...item });
  }
  const tag = t("model_accounts.models.manual_tag");
  for (const id of extra) {
    const value = str(id);
    if (!value) continue;
    if (seen.has(value)) {
      const row = out.find((item) => item.id === value);
      if (row && !String(row.label || "").includes(tag)) row.label = row.label && row.label !== value ? `${row.label} · ${tag}` : tag;
      continue;
    }
    push({ id: value, label: tag, source: "manual" });
  }
  return out;
}

/** The account option chosen in the Run dialog (null: the server's own setup). */
export function chosenAccountOption(preset = {}, id = "") {
  const list = Array.isArray(preset && preset.account_options) ? preset.account_options : [];
  return list.find((item) => item && item.id === str(id)) || null;
}

/** "12 models · relay.example" / the relay's error, for an account row. */
export function modelsLine(item = {}, t = (key) => key) {
  const info = (item && item.models_info) || {};
  const listed = Array.isArray(info.listed) ? info.listed.length : 0;
  const extra = Array.isArray(info.extra) ? info.extra.length : 0;
  const parts = [];
  if (listed) parts.push(t("model_accounts.models.listed", { n: listed }));
  if (extra) parts.push(t("model_accounts.models.extra", { n: extra }));
  if (!parts.length && info.lists && !str(info.error)) parts.push(t("model_accounts.models.not_read"));
  return { text: parts.join(" · "), error: str(info.error) };
}

/** Split "a, b\nc" into a clean list (members, projects). */
export function parseList(text = "") {
  const seen = new Set();
  const out = [];
  for (const part of String(text || "").split(/[\s,;]+/)) {
    const value = part.trim();
    if (!value || seen.has(value.toLowerCase())) continue;
    seen.add(value.toLowerCase());
    out.push(value);
  }
  return out;
}

const ENV_NAME = /^[A-Za-z_][A-Za-z0-9_]{0,63}$/;

/**
 * The request body for a new or changed account from the form values, or
 * `{ error }` (an i18n key) when something is missing.  A key value pasted
 * into the variable field is refused: only the name is sent.
 */
export function accountRequest(form = {}) {
  const label = str(form.label);
  if (!label) return { error: "model_accounts.form.label_required" };
  const sealed = str(form.secretMode) === "sealed";
  const body = { label };
  if (form.harness !== undefined) body.harness = str(form.harness);
  // "folder": a registered folder that is already set up (a sign-in or a
  // stored key); the server keeps it as a subscription folder.
  const folder = !sealed && str(form.method) === "folder";
  if (form.method !== undefined) body.method = folder ? "subscription" : str(form.method);
  if (folder && !str(form.configDir)) return { error: "model_accounts.form.config_dir_required" };
  const method = folder ? "subscription" : str(form.method || form.currentMethod);
  if (method === "api_key") {
    if (sealed) {
      const apiKey = str(form.apiKey);
      if (!form.editing && !apiKey) return { error: "personal_model_accounts.key_required" };
      if (apiKey) body.api_key = apiKey;
    } else {
      const keyEnv = str(form.keyEnv);
      if (!ENV_NAME.test(keyEnv)) return { error: "model_accounts.form.key_env_invalid" };
      body.key_env = keyEnv;
    }
    if (form.baseUrl !== undefined) body.base_url = str(form.baseUrl);
    if (body.base_url && !/^https?:\/\/[^\s/]+/i.test(body.base_url)) return { error: "model_accounts.form.base_url_invalid" };
    if (str(form.keyKind)) body.key_kind = str(form.keyKind);
  }
  if (form.models !== undefined) body.models = parseModels(form.models);
  if (form.budget !== undefined) body.budget = form.budget;
  if (form.steerHold !== undefined) body.steer_hold = Boolean(form.steerHold); // T-0733
  const proxy = str(form.proxy);
  if (proxy && proxy.toLowerCase() !== "direct" && !/^(https?|socks5h?):\/\/[^\s/@]+\/?$/i.test(proxy)) {
    return { error: "model_accounts.form.proxy_invalid" };
  }
  if (form.proxy !== undefined) body.proxy = proxy;
  if (!sealed && method === "subscription" && str(form.configDir)) body.config_dir = str(form.configDir);
  if (sealed) {
    if (form.setDefault !== undefined) body.set_default = Boolean(form.setDefault);
    return { body };
  }
  body.all_members = Boolean(form.allMembers);
  body.members = body.all_members ? [] : parseList(form.members);
  body.all_projects = Boolean(form.allProjects);
  body.projects = body.all_projects ? [] : (Array.isArray(form.projects) ? form.projects.map(str).filter(Boolean) : parseList(form.projects));
  return { body };
}

/** Who may use an account, in one line. */
export function accessSummary(account = {}, { t = (key) => key, projectName = (id) => id } = {}) {
  const members = account.all_members ? t("model_accounts.access.all_members")
    : (account.members || []).length ? (account.members || []).join(", ") : t("model_accounts.access.admins_only");
  const projects = account.all_projects ? t("model_accounts.access.all_projects")
    : (account.projects || []).length ? (account.projects || []).map(projectName).join(", ") : t("model_accounts.access.no_projects");
  return t("model_accounts.access.line", { members, projects });
}

/** "5h", "7d", "90m" for a window length in minutes ("" when unknown). */
export function windowLabel(minutes) {
  const m = Number(minutes) || 0;
  if (m <= 0) return "";
  if (m % 1440 === 0) return `${m / 1440}d`;
  if (m % 60 === 0) return `${m / 60}h`;
  return `${m}m`;
}

/**
 * The usage-limit lines of an account: one per window the CLI reported,
 * e.g. "5h · 42% used · resets 14:00".  `when(iso)` formats the reset time.
 */
export function rateLimitLines(limits, { t = (key) => key, when = (iso) => iso } = {}) {
  if (!limits || !Array.isArray(limits.windows)) return [];
  const out = [];
  for (const w of limits.windows) {
    if (!w) continue;
    const span = windowLabel(w.window_minutes);
    const name = (str(w.group) ? `${str(w.group)} ${span}`.trim() : span) || str(w.name).replace(/_/g, " ") || t("model_accounts.limits.window");
    const parts = [name];
    if (w.remaining_percent !== undefined && w.remaining_percent !== null) {
      parts.push(t("model_accounts.limits.left", { pct: Math.round(Number(w.remaining_percent)) }));
    } else if (w.used_percent !== undefined && w.used_percent !== null) parts.push(t("model_accounts.limits.used", { pct: Math.round(Number(w.used_percent)) }));
    if (str(w.resets_at)) parts.push(t("model_accounts.limits.resets", { time: when(w.resets_at) }));
    out.push(parts.join(" · "));
  }
  if (str(limits.status) && str(limits.status) !== "allowed") out.push(t("model_accounts.limits.status", { status: str(limits.status).replace(/_/g, " ") }));
  return out;
}

// Public documentation of each agent CLI.
export const PROVIDER_DOCS = {
  codex: "https://developers.openai.com/codex/cli",
  claude: "https://docs.anthropic.com/en/docs/claude-code/overview",
  gemini: "https://github.com/google-gemini/gemini-cli",
  antigravity: "https://antigravity.google/",
  opencode: "https://opencode.ai/docs/",
  cursor: "https://docs.cursor.com/en/cli/overview",
};

// ------------------------------------------------------------ switching

export const SWITCH_MODES = ["ask", "auto", "never"];
export const NEW_SESSION_PICKS = ["", "round_robin", "least_used"];

export function clampLowQuotaThreshold(value) {
  const n = Number(value);
  return Math.max(1, Math.min(50, Math.round(Number.isFinite(n) && n !== 0 ? n : 10)));
}

/**
 * The switching setting of a harness for its editor: { mode, ownMode,
 * newSessions, ownNewSessions, defaultMode, defaultNewSessions,
 * avoidLowQuota, lowQuotaThreshold, rows }
 * where rows are the candidates in order ({ id, label, excluded }); the
 * server's own setup is "server".  `serverLabel` names it.
 */
export function switchState(data = {}, harness = "", { serverLabel = "server" } = {}) {
  const sw = (data && data.switching) || {};
  const own = sw[harness] || {};
  const def = sw.default || {};
  const accounts = (Array.isArray(data && data.accounts) ? data.accounts : []).filter((a) => a && a.harness === harness);
  const label = (id) => (id === ACCOUNT_SERVER ? serverLabel : (accounts.find((a) => a.id === id) || {}).label || id);
  const excluded = new Set(Array.isArray(own.exclude) ? own.exclude : []);
  const order = [];
  const push = (id) => { if (id && !order.includes(id) && (id === ACCOUNT_SERVER || accounts.some((a) => a.id === id))) order.push(id); };
  (Array.isArray(own.candidates) ? own.candidates : []).forEach(push);
  (Array.isArray(own.order) ? own.order : []).forEach(push);
  push(ACCOUNT_SERVER);
  accounts.forEach((a) => push(a.id));
  const rawAvoid = own.avoid_low_quota !== undefined ? own.avoid_low_quota : def.avoid_low_quota;
  const rawThreshold = own.low_quota_threshold !== undefined && own.low_quota_threshold !== null && own.low_quota_threshold !== 0
    ? own.low_quota_threshold
    : def.low_quota_threshold;
  return {
    mode: str(own.effective_mode) || str(own.mode) || str(def.mode) || "ask",
    ownMode: str(own.mode),
    newSessions: str(own.effective_new_sessions) || str(own.new_sessions) || str(def.new_sessions),
    ownNewSessions: str(own.new_sessions),
    defaultMode: str(def.mode) || "ask",
    defaultNewSessions: str(def.new_sessions),
    avoidLowQuota: Boolean(rawAvoid),
    lowQuotaThreshold: clampLowQuotaThreshold(rawThreshold || 10),
    rows: order.map((id) => ({ id, label: label(id), excluded: excluded.has(id) })),
  };
}

/** A copy of `list` with the item at `from` moved to `to` (clamped). */
export function moveItem(list = [], from = 0, to = 0) {
  const out = list.slice();
  if (from < 0 || from >= out.length) return out;
  const at = Math.max(0, Math.min(out.length - 1, to));
  const [item] = out.splice(from, 1);
  out.splice(at, 0, item);
  return out;
}

/**
 * The settings request of a harness's switching from the editor: rows in
 * their order ({ id, excluded }), mode ("" = the server-wide default),
 * newSessions ("" = the default), and optional low-quota avoidance settings.
 */
export function switchRequest(harness, { mode = "", newSessions = "", rows = [], avoidLowQuota, lowQuotaThreshold } = {}) {
  const order = rows.map((r) => r.id);
  const exclude = rows.filter((r) => r.excluded).map((r) => r.id);
  const entry = { mode: str(mode), new_sessions: str(newSessions), order, exclude };
  if (avoidLowQuota !== undefined) entry.avoid_low_quota = Boolean(avoidLowQuota);
  if (Boolean(avoidLowQuota) || lowQuotaThreshold !== undefined) {
    entry.low_quota_threshold = clampLowQuotaThreshold(lowQuotaThreshold || 10);
  }
  return { switching: { [harness]: entry } };
}

/** "resets 14:00" style line while an account cools down ("" when not). */
export function cooldownLine(item = {}, { t = (key) => key, when = (iso) => iso, now = Date.now() } = {}) {
  const until = str(item && item.cooldown_until);
  if (!until) return "";
  const at = Date.parse(until);
  if (Number.isFinite(at) && at <= now) return "";
  return t("model_accounts.cooldown", { time: when(until) });
}

/**
 * The facts of a provider's details: [{ section, rows: [[label key, value]] }]
 * from the provider (GET /api/providers) and, when it has accounts, its
 * group (harnessGroups) and the accounts' payload.  Values are plain text.
 */
export function providerDetails(provider = {}, group = null, { t = (key) => key, when = (iso) => iso } = {}) {
  const caps = provider.capabilities || {};
  const auth = provider.auth || {};
  const label = (prefix, value) => {
    const v = str(value);
    if (!v) return "";
    const text = t(prefix + v);
    return text === prefix + v ? v : text;
  };
  const efforts = Array.isArray(caps.efforts) ? caps.efforts : [];
  const models = Array.isArray(caps.models) ? caps.models : [];
  const modelEfforts = caps.model_efforts && typeof caps.model_efforts === "object" ? caps.model_efforts : {};
  const cli = [
    ["providers.details.command", str(provider.command) || "—"],
    ["providers.details.version", str(provider.version) || "—"],
    ["providers.details.installed", t(provider.installed ? "common.yes" : "common.no")],
    ["providers.details.auth", [label("providers.auth.", auth.state), (Array.isArray(auth.sources) ? auth.sources : []).join(", ")].filter(Boolean).join(" · ") || "—"],
  ];
  const caps2 = [
    ["providers.details.modes", (Array.isArray(caps.permission_modes) ? caps.permission_modes : []).join(" / ") || "—"],
    ["providers.details.efforts", efforts.join(" / ") || "—"],
    ["providers.details.streaming", str(caps.streaming) || "—"],
    ["providers.details.approvals", t(caps.approval && caps.approval.supported ? "common.yes" : "common.no")],
  ];
  const options = Array.isArray(caps.model_options) ? caps.model_options.filter((o) => o && o.id) : [];
  const modelRows = options.length
    ? options.map((o) => [str(o.label) && str(o.label) !== str(o.id) ? `${str(o.id)} (${str(o.label)})` : str(o.id),
      (Array.isArray(o.efforts) && o.efforts.length ? o.efforts : efforts).join(" / ") || "—"])
    : models.map((id) => [id, (Array.isArray(modelEfforts[id]) ? modelEfforts[id] : efforts).join(" / ") || "—"]);
  const out = [
    { section: "providers.details.cli", rows: cli },
    { section: "providers.details.capabilities", rows: caps2 },
    { section: "providers.details.models", rows: modelRows, raw: true },
  ];
  if (group) {
    const accounts = [{ ...(group.setup || {}), id: ACCOUNT_SERVER, label: "" }, ...(group.accounts || [])];
    let recent = 0;
    const rows = accounts.map((item) => {
      const usage = item.usage || {};
      recent += Number(usage.recent_sessions) || 0;
      const status = accountStatus(item);
      const parts = [t(status.key), whoLine({ ...item, harness: item.harness || group.harness }, t)];
      if (usage.sessions) parts.push(t("providers.details.sessions", { n: usage.sessions }));
      if (usage.total_tokens) parts.push(`${formatTokens(usage.total_tokens)} tokens`);
      const limits = rateLimitLines(item.rate_limits, { t, when });
      if (limits.length) parts.push(limits.join(" · "));
      const cool = cooldownLine(item, { t, when });
      if (cool) parts.push(cool);
      const problem = item.problem && str(item.problem.message);
      if (problem) parts.push(t("providers.details.last_error", { message: problem }));
      const quotaError = item.quota && str(item.quota.error);
      if (quotaError) parts.push(t("providers.details.quota_error", { message: quotaError }));
      return [item.id === ACCOUNT_SERVER ? t("model_accounts.server_row") : str(item.label) || str(item.id), parts.join(" · ")];
    });
    out.push({ section: "providers.details.accounts", rows, raw: true, recent });
  }
  return out;
}

// ------------------------------------------------------------ making accounts personal (T-0586)

/** The users an owner can be chosen from, by display name. */
export function ownerChoices(data = {}) {
  const users = Array.isArray(data && data.users) ? data.users : [];
  return users.filter((u) => u && u.id)
    .map((u) => ({ value: u.id, label: u.name && u.name !== u.username ? `${u.name} (${u.username})` : (u.username || u.id) }))
    .sort((a, b) => a.label.localeCompare(b.label));
}

// ------------------------------------------------------------ 3-pool helpers (T-0590)

/** How many projects currently use this server account as their default. */
export function defaultInCount(account = {}) {
  if (!account || typeof account !== "object") return 0;
  const count = Number(account.default_in_count);
  return Number.isFinite(count) && count > 0 ? Math.floor(count) : (Array.isArray(account.default_in) ? account.default_in.length : 0);
}

/** Group accounts by harness in canonical order (dropping empty harnesses unless includeEmpty). */
export function groupAccountsByHarness(accounts = [], harnesses = HARNESSES, { includeEmpty = false } = {}) {
  const list = Array.isArray(accounts) ? accounts.filter(Boolean) : [];
  const order = Array.isArray(harnesses) && harnesses.length ? harnesses.slice() : HARNESSES.slice();
  for (const item of list) { const h = str(item.harness); if (h && !order.includes(h)) order.push(h); }
  return order.map((harness) => ({ harness, accounts: list.filter((item) => str(item.harness) === harness) }))
    .filter((group) => includeEmpty || group.accounts.length > 0);
}

/** Normalize effective_resolution (map keyed by harness OR array) into ordered entries. */
export function effectiveResolutionEntries(resolution, harnesses = HARNESSES, { projectDefaults = null, projectChoices = null } = {}) {
  if (!resolution || typeof resolution !== "object") return [];
  const byHarness = new Map();
  const order = Array.isArray(harnesses) && harnesses.length ? harnesses.slice() : HARNESSES.slice();
  const byId = new Map((Array.isArray(projectChoices) ? projectChoices : []).filter((x) => x && x.id).map((x) => [str(x.id), x]));
  const record = (harness, raw) => {
    const h = str(harness);
    if (!h || !raw || typeof raw !== "object") return;
    if (!order.includes(h)) order.push(h);
    const over = (raw.overrides && typeof raw.overrides === "object" ? raw.overrides : null)
      || (raw.project_default && typeof raw.project_default === "object" ? raw.project_default : null);
    const label = str(raw.label) || str(raw.account_label) || str(raw.name);
    const accountId = str(raw.account_id) || str(raw.id);
    const scope = str(raw.scope) || str(raw.source) || str(raw.pool);
    const reason = str(raw.reason);
    const serverEnv = !accountId && !label && reason === "server_env" && scope === "server";
    let overridesLabel = str(raw.overrides_label) || str(raw.overridden_label) || str(raw.project_default_label) || str(over && over.label);
    let overridesScope = str(raw.overrides_scope) || str(raw.overridden_scope) || str(over && over.scope) || (overridesLabel ? "project" : "");
    if (!overridesLabel && scope === "personal" && projectDefaults && str(projectDefaults[h]) && str(projectDefaults[h]) !== accountId) {
      const pid = str(projectDefaults[h]);
      const pAcc = byId.get(pid);
      overridesLabel = pid === ACCOUNT_SERVER ? ACCOUNT_SERVER : (str(pAcc && pAcc.label) || pid);
      overridesScope = pid === ACCOUNT_SERVER ? "server" : (str(pAcc && pAcc.scope) || "project");
    }
    byHarness.set(h, { harness: h, accountId, label, scope, overridesLabel, overridesScope, reason, serverEnv, configured: Boolean(accountId || label || serverEnv) });
  };
  if (Array.isArray(resolution)) for (const item of resolution) record(item && item.harness, item);
  else for (const [h, item] of Object.entries(resolution)) record(h, item);
  return order.map((h) => byHarness.get(h)).filter(Boolean);
}

/** Human-readable effective account line for one harness entry. */
export function effectiveResolutionText(entry = {}, t = (key) => key) {
  const scopeText = (scope) => { const k = `model_accounts.pool.${str(scope)}`; const v = t(k); return v === k ? str(scope) : v; };
  if (!entry || !entry.configured) return t("model_accounts.effective.none");
  const name = entry.serverEnv ? t("model_accounts.option.server") : (str(entry.label) || str(entry.accountId));
  const pool = scopeText(entry.scope || "project");
  const rawOver = str(entry.overridesLabel);
  const overName = rawOver === ACCOUNT_SERVER ? t("model_accounts.option.server") : rawOver;
  const overPool = scopeText(entry.overridesScope || "project");
  if (overName && (overName !== name || overPool !== pool)) {
    return t("model_accounts.effective.overrides", { label: name, pool, other: overName, other_pool: overPool });
  }
  return t("model_accounts.effective.active", { label: name, pool });
}
