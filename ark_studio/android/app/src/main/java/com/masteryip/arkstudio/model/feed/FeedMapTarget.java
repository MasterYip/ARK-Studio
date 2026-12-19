/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import org.json.JSONArray;

import java.util.ArrayList;
import java.util.Collection;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * Which unit a detail-page scope chip locates on the map: the page's own unit, or for a
 * review group the first member the scoped map contains.
 */
public final class FeedMapTarget {
    private FeedMapTarget() {}

    /** Units to try, in order: the page's unit, then members as listed, then members as loaded. */
    public static List<String> locateCandidates(String primaryUid, JSONArray members, JSONArray memberUnits) {
        Set<String> out = new LinkedHashSet<>();
        add(primaryUid, out);
        for (int i = 0; members != null && i < members.length(); i++) {
            add(FeedAuthorResolver.extractUnitUid(members.optJSONObject(i)), out);
        }
        for (int i = 0; memberUnits != null && i < memberUnits.length(); i++) {
            add(FeedAuthorResolver.extractUnitUid(memberUnits.optJSONObject(i)), out);
        }
        return out.isEmpty() ? Collections.emptyList() : Collections.unmodifiableList(new ArrayList<>(out));
    }

    /** First candidate the map holds, or {@code ""} when it holds none. */
    public static String firstIn(List<String> candidates, Collection<String> present) {
        if (candidates == null || present == null) return "";
        for (String uid : candidates) {
            if (present.contains(uid)) return uid;
        }
        return "";
    }

    private static void add(String raw, Set<String> out) {
        String uid = raw == null ? "" : raw.trim();
        if (!uid.isEmpty() && !"null".equals(uid)) out.add(uid);
    }
}