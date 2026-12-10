/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.search;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Map;
import java.util.regex.Pattern;

/**
 * Pure-Java T-0497 multi-term CJK/ASCII fuzzy text matching, query folding/tokenization,
 * graph node search matching, and highlight span extraction (parity with web {@code feed-search.js}
 * and {@code graph-filter.js}).
 */
public final class FuzzyTextSearch {
    private FuzzyTextSearch() {}

    private static final String CJK_CLASS =
            "\\u3040-\\u30ff\\u3400-\\u4dbf\\u4e00-\\u9fff\\uf900-\\ufaff\\uac00-\\ud7af";
    private static final Pattern CJK_TO_ASCII = Pattern.compile("([" + CJK_CLASS + "])([a-z0-9])");
    private static final Pattern ASCII_TO_CJK = Pattern.compile("([a-z0-9])([" + CJK_CLASS + "])");
    private static final Pattern NON_TOKEN_RUN = Pattern.compile("[^\\p{L}\\p{N}_.:-]+");
    private static final Pattern MULTI_CONNECTOR = Pattern.compile("[-_:.]{2,}");
    private static final Pattern LEADING_CONNECTOR = Pattern.compile("(^|[^a-z0-9])[-_:.]+");
    private static final Pattern TRAILING_CONNECTOR = Pattern.compile("[-_:.]+($|[^a-z0-9])");
    private static final Pattern COMPACT_STRIP =
            Pattern.compile("[\\s/_\\-.:,，。、（）()【】\\[\\]·#]+");
    private static final Pattern WORD_SPLIT = COMPACT_STRIP;
    static final Pattern UID_ALPHA_NUM = Pattern.compile("^([a-z]+)0*(\\d+)$");
    static final Pattern PURE_UID_DIGITS = Pattern.compile("^\\d{1,6}$");

    private static boolean isWordBoundaryChar(char ch) {
        return Character.isWhitespace(ch)
                || ch == '/' || ch == '_' || ch == '-' || ch == '.' || ch == ':'
                || ch == ',' || ch == '，' || ch == '。' || ch == '、'
                || ch == '（' || ch == '）' || ch == '(' || ch == ')'
                || ch == '【' || ch == '】' || ch == '[' || ch == ']'
                || ch == '·' || ch == '#';
    }

    static boolean isCjkChar(char ch) {
        return (ch >= 0x3040 && ch <= 0x30FF)
                || (ch >= 0x3400 && ch <= 0x4DBF)
                || (ch >= 0x4E00 && ch <= 0x9FFF)
                || (ch >= 0xF900 && ch <= 0xFAFF)
                || (ch >= 0xAC00 && ch <= 0xD7AF);
    }

    static boolean containsCjk(String s) {
        for (int i = 0; i < s.length(); i++) {
            if (isCjkChar(s.charAt(i))) return true;
        }
        return false;
    }

    private static boolean hasNonAscii(String s) {
        for (int i = 0; i < s.length(); i++) {
            if (s.charAt(i) > 0x7F) return true;
        }
        return false;
    }

    /** Full-width ASCII folding, lowercase, and whitespace collapse (T-0497 parity with web feed-search.js). */
    public static String foldSearchText(String raw) {
        if (raw == null || raw.isEmpty()) return "";
        StringBuilder sb = new StringBuilder(raw.length());
        boolean lastSpace = true;
        for (int i = 0; i < raw.length(); i++) {
            char ch = raw.charAt(i);
            if (ch >= 0xFF01 && ch <= 0xFF5E) {
                ch = (char) (ch - 0xFEE0);
            } else if (ch == '　') {
                ch = ' ';
            }
            if (Character.isWhitespace(ch)) {
                if (!lastSpace) {
                    sb.append(' ');
                    lastSpace = true;
                }
            } else {
                sb.append(Character.toLowerCase(ch));
                lastSpace = false;
            }
        }
        int len = sb.length();
        if (len > 0 && sb.charAt(len - 1) == ' ') {
            sb.setLength(len - 1);
        }
        return sb.toString();
    }

    /**
     * Splits a user query into deduplicated search terms across whitespace, separator punctuation,
     * and CJK/ASCII script boundaries while preserving single ASCII identifier connectors
     * (e.g. {@code T-0341}, {@code branch:search}, {@code kv_v4}; {@code 最新apk} -&gt; {@code ["最新", "apk"]}).
     */
    public static List<String> tokenizeSearchQuery(String raw) {
        String folded = foldSearchText(raw);
        if (folded.isEmpty()) return Collections.emptyList();
        String s = CJK_TO_ASCII.matcher(folded).replaceAll("$1 $2");
        s = ASCII_TO_CJK.matcher(s).replaceAll("$1 $2");
        s = NON_TOKEN_RUN.matcher(s).replaceAll(" ");
        s = MULTI_CONNECTOR.matcher(s).replaceAll(" ");
        s = LEADING_CONNECTOR.matcher(s).replaceAll("$1 ");
        s = TRAILING_CONNECTOR.matcher(s).replaceAll(" $1");
        s = s.trim();
        if (s.isEmpty()) return Collections.emptyList();
        LinkedHashSet<String> seen = new LinkedHashSet<>();
        for (String tok : s.split("\\s+")) {
            if (!tok.isEmpty()) seen.add(tok);
        }
        return new ArrayList<>(seen);
    }

    static String compactSearchText(String folded) {
        if (folded == null || folded.isEmpty()) return "";
        return COMPACT_STRIP.matcher(folded).replaceAll("");
    }

    static String normalizedUidCompact(String raw) {
        return normalizedUidFromCompact(compactSearchText(foldSearchText(raw)));
    }

    static String normalizedUidFromCompact(String compact) {
        if (compact == null || compact.isEmpty()) return "";
        return UID_ALPHA_NUM.matcher(compact).replaceFirst("$1$2");
    }

    private static double bigramDice(String a, String b) {
        if (a == null || b == null || a.length() < 2 || b.length() < 2) return 0.0;
        Map<String, Integer> mapA = new HashMap<>();
        for (int i = 0; i < a.length() - 1; i++) {
            String g = a.substring(i, i + 2);
            Integer prev = mapA.get(g);
            mapA.put(g, prev == null ? 1 : prev + 1);
        }
        int common = 0;
        for (int i = 0; i < b.length() - 1; i++) {
            String g = b.substring(i, i + 2);
            Integer n = mapA.get(g);
            if (n != null && n > 0) {
                common++;
                mapA.put(g, n - 1);
            }
        }
        return (2.0 * common) / ((a.length() - 1) + (b.length() - 1));
    }

    private static boolean withinEditDistanceOne(String a, String b) {
        if (a == null || b == null) return false;
        int la = a.length();
        int lb = b.length();
        if (lb < 3 || Math.abs(la - lb) > 1) return false;
        if (a.equals(b)) return true;
        int i = 0;
        int j = 0;
        int edits = 0;
        while (i < la && j < lb) {
            if (a.charAt(i) == b.charAt(j)) {
                i++;
                j++;
            } else {
                if (edits == 0 && i + 1 < la && j + 1 < lb
                        && a.charAt(i) == b.charAt(j + 1)
                        && a.charAt(i + 1) == b.charAt(j)) {
                    edits++;
                    i += 2;
                    j += 2;
                    continue;
                }
                if (++edits > 1) return false;
                if (la > lb) i++;
                else if (lb > la) j++;
                else {
                    i++;
                    j++;
                }
            }
        }
        if (i < la || j < lb) edits++;
        return edits <= 1;
    }

    /**
     * Scores how well a single query token matches {@code rawField} in {@code [0, 1]} (T-0497).
     * Supports exact, prefix, word-boundary substring, compact/UID, ordered subsequence,
     * and 1-edit / adjacent transposition / bigram typo tolerance for both CJK and Latin.
     */
    public static double fuzzyTextScore(String rawField, String rawQuery) {
        return fuzzyTextScore(rawField, rawQuery, true);
    }

    public static double fuzzyTextScore(String rawField, String rawQuery, boolean allowLooseFuzzy) {
        String field = foldSearchText(rawField);
        String query = foldSearchText(rawQuery);
        return fuzzyTextScoreFolded(field, null, query, null, allowLooseFuzzy);
    }

    static double fuzzyTextScoreFolded(
            String field, String fCompactPre, String query, String qCompactPre, boolean allowLooseFuzzy) {
        if (field == null || query == null || field.isEmpty() || query.isEmpty()) return 0.0;
        if (field.equals(query)) return 1.0;
        if (field.startsWith(query)) return 0.94;

        int idx = field.indexOf(query);
        if (idx >= 0) {
            boolean atBoundary = idx == 0 || isWordBoundaryChar(field.charAt(idx - 1));
            double posBonus = Math.max(0.0, 0.05 * (1.0 - (double) idx / Math.max(field.length(), 1)));
            return (atBoundary ? 0.86 : 0.78) + posBonus;
        }

        String fCompact = fCompactPre != null ? fCompactPre : compactSearchText(field);
        String qCompact = qCompactPre != null ? qCompactPre : compactSearchText(query);
        if (qCompact.isEmpty()) return 0.0;
        if (fCompact.equals(qCompact)) return 0.96;
        int cIdx = fCompact.indexOf(qCompact);
        if (cIdx >= 0) {
            return 0.82 + Math.max(0.0, 0.04 * (1.0 - (double) cIdx / Math.max(fCompact.length(), 1)));
        }

        if (!allowLooseFuzzy) return 0.0;

        boolean queryHasNonAscii = hasNonAscii(qCompact);

        // Ordered subsequence fuzzy match (CJK >= 2 chars; pure ASCII >= 4 chars per Go search_query.go
        // so short 2-3 letter ASCII tokens like "arm"/"apk" never falsely match across unrelated words).
        if ((queryHasNonAscii && qCompact.length() >= 2) || qCompact.length() >= 4) {
            int qi = 0;
            int firstPos = -1;
            int lastPos = -1;
            int consecutive = 0;
            int boundaryHits = 0;
            int prevMatch = -2;
            for (int fi = 0; fi < field.length() && qi < qCompact.length(); fi++) {
                if (field.charAt(fi) == qCompact.charAt(qi)) {
                    if (firstPos < 0) firstPos = fi;
                    lastPos = fi;
                    if (fi == prevMatch + 1) consecutive++;
                    if (fi == 0 || isWordBoundaryChar(field.charAt(fi - 1))) boundaryHits++;
                    prevMatch = fi;
                    qi++;
                }
            }
            if (qi == qCompact.length()) {
                int span = Math.max(1, lastPos - firstPos + 1);
                double density = (double) qCompact.length() / span;
                double minDensity = qCompact.length() <= 2 ? 0.34 : 0.16;
                if (density >= minDensity) {
                    double contiguity = (double) consecutive / Math.max(1, qCompact.length() - 1);
                    double boundaryRatio = (double) boundaryHits / qCompact.length();
                    return Math.min(0.74, 0.34 + density * 0.24 + contiguity * 0.12 + boundaryRatio * 0.08);
                }
            }
        }

        // Typo / transposition tolerance: pure ASCII requires >= 4 chars (per Go FuzzyWordQuality,
        // preventing 3-letter false hits like "apk"/"arm" <-> "ark"); CJK allows >= 3 chars or 2-char swap.
        if (qCompact.length() >= 4 || (queryHasNonAscii && qCompact.length() >= 3)) {
            String[] words = WORD_SPLIT.split(field);
            double bestTypo = 0.0;
            for (String w : words) {
                if (w.length() < 3 || Math.abs(w.length() - qCompact.length()) > 2) continue;
                if (withinEditDistanceOne(w, qCompact)) {
                    bestTypo = Math.max(bestTypo, 0.64);
                } else if (qCompact.length() >= 4 && w.length() >= 4) {
                    double dice = bigramDice(w, qCompact);
                    if (dice >= 0.62) bestTypo = Math.max(bestTypo, 0.42 + dice * 0.22);
                }
            }
            if (bestTypo > 0.0) return bestTypo;
        } else if (qCompact.length() == 2 && queryHasNonAscii) {
            String swapped = "" + qCompact.charAt(1) + qCompact.charAt(0);
            if (fCompact.contains(swapped)) return 0.56;
        }

        return 0.0;
    }

    /**
     * Multi-term CJK/ASCII graph node search matcher (T-0497 parity with web {@code graph-filter.js}).
     */
    public static boolean matchesGraphSearch(String searchable, String query) {
        String qFold = foldSearchText(query);
        if (qFold.isEmpty()) return true;
        String field = foldSearchText(searchable);
        if (field.isEmpty()) return false;
        if (field.contains(qFold)) return true;
        List<String> tokens = tokenizeSearchQuery(qFold);
        if (tokens.isEmpty()) return false;
        if (tokens.size() == 1) {
            return fuzzyTextScore(field, tokens.get(0), true) > 0.0;
        }
        for (String tok : tokens) {
            if (!field.contains(tok) && fuzzyTextScore(field, tok, false) <= 0.0) {
                return false;
            }
        }
        return true;
    }

    /**
     * Finds non-overlapping {@code [start, end]} character spans in {@code text} matching any
     * query token (split across whitespace/punctuation and CJK/ASCII boundaries, sorted longest-first,
     * capped at 8 tokens; case- and full-width-insensitive).
     */
    public static List<int[]> highlightSpans(String text, String query) {
        if (text == null || text.isEmpty() || query == null || query.trim().isEmpty()) {
            return Collections.emptyList();
        }
        List<String> rawTokens = tokenizeSearchQuery(query);
        List<String> tokens = new ArrayList<>();
        if (rawTokens.isEmpty()) {
            String f = foldSearchText(query);
            if (!f.isEmpty()) tokens.add(f);
        } else {
            tokens.addAll(rawTokens);
        }
        tokens.sort((a, b) -> Integer.compare(b.length(), a.length()));
        if (tokens.size() > 8) {
            tokens = tokens.subList(0, 8);
        }
        int len = text.length();
        StringBuilder shadow = new StringBuilder(len);
        for (int i = 0; i < len; i++) {
            char ch = text.charAt(i);
            if (ch >= 0xFF01 && ch <= 0xFF5E) ch = (char) (ch - 0xFEE0);
            else if (ch == '　') ch = ' ';
            shadow.append(Character.toLowerCase(ch));
        }
        String lower = shadow.toString();
        boolean[] covered = new boolean[len];
        List<int[]> spans = new ArrayList<>();
        for (String tok : tokens) {
            if (tok.isEmpty()) continue;
            int idx = 0;
            while ((idx = lower.indexOf(tok, idx)) >= 0) {
                int end = Math.min(len, idx + tok.length());
                boolean overlaps = false;
                for (int k = idx; k < end; k++) {
                    if (covered[k]) {
                        overlaps = true;
                        break;
                    }
                }
                if (!overlaps) {
                    for (int k = idx; k < end; k++) covered[k] = true;
                    spans.add(new int[]{idx, end});
                }
                idx = end;
            }
        }
        spans.sort((a, b) -> Integer.compare(a[0], b[0]));
        return spans;
    }
}
