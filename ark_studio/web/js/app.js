// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
import {
  api, projectApi, exportUrl, getMobileToken, setMobileToken, clearMobileToken, setTabProject, tabProjectId, setPairedDevice,
  configureClientCache, clearClientData, clientCache, prefetchUnits, prefetchRoute, qs,
  startEarlyGet, adoptBootRequests, prefetchProject, dropProjectPrefetch, checkConnectivity, syncState,
} from "./api.js";
import { homeIsBoard } from "./home-flags.js";
import { rememberRouteSubtab, savedWorkspaceSubtab, rememberMapView, recallMapView } from "./workspace-subtab-cache.js";
import { WORKSPACES, WORKSPACE_TABS, workspaceForTab, EXECUTE_VIEWS, EXECUTE_VIEW_ALIASES } from "./workspace-routes.js";
import "./mention-picker.js"; // @ member picker in comment, reply and note boxes
import "./prompt-picker.js"; // / prompt picker in session composers (sidebar + main)
import { liveSync } from "./live-sync.js";
import { loadPresence, setPresenceEnabled } from "./presence.js";
import { installSyncStatus, markFirstRender } from "./sync-status.js";
import { installSyncNow, requestSync, syncTopButton } from "./sync-now.js";
import { installPullToSync } from "./pull-to-sync.js";
import { cacheRoute, prefetchPlan, slowConnection } from "./client-cache-model.js";
import { UNIT_SAVED_EVENT, offerReviewNote, syncUnitLocally } from "./unit-edit.js";
import { S, setTab, persistFilters, resetFilters, saveFiltersAsDefault, clearFilterDefault, setLanguage, toggleTheme, activeFilterCount, filtersActive, filtersToParams, baseTypes, routeKey, PLAN_SUBS, emptyFilters, toggleTypeFilter, toggleStatusFilter, toggleImportanceFilter, RECENT_DAYS, minLinksValue, TIME_MODES, activityFilterOn, activityMinValue } from "./state.js";
import { applyEffectiveStyle, initStyleSystem, isStylePreviewLocked } from "./style-system.js";
import { appearanceOverrides, resolveAppearance, APPEARANCE_CHANGED } from "./appearance-overrides.js";
import { t, getLang } from "./i18n.js";
import { h, clear, copyText, fmtDate, relativeTime, typeColor, typeBadge, slug, registerImageLightboxLoader } from "./dom.js";
import { fileUrlToPath, isLoopbackHost, isLikelyLocalPath, localOpenRoute, taskPathsFor } from "./rich-model.js";
import { desktopDeviceId } from "./location-size.js";
import { installArkLinks, openSessionContextFromUrl, setArkLinkHosts } from "./ark-links.js";
import { exportFileName, installDownloadLinks, saveDownload, saveDownloadAs, setDownloadText } from "./download-link.js";
import { installMediaFallback } from "./media-fallback.js";
import { icon } from "./icons.js"; import { registerAssistantOpener } from "./concept-help.js";
import {
  MOBILE_PRIMARY_TABS, MOBILE_SECONDARY_TABS, parsePairHash,
} from "./mobile-core.js";
import {
  initPwa, renderPairGate, promptInstall, pwaSnapshot, syncThemeColor, watchKeyboard, confirmCodeOverlay,
} from "./mobile-ui.js";
import {
  toast, openModal, openProjectModal, openCreateUnit, openImportModal, openAssistant, openLinkModal, openDispatchModal,
  openExtractModal, openRelationModal, renderFilterRail, closeOverlay, viewToggle, confirmDialog, actorLabel,
} from "./components.js";
import { openInspector, closeInspector, showInspectorPlaceholder } from "./inspector.js";
import { openMultiInspector, multiInspectorWanted } from "./inspector-multi.js";
import { renderOverview, refreshHomeSummary } from "./views/overview.js";
import {
  hasMountedSimpleFeed,
  hasMountedReadingOrWaterfallFeed,
  reloadMountedSimpleFeeds,
  notifyMountedSimpleFeedsRemote,
  clearSimpleFeedViewStates,
} from "./views/simple-home.js";
import { saveFiltersAsTopic, openNewTopic } from "./topic-actions.js";
import { topicsExplorer } from "./topic-explorer.js";
import { mapScopeToTopicRef, topicRefToMapScope } from "./map-scope-ui.js";
import { ruleFromFilters } from "./topic-model.js";
// Research, Map and the Editor load on demand (first visit elsewhere does not
// download them; idle prefetch fetches them after the first screen).
import { renderEditor, editorExplorerVisible, setExplorerVisible, EXPLORER_CHANGED, editorKeyDown, openInEditor, editorHasDirty, focusQuickOpen, loadEditor,
  revealActiveFile, editorAutoReveal, setEditorAutoReveal, editorPaletteCommands,
  workspaceFilesChanged, focusEditorSearch } from "./editor-entry.js";
import { keyFromRoute } from "./editor-model.js";
import { assignedCount, assignedEntries, needsCount, unreadReplies, unseenCount } from "./needs-model.js";
import { installUnitContextMenu, openUnitInEditor } from "./unit-menu.js"; import { unitShareMenuItem } from "./unit-share-ui.js";
import { projectMoveCommands } from "./project-move.js";
import { focusLocated, isLocateShortcut, setLocateContext, syncRevealNotice } from "./locate-map.js";
import { revealList } from "./locate-map-model.js";
import { applyRailGroup } from "./filter-group-model.js";
import {
  setActiveGraphPhysics, setActiveGraphArrows, setMindNodeStore,
  graphCameraEntries, seedGraphCameras, clearGraphMemoryCache, clearSavedGraphMemory,
} from "./graph.js";
import {
  createProjectStateStore, restorePlan, restorableRoute, sessionPatch, scrollSelector, projectCameras,
} from "./project-state-model.js";
import { desktopHub } from "./desktop-hub-model.js";
import { otherProjectsNew, withReviewBadge, withSessionUnread, mergeProjectSummary } from "./project-picker-model.js";
import { NEEDS_CHANGED, REVIEW_SEEN, refreshAssigned, refreshReplies, refreshNeedsNew, needsPaletteCommands, needsNewKeys } from "./needs-ui.js";
import { boardButton } from "./board-ui.js";
import { SESSION_NOTICES, refreshSessionNotices, sessionNotices, startSessionNotices } from "./session-notices.js";
import { agentQuestions, watchAgentQuestions } from "./agent-questions-ui.js";
import { noticeBubble } from "./session-notices-model.js";
import { getMindSettings, setActiveGraphDisplay } from "./mind-settings.js";
import { setMarkerGroups } from "./markers.js";
import { createMindNodeStore } from "./mind-node-state.js";
import { GraphFilterIndex, linkCounts } from "./graph-filter.js";
import { activitySettings, loadActivityData } from "./activity-data.js";
import { activityAgeDays, activityScores, currentActivity } from "./graph-activity-model.js";
import { mountGuidance } from "./guidance.js";
import { clearOnboardingTokenCache } from "./views/agent-tokens.js";
import { currentOnboardingFlow, renderOnboardingWalkthrough, restartOnboardingWalkthrough, setOnboardingLockAttr, setDemoPreviewAttr } from "./views/onboarding-walkthrough.js";
import { saveOnboardingRecord, isAllowedInDemoPreview } from "./onboarding-flow-model.js";
import { demoPreviewBanner, demoPreviewTopbarPill, isDemoPreviewActive, guardDemoPreview } from "./demo-preview-guard.js";
import { startReloadGuard, safeUrl, reopenTarget } from "./reload-guard.js";
import { getShortcut, formatShortcut, shortcutMatches, shortcutLabel, SHORTCUTS_CHANGED } from "./shortcuts.js";
import { applyLayoutPrefs, mountSessionDock, focusSessionDock, relocalizeSessionDock, toggleSessionDock, clearAssistantHistory } from "./session-dock.js";
import {
  initWorkbench, viewHost, shellActive, render as renderWorkbench, toggleWorkbenchContainer,
  containerState, containerTitle, workbenchKeyDown, viewContainerVisible, isViewDisplayed, WORKBENCH_CHANGED, showView, revealView,
  setActivityFooter, setImmersiveMode,
} from "./workbench.js";
import {
  ProjectLRUPool, createPrefetchScheduler, extractGlobalBootstrap, mergeBootstrapWithGlobal,
} from "./project-switch-model.js";
import { createTerminalPanel } from "./terminal-panel.js";
import { createSessionSidebar } from "./session-sidebar.js";
import { OPEN_AGENT_CONVERSATION } from "./agent-messages.js";
import { CONVERSATION_READ } from "./agent-conversation-model.js";
import {
  initPluginHost, registerBuiltinView, loadUserPlugins, pluginPaletteCommands, pluginKeyDown,
  pluginNavTabs, pluginNavTabTitle, resolvePluginNavTab, mountPluginMainWorkspace, unmountPluginMainWorkspace,
  pluginMainSlots, cleanupPluginSlots, userPluginsLoaded, PLUGINS_CHANGED,
} from "./plugin-host.js";
import { createChangesPanel } from "./changes-panel.js";
import { registerGitGraphViewIfEnabled } from "./git-graph-plugin.js";
import { createSearchPanel } from "./search-view.js";
import { createLocalGraphPanel } from "./local-graph-view.js";
import { initLayoutPresets, openLayoutMenu, presetCommands } from "./layout-presets.js";
import { assigneeMatches } from "./filter-store.js";
import { setUserDirectory } from "./users.js";
import {
  accountMenuButton, homeFilterQuery, initProfilePrefs, mindLayoutEntry, saveMindLayoutEntry, saveAppearanceOverride, PROFILE_REFRESHED,
} from "./profile.js";
import { trackActivationPoint } from "./floating-position.js";
import { installDesktopShell } from "./desktop-shell.js";
import { installTextZoom } from "./text-zoom.js";
import { withDesktopGroups, applyDesktopQuery, confirmLinkDesktop } from "./desktop-hub.js";
import { advancedEnabled, ADVANCED_CHANGED } from "./advanced.js";
import { UI_MODE_CHANGED, applyUiModeAttr, desktopTopTabs, getUiMode, isSimpleMode, isTopTabActive, setUiMode, visibleWorkspaces, workspaceLabelKey } from "./ui-mode.js"; import { filterMobileMenuItems, filterPaletteCommands } from "./simple-mode-ui.js";
import { initUsageTelemetry } from "./usage-telemetry.js";
import { liveProjectPicker, initProjectPrefs, withKnownActivity, PROJECTS_LISTED, projectPrefs, PROJECT_PREFS_CHANGED } from "./project-picker.js";
import { contextMenuOpen, openContextMenu } from "./context-menu.js";
import { reviewHash, reviewView } from "./needs-model.js";
import { parseJoinHash, openJoinDialog } from "./invites.js";
import { aboutActivityButton } from "./about.js";
import { watchUpdates } from "./update-state.js";
import { draftOwnerFrom, draftProjectFrom } from "./drafts.js";
import { settingsTarget } from "./settings-tabs.js";
import { settingsNeedsRepaint, settingsViewKey } from "./settings-sync-model.js";
import { createSettingsKeep } from "./settings-keep.js";
import { rememberMode } from "./read-edit-mode.js";
import { installStandby, refreshStandby, standbyChip } from "./standby.js";
import { installDiskGuard, refreshDiskGuard } from "./disk-guard.js";
import { inboxButton, openInbox } from "./inbox.js";
import { getCurveWindow } from "./home-widgets.js";

function overviewQuery(projectId = S.project?.id) {
  return { ...homeFilterQuery(projectId), pulse_window: getCurveWindow() };
}

function switchRoutesFor(projectId) {
  return [`/api/project/overview${qs(overviewQuery(projectId))}`, "/api/skills/setup/state", "/api/workspace/info"];
}

// Drafts (reply / comment / review boxes) are kept per signed-in account
// (several can be signed in on one browser) and open project.
draftProjectFrom(() => S.project?.id || "");
draftOwnerFrom(() => (S.session?.local ? "" : S.session?.user || ""));
registerImageLightboxLoader(() => import("./image-viewer.js"));

// Inside the ARK Studio desktop app (borderless window): top bar = title bar.
installDesktopShell();
// The desktop app's update state (local page only) for the About dot and Home's banner.
watchUpdates().catch(() => { /* browser or server page */ });

// A load right after the page hung (or crashed), or with ?safe=1, starts at
// Home instead of reopening the view that hung it (reload-guard.js).
const startGuard = startReloadGuard();
initStyleSystem({ recovery: { onClearCss: () => saveAppearanceOverride({ style: { ...(appearanceOverrides().style || {}), custom_css: "" } }).catch(() => {}) } });
if (startGuard.safe && !parsePairHash(location.hash)) {
  try { history.replaceState(null, "", safeUrl(location.href)); } catch { /* ignore */ }
} else startGuard.safe = false;
const appRoot = document.getElementById("app");
const topbar = document.getElementById("topbar");
const mobileTabbar = document.getElementById("mobile-tabbar");
const currentActivationPoint = trackActivationPoint();
let loadSeq = 0;
let graphs = [];
let gantts = [];
let mobileMenuEl = null;
let mobileMenuClose = null;
let showingPairGate = false;
let tasksModule = null;
async function loadTasks() { return tasksModule ||= await import("./views/tasks.js"); }

function workspaceLabel(workspace) {
  const item = WORKSPACES.find(([id]) => id === workspace) || WORKSPACES[0];
  return t(item[1]);
}

function workspaceHashForRoute(tab = S.tab, sub = S.sub) {
  if (tab === "overview") return "#/home";
  if (tab === "myboard") return "#/myboard";
  if (tab === "ideas") return "#/research/idea";
  if (tab === "plan") return `#/research/${PLAN_SUBS.includes(sub) ? sub : "story"}`;
  if (tab === "review") return reviewHash(S.reviewView);
  if (tab === "map") return "#/map";
  if (tab === "tasks") {
    const view = EXECUTE_VIEWS.includes(S.taskView) ? S.taskView : "board";
    return `#/execute/${view}`;
  }
  if (tab === "production") return "#/output/assets";
  if (tab === "distribution") return "#/output/distribution";
  if (tab === "chat") return "#/assistant";
  if (tab === "editor") return S.editorKey ? `#/editor/${encodeURIComponent(S.editorKey)}` : "#/editor";
  if (tab === "plugin" && S.pluginTab?.pluginId) {
    return S.pluginTab.tabId
      ? `#/plugin/${encodeURIComponent(S.pluginTab.pluginId)}/${encodeURIComponent(S.pluginTab.tabId)}`
      : `#/plugin/${encodeURIComponent(S.pluginTab.pluginId)}`;
  }
  return "#/settings";
}

function navigatePluginTab(pluginId, tabId = "", opts = null) {
  const replace = Boolean(opts && typeof opts === "object" && opts.replace);
  const pid = String(pluginId || "");
  const tid = String(tabId || "");
  if (!pid) return;
  const tabObj = resolvePluginNavTab(pid, tid);
  const resolvedTabId = tabObj?.id || tid;
  if (S.tab === "plugin" && S.pluginTab?.pluginId === pid && S.pluginTab?.tabId === resolvedTabId) {
    syncTopbar();
    return;
  }
  setTab("plugin", "story");
  S.workspace = "plugin";
  S.pluginTab = { pluginId: pid, tabId: resolvedTabId };
  const hash = workspaceHashForRoute("plugin");
  if (location.hash !== hash) {
    if (replace) history.replaceState(null, "", hash);
    else history.pushState(null, "", hash);
  }
  window.scrollTo({ top: 0, behavior: "smooth" });
  renderRoute();
}

const settingsKeep = createSettingsKeep({
  page: () => (S.tab === "settings" ? ctx.settingsPage : null),
  confirm: (kind) => confirmDialog(t(`settings.unsaved_${kind}_confirm`), {
    title: t("settings.unsaved"), confirmLabel: t(`settings.unsaved_${kind}`), danger: true }),
});
const confirmLeaveDirtySettings = (onConfirmed) => settingsKeep.guard(onConfirmed);

function navigateWorkspace(workspace, detail = null, opts = null) {
  if (!guardDemoPreview(ctx, { workspace })) return;
  let options = opts && typeof opts === "object" ? opts : {};
  if (detail && typeof detail === "object") {
    options = detail;
    detail = null;
  }
  const replace = Boolean(options.replace);
  if (!options.force && workspace !== "settings" && confirmLeaveDirtySettings(() => navigateWorkspace(workspace, detail, { ...options, force: true }))) return;
  let tab = "overview";
  let sub = "story";
  let taskView = null;
  let review = null;
  const simpleMode = getUiMode(S.session?.user) === "simple";
  const resolvedDetail = detail != null ? detail : savedWorkspaceSubtab(workspace, { simpleMode });
  if (workspace === "research") {
    const stage = String(resolvedDetail || "").replace(/^plan\//, "");
    if (resolvedDetail === "idea" || resolvedDetail === "capture") tab = "ideas";
    else if (/^review(\/|$)/.test(String(resolvedDetail || ""))) {
      // Research › Review: "review" (waiting) or "review/history".
      tab = "review";
      review = reviewView(String(resolvedDetail).split("/")[1]);
    } else if (PLAN_SUBS.includes(stage)) {
      tab = "plan";
      sub = stage;
    } else {
      tab = "plan";
      sub = S.sub || "story";
    }
  } else if (workspace === "map") tab = "map";
  else if (workspace === "execute") {
    tab = "tasks";
    // Simple Mode's 3rd tab is "Sessions"; in Full Mode, Execute remembers the last sub-tab (defaulting to Runs/Board).
    taskView = EXECUTE_VIEW_ALIASES[resolvedDetail]
      || (simpleMode ? "sessions" : (homeIsBoard() ? "sessions" : "board"));
  } else if (workspace === "output") {
    tab = resolvedDetail === "distribution" ? "distribution" : "production";
  } else if (workspace === "assistant") tab = "chat";
  else if (workspace === "settings") tab = "settings";
  else if (workspace === "editor") {
    tab = "editor";
    S.editorKey = detail ? String(detail) : "";
  }
  if (tab === "editor" && S.tab === "editor") {
    // Already in the Editor: the view itself switches tabs without a reload.
    renderCurrentOnly();
    return;
  }
  if (S.tab === tab && (tab !== "plan" || S.sub === sub)
      && (!taskView || S.taskView === taskView)
      && (!review || reviewView(S.reviewView) === review)
      && workspaceForTab(S.tab) === workspace) {
    rememberRouteSubtab({ tab, sub, taskView: taskView || S.taskView, reviewView: review || S.reviewView });
    syncTopbar();
    return;
  }
  setTab(tab, sub);
  if (tab === "map") S.view = recallMapView(S.project?.id);
  if (taskView) S.taskView = EXECUTE_VIEWS.includes(taskView) ? taskView : "board";
  if (review) S.reviewView = review;
  S.workspace = workspace;
  rememberRouteSubtab(S);
  const hash = workspace === "research"
    ? (tab === "ideas" ? "#/research/idea" : tab === "review" ? reviewHash(S.reviewView) : `#/research/${sub}`)
    : workspace === "execute" ? `#/execute/${S.taskView}`
    : workspace === "output" ? workspaceHashForRoute(tab)
    : workspace === "editor" ? workspaceHashForRoute("editor")
    : `#/${workspace}`;
  if (location.hash !== hash) {
    if (replace) history.replaceState(null, "", hash);
    else history.pushState(null, "", hash);
  }
  window.scrollTo({ top: 0, behavior: "smooth" });
  renderRoute();
}

const ctx = {
  S,
  navigate,
  navigateWorkspace,
  canStartGuidance: () => {
    if (!editorHasDirty()) return true;
    toast(t("tour.save_editor"), "err");
    return false;
  },
  refresh: () => renderRoute({ keepScroll: true }),
  // Data changed in this tab: graph views update in place (refreshData).
  refreshData: () => refreshData(),
  // Units saved in this tab (assignee picker, Assign to ▸): patch them where
  // they are shown, then reconcile without rebuilding a graph.
  unitsChanged: (units) => {
    for (const unit of units || []) if (unit) syncUnitLocally(ctx, unit);
    return refreshData();
  },
  settingsKeep,
  changeLanguage: (lang) => changeLanguage(lang),
  get graphs() { return graphs; },
  get gantts() { return gantts; },
  reloadDetail: async () => { if (S.selectedId) await openInspector(ctx, S.selectedId); },
  // `persist: false`: an edit action switched on its own (or a graph only
  // reported its start mode); keep the person's remembered choice.
  syncInspectorMode: async (mode = "", { persist = true } = {}) => {
    if (mode) {
      S.graphMode = mode === "read" ? "read" : "edit";
      if (persist) rememberMode(S.graphMode);
      if (ctx._syncingGraphMode) return;
      ctx._syncingGraphMode = true;
      try {
        for (const graph of graphs) {
          if (graph.readOnly || graph.mode === S.graphMode) continue;
          graph.setMode(S.graphMode, { persist: false });
        }
      } finally {
        ctx._syncingGraphMode = false;
      }
    }
    if (S.drawerOpen && S.multi) {
      await openMultiInspector(ctx, S.multi.refs, { graph: S.multi.graph, forceFloating: S.drawerFloating });
      return;
    }
    if (!S.drawerOpen || !S.detail?.id) return;
    await openInspector(ctx, S.detail.id, S.drawerAnchor, { forceFloating: S.drawerFloating });
  },
  closeUnit: () => closeInspector(ctx),
  openSessionSidebar: () => openSessionSidebar(),
  toggleSessionSidebar: () => toggleSessionSidebar(),
  isSessionSidebarOpen: () => Boolean(shellActive() && isViewDisplayed("sessions")),
  canOpenSessionSidebar: () => Boolean(shellActive() && sessionSidebar && !sessionSidebar.listMode),
  openSessionInSidebar: (id, opts = {}) => openSessionInSidebar(id, opts),
  openAssistantSidebar: () => openAssistantSidebar(), // also registered for universal Ask AI buttons
  isWorkbenchContainerVisible: (name) => Boolean(containerState(name).visible),
  setWorkbenchContainerVisible: (name, visible) => toggleWorkbenchContainer(name, Boolean(visible)),
  openInEditor: (source, options = {}) => openInEditor(ctx, source, options),
  openUnitInEditor: (unit, options = {}) => openUnitInEditor(ctx, unit, options),
  openUnit: async (ref, anchor = null, options = {}) => {
    if (!ref) return;
    rememberOpened(ref);
    anchor ||= currentActivationPoint();
    document.getElementById("overlay-root")?.querySelectorAll(".modal-backdrop").forEach((el) => el.remove());
    S.railOpen = false;
    await openInspector(ctx, ref, anchor, options);
    prefetchDetails({ neighboursOf: S.detail?.id });
    // Opening the docked panel changes the canvas width. Re-fit after the
    // browser has applied the new layout so the graph can never be left blank.
    setTimeout(() => {
      for (const graph of graphs) graph.repairView?.();
    }, 80);
  },
  openUnitFloating: async (ref, anchor = null) => {
    if (!ref) return;
    anchor ||= currentActivationPoint();
    document.getElementById("overlay-root")?.querySelectorAll(".modal-backdrop").forEach((el) => el.remove());
    S.railOpen = false;
    await openInspector(ctx, ref, anchor, { forceFloating: true });
  },
  openCreate: (defaults = {}) => { if (guardDemoPreview(ctx, { action: "create_unit" })) openCreateUnit(ctx, defaults); },
  // "Locate in research map" (every node's menu, Alt+M; locate-map.js) and
  // the inspector's "Show on map".
  locateInMap: (uid) => locateInMap(uid),
  showOnMap: (uid) => locateInMap(uid),
  // A link to a unit (ark-links.js): the node in the view on screen is
  // selected and pulsed (graphs) or scrolled to and flashed (board cards,
  // topic sections, lists).  False when the current view does not show it.
  revealUnitInView: (ref) => revealUnitInView(ref),
  clearMapReveal: () => {
    if (!S.mapReveal?.length) return;
    S.mapReveal = [];
    applyFiltersIncremental({ silent: true, repaintRail: false });
  },
  setMapScope: (nextScope, { ensureMap = true } = {}) => {
    const prefix = S.project?.settings?.branches?.prefix || "branch";
    const scope = nextScope ? topicRefToMapScope(nextScope, prefix) : "";
    S.mapScope = scope;
    S.mapScopeProject = S.project?.id || "";
    if (isSimpleMode(S.session?.user)) topicsExplorer(ctx).setActive(mapScopeToTopicRef(scope, prefix));
    if (S.tab === "map") { renderCurrentOnly(); return; }
    if (!ensureMap) return;
    document.getElementById("overlay-root")?.querySelectorAll(".modal-backdrop").forEach((el) => el.remove());
    navigateWorkspace("map");
  },
  // A topic opens in Research > Topics; in Simple mode it filters the Map scope to avoid page leakage.
  openTopic: (ref, { keepTrail = false } = {}) => {
    if (!ref) return;
    if (isSimpleMode(S.session?.user)) { ctx.setMapScope(ref, { ensureMap: true }); return; }
    // Already on the Topics page: swap the topic in place.
    if (S.tab === "plan" && ctx.topicPage?.mounted()) {
      ctx.topicPage.openRef(ref, { keepTrail });
      return;
    }
    // The breadcrumb only follows drilling into nested topics.
    if (!keepTrail) S.topicTrail = [];
    S.topicRef = String(ref);
    const hash = `#/research/topic/${encodeURIComponent(S.topicRef)}`;
    document.getElementById("overlay-root")?.querySelectorAll(".modal-backdrop").forEach((el) => el.remove());
    if (S.tab === "plan" && S.sub === "topic") {
      if (location.hash !== hash) history.pushState(null, "", hash);
      renderCurrentOnly();
      return;
    }
    navigateWorkspace("research", "topic");
    history.replaceState(null, "", hash);
  },
  saveFiltersAsTopic: () => saveFiltersAsTopic(ctx, ruleFromFilters(S.filters, baseTypes())),
  openImport: () => openImportModal(ctx),
  openExtract: () => openExtractModal(ctx),
  // Bulk edit (graph context menu): the multi-selection inspector.
  openBulkEdit: (nodes) => {
    const list = (nodes || []).filter((node) => node?.uid);
    if (list.length === 1) return ctx.openUnit(list[0].uid);
    const graph = graphs.find((item) => list.some((node) => item.selectedNodes?.has(node.id))) || null;
    return openMultiInspector(ctx, list.map((node) => node.id), { graph, anchor: currentActivationPoint() });
  },
  openEdgeRelation: (edge, source, target) => openRelationModal(ctx, edge, source, target),
  openAssistant: () => openAssistant(ctx),
  openLinkModal: (source, target) => openLinkModal(ctx, source, target),
  updateEdgeRelation: (edge, relation) => {
    if (!edge) return;
    for (const graph of graphs) graph.updateEdge?.(edge.id, { relation });
    if (S.detail?.links) {
      for (const group of ["links_in", "links_out"]) {
        for (const item of S.detail[group] || []) {
          if (item.id === edge.id) item.relation = relation;
        }
      }
    }
  },
  openDispatch: (unit) => openDispatchModal(ctx, unit), startQuickSession: (unit) => loadTasks().then((view) => view.startTaskSession(ctx, unit)).catch((err) => toast(err.message, "err")),
  dispatchTaskSession: (unit, anchor) => loadTasks().then((view) => view.dispatchTaskSession(ctx, unit, anchor)).catch((err) => toast(err.message, "err")),
  openSessionLaunch: (prefill, history) => (guardDemoPreview(ctx, { action: "launch_session" }) ? loadTasks().then((view) => view.openLaunchSession(ctx, prefill, history)).catch((err) => toast(err.message, "err")) : Promise.resolve()),
  openSettingsAt: (id) => openSettingsAt(id),
  openProject: () => openProjectModal(ctx, "open"),
  openPalette: () => openPalette(),
  openExport, shareUnitMenuItem: (unit) => unitShareMenuItem(ctx, unit),
  setView: (view) => { S.view = view; if (S.tab === "map") rememberMapView(S.project?.id, view); renderRoute({ keepScroll: true }); },
  setTaskView: (view) => {
    if (view === "files") { openProjectFiles(); return; }
    S.taskView = EXECUTE_VIEWS.includes(view) ? view : "board";
    S.workspace = "execute";
    const hash = `#/execute/${S.taskView}`;
    if (location.hash !== hash) history.replaceState(null, "", hash);
    renderCurrentOnly();
  },
  rerenderTasks: () => { if (S.tab === "tasks") renderCurrentOnly(); },
  setSort: (sort) => { S.sort = sort; renderRoute({ keepScroll: true }); },
  setFilter: (key, value) => {
    S.filters[key] = value;
    paintFiltersNow();
    applyFiltersIncremental();
  },
  setTimeMode: (mode) => {
    S.filters.timeMode = TIME_MODES.includes(mode) ? mode : "all";
    if (S.filters.timeMode === "activity") ensureActivityData();
    paintFiltersNow();
    applyFiltersIncremental();
  },
  // Time > Activity slider: like Min. links, live drags filter without
  // rebuilding the rail; the release repaints it.  Resolves once applied.
  setActivityMin: (value, { live = false } = {}) => {
    const next = activityMinValue(value);
    if (next === activityMinValue(S.filters.activityMin) && live) return Promise.resolve();
    S.filters.activityMin = next;
    S.filters.timeMode = "activity";
    if (live) persistFilters();
    else paintFiltersNow();
    return applyFiltersIncremental({ repaintRail: !live });
  },
  // The rail's note under the slider: the settings it scores with and the
  // age a threshold stands for (null when the source has no single age).
  ensureActivityData: () => ensureActivityData(),
  activityFilterInfo: (value) => {
    const settings = activitySettings();
    return { settings, ageDays: activityAgeDays(value, settings) };
  },
  setRecentDays: (days) => {
    S.filters.recentDays = RECENT_DAYS.includes(Number(days)) ? Number(days) : 7;
    S.filters.timeMode = "recent";
    paintFiltersNow();
    applyFiltersIncremental();
  },
  // Min. links slider: live drags filter without rebuilding the rail under
  // the pointer; the release (or the chip's ×) repaints it.
  setMinLinks: (value, { live = false } = {}) => {
    const next = minLinksValue(value);
    if (next === minLinksValue(S.filters.minLinks) && live) return;
    S.filters.minLinks = next;
    if (live) persistFilters();
    else paintFiltersNow();
    applyFiltersIncremental({ repaintRail: !live });
  },
  setTimeRange: (from, to, options = {}) => {
    const valid = (value) => {
      const text = String(value || "").trim();
      return !text || (/^\d{4}-\d{2}-\d{2}(?:[T ]\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?)?$/.test(text)
        && !Number.isNaN(Date.parse(text)));
    };
    S.filters.timeMode = "timeline";
    S.filters.from = valid(from) ? from : "";
    S.filters.to = valid(to) ? to : "";
    // A live drag must not rebuild the rail and replace the slider under the
    // pointer; paint it only on the first change or reset.
    if (options.repaint !== false) paintFiltersNow();
    applyFiltersIncremental({ repaintRail: options.repaintRail !== false });
  },
  infoHubChatContext: () => ({
    path: S.infoHubPath || "",
    filters: { ...(S.infoHubFilters || {}) },
    visible: Boolean(S.infoHubGraphVisible),
    node_count: S.infoHubData?.nodes?.length || 0,
  }),
  toggleInfoHubGraph: () => {
    S.infoHubGraphVisible = !S.infoHubGraphVisible;
    S.filterTab = S.infoHubGraphVisible ? "infohub" : "ark";
    localStorage.setItem("ark.infoHubGraph", S.infoHubGraphVisible ? "1" : "0");
    renderRoute({ keepScroll: true });
  },
  setFilterTab: (tab) => {
    if (tab === "infohub" && !S.infoHubGraphVisible) {
      S.infoHubGraphVisible = true;
      S.filterTab = "infohub";
      localStorage.setItem("ark.infoHubGraph", "1");
      renderRoute({ keepScroll: true });
      return;
    }
    S.filterTab = tab === "infohub" ? "infohub" : "ark";
    const rail = document.querySelector(".rail");
    if (rail) {
      renderFilterRail(rail, ctx);
    }
  },
  toggleFilterValue: (key, value, sourceEl = null) => {
    if (key === "types") {
      toggleTypeFilter(S.filters, value);
      paintFiltersNow();
      applyFiltersIncremental();
      return;
    }
    const list = S.filters[key] || [];
    const active = !list.includes(value);
    S.filters[key] = active ? [...list, value] : list.filter((x) => x !== value);
    if (sourceEl) sourceEl.classList.toggle("on", active);
    paintFiltersNow();
    applyFiltersIncremental();
  },
  // A chip's menu or Alt+click: Only this / Select all / Invert in its group (filter-group-model.js).
  applyFilterGroup: (group, action, base, value) => {
    applyRailGroup(S.filters, group, action, base, value);
    paintFiltersNow();
    applyFiltersIncremental();
  },
  toggleAllTypes: (selected) => {
    S.filters.types = [];
    S.filters.typesNone = !selected;
    paintFiltersNow();
    applyFiltersIncremental();
  },
  toggleStatus: (status, baseValues = null) => {
    const base = baseValues || (S.vocab?.statuses || []).map((item) => item.id);
    toggleStatusFilter(S.filters, status, base);
    paintFiltersNow();
    applyFiltersIncremental();
  },
  toggleAllStatuses: (selected) => {
    S.filters.statuses = [];
    S.filters.statusesNone = !selected;
    paintFiltersNow();
    applyFiltersIncremental();
  },
  toggleImportance: (importance, baseValues = null) => {
    const base = baseValues || (S.vocab?.importance || []).map((item) => item.id);
    toggleImportanceFilter(S.filters, importance, base);
    paintFiltersNow();
    applyFiltersIncremental();
  },
  toggleAllImportance: (selected) => {
    S.filters.importanceLevels = [];
    S.filters.importanceNone = !selected;
    paintFiltersNow();
    applyFiltersIncremental();
  },
  clearFilters: () => {
    S.filters = emptyFilters();
    paintFiltersNow();
    applyFiltersIncremental();
  },
  // Reset = this tab's default (saved "Set as default", else built-in empty).
  resetFilters: () => {
    resetFilters();
    paintFiltersNow();
    applyFiltersIncremental();
  },
  saveFiltersAsDefault: () => {
    saveFiltersAsDefault();
    paintFiltersNow();
    toast(t("filters.default_saved"), "ok");
  },
  clearFiltersDefault: () => {
    clearFilterDefault();
    resetFilters();
    paintFiltersNow();
    applyFiltersIncremental();
    toast(t("filters.default_restored"), "ok");
  },
  toggleFilters: () => setFilterOverlay(!S.railOpen),
  closeFilters: () => setFilterOverlay(false),
  setGraphContext: (value) => ctx.setFilter("context", Boolean(value)),
  setGanttGroup: (group) => { S.ganttGroup = group; },
  moveTask: async (unit, status) => {
    const before = unit.status;
    const data = await api.updateUnit(unit.uid, { status });
    offerReviewNote(ctx, data?.unit, before, { status });
    unit.status = status;
    toast(t("toast.status", { status }), "ok");
    await renderRoute({ keepScroll: true });
  },
  applyBootstrap: (data, reset = false, options = {}) => applyBootstrap(data, reset, options),
  switchProject: (project, options) => switchProject(project, options),
  prefetchProject: null, // assigned after prefetchScheduler is created
  refreshMyBoard: null, // assigned by globalBoard while #/myboard is mounted
  applyProject: (data, opts) => applyProject(data, opts),
  applySettings: (data) => applySettings(data),
  applyPalette: (palette) => applyEffectiveStyle({ style: appearanceOverrides().style, palette, preview: true, skipHealthCheck: true }),
  applyAppearance: () => applyEffectiveAppearance(),
  renderTopbar,
  updateTopbar: () => syncTopbar(),
  syncNeedsBadge: () => syncNeedsBadge(),
  syncSessionBubbles: () => syncSessionBubbles(),
  trackGraph: (g) => {
    graphs.push(g);
    // Project graphs feed their selection to the multi-selection inspector.
    if (g?.opts?.projectUnits) g.onSelectionChange = (nodes) => onGraphSelection(g, nodes);
  },
  untrackGraph: (g) => { graphs = graphs.filter((item) => item !== g); },
  trackGantt: (g) => gantts.push(g),
  refreshFilters: () => paintFiltersNow(),
  toast,
};

// The open inspector again (single unit or multi-selection), e.g. after the
// docked pane was toggled.
function reopenInspector() {
  if (S.multi) return openMultiInspector(ctx, S.multi.refs, { graph: S.multi.graph });
  if (S.detail?.id) return openInspector(ctx, S.detail.id, S.drawerAnchor);
  return null;
}

const sameRefs = (a = [], b = []) => a.length === b.length && a.every((id, i) => String(id) === String(b[i]));

// A project graph's selection changed (GraphView.onSelectionChange): two or
// more nodes show their shared attributes when the inspector is open or
// docked; going back to one node shows that node, none closes the panel.
function onGraphSelection(graph, nodes) {
  if (!graphs.includes(graph)) return;
  const refs = nodes.map((node) => node.id).filter((id) => !String(id).startsWith("local-"));
  if (refs.length >= 2) {
    if (!multiInspectorWanted(S) || (S.multi && sameRefs(S.multi.refs, refs))) return;
    openMultiInspector(ctx, refs, { graph, forceFloating: S.drawerOpen && S.drawerFloating });
    return;
  }
  if (!S.multi || S.multi.graph !== graph) return;
  if (refs.length === 1) ctx.openUnit(nodes.find((node) => node.id === refs[0])?.uid || refs[0]);
  else closeInspector(ctx);
}

// A fullscreen graph shows node details as a popover inside it
// (inspector.js fullscreenPopoverLayer).  An empty-canvas click or Esc on
// the canvas closes it; leaving fullscreen closes it and the docked pane
// shows the node again.
if (typeof document !== "undefined") {
  document.addEventListener("ark:graph-popover-close", () => {
    if (S.drawerOpen) closeInspector(ctx);
  });
  document.addEventListener("ark:graph-fullscreen", (event) => {
    if (event.detail?.on || !S.drawerOpen || S.multi) return;
    // The layer (and the popover in it) is gone with fullscreen.
    if (document.querySelector(".drawer:not(.inspector-empty)")) return;
    const id = S.detail?.id;
    closeInspector(ctx);
    if (id && S.inspectorPane !== false) openInspector(ctx, id, null, { forceFloating: false, quiet: true });
  });
}

if (typeof window !== "undefined") {
  window.__ARK__ = {
    S, ctx,
    get graphs() { return graphs; },
    get gantts() { return gantts; },
    reload: () => renderRoute(),
  };
}

// --------------------------------------------------------------- remote sync
// Changes reach this tab two ways (docs/development/client-cache.md): the
// revision stream (live-sync.js) pulls a delta from GET /api/changes into the
// cache, and background revalidation of a cached response finds newer data.
// Both end here: the visible view is refreshed in place from the cache, never
// while someone is typing or a popup/dialog is open, and only while the page
// is shown (a hidden tab catches up when it comes back).  Bursts of changes
// are coalesced: one repaint at most every REFRESH_GAP_MS.
let remoteSyncBusy = false;
let refreshTimer = 0;
let refreshToast = false;
let refreshHidden = false;  // a change arrived while the page was hidden
let refreshedAt = 0;
const REFRESH_SETTLE_MS = 300;
const REFRESH_GAP_MS = 1500;

// `manual`: the person asked for the sync (Sync now), so an open inspector,
// context menu or preview does not hold it back; typing and dialogs still do.
function editingRemoteTarget({ manual = false } = {}) {
  const active = document.activeElement;
  const tag = String(active?.tagName || "").toLowerCase();
  if (active?.isContentEditable) return true;
  if (tag === "input" || tag === "textarea" || tag === "select") {
    // A field in the page would lose focus or text on a repaint.  An empty
    // field elsewhere (the Search sidebar focuses itself on start) would not.
    if (appRoot.contains(active) || String(active.value || "").trim()) return true;
  }
  if (document.querySelector('.ai-composer[aria-busy="true"]')
      || [...document.querySelectorAll('.ai-composer-input')].some((input) => input.value.trim())) return true;
  if (document.querySelector(".modal-backdrop, .palette-backdrop, .iv-overlay, .guidance-layer, .hw-board.is-editing, .hw-widget.is-dragging, .hw-widget.is-resizing")) return true;
  // Node details (docked or floating) live outside the page and survive its
  // repaint (inspector.js keeps their drafts); only the popover inside a
  // fullscreen graph would go with the graph.
  if (!manual && document.querySelector(".graph-popover-layer .drawer, .graph-menu, .unit-ref-preview, .infohub-preview")) return true;
  return false;
}

function scheduleRefresh({ announce = false } = {}) {
  refreshToast ||= announce;
  clearTimeout(refreshTimer);
  const wait = Math.max(REFRESH_SETTLE_MS, REFRESH_GAP_MS - (Date.now() - refreshedAt));
  refreshTimer = setTimeout(runRefresh, wait);
}

document.addEventListener("visibilitychange", () => {
  if (document.hidden || !refreshHidden) return;
  refreshHidden = false;
  scheduleRefresh();
});

async function runRefresh() {
  refreshTimer = 0;
  if (!S.booted) return;
  if (document.hidden) { refreshHidden = true; return; }
  // Keep the change pending while a person works; re-check shortly.
  if (remoteSyncBusy || editingRemoteTarget()
      || Date.now() - Number(window.__ARK_LAST_ACTIVITY__ || 0) < 1500) {
    refreshTimer = setTimeout(runRefresh, 1500);
    return;
  }
  const announce = refreshToast;
  refreshToast = false;
  refreshedAt = Date.now();
  if (await refreshFromRemote() && announce) toast(remoteUpdateText(), "ok");
}

// M5: say who changed the project (the newest activity row) instead of
// assuming "another device"; an agent's write names the agent.
function remoteUpdateText() {
  const actor = String(S.activity?.[0]?.actor || "");
  const label = String(S.activity?.[0]?.actor_label || "");
  const me = String(S.session?.user || "");
  if (!actor || actor === "human:ui" || actor.startsWith("human:plugin:") || actor === me || actor === "system" || actor.startsWith("system:")) {
    return t("home.remote_update");
  }
  return t("home.remote_update_by", { who: actorLabel(actor, label) });
}

// `manual` (Sync now): waits for a background refresh instead of skipping,
// and failures are thrown for the caller to report.
async function refreshFromRemote({ manual = false } = {}) {
  const waitUntil = Date.now() + 10_000;
  while (manual && remoteSyncBusy && Date.now() < waitUntil) await new Promise((resolve) => setTimeout(resolve, 100));
  if (remoteSyncBusy || editingRemoteTarget({ manual })) return false;
  remoteSyncBusy = true;
  const routeSeq = loadSeq, projectId = S.project?.id;
  const interrupted = () => editingRemoteTarget({ manual }) || routeSeq !== loadSeq || projectId !== S.project?.id;
  try {
    const boot = await api.bootstrap({ fresh: true });
    if (interrupted()) return false;
    applyBootstrap(boot, false, { remote: !manual });
    if (projectId !== S.project?.id) return true;
    const graphView = S.view === "graph" || S.view === "split";
    const targets = graphs.filter(isProjectGraph);
    if (graphView && ["ideas", "map", "plan"].includes(S.tab) && targets.length && S.tab !== "plan") {
      const snapshot = await api.graphSnapshot().catch(() => null);
      if (interrupted()) return false;
      S.graphIndex = snapshot ? await graphIndexFor(snapshot) : null;
      // Reuse the same in-place path as a tag/filter change: nodes and edges are
      // replaced on the existing GraphView, so camera, selection and the rest of
      // the page survive a server-side change.
      await applyFiltersIncremental({ silent: true, remote: true });
      syncTopbar();
    } else if (S.tab === "plan" && ctx.topicPage?.mounted()) {
      await ctx.topicPage.applyFilters?.({ repaintRail: true, remote: true });
      syncTopbar();
      // The explorer's topic and line lists (counts, new topics).
      const explorer = topicsExplorer(ctx);
      if (explorer.shown()) explorer.load({ force: true, fresh: true });
    } else if (["chat", "editor"].includes(S.tab)) {
      // Live surfaces with their own state: only the chrome follows.
      const rail = document.querySelector(".rail");
      if (rail) renderFilterRail(rail, ctx);
      syncTopbar();
    } else if (S.tab === "map" && S.view === "roadmap" && document.querySelector(".roadmap-panel")) {
      // Map > Roadmap keeps its own zoom/pan state and refreshes in place via
      // ark:revision in graph-roadmap.js and roadmap-proposal.js.
      const rail = document.querySelector(".rail");
      if (rail) renderFilterRail(rail, ctx);
      syncTopbar();
      if (manual) window.dispatchEvent(new Event("ark:revision"));
    } else if (S.tab === "overview" && hasMountedReadingOrWaterfallFeed()) {
      if (!manual) {
        // Reading/waterfall feed on Home: never rebuild the page or shift scroll
        // on background updates; update topbar chrome and ask mounted feeds to
        // refresh channel badges and surface/auto-apply new items at top.
        syncTopbar();
        notifyMountedSimpleFeedsRemote();
        return false;
      }
      // Manual Sync now on reading/waterfall: refresh in place without rebuilding the page.
      const data = await loadRouteData({ fresh: true });
      if (interrupted()) return false;
      const overview = S.overview;
      Object.assign(S, data);
      if (!data.overview) S.overview = overview;
      if (data.project) S.project = { ...S.project, ...data.project };
      syncTopbar();
      refreshHomeSummary(ctx);
      await reloadMountedSimpleFeeds({ manual: true });
    } else if (S.tab === "myboard") {
      // Keep #/myboard mounted in place so active video playback and open dialogs survive remote sync.
      // Background project updates skip reading/waterfall DOM refresh & scroll repositioning.
      syncTopbar();
      const updated = await ctx.refreshMyBoard?.(true, { remote: !manual });
      if (!manual && updated === false) return false;
    } else if (S.tab === "settings" && ctx.settingsPage?.mounted()
        && !settingsNeedsRepaint({ key: settingsViewKey(S), shownKey: ctx.settingsPage.shownKey,
          dirty: ctx.settingsPage.dirty(), manual })) {
      // Settings shows none of what changed (or has unsaved edits): the
      // page and its drafts stay; only the chrome follows.
      syncTopbar();
      return manual;
    } else {
      // Load first, then swap the page in one step (no loading flash).
      const data = await loadRouteData({ fresh: true });
      if (interrupted()) return false;
      const anchor = scrollAnchor();
      await renderRoute({ keepScroll: true, preloaded: data });
      restoreScrollAnchor(anchor);
    }
    return true;
  } catch (err) {
    if (manual) throw err;
    return false; // the next change or reconnect retries
  } finally {
    remoteSyncBusy = false;
  }
}

// What the person was looking at before a repaint from a remote change: the
// first unit row or heading at the top of the page, its offset and the
// scroller.  Afterwards the same element is brought back to the same place,
// so rows added above (a new Needs you card) do not push the view away.
const ANCHOR_SELECTOR = "[data-unit-ref], [data-unit-id], [data-key], h2, h3, h4";

function anchorKey(el) {
  const ds = el.dataset || {};
  if (ds.unitRef) return `ref:${ds.unitRef}`;
  if (ds.unitId) return `id:${ds.unitId}`;
  if (ds.key) return `key:${ds.key}`;
  // A heading by its text without numbers (its count bubble changes).
  return `${el.tagName}:${String(el.textContent || "").replace(/\d+/g, "").trim().slice(0, 80)}`;
}

function scrollerOf(el) {
  for (let node = el?.parentElement; node && node !== document.body; node = node.parentElement) {
    const style = getComputedStyle(node);
    if (/(auto|scroll)/.test(style.overflowY) && node.scrollHeight > node.clientHeight) return node;
  }
  return document.scrollingElement || document.documentElement;
}

function scrollAnchor() {
  try {
    for (const el of appRoot.querySelectorAll(ANCHOR_SELECTOR)) {
      const rect = el.getBoundingClientRect();
      if (rect.height <= 0 || rect.bottom <= 0) continue;
      if (rect.top > window.innerHeight) break;
      const scroller = scrollerOf(el);
      const box = scroller === document.scrollingElement ? 0 : scroller.getBoundingClientRect().top;
      if (rect.top < box) continue; // above the scroller's visible area
      return { key: anchorKey(el), offset: rect.top - box, scroller, top: scroller.scrollTop };
    }
  } catch { /* no layout (tests) */ }
  return null;
}

function restoreScrollAnchor(anchor) {
  if (!anchor || !anchor.top) return;
  const apply = () => {
    const el = [...appRoot.querySelectorAll(ANCHOR_SELECTOR)].find((node) => anchorKey(node) === anchor.key);
    const scroller = el ? scrollerOf(el) : anchor.scroller;
    if (!scroller?.isConnected) return;
    if (!el) { scroller.scrollTop = anchor.top; return; }
    const box = scroller === document.scrollingElement ? 0 : scroller.getBoundingClientRect().top;
    const delta = el.getBoundingClientRect().top - box - anchor.offset;
    if (Math.abs(delta) >= 1) scroller.scrollTop += delta;
  };
  apply();
  // Sections that finish painting a frame later (lazy panels) move it again.
  requestAnimationFrame(() => requestAnimationFrame(apply));
}

// Sync now (top-bar button, Alt+R, the status bar's sync item): read the
// project from the server again, bypassing the cache, and repaint the
// current page in place (same path as a change from elsewhere: the camera,
// selection and scroll position stay).  A stream that is down reconnects.
async function syncNow() {
  if (!(await checkConnectivity())) {
    throw new Error(t(syncState.connectivity === "unreachable" ? "sync.unreachable" : "sync.offline"));
  }
  liveSync.reconnect();
  // Every cached entry checked before now is read from the server once.
  syncState.syncRequestedAt = Date.now();
  if (!S.project) {
    applyBootstrap(await api.bootstrap({ fresh: true }));
    return;
  }
  // Open nodes (inspector, Editor tabs) revalidate; edited ones keep drafts.
  window.dispatchEvent(new CustomEvent("ark:units-touched", { detail: { ids: null } }));
  if (S.drawerOpen && S.detail?.id != null) api.unit(S.detail.id).catch(() => {});
  if (!(await refreshFromRemote({ manual: true }))) {
    // Someone is typing or a dialog is open: the cache is fresh now and the
    // page repaints as soon as they are done.
    await api.bootstrap({ fresh: true });
    scheduleRefresh();
  }
}
installSyncNow(syncNow);
installPullToSync(appRoot, requestSync, () => Boolean(S.project) && !showingPairGate);
// Downloads in the desktop app: the save dialog and a progress card (download-link.js).
setDownloadText(t);
installDownloadLinks();
installMediaFallback({ t });

// Data changed through this tab (a reassignment, a removed link, an archived
// node): bring the visible view up to date.  A Map/Ideas graph is never
// rebuilt for it: the snapshot is reloaded and re-filtered through
// GraphView.setData's in-place path, so nodes whose attributes changed are
// patched where they stand (graph-change.js) and only added or removed nodes
// move; the camera stays.  Other views re-render as before.
async function refreshData() {
  const graphView = (S.view === "graph" || S.view === "split") && ["ideas", "map"].includes(S.tab)
    && graphs.some(isProjectGraph);
  if (!graphView) return renderRoute({ keepScroll: true });
  const routeSeq = loadSeq, projectId = S.project?.id;
  const snapshot = await api.graphSnapshot({ fresh: true }).catch(() => null);
  if (routeSeq !== loadSeq || projectId !== S.project?.id) return undefined;
  S.graphIndex = snapshot ? await graphIndexFor(snapshot) : null;
  await applyFiltersIncremental({ silent: true, remote: true });
  syncTopbar();
  return undefined;
}

// A cached response was revalidated and the server had newer data.
window.addEventListener("ark:cache-updated", (event) => {
  const { kind, data, project } = event.detail || {};
  if (project && S.project?.id && project !== S.project.id) return;
  if (kind === "unit" && data?.unit) {
    // Clean inspector/Editor tabs take it; tabs with edits flag a conflict.
    window.dispatchEvent(new CustomEvent(UNIT_SAVED_EVENT, { detail: { unit: data.unit, origin: "remote" } }));
    return;
  }
  if (["comments", "topic", "me", "settings"].includes(kind)) return;
  // Execute/Editor panels (sessions, GPU, resources, files) poll and repaint
  // themselves; rebuilding the page for them would loop on their timestamps.
  if (cacheRoute(event.detail?.route || "")?.volatile) return;
  // Fetches triggered by refreshFromRemote itself already repaint the view;
  // re-scheduling from them would cause back-to-back refresh loops.
  if (remoteSyncBusy) return;
  scheduleRefresh();
});

// The server answers again after an outage: catch up on what changed.
window.addEventListener("ark:reconnected", () => scheduleRefresh());
// Time > Activity: new activity data or changed activity settings (the
// graph's Activity menu) re-score the nodes.
window.addEventListener("ark:activity-data", () => {
  if (S.filters.timeMode === "activity") applyFiltersIncremental();
});
window.addEventListener("ark:activity-settings", () => {
  if (S.filters.timeMode !== "activity") return;
  ensureActivityData();
  applyFiltersIncremental();
});

// This account lost access to the project the tab showed (grant revoked or
// project removed): its cache is gone; show what the server serves now.
window.addEventListener("ark:project-access-lost", async (event) => {
  if (event.detail?.project !== S.project?.id) return;
  toast(t("cache.access_lost"), "err");
  setTabProject("");
  try {
    applyBootstrap(await api.bootstrap({ fresh: true }), true);
    liveSync.restart();
  } catch { /* the auth/no-project handlers take over */ }
});

function startLiveSync() {
  loadPresence();
  liveSync.start({
    onChange: ({ own, delta }) => {
      // Open units (inspector, Editor tabs) revalidate now; a clean panel
      // repaints in place, an edited one keeps its draft.
      const touched = delta?.reset ? null : (delta?.touched || []);
      window.dispatchEvent(new CustomEvent("ark:units-touched", { detail: { ids: touched } }));
      if (S.drawerOpen && S.detail?.id != null && (!touched || touched.includes(S.detail.id))) {
        api.unit(S.detail.id).catch(() => {});
      }
      if (!own) scheduleRefresh({ announce: true });
    },
    onDenied: async ({ project }) => {
      await clientCache.dropProject(project);
      window.dispatchEvent(new CustomEvent("ark:project-access-lost", { detail: { project } }));
    },
    onAuth: async () => {
      await clearClientData();
      window.dispatchEvent(new CustomEvent("ark:auth-required", { detail: { code: "AUTH_REQUIRED" } }));
    },
  });
}

// ------------------------------------------------------------- prefetch
// After first paint, at idle: data for the other workspaces and details of
// the units a person is likely to open next, within a small budget.  Slow or
// data-saver connections only prefetch the selected unit's neighbours.
const PREFETCH_KEY = "ark.recentUnits";
let prefetchTimer = 0;

function rememberOpened(ref) {
  try {
    const list = JSON.parse(sessionStorage.getItem(PREFETCH_KEY) || "[]").filter((item) => item !== String(ref));
    list.unshift(String(ref));
    sessionStorage.setItem(PREFETCH_KEY, JSON.stringify(list.slice(0, 20)));
  } catch { /* storage disabled */ }
}

function connectionIsSlow() {
  return slowConnection(navigator.connection);
}

function idle(fn, timeout = 2500) {
  if (window.requestIdleCallback) requestIdleCallback(fn, { timeout });
  else setTimeout(fn, 200);
}

function prefetchDetails({ neighboursOf = null } = {}) {
  clearTimeout(prefetchTimer);
  prefetchTimer = setTimeout(() => idle(async () => {
    const slow = connectionIsSlow();
    const neighbours = neighboursOf != null && S.graphIndex
      ? [...(S.graphIndex.neighbors.get(Number(neighboursOf)) || [])] : [];
    let recent = [];
    try { recent = JSON.parse(sessionStorage.getItem(PREFETCH_KEY) || "[]"); } catch { /* ignore */ }
    const plan = prefetchPlan({
      neighbours,
      needs: (S.needsYou || []).filter((item) => item.kind !== "review_group").map((item) => item.id || item.uid),
      recent,
      visible: (S.units || []).slice(0, 30).map((unit) => unit.id),
    }, { cached: clientCache.cachedUnitIds(), budget: slow ? 12 : 30, slow });
    if (plan.length) prefetchUnits(plan).catch(() => {});
  }), 300);
}

const PREFETCH_SNAPSHOT_MAX_NODES = 3000;
let workspacePrefetchDone = false;
function prefetchWorkspaces() {
  if (workspacePrefetchDone || connectionIsSlow()) return;
  workspacePrefetchDone = true;
  idle(async () => {
    // Entry data of the other workspaces (Home, Research, Map, Execute), each
    // fetched only if nothing is cached for it yet; later visits render from
    // the cache and revalidate in the background.
    const units = (tab, sort, extra = {}) => `/api/units${qs(filtersToParams(emptyFilters(), {
      types: baseTypes(tab, "story"), limit: 600, sort: S.sort || sort, facets: 1, ...extra }))}`;
    // A large project's graph snapshot (megabytes; parsing and caching it
    // blocks the page for a moment) waits until the Map is opened.
    const smallGraph = Number(S.stats?.total || 0) <= PREFETCH_SNAPSHOT_MAX_NODES;
    const paths = [
      `/api/project/overview${qs(overviewQuery(S.project?.id))}`, "/api/topics",
      ...(smallGraph ? ["/api/graph/snapshot?bodies=0"] : []),
      units("ideas", "updated", { origins: "infohub", slim: 1 }),
      units("tasks", "importance", { slim: 1 }),
      // Execute: agent sessions (Board/Runs), presets, session context
      // (Library), resources.  The GPU board is not prefetched: it probes.
      "/api/agent-sessions", "/api/agent-sessions/presets", "/api/session-contexts", "/api/resources/graph",
    ];
    for (const path of paths) {
      if (document.hidden) break;
      try { await prefetchRoute(path); } catch { /* optional */ }
    }
  }, 4000);
}

// Hover intent: a unit row or card hovered for 150 ms prefetches its details.
let hoverTimer = 0;
document.addEventListener("pointerover", (event) => {
  const el = event.target.closest?.("[data-unit-ref], [data-unit-id]");
  clearTimeout(hoverTimer);
  if (!el) return;
  const host = el.closest?.("[data-project], [data-hc-project]");
  const cardProject = host?.dataset?.project || host?.dataset?.hcProject || "";
  if (cardProject && cardProject !== S.project?.id) return;
  const ref = el.dataset.unitRef || el.dataset.unitId;
  hoverTimer = setTimeout(() => {
    if (!clientCache.cachedUnitIds().has(String(ref))) prefetchUnits([ref]).catch(() => {});
  }, 150);
}, { passive: true });

window.addEventListener("ark:graph-hover", (event) => {
  const ref = event.detail?.id;
  clearTimeout(hoverTimer);
  if (ref == null) return;
  hoverTimer = setTimeout(() => {
    if (!clientCache.cachedUnitIds().has(String(ref))) prefetchUnits([ref]).catch(() => {});
  }, 150);
});

// A new ARK version was installed in the background.  Offer a reload instead
// of forcing one; the update also applies on the next open or reload.
let updateBar = null;
window.addEventListener("ark:update-ready", () => {
  if (updateBar?.isConnected) return;
  updateBar = h("div", { class: "update-bar", role: "status" },
    h("span", null, t("app.update.ready")),
    h("button", { class: "btn sm primary", type: "button", onclick: () => location.reload() }, t("app.update.reload")),
    h("button", {
      class: "icon-btn", type: "button", title: t("app.update.later"), "aria-label": t("app.update.later"),
      onclick: () => { updateBar?.remove(); },
    }, icon("x", "sm")));
  document.body.appendChild(updateBar);
});

// Local file links in rendered Markdown ([Open folder](file:///E:/...)).
// Browsers refuse to navigate from http(s) to file:, so ARK opens them: on
// this computer through the host's file manager, otherwise it shows the
// path to copy (the files live on the ARK server, not on this device).
document.addEventListener("click", async (event) => {
  const link = event.target.closest?.("a[data-local-href]");
  if (!link || event.defaultPrevented) return;
  event.preventDefault();
  event.stopPropagation();
  const href = link.dataset.localHref;
  const path = fileUrlToPath(href);
  if (isLoopbackHost(location.hostname)) {
    try {
      await api.openExternal({ url: href });
      toast(t("links.local.opened"), "ok");
      return;
    } catch (err) {
      toast(t("links.local.open_failed", { error: err.message }), "err");
    }
  }
  showLocalPath(path);
}, true);

// task: links name a place in the project's task space; each of the
// person's devices has its own path for it (Settings > Setup > Devices).
document.addEventListener("click", async (event) => {
  const link = event.target.closest?.("a[data-task-ref]");
  if (!link || event.defaultPrevented) return;
  event.preventDefault();
  event.stopPropagation();
  await showTaskPath(link.dataset.taskRef);
}, true);

function fileUrlOf(path) {
  const clean = String(path).replace(/\\/g, "/");
  return encodeURI(clean.startsWith("/") ? `file://${clean}` : `file:///${clean}`);
}

async function showTaskPath(ref) {
  let state = null;
  try { state = await api.setupState(); } catch (err) { toast(err.message, "err"); return; }
  const { space, rows } = taskPathsFor(state, ref);
  const deskId = await desktopDeviceId();
  const loopback = isLoopbackHost(location.hostname);
  const hereRow = rows.find((row) => (deskId ? row.id === deskId : loopback && row.current));
  const here = hereRow?.path || "";
  const actions = [{ label: t("action.close"), ghost: true }];
  if (here) {
    actions.push({
      label: t("links.local.copy"),
      onClick: async () => { toast((await copyText(here)) ? t("links.local.copied") : t("links.local.copy_failed"), "ok"); },
    });
    actions.push({
      label: t("links.local.open_here"), primary: true,
      onClick: async () => {
        if (!deskId && loopback) {
          try { await api.openExternal({ url: fileUrlOf(here) }); toast(t("links.local.opened"), "ok"); return true; } catch (err) {
            toast(t("links.local.open_failed", { error: err.message }), "err");
            return false;
          }
        }
        return openLocalPathHere(here);
      },
    });
  }
  const list = rows.length ? h("div", { class: "task-path-rows" }, rows.map((row) => h("div", { class: "task-path-row" },
    h("div", { class: "muted" }, row.label, row === hereRow ? ` · ${t("links.task.this_device")}` : ""),
    row.path ? h("pre", { class: "code-box", style: { whiteSpace: "pre-wrap", wordBreak: "break-all", margin: "2px 0 8px" } }, row.path)
      : h("p", { class: "muted", style: { margin: "2px 0 8px" } }, t("links.task.no_path"))))) : null;
  openModal({
    title: t("links.task.title"),
    body: h("div", null,
      h("p", { class: "muted", style: { marginTop: "0" } }, space ? t("links.task.hint", { space: space.name }) : t("links.task.no_space")),
      h("pre", { class: "code-box", style: { whiteSpace: "pre-wrap", wordBreak: "break-all" } }, ref),
      list),
    actions,
  });
}

async function openLocalPathHere(path) {
  // The page is served by the remote ARK host; the browser is on the user's computer.  The
  // ARK Studio desktop app opens it itself (asking outside trusted folders); a browser
  // posts to the local tray's loopback bridge, which opens paths only inside its roots.
  try {
    const route = localOpenRoute(window.__ARK_DESKTOP__);
    if (route.kind === "desktop") {
      await window.__ARK_DESKTOP__.openLocal(path);
      toast(t("links.local.opened"), "ok");
      return true;
    }
    const response = await fetch(route.url, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ path }),
    });
    const data = await response.json().catch(() => ({}));
    if (!response.ok) throw new Error(data?.error?.message || `HTTP ${response.status}`);
    toast(t("links.local.opened"), "ok");
    return true;
  } catch (err) {
    toast(t("links.local.open_failed", { error: err?.message || String(err) }), "err");
    return false;
  }
}

function showLocalPath(path) {
  const local = isLikelyLocalPath(path, { userAgent: navigator.userAgent, desktop: window.__ARK_DESKTOP__ });
  const actions = [
    { label: t("action.close"), ghost: true },
    {
      label: t("links.local.copy"), primary: !local,
      onClick: async () => { toast((await copyText(path)) ? t("links.local.copied") : t("links.local.copy_failed"), "ok"); },
    },
  ];
  if (local) {
    actions.unshift({
      label: t("links.local.open_here"), primary: true,
      onClick: async () => await openLocalPathHere(path),
    });
  }
  openModal({
    title: t("links.local.title"),
    body: h("div", null,
      h("p", { class: "muted", style: { marginTop: "0" } }, local ? t("links.local.local_hint") : t("links.local.remote_hint")),
      h("pre", { class: "code-box", style: { whiteSpace: "pre-wrap", wordBreak: "break-all" } }, path)),
    actions,
  });
}

// Android hardware/gesture back: close the topmost web surface first.  The
// native shell arms a second back to leave the WebView for the server list.
function androidBack() {
  if (mobileMenuEl) {
    mobileMenuClose?.({ restore: false });
    return true;
  }
  if (S.railOpen || document.querySelector(".rail.open")) {
    setFilterOverlay(false);
    return true;
  }
  const chatSide = document.querySelector(".chat-side.mobile-open");
  if (chatSide) {
    chatSide.classList.remove("mobile-open");
    document.querySelector(".chat-scrim")?.classList.add("hidden");
    return true;
  }
  const sessionPanel = document.querySelector(".sw-rail.mobile-open, .sw-side.mobile-open");
  if (sessionPanel) {
    sessionPanel.classList.remove("mobile-open");
    document.querySelector(".sw-mobile-scrim")?.classList.add("hidden");
    return true;
  }
  if (S.drawerOpen || document.querySelector("#overlay-root .drawer")) {
    closeInspector(ctx);
    return true;
  }
  if (document.querySelector(".modal-backdrop, .palette-backdrop, .drawer-backdrop, .infohub-preview")) {
    closeOverlay();
    return true;
  }
  const graphHelp = document.querySelector(".graph-help:not(.hidden)");
  if (graphHelp) {
    graphHelp.classList.add("hidden");
    return true;
  }
  return false;
}

if (typeof window !== "undefined") window.ARKAndroidBack = androidBack;

// --------------------------------------------------------------------- boot
init();

async function init() {
  window.ARKBoot?.progress(1);
  watchKeyboard();
  renderMobileNav();
  topbar.innerHTML = "";
  appRoot.innerHTML = `<div class="loading" style="padding-top:18vh"><span class="spinner"></span>${t("action.loading")}</div>`;
  try {
    await window.ARKBoot?.styles;
    // Account sessions: bootstrap (and Home's overview) travel alongside the
    // session check.  Pairing flows keep the strict order.
    if (!parsePairHash(location.hash) && !getMobileToken()) {
      guessTabProject();
      adoptBootRequests();
      startEarlyGet("/api/bootstrap");
      if (tabProjectId() && parseHash().tab === "overview") {
        startEarlyGet(`/api/project/overview${qs(overviewQuery(tabProjectId()))}`);
      }
    }
    let unreachable = false;
    const session = await api.mobileSession().catch((error) => { unreachable = Boolean(error.network); return null; });
    setPairedDevice(session?.authenticated && session?.token_present);
    await bindClientCache(session, { unreachable });
    // A stale/expired token must not poison the loopback desktop UI: if this
    // request did not need pairing, drop the unusable token and continue.
    if (session?.token_present && !session.authenticated && !session.required) {
      clearMobileToken();
    }
    const pairToken = parsePairHash(location.hash);
    if (pairToken) {
      const outcome = await claimPairCode(pairToken, session);
      if (outcome === "claimed") return; // claim reloads with the token stored
      if (outcome === "failed") return;
    }
    if (session?.required && !session.authenticated) {
      showPairGate(session);
      return;
    }
    await bootWorkbench();
  } catch (err) {
    if (window.ARKBoot) { window.ARKBoot.fail(err.message); return; }
    topbar.innerHTML = "";
    appRoot.innerHTML = "";
    appRoot.appendChild(h("div", { class: "page" }, h("div", { class: "empty", style: { marginTop: "10vh" } },
      h("b", null, t("error.load")),
      h("div", null, err.message),
      h("button", { class: "btn primary", onclick: () => location.reload() }, t("action.retry")))));
  }
}

// The cache belongs to the account the server just confirmed (cache_id), so
// cached data is never shown before the server says who is signed in.  A
// new tab resumes the project this browser last showed for that account.
const LAST_PROJECT_KEY = "ark.cache.lastProject";

// Offline start: the server cannot confirm the account, so the account this
// browser last confirmed is used, read-only (cleared on sign-out and on 401).
const CACHE_IDENTITY_KEY = "ark.cache.identity";

async function bindClientCache(session, { unreachable = false } = {}) {
  installSyncStatus();
  let cacheId = session?.cache_id || "";
  let schema = session?.cache_schema || 0;
  if (!cacheId && unreachable) {
    try { ({ id: cacheId = "", schema = 0 } = JSON.parse(localStorage.getItem(CACHE_IDENTITY_KEY) || "{}")); } catch { /* none */ }
    // The failed session check already entered the offline state and
    // started the health probe (api.js connectivity).
  }
  if (!cacheId) {
    if (session && !session.cache_id) localStorage.removeItem(CACHE_IDENTITY_KEY);
    return;
  }
  try { localStorage.setItem(CACHE_IDENTITY_KEY, JSON.stringify({ id: cacheId, schema })); } catch { /* ignore */ }
  let last = {};
  try { last = JSON.parse(localStorage.getItem(LAST_PROJECT_KEY) || "{}"); } catch { /* ignore */ }
  if (!tabProjectId() && last.id === cacheId && last.project && !getMobileToken()) setTabProject(last.project);
  try {
    await configureClientCache({ cacheId, schema, project: tabProjectId() });
  } catch { /* no cache: everything still loads from the network */ }
}

// A new tab resumes the project this browser showed last (the server falls
// back when the account cannot read it; bindClientCache checks the account).
function guessTabProject() {
  if (tabProjectId()) return;
  try {
    const last = JSON.parse(localStorage.getItem(LAST_PROJECT_KEY) || "{}");
    if (last.project) setTabProject(last.project);
  } catch { /* ignore */ }
}

function rememberProject() {
  const cacheId = clientCache.cacheId;
  if (!cacheId || !S.project?.id) return;
  try { localStorage.setItem(LAST_PROJECT_KEY, JSON.stringify({ id: cacheId, project: S.project.id })); } catch { /* ignore */ }
}

async function claimPairCode(token, session) {
  const prompt = confirmCodeOverlay();
  try {
    let claim;
    try {
      claim = await api.claimPairing(token, prompt);
    } finally {
      prompt.close();
    }
    setMobileToken(claim.mobile_token, claim);
    clearPairHash();
    try { localStorage.setItem("ark.mobile.paired_at", new Date().toISOString()); } catch { /* ignore */ }
    toast(t(claim.read_only ? "app.toast.phone_paired_read_only" : "app.toast.phone_paired_full"), "ok");
    // A hard reload is the simplest way to boot every module with the new
    // header and discard any partially loaded unauthenticated state.
    location.reload();
    return "claimed";
  } catch (err) {
    if (err.cancelled) {
      clearPairHash();
      return "ignored";
    }
    if (session?.required) {
      showPairGate(session, err.message);
      return "failed";
    }
    toast(t("app.toast.pairing_link_error", { error: err.message }), "err");
    clearPairHash();
    return "ignored";
  }
}

function clearPairHash() {
  const raw = location.hash || "";
  let cleaned = raw.replace(/([#?&])pair=[^&]*/g, "").replace(/[?&]$/, "");
  if (!cleaned || cleaned === "#" || cleaned === "#/") cleaned = "#/overview";
  try {
    history.replaceState(null, "", location.pathname + location.search + cleaned);
  } catch { /* ignore */ }
}

function showPairGate(session, error = "") {
  if (showingPairGate) return;
  showingPairGate = true;
  clear(mobileTabbar);
  document.body.classList.add("pairing-gate");
  topbar.innerHTML = "";
  appRoot.innerHTML = "";
  renderPairGate(appRoot, {
    session,
    api,
    error,
    onConnected: async (claim) => {
      setMobileToken(claim.mobile_token, claim);
      clearPairHash();
      toast(t(claim.read_only ? "app.toast.phone_paired_read_only" : "app.toast.phone_paired_full"), "ok");
      location.reload();
    },
  });
  window.ARKBoot?.finish();
  initPwa();
}

window.addEventListener("ark:mobile-auth-required", async () => {
  if (showingPairGate) return;
  const token = getMobileToken();
  if (token) clearMobileToken();
  const session = await api.mobileSession().catch(() => null);
  if (session?.required) {
    showPairGate(session, token
      ? "This pairing expired or was revoked. Generate a new QR in Settings → Mobile."
      : "");
  }
});

// The account session can expire while the page is open.  Send the browser
// back through the login page with the current hash route/fragment preserved.
window.addEventListener("ark:auth-required", () => {
  if (location.pathname.endsWith("/login")) return;
  const next = location.pathname + location.search + location.hash;
  location.assign("./login?next=" + encodeURIComponent(next));
});

async function bootWorkbench() {
  const requestedUrl = location.href;
  window.ARKBoot?.progress(2);
  const data = await api.bootstrap();
  applyBootstrap(data);
  initProfilePrefs(data.profile);
  mindNodeStore.reset();
  applyLayoutPrefs();
  document.body.classList.toggle("assistant-dock-open", Boolean(S.sessionDock));
  rememberProject();
  // After a hang the project's saved page could hang again: forget it.
  if (startGuard.safe) projectStates.drop(S.project?.id);
  if (startGuard.safe) clearSavedGraphMemory();
  // The desktop app opens a server's page without a route when it moves
  // between this computer and a server: show the project as it was left.
  let bootPlan = null;
  if (!startGuard.safe && desktopHub() && /^#?\/?$/.test(location.hash) && !parsePairHash(location.hash)) {
    bootPlan = restorePlan(projectStates.get(S.project?.id));
    if (bootPlan) {
      restoring = { project: S.project?.id };
      prepareRestore(bootPlan);
      history.replaceState(null, "", location.pathname + location.search + bootPlan.route);
    }
  }
  const route = parseHash();
  setTab(route.tab, route.sub);
  if (route.topicRef) S.topicRef = route.topicRef;
  S.workspace = route.workspace || workspaceForTab(route.tab);
  if (route.taskView) S.taskView = route.taskView;
  if (route.reviewView) S.reviewView = route.reviewView;
  if (route.tab === "editor") S.editorKey = route.editorKey || "";
  if (route.tab === "plugin") S.pluginTab = { pluginId: route.pluginId || "", tabId: route.pluginTabId || "" };
  applyViewQuery();
  applyFilterTabQuery();
  if (bootPlan?.view) S.view = bootPlan.view;
  window.ARKBoot?.progress(3);
  setupWorkbench();
  initUsageTelemetry({ getUiMode: () => getUiMode(S.session?.user || "local") });
  initLayoutPresets(data.profile);
  initProjectPrefs(data.profile, { toast });
  // The picker ranks projects by the person's own activity, which only GET
  // /api/projects carries: load it once now so the first menu is in order.
  projectsReadAt = Date.now();
  api.projects().then((list) => {
    if (Array.isArray(list?.projects)) S.projects = list.projects;
    syncReviewDot();
  }).catch(() => { /* the bootstrap list stays */ });
  await renderRoute();
  markFirstRender();
  if (bootPlan) finishRestore(S.project?.id, bootPlan);
  // An invite link (#/join/<token>) opens its Join dialog.
  maybeOpenJoin();
  mountSessionDock(ctx);
  installUnitContextMenu(ctx);
  installArkLinks(ctx); // links to this server open in the app (after unit references and plan links)
  setLocateContext(ctx);
  ctx.guidance = mountGuidance(ctx);
  window.ARKBoot?.finish();
  if (startGuard.safe) offerReopen();
  prefetchDetails();
  prefetchWorkspaces();
  prefetchViewModules();
  // Prepare offline assets after the initial view is usable.
  if (window.requestIdleCallback) requestIdleCallback(() => initPwa(), { timeout: 2000 });
  else setTimeout(() => initPwa(), 0);
  openSessionContextFromUrl(ctx, requestedUrl);
  const unitRef = new URLSearchParams(location.search).get("unit");
  if (unitRef) setTimeout(() => ctx.openUnit(unitRef), 80);
  // ?ark_open_project= / ?ark_new_project=1 (the desktop app opening a server).
  applyDesktopQuery({
    currentProjectId: () => S.project?.id,
    openProjectById: (id) => switchProject({ id, name: (S.projects || []).find((p) => p.id === id)?.name || "" }),
    openNewProject: () => openProjectModal(ctx, "new"),
    linkDesktop: () => confirmLinkDesktop({ modal: openModal, toast }),
    toast,
  });
  window.addEventListener("hashchange", onHashChange);
  window.addEventListener("hashchange", saveProjectStateSoon);
  window.addEventListener("popstate", onHashChange);
  // "System" theme preference following the OS (profile.js).
  window.addEventListener("ark:theme-applied", () => { renderTopbar(); graphs.forEach((g) => g._draw?.()); });
  // Advanced features shown/hidden: sub-tabs and page panels change.
  window.addEventListener(ADVANCED_CHANGED, () => { renderTopbar(); if (S.tab !== "settings") renderRoute({ keepScroll: true }); });
  window.addEventListener(UI_MODE_CHANGED, () => {
    applyUiModeAttr(getUiMode(S.session?.user));
    renderTopbar();
    renderMobileNav();
    renderWorkbench();
    settingsKeep.render(() => renderRoute({ keepScroll: true }));
  });
  window.addEventListener("keydown", onKeyDown);
  // Ctrl+wheel over the editor and Markdown text: its text size (text-zoom.js).
  installTextZoom();
  // The palette key (Ctrl+P by default) is also the browser's Print: claim it
  // before any other handler can stop the event, so Print never opens.
  window.addEventListener("keydown", (event) => {
    if (shortcutMatches(event, getShortcut("palette"))) event.preventDefault();
  }, true);
  window.addEventListener("beforeunload", (event) => {
    if (!editorHasDirty() && !(S.tab === "settings" && ctx.settingsPage?.mounted() && ctx.settingsPage.dirty())) return;
    event.preventDefault();
    event.returnValue = "";
  });
  document.addEventListener("pointerdown", (event) => {
    if (!S.drawerOpen || S.inspectorPane) return;
    if (event.target.closest?.(".drawer, .bm-picker-pop, .ctx-menu, .modal, .modal-backdrop, .palette-backdrop, [data-session-sidebar]")) return;
    closeInspector(ctx);
  }, true);
  window.addEventListener("resize", () => { /* graph ResizeObserver handles layout */ });
  const markActivity = () => { window.__ARK_LAST_ACTIVITY__ = Date.now(); };
  document.addEventListener("pointerdown", markActivity, true);
  document.addEventListener("keydown", markActivity, true);
  startLiveSync();
}

function applyFilterTabQuery() {
  if (new URLSearchParams(location.search).get("filter") === "infohub") S.filterTab = "infohub";
}

// A signed-in member may legitimately have no project grant yet.  Show a clear
// state instead of rendering an empty workbench or another user's data.
function renderNoProjectState() {
  cleanupPluginSlots(appRoot);
  clear(appRoot);
  const user = S.session?.user || "";
  const admin = Boolean(S.session?.is_admin);
  // Fresh server or brand-new account with no project yet:
  // show the unified Phase 1 Walkthrough in Simple mode so every new user
  // starts cleanly from Step 0 -> 1 -> 2 (create project) -> 3 -> 4 (T-0567).
  if (isSimpleMode(user || "local")) {
    const flow = currentOnboardingFlow(ctx);
    if (flow.locked) {
      setOnboardingLockAttr(true);
      syncTopbar();
      appRoot.appendChild(renderOnboardingWalkthrough(ctx, {
        onUnlock: ({ startTour = true } = {}) => {
          setOnboardingLockAttr(false);
          if (startTour) {
            try { saveOnboardingRecord(localStorage, user || "local", { tourPending: true }); } catch { /* ignore */ }
          }
          renderTopbar();
          renderRoute();
        },
      }));
      return;
    }
  }
  setOnboardingLockAttr(false);
  syncTopbar();
  appRoot.appendChild(h("div", { class: "page" },
    h("div", { class: "panel settings-panel" },
      h("div", { class: "panel-head" },
        h("h3", null, t("settings.no_project_title")),
        h("span", { class: "pill warn" }, S.session?.role || "member")), // i18n-ignore: role value, shown raw like other roles
      h("p", { class: "settings-lead" }, t("settings.no_project_hint")),
      h("div", { class: "settings-note" }, icon("info", "sm"),
        h("div", null,
          h("b", null, user ? `${user}. ` : ""),
          admin
            ? t("app.no_project_admin_hint")
            : t("settings.no_project_grant"))),
      h("div", { class: "head-actions" },
        h("button", {
          class: "primary-btn", type: "button",
          onclick: () => openProjectModal(ctx, "new"),
        }, icon("plus", "sm"), t("project.create")),
        h("button", {
          class: "ghost-btn", type: "button",
          onclick: async () => {
            try { await api.logout(); } catch { /* ignore */ }
            // Another account must not inherit this one's open feed cards or onboarding token.
            clearOnboardingTokenCache();
            clearSimpleFeedViewStates();
            location.assign("./login");
          },
        }, t("settings.sign_out"))))));
}

function applyViewQuery() {
  if (S.tab === "map") S.view = /[?&](roadmap=1|proposal=|view=roadmap)/.test(location.hash) ? "roadmap" : recallMapView(S.project?.id);
  const value = new URLSearchParams(location.search).get("view");
  if (value && ["list", "graph", "split", "outline", "timeline", "gantt", "roadmap", "board", "sessions", "gpu", "resources", "agents", "library"].includes(value)) {
    S.view = value;
    if (S.tab === "tasks" && ["sessions", "gpu", "resources", "board", "timeline", "agents", "library"].includes(value)) S.taskView = value;
  }
}

// Project palettes and reading preferences share native theme tokens.
const projectLRU = new ProjectLRUPool(3);
let cachedGlobalBootstrap = null;

function snapshotCurrentProject() {
  if (!S.project?.id) return null;
  const snap = {
    summary: { ...S.project },
    stats: S.stats,
    activity: S.activity,
    next_actions: S.nextActions,
    needs_you: S.needsYou,
    updated_at: S.updatedAt,
    dueTasks: S.dueTasks,
    overview: S.overview,
    session: S.session ? { ...S.session } : null, global_unchanged: true,
  };
  projectLRU.set(S.project.id, snap);
  return snap;
}

const prefetchScheduler = createPrefetchScheduler({
  isSlow: () => slowConnection(),
  fetchFn: async (projectId) => {
    if (!projectId || S.session?.local || projectId === S.project?.id) return;
    prefetchProject(projectId, switchRoutesFor(projectId));
    const pApi = projectApi(projectId);
    const [boot, ov] = await Promise.all([
      pApi.bootstrap().catch(() => null),
      pApi.overview({}, overviewQuery(projectId)).catch(() => null),
    ]);
    if (boot?.summary?.id === projectId) {
      const merged = mergeBootstrapWithGlobal(boot, cachedGlobalBootstrap);
      projectLRU.set(projectId, { ...merged, overview: ov || merged.overview || null });
    }
  },
});
ctx.prefetchProject = prefetchScheduler;

function applyBootstrap(raw, reset = false, { targetHash = "", keepPage = false, afterReset = null, remote = false } = {}) {
  const data = mergeBootstrapWithGlobal(raw, cachedGlobalBootstrap) || {};
  const globalSnap = extractGlobalBootstrap(data);
  if (globalSnap) cachedGlobalBootstrap = globalSnap;
  const previous = S.project?.id;
  if (previous && data?.summary?.id && previous !== data.summary.id) {
    snapshotCurrentProject();
    S._onboardingSetupState = undefined;
  }
  bootstrapProject = data?.summary ? { at: Date.now(), data } : null;
  S.project = data.summary ? { ...data.summary } : null;
  // This tab keeps showing this project until the person switches here.
  setTabProject(S.project?.id || "");
  S.projects = withKnownActivity(data.projects, S.projects) || S.projects;
  S.session = data.session || S.session;
  if (data.profile) S.profile = data.profile;
  S.org = data.org || S.org;
  if (Array.isArray(data.users)) setUserDirectory(data.users, data.profile);
  S.vocab = data.vocabulary || S.vocab;
  S.palettePresets = data.palette_presets || S.palettePresets || {};
  if (Array.isArray(data.server?.hosts)) setArkLinkHosts(data.server.hosts);
  S.stats = data.stats || S.stats;
  S.activity = data.activity || [];
  S.nextActions = data.next_actions || [];
  S.needsYou = data.needs_you || [];
  if (reset || previous !== (S.project?.id || "")) S.needsAssigned = [];
  refreshAssigned(ctx, { remote });
  refreshNeedsNew(ctx);
  S.updatedAt = data.updated_at || S.project?.updated;
  S.dueTasks = data.dueTasks || S.dueTasks || [];
  if (data.overview) S.overview = data.overview;
  if (S.project?.id) {
    projectLRU.set(S.project.id, {
      summary: { ...S.project },
      stats: S.stats,
      activity: S.activity,
      next_actions: S.nextActions,
      needs_you: S.needsYou,
      updated_at: S.updatedAt,
      dueTasks: S.dueTasks,
      overview: data.overview || (previous === S.project.id ? S.overview : null),
      session: S.session ? { ...S.session } : null, global_unchanged: true,
    });
    prefetchScheduler.markFresh(S.project.id);
  }
  if (!S.booted) { installStandby({ rerender: () => renderTopbar() }); installDiskGuard(); }
  S.booted = true;
  applyEffectiveAppearance();
  const switched = Boolean(reset || (previous && S.project?.id && previous !== S.project.id));
  if (switched && previous && previous !== S.project?.id) {
    rememberProject();
    liveSync.restart();
    // Expanded feed cards, cached units and pinned orders belong to the
    // project left; the next page opens them fresh.
    clearSimpleFeedViewStates();
    // View plugins: session write grants end; "project" event subscribers hear it.
    window.dispatchEvent(new CustomEvent("ark:project-switched", { detail: { id: S.project?.id || "", name: S.project?.name || "" } }));
  }
  if (switched) {
    // A topic of the previous project means nothing here.
    S.topicRef = "";
    S.topicTrail = [];
    S.taskSessions = [];
    S.sessionsLoaded = false;
    S.selectedSessionId = null;
    if (keepPage) {
      syncTopbar();
      if (S.tab === "settings" && previous && previous !== S.project?.id) renderRoute({ keepScroll: true });
      if (typeof afterReset === "function") afterReset();
      return;
    }
    if (typeof afterReset === "function") afterReset();
    if (targetHash) {
      if (location.hash !== targetHash) history.pushState(null, "", targetHash);
      const route = parseHash();
      setTab(route.tab, route.sub);
      S.workspace = route.workspace || workspaceForTab(route.tab);
      if (route.taskView) S.taskView = route.taskView;
      if (route.reviewView) S.reviewView = route.reviewView;
      if (route.tab === "editor") S.editorKey = route.editorKey || "";
      if (route.tab === "plugin") S.pluginTab = { pluginId: route.pluginId || "", tabId: route.pluginTabId || "" };
      renderRoute();
      return;
    }
    // Back to a project seen before: its page as it was left.
    const plan = restorePlan(projectStates.get(S.project?.id));
    if (plan) {
      applyRestorePlan(plan, { push: true });
      return;
    }
    setTab("overview");
    history.pushState(null, "", "#/overview");
    renderRoute();
  }
}

// ------------------------------------------------------------ project switch
// Clicking another project switches seamlessly (T-0241 / T-0242):
//   - Warm hit (in 3-project LRU pool): 0ms optimistic switch with subtle
//     picker busy indicator, followed by silent slim POST /api/projects/open
//     revalidation guarded by switchSeq + projectId.
//   - Cold miss: slim POST /api/projects/open (with global_etag) in parallel
//     with SWITCH_ROUTES prefetch.  The latest click always wins.
const SWITCH_ROUTES = ["/api/project/overview", "/api/skills/setup/state", "/api/workspace/info"];
let switchSeq = 0;

async function switchProject(project, { beforeOpen = null, afterOpen = null, targetHash = "", keepPage = false, silent = false } = {}) {
  const seq = ++switchSeq;
  // Back to the shown project while another switch is on its way counts as
  // a switch too: that one already stopped the page.
  const same = project.id === S.project?.id && !document.body.classList.contains("project-switching");
  const prevSnapshot = !same ? snapshotCurrentProject() : null;
  // The page being left, for when the person comes back (before the menu
  // closes the inspector).
  if (!same && !keepPage && !document.body.classList.contains("project-switching")) saveProjectState();
  beforeOpen?.(project);
  const warm = !same ? projectLRU.get(project.id) : null;
  const openBody = { id: project.id, ...(cachedGlobalBootstrap?.global_etag ? { global_etag: cachedGlobalBootstrap.global_etag } : {}) };

  if (warm) {
    // SWR 0ms optimistic path: render immediately without locking the UI!
    showPickerBusy(project);
    ++loadSeq;
    if (!keepPage) destroyVisuals();
    if (!S.session?.local) prefetchProject(project.id, switchRoutesFor(project.id));
    applyBootstrap(warm, true, { targetHash, keepPage, afterReset: () => afterOpen?.(project) });
    try {
      const data = await api.openProject(openBody);
      if (seq !== switchSeq || S.project?.id !== project.id) return;
      clearPickerBusy();
      const prevSettingsKey = S.tab === "settings" ? settingsViewKey(S) : "";
      const changed = (data.updated_at && data.updated_at !== S.updatedAt)
        || (Array.isArray(data.needs_you) && data.needs_you.length !== (S.needsYou || []).length);
      applyBootstrap(data, false, { keepPage });
      const settingsChanged = Boolean(prevSettingsKey && settingsViewKey(S) !== prevSettingsKey);
      if ((changed && !keepPage) || (settingsChanged && S.tab === "settings")) renderRoute({ keepScroll: true });
    } catch (err) {
      if (seq !== switchSeq) return;
      dropProjectPrefetch(project.id);
      clearPickerBusy();
      if (prevSnapshot && S.project?.id === project.id) {
        applyBootstrap(prevSnapshot, true, { keepPage });
      }
      toast(err.message, "err");
    }
    return;
  }

  if (!same) {
    if (keepPage) showPickerBusy(project);
    else showSwitching(project);
    // Nothing of the old project keeps running while the new one loads.
    ++loadSeq;
    if (!keepPage) destroyVisuals();
    // A first visit lands on Home: read its data in parallel with the open.
    // (A local server has one current project for every tab: nothing to gain.)
    if (!S.session?.local && !projectStates.get(project.id)?.route) prefetchProject(project.id, switchRoutesFor(project.id));
  }
  try {
    const data = await api.openProject(openBody);
    if (seq !== switchSeq) return;
    if (keepPage) clearPickerBusy();
    else endSwitching();
    applyBootstrap(data, !same, { targetHash, keepPage, afterReset: () => afterOpen?.(project) });
    if (!silent) toast(t("project.toast.opened", { name: project.name }), "ok");
  } catch (err) {
    if (seq !== switchSeq) return;
    dropProjectPrefetch(project.id);
    if (keepPage) clearPickerBusy();
    else endSwitching();
    if (!same) {
      // Back to the project this tab still shows.
      syncTopbar();
      if (!keepPage) renderRoute({ keepScroll: true });
    }
    toast(err.message, "err");
  }
}

function showPickerBusy(project) {
  const picker = topbar.querySelector(".project-picker");
  if (!picker) return;
  picker.setAttribute("aria-busy", "true");
  picker.querySelector(".p-name").textContent = project.name || t("common.project");
  picker.querySelector(".project-dot")?.classList.toggle("demo", Boolean(project.demo));
}

function clearPickerBusy() {
  topbar.querySelector(".project-picker")?.removeAttribute("aria-busy");
}

function showSwitching(project) {
  document.body.classList.add("project-switching");
  showPickerBusy(project);
}

function endSwitching() {
  document.body.classList.remove("project-switching");
  clearPickerBusy();
}

// ------------------------------------------------------------ review badges
// The project selector shows a dot while another project has Needs you
// cards new for the person (GET /api/projects review_new; the cards in the
// picker show the counts).  The list is read again when the page comes
// back into view and every few minutes while it is shown.
const PROJECTS_REFRESH_MS = 3 * 60 * 1000;
let projectsReadAt = 0;

function syncReviewDot(picker = topbar.querySelector(".project-picker")) {
  if (!picker) return;
  const n = otherProjectsNew(S.projects, S.project?.id, projectPrefs.get());
  let dot = picker.querySelector(".project-new-dot");
  if (!dot && n) {
    dot = h("span", { class: "project-new-dot", "aria-hidden": "true" });
    picker.querySelector(".p-name")?.after(dot);
  }
  if (dot) dot.hidden = !n;
  picker.dataset.reviewNew = String(n);
  const name = S.project?.name || t("common.project");
  const note = n ? t("app.menu.projects_new", { n }) : "";
  picker.title = [S.project?.path || name, note].filter(Boolean).join("\n");
  picker.setAttribute("aria-label", [`${t("app.menu.projects")}: ${name}`, note].filter(Boolean).join(". "));
}

function refreshProjectList({ force = false } = {}) {
  if (!S.booted || document.hidden || (!force && Date.now() - projectsReadAt < 30000)) return;
  projectsReadAt = Date.now();
  api.projects().then((list) => {
    if (!Array.isArray(list?.projects)) return;
    S.projects = list.projects;
    syncReviewDot();
  }).catch(() => { /* keep the known list */ });
}

document.addEventListener("visibilitychange", () => { if (!document.hidden) refreshProjectList(); });
startSessionNotices(ctx);
// Sessions waiting on the person are part of Needs you (agent-questions-ui.js).
watchAgentQuestions(ctx, () => {
  document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { ctx, remote: true } }));
  syncNeedsBadge();
});
setInterval(() => refreshProjectList({ force: true }), PROJECTS_REFRESH_MS);
// POST /api/needs/seen answered with this project's new counts (needs-ui.js).
window.addEventListener(PROJECTS_LISTED, () => syncReviewDot());
window.addEventListener(PROJECT_PREFS_CHANGED, () => syncReviewDot());
// Agents' replies to messages change no unit, so no delta reaches the
// views: any other write, and reading a conversation (agent-conversation.js),
// re-reads the reply notices (Needs you, the Home badge), debounced.
let repliesTimer = 0;
let repliesRemote = true;
function refreshRepliesSoon({ remote = true } = {}) {
  repliesRemote = repliesRemote && remote;
  clearTimeout(repliesTimer);
  repliesTimer = setTimeout(() => {
    const isRemote = repliesRemote;
    repliesRemote = true;
    if (S.booted && document.visibilityState !== "hidden") refreshReplies(ctx, { remote: isRemote });
  }, 1200);
}
// Also after this tab's writes: a reply from elsewhere may come in the same moment.
window.addEventListener("ark:revision", () => refreshRepliesSoon({ remote: true }));
window.addEventListener(CONVERSATION_READ, () => refreshRepliesSoon({ remote: false }));
window.addEventListener(REVIEW_SEEN, (event) => {
  const { project, counts } = event.detail || {};
  if (!project) return;
  S.projects = withReviewBadge(S.projects, project, counts);
  window.dispatchEvent(new CustomEvent(PROJECTS_LISTED));
});
window.addEventListener(SESSION_NOTICES, (event) => {
  const detail = event.detail || {};
  if (!detail.project || !detail.loaded) return;
  const b = noticeBubble(detail.items, detail.prefs);
  const next = withSessionUnread(S.projects, detail.project, { waiting: b.waiting, errors: b.errors, done: b.done });
  if (next !== S.projects) {
    S.projects = next;
    window.dispatchEvent(new CustomEvent(PROJECTS_LISTED));
  }
});

// ------------------------------------------------------------ project state
// Each project's page as the person left it (project-state-model.js): saved
// on a switch, when the page is hidden and, debounced, while they work;
// restored when they switch back (and, in the desktop app, when a page of
// this server opens without a route: the app moving between servers).
const projectStates = createProjectStateStore({
  storage: (() => { try { return localStorage; } catch { return null; } })(),
  user: () => S.session?.user || "",
});
let restoring = null;       // { project } while a restore finishes (no saves meanwhile)
let saveTimer = 0;
const scrolled = new Set(); // elements the person scrolled (scroll positions to keep)

function captureProjectState() {
  if (!S.booted || !S.project?.id || showingPairGate) return null;
  const body = S.drawerOpen && S.detail ? document.querySelector(".drawer:not(.inspector-empty) .drawer-body") : null;
  const scrolls = [];
  for (const el of scrolled) {
    if (!el.isConnected || !appRoot.contains(el)) { scrolled.delete(el); continue; }
    if (!(el.scrollTop > 0) || scrolls.length >= 6) continue;
    const sel = scrollSelector(el.tagName, el.classList);
    if (!sel) continue;
    const index = [...appRoot.querySelectorAll(sel)].indexOf(el);
    if (index >= 0) scrolls.push({ sel, index, top: el.scrollTop });
  }
  let graphLayout = "";
  try { graphLayout = localStorage.getItem("ark.graphLayout") || ""; } catch { /* storage disabled */ }
  return {
    v: 1,
    route: restorableRoute(location.hash),
    view: S.view,
    graphLayout,
    unit: S.drawerOpen && S.detail && !S.multi
      ? { ref: S.detail.uid || S.detail.id, floating: Boolean(S.drawerFloating), scroll: body?.scrollTop || 0 } : null,
    sessions: {
      selected: S.selectedSessionId || "", query: S.sessionQuery || "", filter: S.sessionFilter || "",
      groupBy: S.sessionGroupBy || "", railTab: S.sessionRailTab || "", threadMode: S.sessionThreadMode || "",
    },
    cameras: getMindSettings().rememberPositions !== false ? projectCameras(graphCameraEntries(), S.project.id) : {},
    scrollY: window.scrollY || 0,
    scrolls,
  };
}

function saveProjectState() {
  clearTimeout(saveTimer);
  if (restoring || document.body.classList.contains("project-switching")) return;
  const snapshot = captureProjectState();
  if (snapshot) projectStates.put(S.project.id, snapshot);
}

function saveProjectStateSoon() {
  clearTimeout(saveTimer);
  saveTimer = setTimeout(saveProjectState, 1500);
}

document.addEventListener("scroll", (event) => {
  if (event.target instanceof Element && appRoot.contains(event.target)) scrolled.add(event.target);
  saveProjectStateSoon();
}, { capture: true, passive: true });
window.addEventListener("ark:selection", saveProjectStateSoon);
window.addEventListener("pagehide", saveProjectState);
document.addEventListener("visibilitychange", () => { if (document.hidden) saveProjectState(); });

// Lightweight state first (route, view, cameras, session list), so the page
// paints at once; the inspector and the scroll positions follow it.
function prepareRestore(plan) {
  if (plan.graphLayout) {
    try { localStorage.setItem("ark.graphLayout", plan.graphLayout); } catch { /* storage disabled */ }
  }
  if (getMindSettings().rememberPositions !== false) seedGraphCameras(plan.cameras);
  Object.assign(S, sessionPatch(plan.sessions));
}

function applyRestorePlan(plan, { push = false } = {}) {
  const project = S.project?.id;
  restoring = { project };
  prepareRestore(plan);
  history[push ? "pushState" : "replaceState"](null, "", plan.route);
  const route = parseHash();
  if (route.tab === "editor") S.editorKey = route.editorKey || "";
  if (route.tab === "plugin") S.pluginTab = { pluginId: route.pluginId || "", tabId: route.pluginTabId || "" };
  setTab(route.tab, route.sub);
  if (route.topicRef) S.topicRef = route.topicRef;
  S.workspace = route.workspace || workspaceForTab(route.tab);
  if (route.taskView) S.taskView = route.taskView;
  if (route.reviewView) S.reviewView = route.reviewView;
  if (plan.view) S.view = plan.view;
  renderRoute().then(() => finishRestore(project, plan), () => { restoring = null; });
}

async function finishRestore(project, plan) {
  const current = () => S.project?.id === project && restoring?.project === project;
  try {
    if (!current()) return;
    if (plan.unit) {
      // A unit deleted meanwhile just stays closed (quiet: no error toast).
      await ctx.openUnit(plan.unit.ref, null, { quiet: true, forceFloating: plan.unit.floating || undefined });
      if (!current()) return;
      if (S.detail?.id != null) for (const graph of graphs) if (isProjectGraph(graph) && graph.byId?.has(S.detail.id)) graph.setSelected(S.detail.id);
    }
    // Lists fill in as their data arrives: try a few times.
    for (const wait of [0, 200, 800]) {
      await new Promise((resolve) => setTimeout(resolve, wait));
      if (!current()) return;
      if (plan.scrollY && Math.abs(window.scrollY - plan.scrollY) > 2) window.scrollTo({ top: plan.scrollY });
      for (const item of plan.scrolls || []) {
        const el = appRoot.querySelectorAll(item.sel)[item.index];
        if (el && Math.abs(el.scrollTop - item.top) > 2) el.scrollTop = item.top;
      }
      const body = plan.unit?.scroll ? document.querySelector(".drawer:not(.inspector-empty) .drawer-body") : null;
      if (body && Math.abs(body.scrollTop - plan.unit.scroll) > 2) body.scrollTop = plan.unit.scroll;
    }
  } finally {
    if (restoring?.project === project) restoring = null;
  }
}

// render: false updates the counts and the top bar only (a comment in the
// open details panel must not redraw the page under it).
function applyProject(data, { render = true } = {}) {
  if (data.summary) S.project = mergeProjectSummary(S.project, data.summary);
  applyEffectiveAppearance();
  S.stats = data.stats || S.stats;
  S.activity = data.activity || S.activity;
  S.nextActions = data.next_actions || S.nextActions;
  S.needsYou = data.needs_you || S.needsYou;
  refreshAssigned(ctx);
  refreshNeedsNew(ctx);
  syncTopbar();
  if (render) renderRoute({ keepScroll: true });
}

// Mind card widths and pinned images: per project for this person.
const mindNodeStore = createMindNodeStore({
  projectId: () => S.project?.id,
  loadEntry: mindLayoutEntry,
  saveEntry: saveMindLayoutEntry,
  storage: (() => { try { return localStorage; } catch { return null; } })(),
});
setMindNodeStore(mindNodeStore);
window.addEventListener("pagehide", () => mindNodeStore.flush());
// A fresher account profile (profile.js refreshAccountPrefs) may carry other
// Mind card widths and pins, or another device's Home layout: adopt them.
window.addEventListener(PROFILE_REFRESHED, () => {
  mindNodeStore.reset();
  // Only after Home rendered: the boot profile refresh must not race the first route.
  if ((S.tab === "overview" && document.querySelector(".ov-page")) || (S.tab === "myboard" && document.querySelector(".mb-simple-wrap"))) renderRoute({ keepScroll: true });
});

// Project style/palette, graph physics, line ends and display settings, with personal overrides on top.
function applyEffectiveAppearance() {
  const effective = resolveAppearance(S.project?.settings, appearanceOverrides());
  setActiveGraphPhysics(effective.graph);
  setActiveGraphArrows(effective.arrows);
  const before = getMindSettings();
  const after = setActiveGraphDisplay(effective.graph_display.values);
  if (before.rememberPositions !== false && after.rememberPositions === false) {
    clearGraphMemoryCache();
  }
  // Agent presence is an overlay (graph-presence.js): toggling it redraws
  // no graph and relayouts nothing.
  const drawn = ({ agentPresence: _presence, ...rest }) => JSON.stringify(rest);
  if (drawn(before) !== drawn(after)) {
    // Alignment, auto layout and images change the Mind layout itself.
    for (const graph of graphs) {
      if (graph.layout === "mind") graph._applyLayout?.(false);
      else graph._draw?.();
    }
    window.dispatchEvent(new CustomEvent("ark:graph-display", { detail: after }));
  }
  if (before.agentPresence !== after.agentPresence) setPresenceEnabled(after.agentPresence);
  // The project's marker groups (Settings › Appearance › Node markers).
  if (setMarkerGroups(S.project?.settings?.markers)) for (const graph of graphs) graph._draw?.();
  if (!isStylePreviewLocked()) applyEffectiveStyle({ style: effective.style, palette: effective.palette });
}

window.addEventListener(APPEARANCE_CHANGED, () => {
  applyEffectiveAppearance();
  for (const graph of graphs) graph._draw?.();
});

function applySettings(data) {
  if (data.summary) S.project = mergeProjectSummary(S.project, data.summary);
  if (data.settings) S.project = { ...S.project, settings: data.settings };
  if (data.updated_at) S.project = { ...S.project, updated: data.updated_at };
  applyEffectiveAppearance();
  renderTopbar();
}

function offerReopen() {
  const target = reopenTarget(startGuard.previousUrl, location.href);
  toast(t(startGuard.reason === "param" ? "app.safe_start.param" : "app.safe_start.recovered"), "", {
    duration: 15000,
    action: target ? { label: t("app.safe_start.reopen"), onClick: () => location.assign(target) } : null,
  });
}

// -------------------------------------------------------------------- route
function safeDecodeURIComponent(value) {
  try { return decodeURIComponent(String(value || "")); } catch { return String(value || ""); }
}

function parseHash() {
  // A query after the route (#/settings?settings=gpu) is read by the view.
  const raw = (location.hash || "").replace(/^#\/?/, "").split("?")[0].trim();
  if (!raw) return { tab: "overview", sub: "story", workspace: "home" };
  const parts = raw.split("/");
  const workspace = parts[0];
  if (workspace === "home") {
    return { tab: "overview", sub: "story", workspace: "home" };
  }
  // The person's board across projects (views/myboard.js).
  if (workspace === "myboard") return { tab: "myboard", sub: "story", workspace: "home" };
  if (workspace === "research") {
    const view = parts[1] || "story";
    if (view === "idea" || view === "capture") return { tab: "ideas", sub: "story", workspace };
    if (view === "graph") return { tab: "map", sub: "story", workspace: "map" };
    if (view === "review") return { tab: "review", sub: "story", workspace, reviewView: reviewView(parts[2]) };
    const stage = PLAN_SUBS.includes(view) ? view : "story";
    if (stage === "topic" && parts[2]) {
      return { tab: "plan", sub: stage, workspace, topicRef: safeDecodeURIComponent(parts[2]) };
    }
    return { tab: "plan", sub: stage, workspace };
  }
  if (workspace === "map") return { tab: "map", sub: "story", workspace: "map" };
  if (workspace === "execute") {
    if (parts[1] === "files") return { tab: "editor", sub: "story", workspace: "editor", editorKey: "" };
    // Home is the message center (home-flags.js): Execute opens Runs first.
    const view = EXECUTE_VIEW_ALIASES[parts[1]] || (homeIsBoard() ? "sessions" : "board");
    return { tab: "tasks", sub: "story", taskView: view, workspace };
  }
  if (workspace === "output") {
    return { tab: parts[1] === "distribution" ? "distribution" : "production", sub: "story", workspace };
  }
  if (workspace === "assistant") return { tab: "chat", sub: "story", workspace };
  if (workspace === "settings") return { tab: "settings", sub: "story", workspace };
  if (workspace === "editor") {
    return { tab: "editor", sub: "story", workspace, editorKey: keyFromRoute(parts.slice(1).join("/")) };
  }
  if (workspace === "plugin" && parts[1]) {
    return {
      tab: "plugin",
      sub: "story",
      workspace: "plugin",
      pluginId: safeDecodeURIComponent(parts[1]),
      pluginTabId: parts[2] ? safeDecodeURIComponent(parts[2]) : "",
    };
  }
  const known = ["overview", "ideas", "plan", "map", "tasks", "production", "distribution", "chat", "settings"];
  if (!known.includes(workspace)) {
    return { tab: "overview", sub: "story", workspace: "home" };
  }
  const sub = workspace === "plan" && PLAN_SUBS.includes(parts[1]) ? parts[1] : "story";
  return { tab: workspace, sub, workspace: workspaceForTab(workspace) };
}

let pairClaimBusy = false;

// <server>/#/join/<token>: an invite link opened while signed in (signed
// out, the login page shows it first and keeps the hash through sign-in).
let joinBusy = false;
function maybeOpenJoin() {
  const token = parseJoinHash(location.hash);
  if (!token) return false;
  if (joinBusy) return true;
  joinBusy = true;
  // The token leaves the address bar and the history at once.
  try { history.replaceState(null, "", location.pathname + location.search + "#/home"); } catch { /* ignore */ }
  openJoinDialog(token, {
    onJoined: async (project, result) => {
      if (result && result.already_member === false) toast(t("join.joined", { project: project.name || "" }), "ok");
      api.projects().then((list) => { if (Array.isArray(list?.projects)) S.projects = list.projects; }).catch(() => {});
      await switchProject({ id: project.id, name: project.name || "" });
    },
    onDone: () => { joinBusy = false; },
  });
  return true;
}

async function onHashChange() {
  if (maybeOpenJoin()) return;
  // A QR scanned while this PWA/WebView is already open changes only the hash.
  // Claim it here too; otherwise the old (possibly read-only) mobile token
  // would survive and a newly scanned full-access QR would appear ignored.
  const pairToken = parsePairHash(location.hash);
  if (pairToken && !pairClaimBusy) {
    pairClaimBusy = true;
    try {
      await claimPairCode(pairToken, null);
    } finally {
      pairClaimBusy = false;
    }
    return;
  }
  const route = parseHash();
  if (route.tab === "editor" && S.tab === "editor") {
    if ((route.editorKey || "") !== (S.editorKey || "")) {
      S.editorKey = route.editorKey || "";
      renderCurrentOnly();
    }
    return;
  }
  if (route.tab === "editor") S.editorKey = route.editorKey || "";
  // Back/forward between topics stays inside the Topics page.
  if (route.tab === "plan" && S.tab === "plan" && ctx.topicPage?.mounted() && ctx.topicPage.openRoute(route)) return;
  if (route.topicRef && route.topicRef !== S.topicRef) {
    S.topicRef = route.topicRef;
    if (S.tab === "plan" && S.sub === "topic") {
      renderCurrentOnly();
      return;
    }
  }
  if (route.tab === S.tab
      && (route.tab !== "plan" || route.sub === S.sub)
      && (route.tab !== "plugin" || (route.pluginId === S.pluginTab?.pluginId && (route.pluginTabId || "") === (S.pluginTab?.tabId || "")))
      && (!route.taskView || route.taskView === S.taskView)
      && (!route.reviewView || route.reviewView === reviewView(S.reviewView))
      && (route.workspace || workspaceForTab(route.tab)) === S.workspace) return;
  setTab(route.tab, route.sub);
  S.workspace = route.workspace || workspaceForTab(route.tab);
  if (route.tab === "plugin") S.pluginTab = { pluginId: route.pluginId || "", tabId: route.pluginTabId || "" };
  if (route.taskView) S.taskView = route.taskView;
  if (route.reviewView) S.reviewView = route.reviewView;
  applyViewQuery();
  applyFilterTabQuery();
  renderRoute();
}

// `filters` (optional) replaces the target tab's filters, e.g. Home's
// "View history" opens the Map filtered to every needs: tag.
// Open the Map's graph with `uid` shown (even when the filters hide it),
// selected, centred and open in the inspector.  The Map view loads lazily
// the first time; an open Map graph is updated in place.
async function locateInMap(ref) {
  const uid = String(ref ?? "").trim();
  if (!uid || !S.project) return;
  // The command palette and dialogs give way to the Map.
  paletteEl?.closePalette?.();
  document.getElementById("overlay-root")?.querySelectorAll(".modal-backdrop").forEach((el) => el.remove());
  S.mapReveal = revealList(uid);
  S.mapFocus = uid;
  const graph = graphs.find((item) => item.opts?.mapGraph && item.host?.isConnected);
  if (S.tab === "map" && S.view === "graph" && graph) {
    await applyFiltersIncremental({ silent: true, repaintRail: false });
    focusLocated(ctx, graph, uid);
    return;
  }
  if (S.tab === "map") ctx.setView("graph");
  else navigate("map", null, null, { view: "graph" });
}

function revealUnitInView(ref) {
  const uid = String(ref ?? "").trim();
  if (!uid) return false;
  const onScreen = (el) => Boolean(el?.isConnected && el.getClientRects().length);
  let shown = false;
  for (const graph of graphs) {
    if (graph.opts?.backdrop || !onScreen(graph.host)) continue;
    if (graph.locate?.(uid)) shown = true;
  }
  // Cards and rows of DOM views carry data-unit-ref (links in text do too).
  const selector = `[data-unit-ref="${CSS.escape(uid)}"]`;
  const el = [...document.querySelectorAll(selector)]
    .find((node) => !node.closest("a, .rich, .drawer, #overlay-root, .modal-backdrop") && onScreen(node));
  if (el) {
    el.scrollIntoView({ block: "nearest", behavior: "smooth" });
    el.classList.remove("unit-link-flash");
    void el.offsetWidth; // restart the animation
    el.classList.add("unit-link-flash");
    setTimeout(() => el.classList.remove("unit-link-flash"), 2000);
    shown = true;
  }
  return shown;
}

function navigate(tab, sub = null, filters = null, opts = null) {
  const replace = Boolean(opts && typeof opts === "object" && opts.replace);
  if (!guardDemoPreview(ctx, { tab })) return;
  if (!(opts && typeof opts === "object" && opts.force) && tab !== "settings"
      && confirmLeaveDirtySettings(() => navigate(tab, sub, filters, { ...(opts || {}), force: true }))) return;
  if (tab === "plan" && !PLAN_SUBS.includes(sub)) sub = S.sub || "story";
  setTab(tab, sub);
  if (tab === "map") S.view = opts?.view || (filters ? "graph" : (/[?&](roadmap=1|proposal=|view=roadmap)/.test(opts?.hash || location.hash) ? "roadmap" : recallMapView(S.project?.id)));
  if (filters) { S.filters = { ...emptyFilters(), ...filters }; persistFilters(); }
  S.workspace = workspaceForTab(tab);
  const hash = opts && typeof opts === "object" && opts.hash ? String(opts.hash) : workspaceHashForRoute(tab, sub);
  if (location.hash !== hash) {
    if (replace) history.replaceState(null, "", hash);
    else history.pushState(null, "", hash);
  }
  window.scrollTo({ top: 0, behavior: "smooth" });
  renderRoute();
}

function renderWorkspaceBar(host) {
  const workspace = workspaceForTab(S.tab);
  let options = [];
  let onSelect = null;
  if (workspace === "research") {
    options = [["capture", t("stage.capture")], ["plan", t("nav.plan")], ["graph", t("view.graph")]];
    onSelect = (value) => navigateWorkspace("research", value);
  } else if (workspace === "output") {
    options = [["assets", t("production.assets")], ["distribution", t("nav.distribution")]];
    onSelect = (value) => navigateWorkspace("output", value);
  }
  if (!options.length) return;
  const active = workspace === "research"
    ? (S.tab === "plan" ? "plan" : S.tab === "map" ? "graph" : "capture")
    : (S.tab === "distribution" ? "distribution" : "assets");
  const nav = h("nav", { class: "workspace-subnav", "aria-label": t("app.workspace_views", { name: workspaceLabel(workspace) }) },
    options.map(([id, label]) => h("button", {
      class: `workspace-view ${active === id ? "on" : ""}`.trim(),
      type: "button", "data-workspace-view": id,
      "aria-current": active === id ? "page" : undefined,
      onclick: () => onSelect(id),
    }, label)));
  host.appendChild(h("div", { class: "workspace-bar" },
    h("span", { class: "workspace-kicker" }, workspaceLabel(workspace)),
    nav));
}

function paintFiltersNow() {
  persistFilters();
  const rail = document.querySelector(".rail");
  if (!rail) return;
  // renderFilterRail keeps the scroll offset, focus and open groups itself.
  renderFilterRail(rail, ctx);
}

function syncImmersiveMode() {
  const onboardingLocked = document.documentElement?.dataset?.onboardingLock === "1";
  setImmersiveMode(S.tab === "myboard" || S.tab === "home" || onboardingLocked);
}
window.addEventListener("ark:onboarding-lock", () => syncImmersiveMode());

function reuseLockedWalkthrough(preloaded = null) {
  const wt = S.tab === "overview" ? appRoot.querySelector?.('[data-onboarding-walkthrough="1"]') : null;
  if (!wt?.__refreshWalkthrough || !currentOnboardingFlow(ctx).locked) return false;
  if (preloaded) Object.assign(S, preloaded);
  return Boolean(wt.__refreshWalkthrough({ relocalize: true }));
}
async function renderRoute({ keepScroll = false, preloaded = null } = {}) {
  if (!S.project) { renderNoProjectState(); return; }
  const demoPreview = isDemoPreviewActive(ctx); setDemoPreviewAttr(demoPreview);
  if (demoPreview && !isAllowedInDemoPreview({ tab: S.tab })) return navigateWorkspace("home", { replace: true });
  document.body.dataset.tab = S.tab;
  rememberRouteSubtab(S);
  // Auto-collapse left/right/bottom sidebars on full-bleed Global MyBoard
  // or first-run onboarding lock without mutating persisted workbench visibility (T-0240/T-0446).
  syncImmersiveMode();
  sessionSidebar?.syncRouteScope?.();
  if (!filtersActive(S.filters)) {
    S.graphBase = null;
    S.unitsBase = null;
  }
  const scrollY = window.scrollY;
  const seq = ++loadSeq;
  preloadView(S.tab);
  destroyVisuals();
  if (topbar.dataset.workspace !== workspaceForTab(S.tab) || topbar.dataset.tab !== S.tab) renderTopbar();
  syncTopbar();
  if (reuseLockedWalkthrough(preloaded)) { renderWorkbench(); return; }
  const filterTab = ["ideas", "plan", "map"].includes(S.tab);
  // Workbench shell (desktop): the filter rail is the "Filters" view of
  // whichever sidebar/panel holds it; the page keeps a single column.
  const shellRail = shellActive() && filterTab;
  const hasRail = !shellActive() && filterTab && S.filtersVisible !== false;
  document.body.classList.toggle("rail-hidden", !hasRail);
  cleanupPluginSlots(appRoot);
  clear(appRoot);
  if (demoPreview && S.tab !== "overview") appRoot.appendChild(demoPreviewBanner(ctx));
  const filtersHost = viewHost("filters");
  if (filtersHost) clear(filtersHost);
  const content = h("div", { class: "content" });
  let rail = null;
  if (shellRail) {
    const infoMode = S.tab === "ideas" && S.filterTab === "infohub";
    rail = h("aside", { class: `rail ${infoMode ? "info-rail" : ""}`.trim() });
    filtersHost.appendChild(rail);
    appRoot.appendChild(h("div", { class: "workspace no-rail" }, content));
    renderFilterRail(rail, ctx);
  } else if (hasRail) {
    const infoMode = S.tab === "ideas" && S.filterTab === "infohub";
    rail = h("aside", { class: `rail ${S.railOpen ? "open" : ""} ${infoMode ? "info-rail" : ""}`.trim() });
    const workspace = h("div", { class: `workspace ${infoMode ? "info-mode" : ""}`.trim() }, rail, content);
    const railResizer = h("div", { class: "rail-resizer", title: t("app.resize_filters") });
    railResizer.addEventListener("pointerdown", (e) => {
      e.preventDefault();
      const startX = e.clientX;
      const startW = S.railWidth;
      const move = (ev) => {
        S.railWidth = Math.round(Math.max(220, Math.min(470, startW + ev.clientX - startX)));
        document.documentElement.style.setProperty("--rail-w", `${S.railWidth}px`);
      };
      const up = () => {
        localStorage.setItem("ark.railWidth", String(S.railWidth));
        window.removeEventListener("pointermove", move);
        window.removeEventListener("pointerup", up);
      };
      window.addEventListener("pointermove", move);
      window.addEventListener("pointerup", up);
    });
    workspace.appendChild(railResizer);
    appRoot.appendChild(workspace);
    renderFilterRail(rail, ctx);
    if (S.railOpen) {
      const backdrop = h("div", { class: "rail-backdrop", onclick: () => { S.railOpen = false; rail.classList.remove("open"); backdrop.remove(); } });
      appRoot.appendChild(backdrop);
    }
  } else {
    appRoot.appendChild(content);
  }
  renderWorkbench();
  if (!preloaded) content.appendChild(h("div", { class: "loading", style: { paddingTop: "12vh" } }, h("span", { class: "spinner" }), t("action.loading")));
  try {
    const data = preloaded || await loadRouteData();
    if (seq !== loadSeq) return;
    Object.assign(S, data);
    if (S.tab === "overview" && data.project) S.project = { ...S.project, ...data.project };
    syncTopbar();
    // Do not rebuild the topbar again after the async route load: doing so can
    // replace a tab button between pointerdown and click (lost navigation) and
    // makes the active tab visibly flicker. The topbar was already rendered at
    // the start of this route change.
    if (rail) renderFilterRail(rail, ctx);
    cleanupPluginSlots(content);
    clear(content);
    mountMainSlots(content, "main.top");
    const viewHost = h("div", { class: "workspace-view-host" });
    content.appendChild(viewHost);
    await renderCurrentView(viewHost);
    if (seq !== loadSeq) {
      cleanupPluginSlots(content);
      return;
    }
    mountMainSlots(content, "main.bottom");
    showInspectorPlaceholder(ctx);
    // Selection-following views (Local graph) re-read the route's focus.
    window.dispatchEvent(new CustomEvent("ark:selection"));
    if (!keepScroll) window.scrollTo({ top: 0 });
    else window.scrollTo({ top: scrollY });
    const activePluginTab = S.tab === "plugin" ? resolvePluginNavTab(S.pluginTab?.pluginId, S.pluginTab?.tabId) : null;
    const tabTitle = activePluginTab ? pluginNavTabTitle(activePluginTab, getLang()) : t(`nav.${S.tab === "plan" ? S.sub : S.tab}`);
    document.title = `ARK Studio · ${S.project?.name || "Studio"} · ${tabTitle}`;
  } catch (err) {
    if (seq !== loadSeq) {
      cleanupPluginSlots(content);
      return;
    }
    cleanupPluginSlots(content);
    clear(content);
    content.appendChild(h("div", { class: "page" }, h("div", { class: "empty", style: { marginTop: "8vh" } },
      h("b", null, t("error.load")),
      h("div", null, err.message),
      h("button", { class: "btn primary", style: { marginTop: "10px" }, onclick: () => renderRoute() }, t("action.retry")))));
  }
}

function cleanupMainSlots(container) {
  if (!container) return;
  cleanupPluginSlots(container);
  for (const host of container.querySelectorAll(".ark-main-slot-host")) host.remove();
}

function mountMainSlots(content, target) {
  if (!content) return;
  const slots = pluginMainSlots(target, ctx);
  if (!slots.length) return;
  const host = h("div", {
    class: `ark-main-slot-host ark-main-slot-${target.replace(/\./g, "-")}`,
    dataset: { slot: target },
  }, ...slots.map((s) => s.el));
  if (target === "main.top") content.prepend(host);
  else content.appendChild(host);
}

function syncMainSlotsInPlace() {
  const content = appRoot.querySelector(".content");
  if (!content) return;
  cleanupMainSlots(content);
  mountMainSlots(content, "main.top");
  mountMainSlots(content, "main.bottom");
}

function renderCurrentOnly() {
  destroyVisuals(); syncTopbar();
  if (reuseLockedWalkthrough()) { showInspectorPlaceholder(ctx); renderWorkbench(); return; }
  const content = appRoot.querySelector(".content");
  if (!content) { renderRoute({ keepScroll: true }); return; }
  cleanupMainSlots(content);
  clear(content);
  mountMainSlots(content, "main.top");
  const viewHost = h("div", { class: "workspace-view-host" });
  content.appendChild(viewHost);
  renderCurrentView(viewHost);
  mountMainSlots(content, "main.bottom");
  showInspectorPlaceholder(ctx);
  renderWorkbench();
}

function renderPluginTabView(host) {
  if (!userPluginsLoaded()) {
    host.appendChild(h("div", { class: "loading", style: { paddingTop: "12vh" } }, h("span", { class: "spinner" }), t("action.loading")));
    return;
  }
  const mounted = mountPluginMainWorkspace(host, S.pluginTab?.pluginId, S.pluginTab?.tabId);
  if (!mounted) {
    // Plugin disabled or removed while viewing its tab: safely return to Home with zero residue.
    navigateWorkspace("home", { replace: true });
  }
}

function renderCurrentView(host) {
  switch (S.tab) {
    case "overview": return renderOverview(host, ctx);
    case "myboard": return lazyView(host, () => import("./views/myboard.js"), "renderMyBoard");
    case "ideas": return lazyView(host, VIEW_MODULES.ideas, "renderIdeas");
    case "plan": return lazyView(host, VIEW_MODULES.plan, "renderPlan");
    case "review": return lazyView(host, VIEW_MODULES.review, "renderReview");
    case "map": return lazyView(host, VIEW_MODULES.map, "renderMap");
    case "tasks": return lazyView(host, loadTasks, "renderTasks");
    case "production": return lazyView(host, () => import("./views/production.js"), "renderProduction");
    case "distribution": return lazyView(host, () => import("./views/distribution.js"), "renderDistribution");
    case "settings": return lazyView(host, () => import("./views/settings.js"), "renderSettings");
    case "chat": return lazyView(host, () => import("./views/chat.js"), "renderChat");
    case "editor": return renderEditor(host, ctx);
    case "plugin": return renderPluginTabView(host);
    default: return renderOverview(host, ctx);
  }
}

// Views outside the first-screen module graph.  renderRoute starts the
// module download together with the route's data.
const VIEW_MODULES = {
  ideas: () => import("./views/ideas.js"),
  plan: () => import("./views/plan.js"),
  review: () => import("./views/review.js"),
  map: () => import("./views/map.js"),
  tasks: loadTasks,
  production: () => import("./views/production.js"),
  distribution: () => import("./views/distribution.js"),
  settings: () => import("./views/settings.js"),
  chat: () => import("./views/chat.js"),
  editor: loadEditor,
};

// After the first screen, at idle: the code of the other workspaces, so
// later switches do not wait for it (skipped on data-saver / 2g links).
function prefetchViewModules() {
  if (connectionIsSlow()) return;
  idle(() => {
    for (const tab of ["map", "plan", "ideas", "tasks", "editor", "chat"]) preloadView(tab);
  }, 6000);
}

function preloadView(tab) {
  VIEW_MODULES[tab]?.().catch(() => { /* lazyView shows the retry state */ });
}

async function lazyView(host, load, name) {
  const tab = S.tab;
  clear(host);
  host.appendChild(h("div", { class: "loading" }, t("action.loading")));
  try {
    const view = await load();
    if (!host.isConnected || S.tab !== tab) return;
    clear(host);
    return await view[name](host, ctx);
  } catch (error) {
    if (!host.isConnected) return;
    clear(host);
    const retry = () => (/module script|dynamically imported|MIME type/i.test(String(error?.message || "")) ? (window.caches?.keys?.().then((ks) => Promise.all(ks.filter((k) => k.startsWith("ark-shell-")).map((k) => caches.delete(k)))).finally(() => location.reload()) ?? location.reload()) : lazyView(host, load, name));
    host.appendChild(h("div", { class: "empty" }, error.message, h("button", { class: "btn", onclick: retry }, t("action.retry"))));
  }
}

// Graph filtering over the (lite) snapshot; text queries load node bodies first.
async function graphIndexFor(snapshot, { needBodies = Boolean(S.filters.q) } = {}) {
  const index = new GraphFilterIndex(snapshot);
  if (!index.hasBodies) {
    const attach = () => api.graphBodies().then((bodies) => index.attachBodies(bodies));
    if (needBodies) await attach().catch(() => {});
    else if (!connectionIsSlow()) idle(() => attach().catch(() => {}), 5000);
  }
  return index;
}

// GET /api/bootstrap contains the GET /api/project payload; reuse it instead
// of a second request.  Live sync refreshes the bootstrap after changes.
let bootstrapProject = null;
// The bootstrap reply doubles as the first Home load; after a few seconds
// (or for a fresh read) Home asks GET /api/project again, so its counts and
// getting-started checklist follow this tab's own writes.
const BOOTSTRAP_REUSE_MS = 5000;

function projectFromBootstrap() {
  if (!bootstrapProject) return null;
  if (bootstrapProject.data.summary?.id !== S.project?.id) return null;
  if (Date.now() - bootstrapProject.at > BOOTSTRAP_REUSE_MS) return null;
  return bootstrapProject.data;
}

async function projectData(opts) {
  return (!opts?.fresh && projectFromBootstrap()) || api.project(opts);
}

async function loadRouteData({ fresh = false } = {}) {
  const opts = fresh ? { fresh: true } : {};
  if (S.tab === "plan") {
    // The open topic supplies its members and facets; project-wide results
    // must never replace a topic's curated subgraph when filters change.
    return { units: [], total: 0, graphIndex: null, facets: {} };
  }
  if (S.tab === "chat" || S.tab === "editor" || S.tab === "myboard" || S.tab === "plugin" || (S.tab === "map" && S.view === "roadmap")) {
    return { units: [], total: 0 };
  }
  if (S.tab === "review") {
    const project = await projectData(opts);
    return { needsYou: project.needs_you || [], units: [], total: 0 };
  }
  if (S.tab === "settings") {
    const project = await projectData(opts);
    return {
      stats: project.stats,
      activity: project.activity,
      nextActions: project.next_actions,
      needsYou: project.needs_you || [],
      project: project.summary,
      units: [],
      total: 0,
    };
  }
  if (S.tab === "overview") {
    // One round trip for the dashboard (GET /api/project/overview); an
    // older server without it still gets Needs you and the header.
    const [project, overview] = await Promise.all([
      projectData(opts),
      api.overview(opts, overviewQuery(S.project?.id)).catch(() => null),
    ]);
    return {
      stats: project.stats,
      activity: overview?.activity || project.activity || [],
      nextActions: project.next_actions,
      needsYou: project.needs_you || [],
      project: project.summary,
      overview,
      units: [],
      total: 0,
    };
  }
  const base = baseTypes(S.tab, S.sub);
  const params = filtersToParams(S.filters, {
    types: S.filters.types.length ? S.filters.types : base,
    limit: 600,
    sort: S.sort || (S.tab === "tasks" ? "importance" : "updated"),
    facets: 1,
  });
  if (S.tab === "ideas" && !S.filters.types.length) params.origins = "infohub";
  const needsGraph = (S.tab === "ideas" && S.view === "graph")
    || (S.tab === "map" && S.view === "graph")
    || (S.tab === "plan" && (S.view === "graph" || S.view === "split"));
  const graphQuery = currentGraphQuery();
  let graphIndex = null;
  // Lists with the filter rail (Ideas, Map gantt) still need every node's
  // link count for Min. links: the lite snapshot, without bodies.
  const linkIndex = !needsGraph && ["ideas", "map"].includes(S.tab)
    ? api.graphSnapshot(opts).then((snapshot) => {
      const index = new GraphFilterIndex(snapshot);
      // Only link counts are read from it; lists filter text elsewhere.
      index.hasBodies = true;
      return index;
    }).catch(() => null)
    : Promise.resolve(null);
  // Time > Activity scores with the project's activity data (browser only).
  const activityReady = activityFilterOn(S.filters)
    ? loadActivityData(activitySettings().days).catch(() => null) : Promise.resolve(null);
  const [unitsData, graphData, sessionData, listIndex] = await Promise.all([
    api.units({ ...params, slim: S.tab === "production" ? 0 : 1 }, opts),
    needsGraph ? api.graphSnapshot(opts).then(async (snapshot) => {
      graphIndex = await graphIndexFor(snapshot);
      await activityReady;
      return graphIndex.filter(withMapReveal(graphQuery), S.session?.user || "");
    }).catch(() => api.graph(graphQuery)) : Promise.resolve(null),
    S.tab === "tasks"
      ? api.agentSessions().catch(() => ({ sessions: [] }))
      : Promise.resolve(null),
    linkIndex,
    activityReady,
  ]);
  graphIndex ||= listIndex;
  // The server does not know Min. links: apply it here, but keep the full
  // reply as the local base so lowering the slider brings units back.
  const minLinks = minLinksValue(S.filters.minLinks);
  const activityMin = activityFilterOn(S.filters) ? activityMinValue(S.filters.activityMin) : 0;
  const activityOf = activityMin ? activityScoreLookup(graphIndex, unitsData.items) : null;
  const shownUnits = (minLinks && graphIndex) || activityOf
    ? unitsData.items.filter((unit) => (!minLinks || !graphIndex || graphIndex.degreeOf(unit.id) >= minLinks)
      && (!activityOf || activityOf(unit.id) >= activityMin - 1e-9))
    : unitsData.items;
  const total = shownUnits === unitsData.items ? unitsData.total
    : (graphData && Number.isFinite(graphData.total) ? graphData.total : shownUnits.length);
  return {
    units: shownUnits,
    total,
    ...(shownUnits === unitsData.items ? {} : { unitsBase: [...unitsData.items], unitsBaseKey: unitsBaseKey() }),
    facets: linkAwareFacets(graphIndex, needsGraph ? graphQuery : params, unitsData.facets),
    graphIndex,
    graph: graphData ? { nodes: graphData.nodes, edges: graphData.edges, context_count: graphData.context_count } : { nodes: [], edges: [], context_count: 0 },
    ...(sessionData ? { taskSessions: sessionData.sessions || [], sessionsLoaded: true } : {}),
  };
}

let filterRequestSeq = 0;
let filterFacetController = null;
let filterFacetTimer = null;

// A node located on the Map ("Locate in research map") stays shown while
// the filters would hide it (S.mapReveal, cleared on leaving the Map).
function withMapReveal(query) {
  return S.tab === "map" && S.mapReveal?.length ? { ...query, reveal: S.mapReveal } : query;
}

function currentGraphQuery() {
  const base = baseTypes(S.tab, S.sub);
  const params = filtersToParams(S.filters, {
    types: S.filters.types.length ? S.filters.types : base,
    limit: 600,
    sort: S.sort || (S.tab === "tasks" ? "importance" : "updated"),
    facets: 1,
  });
  if (S.tab === "ideas" && !S.filters.types.length) params.origins = "infohub";
  const planType = { story: "story", related: "related_work", method: "method", experiment: "experiment", topic: "topic" }[S.sub];
  let graphTypes = S.tab === "plan" && planType ? [planType] : (S.filters.types.length ? S.filters.types : base);
  let graphContext = Boolean(S.filters.context);
  if (S.tab === "plan" && S.sub === "story") {
    graphTypes = ["story", "claim", "experiment"];
    graphContext = false;
  }
  return {
    ...params,
    types: graphTypes,
    limit: S.graphLimit,
    context: graphContext ? 1 : 0,
    sort: S.sort || "updated",
  };
}

// Min. links and Time > Activity are applied in the browser, so with either
// on the server's counts would include nodes they hide: count over the
// snapshot instead.
function browserOnlyFilters(filters = S.filters) {
  return Boolean(minLinksValue(filters.minLinks) || activityFilterOn(filters));
}

// Activity score by unit id: the snapshot index's (whole project, same as
// the graph) when there is one, else over `nodes`.
function activityScoreLookup(index, nodes) {
  if (index) {
    const scores = index.activityScores();
    return (id) => scores.get(id) ?? 0;
  }
  const { data, settings } = currentActivity();
  const scores = activityScores(nodes || [], data, settings);
  return (id) => scores.get(id) ?? 0;
}

// Time > Activity needs the project's activity data: fetch it (cached for a
// minute); a reply that changes the scores re-applies the filters.
function ensureActivityData() {
  loadActivityData(activitySettings().days).catch(() => { /* offline: timestamps still score */ });
}

function linkAwareFacets(index, query, fallback) {
  if (!index || !browserOnlyFilters()) return fallback;
  const local = index.facets(query, S.session?.user || "", { linkTypes: baseTypes(S.tab, S.sub) });
  // The snapshot has no time extent for undated projects; keep the server's.
  return { ...local, time: fallback?.time || local.time };
}

function unitsBaseKey() {
  return `${S.project?.id || ""}:${S.tab}:${S.sub || ""}`;
}

function ensureUnitsBase() {
  const key = unitsBaseKey();
  if (!S.unitsBase || S.unitsBaseKey !== key) {
    S.unitsBase = [...(S.units || [])];
    S.unitsBaseKey = key;
  }
  return S.unitsBase;
}

function ensureGraphBase() {
  const key = `${S.project?.id || ""}:${S.tab}:${S.sub || ""}`;
  if (!S.graphBase || S.graphBaseKey !== key) {
    S.graphBase = {
      nodes: [...(S.graph?.nodes || [])],
      edges: [...(S.graph?.edges || [])],
    };
    S.graphBaseKey = key;
  }
  return S.graphBase;
}

function locallyFilterGraph(base, filters) {
  const nodes = base.nodes || [];
  const selectedTypes = filters.typesNone
    ? []
    : (filters.types?.length ? filters.types : null);
  const statuses = filters.statusesNone
    ? new Set(["__none__"])
    : (filters.statuses?.length ? new Set(filters.statuses) : null);
  const importance = filters.importanceNone
    ? new Set(["__none__"])
    : (filters.importanceLevels?.length ? new Set(filters.importanceLevels) : null);
  const tagGroups = new Map();
  for (const tag of filters.tags || []) {
    const index = String(tag).indexOf(":");
    const ns = index >= 0 ? tag.slice(0, index) : "tag";
    if (!tagGroups.has(ns)) tagGroups.set(ns, new Set());
    tagGroups.get(ns).add(tag);
  }
  const unsetGroups = new Set(filters.tagsUnset || []);
  const query = String(filters.q || "").trim().toLowerCase();
  // Link counts come from the whole project graph (the snapshot index), so a
  // node keeps its count whatever else is filtered out.  Without an index
  // the base's own edges are used.
  const minLinks = minLinksValue(filters.minLinks);
  const ownCounts = minLinks && !S.graphIndex ? linkCounts(base.edges || []) : null;
  const linksOf = (id) => (ownCounts ? ownCounts.get(id) || 0 : S.graphIndex?.degreeOf(id) || 0);
  const activityMin = activityFilterOn(filters) ? activityMinValue(filters.activityMin) : 0;
  const activityOf = activityMin ? activityScoreLookup(S.graphIndex, nodes) : null;
  const since = filters.timeMode === "recent"
    ? new Date(Date.now() - (Number(filters.recentDays) || 7) * 86400000).toISOString()
    : "";

  const matches = (node) => {
    if (selectedTypes && !selectedTypes.includes(node.type)) return false;
    if (statuses && !statuses.has(node.status)) return false;
    if (importance && !importance.has(node.importance)) return false;
    if (query) {
      const haystack = `${node.title || ""} ${node.uid || ""} ${node.body || node.excerpt || ""}`.toLowerCase();
      if (!haystack.includes(query)) return false;
    }
    if (filters.roots && (node.parents || []).length) return false;
    if (minLinks && linksOf(node.id) < minLinks) return false;
    if (activityOf && activityOf(node.id) < activityMin - 1e-9) return false;
    if (!assigneeMatches(node, filters.assignees, S.session?.user || "")) return false;
    if (filters.timeMode === "timeline") {
      const from = Date.parse(filters.from || "");
      const to = Date.parse(filters.to || "");
      const start = Date.parse(node.start_at || "");
      const end = Date.parse(node.end_at || "");
      if (Number.isFinite(from) || Number.isFinite(to)) {
        // A node is selected when either endpoint falls inside the interval.
        // This is endpoint membership, not whole-span overlap, so the filter
        // follows the two handles exactly.
        const inRange = (value) => Number.isFinite(value)
          && (!Number.isFinite(from) || value >= from)
          && (!Number.isFinite(to) || value <= to);
        if (!inRange(start) && !inRange(end)) return false;
      }
    }
    if (since) {
      const created = node.created_at || node.created || "";
      const at = Date.parse(created);
      if (!Number.isFinite(at) || at < Date.parse(since)) return false;
    }
    if (filters.timeMode === "overdue"
        && !(node.end_at && node.end_at < new Date().toISOString().slice(0, 10) && !["done", "abandoned", "archived"].includes(node.status))) return false;
    if (!filters.context && node.context) return false;
    if (tagGroups.size || unsetGroups.size) {
      const nodeTags = new Set(node.tags || []);
      const namespaces = new Set([...tagGroups.keys(), ...unsetGroups]);
      for (const ns of namespaces) {
        const values = tagGroups.get(ns);
        const hasValue = values && node.tags?.some((tag) => values.has(tag));
        const noValue = !node.tags?.some((tag) => String(tag).startsWith(`${ns}:`));
        if (!hasValue && !(unsetGroups.has(ns) && noValue)) return false;
      }
    }
    return true;
  };

  let visible = new Set(nodes.filter(matches).map((node) => node.id));
  if (filters.context && visible.size) {
    for (const edge of base.edges || []) {
      if (visible.has(edge.source)) visible.add(edge.target);
      if (visible.has(edge.target)) visible.add(edge.source);
    }
  }
  const outNodes = nodes.filter((node) => visible.has(node.id));
  const outEdges = (base.edges || []).filter((edge) => visible.has(edge.source) && visible.has(edge.target));
  return { nodes: outNodes, edges: outEdges };
}

// Graphs that show this project's data.  An Import source (InfoHub or
// another project, opts.foreign) keeps its own nodes on a refresh.
function isProjectGraph(graph) {
  return graph.clipboardSource !== "infohub" && !graph.opts?.foreign;
}

// `remote`: data from another device/user: keep the camera and positions
// (GraphView.setData's remote mode); never fit.  Otherwise the camera stays
// while it still shows nodes and glides to them when it shows none
// (GraphView._keepNodesInView).
function paintGraphData(data, { preserveCamera = true, animate = false, warm = !animate, remote = false } = {}) {
  const targets = graphs.filter(isProjectGraph);
  for (const graph of targets) {
    const selected = [...graph.selectedNodes][0] || null;
    graph.setData(data.nodes, data.edges, {
      selected: selected && data.nodes.some((node) => node.id === selected) ? selected : null,
      layout: graph.layout,
      preserveCamera: preserveCamera || remote,
      animate,
      warm,
      remote,
    });
  }
  document.querySelectorAll(".toolbar .count[data-map-count]").forEach((el) => { el.textContent = `${data.total ?? data.nodes?.length ?? 0} ${t("overview.stats.total")}`; }); syncRevealNotice(ctx);
  return targets.length;
}

function graphShapeKey(nodes, edges) {
  const nodeIds = (nodes || []).map((node) => String(node.id)).sort().join(",");
  const edgeIds = (edges || []).map((edge) => `${edge.source}>${edge.target}:${edge.relation || ""}`).sort().join(",");
  return `${nodeIds}|${edgeIds}`;
}

// A filter change keeps the camera unless it would show no node (then it
// fits); a remote update (`remote`) keeps the camera and positions.
async function applyFiltersIncremental({ silent = false, repaintRail = true, remote = false } = {}) {
  const seq = ++filterRequestSeq;
  clearTimeout(filterFacetTimer);
  filterFacetController?.abort();
  if (S.tab === "plan" && ctx.topicPage?.mounted()) {
    await ctx.topicPage.applyFilters({ repaintRail, remote });
    return;
  }
  const graphView = S.view === "graph" || S.view === "split";
  const targets = graphs.filter(isProjectGraph);
  const graphTarget = graphView && ["ideas", "map", "plan"].includes(S.tab) && targets.length;
  if (S.graphIndex && !S.graphIndex.hasBodies && S.filters.q) {
    await api.graphBodies().then((bodies) => S.graphIndex?.attachBodies(bodies)).catch(() => {});
    if (seq !== filterRequestSeq) return;
  }
  if (!graphTarget) {
    // Lists/tables filter against the already-loaded unit set immediately.
    // No server round trip is needed to repaint a local list; the backend is
    // reconciled on the next full route load.
    const local = locallyFilterGraph({ nodes: ensureUnitsBase(), edges: [] }, S.filters).nodes;
    S.units = local;
    S.total = local.length;
    renderCurrentOnly();
    return;
  }
  if (S.graphIndex) {
    const query = currentGraphQuery();
    const data = S.graphIndex.filter(withMapReveal(query), S.session?.user || "");
    S.graph = data;
    S.total = data.total;
    paintGraphData(data, { animate: true, warm: false, remote });
    if (repaintRail) {
      // Facets are secondary UI: coalesce rapid changes and never delay nodes.
      filterFacetTimer = setTimeout(async () => {
        if (browserOnlyFilters()) {
          // The server cannot count with Min. links or Activity; the snapshot can.
          S.facets = linkAwareFacets(S.graphIndex, query, S.facets);
          const rail = document.querySelector(".rail");
          if (rail) renderFilterRail(rail, ctx);
          return;
        }
        const controller = new AbortController();
        filterFacetController = controller;
        try {
          const facetData = await api.units({ ...query, limit: 1, facets: 1 }, { signal: controller.signal });
          if (seq !== filterRequestSeq || !facetData?.facets) return;
          S.facets = facetData.facets;
          const rail = document.querySelector(".rail");
          if (rail) {
            renderFilterRail(rail, ctx);
          }
        } catch { /* Keep the current counts when offline or superseded. */ }
      }, 120);
    }
    return;
  }
  const base = ensureGraphBase();
  const local = locallyFilterGraph(base, S.filters);
  paintGraphData(local, { animate: true, remote });
  const localIds = graphShapeKey(local.nodes, local.edges);
  try {
    const query = currentGraphQuery();
    const facetQuery = { ...query, limit: 1, facets: 1 };
    delete facetQuery.context;
    const [data, facetData] = await Promise.all([
      api.graph(query),
      repaintRail ? api.units(facetQuery).catch(() => null) : Promise.resolve(null),
    ]);
    if (seq !== filterRequestSeq) return;
    S.graph = { nodes: data.nodes, edges: data.edges, context_count: data.context_count };
    if (facetData?.facets) S.facets = facetData.facets;
    if (graphShapeKey(data.nodes, data.edges) !== localIds) {
      for (const graph of targets) {
        const selected = [...graph.selectedNodes][0] || null;
        graph.setData(data.nodes, data.edges, {
          selected: selected && data.nodes.some((node) => node.id === selected) ? selected : null,
          layout: graph.layout,
          preserveCamera: true,
          animate: true,
          remote,
        });
      }
    }
    if (repaintRail) {
      const rail = document.querySelector(".rail");
      if (rail) {
        renderFilterRail(rail, ctx);
      }
    }
  } catch {
    if (!silent) renderRoute({ keepScroll: true });
  }
}

function destroyVisuals() {
  unmountPluginMainWorkspace();
  cleanupMainSlots(appRoot);
  ++filterRequestSeq;
  clearTimeout(filterFacetTimer);
  filterFacetController?.abort();
  tasksModule?.stopTaskSessions();
  for (const g of graphs) { try { g.destroy(); } catch { /* noop */ } }
  for (const g of gantts) { try { g.destroy?.(); } catch { /* noop */ } }
  graphs = [];
  gantts = [];
  // The Gantt view has no listeners besides DOM; dropping references is enough.
}

// ------------------------------------------------------------------- mobile nav
function renderMobileNav() {
  if (!mobileTabbar) return;
  clear(mobileTabbar);
  mobileTabbar.setAttribute("aria-label", t("app.mobile.tabbar_label"));
  const uiMode = getUiMode(S.session?.user);
  const mobileTabs = uiMode === "simple"
    ? [
      { id: "home", workspace: "home", labelKey: "nav.home", icon: "home" },
      { id: "map", workspace: "map", labelKey: "nav.map", icon: "map" },
      { id: "execute", workspace: "execute", labelKey: "nav.sessions", icon: "message" },
    ]
    : MOBILE_PRIMARY_TABS;
  for (const item of mobileTabs) {
    mobileTabbar.appendChild(h("button", {
      class: "mobile-tab", type: "button", "data-tab": item.id,
      "aria-label": t(item.labelKey),
      onclick: () => item.workspace ? navigateWorkspace(item.workspace) : navigate(item.id, item.id === "plan" ? S.sub : null),
    }, icon(item.icon, "sm"), h("span", { class: "mobile-tab-label" }, t(item.labelKey)),
      item.id === "execute" ? sessionBubble() : null));
  }
  syncMobileNav();
}

function syncMobileNav() {
  if (!mobileTabbar) return;
  const current = workspaceForTab(S.tab) === "editor" ? "execute" : workspaceForTab(S.tab);
  for (const button of mobileTabbar.querySelectorAll(".mobile-tab[data-tab]")) {
    const active = button.dataset.tab === current;
    button.classList.toggle("active", active);
    if (active) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  }
}

// The ARK brand opens one floating menu.  Phones get the navigation sheet;
// desktop gets a centred project chooser (the top bar has no project selector
// or New button any more).  Both share the dialog shell, Escape/click-outside,
// the focus trap and returning focus to whatever opened the menu.
function isMobileViewport() {
  return Boolean(window.matchMedia?.("(max-width: 760px)")?.matches);
}

function openAppMenu({ trigger = document.activeElement, projects = false } = {}) {
  if ((projects || !isMobileViewport()) && !guardDemoPreview(ctx, { action: "project_switch" })) return;
  if (mobileMenuEl?.isConnected) return;
  // Something else cleared #overlay-root; drop the stale menu state first.
  if (mobileMenuEl) mobileMenuClose?.({ restore: false });
  // The top-bar project selector always opens the project list.
  const desktop = projects || !isMobileViewport();
  const returnFocus = trigger instanceof HTMLElement && trigger !== document.body ? trigger : null;
  const brand = trigger?.closest?.(".project-picker") || topbar.querySelector(".brand");
  const close = ({ restore = true } = {}) => {
    if (!mobileMenuEl) return;
    mobileMenuEl.remove();
    mobileMenuEl = null;
    mobileMenuClose = null;
    document.removeEventListener("keydown", onKey, true);
    brand?.setAttribute("aria-expanded", "false");
    if (restore && returnFocus?.isConnected) returnFocus.focus();
  };
  // An action that opens another surface (modal, route) takes focus itself.
  const act = (fn) => () => { close({ restore: false }); fn(); };
  const backdrop = h("div", {
    class: `mobile-menu-backdrop ${desktop ? "app-menu-backdrop" : ""}`.trim(), role: "presentation",
    onclick: (event) => { if (event.target === backdrop) close(); },
  });
  const sheet = desktop ? projectMenuSheet(act, close) : mobileMenuSheet(act);
  sheet.setAttribute("aria-modal", "true");
  sheet.tabIndex = -1;
  const focusables = () => [...sheet.querySelectorAll("button:not([disabled]), a[href], input, select, textarea")]
    .filter((el) => el.getClientRects().length);
  const onKey = (event) => {
    // A project card's context menu handles its own keys (Escape closes it only).
    if (contextMenuOpen()) return;
    if (event.key === "Escape") {
      event.preventDefault();
      event.stopPropagation();
      close();
      return;
    }
    if (event.key === "Tab") {
      const items = focusables();
      if (!items.length) { event.preventDefault(); sheet.focus(); return; }
      const first = items[0], last = items[items.length - 1];
      const active = document.activeElement;
      const inside = sheet.contains(active) && active !== sheet;
      if (event.shiftKey && (!inside || active === first)) {
        event.preventDefault(); last.focus();
      } else if (!event.shiftKey && (!inside || active === last)) {
        event.preventDefault(); first.focus();
      }
      return;
    }
    // Arrow keys walk the project list (desktop) or the navigation grid.
    if (["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) {
      const group = document.activeElement?.closest?.("[data-menu-group]");
      if (!group || !sheet.contains(group)) return;
      const items = [...group.querySelectorAll("button:not([disabled])")];
      const index = items.indexOf(document.activeElement);
      if (index < 0) return;
      event.preventDefault();
      const next = event.key === "Home" ? 0 : event.key === "End" ? items.length - 1
        : (index + (event.key === "ArrowDown" ? 1 : -1) + items.length) % items.length;
      items[next].focus();
    }
  };
  backdrop.appendChild(sheet);
  document.getElementById("overlay-root").appendChild(backdrop);
  mobileMenuEl = backdrop;
  mobileMenuClose = close;
  brand?.setAttribute("aria-expanded", "true");
  document.addEventListener("keydown", onKey, true);
  requestAnimationFrame(() => {
    const start = sheet.querySelector("[data-menu-autofocus]") || focusables()[0] || sheet;
    start.focus();
  });
}

function projectMenuSheet(act, close) {
  // The open project is the highlighted card (no separate "Current" row).
  // Cards in picker order (pins, then the person's own activity); refreshed
  // in the background with cards keeping their places, so a click in
  // progress stays on its project.
  const picker = liveProjectPicker(ctx, {
    label: t("app.menu.projects"),
    beforeOpen: () => { closeInspector(ctx); close({ restore: false }); },
  });
  const list = picker.el;
  list.classList.add("app-menu-projects");
  picker.focusCurrent()?.setAttribute("data-menu-autofocus", "");
  return h("div", { class: "mobile-menu-sheet app-menu-sheet", role: "dialog", "aria-labelledby": "app-menu-title" },
    h("div", { class: "app-menu-head" },
      h("img", { class: "app-menu-mark", src: "./brand/ark-mark.svg", alt: "", width: 22, height: 22 }),
      h("div", { class: "mobile-menu-title", id: "app-menu-title" }, t("app.menu.projects")),
      h("button", {
        class: "icon-btn", type: "button", title: t("action.close"), "aria-label": t("action.close"),
        onclick: () => close(),
      }, icon("x", "sm"))),
    withDesktopGroups(list, { close: () => close({ restore: false }), toast, modal: openModal }),
    // Two actions only: create a project, or open another one (the list
    // above already switches between the known ones).
    h("div", { class: "mobile-menu-actions app-menu-actions" },
      h("button", {
        class: "btn primary", type: "button", "data-menu-action": "new-project",
        onclick: act(() => { closeInspector(ctx); openProjectModal(ctx, "new"); }),
      }, icon("plus", "sm"), t("project.new")),
      h("button", {
        class: "btn ghost", type: "button", "data-menu-action": "open-project",
        onclick: act(() => { closeInspector(ctx); openProjectModal(ctx, "open"); }),
      }, icon("folder", "sm"), t("project.open_other")),
      getUiMode(S.session?.user) === "simple" ? null : h("button", { class: "btn ghost", type: "button", "data-menu-action": "inbox", onclick: act(() => openInbox(ctx)) }, icon("inbox", "sm"), t("inbox.title"))));
}

function mobileMenuSheet(act) {
  const pwa = pwaSnapshot();
  const simpleMobile = getUiMode(S.session?.user) === "simple";
  const items = filterMobileMenuItems([...MOBILE_PRIMARY_TABS, ...MOBILE_SECONDARY_TABS]
    .filter((item) => item.id !== "distribution" || advancedEnabled() || S.tab === "distribution"), simpleMobile);
  return h("div", { class: "mobile-menu-sheet", role: "dialog", "aria-label": t("app.mobile.nav_label") },
    h("div", { class: "mobile-menu-grab" }),
    h("div", { class: "mobile-menu-title" }, icon("overview", "sm"), t("app.mobile.menu_title")),
    h("div", { class: "mobile-menu-grid", "data-menu-group": "nav" }, items.map((item) => h("button", {
      class: `mobile-menu-item ${workspaceForTab(S.tab) === (item.workspace || item.id) ? "active" : ""}`.trim(),
      type: "button", "data-tab": item.id,
      onclick: act(() => { item.workspace ? navigateWorkspace(item.workspace) : navigate(item.id, item.id === "plan" ? S.sub : null); }),
    }, icon(item.icon, "sm"), h("span", null, t(item.labelKey))))),
    h("div", { class: "mobile-menu-actions" },
      h("button", { class: "btn ghost", "data-menu-action": "search", onclick: act(() => openPalette()) }, icon("search", "sm"), t("action.search")),
      h("button", { class: "btn ghost", onclick: act(() => ctx.openCreate({})) }, icon("plus", "sm"), t("action.new_node")),
      h("button", { class: "btn ghost", onclick: act(() => { if (guardDemoPreview(ctx, { action: "project_switch" })) openProjectModal(ctx); }) }, icon("folder", "sm"), t("app.mobile.project")),
      getUiMode(S.session?.user) === "simple" ? null : h("button", { class: "btn ghost", onclick: act(() => openInbox(ctx)) }, icon("inbox", "sm"), t("inbox.title")),
      h("button", {
        class: "btn ghost",
        onclick: act(() => {
          toggleTheme(); renderTopbar();
          graphs.forEach((g) => g._draw?.());
        }),
      }, icon(S.theme === "dark" ? "sun" : "moon", "sm"), t("app.mobile.theme")),
      h("button", {
        class: "btn ghost",
        onclick: act(() => settingsKeep.ask(() => changeLanguage(getLang() === "zh" ? "en" : "zh"))),
      }, icon("globe", "sm"), getLang() === "zh" ? "English" : "中文"), // i18n-ignore: language names shown in their own language
      simpleMobile ? null : h("button", { class: "btn ghost", onclick: act(() => openExport()) }, icon("download", "sm"), t("action.export")),
      S.tab === "tasks" && !simpleMobile ? h("button", {
        class: "btn ghost",
        onclick: act(() => ctx.setTaskView("board")),
      }, icon("tasks", "sm"), t("tasks.related_board")) : null,
      S.tab === "tasks" ? h("button", {
        class: "btn ghost",
        onclick: act(() => openProjectFiles()),
      }, icon("folder", "sm"), t("tasks.files")) : null,
      pwa.canInstall
        ? h("button", {
          class: "btn ghost",
          onclick: act(async () => {
            const accepted = await promptInstall();
            toast(t(accepted ? "app.pwa.installed_toast" : "app.pwa.install_dismissed"), accepted ? "ok" : "err");
          }),
        }, icon("download", "sm"), t("app.pwa.install"))
        : null),
    h("p", { class: "mobile-menu-note" },
      pwa.installed ? t("app.pwa.running_installed")
        : pwa.canCache ? t("app.pwa.add_home")
          : t("app.pwa.http_unavailable")));
}

// ------------------------------------------------------------------- topbar
// Mobile filter is a sheet over the current page; opening it must not reload
// the route or recreate the graph canvas.
function setFilterOverlay(open) {
  const rail = document.querySelector(".rail");
  if (!rail) {
    renderRoute({ keepScroll: true });
    return;
  }
  S.railOpen = Boolean(open);
  rail.classList.toggle("open", S.railOpen);
  let backdrop = document.querySelector(".rail-backdrop");
  if (S.railOpen) {
    if (!backdrop) {
      backdrop = h("div", {
        class: "rail-backdrop", role: "presentation",
        onclick: () => setFilterOverlay(false),
      });
      appRoot.appendChild(backdrop);
    }
  } else if (backdrop) {
    backdrop.remove();
  }
}

function mobileNavTitle() {
  if (S.tab === "chat") return t("chat.title");
  const session = S.tab === "tasks" && S.taskView === "sessions"
    ? (S.taskSessions || []).find((item) => item.id === S.selectedSessionId)
    : null;
  if (session) return session.title || session.id || t("nav.tasks");
  if (S.tab === "ideas") return t("ideas.title");
  if (S.tab === "review") return t("review.title");
  if (S.tab === "map") return t("map.title");
  if (S.tab === "tasks") return t("tasks.title");
  if (S.tab === "editor") return t("nav.editor");
  return t(`nav.${S.tab === "plan" ? S.sub : S.tab}`) || "ARK";
}

function workspaceSubtabs(workspace) {
  const items = [];
  const add = (label, active, onclick, data, stage = false) => items.push({ label, active, onclick, data, stage });
  if (workspace === "research") {
    add(t("nav.ideas"), S.tab === "ideas", () => navigateWorkspace("research", "idea"), { "data-workspace-view": "idea" });
    // Story, Related, Method and Experiment are default topics; every topic
    // (built-in or not) opens from the topic bar on this page.
    add(t("nav.topic"), S.tab === "plan", () => { if (S.tab !== "plan") navigateWorkspace("research", "topic"); },
      { "data-workspace-stage": "topic" });
    add(t("nav.review"), S.tab === "review", () => navigateWorkspace("research", "review"), { "data-workspace-view": "review" });
  } else if (workspace === "execute") {
    const active = EXECUTE_VIEW_ALIASES[S.taskView] || "board";
    // GPU and Resources are everyday tools for this team: always shown
    // (the advanced switch only folds rarely used views).  With Home as the
    // message center (home-flags.js) Runs comes first and the Board (task
    // columns) second.
    const board = ["board", t("view.board")], runs = ["runs", t("app.subtab.runs")];
    const views = [...(homeIsBoard() ? [runs, board] : [board, runs]), ["gpu", t("app.subtab.queue")], ["resources", t("resources.tab")]];
    for (const [id, label] of views) {
      add(label, active === (EXECUTE_VIEW_ALIASES[id] || id),
        () => navigateWorkspace("execute", id), { "data-workspace-view": id });
    }
    // Finished sessions not opened yet (session-notices.js).
    items.find((item) => item.data["data-workspace-view"] === "runs").badge = true;
  } else if (workspace === "output") {
    const active = S.tab === "distribution" ? "distribution" : "assets";
    add(t("production.assets"), active === "assets", () => navigateWorkspace("output", "assets"), { "data-workspace-view": "assets" });
    if (advancedEnabled() || active === "distribution") {
      add(t("nav.distribution"), active === "distribution", () => navigateWorkspace("output", "distribution"), { "data-workspace-view": "distribution" });
    }
  }
  return items;
}

function subtabButton(item, extraClass = "") {
  return h("button", {
    class: `top-subtab ${extraClass} ${item.stage ? "stage" : ""} ${item.active ? "on" : ""}`.replace(/\s+/g, " ").trim(),
    type: "button", ...item.data,
    "aria-current": item.active ? "page" : undefined,
    onclick: item.onclick,
  }, item.label, item.badge ? sessionBubble() : null);
}

// Keep a sub-tab visible inside its horizontal scroller (desktop sub-nav or
// the phone title row) and refresh the fade-edge state.
function revealSubtab(el) {
  const scroller = el?.closest(".top-subnav-scroll, .mobile-nav-title");
  if (!scroller) return;
  const box = scroller.getBoundingClientRect();
  const rect = el.getBoundingClientRect();
  if (rect.left < box.left + 8) scroller.scrollLeft += rect.left - box.left - 28;
  else if (rect.right > box.right - 8) scroller.scrollLeft += rect.right - box.right + 28;
  updateScrollFades(scroller);
}

function updateScrollFades(scroller) {
  const max = scroller.scrollWidth - scroller.clientWidth;
  scroller.classList.toggle("fade-start", scroller.scrollLeft > 2);
  scroller.classList.toggle("fade-end", max - scroller.scrollLeft > 2);
}

// Only the sub-tab strip scrolls; the main workspace tabs stay fixed. The
// vertical mouse wheel scrolls it sideways, touch scrolls natively.
function makeSubnavScroller(scroller) {
  scroller.addEventListener("wheel", (event) => {
    if (Math.abs(event.deltaY) <= Math.abs(event.deltaX)) return;
    if (scroller.scrollWidth <= scroller.clientWidth) return;
    event.preventDefault();
    scroller.scrollLeft += event.deltaY;
  }, { passive: false });
  scroller.addEventListener("scroll", () => updateScrollFades(scroller), { passive: true });
  if (typeof ResizeObserver === "function") {
    const observer = new ResizeObserver(() => {
      if (!scroller.isConnected) { observer.disconnect(); return; }
      updateScrollFades(scroller);
    });
    observer.observe(scroller);
  }
  requestAnimationFrame(() => {
    revealSubtab(scroller.querySelector(".top-subtab.on"));
    updateScrollFades(scroller);
  });
  return scroller;
}

// The Editor has no top-bar sub-tabs: its open files live in its own tab bar.
function topbarWorkspaceSubnav(workspace) {
  const items = getUiMode(S.session?.user) === "simple" ? [] : workspaceSubtabs(workspace);
  if (!items.length) return null;
  const scroller = makeSubnavScroller(h("div", { class: "top-subnav-scroll" }, ...items.map((item) => subtabButton(item))));
  return h("div", {
    class: "top-subnav", role: "group",
    "aria-label": t("app.workspace_views", { name: workspaceLabel(workspace) }),
  }, h("span", { class: "top-subtab-divider" }), scroller);
}

// On phones the page title becomes the workspace's sub-tabs (the desktop
// sub-nav is hidden there); workspaces without sub-tabs keep a plain title.
function renderMobileNavTitle(host) {
  const workspace = workspaceForTab(S.tab);
  const items = getUiMode(S.session?.user) === "simple" ? [] : workspaceSubtabs(workspace);
  const key = items.length ? `${workspace}|${items.map((item) => `${item.label}:${item.active ? 1 : 0}`).join(",")}` : `title|${mobileNavTitle()}`;
  if (host.dataset.key === key) return;
  host.dataset.key = key;
  clear(host);
  host.classList.toggle("has-subtabs", Boolean(items.length));
  if (!items.length) {
    host.textContent = mobileNavTitle();
    host.removeAttribute("role");
    return;
  }
  host.setAttribute("role", "tablist");
  host.setAttribute("aria-label", t("app.workspace_views", { name: workspaceLabel(workspace) }));
  for (const item of items) {
    const button = subtabButton(item, "mobile-subtab");
    button.setAttribute("role", "tab");
    button.setAttribute("aria-selected", item.active ? "true" : "false");
    host.appendChild(button);
  }
  if (workspace === "execute") {
    // Phones: Editor is a sub-option of Execute (no free bottom-bar slot).
    host.appendChild(h("button", {
      class: "top-subtab mobile-subtab mobile-editor-chip", type: "button", "data-workspace-view": "editor",
      onclick: () => navigateWorkspace("editor"),
    }, icon("edit", "sm"), t("nav.editor")));
  }
  const active = host.querySelector(".mobile-subtab.on");
  if (active) requestAnimationFrame(() => revealSubtab(active));
}

function searchTitle() {
  const spec = getShortcut("palette");
  return spec ? `${t("action.search")} (${shortcutLabel(spec)})` : t("action.search");
}

// Keep the search hint equal to the configured palette shortcut.
window.addEventListener(SHORTCUTS_CHANGED, () => {
  const spec = getShortcut("palette");
  for (const kbd of document.querySelectorAll(".palette-kbd")) {
    kbd.textContent = shortcutLabel(spec);
    kbd.hidden = !spec;
  }
  for (const button of document.querySelectorAll(".search-btn")) button.title = searchTitle();
});

// The brand images are created once and moved into each rebuilt top bar, so
// a re-render (theme toggle, language switch, navigation) never shows an
// empty, still-loading logo for a frame.
let brandImages = null;
function brandImage(name) {
  if (!brandImages) {
    brandImages = {
      mark: h("img", { src: "./brand/ark-mark.svg", alt: "", width: 28, height: 28 }),
      light: h("img", { class: "ark-lockup ark-lockup-light", src: "./brand/ark-lockup-corner.svg", alt: "", width: 141.4384, height: 30 }),
      dark: h("img", { class: "ark-lockup ark-lockup-dark", src: "./brand/ark-lockup-corner-dark.svg", alt: "", width: 141.4384, height: 30 }),
    };
  }
  return brandImages[name];
}

// Small "Archived" pill next to the open project's name in the top bar.
function archivedBadge() {
  if (!S.project?.archived) return null;
  return h("span", { class: "pill project-archived-pill", title: t("project.archived_title") }, t("project.archived"));
}

function renderTopbar() {
  if (!S.booted) return;
  clear(topbar);
  topbar.setAttribute("aria-label", t("app.topbar_label"));
  // The brand opens the project menu (desktop) or the navigation sheet (phone).
  const brandTitle = S.project?.name ? `${t("app.menu.brand_title")} · ${S.project.name}` : t("app.menu.brand_title");
  topbar.appendChild(h("div", {
    class: "brand", role: "button", tabindex: "0", title: brandTitle, "aria-label": `ARK Studio · ${brandTitle}`,
    "aria-haspopup": "dialog", "aria-expanded": mobileMenuEl ? "true" : "false",
    onclick: (event) => openAppMenu({ trigger: event.currentTarget }),
    onkeydown: (event) => {
      if (event.key !== "Enter" && event.key !== " ") return;
      event.preventDefault();
      openAppMenu({ trigger: event.currentTarget });
    },
  },
    h("div", { class: "brand-mark brand-prism" }, brandImage("mark")),
    h("div", { class: "brand-word" }, brandImage("light"), brandImage("dark"))));
  // Compact project selector next to the brand; same menu as the brand.
  // Hidden on narrow screens, where the brand menu carries the project list.
  topbar.appendChild(h("button", {
    class: "project-picker", type: "button", title: S.project?.path || S.project?.name || "",
    "aria-haspopup": "dialog", "aria-expanded": "false",
    "aria-label": `${t("app.menu.projects")}: ${S.project?.name || t("common.project")}`,
    onclick: (event) => openAppMenu({ trigger: event.currentTarget, projects: true }),
  },
    h("span", { class: `project-dot ${S.project?.demo ? "demo" : ""}`.trim() }),
    h("span", { class: "p-name" }, S.project?.name || t("common.project")),
    archivedBadge(),
    icon("chevron", "sm")));
  const roChip = standbyChip(); // standby server with its banner hidden
  if (roChip) topbar.appendChild(roChip);
  const mobileTitle = h("div", { class: "mobile-nav-title" });
  renderMobileNavTitle(mobileTitle);
  topbar.appendChild(mobileTitle);

  const uiMode = getUiMode(S.session?.user);
  applyUiModeAttr(uiMode);
  const tabs = h("nav", { class: "tabs", "aria-label": t("app.nav_primary") });
  const mainTabs = h("div", { class: "tabs-main" });
  tabs.appendChild(mainTabs);
  const demoPreview = isDemoPreviewActive(ctx);
  setDemoPreviewAttr(demoPreview);
  for (const [id, label, iconName] of desktopTopTabs(WORKSPACES, uiMode)) {
    if (demoPreview && !isAllowedInDemoPreview({ workspace: id === "resources" ? "execute" : id })) continue;
    const labelKey = workspaceLabelKey(id, uiMode, label);
    mainTabs.appendChild(h("button", {
      class: `tab ${isTopTabActive(id, topTabWorkspace(), S.taskView, uiMode) ? "active" : ""}`.trim(),
      "data-workspace": id,
      onclick: () => id === "resources" ? navigateWorkspace("execute", "resources") : navigateWorkspace(id, uiMode === "simple" && id === "execute" ? "sessions" : null),
      "aria-current": isTopTabActive(id, topTabWorkspace(), S.taskView, uiMode) ? "page" : undefined,
      title: t(labelKey),
    },
      h("span", { class: "tab-label" }, t(labelKey)),
      id === "home" ? needsBadge() : id === "execute" ? sessionBubble() : null));
  }
  const extraPluginTabs = pluginNavTabs();
  if (extraPluginTabs.length) {
    for (const ptab of extraPluginTabs) {
      const labelText = pluginNavTabTitle(ptab, getLang());
      const resolvedActive = S.tab === "plugin" ? resolvePluginNavTab(S.pluginTab?.pluginId, S.pluginTab?.tabId) : null;
      const isActive = Boolean(resolvedActive && resolvedActive.pluginId === ptab.pluginId && resolvedActive.id === ptab.id);
      mainTabs.appendChild(h("button", {
        class: `tab plugin-nav-tab ${isActive ? "active" : ""}`.trim(),
        type: "button",
        "data-plugin-nav": ptab.pluginId,
        "data-plugin-tab": ptab.id,
        onclick: () => navigatePluginTab(ptab.pluginId, ptab.id),
        "aria-current": isActive ? "page" : undefined,
        title: labelText,
      },
        icon(ptab.icon || "puzzle", "sm"),
        h("span", { class: "tab-label" }, labelText)));
    }
  }
  const subnav = uiMode === "simple" ? null : topbarWorkspaceSubnav(workspaceForTab(S.tab));
  if (subnav) tabs.appendChild(subnav);
  topbar.appendChild(tabs);
  topbar.dataset.workspace = workspaceForTab(S.tab);
  topbar.dataset.tab = S.tab;
  if (S.project && S.tab !== "overview") setOnboardingLockAttr(false);

  // Every control on the right is one `top-ctl`: same height, radius, idle,
  // hover and active look (app.css "Top-bar controls").
  const layoutToggle = (name) => {
    const info = layoutToggleInfo(name);
    return h("button", {
      class: `icon-btn top-ctl layout-toggle ${info.active ? "on" : ""}`.trim(), type: "button", title: info.label,
      "aria-pressed": info.active ? "true" : "false",
      "aria-label": info.label, "aria-disabled": info.disabled ? "true" : undefined, "data-layout": name,
      onclick: () => onLayoutToggle(name),
    }, icon(name));
  };
  // Panel toggles (classic layout only; the workbench hides them) and the
  // layout presets (workbench only).
  const layoutToggles = h("div", { class: "layout-toggles" },
    layoutToggle("panel-left"), layoutToggle("panel-right"), layoutToggle("panel-bottom"),
    uiMode === "simple" ? null : h("button", {
      class: "icon-btn top-ctl layout-toggle layout-presets-btn", type: "button", title: t("workbench.preset.menu"),
      "aria-label": t("workbench.preset.menu"), "aria-haspopup": "menu",
      onclick: (event) => openLayoutMenu(event.currentTarget),
    }, icon("layers")));
  const sync = syncTopButton();
  sync.classList.add("top-ctl");
  const account = accountMenuButton(ctx);
  account?.classList.add("top-ctl");
  // Left to right: search, sync, inbox, board, Assistant, layout, theme, language.  On the
  // desktop workbench Settings and the account sit at the bottom of the
  // activity bar; without it (narrower windows) they end the top bar, and
  // phones reach Settings from the bottom tab bar.
  const actions = h("div", { class: "top-actions" },
    demoPreview ? demoPreviewTopbarPill(ctx) : null,
    h("button", { class: "search-btn top-ctl", type: "button", onclick: () => openPalette(), title: searchTitle() },
      icon("search"), h("span", null, t("action.search")),
      h("span", { class: "kbd palette-kbd", hidden: !getShortcut("palette") }, shortcutLabel(getShortcut("palette")))),
    sync,
    uiMode === "simple" ? null : inboxButton(ctx),
    S.session?.local ? null : syncBoardButton(boardButton()),
    h("button", {
      class: `icon-btn top-ctl mobile-filter-btn ${["ideas", "plan", "map"].includes(S.tab) ? "" : "hidden"}`.trim(),
      type: "button", title: t("action.filters"), "aria-label": t("action.filters"),
      onclick: () => setFilterOverlay(!S.railOpen),
    }, icon("filter")),
    workspaceButton("assistant", "assistant-top-btn top-ctl", `${t("nav.assistant")} (${formatShortcut(getShortcut("chat"))})`),
    layoutToggles,
    h("button", {
      class: "icon-btn top-ctl theme-top-btn", type: "button", title: t("palette.cmd.theme"), "aria-label": t("palette.cmd.theme"),
      onclick: () => { toggleTheme(); renderTopbar(); graphs.forEach((g) => g._draw?.()); },
    }, icon(S.theme === "dark" ? "sun" : "moon")),
    // One toggle: shows the current language, a click switches to the other.
    h("button", {
      class: "lang-toggle top-ctl", type: "button", lang: getLang() === "zh" ? "zh" : "en",
      title: t("topbar.lang_switch"), "aria-label": t("topbar.lang_switch"),
      onclick: () => settingsKeep.ask(() => changeLanguage(getLang() === "zh" ? "en" : "zh")),
    }, getLang() === "zh" ? "中" : "EN"), // i18n-ignore: language codes
    workspaceButton("settings", "settings-top-btn top-ctl"),
    account,
    h("button", {
      class: "mobile-menu-btn", type: "button", title: t("action.more"), "aria-label": t("app.more_nav"),
      onclick: (event) => openAppMenu({ trigger: event.currentTarget }),
    }, icon("more")));
  topbar.appendChild(actions);
  renderActivityFoot();
  syncThemeColor(S.theme);
}

// Assistant and Settings each have their own button (no shared pill); the
// Settings one in the top bar only shows where there is no activity bar.
// The Assistant is the star everywhere; Sessions keep the chat bubble.
const WORKSPACE_BUTTONS = { assistant: ["nav.assistant", "sparkles"], settings: ["nav.settings", "settings"] };

function workspaceButton(id, extraClass, title = null, { side = false } = {}) {
  const [label, iconName] = WORKSPACE_BUTTONS[id];
  const active = workspaceForTab(S.tab) === id;
  return h("button", {
    class: `${side ? "wb-act" : "icon-btn"} ${extraClass} workspace-btn ${active ? (side ? "on" : "active") : ""}`.trim(),
    type: "button", "data-workspace": id, title: title || t(label), "aria-label": t(label),
    "aria-current": active ? "page" : undefined,
    onclick: () => navigateWorkspace(id),
  }, icon(iconName, side ? "sm" : undefined));
}

// Settings at one tab (or section): the About button, the palette.
function openSettingsAt(id) {
  if (!guardDemoPreview(ctx, { workspace: "settings", action: "settings" })) return;
  const target = settingsTarget(id);
  if (!target) return;
  try {
    localStorage.setItem("ark.settingsScope", target.scope);
    // A section id opens its tab scrolled to the section; a "mine" view's first
    // section keeps the section id so Settings opens the "Just me" view.
    localStorage.setItem("ark.settingsTab", target.section || (target.view === "mine" ? String(id) : target.tab));
  } catch { /* storage unavailable */ }
  const searchParams = new URLSearchParams(location.search);
  const hadSettingsQuery = searchParams.has("settings") || searchParams.has("scope");
  if (hadSettingsQuery) {
    searchParams.delete("settings");
    searchParams.delete("scope");
  }
  const cleanSearch = searchParams.toString() ? `?${searchParams.toString()}` : "";
  if (S.tab !== "settings") {
    if (hadSettingsQuery) {
      history.replaceState(history.state, "", `${location.pathname}${cleanSearch}${location.hash}`);
    }
    navigateWorkspace("settings");
    return;
  }
  // A #/settings?settings=… or #/settings/<id> link would win over the stored tab.
  if (hadSettingsQuery || String(location.hash).includes("?") || /^#\/?settings\/./.test(location.hash)) {
    history.replaceState(history.state, "", `${location.pathname}${cleanSearch}#/settings`);
  }
  renderRoute({ keepScroll: false });
}

// Bottom of the workbench activity bar (as in VS Code): About, Settings, then
// the account avatar, whose menu opens to the right of the bar.
const activityFoot = h("div", { class: "wb-activity-foot" });
function renderActivityFoot() {
  clear(activityFoot);
  activityFoot.append(aboutActivityButton(() => openSettingsAt("about")));
  activityFoot.append(workspaceButton("settings", "wb-foot-btn", null, { side: true }));
  const account = accountMenuButton(ctx, { side: true });
  if (account) activityFoot.append(account);
  setActivityFooter(activityFoot);
}

function syncWorkspaceButtons() {
  const activeWorkspace = workspaceForTab(S.tab);
  for (const button of document.querySelectorAll(".workspace-btn[data-workspace]")) {
    const active = button.dataset.workspace === activeWorkspace;
    button.classList.toggle(button.classList.contains("wb-act") ? "on" : "active", active);
    if (active) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  }
}

// Count of items waiting on the user, shown on the Home tab.
function needsBadge() {
  const questions = agentQuestions(ctx).length;
  const n = needsCount(S.needsYou) + assignedCount(assignedEntries(S.needsAssigned || [], S.needsYou)) + unreadReplies(S.needsReplies)
    + questions;
  // Orange while something waits that was not opened yet, grey otherwise.
  const unseen = unseenCount(S.needsYou || [], needsNewKeys(ctx))
    + assignedEntries(S.needsAssigned || [], S.needsYou).reduce((k, e) => k + (e.units || []).filter((u) => u.new).length, 0)
    + unreadReplies(S.needsReplies) + questions;
  return h("span", {
    class: `tab-badge needs-badge ${unseen ? "" : "seen"}`.trim(), hidden: n ? undefined : true,
    title: `${t("needs.title")}: ${n}`, "aria-label": `${t("needs.title")}: ${n}`,
  }, String(n));
}

// Update in place: replacing nodes inside a tab between pointerdown and click
// can swallow the navigation (see the note in renderRoute).
function syncNeedsBadge() {
  const badge = topbar.querySelector('.tab[data-workspace="home"] .needs-badge');
  if (!badge) return;
  const fresh = needsBadge();
  badge.textContent = fresh.textContent;
  badge.className = fresh.className;
  badge.hidden = fresh.hidden;
  badge.title = fresh.title;
  badge.setAttribute("aria-label", fresh.getAttribute("aria-label"));
}

// Sessions that stopped and wait for the person (not opened since), on
// Execute, its Runs sub-tab and the phone tab bar: red while one failed,
// orange otherwise (session-notices.js).
function sessionBubble() {
  const b = noticeBubble(sessionNotices(ctx).items);
  const label = b.n ? t("session.notice.bubble", { n: b.n }) : "";
  return h("span", {
    class: `tab-badge session-badge ${b.state}`, hidden: b.n ? undefined : true, "data-session-badge": "",
    title: label, "aria-label": label,
  }, b.text);
}

// In place, like syncNeedsBadge.
function syncSessionBubbles() {
  if (S.project && sessionNotices(ctx).project !== String(S.project.id || "")) refreshSessionNotices(ctx);
  const fresh = sessionBubble();
  for (const badge of document.querySelectorAll("[data-session-badge]")) {
    badge.textContent = fresh.textContent;
    badge.className = fresh.className;
    badge.hidden = fresh.hidden;
    badge.title = fresh.title;
    badge.setAttribute("aria-label", fresh.getAttribute("aria-label"));
  }
}

// The top-bar left layout toggle controls whichever left sidebar the current
// view has: the filter rail (Research/Map) or the Editor's Explorer. Each keeps
// its own remembered state; other views have no left panel.
// Top-bar layout toggles.  With the workbench shell (desktop) they show/hide
// the left sidebar, right sidebar and bottom panel, whatever views those
// hold; in the classic layout (980px and below) they keep their old meaning.
function layoutToggleInfo(name) {
  const place = name.replace("panel-", "");
  if (shellActive()) {
    const state = containerState(place);
    return {
      active: state.shown, disabled: !state.available,
      label: state.available ? t("workbench.toggle_container", { place: containerTitle(place) })
        : t("workbench.container_empty", { place: containerTitle(place) }),
    };
  }
  if (name === "panel-left") {
    const left = leftPanel();
    return { active: left.visible, disabled: left.kind === "none", label: left.label };
  }
  if (name === "panel-right") return { active: S.inspectorPane !== false, disabled: false, label: t("app.toggle.inspector") };
  return { active: Boolean(S.sessionDock), disabled: false, label: t("app.toggle.session_dock") };
}

async function onLayoutToggle(name) {
  const place = name.replace("panel-", "");
  if (shellActive()) {
    if (containerState(place).available) toggleWorkbenchContainer(place);
    return;
  }
  if (name === "panel-left") {
    const panel = leftPanel();
    if (panel.kind === "filters") {
      S.filtersVisible = S.filtersVisible === false;
      localStorage.setItem("ark.filtersVisible", S.filtersVisible ? "1" : "0");
      renderRoute({ keepScroll: true });
    } else if (panel.kind === "explorer") {
      setExplorerVisible(!editorExplorerVisible());
    }
    return;
  }
  if (name === "panel-right") {
    S.inspectorPane = S.inspectorPane === false;
    localStorage.setItem("ark.inspectorPane", S.inspectorPane ? "1" : "0");
    document.body.classList.toggle("inspector-pinned", S.inspectorPane && S.drawerOpen);
    if (!S.inspectorPane) closeInspector(ctx);
    else if (S.drawerOpen && (S.multi || S.detail?.id)) await reopenInspector();
    else showInspectorPlaceholder(ctx);
    renderTopbar();
    return;
  }
  toggleSessionDock(ctx);
  renderTopbar();
}

// ------------------------------------------------------------- workbench
// Register the existing panels as workbench views and keep the legacy
// panel flags (filtersVisible, inspectorPane, sessionDock) mirroring the
// container that holds each view, so code that reads them keeps working.
//
// The built-in views are first-party view plugins (view-plugins.js,
// plugin-host.js): the same registry and lifecycle as user plugins.  Panel
// views mount their element; Filters, Explorer, Details and the Assistant
// are rendered into their container by their owners (viewHost(id)).
// `update({ reason: "show" })` is the former onShow hook.
const FILTER_TABS = ["ideas", "plan", "map"];
const panelPlugin = (panel) => ({
  mount: (container) => container.appendChild(panel.el),
  update: (state) => { if (state.reason === "show") panel.shown?.(); },
});
function setupWorkbench() {
  initPluginHost(ctx);
  registerGitGraphViewIfEnabled(ctx);
  registerBuiltinView("filters", {}, { applies: (state) => FILTER_TABS.includes(state.tab) });
  registerBuiltinView("explorer", {}, {
    applies: (state) => state.tab === "editor",
    actions: () => [{ icon: "target", title: t("editor.reveal"), onClick: () => revealActiveFile() }],
    menu: () => [
      { label: t("editor.reveal"), icon: "target", onClick: () => revealActiveFile() },
      { label: t("editor.auto_reveal"), checked: editorAutoReveal(), onClick: () => setEditorAutoReveal(!editorAutoReveal()) },
    ],
  });
  // Topics, lines and the open topic's outline; a drawer on the topic page
  // without the shell, where the element moves (views/topics.js).
  const topicsView = topicsExplorer(ctx);
  let topicsHost = null;
  ctx.reattachTopicsView = () => {
    if (topicsHost && topicsView.el.parentElement !== topicsHost) topicsHost.appendChild(topicsView.el);
    topicsView.applyShown();
  };
  const isFullWorkbench = () => getUiMode(S.session?.user) !== "simple";
  registerBuiltinView("topics", {
    mount: (container) => { topicsHost = container; ctx.reattachTopicsView(); },
    update: (state) => {
      if (state.reason !== "show") return;
      ctx.reattachTopicsView();
      topicsView.shownInView();
    },
  }, {
    applies: (state) => (isFullWorkbench() ? state.tab !== "settings" : state.tab === "map"),
    actions: () => [
      ...(isFullWorkbench() ? [{ icon: "plus", title: t("topic.new"), onClick: () => openNewTopic(ctx) }] : []),
      { icon: "refresh", title: t("action.refresh"), onClick: () => topicsView.load({ force: true }) },
    ],
  });
  registerBuiltinView("details", {}, { applies: (state) => Boolean(state.drawerOpen) || !["tasks", "editor"].includes(state.tab) });
  registerBuiltinView("assistant", {
    update: (state) => {
      if (state.reason !== "show") return;
      S.sessionDock = true;
      mountSessionDock(ctx, { force: true });
    },
  }, {
    applies: (state) => state.tab !== "chat",
    tooltip: () => t("session.dock.subtitle"),
    actions: () => [
      { icon: "settings", title: t("chat.settings"), onClick: () => openSettingsAt("assistant") },
      { icon: "sparkles", title: t("session.dock.full_chat"), onClick: () => navigate("chat") },
    ],
    menu: () => [
      { label: t("chat.settings"), icon: "settings", onClick: () => openSettingsAt("assistant") },
      { label: t("chat.clear_history"), icon: "trash", danger: true, onClick: () => clearAssistantHistory(ctx) },
    ],
  });
  // Former Execute › Files: git review and the project terminal.
  const changes = createChangesPanel({
    onOpenDiff: (path, base) => openInEditor(ctx, { kind: "diff", path, base }, { preview: true }),
    onCount: () => renderWorkbench(),
  });
  registerBuiltinView("changes", panelPlugin(changes), { applies: (state) => isFullWorkbench() && state.tab === "editor", badge: () => changes.count() || "" });
  // Local graph sits with Details (right sidebar): both follow the selection.
  const localGraph = createLocalGraphPanel(ctx);
  registerBuiltinView("localgraph", panelPlugin(localGraph), {
    // Hidden in Simple mode; in Full mode shown beside Details / unit tabs.
    applies: (state) => isFullWorkbench() && (Boolean(state.drawerOpen)
      || (state.tab === "editor" ? String(state.editorKey || "").startsWith("unit:") : !["tasks", "settings", "chat"].includes(state.tab))),
  });
  window.addEventListener("ark:selection", () => renderWorkbench());
  searchPanel = createSearchPanel(ctx, { onReplaced: (paths) => workspaceFilesChanged(paths) });
  // In the Editor, Search is a section of the Explorer (with the Outline and
  // Timeline, views/editor.js); its element moves there and comes back here.
  ctx.searchPanel = searchPanel;
  let searchHost = null;
  registerBuiltinView("search", {
    mount: (container) => { searchHost = container; container.appendChild(searchPanel.el); },
    update: (state) => {
      if (state.reason !== "show") return;
      if (searchHost && searchPanel.el.parentElement !== searchHost) searchHost.appendChild(searchPanel.el);
      searchPanel.shown?.();
    },
  }, { applies: (state) => state.tab !== "editor" });
  const terminal = createTerminalPanel();
  registerBuiltinView("terminal", panelPlugin(terminal), { applies: (state) => isFullWorkbench() && ["editor", "tasks"].includes(state.tab) });
  // "Open in Terminal" (Explorer, editor tabs): a new shell in that folder.
  ctx.openTerminal = (folder) => {
    showView("terminal", true);
    terminal.openAt(folder || "");
  };
  // Agent sessions as a chat beside the work; shares one stream with Execute › Sessions.
  sessionSidebar = createSessionSidebar(ctx);
  // Execute › Runs: its list shows in the Sessions view, its details in Session properties.
  registerBuiltinView("sessionprops", {}, { applies: (state) => state.tab === "tasks" && state.taskView === "sessions" });
  // The Sessions view's header buttons follow its mode (list or conversation).
  window.addEventListener("ark:view-actions", () => renderWorkbench());
  ctx.sessionPage = {
    mount({ list, props }) {
      sessionSidebar.showList(list);
      const host = viewHost("sessionprops");
      if (host) host.replaceChildren(props);
      // The list is how the page is used: open its view; show the properties when their bar is open.
      requestAnimationFrame(() => { showView("sessions", true); revealView("sessionprops"); });
    },
    openProps: () => showView("sessionprops", true),
  };
  registerBuiltinView("sessions", panelPlugin(sessionSidebar), {
    tooltip: () => t("session.sidebar.tooltip"),
    // The list (Execute › Runs): launch and refresh; elsewhere a new chat and the page.
    actions: () => (sessionSidebar.listMode ? [
      { icon: "plus", title: t("session.runs_menu"), onClick: (event) => {
        const items = ctx.runsActions?.() || [{ label: t("session.sidebar.new"), icon: "plus", onClick: () => ctx.openSessionLaunch?.({}) }];
        const rect = event?.currentTarget?.getBoundingClientRect?.() || { left: 80, bottom: 80 };
        openContextMenu({ x: rect.left, y: rect.bottom + 4, items, returnFocus: event?.currentTarget || null });
      } },
      { icon: "refresh", title: t("action.refresh"), onClick: () => sessionSidebar.refreshList() },
    ] : [
      { icon: "plus", title: t("session.sidebar.new"), onClick: () => sessionSidebar.newSession() },
      { icon: "external", title: t("session.sidebar.open_page"), onClick: () => sessionSidebar.openPage() },
    ]),
  });
  initWorkbench(ctx, { onLayoutChange: onWorkbenchChange });
  if (shellActive()) syncPanelFlags();
  loadUserPlugins().catch(() => {}); // user plugins; off unless enabled (Settings > Plugins)
}
// "Files" (old Execute tab, mobile menu, deep links) now means the Editor
// with its explorer shown.
function openProjectFiles() {
  navigateWorkspace("editor");
  if (shellActive()) requestAnimationFrame(() => setExplorerVisible(true));
}

let searchPanel = null;
let sessionSidebar = null;

// "Message agent" (agent-messages.js messageAgent): an ARK session or a
// conversation with an agent, in the Sessions sidebar; on narrow windows,
// and while the sidebar holds the Runs list, on Execute › Runs.
function openAgentConversationRoute(route) {
  if (route.to === "session" && route.id) {
    if (shellActive() && sessionSidebar && !sessionSidebar.listMode) {
      showView("sessions", true);
      sessionSidebar.openSession(route.id, { unit: route.unit || "", projectId: route.projectId || "" });
    } else {
      S.selectedSessionId = route.id;
      S.sessionThreadMode = "thread";
      navigateWorkspace("execute", "sessions");
    }
    return;
  }
  if (route.to === "conversation" && route.target) {
    const unit = route.unit || "";
    if (shellActive() && sessionSidebar && !sessionSidebar.listMode) {
      showView("sessions", true);
      sessionSidebar.openConversation(route.target, { unit });
      return;
    }
    // Narrow windows, or the sidebar holds the Runs list: the Runs page
    // lists conversations too and shows this one in its main area.
    if (ctx.runsConversation?.(route.target, { unit })) return;
    S.selectedConversation = route.target;
    S.pendingConversationUnit = unit;
    navigateWorkspace("execute", "sessions");
  }
}

window.addEventListener(OPEN_AGENT_CONVERSATION, (event) => {
  const route = event.detail || {};
  const isSession = Boolean(route.to === "session" && route.id);
  const isConv = Boolean(route.to === "conversation" && route.target);
  if (!isSession && !isConv) return;
  event.preventDefault();
  if (route.projectId && route.projectId !== S.project?.id) {
    if (isSession && shellActive() && sessionSidebar && !sessionSidebar.listMode) {
      openSessionInSidebar(route.id, { projectId: route.projectId, unit: route.unit || "" });
      return;
    }
    const name = (S.projects || []).find((p) => p.id === route.projectId)?.name || route.projectId;
    const useSidebar = Boolean(shellActive() && sessionSidebar && !sessionSidebar.listMode);
    const targetHash = isSession || !useSidebar ? "#/execute/sessions" : "#/home";
    switchProject({ id: route.projectId, name }, {
      targetHash,
      afterOpen: () => {
        if (isSession) {
          S.selectedSessionId = route.id;
          S.sessionThreadMode = "thread";
        } else {
          S.selectedConversation = route.target;
          S.pendingConversationUnit = route.unit || "";
        }
      },
    }).then(() => {
      if (S.project?.id === route.projectId && shellActive() && sessionSidebar && !sessionSidebar.listMode) {
        showView("sessions", true);
        if (isSession) sessionSidebar.openSession(route.id, { unit: route.unit || "" });
        else sessionSidebar.openConversation(route.target, { unit: route.unit || "" });
      }
    });
    return;
  }
  openAgentConversationRoute(route);
});

// Palette "Sessions sidebar": the docked chat on a wide window, the
// Sessions page on a narrow one (the workbench shell is desktop-only).
function openSessionSidebar() {
  if (shellActive()) showView("sessions", true);
  else navigateWorkspace("execute", "sessions");
}

function toggleSessionSidebar() {
  if (!shellActive()) {
    navigateWorkspace("execute", "sessions");
    return;
  }
  showView("sessions", !isViewDisplayed("sessions"));
}

function openSessionInSidebar(id, { projectId = "", unit = "" } = {}) {
  if (!id || !shellActive() || !sessionSidebar || sessionSidebar.listMode) return false;
  showView("sessions", true);
  sessionSidebar.openSession(id, { projectId, unit });
  return true;
}

function openAssistantSidebar() {
  if (shellActive()) { showView("assistant", true); S.sessionDock = true; mountSessionDock(ctx, { force: true }); focusSessionDock(); }
  else navigate("chat");
}
registerAssistantOpener(() => openAssistantSidebar(), () => ctx);

// Ctrl+Shift+F: Search view (prefilled with the selected text); F4 /
// Shift+F4 step through its results.
function searchKeyDown(event) {
  if (!searchPanel) return false;
  const mod = event.ctrlKey || event.metaKey;
  if (mod && event.shiftKey && !event.altKey && (event.code === "KeyF" || event.key === "F" || event.key === "f")) {
    event.preventDefault();
    const selected = String(window.getSelection?.() || "").trim();
    if (S.tab === "editor") {
      focusEditorSearch(selected.includes("\n") ? "" : selected.slice(0, 200));
      return true;
    }
    if (shellActive()) showView("search", true);
    else if (!document.querySelector(".wb-search")?.offsetParent) return true;
    requestAnimationFrame(() => searchPanel.focus(selected.includes("\n") ? "" : selected.slice(0, 200)));
    return true;
  }
  if (event.key === "F4" && !mod && !event.altKey && searchPanel.hasResults()) {
    event.preventDefault();
    searchPanel.step(event.shiftKey ? -1 : 1);
    return true;
  }
  return false;
}

function syncPanelFlags() {
  S.filtersVisible = viewContainerVisible("filters");
  S.inspectorPane = viewContainerVisible("details");
  S.sessionDock = viewContainerVisible("assistant");
  try {
    localStorage.setItem("ark.filtersVisible", S.filtersVisible ? "1" : "0");
    localStorage.setItem("ark.inspectorPane", S.inspectorPane ? "1" : "0");
    localStorage.setItem("ark.sessionDock", S.sessionDock ? "1" : "0");
  } catch { /* storage disabled */ }
}

async function onWorkbenchChange({ reason }) {
  if (reason === "breakpoint") {
    // Crossing 980px switches between the shell and the classic layout:
    // re-place the filter rail, the inspector and the assistant dock.
    if (shellActive()) syncPanelFlags();
    mountSessionDock(ctx);
    await settingsKeep.render(() => renderRoute({ keepScroll: true }));
    if (S.drawerOpen && (S.multi || S.detail?.id)) await reopenInspector();
    renderTopbar();
    return;
  }
  if (!shellActive()) return;
  const before = { inspector: S.inspectorPane, dock: S.sessionDock };
  syncPanelFlags();
  if (S.sessionDock !== before.dock) mountSessionDock(ctx);
  if (S.inspectorPane !== before.inspector) {
    if (!S.inspectorPane && S.drawerOpen) closeInspector(ctx);
    else if (S.inspectorPane && S.drawerOpen && (S.multi || S.detail?.id)) await reopenInspector();
    else showInspectorPlaceholder(ctx);
  }
  syncTopbar();
}

function leftPanel() {
  if (["ideas", "plan", "map"].includes(S.tab)) {
    return { kind: "filters", visible: S.filtersVisible !== false, label: t("app.toggle.filters") };
  }
  if (S.tab === "editor") return { kind: "explorer", visible: editorExplorerVisible(), label: t("app.toggle.explorer") };
  return { kind: "none", visible: false, label: t("app.toggle.no_left_panel") };
}

window.addEventListener(EXPLORER_CHANGED, () => syncTopbar());
window.addEventListener(WORKBENCH_CHANGED, () => syncTopbar());
window.addEventListener(PLUGINS_CHANGED, () => {
  if (!S.booted) return;
  renderTopbar();
  if (S.tab === "plugin") {
    if (!resolvePluginNavTab(S.pluginTab?.pluginId, S.pluginTab?.tabId)) {
      navigateWorkspace("home", { replace: true });
      return;
    }
    if (!appRoot.querySelector(".plugin-main-stage")) {
      renderCurrentOnly();
      return;
    }
  }
  if (S.tab === "overview") {
    renderCurrentOnly();
    return;
  }
  syncMainSlotsInPlace();
});

// The board across projects lives under Home but has its own top bar button:
// while it is open that button is highlighted, not the Home tab.
function topTabWorkspace() {
  return S.tab === "myboard" ? "" : workspaceForTab(S.tab);
}

function syncBoardButton(button) {
  const active = S.tab === "myboard";
  button.classList.toggle("active", active);
  if (active) button.setAttribute("aria-current", "page");
  else button.removeAttribute("aria-current");
  return button;
}

function syncTopbar() {
  if (!topbar.firstElementChild) {
    renderTopbar();
    return;
  }
  syncNeedsBadge();
  syncSessionBubbles();
  const activeWorkspace = topTabWorkspace();
  syncWorkspaceButtons();
  const board = topbar.querySelector(".board-top-btn");
  if (board) syncBoardButton(board);
  for (const button of topbar.querySelectorAll(".tab[data-workspace]")) {
    const active = isTopTabActive(button.dataset.workspace, activeWorkspace, S.taskView, getUiMode(S.session?.user));
    button.classList.toggle("active", active);
    if (active) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  }
  const activePluginTab = S.tab === "plugin" ? resolvePluginNavTab(S.pluginTab?.pluginId, S.pluginTab?.tabId) : null;
  for (const button of topbar.querySelectorAll(".tab.plugin-nav-tab[data-plugin-nav]")) {
    const active = Boolean(activePluginTab && button.dataset.pluginNav === activePluginTab.pluginId && button.dataset.pluginTab === activePluginTab.id);
    button.classList.toggle("active", active);
    if (active) button.setAttribute("aria-current", "page");
    else button.removeAttribute("aria-current");
  }
  for (const button of topbar.querySelectorAll(".layout-toggle[data-layout]")) {
    const info = layoutToggleInfo(button.dataset.layout);
    button.classList.toggle("on", info.active);
    button.setAttribute("aria-pressed", info.active ? "true" : "false");
    button.title = info.label;
    button.setAttribute("aria-label", info.label);
    if (info.disabled) button.setAttribute("aria-disabled", "true");
    else button.removeAttribute("aria-disabled");
  }
  const brand = topbar.querySelector(".brand");
  if (brand) {
    const brandTitle = S.project?.name ? `${t("app.menu.brand_title")} · ${S.project.name}` : t("app.menu.brand_title");
    brand.title = brandTitle;
    brand.setAttribute("aria-label", `ARK Studio · ${brandTitle}`);
  }
  const picker = topbar.querySelector(".project-picker");
  if (picker) {
    const name = S.project?.name || t("common.project");
    picker.querySelector(".p-name").textContent = name;
    picker.title = S.project?.path || name;
    picker.setAttribute("aria-label", `${t("app.menu.projects")}: ${name}`);
    picker.querySelector(".project-dot")?.classList.toggle("demo", Boolean(S.project?.demo));
    // The "Archived" badge follows the open project (archive-panel.js).
    const badge = picker.querySelector(".project-archived-pill");
    if (Boolean(badge) !== Boolean(S.project?.archived)) {
      if (badge) badge.remove();
      else picker.querySelector(".p-name")?.after(archivedBadge());
    }
    syncReviewDot(picker);
  }
  for (const button of topbar.querySelectorAll(".top-subtab[data-workspace-view]")) {
    const id = button.dataset.workspaceView;
    let active = false;
    if (activeWorkspace === "research") active = (id === "idea" && S.tab === "ideas") || (id === "review" && S.tab === "review");
    else if (activeWorkspace === "execute") active = (EXECUTE_VIEW_ALIASES[S.taskView] || "board") === (EXECUTE_VIEW_ALIASES[id] || id);
    else if (activeWorkspace === "output") active = (id === "distribution" ? "distribution" : "assets") === (S.tab === "distribution" ? "distribution" : "assets");
    button.classList.toggle("on", active);
    if (active) button.setAttribute("aria-current", "page"); else button.removeAttribute("aria-current");
  }
  for (const button of topbar.querySelectorAll(".top-subtab[data-workspace-stage]")) {
    const active = S.tab === "plan";
    button.classList.toggle("on", active);
    if (active) button.setAttribute("aria-current", "page"); else button.removeAttribute("aria-current");
  }
  const mobileFilter = topbar.querySelector(".mobile-filter-btn");
  if (mobileFilter) mobileFilter.classList.toggle("hidden", !["ideas", "plan", "map"].includes(S.tab));
  const mobileTitle = topbar.querySelector(".mobile-nav-title");
  if (mobileTitle) renderMobileNavTitle(mobileTitle);
  syncMobileNav();
}

// A language whose strings were not loaded yet (setLang) arrives later.
window.addEventListener("ark:lang-loaded", (event) => {
  if (event.detail?.lang) changeLanguage(event.detail.lang);
});

async function changeLanguage(lang) {
  setLanguage(lang);
  refreshStandby();
  refreshDiskGuard();
  renderMobileNav();
  renderTopbar();
  relocalizeSessionDock(ctx);
  sessionSidebar?.relocalize();
  await settingsKeep.render(() => renderRoute({ keepScroll: true }));
  // The inspector lives outside the route; rebuild it so its labels follow the language.
  if (S.drawerOpen && S.selectedId) await ctx.reloadDetail();
  ctx.guidance?.relocalize();
}

function onKeyDown(e) {
  // Editor save/close work inside the code textarea too.
  if (editorKeyDown(e)) return;
  if (workbenchKeyDown(e)) return;
  if (searchKeyDown(e)) return;
  if (pluginKeyDown(e)) return;
  if (shortcutMatches(e, getShortcut("palette"))) {
    e.preventDefault();
    openPalette();
    return;
  }
  if (shortcutMatches(e, getShortcut("chat"))) {
    e.preventDefault();
    document.querySelectorAll(".modal-backdrop, .drawer-scrim").forEach((el) => el.remove());
    if (S.tab === "chat") { focusChat(); return; }
    navigate("chat");
    setTimeout(focusChat, 80);
    return;
  }
  // Also from a text field: Alt+R types nothing, and a field being edited
  // holds the repaint back until it is done (refreshFromRemote).
  if (shortcutMatches(e, getShortcut("sync"))) {
    e.preventDefault();
    requestSync();
    return;
  }
  if (e.key === "Escape") {
    const palette = document.querySelector(".palette-backdrop");
    if (palette) { palette.remove(); return; }
    // Let modal dialogs and floating pickers consume Escape themselves.
    if (document.querySelector(".modal-backdrop, .bm-picker-pop")) return;
    const floating = document.querySelector("#overlay-root .drawer.floating, #overlay-root .drawer:not(.docked), .graph-popover-layer .drawer");
    if (floating) {
      e.preventDefault();
      closeInspector(ctx);
      return;
    }
    return;
  }
  const target = e.target;
  const typing = target && (["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName) || target.isContentEditable);
  if (typing) return;
  if (shortcutMatches(e, getShortcut("newUnit"))) {
    e.preventDefault();
    ctx.openCreate({});
  }
}

// ------------------------------------------------------------------ palette
function focusChat() {
  const input = document.querySelector(".chat-input");
  if (input) {
    input.focus();
    input.setSelectionRange?.(input.value.length, input.value.length);
  }
}

let paletteEl = null;
// The Editor's Ctrl+K chord prefix opens the palette when no second key follows.
window.addEventListener("ark:open-palette", () => openPalette());

function openPalette() {
  if (paletteEl) return;
  const commands = filterPaletteCommands([
    { id: "overview", label: t("palette.cmd.overview"), cat: t("palette.commands"), run: () => navigate("overview") },
    { id: "ideas", label: t("palette.cmd.ideas"), cat: t("palette.commands"), run: () => navigate("ideas") },
    { id: "sync", label: t("sync.now"), cat: t("palette.commands"), run: () => requestSync() },
    { id: "plan", label: t("palette.cmd.plan"), cat: t("palette.commands"), run: () => navigate("plan", "story") },
    { id: "map", label: t("palette.cmd.map"), cat: t("palette.commands"), run: () => navigate("map") },
    { id: "tasks", label: t("palette.cmd.tasks"), cat: t("palette.commands"), run: () => navigate("tasks") },
    { id: "production", label: t("palette.cmd.production"), cat: t("palette.commands"), run: () => navigate("production") },
    { id: "distribution", label: t("palette.cmd.distribution"), cat: t("palette.commands"), run: () => navigate("distribution") },
    { id: "chat", label: t("palette.cmd.chat"), cat: t("palette.commands"), run: () => { navigate("chat"); setTimeout(focusChat, 60); } },
    { id: "settings", label: t("palette.cmd.settings"), cat: t("palette.commands"), run: () => navigate("settings") },
    { id: "about", label: t("about.button"), cat: t("palette.commands"), run: () => openSettingsAt("about") },
    { id: "editor", label: t("palette.cmd.editor"), cat: t("palette.commands"), run: () => navigateWorkspace("editor") },
    { id: "editor-open", label: t("palette.cmd.editor_open"), cat: t("palette.commands"), run: () => { navigateWorkspace("editor"); setTimeout(focusQuickOpen, 120); } },
    { id: "new", label: t("palette.cmd.new"), cat: t("palette.commands"), run: () => ctx.openCreate({}) },
    { id: "import", label: t("palette.cmd.import"), cat: t("palette.commands"), run: () => { if (guardDemoPreview(ctx, { action: "import" })) openImportModal(ctx); } },
    { id: "assistant", label: t("palette.cmd.assistant"), cat: t("palette.commands"), run: () => { if (guardDemoPreview(ctx, { workspace: "assistant", action: "assistant" })) openAssistant(ctx); } },
    { id: "sessions-view", label: t("palette.cmd.sessions_view"), cat: t("palette.commands"), run: () => openSessionSidebar() },
    { id: "theme", label: t("palette.cmd.theme"), cat: t("palette.commands"), run: () => { toggleTheme(); renderTopbar(); } },
    { id: "ui-mode", label: t("palette.cmd.ui_mode"), cat: t("palette.commands"), run: () => { if (!guardDemoPreview(ctx, { action: "ui_mode" })) return; if (document.documentElement?.dataset?.onboardingLock === "1") return void toast(t("onboard.demo_preview.blocked_toast"), "info"); const next = getUiMode(S.session?.user) === "simple" ? "full" : "simple"; settingsKeep.ask(() => { setUiMode(next, S.session?.user); toast(t(`ui_mode.toast.${next}`), "ok"); }); } },
    { id: "onboarding", label: t("palette.cmd.onboarding"), cat: t("palette.commands"), run: () => restartOnboardingWalkthrough(ctx) },
    { id: "lang", label: t("palette.cmd.lang"), cat: t("palette.commands"), run: () => settingsKeep.ask(() => changeLanguage(getLang() === "zh" ? "en" : "zh")) },
    { id: "export", label: t("palette.cmd.export"), cat: t("palette.commands"), run: () => { if (guardDemoPreview(ctx, { action: "export" })) openExport(); } },
    ...presetCommands(t("workbench.preset.menu")),
    ...projectMoveCommands(ctx),
    ...editorPaletteCommands(),
    ...needsPaletteCommands(),
    ...pluginPaletteCommands(),
  ], getUiMode(S.session?.user) === "simple");
  let items = commands.map((c) => ({ type: "command", ...c }));
  let active = 0;
  const input = h("input", { placeholder: t("palette.placeholder"), autofocus: true });
  const list = h("div", { class: "palette-list" });
  const backdrop = h("div", { class: "palette-backdrop", onclick: (e) => { if (e.target === backdrop) close(); } });
  const box = h("div", { class: "palette-box", onclick: (e) => e.stopPropagation() },
    h("div", { class: "palette-input" }, icon("search", "sm"), input, h("span", { class: "kbd" }, "Esc")),
    list,
    h("div", { class: "palette-foot" }, h("span", null, t("palette.hint")), h("span", { style: { marginLeft: "auto" } }, "ARK Studio")));
  backdrop.appendChild(box);
  document.getElementById("overlay-root").appendChild(backdrop);
  paletteEl = backdrop;
  backdrop.closePalette = () => close();

  const render = () => {
    clear(list);
    if (!items.length) {
      list.appendChild(h("div", { class: "empty sm", style: { border: "0" } }, t("palette.empty")));
      return;
    }
    items.slice(0, 40).forEach((item, index) => {
      list.appendChild(h("div", {
        class: `palette-item ${index === active ? "on" : ""}`.trim(),
        // A unit result has the node menu (unit-menu.js), Locate in map included.
        dataset: item.type === "unit" ? { unitRef: item.unit.uid } : {},
        // Only move the highlight: re-rendering here would replace the row under
        // the pointer between mousedown and mouseup, so the click never fired.
        onmouseenter: (e) => {
          if (active === index) return;
          active = index;
          for (const row of list.children) row.classList.remove("on");
          e.currentTarget.classList.add("on");
        },
        onclick: () => choose(item),
      },
        item.type === "unit" ? typeBadge(item.unit.type) : icon("command", "sm"),
        h("span", { class: "t" }, item.type === "unit" ? `${item.unit.uid} · ${item.unit.title}` : item.label),
        item.keys ? h("span", { class: "kbd palette-keys" }, item.keys) : null,
        h("span", { class: "cat" }, item.type === "unit" ? t(`type.${item.unit.type}`) : item.cat)));
    });
  };
  let timer = null;
  input.addEventListener("input", () => {
    clearTimeout(timer);
    timer = setTimeout(async () => {
      const q = input.value.trim();
      if (!q) { items = commands.map((c) => ({ type: "command", ...c })); active = 0; render(); return; }
      const matches = commands.filter((c) => c.label.toLowerCase().includes(q.toLowerCase()));
      try {
        const data = await api.units({ q, limit: 8, facets: 0 });
        items = [...matches.map((c) => ({ type: "command", ...c })), ...data.items.map((u) => ({ type: "unit", unit: u, label: u.title }))];
      } catch {
        items = matches.map((c) => ({ type: "command", ...c }));
      }
      active = 0;
      render();
    }, 160);
  });
  input.addEventListener("keydown", (e) => {
    if (e.key === "ArrowDown") { e.preventDefault(); active = Math.min(items.length - 1, active + 1); render(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); active = Math.max(0, active - 1); render(); }
    else if (e.key === "Enter") { e.preventDefault(); if (items[active]) choose(items[active]); }
    else if (e.key === "Escape") { e.preventDefault(); close(); }
    else if (items[active]?.type === "unit" && isLocateShortcut(e)) { e.preventDefault(); e.stopPropagation(); close(); locateInMap(items[active].unit.uid); }
  });
  function choose(item) {
    close();
    if (item.type === "unit") ctx.openUnit(item.unit.uid);
    else item.run?.();
  }
  function close() {
    backdrop.remove();
    paletteEl = null;
    document.removeEventListener("keydown", onEsc);
  }
  function onEsc(e) { if (e.key === "Escape") close(); }
  document.addEventListener("keydown", onEsc);
  render();
  setTimeout(() => input.focus(), 20);
}

// ------------------------------------------------------------------- export
function openExport() {
  if (!guardDemoPreview(ctx, { action: "export" })) return;
  const options = [
    ["json", "JSON", t("app.export.json_desc")],
    ["markdown", "Markdown", t("app.export.markdown_desc")],
    ["csv", "CSV", t("app.export.csv_desc")],
    ["svg", "SVG", t("app.export.svg_desc")],
  ];
  const body = h("div", { class: "stack", style: { gap: "7px" } }, options.map(([format, label, desc]) => h("div", { class: "export-format-row" },
    h("button", {
      class: "project-row export-format-main", type: "button", style: { textAlign: "left" },
      onclick: () => { saveDownload(exportUrl(format, S.project?.id || ""), { filename: exportFileName(S.project?.name, format) }); modal.close(); },
    }, h("div", { class: "main" }, h("div", { class: "t" }, label), h("div", { class: "d" }, desc)), icon("download", "sm")),
    h("button", {
      class: "ghost-btn sm export-save-as", type: "button", title: t("download.save_as"),
      onclick: () => { saveDownloadAs(exportUrl(format, S.project?.id || ""), { filename: exportFileName(S.project?.name, format) }); modal.close(); },
    }, icon("save", "sm"), t("download.save_as")))));
  const modal = openModal({
    title: t("action.export"),
    body,
    actions: [{ label: t("action.close"), ghost: true }],
  });
}
