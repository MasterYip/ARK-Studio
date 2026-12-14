/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.os.Bundle;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;
import java.util.concurrent.LinkedBlockingQueue;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicReference;

/**
 * Simple Mode Me tab -> Review & Decision History screen.
 *
 * <p>Merges decided/reviewed units ({@code /api/units?tags=needs:...}) with handled replies,
 * mentions, and assignments ({@code /api/needs/history}), newest first, with filter chips and
 * one-tap navigation into {@link SimpleFeedDetailActivity}.
 */
public class SimpleReviewHistoryActivity extends BaseActivity {
    private static final String FILTER_ALL = "all";
    private static final String FILTER_REVIEW = "review";
    private static final String FILTER_DECISION = "decision";
    private static final String FILTER_ASSIGNED = "assigned";
    private static final String FILTER_REPLY = "reply";

    private static final String UNITS_HISTORY_SINGLE_PATH =
            "/api/units?tags=needs:accepted,needs:sent-back,needs:decided,needs:dismissed&limit=150&slim=1&sort=updated";
    private static final String UNITS_HISTORY_MULTI_PATH =
            "/api/units?tags=needs:accepted,needs:sent-back,needs:decided,needs:dismissed&limit=60&slim=1&sort=updated";
    private static final String NEEDS_HISTORY_PATH = "/api/needs/history";
    private static final int MAX_ALL_PROJECTS = 12;
    static final int MAX_HISTORY_ITEMS = 100;
    private static final int PAGE_SIZE = 20;
    private static final long MEM_CACHE_TTL_MS = 45_000L;

    private static final class CacheEntry {
        final List<HistoryEntry> items;
        final boolean capped;
        final long fetchedAtMs;
        final long mutationVer;

        CacheEntry(List<HistoryEntry> items, boolean capped, long fetchedAtMs, long mutationVer) {
            this.items = Collections.unmodifiableList(new ArrayList<>(items));
            this.capped = capped;
            this.fetchedAtMs = fetchedAtMs;
            this.mutationVer = mutationVer;
        }
    }

    private static final ConcurrentHashMap<String, CacheEntry> MEM_CACHE = new ConcurrentHashMap<>();

    private static final class HistoryEntry {
        final String projectId;
        final String projectName;
        final String kind;       // review | decision | assigned | reply | mention
        final String outcome;    // accepted | sent-back | decided | dismissed | answered | resolved | done | read | cleared
        final String uid;
        final String title;
        final String unitType;
        final String status;
        final String body;
        final String who;
        final String at;
        final long timestampMs;
        final JSONObject rawJson;

        HistoryEntry(String projectId, String projectName, String kind, String outcome,
                     String uid, String title, String unitType,
                     String status, String body, String who, String at, JSONObject rawJson) {
            this.projectId = projectId == null ? "" : projectId.trim();
            String cleanProjName = projectName == null ? "" : projectName.trim();
            this.projectName = cleanProjName.isEmpty() ? this.projectId : cleanProjName;
            this.kind = kind == null ? FILTER_REVIEW : kind;
            this.outcome = outcome == null ? "" : outcome;
            this.uid = uid == null ? "" : uid.trim();
            String cleanTitle = title == null ? "" : title.trim();
            this.title = cleanTitle.isEmpty() ? this.uid : cleanTitle;
            this.unitType = unitType == null ? "" : unitType.trim();
            this.status = status == null ? "" : status.trim();
            this.body = body == null ? "" : body.trim();
            this.who = who == null ? "" : who.trim();
            this.at = at == null ? "" : at.trim();
            this.timestampMs = SimpleFeedModel.parseTimestampMs(this.at);
            this.rawJson = rawJson;
        }
    }

    private List<HistoryEntry> entries = Collections.emptyList();
    private List<HistoryEntry> activeFiltered = Collections.emptyList();
    private int renderedCount;
    private boolean cappedAtLimit;
    private boolean loadingMoreProjects;
    private TextView loadMoreFooter;
    private String selectedFilter = FILTER_ALL;
    private boolean allProjectsScope;
    private String scopeProjectId = "";
    private String scopeProjectName = "";
    private int loadGeneration;
    private boolean hasLoaded;
    private boolean fetching;
    private long lastMutationVersion;

    static Intent intent(Context c) {
        return new Intent(c, SimpleReviewHistoryActivity.class);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        buildFrame(getString(R.string.simple_me_history_title), true);
        allProjectsScope = UiModeStore.isAllProjectsScope(this, session);
        scopeProjectId = session == null ? "" : session.projectId;
        scopeProjectName = session == null ? "" : session.projectName;
        updateScopeSubtitle();
        addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), Async.click(this::refreshNow));
        applyZhihuChrome();
        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> maybeAppendMoreOnScroll());
        lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;

        showSkeletonAndLoad(false);
    }

    private void updateScopeSubtitle() {
        if (allProjectsScope) {
            setSubtitle(getString(R.string.picker_all_projects));
        } else if (!scopeProjectName.isEmpty()) {
            setSubtitle("#" + scopeProjectName);
        } else {
            setSubtitle("");
        }
    }

    private String cacheKey() {
        String srv = session == null ? "" : session.serverUrl;
        String usr = session == null ? "" : session.user;
        String sc = allProjectsScope ? "__ALL__" : (scopeProjectId.isEmpty() && session != null ? session.projectId : scopeProjectId);
        return srv + "\n" + usr + "\n" + sc;
    }

    private void showSkeletonAndLoad(boolean forceFresh) {
        CacheEntry warm = forceFresh ? null : MEM_CACHE.get(cacheKey());
        if (warm != null && !warm.items.isEmpty()) {
            entries = warm.items;
            cappedAtLimit = warm.capped;
            hasLoaded = true;
            render();
            boolean freshEnough = (System.currentTimeMillis() - warm.fetchedAtMs < MEM_CACHE_TTL_MS)
                    && warm.mutationVer == SimpleFeedDetailActivity.mutationVersion;
            if (!freshEnough) {
                loadHistory(false);
            }
            return;
        }
        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(this, 24));
        content.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(this, 6),
                Ui.lp(Ui.MATCH, Ui.WRAP));
        loadHistory(forceFresh);
    }

    private void openScopePicker() {
        new ProjectPicker(this, proj -> {
            String pid = proj.optString("id", "").trim();
            String pname = proj.optString("name", "").trim();
            if (pid.isEmpty()) return;
            allProjectsScope = false;
            scopeProjectId = pid;
            scopeProjectName = pname.isEmpty() ? pid : pname;
            updateScopeSubtitle();
            hasLoaded = false;
            fetching = false;
            showSkeletonAndLoad(true);
        }).withAllProjectsOption(allProjectsScope, () -> {
            if (!allProjectsScope) {
                allProjectsScope = true;
                updateScopeSubtitle();
                hasLoaded = false;
                fetching = false;
                showSkeletonAndLoad(true);
            }
        }).forTargetSelection(R.string.simple_scope_switch_desc).show(false);
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ready()) return;
        if (hasLoaded && SimpleFeedDetailActivity.mutationVersion != lastMutationVersion) {
            lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            loadHistory(true);
        }
    }

    @Override
    protected void reload() {
        loadHistory(true);
    }

    private void applyZhihuChrome() {
        int canvas = ZhihuReviewCardView.zhihuCanvas(this);
        int chrome = ZhihuReviewCardView.zhihuChrome(this);
        getWindow().setStatusBarColor(chrome);
        getWindow().setNavigationBarColor(chrome);
        WindowInsetsControllerCompat bars =
                WindowCompat.getInsetsController(getWindow(), getWindow().getDecorView());
        if (bars != null) {
            boolean lightBars = !Ui.isDark(this);
            bars.setAppearanceLightStatusBars(lightBars);
            bars.setAppearanceLightNavigationBars(lightBars);
        }
        root.setBackgroundColor(canvas);
        topBar.setBackgroundColor(chrome);
        scroll.setBackgroundColor(canvas);
        scroll.setClipToPadding(false);
        content.setBackgroundColor(canvas);
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 28));
    }

    private void loadHistory(boolean forceFresh) {
        if (fetching || api == null || session == null) return;
        fetching = true;
        loadingMoreProjects = false;
        final int ticket = ++loadGeneration;
        final boolean allScope = allProjectsScope;
        final String singlePid = scopeProjectId.isEmpty() ? session.projectId : scopeProjectId;
        final String singlePname = scopeProjectName.isEmpty() ? session.projectName : scopeProjectName;
        final String key = cacheKey();
        final ArkClient bounded = api.copyWithTimeouts(4500, 9000);
        Async.run(this, () -> fetchHistoryForScope(bounded, allScope, singlePid, singlePname, forceFresh, ticket), data -> {
            if (ticket != loadGeneration) return;
            fetching = false;
            loadingMoreProjects = false;
            hasLoaded = true;
            lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            List<HistoryEntry> raw = data == null ? Collections.emptyList() : data;
            cappedAtLimit = raw.size() > MAX_HISTORY_ITEMS;
            entries = cappedAtLimit ? new ArrayList<>(raw.subList(0, MAX_HISTORY_ITEMS)) : raw;
            MEM_CACHE.put(key, new CacheEntry(entries, cappedAtLimit, System.currentTimeMillis(), lastMutationVersion));
            doneRefreshing();
            render();
        }, err -> {
            if (ticket != loadGeneration) return;
            fetching = false;
            loadingMoreProjects = false;
            doneRefreshing();
            if (err.isSignedOut()) {
                signedOut();
            } else if (!hasLoaded) {
                showError(err);
            } else {
                toastError(err);
            }
        });
    }

    private List<HistoryEntry> fetchHistoryForScope(
            ArkClient bounded, boolean allScope, String singlePid, String singlePname,
            boolean forceFresh, int ticket)
            throws Exception {
        if (!allScope) {
            List<HistoryEntry> merged = fetchOneProject(
                    bounded, singlePid, singlePname, UNITS_HISTORY_SINGLE_PATH, forceFresh, true, true);
            sortEntries(merged);
            return merged;
        }

        // Launch project list resolution and active project fetch IN PARALLEL so first paint
        // takes only 1 RTT instead of waiting for /api/projects first.
        Future<LinkedHashMap<String, String>> projectsFut = SimpleFeedCache.submit(() -> {
            try {
                return SimpleFeedCache.resolveActiveProjects(bounded, session);
            } catch (ApiException e) {
                if (e.isSignedOut()) throw e;
                return new LinkedHashMap<>();
            }
        });

        List<HistoryEntry> merged = new ArrayList<>();
        if (!singlePid.isEmpty()) {
            try {
                List<HistoryEntry> firstPart = fetchOneProject(
                        bounded, singlePid, singlePname,
                        UNITS_HISTORY_MULTI_PATH, forceFresh, false, true);
                if (firstPart != null && !firstPart.isEmpty()) {
                    merged.addAll(firstPart);
                    sortEntries(merged);
                    final List<HistoryEntry> preview = merged.size() > MAX_HISTORY_ITEMS
                            ? new ArrayList<>(merged.subList(0, MAX_HISTORY_ITEMS))
                            : new ArrayList<>(merged);
                    Async.main().post(() -> {
                        if (isFinishing() || isDestroyed() || ticket != loadGeneration) return;
                        hasLoaded = true;
                        loadingMoreProjects = true;
                        entries = preview;
                        render();
                    });
                }
            } catch (ApiException e) {
                if (e.isSignedOut()) throw e;
            }
        }

        LinkedHashMap<String, String> projects = new LinkedHashMap<>();
        try {
            LinkedHashMap<String, String> resolved = projectsFut.get(5, TimeUnit.SECONDS);
            if (resolved != null) projects.putAll(resolved);
        } catch (TimeoutException ignored) {
            projectsFut.cancel(true);
        } catch (ExecutionException e) {
            Exception cause = unwrap(e);
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw cause;
            }
        }

        List<Map.Entry<String, String>> remaining = new ArrayList<>();
        for (Map.Entry<String, String> e : projects.entrySet()) {
            if (!e.getKey().equals(singlePid)) {
                remaining.add(e);
                if (remaining.size() >= MAX_ALL_PROJECTS - (singlePid.isEmpty() ? 0 : 1)) break;
            }
        }
        if (remaining.isEmpty()) {
            sortEntries(merged);
            return merged;
        }

        // Stream remaining projects concurrently via LinkedBlockingQueue with a strict 7s budget.
        final LinkedBlockingQueue<List<HistoryEntry>> doneQueue = new LinkedBlockingQueue<>();
        final AtomicReference<ApiException> signedOutErr = new AtomicReference<>();
        final List<HistoryEntry> EMPTY_MARKER = Collections.emptyList();
        final List<Future<?>> pending = new ArrayList<>(remaining.size());
        for (Map.Entry<String, String> e : remaining) {
            final String pid = e.getKey();
            final String pname = e.getValue();
            // Do NOT nest SimpleFeedCache.submit() inside a SimpleFeedCache.POOL worker.
            pending.add(SimpleFeedCache.submit(() -> {
                try {
                    List<HistoryEntry> part = fetchOneProject(
                            bounded, pid, pname, UNITS_HISTORY_MULTI_PATH, forceFresh, false, false);
                    doneQueue.offer(part != null && !part.isEmpty() ? part : EMPTY_MARKER);
                } catch (ApiException err) {
                    if (err.isSignedOut()) signedOutErr.compareAndSet(null, err);
                    doneQueue.offer(EMPTY_MARKER);
                } catch (Exception ignored) {
                    doneQueue.offer(EMPTY_MARKER);
                }
                return null;
            }));
        }

        final long deadlineNs = System.nanoTime() + TimeUnit.SECONDS.toNanos(7);
        long lastPaintMs = System.currentTimeMillis();
        try {
            for (int completed = 0; completed < remaining.size(); completed++) {
                long remMs = TimeUnit.NANOSECONDS.toMillis(deadlineNs - System.nanoTime());
                if (remMs <= 0L) break;
                List<HistoryEntry> part = doneQueue.poll(remMs, TimeUnit.MILLISECONDS);
                if (signedOutErr.get() != null) throw signedOutErr.get();
                if (part == null) break;
                if (part != EMPTY_MARKER && !part.isEmpty()) {
                    merged.addAll(part);
                    long now = System.currentTimeMillis();
                    if (now - lastPaintMs >= 350L) {
                        lastPaintMs = now;
                        sortEntries(merged);
                        final List<HistoryEntry> snap = merged.size() > MAX_HISTORY_ITEMS
                                ? new ArrayList<>(merged.subList(0, MAX_HISTORY_ITEMS))
                                : new ArrayList<>(merged);
                        Async.main().post(() -> {
                            if (isFinishing() || isDestroyed() || ticket != loadGeneration) return;
                            hasLoaded = true;
                            loadingMoreProjects = true;
                            entries = snap;
                            render();
                        });
                    }
                }
            }
        } finally {
            for (Future<?> f : pending) {
                if (!f.isDone()) f.cancel(true);
            }
        }
        sortEntries(merged);
        return merged;
    }

    private List<HistoryEntry> fetchOneProject(
            ArkClient bounded, String pid, String pname, String unitsPath, boolean forceFresh,
            boolean failFast, boolean parallelSubRequests) throws Exception {
        ArkClient scoped = (pid == null || pid.isEmpty()) ? bounded : bounded.forProject(pid);
        JSONObject unitsResp = null;
        JSONObject noticesResp = null;
        if (parallelSubRequests) {
            Future<JSONObject> unitsFut = SimpleFeedCache.submit(() ->
                    forceFresh ? scoped.getFresh(unitsPath) : scoped.get(unitsPath));
            Future<JSONObject> noticesFut = SimpleFeedCache.submit(() -> {
                try {
                    return forceFresh ? scoped.getFresh(NEEDS_HISTORY_PATH) : scoped.get(NEEDS_HISTORY_PATH);
                } catch (ApiException e) {
                    if (e.isSignedOut()) throw e;
                    return new JSONObject();
                }
            });
            try {
                unitsResp = unitsFut.get(16, TimeUnit.SECONDS);
            } catch (TimeoutException ignored) {
                unitsFut.cancel(true);
            } catch (ExecutionException e) {
                Exception cause = unwrap(e);
                if (failFast || (cause instanceof ApiException && ((ApiException) cause).isSignedOut())) {
                    throw cause;
                }
            }
            try {
                noticesResp = noticesFut.get(16, TimeUnit.SECONDS);
            } catch (TimeoutException ignored) {
                noticesFut.cancel(true);
            } catch (ExecutionException e) {
                Exception cause = unwrap(e);
                if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                    throw cause;
                }
            }
        } else {
            try {
                unitsResp = forceFresh ? scoped.getFresh(unitsPath) : scoped.get(unitsPath);
            } catch (ApiException e) {
                if (failFast || e.isSignedOut()) throw e;
            }
            try {
                noticesResp = forceFresh ? scoped.getFresh(NEEDS_HISTORY_PATH) : scoped.get(NEEDS_HISTORY_PATH);
            } catch (ApiException e) {
                if (e.isSignedOut()) throw e;
            }
        }

        List<HistoryEntry> out = new ArrayList<>();
        parseUnitHistory(pid, pname, unitsResp, out);
        parseNeedsHistory(pid, pname, noticesResp, out);
        AutoApprovalUi.fetchProjectRecordsSync(scoped, session, pid, forceFresh);
        return out;
    }

    private static void sortEntries(List<HistoryEntry> list) {
        list.sort((a, b) -> {
            int cmp = Long.compare(b.timestampMs, a.timestampMs);
            if (cmp != 0) return cmp;
            return b.at.compareTo(a.at);
        });
    }

    private static Exception unwrap(ExecutionException e) {
        Throwable cause = e.getCause();
        if (cause instanceof Exception) return (Exception) cause;
        return e;
    }

    private static void parseUnitHistory(String pid, String pname, JSONObject resp, List<HistoryEntry> out) {
        if (resp == null) return;
        JSONArray arr = resp.optJSONArray("items");
        if (arr == null) arr = resp.optJSONArray("units");
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject u = arr.optJSONObject(i);
            if (u == null) continue;
            String uid = u.optString("uid", "").trim();
            String type = u.optString("type", "").trim();
            String kind = "decision".equalsIgnoreCase(type) ? FILTER_DECISION : FILTER_REVIEW;
            String outcome = extractNeedsOutcome(u.optJSONArray("tags"));
            String title = u.optString("title", "").trim();
            String at = firstNonEmpty(u.optString("outcome_at"), u.optString("updated_at"), u.optString("created_at"));
            String body = firstNonEmpty(
                    u.optString("review_note"),
                    u.optString("excerpt_plain"),
                    u.optString("excerpt"),
                    u.optString("body"));
            String who = SimpleFeedModel.extractListRowAuthor(u);
            if (who.isEmpty()) {
                SimpleFeedModel.AuthorInfo cachedAuthor = SimpleFeedCache.cachedUnitAuthor(pid, uid);
                if (cachedAuthor != null && !cachedAuthor.label.isEmpty()) {
                    who = cachedAuthor.label;
                }
            }
            String status = u.optString("status", "").trim();
            out.add(new HistoryEntry(pid, pname, kind, outcome, uid, title, type, status, body, who, at, u));
        }
    }

    private static String extractNeedsOutcome(JSONArray tags) {
        return SimpleFeedModel.extractNeedsOutcomeTag(tags);
    }

    private static void parseNeedsHistory(String pid, String pname, JSONObject resp, List<HistoryEntry> out) {
        if (resp == null) return;
        JSONArray arr = resp.optJSONArray("items");
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject item = arr.optJSONObject(i);
            if (item == null) continue;
            String rawKind = item.optString("kind", "").trim().toLowerCase(Locale.ROOT);
            String kind;
            if ("assigned".equals(rawKind)) {
                kind = FILTER_ASSIGNED;
            } else if ("mention".equals(rawKind)) {
                kind = "mention";
            } else {
                kind = FILTER_REPLY;
            }
            String uid = item.optString("uid", "").trim();
            String title = item.optString("title", "").trim();
            String type = item.optString("type", "").trim();
            String body = item.optString("body", "").trim();
            String who = firstNonEmpty(
                    item.optString("who_label"),
                    item.optString("who_name"),
                    item.optString("who"));
            String state = item.optString("state", "").trim().toLowerCase(Locale.ROOT);
            String at = firstNonEmpty(item.optString("action_at"), SimpleFeedModel.resolveHistoryNoticeTimestamp(
                    state, item.optString("at"), item.optString("since"), item.optString("updated_at")));
            out.add(new HistoryEntry(pid, pname, kind, state, uid, title, type, "", body, who, at, item));
        }
    }

    private void render() {
        content.removeAllViews();
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 28));
        loadMoreFooter = null;
        renderedCount = 0;

        // Top scope switcher + horizontal filter chips with counts
        content.addView(buildScopeBar(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        content.addView(buildFilterStrip(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        activeFiltered = filterEntries(selectedFilter);
        if (activeFiltered.isEmpty()) {
            String msg = entries.isEmpty()
                    ? getString(R.string.simple_history_empty)
                    : getString(R.string.simple_history_empty_filter);
            TextView empty = Ui.label(this, msg, 14f, ZhihuReviewCardView.zhihuMuted(this), false);
            empty.setGravity(Gravity.CENTER);
            empty.setPadding(Ui.dp(this, 20), Ui.dp(this, 64), Ui.dp(this, 20), Ui.dp(this, 24));
            content.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            return;
        }

        appendNextPage();
    }

    private void appendNextPage() {
        if (loadMoreFooter != null) {
            content.removeView(loadMoreFooter);
            loadMoreFooter = null;
        }
        int end = Math.min(activeFiltered.size(), renderedCount + PAGE_SIZE);
        for (int i = renderedCount; i < end; i++) {
            content.addView(buildHistoryCard(activeFiltered.get(i)),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        renderedCount = end;

        TextView footer;
        if (renderedCount < activeFiltered.size()) {
            footer = Ui.label(this,
                    getString(R.string.simple_history_load_more, renderedCount, activeFiltered.size()),
                    12.5f, ZhihuReviewCardView.zhihuBlue(this), true);
            Ui.clickable(footer, Async.click(this::appendNextPage));
        } else if (loadingMoreProjects) {
            footer = Ui.label(this,
                    getString(R.string.simple_history_loading_more_projects),
                    12f, ZhihuReviewCardView.zhihuMuted(this), false);
        } else if (cappedAtLimit && FILTER_ALL.equals(selectedFilter)) {
            footer = Ui.label(this,
                    getString(R.string.simple_history_cap_reached, renderedCount, MAX_HISTORY_ITEMS),
                    12f, ZhihuReviewCardView.zhihuMuted(this), false);
        } else {
            footer = Ui.label(this,
                    getString(R.string.simple_history_all_shown, renderedCount),
                    12f, ZhihuReviewCardView.zhihuMuted(this), false);
        }
        footer.setGravity(Gravity.CENTER);
        footer.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 12));
        content.addView(footer, Ui.lp(Ui.MATCH, Ui.WRAP));
        loadMoreFooter = footer;
    }

    private void maybeAppendMoreOnScroll() {
        if (renderedCount >= activeFiltered.size()) return;
        if (scroll == null || content == null) return;
        int remaining = content.getHeight() - (scroll.getScrollY() + scroll.getHeight());
        if (remaining <= Ui.dp(this, 360)) {
            appendNextPage();
        }
    }

    private View buildScopeBar() {
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        String label = allProjectsScope
                ? getString(R.string.picker_all_projects) + " ▾"
                : ("#" + (scopeProjectName.isEmpty() ? scopeProjectId : scopeProjectName) + " ▾");
        TextView pill = Ui.oneLine(Ui.mediumLabel(this, label, 12.5f,
                ZhihuReviewCardView.zhihuBlue(this)));
        pill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(this), 0, this, 999));
        pill.setPadding(Ui.dp(this, 12), Ui.dp(this, 5.5f), Ui.dp(this, 12), Ui.dp(this, 5.5f));
        pill.setContentDescription(getString(R.string.simple_scope_switch_desc));
        Ui.clickable(pill, Async.click(this::openScopePicker));
        row.addView(pill, Ui.lp(Ui.WRAP, Ui.WRAP));
        return row;
    }

    private View buildFilterStrip() {
        int allCount = entries.size();
        int reviewCount = 0;
        int decisionCount = 0;
        int assignedCount = 0;
        int replyCount = 0;
        for (HistoryEntry e : entries) {
            if (FILTER_REVIEW.equals(e.kind)) reviewCount++;
            else if (FILTER_DECISION.equals(e.kind)) decisionCount++;
            else if (FILTER_ASSIGNED.equals(e.kind)) assignedCount++;
            else if (FILTER_REPLY.equals(e.kind) || "mention".equals(e.kind)) replyCount++;
        }

        HorizontalStripScrollView strip = new HorizontalStripScrollView(this);
        LinearLayout row = Ui.row(this);
        row.setPadding(0, Ui.dp(this, 2), 0, Ui.dp(this, 2));
        addFilterChip(row, FILTER_ALL, getString(R.string.simple_history_filter_all), allCount);
        addFilterChip(row, FILTER_REVIEW, getString(R.string.simple_history_filter_review), reviewCount);
        addFilterChip(row, FILTER_DECISION, getString(R.string.simple_history_filter_decision), decisionCount);
        addFilterChip(row, FILTER_ASSIGNED, getString(R.string.simple_history_filter_assigned), assignedCount);
        addFilterChip(row, FILTER_REPLY, getString(R.string.simple_history_filter_reply), replyCount);
        strip.addView(row);
        return strip;
    }

    private void addFilterChip(LinearLayout row, String key, String label, int count) {
        boolean active = key.equals(selectedFilter);
        String text = label + " " + count;
        int fg = active ? Color.WHITE : ZhihuReviewCardView.zhihuTitle(this);
        int bg = active ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuSurface(this);
        int stroke = active ? 0 : ZhihuReviewCardView.zhihuHairline(this);

        TextView chip = Ui.oneLine(Ui.label(this, text, 12.5f, fg, active));
        chip.setBackground(Ui.rounded(bg, stroke, this, 999));
        chip.setPadding(Ui.dp(this, 12), Ui.dp(this, 6), Ui.dp(this, 12), Ui.dp(this, 6));
        Ui.clickable(chip, v -> {
            if (!key.equals(selectedFilter)) {
                selectedFilter = key;
                render();
            }
        });
        row.addView(chip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
    }

    private List<HistoryEntry> filterEntries(String filter) {
        if (FILTER_ALL.equals(filter)) return entries;
        List<HistoryEntry> out = new ArrayList<>();
        for (HistoryEntry e : entries) {
            if (FILTER_REPLY.equals(filter)) {
                if (FILTER_REPLY.equals(e.kind) || "mention".equals(e.kind)) out.add(e);
            } else if (filter.equals(e.kind)) {
                out.add(e);
            }
        }
        return out;
    }

    private View buildHistoryCard(HistoryEntry entry) {
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this),
                ZhihuReviewCardView.zhihuHairline(this),
                this, 12));
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));

        // Row 1: Kind pill + colored Outcome badge + right relative time
        LinearLayout topRow = Ui.row(this);
        topRow.setGravity(Gravity.CENTER_VERTICAL);

        topRow.addView(buildKindPill(entry.kind), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        if (!entry.outcome.isEmpty()) {
            topRow.addView(buildOutcomePill(entry.outcome), Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }

        topRow.addView(new View(this), Ui.lp(0, 1, 1f));

        String ago = Fmt.ago(this, entry.at);
        if (!ago.isEmpty()) {
            TextView timeTv = Ui.oneLine(Ui.label(this, ago, 11.5f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
            topRow.addView(timeTv, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        card.addView(topRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 2: bold title (max 2 lines)
        TextView titleTv = Ui.label(this, entry.title, 15f,
                ZhihuReviewCardView.zhihuTitle(this), true);
        titleTv.setMaxLines(2);
        titleTv.setEllipsize(TextUtils.TruncateAt.END);
        titleTv.setLineSpacing(Ui.dp(this, 2f), 1f);
        card.addView(titleTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));

        // Metadata line: muted UID (+ optional actor/who)
        String meta = buildMetaLine(entry);
        if (!meta.isEmpty()) {
            TextView metaTv = Ui.label(this, meta, 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false);
            metaTv.setMaxLines(2);
            metaTv.setEllipsize(TextUtils.TruncateAt.END);
            card.addView(metaTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
        }

        // Optional 2-line muted excerpt/body
        String snippet = SimpleFeedModel.foldExcerpt(entry.body, 180);
        if (!snippet.isEmpty()) {
            TextView bodyTv = Ui.label(this, snippet, 13f,
                    ZhihuReviewCardView.zhihuBody(this), false);
            bodyTv.setMaxLines(2);
            bodyTv.setEllipsize(TextUtils.TruncateAt.END);
            bodyTv.setLineSpacing(Ui.dp(this, 1.5f), 1f);
            card.addView(bodyTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }

        AutoApprovalUi.mountHistoryStrip(this, card, entry.projectId, entry.uid, entry.outcome, this::reload);
        if (!entry.uid.isEmpty()) {
            Runnable openEntry = () -> openDetail(entry);
            Ui.clickable(card, Async.click(openEntry));
            com.masteryip.arkstudio.ui.ActionSheet.bindLongPress(card, () -> {
                JSONObject raw = entry.rawJson != null ? entry.rawJson : new JSONObject();
                try {
                    if (raw.optString("uid", "").isEmpty()) raw.put("uid", entry.uid);
                    if (raw.optString("title", "").isEmpty()) raw.put("title", entry.title);
                    if (raw.optString("type", "").isEmpty()) raw.put("type", entry.unitType);
                    if (raw.optString("status", "").isEmpty()) raw.put("status", entry.status);
                } catch (org.json.JSONException ignored) {}
                String entryPid = !entry.projectId.isEmpty() ? entry.projectId
                        : (session == null ? "" : session.projectId);
                String entryPname = !entry.projectName.isEmpty() ? entry.projectName
                        : (session == null ? "" : session.projectName);
                if (entry.uid.toUpperCase(java.util.Locale.ROOT).startsWith("RG-")) {
                    NodeMenu.showForReviewGroup(this, entryPid, entryPname, raw, openEntry, this::reload);
                } else {
                    NodeMenu.showForProject(this, entryPid, entryPname, raw, true, openEntry, null, this::reload);
                }
            });
        }
        return card;
    }

    private TextView buildKindPill(String kind) {
        boolean dark = Ui.isDark(this);
        String label;
        int fg;
        int bg;
        switch (kind) {
            case FILTER_DECISION:
                label = getString(R.string.simple_history_kind_decision);
                fg = dark ? 0xFFA78BFA : 0xFF7C3AED;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            case FILTER_ASSIGNED:
                label = getString(R.string.simple_history_kind_assigned);
                fg = dark ? 0xFF38BDF8 : 0xFF0284C7;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            case "mention":
                label = getString(R.string.simple_history_kind_mention);
                fg = dark ? 0xFFF472B6 : 0xFFDB2777;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            case FILTER_REPLY:
                label = getString(R.string.simple_history_kind_reply);
                fg = dark ? 0xFF34D399 : 0xFF059669;
                bg = ColorUtils.setAlphaComponent(fg, dark ? 44 : 22);
                break;
            default:
                label = getString(R.string.simple_history_kind_review);
                fg = ZhihuReviewCardView.zhihuBlue(this);
                bg = ZhihuReviewCardView.zhihuBlueSoft(this);
                break;
        }
        return pill(label, fg, bg);
    }

    private TextView buildOutcomePill(String outcome) {
        String label;
        int fg;
        int bg;
        switch (outcome) {
            case "accepted":
                label = getString(R.string.simple_history_outcome_accepted);
                fg = Ui.ok(this);
                bg = Ui.okSoft(this);
                break;
            case "sent-back":
                label = getString(R.string.simple_history_outcome_sent_back);
                fg = Ui.warn(this);
                bg = Ui.warnSoft(this);
                break;
            case "decided":
                label = getString(R.string.simple_history_outcome_decided);
                fg = ZhihuReviewCardView.zhihuBlue(this);
                bg = ZhihuReviewCardView.zhihuBlueSoft(this);
                break;
            case "dismissed":
                label = getString(R.string.simple_history_outcome_dismissed);
                fg = ZhihuReviewCardView.zhihuMuted(this);
                bg = ZhihuReviewCardView.zhihuPillBg(this);
                break;
            case "answered":
                label = getString(R.string.simple_history_outcome_answered);
                fg = ZhihuReviewCardView.zhihuBlue(this);
                bg = ZhihuReviewCardView.zhihuBlueSoft(this);
                break;
            case "resolved":
                label = getString(R.string.simple_history_outcome_resolved);
                fg = Ui.ok(this);
                bg = Ui.okSoft(this);
                break;
            case "done":
                label = getString(R.string.simple_history_outcome_done);
                fg = Ui.ok(this);
                bg = Ui.okSoft(this);
                break;
            case "read":
                label = getString(R.string.simple_history_outcome_read);
                fg = ZhihuReviewCardView.zhihuMuted(this);
                bg = ZhihuReviewCardView.zhihuPillBg(this);
                break;
            case "cleared":
                label = getString(R.string.simple_history_outcome_cleared);
                fg = ZhihuReviewCardView.zhihuMuted(this);
                bg = ZhihuReviewCardView.zhihuPillBg(this);
                break;
            default:
                label = Labels.of(this, outcome);
                fg = ZhihuReviewCardView.zhihuMuted(this);
                bg = ZhihuReviewCardView.zhihuPillBg(this);
                break;
        }
        return pill(label, fg, bg);
    }

    private TextView pill(String text, int fg, int bg) {
        TextView tv = Ui.oneLine(Ui.mediumLabel(this, text, 11f, fg));
        tv.setBackground(Ui.rounded(bg, 0, this, 999));
        tv.setPadding(Ui.dp(this, 7), Ui.dp(this, 2), Ui.dp(this, 7), Ui.dp(this, 2));
        return tv;
    }

    private String buildMetaLine(HistoryEntry entry) {
        StringBuilder sb = new StringBuilder();
        if (allProjectsScope && !entry.projectName.isEmpty()) {
            sb.append("#").append(entry.projectName);
        }
        if (!entry.uid.isEmpty()) {
            if (sb.length() > 0) sb.append("  ·  ");
            sb.append(entry.uid);
        }
        if (!entry.unitType.isEmpty()) {
            if (sb.length() > 0) sb.append("  ·  ");
            sb.append(Labels.of(this, entry.unitType));
        }
        if (!entry.who.isEmpty()) {
            if (sb.length() > 0) sb.append("  ·  ");
            sb.append(entry.who);
        }
        return sb.toString();
    }

    private void openDetail(HistoryEntry entry) {
        if (entry == null || entry.uid.isEmpty()) return;
        String feedKind;
        switch (entry.kind) {
            case FILTER_DECISION:
                feedKind = SimpleFeedModel.KIND_DECISION;
                break;
            case FILTER_ASSIGNED:
                feedKind = SimpleFeedModel.KIND_ASSIGNED;
                break;
            case "mention":
                feedKind = SimpleFeedModel.KIND_MENTION;
                break;
            case FILTER_REPLY:
                feedKind = SimpleFeedModel.KIND_REPLY;
                break;
            default:
                feedKind = SimpleFeedModel.KIND_ACCEPTANCE;
                break;
        }
        String projId = !entry.projectId.isEmpty() ? entry.projectId
                : (session == null ? "" : session.projectId);
        String projName = !entry.projectName.isEmpty() ? entry.projectName
                : (session == null ? "" : session.projectName);
        SimpleFeedModel.AuthorInfo cachedAuthor = SimpleFeedCache.cachedUnitAuthor(projId, entry.uid);
        String initialAuthorLabel = "";
        if (cachedAuthor != null) {
            initialAuthorLabel = cachedAuthor.label;
        } else if (entry.who != null && entry.who.contains("/")
                && !SimpleFeedModel.isGenericAgentLabel(entry.who)) {
            initialAuthorLabel = entry.who;
        }
        SimpleFeedModel.FeedItem feedItem = new SimpleFeedModel.FeedItem(
                entry.uid,
                SimpleFeedModel.TargetKind.UNIT,
                entry.uid,
                "",
                "",
                projId,
                projName,
                entry.title,
                "",
                entry.body,
                SimpleFeedModel.foldExcerpt(entry.body, 220),
                feedKind,
                entry.kind,
                entry.unitType,
                entry.status,
                false,
                Collections.emptyList(),
                initialAuthorLabel,
                entry.at,
                0,
                0,
                entry.rawJson,
                null);
        boolean jumpComment = FILTER_REPLY.equals(entry.kind) || "mention".equals(entry.kind);
        long cid = jumpComment ? com.masteryip.arkstudio.model.SimpleCommentModel.extractCommentId(entry.rawJson, "") : -1L;
        startActivity(jumpComment ? SimpleFeedDetailActivity.intentWithAction(this, feedItem, "", true, cid) : SimpleFeedDetailActivity.intent(this, feedItem));
    }

    private static String firstNonEmpty(String... values) {
        if (values == null) return "";
        for (String v : values) {
            if (v != null) {
                String trimmed = v.trim();
                if (!trimmed.isEmpty() && !"null".equalsIgnoreCase(trimmed)) {
                    return trimmed;
                }
            }
        }
        return "";
    }
}
