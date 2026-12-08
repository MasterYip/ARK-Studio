/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.util.Collections;
import java.util.Set;

/** Unit tests for {@link MapScopeFoldState} (T-0357 Map topic/line fold persistence & defaults). */
public class MapScopeFoldStateTest {

    @Test
    public void defaultsToCollapsedOnFirstVisit() {
        Set<String> closed = MapScopeFoldState.decode(null, MapScopeFoldState.SIMPLE_MAP_DEFAULTS);
        assertTrue(closed.contains(MapScopeFoldState.SEC_TOPICS));
        assertTrue(closed.contains(MapScopeFoldState.SEC_LINES));
        assertTrue(MapScopeFoldState.isFolded(closed, MapScopeFoldState.SEC_TOPICS, false));
        assertTrue(MapScopeFoldState.isFolded(closed, MapScopeFoldState.SEC_LINES, false));
    }

    @Test
    public void distinguishesExplicitAllExpandedFromUnsetDefault() {
        // User expands both sections -> closed set becomes empty -> encoded as "[]"
        String encoded = MapScopeFoldState.encode(Collections.emptySet());
        assertEquals("[]", encoded);
        Set<String> restored = MapScopeFoldState.decode(encoded, MapScopeFoldState.SIMPLE_MAP_DEFAULTS);
        assertTrue(restored.isEmpty());
        assertFalse(MapScopeFoldState.isFolded(restored, MapScopeFoldState.SEC_TOPICS, false));
        assertFalse(MapScopeFoldState.isFolded(restored, MapScopeFoldState.SEC_LINES, false));
    }

    @Test
    public void togglesRoundTripAndSearchBypassesFoldingWithoutMutatingMemory() {
        Set<String> closed = MapScopeFoldState.decode("", MapScopeFoldState.SIMPLE_MAP_DEFAULTS);
        assertFalse(MapScopeFoldState.toggle(closed, MapScopeFoldState.SEC_TOPICS));
        assertTrue(MapScopeFoldState.toggle(closed, "t:TP-0014"));

        String raw = MapScopeFoldState.encode(closed);
        Set<String> reloaded = MapScopeFoldState.decode(raw, MapScopeFoldState.SIMPLE_MAP_DEFAULTS);
        assertFalse(MapScopeFoldState.isFolded(reloaded, MapScopeFoldState.SEC_TOPICS, false));
        assertTrue(MapScopeFoldState.isFolded(reloaded, MapScopeFoldState.SEC_LINES, false));
        assertTrue(MapScopeFoldState.isFolded(reloaded, "t:TP-0014", false));

        // While searching, folded sections/nodes temporarily render expanded without mutating state
        assertFalse(MapScopeFoldState.isFolded(reloaded, MapScopeFoldState.SEC_LINES, true));
        assertFalse(MapScopeFoldState.isFolded(reloaded, "t:TP-0014", true));
        assertTrue(reloaded.contains(MapScopeFoldState.SEC_LINES));
        assertTrue(reloaded.contains("t:TP-0014"));
    }
}
