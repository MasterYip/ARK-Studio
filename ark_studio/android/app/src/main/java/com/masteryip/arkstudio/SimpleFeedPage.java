/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.os.SystemClock;
import android.text.Editable;
import android.text.TextWatcher;
import android.util.Log;
import android.view.Gravity;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.FeedAutoSyncPolicy;
import com.masteryip.arkstudio.model.FeedHeaderScrollState;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.AdaptiveLayout;
import com.masteryip.arkstudio.ui.AdaptiveWidth;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.ShimmerSkeletonView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Simple Mode Tab 1 — "首页 (Feed)": clean Zhihu Mobile App Home layout (T-0273 R12):
 * <ul>
 *   <li>Top Zhihu capsule search bar (unified {@code ≡} quick menu &amp; scope + {@code #0066FF}
 *       capsule input + solid Zhihu Blue {@code 搜索} button), kept persistent so live typing
 *       never loses focus.</li>
 *   <li>Full-width horizontal Zhihu channel tabs ({@code 推荐 | 热榜 | 验收 | 审批 | 决策 | 分配给你})
 *       with crisp bottom underline indicator and zero extra chrome when all projects are enabled.</li>
 *   <li>Subtle compact project-scope banner shown only when projects are filtered via
 *       {@link UiModeStore}, plus unread ticker.</li>
 *   <li>Dual content renderers: Zhihu single-column reading cards (smart important+newest ranking
 *       in {@code 推荐}, authentic numbered Hot-List rows with heat metrics in {@code 热榜}) and
 *       strict authentic Xiaohongshu 2-column staggered waterfall.</li>
 * </ul>
 */
final class SimpleFeedPage extends ShellActivity.Page {
    private static final String[] CHANNELS = {
            SimpleFeedModel.FILTER_ALL,
            SimpleFeedModel.FILTER_HOT,
            SimpleFeedModel.FILTER_ACCEPTANCE,
            SimpleFeedModel.FILTER_APPROVAL,
            SimpleFeedModel.FILTER_DECISION,
            SimpleFeedModel.FILTER_ASSIGNED
    };
    private static final int[] CHANNEL_LABELS = {
            R.string.simple_tab_all,
            R.string.simple_tab_hot,
            R.string.pulse_kind_acceptance,
            R.string.notify_tag_approval,
            R.string.label_decision,
            R.string.simple_tab_assigned
    };

    private static final int INITIAL_RENDER_BATCH = 12;
    private static final int FIRST_FRAME_RENDER_BATCH = 4;
    private static final int CHUNK_RENDER_BATCH = 12;
    private static final int FEED_SOFT_CAP = 100;
    private static final int WATERFALL_INITIAL_PER_COL = 7;
    private static final int WATERFALL_CHUNK_PER_COL = 7;
    private static final long SEARCH_DEBOUNCE_MS = 110L;

    private static final class ParsedFeed {
        final SimpleFeedCache.Snapshot snap;
        final List<SimpleFeedModel.FeedItem> items;
        final List<SimpleFeedModel.ProjectOption> projects;

        ParsedFeed(SimpleFeedCache.Snapshot snap,
                   List<SimpleFeedModel.FeedItem> items,
                   List<SimpleFeedModel.ProjectOption> projects) {
            this.snap = snap;
            this.items = items;
            this.projects = projects;
        }
    }

    private List<SimpleFeedModel.FeedItem> allItems = Collections.emptyList();
    private List<SimpleFeedModel.FeedItem> extraAllNodes = Collections.emptyList();
    private List<SimpleFeedModel.FeedItem> remoteSearchResults = Collections.emptyList();
    private String remoteSearchQuery = "";
    private boolean remoteSearching = false;
    private int remoteSearchGeneration = 0;
    private boolean loadingAllNodes = false;
    private List<SimpleFeedModel.ProjectOption> projectOptions = Collections.emptyList();
    private String selectedChannel = SimpleFeedModel.FILTER_ALL;
    private String searchQuery = "";
    private long seenMutationVersion = -1L, seenLocalReadVersion = -1L, seenBoardVersion = -1L;
    private boolean resumedFromAway = false;
    private int channelsScrollX = 0;
    private boolean warmPaintedInLoading = false;
    private int paintGeneration = 0;
    private int asyncSyncGeneration = 0;
    private final Runnable searchDebounceTask = new FeedOp(this, 8);
    private final FeedOp openSearchOp = new FeedOp(this, 3);
    private com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge latestHomeBadge;
    private JSONObject latestHomeBadgeBoardRef;
    private long latestHomeBadgeReadVer = -1L;

    // Persistent sticky header overlaid above ScrollView: GPU-translated collapsible search bar + pinned channel sub-tabs
    private final FrameLayout feedShell;
    private final LinearLayout stickyHeader;
    private LinearLayout searchBarHost;
    private LinearLayout channelTabsHost;
    private HorizontalStripScrollView channelScroller;
    private final View[] channelTabViews = new View[CHANNELS.length];
    private final TextView[] channelLabels = new TextView[CHANNELS.length];
    private final TextView[] channelBadges = new TextView[CHANNELS.length];
    private final View[] channelUnderlines = new View[CHANNELS.length];
    private View filterActiveDot;
    private TextView searchHintLabel;
    private ImageView compactSearchIcon;
    private EditText searchInput;
    private TextView clearSearchBtn;
    private boolean searchBarCollapsed = false;
    private final FeedHeaderScrollState headerScrollState;
    private int searchBarExpandedHeight = 0;
    private int lastBaseHeaderHeight = 0;
    private android.animation.ValueAnimator searchBarAnimator;
    private LinearLayout dynamicBody;
    private boolean channelAnimating = false;

    // On-demand lazy scroll pagination state for Home feed (avoids inflating 50-200 cards up front)
    private List<SimpleFeedModel.FeedItem> pagedVisible = Collections.emptyList();
    private int pagedRendered = 0;
    private int pagedCap = FEED_SOFT_CAP;
    private boolean pagedWaterfall = false;
    private boolean pagedHot = false;
    private boolean pagedShowRecommend = false;
    private boolean pagedLightStream = false;
    private long pagedNowMs = 0L;
    private SimpleFeedModel.WaterfallColumns pagedCols;
    private LinearLayout pagedLeftCol;
    private LinearLayout pagedRightCol;
    private int pagedLeftRendered = 0;
    private int pagedRightRendered = 0;
    private TextView feedLoadMoreFooter;

    // Background auto-sync state: updates bubbles, unread dots & card statuses in place
    // without reordering until explicit refresh / pill tap / channel switch.
    private static final long AUTO_SYNC_PERIOD_MS = 15_000L;
    private final Map<String, ZhihuReviewCardView.LiveStateHandle> renderedCardHandles = new HashMap<>();
    private final SimpleFeedGrid feedGrid = new SimpleFeedGrid();
    private final Map<String, String> knownItemFingerprints = new HashMap<>();
    private ParsedFeed pendingSyncFeed;
    private LinearLayout syncBannerBar;
    private TextView syncBannerLabel;
    private int lastProgressOffsetH = -1, pendingProgressOffsetH = -1, pendingRestoreY = -1, pendingRestoreGen = -1, pendingChunkGen = -1;
    private final Runnable reloadRun = new FeedOp(this, 0), bgSyncRun = new FeedOp(this, 1), restoreScrollRun = new FeedOp(this, 2), chunkRenderRun = new FeedOp(this, 9);
    private final AutoApprovalUi.FeedController autoApproval = new AutoApprovalUi.FeedController(a, reloadRun, bgSyncRun);

    SimpleFeedPage(ShellActivity activity) {
        super(activity);
        AdaptiveLayout.centerScrollContent(scroll, AdaptiveWidth.Column.READING);
        content.setDescendantFocusability(android.view.ViewGroup.FOCUS_BLOCK_DESCENDANTS);
        headerScrollState = new FeedHeaderScrollState(Ui.dp(a, 48), Ui.dp(a, 16), Ui.dp(a, 18), Ui.dp(a, 20));
        feedShell = new FrameLayout(a);
        feedShell.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        feedShell.setClipChildren(true);
        feedShell.setClipToPadding(true);

        SwipeChannelFrame swipeFrame = new SwipeChannelFrame(a);
        swipeFrame.addView(refresher, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        feedShell.addView(swipeFrame, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        stickyHeader = Ui.column(a);
        stickyHeader.setBackgroundColor(Color.TRANSPARENT);
        stickyHeader.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> syncHeaderPadding());
        syncBannerBar = buildSyncBannerBar();
        syncBannerBar.setVisibility(View.GONE);
        feedShell.addView(stickyHeader, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.TOP));

        scroll.setOnScrollChangeListener((androidx.core.widget.NestedScrollView.OnScrollChangeListener) (v, sx, sy, osx, osy) -> {
            if (pendingProgressOffsetH > 0 && sy <= Ui.dp(a, 4)) syncProgressOffset(pendingProgressOffsetH);
            boolean wantCollapsed = headerScrollState.onScroll(sy, osy);
            if (wantCollapsed != searchBarCollapsed) setSearchBarCollapsed(wantCollapsed);
            if (sy > osy && hasAutoLoadableFeedItems()) {
                int maxScroll = Math.max(0, content.getHeight() - scroll.getHeight());
                if (maxScroll - sy <= Ui.dp(a, 260)) appendNextFeedPage();
            }
        });
    }

    @Override View view() { return feedShell; }
    @Override CharSequence title() { return a.getString(R.string.nav_home); }
    @Override long periodMs() { return AUTO_SYNC_PERIOD_MS; }

    @Override
    boolean shouldReloadOnShow() {
        return FeedAutoSyncPolicy.shouldReloadOnHomeShow(
                SystemClock.elapsedRealtime(), lastLoadedAtMs,
                resumedFromAway ? FeedAutoSyncPolicy.RESUME_MIN_RELOAD_MS : AUTO_SYNC_PERIOD_MS,
                loaded && seenBoardVersion != SimpleFeedCache.boardVersion(), pendingSyncFeed != null);
    }

    @Override
    void show() {
        boolean hasMutation = loaded && seenMutationVersion != SimpleFeedDetailActivity.mutationVersion;
        boolean hasLocalRead = loaded && seenLocalReadVersion != SimpleFeedCache.localReadVersion;
        boolean hasNewerBoard = loaded && seenBoardVersion != SimpleFeedCache.boardVersion();
        if (hasMutation || hasLocalRead || hasNewerBoard) {
            if (hasMutation) seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            else seenLocalReadVersion = SimpleFeedCache.localReadVersion;
            final boolean applyAsResume = hasNewerBoard || resumedFromAway;
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(a.session);
            if (warm != null) {
                SimpleFeedCache.runBackground(new WarmOp(this, warm, a.session, ++asyncSyncGeneration, hasMutation ? 1 : 2, applyAsResume));
            }
            if (hasMutation) load(true, false);
        }
        autoApproval.onShow(allItems, dynamicBody);
        super.show();
        resumedFromAway = false;
    }

    @Override
    void loading() {
        warmPaintedInLoading = false; showFeedShimmerSkeleton();
        final AccountSession snapSession = a.session;
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(snapSession);
        if (warm != null) { warmPaintedInLoading = true; scheduleWarmSnapshotPaint(warm, snapSession); return; }
        SimpleFeedCache.warmDiskAsync(a, snapSession, new WarmOp(this, null, snapSession, asyncSyncGeneration, 3, false));
    }

    private void scheduleWarmSnapshotPaint(SimpleFeedCache.Snapshot warm, AccountSession snapSession) {
        if (warm == null || snapSession == null) return;
        SimpleFeedCache.runBackground(new WarmOp(this, warm, snapSession, ++asyncSyncGeneration, 0, false));
    }

    private static final class WarmOp implements Runnable {
        private final SimpleFeedPage p; private final SimpleFeedCache.Snapshot snap; private final AccountSession s;
        private final int gen, mode; private final boolean applyAsResume; private final long t0; private ParsedFeed parsed;
        WarmOp(SimpleFeedPage p, SimpleFeedCache.Snapshot snap, AccountSession s, int gen, int mode, boolean applyAsResume) {
            this.p = p; this.snap = snap; this.s = s; this.gen = gen; this.mode = mode; this.applyAsResume = applyAsResume;
            this.t0 = SystemClock.elapsedRealtime();
        }
        @Override public void run() {
            if (mode == 3) {
                if (p.loaded || p.a == null || p.a.isFinishing() || p.a.session != s) return;
                SimpleFeedCache.Snapshot hydrated = SimpleFeedCache.peekFast(s);
                if (hydrated != null) p.scheduleWarmSnapshotPaint(hydrated, s);
                return;
            }
            if (parsed == null) {
                try { parsed = parseSnapshotOffMain(snap, s, s.projectId, s.projectName); Async.main().post(this); } catch (Throwable ignored) {}
                return;
            }
            if (gen != p.asyncSyncGeneration || p.a == null || p.a.isFinishing() || p.a.isDestroyed()) return;
            if (mode == 0) {
                if (p.loaded || p.a.session != s) return;
                p.applyParsedFeed(parsed); p.rendered(); p.a.scheduleSimplePreload();
                Log.i("ARK_PERF", "feed_load_ms=" + (SystemClock.elapsedRealtime() - t0) + " source=warm");
            } else if (mode == 1) { p.applyParsedFeed(parsed, true); }
            else { p.applyBackgroundSync(parsed, applyAsResume); }
        }
    }

    private void showFeedShimmerSkeleton() {
        ensureChromeInitialized();
        updateChannelTabStyles();
        int canvasBg = Ui.isDark(a)
                ? ZhihuReviewCardView.zhihuCanvas(a)
                : ZhihuReviewCardView.zhihuSurface(a);
        scroll.setBackgroundColor(canvasBg);
        content.setBackgroundColor(canvasBg);
        paintGeneration++;
        if (dynamicBody != null) {
            dynamicBody.removeAllViews();
            dynamicBody.addView(ShimmerSkeletonView.feedCards(a, 4), Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge latestHomeBadgeFor(JSONObject currentBoard) {
        if (latestHomeBadge == null) return null;
        if (currentBoard != null && currentBoard != latestHomeBadgeBoardRef) return null;
        if (latestHomeBadgeReadVer != SimpleFeedCache.localReadVersion()) return null;
        return latestHomeBadge;
    }

    void syncBadgesInPlace() {
        latestHomeBadge = null; latestHomeBadgeReadVer = -1L;
        SimpleFeedCache.Snapshot snap = a != null && a.session != null ? SimpleFeedCache.peekFast(a.session) : null;
        if (snap == null || (snap.board == null && snap.boot == null)) { if (a != null) a.applyBadges(); return; }
        allItems = parseSnapshotOffMain(snap, a.session, a.session.projectId, a.session.projectName).items;
        seenLocalReadVersion = SimpleFeedCache.localReadVersion;
        List<SimpleFeedModel.ProjectOption> eff = resolveEffectiveProjects();
        Set<String> hid = UiModeStore.getHiddenFeedProjectIds(a, a.session), vis = UiModeStore.resolveVisibleProjectIds(eff, hid);
        boolean allH = vis.contains(UiModeStore.HIDDEN_SENTINEL_NONE); String sc = UiModeStore.getFeedScope(a, a.session);
        Set<String> asg = UiModeStore.getSelectedFeedAssignees(a, a.session); String cu = a.session.user != null ? a.session.user : "";
        latestHomeBadge = SimpleFeedModel.computeHomeBadge(allItems, vis, asg, allH, sc, cu);
        latestHomeBadgeBoardRef = snap.board; latestHomeBadgeReadVer = SimpleFeedCache.localReadVersion();
        updateChannelTabBadges(allItems, vis, asg, allH, sc, cu); a.applyBadges();
    }

    void refreshAfterUnreadToggle() {
        latestHomeBadge = null; latestHomeBadgeReadVer = -1L;
        SimpleFeedCache.Snapshot snap = a != null && a.session != null ? SimpleFeedCache.peekFast(a.session) : null;
        if (snap != null && (snap.board != null || snap.boot != null)) applySnapshot(snap, a.session.projectId, a.session.projectName, true);
        else if (a != null) a.applyBadges();
    }

    List<SimpleFeedModel.ProjectOption> currentProjectOptions() {
        return projectOptions == null ? Collections.emptyList() : new ArrayList<>(projectOptions);
    }

    List<SimpleFeedModel.FeedItem> allFeedItems() {
        return allItems == null ? Collections.emptyList() : new ArrayList<>(allItems);
    }

    private void onSearchQueryCommitted() {
        String trimmed = searchQuery == null ? "" : searchQuery.trim();
        if (trimmed.isEmpty()) {
            remoteSearchGeneration++; remoteSearchQuery = ""; remoteSearchResults = Collections.emptyList();
            remoteSearching = false; paintDynamicBody(); return;
        }
        paintDynamicBody();
        if (!trimmed.equals(remoteSearchQuery)) triggerRemoteAllNodesSearch(trimmed);
    }

    /**
     * Searches across ALL accessible non-archived projects via {@code GET /api/units?q=...}
     * (ignoring project, assignee, channel, and feed-scope filters) so any node can be found
     * regardless of its status or filter settings.
     */
    private void triggerRemoteAllNodesSearch(final String query) {
        if (a == null || a.api == null || a.session == null) return;
        final int gen = ++remoteSearchGeneration;
        remoteSearchQuery = query;
        remoteSearching = true;
        final ArkClient client = a.api.copyWithTimeouts(4500, 9000);
        final AccountSession snapSession = a.session;
        final List<SimpleFeedModel.ProjectOption> knownOpts = new ArrayList<>(projectOptions);

        Async.run(a, () -> {
            java.util.LinkedHashMap<String, String> projMap = new java.util.LinkedHashMap<>();
            for (SimpleFeedModel.ProjectOption opt : knownOpts) {
                if (opt != null && !opt.id.isEmpty()) {
                    projMap.put(opt.id, opt.name.isEmpty() ? opt.id : opt.name);
                }
            }
            for (SimpleFeedModel.ProjectOption opt : SimpleFeedCache.knownProjects(snapSession)) {
                if (opt != null && !opt.id.isEmpty() && !projMap.containsKey(opt.id)) {
                    projMap.put(opt.id, opt.name.isEmpty() ? opt.id : opt.name);
                }
            }
            try {
                JSONObject res = client.copyWithTimeouts(3500, 6000).get("/api/projects");
                org.json.JSONArray arr = res == null ? null : res.optJSONArray("projects");
                for (int i = 0; arr != null && i < arr.length(); i++) {
                    JSONObject p = arr.optJSONObject(i);
                    if (p == null || p.optBoolean("archived", false)) continue;
                    String id = p.optString("id", "").trim();
                    String name = p.optString("name", "").trim();
                    if (!id.isEmpty() && !projMap.containsKey(id)) {
                        projMap.put(id, name.isEmpty() ? id : name);
                    }
                }
            } catch (ApiException err) {
                if (err.isSignedOut()) throw err;
            }
            if (!snapSession.projectId.isEmpty() && !projMap.containsKey(snapSession.projectId)) {
                projMap.put(snapSession.projectId,
                        snapSession.projectName.isEmpty() ? snapSession.projectId : snapSession.projectName);
            }

            List<Map.Entry<String, String>> targets = new ArrayList<>(projMap.entrySet());
            if (targets.size() > 16) targets = targets.subList(0, 16);

            final String path = "/api/units?facets=0&slim=1&limit=40&sort=updated&q=" + ArkClient.enc(query);
            List<java.util.concurrent.Future<List<SimpleFeedModel.FeedItem>>> futures = new ArrayList<>(targets.size());
            for (final Map.Entry<String, String> entry : targets) {
                final String pid = entry.getKey();
                final String pname = entry.getValue();
                futures.add(SimpleFeedCache.submit(() -> {
                    List<SimpleFeedModel.FeedItem> found = new ArrayList<>();
                    try {
                        JSONObject res = client.forProject(pid).get(path);
                        org.json.JSONArray arr = res == null ? null : res.optJSONArray("items");
                        if (arr == null && res != null) arr = res.optJSONArray("units");
                        JSONObject stubProj = new JSONObject().put("id", pid).put("name", pname);
                        int rank = 0;
                        for (int i = 0; arr != null && i < arr.length(); i++) {
                            JSONObject u = arr.optJSONObject(i);
                            if (u == null) continue;
                            SimpleFeedModel.FeedItem item = SimpleFeedModel.fromBoardItem(stubProj, u, "unit");
                            if (item != null) found.add(item.withServerMatch(query, rank++));
                        }
                    } catch (ApiException err) {
                        if (err.isSignedOut()) throw err;
                    } catch (Exception ignored) {
                    }
                    return found;
                }));
            }

            List<SimpleFeedModel.FeedItem> merged = new ArrayList<>();
            Set<String> seen = new LinkedHashSet<>();
            for (java.util.concurrent.Future<List<SimpleFeedModel.FeedItem>> f : futures) {
                try {
                    List<SimpleFeedModel.FeedItem> part = f.get();
                    for (SimpleFeedModel.FeedItem it : part) {
                        String key = it.projectId + "\n" + it.unitUid;
                        if (!it.unitUid.isEmpty() && seen.add(key)) {
                            merged.add(it);
                        }
                    }
                } catch (Exception ignored) {
                }
            }
            return merged;
        }, found -> {
            if (gen != remoteSearchGeneration || a.isFinishing()) return;
            remoteSearching = false;
            remoteSearchResults = found == null ? Collections.emptyList() : found;
            paintDynamicBody();
        }, err -> {
            if (gen != remoteSearchGeneration) return;
            remoteSearching = false;
            if (err.isSignedOut()) a.signedOut();
            else paintDynamicBody();
        });
    }

    void selectChannel(String channel) {
        if (channel == null || channel.isEmpty()) return;
        absorbPendingSyncFeed();
        if (!channel.equals(selectedChannel)) {
            com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
            selectedChannel = channel; updateChannelTabStyles();
            if (dynamicBody != null) paintDynamicBody();
        }
    }

    void refreshFromScopeOrLayout() {
        absorbPendingSyncFeed();
        if (dynamicBody != null) paintDynamicBody(); else a.applyBadges();
    }

    @Override
    void hide() {
        com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
        resumedFromAway = true; super.hide(); resetChannelAnimation();
    }

    @Override
    void release() {
        resetChannelAnimation();
        super.release();
    }

    private void resetChannelAnimation() {
        channelAnimating = false;
        if (dynamicBody != null) {
            dynamicBody.animate().cancel();
            dynamicBody.setTranslationX(0f);
            dynamicBody.setAlpha(1f);
        }
        autoApproval.stop();
    }

    @Override
    void invalidate() {
        com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll(); super.invalidate();
        Async.main().removeCallbacks(searchDebounceTask); resetChannelAnimation(); paintGeneration++; asyncSyncGeneration++;
        allItems = Collections.emptyList(); extraAllNodes = Collections.emptyList(); loadingAllNodes = false;
        projectOptions = Collections.emptyList(); searchQuery = "";
        searchBarHost = null; channelTabsHost = null;
        Arrays.fill(channelLabels, null); Arrays.fill(channelUnderlines, null);
        filterActiveDot = null; searchInput = null; clearSearchBtn = null; dynamicBody = null;
        seenMutationVersion = -1L; seenLocalReadVersion = -1L; seenBoardVersion = -1L;
        resumedFromAway = false; warmPaintedInLoading = false;
        lastProgressOffsetH = -1; pendingProgressOffsetH = -1; pendingRestoreY = -1; pendingChunkGen = -1;
        latestHomeBadge = null; pendingSyncFeed = null;
        renderedCardHandles.clear(); knownItemFingerprints.clear();
        autoApproval.clear(); hideSyncBanner();
    }

    @Override
    void load(boolean user) { load(user, user); }

    private void load(boolean user, boolean scrollTop) {
        final ArkClient api = a.api;
        final AccountSession snapSession = a.session;
        final String curProjId = snapSession.projectId, curProjName = snapSession.projectName;
        final long startMs = SystemClock.elapsedRealtime();

        boolean paintedWarm = false;
        if (!user) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(snapSession);
            if (warm != null) {
                if (warmPaintedInLoading) { warmPaintedInLoading = false; paintedWarm = true; }
                else if (!loaded) { scheduleWarmSnapshotPaint(warm, snapSession); paintedWarm = true; }
                if (SimpleFeedCache.isFreshForFeed(snapSession) && seenBoardVersion == SimpleFeedCache.boardVersion()) {
                    if (loaded) { rendered(); a.scheduleSimplePreload(); }
                    return;
                }
            }
        }
        warmPaintedInLoading = false;

        if (user) {
            com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
            asyncSyncGeneration++; pendingSyncFeed = null; hideSyncBanner();
        }
        final boolean fromResume = !user && resumedFromAway;
        resumedFromAway = false;
        final boolean silentRefresh = paintedWarm || (!user && loaded);
        final boolean preserveOrderOnResult = !user && loaded && dynamicBody != null && !allItems.isEmpty();
        fetch(() -> {
            SimpleFeedCache.Snapshot data = SimpleFeedCache.fetchParallel(api, snapSession, user, false, false);
            return parseSnapshotOffMain(data, snapSession, curProjId, curProjName);
        }, parsed -> {
            asyncSyncGeneration++;
            if (preserveOrderOnResult) {
                applyBackgroundSync(parsed, fromResume);
            } else {
                pendingSyncFeed = null; hideSyncBanner();
                boolean keepScroll = !scrollTop && loaded && dynamicBody != null && scroll != null && scroll.getScrollY() > 0;
                applyParsedFeed(parsed, keepScroll);
                if (scrollTop && scroll != null) scroll.smoothScrollTo(0, 0);
            }
            rendered();
            a.scheduleSimplePreload();
            Log.i("ARK_PERF", "feed_load_ms="
                    + (SystemClock.elapsedRealtime() - startMs)
                    + " source=" + (preserveOrderOnResult ? "auto_sync" : (silentRefresh ? "revalidate" : (user ? "refresh" : "cold"))));
        }, err -> {
            if (silentRefresh) {
                a.setTopRefreshSpinning(false);
                refresher.setRefreshing(false);
                if (err.isSignedOut()) a.signedOut();
            } else {
                failed(err);
            }
        }, !silentRefresh, user);
    }

    private LinearLayout buildSyncBannerBar() {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER);
        bar.setBackgroundColor(Color.TRANSPARENT);
        bar.setPadding(Ui.dp(a, 12), Ui.dp(a, 6), Ui.dp(a, 12), Ui.dp(a, 6));

        syncBannerLabel = Ui.oneLine(Ui.mediumLabel(a, "", 12.5f, Color.WHITE));
        syncBannerLabel.setGravity(Gravity.CENTER);
        syncBannerLabel.setBackground(Ui.rounded(Ui.primaryBtn(a), 0, a, 999));
        syncBannerLabel.setPadding(Ui.dp(a, 14), Ui.dp(a, 5), Ui.dp(a, 14), Ui.dp(a, 5));
        syncBannerLabel.setElevation(Ui.dp(a, 4));
        Ui.clickable(syncBannerLabel, new FeedOp(this, 5));
        bar.addView(syncBannerLabel, Ui.lp(Ui.WRAP, Ui.WRAP));
        return bar;
    }

    private void showSyncBanner(String text) {
        if (syncBannerBar == null || syncBannerLabel == null) return;
        syncBannerLabel.setText(text);
        if (syncBannerBar.getVisibility() != View.VISIBLE) {
            syncBannerBar.setVisibility(View.VISIBLE);
            syncBannerBar.setAlpha(0f);
            syncBannerBar.animate().alpha(1f).setDuration(160L).start();
        }
    }

    private void hideSyncBanner() {
        if (syncBannerBar != null) {
            syncBannerBar.animate().cancel();
            syncBannerBar.setVisibility(View.GONE);
        }
    }

    private void absorbPendingSyncFeed() {
        if (pendingSyncFeed == null) return;
        ParsedFeed pending = pendingSyncFeed;
        pendingSyncFeed = null;
        hideSyncBanner();
        seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
        seenLocalReadVersion = SimpleFeedCache.localReadVersion;
        seenBoardVersion = SimpleFeedCache.boardVersion();
        boolean hasBoard = pending.snap != null && pending.snap.board != null;
        if (hasBoard || allItems.isEmpty()) {
            allItems = pending.items;
        }
        if (hasBoard || projectOptions.isEmpty() || pending.projects.size() > projectOptions.size()) {
            projectOptions = pending.projects;
        }
    }

    private void applyPendingSyncAndScrollTop() {
        if (pendingSyncFeed != null) {
            absorbPendingSyncFeed();
            paint();
            scroll.smoothScrollTo(0, 0);
        } else {
            load(true);
        }
    }

    /**
     * Continuity-preserving foreground auto-sync:
     * immediately updates bottom-bar badges, sub-tab badges, and every visible card's unread dot,
     * status chip, comment count, and round/time IN PLACE without ever reordering or shifting scroll.
     * Reordering is deferred behind a sleek "有 N 条新动态 · 点击刷新" pill until user refresh.
     */
    private void applyBackgroundSync(ParsedFeed fresh, boolean fromResume) {
        if (fresh == null) return;
        seenLocalReadVersion = SimpleFeedCache.localReadVersion;
        seenBoardVersion = SimpleFeedCache.boardVersion();
        boolean hasBoard = fresh.snap != null && fresh.snap.board != null;
        if (!hasBoard && !allItems.isEmpty()) return;

        List<SimpleFeedModel.FeedItem> freshItems = fresh.items;
        if (fresh.projects != null && !fresh.projects.isEmpty()) {
            projectOptions = fresh.projects;
        }
        if (fresh.snap != null && fresh.snap.me != null) {
            JSONObject profile = fresh.snap.me.optJSONObject("profile");
            if (profile != null) a.applyProfileAvatar(profile);
        }
        if (searchHintLabel != null) {
            searchHintLabel.setText(SimpleSearchActivity.homeSearchHint(a, a.session, freshItems));
        }

        // 1. Immediately update bottom-bar & sub-tab unread bubbles
        List<SimpleFeedModel.ProjectOption> effectiveProjects = resolveEffectiveProjects();
        Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(a, a.session);
        Set<String> visibleProjIds = UiModeStore.resolveVisibleProjectIds(effectiveProjects, hidden);
        boolean allProjectsHidden = visibleProjIds.contains(UiModeStore.HIDDEN_SENTINEL_NONE);
        String feedScope = UiModeStore.getFeedScope(a, a.session);
        Set<String> selectedAssignees = UiModeStore.getSelectedFeedAssignees(a, a.session);
        String currentUser = a.session != null && a.session.user != null ? a.session.user : "";
        latestHomeBadge = SimpleFeedModel.computeHomeBadge(freshItems, visibleProjIds, selectedAssignees, allProjectsHidden, feedScope, currentUser);
        latestHomeBadgeBoardRef = fresh.snap != null ? fresh.snap.board : null; latestHomeBadgeReadVer = SimpleFeedCache.localReadVersion();
        a.applyBadges(); updateChannelTabBadges(freshItems, visibleProjIds, selectedAssignees, allProjectsHidden, feedScope, currentUser);

        // 2. Immediately update visible cards' unread markers, status badges & counts IN PLACE
        long nowMs = System.currentTimeMillis();
        Map<String, SimpleFeedModel.FeedItem> freshByKey = new HashMap<>(freshItems.size());
        for (SimpleFeedModel.FeedItem it : freshItems) {
            if (it != null) freshByKey.put(it.stableKey(), it);
        }
        int handledCount = 0;
        for (Map.Entry<String, ZhihuReviewCardView.LiveStateHandle> entry : renderedCardHandles.entrySet()) {
            ZhihuReviewCardView.LiveStateHandle handle = entry.getValue();
            if (handle == null) continue;
            SimpleFeedModel.FeedItem updated = freshByKey.get(entry.getKey());
            if (updated != null) {
                handle.updateInPlace(a, updated, nowMs);
            } else {
                handle.markHandled(a);
                handledCount++;
            }
        }
        autoApproval.refresh(freshItems, dynamicBody);

        // 3. Auto-apply at top or on Home resume; otherwise offer non-intrusive refresh pill
        List<SimpleFeedModel.FeedItem> freshVisible = allProjectsHidden
                ? Collections.emptyList()
                : SimpleFeedModel.filterItems(
                        freshItems, visibleProjIds, selectedAssignees, selectedChannel, "", nowMs, feedScope, currentUser);
        int scrollY = scroll != null ? scroll.getScrollY() : 0;
        boolean searching = searchQuery != null && !searchQuery.trim().isEmpty();
        FeedAutoSyncPolicy.Decision decision = FeedAutoSyncPolicy.evaluate(
                knownItemFingerprints, pagedVisible, freshVisible, handledCount,
                scrollY, Ui.dp(a, 24), fromResume, searching);
        if (decision.autoApply) {
            pendingSyncFeed = null;
            hideSyncBanner();
            applyParsedFeed(fresh);
        } else if (decision.showNewItemsBanner) {
            pendingSyncFeed = fresh;
            showSyncBanner(a.getString(R.string.simple_sync_new_items, decision.newOrUpdatedCount));
        } else if (decision.showListUpdatedBanner) {
            pendingSyncFeed = fresh;
            showSyncBanner(a.getString(R.string.simple_sync_list_updated));
        } else {
            pendingSyncFeed = fresh;
            hideSyncBanner();
        }
    }

    private static ParsedFeed parseSnapshotOffMain(
            SimpleFeedCache.Snapshot data, AccountSession session, String curProjId, String curProjName) {
        List<SimpleFeedModel.FeedItem> items = mergeBoardAndBootstrap(data.board, data.boot, curProjId, curProjName);
        List<SimpleFeedModel.ProjectOption> projects;
        if (data.board != null) {
            projects = SimpleFeedModel.extractPendingProjects(data.board, items);
        } else {
            List<SimpleFeedModel.ProjectOption> known = SimpleFeedCache.knownProjects(session);
            projects = (known != null && !known.isEmpty())
                    ? known
                    : SimpleFeedModel.extractPendingProjects(null, items);
        }
        return new ParsedFeed(data, items, projects);
    }

    private void applyParsedFeed(ParsedFeed parsed) { applyParsedFeed(parsed, false); }

    private void applyParsedFeed(ParsedFeed parsed, boolean preserveScroll) {
        seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
        seenLocalReadVersion = SimpleFeedCache.localReadVersion;
        seenBoardVersion = SimpleFeedCache.boardVersion();
        boolean hasBoard = parsed.snap != null && parsed.snap.board != null;
        if (hasBoard || allItems.isEmpty()) allItems = parsed.items;
        if (hasBoard || projectOptions.isEmpty() || parsed.projects.size() > projectOptions.size()) projectOptions = parsed.projects;
        if (parsed.snap != null && parsed.snap.me != null) {
            JSONObject profile = parsed.snap.me.optJSONObject("profile");
            if (profile != null) a.applyProfileAvatar(profile);
        }
        paint(preserveScroll);
    }

    private void applySnapshot(SimpleFeedCache.Snapshot data, String curProjId, String curProjName) {
        applySnapshot(data, curProjId, curProjName, false);
    }

    private void applySnapshot(SimpleFeedCache.Snapshot data, String curProjId, String curProjName, boolean preserveScroll) {
        applyParsedFeed(parseSnapshotOffMain(data, a.session, curProjId, curProjName), preserveScroll);
    }

    /**
     * Merges cross-project {@code /api/me/board} with current-project {@code /api/bootstrap}
     * ({@code needs_you}) following Desktop {@code Needs you} rules:
     * <ul>
     *   <li>When {@code board} is present ({@code projects[]} returned by server), {@code board} is
     *       authoritative (exact {@code store.NeedsCards} + {@code store.AssignedTo} + server
     *       {@code new} unread flags); matching current-project items are enriched in-place with
     *       {@code boot}'s richer media/notes/excerpts WITHOUT overwriting {@code unread} and
     *       WITHOUT blindly appending stale or auto-grouped duplicate {@code boot} rows.</li>
     *   <li>When {@code board} is unavailable ({@code null}), gracefully falls back to {@code boot}.</li>
     * </ul>
     */
    static List<SimpleFeedModel.FeedItem> mergeBoardAndBootstrap(
            JSONObject board, JSONObject boot, String curProjId, String curProjName) {
        List<SimpleFeedModel.FeedItem> boardItems = SimpleFeedModel.parseBoard(board);
        boolean hasAuthoritativeBoard = board != null && board.optJSONArray("projects") != null;
        if (!hasAuthoritativeBoard) {
            return SimpleFeedModel.parseBootstrapNeeds(boot, curProjId, curProjName);
        }
        List<SimpleFeedModel.FeedItem> bootItems = SimpleFeedModel.parseBootstrapNeeds(boot, curProjId, curProjName);
        if (boardItems.isEmpty() || bootItems.isEmpty()) {
            return boardItems;
        }

        Map<String, SimpleFeedModel.FeedItem> bootByUid = new HashMap<>();
        for (SimpleFeedModel.FeedItem b : bootItems) {
            if (!b.unitUid.isEmpty()) bootByUid.put(b.unitUid, b);
            if (b.isAutoGroup()) {
                for (String mUid : b.groupMemberUids) {
                    if (mUid != null && !mUid.isEmpty()) {
                        bootByUid.putIfAbsent(mUid, b);
                    }
                }
            }
        }
        // Also index individual raw needs_you unit entries by UID so auto_group primary units get media
        org.json.JSONArray rawNeeds = boot == null ? null : boot.optJSONArray("needs_you");
        if (rawNeeds != null) {
            JSONObject stubProj = new JSONObject();
            try {
                stubProj.put("id", curProjId == null ? "" : curProjId)
                        .put("name", curProjName == null ? "" : curProjName);
            } catch (org.json.JSONException ignored) {}
            for (int i = 0; i < rawNeeds.length(); i++) {
                JSONObject raw = rawNeeds.optJSONObject(i);
                if (raw == null) continue;
                String uid = SimpleFeedModel.extractUnitUid(raw);
                if (!uid.isEmpty() && !bootByUid.containsKey(uid)) {
                    String gk = "decision".equalsIgnoreCase(raw.optString("type")) ? "decision" : "review";
                    SimpleFeedModel.FeedItem single = SimpleFeedModel.fromBoardItem(stubProj, raw, gk);
                    if (single != null) bootByUid.put(uid, single);
                }
            }
        }

        List<SimpleFeedModel.FeedItem> merged = new ArrayList<>(boardItems.size());
        for (SimpleFeedModel.FeedItem item : boardItems) {
            if (curProjId != null && curProjId.equals(item.projectId)
                    && (item.isUnit() || item.isAutoGroup())) {
                SimpleFeedModel.FeedItem rich = bootByUid.get(item.unitUid);
                if (rich == null && item.isAutoGroup()) {
                    for (String mUid : item.groupMemberUids) {
                        rich = bootByUid.get(mUid);
                        if (rich != null) break;
                    }
                }
                merged.add(rich != null ? item.enrichFrom(rich) : item);
            } else {
                merged.add(item);
            }
        }
        return merged;
    }

    private void fetchAllNodesForAllScope() {
        if (a == null || a.api == null || a.session == null) return;
        loadingAllNodes = true;
        final ArkClient client = a.api;
        final String pid = a.session.projectId;
        final String pname = a.session.projectName;
        Async.run(a, Async.get(client, "/api/units?limit=120&slim=1&sort=updated"), res -> {
            loadingAllNodes = false;
            org.json.JSONArray arr = res == null ? null : res.optJSONArray("items");
            if (arr == null && res != null) arr = res.optJSONArray("units");
            List<SimpleFeedModel.FeedItem> parsed = new ArrayList<>();
            JSONObject stubProj = new JSONObject();
            try { stubProj.put("id", pid).put("name", pname); } catch (org.json.JSONException ignored) {}
            for (int i = 0; arr != null && i < arr.length(); i++) {
                JSONObject u = arr.optJSONObject(i);
                if (u == null) continue;
                SimpleFeedModel.FeedItem item = SimpleFeedModel.fromBoardItem(stubProj, u, "unit");
                if (item != null) parsed.add(item);
            }
            extraAllNodes = parsed;
            if (UiModeStore.FEED_SCOPE_ALL.equals(UiModeStore.getFeedScope(a, a.session)) && dynamicBody != null) {
                paintDynamicBody(true);
            }
        }, err -> loadingAllNodes = false);
    }

    private static List<SimpleFeedModel.FeedItem> mergeWithExtraNodes(
            List<SimpleFeedModel.FeedItem> base, List<SimpleFeedModel.FeedItem> extra) {
        List<SimpleFeedModel.FeedItem> out = new ArrayList<>(base.size() + extra.size());
        Set<String> seen = new LinkedHashSet<>();
        for (SimpleFeedModel.FeedItem it : base) {
            out.add(it);
            if (!it.unitUid.isEmpty()) seen.add(it.projectId + "\n" + it.unitUid);
            for (String mUid : it.groupMemberUids) {
                if (mUid != null && !mUid.isEmpty()) {
                    seen.add(it.projectId + "\n" + mUid);
                }
            }
        }
        for (SimpleFeedModel.FeedItem it : extra) {
            String key = it.projectId + "\n" + it.unitUid;
            if (!it.unitUid.isEmpty() && !seen.contains(key)) {
                seen.add(key);
                out.add(it);
            }
        }
        return out;
    }

    private void ensureChromeInitialized() {
        if (searchBarHost != null && channelTabsHost != null && dynamicBody != null
                && stickyHeader.getChildCount() >= 2 && content.getChildCount() >= 1
                && content.getChildAt(0) == dynamicBody) {
            return;
        }
        stickyHeader.removeAllViews();
        stickyHeader.setTranslationY(0f);
        searchBarCollapsed = false;
        headerScrollState.reset(false);
        searchBarExpandedHeight = 0;
        lastBaseHeaderHeight = 0;
        if (searchBarAnimator != null) {
            searchBarAnimator.cancel();
            searchBarAnimator = null;
        }
        searchBarHost = buildZhihuSearchBar();
        searchBarHost.setClickable(true);
        stickyHeader.addView(AdaptiveLayout.centered(searchBarHost, AdaptiveWidth.Column.READING), Ui.lp(Ui.MATCH, Ui.WRAP));

        channelTabsHost = buildChannelTabsBar();
        channelTabsHost.setClickable(true);
        stickyHeader.addView(AdaptiveLayout.centered(channelTabsHost, AdaptiveWidth.Column.READING), Ui.lp(Ui.MATCH, Ui.WRAP));

        if (syncBannerBar != null) {
            if (syncBannerBar.getParent() instanceof android.view.ViewGroup) {
                ((android.view.ViewGroup) syncBannerBar.getParent()).removeView(syncBannerBar);
            }
            stickyHeader.addView(syncBannerBar, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        content.setDescendantFocusability(android.view.ViewGroup.FOCUS_BLOCK_DESCENDANTS);
        content.removeAllViews();
        scroll.setClipToPadding(false);
        int estHeaderH = Ui.dp(a, 98);
        content.setPadding(0, estHeaderH, 0, Ui.dp(a, 36));
        lastProgressOffsetH = -1; pendingProgressOffsetH = -1;

        dynamicBody = Ui.column(a);
        dynamicBody.setDescendantFocusability(android.view.ViewGroup.FOCUS_BLOCK_DESCENDANTS);
        content.setClipChildren(true);
        content.addView(dynamicBody, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Keep dynamicBody at least viewport-tall so horizontal swipes work even on short/empty tabs
        scroll.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> syncDynamicBodyMinHeight());
        stickyHeader.post(new FeedOp(this, 6));
        scroll.post(new FeedOp(this, 7));
    }

    private void syncHeaderPadding() {
        if (searchBarHost == null || channelTabsHost == null) return;
        int sh = searchBarHost.getHeight(), ch = channelTabsHost.getHeight();
        if (sh > 0) searchBarExpandedHeight = sh;
        int totalH = sh + ch;
        if (totalH <= 0) return;
        if (totalH != lastBaseHeaderHeight) {
            lastBaseHeaderHeight = totalH;
            content.setPadding(0, totalH, 0, Ui.dp(a, 36));
            syncProgressOffset(searchBarCollapsed ? ch : totalH);
            syncDynamicBodyMinHeight();
        }
        if (searchBarCollapsed && searchBarExpandedHeight > 0
                && (searchBarAnimator == null || !searchBarAnimator.isRunning())) {
            stickyHeader.setTranslationY(-searchBarExpandedHeight);
        }
    }

    private void syncProgressOffset(int visibleHeaderH) {
        int h = visibleHeaderH > 0 ? visibleHeaderH : Ui.dp(a, 98);
        if (h == lastProgressOffsetH) return;
        if (scroll != null && scroll.getScrollY() > Ui.dp(a, 4)) { pendingProgressOffsetH = h; return; }
        lastProgressOffsetH = h; pendingProgressOffsetH = -1;
        refresher.setProgressViewOffset(false, h - Ui.dp(a, 6), h + Ui.dp(a, 46));
    }

    private void syncDynamicBodyMinHeight() {
        if (dynamicBody == null || scroll == null) return;
        int minH = Math.max(Ui.dp(a, 240), scroll.getHeight() - (lastBaseHeaderHeight > 0 ? lastBaseHeaderHeight : Ui.dp(a, 98)));
        if (dynamicBody.getMinimumHeight() != minH) dynamicBody.setMinimumHeight(minH);
    }

    /**
     * Smoothly collapses/expands the top search bar via GPU {@code translationY} without mutating
     * layout heights, so {@link #scroll} never shifts under the user's finger or bounces when
     * scrolling slowly past the distance threshold.
     */
    private void setSearchBarCollapsed(boolean collapsed) {
        if (searchBarHost == null || searchBarCollapsed == collapsed) return;
        final int collapseDist = searchBarExpandedHeight > 0
                ? searchBarExpandedHeight
                : (searchBarHost.getHeight() > 0 ? searchBarHost.getHeight() : Ui.dp(a, 54));
        searchBarExpandedHeight = collapseDist;
        searchBarCollapsed = collapsed;
        headerScrollState.reset(collapsed);
        if (channelTabsHost != null && channelTabsHost.getHeight() > 0) {
            syncProgressOffset(collapsed ? channelTabsHost.getHeight() : lastBaseHeaderHeight);
        }
        if (searchBarAnimator != null) searchBarAnimator.cancel();
        if (!collapsed) {
            searchBarHost.setVisibility(View.VISIBLE);
        }
        float fromY = stickyHeader.getTranslationY();
        float toY = collapsed ? -collapseDist : 0f;
        searchBarAnimator = android.animation.ValueAnimator.ofFloat(fromY, toY);
        searchBarAnimator.setDuration(180L);
        searchBarAnimator.setInterpolator(new android.view.animation.DecelerateInterpolator(1.5f));
        searchBarAnimator.addUpdateListener(anim -> {
            if (stickyHeader == null || searchBarHost == null) return;
            float ty = (float) anim.getAnimatedValue();
            stickyHeader.setTranslationY(ty);
            float frac = collapseDist > 0
                    ? Math.min(1f, Math.max(0f, 1f + ty / collapseDist))
                    : (collapsed ? 0f : 1f);
            searchBarHost.setAlpha(frac);
        });
        searchBarAnimator.addListener(new android.animation.AnimatorListenerAdapter() {
            @Override
            public void onAnimationEnd(android.animation.Animator animation) {
                if (searchBarHost == null) return;
                if (searchBarCollapsed) {
                    stickyHeader.setTranslationY(-collapseDist);
                    searchBarHost.setAlpha(0f);
                    searchBarHost.setVisibility(View.INVISIBLE);
                } else {
                    stickyHeader.setTranslationY(0f);
                    searchBarHost.setAlpha(1f);
                    searchBarHost.setVisibility(View.VISIBLE);
                }
            }
        });
        searchBarAnimator.start();

        if (compactSearchIcon != null) {
            compactSearchIcon.animate().cancel();
            if (collapsed) {
                compactSearchIcon.setVisibility(View.VISIBLE);
                compactSearchIcon.setAlpha(0f);
                compactSearchIcon.animate().alpha(1f).setDuration(150L).start();
            } else {
                compactSearchIcon.animate().alpha(0f).setDuration(120L)
                        .withEndAction(() -> {
                            if (compactSearchIcon != null && !searchBarCollapsed) {
                                compactSearchIcon.setVisibility(View.GONE);
                            }
                        }).start();
            }
        }
    }

    private void openStandaloneSearch(String prefillQuery) {
        String hint = SimpleSearchActivity.homeSearchHint(a, a.session, allItems);
        a.startActivity(SimpleSearchActivity.intent(a, prefillQuery, hint));
    }

    private int currentChannelIndex() {
        for (int i = 0; i < CHANNELS.length; i++) {
            if (CHANNELS[i].equals(selectedChannel)) return i;
        }
        return 0;
    }

    private void scrollChannelTabIntoView(int idx) {
        if (channelScroller == null || idx < 0 || idx >= channelTabViews.length) return;
        View tab = channelTabViews[idx];
        if (tab == null) return;
        channelScroller.post(() -> {
            if (channelScroller == null || tab.getWidth() <= 0) return;
            int targetX = tab.getLeft() - (channelScroller.getWidth() - tab.getWidth()) / 2;
            channelScroller.smoothScrollTo(Math.max(0, targetX), 0);
        });
    }

    /**
     * Switches to {@code targetIndex} with a smooth directional slide transition
     * ({@code dir > 0} slides content left-to-right-incoming for moving to a tab on the right;
     * {@code dir < 0} slides right-to-left-incoming for moving to a tab on the left).
     */
    private void switchToChannelAnimated(int targetIndex, int dir) {
        if (targetIndex < 0 || targetIndex >= CHANNELS.length) return;
        String nextChannel = CHANNELS[targetIndex];
        if (nextChannel.equals(selectedChannel)) return;
        com.masteryip.arkstudio.model.AssistantNoticesModel.clearAll();
        if (dynamicBody == null) {
            selectedChannel = nextChannel;
            updateChannelTabStyles();
            scrollChannelTabIntoView(targetIndex);
            paintDynamicBody();
            return;
        }
        final int direction = dir == 0 ? (targetIndex > currentChannelIndex() ? 1 : -1) : (dir > 0 ? 1 : -1);
        final float width = Math.max(dynamicBody.getWidth(), a.getResources().getDisplayMetrics().widthPixels);
        final float exitOffset = -direction * Math.min(width * 0.28f, Ui.dp(a, 110));
        final float enterOffset = direction * Math.min(width * 0.24f, Ui.dp(a, 96));

        channelAnimating = true;
        dynamicBody.animate().cancel();
        dynamicBody.animate()
                .translationX(exitOffset)
                .alpha(0f)
                .setDuration(90L)
                .setInterpolator(new android.view.animation.AccelerateInterpolator(1.2f))
                .withEndAction(() -> {
                    if (a.isFinishing() || a.isDestroyed() || dynamicBody == null) {
                        channelAnimating = false;
                        return;
                    }
                    selectedChannel = nextChannel;
                    absorbPendingSyncFeed();
                    updateChannelTabStyles();
                    scrollChannelTabIntoView(targetIndex);
                    paintDynamicBody();
                    dynamicBody.setTranslationX(enterOffset);
                    dynamicBody.setAlpha(0f);
                    dynamicBody.animate()
                            .translationX(0f)
                            .alpha(1f)
                            .setDuration(175L)
                            .setInterpolator(new android.view.animation.DecelerateInterpolator(1.6f))
                            .withEndAction(() -> channelAnimating = false)
                            .start();
                })
                .start();
    }

    /**
     * High-responsiveness horizontal swipe wrapper sitting ABOVE {@link #refresher} and
     * {@link #scroll} using screen coordinates ({@code getRawX/Y}) so translating
     * {@link #dynamicBody} never distorts touch deltas or fling velocity, and natural diagonal
     * thumb swipes switch sub-tabs effortlessly without fighting vertical scroll.
     */
    private final class SwipeChannelFrame extends FrameLayout {
        private final float touchSlop, horizSlop, flingVelocityThreshold;
        private float downRawX, downRawY;
        private boolean dragging, decidedVertical;
        private android.view.VelocityTracker velocityTracker;

        SwipeChannelFrame(android.content.Context context) {
            super(context);
            android.view.ViewConfiguration vc = android.view.ViewConfiguration.get(context);
            this.touchSlop = vc.getScaledTouchSlop();
            this.horizSlop = Math.max(Ui.dp(context, 10), touchSlop * 1.1f);
            this.flingVelocityThreshold = Ui.dp(context, 180);
        }

        private boolean canSwipeChannels() {
            return !channelAnimating && dynamicBody != null && searchQuery.trim().isEmpty()
                    && (refresher == null || !refresher.isRefreshing());
        }

        private boolean hasChannelTarget(float dx) {
            int curIdx = currentChannelIndex();
            return (dx < 0 && curIdx < CHANNELS.length - 1) || (dx > 0 && curIdx > 0);
        }

        private void trackRawVelocity(android.view.MotionEvent ev) {
            if (velocityTracker == null) return;
            android.view.MotionEvent copy = android.view.MotionEvent.obtain(ev);
            copy.setLocation(ev.getRawX(), ev.getRawY());
            velocityTracker.addMovement(copy);
            copy.recycle();
        }

        @Override
        public boolean onInterceptTouchEvent(android.view.MotionEvent ev) {
            if (!canSwipeChannels()) return false;
            int action = ev.getActionMasked();
            switch (action) {
                case android.view.MotionEvent.ACTION_DOWN:
                    downRawX = ev.getRawX();
                    downRawY = ev.getRawY();
                    dragging = false;
                    decidedVertical = false;
                    recycleVelocity();
                    velocityTracker = android.view.VelocityTracker.obtain();
                    trackRawVelocity(ev);
                    return false;
                case android.view.MotionEvent.ACTION_MOVE: {
                    trackRawVelocity(ev);
                    if (decidedVertical) return false;
                    float dx = ev.getRawX() - downRawX;
                    float dy = ev.getRawY() - downRawY;
                    float absX = Math.abs(dx);
                    float absY = Math.abs(dy);
                    if (absX > horizSlop && absX > absY * 1.45f && hasChannelTarget(dx)) {
                        dragging = true;
                        if (getParent() != null) getParent().requestDisallowInterceptTouchEvent(true);
                        return true;
                    }
                    if (absY > touchSlop * 0.75f && absY >= absX) {
                        decidedVertical = true;
                        return false;
                    }
                    return false;
                }
                case android.view.MotionEvent.ACTION_UP:
                case android.view.MotionEvent.ACTION_CANCEL:
                    dragging = false;
                    decidedVertical = false;
                    recycleVelocity();
                    return false;
                default:
                    return false;
            }
        }

        @Override
        public boolean onTouchEvent(android.view.MotionEvent ev) {
            if (!canSwipeChannels()) return super.onTouchEvent(ev);
            int action = ev.getActionMasked();
            if (velocityTracker == null && action != android.view.MotionEvent.ACTION_UP
                    && action != android.view.MotionEvent.ACTION_CANCEL) {
                velocityTracker = android.view.VelocityTracker.obtain();
            }
            trackRawVelocity(ev);

            switch (action) {
                case android.view.MotionEvent.ACTION_DOWN:
                    downRawX = ev.getRawX();
                    downRawY = ev.getRawY();
                    dragging = false;
                    decidedVertical = false;
                    return true;
                case android.view.MotionEvent.ACTION_MOVE: {
                    float dx = ev.getRawX() - downRawX;
                    float dy = ev.getRawY() - downRawY;
                    if (!dragging) {
                        if (Math.abs(dx) > horizSlop && Math.abs(dx) > Math.abs(dy) * 1.45f && hasChannelTarget(dx)) {
                            dragging = true;
                            if (getParent() != null) getParent().requestDisallowInterceptTouchEvent(true);
                        } else if (Math.abs(dy) > touchSlop * 0.75f && Math.abs(dy) >= Math.abs(dx)) {
                            decidedVertical = true;
                            return false;
                        } else {
                            return true;
                        }
                    }
                    int curIdx = currentChannelIndex();
                    boolean hasTarget = (dx < 0 && curIdx < CHANNELS.length - 1)
                            || (dx > 0 && curIdx > 0);
                    float factor = hasTarget ? 0.68f : 0.18f;
                    dynamicBody.animate().cancel();
                    dynamicBody.setTranslationX(dx * factor);
                    if (hasTarget) {
                        float w = Math.max(getWidth(), 1);
                        float fade = Math.min(0.24f, Math.abs(dx) / (w * 1.6f));
                        dynamicBody.setAlpha(1f - fade);
                    }
                    return true;
                }
                case android.view.MotionEvent.ACTION_UP:
                case android.view.MotionEvent.ACTION_CANCEL: {
                    float dx = ev.getRawX() - downRawX;
                    float vx = 0f;
                    if (velocityTracker != null) {
                        velocityTracker.computeCurrentVelocity(1000);
                        vx = velocityTracker.getXVelocity();
                    }
                    recycleVelocity();
                    boolean wasDragging = dragging;
                    dragging = false;
                    decidedVertical = false;
                    if (getParent() != null) {
                        getParent().requestDisallowInterceptTouchEvent(false);
                    }
                    if (!wasDragging) return super.onTouchEvent(ev);

                    int curIdx = currentChannelIndex();
                    float distThreshold = Math.min(Math.max(getWidth() * 0.14f, Ui.dp(a, 38)), Ui.dp(a, 64));
                    boolean goNext = (dx <= -distThreshold || (vx <= -flingVelocityThreshold && dx < -horizSlop))
                            && curIdx < CHANNELS.length - 1;
                    boolean goPrev = (dx >= distThreshold || (vx >= flingVelocityThreshold && dx > horizSlop))
                            && curIdx > 0;
                    if (action == android.view.MotionEvent.ACTION_UP && (goNext || goPrev)) {
                        switchToChannelAnimated(goNext ? curIdx + 1 : curIdx - 1, goNext ? 1 : -1);
                    } else {
                        dynamicBody.animate().cancel();
                        dynamicBody.animate()
                                .translationX(0f)
                                .alpha(1f)
                                .setDuration(150L)
                                .setInterpolator(new android.view.animation.DecelerateInterpolator())
                                .start();
                    }
                    return true;
                }
                default:
                    return super.onTouchEvent(ev);
            }
        }

        private void recycleVelocity() {
            if (velocityTracker != null) {
                velocityTracker.recycle();
                velocityTracker = null;
            }
        }
    }

    /** Authentic Zhihu Home top bar: {@code ≡} project filter + {@code #0066FF} capsule search trigger opening standalone Search. */
    private LinearLayout buildZhihuSearchBar() {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        bar.setPadding(Ui.dp(a, 10), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 6));

        // Left rounded menu icon button (opens unified Simple Quick Menu & Scope sheet)
        FrameLayout menuWrap = new FrameLayout(a);
        menuWrap.setContentDescription(a.getString(R.string.simple_quick_menu_title));
        ImageView burger = new ImageView(a);
        burger.setImageResource(R.drawable.ic_zhihu_menu);
        burger.setColorFilter(ZhihuReviewCardView.zhihuTitle(a));
        burger.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        menuWrap.addView(burger, new FrameLayout.LayoutParams(
                Ui.dp(a, 21), Ui.dp(a, 21), Gravity.CENTER));
        filterActiveDot = Ui.unreadDot(a, ZhihuReviewCardView.zhihuBlue(a), false);
        filterActiveDot.setVisibility(
                UiModeStore.hasActiveFeedFilters(a, a.session) ? View.VISIBLE : View.GONE);
        FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                Ui.dp(a, 7), Ui.dp(a, 7), Gravity.TOP | Gravity.END);
        dotLp.setMargins(0, Ui.dp(a, 6), Ui.dp(a, 5), 0);
        menuWrap.addView(filterActiveDot, dotLp);
        Ui.clickable(menuWrap, new FeedOp(this, 4));
        bar.addView(menuWrap, Ui.margins(a, Ui.dp(a, 38), Ui.dp(a, 38), 0, 0, 8, 0));

        // Theme-aware Zhihu capsule search trigger (launches standalone SimpleSearchActivity)
        LinearLayout capsule = Ui.row(a);
        capsule.setGravity(Gravity.CENTER_VERTICAL);
        GradientDrawable capsuleBg = new GradientDrawable();
        capsuleBg.setColor(Ui.isDark(a) ? Ui.color(a, R.color.ark_input) : ZhihuReviewCardView.zhihuSurface(a));
        capsuleBg.setCornerRadius(Ui.dp(a, 999));
        int searchBorder = ColorUtils.setAlphaComponent(
                Ui.color(a, R.color.ark_blue), Ui.isDark(a) ? 185 : 215);
        capsuleBg.setStroke(Math.max(2, Ui.dp(a, 1.3f)), searchBorder);
        capsule.setBackground(capsuleBg);
        capsule.setPadding(Ui.dp(a, 12), Ui.dp(a, 3), Ui.dp(a, 3), Ui.dp(a, 3));

        ImageView searchIcon = new ImageView(a);
        searchIcon.setImageResource(R.drawable.ic_web_search);
        searchIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(a));
        capsule.addView(searchIcon, Ui.margins(a, Ui.dp(a, 15), Ui.dp(a, 15), 0, 0, 7, 0));

        searchHintLabel = Ui.oneLine(Ui.label(a,
                SimpleSearchActivity.homeSearchHint(a, a.session, allItems),
                13.5f, ZhihuReviewCardView.zhihuMuted(a), false));
        searchHintLabel.setEllipsize(android.text.TextUtils.TruncateAt.END);
        searchHintLabel.setGravity(Gravity.CENTER_VERTICAL);
        capsule.addView(searchHintLabel, Ui.lp(0, Ui.dp(a, 32), 1f));

        // ARK logo blue "搜索" pill anchored inside right edge
        TextView searchBtn = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_search_btn),
                12.5f, Color.WHITE, true));
        searchBtn.setGravity(Gravity.CENTER);
        searchBtn.setBackground(Ui.rounded(Ui.primaryBtn(a), 0, a, 999));
        searchBtn.setPadding(Ui.dp(a, 14), 0, Ui.dp(a, 14), 0);
        Ui.clickable(searchBtn, openSearchOp);
        capsule.addView(searchBtn, Ui.lp(Ui.WRAP, Ui.dp(a, 30)));

        Ui.clickable(capsule, openSearchOp);
        bar.addView(capsule, Ui.lp(0, Ui.dp(a, 38), 1f));
        return bar;
    }

    private void paint() { paint(false); }

    private void paint(boolean preserveScroll) { ensureChromeInitialized(); paintDynamicBody(preserveScroll); }

    private void paintDynamicBody() { paintDynamicBody(false); }

    private void paintDynamicBody(boolean preserveScroll) {
        if (dynamicBody == null) return;
        final int gen = ++paintGeneration;
        final int savedScrollY = (preserveScroll && scroll != null) ? scroll.getScrollY() : 0;
        final int prevRendered = preserveScroll ? pagedRendered : 0;
        pendingRestoreY = -1;
        dynamicBody.removeAllViews();
        updateChannelTabStyles();

        boolean waterfall = UiModeStore.LAYOUT_WATERFALL.equals(UiModeStore.getFeedLayout(a, a.session));
        boolean lightStream = !waterfall && !Ui.isDark(a);
        int canvasBg = waterfall
                ? XiaohongshuCardView.xhsCanvas(a)
                : (lightStream ? ZhihuReviewCardView.zhihuSurface(a) : ZhihuReviewCardView.zhihuCanvas(a));
        scroll.setBackgroundColor(canvasBg);
        content.setBackgroundColor(canvasBg);

        List<SimpleFeedModel.ProjectOption> effectiveProjects = resolveEffectiveProjects();
        Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(a, a.session);
        Set<String> visibleProjIds = UiModeStore.resolveVisibleProjectIds(effectiveProjects, hidden);
        int visibleProjectCount = 0;
        for (SimpleFeedModel.ProjectOption opt : effectiveProjects) {
            if (!hidden.contains(opt.id)) visibleProjectCount++;
        }
        boolean allProjectsHidden = !effectiveProjects.isEmpty() && visibleProjectCount == 0;
        boolean projectsFiltered = !effectiveProjects.isEmpty() && visibleProjectCount < effectiveProjects.size();
        long nowMs = System.currentTimeMillis();
        String feedScope = UiModeStore.getFeedScope(a, a.session);
        Set<String> selectedAssignees = UiModeStore.getSelectedFeedAssignees(a, a.session);
        String currentUser = a.session != null && a.session.user != null ? a.session.user : "";

        if (filterActiveDot != null) {
            filterActiveDot.setVisibility(
                    UiModeStore.hasActiveFeedFilters(a, a.session) ? View.VISIBLE : View.GONE);
        }
        if (searchHintLabel != null) {
            searchHintLabel.setText(SimpleSearchActivity.homeSearchHint(a, a.session, allItems));
        }

        String trimmedQuery = searchQuery == null ? "" : searchQuery.trim();
        boolean searching = !trimmedQuery.isEmpty();

        // 1. Unread ticker row (newest unread item within visible project & assignee scope)
        SimpleFeedModel.FeedItem newestUnread = findNewestUnread(
                visibleProjIds, selectedAssignees, allProjectsHidden, currentUser);
        if (newestUnread != null && !searching) {
            dynamicBody.addView(buildUnreadTicker(newestUnread), Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        // Light reading stream uses a crisp 1dp hairline instead of a chunky gray gap; dark/waterfall keep subtle band
        View band = new View(a);
        if (lightStream) {
            band.setBackgroundColor(ZhihuReviewCardView.zhihuHairline(a));
            dynamicBody.addView(band, Ui.lp(Ui.MATCH, Math.max(1, Ui.dp(a, 1))));
        } else {
            band.setBackgroundColor(canvasBg);
            dynamicBody.addView(band, Ui.lp(Ui.MATCH, Ui.dp(a, 8)));
        }

        // 2. Filtered feed items:
        //    - When searching: global search across ALL nodes (ignores project, assignee, scope & channel filters)
        //    - When browsing: respects project filter, assignee filter, feed scope & channel tab
        List<SimpleFeedModel.FeedItem> sourceItems = allItems;
        if (searching || UiModeStore.FEED_SCOPE_ALL.equals(feedScope)) {
            if (!searching && extraAllNodes.isEmpty() && !loadingAllNodes) {
                fetchAllNodesForAllScope();
            }
            if (!extraAllNodes.isEmpty()) {
                sourceItems = mergeWithExtraNodes(sourceItems, extraAllNodes);
            }
            if (searching && !remoteSearchResults.isEmpty()) {
                sourceItems = FeedRankingAndSearch.mergeWithRemoteSearch(sourceItems, remoteSearchResults, trimmedQuery);
            }
        }
        List<SimpleFeedModel.FeedItem> badgeSource = UiModeStore.FEED_SCOPE_ALL.equals(feedScope)
                ? sourceItems : allItems;
        latestHomeBadge = SimpleFeedModel.computeHomeBadge(
                badgeSource, visibleProjIds, selectedAssignees, allProjectsHidden, feedScope, currentUser);
        SimpleFeedCache.Snapshot curSnap = SimpleFeedCache.peekFast(a.session);
        latestHomeBadgeBoardRef = curSnap != null ? curSnap.board : null;
        latestHomeBadgeReadVer = SimpleFeedCache.localReadVersion();
        a.applyBadges();

        updateChannelTabBadges(badgeSource, visibleProjIds, selectedAssignees, allProjectsHidden, feedScope, currentUser);
        List<SimpleFeedModel.FeedItem> visible = (!searching && allProjectsHidden)
                ? Collections.emptyList()
                : SimpleFeedModel.filterItems(
                        sourceItems, visibleProjIds, selectedAssignees, selectedChannel, trimmedQuery, nowMs, feedScope, currentUser);
        if (searching) {
            String bannerText = remoteSearching
                    ? a.getString(R.string.simple_search_all_nodes_loading)
                    : a.getString(R.string.simple_search_all_nodes_banner, visible.size());
            TextView searchBanner = Ui.oneLine(Ui.mediumLabel(a, bannerText, 12f,
                    ZhihuReviewCardView.zhihuMuted(a)));
            searchBanner.setPadding(Ui.dp(a, 16), Ui.dp(a, 8), Ui.dp(a, 16), Ui.dp(a, 6));
            searchBanner.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
            dynamicBody.addView(searchBanner, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        if (visible.isEmpty()) {
            if (searching && remoteSearching) {
                dynamicBody.addView(ShimmerSkeletonView.listRows(a, 3), Ui.lp(Ui.MATCH, Ui.WRAP));
            } else {
                dynamicBody.addView(buildEmptyState());
            }
            return;
        }
        resetFeedPagination();
        knownItemFingerprints.putAll(FeedAutoSyncPolicy.snapshotFingerprints(visible));
        if (waterfall && !searching) {
            renderXiaohongshuWaterfall(visible);
        } else {
            pagedVisible = visible; pagedWaterfall = false;
            pagedHot = !searching && SimpleFeedModel.FILTER_HOT.equals(selectedChannel);
            pagedShowRecommend = !searching && SimpleFeedModel.FILTER_RECOMMEND.equals(selectedChannel);
            pagedLightStream = lightStream; pagedNowMs = nowMs; pagedCap = FEED_SOFT_CAP;
            feedGrid.reset(1, lightStream);
            appendNextFeedPage();
        }
        if (preserveScroll && prevRendered > pagedRendered) {
            if (prevRendered > pagedCap) pagedCap = prevRendered;
            int target = FeedAutoSyncPolicy.preserveRenderTarget(
                    prevRendered, waterfall ? WATERFALL_INITIAL_PER_COL * 2 : INITIAL_RENDER_BATCH, pagedCap, true);
            while (pagedRendered < target && hasAutoLoadableFeedItems()) appendNextFeedPage();
        }
        if (savedScrollY > 0 && scroll != null) {
            pendingRestoreY = savedScrollY; pendingRestoreGen = gen; scroll.post(restoreScrollRun);
        }
    }

    private void resetFeedPagination() {
        pagedVisible = Collections.emptyList(); pagedRendered = 0; pagedCap = FEED_SOFT_CAP;
        pagedWaterfall = false; pagedHot = false; pagedShowRecommend = false; pagedLightStream = false;
        pagedCols = null; pagedLeftCol = null; pagedRightCol = null;
        pagedLeftRendered = 0; pagedRightRendered = 0; feedLoadMoreFooter = null;
        renderedCardHandles.clear(); knownItemFingerprints.clear();
    }

    private boolean hasAutoLoadableFeedItems() {
        if (dynamicBody == null || pagedVisible == null || pagedVisible.isEmpty()) return false;
        return pagedRendered < pagedVisible.size() && pagedRendered < pagedCap;
    }

    private void appendNextFeedPage() {
        if (dynamicBody == null || pagedVisible == null || pagedVisible.isEmpty()) return;
        if (feedLoadMoreFooter != null) {
            dynamicBody.removeView(feedLoadMoreFooter);
            feedLoadMoreFooter = null;
        }
        int limit = Math.min(pagedVisible.size(), pagedCap);
        if (pagedWaterfall) {
            if (pagedCols == null || pagedLeftCol == null || pagedRightCol == null) return;
            int step = pagedRendered == 0 ? WATERFALL_INITIAL_PER_COL : WATERFALL_CHUNK_PER_COL;
            int remSlots = Math.max(0, limit - pagedRendered);
            int leftQuota = Math.min(step, (remSlots + 1) / 2);
            int rightQuota = Math.min(step, remSlots - Math.min(leftQuota, Math.max(0, pagedCols.left.size() - pagedLeftRendered)));
            int leftEnd = Math.min(pagedCols.left.size(), pagedLeftRendered + leftQuota);
            for (int i = pagedLeftRendered; i < leftEnd; i++) {
                SimpleFeedModel.FeedItem it = pagedCols.left.get(i);
                pagedLeftCol.addView(XiaohongshuCardView.create(a, it, openFeedAction(a, it)));
            }
            int rightEnd = Math.min(pagedCols.right.size(), pagedRightRendered + rightQuota);
            for (int i = pagedRightRendered; i < rightEnd; i++) {
                SimpleFeedModel.FeedItem it = pagedCols.right.get(i);
                pagedRightCol.addView(XiaohongshuCardView.create(a, it, openFeedAction(a, it)));
            }
            pagedLeftRendered = leftEnd;
            pagedRightRendered = rightEnd;
            pagedRendered = pagedLeftRendered + pagedRightRendered;
        } else {
            int batch = pagedRendered == 0 ? FIRST_FRAME_RENDER_BATCH
                    : (pagedRendered < INITIAL_RENDER_BATCH ? FIRST_FRAME_RENDER_BATCH : CHUNK_RENDER_BATCH);
            int end = Math.min(limit, pagedRendered + batch);
            if (pagedHot) {
                appendHotRange(pagedVisible, pagedRendered, end, pagedLightStream, pagedNowMs);
            } else {
                appendReadingRange(pagedVisible, pagedRendered, end, pagedShowRecommend, pagedLightStream, pagedNowMs);
            }
            pagedRendered = end;
            if (pagedRendered < Math.min(limit, INITIAL_RENDER_BATCH)) {
                pendingChunkGen = paintGeneration;
                dynamicBody.post(chunkRenderRun);
            }
        }

        int remaining = pagedVisible.size() - pagedRendered;
        if (remaining > 0 && (pagedWaterfall || pagedRendered >= Math.min(limit, INITIAL_RENDER_BATCH))) {
            boolean atSoftCap = pagedRendered >= pagedCap;
            String label = atSoftCap
                    ? a.getString(R.string.simple_history_cap_footer, pagedRendered, pagedVisible.size())
                    : a.getString(R.string.simple_load_more_items, remaining);
            TextView footer = Ui.mediumLabel(a, label, 12.5f,
                    atSoftCap ? ZhihuReviewCardView.zhihuMuted(a) : ZhihuReviewCardView.zhihuBlue(a));
            footer.setGravity(Gravity.CENTER);
            footer.setPadding(Ui.dp(a, 16), Ui.dp(a, 14), Ui.dp(a, 16), Ui.dp(a, 16));
            Ui.clickable(footer, v -> {
                if (pagedRendered >= pagedCap) {
                    pagedCap += FEED_SOFT_CAP;
                }
                appendNextFeedPage();
            });
            dynamicBody.addView(footer, Ui.lp(Ui.MATCH, Ui.WRAP));
            feedLoadMoreFooter = footer;
        }
        autoApproval.onPageRendered(dynamicBody, pagedVisible);
    }

    private void appendHotRange(List<SimpleFeedModel.FeedItem> visible, int start, int end,
                                boolean lightStream, long nowMs) {
        for (int i = start; i < end; i++) {
            SimpleFeedModel.FeedItem it = visible.get(i);
            View card = ZhihuReviewCardView.createHotRow(
                    a, i + 1, it, nowMs, openFeedAction(a, it));
            registerRenderedCard(it, card);
            dynamicBody.addView(card);
            if (lightStream && i + 1 < visible.size()) {
                addLightStreamDivider();
            }
        }
    }

    private void appendReadingRange(List<SimpleFeedModel.FeedItem> visible, int start, int end,
                                    boolean showRecommendBadges, boolean lightStream, long nowMs) {
        for (int i = start; i < end; i++) {
            SimpleFeedModel.FeedItem it = visible.get(i);
            View card = ZhihuReviewCardView.create(
                    a, it, showRecommendBadges, nowMs, openFeedAction(a, it));
            registerRenderedCard(it, card);
            if (feedGrid.add(dynamicBody, card) && lightStream && i + 1 < visible.size()) addLightStreamDivider();
        }
    }

    private void registerRenderedCard(SimpleFeedModel.FeedItem it, View card) {
        if (it == null) return;
        String key = it.stableKey();
        ZhihuReviewCardView.LiveStateHandle handle = ZhihuReviewCardView.liveHandleOf(card);
        if (handle != null) {
            renderedCardHandles.put(key, handle);
        }
    }

    private void addLightStreamDivider() {
        View line = new View(a);
        line.setBackgroundColor(ZhihuReviewCardView.zhihuHairline(a));
        dynamicBody.addView(line, Ui.margins(a, Ui.MATCH, Math.max(1, Ui.dp(a, 1)), 16, 0, 16, 0));
    }

    /** Full-width persistent Zhihu horizontal text channel tabs with crisp 22dp×3dp active underline. */
    private LinearLayout buildChannelTabsBar() {
        LinearLayout strip = Ui.row(a);
        strip.setGravity(Gravity.CENTER_VERTICAL);
        strip.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        strip.setPadding(Ui.dp(a, 10), Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 6));

        HorizontalStripScrollView scroller = new HorizontalStripScrollView(a);
        channelScroller = scroller;
        LinearLayout tabsRow = Ui.row(a);
        tabsRow.setGravity(Gravity.BOTTOM);

        for (int i = 0; i < CHANNELS.length; i++) {
            final int tabIdx = i;
            final String ch = CHANNELS[i];
            boolean active = ch.equals(selectedChannel);
            LinearLayout tab = Ui.column(a);
            channelTabViews[i] = tab;
            tab.setGravity(Gravity.CENTER_HORIZONTAL);
            tab.setMinimumWidth(Ui.dp(a, 48));
            tab.setPadding(Ui.dp(a, 9), Ui.dp(a, 6), Ui.dp(a, 9), Ui.dp(a, 4));

            // Explicit WRAP_CONTENT width is critical inside HorizontalScrollView so text never collapses!
            LinearLayout labelRow = Ui.row(a);
            labelRow.setGravity(Gravity.CENTER_VERTICAL);
            TextView lbl = Ui.label(a, a.getString(CHANNEL_LABELS[i]),
                    active ? 15.5f : 14.5f,
                    active ? ZhihuReviewCardView.zhihuTitle(a) : ZhihuReviewCardView.zhihuMuted(a),
                    active);
            lbl.setSingleLine(true);
            channelLabels[i] = lbl;
            labelRow.addView(lbl, Ui.lp(Ui.WRAP, Ui.WRAP));

            TextView badge = Ui.badgePill(a);
            channelBadges[i] = badge;
            labelRow.addView(badge, Ui.margins(a, Ui.WRAP, Ui.dp(a, 15), 4, 0, 0, 0));

            tab.addView(labelRow, Ui.lp(Ui.WRAP, Ui.WRAP));

            View underline = new View(a);
            int underlineColor = Ui.isDark(a) ? ZhihuReviewCardView.zhihuTitle(a) : ZhihuReviewCardView.zhihuBlue(a);
            underline.setBackground(Ui.rounded(active ? underlineColor : Color.TRANSPARENT, 0, a, 999));
            channelUnderlines[i] = underline;
            tab.addView(underline, Ui.margins(a, Ui.dp(a, 22), Ui.dp(a, 3), 0, 5, 0, 0));

            Ui.clickable(tab, v -> {
                if (!ch.equals(selectedChannel)) {
                    int dir = tabIdx > currentChannelIndex() ? 1 : -1;
                    switchToChannelAnimated(tabIdx, dir);
                }
            });
            tabsRow.addView(tab, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        scroller.addView(tabsRow, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));
        scroller.setOnScrollChangeListener((v, sx, sy, osx, osy) -> channelsScrollX = sx);
        if (channelsScrollX > 0) {
            final int saved = channelsScrollX;
            scroller.post(() -> scroller.scrollTo(saved, 0));
        }
        strip.addView(scroller, Ui.lp(0, Ui.WRAP, 1f));

        // Compact 🔍 search icon that appears on the right edge when scrolling down collapses the search bar
        compactSearchIcon = new ImageView(a);
        compactSearchIcon.setImageResource(R.drawable.ic_web_search);
        compactSearchIcon.setColorFilter(ZhihuReviewCardView.zhihuTitle(a));
        compactSearchIcon.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        compactSearchIcon.setPadding(Ui.dp(a, 8), Ui.dp(a, 6), Ui.dp(a, 6), Ui.dp(a, 6));
        compactSearchIcon.setContentDescription(a.getString(R.string.simple_search_btn));
        compactSearchIcon.setVisibility(searchBarCollapsed ? View.VISIBLE : View.GONE);
        Ui.clickable(compactSearchIcon, openSearchOp);
        strip.addView(compactSearchIcon, Ui.lp(Ui.dp(a, 36), Ui.dp(a, 36)));

        return strip;
    }

    /** Instant (<0.3ms) channel tab highlight update without tearing down the tab strip. */
    private void updateChannelTabStyles() {
        int titleCol = ZhihuReviewCardView.zhihuTitle(a);
        int mutedCol = ZhihuReviewCardView.zhihuMuted(a);
        int underlineCol = Ui.isDark(a) ? titleCol : ZhihuReviewCardView.zhihuBlue(a);
        for (int i = 0; i < CHANNELS.length; i++) {
            boolean active = CHANNELS[i].equals(selectedChannel);
            TextView lbl = channelLabels[i];
            if (lbl != null) {
                lbl.setTextSize(active ? 15.5f : 14.5f);
                lbl.setTextColor(active ? titleCol : mutedCol);
                lbl.setTypeface(null, active ? android.graphics.Typeface.BOLD : android.graphics.Typeface.NORMAL);
            }
            View ul = channelUnderlines[i];
            if (ul != null) {
                ul.setBackground(Ui.rounded(active ? underlineCol : Color.TRANSPARENT, 0, a, 999));
            }
        }
    }

    private List<SimpleFeedModel.ProjectOption> resolveEffectiveProjects() {
        List<SimpleFeedModel.ProjectOption> known = a != null && a.session != null
                ? SimpleFeedCache.knownProjects(a.session) : Collections.emptyList();
        if (known == null || known.isEmpty()) return projectOptions;
        if (projectOptions == null || projectOptions.isEmpty()) return known;
        java.util.Map<String, SimpleFeedModel.ProjectOption> map = new java.util.LinkedHashMap<>();
        for (SimpleFeedModel.ProjectOption opt : projectOptions) {
            if (opt != null && !opt.id.isEmpty()) map.put(opt.id, opt);
        }
        for (SimpleFeedModel.ProjectOption opt : known) {
            if (opt != null && !opt.id.isEmpty() && !map.containsKey(opt.id)) {
                map.put(opt.id, opt);
            }
        }
        return new ArrayList<>(map.values());
    }

    /** Updates per-channel count bubbles synced with Desktop Semantic Color System (unread orange, seen slate). */
    private void updateChannelTabBadges(
            List<SimpleFeedModel.FeedItem> sourceItems,
            Set<String> visibleProjIds,
            Set<String> selectedAssignees,
            boolean allProjectsHidden,
            String feedScope,
            String currentUser) {
        com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge[] badges =
                SimpleFeedModel.computeChannelBadges(
                        sourceItems, visibleProjIds, selectedAssignees, allProjectsHidden, CHANNELS, feedScope, currentUser);
        int unreadBg = Ui.semUnreadSolid(a);
        int onUnread = Ui.semOnUnread(a);
        int seenBg = Ui.semSeenBg(a);
        int seenFg = Ui.semSeen(a);
        String allLabel = (badges.length > 0 && badges[0] != null) ? badges[0].label : "";
        for (int i = 0; i < CHANNELS.length; i++) {
            TextView pill = channelBadges[i];
            if (pill == null) continue;
            com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge b = i < badges.length ? badges[i] : null;
            boolean dupHot = SimpleFeedModel.FILTER_HOT.equals(CHANNELS[i])
                    && b != null && !allLabel.isEmpty() && allLabel.equals(b.label);
            if (b == null || dupHot || b.state == com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge.State.NONE) {
                Ui.styleBadgePill(pill, "", 0, onUnread);
            } else if (b.state == com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge.State.NEW) {
                Ui.styleBadgePill(pill, b.label, unreadBg, onUnread);
            } else {
                Ui.styleBadgePill(pill, b.label, seenBg, seenFg);
            }
        }
    }

    /** Sleek 1-line unread ticker row below channel tabs (like Zhihu's top live notice strip). */
    private View buildUnreadTicker(SimpleFeedModel.FeedItem item) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 6), Ui.dp(a, 14), Ui.dp(a, 10));

        int redFg = 0xFFEF4444;
        int redSoft = ColorUtils.setAlphaComponent(redFg, Ui.isDark(a) ? 48 : 26);
        TextView pill = Ui.chip(a, a.getString(R.string.simple_unread_badge), redFg, redSoft);
        row.addView(pill);

        TextView title = Ui.oneLine(Ui.mediumLabel(a, item.title, 13f, ZhihuReviewCardView.zhihuTitle(a)));
        row.addView(title, Ui.lp(0, Ui.WRAP, 1f));

        String ago = com.masteryip.arkstudio.ui.Fmt.ago(a, item.updatedAt);
        if (!ago.isEmpty()) {
            row.addView(Ui.oneLine(Ui.label(a, ago, 11.5f, ZhihuReviewCardView.zhihuMuted(a), false)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 2, 0));
        }

        row.addView(Ui.label(a, " ›", 15f, ZhihuReviewCardView.zhihuMuted(a), false));
        OpenFeedAction openAct = openFeedAction(a, item); Ui.clickable(row, openAct);
        NodeMenu.attachFeedItem(a, row, item, openAct, reloadRun);
        return row;
    }

    private SimpleFeedModel.FeedItem findNewestUnread(
            Set<String> visibleProjIds,
            Set<String> selectedAssignees,
            boolean allProjectsHidden,
            String currentUser) {
        if (allProjectsHidden) return null;
        boolean filterProjects = visibleProjIds != null && !visibleProjIds.isEmpty();
        boolean filterAssignees = selectedAssignees != null && !selectedAssignees.isEmpty();
        for (SimpleFeedModel.FeedItem it : allItems) {
            if (!it.unread) continue;
            if (!SimpleFeedModel.isActionableHomeItem(it)) continue;
            if (filterProjects && !visibleProjIds.contains(it.projectId)) continue;
            if (filterAssignees && !SimpleFeedModel.matchesAssignees(it, selectedAssignees, currentUser)) continue;
            return it;
        }
        return null;
    }

    /** Authentic Xiaohongshu 2-column staggered masonry grid with on-demand lazy scroll pagination. */
    private void renderXiaohongshuWaterfall(List<SimpleFeedModel.FeedItem> items) {
        SimpleFeedModel.WaterfallColumns cols = SimpleFeedModel.splitWaterfallColumns(items);
        LinearLayout masonry = Ui.row(a);
        masonry.setGravity(Gravity.TOP);
        masonry.setPadding(Ui.dp(a, 8), 0, Ui.dp(a, 8), 0);

        LinearLayout leftCol = Ui.column(a);
        LinearLayout rightCol = Ui.column(a);

        LinearLayout.LayoutParams leftLp = Ui.lp(0, Ui.WRAP, 1f);
        leftLp.setMarginEnd(Ui.dp(a, 4));
        LinearLayout.LayoutParams rightLp = Ui.lp(0, Ui.WRAP, 1f);
        rightLp.setMarginStart(Ui.dp(a, 4));
        masonry.addView(leftCol, leftLp);
        masonry.addView(rightCol, rightLp);
        dynamicBody.addView(masonry, Ui.lp(Ui.MATCH, Ui.WRAP));

        pagedVisible = items;
        pagedWaterfall = true;
        pagedCols = cols;
        pagedLeftCol = leftCol;
        pagedRightCol = rightCol;
        pagedLeftRendered = 0;
        pagedRightRendered = 0;
        pagedRendered = 0;
        pagedCap = FEED_SOFT_CAP;
        appendNextFeedPage();
    }

    private View buildEmptyState() {
        LinearLayout card = Ui.column(a);
        card.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        card.setGravity(Gravity.CENTER_HORIZONTAL);
        card.setPadding(Ui.dp(a, 24), Ui.dp(a, 36), Ui.dp(a, 24), Ui.dp(a, 36));
        TextView msg = Ui.body(a, a.getString(R.string.simple_feed_empty));
        msg.setGravity(Gravity.CENTER);
        msg.setTextColor(ZhihuReviewCardView.zhihuMuted(a));
        card.addView(msg);
        boolean hasActiveFilters = UiModeStore.hasActiveFeedFilters(a, a.session);
        boolean hasFilter = hasActiveFilters
                || !SimpleFeedModel.FILTER_ALL.equals(selectedChannel)
                || !searchQuery.trim().isEmpty();
        if (hasFilter) {
            Button reset = Ui.button(a, a.getString(R.string.simple_feed_reset_filter), false, false);
            reset.setOnClickListener(v -> {
                boolean hadFilters = UiModeStore.hasActiveFeedFilters(a, a.session);
                selectedChannel = SimpleFeedModel.FILTER_ALL;
                searchQuery = "";
                remoteSearchGeneration++;
                remoteSearchQuery = "";
                remoteSearchResults = Collections.emptyList();
                remoteSearching = false;
                if (searchInput != null) searchInput.setText("");
                if (hadFilters) {
                    UiModeStore.clearHiddenFeedProjects(a, a.session);
                    UiModeStore.clearSelectedFeedAssignees(a, a.session);
                    a.notifySimpleScopeOrLayoutChanged();
                } else {
                    paintDynamicBody();
                }
            });
            card.addView(reset, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 14, 0, 0));
        }
        return card;
    }

    /**
     * Strict Simple Mode click router:
     * <ul>
     *   <li>{@link SimpleFeedModel.TargetKind#SESSION} opens {@link RunActivity} directly
     *       (switching project silently if needed, never resetting {@link ShellActivity}).</li>
     *   <li>{@link SimpleFeedModel.TargetKind#UNIT}, {@link SimpleFeedModel.TargetKind#REVIEW_GROUP},
     *       and {@link SimpleFeedModel.TargetKind#PREVIEW_ONLY} always open inside
     *       {@link SimpleFeedDetailActivity} (never leaking to Full Mode Node/Task/Research).</li>
     * </ul>
     */
    static void openFeedItem(BaseActivity a, SimpleFeedModel.FeedItem item) {
        if (a == null || item == null) return;
        if (item.unread) com.masteryip.arkstudio.model.AssistantNoticesModel.noteRead(item, true);
        markFeedItemReadAsync(a, item);
        if (item.isSession()) { openSessionDirectly(a, item.projectId, item.projectName, item.sessionId, item.title); return; }
        if (MapScopeRequest.openRoadmapProposal(a, item.rawItem, item.projectId, item.projectName)) return;
        Intent detail = SimpleFeedDetailActivity.intent(a, item);
        if (a instanceof ShellActivity && ((ShellActivity) a).openRightPane("detail:" + item.uid, detail)) return;
        a.startActivity(detail);
    }

    /** Optimistically marks a tapped Home feed item read (0ms) and syncs /api/needs/seen asynchronously. */
    static void markFeedItemReadAsync(BaseActivity a, SimpleFeedModel.FeedItem item) {
        if (a == null || item == null || !item.unread || a.session == null) return;
        if (!SimpleFeedCache.markFeedItemRead(a.session, item)) return;
        a.applyBadges();
        if (a.api == null) return;
        String projId = (item.projectId != null && !item.projectId.isEmpty()) ? item.projectId : a.session.projectId;
        if (item.isSession()) {
            ArkClient scoped = (projId != null && !projId.isEmpty()) ? a.api.forProject(projId) : a.api;
            Async.run(a, Async.postKv(scoped, "/api/agent-sessions/notices", "seen", new org.json.JSONArray().put(item.sessionId)),
                    INVALIDATE_BADGES, Async.ignoreErr());
            return;
        }
        postNeedsSeenKeysAsync(a, projId, SimpleFeedCache.collectSeenKeys(item));
    }

    /** Marks a feed item read when {@link SimpleFeedDetailActivity} opens (never during card layout). */
    static void markFeedKeysReadAsync(BaseActivity a, String projectId, List<String> keys, String rawUid) {
        if (a == null || a.session == null || keys == null || keys.isEmpty()) return;
        boolean changed = false;
        for (String k : keys) if (SimpleFeedCache.setFeedItemUnread(a.session, projectId, k, rawUid, false)) changed = true;
        if (!changed) return;
        a.applyBadges();
        postNeedsSeenKeysAsync(a, projectId, keys);
    }

    private static final class FeedOp implements Runnable, View.OnClickListener {
        private final SimpleFeedPage p; private final int op;
        FeedOp(SimpleFeedPage p, int op) { this.p = p; this.op = op; }
        @Override public void onClick(View v) { run(); }
        @Override public void run() {
            if (p.a.isFinishing() || p.a.isDestroyed()) return;
            switch (op) {
                case 0: p.load(true, false); break; case 1: p.load(false, false); break;
                case 2: if (p.pendingRestoreGen == p.paintGeneration && p.pendingRestoreY > 0 && p.scroll != null) {
                    int y = Math.min(p.pendingRestoreY, Math.max(0, p.content.getHeight() - p.scroll.getHeight()));
                    p.pendingRestoreY = -1; p.scroll.scrollTo(0, y); } break;
                case 3: p.openStandaloneSearch(""); break; case 4: p.a.openSimpleQuickMenu(); break;
                case 5: p.applyPendingSyncAndScrollTop(); break; case 6: p.syncHeaderPadding(); break;
                case 7: p.syncDynamicBodyMinHeight(); break;
                case 9: if (p.pendingChunkGen == p.paintGeneration && p.pagedRendered < Math.min(p.pagedVisible.size(), Math.min(p.pagedCap, INITIAL_RENDER_BATCH))) p.appendNextFeedPage(); break;
                default: p.onSearchQueryCommitted();
            }
        }
    }
    private static final Async.Done<JSONObject> INVALIDATE_BADGES = new Async.Done<JSONObject>() { @Override public void ok(JSONObject v) { BadgeStore.get().invalidate(); } };
    private static final class OpenFeedAction implements Runnable, View.OnClickListener {
        private final BaseActivity a; private final SimpleFeedModel.FeedItem item;
        OpenFeedAction(BaseActivity a, SimpleFeedModel.FeedItem item) { this.a = a; this.item = item; }
        @Override public void run() { openFeedItem(a, item); } @Override public void onClick(View v) { openFeedItem(a, item); } }
    private static OpenFeedAction openFeedAction(BaseActivity a, SimpleFeedModel.FeedItem item) { return new OpenFeedAction(a, item); }

    private static void postNeedsSeenKeysAsync(BaseActivity a, String projectId, List<String> keys) {
        if (a == null || a.api == null || keys == null || keys.isEmpty()) return;
        ArkClient scoped = (projectId != null && !projectId.isEmpty()) ? a.api.forProject(projectId) : a.api;
        org.json.JSONArray itemsArr = new org.json.JSONArray(), openedArr = new org.json.JSONArray();
        for (String k : keys) {
            itemsArr.put(k);
            if (!SimpleFeedCache.isReplyNeedsKey(k)) openedArr.put(k);
        }
        Async.Work<JSONObject> work = openedArr.length() > 0
                ? Async.postKv(scoped, "/api/needs/seen", "items", itemsArr, "opened", openedArr)
                : Async.postKv(scoped, "/api/needs/seen", "items", itemsArr);
        Async.run(a, work, INVALIDATE_BADGES, Async.ignoreErr());
    }

    /**
     * Opens the AI agent dialog directly when tapping a post author's avatar/name:
     * 1. If the post carries an authoring {@code sessionId} ({@code item.authorSessionId}), opens
     *    that exact {@link RunActivity} session immediately;
     * 2. Otherwise looks up the unit's most recent linked agent session via {@code /api/agent-sessions}
     *    (switching project first if needed);
     * 3. Falls back to {@link AssistantActivity} so tapping an AI avatar ALWAYS enters a dialog.
     */
    static void openAuthorDialog(BaseActivity a, SimpleFeedModel.FeedItem item) {
        if (a == null || item == null) return;
        openAuthorDialog(a, item.projectId, item.projectName, item.authorSessionId, item.unitUid, item.title);
    }

    static void openAuthorDialog(BaseActivity a, String projectId, String projectName,
                                 String authorSessionId, String unitUid, String title) {
        if (a == null) return;
        if (authorSessionId != null && !authorSessionId.trim().isEmpty()) {
            openSessionDirectly(a, projectId, projectName, authorSessionId.trim(), title);
            return;
        }
        AccountSession current = a.session;
        if (current == null) return;
        final String targetProj = (projectId == null || projectId.isEmpty()) ? current.projectId : projectId;
        Async.run(a, () -> {
            // Query target project via X-ARK-Project without mutating the user's active working project
            ArkClient client = !targetProj.isEmpty() ? a.api.forProject(targetProj) : a.api;
            String foundId = "";
            String foundTitle = title == null ? "" : title;
            // 1. Authoritative lookup on the unit itself (owner_session / worked_by / activity[] / Agent comments)
            List<String> parentUids = new ArrayList<>();
            if (unitUid != null && !unitUid.isEmpty()) {
                try {
                    JSONObject unitRes = client.get("/api/units/" + ArkClient.enc(unitUid));
                    JSONObject unitObj = unitRes == null ? null : unitRes.optJSONObject("unit");
                    if (unitObj == null) unitObj = unitRes;
                    if (unitObj != null) {
                        SimpleFeedModel.AuthorInfo info = SimpleFeedModel.resolveUnitAuthor(
                                unitObj, null, null, "", "");
                        foundId = info.sessionId;
                        if (foundId.isEmpty()) {
                            foundId = SimpleFeedModel.extractAuthorSessionId(unitObj);
                        }
                        if (!info.label.isEmpty()) foundTitle = info.label;
                        org.json.JSONArray parents = unitObj.optJSONArray("parents");
                        for (int pi = 0; parents != null && pi < parents.length(); pi++) {
                            JSONObject p = parents.optJSONObject(pi);
                            if (p != null) {
                                String pUid = p.optString("uid", "").trim();
                                if (!pUid.isEmpty()) parentUids.add(pUid);
                            }
                        }
                    }
                } catch (ApiException ignored) {}
            }
            // 2. Fallback: match active/recent sessions linked to unitUid or its parent task UIDs
            if (foundId.isEmpty() && unitUid != null && !unitUid.isEmpty()) {
                try {
                    JSONObject res = client.get("/api/agent-sessions");
                    List<JSONObject> sorted = Transcript.sortSessions(res.optJSONArray("sessions"));
                    for (JSONObject s : sorted) {
                        if (Transcript.linkedTo(s, unitUid) && !s.optString("id").isEmpty()) {
                            foundId = s.optString("id");
                            foundTitle = s.optString("title", foundTitle);
                            break;
                        }
                    }
                    if (foundId.isEmpty() && !parentUids.isEmpty()) {
                        for (String pUid : parentUids) {
                            for (JSONObject s : sorted) {
                                if (Transcript.linkedTo(s, pUid) && !s.optString("id").isEmpty()) {
                                    foundId = s.optString("id");
                                    foundTitle = s.optString("title", foundTitle);
                                    break;
                                }
                            }
                            if (!foundId.isEmpty()) break;
                        }
                    }
                } catch (ApiException ignored) {}
            }
            return new String[]{foundId, foundTitle};
        }, result -> {
            if (!result[0].isEmpty()) a.startActivity(RunActivity.intent(a, result[0], result[1], targetProj));
            else a.startActivity(new Intent(a, AssistantActivity.class));
        }, err -> {
            if (err.isSignedOut()) a.signedOut();
            else a.startActivity(new Intent(a, AssistantActivity.class));
        });
    }

    /** Opens a session in RunActivity scoped via X-ARK-Project without switching the user's active working project. */
    static void openSessionDirectly(BaseActivity a, String projectId, String projectName,
                                    String sessionId, String title) {
        if (a == null || sessionId == null || sessionId.isEmpty()) return;
        Intent run = RunActivity.intent(a, sessionId, title, projectId);
        if (a instanceof ShellActivity && ((ShellActivity) a).openRightPane("session:" + sessionId, run)) return;
        a.startActivity(run);
    }
}
