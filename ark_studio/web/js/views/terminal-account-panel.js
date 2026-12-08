// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings › Profile & account: the Linux account your terminals sign in
// to (terminal_account.go). Only the account name is saved; each new
// terminal asks for its password, and the server's operating system checks
// it. A name another member already uses waits for an organization admin.
import { h, clear } from "../dom.js";
import { t, localizeServer } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { toast } from "../components.js";

export function terminalAccountStatus(data) {
  if (!data?.account) return { kind: "warn", key: "settings.terminal_account.none" };
  if (data.status === "pending") return { kind: "warn", key: "settings.terminal_account.pending" };
  return { kind: "ok", key: "settings.terminal_account.linked" };
}

export function terminalAccountPanel() {
  let data = null;
  const input = h("input", {
    class: "input", type: "text", spellcheck: false, autocomplete: "off", maxlength: 32,
    placeholder: t("settings.terminal_account.placeholder"), "aria-label": t("settings.terminal_account.name"),
    "data-terminal-own-account": "",
  });
  const statusEl = h("span", { class: "settings-status" });
  const notes = h("div", { class: "stack" });
  const linkBtn = h("button", { class: "primary-btn sm", type: "button", "data-terminal-link": "" },
    icon("link", "sm"), t("settings.terminal_account.link"));
  const unlinkBtn = h("button", { class: "ghost-btn sm", type: "button", "data-terminal-unlink": "" },
    t("settings.terminal_account.unlink"));

  const note = (iconName, text, warn = false) => h("div", { class: `settings-note${warn ? " warn" : ""}` }, icon(iconName, "sm"), h("div", null, text));
  const footnote = (iconName, text) => h("div", { class: "settings-footnote" }, icon(iconName, "sm"), h("span", null, text));

  function render() {
    const state = data || {};
    clear(statusEl);
    const status = terminalAccountStatus(state);
    statusEl.append(h("span", { class: `pill ${status.kind}` },
      state.account ? `${state.account} · ${t(status.key)}` : t(status.key)));
    if (document.activeElement !== input) input.value = state.account || "";
    unlinkBtn.hidden = !state.account;
    const unsupported = state.supported === false;
    input.disabled = linkBtn.disabled = unsupported;
    clear(notes);
    if (unsupported) {
      notes.append(note("info", t("settings.terminal_account.unsupported")));
      return;
    }
    if (state.status === "pending") notes.append(note("clock", t("settings.terminal_account.pending_hint"), true));
    if (state.account && state.signin_available === false) {
      notes.append(note("alert", localizeServer(state.signin_unavailable || ""), true));
    }
    if (state.locked_seconds > 0) {
      notes.append(note("alert", t("settings.terminal_account.locked",
        { n: Math.max(1, Math.ceil(state.locked_seconds / 60)) }), true));
    }
    if (state.terminal_enabled === false) notes.append(note("info", t("server.error.TERMINAL_DISABLED")));
    notes.append(footnote("shield", t("settings.terminal_account.password_hint")));
  }

  async function load() {
    try {
      data = (await api.terminalAccount()).terminal_account || {};
    } catch (err) {
      data = {};
      toast(err.message, "err");
    }
    render();
  }

  async function save(account) {
    linkBtn.disabled = unlinkBtn.disabled = true;
    try {
      data = (await api.saveTerminalAccount({ account })).terminal_account || {};
      input.value = data.account || "";
      toast(t(account ? (data.status === "pending" ? "settings.terminal_account.saved_pending"
        : "settings.terminal_account.saved") : "settings.terminal_account.removed"), "ok");
    } catch (err) {
      toast(err.message, "err");
    } finally {
      linkBtn.disabled = unlinkBtn.disabled = false;
      render();
    }
  }

  linkBtn.addEventListener("click", () => {
    const account = input.value.trim();
    if (account) save(account);
  });
  input.addEventListener("keydown", (event) => {
    if (event.key === "Enter") { event.preventDefault(); linkBtn.click(); }
  });
  unlinkBtn.addEventListener("click", () => save(""));

  const panel = h("section", { class: "panel settings-panel", "data-terminal-account-panel": "" },
    h("div", { class: "panel-head" },
      h("h3", null, t("settings.terminal_account.title")),
      h("div", { class: "panel-head-actions" }, statusEl,
        h("button", { class: "ghost-btn sm", type: "button", onclick: () => load() },
          icon("refresh", "sm"), t("admin.refresh")))),
    h("div", { class: "settings-list" },
      h("div", { class: "settings-row" },
        h("div", { class: "settings-row-main" },
          h("div", { class: "settings-row-title" }, t("settings.terminal_account.name")),
          h("div", { class: "settings-row-desc" }, t("settings.terminal_account.lead"))),
        h("div", { class: "settings-row-control" }, input, linkBtn, unlinkBtn))),
    notes);
  load();
  return panel;
}
