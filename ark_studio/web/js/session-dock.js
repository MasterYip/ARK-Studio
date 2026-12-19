// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { S } from "./state.js";
import { clampInspectorWidth } from "./inspector-width.js";
import { createAssistantComposer } from "./assistant-composer.js";
import { createAssistantResponse, followAssistantThread } from "./assistant-response.js";
import {
  ASSISTANT_INITIAL_VISIBLE,
  sliceVisibleHistory,
  expandVisibleHistory,
  compensateScrollTop,
} from "./assistant-history-model.js";
import {
  getAssistantState,
  subscribeAssistantStore,
  loadAssistantSession,
  sendAssistantMessage,
  steerAssistantRun,
  stopAssistantRun,
  clearAssistantSession,
  renderAssistantMessage,
  updateAssistantProposal,
  isAssistantUnconfigured,
  assistantModelLabel,
  assistantAvailableModels,
  assistantSelectedModel,
  assistantDefaultModel,
  setSelectedModel,
} from "./assistant-store.js";
import { locateUiTarget } from "./ui-locator.js";
import { shellActive, viewHost, showView } from "./workbench.js";

let dock = null;
let visibleCount = ASSISTANT_INITIAL_VISIBLE;
let scrollToBottom = null;
let resizeObserver = null;
let storeUnsub = null;

// "Clear history" (Assistant view menu): clears this user's unified Assistant
// session (DELETE /api/chat) after confirmation and syncs all Assistant views.
export async function clearAssistantHistory(ctx) {
  return clearAssistantSession(ctx);
}

export function applyLayoutPrefs() {
  const root = document.documentElement;
  root.style.setProperty("--rail-w", `${Math.max(220, Math.min(460, Number(S?.railWidth) || 288))}px`);
  root.style.setProperty("--inspector-w", `${clampInspectorWidth(S?.inspectorWidth)}px`);
  root.style.setProperty("--session-h", `${Math.max(140, Math.min(620, Number(S?.sessionHeight) || 260))}px`);
}

export function scrollSessionDockToBottom() {
  scrollToBottom?.();
}

// With the workbench shell the dock is the "Assistant" view: showing or
// hiding it opens/closes the container that holds it (see workbench.js).
export function toggleSessionDock(ctx, force = null) {
  const S = ctx.S;
  if (shellActive()) {
    const want = force == null ? !S.sessionDock : Boolean(force);
    showView("assistant", want);
    if (want) scrollSessionDockToBottom();
    if (want && !getAssistantState().busy) loadAssistantSession(ctx, { force: true }).catch(() => {});
    return want;
  }
  S.sessionDock = force == null ? !S.sessionDock : Boolean(force);
  localStorage.setItem("ark.sessionDock", S.sessionDock ? "1" : "0");
  document.body.classList.toggle("assistant-dock-open", S.sessionDock);
  if (S.sessionDock) {
    mount(ctx);
    scrollSessionDockToBottom();
  } else unmount();
  return S.sessionDock;
}

// Place the dock where the current layout wants it: inside the Assistant
// view (kept alive while its container is hidden) or fixed at the bottom of
// the classic layout.
export function mountSessionDock(ctx, { force = false } = {}) {
  const shell = shellActive();
  const want = Boolean(force || ctx.S.sessionDock);
  document.body.classList.toggle("assistant-dock-open", !shell && want);
  const host = shell ? viewHost("assistant") : document.body;
  if (dock?.isConnected && dock.parentElement !== host) {
    if (shell || want) {
      host.appendChild(dock);
      if (want) {
        if (!getAssistantState().busy) loadAssistantSession(ctx, { force: true }).catch(() => {});
        scrollSessionDockToBottom();
      }
    } else unmount();
    return;
  }
  if (want) {
    mount(ctx);
    if (!getAssistantState().busy) loadAssistantSession(ctx, { force: true }).catch(() => {});
    scrollSessionDockToBottom();
  } else if (!shell) unmount();
}

export function focusSessionDock() {
  scrollSessionDockToBottom();
  if (typeof requestAnimationFrame === "function") {
    requestAnimationFrame(() => {
      scrollSessionDockToBottom();
      dock?.querySelector("textarea")?.focus();
    });
  } else {
    dock?.querySelector("textarea")?.focus();
  }
}

// Rebuild the open dock after a language switch; keeps the thread and the draft.
export function relocalizeSessionDock(ctx) {
  if (!dock?.isConnected || getAssistantState().busy) return;
  const draft = dock.querySelector("textarea")?.value || "";
  unmount({ keepWindow: true });
  mount(ctx);
  const input = dock?.querySelector("textarea");
  if (input && draft) input.value = draft;
}

function unmount({ keepWindow = false } = {}) {
  storeUnsub?.();
  storeUnsub = null;
  resizeObserver?.disconnect();
  resizeObserver = null;
  scrollToBottom = null;
  dock?.remove();
  dock = null;
  if (!keepWindow) visibleCount = ASSISTANT_INITIAL_VISIBLE;
}

function mount(ctx) {
  if (dock?.isConnected) return;
  const S = ctx.S;
  const thread = h("div", { class: "assistant-thread" });
  const follow = followAssistantThread(thread);
  const composerUI = createAssistantComposer({
    placeholder: t("chat.placeholder"),
    onSubmit: () => submit(),
    onStop: () => stopStream(),
    onSteer: () => steer(),
    onModelSelect: (m) => setSelectedModel(m, ctx),
    onModelClick: () => openAssistantSettings(),
    onError: (msg) => ctx.toast?.(msg, "err"),
  });
  const composer = composerUI.input;
  const openAssistantSettings = () => {
    if (typeof ctx.openSettingsAt === "function") ctx.openSettingsAt("assistant");
    else ctx.navigate("settings");
  };
  const head = h("div", { class: "assistant-head" },
    h("span", { style: { color: "var(--accent-2)" } }, icon("sparkles", "sm")),
    h("div", null, h("div", { class: "assistant-title" }, t("nav.assistant")),
      h("div", { class: "assistant-sub" }, t("session.dock.subtitle")),
      h("div", { class: "assistant-sub assistant-scope", title: t("chat.scope_hint") }, icon("layers", "sm"), t("chat.scope"))),
    h("div", { class: "spacer" }),
    h("button", { class: "icon-btn", title: t("chat.settings"), onclick: openAssistantSettings }, icon("settings", "sm")),
    h("button", { class: "btn sm ghost", onclick: () => { toggleSessionDock(ctx, false); ctx.navigate("chat"); } }, t("session.dock.full_chat")),
    h("button", { class: "icon-btn", title: t("action.close"), onclick: () => toggleSessionDock(ctx, false) }, icon("x")));
  const resizer = h("div", { class: "assistant-resizer" });
  dock = h("aside", { class: "assistant-dock", "aria-label": t("nav.assistant") },
    resizer, head, thread,
    h("div", { class: "assistant-composer" }, composerUI.el));
  ((shellActive() && viewHost("assistant")) || document.body).appendChild(dock);

  const onLocateUi = (action) => locateUiTarget(ctx, action, {
    onBeforeNavigate: () => {
      if (typeof window !== "undefined" && typeof window.matchMedia === "function"
          && window.matchMedia("(max-width: 760px)").matches) {
        toggleSessionDock(ctx, false);
      }
    },
  });

  let live = null; // { el, response }
  let loadingOlder = false;
  scrollToBottom = () => { if (thread.isConnected) follow.toBottom(); };

  let lastClientHeight = thread.clientHeight || 0;
  if (typeof ResizeObserver === "function") {
    resizeObserver = new ResizeObserver(() => {
      const nextHeight = thread.clientHeight || 0;
      if (lastClientHeight === 0 && nextHeight > 0 && getAssistantState().messages.length) {
        follow.toBottom();
      }
      lastClientHeight = nextHeight;
    });
    resizeObserver.observe(thread);
  }

  function renderMessage(message) {
    return renderAssistantMessage(message, { ctx, onLocateUi, compact: true });
  }

  function historyMoreEl(hiddenCount) {
    return h("button", {
      class: "assistant-history-more",
      type: "button",
      onclick: () => loadOlder(),
    }, icon("arrowUp", "sm"), h("span", { class: "assistant-history-more-label" }, t("chat.history_more", { n: hiddenCount })));
  }

  function loadOlder() {
    const messages = getAssistantState().messages;
    if (loadingOlder || !messages.length) return false;
    const before = sliceVisibleHistory(messages, visibleCount);
    if (before.hiddenCount <= 0) return false;
    const { nextVisible, added } = expandVisibleHistory(messages.length, visibleCount);
    if (added <= 0) return false;
    loadingOlder = true;
    try {
      const prevScrollTop = thread.scrollTop;
      const prevScrollHeight = thread.scrollHeight;
      visibleCount = nextVisible;
      const after = sliceVisibleHistory(messages, visibleCount);
      const newlyRevealed = messages.slice(after.startIndex, before.startIndex);
      const existingBanner = thread.querySelector(".assistant-history-more");
      const frag = document.createDocumentFragment();
      for (const msg of newlyRevealed) frag.appendChild(renderMessage(msg));
      if (after.hiddenCount > 0) {
        if (existingBanner) {
          const label = existingBanner.querySelector(".assistant-history-more-label");
          if (label) label.textContent = t("chat.history_more", { n: after.hiddenCount });
          else existingBanner.textContent = t("chat.history_more", { n: after.hiddenCount });
          thread.insertBefore(frag, existingBanner.nextSibling);
        } else {
          thread.insertBefore(frag, thread.firstChild);
          thread.insertBefore(historyMoreEl(after.hiddenCount), thread.firstChild);
        }
      } else {
        existingBanner?.remove();
        thread.insertBefore(frag, thread.firstChild);
      }
      const nextScrollTop = compensateScrollTop({
        prevScrollTop,
        prevScrollHeight,
        nextScrollHeight: thread.scrollHeight,
      });
      follow.setScrollTop(nextScrollTop);
      return true;
    } finally {
      loadingOlder = false;
    }
  }

  thread.addEventListener("scroll", () => {
    if (loadingOlder || follow.isProgrammaticScroll()) return;
    if (thread.clientHeight <= 0 || thread.scrollHeight <= thread.clientHeight) return;
    if (thread.scrollTop > 48) return;
    loadOlder();
  });

  function mountLiveBubble(replayEvents = []) {
    const st = getAssistantState();
    const pending = { role: "assistant", content: "", meta: {} };
    const response = createAssistantResponse(pending, {
      live: true,
      startedAt: st.liveStartedAt || Date.now(),
      onPaint: follow,
      ctx,
      onLocateUi,
      onProposalUpdate: updateAssistantProposal,
    });
    const el = h("div", { class: "chat-msg assistant is-compact streaming" },
      h("div", { class: "chat-prose" }, response.el),
      h("div", { class: "chat-meta" },
        h("b", null, st.harness?.label || t("chat.assistant")),
        h("span", { class: "chat-stream-badge" }, t("chat.streaming"))));
    thread.querySelector(".assistant-empty")?.remove();
    thread.appendChild(el);
    live = { el, response };
    for (const ev of replayEvents) {
      response.push(ev);
    }
    follow(true);
    return live;
  }

  function renderDockSetupBanner() {
    const st = getAssistantState();
    if (!isAssistantUnconfigured(st)) return null;
    return h("div", { class: "assistant-setup-banner" },
      h("div", { class: "assistant-setup-banner-text" },
        h("b", null, t("chat.setup_banner_title")),
        h("span", null, t("chat.setup_banner_short"))),
      h("button", {
        class: "btn primary sm", type: "button",
        onclick: openAssistantSettings,
      }, icon("key", "sm"), t("chat.configure_api_cta")));
  }

  function paint({ toBottom = false } = {}) {
    const st = getAssistantState();
    const messages = st.messages;
    live?.response?.destroy?.();
    clear(thread);
    live = null;
    const setupBanner = renderDockSetupBanner();
    if (setupBanner) thread.appendChild(setupBanner);
    if (!messages.length && !st.busy) {
      thread.appendChild(h("div", { class: "assistant-empty" }, st.error || t("session.dock.empty")));
      return;
    }
    const { visible, hiddenCount } = sliceVisibleHistory(messages, visibleCount);
    if (hiddenCount > 0) thread.appendChild(historyMoreEl(hiddenCount));
    for (const message of visible) thread.appendChild(renderMessage(message));
    if (st.busy) {
      mountLiveBubble(st.liveEvents);
    }
    if (toBottom) follow.toBottom();
    else follow();
  }

  function syncComposerState() {
    const st = getAssistantState();
    composerUI.setBusy(st.busy);
    composerUI.setStopping(st.stopping);
    composerUI.setModel(assistantModelLabel(st), {
      unconfigured: isAssistantUnconfigured(st),
      models: assistantAvailableModels(st),
      selectedModel: assistantSelectedModel(st),
      defaultModel: assistantDefaultModel(st),
    });
  }

  async function stopStream() {
    await stopAssistantRun();
  }

  async function steer() {
    const text = composer.value.trim();
    const rawAtts = composerUI.takeAttachments();
    const st = getAssistantState();
    if ((!text && !rawAtts.length) || !st.busy || st.stopping) return;
    composer.value = "";
    composerUI.resize();
    try {
      await steerAssistantRun(ctx, { content: text, rawAtts });
    } catch (err) {
      ctx.toast?.(err.message, "err");
      if (!composer.value && text) composer.value = text;
      if (rawAtts.length) composerUI.setAttachments(rawAtts);
      composerUI.resize();
    }
  }

  async function submit() {
    const text = composer.value.trim();
    const rawAtts = composerUI.takeAttachments();
    if (!text && !rawAtts.length) return;
    if (getAssistantState().busy) {
      composer.value = "";
      composerUI.resize();
      try {
        await steerAssistantRun(ctx, { content: text, rawAtts });
      } catch (err) {
        ctx.toast?.(err.message, "err");
        if (!composer.value && text) composer.value = text;
        if (rawAtts.length) composerUI.setAttachments(rawAtts);
        composerUI.resize();
      }
      return;
    }
    composer.value = "";
    composerUI.resize();
    await sendAssistantMessage(ctx, { content: text, rawAtts });
  }

  storeUnsub?.();
  storeUnsub = subscribeAssistantStore((change, st) => {
    if (!dock?.isConnected) return;
    syncComposerState();
    if (change.type === "loaded") {
      visibleCount = ASSISTANT_INITIAL_VISIBLE;
      paint({ toBottom: true });
    } else if (change.type === "cleared") {
      visibleCount = ASSISTANT_INITIAL_VISIBLE;
      paint();
    } else if (change.type === "error") {
      paint();
    } else if (change.type === "sync") {
      if (!st.busy) paint();
    } else if (change.type === "live_start") {
      if (change.userMessage) {
        thread.querySelector(".assistant-empty")?.remove();
        thread.appendChild(renderMessage(change.userMessage));
        visibleCount += 1;
      }
      if (!live) mountLiveBubble(st.liveEvents);
    } else if (change.type === "append_message" && change.message) {
      thread.querySelector(".assistant-empty")?.remove();
      visibleCount += 1;
      if (live?.el && live.el.parentNode === thread) {
        thread.insertBefore(renderMessage(change.message), live.el);
      } else {
        thread.appendChild(renderMessage(change.message));
      }
      follow(true);
    } else if (change.type === "live_reattach") {
      if (live) {
        live.response?.destroy?.();
        live.el.remove();
        live = null;
      }
      mountLiveBubble(st.liveEvents);
    } else if (change.type === "live_event") {
      if (!live) mountLiveBubble(st.liveEvents);
      else live.response.push(change.event);
    } else if (change.type === "done") {
      if (live) {
        live.response.finish(change.message);
        live.el.classList.remove("streaming");
        live.el.querySelector(".chat-stream-badge")?.remove();
        const metaB = live.el.querySelector(".chat-meta b");
        if (metaB && change.message?.meta?.harness) metaB.textContent = change.message.meta.harness;
        live = null;
        visibleCount += 1;
      } else {
        paint({ toBottom: false });
      }
    } else if (change.type === "live_error") {
      if (live) {
        live.response.fail(change.error);
        live.el.classList.remove("streaming");
        live.el.querySelector(".chat-stream-badge")?.remove();
        live = null;
      } else {
        paint();
      }
    }
  });

  // Vertical resize by dragging the top border (classic bottom dock).
  resizer.addEventListener("pointerdown", (event) => {
    if (shellActive()) return;
    event.preventDefault();
    const startY = event.clientY;
    const startH = dock.getBoundingClientRect().height;
    const move = (e) => {
      const next = Math.max(150, Math.min(window.innerHeight * 0.65, startH + (startY - e.clientY)));
      S.sessionHeight = Math.round(next);
      applyLayoutPrefs();
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      localStorage.setItem("ark.sessionHeight", String(S.sessionHeight));
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  });

  syncComposerState();
  paint({ toBottom: true });
  loadAssistantSession(ctx, { force: !getAssistantState().busy }).catch(() => {});
}
