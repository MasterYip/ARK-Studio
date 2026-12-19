/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.app.Activity;
import android.content.Context;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.drawable.Animatable;
import android.graphics.drawable.Drawable;
import android.os.Build;
import android.util.LruCache;
import android.view.View;
import android.webkit.WebResourceResponse;
import android.webkit.WebView;
import android.widget.ImageView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.model.MediaFormat;

import java.io.ByteArrayInputStream;
import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.io.IOException;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.security.NoSuchAlgorithmException;
import java.util.ArrayList;
import java.util.Collections;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.atomic.AtomicLong;
import java.util.function.Consumer;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Authenticated image loading (token in header, same origin only) with an in-memory LRU cache,
 * bounded disk LRU cache ({@code cacheDir/img_cache}), automatic server {@code /thumb} loading,
 * and native multi-format support (SVG, animated GIF/WebP, HEIF/AVIF/BMP/ICO, PNG/JPEG).
 */
public final class Images {
    private static final long DISK_CACHE_MAX_BYTES = 40L * 1024 * 1024;
    private static final long DISK_CACHE_TRIM_TARGET = 30L * 1024 * 1024;
    private static final int DISK_RAW_LIMIT_BYTES = 512 * 1024;
    private static final long STALE_TMP_MS = 5L * 60 * 1000;
    private static final int THUMB_CONNECT_TIMEOUT_MS = 4000;
    private static final int THUMB_READ_TIMEOUT_MS = 5000;
    private static final int DIRECT_THUMB_READ_TIMEOUT_MS = 6000;
    private static final int RAW_CONNECT_TIMEOUT_MS = 8000;
    private static final int RAW_READ_TIMEOUT_MS = 30000;
    private static final int THUMB_UNAVAILABLE_MAX = 512;
    private static final Pattern MEDIA_RAW_URL = Pattern.compile("^(.*)/api/media/([^/?#]+)/raw$");
    private static final Object DISK_EVICT_LOCK = new Object();
    private static final AtomicLong DISK_APPROX_BYTES = new AtomicLong(-1L);
    private static final Map<String, Boolean> THUMB_UNAVAILABLE = Collections.synchronizedMap(
            new LinkedHashMap<String, Boolean>(64, 0.75f, true) {
                @Override
                protected boolean removeEldestEntry(Map.Entry<String, Boolean> eldest) {
                    return size() > THUMB_UNAVAILABLE_MAX;
                }
            });
    private static final ConcurrentHashMap<String, CompletableFuture<LoadResult>> IN_FLIGHT =
            new ConcurrentHashMap<>();

    /** Raw fetched media payload with HTTP Content-Type and magic-byte sniffed format. */
    public static final class Payload {
        public final byte[] data;
        public final String contentType;
        public final MediaFormat.Kind format;

        Payload(byte[] data, String contentType, MediaFormat.Kind format) {
            this.data = data == null ? new byte[0] : data;
            this.contentType = contentType == null ? "" : contentType;
            this.format = format == null ? MediaFormat.Kind.OTHER : format;
        }
    }

    private static final class LoadResult {
        final Bitmap bitmap;
        final Drawable drawable;
        final byte[] svgBytes;

        private LoadResult(Bitmap bitmap, Drawable drawable, byte[] svgBytes) {
            this.bitmap = bitmap;
            this.drawable = drawable;
            this.svgBytes = svgBytes;
        }

        static LoadResult ofBitmap(Bitmap b) { return b == null ? null : new LoadResult(b, null, null); }
        static LoadResult ofDrawable(Drawable d) { return d == null ? null : new LoadResult(null, d, null); }
        static LoadResult ofSvg(byte[] svg) { return svg == null || svg.length == 0 ? null : new LoadResult(null, null, svg); }
    }

    /** Lazy holder so pure-Java helpers can be unit-tested on JVM without initializing LruCache. */
    private static final class MemoryCache {
        static final LruCache<String, Bitmap> INSTANCE = new LruCache<String, Bitmap>(24 * 1024 * 1024) {
            @Override
            protected int sizeOf(String key, Bitmap value) {
                return value.getByteCount();
            }
        };
    }

    /** Small in-memory raw-byte cache for SVG / animated GIF / animated WebP payloads. */
    private static final class RawCache {
        static final LruCache<String, byte[]> INSTANCE = new LruCache<String, byte[]>(4 * 1024 * 1024) {
            @Override
            protected int sizeOf(String key, byte[] value) {
                return value.length;
            }
        };
    }

    private Images() {
    }

    /** Registers a hook called right after creating a WebView (e.g. {@code ThemeGuard::afterWebViewCreated}). */
    public static void setWebViewHook(Consumer<Context> hook) {
        MediaRenderers.setWebViewHook(hook);
    }

    /**
     * Converts an ARK media raw URL ({@code .../api/media/{id}/raw}, ignoring query/fragment)
     * into its server-generated thumbnail URL ({@code .../api/media/{id}/thumb}), or {@code ""}
     * when {@code rawUrl} does not match.
     */
    public static String videoThumbUrl(String rawUrl) {
        if (rawUrl == null || rawUrl.isEmpty()) return "";
        String clean = rawUrl.trim();
        int cut = clean.indexOf('#');
        if (cut >= 0) clean = clean.substring(0, cut);
        cut = clean.indexOf('?');
        if (cut >= 0) clean = clean.substring(0, cut);
        Matcher m = MEDIA_RAW_URL.matcher(clean);
        if (!m.matches()) return "";
        return m.group(1) + "/api/media/" + m.group(2) + "/thumb";
    }

    /**
     * Returns the server {@code /thumb?w=} candidate URL for thumbnails ({@code maxPx <= 480}),
     * snapping {@code w} to server buckets ({@code 160}/{@code 320}/{@code 480}), or {@code ""}
     * when full-resolution fetch should be used directly.
     */
    public static String thumbCandidateUrl(String url, int maxPx) {
        if (maxPx <= 0 || maxPx > 480) return "";
        String base = videoThumbUrl(url);
        if (base.isEmpty()) return "";
        int w = maxPx <= 160 ? 160 : (maxPx <= 320 ? 320 : 480);
        return base + "?w=" + w;
    }

    /** Returns whether {@code thumbUrl} previously returned 404/415/501 for {@code projectId}. */
    public static boolean isThumbUnavailable(String projectId, String thumbUrl) {
        if (thumbUrl == null || thumbUrl.isEmpty()) return false;
        return THUMB_UNAVAILABLE.containsKey(thumbUnavailableKey(projectId, thumbUrl));
    }

    /** Backward-compatible overload when no project scope is provided. */
    public static boolean isThumbUnavailable(String thumbUrl) {
        return isThumbUnavailable("", thumbUrl);
    }

    /** Records that {@code thumbUrl} is unavailable strictly within {@code projectId}. */
    public static void markThumbUnavailable(String projectId, String thumbUrl) {
        if (thumbUrl == null || thumbUrl.isEmpty()) return;
        THUMB_UNAVAILABLE.put(thumbUnavailableKey(projectId, thumbUrl), Boolean.TRUE);
    }

    private static String thumbUnavailableKey(String projectId, String thumbUrl) {
        String p = projectId == null ? "" : projectId.trim();
        return p + "\n" + thumbUrl;
    }

    /**
     * Guards against cross-project media crosstalk on {@code /api/media/*}: if the caller requested
     * {@code expectedProject} and the server replied with a different {@code X-ARK-Project-Id},
     * reject the bytes so another project's image can never enter memory/disk cache or render.
     */
    public static boolean isProjectMismatch(String url, String expectedProject, String servedProject) {
        if (url == null || !url.contains("/api/media/")) return false;
        String exp = expectedProject == null ? "" : expectedProject.trim();
        String got = servedProject == null ? "" : servedProject.trim();
        return !exp.isEmpty() && !got.isEmpty() && !exp.equals(got);
    }

    /** Clears remembered unavailable thumbnail URLs (used in unit tests). */
    public static void clearThumbUnavailable() {
        THUMB_UNAVAILABLE.clear();
    }

    private static boolean isDirectThumbUrl(String url) {
        if (url == null || url.isEmpty()) return false;
        String clean = url.trim();
        int cut = clean.indexOf('#');
        if (cut >= 0) clean = clean.substring(0, cut);
        cut = clean.indexOf('?');
        if (cut >= 0) clean = clean.substring(0, cut);
        return clean.endsWith("/thumb");
    }

    public static void load(Activity owner, ArkClient api, AccountSession session, String url, int maxPx, ImageView target) {
        loadForProject(owner, api, session, session == null ? "" : session.projectId, url, maxPx, target);
    }

    public static void loadForProject(Activity owner, ArkClient api, AccountSession session,
                                      String projectId, String url, int maxPx, ImageView target) {
        loadForProject(owner, api, session, projectId, url, maxPx, target, null);
    }

    public static void loadForProject(Activity owner, ArkClient api, AccountSession session,
                                      String projectId, String url, int maxPx, ImageView target,
                                      Runnable onLoaded) {
        if (session == null || api == null || url == null || url.isEmpty() || target == null) return;
        String scopeProject = (projectId == null || projectId.isEmpty()) ? session.projectId : projectId;
        if (isDirectThumbUrl(url) && isThumbUnavailable(scopeProject, url)) return;
        String key = cacheKey(session, scopeProject, url, maxPx);
        target.setTag(key);
        Bitmap cached = MemoryCache.INSTANCE.get(key);
        if (cached != null) {
            MediaRenderers.clearInlineSvg(target);
            target.setVisibility(View.VISIBLE);
            target.setImageBitmap(cached);
            if (onLoaded != null) onLoaded.run();
            return;
        }
        byte[] rawCached = RawCache.INSTANCE.get(key);
        if (rawCached != null && MediaFormat.detectByMagic(rawCached) == MediaFormat.Kind.SVG) {
            if (MediaRenderers.mountInlineSvg(target, key, rawCached, maxPx)) {
                if (onLoaded != null) onLoaded.run();
                return;
            }
        }
        File cacheDir = diskCacheDir(owner);
        Async.runImage(owner, () -> fetchCoalesced(cacheDir, key, api, url, maxPx, scopeProject), result -> {
            if (result == null || !key.equals(target.getTag())) return;
            if (result.svgBytes != null) {
                if (MediaRenderers.mountInlineSvg(target, key, result.svgBytes, maxPx) && onLoaded != null) {
                    onLoaded.run();
                }
                return;
            }
            MediaRenderers.clearInlineSvg(target);
            target.setVisibility(View.VISIBLE);
            if (result.drawable != null) {
                target.setImageDrawable(result.drawable);
                if (result.drawable instanceof Animatable) {
                    ((Animatable) result.drawable).start();
                }
                if (onLoaded != null) onLoaded.run();
            } else if (result.bitmap != null) {
                MemoryCache.INSTANCE.put(key, result.bitmap);
                target.setImageBitmap(result.bitmap);
                if (onLoaded != null) onLoaded.run();
            }
        }, error -> {
            // leave the placeholder
        });
    }

    public static WebView createSvgWebView(Context ctx, byte[] svgBytes, boolean interactiveZoom, boolean lightBackdrop) {
        return MediaRenderers.createSvgWebView(ctx, svgBytes, interactiveZoom, lightBackdrop);
    }

    /** Decode project-scoped attachments in the native client; preserves SVG and animated GIF/WebP safely. */
    public static WebResourceResponse raster(ArkClient api, String path, int maxPx, String project) throws Exception {
        Payload payload = fetchPayload(api, api.url(path), project);
        if (payload == null || payload.data.length == 0) return null;
        Map<String, String> headers = new LinkedHashMap<>();
        headers.put("Cache-Control", "no-store, no-cache, must-revalidate, max-age=0");
        headers.put("Pragma", "no-cache");
        headers.put("Vary", "X-ARK-Project");
        if (payload.format == MediaFormat.Kind.SVG) {
            headers.put("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'");
            return new WebResourceResponse("image/svg+xml", "utf-8", 200, "OK", headers,
                    new ByteArrayInputStream(payload.data));
        }
        if (MediaFormat.isAnimated(payload.format)) {
            return new WebResourceResponse(
                    MediaFormat.mimeFor(payload.format, payload.contentType), null, 200, "OK", headers,
                    new ByteArrayInputStream(payload.data));
        }
        Bitmap bitmap = decodeBitmap(payload.data, maxPx);
        if (bitmap == null) return null;
        ByteArrayOutputStream bytes = new ByteArrayOutputStream();
        try {
            if (!bitmap.compress(Bitmap.CompressFormat.PNG, 100, bytes)) return null;
        } finally {
            bitmap.recycle();
        }
        return new WebResourceResponse("image/png", null, 200, "OK", headers,
                new ByteArrayInputStream(bytes.toByteArray()));
    }

    public static Bitmap fetch(ArkClient api, String url, int maxPx, String expectedProject) throws Exception {
        LoadResult res = fetchWithDiskCache(null, null, api, url, maxPx, expectedProject, false);
        return res == null ? null : res.bitmap;
    }

    /** Fetches raw bytes + Content-Type + magic-byte format with disk caching for full-screen viewers. */
    public static Payload fetchPayloadCached(
            Activity owner, AccountSession session, ArkClient api, String projectId, String url) throws Exception {
        String scope = (projectId == null || projectId.isEmpty())
                ? (session == null ? "" : session.projectId) : projectId;
        File cacheDir = diskCacheDir(owner);
        String key = session == null ? null : cacheKey(session, scope, url, 0);
        if (key != null) {
            byte[] mem = RawCache.INSTANCE.get(key);
            if (mem != null && mem.length > 0) {
                return new Payload(mem, "", MediaFormat.detect("", url, mem));
            }
            if (cacheDir != null) {
                byte[] disk = diskRead(cacheDir, key);
                if (disk != null && disk.length > 0) {
                    MediaFormat.Kind kind = MediaFormat.detect("", url, disk);
                    if (MediaFormat.shouldPreserveRawBytes(kind)) RawCache.INSTANCE.put(key, disk);
                    return new Payload(disk, "", kind);
                }
            }
        }
        Payload fetched = fetchPayload(api, url, scope);
        if (fetched.data.length > 0 && key != null) {
            if (MediaFormat.shouldPreserveRawBytes(fetched.format)) RawCache.INSTANCE.put(key, fetched.data);
            if (cacheDir != null) diskWrite(cacheDir, key, fetched.data);
        }
        return fetched;
    }

    /** Deduplicates concurrent fetches for the same cache key so scrolling/repaints never download twice. */
    private static LoadResult fetchCoalesced(File cacheDir, String key, ArkClient api, String url,
                                             int maxPx, String expectedProject) throws Exception {
        if (key == null) {
            return fetchWithDiskCache(cacheDir, null, api, url, maxPx, expectedProject, true);
        }
        Bitmap mem = MemoryCache.INSTANCE.get(key);
        if (mem != null) return LoadResult.ofBitmap(mem);

        CompletableFuture<LoadResult> created = new CompletableFuture<>();
        CompletableFuture<LoadResult> existing = IN_FLIGHT.putIfAbsent(key, created);
        if (existing != null) {
            try {
                return existing.get(35, java.util.concurrent.TimeUnit.SECONDS);
            } catch (java.util.concurrent.TimeoutException e) {
                return null;
            } catch (ExecutionException e) {
                Throwable cause = e.getCause();
                if (cause instanceof Exception) throw (Exception) cause;
                throw e;
            }
        }
        try {
            LoadResult res = fetchWithDiskCache(cacheDir, key, api, url, maxPx, expectedProject, true);
            if (res != null && res.bitmap != null) {
                MemoryCache.INSTANCE.put(key, res.bitmap);
            }
            created.complete(res);
            return res;
        } catch (Throwable t) {
            created.completeExceptionally(t);
            if (t instanceof Exception) throw (Exception) t;
            throw new RuntimeException(t);
        } finally {
            IN_FLIGHT.remove(key, created);
        }
    }

    private static LoadResult fetchWithDiskCache(File cacheDir, String key, ArkClient api, String url,
                                                 int maxPx, String expectedProject, boolean allowRich) throws Exception {
        if (cacheDir != null && key != null) {
            byte[] cached = diskRead(cacheDir, key);
            if (cached != null) {
                LoadResult decoded = decodeLoadResult(cached, "", url, maxPx, allowRich);
                if (decoded != null) {
                    if (decoded.svgBytes != null) RawCache.INSTANCE.put(key, decoded.svgBytes);
                    return decoded;
                }
                diskDelete(cacheDir, key);
            }
        }
        String thumbUrl = thumbCandidateUrl(url, maxPx);
        if (!thumbUrl.isEmpty() && !isThumbUnavailable(expectedProject, thumbUrl)) {
            try {
                Payload thumbPayload = fetchPayloadWithTimeout(api, thumbUrl, expectedProject,
                        THUMB_CONNECT_TIMEOUT_MS, THUMB_READ_TIMEOUT_MS);
                LoadResult thumb = decodeLoadResult(thumbPayload.data, thumbPayload.contentType, thumbUrl, maxPx, allowRich);
                if (thumb != null) {
                    if (cacheDir != null && key != null) {
                        diskWrite(cacheDir, key, thumbPayload.data);
                    }
                    return thumb;
                }
            } catch (ApiException e) {
                int st = e.getStatus();
                if (st == 401 || st == 403 || st == 409) throw e;
                if (st == 404 || st == 415 || st == 501) {
                    markThumbUnavailable(expectedProject, thumbUrl);
                }
            } catch (Exception ignored) {
                // Fail fast and transparently fall back to the original URL.
            }
        }
        boolean directThumb = isDirectThumbUrl(url);
        if (directThumb && isThumbUnavailable(expectedProject, url)) {
            return null;
        }
        Payload payload;
        try {
            payload = directThumb
                    ? fetchPayloadWithTimeout(api, url, expectedProject, THUMB_CONNECT_TIMEOUT_MS, DIRECT_THUMB_READ_TIMEOUT_MS)
                    : fetchPayloadWithTimeout(api, url, expectedProject, RAW_CONNECT_TIMEOUT_MS, RAW_READ_TIMEOUT_MS);
        } catch (ApiException e) {
            if (directThumb && (e.getStatus() == 404 || e.getStatus() == 415 || e.getStatus() == 501)) {
                markThumbUnavailable(expectedProject, url);
            }
            throw e;
        }
        LoadResult result = decodeLoadResult(payload.data, payload.contentType, url, maxPx, allowRich);
        if (result != null && cacheDir != null && key != null) {
            if (MediaFormat.shouldPreserveRawBytes(payload.format)) {
                RawCache.INSTANCE.put(key, payload.data);
                diskWrite(cacheDir, key, payload.data);
            } else if (result.bitmap != null) {
                diskWrite(cacheDir, key, encodeForDisk(result.bitmap, payload.data));
            }
        }
        return result;
    }

    private static LoadResult decodeLoadResult(byte[] data, String contentType, String url, int maxPx, boolean allowRich) {
        if (data == null || data.length == 0) return null;
        MediaFormat.Kind kind = MediaFormat.detect(contentType, url, data);
        if (kind == MediaFormat.Kind.SVG) {
            return allowRich ? LoadResult.ofSvg(data) : null;
        }
        if (allowRich && MediaFormat.isAnimated(kind) && Build.VERSION.SDK_INT >= 28) {
            Drawable animated = decodeDrawable(data, maxPx);
            if (animated != null) return LoadResult.ofDrawable(animated);
        }
        return LoadResult.ofBitmap(decodeBitmap(data, maxPx));
    }

    public static Drawable decodeDrawable(byte[] data, int maxPx) {
        return MediaRenderers.decodeDrawable(data, maxPx);
    }

    public static Bitmap decodeBitmap(byte[] data, int maxPx) {
        if (data == null || data.length == 0) return null;
        BitmapFactory.Options bounds = new BitmapFactory.Options();
        bounds.inJustDecodeBounds = true;
        BitmapFactory.decodeByteArray(data, 0, data.length, bounds);
        if (bounds.outWidth > 0 && bounds.outHeight > 0) {
            int sample = 1;
            if (maxPx > 0) {
                while (bounds.outWidth / (sample * 2) >= maxPx || bounds.outHeight / (sample * 2) >= maxPx) {
                    sample *= 2;
                }
            }
            BitmapFactory.Options options = new BitmapFactory.Options();
            options.inSampleSize = sample;
            Bitmap bm = BitmapFactory.decodeByteArray(data, 0, data.length, options);
            if (bm != null) return bm;
        }
        return MediaRenderers.decodeModernBitmap(data, maxPx);
    }

    private static byte[] encodeForDisk(Bitmap bitmap, byte[] original) {
        if (original.length <= DISK_RAW_LIMIT_BYTES) return original;
        try {
            ByteArrayOutputStream out = new ByteArrayOutputStream();
            Bitmap.CompressFormat format = bitmap.hasAlpha()
                    ? Bitmap.CompressFormat.PNG
                    : Bitmap.CompressFormat.JPEG;
            int quality = format == Bitmap.CompressFormat.PNG ? 100 : 88;
            if (bitmap.compress(format, quality, out) && out.size() > 0 && out.size() < original.length) {
                return out.toByteArray();
            }
        } catch (Exception ignored) {
            // Fall back to original bytes.
        }
        return original;
    }

    public static Payload fetchPayload(ArkClient api, String url, String expectedProject) throws Exception {
        return fetchPayloadWithTimeout(api, url, expectedProject, RAW_CONNECT_TIMEOUT_MS, RAW_READ_TIMEOUT_MS);
    }

    public static byte[] bytes(ArkClient api, String url, String expectedProject) throws Exception {
        return bytes(api, url, expectedProject, RAW_CONNECT_TIMEOUT_MS, RAW_READ_TIMEOUT_MS);
    }

    public static byte[] bytes(ArkClient api, String url, String expectedProject,
                               int connectTimeoutMs, int readTimeoutMs) throws Exception {
        return fetchPayloadWithTimeout(api, url, expectedProject, connectTimeoutMs, readTimeoutMs).data;
    }

    private static Payload fetchPayloadWithTimeout(ArkClient api, String url, String expectedProject,
                                                   int connectTimeoutMs, int readTimeoutMs) throws Exception {
        HttpURLConnection connection = (HttpURLConnection) new URL(url).openConnection();
        boolean keepAlive = false;
        try {
            connection.setConnectTimeout(connectTimeoutMs);
            connection.setReadTimeout(readTimeoutMs);
            connection.setUseCaches(false);
            connection.setRequestProperty("User-Agent", ArkClient.USER_AGENT);
            // Never send the device token to another origin.
            if (PairingLink.sameOrigin(api.getBase(), url) && !api.getToken().isEmpty()) {
                connection.setInstanceFollowRedirects(false);
                connection.setRequestProperty(ArkClient.TOKEN_HEADER, api.getToken());
                if (expectedProject != null && !expectedProject.trim().isEmpty()) {
                    connection.setRequestProperty("X-ARK-Project", expectedProject.trim());
                }
                connection.setRequestProperty(ArkClient.DEVICE_HEADER, ArkClient.deviceId());
            }
            int status = connection.getResponseCode();
            if (status < 200 || status >= 300) {
                drainQuietly(connection.getErrorStream());
                throw new ApiException(status, "HTTP_" + status, "HTTP " + status);
            }
            String servedProject = connection.getHeaderField("X-ARK-Project-Id");
            if (isProjectMismatch(url, expectedProject, servedProject)) {
                drainQuietly(connection.getInputStream());
                throw new ApiException(409, "PROJECT_MISMATCH",
                        "Media project mismatch (expected " + expectedProject + ", got " + servedProject + ")");
            }
            String contentType = connection.getContentType();
            byte[] data;
            try (InputStream in = connection.getInputStream()) {
                ByteArrayOutputStream out = new ByteArrayOutputStream();
                byte[] buffer = new byte[16384];
                int read;
                long total = 0;
                while ((read = in.read(buffer)) != -1) {
                    total += read;
                    if (total > 40L * 1024 * 1024) {
                        throw new ApiException(413, "TOO_LARGE", "Image too large");
                    }
                    out.write(buffer, 0, read);
                }
                data = out.toByteArray();
            }
            keepAlive = status != 204 && data.length > 0;
            MediaFormat.Kind format = MediaFormat.detect(contentType, url, data);
            return new Payload(data, contentType, format);
        } finally {
            if (!keepAlive) connection.disconnect();
        }
    }

    private static void drainQuietly(InputStream stream) {
        if (stream == null) return;
        try (InputStream in = stream) {
            byte[] skip = new byte[1024];
            int total = 0;
            int read;
            while (total < 16384 && (read = in.read(skip)) != -1) {
                total += read;
            }
        } catch (IOException ignored) {
            // Best-effort cleanup before disconnect.
        }
    }

    private static String cacheKey(AccountSession session, String scopeProject, String url, int maxPx) {
        // Unit ids and project-relative file paths can repeat across projects.
        return session.serverUrl + "\n" + session.user + "\n" + scopeProject + "\n"
                + session.signedInAt + "\n" + url + "@" + maxPx;
    }

    private static File diskCacheDir(Activity owner) {
        if (owner == null) return null;
        File base = owner.getCacheDir();
        return base == null ? null : new File(base, "img_cache");
    }

    private static byte[] diskRead(File cacheDir, String key) {
        File file = new File(cacheDir, sha256Hex(key));
        if (!file.isFile()) return null;
        long len = file.length();
        if (len <= 0 || len > 40L * 1024 * 1024) return null;
        try (InputStream in = new FileInputStream(file)) {
            ByteArrayOutputStream out = new ByteArrayOutputStream((int) len);
            byte[] buf = new byte[16384];
            int read;
            while ((read = in.read(buf)) != -1) {
                out.write(buf, 0, read);
            }
            file.setLastModified(System.currentTimeMillis());
            return out.toByteArray();
        } catch (IOException | SecurityException ignored) {
            return null;
        }
    }

    private static void diskDelete(File cacheDir, String key) {
        try {
            File file = new File(cacheDir, sha256Hex(key));
            if (file.exists()) file.delete();
        } catch (SecurityException ignored) {
            // Ignore cache cleanup failure.
        }
    }

    private static void diskWrite(File cacheDir, String key, byte[] data) {
        if (cacheDir == null || data == null || data.length == 0 || data.length > DISK_CACHE_MAX_BYTES / 4) {
            return;
        }
        try {
            if (!cacheDir.exists() && !cacheDir.mkdirs() && !cacheDir.isDirectory()) return;
            String name = sha256Hex(key);
            File target = new File(cacheDir, name);
            File tmp = new File(cacheDir, name + "." + Thread.currentThread().getId() + ".tmp");
            try (FileOutputStream out = new FileOutputStream(tmp)) {
                out.write(data);
            }
            if (!tmp.renameTo(target)) {
                tmp.delete();
                return;
            }
            target.setLastModified(System.currentTimeMillis());
            long approx = DISK_APPROX_BYTES.get();
            if (approx < 0 || DISK_APPROX_BYTES.addAndGet(data.length) > DISK_CACHE_MAX_BYTES) {
                pruneDiskCache(cacheDir);
            }
        } catch (IOException | SecurityException ignored) {
            // Disk cache is best-effort; never fail image loading.
        }
    }

    private static void pruneDiskCache(File cacheDir) {
        synchronized (DISK_EVICT_LOCK) {
            File[] files = cacheDir.listFiles();
            if (files == null) {
                DISK_APPROX_BYTES.set(0L);
                return;
            }
            long now = System.currentTimeMillis();
            List<DiskEntry> entries = new ArrayList<>(files.length);
            long total = 0L;
            for (File f : files) {
                if (!f.isFile()) continue;
                String name = f.getName();
                long mtime = f.lastModified();
                if (name.endsWith(".tmp")) {
                    if (now - mtime > STALE_TMP_MS) f.delete();
                    continue;
                }
                long size = f.length();
                total += size;
                entries.add(new DiskEntry(f, mtime, size));
            }
            if (total > DISK_CACHE_MAX_BYTES) {
                Collections.sort(entries, Comparator.comparingLong(e -> e.mtime));
                for (DiskEntry entry : entries) {
                    if (total <= DISK_CACHE_TRIM_TARGET) break;
                    if (entry.file.delete()) {
                        total -= entry.size;
                    }
                }
            }
            DISK_APPROX_BYTES.set(Math.max(0L, total));
        }
    }

    private static final class DiskEntry {
        final File file;
        final long mtime;
        final long size;

        DiskEntry(File file, long mtime, long size) {
            this.file = file;
            this.mtime = mtime;
            this.size = size;
        }
    }

    static String sha256Hex(String value) {
        try {
            MessageDigest digest = MessageDigest.getInstance("SHA-256");
            byte[] hash = digest.digest(value.getBytes(StandardCharsets.UTF_8));
            char[] hex = new char[hash.length * 2];
            final char[] digits = "0123456789abcdef".toCharArray();
            for (int i = 0; i < hash.length; i++) {
                int v = hash[i] & 0xFF;
                hex[i * 2] = digits[v >>> 4];
                hex[i * 2 + 1] = digits[v & 0x0F];
            }
            return new String(hex);
        } catch (NoSuchAlgorithmException impossible) {
            throw new IllegalStateException(impossible);
        }
    }
}
