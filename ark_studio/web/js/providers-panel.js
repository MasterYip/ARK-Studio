// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings panels for local provider discovery and project worktrees.
//
// The provider cards render what the server reports: this module never
// installs a CLI or reads a credential value.  Refreshing re-runs the
// read-only probe; removing a worktree always goes through a danger dialog.
// Every harness that can have model accounts (D-0064: Codex, Claude Code,
// Gemini CLI, OpenCode, Cursor, DSH) is in the main list and lists its
// login methods under its card (model-accounts-panel.js); the others (the
// Echo demo, the local shell, an operator command) stay folded.

import { h, clear, relativeTime, fmtDateTime } from "./dom.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { t, localizeServer } from "./i18n.js";
import { confirmDialog, openModal } from "./components.js";
import { providerStatusLabel } from "./session-model.js";
import { foldSection } from "./fold-section.js";
import { loginSummary, harnessGroups, HARNESSES, providerDetails, PROVIDER_DOCS } from "./model-accounts-model.js";
import { harnessAccountsSection, accountsProxyField, switchDefaultField, menuButton, openAccountForm, openSwitchOrder } from "./model-accounts-panel.js";

function statusPill(status) {
  return h("span", { class: `provider-status ${status || "unknown"}`.trim() },
    h("i"), providerStatusLabel(status || "unknown", { t }));
}

// Known API values (auth state, model source) get a label; unknown ones show as sent.
function providerValue(kind, value) {
  const key = `providers.${kind}.${value}`;
  const text = t(key);
  return text === key ? value : text;
}

function capabilityChips(capabilities = {}) {
  const chips = [];
  const models = capabilities.models || [];
  const source = capabilities.models_source && capabilities.models_source !== "provider_default"
    ? ` · ${providerValue("source", capabilities.models_source)}` : "";
  chips.push(h("span", { class: "provider-cap", title: localizeServer(capabilities.models_detail || "") },
    icon("sparkles", "sm"),
    models.length
      ? t(models.length === 1 ? "providers.cap.models_one" : "providers.cap.models", { n: models.length, source })
      : t("providers.cap.default_model")));
  const efforts = capabilities.efforts || [];
  chips.push(h("span", { class: "provider-cap" },
    icon("clock", "sm"), efforts.length ? efforts.join(" / ") : t("providers.cap.no_efforts")));
  const modes = capabilities.permission_modes || [];
  chips.push(h("span", { class: "provider-cap" },
    icon("shield", "sm"), modes.length ? modes.join(" / ") : t("providers.cap.no_modes")));
  chips.push(h("span", { class: "provider-cap" },
    icon("message", "sm"), capabilities.streaming === "line_buffered" ? t("providers.cap.line_buffered") // i18n-ignore: API value
      : (capabilities.streaming || t("common.unknown"))));
  chips.push(h("span", { class: "provider-cap" },
    icon("alert", "sm"), capabilities.approval?.supported ? t("providers.cap.stdin_approvals") : t("providers.cap.no_approvals")));
  return h("div", { class: "provider-caps" }, chips);
}

// The details of a provider: its CLI, capabilities, models with their
// efforts and, for an agent with accounts, every account's state.
export function openProviderDetails(provider, group = null) {
  const sections = providerDetails(provider, group, { t, when: (iso) => fmtDateTime(iso) });
  const body = h("div", { class: "provider-details", "data-provider-details": provider.id });
  for (const section of sections) {
    const rows = section.rows.length ? section.rows.map(([k, v]) => h("div", { class: "sw-fact" },
      h("span", { class: `k${section.raw ? " mono" : ""}` }, section.raw ? k : t(k)), h("span", { class: "v" }, v)))
      : [h("div", { class: "muted" }, t("providers.details.no_models"))];
    body.append(h("section", { class: "provider-details-section" },
      h("h4", null, t(section.section)),
      section.recent !== undefined ? h("div", { class: "session-hint" }, t("providers.details.recent", { n: section.recent })) : null,
      h("div", { class: "sw-facts" }, rows)));
  }
  const docs = PROVIDER_DOCS[provider.id];
  if (docs) {
    body.append(h("a", { class: "provider-details-docs", href: docs, target: "_blank", rel: "noopener noreferrer" },
      icon("external", "sm"), t("providers.details.docs")));
  }
  openModal({ title: t("providers.details.title", { label: provider.label || provider.id }), wide: true, body,
    actions: [{ label: t("action.close"), primary: true }] });
}

// The card's menu (right-click on the header, or its ⋯ button).
function providerCard(provider, accounts = null, details = () => openProviderDetails(provider), extraItems = () => []) {
  const capabilities = provider.capabilities || {};
  const auth = provider.auth || {};
  const models = capabilities.models || [];
  const menu = menuButton(() => [
    { id: "details", icon: "info", label: t("providers.details.open"), onClick: details },
    ...extraItems(),
  ], { label: t("model_accounts.more"), attrs: { "data-provider-menu": provider.id } });
  const info = menu.button;
  const head = h("div", { class: "provider-card-head", role: "button", tabindex: "0", title: t("providers.details.open") },
    h("span", { class: `provider-dot ${provider.status}`.trim() }),
    h("div", { class: "provider-title" },
      h("b", null, provider.label || provider.id),
      h("span", { class: "provider-id" }, provider.id)),
    provider.version ? h("span", { class: "provider-version" }, provider.version) : null,
    statusPill(provider.status),
    info);
  head.addEventListener("click", details);
  menu.attach(head);
  head.addEventListener("keydown", (event) => {
    if (event.target === head && (event.key === "Enter" || event.key === " ")) { event.preventDefault(); details(); }
  });
  const metaFold = h("details", { class: "provider-meta-fold" },
    h("summary", null,
      h("span", null, t("providers.capabilities_and_models")),
      models.length ? h("span", { class: "pill" }, String(models.length)) : null),
    h("div", { class: "provider-meta-fold-body" },
      h("div", { class: "provider-meta" },
        h("span", { title: provider.command || "" }, h("code", null, provider.command || "—")),
        h("span", null, t(provider.installed ? "providers.meta.install_found" : "providers.meta.install_missing")),
        h("span", null, t("providers.meta.auth", { state: auth.state ? providerValue("auth", auth.state) : t("common.unknown") })),
        auth.sources?.length ? h("span", { class: "provider-sources" }, t("providers.meta.sources", { sources: auth.sources.join(", ") })) : null),
      capabilityChips(capabilities),
      models.length
        ? h("div", { class: "provider-models" }, models.map((model) => h("code", null, model)))
        : h("div", { class: "provider-models muted" }, t("providers.no_model_list"))));
  return h("article", { class: `provider-card ${provider.status}`.trim() },
    head,
    h("div", { class: "provider-auth" },
      icon("shield", "sm"),
      h("span", null, localizeServer(auth.detail || provider.health?.detail || ""))),
    // Who the server's own setup is signed in as (D-0064); key variables by name only.
    auth.login && !accounts ? h("div", { class: "provider-auth", "data-provider-login": provider.id }, icon("user", "sm"),
      h("span", null, loginSummary(auth.login, { t }))) : null,
    provider.version_error ? h("div", { class: "provider-note" }, localizeServer(provider.version_error)) : null,
    metaFold,
    accounts);
}

export function renderProvidersPanel() {
  const status = h("span", { class: "settings-status" });
  // Harnesses with login methods and accounts: always shown, each card with
  // its list.  The other providers stay in the folded catalog.
  const harnessList = h("div", { class: "provider-list", "data-harness-cards": "" },
    h("div", { class: "settings-lead" }, t("providers.probing")));
  const list = h("div", { class: "provider-list" });
  const note = h("div", { class: "settings-footnote" }, icon("shield", "sm"),
    h("span", null, h("b", null, t("providers.note_title")), " ", t("providers.note_body")));
  const accountsNote = h("div", { class: "settings-footnote", hidden: true }, icon("key", "sm"),
    h("span", null, h("b", null, t("model_accounts.note_title")), " ", t("model_accounts.note_body")));
  let loading = false;
  let providersData = null;
  let accountsData = null;
  let accountsError = "";
  const accountHosts = new Map();
  const detailsOf = new Map();

  const refreshBtn = h("button", { class: "ghost-btn sm", type: "button" }, icon("refresh", "sm"), t("providers.refresh_catalog"));
  // The catalog is a read-only probe result: folded behind its counts.
  const catalog = foldSection({ id: "provider-catalog", title: t("settings.fold.provider_catalog_other"),
    summary: t("providers.probing"), body: list });
  const proxyField = accountsProxyField(() => accountsData, (payload) => reloadAccounts(payload));
  proxyField.el.hidden = true;
  const switchField = switchDefaultField(() => accountsData, (payload) => reloadAccounts(payload));
  switchField.el.hidden = true;
  const globalControls = h("div", { class: "settings-list provider-global-controls", hidden: true },
    switchField.el, proxyField.el);

  const accountHarnesses = () => new Set(accountsData?.harnesses || HARNESSES);

  function paintAccounts() {
    const groups = accountsData ? harnessGroups(accountsData) : [];
    for (const [harness, host] of accountHosts) {
      clear(host);
      if (accountsError) {
        host.append(h("div", { class: "harness-accounts" }, h("div", { class: "muted" }, accountsError)));
        continue;
      }
      const group = groups.find((item) => item.harness === harness);
      if (group) host.append(harnessAccountsSection(accountsData, group, (payload) => reloadAccounts(payload), { details: detailsOf.get(harness) }));
    }
    proxyField.el.hidden = !accountsData;
    switchField.el.hidden = !accountsData;
    globalControls.hidden = !accountsData;
    accountsNote.hidden = !accountsData;
    proxyField.paint();
    switchField.paint();
  }

  async function reloadAccounts(payload) {
    if (payload && Array.isArray(payload.accounts)) {
      accountsData = payload;
      accountsError = "";
    } else {
      try {
        accountsData = await api.modelAccounts();
        accountsError = "";
      } catch (err) {
        accountsError = err.message;
      }
    }
    paintAccounts();
  }

  const paint = (data) => {
    const providers = data.providers || [];
    const counts = data.counts || {};
    clear(harnessList);
    clear(list);
    clear(status);
    accountHosts.clear();
    const summary = Object.entries(counts).map(([key, value]) =>
      h("span", { class: `provider-count ${key}`.trim() }, `${value} ${providerStatusLabel(key, { t })}`));
    status.append(...summary);
    if (!providers.length) {
      harnessList.appendChild(h("div", { class: "settings-lead" }, t("providers.no_presets")));
      catalog.setSummary(t("settings.fold.count", { n: 0 }));
      return;
    }
    const withAccounts = accountHarnesses();
    let others = 0;
    for (const provider of providers) {
      if (withAccounts.has(provider.id)) {
        const host = h("div", { class: "harness-accounts-host" });
        accountHosts.set(provider.id, host);
        const group = () => (accountsData ? harnessGroups(accountsData).find((item) => item.harness === provider.id) : null);
        const details = () => openProviderDetails(provider, group());
        detailsOf.set(provider.id, details);
        harnessList.appendChild(providerCard(provider, host, details, () => [
          { id: "refresh", icon: "refresh", label: t("providers.menu.refresh"), onClick: () => load(true) },
          { id: "add-account", icon: "plus", label: t("model_accounts.add"), disabled: !accountsData,
            onClick: () => openAccountForm(accountsData, null, (payload) => reloadAccounts(payload), { harness: provider.id }) },
          { id: "switching", icon: "list", label: t("providers.menu.switching"), disabled: !accountsData,
            onClick: () => openSwitchOrder(accountsData, provider.id, (payload) => reloadAccounts(payload)) },
        ]));
      } else {
        others += 1;
        list.appendChild(providerCard(provider, null, () => openProviderDetails(provider), () => [
          { id: "refresh", icon: "refresh", label: t("providers.menu.refresh"), onClick: () => load(true) },
        ]));
      }
    }
    if (!accountHosts.size) harnessList.appendChild(h("div", { class: "settings-lead" }, t("providers.no_account_harness")));
    catalog.setSummary(t("settings.fold.count", { n: others }));
    catalog.el.hidden = others === 0;
    paintAccounts();
  };

  const load = async (force = false) => {
    if (loading) return;
    loading = true;
    refreshBtn.disabled = true;
    try {
      const [data, accounts] = await Promise.all([
        force ? api.refreshProviders() : api.providers(),
        api.modelAccounts().then((value) => ({ value }), (err) => ({ error: err.message })),
      ]);
      accountsData = accounts.value || null;
      accountsError = accounts.error || "";
      providersData = data;
      paint(providersData);
      note.title = t(data.cached ? "providers.last_checked_cached" : "providers.last_checked",
        { time: relativeTime(data.generated_at) || data.generated_at || "" });
    } catch (err) {
      clear(harnessList);
      harnessList.appendChild(h("div", { class: "notice" }, icon("alert", "sm"), h("div", null, err.message)));
      clear(status);
      status.appendChild(h("span", { class: "pill err" }, t("providers.discovery_unavailable")));
    } finally {
      loading = false;
      refreshBtn.disabled = false;
    }
  };
  refreshBtn.addEventListener("click", () => load(true));

  const panel = h("section", { class: "panel settings-panel provider-panel", "data-providers-panel": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("providers.title")),
      h("div", { class: "panel-head-actions" }, status, refreshBtn)),
    h("p", { class: "settings-lead" }, t("providers.lead")),
    harnessList,
    catalog.el,
    globalControls,
    accountsNote,
    note);
  load(false);
  return panel;
}

function worktreeStatusLabel(status) {
  const key = `worktrees.status.${status}`;
  const label = t(key);
  return label === key ? status : label;
}

function worktreeRow(item, reload, notify) {
  const active = item.active_count || 0;
  const dirty = Number(item.dirty) || 0;
  const badges = [];
  badges.push(h("span", { class: `worktree-state ${item.status || ""}`.trim() }, worktreeStatusLabel(item.status || "clean")));
  if (dirty) badges.push(h("span", { class: "worktree-state dirty" }, t("worktrees.changed", { n: dirty })));
  if (active) badges.push(h("span", { class: "worktree-state busy" },
    t(active === 1 ? "worktrees.active_sessions_one" : "worktrees.active_sessions", { n: active })));
  if (item.conflict) badges.push(h("span", { class: "worktree-state conflict" }, t("worktrees.status.conflict")));
  const remove = h("button", {
    class: "btn sm ghost danger",
    title: active ? t("worktrees.remove_blocked") : t("worktrees.remove_title"),
    disabled: active > 0,
    onclick: async () => {
      const confirmed = await confirmDialog(
        t("worktrees.remove_confirm", { name: item.branch || item.name }),
        { title: t("worktrees.remove"), confirmLabel: t("worktrees.remove"), danger: true });
      if (!confirmed) return;
      try {
        await api.removeWorktree({ path: item.path, confirm: true });
        reload();
      } catch (err) {
        // A dirty worktree is a deliberate refusal; report it without forcing.
        notify?.(err.message);
      }
    },
  }, icon("trash", "sm"), t("action.remove"));
  return h("div", { class: `worktree-row ${item.status || ""}`.trim() },
    h("div", { class: "worktree-main" },
      h("div", { class: "worktree-title" },
        icon("git", "sm"),
        h("b", null, item.branch || item.name),
        ...badges),
      h("div", { class: "worktree-path", title: item.path }, item.path),
      h("div", { class: "worktree-meta" },
        h("span", null, `head ${item.head || "—"}`), // i18n-ignore: Git term
        h("span", null, item.active_sessions?.length
          ? t("worktrees.sessions", { ids: item.active_sessions.join(", ") }) : t("worktrees.no_active_session")),
        item.clean ? h("span", null, t("worktrees.status.clean"))
          : h("span", { class: "warn" }, t("worktrees.uncommitted")))),
    h("div", { class: "worktree-actions" }, remove));
}

export function renderWorktreesPanel() {
  const status = h("span", { class: "settings-status" });
  const facts = h("div", { class: "settings-lead" }, t("worktrees.loading"));
  const list = h("div", { class: "worktree-list" });
  const listFold = foldSection({ id: "worktree-list", title: t("settings.fold.worktrees"),
    summary: t("worktrees.loading"), body: list });
  const nameInput = h("input", { class: "input", placeholder: "feature-login", "aria-label": t("worktrees.name_aria") });
  const baseInput = h("input", { class: "input", placeholder: t("worktrees.base_placeholder"), "aria-label": t("worktrees.base") });
  const createBtn = h("button", { class: "primary-btn" }, icon("plus", "sm"), t("worktrees.create"));
  const message = h("span", { class: "settings-status" });
  let loading = false;
  let available = false;

  const paint = (data) => {
    clear(facts);
    clear(list);
    clear(status);
    available = Boolean(data.available);
    if (!data.available) {
      listFold.setSummary(t("worktrees.unavailable"));
      facts.appendChild(h("div", { class: "notice" }, icon("alert", "sm"),
        h("div", null, localizeServer(data.reason) || t("worktrees.unavailable"))));
      createBtn.disabled = true;
      return;
    }
    createBtn.disabled = false;
    const repo = data.repository || {};
    facts.append(
      h("div", { class: "sw-facts" },
        h("div", { class: "sw-fact" }, h("span", { class: "k" }, t("worktrees.fact.repository")),
          h("span", { class: "v mono" }, repo.root || "—")),
        h("div", { class: "sw-fact" }, h("span", { class: "k" }, t("worktrees.fact.main_branch")),
          h("span", { class: "v" }, repo.main_branch || repo.branch || "—")),
        h("div", { class: "sw-fact" }, h("span", { class: "k" }, t("worktrees.fact.safe_root")),
          h("span", { class: "v mono" }, data.root || "—")),
        h("div", { class: "sw-fact" }, h("span", { class: "k" }, t("worktrees.fact.managed")),
          h("span", { class: "v" }, t("worktrees.fact.managed_count", { managed: data.managed_total ?? 0, total: data.total ?? 0 })))));
    status.appendChild(h("span", { class: `pill ${data.dirty_total ? "warn" : "ok"}` },
      data.dirty_total ? t("worktrees.dirty_total", { n: data.dirty_total }) : t("worktrees.all_clean")));
    const managed = (data.worktrees || []).filter((item) => item.managed && !item.main);
    listFold.setSummary(t("settings.fold.count", { n: managed.length }));
    if (!managed.length) {
      list.appendChild(h("div", { class: "settings-lead" }, t("worktrees.empty")));
      return;
    }
    for (const item of managed) list.appendChild(worktreeRow(item, () => load(), (text) => {
      message.textContent = text || t("worktrees.remove_failed");
      if (text) message.classList.add("warn");
    }));
  };

  const load = async () => {
    if (loading) return;
    loading = true;
    createBtn.disabled = true;
    try {
      const data = await api.worktrees();
      paint(data);
    } catch (err) {
      clear(facts);
      clear(list);
      listFold.setSummary(t("worktrees.unavailable"));
      facts.appendChild(h("div", { class: "notice" }, icon("alert", "sm"), h("div", null, err.message)));
    } finally {
      loading = false;
      createBtn.disabled = !available;
    }
  };

  createBtn.addEventListener("click", async () => {
    const name = nameInput.value.trim();
    if (!name) { message.textContent = t("worktrees.name_required"); return; }
    createBtn.disabled = true;
    message.textContent = t("worktrees.creating");
    try {
      await api.createWorktree({ name, base: baseInput.value.trim() });
      nameInput.value = "";
      baseInput.value = "";
      message.textContent = t("worktrees.created");
      await load();
    } catch (err) {
      message.textContent = err.message;
    } finally {
      createBtn.disabled = !available;
    }
  });

  const refreshBtn = h("button", { class: "ghost-btn sm", type: "button" }, icon("refresh", "sm"), t("action.refresh"));
  refreshBtn.addEventListener("click", () => load());

  const panel = h("section", { class: "panel settings-panel worktree-panel" },
    h("div", { class: "panel-head" },
      h("h3", null, t("worktrees.title")),
      h("div", { class: "panel-head-actions" }, status, refreshBtn)),
    h("p", { class: "settings-lead" }, t("worktrees.lead")),
    facts,
    h("div", { class: "worktree-create" },
      h("div", { class: "field" }, h("label", null, t("worktrees.name")), nameInput),
      h("div", { class: "field" }, h("label", null, t("worktrees.base")), baseInput),
      createBtn,
      message),
    listFold.el,
    h("div", { class: "settings-footnote" }, icon("shield", "sm"),
      h("span", null, h("b", null, t("worktrees.safe_root_title")), " ", t("worktrees.safe_root_body"))));
  load();
  return panel;
}
