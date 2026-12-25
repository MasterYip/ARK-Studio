/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.lang.reflect.Field;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Set;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

/** Unit tests for optimistic Home feed read-marking in {@link SimpleFeedCache}. */
public class SimpleFeedCacheReadTest {

    @Test
    public void collectSeenKeysExtractsKeysMembersAndUnitFallback() throws Exception {
        JSONObject proj = new JSONObject().put("id", "p1").put("name", "Proj");
        JSONObject groupItem = new JSONObject()
                .put("kind", "review_group")
                .put("group_id", "rg1")
                .put("new", true)
                .put("keys", new JSONArray().put("u:T-0010").put("u:T-0011"))
                .put("members", new JSONArray()
                        .put(new JSONObject().put("uid", "T-0010").put("key", "u:T-0010").put("new", true))
                        .put(new JSONObject().put("uid", "T-0012").put("new", true)));
        SimpleFeedModel.FeedItem group = SimpleFeedModel.fromBoardItem(proj, groupItem, "review");
        List<String> keys = SimpleFeedCache.collectSeenKeys(group);
        assertTrue(keys.contains("u:T-0010"));
        assertTrue(keys.contains("u:T-0011"));
        assertTrue(keys.contains("u:T-0012"));

        JSONObject bareUnit = new JSONObject()
                .put("uid", "T-0273")
                .put("title", "Preview APK")
                .put("new", true);
        SimpleFeedModel.FeedItem unit = SimpleFeedModel.fromBoardItem(proj, bareUnit, "review");
        assertEquals(Collections.singletonList("u:T-0273"), SimpleFeedCache.collectSeenKeys(unit));
    }

    @Test
    public void mutateBoardAndBootClearsTargetUnreadAndKeepsOthersUnread() throws Exception {
        JSONObject board = new JSONObject()
                .put("projects", new JSONArray().put(new JSONObject()
                        .put("id", "p1")
                        .put("name", "Proj")
                        .put("review_new", 2)
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "T-0273")
                                                .put("key", "u:T-0273")
                                                .put("new", true))
                                        .put(new JSONObject()
                                                .put("uid", "T-0274")
                                                .put("key", "u:T-0274")
                                                .put("new", true)))
                                .put("decision", new JSONArray()
                                        .put(new JSONObject()
                                                .put("uid", "D-0010")
                                                .put("key", "u:D-0010")
                                                .put("new", true))))));

        Set<String> targetKeys = new HashSet<>(Collections.singletonList("u:T-0273"));
        Set<String> targetUids = new HashSet<>(Collections.singletonList("T-0273"));
        assertTrue(SimpleFeedCache.mutateBoardFeedItemRead(board, "p1", targetKeys, targetUids, ""));
        // Second call is idempotent -> false
        assertFalse(SimpleFeedCache.mutateBoardFeedItemRead(board, "p1", targetKeys, targetUids, ""));

        JSONObject p1 = board.getJSONArray("projects").getJSONObject(0);
        assertEquals(1, p1.getInt("review_new"));
        JSONArray reviews = p1.getJSONObject("groups").getJSONArray("review");
        assertFalse(reviews.getJSONObject(0).getBoolean("new"));
        assertTrue(reviews.getJSONObject(1).getBoolean("new"));
        assertTrue(p1.getJSONObject("groups").getJSONArray("decision").getJSONObject(0).getBoolean("new"));

        JSONObject boot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("uid", "T-0273")
                        .put("new", true)
                        .put("members", new JSONArray()
                                .put(new JSONObject().put("uid", "T-0273").put("new", true))))
                .put(new JSONObject().put("uid", "T-0274").put("new", true)));
        assertTrue(SimpleFeedCache.mutateBootNeedsRead(boot, targetKeys, targetUids, ""));
        assertFalse(boot.getJSONArray("needs_you").getJSONObject(0).getBoolean("new"));
        assertFalse(boot.getJSONArray("needs_you").getJSONObject(0)
                .getJSONArray("members").getJSONObject(0).getBoolean("new"));
        assertTrue(boot.getJSONArray("needs_you").getJSONObject(1).getBoolean("new"));
    }

    @Test
    public void mergeBoardAndBootstrapEnrichesWithoutWipingUnreadOrResurrectingStaleBoot() throws Exception {
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_ark")
                        .put("name", "ARK_Develop")
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("key", "u:T-0273")
                                                .put("keys", new JSONArray().put("u:T-0273"))
                                                .put("kind", "review")
                                                .put("uid", "T-0273")
                                                .put("type", "task")
                                                .put("title", "Android Simple Mode")
                                                .put("new", true)
                                                .put("since", "2026-12-04T19:20:00Z"))))));

        // /api/bootstrap needs_you omits `new` (so boot item has unread=false) and carries media + a stale/handled item
        JSONObject boot = new JSONObject().put("needs_you", new JSONArray()
                .put(new JSONObject()
                        .put("uid", "T-0273")
                        .put("type", "task")
                        .put("status", "review")
                        .put("title", "Android Simple Mode")
                        .put("media", new JSONArray().put(new JSONObject()
                                .put("url", "/api/media/901/raw").put("kind", "image"))))
                .put(new JSONObject()
                        .put("uid", "D-0108")
                        .put("type", "decision")
                        .put("status", "open")
                        .put("title", "Stale item not in fresh board")));

        List<SimpleFeedModel.FeedItem> merged = SimpleFeedPage.mergeBoardAndBootstrap(
                board, boot, "prj_ark", "ARK_Develop");
        // Must NOT resurrect D-0108 missing from authoritative board!
        assertEquals(1, merged.size());
        SimpleFeedModel.FeedItem item = merged.get(0);
        assertEquals("T-0273", item.uid);
        // Must preserve board's unread=true AND gain boot's media!
        assertTrue(item.unread);
        assertEquals(1, item.mediaCount());
        assertEquals("/api/media/901/raw", item.coverMedia().url);
    }

    @Test
    public void assistantNoticeOpKeyValidatedAsReplyNeedsKey() throws Exception {
        assertTrue(SimpleFeedCache.isValidNeedsKey("op:1234"));
        assertTrue(SimpleFeedCache.isReplyNeedsKey("op:1234"));
        assertTrue(SimpleFeedCache.isValidNeedsKey("rgm:56"));
        assertTrue(SimpleFeedCache.isReplyNeedsKey("rgm:56"));
        assertFalse(SimpleFeedCache.isValidNeedsKey("op:"));
        assertFalse(SimpleFeedCache.isValidNeedsKey("op:abc"));

        JSONObject proj = new JSONObject().put("id", "prj_ark").put("name", "ARK_Develop");
        JSONObject raw = new JSONObject()
                .put("key", "op:987")
                .put("kind", "owner_notice")
                .put("uid", "T-0717")
                .put("title", "Assistant notice")
                .put("action", "accepted")
                .put("review_kind", "approval")
                .put("by_assistant", true)
                .put("new", true);
        SimpleFeedModel.FeedItem item = SimpleFeedModel.fromBoardItem(proj, raw, "reply");
        List<String> keys = SimpleFeedCache.collectSeenKeys(item);
        assertEquals(1, keys.size());
        assertEquals("op:987", keys.get(0));
    }

    private static void seedFreshBoardCache(AccountSession session, JSONObject board) throws Exception {
        long now = System.currentTimeMillis();
        String uk = session.serverUrl + "\n" + session.user + "\n" + session.signedInAt;
        setCacheField("userScopeKey", uk);
        setCacheField("cachedBoard", board);
        setCacheField("boardAtMs", now);
        setCacheField("feedBoardAtMs", now);
    }

    private static void setCacheField(String name, Object value) throws Exception {
        Field f = SimpleFeedCache.class.getDeclaredField(name);
        f.setAccessible(true);
        f.set(null, value);
    }

    @Test
    public void roadmapMutationInvalidationMarksCacheStaleClearsReadTombstoneAndRemovesAcceptedCard() throws Exception {
        SimpleFeedCache.invalidate();
        AccountSession session = new AccountSession(
                "https://ark.example", "arkm_test", "owner", "full",
                "prj_ark", "ARK_Develop", AccountSession.SOURCE_QR, 1700000000L);
        JSONObject board = new JSONObject().put("projects", new JSONArray()
                .put(new JSONObject()
                        .put("id", "prj_ark")
                        .put("name", "ARK_Develop")
                        .put("review_new", 1)
                        .put("groups", new JSONObject()
                                .put("review", new JSONArray()
                                        .put(new JSONObject()
                                                .put("key", "u:F-77")
                                                .put("uid", "F-77")
                                                .put("title", "Roadmap proposal")
                                                .put("new", true)
                                                .put("since", "2026-12-25T10:00:00Z"))))));
        seedFreshBoardCache(session, board);
        assertTrue(SimpleFeedCache.isFresh(session));
        assertTrue(SimpleFeedCache.isFreshForFeed(session));
        SimpleFeedCache.recordOptimisticReadKey("u:F-77");
        assertTrue(SimpleFeedCache.optimisticReadKeys.containsKey("u:F-77"));

        long verBefore = SimpleFeedDetailActivity.mutationVersion;
        RoadmapScheduleRunUi.invalidateHomeCaches(session, null, "F-77", false);
        assertFalse(SimpleFeedCache.isFresh(session));
        assertFalse(SimpleFeedCache.isFreshForFeed(session));
        assertFalse(SimpleFeedCache.optimisticReadKeys.containsKey("u:F-77"));
        assertEquals(verBefore + 1L, SimpleFeedDetailActivity.mutationVersion);

        // Accepting the proposal removes F-77 from cached board immediately and bumps mutationVersion.
        seedFreshBoardCache(session, board);
        assertTrue(SimpleFeedCache.isFresh(session));
        long verBeforeAccept = SimpleFeedDetailActivity.mutationVersion;
        RoadmapScheduleRunUi.invalidateHomeCaches(session, null, "F-77", true);
        assertFalse(SimpleFeedCache.isFresh(session));
        assertEquals(verBeforeAccept + 1L, SimpleFeedDetailActivity.mutationVersion);
        SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(session);
        assertEquals(0, snap.board.getJSONArray("projects").getJSONObject(0)
                .getJSONObject("groups").getJSONArray("review").length());
        SimpleFeedCache.invalidate();
    }
}
