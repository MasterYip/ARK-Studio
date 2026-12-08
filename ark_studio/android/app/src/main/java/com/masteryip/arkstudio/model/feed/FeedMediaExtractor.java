/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.firstNonEmpty;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.str;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.MediaRef;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Extracts and classifies image &amp; video media references from board/unit/comment JSON and
 * inline Markdown (extracted from {@link SimpleFeedModel} in T-0454).
 */
public final class FeedMediaExtractor {
    private FeedMediaExtractor() {}

    private static final String[] MEDIA_ARRAY_KEYS = {
            "media", "attachments", "images", "preview_media", "previews", "files"
    };
    private static final Pattern MD_IMAGE =
            Pattern.compile("!\\[([^\\]\\n]*)\\]\\(\\s*([^)\\s]+)\\s*\\)");
    private static final Pattern MD_LINK =
            Pattern.compile("\\[([^\\]\\n]+)\\]\\(([^)\\s]+)\\)");
    private static final Pattern STANDALONE_VIDEO_ANCHOR =
            Pattern.compile("(?<![A-Za-z0-9_])media:([0-9]{1,18})(@[0-9:.]+(?:-[0-9:.]+)?)");
    private static final Pattern RAW_MEDIA_API_URL =
            Pattern.compile("/api/(?:agent/v1/)?media/(?:project/)?[0-9]{1,18}/raw(?:\\?[^\\s)\\]\"'<>]*)?");
    private static final Pattern NON_MEDIA_EXT =
            Pattern.compile(".*\\.(?:apk|pdf|zip|tar|gz|tgz|bz2|xz|7z|rar|json|jsonl|xml|yaml|yml|toml|ini|cfg|conf|log|txt|md|csv|tsv|py|java|kt|go|rs|js|jsx|ts|tsx|css|html|sh|bash|c|cpp|h|hpp|sql|db|sqlite|bin|exe|dmg|whl|jar|aar)$");

    public static List<MediaRef> extractMedia(JSONObject item, String... markdownTexts) {
        List<MediaRef> out = new ArrayList<>();
        extractMediaInto(item, out);
        if (markdownTexts != null) {
            for (String md : markdownTexts) {
                extractMarkdownMedia(md, out);
            }
        }
        return out;
    }

    public static boolean isVideoUrl(String kind, String url) {
        return isVideoMedia(kind, "", "", url);
    }

    public static boolean isVideoMedia(String kind, String previewKind, String mime, String url) {
        String k = kind == null ? "" : kind.trim().toLowerCase(Locale.ROOT);
        if ("video".equals(k)) return true;
        String pk = previewKind == null ? "" : previewKind.trim().toLowerCase(Locale.ROOT);
        if ("video".equals(pk)) return true;
        String m = mime == null ? "" : mime.trim().toLowerCase(Locale.ROOT);
        if (m.startsWith("video/")) return true;
        String u = stripUrlQueryAndFragment(url);
        return u.endsWith(".mp4") || u.endsWith(".webm") || u.endsWith(".mov")
                || u.endsWith(".m4v") || u.endsWith(".mkv");
    }

    public static boolean isImageMedia(String kind, String previewKind, String mime, String url) {
        String k = kind == null ? "" : kind.trim().toLowerCase(Locale.ROOT);
        if ("image".equals(k)) return true;
        String pk = previewKind == null ? "" : previewKind.trim().toLowerCase(Locale.ROOT);
        if ("image".equals(pk)) return true;
        String m = mime == null ? "" : mime.trim().toLowerCase(Locale.ROOT);
        if (m.startsWith("image/")) return true;
        String u = stripUrlQueryAndFragment(url);
        return u.endsWith(".png") || u.endsWith(".jpg") || u.endsWith(".jpeg")
                || u.endsWith(".gif") || u.endsWith(".webp") || u.endsWith(".svg")
                || u.endsWith(".bmp") || u.endsWith(".avif");
    }

    private static String stripUrlQueryAndFragment(String url) {
        if (url == null) return "";
        String u = url.trim().toLowerCase(Locale.ROOT);
        int q = u.indexOf('?');
        if (q >= 0) u = u.substring(0, q);
        int h = u.indexOf('#');
        if (h >= 0) u = u.substring(0, h);
        return u;
    }

    public static void extractMediaInto(JSONObject item, List<MediaRef> out) {
        if (item == null) return;
        Set<String> seen = new LinkedHashSet<>();
        for (MediaRef existing : out) seen.add(existing.url);

        for (String arrayKey : MEDIA_ARRAY_KEYS) {
            JSONArray arr = item.optJSONArray(arrayKey);
            if (arr == null || arr.length() == 0) continue;
            boolean strictImageArray = "images".equals(arrayKey);
            for (int i = 0; i < arr.length(); i++) {
                Object entry = arr.opt(i);
                if (entry instanceof String) {
                    String resolved = normalizeMediaHref((String) entry);
                    if (resolved.isEmpty() || !seen.add(resolved)) continue;
                    boolean isVideo = isVideoMedia("", "", "", resolved);
                    boolean isImage = !isVideo && (strictImageArray
                            || isImageMedia("", "", "", resolved)
                            || RAW_MEDIA_API_URL.matcher(resolved).matches());
                    if (!isImage && !isVideo) continue;
                    out.add(new MediaRef(resolved, "", isVideo));
                    continue;
                }
                if (!(entry instanceof JSONObject)) continue;
                JSONObject m = (JSONObject) entry;
                String resolved = resolveMediaObjectUrl(m);
                if (resolved.isEmpty() || !seen.add(resolved)) continue;

                String previewKind = str(m, "preview_kind");
                String kind = str(m, "kind");
                String mime = firstNonEmpty(str(m, "mime"), str(m, "mime_type"), str(m, "content_type"));
                String caption = firstNonEmpty(str(m, "caption"), str(m, "title"),
                        str(m, "filename"), str(m, "name"));
                String poster = firstNonEmpty(
                        str(m, "poster_url"),
                        str(m, "thumbnail_url"),
                        str(m, "thumb_url"),
                        str(m, "cover_url"));

                boolean isVideo = isVideoMedia(kind, previewKind, mime, resolved)
                        || isVideoMedia("", "", "", caption);
                boolean unlabelledMediaApi = previewKind.isEmpty() && kind.isEmpty() && mime.isEmpty()
                        && RAW_MEDIA_API_URL.matcher(resolved).matches();
                boolean isImage = !isVideo && (m.optBoolean("is_image", false)
                        || strictImageArray
                        || unlabelledMediaApi
                        || isImageMedia(kind, previewKind, mime, resolved)
                        || isImageMedia("", "", "", caption));
                if (!isImage && !isVideo) continue;
                out.add(new MediaRef(resolved, caption, isVideo, poster));
            }
        }
    }

    private static String resolveMediaObjectUrl(JSONObject m) {
        if (m == null) return "";
        String candidate = firstNonEmpty(
                str(m, "raw_url"),
                str(m, "url"),
                str(m, "src"),
                str(m, "href"),
                str(m, "preview_url"),
                str(m, "download_url"),
                str(m, "path"));
        if (!candidate.isEmpty()) {
            return normalizeMediaHref(candidate);
        }
        long id = m.optLong("media_id", m.optLong("id", -1L));
        if (id > 0L) {
            return "/api/media/" + id + "/raw";
        }
        return "";
    }

    public static String normalizeMediaHref(String rawHref) {
        if (rawHref == null) return "";
        String href = rawHref.trim();
        if (href.isEmpty()) return "";
        if (href.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            int at = href.indexOf('@');
            String id = at > 0 ? href.substring(6, at) : href.substring(6);
            return "/api/media/" + id + "/raw";
        }
        if (href.startsWith("/") || href.startsWith("http://") || href.startsWith("https://")) {
            return href;
        }
        return "";
    }

    public static void extractMarkdownMedia(String markdown, List<MediaRef> out) {
        if (markdown == null || markdown.isEmpty()) return;
        Set<String> seen = new LinkedHashSet<>();
        for (MediaRef existing : out) seen.add(existing.url);

        // 1. Markdown image tags: ![caption](url)
        Matcher m = MD_IMAGE.matcher(markdown);
        while (m.find()) {
            String caption = m.group(1) == null ? "" : m.group(1).trim();
            String href = m.group(2) == null ? "" : m.group(2).trim();
            if (href.isEmpty()) continue;
            if (isNonVisualFile(href) || isNonVisualFile(caption)) continue;
            boolean timestampedAnchor = href.startsWith("media:") && href.contains("@");
            String resolved = normalizeMediaHref(href);
            if (resolved.isEmpty() || !seen.add(resolved)) continue;
            boolean isVideo = timestampedAnchor
                    || isVideoMedia("", "", "", resolved)
                    || isVideoMedia("", "", "", caption);
            out.add(new MediaRef(resolved, caption, isVideo));
        }

        // 2. Markdown links pointing directly to image/video files or video anchors: [caption](url)
        Matcher linkM = MD_LINK.matcher(markdown);
        while (linkM.find()) {
            String caption = linkM.group(1) == null ? "" : linkM.group(1).trim();
            String href = linkM.group(2) == null ? "" : linkM.group(2).trim();
            if (href.isEmpty()) continue;
            if (isNonVisualFile(href) || isNonVisualFile(caption)) continue;
            boolean timestampedAnchor = href.startsWith("media:") && href.contains("@");
            String resolved = normalizeMediaHref(href);
            if (resolved.isEmpty()) continue;
            boolean isVideo = timestampedAnchor
                    || isVideoMedia("", "", "", resolved)
                    || isVideoMedia("", "", "", caption);
            boolean isImage = !isVideo && (isImageMedia("", "", "", resolved)
                    || isImageMedia("", "", "", caption));
            if (!isImage && !isVideo) continue;
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, caption, isVideo));
        }

        // 3. Standalone timestamped video anchors in prose: media:<id>@0:08-0:12
        Matcher refM = STANDALONE_VIDEO_ANCHOR.matcher(markdown);
        while (refM.find()) {
            String id = refM.group(1);
            String resolved = "/api/media/" + id + "/raw";
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, "media:" + id, true));
        }

        // 4. Bare /api/media/project/{id}/raw references (always uploaded project images)
        Matcher rawM = RAW_MEDIA_API_URL.matcher(markdown);
        while (rawM.find()) {
            String resolved = rawM.group();
            if (!resolved.contains("/project/")) continue;
            if (!seen.add(resolved)) continue;
            out.add(new MediaRef(resolved, "", isVideoMedia("", "", "", resolved)));
        }
    }

    private static boolean isNonVisualFile(String nameOrUrl) {
        if (nameOrUrl == null || nameOrUrl.trim().isEmpty()) return false;
        String clean = stripUrlQueryAndFragment(nameOrUrl);
        return NON_MEDIA_EXT.matcher(clean).matches();
    }
}
