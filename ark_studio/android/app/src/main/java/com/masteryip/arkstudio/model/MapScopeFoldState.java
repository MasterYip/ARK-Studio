/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;

import java.util.Arrays;
import java.util.Collection;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * Pure-Java persistence and default-collapsed fold-state helper for Map / Topic scope explorers
 * (T-0357):
 * <ul>
 *   <li>On first open (no saved state for this project yet), top-level sections ({@code 专题} &amp;
 *       {@code 研究线}) default to collapsed.</li>
 *   <li>Every expand/collapse toggle is persisted cleanly as a JSON array string (including
 *       {@code "[]"} when the user intentionally expanded every section, cleanly distinguished
 *       from unset {@code null} / empty string).</li>
 *   <li>Active keyword filtering temporarily bypasses folding without mutating persisted memory.</li>
 * </ul>
 */
public final class MapScopeFoldState {
    public static final String SEC_TOPICS = "sec_topics";
    public static final String SEC_LINES = "sec_lines";
    public static final String SEC_OUTLINE = "sec_outline";

    public static final List<String> SIMPLE_MAP_DEFAULTS = Collections.unmodifiableList(
            Arrays.asList(SEC_TOPICS, SEC_LINES));
    public static final List<String> FULL_EXPLORER_DEFAULTS = Collections.unmodifiableList(
            Arrays.asList(SEC_TOPICS, SEC_LINES, SEC_OUTLINE));

    private MapScopeFoldState() {}

    /**
     * Decodes a persisted fold-state string into a mutable set of closed keys.
     * Returns {@code defaultClosed} when no preference has been saved yet ({@code null} or blank).
     */
    public static Set<String> decode(String savedRaw, Collection<String> defaultClosed) {
        LinkedHashSet<String> out = new LinkedHashSet<>();
        if (savedRaw == null || savedRaw.trim().isEmpty()) {
            if (defaultClosed != null) {
                for (String k : defaultClosed) {
                    if (k != null && !k.trim().isEmpty()) out.add(k.trim());
                }
            }
            return out;
        }
        try {
            JSONArray arr = new JSONArray(savedRaw);
            for (int i = 0; i < arr.length(); i++) {
                String k = arr.optString(i, "").trim();
                if (!k.isEmpty()) out.add(k);
            }
            return out;
        } catch (Exception ignored) {
            if (defaultClosed != null) {
                for (String k : defaultClosed) {
                    if (k != null && !k.trim().isEmpty()) out.add(k.trim());
                }
            }
            return out;
        }
    }

    /** Encodes a set of closed keys as a JSON array string (never empty; {@code "[]"} when all expanded). */
    public static String encode(Collection<String> closed) {
        JSONArray arr = new JSONArray();
        if (closed != null) {
            LinkedHashSet<String> unique = new LinkedHashSet<>();
            for (String k : closed) {
                if (k != null && !k.trim().isEmpty()) unique.add(k.trim());
            }
            for (String k : unique) arr.put(k);
        }
        return arr.toString();
    }

    /** Toggles {@code key} in {@code closed} and returns {@code true} if it is now folded. */
    public static boolean toggle(Set<String> closed, String key) {
        if (closed == null || key == null || key.trim().isEmpty()) return false;
        String clean = key.trim();
        if (closed.remove(clean)) {
            return false;
        }
        closed.add(clean);
        return true;
    }

    /** Returns {@code true} if {@code key} should render folded (always expanded while searching). */
    public static boolean isFolded(Set<String> closed, String key, boolean searching) {
        if (searching || closed == null || key == null) return false;
        return closed.contains(key);
    }
}
