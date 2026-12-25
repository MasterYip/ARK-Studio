/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.view.View;
import android.view.ViewGroup;
import android.widget.ImageView;

import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.ReviewNote;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Simple-Mode-isolated Markdown image loader, link router, and DOM/native anchor scroll navigator
 * for {@link SimpleFeedDetailActivity} (extracted in T-0454).
 */
final class SimpleDetailLinkNavigator {
    private SimpleDetailLinkNavigator() {}

    private static final Pattern UNIT_REF = Pattern.compile(
            "^(?:unit:)?(?:(prj_[A-Za-z0-9]+)/)?([A-Za-z]{1,8}-\\d{1,10})$");
    private static final Pattern SESSION_LINK_REF = Pattern.compile(
            "^(?:session:)?(s_\\d{14}[0-9a-f]{6})$");

    static void loadMarkdownImage(
            SimpleFeedDetailActivity host,
            String href,
            String caption,
            ImageView target) {
        if (href == null || href.trim().isEmpty()) return;
        String value = href.trim();
        String url;
        if (value.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            ReviewNote.Anchor anchor = ReviewNote.parse(value);
            if (anchor == null) return;
            url = Links.absolute(host, "/api/media/" + anchor.media + "/raw");
        } else if (value.startsWith("/") || value.startsWith("http://") || value.startsWith("https://")) {
            url = Links.absolute(host, value);
        } else {
            return;
        }
        String projScope = host.effectiveProjectId();
        boolean isVid = SimpleFeedModel.isVideoUrl("", url) || SimpleFeedModel.isVideoUrl("", caption);
        if (!isVid) {
            Images.loadForProject(host, host.api, host.session, projScope, url, 1024, target);
        }
        String kind = isVid ? "video" : "image";
        String ref = value.matches("media:[0-9]{1,18}") ? value : MediaDownload.extractMediaRef(url);
        View imgHost = target.getParent() instanceof View ? (View) target.getParent() : target;
        Runnable openPreview = com.masteryip.arkstudio.ui.Async.start(host, MediaActivity.intent(host, url, caption, kind, projScope));
        Ui.clickable(imgHost, com.masteryip.arkstudio.ui.Async.click(openPreview));
        MediaMenu.attach(host, imgHost, url, caption, kind, ref, true, openPreview, null, projScope);
    }

    /**
     * Handles inline Markdown links strictly within Simple Mode so tapping links never bounces out
     * into Full Mode {@link NodeActivity}, {@link ResearchActivity}, or {@link WorkspaceMenu}.
     */
    static void handleLink(SimpleFeedDetailActivity host, String href) {
        if (href == null || href.trim().isEmpty()) return;
        String value = href.trim();
        String projScope = host.effectiveProjectId();
        if (value.matches("media:[0-9]{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?")) {
            ReviewNote.Anchor media = ReviewNote.parse(value);
            if (media == null) return;
            SimpleDetailAttachmentsSection.AttachmentInfo matched =
                    SimpleDetailAttachmentsSection.findById(host, media.media);
            if (matched != null) {
                if (media.start < 0 && !matched.isImage && !matched.isVideo) {
                    FeedReadStateResolver.openNonMediaAttachment(
                            host, matched.absUrl, matched.displayTitle, matched.downloadCaption,
                            matched.resolvedKind, matched.ext, projScope);
                    return;
                }
                Intent in = MediaActivity.intent(host, matched.absUrl, matched.displayTitle,
                        (media.start >= 0 || matched.isVideo) ? "video" : "image", projScope);
                if (media.start >= 0) {
                    in.putExtra(MediaActivity.EXTRA_START_MS, (int) Math.round(media.start * 1000));
                    in.putExtra(MediaActivity.EXTRA_END_MS, media.end < 0 ? 0 : (int) Math.round(media.end * 1000));
                }
                host.startActivity(in);
                return;
            }
            String path = "/api/media/" + media.media + "/raw";
            if (media.start >= 0) {
                Intent in = MediaActivity.intent(host, host.api.url(path), value, "video", projScope);
                in.putExtra(MediaActivity.EXTRA_START_MS, (int) Math.round(media.start * 1000));
                in.putExtra(MediaActivity.EXTRA_END_MS, media.end < 0 ? 0 : (int) Math.round(media.end * 1000));
                host.startActivity(in);
            } else {
                host.startActivity(AttachmentActivity.intent(host, path, "media-" + media.media, projScope));
            }
            return;
        }
        com.masteryip.arkstudio.model.PdfRouting.SimpleLinkAction apiAction =
                com.masteryip.arkstudio.model.PdfRouting.resolveServerApiLink(
                        host.session == null ? "" : host.session.serverUrl, value, projScope);
        if (apiAction != null) {
            String actionProj = apiAction.projectId.isEmpty() ? projScope : apiAction.projectId;
            if (apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_MEDIA_RAW) {
                if (apiAction.mediaId > 0) {
                    SimpleDetailAttachmentsSection.AttachmentInfo matched =
                            SimpleDetailAttachmentsSection.findById(host, apiAction.mediaId);
                    if (matched != null) {
                        if (!matched.isImage && !matched.isVideo) {
                            FeedReadStateResolver.openNonMediaAttachment(
                                    host, matched.absUrl, matched.displayTitle, matched.downloadCaption,
                                    matched.resolvedKind, matched.ext, actionProj);
                        } else {
                            host.startActivity(MediaActivity.intent(
                                    host, matched.absUrl, matched.displayTitle,
                                    matched.isVideo ? "video" : "image", actionProj));
                        }
                        return;
                    }
                }
                if (SimpleFeedModel.isVideoUrl("", apiAction.relativePath)) {
                    host.startActivity(MediaActivity.intent(
                            host, host.api.url(apiAction.relativePath), apiAction.title, "video", actionProj));
                } else if (SimpleFeedModel.isImageMedia("", "", "", apiAction.relativePath)) {
                    host.startActivity(MediaActivity.intent(
                            host, host.api.url(apiAction.relativePath), apiAction.title, "image", actionProj));
                } else {
                    host.startActivity(AttachmentActivity.intent(
                            host, apiAction.relativePath, apiAction.title, actionProj,
                            apiAction.filename, apiAction.ext));
                }
                return;
            }
            if (apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_ATTACHMENT) {
                host.startActivity(AttachmentActivity.intent(
                        host, apiAction.relativePath, apiAction.title, actionProj,
                        apiAction.filename, apiAction.ext));
                return;
            }
            if (apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_MEDIA_IMAGE
                    || apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_MEDIA_VIDEO) {
                host.startActivity(MediaActivity.intent(
                        host, host.api.url(apiAction.relativePath), apiAction.title,
                        apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_MEDIA_VIDEO
                                ? "video" : "image",
                        actionProj));
                return;
            }
            if (apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_WORKSPACE_TREE
                    || apiAction.type == com.masteryip.arkstudio.model.PdfRouting.LINK_WORKSPACE_PREVIEW) {
                Intent ws = apiAction.runId.isEmpty()
                        ? WorkspaceFilesActivity.intent(host)
                        : WorkspaceFilesActivity.forRun(host, apiAction.runId);
                ws.putExtra("path", apiAction.targetPath);
                ws.putExtra("preview", apiAction.type
                        == com.masteryip.arkstudio.model.PdfRouting.LINK_WORKSPACE_PREVIEW);
                host.startActivity(ws);
                return;
            }
        }
        if (SimpleFeedModel.isImageMedia("", "", "", value) || SimpleFeedModel.isVideoMedia("", "", "", value)) {
            String absUrl = Links.absolute(host, value);
            String kind = SimpleFeedModel.isVideoMedia("", "", "", absUrl) ? "video" : "image";
            host.startActivity(MediaActivity.intent(host, absUrl, host.initialTitle, kind, projScope));
            return;
        }
        Matcher sessionMatch = SESSION_LINK_REF.matcher(value);
        if (sessionMatch.matches()) {
            String sid = sessionMatch.group(1);
            String projDisplay = host.targetProjectName.isEmpty() ? host.session.projectName : host.targetProjectName;
            SimpleFeedPage.openAuthorDialog(host, host.effectiveProjectId(), projDisplay, sid, "", sid);
            return;
        }
        String lowerVal = value.toLowerCase(Locale.ROOT);
        if (lowerVal.startsWith("file:") || lowerVal.startsWith("task:")) {
            ExternalLinks.filePath(host, value);
            return;
        }
        String stripped = value.startsWith("unit:") ? value.substring(5) : value;
        int hash = stripped.indexOf('#');
        String baseRef = hash > 0 ? stripped.substring(0, hash) : stripped;
        Matcher unit = UNIT_REF.matcher(baseRef);
        if (unit.matches()) {
            String crossProject = unit.group(1) == null ? "" : unit.group(1).trim();
            String linkedUid = unit.group(2);
            String destProjId = crossProject.isEmpty() ? host.targetProjectId : crossProject;
            String destProjName = crossProject.isEmpty() ? host.targetProjectName : crossProject;
            boolean sameProject = crossProject.isEmpty() || crossProject.equals(host.effectiveProjectId());
            if (SimpleFeedDetailActivity.isReviewGroupRef(linkedUid)) {
                if (!sameProject || !linkedUid.equalsIgnoreCase(host.reviewGroupId)) {
                    host.startActivity(SimpleFeedDetailActivity.intentForReviewGroup(
                            host, destProjId, destProjName, linkedUid, linkedUid, ""));
                }
                return;
            }
            if (sameProject && linkedUid.equalsIgnoreCase(host.unitUid)) {
                if (hash > 0) scrollToAnchor(host, stripped.substring(hash + 1));
                return;
            }
            Intent next = SimpleFeedDetailActivity.intentForUnit(
                    host, destProjId, destProjName, linkedUid, linkedUid, "");
            if (hash > 0) {
                CrossProjectUnitResolver.attachNavigationExtras(next, stripped.substring(hash + 1), null);
            }
            host.startActivity(next);
            return;
        }
        if (value.startsWith("#") && !value.startsWith("#/")) {
            scrollToAnchor(host, value.substring(1));
            return;
        }
        if (lowerVal.startsWith("mailto:")) {
            ExternalLinks.mail(host, value);
            return;
        }
        if (!value.startsWith("http://") && !value.startsWith("https://")
                && !value.startsWith("/") && !value.startsWith("#") && !value.startsWith("?")) {
            String bareWeb = Markdown.standaloneWebUrl(value);
            if (!bareWeb.isEmpty()) value = bareWeb;
        }
        if (value.startsWith("http://") || value.startsWith("https://")) {
            ExternalLinks.browser(host, value);
        }
    }

    static void scrollToAnchor(SimpleFeedDetailActivity host, String id) {
        if (id == null || id.trim().isEmpty()) return;
        String cleanId = id.trim();
        View target = host.content.findViewWithTag(MarkdownView.ANCHOR_TAG + cleanId);
        if (target == null) {
            String slugged = ReviewNote.slug(cleanId);
            if (!slugged.isEmpty()) {
                target = host.content.findViewWithTag(MarkdownView.ANCHOR_TAG + slugged);
            }
        }
        if (target == null) {
            target = findAnchorViewIgnoreCase(host.content, cleanId);
        }
        if (target != null) {
            final View found = target;
            host.scroll.post(() -> {
                int y = 0;
                for (View v = found; v != null && v != host.content; v = (View) v.getParent()) y += v.getTop();
                host.scroll.smoothScrollTo(0, Math.max(0, y - Ui.dp(host, 20)));
            });
            return;
        }
        RichDocumentView richDoc = findRichDocumentView(host.content);
        if (richDoc != null) {
            richDoc.findAnchorOffsetPx(cleanId, offsetPx -> {
                if (offsetPx >= 0 && !host.isFinishing() && !host.isDestroyed()) {
                    host.scroll.post(() -> {
                        int base = 0;
                        for (View v = richDoc; v != null && v != host.content; v = (View) v.getParent()) base += v.getTop();
                        host.scroll.smoothScrollTo(0, Math.max(0, base + offsetPx - Ui.dp(host, 20)));
                    });
                } else {
                    openReviewGroupMemberForAnchor(host, cleanId);
                }
            });
            return;
        }
        openReviewGroupMemberForAnchor(host, cleanId);
    }

    private static void openReviewGroupMemberForAnchor(SimpleFeedDetailActivity host, String slug) {
        if (host.loadedReviewGroup == null || slug == null || slug.isEmpty()) return;
        JSONArray anchors = host.loadedReviewGroup.optJSONArray("anchors");
        if (anchors == null) return;
        for (int i = 0; i < anchors.length(); i++) {
            JSONObject a = anchors.optJSONObject(i);
            if (a == null) continue;
            String aSlug = ReviewUi.str(a, "slug");
            String aUnit = ReviewUi.str(a, "unit");
            if (!aUnit.isEmpty() && (aSlug.equalsIgnoreCase(slug)
                    || ReviewNote.slug(aSlug).equalsIgnoreCase(ReviewNote.slug(slug)))) {
                host.startActivity(SimpleFeedDetailActivity.intentForUnit(
                        host, host.targetProjectId, host.targetProjectName, aUnit, aUnit, ""));
                return;
            }
        }
    }

    private static View findAnchorViewIgnoreCase(View root, String id) {
        if (root == null || id == null) return null;
        Object tag = root.getTag();
        if (tag instanceof String) {
            String s = (String) tag;
            if (s.startsWith(MarkdownView.ANCHOR_TAG)
                    && s.substring(MarkdownView.ANCHOR_TAG.length()).equalsIgnoreCase(id)) {
                return root;
            }
        }
        if (root instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) root;
            for (int i = 0; i < vg.getChildCount(); i++) {
                View hit = findAnchorViewIgnoreCase(vg.getChildAt(i), id);
                if (hit != null) return hit;
            }
        }
        return null;
    }

    private static RichDocumentView findRichDocumentView(View root) {
        if (root instanceof RichDocumentView) return (RichDocumentView) root;
        if (root instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) root;
            for (int i = 0; i < vg.getChildCount(); i++) {
                RichDocumentView hit = findRichDocumentView(vg.getChildAt(i));
                if (hit != null) return hit;
            }
        }
        return null;
    }
}
