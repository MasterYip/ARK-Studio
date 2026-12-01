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
  antigravity: { subscription: true, key_targets: ["GEMINI_API_KEY"], lists_models: true },
  opencode: { subscription: true, key_targets: ["ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "OPENROUTER_API_KEY", "DEEPSEEK_API_KEY", "GROQ_API_KEY"] },
  cursor: { subscription: false, key_targets: ["CURSOR_API_KEY"] },
  dsh: { subscription: false, key_targets: ["DEEPSEEK_API_KEY", "TENCENTHUB_API_KEY", "DSH_API_KEY"] },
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

/** "ChatGPT", "Claude", "API key" for a kind ("" when unknown). */
export function kindLabel(kind, t = (key) => key) {
  if (!str(kind)) return "";
  const key = `model_accounts.kind.${kind}`;
  const text = t(key);
  return text === key ? str(kind) : text;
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
    if (str(item.method) === "api_key" && keyEnv) {
      parts.push(login.key_set === false ? t("model_accounts.who.key_unset", { name: keyEnv }) : keyEnv);
    } else {
      const stored = { claude: "model_accounts.who.stored_key_claude", gemini: "model_accounts.who.stored_key_gemini", opencode: "model_accounts.who.stored_key_opencode" };
      parts.push(t(stored[str(item.harness)] || "model_accounts.who.stored_key"));
    }
    const base = str(login.base_url) || str(item.base_url);
    const provider = str(login.provider) || str(item.provider);
    parts.push(hostOf(base) || provider || t("model_accounts.who.official_api"));
    return parts.join(" · ");
  }
  const state = str(login.state);
  if (state === "signed_in") {
    const who = [str(login.email), str(login.plan), str(login.organization), str(item.harness) === "opencode" ? str(login.provider) : ""].filter(Boolean);
    return who.length ? who.join(" · ") : t("model_accounts.login.signed_in");
  }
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

/** The Run dialog's label of an account option: "Team — ChatGPT · a@b.c". */
export function accountOptionLabel(option = {}, t = (key) => key) {
  const label = str(option.label) || str(option.id);
  if (option.ready) {
    const kind = accountKind(option);
    const short = kind ? t(`model_accounts.kind_short.${kind}`) : "";
    const detail = kind === KIND_API
      ? [short, hostOf(option.base_url) || str(option.provider)]
      : [short, str(option.email)];
    const text = detail.filter(Boolean).join(" · ");
    return text ? `${label} — ${text}` : label;
  }
  const reason = str(option.reason) || "signed_out";
  return t(`model_accounts.option.${reason}`, { label });
}

/**
 * The accounts of each harness for the provider cards: the server's own
 * setup (first row) and the accounts, with which one new sessions use when
 * neither the launch nor the project names one.
 */
export function harnessGroups(data = {}) {
  const harnesses = Array.isArray(data && data.harnesses) && data.harnesses.length ? data.harnesses : HARNESSES;
  const setups = Array.isArray(data && data.default_setup) ? data.default_setup : [];
  const accounts = Array.isArray(data && data.accounts) ? data.accounts : [];
  const defaults = (data && data.server_defaults) || {};
  return harnesses.map((harness) => {
    const list = accounts.filter((item) => item && item.harness === harness);
    const wanted = str(defaults[harness]);
    const defaultId = list.some((item) => item.id === wanted) ? wanted : "";
    return { harness, setup: setups.find((item) => item && item.harness === harness) || { harness }, accounts: list, defaultId };
  });
}

/** The status of an account row: { ready, key } (key: an i18n key). */
export function accountStatus(item = {}) {
  const login = (item && item.login) || {};
  if (item && item.problem && str(item.problem.code)) {
    return { ready: false, key: `model_accounts.problem.${item.problem.code}`, problem: true };
  }
  const ready = loginReady(login);
  if (ready) return { ready, key: "model_accounts.ready" };
  const state = str(login.state);
  if (state === "key_missing") return { ready, key: "model_accounts.status.key_missing" };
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
  return [
    { value: ACCOUNT_SERVER, label: t("model_accounts.option.server"), disabled: false },
    ...list.filter((item) => item && item.id).map((item) => ({
      value: item.id, label: accountOptionLabel(item, t), disabled: !item.ready,
    })),
  ];
}

/**
 * The account the dialog starts with: what the caller asks for, else the
 * one last used here, else the project's default, else the server's own
 * setup; never an account that cannot be used now.
 */
export function initialAccount(preset = {}, { prefill = "", remembered = "" } = {}) {
  const list = Array.isArray(preset && preset.account_options) ? preset.account_options : [];
  if (!list.length) return "";
  const usable = (id) => id === ACCOUNT_SERVER || list.some((item) => item.id === id && item.ready);
  for (const candidate of [prefill, remembered, preset.default_account]) {
    const id = str(candidate);
    if (id && usable(id)) return id;
  }
  return ACCOUNT_SERVER;
}

/**
 * Other accounts a session that ran out of usage can continue with: the
 * usable accounts of its provider except the one it used.
 */
export function alternativeAccounts(session = {}, preset = {}) {
  if (!session || !session.quota_exhausted) return [];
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
  const body = { label };
  if (form.harness !== undefined) body.harness = str(form.harness);
  // "folder": a registered folder that is already set up (a sign-in or a
  // stored key); the server keeps it as a subscription folder.
  const folder = str(form.method) === "folder";
  if (form.method !== undefined) body.method = folder ? "subscription" : str(form.method);
  if (folder && !str(form.configDir)) return { error: "model_accounts.form.config_dir_required" };
  const method = folder ? "subscription" : str(form.method || form.currentMethod);
  if (method === "api_key") {
    const keyEnv = str(form.keyEnv);
    if (!ENV_NAME.test(keyEnv)) return { error: "model_accounts.form.key_env_invalid" };
    body.key_env = keyEnv;
    if (form.baseUrl !== undefined) body.base_url = str(form.baseUrl);
    if (body.base_url && !/^https?:\/\/[^\s/]+/i.test(body.base_url)) return { error: "model_accounts.form.base_url_invalid" };
    if (str(form.keyKind)) body.key_kind = str(form.keyKind);
  }
  if (form.models !== undefined) body.models = parseModels(form.models);
  const proxy = str(form.proxy);
  if (proxy && proxy.toLowerCase() !== "direct" && !/^(https?|socks5h?):\/\/[^\s/@]+\/?$/i.test(proxy)) {
    return { error: "model_accounts.form.proxy_invalid" };
  }
  if (form.proxy !== undefined) body.proxy = proxy;
  if (method === "subscription" && str(form.configDir)) body.config_dir = str(form.configDir);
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
    const name = windowLabel(w.window_minutes) || str(w.name).replace(/_/g, " ") || t("model_accounts.limits.window");
    const parts = [name];
    if (w.used_percent !== undefined && w.used_percent !== null) parts.push(t("model_accounts.limits.used", { pct: Math.round(Number(w.used_percent)) }));
    if (str(w.resets_at)) parts.push(t("model_accounts.limits.resets", { time: when(w.resets_at) }));
    out.push(parts.join(" · "));
  }
  if (str(limits.status) && str(limits.status) !== "allowed") out.push(t("model_accounts.limits.status", { status: str(limits.status).replace(/_/g, " ") }));
  return out;
}
