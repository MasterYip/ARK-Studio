/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import org.json.JSONObject;
import org.junit.After;
import org.junit.Test;

import java.util.Map;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotEquals;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

/** Unit tests for {@link ArkTheme} WCAG contrast guardrails and {@code /api/me} semantic palette sync (T-0285). */
public class ArkThemeTest {

    @After
    public void tearDown() {
        ArkTheme.reset();
    }

    @Test
    public void defaultLightAndDarkTokensMeetWcagAa() throws Exception {
        JSONObject light = new JSONObject()
                .put("surface", "#ffffff")
                .put("unread", "#bc5100")
                .put("warning", "#b45309")
                .put("danger", "#dc2626")
                .put("success", "#15803d")
                .put("running", "#0369a1")
                .put("accent", "#2563eb")
                .put("comment", "#7c3aed")
                .put("assigned", "#0f766e");
        Map<String, ArkTheme.ResolvedRole> lightRoles = ArkTheme.buildRoleMap(light, false, false);
        assertEquals(8, lightRoles.size());
        for (Map.Entry<String, ArkTheme.ResolvedRole> e : lightRoles.entrySet()) {
            ArkTheme.ResolvedRole r = e.getValue();
            assertTrue("light base contrast failed for " + e.getKey(),
                    ArkTheme.contrastRatio(r.base, ArkTheme.LIGHT_SURFACE) >= ArkTheme.WCAG_AA);
            assertTrue("light solid/on contrast failed for " + e.getKey(),
                    ArkTheme.contrastRatio(r.on, r.solid) >= ArkTheme.WCAG_AA);
        }

        JSONObject dark = new JSONObject()
                .put("surface", "#1d2532")
                .put("unread", "#fb923c")
                .put("warning", "#f59e0b")
                .put("danger", "#f87171")
                .put("success", "#34d399")
                .put("running", "#38bdf8")
                .put("accent", "#60a5fa")
                .put("comment", "#a78bfa")
                .put("assigned", "#2dd4bf");
        Map<String, ArkTheme.ResolvedRole> darkRoles = ArkTheme.buildRoleMap(dark, true, false);
        assertEquals(8, darkRoles.size());
        for (Map.Entry<String, ArkTheme.ResolvedRole> e : darkRoles.entrySet()) {
            ArkTheme.ResolvedRole r = e.getValue();
            assertTrue("dark base contrast failed for " + e.getKey(),
                    ArkTheme.contrastRatio(r.base, ArkTheme.DARK_SURFACE) >= ArkTheme.WCAG_AA);
            assertTrue("dark solid/on contrast failed for " + e.getKey(),
                    ArkTheme.contrastRatio(r.on, r.solid) >= ArkTheme.WCAG_AA);
        }
    }

    @Test
    public void lowContrastUserHexIsAutoAdjustedToWcagAaAndHighContrastAaa() throws Exception {
        // Pale yellow #fef08a on white surface fails WCAG AA unless darkened by ArkTheme guardrail.
        ArkTheme.ResolvedRole lightRole = ArkTheme.deriveRole(
                0xFFFEF08A, ArkTheme.LIGHT_SURFACE, false, ArkTheme.WCAG_AA, true);
        assertTrue(ArkTheme.contrastRatio(lightRole.base, ArkTheme.LIGHT_SURFACE) >= ArkTheme.WCAG_AA);
        assertTrue(ArkTheme.contrastRatio(lightRole.on, lightRole.solid) >= ArkTheme.WCAG_AA);

        // High-contrast mode raises contrast bar to >= 7.0:1.
        ArkTheme.ResolvedRole hcRole = ArkTheme.deriveRole(
                0xFFFB923C, ArkTheme.DARK_SURFACE, true, ArkTheme.WCAG_AAA, true);
        assertTrue(ArkTheme.contrastRatio(hcRole.base, ArkTheme.DARK_SURFACE) >= ArkTheme.WCAG_AAA);
        assertTrue(ArkTheme.contrastRatio(hcRole.on, hcRole.solid) >= ArkTheme.WCAG_AAA);
    }

    @Test
    public void applyFromMeRespectsEnabledFlagAndSunsetUnreadDistinction() throws Exception {
        JSONObject palette = new JSONObject()
                .put("enabled", true)
                .put("light", new JSONObject()
                        .put("accent", "#c2410c")
                        .put("unread", "#be123c")
                        .put("running", "#0369a1"))
                .put("dark", new JSONObject()
                        .put("accent", "#f97316")
                        .put("unread", "#fb7185")
                        .put("running", "#38bdf8"));
        JSONObject me = new JSONObject().put("profile", new JSONObject()
                .put("prefs", new JSONObject()
                        .put("appearance", new JSONObject().put("palette", palette))));

        ArkTheme.applyFromMe(me);
        ArkTheme.ResolvedRole unreadLight = ArkTheme.overrideFor(null, ArkTheme.ROLE_UNREAD);
        ArkTheme.ResolvedRole accentLight = ArkTheme.overrideFor(null, ArkTheme.ROLE_INFO);
        assertNotNull(unreadLight);
        assertNotNull(accentLight);
        assertNotEquals("sunset-light unread must stay distinct from orange accent",
                unreadLight.solid, accentLight.solid);

        // Disabling palette clears runtime overrides cleanly.
        palette.put("enabled", false);
        ArkTheme.applyFromMe(me);
        assertNull(ArkTheme.overrideFor(null, ArkTheme.ROLE_UNREAD));
    }

    @Test
    public void warmOrangeUnreadTokensMeetWcagAcrossAllModes() {
        // Light base (#bc5100) on white & solid (#c25400) with white ink >= 4.5:1
        assertTrue(ArkTheme.contrastRatio(0xFFBC5100, ArkTheme.LIGHT_SURFACE) >= ArkTheme.WCAG_AA);
        assertTrue(ArkTheme.contrastRatio(0xFFFFFFFF, 0xFFC25400) >= ArkTheme.WCAG_AA);
        // Dark base (#fb923c) on dark surface & solid (#c25400) with white ink >= 4.5:1
        assertTrue(ArkTheme.contrastRatio(0xFFFB923C, ArkTheme.DARK_SURFACE) >= ArkTheme.WCAG_AA);
        // Dark-Soft (#df8c4e on dark surface & #b5520a with white ink) >= 4.5:1
        assertTrue(ArkTheme.contrastRatio(0xFFDF8C4E, ArkTheme.DARK_SURFACE) >= ArkTheme.WCAG_AA);
        assertTrue(ArkTheme.contrastRatio(0xFFFFFFFF, 0xFFB5520A) >= ArkTheme.WCAG_AA);
        // High-Contrast Light (#8c3f00 on white) >= 7.0:1 (AAA)
        assertTrue(ArkTheme.contrastRatio(0xFF8C3F00, ArkTheme.LIGHT_SURFACE) >= ArkTheme.WCAG_AAA);
        assertTrue(ArkTheme.contrastRatio(0xFFFFFFFF, 0xFF8C3F00) >= ArkTheme.WCAG_AAA);
    }
}
