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
import { addModelToList, removeModelFromList, resolveLayerModelsState } from "../assistant-models-model.js";
import { makeSourceBadge, renderAssistantSummaryCard } from "../assistant-models-ui.js";
import { openAssistantConfigModal } from "../assistant-models-modal.js";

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

  let current = {};
  const sourceText = (field) => {
    const [k, params] = layerSource(current.sources?.[field], current.env_names?.[field]);
    return t(k, params);
  };
  const effortLabel = (v) => (["low", "medium", "high", "max"].includes(v) ? t(`settings.api.effort_${v}`) : (v || ""));
  const permLabel = (v) => (["read_only", "read_write", "full_access"].includes(v) ? t(`settings.api.permission_${v}`) : (v || ""));

  const saveGlobalPatch = async (patch) => {
    const data = await api.saveServerAssistant(patch);
    paintData(data);
    onChange?.(data, { saved: true });
    onDirtyChange?.(false);
    if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent("ark:assistant-config-saved"));
    notify(t("settings.server.assistant_saved"), "ok");
    return data;
  };

  const openGlobalModal = ({ focusModels = false } = {}) => {
    const curEffort = effortLabel(current.reasoning_effort);
    const curPerm = ["read_only", "read_write", "full_access"].includes(current.permission_mode)
      ? current.permission_mode : "read_write";
    const ownFile = (field) => current.sources?.[field] === "file";

    openAssistantConfigModal({
      layer: "global",
      title: t("settings.server.assistant_title"),
      focusModels,
      notify,
      initial: {
        base_url: ownFile("base_url") ? (current.base_url || "") : "",
        model: ownFile("model") ? (current.model || "") : "",
        models: Array.isArray(current.models) ? current.models : [],
        reasoning_effort: ownFile("reasoning_effort") ? (current.reasoning_effort || "") : "",
        permission_mode: ownFile("permission_mode") ? (current.permission_mode || "") : "",
        timeout: ownFile("timeout") && current.timeout != null ? String(current.timeout) : "",
      },
      placeholders: {
        base_url: current.base_url || "https://tokenhub.tencentmaas.com/v1",
        model: current.model || "deepseek-v4.1-flash-1017",
        effortLabel: curEffort
          ? t("settings.inherit_from_value", { source: sourceText("reasoning_effort"), value: curEffort })
          : t("settings.server.assistant_inherit"),
        permLabel: t("settings.inherit_from_value", { source: sourceText("permission_mode"), value: permLabel(curPerm) }),
        timeout: current.timeout != null ? String(current.timeout) : "90",
        key: current.has_key ? t("settings.server.assistant_key_keep") : t("settings.server.assistant_key_placeholder"),
      },
      sources: {
        base_url: current.sources?.base_url || "default",
        model: current.sources?.model || "default",
        effort: current.sources?.reasoning_effort || "default",
        permission_mode: current.sources?.permission_mode || "default",
        key: current.has_key ? (current.key_source === "env" ? "global" : "none") : "none",
        keyOwn: current.key_source === "file",
      },
      inherited: {
        base_url: current.base_url || "",
        model: current.model || "",
      },
      onTest: async (draft) => {
        const bodyDraft = {
          base_url: draft.base_url,
          model: draft.model,
          reasoning_effort: draft.reasoning_effort,
          timeout: draft.timeout,
        };
        if (draft.api_key) bodyDraft.api_key = draft.api_key;
        return api.testServerAssistant(bodyDraft);
      },
      onSave: async (draft) => {
        try {
          const payload = {
            base_url: draft.base_url,
            model: draft.model,
            reasoning_effort: draft.reasoning_effort,
            permission_mode: draft.permission_mode,
            timeout: draft.timeout,
          };
          if (draft.api_key) payload.api_key = draft.api_key;
          if (draft.models_touched) payload.models = draft.models;
          await saveGlobalPatch(payload);
          return true;
        } catch (err) {
          notify(err.message || t("simple_feed.error"), "err");
          return false;
        }
      },
    });
  };

  const paintData = (data) => {
    current = data?.assistant || {};
    onDirtyChange?.(false);
    clear(body);

    const curPerm = ["read_only", "read_write", "full_access"].includes(current.permission_mode)
      ? current.permission_mode : "read_write";
    const keyText = !current.has_key ? t("settings.server.key_none")
      : current.key_source === "file" ? t("settings.server.key_file") : t("settings.server.key_env", { name: current.key_env || "" });
    const modelsState = resolveLayerModelsState({
      layer: "global",
      ownModels: Array.isArray(current.models) ? current.models : [],
      defaultModel: current.model || "",
    });
    const fileFact = h("div", { class: "settings-footnote" },
      icon("file", "sm"),
      h("span", { title: current.file || "" },
        h("b", null, t("settings.server.file")), " ",
        h("code", null, current.file || "—"), " · ",
        t(current.file_present ? "settings.server.file_present" : "settings.server.file_missing")));

    const card = renderAssistantSummaryCard({
      layer: "global",
      configured: Boolean(current.has_key),
      summaryRows: [
        {
          label: t("settings.api.base_url"),
          value: current.base_url || "",
          mono: true,
          badge: makeSourceBadge({ own: current.sources?.base_url === "file", customText: sourceText("base_url") }),
        },
        {
          label: t("settings.api.key"),
          value: keyText,
          badge: makeSourceBadge({ own: current.key_source === "file", customText: current.key_source === "file" ? t("settings.server.source_file") : (current.has_key ? t("settings.server.source_env", { name: current.key_env || "" }) : t("settings.source_none")) }),
        },
        {
          label: t("settings.api.default_model_label"),
          value: current.model || "",
          mono: true,
          badge: makeSourceBadge({ own: current.sources?.model === "file", customText: sourceText("model") }),
        },
        {
          label: t("settings.api.effort"),
          value: effortLabel(current.reasoning_effort),
          badge: makeSourceBadge({ own: current.sources?.reasoning_effort === "file", customText: sourceText("reasoning_effort") }),
        },
        {
          label: t("settings.api.permission_mode"),
          value: permLabel(curPerm),
          badge: makeSourceBadge({ own: current.sources?.permission_mode === "file", customText: sourceText("permission_mode") }),
        },
        {
          label: t("settings.server.assistant_timeout"),
          value: `${current.timeout ?? 90}s`,
          mono: true,
          badge: makeSourceBadge({ own: current.sources?.timeout === "file", customText: sourceText("timeout") }),
        },
      ],
      models: modelsState.activeModels,
      ownModels: modelsState.ownModels,
      defaultModel: current.model || "",
      modelsSourceBadge: makeSourceBadge({
        own: modelsState.ownModels.length > 0,
        customText: modelsState.ownModels.length ? t("settings.server.source_file") : t("settings.source_default"),
      }),
      canClearKey: current.key_source === "file",
      keyLabel: t("settings.server.assistant_clear_key"),
      footnote: fileFact,
      getBaseUrl: () => current.base_url || "",
      onEdit: () => openGlobalModal({ focusModels: false }),
      onManageModels: () => openGlobalModal({ focusModels: true }),
      onTest: async () => {
        try {
          const res = await api.testServerAssistant({});
          const ms = res?.elapsed_ms != null ? ` (${res.elapsed_ms}ms)` : "";
          notify(`${t("settings.server.assistant_test_ok", { model: res?.model || current.model || "" })}${ms}`, "ok");
        } catch (err) {
          notify(t("settings.api.test_failed", { error: err.message || t("simple_feed.error") }), "err");
        }
      },
      onClearKey: async () => {
        if (!(await confirmDialog(t("settings.api.confirm_clear"), {
          title: t("settings.server.assistant_clear_key"),
          confirmLabel: t("settings.server.assistant_clear_key"),
          danger: true,
        }))) return;
        try {
          const updated = await api.saveServerAssistant({ clear_api_key: true });
          paintData(updated);
          onChange?.(updated, { saved: true });
          if (typeof window !== "undefined") window.dispatchEvent(new CustomEvent("ark:assistant-config-saved"));
          notify(t("settings.api.key_cleared"), "ok");
        } catch (err) {
          notify(err.message || t("simple_feed.error"), "err");
        }
      },
      onSetDefaultModel: async (m) => {
        try { await saveGlobalPatch({ model: m }); } catch (err) { notify(err.message || t("simple_feed.error"), "err"); }
      },
      onAddModel: async (m) => {
        const res = addModelToList(modelsState.ownModels.length ? modelsState.ownModels : modelsState.activeModels, m);
        if (!res.valid) { notify(t("settings.api.model_invalid"), "err"); return; }
        try { await saveGlobalPatch({ models: res.list }); } catch (err) { notify(err.message || t("simple_feed.error"), "err"); }
      },
      onRemoveModel: async (m) => {
        const next = removeModelFromList(modelsState.ownModels, m);
        try { await saveGlobalPatch({ models: next.length ? next : null }); } catch (err) { notify(err.message || t("simple_feed.error"), "err"); }
      },
    });
    body.append(card);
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
    body.append(...[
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
      ...terminalLinks(data.links || []),
    ].filter(Boolean));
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
