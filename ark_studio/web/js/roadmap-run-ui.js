// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// One-click "Update roadmap" trigger controller for Map › Roadmap (T-0964).
// Shows only when the project has at least one configured roadmap scheduled
// task and the current user can manage schedules (can_edit && !isDemo && !readOnly).
// Drives POST /api/project/schedules { action: "run", id }, polls until
// completion while the page is visible, and refreshes proposal + roadmap views.
import { api as defaultApi } from "./api.js";
import { h, clear } from "./dom.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { openContextMenu as defaultOpenContextMenu } from "./context-menu.js";
import { toast as defaultToast } from "./components.js";
import {
  configuredRoadmapTasks,
  findLatestRoadmapRun,
  isAnyRoadmapTaskRunning,
} from "./schedules-model.js";

const DEFAULT_POLL_MS = 4000;

function readFlag(flag) {
  return typeof flag === "function" ? Boolean(flag()) : Boolean(flag);
}

function setBoolAttr(el, name, on) {
  if (!el) return;
  if (name === "hidden" || name === "disabled") el[name] = Boolean(on);
  if (on) el.setAttribute?.(name, "");
  else el.removeAttribute?.(name);
}

function setOptionalAttr(el, name, value) {
  if (!el) return;
  const text = String(value || "");
  if (name === "title") el.title = text;
  if (text) el.setAttribute?.(name, text);
  else el.removeAttribute?.(name);
}

function toggleRunningClass(el, baseClass, running) {
  if (!el) return;
  if (typeof el.classList?.toggle === "function") {
    el.classList.toggle("is-running", running);
    return;
  }
  const tokens = String(baseClass || el.className || "").split(/\s+/).filter((c) => c && c !== "is-running");
  if (running) tokens.push("is-running");
  el.className = tokens.join(" ");
}

function isAlreadyRunningError(err) {
  if (!err) return false;
  const code = String(err.code || "").trim().toUpperCase();
  if (code === "SCHEDULE_RUNNING") return true;
  if (Number(err.status) === 409 && /running already/i.test(String(err.serverMessage || err.message || ""))) {
    return true;
  }
  return false;
}

function defaultIsRoadmapView(ctx) {
  const S = ctx?.S;
  if (!S) return true;
  if (S.tab && S.tab !== "map") return false;
  return S.view === "roadmap";
}

function blockedHintText(item) {
  if (!item?.blockedHint) return "";
  return t(item.blockedHint, { env: item.blockedEnv || "" });
}

/**
 * Controller for the Map › Roadmap one-click scheduled roadmap update trigger.
 * Accepts injectable `api`, `openContextMenu`, `toast`, `document`, `window`,
 * `setInterval`, `clearInterval` for deterministic unit testing.
 */
export function createRoadmapRunController(ctx, options = {}) {
  const api = options.api || defaultApi;
  const openContextMenu = options.openContextMenu || defaultOpenContextMenu;
  const notify = options.toast || ctx?.toast || defaultToast;
  const doc = options.document !== undefined
    ? options.document
    : (typeof globalThis.document !== "undefined" ? globalThis.document : null);
  const win = options.window !== undefined
    ? options.window
    : (typeof globalThis.window !== "undefined" ? globalThis.window : null);
  const setIntervalFn = options.setInterval || ((fn, ms) => globalThis.setInterval(fn, ms));
  const clearIntervalFn = options.clearInterval || ((id) => globalThis.clearInterval(id));
  const pollMs = Number(options.pollMs) > 0 ? Number(options.pollMs) : DEFAULT_POLL_MS;
  const projectId = options.projectId !== undefined ? String(options.projectId || "") : String(ctx?.S?.project?.id || "");
  const isDemoOpt = options.isDemo ?? false;
  const readOnlyOpt = options.readOnly ?? Boolean(ctx?.readOnly);
  const isRoadmapViewOpt = options.isRoadmapView || (() => defaultIsRoadmapView(ctx));
  const onCompleted = typeof options.onCompleted === "function" ? options.onCompleted : null;
  const onStateChange = typeof options.onStateChange === "function" ? options.onStateChange : null;

  let hostEl = options.host || null;
  let disposed = false;
  let canEdit = false;
  let tasks = [];
  let lastSchedules = null;
  let starting = false;
  let forcedRunning = false;
  let wasRunning = false;
  let tracked = null;
  let pollTimer = 0;
  let pollInFlight = false;
  let loadSeq = 0;
  let listenersAttached = false;

  const triggers = new Set();

  const isHostDisconnected = () => Boolean(hostEl && hostEl.isConnected === false);
  const isEligible = () => !disposed && !readFlag(isDemoOpt) && !readFlag(readOnlyOpt) && Boolean(isRoadmapViewOpt());
  const isVisible = () => isEligible() && canEdit && tasks.length > 0;
  const isRunning = () => starting || forcedRunning || isAnyRoadmapTaskRunning(tasks);
  const hasRunnable = () => tasks.some((item) => item.canRun);
  const runningTask = () => tasks.find((item) => item.running) || (tracked ? tasks.find((item) => item.id === tracked.taskId) : null) || tasks[0] || null;
  const shouldPoll = () => !disposed && isEligible() && (tracked !== null || forcedRunning || isAnyRoadmapTaskRunning(tasks));

  function runningTitle() {
    const active = runningTask();
    const name = active?.name || tracked?.taskName || "";
    return name ? t("schedule.roadmap_update_running_title", { name }) : t("schedule.roadmap_updating_btn");
  }

  function idleTitle() {
    if (!tasks.length) return "";
    if (!hasRunnable()) return blockedHintText(tasks[0]);
    if (tasks.length === 1) return t("schedule.roadmap_update_title_single", { name: tasks[0].name });
    return t("schedule.roadmap_update_title_multi", { n: tasks.length });
  }

  function syncTrigger(entry) {
    const { el, baseClass, labelKey } = entry;
    const visible = isVisible();
    const running = isRunning();
    const disabled = !visible || running || !hasRunnable();
    const title = !visible ? "" : running ? runningTitle() : idleTitle();
    setBoolAttr(el, "hidden", !visible);
    setBoolAttr(el, "disabled", disabled);
    setOptionalAttr(el, "title", title);
    el.setAttribute?.("aria-busy", running ? "true" : "false");
    if (tasks.length > 1 && !running) el.setAttribute?.("aria-haspopup", "menu");
    else el.removeAttribute?.("aria-haspopup");
    toggleRunningClass(el, baseClass, running);
    clear(el);
    el.append(
      icon("refresh", "sm"),
      t(running ? "schedule.roadmap_updating_btn" : labelKey),
    );
    if (!running && tasks.length > 1) el.append(icon("chevron", "sm"));
  }

  function syncUI() {
    for (const entry of triggers) syncTrigger(entry);
    onStateChange?.(getState());
  }

  function stopPolling() {
    if (!pollTimer) return;
    clearIntervalFn(pollTimer);
    pollTimer = 0;
  }

  function ensurePolling() {
    if (disposed || !shouldPoll()) {
      stopPolling();
      return;
    }
    if (!pollTimer) pollTimer = setIntervalFn(onPollTick, pollMs);
  }

  function formatCompletionToast({ run, task, trackedInfo, status, error }) {
    const taskName = task?.name || trackedInfo?.taskName || run?.name || "";
    const targetKind = run?.target_kind || task?.targetKind || trackedInfo?.targetKind || "assistant";
    const mode = run?.mode || task?.task?.mode || trackedInfo?.mode || "suggest";
    if (status === "failed") {
      return {
        kind: "err",
        message: error
          ? t("schedule.roadmap_done_failed", { error })
          : t("schedule.roadmap_done_failed_generic"),
      };
    }
    if (status === "stopped") {
      return { kind: "warn", message: t("schedule.roadmap_done_stopped") };
    }
    if (status === "skipped") {
      return { kind: "warn", message: t("schedule.roadmap_done_skipped") };
    }
    if (status === "queued") {
      return { kind: "info", message: t("schedule.roadmap_done_queued", { name: taskName }) };
    }
    if (targetKind === "session") {
      return { kind: "ok", message: t("schedule.roadmap_done_session", { name: taskName }) };
    }
    const hasProposal = Boolean(run?.can_apply_roadmap || run?.review || (Number(run?.proposals) || 0) > 0);
    if (hasProposal) {
      return { kind: "ok", message: t("schedule.roadmap_done_proposal") };
    }
    if (mode === "apply") {
      return { kind: "ok", message: t("schedule.roadmap_done_applied") };
    }
    if (run && run.proposals === 0) {
      return { kind: "ok", message: t("schedule.roadmap_done_no_changes") };
    }
    return { kind: "ok", message: t("schedule.roadmap_done_proposal") };
  }

  function handleCompletion(payload) {
    try {
      onCompleted?.({ run: payload.run, task: payload.task, schedules: payload.schedules });
    } catch { /* keep toast and UI recovery intact */ }
    const feedback = formatCompletionToast(payload);
    if (feedback?.message) notify(feedback.message, feedback.kind);
  }

  function applySchedules(data, { fromPost = false } = {}) {
    if (disposed) return;
    if (!data || typeof data !== "object") return;
    if (Object.hasOwn(data, "can_edit")) canEdit = Boolean(data.can_edit);
    if (Array.isArray(data.tasks)) {
      lastSchedules = data;
      tasks = configuredRoadmapTasks(data);
    }
    const anyRunning = isAnyRoadmapTaskRunning(tasks);
    let completion = null;

    if (tracked) {
      const trackedTask = tasks.find((item) => item.id === tracked.taskId) || null;
      const runs = Array.isArray(data.runs) ? data.runs : [];
      let matchedRun = tracked.runId ? runs.find((r) => r?.id === tracked.runId) || null : null;
      if (!matchedRun) matchedRun = findLatestRoadmapRun(data, tracked.taskId);
      if (!tracked.runId && matchedRun && (matchedRun.status === "running" || matchedRun.id !== tracked.prevLastRunId)) {
        tracked.runId = matchedRun.id || "";
      }
      const stillRunning = Boolean(trackedTask?.running) || matchedRun?.status === "running";
      if (stillRunning) {
        tracked.sawServerRunning = true;
        forcedRunning = false;
      } else {
        const hasNewRun = Boolean(
          matchedRun && (
            (tracked.runId && matchedRun.id === tracked.runId)
            || (matchedRun.id && matchedRun.id !== tracked.prevLastRunId)
            || (matchedRun.finished_at && matchedRun.finished_at !== tracked.prevLastRunAt)
          ),
        );
        const stateChanged = Boolean(
          trackedTask?.task?.state?.last_run_id && trackedTask.task.state.last_run_id !== tracked.prevLastRunId,
        );
        if (tracked.sawServerRunning || hasNewRun || stateChanged || (fromPost && Array.isArray(data.tasks))) {
          const finished = tracked;
          tracked = null;
          forcedRunning = false;
          const status = matchedRun?.status || trackedTask?.task?.state?.last_status || "ok";
          const error = matchedRun?.error || trackedTask?.task?.state?.last_error || "";
          completion = { run: matchedRun, task: trackedTask, trackedInfo: finished, status, error, schedules: data };
        }
      }
    } else if (wasRunning && !anyRunning) {
      const latestRun = findLatestRoadmapRun(data);
      const latestTask = (latestRun && tasks.find((item) => item.id === latestRun.task)) || tasks[0] || null;
      const status = latestRun?.status || latestTask?.task?.state?.last_status || "ok";
      const error = latestRun?.error || latestTask?.task?.state?.last_error || "";
      completion = { run: latestRun, task: latestTask, trackedInfo: null, status, error, schedules: data };
    }

    wasRunning = anyRunning;
    ensurePolling();
    syncUI();
    if (completion) handleCompletion(completion);
  }

  async function refresh({ silent = true } = {}) {
    if (!isEligible()) {
      canEdit = false;
      tasks = [];
      stopPolling();
      syncUI();
      return null;
    }
    const seq = ++loadSeq;
    try {
      const data = await api.schedules();
      if (disposed || seq !== loadSeq) return null;
      applySchedules(data);
      return data;
    } catch (err) {
      if (disposed || seq !== loadSeq) return null;
      if (!silent) notify(err?.message || t("schedule.roadmap_done_failed_generic"), "err");
      syncUI();
      return null;
    }
  }

  async function pollOnce() {
    if (disposed || pollInFlight) return null;
    if (isHostDisconnected() || !isEligible()) {
      destroy();
      return null;
    }
    pollInFlight = true;
    try {
      return await refresh({ silent: true });
    } finally {
      pollInFlight = false;
    }
  }

  function onPollTick() {
    if (disposed) { stopPolling(); return; }
    if (isHostDisconnected() || !isEligible()) { destroy(); return; }
    if (doc?.visibilityState === "hidden" || doc?.hidden === true) return;
    pollOnce();
  }

  function onVisibilityChange() {
    if (disposed) return;
    if (isHostDisconnected() || !isEligible()) { destroy(); return; }
    if (doc?.visibilityState !== "hidden" && !doc?.hidden && shouldPoll()) pollOnce();
  }

  function onRevision() {
    if (disposed) return;
    if (isHostDisconnected() || !isEligible()) { destroy(); return; }
    if (shouldPoll()) pollOnce();
  }

  function attachListeners() {
    if (listenersAttached || disposed || !isEligible()) return;
    listenersAttached = true;
    win?.addEventListener?.("ark:revision", onRevision);
    doc?.addEventListener?.("visibilitychange", onVisibilityChange);
  }

  function detachListeners() {
    if (!listenersAttached) return;
    listenersAttached = false;
    win?.removeEventListener?.("ark:revision", onRevision);
    doc?.removeEventListener?.("visibilitychange", onVisibilityChange);
  }

  async function startTask(item) {
    if (disposed || !item || !item.id || !item.canRun || starting || isRunning()) return false;
    const prevLatest = findLatestRoadmapRun(lastSchedules, item.id);
    const prevLastRunId = String(item.task?.state?.last_run_id || prevLatest?.id || "");
    const prevLastRunAt = String(item.task?.state?.last_run_at || prevLatest?.finished_at || prevLatest?.started_at || "");
    starting = true;
    syncUI();
    try {
      const res = await api.schedulesPost({ action: "run", id: item.id });
      starting = false;
      if (disposed) return false;
      const runs = Array.isArray(res?.runs) ? res.runs : [];
      const runningRun = runs.find((r) => String(r?.task || "") === item.id && r?.status === "running");
      const latestRun = runningRun || findLatestRoadmapRun(res, item.id);
      const newRunId = latestRun && (latestRun.status === "running" || latestRun.id !== prevLastRunId) ? String(latestRun.id || "") : "";
      tracked = {
        taskId: item.id,
        taskName: item.name,
        targetKind: item.targetKind,
        mode: item.task?.mode || "suggest",
        runId: newRunId,
        prevLastRunId,
        prevLastRunAt,
        sawServerRunning: Boolean(runningRun),
      };
      notify(t("schedule.started", { name: item.name }), "ok");
      if (res && Array.isArray(res.tasks)) {
        loadSeq += 1;
        applySchedules(res, { fromPost: true });
      } else {
        forcedRunning = true;
        ensurePolling();
        syncUI();
      }
      return true;
    } catch (err) {
      starting = false;
      if (disposed) return false;
      if (isAlreadyRunningError(err)) {
        tracked = {
          taskId: item.id,
          taskName: item.name,
          targetKind: item.targetKind,
          mode: item.task?.mode || "suggest",
          runId: "",
          prevLastRunId,
          prevLastRunAt,
          sawServerRunning: false,
        };
        forcedRunning = true;
        notify(t("schedule.roadmap_already_running", { name: item.name }), "info");
        ensurePolling();
        syncUI();
        return true;
      }
      notify(err?.message || t("schedule.roadmap_done_failed_generic"), "err");
      syncUI();
      return false;
    }
  }

  function openTaskMenu(anchorEl) {
    const rect = anchorEl?.getBoundingClientRect?.() || { left: 16, bottom: 80 };
    const items = [{ heading: t("schedule.roadmap_update_menu_heading") }];
    for (const item of tasks) {
      const hintParts = [t(`schedule.target.${item.targetKind}`)];
      if (item.running) hintParts.push(t("schedule.status.running"));
      else if (!item.canRun) hintParts.push(t("schedule.status.blocked"));
      else if (!item.enabled) hintParts.push(t("schedule.disabled"));
      items.push({
        id: `roadmap-run:${item.id}`,
        label: item.name,
        icon: item.running ? "refresh" : item.targetKind === "session" ? "terminal" : "play",
        hint: hintParts.join(" · "),
        disabled: item.running || !item.canRun,
        title: !item.canRun ? blockedHintText(item) : undefined,
        onClick: () => startTask(item),
      });
    }
    openContextMenu({
      x: rect.left,
      y: rect.bottom + 4,
      items,
      className: "roadmap-run-menu",
      returnFocus: anchorEl,
      target: anchorEl,
    });
  }

  function trigger(anchorEl = primaryBtn) {
    if (disposed || !isVisible() || starting || isRunning()) return;
    if (tasks.length === 1) {
      if (!tasks[0].canRun) return;
      startTask(tasks[0]);
      return;
    }
    openTaskMenu(anchorEl);
  }

  function stateForProposal(preview = null) {
    if (!isVisible()) return { visible: false, running: false, disabled: true, title: "" };
    const running = isRunning();
    if (running) return { visible: true, running: true, disabled: true, title: runningTitle() };
    const matched = preview?.task ? tasks.find((item) => item.id === String(preview.task)) : null;
    if (matched) {
      return {
        visible: true,
        running: false,
        disabled: !matched.canRun,
        title: matched.canRun
          ? t("schedule.roadmap_update_title_single", { name: matched.name })
          : blockedHintText(matched),
      };
    }
    return {
      visible: true,
      running: false,
      disabled: !hasRunnable(),
      title: idleTitle(),
    };
  }

  function triggerForProposal(preview = null, anchorEl = primaryBtn) {
    if (disposed || !isVisible() || starting || isRunning()) return;
    const matched = preview?.task ? tasks.find((item) => item.id === String(preview.task)) : null;
    if (matched) {
      if (!matched.canRun) return;
      startTask(matched);
      return;
    }
    trigger(anchorEl);
  }

  function createTrigger({
    className = "btn sm roadmap-run-btn",
    dataAttr = "data-roadmap-run-btn",
    labelKey = "schedule.roadmap_update_btn",
  } = {}) {
    const props = {
      type: "button",
      class: className,
      hidden: true,
      "aria-busy": "false",
    };
    if (dataAttr) props[dataAttr] = "1";
    let btn = null;
    props.onclick = (event) => {
      event?.stopPropagation?.();
      trigger(btn);
    };
    btn = h("button", props);
    const entry = { el: btn, baseClass: className, labelKey };
    triggers.add(entry);
    syncTrigger(entry);
    return btn;
  }

  function removeTrigger(btn) {
    if (!btn) return;
    for (const entry of triggers) {
      if (entry.el === btn) {
        triggers.delete(entry);
        return;
      }
    }
  }

  function getState() {
    return {
      visible: isVisible(),
      running: isRunning(),
      canEdit,
      tasks: [...tasks],
      disposed,
    };
  }

  function destroy() {
    if (disposed) return;
    disposed = true;
    loadSeq += 1;
    stopPolling();
    detachListeners();
    tracked = null;
    forcedRunning = false;
    starting = false;
    for (const entry of triggers) {
      setBoolAttr(entry.el, "hidden", true);
    }
    triggers.clear();
  }

  const primaryBtn = createTrigger({
    className: "btn sm roadmap-run-btn",
    dataAttr: "data-roadmap-run-btn",
    labelKey: "schedule.roadmap_update_btn",
  });

  attachListeners();
  const initialLoad = options.autoLoad === false ? Promise.resolve(null) : refresh({ silent: true });

  return {
    el: primaryBtn,
    projectId,
    ctx,
    ready: initialLoad,
    createTrigger,
    removeTrigger,
    refresh,
    trigger,
    startTask,
    stateForProposal,
    triggerForProposal,
    getState,
    setHost(nextHost) { hostEl = nextHost || null; },
    destroy,
  };
}
