// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import { h, clear, statusColor, impDot, fmtDate, relativeTime, dueState, copyText } from "../dom.js";
import { t, statusLabel, getLang } from "../i18n.js";
import { icon } from "../icons.js";
import { GanttView, ganttControls } from "../gantt.js";
import { viewToggle, openLinkModal, openDispatchModal, typeLegend, openModal, confirmDialog, canRunWithAgent, ideaSessionPrefill } from "../components.js";
import { gpuResourcesPanel, stopGpuMonitor } from "../gpu-panel.js";
import { renderSessionWorkspace } from "../session-workspace.js";
import { shellActive } from "../workbench.js";
import { sessionStream } from "../session-stream.js";
import { rememberSessionChoice } from "../session-sidebar-model.js";
import { sessionLibraryPanel } from "../session-library.js";
import { api, projectApi } from "../api.js";
import { resourcesGraphPanel } from "../resources-view.js";
import { modelOptions, modelEfforts, sessionLaunchBlock } from "../session-model.js";
import {
  launchProviders, disabledProviders, isPersonalOnlyPreset, hasPersonalOnlyProviders, providerOptionLabel,
  providerCapabilities, modelChoices, defaultEffort, effortChoices, accessChoices, agentChoices,
  loadLaunchDefaults, saveLaunchDefaults, initialChoice, taskOptions, parseTaskValue, contextTask, autoTitle,
  splitPrefillPrompt, firstMessage, CUSTOM_MODEL,
  START_FREE, startOptions, defaultStartMode, startPreview, startPlaceholder, startRequest,
} from "../launch-dialog-model.js";
import { accountChoices, initialAccount, ACCOUNT_SERVER, accountModelOptions, chosenAccountOption } from "../model-accounts-model.js";
import { libraryEntries, effectivePins, entryTitle } from "../prompt-library-model.js";
import { sessionStartText, promptLang } from "../starter-prompts.js";
import { assigneeChip } from "../assignee.js";
import { supportDeck } from "../support-panel.js";
import { messageBoard } from "../board-ui.js"; import { appendFolded } from "../show-more.js"; import { pluginTaskLaunchActions } from "../plugin-host.js"; import { checkoutBadge, syncAncestryPreview } from "../pm-wave1-ui.js"; import { unitCostBadge, externalLinkBadges } from "../pm-wave2-ui.js";
import { homeIsBoard } from "../home-flags.js"; import { groupTunnelDevices, renderPreferredDevicesPicker, tunnelConnectCommand, visibleWorkerOptions } from "../tunnel-devices-panel.js";
import { newRequestId } from "../single-flight.js";
import { lineLabel } from "../needs-model.js";
import { TASK_COLUMNS, DONE_RECENT_DAYS, childrenIndex, latestNote, taskBoard, taskLanes, taskProgress, unitLine } from "../board-model.js";
import { openContextMenu } from "../context-menu.js";
import { handoffEntries, skipMenu, handoffToast, isDispatchableUnit } from "../task-handoff-model.js";
import { OPEN_AGENT_CONVERSATION } from "../agent-messages.js";
import { loadSessionPresets } from "../session-presets.js";
import {
  isLocalWorker, mergeAddedDir, normalizeWorkerDirs, patchBridgeDirs, removeDirAt, renderLocalWorkerCard, waitForWorkerRoots,
} from "../remote-worker-card.js";
import { defaultSessionAccess } from "../profile.js";
import { buildSessionTypeHelpIcon } from "../concept-help.js"; import { launchDialogPlan, simpleModeActive } from "../simple-mode-ui.js";

const COLUMNS = ["inbox", "open", "active", "review", "blocked", "done"];
const SESSION_ACTIVE = ["starting", "running", "idle", "stopping"];

let sessionsTimer = null;     // unsubscribes the Sessions page from the shared stream

function stopSessionsTimer() {
  if (sessionsTimer) {
    sessionsTimer();
    sessionsTimer = null;
  }
}

export function stopTaskSessions() {
  stopSessionsTimer();
  stopGpuMonitor();
}

export function renderTasks(host, ctx) {
  stopSessionsTimer();
  stopGpuMonitor();
  const S = ctx.S;
  // Execute › Files moved into the Editor.
  if (S.taskView === "files") S.taskView = "board";
  clear(host);
  // Older links: the agent and library lists moved into Runs and Resources.
  if (S.taskView === "agents") S.taskView = "sessions";
  if (S.taskView === "library") S.taskView = "resources";
  const tasks = (S.units || []).filter((u) => u.type === "task");
  const sessions = S.taskSessions || [];
  const activeSessions = sessions.filter((s) => SESSION_ACTIVE.includes(s.status)).length;
  const phone = typeof window.matchMedia === "function"
    && window.matchMedia("(max-width: 760px)").matches;
  const sessionOnly = phone && S.taskView === "sessions";
  // Execute › Runs on a wide window: a compact header, the conversation below.
  const fullSession = S.taskView === "sessions" && shellActive();
  if (fullSession || sessionOnly) {
    // Execute › Runs on a wide window is the chat: its page actions live in
    // the Sessions view's "+" menu (ctx.runsActions).
    ctx.runsActions = () => [
      { label: t("session.sidebar.new"), icon: "plus", onClick: () => openLaunchSession(ctx) },
      { label: t("tasks.launch_remote_pc"), icon: "link", onClick: () => openLaunchSession(ctx, { session_type: "remote_worker" }) },
      { label: t("tasks.add"), icon: "tasks", onClick: () => ctx.openCreate({ type: "task", status: "open" }) },
      { label: t("assistant.title"), icon: "check", onClick: () => ctx.openAssistant() },
    ].filter(Boolean);
    const page = h("div", {
      class: `page session-chat-page ${sessionOnly ? "mobile-session-page" : ""}`.trim(),
      "data-ui-target": "view.sessions",
    }, sessionsView(ctx, S, tasks));
    host.appendChild(page);
    return;
  }
  ctx.runsActions = null;
  const taskViewTarget = S.taskView === "sessions" ? "view.sessions"
    : S.taskView === "gpu" ? "view.gpu"
    : S.taskView === "resources" ? "view.resources"
    : "view.board";
  const page = h("div", { class: `page ${sessionOnly ? "mobile-session-page" : ""}`.trim() },
    h("div", { class: "page-head", "data-ui-target": taskViewTarget },
      h("div", null,
        h("div", { class: "eyebrow" }, t("nav.execute")),
        h("h1", { class: "page-title" }, executeViewTitle(S.taskView)),
        h("p", { class: "page-sub" }, executeViewSubtitle(S.taskView))),
      h("div", { class: "head-actions" },
        h("button", { class: "ghost-btn", onclick: () => ctx.openAssistant() }, icon("check", "sm"), t("assistant.title")),
        // Advanced: ARK starts and supervises the process; the recommended
        // path is the user's own agent (Home prompt), so New task leads.
        h("button", { class: "ghost-btn", "data-launch-agent": "", title: t("tasks.launch_hint"), onclick: () => openLaunchSession(ctx) }, icon("play", "sm"), t("tasks.launch")),
        h("button", { class: "primary-btn", "data-telemetry": "action:create:new", "data-telemetry-variant": "task", onclick: () => ctx.openCreate({ type: "task", status: "open" }) }, icon("plus", "sm"), t("tasks.add")))),
    S.taskView === "sessions" ? sessionsView(ctx, S, tasks) :
      S.taskView === "gpu" ? gpuResourcesPanel(ctx, S, tasks) :
      S.taskView === "resources" ? resourcesGraphPanel(ctx) :
      S.taskView === "timeline" ? timelineView(ctx, S, tasks) :
      boardView(ctx, S, tasks));
  host.appendChild(page);
}

// --------------------------------------------------------- GPU task monitor
// The page title names the Execute sub-tab that is open (nav name = title).
function executeViewSubtitle(view) {
  if (view === "sessions") return t("tasks.sub.sessions");
  if (view === "gpu") return t("tasks.sub.gpu");
  if (view === "resources") return t("tasks.sub.resources");
  if (view === "timeline") return t("tasks.sub.timeline");
  return t("tasks.sub.board");
}

function executeViewTitle(view) {
  if (view === "sessions") return t("app.subtab.runs");
  if (view === "gpu") return t("app.subtab.queue");
  if (view === "resources") return t("resources.tab");
  return t("view.board");
}

// ------------------------------------------------------------- agent sessions
const phoneNow = () => typeof window.matchMedia === "function" && window.matchMedia("(max-width: 760px)").matches;

function sessionsView(ctx, S, tasks) {
  const docked = shellActive() && Boolean(ctx.sessionPage);
  let ws = null;
  const workspace = renderSessionWorkspace(ctx, {
    tasks,
    docked,
    library: sessionLibraryPanel(ctx, {
      compact: docked || phoneNow(),
      listed: () => (S.taskSessions || []).map((s) => s.id),
      onData: (section) => ws?.setStoredContexts(section),
    }),
    related: (docked || simpleModeActive(ctx)) ? null : h("div", { class: "session-below" }, relatedBoard(ctx, S, tasks)),
    onLaunch: (prefill) => openLaunchSession(ctx, prefill || {}),
  });
  ws = workspace;
  const wrap = workspace.el;
  const showing = () => wrap.isConnected && S.tab === "tasks" && S.taskView === "sessions";
  // "Message agent" while this page shows: its conversation opens here (app.js).
  ctx.runsConversation = (target, options) => {
    if (!showing()) return false;
    workspace.selectExternal(target, options);
    return true;
  };
  // The session list comes from the shared stream: the Sessions sidebar view
  // and this page make one request per tick between them.
  let mounted = false;
  // Leaving the page (or rendering it again) ends this workspace: its window
  // listeners, timers and transcript subscriptions would keep it in memory.
  const stop = () => {
    unsubscribe();
    workspace.destroy();
  };
  const unsubscribe = sessionStream.subscribeSessions((data) => {
    if (!mounted && !wrap.isConnected) return;    // not in the page yet
    mounted = true;
    if (!showing()) {
      if (sessionsTimer === stop) stopSessionsTimer();
      else stop();
      return;
    }
    // A list read for the project before a switch: the next one follows.
    if (data.project && data.project !== S.project?.id) return;
    workspace.applySessions(data.sessions || [], data.groups || []);
  }, { active: showing, immediate: false });
  stopSessionsTimer();
  sessionsTimer = stop;
  setTimeout(() => { if (showing()) sessionStream.refreshSessions().catch(() => {}); }, 120);
  return wrap;
}

function relatedBoard(ctx2, S2, tasks2) {
  const counts = {};
  for (const task of tasks2) counts[task.status] = (counts[task.status] || 0) + 1;
  return h("div", { class: "session-related" },
    h("span", { class: "session-related-label" }, icon("tasks", "sm"), t("tasks.related_board")),
    ...COLUMNS.map((status) => h("span", { class: "board-mini" },
      h("i", { style: { background: statusColor(status) } }),
      statusLabel(status),
      h("b", null, counts[status] || 0))),
    h("span", { class: "spacer" }),
    h("button", { class: "link", onclick: () => ctx2.setTaskView("board") }, t("tasks.open_board"), icon("chevronRight", "sm")));
}

function platformLabel(preset) {
  const id = preset.id || preset.platform;
  const key = `tasks.platform.${id}`;
  const translated = t(key);
  return translated === key ? (preset.label || preset.platform_label || id) : translated;
}

async function launchUser() {
  try {
    const data = await api.me();
    const profile = data?.profile || data || {};
    return String(profile.username || profile.id || profile.name || "");
  } catch {
    return "";
  }
}

function launchStore() {
  try { return globalThis.localStorage || null; } catch { return null; }
}

function launchCatalog(presets, opts = {}) {
  const providers = launchProviders(presets, opts);
  const modelsFor = (preset) => (preset ? modelOptions(preset, providerCapabilities(preset)) : []);
  const effortsFor = (preset, model) => (preset ? modelEfforts(preset, providerCapabilities(preset), model) : []);
  return { providers, modelsFor, effortsFor };
}

function freeWorktrees(worktreeData) {
  return (worktreeData?.worktrees || []).filter((item) => item.managed && !item.main);
}

// Settings › Personal › Coding agents (or the project's), scrolled to the section.
function openPersonalAgents(ctx, section = "personalAgents") {
  if (ctx.openSettingsAt) { ctx.openSettingsAt(section); return; }
  try { localStorage.setItem("ark.settingsTab", section); } catch { /* storage unavailable */ }
  ctx.navigate("settings");
}

// "Run with agent" on a task: a menu next to the button offers the person's
// open sessions in this project (best match first: the task's own or its
// line's, then the most recent) and a new session.  A session gets the task
// at once (POST /api/task-handoff: steer a running one, continue a resting
// one); without open sessions a new session starts as before.
export async function dispatchTaskSession(ctx, unit, anchor = null) {
  if (ctx.S.project?.demo || ctx.S.project?.id === "ark-demo") {
    ctx.toast(t("tasks.demo_disabled"), "info");
    return;
  }
  if (!unit || (unit.type && !isDispatchableUnit(unit))) return;
  const uid = unit.uid || unit.id;
  const data = await api.taskHandoffs({ unit: uid, include_stopped: 1 }).catch(() => null);
  const sessions = data?.sessions || [];
  if (skipMenu(sessions)) { await startTaskSession(ctx, unit); return; }
  const rect = anchor?.getBoundingClientRect?.();
  const launchPrefill = !unit.type || unit.type === "task" ? { task: uid } : ideaSessionPrefill(unit, { title: unit.title, body: unit.body });
  const run = { session: (entry) => handTaskTo(ctx, uid, entry.id), new: () => startTaskSession(ctx, unit), new_dialog: () => openLaunchSession(ctx, launchPrefill) };
  const items = [{ heading: t("tasks.handoff.existing") }];
  for (const entry of handoffEntries(sessions, t)) {
    if (entry.kind === "new") items.push({ separator: true });
    items.push({
      id: entry.kind === "session" ? `session:${entry.id}` : entry.kind, label: entry.label, hint: entry.hint || undefined,
      icon: entry.kind === "session" ? (entry.suggested ? "sparkles" : "terminal") : "plus",
      onClick: () => run[entry.kind](entry),
    });
  }
  openContextMenu({
    x: rect ? rect.left : window.innerWidth / 2 - 120, y: rect ? rect.bottom + 4 : window.innerHeight / 3,
    items, className: "task-handoff-menu", returnFocus: anchor,
  });
}

async function handTaskTo(ctx, uid, sessionId) {
  try {
    const data = await api.taskHandoff(uid, sessionId);
    ctx.toast(handoffToast(data.handoff, t), "ok", {
      duration: 6000,
      action: { label: t("tasks.handoff.open"), onClick: () => {
        ctx.S.selectedSessionId = sessionId;
        ctx.S.sessionThreadMode = "thread";
        if (ctx.navigateWorkspace) ctx.navigateWorkspace("execute", "sessions");
        else { ctx.S.taskView = "sessions"; ctx.refresh?.(); }
      } },
    });
  } catch (err) {
    ctx.toast(err.message, "err");
  }
}

// A new session for the task: starts at once with what this person last
// chose in the dialog for this project (provider, model, reasoning, access,
// worktree), else the first real provider with its defaults.
const startingTasks = new Set(); // one start at a time per task (a slow start used to repeat)

export async function startTaskSession(ctx, unit) {
  const uid = unit.uid || unit.id;
  if (startingTasks.has(uid)) return;
  startingTasks.add(uid);
  const clientRequestId = newRequestId();
  try {
    const isTask = !unit.type || unit.type === "task";
    const [data, presetData, worktreeData, user] = await Promise.all([
      isTask ? api.dispatch(uid) : Promise.resolve({ prompt: ideaSessionPrefill(unit, { title: unit.title, body: unit.body }).prompt }),
      api.sessionPresets().catch(() => ({})), api.worktrees().catch(() => null), launchUser(),
    ]);
    const presets = presetData.presets || [];
    const block = launchBlockFor(ctx, presetData.launch);
    if (block) {
      ctx.toast(block.message, "err");
      return;
    }
    const { providers, modelsFor, effortsFor } = launchCatalog(presets);
    const real = providers.filter((preset) => !preset.demo && preset.id !== "shell");
    if (!real.length) {
      ctx.toast(t("tasks.dispatch_no_agent"), "err");
      openLaunchSession(ctx, { task: uid, notice: t("tasks.dispatch_no_agent") });
      return;
    }
    const free = freeWorktrees(worktreeData).filter((item) => !Number(item.active_count || 0)).map((item) => item.path);
    const remembered = loadLaunchDefaults(launchStore(), user, ctx.S.project?.id);
    const choice = initialChoice({ providers: real, remembered, defaultAccess: defaultSessionAccess(), modelsFor, effortsFor, worktrees: free });
    const session = await api.createSession({
      platform: choice.platform,
      title: autoTitle({ task: unit }) || uid,
      task: uid,
      prompt: data.prompt,
      model: choice.model,
      effort: choice.effort,
      access_mode: choice.access,
      worktree: choice.worktree,
      agent: choice.agent,
      // The account last used here with this agent, else the project's default.
      model_account: initialAccount(real.find((p) => p.id === choice.platform) || {},
        { remembered: remembered.platform === choice.platform ? remembered.account : "" }),
      client_request_id: clientRequestId,
    });
    ctx.S.selectedSessionId = session.session.id;
    ctx.S.taskView = "sessions";
    ctx.S.sessionThreadMode = "thread";
    ctx.toast(t("tasks.dispatch_started_with", { provider: platformLabel(real.find((p) => p.id === choice.platform) || {}) }), "ok");
    await ctx.refresh();
  } catch (err) {
    ctx.toast(err.message, "err");
  } finally {
    startingTasks.delete(uid);
  }
}

// A new session shown where the person is: the Sessions sidebar (app.js
// takes the event; on a narrow window it opens Execute › Runs instead).
function revealSession(ctx, id, { projectId = "" } = {}) {
  const detail = { to: "session", id, ...(projectId ? { projectId } : {}) };
  const event = new CustomEvent(OPEN_AGENT_CONVERSATION, { detail, cancelable: true });
  if (!window.dispatchEvent(event)) return;
  ctx.S.selectedSessionId = id;
  ctx.S.taskView = "sessions";
  ctx.S.sessionThreadMode = "thread";
  ctx.refresh?.();
}

export async function openLaunchSession(ctx, prefill = {}, history = null) {
  if (!prefill?.project && (ctx.S.project?.demo || ctx.S.project?.id === "ark-demo")) {
    openModal({
      title: t("tasks.demo_disabled_title"),
      body: h("div", { class: "notice" }, icon("info", "sm"),
        h("div", null, t("tasks.demo_disabled"))),
      actions: [{ label: t("action.close"), ghost: true }],
    });
    return;
  }
  let presets = [], worktreeData = null, effective = null, user = "", promptsData = null, launchState = null, workersList = [];
  const prefillProject = String(prefill.project || "").trim();
  const presetClient = prefillProject && prefillProject !== (ctx.S.project?.id || "") ? projectApi(prefillProject) : api;
  try {
    const [presetData, worktreeResult, effectiveData, who, library, workersResult] = await Promise.all([
      presetClient.sessionPresets(prefillProject ? { fresh: true } : {}),
      api.worktrees().catch(() => ({ available: false, worktrees: [] })),
      api.effectiveSettings().catch(() => null),
      launchUser(),
      api.prompts().catch(() => null),
      api.workers().catch(() => ({ workers: [] })),
    ]);
    promptsData = library;
    presets = presetData.presets || [];
    launchState = presetData.launch || null;
    worktreeData = worktreeResult; effective = effectiveData; user = who;
    workersList = Array.isArray(workersResult?.workers) ? workersResult.workers : [];
  } catch (err) {
    ctx.toast(err.message, "err");
    return;
  }
  let includePersonal = true;
  const catalogFor = (rows) => launchCatalog(history ? rows.filter((row) => row.id !== "shell") : rows, { includePersonal });
  let catalog = catalogFor(presets);
  if (!catalog.providers.length) {
    openModal({
      title: t("tasks.launch_title"),
      body: h("div", { class: "launch-form" },
        h("div", { class: "full notice" }, icon("alert", "sm"), h("div", null, t("tasks.launch_no_platforms"))),
        h("div", { class: "full" }, h("button", { class: "btn sm", type: "button", onclick: () => openPersonalAgents(ctx) },
          icon("settings", "sm"), t("tasks.launcher.personal_open")))),
      actions: [{ label: t("action.close"), ghost: true }],
    });
    return;
  }
  const projectId = ctx.S.project?.id || "";
  const store = launchStore();
  const remembered = loadLaunchDefaults(store, user, prefillProject || projectId);
  const managedWorktrees = freeWorktrees(worktreeData);
  const pickableWorktrees = managedWorktrees.filter((item) => !Number(item.active_count || 0)).map((item) => item.path);
  const parent = prefill.parent || null;
  const units = ctx.S.units || [];
  const tasks = taskOptions(units);
  const { prompt: draftPrompt, extra: draftExtra } = splitPrefillPrompt(prefill.prompt || "");
  const sourceAvailable = !history || catalog.providers.some((provider) => provider.id === prefill.platform);
  const choice = initialChoice({
    providers: catalog.providers, remembered, prefill: sourceAvailable ? prefill : { ...prefill, model: undefined, effort: undefined }, parent,
    defaultAccess: defaultSessionAccess(),
    modelsFor: catalog.modelsFor, effortsFor: catalog.effortsFor, worktrees: pickableWorktrees,
  });
  const field = (name, label, ...children) => h("div", { class: "field", "data-launch-field": name },
    h("label", null, label), ...children);
  const hint = (text = "") => h("div", { class: "session-hint" }, text);
  const currentPreset = () => catalog.providers.find((item) => item.id === platformSelect.value) || catalog.providers[0];

  // ---- provider
  const providerLabel = (preset) => providerOptionLabel(preset, platformLabel(preset), t);
  const platformSelect = h("select", { class: "select", "aria-label": t("tasks.launch_platform") });
  const platformHint = hint();
  const scopeToggle = h("button", { class: "link launch-scope-toggle", type: "button", title: t("tasks.launcher.scope_toggle_title") });
  const providerRefresh = h("button", { class: "link launch-refresh", type: "button", title: t("tasks.launcher.refresh_providers_title") },
    t("tasks.launcher.refresh_providers"));
  function syncScopeToggle() {
    const show = hasPersonalOnlyProviders(presets) && launchProviders(presets, { includePersonal: false }).length > 0;
    scopeToggle.classList.toggle("hidden", !show);
    scopeToggle.textContent = t(includePersonal ? "tasks.launcher.scope_union" : "tasks.launcher.scope_project_only");
  }
  function fillProviders(selected) {
    platformSelect.replaceChildren(...catalog.providers.map((preset) => h("option", { value: preset.id }, providerLabel(preset))));
    platformSelect.value = catalog.providers.some((preset) => preset.id === selected) ? selected : catalog.providers[0].id;
    syncScopeToggle();
  }

  // ---- model account (D-0064): which account of the agent runs it; the
  // model list follows it (its relay's models and its extra ones).
  const accountSelect = h("select", { class: "select", "aria-label": t("tasks.launcher.account"), "data-launch-account": "" });
  const accountHint = hint();
  const accountField = field("account", t("tasks.launcher.account"), accountSelect, accountHint);
  function fillAccounts(wanted = "") {
    const preset = currentPreset();
    const rows = accountChoices(preset, t);
    accountSelect.replaceChildren(...rows.map((row) => h("option", { value: row.value, disabled: row.disabled }, row.label)));
    accountSelect.value = initialAccount(preset, { prefill: wanted, remembered: remembered.platform === preset?.id ? remembered.account : "" });
    accountField.classList.toggle("hidden", !rows.length);
    accountHint.textContent = !rows.length ? "" : (isPersonalOnlyPreset(preset) ? t("tasks.launcher.account_personal_only_hint") : (preset?.default_account ? t("tasks.launcher.account_default_hint") : ""));
  }

  // ---- model
  const modelSelect = h("select", { class: "select", "aria-label": t("tasks.launch_model") });
  const customModel = h("input", { class: "input hidden", placeholder: t("tasks.launcher.model_custom_placeholder"), autocomplete: "off", spellcheck: "false" });
  const accountModels = (preset) => accountModelOptions(catalog.modelsFor(preset),
    accountField.classList.contains("hidden") ? null : chosenAccountOption(preset, accountSelect.value), t);
  function fillModels(model = "", custom = false) {
    const preset = currentPreset();
    const caps = providerCapabilities(preset);
    const options = accountModels(preset);
    const rows = modelChoices(options, { t, defaultModel: caps.default_model });
    modelSelect.replaceChildren(...rows.map((row) => h("option", { value: row.value }, row.label)));
    const known = rows.some((row) => row.value === model && row.value !== CUSTOM_MODEL);
    modelSelect.value = model ? (known ? model : CUSTOM_MODEL) : (custom ? CUSTOM_MODEL : "");
    customModel.value = modelSelect.value === CUSTOM_MODEL ? model : "";
    customModel.classList.toggle("hidden", modelSelect.value !== CUSTOM_MODEL);
  }
  const chosenModel = () => (modelSelect.value === CUSTOM_MODEL ? customModel.value.trim() : modelSelect.value);

  // ---- reasoning
  const effortSelect = h("select", { class: "select", "aria-label": t("tasks.launcher.effort") });
  const effortField = field("effort", t("tasks.launcher.effort"), effortSelect);
  function fillEfforts(effort = effortSelect.value) {
    const preset = currentPreset();
    const caps = providerCapabilities(preset);
    const model = chosenModel();
    const efforts = catalog.effortsFor(preset, model);
    const rows = effortChoices(efforts, { t, fallback: defaultEffort(accountModels(preset), caps, model) });
    effortSelect.replaceChildren(...rows.map((row) => h("option", { value: row.value }, row.label)));
    effortSelect.value = efforts.includes(effort) ? effort : "";
    effortField.classList.toggle("hidden", !rows.length);
  }

  // ---- access
  const accessName = `launch-access-${Date.now()}`;
  const accessBox = h("div", { class: "launch-access", role: "radiogroup", "aria-label": t("tasks.launcher.access") });
  function fillAccess(access) {
    const modes = accessChoices(currentPreset());
    const value = modes.includes(access) ? access : modes[0];
    accessBox.replaceChildren(...modes.map((mode) => h("label", { class: `launch-access-option ${mode === "full_access" ? "risky" : ""}`.trim() },
      h("input", { type: "radio", name: accessName, value: mode, checked: mode === value }),
      h("span", null, h("b", null, t(`tasks.launcher.access_${mode}_title`)), h("small", null, t(`tasks.launcher.access_${mode}_line`))))));
  }
  const chosenAccess = () => accessBox.querySelector("input:checked")?.value || "read_only";

  // ---- task
  const taskListId = `ark-launch-tasks-${Date.now()}`;
  const taskInput = h("input", { class: "input", list: taskListId, placeholder: t("tasks.launcher.task_placeholder"), autocomplete: "off" });
  const taskList = h("datalist", { id: taskListId }, tasks.map((task) => h("option", { value: task.label })));
  const taskClear = h("button", { class: "icon-btn launch-task-clear", type: "button", title: t("tasks.launcher.task_clear"), "aria-label": t("tasks.launcher.task_clear") }, icon("x", "sm"));
  const taskHint = hint();
  const initialTask = contextTask({ prefill, parent, selectedId: ctx.S.drawerOpen ? ctx.S.selectedId : "", units });
  const initialTaskOption = tasks.find((task) => task.uid === initialTask);
  taskInput.value = initialTaskOption ? initialTaskOption.label : initialTask;
  const chosenTask = () => parseTaskValue(taskInput.value, tasks) || (/^[A-Za-z]+-\d+$/.test(taskInput.value.trim()) ? taskInput.value.trim() : "");
  const chosenTaskUnit = () => units.find((unit) => unit.uid === chosenTask()) || null;

  // ---- prompt
  const promptArea = h("textarea", { class: "textarea", style: { minHeight: "88px" }, placeholder: t("tasks.launcher.prompt_placeholder") });
  promptArea.value = draftPrompt;

  // ---- start (T-0121): what the session does first, from the Home prompt
  // library; the server's facts choose the default (GET /api/agent-sessions/start).
  const promptLanguage = promptLang(getLang());
  // A Home card outside the library (the ARK config prompt) is offered
  // as a start option when the dialog opens from it.
  const extraStart = prefill.startEntry && prefill.startEntry.id ? [prefill.startEntry] : [];
  const startEntries = [...extraStart, ...libraryEntries(promptsData || {})].map((e) => ({ ...e, title: entryTitle(e, promptLanguage) }));
  const startChoices = startOptions(startEntries, effectivePins(promptsData ? promptsData.pins : null));
  const startSelect = h("select", { class: "select", "aria-label": t("tasks.launcher.start") },
    ...startChoices.map((o) => h("option", { value: o.id }, o.id === START_FREE ? t("tasks.launcher.start_free") : o.title)));
  const startPreviewLine = h("div", { class: "session-hint", "data-launch-start-preview": "" });
  const ancestryPreview = h("div", { class: "launch-ancestry-host hidden", "data-launch-ancestry-preview": "" });
  let startServer = null, startTouched = false, startSeq = 0;
  const chosenStart = () => startChoices.find((o) => o.id === startSelect.value) || startChoices[startChoices.length - 1];
  function syncStart({ reset = false } = {}) {
    if (reset && !startTouched) {
      startSelect.value = defaultStartMode({ server: startServer, task: chosenTask(), remembered: remembered.start, options: startChoices });
    }
    startPreviewLine.textContent = startPreview({ mode: startSelect.value, option: chosenStart(), server: startServer, task: chosenTask(), prompt: promptArea.value, t });
    syncAncestryPreview(ancestryPreview, chosenTask() ? startServer?.ancestry : null, { onOpenUnit: (uid) => ctx.openUnit?.(uid) });
    promptArea.placeholder = startPlaceholder({ mode: startSelect.value, option: chosenStart(), task: chosenTask(), t });
  }
  async function loadStart() {
    const seq = ++startSeq;
    syncStart({ reset: true });
    try {
      const data = await api.sessionStart(chosenTask());
      if (seq === startSeq) {
        startServer = data;
        syncStart({ reset: true });
      }
    } catch { /* an older server: no facts, the default stays */ }
  }
  startSelect.addEventListener("change", () => { startTouched = true; syncStart(); });
  // Opened from a Home prompt card ("Run in an ARK session"): that prompt is the start.
  if (prefill.start && startChoices.some((o) => o.id === prefill.start)) {
    startSelect.value = prefill.start;
    startTouched = true;
  }

  // ---- advanced
  const titleInput = h("input", { class: "input", maxlength: "160" });
  const worktreeSelect = h("select", { class: "select" },
    h("option", { value: "" }, t("tasks.launcher.no_worktree")),
    ...managedWorktrees.map((item) => h("option", {
      value: item.path,
      disabled: Number(item.active_count || 0) > 0,
    }, t(item.clean ? "tasks.launcher.wt_option_clean" : "tasks.launcher.wt_option_changed",
      { branch: item.branch || item.name, n: item.dirty || 0 })
      + (item.active_count ? t("tasks.launcher.wt_option_active", { n: item.active_count }) : ""))));
  const worktreeNote = hint();
  const cwdInput = h("input", { class: "input", placeholder: t("tasks.launcher.workspace_root") });
  const cwdHint = hint(t("tasks.launch_cwd_hint"));
  const agentSelect = h("select", { class: "select" });
  const agentHint = hint();
  const agentField = field("agent", t("tasks.launcher.agent"), agentSelect, agentHint);
  const extraArea = h("textarea", { class: "textarea", style: { minHeight: "72px" } });
  extraArea.value = draftExtra;
  const extraField = h("div", { class: `field full ${draftExtra ? "" : "hidden"}`.trim(), "data-launch-field": "extra" },
    h("label", null, t("tasks.launcher.extra")), extraArea, hint(t("tasks.launcher.extra_hint")));

  function fillAgents(agent = agentSelect.value) {
    const preset = currentPreset();
    const list = agentChoices(preset, { worktree: worktreeSelect.value });
    agentSelect.replaceChildren(h("option", { value: "" }, t("tasks.launcher.agent_none")),
      ...list.map((item) => h("option", { value: item.id, title: item.description || "" },
        item.description ? `${item.label || item.id} — ${item.description}` : (item.label || item.id))));
    agentSelect.value = list.some((item) => item.id === agent) ? agent : "";
    agentField.classList.toggle("hidden", !list.length);
    agentHint.textContent = preset?.id === "codex" ? t("tasks.launcher.agent_hint_codex") : t("tasks.launcher.agent_hint_claude");
  }

  function syncWorktree() {
    const target = managedWorktrees.find((item) => item.path === worktreeSelect.value) || null;
    cwdInput.disabled = Boolean(target);
    cwdInput.placeholder = target
      ? t("tasks.launcher.worktree_root", { path: target.path }) : t("tasks.launcher.workspace_root");
    if (target) {
      cwdHint.textContent = t("tasks.launcher.worktree_cwd_hint");
      worktreeNote.textContent = t(target.clean ? "tasks.launcher.wt_note_clean" : "tasks.launcher.wt_note_dirty",
        { branch: target.branch || target.name, head: target.head || "—", n: target.dirty || 0 })
        + (target.active_count ? t("tasks.launcher.wt_note_busy") : "");
      worktreeNote.classList.toggle("danger", Number(target.dirty || 0) > 0);
    } else {
      cwdHint.textContent = t("tasks.launch_cwd_hint");
      worktreeNote.textContent = worktreeData?.available ? t("tasks.launcher.no_worktree_note_short") : t("tasks.launcher.no_git");
      worktreeNote.classList.remove("danger");
    }
    fillAgents();
  }

  function syncTitle() {
    titleInput.placeholder = autoTitle({ task: chosenTaskUnit(), prompt: promptArea.value }) || t("common.untitled");
    taskHint.textContent = taskInput.value.trim() && !chosenTask() ? t("tasks.launcher.task_unknown") : "";
    taskHint.classList.toggle("danger", Boolean(taskHint.textContent));
  }

  function syncPlatform() {
    const preset = currentPreset();
    if (isPersonalOnlyPreset(preset)) { platformHint.textContent = t("tasks.launcher.platform_personal_only_hint"); return; }
    const key = `tasks.launcher.platform_hint.${preset.id}`;
    const text = t(key);
    platformHint.textContent = text === key ? "" : text;
  }
  const applyCatalog = (keepModel = "", keepEffort = "") => {
    fillProviders(platformSelect.value); syncPlatform(); fillAccounts(accountSelect.value);
    fillModels(keepModel); fillEfforts(keepEffort); fillAccess(chosenAccess()); fillAgents();
  };
  scopeToggle.addEventListener("click", () => {
    includePersonal = !includePersonal; catalog = catalogFor(presets); applyCatalog(chosenModel(), effortSelect.value);
  });

  platformSelect.addEventListener("change", () => {
    const keep = chosenAccess();
    syncPlatform();
    fillAccounts("");
    fillModels("");
    fillEfforts("");
    fillAccess(keep);
    fillAgents("");
  });
  accountSelect.addEventListener("change", () => {
    fillModels(chosenModel(), modelSelect.value === CUSTOM_MODEL);
    fillEfforts();
  });
  modelSelect.addEventListener("change", () => {
    customModel.classList.toggle("hidden", modelSelect.value !== CUSTOM_MODEL);
    if (modelSelect.value === CUSTOM_MODEL) customModel.focus();
    fillEfforts();
  });
  customModel.addEventListener("change", () => fillEfforts());
  worktreeSelect.addEventListener("change", syncWorktree);
  taskInput.addEventListener("input", syncTitle);
  taskClear.addEventListener("click", () => { taskInput.value = ""; syncTitle(); loadStart(); taskInput.focus(); });
  taskInput.addEventListener("change", loadStart);
  promptArea.addEventListener("input", () => { syncTitle(); syncStart(); });
  providerRefresh.addEventListener("click", async () => {
    providerRefresh.disabled = true;
    try {
      // Re-probed for the session composers too (session-presets.js).
      presets = (prefillProject && prefillProject !== projectId ? await presetClient.sessionPresets({ fresh: true }) : await loadSessionPresets(ctx.S, { refresh: true }))?.presets || presets;
      const refreshed = catalogFor(presets);
      if (!refreshed.providers.length) throw new Error(t("tasks.launch_no_platforms"));
      catalog = refreshed;
      applyCatalog(chosenModel(), effortSelect.value);
      ctx.toast(t("tasks.launcher.providers_refreshed"), "ok");
    } catch (err) {
      ctx.toast(err.message, "err");
    } finally {
      providerRefresh.disabled = false;
    }
  });

  fillProviders(choice.platform);
  syncPlatform();
  fillAccounts(sourceAvailable ? prefill.model_account || "" : "");
  fillModels(choice.model, choice.custom);
  fillEfforts(choice.effort);
  fillAccess(choice.access);
  worktreeSelect.value = choice.worktree;
  agentSelect.value = choice.agent;
  syncWorktree();
  fillAgents(choice.agent);
  titleInput.value = prefill.title || (parent ? t("tasks.launcher.subagent_title", { parent: parent.title || t("common.untitled") }) : "");
  cwdInput.value = prefill.cwd || (parent && parent.cwd !== "." ? parent.cwd : "");
  syncTitle();
  loadStart();

  const personalNeeded = effective?.agents?.personal_config_required;
  const switchedOff = disabledProviders(presets);
  const offByProject = switchedOff.some((preset) => preset.disabled === "project");
  const setupNote = personalNeeded ? t("tasks.launcher.personal_needed")
    : switchedOff.length ? t(offByProject ? "tasks.launcher.disabled_project" : "tasks.launcher.disabled_providers",
      { names: switchedOff.map((preset) => platformLabel(preset)).join(t("tasks.launcher.list_sep")) }) : "";
  const setupTarget = !personalNeeded && offByProject ? "projectAgents" : "personalAgents";
  const worktreeField = field("worktree", t("tasks.launcher.worktree"), worktreeSelect, worktreeNote);
  const cwdField = field("cwd", t("tasks.launch_cwd"), cwdInput, cwdHint);
  const titleField = field("title", t("tasks.launch_title_label"), titleInput, hint(t("tasks.launcher.title_hint")));
  const taskField = h("div", { class: "field", "data-launch-field": "task" }, h("label", null, t("tasks.launcher.task")),
    h("div", { class: "launch-task-row" }, taskInput, taskClear), taskList, taskHint);
  const startField = h("div", { class: "field", "data-launch-field": "start" }, h("label", null, t("tasks.launcher.start")), startSelect, startPreviewLine, ancestryPreview);
  const accessField = h("div", { class: "field full", "data-launch-field": "access" }, h("label", null, t("tasks.launcher.access")), accessBox);
  const promptField = h("div", { class: "field full", "data-launch-field": "prompt" }, h("label", null, t("tasks.launcher.prompt")), promptArea);

  // ---- Special session type selector: Standard Server Session vs Remote Computer Session (T-0247)
  let sessionType = (prefill.session_type === "remote_worker" || prefill.worker_id) ? "remote_worker" : "standard";
  const desktopWorker = typeof window !== "undefined" ? window.__ARK_DESKTOP__?.worker || null : null;
  let localBridgeInfo = null;
  let launchManualTok = "";
  const serverOrigin = typeof window !== "undefined" && window.location?.origin ? window.location.origin : "https://ark.example.com";
  const workerCmdPre = h("pre", { class: "launch-worker-cmd" });
  let preferredDevices = [...(Array.isArray(prefill.preferred_devices) ? prefill.preferred_devices : [])];
  const preferredDevicesHost = h("div", { class: "field full", "data-launch-field": "preferred_devices" });
  const renderPreferredBox = () => {
    preferredDevicesHost.replaceChildren(
      h("label", null, t("devices.preferred_label")),
      renderPreferredDevicesPicker({ devices: workersList, selected: preferredDevices, onChange: (next) => { preferredDevices = next; renderPreferredBox(); } }),
    );
  };
  const syncCmdPre = () => { workerCmdPre.textContent = tunnelConnectCommand(serverOrigin, launchManualTok); };
  syncCmdPre();
  const workerSelect = h("select", { class: "select", "aria-label": t("tasks.launcher.worker_select") });
  const workerRefreshBtn = h("button", { class: "ghost-btn sm", type: "button" }, icon("refresh", "sm"), t("action.refresh"));
  const workerStatusHint = hint();
  const workerLocalHost = h("div", { class: "launch-worker-local" });
  const workerCmdMint = h("button", {
    class: "ghost-btn sm", type: "button",
    onclick: async () => {
      try { const res = await api.workerToken({ name: "cli" }); launchManualTok = res?.token || ""; syncCmdPre(); ctx.toast(t("session.sidebar.worker_token_ready"), "ok"); } catch (err) { ctx.toast(err.message, "err"); }
    },
  }, t("session.sidebar.worker_mint_cmd"));
  const workerCmdCopy = h("button", {
    class: "ghost-btn sm", type: "button",
    onclick: async () => { const ok = await copyText(workerCmdPre.textContent || ""); ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err"); },
  }, icon("copy", "sm"), t("action.copy"));
  const workerSetupBox = h("details", { class: "launch-worker-setup ssb-worker-manual" },
    h("summary", { class: "ssb-worker-manual-sum muted" }, t("session.sidebar.worker_manual_toggle")),
    h("div", { class: "launch-worker-setup-head" },
      h("span", { class: "muted" }, t("tasks.launcher.worker_cmd_hint")),
      h("div", { class: "row tight" }, workerCmdMint, workerCmdCopy)),
    workerCmdPre);
  const workerPanel = h("div", { class: "field full launch-worker-panel", "data-launch-field": "remote_worker" },
    h("label", null, t("tasks.launcher.worker_select")),
    h("div", { class: "launch-worker-row" }, workerSelect, workerRefreshBtn),
    workerStatusHint,
    workerLocalHost,
    workerSetupBox);

  const onlineWorkers = () => workersList.filter((w) => w && w.online);
  const stdTypeBtn = h("button", { class: "launch-type-btn", type: "button", dataset: { sessionType: "standard" } },
    icon("spark", "sm"), h("span", null, t("tasks.launcher.type_standard")));
  const workerOnlineCount = h("span", { class: "launch-type-pill" });
  const remoteTypeBtn = h("button", { class: "launch-type-btn", type: "button", dataset: { sessionType: "remote_worker" } },
    icon("link", "sm"), h("span", null, t("tasks.launcher.type_remote_worker")), workerOnlineCount);
  const typeSwitcher = h("div", { class: "field full launch-type-field", "data-launch-field": "session_type" },
    h("label", { class: "launch-type-label-row" }, h("span", null, t("tasks.launcher.session_type")), buildSessionTypeHelpIcon()),
    h("div", { class: "launch-type-bar", role: "group", "aria-label": t("tasks.launcher.session_type") }, stdTypeBtn, remoteTypeBtn));

  let localBridgeBusy = false;

  async function launchStartLocalDevice({
    allowAccess = null,
    dir = null,
    dirs = null,
    addDir = null,
    removeDir = null,
    allowUnrestrictedFs = null,
    allowExec = null,
    toastKey = "",
  } = {}) {
    if (!desktopWorker?.start) {
      ctx.toast(t("session.sidebar.worker_desktop_needed"), "err");
      return;
    }
    if (localBridgeBusy) return;
    localBridgeBusy = true;
    workerSelect.disabled = true;
    renderLocalDeviceCard();
    try {
      const cur = localBridgeInfo || (await desktopWorker.status().catch(() => null)) || {};
      const nextAllow = allowAccess != null ? Boolean(allowAccess) : Boolean(cur.allowAccess);
      const effUnrestricted = typeof allowUnrestrictedFs === "boolean" ? allowUnrestrictedFs : Boolean(cur.allowUnrestrictedFs);
      const flags = { ...(typeof allowUnrestrictedFs === "boolean" ? { allowUnrestrictedFs } : {}), ...(typeof allowExec === "boolean" ? { allowExec } : {}) };
      const curDirs = normalizeWorkerDirs(cur).dirs;
      const targetDirs = Array.isArray(dirs) ? dirs : (dir ? [dir] : (curDirs.length ? curDirs : null));
      if (Array.isArray(targetDirs) && targetDirs.length === 0 && !effUnrestricted) {
        localBridgeInfo = await desktopWorker.start({ dirs: [], ...(removeDir ? { removeDir } : {}), allowAccess: false, ...flags });
        const res = await api.workers().catch(() => null);
        if (res && Array.isArray(res.workers)) workersList = res.workers;
        fillWorkers(""); renderLocalDeviceCard();
        ctx.toast(t(toastKey || "session.sidebar.worker_dir_removed_toast"), "ok");
        return;
      }
      const name = cur.name || cur.hostname || "";
      const workerId = cur.workerId || "";
      const tokRes = await api.workerToken({ name, worker_id: workerId, persistent: nextAllow });
      const startOpts = {
        dir: addDir || (Array.isArray(targetDirs) ? targetDirs[0] : "") || (effUnrestricted ? "" : (cur.dir || cur.defaultDir || "")),
        token: tokRes?.token || "", name: tokRes?.name || name, workerId: tokRes?.worker_id || workerId, allowAccess: nextAllow, ...flags,
        ...(Array.isArray(targetDirs) ? { dirs: targetDirs } : {}), ...(addDir ? { addDir } : {}), ...(removeDir ? { removeDir } : {}),
      };
      localBridgeInfo = await desktopWorker.start(startOpts);
      const expectedId = localBridgeInfo?.workerId || workerId;
      const polled = await waitForWorkerRoots(api, expectedId, {
        expectedDir: addDir || "", removedDir: removeDir || "",
        expectedUnrestricted: typeof allowUnrestrictedFs === "boolean" ? allowUnrestrictedFs : null,
        expectedExec: typeof allowExec === "boolean" ? allowExec : null,
      });
      if (polled.workers.length) workersList = polled.workers;
      fillWorkers(removeDir ? workerSelect.value : expectedId); renderLocalDeviceCard();
      ctx.toast(t(toastKey || (nextAllow ? "session.sidebar.worker_allow_on_toast" : "session.sidebar.worker_attached_toast")), "ok");
    } catch (err) {
      ctx.toast(err?.message || String(err), "err");
    } finally {
      localBridgeBusy = false;
      workerSelect.disabled = false;
      renderLocalDeviceCard();
    }
  }

  function renderLocalDeviceCard() {
    clear(workerLocalHost);
    const online = onlineWorkers();
    const allowOn = Boolean(localBridgeInfo?.allowAccess);
    const localRunning = Boolean(localBridgeInfo?.running || online.some((w) => isLocalWorker(w, localBridgeInfo)));
    workerLocalHost.appendChild(renderLocalWorkerCard({
      bridge: desktopWorker,
      info: localBridgeInfo,
      busy: localBridgeBusy,
      onlineWorkers: online,
      onToggleAllow: async (checked) => {
        if (checked) {
          await launchStartLocalDevice({ allowAccess: true });
        } else {
          if (localBridgeBusy) return;
          localBridgeBusy = true;
          workerSelect.disabled = true;
          renderLocalDeviceCard();
          try {
            localBridgeInfo = await desktopWorker.stop();
            await new Promise((r) => setTimeout(r, 250));
            const res = await api.workers().catch(() => null);
            if (res && Array.isArray(res.workers)) workersList = res.workers;
            fillWorkers("");
            ctx.toast(t("session.sidebar.worker_allow_off_toast"), "ok");
          } catch (err) {
            ctx.toast(err?.message || String(err), "err");
          } finally {
            localBridgeBusy = false;
            workerSelect.disabled = false;
            renderLocalDeviceCard();
          }
        }
      },
      onAddDir: async () => {
        if (localBridgeBusy) return;
        try {
          const cur = localBridgeInfo || (await desktopWorker.status().catch(() => null)) || {};
          const { dirs } = normalizeWorkerDirs(cur);
          const picked = await desktopWorker.pickDir(dirs[dirs.length - 1] || cur.defaultDir || "");
          if (!picked) return;
          const merged = mergeAddedDir(dirs, picked);
          if (!merged.added) {
            ctx.toast(t("session.sidebar.worker_dir_exists"));
            return;
          }
          if (localRunning || allowOn) {
            await launchStartLocalDevice({
              dirs: merged.dirs,
              addDir: picked,
              allowAccess: allowOn,
              toastKey: "session.sidebar.worker_dir_added_toast",
            });
          } else {
            localBridgeInfo = patchBridgeDirs(cur, merged.dirs);
            renderLocalDeviceCard();
          }
        } catch (err) {
          ctx.toast(err?.message || String(err), "err");
        }
      },
      onRemoveDir: async (target) => {
        if (localBridgeBusy) return;
        try {
          const cur = localBridgeInfo || (await desktopWorker.status().catch(() => null)) || {};
          const { dirs } = normalizeWorkerDirs(cur);
          const nextDirs = removeDirAt(dirs, target);
          if (localRunning || allowOn) {
            await launchStartLocalDevice({
              dirs: nextDirs,
              removeDir: target,
              allowAccess: nextDirs.length > 0 || Boolean(cur.allowUnrestrictedFs) ? allowOn : false,
              toastKey: "session.sidebar.worker_dir_removed_toast",
            });
          } else {
            localBridgeInfo = patchBridgeDirs(cur, nextDirs);
            renderLocalDeviceCard();
          }
        } catch (err) {
          ctx.toast(err?.message || String(err), "err");
        }
      },
      onToggleUnrestrictedFs: (checked) => launchStartLocalDevice({
        allowAccess: allowOn || checked, allowUnrestrictedFs: checked,
        toastKey: checked ? "session.sidebar.worker_unrestricted_on_toast" : "session.sidebar.worker_unrestricted_off_toast",
      }),
      onToggleExec: (checked) => {
        if (localRunning || allowOn) {
          launchStartLocalDevice({ allowAccess: allowOn, allowExec: checked, toastKey: checked ? "session.sidebar.worker_exec_on_toast" : "session.sidebar.worker_exec_off_toast" });
        } else {
          localBridgeInfo = { ...(localBridgeInfo || {}), allowExec: checked }; renderLocalDeviceCard();
        }
      },
    }));
  }

  function fillWorkers(keepId = workerSelect.value || prefill.worker_id || "") {
    renderPreferredBox();
    const online = onlineWorkers();
    const onlinePcCount = groupTunnelDevices(online).length;
    const localOnline = online.some((w) => isLocalWorker(w, localBridgeInfo));
    workerOnlineCount.textContent = onlinePcCount
      ? t("tasks.launcher.worker_online_n", { n: onlinePcCount })
      : t("tasks.launcher.worker_none_short");
    workerOnlineCount.classList.toggle("is-online", onlinePcCount > 0);
    const opts = [];
    if (desktopWorker && !localOnline) {
      opts.push(h("option", { value: "__this_device__" },
        t("session.sidebar.worker_this_device_opt", { name: localBridgeInfo?.name || localBridgeInfo?.hostname || t("session.sidebar.worker_this_device") })));
    }
    if (!workersList.length && !opts.length) {
      workerSelect.replaceChildren(h("option", { value: "" }, t("tasks.launcher.worker_empty_opt")));
      workerSelect.value = "";
      workerStatusHint.textContent = t("tasks.launcher.worker_empty_hint");
      return;
    }
    for (const w of visibleWorkerOptions(workersList, keepId)) {
      const here = isLocalWorker(w, localBridgeInfo);
      const st = here
        ? `${t("session.sidebar.worker_this_device")} · ${t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline")}`
        : t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline");
      const label = `${w.name || w.id} · ${w.os || "?"}/${w.arch || "?"}${w.root_name ? ` · ${w.root_name}` : ""} · ${st}`;
      opts.push(h("option", { value: w.id, disabled: !w.online }, label));
    }
    workerSelect.replaceChildren(...opts);
    const target = online.find((w) => w.id === keepId) || online[0] || null;
    workerSelect.value = target ? target.id : (opts[0]?.value || "");
    if (target) {
      workerStatusHint.textContent = t("tasks.launcher.worker_selected_hint", {
        files: target.synced_files ?? 0,
        exec: target.allow_exec ? t("tasks.launcher.worker_exec_on") : t("tasks.launcher.worker_exec_off"),
      });
    } else if (desktopWorker) {
      workerStatusHint.textContent = t("session.sidebar.worker_pick_this_hint");
    } else {
      workerStatusHint.textContent = t("tasks.launcher.worker_all_offline");
    }
  }

  function syncSessionType() {
    const isRemote = sessionType === "remote_worker";
    stdTypeBtn.classList.toggle("is-active", !isRemote);
    remoteTypeBtn.classList.toggle("is-active", isRemote);
    stdTypeBtn.setAttribute("aria-pressed", String(!isRemote));
    remoteTypeBtn.setAttribute("aria-pressed", String(isRemote));
    workerPanel.classList.toggle("hidden", !isRemote);
    worktreeField.classList.toggle("hidden", isRemote);
    cwdField.classList.toggle("hidden", isRemote);
  }

  stdTypeBtn.addEventListener("click", () => { sessionType = "standard"; syncSessionType(); });
  remoteTypeBtn.addEventListener("click", () => { sessionType = "remote_worker"; syncSessionType(); });
  workerSelect.addEventListener("change", () => {
    if (workerSelect.value === "__this_device__") {
      launchStartLocalDevice();
      return;
    }
    fillWorkers(workerSelect.value);
  });
  workerRefreshBtn.addEventListener("click", async () => {
    workerRefreshBtn.disabled = true;
    try {
      const [res, bInfo] = await Promise.all([
        api.workers(),
        desktopWorker?.status ? desktopWorker.status().catch(() => null) : Promise.resolve(null),
      ]);
      workersList = Array.isArray(res?.workers) ? res.workers : [];
      if (bInfo) localBridgeInfo = bInfo;
      fillWorkers(workerSelect.value);
      renderLocalDeviceCard();
    } catch (err) {
      ctx.toast(err.message, "err");
    } finally {
      workerRefreshBtn.disabled = false;
    }
  });
  if (desktopWorker?.status) {
    desktopWorker.status().then((info) => {
      localBridgeInfo = info;
      fillWorkers(workerSelect.value || prefill.worker_id || "");
      renderLocalDeviceCard();
    }).catch(() => renderLocalDeviceCard());
  } else {
    renderLocalDeviceCard();
  }
  fillWorkers(prefill.worker_id || "");
  syncSessionType();

  const block = launchBlockFor(ctx, launchState);
  const launchPlan = launchDialogPlan({
    simpleMode: simpleModeActive(ctx), prefill, draftExtra, hasSelectedTask: Boolean(taskInput.value.trim()),
    startNeedsAttention: Boolean(startSelect.value && startSelect.value !== START_FREE && startSelect.value !== "continue"),
    hasOnlineWorkers: onlineWorkers().length > 0,
  });
  const platformField = field("platform", t("tasks.launch_platform"), platformSelect,
    h("div", { class: "session-hint launch-platform-hint" }, platformHint, launchPlan.showPlatformExtras ? scopeToggle : null, launchPlan.showPlatformExtras ? providerRefresh : null));
  const fieldMap = {
    type: typeSwitcher, worker: workerPanel, platform: platformField, account: accountField,
    model: field("model", t("tasks.launch_model"), modelSelect, customModel), effort: effortField,
    task: taskField, start: startField, access: accessField, preferred_devices: preferredDevicesHost,
    prompt: promptField, title: titleField, worktree: worktreeField, cwd: cwdField, agent: agentField, extra: extraField,
  };
  const advanced = h("details", { class: "launch-advanced full", "data-launch-advanced": "", open: launchPlan.advancedOpen || undefined },
    h("summary", null, t("tasks.launcher.advanced")),
    h("div", { class: "launch-form launch-advanced-body" }, ...launchPlan.advancedKeys.map((k) => fieldMap[k])));
  const body = h("div", { class: "launch-form", "data-launch-ui-mode": simpleModeActive(ctx) ? "simple" : "full" },
    block ? h("div", { class: "full launch-inline-notice", "data-launch-blocked": block.code }, icon("shield", "sm"),
      h("span", null, block.message)) : null,
    setupNote
      ? h("div", { class: "full launch-inline-notice", "data-launch-personal": "" }, icon("alert", "sm"),
        h("span", null, setupNote),
        h("button", { class: "link", type: "button", onclick: () => openPersonalAgents(ctx, setupTarget) },
          t(setupTarget === "projectAgents" ? "tasks.launcher.project_open" : "tasks.launcher.personal_open")))
      : null,
    history?.details,
    prefill.notice ? h("div", { class: "full launch-inline-notice" }, icon("info", "sm"), h("span", null, prefill.notice)) : null,
    parent ? h("div", { class: "full launch-inline-notice" }, icon("plus", "sm"),
      h("span", null, t("tasks.launcher.subagent_of", { parent: parent.title || parent.id }))) : null,
    ...launchPlan.topKeys.map((k) => fieldMap[k]),
    advanced,
    h("div", { class: "full launch-safety" }, icon("shield", "sm"),
      h("span", null, t("tasks.launcher.safety_short")),
      launchPlan.showSafetyMore ? h("details", { class: "launch-more" }, h("summary", null, t("tasks.launcher.learn_more")),
        h("p", null, t("tasks.launcher.safety_note"))) : null));

  // Every click of this dialog sends the same id: the server starts one
  // session for it (routes_sessionlaunch.go), even if a click repeats.
  const clientRequestId = newRequestId();
  const launchAction = {
    label: t(history ? "ctx.start_seeded" : "tasks.launch_start"),
    primary: true,
    disabled: Boolean(block),
    onClick: async () => {
      const platform = platformSelect.value;
      const model = chosenModel();
      if (modelSelect.value === CUSTOM_MODEL && !model) {
        ctx.toast(t("tasks.launcher.model_custom_empty"), "err");
        customModel.focus();
        return false;
      }
      const typedTask = taskInput.value.trim();
      const task = chosenTask();
      if (typedTask && !task) {
        ctx.toast(t("tasks.launcher.task_unknown"), "err");
        taskInput.focus();
        return false;
      }
      const prompt = promptArea.value.trim();
      const startOption = chosenStart();
      if (startOption.unit && !task) {
        ctx.toast(t("tasks.launcher.start_preview.continue_pick"), "err");
        taskInput.focus();
        return false;
      }
      const startEntry = startEntries.find((e) => e.id === startOption.id) || null;
      const start = startRequest(startOption, startEntry
        ? sessionStartText(startEntry, ctx.S.project, { lang: promptLanguage, unit: task, user }) : "");
      const isRemoteWorker = sessionType === "remote_worker";
      if (isRemoteWorker && workerSelect.value === "__this_device__") {
        await launchStartLocalDevice();
      }
      const workerId = isRemoteWorker && workerSelect.value !== "__this_device__" ? workerSelect.value : "";
      if (isRemoteWorker && !workerId) {
        ctx.toast(t("tasks.launcher.worker_required"), "err");
        return false;
      }
      const worktree = isRemoteWorker ? "" : worktreeSelect.value;
      const effort = effortField.classList.contains("hidden") ? "" : effortSelect.value;
      const access = chosenAccess();
      const agent = agentField.classList.contains("hidden") ? "" : agentSelect.value;
      const account = accountField.classList.contains("hidden") ? "" : (accountSelect.value || ACCOUNT_SERVER);
      try {
        const targetProjectId = String(prefill.project || "").trim() || projectId;
        const create = history?.submit || (
          targetProjectId && targetProjectId !== projectId
            ? (body) => projectApi(targetProjectId).createSession(body)
            : api.createSession
        );
        const data = await create({
          platform,
          title: titleInput.value.trim() || autoTitle({ task: chosenTaskUnit(), prompt }) || (startOption.id === prefill.start ? startOption.title : ""),
          model,
          effort,
          access_mode: access,
          agent,
          model_account: account,
          task,
          cwd: (worktree || isRemoteWorker) ? "" : cwdInput.value.trim(),
          worktree,
          worker_id: workerId, preferred_devices: preferredDevices,
          session_type: sessionType,
          prompt: firstMessage(prompt, extraField.classList.contains("hidden") ? "" : extraArea.value),
          parent_id: parent?.id || "",
          start,
          client_request_id: clientRequestId,
        });
        saveLaunchDefaults(store, user, projectId, { platform, model, effort, access, worktree, agent, account, start: startOption.id });
        rememberSessionChoice({ platform, model });
        ctx.toast(t(history ? "ctx.seeded" : "tasks.launch_started"), "ok");
        if (history) {
          history.opened(data.session.id);
          return true;
        }
        try { prefill.onLaunched?.(data.session); } catch { /* ignore */ }
        if (prefill.reveal === "sidebar") {
          revealSession(ctx, data.session.id, { projectId: targetProjectId });
          return true;
        }
        ctx.S.selectedSessionId = data.session.id;
        ctx.S.taskView = "sessions";
        ctx.S.sessionThreadMode = "thread";
        ctx.refresh();
        return true;
      } catch (err) {
        ctx.toast(err.message, "err");
        return false;
      }
    },
  };
  openModal({
    title: history?.title || t("tasks.launch_title"),
    body,
    wide: true, raised: Boolean(history),
    actions: [
      ...(history ? [{ label: t("ctx.copy_context"), ghost: true, close: false, onClick: history.copy }, { spacer: true }]
        : launchPlan.showAutoResearch ? ((acts) => (acts.length ? [...acts, { spacer: true }] : []))(pluginTaskLaunchActions(() => chosenTaskUnit() || (chosenTask() ? { uid: chosenTask(), type: "task" } : null), ctx)) : []),
      { label: t("action.cancel"), ghost: true }, launchAction,
    ],
  });
  if (block && launchAction._btn) launchAction._btn.title = block.message;
}

// Whether this person may start sessions here (session-model.js).
function launchBlockFor(ctx, launch) {
  return sessionLaunchBlock({ permission: ctx.S.session?.project_permission, local: Boolean(ctx.S.session?.local), launch, capabilities: ctx.S.session?.project_capabilities || null },
    { t });
}

// Execute › Board: the message board of the project (what waits for you),
// then the tasks in five columns (or one lane per research line) with
// counts, each card showing its progress, line and latest update.
// Pure parts: board-model.js (taskBoard, taskLanes, taskProgress).
const LANES_KEY = "ark.boardLanes";
const COLUMN_STATUS = { todo: "open", active: "active", review: "review", blocked: "blocked", done: "done" };

const TASK_FOLD_AT = 12; // cards per column before "Show more" (columns grow with the page)

/** A column body that grows with the page, long ones folded (no inner scroll). */
function foldedBody(cls, nodes, key, tail = null) {
  const body = h("div", { class: cls });
  appendFolded(body, nodes, { limit: TASK_FOLD_AT, key });
  if (tail) body.append(tail);
  return body;
}

function columnLabel(id) { return id === "todo" ? t("board.col.todo") : statusLabel(id); }

function boardView(ctx, S, tasks) {
  const project = S.project?.id || "";
  let lanesOn = false;
  try { lanesOn = localStorage.getItem(LANES_KEY) === "1"; } catch { /* storage unavailable */ }
  const page = h("div", { class: "board-page" });
  // With Home as the message center (home-flags.js) the messages live on
  // Home; the Board keeps the task columns.
  const messages = homeIsBoard() ? null : h("details", { class: "board-fold mb-fold", open: true },
    h("summary", null, icon("overview", "sm"), h("span", null, t("mb.title")), h("span", { class: "muted board-fold-hint" }, t("mb.hint"))),
    messageBoard(ctx, { project, title: t("mb.title_project") }));
  const taskHost = h("div", { class: "board-tasks" });
  const paintTasks = () => {
    clear(taskHost);
    const model = taskBoard(tasks);
    const kids = childrenIndex(S.units || []);
    const total = Math.max(1, model.total);
    taskHost.append(
      h("div", { class: "board-summary" },
        h("div", { class: "board-summary-head" },
          h("span", { class: "board-summary-title" }, icon("tasks", "sm"), t("board.tasks"), h("b", null, String(model.total))),
          h("span", { class: "board-summary-done" }, t("board.done_share", { n: model.byStatus.done, pct: Math.round((model.byStatus.done / total) * 100) })),
          h("div", { class: "segmented board-mode", role: "group", "aria-label": t("board.layout") },
            ...[["status", false], ["line", true]].map(([id, on]) => h("button", {
              class: `seg-btn${lanesOn === on ? " on" : ""}`, type: "button", "aria-pressed": String(lanesOn === on),
              onclick: () => { lanesOn = on; try { localStorage.setItem(LANES_KEY, on ? "1" : "0"); } catch { /* ignore */ } paintTasks(); },
            }, t(`board.layout.${id}`))))),
        h("div", { class: "board-bar", role: "img", "aria-label": TASK_COLUMNS.map((c) => `${columnLabel(c.id)} ${model.byStatus[c.id]}`).join(", ") },
          TASK_COLUMNS.map((c) => model.byStatus[c.id] ? h("span", {
            class: `board-bar-seg col-${c.id}`, style: { flexGrow: String(model.byStatus[c.id]) },
            title: `${columnLabel(c.id)} ${model.byStatus[c.id]}`,
          }, String(model.byStatus[c.id])) : null)),
        h("div", { class: "board-legend" }, TASK_COLUMNS.map((c) => h("span", { class: `board-legend-item col-${c.id}` },
          h("i"), columnLabel(c.id), h("b", null, String(model.byStatus[c.id])))))),
      lanesOn ? lanesView(ctx, model, kids, tasks) : columnsView(ctx, model, kids, tasks));
  };
  paintTasks();
  // Workspace support: live sessions and agents, hosts, library and
  // deadlines (support-panel.js, GET /api/project/support).
  const meta = h("span", { class: "task-support-meta" }, t("support.loading"));
  const support = h("details", { class: "task-support", open: false },
    h("summary", null,
      h("span", null, icon("layers", "sm"), ` ${t("tasks.support.title")}`),
      meta),
    supportDeck(ctx, { onMeta: (text) => { meta.textContent = text; } }));
  page.append(...[messages, taskHost, support].filter(Boolean));
  return page;
}

function dropTarget(ctx, el, status, tasks) {
  el.addEventListener("dragover", (e) => { e.preventDefault(); el.classList.add("drag-over"); });
  el.addEventListener("dragleave", () => el.classList.remove("drag-over"));
  el.addEventListener("drop", async (e) => {
    e.preventDefault(); el.classList.remove("drag-over");
    const uid = e.dataTransfer.getData("text/plain");
    const unit = uid && tasks.find((x) => x.uid === uid);
    if (!unit || unit.status === status) return;
    try { await ctx.moveTask(unit, status); } catch (err) { ctx.toast(err.message, "err"); }
  });
}

function columnsView(ctx, model, kids, tasks) {
  const board = h("div", { class: "board board-v2" });
  for (const col of model.columns) {
    const el = h("div", { class: `board-col col-${col.id}`, dataset: { status: COLUMN_STATUS[col.id] } },
      h("div", { class: "board-head" },
        h("span", { class: "dot", style: { background: statusColor(COLUMN_STATUS[col.id]) } }),
        h("span", { class: "t" }, columnLabel(col.id)),
        h("span", { class: "n" }, col.count)),
      foldedBody("board-body", col.items.length ? col.items.map((u) => taskCard(ctx, u, kids)) : [h("div", { class: "task-empty" }, t("tasks.empty"))],
        `col|${col.id}`, col.id === "done" && model.hiddenDone ? h("div", { class: "board-older muted" }, t("board.done_older", { n: model.hiddenDone, days: DONE_RECENT_DAYS })) : null));
    dropTarget(ctx, el, COLUMN_STATUS[col.id], tasks);
    board.appendChild(el);
  }
  return board;
}

function lanesView(ctx, model, kids, tasks) {
  const lanes = taskLanes(model);
  const grid = h("div", { class: "board-lanes" },
    h("div", { class: "board-lane-row board-lane-heads" }, h("div", { class: "board-lane-name" }),
      model.columns.map((c) => h("div", { class: `board-lane-colhead col-${c.id}` },
        h("span", { class: "dot", style: { background: statusColor(COLUMN_STATUS[c.id]) } }), columnLabel(c.id), h("b", null, String(c.count))))));
  if (!lanes.length) grid.appendChild(h("div", { class: "task-empty" }, t("tasks.empty_all")));
  for (const lane of lanes) {
    const pct = lane.total ? Math.round((lane.done / lane.total) * 100) : 0;
    grid.appendChild(h("div", { class: "board-lane-row", dataset: { line: lane.line } },
      h("div", { class: "board-lane-name" },
        h("span", { class: "board-lane-title", title: lane.line || t("mb.no_line") }, icon("git", "sm"), lane.line ? lineLabel(lane.line) : t("mb.no_line")),
        h("span", { class: "board-lane-stat" }, t("board.lane_done", { done: lane.done, total: lane.total })),
        h("span", { class: "board-progress" }, h("i", { style: { width: `${pct}%` } }))),
      lane.columns.map((c) => {
        const cell = h("div", { class: `board-lane-cell col-${c.id}`, dataset: { status: COLUMN_STATUS[c.id] } });
        appendFolded(cell, c.items.map((u) => taskCard(ctx, u, kids, { compact: true })), { limit: 4, key: `lane|${lane.line}|${c.id}` });
        dropTarget(ctx, cell, COLUMN_STATUS[c.id], tasks);
        return cell;
      })));
  }
  return grid;
}

function taskCard(ctx, unit, kids = new Map(), { compact = false } = {}) {
  const due = dueState(unit);
  const progress = taskProgress(unit, kids);
  const line = unitLine(unit);
  const note = latestNote(unit);
  const card = h("article", {
    class: `task-card task-card-v2${compact ? " compact" : ""}`, draggable: "true",
    dataset: { uid: unit.uid, unitRef: unit.uid, status: unit.status },
    tabindex: "0",
    onclick: (e) => { if (!e.target.closest("button")) ctx.openUnit(unit.uid); },
    onkeydown: (e) => { if (e.key === "Enter" && e.target === e.currentTarget) ctx.openUnit(unit.uid); },
    ondragstart: (e) => { e.dataTransfer.setData("text/plain", unit.uid); e.dataTransfer.effectAllowed = "move"; card.classList.add("dragging"); },
    ondragend: () => card.classList.remove("dragging"),
  },
    h("div", { class: "task-card-top" },
      h("span", { class: "uid" }, unit.uid),
      line && !compact ? h("span", { class: "task-line", title: lineLabel(line) }, icon("git", "sm"), lineLabel(line).split(" › ").pop()) : null,
      h("span", { class: "row tight task-card-who" }, assigneeChip(unit), impDot(unit.importance))),
    h("div", { class: "t" }, unit.title),
    h("div", { class: `task-progress mode-${progress.mode}`, title: progress.mode === "children"
      ? t("board.progress_children", { done: progress.done, total: progress.total })
      : t("board.progress_steps", { step: statusLabel(unit.status) }) },
    h("span", { class: "board-progress" }, h("i", { style: { width: `${Math.round(progress.ratio * 100)}%` } })),
    progress.mode === "children" ? h("span", { class: "task-progress-text" }, `${progress.done}/${progress.total}`) : null),
    !compact && note ? h("div", { class: "task-note", title: note }, note) : null,
    checkoutBadge(ctx, unit, { compact, api, variant: "card", onReleased: () => ctx.refresh() }), unitCostBadge(unit, { compact, variant: "card", onOpenDecision: (uid) => ctx.openUnit?.(uid) }), externalLinkBadges(unit, { compact, variant: "card" }),
    h("div", { class: "m" },
      unit.updated_at ? h("span", { class: "task-updated", title: fmtDate(unit.updated_at) }, icon("clock", "sm"), " ", relativeTime(unit.updated_at)) : null,
      unit.end_at ? h("span", { class: due === "overdue" ? "overdue" : "" }, icon("calendar", "sm"), " ", fmtDate(unit.end_at)) : null,
      unit.comments_open ? h("span", { class: "task-open-comments", title: t("comments.open_count", { n: unit.comments_open }) }, icon("message", "sm"), " ", unit.comments_open) : null),
    !compact && canRunWithAgent(unit) ? h("div", { class: "row", style: { marginTop: "6px" } }, h("button", { class: "btn sm ghost", "data-run-with-agent": "", "aria-haspopup": "menu", onclick: (e) => { e.stopPropagation(); (ctx.dispatchTaskSession ? ctx.dispatchTaskSession(unit, e.currentTarget) : openDispatchModal(ctx, unit)); } }, t("tasks.dispatch"))) : null);
  return card;
}

function timelineView(ctx, S, tasks) {
  const items = [...tasks, ...(S.units || []).filter((u) => u.type === "milestone")];
  const bar = h("div", { class: "toolbar", style: { marginBottom: "10px" } });
  const host = h("div");
  const gantt = new GanttView(host, { items, groupBy: S.ganttGroup || "type", zoom: S.ganttZoom || 1, onSelect: (u) => ctx.openUnit(u.uid) });
  ctx.trackGantt(gantt);
  bar.append(...ganttControls(host, gantt, {
    group: S.ganttGroup || "type",
    onGroup: (g) => { S.ganttGroup = g; },
    onZoom: (z) => { S.ganttZoom = z; },
  }));
  return h("div", null, bar, host);
}
