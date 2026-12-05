// Desktop Simple Mode Feed ("首页" for current project, "总看板" for all projects):
// Combines Zhihu-style Reading Feed (with inline "阅读全文/收起" + floating Comments/Attachments
// modal + visual media strip), Hot List, and Xiaohongshu Multi-Column Waterfall,
// with full NeedsYou interactive actions and Property Inspector Drawer via ctx.openUnit.
import { h, clear, relativeTime, fmtDateTime, richText, typesetMath } from "../dom.js";
import { t } from "../i18n.js";
import { icon } from "../icons.js";
import { api, apiFor, projectApi, projectRequest, authenticatedUrl } from "../api.js";
import { toast } from "../components.js";
import { displayName, userAvatar } from "../users.js";
import { assigneeChip } from "../assignee.js";
import { keepDraft, dropDraft } from "../drafts.js";
import { attachImagePaste } from "../image-paste.js";
import { openMediaLightbox } from "../image-viewer.js";
import { attachImageContextMenu } from "../image-copy.js";
import { attachVideoPreview } from "../video-preview.js";
import { openConversation } from "../agent-messages.js";
import { revealComment } from "../comment-reveal.js";
import { replyPayload } from "../comments-model.js";
import { commentsSection } from "../comments.js";
import { mediaKinds } from "../node-model.js";
import { reviewAcceptLabelKey, reviewAcceptStatus, reviewSendBackStatus, reviewAcceptedToastKey } from "../review-model.js";
import { createMarkerStarButton } from "../marker-actions.js";
import {
  NEEDS_CHANGED,
  acceptUnit,
  sendBackUnit,
  decideUnit,
  commentUnit,
  reviewGroupDialog,
  reviewGroupComment,
  revealAnchor,
  markOpened,
  setOpened,
  needsNewKeys,
  refreshNeeds,
  stripWheel,
  noteBlock,
} from "../needs-ui.js";
import { cardKeys } from "../needs-model.js";
import { projectCtx } from "../board-ui.js";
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
  parseBoardFeed,
  parseProjectFallbackFeed,
  extractProjectOptions,
  extractBranchOptions,
  extractBranchTree,
  extractAssigneeOptions,
  extractMediaRefs,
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
  hotHeatValue,
  isCriticalImportance,
  isHighImportance,
} from "../simple-feed-model.js";

const KIND_TONE = {
  decision: "warn",
  approval: "warn",
  acceptance: "info",
  delivery: "info",
  comment: "violet",
  assigned: "teal",
  session: "ok",
  other: "",
};

const MODAL_SORT_STORAGE_KEY = "ark.simpleFeed.modalSort.v1";

function loadModalSort() {
  try {
    return localStorage.getItem(MODAL_SORT_STORAGE_KEY) === "latest" ? "latest" : "default";
  } catch {
    return "default";
  }
}

function saveModalSort(mode) {
  const next = mode === "latest" ? "latest" : "default";
  try { localStorage.setItem(MODAL_SORT_STORAGE_KEY, next); } catch { /* ignore */ }
  return next;
}

const COVER_PALETTES = [
  "sf-cover-blue",
  "sf-cover-teal",
  "sf-cover-violet",
  "sf-cover-amber",
];

function coverPaletteFor(key) {
  let hash = 0;
  for (let i = 0; i < key.length; i += 1) hash = ((hash << 5) - hash + key.charCodeAt(i)) | 0;
  return COVER_PALETTES[Math.abs(hash) % COVER_PALETTES.length];
}

function kindLabel(item) {
  if (item.targetKind === "review_group") {
    if (item.reviewKind === "approval") return t("review_req.group_approval");
    if (item.reviewKind === "acceptance") return t("review_req.group_acceptance");
    return t("review_req.group");
  }
  if (item.kind === "comment") {
    if (item.replyKind === "mention") return t("simple_feed.kind.mention");
    if (item.replyKind === "agent_reply" || item.replyKind === "question" || item.replyKind === "waiting") {
      return t("simple_feed.kind.waiting_answer");
    }
    return t("simple_feed.kind.comment");
  }
  if (item.kind === "session" && String(item.status || "").toLowerCase() === "waiting") {
    return t("simple_feed.kind.waiting_answer");
  }
  return t(`simple_feed.kind.${item.kind || "other"}`);
}

function channelLabel(ch) {
  return t(`simple_feed.tab.${ch}`);
}

function fileExtLabel(mediaRef) {
  return fileExtensionInfo(mediaRef).label;
}

function createFilePreviewTile(mediaRef, cls = "sf-thumb-file") {
  const info = fileExtensionInfo(mediaRef);
  return h("div", { class: `${cls} is-ext-${info.kind}`, "data-file-ext": info.label },
    h("span", { class: "sf-file-ext-badge" }, info.label));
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

  const page = h("div", {
    class: (externalBoard || embedded) ? "sf-page sf-embedded" : "page home-page ov-page sf-page",
    "data-simple-home": "1",
    "data-simple-scope": projectScoped ? "project" : "all",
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
  const layoutOpts = { storageKey: layoutStorageKey, defaultLayout };
  let layout = loadSimpleFeedLayout(undefined, layoutOpts);
  if (!renderLinesView && layout === "lines") layout = "reading";
  onLayoutChange?.(layout);
  let mountedLinesEl = null;
  let searchQuery = "";
  const selectedProjects = new Set();
  let allItems = [];
  let projectOptions = [];
  let loading = false;
  let lastBoardData = null;

  // Zhihu-style inline expand state (preserved across filter toggles).
  const expandedKeys = new Set();
  const unitDetailCache = new Map(); // `${projectId}\n${unitUid}` -> unit object
  const crossNeedsCache = new Map(); // `${projectId}\n${uid}` -> needs_you record
  const crossHydratedProjects = new Set();
  // Pin displayed order per channel and waterfall column assignments for the entire
  // page visit so clicking unread cards or switching views/tabs never re-orders items.
  // Order only resets on explicit refresh (`fresh`) or re-entering the page.
  const pinnedOrderByChannel = new Map(); // channel -> Map<stableKey, rankIndex>
  const pinnedWaterfallCols = new Map(); // `${pinKey}|${colCount}` -> Map<stableKey, colIdx>
  // Comment-channel items clicked in this view: unread badge clears immediately, and the
  // item is pruned on the next refresh or channel/subtab/layout/project switch.
  const readCommentKeys = new Set();
  let hasLoadedBoard = false;
  let userInteracted = false;
  let lastRenderedSig = "";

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

  const fetchFullUnit = async (item) => {
    if (!item?.unitUid) return null;
    const key = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    if (unitDetailCache.has(key)) return unitDetailCache.get(key);
    const pCtx = targetCtxFor(item);
    const res = await apiFor(pCtx).unit(item.unitUid);
    const unit = res?.unit || null;
    if (unit) {
      unitDetailCache.set(key, unit);
      // Also hydrate card media & comment count from full unit
      const richMedia = extractMediaRefs(unit, unit.body || "", unit.review_note || "", {
        projectId: item.projectId,
        currentProjectId,
      });
      if (richMedia.length > (item.media?.length || 0)) item.media = richMedia;
      if (Array.isArray(unit.comments)) item.commentCount = Math.max(item.commentCount || 0, unit.comments.length);
    }
    return unit;
  };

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
    }).filter(keepFeedItem);
    if (freshKeys) {
      for (const it of fallback) {
        if (!it.unread && it.unitUid && freshKeys.has(it.unitUid)) it.unread = true;
      }
    }
    allItems = fallback;
    projectOptions = projectScoped ? [] : extractProjectOptions(null, fallback);
  };

  const applyLinesSearchFilter = () => {
    if (!mountedLinesEl || !mountedLinesEl.isConnected) return;
    const needle = String(searchQuery || "").trim().toLowerCase();
    const rows = mountedLinesEl.querySelectorAll(".needs-row, .needs-card, .hc-row, .mb-card, .needs-entry");
    for (const row of rows) {
      if (!needle) {
        row.hidden = false;
        continue;
      }
      const text = `${row.dataset?.unitRef || ""} ${row.textContent || ""}`;
      row.hidden = !(text.toLowerCase().includes(needle) || fuzzyTextScore(text, needle) >= 0.42);
    }
    const groups = [...mountedLinesEl.querySelectorAll(".line-tree-node, .needs-group, .hc-group")].reverse();
    for (const group of groups) {
      if (!needle) {
        group.hidden = false;
        continue;
      }
      const groupRows = group.querySelectorAll(".needs-row, .needs-card, .hc-row, .mb-card, .needs-entry");
      if (!groupRows.length) continue;
      const anyVisible = [...groupRows].some((r) => !r.hidden);
      group.hidden = !anyVisible;
    }
  };

  // Persistent top search & quick-action bar so live typing never loses focus
  const searchPlaceholder = projectScoped
    ? t("simple_feed.search_placeholder_project")
    : t("simple_feed.search_placeholder");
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
      renderChannels();
      renderBody();
    },
  });
  const clearBtn = h("button", {
    class: "sf-search-clear",
    type: "button",
    hidden: true,
    title: t("action.clear"),
    onclick: () => {
      searchQuery = "";
      searchInput.value = "";
      clearBtn.hidden = true;
      searchInput.focus();
      if (layout === "lines" && renderLinesView) {
        applyLinesSearchFilter();
        return;
      }
      renderChannels();
      renderBody();
    },
  }, icon("x", "xs"));

  const statusPill = h("span", { class: "sf-status-pill" });
  const layoutToggle = h("div", { class: "sf-layout-toggle", role: "group", "aria-label": t("simple_feed.layout_aria") });

  const searchBox = h("div", { class: "sf-search-box" },
    icon("search", "sm"),
    searchInput,
    clearBtn);

  const topBar = h("div", { class: "sf-topbar" },
    searchBox,
    h("div", { class: "sf-top-actions" },
      statusPill,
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
  channelBar.append(channelTabs, channelTools);
  const commentSubBar = h("div", { class: "sf-comment-subbar", role: "tablist", hidden: true, "data-sf-comment-subs": "1" });

  const feedHost = h("div", { class: "sf-body", "data-sf-body": "1" });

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
      apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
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

  const seenKeysForFeedItem = (item) => {
    if (!item) return [];
    if (item.targetKind === "review_group") {
      const keys = cardKeys(item.rawItem || { kind: "review_group", id: item.reviewGroupId, members: item.members || [] });
      if (keys.length) return keys;
      return item.reviewGroupId ? [item.reviewGroupId] : [];
    }
    if (item.kind === "comment") return item.replyKey ? [item.replyKey] : [];
    if (item.kind === "assigned") return item.assignedKey ? [item.assignedKey] : (item.unitUid ? [`a:${item.unitUid}`] : []);
    return item.unitUid ? [item.unitUid] : [];
  };

  const toggleFeedItemRead = async (item, markRead) => {
    const keys = seenKeysForFeedItem(item);
    if (!keys.length) return;
    userInteracted = true;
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
        await apiFor(pCtx).markNeedsSeen(markRead ? { items: keys, opened: keys } : { unopened: keys });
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
    if (keys.length) {
      card.menuExtras = () => [item.unread
        ? { id: "needs-read", label: t("needs.mark_read"), icon: "check", onClick: () => toggleFeedItemRead(item, true) }
        : { id: "needs-unread", label: t("needs.mark_unread"), icon: "eye", onClick: () => toggleFeedItemRead(item, false) }];
    }
    return card;
  };

  const dropItemLocal = (item) => {
    allItems = allItems.filter((x) => x.stableKey !== item.stableKey);
    renderAll();
  };

  const openLightbox = (item, mediaList, index = 0) => {
    if (!mediaList?.length) return;
    const lbItems = mediaList.map((m) => ({
      ...m,
      kind: m.isVideo ? "video" : m.isImage ? "image" : m.isAudio ? "audio" : "file",
      is_image: Boolean(m.isImage),
      raw_url: m.raw_url || m.url,
      caption: m.caption || item.title || item.uid || "",
    }));
    const srcOf = (m) => authenticatedUrl(m.raw_url || m.url || "", { project: item.projectId || "" });
    openMediaLightbox({
      items: lbItems,
      index,
      title: item.title || item.uid || "",
      srcOf,
      onOpen: (m) => {
        const src = srcOf(m);
        if (src) window.open(src, "_blank", "noopener");
      },
    });
  };

  const markReplyRead = async (item, { silent = false } = {}) => {
    const pCtx = targetCtxFor(item);
    const key = item.replyKey;
    dropItemLocal(item);
    if (!key) return;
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

  /** Opens the right-side Property Inspector (same logic as NeedsYou), comment, or session. */
  const openItem = async (item) => {
    if (!item) return;
    userInteracted = true;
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
      if (item.projectId && item.projectId !== currentProjectId && ctx.switchProject) {
        await ctx.switchProject({ id: item.projectId, name: item.projectName }, {
          targetHash: "#/execute/sessions",
          afterOpen: () => ctx.openAgentSession?.(item.sessionId),
        });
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
      if (item.projectId === currentProjectId) {
        markOpened(ctx, [item.unitUid]);
      } else {
        apiFor(pCtx).markNeedsSeen({ items: [item.unitUid], opened: [item.unitUid] }).catch(() => {});
      }
      const firstHeading = (item.reviewAnchors || []).find(
        (a) => a && a.ok !== false && a.kind === "heading" && (!a.unit || a.unit === item.unitUid),
      );
      if (firstHeading) {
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
      const replyObj = { ...(item.rawItem || {}), id: item.replyId, kind: item.replyKind, uid: item.unitUid };
      const payload = replyPayload(replyObj, area.value);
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
        } else if (item.unitUid) {
          await apiFor(pCtx).addComment(item.unitUid, payload);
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
      if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); e.stopPropagation(); submit(); }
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
      const btns = feedHost.querySelectorAll(`[data-sf-action="toggle-marker"][data-marker-uid="${CSS.escape(item.unitUid)}"]`);
      for (const b of btns) b.syncTags?.(clean);
    }
  };

  const updateCardAttachButton = (item, cnt) => {
    if (!feedHost.isConnected || !item?.uid) return;
    const cards = feedHost.querySelectorAll(`[data-sf-uid="${CSS.escape(item.uid)}"]`);
    const nextTitle = cnt > 0 ? t("simple_feed.attachments_n", { n: cnt }) : t("simple_feed.modal.tab_attachments");
    for (const cardEl of cards) {
      const btn = cardEl.querySelector('[data-sf-action="open-attachments"]');
      if (!btn) continue;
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

  /** Builds APK-style right-side utility icons: comment bubble, star marker, attachment clip. */
  const buildCardUtils = (item, { compact = false, onOpenModal = null } = {}) => {
    if (!item?.unitUid) return [];
    const pCtx = targetCtxFor(item);
    const icoSize = compact ? "xs" : "sm";
    const commentCnt = Number(item.commentCount) || 0;
    const commentTitle = commentCnt > 0 ? t("simple_feed.comments_n", { n: commentCnt }) : t("simple_feed.modal.tab_comments");
    const mediaCnt = (item.media || []).length;
    const attachTitle = mediaCnt > 0 ? t("simple_feed.attachments_n", { n: mediaCnt }) : t("simple_feed.modal.tab_attachments");
    const commentBtn = h("button", {
      type: "button",
      class: `sf-util-btn${compact ? " is-compact" : ""}${commentCnt > 0 ? "" : " is-empty"}`,
      dataset: { sfAction: "open-comments" },
      title: commentTitle,
      "aria-label": commentTitle,
      onclick: (e) => {
        e.stopPropagation();
        if (isCommentChannelItem(item)) markCommentCardRead(item);
        if (onOpenModal) onOpenModal("comments");
        else commentUnit(pCtx, rawUnitFor(item));
      },
    }, icon("message", icoSize), commentCnt > 0 ? h("span", { class: "sf-util-cnt" }, String(commentCnt)) : null);

    const starBtn = createMarkerStarButton({
      ctx: pCtx,
      unitUid: item.unitUid,
      initialTags: item.tags || [],
      resolveTags: async () => (await fetchFullUnit(item))?.tags || null,
      onTagsUpdated: (nextTags) => syncCardTags(item, nextTags),
      className: `sf-util-btn sf-star-btn${compact ? " is-compact" : ""}`,
      iconSize: icoSize,
    });

    const attachBtn = onOpenModal ? h("button", {
      type: "button",
      class: `sf-util-btn${compact ? " is-compact" : ""}${mediaCnt > 0 ? "" : " is-empty"}`,
      dataset: { sfAction: "open-attachments" },
      title: attachTitle,
      "aria-label": attachTitle,
      onclick: (e) => {
        e.stopPropagation();
        onOpenModal("attachments");
      },
    }, icon("paperclip", icoSize), mediaCnt > 0 ? h("span", { class: "sf-util-cnt" }, String(mediaCnt)) : null) : null;

    return [starBtn, commentBtn, attachBtn].filter(Boolean);
  };

  /** Builds the full NeedsYou-equivalent action buttons for any FeedItem (Research Lines semantics). */
  const buildCardActions = (item, cardEl, { compact = false, onOpenModal = null, composer = null } = {}) => {
    const pCtx = targetCtxFor(item);
    const stop = (fn) => (e) => { e.stopPropagation(); fn(e); };
    const sizeCls = compact ? "xs" : "sm";
    const mkBtn = (label, fn, { primary = false, active = false, iconName = "", action = "", title = "", hideLabelOnCompact = false } = {}) => h("button", {
      class: `${primary ? "primary-btn" : "ghost-btn"} ${sizeCls} sf-act-btn${active ? " is-active" : ""}${hideLabelOnCompact ? " is-icon-compact" : ""}`.trim(),
      type: "button",
      title: title || label,
      "aria-label": title || label,
      dataset: action ? { sfAction: action } : {},
      onclick: stop(fn),
    }, iconName ? icon(iconName, compact ? "xs" : "sm") : null, h("span", { class: "sf-btn-lbl" }, label));

    const onMutated = () => {
      dropItemLocal(item);
      setTimeout(() => loadFeed(true), 250);
    };

    if (item.targetKind === "review_group" && item.rawItem) {
      const cnt = Number(item.commentCount) || 0;
      const commentLbl = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("needs.comment");
      return [
        mkBtn(t(reviewAcceptLabelKey(item.rawItem)), () => reviewGroupDialog(pCtx, item.rawItem, true), { primary: true, iconName: "check", action: "accept" }),
        mkBtn(t("needs.send_back"), () => reviewGroupDialog(pCtx, item.rawItem, false), { iconName: "arrowLeft", action: "send-back" }),
        compact ? null : mkBtn(commentLbl, () => reviewGroupComment(pCtx, item.rawItem), { iconName: "message", action: "comment" }),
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
        item.replyKey ? mkBtn(t("needs.replies.mark_read"), () => markReplyRead(item), { iconName: "check", action: "mark-read" }) : null,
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

    return [];
  };

  // ------------------------------------------------------------------ Render
  const renderStatus = () => {
    const pending = allItems.filter((it) => it.kind !== "session").length;
    const running = projectScoped
      ? (ov?.runtime_pulse?.agents?.running != null
        ? Number(ov.runtime_pulse.agents.running) || 0
        : allItems.filter((it) => it.kind === "session").length)
      : (projectOptions.reduce((sum, p) => sum + (p.runningAgents || 0), 0)
        || Number(ov?.runtime_pulse?.agents?.running) || 0);
    statusPill.textContent = t("simple_feed.status_summary", { pending, running });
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
        renderBody();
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
          renderBody();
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

  const renderBranchTreeFilter = (tree) => {
    const selectedLabel = !selectedBranch
      ? `${t("needs.filter.branch")} · ${t("filters.all")}`
      : (selectedBranch === NO_BRANCH_VALUE
        ? `${t("needs.filter.branch")} · ${t("needs.branch.none")}`
        : `${t("needs.filter.branch")} · ${selectedBranch}`);

    const selectBranch = (val) => {
      selectedBranch = val;
      persistSimpleFilters();
      openToolPop = "";
      renderChannels();
      renderBody();
    };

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
                  if (foldedBranches.has(node.path)) foldedBranches.delete(node.path);
                  else foldedBranches.add(node.path);
                  renderChannels();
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
      renderBody();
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
            const selected = selectedAssignee === a.name;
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

  const renderChannels = () => {
    const inLines = layout === "lines" && Boolean(renderLinesView);
    channelBar.hidden = inLines;
    clear(channelTabs);
    clear(channelTools);
    clear(commentSubBar);
    commentSubBar.hidden = inLines || selectedChannel !== "comment";
    if (!inLines) {
      const branchTree = extractBranchTree(allItems, { projectIds: selectedProjects, assignee: selectedAssignee });
      const assigneeInfo = extractAssigneeOptions(allItems, { projectIds: selectedProjects, branch: selectedBranch });

      const filterArgs = {
        projectIds: selectedProjects,
        branch: selectedBranch,
        assignee: selectedAssignee,
        query: searchQuery,
      };
      const counts = channelCounts(allItems, filterArgs);
      const unreadCounts = channelUnreadCounts(allItems, filterArgs);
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
          onclick: () => {
            if (selectedChannel === ch) return;
            userInteracted = true;
            pruneReadCommentItems();
            selectedChannel = ch;
            renderStatus();
            renderChannels();
            renderBody();
          },
        },
        channelLabel(ch),
        showCount ? h("span", {
          class: `sf-ch-cnt ${unread > 0 ? "is-unread" : "is-seen"}`,
          dataset: { unseen: String(unread) },
          title: unread > 0 ? t("needs.unseen_hint", { n: unread }) : t("needs.all_seen_hint"),
        }, String(n)) : null));
      }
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
            onclick: () => {
              if (selectedCommentSub === sub) return;
              userInteracted = true;
              pruneReadCommentItems();
              selectedCommentSub = sub;
              renderStatus();
              renderChannels();
              renderBody();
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
      if (branchTree.roots.length || selectedBranch) {
        channelTools.appendChild(renderBranchTreeFilter(branchTree));
      }
      if (assigneeInfo.assignees.length || selectedAssignee) {
        channelTools.appendChild(renderAssigneeFilter(assigneeInfo));
      }
      if (selectedBranch || selectedAssignee) {
        channelTools.appendChild(h("button", {
          type: "button",
          class: "link sf-filter-clear",
          onclick: () => {
            selectedBranch = "";
            selectedAssignee = "";
            persistSimpleFilters();
            openToolPop = "";
            renderChannels();
            renderBody();
          },
        }, t("filters.clear")));
      }
    }

    clear(layoutToggle);
    const availableLayouts = renderLinesView ? SIMPLE_FEED_LAYOUTS : ["reading", "waterfall"];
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
          onLayoutChange?.(layout);
          renderStatus();
          renderProjects();
          renderChannels();
          renderBody();
        },
      }, icon(layoutIcon[mode] || "list", "xs"), t(`simple_feed.layout.${mode}`)));
    }
  };

  /** Clickable media/file thumbnail opening the full Media Lightbox across all attachments. */
  const renderMediaThumb = (item, mediaList, mediaRef, index, extraCount = 0, cls = "sf-thumb") => {
    const authOpts = item.projectId ? { project: item.projectId } : {};
    const rawSrc = authenticatedUrl(mediaRef.raw_url || mediaRef.url || "", authOpts);
    const fallbackThumb = authenticatedUrl(mediaRef.thumb_url || "", authOpts);
    const posterSrc = authenticatedUrl(mediaRef.poster_url || "", authOpts);
    const isFile = !mediaRef.isVideo && !mediaRef.isImage;
    let inner;
    if (mediaRef.isVideo) {
      const visual = posterSrc
        ? h("img", { src: posterSrc, alt: mediaRef.caption || "", loading: "lazy", decoding: "async" })
        : h("video", { src: `${rawSrc}#t=0.1`, muted: true, preload: "metadata", playsInline: true });
      inner = h("div", { class: "sf-thumb-video" },
        visual,
        h("span", { class: "sf-video-badge" }, icon("play", "xs"), t("simple_feed.video_tag")));
      if (rawSrc) attachVideoPreview(inner, { src: rawSrc, poster: posterSrc });
    } else if (isFile) {
      inner = createFilePreviewTile(mediaRef);
    } else {
      // Always prefer full-resolution rawSrc so waterfall covers & strips stay crisp on HiDPI screens.
      const imgSrc = rawSrc || fallbackThumb;
      const img = h("img", { src: imgSrc, alt: mediaRef.caption || "", loading: "lazy", decoding: "async" });
      let triedFallback = !fallbackThumb || imgSrc === fallbackThumb;
      img.addEventListener("error", () => {
        if (!triedFallback) {
          triedFallback = true;
          img.src = fallbackThumb;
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
    const list = Array.isArray(mediaList) ? mediaList.filter(Boolean) : [];
    if (!list.length) return null;
    const strip = h("div", { class: "sf-media-strip", "data-sf-media-strip": "1" },
      ...list.map((m, idx) => renderMediaThumb(item, list, m, idx, 0, "sf-strip-item")));
    strip.addEventListener("wheel", (event) => stripWheel(strip, event), { passive: false });
    return h("div", { class: "sf-media-block", onclick: (e) => e.stopPropagation() }, strip);
  };

  const updateCardCommentButton = (item, cnt) => {
    if (!feedHost.isConnected || !item?.uid) return;
    const cards = feedHost.querySelectorAll(`[data-sf-uid="${CSS.escape(item.uid)}"]`);
    const nextTitle = cnt > 0 ? t("simple_feed.comments_n", { n: cnt }) : t("simple_feed.modal.tab_comments");
    for (const cardEl of cards) {
      const btn = cardEl.querySelector('[data-sf-action="open-comments"]');
      if (!btn) continue;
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
        const payload = replyPayload(replyObj, text) || { body: text, kind: "comment" };
        if (item.replyKind === "agent_reply") {
          await apiFor(pCtx).sendAgentMessage({
            body: payload.body,
            target: item.replyTarget || "mine",
            ...(item.unitUid ? { unit: item.unitUid } : {}),
          });
          if (item.replyKey) await apiFor(pCtx).markNeedsSeen({ items: [item.replyKey] }).catch(() => {});
        } else if (item.unitUid) {
          const data = await apiFor(pCtx).addComment(item.unitUid, payload);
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

    input.addEventListener("keydown", (e) => {
      if (e.key === "Enter" && !e.shiftKey && !e.isComposing) {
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

    return {
      el,
      input,
      getText: () => input.value.trim(),
      focus: () => input.focus(),
      submitAction,
      submitReply,
    };
  };

  /** Zhihu-style centered floating modal with dual tabs: Comments & Attachments. */
  const openCommentsAttachmentsModal = (item, { initialTab = "comments", focusCommentId = null } = {}) => {
    if (!item?.unitUid) return;
    document.querySelector(".sf-ca-backdrop")?.__sfCaClose?.();
    const pCtx = targetCtxFor(item);
    const cachedKey = `${item.projectId || currentProjectId}\n${item.unitUid}`;
    let loadedUnit = unitDetailCache.get(cachedKey) || null;
    let activeTab = initialTab === "attachments" ? "attachments" : "comments";
    let pendingFocusCommentId = focusCommentId ?? (item.kind === "comment" ? item.replyId : null);
    let modalSort = loadModalSort();
    let closed = false;
    let loadErr = "";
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

    const getCommentCount = () => (Array.isArray(loadedUnit?.comments)
      ? loadedUnit.comments.length
      : (Number(item.commentCount) || 0));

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
      if (!loadedUnit && !loadErr && !media.length) {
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
              if (m.isAudio) {
                return h("div", { class: "sf-ca-file-row is-audio" },
                  h("div", { class: "sf-ca-file-main" },
                    h("span", { class: "sf-ca-file-icon" }, icon("play", "sm")),
                    h("div", { class: "sf-ca-file-info" },
                      h("span", { class: "sf-ca-file-name", title: name }, name),
                      ext ? h("span", { class: "sf-ca-file-ext" }, ext) : null),
                    h("a", {
                      class: "ghost-btn xs sf-ca-file-dl",
                      href,
                      target: "_blank",
                      rel: "noopener",
                      download: "",
                      title: t("action.download"),
                    }, icon("download", "xs"), t("action.download"))),
                  h("audio", { class: "sf-ca-audio", src: href, controls: true, preload: "none" }));
              }
              return h("div", { class: "sf-ca-file-row" },
                h("div", { class: "sf-ca-file-main" },
                  h("span", { class: `sf-ca-file-icon is-ext is-ext-${extInfo.kind}` }, ext),
                  h("div", { class: "sf-ca-file-info" },
                    h("span", { class: "sf-ca-file-name", title: name }, name)),
                  h("a", {
                    class: "ghost-btn xs sf-ca-file-dl",
                    href,
                    target: "_blank",
                    rel: "noopener",
                    download: "",
                    title: t("action.download"),
                  }, icon("download", "xs"), t("action.download"))));
            }))));
      }

      bodyEl.appendChild(pane);
    };

    const renderCommentsPane = () => {
      bodyEl.classList.add("is-comments");
      clear(bodyEl);
      if (!loadedUnit && !loadErr) {
        bodyEl.appendChild(h("div", { class: "sf-ca-loading muted" }, icon("refresh", "sm"), t("action.loading")));
        return;
      }
      if (!loadedUnit) {
        bodyEl.appendChild(h("div", { class: "sf-ca-empty muted" }, loadErr || t("comments.empty")));
        return;
      }
      bodyEl.appendChild(commentsSection(loadedUnit, {
        heading: "h4",
        hideHeading: true,
        foldThreads: false,
        sort: modalSort,
        className: "sf-ca-comments-sec",
        ctx: pCtx,
        onChange: (fresh) => {
          loadedUnit.comments = fresh;
          item.commentCount = fresh.length;
          syncCounts();
          syncCardCommentLabel(fresh.length);
        },
      }));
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
      if (document.querySelector(".iv-overlay, .modal-backdrop, .mention-pop")) return;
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
        item.unitUid ? h("code", { class: "sf-uid sf-ca-uid", title: item.title || item.unitUid }, item.unitUid) : null,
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

    if (!loadedUnit) {
      fetchFullUnit(item).then((unit) => {
        if (closed) return;
        loadedUnit = unit;
        if (unit) {
          if (Array.isArray(unit.tags)) syncCardTags(item, unit.tags);
          updateCardAttachButton(item, getMediaList().length);
          updateCardCommentButton(item, getCommentCount());
        } else {
          loadErr = t("comments.empty");
        }
        renderModalBody();
      }).catch((err) => {
        if (closed) return;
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
    const avatarEl = user
      ? userAvatar(user, { size: "xs", cls: "sf-submitter-avatar", title: false })
      : h("span", { class: "sf-submitter-avatar sf-submitter-agent-ico", "aria-hidden": "true" }, icon(isAgent ? "cpu" : "user", "xs"));
    return h("span", { class: `sf-submitter${isAgent ? " is-agent" : ""}`, title: rawLabel || shownName },
      avatarEl,
      h("span", { class: "sf-submitter-name" }, shownName));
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
    const actionsRow = h("div", { class: "sf-card-actions" }, ...buildCardActions(item, card, { compact: true }));
    card.append(
      h("div", { class: `sf-hot-rank ${rankCls}`.trim() }, String(rank)),
      h("div", { class: "sf-hot-main" },
        h("div", { class: "sf-card-badges" },
          item.unread ? h("i", { class: "sf-unread-dot" }) : null,
          h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
          importanceBadge(item),
          item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
          item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
          !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
        h("h3", { class: "sf-card-title" }, item.title),
        item.excerpt ? h("p", { class: "sf-card-excerpt is-hot" }, item.excerpt) : null,
        h("div", { class: "sf-card-foot" },
          h("div", { class: "sf-card-meta" },
            h("span", { class: "sf-heat" }, t("simple_feed.heat_value", { n: heat })),
            item.unitUid && item.commentCount > 0 ? h("button", {
              type: "button",
              class: "ghost-btn xs sf-meta-link-btn",
              dataset: { sfAction: "open-comments" },
              onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "comments" }); },
            }, icon("message", "xs"), t("simple_feed.comments_n", { n: item.commentCount })) : (
              item.commentCount > 0 ? h("span", { class: "muted" }, t("simple_feed.comments_n", { n: item.commentCount })) : null
            ),
            item.unitUid && (item.media || []).length > 0 ? h("button", {
              type: "button",
              class: "ghost-btn xs sf-meta-link-btn",
              dataset: { sfAction: "open-attachments" },
              onclick: (e) => { e.stopPropagation(); openCommentsAttachmentsModal(item, { initialTab: "attachments" }); },
            }, icon("file", "xs"), t("simple_feed.attachments_n", { n: item.media.length })) : null,
            item.updatedAt ? h("span", { class: "muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt)) : null),
          actionsRow)),
      cover ? renderMediaThumb(item, coverList, cover, 0, Math.max(0, coverList.length - 1), "sf-hot-thumb") : null);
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
  const buildBodySig = (filtered) => [
    layout,
    selectedChannel,
    selectedCommentSub,
    selectedBranch,
    selectedAssignee,
    searchQuery,
    loading ? "1" : "0",
    ...(filtered || []).map((it) => `${it.stableKey}:${it.unread ? 1 : 0}:${it.commentCount || 0}:${(it.media || []).length}:${(it.members || []).length}:${it.reviewNote ? it.reviewNote.length : 0}:${expandedKeys.has(it.stableKey) ? 1 : 0}:${it.updatedAt || ""}`),
  ].join("|");

  /** Zhihu-style Reading Card: folded excerpt + "阅读全文 ⌄ / 收起 ⌃", visual preview strip, floating Comments/Attachments modal, and full Review Group member cards. */
  const renderReadingCard = (item, { minLoadingHeight = 0 } = {}) => {
    const isGroup = item.targetKind === "review_group";
    const groupMembers = isGroup ? (Array.isArray(item.members) ? item.members : (Array.isArray(item.rawItem?.members) ? item.rawItem.members : [])) : [];
    const canExpand = Boolean(item.unitUid) || (isGroup && (groupMembers.length > 4 || Boolean(item.summary && item.summary.length > 160)));
    const expanded = canExpand && expandedKeys.has(item.stableKey);
    const pCtx = targetCtxFor(item);

    const card = attachFeedCardContextMenu(h("article", {
      class: `sf-card ${item.unread ? "is-unread" : ""} ${expanded ? "is-expanded" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-sf-key": item.stableKey,
      "data-unit-ref": item.unitUid || item.reviewGroupId || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input, audio, video, .sf-full-body")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    }), item);

    const bodySlot = h("div", { class: "sf-card-content-slot" });

    const renderFullMarkdown = (unit) => {
      const content = richText(unit?.body || item.bodyText || "", {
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
      bodySlot.appendChild(h("div", { class: "sf-full-body read-body" }, renderFullMarkdown(unit)));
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
        const nextCard = renderReadingCard(item, { minLoadingHeight: prevBodyH });
        card.replaceWith(nextCard);
        lastRenderedSig = buildBodySig(lastFilteredItems);
        if (scrollParent && beforeTop !== null) {
          const afterTop = nextCard.getBoundingClientRect().top;
          if (collapsing && afterTop < 64) {
            scrollParent.scrollTop += (afterTop - 72);
          } else {
            const delta = afterTop - beforeTop;
            if (Math.abs(delta) > 0.5) scrollParent.scrollTop += delta;
          }
        }
        return;
      }
      renderBody();
      if (collapsing) {
        requestAnimationFrame(() => {
          const el = feedHost.querySelector(`.sf-card[data-sf-uid="${CSS.escape(item.uid)}"]`);
          if (el) {
            const rect = el.getBoundingClientRect();
            if (rect.top < 64) el.scrollIntoView({ block: "nearest", behavior: "smooth" });
          }
        });
      }
    };

    const openModal = (tab = "comments") => {
      if (!canExpand) return;
      openCommentsAttachmentsModal(item, { initialTab: tab });
    };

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
      if (!isGroup || !groupMembers.length) return null;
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
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.excerpt));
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
      if (showCardExcerpt) {
        bodySlot.appendChild(h("p", { class: "sf-card-excerpt" }, item.excerpt));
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

    const composer = Boolean(item.unitUid) ? buildCardComposer(item) : null;
    const submitterEl = renderSubmitterEl(item);
    const assigneeEl = renderAssigneeEl(item);
    const updatedEl = item.updatedAt
      ? h("span", { class: "sf-card-updated muted", title: fmtDateTime(item.updatedAt) }, relativeTime(item.updatedAt))
      : null;

    const topMetaRow = h("div", { class: "sf-card-top" },
      h("div", { class: "sf-card-top-left" },
        item.unread ? h("i", { class: "sf-unread-dot" }) : null,
        submitterEl,
        h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
        importanceBadge(item),
        item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
        isGroup && groupMembers.length > 0 ? h("span", { class: "sf-round-pill" }, t("simple_feed.group_members_n", { n: groupMembers.length })) : null,
        item.round > 0 ? h("span", { class: "sf-round-pill" }, t("review_req.round", { n: item.round })) : null,
        !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
      (updatedEl || assigneeEl || topCollapseBtn)
        ? h("div", { class: "sf-card-top-right" },
          updatedEl,
          assigneeEl,
          topCollapseBtn)
        : null);

    const cardUtils = buildCardUtils(item, { compact: false, onOpenModal: item.unitUid ? openModal : null });
    const cardUtilsEl = cardUtils.length ? h("div", { class: "sf-foot-utils" }, ...cardUtils) : null;

    card.append(
      h("div", { class: "sf-card-body" },
        h("div", { class: "sf-card-main" },
          topMetaRow,
          h("h3", { class: "sf-card-title" }, item.title),
          reviewNoteEl,
          bodySlot)),
      h("div", { class: `sf-card-foot ${expanded ? "is-sticky" : ""}`.trim() },
        composer?.el || null,
        h("div", { class: `sf-card-actions${composer ? "" : " is-right"}` },
          ...buildCardActions(item, card, { compact: false, onOpenModal: item.unitUid ? openModal : null, composer }),
          cardUtilsEl,
          collapseBtn)));
    return card;
  };

  const renderWaterfallCard = (item) => {
    const allMedia = item.media || [];
    const visuals = allMedia.filter((m) => m.isImage || m.isVideo);
    const coverList = visuals.length ? visuals : allMedia;
    const cover = coverList[0] || null;
    const coverEl = cover
      ? renderMediaThumb(item, coverList, cover, 0, Math.max(0, coverList.length - 1), "sf-wf-cover")
      : h("div", { class: `sf-wf-quote ${coverPaletteFor(item.stableKey)}` },
        h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)),
        h("p", { class: "sf-wf-quote-text" }, foldExcerpt(item.reviewNote, 180) || item.excerpt || item.title));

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
      class: `sf-wf-card ${item.unread ? "is-unread" : ""}`.trim(),
      tabindex: 0,
      "data-sf-uid": item.uid,
      "data-sf-key": item.stableKey,
      "data-unit-ref": item.unitUid || item.reviewGroupId || "",
      onclick: (e) => { if (!e.target.closest("button, a, textarea, input")) openItem(item); },
      onkeydown: (e) => { if ((e.key === "Enter" || e.key === " ") && e.target === card) { e.preventDefault(); openItem(item); } },
    }), item);
    const wfOpenModal = item.unitUid ? (tab) => openCommentsAttachmentsModal(item, { initialTab: tab }) : null;
    const wfComposer = Boolean(item.unitUid) ? buildCardComposer(item, { compact: true }) : null;
    const wfActions = buildCardActions(item, card, {
      compact: true,
      onOpenModal: wfOpenModal,
      composer: wfComposer,
    });
    const wfUtils = buildCardUtils(item, { compact: true, onOpenModal: wfOpenModal });
    const wfUtilsEl = wfUtils.length ? h("div", { class: "sf-foot-utils is-compact" }, ...wfUtils) : null;

    card.append(
      wfTop,
      coverEl,
      h("div", { class: "sf-wf-body" },
        h("div", { class: "sf-card-badges" },
          cover ? h("span", { class: `sf-kind-pill ${KIND_TONE[item.kind] || ""}`.trim() }, kindLabel(item)) : null,
          importanceBadge(item),
          item.unitUid ? h("code", { class: "sf-uid" }, item.unitUid) : null,
          !projectScoped && item.projectName ? h("span", { class: "sf-proj-tag" }, `#${item.projectName}`) : null),
        h("h3", { class: "sf-wf-title" }, item.title),
        wfComposer?.el || null,
        h("div", { class: "sf-wf-actions" }, ...wfActions, wfUtilsEl)));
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
  const mountWaterfallMasonry = (items, { scrollParent = null, savedScrollTop = null, pinKey = "" } = {}) => {
    stopMasonryObserver();
    lastMasonryItems = items;
    const sp = scrollParent || (page.isConnected ? findScrollParent(feedHost) : null);
    const keepTop = savedScrollTop != null ? savedScrollTop : (sp ? sp.scrollTop : null);
    const colCount = waterfallColumnCount();
    lastMasonryCols = colCount;
    const cols = Array.from({ length: colCount }, () => h("div", { class: "sf-wf-col" }));
    const heights = new Array(colCount).fill(0);
    const cards = items.map((item) => ({ item, el: renderWaterfallCard(item) }));
    const colPinKey = `${pinKey || selectedChannel}|${colCount}`;
    const existingColPin = pinnedWaterfallCols.get(colPinKey);
    const hasPinnedCols = Boolean(existingColPin && existingColPin.size > 0);
    const nextColPin = hasPinnedCols ? existingColPin : new Map();

    for (const entry of cards) {
      let targetCol = nextColPin.get(entry.item.stableKey);
      if (targetCol == null || targetCol < 0 || targetCol >= colCount) {
        targetCol = 0;
        for (let i = 1; i < colCount; i += 1) {
          if (heights[i] < heights[targetCol]) targetCol = i;
        }
        nextColPin.set(entry.item.stableKey, targetCol);
      }
      cols[targetCol].appendChild(entry.el);
      heights[targetCol] += estimateWaterfallCardHeight(entry.item);
    }
    if (!hasPinnedCols && nextColPin.size) pinnedWaterfallCols.set(colPinKey, nextColPin);

    const wrap = h("div", {
      class: "sf-waterfall is-masonry",
      dataset: { sfMasonryCols: String(colCount) },
    }, ...cols);
    feedHost.replaceChildren(wrap);
    if (sp && keepTop != null && Math.abs(sp.scrollTop - keepTop) > 1) {
      sp.scrollTop = keepTop;
    }

    // Balance pass runs only on initial masonry placement for this column count, never on re-renders
    // after user interaction so cards stay locked in place while reading.
    if (!hasPinnedCols && colCount > 1 && cards.length > colCount) {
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
            mountWaterfallMasonry(lastMasonryItems, { scrollParent: curSp, savedScrollTop: curTop, pinKey });
          }
        }, 120);
      });
      masonryObserver.observe(feedHost);
    }
  };

  const renderBody = ({ background = false } = {}) => {
    const scrollParent = page.isConnected ? findScrollParent(feedHost) : null;
    const savedScrollTop = scrollParent ? scrollParent.scrollTop : null;
    const restoreScroll = () => {
      if (scrollParent && savedScrollTop != null && Math.abs(scrollParent.scrollTop - savedScrollTop) > 1) {
        scrollParent.scrollTop = savedScrollTop;
      }
    };
    if (layout === "lines" && renderLinesView) {
      stopMasonryObserver();
      const existingLines = (mountedLinesEl && mountedLinesEl.parentElement === feedHost)
        ? mountedLinesEl
        : feedHost.querySelector(":scope > .needs-panel, :scope > .mb-simple-lines-slot");
      if (existingLines) {
        mountedLinesEl = existingLines;
        applyLinesSearchFilter();
        return;
      }
      lastRenderedSig = "";
      mountedLinesEl = renderLinesView();
      if (mountedLinesEl) {
        feedHost.replaceChildren(mountedLinesEl);
        applyLinesSearchFilter();
      } else {
        clear(feedHost);
      }
      restoreScroll();
      return;
    }
    mountedLinesEl = null;
    const rawFiltered = filterFeedItems(allItems, {
      projectIds: selectedProjects,
      channel: selectedChannel,
      commentSub: selectedCommentSub,
      branch: selectedBranch,
      assignee: selectedAssignee,
      query: searchQuery,
    });
    const pinKey = selectedChannel === "comment" ? `comment:${selectedCommentSub}` : selectedChannel;
    // During active search, always show live composite (relevance + heat) ranking without stale order pinning.
    const filtered = String(searchQuery || "").trim()
      ? rawFiltered
      : stabilizeChannelOrder(pinKey, rawFiltered);
    lastFilteredItems = filtered;
    const sig = buildBodySig(filtered);
    // Skip redundant DOM teardown on background refreshes (e.g. 30s poll or NEEDS_CHANGED)
    // so expanded reading cards & quick-comment inputs never jump or lose focus.
    if (background && sig === lastRenderedSig && feedHost.childElementCount > 0) return;
    // Also skip background DOM teardown while user is actively typing inside a card.
    if (background && feedHost.contains(document.activeElement)
        && document.activeElement?.closest?.(".sf-quick-comment, .sf-reply-box")) return;
    lastRenderedSig = sig;
    stopMasonryObserver();
    if (!filtered.length) {
      feedHost.replaceChildren(h("div", { class: "sf-empty" },
        icon(loading ? "refresh" : "check", "md"),
        h("b", null, loading ? t("simple_feed.loading") : t("simple_feed.empty_title")),
        h("p", { class: "muted" }, t("simple_feed.empty_hint"))));
      restoreScroll();
      return;
    }
    if (selectedChannel === "hot" && layout === "reading") {
      feedHost.replaceChildren(h("div", { class: "sf-hot-list" }, ...filtered.map(renderHotRow)));
      restoreScroll();
      return;
    }
    if (layout === "waterfall") {
      mountWaterfallMasonry(filtered, { scrollParent, savedScrollTop, pinKey });
      return;
    }
    feedHost.replaceChildren(h("div", { class: "sf-reading-list" }, ...filtered.map((item) => renderReadingCard(item))));
    restoreScroll();
  };

  const renderAll = ({ background = false } = {}) => {
    renderStatus();
    renderProjects();
    renderChannels();
    renderBody({ background });
  };

  const applyBoardData = (data) => {
    const unitLookup = new Map((S.units || []).map((u) => [u.uid || u.id, u]));
    const needsLookup = buildNeedsLookup();
    let rawParsed = parseBoardFeed(data, { currentProjectId, unitLookup, needsLookup })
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
    if (parsed.length || externalBoard) {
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
    if (fresh) {
      userInteracted = false;
      clearPinnedOrders();
    }
    if (isLocal || typeof api?.meBoard !== "function") {
      buildFallback();
      pinAllChannelsIfNeeded(allItems);
      renderAll();
      return;
    }
    loading = true;
    try {
      const data = await api.meBoard(projectScoped ? { project: currentProjectId, fresh } : { fresh });
      if (!page.isConnected) return;
      if (!hasLoadedBoard) {
        hasLoadedBoard = true;
        if (!userInteracted) clearPinnedOrders();
      }
      lastBoardData = data;
      applyBoardData(data);
      pinAllChannelsIfNeeded(allItems);
      hydrateCrossProjectMedia(data);
    } catch {
      buildFallback();
      pinAllChannelsIfNeeded(allItems);
      if (projectScoped) projectOptions = [];
    } finally {
      loading = false;
      if (page.isConnected) renderAll({ background: !fresh });
    }
  };

  // Keep feed live when actions complete in dialogs or the Property Inspector.
  // When embedded inside MyBoard (`externalBoard`), board-ui.js owns NEEDS_CHANGED sync.
  const onNeedsChanged = () => {
    if (!page.isConnected) {
      document.removeEventListener(NEEDS_CHANGED, onNeedsChanged);
      return;
    }
    if (externalBoard) return;
    loadFeed(false);
  };
  document.addEventListener(NEEDS_CHANGED, onNeedsChanged);

  const onSessionPrefsChanged = () => {
    if (!page.isConnected) {
      window.removeEventListener("ark:session-prefs-changed", onSessionPrefsChanged);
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
      return;
    }
    if (ev.key !== "Escape" || !openToolPop) return;
    ev.stopPropagation();
    openToolPop = "";
    renderChannels();
  };
  document.addEventListener("pointerdown", onDocPointerDown);
  document.addEventListener("keydown", onDocKeyDown, true);

  if (topBarSlot) topBarSlot.appendChild(topBar);
  const feedShell = h("section", { class: "sf-feed-shell" }, ...(topBarSlot ? [] : [topBar]), projectBar, channelBar, commentSubBar, feedHost);
  page.append(feedShell);
  page.reload = loadFeed;
  page.syncExternalBoard = ({ data = null, selectedProjects: extProjects = null, onlyUnread = false, fresh = false, needsByProject = null } = {}) => {
    if (fresh) {
      userInteracted = false;
      clearPinnedOrders();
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
        hasLoadedBoard = true;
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
  page.focusChannel = (kind) => {
    if (layout === "lines") return false;
    const map = {
      approval: "approval",
      acceptance: "acceptance",
      decision: "decision",
      replies: "comment",
      assigned: "assigned",
    };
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
  if (!isLocal && !externalBoard) loadFeed(false);
  return page;
}
