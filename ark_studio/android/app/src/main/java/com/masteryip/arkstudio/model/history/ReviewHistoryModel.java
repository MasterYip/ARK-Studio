/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.history;

import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.firstNonEmpty;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.str;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.ArticleMeta;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;

/**
 * Pure-Java review history, article metadata, and {@code needs:} outcome lifecycle helpers
 * (extracted from {@link SimpleFeedModel} in T-0454).
 */
public final class ReviewHistoryModel {
    private ReviewHistoryModel() {}

    /** Returns the candidate with the newest parsed timestamp (falling back to first non-empty). */
    public static String pickNewestTimestamp(String... values) {
        String best = "";
        long bestMs = 0L;
        for (String v : values) {
            if (v == null) continue;
            String clean = v.trim();
            if (clean.isEmpty() || "null".equalsIgnoreCase(clean)) continue;
            long ms = FeedRankingAndSearch.parseTimestampMs(clean);
            if (best.isEmpty()) {
                best = clean;
                bestMs = ms;
            } else if (ms > bestMs) {
                best = clean;
                bestMs = ms;
            }
        }
        return best;
    }

    /**
     * Extracts unified article header metadata across unit JSON, {@code /api/units/{uid}/review},
     * review-group JSON, and fallback card JSON so review rounds, revision counts, and latest
     * modification timestamps are always surfaced even after send-back or acceptance.
     */
    public static ArticleMeta extractArticleMeta(
            JSONObject unit,
            JSONObject review,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String initialUpdatedAt) {
        int round = 0;
        String outcome = "";
        String reviewLatestAt = "";

        if (review != null) {
            round = Math.max(round, review.optInt("round", 0));
            JSONObject current = review.optJSONObject("current");
            if (current != null) {
                round = Math.max(round, current.optInt("round", 0));
                reviewLatestAt = pickNewestTimestamp(reviewLatestAt,
                        str(current, "closed_at"), str(current, "opened_at"));
                String curOut = str(current, "outcome");
                if (!curOut.isEmpty()) outcome = curOut;
            }
            JSONArray rounds = review.optJSONArray("rounds");
            if (rounds != null && rounds.length() > 0) {
                round = Math.max(round, rounds.length());
                JSONObject last = null;
                int maxRound = 0;
                for (int i = 0; i < rounds.length(); i++) {
                    JSONObject r = rounds.optJSONObject(i);
                    if (r == null) continue;
                    int rn = r.optInt("round", i + 1);
                    if (rn >= maxRound) {
                        maxRound = rn;
                        last = r;
                    }
                    reviewLatestAt = pickNewestTimestamp(reviewLatestAt,
                            str(r, "closed_at"), str(r, "opened_at"));
                }
                round = Math.max(round, maxRound);
                if (last != null && outcome.isEmpty()) {
                    outcome = str(last, "outcome");
                }
            }
        }
        if (reviewGroup != null) {
            round = Math.max(round, reviewGroup.optInt("round", 0));
            if (outcome.isEmpty()) {
                String rgStatus = str(reviewGroup, "status");
                if ("sent-back".equals(rgStatus) || "sent_back".equals(rgStatus)
                        || "accepted".equals(rgStatus) || "closed".equals(rgStatus)) {
                    outcome = rgStatus;
                }
            }
        }
        if (unit != null) {
            round = Math.max(round, Math.max(unit.optInt("review_round", 0), unit.optInt("round", 0)));
            if (outcome.isEmpty()) {
                JSONArray tags = unit.optJSONArray("tags");
                for (int i = 0; tags != null && i < tags.length(); i++) {
                    String t = tags.optString(i, "").trim().toLowerCase(Locale.ROOT);
                    if ("needs:sent-back".equals(t)) { outcome = "sent-back"; break; }
                    if ("needs:accepted".equals(t)) { outcome = "accepted"; break; }
                    if ("needs:decided".equals(t)) { outcome = "decided"; break; }
                }
            }
        }
        if (fallbackRaw != null) {
            round = Math.max(round, Math.max(fallbackRaw.optInt("round", 0), fallbackRaw.optInt("review_round", 0)));
        }

        int editCount = 0;
        if (unit != null) {
            editCount = Math.max(unit.optInt("revision", 0), unit.optInt("revisions_count", 0));
            JSONArray activity = unit.optJSONArray("activity");
            if (activity != null && activity.length() > 0) {
                int contentEdits = 0;
                int totalUpdates = 0;
                for (int i = 0; i < activity.length(); i++) {
                    JSONObject ev = activity.optJSONObject(i);
                    if (ev == null) continue;
                    String action = str(ev, "action");
                    if ("unit.update".equals(action)) {
                        totalUpdates++;
                        JSONObject detail = ev.optJSONObject("detail");
                        JSONArray fields = detail == null ? null : detail.optJSONArray("fields");
                        boolean touchedContent = false;
                        for (int f = 0; fields != null && f < fields.length(); f++) {
                            String fn = fields.optString(f, "");
                            if ("body".equals(fn) || "title".equals(fn)) {
                                touchedContent = true;
                                break;
                            }
                        }
                        if (touchedContent) contentEdits++;
                    }
                }
                editCount = Math.max(editCount, contentEdits > 0 ? contentEdits : totalUpdates);
            }
        }

        String updatedAt = pickNewestTimestamp(
                unit == null ? "" : str(unit, "updated_at"),
                unit == null ? "" : str(unit, "review_since"),
                reviewLatestAt,
                reviewGroup == null ? "" : str(reviewGroup, "updated_at"),
                reviewGroup == null ? "" : str(reviewGroup, "opened_at"),
                unit == null ? "" : str(unit, "created_at"),
                fallbackRaw == null ? "" : str(fallbackRaw, "updated_at"),
                initialUpdatedAt);
        String createdAt = firstNonEmpty(
                unit == null ? "" : str(unit, "created_at"),
                reviewGroup == null ? "" : str(reviewGroup, "opened_at"),
                fallbackRaw == null ? "" : str(fallbackRaw, "created_at"));
        return new ArticleMeta(round, outcome, editCount, updatedAt, createdAt);
    }

    /**
     * Selects the display &amp; sort timestamp for a {@code GET /api/needs/history} entry (T-0452):
     * <ul>
     *   <li>For passive read/clear marks ({@code "read"}, {@code "cleared"}), prefer the original
     *       arrival timestamp {@code since} so tapping "Mark all read" never makes weeks-old
     *       comments jump to the top as "3 minutes ago".</li>
     *   <li>For active handling ({@code "answered"}, {@code "resolved"}, {@code "done"}), prefer
     *       the handling timestamp {@code at} and fall back to {@code since} / {@code updatedAt}.</li>
     * </ul>
     */
    public static String resolveHistoryNoticeTimestamp(
            String state, String at, String since, String updatedAt) {
        String norm = state == null ? "" : state.trim().toLowerCase(Locale.ROOT);
        if ("read".equals(norm) || "cleared".equals(norm)) {
            return firstNonEmpty(since, updatedAt, at);
        }
        return firstNonEmpty(at, since, updatedAt);
    }

    /**
     * Extracts the highest-precedence {@code needs:} outcome tag from a unit's tags array,
     * matching Web {@code needsValueOf} lifecycle order ({@code decided > accepted > sent-back > dismissed}).
     */
    public static String extractNeedsOutcomeTag(JSONArray tags) {
        if (tags == null) return "";
        String best = "";
        int bestRank = 0;
        for (int i = 0; i < tags.length(); i++) {
            String t = tags.optString(i, "").trim().toLowerCase(Locale.ROOT);
            int rank = 0;
            String val = "";
            if ("needs:decided".equals(t)) { rank = 4; val = "decided"; }
            else if ("needs:accepted".equals(t)) { rank = 3; val = "accepted"; }
            else if ("needs:sent-back".equals(t)) { rank = 2; val = "sent-back"; }
            else if ("needs:dismissed".equals(t)) { rank = 1; val = "dismissed"; }
            if (rank > bestRank) {
                bestRank = rank;
                best = val;
            }
        }
        return best;
    }
}
