/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.ActivityNotFoundException;
import android.content.ContentResolver;
import android.content.ContentValues;
import android.content.Context;
import android.content.Intent;
import android.media.MediaScannerConnection;
import android.net.Uri;
import android.os.Build;
import android.os.Environment;
import android.provider.MediaStore;
import android.provider.Settings;
import android.webkit.MimeTypeMap;

import androidx.core.content.FileProvider;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.ui.Async;

import java.io.File;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.net.URLDecoder;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Authenticated media/attachment downloader & share helper for ARK Android.
 * <p>
 * On Android 10+ (API 29+), saves images to {@code Pictures/ARK Studio}, videos to
 * {@code Movies/ARK Studio}, audio to {@code Music/ARK Studio}, and other files (APK, PDF, ZIP,
 * SVG, etc.) to {@code Download/ARK Studio} via {@link MediaStore} with zero storage permission
 * prompts. Same-origin ARK credentials are attached strictly when {@link PairingLink#sameOrigin}
 * matches.
 */
public final class MediaDownload {
    private static final String SUBFOLDER = "ARK Studio";
    private static final int MAX_REDIRECTS = 3;
    private static final Pattern MEDIA_ID_RE = Pattern.compile(
            "(?:^|/)api/(?:agent/v1/)?media/(?:project/)?(\\d+)/raw(?:[?#].*)?$|^media:(\\d+)(?:@.*)?$");
    private static final Pattern UUID_PREFIX_RE = Pattern.compile("^[0-9a-fA-F]{32}-(.+)$");
    private static final Pattern DISPOSITION_UTF8_RE = Pattern.compile("(?i)filename\\*\\s*=\\s*UTF-8''([^;\\r\\n]+)");
    private static final Pattern DISPOSITION_PLAIN_RE = Pattern.compile("(?i)filename\\s*=\\s*\"?([^;\"]+)\"?");

    private MediaDownload() {}

    static final class SavedResult {
        final String displayPath;
        final String filename;
        final String mime;
        final Uri uri;

        SavedResult(String displayPath, String filename, String mime, Uri uri) {
            this.displayPath = displayPath;
            this.filename = filename;
            this.mime = mime;
            this.uri = uri;
        }
    }

    /** Downloads a media URL straight to the device (Gallery for images/videos, Downloads for files). */
    static void download(BaseActivity a, String url, String caption, String kind) {
        download(a, url, caption, kind, null);
    }

    /** Downloads a media URL scoped to {@code projectId} (falling back to {@code a.session.projectId}). */
    static void download(BaseActivity a, String url, String caption, String kind, String projectId) {
        if (url == null || url.trim().isEmpty()) return;
        String resolvedUrl = Links.absolute(a, url);
        String displayName = fallbackTitle(resolvedUrl, caption, kind);
        a.toast(a.getString(R.string.media_downloading, displayName));
        Async.run(a, () -> downloadToDevice(a, resolvedUrl, caption, kind, projectId),
                res -> a.toast(a.getString(R.string.media_downloaded_to, res.displayPath)),
                a);
    }

    /** Downloads an authenticated copy to cache and opens Android's share sheet. */
    static void share(BaseActivity a, String url, String caption, String kind) {
        share(a, url, caption, kind, null);
    }

    /** Downloads an authenticated copy scoped to {@code projectId} and opens Android's share sheet. */
    static void share(BaseActivity a, String url, String caption, String kind, String projectId) {
        if (url == null || url.trim().isEmpty()) return;
        String resolvedUrl = Links.absolute(a, url);
        String displayName = fallbackTitle(resolvedUrl, caption, kind);
        a.toast(a.getString(R.string.media_preparing_share, displayName));
        Async.run(a, () -> downloadToShareCache(a, resolvedUrl, caption, kind, projectId), cached -> {
            Uri uri = FileProvider.getUriForFile(a, a.getPackageName() + ".fileprovider", cached.file);
            Intent send = new Intent(Intent.ACTION_SEND)
                    .setType(cached.mime)
                    .putExtra(Intent.EXTRA_STREAM, uri)
                    .putExtra(Intent.EXTRA_SUBJECT, cached.filename)
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            a.startActivity(Intent.createChooser(send, a.getString(R.string.media_action_share)));
        }, a);
    }

    /** Returns true when a downloaded attachment is an Android APK package. */
    static boolean isApk(String mime, String filename) {
        if ("application/vnd.android.package-archive".equalsIgnoreCase(mime == null ? "" : mime.trim())) {
            return true;
        }
        return filename != null && filename.trim().toLowerCase(Locale.ROOT).endsWith(".apk");
    }

    /** Downloads an authenticated copy to cache and opens it with an external app (PDF, APK, video, etc.). */
    static void openWith(BaseActivity a, String url, String caption, String kind) {
        openWith(a, url, caption, kind, null);
    }

    /** Downloads an authenticated copy scoped to {@code projectId} and opens it with an external app. */
    static void openWith(BaseActivity a, String url, String caption, String kind, String projectId) {
        if (url == null || url.trim().isEmpty()) return;
        String resolvedUrl = Links.absolute(a, url);
        String displayName = fallbackTitle(resolvedUrl, caption, kind);
        a.toast(a.getString(R.string.media_preparing_share, displayName));
        Async.run(a, () -> downloadToShareCache(a, resolvedUrl, caption, kind, projectId), cached -> {
            Uri uri = FileProvider.getUriForFile(a, a.getPackageName() + ".fileprovider", cached.file);
            boolean apk = isApk(cached.mime, cached.filename);
            if (apk && Build.VERSION.SDK_INT >= Build.VERSION_CODES.O
                    && !a.getPackageManager().canRequestPackageInstalls()) {
                a.toast(a.getString(R.string.media_install_permission_needed));
                try {
                    a.startActivity(new Intent(Settings.ACTION_MANAGE_UNKNOWN_APP_SOURCES,
                            Uri.parse("package:" + a.getPackageName())));
                } catch (ActivityNotFoundException ignored) {
                }
                return;
            }
            String mime = apk ? "application/vnd.android.package-archive" : cached.mime;
            Intent view = new Intent(Intent.ACTION_VIEW)
                    .setDataAndType(uri, mime)
                    .addFlags(Intent.FLAG_GRANT_READ_URI_PERMISSION);
            if (apk) {
                view.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
                try {
                    a.startActivity(view);
                    return;
                } catch (ActivityNotFoundException ignored) {
                    // Fall through to chooser below.
                }
            }
            try {
                a.startActivity(Intent.createChooser(view, a.getString(R.string.media_action_open_with)));
            } catch (ActivityNotFoundException none) {
                a.toast(a.getString(R.string.media_no_app, cached.filename));
            }
        }, a);
    }

    private static final class CachedFile {
        final File file;
        final String filename;
        final String mime;

        CachedFile(File file, String filename, String mime) {
            this.file = file;
            this.filename = filename;
            this.mime = mime;
        }
    }

    /** Resolves the target project ID for {@code X-ARK-Project} media requests (explicit scope first, then session project). */
    static String resolveProjectHeader(String sessionProjectId, String explicitProjectId) {
        if (explicitProjectId != null && !explicitProjectId.trim().isEmpty()) {
            return explicitProjectId.trim();
        }
        return sessionProjectId == null ? "" : sessionProjectId.trim();
    }

    private static HttpURLConnection openAuthenticated(BaseActivity a, String targetUrl, String projectId)
            throws IOException, ApiException {
        String current = targetUrl;
        for (int hop = 0; hop <= MAX_REDIRECTS; hop++) {
            HttpURLConnection conn = (HttpURLConnection) new URL(current).openConnection();
            conn.setInstanceFollowRedirects(false);
            conn.setConnectTimeout(10000);
            conn.setReadTimeout(60000);
            conn.setRequestProperty("User-Agent", ArkClient.USER_AGENT);
            if (a.session != null && PairingLink.sameOrigin(a.session.serverUrl, current)) {
                conn.setRequestProperty(ArkClient.TOKEN_HEADER, a.session.token);
                conn.setRequestProperty(ArkClient.DEVICE_HEADER, ArkClient.deviceId());
                // Use X-ARK-Project (matching ArkClient.forProject) so cross-project Review Group /
                // feed attachment downloads never collide with the active working project (HTTP 409).
                String targetProject = resolveProjectHeader(a.session.projectId, projectId);
                if (!targetProject.isEmpty()) {
                    conn.setRequestProperty("X-ARK-Project", targetProject);
                }
            }
            int code = conn.getResponseCode();
            if (code == 301 || code == 302 || code == 303 || code == 307 || code == 308) {
                String loc = conn.getHeaderField("Location");
                conn.disconnect();
                if (loc == null || loc.isEmpty()) {
                    throw new ApiException(code, "HTTP_" + code, "Redirect without location");
                }
                current = new URL(new URL(current), loc).toString();
                continue;
            }
            if (code != 200) {
                String msg = conn.getResponseMessage();
                conn.disconnect();
                throw new ApiException(code, "HTTP_" + code, msg == null ? ("HTTP " + code) : msg);
            }
            return conn;
        }
        throw new IOException("Too many redirects");
    }

    private static CachedFile downloadToShareCache(BaseActivity a, String url, String caption, String kind,
                                                   String projectId)
            throws IOException, ApiException {
        HttpURLConnection conn = openAuthenticated(a, url, projectId);
        try {
            String disposition = conn.getHeaderField("Content-Disposition");
            String contentType = cleanMime(conn.getContentType());
            String filename = resolveFilename(url, caption, disposition, contentType, kind);
            String mime = inferMime(contentType, filename, kind);
            File dir = new File(a.getCacheDir(), "shared_media");
            if (!dir.exists() && !dir.mkdirs()) {
                throw new IOException("Cannot create share cache directory");
            }
            pruneOldCache(dir);
            File outFile = uniqueFile(dir, filename);
            try (InputStream in = conn.getInputStream();
                 OutputStream out = new FileOutputStream(outFile)) {
                copyStream(in, out);
            } catch (IOException err) {
                //noinspection ResultOfMethodCallIgnored
                outFile.delete();
                throw err;
            }
            return new CachedFile(outFile, filename, mime);
        } finally {
            conn.disconnect();
        }
    }

    private static SavedResult downloadToDevice(BaseActivity a, String url, String caption, String kind,
                                                String projectId)
            throws IOException, ApiException {
        HttpURLConnection conn = openAuthenticated(a, url, projectId);
        try {
            String disposition = conn.getHeaderField("Content-Disposition");
            String contentType = cleanMime(conn.getContentType());
            String filename = resolveFilename(url, caption, disposition, contentType, kind);
            String mime = inferMime(contentType, filename, kind);

            if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
                SavedResult saved = saveViaMediaStore(a, conn, filename, mime);
                if (saved != null) return saved;
            }
            return saveToLegacyFolder(a, conn, filename, mime);
        } finally {
            conn.disconnect();
        }
    }

    private static SavedResult saveViaMediaStore(Context context, HttpURLConnection conn,
                                                 String filename, String mime) throws IOException {
        if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) return null;
        Uri collection;
        String baseDir;
        if (isGalleryImageMime(mime)) {
            collection = MediaStore.Images.Media.EXTERNAL_CONTENT_URI;
            baseDir = Environment.DIRECTORY_PICTURES;
        } else if (mime.startsWith("video/")) {
            collection = MediaStore.Video.Media.EXTERNAL_CONTENT_URI;
            baseDir = Environment.DIRECTORY_MOVIES;
        } else if (mime.startsWith("audio/")) {
            collection = MediaStore.Audio.Media.EXTERNAL_CONTENT_URI;
            baseDir = Environment.DIRECTORY_MUSIC;
        } else {
            collection = MediaStore.Downloads.EXTERNAL_CONTENT_URI;
            baseDir = Environment.DIRECTORY_DOWNLOADS;
        }
        String relPath = baseDir + "/" + SUBFOLDER;
        ContentValues values = new ContentValues();
        values.put(MediaStore.MediaColumns.DISPLAY_NAME, filename);
        values.put(MediaStore.MediaColumns.MIME_TYPE, mime);
        values.put(MediaStore.MediaColumns.RELATIVE_PATH, relPath);
        values.put(MediaStore.MediaColumns.IS_PENDING, 1);

        ContentResolver resolver = context.getContentResolver();
        Uri item = resolver.insert(collection, values);
        if (item == null) return null;
        try (InputStream in = conn.getInputStream();
             OutputStream out = resolver.openOutputStream(item, "w")) {
            if (out == null) throw new IOException(context.getString(R.string.run_write_failed));
            copyStream(in, out);
        } catch (IOException err) {
            try { resolver.delete(item, null, null); } catch (RuntimeException ignored) {}
            throw err;
        }
        ContentValues done = new ContentValues();
        done.put(MediaStore.MediaColumns.IS_PENDING, 0);
        resolver.update(item, done, null, null);
        return new SavedResult(relPath + "/" + filename, filename, mime, item);
    }

    private static SavedResult saveToLegacyFolder(Context context, HttpURLConnection conn,
                                                  String filename, String mime) throws IOException {
        File dir = context.getExternalFilesDir(Environment.DIRECTORY_DOWNLOADS);
        if (dir == null) dir = new File(context.getFilesDir(), "downloads");
        File targetDir = new File(dir, SUBFOLDER);
        if (!targetDir.exists() && !targetDir.mkdirs()) {
            throw new IOException(context.getString(R.string.run_write_failed));
        }
        File dest = uniqueFile(targetDir, filename);
        try (InputStream in = conn.getInputStream();
             OutputStream out = new FileOutputStream(dest)) {
            copyStream(in, out);
        } catch (IOException err) {
            //noinspection ResultOfMethodCallIgnored
            dest.delete();
            throw err;
        }
        MediaScannerConnection.scanFile(context, new String[]{dest.getAbsolutePath()}, new String[]{mime}, null);
        return new SavedResult("Download/" + SUBFOLDER + "/" + dest.getName(), dest.getName(), mime, Uri.fromFile(dest));
    }

    private static void copyStream(InputStream in, OutputStream out) throws IOException {
        byte[] buffer = new byte[32768];
        int n;
        while ((n = in.read(buffer)) != -1) {
            out.write(buffer, 0, n);
        }
        out.flush();
    }

    private static void pruneOldCache(File dir) {
        File[] files = dir.listFiles();
        if (files == null || files.length < 16) return;
        long cutoff = System.currentTimeMillis() - 60L * 60L * 1000L;
        for (File f : files) {
            if (f.lastModified() < cutoff) {
                //noinspection ResultOfMethodCallIgnored
                f.delete();
            }
        }
    }

    private static File uniqueFile(File dir, String filename) {
        File candidate = new File(dir, filename);
        if (!candidate.exists()) return candidate;
        int dot = filename.lastIndexOf('.');
        String stem = dot > 0 ? filename.substring(0, dot) : filename;
        String ext = dot > 0 ? filename.substring(dot) : "";
        for (int i = 1; i < 100; i++) {
            File next = new File(dir, stem + " (" + i + ")" + ext);
            if (!next.exists()) return next;
        }
        return new File(dir, stem + "-" + System.currentTimeMillis() + ext);
    }

    // --------------------------------------------------------- pure helpers (unit-tested)

    /** Extracts a {@code media:<id>} reference from a URL or media string, or {@code ""} if none. */
    public static String extractMediaRef(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        String value = url.trim();
        Matcher m = MEDIA_ID_RE.matcher(value);
        if (m.find()) {
            String id = m.group(1) != null ? m.group(1) : m.group(2);
            if (id != null && !id.isEmpty()) return "media:" + id;
        }
        return "";
    }

    /** Strips ARK's 32-char hex UUID prefix (e.g. {@code 5ead...76-demo.apk} -> {@code demo.apk}). */
    public static String stripUuidPrefix(String name) {
        if (name == null) return "";
        Matcher m = UUID_PREFIX_RE.matcher(name.trim());
        return m.matches() ? m.group(1) : name.trim();
    }

    /** Parses the filename from an HTTP {@code Content-Disposition} header, or {@code ""}. */
    public static String parseDispositionFilename(String header) {
        if (header == null || header.isEmpty()) return "";
        Matcher utf8 = DISPOSITION_UTF8_RE.matcher(header);
        if (utf8.find()) {
            try {
                return URLDecoder.decode(utf8.group(1).trim(), "UTF-8");
            } catch (Exception ignored) {
                return utf8.group(1).trim();
            }
        }
        Matcher plain = DISPOSITION_PLAIN_RE.matcher(header);
        if (plain.find()) return plain.group(1).trim();
        return "";
    }

    /** Picks a clean, filesystem-safe filename with the right extension. */
    public static String resolveFilename(String url, String caption, String contentDisposition,
                                         String contentType, String kind) {
        String candidate = parseDispositionFilename(contentDisposition);
        if (candidate.isEmpty()) candidate = urlTailName(url);
        if (candidate.isEmpty() && caption != null && looksLikeFilename(caption.trim())) {
            candidate = caption.trim();
        }
        if (candidate.isEmpty() && caption != null && !caption.trim().isEmpty()) {
            candidate = caption.trim();
        }
        if (candidate.isEmpty()) {
            String ref = extractMediaRef(url);
            candidate = ref.isEmpty() ? "ark-media" : ref.replace(':', '-');
        }
        candidate = sanitizeFilename(stripUuidPrefix(candidate));
        if (candidate.isEmpty()) candidate = "ark-media";
        if (!hasFileExtension(candidate)) {
            String ext = extensionFor(cleanMime(contentType), kind);
            if (!ext.isEmpty()) candidate = candidate + "." + ext;
        }
        return candidate;
    }

    static String fallbackTitle(String url, String caption, String kind) {
        if (caption != null && !caption.trim().isEmpty()) return caption.trim();
        String tail = urlTailName(url);
        if (!tail.isEmpty()) return stripUuidPrefix(tail);
        String ref = extractMediaRef(url);
        if (!ref.isEmpty()) return ref;
        return kind == null || kind.isEmpty() ? "media" : kind;
    }

    static String cleanMime(String raw) {
        if (raw == null) return "";
        String cleaned = raw.trim().toLowerCase(Locale.ROOT);
        int semi = cleaned.indexOf(';');
        return semi >= 0 ? cleaned.substring(0, semi).trim() : cleaned;
    }

    /** Resolves an accurate MIME type from response header, filename extension, or media kind. */
    public static String inferMime(String contentType, String filename, String kind) {
        String ct = cleanMime(contentType);
        if (!ct.isEmpty() && !"application/octet-stream".equals(ct) && !"*/*".equals(ct)) {
            return ct;
        }
        String ext = fileExtension(filename);
        if (!ext.isEmpty()) {
            String known = mimeForExtension(ext);
            if (!known.isEmpty()) return known;
            String mapped = MimeTypeMap.getSingleton().getMimeTypeFromExtension(ext);
            if (mapped != null && !mapped.isEmpty()) return mapped;
        }
        if ("image".equalsIgnoreCase(kind)) return "image/png";
        if ("video".equalsIgnoreCase(kind)) return "video/mp4";
        if ("audio".equalsIgnoreCase(kind)) return "audio/mpeg";
        return ct.isEmpty() ? "application/octet-stream" : ct;
    }

    /** True for raster/animated images accepted by {@link MediaStore.Images} (SVG goes to Downloads). */
    public static boolean isGalleryImageMime(String mime) {
        return mime != null && mime.startsWith("image/") && !"image/svg+xml".equals(mime);
    }

    private static String urlTailName(String url) {
        if (url == null || url.isEmpty()) return "";
        String clean = url;
        int q = clean.indexOf('?');
        if (q >= 0) clean = clean.substring(0, q);
        int h = clean.indexOf('#');
        if (h >= 0) clean = clean.substring(0, h);
        int slash = clean.lastIndexOf('/');
        String tail = slash >= 0 && slash + 1 < clean.length() ? clean.substring(slash + 1) : "";
        if (tail.isEmpty() || "raw".equalsIgnoreCase(tail) || "download".equalsIgnoreCase(tail)) return "";
        try {
            tail = URLDecoder.decode(tail, "UTF-8");
        } catch (Exception ignored) {}
        return tail;
    }

    private static boolean looksLikeFilename(String text) {
        return text.length() <= 140 && !text.contains("/") && !text.contains("\\") && hasFileExtension(text);
    }

    private static boolean hasFileExtension(String name) {
        int dot = name.lastIndexOf('.');
        if (dot <= 0 || dot >= name.length() - 1) return false;
        String ext = name.substring(dot + 1);
        return ext.length() <= 6 && ext.matches("[A-Za-z0-9]+");
    }

    private static String fileExtension(String name) {
        if (name == null || !hasFileExtension(name)) return "";
        return name.substring(name.lastIndexOf('.') + 1).toLowerCase(Locale.ROOT);
    }

    static String sanitizeFilename(String raw) {
        if (raw == null) return "";
        String s = raw.replaceAll("[\\\\/:*?\"<>|\\r\\n\\t]+", "_").trim();
        while (s.startsWith(".")) s = s.substring(1);
        if (s.length() > 120) {
            int dot = s.lastIndexOf('.');
            if (dot > 0 && s.length() - dot <= 7) {
                String ext = s.substring(dot);
                s = s.substring(0, 120 - ext.length()) + ext;
            } else {
                s = s.substring(0, 120);
            }
        }
        return s.trim();
    }

    private static String extensionFor(String mime, String kind) {
        switch (mime) {
            case "image/png": return "png";
            case "image/jpeg":
            case "image/jpg": return "jpg";
            case "image/webp": return "webp";
            case "image/gif": return "gif";
            case "image/svg+xml": return "svg";
            case "image/bmp": return "bmp";
            case "video/mp4": return "mp4";
            case "video/webm": return "webm";
            case "video/quicktime": return "mov";
            case "video/x-matroska": return "mkv";
            case "audio/mpeg": return "mp3";
            case "audio/wav": return "wav";
            case "audio/ogg": return "ogg";
            case "audio/mp4": return "m4a";
            case "application/pdf": return "pdf";
            case "application/vnd.android.package-archive": return "apk";
            case "application/zip": return "zip";
            case "application/json": return "json";
            case "text/plain": return "txt";
            case "text/markdown": return "md";
            case "text/html": return "html";
            case "application/xhtml+xml": return "xhtml";
            case "text/csv": return "csv";
            default:
                if ("image".equalsIgnoreCase(kind)) return "png";
                if ("video".equalsIgnoreCase(kind)) return "mp4";
                if ("audio".equalsIgnoreCase(kind)) return "mp3";
                if ("html".equalsIgnoreCase(kind)) return "html";
                return "";
        }
    }

    private static String mimeForExtension(String ext) {
        switch (ext) {
            case "png": return "image/png";
            case "jpg":
            case "jpeg": return "image/jpeg";
            case "webp": return "image/webp";
            case "gif": return "image/gif";
            case "svg": return "image/svg+xml";
            case "bmp": return "image/bmp";
            case "mp4":
            case "m4v": return "video/mp4";
            case "webm": return "video/webm";
            case "mov": return "video/quicktime";
            case "mkv": return "video/x-matroska";
            case "mp3": return "audio/mpeg";
            case "wav": return "audio/wav";
            case "ogg": return "audio/ogg";
            case "m4a": return "audio/mp4";
            case "pdf": return "application/pdf";
            case "apk": return "application/vnd.android.package-archive";
            case "zip": return "application/zip";
            case "json": return "application/json";
            case "md": return "text/markdown";
            case "html":
            case "htm": return "text/html";
            case "xhtml": return "application/xhtml+xml";
            case "txt": return "text/plain";
            case "csv": return "text/csv";
            default: return "";
        }
    }
}
