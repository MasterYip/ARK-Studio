/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

import java.util.List;

public class UpdatePromptPolicyTest {
    private static UpdateModel.Entry sampleEntry(String pkg, long code, String release) {
        UpdateModel.Entry e = new UpdateModel.Entry();
        e.packageName = pkg;
        e.url = "https://github.com/MasterYip/ARK-Studio/releases/download/v2.2.1/ARK-Studio-2.2.1-android.apk";
        e.source = "github";
        e.versionCode = code;
        e.releaseVersion = release;
        return e;
    }

    @Test
    public void autoCheckDueRespectsToggleAndInterval() {
        long h12 = UpdatePromptPolicy.DEFAULT_CHECK_INTERVAL_MS;
        long now = 1_700_000_000_000L;
        assertFalse(UpdatePromptPolicy.isAutoCheckDue(false, 0L, now, h12));
        assertTrue(UpdatePromptPolicy.isAutoCheckDue(true, 0L, now, h12));
        assertFalse(UpdatePromptPolicy.isAutoCheckDue(true, now - h12 + 1000L, now, h12));
        assertTrue(UpdatePromptPolicy.isAutoCheckDue(true, now - h12, now, h12));
        // Clock skew backward should not trigger an endless loop.
        assertFalse(UpdatePromptPolicy.isAutoCheckDue(true, now + 60_000L, now, h12));
    }

    @Test
    public void promptGatingRespectsSnoozeAndSkip() {
        long now = 1_700_000_000_000L;
        UpdateModel.Entry v55 = sampleEntry("com.masteryip.arkstudio", 55, "v2.2.1");
        String key55 = UpdateModel.versionKey(v55);
        assertEquals("code:55", key55);

        assertTrue(UpdatePromptPolicy.shouldShowPrompt(v55, UpdateModel.NEWER, "", 0L, now));
        assertFalse(UpdatePromptPolicy.shouldShowPrompt(v55, UpdateModel.CURRENT, "", 0L, now));
        assertFalse(UpdatePromptPolicy.shouldShowPrompt(v55, UpdateModel.UNKNOWN, "", 0L, now));
        // Ignored this exact version -> stays hidden until next version.
        assertFalse(UpdatePromptPolicy.shouldShowPrompt(v55, UpdateModel.NEWER, key55, 0L, now));
        UpdateModel.Entry v56 = sampleEntry("com.masteryip.arkstudio", 56, "v2.2.2");
        assertTrue(UpdatePromptPolicy.shouldShowPrompt(v56, UpdateModel.NEWER, key55, 0L, now));
        // Snoozed for 24h -> hidden before deadline, visible at/after deadline.
        assertFalse(UpdatePromptPolicy.shouldShowPrompt(v55, UpdateModel.NEWER, "", now + 3600_000L, now));
        assertTrue(UpdatePromptPolicy.shouldShowPrompt(v55, UpdateModel.NEWER, "", now, now));
    }

    @Test
    public void previewChannelSelfInstallPolicyMatchesPlanA() {
        UpdateModel.Entry githubRelease = sampleEntry("", -1, "v2.2.1");
        UpdateModel.Entry releaseManifest = sampleEntry("com.masteryip.arkstudio", 60, "v2.2.1");
        UpdateModel.Entry previewManifest = sampleEntry("com.masteryip.arkstudio.preview", 60, "v2.2.1-preview");

        // Release app installs both GitHub assets (verified post-download) and matching manifest entries.
        assertTrue(UpdatePromptPolicy.canSelfInstallInPlace("com.masteryip.arkstudio", githubRelease, false));
        assertTrue(UpdatePromptPolicy.canSelfInstallInPlace("com.masteryip.arkstudio", releaseManifest, false));
        assertFalse(UpdatePromptPolicy.canSelfInstallInPlace("com.masteryip.arkstudio", previewManifest, false));

        // Preview app directs cross-channel GitHub/release builds to the release page,
        // while allowing in-place install if a matching .preview manifest entry is published.
        assertFalse(UpdatePromptPolicy.canSelfInstallInPlace("com.masteryip.arkstudio.preview", githubRelease, true));
        assertFalse(UpdatePromptPolicy.canSelfInstallInPlace("com.masteryip.arkstudio.preview", releaseManifest, true));
        assertTrue(UpdatePromptPolicy.canSelfInstallInPlace("com.masteryip.arkstudio.preview", previewManifest, true));
    }

    @Test
    public void extractsCleanReleaseHighlightsFromMarkdown() {
        String md = "## What's Changed\n"
                + "<!-- hidden -->\n"
                + "- **Auto-update**: Added startup check and [in-app sheet](https://example.com) with `SHA-256` verification.\n"
                + "* Redesigned **About & Updates** page in ARK style with affiliations.\n"
                + "```bash\n"
                + "- not a bullet inside code block\n"
                + "```\n"
                + "- [x] Fixed Huawei badge sync on HarmonyOS\n"
                + "- Full Changelog: https://github.com/MasterYip/ARK-Studio/compare/v2.1.14...v2.1.15\n";
        List<String> items = UpdatePromptPolicy.extractReleaseHighlights(md, 5);
        assertEquals(3, items.size());
        assertEquals("Auto-update: Added startup check and in-app sheet with SHA-256 verification.", items.get(0));
        assertEquals("Redesigned About & Updates page in ARK style with affiliations.", items.get(1));
        assertEquals("Fixed Huawei badge sync on HarmonyOS", items.get(2));
    }

    @Test
    public void formatsBytesSpeedAndReleaseUrl() {
        assertEquals("", UpdatePromptPolicy.formatBytes(-1));
        assertEquals("512 B", UpdatePromptPolicy.formatBytes(512));
        assertEquals("12 KB", UpdatePromptPolicy.formatBytes(12 * 1024));
        assertEquals("18.5 MB", UpdatePromptPolicy.formatBytes((long) (18.5 * 1024 * 1024)));
        assertEquals("3.2 MB/s", UpdatePromptPolicy.formatSpeed((long) (3.2 * 1024 * 1024)));
        assertEquals("", UpdatePromptPolicy.formatSpeed(0));

        UpdateModel.Entry e = sampleEntry("", -1, "2.2.1");
        assertEquals("https://github.com/MasterYip/ARK-Studio/releases/tag/v2.2.1",
                UpdatePromptPolicy.resolveReleaseUrl(e));
        e.releasePageUrl = "https://github.com/MasterYip/ARK-Studio/releases/tag/v2.2.1-custom";
        assertEquals("https://github.com/MasterYip/ARK-Studio/releases/tag/v2.2.1-custom",
                UpdatePromptPolicy.resolveReleaseUrl(e));
    }
}
