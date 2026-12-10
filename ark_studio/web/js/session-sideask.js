// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// P0-2: Non-Intrusive Side Chat (旁白追问) Drawer + Session Quick Tools Section.

import { projectRequest, tabProjectId } from "./api.js";
import { h } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { openSessionNotesModal } from "./session-notes.js";

const request = (path, opts) => projectRequest(tabProjectId(), path, opts);

function sessionTitleText(session) {
  return (session && (session.title || session.id)) || "";
}

/**
 * Opens a non-intrusive, strictly read-only Side Chat drawer over the given
 * agent session. Never interrupts, steers, or pollutes the main session.
 */
export function openSideAskDrawer(ctx, session) {
  if (!session || !session.id) return;
  const existing = document.querySelector(".sideask-backdrop");
  if (existing) existing.remove();

  const sid = session.id;
  let items = [];
  let busy = false;
  let configured = true;

  const thread = h("div", { class: "sideask-thread" },
    h("div", { class: "muted" }, t("action.loading")));
  const input = h("textarea", {
    class: "textarea",
    rows: 2,
    placeholder: t("sideask.placeholder"),
    "aria-label": t("sideask.title"),
  });
  const sendBtn = h("button", { class: "btn sm primary", type: "button" }, t("sideask.send"));
  const clearBtn = h("button", { class: "btn sm ghost", type: "button" }, t("sideask.clear"));
  const closeBtn = h("button", { class: "btn sm ghost", type: "button" }, t("action.close"));

  const close = () => backdrop.remove();

  function paint() {
    thread.replaceChildren();
    if (!configured) {
      thread.append(h("div", { class: "sideask-card" },
        h("div", { class: "sideask-q" }, t("sideask.not_configured_title")),
        h("div", { class: "sideask-a" }, t("sideask.not_configured_hint"))));
    }
    if (!items.length) {
      const starters = [
        t("sideask.starter.doing"),
        t("sideask.starter.error"),
        t("sideask.starter.files"),
      ];
      thread.append(
        h("div", { class: "muted" }, t("sideask.empty")),
        h("div", { class: "sideask-starters" }, starters.map((q) => h("button", {
          class: "sideask-chip",
          type: "button",
          onclick: () => { input.value = q; ask(); },
        }, q))),
      );
    } else {
      items.forEach((it) => {
        thread.append(h("div", { class: "sideask-card" },
          h("div", { class: "sideask-q" }, `Q: ${it.question || ""}`),
          h("div", { class: "sideask-a" }, it.answer || ""),
          h("div", { class: "sideask-meta" }, [
            it.model || "",
            it.session_status ? `${t("filters.status")}: ${it.session_status}` : "",
            it.transcript_items ? t("sideask.snapshot_items", { n: it.transcript_items }) : "",
          ].filter(Boolean).join(" · "))));
      });
    }
    if (busy) {
      thread.append(h("div", { class: "muted" }, t("sideask.thinking")));
    }
    thread.scrollTop = thread.scrollHeight;
    sendBtn.disabled = busy;
    clearBtn.disabled = busy || !items.length;
  }

  async function load() {
    try {
      const res = await request(`/api/agent-sessions/${encodeURIComponent(sid)}/side-asks`);
      items = Array.isArray(res?.items) ? res.items : [];
      configured = res?.model_configured !== false;
    } catch (err) {
      ctx?.toast?.(err.message, "err");
    }
    paint();
  }

  async function ask() {
    const q = input.value.trim();
    if (!q || busy) return;
    busy = true;
    paint();
    try {
      const res = await request(`/api/agent-sessions/${encodeURIComponent(sid)}/side-ask`, {
        method: "POST",
        body: { question: q },
      });
      input.value = "";
      items = Array.isArray(res?.items) ? res.items : items;
    } catch (err) {
      ctx?.toast?.(err.message, "err");
    } finally {
      busy = false;
      paint();
    }
  }

  sendBtn.onclick = ask;
  input.onkeydown = (e) => {
    if (e.key === "Enter" && !e.shiftKey) {
      e.preventDefault();
      ask();
    }
  };
  clearBtn.onclick = async () => {
    if (busy) return;
    try {
      await request(`/api/agent-sessions/${encodeURIComponent(sid)}/side-asks`, { method: "DELETE" });
      items = [];
      paint();
    } catch (err) {
      ctx?.toast?.(err.message, "err");
    }
  };
  closeBtn.onclick = close;

  const drawer = h("aside", { class: "sideask-drawer", role: "dialog", "aria-label": t("sideask.title") },
    h("div", { class: "sideask-head" },
      h("div", { class: "sideask-head-row" },
        h("h3", null, icon("message", "sm"), t("sideask.title")),
        closeBtn),
      h("div", { class: "sideask-meta" }, sessionTitleText(session)),
      h("span", { class: "sideask-readonly-pill" }, icon("shield", "sm"), t("sideask.readonly_badge"))),
    thread,
    h("div", { class: "sideask-foot" },
      input,
      h("div", { class: "sideask-foot-actions" }, clearBtn, sendBtn)));

  const backdrop = h("div", {
    class: "sideask-backdrop",
    onclick: (e) => { if (e.target === backdrop) close(); },
  }, drawer);

  document.body.append(backdrop);
  input.focus();
  load();
}

/**
 * Renders the compact "Quick Inspection & Zero-Wakeup" section in the session
 * overview panel: Side Ask trigger, Zero-Wakeup Notes trigger, and MCP badge.
 */
export function sessionQuickToolsSection(ctx, session, sideSection) {
  if (!session || !session.id) return null;
  const sideCount = Number(session.side_ask_count || 0);
  const noteCount = Number(session.pending_notes_count || 0);
  const row = h("div", { class: "sw-quick-tools", dataset: { sessionQuickTools: session.id } },
    h("button", {
      class: "sw-inline-action",
      type: "button",
      dataset: { sideAskTrigger: session.id },
      title: t("sideask.button_title"),
      onclick: () => openSideAskDrawer(ctx, session),
    },
    icon("message", "sm"),
    t("sideask.button"),
    sideCount > 0 ? h("span", { class: "sw-count-pill" }, String(sideCount)) : null),
    h("button", {
      class: "sw-inline-action",
      type: "button",
      dataset: { sessionNotesTrigger: session.id },
      title: t("session_notes.button_title"),
      onclick: () => openSessionNotesModal(ctx, session),
    },
    icon("edit", "sm"),
    t("session_notes.button"),
    noteCount > 0 ? h("span", { class: "sw-count-pill" }, String(noteCount)) : null),
    session.mcp_attached ? h("span", {
      class: "mcp-attached-badge",
      dataset: { mcpAttached: "true" },
      title: t("session.mcp_attached_title"),
    }, "MCP: ark") : null); // i18n-ignore: protocol badge
  return sideSection(t("sideask.section_title"), row);
}
