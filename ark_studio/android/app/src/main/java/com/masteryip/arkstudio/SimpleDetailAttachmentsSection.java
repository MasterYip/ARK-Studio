/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.net.URLDecoder;
import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * Attachment collection, metadata extraction, and row rendering controller for
 * {@link SimpleFeedDetailActivity} (extracted in T-0454).
 */
final class SimpleDetailAttachmentsSection {
    private SimpleDetailAttachmentsSection() {}

    static final class AttachmentInfo {
        final long id;
        final String absUrl;
        final String cleanFileName;
        final String displayTitle;
        final String downloadCaption;
        final String mediaRef;
        final String resolvedKind;
        final String ext;
        final String posterUrl;
        final boolean isImage;
        final boolean isVideo;
        final long createdAtMs;
        final int order;

        AttachmentInfo(long id, String absUrl, String cleanFileName,
                       String displayTitle, String downloadCaption, String mediaRef,
                       String resolvedKind, String ext, String posterUrl,
                       boolean isImage, boolean isVideo, long createdAtMs, int order) {
            this.id = id;
            this.absUrl = absUrl;
            this.cleanFileName = cleanFileName;
            this.displayTitle = displayTitle;
            this.downloadCaption = downloadCaption;
            this.mediaRef = mediaRef;
            this.resolvedKind = resolvedKind;
            this.ext = ext;
            this.posterUrl = posterUrl;
            this.isImage = isImage;
            this.isVideo = isVideo;
            this.createdAtMs = createdAtMs;
            this.order = order;
        }

        String subtitle(Context c) {
            String typeLabel = !ext.isEmpty()
                    ? ext
                    : Labels.of(c, resolvedKind.isEmpty() ? "file" : resolvedKind);
            StringBuilder sb = new StringBuilder();
            if (!mediaRef.isEmpty()) sb.append(mediaRef);
            if (!typeLabel.isEmpty()) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(typeLabel);
            }
            if (!cleanFileName.isEmpty() && !cleanFileName.equals(displayTitle)) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(cleanFileName);
            }
            String ago = Fmt.ago(c, createdAtMs);
            if (!ago.isEmpty()) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(ago);
            }
            return sb.toString();
        }
    }

    static List<AttachmentInfo> collect(SimpleFeedDetailActivity host) {
        JSONArray raw = host.loadedUnit != null ? host.loadedUnit.optJSONArray("media") : null;
        if (raw == null && host.loadedReviewGroup != null) {
            JSONArray combined = new JSONArray();
            Set<String> seenIds = new LinkedHashSet<>();
            JSONArray members = host.loadedReviewGroup.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                for (String key : new String[]{"media", "attachments"}) {
                    JSONArray mm = m.optJSONArray(key);
                    for (int j = 0; mm != null && j < mm.length(); j++) {
                        JSONObject item = mm.optJSONObject(j);
                        if (item == null) continue;
                        long id = item.optLong("id", 0L);
                        String dedup = id > 0 ? ("id:" + id) : item.optString("raw_url", item.optString("url", ""));
                        if (dedup.isEmpty() || seenIds.add(dedup)) {
                            combined.put(item);
                        }
                    }
                }
            }
            if (combined.length() > 0) raw = combined;
        }
        if ((raw == null || raw.length() == 0) && !host.loadedAutoGroupMembers.isEmpty()) {
            JSONArray combined = new JSONArray();
            Set<String> seenIds = new LinkedHashSet<>();
            for (JSONObject m : host.loadedAutoGroupMembers) {
                if (m == null) continue;
                for (String key : new String[]{"media", "attachments"}) {
                    JSONArray mm = m.optJSONArray(key);
                    for (int j = 0; mm != null && j < mm.length(); j++) {
                        JSONObject item = mm.optJSONObject(j);
                        if (item == null) continue;
                        long id = item.optLong("id", 0L);
                        String dedup = id > 0 ? ("id:" + id) : item.optString("raw_url", item.optString("url", ""));
                        if (dedup.isEmpty() || seenIds.add(dedup)) {
                            combined.put(item);
                        }
                    }
                }
            }
            if (combined.length() > 0) raw = combined;
        }
        if ((raw == null || raw.length() == 0) && host.loadedReview != null) {
            raw = host.loadedReview.optJSONArray("media");
            if (raw == null || raw.length() == 0) {
                raw = host.loadedReview.optJSONArray("attachments");
            }
        }
        if ((raw == null || raw.length() == 0) && host.loadedUnit == null && host.initialRawItem != null) {
            raw = host.initialRawItem.optJSONArray("media");
            if (raw == null || raw.length() == 0) {
                raw = host.initialRawItem.optJSONArray("attachments");
            }
        }
        List<AttachmentInfo> out = new ArrayList<>();
        if (raw == null || raw.length() == 0) return out;
        for (int i = 0; i < raw.length(); i++) {
            JSONObject item = raw.optJSONObject(i);
            AttachmentInfo info = parseItem(host, item, i);
            if (info != null) out.add(info);
        }
        if (host.commentSortMode == SimpleCommentModel.SortMode.LATEST && out.size() > 1) {
            out.sort((a, b) -> {
                if (a.createdAtMs != b.createdAtMs && (a.createdAtMs > 0L || b.createdAtMs > 0L)) {
                    return Long.compare(b.createdAtMs, a.createdAtMs);
                }
                if (a.id != b.id && (a.id > 0L || b.id > 0L)) {
                    return Long.compare(b.id, a.id);
                }
                return Integer.compare(b.order, a.order);
            });
        }
        return out;
    }

    static AttachmentInfo parseItem(SimpleFeedDetailActivity host, JSONObject item, int order) {
        if (item == null) return null;
        long id = item.optLong("id", 0L);
        String rawField = safe(item.optString("raw_url", ""));
        String urlField = safe(item.optString("url", ""));
        if (urlField.isEmpty()) urlField = safe(item.optString("src", ""));
        if (urlField.isEmpty()) urlField = safe(item.optString("href", ""));
        String candidateUrl = !rawField.isEmpty() ? rawField
                : (!urlField.isEmpty() ? urlField : (id > 0 ? "/api/media/" + id + "/raw" : ""));
        if (candidateUrl.isEmpty()) return null;
        String absUrl = Links.absolute(host, candidateUrl);
        if (absUrl.isEmpty()) return null;

        String kind = safe(item.optString("kind", ""));
        String previewKind = safe(item.optString("preview_kind", ""));
        String mime = safe(item.optString("mime", ""));
        if (mime.isEmpty()) mime = safe(item.optString("mime_type", ""));
        if (mime.isEmpty()) mime = safe(item.optString("content_type", ""));
        String caption = safe(item.optString("caption", ""));
        if (caption.isEmpty()) caption = safe(item.optString("title", ""));
        String cleanFileName = extractCleanFileName(item, urlField, rawField);
        String nameHint = !cleanFileName.isEmpty() ? cleanFileName : (!urlField.isEmpty() ? urlField : caption);

        String mimeLower = mime.toLowerCase(Locale.ROOT);
        boolean isImage = item.optBoolean("is_image", false)
                || "image".equalsIgnoreCase(kind)
                || mimeLower.startsWith("image/")
                || SimpleFeedModel.isImageMedia(kind, previewKind, mime, nameHint);
        boolean isVideo = !isImage && (MediaActivity.isVideo(kind, absUrl)
                || MediaActivity.isVideo(kind, nameHint)
                || mimeLower.startsWith("video/")
                || SimpleFeedModel.isVideoMedia(kind, previewKind, mime, caption));

        String mediaRef = id > 0 ? "media:" + id : MediaDownload.extractMediaRef(absUrl);
        if (mediaRef.isEmpty()) mediaRef = MediaDownload.extractMediaRef(rawField);
        if (mediaRef.isEmpty()) mediaRef = MediaDownload.extractMediaRef(urlField);

        String resolvedKind = isImage ? "image" : (isVideo ? "video" : (kind.isEmpty() ? "file" : kind));
        String displayTitle = !caption.isEmpty() ? caption
                : (!cleanFileName.isEmpty() ? cleanFileName
                : (!mediaRef.isEmpty() ? mediaRef : Labels.of(host, resolvedKind)));
        String downloadCaption = !cleanFileName.isEmpty() ? cleanFileName : displayTitle;
        String ext = extractExtension(cleanFileName, caption, urlField, mime);
        String posterUrl = safe(item.optString("poster_url", ""));
        if (posterUrl.isEmpty()) posterUrl = safe(item.optString("thumbnail_url", ""));
        if (posterUrl.isEmpty()) posterUrl = safe(item.optString("thumb_url", ""));

        String createdRaw = safe(item.optString("created_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safe(item.optString("uploaded_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safe(item.optString("updated_at", ""));
        if (createdRaw.isEmpty()) createdRaw = safe(item.optString("at", ""));
        long createdAtMs = SimpleFeedModel.parseTimestampMs(createdRaw);

        return new AttachmentInfo(id, absUrl, cleanFileName, displayTitle, downloadCaption,
                mediaRef, resolvedKind, ext, posterUrl, isImage, isVideo, createdAtMs, order);
    }

    private static String extractCleanFileName(JSONObject item, String urlField, String rawField) {
        String direct = safe(item.optString("filename", ""));
        if (direct.isEmpty()) direct = safe(item.optString("name", ""));
        if (!direct.isEmpty()) return MediaDownload.stripUuidPrefix(direct);
        String tail = decodedUrlTail(urlField);
        if (tail.isEmpty()) tail = decodedUrlTail(rawField);
        return tail.isEmpty() ? "" : MediaDownload.stripUuidPrefix(tail);
    }

    private static String decodedUrlTail(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        String clean = url.trim();
        int q = clean.indexOf('?');
        if (q >= 0) clean = clean.substring(0, q);
        int h = clean.indexOf('#');
        if (h >= 0) clean = clean.substring(0, h);
        int slash = clean.lastIndexOf('/');
        String tail = slash >= 0 && slash + 1 < clean.length() ? clean.substring(slash + 1) : clean;
        if (tail.isEmpty() || "raw".equalsIgnoreCase(tail) || "download".equalsIgnoreCase(tail)) return "";
        try {
            tail = URLDecoder.decode(tail, "UTF-8");
        } catch (Exception ignored) {}
        return tail.trim();
    }

    private static String extractExtension(String fileName, String caption, String urlField, String mime) {
        String[] candidates = {fileName, caption, decodedUrlTail(urlField)};
        for (String c : candidates) {
            if (c == null || c.isEmpty()) continue;
            int dot = c.lastIndexOf('.');
            if (dot > 0 && dot < c.length() - 1) {
                String ext = c.substring(dot + 1).trim();
                if (ext.length() >= 1 && ext.length() <= 6 && ext.matches("[A-Za-z0-9]+")) {
                    return ext.toUpperCase(Locale.ROOT);
                }
            }
        }
        String cleanMime = MediaDownload.cleanMime(mime);
        switch (cleanMime) {
            case "application/vnd.android.package-archive": return "APK";
            case "application/pdf": return "PDF";
            case "application/zip": return "ZIP";
            case "application/json": return "JSON";
            case "text/markdown": return "MD";
            case "text/plain": return "TXT";
            case "text/csv": return "CSV";
            case "image/svg+xml": return "SVG";
            default: return "";
        }
    }

    static AttachmentInfo findById(SimpleFeedDetailActivity host, long mediaId) {
        if (mediaId <= 0) return null;
        for (AttachmentInfo info : collect(host)) {
            if (info.id == mediaId || ("media:" + mediaId).equals(info.mediaRef)) {
                return info;
            }
        }
        return null;
    }

    static View buildSection(SimpleFeedDetailActivity host, List<AttachmentInfo> attachments) {
        LinearLayout section = Ui.column(host);

        LinearLayout header = Ui.row(host);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(Ui.label(host, host.getString(R.string.simple_detail_attachments),
                14.5f, ZhihuReviewCardView.zhihuTitle(host), true), Ui.lp(Ui.WRAP, Ui.WRAP));
        TextView countBadge = Ui.oneLine(Ui.mediumLabel(host, String.valueOf(attachments.size()),
                11.5f, ZhihuReviewCardView.zhihuBlue(host)));
        countBadge.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(host), 0, host, 999));
        countBadge.setPadding(Ui.dp(host, 7), Ui.dp(host, 1.5f), Ui.dp(host, 7), Ui.dp(host, 1.5f));
        header.addView(countBadge, Ui.margins(host, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        header.addView(new View(host), Ui.lp(0, 1, 1f));
        if (attachments.size() > 1) {
            header.addView(host.buildCommentSortToggle(), Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        section.addView(header, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        appendRows(host, section, attachments);
        return section;
    }

    static void appendRows(
            SimpleFeedDetailActivity host,
            LinearLayout section,
            List<AttachmentInfo> attachments) {
        String projScope = host.effectiveProjectId();
        for (int i = 0; i < attachments.size(); i++) {
            final AttachmentInfo info = attachments.get(i);
            LinearLayout row = Ui.row(host);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(host), Ui.border(host), host, 10));
            row.setPadding(Ui.dp(host, 8), Ui.dp(host, 8), Ui.dp(host, 4), Ui.dp(host, 8));

            FrameLayout thumbBox = new FrameLayout(host);
            thumbBox.setClipToOutline(true);
            if (info.isImage) {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 6));
                ImageView thumb = new ImageView(host);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setContentDescription(info.displayTitle);
                thumbBox.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                Images.loadForProject(host, host.api, host.session, projScope, info.absUrl, 240, thumb);
            } else if (info.isVideo) {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 6));
                ImageView thumb = new ImageView(host);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setBackground(ZhihuReviewCardView.videoTileGradient(host));
                thumb.setContentDescription(info.displayTitle);
                thumbBox.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                String poster = !info.posterUrl.isEmpty() ? info.posterUrl : Images.videoThumbUrl(info.absUrl);
                if (!poster.isEmpty()) {
                    Images.loadForProject(host, host.api, host.session, projScope,
                            Links.absolute(host, poster), 240, thumb);
                }
                FrameLayout playCircle = new FrameLayout(host);
                GradientDrawable circle = new GradientDrawable();
                circle.setShape(GradientDrawable.OVAL);
                circle.setColor(0xA60F172A);
                playCircle.setBackground(circle);
                ImageView playIcon = new ImageView(host);
                playIcon.setImageResource(R.drawable.ic_web_play);
                playIcon.setColorFilter(Color.WHITE);
                playIcon.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
                int pPad = Ui.dp(host, 4);
                playIcon.setPadding(pPad, pPad, pPad, pPad);
                playCircle.addView(playIcon, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                thumbBox.addView(playCircle, new FrameLayout.LayoutParams(
                        Ui.dp(host, 20), Ui.dp(host, 20), Gravity.CENTER));
            } else if (!info.ext.isEmpty()) {
                int badgeFg;
                int badgeBg;
                if ("APK".equals(info.ext)) {
                    badgeFg = Ui.ok(host);
                    badgeBg = Ui.okSoft(host);
                } else if ("PDF".equals(info.ext)) {
                    badgeFg = Ui.warn(host);
                    badgeBg = Ui.warnSoft(host);
                } else {
                    badgeFg = ZhihuReviewCardView.zhihuBlue(host);
                    badgeBg = ZhihuReviewCardView.zhihuBlueSoft(host);
                }
                thumbBox.setBackground(Ui.rounded(badgeBg, 0, host, 6));
                String badgeText = info.ext.length() > 4 ? info.ext.substring(0, 4) : info.ext;
                TextView extBadge = Ui.oneLine(Ui.label(host, badgeText, 10.5f, badgeFg, true));
                extBadge.setGravity(Gravity.CENTER);
                extBadge.setLetterSpacing(0.03f);
                thumbBox.addView(extBadge, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            } else {
                thumbBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 6));
                ImageView fileIcon = new ImageView(host);
                fileIcon.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
                fileIcon.setImageResource(R.drawable.ic_web_overview);
                fileIcon.setColorFilter(ZhihuReviewCardView.zhihuMuted(host));
                int fPad = Ui.dp(host, 8);
                fileIcon.setPadding(fPad, fPad, fPad, fPad);
                fileIcon.setContentDescription(info.displayTitle);
                thumbBox.addView(fileIcon, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            }
            row.addView(thumbBox, Ui.margins(host, Ui.dp(host, 48), Ui.dp(host, 36), 0, 0, 10, 0));

            LinearLayout textCol = Ui.column(host);
            TextView titleTv = Ui.oneLine(Ui.mediumLabel(host, info.displayTitle, 13.5f,
                    ZhihuReviewCardView.zhihuTitle(host)));
            titleTv.setEllipsize(TextUtils.TruncateAt.END);
            textCol.addView(titleTv, Ui.lp(Ui.MATCH, Ui.WRAP));

            String subText = info.subtitle(host);
            if (!subText.isEmpty()) {
                TextView subTv = Ui.oneLine(Ui.label(host, subText, 11.5f,
                        ZhihuReviewCardView.zhihuMuted(host), false));
                subTv.setEllipsize(TextUtils.TruncateAt.END);
                textCol.addView(subTv, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
            }
            row.addView(textCol, Ui.lp(0, Ui.WRAP, 1));

            Runnable openRunnable = () -> {
                if (info.isImage || info.isVideo) {
                    host.startActivity(MediaActivity.intent(
                            host, info.absUrl, info.displayTitle,
                            info.isImage ? "image" : "video", projScope));
                } else {
                    FeedReadStateResolver.openNonMediaAttachment(
                            host, info.absUrl, info.displayTitle, info.downloadCaption,
                            info.resolvedKind, info.ext, projScope);
                }
            };

            Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(openRunnable));
            MediaMenu.attach(host, row, info.absUrl, info.downloadCaption, info.resolvedKind,
                    info.mediaRef, true, openRunnable, null, projScope);

            ImageView downloadBtn = actionIcon(host,
                    R.drawable.ic_web_download,
                    ZhihuReviewCardView.zhihuBlue(host),
                    host.getString(R.string.media_action_download),
                    v -> MediaDownload.download(
                            host, info.absUrl, info.downloadCaption, info.resolvedKind, projScope));
            row.addView(downloadBtn, Ui.lp(Ui.dp(host, 36), Ui.dp(host, 36)));

            ImageView moreBtn = actionIcon(host,
                    R.drawable.ic_web_more,
                    ZhihuReviewCardView.zhihuMuted(host),
                    host.getString(R.string.media_action_more),
                    v -> MediaMenu.show(host, new MediaMenu.Item(
                            info.absUrl, info.downloadCaption, info.resolvedKind, info.mediaRef,
                            true, openRunnable, null, projScope)));
            row.addView(moreBtn, Ui.lp(Ui.dp(host, 36), Ui.dp(host, 36)));

            section.addView(row, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, i < attachments.size() - 1 ? 7 : 0));
        }
    }

    private static ImageView actionIcon(
            SimpleFeedDetailActivity host,
            int iconRes,
            int tint,
            String desc,
            View.OnClickListener click) {
        ImageView view = new ImageView(host);
        view.setImageResource(iconRes);
        view.setColorFilter(tint);
        view.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int pad = Ui.dp(host, 9);
        view.setPadding(pad, pad, pad, pad);
        view.setContentDescription(desc);
        view.setTooltipText(desc);
        Ui.clickable(view, click);
        return view;
    }

    private static String safe(String v) {
        return v == null || "null".equals(v) ? "" : v.trim();
    }
}
