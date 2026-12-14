// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Server accounts made personal (T-0586; modelaccounts/host.go,
// routes_modelaccounts_host.go).
//
// Every server or project account row in Settings › Agent providers, the
// server's own sign-in entries (~/.codex, ~/.claude, ...) included, can be
// made the personal account of one user: same id and folder, no new
// sign-in.  The pure helpers live in model-accounts-model.js (tested in
// model_accounts_host.test.mjs).

import { h } from "./dom.js";
import { t as translate } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal, confirmDialog, toast } from "./components.js";
import { ownerChoices, harnessLabel } from "./model-accounts-model.js";

function ownerSelect(data, current) {
  const select = h("select", { class: "input", "data-host-owner": "" },
    h("option", { value: "" }, translate("model_accounts.host.owner_pick")),
    ...ownerChoices(data).map((c) => h("option", { value: c.value, selected: c.value === current }, c.label)));
  return select;
}

/** Opens "Make personal…" for a server account. */
export function openToPersonalForm(data, account, reload) {
  const owner = ownerSelect(data, "");
  const error = h("div", { class: "session-hint danger" });
  openModal({
    title: translate("model_accounts.personal.title", { label: account.label }),
    body: h("div", { class: "model-account-form" },
      h("p", { class: "settings-lead" }, translate("model_accounts.personal.lead")),
      h("div", { class: "field full" }, h("label", null, translate("model_accounts.host.owner")), owner),
      error),
    actions: [
      { label: translate("action.cancel"), ghost: true },
      { label: translate("model_accounts.personal.confirm"), primary: true, onClick: async () => {
        if (!owner.value) {
          error.textContent = translate("model_accounts.host.owner_required");
          return false;
        }
        const name = owner.selectedOptions[0]?.textContent || owner.value;
        if (!await confirmDialog(translate("model_accounts.personal.confirm_text", { label: account.label, name }),
          { title: translate("model_accounts.personal.menu"), confirmLabel: translate("model_accounts.personal.confirm") })) return false;
        try {
          reload(await api.modelAccountAction(account.id, "personal", { owner: owner.value }));
          toast(translate("model_accounts.personal.done", { label: account.label, name }), "ok");
          return true;
        } catch (err) {
          error.textContent = err.message;
          return false;
        }
      } },
    ],
  });
}

/** An account row's menu item (server and project accounts; not in local mode). */
export function toPersonalMenuItem(data, account, reload) {
  if (data.mode === "local" || account.scope === "personal") return null;
  const keyEnv = Boolean(account.key_env) || Boolean(account.has_api_key);
  return { id: "to-personal", icon: "user", label: translate("model_accounts.personal.menu"), disabled: keyEnv,
    title: keyEnv ? translate("model_accounts.personal.key_env") : "", onClick: () => openToPersonalForm(data, account, reload) };
}

/** "Add server sign-in" for an agent whose server sign-in entry was removed
 * (it stays removed until an admin adds it again); null when not offered. */
export function addHostButton(data, group, run, reload) {
  if (group.hostId || data.mode === "local") return null;
  return h("button", { class: "btn sm ghost", type: "button", "data-model-account-add-host": group.harness, title: translate("model_accounts.host.add_title"),
    onclick: () => run(async () => reload(await api.saveModelAccountSettings({ host_accounts: [group.harness] }))) },
  icon("plus", "sm"), translate("model_accounts.host.add"));
}

// The server accounts this project holds (a new project starts with the
// server's accounts it may use, T-0586): remove one, or add another.
export function projectAccountsBlock(data, paint) {
  const held = Array.isArray(data.project_accounts) ? data.project_accounts : [];
  const ids = held.map((item) => item.id);
  const save = async (next) => {
    try {
      paint(await api.saveProjectModelAccounts(null, next));
      toast(translate("model_accounts.saved"), "ok");
    } catch (err) { toast(err.message, "err"); }
  };
  const rows = held.map((item) => h("div", { class: "settings-row", "data-project-account": item.id },
    h("div", { class: "settings-row-main" }, h("div", { class: "settings-row-title" }, item.label),
      h("div", { class: "settings-row-desc" }, harnessLabel(item.harness, translate))),
    data.can_edit ? h("div", { class: "settings-row-control" }, h("button", { class: "btn sm ghost", type: "button",
      "data-project-account-remove": item.id, onclick: () => save(ids.filter((id) => id !== item.id)) },
    icon("x", "sm"), translate("model_accounts.project_accounts.remove"))) : null));
  const addable = (data.choices || []).filter((item) => item.scope === "server" && !ids.includes(item.id));
  let adder = null;
  if (data.can_edit && addable.length) {
    const select = h("select", { class: "select", "data-project-account-add": "" },
      h("option", { value: "" }, translate("model_accounts.project_accounts.add")),
      ...addable.map((item) => h("option", { value: item.id }, `${harnessLabel(item.harness, translate)} · ${item.label}`)));
    select.addEventListener("change", () => { if (select.value) save([...ids, select.value]); });
    adder = h("div", { class: "settings-row" }, h("div", { class: "settings-row-control" }, select));
  }
  return h("div", { class: "project-accounts", "data-project-accounts": "" },
    h("div", { class: "settings-row-title" }, translate("model_accounts.project_accounts.title")),
    h("p", { class: "settings-lead" }, translate("model_accounts.project_accounts.lead")),
    ...(rows.length ? rows : [h("div", { class: "muted" }, translate("model_accounts.project_accounts.none"))]),
    adder);
}
