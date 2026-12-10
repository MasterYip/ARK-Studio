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
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.GraphLoadingView;
import com.masteryip.arkstudio.ui.Labels;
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
final class SimpleMapPage extends ShellActivity.Page implements GraphCanvas.Listener {
    private static final GraphModel.Mode[] MODES = {
            GraphModel.Mode.FORCE,
            GraphModel.Mode.MIND,
            GraphModel.Mode.NODE,
            GraphModel.Mode.TIME_NODE,
            GraphModel.Mode.GANTT
    };
    private static final int[] MODE_LABELS = {
            R.string.simple_map_mode_force,
            R.string.simple_map_mode_mind,
            R.string.simple_map_mode_node,
            R.string.simple_map_mode_timeline,
            R.string.simple_map_mode_gantt
    };
    private static final int[] MODE_ICONS = {
            R.drawable.ic_web_map,
            R.drawable.ic_web_branch,
            R.drawable.ic_web_layers,
            R.drawable.ic_pulse_clock,
            R.drawable.ic_web_activity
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
    private final FrameLayout graphStage;
    private final GraphCanvas ganttCanvas;
    private final LinearLayout zoomBar;

    private ForceSurface force;
    private boolean forceInitPosted;
    private GraphLoadingView loadingView;
    private View overlayView;

    private GraphModel graph;
    private GraphModel.Scene scene;
    private GraphModel.Mode mode = GraphModel.Mode.FORCE;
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
        rootView.setBackgroundColor(Ui.bg(a));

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
        Ui.clickable(menuWrap, v -> a.openSimpleQuickMenu());
        header.addView(menuWrap, Ui.margins(a, Ui.dp(a, 34), Ui.dp(a, 34), 0, 0, 4, 0));

        FrameLayout scopeWrap = new FrameLayout(a);
        scopeChip = Ui.oneLine(Ui.mediumLabel(a, "", 12.5f, ZhihuReviewCardView.zhihuTitle(a)));
        scopeChip.setGravity(Gravity.CENTER_VERTICAL);
        scopeChip.setPadding(Ui.dp(a, 8), Ui.dp(a, 5), Ui.dp(a, 8), Ui.dp(a, 5));
        scopeChip.setContentDescription(a.getString(R.string.simple_map_scope_title));
        Ui.clickable(scopeChip, v -> showScopeExplorer());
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
        Ui.clickable(modeChip, v -> showModePicker());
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
        Ui.clickable(filterBtnWrap, v -> openFilters());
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
        Ui.clickable(moreWrap, v -> showMoreMenu());
        header.addView(moreWrap, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));

        rootView.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
        rootView.addView(Ui.divider(a));

        // 2. Live full-bleed interactive graph stage (zero ScrollView/SwipeRefresh conflict)
        graphStage = new FrameLayout(a);
        graphStage.setBackgroundColor(Ui.bg(a));
        rootView.addView(graphStage, Ui.lp(Ui.MATCH, 0, 1f));

        ganttCanvas = new GraphCanvas(a, this);
        ganttCanvas.setVisibility(View.GONE);
        graphStage.addView(ganttCanvas, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        zoomBar = Ui.row(a);
        zoomBar.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 12));
        zoomBar.setElevation(Ui.dp(a, 2));
        TextView minus = zoomAction("−", a.getString(R.string.graph_zoom_out), () -> ganttCanvas.zoom(1f / 1.45f));
        TextView plus = zoomAction("+", a.getString(R.string.graph_zoom_in), () -> ganttCanvas.zoom(1.45f));
        TextView fit = zoomAction(a.getString(R.string.graph_fit), a.getString(R.string.graph_fit), ganttCanvas::fit);
        zoomBar.addView(minus);
        zoomBar.addView(plus);
        zoomBar.addView(fit);
        zoomBar.setVisibility(View.GONE);
        FrameLayout.LayoutParams zoomLp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        zoomLp.setMargins(0, 0, Ui.dp(a, 10), Ui.dp(a, 10));
        graphStage.addView(zoomBar, zoomLp);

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
        String savedMode = state.getString("map_mode", GraphModel.Mode.FORCE.name());
        try {
            mode = GraphModel.Mode.valueOf(savedMode);
        } catch (IllegalArgumentException ignored) {
            mode = GraphModel.Mode.FORCE;
        }
        activeTopicRef = safe(state.getString("map_topic"));
        activeLine = safe(state.getString("map_line"));
        selected = safe(state.getString("map_selected"));
        forceCamera = state.getString("map_camera", null);
        renderControlRow();
    }

    private boolean pageVisible = false;

    @Override
    void show() {
        pageVisible = true;
        syncFilterDot();
        if (!loaded && activeTopicRef.isEmpty() && graph == null) {
            hydrateFromWarmCache(false);
        }
        updateSurfaces();
        if (force != null) {
            final ForceSurface targetForce = force;
            rootView.postOnAnimation(() -> {
                if (pageVisible && force == targetForce && !a.isFinishing() && !a.isDestroyed()) {
                    targetForce.onResume();
                }
            });
        }
        if (!loaded) {
            if (graph != null && scene == null && force != null) {
                renderGraph(true);
            }
            if (!loadingInFlight) {
                load(false);
            }
        } else if (seenMutationVersion != SimpleFeedDetailActivity.mutationVersion) {
            load(true);
        } else if (graph != null && scene == null) {
            renderGraph(true);
        } else if (graph != null && scene != null && !scene.boxes.isEmpty()) {
            if (!usesSharedGraph() || forcePainted) {
                hideLoadingView();
            } else if (loadingView != null && loadingFallback == null) {
                armLoadingFallback(layoutGeneration, 2500);
            }
        }
    }

    @Override
    void hide() {
        pageVisible = false;
        super.hide();
        cancelLoadingFallback();
        if (force != null) { force.setHostActive(false); force.onPause(); }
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
            metaLoaded = true;
        }
        if (warm.branches != null) {
            branches = warm.branches;
            String p = warm.branches.optString("prefix", "");
            if (!p.isEmpty()) linePrefix = p;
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

        Async.run(a, () -> {
            Future<JSONObject> graphFut = SimpleFeedCache.submit(() -> {
                String path = graphPath(topicRef);
                return forceRefresh ? api.getFresh(path) : api.get(path);
            });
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
            JSONObject topicsJson = topicsFut == null ? null : awaitOptional(topicsFut);
            JSONObject branchesJson = branchesFut == null ? null : awaitOptional(branchesFut);
            JSONObject bootJson = bootFut == null ? null : awaitOptional(bootFut);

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
            boolean unchangedWarm = silentRefresh && forcePainted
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
        showOverlay(ShellActivity.stateView(a, error, () -> load(true)));
    }

    private static JSONObject optionalGet(ArkClient api, String path, boolean fresh) throws ApiException {
        try {
            return fresh ? api.getFresh(path) : api.get(path);
        } catch (ApiException e) {
            if (e.isSignedOut()) throw e;
            return new JSONObject();
        }
    }

    private static JSONObject awaitRequired(Future<JSONObject> fut) throws Exception {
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

    private static JSONObject awaitOptional(Future<JSONObject> fut) throws Exception {
        try {
            return fut.get(15, java.util.concurrent.TimeUnit.SECONDS);
        } catch (java.util.concurrent.TimeoutException e) {
            fut.cancel(true);
            return new JSONObject();
        } catch (ExecutionException e) {
            Throwable cause = e.getCause();
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw (ApiException) cause;
            }
            return new JSONObject();
        }
    }

    // --------------------------------------------------- Surfaces & Rendering

    private boolean usesSharedGraph() {
        return mode != GraphModel.Mode.GANTT;
    }

    private void attachForceSurface() {
        if (force != null || a.isFinishing() || a.isDestroyed()) return;
        force = new ForceSurface(a, this::forceEvent, false, true);
        graphStage.addView(force, 0, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
    }

    private void updateSurfaces() {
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
        ganttCanvas.setVisibility(shared ? View.GONE : View.VISIBLE);
        zoomBar.setVisibility(shared ? View.GONE : View.VISIBLE);
        updateFilterBadge();
    }

    private void renderGraph(boolean fit) {
        updateSurfaces();
        if (graph == null) return;
        final boolean shared = usesSharedGraph();
        final int gen = ++layoutGeneration;
        final GraphModel source = graph;
        final GraphModel.Mode targetMode = mode;
        final String line = activeLine;
        final String prefix = linePrefix;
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
            if (shared) {
                String scopeKey = a.session.serverUrl + "/" + a.session.user + "/" + a.session.projectId
                        + "/simple-map/" + activeTopicRef + "|" + activeLine;
                JSONObject payload = ForceSurface.payload(
                        effective, scene, scopeKey, selected, false, graphSettings, graphVocabulary);
                try {
                    payload.put("layout", GraphModel.webLayout(targetMode));
                    payload.put("topic", activeTopicRef);
                    payload.put("readOnly", true);
                    if (!fit && activeTopicRef.isEmpty() && activeLine.isEmpty() && forceCamera != null) {
                        payload.put("camera", new JSONObject(forceCamera));
                    }
                    if (pendingLocate != null && !pendingLocate.isEmpty()) {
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
            cancelLoadingFallback();
            if (scene.boxes.isEmpty()) {
                showEmptyOverlay();
            } else if (!shared || forcePainted) {
                clearOverlay();
                hideLoadingView();
            } else {
                armLoadingFallback(gen, 4000);
            }
        }, err -> {
            if (gen == layoutGeneration) {
                showOverlay(ShellActivity.stateView(a, err, () -> renderGraph(fit)));
            }
        });
    }

    private static GraphModel filterModelByLine(GraphModel source, String prefix, String line) {
        if (line == null || line.isEmpty()) return source;
        JSONArray keptNodes = new JSONArray();
        Set<String> keptUids = new LinkedHashSet<>();
        for (GraphModel.Node n : source.nodes.values()) {
            if (matchesLine(n, prefix, line)) {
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

    private static boolean matchesLine(GraphModel.Node node, String prefix, String line) {
        if (line == null || line.isEmpty()) return true;
        if (node == null) return false;
        if (node.line.equals(line) || node.line.startsWith(line + "/")) return true;
        String tagPrefix = (prefix == null || prefix.isEmpty() ? "branch" : prefix) + ":";
        JSONArray tags = node.record == null ? null : node.record.optJSONArray("tags");
        for (int i = 0; tags != null && i < tags.length(); i++) {
            String tag = tags.optString(i);
            if (tag.startsWith(tagPrefix)) {
                String value = tag.substring(tagPrefix.length());
                if (value.equals(line) || value.startsWith(line + "/")) return true;
            }
        }
        return false;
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
        final String tagPrefix = (linePrefix == null || linePrefix.isEmpty() ? "branch" : linePrefix) + ":";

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
                    Ui.clickable(fullRow, v -> {
                        sheet.dismiss();
                        resetScopeToFullMap();
                    });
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
                            () -> {
                                MapScopeFoldState.toggle(closed, MapScopeFoldState.SEC_TOPICS);
                                persistClosed.run();
                                run();
                            },
                            () -> {
                                sheet.dismiss();
                                selectTopic("");
                            }));
                    if (!topicsFolded) {
                        int hiddenDepth = Integer.MAX_VALUE;
                        for (ResearchModel.Row row : topicRows) {
                            if (row.depth <= hiddenDepth) hiddenDepth = Integer.MAX_VALUE;
                            final String uid = safe(row.key);
                            if (uid.isEmpty()) continue;
                            String label = safe(row.label).isEmpty() ? uid : row.label;
                            if (searching && !(uid + " " + label).toLowerCase(Locale.ROOT).contains(q)) {
                                continue;
                            }
                            if (!searching && row.depth > hiddenDepth) continue;

                            boolean active = uid.equals(activeTopicRef);
                            LinearLayout entry = Ui.row(a);
                            entry.setGravity(Gravity.CENTER_VERTICAL);
                            entry.setMinimumHeight(Ui.dp(a, 44));
                            int indent = Ui.dp(a, Math.min(row.depth, 5) * 12);
                            entry.setPadding(indent + Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4));
                            if (active) {
                                entry.setBackground(Ui.rounded(blueSoft, 0, a, 10));
                            }
                            if (row.children) {
                                boolean folded = MapScopeFoldState.isFolded(closed, "t:" + uid, searching);
                                entry.addView(explorerFoldButton(folded, () -> {
                                    MapScopeFoldState.toggle(closed, "t:" + uid);
                                    persistClosed.run();
                                    run();
                                }), Ui.lp(Ui.dp(a, 30), Ui.dp(a, 36)));
                                if (folded) hiddenDepth = row.depth;
                            }

                            LinearLayout labels = Ui.column(a);
                            labels.setGravity(Gravity.CENTER_VERTICAL);
                            LinearLayout titleRow = Ui.row(a);
                            titleRow.setGravity(Gravity.CENTER_VERTICAL);
                            String topicStatus = row.data == null ? "" : safe(row.data.optString("status")).toLowerCase(Locale.ROOT);
                            TextView topicStatusPill = explorerStatusPill(topicStatus);
                            TextView topicNameTv = Ui.oneLine(Ui.label(a, label, 14f,
                                    active ? blue : Ui.text(a), active));
                            topicNameTv.setEllipsize(android.text.TextUtils.TruncateAt.END);
                            if (topicStatusPill != null) {
                                topicNameTv.setMaxWidth(Ui.dp(a, 180));
                            }
                            titleRow.addView(topicNameTv, Ui.lp(Ui.WRAP, Ui.WRAP));
                            if (topicStatusPill != null) {
                                titleRow.addView(topicStatusPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
                            }
                            labels.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));
                            int memberCount = row.data == null ? -1 : row.data.optInt("member_count", -1);
                            String topicAgo = com.masteryip.arkstudio.ui.Fmt.ago(a, ResearchModel.firstTimestamp(row.data));
                            StringBuilder topicSub = new StringBuilder();
                            if (memberCount >= 0) {
                                topicSub.append(a.getString(R.string.rs_members_n, memberCount));
                            }
                            if (!topicAgo.isEmpty()) {
                                if (topicSub.length() > 0) topicSub.append(" · ");
                                topicSub.append(topicAgo);
                            }
                            if (topicSub.length() > 0) {
                                labels.addView(Ui.oneLine(Ui.small(a, topicSub.toString())));
                            }
                            Ui.clickable(labels, v -> {
                                sheet.dismiss();
                                selectTopic(uid);
                            });
                            entry.addView(labels, Ui.lp(0, Ui.WRAP, 1f));

                            if (active) {
                                TextView check = Ui.label(a, "✓", 14f, blue, true);
                                entry.addView(check, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));
                            }

                            TextView docChip = Ui.chip(a, a.getString(R.string.simple_map_doc_short),
                                    ZhihuReviewCardView.zhihuMuted(a), ZhihuReviewCardView.zhihuPillBg(a));
                            Ui.clickable(docChip, v -> {
                                sheet.dismiss();
                                a.startActivity(ResearchActivity.topic(a, uid));
                            });
                            entry.addView(docChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));

                            list.addView(entry, Ui.lp(Ui.MATCH, Ui.WRAP));
                            list.addView(Ui.divider(a));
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
                        () -> {
                            MapScopeFoldState.toggle(closed, MapScopeFoldState.SEC_LINES);
                            persistClosed.run();
                            run();
                        },
                        () -> {
                            sheet.dismiss();
                            selectLine("");
                        }));

                if (!linesFolded) {
                    int shown = 0;
                    if (!lineRows.isEmpty()) {
                        int hiddenDepth = Integer.MAX_VALUE;
                        for (ResearchModel.Row row : lineRows) {
                            if (row.depth <= hiddenDepth) hiddenDepth = Integer.MAX_VALUE;
                            String rawKey = safe(row.key);
                            if (rawKey.isEmpty()) continue;
                            final String lineName = rawKey.startsWith(tagPrefix)
                                    ? rawKey.substring(tagPrefix.length()) : rawKey;
                            String label = safe(row.label).isEmpty() ? lineName : row.label;
                            if (searching && !(rawKey + " " + label).toLowerCase(Locale.ROOT).contains(q)) {
                                continue;
                            }
                            if (!searching && row.depth > hiddenDepth) continue;
                            shown++;

                            boolean active = lineName.equals(activeLine);
                            LinearLayout entry = Ui.row(a);
                            entry.setGravity(Gravity.CENTER_VERTICAL);
                            entry.setMinimumHeight(Ui.dp(a, 44));
                            int indent = Ui.dp(a, Math.min(row.depth, 5) * 12);
                            entry.setPadding(indent + Ui.dp(a, 6), Ui.dp(a, 4), Ui.dp(a, 6), Ui.dp(a, 4));
                            if (active) {
                                entry.setBackground(Ui.rounded(blueSoft, 0, a, 10));
                            }
                            if (row.children) {
                                boolean folded = MapScopeFoldState.isFolded(closed, "l:" + rawKey, searching);
                                entry.addView(explorerFoldButton(folded, () -> {
                                    MapScopeFoldState.toggle(closed, "l:" + rawKey);
                                    persistClosed.run();
                                    run();
                                }), Ui.lp(Ui.dp(a, 30), Ui.dp(a, 36)));
                                if (folded) hiddenDepth = row.depth;
                            }

                            LinearLayout labels = Ui.column(a);
                            labels.setGravity(Gravity.CENTER_VERTICAL);
                            LinearLayout titleRow = Ui.row(a);
                            titleRow.setGravity(Gravity.CENTER_VERTICAL);
                            String state = ResearchModel.lineStatus(row, branches);
                            TextView statePill = explorerStatusPill(state);
                            TextView lineNameTv = Ui.oneLine(Ui.label(a, label, 14f,
                                    active ? blue : Ui.text(a), active));
                            lineNameTv.setEllipsize(android.text.TextUtils.TruncateAt.END);
                            if (statePill != null) {
                                lineNameTv.setMaxWidth(Ui.dp(a, 180));
                            }
                            titleRow.addView(lineNameTv, Ui.lp(Ui.WRAP, Ui.WRAP));
                            if (statePill != null) {
                                titleRow.addView(statePill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
                            }
                            labels.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));
                            int members = ResearchModel.lineMemberCount(row, branches);
                            String lastAgo = com.masteryip.arkstudio.ui.Fmt.ago(
                                    a, ResearchModel.lineLastActivity(row, branches));
                            String sub = a.getString(R.string.rs_members_n, members);
                            if (!lastAgo.isEmpty()) {
                                sub += " · " + lastAgo;
                            }
                            labels.addView(Ui.oneLine(Ui.small(a, sub)));
                            Ui.clickable(labels, v -> {
                                sheet.dismiss();
                                selectLine(lineName);
                            });
                            entry.addView(labels, Ui.lp(0, Ui.WRAP, 1f));

                            if (active) {
                                TextView check = Ui.label(a, "✓", 14f, blue, true);
                                entry.addView(check, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));
                            }
                            JSONObject linked = row.data == null ? null : row.data.optJSONObject("topic");
                            if (linked != null && !safe(linked.optString("uid")).isEmpty()) {
                                final String linkedUid = safe(linked.optString("uid"));
                                TextView topicBtn = Ui.chip(a, a.getString(R.string.shell_topics), blue, blueSoft);
                                Ui.clickable(topicBtn, v -> {
                                    sheet.dismiss();
                                    selectTopic(linkedUid);
                                });
                                entry.addView(topicBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
                            }
                            list.addView(entry, Ui.lp(Ui.MATCH, Ui.WRAP));
                            list.addView(Ui.divider(a));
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
                            Ui.clickable(entry, v -> {
                                sheet.dismiss();
                                selectLine(lineName);
                            });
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

    private LinearLayout explorerSectionHeader(
            String title, boolean folded, String clearLabel, Runnable onToggle, Runnable onClear) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 4), Ui.dp(a, 4));
        TextView head = Ui.label(a, (folded ? "▸  " : "▾  ") + title, 12.5f, Ui.muted(a), true);
        head.setMinimumHeight(Ui.dp(a, 32));
        head.setGravity(Gravity.CENTER_VERTICAL);
        Ui.clickable(head, v -> onToggle.run());
        row.addView(head, Ui.lp(0, Ui.WRAP, 1f));
        if (clearLabel != null && !clearLabel.isEmpty()) {
            TextView clearBtn = Ui.chip(a, clearLabel,
                    ZhihuReviewCardView.zhihuBlue(a), ZhihuReviewCardView.zhihuBlueSoft(a));
            Ui.clickable(clearBtn, v -> onClear.run());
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

    private TextView explorerFoldButton(boolean folded, Runnable onToggle) {
        TextView btn = Ui.label(a, folded ? "▸" : "▾", 13f, Ui.muted(a), false);
        btn.setGravity(Gravity.CENTER);
        Ui.clickable(btn, v -> onToggle.run());
        return btn;
    }

    private void resetScopeToFullMap() {
        boolean topicChanged = !activeTopicRef.isEmpty();
        boolean lineChanged = !activeLine.isEmpty();
        if (!topicChanged && !lineChanged) return;
        activeTopicRef = "";
        activeLine = "";
        selected = "";
        renderControlRow();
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
                    () -> switchLayout(target));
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
                    R.drawable.ic_web_map, 0, () -> { if (force != null) force.exitThreeD(); }));
        }
        sheet.add(ActionSheet.Item.of("refresh", a.getString(R.string.graph_refresh),
                R.drawable.ic_web_refresh, 0, () -> {
                    ArkClient.clearReadCache();
                    load(true);
                }));
        if (!activeTopicRef.isEmpty()) {
            sheet.add(ActionSheet.Item.of("topic_doc", a.getString(R.string.simple_map_open_topic_doc),
                    R.drawable.ic_web_overview, 0,
                    () -> a.startActivity(ResearchActivity.topic(a, activeTopicRef))));
        }
        sheet.add(ActionSheet.Item.of("find", a.getString(R.string.graph_find),
                R.drawable.ic_web_search, 1, this::findNode));
        sheet.add(ActionSheet.Item.of("list", a.getString(R.string.graph_list),
                R.drawable.ic_web_list, 1,
                () -> a.startActivity(NodeBrowserActivity.intent(a,
                        com.masteryip.arkstudio.model.WebRoutes.MAP).putExtra("graph_list", true))));
        sheet.show();
    }

    private static List<String> extractLineNames(JSONObject branchesResp, String fallbackPrefix) {
        LinkedHashSet<String> names = new LinkedHashSet<>();
        if (branchesResp == null) return new ArrayList<>(names);
        String prefix = branchesResp.optString("prefix", fallbackPrefix);
        if (prefix.isEmpty()) prefix = "branch";
        String tagPrefix = prefix + ":";

        if (branchesResp.optJSONArray("items") != null) {
            for (ResearchModel.Row row : ResearchModel.compactLineTree(branchesResp, false)) {
                String key = safe(row.key);
                if (key.isEmpty()) continue;
                String name = key.startsWith(tagPrefix) ? key.substring(tagPrefix.length()) : key;
                if (!name.isEmpty()) names.add(name);
            }
        }
        if (names.isEmpty()) {
            JSONArray alt = branchesResp.optJSONArray("branches");
            for (int i = 0; alt != null && i < alt.length(); i++) {
                JSONObject obj = alt.optJSONObject(i);
                String name;
                if (obj != null) {
                    name = safe(obj.optString("name"));
                    if (name.isEmpty()) {
                        String tag = safe(obj.optString("tag"));
                        name = tag.startsWith(tagPrefix) ? tag.substring(tagPrefix.length()) : tag;
                    }
                } else {
                    String raw = safe(alt.optString(i));
                    name = raw.startsWith(tagPrefix) ? raw.substring(tagPrefix.length()) : raw;
                }
                if (!name.isEmpty()) names.add(name);
            }
        }
        return new ArrayList<>(names);
    }

    private void selectTopic(String topicUid) {
        String next = safe(topicUid);
        if (next.equals(activeTopicRef)) return;
        activeTopicRef = next;
        selected = "";
        renderControlRow();
        loadData(false, false);
    }

    private void selectLine(String lineName) {
        String next = safe(lineName);
        if (next.equals(activeLine)) return;
        activeLine = next;
        selected = "";
        renderControlRow();
        renderGraph(true);
    }

    private void switchLayout(GraphModel.Mode target) {
        if (mode == target) return;
        boolean wasShared = usesSharedGraph();
        mode = target;
        renderControlRow();
        if (wasShared && target != GraphModel.Mode.GANTT) {
            if (force != null) force.setLayoutMode(GraphModel.webLayout(target));
            return;
        }
        renderGraph(true);
        if (!wasShared && target != GraphModel.Mode.GANTT && force != null) {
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
            case "media": {
                String url = event.optString("url", "");
                if (url.startsWith("/api/media/") || url.startsWith("http://") || url.startsWith("https://")) {
                    a.startActivity(MediaActivity.intent(a, url,
                            event.optString("caption", ""), event.optString("kind", "")));
                }
                return;
            }
            case "layout": {
                GraphModel.Mode choice = GraphModel.fromWebLayout(event.optString("layout"));
                if (choice != null && choice != mode) {
                    // Web control already updated live layout; only sync pills.
                    mode = choice;
                    renderControlRow();
                }
                return;
            }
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
                WorkspaceForms.create(a, "claim", () -> load(true));
                return;
            case "create":
                WorkspaceForms.create(a, "note", () -> load(true));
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
                                    R.drawable.ic_pulse_node, 0, () -> openUnit(node, "", "")))
                            .add(ActionSheet.Item.of("dst", destination.uid + " · " + destination.title,
                                    R.drawable.ic_pulse_node, 0, () -> openUnit(destination, "", "")))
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
                R.drawable.ic_web_overview, 0, () -> openUnit(node, node.uid, node.type)));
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
        if (graph == null) return;
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 18);
        form.setPadding(pad, 0, pad, 0);
        EditText search = Ui.input(a, a.getString(R.string.graph_query), InputType.TYPE_CLASS_TEXT);
        search.setText(query);
        form.addView(search);

        Set<String> types = new TreeSet<>(), statuses = new TreeSet<>(), relations = new TreeSet<>();
        for (GraphModel.Node n : graph.nodes.values()) {
            if (!n.type.isEmpty()) types.add(n.type);
            if (!n.status.isEmpty()) statuses.add(n.status);
        }
        for (GraphModel.Edge e : graph.edges) {
            if (!e.kind.isEmpty()) relations.add(e.kind);
        }
        List<String> ts = withAll(types);
        List<String> ss = withAll(statuses);
        List<String> rs = withAll(relations);
        Spinner tSpin = spinner(form, R.string.graph_type, ts, type);
        Spinner stSpin = spinner(form, R.string.graph_status, ss, status);
        Spinner rSpin = spinner(form, R.string.graph_relation, rs, relation);

        ScrollView wrap = new ScrollView(a);
        wrap.addView(form);
        new ArkDialogs.Platform(a)
                .setTitle(R.string.graph_filter_title)
                .setView(wrap)
                .setNegativeButton(R.string.cancel, null)
                .setNeutralButton(R.string.graph_reset, (d, i) -> {
                    query = type = status = relation = "";
                    updateFilterBadge();
                    renderGraph(true);
                })
                .setPositiveButton(R.string.graph_apply, (d, i) -> {
                    query = search.getText().toString().trim();
                    type = ts.get(tSpin.getSelectedItemPosition());
                    status = ss.get(stSpin.getSelectedItemPosition());
                    relation = rs.get(rSpin.getSelectedItemPosition());
                    updateFilterBadge();
                    renderGraph(true);
                })
                .show();
    }

    private List<String> withAll(Set<String> set) {
        List<String> out = new ArrayList<>();
        out.add("");
        out.addAll(set);
        return out;
    }

    private Spinner spinner(LinearLayout form, int heading, List<String> choices, String current) {
        form.addView(Ui.heading(a, a.getString(heading)));
        Spinner spin = new Spinner(a);
        List<String> labels = new ArrayList<>();
        for (String v : choices) {
            labels.add(v.isEmpty() ? a.getString(R.string.graph_all) : Labels.of(a, v));
        }
        ArrayAdapter<String> adapter = new ArrayAdapter<>(a, android.R.layout.simple_spinner_item, labels);
        adapter.setDropDownViewResource(android.R.layout.simple_spinner_dropdown_item);
        spin.setAdapter(adapter);
        spin.setSelection(Math.max(0, choices.indexOf(current)));
        form.addView(spin);
        return spin;
    }

    private void findNode() {
        if (scene == null) return;
        LinearLayout form = Ui.column(a);
        form.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
        EditText input = Ui.input(a, a.getString(R.string.graph_query), InputType.TYPE_CLASS_TEXT);
        input.setSingleLine(true);
        input.setTextSize(13f);
        input.setPadding(Ui.dp(a, 10), Ui.dp(a, 7), Ui.dp(a, 10), Ui.dp(a, 7));
        form.addView(input, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        ListView list = new ListView(a);
        Ui.styleCompactListView(a, list);
        int maxH = Math.round(a.getResources().getDisplayMetrics().heightPixels * 0.48f);
        form.addView(list, Ui.lp(Ui.MATCH, maxH));

        List<GraphModel.Node> pool = new ArrayList<>();
        for (GraphModel.Box box : scene.boxes) pool.add(box.node);
        List<GraphModel.Node> matches = new ArrayList<>();
        ArrayAdapter<GraphModel.Node> adapter = new ArrayAdapter<GraphModel.Node>(a, 0, matches) {
            @Override
            public View getView(int position, View convertView, android.view.ViewGroup parent) {
                GraphModel.Node node = getItem(position);
                if (node == null) return new View(a);
                String status = node.status == null ? "" : node.status;
                String statusLabel = status.isEmpty() ? null : Labels.of(a, status);
                return Ui.compactPickerRow(
                        a,
                        node.title == null || node.title.isEmpty() ? node.uid : node.title,
                        node.uid,
                        statusLabel,
                        Ui.typeColor(a, node.type),
                        Ui.statusColor(a, status),
                        Ui.statusSoft(a, status),
                        false,
                        false,
                        true);
            }
        };
        list.setAdapter(adapter);
        Runnable refresh = () -> {
            String q = input.getText().toString().trim().toLowerCase(Locale.ROOT);
            matches.clear();
            for (GraphModel.Node node : pool) {
                if (node.searchable.contains(q)) {
                    matches.add(node);
                }
            }
            adapter.notifyDataSetChanged();
        };
        input.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) { refresh.run(); }
            @Override public void afterTextChanged(Editable s) {}
        });
        refresh.run();
        WorkspaceSheet sheet = new WorkspaceSheet(a, R.string.graph_find);
        sheet.body.addView(form);
        list.setOnItemClickListener((p, v, pos, id) -> {
            GraphModel.Node n = adapter.getItem(pos);
            if (n == null) return;
            sheet.dismiss();
            selected = n.uid;
            if (usesSharedGraph() && force != null) force.locate(n.uid);
            else ganttCanvas.select(n.uid, true);
        });
        sheet.show();
    }

    // --------------------------------------------------- Loading & Overlays

    private void showLoadingView() {
        clearOverlay();
        if (loadingView == null) {
            loadingView = new GraphLoadingView(
                    a, a.getString(R.string.graph_loading), a.getString(R.string.graph_loading_hint));
            graphStage.addView(loadingView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        } else {
            loadingView.setAlpha(1f);
            loadingView.setVisibility(View.VISIBLE);
            loadingView.bringToFront();
        }
    }

    private void armLoadingFallback(int expectedLayoutGen, long delayMs) {
        cancelLoadingFallback();
        loadingFallback = () -> {
            loadingFallback = null;
            if (expectedLayoutGen == layoutGeneration && scene != null && !scene.boxes.isEmpty()) {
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
        target.dismiss(() -> graphStage.removeView(target));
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
            Ui.clickable(reset, v -> resetScopeToFullMap());
            box.addView(reset, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 10, 0, 0));
        }
        showOverlay(box);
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

    private TextView zoomAction(String label, String contentDesc, Runnable fn) {
        TextView btn = Ui.label(a, label, 13f, ZhihuReviewCardView.zhihuBlue(a), true);
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(a, 10), 0, Ui.dp(a, 10), 0);
        btn.setMinWidth(Ui.dp(a, 42));
        btn.setMinHeight(Ui.dp(a, 40));
        btn.setSingleLine();
        btn.setContentDescription(contentDesc);
        Ui.clickable(btn, v -> fn.run());
        btn.setLayoutParams(Ui.lp(Ui.WRAP, Ui.dp(a, 40)));
        return btn;
    }

    private static String safe(String value) {
        return value == null ? "" : value.trim();
    }
}
