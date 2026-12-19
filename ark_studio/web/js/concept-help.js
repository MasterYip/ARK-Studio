// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Compact quick-ask capsules ("小胶囊") that open ARK's built-in AI Assistant
// with a contextual prompt right where the user encounters a concept (such as
// choosing a Task Space or adding a Setup resource), without taking up space.
import { h } from "./dom.js";
import { t, hasKey } from "./i18n.js";
import { icon } from "./icons.js";
import {
  getAssistantState,
  loadAssistantSession,
  sendAssistantMessage,
  isAssistantUnconfigured,
} from "./assistant-store.js";

export const TASK_SPACE_TEMPLATE_URL = "https://github.com/MasterYip/ark-taskspace-template";
const ASSISTANT_INPUT_SEL = ".assistant-dock textarea, .chat-shell textarea, .assistant-composer textarea";

let assistantOpener = null;
let assistantCtxGetter = null;

/** Registered once by app.js so any view or modal can invoke the built-in Assistant. */
export function registerAssistantOpener(openFn, getCtxFn) {
  assistantOpener = openFn;
  assistantCtxGetter = getCtxFn;
}

function closeOpenModals() {
  if (typeof document === "undefined") return;
  document.querySelectorAll(".modal-backdrop").forEach((el) => {
    try { el._disposeModal?.(); } catch { /* ignore */ }
    el.remove();
  });
}

async function waitForAssistantInput(timeoutMs = 1500) {
  if (typeof document === "undefined") return null;
  const deadline = Date.now() + timeoutMs;
  while (Date.now() < deadline) {
    const input = document.querySelector(ASSISTANT_INPUT_SEL);
    if (input) return input;
    await new Promise((r) => setTimeout(r, 40));
  }
  return document.querySelector(ASSISTANT_INPUT_SEL);
}

async function fillAssistantInput(prompt) {
  const input = await waitForAssistantInput();
  if (!input) return false;
  input.value = prompt;
  input.dispatchEvent(new Event("input", { bubbles: true }));
  input.focus();
  try { input.setSelectionRange(prompt.length, prompt.length); } catch { /* ignore */ }
  return true;
}

/**
 * Opens ARK's built-in Assistant sidebar (or chat page on compact screens) and
 * sends `prompt` immediately when an AI model is configured; otherwise prefills
 * the prompt into the composer so the user can review or configure their API.
 */
export async function askAssistant(prompt, { send = true, closeModals = true } = {}) {
  const text = String(prompt || "").trim();
  if (!text) return false;
  if (closeModals) closeOpenModals();
  const ctx = assistantCtxGetter?.() || null;
  if (typeof assistantOpener === "function") assistantOpener();
  else ctx?.openAssistantSidebar?.();
  await waitForAssistantInput(1500);
  try {
    if (ctx && !getAssistantState().loaded) await loadAssistantSession(ctx);
  } catch { /* fallback to prefill */ }
  if (send && ctx && !isAssistantUnconfigured()) {
    await sendAssistantMessage(ctx, { content: text });
    return true;
  }
  return fillAssistantInput(text);
}

/** Compact pill/capsule button that opens the AI Assistant with `prompt`. */
export function askCapsule(label, prompt, { closeModals = false, title = "" } = {}) {
  return h("button", {
    type: "button",
    class: "concept-capsule",
    "data-ask-assistant": "1",
    title: title || t("concept.ask_ai_hint"),
    onclick: (event) => {
      event.stopPropagation();
      askAssistant(prompt, { send: true, closeModals });
    },
  }, icon("sparkles", "sm"), h("span", null, label));
}

function isTaskSpaceItem(item) {
  const text = `${item?.title || ""} ${item?.body || ""}`;
  return /任务空间|task\s*space/i.test(text);
}

/**
 * Compact 1-line row of clickable quick-ask capsules shown right on a decision
 * card (especially when AI asks the user to choose a Task Space).
 */
export function buildDecisionQuickCapsules(item) {
  if (!item) return null;
  const uid = String(item.uid || item.unitUid || "").trim();
  const title = String(item.title || uid).trim();
  if (isTaskSpaceItem(item)) {
    return h("div", { class: "concept-capsules-row", "data-concept-capsules": "task_space", onclick: (e) => e.stopPropagation() },
      askCapsule(t("concept.pill.ts_what"), t("concept.overview.task_space.ask")),
      askCapsule(t("concept.pill.ts_backup"), t("concept.ask_prompt.ts_backup")),
      askCapsule(t("concept.pill.ts_choose"), t("concept.ask_prompt.task_space_decision", { uid, title })),
      h("a", {
        class: "concept-capsule is-link",
        href: TASK_SPACE_TEMPLATE_URL,
        target: "_blank",
        rel: "noreferrer noopener",
        onclick: (e) => e.stopPropagation(),
      }, icon("external", "sm"), h("span", null, t("concept.pill.template"))));
  }
  return h("div", { class: "concept-capsules-row", "data-concept-capsules": "decision", onclick: (e) => e.stopPropagation() },
    askCapsule(t("concept.pill.ask_decision"), t("concept.ask_prompt.decision", { uid, title })));
}

/** Single compact button for legacy Needs-You decision rows. */
export function askAboutDecisionButton(item) {
  const uid = String(item?.uid || item?.unitUid || "").trim();
  const title = String(item?.title || uid).trim();
  const prompt = isTaskSpaceItem(item)
    ? t("concept.ask_prompt.task_space_decision", { uid, title })
    : t("concept.ask_prompt.decision", { uid, title });
  return askCapsule(t("concept.ask_ai"), prompt);
}

/** Localized dropdown option label for setup resource detail fields (kind/access). */
export function setupDetailOptionLabel(resourceKind, fieldKey, value) {
  if (resourceKind === "task_space" && fieldKey === "kind" && hasKey(`setupres.ts_kind.${value}`)) {
    return t(`setupres.ts_kind.${value}`);
  }
  if (fieldKey === "access" && hasKey(`setupres.access.${value}`)) {
    return t(`setupres.access.${value}`);
  }
  return value;
}

/**
 * Tiny single-line capsule row inside Add/Edit Resource modal (takes ~26px,
 * zero wall-of-text clutter). Dynamically matches whichever resource kind is picked.
 */
export function buildResourceConceptCapsules(kind) {
  if (!hasKey(`concept.res.${kind}.ask`)) return null;
  const label = hasKey(`concept.pill.res.${kind}`) ? t(`concept.pill.res.${kind}`) : t("concept.ask_ai");
  const pills = [askCapsule(label, t(`concept.res.${kind}.ask`), { closeModals: true })];
  if (kind === "task_space") {
    pills.push(
      askCapsule(t("concept.pill.ts_backup"), t("concept.ask_prompt.ts_backup"), { closeModals: true }),
      h("a", {
        class: "concept-capsule is-link",
        href: TASK_SPACE_TEMPLATE_URL,
        target: "_blank",
        rel: "noreferrer noopener",
      }, icon("external", "sm"), h("span", null, t("concept.pill.template"))),
    );
  }
  return h("div", { class: "concept-capsules-row", "data-concept-kind": kind }, ...pills);
}

/** Tiny inline capsule shown in Add Location dialog when item is a task_space. */
export function buildTaskSpaceLocationHint(item) {
  if (item?.kind !== "task_space") return null;
  return h("div", { class: "concept-capsules-row", "data-concept-kind": "task_space_location" },
    askCapsule(t("concept.pill.ts_sync"), t("concept.ask_prompt.ts_sync"), { closeModals: true }),
    h("a", {
      class: "concept-capsule is-link",
      href: TASK_SPACE_TEMPLATE_URL,
      target: "_blank",
      rel: "noreferrer noopener",
    }, icon("external", "sm"), h("span", null, t("concept.pill.template"))));
}

/** Unobtrusive single capsule placed inline in Settings › Resources header (0 extra height). */
export function buildSetupHelpCapsule() {
  return askCapsule(t("concept.pill.setup_help"), t("concept.strip.ask_all"));
}
