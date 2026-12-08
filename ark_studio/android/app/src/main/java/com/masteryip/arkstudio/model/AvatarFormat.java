/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.Locale;

/**
 * Pure-Java Desktop-aligned author identity & avatar formatting helpers (T-0385):
 * distinguishes AI Agent writers ({@code MasterYip/<SessionShortName>}) from human users
 * ({@code MasterYip}) so names and avatars never collide in replies, comments, or feed cards.
 */
public final class AvatarFormat {
    private AvatarFormat() {}

    /**
     * Classifies whether a comment/reply/unit author represents an AI Agent rather than a human user.
     */
    public static boolean isAgentAuthor(
            String rawAuthor,
            String authorKind,
            String commentKind,
            String displayLabel,
            String sessionId) {
        String ak = safe(authorKind).toLowerCase(Locale.ROOT);
        if ("agent".equals(ak)) return true;
        if ("user".equals(ak) || "human".equals(ak)) return false;

        String raw = safe(rawAuthor);
        if (raw.startsWith("agent:")) return true;
        if (raw.startsWith("human:")) return false;

        String ck = safe(commentKind).toLowerCase(Locale.ROOT);
        if ("agent_reply".equals(ck)) return true;

        String lbl = safe(displayLabel);
        if (lbl.contains("/")) return true;
        String lowerLbl = lbl.toLowerCase(Locale.ROOT);
        if ("antigravity".equals(lowerLbl) || "codex".equals(lowerLbl)
                || "claude".equals(lowerLbl) || "claude code".equals(lowerLbl)) {
            return true;
        }
        return !safe(sessionId).isEmpty() && raw.isEmpty() && lbl.isEmpty();
    }

    /** Mirrors server {@code agent_labels.go:shortSessionID} ({@code s_2026...658bb8} -> {@code s_…658bb8}). */
    public static String shortSessionId(String sessionId) {
        String id = safe(sessionId);
        if (id.length() <= 10) return id;
        String prefix = id.startsWith("s_") ? "s_" : "";
        return prefix + "…" + id.substring(id.length() - 6);
    }

    /**
     * Formats an AI Agent's display name as {@code Person/SessionShortName} (aligned with Desktop
     * {@code agent_labels.go} & {@code comments-model.js}), guaranteeing an Agent never degrades
     * to its human owner's bare username when {@code author_label} is omitted.
     */
    public static String formatAgentLabel(String rawAuthor, String authorLabel, String sessionId) {
        String label = stripPrefixAndHash(authorLabel);
        if (!label.isEmpty() && !"null".equalsIgnoreCase(label)) {
            if (label.contains("/")) return label;
            String shortSid = shortSessionId(sessionId);
            if (!shortSid.isEmpty()) return label + "/" + shortSid;
            if (!isKnownPlatformName(label)) return label + "/Agent";
            return label;
        }
        String base = stripPrefixAndHash(rawAuthor);
        if (base.isEmpty() || "api".equalsIgnoreCase(base)) {
            String shortSid = shortSessionId(sessionId);
            return shortSid.isEmpty() ? "Agent" : ("Agent/" + shortSid);
        }
        if (base.contains("/")) return base;
        String shortSid = shortSessionId(sessionId);
        if (!shortSid.isEmpty()) return base + "/" + shortSid;
        if (!isKnownPlatformName(base)) return base + "/Agent";
        return base;
    }

    /**
     * Extracts the single-character Agent avatar monogram from {@code Person/SessionShortName}
     * using the session/sub-name part after {@code /} so it never duplicates the owner's initial.
     */
    public static String agentAvatarLetter(String displayLabel) {
        String clean = stripPrefixAndHash(displayLabel);
        if (clean.isEmpty()) return "A";
        int slash = clean.indexOf('/');
        String target = slash >= 0 && slash + 1 < clean.length()
                ? clean.substring(slash + 1).trim()
                : clean;
        if (target.startsWith("s_…") && target.length() > 3) {
            target = target.substring(3);
        } else if (target.startsWith("s_") && target.length() > 2) {
            target = target.substring(2);
        }
        for (int i = 0; i < target.length(); ) {
            int cp = target.codePointAt(i);
            if (Character.isLetterOrDigit(cp)) {
                return new String(Character.toChars(cp)).toUpperCase(Locale.ROOT);
            }
            i += Character.charCount(cp);
        }
        return "A";
    }

    /** Extracts a clean human username for {@code /api/users/<username>/avatar} lookup. */
    public static String humanUsername(String rawAuthor, String displayLabel) {
        String raw = stripPrefixAndHash(rawAuthor);
        if (!raw.isEmpty() && !"ui".equalsIgnoreCase(raw) && !raw.contains("/")) {
            return raw;
        }
        String lbl = stripPrefixAndHash(displayLabel);
        if (!lbl.isEmpty() && !lbl.contains("/")) {
            return lbl;
        }
        return "";
    }

    /** Computes a stable color index from the full Agent label (differentiates sibling Agents). */
    public static int agentColorIndex(String displayLabel, int paletteSize) {
        if (paletteSize <= 0) return 0;
        String key = safe(displayLabel).toLowerCase(Locale.ROOT);
        if (key.isEmpty()) return 0;
        int h = 0;
        for (int i = 0; i < key.length(); i++) {
            h = h * 31 + key.charAt(i);
        }
        return Math.abs(h) % paletteSize;
    }

    private static boolean isKnownPlatformName(String name) {
        String lower = safe(name).toLowerCase(Locale.ROOT);
        return "antigravity".equals(lower) || "codex".equals(lower)
                || "claude".equals(lower) || "claude code".equals(lower)
                || "agent".equals(lower) || "ark".equals(lower);
    }

    private static String stripPrefixAndHash(String raw) {
        String s = safe(raw);
        if (s.isEmpty() || "null".equalsIgnoreCase(s)) return "";
        int hash = s.indexOf('#');
        if (hash > 0) s = s.substring(0, hash).trim();
        if (s.startsWith("agent:") && s.length() > 6) s = s.substring(6).trim();
        else if (s.startsWith("human:") && s.length() > 6) s = s.substring(6).trim();
        return s;
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
