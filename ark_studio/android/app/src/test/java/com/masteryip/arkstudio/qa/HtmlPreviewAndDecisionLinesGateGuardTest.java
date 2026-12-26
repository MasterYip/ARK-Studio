/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.qa;

import org.junit.Test;

import java.io.File;
import java.io.IOException;
import java.nio.charset.StandardCharsets;
import java.nio.file.Files;
import java.nio.file.Path;

import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

/**
 * Incremental Android gate guards for T-0998 & T-0999 (D-0861 / P12):
 * <ul>
 *   <li>T-0998: enforces HTML sandbox WebView hardening (no JavascriptInterface, no file/content
 *       access, no cache, SSL fail-closed, opaque CSP, Preview/Source toggle, clean destroy) and
 *       multi-entry HTML routing across AttachmentActivity, WorkspaceFilesActivity, MediaActivity,
 *       PdfRouting, and FeedReadStateResolver.</li>
 *   <li>T-0999: enforces research-line label extraction ({@code lines}/{@code branches}/{@code tags}
 *       + parent fallback) and UI attachment across Reading Feed, Hot rows, Detail scope strip,
 *       Review History, Bookmarks, Full-Mode Needs, and Global Board.</li>
 * </ul>
 */
public class HtmlPreviewAndDecisionLinesGateGuardTest {
    private static Path resolveAppJavaDir() {
        File cwd = new File(System.getProperty("user.dir", "."));
        File direct = new File(cwd, "src/main/java/com/masteryip/arkstudio");
        if (direct.isDirectory()) return direct.toPath();
        File sub = new File(cwd, "app/src/main/java/com/masteryip/arkstudio");
        if (sub.isDirectory()) return sub.toPath();
        throw new IllegalStateException("Cannot locate Android src/main/java from " + cwd.getAbsolutePath());
    }

    private static String readJava(String rel) throws IOException {
        return new String(Files.readAllBytes(resolveAppJavaDir().resolve(rel)), StandardCharsets.UTF_8);
    }

    @Test
    public void htmlPreviewStageEnforcesHardenedSandboxAndLifecycleCleanup() throws IOException {
        String src = readJava("HtmlPreviewStage.java");
        assertFalse("HtmlPreviewStage must NEVER expose any JavascriptInterface to untrusted HTML",
                src.contains("addJavascriptInterface"));
        assertTrue("HtmlPreviewStage must restore theme drift after new WebView",
                src.contains("ThemeGuard.afterWebViewCreated("));
        assertTrue("HtmlPreviewStage must disable file & content URL access",
                src.contains("setAllowFileAccess(false)")
                        && src.contains("setAllowContentAccess(false)")
                        && src.contains("setAllowFileAccessFromFileURLs(false)")
                        && src.contains("setAllowUniversalAccessFromFileURLs(false)"));
        assertTrue("HtmlPreviewStage must disable mixed content, WebView HTTP cache, and 3rd-party cookies",
                src.contains("MIXED_CONTENT_NEVER_ALLOW")
                        && src.contains("LOAD_NO_CACHE")
                        && src.contains("setAcceptThirdPartyCookies(web, false)"));
        assertTrue("HtmlPreviewStage must fail closed on SSL errors",
                src.contains("onReceivedSslError") && src.contains("handler.cancel()"));
        assertTrue("HtmlPreviewStage must attach opaque-origin LOCAL_CSP and allowlist checks",
                src.contains("HtmlPreview.LOCAL_CSP")
                        && src.contains("HtmlPreview.isAllowedTokenPreviewRequest")
                        && src.contains("HtmlPreview.isAllowedLocalPreviewRequest")
                        && src.contains("HtmlPreview.classifyNavigation"));
        assertTrue("HtmlPreviewStage must render sandbox badge and Preview/Source segmented toggle",
                src.contains("R.string.html_sandbox_badge")
                        && src.contains("R.string.html_mode_preview")
                        && src.contains("R.string.html_mode_source"));
        assertTrue("HtmlPreviewStage must fetch same-origin preview-token assets without cookies or redirects",
                src.contains("fetchTokenAssetWithoutAuth(")
                        && src.contains("setInstanceFollowRedirects(false)")
                        && src.contains("PairingLink.sameOrigin(serverUrl, url)"));
        assertTrue("HtmlPreviewStage must tear down WebView cleanly in destroy()",
                src.contains("web.loadUrl(\"about:blank\")") && src.contains("web.destroy()"));
    }

    @Test
    public void startupFeedLoadingAndCardMarkersNeverBlockOnResumeMainThread() throws IOException {
        String feed = readJava("SimpleFeedPage.java");
        assertTrue("SimpleFeedPage.loading() must parse warm snapshots off-main and render initial cards incrementally",
                feed.contains("scheduleWarmSnapshotPaint(")
                        && feed.contains("FIRST_FRAME_RENDER_BATCH")
                        && feed.contains("chunkRenderRun"));
        assertFalse("SimpleFeedPage.loading() must not synchronously call applySnapshot inside ShellActivity.onResume()",
                feed.contains("applySnapshot(warm, a.session.projectId"));

        String shell = readJava("ShellActivity.java");
        assertTrue("ShellActivity.resolveHomeTabBadge must defer sync board parsing while initial SimpleFeedPage loads",
                shell.contains("current == SIMPLE_TAB_FEED && !pages[SIMPLE_TAB_FEED].loaded"));

        String marker = readJava("MarkerPickerSheet.java");
        assertTrue("MarkerPickerSheet.resolveGroups must use lock-free SimpleFeedCache.peekFast on main thread",
                marker.contains("SimpleFeedCache.peekFast(a.session)"));
        assertFalse("MarkerPickerSheet must not call blocking SimpleFeedCache.peek(a.session)",
                marker.contains("SimpleFeedCache.peek(a.session)"));
    }

    @Test
    public void allHtmlEntryPointsRouteToSandboxAndKeepWebFallbackExempt() throws IOException {
        String att = readJava("AttachmentActivity.java");
        assertTrue("AttachmentActivity must request preview-token first and fall back to local HTML sandbox",
                att.contains("HtmlPreview.previewTokenEndpoint")
                        && att.contains("HtmlPreview.resolvePreviewTokenTarget")
                        && att.contains("ensureHtmlStage()")
                        && att.contains("htmlStage.destroy()")
                        && att.contains("R.string.html_too_large_hint"));

        String ws = readJava("WorkspaceFilesActivity.java");
        assertTrue("WorkspaceFilesActivity must route HTML files to AttachmentActivity",
                ws.contains("PdfRouting.ROUTE_HTML") && ws.contains("HtmlPreview.isHtmlExtension"));

        String media = readJava("MediaActivity.java");
        assertTrue("MediaActivity must route MODE_HTML to AttachmentActivity",
                media.contains("PdfRouting.MODE_HTML"));

        String resolver = readJava("FeedReadStateResolver.java");
        assertTrue("FeedReadStateResolver must classify HTML media events and attachments",
                resolver.contains("PdfRouting.MODE_HTML") && resolver.contains("HtmlPreview.isHtmlHint"));

        String routing = readJava("model/PdfRouting.java");
        assertTrue("WebActivity PDF fallback must keep sandboxed HTML iframes exempt",
                routing.contains("if(f.hasAttribute('sandbox'))return false;"));
    }

    @Test
    public void decisionResearchLinesAreCollectedMergedAndDisplayedAcrossAllSurfaces() throws IOException {
        String lines = readJava("model/feed/FeedResearchLines.java");
        assertTrue("FeedResearchLines must parse /api/me/board 'lines' array as well as 'branches' and 'tags'",
                lines.contains("raw.optJSONArray(\"lines\")")
                        && lines.contains("raw.optJSONArray(\"branches\")")
                        && lines.contains("raw.optJSONArray(\"tags\")")
                        && lines.contains("_parent_units")
                        && lines.contains("mergeLinesIntoRaw("));

        String feedModel = readJava("model/SimpleFeedModel.java");
        assertTrue("SimpleFeedModel.FeedItem.enrichFrom must preserve research lines across board/bootstrap merge",
                feedModel.contains("FeedResearchLines.mergeLinesIntoRaw("));

        String card = readJava("ZhihuReviewCardView.java");
        assertTrue("ZhihuReviewCardView must attach FeedLinePill in both feed card and hot row",
                card.contains("FeedLinePill.card(a, item.branches")
                        && card.contains("FeedLinePill.attachCard(a, metaRow, item.branches"));

        String resolver = readJava("CrossProjectUnitResolver.java");
        assertTrue("CrossProjectUnitResolver must backfill parent units for scope lines on tagless decisions",
                resolver.contains("DetailScopeStrip.enrichParentUnitsForScope("));

        String history = readJava("SimpleReviewHistoryActivity.java");
        assertTrue("SimpleReviewHistoryActivity must display FeedLinePill on history cards",
                history.contains("FeedResearchLines.fromItem(") && history.contains("FeedLinePill.attachCard("));

        String bookmarks = readJava("SimpleBookmarksActivity.java");
        assertTrue("SimpleBookmarksActivity must display FeedLinePill on bookmark cards",
                bookmarks.contains("FeedResearchLines.fromTagList(") && bookmarks.contains("FeedLinePill.attachCard("));

        String needs = readJava("NeedsSection.java");
        assertTrue("NeedsSection must display FeedLinePill on decision/review cards",
                needs.contains("FeedLinePill.attachCard(") && needs.contains("FeedResearchLines.fromItem("));

        String board = readJava("GlobalBoardView.java");
        assertTrue("GlobalBoardView must display FeedLinePill on board rows",
                board.contains("FeedResearchLines.fromItem(") && board.contains("FeedLinePill.card("));
    }
}
