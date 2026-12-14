// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Personal coding agent model accounts (T-0527 / T-0590): global across all
// projects, backed by /api/personal/model-accounts (GET/POST/PATCH/DELETE +
// OAuth login terminal / signout / models / quota).
// Uses the shared AccountRow, openAccountForm, and openLoginDialog primitives
// from model-account-manager.js so Personal matches Server and Project pools.

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { projectRequest, tabProjectId } from "./api.js";
import { toast } from "./components.js";
import { HARNESSES, harnessLabel, groupAccountsByHarness } from "./model-accounts-model.js";
import {
  personalPoolAdapter, notifyModelAccountsChanged, openAccountForm, accountRow,
  effectiveResolutionBanner,
} from "./model-account-manager.js";
import { refreshHarnessQuotasButton } from "./quota-bar.js";

const BASE_PATH = "/api/personal/model-accounts";
const enc = (value) => encodeURIComponent(value);

export const personalModelAccountsApi = {
  list: (projectId = "") => projectRequest("", `${BASE_PATH}${projectId ? `?project=${enc(projectId)}` : ""}`, { noCache: true }),
  create: (body) => projectRequest("", BASE_PATH, { method: "POST", body, write: false }),
  saveSettings: (body) => projectRequest("", BASE_PATH, { method: "PATCH", body, write: false }),
  update: (id, body) => projectRequest("", `${BASE_PATH}/${enc(id)}`, { method: "PATCH", body, write: false }),
  remove: (id) => projectRequest("", `${BASE_PATH}/${enc(id)}`, { method: "DELETE", write: false }),
  login: (id, body = {}) => projectRequest("", `${BASE_PATH}/${enc(id)}/login`, { method: "POST", body, write: false }),
  loginTicket: (tid) => projectRequest("", `${BASE_PATH}/login/${enc(tid)}/ticket`, { method: "POST", body: {}, write: false }),
  loginKill: (tid) => projectRequest("", `${BASE_PATH}/login/${enc(tid)}/kill`, { method: "POST", body: {}, write: false }),
  signout: (id) => projectRequest("", `${BASE_PATH}/${enc(id)}/signout`, { method: "POST", body: {}, write: false }),
  refreshModels: (id) => projectRequest("", `${BASE_PATH}/${enc(id)}/models`, { method: "POST", body: {}, write: false }),
  refreshQuota: (id) => projectRequest("", `${BASE_PATH}/${enc(id)}/quota`, { method: "POST", body: {}, write: false }),
};

/**
 * Personal coding agent accounts panel for Settings › Personal › My coding agents.
 * Global across all projects; never restricted by projectOnly.
 */
export function personalModelAccountsPanel(ctx = null) {
  const notify = (msg, kind = "ok") => (ctx?.toast ? ctx.toast(msg, kind) : toast(msg, kind));
  const getProjectId = () => ctx?.S?.project?.id || tabProjectId() || "";
  const adapter = personalPoolAdapter(getProjectId);
  const previewHost = h("div", { class: "stack" });
  const listHost = h("div", { class: "stack", "data-personal-model-accounts": "" },
    h("div", { class: "muted", style: { padding: "8px 4px" } }, t("action.loading")));
  const preferInput = h("input", { type: "checkbox", "data-prefer-personal": "" });
  let currentData = { accounts: [], defaults: {}, prefer_personal: true, harnesses: HARNESSES };

  const load = () => adapter.list().then(paint).catch((err) => {
    clear(previewHost);
    clear(listHost);
    listHost.append(h("div", { class: "muted" }, err.message));
  });

  const reload = async (payload) => {
    if (payload && Array.isArray(payload.accounts)) {
      paint(payload);
    } else {
      await load();
    }
    notifyModelAccountsChanged();
  };

  const openAdd = (fixedHarness = "") => openAccountForm(currentData, null, reload, {
    adapter,
    harness: fixedHarness,
    title: t("personal_model_accounts.add_title"),
    showDefaultToggle: true,
    defaultChecked: true,
    defaultLabel: t("personal_model_accounts.set_default"),
  });

  preferInput.addEventListener("change", async () => {
    const prev = !preferInput.checked;
    preferInput.disabled = true;
    try {
      await reload(await personalModelAccountsApi.saveSettings({ prefer_personal: preferInput.checked }));
      notify(t("model_accounts.saved"), "ok");
    } catch (err) {
      preferInput.checked = prev;
      notify(err.message, "err");
    } finally {
      preferInput.disabled = false;
    }
  });

  function paint(data) {
    currentData = data || { accounts: [], defaults: {}, prefer_personal: true, harnesses: HARNESSES };
    preferInput.checked = currentData.prefer_personal !== false;
    clear(previewHost);
    clear(listHost);
    const harnesses = Array.isArray(currentData.harnesses) && currentData.harnesses.length ? currentData.harnesses : HARNESSES;
    const preview = effectiveResolutionBanner(currentData.effective_resolution, { harnesses });
    if (preview) previewHost.append(preview);

    const accounts = Array.isArray(currentData.accounts) ? currentData.accounts : [];
    if (!accounts.length) {
      listHost.append(h("div", { class: "muted", style: { padding: "8px 4px" } }, t("personal_model_accounts.empty")));
      return;
    }
    const groups = groupAccountsByHarness(accounts, harnesses);
    for (const { harness, accounts: rows } of groups) {
      const addForHarness = h("button", {
        class: "btn sm ghost", type: "button", "data-personal-ma-add-harness": harness,
        onclick: () => openAdd(harness),
      }, icon("plus", "sm"), t("model_accounts.add"));
      const refreshAll = refreshHarnessQuotasButton(rows, adapter, reload);
      listHost.append(h("div", { class: "harness-accounts", "data-personal-harness-accounts": harness },
        h("div", { class: "harness-accounts-head" },
          h("span", { class: "harness-accounts-title" }, harnessLabel(harness, t)),
          h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: rows.length })),
          refreshAll, addForHarness),
        h("div", { class: "harness-accounts-list" },
          ...rows.map((account) => {
            const isDef = Boolean(account.is_default) || currentData.defaults?.[harness] === account.id;
            return accountRow(currentData, account, reload, {
              adapter,
              harness,
              canEdit: true,
              isDefault: isDef,
              defaultTitle: t("personal_model_accounts.set_default"),
              onSetDefault: async (on) => {
                const out = await personalModelAccountsApi.update(account.id, { set_default: Boolean(on) });
                notify(t(on ? "model_accounts.default_set" : "model_accounts.default_unset"), "ok");
                await reload(out);
              },
              editOptions: {
                title: t("personal_model_accounts.edit_title"),
                showDefaultToggle: true,
                defaultChecked: isDef,
                defaultLabel: t("personal_model_accounts.set_default"),
              },
              rowAttrs: { "data-personal-ma-row": account.id },
            });
          }))));
    }
  }

  const addBtn = h("button", {
    class: "btn sm", type: "button", "data-personal-ma-add": "",
    onclick: () => openAdd(""),
  }, icon("plus", "sm"), t("model_accounts.add"));

  const panel = h("section", { class: "panel settings-panel", "data-personal-model-accounts-panel": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("personal_model_accounts.title")),
      h("div", { class: "panel-head-actions" }, addBtn)),
    h("p", { class: "settings-lead" }, t("personal_model_accounts.lead")),
    h("p", { class: "settings-hint-line", "data-pools-independent-hint": "" }, icon("info", "sm"), t("model_accounts.pools_independent_hint")),
    h("div", { class: "settings-list" },
      h("label", { class: "settings-toggle-row" }, preferInput,
        h("div", { class: "settings-toggle-copy" },
          h("span", { class: "settings-toggle-title" }, t("personal_model_accounts.prefer_title")),
          h("span", { class: "settings-toggle-desc" }, t("personal_model_accounts.prefer_hint"))))),
    previewHost,
    listHost);

  load();
  const onGlobalChange = () => {
    if (!panel.isConnected) { window.removeEventListener("ark:model-accounts-changed", onGlobalChange); return; }
    load();
  };
  window.addEventListener("ark:model-accounts-changed", onGlobalChange);
  return panel;
}
