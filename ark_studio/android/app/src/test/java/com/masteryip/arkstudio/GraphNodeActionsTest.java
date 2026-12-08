/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.assertEquals;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;

public class GraphNodeActionsTest {
    @Test
    public void bundleKeepsOnlyTheSelectedProjectAndUnits() {
        assertEquals(
                "/api/export?format=bundle&depth=1&units=T-3%2CF-1&project=QA%20project",
                GraphNodeActions.bundlePath(Arrays.asList("T-3", " F-1 ", "T-3"), 1, "QA project"));
        assertEquals(
                "/api/export?format=bundle&depth=0&units=T-3&project=QA",
                GraphNodeActions.bundlePath(Collections.singletonList("T-3"), 0, "QA"));
    }

    @Test
    public void emptyOrAmbiguousSelectionsCannotExportTheEntireProject() {
        assertEquals("", GraphNodeActions.bundlePath(Collections.emptyList(), 0, "QA"));
        assertEquals("", GraphNodeActions.bundlePath(Arrays.asList("T-1", "T-2,F-1"), 1, "QA"));
        assertEquals("", GraphNodeActions.bundlePath(Arrays.asList("T-1", ""), 1, "QA"));
        assertEquals("", GraphNodeActions.bundlePath(Collections.singletonList("T-1"), 1, ""));
        assertEquals("", GraphNodeActions.bundlePath(Collections.singletonList("T-1"), -1, "QA"));
    }
}
