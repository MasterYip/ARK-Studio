// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Model accounts (D-0064 / D-0402 / D-0403):
//   - Server Shared Pool under each harness card of Admin › Agent providers
//     (GET/POST /api/server/model-accounts)
//   - Project Pool (Live Effective Preview, Project Defaults, Bound Server
//     Accounts, and Project-Owned Accounts) in Project › Agents & AI
//     (GET/POST /api/project/model-accounts, /api/project/model-accounts/owned/*)
//
// Shared row, form, and OAuth login terminal primitives live in
// model-account-manager.js so Server, Personal, and Project pools behave identically.

import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal, toast } from "./components.js";
import { toPersonalMenuItem, addHostButton } from "./model-accounts-host.js";
import {
  HARNESSES, KIND_API, harnessLabel, loginReady, accountKind, whoLine, accountStatus,
  harnessInfo, accountProblem, ACCOUNT_SERVER, SWITCH_MODES, NEW_SESSION_PICKS, switchState,
  moveItem, switchRequest, clampLowQuotaThreshold, cooldownLine, scopeGroups, serverSetupRow,
  defaultInCount, groupAccountsByHarness,
} from "./model-accounts-model.js";
import {
  projectDefaultChoices, unboundServerAccounts, projectModelAccountsSectionVisibility,
  canImportPersonalAccounts,
} from "./model-accounts-project-model.js";
import { openImportPersonalModal } from "./model-accounts-import-modal.js";
import {
  serverPoolAdapter, projectOwnedPoolAdapter, notifyModelAccountsChanged, runAccountAction,
  menuButton, kindChip, defaultBadge, scopeBadge, cooldownMeta, quotaError,
  accountRowShell, openAccountForm, accountRow, effectiveResolutionBanner,
} from "./model-account-manager.js";
import { quotaBar, canRefreshQuota, refreshHarnessQuotasButton } from "./quota-bar.js";

export { menuButton, openAccountForm };

const serverAdapter = serverPoolAdapter();

const fact = (label, value, title = "") => h("div", { class: "sw-fact" },
  h("span", { class: "k" }, label), h("span", { class: "v", title }, value));

async function clearCooldown(harness, id, reload) {
  try {
    reload(await api.saveModelAccountSettings({ clear_cooldown: { harness, id: id === ACCOUNT_SERVER ? "" : id } }));
    toast(t("model_accounts.cooldown_cleared"), "ok");
  } catch (err) { toast(err.message, "err"); }
}

// The server's own setup: only its proxy is ARK's to set.
function openServerSetupForm(data, group, reload) {
  const setup = group.setup || {};
  const proxy = h("input", {
    class: "input mono", value: setup.proxy || "", autocomplete: "off", spellcheck: "false",
    placeholder: data.proxy ? t("model_accounts.form.proxy_inherit", { proxy: data.proxy }) : "http://host:port",
    "data-server-setup-proxy": group.harness,
  });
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
      {
        label: t("action.save"), primary: true, onClick: async () => {
          try {
            reload(await api.saveModelAccountSettings({ server_proxies: { [group.harness]: proxy.value.trim() } }));
            toast(t("model_accounts.saved"), "ok");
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

// The server's own setup of a harness: the CLI's default folder and the
// server's variables (agents that only take a key: Cursor, DSH).
function serverRow(data, group, reload, { details = null } = {}) {
  const setup = group.setup || {};
  const keyOnly = !harnessInfo(data, group.harness).subscription;
  const login = setup.login || {};
  const keys = (setup.key_envs || []).filter((k) => k && k.set && !/_BASE_URL$/.test(k.name));
  const signedIn = loginReady(login);
  const viaEnv = !signedIn && keys.length > 0;
  const kind = viaEnv ? KIND_API : accountKind({ ...setup, harness: group.harness });
  const problem = accountProblem(setup, t);
  const ready = (signedIn || viaEnv) && !problem;
  const unsetNames = (setup.key_envs || []).filter((k) => k && !/_BASE_URL$/.test(k.name)).map((k) => k.name).join(", ");
  const who = viaEnv ? keys.map((k) => k.name).join(", ")
    : keyOnly ? t("model_accounts.who.no_key_vars", { names: unsetNames }) : whoLine({ ...setup, harness: group.harness }, t);
  const idleKey = keyOnly ? "model_accounts.status.key_missing" : accountStatus({ ...setup, problem: null }).key;
  const item = { ...setup, id: ACCOUNT_SERVER };
  const proxyText = setup.proxy === "direct" ? t("model_accounts.proxy_direct")
    : setup.proxy ? t("model_accounts.proxy_line", { proxy: setup.proxy }) : "";
  const onServer = t("model_accounts.server_login_hint");
  const items = () => [
    { id: "edit", icon: "edit", label: t("model_accounts.server_edit"), onClick: () => openServerSetupForm(data, group, reload) },
    { id: "login", icon: "terminal", label: t("model_accounts.login.button"), disabled: true, title: onServer },
    { id: "signout", icon: "user", label: t("model_accounts.signout"), disabled: true, title: onServer },
    canRefreshQuota({ ...setup, harness: group.harness, method: "subscription" }) ? {
      id: "quota", icon: "refresh", label: t("model_accounts.quota.refresh"), disabled: !signedIn,
      title: t("model_accounts.quota.title"), onClick: () => runAccountAction(async () => reload(await api.saveModelAccountSettings({ refresh_quota: group.harness }))),
    } : null,
    cooldownLine(item, { t }) ? {
      id: "cooldown", icon: "clock", label: t("model_accounts.cooldown_clear"),
      onClick: () => clearCooldown(group.harness, ACCOUNT_SERVER, reload),
    } : null,
    details ? { id: "details", icon: "info", label: t("model_accounts.menu.details"), onClick: details } : null,
    { separator: true },
    { id: "remove", icon: "trash", label: t("model_accounts.remove"), danger: true, disabled: true, title: t("model_accounts.server_no_remove") },
  ];
  return accountRowShell({
    id: "server", ready, kind, problem,
    statusText: problem ? problem.text : t(ready ? "model_accounts.ready" : idleKey),
    title: [h("b", null, t("model_accounts.server_row")), kindChip(kind, group.harness), defaultBadge(true)],
    who,
    meta: [
      setup.config_dir ? h("span", { class: "mono", title: t("model_accounts.server_row_hint") }, setup.config_dir) : null,
      !viaEnv && keys.length ? h("span", { "data-key-envs": "" }, t("model_accounts.keys_set", { names: keys.map((k) => k.name).join(", ") })) : null,
      proxyText ? h("span", { "data-account-proxy": "" }, proxyText) : null,
      setup.usage && setup.usage.sessions ? h("span", null, t("providers.details.sessions", { n: setup.usage.sessions })) : null,
      quotaBar(setup, {
        onRefresh: signedIn && canRefreshQuota({ ...setup, harness: group.harness, method: "subscription" })
          ? () => runAccountAction(async () => reload(await api.saveModelAccountSettings({ refresh_quota: group.harness }))) : null,
      }),
      quotaError(setup),
      cooldownMeta(item),
    ],
    actions: [],
    menu: menuButton(items, { attrs: { "data-account-menu": "server" } }),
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

function lowQuotaRow(scopeKey, { checked = false, threshold = 10 } = {}) {
  const avoid = h("input", {
    type: "checkbox",
    checked: Boolean(checked),
    "data-switch-avoid-low-quota": scopeKey,
    "aria-label": t("model_accounts.switch.avoid_low_quota"),
  });
  const thresholdInput = h("input", {
    type: "number",
    class: "input sm switch-threshold-input",
    min: "1",
    max: "50",
    step: "1",
    value: String(clampLowQuotaThreshold(threshold)),
    disabled: !checked,
    "data-switch-low-quota-threshold": scopeKey,
    "aria-label": t("model_accounts.switch.low_quota_threshold"),
  });
  const thresholdWrap = h("span", { class: `switch-threshold-wrap${checked ? "" : " is-muted"}` },
    thresholdInput,
    h("span", { class: "switch-threshold-unit", "aria-hidden": "true" }, "%"));
  const sync = () => {
    thresholdInput.disabled = !avoid.checked;
    thresholdWrap.classList.toggle("is-muted", !avoid.checked);
  };
  avoid.addEventListener("change", sync);
  const read = () => {
    const clamped = clampLowQuotaThreshold(thresholdInput.value);
    thresholdInput.value = String(clamped);
    return { avoidLowQuota: avoid.checked, lowQuotaThreshold: clamped };
  };
  const el = h("div", { class: "harness-switching-low-quota", title: t("model_accounts.switch.avoid_low_quota_hint") },
    h("label", { class: "check harness-switching-check" },
      avoid,
      h("span", null, t("model_accounts.switch.avoid_low_quota"))),
    thresholdWrap,
    h("span", { class: "harness-switching-hint muted" }, t("model_accounts.switch.avoid_low_quota_hint")));
  return { avoid, thresholdInput, el, sync, read };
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
  const lowQuota = lowQuotaRow(harness, { checked: state.avoidLowQuota, threshold: state.lowQuotaThreshold });
  const fields = [
    h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.title")), mode),
    h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.new_title")), pick),
    lowQuota.el,
  ];
  return { mode, pick, lowQuota, fields };
}

/** The order editor: drag a row or use the arrows; untick to leave one out. */
export function openSwitchOrder(data, harness, reload) {
  const state = switchState(data, harness, { serverLabel: t("model_accounts.server_row") });
  const { mode, pick, lowQuota, fields } = switchingFields(harness, state);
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
      const up = h("button", {
        class: "btn sm ghost", type: "button", title: t("model_accounts.switch.up"), "aria-label": t("model_accounts.switch.up"),
        disabled: i === 0, "data-switch-up": row.id, onclick: () => { rows = moveItem(rows, i, i - 1); paint(); },
      }, icon("arrowUp", "sm"));
      const down = h("button", {
        class: "btn sm ghost", type: "button", title: t("model_accounts.switch.down"), "aria-label": t("model_accounts.switch.down"),
        disabled: i === rows.length - 1, "data-switch-down": row.id, onclick: () => { rows = moveItem(rows, i, i + 1); paint(); },
      }, icon("arrowDown", "sm"));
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
      { label: t("action.save"), primary: true, onClick: () => saveSwitching(switchRequest(harness, { mode: mode.value, newSessions: pick.value, rows, ...lowQuota.read() }), reload) },
    ],
  });
}

function switchingControl(data, harness, reload) {
  const state = switchState(data, harness, { serverLabel: t("model_accounts.server_row") });
  const { mode, pick, lowQuota, fields } = switchingFields(harness, state);
  const save = () => saveSwitching(switchRequest(harness, { mode: mode.value, newSessions: pick.value, rows: state.rows, ...lowQuota.read() }), reload);
  mode.addEventListener("change", save);
  pick.addEventListener("change", save);
  lowQuota.avoid.addEventListener("change", save);
  lowQuota.thresholdInput.addEventListener("change", save);
  const used = state.rows.filter((r) => !r.excluded).length;
  return h("div", { class: "harness-switching", "data-harness-switching": harness },
    ...fields,
    h("button", {
      class: "btn sm ghost", type: "button", "data-switch-order-open": harness,
      title: t("model_accounts.switch.order_title", { harness: harnessLabel(harness, t) }),
      onclick: () => openSwitchOrder(data, harness, reload),
    }, icon("list", "sm"), `${t("model_accounts.switch.order")} · ${used}`));
}

/** The server-wide switching default, below the cards. */
export function switchDefaultField(getData, reload) {
  const mode = h("select", { class: "select", "data-switch-default-mode": "", "aria-label": t("model_accounts.switch.title") },
    ...SWITCH_MODES.map((m) => h("option", { value: m }, modeLabel(m))));
  const pick = h("select", { class: "select", "data-switch-default-new": "", "aria-label": t("model_accounts.switch.new_title") },
    ...NEW_SESSION_PICKS.map((p) => h("option", { value: p }, pickLabel(p))));
  const lowQuota = lowQuotaRow("default", { checked: false, threshold: 10 });
  const save = () => {
    const lq = lowQuota.read();
    return saveSwitching({
      switching: {
        default: {
          mode: mode.value,
          new_sessions: pick.value,
          avoid_low_quota: lq.avoidLowQuota,
          low_quota_threshold: lq.lowQuotaThreshold,
        },
      },
    }, reload);
  };
  mode.addEventListener("change", save);
  pick.addEventListener("change", save);
  lowQuota.avoid.addEventListener("change", save);
  lowQuota.thresholdInput.addEventListener("change", save);
  const el = h("div", { class: "settings-row", "data-switch-default": "" },
    h("div", { class: "settings-row-main" },
      h("div", { class: "settings-row-title" }, t("model_accounts.switch.default_title")),
      h("div", { class: "settings-row-desc" }, t("model_accounts.switch.default_hint"))),
    h("div", { class: "settings-row-control harness-switching" },
      h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.title")), mode),
      h("label", { class: "harness-switching-field" }, h("span", null, t("model_accounts.switch.new_title")), pick),
      lowQuota.el));
  return {
    el,
    paint() {
      const def = getData()?.switching?.default || {};
      mode.value = def.mode || "ask";
      pick.value = def.new_sessions || "";
      lowQuota.avoid.checked = Boolean(def.avoid_low_quota);
      lowQuota.thresholdInput.value = String(clampLowQuotaThreshold(def.low_quota_threshold || 10));
      lowQuota.sync();
    },
  };
}

/**
 * The login methods of one harness under Admin › Agent providers:
 * server's own setup (key-only harnesses), accounts grouped by scope using
 * shared AccountRow (with read-only default_in_count badge, no cross-scope
 * "set as this project's default" menu action), and "Add account".
 */
export function harnessAccountsSection(data, group, reload, { details = null } = {}) {
  const withServer = group.serverRow !== undefined ? group.serverRow : serverSetupRow(group.harness);
  const addHost = withServer ? null : addHostButton(data, group, (fn) => runAccountAction(fn), reload);
  const scopes = scopeGroups(group.accounts);
  const titled = scopes.length > 1 || (scopes.length === 1 && scopes[0].scope !== "server");
  const rows = scopes.flatMap(({ scope, accounts }) => [
    titled ? h("div", { class: "harness-accounts-scope muted", "data-account-scope": scope }, t(`model_accounts.scope_title.${scope}`)) : null,
    ...accounts.map((account) => accountRow(data, account, reload, {
      adapter: serverAdapter,
      harness: group.harness,
      isDefault: Boolean(group.defaultId) && group.defaultId === account.id,
      defaultInCount: defaultInCount(account),
      extraMenuItems: [toPersonalMenuItem(data, account, reload)],
      showAccess: true,
      details,
    })),
  ]).filter(Boolean);
  const full = (data.accounts || []).length >= (data.max_accounts || 40);
  const add = h("button", {
    class: "btn sm", type: "button", disabled: full, "data-model-account-add": group.harness,
    onclick: () => openAccountForm(data, null, reload, { harness: group.harness, adapter: serverAdapter }),
  }, icon("plus", "sm"), t("model_accounts.add"));
  const refreshAll = refreshHarnessQuotasButton(group.accounts, serverAdapter, reload);
  return h("div", { class: "harness-accounts", "data-harness-accounts": group.harness },
    h("div", { class: "harness-accounts-head" },
      h("span", { class: "harness-accounts-title" }, icon("key", "sm"), t("model_accounts.section_title")),
      h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: group.accounts.length + (withServer ? 1 : 0) })),
      refreshAll, addHost, add),
    h("div", { class: "harness-accounts-list" },
      withServer ? serverRow(data, group, reload, { details }) : null,
      ...rows),
    switchingControl(data, group.harness, reload));
}

/** The accounts' default proxy, below the cards. */
export function accountsProxyField(getData, reload) {
  const input = h("input", {
    class: "input mono", placeholder: "http://host:port", autocomplete: "off", spellcheck: "false",
    "aria-label": t("model_accounts.proxy_default"), "data-model-accounts-proxy": "",
  });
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

// ------------------------------------------------------------ project 3-pool panel (D-0403)

export function projectModelAccountsPanel() {
  const ownedAdapter = projectOwnedPoolAdapter();
  const host = h("div", { class: "stack", "data-project-model-accounts": "" },
    h("div", { class: "muted", style: { padding: "8px 4px" } }, t("action.loading")));
  const panel = h("section", { class: "panel settings-panel", "data-project-model-accounts-panel": "" },
    h("div", { class: "panel-head" }, h("h3", null, t("model_accounts.project_title"))),
    h("p", { class: "settings-lead" }, t("model_accounts.project_lead")),
    h("p", { class: "settings-hint-line", "data-pools-independent-hint": "" }, icon("info", "sm"), t("model_accounts.pools_independent_hint")),
    host);

  const load = () => api.projectModelAccounts().then(paint).catch((err) => {
    clear(host);
    host.append(h("div", { class: "muted" }, err.message));
  });

  const reload = async (payload) => {
    if (payload && (Array.isArray(payload.project_owned_accounts) || Array.isArray(payload.bound_server_accounts) || Array.isArray(payload.accounts))) {
      paint(payload);
    } else {
      await load();
    }
    notifyModelAccountsChanged();
  };

  const setProjectDefault = async (harness, accountId) => {
    const out = await api.saveProjectModelAccounts({ [harness]: accountId });
    toast(t("model_accounts.saved"), "ok");
    await reload(out);
  };

  const paint = (data = {}) => {
    clear(host);
    const canEdit = Boolean(data.can_edit);
    const harnesses = Array.isArray(data.harnesses) && data.harnesses.length ? data.harnesses : HARNESSES;
    const usable = Array.isArray(data.accounts) ? data.accounts : [];
    const bound = Array.isArray(data.bound_server_accounts) ? data.bound_server_accounts
      : (Array.isArray(data.project_accounts) ? data.project_accounts : []);
    const boundIds = bound.map((item) => item.id).filter(Boolean);
    const availableServer = unboundServerAccounts(data);
    const owned = Array.isArray(data.project_owned_accounts) ? data.project_owned_accounts : [];

    // 1. Live Effective Account Preview
    const preview = effectiveResolutionBanner(data.effective_resolution, {
      harnesses,
      projectDefaults: data.defaults,
      projectChoices: [...owned, ...bound, ...(data.choices || [])],
    });
    if (preview) host.append(preview);

    const sectionVis = projectModelAccountsSectionVisibility(data, harnesses);

    // 2. Project Defaults per harness (bound server + project-owned; hidden when empty — T-0667)
    const defaultRows = [];
    for (const harness of harnesses) {
      const options = projectDefaultChoices(data, harness);
      const current = data.defaults?.[harness] || "";
      if (!options.length && !current) continue;
      const withServer = serverSetupRow(harness);
      const follow = t("model_accounts.option.no_project_default");
      const optionLabel = (item) => {
        const poolKey = `model_accounts.pool.${item.scope || "server"}`;
        const poolText = t(poolKey);
        return poolText === poolKey ? item.label : `${item.label} (${poolText})`;
      };
      if (!canEdit) {
        const name = current === "server" ? t("model_accounts.option.server")
          : options.find((item) => item.id === current)?.label || follow;
        defaultRows.push(h("div", { class: "settings-row" },
          h("div", { class: "settings-row-main" }, h("div", { class: "settings-row-title" }, harnessLabel(harness, t))),
          h("div", { class: "settings-row-control" }, h("span", { class: "pill" }, name))));
        continue;
      }
      const select = h("select", { class: `select${current ? "" : " is-inherited"}`, "data-project-default": harness },
        h("option", { value: "" }, follow),
        withServer ? h("option", { value: "server" }, t("model_accounts.option.server")) : null,
        ...options.map((item) => h("option", { value: item.id }, optionLabel(item))));
      select.value = current;
      select.addEventListener("change", async () => {
        select.classList.toggle("is-inherited", !select.value);
        select.disabled = true;
        try {
          await setProjectDefault(harness, select.value);
        } catch (err) {
          toast(err.message, "err");
          select.value = current;
          select.classList.toggle("is-inherited", !select.value);
        } finally {
          select.disabled = false;
        }
      });
      defaultRows.push(h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" }, h("div", { class: "settings-row-title" }, harnessLabel(harness, t))),
        h("div", { class: "settings-row-control" }, select)));
    }
    if (sectionVis.showProjectDefaults && defaultRows.length) {
      host.append(h("div", { class: "project-pool-section", "data-project-defaults": "" },
        h("div", { class: "project-pool-head" },
          h("h4", null, t("model_accounts.project_defaults.title"))),
        h("div", { class: "settings-list" }, ...defaultRows)));
    }

    // 3. Bound Server Accounts (hidden when nothing is bound AND no server account can be bound — T-0667)
    if (sectionVis.showBoundServer) {
      const saveBound = async (next) => {
        try {
          const out = await api.saveProjectModelAccounts(null, next);
          toast(t("model_accounts.saved"), "ok");
          await reload(out);
        } catch (err) { toast(err.message, "err"); }
      };
      let bindPicker = null;
      if (canEdit && availableServer.length) {
        const select = h("select", { class: "select sm", "data-project-account-add": "", "aria-label": t("model_accounts.bound_server.bind") },
          h("option", { value: "" }, t("model_accounts.bound_server.bind")),
          ...availableServer.map((item) => h("option", { value: item.id }, `${harnessLabel(item.harness, t)} · ${item.label}`)));
        select.addEventListener("change", () => { if (select.value) saveBound([...boundIds, select.value]); });
        bindPicker = select;
      }
      const boundGroups = groupAccountsByHarness(bound, harnesses);
      const boundBody = boundGroups.length
        ? boundGroups.map(({ harness, accounts: rows }) => h("div", { class: "harness-accounts", "data-project-bound-harness": harness },
          h("div", { class: "harness-accounts-head" },
            h("span", { class: "harness-accounts-title" }, harnessLabel(harness, t)),
            h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: rows.length }))),
          h("div", { class: "harness-accounts-list" },
            ...rows.map((account) => {
              const unlink = () => saveBound(boundIds.filter((id) => id !== account.id));
              return accountRow(data, account, reload, {
                adapter: serverAdapter,
                harness,
                canEdit,
                readOnly: true,
                isDefault: data.defaults?.[harness] === account.id,
                defaultTitle: t("model_accounts.project_default_badge"),
                extraBadges: [scopeBadge("server")],
                onSetDefault: canEdit ? (on) => setProjectDefault(harness, on ? account.id : "") : null,
                onUnlink: canEdit ? unlink : null,
                extraActions: canEdit ? [h("button", {
                  class: "btn sm ghost", type: "button", "data-project-account-remove": account.id, onclick: unlink,
                }, icon("x", "sm"), t("model_accounts.bound_server.unlink"))] : [],
                rowAttrs: { "data-project-account": account.id },
              });
            }))))
        : [h("div", { class: "muted", style: { padding: "6px 2px" } }, t("model_accounts.bound_server.none"))];
      host.append(h("div", { class: "project-pool-section", "data-project-bound-accounts": "", "data-project-accounts": "" },
        h("div", { class: "project-pool-head" },
          h("h4", null, t("model_accounts.bound_server.title")),
          h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: bound.length })),
          bindPicker),
        h("p", { class: "settings-lead" }, t("model_accounts.bound_server.lead")),
        ...boundBody));
    }

    // 4. Project-Owned Accounts (scope="project", shared AccountRow + openAccountForm + OAuth Login Terminal)
    const openOwnedForm = (fixedHarness = "") => openAccountForm(data, null, reload, {
      adapter: ownedAdapter,
      harness: fixedHarness,
      title: t("model_accounts.project_owned.add_title"),
      showDefaultToggle: true,
      defaultChecked: true,
      defaultLabel: t("model_accounts.project_owned.set_default"),
    });
    const addOwnedBtn = canEdit ? h("button", {
      class: "btn sm", type: "button", "data-project-owned-add": "", onclick: () => openOwnedForm(""),
    }, icon("plus", "sm"), t("model_accounts.project_owned.add")) : null;
    const importPersonalBtn = canImportPersonalAccounts(data) ? h("button", {
      class: "btn sm ghost", type: "button", "data-project-owned-import-personal": "",
      onclick: () => openImportPersonalModal(data, reload),
    }, icon("download", "sm"), t("model_accounts.import_personal.button")) : null;
    const ownedGroups = groupAccountsByHarness(owned, harnesses);
    const ownedBody = ownedGroups.length
      ? ownedGroups.map(({ harness, accounts: rows }) => h("div", { class: "harness-accounts", "data-project-owned-harness": harness },
        h("div", { class: "harness-accounts-head" },
          h("span", { class: "harness-accounts-title" }, harnessLabel(harness, t)),
          h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: rows.length })),
          canEdit ? h("button", {
            class: "btn sm ghost", type: "button", "data-project-owned-add-harness": harness,
            onclick: () => openOwnedForm(harness),
          }, icon("plus", "sm"), t("model_accounts.add")) : null),
        h("div", { class: "harness-accounts-list" },
          ...rows.map((account) => accountRow(data, account, reload, {
            adapter: ownedAdapter,
            harness,
            canEdit,
            isDefault: data.defaults?.[harness] === account.id,
            defaultTitle: t("model_accounts.project_default_badge"),
            extraBadges: [scopeBadge("project")],
            onSetDefault: canEdit ? (on) => setProjectDefault(harness, on ? account.id : "") : null,
            editOptions: {
              title: t("model_accounts.project_owned.edit_title", { label: account.label }),
              showDefaultToggle: true,
              defaultChecked: data.defaults?.[harness] === account.id,
              defaultLabel: t("model_accounts.project_owned.set_default"),
            },
            rowAttrs: { "data-project-owned-account": account.id },
          })))))
      : [h("div", { class: "muted", style: { padding: "6px 2px" } }, t("model_accounts.project_owned.none"))];
    host.append(h("div", { class: "project-pool-section", "data-project-owned-accounts": "" },
      h("div", { class: "project-pool-head" },
        h("h4", null, t("model_accounts.project_owned.title")),
        h("span", { class: "harness-accounts-count" }, t("model_accounts.section_count", { n: owned.length })),
        addOwnedBtn,
        importPersonalBtn),
      h("p", { class: "settings-lead" }, t("model_accounts.project_owned.lead")),
      ...ownedBody));

    if (data.isolated && usable.some((item) => item.reason === "isolated")) {
      host.append(h("div", { class: "settings-footnote" }, icon("info", "sm"), h("span", null, t("model_accounts.isolated_hint"))));
    }
  };

  load();
  const onGlobalChange = () => {
    if (!panel.isConnected) { window.removeEventListener("ark:model-accounts-changed", onGlobalChange); return; }
    load();
  };
  window.addEventListener("ark:model-accounts-changed", onGlobalChange);
  return panel;
}
