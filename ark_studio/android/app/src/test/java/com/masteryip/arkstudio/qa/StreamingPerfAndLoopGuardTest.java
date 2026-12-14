/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.qa;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;
import com.masteryip.arkstudio.model.search.FeedRankingAndSearch;
import com.masteryip.arkstudio.model.search.FuzzyTextSearch;

import org.junit.Test;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.regex.Pattern;

/**
 * Persistent Android APK Anti-Loop & Anti-Jank Gate Guard Suite (T-0537 #1011 / T-0548).
 *
 * <p>Runs on every Gradle unit-test invocation and inside {@code verify_consistency.sh} Gate 2
 * to prevent regressions of streaming UI jank, background animation wakeups, unbounded
 * post-layout retry loops, uncancelled blocking stream handles, non-transitive comparators,
 * and UI-thread fuzzy-search slowdowns.
 */
public class StreamingPerfAndLoopGuardTest {

    private static Path resolveAppMainDir() {
        File cwd = new File(System.getProperty("user.dir", "."));
        File direct = new File(cwd, "src/main");
        if (direct.isDirectory()) return direct.toPath();
        File sub = new File(cwd, "app/src/main");
        if (sub.isDirectory()) return sub.toPath();
        throw new IllegalStateException("Cannot locate Android app/src/main from " + cwd.getAbsolutePath());
    }

    private static String readJava(String relPath) throws IOException {
        Path p = resolveAppMainDir().resolve("java/com/masteryip/arkstudio/" + relPath);
        return new String(Files.readAllBytes(p), StandardCharsets.UTF_8);
    }

    private static String stripComments(String src) {
        String noBlock = src.replaceAll("/\\*[\\s\\S]*?\\*/", "");
        return noBlock.replaceAll("//[^\\n]*", "");
    }

    @Test
    public void streamingActivitiesNeverUseFullScrollFocusDown() throws IOException {
        String[] files = {
                "AssistantActivity.java",
                "AssistantLiveUi.java",
                "RunActivity.java",
                "SimpleSearchActivity.java",
                "SimpleSearchAiCard.java"
        };
        List<String> violations = new ArrayList<>();
        for (String f : files) {
            String src = stripComments(readJava(f));
            if (src.contains("fullScroll(View.FOCUS_DOWN)") || src.contains("fullScroll(ScrollView.FOCUS_DOWN)")) {
                violations.add(f);
            }
        }
        assertTrue("Streaming/chat views must use SessionScrollController instead of fullScroll(FOCUS_DOWN): "
                + violations, violations.isEmpty());
    }

    @Test
    public void streamingHotPathsDoNotCompileRegexViaStringReplaceAllOrSplitNewline() throws IOException {
        String[] hotFiles = {
                "AssistantLiveUi.java",
                "model/AssistantStreamModel.java",
                "SimpleSearchAiCard.java"
        };
        // Flag 2-arg String.replaceAll(regex, repl) and String.split("\\n+"), while allowing precompiled Pattern.matcher(...).replaceAll(repl).
        Pattern hotRegex = Pattern.compile("\\.replaceAll\\s*\\([^,\\n]+,|\\.split\\s*\\(\\s*\"\\\\\\\\n\\+\"");
        List<String> violations = new ArrayList<>();
        for (String f : hotFiles) {
            String src = stripComments(readJava(f));
            if (hotRegex.matcher(src).find()) {
                violations.add(f);
            }
        }
        assertTrue("Streaming hot paths must use precompiled static Pattern instead of String.replaceAll/split(\"\\\\n+\"): "
                + violations, violations.isEmpty());
    }

    @Test
    public void streamingScreensGuardBackgroundLifecycleAndInPlaceUpdates() throws IOException {
        String assistantSrc = stripComments(readJava("AssistantActivity.java"));
        assertTrue("AssistantActivity.paint() must guard !thread.isScreenActive() to stop background animation wakeups",
                assistantSrc.contains("!thread.isScreenActive()"));
        assertTrue("AssistantActivity must guard loadOlderMessages against re-entrant layout thrashing",
                assistantSrc.contains("content.isLayoutRequested()"));
        assertTrue("AssistantActivity must use markInPlaceToggle() instead of markUserToggle() for in-place collapses",
                assistantSrc.contains("markInPlaceToggle()") && !assistantSrc.contains("markUserToggle()"));

        String searchSrc = stripComments(readJava("SimpleSearchActivity.java"));
        assertTrue("SimpleSearchActivity must track uiPaused across onPause/onResume",
                searchSrc.contains("uiPaused") && searchSrc.contains("protected void onResume()"));
        assertTrue("SimpleSearchActivity must keep persistent aiCardSlot & nodeListSlot for in-place streaming updates",
                searchSrc.contains("aiCardSlot") && searchSrc.contains("nodeListSlot"));
    }

    @Test
    public void scrollControllerBoundsPostLayoutRetriesAndAbortsActiveFling() throws IOException {
        String src = stripComments(readJava("SessionScrollController.java"));
        assertTrue("SessionScrollController must declare bounded MAX_POST_LAYOUT_RETRIES to prevent infinite repost loops",
                src.contains("MAX_POST_LAYOUT_RETRIES") && src.contains("postOnAnimation("));
        assertTrue("SessionScrollController.onUserTouchDown() must clear stale PRESERVE_Y",
                src.contains("PendingAction.PRESERVE_Y") && src.contains("onUserTouchDown()"));
        assertTrue("SessionScrollController.applyScrollTo() must abort active OverScroller fling without starting a stale 250ms snap-back scroller",
                src.contains("scroll.smoothScrollBy(0, 0);\n            scroll.smoothScrollBy(0, 0);"));
        assertFalse("SessionScrollController must not attach a per-keystroke composer TextWatcher that yanks scroll on every character",
                src.contains("composer.addTextChangedListener("));
    }

    @Test
    public void assistantInstantEntryNativeRenderAndAsyncBadgeGuards() throws IOException {
        String assistantSrc = stripComments(readJava("AssistantActivity.java"));
        String viewsSrc = stripComments(readJava("AssistantMessageViews.java"));
        String threadSrc = stripComments(readJava("AssistantThread.java"));
        String badgeSrc = stripComments(readJava("BadgeStore.java"));
        String baseSrc = stripComments(readJava("BaseActivity.java"));

        int onCreateIdx = assistantSrc.indexOf("protected void onCreate(");
        int enterIdx = assistantSrc.indexOf("private void enterAfterFirstFrame(");
        assertTrue("AssistantActivity must define onCreate before enterAfterFirstFrame",
                onCreateIdx >= 0 && enterIdx > onCreateIdx);
        String onCreateBlock = assistantSrc.substring(onCreateIdx, enterIdx);
        assertTrue("AssistantActivity.onCreate() must showLoading() on frame 0 and defer history mount past frame 1",
                onCreateBlock.contains("showLoading()") && onCreateBlock.contains("root.post(deferredEnter)"));
        assertFalse("AssistantActivity.onCreate() must not synchronously paint() or reload() on frame 0",
                onCreateBlock.contains("paint();") || onCreateBlock.contains("reload();"));
        assertTrue("AssistantActivity.onCreate() must wire SwipeRefreshLayout pull-to-refresh to loadOlderMessages() when older exist and refreshNow() otherwise",
                onCreateBlock.contains("refresher.setOnRefreshListener(")
                        && onCreateBlock.contains("loadOlderMessages()")
                        && onCreateBlock.contains("refreshNow()"));
        assertTrue("AssistantActivity must sync newer server assistant replies via BadgeStore listener",
                assistantSrc.contains("hasNewerBadgeOnServer(") && assistantSrc.contains("assistantBadgeSyncListener"));
        assertTrue("AssistantActivity must suppress focus-triggered ScrollView jumps via createContentScrollView()",
                assistantSrc.contains("requestChildRectangleOnScreen(") && assistantSrc.contains("return false;"));
        assertTrue("AssistantActivity must guard paint() with !firstFrameReady",
                assistantSrc.contains("!firstFrameReady"));

        assertTrue("Assistant history renderer must use single-pass MarkdownView.renderNative()",
                viewsSrc.contains("MarkdownView.renderNative("));
        assertFalse("Assistant history must never invoke MarkdownView.render() (double parse + inline WebView)",
                assistantSrc.contains("MarkdownView.render(") || viewsSrc.contains("MarkdownView.render("));
        assertFalse("Assistant history must never synchronously construct RichDocumentView inside scroll timeline",
                assistantSrc.contains("new RichDocumentView(") || viewsSrc.contains("new RichDocumentView("));

        assertTrue("AssistantThread must default initial load to lightweight INITIAL_FETCH_LIMIT (30)",
                threadSrc.contains("INITIAL_FETCH_LIMIT") && threadSrc.contains("EXPANDED_FETCH_LIMIT"));

        assertTrue("BadgeStore must dispatch cross-process launcher/widget sync asynchronously on dedicated EXTERNAL_SYNC_POOL",
                badgeSrc.contains("syncExternalBadgesAsync(") && badgeSrc.contains("EXTERNAL_SYNC_POOL.execute("));
        assertFalse("BaseActivity.applyBadges() must not run synchronous BoardWidgetProvider.syncUnread on UI thread",
                baseSrc.contains("BoardWidgetProvider.syncUnread("));
    }

    @Test
    public void blockingChatStreamsAlwaysPassCancellableStreamHandle() throws IOException {
        String threadSrc = stripComments(readJava("AssistantThread.java"));
        assertTrue("AssistantThread must hold ArkClient.StreamCancelHandle and cancel on account switch/stop",
                threadSrc.contains("StreamCancelHandle") && threadSrc.contains(".cancel()"));

        String searchSrc = stripComments(readJava("SimpleSearchActivity.java"));
        assertTrue("SimpleSearchActivity must pass ArkClient.StreamCancelHandle and cancel before Future.cancel",
                searchSrc.contains("StreamCancelHandle") && searchSrc.contains(".cancel()"));

        String recoverySrc = stripComments(readJava("api/ChatStreamRecovery.java"));
        assertTrue("ChatStreamRecovery must check shouldAbort before calling starter.start()",
                recoverySrc.contains("shouldAbort") && recoverySrc.contains("STREAM_CANCELLED"));
    }

    @Test
    public void mediaComparatorIsStrictlyTotalAndPermutationInvariant() {
        SimpleFeedModel.MediaRef a = new SimpleFeedModel.MediaRef(
                "/api/media/10/raw", "a", false, "", 10L, "2026-12-09T10:00:00Z", false);
        SimpleFeedModel.MediaRef b = new SimpleFeedModel.MediaRef(
                "/api/media/20/raw", "b", false, "", 20L, "", false);
        SimpleFeedModel.MediaRef c = new SimpleFeedModel.MediaRef(
                "https://cdn.example/img.png", "c", false, "", -1L, "2026-12-09T09:00:00Z", false);
        SimpleFeedModel.MediaRef d = new SimpleFeedModel.MediaRef(
                "https://cdn.example/no-ts.png", "d", false, "", -1L, "", true);
        List<SimpleFeedModel.MediaRef> base = Arrays.asList(a, b, c, d);

        List<String> expectedUrls = extractUrls(
                FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(base, null, null, null));
        List<List<SimpleFeedModel.MediaRef>> perms = new ArrayList<>();
        permute(new ArrayList<>(base), 0, perms);
        assertEquals(24, perms.size());
        for (List<SimpleFeedModel.MediaRef> perm : perms) {
            List<String> actual = extractUrls(
                    FeedMediaExtractor.annotateNewRoundAndSortNewestFirst(perm, null, null, null));
            assertEquals("Comparator violated total order / transitivity on permutation", expectedUrls, actual);
        }
    }

    @Test
    public void fuzzySearchRejectsSymbolOnlyGraphQueriesAndStaysWithinLatencyBudget() throws Exception {
        assertFalse("Pure punctuation must not wildcard-match graph nodes",
                FuzzyTextSearch.matchesGraphSearch("Android Assistant Streaming", "---"));
        assertFalse("Pure emoji must not wildcard-match graph nodes",
                FuzzyTextSearch.matchesGraphSearch("Android Assistant Streaming", "🔥"));

        org.json.JSONObject proj = new org.json.JSONObject().put("id", "prj_dev").put("name", "ARK_Develop");
        List<SimpleFeedModel.FeedItem> corpus = new ArrayList<>(800);
        for (int i = 0; i < 800; i++) {
            String uid = "T-" + String.format("%04d", i);
            String title = (i % 7 == 0)
                    ? "Android 助手流式输出性能优化与卡顿修复 #" + i
                    : "General backend scheduler task item #" + i;
            String excerpt = "Detailed body text for unit " + uid + " covering timeline scroll, SSE reconnect, and cache checks.";
            org.json.JSONObject raw = new org.json.JSONObject()
                    .put("uid", uid)
                    .put("title", title)
                    .put("excerpt", excerpt)
                    .put("status", "active")
                    .put("type", "task")
                    .put("updated_at", "2026-12-09T12:00:00Z");
            corpus.add(SimpleFeedModel.fromBoardItem(proj, raw, "unit"));
        }

        long nowMs = System.currentTimeMillis();
        // Warm-up once, then measure multi-term mixed CJK/ASCII query on 800 items
        FeedRankingAndSearch.filterAndSortSearch(corpus, "Android 助手 性能 卡顿 流式", nowMs);
        long t0 = System.nanoTime();
        List<SimpleFeedModel.FeedItem> hits = FeedRankingAndSearch.filterAndSortSearch(
                corpus, "Android 助手 性能 卡顿 流式 SSE timeline scroll extra1 extra2 extra3 extra4 extra5", nowMs);
        long elapsedMs = (System.nanoTime() - t0) / 1_000_000L;
        assertTrue("Expected hits for matching Android items", !hits.isEmpty());
        assertTrue("800-item multi-term fuzzy search took " + elapsedMs + "ms (budget <= 500ms)",
                elapsedMs <= 500L);
    }

    private static List<String> extractUrls(List<SimpleFeedModel.MediaRef> refs) {
        List<String> out = new ArrayList<>(refs.size());
        for (SimpleFeedModel.MediaRef r : refs) out.add(r.url);
        return out;
    }

    private static void permute(List<SimpleFeedModel.MediaRef> list, int start,
                                List<List<SimpleFeedModel.MediaRef>> out) {
        if (start == list.size()) {
            out.add(new ArrayList<>(list));
            return;
        }
        for (int i = start; i < list.size(); i++) {
            Collections.swap(list, start, i);
            permute(list, start + 1, out);
            Collections.swap(list, start, i);
        }
    }
}
