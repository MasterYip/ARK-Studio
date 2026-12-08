/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertTrue;

public class AppLanguageTest {
    @Test
    public void normalizesSupportedModesAndFollowSystemFallback() {
        assertEquals(AppLanguage.MODE_SYSTEM, AppLanguage.normalize(null));
        assertEquals(AppLanguage.MODE_SYSTEM, AppLanguage.normalize(""));
        assertEquals(AppLanguage.MODE_SYSTEM, AppLanguage.normalize("system"));
        assertEquals(AppLanguage.MODE_ZH, AppLanguage.normalize("zh"));
        assertEquals(AppLanguage.MODE_ZH, AppLanguage.normalize("zh-CN"));
        assertEquals(AppLanguage.MODE_EN, AppLanguage.normalize("en"));
        assertEquals(AppLanguage.MODE_EN, AppLanguage.normalize("en-US"));
    }

    @Test
    public void mapsPickerIndicesAndLocaleListsCleanly() {
        assertEquals(0, AppLanguage.checkedIndex(AppLanguage.MODE_SYSTEM));
        assertEquals(1, AppLanguage.checkedIndex(AppLanguage.MODE_ZH));
        assertEquals(2, AppLanguage.checkedIndex(AppLanguage.MODE_EN));
        assertEquals(AppLanguage.MODE_SYSTEM, AppLanguage.modeForIndex(0));
        assertEquals(AppLanguage.MODE_ZH, AppLanguage.modeForIndex(1));
        assertEquals(AppLanguage.MODE_EN, AppLanguage.modeForIndex(2));
        assertTrue(AppLanguage.toLocaleList(AppLanguage.MODE_SYSTEM).isEmpty());
        assertEquals("zh", AppLanguage.toLocaleList(AppLanguage.MODE_ZH).toLanguageTags());
        assertEquals("en", AppLanguage.toLocaleList(AppLanguage.MODE_EN).toLanguageTags());
    }
}
