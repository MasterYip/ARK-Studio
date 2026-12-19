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

import java.util.Collections;
import java.util.List;
import java.util.Map;

/** Unit tests for {@link FeedAutoSyncPolicy} (T-0573). */
public class FeedAutoSyncPolicyTest {

    private static SimpleFeedModel.FeedItem makeGroup(String id, int round, String since, boolean unread) throws Exception {
        JSONObject item = new JSONObject()
                .put("uid", id)
                .put("id", id)
                .put("kind", "review_group")
                .put("review_kind", "approval")
                .put("title", "Plan batch " + id)
                .put("round", round)
                .put("since", since)
                .put("new", unread);
        JSONObject board = new JSONObject().put("projects", new JSONArray().put(
                new JSONObject()
                        .put("id", "prj_1")
                        .put("name", "ARK")
                        .put("groups", new JSONObject().put("review", new JSONArray().put(item)))));
        List<SimpleFeedModel.FeedItem> parsed = SimpleFeedModel.parseBoard(board);
        assertEquals(1, parsed.size());
        return parsed.get(0);
    }

    @Test
    public void newReviewGroupAutoAppliesAtTopAndShowsBannerMidScroll() throws Exception {
        SimpleFeedModel.FeedItem existing = makeGroup("RG-10", 1, "2026-12-11T04:00:00Z", false);
        SimpleFeedModel.FeedItem returned = makeGroup("RG-11", 2, "2026-12-11T05:10:00Z", true);
        List<SimpleFeedModel.FeedItem> cur = Collections.singletonList(existing);
        List<SimpleFeedModel.FeedItem> fresh = java.util.Arrays.asList(returned, existing);
        Map<String, String> fps = FeedAutoSyncPolicy.snapshotFingerprints(cur);

        FeedAutoSyncPolicy.Decision atTop = FeedAutoSyncPolicy.evaluate(
                fps, cur, fresh, 0, 0, 48, false, false);
        assertEquals(1, atTop.newOrUpdatedCount);
        assertTrue(atTop.autoApply);
        assertFalse(atTop.showNewItemsBanner);

        FeedAutoSyncPolicy.Decision scrolled = FeedAutoSyncPolicy.evaluate(
                fps, cur, fresh, 0, 420, 48, false, false);
        assertEquals(1, scrolled.newOrUpdatedCount);
        assertFalse(scrolled.autoApply);
        assertTrue(scrolled.showNewItemsBanner);
    }

    @Test
    public void resubmittedSameReviewGroupPreservesMidScrollOnResumeAndAutoAppliesAtTop() throws Exception {
        SimpleFeedModel.FeedItem round1 = makeGroup("RG-12", 1, "2026-12-11T04:00:00Z", false);
        SimpleFeedModel.FeedItem round2 = makeGroup("RG-12", 2, "2026-12-11T05:20:00Z", true);
        List<SimpleFeedModel.FeedItem> cur = Collections.singletonList(round1);
        List<SimpleFeedModel.FeedItem> fresh = Collections.singletonList(round2);
        Map<String, String> fps = FeedAutoSyncPolicy.snapshotFingerprints(cur);

        FeedAutoSyncPolicy.Decision onResumeMidScroll = FeedAutoSyncPolicy.evaluate(
                fps, cur, fresh, 0, 300, 48, true, false);
        assertEquals(1, onResumeMidScroll.newOrUpdatedCount);
        assertFalse(onResumeMidScroll.autoApply);
        assertTrue(onResumeMidScroll.showNewItemsBanner);

        FeedAutoSyncPolicy.Decision onResumeAtTop = FeedAutoSyncPolicy.evaluate(
                fps, cur, fresh, 0, 0, 48, true, false);
        assertEquals(1, onResumeAtTop.newOrUpdatedCount);
        assertTrue(onResumeAtTop.autoApply);
        assertFalse(onResumeAtTop.showNewItemsBanner);

        FeedAutoSyncPolicy.Decision whileSearching = FeedAutoSyncPolicy.evaluate(
                fps, cur, fresh, 0, 0, 48, true, true);
        assertFalse(whileSearching.autoApply);
        assertFalse(whileSearching.showNewItemsBanner);
    }

    @Test
    public void preserveRenderTargetMaintainsLazyLoadedDepthOnPreserveScrollRepaint() {
        assertEquals(12, FeedAutoSyncPolicy.preserveRenderTarget(36, 12, 100, false));
        assertEquals(36, FeedAutoSyncPolicy.preserveRenderTarget(36, 12, 100, true));
        assertEquals(12, FeedAutoSyncPolicy.preserveRenderTarget(5, 12, 100, true));
        assertEquals(100, FeedAutoSyncPolicy.preserveRenderTarget(140, 12, 100, true));
    }

    @Test
    public void homeShowReloadTriggersOnNewerCachedBoardOrResumeInterval() {
        assertTrue(FeedAutoSyncPolicy.shouldReloadOnHomeShow(5_000L, 4_000L, 4_000L, true, false));
        assertTrue(FeedAutoSyncPolicy.shouldReloadOnHomeShow(5_000L, 4_000L, 4_000L, false, true));
        assertFalse(FeedAutoSyncPolicy.shouldReloadOnHomeShow(6_000L, 4_000L, 4_000L, false, false));
        assertTrue(FeedAutoSyncPolicy.shouldReloadOnHomeShow(8_000L, 4_000L, 4_000L, false, false));
    }
}
