// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Tasks → Sessions workspace: session rail, conversation thread (polled line-buffered stdout/stderr), details rail.
import { sessionQuickToolsSection } from "./session-sideask.js";
import { renderComplianceBadges, sessionComplianceSection } from "./session-compliance-ui.js";
import { keepDraft, dropDraft, draftText, setDraft, subscribeDraft } from "./drafts.js";
import { h, clear, richText, emptyState, fmtDateTime, relativeTime, copyText, download, highlightCode } from "./dom.js";
import { t, locale, localizeServer } from "./i18n.js";
import { icon } from "./icons.js";
import { openImageLightbox as openSharedLightbox, openMediaLightbox } from "./image-viewer.js";
import { saveDownload, saveDownloadAs } from "./download-link.js";
import { tryAutoplayVideo } from "./video-preview.js";
import { api, peekCached } from "./api.js";
import { confirmDialog, openModal } from "./components.js";
import { buildSessionTypeHelpIcon } from "./concept-help.js"; import { simpleModeActive, simpleSessionUiOptions } from "./simple-mode-ui.js"; import { pluginSessionComposerModeControl, pluginSessionDetailsSlots } from "./plugin-host.js";
import {
  filterSessions, foldChildSessions, groupSessions as groupSessionsEn, hasNextTurnChanges, isActiveSession, mediaKind,
  nextSelection, sessionAncestors, sessionDescendants,
  sessionTitle as sessionTitleEn, sortSessions, formatBytes,
  SESSION_TAB_STORE_KEY, activateFileTab, closeFileTab, composerMode as composerModeEn,
  fileLanguage, fileViewKind, formatTokens, normalizeTabState, openFileTab,
  steerLabel as steerLabelEn, tabLabel as tabLabelEn, worktreeLabel, worktreeConflict,
  approvalRequestLabel as approvalRequestLabelEn, approvalStatusLabel as approvalStatusLabelEn,
  canDecideApproval, editableSteer,
  forkRelationLabel as forkRelationLabelEn, isApprovalMode, pendingApprovals,
  permissionModeDescription as permissionModeDescriptionEn,
  permissionModeLabel as permissionModeLabelEn, queuedSteerItems, sessionAccessMode, sessionPermissionModes,
  sessionSupportsApproval, steerMoveOrder,
  blockSignature, liveActivity, threadBlocks, sessionPhase, shownStatus, busyWork, busyReason, toolCommand, toolGroupSummary, toolKind, toolPaths,
  CUSTOM_MODEL_VALUE, defaultModelOption, modelEfforts, isEffortFixedByModel, modelOptionLabel as modelOptionLabelEn, modelOptions,
  modelPickerGroups, modelSourceSummary, sessionHeaderModel, headerStateKey, sessionInfoFacts, sessionLaunchBlock,
} from "./session-model.js";
import {
  sessionStream, sessionApiFor, attachSessionContext, sendSessionMessage, stopAgentSession, sendQueuedNow, fullToolItem, sessionImages, toolImage,
  renameAgentSession,
} from "./session-stream.js";
import { TRANSCRIPT_SHARE_MS, transcriptKey } from "./session-stream-model.js"; import { groupTunnelDevices, renderPreferredDevicesPicker, visibleWorkerOptions } from "./tunnel-devices-panel.js"; import { canCap } from "./capabilities.js";
import { pickThroughput, createThroughputBadge, syncThroughputBadges, syncLiveThroughputNode, renderThroughputDetail, syncThroughputDetail } from "./session-throughput.js";
import { capFirst, fmtDuration, textValue, renderToolGroup as renderToolGroupRow, inlineRename } from "./session-thread-parts.js";
import { createActivityChips, activityRow } from "./session-activity.js";
import { createSessionJumpPill } from "./session-jump-pill.js";
import { activityList, activitySignature, blockKeyFor } from "./session-activity-model.js";
import {
  composerKeyAction, composerHintKey, composerPlaceholderKey, sendNowMode, imageContext, windowBlocks, drawLimit, turnRunning, stopLabelKey, stopBackgroundMode,
  loadAgentTabs, saveAgentTabs, openAgentTab as openAgentTabIn, closeAgentTab, activateAgentTab,
  tabRoot, openForkTab, loadBlocks, toggleBlock, contextCandidates, sessionProjectId,
} from "./session-sidebar-model.js";
import { sessionSteerMode } from "./session-steer-pref.js";
import { steerUptakeLabel, steerPanelItems, steerToastKey, steerCanResend, steerRetryKey, isLongSteerText } from "./session-steer-uptake.js";
import { readImages, releaseImages, imageTray, bindImageInput, imagePicker, turnImages } from "./session-images.js";
import {
  broadcastWorkerBridge, isLocalWorker, isWorkerBridgeBusy, localWorkerSettingsTarget, markWorkerSelectChanged,
  normalizeWorkerDirs, renderLocalWorkerCard, runWorkerBridgeOp, waitForWorkerRoots,
} from "./remote-worker-card.js";
import { handoffMenuItems, messageForkButton } from "./session-handoff.js";
import { openContextMenu, contextMenuOpen } from "./context-menu.js";
import { closeDeleteItems, sessionRowMenuItems, stopBackgroundItems, appendSessionPluginMenuItems } from "./session-menu.js";
import { scheduleNextFrame, syncSessionListNotices, syncSessionListSelection } from "./session-list-dom.js";
import { longPressMenu, swipeDownToClose, watchKeyboard } from "./session-touch.js";
import { openTranscript } from "./session-library.js";
import { delegateImageContextMenu } from "./image-copy.js";
import { SESSION_NOTICES, sessionNotices, sessionTurnEnded, viewSession } from "./session-notices.js";
import { createAgentConversation, presenceMark } from "./agent-conversation.js";
import { filterConversations, agentName, conversationPresence, THREAD_POLL_MS } from "./agent-conversation-model.js";
import { accountModelOptions, alternativeAccounts, chosenAccountOption, composerAccountChoices } from "./model-accounts-model.js";
import { lowQuotaNotice } from "./quota-bar.js";
import { composerProviders } from "./launch-dialog-model.js";
import { cachedSessionPresets, loadSessionPresets, onSessionPresetsChanged, switchedOffNote } from "./session-presets.js";
import {
  getSessionChoices, peekSessionChoices, notifySessionChoicesChanged, resetSessionChoices, subscribeSessionChoices,
  accessSelectState, applyAccessSelectValue, reconcileSessionChoices,
} from "./session-composer-store.js";

// session-model.js is dependency-free; inject the app translator here.
const withT = { t };
const groupSessions = (sessions, groupBy) => groupSessionsEn(sessions, groupBy, withT);
const sessionTitle = (session) => sessionTitleEn(session, withT);
const composerMode = (session) => composerModeEn(session, withT);
const steerLabel = (item) => steerUptakeLabel(item, withT) || steerLabelEn(item, withT); // uptake: T-0733
const tabLabel = (path) => tabLabelEn(path, withT);
const approvalRequestLabel = (item) => approvalRequestLabelEn(item, withT);
const approvalStatusLabel = (item) => approvalStatusLabelEn(item, withT);
const forkRelationLabel = (session) => forkRelationLabelEn(session, withT);
const permissionModeLabel = (mode) => permissionModeLabelEn(mode, withT);
const permissionModeDescription = (mode) => permissionModeDescriptionEn(mode, withT);

// Labels are i18n keys, resolved with t() at render time.
const FILTERS = [["all", "action.all"], ["active", "session.group.active"],
  ["completed", "session.group.completed"], ["subagents", "session.filter.subagents"]];
const GROUPS = [["status", "filters.status"], ["worktree", "session.group_by.worktree"],
  ["agent", "tasks.filter_agent"], ["task", "type.task"]];
const RAIL_TABS = [
  ["overview", "nav.overview", null],
  ["subagents", "session.filter.subagents", "subagents"],
  ["background", "session.activity.background_title", "background"],
  ["media", "inspector.media", "media"],
  ["docs", "session.tab.docs", "docs"],
  ["artifacts", "tasks.session_artifacts", null],
];
const STREAM_ACTIVE = ["starting", "running", "idle", "stopping"];

function statusText(status) {
  const key = `tasks.status.${status}`;
  return t(key) === key ? status : t(key);
}

function platformLabel(session) {
  const id = session?.platform || session?.id || "";
  const key = `tasks.platform.${id}`;
  const translated = t(key);
  return translated === key ? (session?.platform_label || id) : translated;
}

function statusDot(status) {
  return h("span", { class: `sw-dot ${status}`.trim(), title: statusText(status) });
}

function statusPill(status) {
  return h("span", { class: `sw-status ${status}`.trim() }, h("i"), capFirst(statusText(status)));
}

function sessionCwd(session) {
  if (session?.worktree?.path) return session.worktree.path;
  const cwd = session?.cwd || "";
  return !cwd || cwd === "." ? t("tasks.workspace_root") : cwd;
}

function sessionTime(value) {
  if (!value) return "—";
  return relativeTime(value);
}




export function renderSessionWorkspace(ctx, { onLaunch, tasks = [], related: relatedNode = null, library = null, docked = false } = {}) {
  const S = ctx.S;
  const bootQuery = new URLSearchParams(location.search);
  let sessions = sortSessions(S.taskSessions || []);
  let groups = Array.isArray(S.sessionGroups) ? S.sessionGroups : [];
  let selectedId = nextSelection(sessions, bootQuery.get("session") || S.selectedSessionId);
  // An open conversation with an agent ARK did not start (agent-conversation.js):
  // listed under "External agents", shown in place of the session.
  let selectedExternal = bootQuery.get("conversation") || S.selectedConversation || "";
  let query = S.sessionQuery || "";
  let filter = S.sessionFilter || "all";
  let groupBy = S.sessionGroupBy || "status";
  let railTab = ["overview", "subagents", "background", "media", "docs", "artifacts"].includes(bootQuery.get("rail"))
    ? bootQuery.get("rail") : (S.sessionRailTab || "overview");
  let threadMode = S.sessionThreadMode || "thread";
  let pendingFiles = bootQuery.getAll("file").filter(Boolean);
  if (railTab !== "overview") S.sessionRailTab = railTab;

  let transcript = null;
  let transcriptFor = "";
  let transcriptLoading = false;
  let transcriptError = "";
  let transcriptSeq = 0;
  let detail = null;
  let detailFor = "";
  let detailLoading = false;
  let media = null;
  let mediaFor = "";
  let mediaLoading = false;
  let mediaError = "";
  let taskArtifacts = null;
  let taskArtifactsFor = "";
  let taskArtifactsLoading = false;
  let taskArtifactsError = "";
  const openTools = new Set();
  const blockNodes = new Map();
  let liveTimer = null;
  let liveState = null;
  let composerInput = null;
  let collapsedGroups = new Set();
  const expandedFamilies = new Set();
  const collapsedFamilies = new Set();
  let revealedToken = "";
  let contextOpen = false;
  let steerEditing = null;
  const expandedSteerIds = new Set();
  const approvalBusy = new Set();
  let artifactState = { path: "", for: "", data: null, loading: false, error: "", preview: null, previewLoading: false };
  let destroyed = false;
  let lastSessionSignature = "";
  let composerSignature = "";
  let pollingTranscript = false;
  let rawState = { stream: "stdout", offsets: { stdout: 0, stderr: 0 }, entries: [], following: true, loading: false, error: "", for: "" };
  let presets = [];
  let presetsLoaded = false;
  let presetsError = "";
  let draftBySession = {};
  // Shared with the Sessions sidebar view: context attached there shows here,
  // and per-session composer settings bind to the exact same store (session-composer-store.js).
  const contextBySession = sessionStream.contexts;
  let contextPickerOpen = false;
  let composerConfigOpen = false;
  let reasoningOpen = false;
  let workers = [];
  let workersLoaded = false;
  let workersLoading = false;
  let localBridge = null;
  let localBridgeBusy = false;
  let selectedConfigWorkerId = "";
  const fileTabs = loadTabStore();
  const fileCache = new Map();
  const fileModes = new Map();

  function loadTabStore() {
    try {
      const raw = JSON.parse(localStorage.getItem(SESSION_TAB_STORE_KEY) || "{}");
      if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
      const out = {};
      for (const [id, value] of Object.entries(raw)) {
        const state = normalizeTabState(value);
        if (state.tabs.length) out[id] = state;
      }
      return out;
    } catch {
      return {};
    }
  }

  function persistTabStore() {
    try { localStorage.setItem(SESSION_TAB_STORE_KEY, JSON.stringify(fileTabs)); } catch { /* storage disabled */ }
  }

  function tabState(session) {
    return normalizeTabState(fileTabs[session.id]);
  }

  function setTabState(session, state) {
    const normalized = normalizeTabState(state);
    if (normalized.tabs.length) fileTabs[session.id] = normalized;
    else delete fileTabs[session.id];
    persistTabStore();
  }

  function cacheFileKey(session, path) {
    return `${session.id}\u0000${path}`;
  }

  function patchSessionPayload(payload) {
    if (!payload?.id) return;
    const index = sessions.findIndex((session) => session.id === payload.id);
    if (index < 0) return;
    sessions[index] = { ...sessions[index], ...payload };
    const source = (S.taskSessions || []).find((session) => session.id === payload.id);
    if (source) Object.assign(source, payload);
    paintList();
    paintMain();
  }

  const listCount = h("span", { class: "sw-count" });
  const groupBar = h("div", { class: "sw-group-summary hidden" });
  let hoveringList = false;
  const listBody = h("div", { class: "sw-list", onpointerenter: () => { hoveringList = true; }, onpointerleave: () => { hoveringList = false; } });
  const searchInput = h("input", {
    class: "input sw-search", type: "search", value: query,
    placeholder: t("session.rail.search_placeholder"), "aria-label": t("session.rail.search_label"),
    oninput: (event) => {
      query = event.target.value;
      S.sessionQuery = query;
      paintList({ force: true });
    },
  });
  const filterButtons = {};
  const filterBar = h("div", { class: "sw-filterbar" });
  for (const [id, labelKey] of FILTERS) {
    const button = h("button", {
      class: `sw-filter ${filter === id ? "on" : ""}`.trim(), type: "button",
      onclick: () => {
        filter = id;
        S.sessionFilter = id;
        for (const [key, item] of Object.entries(filterButtons)) item.classList.toggle("on", key === id);
        paintList({ force: true });
      },
    }, t(labelKey));
    filterButtons[id] = button;
    filterBar.appendChild(button);
  }
  const groupSelect = h("select", {
    class: "select sw-group-select", "aria-label": t("session.rail.group_label"),
    onchange: (event) => { groupBy = event.target.value; S.sessionGroupBy = groupBy; paintList({ force: true }); },
  }, GROUPS.map(([id, labelKey]) => h("option", { value: id, selected: groupBy === id },
    t("session.rail.group_option", { label: t(labelKey) }))));

  const rail = h("aside", { class: "sw-rail", "aria-label": t("session.rail.label") },
    h("div", { class: "sw-rail-head" },
      h("div", { class: "sw-rail-title" }, h("span", null, t("tasks.sessions")), listCount),
      h("div", { class: "sw-rail-actions" },
        h("button", {
          class: "icon-btn sw-mobile-btn", type: "button", title: t("session.rail.close"),
          "aria-label": t("session.rail.close"), onclick: () => closeMobilePanels(),
        }, icon("x", "sm")),
        h("button", { class: "icon-btn", title: t("tasks.launch"), "aria-label": t("tasks.launch"), onclick: () => onLaunch() }, icon("plus", "sm")),
        h("button", { class: "icon-btn", title: t("action.refresh"), "aria-label": t("action.refresh"), onclick: () => refreshSessions() }, icon("refresh", "sm")))),
    h("div", { class: "sw-rail-tools" }, searchInput, filterBar, groupSelect),
    groupBar,
    listBody,
    h("div", { class: "sw-rail-foot" }, h("span", { class: "sw-live-dot" }), t("session.rail.foot")));

  const mainHeader = h("header", { class: "sw-main-head" });
  const thread = h("div", { class: "sw-thread", role: "log", "aria-live": "polite" });
  const column = h("div", { class: "sw-column" });
  const liveLabelNode = h("span", { class: "sw-live-label" });
  const liveTimeNode = h("span", { class: "sw-live-time" });
  const liveTpsNode = h("span", { class: "sw-live-tps", hidden: true });
  const liveRow = h("div", { class: "sw-live-row hidden", role: "status" },
    h("span", { class: "sw-live-spark" }, h("i"), h("i"), h("i")), liveLabelNode, liveTimeNode, liveTpsNode);
  const jumpPill = createSessionJumpPill({ thread, className: "sw-jump" });
  const threadWrap = h("div", { class: "sw-thread-wrap" }, thread, jumpPill.el);
  const composerHost = h("div", { class: "sw-composer" });
  // Sub-agents and background tasks of the open session (Paseo-style chips).
  const activityChips = createActivityChips({
    onOpenItem: (itemId) => revealThreadItem(itemId),
    onOpenSession: (id) => select(id),
    onOpenAgent: (entry) => openAgent(entry.itemId, entry.label),
  });
  // Main conversation and the sub-agents opened from it, as tabs.
  const tabStrip = h("div", { class: "sw-tabs", role: "tablist", hidden: true });
  const main = h("section", { class: "sw-main" }, mainHeader, tabStrip, threadWrap, activityChips.el, composerHost);

  const sideHead = h("div", { class: "sw-side-head" });
  const sideTabs = h("div", { class: "sw-side-tabs", role: "tablist" });
  const sideBody = h("div", { class: "sw-side-body", role: "tabpanel" });
  const side = h("aside", { class: "sw-side", "aria-label": t("session.details.title") }, sideHead, sideTabs, sideBody);

  // Phone drawers: the rail and details panel become off-canvas sheets at
  // <=760px while the conversation keeps the full width.  Desktop layout is
  // untouched by these classes.
  const mobileScrim = h("div", {
    class: "sw-mobile-scrim hidden", role: "presentation",
    onclick: () => closeMobilePanels(),
  });
  const mobileQuery = typeof window.matchMedia === "function"
    ? window.matchMedia("(max-width: 760px)") : null;
  const isPhone = () => Boolean(mobileQuery?.matches);
  // An open sheet is a history entry: the Android back gesture closes it
  // before it leaves the page.
  function closeMobilePanels(fromHistory = false) {
    const open = rail.classList.contains("mobile-open") || side.classList.contains("mobile-open");
    rail.classList.remove("mobile-open");
    side.classList.remove("mobile-open");
    mobileScrim.classList.add("hidden");
    if (open && !fromHistory && history.state?.swSheet) history.back();
  }
  function openMobilePanel(panel) {
    if (!isPhone()) return;
    rail.classList.toggle("mobile-open", panel === "rail");
    side.classList.toggle("mobile-open", panel === "side");
    mobileScrim.classList.toggle("hidden", !panel);
    if (panel && !history.state?.swSheet) history.pushState({ ...(history.state || {}), swSheet: panel }, "");
  }
  const onHistory = () => {
    if (destroyed) { window.removeEventListener("popstate", onHistory); return; }
    if (!history.state?.swSheet) closeMobilePanels(true);
  };
  window.addEventListener("popstate", onHistory);
  // Finished sessions not opened yet (session-notices.js): the list's marks.
  const onNotices = () => {
    if (destroyed) { window.removeEventListener(SESSION_NOTICES, onNotices); return; }
    syncSessionListNotices(listBody, sessionNotices(ctx).unseen, t);
    if (!hoveringList) paintList();
  };
  window.addEventListener(SESSION_NOTICES, onNotices);
  let lastTurnEnds = "";
  const railHandle = h("div", { class: "sw-sheet-handle", "aria-hidden": "true" });
  const sideHandle = h("div", { class: "sw-sheet-handle", "aria-hidden": "true" });
  rail.prepend(railHandle);
  side.prepend(sideHandle);
  swipeDownToClose(rail, [railHandle], () => closeMobilePanels());
  swipeDownToClose(side, [sideHandle, sideHead], () => closeMobilePanels());
  if (isPhone()) watchKeyboard();

  // Stored session contexts (ARK and uploaded) sit under the session list.
  if (library) rail.appendChild(library);
  // In the Sessions view: the view's header is the only header; the list and
  // the grouping info are collapsible blocks (state remembered).
  if (docked || isPhone()) {
    const tools = rail.querySelector(".sw-rail-tools");
    const foot = rail.querySelector(".sw-rail-foot");
    listCount.title = t("session.rail.foot");
    const block = (key, label, extra, ...parts) => {
      const state = loadBlocks();
      const head = h("button", { class: "sw-block-head", type: "button", "aria-expanded": state[key] ? "true" : "false",
        dataset: { block: key } }, icon("chevronRight", "sm"), h("span", null, label), extra);
      const body = h("div", { class: "sw-block-body", hidden: !state[key] }, ...parts);
      head.addEventListener("click", () => {
        const next = toggleBlock(key);
        body.hidden = !next[key];
        head.setAttribute("aria-expanded", next[key] ? "true" : "false");
      });
      return h("div", { class: `sw-block ${key}` }, head, body);
    };
    const listBlock = block("list", t("session.block.list"), listCount, tools, listBody);
    const groupBlock = block("groups", t("session.block.groups"), null, groupBar);
    if (docked) rail.querySelector(".sw-rail-head")?.remove();   // the view's header is the header
    foot?.remove();
    rail.prepend(listBlock, groupBlock);
    // Phone sheet: its handle and its header (close, launch, refresh) on top.
    const railHead = rail.querySelector(".sw-rail-head");
    if (railHead) rail.prepend(railHead);
    rail.prepend(railHandle);
  }
  const root = h("div", { class: `sw-workspace ${docked ? "sw-docked" : ""}`.trim() }, rail, main, side);
  // Wide window: the list goes to the Sessions view, the details to the
  // Session properties view; the conversation takes the page.
  if (docked) {
    rail.classList.add("sw-docked-part");
    side.classList.add("sw-docked-part");
    ctx.sessionPage?.mount({ list: rail, props: side });
  }
  // Docked, the conversation fills the page: no height grip, no stored height.
  const resizer = docked ? null : h("div", {
    class: "sw-resizer", role: "separator", "aria-orientation": "horizontal",
    title: t("session.resize_hint"),
  }, h("span", { class: "sw-resizer-grip" }));
  const wrap = h("div", { class: "sw-shell" }, root, resizer, mobileScrim, relatedNode);
  const storedHeight = docked ? 0 : Number(localStorage.getItem("ark.sessionWorkspaceHeight") || 0);
  if (storedHeight >= 360) root.style.height = `${storedHeight}px`;
  resizer?.addEventListener("dblclick", () => {
    root.style.height = "";
    localStorage.removeItem("ark.sessionWorkspaceHeight");
  });
  resizer?.addEventListener("pointerdown", (event) => {
    event.preventDefault();
    const startY = event.clientY;
    const startH = root.getBoundingClientRect().height;
    const min = 360;
    // The default CSS height is the previous maximum; the manual ceiling is
    // raised beyond it so the user can deliberately make the workspace taller.
    const max = Math.max(min, Math.min(1600, window.innerHeight - 60));
    resizer.classList.add("dragging");
    document.body.classList.add("sw-resizing");
    const move = (ev) => {
      const height = Math.max(min, Math.min(max, startH + ev.clientY - startY));
      root.style.height = `${Math.round(height)}px`;
    };
    const up = () => {
      resizer.classList.remove("dragging");
      document.body.classList.remove("sw-resizing");
      localStorage.setItem("ark.sessionWorkspaceHeight", String(Math.round(root.getBoundingClientRect().height)));
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
  });

  // --------------------------------------------------------------- selection
  function current() {
    return sessions.find((session) => session.id === selectedId) || null;
  }

  // ------------------------------------------------------ external agents
  const externalHead = h("header", { class: "sw-main-head sw-ext-head" });
  const external = createAgentConversation(ctx, {
    candidates: () => contextCandidates({ detail: S.detail, drawerOpen: S.drawerOpen, selectedId: S.selectedId, units: S.units,
      editorKey: S.editorKey, tab: S.tab, graphSelections: (ctx.graphs || []).map((g) => [...(g?.selectedNodes || [])]) }),
    visible: () => Boolean(selectedExternal) && root.isConnected && !destroyed && document.visibilityState !== "hidden",
    onList: () => { paintList(); if (selectedExternal) paintExternalHead(); },
  });
  const externalHost = h("div", { class: "ssb ext-mode sw-ext-host", dataset: { runsConversation: "" } }, externalHead, external.el);
  main.appendChild(externalHost);
  const externalTimer = setInterval(() => {
    if (destroyed) { clearInterval(externalTimer); return; }
    if (root.isConnected && document.visibilityState !== "hidden") external.tick();
  }, THREAD_POLL_MS);

  function paintExternalHead() {
    clear(externalHead);
    // Phone: the list button of a session's header, so the conversation is
    // not a dead end (the rail is a sheet there).
    if (isPhone()) {
      externalHead.appendChild(h("button", {
        class: "sw-mobile-btn sw-phone-btn", type: "button", title: t("session.rail.open"), "aria-label": t("session.rail.open"),
        "data-phone-list": "", onclick: () => openMobilePanel("rail"),
      }, icon("list", "sm")));
    }
    externalHead.appendChild(h("div", { class: "sw-title-line" },
      h("h2", { title: external.labelOf(selectedExternal) }, external.labelOf(selectedExternal)),
      h("div", { class: "sw-head-status ssb-status" }, ...external.status().filter(Boolean))));
  }

  /** Open the conversation with `target` here (the list row, or "Message agent"). */
  function selectExternal(target, { unit = "" } = {}) {
    if (!target) return;
    selectedExternal = target;
    S.selectedConversation = target;
    main.classList.add("sw-ext-on");
    viewSession(ctx, "");
    external.open(target, { unit });
    if (!syncSessionListSelection(listBody, { selectedId, selectedExternal })) paintList({ force: true });
    paintExternalHead();
    paintSide();
    closeMobilePanels();
    external.focus();
  }

  function leaveExternal() {
    selectedExternal = "";
    S.selectedConversation = "";
    main.classList.remove("sw-ext-on");
    external.close();
  }

  function select(id) {
    if (!id) return;
    if (selectedExternal) {
      leaveExternal();
      if (id === selectedId) {
        viewSession(ctx, id);
        if (!syncSessionListSelection(listBody, { selectedId, selectedExternal, unseenMap: sessionNotices(ctx).unseen, tr: t })) paintList({ force: true });
        paintMain();
        paintSide();
        if (threadMode === "thread") {
          const seq = ++transcriptSeq;
          scheduleNextFrame(() => { if (!destroyed && selectedId === id && transcriptSeq === seq) loadTranscript(true); });
        }
        return;
      }
    }
    if (id === selectedId) { closeMobilePanels(); return; }
    selectedId = id; S.selectedSessionId = id;
    transcript = null; transcriptFor = ""; transcriptError = ""; transcriptLoading = true; transcriptSeq += 1;
    detail = null; detailFor = ""; media = null; mediaFor = ""; mediaError = "";
    taskArtifacts = null; taskArtifactsFor = ""; revealedToken = "";
    contextOpen = false; contextPickerOpen = false; steerEditing = null; expandedSteerIds.clear(); composerSignature = ""; selectedConfigWorkerId = "";
    activitySig = ""; activityFor = ""; busyKey = "";
    artifactState = { path: "", for: "", data: null, loading: false, error: "", preview: null, previewLoading: false };
    rawState = { stream: "stdout", offsets: { stdout: 0, stderr: 0 }, entries: [], following: true, loading: false, error: "", for: id };
    openTools.clear(); mainData = null; pageLimit = PAGE_BLOCKS;
    jumpPill.reset();
    activityChips.update([], { session: null });
    viewSession(ctx, id);
    if (!syncSessionListSelection(listBody, { selectedId, selectedExternal, unseenMap: sessionNotices(ctx).unseen, tr: t })) paintList({ force: true });
    paintMain();
    paintSide();
    ctx.updateTopbar?.();
    closeMobilePanels();
    const seq = transcriptSeq;
    scheduleNextFrame(() => {
      if (destroyed || selectedId !== id || transcriptSeq !== seq) return;
      if (threadMode === "thread") loadTranscript(true); else loadRaw(true);
      loadDetail(); ensureTabData(); ensureActiveFile(); applyPendingFile();
    });
  }

  function applyPendingFile() {
    const session = current();
    if (!pendingFiles.length || !session) return;
    const targets = pendingFiles;
    pendingFiles = [];
    let state = tabState(session);
    for (const target of targets) state = openFileTab(state, target);
    setTabState(session, state);
    if (railTab !== "docs" && railTab !== "artifacts") {
      railTab = "docs";
      S.sessionRailTab = railTab;
    }
    composerSignature = "";
    paintSide();
    for (const target of targets) ensureFile(session, target);
  }

  // ----------------------------------------------------------------- session
  function applySessions(nextSessions, nextGroups) {
    if (destroyed) return;
    sessions = sortSessions(nextSessions || []);
    S.taskSessions = nextSessions || [];
    if (Array.isArray(nextGroups)) {
      groups = nextGroups;
      S.sessionGroups = nextGroups;
    }
    S.sessionsLoaded = true;
    paintGroups();
    const signature = sessionSignature(sessions);
    const changed = signature !== lastSessionSignature;
    const nextId = nextSelection(sessions, selectedId);
    if (nextId !== selectedId) {
      selectedId = nextId;
      S.selectedSessionId = selectedId || null;
      transcript = null;
      transcriptFor = "";
      transcriptError = "";
      transcriptLoading = true;
      detail = null;
      detailFor = "";
      media = null;
      mediaFor = "";
      taskArtifacts = null;
      taskArtifactsFor = "";
      revealedToken = "";
      contextOpen = false;
      contextPickerOpen = false;
      composerSignature = "";
      artifactState = { path: "", for: "", data: null, loading: false, error: "", preview: null, previewLoading: false };
      rawState = { stream: "stdout", offsets: { stdout: 0, stderr: 0 }, entries: [], following: true, loading: false, error: "", for: selectedId };
      lastSessionSignature = signature;
      paintAll();
      ctx.updateTopbar?.();
      if (selectedId) {
        if (threadMode === "thread") loadTranscript(true);
        else loadRaw(true);
        loadDetail();
        ensureTabData();
        ensureActiveFile();
        applyPendingFile();
      }
      return;
    }
    // A turn ended (or failed) somewhere: the bubbles and marks follow now,
    // not at the next poll, and the session on screen is marked seen.
    const turnEnds = sessions.map((session) => `${session.id}@${session.turn_end?.at || ""}`).join("|");
    if (turnEnds !== lastTurnEnds) {
      if (lastTurnEnds) sessionTurnEnded(ctx);
      lastTurnEnds = turnEnds;
    }
    if (signature !== lastSessionSignature) {
      lastSessionSignature = signature;
      paintList();
      paintMain();
      syncComposer();
      if (railTab === "overview") paintSide();
      if (mainData) refreshActivity(mainData.activity || mainData.items || [], current());
    }
    ctx.updateTopbar?.();
    if (selectedId) {
      refreshThroughput();
      const session = current();
      const needsTranscript = changed || isActiveSession(session) || !transcript || transcriptFor !== selectedId;
      if (threadMode === "thread" && needsTranscript) loadTranscript(false);
      else if (threadMode === "raw" && (changed || isActiveSession(session))) loadRaw(false);
    }
  }

  function sessionSignature(items) {
    return items.map((session) => [
      session.id, session.status, session.closed ? 1 : 0, session.user_ended ? 1 : 0, session.title || "", session.last_activity_at,
      session.exit_code, session.error, session.counts?.stdout || 0, session.counts?.stderr || 0,
      session.turn_end?.at || "", session.turn_end?.violation_kind || "", session.turn_end?.rule_warning || "", session.turn_end?.auto_correcting ? 1 : 0, session.turn_end?.compliance_escalated ? 1 : 0, session.compliance_auto_correct === false ? 0 : 1, JSON.stringify(session.busy || null),
    ].join(":")).join("|");
  }

  async function refreshSessions() {
    try {
      const data = await sessionStream.refreshSessions();
      applySessions(data.sessions || [], data.groups || []);
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  function openSideChat(parent) {
    if (!parent) return;
    const preset = presetById(parent.platform) || null;
    const modes = sessionPermissionModes(parent, preset);
    const inheritedMode = sessionAccessMode(parent, modes);
    const promptArea = h("textarea", {
      class: "textarea", rows: "4", style: { minHeight: "92px" },
      placeholder: t("session.side_chat.prompt_placeholder"),
    });
    const modeSelect = h("select", { class: "select", "aria-label": t("session.side_chat.mode_label") },
      modes.map((mode) => h("option", {
        value: mode, selected: mode === inheritedMode, title: permissionModeDescription(mode),
      }, permissionModeLabel(mode))));
    const body = h("div", { class: "launch-form" },
      h("div", { class: "field full" },
        h("label", null, t("session.side_chat.prompt_label")), promptArea),
      h("div", { class: "field" },
        h("label", null, t("session.provider")),
        h("div", { class: "session-hint" },
          `${parent.platform_label || parent.platform} · ${parent.model || t("session.side_chat.default_model")}`)),
      h("div", { class: "field" },
        h("label", null, t("session.permission_mode")), modeSelect,
        h("div", { class: "session-hint" },
          t("session.side_chat.mode_hint"))),
      h("div", { class: "full notice" }, icon("git", "sm"),
        h("div", null, t("session.side_chat.notice", { id: parent.id }))));
    openModal({
      title: t("session.side_chat.title", { title: sessionTitle(parent) }),
      body,
      wide: true,
      actions: [
        { label: t("action.cancel"), ghost: true },
        {
          label: t("session.side_chat.start"), primary: true,
          onClick: async () => {
            const prompt = promptArea.value.trim();
            if (!prompt) { promptArea.focus(); return false; }
            try {
              const data = await api.forkSession(parent.id, {
                prompt, access_mode: modeSelect.value,
              });
              await refreshSessions();
              select(data.session.id);
              ctx.toast(t("session.toast.side_chat_started"), "ok");
              return true;
            } catch (err) {
              ctx.toast(err.message, "err");
              return false;
            }
          },
        },
      ],
    });
  }

  async function stopSession() {
    const session = current();
    if (!session) return;
    try {
      await stopAgentSession(session.id);
      session.status = "stopping";
      paintList({ force: true });
      paintMain();
      ctx.toast(t("tasks.status.stopping"), "ok");
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function relaunchSession() {
    const session = current();
    if (!session) return;
    try {
      const data = await api.relaunchSession(session.id);
      await refreshSessions();
      select(data.session.id);
      ctx.toast(t("session.toast.relaunched"), "ok");
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function archiveSession() {
    const session = current();
    if (!session) return;
    try {
      if (!(await confirmDialog(t("tasks.archive_confirm"), {
        title: t("tasks.archive"), confirmLabel: t("tasks.archive"),
      }))) return;
      await api.archiveSession(session.id);
      ctx.toast(t("tasks.archived_toast"), "ok");
      await refreshSessions();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function deleteSession() {
    const session = current();
    if (!session) return;
    try {
      if (!(await confirmDialog(t("tasks.delete_confirm"), {
        title: t("tasks.delete"), confirmLabel: t("tasks.delete"), danger: true,
      }))) return;
      await api.deleteSession(session.id);
      ctx.toast(t("tasks.deleted_toast"), "ok");
      selectedId = "";
      S.selectedSessionId = null;
      await refreshSessions();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  // -------------------------------------------------------------------- list
  function paintGroups() {
    clear(groupBar);
    const activeGroups = (groups || []).filter((group) => group.active > 0);
    const conflicts = activeGroups.filter((group) => group.conflict);
    const busyWorktrees = activeGroups.filter((group) => group.kind === "worktree").length;
    if (!activeGroups.length) {
      groupBar.classList.add("hidden");
      return;
    }
    groupBar.classList.remove("hidden");
    groupBar.classList.toggle("has-conflict", conflicts.length > 0);
    groupBar.appendChild(h("div", { class: "sw-group-summary-head" },
      icon(conflicts.length ? "alert" : "layers", "sm"),
      h("b", null, t(activeGroups.length === 1 ? "session.groups.active_one" : "session.groups.active_n", { n: activeGroups.length })),
      h("span", null, busyWorktrees
        ? t(busyWorktrees === 1 ? "session.groups.worktrees_one" : "session.groups.worktrees_n", { n: busyWorktrees })
        : t("session.groups.private_only"))));
    for (const group of activeGroups.slice(0, 3)) {
      groupBar.appendChild(h("div", { class: `sw-group-summary-row ${group.conflict ? "conflict" : ""}`.trim() },
        h("span", { class: "sw-mini-tag" }, t(group.kind === "worktree" ? "session.tag.worktree" : "session.tag.project")),
        h("span", { class: "sw-group-summary-label", title: group.worktree?.path || group.project?.path || "" },
          group.label || group.id),
        h("span", { class: "sw-group-summary-count" }, `${group.active}`),
        group.conflict ? h("span", { class: "sw-group-summary-warn" }, t("session.groups.conflict")) : null));
    }
  }

  // Polls repaint the list and the header; not while a menu or a rename is
  // open on them (the repaint would close or drop it).
  let renaming = false, heldPaint = false, heldMain = false;
  function held(includeHover = false) {
    if (!renaming && !contextMenuOpen() && !(includeHover && hoveringList)) return false;
    if (!includeHover) heldMain = true;
    if (!heldPaint) {
      heldPaint = true;
      const retry = setInterval(() => {
        if (destroyed) { clearInterval(retry); heldPaint = false; heldMain = false; return; }
        if (renaming || contextMenuOpen()) return;
        if (hoveringList) { if (heldMain) { heldMain = false; paintMain(); } return; }
        clearInterval(retry); heldPaint = false;
        const repaintMain = heldMain; heldMain = false;
        paintList(); if (repaintMain) paintMain();
      }, 250);
    }
    return true;
  }

  function paintList({ force = false } = {}) {
    if (!force && held(true)) return;
    clear(listBody);
    const visible = filterSessions(sessions, { query, filter });
    const convs = external.conversations();
    const shownConvs = filterConversations(convs, { query, filter, label: external.labelOf });
    const total = sessions.length + convs.length;
    const shown = visible.length + shownConvs.length;
    listCount.textContent = shown === total ? String(total) : `${shown}/${total}`;
    if (!total) {
      listBody.appendChild(emptyState(t("tasks.sessions_empty"), t("tasks.sessions_empty_hint"),
        h("button", { class: "btn primary", onclick: () => onLaunch() }, icon("play", "sm"), t("tasks.launch"))));
      return;
    }
    if (!shown) {
      listBody.appendChild(emptyState(t("session.rail.no_match"), t("session.rail.no_match_hint")));
      return;
    }
    const folded = foldChildSessions(visible, sessions, { query, filter, selectedId });
    const groups = folded.roots.length ? groupSessions(folded.roots, groupBy) : [];
    const renderFamily = (root) => {
      const children = folded.childrenByRoot.get(root.id);
      if (!children || !children.length) return sessionRow(root);
      const open = !collapsedFamilies.has(root.id) && (expandedFamilies.has(root.id) || folded.autoExpanded.has(root.id));
      const activeKids = children.filter((item) => isActiveSession(item.session)).length;
      const toggleLabel = activeKids
        ? t("session.list.children_toggle_active", { n: children.length, active: activeKids })
        : t("session.list.children_toggle", { n: children.length });
      return h("div", { class: `sw-session-family ${open ? "open" : ""}`.trim(), dataset: { sessionFamily: root.id } },
        sessionRow(root),
        h("button", {
          class: `sw-family-toggle ${activeKids ? "has-active" : ""}`.trim(),
          type: "button",
          "aria-expanded": open ? "true" : "false",
          dataset: { familyToggle: root.id },
          onclick: (event) => {
            event.stopPropagation();
            if (open) { expandedFamilies.delete(root.id); collapsedFamilies.add(root.id); }
            else { collapsedFamilies.delete(root.id); expandedFamilies.add(root.id); }
            paintList({ force: true });
          },
        },
          icon("chevron", "sm"),
          activeKids ? h("span", { class: "sw-family-dot" }) : null,
          h("span", null, toggleLabel)),
        open ? h("div", { class: "sw-family-children" },
          children.map((item) => sessionRow({ ...item.session, depth: Math.max(1, Number(item.session.depth || 0)) }))) : null);
    };
    for (const group of groups) {
      const collapsed = collapsedGroups.has(group.id);
      listBody.appendChild(h("div", { class: "sw-group" },
        h("button", {
          class: `sw-group-head ${collapsed ? "collapsed" : ""}`.trim(), type: "button",
          "aria-expanded": collapsed ? "false" : "true",
          onclick: () => {
            if (collapsed) collapsedGroups.delete(group.id);
            else collapsedGroups.add(group.id);
            paintList({ force: true });
          },
        },
          icon("chevron", "sm"),
          h("span", { class: "sw-group-label" }, group.label),
          h("span", { class: "sw-group-count" }, group.sessions.length)),
        collapsed ? null : h("div", { class: "sw-group-items" },
          group.sessions.map((session) => renderFamily(session)))));
    }
    if (shownConvs.length) listBody.appendChild(externalGroup(shownConvs));
  }

  // "External agents": one row per conversation, like a session row.
  function externalGroup(list) {
    const collapsed = collapsedGroups.has("external");
    return h("div", { class: "sw-group sw-ext-group", dataset: { extGroup: "" } },
      h("button", {
        class: `sw-group-head ${collapsed ? "collapsed" : ""}`.trim(), type: "button", "aria-expanded": collapsed ? "false" : "true",
        onclick: () => { if (collapsed) collapsedGroups.delete("external"); else collapsedGroups.add("external"); paintList({ force: true }); },
      }, icon("chevron", "sm"), h("span", { class: "sw-group-label" }, t("conv.group_external")), h("span", { class: "sw-group-count" }, list.length)),
      collapsed ? null : h("div", { class: "sw-group-items" }, list.map((c) => externalRow(c))));
  }

  function externalRow(c) {
    const on = c.target === selectedExternal;
    const agents = (c.agents || []).map(agentName).filter(Boolean);
    const label = external.labelOf(c.target);
    return h("button", {
      class: `sw-session sw-ext-row ${on ? "on" : ""} ${c.unread ? "unseen" : ""}`.replace(/\s+/g, " ").trim(), type: "button",
      "aria-current": on ? "true" : undefined, title: label, dataset: { extRow: c.target },
      onclick: () => selectExternal(c.target),
    },
      h("div", { class: "sw-session-top" },
        h("span", { class: "ssb-ext-badge", title: t("conv.external_hint") }, icon("cpu", "sm"), t("conv.external")),
        h("span", { class: "sw-session-title" }, label),
        c.unread ? h("span", { class: "sw-unseen-dot done", title: t("conv.unread_n", { n: c.unread }), "aria-label": t("conv.unread_n", { n: c.unread }) }) : null,
        h("span", { class: "sw-session-time", title: c.last_at || c.last_seen || "" }, sessionTime(c.last_at || c.last_seen))),
      h("div", { class: "sw-session-meta" },
        presenceMark(conversationPresence(c)),
        h("span", null, agents.length ? agents.join(", ") : t("conv.no_agent_yet"))),
      c.last?.body ? h("div", { class: "sw-session-foot" },
        h("span", { class: "sw-cwd" }, `${c.last.from === "person" ? `${t("conv.you")}: ` : ""}${c.last.body}`)) : null);
  }

  async function saveTitle(session, title) {
    try {
      await renameAgentSession(session.id, title);
      const local = sessions.find((item) => item.id === session.id);
      if (local) local.title = title;
      paintList();
      paintMain();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  function startRename(host, session) {
    if (!host) return;
    renaming = true;
    const input = inlineRename(host, session.title || "", (title) => saveTitle(session, title), { label: t("session.menu.rename") });
    input.addEventListener("blur", () => { renaming = false; });
    input.addEventListener("keydown", (event) => { if (event.key === "Enter" || event.key === "Escape") renaming = false; });
  }

  function renameRow(session) {
    startRename(listBody.querySelector(`[data-session-row="${CSS.escape(session.id)}"] .sw-session-title`), session);
  }

  function renameHeader(session) {
    startRename(mainHeader.querySelector("h2"), session);
  }

  // Stored context of listed sessions (sizes, "View transcript").
  let storedSizes = {};
  let storedContexts = {};
  function setStoredContexts(section) {
    storedSizes = section?.sizes || {};
    storedContexts = Object.fromEntries((section?.listed || []).map((item) => [item.id, item]));
    paintList();
  }

  function sessionRow(session) {
    const row = sessionRowEl(session);
    longPressMenu(row);
    return row;
  }

  function sessionRowEl(session) {
    const active = isActiveSession(session);
    const depth = Math.max(0, Number(session.depth || 0));
    // Stopped since the person last opened it (session-notices.js).
    const unseen = sessionNotices(ctx).unseen.get(session.id) || "";
    return h("button", {
      class: `sw-session ${session.id === selectedId ? "on" : ""} ${session.status} ${session.parent_id ? "subagent" : ""} ${unseen ? "unseen" : ""}`
        .replace(/\s+/g, " ").trim(),
      type: "button",
      "aria-current": session.id === selectedId ? "true" : undefined,
      style: depth ? { paddingLeft: `${9 + depth * 11}px` } : undefined,
      title: session.title || session.id,
      dataset: { sessionRow: session.id },
      onclick: () => select(session.id),
      oncontextmenu: (event) => {
        event.preventDefault();
        event.stopPropagation();
        openContextMenu({ x: event.clientX, y: event.clientY, returnFocus: event.currentTarget, target: event.currentTarget, items: sessionRowMenuItems(ctx, session, { title: sessionTitle(session), onRename: () => renameRow(session), storedContext: storedContexts[session.id], onViewTranscript: () => openTranscript(storedContexts[session.id]), copyText }) });
      },
      onkeydown: (event) => {
        if (event.key === "F2") { event.preventDefault(); renameRow(session); }
      },
    },
      h("div", { class: "sw-session-top" },
        statusDot(shownStatus(session, activityOf(session))),
        h("span", { class: "sw-session-title" }, sessionTitle(session)),
        unseen ? h("span", {
          class: `sw-unseen-dot ${unseen}`, title: t(`session.notice.unseen_${unseen}`), "aria-label": t(`session.notice.unseen_${unseen}`),
        }) : null,
        h("span", { class: "sw-session-time", title: session.last_activity_at || "" }, sessionTime(session.last_activity_at))),
      h("div", { class: "sw-session-meta" },
        busyNote(session, { reasonOnly: true }),
        session.parent_id ? h("span", { class: "sw-mini-tag sub" }, t("session.tag.subagent")) : null,
        forkRelationLabel(session) ? h("span", { class: "sw-mini-tag side" }, forkRelationLabel(session)) : null,
        h("span", null, platformLabel(session)),
        session.closed ? h("span", { class: "sw-mini-tag closed" }, t("session.tag.closed")) : null,
        storedSizes[session.id] ? h("span", { class: "sw-sep" }, "·") : null,
        storedSizes[session.id] ? h("span", { class: "sw-mono", title: t("ctx.stored") }, formatBytes(storedSizes[session.id])) : null,
        session.model ? h("span", { class: "sw-sep" }, "·") : null,
        session.model ? h("span", { class: "sw-mono" }, session.model) : null,
        session.agent ? h("span", { class: "sw-sep" }, "·") : null,
        session.agent ? h("span", null, session.agent) : null),
      h("div", { class: "sw-session-foot" },
        session.remote_worker
          ? h("span", {
            class: "sw-mini-tag remote-worker",
            title: session.remote_worker.mirror_dir || session.remote_worker.id || "",
          }, t("session.tag.remote_worker", { name: session.remote_worker.name || session.remote_worker.id || "PC" }))
          : null,
        worktreeLabel(session)
          ? h("span", {
            class: `sw-mini-tag branch ${worktreeConflict(session) ? "conflict" : ""}`.trim(),
            title: session.worktree?.path || "",
          }, worktreeConflict(session) ? t("session.tag.shared") : worktreeLabel(session))
          : null,
        session.task_ref ? h("span", { class: "sw-mini-tag task" }, session.task_ref) : h("span", { class: "sw-cwd" }, sessionCwd(session)),
        renderComplianceBadges(session, { compact: true }),
        h("span", { class: "spacer" }),
        active ? h("span", { class: "sw-stream-hint" }, h("i"), t("session.tag.live")) : h("span", { class: "sw-ended" }, statusText(shownStatus(session, activityOf(session))))));
  }

  // ------------------------------------------------------------------- main
  function paintAll() {
    paintList();
    paintMain();
    paintSide();
  }

  function paintMain() {
    if (selectedExternal) { paintExternalHead(); return; }
    if (held()) {
      paintThread();
      syncComposer();
      return;
    }
    clear(mainHeader);
    const session = current();
    viewSession(ctx, session?.id || "");
    if (!session) {
      mainHeader.appendChild(h("div", { class: "sw-main-empty sw-empty-line" },
        h("span", null, t("session.empty_line")),
        h("button", { class: "btn sm primary", type: "button", "data-new-session": "", onclick: () => onLaunch() },
          icon("plus", "sm"), t("session.sidebar.new"))));
      threadWrap.classList.add("hidden");
      composerHost.classList.add("hidden");
      if (isPhone()) openMobilePanel("rail");
      return;
    }
    threadWrap.classList.remove("hidden");
    composerHost.classList.remove("hidden");
    const active = isActiveSession(session);
    const title = sessionTitle(session);
    const pendingCount = pendingApprovals(session).length;
    if (isPhone()) {
      // Phone: one compact row; everything else is in the menu.
      const more = h("button", {
        class: "icon-btn sw-more sw-phone-btn", type: "button", title: t("session.menu.more"), "aria-label": t("session.menu.more"),
        "aria-haspopup": "menu", "data-session-menu": "",
        onclick: (event) => {
          const rect = event.currentTarget.getBoundingClientRect();
          openSessionMenu(rect.left, rect.bottom + 4, event.currentTarget);
        },
      }, icon("more", "sm"));
      const titleEl = h("div", { class: "sw-phone-title", title },
        statusDot(shownStatus(session, activityOf(session))), h("h2", null, title), busyNote(session, { reasonOnly: true }));
      mainHeader.appendChild(h("div", { class: "sw-phone-head" },
        h("button", {
          class: "sw-mobile-btn sw-phone-btn", type: "button", title: t("session.rail.open"), "aria-label": t("session.rail.open"),
          "data-phone-list": "", onclick: () => openMobilePanel("rail"),
        }, icon("list", "sm")),
        titleEl,
        pendingCount ? h("button", {
          class: "sw-mobile-btn sw-phone-btn attention", type: "button", title: t("session.details.open"),
          onclick: () => openMobilePanel("side"),
        }, icon("shield", "sm"), String(pendingCount)) : null,
        more));
      longPressMenu(titleEl);
      titleEl.addEventListener("contextmenu", (event) => { event.preventDefault(); openSessionMenu(event.clientX, event.clientY, titleEl); });
    } else {
      // Two rows, no frame: name and the live state here, the thread tabs
      // below.  Provider, access, workspace, times, id and full usage are in
      // Session properties.
      const head = sessionHeaderModel(session, { activity: activityOf(session), pending: pendingCount, usage: transcript?.usage });
      const status = shownStatus(session, activityOf(session));
      const stateLabel = capFirst(t(headerStateKey(head.state)) === headerStateKey(head.state) ? statusText(head.state) : t(headerStateKey(head.state)));
      const modeButton = (mode, iconName, labelKey) => h("button", {
        class: `sw-mode-btn ${threadMode === mode ? "on" : ""}`.trim(), type: "button", role: "radio",
        "aria-checked": threadMode === mode ? "true" : "false", title: t(labelKey), "aria-label": t(labelKey),
        dataset: { threadMode: mode }, onclick: () => setThreadMode(mode),
      }, icon(iconName, "sm"));
      mainHeader.appendChild(h("div", { class: "sw-title-line" },
        statusDot(head.state === "approval" ? "idle" : status),
        h("h2", { title }, title),
        session.parent_id ? h("span", { class: "sw-mini-tag sub" }, t("session.tag.subagent")) : null,
        forkRelationLabel(session) ? h("span", { class: "sw-mini-tag side" }, forkRelationLabel(session)) : null,
        session.remote_worker && (session.remote_worker.id || session.remote_worker.name)
          ? h("span", {
            class: "sw-mini-tag remote-worker",
            title: session.remote_worker.mirror_dir || session.remote_worker.id || "",
          }, icon("link", "sm"), t("session.tag.remote_worker", { name: session.remote_worker.name || session.remote_worker.id || "PC" }))
          : null,
        session.remote_worker?.id
          ? h("button", {
            class: "icon-btn sw-worker-sync-btn", type: "button",
            title: t("session.remote_worker.sync_now"), "aria-label": t("session.remote_worker.sync_now"),
            onclick: async () => {
              try {
                const res = await api.syncWorker(session.remote_worker.id);
                ctx.toast(t("session.remote_worker.synced", { p: res?.pushed || 0, d: res?.deleted || 0 }), "ok");
              } catch (err) {
                ctx.toast(err.message, "err");
              }
            },
          }, icon("refresh", "sm"))
          : null,
        h("div", { class: "sw-head-status" },
          head.state === "approval"
            ? h("button", {
              class: "sw-status approval", type: "button", title: t("session.details.open"),
              onclick: () => { switchTab("overview"); requestAnimationFrame(() => sideBody.querySelector(".sw-approvals")?.scrollIntoView({ block: "nearest" })); },
            }, h("i"), stateLabel, h("b", null, String(head.pending)))
            : h("span", { class: `sw-status ${head.state}`.trim() }, h("i"), stateLabel),
          busyNote(session, { reasonOnly: true }),
          usageBadge(),
          throughputBadge()),
        simpleSessionUiOptions(simpleModeActive(ctx), session).showHeaderModeToggle
          ? h("div", { class: "sw-mode", role: "radiogroup", "aria-label": t("session.mode.label") },
            modeButton("thread", "message", "session.mode.thread"),
            modeButton("raw", "command", "session.mode.raw"))
          : null,
        h("div", { class: "sw-main-actions" },
          head.stop ? h("button", { class: "btn sm danger sw-head-stop", title: t(`${stopLabelKey(session)}_hint`), onclick: stopSession },
            icon("stop", "sm"), h("span", null, t(stopLabelKey(session)))) : null,
          h("button", {
            class: "icon-btn sw-more", type: "button", title: t("session.menu.more"), "aria-label": t("session.menu.more"),
            "aria-haspopup": "menu", "data-session-menu": "",
            onclick: (event) => {
              const rect = event.currentTarget.getBoundingClientRect();
              openSessionMenu(rect.left, rect.bottom + 4, event.currentTarget);
            },
          }, icon("more", "sm")))));
    }
    paintTabs();
    composerHost.classList.toggle("hidden", Boolean(activeTab()));
    paintThread();
    syncComposer();
  }

  // The session's actions: "⋯", right-click on the header or the main tab,
  // Shift+F10 / the context-menu key on the header.
  function handoffOpened(session, next, fork) {
    if (destroyed && ctx.runsHandoff) { ctx.runsHandoff(session, next, fork); return; }
    if (fork) {
      setTabs(openForkTab(agentTabs, tabRoot(agentTabs, session.id), { id: next.id, label: sessionTitle(next) }));
      select(next.id);
    } else {
      composerSignature = "";
      patchSessionPayload(next);
    }
    refreshSessions();
  }

  function forkAtMessage(item) {
    const session = current();
    return activeTab() ? null : messageForkButton(ctx, session, item, (next) => handoffOpened(session, next, true));
  }

  function sessionMenuItems(session) {
    const active = isActiveSession(session);
    const copyReplies = async () => {
      const items = (mainData || transcript)?.items || [];
      const text = items.filter((item) => item.type === "message" && item.role !== "user")
        .map((item) => item.text || "").filter(Boolean).join("\n\n");
      if (!text) { ctx.toast(t("session.toast.no_replies"), "err"); return; }
      const ok = await copyText(text);
      ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
    };
    const phone = isPhone() ? [
      { label: t("session.props.open"), icon: "info", onClick: () => openMobilePanel("side") },
    ] : [];
    return appendSessionPluginMenuItems([
      ...phone,
      // Also on row 1 as a segmented control; narrow headers hide that.
      { label: t(threadMode === "thread" ? "session.mode.raw" : "session.mode.thread"), icon: threadMode === "thread" ? "command" : "message",
        onClick: () => setThreadMode(threadMode === "thread" ? "raw" : "thread") },
      { label: t("session.menu.rename"), icon: "edit", onClick: () => renameHeader(session) },
      session.task_ref ? { label: t("tasks.open_task"), icon: "target", onClick: () => ctx.openUnit(session.task_ref) } : null,
      ...handoffMenuItems(ctx, session, (next, fork) => handoffOpened(session, next, fork)),
      simpleSessionUiOptions(simpleModeActive(ctx), session).showSideChatMenuItem ? { label: t("session.side_chat.button"), icon: "message", onClick: () => openSideChat(session) } : null,
      { label: t("session.copy_id"), icon: "copy", onClick: async () => {
        const ok = await copyText(session.id);
        ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
      } },
      { label: t("session.copy_replies"), icon: "copy", onClick: copyReplies },
      active ? { label: t("tasks.stop"), icon: "x", danger: true, onClick: stopSession }
        : { label: t("session.relaunch"), icon: "refresh", onClick: relaunchSession },
      ...closeDeleteItems(ctx, session, sessionTitle(session)),
    ].filter(Boolean), session);
  }

  function openSessionMenu(x, y, returnFocus = null, targetSession = null) {
    const session = targetSession || current();
    if (!session) return;
    openContextMenu({ x, y, items: sessionMenuItems(session), returnFocus, target: targetSession ? returnFocus : null });
  }

  mainHeader.tabIndex = -1;
  mainHeader.addEventListener("contextmenu", (event) => {
    if (event.target.closest("input, textarea, a, [data-unit-ref]")) return;
    event.preventDefault();
    openSessionMenu(event.clientX, event.clientY, mainHeader);
  });
  mainHeader.addEventListener("keydown", (event) => {
    if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) {
      event.preventDefault();
      const rect = mainHeader.getBoundingClientRect();
      openSessionMenu(rect.left + 24, rect.top + 32, mainHeader);
    }
  });

  function effectiveTotalTokens(usage) {
    if (!usage) return 0;
    const base = Number(usage.total_tokens) || 0;
    const sub = Number(usage.subagent_tokens) || 0;
    return base + sub;
  }

  function usageBadge() {
    const usage = transcript?.usage;
    if (!usage) return h("span", { class: "sw-usage pending", title: t("session.usage.pending_hint") }, icon("sparkles", "sm"), t("session.usage.pending"));
    const prefix = usage.estimated ? "≈" : "";
    const totalAll = effectiveTotalTokens(usage);
    const parts = [
      t(usage.source === "reported" ? "session.usage.source_reported" : "session.usage.source_estimated"),
      t("session.usage.input", { n: formatTokens(usage.input_tokens) }),
      t("session.usage.output", { n: formatTokens(usage.output_tokens) }),
      t("session.usage.total", { n: formatTokens(totalAll) }),
    ];
    if (usage.subagent_tokens) parts.push(t("session.usage.subagents", { n: formatTokens(usage.subagent_tokens) }));
    if (usage.reasoning_tokens) parts.push(t("session.usage.reasoning", { n: formatTokens(usage.reasoning_tokens) }));
    if (usage.cache_read_input_tokens) parts.push(t("session.usage.cached", { n: formatTokens(usage.cache_read_input_tokens) }));
    return h("span", {
      class: `sw-usage ${usage.estimated ? "estimated" : "reported"}`.trim(),
      title: parts.join(" · "),
      onclick: () => openUsageDetail(),
    }, icon("sparkles", "sm"), t("session.usage.badge", { prefix, n: formatTokens(totalAll) }));
  }

  // The token total for Session properties › Status (details in Token usage).
  function usageText() {
    const usage = transcript?.usage;
    if (!usage) return t("session.usage.pending");
    return t("session.usage.badge", { prefix: usage.estimated ? "≈" : "", n: formatTokens(effectiveTotalTokens(usage)) });
  }

  const currentThroughput = () => pickThroughput(current(), mainData || (transcriptFor === selectedId ? transcript : null));
  const throughputBadge = () => createThroughputBadge(currentThroughput(), { h, icon, t, onClick: openUsageDetail });
  function refreshThroughput(tp = currentThroughput()) {
    syncThroughputBadges([mainHeader, composerHost], tp, { t });
    syncLiveThroughputNode(liveTpsNode, liveState ? tp : null, { t });
    if (!selectedExternal && railTab === "overview" && current() && !syncThroughputDetail(sideBody, tp, { h, icon, t }) && tp) paintSide();
  }

  function refreshUsageBadge() {
    const nodes = [
      ...mainHeader.querySelectorAll(".sw-usage"),
      ...composerHost.querySelectorAll(".sw-usage"),
    ];
    for (const node of nodes) node.replaceWith(usageBadge());
  }

  function openUsageDetail() {
    if (!transcript?.usage && !currentThroughput()) return;
    railTab = "overview";
    S.sessionRailTab = railTab;
    ctx.sessionPage?.openProps?.();
    paintSide();
    ensureTabData();
    requestAnimationFrame(() => {
      const node = sideBody.querySelector(".sw-usage-detail");
      if (node) node.scrollIntoView({ block: "nearest" });
    });
  }

  function liveBadge(session) {
    const active = isActiveSession(session);
    if (!active) {
      const errored = session.status === "errored";
      return h("span", { class: `sw-live ${errored ? "error" : "done"}`.trim() },
        h("i"), capFirst(errored ? (session.error || statusText("errored")) : t("session.live.completed", { time: sessionTime(session.ended_at) })));
    }
    // The status row above has the busy reason; here what the agent does.
    const busy = busyReason(session, activityOf(session)).length > 0;
    const label = session.status === "stopping" ? t("session.live.stopping")
      : busy ? t("session.live.running")
        : t(sessionPhase(session) === "waiting" ? "session.live.waiting" : session.status === "idle" ? "session.live.idle"
          : session.status === "starting" ? "session.live.starting" : "session.live.running");
    return h("span", { class: "sw-live running", "data-live": "" }, h("i"), capFirst(label),
      h("span", { class: "sw-live-sep" }, "·"),
      t("session.live.last_line", { time: sessionTime(session.last_activity_at) }));
  }

  function setThreadMode(mode) {
    if (threadMode === mode) return;
    threadMode = mode;
    S.sessionThreadMode = mode;
    paintMain();
    if (mode === "raw") loadRaw(true);
    else loadTranscript(true);
  }

  // ---------------------------------------------------------------- transcript
  // The open tab: the main conversation ("") or a sub-agent (its call id).
  let agentTabs = loadAgentTabs();
  // The strip belongs to the group root: the session, or the session a fork
  // came from.  A fork tab shows that session itself (with its composer); a
  // sub-agent tab shows the sub-agent of the selected session.
  function stripOwner() {
    return selectedId ? tabRoot(agentTabs, selectedId) : "";
  }
  function activeTab() {
    // A sub-agent of the selected session (its call id), or "".
    const entry = selectedId ? agentTabs[selectedId] : null;
    const tab = entry?.tabs.find((item) => item.id === entry.active);
    return tab && tab.kind !== "session" ? tab.id : "";
  }
  function viewKey() {
    return selectedId ? transcriptKey(selectedId, activeTab()) : "";
  }

  // Transcripts come from the shared stream (one request per tick for the
  // page and the sidebar).  The main conversation is always followed (the
  // activity chips need it); the open sub-agent tab too.
  let mainData = null;
  const follows = new Map();   // key -> unsubscribe
  function follow() {
    const want = new Set([selectedId, viewKey()].filter(Boolean));
    for (const [key, off] of follows) if (!want.has(key)) { off(); follows.delete(key); }
    for (const key of want) {
      if (follows.has(key)) continue;
      const offT = sessionStream.subscribeTranscript(key, (data) => onTranscript(key, data));
      const offP = key === selectedId ? sessionStream.subscribeThroughput(key, (tp) => {
        if (!destroyed && key === selectedId) refreshThroughput(pickThroughput(current(), { throughput: tp }));
      }) : null;
      follows.set(key, () => { offT(); offP?.(); });
    }
  }

  function onTranscript(key, data) {
    if (destroyed || !data) return;
    if (key === selectedId) {
      mainData = data;
      refreshActivity(data.activity || data.items || [], current());
    }
    if (key === viewKey() && data !== transcript) {
      transcript = data;
      transcriptFor = selectedId;
      transcriptError = "";
      transcriptLoading = false;
      paintThread();
    }
    // After `transcript` is current: the header's token total reads it.
    if (key === selectedId) {
      refreshUsageBadge();
      refreshThroughput();
      if (railTab === "overview") paintSide();
    }
  }

  async function loadTranscript(initial = false) {
    const id = selectedId;
    if (!id || destroyed) return;
    const key = viewKey();
    if (initial) {
      const cached = sessionStream.cachedTranscript(key);
      transcript = cached; transcriptFor = cached ? id : ""; transcriptLoading = !cached; transcriptError = "";
      if (cached && key === selectedId) { mainData = cached; refreshActivity(cached.activity || cached.items || [], current()); }
      paintThread(true);
      if (cached && key === selectedId) { refreshUsageBadge(); refreshThroughput(); if (railTab === "overview") paintSide(); }
    }
    follow();
    try {
      const data = await sessionStream.transcript(key, { maxAge: initial ? 0 : TRANSCRIPT_SHARE_MS });
      if (destroyed || selectedId !== id || key !== viewKey() || !data) return;
      if (data !== transcript) onTranscript(key, data);
      if (initial) requestAnimationFrame(() => scrollThread(true));
    } catch (err) {
      if (destroyed || selectedId !== id || key !== viewKey()) return;
      transcriptLoading = false; transcriptError = err.message;
      if (initial || !transcript) paintThread(true);
    } finally {
      transcriptLoading = false;
    }
  }

  // ----------------------------------------------------------------- tabs
  function setTabs(next) {
    agentTabs = next;
    saveAgentTabs(next);
  }

  function openAgent(itemId, label = "") {
    if (!selectedId || !itemId) return;
    closeMobilePanels();
    if (threadMode !== "thread") setThreadMode("thread");
    setTabs(openAgentTabIn(agentTabs, selectedId, { id: itemId, label }));
    showConversationTab();
  }

  function showConversationTab() {
    openTools.clear();
    pageLimit = PAGE_BLOCKS;
    jumpPill.reset();
    paintTabs();
    composerHost.classList.toggle("hidden", Boolean(activeTab()));
    loadTranscript(true);
  }

  function paintTabs() {
    clear(tabStrip);
    const owner = stripOwner();
    const entry = owner ? agentTabs[owner] : null;
    tabStrip.hidden = !entry?.tabs?.length || threadMode !== "thread";
    if (tabStrip.hidden) return;
    const statusOf = (item) => {
      if (item.kind === "session") return shownStatusOf(sessions.find((s) => s.id === item.id));
      return activityChips.activity.entries.find((entry2) => entry2.itemId === item.id)?.status || "";
    };
    // Which tab is on: a fork tab when the fork is selected; else the root's own state.
    const onId = selectedId !== owner ? selectedId : activeTab();
    const tab = (item, label, status) => {
      const id = item?.id || "";
      const on = onId === id;
      return h("div", {
        class: `sw-tab ${on ? "on" : ""} ${item?.kind === "session" ? "fork" : ""}`.trim(), role: "tab", tabindex: "0",
        "aria-selected": on ? "true" : "false", dataset: { sessionTab: id || "main", tabKind: item?.kind || "main" },
        onclick: () => {
          if (item?.kind === "session") {
            setTabs(activateAgentTab(agentTabs, owner, id));
            select(id);
            return;
          }
          setTabs(activateAgentTab(agentTabs, owner, id));
          if (selectedId !== owner) { select(owner); return; }
          showConversationTab();
        },
        onkeydown: (event) => {
          if (event.key === "Enter" || event.key === " ") { event.preventDefault(); event.currentTarget.click(); }
          if (event.key === "ContextMenu" || (event.shiftKey && event.key === "F10")) {
            event.preventDefault();
            const rect = event.currentTarget.getBoundingClientRect();
            openSessionMenu(rect.left, rect.bottom + 4, event.currentTarget);
          }
        },
        oncontextmenu: item?.kind === "agent" ? null : (event) => {
          event.preventDefault();
          event.stopPropagation();
          openSessionMenu(event.clientX, event.clientY, event.currentTarget, item?.kind === "session" ? sessions.find((s) => s.id === id) || null : null);
        },
      },
        status ? h("i", { class: `sa-dot ${status}` }) : icon(item?.kind === "session" ? "git" : "message", "sm"),
        h("span", { class: "sw-tab-label", title: label }, label),
        id ? h("button", {
          class: "sw-tab-x", type: "button", title: t("action.close"), "aria-label": t("session.tabs.close", { label }),
          onclick: (event) => {
            event.stopPropagation();
            setTabs(closeAgentTab(agentTabs, owner, id));
            if (selectedId === id) { select(owner); return; }
            showConversationTab();
          },
        }, icon("x", "sm")) : null);
    };
    tabStrip.append(tab(null, t("session.tabs.main"), ""),
      ...entry.tabs.map((item) => tab(item, item.label || t(item.kind === "session" ? "session.tabs.fork" : "session.activity.kind_subagent"), statusOf(item))));
    for (const el of tabStrip.children) longPressMenu(el);
    tabStrip.querySelector(".sw-tab.on")?.scrollIntoView?.({ inline: "nearest", block: "nearest" });
  }

  function shownStatusOf(session) {
    if (!session) return "";
    const status = shownStatus(session);
    if (status === "idle" || status === "waiting" || (status === "done" && isActiveSession(session))) return ""; // waiting for the person
    return status === "running" ? "running" : status === "errored" ? "failed" : "completed";
  }

  // Fork in new tab: the provider forks the conversation itself (Claude
  // Code, Codex), otherwise the fork starts with a summary of it.
  async function forkInTab(session, extra = {}) {
    if (!session) return;
    try {
      const data = await api.forkSession(session.id, { mode: "fork", ...extra });
      const fork = data.session;
      if (!fork?.id) return;
      sessions = [fork, ...sessions.filter((item) => item.id !== fork.id)];
      const owner = stripOwner();
      setTabs(openForkTab(agentTabs, owner, { id: fork.id, label: sessionTitle(fork) }));
      ctx.toast(t(fork.fork_method === "native" ? "session.toast.forked" : "session.toast.forked_seeded"), "ok");
      await refreshSessions();
      select(fork.id);
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  // The thread is a keyed list: every display block (user turn, assistant
  // reply, grouped tool activity, error, …) keeps its DOM node across polls and
  // is only rebuilt when its own content changes.  A streaming reply is patched
  // in place, so new lines grow the column without re-rendering or jumping it.
  let activitySig = "";
  let activityFor = "";
  let busyKey = "";
  function refreshActivity(items, session) {
    const activity = activityChips.update(items, { session, sessions });
    activityFor = session?.id || "";
    const sig = `${activitySignature(activity)}#${activity.subagents.length}:${activity.background.length}:${activity.runningSubagents}:${activity.runningBackground}`;
    const busy = session ? `${session.id}:${shownStatus(session, activity)}:${JSON.stringify(busyReason(session, activity))}` : "";
    if (sig !== activitySig) {
      activitySig = sig;
      if (session) paintSide();
      paintTabs();
    }
    if (busy !== busyKey) {
      const repaint = busyKey !== "";
      busyKey = busy;
      if (repaint) { paintList(); paintMain(); if (session) paintSide(); }
      repaintSend();
    }
  }
  // The open session's sub-agent / background activity (fresher than the server's `busy`).
  function activityOf(session) {
    return session && session.id === activityFor ? activityChips.activity : null;
  }
  // "Running · 2 sub-agents" when the turn has ended but work goes on (reasonOnly: "2 sub-agents").
  function busyNote(session, { reasonOnly = false } = {}) {
    const reasons = busyReason(session, activityOf(session));
    if (!reasons.length) return null;
    const text = reasons.map((r) => t(r.key, { n: r.n })).join(" · ");
    return h("span", { class: "sw-busy-note", "data-busy-note": "" }, reasonOnly ? text : `${t("session.busy.running")} · ${text}`);
  }
  let repaintSend = () => {};

  // Show a transcript item (a sub-agent's call, a background task notice):
  // open its tool group and scroll it into view.
  function revealThreadItem(itemId) {
    closeMobilePanels();
    if (threadMode !== "thread") setThreadMode("thread");
    if (activeTab()) {
      setTabs(activateAgentTab(agentTabs, selectedId, ""));
      showConversationTab();
    }
    const all = threadBlocks(transcript?.items || []);
    const key = blockKeyFor(all, itemId);
    const index = all.findIndex((block) => block.key === key);
    if (index >= 0 && all.length - index > pageLimit) pageLimit = all.length - index + 10;
    if (!key) return;
    if (key.startsWith("tools-")) openTools.add(key);
    blockNodes.delete(key);
    jumpPill.setStickToBottom(false);
    paintThread();
    const node = blockNodes.get(key)?.node;
    if (!node) return;
    node.scrollIntoView({ block: "center", behavior: "smooth" });
    node.classList.add("sa-flash");
    setTimeout(() => node.classList.remove("sa-flash"), 1600);
  }

  // Long conversations draw their last PAGE_BLOCKS blocks; "Show earlier"
  // draws more, and asks the server for older items when the page has none.
  const PAGE_BLOCKS = 120;
  let pageLimit = PAGE_BLOCKS;
  let drawn = 0;
  let drawTimer = null;
  const earlierButton = h("button", { class: "ssb-earlier sw-earlier", type: "button", onclick: () => showEarlier() });
  function showEarlier() {
    const before = thread.scrollHeight;
    const blocks = threadBlocks(transcript?.items || []);
    if (blocks.length > pageLimit) pageLimit += PAGE_BLOCKS;
    else if (transcript?.offset > 0) {
      pageLimit += PAGE_BLOCKS;
      sessionStream.setTail(viewKey(), (transcript.items?.length || 0) + 400).catch(() => {});
    }
    jumpPill.setStickToBottom(false);
    paintThread();
    thread.scrollTop += thread.scrollHeight - before;
    jumpPill.sync();
  }

  function resetThreadDom() {
    blockNodes.clear();
    clear(column);
  }

  function showThreadState(node) {
    resetThreadDom();
    clear(thread);
    if (node) thread.appendChild(node);
    stopLiveTimer();
    jumpPill.setDisabled(true);
  }

  function paintThread(forceBottom = false) {
    const session = current();
    if (forceBottom) jumpPill.reset();
    if (!session) {
      refreshActivity([], null);
      showThreadState(null);
      return;
    }
    if (threadMode === "raw") {
      showThreadState(null);
      paintRawThread();
      return;
    }
    if (transcriptLoading && (!transcript || transcriptFor !== selectedId)) {
      showThreadState(h("div", { class: "sw-column" }, h("div", { class: "sw-skeleton" },
        h("div", { class: "sw-skeleton-row short right" }),
        h("div", { class: "sw-skeleton-row wide" }),
        h("div", { class: "sw-skeleton-row" }),
        h("div", { class: "sw-skeleton-note" }, t("tasks.thread.loading")))));
      return;
    }
    if (transcriptError && !transcript) {
      showThreadState(h("div", { class: "sw-column" }, h("div", { class: "sw-err-card", role: "alert" },
        h("span", { class: "sw-err-icon" }, icon("info", "sm")),
        h("div", { class: "sw-err-main" },
          h("b", null, t("tasks.thread.load_failed")),
          h("div", { class: "sw-err-text" }, transcriptError),
          h("button", { class: "btn sm", onclick: () => loadTranscript(true) }, icon("refresh", "sm"), t("action.retry"))))));
      return;
    }
    const items = transcript?.items || [];
    const live = activeTab() ? null : liveActivity(items, session);
    if (!items.length && !live) {
      showThreadState(h("div", { class: "sw-thread-empty" }, icon("message", "lg"),
        h("b", null, t("tasks.thread.empty")),
        h("div", null, t("tasks.thread.empty_hint"))));
      return;
    }
    if (thread.firstChild !== column || thread.childNodes.length !== 1) {
      clear(thread);
      thread.appendChild(column);
    }
    const followBottom = jumpPill.stickToBottom;
    const animate = blockNodes.size > 0;
    // Progressive drawing: a new view starts with the newest blocks.
    if (!blockNodes.size) drawn = 0;
    drawn = drawLimit(drawn, pageLimit);
    const allBlocks = threadBlocks(items);
    const windowed = windowBlocks(allBlocks, drawn);
    const more = Math.min(pageLimit, allBlocks.length) > drawn;
    const blocks = windowed.blocks;
    const earlier = Math.max(0, allBlocks.length - pageLimit) + Number(transcript?.offset || 0);
    earlierButton.textContent = earlier ? t("session.sidebar.earlier", { n: earlier }) : "";
    const desired = [];
    const seen = new Set();
    for (const block of blocks) {
      seen.add(block.key);
      const signature = `${blockSignature(block)}#${blockExtraSignature(block)}`;
      let entry = blockNodes.get(block.key);
      if (!entry || entry.signature !== signature) {
        const node = entry && block.kind === "assistant" && entry.kind === "assistant"
          ? patchAssistant(entry.node, block.item)
          : renderBlock(block);
        if (entry?.node && entry.node !== node && entry.node.parentNode === column) entry.node.replaceWith(node);
        if (!entry && animate) node.classList.add("sw-enter");
        entry = { signature, node, kind: block.kind };
        blockNodes.set(block.key, entry);
      }
      desired.push(entry.node);
    }
    for (const key of [...blockNodes.keys()]) {
      if (!seen.has(key)) blockNodes.delete(key);
    }
    paintLiveRow(session, live);
    if (earlier) desired.unshift(earlierButton);
    desired.push(liveRow);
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
    if (more && !drawTimer) {
      drawTimer = setTimeout(() => {
        drawTimer = null;
        if (destroyed) return;
        const height = thread.scrollHeight;
        const top = thread.scrollTop;
        const bottom = jumpPill.stickToBottom;
        paintThread();
        if (!bottom) thread.scrollTop = top + (thread.scrollHeight - height);
      }, 16);
    }
    const last = blocks[blocks.length - 1];
    jumpPill.observeTail(last ? `${last.key}:${blockSignature(last)}` : "", {
      follow: followBottom,
      disabled: threadMode === "raw",
    });
    if (followBottom) {
      // Images, KaTeX and code highlighting can settle a frame later.
      requestAnimationFrame(() => { if (!destroyed && jumpPill.stickToBottom) scrollThread(true); });
    }
  }

  function blockExtraSignature(block) {
    if (block.kind === "permission") {
      return `${approvalBusy.has(block.item.request_id) ? 1 : 0}:${isActiveSession(current()) ? 1 : 0}`;
    }
    if (block.kind === "tools") {
      const cur = current();
      return `${openTools.has(block.key) ? "open" : ""}:${isActiveSession(cur) ? 1 : 0}:${turnRunning(cur) ? 1 : 0}`;
    }
    return "";
  }

  function renderBlock(block) {
    if (block.kind === "separator") return renderSeparator(block.at);
    if (block.kind === "user") return renderUser(block.item);
    if (block.kind === "assistant") return patchAssistant(null, block.item);
    if (block.kind === "tools") return renderToolGroup(block);
    if (block.kind === "error") return renderError(block.item);
    if (block.kind === "permission") return h("div", { class: "sw-block-wide" }, renderPermission(block.item));
    if (block.kind === "reasoning") return renderReasoning(block.item);
    return h("div", { class: `sw-note ${block.item.level || "info"}`.trim() },
      icon(block.item.level === "error" ? "alert" : "info", "sm"), h("span", null, block.item.text));
  }

  function activeLabel(session) {
    return session && STREAM_ACTIVE.includes(session.status);
  }

  function turnTime(at) {
    const date = new Date(at);
    if (!at || !Number.isFinite(date.getTime())) return "";
    const now = new Date();
    const time = date.toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit", hour12: false });
    const yesterday = new Date(now);
    yesterday.setDate(now.getDate() - 1);
    if (date.toDateString() === now.toDateString()) return `${t("tasks.thread.today")} ${time}`;
    if (date.toDateString() === yesterday.toDateString()) return `${t("tasks.thread.yesterday")} ${time}`;
    const sameYear = date.getFullYear() === now.getFullYear();
    return `${date.toLocaleDateString(locale(), sameYear
      ? { month: "short", day: "numeric" } : { year: "numeric", month: "short", day: "numeric" })} ${time}`;
  }

  function renderSeparator(at) {
    return h("div", { class: "sw-turn-sep", role: "separator" },
      h("span", { title: fmtDateTime(at) }, turnTime(at)));
  }

  function actionButton(iconName, label, onClick) {
    return h("button", {
      class: "sw-act-btn", type: "button", title: label, "aria-label": label,
      onclick: (event) => { event.stopPropagation(); onClick(event); },
    }, icon(iconName, "sm"));
  }

  async function copyWithToast(text) {
    const ok = await copyText(text || "");
    ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
  }

  function renderUser(item) {
    const source = item.source === "prompt" ? t("tasks.thread.initial_prompt")
      : item.source === "stdin" ? t("tasks.thread.steer") : "";
    return h("article", { class: "sw-turn-user", dataset: { itemId: item.id } },
      turnImages(item.images, (path) => api.sessionArtifactUrl(selectedId, path, true), (src, path) => openImageLightbox(src, path.split("/").pop(), selectedId, path)),
      h("div", { class: "sw-bubble" }, item.text),
      h("div", { class: "sw-msg-actions" },
        source ? h("span", { class: "sw-msg-source" }, source) : null,
        item.at ? h("time", { class: "sw-msg-time", title: fmtDateTime(item.at) }, turnTime(item.at)) : null,
        actionButton("copy", t("tasks.thread.copy"), () => copyWithToast(item.text)),
        forkAtMessage(item),
        actionButton("edit", t("tasks.thread.edit_in_composer"), () => editInComposer(item.text))));
  }

  function editInComposer(text) {
    const session = current();
    if (!session) return;
    draftBySession[session.id] = String(text || ""); setDraft(`board:session::${session.id}`, draftBySession[session.id]);
    composerSignature = "";
    syncComposer();
    requestAnimationFrame(() => {
      if (!composerInput) return;
      composerInput.focus();
      composerInput.setSelectionRange(composerInput.value.length, composerInput.value.length);
    });
  }

  function patchAssistant(node, item) {
    const prose = h("div", { class: "sw-prose" }, markdownWithArtifacts(item.text));
    if (!node) {
      node = h("article", { class: "sw-turn-assistant", dataset: { itemId: item.id } },
        prose,
        h("div", { class: "sw-msg-actions" },
          actionButton("copy", t("tasks.thread.copy"), () => copyWithToast(node.__text)),
          forkAtMessage(item),
          h("time", { class: "sw-msg-time" })));
    } else {
      node.querySelector(":scope > .sw-prose")?.replaceWith(prose);
      if (node.__forkAt !== item.fork_at) {
        node.querySelector(".sw-fork-here")?.remove();
        const fork = forkAtMessage(item);
        if (fork) node.querySelector(".sw-msg-time").before(fork);
      }
    }
    node.__forkAt = item.fork_at;
    node.__text = item.text || "";
    node.classList.toggle("streaming", Boolean(item.streaming));
    const time = node.querySelector(".sw-msg-time");
    if (time) {
      time.textContent = item.at ? turnTime(item.at) : "";
      time.title = item.at ? fmtDateTime(item.at) : "";
    }
    return node;
  }

  function renderError(item) {
    const meta = item.source === "meta";
    return h("div", { class: "sw-err-card", role: "alert" },
      h("span", { class: "sw-err-icon" }, icon("info", "sm")),
      h("div", { class: "sw-err-main" },
        h("b", null, meta ? t("tasks.thread.session_error") : t("tasks.thread.error")),
        h("div", { class: "sw-err-text" }, item.text),
        item.at ? h("span", { class: "sw-msg-time", title: fmtDateTime(item.at) }, turnTime(item.at)) : null),
      actionButton("copy", t("tasks.thread.copy"), () => copyWithToast(item.text)),
      forkAtMessage(item));
  }

  function reasoningSummary(text) {
    const lines = String(text || "").split(/\n+/).map((line) => line.trim()).filter(Boolean);
    const last = lines[lines.length - 1] || "";
    const clean = last.replace(/^[-*#>\s]+/, "").replace(/[*_`]/g, "");
    return clean.length > 110 ? clean.slice(0, 110) + "…" : clean;
  }

  function renderReasoning(item) {
    const summary = reasoningSummary(item.text);
    return h("details", {
      class: `sw-act sw-thought ${item.streaming ? "running" : ""}`.trim(),
      open: reasoningOpen ? true : undefined,
      ontoggle: (event) => { reasoningOpen = event.target.open; },
    },
      h("summary", { class: "sw-act-head" },
        h("span", { class: "sw-act-icon" }, icon("sparkles", "sm")),
        h("span", { class: "sw-act-label" }, item.streaming ? t("tasks.thread.thinking") : t("tasks.thread.thought")),
        summary ? h("span", { class: "sw-act-preview" }, summary) : null,
        h("span", { class: "sw-act-chev" }, icon("chevronRight", "sm"))),
      h("div", { class: "sw-act-body sw-thought-body" }, richText(item.text || "")));
  }

  function renderToolGroup(block) {
    const cur = current(), opts = { sessionEnded: !isActiveSession(cur), turnActive: turnRunning(cur) };
    return renderToolGroupRow(block, {
      openSet: openTools, summary: toolGroupSummary(block.items, opts), renderThought: richText, ...opts,
      onToggle: () => {
        const entry = blockNodes.get(block.key);
        if (entry) entry.signature = `${blockSignature(block)}#${blockExtraSignature(block)}`;
      },
      onFull: (itemId) => fullToolItem(selectedId, itemId, activeTab()),
      onImage: (itemId, n) => toolImage(selectedId, itemId, n, activeTab()),
      onOpenAgent: activeTab() ? null : (item) => openAgent(item.id, item.input?.description || item.input?.subagent_type || ""),
    });
  }

  function liveLabel(live) {
    // A running tool row already shimmers its own label; keep the footer generic.
    const phase = live.phase === "running" || live.phase === "editing" ? "working" : live.phase;
    return t(`tasks.thread.phase_${phase}`);
  }

  function paintLiveRow(session, live) {
    liveState = live;
    if (!live) {
      liveRow.classList.add("hidden");
      syncLiveThroughputNode(liveTpsNode, null, { t });
      stopLiveTimer();
      return;
    }
    liveRow.classList.remove("hidden");
    liveRow.dataset.phase = live.phase;
    liveLabelNode.textContent = liveLabel(live);
    tickLive();
    if (!liveTimer) liveTimer = setInterval(tickLive, 1000);
  }

  function tickLive() {
    if (destroyed || !liveState) {
      stopLiveTimer();
      return;
    }
    liveTimeNode.textContent = liveState.since ? fmtDuration(liveState.since) : "";
    syncLiveThroughputNode(liveTpsNode, currentThroughput(), { t });
  }

  function stopLiveTimer() {
    if (liveTimer) clearInterval(liveTimer);
    liveTimer = null;
    liveState = null;
  }

  function markdownWithArtifacts(text) {
    const value = String(text || "").replace(/!\[([^\]]*)\]\(([^)\s]+)\)/g, (match, alt, src) => {
      if (/^(https?:|data:|\/)/i.test(src)) return match;
      return `![${alt}](${api.sessionArtifactUrl(selectedId, src, true)})`;
    });
    return richText(value);
  }

  function permissionValue(label, value, mono = false) {
    return h("div", { class: "sw-perm-kv" },
      h("span", { class: "k" }, label),
      mono ? h("pre", { class: "sw-perm-code" }, value) : h("code", null, value));
  }

  function renderPermission(item) {
    const session = current();
    const active = Boolean(session && isActiveSession(session));
    const status = item.status === "pending" && !active ? "expired" : (item.status || "pending");
    const busy = approvalBusy.has(item.request_id);
    const canDecide = canDecideApproval(item, active);
    const iconName = status === "allowed" ? "check"
      : ["denied", "failed", "expired"].includes(status) ? "alert" : "shield";
    const head = h("div", { class: "sw-perm-head" },
      h("span", { class: `sw-perm-icon ${status}`.trim() }, icon(iconName, "sm")),
      h("div", { class: "sw-perm-title" },
        h("b", null, t(status === "pending" ? "session.approval.required" : "session.approval.request")),
        h("span", { class: `sw-perm-status ${status}`.trim() }, approvalStatusLabel({ ...item, status }))),
      h("span", { class: "spacer" }),
      item.at ? h("span", { class: "sw-item-time", title: fmtDateTime(item.at) }, sessionTime(item.at)) : null);
    const tags = h("div", { class: "sw-perm-tags" },
      h("span", { class: "sw-mini-tag kind" }, item.kind || t("session.approval.kind_tool")),
      item.tool ? h("span", { class: "sw-mini-tag tool" }, item.tool) : null,
      item.protocol ? h("span", {
        class: "sw-mini-tag proto", title: t("session.approval.protocol_hint"),
      }, item.protocol) : null,
      item.auto ? h("span", { class: "sw-mini-tag auto" }, t("session.approval.auto_tag")) : null);
    const body = h("div", { class: "sw-perm-body" });
    if (item.description) body.appendChild(h("div", { class: "sw-perm-desc" }, item.description));
    if (item.command) body.appendChild(permissionValue(t("session.approval.kind_command"), item.command, true));
    if (item.path) body.appendChild(permissionValue(t("session.approval.field_path"), item.path));
    if (!item.command && !item.path && item.input !== null && item.input !== undefined) {
      body.appendChild(permissionValue(t("session.approval.field_request"), textValue(item.input), true));
    } else if (item.input !== null && item.input !== undefined) {
      body.appendChild(h("details", { class: "sw-perm-input" },
        h("summary", null, t("session.approval.payload")),
        h("pre", { class: "sw-tool-pre" }, textValue(item.input))));
    }
    const actions = h("div", { class: "sw-perm-actions" });
    if (canDecide && !busy) {
      actions.append(
        h("button", {
          class: "btn sm ghost danger", type: "button",
          onclick: () => decideApproval(session, item, "deny"),
        }, icon("x", "sm"), t("session.approval.deny")),
        h("button", {
          class: "btn sm ghost", type: "button",
          title: t("session.approval.always_hint"),
          onclick: () => decideApproval(session, item, "always"),
        }, icon("check", "sm"), t("session.approval.always")),
        h("button", {
          class: "btn sm primary", type: "button",
          onclick: () => decideApproval(session, item, "allow"),
        }, icon("check", "sm"), t("session.approval.allow_once")));
    } else if (busy) {
      actions.appendChild(h("span", { class: "sw-perm-busy" },
        h("span", { class: "spinner" }), t("session.approval.sending")));
    }
    const footerText = status === "pending"
      ? t("session.approval.foot_pending")
      : status === "expired"
        ? (item.message || t("session.approval.foot_expired"))
        : [
          approvalStatusLabel({ ...item, status }),
          item.decided_by ? t("session.approval.by", { who: item.decided_by }) : "",
          item.decided_at ? sessionTime(item.decided_at) : "",
          item.message && item.message !== "approved by user" && item.message !== "denied by user"
            ? item.message : "",
        ].filter(Boolean).join(" · ");
    return h("article", { class: `sw-permission ${status}`.trim(), dataset: { requestId: item.request_id || "" } },
      head, tags,
      body.childNodes.length ? body : null,
      actions.childNodes.length ? actions : null,
      h("div", { class: "sw-perm-foot" }, footerText));
  }

  function scrollThread(force, smooth = false) {
    if (force) jumpPill.jumpToBottom(smooth);
    else updateJump();
  }

  function updateJump() {
    jumpPill.setDisabled(threadMode === "raw");
  }

  // ----------------------------------------------------------------- raw logs
  function paintRawThread() {
    const session = current();
    if (!session) return;
    if (rawState.for !== selectedId) {
      rawState = { stream: rawState.stream, offsets: { stdout: 0, stderr: 0 }, entries: [], following: true, loading: false, error: "", for: selectedId };
    }
    const streamButtons = {};
    const controls = h("div", { class: "sw-raw-controls" },
      h("div", { class: "sw-segmented" }, ["stdout", "stderr"].map((stream) => { // i18n-ignore: stream names
        const button = h("button", {
          class: `sw-seg-btn ${rawState.stream === stream ? "on" : ""}`.trim(), type: "button",
          onclick: () => {
            rawState.stream = stream;
            rawState.offsets[stream] = 0;
            rawState.entries = [];
            paintThread();
            loadRaw(true);
          },
        }, stream);
        streamButtons[stream] = button;
        return button;
      })),
      h("label", { class: "sw-check" },
        h("input", {
          type: "checkbox", checked: rawState.following,
          onchange: (event) => { rawState.following = event.target.checked; },
        }), t("tasks.follow")),
      h("span", { class: "spacer" }),
      h("span", { class: "sw-raw-hint" }, t("session.raw.hint")),
      h("button", { class: "btn sm ghost", onclick: copyLog }, icon("copy", "sm"), t("action.copy")),
      h("button", { class: "btn sm ghost", onclick: downloadLog }, icon("download", "sm"), t("action.download")));
    const box = h("div", { class: "sw-raw-box" });
    if (rawState.loading && !rawState.entries.length) {
      box.appendChild(h("div", { class: "sw-raw-empty" }, t("session.raw.loading")));
    } else if (rawState.error) {
      box.appendChild(h("div", { class: "sw-raw-empty error" }, rawState.error));
    } else if (!rawState.entries.length) {
      box.appendChild(h("div", { class: "sw-raw-empty" }, t("tasks.log_empty")));
    } else {
      for (const entry of rawState.entries) {
        box.appendChild(h("div", {
          class: `sw-raw-line ${rawState.stream === "stderr" ? "err" : ""} ${entry.kind === "input" ? "input" : ""}`.trim(),
          title: entry.t || "",
        }, entry.line));
      }
    }
    thread.appendChild(h("div", { class: "sw-raw" }, controls, box));
    requestAnimationFrame(() => {
      if (rawState.following) box.scrollTop = box.scrollHeight;
    });
  }

  async function loadRaw(initial = false) {
    if (threadMode !== "raw" || !selectedId || rawState.loading) return;
    const id = selectedId;
    if (rawState.for !== id) {
      rawState = { stream: rawState.stream, offsets: { stdout: 0, stderr: 0 }, entries: [], following: true, loading: false, error: "", for: id };
    }
    rawState.loading = true;
    if (initial) {
      rawState.offsets[rawState.stream] = 0;
      rawState.entries = [];
      paintThread(true);
    }
    try {
      const data = await api.sessionLogs(id, rawState.stream, rawState.offsets[rawState.stream], 300);
      if (destroyed || selectedId !== id || threadMode !== "raw") return;
      if (data.total < rawState.offsets[rawState.stream]) {
        rawState.offsets[rawState.stream] = 0;
        rawState.entries = [];
      }
      rawState.entries.push(...(data.entries || []));
      if (rawState.entries.length > 1600) rawState.entries = rawState.entries.slice(-1600);
      rawState.offsets[rawState.stream] = Number.isFinite(data.offset)
        ? data.offset : rawState.offsets[rawState.stream] + (data.entries || []).length;
      rawState.error = "";
    } catch (err) {
      if (selectedId === id) rawState.error = err.message;
    } finally {
      rawState.loading = false;
      if (!destroyed && selectedId === id && threadMode === "raw") paintThread();
    }
  }

  async function collectLog() {
    if (!selectedId) return "";
    const stream = rawState.stream;
    let offset = 0;
    const lines = [];
    for (let i = 0; i < 40; i += 1) {
      const data = await api.sessionLogs(selectedId, stream, offset, 500);
      lines.push(...(data.entries || []).map((entry) => entry.line));
      if (!data.entries?.length || data.offset >= data.total) break;
      offset = data.offset;
    }
    return lines.join("\n");
  }

  async function copyLog() {
    try {
      const ok = await copyText(await collectLog());
      ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function downloadLog() {
    try {
      const text = await collectLog();
      download(`${selectedId}-${rawState.stream}.log`, text || "", "text/plain;charset=utf-8");
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  thread.addEventListener("click", async (event) => {
    // file: links are handled globally (app.js), before this listener runs.
    const image = event.target.closest?.("img.rich-img");
    if (image) openThreadImage(image);
  });
  // Right-click on an image in the thread or the side panel: copy / open.
  delegateImageContextMenu(thread, "img.rich-img");
  delegateImageContextMenu(sideBody, "img.rich-img, img.sw-file-image");
  sideBody.addEventListener("click", (event) => {
    const image = event.target.closest?.("img.rich-img, img.sw-file-image");
    if (!image) return;
    const path = image.classList.contains("sw-file-image")
      ? tabState(current() || {}).active : "";
    openImageLightbox(image.currentSrc || image.src, image.alt || "image", selectedId, path);
  });

  // ---------------------------------------------------------------- composer
  let presetsLoading = false;
  // Sessions whose model picker is in free-text "Custom…" mode.
  const customModelSessions = new Set();
  let modelClock = 0;

  function presetById(id) {
    return presets.find((preset) => preset.id === id) || null;
  }

  function choicesFor(session) {
    return getSessionChoices(session);
  }

  function resetChoices(session) {
    selectedConfigWorkerId = "";
    customModelSessions.delete(session.id);
    resetSessionChoices(session.id);
    composerSignature = "";
    syncComposer();
  }

  function contextItemsFor(session) {
    return contextBySession.get(session.id) || [];
  }

  function contextPayload(session) {
    return contextItemsFor(session).map((item) => ({ ...item.attachment }));
  }

  // The shown project's providers, shared with the Sessions sidebar
  // (session-presets.js): the launch dialog's list, reloaded when the
  // project changes and replaced when a cached reply is revalidated.
  function adoptPresets() {
    const cached = cachedSessionPresets(S);
    presets = cached || [];
    presetsLoaded = Boolean(cached);
    if (cached) presetsError = "";
    modelClock += 1;
    composerSignature = "";
    if (!destroyed) syncComposer();
  }

  async function loadPresets(force = false) {
    if ((presetsLoaded && !force) || presetsLoading) return;
    if (!force && cachedSessionPresets(S)) { adoptPresets(); return; }
    presetsLoading = true;
    if (force) {
      composerSignature = "";
      if (!destroyed) syncComposer();
    }
    try {
      const data = await loadSessionPresets(S, { refresh: force });
      if (data) {
        presets = data.presets || [];
        presetsError = "";
      }
    } catch (err) {
      presets = [];
      presetsError = err.message;
    } finally {
      presetsLoading = false;
      presetsLoaded = true;
      modelClock += 1;
      composerSignature = "";
      if (!destroyed) syncComposer();
    }
  }

  const stopPresetWatch = onSessionPresetsChanged(S, () => {
    if (presetsLoading) return;
    adoptPresets();
  });

  const stopChoicesWatch = subscribeSessionChoices((sid) => {
    if (destroyed) return;
    if (!sid || sid === selectedId) {
      const ch = selectedId ? peekSessionChoices(selectedId) : null;
      selectedConfigWorkerId = ch?.worker_explicit ? (ch.worker_id || "") : "";
      composerSignature = "";
      syncComposer();
    }
  });
  const stopDraftWatch = subscribeDraft((info) => {
    if (destroyed || !selectedId || info.key !== `board:session::${selectedId}` || (composerInput && info.source === composerInput)) return;
    const curProj = S.project?.id || "";
    if (info.project && curProj && info.project !== curProj) return;
    draftBySession[selectedId] = info.text;
    if (composerInput) { if (composerInput.value !== info.text) composerInput.value = info.text; composerInput.style.height = "auto"; composerInput.style.height = `${Math.min(composerInput.scrollHeight, isPhone() ? Math.round(window.innerHeight * 0.4) : 220)}px`; repaintSend(); }
  });

  function modelSourceLabel(source) {
    return t(`tasks.models.group.${source}`);
  }

  function modelOptionLabel(item) {
    return modelOptionLabelEn(item, withT);
  }

  function modelStatusText(capabilities) {
    const info = modelSourceSummary(capabilities);
    const when = info.checkedAt ? relativeTime(info.checkedAt) : "";
    if ((info.source === "detected" || info.source === "available") && info.kind) {
      return t(`tasks.models.status.${info.kind}`, { via: info.via, when: when || "—" });
    }
    if (info.source === "configured") return t("tasks.models.status.configured", { when: when || "—" });
    if (info.source === "builtin") {
      const reasonKey = `tasks.models.reason.${info.reason || "not_run"}`;
      return t("tasks.models.status.builtin", { reason: t(reasonKey) });
    }
    return t("tasks.models.status.none");
  }

  function renderModelPicker(session, preset, capabilities, choices, active) {
    const accountOpt = chosenAccountOption(preset, choices.model_account);
    const options = accountModelOptions(modelOptions(preset, capabilities), accountOpt, t);
    const fallback = defaultModelOption(options);
    const picker = modelPickerGroups(options, choices.model);
    const custom = picker.currentIsCustom || customModelSessions.has(session.id);
    const locked = !presetsLoaded;
    const info = modelSourceSummary(capabilities);
    const select = h("select", {
      class: "sw-select sw-model-select", "aria-label": t("tasks.models.label"),
      title: [t("tasks.models.title"), active ? t("session.composer.next_turn_short") : "", modelStatusText(capabilities)].filter(Boolean).join(" · "),
      disabled: locked,
      onchange: (event) => {
        const value = event.target.value;
        if (value === CUSTOM_MODEL_VALUE) {
          customModelSessions.add(session.id);
        } else {
          customModelSessions.delete(session.id);
          choices.model = value;
        }
        choices.dirty = true;
        const nextEfforts = modelEfforts(preset, capabilities, choices.model);
        if (choices.effort && !nextEfforts.includes(choices.effort)) choices.effort = "";
        notifySessionChoicesChanged(session.id);
        if (value === CUSTOM_MODEL_VALUE) composerHost.querySelector(".sw-model-input")?.focus();
      },
    },
      h("option", { value: "", selected: !custom && !choices.model },
        fallback ? t("tasks.models.provider_default_named", { model: fallback.id })
          : t("tasks.models.provider_default")),
      ...picker.groups.map((group) => h("optgroup", { label: modelSourceLabel(group.source) },
        ...group.items.map((item) => h("option", {
          value: item.id, selected: !custom && item.id === choices.model,
          title: item.efforts?.length ? t("session.effort_option", { effort: item.efforts.join(" / ") }) : "",
        }, modelOptionLabel(item))))),
      h("option", { value: CUSTOM_MODEL_VALUE, selected: custom }, t("tasks.models.custom")));
    const input = custom ? h("input", {
      class: "sw-select sw-model-input", value: choices.model,
      placeholder: t("tasks.models.custom_placeholder"),
      "aria-label": t("tasks.models.custom_label"), autocomplete: "off", spellcheck: "false",
      disabled: locked,
      oninput: (event) => { choices.model = event.target.value.trim(); choices.dirty = true; },
      onchange: () => { notifySessionChoicesChanged(session.id); },
    }) : null;
    const status = info.error ? h("div", { class: "sw-config-note error" }, icon("alert", "sm"), h("span", null, info.error)) : null;
    return { control: h("div", { class: "sw-model-picker" }, select, input), status, fallback };
  }

  function providerOptionLabel(preset) {
    const key = `tasks.platform.${preset.id}`;
    const translated = t(key);
    const label = translated === key ? preset.label : translated;
    if (!preset.available) return t("session.provider_option", { label, status: t("tasks.launch_unavailable") });
    if (preset.provider_status === "unauthenticated") {
      return t("session.provider_option", { label, status: t("session.provider.unauthenticated") });
    }
    if (preset.provider_status === "unknown") {
      return t("session.provider_option", { label, status: t("session.provider.auth_unknown") });
    }
    return label;
  }

  async function attachContext(session, attachment) {
    try {
      const item = await attachSessionContext(session.id, attachment);
      composerSignature = "";
      syncComposer();
      if (railTab === "overview") paintSide();
      ctx.toast(t("session.toast.attached", { kind: item.kind, label: item.label }), "ok");
    } catch (err) {
      ctx.toast(err.message, "err");
    }
  }

  function removeContext(session, item) {
    const list = contextItemsFor(session).filter((entry) => entry.id !== item.id);
    if (list.length) contextBySession.set(session.id, list);
    else contextBySession.delete(session.id);
    composerSignature = "";
    syncComposer();
    if (railTab === "overview") paintSide();
  }

  function clearContext(session) {
    contextBySession.delete(session.id);
  }

  async function removeSteer(session, item) {
    try {
      const data = await sessionApiFor(sessionProjectId(session)).sessionRemoveSteer(session.id, item.id);
      if (data.session) patchSessionPayload(data.session);
      if (steerEditing && steerEditing.id === item.id) steerEditing = null;
      composerSignature = "";
      syncComposer();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function saveSteer(session, item) {
    if (!steerEditing || steerEditing.id !== item.id) return;
    const text = String(steerEditing.text || "").trim();
    if (!text) { ctx.toast(t("session.toast.steer_required"), "err"); return; }
    try {
      const data = await sessionApiFor(sessionProjectId(session)).sessionUpdateSteer(session.id, item.id, text);
      if (data.session) patchSessionPayload(data.session);
      steerEditing = null;
      composerSignature = "";
      syncComposer();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function moveSteer(session, item, direction) {
    const order = steerMoveOrder(session, item.id, direction);
    if (!order) return;
    try {
      const data = await sessionApiFor(sessionProjectId(session)).sessionReorderSteer(session.id, order);
      if (data.session) patchSessionPayload(data.session);
      composerSignature = "";
      syncComposer();
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  async function decideApproval(session, item, decision) {
    if (approvalBusy.has(item.request_id)) return;
    approvalBusy.add(item.request_id);
    composerSignature = "";
    syncComposer();
    paintThread();
    try {
      const data = await api.sessionApproval(session.id, item.request_id, decision);
      if (data.session) patchSessionPayload(data.session);
      ctx.toast(t(decision === "deny" ? "session.toast.approval_denied"
        : decision === "always" ? "session.toast.always_allowed" : "session.toast.approved_once"), "ok");
      await loadTranscript(true);
      await refreshSessions();
    } catch (err) {
      ctx.toast(err.message, "err");
      await loadTranscript(true);
    } finally {
      approvalBusy.delete(item.request_id);
      composerSignature = "";
      syncComposer();
      paintThread();
    }
  }

  function steerQueuePanel(session) {
    const queue = steerPanelItems(session);   // + delivered steers with their uptake (T-0733)
    const queueIds = new Set(queue.map((item) => item.id));
    for (const id of expandedSteerIds) if (!queueIds.has(id)) expandedSteerIds.delete(id);
    if (!queue.length) return null;   // nothing waiting: no card
    const queued = queuedSteerItems(session);
    const rows = queue.map((item, index) => {
      const editable = editableSteer(item);
      const editing = Boolean(steerEditing && steerEditing.id === item.id);
      const longText = isLongSteerText(item.text);
      const expanded = longText && expandedSteerIds.has(item.id);
      const queuedIndex = queued.findIndex((entry) => entry.id === item.id);
      const actions = [];
      if (editable && !editing) {
        actions.push(h("button", {
          class: "icon-btn", type: "button", title: t("session.steer.edit_hint"),
          "aria-label": t("session.steer.edit_label"),
          onclick: () => {
            steerEditing = { id: item.id, text: item.text };
            composerSignature = "";
            syncComposer();
          },
        }, icon("edit", "sm")));
      }
      if (editable && queuedIndex >= 0) {
        actions.push(
          h("button", {
            class: "sw-steer-move", type: "button", title: t("session.steer.move_up"),
            "aria-label": t("session.steer.move_up_label"), disabled: queuedIndex === 0,
            onclick: () => moveSteer(session, item, -1),
          }, "↑"),
          h("button", {
            class: "sw-steer-move", type: "button", title: t("session.steer.move_down"),
            "aria-label": t("session.steer.move_down_label"), disabled: queuedIndex === queued.length - 1,
            onclick: () => moveSteer(session, item, 1),
          }, "↓"));
      }
      if (item.status === "queued" || item.status === "failed" || steerCanResend(item)) { // Resend: T-0741
        const retry = steerRetryKey(item);
        const interrupt = !retry && sendNowMode(session) === "interrupt" && isActiveSession(session);
        actions.push(h("button", {
          class: "btn sm ghost sw-steer-now", type: "button", "data-steer-now": item.id,
          title: t(interrupt ? "session.steer.send_now_interrupt" : "session.steer.send_now_hint"),
          onclick: async (event) => {
            event.currentTarget.disabled = true;
            try {
              const data = await sendQueuedNow(session.id, item.id, { project: sessionProjectId(session) });
              ctx.toast(t(data.mode === "interrupt" ? "session.toast.sent_now_interrupt" : "session.toast.sent_now"), "ok");
              jumpPill.jumpToBottom(false);
              await refreshSessions();
              loadTranscript(false);
            } catch (err) { ctx.toast(err.message, "err"); }
          },
        }, icon(retry ? "refresh" : "send", "sm"), t(retry || (interrupt ? "session.steer.send_now_interrupt_short" : "session.steer.send_now"))));
      }
      actions.push(h("button", {
        class: "sw-chip-x", type: "button", title: t(editable ? "session.steer.remove" : "session.steer.remove_record"),
        "aria-label": t("session.steer.remove"),
        onclick: () => removeSteer(session, item),
      }, "×"));
      return h("div", { class: `sw-steer-item ${item.status}`.trim() },
        h("span", { class: "sw-steer-item-index" }, String(index + 1)),
        h("div", { class: "sw-steer-item-main" },
          editing
            ? h("div", { class: "sw-steer-edit" },
              h("textarea", {
                class: "textarea sw-steer-edit-input", rows: "2", value: steerEditing.text,
                oninput: (event) => { steerEditing.text = event.target.value; },
              }),
              h("div", { class: "sw-steer-edit-actions" },
                h("button", { class: "btn sm primary", type: "button", onclick: () => saveSteer(session, item) },
                  icon("save", "sm"), t("action.save")),
                h("button", {
                  class: "btn sm ghost", type: "button",
                  onclick: () => { steerEditing = null; composerSignature = ""; syncComposer(); },
                }, t("action.cancel"))))
            : h("div", { class: "sw-steer-item-body" },
              h("span", { class: `sw-steer-item-text${longText ? (expanded ? " expanded" : " collapsed") : ""}` }, item.text),
              longText ? h("button", {
                class: "sw-steer-toggle", type: "button", "data-steer-toggle": item.id, "aria-expanded": String(expanded),
                onclick: () => { if (!expandedSteerIds.delete(item.id)) expandedSteerIds.add(item.id); composerSignature = ""; syncComposer(); },
              }, t(expanded ? "session.steer.collapse" : "session.steer.expand")) : null,
              h("span", { class: "sw-steer-item-meta" },
                steerLabel(item), item.edited_at ? ` · ${t("session.steer.edited")}` : "",
                item.error ? ` · ${item.error}` : "")),
          editing ? null : h("div", { class: "sw-steer-item-actions" }, actions)));
    });
    return h("details", { class: "sw-steer-panel", open: true },
      h("summary", null, icon("send", "sm"), t("session.steer.queue_title", { n: queue.length }),
        queued.length ? h("span", { class: "sw-steer-panel-hint" },
          t("session.steer.queue_waiting", { n: queued.length })) : null),
      h("div", { class: "sw-steer-list" }, rows));
  }

  function contextChips(session) {
    const items = contextItemsFor(session);
    if (!items.length) return null;
    return h("div", { class: "sw-ctx-row", "aria-label": t("session.context.attached") },
      h("span", { class: "sw-ctx-row-label" }, icon("layers", "sm"), t("session.context.count", { n: items.length })),
      items.map((item) => h("span", {
        class: `sw-ctx-chip ${item.kind}`.trim(), title: item.label,
      },
        icon(item.kind === "unit" ? "target" : item.kind === "media" ? "image" : item.kind === "file" ? "file" : "edit", "sm"),
        h("span", { class: "sw-ctx-chip-text" }, item.label),
        h("button", {
          class: "sw-chip-x", type: "button", title: t("session.context.remove"),
          "aria-label": t("session.context.remove_named", { label: item.label }),
          onclick: () => removeContext(session, item),
        }, "×"))));
  }

  function approvalBanner(session) {
    const pending = pendingApprovals(session);
    if (!pending.length) return null;
    const first = pending[0];
    return h("div", { class: "sw-approval-banner", role: "status" },
      icon("shield", "sm"),
      h("div", { class: "sw-approval-banner-main" },
        h("b", null, t(pending.length === 1 ? "session.approval.waiting_one" : "session.approval.waiting_n", { n: pending.length })),
        h("span", null, t("session.approval.banner_hint", { request: approvalRequestLabel(first) }))),
      h("span", { class: "spacer" }),
      h("button", {
        class: "btn sm ghost", type: "button",
        onclick: () => {
          const card = thread.querySelector(".sw-permission.pending");
          if (card) card.scrollIntoView({ block: "center", behavior: "smooth" });
        },
      }, icon("arrowRight", "sm"), t("session.approval.review")));
  }

  function syncComposer() {
    const session = current();
    if (!session) {
      clear(composerHost);
      composerSignature = "";
      return;
    }
    if (!presetsLoaded) loadPresets();
    const mode = composerMode(session);
    const choices = choicesFor(session);
    const block = sessionLaunchBlock({ permission: S.session?.project_permission, local: Boolean(S.session?.local),
      launch: S.sessionLaunch, capabilities: S.session?.project_capabilities || null }, withT);
    const signature = [
      session.id, session.status, mode.mode, block?.code || "", presetsLoaded, presetsError, presetsLoading,
      (session.steer_queue || []).map((item) => `${item.id}:${item.status}:${item.confirm || ""}:${item.uptake || ""}:${String(item.text || "").slice(0, 16)}`).join(","),
      (session.approvals?.items || []).map((item) => `${item.id}:${item.status}`).join(","),
      contextItemsFor(session).map((item) => item.id).join(","),
      (sessionImages.get(session.id) || []).map((item) => item.id).join(","),
      choices.platform, choices.model_account, choices.account_explicit ? "1" : "0", choices.model, choices.effort, choices.access_mode, choices.project_manage ? "1" : "0",
      choices.worker_id || "", choices.worker_explicit ? "1" : "0", selectedConfigWorkerId, session.remote_worker?.id || "", (session.preferred_devices || []).join(","),
      workersLoading ? "wl" : "", localBridgeBusy ? "lb" : "",
      localBridge?.running ? "lr" : "", localBridge?.allowAccess ? "la" : "",
      workers.map((w) => `${w.id}:${w.online ? 1 : 0}`).join(","),
      choices.dirty ? "d" : "",
      customModelSessions.has(session.id), modelClock, session.quota_exhausted ? "q" : "", session.model_account || "", sessionSteerMode(),
      contextPickerOpen, composerConfigOpen, steerEditing?.id || "", String(steerEditing?.text || "").slice(0, 24),
    ].join("|");
    if (signature === composerSignature) return;
    composerSignature = signature;
    clear(composerHost);
    // The account ran out of usage (D-0064): offer the others; never switches by itself.
    const others = alternativeAccounts(session, presetById(session.platform));
    if (others.length) {
      composerHost.appendChild(h("div", { class: "sw-quota-note", role: "status", "data-quota-prompt": session.id },
        icon("alert", "sm"),
        h("span", null, t(session.model_account_label ? "session.quota.used_up_named" : "session.quota.used_up",
          { label: session.model_account_label || "" })),
        ...others.map((item) => h("button", { class: "btn sm", type: "button", "data-quota-account": item.id,
          title: t("session.quota.fork_title"), onclick: () => forkInTab(session, { model_account: item.id }) },
        t("session.quota.fork_with", { label: item.label })))));
    }
    if (block) {
      // Viewers, and members the server will not run sessions for (D-0043/D-0044).
      composerHost.appendChild(h("div", { class: "sw-composer-disabled", title: block.message, "data-launch-blocked": block.code },
        icon("shield", "sm"), block.message));
      return;
    }
    if (!mode.canSend) {
      composerHost.appendChild(h("div", { class: "sw-composer-disabled" },
        icon("clock", "sm"), mode.hint || t("session.composer.cannot_continue")));
      return;
    }
    const active = isActiveSession(session);
    const exactPreset = presetById(choices.platform);
    const preset = exactPreset || presetById(session.platform);
    const allowedAccess = sessionPermissionModes(session, preset);
    if (!allowedAccess.length) allowedAccess.push("read_only");
    const approvalSupported = sessionSupportsApproval(session, preset);
    const capabilities = preset?.provider_capabilities || {};
    const efforts = modelEfforts(preset, capabilities, choices.model);
    const effortFixed = Boolean(exactPreset && !efforts.length && isEffortFixedByModel(exactPreset, choices.model, capabilities));
    reconcileSessionChoices({ choices, session, allowedAccess, efforts, presetReady: presetsLoaded && !presetsError && Boolean(exactPreset), hasPermissionModes: Boolean(exactPreset?.permission_modes?.length || exactPreset?.access_modes?.length || session.permission_modes?.length || session.access_modes?.length), fallbackAccess: sessionAccessMode(session, allowedAccess) });

    const offered = composerProviders(session.platform === "shell" ? presets : presets.filter((item) => item.id !== "shell"), choices.platform);
    const offNote = presetsLoaded ? switchedOffNote(presets) : "";
    const nextTurnPending = hasNextTurnChanges(session, choices);
    const accountRows = composerAccountChoices(preset, t);
    const accountSelect = accountRows.length ? h("select", {
      class: "sw-select sw-account-select",
      "aria-label": t("session.composer.sel_account"),
      title: [t("session.composer.account_next"), active ? t("session.composer.next_turn_short") : ""].filter(Boolean).join(" · "),
      disabled: !presetsLoaded,
      dataset: { composerAccount: "" },
      onchange: (event) => {
        choices.model_account = event.target.value;
        choices.account_explicit = true;
        choices.dirty = true;
        const nextOpts = accountModelOptions(modelOptions(preset, capabilities), chosenAccountOption(preset, choices.model_account), t);
        if (choices.model && nextOpts.length && !nextOpts.some((item) => item.id === choices.model)) {
          choices.model = "";
        }
        notifySessionChoicesChanged(session.id);
      },
    }, accountRows.map((row) => h("option", {
      value: row.value,
      selected: row.value === (choices.model_account || ""),
      disabled: Boolean(row.disabled),
    }, row.label))) : null;

    const providerSelect = h("select", {
      class: "sw-select", "aria-label": t("session.provider"),
      title: [t("session.composer.provider_next"), active ? t("session.composer.next_turn_short") : ""].filter(Boolean).join(" · "),
      disabled: !presetsLoaded,
      dataset: { composerProvider: "" },
      onchange: (event) => {
        const next = presetById(event.target.value);
        if (!next) return;
        choices.platform = next.id;
        choices.model_account = "";
        choices.account_explicit = false;
        choices.model = "";
        choices.effort = "";
        choices.dirty = true;
        const nextModes = next.permission_modes || next.access_modes || ["read_only"];
        choices.access_mode = nextModes.includes(choices.access_mode) ? choices.access_mode
          : nextModes.includes("read_only") ? "read_only" : (nextModes[0] || "read_only");
        notifySessionChoicesChanged(session.id);
      },
    },
      !presetsLoaded
        ? h("option", { value: choices.platform || session.platform }, presetsError ? t("session.composer.providers_unavailable") : t("session.composer.loading"))
        : null,
      ...(presetsLoaded ? offered.providers.map((item) => h("option", {
        value: item.id, selected: item.id === choices.platform,
      }, providerOptionLabel(item))) : []),
      presetsLoaded && offered.kept
        ? h("option", { value: choices.platform, selected: true, disabled: !offered.kept.available },
          offered.kept.available === undefined
            ? platformLabel({ id: choices.platform, platform_label: session.platform_label })
            : providerOptionLabel(offered.kept))
        : null,
    );
    if (offNote) providerSelect.title = `${providerSelect.title} · ${offNote}`;

    const modelPicker = renderModelPicker(session, preset, capabilities, choices, active);

    const effortSelect = h("select", {
      class: "sw-select", "aria-label": t("session.composer.effort_label"),
      title: efforts.length
        ? [t("session.composer.effort_next"), active ? t("session.composer.next_turn_short") : ""].filter(Boolean).join(" · ")
        : t(effortFixed ? "session.composer.effort_fixed_by_model_hint" : "tasks.models.no_effort"),
      disabled: !efforts.length,
      onchange: (event) => {
        choices.effort = event.target.value;
        choices.dirty = true;
        notifySessionChoicesChanged(session.id);
      },
    },
      efforts.length
        ? [h("option", { value: "" }, t("session.composer.effort_default")),
          ...efforts.map((effort) => h("option", {
            value: effort, selected: effort === choices.effort,
          }, t("session.effort_option", { effort })))]
        : h("option", { value: "" }, t(effortFixed ? "session.composer.effort_fixed_by_model" : "session.composer.effort_unsupported")));

    const accessState = accessSelectState(allowedAccess, choices, canCap(ctx.S.session, "manage_project"));
    const accessSelect = h("select", {
      class: `sw-select sw-access-select ${choices.access_mode}`.trim(),
      "aria-label": t("session.permission_mode"),
      title: [t("session.composer.mode_next"), active ? t("session.composer.next_turn_short") : ""].filter(Boolean).join(" · "),
      disabled: accessState.items.length < 2,
      onchange: (event) => {
        applyAccessSelectValue(choices, event.target.value);
        choices.dirty = true;
        notifySessionChoicesChanged(session.id);
      },
    }, accessState.items.map((it) => h("option", {
      value: it.value, selected: it.selected, disabled: it.disabled,
      title: it.isManage ? t("session.access.full_manage_desc") : permissionModeDescription(it.value),
    }, it.isManage ? t("session.access.full_manage_title") : permissionModeLabel(it.value))));

    const selectors = h("div", { class: "sw-composer-selectors" },
      h("span", { class: "sw-selector-label" }, icon("cpu", "sm"), t("session.composer.sel_provider")),
      providerSelect,
      h("button", {
        class: "icon-btn sw-provider-refresh", type: "button",
        title: t("session.composer.recheck"),
        disabled: presetsLoading || active,
        onclick: () => loadPresets(true),
      }, icon("refresh", "sm")),
      h("span", { class: "sw-selector-label" }, icon("sparkles", "sm"), t("session.composer.sel_model")),
      modelPicker.control,
      h("span", { class: "sw-selector-label" }, icon("clock", "sm"), t("session.composer.sel_effort")),
      effortSelect,
      h("span", { class: "sw-selector-label" }, icon("shield", "sm"), t("session.composer.sel_access")),
      accessSelect,
      h("span", { class: "spacer" }),
      usageBadge(),
      throughputBadge(),
      active
        ? h("button", { class: "btn sm danger sw-composer-stop", type: "button", onclick: stopSession },
          icon("x", "sm"), t("tasks.stop"))
        : h("button", { class: "btn sm ghost sw-composer-relaunch", type: "button", onclick: relaunchSession },
          icon("refresh", "sm"), t("session.relaunch")));

    const providerName = preset?.label
      ? platformLabel({ id: preset.id, platform_label: preset.label })
      : platformLabel({ id: choices.platform, platform_label: session.platform_label });
    const hadFocus = Boolean(composerInput && document.activeElement === composerInput);
    const caret = hadFocus ? [composerInput.selectionStart, composerInput.selectionEnd] : null;
    const promptPid = sessionProjectId(session) || "";
    composerHost.dataset.promptProject = promptPid;
    composerHost.dataset.promptProjectName = String(
      session.project_name || session.project?.name || (S.project?.id === promptPid ? S.project.name : "") || "",
    ).trim();
    composerHost.dataset.promptTaskRef = session.task_ref || "";
    const draftKey = `board:session::${session.id}`;
    draftBySession[session.id] = draftText(draftKey);
    const input = h("textarea", {
      class: "sw-composer-input", rows: "1",
      value: draftBySession[session.id],
      "aria-label": t("tasks.thread.composer_label"),
      title: t("tasks.thread.composer_keys"),
      placeholder: t(composerPlaceholderKey(mode, session, sessionSteerMode()), { provider: providerName }),
    });
    // Same draft as the Home card's answer box (drafts.js): kept across reloads.
    keepDraft(input, draftKey); draftBySession[session.id] = input.value;
    composerInput = input;
    const autoGrow = () => {
      input.style.height = "auto";
      input.style.height = `${Math.min(input.scrollHeight, isPhone() ? Math.round(window.innerHeight * 0.4) : 220)}px`;
    };

    const sendButton = h("button", { class: "sw-send", type: "button" });
    let stopMode = false;
    let stopBackground = false;
    const images = () => sessionImages.get(session.id) || [];
    const paintSendButton = () => {
      const live = current()?.id === session.id ? current() : session;
      const hasContent = Boolean(input.value.trim() || contextItemsFor(session).length || images().length);
      stopBackground = stopBackgroundMode(live, busyWork(live, activityOf(live)), { hasContent });
      stopMode = (turnRunning(live) && !hasContent) || stopBackground;
      const label = stopBackground ? t("session.stop_background") : stopMode ? t("tasks.stop")
        : mode.mode === "steer" ? t("tasks.thread.send_steer") : t("tasks.thread.send");
      sendButton.classList.toggle("stop", stopMode);
      sendButton.classList.toggle("empty", !stopMode && !hasContent);
      sendButton.toggleAttribute("data-stop-background", stopBackground);
      // The keys live in the tooltips, not in a row of their own.
      const hint = t(composerHintKey(turnRunning(live), live, sessionSteerMode()));
      sendButton.title = `${label} · ${hint}`;
      input.title = hint;
      sendButton.setAttribute("aria-label", label);
      clear(sendButton);
      sendButton.appendChild(icon(stopMode ? "stop" : "arrowUp", "sm"));
    };
    input.addEventListener("input", () => {
      draftBySession[session.id] = input.value;
      autoGrow();
      paintSendButton();
    });
    paintSendButton();
    repaintSend = () => { if (sendButton.isConnected) paintSendButton(); };
    let busy = false;
    const send = async ({ now = false, queue = false } = {}) => {
      const text = input.value.trim();
      const context = [...contextPayload(session), ...imageContext(images())];
      if ((!text && !context.length) || busy) return;
      busy = true;
      sendButton.disabled = true;
      try {
        const nextTurnOverride = active && !turnRunning(session) && nextTurnPending;
        const sendChoices = {
          platform: choices.platform,
          model: choices.model,
          effort: choices.effort,
          access_mode: choices.access_mode,
          project_manage: choices.access_mode === "full_access" && Boolean(choices.project_manage),
          ...(choices.account_explicit || choices.platform !== session.platform ? { model_account: choices.model_account } : {}),
          ...(choices.worker_explicit ? { worker_id: choices.worker_id || "", worker_explicit: true } : {}),
        };
        const data = await sendSessionMessage(session, text, {
          mode: mode.mode, context, choices: sendChoices, now: now && mode.mode === "steer", queue: queue && mode.mode === "steer", nextTurnOverride,
        });
        const payload = data.session;
        if (data.mode) {
          ctx.toast(t(data.mode === "interrupt" ? "session.toast.sent_now_interrupt" : "session.toast.sent_now"), "ok");
        } else if (mode.mode === "steer" && !nextTurnOverride) {
          const status = data.steer?.status;
          ctx.toast(t(steerToastKey(data.steer)), status === "failed" ? "err" : "ok");
        } else {
          selectedConfigWorkerId = "";
          resetSessionChoices(session.id);
          ctx.toast(t("session.toast.continue_started"), "ok");
        }
        if (payload) patchSessionPayload(payload);
        draftBySession[session.id] = "";
        dropDraft(input);
        input.value = "";
        jumpPill.jumpToBottom(false);
        clearContext(session);
        releaseImages(images());
        sessionImages.delete(session.id);
        composerSignature = "";
        syncComposer();
        await loadTranscript(true);
        await refreshSessions();
        loadDetail();
      } catch (err) {
        ctx.toast(err.message, "err");
      } finally {
        busy = false;
        sendButton.disabled = false;
        input.focus();
      }
    };
    sendButton.addEventListener("click", (event) => {
      if (stopBackground) {
        const rect = event.currentTarget.getBoundingClientRect();
        openContextMenu({ x: rect.right, y: rect.top, returnFocus: event.currentTarget, items: stopBackgroundItems(current() || session, {
          onStopped: () => { loadTranscript(true); refreshSessions(); },
          onError: (err) => ctx.toast(err.message, "err"),
        }) });
        return;
      }
      if (stopMode) stopSession(); else send({ queue: turnRunning(current() || session) && sessionSteerMode() === "queue" });
    });
    input.addEventListener("keydown", (event) => {
      const live = current()?.id === session.id ? current() : session;
      const action = composerKeyAction(event, { running: turnRunning(live), liveSteer: Boolean(live?.capabilities?.live_steer), steerMode: sessionSteerMode() });
      if (!action || action === "newline") return;
      event.preventDefault();
      send({ now: action === "now", queue: action === "queue" });
    });
    // Images: paste, drop, or the image button.
    const addImages = async (files) => {
      const { images: added, errors } = await readImages(files, images().length);
      for (const message of errors) ctx.toast(message, "err");
      if (!added.length) return;
      sessionImages.set(session.id, [...images(), ...added]);
      composerSignature = "";
      syncComposer();
    };
    const picker = imagePicker(addImages);
    bindImageInput(input, addImages);

    let compactNote = null;
    if (active && nextTurnPending) {
      compactNote = h("div", { class: "sw-config-note next-turn", "data-next-turn-note": "" },
        icon("clock", "sm"), h("span", null, t("session.composer.next_turn_running_hint")));
    } else if (isApprovalMode(choices.access_mode) && !approvalSupported) {
      compactNote = h("div", {
        class: "sw-config-note warn",
        title: `${permissionModeDescription(choices.access_mode)} ${t("session.access.approval_unsupported")}`,
      }, icon("alert", "sm"), h("span", null, t("session.access.approval_unsupported")));
    }

    const fallbackModel = modelPicker.fallback || defaultModelOption(modelOptions(preset, capabilities));
    const modelShort = choices.model || (fallbackModel ? fallbackModel.id : t("tasks.thread.default_model"));
    const acctShort = choices.model_account && choices.model_account !== "server"
      ? (chosenAccountOption(preset, choices.model_account)?.label || session.model_account_label || "")
      : "";
    const configLabel = [providerName, acctShort, `${modelShort}${choices.effort ? ` · ${choices.effort}` : ""}`].filter(Boolean).join(" · ");
    const desktopWorkerBridge = () => (typeof window !== "undefined" ? window.__ARK_DESKTOP__?.worker || null : null);

    async function refreshWorkers({ toastErr = false } = {}) {
      if (workersLoading) return;
      workersLoading = true;
      composerSignature = "";
      syncComposer();
      try {
        const bridge = desktopWorkerBridge();
        const [data, br] = await Promise.all([
          api.workers().catch((err) => { if (toastErr) ctx.toast(err.message, "err"); return null; }),
          bridge?.status ? bridge.status().catch(() => null) : Promise.resolve(null),
        ]);
        if (data && Array.isArray(data.workers)) workers = data.workers;
        if (br) localBridge = br;
        workersLoaded = true;
      } finally {
        workersLoading = false;
        composerSignature = "";
        syncComposer();
      }
    }

    async function startLocalDeviceWorker({
      allowAccess = null,
      dir = null,
      dirs = null,
      addDir = null,
      removeDir = null,
      allowUnrestrictedFs = null,
      allowExec = null,
      toastKey = "",
    } = {}) {
      const bridge = desktopWorkerBridge();
      if (!bridge?.start) {
        ctx.toast(t("session.sidebar.worker_desktop_needed"), "err");
        return;
      }
      if (localBridgeBusy || isWorkerBridgeBusy()) return;
      await runWorkerBridgeOp(async () => {
        localBridgeBusy = true;
        composerSignature = "";
        syncComposer();
        try {
          const prevBridge = localBridge;
          const cur = localBridge || (await bridge.status().catch(() => null)) || {};
          const nextAllow = allowAccess != null ? Boolean(allowAccess) : Boolean(cur.allowAccess);
          const effUnrestricted = typeof allowUnrestrictedFs === "boolean" ? allowUnrestrictedFs : Boolean(cur.allowUnrestrictedFs);
          const flags = { ...(typeof allowUnrestrictedFs === "boolean" ? { allowUnrestrictedFs } : {}), ...(typeof allowExec === "boolean" ? { allowExec } : {}) };
          const curDirs = normalizeWorkerDirs(cur).dirs;
          const targetDirs = Array.isArray(dirs) ? dirs : (dir ? [dir] : (curDirs.length ? curDirs : null));
          if (Array.isArray(targetDirs) && targetDirs.length === 0 && !effUnrestricted) {
            localBridge = await bridge.start({ dirs: [], ...(removeDir ? { removeDir } : {}), allowAccess: false, ...flags });
            if (selectedConfigWorkerId && isLocalWorker({ id: selectedConfigWorkerId }, prevBridge)) selectedConfigWorkerId = "";
            const res = await api.workers().catch(() => null);
            if (res && Array.isArray(res.workers)) workers = res.workers;
            broadcastWorkerBridge({ localBridge, workers });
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
          localBridge = await bridge.start(startOpts);
          const expectedId = localBridge?.workerId || workerId;
          const polled = await waitForWorkerRoots(api, expectedId, {
            expectedDir: addDir || "", removedDir: removeDir || "",
            expectedUnrestricted: typeof allowUnrestrictedFs === "boolean" ? allowUnrestrictedFs : null,
            expectedExec: typeof allowExec === "boolean" ? allowExec : null,
          });
          if (polled.workers.length) workers = polled.workers;
          if (removeDir && selectedConfigWorkerId && !workers.some((w) => w && w.online && w.id === selectedConfigWorkerId)) {
            selectedConfigWorkerId = "";
          } else if (polled.match && !removeDir) {
            selectedConfigWorkerId = polled.match.id;
            choices.worker_id = polled.match.id;
            choices.worker_explicit = true;
            choices.dirty = true;
            notifySessionChoicesChanged(session.id);
          }
          broadcastWorkerBridge({ localBridge, workers });
          ctx.toast(t(toastKey || (nextAllow ? "session.sidebar.worker_allow_on_toast" : "session.sidebar.worker_attached_toast")), "ok");
        } catch (err) {
          ctx.toast(err?.message || String(err), "err");
        } finally {
          localBridgeBusy = false;
          composerSignature = "";
          syncComposer();
        }
      });
    }

    async function stopLocalDeviceWorker() {
      const bridge = desktopWorkerBridge();
      if (!bridge?.stop || localBridgeBusy || isWorkerBridgeBusy()) return;
      await runWorkerBridgeOp(async () => {
        localBridgeBusy = true;
        composerSignature = "";
        syncComposer();
        try {
          const prevBridge = localBridge;
          localBridge = await bridge.stop();
          if (selectedConfigWorkerId && isLocalWorker({ id: selectedConfigWorkerId }, prevBridge)) {
            selectedConfigWorkerId = "";
          }
          if (choices.worker_id && isLocalWorker({ id: choices.worker_id }, prevBridge)) {
            choices.worker_id = "";
            choices.worker_explicit = Boolean(session.remote_worker?.id);
            notifySessionChoicesChanged(session.id);
          }
          await new Promise((r) => setTimeout(r, 250));
          const res = await api.workers().catch(() => null);
          if (res && Array.isArray(res.workers)) workers = res.workers;
          broadcastWorkerBridge({ localBridge, workers });
          ctx.toast(t("session.sidebar.worker_allow_off_toast"), "ok");
        } catch (err) {
          ctx.toast(err?.message || String(err), "err");
        } finally {
          localBridgeBusy = false;
          composerSignature = "";
          syncComposer();
        }
      });
    }

    const renderWorkerConfigSection = () => {
      const bridge = desktopWorkerBridge();
      const onlineWorkers = workers.filter((w) => w && w.online);
      const onlinePcCount = groupTunnelDevices(onlineWorkers).length;
      const mountedWorker = session.remote_worker?.id ? session.remote_worker : null;
      const mountedWorkerId = mountedWorker?.id || "";
      const activeWorkerId = choices.worker_explicit
        ? (choices.worker_id || "")
        : (selectedConfigWorkerId || mountedWorkerId);
      const chosenWorker = onlineWorkers.find((w) => w.id === activeWorkerId) || null;
      const localOnline = onlineWorkers.find((w) => isLocalWorker(w, localBridge)) || null;
      const hasPendingMountChange = Boolean(choices.worker_explicit && (choices.worker_id || "") !== mountedWorkerId);
      const preferredBox = renderPreferredDevicesPicker({
        devices: workers,
        selected: session.preferred_devices || [],
        mountedWorkerId,
        compact: true,
        onChange: async (next) => {
          try { const res = await api.setSessionDevices(session.id, next); if (res?.session) session.preferred_devices = res.session.preferred_devices || next; else session.preferred_devices = next; patchSessionPayload(res?.session || session); notifySessionChoicesChanged(session.id); composerSignature = ""; syncComposer(); ctx.toast(t("devices.preferred_saved"), "ok"); } catch (err) { ctx.toast(err?.message || String(err), "err"); }
        },
      });

      const wSel = h("select", {
        class: "sw-select ssb-worker-select",
        "aria-label": t("tasks.launcher.worker_select"),
        disabled: localBridgeBusy,
        onchange: (e) => {
          markWorkerSelectChanged();
          const val = e.target.value;
          if (val === "__this_device__") {
            setTimeout(() => startLocalDeviceWorker(), 0);
            return;
          }
          selectedConfigWorkerId = val;
          choices.worker_id = val;
          choices.worker_explicit = true;
          choices.dirty = true;
          // Defer DOM rebuild past the native <select> click cycle so Windows
          // WebView2 cannot click-through onto the toggle checkbox underneath (T-0262).
          setTimeout(() => {
            if (destroyed) return;
            notifySessionChoicesChanged(session.id);
          }, 0);
        },
      },
        h("option", { value: "", selected: !activeWorkerId }, t("session.sidebar.worker_server_only")),
        bridge && !localOnline
          ? h("option", { value: "__this_device__" },
            localBridgeBusy
              ? t("session.sidebar.worker_connecting_this")
              : t("session.sidebar.worker_this_device_opt", { name: localBridge?.name || localBridge?.hostname || t("session.sidebar.worker_this_device") }))
          : null,
        ...visibleWorkerOptions(workers, activeWorkerId).map((w) => {
          const isHere = isLocalWorker(w, localBridge);
          const tag = isHere
            ? `${t("session.sidebar.worker_this_device")} · ${t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline")}`
            : t(w.online ? "tasks.launcher.worker_state_online" : "tasks.launcher.worker_state_offline");
          return h("option", {
            value: w.id,
            selected: w.id === activeWorkerId,
            disabled: !w.online,
          }, `${w.name || w.id} · ${w.os || "?"}${w.root_name ? ` · ${w.root_name}` : ""} (${tag})`);
        }));

      const desktopBox = renderLocalWorkerCard({
        bridge,
        info: localBridge,
        busy: localBridgeBusy,
        onlineWorkers,
        compact: true,
        onOpenSettings: () => ctx.openSettingsAt?.(localWorkerSettingsTarget()),
        onToggleAllow: (checked) => {
          if (checked) startLocalDeviceWorker({ allowAccess: true });
          else stopLocalDeviceWorker();
        },
      });

      const mountedLive = mountedWorker ? (workers.find((w) => w && w.id === mountedWorkerId) || null) : null;
      const detachPending = Boolean(mountedWorker && choices.worker_explicit && !choices.worker_id);
      const mountedBar = mountedWorker ? h("div", { class: "sw-config-note warn", style: { flexWrap: "wrap" }, "data-sw-legacy-mounted": mountedWorkerId },
        icon("link", "sm"),
        h("span", null, t("session.worker.legacy_mounted_status", {
          name: mountedWorker.name || mountedWorkerId,
          files: mountedLive?.synced_files ?? mountedWorker.synced_files ?? 0,
          exec: t((mountedLive?.allow_exec ?? mountedWorker.allow_exec) ? "tasks.launcher.worker_exec_on" : "tasks.launcher.worker_exec_off"),
        })),
        h("span", { class: "spacer" }),
        h("button", {
          class: "link", type: "button", "data-sw-legacy-sync": "",
          onclick: async () => { try { const res = await api.syncWorker(mountedWorkerId); ctx.toast(t("session.remote_worker.synced", { p: res?.pushed || 0, d: res?.deleted || 0 }), "ok"); } catch (err) { ctx.toast(err.message, "err"); } },
        }, t("session.remote_worker.sync_now")),
        h("button", {
          class: "link", type: "button", "data-sw-legacy-detach": "", disabled: detachPending,
          onclick: () => {
            selectedConfigWorkerId = "";
            choices.worker_id = "";
            choices.worker_explicit = true;
            choices.dirty = true;
            notifySessionChoicesChanged(session.id);
          },
        }, t("session.worker.detach_mount"))) : null;

      const legacyDetails = h("details", {
        class: "my-devices-adv",
        "data-sw-legacy-worker": "",
        open: hasPendingMountChange,
        style: { borderTop: "1px solid var(--line-soft)", paddingTop: "5px", marginTop: "0" },
      },
        h("summary", null, t("session.worker.legacy_mount_title")),
        h("div", { class: "sw-config-note warn" }, icon("alert", "sm"), h("span", null, t("session.worker.legacy_mount_note"))),
        h("div", { class: "ssb-worker-drawer-row" },
          wSel,
          chosenWorker
            ? h("button", {
              class: "btn sm ghost", type: "button", "data-sw-launch-remote": "",
              onclick: () => onLaunch({
                session_type: "remote_worker",
                worker_id: chosenWorker.id,
                platform: choices.platform,
                model_account: choices.model_account || "",
                model: choices.model || "",
              }),
            }, icon("plus", "sm"), t("tasks.launch_remote_pc"))
            : null),
        chosenWorker
          ? h("div", { class: "sw-config-note" }, icon("check", "sm"),
            h("span", null, t("tasks.launcher.worker_selected_hint", {
              files: chosenWorker.synced_files ?? 0,
              exec: chosenWorker.allow_exec ? t("tasks.launcher.worker_exec_on") : t("tasks.launcher.worker_exec_off"),
            })))
          : null);

      return h("div", {
        class: "sw-worker-config ssb-worker-drawer",
        "data-sw-worker-config": "",
        style: { borderTop: "1px solid var(--line-soft)", paddingTop: "6px", gap: "5px" },
      },
        h("div", {
          style: { display: "flex", alignItems: "center", gap: "6px", flexWrap: "wrap", minWidth: "0" },
        },
          h("span", {
            class: "sw-config-field-label",
            style: { display: "inline-flex", alignItems: "center", gap: "4px", whiteSpace: "nowrap", flex: "none" },
          }, t("session.sidebar.worker_drawer_title"), buildSessionTypeHelpIcon(),
          onlinePcCount ? h("span", { class: "ssb-worker-dot", title: t("tasks.launcher.worker_online_n", { n: onlinePcCount }) }, String(onlinePcCount)) : null),
          preferredBox),
        mountedBar,
        desktopBox,
        legacyDetails);
    };

    const configButton = h("button", {
      class: `sw-chip sw-config-btn ${composerConfigOpen ? "on" : ""} ${active && nextTurnPending ? "has-next" : ""}`.trim(),
      type: "button",
      title: `${configLabel} · ${t("session.composer.config_next")}`,
      "aria-expanded": composerConfigOpen ? "true" : "false",
      dataset: { composerConfigBtn: "" },
      onclick: () => {
        composerConfigOpen = !composerConfigOpen;
        contextPickerOpen = false;
        composerSignature = "";
        syncComposer();
        if (composerConfigOpen && !workersLoaded) refreshWorkers();
      },
    },
      icon("sparkles", "sm"),
      h("span", { class: "sw-config-label" }, configLabel),
      active && nextTurnPending ? h("span", { class: "sw-next-turn-pill", "data-next-turn-badge": "" }, t("session.composer.next_turn_badge")) : null,
      icon("chevron", "sm"));

    const configField = (labelKey, control, extraClass = "") => h("label", { class: `sw-config-field ${extraClass}`.trim() },
      h("span", { class: "sw-config-field-label" }, t(labelKey)),
      control);

    const composerUi = simpleSessionUiOptions(simpleModeActive(ctx), session);
    const configPanel = composerConfigOpen ? (() => {
      const effortDisabled = Boolean(effortSelect.disabled);
      const effortFixedText = effortDisabled ? (effortSelect.options?.[0]?.textContent || "") : "";
      const modeEl = pluginSessionComposerModeControl(session, { onChanged: () => { composerSignature = ""; syncComposer(); if (railTab === "overview") paintSide(); } }, ctx);
      const tailFields = [
        !effortDisabled ? configField("session.composer.sel_effort", effortSelect) : null,
        !composerUi.inlineAccessChip ? configField("session.composer.sel_access", accessSelect) : null,
        modeEl ? configField("auto_research.mode.label", modeEl) : null,
      ].filter(Boolean);
      const modelSpan2 = (1 + (accountSelect ? 1 : 0) + tailFields.length) % 2 === 0;
      const modelLabelRow = effortDisabled && effortFixedText
        ? h("span", {
          class: "sw-config-field-label",
          style: { display: "flex", alignItems: "center", justifyContent: "space-between", gap: "6px", minWidth: "0" },
        },
        h("span", null, t("session.composer.sel_model")),
        h("span", {
          dataset: { effortFixed: "" },
          title: effortSelect.title || "",
          style: {
            display: "inline-flex",
            alignItems: "center",
            fontSize: "var(--fs-xs)",
            color: "var(--mute)",
            padding: "0 5px",
            borderRadius: "999px",
            border: "1px solid var(--line-soft)",
            background: "var(--bg2)",
            whiteSpace: "nowrap",
            overflow: "hidden",
            textOverflow: "ellipsis",
            maxWidth: "70%",
            lineHeight: "1.25",
          },
        }, effortFixedText))
        : null;
      const modelField = modelLabelRow
        ? h("div", { class: `sw-config-field ${modelSpan2 ? "span-2" : ""}`.trim() }, modelLabelRow, modelPicker.control)
        : configField("session.composer.sel_model", modelPicker.control, modelSpan2 ? "span-2" : "");
      const gridItems = accountSelect
        ? [configField("session.composer.sel_provider", providerSelect), configField("session.composer.sel_account", accountSelect), modelField, ...tailFields]
        : modelSpan2 && tailFields.length
          ? [configField("session.composer.sel_provider", providerSelect), tailFields[0], modelField, ...tailFields.slice(1)]
          : [configField("session.composer.sel_provider", providerSelect), modelField, ...tailFields];
      return h("div", { class: "sw-composer-config", "data-composer-config": "", style: { gap: "5px", padding: "7px 9px" } },
        h("div", { class: "sw-config-head" },
          h("span", { class: `sw-config-head-badge ${active && nextTurnPending ? "pending" : ""}`.trim() },
            t(active && nextTurnPending ? "session.composer.next_turn_badge" : "session.composer.next_turn_short")),
          h("span", { class: "spacer" }),
          nextTurnPending ? h("button", {
            class: "btn sm ghost sw-config-reset", type: "button",
            onclick: () => resetChoices(session),
          }, t("session.composer.reset_next")) : null,
          h("button", {
            class: "icon-btn sw-provider-refresh", type: "button",
            title: t("session.composer.recheck"),
            disabled: presetsLoading,
            onclick: () => { loadPresets(true); refreshWorkers(); },
          }, icon("refresh", "sm"))),
        h("div", { class: "sw-config-grid", style: { gap: "5px 8px" } }, ...gridItems),
        modelPicker.status,
        compactNote,
        composerUi.showWorkerConfig ? renderWorkerConfigSection() : null);
    })() : null;
    for (const option of accessSelect.options) option.textContent = capFirst(option.textContent);
    // Narrow panes show only the icon: the mode is in the tooltip.
    const accessLabel = accessSelect.selectedOptions?.[0]?.textContent || "";
    const accessChip = composerUi.inlineAccessChip ? h("label", {
      class: `sw-chip sw-access-chip ${choices.access_mode}`.trim(),
      title: [accessLabel, accessSelect.title].filter(Boolean).join(" · "),
    }, icon(choices.access_mode === "full_access" ? "shield" : choices.access_mode === "read_only" ? "eye" : "shield", "sm"),
      accessSelect) : null;
    const selectedAccountOpt = chosenAccountOption(preset, choices.model_account || session.model_account || preset?.default_account || "");
    const box = h("div", { class: "sw-composer-box" },
      picker.input,
      contextPickerOpen ? renderContextPicker(session) : null,
      approvalBanner(session),
      lowQuotaNotice(selectedAccountOpt),
      steerQueuePanel(session),
      configPanel,
      contextChips(session),
      imageTray(images(), (image) => {
        releaseImages([image]);
        sessionImages.set(session.id, images().filter((entry) => entry.id !== image.id));
        composerSignature = "";
        syncComposer();
      }),
      input,
      h("div", { class: "sw-composer-tools" },
        h("button", {
          class: `sw-chip sw-icon-tool ${contextPickerOpen ? "on" : ""}`.trim(), type: "button",
          title: t("tasks.thread.attach"),
          "aria-label": t("tasks.thread.attach"),
          onclick: () => { contextPickerOpen = !contextPickerOpen; composerConfigOpen = false; composerSignature = ""; syncComposer(); },
        }, icon("plus", "sm"),
          contextItemsFor(session).length ? h("b", null, contextItemsFor(session).length) : null),
        h("button", {
          class: "sw-chip sw-icon-tool", type: "button", title: t("session.images.add"), "aria-label": t("session.images.add"),
          "data-add-image": "", onclick: () => picker.open(),
        }, icon("image", "sm")),
        h("span", { class: "spacer" }),
        composerUi.inlineAccessChip ? accessChip : null,
        configButton,
        sendButton));
    const dock = h("div", { class: "sw-composer-dock" }, box);
    composerHost.appendChild(dock);
    requestAnimationFrame(autoGrow);
    if (hadFocus) {
      input.focus();
      if (caret) input.setSelectionRange(caret[0], caret[1]);
    }
  }

  function renderContextPicker(session) {
    const unitSearch = h("input", {
      class: "input sw-ctx-search", type: "search", placeholder: t("session.context.search_units_placeholder"),
      "aria-label": t("session.context.search_units"),
    });
    const unitBody = h("div", { class: "sw-ctx-list" });
    const units = (ctx.S.units || []).filter((unit) => !unit.archived);
    const paintUnits = () => {
      clear(unitBody);
      const query = unitSearch.value.trim().toLowerCase();
      const rows = units.filter((unit) => !query
        || `${unit.uid} ${unit.title || ""}`.toLowerCase().includes(query)).slice(0, 24);
      if (!rows.length) {
        unitBody.appendChild(h("div", { class: "sw-ctx-empty" }, t("session.context.no_units")));
        return;
      }
      for (const unit of rows) {
        unitBody.appendChild(h("button", {
          class: "sw-ctx-option", type: "button", title: `${unit.uid} · ${unit.title || ""}`,
          onclick: () => attachContext(session, { kind: "unit", uid: unit.uid }),
        }, icon(unit.type === "task" ? "tasks" : "target", "sm"),
          h("span", { class: "sw-ctx-option-main" }, h("b", null, unit.uid), unit.title || ""),
          h("span", { class: "sw-ctx-option-meta" }, unit.type || t("session.context.unit")),
          icon("plus", "sm")));
      }
    };
    unitSearch.addEventListener("input", paintUnits);
    paintUnits();

    const fileBody = h("div", { class: "sw-ctx-list" });
    const files = [];
    for (const entry of media?.documents || []) files.push({ ...entry, kind: "file" });
    for (const entry of media?.media || []) files.push({ ...entry, kind: "media" });
    for (const entry of media?.other || []) files.push({ ...entry, kind: "file" });
    if (mediaFor === session.id) {
      if (!files.length) fileBody.appendChild(h("div", { class: "sw-ctx-empty" }, t("session.context.no_files")));
      for (const entry of files.slice(0, 24)) {
        fileBody.appendChild(h("button", {
          class: "sw-ctx-option", type: "button", title: entry.path,
          onclick: () => attachContext(session, { kind: entry.kind, path: entry.path }),
        }, icon(entry.kind === "media" ? "image" : "file", "sm"),
          h("span", { class: "sw-ctx-option-main" }, h("b", null, entry.name), entry.path),
          h("span", { class: "sw-ctx-option-meta" }, formatBytes(entry.size)),
          icon("plus", "sm")));
      }
    } else {
      fileBody.appendChild(h("div", { class: "sw-side-loading" }, h("span", { class: "spinner" }), t("session.workspace.reading_session")));
      setTimeout(() => { if (!destroyed && selectedId === session.id && railTab) loadMedia(); }, 0);
    }

    const snippet = h("textarea", { class: "textarea sw-ctx-snippet", rows: "3", placeholder: t("session.context.snippet_placeholder") });
    const snippetLabel = h("input", { class: "input sw-ctx-snippet-label", placeholder: t("session.context.snippet_label") });
    const addSnippet = () => {
      const text = snippet.value.trim();
      if (!text) { snippet.focus(); return; }
      attachContext(session, { kind: "text", text, label: snippetLabel.value.trim() });
      snippet.value = "";
      snippetLabel.value = "";
    };
    return h("div", { class: "sw-context-pop" },
      h("div", { class: "sw-context-pop-head" },
        h("b", null, t("session.context.add")),
        h("span", { class: "sw-muted" }, t("session.context.add_hint")),
        h("span", { class: "spacer" }),
        h("button", { class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("session.context.close_picker"), onclick: () => { contextPickerOpen = false; composerSignature = ""; syncComposer(); } }, icon("x", "sm"))),
      h("div", { class: "sw-context-pop-cols" },
        h("section", { class: "sw-ctx-section" },
          h("h5", null, icon("target", "sm"), t("session.context.units")),
          unitSearch, unitBody),
        h("section", { class: "sw-ctx-section" },
          h("h5", null, icon("folder", "sm"), t("session.workspace.files")),
          fileBody),
        h("section", { class: "sw-ctx-section" },
          h("h5", null, icon("edit", "sm"), t("session.context.snippet")),
          snippetLabel, snippet,
          h("button", { class: "btn sm primary", type: "button", onclick: addSnippet }, icon("plus", "sm"), t("session.context.attach_snippet")))));
  }

  // ------------------------------------------------------------- side: data
  async function loadDetail(force = false) {
    const id = selectedId;
    if (!id || detailLoading || (!force && detailFor === id)) return;
    detailLoading = true;
    if (railTab === "overview") paintSide();
    try {
      const cached = detailFor === id ? null
        : await peekCached(`/api/agent-sessions/${encodeURIComponent(id)}`).catch(() => null);
      if (cached?.session && !destroyed && selectedId === id) {
        detail = cached.session;
        if (railTab === "overview") paintSide();
      }
      const data = await api.agentSession(id, { fresh: true });
      if (destroyed || selectedId !== id) return;
      detail = data.session || null;
      detailFor = id;
    } catch {
      detail = null;
    } finally {
      detailLoading = false;
      if (!destroyed && selectedId === id && railTab === "overview") paintSide();
    }
  }

  async function loadMedia(force = false) {
    const id = selectedId;
    if (!id || mediaLoading) return;
    if (!force && mediaFor === id) return;
    mediaLoading = true;
    mediaError = "";
    if (railTab === "media" || railTab === "docs") paintSide();
    try {
      media = await api.sessionMedia(id);
      mediaFor = id;
    } catch (err) {
      media = null;
      mediaError = err.message;
      mediaFor = id;
    } finally {
      mediaLoading = false;
      if (!destroyed && selectedId === id && (railTab === "media" || railTab === "docs")) paintSide();
    }
  }

  async function loadTaskArtifacts(force = false) {
    const session = current();
    if (!session?.task_ref || taskArtifactsLoading) return;
    if (!force && taskArtifactsFor === session.task_ref) return;
    taskArtifactsLoading = true;
    taskArtifactsError = "";
    taskArtifactsFor = session.task_ref;
    if (railTab === "artifacts") paintSide();
    try {
      const data = await api.unit(session.task_ref);
      const unit = data.unit || {};
      const related = [...(unit.links_out || []), ...(unit.links_in || [])]
        .map((link) => link.target || link.source)
        .filter((target) => target && ["artifact", "resource"].includes(target.type));
      const unique = new Map(related.map((target) => [target.uid, target]));
      taskArtifacts = [...unique.values()];
    } catch (err) {
      taskArtifacts = [];
      taskArtifactsError = err.message;
    } finally {
      taskArtifactsLoading = false;
      if (!destroyed && railTab === "artifacts") paintSide();
    }
  }

  async function loadArtifacts(path = "", force = false) {
    const id = selectedId;
    if (!id || artifactState.loading) return;
    if (!force && artifactState.for === id && artifactState.path === path && artifactState.data) return;
    artifactState = {
      ...artifactState, for: id, path, loading: true, error: "", preview: null, previewLoading: false,
    };
    paintSide();
    try {
      const data = await api.sessionArtifacts(id, path);
      if (destroyed || selectedId !== id) return;
      artifactState = { ...artifactState, for: id, path: data.path || "", data, loading: false, error: "" };
    } catch (err) {
      if (selectedId !== id) return;
      artifactState = { ...artifactState, for: id, loading: false, error: err.message };
    } finally {
      if (!destroyed && selectedId === id && railTab === "artifacts") paintSide();
    }
  }

  function ensureTabData() {
    const session = current();
    if (!session) return;
    if (railTab === "overview") loadDetail();
    if (railTab === "media" || railTab === "docs") loadMedia();
    if (railTab === "artifacts") {
      loadTaskArtifacts();
      loadArtifacts(artifactState.for === session.id ? artifactState.path : "");
    }
    if ((railTab === "docs" || railTab === "artifacts") && tabState(session).active) {
      ensureActiveFile();
    }
  }

  // ------------------------------------------------------------- side: paint
  function paintSide() {
    clear(sideHead);
    clear(sideTabs);
    clear(sideBody);
    if (selectedExternal) {
      // No process to describe: who it is and how messages reach it.
      sideHead.appendChild(h("div", { class: "sw-side-title" }, h("span", { class: "sw-eyebrow" }, t("conv.external")),
        h("h3", null, external.labelOf(selectedExternal))));
      sideBody.appendChild(h("div", { class: "sw-side-empty" }, t("conv.external_hint")));
      return;
    }
    const session = current();
    if (!session) {
      sideHead.appendChild(h("div", { class: "sw-side-title" }, h("span", { class: "sw-eyebrow" }, t("session.details.title")), h("h3", null, t("session.details.none"))));
      sideBody.appendChild(h("div", { class: "sw-side-empty" }, t("session.details.none_hint")));
      return;
    }
    const descendants = sessionDescendants(sessions, session.id);
    const own = activityChips.activity;
    const counts = {
      subagents: descendants.length + own.subagents.filter((entry) => entry.source !== "session").length,
      background: own.background.length,
      media: mediaFor === session.id ? (media?.media?.length || 0) : null,
      docs: mediaFor === session.id ? (media?.documents?.length || 0) : null,
    };
    const runningCounts = {
      subagents: descendants.filter(({ session: child }) => shownStatus(child) === "running").length
        + own.subagents.filter((entry) => entry.source !== "session" && entry.status === "running").length,
      background: own.runningBackground,
    };
    sideHead.append(
      h("div", { class: "sw-side-title" },
        h("span", { class: "sw-eyebrow" }, t("session.details.title")),
        h("h3", { title: sessionTitle(session) }, sessionTitle(session))),
      h("div", { class: "sw-side-status" }, statusPill(shownStatus(session, activityOf(session))), busyNote(session, { reasonOnly: true })),
      h("button", {
        class: "icon-btn sw-mobile-btn", type: "button", title: t("session.details.close"),
        "aria-label": t("session.details.close_label"), onclick: () => closeMobilePanels(),
      }, icon("x", "sm")));
    for (const [id, labelKey, countKey] of RAIL_TABS) {
      const count = countKey ? counts[countKey] : null;
      const running = runningCounts[id] || 0;
      sideTabs.appendChild(h("button", {
        class: `sw-side-tab ${railTab === id ? "on" : ""}`.trim(), type: "button", role: "tab",
        "aria-selected": railTab === id ? "true" : "false",
        onclick: () => switchTab(id),
      },
        t(labelKey),
        running > 0 ? h("i", { class: "sa-dot running", title: t("session.activity.status_running") }) : null,
        count !== null && count !== undefined
          ? h("span", { class: `sw-tab-count ${running > 0 ? "running" : ""}`.trim() }, running > 0 ? `${running}/${count}` : count)
          : null));
    }
    if (railTab === "overview") renderOverview(session);
    else if (railTab === "subagents") renderSubagents(session, descendants);
    else if (railTab === "background") renderBackground();
    else if (railTab === "media") renderMedia(session);
    else if (railTab === "docs") renderDocs(session);
    else if (railTab === "artifacts") renderArtifacts(session);
  }

  function switchTab(tab) {
    if (railTab === tab) return;
    railTab = tab;
    S.sessionRailTab = tab;
    paintSide();
    ensureTabData();
  }

  function sideSection(title, body, action = null) {
    return h("section", { class: "sw-side-section" },
      h("div", { class: "sw-side-section-head" }, h("h4", null, title), action),
      body);
  }

  // One property row: label, value ("mono" for ids and paths, "num" for
  // counts and durations), optionally a copy button.
  function fact(label, value, mono = "", { copy = "", id = "" } = {}) {
    const text = typeof value === "string" ? value : "";
    // Sentence case for words ("Full access"), never for ids and paths.
    const shown = text && mono !== "mono" ? capFirst(text) : value;
    return h("div", { class: "sw-fact", dataset: id ? { fact: id } : undefined }, h("span", { class: "k" }, label),
      h("span", { class: `v ${mono}`.trim(), title: text.length > 24 ? text : undefined }, shown ?? "—"),
      copy ? h("button", {
        class: "icon-btn sw-fact-copy", type: "button", title: t("action.copy"), "aria-label": `${t("action.copy")} ${label}`,
        onclick: async () => {
          const ok = await copyText(copy);
          ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
        },
      }, icon("copy", "sm")) : null);
  }

  function progressStep(label, at, state) {
    return h("div", { class: `sw-progress-step ${state}`.trim() },
      h("span", { class: "sw-progress-dot" }),
      h("div", { class: "sw-progress-label" }, label,
        h("small", null, at ? fmtDateTime(at) : "—")));
  }

  function usageSection() {
    const usage = transcript?.usage, tp = currentThroughput();
    if (!usage && !tp) return sideSection(t("session.section.token_usage"), h("div", { class: "sw-side-empty" }, t("session.usage.loading")));
    if (!usage) return sideSection(t("session.section.token_usage"), h("div", { class: "sw-usage-detail" }, renderThroughputDetail(tp, { h, icon, t })));
    const totalAll = effectiveTotalTokens(usage);
    const confidence = usage.estimated
      ? t("session.usage.estimated_note")
      : t("session.usage.reported_note", { n: usage.reported_events });
    return sideSection(t("session.section.token_usage"),
      h("div", { class: "sw-usage-detail" },
        h("div", { class: "sw-facts" },
          fact(t("session.fact.total"), t("session.usage.badge", { prefix: usage.estimated ? "≈" : "", n: formatTokens(totalAll) }), "num"),
          fact(t("session.fact.input"), t("session.usage.tokens", { n: formatTokens(usage.input_tokens) }), "num"),
          fact(t("session.fact.output"), t("session.usage.tokens", { n: formatTokens(usage.output_tokens) }), "num"),
          usage.subagent_tokens ? fact(t("session.fact.subagent_tokens"), t("session.usage.tokens", { n: formatTokens(usage.subagent_tokens) }), "num") : null,
          usage.reasoning_tokens ? fact(t("session.fact.reasoning"), t("session.usage.tokens", { n: formatTokens(usage.reasoning_tokens) }), "num") : null,
          usage.cache_read_input_tokens ? fact(t("session.fact.cached_input"), t("session.usage.tokens", { n: formatTokens(usage.cache_read_input_tokens) }), "num") : null,
          fact(t("session.fact.source"), t(usage.estimated ? "session.usage.estimated" : "session.usage.reported"))),
        h("div", { class: "sw-usage-note" }, icon("info", "sm"), confidence),
        renderThroughputDetail(tp, { h, icon, t })),
      h("span", { class: `sw-usage-pill ${usage.estimated ? "estimated" : "reported"}`.trim() },
        t("session.usage.badge", { prefix: usage.estimated ? "≈" : "", n: formatTokens(totalAll) })));
  }

  function permissionHistorySection(session) {
    const entries = session.permission_history || [];
    if (!entries.length) return null;
    return sideSection(t("session.section.permission_history"), h("div", { class: "sw-perm-history" },
      entries.slice(-8).map((entry) => h("div", { class: "sw-perm-history-row" },
        h("span", { class: "sw-perm-history-turn" }, t("session.turn_n", { n: entry.turn || "?" })),
        h("span", { class: `sw-mini-tag mode ${entry.mode || ""}`.trim() }, permissionModeLabel(entry.mode)),
        h("span", { class: "sw-muted" }, entry.source || ""),
        h("span", { class: "spacer" }),
        h("span", { class: "sw-item-time" }, entry.at ? sessionTime(entry.at) : "")))));
  }

  function approvalSection(session) {
    const supported = Boolean(session.capabilities?.supports_approval);
    const items = session.approvals?.items || [];
    const pending = items.filter((item) => item.status === "pending");
    const rules = session.approvals?.rules || [];
    if (!supported && !items.length) {
      return sideSection(t("session.section.approvals"), h("div", { class: "sw-boundary" }, icon("info", "sm"),
        h("div", null, t("session.approval.unsupported_note"))));
    }
    const recent = items.slice(-6).reverse();
    return sideSection(t("session.section.approvals"), h("div", { class: "sw-approvals" },
      h("div", { class: "sw-facts" },
        fact(t("session.fact.support"), t(supported ? "session.approval.via_stdin" : "session.approval.unsupported")),
        fact(t("session.fact.protocol"), session.approvals?.protocol || "ark-permission-v1", "mono"),
        fact(t("session.fact.pending"), String(pending.length), "num"),
        fact(t("session.fact.always_rules"), String(rules.length), "num")),
      recent.length ? h("div", { class: "sw-approval-mini-list" }, recent.map((item) => h("div", {
        class: `sw-approval-mini ${item.status}`.trim(),
      },
        h("span", { class: "sw-approval-mini-label", title: approvalRequestLabel(item) },
          approvalRequestLabel(item)),
        h("span", { class: `sw-mini-tag status ${item.status}`.trim() },
          approvalStatusLabel(item))))) : h("div", { class: "sw-side-empty" },
        t("session.approval.none")),
      rules.length ? h("div", { class: "sw-approval-rules" }, rules.map((rule) => h("span", {
        class: "sw-mini-tag rule",
      }, t("session.approval.rule", { kind: rule.kind || t("session.approval.kind_tool") }) + (rule.tool ? ` · ${rule.tool}` : "")))) : null,
      h("div", { class: "sw-boundary" }, icon("info", "sm"),
        h("div", null, supported
          ? t("session.approval.supported_note")
          : t("session.approval.no_stdin_note")))));
  }

  function permissionBoundary(session) {
    const mode = sessionAccessMode(session);
    if (mode === "full_access") {
      return sideSection(t("session.section.full_access_boundary"), h("div", { class: "sw-boundary danger" }, icon("shield", "sm"),
        h("div", null, t("session.boundary.full_access"))));
    }
    if (isApprovalMode(mode)) {
      return sideSection(t("session.section.approval_boundary"), h("div", { class: "sw-boundary" }, icon("shield", "sm"),
        h("div", null,
          t("session.boundary.mode", { mode: permissionModeLabel(mode), description: permissionModeDescription(mode) }),
          " ",
          t("session.boundary.approval"))));
    }
    if (mode === "plan") {
      return sideSection(t("session.section.plan_boundary"), h("div", { class: "sw-boundary" }, icon("shield", "sm"),
        h("div", null, t("session.boundary.plan"))));
    }
    return sideSection(t("session.section.read_only_boundary"), h("div", { class: "sw-boundary" }, icon("shield", "sm"),
      h("div", null, t("session.boundary.read_only"))));
  }

  function sideChatSection(session) {
    if (!session.side_chat_of) return null;
    const parent = sessions.find((item) => item.id === session.side_chat_of);
    return sideSection(t("session.side_chat.button"), h("div", { class: "sw-side-chat" },
      h("div", { class: "sw-facts" },
        fact(t("session.fact.relation"), forkRelationLabel(session) || t("session.relation.side_chat")),
        fact(t("session.fact.parent"), session.side_chat_of, "mono")),
      parent ? h("button", {
        class: "sw-inline-action", type: "button", onclick: () => select(parent.id),
      }, icon("git", "sm"), t("session.side_chat.open_parent", { title: sessionTitle(parent) })) : null,
      h("div", { class: "sw-muted" }, t("session.side_chat.process_note"))));
  }

  function activitySection(session) {
    const items = transcriptFor === session.id ? (transcript?.items || []) : [];
    const tools = items.filter((item) => item.type === "tool");
    const summary = toolGroupSummary(tools, { sessionEnded: !isActiveSession(session), turnActive: turnRunning(session) });
    const sources = contextItemsFor(session);
    const errors = items.filter((item) => item.type === "error").length;
    const stat = (iconName, label, value) => h("div", { class: `sw-activity-stat ${value ? "" : "zero"}`.trim() },
      icon(iconName, "sm"), h("b", null, String(value)), h("span", null, capFirst(label)));
    return sideSection(t("tasks.thread.activity"), h("div", { class: "sw-activity" },
      h("div", { class: "sw-activity-stats" },
        stat("terminal", t("tasks.thread.stat_commands"), summary.counts.command),
        stat("edit", t("tasks.thread.stat_edits"), summary.edited),
        stat("search", t("tasks.thread.stat_searches"), summary.counts.search),
        stat("file", t("tasks.thread.stat_reads"), summary.counts.read),
        summary.counts.other ? stat("command", t("tasks.thread.stat_other"), summary.counts.other) : null,
        errors ? stat("info", t("tasks.thread.stat_errors"), errors) : null),
      summary.files.length ? h("div", { class: "sw-activity-files" },
        h("div", { class: "sw-activity-head" }, t("tasks.thread.edited_files")),
        summary.files.slice(0, 12).map((path) => h("div", { class: "sw-activity-file", title: path },
          icon("file", "sm"), h("span", null, tabLabel(path)), h("small", null, path)))) : null,
      h("div", { class: "sw-activity-files" },
        h("div", { class: "sw-activity-head" }, t("tasks.thread.sources")),
        sources.length
          ? sources.map((item) => h("div", { class: "sw-activity-file", title: item.label },
            icon(item.kind === "unit" ? "target" : item.kind === "media" ? "image" : item.kind === "file" ? "file" : "edit", "sm"),
            h("span", null, item.label), h("small", null, item.kind)))
          : h("div", { class: "sw-side-empty" }, t("tasks.thread.no_sources")))));
  }

  function renderOverview(session) {
    const task = tasks.find((unit) => unit.uid === session.task_ref) || null;
    const active = isActiveSession(session);
    const finished = session.ended_at || (!active && session.status !== "archived");
    const prompt = detail?.prompt || transcript?.items?.find((item) => item.role === "user")?.text || "";
    const command = detail?.command_preview || "";
    const progress = h("div", { class: "sw-progress" },
      progressStep(t("overview.created"), session.created_at, "done"),
      progressStep(t("tasks.started"), session.started_at, session.started_at ? (active ? "active" : "done") : ""),
      progressStep(t(session.status === "errored" ? "session.group.errored" : "session.progress.finished"), session.ended_at,
        session.status === "errored" ? "error" : finished ? "done" : ""));
    const taskBody = session.task_ref
      ? (task
        ? h("button", { class: "sw-task-link", type: "button", onclick: () => ctx.openUnit(task.uid) },
          h("div", { class: "sw-task-meta" },
            h("span", { class: "sw-mini-tag task" }, task.uid),
            h("span", { class: `sw-task-status ${task.status}`.trim() }, task.status)),
          h("div", { class: "sw-task-title" }, task.title))
        : h("div", { class: "sw-task-link static" }, h("span", { class: "sw-mini-tag task" }, session.task_ref),
          h("div", { class: "sw-muted" }, t("session.task_not_loaded"))))
      : h("div", { class: "sw-side-empty" }, t("tasks.no_task"));
    sideBody.append(...[
      sessionQuickToolsSection(ctx, session, sideSection),
      sessionComplianceSection(ctx, session, sideSection, (next) => { patchSessionPayload(next); refreshSessions(); }),
      activitySection(session),
      sideSection(t("type.task"), taskBody),
      sideSection(t("session.section.progress"), progress),
      sideSection(t("filters.status"), h("div", { class: "sw-facts" },
        fact(t("session.fact.status"), [statusText(shownStatus(session, activityOf(session))),
          busyNote(session, { reasonOnly: true })?.textContent].filter(Boolean).join(" · "), "", { id: "status" }),
        fact(t("session.fact.live"), liveBadge(session), "", { id: "live" }),
        fact(t("session.fact.duration"), fmtDuration(session.started_at || session.created_at, session.ended_at), "num"),
        fact(t("session.fact.last_activity"), sessionTime(session.last_activity_at)),
        fact(t("session.fact.tokens"), usageText(), "num", { id: "tokens" }),
        fact(t("session.fact.exit"), session.exit_code === null || session.exit_code === undefined ? "—" : String(session.exit_code), "num"),
        fact("stdout", t("session.lines_n", { n: session.counts?.stdout || 0 }), "num"), // i18n-ignore: stream name
        fact("stderr", t("session.lines_n", { n: session.counts?.stderr || 0 }), "num"), // i18n-ignore: stream name
        session.pid ? fact("PID", String(session.pid), "mono") : null)), // i18n-ignore: process id
      sideSection(t("type.agent"), h("div", { class: "sw-facts" },
        sessionInfoFacts(session, { t, platform: platformLabel(session), cwd: sessionCwd(session), relation: forkRelationLabel(session) })
          .map((item) => fact(item.label, item.value, item.mono ? "mono" : item.num ? "num" : "",
            { id: item.id, copy: item.copy ? String(item.value) : "" })))),
      ...pluginSessionDetailsSlots(session, ctx),
      permissionHistorySection(session),
      approvalSection(session),
      sideChatSection(session),
      session.remote_worker ? sideSection(t("session.remote_worker.title"), h("div", { class: "sw-worktree-detail" },
        h("div", { class: "sw-facts" },
          fact(t("session.remote_worker.name"), session.remote_worker.name || session.remote_worker.id || "—"),
          fact(t("session.remote_worker.os"), session.remote_worker.os || "—", "mono"),
          fact(t("session.remote_worker.id"), session.remote_worker.id || "—", "mono"),
          fact(t("session.remote_worker.mirror"), session.remote_worker.mirror_dir || "—", "mono"),
          fact(t("session.remote_worker.exec"), t(session.remote_worker.allow_exec ? "tasks.launcher.worker_exec_on" : "tasks.launcher.worker_exec_off"))),
        h("div", { class: "sw-boundary" }, icon("shield", "sm"),
          h("div", null, t("session.remote_worker.note"))),
        h("div", { class: "sw-inline-actions" },
          h("button", {
            class: "sw-inline-action", type: "button",
            onclick: async () => {
              try {
                const res = await api.syncWorker(session.remote_worker.id);
                ctx.toast(t("session.remote_worker.synced", { p: res?.pushed || 0, d: res?.deleted || 0 }), "ok");
              } catch (err) {
                ctx.toast(err.message, "err");
              }
            },
          }, icon("refresh", "sm"), t("session.remote_worker.sync_now")),
          h("button", {
            class: "sw-inline-action", type: "button",
            onclick: async () => {
              const ok = await copyText(session.remote_worker.mirror_dir || "");
              ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
            },
          }, icon("copy", "sm"), t("session.remote_worker.copy_mirror"))))) : null,
      session.worktree ? sideSection(t("session.group_by.worktree"), h("div", { class: "sw-worktree-detail" },
        h("div", { class: "sw-facts" },
          fact(t("session.fact.branch"), worktreeLabel(session) || "—", "mono"),
          fact(t("session.fact.path"), session.worktree.path || "—", "mono"),
          session.worktree.base ? fact(t("session.fact.base"), session.worktree.base, "mono") : null,
          session.worktree.head ? fact(t("session.fact.head"), session.worktree.head, "mono") : null,
          fact(t("session.fact.state"), worktreeConflict(session) ? t("session.worktree.shared")
            : session.worktree.dirty ? t("session.worktree.dirty", { n: session.worktree.dirty }) : t("session.worktree.clean")),
          session.worktree.active_count ? fact(t("session.fact.active_sessions"), String(session.worktree.active_count), "num") : null,
          session.worktree.repository?.root ? fact(t("session.fact.repository"), session.worktree.repository.root, "mono") : null),
        worktreeConflict(session)
          ? h("div", { class: "sw-boundary danger" }, icon("alert", "sm"),
            h("div", null, t("session.worktree.conflict_note")))
          : h("div", { class: "sw-boundary" }, icon("shield", "sm"),
            h("div", null, t("session.worktree.linked_note"))),
        h("button", {
          class: "sw-inline-action", type: "button",
          onclick: async () => {
            const ok = await copyText(session.worktree.path || "");
            ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
          },
        }, icon("copy", "sm"), t("session.worktree.copy_path")))) : null,
      usageSection(),
      sideSection(t("tasks.thread.initial_prompt"),
        detailLoading && !detail
          ? h("div", { class: "sw-side-empty" }, t("session.details.loading"))
          : prompt
            ? h("details", { class: "sw-prompt" },
              h("summary", null, t("session.prompt.show")),
              h("pre", { class: "sw-prompt-pre" }, prompt))
            : h("div", { class: "sw-side-empty" }, t("session.prompt.none")),
        prompt ? h("button", {
          class: "sw-inline-action", type: "button",
          onclick: async () => {
            const ok = await copyText(prompt);
            ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
          },
        }, icon("copy", "sm"), t("action.copy")) : null),
      command ? sideSection(t("settings.command"), h("pre", { class: "sw-prompt-pre" }, command)) : null,
      permissionBoundary(session),
      sideSection(t("tasks.session_context"), readOnlyContext(session)),
    ].filter(Boolean));
  }

  function readOnlyContext(session) {
    const apiBase = session.context?.api?.base || "/api/task-agent/v1";
    const absoluteBase = /^https?:/i.test(apiBase) ? apiBase : `${location.origin}${apiBase}`;
    const endpoints = h("div", { class: "sw-endpoints" },
      ["/context", "/project", "/units", "/links", "/snapshot", "/session"].map((path) =>
        h("div", { class: "sw-endpoint" },
          h("span", { class: "m" }, "GET"), // i18n-ignore: HTTP method
          h("code", null, `/api/task-agent/v1${path}`))));
    const tokenHost = h("div", { class: "sw-token" },
      revealedToken
        ? h("code", null, revealedToken)
        : h("span", { class: "sw-muted" }, t("session.token.hidden")));
    return h("details", {
      class: "sw-context",
      open: contextOpen || Boolean(revealedToken),
      ontoggle: (event) => { contextOpen = event.target.open; },
    },
      h("summary", null, icon("shield", "sm"), t("session.token.context_summary")),
      h("div", { class: "sw-context-body" },
        h("div", { class: "sw-facts" },
          fact(t("session.fact.api"), absoluteBase, "mono"),
          fact(t("session.fact.snapshot"), "workspace/ark-context.json", "mono"),
          fact(t("session.fact.contract"), "workspace/ARK-TASK.md", "mono")),
        endpoints,
        h("div", { class: "sw-token-row" },
          h("span", { class: "sw-eyebrow" }, t("session.token.read_token")),
          h("button", {
            class: "sw-inline-action", type: "button",
            onclick: async () => {
              try {
                const token = detail?.read_token || (await api.agentSession(session.id)).session?.read_token || "";
                revealedToken = token;
                paintSide();
              } catch (err) { ctx.toast(err.message, "err"); }
            },
          }, icon("shield", "sm"), revealedToken ? t("action.refresh") : t("session.token.reveal")),
          revealedToken ? h("button", {
            class: "sw-inline-action", type: "button",
            onclick: async () => {
              const ok = await copyText(revealedToken);
              ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
            },
          }, icon("copy", "sm"), t("action.copy")) : null),
        tokenHost));
  }

  function renderSubagents(session, descendants) {
    const ancestors = sessionAncestors(sessions, session.id);
    if (ancestors.length) {
      sideBody.appendChild(sideSection(t("session.section.parent_chain"), h("div", { class: "sw-breadcrumb" },
        ancestors.map((parent, index) => h("button", {
          class: "sw-breadcrumb-item", type: "button", onclick: () => select(parent.id),
        }, index ? icon("chevronRight", "sm") : null, sessionTitle(parent))))));
    }
    // Sub-agents the agent started itself (from its stream); background
    // tasks have their own tab.
    const own = activityList(activityChips.activity, "subagent").filter((entry) => entry.source !== "session");
    if (own.length) {
      sideBody.appendChild(sideSection(t("session.activity.from_stream", { n: own.length }),
        h("div", { class: "sa-side-list" }, own.map((entry) => activityRow(entry, {
          onOpenItem: revealThreadItem, onOpenSession: select, onOpenAgent: (item) => openAgent(item.itemId, item.label),
        })))));
    }
    const tree = h("div", { class: "sw-subagent-tree" });
    if (!descendants.length) {
      tree.appendChild(h("div", { class: "sw-side-empty" },
        t(own.length ? "session.subagents.empty_sessions" : "session.subagents.empty")));
    } else {
      for (const { session: child, depth } of descendants) {
        tree.appendChild(h("button", {
          class: `sw-subagent ${child.id === selectedId ? "on" : ""}`.trim(), type: "button",
          style: { paddingLeft: `${8 + (depth - 1) * 13}px` },
          onclick: () => select(child.id),
        },
          statusDot(shownStatus(child)),
          h("span", { class: "sw-subagent-title" }, sessionTitle(child)),
          h("span", { class: "sw-subagent-meta" }, platformLabel(child),
            child.model ? ` · ${child.model}` : "",
            ` · ${sessionTime(child.last_activity_at)}`),
          h("span", { class: `sw-subagent-state ${child.status}`.trim() }, statusText(child.status))));
      }
    }
    sideBody.append(
      sideSection(t("session.subagents.title", { n: descendants.length }), tree,
        h("button", { class: "btn sm ghost", onclick: () => onLaunch({ parent: session }) },
          icon("plus", "sm"), t("session.subagents.add"))));
  }

  function renderBackground() {
    const rows = activityList(activityChips.activity, "background");
    sideBody.appendChild(sideSection(t("session.activity.background_title"),
      rows.length
        ? h("div", { class: "sa-side-list" }, rows.map((entry) => activityRow(entry, { onOpenItem: revealThreadItem })))
        : h("div", { class: "sw-side-empty" }, t("session.activity.background_empty"))));
  }

  function renderMedia(session) {
    if (mediaFor !== session.id) {
      sideBody.appendChild(h("div", { class: "sw-side-loading" }, h("span", { class: "spinner" }), t("session.workspace.scanning")));
      setTimeout(() => { if (!destroyed && selectedId === session.id && railTab === "media") loadMedia(); }, 0);
      return;
    }
    if (mediaError) {
      sideBody.appendChild(h("div", { class: "sw-side-error" }, icon("alert", "sm"), mediaError));
      return;
    }
    const items = media?.media || [];
    sideBody.appendChild(sideSection(t("session.media.title", { n: items.length }),
      items.length ? h("div", { class: "sw-media-grid" }, items.map((entry) => mediaCard(entry)))
        : h("div", { class: "sw-side-empty" }, t("session.media.empty")),
      h("button", { class: "sw-inline-action", type: "button", onclick: () => loadMedia(true) },
        icon("refresh", "sm"), t("session.workspace.rescan"))));
    if (media?.truncated) {
      sideBody.appendChild(h("div", { class: "sw-muted" }, t("session.workspace.truncated")));
    }
  }

  function mediaCard(entry) {
    const kind = mediaKind(entry.path, entry.mime);
    const url = api.sessionArtifactUrl(selectedId, entry.path, true);
    const open = () => openMediaPreview(entry);
    return h("article", { class: `sw-media-card ${kind}`.trim() },
      h("button", { class: "sw-media-preview", type: "button", onclick: open, title: entry.path },
        kind === "image" ? h("img", { src: url, alt: entry.name, loading: "lazy" })
          : kind === "video" ? h("video", { src: url, muted: true, playsinline: true, preload: "metadata" })
            : kind === "audio" ? h("div", { class: "sw-audio-art" }, icon("send", "lg"))
              : h("div", { class: "sw-media-file" }, icon("file", "lg"))),
      h("div", { class: "sw-media-cap" },
        h("span", { class: "sw-media-name", title: entry.path }, entry.name),
        h("span", { class: "sw-media-size" }, formatBytes(entry.size))),
      h("div", { class: "sw-media-actions" },
        h("button", { class: "sw-inline-action", type: "button", onclick: open }, t("action.preview")),
        h("a", { class: "sw-inline-action", href: url, download: entry.name }, t("action.download")),
        h("button", { class: "sw-inline-action", type: "button", onclick: () => saveDownloadAs(url, { filename: entry.name }) }, t("download.save_as"))));
  }

  function openMediaPreview(entry) {
    const kind = mediaKind(entry.path, entry.mime);
    const url = api.sessionArtifactUrl(selectedId, entry.path, true);
    if (kind === "image") { openImageLightbox(url, entry.name, selectedId, entry.path, formatBytes(entry.size)); return; }
    if (kind === "pdf") {
      const inlineUrl = api.sessionArtifactUrl(selectedId, entry.path, true, { inline: true });
      openMediaLightbox({
        items: [{ kind: "pdf", url: inlineUrl, raw_url: inlineUrl, filename: entry.name, caption: entry.name, mime: entry.mime || "application/pdf" }],
        index: 0, title: entry.name, srcOf: (m) => m.url, onOpen: () => window.open(inlineUrl, "_blank", "noopener"),
      });
      return;
    }
    const overlayRoot = document.getElementById("overlay-root") || document.body;
    let closed = false;
    const close = () => { if (closed) return; closed = true; overlay.remove(); document.removeEventListener("keydown", onKey); };
    const onKey = (event) => { if (event.key === "Escape") close(); };
    const body = kind === "video"
      ? h("video", { class: "sw-lightbox-media", src: url, controls: true, autoplay: true })
      : h("audio", { class: "sw-lightbox-audio", src: url, controls: true, autoplay: true });
    const overlay = h("div", { class: "sw-lightbox", onclick: (event) => { if (event.target === overlay) close(); } },
      h("div", { class: "sw-lightbox-box" },
        h("div", { class: "sw-lightbox-head" },
          h("span", { class: "sw-lightbox-name", title: entry.path }, entry.name),
          h("span", { class: "sw-lightbox-size" }, formatBytes(entry.size)),
          h("span", { class: "spacer" }),
          h("button", { class: "btn sm ghost", type: "button", onclick: () => saveDownload(url, { filename: entry.name }) }, icon("download", "sm"), t("action.download")),
          h("button", { class: "btn sm ghost", type: "button", onclick: () => saveDownloadAs(url, { filename: entry.name }) }, icon("save", "sm"), t("download.save_as")),
          h("button", { class: "btn sm ghost", type: "button", onclick: () => api.openExternal({ session: selectedId, path: entry.path }).then(() => ctx.toast(t("toast.opened"), "ok")).catch((err) => ctx.toast(err.message, "err")) }, icon("external", "sm"), t("action.open_external")),
          h("button", { class: "icon-btn", type: "button", title: t("action.close"), onclick: close }, icon("x", "sm"))),
        body));
    overlayRoot.appendChild(overlay);
    document.addEventListener("keydown", onKey);
  }

  function openImageLightbox(src, name, sessionId, path = "", meta = "") {
    const actions = [];
    if (path && sessionId) {
      const artifactUrl = api.sessionArtifactUrl(sessionId, path, true);
      actions.push(h("a", {
        class: "btn sm ghost", href: artifactUrl, download: true,
      }, icon("download", "sm"), t("action.download")));
      actions.push(h("button", {
        class: "btn sm ghost", type: "button",
        onclick: () => saveDownloadAs(artifactUrl, { filename: name || path.split("/").pop() || "" }),
      }, icon("save", "sm"), t("download.save_as")));
      actions.push(h("button", {
        class: "btn sm ghost", type: "button",
        onclick: () => api.openExternal({ session: sessionId, path })
          .then(() => ctx.toast(t("toast.opened"), "ok"))
          .catch((err) => ctx.toast(err.message, "err")),
      }, icon("external", "sm"), t("action.open_external")));
    }
    openSharedLightbox({ src, alt: name, title: name, meta, actions, className: "sw-image-lightbox" });
  }

  function openThreadImage(img) {
    const src = img.currentSrc || img.src;
    if (!src) return;
    openImageLightbox(src, img.alt || tabLabel(src), selectedId, img.dataset.path || "");
  }
  function fileCacheFor(session, path) {
    return fileCache.get(cacheFileKey(session, path));
  }

  function ensureFile(session, path, force = false) {
    const key = cacheFileKey(session, path);
    const existing = fileCache.get(key);
    if (!force && existing && (existing.loading || existing.data || existing.error)) return;
    const kind = fileViewKind(path);
    fileCache.set(key, { loading: true, error: "", data: null, kind });
    paintSide();
    if (kind === "image" || kind === "video" || kind === "audio" || kind === "pdf") {
      fileCache.set(key, {
        loading: false, error: "", kind,
        data: { media: true, path, name: tabLabel(path) },
      });
      if (!destroyed && selectedId === session.id) paintSide();
      return;
    }
    api.sessionArtifactRead(session.id, path).then((data) => {
      if (destroyed) return;
      fileCache.set(key, { loading: false, error: "", kind, data });
      if (selectedId === session.id) paintSide();
    }).catch((err) => {
      if (destroyed) return;
      fileCache.set(key, { loading: false, error: err.message, kind, data: null });
      if (selectedId === session.id) paintSide();
    });
  }

  function ensureActiveFile() {
    const session = current();
    if (!session) return;
    const state = tabState(session);
    if (state.active) ensureFile(session, state.active);
  }

  function openWorkspaceFile(session, entryOrPath) {
    const path = typeof entryOrPath === "string" ? entryOrPath : entryOrPath?.path;
    if (!path) return;
    setTabState(session, openFileTab(tabState(session), path));
    paintSide();
    ensureFile(session, path);
  }

  function closeWorkspaceFile(session, path) {
    const state = closeFileTab(tabState(session), path);
    setTabState(session, state);
    paintSide();
    if (state.active) ensureFile(session, state.active);
  }

  function activateWorkspaceFile(session, path) {
    const state = activateFileTab(tabState(session), path);
    setTabState(session, state);
    paintSide();
    ensureFile(session, path);
  }

  function fileTabsStrip(session) {
    const state = tabState(session);
    if (!state.tabs.length) return null;
    const strip = h("div", { class: "sw-file-tabs", role: "tablist", "aria-label": t("session.files.open_tabs") },
      state.tabs.map((path) => {
        const viewKind = fileViewKind(path);
        return h("div", { class: `sw-file-tab-wrap ${path === state.active ? "on" : ""}`.trim() },
          h("button", {
            class: "sw-file-tab", type: "button", role: "tab",
            "aria-selected": path === state.active ? "true" : "false",
            title: path, onclick: () => activateWorkspaceFile(session, path),
          },
            icon(viewKind === "markdown" ? "book" : viewKind === "code" ? "file" : viewKind === "image" ? "image" : "file", "sm"),
            h("span", { class: "sw-file-tab-label" }, tabLabel(path))),
          h("button", {
            class: "sw-file-tab-close", type: "button",
            title: t("session.files.close", { name: tabLabel(path) }), "aria-label": t("session.files.close", { name: tabLabel(path) }),
            onclick: (event) => { event.stopPropagation(); closeWorkspaceFile(session, path); },
          }, "×"));
      }),
      h("button", {
        class: "sw-file-tab-clear", type: "button", title: t("session.files.close_all"),
        "aria-label": t("session.files.close_all"),
        onclick: () => { setTabState(session, { tabs: [], active: "" }); paintSide(); },
      }, icon("x", "sm")));
    return h("div", { class: "sw-file-tabs-wrap" }, strip,
      h("span", { class: "sw-file-tabs-meta" }, t("session.files.open_count", { n: state.tabs.length })));
  }

  function renderFileView(session) {
    const state = tabState(session);
    if (!state.active) return null;
    const path = state.active;
    const cache = fileCacheFor(session, path);
    const viewKind = cache?.kind || fileViewKind(path);
    const modeKey = `${session.id}\u0000${path}`;
    const mode = fileModes.get(modeKey) || "rendered";
    const data = cache?.data;
    const head = h("div", { class: "sw-file-head" },
      h("span", { class: `sw-file-kind ${viewKind}`.trim() },
        icon(viewKind === "markdown" ? "book" : viewKind === "code" ? "command" : "file", "sm"),
        viewKind === "code" ? (data?.language || fileLanguage(path) || "code") : viewKind),
      h("span", { class: "sw-file-path", title: path }, path),
      h("span", { class: "spacer" }));
    if (data?.content !== undefined) {
      head.appendChild(h("span", { class: "sw-file-size" },
        `${formatBytes(data.size || String(data.content).length)} · ${t("session.lines_n", { n: data.lines || 0 })}`));
      if (viewKind === "markdown") {
        head.appendChild(h("button", {
          class: "sw-inline-action", type: "button",
          onclick: () => {
            fileModes.set(modeKey, mode === "rendered" ? "source" : "rendered");
            paintSide();
          },
        }, icon("edit", "sm"), t(mode === "rendered" ? "editor.source" : "editor.rendered")));
      }
      head.appendChild(h("button", {
        class: "sw-inline-action", type: "button",
        onclick: async () => {
          const ok = await copyText(data.content);
          ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
        },
      }, icon("copy", "sm"), t("action.copy")));
    }
    head.appendChild(h("a", {
      class: "sw-inline-action", href: api.sessionArtifactUrl(session.id, path, true), download: true,
    }, icon("download", "sm"), t("action.download")));
    head.appendChild(h("button", {
      class: "sw-inline-action", type: "button",
      onclick: () => openArtifactExternal({ path, name: tabLabel(path) }),
    }, icon("external", "sm"), t("action.open")));

    let body = null;
    if (!cache || cache.loading) {
      body = h("div", { class: "sw-file-loading" }, h("span", { class: "spinner" }), t("session.files.loading"));
    } else if (cache.error) {
      body = h("div", { class: "sw-side-error" }, icon("alert", "sm"),
        h("div", null, cache.error,
          h("button", { class: "btn sm", type: "button", onclick: () => ensureFile(session, path, true) },
            icon("refresh", "sm"), t("action.retry"))));
    } else if (viewKind === "image") {
      const url = api.sessionArtifactUrl(session.id, path, true);
      body = h("figure", { class: "sw-file-figure" },
        h("img", {
          class: "sw-file-image", src: url, alt: tabLabel(path), loading: "lazy",
        }),
        h("figcaption", null, tabLabel(path)));
    } else if (viewKind === "video") {
      body = h("video", {
        class: "sw-file-video", src: api.sessionArtifactUrl(session.id, path, true),
        controls: true, playsinline: true, preload: "metadata",
      });
      tryAutoplayVideo(body);
    } else if (viewKind === "audio") {
      body = h("audio", {
        class: "sw-file-audio", src: api.sessionArtifactUrl(session.id, path, true), controls: true,
      });
    } else if (viewKind === "pdf") {
      body = h("div", { class: "sw-file-pdf" }, icon("file", "lg"), h("b", null, tabLabel(path)),
        h("span", null, t("session.files.pdf_hint")),
        h("button", { class: "btn sm primary", type: "button", onclick: () => openMediaPreview({ path, name: tabLabel(path), mime: "application/pdf" }) }, icon("eye", "sm"), t("action.preview")));
    } else if (data?.content !== undefined) {
      if (viewKind === "markdown" && mode === "rendered") {
        body = h("div", { class: "sw-file-rich rich-wrap" }, richText(data.content));
      } else {
        const language = data.language || fileLanguage(path);
        body = h("div", { class: "sw-file-code" },
          h("div", { class: "sw-file-code-head" },
            h("span", { class: "code-lang" }, language || "text"), // i18n-ignore: language id
            h("span", { class: "sw-muted" }, t("session.lines_n", { n: data.lines || 0 })),
            h("span", { class: "spacer" }),
            h("button", {
              class: "sw-inline-action", type: "button",
              onclick: async () => {
                const ok = await copyText(data.content);
                ctx.toast(ok ? t("action.copied") : t("action.copy"), ok ? "ok" : "err");
              },
            }, icon("copy", "sm"), t("action.copy"))),
          h("pre", { class: "sw-file-pre" },
            h("code", { class: language ? `language-${language}` : "" },
              highlightCode(data.content, language))));
      }
    } else {
      body = h("div", { class: "sw-side-empty" }, t("session.files.no_preview"));
    }
    return h("section", { class: "sw-file-view" }, head, body);
  }

  function renderDocs(session) {
    const strip = fileTabsStrip(session);
    if (strip) sideBody.append(strip, renderFileView(session));
    if (mediaFor !== session.id) {
      sideBody.appendChild(h("div", { class: "sw-side-loading" }, h("span", { class: "spinner" }), t("session.workspace.scanning")));
      setTimeout(() => { if (!destroyed && selectedId === session.id && railTab === "docs") loadMedia(); }, 0);
      return;
    }
    if (mediaError) {
      sideBody.appendChild(h("div", { class: "sw-side-error" }, icon("alert", "sm"), mediaError));
      return;
    }
    const docs = media?.documents || [];
    sideBody.appendChild(sideSection(t("session.docs.title", { n: docs.length }),
      docs.length ? h("div", { class: "sw-doc-list" }, docs.map((entry) => h("div", {
        class: `sw-doc-row-wrap ${tabState(session).active === entry.path ? "on" : ""}`.trim(),
      },
        h("button", {
          class: "sw-doc-row", type: "button", onclick: () => openWorkspaceFile(session, entry),
        },
          icon(entry.kind === "pdf" ? "file" : /\.(md|markdown|mdx)$/i.test(entry.path) ? "book" : "file", "sm"),
          h("span", { class: "sw-doc-row-name", title: entry.path }, entry.name),
          h("span", { class: "sw-doc-row-meta" }, formatBytes(entry.size)),
          icon("chevronRight", "sm")))))
        : h("div", { class: "sw-side-empty" }, t("session.docs.empty")),
      h("button", { class: "sw-inline-action", type: "button", onclick: () => loadMedia(true) },
        icon("refresh", "sm"), t("session.workspace.rescan"))));
  }

  function renderArtifacts(session) {
    const strip = fileTabsStrip(session);
    if (strip) sideBody.append(strip, renderFileView(session));
    const taskSection = h("div", { class: "sw-task-artifacts" });
    if (!session.task_ref) {
      taskSection.appendChild(h("div", { class: "sw-side-empty" }, t("session.artifacts.no_task")));
    } else if (taskArtifactsLoading && !taskArtifacts) {
      taskSection.appendChild(h("div", { class: "sw-side-loading" }, h("span", { class: "spinner" }), t("session.artifacts.loading")));
      setTimeout(() => { if (!destroyed && selectedId === session.id && railTab === "artifacts") loadTaskArtifacts(); }, 0);
    } else if (taskArtifactsError) {
      taskSection.appendChild(h("div", { class: "sw-side-error" }, icon("alert", "sm"), taskArtifactsError));
    } else if (!taskArtifacts?.length) {
      taskSection.appendChild(h("div", { class: "sw-side-empty" }, t("session.artifacts.empty")));
    } else {
      for (const unit of taskArtifacts) {
        taskSection.appendChild(h("button", {
          class: "sw-artifact-link", type: "button", onclick: () => ctx.openUnit(unit.uid),
        }, icon(unit.type === "resource" ? "database" : "file", "sm"),
          h("span", { class: "sw-artifact-link-title" }, `${unit.uid} · ${unit.title}`),
          icon("chevronRight", "sm")));
      }
    }
    sideBody.appendChild(sideSection(t("session.section.task_artifacts"), taskSection,
      session.task_ref ? h("button", { class: "sw-inline-action", type: "button", onclick: () => loadTaskArtifacts(true) },
        icon("refresh", "sm"), t("action.refresh")) : null));

    const browse = h("div", { class: "sw-artifact-browse" });
    if (artifactState.for !== session.id) {
      browse.appendChild(h("div", { class: "sw-side-loading" }, h("span", { class: "spinner" }), t("session.workspace.reading")));
      setTimeout(() => { if (!destroyed && selectedId === session.id && railTab === "artifacts") loadArtifacts(""); }, 0);
    } else if (artifactState.loading) {
      browse.appendChild(h("div", { class: "sw-side-loading" }, h("span", { class: "spinner" }), t("session.workspace.reading")));
    } else {
      browse.appendChild(renderArtifactCrumb());
      if (artifactState.error) {
        browse.appendChild(h("div", { class: "sw-side-error" }, icon("alert", "sm"), artifactState.error));
      } else if (!artifactState.data?.entries?.length) {
        browse.appendChild(h("div", { class: "sw-side-empty" }, t("tasks.artifacts_empty")));
      } else {
        const list = h("div", { class: "sw-artifact-list" });
        for (const entry of artifactState.data.entries) {
          list.appendChild(h("div", { class: "sw-artifact-row-wrap" },
            h("button", {
              class: `sw-artifact-row ${entry.type}`.trim(), type: "button",
              onclick: () => entry.type === "dir" ? loadArtifacts(entry.path, true) : openWorkspaceFile(session, entry),
            },
              icon(entry.type === "dir" ? "folder" : "file", "sm"),
              h("span", { class: "sw-artifact-name" }, entry.name),
              h("span", { class: "sw-artifact-size" }, entry.type === "dir" ? "" : formatBytes(entry.size))),
            entry.type === "file" ? h("button", {
              class: "sw-artifact-open", type: "button", title: t("tasks.artifact_open_external"),
              onclick: () => openArtifactExternal(entry),
            }, icon("external", "sm")) : null));
        }
        browse.appendChild(list);
      }
    }
    sideBody.appendChild(sideSection(t("session.workspace.files"), browse,
      h("button", { class: "sw-inline-action", type: "button", onclick: () => loadArtifacts(artifactState.path, true) },
        icon("refresh", "sm"), t("tasks.artifact_refresh"))));
  }

  function renderArtifactCrumb() {
    const crumb = h("div", { class: "sw-artifact-crumb" });
    crumb.appendChild(h("button", { class: "sw-crumb", type: "button", onclick: () => loadArtifacts("", true) },
      icon("folder", "sm"), t("tasks.artifacts_root")));
    const parts = artifactState.path ? artifactState.path.split("/") : [];
    let prefix = "";
    parts.forEach((part, index) => {
      prefix = prefix ? `${prefix}/${part}` : part;
      const target = prefix;
      crumb.appendChild(h("span", { class: "sw-crumb-sep" }, "/"));
      crumb.appendChild(h("button", {
        class: `sw-crumb ${index === parts.length - 1 ? "on" : ""}`.trim(), type: "button",
        onclick: () => loadArtifacts(target, true),
      }, part));
    });
    return crumb;
  }

  async function openArtifactExternal(entry) {
    try {
      await api.openExternal({ session: selectedId, path: entry.path });
      ctx.toast(t("toast.opened"), "ok");
    } catch (err) { ctx.toast(err.message, "err"); }
  }

  // Context attached from the Sessions sidebar shows in this composer too.
  const stopContextWatch = sessionStream.subscribeContext((id) => {
    if (destroyed || !wrap.isConnected) { stopContextWatch(); return; }
    if (id !== selectedId) return;
    composerSignature = "";
    syncComposer();
  });

  // ------------------------------------------------------------------ boot
  ctx.runsHandoff = handoffOpened; S.selectedSessionId = selectedId || null;
  lastSessionSignature = sessionSignature(sessions);
  transcriptLoading = Boolean(selectedId);
  paintAll();
  ctx.updateTopbar?.();
  requestAnimationFrame(() => {
    if (!selectedId) return;
    loadTranscript(true);
    loadDetail();
    ensureTabData();
    applyPendingFile();
  });
  loadPresets();
  external.refreshList(true);
  if (selectedExternal) {
    const unit = S.pendingConversationUnit || "";
    S.pendingConversationUnit = "";
    selectExternal(selectedExternal, { unit });
  }

  return {
    el: wrap,
    applySessions,
    refreshSessions,
    setStoredContexts,
    select,
    selectExternal,
    destroy() {
      if (destroyed) return;
      destroyed = true; if (ctx.runsHandoff === handoffOpened) ctx.runsHandoff = null;
      clearInterval(externalTimer);
      external.destroy();
      jumpPill.destroy();
      activityChips.destroy();
      viewSession(ctx, "");
      window.removeEventListener("popstate", onHistory);
      window.removeEventListener(SESSION_NOTICES, onNotices);
      stopLiveTimer();
      stopContextWatch();
      stopPresetWatch();
      stopChoicesWatch();
      stopDraftWatch();
      for (const off of follows.values()) off();
      follows.clear();
    },
    get selectedId() { return selectedId; },
  };
}
