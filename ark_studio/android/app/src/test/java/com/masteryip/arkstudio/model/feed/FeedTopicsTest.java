/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;

public class FeedTopicsTest {
    private static JSONObject ref(String uid, String title, String type) throws Exception {
        JSONObject o = new JSONObject().put("uid", uid).put("title", title);
        if (type != null) o.put("type", type);
        return o;
    }

    @Test
    public void unitTopicsAndPartOfParentTopicsAreMergedWithoutDuplicates() throws Exception {
        JSONObject unit = new JSONObject()
                .put("topics", new JSONArray().put(ref("TP-0003", "Method", "topic")))
                .put("parents", new JSONArray()
                        .put(ref("TP-0014", "Android", "topic"))
                        .put(ref("T-0100", "Parent task", "task"))
                        .put(ref("TP-0003", "Method", "topic")));
        List<FeedTopics.Topic> topics = FeedTopics.fromItem(unit);
        assertEquals(2, topics.size());
        assertEquals("TP-0003", topics.get(0).uid);
        assertEquals("TP-0014", topics.get(1).uid);
        assertEquals("Method  +1", FeedTopics.pillLabel(topics));
    }

    @Test
    public void parentWithoutTypeCountsOnlyWhenUidIsATopic() throws Exception {
        JSONObject unit = new JSONObject().put("parents", new JSONArray()
                .put(ref("TP-0020", "Story", null))
                .put(ref("Q-0056", "Question", null)));
        List<FeedTopics.Topic> topics = FeedTopics.fromItem(unit);
        assertEquals(1, topics.size());
        assertEquals("TP-0020", topics.get(0).uid);
    }

    @Test
    public void reviewGroupUnionsMemberUnitsAndKeepsTheFirstNonEmptyTitle() throws Exception {
        JSONObject group = new JSONObject().put("members", new JSONArray()
                .put(new JSONObject().put("uid", "F-0001"))
                .put(new JSONObject().put("uid", "F-0002")));
        JSONArray memberUnits = new JSONArray()
                .put(new JSONObject().put("uid", "F-0001")
                        .put("topics", new JSONArray().put(new JSONObject().put("uid", "TP-0001").put("title", JSONObject.NULL))))
                .put(new JSONObject().put("uid", "F-0002")
                        .put("topics", new JSONArray().put(ref("TP-0001", "Sandbox", "topic")))
                        .put("parents", new JSONArray().put(ref("TP-0002", "WM HOI", "topic"))));
        List<FeedTopics.Topic> topics = FeedTopics.forDetail(null, group, group.optJSONArray("members"), memberUnits);
        assertEquals(2, topics.size());
        assertEquals("Sandbox", topics.get(0).label());
        assertEquals("WM HOI", topics.get(1).label());
    }

    @Test
    public void untitledTopicFallsBackToUidAndEmptyInputGivesNoPill() throws Exception {
        JSONObject unit = new JSONObject().put("topics", new JSONArray().put(new JSONObject().put("uid", "TP-0009")));
        assertEquals("TP-0009", FeedTopics.pillLabel(FeedTopics.fromItem(unit)));
        assertTrue(FeedTopics.forDetail(null, null, null, null).isEmpty());
        assertEquals("", FeedTopics.pillLabel(FeedTopics.fromItem(new JSONObject())));
    }

    @Test
    public void researchLinesIncludeReviewGroupMemberUnits() throws Exception {
        JSONArray members = new JSONArray().put(new JSONObject().put("uid", "F-0001"));
        JSONArray memberUnits = new JSONArray().put(new JSONObject().put("uid", "F-0001")
                .put("tags", new JSONArray().put("branch:WM HOI/M3").put("area:android")));
        List<String> lines = FeedResearchLines.forDetail(null, null, members, memberUnits);
        assertEquals(1, lines.size());
        assertEquals("WM HOI/M3", lines.get(0));
        assertTrue(FeedResearchLines.forDetail(null, null, members).isEmpty());
    }
}
