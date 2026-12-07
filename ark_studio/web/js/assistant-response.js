import { h, richText, unitReference, copyText } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { S } from "./state.js";
import { crossRefLabel, toolProjectName, toolUnitRef } from "./assistant-scope-model.js";
import { isValidUiAction, renderUiActionChips } from "./ui-locator.js";

const TOOL_KEYS = {
  create_unit: "chat.tool_step.create_unit", update_unit: "chat.tool_step.update_unit",
  link_units: "chat.tool_step.link_units", search_units: "action.search",
  dispatch_task: "assistant.dispatch_title", get_unit: "chat.tool.read",
  list_units: "chat.tool.list", get_context: "chat.tool.context",
  get_infohub_context: "chat.tool.infohub", search_infohub: "chat.tool.infohub",
  get_infohub_unit: "chat.tool.infohub",
  list_projects: "chat.tool.projects", get_neighbors: "chat.tool.neighbors",
  search_ark_docs: "chat.tool.docs_search", read_ark_doc: "chat.tool.docs_read",
  search_ui_targets: "chat.tool.ui_search", locate_ui: "chat.tool.ui_locate",
  list_agent_sessions: "chat.tool.agent_sessions", get_agent_session_status: "chat.tool.agent_status",
  message_agent_session: "chat.tool.agent_message",
};
const toolLabel = (name) => TOOL_KEYS[name] ? t(TOOL_KEYS[name]) : name;

// A unit from another project reads "Team · T-0042"; clicking it opens that
// project and the unit (unit-references.js).
function labelCrossRefs(root) {
  for (const link of root.querySelectorAll("a.rich-unit-link[data-unit-ref]")) {
    const ref = link.dataset.unitRef;
    if (!ref.includes("/")) continue;
    const label = link.querySelector(".rich-unit-label");
    if (label) label.textContent = crossRefLabel(ref, S.projects, S.project?.id);
  }
  return root;
}

function resolveToolProjectId(tool, projects) {
  const direct = String(tool?.result?.project_id || tool?.result?.project?.id || "").trim();
  if (direct) return direct;
  const raw = String(tool?.args?.project || "").trim();
  if (!raw || !Array.isArray(projects)) return "";
  const lower = raw.toLowerCase();
  const match = projects.find((p) => p && (p.id === raw || String(p.name || "").toLowerCase() === lower));
  return match?.id || "";
}

function unitLink(ref) {
  return labelCrossRefs(h("span", null, unitReference(ref))).firstChild;
}

export function assistantRichText(text) {
  const root = labelCrossRefs(richText(text || ""));
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT, {
    acceptNode: (node) => node.parentElement?.closest("a, pre, .math-inline, .math-block, .mermaid-block")
      ? NodeFilter.FILTER_REJECT : NodeFilter.FILTER_ACCEPT,
  });
  const nodes = [];
  while (walker.nextNode()) nodes.push(walker.currentNode);
  for (const node of nodes) {
    const value = node.nodeValue || "";
    const pattern = /\b([A-Z]{1,4}-\d{3,5})\b/g;
    const matches = [...value.matchAll(pattern)];
    if (!matches.length) continue;
    const fragment = document.createDocumentFragment();
    let last = 0;
    for (const match of matches) {
      fragment.append(document.createTextNode(value.slice(last, match.index)), unitReference(match[1]));
      last = match.index + match[0].length;
    }
    fragment.append(document.createTextNode(value.slice(last)));
    const code = node.parentElement;
    if (code?.tagName === "CODE" && code.textContent === value) code.replaceWith(fragment);
    else node.replaceWith(fragment);
  }
  return root;
}

export function setScrollTopInstant(thread, top) {
  if (!thread) return;
  const target = Math.max(0, Number(top) || 0);
  const prev = thread.style ? thread.style.scrollBehavior : undefined;
  if (thread.style) thread.style.scrollBehavior = "auto";
  thread.scrollTop = target;
  if (thread.style) thread.style.scrollBehavior = prev || "";
}

export function scrollAssistantToBottom(thread) {
  if (!thread) return;
  const snap = () => {
    if (thread.isConnected === false) return;
    setScrollTopInstant(thread, thread.scrollHeight || 0);
  };
  snap();
  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(() => {
      snap();
      requestAnimationFrame(snap);
    });
  }
}

export function followAssistantThread(thread) {
  let pinned = true;
  let expectedTop = null;
  let lastEventProgrammatic = false;
  let snapRunId = 0;

  const applyTop = (top) => {
    const before = Number(thread.scrollTop) || 0;
    setScrollTopInstant(thread, top);
    const after = Number(thread.scrollTop) || 0;
    expectedTop = Math.abs(after - before) > 0.5 ? after : null;
  };

  thread.addEventListener("scroll", () => {
    const current = Number(thread.scrollTop) || 0;
    if (expectedTop !== null && Math.abs(current - expectedTop) <= 2) {
      expectedTop = null;
      lastEventProgrammatic = true;
      return;
    }
    expectedTop = null;
    lastEventProgrammatic = false;
    if ((thread.clientHeight || 0) <= 0) return;
    pinned = (thread.scrollHeight || 0) - current - (thread.clientHeight || 0) < 60;
  });

  const follow = (force = false) => {
    if (!force && !pinned) return;
    if (force) pinned = true;
    applyTop(thread.scrollHeight || 0);
  };

  follow.toBottom = () => {
    pinned = true;
    const runId = ++snapRunId;
    const snap = () => {
      if (snapRunId !== runId || !pinned || thread.isConnected === false) return;
      applyTop(thread.scrollHeight || 0);
    };
    snap();
    if (typeof requestAnimationFrame === "function") {
      requestAnimationFrame(() => {
        snap();
        requestAnimationFrame(snap);
      });
    }
  };

  follow.setScrollTop = (top) => {
    snapRunId += 1;
    applyTop(top);
    if ((thread.clientHeight || 0) > 0) {
      pinned = (thread.scrollHeight || 0) - (Number(thread.scrollTop) || 0) - (thread.clientHeight || 0) < 60;
    }
  };

  follow.isProgrammaticScroll = () => lastEventProgrammatic;
  follow.isPinned = () => pinned;
  return follow;
}

// Shared by the full chat and dock. Keep details and focus intact between deltas.
export function createAssistantResponse(message, { live = false, onPaint = () => {}, ctx = null, onLocateUi = null } = {}) {
  let current = message
    ? { ...message, meta: { ...(message.meta || {}) } }
    : { role: "assistant", content: "", meta: {} };
  let streaming = live, phase = "thinking", statusText = "", error = current.meta?.error || "";
  let manualReasoning = false, queued = false, lastContent = null, lastReasoning = null, lastActionsSig = "";
  const tools = new Map((message.tools || []).map((tool, i) => [String(i), tool]));
  let uiActions = Array.isArray(message.meta?.ui_actions) ? message.meta.ui_actions.filter(isValidUiAction) : [];
  const status = h("div", { class: "assistant-progress", role: "status" });
  const summary = h("summary", null, t("chat.reasoning"));
  const reasoningBody = h("div", { class: "chat-reasoning-body" });
  const reasoning = h("details", { class: "chat-reasoning" }, summary, reasoningBody);
  summary.addEventListener("click", () => { manualReasoning = true; });
  const toolBody = h("div", { class: "assistant-tool-list" });
  const toolSummary = h("summary");
  const toolDetails = h("details", { class: "assistant-tool-steps" }, toolSummary, toolBody);
  const answer = h("div", { class: "assistant-answer" });
  const actionsSlot = h("div", { class: "chat-ui-actions-slot", hidden: true });
  const failure = h("div", { class: "chat-error", role: "alert" });
  const copy = h("button", {
    class: "icon-btn assistant-copy", type: "button", title: t("action.copy"),
    "aria-label": t("action.copy"), onclick: () => copyText(current.content || ""),
  }, icon("copy", "sm"));
  const el = h("div", { class: "assistant-response" }, status, reasoning, toolDetails, answer, actionsSlot, failure, copy);

  function paint() {
    queued = false;
    const text = current.content || "", thoughts = current.meta?.reasoning || "";
    const stopped = !streaming && !error && Boolean(current.meta?.interrupted);
    el.classList.toggle("is-streaming", streaming);
    el.dataset.phase = streaming ? phase : error ? "error" : stopped ? "stopped" : "done";
    status.replaceChildren(icon(error ? "alert" : streaming ? "clock" : stopped ? "stop" : "check", "sm"),
      document.createTextNode(error ? t("chat.interrupted") : streaming
        ? statusText || t(phase === "writing" ? "chat.writing" : "chat.thinking")
        : stopped ? t("chat.stopped") : t("chat.finished")));
    reasoning.hidden = !thoughts;
    summary.textContent = streaming && phase === "thinking" && !text ? t("chat.thinking") : t("chat.reasoning");
    if (!manualReasoning) reasoning.open = streaming && phase === "thinking" && !text;
    if (lastReasoning !== thoughts) {
      const follow = reasoningBody.scrollHeight - reasoningBody.scrollTop - reasoningBody.clientHeight < 40;
      reasoningBody.textContent = thoughts;
      if (follow) reasoningBody.scrollTop = reasoningBody.scrollHeight;
      lastReasoning = thoughts;
    }
    if (lastContent !== text) {
      answer.replaceChildren(assistantRichText(text));
      lastContent = text;
    }
    answer.classList.toggle("has-caret", streaming && Boolean(text));
    toolDetails.hidden = !tools.size;
    toolSummary.textContent = t("chat.tool_steps", { n: tools.size });
    toolBody.replaceChildren(...[...tools.values()].map((tool) => {
      const label = toolLabel(tool.name), running = tool.state === "running";
      const isAgentSess = tool.name === "message_agent_session" || tool.name === "get_agent_session_status";
      const sid = isAgentSess ? String(tool.result?.session_id || tool.result?.id || tool.args?.session_id || "") : "";
      const sTitle = isAgentSess ? String(tool.result?.session_title || tool.result?.title || "") : "";
      const target = isAgentSess
        ? (sTitle || sid)
        : (tool.args?.ref || tool.args?.query || tool.args?.path || tool.args?.target_id || tool.args?.title || "");
      const where = toolProjectName(tool, S.projects, S.project?.id);
      const ref = toolUnitRef(tool.result);
      const deliveryStatus = tool.name === "message_agent_session" && !running && tool.ok !== false
        ? String(tool.result?.status || "") : "";
      const deliveryKey = deliveryStatus === "queued" ? "chat.tool.agent_queued"
        : deliveryStatus === "resumed" ? "chat.tool.agent_resumed"
        : deliveryStatus === "sent" ? "chat.tool.agent_sent" : "";
      const sessBtn = sid && (ctx?.openSessionInSidebar || ctx?.openSessionSidebar || ctx?.go)
        ? h("button", {
          type: "button",
          class: "assistant-session-link",
          title: t("chat.tool.agent_open", { id: sid }),
          onclick: () => {
            const projectId = resolveToolProjectId(tool, S.projects);
            const unit = String(tool.result?.unit || tool.args?.unit || "");
            const opened = ctx?.openSessionInSidebar?.(sid, { projectId, unit });
            if (opened === false || !ctx?.openSessionInSidebar) {
              if (ctx?.openSessionSidebar) ctx.openSessionSidebar();
              else ctx?.go?.("runs");
            }
          },
        }, sTitle || sid)
        : (target ? h("span", { class: "assistant-tool-target" }, String(target)) : null);
      return h("div", { class: `assistant-tool-row ${running ? "running" : tool.ok === false ? "err" : ""}` },
        icon(running ? "clock" : tool.ok === false ? "alert" : "check", "sm"),
        h("span", null, label), where ? h("span", { class: "assistant-tool-target" }, t("chat.in_project", { name: where })) : null,
        sessBtn,
        deliveryKey ? h("span", { class: "assistant-delivery-badge" }, t(deliveryKey)) : null,
        ref ? unitLink(ref) : null);
    }));
    const actionsSig = uiActions.map((a) => a.target_id).join("|");
    if (actionsSig !== lastActionsSig) {
      lastActionsSig = actionsSig;
      const chips = renderUiActionChips(uiActions, ctx, { onLocate: onLocateUi });
      actionsSlot.hidden = !chips;
      if (chips) actionsSlot.replaceChildren(chips);
      else actionsSlot.replaceChildren();
    }
    failure.hidden = !error;
    failure.textContent = error;
    copy.hidden = streaming || !text;
    onPaint();
  }
  function schedule() {
    if (queued) return;
    queued = true;
    requestAnimationFrame(paint);
  }
  paint();
  return {
    el,
    push(event) {
      if (event.type === "status") {
        phase = event.phase || "thinking";
        statusText = event.text || "";
      } else if (event.type === "reasoning") {
        current.meta ||= {};
        current.meta.reasoning = (current.meta.reasoning || "") + (event.text || "");
        phase = "thinking"; statusText = "";
      } else if (event.type === "content") {
        current.content = (current.content || "") + (event.text || "");
        phase = "writing"; statusText = "";
      } else if (event.type === "tool") {
        tools.set(event.id, { ...tools.get(event.id), ...event });
        phase = "tool";
        statusText = event.state === "running" ? toolLabel(event.name) : t("chat.thinking");
      } else if (event.type === "steer_queued" || event.type === "steer_applied") {
        phase = "thinking";
        statusText = t("chat.steer_applied");
      } else if (event.type === "ui_action" && isValidUiAction(event.action)) {
        if (!uiActions.some((a) => a.target_id === event.action.target_id)) {
          uiActions = [...uiActions, event.action];
          current.meta ||= {};
          current.meta.ui_actions = uiActions;
        }
      }
      schedule();
    },
    finish(final = current) {
      current = final ? { ...final, meta: { ...(final.meta || {}) } } : current;
      streaming = false; tools.clear();
      (final.tools || []).forEach((tool, i) => tools.set(String(i), tool));
      if (Array.isArray(final.meta?.ui_actions) && final.meta.ui_actions.length) {
        uiActions = final.meta.ui_actions.filter(isValidUiAction);
      }
      paint();
    },
    fail(text) {
      streaming = false; error = text;
      current.meta ||= {}; current.meta.error = text;
      paint();
    },
  };
}
