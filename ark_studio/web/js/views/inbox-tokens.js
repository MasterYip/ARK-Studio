// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Settings → Personal → Agent access: Inbox push tokens.  A push token can
// only add items to the person's Inbox (and read the status of the items it
// added): give it to InfoHub, a chat bot or a script.  The server stores a
// hash; the value is shown once here (routes_inbox.go).
import { h, clear, fmtDateTime, relativeTime, copyText } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { openModal, toast } from "../components.js";

function reveal(secret, onDone) {
  const input = h("input", { class: "input", type: "text", value: secret, readonly: true, onfocus: (e) => e.target.select() });
  return h("div", { class: "agent-token-reveal notice" },
    icon("alert", "sm"),
    h("div", { class: "stack" },
      h("b", null, t("tokens.once")),
      h("div", { class: "token-row" }, input,
        h("button", {
          class: "primary-btn", type: "button",
          onclick: async () => {
            const ok = await copyText(secret);
            toast(ok ? t("tokens.copied") : t("start.copy_failed"), ok ? "ok" : "err");
          },
        }, icon("copy", "sm"), t("tokens.copy")),
        h("button", { class: "ghost-btn", type: "button", onclick: onDone }, t("tokens.done")))));
}

export function inboxTokensPanel() {
  const label = h("input", { class: "input", maxlength: 80, placeholder: t("inbox_tokens.label_placeholder") });
  const project = h("select", { class: "select" }, h("option", { value: "" }, t("inbox_tokens.personal")));
  const revealEl = h("div");
  const list = h("div", { class: "agent-token-list" });
  const count = h("span", { class: "pill" });
  const endpoint = `${location.origin}${location.pathname.replace(/\/[^/]*$/, "")}/api/inbox/v1/items`;
  let state = { tokens: [] };
  let names = {};

  const render = () => {
    clear(list);
    count.textContent = t("tokens.count", { count: state.tokens.length });
    if (!state.tokens.length) {
      list.appendChild(h("div", { class: "empty sm" }, t("inbox_tokens.empty")));
      return;
    }
    for (const item of state.tokens) {
      list.appendChild(h("div", { class: "agent-token-item", "data-inbox-token-id": item.id },
        h("div", { class: "agent-token-main" },
          h("b", null, item.label),
          h("code", null, `${item.prefix}…`),
          h("span", { class: "pill" }, item.project ? (names[item.project] || item.project) : t("inbox_tokens.personal"))),
        h("div", { class: "agent-token-meta muted" },
          h("span", null, t("tokens.created_at", { date: fmtDateTime(item.created_at) })),
          h("span", null, t("tokens.last_used", { date: item.last_used_at ? relativeTime(item.last_used_at) : t("tokens.never_used") }))),
        h("button", {
          class: "ghost-btn danger sm", type: "button",
          onclick: () => openModal({
            title: t("inbox_tokens.revoke_title"),
            body: h("p", null, t("inbox_tokens.revoke_body", { label: item.label, prefix: item.prefix })),
            actions: [
              { label: t("action.cancel"), ghost: true },
              {
                label: t("tokens.revoke"), primary: true,
                onClick: async () => {
                  try { state = await api.revokeInboxToken(item.id); }
                  catch (err) { toast(err.message, "err"); return false; }
                  toast(t("tokens.revoked"), "ok");
                  render();
                },
              },
            ],
          }),
        }, icon("ban", "sm"), t("tokens.revoke"))));
    }
  };
  const load = async () => {
    try {
      state = await api.inboxTokens();
      render();
    } catch (err) {
      clear(list);
      list.appendChild(h("div", { class: "notice" }, icon("alert"), h("div", null, err.message)));
    }
    try {
      const inbox = await api.inbox({ status: "open", limit: 1 });
      names = Object.fromEntries((inbox.projects || []).map((p) => [p.id, p.name]));
      for (const p of inbox.projects || []) project.appendChild(h("option", { value: p.id }, p.name));
      render();
    } catch { /* the project list is optional */ }
  };
  const create = h("button", {
    class: "primary-btn", type: "button",
    onclick: async () => {
      create.disabled = true;
      try {
        const data = await api.createInboxToken({ label: label.value.trim(), project: project.value });
        state = data;
        label.value = "";
        render();
        clear(revealEl);
        revealEl.appendChild(reveal(data.token, () => clear(revealEl)));
      } catch (err) { toast(err.message, "err"); }
      finally { create.disabled = false; }
    },
  }, icon("plus", "sm"), t("inbox_tokens.create"));

  const panel = h("section", { class: "panel settings-panel agent-tokens-panel inbox-tokens-panel" },
    h("div", { class: "panel-head" }, h("h3", null, t("inbox_tokens.title")), count),
    h("p", { class: "settings-lead" }, t("inbox_tokens.lead")),
    h("div", { class: "assistant-api-grid" },
      h("div", { class: "field" }, h("label", null, t("tokens.label")), label),
      h("div", { class: "field" }, h("label", null, t("inbox_tokens.project")), project)),
    h("div", { class: "assistant-api-actions" }, create),
    revealEl,
    list,
    h("div", { class: "settings-footnote" }, icon("info", "sm"),
      h("span", null, t("inbox_tokens.endpoint"), " ", h("code", null, `POST ${endpoint}`), // i18n-ignore: HTTP method
        " · ", t("inbox_tokens.docs"))));
  load();
  return panel;
}
