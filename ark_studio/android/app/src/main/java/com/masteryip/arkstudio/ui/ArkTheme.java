/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;

import org.json.JSONObject;

import java.util.HashMap;
import java.util.Locale;
import java.util.Map;

/**
 * Runtime Unified Semantic Color System engine for Android (T-0285 / D-0113 / D-0114),
 * synced with {@code design/color-tokens.json} and {@code /api/me} personal palette preferences.
 *
 * <p>Uses pure integer sRGB math (zero Android framework dependency in contrast derivation) so all
 * WCAG AA/AAA guardrails are directly verified in JVM unit tests.
 */
public final class ArkTheme {
    public static final String ROLE_UNREAD = "unread";
    public static final String ROLE_WARN = "warn";
    public static final String ROLE_ERROR = "error";
    public static final String ROLE_OK = "ok";
    public static final String ROLE_RUNNING = "running";
    public static final String ROLE_INFO = "info";
    public static final String ROLE_COMMENT = "comment";
    public static final String ROLE_ASSIGNED = "assigned";

    public static final int LIGHT_SURFACE = 0xFFFFFFFF;
    public static final int DARK_SURFACE = 0xFF1D2532;
    public static final double WCAG_AA = 4.5;
    public static final double WCAG_AAA = 7.0;

    public static final class ResolvedRole {
        public final int base;
        public final int solid;
        public final int on;
        public final int bg;

        public ResolvedRole(int base, int solid, int on, int bg) {
            this.base = base;
            this.solid = solid;
            this.on = on;
            this.bg = bg;
        }
    }

    private static final class Snapshot {
        final Map<String, ResolvedRole> light;
        final Map<String, ResolvedRole> dark;
        final boolean highContrast;

        Snapshot(Map<String, ResolvedRole> light, Map<String, ResolvedRole> dark, boolean highContrast) {
            this.light = light;
            this.dark = dark;
            this.highContrast = highContrast;
        }
    }

    private static volatile Snapshot activeSnapshot;

    private ArkTheme() {}

    /** Resets runtime overrides back to static {@code R.color.ark_sem_*} resources. */
    public static void reset() {
        activeSnapshot = null;
    }

    /**
     * Ingests {@code /api/me} (or {@code profile} / {@code prefs}) JSON and computes WCAG-safe
     * runtime overrides for all customized semantic color slots ({@code unread}, {@code running},
     * {@code comment}, {@code assigned}, {@code success}, {@code warning}, {@code danger},
     * {@code accent}).
     */
    public static void applyFromMe(JSONObject meOrProfile) {
        if (meOrProfile == null) return;
        JSONObject profile = meOrProfile.has("profile") && meOrProfile.optJSONObject("profile") != null
                ? meOrProfile.optJSONObject("profile")
                : meOrProfile;
        if (profile == null) return;
        JSONObject prefs = profile.has("prefs") && profile.optJSONObject("prefs") != null
                ? profile.optJSONObject("prefs")
                : profile;
        if (prefs == null) return;

        JSONObject appearance = prefs.optJSONObject("appearance");
        JSONObject paletteRoot = appearance != null ? appearance.optJSONObject("palette") : null;
        if (paletteRoot == null) {
            paletteRoot = prefs.optJSONObject("palette");
        }
        JSONObject display = prefs.optJSONObject("display");
        boolean highContrast = (display != null && display.optBoolean("high_contrast", false))
                || prefs.optBoolean("high_contrast", false)
                || "high".equalsIgnoreCase(prefs.optString("contrast", ""));
        if (paletteRoot == null) {
            activeSnapshot = null;
            return;
        }
        if (paletteRoot.has("enabled") && !paletteRoot.optBoolean("enabled", true)) {
            activeSnapshot = null;
            return;
        }
        JSONObject lightMap = paletteRoot.optJSONObject("light");
        JSONObject darkMap = paletteRoot.optJSONObject("dark");
        if (lightMap == null && darkMap == null) {
            activeSnapshot = null;
            return;
        }
        Map<String, ResolvedRole> lightRoles = buildRoleMap(lightMap, false, highContrast);
        Map<String, ResolvedRole> darkRoles = buildRoleMap(darkMap, true, highContrast);
        if (lightRoles.isEmpty() && darkRoles.isEmpty()) {
            activeSnapshot = null;
        } else {
            activeSnapshot = new Snapshot(lightRoles, darkRoles, highContrast);
        }
    }

    /** Returns the runtime override for {@code role} in the current light/dark theme, or {@code null}. */
    public static ResolvedRole overrideFor(Context c, String role) {
        Snapshot snap = activeSnapshot;
        if (snap == null || role == null) return null;
        boolean dark = c != null && Ui.isDark(c);
        Map<String, ResolvedRole> map = dark ? snap.dark : snap.light;
        return map == null ? null : map.get(role);
    }

    /** Builds WCAG-verified resolved roles from a mode's palette JSON map (JVM unit-testable). */
    public static Map<String, ResolvedRole> buildRoleMap(
            JSONObject modePalette, boolean dark, boolean highContrast) {
        Map<String, ResolvedRole> out = new HashMap<>();
        if (modePalette == null) return out;
        int surface = parseHex(modePalette.optString("surface", ""));
        if (surface == 0) surface = dark ? DARK_SURFACE : LIGHT_SURFACE;
        double minRatio = highContrast ? WCAG_AAA : WCAG_AA;

        putRole(out, ROLE_UNREAD, modePalette.optString("unread", ""), surface, dark, minRatio, true);
        putRole(out, ROLE_WARN, modePalette.optString("warning", ""), surface, dark, minRatio, false);
        putRole(out, ROLE_ERROR, modePalette.optString("danger", ""), surface, dark, minRatio, true);
        putRole(out, ROLE_OK, modePalette.optString("success", ""), surface, dark, minRatio, false);
        putRole(out, ROLE_RUNNING, modePalette.optString("running", ""), surface, dark, minRatio, false);
        putRole(out, ROLE_INFO, modePalette.optString("accent", ""), surface, dark, minRatio, true);
        putRole(out, ROLE_COMMENT, modePalette.optString("comment", ""), surface, dark, minRatio, true);
        putRole(out, ROLE_ASSIGNED, modePalette.optString("assigned", ""), surface, dark, minRatio, false);
        return out;
    }

    private static void putRole(
            Map<String, ResolvedRole> out,
            String role,
            String rawHex,
            int surface,
            boolean dark,
            double minRatio,
            boolean preferWhiteOnSolid) {
        int raw = parseHex(rawHex);
        if (raw == 0) return;
        out.put(role, deriveRole(raw, surface, dark, minRatio, preferWhiteOnSolid));
    }

    /**
     * Derives WCAG-compliant {@code base}, {@code solid}, {@code on}, and {@code bg} colors from
     * any arbitrary user hex color, matching Web {@code appearance.js} contrast guardrails.
     */
    public static ResolvedRole deriveRole(
            int rawColor, int surfaceBg, boolean dark, double minRatio, boolean preferWhiteOnSolid) {
        int base = ensureContrast(rawColor, surfaceBg, minRatio, dark);
        int solid = rawColor;
        int on;
        if (preferWhiteOnSolid) {
            solid = ensureContrast(rawColor, 0xFFFFFFFF, minRatio, false);
            on = 0xFFFFFFFF;
        } else {
            double cWhite = contrastRatio(0xFFFFFFFF, solid);
            double cDark = contrastRatio(0xFF0B1017, solid);
            if (Math.max(cWhite, cDark) >= minRatio) {
                on = cWhite >= cDark ? 0xFFFFFFFF : 0xFF0B1017;
            } else if (cWhite >= cDark) {
                solid = ensureContrast(solid, 0xFFFFFFFF, minRatio, false);
                on = 0xFFFFFFFF;
            } else {
                solid = ensureContrast(solid, 0xFF0B1017, minRatio, true);
                on = 0xFF0B1017;
            }
        }
        int bg = blendRgb(surfaceBg, base, dark ? 0.22f : 0.11f);
        return new ResolvedRole(base, solid, on, bg);
    }

    /** Parses {@code #RRGGBB} (or {@code #AARRGGBB}) into opaque ARGB int, or {@code 0} if invalid. */
    public static int parseHex(String hex) {
        if (hex == null) return 0;
        String s = hex.trim();
        if (!s.startsWith("#")) return 0;
        String body = s.substring(1);
        if (body.length() == 6) {
            try {
                return 0xFF000000 | Integer.parseInt(body, 16);
            } catch (NumberFormatException ignored) {
                return 0;
            }
        }
        if (body.length() == 8) {
            try {
                return (int) Long.parseLong(body, 16);
            } catch (NumberFormatException ignored) {
                return 0;
            }
        }
        return 0;
    }

    /** Formats an ARGB int to lowercase {@code #rrggbb}. */
    public static String toHex(int argb) {
        return String.format(Locale.ROOT, "#%06x", argb & 0x00FFFFFF);
    }

    /** WCAG 2.1 relative luminance in {@code [0, 1]}. */
    public static double relativeLuminance(int argb) {
        double r = linearize(((argb >> 16) & 0xFF) / 255.0);
        double g = linearize(((argb >> 8) & 0xFF) / 255.0);
        double b = linearize((argb & 0xFF) / 255.0);
        return 0.2126 * r + 0.7152 * g + 0.0722 * b;
    }

    private static double linearize(double c) {
        return c <= 0.03928 ? c / 12.92 : Math.pow((c + 0.055) / 1.055, 2.4);
    }

    /** WCAG 2.1 contrast ratio in {@code [1, 21]}. */
    public static double contrastRatio(int fgArgb, int bgArgb) {
        double l1 = relativeLuminance(fgArgb);
        double l2 = relativeLuminance(bgArgb);
        double hi = Math.max(l1, l2);
        double lo = Math.min(l1, l2);
        return (hi + 0.05) / (lo + 0.05);
    }

    /**
     * Adjusts {@code color} toward white ({@code lighten == true}) or black ({@code lighten == false})
     * until {@link #contrastRatio(int, int)} against {@code againstBg} reaches {@code minRatio}.
     */
    public static int ensureContrast(int color, int againstBg, double minRatio, boolean lighten) {
        if (contrastRatio(color, againstBg) >= minRatio) return color;
        int target = lighten ? 0xFFFFFFFF : 0xFF000000;
        float lo = 0f;
        float hi = 1f;
        int best = target;
        for (int i = 0; i < 12; i++) {
            float mid = (lo + hi) * 0.5f;
            int candidate = blendRgb(color, target, mid);
            if (contrastRatio(candidate, againstBg) >= minRatio) {
                best = candidate;
                hi = mid;
            } else {
                lo = mid;
            }
        }
        return best;
    }

    /** Pure integer linear RGB blend ({@code t=0 -> from}, {@code t=1 -> to}). */
    public static int blendRgb(int from, int to, float t) {
        float clamped = Math.max(0f, Math.min(1f, t));
        int r1 = (from >> 16) & 0xFF, g1 = (from >> 8) & 0xFF, b1 = from & 0xFF;
        int r2 = (to >> 16) & 0xFF, g2 = (to >> 8) & 0xFF, b2 = to & 0xFF;
        int r = Math.round(r1 + (r2 - r1) * clamped);
        int g = Math.round(g1 + (g2 - g1) * clamped);
        int b = Math.round(b1 + (b2 - b1) * clamped);
        return 0xFF000000 | ((r & 0xFF) << 16) | ((g & 0xFF) << 8) | (b & 0xFF);
    }
}
