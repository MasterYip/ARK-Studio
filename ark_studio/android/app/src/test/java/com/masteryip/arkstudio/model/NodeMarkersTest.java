/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

/** Unit tests for ARK Studio built-in node markers and custom bookmark folders ({@link NodeMarkers}). */
public class NodeMarkersTest {

    @Test
    public void toggleMarkerRespectsExclusiveGroupsMultiGroupsAndPreservesOtherTags() {
        List<NodeMarkers.Group> groups = NodeMarkers.defaults();
        List<String> tags = Arrays.asList("branch:apk", "needs:review");

        // Add yellow star -> appended while preserving existing non-marker tags
        tags = NodeMarkers.toggleMarker(tags, groups, "star-yellow");
        assertTrue(tags.contains("branch:apk"));
        assertTrue(tags.contains("needs:review"));
        assertTrue(tags.contains("marker:star-yellow"));
        assertTrue(NodeMarkers.hasAnyMarker(tags));

        // Add red star (exclusive group "star") -> replaces yellow star
        tags = NodeMarkers.toggleMarker(tags, groups, "star-red");
        assertFalse(tags.contains("marker:star-yellow"));
        assertTrue(tags.contains("marker:star-red"));

        // Add non-exclusive symbol markers -> both coexist with red star
        tags = NodeMarkers.toggleMarker(tags, groups, "check-green");
        tags = NodeMarkers.toggleMarker(tags, groups, "question");
        assertTrue(tags.contains("marker:star-red"));
        assertTrue(tags.contains("marker:check-green"));
        assertTrue(tags.contains("marker:question"));
        assertEquals(3, NodeMarkers.extractMarkerIds(tags).size());

        // Tapping red star again removes it cleanly
        tags = NodeMarkers.toggleMarker(tags, groups, "star-red");
        assertFalse(tags.contains("marker:star-red"));
        assertEquals(2, NodeMarkers.extractMarkerIds(tags).size());
        assertFalse(NodeMarkers.hasMarkerInGroup(tags, groups, "star"));
        assertTrue(NodeMarkers.hasMarkerInGroup(tags, groups, "symbol"));
        assertFalse(NodeMarkers.hasAnyMarker(Collections.singletonList("branch:apk")));
    }

    @Test
    public void customFolderNameValidationEnforcesProtocol() {
        List<NodeMarkers.Group> groups = NodeMarkers.defaults();

        NodeMarkers.FolderValidation zh = NodeMarkers.validateFolderName("  论文灵感 \n ", groups);
        assertTrue(zh.valid);
        assertEquals("论文灵感", zh.name);

        NodeMarkers.FolderValidation mixed = NodeMarkers.validateFolderName("CVPR 2026\t待复现", groups);
        assertTrue(mixed.valid);
        assertEquals("CVPR 2026 待复现", mixed.name);

        assertEquals(NodeMarkers.FolderValidation.Error.EMPTY,
                NodeMarkers.validateFolderName("   \n\t ", groups).error);
        assertEquals(NodeMarkers.FolderValidation.Error.CONTAINS_COLON,
                NodeMarkers.validateFolderName("bad:folder", groups).error);
        assertEquals(NodeMarkers.FolderValidation.Error.TOO_LONG,
                NodeMarkers.validateFolderName("一二三四五六七八九十一二三四五六七八九十一二三四五六七八九十一二三", groups).error);
        assertEquals(NodeMarkers.FolderValidation.Error.CONFLICTS_BUILTIN,
                NodeMarkers.validateFolderName("star-yellow", groups).error);
        assertEquals(NodeMarkers.FolderValidation.Error.CONFLICTS_BUILTIN,
                NodeMarkers.validateFolderName("flag-red", groups).error);
        assertEquals(NodeMarkers.FolderValidation.Error.CONFLICTS_BUILTIN,
                NodeMarkers.validateFolderName("check-green", groups).error);
    }

    @Test
    public void customFoldersCoexistNonExclusivelyWithBuiltInsAndDistinctVisuals() {
        List<NodeMarkers.Group> groups = NodeMarkers.defaults();
        List<String> tags = Arrays.asList("branch:移动端与桌面端");

        tags = NodeMarkers.toggleMarker(tags, groups, "论文灵感");
        tags = NodeMarkers.toggleMarker(tags, groups, "待复现");
        tags = NodeMarkers.toggleMarker(tags, groups, "star-yellow");

        assertTrue(NodeMarkers.hasCustomFolder(tags, "论文灵感"));
        assertTrue(NodeMarkers.hasCustomFolder(tags, "待复现"));
        assertEquals(Arrays.asList("论文灵感", "待复现"), NodeMarkers.extractCustomFolders(tags, groups));

        // Switching exclusive built-in star preserves all custom folders
        tags = NodeMarkers.toggleMarker(tags, groups, "star-blue");
        assertTrue(tags.contains("marker:论文灵感"));
        assertTrue(tags.contains("marker:待复现"));
        assertTrue(tags.contains("marker:star-blue"));
        assertFalse(tags.contains("marker:star-yellow"));

        // Active markers render custom folders with distinct CUSTOM_GROUP_ID & indigo color
        List<NodeMarkers.Marker> active = NodeMarkers.activeMarkers(tags, groups);
        assertEquals(3, active.size());
        assertTrue(NodeMarkers.isCustomFolder(active.get(0)));
        assertEquals(NodeMarkers.CUSTOM_FOLDER_COLOR, active.get(0).colorHex);
        assertEquals("论文灵感", active.get(0).customLabel);
        assertFalse(NodeMarkers.isCustomFolder(active.get(2)));

        // Removing one custom folder leaves the other intact
        tags = NodeMarkers.toggleMarker(tags, groups, "论文灵感");
        assertEquals(Collections.singletonList("待复现"), NodeMarkers.extractCustomFolders(tags, groups));
    }

    @Test
    public void customFolderDiscoveryMergeAndCodecRoundTrip() throws Exception {
        List<NodeMarkers.Group> groups = NodeMarkers.defaults();
        JSONArray units = new JSONArray()
                .put(new JSONObject().put("uid", "T-1").put("tags", new JSONArray()
                        .put("marker:star-yellow").put("marker:论文灵感").put("branch:x")))
                .put(new JSONObject().put("uid", "T-2").put("tags", new JSONArray()
                        .put("marker:待复现").put("marker:论文灵感")));

        List<String> discovered = NodeMarkers.collectCustomFoldersFromUnits(units, groups);
        assertEquals(Arrays.asList("论文灵感", "待复现"), discovered);

        List<String> merged = NodeMarkers.mergeCustomFolderCatalog(
                Arrays.asList("置顶收藏", "论文灵感", "star-red"),
                discovered,
                groups);
        assertEquals(Arrays.asList("置顶收藏", "论文灵感", "待复现"), merged);

        String encoded = NodeMarkers.encodeFolderCatalog(merged);
        assertEquals(merged, NodeMarkers.decodeFolderCatalog(encoded));
    }
}
