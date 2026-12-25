// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Phase 1 of the Unified Guidance System (T-0427):
// Zero-fork, VSCode-Walkthrough-style single-path setup panel for Simple Mode.
// Linear sequence:
//   Step 0: Language (ZH / EN)  -> only when not yet chosen
//   Step 1: Configure ARK       -> direct highlighted Copy Prompt (shared token) + live status
//   Step 2: Create project      -> new project or container for an existing third-party repo
//   Step 3: Setup project       -> direct highlighted Copy Prompt (shared token) -> one-click Approve
//   Step 4: Start research team -> direct highlighted Copy Prompt (shared token) -> unlock Simple Home + Phase 2 Tour
import { h, clear } from "../dom.js";
import { t, getLang, setLang, ensureLang, hasChosenLang } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { toast } from "../components.js";
import { BUILTIN_PROMPTS, arkConfigEntry } from "../starter-prompts.js";
import { orderedRows } from "../setup-health-model.js";
import { needsConfirm } from "../setup-review-model.js";
import { openSetupReview } from "./setup-resources.js";
import { copyOnboardingPrompt } from "./agent-tokens.js";
import { entryPromptText, loadSetupState, loadComposedRules } from "./onboarding.js";
import { newArkSessionId } from "../session-context-model.js";
import {
  PHASE1_STEPS,
  computeOnboardingFlow,
  enterDemoPreviewPatch,
  exitDemoPreviewPatch,
  readOnboardingRecord,
  saveOnboardingRecord,
} from "../onboarding-flow-model.js";
import { guidanceKey, readGuidance } from "../guidance-model.js";
import { getUiMode, setUiMode } from "../ui-mode.js";
import { createOnboardingShowcase } from "./onboarding-showcase.js";
import { renderOnboardingChoosePathCard, renderOnboardingQuickStartCard } from "./onboarding-quick-start.js";

const POLL_MS = 5000;

export function restartOnboardingWalkthrough(ctx) {
  const user = ctx.S?.session?.user || "local";
  try {
    saveOnboardingRecord(localStorage, user, {
      completedAt: null,
      skippedArkAt: null,
      projectPickedId: null,
      onboardingPath: "choose",
      demoPreview: false,
      demoPreviewSince: null,
      demoReturnStep: null,
      tourPending: false,
      forceShow: true,
    });
  } catch { /* ignore */ }
  if (ctx.S) {
    ctx.S._onboardingArkStatus = undefined;
    ctx.S._onboardingSetupState = undefined;
  }
  setDemoPreviewAttr(false);
  setUiMode("simple", user);
  ctx.navigateWorkspace?.("home");
}

export function setOnboardingLockAttr(locked) {
  const next = Boolean(locked);
  if (typeof document !== "undefined" && document.documentElement) {
    const prev = document.documentElement.dataset.onboardingLock === "1";
    if (next) document.documentElement.dataset.onboardingLock = "1";
    else delete document.documentElement.dataset.onboardingLock;
    if (prev !== next && typeof window !== "undefined" && typeof window.dispatchEvent === "function") {
      window.dispatchEvent(new CustomEvent("ark:onboarding-lock", { detail: { locked: next } }));
    }
  }
}

export function setDemoPreviewAttr(active) {
  const next = Boolean(active);
  if (typeof document !== "undefined" && document.documentElement) {
    const prev = document.documentElement.dataset.onboardingDemoPreview === "1";
    if (next) document.documentElement.dataset.onboardingDemoPreview = "1";
    else delete document.documentElement.dataset.onboardingDemoPreview;
    if (prev !== next && typeof window !== "undefined" && typeof window.dispatchEvent === "function") {
      window.dispatchEvent(new CustomEvent("ark:demo-preview-change", { detail: { active: next } }));
    }
  }
}

/**
 * Exits read-only Demo preview and restores the Phase 1 walkthrough lock on Home.
 */
export function returnToOnboardingWalkthrough(ctx) {
  const user = ctx?.S?.session?.user || "local";
  const storage = getStorage();
  const current = readOnboardingRecord(storage, user);
  try {
    saveOnboardingRecord(storage, user, exitDemoPreviewPatch(current));
  } catch { /* ignore */ }
  setDemoPreviewAttr(false);
  setOnboardingLockAttr(true);
  setUiMode("simple", user);
  const wasHome = ctx?.S?.tab === "overview" || ctx?.S?.tab === "home";
  ctx?.navigateWorkspace?.("home");
  ctx?.renderTopbar?.();
  if (typeof ctx?.renderRoute === "function") {
    ctx.renderRoute();
  } else if (wasHome || !ctx?.S?.tab || typeof ctx?.navigateWorkspace !== "function") {
    ctx?.refresh?.();
  }
}

function getStorage() {
  try { return localStorage; } catch { return null; }
}

function findBuiltinPrompt(id) {
  return BUILTIN_PROMPTS.find((p) => p.id === id) || null;
}

/**
 * Computes whether Phase 1 walkthrough should lock Simple Home right now,
 * using cached/known state on ctx.S.
 */
export function currentOnboardingFlow(ctx, { arkStatus = undefined, setupState = undefined, viewStep = null } = {}) {
  const S = ctx.S || {};
  const user = S.session?.user || "local";
  const storage = getStorage();
  const resolvedArk = arkStatus !== undefined ? arkStatus : S._onboardingArkStatus;
  const resolvedSetup = setupState !== undefined ? setupState : S._onboardingSetupState;
  const agents = S.overview?.agents;
  const agentConnected = Boolean(agents?.first_at || (Array.isArray(agents?.recent) && agents.recent.length > 0));
  const uiMode = getUiMode(user, storage);
  const guidance = readGuidance(storage, guidanceKey(user), uiMode);
  return computeOnboardingFlow({
    uiMode,
    langChosen: hasChosenLang(storage),
    arkStatus: resolvedArk,
    project: S.project || null,
    projects: S.projects || [],
    stats: S.stats || null,
    setupState: resolvedSetup || null,
    needsSetupConfirm: Boolean(resolvedSetup && needsConfirm(resolvedSetup)),
    agentConnected,
    record: readOnboardingRecord(storage, user),
    profile: S.profile || null,
    guidanceStatus: guidance?.status || null,
    viewStep,
  });
}

/**
 * Renders the Phase 1 Unified Onboarding Walkthrough inside Simple Home.
 * Calls `onUnlock({ startTour })` as soon as Phase 1 finishes so Overview
 * renders the standard Simple Home and hands off seamlessly to Phase 2 Tour.
 */
export function renderOnboardingWalkthrough(ctx, { onUnlock = null } = {}) {
  const S = ctx.S || {};
  const user = S.session?.user || "local";
  const storage = getStorage();
  const root = h("section", {
    class: "page onboard-wt-page",
    "data-onboarding-walkthrough": "1",
    "aria-label": t("onboard.wt.aria"),
  });

  let destroyed = false, pollTimer = 0, busy = false, viewingStep = null, quickStartState = {};
  let copiedSteps = new Set(), unlockHandler = onUnlock, setupFetch = null;
  let splitPanel = null, leftSlot = null, showcaseEl = null, currentStepCard = null;

  const choosePath = (path) => { stopPolling(); viewingStep = null; saveOnboardingRecord(storage, user, { onboardingPath: path }); render(); };
  const cleanupShowcase = () => { (showcaseEl || root.querySelector?.("[data-wt-showcase]"))?.__cleanupShowcase?.(); showcaseEl = splitPanel = leftSlot = currentStepCard = null; };
  const goToStep = (targetStep, autoStep = null) => { stopPolling(); viewingStep = !targetStep || (autoStep && targetStep === autoStep) ? null : targetStep; render(); };

  const backButton = (flow) => {
    if (!flow.canGoBack) return null;
    const toChoice = flow.prevStep === "language";
    return h("button", { class: "btn ghost sm onboard-wt-back-btn", type: "button", "data-wt-back": toChoice ? "choose_mode" : flow.prevStep, onclick: () => (toChoice ? choosePath("choose") : goToStep(flow.prevStep, flow.autoStep)) }, icon("arrowLeft", "sm"), t("onboard.wt.back"));
  };
  const forwardButton = (flow) => (flow.canGoForward ? h("button", { class: "btn ghost sm onboard-wt-next-btn", type: "button", "data-wt-next": flow.nextStep, onclick: () => goToStep(flow.nextStep, flow.autoStep) }, t("onboard.wt.next"), icon("arrowRight", "sm")) : null);

  const stopPolling = () => { if (pollTimer) { clearInterval(pollTimer); pollTimer = 0; } };
  const startPolling = (fn) => {
    stopPolling();
    pollTimer = setInterval(() => {
      if (destroyed || !root.isConnected) { stopPolling(); return; }
      if (typeof document !== "undefined" && document.hidden) return;
      fn();
    }, POLL_MS);
  };

  const applyLanguageChoice = async (lang, { advance = false } = {}) => {
    await ensureLang(lang);
    setLang(lang);
    if (advance) viewingStep = null;
    if (typeof ctx.changeLanguage === "function") { await ctx.changeLanguage(lang); return; }
    window.dispatchEvent(new CustomEvent("ark:lang-loaded", { detail: { lang } }));
    render();
    showcaseEl?.__relocalizeShowcase?.();
  };

  const fetchArkStatus = async () => {
    try { S._onboardingArkStatus = await api.setupStatus(); } catch { S._onboardingArkStatus = null; }
    if (!destroyed && root.isConnected) render();
  };

  const fetchProjectSetup = () => {
    const pid = S.project?.id;
    if (!pid || S.project.demo) return Promise.resolve();
    if (setupFetch?.pid === pid) return setupFetch.promise;
    const req = { pid, promise: null };
    setupFetch = req;
    req.promise = (async () => {
      try {
        const next = await loadSetupState();
        if (S.project?.id === pid) S._onboardingSetupState = next;
      } catch {
        if (S.project?.id === pid) S._onboardingSetupState = null;
      } finally {
        if (setupFetch === req) setupFetch = null;
      }
      if (!destroyed && root.isConnected && S.project?.id === pid) render();
    })();
    return req.promise;
  };

  const finishOnboarding = ({ startTour = true, openSession = false } = {}) => {
    stopPolling();
    cleanupShowcase();
    destroyed = true;
    saveOnboardingRecord(storage, user, {
      completedAt: new Date().toISOString(),
      accountId: S.profile?.id || null,
      demoPreview: false,
      demoPreviewSince: null,
      forceShow: false,
      tourPending: Boolean(startTour),
    });
    setDemoPreviewAttr(false);
    setOnboardingLockAttr(false);
    if (typeof unlockHandler === "function") {
      unlockHandler({ startTour });
    } else {
      ctx.renderTopbar?.();
      ctx.refresh?.();
    }
    if (openSession) {
      setTimeout(() => {
        if (typeof ctx.openSessionSidebar === "function") ctx.openSessionSidebar();
        else ctx.navigateWorkspace?.("execute", "sessions");
      }, 120);
    }
  };

  const findDemoProject = () => (S.projects || []).find((p) => p?.demo || p?.id === "ark-demo") || null;

  const tryDemoButton = (flow) => {
    const demoProj = findDemoProject();
    if (!demoProj) return null;
    return h("button", {
      class: "btn ghost onboard-wt-demo-btn",
      type: "button",
      "data-wt-try-demo": "1",
      onclick: async () => {
        if (busy) return;
        busy = true;
        stopPolling();
        cleanupShowcase();
        destroyed = true;
        try {
          saveOnboardingRecord(storage, user, enterDemoPreviewPatch(flow.step, { accountId: S.profile?.id || null }));
          setOnboardingLockAttr(false);
          setDemoPreviewAttr(true);
          const alreadyOnDemo = Boolean(
            S.project && (S.project.id === demoProj.id || (S.project.demo && demoProj.demo)),
          );
          if (!alreadyOnDemo && typeof ctx.switchProject === "function") {
            await ctx.switchProject(demoProj);
            ctx.renderTopbar?.();
          } else {
            unlockHandler?.({ startTour: false, demoPreview: true });
            ctx.renderTopbar?.();
          }
        } finally {
          busy = false;
        }
      },
    }, icon("eye", "sm"), t("onboard.wt.try_demo"));
  };

  const stepKicker = (flow, fallbackCurrent) => h("span", { class: "onboard-wt-kicker" }, t("onboard.wt.kicker", {
    current: flow.visibleStepNumber || fallbackCurrent,
    total: flow.visibleStepTotal || PHASE1_STEPS.length,
  }));

  const renderPasteCallout = ({ copied = false, ready = false, readyTitle = "", readyBody = "", note = "" } = {}) => {
    if (ready) {
      return h("div", { class: "onboard-wt-callout is-ready", "data-wt-callout": "ready" },
        h("div", { class: "onboard-wt-callout-main" },
          h("span", { class: "onboard-wt-callout-ic" }, icon("check", "sm")),
          h("strong", { class: "onboard-wt-callout-title" }, readyTitle)),
        readyBody ? h("p", { class: "onboard-wt-callout-sub" }, readyBody) : null);
    }
    if (copied) {
      return h("div", { class: "onboard-wt-callout is-copied", role: "status", "aria-live": "polite", "data-wt-callout": "copied" },
        h("div", { class: "onboard-wt-callout-main" },
          h("span", { class: "onboard-wt-callout-ic" }, icon("sparkles", "sm")),
          h("strong", { class: "onboard-wt-callout-title" }, t("onboard.wt.copied_now_paste"))),
        h("p", { class: "onboard-wt-callout-sub" }, t("onboard.wt.copied_auto_wait")));
    }
    return h("div", { class: "onboard-wt-callout", "data-wt-callout": "single" },
      h("div", { class: "onboard-wt-callout-main" },
        h("span", { class: "onboard-wt-callout-ic" }, icon("copy", "sm")),
        h("strong", { class: "onboard-wt-callout-title" }, t("onboard.wt.paste_single"))),
      h("p", { class: "onboard-wt-callout-sub" }, note || t("onboard.wt.paste_single_sub")));
  };

  const renderProgressBar = (flow) => {
    const labels = {
      ark_config: t("onboard.wt.step.ark_config"),
      create_project: t("onboard.wt.step.create_project"),
      setup_project: t("onboard.wt.step.setup_project"),
      start_team: t("onboard.wt.step.start_team"),
    };
    const list = flow.visibleSteps?.length ? flow.visibleSteps : flow.steps;
    return h("ol", {
      class: "onboard-wt-steps",
      style: `--wt-steps:${list.length}`,
      "aria-label": t("onboard.wt.progress_aria"),
    },
      ...list.map((s, idx) => {
        const label = labels[s.id] || s.id;
        const cls = `onboard-wt-step ${s.done ? "is-done" : ""} ${s.active ? "is-active" : ""} ${s.waiting ? "is-waiting" : ""} ${s.reachable ? "is-clickable" : ""}`.trim();
        const inner = [
          h("span", { class: "onboard-wt-num" }, s.done ? icon("check", "xs") : String(idx + 1)),
          h("span", { class: "onboard-wt-label" }, label),
        ];
        if (s.reachable) {
          return h("li", { class: "onboard-wt-step-item" },
            h("button", {
              class: cls,
              type: "button",
              "data-wt-step": s.id,
              title: t("onboard.wt.step.jump_title", { label }),
              onclick: () => goToStep(s.id, flow.autoStep),
            }, ...inner));
        }
        return h("li", {
          class: cls,
          "data-wt-step": s.id,
          "aria-current": s.active ? "step" : undefined,
        }, ...inner);
      }));
  };

  const langQuickToggle = () => {
    const cur = getLang();
    const next = cur === "zh" ? "en" : "zh";
    return h("button", {
      class: "btn ghost sm onboard-wt-lang-btn",
      type: "button",
      "data-wt-lang-toggle": next,
      onclick: () => applyLanguageChoice(next),
    }, cur === "zh" ? "English" : "中文"); // i18n-ignore: native language switcher label
  };

  const renderStep0Language = (flow) => h("div", { class: "onboard-wt-card onboard-wt-lang-card", "data-wt-stage": "language" },
    h("div", { class: "onboard-wt-head-row" },
      h("div", { class: "onboard-wt-badge" }, icon("sparkles", "xs"), "ARK Studio"),
      flow?.canGoForward ? forwardButton(flow) : null),
    h("h1", { class: "onboard-wt-title" }, "选择语言 / Choose your language"), // i18n-ignore: bilingual language chooser heading
    h("div", { class: "onboard-wt-lang-grid" },
      h("button", {
        class: "onboard-wt-lang-choice primary",
        type: "button",
        "data-wt-choose-lang": "zh",
        onclick: () => applyLanguageChoice("zh", { advance: true }),
      },
        h("strong", null, "简体中文"),
        h("span", { class: "muted" }, "中文界面与提示词")),
      h("button", {
        class: "onboard-wt-lang-choice",
        type: "button",
        "data-wt-choose-lang": "en",
        onclick: () => applyLanguageChoice("en", { advance: true }),
      },
        h("strong", null, "English"), // i18n-ignore: native language option label
        h("span", { class: "muted" }, "English UI & prompts")))); // i18n-ignore: native language option sublabel

  const renderStep1ArkConfig = (flow) => {
    const status = S._onboardingArkStatus;
    const rawRows = status ? orderedRows(status).filter((r) => r.id !== "project_setup") : [];
    const rows = [...rawRows.filter((r) => !r.ok), ...rawRows.filter((r) => r.ok)];
    const entry = arkConfigEntry(status?.mode || "local");
    const copied = copiedSteps.has("ark_config");

    const copyBtn = h("button", {
      class: "btn primary onboard-wt-primary-cta", type: "button", "data-wt-copy": "ark-config",
      onclick: async () => {
        const res = await copyOnboardingPrompt(
          (token) => entryPromptText(entry, S.project || {}, { token, sessionId: newArkSessionId(), user }),
          { user },
        );
        if (res?.copied) { copiedSteps.add("ark_config"); startPolling(fetchArkStatus); render(); }
      },
    }, icon("copy", "sm"), t(copied ? "onboard.wt.ark.copied_cta" : "onboard.wt.ark.copy_cta"));

    const checkBtn = h("button", {
      class: "onboard-wt-recheck-link", type: "button", "data-wt-recheck": "ark-config",
      onclick: async () => {
        checkBtn.disabled = true;
        await fetchArkStatus();
        if (checkBtn.isConnected) checkBtn.disabled = false;
      },
    }, icon("refresh", "xs"), t("onboard.wt.recheck"));

    const secondaryBtn = flow.canGoForward
      ? h("button", { class: "btn onboard-wt-skip-btn onboard-wt-next-btn", type: "button", "data-wt-next": flow.nextStep, onclick: () => goToStep(flow.nextStep, flow.autoStep) }, t("onboard.wt.next"), icon("arrowRight", "sm"))
      : h("button", {
        class: "btn onboard-wt-skip-btn", type: "button", "data-wt-skip-ark": "1", title: t("onboard.wt.ark.skip_note"),
        onclick: () => { saveOnboardingRecord(storage, user, { skippedArkAt: new Date().toISOString() }); viewingStep = null; stopPolling(); render(); },
      }, t("onboard.wt.ark.skip"));

    const checksList = flow.arkLoading
      ? h("div", { class: "onboard-wt-checks" }, h("div", { class: "onboard-wt-loading muted" }, t("onboard.wt.ark.checking")))
      : h("div", { class: "onboard-wt-checks" },
        rows.length
          ? h("ul", { class: "onboard-wt-checks-list" },
            ...rows.slice(0, 6).map((r) => h("li", { class: `onboard-wt-check ${r.ok ? "is-ok" : r.tone === "warn" ? "is-warn" : ""}`.trim() },
              h("span", { class: "onboard-wt-check-ic" }, icon(r.ok ? "check" : "alert", "xs")),
              h("span", { class: "onboard-wt-check-label" }, r.labelKey ? t(r.labelKey) : r.label),
              r.detail ? h("span", { class: "muted onboard-wt-check-detail" }, r.detail) : null)))
          : null,
        h("div", { class: "onboard-wt-checks-foot" }, checkBtn));

    return h("div", { class: "onboard-wt-card", "data-wt-stage": "ark_config" },
      h("div", { class: "onboard-wt-head-row" },
        h("div", { class: "onboard-wt-head-left" }, backButton(flow), stepKicker(flow, 1)),
        langQuickToggle()),
      renderProgressBar(flow),
      h("h1", { class: "onboard-wt-title" }, t("onboard.wt.ark.title")),
      renderPasteCallout({ copied }),
      checksList,
      h("div", { class: "onboard-wt-actions" }, copyBtn, secondaryBtn, tryDemoButton(flow)));
  };

  const renderStep2CreateProject = (flow) => {
    const nameInput = h("input", {
      class: "input",
      id: "wt-project-name",
      maxlength: "80",
      placeholder: t("onboard.wt.project.name_placeholder"),
      "aria-label": t("onboard.wt.project.name_label"),
    });
    const goalInput = h("textarea", {
      class: "textarea",
      id: "wt-project-goal",
      rows: "2",
      maxlength: "300",
      placeholder: t("onboard.wt.project.goal_placeholder"),
      "aria-label": t("onboard.wt.project.goal_label"),
    });
    const createBtn = h("button", {
      class: "btn primary onboard-wt-primary-cta",
      type: "button",
      "data-wt-create-project": "1",
    }, icon("plus", "sm"), t("onboard.wt.project.create_cta"));

    const submit = async () => {
      if (busy) return;
      const goal = goalInput.value.trim();
      const title = nameInput.value.trim() || goal.split(/[?？.。\n]/)[0].trim().slice(0, 60);
      if (!title) {
        nameInput.focus();
        toast(t("onboard.wt.project.required"), "err");
        return;
      }
      busy = true;
      createBtn.disabled = true;
      try {
        const data = await api.createProject({ name: title, description: goal, template: "blank" });
        const createdId = data?.summary?.id || null;
        if (createdId) saveOnboardingRecord(storage, user, { projectPickedId: createdId });
        S._onboardingSetupState = null;
        ctx.applyBootstrap?.(data);
        if (goal) {
          try {
            await api.createUnit({ type: "question", title: goal.slice(0, 200), status: "open" });
            ctx.applyBootstrap?.(await api.bootstrap({ fresh: true }));
          } catch { /* non-fatal */ }
        }
        toast(t("onboard.wt.project.created_ready", { name: title }), "ok");
        viewingStep = null;
        ctx.renderTopbar?.();
        if (S.project?.id && !S.project.demo) await fetchProjectSetup();
        else render();
      } catch (err) {
        toast(err?.message || String(err), "err");
      } finally {
        busy = false;
        if (createBtn.isConnected) createBtn.disabled = false;
      }
    };
    createBtn.onclick = submit;
    nameInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter") { e.preventDefault(); submit(); }
    });
    goalInput.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); submit(); }
    });

    const existingList = flow.personalProjects.length
      ? h("div", { class: "onboard-wt-existing" },
        h("span", { class: "muted" }, t("onboard.wt.project.existing_hint")),
        h("div", { class: "onboard-wt-existing-chips" },
          ...flow.personalProjects.slice(0, 4).map((p) => h("button", {
            class: "btn ghost sm",
            type: "button",
            "data-wt-switch-project": p.id,
            onclick: async () => {
              if (busy) return;
              busy = true;
              try {
                const sameProject = Boolean(p?.id && S.project?.id === p.id);
                if (p?.id) saveOnboardingRecord(storage, user, { projectPickedId: p.id });
                S._onboardingSetupState = undefined;
                viewingStep = null;
                await ctx.switchProject?.(p, { targetHash: "#/overview" });
                ctx.renderTopbar?.();
                if (!destroyed && root.isConnected) {
                  if (S.project?.id && !S.project.demo && (sameProject || S._onboardingSetupState === undefined)) await fetchProjectSetup();
                  else render();
                }
              } finally {
                busy = false;
              }
            },
          }, p.name || p.id))))
      : null;

    setTimeout(() => { if (nameInput.isConnected) nameInput.focus({ preventScroll: true }); }, 0);

    return h("div", { class: "onboard-wt-card", "data-wt-stage": "create_project" },
      h("div", { class: "onboard-wt-head-row" },
        h("div", { class: "onboard-wt-head-left" },
          backButton(flow),
          stepKicker(flow, 2)),
        langQuickToggle()),
      renderProgressBar(flow),
      h("h1", { class: "onboard-wt-title" }, t("onboard.wt.project.title")),
      h("p", { class: "onboard-wt-lead" }, t("onboard.wt.project.desc")),
      h("div", { class: "onboard-wt-form" },
        h("label", { class: "onboard-wt-field" },
          h("span", null, t("onboard.wt.project.name_label")),
          nameInput),
        h("label", { class: "onboard-wt-field" },
          h("span", null, t("onboard.wt.project.goal_label")),
          goalInput)),
      h("div", { class: "onboard-wt-actions" }, createBtn, tryDemoButton(flow), forwardButton(flow)),
      existingList);
  };

  const renderStep3SetupProject = (flow) => {
    const project = S.project || {};
    loadComposedRules(project.id || "");
    const setupEntry = findBuiltinPrompt("setup");
    const copied = copiedSteps.has("setup_project");
    const waitingApproval = flow.waitingApproval;
    const setupState = S._onboardingSetupState;

    const copySetup = async () => {
      if (!setupEntry) return;
      const res = await copyOnboardingPrompt(
        (token) => entryPromptText(setupEntry, project, { token, sessionId: newArkSessionId(), user }),
        { user },
      );
      if (res?.copied) {
        copiedSteps.add("setup_project");
        startPolling(fetchProjectSetup);
        render();
      }
    };

    const primaryAction = waitingApproval
      ? h("button", {
        class: "btn primary onboard-wt-primary-cta is-ready",
        type: "button",
        "data-wt-approve-setup": "1",
        onclick: () => openSetupReview(setupState, async () => {
          viewingStep = null;
          await fetchProjectSetup();
          render();
        }),
      }, icon("check", "sm"), t("onboard.wt.setup.approve_cta"))
      : h("button", {
        class: "btn primary onboard-wt-primary-cta",
        type: "button",
        "data-wt-copy": "setup",
        onclick: copySetup,
      }, icon("copy", "sm"), t(copied ? "onboard.wt.setup.copied_cta" : "onboard.wt.setup.copy_cta"));

    const secondaryAction = waitingApproval
      ? h("button", {
        class: "btn ghost",
        type: "button",
        "data-wt-copy": "setup-again",
        onclick: copySetup,
      }, icon("copy", "sm"), t("onboard.wt.setup.recopy_cta"))
      : h("button", {
        class: "btn ghost",
        type: "button",
        "data-wt-recheck": "setup",
        onclick: async () => {
          secondaryAction.disabled = true;
          await fetchProjectSetup();
          if (secondaryAction.isConnected) secondaryAction.disabled = false;
        },
      }, icon("refresh", "sm"), t("onboard.wt.setup.check_cta"));

    return h("div", { class: "onboard-wt-card", "data-wt-stage": "setup_project" },
      h("div", { class: "onboard-wt-head-row" },
        h("div", { class: "onboard-wt-head-left" },
          backButton(flow),
          stepKicker(flow, 3)),
        langQuickToggle()),
      renderProgressBar(flow),
      h("h1", { class: "onboard-wt-title" }, t(waitingApproval ? "onboard.wt.setup.approve_title" : "onboard.wt.setup.title", { name: project.name || "" })),
      renderPasteCallout({
        copied,
        ready: waitingApproval,
        readyTitle: t("onboard.wt.setup.draft_ready_title"),
        readyBody: t("onboard.wt.setup.draft_ready_body"),
      }),
      h("div", { class: "onboard-wt-actions" }, primaryAction, secondaryAction, tryDemoButton(flow), forwardButton(flow)),
      !waitingApproval
        ? h("p", { class: "onboard-wt-setup-hint", "data-wt-setup-hint": "1" }, t("onboard.wt.setup.prepare_hint"))
        : null,
      h("div", { class: "onboard-wt-foot is-minimal" },
        h("button", {
          class: "link muted",
          type: "button",
          "data-wt-skip-all": "1",
          onclick: () => finishOnboarding({ startTour: true }),
        }, t("onboard.wt.later_manual"))));
  };

  const renderStep4StartTeam = (flow) => {
    const project = S.project || {};
    loadComposedRules(project.id || "");
    const teamEntry = findBuiltinPrompt("team");
    const copied = copiedSteps.has("start_team");

    const copyTeamBtn = h("button", {
      class: `btn ${copied ? "ghost" : "primary onboard-wt-primary-cta"}`,
      type: "button",
      "data-wt-copy": "team",
      onclick: async () => {
        if (!teamEntry) return;
        const res = await copyOnboardingPrompt(
          (token) => entryPromptText(teamEntry, project, { token, sessionId: newArkSessionId(), user }),
          { user },
        );
        if (res?.copied) {
          copiedSteps.add("start_team");
          render();
        }
      },
    }, icon("copy", "sm"), t(copied ? "onboard.wt.team.copied_cta" : "onboard.wt.team.copy_cta"));

    const openSessionBtn = h("button", {
      class: "btn ghost",
      type: "button",
      "data-wt-open-session": "1",
      onclick: () => finishOnboarding({ startTour: false, openSession: true }),
    }, icon("terminal", "sm"), t("onboard.wt.team.open_session_cta"));

    const enterBtn = h("button", {
      class: `btn ${copied ? "primary onboard-wt-primary-cta" : "ghost"}`,
      type: "button",
      "data-wt-finish": "1",
      onclick: () => finishOnboarding({ startTour: true }),
    }, icon("arrowRight", "sm"), t("onboard.wt.team.enter_cta"));

    return h("div", { class: "onboard-wt-card", "data-wt-stage": "start_team" },
      h("div", { class: "onboard-wt-head-row" },
        h("div", { class: "onboard-wt-head-left" },
          backButton(flow),
          stepKicker(flow, 4)),
        langQuickToggle()),
      renderProgressBar(flow),
      h("h1", { class: "onboard-wt-title" }, t("onboard.wt.team.title", { name: project.name || "" })),
      renderPasteCallout({
        copied,
        ready: !copied,
        readyTitle: t("onboard.wt.team.hint_title"),
        readyBody: t("onboard.wt.team.hint_body"),
      }),
      h("div", { class: "onboard-wt-actions" }, copyTeamBtn, openSessionBtn, enterBtn));
  };

  const render = () => {
    if (destroyed) return;
    const flow = currentOnboardingFlow(ctx, { viewStep: viewingStep });
    if (!flow.locked) {
      stopPolling();
      cleanupShowcase();
      destroyed = true;
      setOnboardingLockAttr(false);
      setDemoPreviewAttr(Boolean(flow.demoPreview));
      unlockHandler?.({ startTour: flow.tourPending, demoPreview: Boolean(flow.demoPreview) });
      return;
    }
    setDemoPreviewAttr(false);
    setOnboardingLockAttr(true);
    let stepCard = null;
    if (flow.step === "language") {
      stopPolling(); stepCard = renderStep0Language(flow);
    } else if (flow.needsPathChoice) {
      stopPolling();
      stepCard = renderOnboardingChoosePathCard({
        flow, langToggle: langQuickToggle, tryDemoBtn: tryDemoButton({ ...flow, step: "choose_mode" }),
        onBackToLang: () => goToStep("language", flow.autoStep),
        onChooseQuick: () => choosePath("quick"),
        onChooseFull: () => choosePath("full"),
      });
    } else if (flow.onboardingPath === "quick") {
      stopPolling();
      stepCard = renderOnboardingQuickStartCard({
        ctx, flow, user, storage, state: quickStartState, langToggle: langQuickToggle,
        onBack: () => choosePath("choose"),
        onUpdate: () => { if (!destroyed && root.isConnected) render(); },
        onFinish: ({ startTour = true } = {}) => finishOnboarding({ startTour }),
      });
    } else if (flow.step === "ark_config") {
      stepCard = renderStep1ArkConfig(flow);
    } else if (flow.step === "create_project") {
      stopPolling(); stepCard = renderStep2CreateProject(flow);
    } else if (flow.step === "setup_project") {
      stepCard = renderStep3SetupProject(flow);
    } else {
      stopPolling(); stepCard = renderStep4StartTeam(flow);
    }
    if (!splitPanel || splitPanel.parentNode !== root) {
      clear(root);
      leftSlot = h("div", { class: "onboard-wt-left-slot", "data-wt-left-slot": "1" }, stepCard);
      showcaseEl = createOnboardingShowcase({ lang: getLang });
      splitPanel = h("div", { class: "onboard-wt-shell", "data-wt-split": "1" },
        leftSlot,
        h("div", { class: "onboard-wt-split-divider", "aria-hidden": "true" }),
        showcaseEl);
      root.appendChild(splitPanel);
    } else if (currentStepCard && currentStepCard.parentNode === leftSlot) {
      leftSlot.replaceChild(stepCard, currentStepCard);
    } else {
      clear(leftSlot);
      leftSlot.appendChild(stepCard);
    }
    currentStepCard = stepCard;
  };

  root.__refreshWalkthrough = ({ onUnlock: nextUnlock = null, relocalize = false } = {}) => {
    if (destroyed) return false;
    if (typeof nextUnlock === "function") unlockHandler = nextUnlock;
    root.setAttribute?.("aria-label", t("onboard.wt.aria"));
    if (S.project?.id && !S.project.demo && S._onboardingSetupState === undefined) fetchProjectSetup();
    render();
    if (!destroyed && relocalize) showcaseEl?.__relocalizeShowcase?.();
    return !destroyed;
  };

  // Prime backend signals in parallel when needed.
  if (S._onboardingArkStatus === undefined) fetchArkStatus();
  if (S.project?.id && !S.project.demo && S._onboardingSetupState === undefined) fetchProjectSetup();

  render();
  return root;
}
