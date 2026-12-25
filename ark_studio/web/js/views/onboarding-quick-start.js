// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Entry path choice & Quick-Start flow for Phase 1 Onboarding (T-0934):
// 1. Choose Path (`choose_mode`): lets users pick between 1-step Quick Start
//    ("直接开始体验") or the full 4-step initial ARK setup ("进行 ARK 初次使用配置").
// 2. Quick Start (`quick_start`): create/pick a project + copy a quick-start
//    prompt into any agent, then enter project home with the unified spotlight tour.
import { h } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api } from "../api.js";
import { toast } from "../components.js";
import { BUILTIN_PROMPTS } from "../starter-prompts.js";
import { copyOnboardingPrompt } from "./agent-tokens.js";
import { entryPromptText, loadComposedRules } from "./onboarding.js";
import { newArkSessionId } from "../session-context-model.js";
import { saveOnboardingRecord } from "../onboarding-flow-model.js";

function findQuickStartEntry() {
  return BUILTIN_PROMPTS.find((p) => p.id === "quick-start") || null;
}

/**
 * Renders the initial onboarding path choice card (`choose_mode`) right after
 * language selection: two clear paths (Quick Start vs Full Initial Setup) plus
 * optional Demo preview link.
 */
export function renderOnboardingChoosePathCard({
  flow = null,
  langToggle = null,
  tryDemoBtn = null,
  onBackToLang = null,
  onChooseQuick = null,
  onChooseFull = null,
} = {}) {
  const fullSteps = flow?.visibleStepTotal || 4;
  const backBtn = typeof onBackToLang === "function"
    ? h("button", {
      class: "btn ghost sm onboard-wt-back-btn",
      type: "button",
      "data-wt-back": "language",
      onclick: () => onBackToLang(),
    }, icon("arrowLeft", "sm"), t("onboard.wt.back"))
    : null;

  return h("div", { class: "onboard-wt-card onboard-choose-card", "data-wt-stage": "choose_mode" },
    h("div", { class: "onboard-wt-head-row" },
      h("div", { class: "onboard-wt-head-left" },
        backBtn,
        h("div", { class: "onboard-wt-badge" }, icon("sparkles", "xs"), "ARK Studio")),
      typeof langToggle === "function" ? langToggle() : null),
    h("h1", { class: "onboard-wt-title" }, t("onboard.wt.choose.title")),
    h("p", { class: "onboard-wt-lead" }, t("onboard.wt.choose.lead")),
    h("div", { class: "onboard-choose-grid" },
      h("button", {
        class: "onboard-choose-option is-quick",
        type: "button",
        "data-wt-choose-path": "quick",
        onclick: () => onChooseQuick?.(),
      },
        h("div", { class: "onboard-choose-opt-head" },
          h("span", { class: "onboard-choose-ic" }, icon("sparkles", "sm")),
          h("strong", { class: "onboard-choose-opt-title" }, t("onboard.wt.choose.quick_title")),
          h("span", { class: "onboard-choose-pill" }, t("onboard.wt.choose.quick_badge"))),
        h("p", { class: "onboard-choose-opt-desc" }, t("onboard.wt.choose.quick_desc"))),
      h("button", {
        class: "onboard-choose-option is-full",
        type: "button",
        "data-wt-choose-path": "full",
        onclick: () => onChooseFull?.(),
      },
        h("div", { class: "onboard-choose-opt-head" },
          h("span", { class: "onboard-choose-ic" }, icon("settings", "sm")),
          h("strong", { class: "onboard-choose-opt-title" }, t("onboard.wt.choose.full_title")),
          h("span", { class: "onboard-choose-pill" }, t("onboard.wt.choose.full_badge", { count: fullSteps }))),
        h("p", { class: "onboard-choose-opt-desc" }, t("onboard.wt.choose.full_desc")))),
    tryDemoBtn
      ? h("div", { class: "onboard-wt-foot is-minimal onboard-choose-foot" }, tryDemoBtn)
      : null);
}

/**
 * Renders the streamlined Quick-Start panel inside the walkthrough card slot:
 *   1. Create a blank project (with sensible editable default) or pick an existing one.
 *   2. One-click Copy Quick-Start Prompt (mints/reuses personal token) + Enter project home
 *      (which automatically launches the unified Phase 2 spotlight tour).
 */
export function renderOnboardingQuickStartCard({
  ctx,
  flow,
  user = "local",
  storage = null,
  state = {},
  langToggle = null,
  onBack = null,
  onUpdate = null,
  onFinish = null,
} = {}) {
  const S = ctx?.S || {};
  const activeProject = state.project
    || (flow?.projectReady && S.project && !S.project.demo ? S.project : null);
  const projectReady = Boolean(activeProject && !activeProject.demo && !state.creatingAnother);
  const personalProjects = Array.isArray(flow?.personalProjects)
    ? flow.personalProjects
    : (S.projects || []).filter((p) => p && !p.demo && !p.archived);

  let busy = false;

  const backBtn = h("button", {
    class: "btn ghost sm onboard-wt-back-btn",
    type: "button",
    "data-wt-qs-back": "1",
    onclick: () => onBack?.(),
  }, icon("arrowLeft", "sm"), t("onboard.wt.qs.back_cta"));

  // ---- Step 1: Create or pick a project ----
  const defaultName = state.draftName ?? t("onboard.wt.qs.default_project_name");
  const nameInput = h("input", {
    class: "input",
    id: "wt-qs-project-name",
    maxlength: "80",
    value: defaultName,
    placeholder: t("onboard.wt.project.name_placeholder"),
    "aria-label": t("onboard.wt.project.name_label"),
    "data-wt-qs-name": "1",
    oninput: () => { state.draftName = nameInput.value; },
  });

  const createBtn = h("button", {
    class: "btn primary onboard-wt-primary-cta",
    type: "button",
    "data-wt-qs-create": "1",
  }, icon("plus", "sm"), t("onboard.wt.qs.create_cta"));

  const createProject = async () => {
    if (busy) return;
    const name = nameInput.value.trim() || t("onboard.wt.qs.default_project_name");
    busy = true;
    createBtn.disabled = true;
    try {
      const data = await api.createProject({ name, description: "", template: "blank" });
      const created = data?.summary || data?.project || { id: data?.id || "", name, demo: false };
      if (created?.id) saveOnboardingRecord(storage, user, { projectPickedId: created.id });
      S._onboardingSetupState = null;
      ctx.applyBootstrap?.(data);
      ctx.renderTopbar?.();
      state.project = S.project && !S.project.demo ? S.project : created;
      state.creatingAnother = false;
      state.copied = false;
      toast(t("onboard.wt.project.created_ready", { name }), "ok");
      onUpdate?.();
    } catch (err) {
      toast(err?.message || String(err), "err");
    } finally {
      busy = false;
      if (createBtn.isConnected) createBtn.disabled = false;
    }
  };
  createBtn.onclick = createProject;
  nameInput.addEventListener("keydown", (e) => {
    if (e.key === "Enter") { e.preventDefault(); createProject(); }
  });

  const existingRow = personalProjects.length
    ? h("div", { class: "onboard-qs-existing" },
      h("span", { class: "muted" }, t("onboard.wt.qs.existing_hint")),
      h("div", { class: "onboard-wt-existing-chips" },
        ...personalProjects.slice(0, 4).map((p) => h("button", {
          class: "btn ghost sm",
          type: "button",
          "data-wt-qs-use-project": p.id,
          onclick: async () => {
            if (busy) return;
            busy = true;
            try {
              if (p?.id) saveOnboardingRecord(storage, user, { projectPickedId: p.id });
              S._onboardingSetupState = undefined;
              await ctx.switchProject?.(p, { targetHash: "#/overview" });
              ctx.renderTopbar?.();
              state.project = p;
              state.creatingAnother = false;
              state.copied = false;
              onUpdate?.();
            } catch (err) {
              toast(err?.message || String(err), "err");
            } finally {
              busy = false;
            }
          },
        }, p.name || p.id))))
    : null;

  const stepACard = projectReady
    ? h("div", { class: "onboard-qs-step is-done", "data-wt-qs-step": "project", "data-wt-qs-project-ready": "1" },
      h("div", { class: "onboard-qs-step-head" },
        h("span", { class: "onboard-qs-num is-done" }, icon("check", "xs")),
        h("div", { class: "onboard-qs-step-title-wrap" },
          h("strong", { class: "onboard-qs-step-title" }, t("onboard.wt.qs.step1_done", { name: activeProject.name || activeProject.id }))),
        h("button", {
          class: "btn ghost xs",
          type: "button",
          "data-wt-qs-change-project": "1",
          onclick: () => {
            state.creatingAnother = true;
            onUpdate?.();
          },
        }, t("onboard.wt.qs.new_another"))))
    : h("div", { class: "onboard-qs-step is-active", "data-wt-qs-step": "project" },
      h("div", { class: "onboard-qs-step-head" },
        h("span", { class: "onboard-qs-num" }, "1"),
        h("strong", { class: "onboard-qs-step-title" }, t("onboard.wt.qs.step1_title"))),
      h("div", { class: "onboard-qs-form-row" }, nameInput, createBtn),
      existingRow);

  // ---- Step 2: Copy Quick-Start Prompt & Enter Project Home (with unified spotlight tour) ----
  if (projectReady && activeProject?.id) loadComposedRules(activeProject.id);
  const copied = Boolean(state.copied);
  const copyBtn = h("button", {
    class: `btn ${projectReady && !copied ? "primary onboard-wt-primary-cta" : "ghost"}`,
    type: "button",
    disabled: !projectReady,
    "data-wt-qs-copy": "1",
    onclick: async () => {
      if (!projectReady) return;
      const entry = findQuickStartEntry();
      if (!entry) return;
      const res = await copyOnboardingPrompt(
        (token) => entryPromptText(entry, activeProject, { token, sessionId: newArkSessionId(), user }),
        { user },
      );
      if (res?.copied) {
        state.copied = true;
        onUpdate?.();
      }
    },
  }, icon("copy", "sm"), t(copied ? "onboard.wt.qs.copied_cta" : "onboard.wt.qs.copy_cta"));

  const enterBtn = h("button", {
    class: `btn ${copied ? "primary onboard-wt-primary-cta" : "ghost"}`,
    type: "button",
    disabled: !projectReady,
    "data-wt-qs-enter": "1",
    onclick: () => {
      if (!projectReady) return;
      onFinish?.({ startTour: true });
    },
  }, icon("arrowRight", "sm"), t("onboard.wt.qs.enter_cta"));

  const stepBCard = h("div", {
    class: `onboard-qs-step ${projectReady ? "is-active" : "is-pending"} ${copied ? "is-copied" : ""}`.trim(),
    "data-wt-qs-step": "prompt",
  },
  h("div", { class: "onboard-qs-step-head" },
    h("span", { class: `onboard-qs-num ${copied ? "is-done" : ""}`.trim() }, copied ? icon("check", "xs") : "2"),
    h("strong", { class: "onboard-qs-step-title" }, t("onboard.wt.qs.step2_title"))),
  h("p", { class: "onboard-qs-step-desc" }, t(copied ? "onboard.wt.qs.copied_hint" : "onboard.wt.qs.step2_desc")),
  h("div", { class: "onboard-wt-actions" }, copyBtn, enterBtn));

  if (!projectReady) {
    setTimeout(() => { if (nameInput.isConnected) nameInput.focus({ preventScroll: true }); }, 0);
  }

  return h("div", { class: "onboard-wt-card onboard-qs-card", "data-wt-stage": "quick_start" },
    h("div", { class: "onboard-wt-head-row" },
      h("div", { class: "onboard-wt-head-left" },
        backBtn,
        h("span", { class: "onboard-wt-kicker onboard-qs-badge" }, icon("sparkles", "xs"), t("onboard.wt.qs.badge"))),
      typeof langToggle === "function" ? langToggle() : null),
    h("h1", { class: "onboard-wt-title" }, t("onboard.wt.qs.title")),
    h("p", { class: "onboard-wt-lead" }, t("onboard.wt.qs.lead")),
    h("div", { class: "onboard-qs-steps" }, stepACard, stepBCard),
    h("div", { class: "onboard-wt-foot is-minimal" },
      h("span", { class: "muted small" }, t("onboard.wt.qs.reopen_note"))));
}
