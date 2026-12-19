/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.model.SimpleFeedModel;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

public class FeedReadStateResolverTest {
    @Test
    public void findsReviewGroupReadStateFromCachedBoard() throws Exception {
        JSONObject rgItem = new JSONObject()
                .put("id", "RG-240")
                .put("key", "rg:RG-240")
                .put("new", false);
        JSONObject unreadUnit = new JSONObject()
                .put("uid", "T-0769")
                .put("key", "u:T-0769")
                .put("new", true);
        JSONObject groups = new JSONObject()
                .put("review_groups", new JSONArray().put(rgItem))
                .put("review", new JSONArray().put(unreadUnit));
        JSONObject proj = new JSONObject()
                .put("id", "prj_dev")
                .put("groups", groups);
        JSONObject board = new JSONObject().put("projects", new JSONArray().put(proj));

        Set<String> rgKeys = new LinkedHashSet<>(Collections.singletonList("rg:RG-240"));
        Set<String> rgUids = new LinkedHashSet<>(Collections.singletonList("RG-240"));
        assertEquals(Boolean.FALSE, FeedReadStateResolver.findBoardEntryUnread(
                board, "prj_dev", rgKeys, rgUids, ""));

        Set<String> unitKeys = new LinkedHashSet<>(Collections.singletonList("u:T-0769"));
        Set<String> unitUids = new LinkedHashSet<>(Collections.singletonList("T-0769"));
        assertEquals(Boolean.TRUE, FeedReadStateResolver.findBoardEntryUnread(
                board, "prj_dev", unitKeys, unitUids, ""));

        // Wrong project does not leak across projects
        assertNull(FeedReadStateResolver.findBoardEntryUnread(
                board, "prj_other", unitKeys, unitUids, ""));
    }

    @Test
    public void collectSeenKeysAlwaysIncludesReviewGroupKey() {
        SimpleFeedModel.FeedItem rg = new SimpleFeedModel.FeedItem(
                "RG-240", SimpleFeedModel.TargetKind.REVIEW_GROUP, "", "", "RG-240",
                "prj_dev", "ARK_Develop", "Title", "Note", "Body", "Summary",
                "review_group", "review_groups", "review_group", "review",
                true, Collections.emptyList(), "agent", "2026-12-18T00:00:00Z",
                0, 1, null, null);
        List<String> keys = SimpleFeedCache.collectSeenKeys(rg);
        assertTrue(keys.contains("rg:RG-240"));
    }

    @Test
    public void relativeServerPathEnforcesSameOriginAndBasePrefix() {
        assertEquals("/api/media/55/raw",
                FeedReadStateResolver.relativeServerPath(
                        "https://ark.example.com", "https://ark.example.com/api/media/55/raw"));
        assertEquals("/api/media/55/raw?dl=1",
                FeedReadStateResolver.relativeServerPath(
                        "https://ark.example.com/studio", "https://ark.example.com/studio/api/media/55/raw?dl=1"));
        assertEquals("/api/media/55/raw",
                FeedReadStateResolver.relativeServerPath(
                        "https://ark.example.com", "/api/media/55/raw"));
        assertEquals("",
                FeedReadStateResolver.relativeServerPath(
                        "https://ark.example.com", "https://evil.example.com/api/media/55/raw"));
        assertEquals("",
                FeedReadStateResolver.relativeServerPath(
                        "https://ark.example.com", "//evil.example.com/api/media/55/raw"));
    }

    @Test
    public void findBoardEntryMatchesArrayKeys() throws Exception {
        JSONObject autoGroup = new JSONObject()
                .put("id", "auto:1")
                .put("keys", new JSONArray().put("u:T-0010").put("u:T-0011"))
                .put("new", false);
        JSONObject board = new JSONObject().put("projects", new JSONArray().put(
                new JSONObject().put("id", "prj_dev").put("groups",
                        new JSONObject().put("auto_groups", new JSONArray().put(autoGroup)))));
        Boolean state = FeedReadStateResolver.findBoardEntryUnread(
                board, "prj_dev",
                new LinkedHashSet<>(Collections.singletonList("u:T-0011")),
                Collections.emptySet(), "");
        assertFalse(Boolean.TRUE.equals(state));
        assertEquals(Boolean.FALSE, state);
    }

    @Test
    public void inAppDocumentHintRoutesPdfMarkdownAndCodeButNotBinaryArchives() {
        assertTrue(FeedReadStateResolver.isInAppDocumentHint("/api/media/7/raw", "report.pdf", ""));
        assertTrue(FeedReadStateResolver.isInAppDocumentHint("/api/media/8/raw", "notes.md", ""));
        assertTrue(FeedReadStateResolver.isInAppDocumentHint("/api/media/9/raw", "diagram.mmd", ""));
        assertTrue(FeedReadStateResolver.isInAppDocumentHint("/api/media/10/raw", "script.py", ""));
        assertTrue(FeedReadStateResolver.isInAppDocumentHint("/api/media/11/raw", "config", "json"));
        assertFalse(FeedReadStateResolver.isInAppDocumentHint("/api/media/12/raw", "archive.zip", "zip"));
        assertFalse(FeedReadStateResolver.isInAppDocumentHint("/api/media/13/raw", "app.apk", "apk"));
    }
}
