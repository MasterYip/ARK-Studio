package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.text.Editable;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.inputmethod.EditorInfo;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Simple Mode Tab 1 — "首页 (Feed)": authentic Zhihu Mobile App Home layout (T-0273 R4):
 * <ul>
 *   <li>Top Zhihu capsule search bar ({@code ≡} project filter + {@code #0066FF} capsule input +
 *       solid Zhihu Blue {@code 搜索} button), kept persistent so live typing never loses focus.</li>
 *   <li>Horizontal Zhihu channel tabs ({@code 关注 | 推荐 | 热榜 | 审批 | 验收 | 决策 | 提问}) with
 *       crisp bottom underline indicator and right-side {@code 阅读流 | 瀑布流} layout toggle.</li>
 *   <li>Horizontal {@code #工程名} highlight cards ({@code N 条待处理 · M 运行中}) + unread ticker.</li>
 *   <li>Dual content renderers: Zhihu single-column reading cards (smart important+newest ranking
 *       in {@code 推荐}, authentic numbered Hot-List rows with heat metrics in {@code 热榜}) and
 *       strict authentic Xiaohongshu 2-column staggered waterfall.</li>
 * </ul>
 */
final class SimpleFeedPage extends ShellActivity.Page {
    private static final String[] CHANNELS = {
            SimpleFeedModel.FILTER_FOLLOWING,
            SimpleFeedModel.FILTER_ALL,
            SimpleFeedModel.FILTER_HOT,
            SimpleFeedModel.FILTER_APPROVAL,
            SimpleFeedModel.FILTER_ACCEPTANCE,
            SimpleFeedModel.FILTER_DECISION,
            SimpleFeedModel.FILTER_QUESTION
    };
    private static final int[] CHANNEL_LABELS = {
            R.string.simple_tab_following,
            R.string.simple_tab_all,
            R.string.simple_tab_hot,
            R.string.simple_tab_approval,
            R.string.simple_tab_acceptance,
            R.string.simple_tab_decision,
            R.string.simple_tab_question
    };

    private List<SimpleFeedModel.FeedItem> allItems = Collections.emptyList();
    private List<SimpleFeedModel.ProjectOption> projectOptions = Collections.emptyList();
    private final Set<String> selectedProjectIds = new LinkedHashSet<>();
    private String selectedChannel = SimpleFeedModel.FILTER_ALL;
    private String searchQuery = "";
    private long seenMutationVersion = -1L;

    // Persistent top search bar so live typing never loses focus across re-renders
    private LinearLayout searchBarHost;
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
            load(false);
        }
        super.show();
    }

    @Override
    void invalidate() {
        super.invalidate();
        allItems = Collections.emptyList();
        projectOptions = Collections.emptyList();
        selectedProjectIds.clear();
        searchQuery = "";
        searchBarHost = null;
        filterActiveDot = null;
        searchInput = null;
        clearSearchBtn = null;
        dynamicBody = null;
        seenMutationVersion = -1L;
    }

    private static final class FeedLoad {
        JSONObject board;
        JSONObject boot;
    }

    @Override
    void load(boolean user) {
        final ArkClient api = a.api;
        final String curProjId = a.session.projectId;
        final String curProjName = a.session.projectName;
        fetch(() -> {
            FeedLoad out = new FeedLoad();
            try {
                out.board = api.get(user ? "/api/me/board?fresh=1" : "/api/me/board");
            } catch (ApiException e) {
                if (e.isSignedOut()) throw e;
            }
            try {
                out.boot = api.get("/api/bootstrap");
            } catch (ApiException e) {
                if (out.board == null) throw e;
            }
            return out;
        }, data -> {
            seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            allItems = mergeBoardAndBootstrap(data.board, data.boot, curProjId, curProjName);
            projectOptions = SimpleFeedModel.extractProjects(data.board, allItems);
            Set<String> validIds = new LinkedHashSet<>();
            for (SimpleFeedModel.ProjectOption opt : projectOptions) validIds.add(opt.id);
            selectedProjectIds.retainAll(validIds);
            paint();
            rendered();
        }, this::failed);
    }

    static List<SimpleFeedModel.FeedItem> mergeBoardAndBootstrap(
            JSONObject board, JSONObject boot, String curProjId, String curProjName) {
        List<SimpleFeedModel.FeedItem> boardItems = SimpleFeedModel.parseBoard(board);
        List<SimpleFeedModel.FeedItem> bootItems = SimpleFeedModel.parseBootstrapNeeds(boot, curProjId, curProjName);
        if (boardItems.isEmpty()) return bootItems;
        if (bootItems.isEmpty()) return boardItems;

        Map<String, SimpleFeedModel.FeedItem> bootByKey = new HashMap<>();
        for (SimpleFeedModel.FeedItem b : bootItems) {
            if (!b.unitUid.isEmpty()) bootByKey.put(b.unitUid, b);
        }
        List<SimpleFeedModel.FeedItem> merged = new ArrayList<>(boardItems.size() + bootItems.size());
        Set<String> seenCurUids = new LinkedHashSet<>();
        for (SimpleFeedModel.FeedItem item : boardItems) {
            if (curProjId != null && curProjId.equals(item.projectId)
                    && item.isUnit() && bootByKey.containsKey(item.unitUid)) {
                SimpleFeedModel.FeedItem rich = bootByKey.get(item.unitUid);
                seenCurUids.add(item.unitUid);
                merged.add(rich.mediaCount() >= item.mediaCount() ? rich : item);
            } else {
                merged.add(item);
            }
        }
        for (SimpleFeedModel.FeedItem b : bootItems) {
            if (!b.isUnit() || !seenCurUids.contains(b.unitUid)) merged.add(b);
        }
        return merged;
    }

    private void ensureChromeInitialized() {
        if (searchBarHost != null && dynamicBody != null && content.getChildCount() >= 2
                && content.getChildAt(0) == searchBarHost) {
            return;
        }
        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(a, 24));

        searchBarHost = buildZhihuSearchBar();
        content.addView(searchBarHost, Ui.lp(Ui.MATCH, Ui.WRAP));

        dynamicBody = Ui.column(a);
        content.addView(dynamicBody, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    /** Authentic Zhihu Home top bar: {@code ≡} project filter + {@code #0066FF} capsule search + {@code 搜索} button. */
    private LinearLayout buildZhihuSearchBar() {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        bar.setPadding(Ui.dp(a, 10), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 6));

        // Left ≡ button (opens project filter ActionSheet)
        FrameLayout menuWrap = new FrameLayout(a);
        menuWrap.setContentDescription(a.getString(R.string.simple_filter_projects_title));
        TextView burger = Ui.label(a, "≡", 24f, ZhihuReviewCardView.zhihuTitle(a), false);
        burger.setGravity(Gravity.CENTER);
        menuWrap.addView(burger, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER));
        filterActiveDot = Ui.unreadDot(a, ZhihuReviewCardView.zhihuBrandBlue(), false);
        filterActiveDot.setVisibility(View.GONE);
        FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                Ui.dp(a, 7), Ui.dp(a, 7), Gravity.TOP | Gravity.END);
        dotLp.setMargins(0, Ui.dp(a, 6), Ui.dp(a, 5), 0);
        menuWrap.addView(filterActiveDot, dotLp);
        Ui.clickable(menuWrap, v -> showProjectFilterSheet());
        bar.addView(menuWrap, Ui.margins(a, Ui.dp(a, 38), Ui.dp(a, 38), 0, 0, 8, 0));

        // Zhihu Blue #0066FF 1.5dp border capsule search bar
        LinearLayout capsule = Ui.row(a);
        capsule.setGravity(Gravity.CENTER_VERTICAL);
        GradientDrawable capsuleBg = new GradientDrawable();
        capsuleBg.setColor(ZhihuReviewCardView.zhihuSurface(a));
        capsuleBg.setCornerRadius(Ui.dp(a, 999));
        capsuleBg.setStroke(Math.max(2, Ui.dp(a, 1.5f)), ZhihuReviewCardView.zhihuBrandBlue());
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
                    paintDynamicBody();
                }
            }
        });
        searchInput.setOnEditorActionListener((v, actionId, event) -> {
            if (actionId == EditorInfo.IME_ACTION_SEARCH) {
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
            searchInput.setText("");
            searchQuery = "";
            clearSearchBtn.setVisibility(View.GONE);
            paintDynamicBody();
        });
        capsule.addView(clearSearchBtn, Ui.lp(Ui.WRAP, Ui.dp(a, 30)));

        // Solid Zhihu Blue #0066FF "搜索" pill anchored inside right edge
        TextView searchBtn = Ui.oneLine(Ui.label(a, a.getString(R.string.simple_search_btn),
                12.5f, Color.WHITE, true));
        searchBtn.setGravity(Gravity.CENTER);
        searchBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBrandBlue(), 0, a, 999));
        searchBtn.setPadding(Ui.dp(a, 14), 0, Ui.dp(a, 14), 0);
        Ui.clickable(searchBtn, v -> {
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
        dynamicBody.removeAllViews();

        boolean waterfall = UiModeStore.LAYOUT_WATERFALL.equals(UiModeStore.getFeedLayout(a, a.session));
        int canvasBg = waterfall ? XiaohongshuCardView.xhsCanvas(a) : ZhihuReviewCardView.zhihuCanvas(a);
        scroll.setBackgroundColor(canvasBg);
        content.setBackgroundColor(canvasBg);
        if (filterActiveDot != null) {
            filterActiveDot.setVisibility(selectedProjectIds.isEmpty() ? View.GONE : View.VISIBLE);
        }

        // 1. Zhihu horizontal channel tabs + right-side 阅读流 | 瀑布流 toggle
        dynamicBody.addView(buildChannelTabsBar(waterfall), Ui.lp(Ui.MATCH, Ui.WRAP));

        // 2. Zhihu #工程名 horizontal highlight cards
        if (!projectOptions.isEmpty()) {
            dynamicBody.addView(buildProjectTopicCards(), Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        // 3. Unread ticker row (newest unread item)
        SimpleFeedModel.FeedItem newestUnread = findNewestUnread();
        if (newestUnread != null && searchQuery.trim().isEmpty()) {
            dynamicBody.addView(buildUnreadTicker(newestUnread), Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        // 8dp Zhihu canvas separator band before feed cards
        View band = new View(a);
        band.setBackgroundColor(canvasBg);
        dynamicBody.addView(band, Ui.lp(Ui.MATCH, Ui.dp(a, 8)));

        // 4. Filtered feed items (smart 推荐 & authentic 热榜 ranking)
        long nowMs = System.currentTimeMillis();
        List<SimpleFeedModel.FeedItem> visible = SimpleFeedModel.filterItems(
                allItems, selectedProjectIds, selectedChannel, searchQuery, nowMs);
        if (visible.isEmpty()) {
            dynamicBody.addView(buildEmptyState());
            return;
        }
        if (waterfall) {
            renderXiaohongshuWaterfall(visible);
        } else if (SimpleFeedModel.FILTER_HOT.equals(selectedChannel)) {
            for (int i = 0; i < visible.size(); i++) {
                SimpleFeedModel.FeedItem it = visible.get(i);
                dynamicBody.addView(ZhihuReviewCardView.createHotRow(
                        a, i + 1, it, nowMs, () -> openFeedItem(a, it)));
            }
        } else {
            boolean showRecommendBadges = SimpleFeedModel.FILTER_RECOMMEND.equals(selectedChannel);
            for (SimpleFeedModel.FeedItem it : visible) {
                dynamicBody.addView(ZhihuReviewCardView.create(
                        a, it, showRecommendBadges, nowMs, () -> openFeedItem(a, it)));
            }
        }
    }

    /** Zhihu horizontal text channel tabs with crisp 24dp×3dp active underline + layout switch pill. */
    private View buildChannelTabsBar(boolean waterfall) {
        LinearLayout strip = Ui.row(a);
        strip.setGravity(Gravity.CENTER_VERTICAL);
        strip.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        strip.setPadding(Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 4));

        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout tabsRow = Ui.row(a);
        tabsRow.setGravity(Gravity.BOTTOM);

        for (int i = 0; i < CHANNELS.length; i++) {
            final String ch = CHANNELS[i];
            boolean active = ch.equals(selectedChannel);
            LinearLayout tab = Ui.column(a);
            tab.setGravity(Gravity.CENTER_HORIZONTAL);
            tab.setPadding(Ui.dp(a, 9), Ui.dp(a, 6), Ui.dp(a, 9), Ui.dp(a, 4));

            TextView lbl = Ui.oneLine(Ui.label(a, a.getString(CHANNEL_LABELS[i]),
                    active ? 15.5f : 14.5f,
                    active ? ZhihuReviewCardView.zhihuTitle(a) : ZhihuReviewCardView.zhihuMuted(a),
                    active));
            tab.addView(lbl);

            View underline = new View(a);
            underline.setBackground(Ui.rounded(
                    active ? ZhihuReviewCardView.zhihuBrandBlue() : Color.TRANSPARENT, 0, a, 999));
            tab.addView(underline, Ui.margins(a, Ui.dp(a, 22), Ui.dp(a, 3), 0, 4, 0, 0));

            Ui.clickable(tab, v -> {
                if (!ch.equals(selectedChannel)) {
                    selectedChannel = ch;
                    paintDynamicBody();
                }
            });
            tabsRow.addView(tab, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        scroller.addView(tabsRow);
        strip.addView(scroller, Ui.lp(0, Ui.WRAP, 1f));

        strip.addView(buildLayoutToggle(waterfall), Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 2));
        return strip;
    }

    private View buildLayoutToggle(boolean waterfall) {
        LinearLayout box = Ui.row(a);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        box.setPadding(Ui.dp(a, 2.5f), Ui.dp(a, 2.5f), Ui.dp(a, 2.5f), Ui.dp(a, 2.5f));
        box.addView(layoutOption(R.string.simple_layout_toggle_zhihu, !waterfall, () -> {
            if (waterfall) {
                UiModeStore.setFeedLayout(a, a.session, UiModeStore.LAYOUT_ZHIHU);
                paintDynamicBody();
            }
        }));
        box.addView(layoutOption(R.string.simple_layout_toggle_waterfall, waterfall, () -> {
            if (!waterfall) {
                UiModeStore.setFeedLayout(a, a.session, UiModeStore.LAYOUT_WATERFALL);
                paintDynamicBody();
            }
        }));
        return box;
    }

    private View layoutOption(int labelRes, boolean active, Runnable onTap) {
        TextView btn = Ui.oneLine(Ui.mediumLabel(a, a.getString(labelRes), 11f,
                active ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuMuted(a)));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
        btn.setBackground(active ? Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), 0, a, 999) : null);
        Ui.clickable(btn, v -> onTap.run());
        return btn;
    }

    /** Zhihu {@code #工程名} horizontal highlight cards strip. */
    private View buildProjectTopicCards() {
        LinearLayout wrap = Ui.column(a);
        wrap.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
        wrap.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 8));

        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(a);
        row.setPadding(Ui.dp(a, 14), 0, Ui.dp(a, 14), 0);

        for (SimpleFeedModel.ProjectOption opt : projectOptions) {
            boolean selected = selectedProjectIds.contains(opt.id);
            LinearLayout card = Ui.column(a);
            GradientDrawable bg = new GradientDrawable();
            bg.setColor(ZhihuReviewCardView.zhihuTopicCardBg(a));
            bg.setCornerRadius(Ui.dp(a, 10));
            if (selected) {
                bg.setStroke(Math.max(2, Ui.dp(a, 1.5f)), ZhihuReviewCardView.zhihuBrandBlue());
            }
            card.setBackground(bg);
            card.setPadding(Ui.dp(a, 12), Ui.dp(a, 9), Ui.dp(a, 12), Ui.dp(a, 9));
            card.setMinimumWidth(Ui.dp(a, 136));

            TextView line1 = Ui.oneLine(Ui.label(a, "#" + opt.name, 13.5f,
                    selected ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuTitle(a), true));
            card.addView(line1);

            LinearLayout line2 = Ui.row(a);
            line2.setGravity(Gravity.CENTER_VERTICAL);
            line2.setPadding(0, Ui.dp(a, 4), 0, 0);
            if (opt.unreadCount > 0 || opt.runningAgents > 0) {
                line2.addView(Ui.unreadDot(a, opt.unreadCount > 0 ? Ui.warn(a) : Ui.ok(a), false));
            }
            String sub = opt.runningAgents > 0
                    ? a.getString(R.string.simple_topic_meta, opt.itemCount, opt.runningAgents)
                    : a.getString(R.string.simple_topic_meta_pending, opt.itemCount);
            line2.addView(Ui.oneLine(Ui.label(a, sub, 11.5f, ZhihuReviewCardView.zhihuMuted(a), false)));
            card.addView(line2);

            Ui.clickable(card, v -> {
                if (selectedProjectIds.size() == 1 && selectedProjectIds.contains(opt.id)) {
                    selectedProjectIds.clear();
                } else {
                    selectedProjectIds.clear();
                    selectedProjectIds.add(opt.id);
                }
                paintDynamicBody();
            });
            row.addView(card, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        scroller.addView(row);
        wrap.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));
        return wrap;
    }

    /** Sleek 1-line unread ticker row below topic cards (like Zhihu's top live notice strip). */
    private View buildUnreadTicker(SimpleFeedModel.FeedItem item) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(a));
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

    private SimpleFeedModel.FeedItem findNewestUnread() {
        for (SimpleFeedModel.FeedItem it : allItems) {
            if (!it.unread) continue;
            if (!selectedProjectIds.isEmpty() && !selectedProjectIds.contains(it.projectId)) continue;
            return it;
        }
        return null;
    }

    /** Authentic Xiaohongshu 2-column staggered masonry grid: 8dp outer padding, 8dp gutter, 8dp row gap. */
    private void renderXiaohongshuWaterfall(List<SimpleFeedModel.FeedItem> items) {
        SimpleFeedModel.WaterfallColumns cols = SimpleFeedModel.splitWaterfallColumns(items);
        LinearLayout masonry = Ui.row(a);
        masonry.setGravity(Gravity.TOP);
        masonry.setPadding(Ui.dp(a, 8), 0, Ui.dp(a, 8), 0);

        LinearLayout leftCol = Ui.column(a);
        for (SimpleFeedModel.FeedItem it : cols.left) {
            leftCol.addView(XiaohongshuCardView.create(a, it, () -> openFeedItem(a, it)));
        }

        LinearLayout rightCol = Ui.column(a);
        for (SimpleFeedModel.FeedItem it : cols.right) {
            rightCol.addView(XiaohongshuCardView.create(a, it, () -> openFeedItem(a, it)));
        }

        LinearLayout.LayoutParams leftLp = Ui.lp(0, Ui.WRAP, 1f);
        leftLp.setMarginEnd(Ui.dp(a, 4));
        LinearLayout.LayoutParams rightLp = Ui.lp(0, Ui.WRAP, 1f);
        rightLp.setMarginStart(Ui.dp(a, 4));
        masonry.addView(leftCol, leftLp);
        masonry.addView(rightCol, rightLp);
        dynamicBody.addView(masonry, Ui.lp(Ui.MATCH, Ui.WRAP));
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
        boolean hasFilter = !selectedProjectIds.isEmpty()
                || !SimpleFeedModel.FILTER_ALL.equals(selectedChannel)
                || !searchQuery.trim().isEmpty();
        if (hasFilter) {
            Button reset = Ui.button(a, a.getString(R.string.simple_feed_reset_filter), false, false);
            reset.setOnClickListener(v -> {
                selectedProjectIds.clear();
                selectedChannel = SimpleFeedModel.FILTER_ALL;
                searchQuery = "";
                if (searchInput != null) searchInput.setText("");
                paintDynamicBody();
            });
            card.addView(reset, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 14, 0, 0));
        }
        return card;
    }

    /** Opens a Zhihu-style bottom ActionSheet to filter projects (single tap or multi-select). */
    private void showProjectFilterSheet() {
        if (projectOptions.isEmpty()) {
            a.openProjectSwitcher();
            return;
        }
        ActionSheet.Builder sheet = ActionSheet.with(a)
                .title(a.getString(R.string.simple_filter_projects_title));
        sheet.add(ActionSheet.Item.of(
                "all",
                a.getString(R.string.simple_all_projects),
                R.drawable.ic_web_overview,
                1,
                () -> {
                    selectedProjectIds.clear();
                    paintDynamicBody();
                }).withBadge(selectedProjectIds.isEmpty() ? "✓" : ""));

        for (SimpleFeedModel.ProjectOption opt : projectOptions) {
            boolean checked = selectedProjectIds.contains(opt.id);
            String badge = checked ? "✓" : (opt.itemCount > 0 ? String.valueOf(opt.itemCount) : "");
            String sub = opt.runningAgents > 0
                    ? a.getString(R.string.simple_topic_meta, opt.itemCount, opt.runningAgents)
                    : a.getString(R.string.simple_topic_meta_pending, opt.itemCount);
            sheet.add(ActionSheet.Item.of(
                    "proj:" + opt.id,
                    "#" + opt.name,
                    R.drawable.ic_web_folder,
                    2,
                    () -> {
                        if (selectedProjectIds.contains(opt.id)) selectedProjectIds.remove(opt.id);
                        else selectedProjectIds.add(opt.id);
                        paintDynamicBody();
                    }).withSubtitle(sub).withBadge(badge));
        }
        sheet.show();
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
        if (item.isSession()) {
            openSessionDirectly(a, item.projectId, item.projectName, item.sessionId, item.title);
            return;
        }
        a.startActivity(SimpleFeedDetailActivity.intent(a, item));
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
