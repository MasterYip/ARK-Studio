// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Send a message to your agent from ARK (T-0044).  Behind the Settings >
// Advanced switch "Experimental: message agents" (default on; follows the
// account, synced-switches.js).  Every entry (Home, the node menu, the
// right-click menu of agents and hosts) goes where the agent is
// (agent-conversation-model.js routeMessage): an agent session ARK runs
// opens in the Sessions sidebar with its composer focused (steer or
// continue there); an agent that reads ARK through the agent API gets a
// conversation in the same sidebar, or on Execute › Runs where the sidebar
// does not show it (agent-conversation.js).  The dialog below is left only
// for a target ARK cannot message.  Design: docs/development/agent-messaging.md.

import { h, relativeTime } from "./dom.js";
import { t } from "./i18n.js";
import { api, projectRequest, tabProjectId } from "./api.js";
import { agentNameEl, openModal, toast, tWho } from "./components.js";
import { agentDisplay } from "./agent-names.js";
import {
  MESSAGE_MAX, messagesEnabledIn, messageTargets, defaultTarget, sessionOf,
  messageStatus, messageProblem, rowTarget, withPreset,
} from "./agent-messages-model.js";
import { writeSwitch } from "./synced-switches.js";
import { routeMessage } from "./agent-conversation-model.js";
import { attachImagePaste, textWithImages } from "./image-paste.js";

export const AGENT_MESSAGES_CHANGED = "ark:agent-messages-changed";
/** detail: a routeMessage result ({ to: "session", id, unit } or { to: "conversation", target, unit }); app.js opens it. */
export const OPEN_AGENT_CONVERSATION = "ark:open-agent-conversation";

/**
 * Open the place to write to an agent: the session or the conversation in
 * the Sessions sidebar (app.js takes the event when it can show it), else
 * the dialog.
 */
export async function messageAgent({ uid = "", title = "", projectId = "", preset = null } = {}) {
  const cross = Boolean(projectId && projectId !== tabProjectId());
  const sessions = preset ? []
    : await (cross ? projectRequest(projectId, "/api/agent-sessions") : api.agentSessions())
      .then((r) => r.sessions || []).catch(() => []);
  const route = routeMessage({ preset, unitUid: uid, sessions, projectId });
  if (route.to === "dialog") return openAgentMessage({ uid, title, projectId, preset });
  const event = new CustomEvent(OPEN_AGENT_CONVERSATION, { detail: { ...route, projectId }, cancelable: true });
  // Nobody took it (no sidebar in this view): the dialog.
  if (window.dispatchEvent(event)) return openAgentMessage({ uid, title, projectId, preset });
  return null;
}

export function agentMessagesEnabled() {
  try { return messagesEnabledIn(localStorage); } catch { return true; }
}

export function setAgentMessagesEnabled(on) {
  writeSwitch("experiments", "agent_messages", on);
  window.dispatchEvent(new CustomEvent(AGENT_MESSAGES_CHANGED, { detail: { on: Boolean(on) } }));
}

/**
 * Open the conversation with `target` (an agent reply on the board or in
 * Needs you: "Open conversation"): the Sessions sidebar or Execute › Runs.
 */
export function openConversation(target, { unit = "", projectId = "", label = "" } = {}) {
  if (!target) return;
  window.dispatchEvent(new CustomEvent(OPEN_AGENT_CONVERSATION, {
    detail: { to: "conversation", target, unit, projectId, label }, cancelable: true,
  }));
}

/** The node menu entry, or null while the switch is off. */
export function agentMessageMenuItem(ctx, unit) {
  if (!agentMessagesEnabled()) return null;
  const uid = String(unit?.uid || unit?.id || "");
  return { label: t("agent_msg.menu"), icon: "message",
    onClick: () => messageAgent({ uid, title: unit?.title || "", projectId: ctx?.S?.project?.id || "" }) };
}

/**
 * Right-click menu entry for a row of the Agents or Hosts card (support-panel.js):
 * "Message this agent" / "Message agents on this host", or null while the
 * switch is off or the row cannot be messaged.
 */
export function rowMessageMenuItem(ctx, kind, row) {
  if (!agentMessagesEnabled()) return null;
  const preset = rowTarget(kind, row);
  if (!preset) return null;
  return { label: t(kind === "host" ? "agent_msg.menu_host" : "agent_msg.menu_agent"), icon: "message",
    onClick: () => messageAgent({ projectId: ctx?.S?.project?.id || "", preset }) };
}

/** The Home button, or null while the switch is off. */
export function agentMessageButton(ctx) {
  if (!agentMessagesEnabled()) return null;
  return h("button", { class: "btn sm ghost", type: "button", "data-agent-message": "",
    onclick: () => messageAgent({ projectId: ctx?.S?.project?.id || "", preset: { value: "mine", kind: "mine", label: "" } }) },
    t("agent_msg.button"));
}

function threadView(messages, project = "") {
  if (!messages.length) return h("p", { class: "muted" }, t("agent_msg.none_yet"));
  return h("div", { class: "agent-msg-thread" }, ...messages.slice(0, 8).map((m) => h("div", { class: "agent-msg-item" },
    h("div", { class: "row" },
      h("span", { class: "chip" }, t(`agent_msg.status.${messageStatus(m.status)}`)),
      h("span", { class: "muted" }, relativeTime(m.created_at))),
    h("div", { class: "agent-msg-body" }, ...textWithImages(m.body)),
    ...(Array.isArray(m.thread) ? m.thread : []).map((r) => h("div", { class: "agent-msg-reply" },
      h("b", null, ...tWho("agent_msg.reply_from", r.author_label ? agentNameEl(null, r.author_label, r) : agentDisplay(r.by))), " ",
      ...textWithImages(r.body, undefined, { project }))))));
}

/** The dialog; `uid` ties the message to a node ("Message the agent working on this"). */
export async function openAgentMessage({ uid = "", title = "", projectId = "", preset = null } = {}) {
  const cross = Boolean(projectId && projectId !== tabProjectId());
  const enc = encodeURIComponent;
  const [tokens, sessions, history] = await Promise.all([
    api.agentTokens().then((r) => r.tokens || []).catch(() => []),
    (cross ? projectRequest(projectId, "/api/agent-sessions") : api.agentSessions()).then((r) => r.sessions || []).catch(() => []),
    (cross
      ? projectRequest(projectId, `/api/agent-messages${uid ? `?unit=${enc(uid)}` : ""}`)
      : api.agentMessages(uid)).then((r) => r.messages || []).catch(() => []),
  ]);
  const targets = withPreset(messageTargets({ tokens, sessions, projectId, unitUid: uid }), preset);
  const byValue = new Map(targets.map((x) => [x.value, x]));
  const label = (x) => {
    if (x.kind === "mine") return t("agent_msg.target_mine");
    if (x.kind === "session") {
      const key = x.resume ? "agent_msg.target_session_resume"
        : x.channel === "stdin" ? "agent_msg.target_session_now" : "agent_msg.target_session_next";
      return t(key, { name: x.label });
    }
    if (x.kind === "actor") return t("agent_msg.target_actor", { name: x.label });
    if (x.kind === "host") return t("agent_msg.target_host", { name: x.label });
    return t("agent_msg.target_token", { name: x.label });
  };
  const select = h("select", { class: "select", "aria-label": t("agent_msg.to") },
    ...targets.map((x) => h("option", { value: x.value }, label(x))));
  select.value = preset?.value || defaultTarget(targets, uid);
  const input = h("textarea", { class: "textarea", style: { minHeight: "96px" }, maxlength: String(MESSAGE_MAX),
    placeholder: t("agent_msg.placeholder"), "aria-label": t("agent_msg.text") });
  attachImagePaste(input, { unit: uid });
  const how = h("p", { class: "muted small" });
  const paintHow = () => { how.textContent = t(sessionOf(select.value) ? "agent_msg.how_session" : "agent_msg.how_queue"); };
  select.addEventListener("change", paintHow);
  paintHow();
  const threadHost = h("div", null, threadView(history, projectId));
  const body = h("div", { class: "agent-msg" },
    uid ? h("p", null, t("agent_msg.about", { uid, title })) : null,
    h("label", { class: "field" }, h("span", null, t("agent_msg.to")), select),
    how,
    input,
    h("p", { class: "muted small" }, t("agent_msg.no_secrets")),
    h("h4", null, t("agent_msg.recent")),
    threadHost);
  openModal({
    title: t("agent_msg.title"),
    body,
    actions: [
      { label: t("action.cancel"), ghost: true },
      {
        label: t("agent_msg.send"), primary: true,
        onClick: async () => {
          const text = input.value.trim();
          const problem = messageProblem(text);
          if (problem) { toast(t(problem), "err"); return false; }
          try {
            const session = sessionOf(select.value);
            if (session) {
              const message = uid ? `${text}\n\n${t("agent_msg.session_node", { uid })}` : text;
              if (byValue.get(select.value)?.resume) {
                if (cross) await projectRequest(projectId, `/api/agent-sessions/${enc(session)}/continue`, { method: "POST", body: { text: message } });
                else await api.continueSession(session, message);
              } else {
                if (cross) await projectRequest(projectId, `/api/agent-sessions/${enc(session)}/steer`, { method: "POST", body: { text: message } });
                else await api.sessionSteer(session, message);
              }
              toast(t("agent_msg.sent_session"));
            } else {
              const payload = { body: text, unit: uid || undefined, target: select.value };
              if (cross) await projectRequest(projectId, "/api/agent-messages", { method: "POST", body: payload });
              else await api.sendAgentMessage(payload);
              toast(t("agent_msg.sent_queue"));
            }
          } catch (err) {
            toast(err.message, "err");
            return false;
          }
          return true;
        },
      },
    ],
  });
}
