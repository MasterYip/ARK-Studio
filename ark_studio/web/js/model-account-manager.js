// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared model-account UI primitives and 3-pool adapters (T-0590, D-0402/D-0403).
//
// Used identically across all three independent pools:
//   - Server Shared Pool  (Admin › Agent providers, scope="server",  key_env / folder / OAuth)
//   - Personal Pool       (Personal › My coding agents, scope="personal", sealed api_key / OAuth)
//   - Project-Owned Pool  (Project › Agents & AI, scope="project", sealed api_key / OAuth)
//   - Bound Server Pool   (Project › Agents & AI, read-only server rows + bind/unlink/default)

import { h, fmtDateTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api, appUrl, authenticatedUrl, projectRequest, tabProjectId } from "./api.js";
import { openModal, confirmDialog, toast } from "./components.js";
import { openContextMenu } from "./context-menu.js";
import { loadXterm, themeNow, monoFont } from "./terminal-panel.js";
import { socketUrl, exitNotice } from "./terminal-model.js";
import {
  HARNESSES, KIND_API, KIND_GOOGLE, harnessLabel, formatTokens, accountRequest, accessSummary,
  rateLimitLines, accountKind, kindLabel, signInLabel, whoLine, accountStatus, harnessInfo, accountProblem,
  modelsLine, isAIStudioHarness, quotaPoolHintKey, cooldownLine, effectiveResolutionEntries,
  effectiveResolutionText,
} from "./model-accounts-model.js";
import { quotaBar, budgetFormFields, canRefreshQuota, quotaNotReported } from "./quota-bar.js";

const LOGIN_LEAD = {
  codex: "model_accounts.login.lead_codex",
  claude: "model_accounts.login.lead_claude",
  gemini: "model_accounts.login.lead_gemini",
  opencode: "model_accounts.login.lead_opencode",
  antigravity: "model_accounts.login.lead_antigravity",
};
const SIGN_IN_LABEL = {
  codex: "model_accounts.method.sign_in_codex",
  claude: "model_accounts.method.sign_in_claude",
  gemini: "model_accounts.method.sign_in_gemini",
  opencode: "model_accounts.method.sign_in_opencode",
  antigravity: "model_accounts.method.sign_in_antigravity",
};
const KEY_PLACEHOLDER = {
  codex: "OPENAI_API_KEY",
  claude: "ANTHROPIC_API_KEY",
  gemini: "GEMINI_API_KEY",
  antigravity: "GEMINI_API_KEY",
};
const BASE_PLACEHOLDER = {
  codex: "https://…/v1",
  claude: "https://…",
  gemini: "https://generativelanguage.googleapis.com",
  antigravity: "https://generativelanguage.googleapis.com",
};

const when = (iso) => fmtDateTime(iso);
const enc = (value) => encodeURIComponent(value);

export function notifyModelAccountsChanged() {
  try { window.dispatchEvent(new CustomEvent("ark:model-accounts-changed")); } catch { /* headless */ }
}

export async function runAccountAction(action) {
  try { await action(); } catch (err) { toast(err.message, "err"); }
}

// ------------------------------------------------------------ scoped pool adapters

export function serverPoolAdapter() {
  return {
    scope: "server",
    secretMode: "env",
    create: (body) => api.createModelAccount(body),
    update: (id, body) => api.updateModelAccount(id, body),
    remove: (id) => api.modelAccountAction(id, "delete"),
    login: (id, body) => api.modelAccountAction(id, "login", body),
    loginTicket: (tid) => api.modelAccountLoginTicket(tid),
    loginKill: (tid) => api.modelAccountLoginKill(tid),
    loginWsPath: (tid) => `/api/server/model-accounts/login/${enc(tid)}/ws`,
    signout: (id) => api.modelAccountAction(id, "signout"),
    refreshModels: (id) => api.modelAccountAction(id, "models"),
    refreshQuota: (id) => api.modelAccountAction(id, "quota"),
    clearCooldown: (harness, id) => api.saveModelAccountSettings({ clear_cooldown: { harness, id } }),
  };
}

export function personalPoolAdapter(getProjectId = () => tabProjectId()) {
  const base = "/api/personal/model-accounts";
  const req = (path, opts) => projectRequest("", path, opts);
  return {
    scope: "personal",
    secretMode: "sealed",
    list: () => {
      const pid = typeof getProjectId === "function" ? getProjectId() : getProjectId;
      const query = pid ? `?project=${enc(pid)}` : "";
      return req(`${base}${query}`, { noCache: true });
    },
    saveSettings: (body) => req(base, { method: "PATCH", body, write: false }),
    create: (body) => req(base, { method: "POST", body, write: false }),
    update: (id, body) => req(`${base}/${enc(id)}`, { method: "PATCH", body, write: false }),
    remove: (id) => req(`${base}/${enc(id)}`, { method: "DELETE", write: false }),
    login: (id, body) => req(`${base}/${enc(id)}/login`, { method: "POST", body, write: false }),
    loginTicket: (tid) => req(`${base}/login/${enc(tid)}/ticket`, { method: "POST", body: {}, write: false }),
    loginKill: (tid) => req(`${base}/login/${enc(tid)}/kill`, { method: "POST", body: {}, write: false }),
    loginWsPath: (tid) => `${base}/login/${enc(tid)}/ws`,
    signout: (id) => req(`${base}/${enc(id)}/signout`, { method: "POST", body: {}, write: false }),
    refreshModels: (id) => req(`${base}/${enc(id)}/models`, { method: "POST", body: {}, write: false }),
    refreshQuota: (id) => req(`${base}/${enc(id)}/quota`, { method: "POST", body: {}, write: false }),
  };
}

export function projectOwnedPoolAdapter() {
  const base = "/api/project/model-accounts";
  const req = (path, opts) => projectRequest(tabProjectId(), path, opts);
  return {
    scope: "project",
    secretMode: "sealed",
    create: (body) => req(`${base}/owned`, { method: "POST", body, write: false }),
    update: (id, body) => req(`${base}/owned/${enc(id)}`, { method: "POST", body, write: false }),
    remove: (id) => req(`${base}/owned/${enc(id)}/delete`, { method: "POST", body: {}, write: false }),
    login: (id, body) => req(`${base}/owned/${enc(id)}/login`, { method: "POST", body, write: false }),
    loginTicket: (tid) => req(`${base}/login/${enc(tid)}/ticket`, { method: "POST", body: {}, write: false }),
    loginKill: (tid) => req(`${base}/login/${enc(tid)}/kill`, { method: "POST", body: {}, write: false }),
    loginWsPath: (tid) => `${base}/login/${enc(tid)}/ws`,
    signout: (id) => req(`${base}/owned/${enc(id)}/signout`, { method: "POST", body: {}, write: false }),
    refreshModels: (id) => req(`${base}/owned/${enc(id)}/models`, { method: "POST", body: {}, write: false }),
    refreshQuota: (id) => req(`${base}/owned/${enc(id)}/quota`, { method: "POST", body: {}, write: false }),
  };
}

// ------------------------------------------------------------ row badges & chrome

/**
 * A ⋯ button and the row's right-click menu, both opening `items()`
 * (context-menu.js items: id, label, icon, disabled, danger, title, onClick).
 */
export function menuButton(items, { label = t("model_accounts.more"), attrs = {} } = {}) {
  const open = (x, y, anchor) => openContextMenu({ x, y, items: items(), className: "account-menu", returnFocus: anchor });
  const button = h("button", {
    class: "btn sm ghost account-more", type: "button", title: label, "aria-label": label,
    "aria-haspopup": "menu", ...attrs, onclick: (event) => {
      event.stopPropagation();
      const r = event.currentTarget.getBoundingClientRect();
      open(r.left, r.bottom + 4, event.currentTarget);
    },
  }, icon("more", "sm"));
  const attach = (el) => {
    el.addEventListener("contextmenu", (event) => {
      if (event.target.closest("input, textarea, select, a")) return;
      event.preventDefault();
      event.stopPropagation();
      open(event.clientX, event.clientY, button);
    });
    return el;
  };
  return { button, attach };
}

export function limitsLine(limits) {
  const lines = rateLimitLines(limits, { t, when });
  if (!lines.length) return null;
  return h("span", {
    class: "account-limits", "data-model-account-limits": "",
    title: t("model_accounts.limits.title", { time: limits.at ? when(limits.at) : "" }),
  },
  icon("clock", "sm"), h("span", null, lines.join(" · ")),
  limits.live_stream ? h("span", { class: "quota-live-badge", "data-quota-live-stream": "" }, t("model_accounts.limits.live")) : null);
}

export function kindChip(kind, harness = "", account = null) {
  const text = account ? signInLabel(account, t, harness) : kindLabel(kind, t, harness);
  if (!text) return null;
  const extra = isAIStudioHarness(harness) && kind === KIND_API
    ? " ai-studio"
    : (harness === "antigravity" && kind === KIND_GOOGLE ? " antigravity-oauth" : "");
  return h("span", { class: `account-kind ${kind}${extra}`, "data-account-kind": kind }, text);
}

export function defaultBadge(on, { title = t("model_accounts.default_badge_title"), label = t("model_accounts.default_badge") } = {}) {
  return on ? h("span", { class: "account-default", "data-account-default": "", title },
    icon("check", "sm"), label) : null;
}

/** Read-only badge shown on Server accounts used as a default in N projects (D-0402). */
export function defaultInCountBadge(count) {
  const n = Number(count) || 0;
  if (n <= 0) return null;
  const key = n === 1 ? "model_accounts.default_in_count_one" : "model_accounts.default_in_count";
  return h("span", {
    class: "account-default project account-default-count",
    "data-account-default-in-count": String(n),
    title: t("model_accounts.default_in_count_title", { n }),
  }, icon("folder", "sm"), t(key, { n }));
}

export function scopeBadge(scope) {
  if (!scope) return null;
  const key = `model_accounts.pool.${scope}`;
  const label = t(key);
  return h("span", { class: `pill account-scope-chip ${scope}`, "data-account-pool": scope }, label === key ? scope : label);
}

export function cooldownMeta(item) {
  const text = cooldownLine(item, { t, when });
  return text ? h("span", { class: "warn", "data-model-account-cooldown": "" }, icon("clock", "sm"), text) : null;
}

export function quotaError(item) {
  // T-0740: a relay that reports no quota shows only the not-reported line (error in its title); auth errors stay.
  if (quotaNotReported(item) && item.quota?.probe_state !== "auth_error") return null;
  const message = item && item.quota && item.quota.error;
  return message ? h("span", { class: "warn", "data-model-account-quota-error": "", title: message },
    t("model_accounts.quota.error", { message })) : null;
}

export function problemLine(problem) {
  if (!problem) return null;
  return h("div", { class: "account-row-problem", "data-model-account-problem": problem.code, title: problem.detail },
    icon("alert", "sm"), h("span", null, problem.detail || problem.text));
}

export function accountRowShell({ id, ready, statusText, title, who, meta, actions, kind, problem = null, menu = null, attrs = {} }) {
  const row = h("div", {
    class: `account-row ${ready ? "ready" : "unauthenticated"}${problem ? " problem" : ""}`,
    "data-model-account": id, ...attrs,
  },
  h("span", { class: `provider-dot ${ready ? "ready" : "unauthenticated"}` }),
  h("div", { class: "account-row-main" },
    h("div", { class: "account-row-title" }, ...title.filter(Boolean)),
    h("div", { class: "account-row-who", "data-model-account-login-line": "", "data-kind": kind || "" }, who),
    problemLine(problem),
    meta.filter(Boolean).length ? h("div", { class: "provider-meta account-row-meta" }, meta.filter(Boolean)) : null),
  h("div", { class: "account-row-side" },
    h("span", { class: `pill ${problem ? "err" : ready ? "ok" : "warn"}`, "data-model-account-status": "", title: problem?.detail || "" }, statusText),
    menu ? menu.button : null),
  actions.filter(Boolean).length ? h("div", { class: "account-row-actions" }, actions.filter(Boolean)) : null);
  return menu ? menu.attach(row) : row;
}

// ------------------------------------------------------------ login terminal

/**
 * Shared xterm.js OAuth sign-in modal for Server, Personal, and Project-owned accounts.
 * Handles both server shape (`{ terminal: { id }, url, ticket }`) and pinned
 * personal/project shape (`{ ok, id, command, ticket, ws_path }`).
 */
export function openLoginDialog(account, onDone, { adapter = serverPoolAdapter() } = {}) {
  const host = h("div", { class: "model-account-term", "data-model-account-term": account.id });
  const note = h("p", { class: "settings-lead" }, t(LOGIN_LEAD[account.harness] || "model_accounts.login.lead_claude"));
  const modeSelect = h("select", { class: "select", "aria-label": t("model_accounts.login.mode") },
    h("option", { value: "device" }, t("model_accounts.login.mode_device")),
    h("option", { value: "browser" }, t("model_accounts.login.mode_browser")));
  const modeField = account.harness === "codex"
    ? h("div", { class: "field" }, h("label", null, t("model_accounts.login.mode")), modeSelect,
      h("div", { class: "session-hint" }, t("model_accounts.login.mode_hint")))
    : null;
  const status = h("div", { class: "session-hint", "data-model-account-login-status": "" });
  let terminalId = "";
  let socket = null;
  let term = null;
  let started = false;

  const stop = () => {
    try { socket?.close(); } catch { /* already closed */ }
    socket = null;
    if (terminalId && adapter.loginKill) adapter.loginKill(terminalId).catch(() => {});
    term?.dispose();
    term = null;
  };

  const start = async () => {
    if (started) return false;
    started = true;
    startAction._btn && (startAction._btn.disabled = true);
    status.textContent = t("model_accounts.login.starting");
    status.classList.remove("danger");
    try {
      const lib = await loadXterm();
      term = new lib.Terminal({
        cursorBlink: true, fontFamily: monoFont(), fontSize: 13, scrollback: 2000,
        theme: themeNow(), convertEol: false,
      });
      const fit = new lib.FitAddon();
      term.loadAddon(fit);
      term.loadAddon(new lib.WebLinksAddon((event, uri) => { event.preventDefault?.(); window.open(uri, "_blank", "noopener,noreferrer"); }));
      term.open(host);
      try { fit.fit(); } catch { /* not laid out yet */ }
      const data = await adapter.login(account.id, { mode: modeSelect.value, cols: term.cols || 100, rows: term.rows || 24 });
      terminalId = data.terminal?.id || data.id || "";
      const wsPath = data.url || data.ws_path || (terminalId && adapter.loginWsPath ? adapter.loginWsPath(terminalId) : "");
      const url = socketUrl(authenticatedUrl(appUrl(String(wsPath).replace(/^\//, ""))), data.ticket, 0);
      socket = new WebSocket(url);
      socket.binaryType = "arraybuffer";
      const encoder = new TextEncoder();
      term.onData((text) => { if (socket?.readyState === WebSocket.OPEN) socket.send(encoder.encode(text)); });
      term.onResize(({ cols, rows }) => {
        if (socket?.readyState === WebSocket.OPEN) socket.send(JSON.stringify({ type: "resize", cols, rows }));
      });
      socket.onmessage = (event) => {
        if (typeof event.data !== "string") { term?.write(new Uint8Array(event.data)); return; }
        let message;
        try { message = JSON.parse(event.data); } catch { return; }
        if (message.type === "hello") {
          status.textContent = t("model_accounts.login.running");
          try { fit.fit(); } catch { /* ignore */ }
          socket.send(JSON.stringify({ type: "resize", cols: term.cols, rows: term.rows }));
          term.focus();
        } else if (message.type === "exit") {
          term?.write(`\r\n\x1b[2m${exitNotice(message.code, message.reason, t)}\x1b[0m\r\n`);
          status.textContent = t("model_accounts.login.finished");
          onDone?.();
        }
      };
      socket.onclose = () => {
        if (status.textContent === t("model_accounts.login.running")) status.textContent = t("model_accounts.login.closed");
      };
    } catch (err) {
      started = false;
      if (startAction._btn) startAction._btn.disabled = false;
      status.textContent = err.message;
      status.classList.add("danger");
    }
    return false;
  };

  const startAction = { label: t("model_accounts.login.start"), primary: true, close: false, onClick: start };
  openModal({
    title: t("model_accounts.login.title", { label: account.label }),
    wide: true,
    dismissable: false,
    body: h("div", { class: "model-account-login" }, note, modeField, host, status),
    actions: [{ label: t("action.close"), ghost: true }, startAction],
    onClose: () => { stop(); onDone?.(); },
  });
}

// ------------------------------------------------------------ add / edit form

/**
 * Shared Add/Edit modal for all three pools:
 *   - secretMode="env"    (Server): subscription | folder | api_key (key_env) + access filters
 *   - secretMode="sealed" (Personal / Project-owned): subscription | api_key (encrypted secret) + set_default
 */
export function openAccountForm(data = {}, account = null, onSaved = null, {
  harness: fixedHarness = "",
  adapter = serverPoolAdapter(),
  title = "",
  showDefaultToggle = adapter.secretMode === "sealed",
  defaultChecked = account ? Boolean(account.is_default) : true,
  defaultLabel = "",
  subtitle = "",
} = {}) {
  const editing = Boolean(account);
  const sealed = adapter.secretMode === "sealed";
  const local = data.mode === "local";
  const harnesses = Array.isArray(data.harnesses) && data.harnesses.length ? data.harnesses : HARNESSES;
  const label = h("input", {
    class: "input", maxlength: "60", value: account?.label || "",
    placeholder: t(sealed ? "personal_model_accounts.label_placeholder" : "model_accounts.form.label_placeholder"),
    "data-model-account-label": "",
  });
  const harness = h("select", { class: "select", disabled: editing || Boolean(fixedHarness), "data-model-account-harness": "" },
    ...harnesses.map((id) => h("option", { value: id }, harnessLabel(id, t))));
  harness.value = account?.harness || fixedHarness || harnesses[0];
  const info = () => harnessInfo(data, harness.value);

  const signInOption = h("option", { value: "subscription" });
  const folderOption = sealed ? null : h("option", { value: "folder" }, t("model_accounts.method.folder"));
  const apiKeyOption = h("option", { value: "api_key" }, t(sealed ? "model_accounts.method.api_key_sealed" : "model_accounts.method.api_key_env"));
  const method = h("select", { class: "select", disabled: editing, "data-model-account-method": "" },
    signInOption, folderOption, apiKeyOption);
  method.value = account
    ? (!sealed && account.config_dir ? "folder" : (account.method || "api_key"))
    : (info().subscription ? "subscription" : "api_key");

  const keyHint = account?.api_key_hint || account?.key_hint || "";
  const apiKeyInput = h("input", {
    class: "input mono", type: "password", autocomplete: "new-password", spellcheck: "false",
    placeholder: keyHint ? t("personal_model_accounts.key_keep_hint", { hint: keyHint }) : t("personal_model_accounts.key_placeholder"),
    "data-model-account-api-key": "",
  });
  const keyEnv = h("input", {
    class: "input mono", value: account?.key_env || "", placeholder: "OPENAI_API_KEY",
    autocomplete: "off", spellcheck: "false", "data-model-account-key-env": "",
  });
  const baseUrl = h("input", {
    class: "input mono", value: account?.base_url || "", placeholder: "https://…/v1",
    autocomplete: "off", spellcheck: "false", "data-model-account-base-url": "",
  });
  const keyKind = h("select", { class: "select", "data-model-account-key-kind": "" });
  const keyKindHint = h("div", { class: "session-hint" });
  const keyKindField = h("div", { class: "field" }, h("label", null, t("model_accounts.form.key_kind")), keyKind, keyKindHint);
  const baseUrlField = h("div", { class: "field" }, h("label", null, t("model_accounts.form.base_url")), baseUrl,
    h("div", { class: "session-hint" }, t("model_accounts.form.base_url_hint")));
  const poolNoteText = h("span", null);
  const poolNote = h("div", { class: "model-account-pool-note field full", hidden: true, "data-ai-studio-note": "" },
    icon("spark", "sm"), poolNoteText);
  const secretField = sealed
    ? h("div", { class: "field" }, h("label", null, t("personal_model_accounts.api_key")), apiKeyInput,
      h("div", { class: "session-hint" }, t("model_accounts.form.api_key_sealed_hint")))
    : h("div", { class: "field" }, h("label", null, t("model_accounts.form.key_env")), keyEnv,
      h("div", { class: "session-hint" }, t("model_accounts.form.key_env_hint")));
  const apiFields = h("div", { class: "launch-form" }, poolNote, secretField, baseUrlField, keyKindField);

  const models = h("textarea", {
    class: "textarea mono", style: { minHeight: "54px" }, spellcheck: "false",
    placeholder: t("model_accounts.form.models_placeholder"), "data-model-account-models": "",
  });
  models.value = (account?.models || []).join("\n");
  const modelsField = h("div", { class: "field full" }, h("label", null, t("model_accounts.form.models")), models,
    h("div", { class: "session-hint" }, t("model_accounts.form.models_hint")));

  const fillKeyKinds = () => {
    const targets = info().key_targets || [];
    const wanted = keyKind.value || account?.key_kind || "";
    if (harness.value === "claude") {
      keyKind.replaceChildren(
        h("option", { value: "api_key" }, "ANTHROPIC_API_KEY"), // i18n-ignore: variable name
        h("option", { value: "auth_token" }, "ANTHROPIC_AUTH_TOKEN")); // i18n-ignore: variable name
      keyKind.value = wanted === "auth_token" ? "auth_token" : "api_key";
      keyKindHint.textContent = t("model_accounts.form.key_kind_hint");
    } else {
      keyKind.replaceChildren(...targets.map((name) => h("option", { value: name }, name)));
      keyKind.value = targets.includes(wanted) ? wanted : (targets[0] || "");
      keyKindHint.textContent = t(sealed ? "model_accounts.form.key_target_sealed_hint" : "model_accounts.form.key_target_hint");
    }
    keyKindField.hidden = harness.value !== "claude" && targets.length < 2;
  };

  const subHint = h("div", { class: "session-hint" });
  const configDir = sealed ? null : h("input", {
    class: "input mono", value: account?.config_dir || "", disabled: editing,
    placeholder: t("model_accounts.form.config_dir_placeholder"), autocomplete: "off", spellcheck: "false",
    "data-model-account-dir": "",
  });
  const configDirField = sealed ? null : h("div", { class: "field full" }, h("label", null, t("model_accounts.form.config_dir")), configDir,
    h("div", { class: "session-hint" }, t("model_accounts.form.config_dir_hint", { home: data.home || "~" })));
  const proxy = h("input", {
    class: "input mono", value: account?.proxy || "", autocomplete: "off", spellcheck: "false",
    placeholder: data.proxy ? t("model_accounts.form.proxy_inherit", { proxy: data.proxy }) : "http://host:port",
    "data-model-account-proxy": "",
  });
  const proxyField = h("div", { class: "field full" }, h("label", null, t("model_accounts.form.proxy")), proxy,
    h("div", { class: "session-hint" }, t("model_accounts.form.proxy_hint")));
  const budgetFields = budgetFormFields(account);
  // T-0733: hold the person's steers for the next turn ("Send now" bypasses it).
  const steerHold = h("input", { type: "checkbox", checked: Boolean(account?.steer_hold), "data-model-account-steer-hold": "" });
  const steerHoldField = h("div", { class: "field full" }, h("label", { class: "check" }, steerHold, h("span", null, t("model_accounts.form.steer_hold"))),
    h("div", { class: "session-hint" }, t("model_accounts.form.steer_hold_hint")));

  const sync = () => {
    const spec = info();
    signInOption.textContent = t(SIGN_IN_LABEL[harness.value] || "model_accounts.method.sign_in_codex");
    apiKeyOption.textContent = isAIStudioHarness(harness.value)
      ? t("model_accounts.method.api_key_ai_studio")
      : t(sealed ? "model_accounts.method.api_key_sealed" : "model_accounts.method.api_key_env");
    signInOption.hidden = !spec.subscription;
    signInOption.disabled = !spec.subscription;
    if (folderOption) {
      folderOption.hidden = !spec.subscription;
      folderOption.disabled = !spec.subscription;
    }
    if (!spec.subscription && method.value !== "api_key") method.value = "api_key";
    const usesKey = method.value === "api_key";
    apiFields.hidden = !usesKey;
    const poolKey = quotaPoolHintKey(harness.value, method.value);
    poolNote.hidden = !poolKey;
    if (poolKey) poolNoteText.textContent = t(poolKey);
    subHint.hidden = usesKey;
    const subKey = `model_accounts.form.subscription_hint_${harness.value}`;
    subHint.textContent = method.value === "folder" ? t("model_accounts.form.folder_hint")
      : (t(subKey) === subKey ? t("model_accounts.form.subscription_hint") : t(subKey));
    if (configDirField) configDirField.hidden = method.value !== "folder";
    baseUrlField.hidden = !spec.base_url;
    baseUrl.placeholder = BASE_PLACEHOLDER[harness.value] || "https://…";
    fillKeyKinds();
    keyEnv.placeholder = KEY_PLACEHOLDER[harness.value] || (spec.key_targets || [])[0] || "API_KEY";
  };
  harness.addEventListener("change", () => { keyKind.value = ""; sync(); });
  method.addEventListener("change", sync);
  sync();

  const defaultBox = showDefaultToggle ? h("input", { type: "checkbox", checked: Boolean(defaultChecked), "data-model-account-set-default": "" }) : null;
  const defaultField = defaultBox
    ? h("label", { class: "check field full" }, defaultBox,
      h("span", null, defaultLabel || t(adapter.scope === "project" ? "model_accounts.project_owned.set_default" : "personal_model_accounts.set_default")))
    : null;

  let access = null;
  let allMembers = null;
  let members = null;
  let allProjects = null;
  let projectBoxes = [];
  if (!sealed && !local) {
    allMembers = h("input", { type: "checkbox", checked: account ? Boolean(account.all_members) : true });
    members = h("textarea", { class: "textarea", style: { minHeight: "54px" }, placeholder: t("model_accounts.form.members_placeholder") });
    members.value = (account?.members || []).join(", ");
    const memberList = h("datalist", { id: `ma-members-${Date.now()}` }, (data.members || []).map((name) => h("option", { value: name })));
    allProjects = h("input", { type: "checkbox", checked: account ? Boolean(account.all_projects) : true });
    const chosen = new Set(account?.projects || []);
    projectBoxes = (data.projects || []).map((p) => {
      const box = h("input", { type: "checkbox", value: p.id, checked: chosen.has(p.id) });
      return h("label", { class: "check" }, box, h("span", null, p.name || p.id));
    });
    const projectsHost = h("div", { class: "model-account-projects" }, projectBoxes.length ? projectBoxes
      : h("div", { class: "muted" }, t("model_accounts.form.no_projects")));
    const syncAccess = () => {
      members.hidden = allMembers.checked;
      projectsHost.hidden = allProjects.checked;
    };
    allMembers.addEventListener("change", syncAccess);
    allProjects.addEventListener("change", syncAccess);
    syncAccess();
    access = h("div", { class: "launch-form" },
      h("div", { class: "field full" }, h("label", null, t("model_accounts.form.members")),
        h("label", { class: "check" }, allMembers, h("span", null, t("model_accounts.access.all_members"))), members, memberList,
        h("div", { class: "session-hint" }, t("model_accounts.form.members_hint"))),
      h("div", { class: "field full" }, h("label", null, t("model_accounts.form.projects")),
        h("label", { class: "check" }, allProjects, h("span", null, t("model_accounts.access.all_projects"))), projectsHost));
  }

  const error = h("div", { class: "session-hint danger" });
  const modalTitle = title || (editing ? t("model_accounts.form.edit_title", { label: account.label }) : t("model_accounts.form.add_title"));
  const formLead = subtitle || (sealed ? t("model_accounts.pools_independent_hint") : "");

  openModal({
    title: modalTitle,
    wide: true,
    body: h("div", { class: "model-account-form" },
      formLead ? h("p", { class: "settings-lead" }, formLead) : null,
      h("div", { class: "launch-form" },
        h("div", { class: "field" }, h("label", null, t("model_accounts.form.label")), label),
        h("div", { class: "field" }, h("label", null, t("model_accounts.form.harness")), harness),
        h("div", { class: "field" }, h("label", null, t("model_accounts.form.method")), method, subHint)),
      apiFields,
      h("div", { class: "launch-form" }, configDirField, proxyField, modelsField, defaultField),
      budgetFields.el,
      h("div", { class: "launch-form" }, steerHoldField),
      access,
      error),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: editing ? t("action.save") : t("model_accounts.add"),
        primary: true,
        onClick: async () => {
          const budgetRes = budgetFields.read();
          if (budgetRes.error) { error.textContent = t(budgetRes.error); return false; }
          const projects = projectBoxes.map((node) => node.querySelector("input")).filter((box) => box.checked).map((box) => box.value);
          const result = accountRequest({
            secretMode: adapter.secretMode,
            editing,
            label: label.value,
            harness: editing ? undefined : harness.value,
            method: editing ? undefined : method.value,
            currentMethod: method.value === "folder" ? "subscription" : method.value,
            apiKey: sealed ? apiKeyInput.value : "",
            keyEnv: sealed ? "" : keyEnv.value,
            baseUrl: info().base_url ? baseUrl.value : "",
            keyKind: keyKindField.hidden ? "" : keyKind.value,
            configDir: editing || !configDir ? "" : configDir.value,
            proxy: proxy.value,
            models: models.value,
            budget: budgetRes.budget,
            steerHold: steerHold.checked,
            setDefault: defaultBox ? defaultBox.checked : undefined,
            allMembers: local || !allMembers || allMembers.checked,
            members: members ? members.value : "",
            allProjects: local || !allProjects || allProjects.checked,
            projects,
          });
          if (result.error) { error.textContent = t(result.error); return false; }
          try {
            const out = editing ? await adapter.update(account.id, result.body) : await adapter.create(result.body);
            toast(t(editing ? "model_accounts.saved" : "model_accounts.added"), "ok");
            notifyModelAccountsChanged();
            onSaved?.(out);
            return true;
          } catch (err) {
            error.textContent = err.message;
            return false;
          }
        },
      },
    ],
  });
}

// ------------------------------------------------------------ shared account row

/**
 * Unified AccountRow used identically across Server, Personal, Bound Server,
 * and Project-Owned pools.
 */
export function accountRow(data = {}, account = {}, reload = () => {}, {
  adapter = serverPoolAdapter(),
  harness = account.harness || "",
  isDefault = false,
  defaultTitle = t("model_accounts.default_badge_title"),
  defaultInCount = 0,
  extraBadges = [],
  extraMenuItems = [],
  extraActions = [],
  canEdit = true,
  readOnly = false,
  showAccess = false,
  details = null,
  onSetDefault = null,
  onUnlink = null,
  editOptions = {},
  rowAttrs = {},
} = {}) {
  const login = account.login || {};
  const status = accountStatus(account);
  const kind = accountKind(account);
  const usage = account.usage || null;
  const projectName = (id) => (data.projects || []).find((p) => p.id === id)?.name || id;
  const signs = account.method === "subscription" && kind !== KIND_API && !account.host;
  const noSignTitle = account.host ? t("model_accounts.server_login_hint") : t("model_accounts.key_no_login");
  const modelsInfo = account.models_info || {};
  const canListModels = Boolean(modelsInfo.lists)
    || (adapter.scope !== "server" && account.method === "api_key" && Boolean(harnessInfo(data, harness).lists_models));

  const login_ = () => openLoginDialog(account, () => reload(), { adapter });
  const remove = async () => {
    const ok = await confirmDialog(t("model_accounts.remove_confirm", { label: account.label }),
      { title: t("model_accounts.remove"), confirmLabel: t("model_accounts.remove"), danger: true });
    if (!ok) return;
    runAccountAction(async () => {
      const out = await adapter.remove(account.id);
      notifyModelAccountsChanged();
      reload(out);
    });
  };
  const signout = async () => {
    const ok = await confirmDialog(t("model_accounts.signout_confirm", { label: account.label }),
      { title: t("model_accounts.signout"), confirmLabel: t("model_accounts.signout"), danger: true });
    if (!ok) return;
    runAccountAction(async () => {
      const out = await adapter.signout(account.id);
      notifyModelAccountsChanged();
      reload(out);
    });
  };

  const buildMenuItems = () => {
    const list = [];
    if (canEdit && onSetDefault) {
      list.push({
        id: "set-default", icon: "check",
        label: t(isDefault ? "model_accounts.unset_default" : "model_accounts.make_default"),
        onClick: () => runAccountAction(() => onSetDefault(!isDefault)),
      });
    }
    if (canEdit && !readOnly) {
      if (list.length) list.push({ separator: true });
      list.push({
        id: "edit", icon: "edit", label: t("action.edit"),
        onClick: () => openAccountForm(data, account, reload, { adapter, harness, ...editOptions }),
      });
      for (const item of extraMenuItems) if (item) list.push(item);
      list.push({
        id: "login", icon: "terminal",
        label: t(status.ready ? "model_accounts.relogin" : "model_accounts.login.button"),
        disabled: !signs, title: signs ? "" : noSignTitle, onClick: login_,
      });
      list.push({
        id: "signout", icon: "user", label: t("model_accounts.signout"),
        disabled: !signs || !status.ready, title: signs ? "" : noSignTitle, onClick: signout,
      });
      if (adapter.refreshModels) {
        list.push({
          id: "models", icon: "sparkles", label: t("model_accounts.models.refresh"),
          disabled: !canListModels, title: t("model_accounts.models.refresh_title"),
          onClick: () => runAccountAction(async () => reload(await adapter.refreshModels(account.id))),
        });
      }
      if (canRefreshQuota(account) && adapter.refreshQuota) {
        list.push({
          id: "quota", icon: "refresh", label: t("model_accounts.quota.refresh"),
          disabled: !status.ready, title: t("model_accounts.quota.title"),
          onClick: () => runAccountAction(async () => reload(await adapter.refreshQuota(account.id))),
        });
      }
      if (cooldownLine(account, { t }) && adapter.clearCooldown) {
        list.push({
          id: "cooldown", icon: "clock", label: t("model_accounts.cooldown_clear"),
          onClick: () => runAccountAction(async () => {
            reload(await adapter.clearCooldown(harness, account.id));
            toast(t("model_accounts.cooldown_cleared"), "ok");
          }),
        });
      }
      if (details) list.push({ id: "details", icon: "info", label: t("model_accounts.menu.details"), onClick: details });
      list.push({ separator: true });
      list.push({ id: "remove", icon: "trash", label: t("model_accounts.remove"), danger: true, onClick: remove });
    } else {
      for (const item of extraMenuItems) if (item) list.push(item);
      if (canEdit && onUnlink) {
        if (list.length) list.push({ separator: true });
        list.push({
          id: "unlink", icon: "x", label: t("model_accounts.bound_server.unlink"), danger: true,
          onClick: () => runAccountAction(onUnlink),
        });
      }
    }
    return list;
  };

  const actions = [];
  if (canEdit && !readOnly && signs && !status.ready) {
    actions.push(h("button", {
      class: "btn sm", type: "button", "data-model-account-login": account.id, onclick: login_,
    }, icon("terminal", "sm"), t("model_accounts.login.button")));
  }
  for (const act of extraActions) if (act) actions.push(act);

  const proxy = account.effective_proxy ? t("model_accounts.proxy_line", { proxy: account.effective_proxy })
    : account.proxy === "direct" ? t("model_accounts.proxy_direct")
      : account.proxy ? t("model_accounts.proxy_line", { proxy: account.proxy })
        : (adapter.scope === "server" ? t("model_accounts.proxy_server") : "");
  const problem = accountProblem(account, t);
  const models = modelsLine(account, t);
  const menuItems = buildMenuItems();

  return accountRowShell({
    id: account.id, ready: status.ready, kind, problem,
    statusText: problem ? problem.text : t(status.key),
    title: [
      h("b", null, account.label || account.id),
      kindChip(kind, harness, account),
      account.host ? h("span", { class: "pill", "data-host-entry": "", title: t("model_accounts.host.chip_title") }, t("model_accounts.host.chip")) : null,
      defaultBadge(isDefault, { title: defaultTitle }),
      defaultInCountBadge(defaultInCount),
      ...extraBadges,
    ],
    who: whoLine({ ...account, harness }, t),
    meta: [
      account.config_dir ? h("span", { class: "mono", title: account.config_dir }, t("model_accounts.imported", { dir: account.config_dir })) : null,
      proxy ? h("span", { "data-account-proxy": "" }, proxy) : null,
      usage ? h("span", null, t("model_accounts.usage_line", {
        n: usage.sessions || 0, tokens: formatTokens(usage.total_tokens),
        input: formatTokens(usage.input_tokens), output: formatTokens(usage.output_tokens),
      })) : null,
      quotaBar(account, {
        onRefresh: canEdit && !readOnly && canRefreshQuota(account) && status.ready && adapter.refreshQuota
          ? () => runAccountAction(async () => reload(await adapter.refreshQuota(account.id))) : null,
      }),
      quotaError(account),
      cooldownMeta(account),
      models.text ? h("span", {
        "data-model-account-models": "",
        title: (modelsInfo.listed || []).map((m) => m.id).concat(modelsInfo.extra || []).join(", "),
      }, icon("sparkles", "sm"), models.text) : null,
      models.error && (!problem || problem.source !== "models")
        ? h("span", { class: "warn", "data-model-account-models-error": "", title: models.error }, t("model_accounts.models.error", { message: models.error })) : null,
      showAccess && data.mode !== "local" ? h("span", null, accessSummary(account, { t, projectName })) : null,
      login.state === "unreadable" ? h("span", { class: "warn" }, t("model_accounts.login.unreadable")) : null,
    ],
    actions,
    menu: menuItems.length ? menuButton(buildMenuItems, { attrs: { "data-account-menu": account.id } }) : null,
    attrs: rowAttrs,
  });
}

// ------------------------------------------------------------ live effective account preview

/** Live effective account preview strip rendered from API `effective_resolution`. */
export function effectiveResolutionBanner(resolution, { harnesses = HARNESSES, projectDefaults = null, projectChoices = null } = {}) {
  const entries = effectiveResolutionEntries(resolution, harnesses, { projectDefaults, projectChoices });
  if (!entries.length) return null;
  return h("div", { class: "effective-resolution-box", "data-effective-resolution": "" },
    h("div", { class: "effective-resolution-head" },
      icon("sparkles", "sm"),
      h("span", null, t("model_accounts.effective.title"))),
    h("div", { class: "effective-resolution-list" },
      ...entries.map((entry) => h("div", { class: "effective-resolution-row", "data-effective-harness": entry.harness },
        h("span", { class: "effective-resolution-harness" }, harnessLabel(entry.harness, t)),
        h("span", { class: `effective-resolution-text${entry.configured ? "" : " muted"}` }, effectiveResolutionText(entry, t))))));
}
