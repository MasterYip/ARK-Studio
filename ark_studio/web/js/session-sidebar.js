// The Sessions sidebar view: an agent session as a chat beside the work
// (VS Code's Chat view).  It docks like any workbench view and stays open
// while the main area moves between Map, Research, Board and node details.
//
// Data comes from the shared session stream (session-stream.js): the
// Sessions page and this view make one request per tick between them, and
// context attached here is the same list the page's composer shows.  The
// thread is a keyed list painted at most every PAINT_INTERVAL_MS and only
// while the view is visible; nothing outside this element is re-rendered.

import { h, clear, relativeTime, unitReference, copyText } from "./dom.js";
import { openImageLightbox } from "./image-viewer.js";
import { t } from "./i18n.js";
import { icon } from "./icons.js";
import { api } from "./api.js";
import { assistantRichText } from "./assistant-response.js";
import { isViewDisplayed, WORKBENCH_CHANGED } from "./workbench.js";
import {
  sessionStream, contextItems, contextPayload, attachSessionContext, removeSessionContext, clearSessionContext,
  sendSessionMessage, stopAgentSession, startAgentSession, sendQueuedNow, fullToolItem, sessionImages, toolImage,
  renameAgentSession,
} from "./session-stream.js";
import { transcriptKey } from "./session-stream-model.js";
import { handoffMenuItems, messageForkButton } from "./session-handoff.js";
import { openContextMenu } from "./context-menu.js";
import { cachedSessionPresets, loadSessionPresets, onSessionPresetsChanged, presetLabel, switchedOffNote } from "./session-presets.js";
import { accessChoices, composerProviders } from "./launch-dialog-model.js";
import { defaultSessionAccess } from "./profile.js";
import { closeDeleteItems } from "./session-menu.js";
import { readImages, releaseImages, imageTray, bindImageInput, imagePicker, turnImages } from "./session-images.js";
import {
  threadBlocks, blockSignature, liveActivity, isActiveSession, shownStatus, busyReason, pendingSteerItems, toolGroupSummary, modelOptions,
  modelEfforts, hasNextTurnChanges, composerMode as composerModeEn, sessionTitle as sessionTitleEn, sessionLaunchBlock,
  permissionModeLabel as permissionModeLabelEn, permissionModeDescription as permissionModeDescriptionEn,
  sessionPermissionModes, sessionAccessMode,
} from "./session-model.js";
import {
  getSessionChoices, peekSessionChoices, notifySessionChoicesChanged, resetSessionChoices, subscribeSessionChoices,
} from "./session-composer-store.js";
import { accountModelOptions, chosenAccountOption, composerAccountChoices } from "./model-accounts-model.js";
import {
  broadcastWorkerBridge, dirMatchKey, isLocalWorker, isWorkerBridgeBusy, markWorkerSelectChanged,
  mergeAddedDir, normalizeWorkerDirs, patchBridgeDirs, removeDirAt, renderLocalWorkerCard, runWorkerBridgeOp,
} from "./remote-worker-card.js";
import { createActivityChips } from "./session-activity.js";
import { blockKeyFor } from "./session-activity-model.js";
import { fmtDuration, renderToolGroup as renderToolGroupRow, inlineRename } from "./session-thread-parts.js";
import {
  loadSidebarPrefs, saveSidebarPrefs, rememberSessionChoice, pickPreset, recentSessions,
  withProjectSession, sessionForList,
  contextCandidates, pendingUnitContext, windowBlocks, composerAction, newSessionTitle, createPaintScheduler,
  BLOCK_WINDOW, NEW_SESSION, drawLimit, composerKeyAction, composerHintKey, sendNowMode, imageContext, turnRunning, stopLabelKey,
  loadAgentTabs, saveAgentTabs, openAgentTab as openAgentTabIn, closeAgentTab, activateAgentTab, createWorkerListLoader,
} from "./session-sidebar-model.js";
import { createAgentConversation } from "./agent-conversation.js";
import { externalTarget, externalValue } from "./agent-conversation-model.js";

export const SESSIONS_VIEW = "sessions";
const UNIT_REF = /\b([A-Z]{1,4}-\d{3,5})\b/g;
const withT = { t };
const sessionTitle = (session) => sessionTitleEn(session, withT);
const permissionModeLabel = (mode) => permissionModeLabelEn(mode, withT);
const permissionModeDescription = (mode) => permissionModeDescriptionEn(mode, withT);

function statusText(status) {
  const key = `tasks.status.${status}`;
  return t(key) === key ? status : t(key);
}

// Plain text with T-0042 style references as links (they open in the main area).
function linkedText(text) {
  const value = String(text || "");
  const out = [];
  let last = 0;
  for (const match of value.matchAll(UNIT_REF)) {
    out.push(value.slice(last, match.index), unitReference(match[1]));
    last = match.index + match[0].length;
  }
  out.push(value.slice(last));
  return out;
}

export function createSessionSidebar(ctx) {
  let prefs = loadSidebarPrefs();
  let sessions = [];
  let listLoaded = false;
  let selectedId = prefs.sessionId;
  let transcript = null;
  let transcriptFor = "";
  let transcriptError = "";
  let limit = BLOCK_WINDOW;
  let drawn = 0;
  let stickToBottom = true;
  let presets = null;
  let presetsLoading = false;
  let busy = false;
  let pickerOpen = false;
  let configOpen = false;
  let workers = [];
  // Painting reads the list once (workerList.ensure); a failed read counts,
  // so a refused call on a paired phone cannot restart itself from the paint.
  const workerList = createWorkerListLoader({
    load: async () => {
      const bridge = desktopWorkerBridge();
      const [data, bridgeStatus] = await Promise.all([
        api.workers(),
        bridge?.status ? bridge.status().catch(() => null) : Promise.resolve(null),
      ]);
      workers = Array.isArray(data?.workers) ? data.workers : [];
      if (bridgeStatus) localBridge = bridgeStatus;
      if (selectedWorkerId && !workers.some((w) => w.id === selectedWorkerId && w.online)) {
        selectedWorkerId = "";
      }
    },
    onError: (err, { toastErr = false } = {}) => { if (toastErr) ctx.toast?.(err.message, "err"); },
    onSettled: () => paintComposer(true),
  });
  const refreshWorkers = (options) => workerList.refresh(options);
  let workerPanelOpen = false;
  let selectedWorkerId = "";
  let localBridge = null;
  let localBridgeBusy = false;
  let manualCmdToken = "";
  let newContext = [];
  let liveTimer = null;
  let headSignature = "";
  let composerSignature = "";
  const drafts = new Map();
  const blockNodes = new Map();
  const openTools = new Set();
  const choice = { platform: prefs.platform, model: prefs.model, model_account: prefs.model_account || "" };
  // Shared with the Runs workspace (session-workspace.js) via session-composer-store.js:
  // edits in either surface bind to the exact same per-session object.
  const choicesFor = (session) => getSessionChoices(session);

  // ------------------------------------------------------------------ DOM
  const switcher = h("select", {
    class: "sw-select ssb-switch", "aria-label": t("session.sidebar.switch"),
    onchange: (event) => select(event.target.value),
  });
  const statusLine = h("div", { class: "ssb-status" });
  // Sub-agent tabs of the open session, as a dropdown (the view is narrow).
  const tabSelect = h("select", {
    class: "sw-select ssb-tabs", "aria-label": t("session.tabs.label"), hidden: true,
    onchange: (event) => setTab(event.target.value),
  });
  const tabClose = h("button", {
    class: "icon-btn ssb-tab-x", type: "button", hidden: true, title: t("session.tabs.close_current"),
    "aria-label": t("session.tabs.close_current"),
    onclick: () => { saveAgentTabs(closeAgentTab(loadAgentTabs(), selectedId, activeTab())); tabChanged(); },
  }, icon("x", "sm"));
  const tabRow = h("div", { class: "ssb-tabrow", hidden: true }, tabSelect, tabClose);
  const head = h("div", { class: "ssb-head" }, switcher, statusLine, tabRow);
  const column = h("div", { class: "ssb-column" });
  const earlier = h("button", { class: "ssb-earlier", type: "button", hidden: true, onclick: showEarlier });
  const liveRow = h("div", { class: "ssb-live", role: "status", hidden: true });
  const thread = h("div", { class: "ssb-thread", role: "log", "aria-live": "polite" }, earlier, column, liveRow);
  const chips = h("div", { class: "ssb-chips" });
  const queueHost = h("div", { class: "ssb-queue" });
  const tray = h("div", { class: "ssb-tray" });
  const picker = h("div", { class: "ssb-picker", hidden: true });
  const configHost = h("div", { class: "ssb-config-host", hidden: true });
  const input = h("textarea", {
    class: "ssb-input", rows: "2", "aria-label": t("tasks.thread.composer_label"), title: t("tasks.thread.composer_keys"),
  });
  const sendButton = h("button", { class: "sw-send ssb-send", type: "button" });
  const options = h("div", { class: "ssb-options" });
  const foot = h("div", { class: "ssb-foot" }, options, h("span", { class: "spacer" }), sendButton);
  const imageInput = imagePicker((files) => addImages(files));
  const composer = h("div", { class: "ssb-composer" }, imageInput.input, picker, queueHost, configHost, chips, tray, input, foot);
  bindImageInput(input, (files) => addImages(files));
  const activityChips = createActivityChips({
    onOpenItem: (itemId) => revealItem(itemId),
    onOpenSession: (id) => select(id),
    onOpenAgent: (entry) => openAgent(entry.itemId, entry.label),
  });
  // On Execute › Runs the view shows the session list (the page's own list,
  // moved here); elsewhere the conversation.
  const listSlot = h("div", { class: "ssb-list", hidden: true, dataset: { sessionList: "" } });
  const el = h("div", { class: "ssb", dataset: { sessionSidebar: "" } }, listSlot, head, thread, activityChips.el, composer);
  let listOwner = null;   // the element shown in the list slot
  const onRunsPage = () => ctx.S.tab === "tasks" && ctx.S.taskView === "sessions";
  function syncListMode() {
    const list = Boolean(listOwner?.isConnected && onRunsPage());
    const changed = el.classList.contains("list-mode") !== list;
    el.classList.toggle("list-mode", list);
    if (changed) window.dispatchEvent(new CustomEvent("ark:view-actions"));
    listSlot.hidden = !list;
    for (const part of [head, thread, activityChips.el, composer, external.el]) part.classList.toggle("ssb-off", list);
  }
  window.addEventListener("ark:selection", syncListMode);
  window.addEventListener("ark:workbench-changed", syncListMode);

  const visible = () => el.isConnected && isViewDisplayed(SESSIONS_VIEW) && document.visibilityState !== "hidden";
  // Conversations with agents ARK did not start (agent-conversation.js):
  // listed in the switcher after the sessions, shown in place of the
  // session thread and composer.
  const external = createAgentConversation(ctx, {
    candidates: () => candidates(), visible,
    onList: () => { headSignature = ""; paintHead(); },
  });
  el.insertBefore(external.el, thread);
  function setExternal(target, options = {}) {
    if (target) {
      if (!external.target) drafts.set(selectedId, input.value);
      external.open(target, options);
    } else {
      external.close();
    }
    el.classList.toggle("ext-mode", Boolean(target));
    headSignature = "";
    statusSignature = "";
    paintHead();
  }
  const scheduler = createPaintScheduler({
    paint: () => paintThread(),
    visible,
    frame: (fn) => requestAnimationFrame(fn),
  });

  function current() {
    return sessions.find((session) => session.id === selectedId) || null;
  }

  // ------------------------------------------------------------ the stream
  let listProject = null;   // the project of the list shown (null: none yet)
  sessionStream.subscribeSessions((data) => {
    const project = ctx.S.project?.id || "";
    // A list read for the project before a switch: the next one follows.
    if (data.project && data.project !== project) return;
    sessions = data.sessions || [];
    syncFollow();     // the view may have been hidden by a route change
    const first = !listLoaded;
    listLoaded = true;
    const switched = listProject !== null && listProject !== project;
    listProject = project;
    const next = sessionForList(sessions, { selected: selectedId, prefs, project, switched });
    if (next !== selectedId) {
      // The open session is gone (deleted), or another project's session
      // was open: the one last open in this project, else a new one.
      selected(next);
      return;
    }
    if (mainData) activityChips.update(mainData.activity || mainData.items || [], { session: current(), sessions });
    external.tick();   // the open conversation follows the same tick
    paintHead();
    paintComposer();
    if (first || (current() && !isActiveSession(current()))) scheduler.request();   // first paint; the live row ends
  }, { active: visible });

  sessionStream.subscribeContext((id) => {
    if (id === selectedId) paintComposer(true);
  });

  subscribeSessionChoices((sid) => {
    if (!sid || sid === selectedId) paintComposer(true);
  });

  // Follow the open session (and its open sub-agent tab) while the view is
  // shown.  The main conversation feeds the activity chips.
  let mainData = null;
  const follows = new Map();   // key -> unsubscribe
  function activeTab() {
    return (selectedId && loadAgentTabs()[selectedId]?.active) || "";
  }
  function viewKey() {
    return selectedId ? transcriptKey(selectedId, activeTab()) : "";
  }
  function syncFollow() {
    const want = new Set(visible() ? [selectedId, viewKey()].filter(Boolean) : []);
    for (const [key, off] of follows) if (!want.has(key)) { off(); follows.delete(key); }
    for (const key of want) {
      if (follows.has(key)) continue;
      follows.set(key, sessionStream.subscribeTranscript(key, (data) => onTranscript(key, data)));
      if (!sessionStream.cachedTranscript(key)) {
        sessionStream.transcript(key).catch((err) => {
          if (key !== viewKey() || transcriptFor === selectedId) return;
          transcriptError = err.message;
          scheduler.request();
        });
      }
    }
  }

  function onTranscript(key, data) {
    if (!data) return;
    if (key === selectedId) {
      mainData = data;
      activityChips.update(data.activity || data.items || [], { session: current(), sessions });
      paintTabs();
    }
    if (key !== viewKey()) return;
    transcript = data;
    transcriptFor = selectedId;
    transcriptError = "";
    scheduler.request();
  }

  // ------------------------------------------------------------------ tabs
  function openAgent(itemId, label = "") {
    if (!selectedId || !itemId) return;
    saveAgentTabs(openAgentTabIn(loadAgentTabs(), selectedId, { id: itemId, label }));
    tabChanged();
  }

  function setTab(id) {
    saveAgentTabs(activateAgentTab(loadAgentTabs(), selectedId, id));
    tabChanged();
  }

  function tabChanged() {
    transcript = sessionStream.cachedTranscript(viewKey());
    transcriptFor = transcript ? selectedId : "";
    limit = BLOCK_WINDOW;
    stickToBottom = true;
    openTools.clear();
    blockNodes.clear();
    clear(column);
    paintTabs();
    composer.hidden = Boolean(activeTab());
    syncFollow();
    scheduler.request();
  }

  function paintTabs() {
    const entry = selectedId ? loadAgentTabs()[selectedId] : null;
    tabRow.hidden = !entry?.tabs?.length;
    tabClose.hidden = !activeTab();
    clear(tabSelect);
    if (tabRow.hidden) return;
    const statusOf = (id) => activityChips.activity.entries.find((item) => item.itemId === id)?.status || "";
    const mark = (status) => (status === "running" ? "● " : status === "failed" ? "✕ " : status ? "✓ " : "");
    tabSelect.append(h("option", { value: "", selected: !activeTab() }, t("session.tabs.main")),
      ...entry.tabs.map((tab) => h("option", { value: tab.id, selected: tab.id === activeTab() },
        `${mark(statusOf(tab.id))}${tab.label || t("session.activity.kind_subagent")}`)));
    tabSelect.hidden = false;
  }

  window.addEventListener(WORKBENCH_CHANGED, () => { syncFollow(); scheduler.flush(); });
  document.addEventListener("visibilitychange", () => { syncFollow(); scheduler.flush(); });
  window.addEventListener("ark:selection", () => paintComposer());

  // -------------------------------------------------------------- selection
  function select(id) {
    const target = externalTarget(id);
    if (target) { setExternal(target); external.focus(); return; }
    if (external.target) {
      setExternal("");
      if ((id || NEW_SESSION) === selectedId) { paintComposer(true); scheduler.request(); return; }
    }
    if ((id || NEW_SESSION) === selectedId) return;
    selected(id || NEW_SESSION);
    if (!selectedId) requestAnimationFrame(() => input.focus());
  }

  function selected(id) {
    drafts.set(selectedId, input.value);
    selectedId = id;
    prefs = saveSidebarPrefs(withProjectSession(prefs, ctx.S.project?.id || "", id));
    mainData = selectedId ? sessionStream.cachedTranscript(selectedId) : null;
    transcript = selectedId ? sessionStream.cachedTranscript(viewKey()) : null;
    transcriptFor = transcript ? selectedId : "";
    composer.hidden = Boolean(activeTab());
    paintTabs();
    transcriptError = "";
    limit = BLOCK_WINDOW;
    stickToBottom = true;
    pickerOpen = false;
    openTools.clear();
    blockNodes.clear();
    clear(column);
    input.value = drafts.get(selectedId) || "";
    autoGrow();
    headSignature = "";
    paintHead();
    paintComposer(true);
    syncFollow();
    scheduler.request();
  }

  function desktopWorkerBridge() {
    return typeof window !== "undefined" ? window.__ARK_DESKTOP__?.worker || null : null;
  }

  async function waitForWorkerOnline(targetId, maxAttempts = 14) {
    for (let i = 0; i < maxAttempts; i += 1) {
      await new Promise((r) => setTimeout(r, 300));
      try {
        const data = await api.workers();
        workers = Array.isArray(data?.workers) ? data.workers : [];
        const match = workers.find((w) => w && w.online && (w.id === targetId || (!targetId && w.id)));
        if (match) return match;
      } catch { /* keep polling */ }
    }
    return null;
  }

  async function startLocalDeviceWorker({
    allowAccess = null,
    dir = null,
    dirs = null,
    addDir = null,
    removeDir = null,
    selectAfter = true,
    toastKey = "",
  } = {}) {
    const bridge = desktopWorkerBridge();
    if (!bridge?.start) {
      ctx.toast?.(t("session.sidebar.worker_desktop_needed"), "err");
      return;
    }
    if (localBridgeBusy || isWorkerBridgeBusy()) return;
    await runWorkerBridgeOp(async () => {
      localBridgeBusy = true;
      paintComposer(true);
      try {
        const prevBridge = localBridge;
        const cur = localBridge || (await bridge.status().catch(() => null)) || {};
        const nextAllow = allowAccess != null ? Boolean(allowAccess) : Boolean(cur.allowAccess);
        const curDirs = normalizeWorkerDirs(cur).dirs;
        const targetDirs = Array.isArray(dirs) ? dirs : (dir ? [dir] : (curDirs.length ? curDirs : null));
        if (Array.isArray(targetDirs) && targetDirs.length === 0) {
          localBridge = await bridge.start({
            dirs: [],
            ...(removeDir ? { removeDir } : {}),
            allowAccess: false,
          });
          if (selectedWorkerId && isLocalWorker({ id: selectedWorkerId }, prevBridge)) selectedWorkerId = "";
          await new Promise((r) => setTimeout(r, 250));
          const data = await api.workers().catch(() => null);
          if (data) workers = Array.isArray(data.workers) ? data.workers : [];
          broadcastWorkerBridge({ localBridge, workers });
          ctx.toast?.(t(toastKey || "session.sidebar.worker_dir_removed_toast"), "ok");
          return;
        }
        const name = cur.name || cur.hostname || "";
        const workerId = cur.workerId || "";
        const tokRes = await api.workerToken({ name, worker_id: workerId, persistent: nextAllow });
        const startOpts = {
          dir: addDir || (Array.isArray(targetDirs) ? targetDirs[0] : "") || cur.dir || cur.defaultDir || "",
          token: tokRes?.token || "",
          name: tokRes?.name || name,
          workerId: tokRes?.worker_id || workerId,
          allowAccess: nextAllow,
        };
        if (Array.isArray(targetDirs)) startOpts.dirs = targetDirs;
        if (addDir) startOpts.addDir = addDir;
        if (removeDir) startOpts.removeDir = removeDir;
        localBridge = await bridge.start(startOpts);
        if (removeDir) {
          await new Promise((r) => setTimeout(r, 250));
          const data = await api.workers().catch(() => null);
          if (data) workers = Array.isArray(data.workers) ? data.workers : [];
          if (selectedWorkerId && !workers.some((w) => w && w.online && w.id === selectedWorkerId)) {
            selectedWorkerId = "";
          }
          broadcastWorkerBridge({ localBridge, workers });
          ctx.toast?.(t(toastKey || "session.sidebar.worker_dir_removed_toast"), "ok");
          return;
        }
        const addedEntry = addDir
          ? normalizeWorkerDirs(localBridge).entries.find((e) => dirMatchKey(e.dir) === dirMatchKey(addDir))
          : null;
        const expectedId = addedEntry?.workerId || localBridge?.workerId || workerId;
        const online = await waitForWorkerOnline(expectedId);
        if (online && selectAfter) {
          selectedWorkerId = online.id;
        }
        broadcastWorkerBridge({ localBridge, workers });
        ctx.toast?.(
          t(toastKey || (nextAllow ? "session.sidebar.worker_allow_on_toast" : "session.sidebar.worker_attached_toast")),
          "ok",
        );
      } catch (err) {
        ctx.toast?.(err?.message || String(err), "err");
      } finally {
        localBridgeBusy = false;
        paintComposer(true);
      }
    });
  }

  async function stopLocalDeviceWorker() {
    const bridge = desktopWorkerBridge();
    if (!bridge?.stop || localBridgeBusy || isWorkerBridgeBusy()) return;
    await runWorkerBridgeOp(async () => {
      localBridgeBusy = true;
      paintComposer(true);
      try {
        const prevBridge = localBridge;
        localBridge = await bridge.stop();
        if (selectedWorkerId && isLocalWorker({ id: selectedWorkerId }, prevBridge)) selectedWorkerId = "";
        await new Promise((r) => setTimeout(r, 250));
        const data = await api.workers().catch(() => null);
        if (data) workers = Array.isArray(data.workers) ? data.workers : [];
        broadcastWorkerBridge({ localBridge, workers });
        ctx.toast?.(t("session.sidebar.worker_allow_off_toast"), "ok");
      } catch (err) {
        ctx.toast?.(err?.message || String(err), "err");
      } finally {
        localBridgeBusy = false;
        paintComposer(true);
      }
    });
  }

  function newSession() {
    if (external.target) setExternal("");
    select(NEW_SESSION);
    workerList.ensure();
    requestAnimationFrame(() => input.focus());
  }

  function openPage() {
    if (selectedId) ctx.S.selectedSessionId = selectedId;
    ctx.navigateWorkspace?.("execute", "sessions");
  }

  // ------------------------------------------------------------------ head
  function paintHead() {
    const list = recentSessions(sessions, undefined, selectedId);
    const convs = external.conversations();
    const value = external.target ? externalValue(external.target) : selectedId;
    const signature = [value, listLoaded, ...list.map((session) => `${session.id}:${shownStatus(session)}:${session.title || ""}`),
      ...convs.map((c) => `${c.target}:${c.unread || 0}:${c.online ? 1 : 0}`)].join("|");
    if (signature !== headSignature && document.activeElement !== switcher) {
      headSignature = signature;
      clear(switcher);
      const sessionsGroup = convs.length ? h("optgroup", { label: t("conv.group_sessions") }) : switcher;
      sessionsGroup.appendChild(h("option", { value: NEW_SESSION, selected: !external.target && !selectedId }, t("session.sidebar.new_option")));
      for (const session of list) {
        const mark = shownStatus(session) === "running" ? "● " : isActiveSession(session) ? "○ " : "";
        sessionsGroup.appendChild(h("option", { value: session.id, selected: !external.target && session.id === selectedId },
          `${mark}${sessionTitle(session)}`));
      }
      if (convs.length) {
        switcher.appendChild(sessionsGroup);
        // External agents: a mark, the label and the unread replies.
        switcher.appendChild(h("optgroup", { label: t("conv.group_external"), dataset: { extGroup: "" } },
          ...convs.map((c) => h("option", { value: externalValue(c.target), selected: c.target === external.target },
            `${c.online ? "● " : "⇄ "}${external.labelOf(c.target)}${c.unread ? ` (${c.unread})` : ""}`))));
      }
      switcher.value = value;
    }
    paintStatus();
  }

  let statusSignature = "";
  function paintStatus() {
    if (external.target) {
      statusSignature = "";
      clear(statusLine);
      statusLine.append(h("div", { class: "ssb-status-top" }, ...external.status().filter(Boolean)));
      return;
    }
    const session = current();
    const signature = session ? [session.id, session.status, JSON.stringify(session.busy || null), session.platform, session.model, session.task_ref,
      session.remote_worker?.id || "", relativeTime(session.last_activity_at)].join("|") : `new|${listLoaded}`;
    if (signature === statusSignature) return;
    statusSignature = signature;
    clear(statusLine);
    if (!session) {
      statusLine.append(h("div", { class: "ssb-status-top" }, h("span", { class: "ssb-muted" }, t("session.sidebar.new_hint"))));
      return;
    }
    const active = isActiveSession(session);
    const rw = session.remote_worker && (session.remote_worker.id || session.remote_worker.name) ? session.remote_worker : null;
    const metaText = [session.platform_label || session.platform, session.model].filter(Boolean).join(" · ");
    const busyItems = busyReason(session);
    const topRow = h("div", { class: "ssb-status-top" }, ...[
      h("span", { class: `sw-status ${shownStatus(session)}`.trim() }, h("i"), statusText(shownStatus(session))),
      session.task_ref ? unitReference(session.task_ref) : null,
      h("span", { class: "spacer" }),
      session.last_activity_at ? h("span", { class: "ssb-muted ssb-time", title: relativeTime(session.last_activity_at) }, relativeTime(session.last_activity_at)) : null,
      active ? h("button", {
        class: "btn sm danger ssb-stop", type: "button", "data-ssb-stop": "", onclick: stop,
        title: t(`${stopLabelKey(session)}_hint`),
      }, icon("stop", "sm"), t(stopLabelKey(session))) : null,
      h("button", {
        class: "icon-btn ssb-more", type: "button", title: t("session.menu.more"), "aria-label": t("session.menu.more"),
        "aria-haspopup": "menu", "data-session-menu": "",
        onclick: (event) => {
          const rect = event.currentTarget.getBoundingClientRect();
          openMenu(rect.left, rect.bottom + 4, event.currentTarget);
        },
      }, icon("more", "sm")),
    ].filter(Boolean));
    const subItems = [
      metaText ? h("span", { class: "ssb-meta", title: metaText }, metaText) : null,
      busyItems.length ? h("span", { class: "sw-busy-note", "data-busy-note": "" },
        busyItems.map((r) => t(r.key, { n: r.n })).join(" · ")) : null,
      rw ? h("span", { class: "ssb-worker-inline" },
        h("span", {
          class: "sw-mini-tag remote-worker ssb-worker-tag",
          title: rw.mirror_dir || rw.id || "",
        }, icon("link", "sm"), rw.name || rw.id),
        h("button", {
          class: "icon-btn ssb-worker-sync", type: "button",
          title: t("session.remote_worker.sync_now"), "aria-label": t("session.remote_worker.sync_now"),
          onclick: async () => {
            try {
              const res = await api.syncWorker(rw.id);
              ctx.toast?.(t("session.remote_worker.synced", { p: res?.pushed || 0, d: res?.deleted || 0 }), "ok");
            } catch (err) {
              ctx.toast?.(err.message, "err");
            }
          },
        }, icon("refresh", "sm"))) : null,
    ].filter(Boolean);
    statusLine.append(topRow, ...(subItems.length ? [h("div", { class: "ssb-status-sub" }, ...subItems)] : []));
  }

  // The session's actions: "⋯", right-click on the header, Shift+F10.
  function openMenu(x, y, returnFocus = null) {
    const session = current();
    if (!session || external.target) return;
    const copy = async (text) => {
      const ok = text ? await copyText(text) : false;
      ctx.toast?.(ok ? t("action.copied") : t(text ? "action.copy" : "session.toast.no_replies"), ok ? "ok" : "err");
    };
    const replies = () => ((mainData || transcript)?.items || []).filter((item) => item.type === "message" && item.role !== "user")
      .map((item) => item.text || "").filter(Boolean).join("\n\n");
    openContextMenu({ x, y, returnFocus, items: [
      { label: t("session.menu.rename"), icon: "edit", onClick: () => rename(session) },
      ...handoffMenuItems(ctx, session, (next) => select(next.id)),
      { label: t("session.sidebar.open_page"), icon: "external", onClick: openPage },
      session.task_ref ? { label: t("tasks.open_task"), icon: "target", onClick: () => ctx.openUnit?.(session.task_ref) } : null,
      { label: t("session.copy_id"), icon: "copy", onClick: () => copy(session.id) },
      { label: t("session.copy_replies"), icon: "copy", onClick: () => copy(replies()) },
      turnRunning(session) ? { label: t(stopLabelKey(session)), icon: "stop", onClick: stop } : null,
      ...closeDeleteItems(ctx, session, sessionTitle(session), { onDeleted: () => select(NEW_SESSION) }),
    ].filter(Boolean) });
  }
  // Rename in place of the switcher.
  function rename(session) {
    const holder = h("div", { class: "ssb-rename" });
    switcher.replaceWith(holder);
    holder.appendChild(switcher);
    const restore = new MutationObserver(() => {
      if (holder.contains(switcher)) {
        restore.disconnect();
        holder.replaceWith(switcher);
      }
    });
    inlineRename(holder, session.title || "", async (title) => {
      try {
        await renameAgentSession(session.id, title);
        headSignature = "";
        paintHead();
      } catch (err) { ctx.toast?.(err.message, "err"); }
    }, { label: t("session.menu.rename") });
    restore.observe(holder, { childList: true });
  }

  switcher.addEventListener("contextmenu", (event) => {
    if (!current()) return;
    event.preventDefault();
    openMenu(event.clientX, event.clientY, switcher);
  });
  switcher.addEventListener("keydown", (event) => {
    if (event.key === "F2" && current()) { event.preventDefault(); rename(current()); }
  });

  head.addEventListener("contextmenu", (event) => {
    // A unit link (the task chip) has the node menu (unit-menu.js).
    if (event.target.closest("select, input, [data-unit-ref]")) return;
    event.preventDefault();
    openMenu(event.clientX, event.clientY, head);
  });
  head.addEventListener("keydown", (event) => {
    if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) {
      event.preventDefault();
      const rect = head.getBoundingClientRect();
      openMenu(rect.left + 16, rect.bottom, head);
    }
  });

  // ---------------------------------------------------------------- thread
  function nearBottom() {
    return thread.scrollHeight - thread.scrollTop - thread.clientHeight < 60;
  }

  thread.addEventListener("scroll", () => { stickToBottom = nearBottom(); }, { passive: true });

  function showEarlier() {
    const before = thread.scrollHeight;
    const blocks = threadBlocks(transcript?.items || []);
    if (blocks.length <= limit && transcript?.offset > 0) {
      sessionStream.setTail(viewKey(), (transcript.items?.length || 0) + 400).catch(() => {});
    }
    limit += BLOCK_WINDOW;
    stickToBottom = false;
    paintThread();
    thread.scrollTop += thread.scrollHeight - before;
  }

  function stateNode(node) {
    blockNodes.clear();
    clear(column);
    earlier.hidden = true;
    liveRow.hidden = true;
    stopLive();
    column.appendChild(node);
  }

  function paintThread() {
    const session = current();
    if (!session) {
      activityChips.update([], { session: null });
      mainData = null;
      stateNode(h("div", { class: "ssb-empty" }, icon("message", "lg"),
        h("b", null, t("session.sidebar.empty_title")), h("div", null, t("session.sidebar.empty_hint"))));
      return;
    }
    if (transcriptFor !== selectedId || !transcript) {
      stateNode(transcriptError
        ? h("div", { class: "ssb-note err", role: "alert" }, icon("alert", "sm"), h("span", null, transcriptError))
        : h("div", { class: "ssb-empty" }, h("span", { class: "spinner" }), t("tasks.thread.loading")));
      return;
    }
    const items = transcript.items || [];
    const all = threadBlocks(items);
    if (!blockNodes.size) drawn = 0;
    drawn = drawLimit(drawn, limit);
    const { blocks, hidden: hiddenBlocks } = windowBlocks(all, drawn);
    if (Math.min(limit, all.length) > drawn) {
      const height = thread.scrollHeight;
      requestAnimationFrame(() => {
        const top = thread.scrollTop;
        const bottom = stickToBottom;
        paintThread();
        if (!bottom) thread.scrollTop = top + (thread.scrollHeight - height);
      });
    }
    const hidden = (hiddenBlocks ? Math.max(0, all.length - limit) : 0) + Number(transcript.offset || 0);
    earlier.hidden = !hidden;
    earlier.textContent = hidden ? t("session.sidebar.earlier", { n: hidden }) : "";
    if (!all.length) {
      stateNode(h("div", { class: "ssb-empty" }, h("div", null, t("tasks.thread.empty"))));
      paintLive(session, liveActivity(items, session));
      return;
    }
    if (column.firstChild && !blockNodes.size) clear(column);   // a loading or empty state
    const follow = stickToBottom;
    const desired = [];
    const seen = new Set();
    for (const block of blocks) {
      seen.add(block.key);
      const signature = `${blockSignature(block)}#${block.kind === "tools" && openTools.has(block.key) ? "open" : ""}`;
      let entry = blockNodes.get(block.key);
      if (!entry || entry.signature !== signature) {
        const node = renderBlock(block);
        if (entry?.node && entry.node.parentNode === column) entry.node.replaceWith(node);
        entry = { signature, node };
        blockNodes.set(block.key, entry);
      }
      desired.push(entry.node);
    }
    for (const key of [...blockNodes.keys()]) if (!seen.has(key)) blockNodes.delete(key);
    let ref = column.firstChild;
    for (const node of desired) {
      if (node === ref) ref = ref.nextSibling;
      else column.insertBefore(node, ref);
    }
    while (ref) {
      const next = ref.nextSibling;
      column.removeChild(ref);
      ref = next;
    }
    paintLive(session, activeTab() ? null : liveActivity(items, session));
    if (follow) thread.scrollTop = thread.scrollHeight;
  }

  // A sub-agent or background task chosen in the activity list.
  function revealItem(itemId) {
    if (activeTab()) setTab("");
    const all = threadBlocks(transcript?.items || []);
    const key = blockKeyFor(all, itemId);
    if (!key) return;
    const index = all.findIndex((block) => block.key === key);
    if (index >= 0 && all.length - index > limit) limit = all.length - index;
    if (key.startsWith("tools-")) openTools.add(key);
    blockNodes.delete(key);
    stickToBottom = false;
    paintThread();
    const node = blockNodes.get(key)?.node;
    if (!node) return;
    node.scrollIntoView({ block: "center", behavior: "smooth" });
    node.classList.add("sa-flash");
    setTimeout(() => node.classList.remove("sa-flash"), 1600);
  }

  function artifactMarkdown(text) {
    const id = selectedId;
    return String(text || "").replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (match, alt, src) => (
      /^(https?:|data:|\/)/i.test(src) ? match : `![${alt}](${api.sessionArtifactUrl(id, src, true)})`));
  }

  function copyButton(getText) {
    return h("button", {
      class: "sw-act-btn", type: "button", title: t("tasks.thread.copy"), "aria-label": t("tasks.thread.copy"),
      onclick: async () => {
        const ok = await copyText(getText());
        ctx.toast?.(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
      },
    }, icon("copy", "sm"));
  }

  function messageActions(item) {
    return h("div", { class: "ssb-msg-actions" }, copyButton(() => item.text || ""),
      activeTab() ? null : messageForkButton(ctx, current(), item, (next) => select(next.id)));
  }

  function renderBlock(block) {
    const item = block.item || {};
    if (block.kind === "separator") {
      return h("div", { class: "ssb-sep" }, block.at ? relativeTime(block.at) : "");
    }
    if (block.kind === "user") {
      return h("div", { class: "ssb-msg ssb-user", dataset: { itemId: item.id } },
        turnImages(item.images, (path) => api.sessionArtifactUrl(selectedId, path, true),
          (src, path) => openImageLightbox({
            src, alt: path.split("/").pop(), title: path.split("/").pop(), className: "sw-image-lightbox",
            actions: [h("a", { class: "btn sm ghost", href: src, download: true }, icon("download", "sm"), t("action.download"))],
          })),
        h("div", { class: "sw-bubble" }, ...linkedText(item.text)), messageActions(item));
    }
    if (block.kind === "assistant") {
      return h("div", { class: `ssb-msg ssb-assistant ${item.streaming ? "streaming" : ""}`.trim(), dataset: { itemId: item.id } },
        h("div", { class: "sw-prose" }, assistantRichText(artifactMarkdown(item.text))),
        messageActions(item));
    }
    if (block.kind === "tools") return renderTools(block);
    if (block.kind === "reasoning") {
      return h("details", { class: `sw-act sw-thought ssb-act ${item.streaming ? "running" : ""}`.trim() },
        h("summary", { class: "sw-act-head" },
          h("span", { class: "sw-act-icon" }, icon("sparkles", "sm")),
          h("span", { class: "sw-act-label" }, item.streaming ? t("tasks.thread.thinking") : t("tasks.thread.thought")),
          h("span", { class: "sw-act-chev" }, icon("chevronRight", "sm"))),
        h("div", { class: "sw-act-body sw-thought-body" }, assistantRichText(item.text || "")));
    }
    if (block.kind === "error") {
      return h("div", { class: "ssb-note err", role: "alert" }, icon("alert", "sm"), h("span", null, ...linkedText(item.text)), messageActions(item));
    }
    if (block.kind === "permission") {
      return h("div", { class: "ssb-note warn" }, icon("shield", "sm"),
        h("span", null, t("session.sidebar.approval")),
        h("button", { class: "link", type: "button", onclick: openPage }, t("session.sidebar.open_page")));
    }
    return h("div", { class: `ssb-note ${item.level || "info"}`.trim() }, icon("info", "sm"), h("span", null, ...linkedText(item.text)));
  }

  // Tool and terminal output: one collapsed row per run of tool calls (the
  // Sessions page draws the same rows).
  function renderTools(block) {
    return renderToolGroupRow(block, {
      openSet: openTools,
      summary: toolGroupSummary(block.items),
      extraClass: "ssb-act",
      onToggle: (open) => {
        const entry = blockNodes.get(block.key);
        if (entry) entry.signature = `${blockSignature(block)}#${open ? "open" : ""}`;
      },
      onFull: (itemId) => fullToolItem(selectedId, itemId, activeTab()),
      onImage: (itemId, n) => toolImage(selectedId, itemId, n, activeTab()),
      onOpenAgent: activeTab() ? null : (item) => openAgent(item.id, item.input?.description || item.input?.subagent_type || ""),
    });
  }

  function stopLive() {
    if (liveTimer) clearInterval(liveTimer);
    liveTimer = null;
  }

  function paintLive(session, live) {
    if (!live) {
      liveRow.hidden = true;
      stopLive();
      return;
    }
    liveRow.hidden = false;
    liveRow.dataset.phase = live.phase;
    const phase = live.phase === "running" || live.phase === "editing" ? "working" : live.phase;
    const tick = () => {
      if (!el.isConnected || liveRow.hidden) { stopLive(); return; }
      clear(liveRow);
      liveRow.append(h("span", { class: "sw-live-dot" }), h("span", { class: "sw-live-label" }, t(`tasks.thread.phase_${phase}`)),
        h("span", { class: "ssb-muted" }, live.since ? fmtDuration(live.since) : ""));
    };
    tick();
    if (!liveTimer) liveTimer = setInterval(() => { if (visible()) tick(); }, 1000);
  }

  // -------------------------------------------------------------- composer
  function autoGrow() {
    input.style.height = "auto";
    input.style.height = `${Math.min(input.scrollHeight || 0, 220)}px`;
  }

  function attached() {
    const session = current();
    return session ? contextItems(session.id) : newContext;
  }

  function candidates() {
    const S = ctx.S;
    const graphSelections = (ctx.graphs || []).map((graph) => [...(graph?.selectedNodes || [])]);
    return contextCandidates({
      detail: S.detail, drawerOpen: S.drawerOpen, selectedId: S.selectedId, units: S.units,
      editorKey: S.editorKey, tab: S.tab, graphSelections,
    });
  }

  async function attach(candidate) {
    const session = current();
    if (!session) {
      newContext = [...newContext.filter((item) => item.uid !== candidate.uid), pendingUnitContext(candidate)];
      paintComposer(true);
      return;
    }
    try {
      await attachSessionContext(session.id, { kind: "unit", uid: candidate.uid });
    } catch (err) {
      ctx.toast?.(err.message, "err");
    }
  }

  function detach(item) {
    const session = current();
    if (!session) {
      newContext = newContext.filter((entry) => entry.id !== item.id);
      paintComposer(true);
      return;
    }
    removeSessionContext(session.id, item.id);
  }

  function paintPicker() {
    clear(picker);
    picker.hidden = !pickerOpen;
    if (!pickerOpen) return;
    const taken = new Set(attached().map((item) => item.uid).filter(Boolean));
    const search = h("input", {
      class: "input ssb-picker-search", type: "search", placeholder: t("session.context.search_units_placeholder"),
      "aria-label": t("session.context.search_units"),
    });
    const list = h("div", { class: "ssb-picker-list" });
    const row = (unit, hint = "") => h("button", {
      class: "ssb-picker-row", type: "button", disabled: taken.has(unit.uid), title: `${unit.uid} · ${unit.title || ""}`,
      onclick: () => { pickerOpen = false; attach(unit); paintComposer(true); },
    }, icon(unit.type === "task" ? "tasks" : "target", "sm"), h("b", null, unit.uid),
      h("span", { class: "ssb-picker-title" }, unit.title || ""), hint ? h("span", { class: "ssb-muted" }, hint) : null);
    const fill = () => {
      clear(list);
      const query = search.value.trim().toLowerCase();
      const rows = query
        ? (ctx.S.units || []).filter((unit) => !unit.archived && `${unit.uid} ${unit.title || ""}`.toLowerCase().includes(query)).slice(0, 12)
        : candidates();
      if (!rows.length) list.appendChild(h("div", { class: "ssb-muted ssb-picker-empty" }, t(query ? "session.context.no_units" : "session.sidebar.no_selection")));
      for (const unit of rows) {
        list.appendChild(row(unit, query ? "" : t(unit.source === "open" ? "session.sidebar.ctx_open" : "session.sidebar.ctx_selected")));
      }
    };
    search.addEventListener("input", fill);
    search.addEventListener("keydown", (event) => {
      if (event.key === "Escape") { pickerOpen = false; paintComposer(true); input.focus(); }
    });
    fill();
    picker.append(h("div", { class: "ssb-picker-head" }, h("b", null, t("session.context.add")),
      h("span", { class: "spacer" }),
      h("button", { class: "icon-btn", type: "button", title: t("action.close"), onclick: () => { pickerOpen = false; paintComposer(true); } }, icon("x", "sm"))),
    search, list);
    requestAnimationFrame(() => search.focus());
  }

  function paintChips() {
    clear(chips);
    const items = attached();
    const taken = new Set(items.map((item) => item.uid).filter(Boolean));
    chips.appendChild(h("button", {
      class: `sw-chip ssb-add ${pickerOpen ? "on" : ""}`.trim(), type: "button", "data-ssb-add-context": "",
      title: t("session.context.add"), "aria-label": t("session.context.add"),
      onclick: () => { pickerOpen = !pickerOpen; paintComposer(true); },
    }, icon("plus", "sm")));
    for (const item of items) {
      chips.appendChild(h("span", { class: "sw-chip ssb-ctx", title: item.label }, icon(item.kind === "unit" ? "target" : "file", "sm"),
        h("span", { class: "ssb-ctx-label" }, item.label),
        h("button", {
          class: "ssb-ctx-x", type: "button", title: t("action.remove"), "aria-label": t("action.remove"), onclick: () => detach(item),
        }, icon("x", "sm"))));
    }
    // One click: the node the user is looking at (VS Code's "current file").
    const suggestion = candidates().find((candidate) => !taken.has(candidate.uid));
    if (suggestion) {
      chips.appendChild(h("button", {
        class: "sw-chip ssb-suggest", type: "button", "data-ssb-suggest": suggestion.uid,
        title: t("session.sidebar.attach_hint", { uid: suggestion.uid }),
        onclick: () => attach(suggestion),
      }, icon("plus", "sm"), h("span", { class: "ssb-ctx-label" }, suggestion.title ? `${suggestion.uid} · ${suggestion.title}` : suggestion.uid)));
    }
  }

  // The shown project's providers (session-presets.js): the same list as
  // the launch dialog, reloaded when the project changes and replaced when
  // a cached reply is revalidated.
  async function loadPresets() {
    if (presets || presetsLoading) return;
    const cached = cachedSessionPresets(ctx.S);
    if (cached) { presets = cached; return; }
    presetsLoading = true;
    try {
      await loadSessionPresets(ctx.S);
    } catch {
      presets = [];
    } finally {
      presetsLoading = false;
      presets = cachedSessionPresets(ctx.S) || presets;
      paintComposer(true);
    }
  }

  onSessionPresetsChanged(ctx.S, () => {
    presets = cachedSessionPresets(ctx.S);
    paintComposer(true);
  });

  function paintOptions() {
    clear(options);
    clear(configHost);
    configHost.hidden = true;
    const session = current();
    if (!presets) loadPresets();
    if (session) {
      const cur = choicesFor(session);
      const active = isActiveSession(session);
      const pending = hasNextTurnChanges(session, cur);
      const list = presets ? composerProviders(session.platform === "shell" ? presets : presets.filter((item) => item.id !== "shell"), cur.platform).providers : [];
      const preset = (presets || []).find((item) => item.id === cur.platform) || null;
      const allowedAccess = sessionPermissionModes(session, preset);
      if (!allowedAccess.length) allowedAccess.push("read_only");
      if (!allowedAccess.includes(cur.access_mode)) {
        cur.access_mode = sessionAccessMode(session, allowedAccess);
      }
      const acctRows = preset ? composerAccountChoices(preset, t) : [];
      const caps = preset?.provider_capabilities || {};
      const models = preset ? accountModelOptions(modelOptions(preset, caps), chosenAccountOption(preset, cur.model_account), t) : [];
      const efforts = preset ? modelEfforts(preset, caps, cur.model) : [];
      if (cur.effort && !efforts.includes(cur.effort)) cur.effort = "";
      const provLabel = preset ? presetLabel(preset) : (session.platform_label || cur.platform || "");
      const acctShort = cur.model_account && cur.model_account !== "server"
        ? (chosenAccountOption(preset, cur.model_account)?.label || session.model_account_label || "")
        : "";
      const modelShort = cur.model || t("tasks.thread.default_model");
      const chipText = [provLabel, acctShort, `${modelShort}${cur.effort ? ` · ${cur.effort}` : ""}`].filter(Boolean).join(" · ");

      options.append(h("button", {
        class: `sw-chip ssb-config-btn ${configOpen ? "on" : ""} ${active && pending ? "has-next" : ""}`.trim(),
        type: "button",
        "aria-expanded": configOpen ? "true" : "false",
        title: `${chipText} · ${t("session.composer.config_next")}`,
        onclick: () => { configOpen = !configOpen; pickerOpen = false; paintComposer(true); },
      },
        icon("sparkles", "sm"),
        h("span", { class: "sw-config-label" }, chipText),
        active && pending ? h("span", { class: "sw-next-turn-pill" }, t("session.composer.next_turn_badge")) : null,
        icon("chevron", "sm")));

      if (configOpen) {
        configHost.hidden = false;
        workerList.ensure();
        const provSel = h("select", {
          class: "sw-select", "aria-label": t("session.provider"), disabled: !presets,
          onchange: (event) => {
            const nextPreset = (presets || []).find((item) => item.id === event.target.value) || null;
            cur.platform = event.target.value;
            cur.model_account = "";
            cur.account_explicit = false;
            cur.model = "";
            cur.effort = "";
            if (nextPreset) {
              const nextModes = nextPreset.permission_modes || nextPreset.access_modes || ["read_only"];
              cur.access_mode = nextModes.includes(cur.access_mode) ? cur.access_mode
                : nextModes.includes("read_only") ? "read_only" : (nextModes[0] || "read_only");
            }
            cur.dirty = true;
            notifySessionChoicesChanged(session.id);
          },
        }, ...(list.length ? list : (preset ? [preset] : [])).map((item) => h("option", { value: item.id, selected: item.id === cur.platform }, presetLabel(item))));
        const acctSel = acctRows.length ? h("select", {
          class: "sw-select", "aria-label": t("session.composer.sel_account"),
          onchange: (event) => {
            cur.model_account = event.target.value;
            cur.account_explicit = true;
            const nextOpts = preset
              ? accountModelOptions(modelOptions(preset, caps), chosenAccountOption(preset, cur.model_account), t)
              : [];
            if (cur.model && nextOpts.length && !nextOpts.some((item) => item.id === cur.model)) {
              cur.model = "";
            }
            cur.dirty = true;
            notifySessionChoicesChanged(session.id);
          },
        }, acctRows.map((row) => h("option", { value: row.value, selected: row.value === (cur.model_account || ""), disabled: Boolean(row.disabled) }, row.label))) : null;
        if (cur.model && !models.some((item) => item.id === cur.model)) models.unshift({ id: cur.model, label: cur.model });
        const modelSel = h("select", {
          class: "sw-select", "aria-label": t("session.composer.sel_model"),
          onchange: (event) => {
            cur.model = event.target.value;
            const nextEfforts = preset ? modelEfforts(preset, caps, cur.model) : [];
            if (cur.effort && !nextEfforts.includes(cur.effort)) cur.effort = "";
            cur.dirty = true;
            notifySessionChoicesChanged(session.id);
          },
        }, h("option", { value: "", selected: !cur.model }, t("tasks.thread.default_model")),
        ...models.map((item) => h("option", { value: item.id, selected: item.id === cur.model }, item.label || item.id)));
        const effortSel = efforts.length ? h("select", {
          class: "sw-select", "aria-label": t("session.composer.effort_label"),
          onchange: (event) => { cur.effort = event.target.value; cur.dirty = true; notifySessionChoicesChanged(session.id); },
        }, h("option", { value: "", selected: !cur.effort }, t("session.composer.effort_default")),
        ...efforts.map((lv) => h("option", { value: lv, selected: lv === cur.effort }, t("session.effort_option", { effort: lv })))) : null;
        const accessSel = h("select", {
          class: `sw-select sw-access-select ${cur.access_mode}`.trim(),
          "aria-label": t("session.permission_mode"),
          disabled: allowedAccess.length < 2,
          onchange: (event) => {
            cur.access_mode = event.target.value;
            cur.dirty = true;
            notifySessionChoicesChanged(session.id);
          },
        }, allowedAccess.map((modeValue) => h("option", {
          value: modeValue, selected: modeValue === cur.access_mode,
          title: permissionModeDescription(modeValue),
        }, permissionModeLabel(modeValue))));
        const activeWorkerId = cur.worker_explicit ? (cur.worker_id || "") : (session.remote_worker?.id || "");
        const workerSel = (workers.length || activeWorkerId) ? h("select", {
          class: "sw-select ssb-worker-select",
          "aria-label": t("tasks.launcher.worker_select"),
          onchange: (event) => {
            cur.worker_id = event.target.value;
            cur.worker_explicit = true;
            cur.dirty = true;
            notifySessionChoicesChanged(session.id);
          },
        },
          h("option", { value: "", selected: !activeWorkerId }, t("session.sidebar.worker_server_only")),
          ...workers.map((w) => h("option", {
            value: w.id, selected: w.id === activeWorkerId, disabled: !w.online,
          }, `${w.name || w.id}${w.root_name ? ` · ${w.root_name}` : ""} (${t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline")})`)),
        ) : null;
        const field = (labelKey, ctrl) => h("label", { class: "sw-config-field" }, h("span", { class: "sw-config-field-label" }, t(labelKey)), ctrl);
        configHost.append(h("div", { class: "sw-composer-config ssb-config" },
          h("div", { class: "sw-config-head" },
            h("span", { class: `sw-config-head-badge ${active && pending ? "pending" : ""}`.trim() },
              t(active && pending ? "session.composer.next_turn_badge" : "session.composer.next_turn_short")),
            h("span", { class: "spacer" }),
            pending ? h("button", {
              class: "btn sm ghost sw-config-reset", type: "button",
              onclick: () => { resetSessionChoices(session.id); },
            }, t("session.composer.reset_next")) : null),
          h("div", { class: "sw-config-grid compact" },
            field("session.composer.sel_provider", provSel),
            acctSel ? field("session.composer.sel_account", acctSel) : null,
            field("session.composer.sel_model", modelSel),
            effortSel ? field("session.composer.sel_effort", effortSel) : null,
            field("session.composer.sel_access", accessSel),
            workerSel ? field("tasks.launcher.worker_select", workerSel) : null),
          active && pending ? h("div", { class: "sw-config-note next-turn" }, icon("clock", "sm"), h("span", null, t("session.composer.next_turn_running_hint"))) : null));
      }
      return;
    }
    if (!presets) {
      options.append(h("span", { class: "ssb-muted" }, t("session.composer.loading")));
      return;
    }
    const { providers } = composerProviders(presets);
    const offNote = switchedOffNote(presets);
    const preset = pickPreset(providers, choice.platform);
    if (!preset) {
      options.append(h("span", { class: "ssb-muted", title: offNote || null }, t("session.sidebar.no_provider")),
        h("button", { class: "link", type: "button", onclick: () => ctx.openSessionLaunch?.({}) }, t("session.sidebar.more")));
      return;
    }
    choice.platform = preset.id;
    workerList.ensure();
    const acctRows = composerAccountChoices(preset, t);
    if (choice.model_account && !acctRows.some((row) => row.value === choice.model_account && !row.disabled)) {
      choice.model_account = "";
    }
    const models = accountModelOptions(modelOptions(preset, preset.provider_capabilities || {}),
      chosenAccountOption(preset, choice.model_account), t);
    if (choice.model && !models.some((item) => item.id === choice.model)) models.unshift({ id: choice.model, label: choice.model });
    const provider = h("select", {
      class: "sw-select ssb-provider", "aria-label": t("session.provider"),
      onchange: (event) => {
        choice.platform = event.target.value;
        choice.model_account = "";
        choice.model = "";
        rememberSessionChoice(choice);
        paintComposer(true);
      },
    }, providers.map((item) => h("option", { value: item.id, selected: item.id === preset.id }, presetLabel(item))));
    if (offNote) provider.title = offNote;
    const account = acctRows.length ? h("select", {
      class: "sw-select ssb-account", "aria-label": t("session.composer.sel_account"), title: t("session.composer.account_next"),
      onchange: (event) => {
        choice.model_account = event.target.value;
        choice.model = "";
        rememberSessionChoice(choice);
        paintComposer(true);
      },
    }, acctRows.map((row) => h("option", { value: row.value, selected: row.value === (choice.model_account || ""), disabled: Boolean(row.disabled) }, row.label))) : null;
    const model = h("select", {
      class: "sw-select ssb-model", "aria-label": t("session.composer.sel_model"),
      onchange: (event) => { choice.model = event.target.value; rememberSessionChoice(choice); },
    }, h("option", { value: "", selected: !choice.model }, t("tasks.thread.default_model")),
    models.map((item) => h("option", { value: item.id, selected: item.id === choice.model }, item.label || item.id)));
    const onlineWorkers = workers.filter((w) => w && w.online);
    const chosenWorker = onlineWorkers.find((w) => w.id === selectedWorkerId) || null;
    const workerBtn = h("button", {
      class: `sw-chip ssb-worker-chip ${chosenWorker ? "is-attached" : ""} ${workerPanelOpen ? "open on" : ""}`.trim(),
      type: "button",
      "aria-expanded": String(workerPanelOpen),
      "data-ssb-worker-toggle": "",
      title: chosenWorker
        ? t("session.sidebar.worker_attached_title", { name: chosenWorker.name || chosenWorker.id })
        : t("session.sidebar.worker_connect_title"),
      onclick: () => {
        workerPanelOpen = !workerPanelOpen;
        pickerOpen = false;
        paintComposer(true);
        if (workerPanelOpen) refreshWorkers();
      },
    },
      icon("link", "sm"),
      h("span", { class: "ssb-worker-label" }, chosenWorker ? (chosenWorker.name || chosenWorker.id) : t("session.sidebar.worker_btn")),
      !chosenWorker && onlineWorkers.length
        ? h("span", { class: "ssb-worker-dot", title: t("tasks.launcher.worker_online_n", { n: onlineWorkers.length }) }, String(onlineWorkers.length))
        : null,
      icon("chevron", "sm"));

    options.append(provider, ...(account ? [account] : []), model, workerBtn);
    if (offNote) {
      options.append(h("span", { class: "ssb-muted ssb-provider-off", title: offNote, "aria-label": offNote, "data-ssb-provider-off": "" },
        icon("info", "sm")));
    }
    options.append(h("button", {
      class: "icon-btn ssb-more", type: "button", title: t("session.sidebar.more"), "aria-label": t("session.sidebar.more"),
      onclick: () => ctx.openSessionLaunch?.({
        prompt: input.value.trim(),
        platform: choice.platform,
        model_account: choice.model_account || "",
        model: choice.model || "",
        ...(selectedWorkerId ? { worker_id: selectedWorkerId, session_type: "remote_worker" } : {}),
      }),
    }, icon("settings", "sm")));

    if (workerPanelOpen) {
      configHost.hidden = false;
      const bridge = desktopWorkerBridge();
      const origin = typeof window !== "undefined" && window.location?.origin ? window.location.origin : "https://ark.example.com";
      const localOnline = onlineWorkers.find((w) => isLocalWorker(w, localBridge)) || null;
      const tokenArg = manualCmdToken ? `"${manualCmdToken}"` : '"$ARK_TOKEN"';
      const cmdText = `ark-server worker --server ${origin} --dir . --token ${tokenArg} --name MyLaptop`;

      const wSel = h("select", {
        class: "sw-select ssb-worker-select",
        "aria-label": t("tasks.launcher.worker_select"),
        disabled: localBridgeBusy,
        onchange: (e) => {
          markWorkerSelectChanged();
          const val = e.target.value;
          if (val === "__this_device__") {
            setTimeout(() => startLocalDeviceWorker({ selectAfter: true }), 0);
            return;
          }
          selectedWorkerId = val;
          setTimeout(() => paintComposer(true), 0);
        },
      },
        h("option", { value: "", selected: !selectedWorkerId }, t("session.sidebar.worker_server_only")),
        bridge && !localOnline
          ? h("option", { value: "__this_device__" },
            localBridgeBusy
              ? t("session.sidebar.worker_connecting_this")
              : t("session.sidebar.worker_this_device_opt", { name: localBridge?.name || localBridge?.hostname || t("session.sidebar.worker_this_device") }))
          : null,
        ...workers.map((w) => {
          const isHere = isLocalWorker(w, localBridge);
          const tag = isHere
            ? `${t("session.sidebar.worker_this_device")} · ${t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline")}`
            : t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline");
          return h("option", {
            value: w.id,
            selected: w.id === selectedWorkerId,
            disabled: !w.online,
          }, `${w.name || w.id} · ${w.os || "?"}${w.root_name ? ` · ${w.root_name}` : ""} (${tag})`);
        }));

      const allowOn = Boolean(localBridge?.allowAccess);
      const localRunning = Boolean(localBridge?.running || localOnline);
      const desktopBox = renderLocalWorkerCard({
        bridge,
        info: localBridge,
        busy: localBridgeBusy,
        onlineWorkers,
        onToggleAllow: (checked) => {
          if (checked) startLocalDeviceWorker({ allowAccess: true, selectAfter: !selectedWorkerId });
          else stopLocalDeviceWorker();
        },
        onAddDir: async () => {
          try {
            const cur = localBridge || (await bridge.status().catch(() => null)) || {};
            const { dirs } = normalizeWorkerDirs(cur);
            const picked = await bridge.pickDir(dirs[dirs.length - 1] || cur.defaultDir || "");
            if (!picked) return;
            const merged = mergeAddedDir(dirs, picked);
            if (!merged.added) {
              ctx.toast?.(t("session.sidebar.worker_dir_exists"));
              return;
            }
            if (localRunning || allowOn) {
              await startLocalDeviceWorker({
                dirs: merged.dirs,
                addDir: picked,
                allowAccess: allowOn,
                selectAfter: true,
                toastKey: "session.sidebar.worker_dir_added_toast",
              });
            } else {
              localBridge = patchBridgeDirs(cur, merged.dirs);
              paintComposer(true);
            }
          } catch (err) {
            ctx.toast?.(err?.message || String(err), "err");
          }
        },
        onRemoveDir: async (target) => {
          try {
            const cur = localBridge || (await bridge.status().catch(() => null)) || {};
            const { dirs } = normalizeWorkerDirs(cur);
            const nextDirs = removeDirAt(dirs, target);
            if (localRunning || allowOn) {
              await startLocalDeviceWorker({
                dirs: nextDirs,
                removeDir: target,
                allowAccess: nextDirs.length > 0 ? allowOn : false,
                selectAfter: false,
                toastKey: "session.sidebar.worker_dir_removed_toast",
              });
            } else {
              localBridge = patchBridgeDirs(cur, nextDirs);
              paintComposer(true);
            }
          } catch (err) {
            ctx.toast?.(err?.message || String(err), "err");
          }
        },
      });

      const manualDisclosure = h("details", { class: "ssb-worker-manual", open: manualCmdToken ? true : undefined },
        h("summary", { class: "ssb-worker-manual-sum muted" }, t("session.sidebar.worker_manual_toggle")),
        h("div", { class: "ssb-worker-cmd-box" },
          h("div", { class: "ssb-worker-cmd-head" },
            h("button", {
              class: "link", type: "button",
              onclick: async () => {
                try {
                  const res = await api.workerToken({ name: "cli" });
                  manualCmdToken = res?.token || "";
                  paintComposer(true);
                  ctx.toast?.(t("session.sidebar.worker_token_ready"), "ok");
                } catch (err) {
                  ctx.toast?.(err?.message || String(err), "err");
                }
              },
            }, t("session.sidebar.worker_mint_cmd")),
            h("button", {
              class: "link", type: "button",
              onclick: async () => {
                const ok = await copyText(cmdText);
                ctx.toast?.(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
              },
            }, t("action.copy"))),
          h("pre", { class: "launch-worker-cmd" }, cmdText)));

      configHost.append(h("div", { class: "sw-composer-config ssb-config ssb-worker-drawer", "data-ssb-worker-drawer": "" },
        h("div", { class: "sw-config-head" },
          h("span", { class: "sw-config-title" }, icon("link", "sm"), t("session.sidebar.worker_drawer_title")),
          h("span", { class: "spacer" }),
          h("button", {
            class: "link", type: "button",
            onclick: () => refreshWorkers({ toastErr: true }),
          }, workerList.loading ? t("action.loading") : t("action.refresh")),
          h("button", {
            class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("action.close"),
            onclick: () => { workerPanelOpen = false; paintComposer(true); },
          }, icon("x", "sm"))),
        h("div", { class: "ssb-worker-drawer-row" }, wSel),
        chosenWorker
          ? h("div", { class: "sw-config-note" }, icon("check", "sm"),
            h("span", null, t("tasks.launcher.worker_selected_hint", {
              files: chosenWorker.synced_files ?? 0,
              exec: chosenWorker.allow_exec ? t("tasks.launcher.worker_exec_on") : t("tasks.launcher.worker_exec_off"),
            })))
          : null,
        desktopBox,
        manualDisclosure));
    }
  }

  // Viewers and members the server will not run sessions for: disabled up
  // front with the reason, instead of failing after a click (D-0043/D-0044).
  function launchBlock() {
    return sessionLaunchBlock({ permission: ctx.S.session?.project_permission, local: Boolean(ctx.S.session?.local),
      launch: ctx.S.sessionLaunch }, withT);
  }

  function paintSend() {
    const action = composerAction(current(), { hasContent: Boolean(input.value.trim() || attached().length || images().length) });
    const stop = action === "stop";
    const block = stop ? null : launchBlock();
    input.disabled = Boolean(block);
    if (block) input.placeholder = block.message;
    const label = stop ? t("tasks.stop") : action === "steer" ? t("tasks.thread.send_steer") : t("tasks.thread.send");
    sendButton.classList.toggle("stop", stop);
    sendButton.classList.toggle("empty", action === "none");
    sendButton.disabled = busy || Boolean(block);
    sendButton.title = block ? block.message : `${label} · ${t(composerHintKey(turnRunning(current()), current()))}`;
    sendButton.setAttribute("aria-label", label);
    clear(sendButton);
    sendButton.appendChild(busy ? h("span", { class: "spinner" }) : icon(stop ? "stop" : "arrowUp", "sm"));
  }

  function images() {
    return sessionImages.get(selectedId || "") || [];
  }

  async function addImages(files) {
    const { images: added, errors } = await readImages(files, images().length);
    for (const message of errors) ctx.toast?.(message, "err");
    if (!added.length) return;
    sessionImages.set(selectedId || "", [...images(), ...added]);
    paintComposer(true);
  }

  function paintTray() {
    clear(tray);
    const node = imageTray(images(), (image) => {
      releaseImages([image]);
      sessionImages.set(selectedId || "", images().filter((entry) => entry.id !== image.id));
      paintComposer(true);
    });
    if (node) tray.appendChild(node);
  }

  // Queued messages of a running turn, each with "Send now".
  function paintQueue() {
    clear(queueHost);
    const session = current();
    const queued = pendingSteerItems(session || {});
    if (!queued.length) return;
    const interrupt = sendNowMode(session) === "interrupt" && isActiveSession(session);
    queueHost.append(h("div", { class: "ssb-queue-head" }, icon("send", "sm"), t("session.steer.queue_waiting", { n: queued.length })),
      ...queued.map((item) => h("div", { class: "ssb-queue-item" },
        h("span", { class: `ssb-queue-text ${item.status}`.trim(), title: item.error || item.text }, item.text),
        h("button", {
          class: "btn sm ghost", type: "button", "data-steer-now": item.id,
          title: item.status === "failed" ? (item.error || t("session.steer.retry")) : t(interrupt ? "session.steer.send_now_interrupt" : "session.steer.send_now_hint"),
          onclick: async (event) => {
            event.currentTarget.disabled = true;
            try {
              const data = await sendQueuedNow(session.id, item.id);
              ctx.toast?.(t(data.mode === "interrupt" ? "session.toast.sent_now_interrupt" : "session.toast.sent_now"), "ok");
              stickToBottom = true;
            } catch (err) { ctx.toast?.(err.message, "err"); }
          },
        }, t(item.status === "failed" ? "session.steer.retry" : interrupt ? "session.steer.send_now_interrupt_short" : "session.steer.send_now")),
        item.status === "failed" ? h("button", {
          class: "icon-btn", type: "button", title: t("session.steer.remove"), "aria-label": t("session.steer.remove"),
          onclick: () => api.sessionRemoveSteer(session.id, item.id).then((data) => { if (data.session) sessionStream.patchSession(data.session); })
            .catch((err) => ctx.toast?.(err.message, "err")),
        }, icon("x", "sm")) : null)));
  }

  function paintComposer(force = false) {
    const session = current();
    const cur = session ? peekSessionChoices(session.id) : null;
    const signature = [
      selectedId, session?.status || "", busy, pickerOpen, configOpen, Boolean(presets),
      workerPanelOpen, selectedWorkerId, workerList.loading, workers.map((w) => `${w.id}:${w.online ? 1 : 0}`).join(","),
      choice.platform, choice.model_account, choice.model,
      cur ? `${cur.platform}:${cur.model_account}:${cur.account_explicit ? 1 : 0}:${cur.model}:${cur.effort}:${cur.access_mode}:${cur.worker_id || ""}:${cur.worker_explicit ? 1 : 0}:${cur.dirty ? 1 : 0}` : "",
      launchBlock()?.code || "",
      images().map((image) => image.id).join(","),
      (session?.steer_queue || []).map((item) => `${item.id}:${item.status}`).join(","),
      attached().map((item) => item.id).join(","), candidates().map((item) => item.uid).join(","),
    ].join("|");
    if (!force && signature === composerSignature) return;
    composerSignature = signature;
    const mode = session ? composerModeEn(session, withT) : null;
    input.placeholder = !session ? t("session.sidebar.placeholder_new")
      : mode.mode === "steer" ? t("session.sidebar.placeholder_steer") : t("session.sidebar.placeholder_continue");
    if (pickerOpen !== !picker.hidden || pickerOpen) paintPicker();
    input.title = t(composerHintKey(turnRunning(session), session));
    paintQueue();
    paintTray();
    paintChips();
    paintOptions();
    paintSend();
  }

  input.addEventListener("input", () => { autoGrow(); paintSend(); });
  input.addEventListener("keydown", (event) => {
    const action = composerKeyAction(event, { running: turnRunning(current()) });
    if (!action || action === "newline") return;
    // An empty new session starts from the button, not from a stray Enter.
    if (!current() && !input.value.trim() && !images().length) { event.preventDefault(); return; }
    event.preventDefault();
    send(action === "now");
  });
  sendButton.addEventListener("click", () => send());

  async function stop() {
    const session = current();
    if (!session) return;
    try {
      await stopAgentSession(session.id);
      ctx.toast?.(t("tasks.status.stopping"), "ok");
    } catch (err) { ctx.toast?.(err.message, "err"); }
  }

  async function send(now = false) {
    if (busy) return;
    const session = current();
    const text = input.value.trim();
    const action = composerAction(session, { hasContent: Boolean(text || attached().length || images().length) });
    if (action === "stop") { stop(); return; }
    if (action === "none") return;
    busy = true;
    paintComposer(true);
    try {
      if (action === "create") {
        const preset = pickPreset(composerProviders(presets || []).providers, choice.platform);
        if (!preset) throw new Error(t("session.sidebar.no_provider"));
        const allowedAccess = accessChoices(preset);
        const preferredAccess = defaultSessionAccess();
        const accessMode = allowedAccess.includes(preferredAccess) ? preferredAccess : allowedAccess[0];
        const created = await startAgentSession({
          platform: preset.id, model: choice.model,
          access_mode: accessMode,
          ...(choice.model_account ? { model_account: choice.model_account } : {}),
          ...(selectedWorkerId ? { worker_id: selectedWorkerId, session_type: "remote_worker" } : {}),
          title: newSessionTitle(text) || newSessionTitle(newContext[0]?.label || ""),
          prompt: text, context: [...newContext.map((item) => item.attachment), ...imageContext(images())],
        });
        workerPanelOpen = false;
        releaseImages(images());
        sessionImages.delete("");
        rememberSessionChoice({ platform: preset.id, model: choice.model, model_account: choice.model_account });
        newContext = [];
        drafts.delete(NEW_SESSION);
        input.value = "";
        if (created?.id) {
          sessions = [created, ...sessions.filter((item) => item.id !== created.id)];
          selected(created.id);
        }
      } else {
        const mode = composerModeEn(session, withT).mode;
        const cur = choicesFor(session);
        const pending = hasNextTurnChanges(session, cur);
        const nextTurnOverride = isActiveSession(session) && !turnRunning(session) && pending;
        const sendChoices = {
          platform: cur.platform, model: cur.model, effort: cur.effort, access_mode: cur.access_mode,
          ...(cur.account_explicit || cur.platform !== session.platform ? { model_account: cur.model_account } : {}),
          ...(cur.worker_explicit ? { worker_id: cur.worker_id || "", worker_explicit: true } : {}),
        };
        const data = await sendSessionMessage(session, text, {
          mode, context: [...contextPayload(session.id), ...imageContext(images())],
          choices: sendChoices, now: now && mode === "steer", nextTurnOverride,
        });
        releaseImages(images());
        sessionImages.delete(session.id);
        if (data.mode) {
          ctx.toast?.(t(data.mode === "interrupt" ? "session.toast.sent_now_interrupt" : "session.toast.sent_now"), "ok");
        } else if (mode === "steer" && !nextTurnOverride) {
          const status = data.steer?.status;
          if (status === "failed") ctx.toast?.(t("session.toast.steer_failed"), "err");
          else if (status === "queued") ctx.toast?.(t("session.toast.steer_queued"), "ok");
        } else {
          resetSessionChoices(session.id);
          configOpen = false;
        }
        clearSessionContext(session.id);
        drafts.delete(session.id);
        input.value = "";
        stickToBottom = true;
        sessionStream.transcript(viewKey()).catch(() => {});
      }
    } catch (err) {
      ctx.toast?.(err.message, "err");
    } finally {
      busy = false;
      autoGrow();
      paintComposer(true);
      input.focus();
    }
  }

  // ------------------------------------------------------------------ boot
  paintHead();
  paintComposer(true);

  return {
    el,
    newSession,
    openPage,
    /**
     * "Message agent" on an agent session ARK runs: select it, put the
     * node (if any) into its context and focus the composer.
     */
    async openSession(id, { unit = "" } = {}) {
      if (!id) return;
      if (external.target) setExternal("");
      if (!sessions.some((session) => session.id === id)) await sessionStream.refreshSessions().catch(() => {});
      if (id !== selectedId) selected(id);
      paintHead();
      paintComposer(true);
      if (unit) {
        try { await attachSessionContext(id, { kind: "unit", uid: unit }); } catch (err) { ctx.toast?.(err.message, "err"); }
      }
      requestAnimationFrame(() => input.focus());
    },
    /** "Message agent" on an agent ARK did not start: its conversation. */
    openConversation(target, { unit = "" } = {}) {
      if (!target) return;
      setExternal(target, { unit });
      external.focus();
    },
    get conversation() { return external.target; },
    // Execute › Runs: show `node` (the page's session list) in this view.
    showList(node) {
      if (node && node !== listOwner) {
        clear(listSlot);
        listSlot.appendChild(node);
      }
      if (node) listOwner = node;
      syncListMode();
    },
    get listMode() { return el.classList.contains("list-mode"); },
    refreshList() {
      sessionStream.refreshSessions().catch(() => {});
      listOwner?.querySelector("[data-session-library]")?.reload?.();
    },
    // The view became visible (first show included).
    shown() {
      if (external.target) external.shown();
      else external.refreshList();
      syncFollow();
      paintHead();
      paintComposer(true);
      scheduler.request();
      scheduler.flush();
      if (!listLoaded) sessionStream.refreshSessions().catch(() => {});
      workerList.ensure();
    },
    relocalize() {
      activityChips.relocalize();
      external.relocalize();
      headSignature = "";
      statusSignature = "";
      blockNodes.clear();
      clear(column);
      switcher.setAttribute("aria-label", t("session.sidebar.switch"));
      input.setAttribute("aria-label", t("tasks.thread.composer_label"));
      input.title = t("tasks.thread.composer_keys");
      paintHead();
      paintComposer(true);
      scheduler.request();
    },
    get selectedId() { return selectedId; },
  };
}
