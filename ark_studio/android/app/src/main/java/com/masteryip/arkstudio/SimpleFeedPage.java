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
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.platform.Accounts;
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
            R.string.simple_tab_acceptance,
            R.string.simple_tab_approval,
            R.string.simple_tab_decision,
            R.string.simple_tab_assigned
    };

    private static final int INITIAL_RENDER_BATCH = 8;
    private static final int CHUNK_RENDER_BATCH = 8;
    private static final int WATERFALL_INITIAL_PER_COL = 5;
    private static final int WATERFALL_CHUNK_PER_COL = 6;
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
    private boolean loadingAllNodes = false;
    private List<SimpleFeedModel.ProjectOption> projectOptions = Collections.emptyList();
    private String selectedChannel = SimpleFeedModel.FILTER_ALL;
    private String searchQuery = "";
    private long seenMutationVersion = -1L;
    private long seenLocalReadVersion = -1L;
    private int channelsScrollX = 0;
    private boolean warmPaintedInLoading = false;
    private int paintGeneration = 0;
    private final Runnable searchDebounceTask = this::paintDynamicBody;
    private com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge latestHomeBadge;

    // Persistent top search bar + channel tabs so typing and channel switches never rebuild chrome
    private LinearLayout searchBarHost;
    private LinearLayout channelTabsHost;
    private final TextView[] channelLabels = new TextView[CHANNELS.length];
    private final TextView[] channelBadges = new TextView[CHANNELS.length];
    private final View[] channelUnderlines = new View[CHANNELS.length];
    private View filterActiveDot;
    private EditText searchInput;
    private TextView clearSearchBtn;
    private LinearLayout dynamicBody;

    SimpleFeedPage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_feed);
    }

    @Override
    void show() {
        if (loaded && seenMutationVersion != SimpleFeedDetailActivity.mutationVersion) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(a.session);
            if (warm != null) {
                applySnapshot(warm, a.session.projectId, a.session.projectName);
            }
            load(true);
        } else if (loaded && seenLocalReadVersion != SimpleFeedCache.localReadVersion) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(a.session);
            if (warm != null) {
                applySnapshot(warm, a.session.projectId, a.session.projectName);
            }
        }
        super.show();
    }

    @Override
    void loading() {
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(a.session);
        if (warm != null) {
            applySnapshot(warm, a.session.projectId, a.session.projectName);
            warmPaintedInLoading = true;
            return;
        }
        warmPaintedInLoading = false;
        showFeedShimmerSkeleton();
        final AccountSession snapSession = a.session;
        SimpleFeedCache.warmDiskAsync(a, snapSession, () -> {
            if (loaded || a == null || a.isFinishing() || a.session != snapSession) return;
            SimpleFeedCache.Snapshot hydrated = SimpleFeedCache.peekFast(snapSession);
            if (hydrated != null) {
                applySnapshot(hydrated, snapSession.projectId, snapSession.projectName);
                warmPaintedInLoading = true;
            }
        });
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

    com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge latestHomeBadge() {
        return latestHomeBadge;
    }

    List<SimpleFeedModel.ProjectOption> currentProjectOptions() {
        return projectOptions == null ? Collections.emptyList() : new ArrayList<>(projectOptions);
    }

    void selectChannel(String channel) {
        if (channel == null || channel.isEmpty()) return;
        if (!channel.equals(selectedChannel)) {
            selectedChannel = channel;
            updateChannelTabStyles();
            if (dynamicBody != null) {
                paintDynamicBody();
            }
        }
    }

    void refreshFromScopeOrLayout() {
        if (dynamicBody != null) {
            paintDynamicBody();
        } else {
            a.applyBadges();
        }
    }

    @Override
    void invalidate() {
        super.invalidate();
        Async.main().removeCallbacks(searchDebounceTask);
        paintGeneration++;
        allItems = Collections.emptyList();
        extraAllNodes = Collections.emptyList();
        loadingAllNodes = false;
        projectOptions = Collections.emptyList();
        searchQuery = "";
        searchBarHost = null;
        channelTabsHost = null;
        Arrays.fill(channelLabels, null);
        Arrays.fill(channelUnderlines, null);
        filterActiveDot = null;
        searchInput = null;
        clearSearchBtn = null;
        dynamicBody = null;
        seenMutationVersion = -1L;
        seenLocalReadVersion = -1L;
        warmPaintedInLoading = false;
        latestHomeBadge = null;
    }

    @Override
    void load(boolean user) {
        final ArkClient api = a.api;
        final AccountSession snapSession = a.session;
        final String curProjId = snapSession.projectId;
        final String curProjName = snapSession.projectName;
        final long startMs = SystemClock.elapsedRealtime();

        // Instant stale-while-revalidate paint when warm cache exists:
        // paint and mark loaded (clearing spinners) BEFORE any silent background refresh.
        boolean paintedWarm = false;
        if (!user) {
            SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(snapSession);
            if (warm != null) {
                if (warmPaintedInLoading) {
                    warmPaintedInLoading = false;
                    rendered();
                    a.scheduleSimplePreload();
                    paintedWarm = true;
                    Log.i("ARK_PERF", "feed_load_ms="
                            + (SystemClock.elapsedRealtime() - startMs) + " source=warm");
                } else if (!loaded) {
                    applySnapshot(warm, curProjId, curProjName);
                    rendered();
                    a.scheduleSimplePreload();
                    paintedWarm = true;
                    Log.i("ARK_PERF", "feed_load_ms="
                            + (SystemClock.elapsedRealtime() - startMs) + " source=warm");
                }
                if (SimpleFeedCache.isFresh(snapSession)) {
                    rendered();
                    a.scheduleSimplePreload();
                    return;
                }
            }
        }
        warmPaintedInLoading = false;

        final boolean silentRefresh = paintedWarm;
        fetch(() -> {
            SimpleFeedCache.Snapshot data = SimpleFeedCache.fetchParallel(api, snapSession, user, false, false);
            return parseSnapshotOffMain(data, snapSession, curProjId, curProjName);
        }, parsed -> {
            applyParsedFeed(parsed);
            rendered();
            a.scheduleSimplePreload();
            Log.i("ARK_PERF", "feed_load_ms="
                    + (SystemClock.elapsedRealtime() - startMs)
                    + " source=" + (silentRefresh ? "revalidate" : (user ? "refresh" : "cold")));
        }, err -> {
            if (silentRefresh) {
                a.setTopRefreshSpinning(false);
                refresher.setRefreshing(false);
                if (err.isSignedOut()) a.signedOut();
            } else {
                failed(err);
            }
        }, !silentRefresh);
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

    private void applyParsedFeed(ParsedFeed parsed) {
        seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
        seenLocalReadVersion = SimpleFeedCache.localReadVersion;
        boolean hasBoard = parsed.snap != null && parsed.snap.board != null;
        if (hasBoard || allItems.isEmpty()) {
            allItems = parsed.items;
        }
        if (hasBoard || projectOptions.isEmpty() || parsed.projects.size() > projectOptions.size()) {
            projectOptions = parsed.projects;
        }
        if (parsed.snap != null && parsed.snap.me != null) {
            JSONObject profile = parsed.snap.me.optJSONObject("profile");
            if (profile != null) a.applyProfileAvatar(profile);
        }
        paint();
    }

    private void applySnapshot(SimpleFeedCache.Snapshot data, String curProjId, String curProjName) {
        applyParsedFeed(parseSnapshotOffMain(data, a.session, curProjId, curProjName));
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
                    && item.isUnit() && bootByUid.containsKey(item.unitUid)) {
                merged.add(item.enrichFrom(bootByUid.get(item.unitUid)));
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
        Async.run(a, () -> client.get("/api/units?limit=120&slim=1&sort=updated"), res -> {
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
                paintDynamicBody();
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
                && content.getChildCount() >= 3 && content.getChildAt(0) == searchBarHost) {
            return;
        }
        content.removeAllViews();
        scroll.setClipToPadding(false);
        content.setPadding(0, 0, 0, Ui.dp(a, 36));

        searchBarHost = buildZhihuSearchBar();
        content.addView(searchBarHost, Ui.lp(Ui.MATCH, Ui.WRAP));

        channelTabsHost = buildChannelTabsBar();
        content.addView(channelTabsHost, Ui.lp(Ui.MATCH, Ui.WRAP));

        dynamicBody = Ui.column(a);
        content.addView(dynamicBody, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    /** Authentic Zhihu Home top bar: {@code ≡} project filter + {@code #0066FF} capsule search + {@code 搜索} button. */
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
                UiModeStore.hasHiddenFeedProjects(a, a.session) ? View.VISIBLE : View.GONE);
        FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                Ui.dp(a, 7), Ui.dp(a, 7), Gravity.TOP | Gravity.END);
        dotLp.setMargins(0, Ui.dp(a, 6), Ui.dp(a, 5), 0);
        menuWrap.addView(filterActiveDot, dotLp);
        Ui.clickable(menuWrap, v -> a.openSimpleQuickMenu());
        bar.addView(menuWrap, Ui.margins(a, Ui.dp(a, 38), Ui.dp(a, 38), 0, 0, 8, 0));

        // Theme-aware Zhihu capsule search bar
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

        searchInput = new EditText(a);
        searchInput.setBackground(null);
        searchInput.setSingleLine(true);
        searchInput.setTextSize(13.5f);
        searchInput.setTextColor(ZhihuReviewCardView.zhihuTitle(a));
        searchInput.setHintTextColor(ZhihuReviewCardView.zhihuMuted(a));
        searchInput.setHint(R.string.simple_search_hint);
        searchInput.setPadding(0, 0, 0, 0);
        searchInput.setImeOptions(EditorInfo.IME_ACTION_SEARCH);
        searchInput.setText(searchQuery);
        searchInput.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void afterTextChanged(Editable s) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {
                String next = s == null ? "" : s.toString();
                if (!next.equals(searchQuery)) {
                    searchQuery = next;
                    if (clearSearchBtn != null) {
                        clearSearchBtn.setVisibility(searchQuery.isEmpty() ? View.GONE : View.VISIBLE);
                    }
                    Async.main().removeCallbacks(searchDebounceTask);
                    if (searchQuery.isEmpty()) {
                        paintDynamicBody();
                    } else {
                        Async.main().postDelayed(searchDebounceTask, SEARCH_DEBOUNCE_MS);
                    }
                }
            }
        });
        searchInput.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_SEARCH) {
                Async.main().removeCallbacks(searchDebounceTask);
                searchQuery = searchInput.getText().toString();
                paintDynamicBody();
                return true;
            }
            return false;
        });
        capsule.addView(searchInput, Ui.lp(0, Ui.dp(a, 32), 1f));

        clearSearchBtn = Ui.label(a, "×", 17f, ZhihuReviewCardView.zhihuMuted(a), true);
        clearSearchBtn.setGravity(Gravity.CENTER);
        clearSearchBtn.setPadding(Ui.dp(a, 6), 0, Ui.dp(a, 6), 0);
        clearSearchBtn.setVisibility(searchQuery.isEmpty() ? View.GONE : View.VISIBLE);
        Ui.clickable(clearSearchBtn, v -> {
            Async.main().removeCallbacks(searchDebounceTask);
            searchInput.setText("");
            searchQuery = "";
            clearSearchBtn.setVisibility(View.GONE);
            paintDynamicBody();
        });
        capsule.addView(clearSearchBtn, Ui.lp(Ui.WRAP, Ui.dp(a, 30)));

        // ARK logo blue "搜索" pill anchored inside right edge
        TextView searchBtn = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_search_btn),
                12.5f, Color.WHITE, true));
        searchBtn.setGravity(Gravity.CENTER);
        searchBtn.setBackground(Ui.rounded(Ui.primaryBtn(a), 0, a, 999));
        searchBtn.setPadding(Ui.dp(a, 14), 0, Ui.dp(a, 14), 0);
        Ui.clickable(searchBtn, v -> {
            Async.main().removeCallbacks(searchDebounceTask);
            searchQuery = searchInput.getText().toString();
            paintDynamicBody();
        });
        capsule.addView(searchBtn, Ui.lp(Ui.WRAP, Ui.dp(a, 30)));

        bar.addView(capsule, Ui.lp(0, Ui.dp(a, 38), 1f));
        return bar;
    }

    private void paint() {
        ensureChromeInitialized();
        paintDynamicBody();
    }

    private void paintDynamicBody() {
        if (dynamicBody == null) return;
        final int gen = ++paintGeneration;
        dynamicBody.removeAllViews();
        updateChannelTabStyles();

        boolean waterfall = UiModeStore.LAYOUT_WATERFALL.equals(UiModeStore.getFeedLayout(a, a.session));
        boolean lightStream = !waterfall && !Ui.isDark(a);
        int canvasBg = waterfall
                ? XiaohongshuCardView.xhsCanvas(a)
                : (lightStream ? ZhihuReviewCardView.zhihuSurface(a) : ZhihuReviewCardView.zhihuCanvas(a));
        scroll.setBackgroundColor(canvasBg);
        content.setBackgroundColor(canvasBg);

        Set<String> hidden = UiModeStore.getHiddenFeedProjectIds(a, a.session);
        Set<String> visibleProjIds = UiModeStore.resolveVisibleProjectIds(projectOptions, hidden);
        int visibleProjectCount = 0;
        for (SimpleFeedModel.ProjectOption opt : projectOptions) {
            if (!hidden.contains(opt.id)) visibleProjectCount++;
        }
        boolean allProjectsHidden = !projectOptions.isEmpty() && visibleProjectCount == 0;
        latestHomeBadge = SimpleFeedModel.computeHomeBadge(allItems, visibleProjIds, allProjectsHidden);
        a.applyBadges();

        if (filterActiveDot != null) {
            filterActiveDot.setVisibility(
                    UiModeStore.hasHiddenFeedProjects(a, a.session) ? View.VISIBLE : View.GONE);
        }

        // 1. Unread ticker row (newest unread item within visible project scope)
        SimpleFeedModel.FeedItem newestUnread = findNewestUnread(visibleProjIds, allProjectsHidden);
        if (newestUnread != null && searchQuery.trim().isEmpty()) {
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

        // 2. Filtered feed items (smart 推荐 & authentic 热榜 ranking; respects ≡ feed scope: 待处理/仅未读/全部节点)
        long nowMs = System.currentTimeMillis();
        String feedScope = UiModeStore.getFeedScope(a, a.session);
        List<SimpleFeedModel.FeedItem> sourceItems = allItems;
        if (UiModeStore.FEED_SCOPE_ALL.equals(feedScope)) {
            if (extraAllNodes.isEmpty() && !loadingAllNodes) {
                fetchAllNodesForAllScope();
            }
            if (!extraAllNodes.isEmpty()) {
                sourceItems = mergeWithExtraNodes(allItems, extraAllNodes);
            }
        }
        updateChannelTabBadges(sourceItems, visibleProjIds, allProjectsHidden, feedScope);
        List<SimpleFeedModel.FeedItem> visible = allProjectsHidden
                ? Collections.emptyList()
                : SimpleFeedModel.filterItems(
                        sourceItems, visibleProjIds, selectedChannel, searchQuery, nowMs, feedScope);
        if (visible.isEmpty()) {
            dynamicBody.addView(buildEmptyState());
            return;
        }
        if (waterfall) {
            renderXiaohongshuWaterfall(gen, visible);
        } else if (SimpleFeedModel.FILTER_HOT.equals(selectedChannel)) {
            int firstEnd = Math.min(INITIAL_RENDER_BATCH, visible.size());
            appendHotRange(visible, 0, firstEnd, lightStream, nowMs);
            if (firstEnd < visible.size()) {
                scheduleHotChunk(gen, visible, firstEnd, lightStream, nowMs);
            }
        } else {
            boolean showRecommendBadges = SimpleFeedModel.FILTER_RECOMMEND.equals(selectedChannel);
            int firstEnd = Math.min(INITIAL_RENDER_BATCH, visible.size());
            appendReadingRange(visible, 0, firstEnd, showRecommendBadges, lightStream, nowMs);
            if (firstEnd < visible.size()) {
                scheduleReadingChunk(gen, visible, firstEnd, showRecommendBadges, lightStream, nowMs);
            }
        }
    }

    private void appendHotRange(List<SimpleFeedModel.FeedItem> visible, int start, int end,
                                boolean lightStream, long nowMs) {
        for (int i = start; i < end; i++) {
            SimpleFeedModel.FeedItem it = visible.get(i);
            dynamicBody.addView(ZhihuReviewCardView.createHotRow(
                    a, i + 1, it, nowMs, () -> openFeedItem(a, it)));
            if (lightStream && i + 1 < visible.size()) {
                addLightStreamDivider();
            }
        }
    }

    private void scheduleHotChunk(int gen, List<SimpleFeedModel.FeedItem> visible,
                                  int start, boolean lightStream, long nowMs) {
        if (dynamicBody == null) return;
        dynamicBody.postOnAnimation(() -> {
            if (gen != paintGeneration || dynamicBody == null || a.isFinishing()) return;
            int end = Math.min(start + CHUNK_RENDER_BATCH, visible.size());
            appendHotRange(visible, start, end, lightStream, nowMs);
            if (end < visible.size()) {
                scheduleHotChunk(gen, visible, end, lightStream, nowMs);
            }
        });
    }

    private void appendReadingRange(List<SimpleFeedModel.FeedItem> visible, int start, int end,
                                    boolean showRecommendBadges, boolean lightStream, long nowMs) {
        for (int i = start; i < end; i++) {
            SimpleFeedModel.FeedItem it = visible.get(i);
            dynamicBody.addView(ZhihuReviewCardView.create(
                    a, it, showRecommendBadges, nowMs, () -> openFeedItem(a, it)));
            if (lightStream && i + 1 < visible.size()) {
                addLightStreamDivider();
            }
        }
    }

    private void scheduleReadingChunk(int gen, List<SimpleFeedModel.FeedItem> visible,
                                      int start, boolean showRecommendBadges,
                                      boolean lightStream, long nowMs) {
        if (dynamicBody == null) return;
        dynamicBody.postOnAnimation(() -> {
            if (gen != paintGeneration || dynamicBody == null || a.isFinishing()) return;
            int end = Math.min(start + CHUNK_RENDER_BATCH, visible.size());
            appendReadingRange(visible, start, end, showRecommendBadges, lightStream, nowMs);
            if (end < visible.size()) {
                scheduleReadingChunk(gen, visible, end, showRecommendBadges, lightStream, nowMs);
            }
        });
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
        LinearLayout tabsRow = Ui.row(a);
        tabsRow.setGravity(Gravity.BOTTOM);

        for (int i = 0; i < CHANNELS.length; i++) {
            final String ch = CHANNELS[i];
            boolean active = ch.equals(selectedChannel);
            LinearLayout tab = Ui.column(a);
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
                    selectedChannel = ch;
                    updateChannelTabStyles();
                    paintDynamicBody();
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
        strip.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));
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

    /** Updates per-channel count bubbles in place: amber when any item is unread, grey when all read. */
    private void updateChannelTabBadges(
            List<SimpleFeedModel.FeedItem> sourceItems,
            Set<String> visibleProjIds,
            boolean allProjectsHidden,
            String feedScope) {
        com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge[] badges =
                SimpleFeedModel.computeChannelBadges(
                        sourceItems, visibleProjIds, allProjectsHidden, CHANNELS, feedScope);
        int warnBg = Ui.warn(a);
        int seenBg = Ui.muted(a);
        for (int i = 0; i < CHANNELS.length; i++) {
            TextView pill = channelBadges[i];
            if (pill == null) continue;
            com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge b = i < badges.length ? badges[i] : null;
            if (b == null || b.state == com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge.State.NONE) {
                Ui.styleBadgePill(pill, "", 0, Color.WHITE);
            } else if (b.state == com.masteryip.arkstudio.model.UnreadBadges.NeedsBadge.State.NEW) {
                Ui.styleBadgePill(pill, b.label, warnBg, Color.WHITE);
            } else {
                Ui.styleBadgePill(pill, b.label, seenBg, Color.WHITE);
            }
        }
    }

    /** Ultra-compact subtle scope filter banner shown right below channel tabs only when filtered. */
    private View buildScopeFilterBanner(int visibleCount, int totalCount) {
        LinearLayout host = Ui.row(a);
        host.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        host.setPadding(Ui.dp(a, 14), Ui.dp(a, 2), Ui.dp(a, 14), Ui.dp(a, 8));

        LinearLayout strip = Ui.row(a);
        strip.setGravity(Gravity.CENTER_VERTICAL);
        strip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 10));
        strip.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));

        int blue = ZhihuReviewCardView.zhihuBlue(a);
        View dot = Ui.unreadDot(a, blue, false);
        strip.addView(dot, Ui.margins(a, Ui.dp(a, 6), Ui.dp(a, 6), 0, 0, 7, 0));

        TextView hint = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_scope_filtered_hint, visibleCount, totalCount),
                12f, blue));
        strip.addView(hint, Ui.lp(0, Ui.WRAP, 1f));

        TextView manageBtn = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_scope_manage), 12f, blue));
        manageBtn.setPadding(Ui.dp(a, 8), Ui.dp(a, 2), Ui.dp(a, 6), Ui.dp(a, 2));
        Ui.clickable(manageBtn, v -> a.openSimpleQuickMenu());
        strip.addView(manageBtn, Ui.lp(Ui.WRAP, Ui.WRAP));

        TextView allBtn = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_filter_all), 12f, ZhihuReviewCardView.zhihuMuted(a)));
        allBtn.setPadding(Ui.dp(a, 6), Ui.dp(a, 2), Ui.dp(a, 2), Ui.dp(a, 2));
        Ui.clickable(allBtn, v -> {
            UiModeStore.clearHiddenFeedProjects(a, a.session);
            a.notifySimpleScopeOrLayoutChanged();
        });
        strip.addView(allBtn, Ui.lp(Ui.WRAP, Ui.WRAP));

        host.addView(strip, Ui.lp(Ui.MATCH, Ui.WRAP));
        return host;
    }

    /** Sleek 1-line unread ticker row below channel tabs (like Zhihu's top live notice strip). */
    private View buildUnreadTicker(SimpleFeedModel.FeedItem item) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 6), Ui.dp(a, 14), Ui.dp(a, 10));

        int redFg = 0xFFEF4444;
        int redSoft = ColorUtils.setAlphaComponent(redFg, Ui.isDark(a) ? 48 : 26);
        TextView pill = Ui.chip(a, a.getString(R.string.simple_ticker_unread), redFg, redSoft);
        row.addView(pill);

        TextView title = Ui.oneLine(Ui.mediumLabel(a, item.title, 13f, ZhihuReviewCardView.zhihuTitle(a)));
        row.addView(title, Ui.lp(0, Ui.WRAP, 1f));

        row.addView(Ui.label(a, " ›", 15f, ZhihuReviewCardView.zhihuMuted(a), false));
        Ui.clickable(row, v -> openFeedItem(a, item));
        return row;
    }

    private SimpleFeedModel.FeedItem findNewestUnread(Set<String> visibleProjIds, boolean allProjectsHidden) {
        if (allProjectsHidden) return null;
        boolean filterProjects = visibleProjIds != null && !visibleProjIds.isEmpty();
        for (SimpleFeedModel.FeedItem it : allItems) {
            if (!it.unread) continue;
            if (!SimpleFeedModel.isActionableHomeItem(it)) continue;
            if (filterProjects && !visibleProjIds.contains(it.projectId)) continue;
            return it;
        }
        return null;
    }

    /** Authentic Xiaohongshu 2-column staggered masonry grid with progressive chunked append. */
    private void renderXiaohongshuWaterfall(int gen, List<SimpleFeedModel.FeedItem> items) {
        SimpleFeedModel.WaterfallColumns cols = SimpleFeedModel.splitWaterfallColumns(items);
        LinearLayout masonry = Ui.row(a);
        masonry.setGravity(Gravity.TOP);
        masonry.setPadding(Ui.dp(a, 8), 0, Ui.dp(a, 8), 0);

        LinearLayout leftCol = Ui.column(a);
        LinearLayout rightCol = Ui.column(a);

        int firstLeft = Math.min(WATERFALL_INITIAL_PER_COL, cols.left.size());
        for (int i = 0; i < firstLeft; i++) {
            SimpleFeedModel.FeedItem it = cols.left.get(i);
            leftCol.addView(XiaohongshuCardView.create(a, it, () -> openFeedItem(a, it)));
        }
        int firstRight = Math.min(WATERFALL_INITIAL_PER_COL, cols.right.size());
        for (int i = 0; i < firstRight; i++) {
            SimpleFeedModel.FeedItem it = cols.right.get(i);
            rightCol.addView(XiaohongshuCardView.create(a, it, () -> openFeedItem(a, it)));
        }

        LinearLayout.LayoutParams leftLp = Ui.lp(0, Ui.WRAP, 1f);
        leftLp.setMarginEnd(Ui.dp(a, 4));
        LinearLayout.LayoutParams rightLp = Ui.lp(0, Ui.WRAP, 1f);
        rightLp.setMarginStart(Ui.dp(a, 4));
        masonry.addView(leftCol, leftLp);
        masonry.addView(rightCol, rightLp);
        dynamicBody.addView(masonry, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (firstLeft < cols.left.size() || firstRight < cols.right.size()) {
            scheduleWaterfallChunk(gen, cols, leftCol, rightCol, firstLeft, firstRight);
        }
    }

    private void scheduleWaterfallChunk(int gen, SimpleFeedModel.WaterfallColumns cols,
                                        LinearLayout leftCol, LinearLayout rightCol,
                                        int leftStart, int rightStart) {
        if (dynamicBody == null) return;
        dynamicBody.postOnAnimation(() -> {
            if (gen != paintGeneration || dynamicBody == null || a.isFinishing()) return;
            int leftEnd = Math.min(leftStart + WATERFALL_CHUNK_PER_COL, cols.left.size());
            for (int i = leftStart; i < leftEnd; i++) {
                SimpleFeedModel.FeedItem it = cols.left.get(i);
                leftCol.addView(XiaohongshuCardView.create(a, it, () -> openFeedItem(a, it)));
            }
            int rightEnd = Math.min(rightStart + WATERFALL_CHUNK_PER_COL, cols.right.size());
            for (int i = rightStart; i < rightEnd; i++) {
                SimpleFeedModel.FeedItem it = cols.right.get(i);
                rightCol.addView(XiaohongshuCardView.create(a, it, () -> openFeedItem(a, it)));
            }
            if (leftEnd < cols.left.size() || rightEnd < cols.right.size()) {
                scheduleWaterfallChunk(gen, cols, leftCol, rightCol, leftEnd, rightEnd);
            }
        });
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
        boolean hasHidden = UiModeStore.hasHiddenFeedProjects(a, a.session);
        boolean hasFilter = hasHidden
                || !SimpleFeedModel.FILTER_ALL.equals(selectedChannel)
                || !searchQuery.trim().isEmpty();
        if (hasFilter) {
            Button reset = Ui.button(a, a.getString(R.string.simple_feed_reset_filter), false, false);
            reset.setOnClickListener(v -> {
                boolean hadHidden = UiModeStore.hasHiddenFeedProjects(a, a.session);
                selectedChannel = SimpleFeedModel.FILTER_ALL;
                searchQuery = "";
                if (searchInput != null) searchInput.setText("");
                if (hadHidden) {
                    UiModeStore.clearHiddenFeedProjects(a, a.session);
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
        markFeedItemReadAsync(a, item);
        if (item.isSession()) {
            openSessionDirectly(a, item.projectId, item.projectName, item.sessionId, item.title);
            return;
        }
        a.startActivity(SimpleFeedDetailActivity.intent(a, item));
    }

    /**
     * Marks a tapped Home feed item as read optimistically in local cache (0ms) and syncs
     * asynchronously to the server via {@code POST /api/needs/seen} (or
     * {@code /api/agent-sessions/notices} for sessions), matching desktop {@code board-ui.js}.
     */
    static void markFeedItemReadAsync(BaseActivity a, SimpleFeedModel.FeedItem item) {
        if (a == null || item == null || !item.unread || a.session == null) return;
        boolean changed = SimpleFeedCache.markFeedItemRead(a.session, item);
        if (!changed) return;
        a.applyBadges();
        final ArkClient client = a.api;
        if (client == null) return;
        final String projId = (item.projectId != null && !item.projectId.isEmpty())
                ? item.projectId
                : a.session.projectId;
        final String query = (projId != null && !projId.isEmpty())
                ? ("?project=" + ArkClient.enc(projId))
                : "";
        if (item.isSession()) {
            final String sid = item.sessionId;
            Async.run(a, () -> {
                org.json.JSONArray ids = new org.json.JSONArray().put(sid);
                return client.post("/api/agent-sessions/notices" + query,
                        new JSONObject().put("seen", ids));
            }, ok -> BadgeStore.get().invalidate(), err -> {});
            return;
        }
        final List<String> keys = SimpleFeedCache.collectSeenKeys(item);
        if (keys.isEmpty()) return;
        Async.run(a, () -> {
            org.json.JSONArray arr = new org.json.JSONArray();
            for (String k : keys) arr.put(k);
            return client.post("/api/needs/seen" + query,
                    new JSONObject().put("items", arr).put("opened", arr));
        }, ok -> BadgeStore.get().invalidate(), err -> {});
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
        final String targetProjName = (projectName == null || projectName.isEmpty()) ? current.projectName : projectName;
        Async.run(a, () -> {
            AccountSession active = current;
            ArkClient client = a.api;
            boolean switched = false;
            if (!targetProj.isEmpty() && !targetProj.equals(active.projectId)) {
                JSONObject sw = client.post("/api/mobile/session/project",
                        new JSONObject()
                                .put("project_id", targetProj)
                                .put("permission", active.permission));
                active = active.withProject(
                        sw.optString("project_id", targetProj),
                        sw.optString("project", targetProjName),
                        sw.optString("permission", active.permission),
                        sw.optString("access", active.projectAccess));
                client = Accounts.client(active);
                switched = true;
            }
            String foundId = "";
            String foundTitle = title == null ? "" : title;
            try {
                JSONObject res = client.get("/api/agent-sessions");
                List<JSONObject> sorted = Transcript.sortSessions(res.optJSONArray("sessions"));
                if (unitUid != null && !unitUid.isEmpty()) {
                    for (JSONObject s : sorted) {
                        if (Transcript.linkedTo(s, unitUid) && !s.optString("id").isEmpty()) {
                            foundId = s.optString("id");
                            foundTitle = s.optString("title", foundTitle);
                            break;
                        }
                    }
                }
            } catch (ApiException ignored) {}
            return new Object[]{switched ? active : null, foundId, foundTitle};
        }, result -> {
            AccountSession updated = (AccountSession) result[0];
            String foundId = (String) result[1];
            String foundTitle = (String) result[2];
            if (updated != null) {
                a.session = updated;
                a.api = Accounts.client(updated);
                Accounts.update(a, updated);
                BadgeStore.get().invalidate();
            }
            if (!foundId.isEmpty()) {
                a.startActivity(RunActivity.intent(a, foundId, foundTitle));
            } else {
                a.startActivity(new Intent(a, AssistantActivity.class));
            }
        }, err -> {
            if (err.isSignedOut()) a.signedOut();
            else a.startActivity(new Intent(a, AssistantActivity.class));
        });
    }

    /** Opens a session in RunActivity without bouncing through Full Mode ShellActivity. */
    static void openSessionDirectly(BaseActivity a, String projectId, String projectName,
                                    String sessionId, String title) {
        if (a == null || sessionId == null || sessionId.isEmpty()) return;
        Intent dest = RunActivity.intent(a, sessionId, title);
        if (projectId == null || projectId.isEmpty() || projectId.equals(a.session.projectId)) {
            a.startActivity(dest);
            return;
        }
        AccountSession current = a.session;
        Async.run(a, () -> {
            JSONObject switched = a.api.post("/api/mobile/session/project",
                    new JSONObject()
                            .put("project_id", projectId)
                            .put("permission", current.permission));
            return current.withProject(
                    switched.optString("project_id", projectId),
                    switched.optString("project", projectName == null ? projectId : projectName),
                    switched.optString("permission", current.permission),
                    switched.optString("access", current.projectAccess));
        }, updated -> {
            a.session = updated;
            a.api = Accounts.client(updated);
            Accounts.update(a, updated);
            BadgeStore.get().invalidate();
            a.startActivity(dest);
        }, a::toastError);
    }
}
