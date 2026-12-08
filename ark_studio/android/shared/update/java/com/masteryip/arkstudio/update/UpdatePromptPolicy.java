/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.regex.Pattern;

/**
 * Pure-Java policy and formatting helpers for in-app auto-update checks,
 * update prompt gating (snooze/skip), release notes extraction, channel
 * compatibility, and download progress formatting.
 */
public final class UpdatePromptPolicy {
    public static final long DEFAULT_CHECK_INTERVAL_MS = 12L * 60L * 60L * 1000L;
    public static final long SNOOZE_DURATION_MS = 24L * 60L * 60L * 1000L;
    public static final String RELEASES_LATEST_URL = "https://github.com/MasterYip/ARK-Studio/releases/latest";

    private static final Pattern MD_LINK = Pattern.compile("\\[([^\\]]+)\\]\\([^)]+\\)");
    private static final Pattern MD_IMAGE = Pattern.compile("!\\[[^\\]]*\\]\\([^)]+\\)");
    private static final Pattern MD_EMPHASIS = Pattern.compile("[*_`~]+");
    private static final Pattern HTML_TAG = Pattern.compile("<[^>]+>");
    private static final Pattern MULTI_SPACE = Pattern.compile("\\s+");
    private static final Pattern BULLET_PREFIX = Pattern.compile("^(?:[-*+•]|\\d+[.)])\\s+(?:\\[[ xX]\\]\\s+)?");

    private UpdatePromptPolicy() {
    }

    /** Whether a foreground/startup automatic update check is due. */
    public static boolean isAutoCheckDue(boolean autoEnabled, long lastCheckMs, long nowMs, long intervalMs) {
        if (!autoEnabled) return false;
        long interval = intervalMs <= 0 ? DEFAULT_CHECK_INTERVAL_MS : intervalMs;
        if (lastCheckMs <= 0) return true;
        if (nowMs < lastCheckMs) return false;
        return (nowMs - lastCheckMs) >= interval;
    }

    /**
     * Whether to pop up the in-app update prompt for this check result.
     * "Later" snoozes for 24h; "Skip this version" hides that version key until a newer one ships.
     */
    public static boolean shouldShowPrompt(
            UpdateModel.Entry entry,
            int decision,
            String dismissedKey,
            long snoozedUntilMs,
            long nowMs) {
        if (decision != UpdateModel.NEWER || entry == null || !entry.usable()) return false;
        String key = UpdateModel.versionKey(entry);
        if (key.isEmpty()) return false;
        if (dismissedKey != null && !dismissedKey.isEmpty() && key.equals(dismissedKey)) return false;
        return snoozedUntilMs <= 0 || nowMs >= snoozedUntilMs;
    }

    /**
     * Whether the installed APK can download and self-install this entry in place.
     * Release/debug builds install matching packages (or GitHub release assets whose package is verified after download).
     * Preview builds (.preview) only self-install in place when the entry explicitly declares the same package name;
     * otherwise the UI directs the user to the release page cleanly instead of hitting WRONG_PACKAGE after downloading.
     */
    public static boolean canSelfInstallInPlace(
            String installedPackage,
            UpdateModel.Entry entry,
            boolean isPreviewBuild) {
        if (entry == null || !entry.usable()) return false;
        String installed = installedPackage == null ? "" : installedPackage.trim();
        String targetPkg = entry.packageName == null ? "" : entry.packageName.trim();
        if (isPreviewBuild) {
            return !installed.isEmpty() && installed.equals(targetPkg);
        }
        return targetPkg.isEmpty() || targetPkg.equals(installed);
    }

    /** Resolves a clean HTTPS URL for viewing the release notes / manual download page. */
    public static String resolveReleaseUrl(UpdateModel.Entry entry) {
        if (entry != null) {
            if (entry.releasePageUrl != null && entry.releasePageUrl.startsWith("https://")) {
                return entry.releasePageUrl;
            }
            if (entry.releaseVersion != null && !entry.releaseVersion.trim().isEmpty()) {
                String tag = entry.releaseVersion.trim();
                if (!tag.startsWith("v") && !tag.startsWith("V")) tag = "v" + tag;
                return "https://github.com/MasterYip/ARK-Studio/releases/tag/" + tag;
            }
        }
        return RELEASES_LATEST_URL;
    }

    /**
     * Extracts up to {@code maxItems} concise, plain-text highlights from a GitHub release Markdown body.
     * Prefers bullet list items and strips headings, code fences, images, and raw Markdown markers.
     */
    public static List<String> extractReleaseHighlights(String markdownBody, int maxItems) {
        List<String> bullets = new ArrayList<>();
        List<String> fallback = new ArrayList<>();
        if (markdownBody == null || markdownBody.trim().isEmpty() || maxItems <= 0) {
            return bullets;
        }
        boolean inCodeBlock = false;
        String[] lines = markdownBody.replace("\r\n", "\n").split("\n");
        for (String raw : lines) {
            String line = raw.trim();
            if (line.startsWith("```")) {
                inCodeBlock = !inCodeBlock;
                continue;
            }
            if (inCodeBlock || line.isEmpty()) continue;
            if (line.startsWith("#") || line.startsWith("<!--") || line.startsWith("---") || line.startsWith("***")) {
                continue;
            }
            if (line.startsWith(">")) {
                line = line.replaceFirst("^>+\\s*", "");
            }
            boolean isBullet = BULLET_PREFIX.matcher(line).find();
            if (isBullet) {
                line = BULLET_PREFIX.matcher(line).replaceFirst("");
            }
            String cleaned = cleanMarkdownInline(line);
            if (cleaned.length() < 3) continue;
            String low = cleaned.toLowerCase(Locale.ROOT);
            if (low.startsWith("full changelog:") || low.startsWith("sha256") || low.startsWith("checksum")) {
                continue;
            }
            if (cleaned.length() > 120) {
                cleaned = cleaned.substring(0, 117).trim() + "…";
            }
            if (isBullet) {
                bullets.add(cleaned);
                if (bullets.size() >= maxItems) break;
            } else if (fallback.size() < maxItems) {
                fallback.add(cleaned);
            }
        }
        return bullets.isEmpty() ? fallback : bullets;
    }

    private static String cleanMarkdownInline(String text) {
        String s = MD_IMAGE.matcher(text).replaceAll("");
        s = MD_LINK.matcher(s).replaceAll("$1");
        s = HTML_TAG.matcher(s).replaceAll("");
        s = MD_EMPHASIS.matcher(s).replaceAll("");
        s = MULTI_SPACE.matcher(s).replaceAll(" ").trim();
        return s;
    }

    /** Formats a byte count cleanly (e.g. "18.4 MB", "640 KB"). */
    public static String formatBytes(long bytes) {
        if (bytes < 0) return "";
        if (bytes < 1024L) return bytes + " B";
        if (bytes < 1024L * 1024L) {
            return String.format(Locale.US, "%.0f KB", bytes / 1024.0);
        }
        if (bytes < 1024L * 1024L * 1024L) {
            return String.format(Locale.US, "%.1f MB", bytes / (1024.0 * 1024.0));
        }
        return String.format(Locale.US, "%.2f GB", bytes / (1024.0 * 1024.0 * 1024.0));
    }

    /** Formats a download throughput cleanly (e.g. "3.2 MB/s", "520 KB/s"). */
    public static String formatSpeed(long bytesPerSec) {
        if (bytesPerSec <= 0) return "";
        return formatBytes(bytesPerSec) + "/s";
    }
}
