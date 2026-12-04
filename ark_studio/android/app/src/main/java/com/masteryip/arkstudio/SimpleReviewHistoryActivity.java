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
import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.atomic.AtomicInteger;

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

    private static final String UNITS_HISTORY_PATH =
            "/api/units?tags=needs:accepted,needs:sent-back,needs:decided,needs:dismissed&limit=200&slim=1&sort=updated";
    private static final String NEEDS_HISTORY_PATH = "/api/needs/history";

    private static final AtomicInteger THREAD_SEQ = new AtomicInteger(1);
    private static final ExecutorService FETCH_POOL = Executors.newFixedThreadPool(2, r -> {
        Thread t = new Thread(r, "ark-history-net-" + THREAD_SEQ.getAndIncrement());
        t.setDaemon(true);
        return t;
    });

    private static final class HistoryEntry {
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

        HistoryEntry(String kind, String outcome, String uid, String title, String unitType,
                     String status, String body, String who, String at, JSONObject rawJson) {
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
    private String selectedFilter = FILTER_ALL;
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
        if (session != null && !session.projectName.isEmpty()) {
            setSubtitle("#" + session.projectName);
        }
        addIconAction(R.drawable.ic_web_refresh, getString(R.string.refresh), v -> refreshNow());
        applyZhihuChrome();
        lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;

        content.removeAllViews();
        content.setPadding(0, 0, 0, Ui.dp(this, 24));
        content.addView(com.masteryip.arkstudio.ui.ShimmerSkeletonView.listRows(this, 6),
                Ui.lp(Ui.MATCH, Ui.WRAP));
        loadHistory(false);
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
        final ArkClient bounded = api.copyWithTimeouts(6000, 14000);
        Async.run(this, () -> fetchParallel(bounded, forceFresh), data -> {
            fetching = false;
            hasLoaded = true;
            lastMutationVersion = SimpleFeedDetailActivity.mutationVersion;
            entries = data == null ? Collections.emptyList() : data;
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

    private List<HistoryEntry> fetchParallel(ArkClient bounded, boolean forceFresh) throws Exception {
        Future<JSONObject> unitsFut = FETCH_POOL.submit(() ->
                forceFresh ? bounded.getFresh(UNITS_HISTORY_PATH) : bounded.get(UNITS_HISTORY_PATH));
        Future<JSONObject> noticesFut = FETCH_POOL.submit(() -> {
            try {
                return forceFresh ? bounded.getFresh(NEEDS_HISTORY_PATH) : bounded.get(NEEDS_HISTORY_PATH);
            } catch (ApiException e) {
                if (e.isSignedOut()) throw e;
                // Older servers may not expose /api/needs/history; fall back gracefully.
                return new JSONObject();
            }
        });

        JSONObject unitsResp;
        try {
            unitsResp = unitsFut.get();
        } catch (ExecutionException e) {
            throw unwrap(e);
        }

        JSONObject noticesResp = null;
        try {
            noticesResp = noticesFut.get();
        } catch (ExecutionException e) {
            Exception cause = unwrap(e);
            if (cause instanceof ApiException && ((ApiException) cause).isSignedOut()) {
                throw cause;
            }
        }

        List<HistoryEntry> merged = new ArrayList<>();
        parseUnitHistory(unitsResp, merged);
        parseNeedsHistory(noticesResp, merged);
        merged.sort((a, b) -> {
            int cmp = Long.compare(b.timestampMs, a.timestampMs);
            if (cmp != 0) return cmp;
            return b.at.compareTo(a.at);
        });
        return merged;
    }

    private static Exception unwrap(ExecutionException e) {
        Throwable cause = e.getCause();
        if (cause instanceof Exception) return (Exception) cause;
        return e;
    }

    private static void parseUnitHistory(JSONObject resp, List<HistoryEntry> out) {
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
            String at = firstNonEmpty(u.optString("updated_at"), u.optString("created_at"));
            String body = firstNonEmpty(
                    u.optString("review_note"),
                    u.optString("excerpt_plain"),
                    u.optString("excerpt"),
                    u.optString("body"));
            String who = firstNonEmpty(
                    u.optString("assignee_effective"),
                    u.optString("assignee"),
                    u.optString("author"));
            String status = u.optString("status", "").trim();
            out.add(new HistoryEntry(kind, outcome, uid, title, type, status, body, who, at, u));
        }
    }

    private static String extractNeedsOutcome(JSONArray tags) {
        if (tags == null) return "";
        for (int i = 0; i < tags.length(); i++) {
            String t = tags.optString(i, "").trim().toLowerCase(Locale.ROOT);
            if ("needs:decided".equals(t)) return "decided";
            if ("needs:accepted".equals(t)) return "accepted";
            if ("needs:sent-back".equals(t)) return "sent-back";
            if ("needs:dismissed".equals(t)) return "dismissed";
        }
        return "";
    }

    private static void parseNeedsHistory(JSONObject resp, List<HistoryEntry> out) {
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
            String at = firstNonEmpty(
                    item.optString("at"),
                    item.optString("since"),
                    item.optString("updated_at"));
            out.add(new HistoryEntry(kind, state, uid, title, type, "", body, who, at, item));
        }
    }

    private void render() {
        content.removeAllViews();
        content.setPadding(Ui.dp(this, 12), Ui.dp(this, 8), Ui.dp(this, 12), Ui.dp(this, 28));

        // Top horizontal filter chips with counts
        content.addView(buildFilterStrip(), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        List<HistoryEntry> filtered = filterEntries(selectedFilter);
        if (filtered.isEmpty()) {
            String msg = entries.isEmpty()
                    ? getString(R.string.simple_history_empty)
                    : getString(R.string.simple_history_empty_filter);
            TextView empty = Ui.label(this, msg, 14f, ZhihuReviewCardView.zhihuMuted(this), false);
            empty.setGravity(Gravity.CENTER);
            empty.setPadding(Ui.dp(this, 20), Ui.dp(this, 64), Ui.dp(this, 20), Ui.dp(this, 24));
            content.addView(empty, Ui.lp(Ui.MATCH, Ui.WRAP));
            return;
        }

        for (HistoryEntry entry : filtered) {
            content.addView(buildHistoryCard(entry), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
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
            TextView metaTv = Ui.oneLine(Ui.label(this, meta, 12f,
                    ZhihuReviewCardView.zhihuMuted(this), false));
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

        if (!entry.uid.isEmpty()) {
            Ui.clickable(card, v -> openDetail(entry));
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
        if (!entry.uid.isEmpty()) {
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
        String projId = session == null ? "" : session.projectId;
        String projName = session == null ? "" : session.projectName;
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
                entry.who,
                entry.at,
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
