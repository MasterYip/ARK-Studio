// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Desktop Simple Mode Feed ("首页" for current project, "总看板" for all projects):
// Combines Zhihu-style Reading Feed (with inline "阅读全文/收起" + floating Comments/Attachments
// modal + visual media strip), Hot List, and Xiaohongshu Multi-Column Waterfall,
// with full NeedsYou interactive actions and Property Inspector Drawer via ctx.openUnit.
import { h, clear, relativeTime, fmtDateTime, richText, typesetMath } from "../dom.js";
import { applyRevalidatedUnit, resolveCardStarTarget, updateCardCommentButtonInCard } from "./simple-home-comments.js"; import { isImeComposing, trackImeComposition } from "../ime-guard.js"; import { optionMarkdownNodes } from "../inline-md.js";
import { t, hasKey, getLang } from "../i18n.js";
import { icon } from "../icons.js"; import { isRoadmapProposalItem, openRoadmapProposalCard, roadmapProposalCardActions } from "../roadmap-proposal.js"; import { buildDecisionQuickCapsules } from "../concept-help.js"; import { simpleFeedOptions, simpleModeActive } from "../simple-mode-ui.js";
import { api, apiFor, projectApi, projectRequest, authenticatedUrl, syncState } from "../api.js";
import { toast } from "../components.js";
import { openContextMenu } from "../context-menu.js";
import { displayName, userAvatar, agentAvatar } from "../users.js";
import { assigneeChip } from "../assignee.js";
import { keepDraft, dropDraft } from "../drafts.js";
import { attachImagePaste } from "../image-paste.js";
import { mediaFilename, mediaLightboxKind, openMediaLightbox } from "../image-viewer.js"; import { mediaSource } from "../editor-media.js";
import { saveDownloadAs } from "../download-link.js";
import { attachImageContextMenu } from "../image-copy.js";
import { attachVideoPreview } from "../video-preview.js";
import { openConversation } from "../agent-messages.js";
import { revealComment } from "../comment-reveal.js";
import { replyPayload } from "../comments-model.js";
import { commentsSection } from "../comments.js"; import { reviewGroupCommentsSection } from "../review-comments.js";
import { mediaKinds } from "../node-model.js";
import { reviewAcceptLabelKey, reviewAcceptStatus, reviewSendBackStatus, reviewAcceptedToastKey } from "../review-model.js"; import { createClaimChecksCompact } from "../review-claims.js";
import {
  reduceSimilarMenuItem,
  renderAutoApprovalCardStrip,
  createAutoApprovalRecordTracker,
  decorateDecisionOptionButton,
  decorateAutoApprovalActionButton,
  AUTO_APPROVAL_CHANGED,
} from "../auto-approval-ui.js";
import { createMarkerStarButton } from "../marker-actions.js"; import { openSubmitterSession, extractSubmitterSessionId, extractSubmitterSessionProject } from "../submitter-session.js";
import {
  NEEDS_CHANGED, REVIEW_SEEN, acceptUnit, sendBackUnit, decideUnit, abandonDecisionUnit, commentUnit,
  reviewGroupDialog, reviewGroupComment, revealAnchor, markOpened, setOpened,
  needsNewKeys, refreshNeedsNew, refreshNeeds, stripWheel, noteBlock,
} from "../needs-ui.js";
import { createBookmarksPanelController } from "../feed/feed-bookmarks-view.js"; import { createVisibleUnitHydrator } from "../feed/feed-hydrator.js";
import { createHistoryPanelController } from "../feed/feed-history-view.js";
import { renderUtilityChannelTabs } from "../feed/feed-marker-filter.js";
import {
  KIND_TONE, aiToolLabel, unitStatusLabel, highlightSearchText, coverPaletteFor,
  kindLabel, displayItemTitle, setupLayerBadges, channelLabel, fileExtLabel, createFilePreviewTile,
} from "../feed/feed-labels.js";
import { createFeedRemoteSyncController } from "../feed/feed-remote-sync.js";
import { cardKeys, decisionOptions, stripDecisionOptions } from "../needs-model.js";
import { projectCtx } from "../board-ui.js";
import { openSetupReview } from "./setup-resources.js";
import { sessionNotices } from "../session-notices.js";
import {
  SIMPLE_FEED_CHANNELS,
  COMMENT_SUB_CHANNELS,
  SIMPLE_FEED_LAYOUTS,
  NO_BRANCH_VALUE,
  NO_ASSIGNEE_VALUE,
  loadSimpleFeedLayout,
  saveSimpleFeedLayout,
  loadSimpleFeedFilters,
  saveSimpleFeedFilters,
  loadAiSearchEnabled,
  saveAiSearchEnabled,
  fromBoardItem,
  parseBoardFeed,
  parseProjectFallbackFeed,
  mergeFeedWithAllNodes,
  filterSearchAllNodes,
  normalizeAiSearchMarkdown,
  clampAiMarkdown,
  localizeAiSearchPhase, formatAiElapsed, summarizeAiTools, buildAiSearchPrompt,
  extractProjectOptions,
  extractBranchOptions,
  extractBranchTree,
  feedCardTopPill,
  extractAssigneeOptions,
  extractMediaRefs,
  mediaThumbUrl,
  itemMediaCount,
  buildSimpleFeedItemSig,
  fileExtensionInfo,
  sortMediaAttachments,
  foldExcerpt,
  fuzzyTextScore,
  filterFeedItems,
  channelCounts,
  channelUnreadCounts,
  commentSubKind,
  commentSubCounts,
  commentSubUnreadCounts,
  unreadItemsInChannel,
  needsKeysForFeedItem,
  hotHeatValue,
  isCriticalImportance,
  isHighImportance,
  simpleFeedViewStateKey,
  rememberSimpleFeedViewState,
  captureFeedAnchor,
  restoreFeedScrollTop,
} from "../simple-feed-model.js";

// Expanded cards, fetched units and pinned orders belong to the view, not to
// one render: a feed recreated by a keep-scroll repaint (Home from a live
// update, or any renderRoute({keepScroll:true}) caller) gets the same objects
// back, so an open card stays open and the order never jumps.  Bounded in
// simple-feed-model.js (least recently used views fall out).
const feedViewStates = new Map();
const FEED_VIEW_STATE_LIMIT = 8;

// Feeds mounted on the page right now (Home's, simple or full).  app.js reloads
// them in place for a remote change instead of rebuilding the overview.  The
// boards across projects (MyBoard) are driven by board-ui.js and stay out.
const liveFeeds = new Set();

/** The connected feeds; a page removed by a route change drops out here. */
function mountedFeeds() {
  for (const feed of liveFeeds) {
    if (!feed.page.isConnected) {
      feed.teardownSticky?.();
      liveFeeds.delete(feed);
    }
  }
  return liveFeeds;
}

/** Is a simple feed (Home, or Home's full feed) mounted on the page? */
export function hasMountedSimpleFeed() {
  return mountedFeeds().size > 0;
}

/** Is a mounted Home feed currently showing reading or waterfall with rendered cards? */
export function hasMountedReadingOrWaterfallFeed() {
  for (const feed of mountedFeeds()) {
    if (feed.isReadingOrWaterfall?.()) return true;
  }
  return false;
}

/** Reload every mounted feed in place; background project updates skip reading/waterfall. */
export function reloadMountedSimpleFeeds({ manual = false } = {}) {
  return Promise.all([...mountedFeeds()].map((feed) => feed.refreshInPlace({ manual })));
}

/**
 * Notify mounted Home feeds of a background server update without rebuilding the page or
 * shifting scroll: updates channel unread counts immediately, auto-applies only when resting
 * at scroll top, and surfaces a non-intrusive refresh pill while scrolled mid-feed (T-0573).
 */
export function notifyMountedSimpleFeedsRemote() {
  return Promise.all([...mountedFeeds()].map((feed) => feed.notifyRemoteUpdate?.()));
}

/** Project switch or sign-out: nothing remembered of the previous view is reused. */
export function clearSimpleFeedViewStates() {
  for (const feed of liveFeeds) feed.teardownSticky?.();
  feedViewStates.clear();
  liveFeeds.clear();
}

const MODAL_SORT_STORAGE_KEY = "ark.simpleFeed.modalSort.v1";

function loadModalSort() {
  try {
    return localStorage.getItem(MODAL_SORT_STORAGE_KEY) === "default" ? "default" : "latest";
  } catch {
    return "latest";
  }
}

function saveModalSort(mode) {
  const next = mode === "latest" ? "latest" : "default";
  try { localStorage.setItem(MODAL_SORT_STORAGE_KEY, next); } catch { /* ignore */ }
  return next;
}

export function renderSimpleHome(ctx, ov, {
  banners = [],
  scope = "project",
  renderLinesView = null,
  externalBoard = false,
  embedded = false,
  topBarSlot = null,
  defaultLayout = "reading",
  layoutStorageKey = "ark.simpleFeed.layout.v1",
  showAskAssistant = true,
  onLayoutChange = null,
} = {}) {
  const S = ctx.S;
  const currentProjectId = S.project?.id || "";
  const isLocal = Boolean(S.session?.local);
  const projectScoped = scope === "project" && Boolean(currentProjectId);
  if (currentProjectId && !needsNewKeys(ctx)) refreshNeedsNew(ctx);

  const page = h("div", {
    class: (externalBoard || embedded) ? "sf-page sf-embedded" : "page home-page ov-page sf-page",
    "data-simple-home": "1",
    "data-simple-scope": projectScoped ? "project" : "all",
    "data-ui-target": (externalBoard || embedded) ? undefined : "view.home",
  });
  for (const b of banners) if (b) page.appendChild(b);

  const filterScopeOpts = { scope: projectScoped ? "project" : "all", projectId: currentProjectId };
  const initialFilters = loadSimpleFeedFilters(typeof localStorage !== "undefined" ? localStorage : null, filterScopeOpts);
  let selectedChannel = "all";
  let selectedCommentSub = "all";
  let selectedBranch = initialFilters.branch;
  let selectedAssignee = initialFilters.assignee;
  const persistSimpleFilters = () => {
    saveSimpleFeedFilters(
      { branch: selectedBranch, assignee: selectedAssignee },
      typeof localStorage !== "undefined" ? localStorage : null,
      filterScopeOpts,
    );
  };
  let openToolPop = ""; // "" | "branch" | "assignee"
  const foldedBranches = new Set();
  let masonryObserver = null;
  let lastMasonryCols = 0;
  let lastMasonryItems = [];
  let externalOnlyUnread = false;
  let externalSelectedProjects = null; // null = all, string[] = filtered project IDs
  const feedUi = simpleFeedOptions(simpleModeActive(ctx));
  const allowLinesLayout = Boolean(renderLinesView) && feedUi.showLinesLayout;
  const layoutOpts = { storageKey: layoutStorageKey, defaultLayout };
  let layout = loadSimpleFeedLayout(undefined, layoutOpts);
  if (!allowLinesLayout && layout === "lines") layout = "reading";
  onLayoutChange?.(layout);
  let mountedLinesEl = null;
  let searchQuery = "";
  const selectedProjects = new Set();
  let allItems = [];
  let projectOptions = [];
  let loading = false;
  let lastBoardData = null;
  let localSetupState = null;

  // Zhihu-style inline expand state (preserved across filter toggles), fetched
  // units and pinned orders: kept per view (layout file + scope + project) so a
  // repaint of the page brings the very same sets and maps back.
  const viewState = rememberSimpleFeedViewState(feedViewStates, simpleFeedViewStateKey({
    layoutKey: layoutStorageKey,
    scope: projectScoped ? "project" : "all",
    projectId: projectScoped ? currentProjectId : "",
  }), () => ({
    expandedKeys: new Set(),
    unitDetailCache: new Map(),
    pinnedOrderByChannel: new Map(),
    pinnedWaterfallCols: new Map(),
    authorByKey: new Map(),
    hasLoadedBoard: false,
    userInteracted: false,
  }), { limit: FEED_VIEW_STATE_LIMIT });
  const expandedKeys = viewState.expandedKeys;
  const unitDetailCache = viewState.unitDetailCache; // `${projectId}\n${unitUid}` -> unit object
  const authorByKey = viewState.authorByKey || (viewState.authorByKey = new Map());
  const crossNeedsCache = new Map(); // `${projectId}\n${uid}` -> needs_you record
  const crossHydratedProjects = new Set();
  // Pin displayed order per channel and waterfall column assignments for the entire
  // page visit so clicking unread cards or switching views/tabs never re-orders items.
  // Order only resets on explicit refresh (`fresh`) or leaving the project.
  const pinnedOrderByChannel = viewState.pinnedOrderByChannel; // channel -> Map<stableKey, rankIndex>
  const pinnedWaterfallCols = viewState.pinnedWaterfallCols; // `${pinKey}|${colCount}` -> Map<stableKey, colIdx>
  // Comment-channel items clicked in this view: unread badge clears immediately, and the
  // item is pruned on the next refresh or channel/subtab/layout/project switch.
  const readCommentKeys = new Set();
  // A recreated feed continues the view: the board was already loaded and the
  // person has been here, so the restored pinned order is kept as it is.
  let hasLoadedBoard = Boolean(viewState.hasLoadedBoard);
  let userInteracted = Boolean(viewState.userInteracted);
  let lastRenderedSig = "";
  let searchMinHeight = 0;
  const markBoardLoaded = () => { hasLoadedBoard = true; viewState.hasLoadedBoard = true; };
  const markInteracted = () => { userInteracted = true; viewState.userInteracted = true; };

  const clearPinnedOrders = () => {
    pinnedOrderByChannel.clear();
    pinnedWaterfallCols.clear();
  };

  const pinAllChannelsIfNeeded = (items) => {
    if (!Array.isArray(items) || !items.length) return;
    for (const ch of SIMPLE_FEED_CHANNELS) {
      if (ch === "comment") {
        for (const sub of COMMENT_SUB_CHANNELS) {
          const key = `comment:${sub}`;
          if (pinnedOrderByChannel.has(key)) continue;
          const ordered = filterFeedItems(items, { channel: "comment", commentSub: sub });
          if (ordered.length) pinnedOrderByChannel.set(key, new Map(ordered.map((it, idx) => [it.stableKey, idx])));
        }
        continue;
      }
      if (pinnedOrderByChannel.has(ch)) continue;
      const ordered = filterFeedItems(items, { channel: ch });
      if (ordered.length) pinnedOrderByChannel.set(ch, new Map(ordered.map((it, idx) => [it.stableKey, idx])));
    }
  };

  const stabilizeChannelOrder = (channel, items) => {
    if (!items.length) return items;
    let order = pinnedOrderByChannel.get(channel);
    if (!order) {
      order = new Map(items.map((it, idx) => [it.stableKey, idx]));
      pinnedOrderByChannel.set(channel, order);
      return items;
    }
    for (const it of items) {
      if (!order.has(it.stableKey)) order.set(it.stableKey, order.size);
    }
    return items.slice().sort((a, b) => (order.get(a.stableKey) ?? 0) - (order.get(b.stableKey) ?? 0));
  };

  const targetCtxFor = (item) => {
    if (!item?.projectId || item.projectId === currentProjectId) return ctx;
    return projectCtx(ctx, { id: item.projectId, name: item.projectName || item.projectId });
  };

  const buildNeedsLookup = () => {
    const map = new Map(crossNeedsCache);
    for (const n of S.needsYou || []) {
      const u = n?.uid || n?.unit_uid || n?.id;
      if (!u) continue;
      map.set(u, n);
      if (currentProjectId) map.set(`${currentProjectId}\n${u}`, n);
    }
    return map;
  };

  const rawUnitFor = (item) => {
    const base = item.rawItem && typeof item.rawItem === "object" ? item.rawItem : {};
    return {
      ...base,
      uid: item.unitUid || base.uid || item.uid,
      title: item.title || base.title || "",
      status: item.status || base.status || (item.kind === "acceptance" || item.kind === "approval" ? "review" : ""),
      review_kind: item.reviewKind || base.review_kind || (item.kind === "approval" ? "approval" : ""),
      kind: item.kind === "decision" ? "decision" : (base.kind || item.kind),
    };
  };

  const syncItemFromFullUnit = (item, unit, { syncDom = true } = {}) => {
    if (!item || !unit) return;
    const richMedia = extractMediaRefs(unit, unit.body || "", unit.review_note || "", { projectId: item.projectId, currentProjectId });
    if (richMedia.length) { item.media = richMedia; item.mediaCount = richMedia.length; }
    else { item.mediaCount = (item.media || []).length; }
    if (Array.isArray(unit.comments)) item.commentCount = unit.comments.length;
    if (Array.isArray(unit.tags)) item.tags = unit.tags.filter((x) => typeof x === "string");
    if (syncDom) {
      updateCardAttachButton(item, item.mediaCount);
      updateCardCommentButton(item, item.commentCount);
      if (Array.isArray(unit.tags)) syncCardTags(item, item.tags);
    }
  };

  const fetchFullUnit = async (item, { force = false } = {}) => {
    if (!item?.unitUid) return null;
    const key = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    if (!force && unitDetailCache.has(key)) { const cached = unitDetailCache.get(key); syncItemFromFullUnit(item, cached); return cached; }
    const res = await apiFor(targetCtxFor(item)).unit(item.unitUid);
    const unit = res?.unit || null;
    if (unit) { unitDetailCache.set(key, unit); syncItemFromFullUnit(item, unit); }
    return unit;
  };

  const hydrateVisibleCards = createVisibleUnitHydrator({
    maxItems: 24, concurrency: 4,
    keyOf: (it) => `${it?.projectId || currentProjectId}\n${it?.unitUid || ""}`,
    isCached: (k, it) => { const c = unitDetailCache.get(k); if (c) { syncItemFromFullUnit(it, c); return true; } return false; },
    isAlive: () => feedHost.isConnected,
    fetchOne: (it) => fetchFullUnit(it),
  });

  const showDoneUnreadSessions = () => {
    const sp = lastBoardData?.session_prefs;
    if (sp && typeof sp.show_done_unread === "boolean") return Boolean(sp.done_unread && sp.show_done_unread);
    const prefs = sessionNotices(ctx)?.prefs;
    return Boolean(prefs?.done_unread && prefs?.show_done_unread);
  };

  const keepFeedItem = (it) => Boolean(it)
    && !readCommentKeys.has(it.stableKey)
    && (
      (it.kind !== "session" && it.targetKind !== "session")
      || commentSubKind(it) === "waiting"
      || (showDoneUnreadSessions() && String(it.status || "").toLowerCase() === "done")
    );

  const pruneReadCommentItems = () => {
    if (!readCommentKeys.size) return false;
    const before = allItems.length;
    allItems = allItems.filter((it) => !readCommentKeys.has(it.stableKey));
    return allItems.length !== before;
  };

  const buildFallback = () => {
    const freshKeys = needsNewKeys(ctx);
    const fallback = parseProjectFallbackFeed({
      project: S.project,
      needsYou: S.needsYou || [],
      needsReplies: S.needsReplies || [],
      needsAssigned: S.needsAssigned || [],
      units: S.units || [],
      sessions: [],
      setupState: localSetupState, viewerUser: isLocal ? "" : (S.session?.user || ""),
    }).filter(keepFeedItem);
    for (const it of fallback) {
      if (freshKeys && !it.unread && it.unitUid && freshKeys.has(it.unitUid)) it.unread = true;
      const cachedAuthor = authorByKey.get(it.stableKey);
      if (it.byAssistant) it.authorLabel = t("needs.replies.assistant"); const rawLbl = String(it.authorLabel || "").trim();
      const needsRichAuthor = !rawLbl
        || rawLbl.startsWith("agent:")
        || (!it.authorIsAgent && cachedAuthor?.authorIsAgent);
      if (cachedAuthor && needsRichAuthor) {
        it.authorLabel = cachedAuthor.authorLabel; it.authorUser = cachedAuthor.authorUser;
        it.authorIsAgent = cachedAuthor.authorIsAgent; if (!it.authorSessionId && cachedAuthor.authorSessionId) it.authorSessionId = cachedAuthor.authorSessionId;
      } else if (!it.authorSessionId && cachedAuthor?.authorSessionId) { it.authorSessionId = cachedAuthor.authorSessionId; }
    }
    allItems = fallback;
    projectOptions = projectScoped ? [] : extractProjectOptions(null, fallback);
  };

  const refreshLocalSetupState = async () => {
    if (typeof api?.setupState !== "function") return;
    try {
      localSetupState = await api.setupState();
    } catch {
      localSetupState = null;
    }
  };

  const applyLinesSearchFilter = () => {
    const root = mountedLinesEl?.isConnected ? mountedLinesEl : feedHost?.querySelector?.(".needs-panel");
    if (!root) return;
    mountedLinesEl = root;
    const needle = String(searchQuery || "").trim().toLowerCase();
    for (const row of root.querySelectorAll(".hc-item, .needs-row, .needs-card, .hc-row, .mb-card, .needs-entry")) {
      if (row.closest?.(".hc-item") && row.closest(".hc-item") !== row) continue;
      if (!needle) { row.hidden = false; continue; }
      const text = `${row.dataset?.unitRef || ""} ${row.textContent || ""}`;
      row.hidden = !(text.toLowerCase().includes(needle) || fuzzyTextScore(text, needle) >= 0.42);
    }
    for (const group of [...root.querySelectorAll(".line-tree-node, .needs-group, .hc-group")].reverse()) {
      if (!needle) { group.hidden = false; continue; }
      const groupRows = group.querySelectorAll(".hc-item, .needs-row, .needs-card, .hc-row, .mb-card, .needs-entry");
      if (groupRows.length) group.hidden = ![...groupRows].some((r) => !r.hidden);
    }
  };

  // ------------------------------------------------ All-nodes Search & AI Search
  let nodeSearchGen = 0;
  let nodeSearchTimer = 0;
  let nodeSearchAbort = null;
  let remoteSearchQuery = "";
  let remoteSearchResults = [];
  let remoteSearching = false;
  let cachedProjectsList = null;
  let cachedProjectsPromise = null;
  let localUnitsCacheRef = null;
  let localUnitsCacheProj = "";
  let localUnitsCacheNodes = [];

  let aiSearchEnabled = loadAiSearchEnabled(), aiSearchGen = 0, aiSearchTimer = 0, aiSearchAbort = null, aiRepaintTimer = 0;
  let aiSearchQuery = "", aiStarted = false, aiStreaming = false, aiAnswer = "", aiPhase = "", aiError = "";
  let aiStopped = false, aiExpanded = false, aiToolsExpanded = false;
  let aiStartedAt = 0, aiElapsedMs = 0, aiElapsedTimer = 0, aiElapsedEl = null;
  const aiTools = new Map();
  const aiCardHost = h("div", { class: "sf-ai-card-slot", "data-sf-ai-card-slot": "1" });

  const getLocalUnitNodes = () => {
    const units = Array.isArray(S.units) ? S.units : [];
    if (units === localUnitsCacheRef && currentProjectId === localUnitsCacheProj) {
      return localUnitsCacheNodes;
    }
    localUnitsCacheRef = units;
    localUnitsCacheProj = currentProjectId;
    const stubProj = { id: currentProjectId, name: S.project?.name || currentProjectId };
    const mapped = [];
    for (const u of units) {
      if (!u) continue;
      const it = fromBoardItem(stubProj, u, "unit", { currentProjectId });
      if (it) mapped.push(it);
    }
    localUnitsCacheNodes = mapped;
    return mapped;
  };

  const cancelNodeSearch = ({ clearResults = true } = {}) => {
    nodeSearchGen += 1;
    if (nodeSearchTimer) {
      clearTimeout(nodeSearchTimer);
      nodeSearchTimer = 0;
    }
    if (nodeSearchAbort) {
      nodeSearchAbort.abort();
      nodeSearchAbort = null;
    }
    remoteSearching = false;
    if (clearResults) {
      remoteSearchQuery = "";
      remoteSearchResults = [];
    }
  };

  const stopAiElapsedTimer = () => {
    if (aiElapsedTimer) { clearInterval(aiElapsedTimer); aiElapsedTimer = 0; }
    if (aiStartedAt) aiElapsedMs = Math.max(aiElapsedMs, Date.now() - aiStartedAt);
  };

  const cancelAiSearch = ({ reset = true } = {}) => {
    aiSearchGen += 1;
    if (aiSearchTimer) { clearTimeout(aiSearchTimer); aiSearchTimer = 0; }
    if (aiRepaintTimer) { clearTimeout(aiRepaintTimer); aiRepaintTimer = 0; }
    stopAiElapsedTimer();
    if (aiSearchAbort) { aiSearchAbort.abort(); aiSearchAbort = null; }
    aiStreaming = false;
    aiPhase = "";
    if (reset) {
      aiSearchQuery = "";
      aiStarted = false;
      aiAnswer = "";
      aiError = "";
      aiStopped = false;
      aiExpanded = false;
      aiToolsExpanded = false;
      aiStartedAt = 0;
      aiElapsedMs = 0;
      aiElapsedEl = null;
      aiTools.clear();
      clear(aiCardHost);
    }
  };

  const teardownSearch = () => {
    cancelNodeSearch({ clearResults: false });
    cancelAiSearch({ reset: false });
  };

  const gatherAccessibleProjects = async () => {
    const projMap = new Map();
    const addProj = (p) => {
      if (!p || p.archived) return;
      const id = String(p.id || "").trim();
      if (!id || projMap.has(id)) return;
      const name = String(p.name || "").trim() || id;
      projMap.set(id, name);
    };
    for (const p of lastBoardData?.projects || []) addProj(p);
    for (const p of projectOptions || []) addProj(p);
    for (const p of S.projects || []) addProj(p);
    if (!cachedProjectsList && typeof api?.projects === "function" && !syncState.offline) {
      if (!cachedProjectsPromise) {
        cachedProjectsPromise = api.projects()
          .then((res) => {
            cachedProjectsList = Array.isArray(res?.projects) ? res.projects : [];
            return cachedProjectsList;
          })
          .catch(() => {
            cachedProjectsPromise = null;
            return [];
          });
      }
      const fetched = await cachedProjectsPromise;
      for (const p of fetched || []) addProj(p);
    } else if (Array.isArray(cachedProjectsList)) {
      for (const p of cachedProjectsList) addProj(p);
    }
    if (currentProjectId && !projMap.has(currentProjectId)) {
      projMap.set(currentProjectId, S.project?.name || currentProjectId);
    }
    return [...projMap.entries()].slice(0, 16);
  };

  const triggerRemoteAllNodesSearch = async (rawQuery) => {
    const query = String(rawQuery || "").trim();
    if (!query || !page.isConnected) return;
    if (nodeSearchTimer) {
      clearTimeout(nodeSearchTimer);
      nodeSearchTimer = 0;
    }
    const gen = ++nodeSearchGen;
    if (nodeSearchAbort) nodeSearchAbort.abort();
    const controller = typeof AbortController === "function" ? new AbortController() : null;
    nodeSearchAbort = controller;
    const signal = controller?.signal;
    remoteSearchQuery = query;
    remoteSearching = true;
    renderBody({ keepAnchor: false });

    if (syncState.offline) {
      remoteSearching = false;
      if (gen === nodeSearchGen && page.isConnected) renderBody({ keepAnchor: false });
      return;
    }

    try {
      const found = [];
      const seen = new Set();
      const pushUnits = (pid, pname, arr) => {
        const stubProj = { id: pid, name: pname || pid };
        let rank = 0;
        for (const u of arr || []) {
          if (!u) continue;
          const item = fromBoardItem(stubProj, u, "unit", { currentProjectId });
          if (!item || !item.unitUid) continue;
          const key = `${item.projectId}\n${item.unitUid}`;
          if (seen.has(key)) continue;
          seen.add(key);
          item.remoteMatchedQuery = query;
          item.serverMatch = true;
          item.serverRank = rank++;
          found.push(item);
        }
      };

      if (projectScoped) {
        const targetApi = apiFor(ctx);
        if (typeof targetApi?.units === "function") {
          const res = await targetApi.units(
            { facets: 0, slim: 1, limit: 60, sort: "updated", q: query },
            signal ? { signal } : {},
          );
          if (!page.isConnected) {
            teardownSearch();
            return;
          }
          const arr = Array.isArray(res?.items) ? res.items : (Array.isArray(res?.units) ? res.units : []);
          pushUnits(currentProjectId, S.project?.name || currentProjectId, arr);
        }
      } else {
        const targets = await gatherAccessibleProjects();
        if (!page.isConnected) {
          teardownSearch();
          return;
        }
        if (gen !== nodeSearchGen || signal?.aborted) return;
        const CONCURRENCY = 6;
        let idx = 0;
        const worker = async () => {
          while (idx < targets.length) {
            if (!page.isConnected) {
              teardownSearch();
              return;
            }
            if (gen !== nodeSearchGen || signal?.aborted) return;
            const cur = idx;
            idx += 1;
            const [pid, pname] = targets[cur];
            try {
              const res = await projectApi(pid).units(
                { facets: 0, slim: 1, limit: 40, sort: "updated", q: query },
                signal ? { signal } : {},
              );
              const arr = Array.isArray(res?.items) ? res.items : (Array.isArray(res?.units) ? res.units : []);
              pushUnits(pid, pname, arr);
            } catch (err) {
              if (err?.name === "AbortError" || signal?.aborted) throw err;
            }
          }
        };
        const runners = Array.from({ length: Math.min(CONCURRENCY, targets.length) }, () => worker());
        await Promise.all(runners);
      }

      if (!page.isConnected) {
        teardownSearch();
        return;
      }
      if (gen !== nodeSearchGen || signal?.aborted) return;
      remoteSearching = false;
      remoteSearchResults = found;
      renderBody({ keepAnchor: false });
    } catch (err) {
      if (err?.name === "AbortError" || gen !== nodeSearchGen || !page.isConnected) return;
      remoteSearching = false;
      renderBody({ keepAnchor: false });
    } finally {
      if (nodeSearchAbort === controller) nodeSearchAbort = null;
    }
  };

  const canRunAiSearch = () => !syncState.offline
    && !S.session?.read_only
    && typeof api?.chatStream === "function";

  const renderAiCard = () => {
    clear(aiCardHost);
    aiElapsedEl = null;
    const trimmed = String(searchQuery || "").trim();
    if (!aiSearchEnabled || !aiStarted || !trimmed || aiSearchQuery !== trimmed) return;

    const phaseLabel = localizeAiSearchPhase(aiPhase, t);
    const elapsedText = formatAiElapsed(aiStreaming && aiStartedAt ? (Date.now() - aiStartedAt) : aiElapsedMs);
    const elapsedNode = h("span", { class: "sf-ai-elapsed", "data-sf-ai-elapsed": "1" }, elapsedText);
    if (aiStreaming) aiElapsedEl = elapsedNode;
    const headerStatus = aiStreaming
      ? h("span", { class: "sf-ai-status" },
        h("span", { class: "sf-ai-pulse", "aria-hidden": "true" }, h("i"), h("i"), h("i")),
        h("span", { class: "sf-ai-phase" }, phaseLabel),
        elapsedNode)
      : (elapsedText ? elapsedNode : null);

    const actionBtn = aiStreaming
      ? h("button", {
        type: "button",
        class: "ghost-btn xs sf-ai-act-btn",
        "data-sf-ai-stop": "1",
        onclick: () => {
          cancelAiSearch({ reset: false });
          if (!aiAnswer.trim() && !aiError) aiStopped = true;
          renderAiCard();
        },
      }, icon("stop", "xs"), t("simple_feed.search.ai_stop"))
      : h("button", {
        type: "button",
        class: "ghost-btn xs sf-ai-act-btn",
        "data-sf-ai-retry": "1",
        onclick: () => triggerAiSearch(aiSearchQuery, { force: true }),
      }, icon("refresh", "xs"), t("simple_feed.search.ai_retry"));

    const head = h("div", { class: "sf-ai-head" },
      h("div", { class: "sf-ai-head-left" },
        h("span", { class: "sf-ai-head-ico", "aria-hidden": "true" }, icon("sparkles", "sm")),
        h("span", { class: "sf-ai-title" }, t("simple_feed.search.ai_header")),
        h("span", { class: "sf-ai-query-badge", title: aiSearchQuery }, aiSearchQuery)),
      h("div", { class: "sf-ai-head-right" }, headerStatus, actionBtn));

    const toolSummary = summarizeAiTools(aiTools, aiToolLabel, t);
    const toolsBar = toolSummary.total > 0
      ? h("div", { class: "sf-ai-tools-bar", "data-sf-ai-tools-bar": "1" },
        h("button", {
          type: "button",
          class: `sf-ai-tools-toggle${toolSummary.hasRunning ? " is-running" : ""}`,
          "data-sf-ai-tools-toggle": "1",
          "aria-expanded": aiToolsExpanded ? "true" : "false",
          onclick: () => { aiToolsExpanded = !aiToolsExpanded; renderAiCard(); },
        },
        icon(toolSummary.hasRunning ? "clock" : toolSummary.hasError ? "alert" : "check", "xs"),
        h("span", null, toolSummary.summaryText),
        h("span", { class: "sf-ai-tools-toggle-act" },
          `· ${t(aiToolsExpanded ? "simple_feed.search.ai_tools_collapse" : "simple_feed.search.ai_tools_expand")}`)),
        aiToolsExpanded
          ? h("div", { class: "sf-ai-tools" },
            ...[...aiTools.values()].map((tool) => {
              const running = tool.state === "running", failed = tool.ok === false, label = aiToolLabel(tool.name);
              const arg = tool.args?.ref || tool.args?.query || tool.args?.q || tool.args?.title || "";
              return h("span", {
                class: `sf-ai-tool-chip${running ? " is-running" : ""}${failed ? " is-err" : ""}`,
                title: arg ? `${label}: ${arg}` : label,
              }, icon(running ? "clock" : failed ? "alert" : "check", "xs"), h("span", null, label),
              arg ? h("span", { class: "sf-ai-tool-arg" }, String(arg).slice(0, 32)) : null);
            }))
          : null)
      : null;

    const body = h("div", { class: "sf-ai-body" });
    const normalized = normalizeAiSearchMarkdown(aiAnswer.trim());
    if (normalized) {
      const isLong = normalized.length > 360;
      const displayMd = (isLong && !aiExpanded) ? clampAiMarkdown(normalized, 360) : normalized;
      const mdEl = richText(displayMd, projectScoped && currentProjectId ? { project: currentProjectId } : {});
      queueMicrotask(() => { if (mdEl.isConnected) typesetMath(mdEl); });
      body.appendChild(h("div", {
        class: `sf-ai-answer read-body${aiStreaming ? " is-streaming" : ""}`,
      }, mdEl));
      if (isLong) {
        body.appendChild(h("div", { class: "sf-ai-expand-row" },
          h("button", {
            type: "button",
            class: `sf-ai-expand-btn${aiExpanded ? " is-expanded" : ""}`,
            "data-sf-ai-expand": "1",
            onclick: () => { aiExpanded = !aiExpanded; renderAiCard(); },
          },
          h("span", null, aiExpanded ? t("simple_feed.search.ai_collapse") : t("simple_feed.search.ai_expand")),
          icon("chevron", "xs"))));
      }
    } else if (aiError) {
      body.appendChild(h("div", { class: "sf-ai-error", role: "alert" }, icon("alert", "sm"), h("span", null, aiError)));
    } else if (aiStopped) {
      body.appendChild(h("p", { class: "sf-ai-muted muted" }, t("simple_feed.search.ai_stopped")));
    } else if (aiStreaming) {
      body.appendChild(h("p", { class: "sf-ai-muted muted" }, phaseLabel));
    }

    const foot = h("div", { class: "sf-ai-foot" },
      h("button", {
        type: "button",
        class: "sf-ai-followup-btn",
        "data-sf-ai-followup": "1",
        onclick: () => (ctx.openAssistantSidebar ? ctx.openAssistantSidebar() : ctx.navigate?.("chat")),
      }, t("simple_feed.search.ai_followup")));

    aiCardHost.appendChild(h("section", {
      class: `sf-ai-card${aiStreaming ? " is-streaming" : ""}${aiError ? " is-error" : ""}`,
      "data-sf-ai-card": "1",
      "aria-live": "polite",
    }, head, body, toolsBar, foot));
  };

  const queueAiRepaint = () => {
    if (aiRepaintTimer) return;
    aiRepaintTimer = setTimeout(() => {
      aiRepaintTimer = 0;
      if (!page.isConnected) return;
      renderAiCard();
    }, 40);
  };

  const triggerAiSearch = async (rawQuery, { force = false } = {}) => {
    const query = String(rawQuery || "").trim();
    if (!aiSearchEnabled || !query || layout === "lines" || !page.isConnected) return;
    if (!canRunAiSearch()) return;
    if (!force && aiStarted && aiSearchQuery === query && (aiStreaming || aiAnswer || aiError)) return;

    cancelAiSearch({ reset: false });
    const gen = ++aiSearchGen;
    const controller = typeof AbortController === "function" ? new AbortController() : null;
    aiSearchAbort = controller;
    const signal = controller?.signal;
    aiSearchQuery = query;
    aiStarted = true;
    aiStreaming = true;
    aiAnswer = "";
    aiPhase = localizeAiSearchPhase("thinking", t);
    aiError = "";
    aiStopped = false;
    aiExpanded = false;
    aiToolsExpanded = false;
    aiStartedAt = Date.now();
    aiElapsedMs = 0;
    aiTools.clear();
    aiElapsedTimer = setInterval(() => {
      if (!page.isConnected || !aiStreaming || gen !== aiSearchGen) { stopAiElapsedTimer(); return; }
      if (aiElapsedEl?.isConnected) aiElapsedEl.textContent = formatAiElapsed(Date.now() - aiStartedAt);
    }, 200);
    renderAiCard();
    if (!aiCardHost.isConnected) renderBody({ keepAnchor: false });

    const prompt = buildAiSearchPrompt(query, getLang());
    const finishStream = (errMsg = "") => {
      stopAiElapsedTimer();
      aiStreaming = false;
      aiPhase = "";
      if (errMsg) aiError = errMsg;
      if (aiRepaintTimer) { clearTimeout(aiRepaintTimer); aiRepaintTimer = 0; }
      renderAiCard();
    };

    try {
      await api.chatStream(
        prompt,
        (ev) => {
          if (!page.isConnected) {
            teardownSearch();
            return;
          }
          if (gen !== aiSearchGen || signal?.aborted) return;
          if (!ev || typeof ev !== "object") return;
          if (ev.type === "content") {
            aiAnswer += String(ev.text || "");
            aiPhase = localizeAiSearchPhase("answering", t);
            queueAiRepaint();
          } else if (ev.type === "status") {
            const ph = localizeAiSearchPhase(ev.text || ev.phase, t);
            if (ph) { aiPhase = ph; queueAiRepaint(); }
          } else if (ev.type === "tool") {
            const id = String(ev.id || ev.name || `tool_${aiTools.size}`);
            aiTools.set(id, { ...(aiTools.get(id) || {}), ...ev });
            if (ev.state === "running" && ev.name) aiPhase = aiToolLabel(ev.name);
            queueAiRepaint();
          } else if (ev.type === "done") {
            if (!aiAnswer.trim() && ev.assistant?.content) aiAnswer = String(ev.assistant.content);
            finishStream();
          } else if (ev.type === "error") {
            finishStream(String(ev.message || t("simple_feed.search.ai_error")));
          }
        },
        { ephemeral: true, mode: "search", query },
        signal ? { signal } : {},
      );
      if (gen !== aiSearchGen || !page.isConnected || signal?.aborted) return;
      if (aiStreaming) finishStream();
    } catch (err) {
      if (err?.name === "AbortError" || gen !== aiSearchGen || !page.isConnected || signal?.aborted) return;
      finishStream(err?.message || t("simple_feed.search.ai_error"));
    } finally {
      if (gen === aiSearchGen) stopAiElapsedTimer();
      if (aiSearchAbort === controller) aiSearchAbort = null;
    }
  };

  const handleSearchChange = ({ immediate = false } = {}) => {
    const trimmed = String(searchQuery || "").trim();
    if (!trimmed) {
      cancelNodeSearch({ clearResults: true });
      cancelAiSearch({ reset: true });
      renderChannels();
      renderBody({ keepAnchor: false });
      return;
    }
    if (trimmed !== remoteSearchQuery) {
      cancelNodeSearch({ clearResults: true });
    }
    if (aiStarted && aiSearchQuery !== trimmed) {
      cancelAiSearch({ reset: true });
    }
    renderChannels();
    renderBody({ keepAnchor: false });

    if (nodeSearchTimer) {
      clearTimeout(nodeSearchTimer);
      nodeSearchTimer = 0;
    }
    if (immediate) {
      if (trimmed !== remoteSearchQuery || (!remoteSearching && !remoteSearchResults.length)) {
        triggerRemoteAllNodesSearch(trimmed);
      }
    } else if (trimmed !== remoteSearchQuery) {
      nodeSearchTimer = setTimeout(() => {
        nodeSearchTimer = 0;
        if (!page.isConnected || String(searchQuery || "").trim() !== trimmed) return;
        triggerRemoteAllNodesSearch(trimmed);
      }, 220);
    }

    if (aiSearchTimer) {
      clearTimeout(aiSearchTimer);
      aiSearchTimer = 0;
    }
    if (aiSearchEnabled && layout !== "lines" && canRunAiSearch()) {
      if (immediate) {
        triggerAiSearch(trimmed);
      } else if (trimmed.length >= 2) {
        aiSearchTimer = setTimeout(() => {
          aiSearchTimer = 0;
          if (!page.isConnected || !aiSearchEnabled || String(searchQuery || "").trim() !== trimmed) return;
          triggerAiSearch(trimmed);
        }, 550);
      }
    }
  };

  // Persistent top search & quick-action bar so live typing never loses focus
  const searchPlaceholder = projectScoped
    ? t("simple_feed.search_placeholder_project")
    : t("simple_feed.search_placeholder");
  const clearSearch = ({ focus = true } = {}) => {
    searchQuery = "";
    searchInput.value = "";
    clearBtn.hidden = true;
    cancelNodeSearch({ clearResults: true });
    cancelAiSearch({ reset: true });
    if (focus) searchInput.focus();
    if (layout === "lines" && renderLinesView) {
      applyLinesSearchFilter();
      return;
    }
    renderChannels();
    renderBody({ keepAnchor: false });
  };
  const searchInput = h("input", {
    class: "sf-search-input",
    type: "search",
    placeholder: searchPlaceholder,
    "aria-label": searchPlaceholder,
    "data-sf-search": "1",
    oninput: (e) => {
      searchQuery = e.target.value;
      clearBtn.hidden = !searchQuery;
      if (layout === "lines" && renderLinesView) {
        applyLinesSearchFilter();
        return;
      }
      handleSearchChange({ immediate: false });
    },
    onkeydown: (e) => {
      if (e.key === "Enter" && !isImeComposing(e)) {
        if (layout === "lines" && renderLinesView) return;
        e.preventDefault();
        handleSearchChange({ immediate: true });
      } else if (e.key === "Escape" && searchQuery) {
        e.preventDefault();
        clearSearch({ focus: true });
      }
    },
  });
  const clearBtn = h("button", {
    class: "sf-search-clear",
    type: "button",
    hidden: true,
    title: t("action.clear"),
    onclick: () => clearSearch({ focus: true }),
  }, icon("x", "xs"));

  const aiToggleBtn = h("button", {
    type: "button",
    class: `sf-ai-toggle${aiSearchEnabled ? " is-active" : ""}`,
    role: "switch",
    "aria-checked": aiSearchEnabled ? "true" : "false",
    "aria-label": t("simple_feed.search.ai_toggle_aria"),
    title: t("simple_feed.search.ai_toggle_hint"),
    "data-sf-ai-toggle": "1",
    onclick: (e) => {
      e.stopPropagation();
      aiSearchEnabled = saveAiSearchEnabled(!aiSearchEnabled);
      aiToggleBtn.classList.toggle("is-active", aiSearchEnabled);
      aiToggleBtn.setAttribute("aria-checked", aiSearchEnabled ? "true" : "false");
      const trimmed = String(searchQuery || "").trim();
      if (!aiSearchEnabled) {
        cancelAiSearch({ reset: true });
        if (layout !== "lines") renderBody({ keepAnchor: false });
      } else if (trimmed && layout !== "lines") {
        triggerAiSearch(trimmed, { force: true });
      }
    },
  },
  icon("sparkles", "xs"),
  h("span", { class: "sf-ai-toggle-lbl" }, t("simple_feed.search.ai_label")),
  h("span", { class: "sf-ai-switch-track", "aria-hidden": "true" },
    h("span", { class: "sf-ai-switch-thumb" })));

  const statusPill = h("span", { class: "sf-status-pill" });
  const layoutToggle = h("div", { class: "sf-layout-toggle", role: "group", "aria-label": t("simple_feed.layout_aria") });

  const searchBox = h("div", { class: "sf-search-box" },
    icon("search", "sm"),
    searchInput,
    clearBtn,
    feedUi.showAiSearch ? aiToggleBtn : null);

  const topBar = h("div", { class: "sf-topbar" },
    searchBox,
    h("div", { class: "sf-top-actions" },
      showAskAssistant ? h("button", {
        class: "primary-btn sm",
        type: "button",
        onclick: () => (ctx.openAssistantSidebar ? ctx.openAssistantSidebar() : ctx.navigate?.("chat")),
      }, icon("sparkles", "sm"), t("ui_mode.simple.ask_assistant")) : null,
      layoutToggle));

  const projectBar = h("div", { class: "sf-projects", "data-sf-projects": "1" });
  const channelBar = h("div", { class: "sf-channels-bar" });
  const channelTabs = h("div", { class: "sf-channels", role: "tablist" });
  const channelTools = h("div", { class: "sf-channel-tools" });
  const syncTabsFade = () => { const max = channelTabs.scrollWidth - channelTabs.clientWidth; channelTabs.classList.toggle("has-fade-left", max > 2 && channelTabs.scrollLeft > 2); channelTabs.classList.toggle("has-fade-right", max > 2 && channelTabs.scrollLeft < max - 2); };
  const tabsFadeRo = typeof ResizeObserver === "function" ? new ResizeObserver(syncTabsFade) : null; tabsFadeRo?.observe(channelTabs); tabsFadeRo?.observe(channelBar);
  channelTabs.addEventListener("wheel", (event) => stripWheel(channelTabs, event), { passive: false });
  channelTabs.addEventListener("scroll", syncTabsFade, { passive: true });
  channelBar.append(channelTabs, channelTools);
  const commentSubBar = h("div", { class: "sf-comment-subbar", role: "tablist", hidden: true, "data-sf-comment-subs": "1" });
  let remoteSync = null;
  const syncPillBtn = h("button", {
    type: "button",
    class: "sf-sync-pill",
    "data-sf-sync-pill": "1",
    onclick: () => remoteSync?.applyPending({ scrollToTop: true }),
  });
  const syncBanner = h("div", { class: "sf-sync-banner", "data-sf-sync-banner": "1", role: "status", hidden: true }, syncPillBtn);

  const stickySentinel = h("div", { class: "sf-sticky-sentinel", "aria-hidden": "true" });
  const stickyHead = h("div", { class: "sf-sticky-head", "data-sf-sticky-head": "1" },
    projectBar, channelBar, commentSubBar, syncBanner);
  const feedHost = h("div", { class: "sf-body", "data-sf-body": "1" });
  const feedRegion = h("div", {
    class: "sf-feed-region",
    "data-sf-feed-region": "1",
    "data-sf-layout": layout,
  }, stickySentinel, stickyHead, feedHost);

  const isStickyLayout = () => layout !== "lines";
  const syncTopBarHost = () => {
    feedRegion.dataset.sfLayout = layout;
    const useSlot = Boolean(topBarSlot) && layout === "lines";
    if (useSlot) {
      if (topBar.parentElement !== topBarSlot) topBarSlot.appendChild(topBar);
      topBarSlot.hidden = false;
      stickyHead.hidden = true;
      stickyHead.classList.remove("is-stuck");
    } else {
      if (topBar.parentElement !== stickyHead) stickyHead.insertBefore(topBar, stickyHead.firstChild);
      stickyHead.hidden = false;
      if (topBarSlot) topBarSlot.hidden = true;
    }
  };

  // ------------------------------------------------------------------ Actions
  const updateCardUnreadDom = (item, unread) => {
    item.unread = Boolean(unread);
    if (feedHost.isConnected && (item.stableKey || item.uid)) {
      const sel = item.stableKey
        ? `[data-sf-key="${CSS.escape(item.stableKey)}"]`
        : `[data-sf-uid="${CSS.escape(item.uid)}"]`;
      const cards = feedHost.querySelectorAll(sel);
      for (const cardEl of cards) {
        cardEl.classList.toggle("is-unread", item.unread);
        const dot = cardEl.querySelector(".sf-unread-dot");
        if (!item.unread) {
          dot?.remove();
        } else if (!dot) {
          const left = cardEl.querySelector(".sf-card-top-left, .sf-card-badges");
          if (left) left.insertBefore(h("i", { class: "sf-unread-dot" }), left.firstChild);
        }
      }
      lastRenderedSig = buildBodySig(lastFilteredItems);
    }
    renderChannels();
  };

  const markCardReadLocal = (item) => {
    if (!item?.unread) return false;
    updateCardUnreadDom(item, false);
    return true;
  };

  const isCommentChannelItem = (item) => Boolean(item) && (
    item.kind === "comment" || commentSubKind(item) === "waiting"
  );

  /** Marks a comment-channel item read immediately (clears unread marker & persists), pruning on next switch/refresh. */
  const markCommentCardRead = (item) => {
    if (!item || !isCommentChannelItem(item)) return;
    const pCtx = targetCtxFor(item);
    readCommentKeys.add(item.stableKey);
    markCardReadLocal(item);
    if (item.kind === "comment" && item.replyKey) {
      apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).then((counts) => {
        if (counts) window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project: item.projectId || currentProjectId, counts } }));
      }).catch(() => {});
      const markReplies = (list) => (Array.isArray(list)
        ? list.map((r) => (r && r.key === item.replyKey ? { ...r, new: false } : r))
        : list);
      if (Array.isArray(S.needsReplies)) S.needsReplies = markReplies(S.needsReplies);
      if (pCtx !== ctx && Array.isArray(pCtx.S?.needsReplies)) pCtx.S.needsReplies = markReplies(pCtx.S.needsReplies);
      ctx.syncNeedsBadge?.();
    } else if (item.targetKind === "session" && item.sessionId) {
      projectRequest(item.projectId || currentProjectId, "/api/agent-sessions/notices", {
        method: "POST",
        body: { seen: [item.sessionId] },
        write: false,
      }).catch(() => {});
    }
    renderStatus();
    renderChannels();
  };

  const seenKeysForFeedItem = (item) => needsKeysForFeedItem(item, { cardKeysFn: cardKeys });

  const toggleFeedItemRead = async (item, markRead) => {
    const keys = seenKeysForFeedItem(item);
    if (!keys.length) return;
    markInteracted();
    const prevUnread = Boolean(item.unread);
    if (isCommentChannelItem(item)) {
      if (markRead) readCommentKeys.add(item.stableKey);
      else readCommentKeys.delete(item.stableKey);
    }
    updateCardUnreadDom(item, !markRead);
    const pCtx = targetCtxFor(item);
    try {
      if (item.projectId === currentProjectId && (item.unitUid || item.targetKind === "review_group") && item.kind !== "comment" && item.kind !== "assigned") {
        await setOpened(ctx, keys, markRead);
      } else {
        const counts = await apiFor(pCtx).markNeedsSeen(markRead ? { items: keys, opened: keys } : { unopened: keys });
        if (counts) {
          window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project: item.projectId || currentProjectId, counts } }));
        }
        if (item.projectId === currentProjectId && item.kind === "assigned" && Array.isArray(S.needsAssigned)) {
          const uids = new Set([item.unitUid, ...keys.map((k) => String(k).replace(/^[ua]:/, ""))].filter(Boolean));
          S.needsAssigned = S.needsAssigned.map((entry) => ({
            ...entry,
            units: (entry.units || []).map((u) => (uids.has(u.uid) ? { ...u, new: !markRead } : u)),
          }));
          ctx.syncNeedsBadge?.();
        }
      }
    } catch (err) {
      if (isCommentChannelItem(item)) {
        if (prevUnread) readCommentKeys.delete(item.stableKey);
        else readCommentKeys.add(item.stableKey);
      }
      updateCardUnreadDom(item, prevUnread);
      toast(err?.message || t("simple_feed.error"), "err");
    }
  };

  /** Marks all unread items in a channel (or comment sub-tab) read in batch and persists per project. */
  const markChannelAllRead = async (channel, commentSub = "all") => {
    const unreadItems = unreadItemsInChannel(allItems, {
      projectIds: selectedProjects,
      channel,
      commentSub,
      branch: selectedBranch,
      assignee: selectedAssignee,
      query: searchQuery,
    });
    const targets = unreadItems.filter((it) => seenKeysForFeedItem(it).length > 0 || (it.targetKind === "session" && it.sessionId));
    if (!targets.length) return;
    markInteracted();

    const perProject = new Map();
    const ensureBucket = (pid) => {
      const key = pid || currentProjectId || "";
      let b = perProject.get(key);
      if (!b) {
        b = { pid: key, pCtx: null, items: new Set(), opened: new Set(), localOpened: new Set(), replyKeys: new Set(), sessions: new Set() };
        perProject.set(key, b);
      }
      return b;
    };

    const prevAllItems = allItems.slice();
    const prevStates = targets.map((it) => ({
      item: it,
      unread: Boolean(it.unread),
      wasReadComment: readCommentKeys.has(it.stableKey),
    }));

    let hasCommentMarked = false;
    for (const it of targets) {
      const b = ensureBucket(it.projectId);
      if (!b.pCtx) b.pCtx = targetCtxFor(it);
      if (isCommentChannelItem(it)) {
        hasCommentMarked = true;
        readCommentKeys.add(it.stableKey);
        markCardReadLocal(it);
        if (it.kind === "comment") {
          const rkeys = it.replyKey ? [it.replyKey] : seenKeysForFeedItem(it);
          for (const k of rkeys) {
            b.items.add(k);
            b.replyKeys.add(k);
          }
        } else if (it.targetKind === "session" && it.sessionId) {
          b.sessions.add(it.sessionId);
        }
      } else {
        updateCardUnreadDom(it, false);
        const keys = seenKeysForFeedItem(it);
        const useLocalOpened = it.projectId === currentProjectId
          && (it.unitUid || it.targetKind === "review_group")
          && it.kind !== "comment" && it.kind !== "assigned";
        for (const k of keys) {
          if (useLocalOpened) b.localOpened.add(k);
          else {
            b.items.add(k);
            if (it.kind !== "assigned") b.opened.add(k);
          }
        }
      }
    }

    if (hasCommentMarked) {
      const allReplyKeys = new Set();
      for (const b of perProject.values()) for (const k of b.replyKeys) allReplyKeys.add(k);
      if (allReplyKeys.size && Array.isArray(S.needsReplies)) {
        S.needsReplies = S.needsReplies.map((r) => (r && allReplyKeys.has(r.key) ? { ...r, new: false } : r));
      }
      pruneReadCommentItems();
    }
    renderStatus();
    renderChannels();
    renderBody();
    ctx.syncNeedsBadge?.();

    const ops = [];
    for (const b of perProject.values()) {
      if (b.localOpened.size) {
        ops.push(setOpened(ctx, [...b.localOpened], true));
      }
      if (b.items.size || b.opened.size) {
        const body = {};
        if (b.items.size) body.items = [...b.items];
        if (b.opened.size) body.opened = [...b.opened];
        ops.push(apiFor(b.pCtx || ctx).markNeedsSeen(body).then((counts) => {
          if (counts) {
            window.dispatchEvent(new CustomEvent(REVIEW_SEEN, { detail: { project: b.pid || currentProjectId, counts } }));
          }
        }));
      }
      if (b.sessions.size) {
        ops.push(projectRequest(b.pid || currentProjectId, "/api/agent-sessions/notices", {
          method: "POST",
          body: { seen: [...b.sessions] },
          write: false,
        }));
      }
    }
    try {
      await Promise.all(ops);
      ctx.syncNeedsBadge?.();
      toast(t("simple_feed.marked_all_read_n", { n: targets.length }), "ok");
    } catch (err) {
      allItems = prevAllItems;
      for (const st of prevStates) {
        if (isCommentChannelItem(st.item)) {
          if (!st.wasReadComment) readCommentKeys.delete(st.item.stableKey);
          st.item.unread = st.unread;
        } else {
          updateCardUnreadDom(st.item, st.unread);
        }
      }
      renderStatus();
      renderChannels();
      renderBody();
      toast(err?.message || t("simple_feed.error"), "err");
    }
  };

  const openChannelContextMenu = (event, channel, commentSub = "all") => {
    event.preventDefault();
    event.stopPropagation();
    const unreadItems = unreadItemsInChannel(allItems, {
      projectIds: selectedProjects,
      channel,
      commentSub,
      branch: selectedBranch,
      assignee: selectedAssignee,
      query: searchQuery,
    });
    const markableCount = unreadItems.filter(
      (it) => seenKeysForFeedItem(it).length > 0 || (it.targetKind === "session" && it.sessionId),
    ).length;
    openContextMenu({
      x: event.clientX,
      y: event.clientY,
      returnFocus: event.currentTarget,
      items: [
        {
          id: "mark-channel-all-read",
          label: markableCount > 0
            ? t("simple_feed.mark_all_read_n", { n: markableCount })
            : t("simple_feed.mark_all_read"),
          icon: "check",
          hint: markableCount > 0 ? "" : t("simple_feed.nothing_unread"),
          disabled: markableCount <= 0,
          onClick: () => markChannelAllRead(channel, commentSub),
        },
      ],
    });
  };

  const aaTracker = createAutoApprovalRecordTracker();
  let aaVersion = 0;
  const refreshAutoApprovalRecords = async () => {
    const pids = new Set([currentProjectId, ...allItems.map((it) => it.projectId)].filter(Boolean));
    if (await aaTracker.refresh([...pids])) {
      aaVersion += 1;
      if (page.isConnected) renderAll({ background: true });
    }
  };
  const renderAutoApprovalFor = (item) => {
    const rec = aaTracker.getForItem(item, currentProjectId);
    return rec ? renderAutoApprovalCardStrip(rec, {
      projectId: item.projectId || currentProjectId || "",
      toast,
      onChanged: () => { refreshAutoApprovalRecords(); loadFeed(true); },
    }) : null;
  };
  document.addEventListener(AUTO_APPROVAL_CHANGED, () => { if (page.isConnected) refreshAutoApprovalRecords(); });

  /** Wires Research-Lines-equivalent right-click / long-press context menu (unit-menu.js) onto any Feed card. */
  const attachFeedCardContextMenu = (card, item) => {
    const refUid = item.unitUid || (item.targetKind === "review_group" ? item.reviewGroupId : "") || "";
    if (refUid) card.dataset.unitRef = refUid;
    if (item.targetKind === "review_group" && item.reviewGroupId) {
      card.dataset.reviewGroup = item.reviewGroupId;
    }
    const projId = item.projectId || currentProjectId || "";
    if (projId) card.dataset.project = projId;
    const keys = seenKeysForFeedItem(item);
    card.menuExtras = () => {
      const extras = [];
      if (keys.length) {
        extras.push(item.unread
          ? { id: "needs-read", label: t("needs.mark_read"), icon: "check", onClick: () => toggleFeedItemRead(item, true) }
          : { id: "needs-unread", label: t("needs.mark_unread"), icon: "eye", onClick: () => toggleFeedItemRead(item, false) });
      }
      const reduceItem = feedUi.showReduceSimilar ? reduceSimilarMenuItem(ctx, item, {
        onPreferenceSaved: () => refreshAutoApprovalRecords(),
        onApproved: async () => {
          const pCtx = targetCtxFor(item);
          if (item.targetKind === "review_group" && item.reviewGroupId) {
            await apiFor(pCtx).decideReviewGroup(item.reviewGroupId, { action: "accept", note: t("auto_approval.modal.approved_with_pref_note") });
          } else if (item.kind === "decision" && item.unitUid) {
            await decideUnit(pCtx, item.unitUid, t("auto_approval.modal.approved_with_pref_note"));
          } else if (item.unitUid) {
            await acceptUnit(pCtx, item.unitUid, { reviewKind: item.reviewKind || "" });
          }
          dropItemLocal(item);
          refreshNeeds(pCtx);
        },
      }) : null;
      if (reduceItem) extras.push(reduceItem);
      return extras;
    };
    return card;
  };

  const dropItemLocal = (item) => {
    allItems = allItems.filter((x) => x.stableKey !== item.stableKey);
    historyPanel.invalidate();
    renderAll();
  };

  const openLightbox = (item, mediaList, index = 0) => {
    if (!mediaList?.length) return;
    const lbItems = mediaList.map((m) => ({
      ...m,
      kind: m.isVideo ? "video" : m.isImage ? "image" : m.isAudio ? "audio" : (m.isPdf ? "pdf" : mediaLightboxKind(m)),
      is_image: Boolean(m.isImage),
      raw_url: m.raw_url || m.url,
      caption: m.caption || item.title || item.uid || "",
    }));
    const srcOf = (m) => authenticatedUrl(m.raw_url || m.url || "", { project: item.projectId || "" }); const pCtx = targetCtxFor(item);
    openMediaLightbox({
      items: lbItems,
      index,
      title: item.title || item.uid || "",
      srcOf,
      onOpen: (m) => { const src = srcOf(m); if (src) window.open(src, "_blank", "noopener"); },
      onEdit: pCtx?.openInEditor ? (m) => pCtx.openInEditor(mediaSource(m, null), { preview: true }) : undefined,
    });
  };

  const markReplyRead = async (item, { silent = false } = {}) => {
    const pCtx = targetCtxFor(item);
    const key = item.replyKey;
    if (item.byAssistant) markCommentCardRead(item); else dropItemLocal(item);
    if (!key || item.byAssistant) return;
    try {
      await apiFor(pCtx).markNeedsSeen({ items: [key] });
      if (!silent) toast(t("needs.replies.read_done"), "ok");
      refreshNeeds(pCtx);
    } catch (err) {
      if (!silent) toast(err?.message || t("simple_feed.error"), "err");
      loadFeed(true);
    }
  };

  const clearAssignedItem = async (item) => {
    const pCtx = targetCtxFor(item);
    const key = item.assignedKey || (item.unitUid ? `a:${item.unitUid}` : "");
    dropItemLocal(item);
    if (!key) return;
    try {
      await apiFor(pCtx).markNeedsSeen({ clear: [key] });
      toast(t("needs.cleared_n", { n: 1 }), "ok");
      refreshNeeds(pCtx);
    } catch (err) {
      toast(err?.message || t("simple_feed.error"), "err");
      loadFeed(true);
    }
  };

  let openingSetup = false;
  const openSetupItem = async (item) => {
    if (!item || openingSetup) return;
    openingSetup = true;
    const pid = item.projectId && item.projectId !== currentProjectId ? item.projectId : "";
    const targetApi = pid ? projectApi(pid) : api;
    try {
      const state = await targetApi.setupState();
      openSetupReview(state, () => {
        if (!pid) localSetupState = null;
        dropItemLocal(item);
        document.dispatchEvent(new CustomEvent(NEEDS_CHANGED, { detail: { project: item.projectId || currentProjectId } }));
        if (externalBoard) ctx.refresh?.();
      }, { projectId: pid });
    } catch (err) {
      toast(err?.message || t("simple_feed.error"), "err");
    } finally {
      openingSetup = false;
    }
  };
  /** Opens the right-side Property Inspector (same logic as NeedsYou), comment, session, or setup confirmation. */
  const openItem = async (item) => {
    if (!item) return;
    markInteracted();
    if (openRoadmapProposalCard(ctx, item, targetCtxFor(item))) return;
    if (item.targetKind === "setup") {
      await openSetupItem(item);
      return;
    }
    const pCtx = targetCtxFor(item);

    if (item.kind === "comment") {
      markCommentCardRead(item);
      if (item.replyKind === "agent_reply") {
        openConversation(item.replyTarget || "mine", {
          unit: item.unitUid || "",
          projectId: item.projectId || currentProjectId,
          label: item.authorLabel || "",
        });
        return;
      }
      if (item.reviewGroupId) {
        try {
          const data = await apiFor(pCtx).reviewGroup(item.reviewGroupId);
          if (data?.review) reviewGroupDialog(pCtx, data.review, true);
        } catch (err) {
          toast(err?.message || t("simple_feed.error"), "err");
        }
        return;
      }
      if (item.unitUid) {
        const sp = findScrollParent(feedHost);
        const savedTop = sp ? sp.scrollTop : 0;
        const pageScroller = document.scrollingElement || document.documentElement;
        const openOpts = {
          revealPane: true,
          ...(item.replyId != null ? { focusCommentId: item.replyId } : { focusSection: "comments" }),
        };
        await pCtx.openUnit?.(item.unitUid, null, openOpts);
        if (sp && sp !== pageScroller && Math.abs(sp.scrollTop - savedTop) > 1) sp.scrollTop = savedTop;
        return;
      }
    }

    if (item.targetKind === "session" && item.sessionId) {
      if (isCommentChannelItem(item)) markCommentCardRead(item);
      if (ctx.openSessionInSidebar?.(item.sessionId, { projectId: item.projectId || currentProjectId, unit: item.unitUid || "" })) return;
      if (item.projectId && item.projectId !== currentProjectId && ctx.switchProject) {
        await ctx.switchProject({ id: item.projectId, name: item.projectName }, { targetHash: "#/execute/sessions", afterOpen: () => ctx.openAgentSession?.(item.sessionId) });
        return;
      }
      if (ctx.openAgentSession) ctx.openAgentSession(item.sessionId);
      else ctx.navigateWorkspace?.("execute", "sessions");
      return;
    }

    if (item.targetKind === "review_group" && item.rawItem) {
      const firstMember = (item.rawItem.members || []).find((m) => m?.uid);
      if (firstMember) {
        await pCtx.openUnit?.(firstMember.uid, null, { revealPane: true });
      } else {
        reviewGroupDialog(pCtx, item.rawItem, true);
      }
      return;
    }

    if (item.unitUid) {
      const sp = findScrollParent(feedHost);
      const savedTop = sp ? sp.scrollTop : 0;
      markCardReadLocal(item);
      renderChannels();
      const openKeys = seenKeysForFeedItem(item);
      if (openKeys.length) {
        if (item.projectId === currentProjectId) {
          markOpened(ctx, openKeys);
        } else {
          apiFor(pCtx).markNeedsSeen({ items: openKeys, opened: openKeys }).catch(() => {});
        }
      }
      const firstHeading = (item.reviewAnchors || []).find(
        (a) => a && a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === item.unitUid),
      );
      if (item.focusCommentId != null) {
        await pCtx.openUnit?.(item.unitUid, null, { revealPane: true, focusCommentId: item.focusCommentId });
      } else if (firstHeading) {
        await revealAnchor(pCtx, firstHeading, item.unitUid);
      } else {
        await pCtx.openUnit?.(item.unitUid, null, { revealPane: true });
      }
      if (sp && Math.abs(sp.scrollTop - savedTop) > 1) sp.scrollTop = savedTop;
      return;
    }

    if (item.projectId && item.projectId !== currentProjectId && ctx.switchProject) {
      await ctx.switchProject({ id: item.projectId, name: item.projectName });
    }
  };

  /** Inline reply box inside a comment/@mention/agent_reply card (mirrors needs-ui.js replyRow). */
  const toggleInlineReply = (cardEl, item) => {
    const existing = cardEl.querySelector(".sf-reply-box");
    if (existing) {
      existing.remove();
      return;
    }
    const pCtx = targetCtxFor(item);
    const who = item.authorLabel || t("comments.author.user");
    const area = h("textarea", {
      class: "textarea comments-input comment-reply-input",
      rows: "2",
      placeholder: t("comments.reply_placeholder", { name: who }),
      "aria-label": t("comments.reply_to", { name: who }),
    });
    keepDraft(area, `sf:reply:${item.unitUid || ""}:${item.replyId ?? item.replyKey ?? ""}`, item.projectId || currentProjectId);
    attachImagePaste(area, { unit: item.unitUid || "", project: item.projectId || currentProjectId });
    const sendBtn = h("button", { class: "btn sm primary", type: "button" }, icon("send", "sm"), t("comments.reply_send"));
    const closeBox = () => box.remove();
    const submit = async () => {
      const trimmed = area.value.trim();
      const replyObj = { ...(item.rawItem || {}), id: item.replyId, kind: item.replyKind, uid: item.unitUid };
      const payload = item.replyKind === "owner_notice" && (item.noticeNoComment || item.replyId == null)
        ? (trimmed ? { body: trimmed, kind: "comment" } : null)
        : replyPayload(replyObj, area.value);
      if (!payload) { area.focus(); return; }
      sendBtn.disabled = true;
      try {
        if (item.targetKind === "session" && item.sessionId) {
          await projectRequest(item.projectId || currentProjectId,
            `/api/agent-sessions/${encodeURIComponent(item.sessionId)}/continue`,
            { method: "POST", body: { text: payload.body } });
        } else if (item.replyKind === "agent_reply") {
          await apiFor(pCtx).sendAgentMessage({
            body: payload.body,
            target: item.replyTarget || "mine",
            ...(item.unitUid ? { unit: item.unitUid } : {}),
          });
          if (item.replyKey) await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
        } else if (item.reviewGroupId) {
          await apiFor(pCtx).reviewGroupComment(item.reviewGroupId, { body: payload.body });
          if (item.replyKey) await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
        } else if (item.unitUid) {
          await apiFor(pCtx).addComment(item.unitUid, payload);
          if (item.replyKind === "owner_notice" && item.replyKey) {
            await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
          }
        }
        dropDraft(area);
        toast(t("needs.replies.sent"), "ok");
        closeBox();
        dropItemLocal(item);
        refreshNeeds(pCtx);
      } catch (err) {
        toast(err?.message || t("simple_feed.error"), "err");
        sendBtn.disabled = false;
      }
    };
    sendBtn.addEventListener("click", (e) => { e.stopPropagation(); submit(); });
    area.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey) && !isImeComposing(e)) { e.preventDefault(); e.stopPropagation(); submit(); }
      if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeBox(); }
    });
    const box = h("div", { class: "comment-reply-box sf-reply-box", onclick: (e) => e.stopPropagation() },
      area,
      h("div", { class: "comment-reply-actions" },
        h("span", { class: "muted comments-hint" }, t("comments.reply_hint")),
        h("button", { class: "btn sm ghost", type: "button", onclick: (e) => { e.stopPropagation(); closeBox(); } }, t("action.cancel")),
        sendBtn));
    cardEl.appendChild(box);
    area.focus();
  };

  const syncCardTags = (item, nextTags) => {
    if (!item) return;
    const clean = Array.isArray(nextTags) ? nextTags.filter((x) => typeof x === "string") : [];
    item.tags = clean;
    const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    const cached = unitDetailCache.get(cachedKey);
    if (cached) cached.tags = clean;
    if (feedHost.isConnected && item.unitUid) {
      const sel = `[data-sf-action="toggle-marker"][data-marker-uid="${CSS.escape(item.unitUid)}"]`;
      const scoped = matchingCardsFor(item).flatMap((el) => [...el.querySelectorAll(sel)]);
      for (const b of (scoped.length ? scoped : feedHost.querySelectorAll(sel))) b.syncTags?.(clean);
    }
  };

  const matchingCardsFor = (item) => {
    if (!feedHost.isConnected || !item?.uid) return [];
    const cards = [...feedHost.querySelectorAll(`[data-sf-uid="${CSS.escape(item.uid)}"]`)];
    if (!item.projectId) return cards;
    const prefix = `${item.projectId}\n`;
    const scoped = cards.filter((el) => !el.dataset.sfKey || el.dataset.sfKey.startsWith(prefix));
    return scoped.length ? scoped : cards;
  };

  const updateCardAttachButton = (item, cnt) => {
    const cards = matchingCardsFor(item);
    if (!cards.length) return;
    const nextTitle = cnt > 0 ? t("simple_feed.attachments_n", { n: cnt }) : t("simple_feed.modal.tab_attachments");
    for (const cardEl of cards) {
      const btn = cardEl.querySelector('[data-sf-action="open-attachments"]');
      if (!btn) continue;
      if (btn.classList.contains("sf-meta-link-btn")) {
        const lbl = btn.querySelector(".sf-meta-link-lbl");
        if (lbl) lbl.textContent = nextTitle;
        btn.title = nextTitle;
        btn.setAttribute("aria-label", nextTitle);
        continue;
      }
      btn.classList.toggle("is-empty", cnt <= 0);
      btn.title = nextTitle;
      btn.setAttribute("aria-label", nextTitle);
      let cntEl = btn.querySelector(".sf-util-cnt");
      if (cnt > 0) {
        if (!cntEl) {
          cntEl = h("span", { class: "sf-util-cnt" });
          btn.appendChild(cntEl);
        }
        cntEl.textContent = String(cnt);
      } else {
        cntEl?.remove();
      }
    }
  };

  /** Builds APK-style right-side utility icons: star marker, comment bubble, attachment clip. */
  const buildCardUtils = (item, { compact = false, onOpenModal = null } = {}) => {
    const starTarget = resolveCardStarTarget(item);
    const hasCommentTarget = Boolean(item?.unitUid || item?.reviewGroupId);
    if (!starTarget && !hasCommentTarget) return [];
    const pCtx = targetCtxFor(item);
    const icoSize = compact ? "xs" : "sm";
    const commentCnt = Number(item.commentCount) || 0;
    const commentTitle = commentCnt > 0 ? t("simple_feed.comments_n", { n: commentCnt }) : t("simple_feed.modal.tab_comments");
    const mediaCnt = itemMediaCount(item);
    const attachTitle = mediaCnt > 0 ? t("simple_feed.attachments_n", { n: mediaCnt }) : t("simple_feed.modal.tab_attachments");
    const commentBtn = (hasCommentTarget && (commentCnt > 0 || !feedUi.hideEmptyComments)) ? h("button", {
      type: "button",
      class: `sf-util-btn${compact ? " is-compact" : ""}${commentCnt > 0 ? "" : " is-empty"}`,
      dataset: { sfAction: "open-comments" },
      title: commentTitle,
      "aria-label": commentTitle,
      onclick: (e) => {
        e.stopPropagation();
        if (isCommentChannelItem(item)) markCommentCardRead(item);
        if (onOpenModal) onOpenModal("comments");
        else if (item.unitUid) commentUnit(pCtx, rawUnitFor(item));
        else if (item.rawItem) reviewGroupComment(pCtx, item.rawItem);
      },
    }, icon("message", icoSize), commentCnt > 0 ? h("span", { class: "sf-util-cnt" }, String(commentCnt)) : null) : null;

    const starBtn = starTarget ? createMarkerStarButton({
      ctx: pCtx, unitUid: starTarget.uid, initialTags: starTarget.initialTags,
      resolveTags: starTarget.isPrimary ? async () => (await fetchFullUnit(item))?.tags || null : null,
      onTagsUpdated: starTarget.isPrimary ? (nextTags) => syncCardTags(item, nextTags) : null,
      className: `sf-util-btn sf-star-btn${compact ? " is-compact" : ""}`, iconSize: icoSize,
    }) : null;

    const attachBtn = (item.unitUid && onOpenModal && (mediaCnt > 0 || !feedUi.hideEmptyAttachments)) ? h("button", {
      type: "button",
      class: `sf-util-btn${compact ? " is-compact" : ""}${mediaCnt > 0 ? "" : " is-empty"}`,
      dataset: { sfAction: "open-attachments" },
      title: attachTitle,
      "aria-label": attachTitle,
      onclick: (e) => { e.stopPropagation(); onOpenModal("attachments"); },
    }, icon("paperclip", icoSize), mediaCnt > 0 ? h("span", { class: "sf-util-cnt" }, String(mediaCnt)) : null) : null;

    return [starBtn, commentBtn, attachBtn].filter(Boolean);
  };
  /** Builds the full NeedsYou-equivalent action buttons for any FeedItem (Research Lines semantics). */
  const buildCardActions = (item, cardEl, { compact = false, onOpenModal = null, composer = null } = {}) => {
    const pCtx = targetCtxFor(item);
    const aaRec = aaTracker.getForItem(item, currentProjectId);
    const stop = (fn) => (e) => { e.stopPropagation(); fn(e); };
    const sizeCls = compact ? "xs" : "sm";
    const mkBtn = (label, fn, { primary = false, active = false, iconName = "", action = "", title = "", hideLabelOnCompact = false } = {}) => {
      const btn = h("button", {
        class: `${primary ? "primary-btn" : "ghost-btn"} ${sizeCls} sf-act-btn${active ? " is-active" : ""}${hideLabelOnCompact ? " is-icon-compact" : ""}`.trim(),
        type: "button",
        title: title || label,
        "aria-label": title || label,
        dataset: action ? { sfAction: action } : {},
        onclick: stop(fn),
      }, iconName ? icon(iconName, compact ? "xs" : "sm") : null, h("span", { class: "sf-btn-lbl" }, label));
      if (aaRec && (action === "accept" || action === "decide")) {
        decorateAutoApprovalActionButton(btn, action, aaRec);
      }
      return btn;
    };

    const onMutated = () => {
      dropItemLocal(item);
      setTimeout(() => loadFeed(true), 250);
    };

    if (isRoadmapProposalItem(item)) return roadmapProposalCardActions({ mkBtn, open: () => openItem(item) });
    if (item.targetKind === "setup") {
      return [
        mkBtn(t("start.review"), () => openSetupItem(item), { primary: true, iconName: "shield", action: "setup-review" }),
      ];
    }

    if (item.targetKind === "review_group" && item.rawItem) {
      const cnt = Number(item.commentCount) || 0;
      const commentLbl = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("needs.comment");
      return [
        mkBtn(t(reviewAcceptLabelKey(item.rawItem)), () => reviewGroupDialog(pCtx, item.rawItem, true), { primary: true, iconName: "check", action: "accept" }),
        mkBtn(t("needs.send_back"), () => reviewGroupDialog(pCtx, item.rawItem, false), { iconName: "arrowLeft", action: "send-back" }),
        compact ? null : mkBtn(commentLbl, () => (onOpenModal ? onOpenModal("comments") : reviewGroupComment(pCtx, item.rawItem)), { iconName: "message", action: "comment" }),
      ].filter(Boolean);
    }

    if (item.kind === "comment") {
      return [
        mkBtn(t("needs.replies.reply"), () => {
          if (composer) {
            if (composer.getText()) composer.submitReply();
            else composer.focus();
          } else {
            toggleInlineReply(cardEl, item);
          }
        }, { primary: true, iconName: "message", action: "reply" }),
        item.replyKey && feedUi.showMarkReadBtn ? mkBtn(t("needs.replies.mark_read"), () => markReplyRead(item), { iconName: "check", action: "mark-read" }) : null,
        !compact && item.replyKind === "agent_reply" ? mkBtn(t("conv.open"), () => openItem(item), { action: "open" }) : null,
      ].filter(Boolean);
    }

    if (item.kind === "decision" && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(
          t("needs.decide"),
          () => (composer
            ? composer.submitAction({
              commentKind: "decided",
              status: "done",
              toastKey: "needs.decided",
              required: true,
              requiredToastKey: "hc.decide_required",
              triggerAction: "decide",
              onDone: onMutated,
            })
            : decideUnit(pCtx, raw)),
          { primary: true, iconName: "check", action: "decide" },
        ),
        mkBtn(
          t("needs.abandon"),
          () => (composer
            ? composer.submitAction({ commentKind: "sent_back", status: "abandoned", toastKey: "needs.abandoned", required: false, triggerAction: "abandon", onDone: onMutated })
            : abandonDecisionUnit(pCtx, raw)),
          { iconName: "x", action: "abandon", hideLabelOnCompact: true },
        ),
        composer
          ? mkBtn(t("needs.comment"), () => composer.submitAction({ commentKind: "comment", status: null, toastKey: "needs.commented", required: true, triggerAction: "comment" }), { iconName: "pen", action: "comment", hideLabelOnCompact: true })
          : null,
      ].filter(Boolean);
    }

    if ((item.kind === "approval" || item.kind === "acceptance" || item.kind === "delivery") && item.unitUid) {
      const raw = rawUnitFor(item);
      return [
        mkBtn(
          t(reviewAcceptLabelKey(raw)),
          () => (composer
            ? composer.submitAction({
              commentKind: "accepted",
              status: reviewAcceptStatus(raw),
              toastKey: reviewAcceptedToastKey(raw),
              required: false,
              triggerAction: "accept",
              onDone: onMutated,
            })
            : acceptUnit(pCtx, raw, { onDone: onMutated })),
          { primary: true, iconName: "check", action: "accept" },
        ),
        mkBtn(
          t("needs.send_back"),
          () => (composer
            ? composer.submitAction({
              commentKind: "sent_back",
              status: reviewSendBackStatus(raw),
              toastKey: "needs.sent_back",
              required: true,
              requiredToastKey: "needs.reason_required",
              triggerAction: "send-back",
              onDone: onMutated,
            })
            : sendBackUnit(pCtx, raw, { onDone: onMutated })),
          { iconName: "arrowLeft", action: "send-back" },
        ),
        composer
          ? mkBtn(t("needs.comment"), () => composer.submitAction({
            commentKind: "comment",
            status: null,
            toastKey: "needs.commented",
            required: true,
            triggerAction: "comment",
          }), { iconName: "pen", action: "comment", hideLabelOnCompact: true })
          : null,
      ].filter(Boolean);
    }

    if (item.kind === "assigned" && item.unitUid) {
      return [
        composer
          ? mkBtn(t("needs.comment"), () => composer.submitAction({
            commentKind: "comment",
            status: null,
            toastKey: "needs.commented",
            required: true,
          }), { iconName: "pen", action: "comment", hideLabelOnCompact: true })
          : null,
        mkBtn(t("needs.assigned.clear"), () => clearAssignedItem(item), { primary: true, iconName: "check", action: "clear-assigned" }),
      ].filter(Boolean);
    }

    if (item.targetKind === "session" && item.sessionId) {
      if (commentSubKind(item) === "waiting") {
        return [
          mkBtn(t("needs.replies.reply"), () => toggleInlineReply(cardEl, item), { primary: true, iconName: "message", action: "reply" }),
          !compact ? mkBtn(t("conv.open"), () => openItem(item), { iconName: "external", action: "open-session" }) : null,
        ].filter(Boolean);
      }
      return [mkBtn(t("conv.open"), () => openItem(item), { primary: true, iconName: "external", action: "open-session" })];
    }

    if (item.kind === "node" && item.unitUid) {
      return [
        composer
          ? mkBtn(t("needs.comment"), () => composer.submitAction({
            commentKind: "comment",
            status: null,
            toastKey: "needs.commented",
            required: true,
            triggerAction: "comment",
          }), { iconName: "pen", action: "comment", hideLabelOnCompact: true })
          : null,
      ].filter(Boolean);
    }

    return [];
  };

  // ------------------------------------------------------------------ Render
  const renderStatus = () => {
    // Status pill removed from search topbar per T-0370.
  };

  const renderProjects = () => {
    clear(projectBar);
    if (externalBoard || layout === "lines" || projectScoped || projectOptions.length <= 1) {
      projectBar.hidden = true;
      return;
    }
    projectBar.hidden = false;
    const allChip = h("button", {
      type: "button",
      class: `sf-proj-chip ${selectedProjects.size === 0 ? "is-active" : ""}`.trim(),
      onclick: () => {
        pruneReadCommentItems();
        selectedProjects.clear();
        renderProjects();
        renderChannels();
        renderBody({ keepAnchor: false });
      },
    }, t("simple_feed.all_projects"), h("span", { class: "sf-proj-cnt" }, String(allItems.length)));
    projectBar.appendChild(allChip);

    for (const p of projectOptions) {
      const active = selectedProjects.has(p.id);
      projectBar.appendChild(h("button", {
        type: "button",
        class: `sf-proj-chip ${active ? "is-active" : ""}`.trim(),
        "data-sf-proj": p.id,
        onclick: () => {
          pruneReadCommentItems();
          if (selectedProjects.has(p.id)) selectedProjects.delete(p.id);
          else selectedProjects.add(p.id);
          renderProjects();
          renderChannels();
          renderBody({ keepAnchor: false });
        },
      },
      p.runningAgents > 0 ? h("i", { class: "sf-dot-live", title: t("simple_feed.running_n", { n: p.runningAgents }) }) : null,
      h("span", null, `#${p.name}`),
      p.itemCount > 0 ? h("span", { class: "sf-proj-cnt" }, String(p.itemCount)) : null));
    }
  };

  const branchPathExists = (roots, target) => {
    for (const n of roots || []) {
      if (n.path === target) return true;
      if (branchPathExists(n.children, target)) return true;
    }
    return false;
  };

  const renderFilterDropdown = ({
    id,
    activeLabel,
    isActive,
    ariaLabel,
    popClass = "",
    renderPop,
  }) => {
    const isOpen = openToolPop === id;
    const wrap = h("div", { class: `sf-filter-dd${isOpen ? " is-open" : ""}`, dataset: { sfFilterDd: id } });
    const trigger = h("button", {
      type: "button",
      class: `sf-filter-trigger${isActive ? " is-active" : ""}`,
      "aria-haspopup": "listbox",
      "aria-expanded": isOpen ? "true" : "false",
      "aria-label": ariaLabel,
      title: activeLabel,
      onclick: (e) => {
        e.stopPropagation();
        openToolPop = openToolPop === id ? "" : id;
        renderChannels();
      },
    },
    h("span", { class: "sf-filter-trigger-text" }, activeLabel),
    icon("chevron", "xs"));
    wrap.appendChild(trigger);

    if (isOpen) {
      const pop = h("div", {
        class: `sf-filter-pop ${popClass}`.trim(),
        role: "listbox",
        "aria-label": ariaLabel,
        onclick: (e) => e.stopPropagation(),
      });
      renderPop(pop);
      wrap.appendChild(pop);
      queueMicrotask(() => {
        if (!pop.isConnected) return;
        const rect = pop.getBoundingClientRect();
        if (rect.right > document.documentElement.clientWidth - 8) {
          pop.classList.add("align-end");
        } else if (rect.left < 8) {
          pop.classList.remove("align-end");
        }
      });
    }
    return wrap;
  };

  const applyBranchFilter = (val) => {
    selectedBranch = val;
    persistSimpleFilters();
    openToolPop = "";
    renderChannels();
    renderBody({ keepAnchor: false });
  };

  const renderBranchTreeFilter = (tree) => {
    const selectedLabel = !selectedBranch
      ? `${t("needs.filter.branch")} · ${t("filters.all")}`
      : (selectedBranch === NO_BRANCH_VALUE
        ? `${t("needs.filter.branch")} · ${t("needs.branch.none")}`
        : `${t("needs.filter.branch")} · ${selectedBranch}`);

    const selectBranch = applyBranchFilter;

    return renderFilterDropdown({
      id: "branch",
      activeLabel: selectedLabel,
      isActive: Boolean(selectedBranch),
      ariaLabel: t("needs.filter.branch"),
      popClass: "sf-branch-tree-pop",
      renderPop: (pop) => {
        pop.appendChild(h("button", {
          type: "button",
          role: "option",
          class: `sf-filter-opt${!selectedBranch ? " is-selected" : ""}`,
          "aria-selected": !selectedBranch ? "true" : "false",
          onclick: () => selectBranch(""),
        },
        h("span", { class: "sf-filter-opt-label" }, t("filters.all")),
        h("span", { class: "sf-filter-opt-cnt" }, String(tree.totalCount))));

        const appendNodes = (nodes) => {
          for (const node of nodes) {
            const hasKids = node.children.length > 0;
            const folded = foldedBranches.has(node.path);
            const selected = selectedBranch === node.path;
            const row = h("div", {
              class: `sf-tree-opt-row${selected ? " is-selected" : ""}`,
              style: { "--depth": String(node.depth) },
              dataset: { branchPath: node.path, depth: String(node.depth) },
            });
            if (hasKids) {
              row.appendChild(h("button", {
                type: "button",
                class: `sf-tree-fold${folded ? " is-folded" : ""}`,
                "aria-label": folded ? t("topic.unfold_all") : t("review_req.collapse"),
                "aria-expanded": folded ? "false" : "true",
                onclick: (e) => {
                  e.stopPropagation();
                  const prevPopTop = pop.scrollTop;
                  if (foldedBranches.has(node.path)) foldedBranches.delete(node.path);
                  else foldedBranches.add(node.path);
                  renderChannels();
                  const nextPop = channelTools.querySelector(".sf-branch-tree-pop, .sf-filter-pop");
                  if (nextPop) nextPop.scrollTop = prevPopTop;
                },
              }, icon("chevron", "xs")));
            } else {
              row.appendChild(h("span", { class: "sf-tree-fold-spacer", "aria-hidden": "true" }));
            }
            row.appendChild(h("button", {
              type: "button",
              role: "option",
              class: "sf-tree-opt-btn",
              "aria-selected": selected ? "true" : "false",
              title: node.path,
              onclick: () => selectBranch(node.path),
            },
            h("span", { class: "sf-filter-opt-label" }, node.label),
            h("span", { class: "sf-filter-opt-cnt" }, String(node.count))));
            pop.appendChild(row);
            if (hasKids && !folded) appendNodes(node.children);
          }
        };

        if (tree.roots.length) {
          pop.appendChild(h("div", { class: "sf-filter-sep", "aria-hidden": "true" }));
          appendNodes(tree.roots);
        }

        if (tree.unassignedCount > 0) {
          pop.appendChild(h("div", { class: "sf-filter-sep", "aria-hidden": "true" }));
          pop.appendChild(h("button", {
            type: "button",
            role: "option",
            class: `sf-filter-opt${selectedBranch === NO_BRANCH_VALUE ? " is-selected" : ""}`,
            "aria-selected": selectedBranch === NO_BRANCH_VALUE ? "true" : "false",
            title: t("needs.branch.none_hint"),
            onclick: () => selectBranch(NO_BRANCH_VALUE),
          },
          h("span", { class: "sf-filter-opt-label muted" }, t("needs.branch.none")),
          h("span", { class: "sf-filter-opt-cnt" }, String(tree.unassignedCount))));
        }
      },
    });
  };

  const renderAssigneeFilter = (assigneeInfo) => {
    const selectedLabel = !selectedAssignee
      ? `${t("needs.filter.assignee")} · ${t("filters.all")}`
      : (selectedAssignee === NO_ASSIGNEE_VALUE
        ? `${t("needs.filter.assignee")} · ${t("assignee.none")}`
        : `${t("needs.filter.assignee")} · ${displayName(selectedAssignee)}`);

    const selectAssignee = (val) => {
      selectedAssignee = val;
      persistSimpleFilters();
      openToolPop = "";
      renderChannels();
      renderBody({ keepAnchor: false });
    };

    return renderFilterDropdown({
      id: "assignee",
      activeLabel: selectedLabel,
      isActive: Boolean(selectedAssignee),
      ariaLabel: t("needs.filter.assignee"),
      popClass: "sf-assignee-pop",
      renderPop: (pop) => {
        pop.appendChild(h("button", {
          type: "button",
          role: "option",
          class: `sf-filter-opt${!selectedAssignee ? " is-selected" : ""}`,
          "aria-selected": !selectedAssignee ? "true" : "false",
          onclick: () => selectAssignee(""),
        },
        h("span", { class: "sf-filter-opt-label" }, t("filters.all")),
        h("span", { class: "sf-filter-opt-cnt" }, String(assigneeInfo.totalCount))));

        if (assigneeInfo.assignees.length) {
          pop.appendChild(h("div", { class: "sf-filter-sep", "aria-hidden": "true" }));
          for (const a of assigneeInfo.assignees) {
            const selected = selectedAssignee.toLowerCase() === a.name.toLowerCase();
            pop.appendChild(h("button", {
              type: "button",
              role: "option",
              class: `sf-filter-opt${selected ? " is-selected" : ""}`,
              "aria-selected": selected ? "true" : "false",
              onclick: () => selectAssignee(a.name),
            },
            userAvatar(a.name, { size: "xs", cls: "sf-filter-avatar", title: false }),
            h("span", { class: "sf-filter-opt-label" }, displayName(a.name)),
            h("span", { class: "sf-filter-opt-cnt" }, String(a.count))));
          }
        }

        if (assigneeInfo.unassignedCount > 0) {
          pop.appendChild(h("div", { class: "sf-filter-sep", "aria-hidden": "true" }));
          pop.appendChild(h("button", {
            type: "button",
            role: "option",
            class: `sf-filter-opt${selectedAssignee === NO_ASSIGNEE_VALUE ? " is-selected" : ""}`,
            "aria-selected": selectedAssignee === NO_ASSIGNEE_VALUE ? "true" : "false",
            onclick: () => selectAssignee(NO_ASSIGNEE_VALUE),
          },
          h("span", { class: "sf-filter-opt-label muted" }, t("assignee.none")),
          h("span", { class: "sf-filter-opt-cnt" }, String(assigneeInfo.unassignedCount))));
        }
      },
    });
  };

  const utilPanelOpts = { ctx, projectScoped, getCurrentProjectId: () => currentProjectId, getProjectOptions: () => projectOptions, getSelectedProjects: () => selectedProjects, targetCtxFor, onOpenUnit: (u) => openItem(u) };
  const bookmarksPanel = createBookmarksPanelController(utilPanelOpts);
  const historyPanel = createHistoryPanelController({
    ...utilPanelOpts,
    getAutoApprovalRecord: (entry) => aaTracker.getForItem(entry, currentProjectId),
    onToast: toast,
    onAutoApprovalChanged: () => { refreshAutoApprovalRecords(); loadFeed(true); },
  });

  const renderChannels = (badgeItems = null) => {
    const inLines = layout === "lines" && Boolean(renderLinesView);
    channelBar.hidden = inLines;
    const prevTabsScroll = channelTabs.scrollLeft;
    clear(channelTabs);
    clear(channelTools);
    clear(commentSubBar);
    commentSubBar.hidden = inLines || selectedChannel !== "comment";
    stickyHead.classList.toggle("has-subbar", !commentSubBar.hidden);
    if (!inLines) {
      const itemsForCounts = Array.isArray(badgeItems) ? badgeItems : (remoteSync?.getPendingItems() || allItems);
      const branchTree = extractBranchTree(itemsForCounts, { projectIds: selectedProjects, assignee: selectedAssignee });
      const assigneeInfo = extractAssigneeOptions(itemsForCounts, { projectIds: selectedProjects, branch: selectedBranch });

      const filterArgs = { projectIds: selectedProjects, branch: selectedBranch, assignee: selectedAssignee, query: searchQuery };
      const counts = channelCounts(itemsForCounts, filterArgs);
      const unreadCounts = channelUnreadCounts(itemsForCounts, filterArgs);
      for (const ch of SIMPLE_FEED_CHANNELS) {
        if (ch === "comment") {
          channelTabs.appendChild(h("span", { class: "sf-ch-sep", "aria-hidden": "true" }));
        }
        const active = selectedChannel === ch;
        const n = counts[ch] || 0;
        const unread = unreadCounts[ch] || 0;
        const showCount = n > 0;
        channelTabs.appendChild(h("button", {
          type: "button",
          role: "tab",
          class: `sf-ch-btn ${active ? "is-active" : ""}${ch === "comment" ? " is-comment-tab" : ""}`.trim(),
          "aria-selected": active ? "true" : "false",
          "data-sf-channel": ch,
          oncontextmenu: (e) => openChannelContextMenu(e, ch, "all"),
          onclick: () => {
            if (selectedChannel === ch) return;
            markInteracted();
            pruneReadCommentItems();
            remoteSync?.absorbPending();
            selectedChannel = ch;
            renderStatus();
            renderChannels();
            renderBody({ keepAnchor: false });
          },
        },
        channelLabel(ch),
        showCount ? h("span", {
          class: `sf-ch-cnt ${unread > 0 ? "is-unread" : "is-seen"}`,
          dataset: { unseen: String(unread) },
          title: unread > 0 ? t("needs.unseen_hint", { n: unread }) : t("needs.all_seen_hint"),
        }, String(n)) : null));
      }
      channelTabs.append(...renderUtilityChannelTabs({
        selectedChannel,
        onSelect: (ch) => {
          if (selectedChannel === ch) return;
          markInteracted(); pruneReadCommentItems(); selectedChannel = ch; openToolPop = "";
          renderStatus(); renderChannels(); renderBody({ keepAnchor: false });
        },
      }));
      channelTabs.scrollLeft = prevTabsScroll;
      if (selectedChannel === "comment") {
        const subCounts = commentSubCounts(allItems, filterArgs);
        const subUnread = commentSubUnreadCounts(allItems, filterArgs);
        for (const sub of COMMENT_SUB_CHANNELS) {
          const active = selectedCommentSub === sub;
          const cnt = subCounts[sub] || 0;
          const unread = subUnread[sub] || 0;
          commentSubBar.appendChild(h("button", {
            type: "button",
            role: "tab",
            class: `sf-sub-btn ${active ? "is-active" : ""}`.trim(),
            "aria-selected": active ? "true" : "false",
            "data-sf-comment-sub": sub,
            oncontextmenu: (e) => openChannelContextMenu(e, "comment", sub),
            onclick: () => {
              if (selectedCommentSub === sub) return;
              markInteracted();
              pruneReadCommentItems();
              selectedCommentSub = sub;
              renderStatus();
              renderChannels();
              renderBody({ keepAnchor: false });
            },
          },
          t(`simple_feed.comment_sub.${sub}`),
          cnt > 0 ? h("span", {
            class: `sf-sub-cnt ${unread > 0 ? "is-unread" : "is-seen"}`,
            dataset: { unseen: String(unread) },
            title: unread > 0 ? t("needs.unseen_hint", { n: unread }) : t("needs.all_seen_hint"),
          }, String(cnt)) : null));
        }
      }
      const inUtilityTab = selectedChannel === "bookmarks" || selectedChannel === "history";
      if (!inUtilityTab) {
        if (branchTree.roots.length || selectedBranch) channelTools.appendChild(renderBranchTreeFilter(branchTree));
        if (assigneeInfo.assignees.length || selectedAssignee) channelTools.appendChild(renderAssigneeFilter(assigneeInfo));
        if (selectedBranch || selectedAssignee) {
          channelTools.appendChild(h("button", {
            type: "button", class: "link sf-filter-clear",
            onclick: () => { selectedBranch = ""; selectedAssignee = ""; persistSimpleFilters(); openToolPop = ""; renderChannels(); renderBody({ keepAnchor: false }); },
          }, t("filters.clear")));
        }
      }
      requestAnimationFrame(syncTabsFade);
    }

    clear(layoutToggle);
    const availableLayouts = allowLinesLayout ? SIMPLE_FEED_LAYOUTS : ["reading", "waterfall"];
    const layoutIcon = { reading: "list", waterfall: "overview", lines: "layers" };
    for (const mode of availableLayouts) {
      const active = layout === mode;
      layoutToggle.appendChild(h("button", {
        type: "button",
        class: `sf-layout-btn ${active ? "is-active" : ""}`.trim(),
        "aria-pressed": active ? "true" : "false",
        "data-sf-layout": mode,
        onclick: () => {
          if (layout === mode) return;
          pruneReadCommentItems();
          layout = saveSimpleFeedLayout(mode, undefined, layoutOpts);
          if (layout !== "lines") mountedLinesEl = null;
          syncTopBarHost();
          onLayoutChange?.(layout);
          renderStatus();
          renderProjects();
          renderChannels();
          renderBody({ keepAnchor: false });
          syncStickyObserver(); syncTabsFade();
          const trimmed = String(searchQuery || "").trim();
          if (layout === "lines") {
            cancelNodeSearch({ clearResults: false });
            cancelAiSearch({ reset: false });
          } else if (trimmed) {
            if (remoteSearchQuery !== trimmed) triggerRemoteAllNodesSearch(trimmed);
            if (aiSearchEnabled && (!aiStarted || aiSearchQuery !== trimmed)) triggerAiSearch(trimmed);
          }
        },
      }, icon(layoutIcon[mode] || "list", "xs"), t(`simple_feed.layout.${mode}`)));
    }
  };

  /** Clickable media/file thumbnail opening the full Media Lightbox across all attachments. */
  const renderMediaThumb = (item, mediaList, mediaRef, index, extraCount = 0, cls = "sf-thumb") => {
    const authOpts = item.projectId ? { project: item.projectId } : {};
    const rawSrc = authenticatedUrl(mediaRef.raw_url || mediaRef.url || "", authOpts);
    const thumbWidth = cls === "sf-hot-thumb" ? 160 : (cls === "sf-strip-item" ? 320 : 480);
    const thumbSrc = authenticatedUrl(mediaThumbUrl(mediaRef, { width: thumbWidth }), authOpts);
    const posterSrc = authenticatedUrl(mediaRef.poster_url || "", authOpts);
    const isFile = !mediaRef.isVideo && !mediaRef.isImage;
    let inner;
    if (mediaRef.isVideo) {
      const visual = posterSrc
        ? h("img", { src: posterSrc, alt: mediaRef.caption || "", loading: "lazy", decoding: "async", fetchpriority: "low" })
        : h("video", { src: `${rawSrc}#t=0.1`, muted: true, preload: "metadata", playsInline: true });
      inner = h("div", { class: "sf-thumb-video" },
        visual,
        h("span", { class: "sf-video-badge" }, icon("play", "xs"), t("simple_feed.video_tag")));
      if (rawSrc) attachVideoPreview(inner, { src: rawSrc, poster: posterSrc });
    } else if (isFile) {
      inner = createFilePreviewTile(mediaRef);
    } else {
      // Load bounded HiDPI thumbnail (/thumb?w=...) for cards so feed scrolling never
      // saturates HTTP/2 with multi-MB /raw PNGs; fall back to rawSrc on 404/unsupported
      // formats (SVG/WebP), while lightbox & context menu still use full-resolution rawSrc.
      const imgSrc = thumbSrc || rawSrc;
      const img = h("img", { src: imgSrc, alt: mediaRef.caption || "", loading: "lazy", decoding: "async", fetchpriority: "low" });
      let triedFallback = !rawSrc || imgSrc === rawSrc;
      img.addEventListener("error", () => {
        if (!triedFallback) {
          triedFallback = true;
          img.src = rawSrc;
          return;
        }
        // Non-image media:N or broken image -> replace with crisp file extension tile (never a "?").
        const tile = createFilePreviewTile(mediaRef);
        btn.classList.add("is-file-thumb");
        img.replaceWith(tile);
      });
      inner = img;
    }
    const cap = mediaRef.caption || (mediaRef.from ? t("needs.from", { uid: mediaRef.from.uid }) : "");
    const btn = h("button", {
      type: "button",
      class: `${cls} sf-thumb-btn ${isFile ? "is-file-thumb" : ""}`.trim(),
      title: cap || (mediaRef.isVideo ? t("needs.play_video") : t("simple_feed.preview_media")),
      "aria-label": cap || (mediaRef.isVideo ? t("needs.play_video") : t("simple_feed.preview_media")),
      dataset: { sfMediaIndex: String(index) },
      onclick: (e) => {
        e.stopPropagation();
        openLightbox(item, mediaList, index);
      },
    },
    inner,
    mediaRef.isNew ? h("span", { class: "needs-new-badge" }, t("review_req.new_badge")) : null,
    cap && (cls === "sf-strip-item" || cls === "sf-ca-media-tile") ? h("span", { class: "sf-strip-cap" }, cap) : null,
    extraCount > 0 ? h("span", { class: "sf-thumb-more" }, `+${extraCount}`) : null);
    if (mediaRef.isImage) {
      attachImageContextMenu(btn, () => ({ src: rawSrc, kind: "image", caption: cap }));
    }
    return btn;
  };

  /** Renders media & file previews (images, videos, and extension badges for non-media files) as a clean horizontal strip. */
  const renderVisualMediaStrip = (item, mediaList) => {
    const list = sortMediaAttachments(Array.isArray(mediaList) ? mediaList.filter(Boolean) : [], "latest");
    if (!list.length) return null;
    const strip = h("div", { class: "sf-media-strip", "data-sf-media-strip": "1" },
      ...list.map((m, idx) => renderMediaThumb(item, list, m, idx, 0, "sf-strip-item")));
    strip.addEventListener("wheel", (event) => stripWheel(strip, event), { passive: false });
    return h("div", { class: "sf-media-block", onclick: (e) => e.stopPropagation() }, strip);
  };

  const updateCardCommentButton = (item, cnt) => {
    const cards = matchingCardsFor(item);
    if (!cards.length) return;
    for (const cardEl of cards) updateCardCommentButtonInCard(cardEl, cnt);
  };

  /** Unified Research-Lines composer embedded in Reading & Waterfall card footers. */
  const buildCardComposer = (item, { compact = false } = {}) => {
    const pCtx = targetCtxFor(item);
    const isComment = item.kind === "comment";
    const isDecision = item.kind === "decision";
    const isReviewable = item.kind === "approval" || item.kind === "acceptance" || item.kind === "delivery";
    const who = item.authorLabel || t("comments.author.user");
    const placeholder = isComment
      ? t("comments.reply_placeholder", { name: who })
      : (isDecision
        ? t("simple_feed.composer_decide_placeholder")
        : t("simple_feed.composer_placeholder"));
    const input = h("input", {
      type: "text",
      class: "sf-quick-comment-input",
      placeholder,
      "aria-label": isComment ? t("comments.reply_to", { name: who }) : placeholder,
      "data-project": item.projectId || currentProjectId || "",
    });
    const draftKey = isComment
      ? `sf:reply:${item.unitUid || ""}:${item.replyId ?? item.replyKey ?? ""}`
      : `sf:quick:${item.unitUid}`;
    keepDraft(input, draftKey, item.projectId || currentProjectId);
    attachImagePaste(input, { unit: item.unitUid, project: item.projectId || currentProjectId });
    let sending = false;

    const el = h("div", {
      class: `sf-quick-comment${compact ? " is-compact" : ""}`,
      "data-sf-quick-comment": "1",
      onclick: (e) => e.stopPropagation(),
    }, input);

    let blurTimer = 0;
    const syncComposerActive = (focused = document.activeElement === input) => {
      const foot = el.closest(".sf-card-foot, .sf-wf-body");
      if (!foot || isComment) return;
      const active = Boolean(focused || input.value.trim().length > 0);
      foot.classList.toggle("is-composer-active", active);
    };
    input.addEventListener("focus", () => {
      if (blurTimer) { clearTimeout(blurTimer); blurTimer = 0; }
      syncComposerActive(true);
    });
    input.addEventListener("input", () => syncComposerActive(true));
    input.addEventListener("blur", () => {
      if (blurTimer) clearTimeout(blurTimer);
      blurTimer = setTimeout(() => { blurTimer = 0; syncComposerActive(false); }, 120);
    });
    if (input.value.trim().length > 0) {
      requestAnimationFrame(() => syncComposerActive(false));
    }

    const flashActionButton = (actionName) => {
      if (!actionName) return;
      const foot = el.closest(".sf-card-foot, .sf-wf-body");
      const btn = foot?.querySelector?.(`.sf-act-btn[data-sf-action="${actionName}"]`);
      if (!btn) return;
      btn.classList.add("is-enter-pressed");
      setTimeout(() => btn.classList.remove("is-enter-pressed"), 220);
    };

    const setFooterBusy = (busy, triggerAction = "") => {
      const foot = el.closest(".sf-card-foot, .sf-wf-body");
      if (!foot) return;
      for (const b of foot.querySelectorAll(".sf-act-btn")) {
        b.disabled = busy;
        b.classList.toggle("is-submitting", Boolean(busy && triggerAction && b.dataset.sfAction === triggerAction));
      }
      input.disabled = busy;
    };

    const submitAction = async ({
      commentKind = "comment",
      status = null,
      toastKey = "needs.commented",
      required = false,
      requiredToastKey = "needs.reason_required",
      triggerAction = "",
      onDone = null,
    } = {}) => {
      const text = input.value.trim();
      if (sending) return false;
      if (required && !text) {
        toast(t(requiredToastKey), "err");
        input.focus();
        return false;
      }
      sending = true;
      const act = triggerAction || (commentKind === "comment" ? "comment" : commentKind === "sent_back" ? "send-back" : commentKind === "decided" ? "decide" : "accept");
      setFooterBusy(true, act);
      try {
        const autoMembers = (status && item.isAutoGroup && Array.isArray(item.members) && item.members.length > 1)
          ? item.members.filter((m) => m?.uid)
          : [];
        if (autoMembers.length > 1) {
          const seenUids = new Set();
          const targetMembers = [];
          for (const m of autoMembers) {
            if (seenUids.has(m.uid)) continue;
            seenUids.add(m.uid);
            targetMembers.push(m);
          }
          if (item.unitUid && !seenUids.has(item.unitUid)) {
            targetMembers.unshift({ uid: item.unitUid, review_kind: item.reviewKind || "" });
          }
          const isAcceptAction = commentKind === "accepted";
          const isSendBackAction = commentKind === "sent_back";
          for (const m of targetMembers) {
            if (text) {
              await apiFor(pCtx).addComment(m.uid, { body: text, kind: commentKind });
            }
            const nextStatus = isAcceptAction
              ? reviewAcceptStatus(m)
              : (isSendBackAction ? reviewSendBackStatus(m) : status);
            await apiFor(pCtx).updateUnit(m.uid, { status: nextStatus });
          }
          dropDraft(input);
          input.value = "";
          syncComposerActive(document.activeElement === input);
          toast(t(toastKey, { uid: targetMembers.map((m) => m.uid).join(", ") }), "ok");
          onDone?.();
          refreshNeeds(pCtx);
          return true;
        }
        if (text) {
          const data = await apiFor(pCtx).addComment(item.unitUid, { body: text, kind: commentKind });
          const fresh = Array.isArray(data?.comments) ? data.comments : null;
          const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
          const cached = unitDetailCache.get(cachedKey);
          if (cached && fresh) cached.comments = fresh;
          const nextCnt = fresh ? fresh.length : (Number(item.commentCount) || 0) + 1;
          item.commentCount = nextCnt;
          updateCardCommentButton(item, nextCnt);
        }
        if (status) {
          await apiFor(pCtx).updateUnit(item.unitUid, { status });
        }
        dropDraft(input);
        input.value = "";
        syncComposerActive(document.activeElement === input);
        toast(t(toastKey, { uid: item.unitUid }), "ok");
        if (status) {
          onDone?.();
          refreshNeeds(pCtx);
        }
        return true;
      } catch (err) {
        toast(err?.message || t("simple_feed.error"), "err");
        return false;
      } finally {
        sending = false;
        setFooterBusy(false);
      }
    };

    const submitReply = async () => {
      const text = input.value.trim();
      if (sending) return false;
      if (!text) {
        input.focus();
        return false;
      }
      sending = true;
      setFooterBusy(true, "reply");
      try {
        const replyObj = { ...(item.rawItem || {}), id: item.replyId, kind: item.replyKind, uid: item.unitUid };
        const payload = item.replyKind === "owner_notice" && (item.noticeNoComment || item.replyId == null)
          ? { body: text, kind: "comment" }
          : (replyPayload(replyObj, text) || { body: text, kind: "comment" });
        if (item.replyKind === "agent_reply") {
          await apiFor(pCtx).sendAgentMessage({
            body: payload.body,
            target: item.replyTarget || "mine",
            ...(item.unitUid ? { unit: item.unitUid } : {}),
          });
          if (item.replyKey) await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
        } else if (item.reviewGroupId) {
          await apiFor(pCtx).reviewGroupComment(item.reviewGroupId, { body: payload.body });
          if (item.replyKey) await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
        } else if (item.unitUid) {
          const data = await apiFor(pCtx).addComment(item.unitUid, payload);
          if (item.replyKind === "owner_notice" && item.replyKey) {
            await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
          }
          const fresh = Array.isArray(data?.comments) ? data.comments : null;
          const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
          const cached = unitDetailCache.get(cachedKey);
          if (cached && fresh) cached.comments = fresh;
          const nextCnt = fresh ? fresh.length : (Number(item.commentCount) || 0) + 1;
          item.commentCount = nextCnt;
          updateCardCommentButton(item, nextCnt);
        }
        dropDraft(input);
        input.value = "";
        toast(t("needs.replies.sent"), "ok");
        dropItemLocal(item);
        refreshNeeds(pCtx);
        return true;
      } catch (err) {
        toast(err?.message || t("simple_feed.error"), "err");
        return false;
      } finally {
        sending = false;
        setFooterBusy(false);
      }
    };

    const onMutated = () => {
      dropItemLocal(item);
      setTimeout(() => loadFeed(true), 250);
    };
    const imeState = trackImeComposition(input);
    input.addEventListener("keydown", (e) => {
      if (e.defaultPrevented) return;
      if (e.key === "Enter" && !e.shiftKey && !isImeComposing(e, imeState)) {
        e.preventDefault();
        e.stopPropagation();
        if (isComment) {
          flashActionButton("reply");
          submitReply();
          return;
        }
        if (e.ctrlKey || e.metaKey) {
          if (isDecision) {
            flashActionButton("decide");
            submitAction({
              commentKind: "decided",
              status: "done",
              toastKey: "needs.decided",
              required: true,
              requiredToastKey: "hc.decide_required",
              triggerAction: "decide",
              onDone: onMutated,
            });
            return;
          }
          if (isReviewable) {
            const raw = rawUnitFor(item);
            flashActionButton("accept");
            submitAction({
              commentKind: "accepted",
              status: reviewAcceptStatus(raw),
              toastKey: reviewAcceptedToastKey(raw),
              required: false,
              triggerAction: "accept",
              onDone: onMutated,
            });
            return;
          }
        }
        flashActionButton("comment");
        submitAction({ commentKind: "comment", status: null, toastKey: "needs.commented", required: true, triggerAction: "comment" });
      } else if (e.key === "Escape") {
        e.stopPropagation();
        input.blur();
      }
    });

    const fillText = (value) => {
      const next = String(value ?? "");
      input.value = next;
      input.dispatchEvent(new Event("input", { bubbles: true }));
      syncComposerActive(true);
      input.focus();
      try { input.setSelectionRange(next.length, next.length); } catch { /* ignore */ }
    };

    return {
      el,
      input,
      getText: () => input.value.trim(),
      fillText,
      focus: () => input.focus(),
      submitAction,
      submitReply,
    };
  };

  /** Zhihu-style centered floating modal with dual tabs: Comments & Attachments. */
  const openCommentsAttachmentsModal = (item, { initialTab = "comments", focusCommentId = null } = {}) => {
    const groupId = item?.reviewGroupId || (item?.targetKind === "review_group" ? (item.rawItem?.id || "") : "");
    if (!item?.unitUid && !groupId) return;
    document.querySelector(".sf-ca-backdrop")?.__sfCaClose?.();
    const pCtx = targetCtxFor(item);
    const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    let loadedUnit = item.unitUid ? (unitDetailCache.get(cachedKey) || null) : null;
    let loadedGroup = groupId ? (item.rawItem || { id: groupId, title: item.title || groupId, comments: [] }) : null;
    let activeTab = initialTab === "attachments" ? "attachments" : "comments";
    let pendingFocusCommentId = focusCommentId ?? (item.kind === "comment" ? item.replyId : null);
    let modalSort = loadModalSort();
    let closed = false, loadErr = "", localWriteSeq = 0;
    const previousFocus = document.activeElement;

    const getMediaList = () => {
      if (loadedUnit) {
        const extracted = extractMediaRefs(loadedUnit, loadedUnit.body || "", loadedUnit.review_note || "", {
          projectId: item.projectId,
          currentProjectId,
        });
        if (extracted.length) return extracted;
      }
      return Array.isArray(item.media) ? item.media : [];
    };

    const getCommentCount = () => {
      const list = groupId ? loadedGroup?.comments : loadedUnit?.comments;
      return Array.isArray(list) ? list.length : (Number(item.commentCount) || 0);
    };

    const commentsCntEl = h("span", { class: "sf-ca-tab-cnt" }, String(getCommentCount()));
    const attachCntEl = h("span", { class: "sf-ca-tab-cnt" }, String(getMediaList().length));
    const tabCommentsBtn = h("button", {
      type: "button",
      role: "tab",
      class: "sf-ca-tab",
      dataset: { sfCaTab: "comments" },
      onclick: () => switchTab("comments"),
    }, t("simple_feed.modal.tab_comments"), commentsCntEl);
    const tabAttachmentsBtn = h("button", {
      type: "button",
      role: "tab",
      class: "sf-ca-tab",
      dataset: { sfCaTab: "attachments" },
      onclick: () => switchTab("attachments"),
    }, t("simple_feed.modal.tab_attachments"), attachCntEl);

    const bodyEl = h("div", { class: "sf-ca-body" });

    const syncCardCommentLabel = (cnt) => {
      item.commentCount = cnt;
      updateCardCommentButton(item, cnt);
    };

    const syncCounts = () => {
      commentsCntEl.textContent = String(getCommentCount());
      attachCntEl.textContent = String(getMediaList().length);
    };

    const syncTabState = () => {
      const inComments = activeTab === "comments";
      tabCommentsBtn.classList.toggle("is-active", inComments);
      tabCommentsBtn.setAttribute("aria-selected", inComments ? "true" : "false");
      tabAttachmentsBtn.classList.toggle("is-active", !inComments);
      tabAttachmentsBtn.setAttribute("aria-selected", !inComments ? "true" : "false");
    };

    const sortDefaultBtn = h("button", {
      type: "button",
      class: "sf-ca-sort-btn",
      dataset: { sfCaSort: "default" },
      onclick: () => switchSort("default"),
    }, t("simple_feed.modal.sort_default"));
    const sortLatestBtn = h("button", {
      type: "button",
      class: "sf-ca-sort-btn",
      dataset: { sfCaSort: "latest" },
      onclick: () => switchSort("latest"),
    }, t("simple_feed.modal.sort_latest"));
    const sortToggle = h("div", {
      class: "sf-ca-sort",
      role: "group",
      "aria-label": t("simple_feed.modal.sort_aria"),
    }, sortDefaultBtn, sortLatestBtn);

    const syncSortState = () => {
      const isLatest = modalSort === "latest";
      sortDefaultBtn.classList.toggle("is-active", !isLatest);
      sortDefaultBtn.setAttribute("aria-pressed", !isLatest ? "true" : "false");
      sortLatestBtn.classList.toggle("is-active", isLatest);
      sortLatestBtn.setAttribute("aria-pressed", isLatest ? "true" : "false");
    };

    const switchSort = (nextSort) => {
      const clean = nextSort === "latest" ? "latest" : "default";
      if (modalSort === clean) return;
      modalSort = saveModalSort(clean);
      renderModalBody();
    };

    const renderAttachmentsPane = () => {
      bodyEl.classList.remove("is-comments");
      clear(bodyEl);
      const media = sortMediaAttachments(getMediaList(), modalSort);
      if (!groupId && !loadedUnit && !loadErr && !media.length) {
        bodyEl.appendChild(h("div", { class: "sf-ca-loading muted" }, icon("refresh", "sm"), t("action.loading")));
        return;
      }
      const visuals = media.filter((m) => m.isImage || m.isVideo);
      const others = media.filter((m) => !m.isImage && !m.isVideo);
      const pane = h("div", { class: "sf-ca-attach-pane" });

      if (!visuals.length && !others.length) {
        pane.appendChild(h("div", { class: "sf-ca-empty muted" },
          icon("file", "md"),
          h("span", null, t("simple_feed.modal.attachments_empty"))));
        bodyEl.appendChild(pane);
        return;
      }

      if (visuals.length) {
        pane.appendChild(h("div", { class: "sf-ca-section" },
          h("div", { class: "sf-ca-section-head" },
            h("span", null, t("simple_feed.modal.attachments_visuals")),
            h("span", { class: "sf-ca-section-cnt" }, String(visuals.length))),
          h("div", { class: "sf-ca-media-grid" },
            ...visuals.map((m, idx) => renderMediaThumb(item, visuals, m, idx, 0, "sf-ca-media-tile")))));
      }

      if (others.length) {
        pane.appendChild(h("div", { class: "sf-ca-section" },
          h("div", { class: "sf-ca-section-head" },
            h("span", null, t("simple_feed.modal.attachments_files")),
            h("span", { class: "sf-ca-section-cnt" }, String(others.length))),
          h("div", { class: "sf-ca-file-list" },
            ...others.map((m) => {
              const href = authenticatedUrl(m.raw_url || m.url || "", item.projectId ? { project: item.projectId } : {});
              const fallbackName = String(m.url || m.raw_url || "").split("?")[0].split("/").pop() || t("inspector.media");
              const name = m.caption || fallbackName;
              const extInfo = fileExtensionInfo(m);
              const ext = extInfo.label;
              const dlName = mediaFilename(m, href);
              const fileActions = h("div", { class: "sf-ca-file-actions" },
                h("a", {
                  class: "ghost-btn xs sf-ca-file-dl",
                  href,
                  target: "_blank",
                  rel: "noopener",
                  download: dlName,
                  title: t("download.direct"),
                }, icon("download", "xs"), t("action.download")),
                h("button", {
                  class: "ghost-btn xs sf-ca-file-save-as",
                  type: "button",
                  title: t("download.save_as"),
                  onclick: () => saveDownloadAs(href, { filename: dlName }),
                }, icon("save", "xs"), t("download.save_as")));
              if (m.isAudio) {
                return h("div", { class: "sf-ca-file-row is-audio" },
                  h("div", { class: "sf-ca-file-main" },
                    h("span", { class: "sf-ca-file-icon" }, icon("play", "sm")),
                    h("div", { class: "sf-ca-file-info" },
                      h("span", { class: "sf-ca-file-name", title: name }, name),
                      ext ? h("span", { class: "sf-ca-file-ext" }, ext) : null),
                    fileActions),
                  h("audio", { class: "sf-ca-audio", src: href, controls: true, preload: "none" }));
              }
              return h("div", { class: "sf-ca-file-row" },
                h("div", { class: "sf-ca-file-main" },
                  h("span", { class: `sf-ca-file-icon is-ext is-ext-${extInfo.kind}` }, ext),
                  h("div", { class: "sf-ca-file-info" },
                    h("span", { class: "sf-ca-file-name", title: name }, name)),
                  fileActions));
            }))));
      }

      bodyEl.appendChild(pane);
    };

    const renderCommentsPane = () => {
      bodyEl.classList.add("is-comments");
      clear(bodyEl);
      if (groupId) {
        bodyEl.appendChild(reviewGroupCommentsSection(pCtx, loadedGroup, {
          heading: "h4", hideHeading: true, foldThreads: false, sort: modalSort, className: "sf-ca-comments-sec",
          onChange: (fresh) => { if (item.rawItem) item.rawItem.comments = fresh; item.commentCount = fresh.length; syncCounts(); syncCardCommentLabel(fresh.length); },
        }));
      } else {
        if (!loadedUnit && !loadErr) {
          bodyEl.appendChild(h("div", { class: "sf-ca-loading muted" }, icon("refresh", "sm"), t("action.loading")));
          return;
        }
        if (!loadedUnit) {
          bodyEl.appendChild(h("div", { class: "sf-ca-empty muted" }, loadErr || t("comments.empty")));
          return;
        }
        bodyEl.appendChild(commentsSection(loadedUnit, {
          heading: "h4", hideHeading: true, foldThreads: false, sort: modalSort, className: "sf-ca-comments-sec", ctx: pCtx,
          onChange: (fresh) => { localWriteSeq += 1; loadedUnit.comments = fresh; item.commentCount = fresh.length; syncCounts(); syncCardCommentLabel(fresh.length); },
        }));
      }
      if (pendingFocusCommentId != null) {
        const targetId = pendingFocusCommentId;
        pendingFocusCommentId = null;
        revealComment(targetId, { root: bodyEl });
      }
    };

    const renderModalBody = () => {
      syncTabState();
      syncSortState();
      syncCounts();
      if (activeTab === "attachments") renderAttachmentsPane();
      else renderCommentsPane();
    };

    const switchTab = (nextTab) => {
      if (activeTab === nextTab) return;
      activeTab = nextTab;
      renderModalBody();
    };

    const close = () => {
      if (closed) return;
      closed = true;
      backdrop.remove();
      document.removeEventListener("keydown", onKey);
      previousFocus?.focus?.({ preventScroll: true });
    };

    const onKey = (ev) => {
      if (ev.key !== "Escape") return;
      if (document.querySelector(".iv-overlay, .modal-backdrop, .mention-pop, .prompt-pop")) return;
      ev.preventDefault();
      close();
    };

    const closeBtn = h("button", {
      type: "button",
      class: "icon-btn sf-ca-close",
      title: t("action.close"),
      "aria-label": t("action.close"),
      onclick: close,
    }, icon("x", "sm"));

    const modal = h("div", {
      class: "sf-ca-modal",
      role: "dialog",
      "aria-modal": "true",
      "aria-label": item.title || item.uid || t("simple_feed.modal.tab_comments"),
      onclick: (ev) => ev.stopPropagation(),
    },
    h("div", { class: "sf-ca-head" },
      h("div", { class: "sf-ca-tabs", role: "tablist" }, tabCommentsBtn, tabAttachmentsBtn),
      h("div", { class: "sf-ca-head-right" },
        sortToggle,
        (item.unitUid || groupId) ? h("code", { class: "sf-uid sf-ca-uid", title: item.title || item.unitUid || groupId }, item.unitUid || groupId) : null,
        closeBtn)),
    item.title ? h("div", { class: "sf-ca-subhead", title: item.title }, item.title) : null,
    bodyEl);

    const backdrop = h("div", {
      class: "sf-ca-backdrop",
      "data-sf-ca-modal": "1",
      onclick: (ev) => { if (ev.target === backdrop) close(); },
    }, modal);
    backdrop.__sfCaClose = close;

    (document.getElementById("overlay-root") || document.body).appendChild(backdrop);
    document.addEventListener("keydown", onKey);
    renderModalBody();

    if (groupId) {
      apiFor(pCtx).reviewGroup?.(groupId)?.then((data) => {
        if (closed || !data?.review) return;
        loadedGroup = data.review; if (item.rawItem) Object.assign(item.rawItem, data.review);
        item.commentCount = getCommentCount(); updateCardCommentButton(item, item.commentCount); renderModalBody();
      }).catch(() => {});
    } else {
      const prevUnit = loadedUnit, fetchSeq = localWriteSeq;
      if (loadedUnit) { item.mediaCount = getMediaList().length; item.commentCount = getCommentCount(); updateCardAttachButton(item, item.mediaCount); updateCardCommentButton(item, item.commentCount); }
      // Always revalidate cached unit details (stale-while-revalidate) so new agent replies & resolved states appear (T-1045).
      fetchFullUnit(item, { force: true }).then((unit) => {
        if (closed) return;
        if (!unit) { if (!prevUnit) { loadErr = t("comments.empty"); renderModalBody(); } return; }
        applyRevalidatedUnit({ prevUnit, freshUnit: unit, isClosed: closed, staleWrite: localWriteSeq !== fetchSeq, modalEl: modal, activeEl: document.activeElement, onSync: (u) => { loadedUnit = u; if (Array.isArray(u.tags)) syncCardTags(item, u.tags); item.mediaCount = getMediaList().length; item.commentCount = getCommentCount(); updateCardAttachButton(item, item.mediaCount); updateCardCommentButton(item, item.commentCount); syncCounts(); }, onRerender: () => renderModalBody() });
      }).catch((err) => {
        if (closed || prevUnit) return;
        loadErr = err?.message || t("simple_feed.error");
        renderModalBody();
      });
    }
  };

  const renderSubmitterEl = (item) => {
    const rawLabel = String(item.authorLabel || "").trim();
    const user = String(item.authorUser || "").trim();
    if (!rawLabel && !user) return null;
    const isAgent = Boolean(item.authorIsAgent);
    const shownName = rawLabel
      ? (rawLabel.startsWith("agent:") && user ? displayName(user) : (rawLabel === user ? displayName(user) : rawLabel))
      : displayName(user);
    const avatarEl = isAgent
      ? agentAvatar(shownName || rawLabel || user, { size: "xs", cls: "sf-submitter-avatar", title: false })
      : (user
        ? userAvatar(user, { size: "xs", cls: "sf-submitter-avatar", title: false })
        : h("span", { class: "sf-submitter-avatar sf-submitter-agent-ico", "aria-hidden": "true" }, icon("user", "xs")));
    const sid = item.authorSessionId || extractSubmitterSessionId(item);
    const canOpen = Boolean(sid || (isAgent && item.unitUid));
    if (!canOpen) return h("span", { class: `sf-submitter${isAgent ? " is-agent" : ""}`, title: rawLabel || shownName }, avatarEl, h("span", { class: "sf-submitter-name" }, shownName));
    return h("button", { class: `sf-submitter is-clickable${isAgent ? " is-agent" : ""}`, type: "button", "data-sf-submitter-open": "1", ...(sid ? { "data-sf-submitter-session": sid } : {}), title: `${rawLabel || shownName} · ${t("simple_feed.open_submitter_session")}`, onclick: (e) => { e.stopPropagation(); openSubmitterSession(ctx, { sessionId: sid, sessionProjectId: extractSubmitterSessionProject(item), projectId: item.projectId || currentProjectId, unitUid: item.unitUid || "", isAgent }); } }, avatarEl, h("span", { class: "sf-submitter-name" }, shownName));
  };

  const renderAssigneeEl = (item) => {
    const name = item.assignee || item.rawItem?.assignee_effective || item.rawItem?.assignee || "";
    if (!name) return null;
    const chip = assigneeChip({
      assignee: item.rawItem?.assignee || name,
      assignee_effective: name,
      assignee_from: item.assigneeFrom || item.rawItem?.assignee_from || null,
    });
    if (!chip) return null;
    chip.classList.add("sf-assignee-avatar");
    return chip;
  };

  const importanceBadge = (item) => {
    if (item.overdue) return h("span", { class: "sf-imp bad" }, t("simple_feed.tag.overdue"));
    if (item.blocked) return h("span", { class: "sf-imp bad" }, t("simple_feed.tag.blocked"));
    if (isCriticalImportance(item)) return h("span", { class: "sf-imp bad" }, "P0");
    if (isHighImportance(item)) return h("span", { class: "sf-imp warn" }, "P1");
    return null;
  };

  // T-0583: the card's top pill. A research line (click = line filter, full list in
  // the tooltip) replaces the #project pill; the project stays as muted text.
  const renderTopPill = (item, members = null) => {
    const pill = feedCardTopPill(item, { projectScoped, members });
    if (pill.kind === "project") return [h("span", { class: "sf-proj-tag" }, `#${pill.project}`)];
    if (pill.kind !== "line") return [];
    const label = `${t("needs.filter.branch")} · ${pill.line}`;
    return [
      h("button", {
        type: "button",
        class: "sf-branch-chip is-line",
        title: `${t("simple_feed.line_pill_tip")}\n${pill.lines.join("\n")}`,
        "aria-label": label,
        "data-sf-line": pill.line,
        onclick: (e) => { e.stopPropagation(); applyBranchFilter(pill.line); },
      }, h("span", { class: "sf-line-name" }, pill.line), pill.extra > 0 ? h("span", { class: "sf-line-more" }, `+${pill.extra}`) : null),
      pill.project ? h("span", { class: "sf-proj-sub muted", title: `#${pill.project}` }, pill.project) : null,
    ];
  };

  const renderHotRow = (item, idx) => {
    const rank = idx + 1;
    const rankCls = rank === 1 ? "r1" : rank === 2 ? "r2" : rank === 3 ? "r3" : "";
    const heat = hotHeatValue(item);
    const allMedia = item.media || [];
    const visuals = allMedia.filter((m) => m.isImage || m.isVideo);
    const coverList = visuals.length ? visuals : allMedia;
    const cover = coverList[0] || null;
    const card = attachFeedCardContextMenu(h("article", {
      class: `sf-hot-row ${item.unread ? "is-unread" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-sf-key": item.stableKey,
      "data-unit-ref": item.unitUid || item.reviewGroupId || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input, audio, video")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    }), item);
    const hotStarTarget = resolveCardStarTarget(item);
    const hotStarBtn = hotStarTarget ? createMarkerStarButton({
      ctx: targetCtxFor(item), unitUid: hotStarTarget.uid, initialTags: hotStarTarget.initialTags,
      resolveTags: hotStarTarget.isPrimary ? async () => (await fetchFullUnit(item))?.tags || null : null,
      onTagsUpdated: hotStarTarget.isPrimary ? (nextTags) => syncCardTags(item, nextTags) : null,
      className: "sf-util-btn sf-star-btn is-compact", iconSize: "xs",
    }) : null;
    const hotCommentCnt = Number(item.commentCount) || 0;
    const hotCommentTitle = hotCommentCnt > 0 ? t("simple_feed.comments_n", { n: hotCommentCnt }) : t("simple_feed.modal.tab_comments");
    const actionsRow = h("div", { class: "sf-card-actions" }, ...buildCardActions(item, card, { compact: true }), hotStarBtn ? h("div", { class: "sf-foot-utils is-compact" }, hotStarBtn) : null);
    card.append(
      h("div", { class: `sf-hot-rank ${rankCls}`.trim() }, String(rank)),
      h("div", { class: "sf-hot-main" },
        h("div", { class: "sf-card-badges" },
          item.unread ? h("i", { class: "sf-unread-dot" }) : null,
          h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
          importanceBadge(item),
          item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
          item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
          ...renderTopPill(item, item.members)),
        h("h3", { class: "sf-card-title" }, item.title),
        renderAutoApprovalFor(item),
        item.excerpt ? h("p", { class: "sf-card-excerpt is-hot" }, item.excerpt) : null,
        h("div", { class: "sf-card-foot" },
          h("div", { class: "sf-card-meta" },
            h("span", { class: "sf-heat" }, t("simple_feed.heat_value", { n: heat })),
            (item.unitUid || item.reviewGroupId) ? h("button", {
              type: "button",
              class: `ghost-btn xs sf-meta-link-btn${hotCommentCnt > 0 ? "" : " is-empty"}`,
              dataset: { sfAction: "open-comments" },
              title: hotCommentTitle,
              "aria-label": hotCommentTitle,
              onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "comments" }); },
            }, icon("message", "xs"), hotCommentCnt > 0 ? h("span", { class: "sf-meta-link-lbl" }, t("simple_feed.comments_n", { n: hotCommentCnt })) : null) : (
              hotCommentCnt > 0 ? h("span", { class: "muted" }, t("simple_feed.comments_n", { n: hotCommentCnt })) : null
            ),
            item.unitUid && itemMediaCount(item) > 0 ? h("button", {
              type: "button",
              class: "ghost-btn xs sf-meta-link-btn",
              dataset: { sfAction: "open-attachments" },
              onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "attachments" }); },
            }, icon("file", "xs"), h("span", { class: "sf-meta-link-lbl" }, t("simple_feed.attachments_n", { n: itemMediaCount(item) }))) : null,
            item.updatedAt ? h("span", { class: "muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt)) : null),
          actionsRow)));
    if (cover) card.append(renderMediaThumb(item, coverList, cover, 0, Math.max(0, coverList.length - 1), "sf-hot-thumb"));
    return card;
  };

  const findScrollParent = (el) => {
    let node = el?.parentElement;
    while (node && node !== document.body && node !== document.documentElement) {
      const ov = getComputedStyle(node).overflowY;
      if ((ov === "auto" || ov === "scroll" || ov === "overlay") && node.scrollHeight > node.clientHeight + 1) {
        return node;
      }
      node = node.parentElement;
    }
    return document.scrollingElement || document.documentElement;
  };

  let lastFilteredItems = [];
  // The card at the top of the feed before a repaint, and back after it: rows
  // added above (a new Needs you card) or a grown card must not move the view.
  const feedBoxTop = (scroller) => {
    const baseTop = (scroller === document.scrollingElement || scroller === document.documentElement)
      ? 0
      : scroller.getBoundingClientRect().top;
    if (isStickyLayout() && stickyHead.isConnected && !stickyHead.hidden && stickyHead.classList.contains("is-stuck")) {
      const headRect = stickyHead.getBoundingClientRect();
      if (headRect.height > 0 && headRect.bottom > baseTop) {
        return Math.max(baseTop, headRect.bottom);
      }
    }
    return baseTop;
  };

  const captureTopCard = (scroller) => {
    try {
      const boxTop = feedBoxTop(scroller);
      const rows = [...feedHost.querySelectorAll("[data-sf-key]")].map((el) => {
        const rect = el.getBoundingClientRect();
        return { key: el.dataset.sfKey, top: rect.top, height: rect.height };
      });
      return captureFeedAnchor(rows, { boxTop });
    } catch {
      return null;
    }
  };

  // Returns true when the remembered card was found and the scroller moved to
  // keep it in place (the caller then leaves scrollTop alone).
  const restoreTopCard = (scroller, anchor, fallbackTop) => {
    if (!scroller) return false;
    let el = null;
    if (anchor?.key) {
      try { el = feedHost.querySelector(`[data-sf-key="${CSS.escape(anchor.key)}"]`); } catch { el = null; }
    }
    const target = restoreFeedScrollTop({
      anchor,
      rect: el ? { top: el.getBoundingClientRect().top } : null,
      boxTop: feedBoxTop(scroller),
      currentTop: scroller.scrollTop,
      fallbackTop,
    });
    if (target == null || Math.abs(scroller.scrollTop - target) <= 1) return Boolean(el);
    scroller.scrollTop = target;
    return Boolean(el);
  };
  const buildBodySig = (filtered) => [
    layout,
    selectedChannel,
    selectedCommentSub,
    selectedBranch,
    selectedAssignee,
    searchQuery,
    loading ? "1" : "0",
    remoteSearching ? "1" : "0",
    `aa:${aaVersion}`,
    aiSearchEnabled && aiStarted ? `ai:${aiSearchQuery}` : "",
    ...(filtered || []).map((it) => buildSimpleFeedItemSig(it, { expanded: expandedKeys.has(it.stableKey) })),
  ].join("|");

  /** Zhihu-style Reading Card: folded excerpt + "阅读全文 ⌄ / 收起 ⌃", visual preview strip, floating Comments/Attachments modal, and full Review Group member cards. */
  const renderReadingCard = (item, { minLoadingHeight = 0, highlightQuery = "" } = {}) => {
    const isSetup = item.targetKind === "setup";
    const isGroup = item.targetKind === "review_group";
    const isAutoGroup = Boolean(!isGroup && item.isAutoGroup && Array.isArray(item.members) && item.members.length > 1);
    const isPlainNode = item.kind === "node";
    const groupMembers = (isGroup || isAutoGroup)
      ? (Array.isArray(item.members) ? item.members : (Array.isArray(item.rawItem?.members) ? item.rawItem.members : []))
      : [];
    const canExpand = Boolean(item.unitUid) || (isGroup && (groupMembers.length > 4 || Boolean(item.summary && item.summary.length > 160)));
    const expanded = canExpand && expandedKeys.has(item.stableKey);
    const pCtx = targetCtxFor(item);

    const card = attachFeedCardContextMenu(h("article", {
      class: `sf-card ${item.unread ? "is-unread" : ""} ${expanded ? "is-expanded" : ""} ${isSetup ? "is-setup" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-sf-key": item.stableKey,
      ...(isSetup ? { "data-sf-target": "setup" } : {}),
      "data-unit-ref": item.unitUid || item.reviewGroupId || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input, audio, video, .sf-full-body")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    }), item);

    const composer = Boolean(item.unitUid) ? buildCardComposer(item) : null;
    const bodySlot = h("div", { class: "sf-card-content-slot" });

    const renderDecisionOptionsEl = (bodyText, { compact = false } = {}) => {
      if (item.kind !== "decision" || !composer) return null;
      const options = decisionOptions(bodyText || "");
      if (!options.length) return null;
      const aaRec = aaTracker.getForItem(item, currentProjectId);
      const buttons = [];
      const syncSelected = () => {
        const cur = composer.input.value.trim();
        for (const btn of buttons) {
          const on = cur === btn.dataset.sfOptionValue;
          btn.classList.toggle("is-selected", on);
          btn.setAttribute("aria-pressed", on ? "true" : "false");
        }
      };
      const wrap = h("div", {
        class: `sf-decision-options${compact ? " is-compact" : ""}`,
        "data-sf-decision-options": "1",
        onclick: (e) => e.stopPropagation(),
      },
        h("div", { class: "sf-decision-options-head" },
          h("span", { class: "sf-decision-options-title" }, t("simple_feed.decision_options_title")),
          h("span", { class: "sf-decision-options-hint muted" }, t("simple_feed.decision_options_hint"))),
        h("div", { class: "sf-decision-options-list" },
          ...options.map((opt) => {
            const btn = h("button", {
              class: "sf-decision-opt-btn",
              type: "button",
              "data-sf-option-value": opt,
              "aria-pressed": "false",
              onclick: (e) => {
                e.stopPropagation();
                composer.fillText(opt);
                syncSelected();
              },
            },
              h("span", { class: "sf-decision-opt-dot", "aria-hidden": "true" }),
              h("span", { class: "sf-decision-opt-text" }, optionMarkdownNodes(opt)));
            if (aaRec) decorateDecisionOptionButton(btn, opt, options, aaRec);
            buttons.push(btn);
            return btn;
          })),
        buildDecisionQuickCapsules({ uid: item.unitUid, title: item.title, body: bodyText }));
      composer.input.addEventListener("input", syncSelected);
      syncSelected();
      return wrap;
    };

    const mountCollapsedDecisionOptions = (hostEl, { compact = false } = {}) => {
      if (item.kind !== "decision" || !item.unitUid || !composer) return;
      const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
      const cached = unitDetailCache.get(cachedKey);
      const initialBody = cached?.body || item.bodyText || "";
      const initialEl = renderDecisionOptionsEl(initialBody, { compact });
      if (initialEl) {
        hostEl.appendChild(initialEl);
        return;
      }
      if (cached) return;
      const placeholderSlot = h("div", { class: "sf-decision-options-slot" });
      hostEl.appendChild(placeholderSlot);
      fetchFullUnit(item).then((unit) => {
        if (!placeholderSlot.isConnected) return;
        const optEl = renderDecisionOptionsEl(unit?.body || "", { compact });
        if (optEl) placeholderSlot.replaceWith(optEl);
        else placeholderSlot.remove();
      }).catch(() => {
        if (placeholderSlot.isConnected) placeholderSlot.remove();
      });
    };

    const renderFullMarkdown = (unit, { stripOptions = false } = {}) => {
      const rawBody = unit?.body || item.bodyText || "";
      const mdText = stripOptions ? stripDecisionOptions(rawBody) : rawBody;
      const content = richText(mdText, {
        mediaKinds: mediaKinds(unit?.media || []),
        ...(item.projectId && item.projectId !== currentProjectId ? { project: item.projectId } : {}),
      });
      // Wire embedded markdown images to open Lightbox on click.
      const imgs = [...content.querySelectorAll("img.rich-img")];
      imgs.forEach((img, idx) => {
        img.style.cursor = "zoom-in";
        img.addEventListener("click", (ev) => {
          ev.stopPropagation();
          openMediaLightbox({
            items: imgs.map((el) => ({ kind: "image", raw_url: el.currentSrc || el.src, caption: el.alt || "" })),
            index: idx,
            title: item.title || item.uid || "",
            srcOf: (m) => m.raw_url,
            onOpen: (m) => { if (m.raw_url) window.open(m.raw_url, "_blank", "noopener"); },
          });
        });
      });
      return content;
    };

    const paintExpandedUnit = (unit) => {
      const connected = card.isConnected;
      const scrollParent = connected ? findScrollParent(card) : null;
      const beforeTop = connected ? card.getBoundingClientRect().top : null;
      bodySlot.style.minHeight = "";
      clear(bodySlot);
      const fullMedia = unit ? extractMediaRefs(unit, unit.body || "", unit.review_note || "", {
        projectId: item.projectId, currentProjectId,
      }) : (item.media || []);
      const mergedMedia = fullMedia.length ? fullMedia : (item.media || []);
      const mediaEl = renderVisualMediaStrip(item, mergedMedia);
      if (mediaEl) bodySlot.appendChild(mediaEl);
      const rawBody = unit?.body || item.bodyText || "";
      const optEl = renderDecisionOptionsEl(rawBody);
      bodySlot.appendChild(h("div", { class: "sf-full-body read-body" }, renderFullMarkdown(unit, { stripOptions: Boolean(optEl) })));
      if (optEl) bodySlot.appendChild(optEl);
      if (isAutoGroup) {
        const membersEl = renderGroupMembers();
        if (membersEl) bodySlot.appendChild(membersEl);
      }
      if (scrollParent && beforeTop !== null) {
        const delta = card.getBoundingClientRect().top - beforeTop;
        if (Math.abs(delta) > 0.5) scrollParent.scrollTop += delta;
      }
    };

    const mountExpanded = () => {
      const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
      const cached = unitDetailCache.get(cachedKey);
      if (cached) {
        // Render synchronously before card insertion so expanded content never blanks out or collapses height.
        paintExpandedUnit(cached);
        return;
      }
      clear(bodySlot);
      if (minLoadingHeight > 0) bodySlot.style.minHeight = `${Math.ceil(minLoadingHeight)}px`;
      bodySlot.appendChild(h("div", { class: "sf-inline-loading muted" }, icon("refresh", "sm"), t("action.loading")));
      fetchFullUnit(item).then((unit) => {
        if (!card.isConnected || !expandedKeys.has(item.stableKey)) return;
        paintExpandedUnit(unit);
      }).catch((err) => {
        if (!card.isConnected) return;
        bodySlot.style.minHeight = "";
        clear(bodySlot);
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.bodyText || item.excerpt || err.message));
      });
    };

    const toggleExpand = (e) => {
      e?.stopPropagation?.();
      if (!canExpand) return;
      const collapsing = expandedKeys.has(item.stableKey);
      const connected = card.isConnected;
      const scrollParent = connected ? findScrollParent(card) : null;
      const beforeTop = connected ? card.getBoundingClientRect().top : null;
      const prevBodyH = (!collapsing && connected) ? bodySlot.getBoundingClientRect().height : 0;
      if (collapsing) expandedKeys.delete(item.stableKey);
      else expandedKeys.add(item.stableKey);
      // Swap only this card in place so sibling cards above/below never tear down
      // or cause the scroll container to clamp/jump.
      if (connected && card.parentElement?.classList.contains("sf-reading-list")) {
        const nextCard = renderReadingCard(item, { minLoadingHeight: prevBodyH, highlightQuery });
        card.replaceWith(nextCard);
        lastRenderedSig = buildBodySig(lastFilteredItems);
        if (scrollParent && beforeTop !== null) {
          const afterTop = nextCard.getBoundingClientRect().top;
          const clearTop = isStickyLayout() && stickyHead.isConnected && !stickyHead.hidden
            ? Math.max(64, stickyHead.getBoundingClientRect().bottom)
            : 64;
          if (collapsing && afterTop < clearTop) {
            scrollParent.scrollTop += (afterTop - (clearTop + 8));
          } else {
            const delta = afterTop - beforeTop;
            if (Math.abs(delta) > 0.5) scrollParent.scrollTop += delta;
          }
        }
        return;
      }
      // The full rebuild puts the card at the top back where it was; only when
      // it had no card to anchor on does the toggled card need centring, so the
      // two never move scrollTop in the same render.
      const anchored = renderBody();
      if (collapsing && !anchored) {
        requestAnimationFrame(() => {
          const el = feedHost.querySelector(`.sf-card[data-sf-uid="${CSS.escape(item.uid)}"]`);
          if (el) {
            const rect = el.getBoundingClientRect();
            if (rect.top < 64) el.scrollIntoView({ block: "nearest", behavior: "smooth" });
          }
        });
      }
    };

    const canOpenModal = Boolean(item.unitUid || (isGroup && (item.reviewGroupId || item.rawItem?.id)));
    const openModal = (tab = "comments") => { if (canOpenModal) openCommentsAttachmentsModal(item, { initialTab: tab }); };

    const noteProject = item.projectId && item.projectId !== currentProjectId ? item.projectId : "";
    const reviewNoteTextEl = (item.kind === "acceptance" || item.kind === "approval" || item.kind === "delivery" || isGroup) && item.reviewNote
      ? h("span", { class: "sf-review-note-text needs-note-text" },
        noteBlock(pCtx, item.reviewNote, item.unitUid || "", item.reviewAnchors || [], {
          project: noteProject,
          media: item.media || [],
        }))
      : null;
    if (reviewNoteTextEl) queueMicrotask(() => typesetMath(reviewNoteTextEl));
    const reviewNoteEl = reviewNoteTextEl
      ? h("div", { class: "sf-review-note" },
        h("b", { class: "sf-review-note-label" }, t("review_req.look_here")),
        reviewNoteTextEl)
      : null;

    const renderGroupMembers = () => {
      if ((!isGroup && !isAutoGroup) || !groupMembers.length) return null;
      const limit = expanded ? groupMembers.length : 4;
      const visible = groupMembers.slice(0, limit);
      const openMember = async (m) => {
        if (!m?.uid) return;
        const anchors = m.review_anchors || m.anchors || [];
        const firstHeading = anchors.find((a) => a && a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === m.uid));
        if (firstHeading) await revealAnchor(pCtx, firstHeading, m.uid);
        else await pCtx.openUnit?.(m.uid, null, { revealPane: true });
      };
      return h("div", { class: "sf-group-members", onclick: (e) => e.stopPropagation() },
        ...visible.map((m) => {
          const note = String(m.note || m.review_note || "").trim();
          const anchors = m.review_anchors || m.anchors || [];
          const verdict = String(m.verdict || "").trim();
          const memberNoteEl = note
            ? h("span", { class: "sf-group-member-note needs-note-text muted" },
              noteBlock(pCtx, note, m.uid || "", anchors, { project: noteProject, media: m.media || [] }))
            : null;
          return h("div", {
            role: "button",
            tabindex: 0,
            class: `sf-group-member-row${m.outcome ? ` is-outcome outcome-${m.outcome}` : ""}`,
            "data-unit-ref": m.uid || "",
            "data-project": item.projectId || currentProjectId || "",
            title: `${m.uid || ""} · ${m.title || ""}`,
            onclick: (e) => { if (!e.target.closest("button, a, .review-anchor")) openMember(m); },
            onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === e.currentTarget) { e.preventDefault(); openMember(m); } },
          },
          m.uid ? h("code", { class: "sf-uid sf-group-member-uid" }, m.uid) : null,
          m.outcome ? h("span", { class: `sf-group-member-outcome outcome-${m.outcome}` }, t(`needs.value.${m.outcome}`)) : null,
          h("span", { class: "sf-group-member-title" }, m.title || m.uid || ""),
          verdict ? h("span", { class: "sf-group-member-verdict" }, verdict) : null,
          memberNoteEl);
        }),
        !expanded && groupMembers.length > limit ? h("button", {
          type: "button",
          class: "sf-read-more-inline sf-group-more-btn",
          onclick: toggleExpand,
        }, t("simple_feed.group_more_members", { n: groupMembers.length }), icon("chevron", "xs")) : null);
    };

    const renderGroupCommentsPreview = () => {
      if (!isGroup) return null;
      const list = (item.groupComments || item.rawItem?.comments || []).filter((c) => c && c.kind !== "agent_reply" && c.body);
      if (!list.length) return null;
      return h("div", { class: "sf-group-comments", onclick: (e) => e.stopPropagation() },
        ...list.slice(-3).map((c) => h("span", { class: `sf-group-comment-pill ${c.resolved ? "is-resolved" : ""}`.trim() },
          h("i", null, c.resolved ? "✓" : "●"),
          " ",
          String(c.body).replace(/\s+/g, " ").trim().slice(0, 120))));
    };

    const foldedReviewNote = item.reviewNote ? foldExcerpt(item.reviewNote, 220) : "";
    const showCardExcerpt = Boolean(item.excerpt)
      && (!reviewNoteEl || (item.excerpt !== item.reviewNote && item.excerpt !== foldedReviewNote));

    if (isGroup) {
      if (expanded && (item.summary || item.bodyText)) {
        bodySlot.appendChild(h("div", { class: "sf-full-body read-body" }, richText(item.summary || item.bodyText || "", {
          ...(item.projectId && item.projectId !== currentProjectId ? { project: item.projectId } : {}),
        })));
      } else if (showCardExcerpt) {
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, highlightSearchText(item.excerpt, highlightQuery)));
        if (canExpand && groupMembers.length <= 4) {
          bodySlot.appendChild(h("div", { class: "sf-read-more-row" },
            h("button", {
              class: "sf-read-more-inline",
              type: "button",
              "data-sf-expand": "1",
              onclick: toggleExpand,
            }, t("simple_feed.read_full"), icon("chevron", "xs"))));
        }
      }
      const mediaEl = renderVisualMediaStrip(item, item.media || []);
      if (mediaEl) bodySlot.appendChild(mediaEl);
      const membersEl = renderGroupMembers();
      if (membersEl) bodySlot.appendChild(membersEl);
      const commentsEl = renderGroupCommentsPreview();
      if (commentsEl) bodySlot.appendChild(commentsEl);
    } else if (expanded) {
      mountExpanded();
    } else {
      if (isSetup) {
        const resChips = (item.setupResources || []).map((name) => h("span", { class: "sf-setup-res-chip" }, name));
        if (resChips.length || item.setupChangeCount > 0) {
          bodySlot.appendChild(h("div", { class: "sf-setup-meta" },
            item.setupChangeCount > 0
              ? h("span", { class: "sf-setup-change-cnt" }, t("setupreview.changes_n", { n: item.setupChangeCount }))
              : null,
            ...resChips));
        }
      }
      if (showCardExcerpt) {
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, highlightSearchText(item.excerpt, highlightQuery)));
      } else if (item.kind === "comment" && item.replyKind === "owner_notice"
        && ["accepted", "sent_back", "decided"].includes(item.noticeAction)) {
        const who = item.authorLabel || t("comments.author.user");
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, t(`mb.owner_${item.noticeAction}_by`, { who })));
      }
      if (canExpand) {
        bodySlot.appendChild(h("div", { class: "sf-read-more-row" },
          h("button", {
            class: "sf-read-more-inline",
            type: "button",
            "data-sf-expand": "1",
            onclick: toggleExpand,
          }, t("simple_feed.read_full"), icon("chevron", "xs"))));
      }
      const mediaEl = renderVisualMediaStrip(item, item.media || []);
      if (mediaEl) bodySlot.appendChild(mediaEl);
      mountCollapsedDecisionOptions(bodySlot);
      if (isAutoGroup) {
        const membersEl = renderGroupMembers();
        if (membersEl) bodySlot.appendChild(membersEl);
      }
    }

    const topCollapseBtn = expanded ? h("button", {
      class: "ghost-btn xs sf-collapse-btn sf-collapse-top",
      type: "button",
      "data-sf-collapse-top": "1",
      onclick: toggleExpand,
    }, t("simple_feed.collapse_full"), icon("chevron", "xs")) : null;

    const collapseBtn = expanded ? h("button", {
      class: "ghost-btn sm sf-collapse-btn sf-act-btn is-icon-compact",
      type: "button",
      title: t("simple_feed.collapse_full"),
      "aria-label": t("simple_feed.collapse_full"),
      "data-sf-collapse": "1",
      onclick: toggleExpand,
    }, h("span", { class: "sf-btn-lbl" }, t("simple_feed.collapse_full")), icon("chevron", "xs")) : null;

    const submitterEl = renderSubmitterEl(item);
    const assigneeEl = renderAssigneeEl(item);
    const updatedEl = item.updatedAt
      ? h("span", { class: "sf-card-updated muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt))
      : null;

    const nodeStatusChip = isPlainNode && item.status
      ? h("span", { class: `sf-status-chip is-${String(item.status).toLowerCase()}` }, unitStatusLabel(item.status))
      : null;

    const claimWidget = createClaimChecksCompact(item.claimChecks || item.rawItem?.claim_checks);
    const topMetaRow = h("div", { class: "sf-card-top" },
      h("div", { class: "sf-card-top-left" },
        item.unread ? h("i", { class: "sf-unread-dot" }) : null,
        submitterEl,
        h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}${isSetup ? " is-setup" : ""}`.trim() },
          isSetup ? icon("shield", "xs") : null,
          kindLabel(item)),
        claimWidget?.pill || null,
        nodeStatusChip,
        ...setupLayerBadges(item),
        importanceBadge(item),
        item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
        (isGroup || isAutoGroup) && groupMembers.length > 0 ? h("span", { class: "sf-round-pill" }, t("simple_feed.group_members_n", { n: groupMembers.length })) : null,
        item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
        ...renderTopPill(item, groupMembers)),
      (updatedEl || assigneeEl || topCollapseBtn)
        ? h("div", { class: "sf-card-top-right" },
          updatedEl,
          assigneeEl,
          topCollapseBtn)
        : null);

    const cardUtils = buildCardUtils(item, { compact: false, onOpenModal: canOpenModal ? openModal : null });
    const cardUtilsEl = cardUtils.length ? h("div", { class: "sf-foot-utils" }, ...cardUtils) : null;

    card.append(
      h("div", { class: "sf-card-body" },
        h("div", { class: "sf-card-main" },
          topMetaRow,
          renderAutoApprovalFor(item),
          claimWidget?.detail || null,
          h("h3", { class: "sf-card-title" }, highlightSearchText(displayItemTitle(item), highlightQuery)),
          reviewNoteEl,
          bodySlot)),
      h("div", { class: `sf-card-foot ${expanded ? "is-sticky" : ""}`.trim() },
        composer?.el || null,
        h("div", { class: `sf-card-actions${composer ? "" : " is-right"}` },
          ...buildCardActions(item, card, { compact: false, onOpenModal: canOpenModal ? openModal : null, composer }),
          cardUtilsEl,
          collapseBtn)));
    return card;
  };

  const renderWaterfallCard = (item, { highlightQuery = "" } = {}) => {
    const isSetup = item.targetKind === "setup";
    const isGroup = item.targetKind === "review_group";
    const isAutoGroup = Boolean(!isGroup && item.isAutoGroup && Array.isArray(item.members) && item.members.length > 1);
    const wfMembers = (isGroup || isAutoGroup)
      ? (Array.isArray(item.members) ? item.members : (Array.isArray(item.rawItem?.members) ? item.rawItem.members : []))
      : [];
    const isPlainNode = item.kind === "node";
    const allMedia = item.media || [];
    const visuals = allMedia.filter((m) => m.isImage || m.isVideo);
    const coverList = visuals.length ? visuals : allMedia;
    const cover = coverList[0] || null;
    const quoteSource = foldExcerpt(item.reviewNote, 180) || item.excerpt || displayItemTitle(item);
    const coverEl = cover
      ? renderMediaThumb(item, coverList, cover, 0, Math.max(0, coverList.length - 1), "sf-wf-cover")
      : h("div", { class: `sf-wf-quote ${isSetup ? "sf-cover-amber is-setup" : coverPaletteFor(item.stableKey)}` },
        h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}${isSetup ? " is-setup" : ""}`.trim() },
          isSetup ? icon("shield", "xs") : null,
          kindLabel(item)),
        h("p", { class: "sf-wf-quote-text" }, highlightSearchText(quoteSource, highlightQuery)));

    const submitterEl = renderSubmitterEl(item);
    const assigneeEl = renderAssigneeEl(item);
    const updatedEl = item.updatedAt
      ? h("span", { class: "sf-card-updated muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt))
      : null;

    const wfTop = h("div", { class: "sf-wf-top" },
      h("div", { class: "sf-card-top-left" },
        item.unread ? h("i", { class: "sf-unread-dot" }) : null,
        submitterEl,
        submitterEl && updatedEl ? h("span", { class: "sf-meta-sep muted" }, "·") : null,
        updatedEl),
      h("div", { class: "sf-card-top-right" }, assigneeEl));

    const card = attachFeedCardContextMenu(h("article", {
      class: `sf-wf-card ${item.unread ? "is-unread" : ""} ${isSetup ? "is-setup" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-sf-key": item.stableKey,
      ...(isSetup ? { "data-sf-target": "setup" } : {}),
      "data-unit-ref": item.unitUid || item.reviewGroupId || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    }), item);
    const wfOpenModal = (item.unitUid || (isGroup && (item.reviewGroupId || item.rawItem?.id))) ? (tab) => openCommentsAttachmentsModal(item, { initialTab: tab }) : null;
    const wfComposer = Boolean(item.unitUid) ? buildCardComposer(item, { compact: true }) : null;
    const wfActions = buildCardActions(item, card, {
      compact: true,
      onOpenModal: wfOpenModal,
      composer: wfComposer,
    });
    const wfUtils = buildCardUtils(item, { compact: true, onOpenModal: wfOpenModal });
    const wfUtilsEl = wfUtils.length ? h("div", { class: "sf-foot-utils is-compact" }, ...wfUtils) : null;

    const wfStatusChip = isPlainNode && item.status
      ? h("span", { class: `sf-status-chip is-${String(item.status).toLowerCase()}` }, unitStatusLabel(item.status))
      : null;

    const pCtxWf = targetCtxFor(item);
    const wfMembersEl = wfMembers.length > 1
      ? h("div", { class: "sf-wf-members", onclick: (e) => e.stopPropagation() },
        ...wfMembers.slice(0, 4).map((m) => h("button", {
          type: "button",
          class: "sf-wf-member-chip",
          title: `${m.uid || ""} · ${m.title || ""}`.trim(),
          onclick: async (e) => {
            e.stopPropagation();
            if (!m?.uid) return;
            await pCtxWf.openUnit?.(m.uid, null, { revealPane: true });
          },
        },
        m.uid ? h("code", { class: "sf-uid" }, m.uid) : null,
        h("span", { class: "sf-wf-member-title" }, m.title || m.uid || ""))),
        wfMembers.length > 4
          ? h("span", { class: "sf-wf-member-more muted" }, `+${wfMembers.length - 4}`)
          : null)
      : null;

    const wfClaimWidget = createClaimChecksCompact(item.claimChecks || item.rawItem?.claim_checks, { compact: true });
    const wfBody = h("div", { class: "sf-wf-body" },
      h("div", { class: "sf-card-badges" },
        cover ? h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}${isSetup ? " is-setup" : ""}`.trim() },
          isSetup ? icon("shield", "xs") : null,
          kindLabel(item)) : null,
        wfClaimWidget?.pill || null,
        wfStatusChip,
        ...setupLayerBadges(item),
        importanceBadge(item),
        item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
        wfMembers.length > 1 ? h("span", { class: "sf-round-pill" }, t("simple_feed.group_members_n", { n: wfMembers.length })) : null,
        ...renderTopPill(item, wfMembers)),
      h("h3", { class: "sf-wf-title" }, highlightSearchText(displayItemTitle(item), highlightQuery)),
      renderAutoApprovalFor(item),
      wfClaimWidget?.detail || null,
      wfMembersEl);
    if (item.kind === "decision" && item.unitUid && wfComposer) {
      const wfOptHost = h("div", { class: "sf-decision-options-slot" });
      wfBody.appendChild(wfOptHost);
      const paintWfOpts = (bodyText) => {
        const opts = decisionOptions(bodyText || "");
        if (!opts.length) { wfOptHost.remove(); return; }
        const aaRec = aaTracker.getForItem(item, currentProjectId);
        const btns = [];
        const syncSel = () => {
          const cur = wfComposer.input.value.trim();
          for (const b of btns) {
            const on = cur === b.dataset.sfOptionValue;
            b.classList.toggle("is-selected", on);
            b.setAttribute("aria-pressed", on ? "true" : "false");
          }
        };
        const box = h("div", {
          class: "sf-decision-options is-compact",
          "data-sf-decision-options": "1",
          onclick: (e) => e.stopPropagation(),
        },
          h("div", { class: "sf-decision-options-list" },
            ...opts.slice(0, 4).map((opt) => {
              const b = h("button", {
                class: "sf-decision-opt-btn",
                type: "button",
                "data-sf-option-value": opt,
                "aria-pressed": "false",
                onclick: (e) => {
                  e.stopPropagation();
                  wfComposer.fillText(opt);
                  syncSel();
                },
              },
                h("span", { class: "sf-decision-opt-dot", "aria-hidden": "true" }),
                h("span", { class: "sf-decision-opt-text" }, optionMarkdownNodes(opt)));
              if (aaRec) decorateDecisionOptionButton(b, opt, opts, aaRec);
              btns.push(b);
              return b;
            })));
        wfComposer.input.addEventListener("input", syncSel);
        syncSel();
        wfOptHost.replaceWith(box);
      };
      const cachedWf = unitDetailCache.get(`${item.projectId || currentProjectId}\n${item.unitUid}`);
      const initialWfBody = cachedWf?.body || item.bodyText || "";
      if (decisionOptions(initialWfBody).length) {
        paintWfOpts(initialWfBody);
      } else if (cachedWf) {
        wfOptHost.remove();
      } else {
        fetchFullUnit(item).then((u) => {
          if (wfOptHost.isConnected) paintWfOpts(u?.body || "");
        }).catch(() => { if (wfOptHost.isConnected) wfOptHost.remove(); });
      }
    }
    if (wfComposer?.el) wfBody.append(wfComposer.el);
    wfBody.append(h("div", { class: "sf-wf-actions" }, ...wfActions, wfUtilsEl));
    card.append(wfTop, coverEl, wfBody);
    return card;
  };

  const waterfallColumnCount = () => {
    const width = feedHost.clientWidth || page.clientWidth || (typeof window !== "undefined" ? window.innerWidth : 1024);
    if (width < 340) return 1;
    if (width <= 720) return 2;
    return Math.max(2, Math.min(5, Math.floor((width + 14) / 274)));
  };

  const estimateWaterfallCardHeight = (item) => {
    const hasVisual = (item.media || []).some((m) => m.isImage || m.isVideo);
    const coverH = hasVisual ? 185 : Math.min(130, 56 + Math.ceil((foldExcerpt(item.reviewNote, 180) || item.excerpt || item.title || "").length / 26) * 20);
    const titleH = Math.min(48, Math.max(22, Math.ceil(String(item.title || "").length / 18) * 22));
    return 40 + coverH + titleH + (item.unitUid ? 38 : 0) + 46;
  };

  const stopMasonryObserver = () => {
    if (masonryObserver) {
      masonryObserver.disconnect();
      masonryObserver = null;
    }
  };

  /** True shortest-column masonry (密铺) with responsive column reflow on container resize. */
  const mountWaterfallMasonry = (items, { scrollParent = null, savedScrollTop = null, anchor = null, pinKey = "", prefixEls = [], highlightQuery = "" } = {}) => {
    stopMasonryObserver();
    lastMasonryItems = items;
    const sp = scrollParent || (page.isConnected ? findScrollParent(feedHost) : null);
    const keepTop = savedScrollTop != null ? savedScrollTop : (sp ? sp.scrollTop : null);
    const colCount = waterfallColumnCount();
    lastMasonryCols = colCount;
    const cols = Array.from({ length: colCount }, () => h("div", { class: "sf-wf-col" }));
    const heights = new Array(colCount).fill(0);
    const cards = items.map((item) => ({ item, el: renderWaterfallCard(item, { highlightQuery }) }));
    const usePin = !highlightQuery;
    const colPinKey = `${pinKey || selectedChannel}|${colCount}`;
    const existingColPin = usePin ? pinnedWaterfallCols.get(colPinKey) : null;
    const hasPinnedCols = Boolean(existingColPin && existingColPin.size > 0);
    const nextColPin = hasPinnedCols ? existingColPin : new Map();

    for (const entry of cards) {
      let targetCol = usePin ? nextColPin.get(entry.item.stableKey) : null;
      if (targetCol == null || targetCol < 0 || targetCol >= colCount) {
        targetCol = 0;
        for (let i = 1; i < colCount; i += 1) {
          if (heights[i] < heights[targetCol]) targetCol = i;
        }
        if (usePin) nextColPin.set(entry.item.stableKey, targetCol);
      }
      cols[targetCol].appendChild(entry.el);
      heights[targetCol] += estimateWaterfallCardHeight(entry.item);
    }
    if (usePin && !hasPinnedCols && nextColPin.size) pinnedWaterfallCols.set(colPinKey, nextColPin);

    const wrap = h("div", {
      class: "sf-waterfall is-masonry",
      dataset: { sfMasonryCols: String(colCount) },
    }, ...cols);
    feedHost.replaceChildren(...prefixEls, wrap);
    const anchored = restoreTopCard(sp, anchor, keepTop);

    // Balance pass runs only on initial masonry placement for this column count, never on re-renders
    // after user interaction so cards stay locked in place while reading.
    if (usePin && !hasPinnedCols && colCount > 1 && cards.length > colCount) {
      requestAnimationFrame(() => {
        if (!wrap.isConnected) return;
        const curTop = sp ? sp.scrollTop : null;
        const measured = cards.map((entry) => ({ key: entry.item.stableKey, el: entry.el, h: entry.el.offsetHeight || 200 }));
        const colH = cols.map((c) => c.offsetHeight);
        const spread = Math.max(...colH) - Math.min(...colH);
        if (spread < 120) return;
        const nextH = new Array(colCount).fill(0);
        const buckets = Array.from({ length: colCount }, () => []);
        const balancedPin = new Map();
        for (const m of measured) {
          let shortest = 0;
          for (let i = 1; i < colCount; i += 1) {
            if (nextH[i] < nextH[shortest]) shortest = i;
          }
          buckets[shortest].push(m.el);
          balancedPin.set(m.key, shortest);
          nextH[shortest] += m.h + 14;
        }
        pinnedWaterfallCols.set(colPinKey, balancedPin);
        for (let i = 0; i < colCount; i += 1) cols[i].replaceChildren(...buckets[i]);
        if (sp && curTop != null && Math.abs(sp.scrollTop - curTop) > 1) {
          sp.scrollTop = curTop;
        }
      });
    }

    if (typeof ResizeObserver !== "undefined") {
      let timer = 0;
      masonryObserver = new ResizeObserver(() => {
        if (!page.isConnected || layout !== "waterfall") {
          stopMasonryObserver();
          return;
        }
        clearTimeout(timer);
        timer = setTimeout(() => {
          if (!page.isConnected || layout !== "waterfall") return;
          const nextCols = waterfallColumnCount();
          if (nextCols !== lastMasonryCols && lastMasonryItems.length) {
            const curSp = findScrollParent(feedHost);
            const curTop = curSp ? curSp.scrollTop : 0;
            mountWaterfallMasonry(lastMasonryItems, { scrollParent: curSp, savedScrollTop: curTop, pinKey, prefixEls, highlightQuery });
          }
        }, 120);
      });
      masonryObserver.observe(feedHost);
    }
    return anchored;
  };

  // Returns true when the repaint kept the top card in place (see toggleExpand).
  const renderBody = ({ background = false, keepAnchor = true } = {}) => {
    const scrollParent = page.isConnected ? findScrollParent(feedHost) : null;
    const savedScrollTop = scrollParent ? scrollParent.scrollTop : null;
    // Rows come and go: remember which card led the view and how far it was
    // above the scroller's top, then put that card back after the repaint.
    // On explicit tab / filter / layout switches (keepAnchor: false), keep the
    // single shared scroll position instead of chasing a card from another tab.
    let anchor = null;
    let captured = false;
    const capture = () => {
      if (!captured) {
        captured = true;
        anchor = (keepAnchor && scrollParent) ? captureTopCard(scrollParent) : null;
      }
      return anchor;
    };
    let anchored = false;
    const restoreScroll = () => {
      if (scrollParent && savedScrollTop != null) anchored = restoreTopCard(scrollParent, anchor, savedScrollTop);
      return anchored;
    };
    if (layout === "lines" && renderLinesView) {
      stopMasonryObserver();
      const existingLines = (mountedLinesEl && mountedLinesEl.parentElement === feedHost)
        ? mountedLinesEl
        : feedHost.querySelector(":scope > .needs-panel, :scope > .mb-simple-lines-slot");
      if (existingLines) {
        mountedLinesEl = existingLines;
        applyLinesSearchFilter();
        return false;
      }
      lastRenderedSig = "";
      capture();
      mountedLinesEl = renderLinesView();
      if (mountedLinesEl) {
        feedHost.replaceChildren(mountedLinesEl);
        applyLinesSearchFilter();
      } else {
        clear(feedHost);
      }
      return restoreScroll();
    }
    mountedLinesEl = null;
    const trimmedQuery = String(searchQuery || "").trim();
    const isSearching = Boolean(trimmedQuery);
    if (isSearching && scrollParent) {
      const prevFeedH = feedHost.getBoundingClientRect().height;
      const neededForScroll = Math.max(0, prevFeedH + (savedScrollTop + scrollParent.clientHeight - scrollParent.scrollHeight));
      const viewportFloor = Math.max(240, scrollParent.clientHeight - 160);
      const lockH = Math.ceil(Math.max(searchMinHeight, neededForScroll, Math.min(prevFeedH, viewportFloor)));
      if (lockH > 0) {
        searchMinHeight = lockH;
        feedHost.style.minHeight = `${lockH}px`;
      }
    } else if (!isSearching && searchMinHeight > 0) {
      searchMinHeight = 0;
      feedHost.style.minHeight = "";
    }
    const pinKey = selectedChannel === "comment" ? `comment:${selectedCommentSub}` : selectedChannel;
    if (!isSearching && (selectedChannel === "bookmarks" || selectedChannel === "history")) {
      stopMasonryObserver();
      lastRenderedSig = `util:${selectedChannel}`;
      const ctrl = selectedChannel === "bookmarks" ? bookmarksPanel : historyPanel;
      if (feedHost.firstElementChild !== ctrl.element) feedHost.replaceChildren(ctrl.element);
      ctrl.ensureLoaded();
      return restoreScroll();
    }
    let filtered;
    if (isSearching) {
      // All-nodes search: merge actionable feed items with local S.units + remote /api/units hits,
      // ignoring channel/branch/assignee/commentSub filters and ranking by composite relevance + activity.
      let searchPool = mergeFeedWithAllNodes(allItems, getLocalUnitNodes());
      if (remoteSearchResults.length && remoteSearchQuery === trimmedQuery) {
        searchPool = mergeFeedWithAllNodes(searchPool, remoteSearchResults);
      }
      filtered = filterSearchAllNodes(searchPool, {
        projectIds: projectScoped && currentProjectId ? new Set([currentProjectId]) : null,
        query: trimmedQuery,
      });
    } else {
      const rawFiltered = filterFeedItems(allItems, {
        projectIds: selectedProjects, channel: selectedChannel, commentSub: selectedCommentSub,
        branch: selectedBranch, assignee: selectedAssignee, query: "",
      });
      filtered = stabilizeChannelOrder(pinKey, rawFiltered);
    }
    lastFilteredItems = filtered;
    const sig = buildBodySig(filtered);
    // Skip redundant DOM teardown on background refreshes (e.g. 30s poll or NEEDS_CHANGED)
    // so expanded reading cards & quick-comment inputs never jump or lose focus.
    if (background && sig === lastRenderedSig && feedHost.childElementCount > 0) return false;
    // Also skip background DOM teardown while user is actively typing inside a card.
    if (background && feedHost.contains(document.activeElement)
        && document.activeElement?.closest?.(".sf-quick-comment, .sf-reply-box")) return false;
    lastRenderedSig = sig;
    capture();
    stopMasonryObserver();

    if (isSearching) {
      const prefixEls = [];
      if (aiSearchEnabled && aiStarted && aiSearchQuery === trimmedQuery) {
        renderAiCard();
        prefixEls.push(aiCardHost);
      }
      const bannerText = remoteSearching
        ? (filtered.length > 0
          ? t("simple_feed.search.all_nodes_loading_partial", { n: filtered.length })
          : t("simple_feed.search.all_nodes_loading"))
        : t("simple_feed.search.all_nodes_banner", { n: filtered.length });
      prefixEls.push(h("div", { class: "sf-search-banner", "data-sf-search-banner": "1", role: "status" },
        h("span", { class: "sf-search-banner-text" },
          remoteSearching ? icon("refresh", "xs") : icon("search", "xs"),
          h("span", null, bannerText))));

      if (!filtered.length) {
        feedHost.replaceChildren(...prefixEls, h("div", { class: "sf-empty" },
          icon(remoteSearching ? "refresh" : "search", "md"),
          h("b", null, remoteSearching ? t("simple_feed.search.all_nodes_loading") : t("simple_feed.search.empty_title")),
          !remoteSearching ? h("p", { class: "muted" }, t("simple_feed.search.empty_hint")) : null));
        return restoreScroll();
      }
      if (layout === "waterfall") {
        const res = mountWaterfallMasonry(filtered, { scrollParent, savedScrollTop, anchor, pinKey, prefixEls, highlightQuery: trimmedQuery });
        hydrateVisibleCards(filtered); return res;
      }
      feedHost.replaceChildren(...prefixEls, h("div", { class: "sf-reading-list" }, ...filtered.map((item) => renderReadingCard(item, { highlightQuery: trimmedQuery }))));
      hydrateVisibleCards(filtered); return restoreScroll();
    }

    if (!filtered.length) {
      feedHost.replaceChildren(h("div", { class: "sf-empty" },
        icon(loading ? "refresh" : "check", "md"),
        h("b", null, loading ? t("simple_feed.loading") : t("simple_feed.empty_title")),
        h("p", { class: "muted" }, t("simple_feed.empty_hint"))));
      return restoreScroll();
    }
    if (selectedChannel === "hot" && layout === "reading") {
      feedHost.replaceChildren(h("div", { class: "sf-hot-list" }, ...filtered.map(renderHotRow)));
      hydrateVisibleCards(filtered); return restoreScroll();
    }
    if (layout === "waterfall") {
      const res = mountWaterfallMasonry(filtered, { scrollParent, savedScrollTop, anchor, pinKey });
      hydrateVisibleCards(filtered); return res;
    }
    feedHost.replaceChildren(h("div", { class: "sf-reading-list" }, ...filtered.map((item) => renderReadingCard(item))));
    hydrateVisibleCards(filtered); return restoreScroll();
  };

  let stickyObserver = null;
  let stickyObservedOffset = -1;
  let stickyObservedRoot = undefined;

  const findStickyScrollRoot = (el) => {
    let node = el?.parentElement;
    while (node && node !== document.body && node !== document.documentElement) {
      const ov = typeof getComputedStyle === "function" ? getComputedStyle(node).overflowY : "";
      if (ov === "auto" || ov === "scroll" || ov === "overlay") return node;
      node = node.parentElement;
    }
    return null;
  };

  const stopStickyObserver = () => {
    if (stickyObserver) {
      stickyObserver.disconnect();
      stickyObserver = null;
    }
    stickyObservedOffset = -1;
    stickyObservedRoot = undefined;
  };

  let stickyResizeBound = false;
  let stickyHashBound = false;
  const teardownSticky = () => {
    stopStickyObserver(); tabsFadeRo?.disconnect();
    teardownSearch();
    if (typeof window !== "undefined") {
      if (stickyResizeBound) {
        window.removeEventListener("resize", onStickyResize);
        stickyResizeBound = false;
      }
      if (stickyHashBound) {
        window.removeEventListener("hashchange", onStickyHashChange);
        stickyHashBound = false;
      }
    }
  };
  const ensureStickyListeners = () => {
    if (typeof window === "undefined") return;
    if (!stickyResizeBound) {
      window.addEventListener("resize", onStickyResize);
      stickyResizeBound = true;
    }
    if (!stickyHashBound) {
      window.addEventListener("hashchange", onStickyHashChange);
      stickyHashBound = true;
    }
  };

  const syncStickyObserver = () => {
    if (!page.isConnected) {
      teardownSticky();
      stickyHead.classList.remove("is-stuck");
      return;
    }
    if (!isStickyLayout()) {
      stopStickyObserver();
      stickyHead.classList.remove("is-stuck");
      return;
    }
    ensureStickyListeners();
    if (typeof IntersectionObserver !== "function") return;
    const root = findStickyScrollRoot(feedRegion);
    const computedTop = typeof getComputedStyle === "function" ? parseFloat(getComputedStyle(stickyHead).top) : 0;
    const offsetPx = Number.isFinite(computedTop) ? Math.max(0, Math.round(computedTop)) : 0;
    if (stickyObserver && stickyObservedOffset === offsetPx && stickyObservedRoot === root) return;
    stopStickyObserver();
    stickyObservedOffset = offsetPx;
    stickyObservedRoot = root;
    stickyObserver = new IntersectionObserver((entries) => {
      if (!page.isConnected) {
        teardownSticky();
        return;
      }
      if (!isStickyLayout()) {
        stickyHead.classList.remove("is-stuck");
        return;
      }
      const entry = entries[entries.length - 1];
      if (!entry) return;
      const rootTop = entry.rootBounds ? entry.rootBounds.top : offsetPx;
      const stuck = !entry.isIntersecting && entry.boundingClientRect.top <= rootTop + 1;
      stickyHead.classList.toggle("is-stuck", stuck);
    }, {
      root,
      rootMargin: `-${offsetPx + 1}px 0px 0px 0px`,
      threshold: [0, 1],
    });
    stickyObserver.observe(stickySentinel);
  };

  const renderAll = ({ background = false } = {}) => {
    renderStatus();
    renderProjects();
    renderChannels();
    renderBody({ background });
    syncStickyObserver(); syncTabsFade();
  };

  const parseBoardDataToItems = (data) => {
    const unitLookup = new Map((S.units || []).map((u) => [u.uid || u.id, u]));
    const needsLookup = buildNeedsLookup();
    let rawParsed = parseBoardFeed(data, { currentProjectId, unitLookup, needsLookup, viewerUser: isLocal ? "" : (S.session?.user || "") })
      .filter(keepFeedItem);
    if (Array.isArray(externalSelectedProjects)) {
      const allowed = new Set(externalSelectedProjects);
      rawParsed = rawParsed.filter((it) => allowed.has(it.projectId));
    }
    if (externalOnlyUnread) {
      rawParsed = rawParsed.filter((it) => Boolean(it.unread));
    }
    const parsed = projectScoped
      ? rawParsed.filter((it) => !it.projectId || it.projectId === currentProjectId)
      : rawParsed;
    for (const it of parsed) {
      if (!it?.unitUid) continue;
      const cached = unitDetailCache.get(`${it.projectId || currentProjectId}\n${it.unitUid}`);
      if (cached) syncItemFromFullUnit(it, cached, { syncDom: false });
    }
    return parsed;
  };

  const applyBoardData = (data) => {
    const parsed = parseBoardDataToItems(data);
    if (parsed.length || externalBoard) {
      for (const it of parsed) {
        if (it?.byAssistant) it.authorLabel = t("needs.replies.assistant"); if (it?.stableKey && it.authorLabel) {
          authorByKey.set(it.stableKey, {
            authorLabel: it.authorLabel, authorUser: it.authorUser || "",
            authorIsAgent: Boolean(it.authorIsAgent), authorSessionId: it.authorSessionId || "",
          });
        }
      }
      allItems = parsed;
      projectOptions = projectScoped || externalBoard ? [] : extractProjectOptions(data, parsed);
    } else {
      buildFallback();
      if (projectScoped) projectOptions = [];
    }
  };

  // In cross-project My Board, lazily hydrate other projects' needs_you media previews.
  const hydrateCrossProjectMedia = async (data) => {
    if (projectScoped || isLocal || !Array.isArray(data?.projects)) return;
    const pids = data.projects
      .map((p) => p?.id)
      .filter((pid) => pid && pid !== currentProjectId && !crossHydratedProjects.has(pid))
      .slice(0, 20);
    if (!pids.length) return;
    let changed = false;
    await Promise.all(pids.map(async (pid) => {
      crossHydratedProjects.add(pid);
      try {
        const res = await projectApi(pid).project();
        for (const n of res?.needs_you || []) {
          const u = n?.uid || n?.unit_uid || n?.id;
          if (!u) continue;
          crossNeedsCache.set(`${pid}\n${u}`, n);
          changed = true;
        }
      } catch { /* ignore inaccessible project */ }
    }));
    if (changed && page.isConnected && lastBoardData) {
      applyBoardData(lastBoardData);
      renderAll({ background: true });
    }
  };

  const loadFeed = async (fresh = false) => {
    remoteSync?.clearPending();
    if (fresh) {
      userInteracted = false;
      viewState.userInteracted = false;
      clearPinnedOrders();
      unitDetailCache.clear();
    }
    if (isLocal || typeof api?.meBoard !== "function") {
      await refreshLocalSetupState();
      if (!page.isConnected) return;
      buildFallback();
      pinAllChannelsIfNeeded(allItems);
      renderAll();
      refreshAutoApprovalRecords();
      return;
    }
    loading = true;
    try {
      const data = await api.meBoard(projectScoped ? { project: currentProjectId, fresh } : { fresh });
      if (!page.isConnected) return;
      if (!hasLoadedBoard) {
        markBoardLoaded();
        if (!userInteracted) clearPinnedOrders();
      }
      lastBoardData = data;
      applyBoardData(data);
      pinAllChannelsIfNeeded(allItems);
      hydrateCrossProjectMedia(data);
    } catch {
      await refreshLocalSetupState();
      if (!page.isConnected) return;
      buildFallback();
      pinAllChannelsIfNeeded(allItems);
      if (projectScoped) projectOptions = [];
    } finally {
      loading = false;
      if (page.isConnected) renderAll({ background: !fresh });
      refreshAutoApprovalRecords();
    }
  };

  const isReadingOrWaterfall = () => (layout === "reading" || layout === "waterfall")
    && feedHost.childElementCount > 0
    && !feedHost.querySelector(":scope > .sf-empty");

  // A live update from elsewhere: leave reading/waterfall feeds and their scroll
  // completely untouched when the project updates in the background; manual
  // Sync now (manual=true) or non-feed layouts (lines) reload in place.
  const reloadInPlace = ({ manual = false } = {}) => {
    if (!manual && isReadingOrWaterfall()) return Promise.resolve();
    if (isLocal || typeof api?.meBoard !== "function") {
      return refreshLocalSetupState().then(() => {
        if (!page.isConnected) return;
        buildFallback();
        pinAllChannelsIfNeeded(allItems);
        renderAll({ background: !manual });
      });
    }
    return loadFeed(Boolean(manual));
  };

  remoteSync = createFeedRemoteSyncController({
    page, feedHost, syncBanner, syncPillBtn, findScrollParent,
    getAllItems: () => allItems,
    getFilterArgs: () => ({
      projectIds: selectedProjects, channel: selectedChannel, commentSub: selectedCommentSub,
      branch: selectedBranch, assignee: selectedAssignee, query: "",
    }),
    hasOpenPopover: () => openToolPop,
    getSearchQuery: () => searchQuery,
    parseBoardDataToItems,
    renderChannels,
    commitBoardData: (nextBoard, { clearPinned, hydrate }) => {
      lastBoardData = nextBoard;
      applyBoardData(nextBoard);
      if (clearPinned) clearPinnedOrders();
      pinAllChannelsIfNeeded(allItems);
      if (hydrate) hydrateCrossProjectMedia(nextBoard);
    },
    renderAll,
    loadFeed,
    fetchBoard: () => (isLocal || typeof api?.meBoard !== "function"
      ? null
      : api.meBoard(projectScoped ? { project: currentProjectId, fresh: true } : { fresh: true })),
    t,
  });
  const notifyRemoteUpdate = (opts) => remoteSync.notify(opts);

  // Keep feed live when actions complete in dialogs or the Property Inspector.
  // Background NEEDS_CHANGED updates (refreshAssigned/refreshReplies/agentQuestions)
  // never force-reposition reading/waterfall scroll; instead they refresh channel
  // badges and auto-apply only at top (or show the refresh pill while scrolled).
  // When embedded inside MyBoard (`externalBoard`), board-ui.js owns NEEDS_CHANGED sync.
  const onNeedsChanged = (event) => {
    if (!page.isConnected) {
      document.removeEventListener(NEEDS_CHANGED, onNeedsChanged);
      teardownSticky();
      return;
    }
    historyPanel.invalidate();
    if (externalBoard) return;
    if (event?.detail?.remote && isReadingOrWaterfall()) {
      notifyRemoteUpdate();
      return;
    }
    loadFeed(false);
  };
  document.addEventListener(NEEDS_CHANGED, onNeedsChanged);

  const onSessionPrefsChanged = () => {
    if (!page.isConnected) {
      window.removeEventListener("ark:session-prefs-changed", onSessionPrefsChanged);
      teardownSticky();
      return;
    }
    if (!externalBoard) loadFeed(true);
  };
  window.addEventListener("ark:session-prefs-changed", onSessionPrefsChanged);

  // Close open branch/assignee filter popovers on outside click or Escape.
  const onDocPointerDown = (ev) => {
    if (!page.isConnected) {
      document.removeEventListener("pointerdown", onDocPointerDown);
      document.removeEventListener("keydown", onDocKeyDown, true);
      teardownSticky();
      return;
    }
    if (!openToolPop) return;
    if (ev.target?.closest?.(".sf-filter-dd")) return;
    openToolPop = "";
    renderChannels();
  };
  const onDocKeyDown = (ev) => {
    if (!page.isConnected) {
      document.removeEventListener("pointerdown", onDocPointerDown);
      document.removeEventListener("keydown", onDocKeyDown, true);
      teardownSticky();
      return;
    }
    if (ev.key !== "Escape" || !openToolPop) return;
    ev.stopPropagation();
    openToolPop = "";
    renderChannels();
  };
  const onBookmarksChanged = () => {
    if (!page.isConnected) { window.removeEventListener("ark:bookmarks-changed", onBookmarksChanged); return; }
    if (selectedChannel === "bookmarks") bookmarksPanel.refresh({ silent: true });
    renderChannels();
  };
  window.addEventListener("ark:bookmarks-changed", onBookmarksChanged);
  document.addEventListener("pointerdown", onDocPointerDown);
  document.addEventListener("keydown", onDocKeyDown, true);

  function onStickyResize() {
    if (!page.isConnected) {
      teardownSticky();
      return;
    }
    syncStickyObserver(); syncTabsFade();
  }
  function onStickyHashChange() {
    queueMicrotask(() => {
      if (!page.isConnected) teardownSticky();
    });
  }
  ensureStickyListeners();

  syncTopBarHost();
  const feedShell = h("section", { class: "sf-feed-shell", dataset: { homeBlock: "feed" } }, feedRegion);
  page.append(feedShell);
  queueMicrotask(() => { if (page.isConnected) syncStickyObserver(); });
  page.reload = loadFeed;
  page.isReadingOrWaterfall = isReadingOrWaterfall;
  page.notifyRemoteUpdate = notifyRemoteUpdate;
  page.syncExternalBoard = ({ data = null, selectedProjects: extProjects = null, onlyUnread = false, fresh = false, remote = false, needsByProject = null } = {}) => {
    if (remote && !fresh && isReadingOrWaterfall()) {
      // Background project update while user is browsing reading/waterfall:
      // keep scrolled cards untouched while updating channel badges / refresh pill
      // (and auto-applying only when resting at scroll top).
      if (data) remoteSync.applyBoardUpdate(data);
      return;
    }
    remoteSync.clearPending();
    if (fresh) {
      userInteracted = false;
      viewState.userInteracted = false;
      clearPinnedOrders();
      unitDetailCache.clear();
    }
    externalSelectedProjects = Array.isArray(extProjects) ? extProjects : null;
    externalOnlyUnread = Boolean(onlyUnread);
    if (needsByProject instanceof Map) {
      for (const [pid, items] of needsByProject) {
        if (!pid || !Array.isArray(items)) continue;
        crossHydratedProjects.add(pid);
        for (const n of items) {
          const u = n?.uid || n?.unit_uid || n?.id;
          if (!u) continue;
          crossNeedsCache.set(`${pid}\n${u}`, n);
        }
      }
    }
    if (data) {
      if (!hasLoadedBoard) {
        markBoardLoaded();
        if (!userInteracted) clearPinnedOrders();
      }
      lastBoardData = data;
      applyBoardData(data);
      pinAllChannelsIfNeeded(allItems);
      // When board-ui.js already supplies needsByProject, avoid firing a duplicate wave of project fetches.
      if (!(needsByProject instanceof Map)) hydrateCrossProjectMedia(data);
    }
    renderAll({ background: !fresh });
  };
  page.refreshInPlace = reloadInPlace;
  page.focusChannel = (kind) => {
    if (layout === "lines") return false;
    const map = { approval: "approval", acceptance: "acceptance", decision: "decision", replies: "comment", assigned: "assigned", bookmarks: "bookmarks", history: "history" };
    const targetCh = map[kind];
    if (!targetCh) return false;
    selectedChannel = targetCh;
    renderChannels();
    renderBody();
    feedShell.scrollIntoView?.({ block: "start", behavior: "smooth" });
    return true;
  };
  if (!externalBoard) {
    buildFallback();
    if (projectScoped) projectOptions = [];
  }
  renderAll();
  // Home's feed answers a remote change in place (app.js); the boards across
  // projects are reloaded by board-ui.js instead.
  if (!externalBoard) liveFeeds.add({ page, refreshInPlace: reloadInPlace, notifyRemoteUpdate, isReadingOrWaterfall, teardownSticky });
  if (!externalBoard) loadFeed(false);
  return page;
}
