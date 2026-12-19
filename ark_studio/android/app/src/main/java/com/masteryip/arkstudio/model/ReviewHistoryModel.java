/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Pure JVM helpers for Review & Approval History parity with web {@code history-model.js}
 * (T-0703 / D-0540 Option A / D-0541 Option B): parses {@code review_groups} from
 * {@code GET /api/needs/history}, folds same-decision member unit entries into their
 * aggregated review-group card, and sorts entries chronologically by user action time.
 */
public final class ReviewHistoryModel {
    public static final long GROUP_FOLD_WINDOW_MS = 5_000L;

    private ReviewHistoryModel() {}

    public static final class MemberInfo {
        public final String uid;
        public final String title;
        public final String unitType;
        public final String status;
        public final String outcome;
        public final boolean archived;

        public MemberInfo(String uid, String title, String unitType, String status, String outcome, boolean archived) {
            this.uid = uid == null ? "" : uid.trim();
            this.title = title == null ? "" : title.trim();
            this.unitType = unitType == null ? "" : unitType.trim();
            this.status = status == null ? "" : status.trim();
            this.outcome = normalizeOutcome(outcome);
            this.archived = archived;
        }
    }

    public static final class GroupEntry {
        public final String key;
        public final String id;
        public final String title;
        public final String reviewKind;
        public final String action;
        public final String outcome;
        public final String note;
        public final String who;
        public final String at;
        public final long timestampMs;
        public final List<MemberInfo> members;
        public final JSONObject rawJson;

        public GroupEntry(String key, String id, String title, String reviewKind, String action,
                          String outcome, String note, String who, String at,
                          List<MemberInfo> members, JSONObject rawJson) {
            this.key = key == null ? "" : key.trim();
            this.id = id == null ? "" : id.trim();
            String cleanTitle = title == null ? "" : title.trim();
            this.title = cleanTitle.isEmpty() ? this.id : cleanTitle;
            this.reviewKind = reviewKind == null || reviewKind.trim().isEmpty() ? "acceptance" : reviewKind.trim();
            this.action = action == null ? "" : action.trim();
            this.outcome = normalizeOutcome(outcome);
            this.note = note == null ? "" : note.trim();
            this.who = who == null ? "" : who.trim();
            this.at = at == null ? "" : at.trim();
            this.timestampMs = SimpleFeedModel.parseTimestampMs(this.at);
            this.members = members == null ? Collections.emptyList() : Collections.unmodifiableList(new ArrayList<>(members));
            this.rawJson = rawJson;
        }
    }

    public static String normalizeOutcome(String raw) {
        if (raw == null) return "";
        String s = raw.trim().toLowerCase(Locale.ROOT);
        return "sent_back".equals(s) ? "sent-back" : s;
    }

    /** Parses the top-level {@code review_groups} array returned by {@code GET /api/needs/history}. */
    public static List<GroupEntry> parseReviewGroups(JSONObject noticesResp) {
        if (noticesResp == null) return Collections.emptyList();
        JSONArray arr = noticesResp.optJSONArray("review_groups");
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<GroupEntry> out = new ArrayList<>(arr.length());
        for (int i = 0; i < arr.length(); i++) {
            JSONObject g = arr.optJSONObject(i);
            if (g == null) continue;
            String id = firstNonEmpty(g.optString("review_group_id"), g.optString("id"), g.optString("uid"));
            if (id.isEmpty()) continue;
            String key = firstNonEmpty(g.optString("key"), "rg:" + id);
            String title = firstNonEmpty(g.optString("title"), id);
            String reviewKind = firstNonEmpty(g.optString("review_kind"), "acceptance");
            String action = g.optString("action", "").trim();
            String outcome = firstNonEmpty(g.optString("state"), g.optString("outcome"), "accepted");
            String note = firstNonEmpty(g.optString("note"), g.optString("body"), g.optString("summary"));
            String who = firstNonEmpty(g.optString("who_label"), g.optString("who_name"), g.optString("who"));
            String at = firstNonEmpty(g.optString("action_at"), g.optString("at"));
            List<MemberInfo> members = parseMembers(g.optJSONArray("members"));
            out.add(new GroupEntry(key, id, title, reviewKind, action, outcome, note, who, at, members, g));
        }
        return out;
    }

    public static List<MemberInfo> parseMembers(JSONArray arr) {
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<MemberInfo> out = new ArrayList<>(arr.length());
        for (int i = 0; i < arr.length(); i++) {
            JSONObject m = arr.optJSONObject(i);
            if (m == null) continue;
            String uid = m.optString("uid", "").trim();
            if (uid.isEmpty()) continue;
            out.add(new MemberInfo(
                    uid,
                    m.optString("title", ""),
                    m.optString("type", ""),
                    m.optString("status", ""),
                    m.optString("outcome", ""),
                    m.optBoolean("archived", false)));
        }
        return out;
    }

    /** Builds a lookup map {@code memberUid -> list of group decision timestamps (epoch ms)}. */
    public static Map<String, List<Long>> indexGroupMemberTimestamps(List<GroupEntry> groups) {
        if (groups == null || groups.isEmpty()) return Collections.emptyMap();
        Map<String, List<Long>> map = new HashMap<>();
        for (GroupEntry g : groups) {
            if (g == null || g.timestampMs <= 0L) continue;
            for (MemberInfo m : g.members) {
                if (m == null || m.uid.isEmpty()) continue;
                List<Long> ts = map.get(m.uid);
                if (ts == null) {
                    ts = new ArrayList<>();
                    map.put(m.uid, ts);
                }
                ts.add(g.timestampMs);
            }
        }
        return map;
    }

    /**
     * Returns true when a review-kind unit entry's action timestamp matches a review-group
     * decision covering the same member UID within {@link #GROUP_FOLD_WINDOW_MS}.
     * Decisions ({@code kind="decision"}) are never folded.
     */
    public static boolean shouldFoldUnit(String kind, String uid, long unitTimestampMs, Map<String, List<Long>> covered) {
        if (!"review".equals(kind) || uid == null || uid.isEmpty() || unitTimestampMs <= 0L || covered == null || covered.isEmpty()) {
            return false;
        }
        List<Long> times = covered.get(uid);
        if (times == null || times.isEmpty()) return false;
        for (long gMs : times) {
            if (gMs > 0L && Math.abs(unitTimestampMs - gMs) <= GROUP_FOLD_WINDOW_MS) {
                return true;
            }
        }
        return false;
    }

    /**
     * Merges unit outcome rows, notice rows, and review-group rows for Research › Review › History,
     * folding same-decision review members into their group row and sorting newest first.
     */
    public static List<JSONObject> mergeResearchHistoryRows(JSONArray unitItems, JSONObject noticesResp) {
        List<GroupEntry> groups = parseReviewGroups(noticesResp);
        Map<String, List<Long>> covered = indexGroupMemberTimestamps(groups);
        List<JSONObject> merged = new ArrayList<>();

        if (unitItems != null) {
            for (int i = 0; i < unitItems.length(); i++) {
                JSONObject u = unitItems.optJSONObject(i);
                if (u == null) continue;
                String type = u.optString("type", "").trim();
                String kind = "decision".equalsIgnoreCase(type) ? "decision" : "review";
                String uid = u.optString("uid", "").trim();
                String ts = firstNonEmpty(u.optString("outcome_at"), u.optString("updated_at"));
                long ms = SimpleFeedModel.parseTimestampMs(ts);
                if (shouldFoldUnit(kind, uid, ms, covered)) continue;
                merged.add(u);
            }
        }

        for (GroupEntry g : groups) {
            JSONObject row = new JSONObject();
            try {
                row.put("kind", "review");
                row.put("sub", "review_group");
                row.put("key", g.key);
                row.put("uid", g.id);
                row.put("review_group_id", g.id);
                row.put("title", g.title);
                row.put("review_kind", g.reviewKind);
                row.put("state", g.outcome);
                row.put("body", g.note);
                row.put("who_label", g.who);
                row.put("action_at", g.at);
                row.put("at", g.at);
                if (g.rawJson != null && g.rawJson.optJSONArray("members") != null) {
                    row.put("members", g.rawJson.optJSONArray("members"));
                }
            } catch (JSONException ignored) {}
            merged.add(row);
        }

        if (noticesResp != null) {
            JSONArray notices = noticesResp.optJSONArray("items");
            if (notices != null) {
                for (int i = 0; i < notices.length(); i++) {
                    JSONObject n = notices.optJSONObject(i);
                    if (n != null) merged.add(n);
                }
            }
        }

        Collections.sort(merged, ROW_DESC);
        return merged;
    }

    private static final Comparator<JSONObject> ROW_DESC = new Comparator<JSONObject>() {
        @Override
        public int compare(JSONObject a, JSONObject b) {
            return Long.compare(
                    SimpleFeedModel.parseTimestampMs(rowTimestamp(b)),
                    SimpleFeedModel.parseTimestampMs(rowTimestamp(a)));
        }
    };

    public static String rowTimestamp(JSONObject item) {
        if (item == null) return "";
        String outcomeAt = firstNonEmpty(item.optString("outcome_at"));
        if (!outcomeAt.isEmpty()) return outcomeAt;
        String actionAt = firstNonEmpty(item.optString("action_at"));
        if (!actionAt.isEmpty()) return actionAt;
        if (!firstNonEmpty(item.optString("kind")).isEmpty()) {
            return SimpleFeedModel.resolveHistoryNoticeTimestamp(
                    item.optString("state", ""),
                    item.optString("at", ""),
                    item.optString("since", ""),
                    item.optString("updated_at", ""));
        }
        return firstNonEmpty(item.optString("at"), item.optString("since"), item.optString("updated_at"));
    }

    private static String firstNonEmpty(String... values) {
        if (values == null) return "";
        for (String v : values) {
            if (v != null) {
                String trimmed = v.trim();
                if (!trimmed.isEmpty() && !"null".equalsIgnoreCase(trimmed)) return trimmed;
            }
        }
        return "";
    }
}
