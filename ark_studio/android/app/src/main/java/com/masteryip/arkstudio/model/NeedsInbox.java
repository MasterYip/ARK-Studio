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
import java.util.LinkedHashSet;
import java.util.Map;
import java.util.Set;

/** Merges the complete project notice lists with bootstrap reviews and board session notices. */
public final class NeedsInbox {
    private NeedsInbox() {}

    private static String value(JSONObject row, String key) {
        return row == null || row.isNull(key) ? "" : row.optString(key);
    }

    public static JSONArray merge(
            JSONArray needs,
            JSONObject groups,
            JSONArray batches,
            JSONArray replies,
            JSONArray unread)
            throws JSONException {
        return merge(needs, groups, batches, replies, unread, true);
    }

    public static JSONArray merge(
            JSONArray needs,
            JSONObject groups,
            JSONArray batches,
            JSONArray replies,
            JSONArray unread,
            boolean allowDoneSessions)
            throws JSONException {
        if (groups == null) groups = new JSONObject();
        JSONArray result = new JSONArray();
        Set<String> listed = new HashSet<>();
        Map<String, JSONObject> badges = new HashMap<>();
        Map<String, JSONArray> lines = new HashMap<>();
        Set<String> newKeys = new HashSet<>();
        for (int i = 0; unread != null && i < unread.length(); i++)
            newKeys.add(unread.optString(i));
        for (String group : new String[] {"decision", "review", "assigned", "reply", "session"}) {
            JSONArray entries = groups.optJSONArray(group);
            for (int i = 0; entries != null && i < entries.length(); i++) {
                JSONObject entry = entries.optJSONObject(i);
                String uid = value(entry, "session".equals(group) ? "task_ref" : "uid");
                if (uid.isEmpty()) continue;
                if (entry.optJSONArray("lines") != null)
                    lines.put(uid, entry.optJSONArray("lines"));
                if ("decision".equals(group) || "review".equals(group)) badges.put(uid, entry);
            }
        }

        for (int i = 0; needs != null && i < needs.length(); i++) {
            JSONObject raw = needs.optJSONObject(i);
            String uid = value(raw, "uid");
            if (uid.isEmpty() || !listed.add(uid)) continue;
            JSONObject item = new JSONObject(raw.toString());
            JSONObject badge = badges.get(uid);
            if (unread != null) {
                String key = ("review_group".equals(value(item, "kind")) ? "rg:" : "u:") + uid;
                item.put("new", newKeys.contains(key));
            } else if (badge != null) item.put("new", badge.optBoolean("new"));
            if (badge != null && item.isNull("assignee_effective"))
                item.put("assignee_effective", value(badge, "assignee"));
            if (item.optJSONArray("branches") == null && lines.containsKey(uid))
                item.put("branches", lines.get(uid));
            if (item.optJSONArray("branches") != null)
                lines.put(uid, item.optJSONArray("branches"));
            result.put(item);
        }

        if (batches == null) {
            append(result, "assigned", groups.optJSONArray("assigned"), null, listed, lines, allowDoneSessions);
        } else {
            for (int i = 0; i < batches.length(); i++) {
                JSONObject batch = batches.optJSONObject(i);
                if (batch != null)
                    append(result, "assigned", batch.optJSONArray("units"), batch, listed, lines, allowDoneSessions);
            }
        }
        append(
                result,
                "reply",
                replies == null ? groups.optJSONArray("reply") : replies,
                null,
                new HashSet<>(),
                lines,
                allowDoneSessions);
        append(result, "session", groups.optJSONArray("session"), null, new HashSet<>(), lines, allowDoneSessions);
        return result;
    }

    private static void append(
            JSONArray out,
            String kind,
            JSONArray entries,
            JSONObject batch,
            Set<String> seen,
            Map<String, JSONArray> lines,
            boolean allowDoneSessions)
            throws JSONException {
        Set<String> seenRgReplies = "reply".equals(kind) ? new LinkedHashSet<>() : null;
        for (int i = 0; entries != null && i < entries.length(); i++) {
            JSONObject raw = entries.optJSONObject(i);
            if (raw == null) continue;
            if ("session".equals(kind) && !allowDoneSessions) {
                String st = value(raw, "state");
                if (st.isEmpty()) st = value(raw, "status");
                if ("done".equalsIgnoreCase(st)) continue;
            }
            String uid = value(raw, "session".equals(kind) ? "task_ref" : "uid");
            String key;
            switch (kind) {
                case "session":
                    key = value(raw, "id");
                    break;
                case "reply":
                    if (!raw.optBoolean("new") && !raw.optBoolean("_kept")) continue;
                    key = value(raw, "key");
                    break;
                default:
                    key = uid;
            }
            if (key.isEmpty() || !seen.add(key)) continue;
            if (seenRgReplies != null) {
                String rgDedup = SimpleFeedModel.reviewGroupReplyDedupKeyForJson("", raw);
                if (!rgDedup.isEmpty() && !seenRgReplies.add(rgDedup)) continue;
            }
            JSONObject item = new JSONObject(raw.toString());
            item.put("_center_kind", kind);
            if (batch != null) {
                for (String field :
                        new String[] {
                            "batch", "by", "by_name", "by_label", "session", "agent_session"
                        }) if (!batch.isNull(field)) item.put(field, batch.get(field));
                if (item.isNull("since") && !batch.isNull("at")) item.put("since", batch.get("at"));
            }
            JSONArray own = item.optJSONArray("lines");
            if (own == null) own = lines.get(uid);
            if (own != null && item.optJSONArray("branches") == null) item.put("branches", own);
            if (item.isNull("updated_at"))
                item.put("updated_at", item.optString("at", item.optString("since")));
            out.put(item);
        }
    }

    /**
     * The full reply/assignment endpoints omit unit tags. Read only those missing from the board.
     */
    public static Set<String> missingLines(JSONArray entries) {
        Set<String> uids = new LinkedHashSet<>();
        for (int i = 0; i < entries.length(); i++) {
            JSONObject entry = entries.optJSONObject(i);
            if (entry == null
                    || !entry.has("_center_kind")
                    || entry.optJSONArray("branches") != null) continue;
            String uid =
                    value(
                            entry,
                            "session".equals(value(entry, "_center_kind")) ? "task_ref" : "uid");
            if (!uid.isEmpty()) uids.add(uid);
        }
        return uids;
    }

    public static void enrichLines(JSONArray entries, JSONArray units) throws JSONException {
        Map<String, JSONArray> lines = new HashMap<>();
        for (int i = 0; units != null && i < units.length(); i++) {
            JSONObject unit = units.optJSONObject(i);
            if (unit != null) lines.put(value(unit, "uid"), new JSONArray(NeedsLines.names(unit)));
        }
        for (int i = 0; i < entries.length(); i++) {
            JSONObject entry = entries.optJSONObject(i);
            if (entry == null || entry.optJSONArray("branches") != null) continue;
            String uid =
                    value(
                            entry,
                            "session".equals(value(entry, "_center_kind")) ? "task_ref" : "uid");
            if (lines.containsKey(uid)) entry.put("branches", lines.get(uid));
        }
    }
}
