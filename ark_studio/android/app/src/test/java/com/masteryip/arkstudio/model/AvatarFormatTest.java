/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

import org.junit.Test;

/** JVM unit tests for T-0385 {@link AvatarFormat} (Desktop-aligned Agent labels & avatars). */
public class AvatarFormatTest {

    @Test
    public void isAgentAuthorDistinguishesAgentsFromHumansAccurately() {
        assertTrue(AvatarFormat.isAgentAuthor("agent:MasterYip", "agent", "agent_reply", "", ""));
        assertTrue(AvatarFormat.isAgentAuthor("agent:MasterYip#s_20261130114140658bb8", "", "", "", ""));
        assertTrue(AvatarFormat.isAgentAuthor("", "", "agent_reply", "MasterYip", ""));
        assertTrue(AvatarFormat.isAgentAuthor("", "", "", "MasterYip/ARK_Android_A…", ""));
        assertTrue(AvatarFormat.isAgentAuthor("", "", "", "Antigravity", ""));
        assertTrue(AvatarFormat.isAgentAuthor("", "", "", "", "s_20261130114140658bb8"));

        assertFalse(AvatarFormat.isAgentAuthor("MasterYip", "user", "comment", "MasterYip", ""));
        assertFalse(AvatarFormat.isAgentAuthor("human:MasterYip", "", "comment", "MasterYip", ""));
        assertFalse(AvatarFormat.isAgentAuthor("MasterYip", "human", "", "MasterYip", "s_20261130114140658bb8"));
    }

    @Test
    public void shortSessionIdAndFormatAgentLabelMirrorDesktopFormat() {
        assertEquals("s_…658bb8", AvatarFormat.shortSessionId("s_20261130114140658bb8"));
        assertEquals("…abcdef", AvatarFormat.shortSessionId("sess_2026_abcdef"));
        assertEquals("short_id", AvatarFormat.shortSessionId("short_id"));
        assertEquals("", AvatarFormat.shortSessionId(""));

        assertEquals("MasterYip/ARK_Android_A…",
                AvatarFormat.formatAgentLabel("agent:MasterYip", "MasterYip/ARK_Android_A…", "s_20261130114140658bb8"));
        assertEquals("MasterYip/s_…658bb8",
                AvatarFormat.formatAgentLabel("agent:MasterYip", "", "s_20261130114140658bb8"));
        assertEquals("MasterYip/Agent",
                AvatarFormat.formatAgentLabel("agent:MasterYip", "", ""));
        assertEquals("MasterYip/s_…658bb8",
                AvatarFormat.formatAgentLabel("agent:MasterYip", "MasterYip", "s_20261130114140658bb8"));
        assertEquals("Agent/s_…658bb8",
                AvatarFormat.formatAgentLabel("agent:api", "", "s_20261130114140658bb8"));
        assertEquals("Antigravity",
                AvatarFormat.formatAgentLabel("Antigravity", "", ""));
    }

    @Test
    public void agentAvatarLetterHumanUsernameAndColorIndexAreStable() {
        assertEquals("A", AvatarFormat.agentAvatarLetter("MasterYip/ARK_Android_A…"));
        assertEquals("W", AvatarFormat.agentAvatarLetter("MasterYip/WM-HOI"));
        assertEquals("6", AvatarFormat.agentAvatarLetter("MasterYip/s_…658bb8"));
        assertEquals("A", AvatarFormat.agentAvatarLetter(""));

        assertEquals("MasterYip", AvatarFormat.humanUsername("human:MasterYip", "MasterYip"));
        assertEquals("MasterYip", AvatarFormat.humanUsername("human:ui", "MasterYip"));
        assertEquals("", AvatarFormat.humanUsername("agent:MasterYip/WM-HOI", "MasterYip/WM-HOI"));

        int idx1 = AvatarFormat.agentColorIndex("MasterYip/ARK_Android_A…", 6);
        int idx2 = AvatarFormat.agentColorIndex("MasterYip/ARK_Android_A…", 6);
        assertEquals(idx1, idx2);
        assertTrue(idx1 >= 0 && idx1 < 6);
        assertEquals(0, AvatarFormat.agentColorIndex("MasterYip/WM-HOI", 0));
    }
}
