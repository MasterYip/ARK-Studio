/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import com.masteryip.arkstudio.data.LinkPolicy;
import com.masteryip.arkstudio.data.PairingLink;

import java.net.URI;
import java.net.URLEncoder;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java HTML detection, server preview-token routing, and sandbox request policy for Android
 * APK multi-entry HTML preview (T-0998).
 */
public final class HtmlPreview {
    /** Maximum HTML payload size rendered in local sandbox mode (10 MiB). */
    public static final int HTML_LIMIT_BYTES = 10 * 1024 * 1024;

    public static final String PREVIEW_PREFIX = "/api/workspace/preview/";
    public static final String LOCAL_HOST = "ark-html-preview.invalid";
    public static final String LOCAL_ORIGIN = "https://" + LOCAL_HOST;
    public static final String LOCAL_PAGE_URL = LOCAL_ORIGIN + "/index.html";

    /** Strict opaque-origin CSP attached to the local sandbox response header. */
    public static final String LOCAL_CSP =
            "sandbox allow-scripts allow-forms allow-modals allow-pointer-lock; "
                    + "default-src 'none'; "
                    + "script-src 'unsafe-inline' 'unsafe-eval' blob: data:; "
                    + "style-src 'unsafe-inline' data:; "
                    + "img-src data: blob:; "
                    + "font-src data:; "
                    + "media-src data: blob:; "
                    + "connect-src 'none'; "
                    + "frame-src 'none'; "
                    + "form-action 'none'; "
                    + "base-uri 'none'";

    public static final int NAV_STAY = 0;
    public static final int NAV_EXTERNAL = 1;
    public static final int NAV_MAIL = 2;
    public static final int NAV_BLOCK = 3;

    public static final class TokenTarget {
        public final String absoluteUrl;
        public final String allowedPathPrefix;
        public final String token;

        public TokenTarget(String absoluteUrl, String allowedPathPrefix, String token) {
            this.absoluteUrl = absoluteUrl == null ? "" : absoluteUrl;
            this.allowedPathPrefix = allowedPathPrefix == null ? "" : allowedPathPrefix;
            this.token = token == null ? "" : token;
        }
    }

    private static final Pattern MEDIA_RAW_PATH = Pattern.compile(
            "^/api/(?:agent/v1/)?media/(?:project/)?(\\d+)/raw$");
    private static final Pattern WORKSPACE_FILE_PATH = Pattern.compile(
            "^/api/workspace/(?:raw|file)$");
    private static final Pattern TOKEN_RE = Pattern.compile("^[A-Za-z0-9_-]{8,128}$");

    private HtmlPreview() {}

    /** True when MIME explicitly denotes an HTML/XHTML document. */
    public static boolean isHtmlMime(String mime) {
        String clean = MediaFormat.cleanMime(mime);
        return "text/html".equals(clean) || "application/xhtml+xml".equals(clean);
    }

    /** True when a path, filename, query param, or bare extension hint denotes HTML. */
    public static boolean isHtmlExtension(String raw) {
        if (raw == null) return false;
        String trimmed = raw.trim();
        if (trimmed.isEmpty()) return false;
        String lowBare = trimmed.toLowerCase(Locale.ROOT);
        if ("html".equals(lowBare) || "htm".equals(lowBare) || "xhtml".equals(lowBare)
                || ".html".equals(lowBare) || ".htm".equals(lowBare) || ".xhtml".equals(lowBare)) {
            return true;
        }
        for (int pass = 0; pass < 2; pass++) {
            String candidate = pass == 0 ? trimmed : PdfRouting.extractFilenameQueryParam(trimmed);
            if (candidate.isEmpty()) continue;
            String s = candidate.trim();
            int h = s.indexOf('#');
            if (h >= 0) s = s.substring(0, h);
            int q = s.indexOf('?');
            String clean = (q >= 0 ? s.substring(0, q) : s).toLowerCase(Locale.ROOT);
            if (clean.endsWith(".html") || clean.endsWith(".htm") || clean.endsWith(".xhtml")) {
                return true;
            }
        }
        return false;
    }

    /** True when MIME or any filename/path/extension hint identifies an HTML file. */
    public static boolean isHtmlHint(String mime, String... hints) {
        if (isHtmlMime(mime)) return true;
        if (hints == null) return false;
        for (String h : hints) {
            if (isHtmlExtension(h)) return true;
        }
        return false;
    }

    /** True when any hint carries an explicit non-HTML extension so sniffing never hijacks code/Markdown. */
    public static boolean hasNonHtmlExplicitExtension(String... hints) {
        if (hints == null) return false;
        for (String h : hints) {
            if (h == null || h.trim().isEmpty()) continue;
            String trimmed = h.trim();
            if (isHtmlExtension(trimmed)) return false;
            for (int pass = 0; pass < 2; pass++) {
                String cand = pass == 0 ? trimmed : PdfRouting.extractFilenameQueryParam(trimmed);
                if (cand == null || cand.isEmpty()) continue;
                String clean = cand.trim();
                int idx = clean.indexOf('#');
                if (idx >= 0) clean = clean.substring(0, idx);
                idx = clean.indexOf('?');
                if (idx >= 0) clean = clean.substring(0, idx);
                int slash = clean.lastIndexOf('/');
                if (slash >= 0) clean = clean.substring(slash + 1);
                if (clean.isEmpty() || "raw".equalsIgnoreCase(clean) || "download".equalsIgnoreCase(clean)) continue;
                int dot = clean.lastIndexOf('.');
                if (dot > 0 && dot < clean.length() - 1) {
                    String ext = clean.substring(dot + 1).trim().toLowerCase(Locale.ROOT);
                    if (ext.length() <= 10 && !"html".equals(ext) && !"htm".equals(ext) && !"xhtml".equals(ext)) {
                        boolean alnum = !ext.isEmpty();
                        for (int i = 0; alnum && i < ext.length(); i++) {
                            char c = ext.charAt(i);
                            alnum = (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9');
                        }
                        if (alnum) return true;
                    }
                }
            }
        }
        return false;
    }

    /** Content sniffer for raw bytes (UTF-8 BOM tolerant; rejects binary NUL bytes and bare SVG). */
    public static boolean looksLikeHtmlBytes(byte[] bytes) {
        if (bytes == null || bytes.length < 6) return false;
        int scan = Math.min(bytes.length, 2048);
        for (int i = 0; i < scan; i++) {
            if (bytes[i] == 0) return false;
        }
        int start = (scan >= 3 && (bytes[0] & 0xFF) == 0xEF && (bytes[1] & 0xFF) == 0xBB && (bytes[2] & 0xFF) == 0xBF) ? 3 : 0;
        return looksLikeHtmlText(new String(bytes, start, scan - start, StandardCharsets.UTF_8));
    }

    /** Content sniffer for decoded text (used for extensionless HTML files). */
    public static boolean looksLikeHtmlText(String text) {
        if (text == null) return false;
        String s = (!text.isEmpty() && text.charAt(0) == (char) 0xFEFF) ? text.substring(1) : text;
        int i = 0, n = s.length();
        for (int iter = 0; iter < 8 && i < n; iter++) {
            while (i < n && Character.isWhitespace(s.charAt(i))) i++;
            if (i + 3 < n && s.startsWith("<!--", i)) {
                int end = s.indexOf("-->", i + 4);
                if (end < 0) return false;
                i = end + 3;
            } else {
                break;
            }
        }
        if (n - i < 6) return false;
        String low = s.substring(i, Math.min(n, i + 512)).toLowerCase(Locale.ROOT);
        if (low.startsWith("<svg")) return false;
        if (low.startsWith("<?xml")) {
            int hIdx = low.indexOf("<html");
            return low.contains("<!doctype html") || (hIdx >= 0 && (hIdx + 5 == low.length()
                    || low.charAt(hIdx + 5) == '>' || low.charAt(hIdx + 5) == '/' || Character.isWhitespace(low.charAt(hIdx + 5))));
        }
        if (low.startsWith("<!doctype html")) return true;
        if ((low.startsWith("<html") || low.startsWith("<head") || low.startsWith("<body"))
                && (low.length() == 5 || low.charAt(5) == '>' || low.charAt(5) == '/' || Character.isWhitespace(low.charAt(5)))) {
            return true;
        }
        return false;
    }

    /** Combined decision: render as HTML when hints say HTML, or extensionless content sniffs as HTML. */
    public static boolean shouldRenderHtml(String mime, String text, String... hints) {
        if (isHtmlHint(mime, hints)) return true;
        if (TextPreview.hasBinaryHint(mime, hints) || hasNonHtmlExplicitExtension(hints)) return false;
        return looksLikeHtmlText(text);
    }

    /** Resolves Go server {@code preview-token} endpoint for media/workspace paths, else {@code ""}. */
    public static String previewTokenEndpoint(String relPath) {
        if (relPath == null) return "";
        String trimmed = relPath.trim();
        if (!trimmed.startsWith("/") || trimmed.startsWith("//")) return "";
        int h = trimmed.indexOf('#');
        String noHash = h >= 0 ? trimmed.substring(0, h) : trimmed;
        int q = noHash.indexOf('?');
        String pathOnly = q >= 0 ? noHash.substring(0, q) : noHash;
        String project = PdfRouting.queryParam(trimmed, "project");
        String encProj = "";
        if (!project.isEmpty()) {
            try { encProj = URLEncoder.encode(project, "UTF-8").replace("+", "%20"); } catch (Exception ignored) { encProj = project; }
        }
        Matcher media = MEDIA_RAW_PATH.matcher(pathOnly);
        if (media.matches()) {
            String base = "/api/media/" + media.group(1) + "/preview-token";
            return encProj.isEmpty() ? base : (base + "?project=" + encProj);
        }
        if (WORKSPACE_FILE_PATH.matcher(pathOnly).matches()) {
            String wsPath = PdfRouting.queryParam(trimmed, "path");
            if (wsPath.isEmpty()) return "";
            String encWs;
            try { encWs = URLEncoder.encode(wsPath, "UTF-8").replace("+", "%20"); } catch (Exception ignored) { encWs = wsPath; }
            String base = "/api/workspace/preview-token?path=" + encWs;
            return encProj.isEmpty() ? base : (base + "&project=" + encProj);
        }
        return "";
    }

    /** Validates a {@code url} returned by {@code preview-token} into an absolute WebView target. */
    public static TokenTarget resolvePreviewTokenTarget(String serverUrl, String tokenUrl) {
        if (serverUrl == null || serverUrl.trim().isEmpty() || tokenUrl == null || tokenUrl.trim().isEmpty()) {
            return null;
        }
        String rel = PdfRouting.relativeServerPath(serverUrl, tokenUrl.trim());
        if (!rel.startsWith(PREVIEW_PREFIX)) return null;
        int h = rel.indexOf('#');
        String pathOnly = h >= 0 ? rel.substring(0, h) : rel;
        int q = pathOnly.indexOf('?');
        if (q >= 0) pathOnly = pathOnly.substring(0, q);
        String lowPath = pathOnly.toLowerCase(Locale.ROOT);
        if (lowPath.contains("/../") || lowPath.endsWith("/..") || lowPath.contains("%2e%2e") || lowPath.contains("\\")) {
            return null;
        }
        String rest = pathOnly.substring(PREVIEW_PREFIX.length());
        int slash = rest.indexOf('/');
        if (slash <= 0 || slash + 1 >= rest.length()) return null;
        String token = rest.substring(0, slash);
        if (!TOKEN_RE.matcher(token).matches()) return null;

        String base = serverUrl.trim();
        while (base.endsWith("/")) base = base.substring(0, base.length() - 1);
        String basePrefix = "";
        try {
            String rawPath = URI.create(base).getRawPath();
            if (rawPath != null && !rawPath.equals("/")) {
                while (rawPath.endsWith("/")) rawPath = rawPath.substring(0, rawPath.length() - 1);
                basePrefix = rawPath;
            }
        } catch (IllegalArgumentException ignored) {
            return null;
        }
        return new TokenTarget(base + rel, basePrefix + PREVIEW_PREFIX + token + "/", token);
    }

    /** Subresource & document request allowlist for server {@code preview-token} mode. */
    public static boolean isAllowedTokenPreviewRequest(
            String serverUrl, String allowedPathPrefix, String requestUrl) {
        if (requestUrl == null || requestUrl.trim().isEmpty()) return false;
        String trimmed = requestUrl.trim();
        String scheme = LinkPolicy.scheme(trimmed);
        if ("data".equals(scheme) || "blob".equals(scheme)) return true;
        if (!"http".equals(scheme) && !"https".equals(scheme)) return false;
        URI uri;
        try { uri = URI.create(trimmed); } catch (IllegalArgumentException ignored) { return false; }
        if (PairingLink.sameOrigin(serverUrl, trimmed)) {
            if (allowedPathPrefix == null || allowedPathPrefix.isEmpty()) return false;
            String reqPath = uri.getRawPath();
            if (reqPath == null || reqPath.isEmpty()) return false;
            String low = reqPath.toLowerCase(Locale.ROOT);
            if (low.contains("/../") || low.endsWith("/..") || low.contains("%2e%2e") || low.contains("\\")) return false;
            return reqPath.startsWith(allowedPathPrefix);
        }
        return "https".equals(scheme) && !LOCAL_HOST.equalsIgnoreCase(uri.getHost());
    }

    /** Subresource & document policy for local CSP sandbox mode: only synthetic page + data/blob. */
    public static boolean isAllowedLocalPreviewRequest(String requestUrl) {
        if (requestUrl == null || requestUrl.trim().isEmpty()) return false;
        String trimmed = requestUrl.trim();
        String scheme = LinkPolicy.scheme(trimmed);
        if ("data".equals(scheme) || "blob".equals(scheme)) return true;
        return isLocalPageDocumentUrl(trimmed);
    }

    /** True when {@code requestUrl} is the synthetic local sandbox document URL (ignoring fragment). */
    public static boolean isLocalPageDocumentUrl(String requestUrl) {
        if (requestUrl == null) return false;
        String s = requestUrl.trim();
        int hash = s.indexOf('#');
        if (hash >= 0) s = s.substring(0, hash);
        return LOCAL_PAGE_URL.equals(s);
    }

    /** Classifies main-frame link navigation from inside the HTML sandbox. */
    public static int classifyNavigation(
            String serverUrl, String allowedPathPrefix, String currentUrl, String targetUrl, boolean tokenMode) {
        if (targetUrl == null || targetUrl.trim().isEmpty()) return NAV_BLOCK;
        String trimmed = targetUrl.trim();
        String scheme = LinkPolicy.scheme(trimmed);
        if ("mailto".equals(scheme)) return NAV_MAIL;
        if (!"http".equals(scheme) && !"https".equals(scheme)) return NAV_BLOCK;
        String host;
        try { host = URI.create(trimmed).getHost(); } catch (IllegalArgumentException ignored) { return NAV_BLOCK; }

        if (!tokenMode) {
            if (isLocalPageDocumentUrl(trimmed)) return NAV_STAY;
            if (LOCAL_HOST.equalsIgnoreCase(host)) return NAV_BLOCK;
            if (serverUrl != null && !serverUrl.isEmpty() && PairingLink.sameOrigin(serverUrl, trimmed)) {
                return NAV_BLOCK;
            }
            return NAV_EXTERNAL;
        }
        if (PairingLink.sameOrigin(serverUrl, trimmed)) {
            return isAllowedTokenPreviewRequest(serverUrl, allowedPathPrefix, trimmed) ? NAV_STAY : NAV_BLOCK;
        }
        return LOCAL_HOST.equalsIgnoreCase(host) ? NAV_BLOCK : NAV_EXTERNAL;
    }
}
