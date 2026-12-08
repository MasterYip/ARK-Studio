/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.search;

import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.str;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem;

import org.json.JSONObject;

import java.time.Instant;
import java.time.LocalDateTime;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.time.format.DateTimeParseException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;
import java.util.Set;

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
        long ts = parseTimestampMs(item.updatedAt);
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
        long ts = parseTimestampMs(item.updatedAt);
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

    /**
     * Smart fuzzy + multi-token search matcher (non-rigid): supports multi-word out-of-order
     * queries, separator-insensitive UID matching ({@code t273} -> {@code T-0273}), non-contiguous
     * CJK matching ({@code 评论折叠} -> {@code 评论区的折叠}), kind aliases ({@code 验收/审批/决策/分配}),
     * ordered subsequence matching, and 1-edit-distance Latin typo tolerance.
     */
    public static boolean matchesQuery(FeedItem item, String query) {
        if (item == null || query == null || query.trim().isEmpty()) return true;
        return smartQueryScore(item, query) > 0;
    }

    /** Returns a positive relevance score when {@code item} smartly matches {@code query}, else 0. */
    public static int smartQueryScore(FeedItem item, String query) {
        if (item == null || query == null) return 0;
        String trimmed = query.trim().toLowerCase(Locale.ROOT);
        if (trimmed.isEmpty()) return 1;

        String title = safeLower(item.title);
        String uid = safeLower(item.uid);
        StringBuilder memberUidBuf = new StringBuilder(safeLower(item.unitUid));
        for (String mUid : item.groupMemberUids) {
            if (mUid != null && !mUid.isEmpty()) {
                if (memberUidBuf.length() > 0) memberUidBuf.append(' ');
                memberUidBuf.append(mUid.toLowerCase(Locale.ROOT));
            }
        }
        String unitUid = memberUidBuf.toString();
        String project = safeLower(item.projectName);
        String author = safeLower(item.authorLabel);
        String kindAliases = kindSearchAliases(item.kind);
        String secondary = safeLower(item.excerpt) + " " + safeLower(item.reviewNote) + " " + safeLower(item.bodyText);

        int phraseBonus = 0;
        if (uid.equals(trimmed) || unitUid.equals(trimmed) || title.equals(trimmed)) {
            phraseBonus = 180;
        } else if (matchesLooseUid(compactAlnum(trimmed), uid) || matchesLooseUid(compactAlnum(trimmed), unitUid)) {
            phraseBonus = 150;
        } else if (title.contains(trimmed) || uid.contains(trimmed) || unitUid.contains(trimmed)) {
            phraseBonus = 95;
        } else if (project.contains(trimmed) || author.contains(trimmed) || matchesKindAliasWord(trimmed, kindAliases)) {
            phraseBonus = 55;
        } else if (secondary.contains(trimmed)) {
            phraseBonus = 25;
        }

        String[] rawTokens = trimmed.split("[\\s,，、/;:：]+");
        List<String> tokens = new ArrayList<>();
        for (String tok : rawTokens) {
            if (!tok.isEmpty()) tokens.add(tok);
        }
        if (tokens.isEmpty()) return phraseBonus > 0 ? phraseBonus : 1;

        String compactUid = compactAlnum(uid + " " + unitUid);
        String compactTitle = compactAlnum(title);
        String[] titleWords = splitAsciiWords(title);

        int total = phraseBonus;
        for (String tok : tokens) {
            int tokScore = scoreToken(
                    tok, title, uid, unitUid, project, author, kindAliases, secondary,
                    compactUid, compactTitle, titleWords);
            if (tokScore <= 0) {
                return 0;
            }
            total += tokScore;
        }
        return total;
    }

    private static int scoreToken(
            String tok,
            String title,
            String uid,
            String unitUid,
            String project,
            String author,
            String kindAliases,
            String secondary,
            String compactUid,
            String compactTitle,
            String[] titleWords) {
        if (uid.equals(tok) || unitUid.equals(tok)) return 150;
        String compactTok = compactAlnum(tok);
        if (compactTok.length() >= 2
                && (matchesLooseUid(compactTok, uid) || matchesLooseUid(compactTok, unitUid))) {
            return 130;
        }
        if (title.startsWith(tok) || uid.startsWith(tok) || unitUid.startsWith(tok)) return 110;
        if (title.contains(tok)) return 95;
        if (uid.contains(tok) || unitUid.contains(tok)) return 90;
        if (project.contains(tok) || author.contains(tok)) return 65;
        if (matchesKindAliasWord(tok, kindAliases)) return 55;
        if (secondary.contains(tok)) return 35;

        if (compactTok.length() >= 3) {
            if (compactUid.contains(compactTok)) return 75;
            if (compactTitle.contains(compactTok)) return 55;
        }

        if (containsCjk(tok) && tok.length() >= 2) {
            if (isTightOrderedSubsequence(tok, title)) return 48;
            return 0;
        }

        if (compactTok.length() >= 5 && isAsciiAlnum(compactTok)) {
            for (String w : titleWords) {
                if (w.length() >= 4 && withinEditDistanceOne(compactTok, w)) return 40;
            }
        }
        return 0;
    }

    private static boolean matchesKindAliasWord(String tok, String kindAliases) {
        if (tok == null || tok.isEmpty() || kindAliases == null || kindAliases.isEmpty()) return false;
        for (String alias : kindAliases.split(" ")) {
            if (alias.equals(tok)) return true;
        }
        return false;
    }

    private static boolean isTightOrderedSubsequence(String needle, String title) {
        if (needle == null || needle.isEmpty() || title == null || title.isEmpty()) return false;
        int n = needle.length();
        int maxSpan = n * 3 + 4;
        char first = needle.charAt(0);
        for (int start = title.indexOf(first); start >= 0; start = title.indexOf(first, start + 1)) {
            int j = 1;
            int limit = Math.min(title.length(), start + maxSpan);
            for (int i = start + 1; i < limit && j < n; i++) {
                if (title.charAt(i) == needle.charAt(j)) j++;
            }
            if (j == n) return true;
        }
        return false;
    }

    private static String safeLower(String s) {
        return s == null ? "" : s.toLowerCase(Locale.ROOT);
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

    private static String compactAlnum(String s) {
        if (s == null || s.isEmpty()) return "";
        StringBuilder sb = new StringBuilder(s.length());
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (Character.isLetterOrDigit(ch)) sb.append(ch);
        }
        return sb.toString();
    }

    private static boolean matchesLooseUid(String compactTok, String rawUid) {
        if (compactTok.length() < 2 || rawUid == null || rawUid.isEmpty()) return false;
        String normUid = compactAlnum(rawUid);
        if (normUid.equals(compactTok)) return true;
        String strippedUid = normUid.replaceFirst("^([a-z]+)0+(\\d+)$", "$1$2");
        String strippedTok = compactTok.replaceFirst("^([a-z]+)0+(\\d+)$", "$1$2");
        return !strippedUid.isEmpty() && strippedUid.equals(strippedTok);
    }

    private static boolean containsCjk(String s) {
        for (int i = 0; i < s.length(); i++) {
            char ch = s.charAt(i);
            if (ch >= 0x4E00 && ch <= 0x9FFF) return true;
        }
        return false;
    }

    private static boolean isAsciiAlnum(String s) {
        for (int i = 0; i < s.length(); i++) {
            char c = s.charAt(i);
            if (!((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9'))) return false;
        }
        return true;
    }

    private static String[] splitAsciiWords(String s) {
        if (s == null || s.isEmpty()) return new String[0];
        return s.split("[^a-z0-9]+");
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
