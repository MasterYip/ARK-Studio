// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear } from "./dom.js";
import { t, hasKey, getLang } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import {
  guidanceStepsForMode, guidanceFinish, guidanceKey, readGuidance, saveGuidance, isPhase2Suppressed,
} from "./guidance-model.js";
import { tutorialTopic } from "./home-model.js";
import { getUiMode, UI_MODE_CHANGED } from "./ui-mode.js";
import { remoteAccessOffered } from "./remote-access-model.js";

// Unified Phase 2 interactive guide: seamlessly follows Phase 1 setup
// walkthrough (or launches on demand from Settings/Help) with a prominent
// spotlight tag, step dots, and concrete detail tips for Simple (5 steps) or
// Full/Advanced (6 steps) modes.
export function mountGuidance(ctx) {
  const key = guidanceKey(ctx.S.session?.user);
  let storage;
  try { storage = localStorage; } catch { storage = null; }
  const activeMode = () => getUiMode(ctx.S.session?.user);
  const currentSteps = () => guidanceStepsForMode(activeMode());
  let state = readGuidance(storage, key, activeMode());
  let root = null, coach = null, spotlight = null, spotlightTag = null, next = null, openTabBtn = null, feedback = null;
  let timer = null, step = 0;
  let previousFocus = null, invitation = null;
  let pending = false;
  let promptPanel = null, promptWasCollapsed = false, promptWasHidden = false, framed = null;

  const isPhase1Locked = () => Boolean(
    typeof document !== "undefined" && document.documentElement?.dataset?.onboardingLock === "1",
  );
  const isSuppressed = () => isPhase2Suppressed({
    onboardingLock: isPhase1Locked(),
    hasWalkthrough: Boolean(typeof document !== "undefined" && document.querySelector("[data-onboarding-walkthrough]")),
    hasWelcome: Boolean(typeof document !== "undefined" && document.querySelector(".welcome-layer")),
  });

  const save = (status) => { state = saveGuidance(storage, key, { status, step }, activeMode()); };
  const button = (label, symbol, action, className = "btn") => h("button", {
    type: "button", class: className, onclick: action,
  }, symbol ? icon(symbol, "sm") : null, label);
  const tool = (label, symbol, action) => h("button", {
    type: "button", class: "icon-btn", title: label, "aria-label": label, onclick: action,
  }, icon(symbol, "sm"));

  function openStepTarget(item) {
    if (item.settingsTab && typeof ctx.openSettingsAt === "function") {
      ctx.openSettingsAt(item.settingsTab);
      return;
    }
    ctx.navigateWorkspace(item.workspace);
  }

  function close(status = "paused", { allowInvite = true } = {}) {
    if (!root) return;
    save(status);
    clearInterval(timer);
    timer = null;
    document.removeEventListener("keydown", onKey, true);
    restorePrompts();
    root.remove();
    root = null;
    if (previousFocus?.isConnected) previousFocus.focus({ preventScroll: true });
    if (status === "paused" && allowInvite && !isSuppressed()) invite();
  }

  function suppressForPhase1() {
    if (invitation) {
      invitation.remove();
      invitation = null;
    }
    if (root) close("paused", { allowInvite: false });
  }

  function onKey(event) {
    if (event.key !== "Escape") return;
    event.preventDefault();
    event.stopImmediatePropagation();
    close();
  }

  function invite() {
    invitation?.remove();
    invitation = null;
    // Unified guidance: while Phase 1 setup walkthrough is active (or Welcome
    // modal is open in Full mode), never stack a second corner invitation.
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

  function queryTarget(selector) {
    if (!selector) return null;
    for (const part of String(selector).split(",")) {
      const sel = part.trim();
      if (!sel) continue;
      for (const el of document.querySelectorAll(sel)) {
        if (el.matches(".start-panel")) return el;
        const r = el.getBoundingClientRect();
        if (el.offsetParent !== null || (r.width > 0 && r.height > 0)) return el;
      }
    }
    return null;
  }

  function visibleTarget() {
    const steps = currentSteps();
    const item = steps[Math.min(step, steps.length - 1)];
    if (!item) return null;
    const onSettings = ctx.S.tab === "settings" || ctx.S.workspace === "settings";
    if (item.settingsTab) {
      if (!onSettings) return null;
    } else if (ctx.S.workspace !== item.workspace) {
      return null;
    }
    if (item.target) {
      const el = queryTarget(item.target);
      if (!el) return null;
      if (el !== framed) {
        restorePrompts();
        framed = el;
        // The agent card may be folded or hidden via externalToggle; open it for this step only.
        if (el.matches(".start-panel")) {
          promptPanel = el;
          promptWasCollapsed = el.classList.contains("collapsed");
          promptWasHidden = Boolean(el.hidden);
          el.hidden = false;
          el.classList.remove("collapsed");
        }
        el.scrollIntoView({ block: "start" });
      }
      return el;
    }
    const content = document.querySelector(".workspace-view-host");
    if (!content?.children.length) return null;
    return content;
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
    spotlight.hidden = !target;
    if (spotlightTag) spotlightTag.hidden = !target;
    if (!target) return;
    const r = target.getBoundingClientRect();
    const top = Math.max(58, r.top), left = Math.max(6, r.left);
    const width = Math.max(0, Math.min(innerWidth - 6, r.right) - left);
    const height = Math.max(0, Math.min(innerHeight - 6, r.bottom) - top);
    Object.assign(spotlight.style, {
      left: `${left}px`, top: `${top}px`,
      width: `${width}px`,
      height: `${height}px`,
    });
    if (spotlightTag) {
      const tagTop = top >= 92 ? top - 34 : top + 8;
      Object.assign(spotlightTag.style, {
        left: `${Math.min(Math.max(10, left), Math.max(10, innerWidth - 260))}px`,
        top: `${tagTop}px`,
      });
    }
  }

  function stepTips(id) {
    const keyName = `tour.loop.${id}.tips`;
    if (!hasKey(keyName)) return [];
    return String(t(keyName) || "")
      .split("|")
      .map((s) => s.trim())
      .filter(Boolean);
  }

  function renderStep() {
    restorePrompts();
    const mode = activeMode();
    const steps = guidanceStepsForMode(mode);
    step = Math.max(0, Math.min(steps.length - 1, step));
    const item = steps[step];
    save("paused");
    openStepTarget(item);
    root.dataset.step = item.id;
    root.dataset.uiMode = mode;
    if (spotlightTag) {
      const badgeKey = `tour.loop.${item.id}.badge`;
      const badgeText = hasKey(badgeKey)
        ? t(badgeKey)
        : t(`tour.loop.${item.id}.title`, { n: step + 1 });
      spotlightTag.replaceChildren(
        h("span", { class: "guidance-spot-num" }, String(step + 1)),
        h("span", null, badgeText),
      );
    }
    clear(coach);
    feedback = h("p", { class: "guidance-feedback", role: "status", "aria-live": "polite", hidden: true });
    const last = step === steps.length - 1;
    const finish = guidanceFinish(ctx.S.project) === "tutorial-topic" ? "tour.finish_tutorial" : "tour.finish";
    next = button(t(last ? finish : "tour.next"),
      "arrowRight", () => advance(), "btn primary");
    next.dataset.tourNext = "";
    next.disabled = true;
    openTabBtn = button(t("tour.open_tab"), "external", () => openStepTarget(item), "btn ghost");
    openTabBtn.hidden = true;
    const back = tool(t("tour.back"), "arrowLeft", async () => {
      if (step > 0 && (!ctx.canStartGuidance || await ctx.canStartGuidance())) { step--; renderStep(); }
    });
    back.disabled = step === 0;
    const isLocalMachine = remoteAccessOffered({
      local: ctx.S.session?.local,
      hostname: typeof window !== "undefined" ? window.location?.hostname : "",
    });
    const bodyKey = item.id === "connect_phone"
      ? (isLocalMachine ? "tour.loop.connect_phone.body_local" : (mode === "simple" ? "tour.loop.connect_phone.body_simple" : "tour.loop.connect_phone.body"))
      : `tour.loop.${item.id}.body`;
    const tips = stepTips(item.id);
    const dots = h("div", { class: "guidance-dots", "aria-hidden": "true" },
      ...steps.map((s, idx) => h("span", {
        class: `guidance-dot ${idx < step ? "is-done" : idx === step ? "is-active" : ""}`.trim(),
        dataset: { stepId: s.id },
      })));
    const coachNodes = [
      h("div", { class: "guidance-coach-head" },
        h("div", { class: "guidance-coach-meta" },
          h("span", { class: "guidance-mode-pill" }, t(`ui_mode.badge.${mode}`)),
          h("span", { class: "guidance-step-count" }, t("tour.progress", { current: step + 1, total: steps.length }))),
        tool(t("tour.pause"), "x", () => close())),
      dots,
      h("progress", { max: steps.length, value: step + 1, "aria-label": t("tour.title") }),
      h("h2", { id: "guidance-heading" }, t(`tour.loop.${item.id}.title`, { n: step + 1 })),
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
    if (step < steps.length - 1) { step++; renderStep(); }
    else {
      close("completed");
      ctx.toast(t("tour.finished"), "ok");
      const openedTutorial = guidanceFinish(ctx.S.project) === "tutorial-topic" && await openTutorialTopic();
      if (!openedTutorial) {
        if (typeof ctx.navigateWorkspace === "function") ctx.navigateWorkspace("home");
        else if (typeof ctx.navigate === "function") ctx.navigate("home");
      }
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

  async function start({ restart = false } = {}) {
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
      const steps = currentSteps();
      step = restart || state.status !== "paused" ? 0 : Math.min(state.step, steps.length - 1);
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
    pause: () => close(),
    invite: () => { if (!root && (state.status === "new" || state.status === "paused")) invite(); },
    get active() { return !!root; },
    get step() {
      const steps = currentSteps();
      return steps[Math.min(step, steps.length - 1)]?.id || "";
    },
    relocalize() { if (root) renderStep(); else if (invitation?.isConnected) invite(); },
  };
}
