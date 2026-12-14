// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, richText, unitReference, copyText } from "./dom.js";
import { icon } from "./icons.js";
import { t } from "./i18n.js";
import { S } from "./state.js";
import { crossRefLabel, toolProjectName, toolUnitRef } from "./assistant-scope-model.js";
import { isValidUiAction, renderUiActionChips } from "./ui-locator.js";
import {
  isValidActionProposal,
  normalizeActionProposal,
  upsertActionProposal,
  renderActionProposalCards,
} from "./assistant-proposals.js";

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
  ark_api_list: "chat.tool.api_list", ark_api_call: "chat.tool.api_call",
  get_unit_comments: "chat.tool.unit_comments", reply_comment: "chat.tool.reply_comment",
  list_reviews: "chat.tool.list_reviews", get_review: "chat.tool.get_review",
  get_claim_checks: "chat.tool.claim_checks", get_gpu_status: "chat.tool.gpu_status",
  read_workspace_file: "chat.tool.read_workspace_file", search_workspace: "chat.tool.search_workspace",
  get_my_board: "chat.tool.my_board", run_shell_command: "chat.tool.run_shell",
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

/** Formats elapsed duration since `startedAtMs` in compact tabular `m:ss` / `h:mm:ss`. */
export function formatAssistantElapsed(startedAtMs, nowMs = Date.now()) {
  const start = Number(startedAtMs);
  if (!Number.isFinite(start) || start <= 0) return "";
  const secs = Math.max(0, Math.floor((nowMs - start) / 1000));
  const hrs = Math.floor(secs / 3600);
  const mins = Math.floor((secs % 3600) / 60);
  const rem = secs % 60;
  const pad = (n) => (n < 10 ? `0${n}` : String(n));
  if (hrs > 0) return `${hrs}:${pad(mins)}:${pad(rem)}`;
  return `${mins}:${pad(rem)}`;
}

/** Extracts a clean single-line preview of the latest reasoning line (matches Sessions). */
export function summarizeAssistantReasoning(text, maxLen = 110) {
  const lines = String(text || "").split(/\n+/).map((line) => line.trim()).filter(Boolean);
  const last = lines[lines.length - 1] || "";
  const clean = last.replace(/^[-*#>\s]+/, "").replace(/[*_`]/g, "");
  return clean.length > maxLen ? `${clean.slice(0, maxLen)}…` : clean;
}

function formatToolTargetBase(tool) {
  if (!tool || typeof tool !== "object") return "";
  const isAgentSess = tool.name === "message_agent_session" || tool.name === "get_agent_session_status";
  if (isAgentSess) {
    const sid = String(tool.result?.session_id || tool.result?.id || tool.args?.session_id || "");
    const sTitle = String(tool.result?.session_title || tool.result?.title || "");
    return (sTitle || sid).trim();
  }
  if (tool.name === "ark_api_call") {
    const method = String(tool.args?.method || "").trim().toUpperCase();
    const apiPath = String(tool.args?.path || "").trim();
    return [method, apiPath].filter(Boolean).join(" ").trim();
  }
  if (tool.name === "run_shell_command") {
    const cmd = String(tool.args?.command || "").trim();
    const short = cmd.length > 72 ? `${cmd.slice(0, 72)}…` : cmd;
    return tool.args?.pty && short ? `[PTY] ${short}` : short;
  }
  if (tool.name === "ark_api_list") {
    return String(tool.args?.domain || tool.args?.query || "").trim();
  }
  if (tool.name === "get_review") {
    return String(tool.args?.id || "").trim();
  }
  if (tool.name === "get_gpu_status") {
    return String(tool.args?.view || "").trim();
  }
  return String(
    tool.args?.ref
    || tool.args?.query
    || tool.args?.path
    || tool.args?.target_id
    || tool.args?.title
    || (tool.args?.source && tool.args?.target ? `${tool.args.source} → ${tool.args.target}` : "")
    || tool.args?.type
    || "",
  ).trim();
}

/** Builds a concise human-readable target label for one Assistant tool call. */
export function describeAssistantToolTarget(tool, projects = [], currentProjectId = "") {
  if (!tool || typeof tool !== "object") return "";
  const base = formatToolTargetBase(tool);
  const where = toolProjectName(tool, projects, currentProjectId);
  if (base && where) return `${where} · ${base}`;
  return base || where || "";
}

/**
 * Computes the Session-style summary header state for the Assistant tool activity row.
 */
export function buildAssistantToolHeader(toolsList, {
  streaming = false,
  labelOf = toolLabel,
  targetOf = (tool) => describeAssistantToolTarget(tool, S.projects, S.project?.id),
  translate = t,
} = {}) {
  const list = Array.isArray(toolsList) ? toolsList.filter(Boolean) : [];
  const count = list.length;
  if (!count) return { empty: true, running: false, failed: 0, label: "", preview: "", stepBadge: "" };
  let runningTool = null;
  let failed = 0;
  for (const item of list) {
    if (item.state === "running") runningTool = item;
    if (item.state !== "running" && item.ok === false) failed += 1;
  }
  const latest = list[count - 1];
  if (streaming && runningTool) {
    const activeLabel = labelOf(runningTool.name);
    const activeTarget = targetOf(runningTool);
    return {
      empty: false,
      running: true,
      failed,
      label: translate("chat.tool_running", { tool: activeLabel }),
      preview: activeTarget,
      stepBadge: count > 1 ? translate("chat.tool_step_badge", { n: count }) : "",
    };
  }
  let preview = "";
  if (streaming && latest) {
    const latestLabel = labelOf(latest.name);
    const latestTarget = targetOf(latest);
    preview = latestTarget ? `${latestLabel} · ${latestTarget}` : latestLabel;
  } else {
    const unique = [];
    for (const item of list) {
      const lbl = labelOf(item.name);
      if (lbl && !unique.includes(lbl)) unique.push(lbl);
      if (unique.length >= 3) break;
    }
    preview = unique.join("、") + (count > unique.length && unique.length >= 3 ? "…" : "");
  }
  return {
    empty: false,
    running: false,
    failed,
    label: translate("chat.tool_steps", { n: count }),
    preview,
    stepBadge: "",
  };
}

/** Computes the Session-style bottom live status text while streaming. */
export function buildAssistantLivePhaseText({
  phase = "thinking",
  statusText = "",
  toolsList = [],
  hasContent = false,
  labelOf = toolLabel,
  targetOf = (tool) => describeAssistantToolTarget(tool, S.projects, S.project?.id),
  translate = t,
} = {}) {
  if (phase === "stopping") return translate("chat.stopping");
  const list = Array.isArray(toolsList) ? toolsList : [];
  let runningTool = null;
  for (let i = list.length - 1; i >= 0; i -= 1) {
    if (list[i]?.state === "running") {
      runningTool = list[i];
      break;
    }
  }
  if (runningTool) {
    const action = translate("chat.tool_running", { tool: labelOf(runningTool.name) });
    const target = targetOf(runningTool);
    return target ? `${action} · ${target}` : action;
  }
  if (phase === "writing" || hasContent) return translate("chat.writing");
  return statusText || translate("chat.thinking");
}

// Shared by the full chat and dock. Keep details and focus intact between deltas.
export function createAssistantResponse(message, {
  live = false,
  startedAt = 0,
  onPaint = () => {},
  ctx = null,
  onLocateUi = null,
  onProposalUpdate = null,
  proposalRequestFn = null,
  refreshBootstrap = null,
} = {}) {
  let current = message
    ? { ...message, meta: { ...(message.meta || {}) } }
    : { role: "assistant", content: "", meta: {} };
  let streaming = live, phase = "thinking", statusText = "", error = current.meta?.error || "";
  let manualReasoning = false, queued = false, lastContent = null, lastReasoning = null, lastActionsSig = "", lastProposalsSig = "";
  let liveTimer = null;
  const parsedStart = Number(startedAt);
  const startMs = Number.isFinite(parsedStart) && parsedStart > 0 ? parsedStart : (live ? Date.now() : 0);
  const tools = new Map((message?.tools || []).map((tool, i) => [String(i), tool]));
  let uiActions = Array.isArray(message?.meta?.ui_actions) ? message.meta.ui_actions.filter(isValidUiAction) : [];
  let actionProposals = Array.isArray(message?.meta?.action_proposals)
    ? message.meta.action_proposals.map((p) => normalizeActionProposal(p)).filter(Boolean)
    : [];

  const status = h("div", { class: "assistant-progress", role: "status", hidden: live });

  // Session-style reasoning activity row (.sw-act.sw-thought)
  const reasoningLabel = h("span", { class: "sw-act-label" }, t("chat.reasoning"));
  const reasoningPreview = h("span", { class: "sw-act-preview" });
  const summary = h("summary", { class: "sw-act-head" },
    h("span", { class: "sw-act-icon" }, icon("sparkles", "sm")),
    reasoningLabel,
    reasoningPreview,
    h("span", { class: "sw-act-chev" }, icon("chevronRight", "sm")));
  const reasoningBody = h("div", { class: "sw-act-body sw-thought-body chat-reasoning-body" });
  const reasoning = h("details", { class: "sw-act sw-thought assistant-thought" }, summary, reasoningBody);
  summary.addEventListener("click", () => { manualReasoning = true; });

  // Session-style live tool activity row (.sw-act.assistant-tool-act)
  const toolIcon = h("span", { class: "sw-act-icon" }, icon("cpu", "sm"));
  const toolLabelNode = h("span", { class: "sw-act-label" });
  const toolPreviewNode = h("span", { class: "sw-act-preview" });
  const toolBadgeNode = h("span", { class: "sw-act-status", hidden: true });
  const toolFailNode = h("span", { class: "sw-act-fail", hidden: true });
  const toolSummary = h("summary", { class: "sw-act-head" },
    toolIcon,
    toolLabelNode,
    toolPreviewNode,
    toolBadgeNode,
    toolFailNode,
    h("span", { class: "sw-act-chev" }, icon("chevronRight", "sm")));
  const toolBody = h("div", { class: "sw-act-body assistant-tool-list" });
  const toolDetails = h("details", { class: "sw-act assistant-tool-steps assistant-tool-act" }, toolSummary, toolBody);

  const answer = h("div", { class: "assistant-answer" });
  const actionsSlot = h("div", { class: "chat-ui-actions-slot", hidden: true });
  const proposalsSlot = h("div", { class: "chat-action-proposals-slot", hidden: true });
  const failure = h("div", { class: "chat-error", role: "alert" });

  // Session-style bottom live status footer (.sw-live-row)
  const liveLabelNode = h("span", { class: "sw-live-label" });
  const liveTimeNode = h("span", { class: "sw-live-time" });
  const liveRow = h("div", { class: "sw-live-row assistant-live-row", role: "status", hidden: !live },
    h("span", { class: "sw-live-spark", "aria-hidden": "true" }, h("i"), h("i"), h("i")),
    liveLabelNode,
    liveTimeNode);

  const copy = h("button", {
    class: "icon-btn assistant-copy", type: "button", title: t("action.copy"),
    "aria-label": t("action.copy"), onclick: () => copyText(current.content || ""),
  }, icon("copy", "sm"));
  const el = h("div", { class: "assistant-response" },
    status, reasoning, toolDetails, answer, actionsSlot, proposalsSlot, failure, liveRow, copy);

  function stopLiveTimer() {
    if (liveTimer) {
      clearInterval(liveTimer);
      liveTimer = null;
    }
  }

  function tickLiveTime() {
    if (!streaming || el.isConnected === false) {
      if (!streaming) stopLiveTimer();
      return;
    }
    liveTimeNode.textContent = formatAssistantElapsed(startMs);
  }

  function ensureLiveTimer() {
    if (!streaming) {
      stopLiveTimer();
      return;
    }
    liveTimeNode.textContent = formatAssistantElapsed(startMs);
    if (!liveTimer && typeof setInterval === "function") {
      liveTimer = setInterval(tickLiveTime, 1000);
    }
  }

  function paint() {
    queued = false;
    const text = current.content || "", thoughts = current.meta?.reasoning || "";
    const stopped = !streaming && !error && Boolean(current.meta?.interrupted);
    const toolList = [...tools.values()];
    el.classList.toggle("is-streaming", streaming);
    el.dataset.phase = streaming ? phase : error ? "error" : stopped ? "stopped" : "done";

    // Top completed status line is hidden during streaming because the bottom
    // Session-style live row carries animated status + elapsed time.
    status.hidden = streaming;
    if (!streaming) {
      status.replaceChildren(
        icon(error ? "alert" : stopped ? "stop" : "check", "sm"),
        document.createTextNode(error ? t("chat.interrupted") : stopped ? t("chat.stopped") : t("chat.finished")),
      );
    }

    // Reasoning activity row (Session-style shimmer + 1-line preview)
    const thinkingLive = streaming && phase === "thinking" && !text;
    reasoning.hidden = !thoughts;
    reasoning.classList.toggle("running", thinkingLive);
    reasoningLabel.textContent = thinkingLive ? t("chat.thinking") : t("chat.reasoning");
    const thoughtPreview = summarizeAssistantReasoning(thoughts);
    reasoningPreview.textContent = thoughtPreview;
    reasoningPreview.hidden = !thoughtPreview;
    if (!manualReasoning) reasoning.open = thinkingLive;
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

    // Tool activity row (Session-style live shimmering head + expandable step cards)
    const header = buildAssistantToolHeader(toolList, { streaming });
    toolDetails.hidden = header.empty;
    if (!header.empty) {
      toolDetails.classList.toggle("running", header.running);
      toolDetails.classList.toggle("failed", !header.running && header.failed > 0);
      toolLabelNode.textContent = header.label;
      toolPreviewNode.textContent = header.preview;
      toolPreviewNode.hidden = !header.preview;
      toolBadgeNode.hidden = !header.stepBadge;
      toolBadgeNode.classList.toggle("running", header.running);
      toolBadgeNode.textContent = header.stepBadge;
      toolFailNode.hidden = !(header.failed > 0 && !header.running);
      toolFailNode.textContent = header.failed > 0 ? t("chat.tool_failed_n", { n: header.failed }) : "";
    }
    toolBody.replaceChildren(...toolList.map((tool) => {
      const label = toolLabel(tool.name), running = tool.state === "running";
      const isAgentSess = tool.name === "message_agent_session" || tool.name === "get_agent_session_status";
      const sid = isAgentSess ? String(tool.result?.session_id || tool.result?.id || tool.args?.session_id || "") : "";
      const sTitle = isAgentSess ? String(tool.result?.session_title || tool.result?.title || "") : "";
      const target = formatToolTargetBase(tool);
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
      const statusBadge = running
        ? h("span", { class: "sw-act-status running" }, t("chat.tool_status_running"))
        : (tool.ok === false ? h("span", { class: "sw-act-status error" }, t("chat.tool_status_failed")) : null);
      return h("div", { class: `sw-act-item assistant-tool-row ${running ? "running" : tool.ok === false ? "err error" : ""}`.trim() },
        icon(running ? "clock" : tool.ok === false ? "alert" : "check", "sm"),
        h("span", { class: "assistant-tool-name" }, label),
        where ? h("span", { class: "assistant-tool-target" }, t("chat.in_project", { name: where })) : null,
        sessBtn,
        deliveryKey ? h("span", { class: "assistant-delivery-badge" }, t(deliveryKey)) : null,
        ref ? unitLink(ref) : null,
        statusBadge);
    }));

    const actionsSig = uiActions.map((a) => a.target_id).join("|");
    if (actionsSig !== lastActionsSig) {
      lastActionsSig = actionsSig;
      const chips = renderUiActionChips(uiActions, ctx, { onLocate: onLocateUi });
      actionsSlot.hidden = !chips;
      if (chips) actionsSlot.replaceChildren(chips);
      else actionsSlot.replaceChildren();
    }

    const proposalSigOf = (list) => list.map((p) => `${p.proposal_id}:${p.status}:${p.result_status}:${p.result_summary}`).join("|");
    const proposalsSig = proposalSigOf(actionProposals);
    if (proposalsSig !== lastProposalsSig) {
      lastProposalsSig = proposalsSig;
      const cards = renderActionProposalCards(actionProposals, ctx, {
        ...(proposalRequestFn ? { requestFn: proposalRequestFn } : {}),
        ...(refreshBootstrap ? { refreshBootstrap } : {}),
        onProposalChange: (updated) => {
          actionProposals = upsertActionProposal(actionProposals, updated);
          current.meta ||= {};
          current.meta.action_proposals = actionProposals;
          lastProposalsSig = proposalSigOf(actionProposals);
          onProposalUpdate?.(updated);
          onPaint();
        },
      });
      proposalsSlot.hidden = !cards;
      if (cards) proposalsSlot.replaceChildren(cards);
      else proposalsSlot.replaceChildren();
    }

    failure.hidden = !error;
    if (error) {
      failure.replaceChildren(icon("alert", "sm"), h("span", { class: "chat-error-text" }, error));
    } else {
      failure.replaceChildren();
    }

    // Bottom live status row (Session-style spark + shimmer + elapsed timer)
    liveRow.hidden = !streaming;
    if (streaming) {
      liveRow.dataset.phase = phase;
      liveLabelNode.textContent = buildAssistantLivePhaseText({
        phase,
        statusText,
        toolsList: toolList,
        hasContent: Boolean(text),
      });
      ensureLiveTimer();
    } else {
      stopLiveTimer();
    }

    copy.hidden = streaming || !text;
    onPaint();
  }
  function schedule() {
    if (queued) return;
    queued = true;
    if (typeof requestAnimationFrame === "function") requestAnimationFrame(paint);
    else paint();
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
        phase = event.state === "running" ? "tool" : "thinking";
        statusText = event.state === "running" ? toolLabel(event.name) : "";
      } else if (event.type === "steer_queued" || event.type === "steer_applied") {
        phase = "thinking";
        statusText = t("chat.steer_applied");
      } else if (event.type === "ui_action" && isValidUiAction(event.action)) {
        if (!uiActions.some((a) => a.target_id === event.action.target_id)) {
          uiActions = [...uiActions, event.action];
          current.meta ||= {};
          current.meta.ui_actions = uiActions;
        }
      } else if (event.type === "action_proposal" && isValidActionProposal(event.proposal)) {
        actionProposals = upsertActionProposal(actionProposals, event.proposal);
        current.meta ||= {};
        current.meta.action_proposals = actionProposals;
      }
      schedule();
    },
    finish(final = current) {
      current = final ? { ...final, meta: { ...(final.meta || {}) } } : current;
      streaming = false;
      stopLiveTimer();
      tools.clear();
      (final?.tools || []).forEach((tool, i) => tools.set(String(i), tool));
      if (Array.isArray(final?.meta?.ui_actions) && final.meta.ui_actions.length) {
        uiActions = final.meta.ui_actions.filter(isValidUiAction);
      }
      if (Array.isArray(final?.meta?.action_proposals) && final.meta.action_proposals.length) {
        let merged = actionProposals;
        for (const prop of final.meta.action_proposals) {
          merged = upsertActionProposal(merged, prop);
        }
        actionProposals = merged;
        current.meta.action_proposals = actionProposals;
      }
      paint();
    },
    fail(text) {
      streaming = false;
      stopLiveTimer();
      error = text;
      current.meta ||= {};
      current.meta.error = text;
      paint();
    },
    destroy() {
      streaming = false;
      stopLiveTimer();
    },
  };
}
