import { h, clear } from "./dom.js";
import { t, serverErrorText } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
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
import { locateUiTarget } from "./ui-locator.js";
import { shellActive, viewHost, showView } from "./workbench.js";

let dock = null;
let messages = [];
let visibleCount = ASSISTANT_INITIAL_VISIBLE;
let repaint = null;     // paints the mounted dock's thread
let scrollToBottom = null;
let resizeObserver = null;

// "Clear history" (Assistant view menu): clears this user's chat history in
// this project on the server (DELETE /api/chat) after a confirmation.
export async function clearAssistantHistory(ctx) {
  const { confirmDialog, toast } = await import("./components.js");
  const ok = await confirmDialog(t("chat.clear_confirm"), {
    title: t("chat.clear_history"), danger: true, confirmLabel: t("chat.clear_history"),
  });
  if (!ok) return false;
  try {
    await api.clearChat();
    messages = [];
    visibleCount = ASSISTANT_INITIAL_VISIBLE;
    loaded = true;
    repaint?.();
    toast(t("chat.cleared"), "ok");
    return true;
  } catch (err) {
    toast(err.message, "err");
    return false;
  }
}
let busy = false;
let loaded = false;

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
      if (want) scrollSessionDockToBottom();
    } else unmount();
    return;
  }
  if (want) {
    mount(ctx);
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
  if (!dock?.isConnected || busy) return;
  const draft = dock.querySelector("textarea")?.value || "";
  unmount({ keepWindow: true });
  mount(ctx);
  const input = dock?.querySelector("textarea");
  if (input && draft) input.value = draft;
}

function unmount({ keepWindow = false } = {}) {
  resizeObserver?.disconnect();
  resizeObserver = null;
  scrollToBottom = null;
  repaint = null;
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
    placeholder: t("chat.placeholder"), onSubmit: () => submit(),
  });
  const composer = composerUI.input;
  const head = h("div", { class: "assistant-head" },
    h("span", { style: { color: "var(--accent-2)" } }, icon("sparkles", "sm")),
    h("div", null, h("div", { class: "assistant-title" }, t("nav.assistant")),
      h("div", { class: "assistant-sub" }, t("session.dock.subtitle")),
      h("div", { class: "assistant-sub assistant-scope", title: t("chat.scope_hint") }, icon("layers", "sm"), t("chat.scope"))),
    h("div", { class: "spacer" }),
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
  const setBusy = (value) => { busy = value; composerUI.setBusy(value); };
  let loadingOlder = false;
  scrollToBottom = () => { if (thread.isConnected) follow.toBottom(); };

  let lastClientHeight = thread.clientHeight || 0;
  if (typeof ResizeObserver === "function") {
    resizeObserver = new ResizeObserver(() => {
      const nextHeight = thread.clientHeight || 0;
      if (lastClientHeight === 0 && nextHeight > 0 && messages.length) {
        follow.toBottom();
      }
      lastClientHeight = nextHeight;
    });
    resizeObserver.observe(thread);
  }

  function renderMessage(message) {
    if (message.role === "tool") {
      return h("div", { class: "assistant-msg tool" }, message.text || message.name || t("session.dock.tool"));
    }
    const el = h("div", { class: `assistant-msg ${message.role || "assistant"}` });
    const content = message.content || message.text || "";
    if (message.role === "assistant") el.appendChild(createAssistantResponse(message, { ctx, onLocateUi }).el);
    else el.textContent = content;
    return el;
  }

  function historyMoreEl(hiddenCount) {
    return h("button", {
      class: "assistant-history-more",
      type: "button",
      onclick: () => loadOlder(),
    }, icon("arrowUp", "sm"), h("span", { class: "assistant-history-more-label" }, t("chat.history_more", { n: hiddenCount })));
  }

  function loadOlder() {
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

  repaint = () => { if (thread.isConnected) paint(); };
  function paint({ toBottom = false } = {}) {
    clear(thread);
    if (!messages.length) {
      thread.appendChild(h("div", { class: "assistant-empty" }, t("session.dock.empty")));
      return;
    }
    const { visible, hiddenCount } = sliceVisibleHistory(messages, visibleCount);
    if (hiddenCount > 0) thread.appendChild(historyMoreEl(hiddenCount));
    for (const message of visible) thread.appendChild(renderMessage(message));
    if (toBottom) follow.toBottom();
    else follow();
  }
  async function load() {
    if (loaded) { paint({ toBottom: true }); return; }
    loaded = true;
    try { messages = (await api.chat(100)).messages || []; }
    catch (err) { messages = [{ role: "assistant", content: err.message }]; }
    visibleCount = ASSISTANT_INITIAL_VISIBLE;
    paint({ toBottom: true });
  }
  async function submit() {
    const text = composer.value.trim();
    if (!text || busy) return;
    composer.value = "";
    composerUI.resize();
    const live = { role: "assistant", content: "", meta: { reasoning: "" } };
    const user = { role: "user", content: text };
    messages.push(user);
    visibleCount += 1;
    thread.querySelector(".assistant-empty")?.remove();
    thread.appendChild(renderMessage(user));
    const response = createAssistantResponse(live, { live: true, onPaint: follow, ctx, onLocateUi });
    thread.appendChild(h("div", { class: "assistant-msg assistant" }, response.el));
    follow(true);
    setBusy(true);
    try {
      await api.chatStream(text, (event) => {
        if (event.type === "done") {
          Object.assign(user, event.user || {});
          Object.assign(live, event.assistant || {});
          response.finish(live);
          if (event.refresh) api.bootstrap().then((boot) => ctx.applyBootstrap(boot)).catch(() => {});
        } else if (event.type === "error") {
          throw new Error(serverErrorText(event, event.message) || t("session.dock.stream_failed"));
        } else response.push(event);
      }, ctx.infoHubChatContext?.());
    } catch (err) {
      response.fail(err.message);
    } finally {
      messages.push(live);
      visibleCount += 1;
      setBusy(false);
    }
  }
  resizer.addEventListener("pointerdown", (e) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = Number(S.sessionHeight) || 260;
    const move = (ev) => {
      const height = Math.max(140, Math.min(620, startH + startY - ev.clientY));
      S.sessionHeight = Math.round(height);
      document.documentElement.style.setProperty("--session-h", `${S.sessionHeight}px`);
    };
    const up = () => {
      localStorage.setItem("ark.sessionHeight", String(S.sessionHeight));
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  });
  load();
}
