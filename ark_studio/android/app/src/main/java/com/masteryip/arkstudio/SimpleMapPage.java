/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.graphics.Color;
import android.os.Bundle;
import android.os.SystemClock;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.util.Log;
import android.view.Gravity;
import android.view.View;
import android.widget.ArrayAdapter;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ListView;
import android.widget.ScrollView;
import android.widget.Spinner;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.MapScopeFoldState;
import com.masteryip.arkstudio.model.MapViewPrefs;
import com.masteryip.arkstudio.model.ResearchLineScope;
import com.masteryip.arkstudio.model.ResearchTreeLayout;
import com.masteryip.arkstudio.model.TopicLocalGraph;
import com.masteryip.arkstudio.model.feed.FeedMapTarget;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.GraphLoadingView;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.ResearchTreeGuideView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.TreeSet;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;

/**
 * Simple Mode Tab 2 — "地图 (Map)" (T-0273 R12):
 * embeds Topics ({@code 专题}), Full Map ({@code 完整地图}), all 5 graph layout modes
 * ({@code 力导图 / 思维图 / 节点图 / 时间节点图 / 甘特图}), and Research Line filtering ({@code 研究线筛选})
 * directly inside {@link ShellActivity} with a full-bleed read-only interactive graph viewport.
 */
final class SimpleMapPage extends ShellActivity.Page implements GraphCanvas.Listener, View.OnClickListener {
    private final Runnable reloadRun = new Runnable() { @Override public void run() { load(true); } };
    private static final GraphModel.Mode[] MODES = {
            GraphModel.Mode.FORCE,
            GraphModel.Mode.MIND,
            GraphModel.Mode.NODE,
            GraphModel.Mode.TIME_NODE,
            GraphModel.Mode.GANTT,
            GraphModel.Mode.ROADMAP
    };
    private static final int[] MODE_LABELS = {
            R.string.simple_map_mode_force,
            R.string.simple_map_mode_mind,
            R.string.simple_map_mode_node,
            R.string.simple_map_mode_timeline,
            R.string.simple_map_mode_gantt,
            R.string.simple_map_mode_roadmap
    };
    private static final int[] MODE_ICONS = {
            R.drawable.ic_web_map,
            R.drawable.ic_web_branch,
            R.drawable.ic_web_layers,
            R.drawable.ic_pulse_clock,
            R.drawable.ic_web_activity,
            R.drawable.ic_web_route
    };

    private static final class LoadResult {
        final GraphModel model;
        final JSONObject rawGraph;
        final JSONObject rawTopics;
        final JSONArray topics;
        final JSONObject branches;
        final String prefix;
        final JSONObject settings;
        final JSONObject vocabulary;
        final boolean updatedMeta;
        final boolean updatedBoot;
        final String projectId;

        LoadResult(GraphModel model, JSONObject rawGraph, JSONObject rawTopics, JSONArray topics,
                   JSONObject branches, String prefix, JSONObject settings, JSONObject vocabulary,
                   boolean updatedMeta, boolean updatedBoot, String projectId) {
            this.model = model;
            this.rawGraph = rawGraph;
            this.rawTopics = rawTopics;
            this.topics = topics;
            this.branches = branches;
            this.prefix = prefix;
            this.settings = settings;
            this.vocabulary = vocabulary;
            this.updatedMeta = updatedMeta;
            this.updatedBoot = updatedBoot;
            this.projectId = projectId;
        }
    }

    private final LinearLayout rootView;
    private final View filterActiveDot;
    private final TextView scopeChip;
    private final TextView modeChip;
    private final FrameLayout filterBtnWrap;
    private final ImageView filterIcon;
    private final TextView filterBadge;
    private final FrameLayout denseBannerSlot;
    private final FrameLayout graphStage;
    private final GraphCanvas ganttCanvas;
    private final LinearLayout zoomBar;
    private final RoadmapPanel.ViewBar viewBar;

    private ForceSurface force;
    private RoadmapPanel roadmapPanel;
    private boolean forceInitPosted;
    private GraphLoadingView loadingView;
    private View overlayView;

    private GraphModel graph;
    private GraphModel.Scene scene;
    private GraphModel.Mode mode = GraphModel.Mode.ROADMAP;
    private GraphModel.Mode lastGraphMode = GraphModel.Mode.FORCE;
    private String activeTopicRef = "";
    private String activeLine = "";
    private String selected = "";
    private String linePrefix = "branch";
    private JSONObject rawTopics = new JSONObject();
    private JSONArray topics = new JSONArray();
    private JSONObject branches = new JSONObject();
    private JSONObject graphSettings;
    private JSONObject graphVocabulary;
    private String bootstrapProjectId = "";
    private final Map<String, JSONObject> graphCache = new HashMap<>();

    // Native filter fields (used in Gantt mode)
    private String query = "";
    private String type = "";
    private String status = "";
    private String relation = "";

    // Shared ForceSurface filter/camera state
    private int activeFilterCount;
    private boolean filtersPanelOpen;
    private String forceCamera;
    private String pendingLocate;
    private List<String> locateCandidates;
    private boolean forcePainted;

    private int fetchGeneration;
    private int layoutGeneration;
    private boolean metaLoaded;
    private boolean loadingInFlight;
    private long mapLoadStartMs;
    private Runnable loadingFallback;
    private long seenMutationVersion = -1L;

    SimpleMapPage(ShellActivity activity) {
        super(activity);
        rootView = Ui.column(a);
        rootView.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));

        // 1. Ultra-minimal single top bar (~46dp) maximizing graph viewport (~90% screen height):
        //    [≡] [#Project ▾] [Scope (Full Map / Topic / Line) ▾]   [Mode ▾] [Filter] [⋮]
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setBackgroundColor(ZhihuReviewCardView.zhihuChrome(a));
        header.setPadding(Ui.dp(a, 6), Ui.dp(a, 5), Ui.dp(a, 6), Ui.dp(a, 5));
        header.setMinimumHeight(Ui.dp(a, 46));

        FrameLayout menuWrap = new FrameLayout(a);
        menuWrap.setContentDescription(a.getString(R.string.simple_quick_menu_title));
        menuWrap.setTooltipText(a.getString(R.string.simple_quick_menu_title));
        ImageView burger = new ImageView(a);
        burger.setImageResource(R.drawable.ic_zhihu_menu);
        burger.setColorFilter(ZhihuReviewCardView.zhihuTitle(a));
        burger.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        menuWrap.addView(burger, new FrameLayout.LayoutParams(
                Ui.dp(a, 20), Ui.dp(a, 20), Gravity.CENTER));
        filterActiveDot = Ui.unreadDot(a, ZhihuReviewCardView.zhihuBlue(a), false);
        filterActiveDot.setVisibility(View.GONE);
        FrameLayout.LayoutParams dotLp = new FrameLayout.LayoutParams(
                Ui.dp(a, 6), Ui.dp(a, 6), Gravity.TOP | Gravity.END);
        dotLp.setMargins(0, Ui.dp(a, 5), Ui.dp(a, 4), 0);
        menuWrap.addView(filterActiveDot, dotLp);
        menuWrap.setTag("menu");
        Ui.clickable(menuWrap, this);
        header.addView(menuWrap, Ui.margins(a, Ui.dp(a, 34), Ui.dp(a, 34), 0, 0, 4, 0));

        FrameLayout scopeWrap = new FrameLayout(a);
        scopeChip = Ui.oneLine(Ui.mediumLabel(a, "", 12.5f, ZhihuReviewCardView.zhihuTitle(a)));
        scopeChip.setGravity(Gravity.CENTER_VERTICAL);
        scopeChip.setPadding(Ui.dp(a, 8), Ui.dp(a, 5), Ui.dp(a, 8), Ui.dp(a, 5));
        scopeChip.setContentDescription(a.getString(R.string.simple_map_scope_title));
        scopeChip.setTag("scope");
        Ui.clickable(scopeChip, this);
        scopeWrap.addView(scopeChip, new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.START | Gravity.CENTER_VERTICAL));
        LinearLayout.LayoutParams scopeLp = Ui.margins(a, 0, Ui.WRAP, 0, 0, 5, 0);
        scopeLp.weight = 1f;
        header.addView(scopeWrap, scopeLp);

        modeChip = Ui.oneLine(Ui.mediumLabel(a, "", 12f, ZhihuReviewCardView.zhihuTitle(a)));
        modeChip.setGravity(Gravity.CENTER);
        modeChip.setPadding(Ui.dp(a, 8), Ui.dp(a, 5), Ui.dp(a, 8), Ui.dp(a, 5));
        modeChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        modeChip.setContentDescription(a.getString(R.string.simple_map_pick_mode));
        modeChip.setTag("mode");
        Ui.clickable(modeChip, this);
        header.addView(modeChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 2, 0));

        filterBtnWrap = new FrameLayout(a);
        filterBtnWrap.setContentDescription(a.getString(R.string.graph_filter));
        filterBtnWrap.setTooltipText(a.getString(R.string.graph_filter));
        filterBtnWrap.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 18));
        filterIcon = new ImageView(a);
        filterIcon.setImageResource(R.drawable.ic_web_filter);
        filterIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(a));
        filterBtnWrap.addView(filterIcon,
                new FrameLayout.LayoutParams(Ui.dp(a, 17), Ui.dp(a, 17), Gravity.CENTER));

        filterBadge = Ui.label(a, "", 9f, Color.WHITE, true);
        filterBadge.setGravity(Gravity.CENTER);
        filterBadge.setMinWidth(Ui.dp(a, 13));
        filterBadge.setPadding(Ui.dp(a, 2.5f), 0, Ui.dp(a, 2.5f), 0);
        filterBadge.setBackground(Ui.rounded(Ui.primaryBtn(a), 0, a, 9));
        filterBadge.setVisibility(View.GONE);
        FrameLayout.LayoutParams badgeLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.dp(a, 13), Gravity.TOP | Gravity.END);
        badgeLp.topMargin = Ui.dp(a, 3);
        badgeLp.setMarginEnd(Ui.dp(a, 2));
        filterBtnWrap.addView(filterBadge, badgeLp);
        filterBtnWrap.setTag("filter");
        Ui.clickable(filterBtnWrap, this);
        header.addView(filterBtnWrap, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));

        FrameLayout moreWrap = new FrameLayout(a);
        moreWrap.setContentDescription(a.getString(R.string.simple_map_more_actions));
        moreWrap.setTooltipText(a.getString(R.string.simple_map_more_actions));
        moreWrap.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 18));
        ImageView moreIcon = new ImageView(a);
        moreIcon.setImageResource(R.drawable.ic_web_more);
        moreIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(a));
        moreWrap.addView(moreIcon,
                new FrameLayout.LayoutParams(Ui.dp(a, 17), Ui.dp(a, 17), Gravity.CENTER));
        moreWrap.setTag("more");
        Ui.clickable(moreWrap, this);
        header.addView(moreWrap, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));

        rootView.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
        viewBar = new RoadmapPanel.ViewBar(a, this);
        rootView.addView(viewBar.root, Ui.lp(Ui.MATCH, Ui.WRAP));
        rootView.addView(Ui.divider(a));
        denseBannerSlot = new FrameLayout(a);
        denseBannerSlot.setVisibility(View.GONE);
        rootView.addView(denseBannerSlot, Ui.lp(Ui.MATCH, Ui.WRAP));
        graphStage = new FrameLayout(a);
        graphStage.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(a));
        rootView.addView(graphStage, Ui.lp(Ui.MATCH, 0, 1f));

        ganttCanvas = new GraphCanvas(a, this);
        ganttCanvas.setVisibility(View.GONE);
        graphStage.addView(ganttCanvas, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        zoomBar = Ui.row(a);
        zoomBar.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 12));
        zoomBar.setElevation(Ui.dp(a, 2));
        zoomBar.addView(zoomAction("−", a.getString(R.string.graph_zoom_out), "zoom_out"));
        zoomBar.addView(zoomAction("+", a.getString(R.string.graph_zoom_in), "zoom_in"));
        zoomBar.addView(zoomAction(a.getString(R.string.graph_fit), a.getString(R.string.graph_fit), "zoom_fit"));
        zoomBar.setVisibility(View.GONE);
        FrameLayout.LayoutParams zoomLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        zoomLp.setMargins(0, 0, Ui.dp(a, 10), Ui.dp(a, 10));
        graphStage.addView(zoomBar, zoomLp);

        mode = loadSavedMode();
        if (usesSharedGraph()) lastGraphMode = mode;
        syncFilterDot();
        renderControlRow();
        updateFilterBadge();
    }

    void syncFilterDot() {
        if (filterActiveDot != null) {
            filterActiveDot.setVisibility(
                    UiModeStore.hasHiddenFeedProjects(a, a.session) ? View.VISIBLE : View.GONE);
        }
    }

    void prewarmSurface() {
        if (a.isFinishing() || a.isDestroyed()) return;
        if (usesSharedGraph() && force == null) {
            attachForceSurface();
            if (force != null) { force.setVisibility(View.VISIBLE); force.setHostActive(pageVisible); }
        }
        if (graph == null && activeTopicRef.isEmpty()) {
            hydrateFromWarmCache(true);
        }
    }

    @Override
    View view() {
        return rootView;
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.simple_nav_map);
    }

    @Override
    void saveState(Bundle state) {
        state.putString("map_mode", mode.name());
        state.putString("map_topic", activeTopicRef);
        state.putString("map_line", activeLine);
        state.putString("map_selected", selected);
        if (forceCamera != null) state.putString("map_camera", forceCamera);
    }

    @Override
    void restoreState(Bundle state) {
        String savedMode = state.getString("map_mode", GraphModel.Mode.ROADMAP.name());
        mode = GraphModel.Mode.valueOf(MapViewPrefs.parseStoredMode(savedMode, true, false));
        activeTopicRef = safe(state.getString("map_topic"));
        activeLine = safe(state.getString("map_line"));
        selected = safe(state.getString("map_selected"));
        forceCamera = state.getString("map_camera", null);
        MapScopeRequest.take(a); // the saved scope already reflects it
        renderControlRow();
    }

    private boolean pageVisible = false;

    @Override
    void show() {
        pageVisible = true;
        applyScopeRequest(MapScopeRequest.take(a));
        syncFilterDot();
        if (mode == GraphModel.Mode.ROADMAP) {
            if (roadmapPanel != null) roadmapPanel.setVisibility(View.VISIBLE);
            openRoadmap(seenMutationVersion != SimpleFeedDetailActivity.mutationVersion);
            seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            return;
        }
        if (!loaded && activeTopicRef.isEmpty() && graph == null) {
            hydrateFromWarmCache(false);
        }
        updateSurfaces();
        if (usesSharedGraph() && !forcePainted && overlayView == null) showLoadingView();
        if (force != null) {
            force.setBackgroundColor(Ui.isDark(a) ? 0xFF0F141C : 0xFFF5F6F8);
            final ForceSurface targetForce = force;
            rootView.postOnAnimation(() -> {
                if (pageVisible && force == targetForce && !a.isFinishing() && !a.isDestroyed()) {
                    targetForce.onResume();
                }
            });
        }
        if (!loaded) {
            if (graph != null && scene == null && force != null) renderGraph(true);
            if (!loadingInFlight) load(false);
        } else if (seenMutationVersion != SimpleFeedDetailActivity.mutationVersion) {
            load(true);
        } else if (graph != null && scene == null) {
            renderGraph(true);
        } else if (graph != null && scene != null && !scene.boxes.isEmpty()) {
            if (!usesSharedGraph() || forcePainted) hideLoadingView();
            else if (loadingView != null && loadingFallback == null) armLoadingFallback(layoutGeneration, 15000);
        }
    }

    @Override
    void hide() {
        pageVisible = false;
        super.hide();
        cancelLoadingFallback();
        if (force != null) { force.setHostActive(false); force.onPause(); }
        if (roadmapPanel != null) roadmapPanel.setVisibility(View.GONE);
    }

    @Override
    void invalidate() {
        super.invalidate();
        ++fetchGeneration;
        ++layoutGeneration;
        activeTopicRef = "";
        activeLine = "";
        selected = "";
        query = "";
        type = "";
        status = "";
        relation = "";
        activeFilterCount = 0;
        filtersPanelOpen = false;
        forceCamera = null;
        pendingLocate = null;
        locateCandidates = null;
        forcePainted = false;
        forceInitPosted = false;
        seenMutationVersion = -1L;
        graph = null;
        scene = null;
        rawTopics = new JSONObject();
        topics = new JSONArray();
        branches = new JSONObject();
        linePrefix = "branch";
        graphSettings = null;
        graphVocabulary = null;
        bootstrapProjectId = "";
        metaLoaded = false;
        loadingInFlight = false;
        warmDiskRequested = false;
        mapLoadStartMs = 0L;
        cancelLoadingFallback();
        graphCache.clear();
        if (force != null) {
            force.resetEnvironment();
            force.refreshAppearance(a);
        }
        if (roadmapPanel != null) roadmapPanel.reset();
        mode = loadSavedMode();
        if (usesSharedGraph()) lastGraphMode = mode;
        denseBannerSlot.setVisibility(View.GONE);
        clearOverlay();
        hideLoadingView();
        syncFilterDot();
        updateFilterBadge();
        renderControlRow();
    }

    @Override
    void release() {
        ++fetchGeneration;
        ++layoutGeneration;
        loadingInFlight = false;
        forceInitPosted = false;
        mapLoadStartMs = 0L;
        cancelLoadingFallback();
        hideLoadingView();
        if (force != null) {
            force.release();
            force = null;
        }
        if (roadmapPanel != null) {
            roadmapPanel.release();
            roadmapPanel = null;
        }
    }

    @Override
    void loading() {
        if (graph == null && activeTopicRef.isEmpty()) {
            hydrateFromWarmCache(true);
        }
        if (graph == null) {
            showLoadingView();
        }
    }

    @Override
    void load(boolean user) {
        if (mode == GraphModel.Mode.ROADMAP) { openRoadmap(user); return; }
        loadData(user, user || !metaLoaded);
    }

    // --------------------------------------------------- Network & Data

    private boolean warmDiskRequested;

    private boolean hydrateFromWarmCache(boolean renderNow) {
        if (graph != null || !activeTopicRef.isEmpty() || a.session == null) return false;
        SimpleFeedCache.MapSnapshot warm = SimpleFeedCache.peekMapFast(a.session);
        if (warm == null || warm.graph == null) {
            if (!warmDiskRequested) {
                warmDiskRequested = true;
                final com.masteryip.arkstudio.data.AccountSession snapSession = a.session;
                final int gen = fetchGeneration;
                SimpleFeedCache.warmMapDiskAsync(a, snapSession, diskSnap -> {
                    if (gen != fetchGeneration || graph != null || !activeTopicRef.isEmpty()
                            || a.isFinishing() || a.isDestroyed() || a.session != snapSession) return;
                    applyWarmMapSnapshotAsync(diskSnap, true);
                });
            }
            return false;
        }
        applyWarmMapSnapshotAsync(warm, renderNow);
        return true;
    }

    private void applyWarmMapSnapshotAsync(SimpleFeedCache.MapSnapshot warm, boolean renderNow) {
        if (warm == null || warm.graph == null || a.session == null) return;
        final String projectId = safe(a.session.projectId);
        if (warm.topics != null) {
            rawTopics = warm.topics;
            JSONArray items = warm.topics.optJSONArray("items");
            if (items != null) topics = items;
        }
        if (warm.branches != null) {
            branches = warm.branches;
            linePrefix = ResearchLineScope.effectivePrefix(warm.branches, linePrefix);
        }
        if (warm.topics != null && warm.branches != null) {
            metaLoaded = true;
        }
        if (warm.boot != null) {
            JSONObject manifest = warm.boot.optJSONObject("manifest");
            graphSettings = manifest != null
                    ? manifest.optJSONObject("settings")
                    : warm.boot.optJSONObject("settings");
            graphVocabulary = warm.boot.optJSONObject("vocabulary");
            bootstrapProjectId = projectId;
        }
        graphCache.put("", warm.graph);
        renderControlRow();
        final int gen = fetchGeneration;
        final JSONObject rawGraphJson = warm.graph;
        final String prefix = linePrefix;
        // Build GraphModel off the main thread so switching to Map never blocks UI frames.
        SimpleFeedCache.runBackground(() -> {
            GraphModel built = new GraphModel(rawGraphJson, prefix);
            Async.main().post(() -> {
                if (gen != fetchGeneration || graph != null || !activeTopicRef.isEmpty()
                        || a.isFinishing() || a.isDestroyed()) return;
                graph = built;
                if (!graph.nodes.containsKey(selected)) selected = "";
                if (renderNow) {
                    renderGraph(true);
                }
            });
        });
    }

    private static String graphPath(String topicRef) {
        if (topicRef == null || topicRef.isEmpty()) {
            return "/api/graph/snapshot?bodies=0";
        }
        return "/api/units/" + ArkClient.enc(topicRef) + "/members";
    }

    private void loadData(boolean forceRefresh, boolean reloadMeta) {
        final int gen = ++fetchGeneration;
        final ArkClient api = a.api;
        final String projectId = a.session == null ? "" : safe(a.session.projectId);
        final String topicRef = activeTopicRef;

        if (forceRefresh) {
            graphCache.clear();
        }

        boolean paintedWarm = false;
        if (!forceRefresh && topicRef.isEmpty() && graph == null) {
            paintedWarm = hydrateFromWarmCache(true);
        }
        final boolean silentRefresh = paintedWarm
                || (!forceRefresh && topicRef.isEmpty() && graph != null && !loaded);

        final boolean needMeta = forceRefresh || reloadMeta || !metaLoaded;
        final boolean needBoot = forceRefresh || graphSettings == null || !projectId.equals(bootstrapProjectId);

        if (!silentRefresh && !forceRefresh && !needMeta && !needBoot && graphCache.containsKey(topicRef)) {
            loadingInFlight = false;
            a.setTopRefreshSpinning(false);
            final JSONObject cachedJson = graphCache.get(topicRef);
            final String prefix = linePrefix;
            Async.run(a, () -> new GraphModel(cachedJson, prefix), model -> {
                if (gen != fetchGeneration) return;
                graph = model;
                if (!graph.nodes.containsKey(selected)) selected = "";
                loaded = true;
                renderGraph(true);
            }, err -> {
                if (gen == fetchGeneration) handleLoadError(err);
            });
            return;
        }

        if (!silentRefresh && (graph == null || !graphCache.containsKey(topicRef))) {
            showLoadingView();
        }
        loadingInFlight = true;
        final long loadStartMs = SystemClock.elapsedRealtime();
        if (!silentRefresh) {
            mapLoadStartMs = loadStartMs;
            a.setTopRefreshSpinning(true);
        }
        final String existingPrefix = linePrefix;
        final JSONObject prevRawGraph = graphCache.get(topicRef);
        final JSONObject cachedSnapshot = graphCache.get("");

        Async.run(a, () -> {
            Future<JSONObject> graphFut = SimpleFeedCache.submit(
                    () -> fetchGraph(api, topicRef, forceRefresh, cachedSnapshot));
            Future<JSONObject> topicsFut = needMeta
                    ? SimpleFeedCache.submit(() -> optionalGet(api, "/api/topics", forceRefresh))
                    : null;
            Future<JSONObject> branchesFut = needMeta
                    ? SimpleFeedCache.submit(() -> optionalGet(api, "/api/project/branches", forceRefresh))
                    : null;
            Future<JSONObject> bootFut = needBoot
                    ? SimpleFeedCache.submit(() -> optionalGet(api, "/api/bootstrap", forceRefresh))
                    : null;

            JSONObject graphJson = awaitRequired(graphFut);
            JSONObject topicsJson = topicsFut == null ? null : awaitOptional(topicsFut, new JSONObject());
            JSONObject branchesJson = branchesFut == null ? null : awaitOptional(branchesFut, new JSONObject());
            JSONObject bootJson = bootFut == null ? null : awaitOptional(bootFut, new JSONObject());

            String nextPrefix = existingPrefix;
            if (branchesJson != null) {
                String p = branchesJson.optString("prefix", "");
                if (!p.isEmpty()) nextPrefix = p;
            }
            JSONArray nextTopics = topicsJson == null ? null : topicsJson.optJSONArray("items");
            JSONObject nextSettings = null;
            JSONObject nextVocab = null;
            if (bootJson != null) {
                JSONObject manifest = bootJson.optJSONObject("manifest");
                nextSettings = manifest != null
                        ? manifest.optJSONObject("settings")
                        : bootJson.optJSONObject("settings");
                nextVocab = bootJson.optJSONObject("vocabulary");
            }

            GraphModel model = new GraphModel(graphJson, nextPrefix);
            return new LoadResult(model, graphJson, topicsJson, nextTopics, branchesJson, nextPrefix,
                    nextSettings, nextVocab, needMeta, needBoot, projectId);
        }, result -> {
            if (gen != fetchGeneration) return;
            loadingInFlight = false;
            a.setTopRefreshSpinning(false);
            Log.i("ARK_PERF", "map_data_ms="
                    + (SystemClock.elapsedRealtime() - loadStartMs)
                    + " nodes=" + result.model.nodes.size()
                    + (silentRefresh ? " source=revalidate" : ""));
            graphCache.put(topicRef, result.rawGraph);
            if (result.updatedMeta) {
                metaLoaded = true;
                if (result.rawTopics != null) rawTopics = result.rawTopics;
                if (result.topics != null) topics = result.topics;
                if (result.branches != null) branches = result.branches;
                linePrefix = result.prefix;
            }
            if (result.updatedBoot) {
                graphSettings = result.settings;
                graphVocabulary = result.vocabulary;
                bootstrapProjectId = result.projectId;
            }
            if (topicRef.isEmpty() && result.rawGraph != null) {
                SimpleFeedCache.saveMap(a.session, result.rawGraph, rawTopics, branches);
            }
            graph = result.model;
            if (!graph.nodes.containsKey(selected)) selected = "";
            seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            loaded = true;
            renderControlRow();
            boolean prefixUnchanged = existingPrefix.equals(linePrefix);
            boolean unchangedWarm = silentRefresh && forcePainted && prefixUnchanged
                    && prevRawGraph != null && result.rawGraph != null
                    && prevRawGraph.toString().equals(result.rawGraph.toString());
            if (!unchangedWarm) {
                renderGraph(!silentRefresh);
            }
        }, error -> {
            if (gen != fetchGeneration) return;
            loadingInFlight = false;
            a.setTopRefreshSpinning(false);
            if (silentRefresh) {
                if (error.isSignedOut()) a.signedOut();
            } else {
                handleLoadError(error);
            }
        });
    }

    private void handleLoadError(ApiException error) {
        if (error.isSignedOut()) {
            a.signedOut();
            return;
        }
        if (graph != null && (error.isNetwork() || error.getStatus() >= 500)) {
            hideLoadingView();
            a.toastError(error);
            return;
        }
        showOverlay(ShellActivity.stateView(a, error, reloadRun));
    }

    /** A topic map is its members plus its part_of descendants, read from the project snapshot. */
    private static JSONObject fetchGraph(ArkClient api, String topicRef, boolean fresh, JSONObject snapshot)
            throws ApiException {
        String path = graphPath(topicRef);
        JSONObject direct = fresh ? api.getFresh(path) : api.get(path);
        if (topicRef.isEmpty()) return direct;
        JSONObject full = snapshot != null ? snapshot : optionalGet(api, graphPath(""), fresh);
        return TopicLocalGraph.build(topicRef, direct, full);
    }

    private static JSONObject optionalGet(ArkClient api, String path, boolean fresh) throws ApiException {
        try {
            return fresh ? api.getFresh(path) : api.get(path);
        } catch (ApiException e) {
            if (e.isSignedOut()) throw e;
            return new JSONObject();
        }
    }

    static JSONObject awaitRequired(Future<JSONObject> fut) throws Exception {
        try {
            return fut.get(20, java.util.concurrent.TimeUnit.SECONDS);
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            throw new ApiException(0, ApiException.NETWORK, "Request timed out", 0, e);
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof Exception) throw (Exception) cause;
            throw e;
        }
    }

    static JSONObject awaitOptional(Future<JSONObject> fut, JSONObject fallback) throws Exception {
        if (fut == null) return fallback;
        try {
            JSONObject out = fut.get(15, java.util.concurrent.TimeUnit.SECONDS);
            return out == null ? fallback : out;
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            return fallback;
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw (ApiException) cause;
            }
            return fallback;
        }
    }

    // --------------------------------------------------- Surfaces & Rendering

    private boolean usesSharedGraph() {
        return mode != GraphModel.Mode.GANTT && mode != GraphModel.Mode.ROADMAP;
    }

    private RoadmapPanel ensureRoadmapPanel() {
        if (roadmapPanel == null) {
            roadmapPanel = new RoadmapPanel(a, new MapOp(this, 10, null, null, null));
            roadmapPanel.setEmptyHost(MapGuidanceUi.host(a, () -> !activeTopicRef.isEmpty() ? topicTitle(activeTopicRef) : activeLine,
                    () -> MapGuidanceUi.collectScopeChips(branches, topics, effectiveLinePrefix(), activeTopicRef, activeLine),
                    () -> switchLayout(lastGraphMode), chip -> {
                        if (chip.isLine) { activeLine = chip.key; activeTopicRef = ""; } else { activeTopicRef = chip.key; activeLine = ""; }
                        switchLayout(lastGraphMode);
                    }));
            graphStage.addView(roadmapPanel, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        }
        return roadmapPanel;
    }

    private GraphModel.Mode loadSavedMode() {
        return GraphModel.Mode.valueOf(MapViewPrefs.loadSimpleMapModeName(a, a.session, false));
    }

    private void openRoadmap(boolean forceRefresh) {
        updateSurfaces();
        RoadmapPanel panel = ensureRoadmapPanel();
        panel.setScope(MapViewPrefs.resolveRoadmapScope(activeTopicRef, activeLine, effectiveLinePrefix(), branches));
        panel.load(forceRefresh);
        if (!metaLoaded) {
            final int gen = fetchGeneration;
            MapGuidanceUi.loadScopeMetaAsync(a, (t, b) -> {
                if (gen != fetchGeneration) return;
                rawTopics = t; JSONArray it = t.optJSONArray("items"); if (it != null) topics = it;
                branches = b; linePrefix = ResearchLineScope.effectivePrefix(b, linePrefix); metaLoaded = true;
                renderControlRow();
                if (mode == GraphModel.Mode.ROADMAP && roadmapPanel != null) {
                    roadmapPanel.setScope(MapViewPrefs.resolveRoadmapScope(activeTopicRef, activeLine, effectiveLinePrefix(), branches));
                    roadmapPanel.refreshEmptyIfNeeded();
                }
            });
        }
    }

    private void refreshDenseBanner() {
        int n = graph == null ? 0 : graph.nodes.size();
        MapGuidanceUi.syncDenseBanner(a, denseBannerSlot, usesSharedGraph(), n, activeTopicRef, activeLine,
                activeFilterCount > 0, () -> switchLayout(GraphModel.Mode.ROADMAP), this::showScopeExplorer);
    }

    private void attachForceSurface() {
        if (force != null || a.isFinishing() || a.isDestroyed()) return;
        force = new ForceSurface(a, this::forceEvent, false, true);
        graphStage.addView(force, 0, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
    }

    private void updateSurfaces() {
        boolean isRoadmap = mode == GraphModel.Mode.ROADMAP;
        boolean isGantt = mode == GraphModel.Mode.GANTT;
        boolean shared = usesSharedGraph();
        if (shared && force == null && !forceInitPosted) {
            forceInitPosted = true;
            if (loadingView == null && overlayView == null && !forcePainted) {
                showLoadingView();
            }
            graphStage.post(() -> {
                forceInitPosted = false;
                if (a.isFinishing() || a.isDestroyed() || force != null || !usesSharedGraph()) {
                    return;
                }
                attachForceSurface();
                if (force != null) {
                    force.setVisibility(View.VISIBLE); force.setHostActive(pageVisible);
                    if (pageVisible) force.onResume();
                }
                if (graph != null) {
                    renderGraph(true);
                }
            });
        }
        if (force != null) { force.setVisibility(shared ? View.VISIBLE : View.GONE); force.setHostActive(pageVisible && shared); }
        ganttCanvas.setVisibility(isGantt ? View.VISIBLE : View.GONE);
        zoomBar.setVisibility(isGantt ? View.VISIBLE : View.GONE);
        if (isRoadmap) {
            hideLoadingView();
            clearOverlay();
            ensureRoadmapPanel().setVisibility(pageVisible ? View.VISIBLE : View.GONE);
        } else if (roadmapPanel != null) {
            roadmapPanel.setVisibility(View.GONE);
        }
        updateFilterBadge();
        refreshDenseBanner();
    }

    private void renderGraph(boolean fit) {
        updateSurfaces();
        if (graph == null) return;
        final boolean shared = usesSharedGraph();
        final int gen = ++layoutGeneration;
        final GraphModel source = graph;
        final GraphModel.Mode targetMode = mode;
        final String line = activeLine;
        final String prefix = effectiveLinePrefix();
        final String q = shared ? "" : query;
        final String t = shared ? "" : type;
        final String st = shared ? "" : status;
        final String rel = shared ? "" : relation;
        final String sel = selected;

        Async.run(a, () -> {
            GraphModel effective = filterModelByLine(source, prefix, line);
            GraphModel.Scene nextScene = effective.layout(
                    shared ? GraphModel.Mode.FORCE : targetMode,
                    q, t, st, rel, sel, GraphModel.Direction.ALL, !shared);
            return new Object[]{effective, nextScene};
        }, out -> {
            if (gen != layoutGeneration) return;
            GraphModel effective = (GraphModel) out[0];
            scene = (GraphModel.Scene) out[1];
            if (locateCandidates != null) {
                String hit = FeedMapTarget.firstIn(locateCandidates, effective.nodes.keySet());
                if (!hit.isEmpty()) {
                    selected = pendingLocate = hit;
                    Log.i("ARK_MAP", "locate " + hit + " in " + effective.nodes.size() + " nodes");
                }
                if (!hit.isEmpty() || loaded) locateCandidates = null;
            }
            if (shared) {
                String scopeKey = a.session.serverUrl + "/" + a.session.user + "/" + a.session.projectId
                        + "/simple-map/" + activeTopicRef + "|" + activeLine;
                JSONObject payload = ForceSurface.payload(
                        effective, scene, scopeKey, selected, false, graphSettings, graphVocabulary);
                try {
                    payload.put("layout", GraphModel.webLayout(targetMode));
                    payload.put("topic", activeTopicRef);
                    payload.put("readOnly", true);
                    payload.put("project", ResearchLineScope.filterScopeProjectId(
                            a.session.projectId, activeTopicRef, activeLine));
                    if (!fit && activeTopicRef.isEmpty() && activeLine.isEmpty() && forceCamera != null) {
                        payload.put("camera", new JSONObject(forceCamera));
                    }
                    // Without a surface yet the locate waits for the render after it attaches.
                    if (force != null && pendingLocate != null && !pendingLocate.isEmpty()) {
                        payload.put("locate", pendingLocate);
                        pendingLocate = null;
                    }
                } catch (JSONException ignored) {
                    forceCamera = null;
                }
                if (force != null) force.render(payload);
            } else {
                ganttCanvas.scene(scene, fit);
                ganttCanvas.select(selected, false);
            }
            refreshDenseBanner();
            cancelLoadingFallback();
            if (scene.boxes.isEmpty()) {
                showEmptyOverlay();
            } else if (!shared || forcePainted) {
                clearOverlay();
                hideLoadingView();
            } else if (pageVisible) {
                showLoadingView();
                armLoadingFallback(gen, 15000);
            }
        }, err -> {
            if (gen == layoutGeneration) {
                showOverlay(ShellActivity.stateView(a, err, new MapOp(this, 11, fit, null, null)));
            }
        });
    }

    private String effectiveLinePrefix() {
        return ResearchLineScope.effectivePrefix(branches, linePrefix);
    }

    private static GraphModel filterModelByLine(GraphModel source, String prefix, String line) {
        String normalized = ResearchLineScope.normalizeLine(line, prefix);
        if (normalized.isEmpty()) return source;
        JSONArray keptNodes = new JSONArray();
        Set<String> keptUids = new LinkedHashSet<>();
        for (GraphModel.Node n : source.nodes.values()) {
            if (ResearchLineScope.matchesLine(n.record, n.line, prefix, normalized)) {
                keptNodes.put(n.record);
                keptUids.add(n.uid);
            }
        }
        JSONArray keptEdges = new JSONArray();
        for (GraphModel.Edge e : source.edges) {
            if (keptUids.contains(e.source.uid) && keptUids.contains(e.target.uid)) {
                keptEdges.put(e.record);
            }
        }
        JSONObject filtered = new JSONObject();
        try {
            filtered.put("nodes", keptNodes).put("edges", keptEdges);
        } catch (JSONException ignored) {}
        return new GraphModel(filtered, prefix);
    }

    // --------------------------------------------------- Scope / Mode / Line Controls

    private String topicTitle(String uid) {
        if (uid == null || uid.isEmpty()) return "";
        for (int i = 0; i < topics.length(); i++) {
            JSONObject item = topics.optJSONObject(i);
            if (item != null && uid.equals(item.optString("uid"))) {
                String title = safe(item.optString("title"));
                return title.isEmpty() ? uid : title;
            }
        }
        return uid;
    }

    private void renderControlRow() {
        String modeLabel = a.getString(MODE_LABELS[0]);
        for (int i = 0; i < MODES.length; i++) {
            if (MODES[i] == mode) {
                modeLabel = a.getString(MODE_LABELS[i]);
                break;
            }
        }
        modeChip.setText(modeLabel + " ▾");
        viewBar.sync(mode);
        boolean isRoadmap = mode == GraphModel.Mode.ROADMAP;
        scopeChip.setVisibility(View.VISIBLE);
        filterBtnWrap.setVisibility(isRoadmap ? View.GONE : View.VISIBLE);

        boolean scoped = !activeTopicRef.isEmpty() || !activeLine.isEmpty();
        String scopeLabel;
        if (!activeTopicRef.isEmpty() && !activeLine.isEmpty()) {
            scopeLabel = topicTitle(activeTopicRef) + " · " + activeLine;
        } else if (!activeTopicRef.isEmpty()) {
            scopeLabel = topicTitle(activeTopicRef);
        } else if (!activeLine.isEmpty()) {
            scopeLabel = activeLine;
        } else {
            scopeLabel = a.getString(R.string.simple_map_full);
        }
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        scopeChip.setText(scopeLabel + " ▾");
        scopeChip.setTextColor(scoped ? blue : ZhihuReviewCardView.zhihuTitle(a));
        scopeChip.setTypeface(scoped ? Ui.bold(a) : Ui.medium(a));
        scopeChip.setBackground(Ui.rounded(
                scoped ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a),
                0, a, 999));
    }

    /**
     * Native bottom-sheet explorer modeled directly after Full Mode's {@code TopicWorkspace.explorer}
     * and {@code TopicWorkspace.lineRows}: search box + Full Map reset + collapsible Topic tree +
     * collapsible Research Line tree with member counts.
     */
    private void showScopeExplorer() {
        WorkspaceSheet sheet = new WorkspaceSheet(a, R.string.simple_map_scope_title);
        EditText keyword = Ui.input(a, a.getString(R.string.tp_filter), InputType.TYPE_CLASS_TEXT);
        keyword.setSingleLine();
        sheet.body.addView(keyword, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 8));

        ScrollView scroll = new ScrollView(a);
        LinearLayout list = Ui.column(a);
        scroll.addView(list);
        int maxListDp = Math.min(440, (int) (a.getResources().getConfiguration().screenHeightDp * 0.56f));
        sheet.body.addView(scroll, Ui.lp(Ui.MATCH, Ui.dp(a, Math.max(240, maxListDp))));

        final String foldProjId = a.session == null ? "" : safe(a.session.projectId);
        final Set<String> closed = UiModeStore.loadMapScopeClosed(
                a, a.session, foldProjId, "simple_map", MapScopeFoldState.SIMPLE_MAP_DEFAULTS);
        final Runnable persistClosed = () -> UiModeStore.saveMapScopeClosed(
                a, a.session, foldProjId, "simple_map", closed);
        final int blue = ZhihuReviewCardView.zhihuBlue(a);
        final int blueSoft = ZhihuReviewCardView.zhihuBlueSoft(a);
        final String branchPrefix = effectiveLinePrefix();
        final JSONObject fullSnapshot = graphCache.get("");

        Runnable render = new Runnable() {
            @Override
            public void run() {
                list.removeAllViews();
                String q = keyword.getText().toString().trim().toLowerCase(Locale.ROOT);
                boolean searching = !q.isEmpty();

                // 1. Pinned "Full Map" row (resets both topic and research line)
                boolean isFull = activeTopicRef.isEmpty() && activeLine.isEmpty();
                if (q.isEmpty() || a.getString(R.string.simple_map_full).toLowerCase(Locale.ROOT).contains(q)) {
                    LinearLayout fullRow = Ui.row(a);
                    fullRow.setGravity(Gravity.CENTER_VERTICAL);
                    fullRow.setMinimumHeight(Ui.dp(a, 44));
                    fullRow.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
                    fullRow.setBackground(Ui.rounded(isFull ? blueSoft : Color.TRANSPARENT, 0, a, 12));

                    ImageView mapIcon = new ImageView(a);
                    mapIcon.setImageResource(R.drawable.ic_web_map);
                    mapIcon.setColorFilter(isFull ? blue : Ui.muted(a));
                    fullRow.addView(mapIcon, Ui.margins(a, Ui.dp(a, 16), Ui.dp(a, 16), 0, 0, 10, 0));

                    TextView fullLbl = Ui.label(a, a.getString(R.string.simple_map_full), 14f,
                            isFull ? blue : Ui.text(a), isFull);
                    fullRow.addView(fullLbl, Ui.lp(0, Ui.WRAP, 1f));
                    if (isFull) {
                        fullRow.addView(Ui.label(a, "✓", 14f, blue, true));
                    }
                    Ui.clickable(fullRow, new MapOp(SimpleMapPage.this, 5, sheet, null, null));
                    list.addView(fullRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
                }

                // 2. Collapsible Topics tree section (default collapsed, persisted per project)
                List<ResearchModel.Row> topicRows = ResearchModel.topicTree(topics);
                if (!topicRows.isEmpty()) {
                    boolean topicsFolded = MapScopeFoldState.isFolded(
                            closed, MapScopeFoldState.SEC_TOPICS, searching);
                    list.addView(explorerSectionHeader(
                            a.getString(R.string.shell_topics) + " · " + topicRows.size(),
                            topicsFolded,
                            !activeTopicRef.isEmpty() ? a.getString(R.string.graph_all) : null,
                            new MapOp(SimpleMapPage.this, 9, closed, MapScopeFoldState.SEC_TOPICS, new Runnable[]{persistClosed, this}),
                            new MapOp(SimpleMapPage.this, 6, sheet, "", null)));
                    if (!topicsFolded) {
                        int[] topicDepths = new int[topicRows.size()];
                        for (int i = 0; i < topicRows.size(); i++) topicDepths[i] = topicRows.get(i).depth;
                        int[] topicDesc = ResearchTreeLayout.computeDescendantCounts(topicDepths);
                        int[] topicDirect = ResearchTreeLayout.computeDirectChildCounts(topicDepths);
                        List<ResearchModel.Row> visTopics = new ArrayList<>();
                        List<ResearchTreeLayout.VisibleInput> visInputs = new ArrayList<>();
                        int hiddenDepth = Integer.MAX_VALUE;
                        for (int i = 0; i < topicRows.size(); i++) {
                            ResearchModel.Row row = topicRows.get(i);
                            if (row.depth <= hiddenDepth) hiddenDepth = Integer.MAX_VALUE;
                            final String uid = safe(row.key);
                            if (uid.isEmpty()) continue;
                            String label = safe(row.label).isEmpty() ? uid : row.label;
                            if (searching && !(uid + " " + label).toLowerCase(Locale.ROOT).contains(q)) {
                                continue;
                            }
                            if (!searching && row.depth > hiddenDepth) continue;
                            boolean folded = row.children && MapScopeFoldState.isFolded(closed, "t:" + uid, searching);
                            if (folded) hiddenDepth = row.depth;
                            visTopics.add(row);
                            visInputs.add(new ResearchTreeLayout.VisibleInput(i, row.depth, row.children, folded));
                        }
                        List<ResearchTreeLayout.RowSpec> specs = ResearchTreeLayout.buildVisibleSpecs(
                                visInputs, topicDesc, topicDirect, searching);
                        for (int i = 0; i < visTopics.size(); i++) {
                            ResearchModel.Row row = visTopics.get(i);
                            ResearchTreeLayout.RowSpec spec = specs.get(i);
                            final String uid = safe(row.key);
                            String label = safe(row.label).isEmpty() ? uid : row.label;
                            boolean active = uid.equals(activeTopicRef);
                            String topicStatus = row.data == null ? "" : safe(row.data.optString("status")).toLowerCase(Locale.ROOT);
                            int memberCount = row.data == null ? -1 : row.data.optInt("member_count", -1);
                            String topicAgo = com.masteryip.arkstudio.ui.Fmt.ago(a, ResearchModel.firstTimestamp(row.data));
                            String sub = (memberCount >= 0 ? a.getString(R.string.rs_members_n, memberCount) : "")
                                    + (memberCount >= 0 && !topicAgo.isEmpty() ? " · " : "") + topicAgo;
                            if (spec.isGroupStart) {
                                list.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.dp(a, 1), 0, 2, 0, 2));
                            }
                            LinearLayout entry = buildExplorerRow(spec, active,
                                    new MapOp(SimpleMapPage.this, 9, closed, "t:" + uid, new Runnable[]{persistClosed, this}),
                                    label, topicStatus, sub,
                                    new MapOp(SimpleMapPage.this, 6, sheet, uid, null));
                            TextView docChip = Ui.chip(a, a.getString(R.string.simple_map_doc_short),
                                    ZhihuReviewCardView.zhihuMuted(a), ZhihuReviewCardView.zhihuPillBg(a));
                            Ui.clickable(docChip, new MapOp(SimpleMapPage.this, 8, sheet, uid, null));
                            entry.addView(docChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
                            list.addView(entry, Ui.lp(Ui.MATCH, Ui.WRAP));
                        }
                    }
                }

                // 3. Collapsible Research Lines tree section (mirrors Full Mode TopicWorkspace.lineRows)
                List<ResearchModel.Row> lineRows = branches != null && branches.optJSONArray("items") != null
                        ? ResearchModel.compactLineTree(branches, !q.isEmpty())
                        : new ArrayList<>();
                List<String> fallbackLines = lineRows.isEmpty()
                        ? extractLineNames(branches, linePrefix)
                        : new ArrayList<>();
                int lineCount = !lineRows.isEmpty() ? lineRows.size() : fallbackLines.size();

                boolean linesFolded = MapScopeFoldState.isFolded(
                        closed, MapScopeFoldState.SEC_LINES, searching);
                list.addView(explorerSectionHeader(
                        a.getString(R.string.rs_lines) + (lineCount > 0 ? " · " + lineCount : ""),
                        linesFolded,
                        !activeLine.isEmpty() ? a.getString(R.string.simple_map_all_lines) : null,
                        new MapOp(SimpleMapPage.this, 9, closed, MapScopeFoldState.SEC_LINES, new Runnable[]{persistClosed, this}),
                        new MapOp(SimpleMapPage.this, 7, sheet, "", null)));

                if (!linesFolded) {
                    int shown = 0;
                    if (!lineRows.isEmpty()) {
                        int[] lineDepths = new int[lineRows.size()];
                        for (int i = 0; i < lineRows.size(); i++) lineDepths[i] = lineRows.get(i).depth;
                        int[] lineDesc = ResearchTreeLayout.computeDescendantCounts(lineDepths);
                        int[] lineDirect = ResearchTreeLayout.computeDirectChildCounts(lineDepths);
                        List<ResearchModel.Row> visLines = new ArrayList<>();
                        List<String> visNames = new ArrayList<>();
                        List<ResearchTreeLayout.VisibleInput> visInputs = new ArrayList<>();
                        int hiddenDepth = Integer.MAX_VALUE;
                        for (int i = 0; i < lineRows.size(); i++) {
                            ResearchModel.Row row = lineRows.get(i);
                            if (row.depth <= hiddenDepth) hiddenDepth = Integer.MAX_VALUE;
                            String rawKey = safe(row.key);
                            if (rawKey.isEmpty()) continue;
                            final String lineName = ResearchLineScope.normalizeLine(rawKey, branchPrefix);
                            if (lineName.isEmpty()) continue;
                            String label = safe(row.label).isEmpty() ? lineName : row.label;
                            if (searching && !(rawKey + " " + label).toLowerCase(Locale.ROOT).contains(q)) {
                                continue;
                            }
                            if (!searching && row.depth > hiddenDepth) continue;
                            boolean folded = row.children && MapScopeFoldState.isFolded(closed, "l:" + rawKey, searching);
                            if (folded) hiddenDepth = row.depth;
                            visLines.add(row);
                            visNames.add(lineName);
                            visInputs.add(new ResearchTreeLayout.VisibleInput(i, row.depth, row.children, folded));
                        }
                        List<ResearchTreeLayout.RowSpec> specs = ResearchTreeLayout.buildVisibleSpecs(
                                visInputs, lineDesc, lineDirect, searching);
                        shown = visLines.size();
                        for (int i = 0; i < visLines.size(); i++) {
                            ResearchModel.Row row = visLines.get(i);
                            ResearchTreeLayout.RowSpec spec = specs.get(i);
                            String rawKey = safe(row.key);
                            final String lineName = visNames.get(i);
                            String label = searching ? lineName : (safe(row.label).isEmpty() ? lineName : row.label);
                            boolean active = lineName.equals(activeLine);
                            String lastAgo = com.masteryip.arkstudio.ui.Fmt.ago(a, ResearchModel.lineLastActivity(row, branches));
                            StringBuilder subBuf = new StringBuilder();
                            if (spec.descendantCount > 0) {
                                subBuf.append(a.getString(R.string.rs_sublines_n, spec.descendantCount)).append(" · ");
                            }
                            int snapCount = ResearchLineScope.countMatchingNodes(fullSnapshot, branchPrefix, lineName);
                            int memberCount = snapCount >= 0 ? snapCount : ResearchModel.lineMemberCount(row, branches);
                            subBuf.append(a.getString(R.string.rs_members_n, memberCount));
                            if (!lastAgo.isEmpty()) subBuf.append(" · ").append(lastAgo);
                            if (spec.isGroupStart) {
                                list.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.dp(a, 1), 0, 2, 0, 2));
                            }
                            LinearLayout entry = buildExplorerRow(spec, active,
                                    new MapOp(SimpleMapPage.this, 9, closed, "l:" + rawKey, new Runnable[]{persistClosed, this}),
                                    label, ResearchModel.lineStatus(row, branches), subBuf.toString(),
                                    new MapOp(SimpleMapPage.this, 7, sheet, lineName, null));
                            JSONObject linked = row.data == null ? null : row.data.optJSONObject("topic");
                            if (linked != null && !safe(linked.optString("uid")).isEmpty()) {
                                final String linkedUid = safe(linked.optString("uid"));
                                TextView topicBtn = Ui.chip(a, a.getString(R.string.shell_topics), blue, blueSoft);
                                Ui.clickable(topicBtn, new MapOp(SimpleMapPage.this, 6, sheet, linkedUid, null));
                                entry.addView(topicBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
                            }
                            list.addView(entry, Ui.lp(Ui.MATCH, Ui.WRAP));
                        }
                    } else {
                        for (String lineName : fallbackLines) {
                            if (!q.isEmpty() && !lineName.toLowerCase(Locale.ROOT).contains(q)) continue;
                            shown++;
                            boolean active = lineName.equals(activeLine);
                            LinearLayout entry = Ui.row(a);
                            entry.setGravity(Gravity.CENTER_VERTICAL);
                            entry.setMinimumHeight(Ui.dp(a, 44));
                            entry.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
                            if (active) entry.setBackground(Ui.rounded(blueSoft, 0, a, 10));
                            TextView lbl = Ui.oneLine(Ui.label(a, lineName, 14f,
                                    active ? blue : Ui.text(a), active));
                            entry.addView(lbl, Ui.lp(0, Ui.WRAP, 1f));
                            if (active) entry.addView(Ui.label(a, "✓", 14f, blue, true));
                            Ui.clickable(entry, new MapOp(SimpleMapPage.this, 7, sheet, lineName, null));
                            list.addView(entry, Ui.lp(Ui.MATCH, Ui.WRAP));
                            list.addView(Ui.divider(a));
                        }
                    }
                    if (shown == 0) {
                        TextView empty = Ui.small(a, a.getString(R.string.tp_no_lines));
                        empty.setPadding(Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10));
                        list.addView(empty);
                    }
                }
            }
        };

        keyword.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) { render.run(); }
            @Override public void afterTextChanged(Editable s) {}
        });
        render.run();
        sheet.show();
    }

    private LinearLayout buildExplorerRow(
            ResearchTreeLayout.RowSpec spec, boolean active, Runnable onFold,
            String label, String status, String sub, Runnable onPick) {
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        LinearLayout entry = Ui.row(a);
        entry.setGravity(Gravity.CENTER_VERTICAL);
        entry.setMinimumHeight(Ui.dp(a, ResearchTreeLayout.minRowHeightDp(spec.visualDepth)));
        entry.setPadding(0, 0, Ui.dp(a, 6), 0);
        if (active) entry.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 10));
        ResearchTreeGuideView guide = new ResearchTreeGuideView(
                a, spec, active, spec.hasChildren ? onFold : null, a.getString(R.string.rs_toggle, label));
        entry.addView(guide, Ui.lp(guide.railWidthPx(), Ui.MATCH));
        LinearLayout labels = Ui.column(a);
        labels.setGravity(Gravity.CENTER_VERTICAL);
        int vPad = Ui.dp(a, ResearchTreeLayout.verticalPaddingDp(spec.visualDepth));
        labels.setPadding(Ui.dp(a, 4), vPad, Ui.dp(a, 4), vPad);
        LinearLayout titleRow = Ui.row(a);
        titleRow.setGravity(Gravity.CENTER_VERTICAL);
        TextView pill = explorerStatusPill(status);
        int titleColor = active ? blue : ResearchTreeGuideView.titleColor(a, spec.visualDepth, false);
        TextView nameTv = Ui.oneLine(Ui.label(a, label, ResearchTreeLayout.titleSizeSp(spec.visualDepth), titleColor, active));
        if (!active && ResearchTreeLayout.isTitleMediumWeight(spec.visualDepth)) {
            nameTv.setTypeface(Ui.medium(a));
        }
        nameTv.setEllipsize(android.text.TextUtils.TruncateAt.END);
        if (pill != null) nameTv.setMaxWidth(Ui.dp(a, 180));
        titleRow.addView(nameTv, Ui.lp(Ui.WRAP, Ui.WRAP));
        if (pill != null) titleRow.addView(pill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        labels.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (sub != null && !sub.isEmpty()) labels.addView(Ui.oneLine(Ui.small(a, sub)));
        Ui.clickable(labels, Async.click(onPick));
        if (!spec.hasChildren) Ui.clickable(entry, Async.click(onPick));
        entry.addView(labels, Ui.lp(0, Ui.WRAP, 1f));
        if (active) entry.addView(Ui.label(a, "✓", 14f, blue, true), Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
        return entry;
    }

    private LinearLayout explorerSectionHeader(
            String title, boolean folded, String clearLabel, Runnable onToggle, Runnable onClear) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 4), Ui.dp(a, 4));
        TextView head = Ui.label(a, (folded ? "▸  " : "▾  ") + title, 12.5f, Ui.muted(a), true);
        head.setMinimumHeight(Ui.dp(a, 32));
        head.setGravity(Gravity.CENTER_VERTICAL);
        Ui.clickable(head, Async.click(onToggle));
        row.addView(head, Ui.lp(0, Ui.WRAP, 1f));
        if (clearLabel != null && !clearLabel.isEmpty()) {
            TextView clearBtn = Ui.chip(a, clearLabel,
                    ZhihuReviewCardView.zhihuBlue(a), ZhihuReviewCardView.zhihuBlueSoft(a));
            Ui.clickable(clearBtn, Async.click(onClear));
            row.addView(clearBtn);
        }
        return row;
    }

    private TextView explorerStatusPill(String status) {
        if (status == null || status.isEmpty() || "active".equals(status) || "open".equals(status)) {
            return null;
        }
        int fg;
        int bg;
        switch (status) {
            case "stalled":
                fg = Ui.warn(a);
                bg = Ui.warnSoft(a);
                break;
            case "done":
                fg = Ui.ok(a);
                bg = Ui.okSoft(a);
                break;
            case "blocked":
                fg = Ui.danger(a);
                bg = Ui.dangerSoft(a);
                break;
            case "quiet":
            case "archived":
            case "abandoned":
            default:
                fg = Ui.muted(a);
                bg = Ui.codeBg(a);
                break;
        }
        TextView pill = Ui.oneLine(Ui.mediumLabel(a, Labels.of(a, status), 10.5f, fg));
        pill.setBackground(Ui.rounded(bg, 0, a, 999));
        pill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 1.5f), Ui.dp(a, 6.5f), Ui.dp(a, 1.5f));
        return pill;
    }

    private void resetScopeToFullMap() {
        boolean topicChanged = !activeTopicRef.isEmpty();
        boolean lineChanged = !activeLine.isEmpty();
        if (!topicChanged && !lineChanged) return;
        activeTopicRef = "";
        activeLine = "";
        selected = "";
        renderControlRow();
        if (mode == GraphModel.Mode.ROADMAP) { openRoadmap(false); return; }
        if (topicChanged) loadData(false, false);
        else renderGraph(true);
    }

    private void showModePicker() {
        ActionSheet.Builder sheet = ActionSheet.with(a)
                .title(a.getString(R.string.simple_map_pick_mode));
        String[] fullLabels = a.getResources().getStringArray(R.array.graph_modes);
        for (int i = 0; i < MODES.length; i++) {
            final GraphModel.Mode target = MODES[i];
            int ord = target.ordinal();
            String label = (ord >= 0 && ord < fullLabels.length)
                    ? fullLabels[ord]
                    : a.getString(MODE_LABELS[i]);
            ActionSheet.Item item = ActionSheet.Item.of(
                    "mode_" + target.name(),
                    label,
                    MODE_ICONS[i],
                    0,
                    new MapOp(this, 1, target, null, null));
            if (target == mode) {
                item = item.withBadge("✓");
            }
            sheet.add(item);
        }
        sheet.show();
    }

    private void showMoreMenu() {
        ActionSheet.Builder sheet = ActionSheet.with(a)
                .title(a.getString(R.string.simple_map_more_actions));
        if (usesSharedGraph() && force != null && force.isThreeOpen()) {
            sheet.add(ActionSheet.Item.of("exit_3d", a.getString(R.string.simple_map_exit_3d),
                    R.drawable.ic_web_map, 0, new MapOp(this, 2, null, null, null)));
        }
        sheet.add(ActionSheet.Item.of("refresh", a.getString(R.string.refresh),
                R.drawable.ic_web_refresh, 0, new MapOp(this, 3, null, null, null)));
        if (mode != GraphModel.Mode.ROADMAP) {
            if (!activeTopicRef.isEmpty()) {
                sheet.add(ActionSheet.Item.of("topic_doc", a.getString(R.string.simple_map_open_topic_doc),
                        R.drawable.ic_web_overview, 0,
                        Async.start(a, ResearchActivity.topic(a, activeTopicRef))));
            }
            sheet.add(ActionSheet.Item.of("find", a.getString(R.string.graph_find),
                    R.drawable.ic_web_search, 1, this::findNode));
        }
        sheet.show();
    }

    private static List<String> extractLineNames(JSONObject branchesResp, String fallbackPrefix) {
        return MapGuidanceUi.extractLineNames(branchesResp, fallbackPrefix);
    }

    private void selectTopic(String topicUid) {
        String next = safe(topicUid);
        boolean lineChanged = !next.isEmpty() && !activeLine.isEmpty();
        if (next.equals(activeTopicRef) && !lineChanged) return;
        activeTopicRef = next;
        if (lineChanged) activeLine = "";
        selected = "";
        renderControlRow();
        if (mode == GraphModel.Mode.ROADMAP) { openRoadmap(false); return; }
        loadData(false, false);
    }

    private void selectLine(String lineName) {
        String next = ResearchLineScope.normalizeLine(lineName, effectiveLinePrefix());
        boolean topicChanged = !next.isEmpty() && !activeTopicRef.isEmpty();
        if (next.equals(activeLine) && !topicChanged) return;
        activeLine = next;
        if (topicChanged) activeTopicRef = "";
        selected = "";
        renderControlRow();
        if (mode == GraphModel.Mode.ROADMAP) { openRoadmap(false); return; }
        if (topicChanged || graph == null) loadData(false, false);
        else renderGraph(true);
    }

    /** Scope handed over by another page (see MapScopeRequest); the unit to locate is picked once the map has it. */
    private void applyScopeRequest(MapScopeRequest req) {
        if (req == null) return;
        if (!req.topic.equals(activeTopicRef)) { graph = null; scene = null; }
        activeTopicRef = req.topic;
        activeLine = ResearchLineScope.normalizeLine(req.line, effectiveLinePrefix());
        selected = ""; pendingLocate = null; locateCandidates = req.locate;
        if (!req.proposal.isEmpty()) {
            mode = GraphModel.Mode.ROADMAP;
            ensureRoadmapPanel().setPreferredProposal(req.proposal);
        } else if (req.locate != null && !req.locate.isEmpty()) {
            mode = lastGraphMode;
        }
        renderControlRow();
        if (mode == GraphModel.Mode.ROADMAP) { if (loaded) openRoadmap(false); }
        else if (loaded) loadData(false, false);
    }

    private void switchLayout(GraphModel.Mode target) {
        if (mode == target) return;
        boolean wasShared = usesSharedGraph();
        mode = target;
        if (usesSharedGraph()) lastGraphMode = target;
        MapViewPrefs.saveSimpleMapModeName(a, a.session, target.name());
        renderControlRow();
        if (target == GraphModel.Mode.ROADMAP) { openRoadmap(false); return; }
        if (wasShared && usesSharedGraph()) {
            if (force != null) force.setLayoutMode(GraphModel.webLayout(target));
            return;
        }
        if (graph == null && !loadingInFlight) loadData(false, !metaLoaded);
        else renderGraph(true);
        if (!wasShared && usesSharedGraph() && force != null) {
            force.setLayoutMode(GraphModel.webLayout(target));
        }
    }

    private boolean hasTopic(String uid) {
        if (uid == null || uid.isEmpty()) return false;
        for (int i = 0; i < topics.length(); i++) {
            JSONObject item = topics.optJSONObject(i);
            if (item != null && uid.equals(item.optString("uid"))) return true;
        }
        return false;
    }

    // --------------------------------------------------- ForceSurface Events & GraphCanvas Listener

    private void forceEvent(JSONObject event) {
        if (!usesSharedGraph()) return;
        String action = event.optString("type");
        String uid = event.optString("uid");
        if ("filtersChanged".equals(action)) {
            activeFilterCount = Math.max(0, event.optInt("count", 0));
            filtersPanelOpen = event.optBoolean("open", filtersPanelOpen);
            updateFilterBadge();
            refreshDenseBanner();
            return;
        }
        if ("filtersOpen".equals(action)) {
            filtersPanelOpen = event.optBoolean("open", false);
            updateFilterBadge();
            return;
        }
        if ("painted".equals(action)) {
            forcePainted = true;
            if (mapLoadStartMs > 0) {
                Log.i("ARK_PERF", "map_painted_ms="
                        + (SystemClock.elapsedRealtime() - mapLoadStartMs));
                mapLoadStartMs = 0L;
            }
            hideLoadingView();
            return;
        }
        if (graph == null) return;
        GraphModel.Node node = graph.nodes.get(uid);
        switch (action) {
            case "camera": {
                JSONObject position = event.optJSONObject("camera");
                if (position != null && position.has("pan") && position.has("zoom")) {
                    forceCamera = position.toString();
                }
                return;
            }
            case "open":
                openUnit(node, uid, event.optString("kind"));
                return;
            case "select":
                selected = node == null ? (uid.matches("[A-Za-z]+-[0-9]+") ? uid : "") : node.uid;
                if (node != null || uid.matches("[A-Za-z]+-[0-9]+")) {
                    openUnit(node, uid, event.optString("kind"));
                }
                return;
            case "topic":
                if (!uid.isEmpty()) {
                    if (hasTopic(uid) && !uid.equals(activeTopicRef)) {
                        selectTopic(uid);
                    } else {
                        a.startActivity(ResearchActivity.topic(a, uid));
                    }
                }
                return;
            case "locateInMap":
                if (!uid.isEmpty()) {
                    if (!activeTopicRef.isEmpty() || !activeLine.isEmpty()) {
                        activeTopicRef = "";
                        activeLine = "";
                        selected = uid;
                        pendingLocate = uid;
                        renderControlRow();
                        loadData(false, false);
                    } else if (force != null) {
                        force.locate(uid);
                    }
                }
                return;
            case "refreshGraph":
                ArkClient.clearReadCache();
                load(true);
                return;
            case "media":
                FeedReadStateResolver.openMediaEvent(a, event);
                return;
            case "layout": {
                GraphModel.Mode choice = GraphModel.fromWebLayout(event.optString("layout"));
                if (choice == GraphModel.Mode.ROADMAP) {
                    switchLayout(choice);
                } else if (choice != null && choice != mode) {
                    mode = choice;
                    lastGraphMode = choice;
                    renderControlRow();
                }
                return;
            }
            case "roadmap":
                switchLayout(GraphModel.Mode.ROADMAP);
                return;
            case "gantt":
                switchLayout(GraphModel.Mode.GANTT);
                return;
            case "filter":
                openFilters();
                return;
            case "find":
                findNode();
                return;
            case "menu":
                if (node != null) menu(node);
                return;
            case "checks":
                TaskBoardActions.graphChecks(a);
                return;
            case "newClaim":
                WorkspaceForms.create(a, "claim", reloadRun);
                return;
            case "create":
                WorkspaceForms.create(a, "note", reloadRun);
                return;
            case "edit":
                if (uid.matches("[A-Za-z]+-[0-9]+") && !a.session.isReadOnly()) {
                    a.startActivity(EditorActivity.unit(a, uid));
                }
                return;
            case "history":
                if (uid.matches("[A-Za-z]+-[0-9]+")) {
                    GraphNodeActions.history(a, uid);
                }
                return;
            case "edge": {
                GraphModel.Node destination = graph.nodes.get(event.optString("other"));
                if (node != null && destination != null) {
                    ActionSheet.with(a)
                            .title(Labels.of(a, event.optString("relation")))
                            .add(ActionSheet.Item.of("src", node.uid + " · " + node.title,
                                    R.drawable.ic_pulse_node, 0, new MapOp(this, 4, node, null, null)))
                            .add(ActionSheet.Item.of("dst", destination.uid + " · " + destination.title,
                                    R.drawable.ic_pulse_node, 0, new MapOp(this, 4, destination, null, null)))
                            .show();
                }
                return;
            }
            case "error": {
                String msg = event.optString("message");
                if (!msg.isEmpty()) a.toast(msg);
                return;
            }
            default:
                break;
        }
    }

    @Override
    public void select(GraphModel.Node node) {
        selected = node == null ? "" : node.uid;
        ganttCanvas.select(selected, false);
    }

    @Override
    public void open(GraphModel.Node node) {
        if (node != null) openUnit(node, node.uid, node.type);
    }

    @Override
    public void menu(GraphModel.Node node) {
        if (node == null) return;
        List<ActionSheet.Item> extraTop = new ArrayList<>();
        extraTop.add(ActionSheet.Item.of("open", a.getString(R.string.graph_open),
                R.drawable.ic_web_overview, 0, new MapOp(this, 4, node, null, null)));
        NodeMenu.show(a, graphStage, node.record, true, extraTop);
    }

    private void openUnit(GraphModel.Node node, String fallbackUid, String fallbackKind) {
        String uid = node != null ? node.uid : safe(fallbackUid);
        if (uid.isEmpty()) return;
        String title = node != null ? node.title : uid;
        String unitType = node != null ? node.type : safe(fallbackKind);
        BadgeStore.get().markUnitOpened(a.session, a.api, "u:" + uid);
        a.startActivity(SimpleFeedDetailActivity.intentForUnit(
                a, a.session.projectId, a.session.projectName, uid, title, unitType));
    }

    // --------------------------------------------------- Filter Badge, Native Gantt Filter & Find

    private int nativeFilterCount() {
        int count = 0;
        if (!query.isEmpty()) count++;
        if (!type.isEmpty()) count++;
        if (!status.isEmpty()) count++;
        if (!relation.isEmpty()) count++;
        return count;
    }

    private void updateFilterBadge() {
        int count = usesSharedGraph() ? activeFilterCount : nativeFilterCount();
        boolean highlighted = count > 0 || (usesSharedGraph() && filtersPanelOpen);
        filterIcon.setColorFilter(highlighted
                ? ZhihuReviewCardView.zhihuBlue(a)
                : ZhihuReviewCardView.zhihuMuted(a));
        if (count > 0) {
            filterBadge.setText(count > 9 ? "9+" : String.valueOf(count));
            filterBadge.setVisibility(View.VISIBLE);
            filterBtnWrap.setContentDescription(a.getString(R.string.graph_filter_active_desc, count));
        } else {
            filterBadge.setVisibility(View.GONE);
            filterBtnWrap.setContentDescription(a.getString(R.string.graph_filter));
        }
    }

    private void openFilters() {
        if (usesSharedGraph()) {
            if (force != null) force.toggleFilters();
            return;
        }
        GraphActivity.showFilterDialog(a, graph, query, type, status, relation, (q, t, st, r, reset) -> {
            query = q; type = t; status = st; relation = r;
            updateFilterBadge();
            renderGraph(true);
        });
    }

    private void findNode() {
        if (scene == null) return;
        List<GraphModel.Node> pool = new ArrayList<>();
        for (GraphModel.Box box : scene.boxes) pool.add(box.node);
        GraphActivity.showFindSheet(a, R.string.graph_find, pool, null, n -> {
            selected = n.uid;
            if (usesSharedGraph() && force != null) force.locate(n.uid);
            else ganttCanvas.select(n.uid, true);
        });
    }

    // --------------------------------------------------- Loading & Overlays

    private void showLoadingView() {
        clearOverlay();
        if (loadingView == null) {
            loadingView = new GraphLoadingView(
                    a, a.getString(R.string.graph_loading), a.getString(R.string.graph_loading_hint)).withRetry(reloadRun);
            graphStage.addView(loadingView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        } else {
            loadingView.setAlpha(1f);
            loadingView.setVisibility(View.VISIBLE);
        }
        loadingView.bringToFront();
    }

    private void armLoadingFallback(int expectedLayoutGen, long delayMs) {
        cancelLoadingFallback();
        loadingFallback = () -> {
            loadingFallback = null;
            if (expectedLayoutGen == layoutGeneration && pageVisible && scene != null
                    && !scene.boxes.isEmpty() && (force == null || force.ready)) {
                forcePainted = true;
                if (mapLoadStartMs > 0) {
                    Log.i("ARK_PERF", "map_painted_ms="
                            + (SystemClock.elapsedRealtime() - mapLoadStartMs) + " fallback=1");
                    mapLoadStartMs = 0L;
                }
                clearOverlay();
                hideLoadingView();
            }
        };
        graphStage.postDelayed(loadingFallback, delayMs);
    }

    private void cancelLoadingFallback() {
        if (loadingFallback != null) {
            graphStage.removeCallbacks(loadingFallback);
            loadingFallback = null;
        }
    }

    private void hideLoadingView() {
        cancelLoadingFallback();
        if (loadingView == null) return;
        final GraphLoadingView target = loadingView;
        loadingView = null;
        target.dismiss(new MapOp(this, 12, target, null, null));
    }

    private void showEmptyOverlay() {
        LinearLayout box = Ui.column(a);
        box.setGravity(Gravity.CENTER_HORIZONTAL);
        TextView msg = Ui.body(a, a.getString(R.string.simple_map_empty));
        msg.setGravity(Gravity.CENTER);
        box.addView(msg);
        if (!activeTopicRef.isEmpty() || !activeLine.isEmpty()) {
            TextView reset = Ui.mediumLabel(a, a.getString(R.string.simple_map_full),
                    13f, ZhihuReviewCardView.zhihuBlue(a));
            reset.setPadding(Ui.dp(a, 14), Ui.dp(a, 6), Ui.dp(a, 14), Ui.dp(a, 6));
            reset.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
            reset.setTag("reset");
            Ui.clickable(reset, this);
            box.addView(reset, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 10, 0, 0));
        }
        showOverlay(box);
    }

    @Override
    public void onClick(View v) {
        Object t = v.getTag();
        if ("menu".equals(t)) a.openSimpleQuickMenu();
        else if ("scope".equals(t)) showScopeExplorer();
        else if ("mode".equals(t)) showModePicker();
        else if ("filter".equals(t)) openFilters();
        else if ("more".equals(t)) showMoreMenu();
        else if ("reset".equals(t)) resetScopeToFullMap();
        else if ("tab_graph".equals(t)) switchLayout(lastGraphMode);
        else if ("tab_roadmap".equals(t)) switchLayout(GraphModel.Mode.ROADMAP);
        else if ("tab_gantt".equals(t)) switchLayout(GraphModel.Mode.GANTT);
        else if ("zoom_out".equals(t)) ganttCanvas.zoom(1f / 1.45f);
        else if ("zoom_in".equals(t)) ganttCanvas.zoom(1.45f);
        else if ("zoom_fit".equals(t)) ganttCanvas.fit();
    }

    private void showOverlay(View v) {
        hideLoadingView();
        clearOverlay();
        overlayView = v;
        if (v != null) {
            v.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 14));
            v.setElevation(Ui.dp(a, 2));
            v.setPadding(Ui.dp(a, 18), Ui.dp(a, 14), Ui.dp(a, 18), Ui.dp(a, 14));
            FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.WRAP, Gravity.CENTER);
            int margin = Ui.dp(a, 24);
            lp.setMargins(margin, margin, margin, margin);
            graphStage.addView(v, lp);
        }
    }

    private void clearOverlay() {
        if (overlayView != null) {
            graphStage.removeView(overlayView);
            overlayView = null;
        }
    }

    private TextView zoomAction(String label, String contentDesc, String tag) {
        TextView btn = Ui.label(a, label, 13f, ZhihuReviewCardView.zhihuBlue(a), true);
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(a, 10), 0, Ui.dp(a, 10), 0);
        btn.setMinWidth(Ui.dp(a, 42));
        btn.setMinHeight(Ui.dp(a, 40));
        btn.setSingleLine();
        btn.setContentDescription(contentDesc);
        btn.setTag(tag);
        Ui.clickable(btn, this);
        btn.setLayoutParams(Ui.lp(Ui.WRAP, Ui.dp(a, 40)));
        return btn;
    }

    private static String safe(String value) { return value == null ? "" : value.trim(); }
    private static final class MapOp implements Runnable, View.OnClickListener,
            java.util.function.Consumer<com.masteryip.arkstudio.model.RoadmapModel.SourceUnit> {
        final SimpleMapPage p; final int op; final Object a, b, c;
        MapOp(SimpleMapPage p, int op, Object a, Object b, Object c) { this.p = p; this.op = op; this.a = a; this.b = b; this.c = c; }
        @Override public void onClick(View v) { run(); }
        @Override public void accept(com.masteryip.arkstudio.model.RoadmapModel.SourceUnit u) { if (u != null) p.openUnit(null, u.uid, ""); }
        @Override @SuppressWarnings("unchecked") public void run() {
            switch (op) {
                case 1: p.switchLayout((GraphModel.Mode) a); break;
                case 2: if (p.force != null) p.force.exitThreeD(); break;
                case 3: ArkClient.clearReadCache(); p.load(true); break;
                case 4: GraphModel.Node n = (GraphModel.Node) a; p.openUnit(n, n.uid, n.type); break;
                case 5: ((WorkspaceSheet) a).dismiss(); p.resetScopeToFullMap(); break;
                case 6: ((WorkspaceSheet) a).dismiss(); p.selectTopic((String) b); break;
                case 7: ((WorkspaceSheet) a).dismiss(); p.selectLine((String) b); break;
                case 8: ((WorkspaceSheet) a).dismiss(); p.a.startActivity(ResearchActivity.topic(p.a, (String) b)); break;
                case 9: MapScopeFoldState.toggle((Set<String>) a, (String) b); for (Runnable r : (Runnable[]) c) r.run(); break;
                case 11: p.renderGraph((Boolean) a); break;
                case 12: p.graphStage.removeView((View) a); break;
                default: break;
            }
        }
    }
}
