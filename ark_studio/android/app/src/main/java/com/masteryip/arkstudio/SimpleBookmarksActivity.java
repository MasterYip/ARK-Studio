/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.graphics.Color;
import android.os.Bundle;
import android.text.InputFilter;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;
import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.NodeMarkers;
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
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;

/**
 * Simple Mode Me tab -> Bookmarks screen showing all nodes saved in custom bookmark folders
 * ({@code marker:<folderName>}) or built-in default icon markers, with layered folder filter chips,
 * inline folder creation, and 1-tap per-card folder editing (T-0358).
 */
public class SimpleBookmarksActivity extends BaseActivity {
    private static final String FILTER_ALL = "all";
    private static final String FILTER_FOLDER_PREFIX = "folder:";
    private static final String UNITS_PATH = "/api/units?limit=500&slim=1&sort=updated";
    private static final String BOOTSTRAP_PATH = "/api/bootstrap";
    private static final int DEFAULT_MARKER_COLOR = 0xFFF59E0B;
    private static final int CUSTOM_FOLDER_ACCENT = 0xFF6366F1;
    private static final int MAX_ALL_PROJECTS = 24;
    private static final int PAGE_SIZE = 20;

    private static final class BookmarkEntry {
        final String projectId;
        final String projectName;
        final String uid;
        final String title;
        final String unitType;
        final String status;
        final String body;
        final String author;
        final String updatedAt;
        final long timestampMs;
        final List<String> tags;
        final JSONObject rawJson;

        BookmarkEntry(String projectId, String projectName, String uid, String title,
                      String unitType, String status, String body,
                      String author, String updatedAt, List<String> tags, JSONObject rawJson) {
            this.projectId = projectId == null ? "" : projectId.trim();
            String cleanProjName = projectName == null ? "" : projectName.trim();
            this.projectName = cleanProjName.isEmpty() ? this.projectId : cleanProjName;
            this.uid = uid == null ? "" : uid.trim();
            String cleanTitle = title == null ? "" : title.trim();
            this.title = cleanTitle.isEmpty() ? this.uid : cleanTitle;
            this.unitType = unitType == null ? "" : unitType.trim();
            this.status = status == null ? "" : status.trim();
            this.body = body == null ? "" : body.trim();
            this.author = author == null ? "" : author.trim();
            this.updatedAt = updatedAt == null ? "" : updatedAt.trim();
            this.timestampMs = SimpleFeedModel.parseTimestampMs(this.updatedAt);
            this.tags = tags == null ? Collections.emptyList() : Collections.unmodifiableList(tags);
            this.rawJson = rawJson;
        }

        BookmarkEntry withTags(List<String> nextTags) {
            return new BookmarkEntry(projectId, projectName, uid, title, unitType, status,
                    body, author, updatedAt, nextTags, rawJson);
        }
    }

    private static final class LoadResult {
        final List<BookmarkEntry> items;
        final List<NodeMarkers.Group> groups;

        LoadResult(List<BookmarkEntry> items, List<NodeMarkers.Group> groups) {
            this.items = items;
            this.groups = groups;
        }
    }

    private List<BookmarkEntry> items = Collections.emptyList();
    private List<BookmarkEntry> activeFiltered = Collections.emptyList();
    private int renderedCount;
    private TextView loadMoreFooter;
    private List<NodeMarkers.Group> groups = NodeMarkers.defaults();
    private List<String> customFolders = Collections.emptyList();
    private String selectedFilter = FILTER_ALL;
    private boolean allProjectsScope;
    private String scopeProjectId = "";
    private String scopeProjectName = "";
    private int loadGeneration;
    private boolean hasLoaded;
    private boolean fetching;
    private long lastMutationVersion;

    static Intent intent(Context c) {
        return new Intent(c, SimpleBookmarksActivity.class);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        buildFrame(getString(R.string.simple_me_bookmarks_title), true);
        allProjectsScope = UiModeStore.isAllProjectsScope(this, session);
        scopeProjectId = session == null ? "" : session.projectId;
        scopeProjectName = session == null ? "" : session.projectName;
        updateScopeSubtitle();
        addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> refreshNow());
        applyZhihuChrome();
        scroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> maybeAppendMoreOnScroll());
        lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;

        SimpleFeedCache.init(this);
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(session);
        if (warm != null && warm.boot != null) {
            groups = parseMarkerGroups(warm.boot);
        }
        customFolders = UiModeStore.loadCustomBookmarkFolders(this, session);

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

    private void showSkeletonAndLoad(boolean forceFresh) {
        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(this, 24));
        content.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(this, 6),
                Ui.lp(Ui.MATCH, Ui.WRAP));
        loadBookmarks(forceFresh);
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

    private void showCreateFolderDialog() {
        LinearLayout box = Ui.column(this);
        box.setPadding(Ui.dp(this, 20), Ui.dp(this, 10), Ui.dp(this, 20), Ui.dp(this, 4));
        EditText input = new EditText(this);
        input.setHint(R.string.simple_marker_new_folder_hint);
        input.setSingleLine(true);
        input.setTextColor(Ui.text(this));
        input.setHintTextColor(Ui.muted(this));
        input.setFilters(new InputFilter[] {new InputFilter.LengthFilter(NodeMarkers.MAX_FOLDER_NAME_LENGTH + 4)});
        box.addView(input, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView errTv = Ui.label(this, "", 12f, Ui.danger(this), false);
        errTv.setVisibility(View.GONE);
        box.addView(errTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));

        android.app.AlertDialog dlg = new ArkDialogs.Platform(this)
                .setTitle(R.string.simple_marker_new_folder)
                .setView(box)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.simple_marker_create_only, null)
                .create();
        dlg.setOnShowListener(d -> {
            android.widget.Button ok = dlg.getButton(android.app.AlertDialog.BUTTON_POSITIVE);
            ok.setOnClickListener(v -> {
                NodeMarkers.FolderValidation res = NodeMarkers.validateFolderName(
                        input.getText().toString(), groups);
                if (!res.valid) {
                    errTv.setText(MarkerPickerSheet.validationMessage(this, res.error));
                    errTv.setVisibility(View.VISIBLE);
                    return;
                }
                customFolders = UiModeStore.rememberCustomBookmarkFolder(this, session, res.name);
                selectedFilter = FILTER_FOLDER_PREFIX + res.name;
                dlg.dismiss();
                toast(getString(R.string.simple_bookmarks_folder_created, res.name));
                render();
            });
        });
        dlg.show();
    }

    @Override
    protected void onResume() {
        super.onResume();
        if (!ready()) return;
        if (hasLoaded && SimpleFeedDetailActivity.mutationVersion != lastMutationVersion) {
            lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            loadBookmarks(true);
        }
    }

    @Override
    protected void reload() {
        loadBookmarks(true);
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

    private void loadBookmarks(boolean forceFresh) {
        if (fetching || api == null || session == null) return;
        fetching = true;
        final int ticket = ++loadGeneration;
        final boolean allScope = allProjectsScope;
        final String singlePid = scopeProjectId.isEmpty() ? session.projectId : scopeProjectId;
        final String singlePname = scopeProjectName.isEmpty() ? session.projectName : scopeProjectName;
        final ArkClient bounded = api.copyWithTimeouts(6000, 14000);
        final SimpleFeedCache.Snapshot warmSnap = SimpleFeedCache.peekFast(session);
        final JSONObject cachedBoot = warmSnap == null ? null : warmSnap.boot;

        Async.run(this, () -> fetchBookmarksForScope(bounded, allScope, singlePid, singlePname, cachedBoot, forceFresh), data -> {
            if (ticket != loadGeneration) return;
            fetching = false;
            hasLoaded = true;
            lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            if (data != null) {
                items = data.items;
                groups = data.groups;
                syncDiscoveredFolders();
                if (!isValidFilter(selectedFilter)) {
                    selectedFilter = FILTER_ALL;
                }
            }
            doneRefreshing();
            render();
        }, err -> {
            if (ticket != loadGeneration) return;
            fetching = false;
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

    private void syncDiscoveredFolders() {
        Set<String> discovered = new LinkedHashSet<>();
        for (BookmarkEntry e : items) {
            discovered.addAll(NodeMarkers.extractCustomFolders(e.tags, groups));
        }
        customFolders = UiModeStore.mergeCustomBookmarkFolders(this, session, discovered, groups);
    }

    private boolean isValidFilter(String filter) {
        if (FILTER_ALL.equals(filter)) return true;
        if (filter != null && filter.startsWith(FILTER_FOLDER_PREFIX)) {
            String folderName = filter.substring(FILTER_FOLDER_PREFIX.length());
            return customFolders.contains(folderName);
        }
        return containsGroup(groups, filter);
    }

    private LoadResult fetchBookmarksForScope(
            ArkClient bounded, boolean allScope, String singlePid, String singlePname,
            JSONObject cachedBoot, boolean forceFresh) throws Exception {
        LinkedHashMap<String, String> projects = new LinkedHashMap<>();
        if (allScope) {
            projects.putAll(SimpleFeedCache.resolveActiveProjects(bounded, session));
        }
        if (projects.isEmpty() && !singlePid.isEmpty()) {
            projects.put(singlePid, singlePname.isEmpty() ? singlePid : singlePname);
        }

        if (projects.size() <= 1) {
            String pid = singlePid;
            String pname = singlePname;
            if (!projects.isEmpty()) {
                Map.Entry<String, String> only = projects.entrySet().iterator().next();
                pid = only.getKey();
                pname = only.getValue();
            }
            JSONObject bootHint = (session != null && pid.equals(session.projectId)) ? cachedBoot : null;
            return fetchOneProject(bounded, pid, pname, bootHint, forceFresh, true, true);
        }

        List<Future<LoadResult>> futures = new ArrayList<>();
        int dispatched = 0;
        for (Map.Entry<String, String> e : projects.entrySet()) {
            if (dispatched++ >= MAX_ALL_PROJECTS) break;
            final String pid = e.getKey();
            final String pname = e.getValue();
            final JSONObject bootHint = (session != null && pid.equals(session.projectId)) ? cachedBoot : null;
            futures.add(SimpleFeedCache.submit(() -> fetchOneProject(bounded, pid, pname, bootHint, forceFresh, false, false)));
        }

        List<BookmarkEntry> mergedItems = new ArrayList<>();
        LinkedHashMap<String, NodeMarkers.Group> mergedGroups = new LinkedHashMap<>();
        for (NodeMarkers.Group def : NodeMarkers.defaults()) {
            mergedGroups.put(def.id, def);
        }
        for (Future<LoadResult> fut : futures) {
            try {
                LoadResult part = fut.get(20, TimeUnit.SECONDS);
                if (part == null) continue;
                if (part.items != null) mergedItems.addAll(part.items);
                if (part.groups != null) {
                    for (NodeMarkers.Group g : part.groups) {
                        if (g != null && !g.id.isEmpty()) {
                            mergedGroups.put(g.id, mergeMarkerGroup(mergedGroups.get(g.id), g));
                        }
                    }
                }
            } catch (TimeoutException ignored) {
                fut.cancel(true);
            } catch (ExecutionException e) {
                Exception cause = unwrap(e);
                if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                    throw cause;
                }
            }
        }
        sortBookmarks(mergedItems);
        return new LoadResult(mergedItems, new ArrayList<>(mergedGroups.values()));
    }

    private LoadResult fetchOneProject(
            ArkClient bounded, String pid, String pname, JSONObject cachedBoot,
            boolean forceFresh, boolean failFast, boolean parallelSubRequests) throws Exception {
        ArkClient scoped = (pid == null || pid.isEmpty()) ? bounded : bounded.forProject(pid);
        JSONObject unitsResp = null;
        JSONObject bootResp = cachedBoot;

        if (parallelSubRequests) {
            Future<JSONObject> unitsFut = SimpleFeedCache.submit(() ->
                    forceFresh ? scoped.getFresh(UNITS_PATH) : scoped.get(UNITS_PATH));
            Future<JSONObject> bootFut = SimpleFeedCache.submit(() -> {
                if (!forceFresh && cachedBoot != null) {
                    return cachedBoot;
                }
                try {
                    return forceFresh ? scoped.getFresh(BOOTSTRAP_PATH) : scoped.get(BOOTSTRAP_PATH);
                } catch (ApiException e) {
                    if (e.isSignedOut()) throw e;
                    return cachedBoot;
                }
            });
            try {
                unitsResp = unitsFut.get(20, TimeUnit.SECONDS);
            } catch (TimeoutException ignored) {
                unitsFut.cancel(true);
            } catch (ExecutionException e) {
                Exception cause = unwrap(e);
                if (failFast || (cause instanceof ApiException && ((ApiException) cause).isSignedOut())) {
                    throw cause;
                }
            }
            try {
                JSONObject fetchedBoot = bootFut.get(20, TimeUnit.SECONDS);
                if (fetchedBoot != null) bootResp = fetchedBoot;
            } catch (TimeoutException ignored) {
                bootFut.cancel(true);
            } catch (ExecutionException e) {
                Exception cause = unwrap(e);
                if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                    throw cause;
                }
            }
        } else {
            try {
                unitsResp = forceFresh ? scoped.getFresh(UNITS_PATH) : scoped.get(UNITS_PATH);
            } catch (ApiException e) {
                if (failFast || e.isSignedOut()) throw e;
            }
            if (forceFresh || cachedBoot == null) {
                try {
                    JSONObject fetchedBoot = forceFresh ? scoped.getFresh(BOOTSTRAP_PATH) : scoped.get(BOOTSTRAP_PATH);
                    if (fetchedBoot != null) bootResp = fetchedBoot;
                } catch (ApiException e) {
                    if (e.isSignedOut()) throw e;
                }
            }
        }

        List<NodeMarkers.Group> resolvedGroups = parseMarkerGroups(bootResp);
        List<BookmarkEntry> marked = parseMarkedUnits(pid, pname, unitsResp);
        return new LoadResult(marked, resolvedGroups);
    }

    private static NodeMarkers.Group mergeMarkerGroup(NodeMarkers.Group base, NodeMarkers.Group incoming) {
        if (base == null) return incoming;
        if (incoming == null) return base;
        LinkedHashMap<String, NodeMarkers.Marker> byId = new LinkedHashMap<>();
        for (NodeMarkers.Marker m : base.markers) byId.put(m.id, m);
        for (NodeMarkers.Marker m : incoming.markers) byId.putIfAbsent(m.id, m);
        String name = !base.customName.isEmpty() ? base.customName : incoming.customName;
        return new NodeMarkers.Group(base.id, name, base.exclusive, new ArrayList<>(byId.values()));
    }

    private static void sortBookmarks(List<BookmarkEntry> list) {
        list.sort((a, b) -> {
            int cmp = Long.compare(b.timestampMs, a.timestampMs);
            if (cmp != 0) return cmp;
            return b.updatedAt.compareTo(a.updatedAt);
        });
    }

    private static Exception unwrap(ExecutionException e) {
        Throwable cause = e.getCause();
        if (cause instanceof Exception) return (Exception) cause;
        return e;
    }

    private static List<NodeMarkers.Group> parseMarkerGroups(JSONObject boot) {
        if (boot == null) return NodeMarkers.defaults();
        JSONObject proj = boot.optJSONObject("project");
        JSONObject settings = proj == null ? null : proj.optJSONObject("settings");
        if (settings == null) settings = boot.optJSONObject("settings");
        JSONObject markers = settings == null ? null : settings.optJSONObject("markers");
        return NodeMarkers.parseGroups(markers);
    }

    private static List<BookmarkEntry> parseMarkedUnits(String pid, String pname, JSONObject resp) {
        if (resp == null) return Collections.emptyList();
        JSONArray arr = resp.optJSONArray("items");
        if (arr == null) arr = resp.optJSONArray("units");
        if (arr == null) return Collections.emptyList();

        List<BookmarkEntry> out = new ArrayList<>();
        for (int i = 0; i < arr.length(); i++) {
            JSONObject u = arr.optJSONObject(i);
            if (u == null) continue;
            List<String> tags = NodeMarkers.tagsFromJson(u);
            if (!NodeMarkers.hasAnyMarker(tags)) continue;
            String uid = u.optString("uid", "").trim();
            if (uid.isEmpty()) continue;
            MarkerPickerSheet.rememberTags(pid, uid, tags);
            String title = u.optString("title", "").trim();
            String type = u.optString("type", "").trim();
            String status = u.optString("status", "").trim();
            String body = firstNonEmpty(
                    u.optString("excerpt_plain"),
                    u.optString("excerpt"),
                    u.optString("body"),
                    u.optString("review_note"));
            String author = SimpleFeedModel.extractListRowAuthor(u);
            if (author.isEmpty()) {
                SimpleFeedModel.AuthorInfo cachedAuthor = SimpleFeedCache.cachedUnitAuthor(pid, uid);
                if (cachedAuthor != null && !cachedAuthor.label.isEmpty()) {
                    author = cachedAuthor.label;
                }
            }
            String updatedAt = firstNonEmpty(u.optString("updated_at"), u.optString("created_at"));
            out.add(new BookmarkEntry(pid, pname, uid, title, type, status, body, author, updatedAt, tags, u));
        }
        sortBookmarks(out);
        return out;
    }

    private static boolean containsGroup(List<NodeMarkers.Group> list, String groupId) {
        if (list == null || groupId == null) return false;
        for (NodeMarkers.Group g : list) {
            if (groupId.equals(g.id)) return true;
        }
        return false;
    }

    private boolean isZhLocale() {
        android.os.LocaleList locales = getResources().getConfiguration().getLocales();
        Locale loc = locales.isEmpty() ? Locale.getDefault() : locales.get(0);
        return loc != null && "zh".equalsIgnoreCase(loc.getLanguage());
    }

    private void render() {
        content.removeAllViews();
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 28));
        loadMoreFooter = null;
        renderedCount = 0;
        boolean isZh = isZhLocale();

        content.addView(buildScopeBar(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        content.addView(buildFilterStrip(isZh), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        activeFiltered = filterItems(selectedFilter);
        if (activeFiltered.isEmpty()) {
            LinearLayout emptyBox = Ui.column(this);
            emptyBox.setGravity(Gravity.CENTER_HORIZONTAL);
            emptyBox.setPadding(Ui.dp(this, 24), Ui.dp(this, 56), Ui.dp(this, 24), Ui.dp(this, 24));
            String primary = items.isEmpty()
                    ? getString(R.string.simple_bookmarks_empty)
                    : getString(R.string.simple_bookmarks_empty_filter);
            TextView titleTv = Ui.label(this, primary, 14.5f, ZhihuReviewCardView.zhihuMuted(this), true);
            titleTv.setGravity(Gravity.CENTER);
            emptyBox.addView(titleTv, Ui.lp(Ui.WRAP, Ui.WRAP));
            if (items.isEmpty()) {
                TextView hintTv = Ui.label(this, getString(R.string.simple_bookmarks_empty_hint),
                        12.5f, ZhihuReviewCardView.zhihuMuted(this), false);
                hintTv.setGravity(Gravity.CENTER);
                emptyBox.addView(hintTv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 6, 0, 0));
            }
            content.addView(emptyBox, Ui.lp(Ui.MATCH, Ui.WRAP));
            return;
        }

        appendNextPage();
    }

    private void appendNextPage() {
        if (loadMoreFooter != null) {
            content.removeView(loadMoreFooter);
            loadMoreFooter = null;
        }
        boolean isZh = isZhLocale();
        int end = Math.min(activeFiltered.size(), renderedCount + PAGE_SIZE);
        for (int i = renderedCount; i < end; i++) {
            content.addView(buildBookmarkCard(activeFiltered.get(i), isZh),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
        renderedCount = end;

        TextView footer;
        if (renderedCount < activeFiltered.size()) {
            footer = Ui.label(this,
                    getString(R.string.simple_history_load_more, renderedCount, activeFiltered.size()),
                    12.5f, ZhihuReviewCardView.zhihuBlue(this), true);
            Ui.clickable(footer, Async.click(this::appendNextPage));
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
        boolean dark = Ui.isDark(this);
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
        Ui.clickable(pill, v -> openScopePicker());
        row.addView(pill, Ui.lp(Ui.WRAP, Ui.WRAP));

        View spacer = new View(this);
        row.addView(spacer, Ui.lp(0, 1, 1f));

        if (session == null || !session.isReadOnly()) {
            LinearLayout newBtn = Ui.row(this);
            newBtn.setGravity(Gravity.CENTER_VERTICAL);
            newBtn.setBackground(Ui.rounded(
                    ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 44 : 20),
                    ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 110 : 66),
                    this, 999));
            newBtn.setPadding(Ui.dp(this, 10), Ui.dp(this, 5.5f), Ui.dp(this, 11), Ui.dp(this, 5.5f));

            ImageView plusIv = new ImageView(this);
            plusIv.setImageResource(R.drawable.ic_web_plus);
            plusIv.setColorFilter(CUSTOM_FOLDER_ACCENT);
            newBtn.addView(plusIv, Ui.margins(this, Ui.dp(this, 13), Ui.dp(this, 13), 0, 0, 4, 0));

            TextView plusTv = Ui.oneLine(Ui.mediumLabel(this,
                    getString(R.string.simple_marker_new_folder), 12f, CUSTOM_FOLDER_ACCENT));
            newBtn.addView(plusTv, Ui.lp(Ui.WRAP, Ui.WRAP));
            Ui.clickable(newBtn, v -> showCreateFolderDialog());
            row.addView(newBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        return row;
    }

    private View buildFilterStrip(boolean isZh) {
        HorizontalStripScrollView strip = new HorizontalStripScrollView(this);
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(0, Ui.dp(this, 2), 0, Ui.dp(this, 2));

        // 1. All
        addFilterChip(row, FILTER_ALL, getString(R.string.graph_all), items.size());

        // 2. Custom bookmark folders (with folder icon & indigo accent)
        if (!customFolders.isEmpty()) {
            for (String folder : customFolders) {
                int count = countInCustomFolder(folder);
                addCustomFolderChip(row, folder, count);
            }
            View div = new View(this);
            div.setBackgroundColor(ZhihuReviewCardView.zhihuHairline(this));
            row.addView(div, Ui.margins(this, Ui.dp(this, 1), Ui.dp(this, 18), 2, 0, 10, 0));
        }

        // 3. Built-in default icon groups
        for (NodeMarkers.Group g : groups) {
            int count = countInGroup(g.id);
            String label = NodeMarkers.groupDisplayName(g, isZh);
            addFilterChip(row, g.id, label, count);
        }
        strip.addView(row);
        return strip;
    }

    private int countInCustomFolder(String folderName) {
        int count = 0;
        for (BookmarkEntry e : items) {
            if (NodeMarkers.hasCustomFolder(e.tags, folderName)) {
                count++;
            }
        }
        return count;
    }

    private int countInGroup(String groupId) {
        int count = 0;
        for (BookmarkEntry e : items) {
            if (NodeMarkers.hasMarkerInGroup(e.tags, groups, groupId)) {
                count++;
            }
        }
        return count;
    }

    private void addCustomFolderChip(LinearLayout row, String folderName, int count) {
        boolean dark = Ui.isDark(this);
        String key = FILTER_FOLDER_PREFIX + folderName;
        boolean active = key.equals(selectedFilter);
        int fg = active ? Color.WHITE : CUSTOM_FOLDER_ACCENT;
        int bg = active ? CUSTOM_FOLDER_ACCENT
                : ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 34 : 16);
        int stroke = active ? CUSTOM_FOLDER_ACCENT
                : ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 92 : 52);

        LinearLayout chip = Ui.row(this);
        chip.setGravity(Gravity.CENTER_VERTICAL);
        chip.setBackground(Ui.rounded(bg, stroke, this, 999));
        chip.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 11), Ui.dp(this, 6));

        ImageView iv = new ImageView(this);
        iv.setImageResource(R.drawable.ic_web_folder);
        iv.setColorFilter(fg);
        chip.addView(iv, Ui.margins(this, Ui.dp(this, 13), Ui.dp(this, 13), 0, 0, 5, 0));

        TextView tv = Ui.oneLine(Ui.label(this, folderName + " " + count, 12.5f, fg, active));
        chip.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));

        Ui.clickable(chip, v -> {
            if (!key.equals(selectedFilter)) {
                selectedFilter = key;
                render();
            }
        });
        if (count == 0) {
            chip.setOnLongClickListener(v -> {
                new ArkDialogs.Platform(this)
                        .setMessage(getString(R.string.simple_bookmarks_remove_empty_folder, folderName))
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.delete, (d, which) -> {
                            customFolders = UiModeStore.removeCustomBookmarkFolder(this, session, folderName);
                            if (key.equals(selectedFilter)) selectedFilter = FILTER_ALL;
                            toast(getString(R.string.simple_bookmarks_folder_removed, folderName));
                            render();
                        })
                        .show();
                return true;
            });
        }
        row.addView(chip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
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

    private List<BookmarkEntry> filterItems(String filter) {
        if (FILTER_ALL.equals(filter)) return items;
        List<BookmarkEntry> out = new ArrayList<>();
        if (filter != null && filter.startsWith(FILTER_FOLDER_PREFIX)) {
            String folderName = filter.substring(FILTER_FOLDER_PREFIX.length());
            for (BookmarkEntry e : items) {
                if (NodeMarkers.hasCustomFolder(e.tags, folderName)) {
                    out.add(e);
                }
            }
            return out;
        }
        for (BookmarkEntry e : items) {
            if (NodeMarkers.hasMarkerInGroup(e.tags, groups, filter)) {
                out.add(e);
            }
        }
        return out;
    }

    private void applyUpdatedTagsLocally(BookmarkEntry target, List<String> nextTags) {
        List<BookmarkEntry> nextItems = new ArrayList<>(items.size());
        for (BookmarkEntry e : items) {
            if (e.uid.equals(target.uid) && e.projectId.equals(target.projectId)) {
                if (NodeMarkers.hasAnyMarker(nextTags)) {
                    nextItems.add(e.withTags(nextTags));
                }
            } else {
                nextItems.add(e);
            }
        }
        items = nextItems;
        syncDiscoveredFolders();
        if (!isValidFilter(selectedFilter)) {
            selectedFilter = FILTER_ALL;
        }
        render();
    }

    private View buildBookmarkCard(BookmarkEntry entry, boolean isZh) {
        boolean dark = Ui.isDark(this);
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this),
                ZhihuReviewCardView.zhihuHairline(this),
                this, 14));
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));

        // Row 1: Custom folder pills + built-in marker badges + unit type + right time & edit button
        LinearLayout topRow = Ui.row(this);
        topRow.setGravity(Gravity.CENTER_VERTICAL);

        HorizontalStripScrollView badgeScroll = new HorizontalStripScrollView(this);
        LinearLayout badgesRow = Ui.row(this);
        badgesRow.setGravity(Gravity.CENTER_VERTICAL);

        List<NodeMarkers.Marker> active = NodeMarkers.activeMarkers(entry.tags, groups);
        boolean compactBuiltIn = active.size() > 3;
        for (NodeMarkers.Marker m : active) {
            if (NodeMarkers.isCustomFolder(m)) {
                int bg = ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 48 : 22);
                LinearLayout pill = Ui.row(this);
                pill.setGravity(Gravity.CENTER_VERTICAL);
                pill.setBackground(Ui.rounded(bg,
                        ColorUtils.setAlphaComponent(CUSTOM_FOLDER_ACCENT, dark ? 95 : 46),
                        this, 999));
                pill.setPadding(Ui.dp(this, 7.5f), Ui.dp(this, 2.5f), Ui.dp(this, 8), Ui.dp(this, 2.5f));
                ImageView fIv = new ImageView(this);
                fIv.setImageResource(R.drawable.ic_web_folder);
                fIv.setColorFilter(CUSTOM_FOLDER_ACCENT);
                pill.addView(fIv, Ui.margins(this, Ui.dp(this, 11.5f), Ui.dp(this, 11.5f), 0, 0, 4, 0));
                TextView fTv = Ui.oneLine(Ui.mediumLabel(this, m.id, 11.5f, CUSTOM_FOLDER_ACCENT));
                pill.addView(fTv, Ui.lp(Ui.WRAP, Ui.WRAP));
                badgesRow.addView(pill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
            } else {
                int color = NodeMarkers.parseHexColor(m.colorHex, DEFAULT_MARKER_COLOR);
                int bg = ColorUtils.setAlphaComponent(color, dark ? 44 : 26);
                String labelText = compactBuiltIn
                        ? m.glyph
                        : (m.glyph + " " + NodeMarkers.markerDisplayName(m, isZh));
                TextView badge = Ui.oneLine(Ui.mediumLabel(this, labelText, 11.5f, color));
                badge.setBackground(Ui.rounded(bg, 0, this, 999));
                badge.setPadding(Ui.dp(this, compactBuiltIn ? 6.5f : 7.5f), Ui.dp(this, 2.5f),
                        Ui.dp(this, compactBuiltIn ? 6.5f : 7.5f), Ui.dp(this, 2.5f));
                badgesRow.addView(badge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
            }
        }

        if (!entry.unitType.isEmpty()) {
            TextView typePill = Ui.oneLine(Ui.mediumLabel(this, Labels.of(this, entry.unitType),
                    11f, ZhihuReviewCardView.zhihuMuted(this)));
            typePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
            typePill.setPadding(Ui.dp(this, 7), Ui.dp(this, 2.5f), Ui.dp(this, 7), Ui.dp(this, 2.5f));
            badgesRow.addView(typePill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        FeedLinePill.attachCard(this, badgesRow,
                com.masteryip.arkstudio.model.feed.FeedResearchLines.fromTagList(entry.tags), null, 0, 6);

        badgeScroll.addView(badgesRow);
        topRow.addView(badgeScroll, Ui.lp(0, Ui.WRAP, 1f));

        String ago = Fmt.ago(this, entry.updatedAt);
        if (!ago.isEmpty()) {
            TextView timeTv = Ui.oneLine(Ui.label(this, ago, 11.5f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
            topRow.addView(timeTv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }

        if (!entry.uid.isEmpty()) {
            int starTint = active.isEmpty() ? ZhihuReviewCardView.zhihuMuted(this)
                    : NodeMarkers.parseHexColor(active.get(0).colorHex, DEFAULT_MARKER_COLOR);
            ImageView editStar = new ImageView(this);
            editStar.setImageResource(R.drawable.ic_zhihu_star_filled);
            editStar.setColorFilter(starTint);
            editStar.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
            editStar.setPadding(Ui.dp(this, 6), Ui.dp(this, 4), Ui.dp(this, 2), Ui.dp(this, 4));
            editStar.setContentDescription(getString(R.string.simple_bookmarks_edit_folders));
            String entryPid = !entry.projectId.isEmpty() ? entry.projectId
                    : (session == null ? "" : session.projectId);
            Ui.clickable(editStar, v -> MarkerPickerSheet.show(
                    this, entryPid, entry.uid, entry.tags,
                    nextTags -> applyUpdatedTagsLocally(entry, nextTags)));
            topRow.addView(editStar, Ui.margins(this, Ui.dp(this, 28), Ui.dp(this, 28), 4, 0, 0, 0));
        }
        card.addView(topRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 2: bold title (2 lines max) + muted UID + status label
        TextView titleTv = Ui.label(this, entry.title, 15f,
                ZhihuReviewCardView.zhihuTitle(this), true);
        titleTv.setMaxLines(2);
        titleTv.setEllipsize(TextUtils.TruncateAt.END);
        titleTv.setLineSpacing(Ui.dp(this, 2f), 1f);
        card.addView(titleTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));

        StringBuilder meta = new StringBuilder();
        if (allProjectsScope && !entry.projectName.isEmpty()) {
            meta.append("#").append(entry.projectName);
        }
        if (!entry.uid.isEmpty()) {
            if (meta.length() > 0) meta.append("  ·  ");
            meta.append(entry.uid);
        }
        if (!entry.status.isEmpty()) {
            if (meta.length() > 0) meta.append("  ·  ");
            meta.append(Labels.of(this, entry.status));
        }
        if (meta.length() > 0) {
            TextView metaTv = Ui.label(this, meta.toString(), 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false);
            metaTv.setMaxLines(2);
            metaTv.setEllipsize(TextUtils.TruncateAt.END);
            card.addView(metaTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
        }

        // Row 3 (optional): 2-line muted plain excerpt
        String snippet = SimpleFeedModel.foldExcerpt(entry.body, 180);
        if (!snippet.isEmpty()) {
            TextView excerptTv = Ui.label(this, snippet, 13f,
                    ZhihuReviewCardView.zhihuBody(this), false);
            excerptTv.setMaxLines(2);
            excerptTv.setEllipsize(TextUtils.TruncateAt.END);
            excerptTv.setLineSpacing(Ui.dp(this, 1.5f), 1f);
            card.addView(excerptTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }

        Ui.clickable(card, v -> openDetail(entry));
        if (!entry.uid.isEmpty()) {
            JSONObject unitObj = entry.rawJson != null ? entry.rawJson : new JSONObject();
            try {
                if (unitObj.optString("uid", "").isEmpty()) unitObj.put("uid", entry.uid);
                if (unitObj.optString("title", "").isEmpty()) unitObj.put("title", entry.title);
                if (unitObj.optString("type", "").isEmpty()) unitObj.put("type", entry.unitType);
                if (unitObj.optString("status", "").isEmpty()) unitObj.put("status", entry.status);
            } catch (org.json.JSONException ignored) {}
            String entryPid = !entry.projectId.isEmpty() ? entry.projectId
                    : (session == null ? "" : session.projectId);
            String entryPname = !entry.projectName.isEmpty() ? entry.projectName
                    : (session == null ? "" : session.projectName);
            com.masteryip.arkstudio.ui.ActionSheet.bindLongPress(card, () -> NodeMenu.showForProject(
                    this, entryPid, entryPname, unitObj, true,
                    () -> openDetail(entry), null, Links.reloadRun(this)));
        }
        return card;
    }

    private void openDetail(BookmarkEntry entry) {
        if (entry == null || entry.uid.isEmpty()) return;
        String projId = !entry.projectId.isEmpty() ? entry.projectId
                : (session == null ? "" : session.projectId);
        String projName = !entry.projectName.isEmpty() ? entry.projectName
                : (session == null ? "" : session.projectName);
        String kind = "decision".equalsIgnoreCase(entry.unitType)
                ? SimpleFeedModel.KIND_DECISION
                : SimpleFeedModel.KIND_OTHER;
        SimpleFeedModel.AuthorInfo cachedAuthor = SimpleFeedCache.cachedUnitAuthor(projId, entry.uid);
        String initialAuthorLabel = cachedAuthor != null ? cachedAuthor.label : entry.author;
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
                kind,
                "",
                entry.unitType,
                entry.status,
                false,
                Collections.emptyList(),
                initialAuthorLabel,
                entry.updatedAt,
                0,
                0,
                entry.rawJson,
                null);
        startActivity(SimpleFeedDetailActivity.intent(this, feedItem));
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
