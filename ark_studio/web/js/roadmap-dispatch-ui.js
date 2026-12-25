// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// T-0975: Lightweight dispatch dialog for empty-roadmap "Generate roadmap with Agent",
// matching Quick Dispatch UX (existing session first, with queue/now toggle, wake on
// resting sessions, one-click default new session, and full launcher fallback).

import { h, clear } from "./dom-core.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { openModal } from "./components.js";
import { buildRoadmapGeneratePrompt, parseMapScope } from "./map-scope-ui.js";
import { revealDispatchedSession } from "./quick-dispatch.js";
import {
  dispatchModeHint,
  dispatchTargetOptions,
  handoffToast,
  isActiveSession,
  pickDefaultDispatchTarget,
} from "./task-handoff-model.js";
import { modelEfforts, modelOptions, sessionLaunchBlock } from "./session-model.js";
import {
  initialChoice,
  launchProviders,
  loadLaunchDefaults,
  providerCapabilities,
} from "./launch-dialog-model.js";
import { initialAccount } from "./model-accounts-model.js";
import { defaultSessionAccess } from "./profile.js";
import { newRequestId } from "./single-flight.js";

function defaultStorage() {
  try { return globalThis.localStorage || null; } catch { return null; }
}

function platformLabel(preset) {
  const id = preset?.id || preset?.platform || "";
  const key = `tasks.platform.${id}`;
  const translated = t(key);
  return translated === key ? (preset?.label || preset?.platform_label || id) : translated;
}

/** Extracts the branch tag (e.g. "branch:arch") when `scope` targets a research line, else "". */
export function roadmapScopeBranchTag(scope = "", prefix = "branch") {
  const parsed = parseMapScope(scope, prefix);
  return parsed.kind === "line" && parsed.tag ? parsed.tag : "";
}

/** Structured target options for roadmap generation dispatch (excludes "save only"). */
export function roadmapDispatchTargetOptions(sessions = [], tFn = t) {
  return dispatchTargetOptions(sessions, tFn).filter((opt) => opt.kind !== "none");
}

/** Picks the best default target: suggested/first existing session, else quick default new session. */
export function pickRoadmapDispatchTarget(sessions = []) {
  return pickDefaultDispatchTarget(sessions, { canQuickStart: true });
}

function parseTargetValue(value) {
  if (typeof value === "string" && value.startsWith("session:")) {
    return { kind: "session", id: value.slice(8) };
  }
  if (value === "new") return { kind: "new" };
  return { kind: "new_dialog" };
}

/**
 * Dispatches a roadmap-generation prompt directly to an existing session:
 * - active (running or waiting): `sessionSteer` with queue/now mode; retries via `continueSession`
 *   if the session ended right before submission.
 * - resting/stopped: `continueSession` to wake and resume it.
 */
export async function dispatchRoadmapPromptToSession(apiClient, { session, prompt, mode = "queue" }) {
  const id = String(session?.id || "").trim();
  const text = String(prompt || "").trim();
  if (!id || !text) throw new Error(t("graph.roadmap.dispatch_empty_prompt"));
  const title = session?.title || id;
  if (isActiveSession(session) && typeof apiClient?.sessionSteer === "function") {
    const opts = mode === "now" ? { now: true } : { queue: true };
    try {
      const res = await apiClient.sessionSteer(id, text, null, opts);
      const st = res?.steer?.status === "queued" ? "queued" : "sent";
      return { how: "steer", status: st, session: id, session_title: title };
    } catch (err) {
      const status = Number(err?.status || 0);
      if ((status === 409 || status === 400) && typeof apiClient?.continueSession === "function") {
        await apiClient.continueSession(id, text);
        return { how: "continue", status: "sent", session: id, session_title: title };
      }
      throw err;
    }
  }
  if (typeof apiClient?.continueSession !== "function") {
    throw new Error(t("error.load"));
  }
  await apiClient.continueSession(id, text);
  return { how: "continue", status: "sent", session: id, session_title: title };
}

/**
 * Starts a new session for roadmap generation using the user's remembered launch defaults
 * (provider, model, account, reasoning effort, access mode, free worktree), falling back to
 * the full launch dialog when no real agent provider is available.
 */
export async function startQuickRoadmapSession(ctx, {
  title = "",
  prompt = "",
  apiClient = api,
  storage = defaultStorage(),
  onBeforeFallback = null,
} = {}) {
  const cleanTitle = String(title || "").trim() || t("graph.roadmap.generate_session_title");
  const cleanPrompt = String(prompt || "").trim();
  const [presetData, worktreeData, meData] = await Promise.all([
    apiClient.sessionPresets().catch(() => ({})),
    apiClient.worktrees().catch(() => null),
    apiClient.me ? apiClient.me().catch(() => null) : Promise.resolve(null),
  ]);
  const presets = presetData?.presets || [];
  const block = sessionLaunchBlock({
    permission: ctx?.S?.session?.project_permission,
    local: Boolean(ctx?.S?.session?.local),
    launch: presetData?.launch || null,
    capabilities: ctx?.S?.session?.project_capabilities || null,
  }, { t });
  if (block) {
    ctx?.toast?.(block.message, "err");
    return { started: false, blocked: true };
  }
  const providers = launchProviders(presets).filter((preset) => !preset.demo && preset.id !== "shell");
  if (!providers.length) {
    ctx?.toast?.(t("tasks.dispatch_no_agent"), "err");
    onBeforeFallback?.();
    ctx?.openSessionLaunch?.({ title: cleanTitle, prompt: cleanPrompt, notice: t("tasks.dispatch_no_agent") });
    return { started: false, fallbackDialog: true };
  }
  const modelsFor = (preset) => (preset ? modelOptions(preset, providerCapabilities(preset)) : []);
  const effortsFor = (preset, model) => (preset ? modelEfforts(preset, providerCapabilities(preset), model) : []);
  const free = (worktreeData?.worktrees || [])
    .filter((item) => item?.managed && !item.main && !Number(item.active_count || 0))
    .map((item) => item.path);
  const profile = meData?.profile || meData || {};
  const user = String(profile.username || profile.id || profile.name || ctx?.S?.session?.user || "");
  const remembered = loadLaunchDefaults(storage, user, ctx?.S?.project?.id || "");
  const choice = initialChoice({
    providers,
    remembered,
    defaultAccess: defaultSessionAccess(),
    modelsFor,
    effortsFor,
    worktrees: free,
  });
  const chosenPreset = providers.find((p) => p.id === choice.platform) || providers[0];
  const created = await apiClient.createSession({
    platform: choice.platform,
    title: cleanTitle,
    prompt: cleanPrompt,
    model: choice.model,
    effort: choice.effort,
    access_mode: choice.access,
    worktree: choice.worktree,
    agent: choice.agent,
    model_account: initialAccount(chosenPreset || {}, {
      remembered: remembered.platform === choice.platform ? remembered.account : "",
    }),
    client_request_id: newRequestId(),
  });
  const sid = created?.session?.id || "";
  ctx?.toast?.(t("tasks.dispatch_started_with", { provider: platformLabel(chosenPreset) }), "ok", sid ? {
    duration: 6000,
    action: { label: t("tasks.handoff.open"), onClick: () => revealDispatchedSession(ctx, sid) },
  } : undefined);
  if (sid) revealDispatchedSession(ctx, sid);
  await ctx?.refresh?.();
  return { started: true, sessionId: sid };
}

/**
 * Opens the lightweight "Generate roadmap with Agent" dispatch modal.
 * Prioritizes existing open/resumable sessions in the project, with queue/now delivery toggle
 * for running sessions, one-click quick new session, and full launch dialog fallback.
 */
export function openRoadmapGenerateDispatch(ctx, {
  projectName = "",
  scope = "",
  scopeLabel = "",
  prefix = "branch",
  apiClient = api,
  modalOpener = openModal,
  storage = defaultStorage(),
} = {}) {
  const initialPrompt = buildRoadmapGeneratePrompt({
    projectName: projectName || ctx?.S?.project?.name || "",
    scope,
    scopeLabel,
  });
  const sessionTitle = scope && scopeLabel
    ? `${t("graph.roadmap.generate_session_title")} · ${scopeLabel}`
    : t("graph.roadmap.generate_session_title");
  const branchTag = roadmapScopeBranchTag(scope, prefix);

  let sessions = [];
  let options = roadmapDispatchTargetOptions([], t);
  let targetValue = "new";
  let mode = "queue";
  let loaded = false;
  let userPicked = false;
  let submitting = false;
  let destroyed = false;

  const promptArea = h("textarea", {
    class: "textarea",
    rows: 4,
    style: { minHeight: "88px" },
    "data-rd-prompt": "1",
    "aria-label": t("graph.roadmap.dispatch_prompt_label"),
  }, initialPrompt);
  promptArea.value = initialPrompt;

  const targetSel = h("select", {
    class: "select qd-select",
    "data-rd-target": "1",
    "aria-label": t("dispatch.target_label"),
  });
  const queueBtn = h("button", {
    class: "qd-mode-btn is-active",
    type: "button",
    "data-rd-mode": "queue",
    onclick: () => { mode = "queue"; syncUi(); },
  }, t("dispatch.mode_queue"));
  const nowBtn = h("button", {
    class: "qd-mode-btn",
    type: "button",
    "data-rd-mode": "now",
    onclick: () => { mode = "now"; syncUi(); },
  }, t("dispatch.mode_now"));
  const modeRow = h("div", { class: "qd-mode-row", "data-rd-mode-row": "1", hidden: true },
    h("span", { class: "qd-mode-label" }, t("dispatch.mode_label")),
    h("div", { class: "qd-mode-group", role: "group", "aria-label": t("dispatch.mode_label") }, queueBtn, nowBtn));
  const hintEl = h("div", { class: "qd-hint", "data-rd-hint": "1", hidden: true });
  const dispatchPanel = h("div", { class: "qd-panel", "data-roadmap-dispatch": "1" },
    h("div", { class: "qd-row" },
      h("label", { class: "qd-label" }, icon("send", "sm"), h("span", null, t("dispatch.target_label"))),
      targetSel),
    modeRow,
    hintEl);

  const scopeBadge = h("div", { class: "row tight", "data-rd-scope": "1", style: { marginBottom: "8px" } },
    h("span", { class: "muted", style: { fontSize: "var(--fs-xs)" } }, t("graph.roadmap.dispatch_scope_label")),
    h("span", { class: "pill" }, scope ? (scopeLabel || scope) : t("map.scope.all")));

  const form = h("div", { "data-roadmap-dispatch-form": "1" },
    scopeBadge,
    h("div", { class: "field" },
      h("label", null, t("graph.roadmap.dispatch_prompt_label")),
      promptArea),
    dispatchPanel);

  const currentOption = () => options.find((o) => o.value === targetValue) || null;

  let primaryAction = null;
  const submitLabelEl = h("span", { "data-rd-submit-label": "1" }, t("graph.roadmap.dispatch_send"));

  const syncUi = () => {
    const opt = currentOption();
    queueBtn.classList.toggle("is-active", mode === "queue");
    nowBtn.classList.toggle("is-active", mode === "now");
    if (opt?.kind === "session") {
      modeRow.hidden = !opt.running;
      const parts = [opt.hint, dispatchModeHint(opt.session, mode, t)].filter(Boolean);
      hintEl.textContent = parts.join(" · ");
      hintEl.hidden = !hintEl.textContent;
      submitLabelEl.textContent = t("graph.roadmap.dispatch_send");
    } else {
      modeRow.hidden = true;
      hintEl.textContent = loaded && !sessions.length ? t("dispatch.no_sessions_hint") : "";
      hintEl.hidden = !hintEl.textContent;
      submitLabelEl.textContent = targetValue === "new_dialog"
        ? t("graph.roadmap.dispatch_open_dialog")
        : t("graph.roadmap.dispatch_new");
    }
  };

  const renderOptions = () => {
    options = roadmapDispatchTargetOptions(sessions, t);
    clear(targetSel);
    const sessionOpts = options.filter((o) => o.kind === "session");
    const otherOpts = options.filter((o) => o.kind !== "session");
    const makeOpt = (o) => {
      const text = o.hint ? `${o.label} — ${o.hint}` : o.label;
      return h("option", { value: o.value, selected: o.value === targetValue ? true : undefined }, text);
    };
    if (sessionOpts.length) {
      targetSel.appendChild(h("optgroup", { label: t("dispatch.existing_group") }, sessionOpts.map(makeOpt)));
      targetSel.appendChild(h("optgroup", { label: t("graph.roadmap.dispatch_new_group") }, otherOpts.map(makeOpt)));
    } else {
      for (const o of otherOpts) targetSel.appendChild(makeOpt(o));
    }
    if (!options.some((o) => o.value === targetValue)) targetValue = "new";
    targetSel.value = targetValue;
    syncUi();
  };

  targetSel.addEventListener("change", () => {
    userPicked = true;
    targetValue = targetSel.value;
    syncUi();
  });

  const submit = async () => {
    if (submitting) return false;
    const text = String(promptArea.value || "").trim();
    if (!text) {
      ctx?.toast?.(t("graph.roadmap.dispatch_empty_prompt"), "err");
      return false;
    }
    const target = parseTargetValue(targetValue);
    if (target.kind === "new_dialog") {
      modal.close();
      ctx?.openSessionLaunch?.({ title: sessionTitle, prompt: text });
      return true;
    }
    submitting = true;
    if (primaryAction?._btn) primaryAction._btn.disabled = true;
    try {
      if (target.kind === "session") {
        const opt = currentOption();
        const handoff = await dispatchRoadmapPromptToSession(apiClient, {
          session: opt?.session || { id: target.id },
          prompt: text,
          mode,
        });
        modal.close();
        ctx?.toast?.(handoffToast(handoff, t), "ok", {
          duration: 6000,
          action: { label: t("tasks.handoff.open"), onClick: () => revealDispatchedSession(ctx, target.id) },
        });
        return true;
      }
      const res = await startQuickRoadmapSession(ctx, {
        title: sessionTitle,
        prompt: text,
        apiClient,
        storage,
        onBeforeFallback: () => modal.close(),
      });
      if (res?.blocked) return false;
      modal.close();
      return true;
    } catch (err) {
      ctx?.toast?.(err?.message || String(err), "err");
      return false;
    } finally {
      submitting = false;
      if (primaryAction?._btn) primaryAction._btn.disabled = false;
    }
  };

  primaryAction = {
    label: [icon("send", "sm"), submitLabelEl],
    primary: true,
    onClick: submit,
  };
  const modal = modalOpener({
    title: t("graph.roadmap.dispatch_title"),
    body: form,
    wide: false,
    onClose: () => { destroyed = true; },
    actions: [{ label: t("action.cancel"), ghost: true }, primaryAction],
  });
  primaryAction._btn?.setAttribute?.("data-rd-submit", "1");
  renderOptions();

  const loadPromise = (typeof apiClient?.taskHandoffs === "function"
    ? apiClient.taskHandoffs({ include_stopped: 1, ...(branchTag ? { tags: branchTag } : {}) })
    : Promise.resolve({ sessions: [] })
  ).then((data) => {
    if (destroyed) return;
    loaded = true;
    sessions = Array.isArray(data?.sessions) ? data.sessions : [];
    if (!userPicked) {
      const def = pickRoadmapDispatchTarget(sessions);
      targetValue = def.kind === "session" ? `session:${def.id}` : def.kind;
    }
    renderOptions();
  }).catch(() => {
    if (destroyed) return;
    loaded = true;
    sessions = [];
    if (!userPicked) targetValue = "new";
    renderOptions();
  });

  return { modal, loadPromise, submit, targetSel, promptArea, getTarget: () => parseTargetValue(targetValue), getMode: () => mode };
}
