package com.masteryip.arkstudio.model;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.List;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

/** Unit tests for ARK Studio built-in node markers ({@link NodeMarkers}). */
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
}
