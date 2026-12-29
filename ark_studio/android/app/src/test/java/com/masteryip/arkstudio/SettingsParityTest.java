/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.json.JSONObject;
import org.junit.Test;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Set;

/** Verifies full tab, section, legacy-id and scope parity with web/js/settings-tabs.js. */
public class SettingsParityTest {
    private static final String[] WEB_TABS = {
        "common",
        "profile",
        "personalAgents",
        "display",
        "graphs",
        "notifications",
        "input",
        "plugins",
        "projects",
        "tokens",
        "mobile",
        "lines",
        "schedules",
        "agents",
        "data",
        "trash",
        "members",
        "resources",
        "admin",
        "storage",
        "health",
        "providers",
        "gpu",
        "remoteAccess",
        "app",
        "browser",
        "about"
    };

    private static final String[] WEB_SECTIONS = {
        "common",
        "profile",
        "account",
        "environment",
        "personalAgents",
        "sessionDefaults",
        "localWorker",
        "assistant",
        "autoApproval",
        "personalAgentRules",
        "display",
        "uiTheme",
        "homeFilter",
        "graph",
        "notifications",
        "othersReviews",
        "shortcuts",
        "guidance",
        "experimental",
        "plugins",
        "myProjects",
        "agentAccess",
        "mobile",
        "lines",
        "markers",
        "schedules",
        "projectAgents",
        "projectModelAccounts",
        "agentRules",
        "projectAssistant",
        "projectAutoApprovalPolicy",
        "skills",
        "worktrees",
        "data",
        "sessionUploads",
        "blackbox",
        "archiveProject",
        "deleteProject",
        "trash",
        "members",
        "setupResources",
        "personalResources",
        "admin",
        "inviteSignup",
        "projectStorage",
        "allProjects",
        "health",
        "serverEnv",
        "serverTerminal",
        "globalAssistant",
        "providers",
        "gpu",
        "remoteAccess",
        "tunnel",
        "app",
        "notifyPermission",
        "cache",
        "remote",
        "about"
    };

    private static final String[] WEB_LEGACY_IDS = {
        "access",
        "setup",
        "overview",
        "personalAI",
        "serverAssistant",
        "browserTheme",
        "appearance",
        "appearanceOverride",
        "graphOverride",
        "myOverrides",
        "advanced"
    };

    @Test
    public void everyWebTabResolvesToItselfAndNeverToStub() {
        for (String id : WEB_TABS) {
            String resolvedPath = WorkspaceSettingsActivity.tabOf("#/settings/" + id);
            String resolvedQuery = WorkspaceSettingsActivity.tabOf("#/settings?settings=" + id);
            assertEquals("Tab path mismatch for " + id, id, resolvedPath);
            assertEquals("Tab query mismatch for " + id, id, resolvedQuery);
            assertNotEquals("restricted", resolvedPath);
            assertNotEquals("desktop", resolvedPath);
        }
    }

    @Test
    public void everyWebSectionResolvesToRealPageNeverStub() {
        Set<String> validPages = new HashSet<>(Arrays.asList(WorkspaceSettingsActivity.PAGES));
        for (String section : WEB_SECTIONS) {
            String resolved = WorkspaceSettingsActivity.tabOf("#/settings/" + section);
            assertTrue("Unknown page for section " + section + ": " + resolved, validPages.contains(resolved));
            assertNotEquals("Section " + section + " fell back to restricted", "restricted", resolved);
            assertNotEquals("Section " + section + " fell back to desktop", "desktop", resolved);
            if (!"common".equals(section)) {
                assertNotEquals("Section " + section + " fell back to common", "common", resolved);
            }
        }
    }

    @Test
    public void everyLegacyIdResolvesLikeWebSettingsTabs() {
        assertEquals("mobile", WorkspaceSettingsActivity.tabOf("#/settings/access"));
        assertEquals("resources", WorkspaceSettingsActivity.tabOf("#/settings/setup"));
        assertEquals("common", WorkspaceSettingsActivity.tabOf("#/settings/overview"));
        assertEquals("personalAgents", WorkspaceSettingsActivity.tabOf("#/settings/personalAI"));
        assertEquals("health", WorkspaceSettingsActivity.tabOf("#/settings/serverAssistant"));
        assertEquals("display", WorkspaceSettingsActivity.tabOf("#/settings/browserTheme"));
        assertEquals("display", WorkspaceSettingsActivity.tabOf("#/settings/appearance"));
        assertEquals("display", WorkspaceSettingsActivity.tabOf("#/settings/appearanceOverride"));
        assertEquals("graphs", WorkspaceSettingsActivity.tabOf("#/settings/graphOverride"));
        assertEquals("display", WorkspaceSettingsActivity.tabOf("#/settings/myOverrides"));
        assertEquals("experimental", WorkspaceSettingsActivity.tabOf("#/settings/advanced"));

        for (String legacy : WEB_LEGACY_IDS) {
            String resolved = WorkspaceSettingsActivity.tabOf("#/settings/" + legacy);
            assertNotEquals("restricted", resolved);
            assertNotEquals("desktop", resolved);
        }
    }

    @Test
    public void personalAgentSectionsResolveToPersonalAgentsTabWithoutMineOverlap() {
        for (String id :
                new String[] {
                    "personalAgents",
                    "sessionDefaults",
                    "assistant",
                    "personalAI",
                    "personalAgentRules"
                }) {
            assertEquals("personalAgents", WorkspaceSettingsActivity.tabOf("#/settings/" + id));
            assertEquals("", WorkspaceSettingsActivity.viewOf("#/settings/" + id));
        }
        assertEquals("browser", WorkspaceSettingsActivity.tabOf("#/settings/localWorker"));
        assertEquals("remoteAccess", WorkspaceSettingsActivity.tabOf("#/settings/tunnel"));
        assertEquals("health", WorkspaceSettingsActivity.tabOf("#/settings/serverTerminal"));
        assertEquals("resources", WorkspaceSettingsActivity.tabOf("#/settings/personalResources"));
        assertEquals("mine", WorkspaceSettingsActivity.viewOf("#/settings/personalResources"));
        assertEquals("", WorkspaceSettingsActivity.viewOf("#/settings/agents"));
        assertEquals("", WorkspaceSettingsActivity.viewOf("#/settings/agentRules"));
    }

    @Test
    public void navigationExposesEveryWebScopeAndTab() {
        assertEquals(4, SettingsNavigation.PAGES.length);
        Set<String> navTabs = new HashSet<>();
        for (String[] group : SettingsNavigation.PAGES) {
            navTabs.addAll(Arrays.asList(group));
        }
        for (String tab : WEB_TABS) {
            if ("common".equals(tab) || "about".equals(tab)) continue;
            assertTrue("Navigation missing web tab: " + tab, navTabs.contains(tab));
        }
        assertEquals(0, SettingsNavigation.scopeIndexOf("profile"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("personalAgents"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("assistant"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("autoApproval"));
        assertEquals("personalAgents", SettingsNavigation.primaryTabForNav("autoApproval"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("sessionDefaults"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("personalAgentRules"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("input"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("tokens"));
        assertEquals(0, SettingsNavigation.scopeIndexOf("homeFilter"));
        assertEquals(1, SettingsNavigation.scopeIndexOf("lines"));
        assertEquals(1, SettingsNavigation.scopeIndexOf("markers"));
        assertEquals(1, SettingsNavigation.scopeIndexOf("agents"));
        assertEquals(1, SettingsNavigation.scopeIndexOf("projectAutoApprovalPolicy"));
        assertEquals("agents", SettingsNavigation.primaryTabForNav("projectAutoApprovalPolicy"));
        assertEquals(1, SettingsNavigation.scopeIndexOf("resources"));
        assertEquals(2, SettingsNavigation.scopeIndexOf("admin"));
        assertEquals(2, SettingsNavigation.scopeIndexOf("storage"));
        assertEquals(2, SettingsNavigation.scopeIndexOf("serverTerminal"));
        assertEquals(2, SettingsNavigation.scopeIndexOf("providers"));
        assertEquals(2, SettingsNavigation.scopeIndexOf("remoteAccess"));
        assertEquals(2, SettingsNavigation.scopeIndexOf("tunnel"));
        assertEquals(3, SettingsNavigation.scopeIndexOf("app"));
        assertEquals(3, SettingsNavigation.scopeIndexOf("browser"));
        assertEquals(3, SettingsNavigation.scopeIndexOf("localWorker"));
        assertEquals(3, SettingsNavigation.scopeIndexOf("plugins"));
        assertEquals(3, SettingsNavigation.scopeIndexOf("notifyPermission"));
        assertEquals(-1, SettingsNavigation.scopeIndexOf("common"));
        assertEquals(-1, SettingsNavigation.scopeIndexOf("about"));
    }

    @Test
    public void appearanceAndGraphModelsNormalizeCleanly() {
        JSONObject palette = SettingsAppearanceSection.buildPaletteDraft(null);
        assertFalse(palette.optBoolean("enabled"));
        assertEquals("ark-light", palette.optJSONObject("light").optString("preset"));
        assertEquals("ark", palette.optJSONObject("dark").optString("preset"));

        JSONObject arrows = SettingsGraphSection.normalizeArrows(null);
        assertEquals("triangle", arrows.optJSONObject("style").optString("head"));
        assertEquals("target", arrows.optJSONObject("style").optString("placement"));
        assertEquals(1.0, arrows.optJSONObject("style").optDouble("size"), 0.001);
        assertFalse(arrows.optBoolean("mind_tree"));
        assertEquals("none", arrows.optJSONObject("relations").optJSONObject("relates_to").optString("placement"));

        assertEquals("512 B", SettingsUi.formatBytes(512));
        assertEquals("2.0 KB", SettingsUi.formatBytes(2048));
        assertEquals("1.5 MB", SettingsUi.formatBytes(1536 * 1024));
    }

    @Test
    public void forceNodeSizeNormalizationAndPresetsMatchWeb() throws Exception {
        // T-1007 / T-1006: built-in default aligns to high-contrast hubs preset and hubs leads preset order
        assertEquals(SettingsGraphNodeSize.PRESET_HUBS, SettingsGraphNodeSize.PRESET_IDS[0]);
        assertEquals(SettingsGraphNodeSize.PRESET_BALANCED, SettingsGraphNodeSize.PRESET_IDS[1]);
        assertEquals(SettingsGraphNodeSize.PRESET_UNIFORM, SettingsGraphNodeSize.PRESET_IDS[2]);

        JSONObject def = SettingsGraphNodeSize.normalizeForceNodeSize(null, null);
        assertEquals("degree", def.optString("node_size_metric"));
        assertEquals("linear", def.optString("node_size_scale"));
        assertEquals(4.0, def.optDouble("node_size_min"), 0.001);
        assertEquals(34.0, def.optDouble("node_size_max"), 0.001);
        assertEquals(0.90, def.optDouble("node_size_contrast"), 0.001);
        assertEquals(SettingsGraphNodeSize.PRESET_HUBS, SettingsGraphNodeSize.matchingPreset(def));

        // Personal -> project -> default override precedence remains intact
        JSONObject proj =
                new JSONObject()
                        .put("node_size_metric", "importance")
                        .put("node_size_scale", "power")
                        .put("node_size_min", 5.5)
                        .put("node_size_max", 48.0)
                        .put("node_size_contrast", 1.8);
        JSONObject mine =
                new JSONObject()
                        .put("node_size_metric", "bogus")
                        .put("node_size_min", 99.0)
                        .put("node_size_max", 4.0)
                        .put("node_size_contrast", 0.1);
        JSONObject clamped = SettingsGraphNodeSize.normalizeForceNodeSize(mine, proj);
        assertEquals("degree", clamped.optString("node_size_metric"));
        assertEquals("power", clamped.optString("node_size_scale"));
        assertEquals(16.0, clamped.optDouble("node_size_min"), 0.001);
        assertEquals(16.0, clamped.optDouble("node_size_max"), 0.001);
        assertEquals(0.5, clamped.optDouble("node_size_contrast"), 0.001);
        assertEquals("", SettingsGraphNodeSize.matchingPreset(clamped));

        JSONObject draft = new JSONObject();
        assertTrue(SettingsGraphNodeSize.applyPreset(draft, SettingsGraphNodeSize.PRESET_BALANCED));
        assertEquals("degree", draft.optString("node_size_metric"));
        assertEquals("sqrt", draft.optString("node_size_scale"));
        assertEquals(7.0, draft.optDouble("node_size_min"), 0.001);
        assertEquals(28.0, draft.optDouble("node_size_max"), 0.001);
        assertEquals(1.0, draft.optDouble("node_size_contrast"), 0.001);
        assertEquals(SettingsGraphNodeSize.PRESET_BALANCED, SettingsGraphNodeSize.matchingPreset(draft));

        assertTrue(SettingsGraphNodeSize.applyPreset(draft, SettingsGraphNodeSize.PRESET_HUBS));
        assertEquals("degree", draft.optString("node_size_metric"));
        assertEquals("linear", draft.optString("node_size_scale"));
        assertEquals(4.0, draft.optDouble("node_size_min"), 0.001);
        assertEquals(34.0, draft.optDouble("node_size_max"), 0.001);
        assertEquals(0.90, draft.optDouble("node_size_contrast"), 0.001);
        assertEquals(SettingsGraphNodeSize.PRESET_HUBS, SettingsGraphNodeSize.matchingPreset(draft));

        assertTrue(SettingsGraphNodeSize.applyPreset(draft, SettingsGraphNodeSize.PRESET_UNIFORM));
        assertEquals("uniform", draft.optString("node_size_metric"));
        assertEquals(SettingsGraphNodeSize.PRESET_UNIFORM, SettingsGraphNodeSize.matchingPreset(draft));
        assertFalse(SettingsGraphNodeSize.applyPreset(draft, "unknown"));
        assertEquals("7 px", SettingsGraphNodeSize.formatPx(7.0));
        assertEquals("7.5 px", SettingsGraphNodeSize.formatPx(7.5));
    }

    @Test
    public void tokenCurvePrefsApplyFromMeSyncsAndResetsCleanly() throws Exception {
        try {
            JSONObject savedMe =
                    new JSONObject()
                            .put(
                                    "profile",
                                    new JSONObject()
                                            .put(
                                                    "prefs",
                                                    new JSONObject()
                                                            .put(
                                                                    "token_curve",
                                                                    new JSONObject()
                                                                            .put("smoothing", 0.5)
                                                                            .put("y_scale", "log")
                                                                            .put("curve_style", "linear")
                                                                            .put("show_total", false)
                                                                            .put("max_lines", 6)
                                                                            .put("default_window", "24h"))));
            PulseWindowStore.applyFromMe(null, savedMe);
            com.masteryip.arkstudio.model.TokenCurveScale.CurvePrefs synced =
                    PulseWindowStore.curvePrefs(null);
            assertEquals(0.5, synced.smoothing, 1e-9);
            assertEquals("log", synced.yScale);
            assertEquals("linear", synced.curveStyle);
            assertFalse(synced.showTotal);
            assertEquals(6, synced.maxLines);
            assertEquals("24h", synced.defaultWindow);

            // Reset response omits prefs.token_curve -> reverts cleanly to defaults
            JSONObject resetMe =
                    new JSONObject().put("profile", new JSONObject().put("prefs", new JSONObject()));
            PulseWindowStore.applyFromMe(null, resetMe);
            com.masteryip.arkstudio.model.TokenCurveScale.CurvePrefs reset =
                    PulseWindowStore.curvePrefs(null);
            assertEquals(0.0, reset.smoothing, 1e-9);
            assertEquals("linear", reset.yScale);
            assertEquals("monotone", reset.curveStyle);
            assertTrue(reset.showTotal);
            assertEquals(8, reset.maxLines);
            assertEquals("6h", reset.defaultWindow);
        } finally {
            PulseWindowStore.setCurvePrefs(null, null, true);
        }
    }
}
