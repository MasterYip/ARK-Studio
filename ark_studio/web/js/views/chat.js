import { h, clear, relativeTime } from "../dom.js";
import { t, serverErrorText } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { getShortcut, formatShortcut } from "../shortcuts.js";
import { createAssistantComposer } from "../assistant-composer.js";
import { assistantRichText, createAssistantResponse, followAssistantThread } from "../assistant-response.js";
import {
  ASSISTANT_INITIAL_VISIBLE,
  sliceVisibleHistory,
  expandVisibleHistory,
  compensateScrollTop,
} from "../assistant-history-model.js";

// The harness label and note come from arkstudio/chat.py in English; show the
// known ones in the UI language and anything else as sent.
/* i18n-ignore-start */
const HARNESS_TEXT_KEYS = {
  "Local ARK harness": "chat.local_harness",
  "Writes through the project API; runs with the .ark folder as cwd.": "chat.harness_note.dsh",
  "ARK_DSH_COMMAND is configured but not on PATH; using the local harness.": "chat.harness_note.dsh_missing",
  "OpenAI-compatible API from Settings → Assistant API; server-side tool calling with reasoning.": "chat.harness_note.deepseek",
  "No DEEPSEEK_API_KEY / DSH command is configured, so this is the deterministic local tool parser, not a model.": "chat.harness_note.local",
};
/* i18n-ignore-end */

/** Representative Assistant prompt categories covering all real tool capabilities. */
export const CHAT_PROMPT_GROUPS = [
  {
    id: "guide",
    icon: "info",
    labelKey: "chat.prompt_group.guide",
    items: ["chat.prompt.guide_mode", "chat.prompt.guide_mobile"],
  },
  {
    id: "progress",
    icon: "target",
    labelKey: "chat.prompt_group.progress",
    items: ["chat.prompt.progress_next", "chat.prompt.progress_pending"],
  },
  {
    id: "sessions",
    icon: "cpu",
    labelKey: "chat.prompt_group.sessions",
    items: ["chat.prompt.sessions_health", "chat.prompt.sessions_handoff"],
  },
  {
    id: "locate",
    icon: "settings",
    labelKey: "chat.prompt_group.locate",
    items: ["chat.prompt.locate_tokens", "chat.prompt.locate_prefs"],
  },
  {
    id: "graph",
    icon: "search",
    labelKey: "chat.prompt_group.graph",
    items: ["chat.prompt.graph_search", "chat.prompt.graph_dispatch"],
  },
];

/** Top featured prompts shown in the empty-state welcome grid. */
export const CHAT_FEATURED_PROMPTS = [
  "chat.prompt.guide_mode",
  "chat.prompt.progress_next",
  "chat.prompt.sessions_health",
  "chat.prompt.locate_tokens",
];

const CHAT_TOOLS_LIST = [
  { icon: "info", key: "chat.tool.docs_ui" },
  { icon: "cpu", key: "chat.tool.agent_patrol" },
  { icon: "layers", key: "chat.tool.other_projects" },
  { icon: "search", key: "chat.tool.search" },
  { icon: "plus", key: "chat.tool.create" },
  { icon: "link", key: "chat.tool.link" },
  { icon: "edit", key: "chat.tool.update" },
  { icon: "send", key: "chat.tool.dispatch" },
];

function localizeHarness(status) {
  const known = (text) => (HARNESS_TEXT_KEYS[text] ? t(HARNESS_TEXT_KEYS[text]) : text);
  return { ...status, label: known(status.label), note: known(status.note) };
}

export function renderChat(host, ctx) {
  clear(host);
  host.classList.add("chat-page");
  let messages = [];
  let visibleCount = ASSISTANT_INITIAL_VISIBLE;
  let loadingOlder = false;
  let harness = null;
  let assistantState = null;
  let busy = false;
  const phone = typeof window.matchMedia === "function"
    && window.matchMedia("(max-width: 760px)").matches;

  const page = h("div", {
    class: `page chat-shell ${phone ? "mobile-chat-page" : ""}`.trim(),
    "data-ui-target": "view.chat",
  });

  const headStatus = h("span", { class: "chat-head-status" });
  const mainHead = h("header", { class: "chat-main-head" },
    h("div", { class: "chat-main-title-wrap" },
      h("span", { class: "chat-head-badge" }, icon("sparkles", "sm")),
      h("div", { class: "chat-main-title-col" },
        h("div", { class: "chat-main-title-row" },
          h("h1", { class: "chat-main-title" }, t("chat.title")),
          headStatus),
        h("div", { class: "chat-main-sub", title: t("chat.scope_hint") },
          icon("layers", "sm"), h("span", null, t("chat.scope"))))),
    h("div", { class: "chat-main-actions" },
      h("button", { class: "btn sm ghost", type: "button", onclick: () => navigateSettings(ctx) },
        icon("settings", "sm"), t("chat.settings")),
      h("button", { class: "btn sm ghost", type: "button", onclick: clearThread },
        icon("trash", "sm"), t("chat.clear_history"))));

  const column = h("div", { class: "chat-column" });
  const thread = h("div", { class: "chat-thread", role: "log", "aria-live": "polite" }, column);
  const follow = followAssistantThread(thread);
  const composerUI = createAssistantComposer({
    placeholder: t("chat.placeholder"), onSubmit: () => send(),
  });
  const composer = composerUI.input;
  const composerBar = h("div", { class: "chat-composer" },
    h("div", { class: "chat-composer-dock" }, composerUI.el));

  const side = h("aside", { class: "chat-side" });
  const sideSuggest = h("div", { class: "panel chat-side-card chat-side-suggest" });
  const sideHarness = h("div", { class: "panel chat-side-card" });
  const sideTools = h("div", { class: "panel chat-side-card" });
  const sideMobileHead = h("div", { class: "chat-side-mobile-head" },
    h("b", null, t("chat.try")),
    h("button", {
      class: "icon-btn", type: "button", title: t("action.close"),
      onclick: () => closeChatSide(),
    }, icon("x")));
  const sideActions = h("div", { class: "chat-side-actions" },
    h("button", { class: "btn sm ghost", type: "button", onclick: () => navigateSettings(ctx) },
      icon("settings", "sm"), t("chat.settings")),
    h("button", { class: "btn sm ghost", type: "button", onclick: () => clearThread() },
      icon("trash", "sm"), t("chat.clear")));
  side.append(sideMobileHead, sideActions, sideSuggest, sideHarness, sideTools);

  const mobileTitle = h("div", { class: "chat-mobile-title" },
    h("span", { class: "chat-mobile-eyebrow" }, t("chat.project_agent")),
    h("b", null, t("chat.title")));
  const mobileHead = h("div", { class: "chat-mobile-head" },
    h("button", {
      class: "sw-mobile-btn", type: "button", title: t("chat.open_status"),
      onclick: () => openChatSide(),
    }, icon("info", "sm"), t("chat.try")),
    mobileTitle,
    h("button", {
      class: "icon-btn", type: "button", title: t("chat.clear"),
      onclick: () => clearThread(),
    }, icon("trash", "sm")));
  const scrim = h("div", {
    class: "chat-scrim hidden", role: "presentation",
    onclick: () => closeChatSide(),
  });
  const body = h("div", { class: "chat-main" },
    h("section", { class: "chat-thread-panel" }, mobileHead, mainHead, thread, composerBar),
    side);
  page.append(body, scrim);
  host.appendChild(page);

  function openChatSide() {
    side.classList.add("mobile-open");
    scrim.classList.remove("hidden");
  }

  function closeChatSide() {
    side.classList.remove("mobile-open");
    scrim.classList.add("hidden");
  }

  const setBusy = (value) => {
    busy = value;
    composerUI.setBusy(value);
  };

  function fillPrompt(text, { submit = false } = {}) {
    composer.value = text;
    composerUI.resize();
    closeChatSide();
    if (submit) {
      send(text);
    } else {
      composer.focus();
      composer.setSelectionRange(text.length, text.length);
    }
  }

  function renderHarness() {
    clear(sideHarness);
    clear(headStatus);
    const status = localizeHarness(harness || { mode: "local", label: t("chat.local_harness"), available: true, note: "" });
    headStatus.append(
      h("span", { class: `chat-status-dot ${status.available ? "ok" : "off"}`, "aria-hidden": "true" }),
      h("span", { class: "chat-status-label" }, status.label));

    sideHarness.append(
      h("div", { class: "panel-head" },
        h("h3", null, t("chat.harness")),
        h("span", { class: `pill ${status.available ? "ok" : ""}` }, status.available ? t("chat.ready") : t("chat.offline"))),
      h("div", { class: "chat-harness-name" }, icon(status.mode === "dsh" ? "cpu" : "sparkles", "sm"), status.label),
      h("p", { class: "chat-side-note" }, status.note || t("chat.local_note")));
    if (status.command) sideHarness.append(h("pre", { class: "code-box chat-command" }, status.command));
    if (status.mode !== "dsh") sideHarness.append(h("p", { class: "chat-side-note muted" }, t("chat.dsh_hint")));
    if (assistantState?.personal_config_required) {
      sideHarness.append(h("div", { class: "chat-side-warn" },
        icon("alert", "sm"),
        h("div", null,
          h("b", null, t("common.sentence_lead", { text: t("settings.personal_config_required") })),
          t("settings.personal_config_required_hint"),
          h("button", {
            class: "btn sm ghost", type: "button", style: { marginTop: "6px" },
            onclick: () => navigateSettings(ctx, "assistant"),
          }, icon("settings", "sm"), t("settings.personal_assistant")))));
    }
  }

  function renderTools() {
    clear(sideTools);
    sideTools.append(
      h("div", { class: "panel-head" }, h("h3", null, t("chat.tools"))),
      h("div", { class: "chat-tool-list" },
        ...CHAT_TOOLS_LIST.map((item) => h("div", null, icon(item.icon, "sm"), h("span", null, t(item.key))))));
  }

  function renderSuggestions() {
    clear(sideSuggest);
    const groups = CHAT_PROMPT_GROUPS.map((group) => h("div", { class: "chat-prompt-group", dataset: { group: group.id } },
      h("div", { class: "chat-prompt-group-head" }, icon(group.icon, "sm"), h("span", null, t(group.labelKey))),
      h("div", { class: "chat-prompts" }, ...group.items.map((key) => {
        const promptText = t(key);
        return h("div", { class: "chat-prompt-row" },
          h("button", {
            class: "chat-prompt", type: "button",
            onclick: () => fillPrompt(promptText, { submit: false }),
          }, promptText),
          h("button", {
            class: "chat-prompt-go", type: "button",
            title: t("chat.prompt_send_now"), "aria-label": `${t("chat.prompt_send_now")}: ${promptText}`,
            onclick: (e) => { e.stopPropagation(); fillPrompt(promptText, { submit: true }); },
          }, icon("send", "sm")));
      }))));
    sideSuggest.append(
      h("div", { class: "panel-head" },
        h("h3", null, t("chat.try")),
        h("span", { class: "kbd" }, formatShortcut(getShortcut("chat"), true))),
      h("p", { class: "chat-suggest-hint" }, t("chat.prompt_fill_hint")),
      ...groups);
  }

  function messageEl(message) {
    const assistant = message.role === "assistant";
    if (assistant) {
      return h("div", { class: "chat-msg assistant" },
        h("div", { class: "chat-prose" }, createAssistantResponse(message, { ctx }).el),
        h("div", { class: "chat-meta" },
          h("b", null, message.meta?.harness || t("chat.assistant")),
          message.at ? h("time", null, relativeTime(message.at)) : null));
    }
    return h("div", { class: "chat-msg user" },
      h("div", { class: "chat-bubble" },
        h("div", { class: "chat-user-text" }, assistantRichText(message.content || ""))),
      h("div", { class: "chat-meta" },
        message.at ? h("time", null, relativeTime(message.at)) : null));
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
      const existingBanner = column.querySelector(".assistant-history-more");
      const frag = document.createDocumentFragment();
      for (const msg of newlyRevealed) frag.appendChild(messageEl(msg));
      if (after.hiddenCount > 0) {
        if (existingBanner) {
          const label = existingBanner.querySelector(".assistant-history-more-label");
          if (label) label.textContent = t("chat.history_more", { n: after.hiddenCount });
          else existingBanner.textContent = t("chat.history_more", { n: after.hiddenCount });
          column.insertBefore(frag, existingBanner.nextSibling);
        } else {
          column.insertBefore(frag, column.firstChild);
          column.insertBefore(historyMoreEl(after.hiddenCount), column.firstChild);
        }
      } else {
        existingBanner?.remove();
        column.insertBefore(frag, column.firstChild);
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

  function renderThread({ toBottom = false } = {}) {
    clear(column);
    if (!messages.length) {
      column.append(h("div", { class: "chat-empty" },
        h("div", { class: "chat-empty-icon" }, icon("sparkles")),
        h("h2", null, t("chat.empty_title")),
        h("p", null, t("chat.empty_hint")),
        h("div", { class: "chat-empty-grid" },
          ...CHAT_FEATURED_PROMPTS.map((key) => {
            const promptText = t(key);
            return h("button", {
              class: "chat-empty-card", type: "button",
              onclick: () => fillPrompt(promptText, { submit: true }),
            }, h("span", null, promptText), icon("send", "sm"));
          }))));
      return;
    }
    const { visible, hiddenCount } = sliceVisibleHistory(messages, visibleCount);
    if (hiddenCount > 0) column.appendChild(historyMoreEl(hiddenCount));
    column.append(...visible.map(messageEl));
    if (toBottom) follow.toBottom();
    else follow(true);
  }

  function liveAssistant(message) {
    const response = createAssistantResponse(message, { live: true, onPaint: follow, ctx });
    const el = h("div", { class: "chat-msg assistant streaming" },
      h("div", { class: "chat-prose" }, response.el),
      h("div", { class: "chat-meta" },
        h("b", null, harness?.label || t("chat.assistant")),
        h("span", { class: "chat-stream-badge" }, t("chat.streaming"))));
    column.appendChild(el);
    follow(true);
    return { el, response };
  }

  async function send(text = null) {
    const content = String(text ?? composer.value).trim();
    if (!content || busy) return;
    composer.value = "";
    composerUI.resize();
    setBusy(true);
    const user = { role: "user", content, at: new Date().toISOString() };
    column.querySelector(".chat-empty")?.remove();
    const userEl = messageEl(user);
    column.appendChild(userEl);
    const pending = { role: "assistant", content: "", meta: {} };
    const live = liveAssistant(pending);
    try {
      await api.chatStream(content, (event) => {
        if (event.type === "done") {
          messages.push(event.user || user, event.assistant);
          visibleCount += 2;
          harness = event.harness || harness;
          live.response.finish(event.assistant);
          live.el.classList.remove("streaming");
          live.el.querySelector(".chat-stream-badge")?.remove();
          renderHarness();
          if (event.refresh) {
            api.bootstrap().then((boot) => ctx.applyBootstrap(boot)).catch(() => {});
          }
        } else if (event.type === "error") {
          throw new Error(serverErrorText(event, event.message) || "Chat stream failed");
        } else live.response.push(event);
      }, ctx.infoHubChatContext?.());
    } catch (err) {
      live.response.fail(err.message);
      live.el.classList.remove("streaming");
      live.el.querySelector(".chat-stream-badge")?.remove();
      messages.push(user, pending);
      visibleCount += 2;
    } finally {
      setBusy(false);
    }
  }

  async function clearThread() {
    if (!messages.length) return;
    const { confirmDialog } = await import("../components.js");
    if (!(await confirmDialog(t("chat.clear_confirm"), { title: t("chat.clear_history"), danger: true, confirmLabel: t("chat.clear_history") }))) return;
    try {
      await api.clearChat();
      messages = [];
      visibleCount = ASSISTANT_INITIAL_VISIBLE;
      renderThread();
      ctx.toast(t("chat.cleared"), "ok");
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  function navigateSettings(context) {
    context.navigate("settings");
  }

  renderHarness();
  renderTools();
  renderSuggestions();
  renderThread();
  setTimeout(() => composer.focus(), 30);

  (async () => {
    try {
      const data = await api.chat();
      messages = data.messages || [];
      visibleCount = ASSISTANT_INITIAL_VISIBLE;
      harness = data.harness || harness;
      assistantState = data.assistant || null;
      renderThread({ toBottom: true });
      renderHarness();
    } catch (err) {
      clear(column);
      column.appendChild(h("div", { class: "chat-error" }, icon("alert", "sm"), err.message));
    }
  })();

  return () => { host.classList.remove("chat-page"); };
}
