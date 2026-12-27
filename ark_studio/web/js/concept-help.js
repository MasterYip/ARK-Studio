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

/** Structured concept-help entries that can be inspected inline or sent to Assistant. */
export const CONCEPT_HELP = {
  map_views: {
    id: "map_views",
    pillKey: "concept_help.map_views.pill",
    titleKey: "concept_help.map_views.title",
    summaryKey: "concept_help.map_views.summary",
    askPromptKey: "concept_help.map_views.ask",
    items: [
      { view: "roadmap", icon: "route", titleKey: "concept_help.map_views.roadmap_title", bodyKey: "concept_help.map_views.roadmap_body" },
      { view: "graph", icon: "graph", titleKey: "concept_help.map_views.graph_title", bodyKey: "concept_help.map_views.graph_body" },
      { view: "gantt", icon: "gantt", titleKey: "concept_help.map_views.gantt_title", bodyKey: "concept_help.map_views.gantt_body" },
    ],
  },
  session_type: {
    id: "session_type",
    titleKey: "concept_help.session_type.title",
    summaryKey: "concept_help.session_type.summary",
    tipKey: "concept_help.session_type.tip",
    items: [
      { kind: "standard", icon: "spark", titleKey: "concept_help.session_type.standard_title", bodyKey: "concept_help.session_type.standard_body" },
      { kind: "remote_worker", icon: "link", titleKey: "concept_help.session_type.remote_title", bodyKey: "concept_help.session_type.remote_body" },
    ],
  },
};

export function getConceptHelp(id) {
  return CONCEPT_HELP[id] || null;
}

/** Pure viewport-clamped position calculator for fixed floating info popovers. */
export function computeHoverPopoverPos(anchorRect, popSize, viewport, gap = 8) {
  const margin = 12;
  const vw = Math.max(240, Number(viewport?.width) || 1024);
  const vh = Math.max(240, Number(viewport?.height) || 768);
  const pw = Math.min(Math.max(180, Number(popSize?.width) || 360), vw - margin * 2);
  const ph = Math.max(80, Number(popSize?.height) || 220);
  const aLeft = Number(anchorRect?.left) || 0;
  const aTop = Number(anchorRect?.top) || 0;
  const aBottom = Number(anchorRect?.bottom ?? (aTop + 20));

  const left = Math.min(Math.max(margin, aLeft), Math.max(margin, vw - pw - margin));
  const below = aBottom + gap;
  const above = aTop - ph - gap;
  if (below + ph + margin <= vh) {
    return { left: Math.round(left), top: Math.round(below), placement: "bottom" };
  }
  if (above >= margin) {
    return { left: Math.round(left), top: Math.round(above), placement: "top" };
  }
  const clampedTop = Math.min(Math.max(margin, below), Math.max(margin, vh - ph - margin));
  return { left: Math.round(left), top: Math.round(clampedTop), placement: "bottom" };
}

/**
 * Compact `info` icon button that reveals a structured hover/focus/click popover
 * comparing Standard Server Session vs Remote Computer Session (T-0977).
 * Mounted to `document.body` with `position: fixed` so scrolling modals and
 * narrow sidebars never clip the explanation card.
 */
export function buildSessionTypeHelpIcon({ closeDelayMs = 140 } = {}) {
  const entry = CONCEPT_HELP.session_type;
  let popover = null;
  let pinned = false;
  let hideTimer = null;

  const cancelHide = () => {
    if (hideTimer != null) {
      clearTimeout(hideTimer);
      hideTimer = null;
    }
  };

  const positionPopover = () => {
    if (!popover) return;
    if (btn.isConnected === false) { close(); return; }
    const rect = btn.getBoundingClientRect?.() || { left: 16, top: 16, bottom: 34 };
    const popRect = popover.getBoundingClientRect?.() || {};
    const pos = computeHoverPopoverPos(
      rect,
      { width: popRect.width || 380, height: popRect.height || 240 },
      { width: globalThis.window?.innerWidth || 1024, height: globalThis.window?.innerHeight || 768 },
    );
    popover.style.left = `${pos.left}px`;
    popover.style.top = `${pos.top}px`;
    popover.dataset.placement = pos.placement;
  };

  const close = () => {
    cancelHide();
    pinned = false;
    if (!popover) return;
    popover.remove();
    popover = null;
    btn.setAttribute("aria-expanded", "false");
    document.removeEventListener("pointerdown", onOutside, true);
    document.removeEventListener("keydown", onKey, true);
    globalThis.window?.removeEventListener?.("resize", positionPopover);
    globalThis.window?.removeEventListener?.("scroll", positionPopover, true);
  };

  const scheduleClose = () => {
    if (pinned) return;
    cancelHide();
    hideTimer = setTimeout(() => { hideTimer = null; if (!pinned) close(); }, closeDelayMs);
  };

  const onOutside = (event) => {
    if (popover && !popover.contains(event.target) && !btn.contains(event.target)) close();
  };

  const onKey = (event) => {
    if (event.key === "Escape") { event.stopPropagation(); close(); }
  };

  const open = () => {
    cancelHide();
    if (!popover) {
      popover = h("div", {
        class: "concept-info-popover",
        role: "dialog",
        "aria-label": t(entry.titleKey),
        "data-concept-help-popover": entry.id,
        onmouseenter: () => cancelHide(),
        onmouseleave: () => scheduleClose(),
      },
        h("div", { class: "concept-info-popover-head" }, t(entry.titleKey)),
        h("p", { class: "concept-info-popover-summary" }, t(entry.summaryKey)),
        h("ul", { class: "concept-info-popover-list" }, ...entry.items.map((item) => h("li", { "data-session-type-help-item": item.kind },
          h("div", { class: "concept-info-item-head" }, icon(item.icon, "sm"), h("b", null, t(item.titleKey))),
          h("p", null, t(item.bodyKey))))),
        h("p", { class: "concept-info-popover-tip" }, t(entry.tipKey)));
      (document.body || document.documentElement)?.appendChild(popover);
      btn.setAttribute("aria-expanded", "true");
      document.addEventListener("pointerdown", onOutside, true);
      document.addEventListener("keydown", onKey, true);
      globalThis.window?.addEventListener?.("resize", positionPopover);
      globalThis.window?.addEventListener?.("scroll", positionPopover, true);
    }
    positionPopover();
  };

  const btn = h("button", {
    type: "button",
    class: "concept-info-btn",
    "data-concept-help": entry.id,
    "aria-label": t(entry.titleKey),
    "aria-haspopup": "dialog",
    "aria-expanded": "false",
    onmouseenter: () => open(),
    onmouseleave: () => scheduleClose(),
    onfocus: () => open(),
    onblur: () => scheduleClose(),
    onclick: (event) => {
      event.preventDefault();
      event.stopPropagation();
      if (popover && pinned) { close(); return; }
      pinned = true;
      open();
    },
  }, icon("info", "sm"));
  return btn;
}

/**
 * Compact capsule in the Map header explaining the 3 Map views (Roadmap,
 * Graph/Subgraph, Timeline) in an instant inline popover, with an optional
 * "Ask AI" follow-up capsule inside.
 */
export function buildMapViewsHelpCapsule({ compact = false } = {}) {
  const entry = CONCEPT_HELP.map_views;
  let popover = null;
  const close = () => {
    if (!popover) return;
    popover.remove();
    popover = null;
    btn.setAttribute("aria-expanded", "false");
    document.removeEventListener("pointerdown", onOutside, true);
    document.removeEventListener("keydown", onKey, true);
  };
  const onOutside = (event) => {
    if (popover && !popover.contains(event.target) && !btn.contains(event.target)) close();
  };
  const onKey = (event) => {
    if (event.key === "Escape") { event.stopPropagation(); close(); }
  };
  const btn = h("button", {
    type: "button",
    class: compact ? "concept-capsule map-help-capsule is-compact" : "concept-capsule map-help-capsule",
    "data-concept-help": "map_views",
    "aria-label": compact ? t(entry.pillKey) : undefined,
    "aria-expanded": "false",
    title: compact ? t(entry.pillKey) : t(entry.titleKey),
    onclick: (event) => {
      event.stopPropagation();
      if (popover) { close(); return; }
      popover = h("div", { class: "map-help-popover", role: "dialog", "data-concept-help-popover": "map_views" },
        h("div", { class: "map-help-popover-head" },
          h("strong", null, t(entry.titleKey)),
          h("button", { type: "button", class: "icon-btn", "aria-label": t("action.close"), onclick: close }, icon("x", "sm"))),
        h("p", { class: "map-help-popover-summary" }, t(entry.summaryKey)),
        h("ul", { class: "map-help-popover-list" }, ...entry.items.map((item) => h("li", null,
          h("div", { class: "map-help-item-head" }, icon(item.icon, "sm"), h("b", null, t(item.titleKey))),
          h("p", null, t(item.bodyKey))))),
        h("div", { class: "map-help-popover-foot" },
          askCapsule(t("concept.ask_ai"), t(entry.askPromptKey))));
      wrap.appendChild(popover);
      btn.setAttribute("aria-expanded", "true");
      document.addEventListener("pointerdown", onOutside, true);
      document.addEventListener("keydown", onKey, true);
    },
  }, icon("info", "sm"), compact ? null : h("span", null, t(entry.pillKey)));
  const wrap = h("span", { class: "map-help-anchor" }, btn);
  return wrap;
}
