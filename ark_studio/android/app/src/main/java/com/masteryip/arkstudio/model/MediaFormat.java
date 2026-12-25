/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.nio.charset.StandardCharsets;
import java.util.Locale;

/**
 * Pure-Java media format sniffer combining magic bytes, HTTP Content-Type, and filename/URL
 * extensions so {@code /api/media/{id}/raw} endpoints with non-extension captions reliably detect
 * SVG, animated GIF/WebP, modern raster formats (HEIF/AVIF/BMP/ICO), and PDF documents.
 */
public final class MediaFormat {
    /** Per ISO 32000-1 §7.5.2, the {@code %PDF-} header may appear anywhere in the first 1024 bytes. */
    public static final int PDF_MAGIC_SCAN_LIMIT = 1024;

    public enum Kind {
        SVG,
        GIF,
        ANIMATED_WEBP,
        WEBP,
        RASTER_IMAGE,
        PDF,
        OTHER
    }

    private MediaFormat() {}

    /** Detects format prioritizing magic bytes, then HTTP Content-Type, then filename/URL hint. */
    public static Kind detect(String contentType, String nameOrUrl, byte[] bytes) {
        Kind byMagic = detectByMagic(bytes);
        if (byMagic != Kind.OTHER) return byMagic;
        Kind byMime = detectByMime(contentType);
        if (byMime != Kind.OTHER) return byMime;
        return detectByName(nameOrUrl);
    }

    /** Sniffs the first bytes of a payload for PDF, GIF, WebP (static/animated), SVG, or raster magic. */
    public static Kind detectByMagic(byte[] bytes) {
        if (bytes == null || bytes.length < 4) return Kind.OTHER;
        // PDF: %PDF-
        if (bytes.length >= 5
                && bytes[0] == '%' && bytes[1] == 'P' && bytes[2] == 'D' && bytes[3] == 'F' && bytes[4] == '-') {
            return Kind.PDF;
        }
        // GIF: GIF87a / GIF89a
        if (bytes.length >= 6
                && bytes[0] == 'G' && bytes[1] == 'I' && bytes[2] == 'F' && bytes[3] == '8'
                && (bytes[4] == '7' || bytes[4] == '9') && bytes[5] == 'a') {
            return Kind.GIF;
        }
        // WebP: RIFF....WEBP
        if (bytes.length >= 12
                && bytes[0] == 'R' && bytes[1] == 'I' && bytes[2] == 'F' && bytes[3] == 'F'
                && bytes[8] == 'W' && bytes[9] == 'E' && bytes[10] == 'B' && bytes[11] == 'P') {
            return isAnimatedWebp(bytes) ? Kind.ANIMATED_WEBP : Kind.WEBP;
        }
        // PNG: 89 50 4E 47
        if ((bytes[0] & 0xFF) == 0x89 && bytes[1] == 'P' && bytes[2] == 'N' && bytes[3] == 'G') {
            return Kind.RASTER_IMAGE;
        }
        // JPEG: FF D8 FF
        if ((bytes[0] & 0xFF) == 0xFF && (bytes[1] & 0xFF) == 0xD8 && (bytes[2] & 0xFF) == 0xFF) {
            return Kind.RASTER_IMAGE;
        }
        // BMP: BM
        if (bytes[0] == 'B' && bytes[1] == 'M') {
            return Kind.RASTER_IMAGE;
        }
        // ICO: 00 00 01 00
        if (bytes[0] == 0x00 && bytes[1] == 0x00 && bytes[2] == 0x01 && bytes[3] == 0x00) {
            return Kind.RASTER_IMAGE;
        }
        // ISOBMFF HEIF / HEIC / AVIF: ....ftyp(avif|avis|heic|heix|hevc|mif1|msf1)
        if (bytes.length >= 12
                && bytes[4] == 'f' && bytes[5] == 't' && bytes[6] == 'y' && bytes[7] == 'p') {
            String brand = new String(bytes, 8, 4, StandardCharsets.US_ASCII).toLowerCase(Locale.ROOT);
            if ("avif".equals(brand) || "avis".equals(brand) || "heic".equals(brand)
                    || "heix".equals(brand) || "hevc".equals(brand)
                    || "mif1".equals(brand) || "msf1".equals(brand)) {
                return Kind.RASTER_IMAGE;
            }
        }
        // SVG XML text sniff within leading 2 KB (allows BOM, whitespace, XML prolog, comments, DOCTYPE)
        if (looksLikeSvg(bytes)) {
            return Kind.SVG;
        }
        // PDF header anywhere within leading 1024 bytes (e.g. BOM, whitespace, or wrapper preamble)
        if (findPdfMagicOffset(bytes) >= 0) {
            return Kind.PDF;
        }
        return Kind.OTHER;
    }

    /** Returns the byte offset of {@code %PDF-} within the first {@link #PDF_MAGIC_SCAN_LIMIT} bytes, or {@code -1}. */
    public static int findPdfMagicOffset(byte[] bytes) {
        if (bytes == null || bytes.length < 5) return -1;
        int limit = Math.min(bytes.length, PDF_MAGIC_SCAN_LIMIT) - 5;
        for (int i = 0; i <= limit; i++) {
            if (bytes[i] == '%' && bytes[i + 1] == 'P' && bytes[i + 2] == 'D'
                    && bytes[i + 3] == 'F' && bytes[i + 4] == '-') {
                if (i == 0 || i + 5 >= bytes.length) return i;
                byte ver = bytes[i + 5];
                if (ver >= '0' && ver <= '9') return i;
            }
        }
        return -1;
    }

    private static boolean isAnimatedWebp(byte[] bytes) {
        if (bytes.length >= 21
                && bytes[12] == 'V' && bytes[13] == 'P' && bytes[14] == '8' && bytes[15] == 'X') {
            // Byte 20 bit 1 (0x02) in VP8X extended header indicates Animation flag.
            if ((bytes[20] & 0x02) != 0) return true;
        }
        // Scan first 4 KB for an ANIM chunk FourCC as secondary check.
        int limit = Math.min(bytes.length - 4, 4096);
        for (int i = 12; i <= limit; i++) {
            if (bytes[i] == 'A' && bytes[i + 1] == 'N' && bytes[i + 2] == 'I' && bytes[i + 3] == 'M') {
                return true;
            }
        }
        return false;
    }

    private static boolean looksLikeSvg(byte[] bytes) {
        int off = 0;
        if (bytes.length >= 3
                && (bytes[0] & 0xFF) == 0xEF && (bytes[1] & 0xFF) == 0xBB && (bytes[2] & 0xFF) == 0xBF) {
            off = 3;
        }
        int len = Math.min(bytes.length - off, 2048);
        if (len < 4) return false;
        // Reject obvious binary payloads containing NUL bytes in prefix.
        for (int i = off; i < off + len; i++) {
            if (bytes[i] == 0) return false;
        }
        String head = new String(bytes, off, len, StandardCharsets.UTF_8).trim().toLowerCase(Locale.ROOT);
        if (head.isEmpty() || head.charAt(0) != '<') return false;
        if (head.startsWith("<svg")) return true;
        if (head.startsWith("<?xml") || head.startsWith("<!--") || head.startsWith("<!doctype")) {
            int svgIdx = head.indexOf("<svg");
            if (svgIdx >= 0) {
                int next = svgIdx + 4;
                if (next >= head.length()) return true;
                char ch = head.charAt(next);
                return Character.isWhitespace(ch) || ch == '>' || ch == '/';
            }
        }
        return false;
    }

    public static Kind detectByMime(String contentType) {
        String mime = cleanMime(contentType);
        if (mime.isEmpty()) return Kind.OTHER;
        if ("application/pdf".equals(mime)) return Kind.PDF;
        if ("image/svg+xml".equals(mime)) return Kind.SVG;
        if ("image/gif".equals(mime)) return Kind.GIF;
        if ("image/webp".equals(mime)) return Kind.WEBP;
        if (mime.startsWith("image/")) return Kind.RASTER_IMAGE;
        return Kind.OTHER;
    }

    public static Kind detectByName(String nameOrUrl) {
        Kind byPath = detectByCleanName(stripQueryAndFragment(nameOrUrl));
        if (byPath != Kind.OTHER) return byPath;
        if (nameOrUrl != null && nameOrUrl.indexOf('?') >= 0) {
            String qp = PdfRouting.extractFilenameQueryParam(nameOrUrl);
            if (!qp.isEmpty()) {
                return detectByCleanName(stripQueryAndFragment(qp));
            }
        }
        return Kind.OTHER;
    }

    private static Kind detectByCleanName(String clean) {
        if (clean.isEmpty()) return Kind.OTHER;
        if (clean.endsWith(".pdf")) return Kind.PDF;
        if (clean.endsWith(".svg") || clean.endsWith(".svgz")) return Kind.SVG;
        if (clean.endsWith(".gif")) return Kind.GIF;
        if (clean.endsWith(".webp")) return Kind.WEBP;
        if (clean.endsWith(".png") || clean.endsWith(".jpg") || clean.endsWith(".jpeg")
                || clean.endsWith(".bmp") || clean.endsWith(".avif") || clean.endsWith(".heic")
                || clean.endsWith(".heif") || clean.endsWith(".ico")) {
            return Kind.RASTER_IMAGE;
        }
        return Kind.OTHER;
    }

    public static boolean isPdfHint(String mime, String nameOrUrl, String ext) {
        if ("PDF".equalsIgnoreCase(ext == null ? "" : ext.trim())) return true;
        return detectByMime(mime) == Kind.PDF || detectByName(nameOrUrl) == Kind.PDF;
    }

    public static boolean isSvg(Kind kind) {
        return kind == Kind.SVG;
    }

    public static boolean isAnimated(Kind kind) {
        return kind == Kind.GIF || kind == Kind.ANIMATED_WEBP;
    }

    public static boolean isImage(Kind kind) {
        return kind == Kind.SVG || kind == Kind.GIF || kind == Kind.ANIMATED_WEBP
                || kind == Kind.WEBP || kind == Kind.RASTER_IMAGE;
    }

    public static boolean shouldPreserveRawBytes(Kind kind) {
        return kind == Kind.SVG || kind == Kind.GIF || kind == Kind.ANIMATED_WEBP;
    }

    public static String mimeFor(Kind kind, String fallback) {
        if (kind == Kind.SVG) return "image/svg+xml";
        if (kind == Kind.GIF) return "image/gif";
        if (kind == Kind.ANIMATED_WEBP || kind == Kind.WEBP) return "image/webp";
        if (kind == Kind.PDF) return "application/pdf";
        String clean = cleanMime(fallback);
        return clean.isEmpty() ? "application/octet-stream" : clean;
    }

    public static String cleanMime(String raw) {
        if (raw == null) return "";
        String trimmed = raw.trim().toLowerCase(Locale.ROOT);
        int semi = trimmed.indexOf(';');
        if (semi >= 0) trimmed = trimmed.substring(0, semi).trim();
        return trimmed;
    }

    private static String stripQueryAndFragment(String raw) {
        if (raw == null) return "";
        String s = raw.trim().toLowerCase(Locale.ROOT);
        int h = s.indexOf('#');
        if (h >= 0) s = s.substring(0, h);
        int q = s.indexOf('?');
        if (q >= 0) s = s.substring(0, q);
        return s;
    }
}
