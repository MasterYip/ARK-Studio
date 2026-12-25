/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import android.content.Context;
import android.content.SharedPreferences;

import com.masteryip.arkstudio.data.AccountSession;

import org.json.JSONObject;

import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.Locale;
import java.util.Set;

/**
 * Pure map view persistence, dense full-graph banner policy, and roadmap scope
 * resolution aligned with D-0769 Option A and Web T-0915.
 */
public final class MapViewPrefs {
    public static final int DENSE_GRAPH_THRESHOLD = 120;
    public static final String MODE_ROADMAP = "ROADMAP";
    public static final String MODE_FORCE = "FORCE";
    public static final String MODE_MIND = "MIND";
    public static final String MODE_NODE = "NODE";
    public static final String MODE_TIME_NODE = "TIME_NODE";
    public static final String MODE_GANTT = "GANTT";

    private static final String PREFS = "ark_map_view_prefs";
    private static final String KEY_VIEW_PREFIX = "simple_map_mode|";
    private static final String KEY_DENSE_DISMISSED = "dense_banner_dismissed|";
    private static final Set<String> VALID_MODES = Collections.unmodifiableSet(new HashSet<>(
            Arrays.asList(MODE_ROADMAP, MODE_FORCE, MODE_MIND, MODE_NODE, MODE_TIME_NODE, MODE_GANTT)));

    private MapViewPrefs() {}

    /** Default initial map mode: Roadmap when permitted unless an explicit locate target is requested. */
    public static String defaultModeName(boolean roadmapAllowed, boolean hasLocate) {
        return roadmapAllowed && !hasLocate ? MODE_ROADMAP : MODE_FORCE;
    }

    /** Resolves stored map mode with fallback to Roadmap default and explicit-locate graph landing. */
    public static String parseStoredMode(String stored, boolean roadmapAllowed, boolean hasLocate) {
        if (hasLocate) return MODE_FORCE;
        String clean = stored == null ? "" : stored.trim().toUpperCase(Locale.ROOT);
        if (!VALID_MODES.contains(clean)) return defaultModeName(roadmapAllowed, false);
        if (MODE_ROADMAP.equals(clean) && !roadmapAllowed) return MODE_FORCE;
        return clean;
    }

    /** Resolves RoadmapPanel scope from SimpleMapPage's active topic / research line selection. */
    public static String resolveRoadmapScope(
            String activeTopicRef, String activeLine, String linePrefix, JSONObject branches) {
        String topic = clean(activeTopicRef);
        if (!topic.isEmpty()) {
            return RoadmapScope.forTopic(topic, false, branches);
        }
        String prefix = ResearchLineScope.effectivePrefix(branches, linePrefix);
        String line = ResearchLineScope.normalizeLine(activeLine, prefix);
        if (!line.isEmpty()) {
            return RoadmapScope.forRef(prefix + ":" + line);
        }
        return "";
    }

    /** Whether the dismissible >120-node guidance banner should show above an unfiltered full graph. */
    public static boolean shouldShowDenseBanner(
            boolean sharedGraphMode,
            int nodeCount,
            String activeTopicRef,
            String activeLine,
            boolean hasFilters,
            boolean dismissed) {
        if (!sharedGraphMode || dismissed || hasFilters) return false;
        if (!clean(activeTopicRef).isEmpty() || !clean(activeLine).isEmpty()) return false;
        return nodeCount > DENSE_GRAPH_THRESHOLD;
    }

    /** Formats a hierarchical research line label ("a/b" -> "a › b"), matching Web map-scope-ui.js. */
    public static String formatLineLabel(String line) {
        String text = clean(line);
        if (text.isEmpty()) return "";
        String[] parts = text.split("/");
        StringBuilder out = new StringBuilder();
        for (String part : parts) {
            String trimmed = part == null ? "" : part.trim();
            if (trimmed.isEmpty()) continue;
            if (out.length() > 0) out.append(" › ");
            out.append(trimmed);
        }
        return out.toString();
    }

    public static String viewPrefKey(String serverUrl, String user, String projectId) {
        return KEY_VIEW_PREFIX + clean(serverUrl) + "|" + clean(user) + "|" + clean(projectId);
    }

    public static String denseDismissPrefKey(String serverUrl, String user) {
        return KEY_DENSE_DISMISSED + clean(serverUrl) + "|" + clean(user);
    }

    public static String loadSimpleMapModeName(Context c, AccountSession session, boolean hasLocate) {
        if (hasLocate) return MODE_FORCE;
        if (c == null || session == null) return MODE_ROADMAP;
        SharedPreferences prefs = c.getApplicationContext().getSharedPreferences(PREFS, 0);
        String raw = prefs.getString(viewPrefKey(session.serverUrl, session.user, session.projectId), null);
        return parseStoredMode(raw, true, false);
    }

    public static void saveSimpleMapModeName(Context c, AccountSession session, String modeName) {
        if (c == null || session == null) return;
        String normalized = parseStoredMode(modeName, true, false);
        c.getApplicationContext()
                .getSharedPreferences(PREFS, 0)
                .edit()
                .putString(viewPrefKey(session.serverUrl, session.user, session.projectId), normalized)
                .apply();
    }

    public static boolean isDenseBannerDismissed(Context c, AccountSession session) {
        if (c == null || session == null) return false;
        return c.getApplicationContext()
                .getSharedPreferences(PREFS, 0)
                .getBoolean(denseDismissPrefKey(session.serverUrl, session.user), false);
    }

    public static void dismissDenseBanner(Context c, AccountSession session) {
        if (c == null || session == null) return;
        c.getApplicationContext()
                .getSharedPreferences(PREFS, 0)
                .edit()
                .putBoolean(denseDismissPrefKey(session.serverUrl, session.user), true)
                .apply();
    }

    private static String clean(String value) {
        return value == null ? "" : value.trim();
    }
}
