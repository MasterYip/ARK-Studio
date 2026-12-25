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
 * Incremental Android gate guards for T-0994 (D-0861 / P12): enforces that every repaired PDF
 * preview & attachment entry point keeps its bridge, redirect, retry-restore, fallback, and
 * non-media routing invariants across all future changes.
 */
public class PdfPreviewGateGuardTest {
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
    public void webActivityRegistersUnregistersPdfBridgeAndInterceptsPdfDownloads() throws IOException {
        String src = readJava("WebActivity.java");
        assertTrue("WebActivity must register ARKAndroidPdf bridge",
                src.contains("addJavascriptInterface(new PdfBridge(), \"ARKAndroidPdf\")"));
        assertTrue("WebActivity must remove ARKAndroidPdf bridge on destroy",
                src.contains("removeJavascriptInterface(\"ARKAndroidPdf\")"));
        assertTrue("WebActivity must inject WEB_PDF_FALLBACK_JS on same-origin pages",
                src.contains("WEB_PDF_FALLBACK_JS"));
        assertTrue("WebActivity must intercept PDF downloads into native viewer",
                src.contains("PdfRouting.isPdfDownload"));
    }

    @Test
    public void attachmentActivityFollowsRedirectsRestoresPdfStageAndOffersExternalFallback() throws IOException {
        String src = readJava("AttachmentActivity.java");
        assertTrue("AttachmentActivity must use AttachmentHttpLoader.openWithRedirects",
                src.contains("AttachmentHttpLoader.openWithRedirects"));
        assertTrue("AttachmentActivity.ensurePdfStage must restore pdfContainer visibility on retry",
                src.contains("pdfContainer.setVisibility(View.VISIBLE)"));
        assertTrue("AttachmentActivity must offer MediaDownload.openWith fallback on PDF errors",
                src.contains("MediaDownload.openWith("));
    }

    @Test
    public void nativeEntryPointsRoutePdfCleanlyWithoutMisidentifyingVideo() throws IOException {
        String ws = readJava("WorkspaceFilesActivity.java");
        assertTrue("WorkspaceFilesActivity must classify preview=true files before /api/workspace/file",
                ws.contains("PdfRouting.classifyWorkspacePreview"));
        assertTrue("WorkspaceFilesActivity must detect extensionless PDF magic on 415 fallback",
                ws.contains("MediaFormat.detectByMagic(raw.bytes) == MediaFormat.Kind.PDF"));

        String nav = readJava("SimpleDetailLinkNavigator.java");
        assertTrue("SimpleDetailLinkNavigator must route same-origin workspace/session links via PdfRouting",
                nav.contains("PdfRouting.resolveServerApiLink"));

        String asst = readJava("AssistantMessageViews.java");
        assertTrue("AssistantMessageViews must make non-image attachment chips clickable",
                asst.contains("FeedReadStateResolver.openNonMediaAttachment"));

        String media = readJava("MediaActivity.java");
        assertTrue("MediaActivity must classify viewer mode via PdfRouting.classifyMediaViewerMode",
                media.contains("PdfRouting.classifyMediaViewerMode"));
        assertFalse("MediaActivity must not fall back to video for every non-image kind",
                media.contains("!(\"image\".equals(kind)"));
        assertTrue("MediaActivity must fall back to MediaDownload.openWith for external PDFs",
                media.contains("MediaDownload.openWith("));

        String review = readJava("ReviewUi.java");
        assertTrue("ReviewUi.openAnchor must delegate non-media items to FeedReadStateResolver",
                review.contains("FeedReadStateResolver.openMediaItemIfNonMedia"));

        String node = readJava("NodeActivity.java");
        assertTrue("NodeActivity legacy attachment row must delegate to FeedReadStateResolver.openNonMediaAttachment",
                node.contains("FeedReadStateResolver.openNonMediaAttachment"));

        String research = readJava("ResearchDetail.java");
        assertTrue("ResearchDetail must delegate non-media items to FeedReadStateResolver",
                research.contains("FeedReadStateResolver.openMediaItemIfNonMedia"));
    }
}
