/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java helper that extracts nearby project ID hints ({@code prj_...}) from session or prose
 * context around a clicked unit UID capsule (e.g. {@code F-0084 (项目 ARK_Develop / prj_4ff3b6973d)})
 * and orders cross-project fallback candidates cleanly (T-0478).
 */
public final class UnitLinkHint {
    private static final Pattern PROJECT_ID_RE = Pattern.compile("\\b(prj_[A-Za-z0-9]{4,32})\\b");
    private static final Pattern UNIT_HREF_RE = Pattern.compile(
            "^(?:unit:)?(?:(prj_[A-Za-z0-9]+)/)?([A-Za-z]{1,8}-\\d{1,10})(?:#.*)?$");
    private static final Pattern API_UNIT_PATH_RE = Pattern.compile(
            "^/api/(?:agent/v1/)?(?:units|reviews)/([A-Za-z]{1,8}-\\d{1,10})/?$");
    /** Max character distance on the same line to treat a project ID as explicitly qualifying a UID. */
    private static final int ADJACENT_SAME_LINE_CHARS = 80;

    private UnitLinkHint() {}

    /** Result of analyzing prose context around a clicked unit link. */
    public static final class Extraction {
        public static final Extraction EMPTY = new Extraction("", Collections.emptyList());

        /**
         * Explicitly adjacent project ID (same line within {@value #ADJACENT_SAME_LINE_CHARS} chars
         * of the clicked UID, or explicit {@code prj_xxx/UID} prefix); empty if none.
         */
        public final String preferredProjectId;
        /** Other project IDs mentioned in the same message, ranked closest-first. */
        public final List<String> fallbackProjectIds;

        public Extraction(String preferredProjectId, List<String> fallbackProjectIds) {
            this.preferredProjectId = preferredProjectId == null ? "" : preferredProjectId.trim();
            this.fallbackProjectIds = fallbackProjectIds == null || fallbackProjectIds.isEmpty()
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(fallbackProjectIds));
        }

        /** All extracted project IDs in priority order (preferred first, then fallbacks). */
        public List<String> allHints() {
            if (preferredProjectId.isEmpty()) return fallbackProjectIds;
            List<String> out = new ArrayList<>(1 + fallbackProjectIds.size());
            out.add(preferredProjectId);
            out.addAll(fallbackProjectIds);
            return Collections.unmodifiableList(out);
        }
    }

    /** Extracts a bare unit/review-group UID (e.g. {@code F-0084}, {@code RG-85}) from a link href. */
    public static String extractUnitUid(String href) {
        if (href == null) return "";
        String trimmed = href.trim();
        if (trimmed.isEmpty()) return "";
        Matcher m = UNIT_HREF_RE.matcher(trimmed);
        if (m.matches()) return m.group(2).toUpperCase(Locale.ROOT);
        int q = trimmed.indexOf('?');
        String pathOnly = q >= 0 ? trimmed.substring(0, q) : trimmed;
        int hash = pathOnly.indexOf('#');
        if (hash >= 0) pathOnly = pathOnly.substring(0, hash);
        Matcher api = API_UNIT_PATH_RE.matcher(pathOnly);
        if (api.matches()) return api.group(1).toUpperCase(Locale.ROOT);
        return "";
    }

    /**
     * Analyzes {@code contextText} around {@code clickedHref} to find an adjacent qualifying
     * {@code prj_...} ID (if any) plus remaining project IDs ranked by proximity to the clicked UID.
     */
    public static Extraction analyze(String contextText, String clickedHref) {
        if (clickedHref != null) {
            Matcher hm = UNIT_HREF_RE.matcher(clickedHref.trim());
            if (hm.matches() && hm.group(1) != null && !hm.group(1).trim().isEmpty()) {
                return new Extraction(hm.group(1).trim(), Collections.emptyList());
            }
        }
        if (contextText == null || contextText.trim().isEmpty()) return Extraction.EMPTY;

        List<Span> projectSpans = findProjectSpans(contextText);
        if (projectSpans.isEmpty()) return Extraction.EMPTY;

        String uid = extractUnitUid(clickedHref);
        List<Span> uidSpans = uid.isEmpty() ? Collections.emptyList() : findUidSpans(contextText, uid);

        String bestAdjacent = "";
        int bestAdjacentDist = Integer.MAX_VALUE;
        Map<String, Integer> bestDistanceByProj = new LinkedHashMap<>();

        for (Span ps : projectSpans) {
            int dist = Integer.MAX_VALUE;
            boolean sameLineAdjacent = false;
            if (uidSpans.isEmpty()) {
                dist = ps.start;
            } else {
                for (Span us : uidSpans) {
                    int d = spanDistance(us, ps);
                    if (d < dist) dist = d;
                    if (d <= ADJACENT_SAME_LINE_CHARS && onSameLine(contextText, us, ps)) {
                        sameLineAdjacent = true;
                        if (d < bestAdjacentDist) {
                            bestAdjacentDist = d;
                            bestAdjacent = ps.value;
                        }
                    }
                }
            }
            Integer prev = bestDistanceByProj.get(ps.value);
            if (prev == null || dist < prev) {
                bestDistanceByProj.put(ps.value, sameLineAdjacent ? Math.min(dist, ADJACENT_SAME_LINE_CHARS) : dist);
            }
        }

        List<Map.Entry<String, Integer>> entries = new ArrayList<>(bestDistanceByProj.entrySet());
        entries.sort(Comparator.comparingInt(Map.Entry::getValue));

        List<String> fallbacks = new ArrayList<>();
        for (Map.Entry<String, Integer> e : entries) {
            if (!e.getKey().equals(bestAdjacent)) {
                fallbacks.add(e.getKey());
            }
        }
        return new Extraction(bestAdjacent, fallbacks);
    }

    /** Convenience wrapper returning all extracted project IDs in priority order. */
    public static List<String> extractProjectHints(String contextText, String clickedHref) {
        return analyze(contextText, clickedHref).allHints();
    }

    /**
     * Orders candidate project IDs for cross-project 404 resolution: context hints first, then
     * remaining accessible projects, excluding {@code alreadyTriedProjectId} and duplicates.
     */
    public static List<String> orderCandidateProjects(
            String alreadyTriedProjectId,
            List<String> hintProjectIds,
            List<String> accessibleProjectIds) {
        String skip = alreadyTriedProjectId == null ? "" : alreadyTriedProjectId.trim();
        Set<String> seen = new LinkedHashSet<>();
        if (!skip.isEmpty()) seen.add(skip);
        List<String> ordered = new ArrayList<>();
        if (hintProjectIds != null) {
            for (String pid : hintProjectIds) {
                String clean = pid == null ? "" : pid.trim();
                if (!clean.isEmpty() && seen.add(clean)) ordered.add(clean);
            }
        }
        if (accessibleProjectIds != null) {
            for (String pid : accessibleProjectIds) {
                String clean = pid == null ? "" : pid.trim();
                if (!clean.isEmpty() && seen.add(clean)) ordered.add(clean);
            }
        }
        return ordered;
    }

    private static List<Span> findProjectSpans(String text) {
        List<Span> out = new ArrayList<>();
        Matcher m = PROJECT_ID_RE.matcher(text);
        while (m.find()) {
            out.add(new Span(m.group(1), m.start(1), m.end(1)));
        }
        return out;
    }

    private static List<Span> findUidSpans(String text, String uid) {
        List<Span> out = new ArrayList<>();
        Pattern p = Pattern.compile("(?<![A-Za-z0-9_-])" + Pattern.quote(uid) + "(?![A-Za-z0-9_-])",
                Pattern.CASE_INSENSITIVE);
        Matcher m = p.matcher(text);
        while (m.find()) {
            out.add(new Span(uid, m.start(), m.end()));
        }
        return out;
    }

    private static int spanDistance(Span a, Span b) {
        if (a.end <= b.start) return b.start - a.end;
        if (b.end <= a.start) return a.start - b.end;
        return 0;
    }

    private static boolean onSameLine(String text, Span a, Span b) {
        int lo = Math.min(a.end, b.end);
        int hi = Math.max(a.start, b.start);
        for (int i = lo; i < hi && i < text.length(); i++) {
            if (text.charAt(i) == '\n') return false;
        }
        return true;
    }

    private static final class Span {
        final String value;
        final int start;
        final int end;

        Span(String value, int start, int end) {
            this.value = value;
            this.start = start;
            this.end = end;
        }
    }
}
