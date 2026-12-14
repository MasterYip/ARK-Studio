/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.junit.Test;

public class WorkspaceSettingsRoutesTest {
    @Test
    public void commonProfileAndSetupLinksResolveLikeWeb() {
        assertEquals("common", WorkspaceSettingsActivity.tabOf("#/settings"));
        assertEquals("profile", WorkspaceSettingsActivity.tabOf("#/settings/profile"));
        assertEquals("resources", WorkspaceSettingsActivity.tabOf("#/settings?settings=setup"));
        assertEquals(
                "resources",
                WorkspaceSettingsActivity.tabOf("#/settings?x=1&settings=setupResources"));
        assertEquals("othersReviews", WorkspaceSettingsActivity.tabOf("#/settings/othersReviews"));
        assertEquals("graphs", WorkspaceSettingsActivity.tabOf("#/settings/graphOverride"));
        assertEquals(
                "notifyPermission",
                WorkspaceSettingsActivity.tabOf("#/settings?settings=notifyPermission"));
        assertEquals("browser", WorkspaceSettingsActivity.tabOf("#/settings/browser"));
        assertEquals("homeFilter", WorkspaceSettingsActivity.tabOf("#/settings/homeFilter"));
        assertEquals("gpu", WorkspaceSettingsActivity.tabOf("#/settings/gpu"));
        assertEquals("tokens", WorkspaceSettingsActivity.tabOf("#/settings/agentAccess"));
        assertEquals("personalAgents", WorkspaceSettingsActivity.tabOf("#/settings/assistant"));
        assertEquals("", WorkspaceSettingsActivity.viewOf("#/settings/assistant"));
        assertEquals("personalAgents", WorkspaceSettingsActivity.tabOf("#/settings/personalAgents"));
        assertEquals("resources", WorkspaceSettingsActivity.tabOf("#/settings/personalResources"));
        assertEquals("mine", WorkspaceSettingsActivity.viewOf("#/settings/personalResources"));
        assertEquals("input", WorkspaceSettingsActivity.tabOf("#/settings/shortcuts"));
        assertEquals(
                "projectModelAccounts",
                WorkspaceSettingsActivity.tabOf("#/settings/projectModelAccounts"));
        assertEquals("common", WorkspaceSettingsActivity.tabOf("#/settings/unknown"));
    }
    @Test
    public void projectPickerMatchesRecentActorsAcrossEquivalentServerTimeZones() {
        assertTrue(ProjectPicker.recentActor("2026-12-01T16:00:00+00:00", "2026-12-02T00:00:00+08:00"));
        assertTrue(ProjectPicker.recentActor("2026-12-01T15:59:00Z", "2026-12-01T16:00:00Z"));
        assertFalse(ProjectPicker.recentActor("2026-12-01T15:58:59Z", "2026-12-01T16:00:00Z"));
        assertFalse(ProjectPicker.recentActor("invalid", "2026-12-01T16:00:00Z"));
    }
}
