// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Model accounts (D-0064): the login methods listed under each harness card
// of Settings › Agent providers for organization admins (GET/POST
// /api/server/model-accounts, routes_modelaccounts.go), and the project's
// default account per agent in Project › Agents (GET/POST
// /api/project/model-accounts).
//
// A subscription account signs in once in a login terminal: the CLI's own
// sign-in runs on the server with the account's folder, drawn here by
// xterm.js like the Terminal panel.  An API-key account names the server
// variable that holds the key; the value never reaches the page.  Every
// harness with accounts (Codex, Claude Code, Gemini CLI, OpenCode, Cursor,
// DSH) has the same list; what each offers comes with the list
// (`harness_info`: sign-in, key variables, relay address, model list).

import { h, clear, fmtDateTime } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api, appUrl, authenticatedUrl } from "./api.js";
import { openModal, confirmDialog, toast } from "./components.js";
import { openContextMenu } from "./context-menu.js";
import { loadXterm, themeNow, monoFont } from "./terminal-panel.js";
import { socketUrl, exitNotice } from "./terminal-model.js";
import {
  HARNESSES, KIND_API, KIND_GOOGLE, harnessLabel, formatTokens, loginReady, accountRequest, accessSummary, rateLimitLines,
  accountKind, kindLabel, whoLine, accountStatus, harnessInfo, accountProblem, modelsLine,
  isAIStudioHarness, quotaPoolHintKey,
  ACCOUNT_SERVER, SWITCH_MODES, NEW_SESSION_PICKS, switchState, moveItem, switchRequest, cooldownLine,
} from "./model-accounts-model.js";

// The login terminal's lead and the sign-in method's name per harness.
const LOGIN_LEAD = {
  codex: "model_accounts.login.lead_codex", claude: "model_accounts.login.lead_claude",
  gemini: "model_accounts.login.lead_gemini", opencode: "model_accounts.login.lead_opencode",
  antigravity: "model_accounts.login.lead_antigravity",
};
const SIGN_IN_LABEL = {
  codex: "model_accounts.method.sign_in_codex", claude: "model_accounts.method.sign_in_claude",
  gemini: "model_accounts.method.sign_in_gemini", opencode: "model_accounts.method.sign_in_opencode",
  antigravity: "model_accounts.method.sign_in_antigravity",
};
const KEY_PLACEHOLDER = { codex: "OPENAI_API_KEY", claude: "ANTHROPIC_API_KEY", gemini: "GEMINI_API_KEY", antigravity: "GEMINI_API_KEY" };
const BASE_PLACEHOLDER = {
  codex: "https://…/v1",
  claude: "https://…",
  gemini: "https://generativelanguage.googleapis.com",
  antigravity: "https://generativelanguage.googleapis.com",
};

const when = (iso) => fmtDateTime(iso);

const fact = (label, value, title = "") => h("div", { class: "sw-fact" },
  h("span", { class: "k" }, label), h("span", { class: "v", title }, value));

// ------------------------------------------------------------ login terminal

function openLoginDialog(account, onDone) {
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
    if (terminalId) api.modelAccountLoginKill(terminalId).catch(() => {});
    term?.dispose();
    term = null;
  };

  const start = async () => {
    if (started) return false;
    started = true;
    startAction._btn && (startAction._btn.disabled = true);
    status.textContent = t("model_accounts.login.starting");
    try {
      const lib = await loadXterm();
      term = new lib.Terminal({ cursorBlink: true, fontFamily: monoFont(), fontSize: 13, scrollback: 2000, theme: themeNow(),
        convertEol: false });
      const fit = new lib.FitAddon();
      term.loadAddon(fit);
      term.loadAddon(new lib.WebLinksAddon((event, uri) => { event.preventDefault?.(); window.open(uri, "_blank", "noopener,noreferrer"); }));
      term.open(host);
      try { fit.fit(); } catch { /* not laid out yet */ }
      const data = await api.modelAccountAction(account.id, "login",
        { mode: modeSelect.value, cols: term.cols || 100, rows: term.rows || 24 });
      terminalId = data.terminal?.id || "";
      const url = socketUrl(authenticatedUrl(appUrl(String(data.url || "").replace(/^\//, ""))), data.ticket, 0);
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
      socket.onclose = () => { if (status.textContent === t("model_accounts.login.running")) status.textContent = t("model_accounts.login.closed"); };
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

// ------------------------------------------------------------ add / edit

/**
 * Add (account null) or edit an account.  `harness` fixes the agent when
 * the form is opened from its card.  Ways in: a new sign-in (ChatGPT /
 * Claude account), an existing folder (signed in or holding a key, with
 * its config.toml), or a key in a server variable.
 */
export function openAccountForm(data, account, onSaved, { harness: fixedHarness = "" } = {}) {
  const editing = Boolean(account);
  const local = data.mode === "local";
  const harnesses = Array.isArray(data.harnesses) && data.harnesses.length ? data.harnesses : HARNESSES;
  const label = h("input", { class: "input", maxlength: "60", value: account?.label || "", placeholder: t("model_accounts.form.label_placeholder") });
  const harness = h("select", { class: "select", disabled: editing || Boolean(fixedHarness) },
    ...harnesses.map((id) => h("option", { value: id }, harnessLabel(id, t))));
  harness.value = account?.harness || fixedHarness || harnesses[0];
  const info = () => harnessInfo(data, harness.value);
  const signInOption = h("option", { value: "subscription" });
  const folderOption = h("option", { value: "folder" }, t("model_accounts.method.folder"));
  const apiKeyOption = h("option", { value: "api_key" }, t("model_accounts.method.api_key_env"));
  const method = h("select", { class: "select", disabled: editing, "data-model-account-method": "" },
    signInOption,
    folderOption,
    apiKeyOption);
  method.value = account ? (account.config_dir ? "folder" : account.method) : (info().subscription ? "subscription" : "api_key");
  const keyEnv = h("input", { class: "input mono", value: account?.key_env || "", placeholder: "OPENAI_API_KEY", autocomplete: "off", spellcheck: "false" });
  const baseUrl = h("input", { class: "input mono", value: account?.base_url || "", placeholder: "https://…/v1", autocomplete: "off", spellcheck: "false" });
  // Which variable the CLI gets the key under: Claude Code's two kinds, or
  // one of the provider variables of OpenCode / DSH.
  const keyKind = h("select", { class: "select", "data-model-account-key-kind": "" });
  const keyKindHint = h("div", { class: "session-hint" });
  const keyKindField = h("div", { class: "field" }, h("label", null, t("model_accounts.form.key_kind")), keyKind, keyKindHint);
  const baseUrlField = h("div", { class: "field" }, h("label", null, t("model_accounts.form.base_url")), baseUrl,
    h("div", { class: "session-hint" }, t("model_accounts.form.base_url_hint")));
  const poolNoteText = h("span", null);
  const poolNote = h("div", { class: "model-account-pool-note field full", hidden: true, "data-ai-studio-note": "" },
    icon("spark", "sm"), poolNoteText);
  const apiFields = h("div", { class: "launch-form" },
    poolNote,
    h("div", { class: "field" }, h("label", null, t("model_accounts.form.key_env")), keyEnv,
      h("div", { class: "session-hint" }, t("model_accounts.form.key_env_hint"))),
    baseUrlField,
    keyKindField);
  const models = h("textarea", { class: "textarea mono", style: { minHeight: "54px" }, spellcheck: "false",
    placeholder: t("model_accounts.form.models_placeholder"), "data-model-account-models": "" });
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
      keyKindHint.textContent = t("model_accounts.form.key_target_hint");
    }
    keyKindField.hidden = harness.value !== "claude" && targets.length < 2;
  };
  const subHint = h("div", { class: "session-hint" });
  const configDir = h("input", { class: "input mono", value: account?.config_dir || "", disabled: editing,
    placeholder: t("model_accounts.form.config_dir_placeholder"), autocomplete: "off", spellcheck: "false",
    "data-model-account-dir": "" });
  const configDirField = h("div", { class: "field full" }, h("label", null, t("model_accounts.form.config_dir")), configDir,
    h("div", { class: "session-hint" }, t("model_accounts.form.config_dir_hint", { home: data.home || "~" })));
  const proxy = h("input", { class: "input mono", value: account?.proxy || "", autocomplete: "off", spellcheck: "false",
    placeholder: data.proxy ? t("model_accounts.form.proxy_inherit", { proxy: data.proxy }) : "http://host:port" });
  const proxyField = h("div", { class: "field full" }, h("label", null, t("model_accounts.form.proxy")), proxy,
    h("div", { class: "session-hint" }, t("model_accounts.form.proxy_hint")));
  const sync = () => {
    const spec = info();
    signInOption.textContent = t(SIGN_IN_LABEL[harness.value] || "model_accounts.method.sign_in_codex");
    apiKeyOption.textContent = isAIStudioHarness(harness.value)
      ? t("model_accounts.method.api_key_ai_studio")
      : t("model_accounts.method.api_key_env");
    signInOption.hidden = !spec.subscription;
    folderOption.hidden = !spec.subscription;
    signInOption.disabled = !spec.subscription;
    folderOption.disabled = !spec.subscription;
    if (!spec.subscription && method.value !== "api_key") method.value = "api_key";
    const usesKey = method.value === "api_key";
    apiFields.hidden = !usesKey;
    const poolKey = quotaPoolHintKey(harness.value, method.value);
    poolNote.hidden = !poolKey;
    if (poolKey) poolNoteText.textContent = t(poolKey);
    subHint.hidden = usesKey;
    subHint.textContent = method.value === "folder" ? t("model_accounts.form.folder_hint") : t(`model_accounts.form.subscription_hint_${harness.value}`) === `model_accounts.form.subscription_hint_${harness.value}`
      ? t("model_accounts.form.subscription_hint") : t(`model_accounts.form.subscription_hint_${harness.value}`);
    configDirField.hidden = method.value !== "folder";
    baseUrlField.hidden = !spec.base_url;
    baseUrl.placeholder = BASE_PLACEHOLDER[harness.value] || "https://…";
    fillKeyKinds();
    keyEnv.placeholder = KEY_PLACEHOLDER[harness.value] || (spec.key_targets || [])[0] || "API_KEY";
  };
  harness.addEventListener("change", () => { keyKind.value = ""; sync(); });
  method.addEventListener("change", sync);
  sync();

  const allMembers = h("input", { type: "checkbox", checked: account ? Boolean(account.all_members) : true });
  const members = h("textarea", { class: "textarea", style: { minHeight: "54px" }, placeholder: t("model_accounts.form.members_placeholder") });
  members.value = (account?.members || []).join(", ");
  const memberList = h("datalist", { id: `ma-members-${Date.now()}` }, (data.members || []).map((name) => h("option", { value: name })));
  const allProjects = h("input", { type: "checkbox", checked: account ? Boolean(account.all_projects) : true });
  const chosen = new Set(account?.projects || []);
  const projectBoxes = (data.projects || []).map((p) => {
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
  const access = local ? null : h("div", { class: "launch-form" },
    h("div", { class: "field full" }, h("label", null, t("model_accounts.form.members")),
      h("label", { class: "check" }, allMembers, h("span", null, t("model_accounts.access.all_members"))), members, memberList,
      h("div", { class: "session-hint" }, t("model_accounts.form.members_hint"))),
    h("div", { class: "field full" }, h("label", null, t("model_accounts.form.projects")),
      h("label", { class: "check" }, allProjects, h("span", null, t("model_accounts.access.all_projects"))), projectsHost));
  const error = h("div", { class: "session-hint danger" });

  openModal({
    title: editing ? t("model_accounts.form.edit_title", { label: account.label }) : t("model_accounts.form.add_title"),
    wide: true,
    body: h("div", { class: "model-account-form" },
      h("div", { class: "launch-form" },
        h("div", { class: "field" }, h("label", null, t("model_accounts.form.label")), label),
        h("div", { class: "field" }, h("label", null, t("model_accounts.form.harness")), harness),
        h("div", { class: "field" }, h("label", null, t("model_accounts.form.method")), method, subHint)),
      apiFields,
      h("div", { class: "launch-form" }, configDirField, proxyField, modelsField),
      access,
      error),
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: editing ? t("action.save") : t("model_accounts.add"),
        primary: true,
        onClick: async () => {
          const projects = projectBoxes.map((node) => node.querySelector("input")).filter((box) => box.checked).map((box) => box.value);
          const result = accountRequest({
            label: label.value, harness: editing ? undefined : harness.value, method: editing ? undefined : method.value,
            currentMethod: method.value === "folder" ? "subscription" : method.value, keyEnv: keyEnv.value,
            baseUrl: info().base_url ? baseUrl.value : "", keyKind: keyKindField.hidden ? "" : keyKind.value,
            configDir: editing ? "" : configDir.value, proxy: proxy.value, models: models.value,
            allMembers: local || allMembers.checked, members: members.value, allProjects: local || allProjects.checked, projects,
          });
          if (result.error) { error.textContent = t(result.error); return false; }
          try {
            const out = editing ? await api.updateModelAccount(account.id, result.body) : await api.createModelAccount(result.body);
            toast(t(editing ? "model_accounts.saved" : "model_accounts.added"), "ok");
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

// ------------------------------------------------------------ under the harness cards
//
// Settings › Agent providers shows the login methods of each harness as a
// list under its card (providers-panel.js): the server's own setup first
// ("Server default", ~/.codex or ~/.claude), then the accounts.  `data` is
// GET /api/server/model-accounts; `reload(payload?)` repaints (with the
// payload a change returned, else after fetching it again).

function limitsLine(limits) {
  const lines = rateLimitLines(limits, { t, when });
  if (!lines.length) return null;
  return h("span", { class: "account-limits", "data-model-account-limits": "", title: t("model_accounts.limits.title", { time: limits.at ? when(limits.at) : "" }) },
    icon("clock", "sm"), h("span", null, lines.join(" · ")),
    limits.live_stream ? h("span", { class: "quota-live-badge", "data-quota-live-stream": "" }, t("model_accounts.limits.live")) : null);
}
function kindChip(kind, harness = "") {
  const text = kindLabel(kind, t, harness);
  if (!text) return null;
  const extra = isAIStudioHarness(harness) && kind === KIND_API
    ? " ai-studio"
    : (harness === "antigravity" && kind === KIND_GOOGLE ? " antigravity-oauth" : "");
  return h("span", { class: `account-kind ${kind}${extra}`, "data-account-kind": kind }, text);
}

function defaultBadge(on) {
  return on ? h("span", { class: "account-default", "data-account-default": "", title: t("model_accounts.default_badge_title") },
    icon("check", "sm"), t("model_accounts.default_badge")) : null;
}

async function makeDefault(harness, id, reload, done = "model_accounts.default_set") {
  try {
    reload(await api.saveModelAccountSettings({ defaults: { [harness]: id } }));
    window.dispatchEvent(new CustomEvent("ark:model-accounts-changed"));
    toast(t(done), "ok");
  } catch (err) {
    toast(err.message, "err");
  }
}

// The current project's default (Project › Agents): set or unset it here.
function projectDefaultOf(data, harness) {
  return (data.project && data.project.defaults && data.project.defaults[harness]) || "";
}

function projectBadge(data, harness, id) {
  if (!data.project || projectDefaultOf(data, harness) !== id) return null;
  return h("span", { class: "account-default project", "data-account-project-default": "",
    title: t("model_accounts.project_default_title", { project: data.project.name || data.project.id }) },
  icon("folder", "sm"), t("model_accounts.project_default_badge"));
}

async function toggleProjectDefault(data, harness, id, reload) {
  const on = projectDefaultOf(data, harness) === id;
  try {
    await api.saveProjectModelAccounts({ [harness]: on ? "" : id });
    toast(t("model_accounts.saved"), "ok");
    reload();
  } catch (err) {
    toast(err.message, "err");
  }
}

// While an account cools down after its usage limit.
function cooldownMeta(item) {
  const text = cooldownLine(item, { t, when });
  return text ? h("span", { class: "warn", "data-model-account-cooldown": "" }, icon("clock", "sm"), text) : null;
}

async function clearCooldown(harness, id, reload) {
  try {
    reload(await api.saveModelAccountSettings({ clear_cooldown: { harness, id: id === ACCOUNT_SERVER ? "" : id } }));
    toast(t("model_accounts.cooldown_cleared"), "ok");
  } catch (err) { toast(err.message, "err"); }
}

async function run(action) {
  try { await action(); } catch (err) { toast(err.message, "err"); }
}

function quotaError(item) {
  const message = item && item.quota && item.quota.error;
  return message ? h("span", { class: "warn", "data-model-account-quota-error": "", title: message },
    t("model_accounts.quota.error", { message })) : null;
}

// The server's own setup: only its proxy is ARK's to set.
function openServerSetupForm(data, group, reload) {
  const setup = group.setup || {};
  const proxy = h("input", { class: "input mono", value: setup.proxy || "", autocomplete: "off", spellcheck: "false",
    placeholder: data.proxy ? t("model_accounts.form.proxy_inherit", { proxy: data.proxy }) : "http://host:port",
    "data-server-setup-proxy": group.harness });
  const error = h("div", { class: "session-hint danger" });
  openModal({
    title: t("model_accounts.server_edit_title", { harness: harnessLabel(group.harness, t) }),
    body: h("div", { class: "model-account-form" },
      h("p", { class: "settings-lead" }, t("model_accounts.server_edit_lead")),
      setup.config_dir ? fact(t("model_accounts.form.config_dir"), h("code", null, setup.config_dir)) : null,
      h("div", { class: "field full" }, h("label", null, t("model_accounts.form.proxy")), proxy,
        h("div", { class: "session-hint" }, t("model_accounts.server_proxy_hint"))),
      error),
    actions: [
      { label: t("action.cancel"), ghost: true },
      { label: t("action.save"), primary: true, onClick: async () => {
        try {
          reload(await api.saveModelAccountSettings({ server_proxies: { [group.harness]: proxy.value.trim() } }));
          toast(t("model_accounts.saved"), "ok");
          return true;
        } catch (err) {
          error.textContent = err.message;
          return false;
        }
      } },
    ],
  });
}

function problemLine(problem) {
  if (!problem) return null;
  return h("div", { class: "account-row-problem", "data-model-account-problem": problem.code, title: problem.detail },
    icon("alert", "sm"), h("span", null, problem.detail || problem.text));
}

/**
 * A ⋯ button and the row's right-click menu, both opening `items()`
 * (context-menu.js items: id, label, icon, disabled, danger, title, onClick).
 */
export function menuButton(items, { label = t("model_accounts.more"), attrs = {} } = {}) {
  const open = (x, y, anchor) => openContextMenu({ x, y, items: items(), className: "account-menu", returnFocus: anchor });
  const button = h("button", { class: "btn sm ghost account-more", type: "button", title: label, "aria-label": label,
    "aria-haspopup": "menu", ...attrs, onclick: (event) => {
      event.stopPropagation();
      const r = event.currentTarget.getBoundingClientRect();
      open(r.left, r.bottom + 4, event.currentTarget);
    } }, icon("more", "sm"));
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

function accountRowShell({ id, ready, statusText, title, who, meta, actions, kind, problem = null, menu = null }) {
  const row = h("div", { class: `account-row ${ready ? "ready" : "unauthenticated"}${problem ? " problem" : ""}`, "data-model-account": id },
    h("span", { class: `provider-dot ${ready ? "ready" : "unauthenticated"}` }),
    h("div", { class: "account-row-main" },
      h("div", { class: "account-row-title" }, ...title),
      h("div", { class: "account-row-who", "data-model-account-login-line": "", "data-kind": kind || "" }, who),
      problemLine(problem),
      meta.filter(Boolean).length ? h("div", { class: "provider-meta account-row-meta" }, meta) : null),
    h("div", { class: "account-row-side" },
      h("span", { class: `pill ${problem ? "err" : ready ? "ok" : "warn"}`, "data-model-account-status": "", title: problem?.detail || "" }, statusText),
      menu ? menu.button : null),
    actions.filter(Boolean).length ? h("div", { class: "account-row-actions" }, actions) : null);
  return menu ? menu.attach(row) : row;
}

// The default items every row has, in one order.
function defaultItems(data, harness, id, isDefault, reload) {
  const serverDefault = id === ACCOUNT_SERVER;
  const items = [
    isDefault
      ? { id: "unset-default", icon: "x", label: t("model_accounts.unset_default"), disabled: serverDefault,
        title: serverDefault ? t("model_accounts.server_is_default") : "",
        onClick: () => makeDefault(harness, "", reload, "model_accounts.default_unset") }
      : { id: "make-default", icon: "check", label: t("model_accounts.make_default"),
        onClick: () => makeDefault(harness, serverDefault ? "" : id, reload) },
  ];
  if (data.project) {
    const on = projectDefaultOf(data, harness) === id;
    items.push({ id: "project-default", icon: "folder", label: t(on ? "model_accounts.project_default_unset" : "model_accounts.project_default"),
      hint: data.project.name || data.project.id, onClick: () => toggleProjectDefault(data, harness, id, reload) });
  }
  return items;
}

// The server's own setup of a harness: the CLI's default folder and the
// server's variables.
function serverRow(data, group, reload, { details = null } = {}) {
  const setup = group.setup || {};
  // An agent that only takes a key (Cursor, DSH): the server's variables.
  const keyOnly = !harnessInfo(data, group.harness).subscription;
  const login = setup.login || {};
  const keys = (setup.key_envs || []).filter((k) => k && k.set && !/_BASE_URL$/.test(k.name));
  const signedIn = loginReady(login);
  // Not signed in, but a key variable the CLI reads is set: it uses that.
  const viaEnv = !signedIn && keys.length > 0;
  const kind = viaEnv ? KIND_API : accountKind({ ...setup, harness: group.harness });
  const problem = accountProblem(setup, t);
  const ready = (signedIn || viaEnv) && !problem;
  const unsetNames = (setup.key_envs || []).filter((k) => k && !/_BASE_URL$/.test(k.name)).map((k) => k.name).join(", ");
  const who = viaEnv ? keys.map((k) => k.name).join(", ")
    : keyOnly ? t("model_accounts.who.no_key_vars", { names: unsetNames }) : whoLine({ ...setup, harness: group.harness }, t);
  const isDefault = !group.defaultId;
  const idleKey = keyOnly ? "model_accounts.status.key_missing" : accountStatus({ ...setup, problem: null }).key;
  const item = { ...setup, id: ACCOUNT_SERVER };
  const proxyText = setup.proxy === "direct" ? t("model_accounts.proxy_direct")
    : setup.proxy ? t("model_accounts.proxy_line", { proxy: setup.proxy }) : "";
  const onServer = t("model_accounts.server_login_hint");
  const items = () => [
    ...defaultItems(data, group.harness, ACCOUNT_SERVER, isDefault, reload),
    { separator: true },
    { id: "edit", icon: "edit", label: t("model_accounts.server_edit"), onClick: () => openServerSetupForm(data, group, reload) },
    { id: "login", icon: "terminal", label: t("model_accounts.login.button"), disabled: true, title: onServer },
    { id: "signout", icon: "user", label: t("model_accounts.signout"), disabled: true, title: onServer },
    group.harness === "antigravity" ? { id: "quota", icon: "refresh", label: t("model_accounts.quota.refresh"), disabled: !signedIn,
      title: t("model_accounts.quota.title"), onClick: () => run(async () => reload(await api.saveModelAccountSettings({ refresh_quota: group.harness }))) } : null,
    cooldownLine(item, { t }) ? { id: "cooldown", icon: "clock", label: t("model_accounts.cooldown_clear"),
      onClick: () => clearCooldown(group.harness, ACCOUNT_SERVER, reload) } : null,
    details ? { id: "details", icon: "info", label: t("model_accounts.menu.details"), onClick: details } : null,
    { separator: true },
    { id: "remove", icon: "trash", label: t("model_accounts.remove"), danger: true, disabled: true, title: t("model_accounts.server_no_remove") },
  ];
  return accountRowShell({
    id: "server", ready, kind, problem,
    statusText: problem ? problem.text : t(ready ? "model_accounts.ready" : idleKey),
    title: [h("b", null, t("model_accounts.server_row")), kindChip(kind, group.harness), defaultBadge(isDefault), projectBadge(data, group.harness, ACCOUNT_SERVER)],
    who,
    meta: [
      setup.config_dir ? h("span", { class: "mono", title: t("model_accounts.server_row_hint") }, setup.config_dir) : null,
      !viaEnv && keys.length ? h("span", { "data-key-envs": "" }, t("model_accounts.keys_set", { names: keys.map((k) => k.name).join(", ") })) : null,
      proxyText ? h("span", { "data-account-proxy": "" }, proxyText) : null,
      setup.usage && setup.usage.sessions ? h("span", null, t("providers.details.sessions", { n: setup.usage.sessions })) : null,
      limitsLine(setup.rate_limits),
      quotaError(setup),
      cooldownMeta(item),
    ],
    actions: [],
    menu: menuButton(items, { attrs: { "data-account-menu": "server" } }),
  });
}

function accountRow(data, group, account, reload, { details = null } = {}) {
  const login = account.login || {};
  const status = accountStatus(account);
  const kind = accountKind(account);
  const usage = account.usage || {};
  const projectName = (id) => (data.projects || []).find((p) => p.id === id)?.name || id;
  const isDefault = group.defaultId === account.id;
  // Sign-in and sign-out are for account sign-ins; a folder holding a key is
  // changed in the folder itself.
  const signs = account.method === "subscription" && kind !== KIND_API;
  const modelsInfo = account.models_info || {};
  const login_ = () => openLoginDialog(account, () => reload());
  const remove = async () => {
    const ok = await confirmDialog(t("model_accounts.remove_confirm", { label: account.label }),
      { title: t("model_accounts.remove"), confirmLabel: t("model_accounts.remove"), danger: true });
    if (!ok) return;
    run(async () => reload(await api.modelAccountAction(account.id, "delete")));
  };
  const signout = async () => {
    const ok = await confirmDialog(t("model_accounts.signout_confirm", { label: account.label }),
      { title: t("model_accounts.signout"), confirmLabel: t("model_accounts.signout"), danger: true });
    if (!ok) return;
    run(async () => reload(await api.modelAccountAction(account.id, "signout")));
  };
  const keyOnly = t("model_accounts.key_no_login");
  const items = () => [
    ...defaultItems(data, group.harness, account.id, isDefault, reload),
    { separator: true },
    { id: "edit", icon: "edit", label: t("action.edit"), onClick: () => openAccountForm(data, account, reload) },
    { id: "login", icon: "terminal", label: t(status.ready ? "model_accounts.relogin" : "model_accounts.login.button"),
      disabled: !signs, title: signs ? "" : keyOnly, onClick: login_ },
    { id: "signout", icon: "user", label: t("model_accounts.signout"), disabled: !signs || !status.ready,
      title: signs ? "" : keyOnly, onClick: signout },
    { id: "models", icon: "sparkles", label: t("model_accounts.models.refresh"), disabled: !modelsInfo.lists,
      title: t("model_accounts.models.refresh_title"), onClick: () => run(async () => reload(await api.modelAccountAction(account.id, "models"))) },
    account.harness === "antigravity" && account.method === "subscription"
      ? { id: "quota", icon: "refresh", label: t("model_accounts.quota.refresh"), disabled: !status.ready, title: t("model_accounts.quota.title"),
        onClick: () => run(async () => reload(await api.modelAccountAction(account.id, "quota"))) } : null,
    cooldownLine(account, { t }) ? { id: "cooldown", icon: "clock", label: t("model_accounts.cooldown_clear"),
      onClick: () => clearCooldown(group.harness, account.id, reload) } : null,
    details ? { id: "details", icon: "info", label: t("model_accounts.menu.details"), onClick: details } : null,
    { separator: true },
    { id: "remove", icon: "trash", label: t("model_accounts.remove"), danger: true, onClick: remove },
  ];
  // Visible: only what needs doing now (a sign-in), and the menu.
  const actions = [];
  if (signs && !status.ready) {
    actions.push(h("button", { class: "btn sm", type: "button", "data-model-account-login": account.id, onclick: login_ },
      icon("terminal", "sm"), t("model_accounts.login.button")));
  }
  const proxy = account.effective_proxy ? t("model_accounts.proxy_line", { proxy: account.effective_proxy })
    : t(account.proxy === "direct" ? "model_accounts.proxy_direct" : "model_accounts.proxy_server");
  const problem = accountProblem(account, t);
  const models = modelsLine(account, t);
  return accountRowShell({
    id: account.id, ready: status.ready, kind, problem,
    statusText: problem ? problem.text : t(status.key),
    title: [h("b", null, account.label), kindChip(kind, group.harness), defaultBadge(isDefault), projectBadge(data, group.harness, account.id)],
    who: whoLine(account, t),
    meta: [
      account.config_dir ? h("span", { class: "mono", title: account.config_dir }, t("model_accounts.imported", { dir: account.config_dir })) : null,
      h("span", { "data-account-proxy": "" }, proxy),
      h("span", null, t("model_accounts.usage_line", { n: usage.sessions || 0, tokens: formatTokens(usage.total_tokens),
        input: formatTokens(usage.input_tokens), output: formatTokens(usage.output_tokens) })),
      limitsLine(account.rate_limits),
      quotaError(account),
      cooldownMeta(account),
      models.text ? h("span", { "data-model-account-models": "", title: (modelsInfo.listed || []).map((m) => m.id).concat(modelsInfo.extra || []).join(", ") },
        icon("sparkles", "sm"), models.text) : null,
      models.error && (!problem || problem.source !== "models")
        ? h("span", { class: "warn", "data-model-account-models-error": "", title: models.error }, t("model_accounts.models.error", { message: models.error })) : null,
      data.mode === "local" ? null : h("span", null, accessSummary(account, { t, projectName })),
      login.state === "unreadable" ? h("span", { class: "warn" }, t("model_accounts.login.unreadable")) : null,
    ],
    actions,
    menu: menuButton(items, { attrs: { "data-account-menu": account.id } }),
  });
}

// ------------------------------------------------------------ switching

const modeLabel = (mode) => t(`model_accounts.switch.mode.${mode || "ask"}`);
const pickLabel = (pick) => t(`model_accounts.switch.pick.${pick || "none"}`);

async function saveSwitching(body, reload) {
  try {
    reload(await api.saveModelAccountSettings(body));
    toast(t("model_accounts.saved"), "ok");
    return true;
  } catch (err) {
    toast(err.message, "err");
    return false;
  }
}

function switchingFields(harness, state) {
  const mode = h("select", { class: "select sm", "data-switch-mode": harness, "aria-label": t("model_accounts.switch.title") },
    h("option", { value: "" }, t("model_accounts.switch.inherit", { mode: modeLabel(state.defaultMode) })),
    ...SWITCH_MODES.map((m) => h("option", { value: m }, modeLabel(m))));
  mode.value = state.ownMode;
  const pick = h("select", { class: "select sm", "data-switch-new": harness, "aria-label": t("model_accounts.switch.new_title") },
    h("option", { value: "" }, t("model_accounts.switch.inherit", { mode: pickLabel(state.defaultNewSessions) })),
    ...NEW_SESSION_PICKS.filter(Boolean).map((p) => h("option", { value: p }, pickLabel(p))));
  pick.value = state.ownNewSessions;
  const fields = [
    h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.title")), mode),
    h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.new_title")), pick),
  ];
  return { mode, pick, fields };
}

/** The order editor: drag a row or use the arrows; untick to leave one out. */
export function openSwitchOrder(data, harness, reload) {
  const state = switchState(data, harness, { serverLabel: t("model_accounts.server_row") });
  const { mode, pick, fields } = switchingFields(harness, state);
  const acctById = new Map((data.accounts || []).filter((a) => a && a.harness === harness).map((a) => [a.id, a]));
  const setupItem = (data.default_setup || []).find((s) => s && s.harness === harness) || { harness };
  const rowKind = (row) => accountKind(row.id === ACCOUNT_SERVER ? setupItem : (acctById.get(row.id) || { harness }));
  let rows = state.rows.map((r) => ({ ...r }));
  const list = h("ol", { class: "switch-order", "data-switch-order": harness });
  let dragFrom = -1;
  const paint = () => {
    clear(list);
    rows.forEach((row, i) => {
      const box = h("input", { type: "checkbox", checked: !row.excluded, "aria-label": t("model_accounts.switch.include") });
      const up = h("button", { class: "btn sm ghost", type: "button", title: t("model_accounts.switch.up"), "aria-label": t("model_accounts.switch.up"),
        disabled: i === 0, "data-switch-up": row.id, onclick: () => { rows = moveItem(rows, i, i - 1); paint(); } }, icon("arrowUp", "sm"));
      const down = h("button", { class: "btn sm ghost", type: "button", title: t("model_accounts.switch.down"), "aria-label": t("model_accounts.switch.down"),
        disabled: i === rows.length - 1, "data-switch-down": row.id, onclick: () => { rows = moveItem(rows, i, i + 1); paint(); } }, icon("arrowDown", "sm"));
      const li = h("li", { class: `switch-order-row${row.excluded ? " excluded" : ""}`, draggable: "true", "data-switch-row": row.id },
        h("span", { class: "switch-order-grip", "aria-hidden": "true" }, icon("list", "sm")),
        h("span", { class: "switch-order-n" }, String(i + 1)),
        h("label", { class: "check" }, box, h("span", null, row.label), kindChip(rowKind(row), harness)),
        h("span", { class: "switch-order-moves" }, up, down));
      box.addEventListener("change", () => { row.excluded = !box.checked; li.classList.toggle("excluded", row.excluded); });
      li.addEventListener("dragstart", (event) => { dragFrom = i; event.dataTransfer?.setData("text/plain", row.id); li.classList.add("dragging"); });
      li.addEventListener("dragend", () => li.classList.remove("dragging"));
      li.addEventListener("dragover", (event) => event.preventDefault());
      li.addEventListener("drop", (event) => {
        event.preventDefault();
        if (dragFrom >= 0 && dragFrom !== i) { rows = moveItem(rows, dragFrom, i); paint(); }
        dragFrom = -1;
      });
      list.append(li);
    });
  };
  paint();
  openModal({
    title: harnessLabel(harness, t) + " · " + t("model_accounts.switch.title"),
    body: h("div", { class: "model-account-form" }, h("div", { class: "harness-switching" }, fields), h("p", { class: "settings-lead" }, t("model_accounts.switch.order_lead")), list),
    actions: [
      { label: t("action.cancel"), ghost: true },
      { label: t("action.save"), primary: true, onClick: () => saveSwitching(switchRequest(harness,
        { mode: mode.value, newSessions: pick.value, rows }), reload) },
    ],
  });
}

/** The switching line of a harness card: what happens when usage runs out, new sessions, order. */
function switchingControl(data, harness, reload) {
  const state = switchState(data, harness, { serverLabel: t("model_accounts.server_row") });
  const { mode, pick, fields } = switchingFields(harness, state);
  const save = () => saveSwitching(switchRequest(harness, { mode: mode.value, newSessions: pick.value, rows: state.rows }), reload);
  mode.addEventListener("change", save);
  pick.addEventListener("change", save);
  const used = state.rows.filter((r) => !r.excluded).length;
  return h("div", { class: "harness-switching", "data-harness-switching": harness },
    ...fields,
    h("button", { class: "btn sm ghost", type: "button", "data-switch-order-open": harness,
      title: t("model_accounts.switch.order_title", { harness: harnessLabel(harness, t) }),
      onclick: () => openSwitchOrder(data, harness, reload) }, icon("list", "sm"),
    `${t("model_accounts.switch.order")} · ${used}`));
}

/** The server-wide switching default, below the cards. */
export function switchDefaultField(getData, reload) {
  const mode = h("select", { class: "select", "data-switch-default-mode": "", "aria-label": t("model_accounts.switch.title") },
    ...SWITCH_MODES.map((m) => h("option", { value: m }, modeLabel(m))));
  const pick = h("select", { class: "select", "data-switch-default-new": "", "aria-label": t("model_accounts.switch.new_title") },
    ...NEW_SESSION_PICKS.map((p) => h("option", { value: p }, pickLabel(p))));
  const save = () => saveSwitching({ switching: { default: { mode: mode.value, new_sessions: pick.value } } }, reload);
  mode.addEventListener("change", save);
  pick.addEventListener("change", save);
  const el = h("div", { class: "settings-row", "data-switch-default": "" },
    h("div", { class: "settings-row-main" },
      h("div", { class: "settings-row-title" }, t("model_accounts.switch.default_title")),
      h("div", { class: "settings-row-desc" }, t("model_accounts.switch.default_hint"))),
    h("div", { class: "settings-row-control harness-switching" },
      h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.title")), mode),
      h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.new_title")), pick)));
  return {
    el,
    paint() {
      const def = getData()?.switching?.default || {};
      mode.value = def.mode || "ask";
      pick.value = def.new_sessions || "";
    },
  };
}

/**
 * The login methods of one harness, for the bottom of its card: the
 * server's own setup, the accounts, and "Add account".
 */
export function harnessAccountsSection(data, group, reload, { details = null } = {}) {
  const full = (data.accounts || []).length >= (data.max_accounts || 40);
  const add = h("button", { class: "btn sm", type: "button", disabled: full, "data-model-account-add": group.harness,
    onclick: () => openAccountForm(data, null, reload, { harness: group.harness }) }, icon("plus", "sm"), t("model_accounts.add"));
  return h("div", { class: "harness-accounts", "data-harness-accounts": group.harness },
    h("div", { class: "harness-accounts-head" },
      h("span", { class: "harness-accounts-title" }, icon("key", "sm"), t("model_accounts.section_title")),
      h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: group.accounts.length + 1 })),
      add),
    h("div", { class: "harness-accounts-list" },
      serverRow(data, group, reload, { details }),
      ...group.accounts.map((account) => accountRow(data, group, account, reload, { details }))),
    switchingControl(data, group.harness, reload));
}

/** The accounts' default proxy, below the cards. */
export function accountsProxyField(getData, reload) {
  const input = h("input", { class: "input mono", placeholder: "http://host:port", autocomplete: "off", spellcheck: "false",
    "aria-label": t("model_accounts.proxy_default"), "data-model-accounts-proxy": "" });
  const save = h("button", { class: "btn sm", type: "button" }, t("action.save"));
  save.addEventListener("click", async () => {
    save.disabled = true;
    try {
      reload(await api.saveModelAccountSettings({ proxy: input.value.trim() }));
      toast(t("model_accounts.saved"), "ok");
    } catch (err) {
      toast(err.message, "err");
    } finally {
      save.disabled = false;
    }
  });
  const el = h("div", { class: "settings-row" },
    h("div", { class: "settings-row-main" },
      h("div", { class: "settings-row-title" }, t("model_accounts.proxy_default")),
      h("div", { class: "settings-row-desc" }, t("model_accounts.proxy_default_hint"))),
    h("div", { class: "settings-row-control accounts-proxy-row" }, input, save));
  return {
    el,
    paint() {
      const data = getData();
      if (data && document.activeElement !== input) input.value = data.proxy || "";
    },
  };
}

// ------------------------------------------------------------ project defaults

export function projectModelAccountsPanel() {
  const host = h("div", { class: "settings-list", "data-project-model-accounts": "" }, h("div", { class: "muted", style: { padding: "8px 4px" } }, t("action.loading")));
  const panel = h("section", { class: "panel settings-panel", "data-project-model-accounts-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("model_accounts.project_title"))),
    h("p", { class: "settings-lead" }, t("model_accounts.project_lead")),
    host);
  const paint = (data) => {
    clear(host);
    const usable = data.accounts || [];
    const choices = data.can_edit ? (data.choices || []) : usable;
    if (!choices.length && !usable.length) {
      host.append(h("div", { class: "muted", style: { padding: "8px 4px" } }, t("model_accounts.project_none")));
      return;
    }
    for (const harness of HARNESSES) {
      const rows = choices.filter((item) => item.harness === harness);
      if (!rows.length) continue;
      const current = data.defaults?.[harness] || "";
      // "" follows the server-wide default; "server" is the server's own setup.
      const serverDefault = data.server_defaults?.[harness]?.label || t("model_accounts.option.server");
      const follow = t("model_accounts.option.follow", { label: serverDefault });
      if (!data.can_edit) {
        const name = current === "server" ? t("model_accounts.option.server")
          : rows.find((item) => item.id === current)?.label || follow;
        host.append(h("div", { class: "settings-row" },
          h("div", { class: "settings-row-main" }, h("div", { class: "settings-row-title" }, harnessLabel(harness, t))),
          h("div", { class: "settings-row-control" }, h("span", { class: "pill" }, name))));
        continue;
      }
      const select = h("select", { class: `select${current ? "" : " is-inherited"}`, "data-project-default": harness },
        h("option", { value: "" }, follow),
        h("option", { value: "server" }, t("model_accounts.option.server")),
        ...rows.map((item) => h("option", { value: item.id }, item.label)));
      select.value = current;
      select.addEventListener("change", async () => {
        select.classList.toggle("is-inherited", !select.value);
        select.disabled = true;
        try {
          paint(await api.saveProjectModelAccounts({ [harness]: select.value }));
          toast(t("model_accounts.saved"), "ok");
        } catch (err) {
          toast(err.message, "err");
          select.value = current;
          select.classList.toggle("is-inherited", !select.value);
        } finally {
          select.disabled = false;
        }
      });
      host.append(h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" }, h("div", { class: "settings-row-title" }, harnessLabel(harness, t))),
        h("div", { class: "settings-row-control" }, select)));
    }
    if (data.isolated && usable.some((item) => item.reason === "isolated")) {
      host.append(h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("model_accounts.isolated_hint"))));
    }
  };
  const load = () => api.projectModelAccounts().then(paint).catch((err) => {
    clear(host);
    host.append(h("div", { class: "muted" }, err.message));
  });
  load();
  const onGlobalChange = () => {
    if (!panel.isConnected) { window.removeEventListener("ark:model-accounts-changed", onGlobalChange); return; }
    load();
  };
  window.addEventListener("ark:model-accounts-changed", onGlobalChange);
  return panel;
}
