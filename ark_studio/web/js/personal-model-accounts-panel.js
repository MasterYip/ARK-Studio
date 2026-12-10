// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Personal coding agent model accounts (T-0527): global across all projects,
// backed by /api/personal/model-accounts (GET/POST/PATCH/DELETE).

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { projectRequest } from "./api.js";
import { confirmDialog, toast } from "./components.js";
import { HARNESSES, harnessLabel } from "./model-accounts-model.js";

const BASE_PATH = "/api/personal/model-accounts";

export const personalModelAccountsApi = {
  list: () => projectRequest("", BASE_PATH, { noCache: true }),
  create: (body) => projectRequest("", BASE_PATH, { method: "POST", body, write: false }),
  saveSettings: (body) => projectRequest("", BASE_PATH, { method: "PATCH", body, write: false }),
  update: (id, body) => projectRequest("", `${BASE_PATH}/${encodeURIComponent(id)}`, { method: "PATCH", body, write: false }),
  remove: (id) => projectRequest("", `${BASE_PATH}/${encodeURIComponent(id)}`, { method: "DELETE", write: false }),
};

function notifyChanged() {
  try { window.dispatchEvent(new CustomEvent("ark:model-accounts-changed")); } catch { /* headless */ }
}

/**
 * Personal coding agent accounts panel for Settings › Personal › My coding agents.
 * Global across all projects; never restricted by projectOnly.
 */
export function personalModelAccountsPanel(ctx = null) {
  const notify = (msg, kind = "ok") => (ctx?.toast ? ctx.toast(msg, kind) : toast(msg, kind));
  const listHost = h("div", { class: "stack", "data-personal-model-accounts": "" },
    h("div", { class: "muted", style: { padding: "8px 4px" } }, t("action.loading")));
  const preferInput = h("input", { type: "checkbox", "data-prefer-personal": "" });
  const formHost = h("div", { class: "personal-ma-form", hidden: true });
  let currentData = null;
  let editingId = "";

  const harnessSelect = h("select", { class: "select", "data-personal-ma-harness": "" },
    ...HARNESSES.map((id) => h("option", { value: id }, harnessLabel(id, t))));
  const labelInput = h("input", { class: "input", type: "text", autocomplete: "off",
    placeholder: t("personal_model_accounts.label_placeholder"), "data-personal-ma-label": "" });
  const keyInput = h("input", { class: "input mono", type: "password", autocomplete: "new-password",
    placeholder: t("personal_model_accounts.key_placeholder"), "data-personal-ma-key": "" });
  const baseInput = h("input", { class: "input mono", type: "text", autocomplete: "off", spellcheck: "false",
    placeholder: "https://api.example.com/v1", "data-personal-ma-base": "" });
  const defaultInput = h("input", { type: "checkbox", checked: true, "data-personal-ma-default": "" });
  const formTitle = h("h4", { style: { margin: "0 0 8px" } });
  const submitBtn = h("button", { class: "primary-btn sm", type: "button", "data-personal-ma-submit": "" });
  const cancelBtn = h("button", { class: "ghost-btn sm", type: "button" }, t("action.cancel"));

  function closeForm() {
    editingId = "";
    formHost.hidden = true;
    labelInput.value = "";
    keyInput.value = "";
    baseInput.value = "";
    defaultInput.checked = true;
    harnessSelect.disabled = false;
  }

  function openForm(account = null) {
    editingId = account ? account.id : "";
    formTitle.textContent = account ? t("personal_model_accounts.edit_title") : t("personal_model_accounts.add_title");
    submitBtn.textContent = account ? t("action.save") : t("model_accounts.add");
    harnessSelect.value = account?.harness || HARNESSES[0];
    harnessSelect.disabled = Boolean(account);
    labelInput.value = account?.label || "";
    keyInput.value = "";
    keyInput.placeholder = account?.api_key_hint
      ? t("personal_model_accounts.key_keep_hint", { hint: account.api_key_hint })
      : t("personal_model_accounts.key_placeholder");
    baseInput.value = account?.base_url || "";
    defaultInput.checked = account ? Boolean(account.is_default) : true;
    formHost.hidden = false;
    labelInput.focus();
  }

  cancelBtn.addEventListener("click", closeForm);
  submitBtn.addEventListener("click", async () => {
    const label = labelInput.value.trim();
    if (!label) { notify(t("personal_model_accounts.label_required"), "err"); return; }
    const apiKey = keyInput.value.trim();
    if (!editingId && !apiKey) { notify(t("personal_model_accounts.key_required"), "err"); return; }
    submitBtn.disabled = true;
    try {
      const payload = {
        label,
        base_url: baseInput.value.trim(),
        set_default: defaultInput.checked,
      };
      if (apiKey) payload.api_key = apiKey;
      const data = editingId
        ? await personalModelAccountsApi.update(editingId, payload)
        : await personalModelAccountsApi.create({ ...payload, harness: harnessSelect.value, method: "api_key" });
      closeForm();
      paint(data);
      notifyChanged();
      notify(t(editingId ? "model_accounts.saved" : "model_accounts.added"), "ok");
    } catch (err) {
      notify(err.message, "err");
    } finally {
      submitBtn.disabled = false;
    }
  });

  formHost.append(
    formTitle,
    h("div", { class: "stack", style: { gap: "8px" } },
      h("label", { class: "field" }, h("span", null, t("personal_model_accounts.agent")), harnessSelect),
      h("label", { class: "field" }, h("span", null, t("personal_model_accounts.label")), labelInput),
      h("label", { class: "field" }, h("span", null, t("personal_model_accounts.api_key")), keyInput),
      h("label", { class: "field" }, h("span", null, t("personal_model_accounts.base_url")), baseInput),
      h("label", { class: "settings-toggle-row" }, defaultInput,
        h("span", { class: "settings-toggle-title" }, t("personal_model_accounts.set_default"))),
      h("div", { class: "row tight" }, submitBtn, cancelBtn)));

  preferInput.addEventListener("change", async () => {
    const prev = !preferInput.checked;
    preferInput.disabled = true;
    try {
      paint(await personalModelAccountsApi.saveSettings({ prefer_personal: preferInput.checked }));
      notifyChanged();
      notify(t("model_accounts.saved"), "ok");
    } catch (err) {
      preferInput.checked = prev;
      notify(err.message, "err");
    } finally {
      preferInput.disabled = false;
    }
  });

  function renderRow(account) {
    const isDef = Boolean(account.is_default);
    const metaParts = [harnessLabel(account.harness, t)];
    if (account.api_key_hint) metaParts.push(account.api_key_hint);
    else if (account.key_env) metaParts.push(account.key_env);
    if (account.base_url) metaParts.push(account.base_url);
    const defBtn = h("button", {
      class: "ghost-btn sm", type: "button", "data-personal-ma-default-btn": account.id,
      onclick: async () => {
        defBtn.disabled = true;
        try {
          paint(await personalModelAccountsApi.update(account.id, { set_default: !isDef }));
          notifyChanged();
          notify(t("model_accounts.default_set"), "ok");
        } catch (err) { notify(err.message, "err"); } finally { defBtn.disabled = false; }
      },
    }, t(isDef ? "personal_model_accounts.unset_default" : "model_accounts.make_default"));
    const editBtn = h("button", {
      class: "ghost-btn sm", type: "button", "data-personal-ma-edit": account.id,
      onclick: () => openForm(account),
    }, t("action.edit"));
    const delBtn = h("button", {
      class: "ghost-btn sm danger", type: "button", "data-personal-ma-delete": account.id,
      onclick: async () => {
        if (!await confirmDialog(t("personal_model_accounts.delete_confirm", { name: account.label }),
          { title: t("action.delete"), confirmLabel: t("action.delete"), danger: true })) return;
        delBtn.disabled = true;
        try {
          paint(await personalModelAccountsApi.remove(account.id));
          notifyChanged();
          notify(t("personal_model_accounts.deleted"), "ok");
        } catch (err) { notify(err.message, "err"); } finally { delBtn.disabled = false; }
      },
    }, icon("trash", "sm"), t("action.delete"));
    return h("div", { class: "settings-row", "data-personal-ma-row": account.id },
      h("div", { class: "settings-row-main" },
        h("div", { class: "settings-row-title row tight" },
          h("span", null, account.label),
          isDef ? h("span", { class: "pill ok" }, t("model_accounts.default_badge")) : null),
        h("div", { class: "settings-row-desc mono" }, metaParts.join(" · "))),
      h("div", { class: "settings-row-control row tight" }, defBtn, editBtn, delBtn));
  }

  function paint(data) {
    currentData = data || { accounts: [], defaults: {}, prefer_personal: true };
    preferInput.checked = currentData.prefer_personal !== false;
    clear(listHost);
    const accounts = currentData.accounts || [];
    if (!accounts.length) {
      listHost.append(h("div", { class: "muted", style: { padding: "8px 4px" } }, t("personal_model_accounts.empty")));
      return;
    }
    for (const account of accounts) listHost.append(renderRow(account));
  }

  const load = () => personalModelAccountsApi.list().then(paint).catch((err) => {
    clear(listHost);
    listHost.append(h("div", { class: "muted" }, err.message));
  });

  const addBtn = h("button", { class: "ghost-btn sm", type: "button", "data-personal-ma-add": "",
    onclick: () => openForm(null) }, icon("plus", "sm"), t("model_accounts.add"));

  const panel = h("section", { class: "panel settings-panel", "data-personal-model-accounts-panel": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("personal_model_accounts.title")),
      h("div", { class: "panel-head-actions" }, addBtn)),
    h("p", { class: "settings-lead" }, t("personal_model_accounts.lead")),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row" }, preferInput,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("personal_model_accounts.prefer_title")),
          h("span", { class: "settings-toggle-desc" }, t("personal_model_accounts.prefer_hint"))))),
    formHost,
    listHost);

  load();
  return panel;
}
