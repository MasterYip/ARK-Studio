/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.*;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.List;
import java.util.Map;

/** JVM unit tests for T-0703 {@link ReviewHistoryModel}. */
public class ReviewHistoryModelTest {

    @Test
    public void parsesReviewGroupsAndNormalizesOutcomes() throws Exception {
        JSONObject notices = new JSONObject()
                .put("items", new JSONArray())
                .put("review_groups", new JSONArray()
                        .put(new JSONObject()
                                .put("key", "rg:RG-55:101")
                                .put("id", "RG-55")
                                .put("title", "Gate P2 Acceptance")
                                .put("review_kind", "acceptance")
                                .put("state", "partial")
                                .put("note", "Fix X-0233")
                                .put("who_label", "MasterYip/Runner")
                                .put("action_at", "2026-12-15T06:11:14+00:00")
                                .put("members", new JSONArray()
                                        .put(new JSONObject().put("uid", "T-0253").put("title", "PTS-2").put("outcome", "accepted"))
                                        .put(new JSONObject().put("uid", "X-0233").put("title", "Audit").put("outcome", "sent_back")))));

        List<ReviewHistoryModel.GroupEntry> groups = ReviewHistoryModel.parseReviewGroups(notices);
        assertEquals(1, groups.size());
        ReviewHistoryModel.GroupEntry g = groups.get(0);
        assertEquals("RG-55", g.id);
        assertEquals("partial", g.outcome);
        assertEquals("MasterYip/Runner", g.who);
        assertEquals(2, g.members.size());
        assertEquals("accepted", g.members.get(0).outcome);
        assertEquals("sent-back", g.members.get(1).outcome);
        assertTrue(g.timestampMs > 0L);
    }

    @Test
    public void foldsSameDecisionMembersAndPreservesLaterReviewsAndDecisions() throws Exception {
        JSONObject notices = new JSONObject()
                .put("items", new JSONArray())
                .put("review_groups", new JSONArray()
                        .put(new JSONObject()
                                .put("key", "rg:RG-202:99")
                                .put("id", "RG-202")
                                .put("title", "Delivery acceptance")
                                .put("review_kind", "acceptance")
                                .put("state", "accepted")
                                .put("action_at", "2026-12-15T06:05:05+00:00")
                                .put("members", new JSONArray()
                                        .put(new JSONObject().put("uid", "T-0694").put("outcome", "accepted"))
                                        .put(new JSONObject().put("uid", "F-0206").put("outcome", "accepted"))
                                        .put(new JSONObject().put("uid", "D-0536").put("outcome", "accepted")))));

        List<ReviewHistoryModel.GroupEntry> groups = ReviewHistoryModel.parseReviewGroups(notices);
        Map<String, List<Long>> covered = ReviewHistoryModel.indexGroupMemberTimestamps(groups);

        long groupMs = SimpleFeedModel.parseTimestampMs("2026-12-15T06:05:05+00:00");
        assertTrue(ReviewHistoryModel.shouldFoldUnit("review", "T-0694", groupMs, covered));
        assertTrue(ReviewHistoryModel.shouldFoldUnit("review", "T-0694", groupMs + 2000L, covered));
        assertFalse(ReviewHistoryModel.shouldFoldUnit("review", "F-0206", groupMs + 60_000L, covered));
        assertFalse(ReviewHistoryModel.shouldFoldUnit("decision", "D-0536", groupMs, covered));

        JSONArray units = new JSONArray()
                .put(new JSONObject().put("uid", "T-0694").put("type", "task").put("outcome_at", "2026-12-15T06:05:05+00:00"))
                .put(new JSONObject().put("uid", "F-0206").put("type", "artifact").put("outcome_at", "2026-12-15T07:00:00+00:00"))
                .put(new JSONObject().put("uid", "D-0536").put("type", "decision").put("outcome_at", "2026-12-15T06:05:05+00:00"));

        List<JSONObject> merged = ReviewHistoryModel.mergeResearchHistoryRows(units, notices);
        assertEquals(3, merged.size());
        assertEquals("F-0206", merged.get(0).optString("uid"));
        // D-0536 and RG-202 share the exact same timestamp; T-0694 was folded out.
        boolean sawRG = false;
        boolean sawDecision = false;
        for (JSONObject row : merged) {
            if ("RG-202".equals(row.optString("uid"))) sawRG = true;
            if ("D-0536".equals(row.optString("uid"))) sawDecision = true;
            assertNotEquals("T-0694", row.optString("uid"));
        }
        assertTrue(sawRG);
        assertTrue(sawDecision);
    }
}
