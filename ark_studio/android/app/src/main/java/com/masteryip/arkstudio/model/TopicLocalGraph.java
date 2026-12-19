/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Deque;
import java.util.HashMap;
import java.util.HashSet;
import java.util.Iterator;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.Set;

/**
 * Local map of a topic: its rule and manual members plus every unit filed under it through
 * {@code part_of} links, level by level (a link's source is {@code part_of} its target). Many
 * topics are populated only through such links, so the members endpoint alone can be empty.
 * Edges are the real links among the kept units.
 *
 * <p>Works on the {@code /api/units/{TP}/members} payload ({@code members}, {@code edges}) and the
 * {@code /api/graph/snapshot} payload ({@code nodes}, {@code edges}); in both, edge ends are the
 * numeric unit {@code id}s carried by the nodes.
 */
public final class TopicLocalGraph {
    public static final String PART_OF = "part_of";

    private TopicLocalGraph() {}

    /**
     * Members payload widened with the topic's {@code part_of} descendants from {@code snapshot}.
     * Returns {@code membersJson} unchanged when the snapshot is missing or lacks the topic.
     */
    public static JSONObject build(String topicUid, JSONObject membersJson, JSONObject snapshot) {
        JSONObject base = membersJson == null ? new JSONObject() : membersJson;
        String topic = topicUid == null ? "" : topicUid.trim();
        JSONArray snapNodes = snapshot == null ? null : snapshot.optJSONArray("nodes");
        if (topic.isEmpty() || snapNodes == null) return base;

        Map<String, JSONObject> byId = new HashMap<>();
        String topicId = "";
        for (int i = 0; i < snapNodes.length(); i++) {
            JSONObject n = snapNodes.optJSONObject(i);
            String id = n == null ? "" : key(n.opt("id"));
            if (id.isEmpty()) continue;
            byId.put(id, n);
            if (topic.equalsIgnoreCase(n.optString("uid", "").trim())) topicId = id;
        }
        if (topicId.isEmpty()) return base;

        JSONArray snapEdges = snapshot.optJSONArray("edges");
        List<String> descendants = descendants(topicId, snapEdges);

        JSONArray outNodes = new JSONArray();
        Set<String> keptIds = new HashSet<>();
        Set<String> keptUids = new HashSet<>();
        JSONArray members = base.optJSONArray("members");
        if (members == null) members = base.optJSONArray("nodes");
        for (int i = 0; members != null && i < members.length(); i++) {
            keep(members.optJSONObject(i), topicId, outNodes, keptIds, keptUids);
        }
        for (String id : descendants) keep(byId.get(id), topicId, outNodes, keptIds, keptUids);

        JSONArray outEdges = new JSONArray();
        Set<String> seenEdges = new HashSet<>();
        JSONArray baseEdges = base.optJSONArray("edges");
        for (int i = 0; baseEdges != null && i < baseEdges.length(); i++) {
            JSONObject e = baseEdges.optJSONObject(i);
            if (e == null) continue;
            seenEdges.add(edgeKey(e));
            outEdges.put(e);
        }
        for (int i = 0; snapEdges != null && i < snapEdges.length(); i++) {
            JSONObject e = snapEdges.optJSONObject(i);
            if (e == null || !keptIds.contains(key(e.opt("source"))) || !keptIds.contains(key(e.opt("target")))) {
                continue;
            }
            if (seenEdges.add(edgeKey(e))) outEdges.put(e);
        }

        JSONObject out = new JSONObject();
        try {
            for (Iterator<String> it = base.keys(); it.hasNext(); ) {
                String k = it.next();
                if (!"nodes".equals(k)) out.put(k, base.opt(k));
            }
            out.put("members", outNodes).put("edges", outEdges);
        } catch (JSONException e) {
            return base;
        }
        return out;
    }

    /** Ids of every unit below {@code rootId} through {@code part_of}, breadth first, each once. */
    static List<String> descendants(String rootId, JSONArray edges) {
        Map<String, List<String>> children = new HashMap<>();
        for (int i = 0; edges != null && i < edges.length(); i++) {
            JSONObject e = edges.optJSONObject(i);
            if (e == null || !PART_OF.equals(e.optString("relation", ""))) continue;
            String child = key(e.opt("source"));
            String parent = key(e.opt("target"));
            if (child.isEmpty() || parent.isEmpty()) continue;
            List<String> list = children.get(parent);
            if (list == null) children.put(parent, list = new ArrayList<>());
            list.add(child);
        }
        Set<String> seen = new LinkedHashSet<>();
        Deque<String> queue = new ArrayDeque<>();
        queue.add(rootId);
        while (!queue.isEmpty()) {
            List<String> next = children.get(queue.poll());
            for (String child : next == null ? Collections.<String>emptyList() : next) {
                if (!child.equals(rootId) && seen.add(child)) queue.add(child);
            }
        }
        return new ArrayList<>(seen);
    }

    private static void keep(JSONObject node, String topicId, JSONArray out, Set<String> keptIds, Set<String> keptUids) {
        if (node == null) return;
        String uid = node.optString("uid", "").trim();
        String id = key(node.opt("id"));
        if (uid.isEmpty() || id.equals(topicId) || keptUids.contains(uid) || (!id.isEmpty() && keptIds.contains(id))) {
            return;
        }
        keptUids.add(uid);
        if (!id.isEmpty()) keptIds.add(id);
        out.put(node);
    }

    private static String edgeKey(JSONObject e) {
        return key(e.opt("source")) + ">" + key(e.opt("target")) + ":" + e.optString("relation", "");
    }

    /** Numeric ids print the same whether the JSON parser read them as int, long, or double. */
    private static String key(Object raw) {
        if (raw == null || raw == JSONObject.NULL) return "";
        if (raw instanceof Number) {
            double d = ((Number) raw).doubleValue();
            if (d == Math.rint(d) && !Double.isInfinite(d)) return String.valueOf((long) d);
        }
        return String.valueOf(raw).trim();
    }
}