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
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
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
    private static final Pattern MEDIA_ID_FROM_URL =
            Pattern.compile("(?:/api/(?:agent/v1/)?media/(?:project/)?([0-9]{1,18})/raw|(?<![A-Za-z0-9_])media:([0-9]{1,18}))");
    private static final Pattern PURE_DIGITS = Pattern.compile("^[0-9]{1,18}$");
    private static final Pattern NON_MEDIA_EXT =
            Pattern.compile(".*\\.(?:apk|pdf|zip|tar|gz|tgz|bz2|xz|7z|rar|json|jsonl|xml|yaml|yml|toml|ini|cfg|conf|log|txt|md|csv|tsv|py|java|kt|go|rs|js|jsx|ts|tsx|css|html|sh|bash|c|cpp|h|hpp|sql|db|sqlite|bin|exe|dmg|whl|jar|aar)$");

    public static long parseMediaIdFromUrl(String url) {
        if (url == null || url.isEmpty()) return -1L;
        Matcher m = MEDIA_ID_FROM_URL.matcher(url);
        if (!m.find()) return -1L;
        String raw = m.group(1) != null ? m.group(1) : m.group(2);
        if (raw == null || raw.isEmpty()) return -1L;
        try {
            long id = Long.parseLong(raw);
            return id > 0L ? id : -1L;
        } catch (NumberFormatException ignored) {
            return -1L;
        }
    }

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
                || u.endsWith(".bmp") || u.endsWith(".avif") || u.endsWith(".heic")
                || u.endsWith(".heif") || u.endsWith(".ico");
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
                if (entry instanceof JSONObject) {
                    appendMediaObject((JSONObject) entry, strictImageArray, seen, out);
                }
            }
        }
        for (String ak : new String[]{"anchors", "review_anchors"}) {
            JSONArray anchors = item.optJSONArray(ak);
            if (anchors == null) continue;
            for (int i = 0; i < anchors.length(); i++) {
                JSONObject a = anchors.optJSONObject(i);
                if (a != null) appendMediaObject(a.optJSONObject("media_item"), false, seen, out);
            }
        }
    }

    private static void appendMediaObject(JSONObject m, boolean strictImageArray, Set<String> seen, List<MediaRef> out) {
        if (m == null) return;
        String resolved = resolveMediaObjectUrl(m);
        if (resolved.isEmpty() || !seen.add(resolved)) return;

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
        if (!isImage && !isVideo) return;
        long mediaId = m.optLong("media_id", m.optLong("id", -1L));
        if (mediaId <= 0L) mediaId = parseMediaIdFromUrl(resolved);
        String createdAt = firstNonEmpty(
                str(m, "created_at"), str(m, "uploaded_at"), str(m, "updated_at"));
        boolean isNew = m.optBoolean("new", m.optBoolean("is_new", false));
        out.add(new MediaRef(resolved, caption, isVideo, poster, mediaId, createdAt, isNew));
    }

    /**
     * Extracts deduplicated visual media for a delivery/review group or auto-group from top-level
     * fields, structured {@code anchors[].media_item}, and every member in {@code members[]}
     * (aligning Home Reading Feed &amp; Waterfall covers with {@code SimpleFeedDetailActivity}).
     */
    public static List<MediaRef> extractGroupMedia(JSONObject item, String... markdownTexts) {
        List<MediaRef> out = extractMedia(item, markdownTexts);
        if (item == null) return out;
        JSONArray members = item.optJSONArray("members");
        if (members == null || members.length() == 0) return out;
        for (int i = 0; i < members.length(); i++) {
            JSONObject m = members.optJSONObject(i);
            if (m == null) continue;
            List<MediaRef> memberMedia = extractMedia(
                    m, str(m, "note"), str(m, "review_note"), str(m, "excerpt"), str(m, "body"));
            if (!memberMedia.isEmpty()) {
                out = mergeUniqueMedia(out, memberMedia);
            }
        }
        return out.isEmpty() ? out : annotateNewRoundAndSortNewestFirst(out, null, item, item);
    }

    /** Merges board + hydrated/bootstrap media preserving richer metadata and newest-first order on groups. */
    public static List<MediaRef> mergeEnrichedMedia(
            List<MediaRef> base, List<MediaRef> rich, boolean isGroup, JSONObject baseRaw, JSONObject richRaw) {
        if (rich == null || rich.isEmpty()) return base == null ? new ArrayList<>() : base;
        if (base == null || base.isEmpty()) {
            return isGroup ? annotateNewRoundAndSortNewestFirst(rich, null, richRaw, baseRaw) : rich;
        }
        List<MediaRef> merged = mergeUniqueMedia(rich, base);
        return isGroup ? annotateNewRoundAndSortNewestFirst(merged, null, richRaw != null ? richRaw : baseRaw, baseRaw) : merged;
    }

    /** Copies rich review-group fields ({@code members}, {@code anchors}, {@code summary}, {@code review_note}, etc.) into board raw JSON. */
    public static JSONObject mergeReviewGroupRaw(JSONObject base, JSONObject rich) {
        if (rich == null) return base;
        JSONObject out = new JSONObject();
        try {
            if (base != null) {
                for (java.util.Iterator<String> it = base.keys(); it.hasNext(); ) {
                    String k = it.next();
                    out.put(k, base.opt(k));
                }
            }
            for (java.util.Iterator<String> it = rich.keys(); it.hasNext(); ) {
                String f = it.next();
                Object src = rich.opt(f);
                if (src == null || src == JSONObject.NULL) continue;
                Object cur = out.opt(f);
                boolean empty = cur == null || cur == JSONObject.NULL
                        || (cur instanceof JSONArray && ((JSONArray) cur).length() == 0)
                        || (cur instanceof String && ((String) cur).trim().isEmpty())
                        || (cur instanceof Number && ((Number) cur).intValue() <= 0);
                if (empty && !"new".equals(f) && !"unread".equals(f)) out.put(f, src);
            }
        } catch (org.json.JSONException ignored) {}
        return out;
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

    private static final class IndexedMedia {
        final MediaRef ref;
        final int index;
        final long ts;

        IndexedMedia(MediaRef ref, int index, long ts) {
            this.ref = ref;
            this.index = index;
            this.ts = ts;
        }
    }

    /**
     * Marks media items submitted in the latest review round as {@code isNew} (using server
     * {@code media_new}, {@code media[].new}, or {@code base.at} fallback) and reorders the list
     * newest-first (index 0 = leftmost = newest submitted, index N-1 = earliest).
     */
    public static List<MediaRef> annotateNewRoundAndSortNewestFirst(
            List<MediaRef> media,
            JSONObject loadedReview,
            JSONObject loadedReviewGroup,
            JSONObject initialRawItem) {
        if (media == null || media.isEmpty()) return new ArrayList<>();

        Set<Long> newIds = new HashSet<>();
        Set<String> newUrls = new HashSet<>();
        collectNewMediaHints(loadedReview, newIds, newUrls);
        if (loadedReviewGroup != null) {
            collectNewMediaHints(loadedReviewGroup, newIds, newUrls);
            JSONArray members = loadedReviewGroup.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                collectNewMediaHints(members.optJSONObject(i), newIds, newUrls);
            }
        }
        collectNewMediaHints(initialRawItem, newIds, newUrls);

        long baseAtMs = extractReviewBaseAtMs(loadedReview == null ? null : loadedReview.optJSONObject("base"));
        if (baseAtMs <= 0L && initialRawItem != null) {
            baseAtMs = extractReviewBaseAtMs(initialRawItem.optJSONObject("review_base"));
        }
        if (baseAtMs <= 0L && loadedReviewGroup != null) {
            baseAtMs = extractReviewBaseAtMs(loadedReviewGroup.optJSONObject("base"));
            if (baseAtMs <= 0L) {
                baseAtMs = extractReviewBaseAtMs(loadedReviewGroup.optJSONObject("review_base"));
            }
            if (baseAtMs <= 0L) {
                JSONArray members = loadedReviewGroup.optJSONArray("members");
                for (int i = 0; members != null && i < members.length(); i++) {
                    JSONObject m = members.optJSONObject(i);
                    if (m == null) continue;
                    long mBase = extractReviewBaseAtMs(m.optJSONObject("base"));
                    if (mBase <= 0L) mBase = extractReviewBaseAtMs(m.optJSONObject("review_base"));
                    if (mBase > 0L && (baseAtMs <= 0L || mBase < baseAtMs)) baseAtMs = mBase;
                }
            }
        }

        List<IndexedMedia> indexed = new ArrayList<>(media.size());
        for (int i = 0; i < media.size(); i++) {
            MediaRef ref = media.get(i);
            if (ref == null) continue;
            long ts = SimpleFeedModel.parseTimestampMs(ref.createdAt);
            boolean markNew = ref.isNew
                    || (ref.mediaId > 0L && newIds.contains(ref.mediaId))
                    || newUrls.contains(ref.url)
                    || (baseAtMs > 0L && newIds.isEmpty() && newUrls.isEmpty() && ts > baseAtMs);
            indexed.add(new IndexedMedia(ref.withNew(markNew), i, ts));
        }

        // Strict total-order lexicographical comparator (newest ts -> highest mediaId -> isNew -> later index).
        indexed.sort((a, b) -> {
            int cmpTs = Long.compare(b.ts, a.ts);
            if (cmpTs != 0) return cmpTs;
            int cmpId = Long.compare(b.ref.mediaId, a.ref.mediaId);
            if (cmpId != 0) return cmpId;
            int cmpNew = Boolean.compare(b.ref.isNew, a.ref.isNew);
            if (cmpNew != 0) return cmpNew;
            return Integer.compare(b.index, a.index);
        });

        List<MediaRef> out = new ArrayList<>(indexed.size());
        for (IndexedMedia entry : indexed) {
            out.add(entry.ref);
        }
        return out;
    }

    /**
     * Deduplicates media references by normalized URL or positive {@code mediaId}, preserving
     * non-empty metadata ({@code createdAt}, {@code posterUrl}, {@code caption}, {@code isVideo},
     * {@code isNew}) from either entry instead of dropping richer fields on duplicates.
     */
    public static List<MediaRef> mergeUniqueMedia(List<MediaRef> base, List<MediaRef> extra) {
        List<MediaRef> out = new ArrayList<>();
        Map<String, Integer> byUrl = new HashMap<>();
        Map<Long, Integer> byId = new HashMap<>();
        appendMergedMedia(base, out, byUrl, byId);
        appendMergedMedia(extra, out, byUrl, byId);
        return out;
    }

    private static void appendMergedMedia(
            List<MediaRef> source,
            List<MediaRef> out,
            Map<String, Integer> byUrl,
            Map<Long, Integer> byId) {
        if (source == null || source.isEmpty()) return;
        for (MediaRef ref : source) {
            if (ref == null) continue;
            String normUrl = normalizeMediaHref(ref.url);
            if (normUrl.isEmpty()) normUrl = ref.url;
            Integer idx = !normUrl.isEmpty() ? byUrl.get(normUrl) : null;
            if (idx == null && ref.mediaId > 0L) idx = byId.get(ref.mediaId);
            if (idx == null) {
                int pos = out.size();
                out.add(ref);
                if (!normUrl.isEmpty()) byUrl.put(normUrl, pos);
                if (ref.mediaId > 0L) byId.put(ref.mediaId, pos);
                continue;
            }
            MediaRef existing = out.get(idx);
            String url = !existing.url.isEmpty() ? existing.url : ref.url;
            String caption = !existing.caption.isEmpty() ? existing.caption : ref.caption;
            boolean isVideo = existing.isVideo || ref.isVideo;
            String posterUrl = !existing.posterUrl.isEmpty() ? existing.posterUrl : ref.posterUrl;
            long mediaId = existing.mediaId > 0L ? existing.mediaId : ref.mediaId;
            String createdAt = !existing.createdAt.isEmpty() ? existing.createdAt : ref.createdAt;
            boolean isNew = existing.isNew || ref.isNew;
            MediaRef merged = new MediaRef(url, caption, isVideo, posterUrl, mediaId, createdAt, isNew);
            out.set(idx, merged);
            if (!normUrl.isEmpty()) byUrl.put(normUrl, idx);
            if (mediaId > 0L) byId.put(mediaId, idx);
        }
    }

    private static void collectNewMediaHints(JSONObject obj, Set<Long> newIds, Set<String> newUrls) {
        if (obj == null) return;
        JSONArray mediaNew = obj.optJSONArray("media_new");
        if (mediaNew != null) {
            for (int i = 0; i < mediaNew.length(); i++) {
                recordNewMediaEntry(mediaNew.opt(i), newIds, newUrls);
            }
        }
        collectFlaggedNewFromArray(obj.optJSONArray("media"), newIds, newUrls);
        collectFlaggedNewFromArray(obj.optJSONArray("attachments"), newIds, newUrls);
    }

    private static void collectFlaggedNewFromArray(JSONArray arr, Set<Long> newIds, Set<String> newUrls) {
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject m = arr.optJSONObject(i);
            if (m != null && (m.optBoolean("new", false) || m.optBoolean("is_new", false))) {
                recordNewMediaEntry(m, newIds, newUrls);
            }
        }
    }

    private static void recordNewMediaEntry(Object entry, Set<Long> newIds, Set<String> newUrls) {
        if (entry instanceof Number) {
            long id = ((Number) entry).longValue();
            if (id > 0L) newIds.add(id);
            return;
        }
        if (entry instanceof String) {
            String s = ((String) entry).trim();
            if (s.isEmpty()) return;
            if (PURE_DIGITS.matcher(s).matches()) {
                try {
                    long id = Long.parseLong(s);
                    if (id > 0L) newIds.add(id);
                } catch (NumberFormatException ignored) {}
                return;
            }
            String norm = normalizeMediaHref(s);
            if (!norm.isEmpty()) {
                newUrls.add(norm);
                long id = parseMediaIdFromUrl(norm);
                if (id > 0L) newIds.add(id);
            }
            return;
        }
        if (entry instanceof JSONObject) {
            JSONObject m = (JSONObject) entry;
            long id = m.optLong("media_id", m.optLong("id", -1L));
            String resolved = resolveMediaObjectUrl(m);
            if (!resolved.isEmpty()) {
                newUrls.add(resolved);
                if (id <= 0L) id = parseMediaIdFromUrl(resolved);
            }
            if (id > 0L) newIds.add(id);
        }
    }

    private static long extractReviewBaseAtMs(JSONObject base) {
        if (base == null) return 0L;
        if (!"review".equalsIgnoreCase(str(base, "kind"))) return 0L;
        return SimpleFeedModel.parseTimestampMs(str(base, "at"));
    }
}
