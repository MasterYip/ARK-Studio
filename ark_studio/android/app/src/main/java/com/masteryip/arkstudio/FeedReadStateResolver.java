/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.View;

import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.MediaFormat;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.TextPreview;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * Resolves live read/unread state for Home feed items (preventing stale menu labels after in-place
 * sync or optimistic mark-read) and provides safe same-origin in-app PDF attachment routing.
 */
final class FeedReadStateResolver {
    private FeedReadStateResolver() {}

    /** Resolves the freshest FeedItem attached to a card view or its parent container. */
    static SimpleFeedModel.FeedItem liveItemForView(View anchor, SimpleFeedModel.FeedItem fallback) {
        if (anchor == null) return fallback;
        SimpleFeedModel.FeedItem cur = liveItemTag(anchor);
        if (cur != null) return cur;
        android.view.ViewParent p = anchor.getParent();
        int hops = 0;
        while (p instanceof View && hops < 4) {
            cur = liveItemTag((View) p);
            if (cur != null) return cur;
            p = p.getParent();
            hops++;
        }
        return fallback;
    }

    private static SimpleFeedModel.FeedItem liveItemTag(View v) {
        Object tag = v == null ? null : v.getTag();
        if (tag instanceof ZhihuReviewCardView.LiveStateHandle) {
            return ((ZhihuReviewCardView.LiveStateHandle) tag).currentItem;
        }
        return null;
    }

    /**
     * Computes live unread state for {@code item} against {@link SimpleFeedCache}'s latest cached
     * board JSON and active optimistic-read tombstones so menus never show "标为已读" on already-read
     * review groups or units.
     */
    static boolean resolveEffectiveUnread(AccountSession session, SimpleFeedModel.FeedItem item) {
        if (item == null) return false;
        if (session == null) return item.unread;
        List<String> keys = SimpleFeedCache.collectSeenKeys(item);
        Set<String> targetKeys = new LinkedHashSet<>(keys);
        Set<String> targetUids = new LinkedHashSet<>();
        if (!item.reviewGroupId.isEmpty()) {
            targetUids.add(item.reviewGroupId);
            targetKeys.add("rg:" + item.reviewGroupId);
        }
        if (!item.unitUid.isEmpty()) {
            targetUids.add(item.unitUid);
            targetKeys.add(item.unitUid.startsWith("RG-") ? ("rg:" + item.unitUid) : ("u:" + item.unitUid));
        }
        if (!item.uid.isEmpty()) {
            targetUids.add(item.uid);
            targetKeys.add(item.uid.startsWith("RG-") ? ("rg:" + item.uid) : ("u:" + item.uid));
        }

        // 1. Check latest in-memory cached board state (updated synchronously by both
        //    markFeedItemRead, setFeedItemUnread, and background saveBoard).
        SimpleFeedCache.Snapshot snap = SimpleFeedCache.peekFast(session);
        Boolean boardState = findBoardEntryUnread(
                snap == null ? null : snap.board,
                item.projectId,
                targetKeys,
                targetUids,
                item.sessionId);
        if (boardState != null) {
            if (!boardState) return false;
            return !isOptimisticallyRead(item, targetKeys, targetUids);
        }

        // 2. Fallback to item's own flag filtered by active optimistic-read tombstones.
        if (!item.unread) return false;
        return !isOptimisticallyRead(item, targetKeys, targetUids);
    }

    private static boolean isOptimisticallyRead(
            SimpleFeedModel.FeedItem item,
            Set<String> targetKeys,
            Set<String> targetUids) {
        if (item == null) return false;
        long now = System.currentTimeMillis();
        if (item.isSession() && !item.sessionId.isEmpty()) {
            Long at = SimpleFeedCache.optimisticReadSessions.get(item.sessionId);
            if (at != null && now - at <= SimpleFeedCache.OPTIMISTIC_READ_GRACE_MS) return true;
        }
        SimpleFeedCache.ReadTombstone matched = null;
        if (targetKeys != null) {
            for (String k : targetKeys) {
                SimpleFeedCache.ReadTombstone ts = SimpleFeedCache.optimisticReadKeys.get(k);
                if (ts != null && now - ts.atMs <= SimpleFeedCache.OPTIMISTIC_READ_GRACE_MS) {
                    matched = ts;
                    break;
                }
            }
        }
        if (matched == null && targetUids != null) {
            for (String u : targetUids) {
                if (u == null || u.isEmpty()) continue;
                SimpleFeedCache.ReadTombstone ts = SimpleFeedCache.optimisticReadKeys.get(
                        u.startsWith("RG-") ? ("rg:" + u) : ("u:" + u));
                if (ts == null) ts = SimpleFeedCache.optimisticReadKeys.get(u);
                if (ts != null && now - ts.atMs <= SimpleFeedCache.OPTIMISTIC_READ_GRACE_MS) {
                    matched = ts;
                    break;
                }
            }
        }
        if (matched == null) return false;
        long itemSinceMs = item.rawItem == null ? SimpleFeedModel.parseTimestampMs(item.updatedAt)
                : Math.max(SimpleFeedModel.parseTimestampMs(item.rawItem.optString("since", "")),
                        SimpleFeedModel.parseTimestampMs(item.rawItem.optString("review_since", "")));
        return !(itemSinceMs > 0L && matched.seenSinceMs > 0L && itemSinceMs > matched.seenSinceMs + 1000L);
    }

    /** Pure-JSON lookup testable on JVM without Android framework dependencies. */
    static Boolean findBoardEntryUnread(
            JSONObject board,
            String projectId,
            Set<String> targetKeys,
            Set<String> targetUids,
            String targetSessionId) {
        if (board == null) return null;
        JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return null;
        String projFilter = projectId == null ? "" : projectId.trim();
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            if (!projFilter.isEmpty() && !projFilter.equals(p.optString("id", "").trim())) {
                continue;
            }
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            java.util.Iterator<String> gKeys = groups.keys();
            while (gKeys.hasNext()) {
                JSONArray arr = groups.optJSONArray(gKeys.next());
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject it = arr.optJSONObject(j);
                    if (it == null) continue;
                    if (matchesEntry(it, targetKeys, targetUids, targetSessionId)) {
                        return it.optBoolean("new", false) || it.optBoolean("unread", false);
                    }
                }
            }
        }
        return null;
    }

    private static boolean matchesEntry(
            JSONObject it,
            Set<String> targetKeys,
            Set<String> targetUids,
            String targetSessionId) {
        String key = it.optString("key", "").trim();
        if (!key.isEmpty() && targetKeys.contains(key)) return true;
        String id = it.optString("id", "").trim();
        if (!id.isEmpty()) {
            if (targetSessionId != null && !targetSessionId.isEmpty() && targetSessionId.equals(id)) return true;
            if (targetUids.contains(id) || targetKeys.contains("rg:" + id) || targetKeys.contains("u:" + id)) return true;
        }
        String uid = it.optString("uid", "").trim();
        if (!uid.isEmpty()) {
            if (targetUids.contains(uid) || targetKeys.contains("u:" + uid) || targetKeys.contains("rg:" + uid)) return true;
        }
        JSONArray keys = it.optJSONArray("keys");
        for (int i = 0; keys != null && i < keys.length(); i++) {
            String kk = keys.optString(i, "").trim();
            if (!kk.isEmpty() && targetKeys.contains(kk)) return true;
        }
        return false;
    }

    /** Extracts a same-origin relative path (e.g. {@code /api/media/12/raw}) for {@link AttachmentActivity}. */
    static String relativeServerPath(String serverUrl, String absOrRelUrl) {
        return com.masteryip.arkstudio.model.PdfRouting.relativeServerPath(serverUrl, absOrRelUrl);
    }

    /** Returns true when a file extension/name is previewable in-app by {@link AttachmentActivity}. */
    static boolean isInAppDocumentHint(String url, String name, String ext) {
        if (MediaFormat.isPdfHint("", url, ext) || MediaFormat.isPdfHint("", name, ext)) {
            return true;
        }
        String[] hints = {ext, name, url};
        if (TextPreview.hasBinaryHint("", hints) && !TextPreview.hasKnownTextHint(hints)) {
            return false;
        }
        // Unknown / no extension: let AttachmentActivity sniff the content; binary payloads above
        // keep the external open/download route.
        return true;
    }

    /**
     * Routes a JSON media item directly through {@link #openNonMediaAttachment} when it is not an
     * image or video (e.g. PDF or document attachment in {@code ReviewUi} / {@code ResearchDetail}).
     */
    static boolean openMediaItemIfNonMedia(BaseActivity host, JSONObject media, String absUrl) {
        if (host == null || media == null || absUrl == null || absUrl.trim().isEmpty()) return false;
        String kind = media.optString("kind", "");
        String previewKind = media.optString("preview_kind", "");
        String mime = media.optString("mime", "");
        if (mime.isEmpty()) mime = media.optString("mime_type", "");
        if (mime.isEmpty()) mime = media.optString("content_type", "");
        String caption = media.optString("caption", "");
        if (caption.isEmpty()) caption = media.optString("title", "");
        String filename = media.optString("filename", "");
        if (filename.isEmpty()) filename = media.optString("name", "");
        String nameHint = !filename.isEmpty() ? filename : caption;
        if (!com.masteryip.arkstudio.model.PdfRouting.isNonMediaAttachment(
                media.optBoolean("is_image", false), kind, previewKind, mime, absUrl, nameHint)) {
            return false;
        }
        String displayTitle = !caption.isEmpty() ? caption : (!filename.isEmpty() ? filename : absUrl);
        String downloadName = !filename.isEmpty() ? filename : displayTitle;
        String ext = com.masteryip.arkstudio.model.PdfRouting.extractExtensionHint(filename, caption, absUrl, mime);
        String resolvedKind = MediaFormat.isPdfHint(mime, downloadName, ext)
                ? "pdf"
                : (com.masteryip.arkstudio.model.HtmlPreview.isHtmlHint(mime, downloadName, ext)
                        ? "html" : (kind.isEmpty() ? "file" : kind));
        openNonMediaAttachment(host, absUrl, displayTitle, downloadName, resolvedKind, ext, host.activeMediaProjectId());
        return true;
    }

    /** Routes a graph/map WebView {@code media} event to PDF/HTML attachment viewer or {@link MediaActivity}. */
    static void openMediaEvent(BaseActivity host, JSONObject event) {
        if (host == null || event == null) return;
        String url = event.optString("url", "");
        if (!(url.startsWith("/api/media/") || url.startsWith("http://") || url.startsWith("https://"))) return;
        String cap = event.optString("caption", "");
        String kind = event.optString("kind", "");
        int mode = com.masteryip.arkstudio.model.PdfRouting.classifyMediaViewerMode(kind, url, cap);
        if (mode == com.masteryip.arkstudio.model.PdfRouting.MODE_PDF) {
            openNonMediaAttachment(host, Links.absolute(host, url), cap, cap, "pdf", "PDF", host.activeMediaProjectId());
        } else if (mode == com.masteryip.arkstudio.model.PdfRouting.MODE_HTML) {
            openNonMediaAttachment(host, Links.absolute(host, url), cap, cap, "html", "HTML", host.activeMediaProjectId());
        } else {
            host.startActivity(MediaActivity.intent(host, url, cap, kind));
        }
    }

    /**
     * Opens PDF and text/Markdown/code attachments directly inside {@link AttachmentActivity} when
     * hosted on the paired ARK server; falls back to {@link MediaDownload#openWith} for binary or
     * external files.
     */
    static void openNonMediaAttachment(
            BaseActivity host,
            String absUrl,
            String displayTitle,
            String downloadCaption,
            String resolvedKind,
            String ext,
            String projectId) {
        if (host == null || absUrl == null || absUrl.isEmpty()) return;
        boolean inApp = isInAppDocumentHint(absUrl, displayTitle, ext)
                || isInAppDocumentHint(absUrl, downloadCaption, ext);
        if (inApp && host.session != null) {
            String rel = relativeServerPath(host.session.serverUrl, absUrl);
            if (!rel.isEmpty()) {
                String name = (displayTitle != null && !displayTitle.isEmpty()) ? displayTitle : downloadCaption;
                String filename = (downloadCaption != null && !downloadCaption.isEmpty()) ? downloadCaption : displayTitle;
                host.startActivity(AttachmentActivity.intent(host, rel, name, projectId, filename, ext));
                return;
            }
        }
        MediaDownload.openWith(host, absUrl, downloadCaption, resolvedKind, projectId);
    }
}
