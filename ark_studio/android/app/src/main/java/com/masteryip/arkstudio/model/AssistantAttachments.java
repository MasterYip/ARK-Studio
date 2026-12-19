/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;

/**
 * Pure-Java attachment validation and serialization for ARK Assistant multimodal/file input
 * (aligned 1:1 with server {@code internal/chat/attachments.go} and web {@code assistant-composer.js},
 * T-0406 / T-0415).
 */
public final class AssistantAttachments {
    public static final int MAX_COUNT = 6;
    public static final int MAX_IMAGE_BYTES = 8 * 1024 * 1024;
    public static final int MAX_FILE_BYTES = 2 * 1024 * 1024;
    public static final int MAX_TOTAL_BYTES = 14 * 1024 * 1024;

    public static final String ERR_EMPTY = "EMPTY";
    public static final String ERR_MAX_COUNT = "MAX_COUNT";
    public static final String ERR_IMAGE_TOO_LARGE = "IMAGE_TOO_LARGE";
    public static final String ERR_FILE_TOO_LARGE = "FILE_TOO_LARGE";
    public static final String ERR_TOTAL_TOO_LARGE = "TOTAL_TOO_LARGE";

    private AssistantAttachments() {}

    /** Staged attachment awaiting send or mid-turn steer. */
    public static final class Draft {
        public final String name;
        public final String mime;
        public final String kind; // "image" | "file"
        public final int size;
        public final String dataBase64;
        public final String rawUrl;

        public Draft(String name, String mime, int size, String dataBase64, String rawUrl) {
            this.name = (name == null || name.trim().isEmpty()) ? "attachment" : name.trim();
            this.mime = normalizeMime(mime, this.name);
            this.kind = isImageMimeOrName(this.mime, this.name) ? "image" : "file";
            this.size = Math.max(0, size);
            this.dataBase64 = dataBase64 == null ? "" : dataBase64;
            this.rawUrl = rawUrl == null ? "" : rawUrl.trim();
        }

        public boolean isImage() {
            return "image".equals(kind);
        }

        public Draft withRawUrl(String url) {
            return new Draft(name, mime, size, dataBase64, url);
        }

        /** Request payload sent to {@code POST /api/chat/stream} or {@code POST /api/chat/steer}. */
        public JSONObject toPayloadJson() {
            JSONObject o = new JSONObject();
            try {
                o.put("name", name)
                        .put("mime", mime)
                        .put("size", size)
                        .put("data_base64", dataBase64);
                if (!rawUrl.isEmpty()) o.put("raw_url", rawUrl);
            } catch (JSONException ignored) {}
            return o;
        }

        /** Compact metadata kept in optimistic UI messages (omits large base64). */
        public JSONObject toMetaJson() {
            JSONObject o = new JSONObject();
            try {
                o.put("name", name)
                        .put("mime", mime)
                        .put("kind", kind)
                        .put("size", size);
                if (!rawUrl.isEmpty()) o.put("raw_url", rawUrl);
            } catch (JSONException ignored) {}
            return o;
        }
    }

    /** Persisted attachment metadata read from {@code chat_messages.meta.attachments}. */
    public static final class MetaItem {
        public final String name;
        public final String mime;
        public final String kind;
        public final long size;
        public final String rawUrl;

        public MetaItem(String name, String mime, String kind, long size, String rawUrl) {
            this.name = (name == null || name.trim().isEmpty()) ? "attachment" : name.trim();
            this.mime = mime == null ? "" : mime.trim();
            this.kind = (kind == null || kind.trim().isEmpty())
                    ? (isImageMimeOrName(this.mime, this.name) ? "image" : "file")
                    : kind.trim().toLowerCase(Locale.ROOT);
            this.size = Math.max(0L, size);
            this.rawUrl = rawUrl == null ? "" : rawUrl.trim();
        }

        public boolean isImage() {
            return "image".equals(kind) || isImageMimeOrName(mime, name);
        }
    }

    public static boolean isImageMimeOrName(String mime, String name) {
        String m = mime == null ? "" : mime.trim().toLowerCase(Locale.ROOT);
        if (m.startsWith("image/")) return true;
        String n = name == null ? "" : name.trim().toLowerCase(Locale.ROOT);
        return n.endsWith(".png") || n.endsWith(".jpg") || n.endsWith(".jpeg")
                || n.endsWith(".gif") || n.endsWith(".webp") || n.endsWith(".svg")
                || n.endsWith(".bmp") || n.endsWith(".avif") || n.endsWith(".ico")
                || n.endsWith(".heic") || n.endsWith(".heif");
    }

    public static String normalizeMime(String mime, String name) {
        String m = mime == null ? "" : mime.trim().toLowerCase(Locale.ROOT);
        if (!m.isEmpty() && !"application/octet-stream".equals(m)) return m;
        String n = name == null ? "" : name.trim().toLowerCase(Locale.ROOT);
        if (n.endsWith(".png")) return "image/png";
        if (n.endsWith(".jpg") || n.endsWith(".jpeg")) return "image/jpeg";
        if (n.endsWith(".gif")) return "image/gif";
        if (n.endsWith(".webp")) return "image/webp";
        if (n.endsWith(".svg")) return "image/svg+xml";
        if (n.endsWith(".avif")) return "image/avif";
        if (n.endsWith(".heic") || n.endsWith(".heif")) return "image/heif";
        if (n.endsWith(".bmp")) return "image/bmp";
        if (n.endsWith(".ico")) return "image/x-icon";
        if (n.endsWith(".pdf")) return "application/pdf";
        if (n.endsWith(".md") || n.endsWith(".markdown")) return "text/markdown";
        if (n.endsWith(".json")) return "application/json";
        if (n.endsWith(".yaml") || n.endsWith(".yml")) return "text/yaml";
        if (n.endsWith(".csv")) return "text/csv";
        if (n.endsWith(".txt") || n.endsWith(".log")) return "text/plain";
        return m.isEmpty() ? "application/octet-stream" : m;
    }

    /**
     * Validates adding one new attachment to {@code current}, returning {@code null} if allowed
     * or one of the {@code ERR_*} constants matching server limits.
     */
    public static String validateAdd(List<Draft> current, String name, String mime, int byteCount) {
        if (byteCount <= 0) return ERR_EMPTY;
        int count = current == null ? 0 : current.size();
        if (count >= MAX_COUNT) return ERR_MAX_COUNT;
        boolean image = isImageMimeOrName(mime, name);
        if (image && byteCount > MAX_IMAGE_BYTES) return ERR_IMAGE_TOO_LARGE;
        if (!image && byteCount > MAX_FILE_BYTES) return ERR_FILE_TOO_LARGE;
        long total = byteCount;
        if (current != null) {
            for (Draft d : current) {
                if (d != null) total += d.size;
            }
        }
        if (total > MAX_TOTAL_BYTES) return ERR_TOTAL_TOO_LARGE;
        return null;
    }

    public static JSONArray toPayloadArray(List<Draft> drafts) {
        JSONArray arr = new JSONArray();
        if (drafts != null) {
            for (Draft d : drafts) {
                if (d != null) arr.put(d.toPayloadJson());
            }
        }
        return arr;
    }

    public static JSONArray toMetaArray(List<Draft> drafts) {
        JSONArray arr = new JSONArray();
        if (drafts != null) {
            for (Draft d : drafts) {
                if (d != null) arr.put(d.toMetaJson());
            }
        }
        return arr;
    }

    public static List<MetaItem> parseMeta(JSONObject meta) {
        if (meta == null) return Collections.emptyList();
        JSONArray arr = meta.optJSONArray("attachments");
        if (arr == null || arr.length() == 0) return Collections.emptyList();
        List<MetaItem> out = new ArrayList<>(arr.length());
        for (int i = 0; i < arr.length(); i++) {
            JSONObject o = arr.optJSONObject(i);
            if (o == null) continue;
            out.add(new MetaItem(
                    o.optString("name", "attachment"),
                    o.optString("mime", ""),
                    o.optString("kind", ""),
                    o.optLong("size", 0L),
                    o.optString("raw_url", o.optString("preview_url", ""))));
        }
        return Collections.unmodifiableList(out);
    }

    public static String joinNames(List<Draft> drafts) {
        if (drafts == null || drafts.isEmpty()) return "";
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < drafts.size(); i++) {
            Draft d = drafts.get(i);
            if (d == null) continue;
            if (sb.length() > 0) sb.append(", ");
            sb.append(d.name);
        }
        return sb.toString();
    }

    public static String formatSize(long bytes) {
        if (bytes < 1024L) return Math.max(0L, bytes) + " B";
        if (bytes < 1024L * 1024L) return Math.round(bytes / 1024.0) + " KB";
        return String.format(Locale.US, "%.1f MB", bytes / (1024.0 * 1024.0));
    }
}
