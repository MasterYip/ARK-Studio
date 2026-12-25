// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Quick-import modal: clone caller's personal model accounts into the current
// project's dedicated project-owned pool (T-0984).

import { h } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal, toast } from "./components.js";
import {
  HARNESSES, harnessLabel, accountKind, whoLine, accountStatus,
} from "./model-accounts-model.js";
import {
  importablePersonalAccounts, groupImportablePersonalAccounts, buildImportPersonalRequest,
} from "./model-accounts-project-model.js";
import { kindChip } from "./model-account-manager.js";

export function openImportPersonalModal(data, reload, {
  importAccounts = (body) => api.importPersonalModelAccountsToProject(body),
  modal = openModal,
  notify = toast,
} = {}) {
  const items = importablePersonalAccounts(data);
  if (!items.length) return null;
  const harnesses = Array.isArray(data && data.harnesses) && data.harnesses.length ? data.harnesses : HARNESSES;
  const groups = groupImportablePersonalAccounts(data, harnesses);
  const selected = new Set(items.length === 1 ? [items[0].id] : []);
  const itemBoxes = new Map();

  const selectAllBox = h("input", {
    type: "checkbox",
    checked: selected.size === items.length,
    "data-import-personal-select-all": "",
  });
  const selectAllText = h("span", null, "");
  const setDefaultBox = h("input", {
    type: "checkbox",
    checked: true,
    "data-import-personal-set-default": "",
  });
  const errorEl = h("div", { class: "session-hint danger", "data-import-personal-error": "" });

  const confirmAction = {
    label: "",
    primary: true,
    disabled: selected.size === 0,
    onClick: async () => {
      errorEl.textContent = "";
      const built = buildImportPersonalRequest([...selected], { setDefaultIfEmpty: setDefaultBox.checked });
      if (built.error) {
        errorEl.textContent = t(built.error);
        return false;
      }
      try {
        const res = await importAccounts(built.body);
        const count = Number(res?.imported_count || built.body.account_ids.length);
        notify(t("model_accounts.import_personal.done", { n: count }), "ok");
        if (typeof reload === "function") await reload(res);
        return true;
      } catch (err) {
        errorEl.textContent = err?.message || String(err);
        return false;
      }
    },
  };

  const syncSelectionUI = () => {
    const n = selected.size;
    const total = items.length;
    selectAllBox.checked = total > 0 && n === total;
    selectAllBox.indeterminate = n > 0 && n < total;
    selectAllText.textContent = t("model_accounts.import_personal.select_all", { selected: n, total });
    confirmAction.disabled = n === 0;
    confirmAction.label = t("model_accounts.import_personal.confirm", { n });
    if (confirmAction._btn) {
      confirmAction._btn.disabled = n === 0;
      confirmAction._btn.textContent = confirmAction.label;
    }
  };

  selectAllBox.addEventListener("change", () => {
    selected.clear();
    if (selectAllBox.checked) {
      for (const item of items) selected.add(item.id);
    }
    for (const [id, box] of itemBoxes.entries()) {
      box.checked = selected.has(id);
    }
    errorEl.textContent = "";
    syncSelectionUI();
  });

  const groupEls = groups.map(({ harness, accounts }) => h("div", {
    class: "harness-accounts",
    "data-import-personal-harness": harness,
  },
  h("div", { class: "harness-accounts-head" },
    h("span", { class: "harness-accounts-title" }, harnessLabel(harness, t)),
    h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: accounts.length }))),
  h("div", { class: "harness-accounts-list" },
    ...accounts.map((account) => {
      const box = h("input", {
        type: "checkbox",
        checked: selected.has(account.id),
        "data-import-personal-item": account.id,
      });
      itemBoxes.set(account.id, box);
      box.addEventListener("change", () => {
        if (box.checked) selected.add(account.id);
        else selected.delete(account.id);
        errorEl.textContent = "";
        syncSelectionUI();
      });
      const kind = accountKind(account);
      const status = accountStatus(account);
      const who = whoLine(account, t);
      const statusText = status.ready ? t("model_accounts.ready") : t(status.key);
      return h("label", {
        class: "check",
        style: {
          display: "flex",
          alignItems: "center",
          justifyContent: "space-between",
          gap: "8px",
          padding: "8px 10px",
          border: "1px solid var(--line-soft)",
          borderRadius: "8px",
          background: "var(--lane)",
          cursor: "pointer",
        },
        "data-import-personal-row": account.id,
      },
      h("span", { style: { display: "flex", alignItems: "center", gap: "8px", minWidth: 0, flexWrap: "wrap" } },
        box,
        h("b", null, account.label),
        kindChip(kind, harness),
        who ? h("span", { class: "muted", style: { fontSize: "var(--fs-xs)" } }, who) : null),
      h("span", {
        class: `pill${status.ready ? "" : " muted"}`,
        style: { flex: "none", fontSize: "var(--fs-2xs)" },
      }, statusText));
    }))));

  syncSelectionUI();

  const body = h("div", { class: "model-account-form", "data-import-personal-modal": "" },
    h("p", { class: "settings-lead" }, t("model_accounts.import_personal.lead")),
    h("div", { style: { display: "flex", alignItems: "center", justifyContent: "space-between", gap: "8px" } },
      h("label", { class: "check" }, selectAllBox, selectAllText)),
    h("div", { class: "stack", style: { maxHeight: "320px", overflowY: "auto", gap: "10px" } }, ...groupEls),
    h("label", { class: "check" },
      setDefaultBox,
      h("span", null, t("model_accounts.import_personal.set_default_if_empty"))),
    h("div", { class: "settings-footnote", "data-import-personal-notice": "" },
      icon("info", "sm"),
      h("span", null, t("model_accounts.import_personal.notice"))),
    errorEl);

  return modal({
    title: t("model_accounts.import_personal.title"),
    body,
    actions: [
      { label: t("action.cancel"), ghost: true },
      confirmAction,
    ],
  });
}
