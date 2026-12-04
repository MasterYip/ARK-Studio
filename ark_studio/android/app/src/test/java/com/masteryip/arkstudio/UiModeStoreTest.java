package com.masteryip.arkstudio;

import static org.junit.Assert.*;

import org.junit.Test;

/** JVM unit tests for T-0273 {@link UiModeStore} scope normalization and strict tab isolation. */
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
        assertEquals(ShellActivity.SIMPLE_TAB_REVIEW, UiModeStore.mapTabForMode(ShellActivity.TAB_TASKS, true));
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
}
