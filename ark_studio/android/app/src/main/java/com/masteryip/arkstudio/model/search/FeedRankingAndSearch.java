/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.search;

import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.str;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.Instant;
import java.time.LocalDateTime;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;

/**
 * Pure-Java ranking (Zhihu 「推荐」 &amp; 「热榜」), ISO-8601 timestamp parsing, importance
 * normalization, and smart multi-token fuzzy search for Simple Feed items
 * (extracted from {@link SimpleFeedModel} in T-0454).
 */
public final class FeedRankingAndSearch {
    private FeedRankingAndSearch() {}

    /**
     * Smart Zhihu 「推荐」 score ("重要的和新的排前面"): combines importance ({@code P0/P1/critical/high},
     * {@code overdue/blocked}, actionable kind), unread boost, recency freshness curve, and
     * discussion/media tie-bonus.
     */
    public static int recommendScore(FeedItem item, long nowMs) {
        if (item == null) return 0;
        return recommendScoreWithTs(item, parseTimestampMs(item.updatedAt), nowMs);
    }

    private static int recommendScoreWithTs(FeedItem item, long ts, long nowMs) {
        if (item == null) return 0;
        int score = 0;

        // 1. Importance score
        if (SimpleFeedModel.IMPORTANCE_P0.equals(item.importance)
                || SimpleFeedModel.IMPORTANCE_CRITICAL.equals(item.importance)) {
            score += 50;
        } else if (SimpleFeedModel.IMPORTANCE_P1.equals(item.importance)
                || SimpleFeedModel.IMPORTANCE_HIGH.equals(item.importance)) {
            score += 30;
        }
        if (item.overdue || item.blocked) {
            score += 25;
        }
        switch (item.kind) {
            case SimpleFeedModel.KIND_DECISION:
                score += 35;
                break;
            case SimpleFeedModel.KIND_APPROVAL:
                score += 30;
                break;
            case SimpleFeedModel.KIND_ACCEPTANCE:
                score += 28;
                break;
            case SimpleFeedModel.KIND_ASSIGNED:
                score += 26;
                break;
            case SimpleFeedModel.KIND_QUESTION:
                score += 26;
                break;
            case SimpleFeedModel.KIND_SESSION: {
                String st = item.status.toLowerCase(Locale.ROOT);
                if ("running".equals(st) || "waiting".equals(st) || "active".equals(st)
                        || "waiting_user".equals(st)) {
                    score += 22;
                }
                break;
            }
            case SimpleFeedModel.KIND_DELIVERY:
                score += 12;
                break;
            default:
                break;
        }

        // 2. Unread boost
        if (item.unread) {
            score += 32;
        }

        // 3. Freshness recency curve
        if (ts > 0L) {
            long ageMs = Math.max(0L, nowMs - ts);
            if (ageMs < 3_600_000L) {
                score += 35;
            } else if (ageMs < 6L * 3_600_000L) {
                score += 25;
            } else if (ageMs < 24L * 3_600_000L) {
                score += 16;
            } else if (ageMs < 72L * 3_600_000L) {
                score += 8;
            } else if (ageMs < 7L * 24L * 3_600_000L) {
                score += 3;
            }
        }

        // 4. Richness / engagement tie-bonus
        score += Math.min(item.commentCount * 2, 10);
        if (item.hasMedia()) {
            score += 4;
        }
        return score;
    }

    /** Deterministic in-place sort for the Zhihu 「推荐」 tab using {@code nowMs}: unread pinned first, then smart score. */
    public static void sortForRecommend(List<FeedItem> items, long nowMs) {
        if (items == null || items.size() <= 1) return;
        items.sort((a, b) -> {
            int cmpUnread = Boolean.compare(b.unread, a.unread);
            if (cmpUnread != 0) return cmpUnread;
            int cmpScore = Integer.compare(recommendScore(b, nowMs), recommendScore(a, nowMs));
            if (cmpScore != 0) return cmpScore;
            int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
            if (cmpTs != 0) return cmpTs;
            int cmpStr = b.updatedAt.compareTo(a.updatedAt);
            if (cmpStr != 0) return cmpStr;
            int cmpKind = Integer.compare(SimpleFeedModel.priority(b.kind), SimpleFeedModel.priority(a.kind));
            if (cmpKind != 0) return cmpKind;
            return a.uid.compareTo(b.uid);
        });
    }

    /**
     * Authentic Zhihu 「热榜」 ranking score weighing discussion activity, review iteration rounds,
     * actionable urgency, unread freshness, and visual media attachments.
     */
    public static int hotScore(FeedItem item, long nowMs) {
        if (item == null) return 0;
        return hotScoreWithTs(item, parseTimestampMs(item.updatedAt), nowMs);
    }

    private static int hotScoreWithTs(FeedItem item, long ts, long nowMs) {
        if (item == null) return 0;
        int score = 0;

        score += item.commentCount * 14;
        score += item.round * 10;

        if (item.isReviewable()) {
            score += 30;
        }
        if (item.isHighImportance()) {
            score += 25;
            if (item.isCriticalImportance()) score += 10;
        }

        if (item.unread) {
            score += 24;
        }
        if (ts > 0L) {
            long ageMs = Math.max(0L, nowMs - ts);
            if (ageMs < 3_600_000L) {
                score += 24;
            } else if (ageMs < 6L * 3_600_000L) {
                score += 18;
            } else if (ageMs < 24L * 3_600_000L) {
                score += 12;
            } else if (ageMs < 72L * 3_600_000L) {
                score += 6;
            } else if (ageMs < 7L * 24L * 3_600_000L) {
                score += 2;
            }
        }

        if (item.hasMedia()) {
            score += 10;
        }
        if (item.pendingCount > 1) {
            score += Math.min(item.pendingCount * 3, 12);
        }
        return score;
    }

    public static int hotHeatValue(FeedItem item, long nowMs) {
        return Math.max(12, hotScore(item, nowMs));
    }

    /** Deterministic in-place sort for the Zhihu 「热榜」 tab using {@code nowMs}. */
    public static void sortForHotList(List<FeedItem> items, long nowMs) {
        if (items == null || items.size() <= 1) return;
        items.sort((a, b) -> {
            int cmpHot = Integer.compare(hotScore(b, nowMs), hotScore(a, nowMs));
            if (cmpHot != 0) return cmpHot;
            int cmpTs = Long.compare(parseTimestampMs(b.updatedAt), parseTimestampMs(a.updatedAt));
            if (cmpTs != 0) return cmpTs;
            int cmpStr = b.updatedAt.compareTo(a.updatedAt);
            if (cmpStr != 0) return cmpStr;
            int cmpComments = Integer.compare(b.commentCount, a.commentCount);
            if (cmpComments != 0) return cmpComments;
            return Integer.compare(SimpleFeedModel.priority(b.kind), SimpleFeedModel.priority(a.kind));
        });
    }

    /** Parses ISO-8601 timestamps to epoch millis in pure Java (0 if unparseable). */
    public static long parseTimestampMs(String iso) {
        if (iso == null || iso.trim().isEmpty()) return 0L;
        String clean = iso.trim();
        try {
            return OffsetDateTime.parse(clean).toInstant().toEpochMilli();
        } catch (DateTimeParseException ignored) {}
        try {
            return Instant.parse(clean).toEpochMilli();
        } catch (DateTimeParseException ignored) {}
        try {
            return LocalDateTime.parse(clean).toInstant(ZoneOffset.UTC).toEpochMilli();
        } catch (DateTimeParseException ignored) {}
        if (clean.length() >= 19 && clean.charAt(10) == ' ') {
            try {
                return LocalDateTime.parse(clean.substring(0, 19).replace(' ', 'T'))
                        .toInstant(ZoneOffset.UTC).toEpochMilli();
            } catch (DateTimeParseException ignored) {}
        }
        return 0L;
    }

    public static String parseImportance(JSONObject item) {
        if (item == null) return "";
        String[] stringKeys = {"importance", "priority", "severity", "urgency", "level"};
        for (String key : stringKeys) {
            if (!item.has(key) || item.isNull(key)) continue;
            Object raw = item.opt(key);
            if (raw instanceof Number) {
                int num = ((Number) raw).intValue();
                if ("priority".equals(key) || "level".equals(key)) {
                    if (num <= 0) return SimpleFeedModel.IMPORTANCE_P0;
                    if (num == 1) return SimpleFeedModel.IMPORTANCE_P1;
                    if (num == 2) return SimpleFeedModel.IMPORTANCE_P2;
                    return SimpleFeedModel.IMPORTANCE_LOW;
                }
                if (num >= 80) return SimpleFeedModel.IMPORTANCE_CRITICAL;
                if (num >= 50) return SimpleFeedModel.IMPORTANCE_HIGH;
                if (num >= 20) return SimpleFeedModel.IMPORTANCE_NORMAL;
                return SimpleFeedModel.IMPORTANCE_LOW;
            }
            String norm = normalizeImportance(str(item, key));
            if (!norm.isEmpty()) return norm;
        }
        return "";
    }

    public static String normalizeImportance(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "";
        String v = raw.trim().toLowerCase(Locale.ROOT);
        switch (v) {
            case "p0":
            case "0":
            case "sev0":
            case "blocker":
                return SimpleFeedModel.IMPORTANCE_P0;
            case "critical":
            case "urgent":
            case "highest":
                return SimpleFeedModel.IMPORTANCE_CRITICAL;
            case "p1":
            case "1":
            case "sev1":
                return SimpleFeedModel.IMPORTANCE_P1;
            case "high":
            case "important":
                return SimpleFeedModel.IMPORTANCE_HIGH;
            case "p2":
            case "2":
            case "sev2":
                return SimpleFeedModel.IMPORTANCE_P2;
            case "normal":
            case "medium":
            case "default":
                return SimpleFeedModel.IMPORTANCE_NORMAL;
            case "p3":
            case "p4":
            case "low":
            case "minor":
                return SimpleFeedModel.IMPORTANCE_LOW;
            default:
                return "";
        }
    }

    // ------------------------------------------------ T-0497 Multi-Term CJK/ASCII Fuzzy Search

    public static String foldSearchText(String raw) {
        return FuzzyTextSearch.foldSearchText(raw);
    }

    public static List<String> tokenizeSearchQuery(String raw) {
        return FuzzyTextSearch.tokenizeSearchQuery(raw);
    }

    public static double fuzzyTextScore(String rawField, String rawQuery) {
        return FuzzyTextSearch.fuzzyTextScore(rawField, rawQuery, true);
    }

    public static boolean matchesGraphSearch(String searchable, String query) {
        return FuzzyTextSearch.matchesGraphSearch(searchable, query);
    }

    public static List<int[]> highlightSpans(String text, String query) {
        return FuzzyTextSearch.highlightSpans(text, query);
    }

    private static final int MAX_QUERY_TOKENS = 12;

    private static final class PreparedTerm {
        final String folded;
        final String compact;
        final String uidNorm;
        final String pureDigitNum;
        final boolean hasCjk;

        PreparedTerm(String folded) {
            this.folded = folded;
            this.compact = FuzzyTextSearch.compactSearchText(folded);
            this.uidNorm = FuzzyTextSearch.normalizedUidFromCompact(this.compact);
            this.pureDigitNum = FuzzyTextSearch.PURE_UID_DIGITS.matcher(folded).matches()
                    ? String.valueOf(Long.parseLong(folded)) : "";
            this.hasCjk = FuzzyTextSearch.containsCjk(folded);
        }
    }

    private static final class PreparedQuery {
        final String trimmed;
        final String qFold;
        final String qCompact;
        final String qUidNorm;
        final boolean pureUidDigits;
        final PreparedTerm phrase;
        final List<PreparedTerm> terms;

        PreparedQuery(String trimmed, String qFold, List<PreparedTerm> terms) {
            this.trimmed = trimmed;
            this.qFold = qFold;
            this.phrase = new PreparedTerm(qFold);
            this.qCompact = this.phrase.compact;
            this.qUidNorm = this.phrase.uidNorm;
            this.pureUidDigits = FuzzyTextSearch.PURE_UID_DIGITS.matcher(this.qCompact).matches();
            this.terms = terms;
        }
    }

    private static final class PreparedField {
        final String folded;
        private String compact;

        PreparedField(String raw) {
            this.folded = FuzzyTextSearch.foldSearchText(raw);
            if (this.folded.isEmpty()) this.compact = "";
        }

        double score(PreparedTerm t, boolean allowLoose) {
            if (folded.isEmpty()) return 0.0;
            if (compact == null) compact = FuzzyTextSearch.compactSearchText(folded);
            return FuzzyTextSearch.fuzzyTextScoreFolded(folded, compact, t.folded, t.compact, allowLoose);
        }
    }

    private static final class PreparedItem {
        final String primaryUid;
        final String primaryUidNorm;
        final String primaryUidNum;
        final List<String> memberUidNorms;
        final PreparedField uid;
        final PreparedField title;
        final PreparedField reviewNote;
        final PreparedField branch;
        final PreparedField tag;
        final PreparedField people;
        final PreparedField meta;
        final PreparedField body;

        PreparedItem(FeedItem item) {
            this.primaryUid = !item.unitUid.isEmpty() ? item.unitUid : item.uid;
            this.primaryUidNorm = FuzzyTextSearch.normalizedUidCompact(this.primaryUid);
            Matcher numMatch = FuzzyTextSearch.UID_ALPHA_NUM.matcher(this.primaryUidNorm);
            this.primaryUidNum = numMatch.matches() ? numMatch.group(2) : "";

            StringBuilder uidBuf = new StringBuilder();
            if (!item.unitUid.isEmpty()) uidBuf.append(item.unitUid);
            if (!item.uid.isEmpty() && !item.uid.equals(item.unitUid)) {
                if (uidBuf.length() > 0) uidBuf.append(' ');
                uidBuf.append(item.uid);
            }
            List<String> mNorms = Collections.emptyList();
            if (!item.groupMemberUids.isEmpty()) {
                mNorms = new ArrayList<>(item.groupMemberUids.size());
                for (String mUid : item.groupMemberUids) {
                    if (mUid != null && !mUid.isEmpty()) {
                        if (uidBuf.length() > 0) uidBuf.append(' ');
                        uidBuf.append(mUid);
                        String mn = FuzzyTextSearch.normalizedUidCompact(mUid);
                        if (!mn.isEmpty()) mNorms.add(mn);
                    }
                }
            }
            this.memberUidNorms = mNorms;

            StringBuilder branchBuf = new StringBuilder();
            StringBuilder tagBuf = new StringBuilder();
            if (item.rawItem != null) {
                JSONArray tagsArr = item.rawItem.optJSONArray("tags");
                if (tagsArr != null) {
                    for (int i = 0; i < tagsArr.length(); i++) {
                        String t = tagsArr.optString(i, "").trim();
                        if (t.isEmpty()) continue;
                        if (tagBuf.length() > 0) tagBuf.append(' ');
                        tagBuf.append(t);
                        if (t.startsWith("branch:") && t.length() > 7) {
                            if (branchBuf.length() > 0) branchBuf.append(' ');
                            branchBuf.append(t.substring(7));
                        }
                    }
                }
            }
            this.uid = new PreparedField(uidBuf.toString());
            this.title = new PreparedField(item.title);
            this.reviewNote = new PreparedField(item.reviewNote);
            this.branch = new PreparedField(branchBuf.toString());
            this.tag = new PreparedField(tagBuf.toString());
            this.people = new PreparedField(joinNonEmpty(
                    item.effectiveAssignee, item.authorLabel, item.rawAuthor, item.projectName));
            this.meta = new PreparedField(joinNonEmpty(item.unitType, item.status, kindSearchAliases(item.kind)));
            this.body = new PreparedField(joinNonEmpty(item.excerpt, item.bodyText, item.kind));
        }
    }

    private static final class ScoredCandidate {
        final FeedItem item;
        final double rankScore;
        final int hotScore;
        final long timestampMs;

        ScoredCandidate(FeedItem item, double rankScore, int hotScore, long timestampMs) {
            this.item = item;
            this.rankScore = rankScore;
            this.hotScore = hotScore;
            this.timestampMs = timestampMs;
        }
    }

    private static PreparedQuery prepareQuery(String query) {
        String trimmed = query == null ? "" : query.trim();
        String qFold = FuzzyTextSearch.foldSearchText(trimmed);
        if (qFold.isEmpty()) {
            return new PreparedQuery("", "", Collections.emptyList());
        }
        List<String> rawTerms = FuzzyTextSearch.tokenizeSearchQuery(qFold);
        int limit = Math.min(rawTerms.size(), MAX_QUERY_TOKENS);
        List<PreparedTerm> terms = new ArrayList<>(limit);
        for (int i = 0; i < limit; i++) {
            terms.add(new PreparedTerm(rawTerms.get(i)));
        }
        return new PreparedQuery(trimmed, qFold, terms);
    }

    /**
     * Filters and ranks feed items for an active search query (T-0497 parity with web
     * {@code feed-search.js#filterSearchAllNodes}): ignores channel/scope filters and sorts by
     * composite {@link #searchRankScore} -> {@link #hotScore} -> updatedAt -> uid.
     */
    public static List<FeedItem> filterAndSortSearch(List<FeedItem> items, String query, long nowMs) {
        if (items == null || items.isEmpty()) return Collections.emptyList();
        PreparedQuery pq = prepareQuery(query);
        if (pq.qFold.isEmpty()) return Collections.emptyList();
        List<ScoredCandidate> candidates = new ArrayList<>();
        for (FeedItem it : items) {
            if (it == null) continue;
            long ts = parseTimestampMs(it.updatedAt);
            int heat = hotScoreWithTs(it, ts, nowMs);
            int rec = recommendScoreWithTs(it, ts, nowMs);
            double score = searchRankScorePrepared(it, pq, heat, rec);
            if (score <= 0.0) continue;
            candidates.add(new ScoredCandidate(it, score, heat, ts));
        }
        candidates.sort((a, b) -> {
            int cmpRank = Double.compare(b.rankScore, a.rankScore);
            if (cmpRank != 0) return cmpRank;
            int cmpHot = Integer.compare(b.hotScore, a.hotScore);
            if (cmpHot != 0) return cmpHot;
            int cmpTs = Long.compare(b.timestampMs, a.timestampMs);
            if (cmpTs != 0) return cmpTs;
            return a.item.uid.compareTo(b.item.uid);
        });
        List<FeedItem> out = new ArrayList<>(candidates.size());
        for (ScoredCandidate c : candidates) out.add(c.item);
        return out;
    }

    /**
     * Merges local feed items with remote {@code /api/units?q=} hits, deduplicating by
     * {@code projectId + unitUid} and carrying over {@code remoteMatchedQuery/serverMatch/serverRank}
     * onto non-mutated copies of matching local items (T-0497 parity with web {@code mergeFeedWithAllNodes}).
     */
    public static List<FeedItem> mergeWithRemoteSearch(
            List<FeedItem> base, List<FeedItem> remote, String query) {
        int baseSize = base == null ? 0 : base.size();
        int remoteSize = remote == null ? 0 : remote.size();
        List<FeedItem> out = new ArrayList<>(baseSize + remoteSize);
        Map<String, Integer> seenUnitIdx = new HashMap<>(baseSize + remoteSize);
        Map<String, Integer> memberToGroupIdx = new HashMap<>(baseSize);
        if (base != null) {
            for (FeedItem it : base) {
                if (it == null) continue;
                int idx = out.size();
                out.add(it);
                if (!it.unitUid.isEmpty()) {
                    seenUnitIdx.putIfAbsent(it.projectId + "\n" + it.unitUid, idx);
                }
                for (String mUid : it.groupMemberUids) {
                    if (mUid != null && !mUid.isEmpty()) {
                        memberToGroupIdx.putIfAbsent(it.projectId + "\n" + mUid, idx);
                    }
                }
            }
        }
        if (remote != null) {
            String q = query == null ? "" : query.trim();
            for (FeedItem node : remote) {
                if (node == null || node.unitUid.isEmpty()) continue;
                String key = node.projectId + "\n" + node.unitUid;
                Integer existingIdx = seenUnitIdx.get(key);
                if (existingIdx == null) {
                    existingIdx = memberToGroupIdx.get(key);
                }
                if (existingIdx != null) {
                    FeedItem existing = out.get(existingIdx);
                    if (node.serverMatch) {
                        boolean sameQuery = existing.serverMatch
                                && q.equalsIgnoreCase(existing.remoteMatchedQuery);
                        boolean betterRank = node.serverRank >= 0
                                && (existing.serverRank < 0 || node.serverRank < existing.serverRank);
                        if (!sameQuery || betterRank) {
                            String mq = !node.remoteMatchedQuery.isEmpty() ? node.remoteMatchedQuery : q;
                            int rank = !sameQuery ? node.serverRank
                                    : (existing.serverRank < 0 ? node.serverRank
                                            : Math.min(existing.serverRank, node.serverRank));
                            out.set(existingIdx, existing.withServerMatch(mq, rank));
                        }
                    }
                    continue;
                }
                seenUnitIdx.put(key, out.size());
                out.add(node);
            }
        }
        return out;
    }

    /**
     * Smart fuzzy + multi-token search matcher (T-0497 parity): supports CJK/ASCII script-boundary
     * splitting, full-width folding, out-of-order multi-term queries with all-terms priority and
     * partial-term fallback, separator-insensitive UID matching, non-contiguous CJK matching,
     * kind aliases, and 1-edit / transposition / bigram typo tolerance.
     */
    public static boolean matchesQuery(FeedItem item, String query) {
        if (item == null || query == null || query.trim().isEmpty()) return true;
        return searchMatchScore(item, query) > 0.0;
    }

    /** Returns an integer relevance score (rounded {@link #searchMatchScore}) for backward compatibility. */
    public static int smartQueryScore(FeedItem item, String query) {
        if (item == null || query == null) return 0;
        if (query.trim().isEmpty()) return 1;
        return (int) Math.round(searchMatchScore(item, query));
    }

    /**
     * Pure relevance score (&gt;= 0) of a feed item against a user search query (T-0497 parity with
     * web {@code feed-search.js#searchMatchScore}).
     */
    public static double searchMatchScore(FeedItem item, String query) {
        if (item == null) return 0.0;
        PreparedQuery pq = prepareQuery(query);
        if (pq.qFold.isEmpty()) return 0.0;
        return searchMatchScorePrepared(item, pq);
    }

    private static double searchMatchScorePrepared(FeedItem item, PreparedQuery pq) {
        PreparedItem pi = new PreparedItem(item);
        double phraseScore = scoreSingleTerm(pq.phrase, pi);
        if (pq.terms.size() <= 1) {
            if (phraseScore <= 0.0 && pq.pureUidDigits && !pq.qUidNorm.isEmpty()) {
                String uNum = pi.primaryUid.toLowerCase(Locale.ROOT);
                if (uNum.endsWith("-" + pq.qCompact) || uNum.contains(pq.qCompact)) return 520.0;
            }
            return phraseScore;
        }

        int matchedCount = 0;
        double sumScores = 0.0;
        boolean hasCleanPartial = false;
        for (PreparedTerm term : pq.terms) {
            double s = scoreSingleTerm(term, pi);
            if (s > 0.0) {
                matchedCount++;
                sumScores += s;
                if (s >= 140.0 && (term.folded.length() >= 2 || term.hasCjk)) {
                    hasCleanPartial = true;
                }
            }
        }
        if (matchedCount == 0 && phraseScore <= 0.0) return 0.0;

        int termCount = pq.terms.size();
        double avg = matchedCount > 0 ? (sumScores / termCount) : 0.0;
        if (matchedCount == termCount) {
            double phraseBonus = phraseScore > 0.0 ? Math.min(120.0, phraseScore * 0.15) : 0.0;
            return Math.max(phraseScore + 120.0, avg + 380.0 + phraseBonus);
        }

        int majority = (int) Math.ceil(termCount * 0.65);
        if (matchedCount < majority && !hasCleanPartial && phraseScore <= 0.0) return 0.0;
        double coverage = (double) matchedCount / termCount;
        // Cap partial-term fallback strictly below all-terms-matched items even after max activity boost.
        double partialScore = Math.min(280.0, avg * (0.4 + 0.4 * coverage));
        return Math.max(phraseScore, partialScore);
    }

    /**
     * Composite search ranking metric (T-0497 parity with web {@code feed-search.js#searchRankScore}):
     * combines text match relevance (primary) with relevance-gated activity boost, while preserving
     * server relevance ordering for {@code /api/units?q=} hits whose body was omitted from slim excerpts.
     */
    public static double searchRankScore(FeedItem item, String query, long nowMs) {
        if (item == null) return 0.0;
        PreparedQuery pq = prepareQuery(query);
        if (pq.qFold.isEmpty()) return 0.0;
        long ts = parseTimestampMs(item.updatedAt);
        return searchRankScorePrepared(item, pq, hotScoreWithTs(item, ts, nowMs), recommendScoreWithTs(item, ts, nowMs));
    }

    private static double searchRankScorePrepared(FeedItem item, PreparedQuery pq, int heat, int rec) {
        double relevance = searchMatchScorePrepared(item, pq);
        String remoteQuery = item.remoteMatchedQuery == null ? "" : item.remoteMatchedQuery.trim();
        boolean isRemoteMatch = !remoteQuery.isEmpty()
                ? remoteQuery.equalsIgnoreCase(pq.trimmed)
                : item.serverMatch;
        double activityBoost = Math.min(140.0, heat * 0.45 + rec * 0.28);

        // Preserve server relevance order for upgraded /api/units?q= hits whose full body is omitted from slim excerpts.
        if (isRemoteMatch && item.serverRank >= 0) {
            double serverFloor = 120.0 + (140.0 / (1.0 + item.serverRank * 0.15));
            if (relevance < serverFloor) {
                return serverFloor + Math.min(0.25, (relevance * 0.0004) + (activityBoost * 0.001));
            }
        }

        if (relevance <= 0.0) {
            if (!isRemoteMatch) return 0.0;
            relevance = 120.0;
        }
        double relevanceGate = Math.min(1.0, relevance / 180.0);
        return relevance + activityBoost * relevanceGate;
    }

    private static double scoreSingleTerm(PreparedTerm term, PreparedItem pi) {
        double best = 0.0;
        if (!pi.uid.folded.isEmpty()) {
            if (!term.uidNorm.isEmpty() && !pi.primaryUidNorm.isEmpty() && pi.primaryUidNorm.equals(term.uidNorm)) {
                best = Math.max(best, 960.0);
            } else if (!term.pureDigitNum.isEmpty() && !pi.primaryUidNum.isEmpty()
                    && pi.primaryUidNum.equals(term.pureDigitNum)) {
                best = Math.max(best, 915.0);
            } else {
                boolean matchedMember = false;
                if (!term.uidNorm.isEmpty() && !pi.memberUidNorms.isEmpty()) {
                    for (String mNorm : pi.memberUidNorms) {
                        if (term.uidNorm.equals(mNorm)) {
                            best = Math.max(best, 940.0);
                            matchedMember = true;
                            break;
                        }
                    }
                }
                if (!matchedMember) {
                    double s = pi.uid.score(term, true);
                    if (s > 0.0) best = Math.max(best, s * 800.0);
                }
            }
        }
        double titleScore = pi.title.score(term, true);
        if (titleScore > 0.0) best = Math.max(best, titleScore * 680.0);

        double noteScore = pi.reviewNote.score(term, true);
        if (noteScore > 0.0) best = Math.max(best, noteScore * 420.0);

        double branchScore = pi.branch.score(term, true);
        if (branchScore > 0.0) best = Math.max(best, branchScore * 380.0);

        double tagScore = pi.tag.score(term, true);
        if (tagScore > 0.0) best = Math.max(best, tagScore * 360.0);

        double peopleScore = pi.people.score(term, true);
        if (peopleScore > 0.0) best = Math.max(best, peopleScore * 340.0);

        double metaScore = pi.meta.score(term, false);
        if (metaScore > 0.0) best = Math.max(best, metaScore * 320.0);

        // Keep body/excerpt matching exact/substring/compact to avoid noisy scattered false positives.
        double bodyScore = pi.body.score(term, false);
        if (bodyScore > 0.0) best = Math.max(best, bodyScore * 200.0);

        return best;
    }

    private static String joinNonEmpty(String... parts) {
        StringBuilder sb = new StringBuilder();
        for (String p : parts) {
            if (p != null && !p.trim().isEmpty()) {
                if (sb.length() > 0) sb.append(' ');
                sb.append(p.trim());
            }
        }
        return sb.toString();
    }

    private static String kindSearchAliases(String kind) {
        if (kind == null) return "";
        switch (kind) {
            case SimpleFeedModel.KIND_ACCEPTANCE: return "验收 待验收 acceptance review";
            case SimpleFeedModel.KIND_DELIVERY: return "交付 交付包 验收 同批 同批提交 批量 autogroup delivery acceptance";
            case SimpleFeedModel.KIND_APPROVAL: return "审批 待审批 approval";
            case SimpleFeedModel.KIND_DECISION: return "决策 待决策 拍板 decision";
            case SimpleFeedModel.KIND_ASSIGNED: return "分配 分配给你 指派 assigned";
            case SimpleFeedModel.KIND_QUESTION: return "提问 等待回答 问题 question waiting";
            case SimpleFeedModel.KIND_REPLY: return "评论 回复 评论回复 reply comment";
            case SimpleFeedModel.KIND_MENTION: return "@ @我的 提及 mention";
            default: return kind;
        }
    }

    public static boolean matchesStatusPill(FeedItem item, String pill) {
        if (item == null) return false;
        if (pill == null || pill.isEmpty() || SimpleFeedModel.FILTER_ALL.equals(pill)) {
            return SimpleFeedModel.isHomeFeedKind(item.kind);
        }
        if (SimpleFeedModel.FILTER_ACCEPTANCE.equals(pill)) {
            return SimpleFeedModel.KIND_ACCEPTANCE.equals(item.kind)
                    || SimpleFeedModel.KIND_DELIVERY.equals(item.kind);
        }
        return pill.equals(item.kind);
    }

    /** Filters items to the focused Review ("审阅") queue requiring human action. */
    public static List<FeedItem> filterReviewQueue(List<FeedItem> items, Set<String> selectedProjectIds) {
        if (items == null || items.isEmpty()) return Collections.emptyList();
        boolean filterProjects = selectedProjectIds != null && !selectedProjectIds.isEmpty();
        List<FeedItem> out = new ArrayList<>();
        for (FeedItem it : items) {
            if (it == null) continue;
            if (filterProjects && !selectedProjectIds.contains(it.projectId)) continue;
            if (it.isReviewable()) out.add(it);
        }
        return out;
    }
}
