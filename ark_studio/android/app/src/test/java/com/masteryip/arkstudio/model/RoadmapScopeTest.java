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

public class RoadmapScopeTest {

    private static JSONObject branches() throws Exception {
        return new JSONObject()
                .put("prefix", "branch")
                .put("items", new JSONArray()
                        .put(new JSONObject()
                                .put("tag", "branch:alpha")
                                .put("name", "alpha")
                                .put("topic", new JSONObject()
                                        .put("uid", "T-ALPHA")
                                        .put("via", "rule")))
                        .put(new JSONObject()
                                .put("tag", "branch:beta")
                                .put("name", "beta")
                                .put("topic", new JSONObject()
                                        .put("uid", "T-BETA")
                                        .put("via", "tag")))
                        .put(new JSONObject()
                                .put("tag", "branch:gamma")
                                .put("name", "gamma")
                                .put("topic", new JSONObject()
                                        .put("uid", "T-GAMMA")
                                        .put("via", "rule"))));
    }

    @Test
    public void storedTopicIsScopedToItself() throws Exception {
        assertEquals("topic:T-PLAIN", RoadmapScope.forTopic("T-PLAIN", false, branches()));
    }

    @Test
    public void lineTopicIsScopedToItsLineTag() throws Exception {
        assertEquals("line:branch:alpha", RoadmapScope.forTopic("branch:alpha", true, branches()));
    }

    @Test
    public void combinedLinesHaveNoRoadmapScope() throws Exception {
        assertEquals("", RoadmapScope.forTopic("branch:alpha branch:beta", true, branches()));
        assertEquals("", RoadmapScope.forTopic("branch:alpha\tbranch:beta", true, branches()));
        assertTrue(RoadmapScope.combined("branch:alpha branch:beta"));
        assertFalse(RoadmapScope.combined("  branch:alpha  "));
    }

    @Test
    public void storedTopicLinkedByRuleSharesItsLinesRoadmap() throws Exception {
        assertEquals("line:branch:alpha", RoadmapScope.forTopic("T-ALPHA", false, branches()));
    }

    @Test
    public void storedTopicLinkedByTagOnlyKeepsItsOwnScope() throws Exception {
        assertEquals("topic:T-BETA", RoadmapScope.forTopic("T-BETA", false, branches()));
    }

    @Test
    public void linkedLineFallsBackToPrefixAndNameWithoutTagField() throws Exception {
        JSONObject data = new JSONObject()
                .put("prefix", "line")
                .put("items", new JSONArray().put(new JSONObject()
                        .put("name", "delta")
                        .put("topic", new JSONObject().put("uid", "T-DELTA").put("via", "rule"))));
        assertEquals("line:line:delta", RoadmapScope.forTopic("T-DELTA", false, data));
    }

    @Test
    public void refFallbackAndEmptyInputs() {
        assertEquals("", RoadmapScope.forTopic("", false, null));
        assertEquals("", RoadmapScope.forRef("branch:alpha branch:beta"));
        assertEquals("line:branch:alpha", RoadmapScope.forRef("branch:alpha"));
        assertEquals("topic:T-0001", RoadmapScope.forRef("T-0001"));
    }

    @Test
    public void apiPathAddsEncodedScopeOnlyWhenPresent() {
        assertEquals("/api/project/roadmap", RoadmapScope.path(""));
        assertEquals("/api/project/roadmap", RoadmapScope.path("  "));
        assertEquals("/api/project/roadmap?scope=topic%3AT-0001", RoadmapScope.path("topic:T-0001"));
        assertEquals("/api/project/roadmap?scope=line%3Abranch%3Aalpha",
                RoadmapScope.path("line:branch:alpha"));
    }
}
