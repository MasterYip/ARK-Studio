/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.feed.FeedMediaExtractor;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Map;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

/**
 * Unit tests for T-1043: Android delivery review-group ({@code RG-*}) and auto-group media
 * extraction, same-project {@code /api/bootstrap} enrichment, cross-project {@code /api/project}
 * hydration, and Reading Feed / Waterfall media visibility.
 */
public class FeedMediaHydratorTest {

    private static JSONObject sampleMemberMedia(long id, String url, String kind, String previewKind,
                                                boolean isImage, String createdAt, boolean isNew, String poster) throws Exception {
        JSONObject m = new JSONObject()
                .put("id", id)
                .put("url", url)
                .put("raw_url", "/api/media/" + id + "/raw")
                .put("kind", kind)
                .put("preview_kind", previewKind)
                .put("is_image", isImage)
                .put("created_at", createdAt)
                .put("new", isNew);
        if (poster != null && !poster.isEmpty()) m.put("poster_url", poster);
        return m;
    }

    @Test
    public void reviewGroupExtractsMemberAndAnchorVisualMediaSortedNewestFirstAndFiltersNonVisualFiles() throws Exception {
        JSONObject proj = new JSONObject().put("id", "prj_a").put("name", "Project A");
        JSONObject rg = new JSONObject()
                .put("id", "RG-352")
                .put("uid", "RG-352")
                .put("kind", "review_group")
                .put("type", "review_group")
                .put("status", "review")
                .put("title", "Delivery Package With Screenshots & Video")
                .put("summary", "Includes 2 screenshots, 1 demo video, and 1 APK")
                .put("review_note", "See [shot](media:2615) and [apk](media:2626)")
                .put("anchors", new JSONArray()
                        .put(new JSONObject().put("raw", "media:2615").put("kind", "media").put("ok", true)
                                .put("media_item", sampleMemberMedia(2615, "assets/media/anchor.png", "image", "image", true,
                                        "2026-12-26T01:00:00Z", false, "")))
                        .put(new JSONObject().put("raw", "media:2626").put("kind", "media").put("ok", true)
                                .put("media_item", new JSONObject()
                                        .put("id", 2626)
                                        .put("url", "assets/media/app.apk")
                                        .put("raw_url", "/api/media/2626/raw")
                                        .put("kind", "file")
                                        .put("preview_kind", "")
                                        .put("is_image", false)
                                        .put("caption", "ark-studio-vc148.apk"))))
                .put("members", new JSONArray()
                        .put(new JSONObject()
                                .put("uid", "T-1043")
                                .put("title", "Task")
                                .put("media", new JSONArray()
                                        .put(sampleMemberMedia(2610, "assets/media/old.png", "image", "image", true,
                                                "2026-12-26T00:10:00Z", false, ""))))
                        .put(new JSONObject()
                                .put("uid", "F-0326")
                                .put("title", "Artifact")
                                .put("media", new JSONArray()
                                        .put(sampleMemberMedia(2620, "assets/media/newest.png", "image", "image", true,
                                                "2026-12-26T08:00:00Z", true, ""))
                                        .put(sampleMemberMedia(2619, "assets/media/demo.mp4", "video", "video", false,
                                                "2026-12-26T07:00:00Z", true, "/api/media/2619/thumb"))
                                        .put(new JSONObject()
                                                .put("id", 2627)
                                                .put("url", "assets/media/report.pdf")
                                                .put("raw_url", "/api/media/2627/raw")
                                                .put("kind", "file")
                                                .put("preview_kind", "pdf")
                                                .put("is_image", false)))));

        SimpleFeedModel.FeedItem item = SimpleFeedModel.fromBoardItem(proj, rg, "review");
        assertNotNull(item);
        assertTrue(item.isReviewGroup());
        assertEquals("RG-352", item.reviewGroupId);
        assertTrue(item.hasMedia());
        assertEquals(4, item.mediaCount());
        // Newest-round screenshot is cover (index 0), video next, then anchor & older screenshot; APK & PDF excluded
        assertEquals("/api/media/2620/raw", item.coverMedia().url);
        assertTrue(item.coverMedia().isNew);
        assertEquals("/api/media/2619/raw", item.mediaUrls.get(1).url);
        assertTrue(item.mediaUrls.get(1).isVideo);
        assertEquals("/api/media/2619/thumb", item.mediaUrls.get(1).posterUrl);
        assertTrue(item.hasVideo());
        for (SimpleFeedModel.MediaRef ref : item.mediaUrls) {
            assertFalse("Non-visual APK must be excluded", ref.url.contains("/2626/"));
            assertFalse("Non-visual PDF must be excluded", ref.url.contains("/2627/"));
        }
    }

    @Test
    public void reviewGroupWithOnlyApkAttachmentsHasNoVisualMediaAndDoesNotRehydrate() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "prj_a").put("name", "Proj A")
                        .put("groups", new JSONObject().put("review", new JSONArray()
                                .put(new JSONObject()
                                        .put("key", "rg:RG-400")
                                        .put("kind", "review_group")
                                        .put("uid", "RG-400")
                                        .put("title", "APK Only Delivery")
                                        .put("media_count", 1)
                                        .put("new", true))))));
        JSONObject boot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("id", "RG-400")
                        .put("uid", "RG-400")
                        .put("kind", "review_group")
                        .put("status", "review")
                        .put("title", "APK Only Delivery")
                        .put("members", new JSONArray().put(new JSONObject()
                                .put("uid", "F-400")
                                .put("media", new JSONArray().put(new JSONObject()
                                        .put("id", 9001)
                                        .put("url", "assets/media/app.apk")
                                        .put("raw_url", "/api/media/9001/raw")
                                        .put("kind", "file")
                                        .put("is_image", false)))))));

        List<SimpleFeedModel.FeedItem> merged = SimpleFeedPage.mergeBoardAndBootstrap(board, boot, "prj_a", "Proj A");
        assertEquals(1, merged.size());
        SimpleFeedModel.FeedItem rg = merged.get(0);
        assertFalse(rg.hasMedia());
        assertNotNull("Merged members should be retained on rawItem", rg.rawItem.optJSONArray("members"));
        // Because members are already hydrated from boot, projectsNeedingHydration must not loop on APK-only groups.
        assertTrue(FeedMediaHydrator.projectsNeedingHydration(merged, "prj_a", true).isEmpty());
    }

    @Test
    public void mergeBoardAndBootstrapEnrichesSameProjectReviewGroupAndPreservesBoardUnread() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_cur")
                        .put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("key", "rg:RG-352")
                                                .put("keys", new JSONArray().put("rg:RG-352"))
                                                .put("kind", "review_group")
                                                .put("uid", "RG-352")
                                                .put("title", "Gate 2 Delivery Package")
                                                .put("media_count", 2)
                                                .put("new", true)
                                                .put("since", "2026-12-27T00:10:00Z"))))));

        // /api/bootstrap needs_you omits `new`, carries members[].media on RG-352 (lowercase id to test case-insensitivity)
        JSONObject boot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("id", "rg-352")
                        .put("uid", "rg-352")
                        .put("kind", "review_group")
                        .put("status", "review")
                        .put("title", "Gate 2 Delivery Package")
                        .put("summary", "Screenshots attached on F-0326")
                        .put("review_note", "Please review [shots](F-0326#shots)")
                        .put("round", 2)
                        .put("members", new JSONArray()
                                .put(new JSONObject().put("uid", "T-1007").put("title", "Task").put("media", new JSONArray()))
                                .put(new JSONObject().put("uid", "F-0326").put("title", "Report")
                                        .put("media", new JSONArray()
                                                .put(sampleMemberMedia(3001, "assets/media/a.png", "image", "image", true,
                                                        "2026-12-27T00:05:00Z", false, ""))
                                                .put(sampleMemberMedia(3002, "assets/media/b.png", "image", "image", true,
                                                        "2026-12-27T00:09:00Z", true, "")))))));

        List<SimpleFeedModel.FeedItem> merged = SimpleFeedPage.mergeBoardAndBootstrap(board, boot, "prj_cur", "ARK_Develop");
        assertEquals(1, merged.size());
        SimpleFeedModel.FeedItem item = merged.get(0);
        assertTrue(item.isReviewGroup());
        assertEquals("RG-352", item.reviewGroupId);
        assertTrue("Authoritative board unread flag must stay true", item.unread);
        assertTrue(item.hasMedia());
        assertEquals(2, item.mediaCount());
        assertEquals("/api/media/3002/raw", item.coverMedia().url);
        assertEquals("/api/media/3001/raw", item.mediaUrls.get(1).url);
        assertEquals(2, item.round);
        assertNotNull(item.rawItem.optJSONArray("members"));
        assertEquals(2, item.rawItem.optJSONArray("members").length());
        assertTrue(SimpleFeedModel.estimateCardHeightDp(item) > 150);
    }

    @Test
    public void crossProjectReviewGroupAndMultiMemberAutoGroupHydrateMediaFromProjectPayload() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject().put("id", "prj_cur").put("name", "Current")
                        .put("groups", new JSONObject().put("review", new JSONArray()
                                .put(new JSONObject()
                                        .put("key", "u:T-10")
                                        .put("keys", new JSONArray().put("u:T-10").put("u:F-11"))
                                        .put("kind", "auto_group")
                                        .put("uid", "T-10")
                                        .put("title", "AutoGroup Delivery")
                                        .put("count", 2)
                                        .put("media_count", 1)
                                        .put("new", true)))))
                .put(new JSONObject().put("id", "prj_other").put("name", "Other Project")
                        .put("groups", new JSONObject().put("review", new JSONArray()
                                .put(new JSONObject()
                                        .put("key", "rg:RG-88")
                                        .put("kind", "review_group")
                                        .put("uid", "RG-88")
                                        .put("title", "Cross-Project Delivery")
                                        .put("media_count", 2)
                                        .put("new", true))
                                .put(new JSONObject()
                                        .put("key", "rg:RG-89")
                                        .put("kind", "review_group")
                                        .put("uid", "RG-89")
                                        .put("title", "No Media Delivery")
                                        .put("media_count", 0)
                                        .put("new", false))))));

        // Current boot has T-10 (0 media) and F-11 (1 screenshot) as separate ungrouped needs_you rows
        JSONObject curBoot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject().put("uid", "T-10").put("type", "task").put("status", "review").put("title", "Task 10"))
                .put(new JSONObject().put("uid", "F-11").put("type", "artifact").put("status", "review").put("title", "Report 11")
                        .put("media", new JSONArray()
                                .put(sampleMemberMedia(501, "assets/media/ag.png", "image", "image", true,
                                        "2026-12-27T00:01:00Z", true, "")))));

        // Step 1: initial merge (before cross-project hydration)
        List<SimpleFeedModel.FeedItem> initial = FeedMediaHydrator.mergeBoardAndProjectNeeds(
                board, curBoot, "prj_cur", "Current", Collections.emptyMap());
        assertEquals(3, initial.size());

        SimpleFeedModel.FeedItem ag = findByUid(initial, "T-10");
        assertNotNull(ag);
        assertTrue(ag.isAutoGroup());
        assertEquals("AutoGroup must collect media from non-primary member F-11", 1, ag.mediaCount());
        assertEquals("/api/media/501/raw", ag.coverMedia().url);

        // Step 2: projectsNeedingHydration should identify prj_other (RG-88 has media_count=2), NOT prj_cur
        List<String> needed = FeedMediaHydrator.projectsNeedingHydration(initial, "prj_cur", true);
        assertEquals(Collections.singletonList("prj_other"), needed);

        // Step 3: cross-project /api/project payload arrives for prj_other
        JSONObject otherProjectPayload = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("id", "RG-88")
                        .put("uid", "RG-88")
                        .put("kind", "review_group")
                        .put("status", "review")
                        .put("title", "Cross-Project Delivery")
                        .put("members", new JSONArray()
                                .put(new JSONObject().put("uid", "F-88").put("media", new JSONArray()
                                        .put(sampleMemberMedia(8801, "assets/media/x1.png", "image", "image", true,
                                                "2026-12-27T00:02:00Z", false, ""))
                                        .put(sampleMemberMedia(8802, "assets/media/x2.mp4", "video", "video", false,
                                                "2026-12-27T00:08:00Z", true, "/api/media/8802/thumb")))))));

        Map<String, JSONObject> extra = new HashMap<>();
        extra.put("prj_other", otherProjectPayload);
        List<SimpleFeedModel.FeedItem> hydrated = FeedMediaHydrator.enrichItems(initial, extra);
        assertTrue(FeedMediaHydrator.hasVisibleMediaGain(initial, hydrated));

        SimpleFeedModel.FeedItem rg88 = findByUid(hydrated, "RG-88");
        assertNotNull(rg88);
        assertTrue(rg88.unread);
        assertEquals(2, rg88.mediaCount());
        assertEquals("/api/media/8802/raw", rg88.coverMedia().url);
        assertTrue(rg88.coverMedia().isVideo);
        assertEquals("/api/media/8802/thumb", rg88.coverMedia().posterUrl);
        assertEquals("/api/media/8801/raw", rg88.mediaUrls.get(1).url);

        SimpleFeedModel.FeedItem rg89 = findByUid(hydrated, "RG-89");
        assertNotNull(rg89);
        assertFalse(rg89.hasMedia());
    }

    @Test
    public void extractGroupMediaHandlesNullAndSingleMemberMarkdownFallback() throws Exception {
        assertTrue(FeedMediaExtractor.extractGroupMedia(null).isEmpty());
        JSONObject rg = new JSONObject()
                .put("id", "RG-12")
                .put("kind", "review_group")
                .put("members", new JSONArray()
                        .put(new JSONObject()
                                .put("uid", "F-12")
                                .put("note", "Preview: ![hero](/api/media/777/raw)")));
        List<SimpleFeedModel.MediaRef> refs = FeedMediaExtractor.extractGroupMedia(rg);
        assertEquals(1, refs.size());
        assertEquals("/api/media/777/raw", refs.get(0).url);
    }

    @Test
    public void cachedCrossProjectPayloadSurvivesTtlDuringBackgroundAutoSyncAndClearsOnManualRefresh() throws Exception {
        FeedMediaHydrator.clearAll();
        try {
            AccountSession session = new AccountSession(
                    "https://ark.example.test", "tok", "demo", "full", "prj_cur", "Current", "qr", 1700000000000L);
            JSONObject payload = new JSONObject().put("needs_you", new JSONArray()
                    .put(new JSONObject()
                            .put("id", "RG-77")
                            .put("uid", "RG-77")
                            .put("kind", "review_group")
                            .put("status", "review")
                            .put("title", "Cross Cached")
                            .put("members", new JSONArray()
                                    .put(new JSONObject().put("uid", "F-77").put("media", new JSONArray()
                                            .put(sampleMemberMedia(7701, "assets/media/c1.png", "image", "image", true,
                                                    "2026-12-27T00:02:00Z", true, "")))))));

            // Simulate a payload fetched 5 minutes ago (past CACHE_TTL_MS = 60s)
            FeedMediaHydrator.clearForUser(session);
            FeedMediaHydrator.PROJECT_PAYLOADS.put("prj_other", payload);
            FeedMediaHydrator.PROJECT_FETCHED_AT.put("prj_other", System.currentTimeMillis() - 300_000L);

            Map<String, JSONObject> cached = FeedMediaHydrator.cachedNeedsSnapshot(session);
            assertEquals("Stale-while-revalidate must keep cached payload across background auto-sync",
                    1, cached.size());
            assertTrue(cached.containsKey("prj_other"));

            // Board with RG-77 (already in cache) and RG-78 (brand-new uncached item with media_count=1)
            JSONObject board = new JSONObject().put("projects", new JSONArray()
                    .put(new JSONObject().put("id", "prj_other").put("name", "Other")
                            .put("groups", new JSONObject().put("review", new JSONArray()
                                    .put(new JSONObject().put("key", "rg:RG-77").put("kind", "review_group")
                                            .put("uid", "RG-77").put("title", "Cross Cached").put("media_count", 1))
                                    .put(new JSONObject().put("key", "rg:RG-78").put("kind", "review_group")
                                            .put("uid", "RG-78").put("title", "Brand New").put("media_count", 1))))));

            List<SimpleFeedModel.FeedItem> merged = FeedMediaHydrator.mergeBoardAndProjectNeeds(
                    board, null, "prj_cur", "Current", cached);
            SimpleFeedModel.FeedItem rg77 = findByUid(merged, "RG-77");
            SimpleFeedModel.FeedItem rg78 = findByUid(merged, "RG-78");
            assertNotNull(rg77);
            assertNotNull(rg78);
            assertEquals("RG-77 must keep its cached media after TTL expires", 1, rg77.mediaCount());
            assertEquals("RG-78 not in old payload yet", 0, rg78.mediaCount());
            assertEquals("Brand-new unhydrated RG-78 must still schedule prj_other re-fetch",
                    Collections.singletonList("prj_other"),
                    FeedMediaHydrator.projectsNeedingHydration(merged, "prj_cur", true));

            // Manual pull-to-refresh clears cached payloads
            FeedMediaHydrator.clearForUser(session);
            assertTrue(FeedMediaHydrator.cachedNeedsSnapshot(session).isEmpty());
        } finally {
            FeedMediaHydrator.clearAll();
        }
    }

    private static SimpleFeedModel.FeedItem findByUid(List<SimpleFeedModel.FeedItem> list, String uid) {
        for (SimpleFeedModel.FeedItem it : list) {
            if (it != null && uid.equals(it.uid)) return it;
        }
        return null;
    }
}
