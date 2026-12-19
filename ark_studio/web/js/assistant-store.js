// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Shared client-side Assistant session store & unified message renderer (T-0415).
// Keeps the full Assistant page (views/chat.js) and the Assistant sidebar/bottom
// dock (session-dock.js) 100% synchronized in both content and visual style, and
// keeps in-flight runs alive across panel switches & page reloads via server-side
// detached runs (GET /api/chat/stream attach).

import { h, relativeTime } from "./dom.js";
import { t, serverErrorText } from "./i18n.js";
import { api } from "./api.js";
import { renderAssistantAttachments } from "./assistant-composer.js";
import { createAssistantResponse, assistantRichText } from "./assistant-response.js";
import {
  effectiveAvailableModels,
  loadSelectedModel,
  saveSelectedModel,
  normalizeModelName,
  modelSelectionStorageKey,
} from "./assistant-models-model.js";

const listeners = new Set();

const state = {
  messages: [],
  harness: null,
  assistantState: null,
  availableModels: [],
  selectedModel: "",
  defaultModel: "",
  baseUrl: "",
  user: "",
  loaded: false,
  loading: false,
  error: "",
  busy: false,
  stopping: false,
  activeStreamId: "",
  liveStartedAt: 0,
  liveEvents: [],
  livePending: null, // { role: "assistant", content: "", meta: {} }
  pendingFollowUp: null, // { content: string, rawAtts: Array }
};

let loadPromise = null;
let attachInFlight = "";
let lastCtx = null;

function notify(change) {
  for (const fn of [...listeners]) {
    try { fn(change, state); } catch { /* isolate view listener errors */ }
  }
}

function sameMessageId(a, b) {
  return a && b && a.id != null && b.id != null && String(a.id) === String(b.id);
}

function appendOrUpdateMessage(msg) {
  if (!msg) return false;
  if (msg.id != null) {
    const idx = state.messages.findIndex((m) => sameMessageId(m, msg));
    if (idx >= 0) {
      state.messages[idx] = { ...state.messages[idx], ...msg };
      return false;
    }
  }
  state.messages.push(msg);
  return true;
}

function recordLiveEvent(ev) {
  if (!ev || typeof ev !== "object") return;
  const type = ev.type;
  if ((type === "content" || type === "reasoning") && state.liveEvents.length) {
    const prev = state.liveEvents[state.liveEvents.length - 1];
    if (prev && prev.type === type) {
      prev.text = `${prev.text || ""}${ev.text || ""}`;
      return;
    }
  }
  state.liveEvents.push({ ...ev });
}

export async function prepareAttachmentPayloads(rawAtts) {
  if (!rawAtts?.length) return { payload: [], display: [] };
  const payload = [];
  const display = [];
  for (const att of rawAtts) {
    let rawUrl = att.raw_url || "";
    if (att.kind === "image" && !rawUrl && att.data_base64 && typeof api.uploadProjectMedia === "function") {
      try {
        const uploaded = await api.uploadProjectMedia({
          filename: att.name,
          mime_type: att.mime,
          data_base64: att.data_base64,
          caption: att.name,
        });
        rawUrl = uploaded?.media?.raw_url || uploaded?.raw_url || "";
      } catch { /* best-effort persistence; inline base64 still reaches the model */ }
    }
    payload.push({
      name: att.name,
      mime: att.mime,
      size: att.size,
      data_base64: att.data_base64,
      raw_url: rawUrl || undefined,
    });
    display.push({
      name: att.name,
      mime: att.mime,
      kind: att.kind,
      size: att.size,
      raw_url: rawUrl,
      preview_url: att.preview_url || rawUrl,
    });
  }
  return { payload, display };
}

function handleStreamEvent(event, { optimisticUser = null, attDisplay = [] } = {}) {
  if (!event || typeof event !== "object") return;
  if (event.type === "stream_start") {
    state.activeStreamId = event.stream_id || state.activeStreamId;
    notify({ type: "meta" });
    return;
  }
  if (event.type === "user" && event.message) {
    const saved = event.message;
    if (attDisplay.length) {
      saved.meta = { ...(saved.meta || {}), attachments: attDisplay };
    }
    if (optimisticUser) {
      const idx = state.messages.indexOf(optimisticUser);
      if (idx >= 0) state.messages[idx] = saved;
      else appendOrUpdateMessage(saved);
    } else {
      appendOrUpdateMessage(saved);
    }
    notify({ type: "sync" });
    return;
  }
  if (event.type === "steer_queued") {
    const steerMsg = event.user || { role: "user", content: event.message || "", at: new Date().toISOString(), meta: { steer: true } };
    steerMsg.meta = { ...(steerMsg.meta || {}), steer: true };
    const added = appendOrUpdateMessage(steerMsg);
    if (added) notify({ type: "append_message", message: steerMsg });
    return;
  }
  if (event.type === "status" && event.phase === "stopping") {
    state.stopping = true;
    recordLiveEvent(event);
    notify({ type: "live_event", event });
    notify({ type: "meta" });
    return;
  }
  if (event.type === "done") {
    const finalMsg = event.assistant || state.livePending || { role: "assistant", content: "", meta: {} };
    if (event.interrupted) {
      finalMsg.meta = { ...(finalMsg.meta || {}), interrupted: true };
    }
    if (event.user) {
      const savedUser = event.user;
      if (attDisplay.length) {
        savedUser.meta = { ...(savedUser.meta || {}), attachments: attDisplay };
      }
      if (optimisticUser) {
        const idx = state.messages.indexOf(optimisticUser);
        if (idx >= 0) state.messages[idx] = savedUser;
        else appendOrUpdateMessage(savedUser);
      } else {
        appendOrUpdateMessage(savedUser);
      }
    }
    appendOrUpdateMessage(finalMsg);
    state.harness = event.harness || state.harness;
    state.livePending = null;
    state.liveEvents = [];
    notify({ type: "done", message: finalMsg, interrupted: Boolean(event.interrupted) });
    if (event.refresh && lastCtx?.applyBootstrap) {
      api.bootstrap().then((boot) => lastCtx?.applyBootstrap?.(boot)).catch(() => {});
    }
    return;
  }
  if (event.type === "idle") {
    return;
  }
  if (event.type === "error") {
    const err = new Error(serverErrorText(event, event.message) || "Chat stream failed");
    err.isServerStreamError = true;
    if (event.assistant && typeof event.assistant === "object") {
      err.assistantMessage = event.assistant;
    }
    throw err;
  }
  recordLiveEvent(event);
  notify({ type: "live_event", event });
}

const REATTACH_BACKOFF_MS = [500, 1200, 2200];

function waitMs(ms) {
  return new Promise((resolve) => setTimeout(resolve, ms));
}

/**
 * Recovers from a transient network/proxy stream drop while a detached server
 * run is still executing (or just finished before reconnect).
 */
async function reattachDetachedStream(streamId, { optimisticUser = null, attDisplay = [] } = {}) {
  let lastErr = null;
  for (let attempt = 0; attempt < REATTACH_BACKOFF_MS.length; attempt += 1) {
    if (attempt > 0) await waitMs(REATTACH_BACKOFF_MS[attempt - 1]);
    else await waitMs(REATTACH_BACKOFF_MS[0]);
    let gotDone = false;
    let gotIdle = false;
    state.liveEvents = [];
    notify({ type: "live_reattach" });
    try {
      await api.chatAttachStream(streamId, (event) => {
        if (event?.type === "done") gotDone = true;
        if (event?.type === "idle") gotIdle = true;
        handleStreamEvent(event, { optimisticUser, attDisplay });
      });
      if (gotDone) return "done";
      if (gotIdle) return "idle";
      lastErr = new Error(t("chat.interrupted"));
    } catch (err) {
      if (err?.isServerStreamError) throw err;
      lastErr = err;
    }
  }
  throw lastErr || new Error(t("chat.interrupted"));
}

function finalizeRunEnd() {
  state.busy = false;
  state.stopping = false;
  state.activeStreamId = "";
  state.liveStartedAt = 0;
  state.livePending = null;
  state.liveEvents = [];
  notify({ type: "meta" });
  if (state.pendingFollowUp) {
    const next = state.pendingFollowUp;
    state.pendingFollowUp = null;
    sendAssistantMessage(lastCtx, next);
  }
}

export async function attachAssistantRun(ctx, streamId = "", { stopping = false, startedAt = "" } = {}) {
  if (ctx) lastCtx = ctx;
  const key = streamId || "__active__";
  if (state.busy && (attachInFlight === key || (streamId && state.activeStreamId === streamId))) {
    return;
  }
  const parsedStart = startedAt ? Date.parse(startedAt) : NaN;
  attachInFlight = key;
  state.busy = true;
  state.stopping = Boolean(stopping);
  state.activeStreamId = streamId || state.activeStreamId;
  state.liveStartedAt = Number.isFinite(parsedStart) && parsedStart > 0 ? parsedStart : Date.now();
  state.liveEvents = [];
  state.livePending = { role: "assistant", content: "", meta: {} };
  notify({ type: "live_start" });
  let gotDone = false;
  let gotIdle = false;
  let gotError = false;
  const recordAttachError = (err) => {
    gotError = true;
    const errMsg = err?.message || t("assistant.err.stream_interrupted");
    const failed = err?.assistantMessage
      ? {
        ...err.assistantMessage,
        meta: { ...(err.assistantMessage.meta || {}), error: errMsg },
      }
      : {
        role: "assistant",
        content: "",
        at: new Date().toISOString(),
        meta: { error: errMsg },
      };
    appendOrUpdateMessage(failed);
    if (state.livePending) {
      notify({ type: "live_error", error: errMsg, message: failed });
    }
  };
  try {
    await api.chatAttachStream(streamId, (event) => {
      if (event?.type === "done") gotDone = true;
      if (event?.type === "idle") gotIdle = true;
      handleStreamEvent(event);
    });
    if (!gotDone && !gotIdle && !state.stopping && state.activeStreamId) {
      const outcome = await reattachDetachedStream(state.activeStreamId);
      if (outcome === "done") gotDone = true;
    }
  } catch (err) {
    if (!err?.isServerStreamError && !state.stopping && state.activeStreamId) {
      try {
        const outcome = await reattachDetachedStream(state.activeStreamId);
        if (outcome === "done") gotDone = true;
      } catch (retryErr) {
        recordAttachError(retryErr);
      }
    } else {
      recordAttachError(err);
    }
  } finally {
    attachInFlight = "";
    finalizeRunEnd();
    if (!gotDone && !gotError) {
      // Refresh unified history in case the detached run completed right before attach.
      loadAssistantSession(ctx, { force: true }).catch(() => {});
    }
  }
}

export async function loadAssistantSession(ctx, { force = false } = {}) {
  if (ctx) lastCtx = ctx;
  if (loadPromise && !force) return loadPromise;
  if (state.loaded && !force) {
    notify({ type: "sync" });
    return state;
  }
  state.loading = true;
  state.error = "";
  const req = (async () => {
    try {
      const data = await api.chat(100);
      state.messages = Array.isArray(data.messages) ? data.messages : [];
      state.harness = data.harness || state.harness;
      state.assistantState = data.assistant || state.assistantState;
      syncModelSelectionFromState(ctx);
      state.loaded = true;
      state.error = "";
      notify({ type: "loaded", toBottom: true });
      if (data.active_run?.stream_id && !state.busy) {
        attachAssistantRun(ctx, data.active_run.stream_id, {
          stopping: Boolean(data.active_run.stopping),
          startedAt: data.active_run.started_at || "",
        });
      }
      return state;
    } catch (err) {
      state.error = err?.message || t("assistant.err.load_failed");
      notify({ type: "error", error: state.error });
      throw err;
    } finally {
      state.loading = false;
      loadPromise = null;
    }
  })();
  loadPromise = req;
  return req;
}

export async function sendAssistantMessage(ctx, { content = "", rawAtts = [] } = {}) {
  if (ctx) lastCtx = ctx;
  const text = String(content || "").trim();
  const atts = Array.isArray(rawAtts) ? rawAtts : [];
  if (!text && !atts.length) return false;
  if (state.busy) {
    return steerAssistantRun(ctx, { content: text, rawAtts: atts });
  }
  state.busy = true;
  state.stopping = false;
  state.activeStreamId = "";
  state.liveStartedAt = Date.now();
  state.liveEvents = [];
  state.livePending = { role: "assistant", content: "", meta: {} };
  notify({ type: "meta" });

  const { payload: attPayload, display: attDisplay } = await prepareAttachmentPayloads(atts);
  const displayText = text || (attDisplay.length ? t("chat.attachments_only_label", { names: attDisplay.map((a) => a.name).join(", ") }) : "");
  const optimisticUser = {
    role: "user",
    content: displayText,
    at: new Date().toISOString(),
    meta: attDisplay.length ? { attachments: attDisplay } : {},
  };
  state.messages.push(optimisticUser);
  notify({ type: "live_start", userMessage: optimisticUser });

  let gotDone = false;
  let shouldReloadHistory = false;
  try {
    const extra = { ...(ctx?.infoHubChatContext?.() || {}) };
    if (attPayload.length) extra.attachments = attPayload;
    if (!isAssistantUnconfigured(state) && state.selectedModel) {
      extra.model = state.selectedModel;
    }
    await api.chatStream(text, (event) => {
      if (event?.type === "done") gotDone = true;
      handleStreamEvent(event, { optimisticUser, attDisplay });
    }, extra);
  } catch (err) {
    let recovered = false;
    if (!gotDone && !err?.isServerStreamError && !state.stopping && state.activeStreamId) {
      try {
        const outcome = await reattachDetachedStream(state.activeStreamId, { optimisticUser, attDisplay });
        if (outcome === "done") {
          gotDone = true;
          recovered = true;
        } else if (outcome === "idle") {
          shouldReloadHistory = true;
          recovered = true;
        }
      } catch (retryErr) {
        err = retryErr;
      }
    }
    if (!recovered) {
      const errMsg = err?.message || t("assistant.err.stream_failed");
      const failed = err?.assistantMessage
        ? {
          ...err.assistantMessage,
          meta: { ...(err.assistantMessage.meta || {}), ...(state.stopping ? { interrupted: true } : { error: errMsg }) },
        }
        : {
          role: "assistant",
          content: "",
          at: new Date().toISOString(),
          meta: state.stopping ? { interrupted: true } : { error: errMsg },
        };
      appendOrUpdateMessage(failed);
      if (state.stopping) {
        notify({ type: "done", message: failed, interrupted: true });
      } else {
        notify({ type: "live_error", error: errMsg, message: failed });
      }
    }
  } finally {
    finalizeRunEnd();
    if (shouldReloadHistory) {
      loadAssistantSession(ctx, { force: true }).catch(() => {});
    }
  }
  return true;
}

export async function steerAssistantRun(ctx, { content = "", rawAtts = [] } = {}) {
  if (ctx) lastCtx = ctx;
  const text = String(content || "").trim();
  const atts = Array.isArray(rawAtts) ? rawAtts : [];
  if ((!text && !atts.length) || !state.busy || state.stopping) return false;
  const { payload: attPayload, display: attDisplay } = await prepareAttachmentPayloads(atts);
  const extra = attPayload.length ? { attachments: attPayload } : {};
  const res = await api.chatSteer(text, state.activeStreamId, extra);
  if (res?.steered) {
    const displayText = text || (attDisplay.length ? t("chat.attachments_only_label", { names: attDisplay.map((a) => a.name).join(", ") }) : "");
    const steerMsg = res.user || { role: "user", content: displayText, at: new Date().toISOString(), meta: { steer: true } };
    steerMsg.meta = {
      ...(steerMsg.meta || {}),
      steer: true,
      ...(attDisplay.length ? { attachments: attDisplay } : {}),
    };
    const added = appendOrUpdateMessage(steerMsg);
    if (added) notify({ type: "append_message", message: steerMsg });
    return true;
  }
  // Stream finished just before steer arrived: queue as follow-up turn.
  if (state.pendingFollowUp) {
    state.pendingFollowUp = {
      content: [state.pendingFollowUp.content, text].filter(Boolean).join("\n"),
      rawAtts: [...state.pendingFollowUp.rawAtts, ...atts],
    };
  } else {
    state.pendingFollowUp = { content: text, rawAtts: atts };
  }
  return true;
}

export async function stopAssistantRun() {
  if (!state.busy || state.stopping) return false;
  state.stopping = true;
  notify({ type: "meta" });
  try {
    await api.chatStop(state.activeStreamId);
    return true;
  } catch {
    return false;
  }
}

export async function clearAssistantSession(ctx) {
  if (ctx) lastCtx = ctx;
  const { confirmDialog, toast } = await import("./components.js");
  const ok = await confirmDialog(t("chat.clear_confirm"), {
    title: t("chat.clear_history"), danger: true, confirmLabel: t("chat.clear_history"),
  });
  if (!ok) return false;
  try {
    await api.clearChat();
    state.messages = [];
    state.loaded = true;
    notify({ type: "cleared" });
    (ctx?.toast || toast)(t("chat.cleared"), "ok");
    return true;
  } catch (err) {
    (ctx?.toast || toast)(err.message, "err");
    return false;
  }
}

export function subscribeAssistantStore(fn) {
  listeners.add(fn);
  return () => { listeners.delete(fn); };
}

export function getAssistantState() {
  return state;
}

/** True when no model API key / DSH command is configured yet (new install or personal config required). */
export function isAssistantUnconfigured(st = state) {
  if (!st || !st.loaded) return false;
  return Boolean(st.assistantState?.personal_config_required || st.harness?.mode === "local");
}

function syncModelSelectionFromState(ctx = lastCtx) {
  const user = String(ctx?.S?.session?.user || state.user || "").trim() || "local";
  const baseUrl = String(state.harness?.base_url || state.assistantState?.base_url || "").trim();
  const defaultModel = normalizeModelName(state.harness?.model || state.assistantState?.model || "");
  const available = effectiveAvailableModels({ harness: state.harness, assistantState: state.assistantState });
  state.user = user;
  state.baseUrl = baseUrl;
  state.defaultModel = defaultModel;
  state.availableModels = available;
  state.selectedModel = loadSelectedModel({
    user,
    baseUrl,
    availableModels: available,
    defaultModel,
  });
}

/** Update per-turn composer model selection (localStorage keyed by user + base_url; D-0580). */
export function setSelectedModel(model, ctx = null) {
  if (ctx) lastCtx = ctx;
  const clean = normalizeModelName(model);
  if (!clean) return false;
  const user = String(ctx?.S?.session?.user || lastCtx?.S?.session?.user || state.user || "").trim() || "local";
  const baseUrl = String(state.baseUrl || state.harness?.base_url || state.assistantState?.base_url || "").trim();
  state.user = user;
  state.baseUrl = baseUrl;
  state.selectedModel = clean;
  if (state.availableModels.length && !state.availableModels.includes(clean)) {
    state.availableModels = [clean, ...state.availableModels];
  }
  saveSelectedModel({ user, baseUrl, model: clean });
  notify({ type: "meta" });
  return true;
}

export function assistantAvailableModels(st = state) {
  if (Array.isArray(st?.availableModels) && st.availableModels.length) return st.availableModels.slice();
  return effectiveAvailableModels({ harness: st?.harness, assistantState: st?.assistantState });
}

export function assistantSelectedModel(st = state) {
  if (isAssistantUnconfigured(st)) return "";
  return normalizeModelName(st?.selectedModel || st?.harness?.model || st?.assistantState?.model || "");
}

export function assistantDefaultModel(st = state) {
  return normalizeModelName(st?.defaultModel || st?.harness?.model || st?.assistantState?.model || "");
}

/** Short display label for the composer model pill. */
export function assistantModelLabel(st = state) {
  if (isAssistantUnconfigured(st)) return t("chat.configure_api_short");
  const model = String(st?.selectedModel || st?.harness?.model || st?.assistantState?.model || "").trim();
  if (model) return model;
  if (st?.harness?.mode === "dsh") return "DSH";
  return t("chat.api_generic_short");
}

if (typeof window !== "undefined") {
  window.addEventListener("ark:assistant-config-saved", () => {
    if (lastCtx && !state.busy) loadAssistantSession(lastCtx, { force: true }).catch(() => {});
  });
  window.addEventListener("storage", (ev) => {
    if (!ev?.key || !state.loaded) return;
    const expected = modelSelectionStorageKey(state.user || "local", state.baseUrl || "");
    if (ev.key === expected) {
      syncModelSelectionFromState(lastCtx);
      notify({ type: "meta" });
    }
  });
}

/**
 * Shared message renderer for BOTH full Assistant page and Assistant sidebar dock
 * so content, attachments, steer badges, rich text, and visual styling match 1:1.
 */
export function updateAssistantProposal(updated) {
  if (!updated || typeof updated !== "object") return false;
  const pid = String(updated.proposal_id || updated.id || "").trim();
  if (!pid) return false;
  let changed = false;
  for (const msg of state.messages) {
    const list = msg?.meta?.action_proposals;
    if (!Array.isArray(list)) continue;
    const idx = list.findIndex((p) => p && String(p.proposal_id || p.id || "") === pid);
    if (idx >= 0) {
      const next = [...list];
      next[idx] = { ...list[idx], ...updated };
      msg.meta = { ...msg.meta, action_proposals: next };
      changed = true;
    }
  }
  for (let i = 0; i < state.liveEvents.length; i += 1) {
    const ev = state.liveEvents[i];
    if (ev?.type === "action_proposal" && String(ev.proposal?.proposal_id || ev.proposal?.id || "") === pid) {
      state.liveEvents[i] = { ...ev, proposal: { ...ev.proposal, ...updated } };
      changed = true;
    }
  }
  return changed;
}

export function renderAssistantMessage(message, { ctx, onLocateUi = null, compact = false } = {}) {
  if (message.role === "tool") {
    return h("div", { class: "assistant-msg tool" }, message.text || message.name || t("session.dock.tool"));
  }
  const assistant = message.role === "assistant";
  if (assistant) {
    return h("div", { class: `chat-msg assistant${compact ? " is-compact" : ""}` },
      h("div", { class: "chat-prose" }, createAssistantResponse(message, {
        ctx,
        onLocateUi,
        onProposalUpdate: updateAssistantProposal,
      }).el),
      h("div", { class: "chat-meta" },
        h("b", null, message.meta?.harness || t("chat.assistant")),
        message.at ? h("time", null, relativeTime(message.at)) : null));
  }
  const content = message.content || message.text || "";
  return h("div", { class: `chat-msg user${message.meta?.steer ? " is-steer" : ""}${compact ? " is-compact" : ""}` },
    h("div", { class: "chat-bubble" },
      message.meta?.steer ? h("span", { class: "chat-steer-badge" }, t("chat.steer_badge")) : null,
      renderAssistantAttachments(message.meta?.attachments),
      content ? h("div", { class: "chat-user-text" }, assistantRichText(content)) : null),
    message.at ? h("div", { class: "chat-meta" }, h("time", null, relativeTime(message.at))) : null);
}
