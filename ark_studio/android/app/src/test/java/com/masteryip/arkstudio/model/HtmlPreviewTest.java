/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.junit.Test;

import java.nio.charset.StandardCharsets;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertNull;
import static org.junit.Assert.assertTrue;

/**
 * Pure-Java unit tests for T-0998 Android APK multi-entry HTML detection, server preview-token
 * resolution, and sandbox request/navigation allowlists.
 */
public class HtmlPreviewTest {
    private static final String SERVER = "https://ark.example.com";

    @Test
    public void detectsHtmlByMimeExtensionAndQueryParams() {
        assertTrue(HtmlPreview.isHtmlMime("text/html; charset=utf-8"));
        assertTrue(HtmlPreview.isHtmlMime("application/xhtml+xml"));
        assertFalse(HtmlPreview.isHtmlMime("text/plain"));
        assertFalse(HtmlPreview.isHtmlMime("image/svg+xml"));

        assertTrue(HtmlPreview.isHtmlExtension("report.html"));
        assertTrue(HtmlPreview.isHtmlExtension("docs/INDEX.HTM#sec"));
        assertTrue(HtmlPreview.isHtmlExtension("page.xhtml"));
        assertTrue(HtmlPreview.isHtmlExtension("html"));
        assertTrue(HtmlPreview.isHtmlExtension("/api/workspace/raw?path=site%2Findex.html"));
        assertTrue(HtmlPreview.isHtmlExtension("/api/media/7/raw?filename=demo.htm"));
        assertFalse(HtmlPreview.isHtmlExtension("README.md"));
        assertFalse(HtmlPreview.isHtmlExtension("report.pdf"));
        assertFalse(HtmlPreview.isHtmlExtension("diagram.svg"));
    }

    @Test
    public void sniffsExtensionlessHtmlWithoutHijackingMarkdownOrBinary() {
        byte[] doctype = "<!DOCTYPE html><html><body><h1>Hi</h1></body></html>".getBytes(StandardCharsets.UTF_8);
        assertTrue(HtmlPreview.looksLikeHtmlBytes(doctype));

        byte[] bomAndComment = (((char) 0xFEFF) + "  <!-- generated report -->\n<html lang=\"zh\"><body>ok</body></html>")
                .getBytes(StandardCharsets.UTF_8);
        assertTrue(HtmlPreview.looksLikeHtmlBytes(bomAndComment));

        byte[] xhtml = "<?xml version=\"1.0\"?><!DOCTYPE html><html xmlns=\"http://www.w3.org/1999/xhtml\"></html>"
                .getBytes(StandardCharsets.UTF_8);
        assertTrue(HtmlPreview.looksLikeHtmlBytes(xhtml));

        assertFalse(HtmlPreview.looksLikeHtmlBytes("<svg xmlns=\"http://www.w3.org/2000/svg\"></svg>"
                .getBytes(StandardCharsets.UTF_8)));
        assertFalse(HtmlPreview.looksLikeHtmlBytes(new byte[]{'<', 'h', 't', 'm', 'l', '>', 0, 1}));

        String htmlSnippet = "<!DOCTYPE html><html><body>hello</body></html>";
        assertTrue(HtmlPreview.shouldRenderHtml("application/octet-stream", htmlSnippet, "/api/media/9/raw"));
        assertFalse(HtmlPreview.shouldRenderHtml("text/plain", htmlSnippet, "README.md"));
        assertFalse(HtmlPreview.shouldRenderHtml("text/plain", htmlSnippet, "sample.py"));
        assertTrue(HtmlPreview.shouldRenderHtml("text/html", "hello", "noext"));
    }

    @Test
    public void mapsMediaAndWorkspacePathsToPreviewTokenEndpoint() {
        assertEquals("/api/media/42/preview-token",
                HtmlPreview.previewTokenEndpoint("/api/media/42/raw"));
        assertEquals("/api/media/42/preview-token?project=prj_1",
                HtmlPreview.previewTokenEndpoint("/api/media/42/raw?project=prj_1"));
        assertEquals("/api/media/7/preview-token",
                HtmlPreview.previewTokenEndpoint("/api/agent/v1/media/7/raw"));
        assertEquals("/api/workspace/preview-token?path=site%2Findex.html",
                HtmlPreview.previewTokenEndpoint("/api/workspace/raw?path=site%2Findex.html"));
        assertEquals("/api/workspace/preview-token?path=site%2Findex.html&project=prj_1",
                HtmlPreview.previewTokenEndpoint("/api/workspace/raw?path=site%2Findex.html&project=prj_1"));
        // Session artifacts have no workspace preview-token endpoint -> local CSP sandbox.
        assertEquals("", HtmlPreview.previewTokenEndpoint(
                "/api/agent-sessions/s_1/artifacts/download?path=report.html"));
    }

    @Test
    public void validatesPreviewTokenTargetAndEnforcesTokenSandboxPolicy() {
        HtmlPreview.TokenTarget target = HtmlPreview.resolvePreviewTokenTarget(
                SERVER, "/api/workspace/preview/tok_abc12345/site/index.html");
        assertNotNull(target);
        assertEquals("https://ark.example.com/api/workspace/preview/tok_abc12345/site/index.html",
                target.absoluteUrl);
        assertEquals("/api/workspace/preview/tok_abc12345/", target.allowedPathPrefix);

        // Allowed: sibling assets, data/blob, external https CDN
        assertTrue(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix,
                "https://ark.example.com/api/workspace/preview/tok_abc12345/site/style.css"));
        assertTrue(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "data:image/png;base64,AAAA"));
        assertTrue(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "blob:null/1234"));
        assertTrue(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "https://cdn.example.org/npm/chart.js"));

        // Blocked: ARK API, other preview token, traversal, cleartext external http, file/content/js
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "https://ark.example.com/api/me"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "https://ark.example.com/api/units"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "https://ark.example.com/api/workspace/preview/tok_other999/a.js"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "https://ark.example.com/api/workspace/preview/tok_abc12345/../tok_other999/a.js"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "http://insecure.example.org/x.js"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "file:///etc/passwd"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "content://example.org/secret"));
        assertFalse(HtmlPreview.isAllowedTokenPreviewRequest(
                SERVER, target.allowedPathPrefix, "javascript:alert(1)"));

        // Reject malformed or off-origin preview token URLs
        assertNull(HtmlPreview.resolvePreviewTokenTarget(SERVER, "https://evil.example.net/api/workspace/preview/tok_abc12345/a.html"));
        assertNull(HtmlPreview.resolvePreviewTokenTarget(SERVER, "/api/workspace/preview/tok_abc12345/../secret.html"));
        assertNull(HtmlPreview.resolvePreviewTokenTarget(SERVER, "/api/me"));
    }

    @Test
    public void enforcesLocalCspSandboxPolicyAndNavigationClassification() {
        assertTrue(HtmlPreview.LOCAL_CSP.contains("sandbox "));
        assertFalse("Local CSP must never grant allow-same-origin",
                HtmlPreview.LOCAL_CSP.contains("allow-same-origin"));
        assertTrue(HtmlPreview.LOCAL_CSP.contains("connect-src 'none'"));
        assertTrue(HtmlPreview.LOCAL_CSP.contains("frame-src 'none'"));

        assertTrue(HtmlPreview.isAllowedLocalPreviewRequest(HtmlPreview.LOCAL_PAGE_URL));
        assertTrue(HtmlPreview.isAllowedLocalPreviewRequest(HtmlPreview.LOCAL_PAGE_URL + "#sec1"));
        assertTrue(HtmlPreview.isAllowedLocalPreviewRequest("data:text/css,body{}"));
        assertTrue(HtmlPreview.isAllowedLocalPreviewRequest("blob:null/abc"));
        assertFalse(HtmlPreview.isAllowedLocalPreviewRequest(SERVER + "/api/me"));
        assertFalse(HtmlPreview.isAllowedLocalPreviewRequest("https://cdn.example.com/x.js"));
        assertFalse(HtmlPreview.isAllowedLocalPreviewRequest("file:///data/local/tmp/x"));

        // Navigation classification in local mode
        assertEquals(HtmlPreview.NAV_STAY, HtmlPreview.classifyNavigation(
                SERVER, "", HtmlPreview.LOCAL_PAGE_URL, HtmlPreview.LOCAL_PAGE_URL + "#top", false));
        assertEquals(HtmlPreview.NAV_EXTERNAL, HtmlPreview.classifyNavigation(
                SERVER, "", HtmlPreview.LOCAL_PAGE_URL, "https://docs.example.org/guide", false));
        assertEquals(HtmlPreview.NAV_MAIL, HtmlPreview.classifyNavigation(
                SERVER, "", HtmlPreview.LOCAL_PAGE_URL, "mailto:test@example.org", false));
        assertEquals(HtmlPreview.NAV_BLOCK, HtmlPreview.classifyNavigation(
                SERVER, "", HtmlPreview.LOCAL_PAGE_URL, SERVER + "/api/me", false));
        assertEquals(HtmlPreview.NAV_BLOCK, HtmlPreview.classifyNavigation(
                SERVER, "", HtmlPreview.LOCAL_PAGE_URL, "javascript:alert(1)", false));
        assertEquals(HtmlPreview.NAV_BLOCK, HtmlPreview.classifyNavigation(
                SERVER, "", HtmlPreview.LOCAL_PAGE_URL, "file:///etc/hosts", false));

        // Navigation classification in token mode
        String prefix = "/api/workspace/preview/tok_abc12345/";
        String page = SERVER + prefix + "index.html";
        assertEquals(HtmlPreview.NAV_STAY, HtmlPreview.classifyNavigation(
                SERVER, prefix, page, SERVER + prefix + "page2.html", true));
        assertEquals(HtmlPreview.NAV_BLOCK, HtmlPreview.classifyNavigation(
                SERVER, prefix, page, SERVER + "/api/units", true));
        assertEquals(HtmlPreview.NAV_EXTERNAL, HtmlPreview.classifyNavigation(
                SERVER, prefix, page, "https://example.org", true));
    }
}
