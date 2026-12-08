// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Home › Needs you › "Agent questions": the person's sessions whose last
// turn ended cleanly but asks them something (server: sessions/waiting.go,
// GET /api/agent-sessions/notices items with outcome "waiting").  One row per
// session: the questions read from its last message (up to 5 lines), or "N
// decisions already in Needs you" when the agent put them in ARK as open
// decisions (they are listed below as cards), and Reply (sends the next
// message to the session), Open session and Mark handled.  The pure part is
// session-notices-model.js agentQuestionEntries.
import { h, fmtDateTime, relativeTime } from "./dom.js";
import { t } from "./i18n.js";
import { keepDraft, dropDraft } from "./drafts.js";
import { icon } from "./icons.js";
import { toast } from "./components.js";
import { api } from "./api.js";
import { isActiveSession } from "./session-model.js";
import { agentQuestionEntries } from "./session-notices-model.js";
import { bindImageInput, imageTray, readImages, releaseImages } from "./session-images.js";
import { imageContext } from "./session-sidebar-model.js";
import { SESSION_NOTICES, markSessionSeen, refreshSessionNotices, sessionNotices } from "./session-notices.js";

/** The agent questions of the current project (Home rows and the Home badge). */
export function agentQuestions(ctx) {
  return agentQuestionEntries(sessionNotices(ctx).items);
}

function openSession(ctx, id) {
  ctx.S.selectedSessionId = id;
  ctx.S.sessionThreadMode = "thread";
  if (ctx.navigateWorkspace) ctx.navigateWorkspace("execute", "sessions");
  else ctx.setTaskView?.("sessions");
}

/**
 * Sends the person's answer: a steer while the session lives, else its next
 * turn.  Pasted images go with it as context (image_data): the server saves
 * them in the session's workspace and tells the agent their paths.
 */
async function sendReply(id, text, images = []) {
  const data = await api.agentSession(id, { fresh: true }).catch(() => null);
  const session = data?.session || data;
  const context = images.length ? imageContext(images) : null;
  if (session && isActiveSession(session)) await api.sessionSteer(id, text, context);
  else await api.continueSession(id, text, context ? { context } : {});
}

function questionRow(ctx, entry) {
  const wrap = h("div", { class: "needs-reply-row agent-question-row", dataset: { sessionId: entry.id } });
  let box = null;
  let images = [];
  const closeBox = () => { box?.remove(); box = null; releaseImages(images); images = []; };
  const openBox = () => {
    if (box) { box.querySelector("textarea")?.focus(); return; }
    const area = h("textarea", { class: "textarea comments-input comment-reply-input", rows: "2",
      placeholder: t("needs.agent_q.reply_placeholder", { name: entry.title }), "aria-label": t("needs.agent_q.reply") });
    keepDraft(area, `board:session::${entry.id}`);
    // Images: paste or drop; thumbnails above the box until sent.
    const tray = h("div", { class: "agent-q-images" });
    const paintTray = () => tray.replaceChildren(...[imageTray(images, (image) => {
      releaseImages([image]);
      images = images.filter((x) => x.id !== image.id);
      paintTray();
    })].filter(Boolean));
    bindImageInput(area, async (files) => {
      const { images: added, errors } = await readImages(files, images.length);
      for (const message of errors) toast(message, "err");
      images = [...images, ...added];
      paintTray();
    });
    const send = h("button", { class: "btn sm primary", type: "button", dataset: { agentQAction: "send" } }, icon("send", "sm"), t("comments.reply_send"));
    const submit = async () => {
      const text = area.value.trim();
      if (!text && !images.length) { area.focus(); return; }
      send.disabled = true;
      try {
        await sendReply(entry.id, text, images);
        dropDraft(area);
        toast(t("needs.agent_q.sent"), "ok");
        closeBox();
        refreshSessionNotices(ctx);
      } catch (err) { toast(err.message, "err"); send.disabled = false; }
    };
    send.addEventListener("click", submit);
    area.addEventListener("keydown", (event) => {
      if (event.key === "Enter" && (event.ctrlKey || event.metaKey)) { event.preventDefault(); submit(); }
      if (event.key === "Escape") { event.preventDefault(); event.stopPropagation(); closeBox(); }
    });
    box = h("div", { class: "comment-reply-box" }, tray, area,
      h("div", { class: "comment-reply-actions" }, h("span", { class: "muted comments-hint" }, t("comments.reply_hint")),
        h("button", { class: "btn sm ghost", type: "button", onclick: closeBox }, t("action.cancel")), send));
    wrap.appendChild(box);
    area.focus();
  };
  const stop = (fn) => (event) => { event.stopPropagation(); fn(); };
  const line = h("div", {
    class: "needs-reply-line agent-question-line", role: "button", tabindex: "0",
    onclick: () => openSession(ctx, entry.id),
    onkeydown: (event) => { if (event.key === "Enter" && event.target === event.currentTarget) { event.preventDefault(); openSession(ctx, entry.id); } },
  },
    h("span", { class: "sw-unseen-dot waiting", "aria-hidden": "true" }),
    h("span", { class: "needs-reply-text" },
      h("b", { class: "needs-reply-who agent" }, icon("cpu", "sm"), entry.title),
      h("span", { class: "needs-reply-verb" }, t("needs.agent_q.verb"))),
    entry.at ? h("time", { class: "needs-age", title: fmtDateTime(entry.at) }, relativeTime(entry.at)) : null,
    h("span", { class: "needs-reply-actions" },
      h("button", { class: "link", type: "button", dataset: { agentQAction: "reply" }, onclick: stop(openBox) }, t("needs.agent_q.reply")),
      h("button", { class: "link", type: "button", dataset: { agentQAction: "open" }, onclick: stop(() => openSession(ctx, entry.id)) }, t("needs.agent_q.open")),
      h("button", { class: "link", type: "button", title: t("needs.agent_q.handled_title"), dataset: { agentQAction: "handled" },
        onclick: stop(() => markSessionSeen(ctx, entry.id)) }, t("needs.agent_q.handled"))));
  wrap.appendChild(line);
  if (entry.decisions.length) {
    wrap.appendChild(h("div", { class: "agent-question-list muted" },
      t("needs.agent_q.decisions", { n: entry.decisions.length }), " ",
      entry.decisions.map((d) => h("button", { class: "link needs-uid", type: "button", title: d.title,
        onclick: () => ctx.openUnit?.(d.uid) }, d.uid))));
  } else if (entry.questions.length) {
    wrap.appendChild(h("ul", { class: "agent-question-list" }, entry.questions.map((q) => h("li", null, q))));
  }
  return wrap;
}

/** The "Agent questions" block of Needs you, or null when no session waits on the person. */
export function agentQuestionsSection(ctx) {
  const entries = agentQuestions(ctx);
  if (!entries.length) return null;
  return h("div", { class: "needs-assigned needs-replies agent-questions", "aria-label": t("needs.agent_q.title") },
    h("div", { class: "needs-assigned-title", title: t("needs.agent_q.hint") }, t("needs.agent_q.title"),
      h("span", { class: "needs-count" }, String(entries.length))),
    h("div", { class: "needs-reply-list" }, entries.map((entry) => questionRow(ctx, entry))));
}

// Redraw Needs you and the Home badge when the waiting sessions change.
let lastSignature = "";
export function watchAgentQuestions(ctx, onChange) {
  window.addEventListener(SESSION_NOTICES, () => {
    const signature = JSON.stringify(agentQuestions(ctx));
    if (signature === lastSignature) return;
    lastSignature = signature;
    onChange();
  });
}
