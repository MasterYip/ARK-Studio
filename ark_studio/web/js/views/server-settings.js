// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Server: what the machine ARK runs on provides
// (GET /api/server/settings, PATCH /api/server/settings/assistant,
// POST /api/server/settings/assistant/test, routes_serversettings.go):
// the global Assistant layer (editable by server operators, saved atomically
// to $ARK_PRIVATE_DIR/assistant.json and hot-reloaded immediately) and the
// read-only server environment summary.
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { confirmDialog, toast } from "../components.js";
import { userLabel } from "../users.js";

let pending = null;
// One request for both panels of a Settings page.
function load(force = false) {
  if (force) pending = null;
  if (!pending) {
    pending = api.serverSettings().finally(() => { setTimeout(() => { pending = null; }, 0); });
  }
  return pending;
}

const fact = (label, value, title = "") => h("div", { class: "sw-fact" },
  h("span", { class: "k" }, label), h("span", { class: "v mono", title }, value));

function failed(host, err) {
  clear(host);
  host.append(h("div", { class: "settings-note" }, icon("alert", "sm"), h("div", null, err.message)));
}

/** Where a global value comes from: assistant.json, a variable or the default. */
export function layerSource(source, envName) {
  if (source === "file") return ["settings.server.source_file", {}];
  if (source === "env") return ["settings.server.source_env", { name: envName || "" }];
  return ["settings.server.source_default", {}];
}

export function serverAssistantPanel(ctx = null, { onChange = null, onDirtyChange = null } = {}) {
  const notify = (msg, tone = "ok") => (ctx?.toast ? ctx.toast(msg, tone) : toast(msg, tone));
  const body = h("div", { class: "server-assistant-body", "data-server-assistant": "" },
    h("div", { class: "muted" }, t("action.loading")));

  const baseInput = h("input", { class: "input", type: "url", placeholder: "https://tokenhub.tencentmaas.com/v1" });
  const modelInput = h("input", { class: "input", type: "text", placeholder: "deepseek-v4.1-flash-1017" });
  const effortInheritOption = h("option", { value: "" }, t("settings.server.assistant_inherit"));
  const effortSelect = h("select", { class: "select" },
    effortInheritOption,
    ["low", "medium", "high", "max"].map((value) => h("option", { value }, // i18n-ignore: API values
      t(`settings.api.effort_${value}`))));
  const syncEffortStyle = () => {
    effortSelect.classList.toggle("is-inherited", !effortSelect.value);
  };
  effortSelect.addEventListener("change", syncEffortStyle);
  const permInheritOption = h("option", { value: "" }, t("settings.server.assistant_inherit"));
  const permSelect = h("select", { class: "select", "data-server-assistant-permission-mode": "" },
    permInheritOption,
    ["read_only", "read_write", "full_access"].map((value) => h("option", { value }, // i18n-ignore: API values
      t(`settings.api.permission_${value}`))));
  const syncPermStyle = () => {
    permSelect.classList.toggle("is-inherited", !permSelect.value);
  };
  permSelect.addEventListener("change", syncPermStyle);
  const timeoutInput = h("input", { class: "input", type: "number", min: "5", max: "600", step: "1", placeholder: "90" });
  const keyInput = h("input", { class: "input", type: "password", autocomplete: "new-password" });

  const baseHint = h("span", { class: "muted small" });
  const modelHint = h("span", { class: "muted small" });
  const effortHint = h("span", { class: "muted small" });
  const permHint = h("span", { class: "muted small" });
  const timeoutHint = h("span", { class: "muted small" });
  const keyHint = h("span", { class: "muted small" });
  const fileFact = h("div", { class: "settings-footnote" });
  const testResult = h("span", { class: "muted small" });

  const saveBtn = h("button", { class: "primary-btn sm", type: "button", "data-server-assistant-save": "" },
    icon("check", "sm"), t("action.save"));
  const testBtn = h("button", { class: "ghost-btn sm", type: "button", "data-server-assistant-test": "" },
    icon("sparkles", "sm"), t("settings.api.test"));
  const clearKeyBtn = h("button", { class: "ghost-btn sm danger", type: "button", hidden: true, "data-server-assistant-clear-key": "" },
    t("settings.server.assistant_clear_key"));

  let current = {};
  let savedForm = null;
  let dirty = false;
  const syncDirty = () => {
    if (!savedForm) return;
    const next = baseInput.value.trim() !== savedForm.base_url
      || modelInput.value.trim() !== savedForm.model
      || effortSelect.value !== savedForm.reasoning_effort
      || timeoutInput.value.trim() !== savedForm.timeout
      || keyInput.value.trim() !== "";
    if (next !== dirty) {
      dirty = next;
      onDirtyChange?.(dirty);
    }
  };
  for (const el of [baseInput, modelInput, timeoutInput, keyInput]) el.addEventListener("input", syncDirty);
  effortSelect.addEventListener("change", syncDirty);

  const sourceText = (field) => {
    const [k, params] = layerSource(current.sources?.[field], current.env_names?.[field]);
    return t(k, params);
  };

  const paintData = (data) => {
    current = data?.assistant || {};
    baseInput.value = current.sources?.base_url === "file" ? (current.base_url || "") : "";
    baseInput.placeholder = current.base_url || "https://tokenhub.tencentmaas.com/v1";
    modelInput.value = current.sources?.model === "file" ? (current.model || "") : "";
    modelInput.placeholder = current.model || "deepseek-v4.1-flash-1017";
    effortSelect.value = current.sources?.reasoning_effort === "file" ? (current.reasoning_effort || "") : "";
    const inheritedEffortVal = current.reasoning_effort && ["low", "medium", "high", "max"].includes(current.reasoning_effort)
      ? t(`settings.api.effort_${current.reasoning_effort}`) : (current.reasoning_effort || "");
    effortInheritOption.textContent = inheritedEffortVal
      ? t("settings.inherit_from_value", { source: sourceText("reasoning_effort"), value: inheritedEffortVal })
      : t("settings.server.assistant_inherit");
    syncEffortStyle();
    permSelect.value = current.sources?.permission_mode === "file" ? (current.permission_mode || "") : "";
    const curPerm = current.permission_mode && ["read_only", "read_write", "full_access"].includes(current.permission_mode)
      ? current.permission_mode : "read_write";
    const curPermLabel = t(`settings.api.permission_${curPerm}`);
    permInheritOption.textContent = t("settings.inherit_from_value", {
      source: sourceText("permission_mode"),
      value: curPermLabel,
    });
    syncPermStyle();
    timeoutInput.value = current.sources?.timeout === "file" && current.timeout != null ? String(current.timeout) : "";
    timeoutInput.placeholder = current.timeout != null ? String(current.timeout) : "90";
    keyInput.value = "";
    savedForm = {
      base_url: baseInput.value.trim(),
      model: modelInput.value.trim(),
      reasoning_effort: effortSelect.value,
      timeout: timeoutInput.value.trim(),
    };
    if (dirty) {
      dirty = false;
      onDirtyChange?.(false);
    }

    baseHint.textContent = `${current.base_url || ""} · ${sourceText("base_url")}`;
    modelHint.textContent = `${current.model || ""} · ${sourceText("model")}`;
    effortHint.textContent = `${current.reasoning_effort || ""} · ${sourceText("reasoning_effort")}`;
    permHint.textContent = `${curPermLabel} · ${sourceText("permission_mode")} — ${t("settings.api.permission_mode_help")}`;
    timeoutHint.textContent = `${current.timeout ?? 90}s · ${sourceText("timeout")}`;

    const keyText = !current.has_key ? t("settings.server.key_none")
      : current.key_source === "file" ? t("settings.server.key_file") : t("settings.server.key_env", { name: current.key_env || "" });
    keyHint.textContent = keyText;
    keyInput.placeholder = current.has_key
      ? t("settings.server.assistant_key_keep")
      : t("settings.server.assistant_key_placeholder");
    clearKeyBtn.hidden = current.key_source !== "file";

    clear(fileFact);
    fileFact.append(
      icon("file", "sm"),
      h("span", { title: current.file || "" },
        h("b", null, t("settings.server.file")), " ",
        h("code", null, current.file || "—"), " · ",
        t(current.file_present ? "settings.server.file_present" : "settings.server.file_missing")));

    if (!body.querySelector(".server-assistant-form")) {
      clear(body);
      const fieldRow = (label, inputEl, hintEl, full = false) => h("label", { class: `field${full ? " full" : ""}` },
        h("span", { class: "field-label" }, label),
        inputEl,
        hintEl);
      body.append(
        h("div", { class: "server-assistant-form assistant-api-grid" },
          fieldRow(t("settings.api.base_url"), baseInput, baseHint, true),
          fieldRow(t("tasks.models.label"), modelInput, modelHint),
          fieldRow(t("settings.api.effort"), effortSelect, effortHint),
          fieldRow(t("settings.server.assistant_timeout"), timeoutInput, timeoutHint),
          fieldRow(t("settings.api.permission_mode"), permSelect, permHint, true),
          fieldRow(t("settings.api.key"), keyInput, keyHint, true)),
        h("div", { class: "assistant-api-actions" },
          saveBtn,
          testBtn,
          clearKeyBtn,
          testResult),
        fileFact);
    }
  };

  const buildPayload = ({ clearKey = false } = {}) => {
    const payload = {
      base_url: baseInput.value.trim(),
      model: modelInput.value.trim(),
      reasoning_effort: effortSelect.value,
      permission_mode: permSelect.value,
      timeout: timeoutInput.value.trim(),
    };
    if (clearKey) payload.clear_api_key = true;
    else if (keyInput.value.trim()) payload.api_key = keyInput.value.trim();
    return payload;
  };

  saveBtn.onclick = async () => {
    saveBtn.disabled = true;
    testBtn.disabled = true;
    testResult.textContent = "";
    try {
      const data = await api.saveServerAssistant(buildPayload());
      paintData(data);
      onChange?.(data, { saved: true });
      notify(t("settings.server.assistant_saved"), "ok");
    } catch (err) {
      notify(err.message || t("simple_feed.error"), "err");
    } finally {
      saveBtn.disabled = false;
      testBtn.disabled = false;
    }
  };

  clearKeyBtn.onclick = async () => {
    if (!(await confirmDialog(t("settings.api.confirm_clear"), {
      title: t("settings.server.assistant_clear_key"),
      confirmLabel: t("settings.server.assistant_clear_key"),
      danger: true,
    }))) return;
    saveBtn.disabled = true;
    clearKeyBtn.disabled = true;
    testResult.textContent = "";
    try {
      const data = await api.saveServerAssistant({ clear_api_key: true });
      paintData(data);
      onChange?.(data, { saved: true });
      notify(t("settings.api.key_cleared"), "ok");
    } catch (err) {
      notify(err.message || t("simple_feed.error"), "err");
    } finally {
      saveBtn.disabled = false;
      clearKeyBtn.disabled = false;
    }
  };

  testBtn.onclick = async () => {
    testBtn.disabled = true;
    testResult.textContent = t("action.loading");
    try {
      const res = await api.testServerAssistant(buildPayload());
      const ms = res?.elapsed_ms != null ? ` (${res.elapsed_ms}ms)` : "";
      testResult.textContent = `${t("settings.server.assistant_test_ok", { model: res?.model || current.model || "" })}${ms}`;
      notify(testResult.textContent, "ok");
    } catch (err) {
      testResult.textContent = t("settings.api.test_failed", { error: err.message || t("simple_feed.error") });
      notify(testResult.textContent, "err");
    } finally {
      testBtn.disabled = false;
    }
  };

  load().then((data) => {
    paintData(data);
    onChange?.(data, { saved: false });
  }).catch((err) => failed(body, err));

  return h("section", { class: "panel settings-panel", "data-server-assistant-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.server.assistant_title"))),
    h("p", { class: "settings-lead" }, t("settings.server.assistant_lead")),
    body);
}

export function serverEnvironmentPanel() {
  const facts = h("div", { class: "sw-facts", "data-server-env": "" }, h("div", { class: "muted" }, t("action.loading")));
  const keys = h("div", { class: "row tight settings-server-keys" });
  load().then((data) => {
    const env = data.environment || {};
    clear(facts);
    facts.append(
      fact(t("settings.server.mode"), t(env.mode === "local" ? "settings.server.mode_local" : "settings.server.mode_server")),
      fact(t("settings.server.version"), env.version || "—"),
      fact(t("settings.server.platform"), env.platform || "—"),
      fact(t("settings.server.private_dir"), env.private_dir || "—", env.private_dir || ""),
      fact(t("settings.server.projects_root"), env.projects_root || "—", env.projects_root || ""),
      fact(t("settings.server.proxy"), env.proxy_var ? t("settings.server.proxy_from", { name: env.proxy_var }) : t("settings.server.proxy_none")));
    clear(keys);
    for (const item of env.key_envs || []) {
      keys.append(h("span", { class: `pill ${item.set ? "ok" : ""}`.trim(), "data-key-env": item.name,
        title: t(item.set ? "settings.server.key_env_set" : "settings.server.key_env_unset") }, item.name));
    }
  }).catch((err) => failed(facts, err));
  return h("section", { class: "panel settings-panel", "data-server-env-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("settings.server.env_title")),
      h("span", { class: "pill" }, t("settings.server.read_only"))),
    h("p", { class: "settings-lead" }, t("settings.server.env_lead")),
    facts,
    h("div", { class: "settings-sub" }, t("settings.server.key_envs")),
    h("p", { class: "settings-lead" }, t("settings.server.key_envs_hint")),
    keys);
}

/**
 * Settings › Admin › Server status › Terminal: server-wide interactive terminal
 * switch, default Linux terminal account, and member own-account link approvals
 * (moved out of Admin › Accounts so server-wide config lives under Server status).
 */
export function serverTerminalPanel(ctx = null) {
  const notify = (msg, tone = "ok") => (ctx?.toast ? ctx.toast(msg, tone) : toast(msg, tone));
  const body = h("div", { class: "stack", style: { gap: "10px" } },
    h("div", { class: "muted" }, t("action.loading")));
  const section = h("section", { class: "panel settings-panel", "data-admin-terminal": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("admin.terminal.title"))),
    body);
  const row = (...children) => h("div", { class: "admin-item-row" }, ...children);
  const pill = (text, kind = "") => h("span", { class: `pill ${kind}`.trim() }, text);

  async function save(payload) {
    try {
      const res = await api.saveTerminalSettings(payload);
      render(res?.terminal || null);
      notify(t("toast.saved"), "ok");
    } catch (err) {
      notify(err?.message || String(err), "err");
      await refresh();
    }
  }

  function terminalLinks(links) {
    if (!links.length) return [];
    const decide = (link, approve) => save({
      link: { username: link.username, account: link.account, approve },
    });
    return [
      h("div", { class: "settings-sub" }, t("admin.terminal.links")),
      h("p", { class: "settings-lead" }, t("admin.terminal.links_hint")),
      ...links.map((link) => row(
        h("b", null, userLabel(link.username)),
        h("code", null, link.account),
        link.status === "pending"
          ? pill(t("admin.terminal.link_pending", { names: (link.claimed_by || []).map(userLabel).join(", ") }), "warn")
          : pill(t("admin.terminal.link_linked"), "ok"),
        h("span", { class: "spacer" }),
        link.status === "pending" ? h("button", {
          class: "ghost-btn sm", type: "button", "data-terminal-approve": link.username,
          onclick: () => decide(link, true),
        }, t("admin.terminal.link_approve")) : null,
        h("button", {
          class: "ghost-btn sm", type: "button", "data-terminal-remove": link.username,
          onclick: () => decide(link, false),
        }, t(link.status === "pending" ? "admin.terminal.link_reject" : "admin.terminal.link_remove")))),
    ];
  }

  function render(data) {
    clear(body);
    if (!data) {
      body.append(h("div", { class: "muted small" }, t("settings.gpu.unavailable")));
      return;
    }
    const toggle = h("input", {
      type: "checkbox", checked: Boolean(data.enabled), "data-terminal-enabled": "",
      onchange: () => save({ enabled: toggle.checked }),
    });
    const account = h("input", {
      class: "input", type: "text", value: data.account || "", spellcheck: false, autocomplete: "off",
      placeholder: t("admin.terminal.account_placeholder"), "aria-label": t("admin.terminal.account"),
      style: { width: "220px" }, "data-terminal-account": "",
    });
    const accountRow = data.accounts_supported ? h("div", { class: "settings-row" },
      h("div", { class: "settings-row-main" },
        h("div", { class: "settings-row-title" }, t("admin.terminal.account")),
        h("div", { class: "settings-row-desc" }, t("admin.terminal.account_hint"))),
      h("div", { class: "settings-row-control" }, account, h("button", {
        class: "ghost-btn sm", type: "button",
        onclick: () => save({ account: account.value.trim() }),
      }, t("admin.terminal.save")))) : null;
    body.append(
      h("div", { class: "settings-list" },
        h("label", { class: "settings-toggle-row" }, toggle,
          h("div", { class: "settings-toggle-copy" },
            h("span", { class: "settings-toggle-title" }, t("admin.terminal.enable")),
            h("span", { class: "settings-toggle-desc" }, t("admin.terminal.enable_hint")))),
        accountRow),
      data.server_is_root ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("admin.terminal.root_warning"))) : null,
      !data.server_is_root && data.server_can_sudo ? h("div", { class: "settings-note warn" }, icon("alert", "sm"),
        h("div", null, t("admin.terminal.sudo_warning"))) : null,
      ...terminalLinks(data.links || []));
  }

  async function refresh() {
    try {
      const res = await api.terminalSettings();
      render(res?.terminal || null);
    } catch (err) {
      failed(body, err);
    }
  }
  refresh();
  return section;
}
