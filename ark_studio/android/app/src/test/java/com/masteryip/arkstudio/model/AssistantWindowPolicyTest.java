/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;

public class AssistantWindowPolicyTest {

    @Test
    public void postFrameEntryDistinguishesColdLoadingAndWarmCachedStates() {
        assertEquals(AssistantWindowPolicy.EntryAction.FETCH_INITIAL,
                AssistantWindowPolicy.resolvePostFrameEntry(false, false, false, 0));
        assertEquals(AssistantWindowPolicy.EntryAction.WAIT_LOADING,
                AssistantWindowPolicy.resolvePostFrameEntry(false, true, false, 0));
        assertEquals(AssistantWindowPolicy.EntryAction.PAINT_CACHED,
                AssistantWindowPolicy.resolvePostFrameEntry(true, false, false, 0));
        assertEquals(AssistantWindowPolicy.EntryAction.PAINT_CACHED,
                AssistantWindowPolicy.resolvePostFrameEntry(false, false, true, 0));
        assertEquals(AssistantWindowPolicy.EntryAction.PAINT_CACHED,
                AssistantWindowPolicy.resolvePostFrameEntry(false, false, false, 3));

        assertTrue(AssistantWindowPolicy.shouldSilentRefreshOnEnter(true, false, false));
        assertFalse(AssistantWindowPolicy.shouldSilentRefreshOnEnter(false, false, false));
        assertFalse(AssistantWindowPolicy.shouldSilentRefreshOnEnter(true, true, false));
        assertFalse(AssistantWindowPolicy.shouldSilentRefreshOnEnter(true, false, true));

        assertTrue(AssistantWindowPolicy.shouldRefreshOnResume(false, false));
        assertFalse(AssistantWindowPolicy.shouldRefreshOnResume(true, false));
        assertFalse(AssistantWindowPolicy.shouldRefreshOnResume(false, true));
    }

    @Test
    public void fetchLimitStartsLightweightAndPreservesExpandedHistoryScope() {
        assertEquals(30, AssistantWindowPolicy.INITIAL_FETCH_LIMIT);
        assertEquals(100, AssistantWindowPolicy.EXPANDED_FETCH_LIMIT);
        assertEquals(12, AssistantWindowPolicy.INITIAL_VISIBLE_MESSAGES);
        assertEquals(15, AssistantWindowPolicy.OLDER_MESSAGES_PAGE);

        assertEquals(30, AssistantWindowPolicy.resolveFetchLimit(0, false));
        assertEquals(30, AssistantWindowPolicy.resolveFetchLimit(30, false));
        assertEquals(100, AssistantWindowPolicy.resolveFetchLimit(30, true));
        assertEquals(100, AssistantWindowPolicy.resolveFetchLimit(100, false));

        assertTrue(AssistantWindowPolicy.serverMayHaveMore(30, 30));
        assertTrue(AssistantWindowPolicy.serverMayHaveMore(32, 30));
        assertFalse(AssistantWindowPolicy.serverMayHaveMore(29, 30));
        assertFalse(AssistantWindowPolicy.serverMayHaveMore(0, 30));
        assertFalse(AssistantWindowPolicy.serverMayHaveMore(100, 100));
    }

    @Test
    public void windowStartPrependRangesAndOlderActionsProgressCleanly() {
        // 30 messages -> initial trailing 12 => [18, 30)
        int start = AssistantWindowPolicy.windowStart(30, AssistantWindowPolicy.INITIAL_VISIBLE_MESSAGES);
        assertEquals(18, start);
        assertTrue(AssistantWindowPolicy.hasOlderAvailable(start, true));
        assertEquals(AssistantWindowPolicy.OlderAction.PREPEND_LOCAL,
                AssistantWindowPolicy.resolveOlderAction(start, true, false, false));

        // First prepend: [3, 18) (15 items)
        AssistantWindowPolicy.Range first = AssistantWindowPolicy.prependRange(start, AssistantWindowPolicy.OLDER_MESSAGES_PAGE);
        assertEquals(3, first.start);
        assertEquals(18, first.end);
        assertEquals(15, first.count());

        // Second prepend: [0, 3) (3 items)
        AssistantWindowPolicy.Range second = AssistantWindowPolicy.prependRange(first.start, AssistantWindowPolicy.OLDER_MESSAGES_PAGE);
        assertEquals(0, second.start);
        assertEquals(3, second.end);
        assertEquals(3, second.count());

        // Exhausted local -> triggers remote limit=100 expand when serverMayHaveMore and idle
        assertEquals(AssistantWindowPolicy.OlderAction.FETCH_MORE_REMOTE,
                AssistantWindowPolicy.resolveOlderAction(0, true, false, false));
        assertEquals(AssistantWindowPolicy.OlderAction.NONE,
                AssistantWindowPolicy.resolveOlderAction(0, true, true, false));
        assertEquals(AssistantWindowPolicy.OlderAction.NONE,
                AssistantWindowPolicy.resolveOlderAction(0, true, false, true));
        assertEquals(AssistantWindowPolicy.OlderAction.NONE,
                AssistantWindowPolicy.resolveOlderAction(0, false, false, false));
        assertFalse(AssistantWindowPolicy.hasOlderAvailable(0, false));
        assertTrue(AssistantWindowPolicy.prependRange(0, 15).isEmpty());
    }

    @Test
    public void richDiagramAndDisplayMathDetectorAvoidsFalsePositivesOnOrdinaryMarkdown() {
        assertFalse(AssistantWindowPolicy.hasRichDiagramOrDisplayMath(null));
        assertFalse(AssistantWindowPolicy.hasRichDiagramOrDisplayMath(""));
        assertFalse(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("Run `echo $ARKT` and pay $100 or $200."));
        assertFalse(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("Simple inline HTML <br> and <div>note</div>"));
        assertFalse(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("```bash\necho $$\nprintf '$HOME'\n```"));
        assertFalse(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("| Col A | Col B |\n|---|---|\n| 1 | 2 |"));

        assertTrue(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("Overview:\n```mermaid\ngraph TD\nA-->B\n```"));
        assertTrue(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("~~~mmd\nsequenceDiagram\nA->>B: hi\n~~~"));
        assertTrue(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("Formula:\n$$\nE = mc^2\n$$"));
        assertTrue(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("Inline display \\[ \\sum_{i=1}^n i \\]"));
        assertTrue(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("```latex\n\\alpha + \\beta\n```"));
        assertTrue(AssistantWindowPolicy.hasRichDiagramOrDisplayMath("```math\nx^2 + y^2 = z^2\n```"));
    }

    @Test
    public void reconcileSupportsNoopAppendPatchAndRemotePrependShift() throws Exception {
        List<String> keys = new ArrayList<>();
        for (int i = 0; i < 30; i++) keys.add("msg:" + i);
        List<String> prev = new ArrayList<>(keys.subList(18, 30));

        // 1. Exact NOOP
        AssistantWindowPolicy.ReconcilePlan noop = AssistantWindowPolicy.reconcile(prev, 18, keys);
        assertEquals(AssistantWindowPolicy.ReconcileKind.NOOP, noop.kind);
        assertEquals(18, noop.newRenderedStart);
        assertEquals(12, noop.keepPrefixCount);
        assertEquals(0, noop.removeTailCount);
        assertEquals(30, noop.appendStartIndex);
        assertEquals(30, noop.appendEndIndex);

        // 2. Append tail (send user message + final assistant reply)
        List<String> appended = new ArrayList<>(keys);
        appended.add("msg:30");
        appended.add("msg:31");
        AssistantWindowPolicy.ReconcilePlan appendPlan = AssistantWindowPolicy.reconcile(prev, 18, appended);
        assertEquals(AssistantWindowPolicy.ReconcileKind.APPEND_TAIL, appendPlan.kind);
        assertEquals(18, appendPlan.newRenderedStart);
        assertEquals(12, appendPlan.keepPrefixCount);
        assertEquals(0, appendPlan.removeTailCount);
        assertEquals(30, appendPlan.appendStartIndex);
        assertEquals(32, appendPlan.appendEndIndex);

        // 3. Tail patch (optimistic user replaced by persisted user + new assistant reply)
        List<String> prevWithOptimistic = new ArrayList<>(keys.subList(18, 30));
        prevWithOptimistic.add("optimistic:30");
        List<String> persisted = new ArrayList<>(keys);
        persisted.add("persisted:30");
        persisted.add("assistant:31");
        AssistantWindowPolicy.ReconcilePlan patchPlan =
                AssistantWindowPolicy.reconcile(prevWithOptimistic, 18, persisted);
        assertEquals(AssistantWindowPolicy.ReconcileKind.PATCH_TAIL, patchPlan.kind);
        assertEquals(18, patchPlan.newRenderedStart);
        assertEquals(12, patchPlan.keepPrefixCount);
        assertEquals(1, patchPlan.removeTailCount);
        assertEquals(30, patchPlan.appendStartIndex);
        assertEquals(32, patchPlan.appendEndIndex);

        // 4. Remote older history expand (limit=30 -> 100 prepends 55 older items before index 0)
        List<String> prevFull30 = new ArrayList<>(keys);
        List<String> expanded85 = new ArrayList<>();
        for (int i = 0; i < 55; i++) expanded85.add("older:" + i);
        expanded85.addAll(keys);
        AssistantWindowPolicy.ReconcilePlan shiftPlan =
                AssistantWindowPolicy.reconcile(prevFull30, 0, expanded85);
        assertEquals(AssistantWindowPolicy.ReconcileKind.SHIFT_AND_TAIL, shiftPlan.kind);
        assertEquals(55, shiftPlan.newRenderedStart);
        assertEquals(30, shiftPlan.keepPrefixCount);
        assertEquals(0, shiftPlan.removeTailCount);
        assertEquals(85, shiftPlan.appendStartIndex);
        assertEquals(85, shiftPlan.appendEndIndex);

        // 5. Consecutive sliding 30-item window refreshes (+2 new messages twice in a row)
        List<String> sliding30 = new ArrayList<>(keys.subList(2, 30));
        sliding30.add("msg:30");
        sliding30.add("msg:31");
        AssistantWindowPolicy.ReconcilePlan slidePlan =
                AssistantWindowPolicy.reconcile(prev, 18, sliding30);
        assertEquals(AssistantWindowPolicy.ReconcileKind.SHIFT_AND_TAIL, slidePlan.kind);
        assertEquals(16, slidePlan.newRenderedStart);
        assertEquals(12, slidePlan.keepPrefixCount);
        assertEquals(0, slidePlan.removeTailCount);
        assertEquals(28, slidePlan.appendStartIndex);
        assertEquals(30, slidePlan.appendEndIndex);

        List<String> prevAfterSlide = new ArrayList<>(prev);
        prevAfterSlide.add("msg:30");
        prevAfterSlide.add("msg:31");
        List<String> sliding30Next = new ArrayList<>(sliding30.subList(2, 30));
        sliding30Next.add("msg:32");
        sliding30Next.add("msg:33");
        AssistantWindowPolicy.ReconcilePlan slidePlan2 =
                AssistantWindowPolicy.reconcile(prevAfterSlide, 16, sliding30Next);
        assertEquals(AssistantWindowPolicy.ReconcileKind.SHIFT_AND_TAIL, slidePlan2.kind);
        assertEquals(14, slidePlan2.newRenderedStart);
        assertEquals(14, slidePlan2.keepPrefixCount);
        assertEquals(0, slidePlan2.removeTailCount);
        assertEquals(28, slidePlan2.appendStartIndex);
        assertEquals(30, slidePlan2.appendEndIndex);

        // 6. Cleared / incompatible history falls back to FULL_REBUILD
        assertEquals(AssistantWindowPolicy.ReconcileKind.FULL_REBUILD,
                AssistantWindowPolicy.reconcile(prev, 18, Collections.emptyList()).kind);
        assertEquals(AssistantWindowPolicy.ReconcileKind.FULL_REBUILD,
                AssistantWindowPolicy.reconcile(prev, 18, Arrays.asList("other:0", "other:1")).kind);

        // 7. Fingerprint detects attachment raw_url updates on persisted user message
        JSONObject optUser = new JSONObject()
                .put("role", "user")
                .put("content", "check screenshot")
                .put("meta", new JSONObject().put("attachments",
                        new JSONArray().put(new JSONObject().put("name", "a.png"))));
        JSONObject savedUser = new JSONObject()
                .put("role", "user")
                .put("id", 42)
                .put("content", "check screenshot")
                .put("meta", new JSONObject().put("attachments",
                        new JSONArray().put(new JSONObject().put("name", "a.png").put("raw_url", "/api/media/9/raw"))));
        assertFalse(AssistantWindowPolicy.messageFingerprint(optUser)
                .equals(AssistantWindowPolicy.messageFingerprint(savedUser)));
    }

    @Test
    public void sanitizeForDisplayCollapsesRepetitionLoopsAndCapsGiantMessages() {
        // 1. Normal markdown passes through untouched
        String normal = "### Summary\n\n- Line 1\n- Line 2\n\n```java\nint x = 1;\nint x = 1;\nint x = 1;\n```";
        AssistantWindowPolicy.SanitizedBody sNormal = AssistantWindowPolicy.sanitizeForDisplay(normal, false);
        assertEquals(normal, sNormal.text);
        assertEquals(0, sNormal.collapsedRepeats);
        assertFalse(sNormal.truncated);
        assertFalse(sNormal.wasGuarded());

        // 2. Real #331 degeneration loop (~444 KB, 14,798 identical paragraphs) collapses in milliseconds
        String repeatLine = "后台任务记录已清理，我查一下 ARK 侧的实现逻辑。";
        StringBuilder loop = new StringBuilder(460_000);
        loop.append("我来查一下那个后台任务为什么被 interrupted。\n\n\n\n");
        for (int i = 0; i < 14_798; i++) {
            loop.append(repeatLine).append("\n\n\n\n");
        }
        long t0 = System.nanoTime();
        AssistantWindowPolicy.SanitizedBody sLoop = AssistantWindowPolicy.sanitizeForDisplay(loop.toString(), false);
        long elapsedMs = (System.nanoTime() - t0) / 1_000_000L;
        assertTrue("Expected collapse < 250ms, took " + elapsedMs + "ms", elapsedMs < 250L);
        assertTrue(sLoop.wasGuarded());
        assertEquals(14_797, sLoop.collapsedRepeats);
        assertFalse(sLoop.truncated);
        assertTrue("Collapsed text should be < 1024 chars, was " + sLoop.text.length(), sLoop.text.length() < 1024);
        assertTrue(sLoop.text.contains("已折叠重复内容 ×14797 次"));

        // 3. Giant non-repetitive payload (~80 KB, 400 unique paragraphs) truncates cleanly
        StringBuilder giant = new StringBuilder(90_000);
        for (int i = 0; i < 400; i++) {
            giant.append("Paragraph #").append(i).append(": unique diagnostic trace details for verification.\n\n");
        }
        AssistantWindowPolicy.SanitizedBody sGiant = AssistantWindowPolicy.sanitizeForDisplay(giant.toString(), false);
        assertTrue(sGiant.wasGuarded());
        assertTrue(sGiant.truncated);
        assertTrue(sGiant.text.length() <= AssistantWindowPolicy.MAX_INLINE_DISPLAY_CHARS + 16);

        // 4. Live streaming keeps trailing window when huge
        AssistantWindowPolicy.SanitizedBody sStream = AssistantWindowPolicy.sanitizeForDisplay(giant.toString(), true);
        assertTrue(sStream.truncated);
        assertTrue(sStream.text.contains("Paragraph #399"));
    }
}
