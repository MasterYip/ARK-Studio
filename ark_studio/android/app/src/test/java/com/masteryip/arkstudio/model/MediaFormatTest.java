/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.junit.Test;

import java.nio.charset.StandardCharsets;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertFalse;
import static org.junit.Assert.assertTrue;

public class MediaFormatTest {
    @Test
    public void detectsSvgWithXmlPrologBomAndComments() {
        byte[] plain = "<svg xmlns=\"http://www.w3.org/2000/svg\" viewBox=\"0 0 10 10\"></svg>"
                .getBytes(StandardCharsets.UTF_8);
        assertEquals(MediaFormat.Kind.SVG, MediaFormat.detect("application/octet-stream", "/api/media/42/raw", plain));
        assertTrue(MediaFormat.isSvg(MediaFormat.Kind.SVG));
        assertTrue(MediaFormat.isImage(MediaFormat.Kind.SVG));
        assertTrue(MediaFormat.shouldPreserveRawBytes(MediaFormat.Kind.SVG));

        byte[] bomProlog = ("﻿<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!-- diagram -->\n<svg width=\"24\"></svg>")
                .getBytes(StandardCharsets.UTF_8);
        assertEquals(MediaFormat.Kind.SVG, MediaFormat.detect("", "架构图", bomProlog));
    }

    @Test
    public void rejectsNonSvgXmlAndBinaryWithNul() {
        byte[] xml = "<?xml version=\"1.0\"?><note><body>hello</body></note>".getBytes(StandardCharsets.UTF_8);
        assertEquals(MediaFormat.Kind.OTHER, MediaFormat.detectByMagic(xml));

        byte[] nulSvg = new byte[]{'<', 's', 'v', 'g', 0, '>'};
        assertEquals(MediaFormat.Kind.OTHER, MediaFormat.detectByMagic(nulSvg));
    }

    @Test
    public void detectsGif87aAndGif89a() {
        byte[] gif89 = "GIF89a\u0001\u0000\u0001\u0000".getBytes(StandardCharsets.ISO_8859_1);
        byte[] gif87 = "GIF87a\u0001\u0000\u0001\u0000".getBytes(StandardCharsets.ISO_8859_1);
        assertEquals(MediaFormat.Kind.GIF, MediaFormat.detect("", "/api/media/7/raw", gif89));
        assertEquals(MediaFormat.Kind.GIF, MediaFormat.detect("", "anim", gif87));
        assertTrue(MediaFormat.isAnimated(MediaFormat.Kind.GIF));
        assertTrue(MediaFormat.shouldPreserveRawBytes(MediaFormat.Kind.GIF));
    }

    @Test
    public void distinguishesStaticAndAnimatedWebp() {
        byte[] staticWebp = new byte[]{
                'R', 'I', 'F', 'F', 0x20, 0, 0, 0, 'W', 'E', 'B', 'P',
                'V', 'P', '8', ' ', 0x10, 0, 0, 0, 0, 0
        };
        assertEquals(MediaFormat.Kind.WEBP, MediaFormat.detect("", "/api/media/8/raw", staticWebp));
        assertFalse(MediaFormat.isAnimated(MediaFormat.Kind.WEBP));
        assertFalse(MediaFormat.shouldPreserveRawBytes(MediaFormat.Kind.WEBP));

        byte[] animVp8x = new byte[]{
                'R', 'I', 'F', 'F', 0x30, 0, 0, 0, 'W', 'E', 'B', 'P',
                'V', 'P', '8', 'X', 0x0A, 0, 0, 0, 0x02, 0, 0, 0
        };
        assertEquals(MediaFormat.Kind.ANIMATED_WEBP, MediaFormat.detect("image/webp", "/api/media/9/raw", animVp8x));
        assertTrue(MediaFormat.isAnimated(MediaFormat.Kind.ANIMATED_WEBP));
        assertTrue(MediaFormat.shouldPreserveRawBytes(MediaFormat.Kind.ANIMATED_WEBP));
    }

    @Test
    public void detectsRasterAndModernIsobmffFormats() {
        byte[] png = new byte[]{(byte) 0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A};
        byte[] jpg = new byte[]{(byte) 0xFF, (byte) 0xD8, (byte) 0xFF, (byte) 0xE0};
        byte[] bmp = new byte[]{'B', 'M', 0x36, 0x00};
        byte[] ico = new byte[]{0x00, 0x00, 0x01, 0x00, 0x01, 0x00};
        byte[] avif = new byte[]{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'a', 'v', 'i', 'f'};
        byte[] heic = new byte[]{0, 0, 0, 0x18, 'f', 't', 'y', 'p', 'h', 'e', 'i', 'c'};

        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(png));
        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(jpg));
        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(bmp));
        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(ico));
        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(avif));
        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(heic));
    }

    @Test
    public void detectsPdfByMagicMimeAndName() {
        byte[] pdfBytes = "%PDF-1.7\n%test".getBytes(StandardCharsets.US_ASCII);
        assertEquals(MediaFormat.Kind.PDF, MediaFormat.detect("application/octet-stream", "/api/media/99/raw", pdfBytes));
        assertEquals(MediaFormat.Kind.PDF, MediaFormat.detect("application/pdf; charset=binary", "file", null));
        assertEquals(MediaFormat.Kind.PDF, MediaFormat.detect("", "report.PDF?dl=1#page=2", null));
        assertTrue(MediaFormat.isPdfHint("", "paper.pdf", ""));
        assertTrue(MediaFormat.isPdfHint("", "/api/media/99/raw", "PDF"));
        assertFalse(MediaFormat.isImage(MediaFormat.Kind.PDF));
    }

    @Test
    public void detectsPdfMagicAnywhereWithinFirst1024Bytes() {
        byte[] bomAndWhitespace = new byte[]{(byte) 0xEF, (byte) 0xBB, (byte) 0xBF, ' ', '\n', '%', 'P', 'D', 'F', '-', '1', '.', '7'};
        assertEquals(5, MediaFormat.findPdfMagicOffset(bomAndWhitespace));
        assertEquals(MediaFormat.Kind.PDF, MediaFormat.detect("application/octet-stream", "/api/media/101/raw", bomAndWhitespace));

        // Exact boundary: %PDF- at offset 1019 (bytes 1019..1023, inside 1024B window)
        byte[] atBoundary = new byte[1030];
        java.util.Arrays.fill(atBoundary, (byte) ' ');
        byte[] marker = "%PDF-2.0".getBytes(StandardCharsets.US_ASCII);
        System.arraycopy(marker, 0, atBoundary, 1019, marker.length);
        assertEquals(1019, MediaFormat.findPdfMagicOffset(atBoundary));
        assertEquals(MediaFormat.Kind.PDF, MediaFormat.detectByMagic(atBoundary));

        // Past 1024B window: offset 1020 must NOT match
        byte[] pastBoundary = new byte[1040];
        java.util.Arrays.fill(pastBoundary, (byte) ' ');
        System.arraycopy(marker, 0, pastBoundary, 1020, marker.length);
        assertEquals(-1, MediaFormat.findPdfMagicOffset(pastBoundary));
        assertEquals(MediaFormat.Kind.OTHER, MediaFormat.detectByMagic(pastBoundary));

        // Real PNG/SVG containing literal "%PDF-1.7" inside metadata/text must NOT be misclassified as PDF
        byte[] svgWithPdfText = "<svg xmlns=\"http://www.w3.org/2000/svg\"><text>%PDF-1.7</text></svg>"
                .getBytes(StandardCharsets.UTF_8);
        assertEquals(MediaFormat.Kind.SVG, MediaFormat.detectByMagic(svgWithPdfText));
        byte[] pngWithPdfMeta = new byte[]{(byte) 0x89, 'P', 'N', 'G', 0x0D, 0x0A, 0x1A, 0x0A, '%', 'P', 'D', 'F', '-', '1'};
        assertEquals(MediaFormat.Kind.RASTER_IMAGE, MediaFormat.detectByMagic(pngWithPdfMeta));
    }

    @Test
    public void detectsFormatsFromQueryPathAndFilenameParams() {
        assertEquals(MediaFormat.Kind.PDF,
                MediaFormat.detectByName("/api/workspace/raw?path=docs%2Freport.pdf&project=prj_1"));
        assertEquals(MediaFormat.Kind.PDF,
                MediaFormat.detectByName("/api/agent-sessions/s_2026/artifacts/download?path=out/slides.PDF"));
        assertEquals(MediaFormat.Kind.PDF,
                MediaFormat.detectByName("/api/media/42/raw?filename=manual.pdf"));
        assertEquals(MediaFormat.Kind.RASTER_IMAGE,
                MediaFormat.detectByName("/api/workspace/raw?path=figs%2Fchart.png"));
        assertTrue(MediaFormat.isPdfHint("", "/api/workspace/raw?path=paper.pdf", ""));
    }
}
