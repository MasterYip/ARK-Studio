/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

/**
 * Incremental regression suite for T-0994 (D-0861 / P12): covers all Android PDF routing decisions
 * across WebView bridge/downloads, MediaActivity classification, WorkspaceFilesActivity preview,
 * SimpleDetailLinkNavigator workspace/session links, and ReviewUi/NodeActivity/Assistant chips.
 */
public class PdfRoutingTest {
    @Test
    public void mediaViewerModeNeverMisclassifiesPdfOrEmptyOrFileAsVideo() {
        assertEquals(PdfRouting.MODE_PDF,
                PdfRouting.classifyMediaViewerMode("pdf", "https://ark.example.com/api/media/7/raw", "Report"));
        assertEquals(PdfRouting.MODE_PDF,
                PdfRouting.classifyMediaViewerMode("", "https://ark.example.com/api/workspace/raw?path=docs/a.pdf", ""));
        assertEquals(PdfRouting.MODE_PDF,
                PdfRouting.classifyMediaViewerMode("file", "https://ark.example.com/api/media/8/raw", "slides.PDF"));

        // Empty or unknown kind without video extension must enter IMAGE/sniff mode, NOT VideoView!
        assertEquals(PdfRouting.MODE_IMAGE,
                PdfRouting.classifyMediaViewerMode("", "https://ark.example.com/api/media/9/raw", "Attachment"));
        assertEquals(PdfRouting.MODE_IMAGE,
                PdfRouting.classifyMediaViewerMode("file", "https://ark.example.com/api/media/10/raw", "Untitled"));
        assertEquals(PdfRouting.MODE_IMAGE,
                PdfRouting.classifyMediaViewerMode(null, "https://ark.example.com/api/media/11/raw", ""));

        assertEquals(PdfRouting.MODE_VIDEO,
                PdfRouting.classifyMediaViewerMode("video", "https://ark.example.com/api/media/12/raw", ""));
        assertEquals(PdfRouting.MODE_VIDEO,
                PdfRouting.classifyMediaViewerMode("", "https://ark.example.com/api/workspace/raw?path=demo.mp4", ""));
        assertEquals(PdfRouting.MODE_VIDEO,
                PdfRouting.classifyMediaViewerMode(null, "https://ark.example.com/api/media/13/raw", "clip.webm"));
    }

    @Test
    public void webPdfBridgeResolvesSameOriginExternalAndBlocksUnsafeSchemes() {
        PdfRouting.WebPdfTarget sameRel = PdfRouting.resolveWebPdfTarget(
                "https://ark.example.com",
                "/api/media/42/raw?project=prj_other",
                "Architecture.pdf",
                "prj_cur");
        assertNotNull(sameRel);
        assertTrue(sameRel.sameOrigin);
        assertEquals("/api/media/42/raw?project=prj_other", sameRel.relativePath);
        assertEquals("prj_other", sameRel.projectId);
        assertEquals("Architecture.pdf", sameRel.title);

        PdfRouting.WebPdfTarget sameAbsPrefixed = PdfRouting.resolveWebPdfTarget(
                "https://ark.example.com/studio",
                "https://ark.example.com/studio/api/workspace/raw?path=papers%2Fdraft.pdf",
                "",
                "prj_cur");
        assertNotNull(sameAbsPrefixed);
        assertTrue(sameAbsPrefixed.sameOrigin);
        assertEquals("/api/workspace/raw?path=papers%2Fdraft.pdf", sameAbsPrefixed.relativePath);
        assertEquals("draft.pdf", sameAbsPrefixed.filename);
        assertEquals("prj_cur", sameAbsPrefixed.projectId);

        PdfRouting.WebPdfTarget external = PdfRouting.resolveWebPdfTarget(
                "https://ark.example.com",
                "https://cdn.example.org/files/spec.pdf",
                "Spec",
                "prj_cur");
        assertNotNull(external);
        assertFalse(external.sameOrigin);
        assertEquals("", external.relativePath);
        assertEquals("https://cdn.example.org/files/spec.pdf", external.absoluteUrl);
        assertEquals("", external.projectId);

        assertNull(PdfRouting.resolveWebPdfTarget("https://ark.example.com", "javascript:alert(1)", "x", "p"));
        assertNull(PdfRouting.resolveWebPdfTarget("https://ark.example.com", "file:///etc/passwd", "x", "p"));
        assertNull(PdfRouting.resolveWebPdfTarget("https://ark.example.com", "//evil.example.com/a.pdf", "x", "p"));
    }

    @Test
    public void webPdfDownloadDetectionCoversMimeDispositionAndQueryPath() {
        assertTrue(PdfRouting.isPdfDownload("/api/media/1/raw", "application/pdf", ""));
        assertTrue(PdfRouting.isPdfDownload("/api/media/1/raw", "application/pdf; charset=binary", ""));
        assertTrue(PdfRouting.isPdfDownload("/api/workspace/raw?path=sub%2Freport.pdf", "application/octet-stream", ""));
        assertTrue(PdfRouting.isPdfDownload("/api/media/2/raw", "application/octet-stream",
                "attachment; filename=\"manual.pdf\""));
        assertTrue(PdfRouting.isPdfDownload("/api/media/3/raw", "application/octet-stream",
                "attachment; filename*=UTF-8''%E6%8A%A5%E5%91%8A.pdf"));
        assertFalse(PdfRouting.isPdfDownload("/api/media/4/raw", "application/zip",
                "attachment; filename=\"bundle.zip\""));
    }

    @Test
    public void workspacePreviewClassifiesPdfImageVideoAndTextBeforeFileEndpoint() {
        assertEquals(PdfRouting.ROUTE_PDF,
                PdfRouting.classifyWorkspacePreview("reports/q4-summary.pdf"));
        assertEquals(PdfRouting.ROUTE_PDF,
                PdfRouting.classifyWorkspacePreview("PAPER.PDF"));
        assertEquals(PdfRouting.ROUTE_IMAGE,
                PdfRouting.classifyWorkspacePreview("plots/loss.svg"));
        assertEquals(PdfRouting.ROUTE_VIDEO,
                PdfRouting.classifyWorkspacePreview("renders/walk.mp4"));
        assertEquals(PdfRouting.ROUTE_TEXT,
                PdfRouting.classifyWorkspacePreview("docs/README.md"));
    }

    @Test
    public void simpleDetailServerApiLinksHandleRelativeAndSameOriginWorkspaceAndSessionArtifacts() {
        String server = "https://ark.example.com";

        PdfRouting.SimpleLinkAction wsPdfRel = PdfRouting.resolveServerApiLink(
                server, "/api/workspace/file?path=docs%2Fguide.pdf", "prj_1");
        assertNotNull(wsPdfRel);
        assertEquals(PdfRouting.LINK_ATTACHMENT, wsPdfRel.type);
        assertTrue(wsPdfRel.relativePath.startsWith("/api/workspace/raw?path="));
        assertEquals("guide.pdf", wsPdfRel.filename);
        assertEquals("pdf", wsPdfRel.ext);

        PdfRouting.SimpleLinkAction wsPdfAbs = PdfRouting.resolveServerApiLink(
                server, "https://ark.example.com/api/workspace/raw?path=docs/guide.pdf&project=prj_2", "prj_1");
        assertNotNull(wsPdfAbs);
        assertEquals(PdfRouting.LINK_ATTACHMENT, wsPdfAbs.type);
        assertEquals("prj_2", wsPdfAbs.projectId);

        PdfRouting.SimpleLinkAction wsText = PdfRouting.resolveServerApiLink(
                server, "/api/workspace/file?path=notes.md", "prj_1");
        assertNotNull(wsText);
        assertEquals(PdfRouting.LINK_WORKSPACE_PREVIEW, wsText.type);
        assertEquals("notes.md", wsText.targetPath);

        PdfRouting.SimpleLinkAction wsTree = PdfRouting.resolveServerApiLink(
                server, "/api/workspace/tree?path=docs", "prj_1");
        assertNotNull(wsTree);
        assertEquals(PdfRouting.LINK_WORKSPACE_TREE, wsTree.type);

        PdfRouting.SimpleLinkAction sessPdf = PdfRouting.resolveServerApiLink(
                server, "/api/agent-sessions/s_20261225010101abcdef/artifacts/download?path=out%2Fresult.pdf", "prj_1");
        assertNotNull(sessPdf);
        assertEquals(PdfRouting.LINK_ATTACHMENT, sessPdf.type);
        assertEquals("s_20261225010101abcdef", sessPdf.runId);
        assertEquals("result.pdf", sessPdf.filename);
        assertEquals("pdf", sessPdf.ext);

        PdfRouting.SimpleLinkAction sameOriginMedia = PdfRouting.resolveServerApiLink(
                server, "https://ark.example.com/api/media/77/raw", "prj_1");
        assertNotNull(sameOriginMedia);
        assertEquals(PdfRouting.LINK_MEDIA_RAW, sameOriginMedia.type);
        assertEquals(77L, sameOriginMedia.mediaId);

        // Off-origin URLs must NOT be intercepted as internal API links.
        assertNull(PdfRouting.resolveServerApiLink(
                server, "https://external.example.org/api/workspace/raw?path=a.pdf", "prj_1"));
    }

    @Test
    public void nonMediaAttachmentClassificationRoutesPdfAndGenericFilesOutOfMediaActivity() {
        assertTrue(PdfRouting.isNonMediaAttachment(false, "pdf", "", "application/pdf", "/api/media/1/raw", "doc.pdf"));
        assertTrue(PdfRouting.isNonMediaAttachment(false, "file", "", "", "/api/media/2/raw", "spec.pdf"));
        assertTrue(PdfRouting.isNonMediaAttachment(false, "", "", "", "/api/media/3/raw", "notes.md"));
        assertFalse(PdfRouting.isNonMediaAttachment(true, "", "", "", "/api/media/4/raw", "shot"));
        assertFalse(PdfRouting.isNonMediaAttachment(false, "image", "", "image/png", "/api/media/5/raw", "shot"));
        assertFalse(PdfRouting.isNonMediaAttachment(false, "video", "", "video/mp4", "/api/media/6/raw", "clip"));
    }

    @Test
    public void webPdfFallbackJsCoversAllPdfIframeSelectorsAndSkipsSandboxHtml() {
        assertTrue(PdfRouting.WEB_PDF_FALLBACK_JS.contains("window.ARKAndroidPdf.open"));
        assertTrue(PdfRouting.WEB_PDF_FALLBACK_JS.contains("iv-pdf"));
        assertTrue(PdfRouting.WEB_PDF_FALLBACK_JS.contains("ed-pdf"));
        assertTrue(PdfRouting.WEB_PDF_FALLBACK_JS.contains("topic-art-frame"));
        assertTrue(PdfRouting.WEB_PDF_FALLBACK_JS.contains("sandbox"));
    }

    @Test
    public void htmlRoutingClassifiesWorkspaceMediaAndSessionLinksToAttachmentViewer() {
        assertEquals(PdfRouting.MODE_HTML,
                PdfRouting.classifyMediaViewerMode("html", "/api/media/9/raw", "dashboard"));
        assertEquals(PdfRouting.MODE_HTML,
                PdfRouting.classifyMediaViewerMode("", "/api/workspace/raw?path=site%2Findex.html", ""));
        assertEquals(PdfRouting.ROUTE_HTML, PdfRouting.classifyWorkspacePreview("site/report.html"));
        assertEquals(PdfRouting.ROUTE_HTML, PdfRouting.classifyWorkspacePreview("demo.HTM"));
        assertEquals(PdfRouting.ROUTE_TEXT, PdfRouting.classifyWorkspacePreview("notes.md"));
        assertTrue(PdfRouting.isNonMediaAttachment(false, "html", "", "text/html", "/api/media/9/raw", "demo.html"));
        assertEquals("HTML", PdfRouting.extractExtensionHint("demo.html", "", "/api/media/9/raw", "text/html"));

        String server = "https://ark.example.com";
        PdfRouting.SimpleLinkAction wsHtml = PdfRouting.resolveServerApiLink(
                server, "/api/workspace/file?path=site%2Findex.html", "prj_1");
        assertNotNull(wsHtml);
        assertEquals(PdfRouting.LINK_ATTACHMENT, wsHtml.type);
        assertEquals("html", wsHtml.ext);
        assertTrue(wsHtml.relativePath.startsWith("/api/workspace/raw?path="));

        PdfRouting.SimpleLinkAction sessHtml = PdfRouting.resolveServerApiLink(
                server, "/api/agent-sessions/s_20261226010101abcdef/artifacts/read?path=out%2Freport.html", "prj_1");
        assertNotNull(sessHtml);
        assertEquals(PdfRouting.LINK_ATTACHMENT, sessHtml.type);
        assertEquals("html", sessHtml.ext);
        assertTrue(sessHtml.relativePath.contains("/artifacts/download?path="));
    }
}
