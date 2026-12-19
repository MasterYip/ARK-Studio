// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { getShortcut, formatShortcut } from "../shortcuts.js";
import { createAssistantComposer } from "../assistant-composer.js";
import { createAssistantResponse, followAssistantThread } from "../assistant-response.js";
import {
  ASSISTANT_INITIAL_VISIBLE,
  sliceVisibleHistory,
  expandVisibleHistory,
  compensateScrollTop,
} from "../assistant-history-model.js";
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
} from "../assistant-store.js";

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
  let visibleCount = ASSISTANT_INITIAL_VISIBLE;
  let loadingOlder = false;
  let live = null; // { el, response }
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
      h("button", { class: "btn sm ghost", type: "button", onclick: () => navigateSettings(ctx, "assistant") },
        icon("settings", "sm"), t("chat.settings")),
      h("button", { class: "btn sm ghost", type: "button", onclick: clearThread },
        icon("trash", "sm"), t("chat.clear_history"))));

  const column = h("div", { class: "chat-column" });
  const thread = h("div", { class: "chat-thread", role: "log", "aria-live": "polite" }, column);
  const follow = followAssistantThread(thread);
  const composerUI = createAssistantComposer({
    placeholder: t("chat.placeholder"),
    onSubmit: () => send(),
    onStop: () => stopStream(),
    onSteer: () => steer(),
    onModelSelect: (m) => setSelectedModel(m, ctx),
    onModelClick: () => navigateSettings(ctx, "assistant"),
    onError: (msg) => ctx.toast?.(msg, "err"),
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
    h("button", { class: "btn sm ghost", type: "button", onclick: () => navigateSettings(ctx, "assistant") },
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

  function renderSetupBanner() {
    const st = getAssistantState();
    if (!isAssistantUnconfigured(st)) return null;
    const personalReq = Boolean(st.assistantState?.personal_config_required);
    return h("div", { class: "chat-setup-banner", role: "region", "aria-label": t("chat.setup_banner_title") },
      h("div", { class: "chat-setup-banner-icon" }, icon("key", "sm")),
      h("div", { class: "chat-setup-banner-body" },
        h("div", { class: "chat-setup-banner-title" },
          t(personalReq ? "settings.personal_config_required" : "chat.setup_banner_title")),
        h("p", { class: "chat-setup-banner-desc" },
          t(personalReq ? "settings.personal_config_required_hint" : "chat.setup_banner_desc"))),
      h("button", {
        class: "btn primary sm chat-setup-banner-cta", type: "button",
        onclick: () => navigateSettings(ctx, "assistant"),
      }, icon("key", "sm"), t("chat.configure_api_cta")));
  }

  function renderHarness() {
    const st = getAssistantState();
    clear(sideHarness);
    clear(headStatus);
    const status = localizeHarness(st.harness || { mode: "local", label: t("chat.local_harness"), available: true, note: "" });
    const unconfigured = isAssistantUnconfigured(st);
    headStatus.classList.toggle("is-unconfigured", unconfigured);
    headStatus.onclick = unconfigured ? () => navigateSettings(ctx, "assistant") : null;
    headStatus.title = unconfigured ? t("chat.configure_api_cta") : status.label;
    headStatus.append(
      h("span", { class: `chat-status-dot ${unconfigured ? "warn" : (status.available ? "ok" : "off")}`, "aria-hidden": "true" }),
      h("span", { class: "chat-status-label" }, unconfigured ? t("chat.unconfigured_badge") : status.label));

    sideHarness.append(
      h("div", { class: "panel-head" },
        h("h3", null, t("chat.harness")),
        h("span", { class: `pill ${unconfigured ? "warn" : (status.available ? "ok" : "")}` },
          unconfigured ? t("settings.api.no_key") : (status.available ? t("chat.ready") : t("chat.offline")))),
      h("div", { class: "chat-harness-name" }, icon(status.mode === "dsh" ? "cpu" : "sparkles", "sm"), status.label),
      h("p", { class: "chat-side-note" }, status.note || t("chat.local_note")));
    if (status.command) sideHarness.append(h("pre", { class: "code-box chat-command" }, status.command));
    if (status.mode !== "dsh") sideHarness.append(h("p", { class: "chat-side-note muted" }, t("chat.dsh_hint")));
    if (unconfigured) {
      const personalReq = Boolean(st.assistantState?.personal_config_required);
      sideHarness.append(h("div", { class: "chat-side-warn" },
        icon("key", "sm"),
        h("div", null,
          h("b", null, t("common.sentence_lead", { text: t(personalReq ? "settings.personal_config_required" : "chat.setup_banner_title") })),
          t(personalReq ? "settings.personal_config_required_hint" : "chat.setup_banner_desc"),
          h("button", {
            class: "btn sm primary", type: "button", style: { marginTop: "7px" },
            onclick: () => navigateSettings(ctx, "assistant"),
          }, icon("key", "sm"), t("chat.configure_api_cta")))));
    }
    composerUI.setModel(assistantModelLabel(st), {
      unconfigured,
      models: assistantAvailableModels(st),
      selectedModel: assistantSelectedModel(st),
      defaultModel: assistantDefaultModel(st),
    });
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
    return renderAssistantMessage(message, { ctx });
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

  function mountLiveBubble(replayEvents = []) {
    const st = getAssistantState();
    const pending = { role: "assistant", content: "", meta: {} };
    const response = createAssistantResponse(pending, {
      live: true,
      startedAt: st.liveStartedAt || Date.now(),
      onPaint: follow,
      ctx,
      onProposalUpdate: updateAssistantProposal,
    });
    const el = h("div", { class: "chat-msg assistant streaming" },
      h("div", { class: "chat-prose" }, response.el),
      h("div", { class: "chat-meta" },
        h("b", null, st.harness?.label || t("chat.assistant")),
        h("span", { class: "chat-stream-badge" }, t("chat.streaming"))));
    column.querySelector(".chat-empty")?.remove();
    column.appendChild(el);
    live = { el, response };
    for (const ev of replayEvents) {
      response.push(ev);
    }
    follow(true);
    return live;
  }

  function renderThread({ toBottom = false } = {}) {
    const st = getAssistantState();
    const messages = st.messages;
    live?.response?.destroy?.();
    clear(column);
    live = null;
    const setupBanner = renderSetupBanner();
    if (setupBanner) column.appendChild(setupBanner);
    if (!messages.length && !st.busy) {
      if (st.error) {
        column.appendChild(h("div", { class: "chat-error" }, icon("alert", "sm"), st.error));
        return;
      }
      if (!st.loaded) {
        column.appendChild(h("div", { class: "loading chat-loading", role: "status", "aria-live": "polite" },
          t("action.loading")));
        return;
      }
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
    if (st.busy) {
      mountLiveBubble(st.liveEvents);
    }
    if (toBottom) follow.toBottom();
    else follow(true);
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

  async function steer(overrideText = null) {
    const content = String(overrideText ?? composer.value).trim();
    const rawAtts = overrideText === null ? composerUI.takeAttachments() : [];
    const st = getAssistantState();
    if ((!content && !rawAtts.length) || !st.busy || st.stopping) return;
    if (overrideText === null) {
      composer.value = "";
      composerUI.resize();
    }
    try {
      await steerAssistantRun(ctx, { content, rawAtts });
    } catch (err) {
      ctx.toast(err.message, "err");
      if (overrideText === null) {
        if (!composer.value && content) composer.value = content;
        if (rawAtts.length) composerUI.setAttachments(rawAtts);
        composerUI.resize();
      }
    }
  }

  async function send(text = null) {
    const content = String(text ?? composer.value).trim();
    const rawAtts = text === null ? composerUI.takeAttachments() : [];
    if (!content && !rawAtts.length) return;
    if (getAssistantState().busy) {
      if (text === null) {
        composer.value = "";
        composerUI.resize();
      }
      try {
        await steerAssistantRun(ctx, { content, rawAtts });
      } catch (err) {
        ctx.toast(err.message, "err");
        if (text === null) {
          if (!composer.value && content) composer.value = content;
          if (rawAtts.length) composerUI.setAttachments(rawAtts);
          composerUI.resize();
        }
      }
      return;
    }
    if (text === null) {
      composer.value = "";
      composerUI.resize();
    }
    await sendAssistantMessage(ctx, { content, rawAtts });
  }

  async function clearThread() {
    if (!getAssistantState().messages.length) return;
    await clearAssistantSession(ctx);
  }

  function navigateSettings(context, section = "assistant") {
    if (typeof context?.openSettingsAt === "function") {
      context.openSettingsAt(section);
      return;
    }
    context.navigate("settings");
  }

  let disposed = false;
  let sideRendered = false;
  let initialMountRaf = 0;
  let focusTimer = 0;

  function ensureSideRendered() {
    if (sideRendered) return;
    sideRendered = true;
    renderTools();
    renderSuggestions();
  }

  function cancelInitialMount() {
    if (!initialMountRaf) return;
    if (typeof cancelAnimationFrame === "function") cancelAnimationFrame(initialMountRaf);
    else clearTimeout(initialMountRaf);
    initialMountRaf = 0;
  }

  const unsub = subscribeAssistantStore((change, st) => {
    if (disposed || !page.isConnected) {
      unsub();
      return;
    }
    syncComposerState();
    if (change.type === "loaded") {
      cancelInitialMount();
      ensureSideRendered();
      visibleCount = ASSISTANT_INITIAL_VISIBLE;
      renderHarness();
      renderThread({ toBottom: true });
    } else if (change.type === "cleared") {
      visibleCount = ASSISTANT_INITIAL_VISIBLE;
      renderThread();
    } else if (change.type === "error") {
      cancelInitialMount();
      ensureSideRendered();
      renderThread();
    } else if (change.type === "meta") {
      renderHarness();
    } else if (change.type === "sync") {
      renderHarness();
      if (!st.busy) renderThread();
    } else if (change.type === "live_start") {
      if (change.userMessage) {
        column.querySelector(".chat-empty")?.remove();
        column.querySelector(".chat-loading")?.remove();
        column.appendChild(messageEl(change.userMessage));
        visibleCount += 1;
      }
      if (!live) mountLiveBubble(st.liveEvents);
    } else if (change.type === "append_message" && change.message) {
      column.querySelector(".chat-empty")?.remove();
      column.querySelector(".chat-loading")?.remove();
      visibleCount += 1;
      if (live?.el && live.el.parentNode === column) {
        column.insertBefore(messageEl(change.message), live.el);
      } else {
        column.appendChild(messageEl(change.message));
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
        renderThread({ toBottom: false });
      }
      renderHarness();
    } else if (change.type === "live_error") {
      if (live) {
        live.response.fail(change.error);
        live.el.classList.remove("streaming");
        live.el.querySelector(".chat-stream-badge")?.remove();
        live = null;
      } else {
        renderThread();
      }
    }
  });

  // Paint shell + explicit loading state on frame 1, then mount heavy history after rAF.
  renderHarness();
  syncComposerState();
  column.appendChild(h("div", { class: "loading chat-loading", role: "status", "aria-live": "polite" },
    t("action.loading")));

  const scheduleMount = typeof requestAnimationFrame === "function"
    ? requestAnimationFrame
    : (fn) => setTimeout(fn, 0);
  initialMountRaf = scheduleMount(() => {
    initialMountRaf = 0;
    if (disposed || !page.isConnected) return;
    ensureSideRendered();
    renderThread({ toBottom: true });
  });

  if (!phone) {
    focusTimer = setTimeout(() => {
      focusTimer = 0;
      if (!disposed && page.isConnected) composer.focus();
    }, 30);
  }

  loadAssistantSession(ctx, { force: !getAssistantState().busy }).catch(() => {});

  return () => {
    disposed = true;
    cancelInitialMount();
    if (focusTimer) clearTimeout(focusTimer);
    live?.response?.destroy?.();
    unsub();
    host.classList.remove("chat-page");
  };
}
