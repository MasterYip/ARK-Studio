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

public class ResearchLineScopeTest {

    private static JSONObject node(int id, String uid, String... tags) throws Exception {
        JSONArray arr = new JSONArray();
        for (String t : tags) arr.put(t);
        return new JSONObject().put("id", id).put("uid", uid).put("tags", arr);
    }

    private static JSONObject sampleSnapshot() throws Exception {
        JSONArray nodes =
                new JSONArray()
                        .put(node(1, "T-0001", "branch:dex-track"))
                        .put(node(2, "T-0002", "branch:dex-track/dexx-lab"))
                        .put(node(3, "T-0003", "branch:dex-track/literature"))
                        .put(node(4, "T-0004", "branch:dex-track/xhand-force"))
                        // Sibling with shared string prefix MUST NOT match dex-track!
                        .put(node(5, "T-0005", "branch:dex-track-extra"))
                        // Implicit parent 'misc' & 'misc/chair-traverse' (0 direct units)
                        .put(node(6, "T-0006", "branch:misc/chair-traverse/dex3-partymimic"))
                        .put(node(7, "T-0007", "branch:misc/chair-traverse/sim2real-eval"))
                        .put(node(8, "T-0008", "branch:misc/whole-body-ctrl"))
                        // Unit carrying TWO child tags under 'misc' (must count ONCE!)
                        .put(
                                node(
                                        9,
                                        "D-0009",
                                        "branch:misc/whole-body-ctrl",
                                        "branch:misc/chair-traverse/sim2real-eval"))
                        // Multi-line unit across unrelated families
                        .put(node(10, "T-0010", "branch:meta", "branch:dex-track/dexx-lab"));

        JSONArray edges =
                new JSONArray()
                        .put(new JSONObject().put("id", 101).put("source", 2).put("target", 1).put("relation", "part_of"))
                        .put(new JSONObject().put("id", 102).put("source", 6).put("target", 7).put("relation", "depends_on"))
                        .put(new JSONObject().put("id", 103).put("source", 2).put("target", 5).put("relation", "relates_to"));

        return new JSONObject().put("nodes", nodes).put("edges", edges);
    }

    @Test
    public void parentLineIncludesDirectAndAllDescendantSublinesWithoutPrefixCollision() throws Exception {
        JSONObject snap = sampleSnapshot();

        // dex-track: T-0001 (direct) + T-0002, T-0003, T-0004, T-0010 (sub-lines) = 5; excludes T-0005 (dex-track-extra)
        assertEquals(5, ResearchLineScope.countMatchingNodes(snap, "branch", "dex-track"));
        JSONObject filtered = ResearchLineScope.filterSnapshotByLine(snap, "branch", "dex-track");
        assertEquals(5, filtered.getJSONArray("nodes").length());
        // Edge 101 (2->1) kept; edge 103 (2->5) dropped because T-0005 is outside dex-track
        assertEquals(1, filtered.getJSONArray("edges").length());
        assertEquals(101, filtered.getJSONArray("edges").getJSONObject(0).getInt("id"));

        // Leaf sub-line dex-track/dexx-lab: T-0002 + T-0010 = 2
        assertEquals(2, ResearchLineScope.countMatchingNodes(snap, "branch", "dex-track/dexx-lab"));
        // Sibling dex-track-extra: T-0005 only = 1
        assertEquals(1, ResearchLineScope.countMatchingNodes(snap, "branch", "dex-track-extra"));
    }

    @Test
    public void implicitParentWithZeroDirectUnitsCountsDeduplicatedSubtree() throws Exception {
        JSONObject snap = sampleSnapshot();

        // misc has 0 direct units, 4 unique descendants (T-0006, T-0007, T-0008, D-0009) — D-0009 counted once!
        assertEquals(4, ResearchLineScope.countMatchingNodes(snap, "branch", "misc"));
        // misc/chair-traverse has 0 direct units, 3 unique descendants (T-0006, T-0007, D-0009)
        assertEquals(3, ResearchLineScope.countMatchingNodes(snap, "branch", "misc/chair-traverse"));
        // misc/chair-traverse/dex3-partymimic: T-0006 = 1
        assertEquals(1, ResearchLineScope.countMatchingNodes(snap, "branch", "misc/chair-traverse/dex3-partymimic"));
        // misc/whole-body-ctrl: T-0008 + D-0009 = 2
        assertEquals(2, ResearchLineScope.countMatchingNodes(snap, "branch", "misc/whole-body-ctrl"));
    }

    @Test
    public void customPrefixAndPrefixedInputNormalizeCleanly() throws Exception {
        JSONObject branches = new JSONObject().put("prefix", "track");
        assertEquals("track", ResearchLineScope.effectivePrefix(branches, "branch"));
        assertEquals("branch", ResearchLineScope.effectivePrefix(new JSONObject(), ""));
        assertEquals("lab/sub", ResearchLineScope.normalizeLine("track:lab/sub/", "track"));
        assertEquals("lab/sub", ResearchLineScope.normalizeLine("TRACK:/lab//sub/", "track"));

        JSONObject customNode = node(20, "T-0020", "track:lab/sub/leaf", "branch:unrelated");
        assertTrue(ResearchLineScope.matchesLine(customNode, "unrelated", "track", "lab"));
        assertTrue(ResearchLineScope.matchesLine(customNode, "unrelated", "track", "track:lab/sub"));
        // Must NOT falsely match stale fallbackNodeLine from a different prefix when tags array is present
        assertFalse(ResearchLineScope.matchesLine(customNode, "unrelated", "track", "unrelated"));
    }

    @Test
    public void emptyLineMatchesAllAndFilterScopeIsolatesScopedViews() throws Exception {
        JSONObject snap = sampleSnapshot();
        assertEquals(10, ResearchLineScope.countMatchingNodes(snap, "branch", ""));
        assertEquals(-1, ResearchLineScope.countMatchingNodes(null, "branch", "dex-track"));

        assertEquals("prj_123", ResearchLineScope.filterScopeProjectId("prj_123", "", ""));
        assertEquals(
                "prj_123/scope/|dex-track",
                ResearchLineScope.filterScopeProjectId("prj_123", "", "dex-track"));
        assertEquals(
                "prj_123/scope/TP-0001|",
                ResearchLineScope.filterScopeProjectId("prj_123", "TP-0001", ""));
    }
}
