/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;
import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class MapViewPrefsTest {

    @Test
    public void defaultAndStoredModeRespectRoadmapDefaultAndLocateException() {
        assertEquals(MapViewPrefs.MODE_ROADMAP, MapViewPrefs.defaultModeName(true, false));
        assertEquals(MapViewPrefs.MODE_FORCE, MapViewPrefs.defaultModeName(true, true));
        assertEquals(MapViewPrefs.MODE_FORCE, MapViewPrefs.defaultModeName(false, false));

        assertEquals(MapViewPrefs.MODE_ROADMAP, MapViewPrefs.parseStoredMode(null, true, false));
        assertEquals(MapViewPrefs.MODE_ROADMAP, MapViewPrefs.parseStoredMode("LIST", true, false));
        assertEquals(MapViewPrefs.MODE_FORCE, MapViewPrefs.parseStoredMode("FORCE", true, false));
        assertEquals(MapViewPrefs.MODE_GANTT, MapViewPrefs.parseStoredMode("gantt", true, false));
        assertEquals(MapViewPrefs.MODE_FORCE, MapViewPrefs.parseStoredMode("ROADMAP", false, false));
        // Explicit locate overrides persisted ROADMAP so the target node can be highlighted
        assertEquals(MapViewPrefs.MODE_FORCE, MapViewPrefs.parseStoredMode("ROADMAP", true, true));
    }

    @Test
    public void resolveRoadmapScopeHandlesProjectLineTopicAndRuleLinkedTopic() throws Exception {
        JSONObject branches = new JSONObject()
                .put("prefix", "branch")
                .put("items", new JSONArray().put(
                        new JSONObject()
                                .put("name", "移动端与桌面端")
                                .put("tag", "branch:移动端与桌面端")
                                .put("topic", new JSONObject().put("uid", "TP-0014").put("via", "rule"))));

        assertEquals("", MapViewPrefs.resolveRoadmapScope("", "", "branch", branches));
        assertEquals("line:branch:移动端与桌面端",
                MapViewPrefs.resolveRoadmapScope("", "移动端与桌面端", "branch", branches));
        assertEquals("line:branch:移动端与桌面端",
                MapViewPrefs.resolveRoadmapScope("TP-0014", "", "branch", branches));
        assertEquals("topic:TP-9999",
                MapViewPrefs.resolveRoadmapScope("TP-9999", "", "branch", branches));
    }

    @Test
    public void denseBannerTriggersOnlyOnUnfilteredFullGraphAbove120Nodes() {
        assertFalse(MapViewPrefs.shouldShowDenseBanner(true, 120, "", "", false, false));
        assertTrue(MapViewPrefs.shouldShowDenseBanner(true, 121, "", "", false, false));
        assertFalse(MapViewPrefs.shouldShowDenseBanner(false, 200, "", "", false, false));
        assertFalse(MapViewPrefs.shouldShowDenseBanner(true, 200, "TP-1", "", false, false));
        assertFalse(MapViewPrefs.shouldShowDenseBanner(true, 200, "", "mobile", false, false));
        assertFalse(MapViewPrefs.shouldShowDenseBanner(true, 200, "", "", true, false));
        assertFalse(MapViewPrefs.shouldShowDenseBanner(true, 200, "", "", false, true));
    }

    @Test
    public void formatLineLabelAndPrefKeysNormalizeProperly() {
        assertEquals("a › b › c", MapViewPrefs.formatLineLabel("a/b/c"));
        assertEquals("mobile", MapViewPrefs.formatLineLabel(" mobile "));
        assertTrue(MapViewPrefs.viewPrefKey("https://s", "u", "p1")
                .contains("https://s|u|p1"));
        assertTrue(MapViewPrefs.denseDismissPrefKey("https://s", "u")
                .contains("https://s|u"));
    }
}
