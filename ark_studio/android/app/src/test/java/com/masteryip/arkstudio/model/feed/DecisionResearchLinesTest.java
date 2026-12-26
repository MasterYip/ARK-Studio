/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import com.masteryip.arkstudio.model.SimpleFeedModel;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

/**
 * Pure-Java regression tests for T-0999: Decision node research-line extraction from
 * {@code /api/me/board} ({@code lines}), {@code /api/bootstrap} ({@code branches}), raw
 * {@code branch:} tags, {@code FeedItem.enrichFrom}, and parent-unit fallback.
 */
public class DecisionResearchLinesTest {

    @Test
    public void collectsLinesFromMyBoardPayloadWithoutBranchesOrTags() throws Exception {
        JSONObject boardDecision = new JSONObject()
                .put("uid", "D-0868")
                .put("kind", "decision")
                .put("title", "Gate 1 方案审批")
                .put("lines", new JSONArray().put("移动端与桌面端").put("核心架构"));

        List<String> lines = FeedResearchLines.fromItem(boardDecision);
        assertEquals(Arrays.asList("移动端与桌面端", "核心架构"), lines);
        assertEquals("移动端与桌面端  +1", FeedResearchLines.pillLabel(lines));
    }

    @Test
    public void deduplicatesAcrossBranchesLinesAndBranchTags() throws Exception {
        JSONObject mixed = new JSONObject()
                .put("branches", new JSONArray().put("移动端与桌面端"))
                .put("lines", new JSONArray().put("移动端与桌面端").put("branch:自动研究"))
                .put("tags", new JSONArray().put("branch:自动研究").put("needs:decided").put("branch:发布工程"));

        assertEquals(Arrays.asList("移动端与桌面端", "自动研究", "发布工程"),
                FeedResearchLines.fromItem(mixed));
        assertEquals(Collections.singletonList("移动端与桌面端"),
                FeedResearchLines.fromTagList(Arrays.asList("star", "branch:移动端与桌面端", "folder:A")));
    }

    @Test
    public void enrichFromUnitPreservesBootstrapBranchesOnBoardDecision() throws Exception {
        JSONObject boardRaw = new JSONObject()
                .put("uid", "D-0900")
                .put("kind", "decision")
                .put("keys", new JSONArray().put("u:D-0900"));
        JSONObject bootRaw = new JSONObject()
                .put("uid", "D-0900")
                .put("type", "decision")
                .put("branches", new JSONArray().put("移动端与桌面端"));

        SimpleFeedModel.FeedItem boardItem = new SimpleFeedModel.FeedItem(
                "D-0900", SimpleFeedModel.TargetKind.UNIT, "D-0900", "", "",
                "prj_1", "ARK_Develop", "Decision title", "", "", "",
                SimpleFeedModel.KIND_DECISION, "decision", "decision", "open",
                true, Collections.emptyList(), "agent", "2026-12-26T01:00:00Z",
                0, 0, boardRaw, null);
        SimpleFeedModel.FeedItem bootItem = new SimpleFeedModel.FeedItem(
                "D-0900", SimpleFeedModel.TargetKind.UNIT, "D-0900", "", "",
                "prj_1", "ARK_Develop", "Decision title", "", "Body", "Excerpt",
                SimpleFeedModel.KIND_DECISION, "decision", "decision", "open",
                false, Collections.emptyList(), "agent", "2026-12-26T01:00:00Z",
                0, 0, bootRaw, null);

        assertTrue(boardItem.branches.isEmpty());
        SimpleFeedModel.FeedItem merged = boardItem.enrichFrom(bootItem);
        assertEquals(Collections.singletonList("移动端与桌面端"), merged.branches);
        assertNotNull(merged.rawItem.optJSONArray("keys"));
        assertEquals("u:D-0900", merged.rawItem.optJSONArray("keys").optString(0));
    }

    @Test
    public void parseMyBoardDecisionWithLinesFieldPopulatesBranches() throws Exception {
        JSONObject proj = new JSONObject()
                .put("id", "prj_1")
                .put("name", "ARK_Develop")
                .put("groups", new JSONObject().put("decision", new JSONArray().put(
                        new JSONObject()
                                .put("uid", "D-0901")
                                .put("kind", "decision")
                                .put("title", "请选择默认方案")
                                .put("lines", new JSONArray().put("移动端与桌面端"))
                                .put("unread", true))));
        JSONObject board = new JSONObject().put("projects", new JSONArray().put(proj));

        List<SimpleFeedModel.FeedItem> items = SimpleFeedModel.parseBoard(board);
        assertEquals(1, items.size());
        assertEquals(SimpleFeedModel.KIND_DECISION, items.get(0).kind);
        assertEquals(Collections.singletonList("移动端与桌面端"), items.get(0).branches);
    }

    @Test
    public void forDetailFallsBackToParentUnitsOnlyWhenDecisionHasNoDirectLines() throws Exception {
        JSONObject parentTask = new JSONObject()
                .put("uid", "T-0998")
                .put("type", "task")
                .put("tags", new JSONArray().put("branch:移动端与桌面端"));
        JSONObject askDecisionWithoutTag = new JSONObject()
                .put("uid", "D-0902")
                .put("type", "decision")
                .put("tags", new JSONArray())
                .put("_parent_units", new JSONArray().put(parentTask));

        assertEquals(Collections.singletonList("移动端与桌面端"),
                FeedResearchLines.forDetail(askDecisionWithoutTag, null, null, null));

        // When the decision itself already has a branch tag, keep its direct line without polluting from parent.
        JSONObject decisionWithOwnTag = new JSONObject()
                .put("uid", "D-0903")
                .put("type", "decision")
                .put("tags", new JSONArray().put("branch:核心架构"))
                .put("_parent_units", new JSONArray().put(parentTask));
        assertEquals(Collections.singletonList("核心架构"),
                FeedResearchLines.forDetail(decisionWithOwnTag, null, null, null));
    }
}
