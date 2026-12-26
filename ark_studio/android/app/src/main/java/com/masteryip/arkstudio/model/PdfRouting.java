/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import com.masteryip.arkstudio.data.LinkPolicy;
import com.masteryip.arkstudio.data.PairingLink;

import java.net.URI;
import java.net.URLDecoder;
import java.net.URLEncoder;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java PDF & attachment routing helpers shared across {@code WebActivity},
 * {@code MediaActivity}, {@code WorkspaceFilesActivity}, {@code SimpleDetailLinkNavigator},
 * {@code AssistantMessageViews}, {@code ReviewUi}, {@code NodeActivity}, and {@code MediaMenu}
 * (T-0994). Keeping all URL/type/routing classification pure Java lets the full regression suite
 * execute on JVM across all build variants while keeping DEX method count minimal.
 */
public final class PdfRouting {
    public static final int MODE_IMAGE = 0;
    public static final int MODE_VIDEO = 1;
    public static final int MODE_PDF = 2;
    public static final int MODE_HTML = 3;

    public static final int ROUTE_TEXT = 0;
    public static final int ROUTE_PDF = 1;
    public static final int ROUTE_IMAGE = 2;
    public static final int ROUTE_VIDEO = 3;
    public static final int ROUTE_HTML = 4;

    public static final int LINK_MEDIA_RAW = 1;
    public static final int LINK_ATTACHMENT = 2;
    public static final int LINK_MEDIA_IMAGE = 3;
    public static final int LINK_MEDIA_VIDEO = 4;
    public static final int LINK_WORKSPACE_TREE = 5;
    public static final int LINK_WORKSPACE_PREVIEW = 6;

    public static final class WebPdfTarget {
        public final boolean sameOrigin;
        public final String relativePath;
        public final String absoluteUrl;
        public final String title;
        public final String filename;
        public final String projectId;

        public WebPdfTarget(boolean sameOrigin, String relativePath, String absoluteUrl,
                            String title, String filename, String projectId) {
            this.sameOrigin = sameOrigin;
            this.relativePath = relativePath == null ? "" : relativePath;
            this.absoluteUrl = absoluteUrl == null ? "" : absoluteUrl;
            this.title = title == null ? "" : title;
            this.filename = filename == null ? "" : filename;
            this.projectId = projectId == null ? "" : projectId;
        }
    }

    public static final class SimpleLinkAction {
        public final int type;
        public final String relativePath;
        public final String targetPath;
        public final String runId;
        public final long mediaId;
        public final String title;
        public final String filename;
        public final String ext;
        public final String projectId;

        public SimpleLinkAction(int type, String relativePath, String targetPath, String runId,
                                long mediaId, String title, String filename, String ext, String projectId) {
            this.type = type;
            this.relativePath = relativePath == null ? "" : relativePath;
            this.targetPath = targetPath == null ? "" : targetPath;
            this.runId = runId == null ? "" : runId;
            this.mediaId = mediaId;
            this.title = title == null ? "" : title;
            this.filename = filename == null ? "" : filename;
            this.ext = ext == null ? "" : ext;
            this.projectId = projectId == null ? "" : projectId;
        }
    }

    private static final Pattern MEDIA_RAW_PATH = Pattern.compile(
            "^/api/(?:agent/v1/)?media/(?:project/)?(\\d+)/raw$");
    private static final Pattern SESSION_ARTIFACT_PATH = Pattern.compile(
            "^/api/agent-sessions/([^/]+)/artifacts/(download|read)$");
    private static final Pattern CD_UTF8 = Pattern.compile("(?i)filename\\*\\s*=\\s*UTF-8''([^;\\r\\n]+)");
    private static final Pattern CD_PLAIN = Pattern.compile("(?i)filename\\s*=\\s*\"?([^;\"]+)\"?");

    /**
     * Injected on same-origin ARK pages inside {@code WebActivity} so embedded PDF iframes
     * ({@code .iv-pdf}, {@code .ed-pdf}, and non-sandboxed PDF {@code .topic-art-frame}) never
     * stay blank on Android WebView (which has no built-in PDF plugin). When T-0993 is active on
     * the server, {@code pdf-preview.js} already detects {@code window.ARKAndroidPdf.open} and
     * renders its own native button without creating an {@code iframe.iv-pdf}.
     */
    public static final String WEB_PDF_FALLBACK_JS = "(function(){"
            + "if(window.__arkAndroidPdfHooked||!window.ARKAndroidPdf||typeof window.ARKAndroidPdf.open!=='function')return;"
            + "window.__arkAndroidPdfHooked=true;"
            + "function isPdfFrame(f){"
            + "if(!f||f.tagName!=='IFRAME'||f.dataset.arkNativePdf==='1')return false;"
            + "var cls=String(f.className||'');"
            + "var src=String(f.getAttribute('src')||f.src||'').trim();"
            + "if(!src||src==='about:blank')return false;"
            + "if(f.hasAttribute('sandbox'))return false;"
            + "if(/\\b(iv-pdf|ed-pdf)\\b/.test(cls))return true;"
            + "if(/\\btopic-art-frame\\b/.test(cls)){"
            + "var low=src.toLowerCase();"
            + "return /\\.pdf(?:[?#]|$)/.test(low)||/[?&](?:path|filename)=[^&#]*\\.pdf(?:[&#]|$)/i.test(low);"
            + "}"
            + "return false;"
            + "}"
            + "function patch(f){"
            + "if(!isPdfFrame(f))return;"
            + "f.dataset.arkNativePdf='1';"
            + "var src=String(f.getAttribute('src')||f.src||'').trim();"
            + "var title=String(f.getAttribute('title')||'PDF').trim()||'PDF';"
            + "var host=f.parentElement;if(!host)return;"
            + "f.style.display='none';"
            + "var box=document.createElement('div');"
            + "box.className='ark-android-pdf-card';"
            + "box.style.cssText='display:flex;flex-direction:column;align-items:center;justify-content:center;gap:12px;padding:24px;min-height:220px;width:100%;box-sizing:border-box;text-align:center;';"
            + "var badge=document.createElement('div');"
            + "badge.textContent='PDF';"
            + "badge.style.cssText='font-weight:700;font-size:12px;padding:4px 10px;border-radius:999px;background:rgba(217,119,6,0.16);color:#d97706;';"
            + "var lbl=document.createElement('div');"
            + "lbl.textContent=title;"
            + "lbl.style.cssText='font-size:14px;font-weight:600;max-width:90%;word-break:break-word;';"
            + "var btn=document.createElement('button');"
            + "btn.type='button';"
            + "btn.className='btn primary sm';"
            + "btn.textContent=/^zh/i.test(document.documentElement.lang||navigator.language||'')?'在原生 PDF 查看器中打开':'Open in native PDF viewer';"
            + "btn.style.cssText='padding:10px 18px;border-radius:999px;border:none;background:#2563eb;color:#fff;font-size:14px;font-weight:600;cursor:pointer;';"
            + "btn.onclick=function(e){e.preventDefault();e.stopPropagation();window.ARKAndroidPdf.open(src,title);};"
            + "box.appendChild(badge);box.appendChild(lbl);box.appendChild(btn);"
            + "host.insertBefore(box,f);"
            + "}"
            + "function scan(){var list=document.querySelectorAll('iframe.iv-pdf,iframe.ed-pdf,iframe.topic-art-frame');for(var i=0;i<list.length;i++)patch(list[i]);}"
            + "scan();"
            + "if(typeof MutationObserver==='function'&&document.body){"
            + "new MutationObserver(function(){scan();}).observe(document.body,{childList:true,subtree:true,attributes:true,attributeFilter:['src']});"
            + "}"
            + "})();";

    private PdfRouting() {}

    /**
     * Classifies how {@code MediaActivity} should handle an intent without falsely defaulting
     * non-image kinds ({@code "pdf"}, {@code "file"}, or {@code ""}) into video playback.
     */
    public static int classifyMediaViewerMode(String kind, String url, String caption) {
        String k = kind == null ? "" : kind.trim().toLowerCase(Locale.ROOT);
        if ("pdf".equals(k) || MediaFormat.isPdfHint("", url, "") || MediaFormat.isPdfHint("", caption, "")) {
            return MODE_PDF;
        }
        if ("html".equals(k) || HtmlPreview.isHtmlHint("", url, caption)) {
            return MODE_HTML;
        }
        if ("video".equals(k) || "audio".equals(k)) return MODE_VIDEO;
        if ("image".equals(k)) return MODE_IMAGE;
        return (isVideoPath(url) || isVideoPath(caption)) ? MODE_VIDEO : MODE_IMAGE;
    }

    /** True when a URL, filename, or query {@code ?path=}/{@code ?filename=} points to a video. */
    public static boolean isVideoPath(String raw) {
        if (raw == null || raw.trim().isEmpty()) return false;
        String trimmed = raw.trim();
        for (int pass = 0; pass < 2; pass++) {
            String candidate = pass == 0 ? trimmed : extractFilenameQueryParam(trimmed);
            if (candidate.isEmpty()) continue;
            String low = stripQueryAndFragment(candidate).toLowerCase(Locale.ROOT);
            if (low.endsWith(".mp4") || low.endsWith(".webm") || low.endsWith(".mov")
                    || low.endsWith(".m4v") || low.endsWith(".mkv")) {
                return true;
            }
        }
        return false;
    }

    /** Classifies {@code WorkspaceFilesActivity} preview launch targets before hitting {@code /file}. */
    public static int classifyWorkspacePreview(String path) {
        if (path == null || path.trim().isEmpty()) return ROUTE_TEXT;
        MediaFormat.Kind fmt = MediaFormat.detect("", path, null);
        if (fmt == MediaFormat.Kind.PDF) return ROUTE_PDF;
        if (MediaFormat.isImage(fmt)) return ROUTE_IMAGE;
        if (isVideoPath(path)) return ROUTE_VIDEO;
        return HtmlPreview.isHtmlExtension(path) ? ROUTE_HTML : ROUTE_TEXT;
    }

    /** True when a WebView navigation or download targets a PDF document. */
    public static boolean isPdfDownload(String url, String mime, String contentDisposition) {
        if (MediaFormat.isPdfHint(mime, url, "")) return true;
        if (contentDisposition == null || contentDisposition.isEmpty()) return false;
        String cdName = "";
        Matcher utf8 = CD_UTF8.matcher(contentDisposition);
        if (utf8.find()) cdName = decodeUtf8(utf8.group(1).trim());
        else {
            Matcher plain = CD_PLAIN.matcher(contentDisposition);
            if (plain.find()) cdName = plain.group(1).trim();
        }
        return !cdName.isEmpty() && MediaFormat.detectByName(cdName) == MediaFormat.Kind.PDF;
    }

    /**
     * Resolves a PDF URL coming from {@code WebActivity} into a same-origin native target or
     * credential-free external target. Returns {@code null} for blocked/invalid schemes.
     */
    public static WebPdfTarget resolveWebPdfTarget(
            String serverUrl, String rawUrl, String title, String fallbackProjectId) {
        if (rawUrl == null) return null;
        String value = rawUrl.trim();
        if (value.isEmpty() || value.startsWith("//")) return null;
        String scheme = LinkPolicy.scheme(value);
        if (!scheme.isEmpty() && !"http".equals(scheme) && !"https".equals(scheme)) return null;
        String rel = relativeServerPath(serverUrl, value);
        String cleanTitle = title == null ? "" : title.trim();
        String derivedName = deriveFileName(value);
        String displayTitle = !cleanTitle.isEmpty() ? cleanTitle : (!derivedName.isEmpty() ? derivedName : "PDF");
        String filename = !derivedName.isEmpty() ? derivedName : displayTitle;
        if (!rel.isEmpty()) {
            String queryProject = queryParam(rel, "project");
            String project = !queryProject.isEmpty() ? queryProject
                    : (fallbackProjectId == null ? "" : fallbackProjectId.trim());
            String base = serverUrl == null ? "" : serverUrl.trim();
            while (base.endsWith("/")) base = base.substring(0, base.length() - 1);
            String abs = base.isEmpty() ? rel : (base + (rel.startsWith("/") ? rel : ("/" + rel)));
            return new WebPdfTarget(true, rel, abs, displayTitle, filename, project);
        }
        return ("http".equals(scheme) || "https".equals(scheme))
                ? new WebPdfTarget(false, "", value, displayTitle, filename, "")
                : null;
    }

    /**
     * Resolves relative or same-origin absolute ARK API document/media links for
     * {@code SimpleDetailLinkNavigator}.
     */
    public static SimpleLinkAction resolveServerApiLink(
            String serverUrl, String href, String fallbackProjectId) {
        if (href == null || href.trim().isEmpty()) return null;
        String rel = relativeServerPath(serverUrl, href.trim());
        if (rel.isEmpty() || !rel.startsWith("/api/")) return null;

        String pathOnly = stripQueryAndFragment(rel);
        String queryProject = queryParam(rel, "project");
        String project = !queryProject.isEmpty() ? queryProject
                : (fallbackProjectId == null ? "" : fallbackProjectId.trim());

        Matcher mediaMatcher = MEDIA_RAW_PATH.matcher(pathOnly);
        if (mediaMatcher.matches()) {
            long id = 0L;
            try { id = Long.parseLong(mediaMatcher.group(1)); } catch (Exception ignored) {}
            String fname = queryParam(rel, "filename");
            String ext = extractExtensionHint(fname, "", rel, "");
            String title = !fname.isEmpty() ? fname : (id > 0 ? "media-" + id : "attachment");
            return new SimpleLinkAction(LINK_MEDIA_RAW, rel, "", "", id, title, fname, ext, project);
        }

        if (pathOnly.startsWith("/api/workspace/")) {
            String target = queryParam(rel, "path");
            if (target.isEmpty()) return null;
            String label = deriveFileName(target);
            if (label.isEmpty()) label = target;
            if (pathOnly.endsWith("/tree")) {
                return new SimpleLinkAction(LINK_WORKSPACE_TREE, rel, target, "", 0L, label, label, "", project);
            }
            int route = classifyWorkspacePreview(target);
            String rawEndpoint = "/api/workspace/raw?path=" + encodeQuery(target)
                    + (project.isEmpty() ? "" : "&project=" + encodeQuery(project));
            if (route == ROUTE_PDF || route == ROUTE_HTML) {
                return new SimpleLinkAction(LINK_ATTACHMENT, rawEndpoint, target, "", 0L, label, label,
                        route == ROUTE_HTML ? "html" : "pdf", project);
            }
            if (route == ROUTE_IMAGE || route == ROUTE_VIDEO) {
                return new SimpleLinkAction(route == ROUTE_VIDEO ? LINK_MEDIA_VIDEO : LINK_MEDIA_IMAGE,
                        rawEndpoint, target, "", 0L, label, label, "", project);
            }
            if (pathOnly.endsWith("/raw")) {
                return new SimpleLinkAction(LINK_ATTACHMENT, rel, target, "", 0L, label, label,
                        extractExtensionHint(label, label, target, ""), project);
            }
            return new SimpleLinkAction(LINK_WORKSPACE_PREVIEW, rel, target, "", 0L, label, label, "", project);
        }

        Matcher artMatcher = SESSION_ARTIFACT_PATH.matcher(pathOnly);
        if (artMatcher.matches()) {
            String runId = decodeUtf8(artMatcher.group(1));
            String target = queryParam(rel, "path");
            if (target.isEmpty()) return null;
            String label = deriveFileName(target);
            if (label.isEmpty()) label = target;
            int route = classifyWorkspacePreview(target);
            String downloadEndpoint = "/api/agent-sessions/" + artMatcher.group(1)
                    + "/artifacts/download?path=" + encodeQuery(target)
                    + (project.isEmpty() ? "" : "&project=" + encodeQuery(project));
            if (route == ROUTE_PDF || route == ROUTE_HTML) {
                return new SimpleLinkAction(LINK_ATTACHMENT, downloadEndpoint, target, runId, 0L, label, label,
                        route == ROUTE_HTML ? "html" : "pdf", project);
            }
            if (route == ROUTE_IMAGE || route == ROUTE_VIDEO) {
                return new SimpleLinkAction(route == ROUTE_VIDEO ? LINK_MEDIA_VIDEO : LINK_MEDIA_IMAGE,
                        downloadEndpoint, target, runId, 0L, label, label, "", project);
            }
            return new SimpleLinkAction(LINK_ATTACHMENT, downloadEndpoint, target, runId, 0L, label, label,
                    extractExtensionHint(label, label, target, ""), project);
        }
        return null;
    }

    /** True when a media/attachment item should route through {@code openNonMediaAttachment}. */
    public static boolean isNonMediaAttachment(
            boolean isImageFlag, String kind, String previewKind, String mime, String url, String caption) {
        String k = kind == null ? "" : kind.trim().toLowerCase(Locale.ROOT);
        String pk = previewKind == null ? "" : previewKind.trim().toLowerCase(Locale.ROOT);
        String m = MediaFormat.cleanMime(mime);
        if ("pdf".equals(k) || "pdf".equals(pk)
                || MediaFormat.isPdfHint(m, url, "") || MediaFormat.isPdfHint(m, caption, "")
                || "html".equals(k) || "html".equals(pk)
                || HtmlPreview.isHtmlHint(m, url, caption)) {
            return true;
        }
        if (isImageFlag || "image".equals(k) || "image".equals(pk) || m.startsWith("image/")
                || MediaFormat.isImage(MediaFormat.detectByName(url))
                || MediaFormat.isImage(MediaFormat.detectByName(caption))) {
            return false;
        }
        return !("video".equals(k) || "video".equals(pk) || "audio".equals(k) || "audio".equals(pk)
                || m.startsWith("video/") || m.startsWith("audio/")
                || isVideoPath(url) || isVideoPath(caption));
    }

    /** Extracts a compact uppercase extension hint (e.g. {@code "PDF"}, {@code "MD"}) for routing. */
    public static String extractExtensionHint(String filename, String caption, String url, String mime) {
        if (MediaFormat.isPdfHint(mime, filename, "")
                || MediaFormat.isPdfHint(mime, caption, "")
                || MediaFormat.isPdfHint(mime, url, "")) {
            return "PDF";
        }
        if (HtmlPreview.isHtmlHint(mime, filename, caption, url)) {
            return "HTML";
        }
        String[] candidates = {filename, caption, deriveFileName(url)};
        for (String c : candidates) {
            if (c == null || c.trim().isEmpty()) continue;
            String clean = stripQueryAndFragment(c.trim());
            int slash = clean.lastIndexOf('/');
            if (slash >= 0) clean = clean.substring(slash + 1);
            int dot = clean.lastIndexOf('.');
            if (dot > 0 && dot < clean.length() - 1) {
                String ext = clean.substring(dot + 1).trim();
                if (ext.length() >= 1 && ext.length() <= 6) {
                    boolean alnum = true;
                    for (int i = 0; i < ext.length(); i++) {
                        char ch = ext.charAt(i);
                        if (!((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9'))) {
                            alnum = false;
                            break;
                        }
                    }
                    if (alnum) return ext.toUpperCase(Locale.ROOT);
                }
            }
        }
        return "";
    }

    /** Extracts a same-origin relative path (e.g. {@code /api/media/12/raw}) or {@code ""} if off-origin. */
    public static String relativeServerPath(String serverUrl, String absOrRelUrl) {
        if (absOrRelUrl == null) return "";
        String trimmed = absOrRelUrl.trim();
        if (trimmed.isEmpty()) return "";
        if (trimmed.startsWith("/") && !trimmed.startsWith("//")) return trimmed;
        if (serverUrl == null || serverUrl.trim().isEmpty() || !PairingLink.sameOrigin(serverUrl, trimmed)) return "";
        try {
            URI uri = URI.create(trimmed);
            String path = uri.getRawPath();
            if (path == null || !path.startsWith("/") || path.startsWith("//")) return "";
            String prefix = URI.create(serverUrl.trim()).getRawPath();
            if (prefix != null && !prefix.equals("/")) {
                while (prefix.endsWith("/")) prefix = prefix.substring(0, prefix.length() - 1);
                if (path.startsWith(prefix + "/")) path = path.substring(prefix.length());
            }
            String query = uri.getRawQuery();
            return query == null || query.isEmpty() ? path : (path + "?" + query);
        } catch (IllegalArgumentException ignored) {
            return "";
        }
    }

    /** Extracts a query parameter value without regex splitting (perf-ratchet safe). */
    public static String queryParam(String url, String key) {
        if (url == null || key == null || key.isEmpty()) return "";
        int q = url.indexOf('?');
        if (q < 0 || q + 1 >= url.length()) return "";
        int end = url.indexOf('#', q + 1);
        String query = end >= 0 ? url.substring(q + 1, end) : url.substring(q + 1);
        int start = 0;
        while (start <= query.length()) {
            int amp = query.indexOf('&', start);
            String pair = amp >= 0 ? query.substring(start, amp) : query.substring(start);
            if (!pair.isEmpty()) {
                int eq = pair.indexOf('=');
                String name = eq >= 0 ? pair.substring(0, eq) : pair;
                if (key.equalsIgnoreCase(decodeUtf8(name))) {
                    return eq >= 0 ? decodeUtf8(pair.substring(eq + 1)) : "";
                }
            }
            if (amp < 0) break;
            start = amp + 1;
        }
        return "";
    }

    static String extractFilenameQueryParam(String url) {
        String p = queryParam(url, "path");
        if (!p.isEmpty()) return p;
        p = queryParam(url, "filename");
        if (!p.isEmpty()) return p;
        p = queryParam(url, "file");
        return !p.isEmpty() ? p : queryParam(url, "name");
    }

    private static String deriveFileName(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        String src = extractFilenameQueryParam(url);
        if (src.isEmpty()) src = stripQueryAndFragment(url.trim());
        while (src.endsWith("/") && src.length() > 1) src = src.substring(0, src.length() - 1);
        int slash = src.lastIndexOf('/');
        String tail = slash >= 0 && slash + 1 < src.length() ? src.substring(slash + 1) : src;
        if (tail.isEmpty() || "raw".equalsIgnoreCase(tail) || "download".equalsIgnoreCase(tail)) return "";
        return decodeUtf8(tail);
    }

    private static String stripQueryAndFragment(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        int h = s.indexOf('#');
        if (h >= 0) s = s.substring(0, h);
        int q = s.indexOf('?');
        return q >= 0 ? s.substring(0, q) : s;
    }

    private static String decodeUtf8(String value) {
        if (value == null || value.isEmpty()) return "";
        try { return URLDecoder.decode(value, "UTF-8"); } catch (Exception ignored) { return value; }
    }

    private static String encodeQuery(String value) {
        try { return URLEncoder.encode(value, "UTF-8").replace("+", "%20"); } catch (Exception ignored) { return value; }
    }
}
