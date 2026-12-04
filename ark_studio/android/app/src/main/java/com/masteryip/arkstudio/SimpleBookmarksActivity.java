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
import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.atomic.AtomicInteger;

/**
 * Simple Mode Me tab -> Bookmarks screen showing all nodes carrying one or more ARK markers
 * ({@code marker:*} tags), filterable by marker group with one-tap jump to
 * {@link SimpleFeedDetailActivity}.
 */
public class SimpleBookmarksActivity extends BaseActivity {
    private static final String FILTER_ALL = "all";
    private static final String UNITS_PATH = "/api/units?limit=500&slim=1&sort=updated";
    private static final String BOOTSTRAP_PATH = "/api/bootstrap";
    private static final int DEFAULT_MARKER_COLOR = 0xFFF59E0B;

    private static final AtomicInteger THREAD_SEQ = new AtomicInteger(1);
    private static final ExecutorService FETCH_POOL = Executors.newFixedThreadPool(2, r -> {
        Thread t = new Thread(r, "ark-bookmarks-net-" + THREAD_SEQ.getAndIncrement());
        t.setDaemon(true);
        return t;
    });

    private static final class BookmarkEntry {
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

        BookmarkEntry(String uid, String title, String unitType, String status, String body,
                      String author, String updatedAt, List<String> tags, JSONObject rawJson) {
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
    private List<NodeMarkers.Group> groups = NodeMarkers.defaults();
    private String selectedGroup = FILTER_ALL;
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
        if (session != null && !session.projectName.isEmpty()) {
            setSubtitle("#" + session.projectName);
        }
        addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> refreshNow());
        applyZhihuChrome();
        lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;

        // Pre-hydrate marker groups from RAM cache (zero main-thread disk I/O)
        SimpleFeedCache.init(this);
        SimpleFeedCache.Snapshot warm = SimpleFeedCache.peekFast(session);
        if (warm != null && warm.boot != null) {
            groups = parseMarkerGroups(warm.boot);
        }

        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(this, 24));
        content.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(this, 6),
                Ui.lp(Ui.MATCH, Ui.WRAP));
        loadBookmarks(false);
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
        final ArkClient bounded = api.copyWithTimeouts(6000, 14000);
        final SimpleFeedCache.Snapshot warmSnap = SimpleFeedCache.peekFast(session);
        final JSONObject cachedBoot = warmSnap == null ? null : warmSnap.boot;

        Async.run(this, () -> fetchParallel(bounded, cachedBoot, forceFresh), data -> {
            fetching = false;
            hasLoaded = true;
            lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            if (data != null) {
                items = data.items;
                groups = data.groups;
                if (!FILTER_ALL.equals(selectedGroup) && !containsGroup(groups, selectedGroup)) {
                    selectedGroup = FILTER_ALL;
                }
            }
            doneRefreshing();
            render();
        }, err -> {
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

    private LoadResult fetchParallel(ArkClient bounded, JSONObject cachedBoot, boolean forceFresh) throws Exception {
        Future<JSONObject> unitsFut = FETCH_POOL.submit(() ->
                forceFresh ? bounded.getFresh(UNITS_PATH) : bounded.get(UNITS_PATH));
        Future<JSONObject> bootFut = FETCH_POOL.submit(() -> {
            if (!forceFresh && cachedBoot != null) {
                return cachedBoot;
            }
            try {
                return forceFresh ? bounded.getFresh(BOOTSTRAP_PATH) : bounded.get(BOOTSTRAP_PATH);
            } catch (ApiException e) {
                if (e.isSignedOut()) throw e;
                return cachedBoot;
            }
        });

        JSONObject unitsResp;
        try {
            unitsResp = unitsFut.get();
        } catch (ExecutionException e) {
            throw unwrap(e);
        }

        JSONObject bootResp = cachedBoot;
        try {
            JSONObject fetchedBoot = bootFut.get();
            if (fetchedBoot != null) bootResp = fetchedBoot;
        } catch (ExecutionException e) {
            Exception cause = unwrap(e);
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw cause;
            }
        }

        List<NodeMarkers.Group> resolvedGroups = parseMarkerGroups(bootResp);
        List<BookmarkEntry> marked = parseMarkedUnits(unitsResp);
        return new LoadResult(marked, resolvedGroups);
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

    private static List<BookmarkEntry> parseMarkedUnits(JSONObject resp) {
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
            String title = u.optString("title", "").trim();
            String type = u.optString("type", "").trim();
            String status = u.optString("status", "").trim();
            String body = firstNonEmpty(
                    u.optString("excerpt_plain"),
                    u.optString("excerpt"),
                    u.optString("body"),
                    u.optString("review_note"));
            String author = firstNonEmpty(
                    u.optString("assignee_effective"),
                    u.optString("assignee"),
                    u.optString("author"));
            String updatedAt = firstNonEmpty(u.optString("updated_at"), u.optString("created_at"));
            out.add(new BookmarkEntry(uid, title, type, status, body, author, updatedAt, tags, u));
        }
        out.sort((a, b) -> {
            int cmp = Long.compare(b.timestampMs, a.timestampMs);
            if (cmp != 0) return cmp;
            return b.updatedAt.compareTo(a.updatedAt);
        });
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
        boolean isZh = isZhLocale();

        // Top horizontal filter chips: All + each marker group with counts
        content.addView(buildFilterStrip(isZh), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        List<BookmarkEntry> filtered = filterItems(selectedGroup);
        if (filtered.isEmpty()) {
            LinearLayout emptyBox = Ui.column(this);
            emptyBox.setGravity(Gravity.CENTER_HORIZONTAL);
            emptyBox.setPadding(Ui.dp(this, 24), Ui.dp(this, 60), Ui.dp(this, 24), Ui.dp(this, 24));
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

        for (BookmarkEntry entry : filtered) {
            content.addView(buildBookmarkCard(entry, isZh),
                    Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
    }

    private View buildFilterStrip(boolean isZh) {
        HorizontalStripScrollView strip = new HorizontalStripScrollView(this);
        LinearLayout row = Ui.row(this);
        row.setPadding(0, Ui.dp(this, 2), 0, Ui.dp(this, 2));

        addFilterChip(row, FILTER_ALL, getString(R.string.simple_bookmarks_filter_all), items.size());
        for (NodeMarkers.Group g : groups) {
            int count = countInGroup(g.id);
            String label = NodeMarkers.groupDisplayName(g, isZh);
            addFilterChip(row, g.id, label, count);
        }
        strip.addView(row);
        return strip;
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

    private void addFilterChip(LinearLayout row, String key, String label, int count) {
        boolean active = key.equals(selectedGroup);
        String text = label + " " + count;
        int fg = active ? Color.WHITE : ZhihuReviewCardView.zhihuTitle(this);
        int bg = active ? ZhihuReviewCardView.zhihuBlue(this) : ZhihuReviewCardView.zhihuSurface(this);
        int stroke = active ? 0 : ZhihuReviewCardView.zhihuHairline(this);

        TextView chip = Ui.oneLine(Ui.label(this, text, 12.5f, fg, active));
        chip.setBackground(Ui.rounded(bg, stroke, this, 999));
        chip.setPadding(Ui.dp(this, 12), Ui.dp(this, 6), Ui.dp(this, 12), Ui.dp(this, 6));
        Ui.clickable(chip, v -> {
            if (!key.equals(selectedGroup)) {
                selectedGroup = key;
                render();
            }
        });
        row.addView(chip, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
    }

    private List<BookmarkEntry> filterItems(String groupId) {
        if (FILTER_ALL.equals(groupId)) return items;
        List<BookmarkEntry> out = new ArrayList<>();
        for (BookmarkEntry e : items) {
            if (NodeMarkers.hasMarkerInGroup(e.tags, groups, groupId)) {
                out.add(e);
            }
        }
        return out;
    }

    private View buildBookmarkCard(BookmarkEntry entry, boolean isZh) {
        boolean dark = Ui.isDark(this);
        LinearLayout card = Ui.column(this);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(this),
                ZhihuReviewCardView.zhihuHairline(this),
                this, 12));
        card.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 12));

        // Row 1: Active marker badges + unit type badge + right relative time
        LinearLayout topRow = Ui.row(this);
        topRow.setGravity(Gravity.CENTER_VERTICAL);

        LinearLayout badgesRow = Ui.row(this);
        badgesRow.setGravity(Gravity.CENTER_VERTICAL);

        List<NodeMarkers.Marker> active = NodeMarkers.activeMarkers(entry.tags, groups);
        boolean compactMarkers = active.size() > 2;
        for (NodeMarkers.Marker m : active) {
            int color = NodeMarkers.parseHexColor(m.colorHex, DEFAULT_MARKER_COLOR);
            int bg = ColorUtils.setAlphaComponent(color, dark ? 44 : 26);
            String labelText = compactMarkers
                    ? m.glyph
                    : (m.glyph + " " + NodeMarkers.markerDisplayName(m, isZh));
            TextView badge = Ui.oneLine(Ui.mediumLabel(this, labelText, 11.5f, color));
            badge.setBackground(Ui.rounded(bg, 0, this, 999));
            badge.setPadding(Ui.dp(this, compactMarkers ? 6.5f : 7.5f), Ui.dp(this, 2),
                    Ui.dp(this, compactMarkers ? 6.5f : 7.5f), Ui.dp(this, 2));
            badgesRow.addView(badge, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 5, 0));
        }

        if (!entry.unitType.isEmpty()) {
            TextView typePill = Ui.oneLine(Ui.mediumLabel(this, Labels.of(this, entry.unitType),
                    11f, ZhihuReviewCardView.zhihuMuted(this)));
            typePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
            typePill.setPadding(Ui.dp(this, 7), Ui.dp(this, 2), Ui.dp(this, 7), Ui.dp(this, 2));
            badgesRow.addView(typePill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }

        topRow.addView(badgesRow, Ui.lp(0, Ui.WRAP, 1f));

        String ago = Fmt.ago(this, entry.updatedAt);
        if (!ago.isEmpty()) {
            TextView timeTv = Ui.oneLine(Ui.label(this, ago, 11.5f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
            topRow.addView(timeTv, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        card.addView(topRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 2: bold title (2 lines max) + muted UID + status label
        TextView titleTv = Ui.label(this, entry.title, 15f,
                ZhihuReviewCardView.zhihuTitle(this), true);
        titleTv.setMaxLines(2);
        titleTv.setEllipsize(TextUtils.TruncateAt.END);
        titleTv.setLineSpacing(Ui.dp(this, 2f), 1f);
        card.addView(titleTv, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));

        StringBuilder meta = new StringBuilder(entry.uid);
        if (!entry.status.isEmpty()) {
            if (meta.length() > 0) meta.append("  ·  ");
            meta.append(Labels.of(this, entry.status));
        }
        if (meta.length() > 0) {
            TextView metaTv = Ui.oneLine(Ui.label(this, meta.toString(), 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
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
        return card;
    }

    private void openDetail(BookmarkEntry entry) {
        if (entry == null || entry.uid.isEmpty()) return;
        String projId = session == null ? "" : session.projectId;
        String projName = session == null ? "" : session.projectName;
        String kind = "decision".equalsIgnoreCase(entry.unitType)
                ? SimpleFeedModel.KIND_DECISION
                : SimpleFeedModel.KIND_OTHER;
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
                entry.author,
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
