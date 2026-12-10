/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.search;

import static org.junit.Assert.*;

import com.masteryip.arkstudio.SimpleSearchActivity;
import com.masteryip.arkstudio.SimpleSearchAiCard;
import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.FeedItem;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

/**
 * JVM unit tests for T-0522 / T-0497 multi-term CJK/ASCII fuzzy search, highlight spans,
 * serverMatch/serverRank slim-result preservation, and fast AI Search streaming helpers.
 */
public class FeedFuzzySearchAndAiHelperTest {

    private static FeedItem makeItem(String uid, String title, String excerpt, String updatedAt, String... tags)
            throws Exception {
        JSONObject raw = new JSONObject()
                .put("uid", uid)
                .put("title", title)
                .put("excerpt", excerpt)
                .put("status", "active")
                .put("type", "task")
                .put("updated_at", updatedAt);
        if (tags != null && tags.length > 0) {
            JSONArray arr = new JSONArray();
            for (String t : tags) arr.put(t);
            raw.put("tags", arr);
        }
        JSONObject proj = new JSONObject().put("id", "prj_dev").put("name", "ARK_Develop");
        return SimpleFeedModel.fromBoardItem(proj, raw, "unit");
    }

    @Test
    public void foldAndTokenizeSplitsCjkAsciiAndPreservesIdentifiers() {
        assertEquals("t-0497 apk", FuzzyTextSearch.foldSearchText("Ｔ－０４９７　ＡＰＫ"));
        assertEquals(Arrays.asList("最新", "apk"), FuzzyTextSearch.tokenizeSearchQuery("最新apk"));
        assertEquals(Arrays.asList("最新", "apk", "vc83"), FuzzyTextSearch.tokenizeSearchQuery("最新APK vc83"));
        assertEquals(
                Arrays.asList("t-0341", "branch:search", "kv_v4"),
                FuzzyTextSearch.tokenizeSearchQuery("T-0341, branch:search / kv_v4"));
        assertEquals(
                Arrays.asList("ai", "搜索", "模糊匹配"),
                FuzzyTextSearch.tokenizeSearchQuery("AI搜索，模糊匹配！"));
    }

    @Test
    public void fuzzyTextScoreRanksExactAbovePrefixSubstringAndTypo() {
        double exact = FuzzyTextSearch.fuzzyTextScore("search", "search");
        double prefix = FuzzyTextSearch.fuzzyTextScore("search engine", "search");
        double boundary = FuzzyTextSearch.fuzzyTextScore("fast search mode", "search");
        double typo = FuzzyTextSearch.fuzzyTextScore("fast search mode", "serch");
        double cjkSwap = FuzzyTextSearch.fuzzyTextScore("多词模糊匹配策略", "索搜");
        double cjkSwapHit = FuzzyTextSearch.fuzzyTextScore("全局搜索优化", "索搜");
        double unrelated = FuzzyTextSearch.fuzzyTextScore("hardware gripper thermal", "最新apk");

        assertTrue(exact > prefix);
        assertTrue(prefix > boundary);
        assertTrue(boundary > typo);
        assertTrue("1-edit typo should match", typo > 0.5);
        assertEquals(0.0, cjkSwap, 0.0001);
        assertTrue("2-char CJK swap should match", cjkSwapHit > 0.5);
        assertEquals(0.0, unrelated, 0.0001);
    }

    @Test
    public void multiTermCjkAsciiAllTermsOutrankPartialFallback() throws Exception {
        FeedItem both = makeItem("T-0522", "Android 手机端含最新 APK vc83 构建", "优化搜索", "2026-12-09T03:00:00Z");
        FeedItem onlyApk = makeItem("T-0519", "Android APK 签名修复", "发布流程", "2026-12-09T04:00:00Z");
        FeedItem onlyLatest = makeItem("T-0518", "同步最新会议纪要", "周会记录", "2026-12-09T04:05:00Z");
        FeedItem unrelated = makeItem("T-0100", "数据库备份脚本", "每晚定时任务", "2026-12-09T04:10:00Z");

        long now = FeedRankingAndSearch.parseTimestampMs("2026-12-09T04:15:00Z");
        List<FeedItem> ranked = SimpleFeedModel.filterItems(
                Arrays.asList(unrelated, onlyLatest, onlyApk, both),
                null, null, SimpleFeedModel.FILTER_ALL, "最新apk", now, SimpleFeedModel.FEED_SCOPE_ALL);

        assertFalse(ranked.isEmpty());
        assertEquals("All-terms hit must rank first", "T-0522", ranked.get(0).uid);
        for (FeedItem it : ranked) {
            assertNotEquals("Unrelated item must be excluded", "T-0100", it.uid);
        }
        assertTrue(FeedRankingAndSearch.searchMatchScore(both, "最新apk")
                > FeedRankingAndSearch.searchMatchScore(onlyApk, "最新apk") + 150.0);
    }

    @Test
    public void uidAndBranchAndTypoMatchingWork() throws Exception {
        FeedItem uidItem = makeItem("T-0497", "AI 搜索优化", "", "2026-12-08T12:00:00Z", "branch:search/fast");
        assertTrue(FeedRankingAndSearch.searchMatchScore(uidItem, "T-0497") >= 900.0);
        assertTrue(FeedRankingAndSearch.searchMatchScore(uidItem, "497") >= 900.0);
        assertTrue(FeedRankingAndSearch.searchMatchScore(uidItem, "t497") >= 900.0);
        assertTrue(FeedRankingAndSearch.searchMatchScore(uidItem, "search/fast") > 300.0);
    }

    @Test
    public void serverMatchAndServerRankPreserveSlimHitsAndOrder() throws Exception {
        // Slim server hits whose matched term was in full body (omitted from excerpt).
        FeedItem localOnly = makeItem("T-0600", "无关标题 A", "精简摘要", "2026-12-09T01:00:00Z");
        FeedItem rank0 = makeItem("T-0601", "底层内存排查", "精简摘要", "2026-12-08T01:00:00Z")
                .withServerMatch("oomcrash", 0);
        FeedItem rank3 = makeItem("T-0602", "日志采集说明", "精简摘要", "2026-12-09T04:00:00Z")
                .withServerMatch("oomcrash", 3);

        long now = FeedRankingAndSearch.parseTimestampMs("2026-12-09T04:15:00Z");
        List<FeedItem> merged = FeedRankingAndSearch.mergeWithRemoteSearch(
                Collections.singletonList(localOnly),
                Arrays.asList(rank3, rank0),
                "oomcrash");
        List<FeedItem> results = SimpleFeedModel.filterItems(
                merged, null, null, SimpleFeedModel.FILTER_ALL, "oomcrash", now, SimpleFeedModel.FEED_SCOPE_ALL);

        assertEquals(2, results.size());
        assertEquals("Server rank 0 must stay ahead of rank 3", "T-0601", results.get(0).uid);
        assertEquals("T-0602", results.get(1).uid);

        // Carrying over serverMatch onto existing local item does not mutate original item.
        FeedItem localOriginal = makeItem("T-0601", "底层内存排查", "完整本地摘要", "2026-12-08T01:00:00Z");
        List<FeedItem> carried = FeedRankingAndSearch.mergeWithRemoteSearch(
                Collections.singletonList(localOriginal),
                Collections.singletonList(rank0),
                "oomcrash");
        assertEquals(1, carried.size());
        assertTrue(carried.get(0).serverMatch);
        assertEquals(0, carried.get(0).serverRank);
        assertFalse("Cached local item must not be mutated", localOriginal.serverMatch);
    }

    @Test
    public void highlightSpansSplitCjkAsciiAndFullWidthWithoutOverlap() {
        String text = "含最新 APK vc78（ＡＰＫ 安装包）";
        List<int[]> spans = FeedRankingAndSearch.highlightSpans(text, "最新apk");
        assertEquals(3, spans.size());
        assertEquals("最新", text.substring(spans.get(0)[0], spans.get(0)[1]));
        assertEquals("APK", text.substring(spans.get(1)[0], spans.get(1)[1]));
        assertEquals("ＡＰＫ", text.substring(spans.get(2)[0], spans.get(2)[1]));
    }

    @Test
    public void graphSearchSupportsMultiTermCjkAscii() {
        assertTrue(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", "最新apk"));
        assertTrue(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", "apk 最新"));
        assertFalse(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 构建", "最新apk"));
    }

    @Test
    public void aiSearchHelperFormatsPhasesElapsedPromptAndTools() throws Exception {
        assertTrue(AiSearchHelper.buildPrompt("最新apk", true).contains("最新apk"));
        assertTrue(AiSearchHelper.buildPrompt("latest apk", false).contains("latest apk"));

        assertEquals(AiSearchHelper.PHASE_THINKING, AiSearchHelper.normalizePhaseKey("thinking..."));
        assertEquals(AiSearchHelper.PHASE_SEARCHING, AiSearchHelper.normalizePhaseKey("Retrieving"));
        assertEquals(AiSearchHelper.PHASE_ANSWERING, AiSearchHelper.normalizePhaseKey("streaming"));
        assertEquals(AiSearchHelper.PHASE_WORKING, AiSearchHelper.normalizePhaseKey("tool"));
        assertEquals("", AiSearchHelper.normalizePhaseKey("自定义阶段"));

        assertEquals("", AiSearchHelper.formatElapsed(50));
        assertEquals("1.4s", AiSearchHelper.formatElapsed(1400));

        assertEquals("检索节点", AiSearchHelper.toolDisplayName("search_units", true));
        assertEquals("Search units", AiSearchHelper.toolDisplayName("search_units", false));

        JSONObject t1 = new JSONObject().put("name", "search_units").put("state", "done").put("ok", true);
        JSONObject t2 = new JSONObject().put("name", "get_unit").put("state", "running");
        AiSearchHelper.ToolSummary sum = AiSearchHelper.summarizeTools(Arrays.asList(t1, t2));
        assertEquals(2, sum.total);
        assertEquals(1, sum.runningCount);
        assertEquals(0, sum.errorCount);
        assertTrue(sum.hasRunning());
        assertFalse(sum.hasError());
        assertEquals("get_unit", sum.activeToolName);
    }

    @Test
    public void graphSearchRejectsSymbolOnlyQueriesWhenNotPresent() {
        assertFalse(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", "@"));
        assertFalse(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", "---"));
        assertFalse(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", "🔥"));
        assertTrue(FuzzyTextSearch.matchesGraphSearch("mention @alice on t-0522", "@"));
        assertTrue(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", ""));
        assertTrue(FuzzyTextSearch.matchesGraphSearch("t-0522 android 含最新 apk 构建", "   "));
    }

    @Test
    public void mergeWithRemoteSearchPropagatesServerMatchForAutoGroupNonPrimaryMember() throws Exception {
        JSONObject rawGroup = new JSONObject()
                .put("kind", "auto_group")
                .put("uid", "T-0700")
                .put("title", "批量交付包")
                .put("excerpt", "合并交付摘要")
                .put("status", "active")
                .put("type", "task")
                .put("updated_at", "2026-12-09T02:00:00Z")
                .put("count", 3)
                .put("members", new JSONArray().put("T-0700").put("T-0701").put("T-0702"));
        JSONObject proj = new JSONObject().put("id", "prj_dev").put("name", "ARK_Develop");
        FeedItem group = SimpleFeedModel.fromBoardItem(proj, rawGroup, "review");
        assertNotNull(group);
        assertEquals(SimpleFeedModel.TargetKind.AUTO_GROUP, group.targetKind);
        assertTrue(group.groupMemberUids.contains("T-0701"));
        assertTrue(group.groupMemberUids.contains("T-0702"));

        FeedItem hitRank4 = makeItem("T-0701", "子任务 A", "精简摘要", "2026-12-09T02:00:00Z")
                .withServerMatch("deepbodytoken", 4);
        FeedItem hitRank1 = makeItem("T-0702", "子任务 B", "精简摘要", "2026-12-09T02:00:00Z")
                .withServerMatch("deepbodytoken", 1);

        List<FeedItem> merged = FeedRankingAndSearch.mergeWithRemoteSearch(
                Collections.singletonList(group),
                Arrays.asList(hitRank4, hitRank1),
                "deepbodytoken");
        assertEquals("Non-primary members must not duplicate group row", 1, merged.size());
        FeedItem updated = merged.get(0);
        assertEquals("T-0700", updated.unitUid);
        assertTrue("serverMatch must propagate onto AUTO_GROUP", updated.serverMatch);
        assertEquals("Best (lowest) serverRank must propagate", 1, updated.serverRank);
        assertEquals("deepbodytoken", updated.remoteMatchedQuery);
        assertFalse("Original local AUTO_GROUP must not be mutated", group.serverMatch);

        long now = FeedRankingAndSearch.parseTimestampMs("2026-12-09T04:15:00Z");
        List<FeedItem> filtered = FeedRankingAndSearch.filterAndSortSearch(merged, "deepbodytoken", now);
        assertEquals(1, filtered.size());
        assertEquals("T-0700", filtered.get(0).unitUid);
    }

    @Test
    public void clampMarkdownSafelyClosesFencesAndAvoidsSplittingSurrogatePairs() {
        String fenced = "Intro line\n```java\nint alpha = 1;\nint beta = 2;\nint gamma = 3;\n```\nAfter";
        String clampedFence = SimpleSearchAiCard.clampMarkdownSafely(fenced, 42);
        int fenceLines = 0;
        for (String line : clampedFence.split("\n", -1)) {
            if (line.trim().startsWith("```")) fenceLines++;
        }
        assertEquals("Clamped markdown must close open code fence cleanly", 2, fenceLines);
        boolean hasCodeBlock = false;
        for (Markdown.Block b : Markdown.parse(clampedFence)) {
            if (b.kind == Markdown.Kind.CODE && b.raw != null && b.raw.contains("int alpha = 1;")) {
                hasCodeBlock = true;
            }
        }
        assertTrue("Parsed clamped markdown must preserve valid CODE block", hasCodeBlock);

        String withEmoji = "aaaaaaaaaa🔥bbbbbbbbbb";
        String clampedEmoji = SimpleSearchAiCard.clampMarkdownSafely(withEmoji, 11);
        for (int i = 0; i < clampedEmoji.length(); i++) {
            char ch = clampedEmoji.charAt(i);
            if (Character.isHighSurrogate(ch)) {
                assertTrue("High surrogate must be paired with low surrogate",
                        i + 1 < clampedEmoji.length() && Character.isLowSurrogate(clampedEmoji.charAt(i + 1)));
            }
            if (Character.isLowSurrogate(ch)) {
                assertTrue("Low surrogate must follow high surrogate",
                        i > 0 && Character.isHighSurrogate(clampedEmoji.charAt(i - 1)));
            }
        }
        assertEquals("aaaaaaaaaa…", clampedEmoji);
    }

    @Test
    public void normalizeAiMarkdownUppercasesWikilinkUidPrefix() {
        assertEquals(
                "See [T-0522](unit:T-0522) for details",
                SimpleSearchActivity.normalizeAiMarkdown("See [[t-0522]] for details"));
        assertEquals(
                "Cross [prj_AbC12/C-0059#sec](unit:prj_AbC12/C-0059#sec) and [RG-12](unit:RG-12)",
                SimpleSearchActivity.normalizeAiMarkdown("Cross [[prj_AbC12/c-0059#sec]] and [[rg-12]]"));
    }
}
