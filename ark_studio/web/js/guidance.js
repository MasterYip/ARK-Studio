// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "./dom.js";
import { t, hasKey, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import {
  guidanceStepsForMode, guidanceFinish, guidanceKey, readGuidance, saveGuidance, isPhase2Suppressed,
} from "./guidance-model.js";
import { getChecklistTour, checklistTourStepKeys } from "./checklist-tours-model.js";
import { tutorialTopic } from "./home-model.js";
import { getUiMode, UI_MODE_CHANGED } from "./ui-mode.js";
import { remoteAccessOffered } from "./remote-access-model.js";

const TARGET_FALLBACK_MS = 1000;

// Unified Phase 2 interactive guide: seamlessly follows Phase 1 setup
// walkthrough (or launches on demand from Settings/Help) with a prominent
// spotlight tag, step dots, and concrete detail tips for Simple (5 steps) or
// Full/Advanced (6 steps) modes. Also runs ephemeral checklist micro-tours
// via startSequence() without overwriting persisted main-tour progress.
export function mountGuidance(ctx) {
  const key = guidanceKey(ctx.S.session?.user);
  let storage;
  try { storage = localStorage; } catch { storage = null; }
  const activeMode = () => getUiMode(ctx.S.session?.user);
  let activeSequence = null;
  let mainOnComplete = null;
  const currentSteps = () => (activeSequence ? activeSequence.steps : guidanceStepsForMode(activeMode()));
  let state = readGuidance(storage, key, activeMode());
  let root = null, coach = null, spotlight = null, spotlightTag = null, next = null, openTabBtn = null, feedback = null;
  let timer = null, bodyObserver = null, step = 0, stepStartedAt = 0;
  let previousFocus = null, invitation = null;
  let pending = false;
  let promptPanel = null, promptWasCollapsed = false, promptWasHidden = false, framed = null;
  let leftWasOpenBeforeExecute = null;

  const isPhase1Locked = () => Boolean(
    typeof document !== "undefined" && document.documentElement?.dataset?.onboardingLock === "1",
  );
  const isSuppressed = () => isPhase2Suppressed({
    onboardingLock: isPhase1Locked(),
    hasWalkthrough: Boolean(typeof document !== "undefined" && document.querySelector("[data-onboarding-walkthrough]")),
  });

  const asCallback = (fn) => (typeof fn === "function" ? fn : undefined);
  const save = (status) => {
    if (activeSequence) return;
    state = saveGuidance(storage, key, { status, step }, activeMode());
  };
  const button = (label, symbol, action, className = "btn") => h("button", {
    type: "button", class: className, onclick: action,
  }, symbol ? icon(symbol, "sm") : null, label);
  const tool = (label, symbol, action) => h("button", {
    type: "button", class: "icon-btn", title: label, "aria-label": label, onclick: action,
  }, icon(symbol, "sm"));

  function expandStartPanel(panel = document.querySelector(".start-panel")) {
    if (!panel) return null;
    if (promptPanel !== panel) {
      if (promptPanel) restorePrompts();
      promptPanel = panel;
      promptWasCollapsed = panel.classList.contains("collapsed");
      promptWasHidden = Boolean(panel.hidden);
    }
    panel.hidden = false;
    panel.classList.remove("collapsed");
    return panel;
  }

  function openStepTarget(item) {
    if (item.openAction === "starter") {
      if (item.workspace && ctx.S.workspace !== item.workspace && typeof ctx.navigateWorkspace === "function") {
        ctx.navigateWorkspace(item.workspace);
      }
      expandStartPanel();
      return;
    }
    if (item.openAction === "assistant") {
      if (typeof ctx.openAssistantSidebar === "function") {
        if (item.workspace && ctx.S.workspace !== item.workspace && typeof ctx.navigateWorkspace === "function") {
          ctx.navigateWorkspace(item.workspace);
        }
        ctx.openAssistantSidebar();
      } else if (typeof ctx.navigateWorkspace === "function") {
        ctx.navigateWorkspace("assistant");
      }
      return;
    }
    if (item.openAction === "sessions") {
      if (typeof ctx.openSessionSidebar === "function") {
        if (item.workspace && ctx.S.workspace !== item.workspace && typeof ctx.navigateWorkspace === "function") {
          ctx.navigateWorkspace(item.workspace);
        }
        ctx.openSessionSidebar();
      } else if (typeof ctx.navigateWorkspace === "function") {
        ctx.navigateWorkspace("execute");
      }
      return;
    }
    if (item.openAction === "demo_project") {
      const demo = (ctx.S.projects || []).find((p) => p?.demo);
      if (!ctx.S.project?.demo && demo && typeof ctx.switchProject === "function") {
        ctx.switchProject(demo);
        return;
      }
      if (item.workspace && typeof ctx.navigateWorkspace === "function") {
        ctx.navigateWorkspace(item.workspace);
      }
      return;
    }
    if (item.settingsTab && typeof ctx.openSettingsAt === "function") {
      ctx.openSettingsAt(item.settingsTab);
      return;
    }
    if (item.workspace && typeof ctx.navigateWorkspace === "function") {
      ctx.navigateWorkspace(item.workspace);
    }
  }

  function restoreExecuteSidebar() {
    if (leftWasOpenBeforeExecute === false) {
      ctx.setWorkbenchContainerVisible?.("left", false);
    }
    leftWasOpenBeforeExecute = null;
  }

  function close(status = "paused", { allowInvite = true } = {}) {
    if (!root) return;
    const wasSequence = Boolean(activeSequence);
    if (!wasSequence) save(status);
    activeSequence = null;
    if (status !== "completed") mainOnComplete = null;
    clearInterval(timer);
    timer = null;
    if (bodyObserver) { bodyObserver.disconnect(); bodyObserver = null; }
    document.removeEventListener("keydown", onKey, true);
    restorePrompts();
    restoreExecuteSidebar();
    root.remove();
    root = null;
    if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true });
    if (!wasSequence && status === "paused" && allowInvite && !isSuppressed()) invite();
  }

  function suppressForPhase1() {
    if (invitation) {
      invitation.remove();
      invitation = null;
    }
    if (root) close("paused", { allowInvite: false });
  }

  function activeModalOverlay() {
    if (typeof document === "undefined") return null;
    return document.querySelector(".modal-backdrop:not([hidden]), .palette-backdrop:not([hidden]), .iv-overlay:not([hidden])");
  }

  function onKey(event) {
    if (event.key !== "Escape") return;
    if (activeModalOverlay()) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    close();
  }

  function invite() {
    invitation?.remove();
    invitation = null;
    // Unified guidance: while Phase 1 setup walkthrough is active,
    // never stack a second corner invitation.
    if (isSuppressed()) return;
    const mode = activeMode();
    const resume = state.status === "paused";
    const welcomeKey = mode === "simple" ? "tour.loop.welcome.simple" : "tour.loop.welcome";
    invitation = h("aside", { class: "guidance-invite", "aria-label": t("tour.title"), dataset: { uiMode: mode } },
      h("div", { class: "guidance-invite-copy" },
        h("div", { class: "guidance-invite-head" },
          h("b", null, t("tour.title")),
          h("span", { class: "guidance-mode-pill" }, t(`ui_mode.badge.${mode}`))),
        h("p", null, t(resume ? "tour.resume_hint" : welcomeKey))),
      h("div", { class: "guidance-actions" },
        button(t("tour.later"), null, () => { if (!resume) save("dismissed"); invitation.remove(); }, "btn ghost"),
        button(t(resume ? "tour.resume" : "tour.start"), "play", () => start(), "btn primary")));
    document.body.appendChild(invitation);
  }

  function spotlightContainerFor(el) {
    if (!el || typeof el.closest !== "function") return el;
    const wbView = el.matches?.(".wb-view") ? el : el.closest(".wb-view");
    if (!wbView) return el;
    const container = wbView.closest(".wb-container.open");
    if (!container) return el;
    if (container.classList?.contains("stacked")) {
      return wbView.closest(".wb-section") || wbView;
    }
    return container;
  }

  function queryTarget(selector) {
    if (!selector) return null;
    for (const part of String(selector).split(",")) {
      const sel = part.trim();
      if (!sel) continue;
      for (const el of document.querySelectorAll(sel)) {
        if (el.matches?.(".start-panel")) return el;
        if (el.hidden) continue;
        const r = el.getBoundingClientRect();
        if (r.width > 0 && r.height > 0) return spotlightContainerFor(el);
      }
    }
    return null;
  }

  function workspaceMatches(item) {
    const onSettings = ctx.S.tab === "settings" || ctx.S.workspace === "settings";
    if (item.settingsTab) return onSettings;
    if (item.openAction === "assistant") {
      return ctx.S.workspace === item.workspace || ctx.S.workspace === "assistant"
        || ctx.S.workspace === "chat" || ctx.S.tab === "chat";
    }
    if (item.openAction === "sessions") {
      return ctx.S.workspace === item.workspace || ctx.S.workspace === "execute"
        || ctx.S.workspace === "sessions";
    }
    return !item.workspace || ctx.S.workspace === item.workspace;
  }

  function visibleTarget() {
    const steps = currentSteps();
    const item = steps[Math.min(step, steps.length - 1)];
    if (!item || !workspaceMatches(item)) return null;
    if (item.openAction === "starter") expandStartPanel();
    const fallbackReady = Date.now() - stepStartedAt >= TARGET_FALLBACK_MS;
    if (item.target) {
      const el = queryTarget(item.target);
      if (el) {
        if (el !== framed) {
          const keepPrompt = promptPanel
            && (item.openAction === "starter" || el === promptPanel || Boolean(promptPanel.contains?.(el)));
          if (!keepPrompt) restorePrompts();
          framed = el;
          // The agent card may be folded or hidden via externalToggle; open it for this step only.
          if (el.matches?.(".start-panel")) expandStartPanel(el);
          if (!el.closest?.(".wb-container")) el.scrollIntoView?.({ block: "start" });
        }
        return el;
      }
      if (fallbackReady) {
        const host = document.querySelector(".workspace-view-host");
        if (host) return host;
      }
      return null;
    }
    const content = document.querySelector(".workspace-view-host");
    if (content?.children.length) return content;
    if (content && fallbackReady) return content;
    return null;
  }

  function restorePrompts() {
    if (promptPanel?.isConnected) {
      promptPanel.classList.toggle("collapsed", promptWasCollapsed);
      promptPanel.hidden = promptWasHidden;
    }
    promptPanel = null;
    promptWasHidden = false;
    framed = null;
  }

  function tick() {
    if (!root) return;
    if (isSuppressed()) {
      suppressForPhase1();
      return;
    }
    const target = visibleTarget();
    next.disabled = !target;
    if (openTabBtn) {
      openTabBtn.hidden = Boolean(target);
      openTabBtn.className = target ? "btn ghost" : "btn primary";
    }
    feedback.hidden = Boolean(target);
    feedback.textContent = target ? "" : t("tour.return_hint");
    const openModal = activeModalOverlay();
    const obscuredByModal = Boolean(openModal && (!target || !openModal.contains?.(target)));
    spotlight.hidden = !target || obscuredByModal;
    if (spotlightTag) spotlightTag.hidden = !target || obscuredByModal;
    if (!target || obscuredByModal) return;
    const vw = typeof innerWidth === "number" ? innerWidth : 1280;
    const vh = typeof innerHeight === "number" ? innerHeight : 800;
    const r = target.getBoundingClientRect();
    const top = Math.max(58, r.top), left = Math.max(6, r.left);
    const width = Math.max(0, Math.min(vw - 6, r.right) - left);
    const height = Math.max(0, Math.min(vh - 6, r.bottom) - top);
    Object.assign(spotlight.style, {
      left: `${left}px`, top: `${top}px`,
      width: `${width}px`,
      height: `${height}px`,
    });
    const isWorkbenchContainer = Boolean(target.matches?.(".wb-container") || target.closest?.(".wb-container"));
    const isRightSidebar = isWorkbenchContainer && (
      target.matches?.(".wb-container.right")
      || Boolean(target.closest?.(".wb-container.right"))
      || (left > vw * 0.55 && left + width >= vw - 24)
    );
    const isLeftSidebar = isWorkbenchContainer && !isRightSidebar && (
      target.matches?.(".wb-container.left")
      || Boolean(target.closest?.(".wb-container.left"))
      || (left < 100 && width < vw * 0.55)
    );
    if (coach) {
      if (isRightSidebar && left >= 420) {
        coach.style.right = `${Math.max(18, Math.round(vw - left + 16))}px`;
      } else {
        coach.style.right = "";
      }
    }
    if (spotlightTag) {
      let tagTop = top >= 92 ? top - 34 : top + 8;
      let tagLeft = Math.min(Math.max(10, left), Math.max(10, vw - 260));
      if (top < 92 && isLeftSidebar && left + width + 180 < vw) {
        tagLeft = Math.round(left + width + 10);
      } else if (top < 92 && isRightSidebar && left >= 180) {
        const tagW = spotlightTag.offsetWidth || 140;
        tagLeft = Math.max(10, Math.round(left - 10 - tagW));
      } else if (top < 92) {
        tagLeft = Math.min(Math.max(10, left + 8), Math.max(10, vw - 260));
      }
      Object.assign(spotlightTag.style, {
        left: `${tagLeft}px`,
        top: `${tagTop}px`,
      });
    }
  }

  function readTips(keyName) {
    if (!hasKey(keyName)) return [];
    return String(t(keyName) || "")
      .split("|")
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function renderStep() {
    restorePrompts();
    stepStartedAt = Date.now();
    const mode = activeMode();
    const steps = currentSteps();
    step = Math.max(0, Math.min(steps.length - 1, step));
    const item = steps[step];
    if (!activeSequence) {
      save("paused");
      if (item.workspace === "execute") {
        if (leftWasOpenBeforeExecute === null && typeof ctx.isWorkbenchContainerVisible === "function") {
          leftWasOpenBeforeExecute = Boolean(ctx.isWorkbenchContainerVisible("left"));
        }
      } else {
        restoreExecuteSidebar();
      }
    }
    openStepTarget(item);
    root.dataset.step = item.id;
    root.dataset.uiMode = mode;
    if (activeSequence) root.dataset.sequence = activeSequence.id;
    else delete root.dataset.sequence;

    const isLocalMachine = remoteAccessOffered({
      local: ctx.S.session?.local,
      hostname: typeof window !== "undefined" ? window.location?.hostname : "",
    });
    let titleKey, badgeKey, bodyKey, tipsKey, pillText, finishKey;
    if (activeSequence) {
      const keys = checklistTourStepKeys(activeSequence.id, item.id);
      titleKey = keys.titleKey;
      badgeKey = keys.badgeKey;
      bodyKey = keys.bodyKey;
      tipsKey = keys.tipsKey;
      const stepTitleKey = `home.start.${activeSequence.id}.title`;
      pillText = hasKey(stepTitleKey) ? t(stepTitleKey) : t("home.start.title");
      finishKey = "tour.finish";
    } else {
      titleKey = `tour.loop.${item.id}.title`;
      badgeKey = `tour.loop.${item.id}.badge`;
      bodyKey = item.id === "connect_phone"
        ? (isLocalMachine ? "tour.loop.connect_phone.body_local" : (mode === "simple" ? "tour.loop.connect_phone.body_simple" : "tour.loop.connect_phone.body"))
        : `tour.loop.${item.id}.body`;
      tipsKey = `tour.loop.${item.id}.tips`;
      pillText = t(`ui_mode.badge.${mode}`);
      finishKey = guidanceFinish(ctx.S.project) === "tutorial-topic" ? "tour.finish_tutorial" : "tour.finish";
    }

    if (spotlightTag) {
      const badgeText = hasKey(badgeKey)
        ? t(badgeKey)
        : t(titleKey, { n: step + 1 });
      spotlightTag.replaceChildren(
        h("span", { class: "guidance-spot-num" }, String(step + 1)),
        h("span", null, badgeText),
      );
    }
    clear(coach);
    feedback = h("p", { class: "guidance-feedback", role: "status", "aria-live": "polite", hidden: true });
    const last = step === steps.length - 1;
    next = button(t(last ? finishKey : "tour.next"),
      "arrowRight", () => advance(), "btn primary");
    next.dataset.tourNext = "";
    next.disabled = true;
    openTabBtn = button(t("tour.open_tab"), "external", () => openStepTarget(item), "btn ghost");
    openTabBtn.hidden = true;
    const back = tool(t("tour.back"), "arrowLeft", async () => {
      if (step > 0 && (!ctx.canStartGuidance || await ctx.canStartGuidance())) { step--; renderStep(); }
    });
    back.disabled = step === 0;
    const tips = readTips(tipsKey);
    const dots = h("div", { class: "guidance-dots", "aria-hidden": "true" },
      ...steps.map((s, idx) => h("span", {
        class: `guidance-dot ${idx < step ? "is-done" : idx === step ? "is-active" : ""}`.trim(),
        dataset: { stepId: s.id },
      })));
    const coachNodes = [
      h("div", { class: "guidance-coach-head" },
        h("div", { class: "guidance-coach-meta" },
          h("span", { class: "guidance-mode-pill" }, pillText),
          h("span", { class: "guidance-step-count" }, t("tour.progress", { current: step + 1, total: steps.length }))),
        tool(t("tour.pause"), "x", () => close())),
      dots,
      h("progress", { max: steps.length, value: step + 1, "aria-label": t("tour.title") }),
      h("h2", { id: "guidance-heading" }, t(titleKey, { n: step + 1 })),
      h("p", { class: "guidance-task" }, t(bodyKey)),
    ];
    if (tips.length) {
      coachNodes.push(h("ul", { class: "guidance-tips" },
        ...tips.map((tip) => h("li", null, icon("check", "xs"), h("span", null, tip)))));
    }
    coachNodes.push(
      feedback,
      h("div", { class: "guidance-actions" }, back,
        openTabBtn,
        next));
    coach.append(...coachNodes);
    tick();
    coach.focus({ preventScroll: true });
  }

  async function advance() {
    if (ctx.canStartGuidance && !await ctx.canStartGuidance()) return;
    const steps = currentSteps();
    if (step < steps.length - 1) { step++; renderStep(); return; }
    if (activeSequence) {
      const onComplete = activeSequence.onComplete;
      close("completed", { allowInvite: false });
      try { onComplete?.(); } catch { /* ignore */ }
      return;
    }
    const onComplete = mainOnComplete;
    mainOnComplete = null;
    close("completed");
    try { onComplete?.(); } catch { /* ignore */ }
    ctx.toast(t("tour.finished"), "ok");
    const openedTutorial = guidanceFinish(ctx.S.project) === "tutorial-topic" && await openTutorialTopic();
    if (!openedTutorial) {
      if (typeof ctx.navigateWorkspace === "function") ctx.navigateWorkspace("home");
      else if (typeof ctx.navigate === "function") ctx.navigate("home");
    }
  }

  // In the tutorial project the guide ends on the tutorial as a topic graph.
  async function openTutorialTopic() {
    try {
      const data = await api.units({ tags: "tutorial:topic", limit: 10, slim: 1 });
      const topic = tutorialTopic(data?.items || data?.units || [], getLang());
      if (topic) {
        ctx.openTopic(topic.uid);
        return true;
      }
    } catch { /* the guide is complete either way */ }
    return false;
  }

  function mountOverlay() {
    previousFocus = document.activeElement;
    spotlight = h("div", { class: "guidance-spotlight", "aria-hidden": "true" });
    spotlightTag = h("div", { class: "guidance-spot-tag", "aria-hidden": "true", hidden: true });
    coach = h("section", { class: "guidance-coach", tabindex: "-1", role: "region",
      "aria-labelledby": "guidance-heading" });
    root = h("div", { class: "guidance-layer", "data-tour": "" }, spotlight, spotlightTag, coach);
    document.body.appendChild(root);
    document.addEventListener("keydown", onKey, true);
    renderStep();
    if (!root) return;
    timer = setInterval(tick, 200);
    if (typeof MutationObserver === "function" && document.body) {
      bodyObserver = new MutationObserver(() => tick());
      bodyObserver.observe(document.body, { childList: true });
    }
  }

  async function start({ restart = false, onComplete = null } = {}) {
    if (pending) return;
    if (isSuppressed()) {
      suppressForPhase1();
      return;
    }
    pending = true;
    // Leave dirty Editor buffers open until the user saves them.
    try {
      if (ctx.canStartGuidance && !await ctx.canStartGuidance()) return;
      if (isSuppressed()) {
        suppressForPhase1();
        return;
      }
      if (root) close("paused", { allowInvite: false });
      invitation?.remove();
      invitation = null;
      activeSequence = null;
      mainOnComplete = asCallback(onComplete);
      const steps = currentSteps();
      step = restart || state.status !== "paused" ? 0 : Math.min(state.step, steps.length - 1);
      mountOverlay();
    } finally { pending = false; }
  }

  async function startSequence(tourId, { onComplete = null } = {}) {
    const tour = getChecklistTour(tourId);
    if (tourId === "guide_tour" || tour?.mode === "full_tour") {
      await start({ restart: true, onComplete });
      return true;
    }
    if (!tour || !Array.isArray(tour.steps) || !tour.steps.length) return false;
    if (pending) return false;
    if (isSuppressed()) {
      suppressForPhase1();
      return false;
    }
    pending = true;
    try {
      if (ctx.canStartGuidance && !await ctx.canStartGuidance()) return false;
      if (isSuppressed()) {
        suppressForPhase1();
        return false;
      }
      if (root) close("paused", { allowInvite: false });
      invitation?.remove();
      invitation = null;
      activeSequence = {
        id: tour.id,
        steps: tour.steps,
        onComplete: asCallback(onComplete),
      };
      step = 0;
      mountOverlay();
      return true;
    } finally { pending = false; }
  }

  if (typeof window !== "undefined") {
    window.addEventListener("ark:onboarding-lock", (event) => {
      if (event?.detail?.locked || isSuppressed()) suppressForPhase1();
    });
    window.addEventListener(UI_MODE_CHANGED, () => {
      if (isSuppressed()) {
        suppressForPhase1();
        return;
      }
      if (root) {
        const steps = currentSteps();
        step = Math.max(0, Math.min(steps.length - 1, step));
        renderStep();
      } else if (invitation?.isConnected) {
        invite();
      }
    });
  }

  if (ctx.S.project && (state.status === "new" || state.status === "paused")) invite();
  return {
    start,
    startSequence,
    pause: () => close(),
    invite: () => { if (!root && (state.status === "new" || state.status === "paused")) invite(); },
    get active() { return !!root; },
    get sequence() { return activeSequence?.id || null; },
    get step() {
      const steps = currentSteps();
      return steps[Math.min(step, steps.length - 1)]?.id || "";
    },
    relocalize() { if (root) renderStep(); else if (invitation?.isConnected) invite(); },
  };
}
