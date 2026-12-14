/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.platform.Accounts;

import org.junit.Test;

import java.util.Arrays;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/** JVM unit tests for T-0273 {@link UiModeStore} scope normalization, tab isolation, and project filter resolution. */
public class UiModeStoreTest {

    @Test
    public void scopePrefixNormalizesUrlAndUserConsistently() {
        String a = UiModeStore.scopePrefix("https://ark.example.com", "Alice");
        String b = UiModeStore.scopePrefix("https://ARK.EXAMPLE.COM/", "  alice  ");
        String c = UiModeStore.scopePrefix("https://ark.example.com///", "ALICE");
        assertFalse(a.isEmpty());
        assertEquals(a, b);
        assertEquals(a, c);

        // Different server or user produces distinct scopes
        assertNotEquals(a, UiModeStore.scopePrefix("https://ark.example.com", "bob"));
        assertNotEquals(a, UiModeStore.scopePrefix("https://other.example.com", "alice"));
        assertEquals("", UiModeStore.scopePrefix("", ""));
        assertEquals("", UiModeStore.scopePrefix(null, null));
    }

    @Test
    public void mapTabForModeIsolatesSimpleAndFullTabsStrictly() {
        // Simple Mode always maps into [0..3]
        assertEquals(ShellActivity.SIMPLE_TAB_FEED, UiModeStore.mapTabForMode(ShellActivity.TAB_HOME, true));
        assertEquals(ShellActivity.SIMPLE_TAB_MAP, UiModeStore.mapTabForMode(ShellActivity.TAB_TASKS, true));
        assertEquals(ShellActivity.SIMPLE_TAB_MAP, UiModeStore.mapTabForMode(ShellActivity.SIMPLE_TAB_MAP, true));
        assertEquals(ShellActivity.SIMPLE_TAB_SESSIONS, UiModeStore.mapTabForMode(ShellActivity.TAB_RUNS, true));
        assertEquals(ShellActivity.SIMPLE_TAB_ME, UiModeStore.mapTabForMode(ShellActivity.TAB_GPU, true));
        assertEquals(ShellActivity.SIMPLE_TAB_ME, UiModeStore.mapTabForMode(ShellActivity.TAB_MORE, true));
        assertEquals(ShellActivity.SIMPLE_TAB_FEED, UiModeStore.mapTabForMode(-1, true));
        assertEquals(ShellActivity.SIMPLE_TAB_FEED, UiModeStore.mapTabForMode(99, true));

        // Full Mode preserves all 5 workstation tabs [0..4]
        assertEquals(ShellActivity.TAB_HOME, UiModeStore.mapTabForMode(ShellActivity.TAB_HOME, false));
        assertEquals(ShellActivity.TAB_TASKS, UiModeStore.mapTabForMode(ShellActivity.TAB_TASKS, false));
        assertEquals(ShellActivity.TAB_RUNS, UiModeStore.mapTabForMode(ShellActivity.TAB_RUNS, false));
        assertEquals(ShellActivity.TAB_GPU, UiModeStore.mapTabForMode(ShellActivity.TAB_GPU, false));
        assertEquals(ShellActivity.TAB_MORE, UiModeStore.mapTabForMode(ShellActivity.TAB_MORE, false));
        assertEquals(ShellActivity.TAB_HOME, UiModeStore.mapTabForMode(-5, false));
        assertEquals(ShellActivity.TAB_HOME, UiModeStore.mapTabForMode(42, false));
    }

    @Test
    public void resolveVisibleProjectIdsShowsAllWhenEmptyOrNull() {
        List<SimpleFeedModel.ProjectOption> projects = Arrays.asList(
                new SimpleFeedModel.ProjectOption("p1", "Alpha", 3, 1),
                new SimpleFeedModel.ProjectOption("p2", "Beta", 2, 0)
        );
        assertTrue(UiModeStore.resolveVisibleProjectIds(projects, null).isEmpty());
        assertTrue(UiModeStore.resolveVisibleProjectIds(projects, Collections.emptySet()).isEmpty());
        assertTrue(UiModeStore.resolveVisibleProjectIds(null, Collections.singleton("p1")).isEmpty());
        assertTrue(UiModeStore.resolveVisibleProjectIds(Collections.emptyList(), Collections.singleton("p1")).isEmpty());
    }

    @Test
    public void resolveVisibleProjectIdsFiltersPartialHiddenProjects() {
        List<SimpleFeedModel.ProjectOption> projects = Arrays.asList(
                new SimpleFeedModel.ProjectOption("p1", "Alpha", 3, 1),
                new SimpleFeedModel.ProjectOption("p2", "Beta", 2, 0),
                new SimpleFeedModel.ProjectOption("p3", "Gamma", 1, 0)
        );
        Set<String> hiddenOne = Collections.singleton("p2");
        assertEquals(new LinkedHashSet<>(Arrays.asList("p1", "p3")),
                UiModeStore.resolveVisibleProjectIds(projects, hiddenOne));

        Set<String> hiddenTwoWithStale = new LinkedHashSet<>(Arrays.asList("p1", "p3", "stale_99"));
        assertEquals(Collections.singleton("p2"),
                UiModeStore.resolveVisibleProjectIds(projects, hiddenTwoWithStale));
    }

    @Test
    public void resolveVisibleProjectIdsReturnsSentinelWhenAllHidden() {
        List<SimpleFeedModel.ProjectOption> projects = Arrays.asList(
                new SimpleFeedModel.ProjectOption("p1", "Alpha", 3, 1),
                new SimpleFeedModel.ProjectOption("p2", "Beta", 2, 0)
        );
        Set<String> hiddenAll = new LinkedHashSet<>(Arrays.asList("p1", "p2"));
        Set<String> resolved = UiModeStore.resolveVisibleProjectIds(projects, hiddenAll);
        assertEquals(Collections.singleton(UiModeStore.HIDDEN_SENTINEL_NONE), resolved);

        // Verify SimpleFeedModel.filterItems returns 0 items instead of falling back to "all"
        SimpleFeedModel.FeedItem item1 = new SimpleFeedModel.FeedItem(
                "T-1", SimpleFeedModel.TargetKind.UNIT, "T-1", "", "",
                "p1", "Alpha", "Task 1", "", "", "",
                SimpleFeedModel.KIND_ACCEPTANCE, "review", "task", "review", true,
                Collections.emptyList(), "agent", "2026-12-04T00:00:00Z", 0, 1, null, null);
        SimpleFeedModel.FeedItem item2 = new SimpleFeedModel.FeedItem(
                "T-2", SimpleFeedModel.TargetKind.UNIT, "T-2", "", "",
                "p2", "Beta", "Task 2", "", "", "",
                SimpleFeedModel.KIND_DECISION, "decision", "decision", "open", false,
                Collections.emptyList(), "agent", "2026-12-04T00:00:00Z", 0, 1, null, null);
        List<SimpleFeedModel.FeedItem> items = Arrays.asList(item1, item2);

        assertTrue(SimpleFeedModel.filterItems(items, resolved, SimpleFeedModel.FILTER_ALL, "").isEmpty());
        assertEquals(2, SimpleFeedModel.filterItems(items, Collections.emptySet(), SimpleFeedModel.FILTER_ALL, "").size());
        assertEquals(1, SimpleFeedModel.filterItems(
                items,
                UiModeStore.resolveVisibleProjectIds(projects, Collections.singleton("p1")),
                SimpleFeedModel.FILTER_ALL, "").size());
    }

    @Test
    public void resolveVisibleProjectIdsIgnoresStaleHiddenIds() {
        List<SimpleFeedModel.ProjectOption> projects = Arrays.asList(
                new SimpleFeedModel.ProjectOption("p1", "Alpha", 3, 1),
                new SimpleFeedModel.ProjectOption("p2", "Beta", 2, 0)
        );
        Set<String> stale = new LinkedHashSet<>(Arrays.asList("deleted_proj", "other_proj"));
        assertTrue(UiModeStore.resolveVisibleProjectIds(projects, stale).isEmpty());
    }

    @Test
    public void fontScalePresetsAreMonotonicAndDefaultToOne() {
        assertEquals(0.86f, UiModeStore.fontScaleForLevel(UiModeStore.FONT_SIZE_COMPACT), 0.001f);
        assertEquals(0.93f, UiModeStore.fontScaleForLevel(UiModeStore.FONT_SIZE_SMALL), 0.001f);
        assertEquals(1.00f, UiModeStore.fontScaleForLevel(UiModeStore.FONT_SIZE_NORMAL), 0.001f);
        assertEquals(1.10f, UiModeStore.fontScaleForLevel(UiModeStore.FONT_SIZE_LARGE), 0.001f);
        assertEquals(1.00f, UiModeStore.fontScaleForLevel(99), 0.001f);
    }

    @Test
    public void freshInstallDefaultsToNativeSimpleExperienceMode() {
        // Fresh installs (missing / empty / unknown persisted preferences) must land in Default mode (native simple).
        assertEquals(Accounts.MODE_NATIVE, Accounts.normalizeAppMode(null));
        assertEquals(Accounts.MODE_NATIVE, Accounts.normalizeAppMode(""));
        assertEquals(Accounts.MODE_NATIVE, Accounts.normalizeAppMode("unknown"));
        assertEquals(Accounts.MODE_NATIVE, Accounts.normalizeAppMode(Accounts.MODE_NATIVE));

        assertEquals(UiModeStore.MODE_SIMPLE, UiModeStore.normalizeUiMode(null));
        assertEquals(UiModeStore.MODE_SIMPLE, UiModeStore.normalizeUiMode(""));
        assertEquals(UiModeStore.MODE_SIMPLE, UiModeStore.normalizeUiMode("unknown"));
        assertEquals(UiModeStore.MODE_SIMPLE, UiModeStore.normalizeUiMode(UiModeStore.MODE_SIMPLE));

        assertEquals(UiModeStore.EXPERIENCE_DEFAULT, UiModeStore.resolveExperienceMode(null, null));
        assertEquals(UiModeStore.EXPERIENCE_DEFAULT, UiModeStore.resolveExperienceMode("", ""));
        assertEquals(UiModeStore.EXPERIENCE_DEFAULT,
                UiModeStore.resolveExperienceMode(Accounts.MODE_NATIVE, null));
        assertEquals(UiModeStore.EXPERIENCE_DEFAULT,
                UiModeStore.resolveExperienceMode(Accounts.MODE_NATIVE, UiModeStore.MODE_SIMPLE));

        // Null-context fallbacks align with fresh-install defaults.
        assertEquals(UiModeStore.MODE_SIMPLE, UiModeStore.getUiMode(null, null));
        assertTrue(UiModeStore.isSimpleMode(null, null));
        assertEquals(UiModeStore.EXPERIENCE_DEFAULT, UiModeStore.getExperienceMode(null, null));
    }

    @Test
    public void existingWebAndFullPreferencesArePreservedOnUpgrade() {
        // Existing devices that explicitly persisted "web" stay in Web mode.
        assertEquals(Accounts.MODE_WEB, Accounts.normalizeAppMode(Accounts.MODE_WEB));
        assertEquals(UiModeStore.EXPERIENCE_WEB,
                UiModeStore.resolveExperienceMode(Accounts.MODE_WEB, null));
        assertEquals(UiModeStore.EXPERIENCE_WEB,
                UiModeStore.resolveExperienceMode(Accounts.MODE_WEB, UiModeStore.MODE_SIMPLE));
        assertEquals(UiModeStore.EXPERIENCE_WEB,
                UiModeStore.resolveExperienceMode(Accounts.MODE_WEB, UiModeStore.MODE_FULL));

        // Existing devices that explicitly persisted "full" (native advanced) stay in Advanced mode.
        assertEquals(UiModeStore.MODE_FULL, UiModeStore.normalizeUiMode(UiModeStore.MODE_FULL));
        assertEquals(UiModeStore.EXPERIENCE_ADVANCED,
                UiModeStore.resolveExperienceMode(Accounts.MODE_NATIVE, UiModeStore.MODE_FULL));
        assertEquals(UiModeStore.EXPERIENCE_ADVANCED,
                UiModeStore.resolveExperienceMode(null, UiModeStore.MODE_FULL));
    }

    @Test
    public void defaultAllProjectsScopeIsUnifiedAcrossSimpleMode() {
        // Fresh Simple Mode sessions default to All Projects across Feed, Messages and Me Board.
        assertTrue(UiModeStore.isAllProjectsScope(null, null));
        assertTrue(UiModeStore.isBoardAllProjects(null, null));
    }
}
