// Copyright (c) 2026 Raymon Yip (MasterYip).
// SPDX-License-Identifier: AGPL-3.0-only
// Background remote board sync controller for Simple Home reading/waterfall feeds (T-0573).
// Updates channel badges immediately, auto-applies only when resting at scroll top,
// and surfaces a non-disruptive refresh pill while scrolled mid-feed.
import { filterFeedItems, analyzeFeedRemoteSync } from "../simple-feed-model.js";

export function createFeedRemoteSyncController({
  page,
  feedHost,
  syncBanner,
  syncPillBtn,
  findScrollParent,
  getAllItems,
  getFilterArgs,
  hasOpenPopover,
  getSearchQuery,
  parseBoardDataToItems,
  renderChannels,
  commitBoardData,
  renderAll,
  loadFeed,
  fetchBoard,
  t,
}) {
  let pendingRemoteBoard = null;
  let pendingRemoteItems = null;
  let remoteNotifyBusy = false;

  const hideSyncBanner = () => {
    syncBanner.hidden = true;
    syncPillBtn.textContent = "";
  };

  const showSyncBanner = (label) => {
    if (!label) { hideSyncBanner(); return; }
    syncPillBtn.textContent = label;
    syncBanner.hidden = false;
  };

  const clearPending = () => {
    pendingRemoteBoard = null;
    pendingRemoteItems = null;
    hideSyncBanner();
  };

  const getPendingItems = () => pendingRemoteItems;

  const absorbPending = () => {
    if (!pendingRemoteBoard) return false;
    const next = pendingRemoteBoard;
    clearPending();
    commitBoardData(next, { clearPinned: true, hydrate: false });
    return true;
  };

  const applyPending = ({ scrollToTop = false } = {}) => {
    if (absorbPending()) {
      renderAll({ background: false });
      if (scrollToTop) {
        const sp = findScrollParent(feedHost);
        if (sp) sp.scrollTo?.({ top: 0, behavior: "smooth" });
      }
      return;
    }
    loadFeed(true);
  };

  const applyBoardUpdate = (nextBoard) => {
    if (!nextBoard || !page.isConnected) return false;
    const allItems = getAllItems();
    const nextItems = parseBoardDataToItems(nextBoard);
    const filterArgs = getFilterArgs();
    const curVisible = filterFeedItems(allItems, filterArgs);
    const nextVisible = filterFeedItems(nextItems, filterArgs);
    const sp = findScrollParent(feedHost);
    const scrollTop = sp ? sp.scrollTop : 0;
    const isTyping = Boolean(
      feedHost.contains(document.activeElement)
      && document.activeElement?.closest?.(".sf-quick-comment, .sf-reply-box"),
    );
    const isSearching = Boolean(String(getSearchQuery() || "").trim());
    const openPop = Boolean(hasOpenPopover());
    const analysis = analyzeFeedRemoteSync({
      currentItems: curVisible,
      nextItems: nextVisible,
      scrollTop,
      topThreshold: 48,
      isTyping,
      hasOpenPopover: openPop,
      isSearching,
    });
    const overall = analyzeFeedRemoteSync({
      currentItems: allItems,
      nextItems,
      scrollTop,
      topThreshold: 48,
      isTyping,
      hasOpenPopover: openPop,
      isSearching,
    });

    // Always update channel counts & unread red badges immediately.
    pendingRemoteItems = nextItems;
    renderChannels(nextItems);

    if (analysis.shouldAutoApply || (!analysis.hasChanges && overall.shouldAutoApply)) {
      clearPending();
      commitBoardData(nextBoard, {
        clearPinned: analysis.newCount > 0 || overall.newCount > 0,
        hydrate: true,
      });
      renderAll({ background: true });
      return true;
    }
    if (analysis.showBanner || overall.showBanner) {
      pendingRemoteBoard = nextBoard;
      const n = analysis.newCount > 0 ? analysis.newCount : overall.newCount;
      showSyncBanner(n > 0
        ? t("simple_feed.sync_new_items", { n })
        : t("simple_feed.sync_list_updated"));
      return false;
    }
    if (!analysis.hasChanges && !overall.hasChanges) {
      clearPending();
    }
    return false;
  };

  const notify = ({ boardData = null } = {}) => {
    if (!page.isConnected) return false;
    if (boardData) return applyBoardUpdate(boardData);
    if (remoteNotifyBusy) return false;
    const pending = fetchBoard();
    if (!pending) return false;
    remoteNotifyBusy = true;
    return pending
      .then((data) => {
        if (!page.isConnected) return false;
        return applyBoardUpdate(data);
      })
      .catch(() => false)
      .finally(() => { remoteNotifyBusy = false; });
  };

  return {
    clearPending,
    getPendingItems,
    absorbPending,
    applyPending,
    applyBoardUpdate,
    notify,
  };
}
