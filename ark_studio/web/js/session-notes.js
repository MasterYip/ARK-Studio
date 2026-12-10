// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only

// P1-2: Zero-Wakeup Notes (零唤醒注记) + Idempotency Key UI for Agent Sessions.

import { projectRequest, tabProjectId } from "./api.js";
import { openModal } from "./components.js";
import { h } from "./dom.js";
import { t } from "./i18n.js";

const request = (path, opts) => projectRequest(tabProjectId(), path, opts);

/**
 * Opens the Zero-Wakeup Notes modal for a session: lets the user view, add, or
 * remove background notes that queue silently without waking an idle session or
 * interrupting a running turn, and automatically attach on the next real wake.
 */
export function openSessionNotesModal(ctx, session) {
  if (!session || !session.id) return;
  const sid = session.id;
  let notes = [];

  const listWrap = h("div", { class: "session-notes-list" },
    h("div", { class: "muted" }, t("action.loading")));
  const input = h("textarea", {
    class: "textarea",
    rows: 3,
    placeholder: t("session_notes.placeholder"),
    "aria-label": t("session_notes.title"),
  });
  const keyInput = h("input", {
    class: "input",
    type: "text",
    placeholder: t("session_notes.idempotency_placeholder"),
    "aria-label": t("session_notes.idempotency_label"),
  });

  function paint() {
    listWrap.replaceChildren();
    if (!notes.length) {
      listWrap.append(h("div", { class: "muted" }, t("session_notes.empty")));
      return;
    }
    notes.forEach((n) => {
      listWrap.append(h("div", { class: "session-note-row", dataset: { noteId: n.id } },
        h("div", null,
          h("div", { class: "session-note-body" }, n.body || ""),
          h("div", { class: "session-note-meta" }, [
            n.author || "",
            n.at || "",
            n.idempotency_key ? `key: ${n.idempotency_key}` : "",
          ].filter(Boolean).join(" · "))),
        h("button", {
          class: "btn sm ghost",
          type: "button",
          onclick: async () => {
            try {
              const res = await request(`/api/agent-sessions/${encodeURIComponent(sid)}/notes/${encodeURIComponent(n.id)}`, { method: "DELETE" });
              notes = Array.isArray(res?.notes) ? res.notes : notes.filter((x) => x.id !== n.id);
              session.pending_notes_count = notes.length;
              paint();
            } catch (err) {
              ctx?.toast?.(err.message, "err");
            }
          },
        }, t("action.delete"))));
    });
  }

  async function load() {
    try {
      const res = await request(`/api/agent-sessions/${encodeURIComponent(sid)}/notes`);
      notes = Array.isArray(res?.notes) ? res.notes : [];
      session.pending_notes_count = notes.length;
    } catch (err) {
      ctx?.toast?.(err.message, "err");
    }
    paint();
  }

  openModal({
    title: `${t("session_notes.title")} · ${session.title || sid}`,
    body: h("div", null,
      h("p", { class: "muted" }, t("session_notes.hint")),
      listWrap,
      h("div", { class: "field" }, h("label", null, t("session_notes.new_label")), input),
      h("div", { class: "field" }, h("label", null, t("session_notes.idempotency_label")), keyInput)),
    actions: [
      { label: t("action.close"), ghost: true },
      {
        label: t("session_notes.queue_btn"),
        primary: true,
        onClick: async () => {
          const text = input.value.trim();
          if (!text) {
            ctx?.toast?.(t("session_notes.empty_err"), "err");
            input.focus();
            return false;
          }
          try {
            const res = await request(`/api/agent-sessions/${encodeURIComponent(sid)}/notes`, {
              method: "POST",
              body: {
                body: text,
                idempotency_key: keyInput.value.trim(),
              },
            });
            notes = Array.isArray(res?.notes) ? res.notes : notes;
            session.pending_notes_count = notes.length;
            input.value = "";
            keyInput.value = "";
            paint();
            ctx?.toast?.(
              res?.deduplicated ? t("session_notes.deduplicated") : t("session_notes.queued"),
              "ok",
            );
            return false; // keep modal open so user sees queued list updated
          } catch (err) {
            ctx?.toast?.(err.message, "err");
            return false;
          }
        },
      },
    ],
  });

  load();
}
