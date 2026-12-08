/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Pure Java port of {@code web/js/comments-model.js}: groups replies under their root comment,
 * classifies user vs agent authors, counts unresolved user comments, and builds reply payloads.
 */
public final class CommentThreads {
    public static final int LONG_COMMENT_CHARS = 520;
    public static final int LONG_COMMENT_LINES = 9;

    public static final class Thread {
        public final JSONObject comment;
        public final List<JSONObject> replies = new ArrayList<>();

        Thread(JSONObject comment) {
            this.comment = comment;
        }
    }

    private CommentThreads() {
    }

    public static String authorKind(JSONObject comment) {
        if (comment == null) return "user";
        String ak = comment.optString("author_kind", "");
        if ("agent".equals(ak) || "user".equals(ak)) return ak;
        if ("agent_reply".equals(comment.optString("kind", ""))) return "agent";
        return comment.optString("author", "").startsWith("agent:") ? "agent" : "user";
    }

    public static String authorName(JSONObject comment) {
        if (comment == null) return "";
        String author = comment.optString("author", "");
        String label = comment.optString("author_label", "");
        if ("null".equalsIgnoreCase(label)) label = "";
        if ("agent".equals(authorKind(comment))) {
            String sid = comment.optString("session", "");
            if (sid.isEmpty() || "null".equalsIgnoreCase(sid)) {
                sid = comment.optString("agent_session", "");
                if ("null".equalsIgnoreCase(sid)) sid = "";
            }
            return AvatarFormat.formatAgentLabel(author, label, sid);
        }
        if (!label.isEmpty()) return label;
        return author;
    }

    public static boolean isResolved(JSONObject comment) {
        if (comment == null) return false;
        if (comment.optBoolean("resolved")) return true;
        String at = comment.optString("resolved_at", "");
        return !at.isEmpty() && !"null".equals(at);
    }

    public static int openUserCount(JSONArray comments) {
        int count = 0;
        for (int i = 0; comments != null && i < comments.length(); i++) {
            JSONObject c = comments.optJSONObject(i);
            if (c != null && "user".equals(authorKind(c)) && !isResolved(c)) count++;
        }
        return count;
    }

    public static List<Thread> threadComments(JSONArray raw) {
        List<JSONObject> list = new ArrayList<>();
        for (int i = 0; raw != null && i < raw.length(); i++) {
            JSONObject c = raw.optJSONObject(i);
            if (c != null) list.add(c);
        }
        list.sort(Comparator
                .comparing((JSONObject c) -> c.optString("created_at", ""))
                .thenComparingLong(c -> c.optLong("id", 0)));

        Map<Long, JSONObject> byId = new HashMap<>();
        for (JSONObject c : list) {
            long id = c.optLong("id", -1);
            if (id > 0) byId.put(id, c);
        }

        List<Thread> threads = new ArrayList<>();
        Map<Long, Thread> index = new HashMap<>();
        for (JSONObject c : list) {
            JSONObject root = findRoot(c, byId);
            long rootId = root.optLong("id", -1);
            if (root == c) {
                Thread t = new Thread(c);
                threads.add(t);
                if (rootId > 0) index.put(rootId, t);
            } else {
                Thread parent = index.get(rootId);
                if (parent != null) parent.replies.add(c);
                else threads.add(new Thread(c));
            }
        }
        return threads;
    }

    private static JSONObject findRoot(JSONObject c, Map<Long, JSONObject> byId) {
        JSONObject cur = c;
        Set<Long> seen = new HashSet<>();
        while (cur != null) {
            long id = cur.optLong("id", -1);
            long replyTo = cur.isNull("reply_to") ? -1 : cur.optLong("reply_to", -1);
            if (replyTo <= 0 || !byId.containsKey(replyTo) || !seen.add(id)) break;
            cur = byId.get(replyTo);
        }
        return cur == null ? c : cur;
    }

    public static boolean isLongComment(String body) {
        if (body == null || body.isEmpty()) return false;
        if (body.length() > LONG_COMMENT_CHARS) return true;
        int lines = 1;
        for (int i = 0; i < body.length(); i++) {
            if (body.charAt(i) == '\n' && ++lines > LONG_COMMENT_LINES) return true;
        }
        return false;
    }

    public static JSONObject replyPayload(long parentCommentId, String text) {
        String trimmed = text == null ? "" : text.trim();
        if (trimmed.isEmpty() || parentCommentId <= 0) return null;
        try {
            return new JSONObject()
                    .put("body", trimmed)
                    .put("kind", "comment")
                    .put("reply_to", parentCommentId);
        } catch (JSONException e) {
            return null;
        }
    }
}
