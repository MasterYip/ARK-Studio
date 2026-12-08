/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;

import com.masteryip.arkstudio.R;

import org.json.JSONArray;
import org.json.JSONObject;

import java.time.Instant;
import java.time.OffsetDateTime;
import java.time.format.DateTimeParseException;

/** Small display formatters. */
public final class Fmt {
    private static final String[] DEFAULT_TIME_KEYS = {
            "last", "last_activity", "updated_at", "last_activity_at", "review_since", "opened_at",
            "at", "since", "modified_at", "mtime", "uploaded_at", "created_at", "started_at"
    };

    private Fmt() {
    }

    public static long parseIso(String iso) {
        if (iso == null) return 0;
        String clean = iso.trim();
        if (clean.isEmpty() || "null".equalsIgnoreCase(clean)) return 0;
        if (clean.matches("\\d{10,13}(\\.\\d+)?")) {
            try {
                double num = Double.parseDouble(clean);
                return num > 1e11 ? (long) num : (long) (num * 1000.0);
            } catch (NumberFormatException ignored) {}
        }
        String normalized = (clean.length() >= 19 && clean.charAt(10) == ' ')
                ? (clean.substring(0, 10) + "T" + clean.substring(11))
                : clean;
        try {
            return OffsetDateTime.parse(normalized).toInstant().toEpochMilli();
        } catch (DateTimeParseException notOffset) {
            try {
                return Instant.parse(normalized).toEpochMilli();
            } catch (DateTimeParseException failed) {
                try {
                    return java.time.LocalDateTime.parse(normalized).atZone(java.time.ZoneId.systemDefault())
                            .toInstant().toEpochMilli();
                } catch (DateTimeParseException alsoFailed) {
                    return 0;
                }
            }
        }
    }

    public static String ago(Context c, String iso) {
        return ago(c, parseIso(iso));
    }

    public static String ago(Context c, long epochMs) {
        if (c == null || epochMs <= 0L) return "";
        long seconds = Math.max(0, (System.currentTimeMillis() - epochMs) / 1000);
        if (seconds < 60) return c.getString(R.string.time_just_now);
        if (seconds < 3600) return c.getString(R.string.time_minutes, (int) (seconds / 60));
        if (seconds < 86400) return c.getString(R.string.time_hours, (int) (seconds / 3600));
        return c.getString(R.string.time_days, (int) (seconds / 86400));
    }

    /** Extracts the best available timestamp string from a JSON object using the given key priority. */
    public static String bestTimestamp(JSONObject obj, String... keys) {
        if (obj == null) return "";
        String[] list = (keys == null || keys.length == 0) ? DEFAULT_TIME_KEYS : keys;
        for (String key : list) {
            Object raw = obj.opt(key);
            if (raw == null || raw == JSONObject.NULL) continue;
            if (raw instanceof Number) {
                double v = ((Number) raw).doubleValue();
                if (v > 0) return String.valueOf((long) v);
                continue;
            }
            String s = String.valueOf(raw).trim();
            if (!s.isEmpty() && !"null".equalsIgnoreCase(s)) return s;
        }
        return "";
    }

    /** Returns the newest epoch ms across top-level keys and optional {@code members[]} array. */
    public static long newestTimestampMs(JSONObject obj, String... keys) {
        if (obj == null) return 0L;
        String[] list = (keys == null || keys.length == 0) ? DEFAULT_TIME_KEYS : keys;
        long best = 0L;
        for (String key : list) {
            Object raw = obj.opt(key);
            if (raw == null || raw == JSONObject.NULL) continue;
            long ts = raw instanceof Number
                    ? (((Number) raw).doubleValue() > 1e11 ? ((Number) raw).longValue() : (long) (((Number) raw).doubleValue() * 1000.0))
                    : parseIso(String.valueOf(raw));
            if (ts > best) best = ts;
        }
        JSONArray members = obj.optJSONArray("members");
        for (int i = 0; members != null && i < members.length(); i++) {
            JSONObject m = members.optJSONObject(i);
            if (m == null) continue;
            long mts = parseIso(bestTimestamp(m, "updated_at", "review_since", "last_activity_at", "at", "created_at"));
            if (mts > best) best = mts;
        }
        return best;
    }

    /** Formats the best last-updated relative time ({@code xxx前}) for any ARK content JSON object. */
    public static String updatedAgo(Context c, JSONObject obj) {
        if (c == null || obj == null) return "";
        long ms = newestTimestampMs(obj);
        if (ms > 0L) return ago(c, ms);
        return ago(c, bestTimestamp(obj));
    }

    /** Formats a compact local clock/date timestamp ({@code HH:mm} today, {@code MM-dd HH:mm} this year, else {@code yyyy-MM-dd HH:mm}). */
    public static String shortDateTime(String iso) {
        return shortDateTime(parseIso(iso), System.currentTimeMillis());
    }

    public static String shortDateTime(long epochMs, long nowMs) {
        if (epochMs <= 0L) return "";
        java.time.ZoneId zone = java.time.ZoneId.systemDefault();
        java.time.ZonedDateTime dt = Instant.ofEpochMilli(epochMs).atZone(zone);
        java.time.ZonedDateTime now = Instant.ofEpochMilli(nowMs).atZone(zone);
        if (dt.toLocalDate().equals(now.toLocalDate())) {
            return String.format(java.util.Locale.ROOT, "%02d:%02d", dt.getHour(), dt.getMinute());
        }
        if (dt.getYear() == now.getYear()) {
            return String.format(java.util.Locale.ROOT, "%02d-%02d %02d:%02d",
                    dt.getMonthValue(), dt.getDayOfMonth(), dt.getHour(), dt.getMinute());
        }
        return String.format(java.util.Locale.ROOT, "%04d-%02d-%02d %02d:%02d",
                dt.getYear(), dt.getMonthValue(), dt.getDayOfMonth(), dt.getHour(), dt.getMinute());
    }

    /** Formats relative time together with compact local clock/date (e.g. {@code "5分钟前 · 09:22"}). */
    public static String agoWithClock(Context c, String iso) {
        long ms = parseIso(iso);
        if (ms <= 0L) return "";
        String rel = ago(c, ms);
        String clock = shortDateTime(ms, System.currentTimeMillis());
        if (rel.isEmpty()) return clock;
        if (clock.isEmpty()) return rel;
        return rel + " (" + clock + ")";
    }

    public static String mb(double mb) {
        if (mb >= 1024) return String.format(java.util.Locale.ROOT, "%.1f GB", mb / 1024);
        return String.format(java.util.Locale.ROOT, "%.0f MB", mb);
    }

    public static String pct(double pct) {
        return String.format(java.util.Locale.ROOT, "%.0f%%", pct);
    }

    /** "inbox" → "Inbox", "full_access" → "Full access". */
    public static String human(String raw) {
        if (raw == null || raw.isEmpty()) return "";
        String text = raw.replace('_', ' ');
        return Character.toUpperCase(text.charAt(0)) + text.substring(1);
    }
}
