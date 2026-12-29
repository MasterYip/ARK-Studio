/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import com.masteryip.arkstudio.model.RecentImagePolicy;

import org.junit.Test;

public class AssistantRecentImagePreviewTest {
    @Test
    public void imagePreviewAppearsOnceForNewCandidate() {
        RecentImagePolicy.Candidate candidate = new RecentImagePolicy.Candidate(
                "clip:content://img/1:100", "content://img/1", 100L, true);
        assertTrue(RecentImagePolicy.shouldShow(candidate, "", "", true));
        assertFalse(RecentImagePolicy.shouldShow(candidate, "", candidate.key, true));
        assertFalse(RecentImagePolicy.shouldShow(candidate, candidate.key, "", true));
        assertFalse(RecentImagePolicy.shouldShow(null, "", "", true));
    }

    @Test
    public void recentImagePreviewSuppressesJumpButtonOnlyWhileVisible() {
        assertTrue(RecentImagePolicy.shouldSuppressJumpButton(true));
        assertFalse(RecentImagePolicy.shouldSuppressJumpButton(false));
    }
}
