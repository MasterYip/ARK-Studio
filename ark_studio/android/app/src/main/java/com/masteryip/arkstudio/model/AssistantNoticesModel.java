/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;

/**
 * Pure-Java state and routing rules for personal Assistant handled-item notices (T-0717).
 *
 * <p>Mirrors web {@code assistant-notices-model.js} and {@code feed-search.js}:
 * <ul>
 *   <li>An approval, acceptance, or decision executed by the user's own Assistant arrives in
 *       {@code groups.reply} with {@code by_assistant: true} and {@code review_kind}.</li>
 *   <li>In Simple Mode it stays in {@code 推荐} ({@code all}) and its original channel
 *       ({@code decision}, {@code approval}, or {@code acceptance}) — never mixed into Messages.</li>
 *   <li>Once marked read, it stays in place (dimmed, not counted as unread) until the user
 *       switches page/channel/project or refreshes.</li>
 * </ul>
 */
public final class AssistantNoticesModel {
    private static final Map<String, Set<String>> KEPT = new HashMap<>();

    private AssistantNoticesModel() {}

    public static boolean isByAssistant(JSONObject raw) {
        return raw != null && raw.optBoolean("by_assistant", false);
    }

    public static boolean isByAssistant(SimpleFeedModel.FeedItem item) {
        return item != null && isByAssistant(item.rawItem);
    }

    public static String noticeKey(JSONObject raw) {
        return raw == null || raw.isNull("key") ? "" : raw.optString("key", "").trim();
    }

    public static String noticeKey(SimpleFeedModel.FeedItem item) {
        return item == null ? "" : noticeKey(item.rawItem);
    }

    public static String noticeAction(JSONObject raw) {
        return raw == null || raw.isNull("action")
                ? "" : raw.optString("action", "").trim().toLowerCase(Locale.ROOT);
    }

    public static String noticeAction(SimpleFeedModel.FeedItem item) {
        return item == null ? "" : noticeAction(item.rawItem);
    }

    /** Maps a {@code by_assistant} notice onto its original Simple Feed channel kind. */
    public static String feedKind(JSONObject raw) {
        if (raw == null) return SimpleFeedModel.KIND_ACCEPTANCE;
        String action = noticeAction(raw);
        if ("decided".equals(action)) return SimpleFeedModel.KIND_DECISION;
        String rk = raw.isNull("review_kind")
                ? "" : raw.optString("review_kind", "").trim().toLowerCase(Locale.ROOT);
        if ("approval".equals(rk)) return SimpleFeedModel.KIND_APPROVAL;
        return SimpleFeedModel.KIND_ACCEPTANCE;
    }

    /** Records that an assistant notice was marked read on the current page (or unread again). */
    public static synchronized void noteRead(String projectId, String key, boolean read) {
        String k = key == null ? "" : key.trim();
        if (k.isEmpty()) return;
        String p = normProj(projectId);
        if (read) {
            Set<String> set = KEPT.get(p);
            if (set == null) {
                set = new HashSet<>();
                KEPT.put(p, set);
            }
            set.add(k);
        } else {
            Set<String> set = KEPT.get(p);
            if (set != null) {
                set.remove(k);
                if (set.isEmpty()) KEPT.remove(p);
            }
        }
    }

    public static void noteRead(SimpleFeedModel.FeedItem item, boolean read) {
        if (!isByAssistant(item)) return;
        noteRead(item.projectId, noticeKey(item), read);
    }

    public static synchronized boolean isKeptKey(String projectId, String key) {
        String k = key == null ? "" : key.trim();
        if (k.isEmpty()) return false;
        Set<String> set = KEPT.get(normProj(projectId));
        return set != null && set.contains(k);
    }

    public static boolean isKept(SimpleFeedModel.FeedItem item) {
        return isByAssistant(item) && !item.unread && isKeptKey(item.projectId, noticeKey(item));
    }

    public static boolean isKeptRaw(String projectId, JSONObject raw) {
        return isByAssistant(raw) && !raw.optBoolean("new", false)
                && isKeptKey(projectId, noticeKey(raw));
    }

    public static synchronized void clearAll() {
        KEPT.clear();
    }

    public static synchronized void clearProject(String projectId) {
        KEPT.remove(normProj(projectId));
    }

    /** Copies {@code replies} tagging any kept read assistant notices with {@code _kept: true}. */
    public static JSONArray withKeptReplies(String projectId, JSONArray replies) {
        if (replies == null || replies.length() == 0) return replies;
        Set<String> kept;
        synchronized (AssistantNoticesModel.class) {
            Set<String> set = KEPT.get(normProj(projectId));
            if (set == null || set.isEmpty()) return replies;
            kept = new HashSet<>(set);
        }
        JSONArray out = new JSONArray();
        for (int i = 0; i < replies.length(); i++) {
            JSONObject r = replies.optJSONObject(i);
            if (r == null) continue;
            if (isByAssistant(r) && !r.optBoolean("new", false) && kept.contains(noticeKey(r))) {
                try {
                    JSONObject copy = new JSONObject(r.toString());
                    copy.put("_kept", true);
                    out.put(copy);
                    continue;
                } catch (JSONException ignored) {}
            }
            out.put(r);
        }
        return out;
    }

    /** Finds the matching executed auto-approval record that can undo this notice's unit. */
    public static AutoApprovalModel.Record findUndoRecord(
            List<AutoApprovalModel.Record> records, String uid) {
        if (records == null || uid == null) return null;
        String target = uid.trim();
        if (target.isEmpty()) return null;
        for (AutoApprovalModel.Record r : records) {
            if (r == null || !r.isExecuted()) continue;
            if (target.equals(r.targetRef) || r.memberUids.contains(target)) {
                return r;
            }
        }
        return null;
    }

    public static String actionVerb(String action, String reviewKind, boolean zh) {
        String a = action == null ? "" : action.trim().toLowerCase(Locale.ROOT);
        String rk = reviewKind == null ? "" : reviewKind.trim().toLowerCase(Locale.ROOT);
        if ("decided".equals(a)) return zh ? "已拍板决定" : "decided";
        if ("sent_back".equals(a)) return zh ? "已退回" : "sent back";
        if ("approval".equals(rk)) return zh ? "已审批通过" : "approved";
        return zh ? "已验收通过" : "accepted";
    }

    public static String fallbackSummary(String action, String reviewKind, boolean zh) {
        String verb = actionVerb(action, reviewKind, zh);
        return zh ? ("个人助手" + verb + "此事项") : ("Your Assistant " + verb + " this item");
    }

    private static String normProj(String projectId) {
        return projectId == null ? "" : projectId.trim();
    }
}
