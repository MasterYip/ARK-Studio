/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import org.junit.Test;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class MediaDownloadTest {
    @Test
    public void extractMediaRefHandlesRawProjectAndShortForm() {
        assertEquals("media:1182", MediaDownload.extractMediaRef("https://ark.example/api/media/1182/raw"));
        assertEquals("media:42", MediaDownload.extractMediaRef("/api/agent/v1/media/42/raw?project=p1"));
        assertEquals("media:7", MediaDownload.extractMediaRef("/api/media/project/7/raw"));
        assertEquals("media:99", MediaDownload.extractMediaRef("media:99@0:08-0:12"));
        assertEquals("", MediaDownload.extractMediaRef("https://example.com/photo.png"));
    }

    @Test
    public void stripUuidPrefixRemovesLeadingHexId() {
        assertEquals("ARK-Studio-preview-r8.apk",
                MediaDownload.stripUuidPrefix("5ead4c372359450c82e68ab5b90a4d76-ARK-Studio-preview-r8.apk"));
        assertEquals("diagram.png", MediaDownload.stripUuidPrefix("diagram.png"));
    }

    @Test
    public void parseDispositionFilenameSupportsUtf8AndQuoted() {
        assertEquals("架构图.png", MediaDownload.parseDispositionFilename(
                "attachment; filename=\"fallback.png\"; filename*=UTF-8''%E6%9E%B6%E6%9E%84%E5%9B%BE.png"));
        assertEquals("demo.mp4", MediaDownload.parseDispositionFilename("inline; filename=\"demo.mp4\""));
        assertEquals("", MediaDownload.parseDispositionFilename("inline"));
    }

    @Test
    public void resolveFilenamePrefersDispositionAndInfersExtension() {
        assertEquals("preview-r8.apk", MediaDownload.resolveFilename(
                "https://ark.example/api/media/1182/raw",
                "APK build",
                "attachment; filename=\"5ead4c372359450c82e68ab5b90a4d76-preview-r8.apk\"",
                "application/vnd.android.package-archive",
                "document"));
        assertEquals("media-55.png", MediaDownload.resolveFilename(
                "https://ark.example/api/media/55/raw",
                "",
                null,
                "image/png; charset=binary",
                "image"));
        assertEquals("系统架构.webp", MediaDownload.resolveFilename(
                "https://ark.example/api/media/55/raw",
                "系统架构",
                null,
                "image/webp",
                "image"));
    }

    @Test
    public void inferMimeAndGalleryRoutingHandleSvgSafely() {
        assertEquals("application/vnd.android.package-archive",
                MediaDownload.inferMime("application/octet-stream", "app-preview.apk", "document"));
        assertEquals("video/mp4", MediaDownload.inferMime("", "clip.mp4", "video"));
        assertTrue(MediaDownload.isGalleryImageMime("image/png"));
        assertTrue(MediaDownload.isGalleryImageMime("image/webp"));
        assertFalse(MediaDownload.isGalleryImageMime("image/svg+xml"));
        assertFalse(MediaDownload.isGalleryImageMime("video/mp4"));
        assertTrue(MediaDownload.isApk("application/vnd.android.package-archive", "release.bin"));
        assertTrue(MediaDownload.isApk("application/octet-stream", "ark-studio-preview.APK"));
        assertFalse(MediaDownload.isApk("application/pdf", "paper.pdf"));
    }

    @Test
    public void resolveProjectHeaderPrefersExplicitCrossProjectScope() {
        assertEquals("prj_target", MediaDownload.resolveProjectHeader("prj_active", "prj_target"));
        assertEquals("prj_active", MediaDownload.resolveProjectHeader("prj_active", ""));
        assertEquals("prj_active", MediaDownload.resolveProjectHeader("prj_active", null));
        assertEquals("", MediaDownload.resolveProjectHeader(null, null));
    }
}
