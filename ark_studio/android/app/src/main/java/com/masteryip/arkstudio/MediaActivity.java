/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.content.pm.ActivityInfo;
import android.content.res.ColorStateList;
import android.graphics.Color;
import android.graphics.Matrix;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.graphics.drawable.Drawable;
import android.media.MediaPlayer;
import android.net.Uri;
import android.os.Bundle;
import android.os.SystemClock;
import android.util.Log;
import android.view.GestureDetector;
import android.view.Gravity;
import android.view.MotionEvent;
import android.view.ScaleGestureDetector;
import android.view.View;
import android.view.Window;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ProgressBar;
import android.widget.SeekBar;
import android.widget.TextView;
import android.widget.VideoView;

import androidx.core.view.WindowCompat;
import androidx.core.view.WindowInsetsCompat;
import androidx.core.view.WindowInsetsControllerCompat;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Ui;

import java.io.File;
import java.io.FileOutputStream;
import java.io.InputStream;
import java.net.HttpURLConnection;
import java.net.URL;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Immersive full-screen media viewer: pinch/double-tap zoom image lightbox and sleek full-screen
 * video player streaming {@code /api/media/{id}/raw} with Range seeking, landscape toggle, and
 * auto-hiding translucent overlay controls.
 */
public class MediaActivity extends BaseActivity {
    private static final String EXTRA_URL = "url";
    private static final String EXTRA_CAPTION = "caption";
    private static final String EXTRA_KIND = "kind";
    private static final String EXTRA_PROJECT_ID = "project_id";
    private static final String EXTRA_GALLERY_URLS = "gallery_urls";
    private static final String EXTRA_GALLERY_CAPTIONS = "gallery_captions";
    private static final String EXTRA_GALLERY_KINDS = "gallery_kinds";
    private static final String EXTRA_GALLERY_INDEX = "gallery_index";
    /** Review anchors (media:12@0:08-0:12): start the video here, pause at the end (ms, 0 = none). */
    static final String EXTRA_START_MS = "start_ms";
    static final String EXTRA_END_MS = "end_ms";
    private static final String VIDEO_CACHE_DIR = "video_cache";
    private static final long VIDEO_CACHE_MAX_BYTES = 64L * 1024 * 1024;
    private static final long VIDEO_CACHE_MAX_FILE_BYTES = 24L * 1024 * 1024;
    private static final Set<String> IN_FLIGHT_VIDEO_CACHE = Collections.synchronizedSet(new HashSet<>());
    private static final Pattern MEDIA_RAW_URL = Pattern.compile("^(.*?/api/media/\\d+)/raw(?:[?#].*)?$");

    private FrameLayout viewerRoot;
    private FrameLayout mediaStage;
    private LinearLayout topOverlay;
    private LinearLayout videoControls;
    private TextView overlayTitleView;
    private TextView galleryCounterView;
    private LinearLayout galleryDotsBar;
    private ImageView fullscreenBtn, playPauseBtn, videoFullscreenBtn;
    private SeekBar seekBar;
    private TextView timeNow, timeTotal;
    private ProgressBar loading;
    private VideoView video;
    private String mediaUrl, mediaCaption, mediaKind, mediaProjectId;
    private ArrayList<String> galleryUrls;
    private ArrayList<String> galleryCaptions;
    private ArrayList<String> galleryKinds;
    private int galleryIndex;
    private boolean isVideoMode;
    private boolean fullscreen;
    private boolean chromeVisible = true;
    private boolean scrubbing;
    private int position;
    private int endMs;
    private final Runnable hideChrome = () -> setChromeVisible(false);
    private final Runnable preloadAdjacent = this::preloadAdjacentGalleryItems;
    private Runnable pendingPosterHide;
    private Runnable pendingVideoCache;
    private final Runnable progressTick = new Runnable() {
        @Override
        public void run() {
            if (video == null || isFinishing()) return;
            int pos = video.getCurrentPosition();
            int dur = video.getDuration();
            if (dur > 0 && !scrubbing) {
                seekBar.setMax(dur);
                seekBar.setProgress(pos);
                timeNow.setText(formatMs(pos));
                timeTotal.setText(formatMs(dur));
            }
            if (endMs > 0 && pos >= endMs && video.isPlaying()) {
                video.pause();
                syncPlayIcon();
                setChromeVisible(true);
            }
            if (video.isPlaying()) video.postDelayed(this, 250);
        }
    };

    public static Intent intent(Context c, String url, String caption, String kind) {
        return intent(c, url, caption, kind, "");
    }

    public static Intent intent(Context c, String url, String caption, String kind, String projectId) {
        Intent in = new Intent(c, MediaActivity.class)
                .putExtra(EXTRA_URL, url)
                .putExtra(EXTRA_CAPTION, caption)
                .putExtra(EXTRA_KIND, kind);
        if (projectId != null && !projectId.isEmpty()) {
            in.putExtra(EXTRA_PROJECT_ID, projectId);
        }
        return in;
    }

    public static Intent intentGallery(
            Context c,
            ArrayList<String> urls,
            ArrayList<String> captions,
            ArrayList<String> kinds,
            int index,
            String projectId) {
        if (urls == null || urls.isEmpty()) {
            return intent(c, "", "", "image", projectId);
        }
        int safeIdx = Math.max(0, Math.min(index, urls.size() - 1));
        String curUrl = urls.get(safeIdx);
        String curCap = (captions != null && safeIdx < captions.size()) ? captions.get(safeIdx) : "";
        String curKind = (kinds != null && safeIdx < kinds.size()) ? kinds.get(safeIdx) : "image";
        Intent in = intent(c, curUrl, curCap, curKind, projectId);
        if (urls.size() > 1) {
            in.putStringArrayListExtra(EXTRA_GALLERY_URLS, urls);
            if (captions != null) in.putStringArrayListExtra(EXTRA_GALLERY_CAPTIONS, captions);
            if (kinds != null) in.putStringArrayListExtra(EXTRA_GALLERY_KINDS, kinds);
            in.putExtra(EXTRA_GALLERY_INDEX, safeIdx);
        }
        return in;
    }

    static boolean isVideo(String kind, String url) {
        String k = kind == null ? "" : kind.toLowerCase(Locale.ROOT);
        if (k.equals("video")) return true;
        String u = url == null ? "" : url.toLowerCase(Locale.ROOT);
        int q = u.indexOf('?');
        if (q >= 0) u = u.substring(0, q);
        return u.endsWith(".mp4") || u.endsWith(".webm") || u.endsWith(".mov") || u.endsWith(".m4v")
                || u.endsWith(".mkv");
    }

    static String formatMs(int ms) {
        int totalSec = Math.max(0, ms / 1000);
        int h = totalSec / 3600;
        int m = (totalSec % 3600) / 60;
        int s = totalSec % 60;
        if (h > 0) return String.format(Locale.ROOT, "%d:%02d:%02d", h, m, s);
        return String.format(Locale.ROOT, "%02d:%02d", m, s);
    }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        String url = getIntent().getStringExtra(EXTRA_URL);
        String caption = getIntent().getStringExtra(EXTRA_CAPTION);
        String kind = getIntent().getStringExtra(EXTRA_KIND);
        mediaProjectId = getIntent().getStringExtra(EXTRA_PROJECT_ID);
        if (mediaProjectId == null || mediaProjectId.isEmpty()) {
            mediaProjectId = session == null ? "" : session.projectId;
        }
        galleryUrls = getIntent().getStringArrayListExtra(EXTRA_GALLERY_URLS);
        galleryCaptions = getIntent().getStringArrayListExtra(EXTRA_GALLERY_CAPTIONS);
        galleryKinds = getIntent().getStringArrayListExtra(EXTRA_GALLERY_KINDS);
        galleryIndex = getIntent().getIntExtra(EXTRA_GALLERY_INDEX, 0);
        position = getIntent().getIntExtra(EXTRA_START_MS, 0);
        endMs = getIntent().getIntExtra(EXTRA_END_MS, 0);
        if (savedInstanceState != null) {
            position = savedInstanceState.getInt("position", position);
            fullscreen = savedInstanceState.getBoolean("fullscreen", false);
            galleryIndex = savedInstanceState.getInt("gallery_index", galleryIndex);
        }
        if (galleryUrls != null && !galleryUrls.isEmpty()) {
            galleryIndex = Math.max(0, Math.min(galleryIndex, galleryUrls.size() - 1));
            url = galleryUrls.get(galleryIndex);
            caption = (galleryCaptions != null && galleryIndex < galleryCaptions.size())
                    ? galleryCaptions.get(galleryIndex) : caption;
            kind = (galleryKinds != null && galleryIndex < galleryKinds.size())
                    ? galleryKinds.get(galleryIndex) : kind;
        }
        isVideoMode = !("image".equals(kind) || (kind == null && !isVideo(null, url)));
        mediaUrl = url == null ? "" : url;
        mediaCaption = caption == null ? "" : caption;
        mediaKind = isVideoMode ? "video" : "image";

        Window window = getWindow();
        window.setStatusBarColor(Color.BLACK);
        window.setNavigationBarColor(Color.BLACK);
        WindowInsetsControllerCompat insets = WindowCompat.getInsetsController(window, window.getDecorView());
        if (insets != null) {
            insets.setAppearanceLightStatusBars(false);
            insets.setAppearanceLightNavigationBars(false);
        }

        viewerRoot = new FrameLayout(this);
        viewerRoot.setBackgroundColor(Color.BLACK);
        setContentView(viewerRoot);

        mediaStage = new FrameLayout(this);
        viewerRoot.addView(mediaStage, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        buildTopOverlay(mediaCaption.isEmpty() ? getString(R.string.media) : mediaCaption, mediaUrl);
        buildGalleryDots();
        bindCurrentMedia();
        applyFullscreenState();
    }

    private boolean hasGallery() {
        return galleryUrls != null && galleryUrls.size() > 1;
    }

    private void buildGalleryDots() {
        if (!hasGallery() || galleryUrls.size() > 10) return;
        galleryDotsBar = Ui.row(this);
        galleryDotsBar.setGravity(Gravity.CENTER);
        galleryDotsBar.setPadding(Ui.dp(this, 10), Ui.dp(this, 6), Ui.dp(this, 10), Ui.dp(this, 6));
        galleryDotsBar.setBackground(Ui.rounded(0x66090D14, 0, this, 999));
        for (int i = 0; i < galleryUrls.size(); i++) {
            View dot = new View(this);
            galleryDotsBar.addView(dot, Ui.margins(this, Ui.dp(this, 6), Ui.dp(this, 6), 3, 0, 3, 0));
        }
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
        lp.setMargins(0, 0, 0, Ui.dp(this, 22));
        viewerRoot.addView(galleryDotsBar, lp);
    }

    private void stepGalleryAnimated(int delta) {
        if (!hasGallery()) return;
        int next = galleryIndex + delta;
        if (next < 0 || next >= galleryUrls.size()) return;
        final int width = Math.max(1, mediaStage.getWidth());
        galleryIndex = next;
        mediaUrl = galleryUrls.get(galleryIndex);
        mediaCaption = (galleryCaptions != null && galleryIndex < galleryCaptions.size())
                ? galleryCaptions.get(galleryIndex) : "";
        String kind = (galleryKinds != null && galleryIndex < galleryKinds.size())
                ? galleryKinds.get(galleryIndex) : null;
        isVideoMode = !("image".equals(kind) || (kind == null && !isVideo(null, mediaUrl)));
        mediaKind = isVideoMode ? "video" : "image";
        position = 0;
        endMs = 0;
        bindCurrentMedia();
        mediaStage.setTranslationX(delta > 0 ? width * 0.28f : -width * 0.28f);
        mediaStage.setAlpha(0.75f);
        mediaStage.animate()
                .translationX(0f)
                .alpha(1f)
                .setDuration(190)
                .setInterpolator(new android.view.animation.DecelerateInterpolator())
                .start();
    }

    private void bindCurrentMedia() {
        if (viewerRoot != null) {
            viewerRoot.removeCallbacks(hideChrome);
            viewerRoot.removeCallbacks(preloadAdjacent);
        }
        if (video != null) {
            video.removeCallbacks(progressTick);
            if (pendingPosterHide != null) video.removeCallbacks(pendingPosterHide);
            if (pendingVideoCache != null) video.removeCallbacks(pendingVideoCache);
            try { video.stopPlayback(); } catch (Exception ignored) {}
            video = null;
        }
        pendingPosterHide = null;
        pendingVideoCache = null;
        videoControls = null;
        playPauseBtn = null;
        videoFullscreenBtn = null;
        seekBar = null;
        timeNow = null;
        timeTotal = null;
        loading = null;
        for (int i = 0; i < mediaStage.getChildCount(); i++) {
            View child = mediaStage.getChildAt(i);
            if (child != null) child.animate().cancel();
        }
        mediaStage.animate().cancel();
        mediaStage.setTranslationX(0f);
        mediaStage.setAlpha(1f);
        mediaStage.removeAllViews();

        if (!isVideoMode) showImage(mediaUrl, mediaCaption);
        else showVideo(mediaUrl);

        if (overlayTitleView != null) {
            overlayTitleView.setText(mediaCaption.isEmpty() ? getString(R.string.media) : mediaCaption);
        }
        if (galleryCounterView != null && hasGallery()) {
            galleryCounterView.setText((galleryIndex + 1) + " / " + galleryUrls.size());
        }
        syncGalleryDots();
        // Never compete with VideoView buffering by preloading 2560px adjacent images during video mode.
        if (hasGallery() && !isVideoMode && viewerRoot != null) {
            viewerRoot.postDelayed(preloadAdjacent, 150);
        }
    }

    private void preloadAdjacentGalleryItems() {
        if (isVideoMode || isFinishing() || isDestroyed() || !hasGallery() || api == null || session == null) return;
        int[] offsets = new int[]{1, -1};
        for (int delta : offsets) {
            int idx = galleryIndex + delta;
            if (idx < 0 || idx >= galleryUrls.size()) continue;
            String adjUrl = galleryUrls.get(idx);
            if (adjUrl == null || adjUrl.isEmpty()) continue;
            String adjCap = (galleryCaptions != null && idx < galleryCaptions.size())
                    ? galleryCaptions.get(idx) : "";
            String adjKind = (galleryKinds != null && idx < galleryKinds.size())
                    ? galleryKinds.get(idx) : null;
            boolean adjIsVideo = !("image".equals(adjKind) || (adjKind == null && !isVideo(null, adjUrl)));
            if (!adjIsVideo) {
                if (ProjectMessageImages.vector(adjCap)) continue;
                Images.loadForProject(this, api, session, mediaProjectId, adjUrl, 2560, new ImageView(this));
            } else {
                String thumbUrl = deriveVideoThumbUrl(adjUrl);
                if (thumbUrl != null) {
                    if (thumbUrl.startsWith("/")) thumbUrl = api.url(thumbUrl);
                    Images.loadForProject(this, api, session, mediaProjectId, thumbUrl, 1080, new ImageView(this));
                }
            }
        }
    }

    private static String deriveVideoThumbUrl(String url) {
        if (url == null || url.isEmpty()) return null;
        Matcher m = MEDIA_RAW_URL.matcher(url);
        if (m.matches()) {
            return m.group(1) + "/thumb";
        }
        return null;
    }

    private static String videoCacheKey(String url, String projectId) {
        String raw = (url == null ? "" : url) + "\n" + (projectId == null ? "" : projectId);
        return sha256Hex(raw);
    }

    private static String sha256Hex(String input) {
        try {
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            byte[] digest = md.digest(input.getBytes(StandardCharsets.UTF_8));
            StringBuilder sb = new StringBuilder(digest.length * 2);
            for (byte b : digest) {
                sb.append(Character.forDigit((b >> 4) & 0xF, 16));
                sb.append(Character.forDigit(b & 0xF, 16));
            }
            return sb.toString();
        } catch (Exception e) {
            return Integer.toHexString(input.hashCode());
        }
    }

    private static File videoCacheFile(Context ctx, String cacheKey) {
        File dir = new File(ctx.getCacheDir(), VIDEO_CACHE_DIR);
        return new File(dir, cacheKey + ".mp4");
    }

    private static void prefetchVideoToCache(Context appCtx, String url, Map<String, String> headers, String cacheKey) {
        if (!IN_FLIGHT_VIDEO_CACHE.add(cacheKey)) return;
        final Map<String, String> headerCopy = new HashMap<>(headers);
        Thread worker = new Thread(() -> {
            File dir = new File(appCtx.getCacheDir(), VIDEO_CACHE_DIR);
            File finalFile = new File(dir, cacheKey + ".mp4");
            File tmpFile = new File(dir, cacheKey + ".tmp");
            HttpURLConnection conn = null;
            boolean success = false;
            try {
                if (finalFile.isFile() && finalFile.length() > 0) {
                    //noinspection ResultOfMethodCallIgnored
                    finalFile.setLastModified(System.currentTimeMillis());
                    return;
                }
                if (!dir.exists() && !dir.mkdirs() && !dir.isDirectory()) return;
                conn = (HttpURLConnection) new URL(url).openConnection();
                conn.setConnectTimeout(10000);
                conn.setReadTimeout(30000);
                conn.setInstanceFollowRedirects(false);
                conn.setRequestProperty("User-Agent", ArkClient.USER_AGENT);
                for (Map.Entry<String, String> entry : headerCopy.entrySet()) {
                    if (!"android-allow-cross-domain-redirect".equals(entry.getKey())) {
                        conn.setRequestProperty(entry.getKey(), entry.getValue());
                    }
                }
                int status = conn.getResponseCode();
                if (status < 200 || status >= 300) return;
                long contentLength = conn.getContentLengthLong();
                if (contentLength <= 0 || contentLength > VIDEO_CACHE_MAX_FILE_BYTES) return;
                long total = 0;
                try (InputStream in = conn.getInputStream();
                     FileOutputStream out = new FileOutputStream(tmpFile)) {
                    byte[] buf = new byte[32768];
                    int n;
                    while ((n = in.read(buf)) != -1) {
                        total += n;
                        if (total > VIDEO_CACHE_MAX_FILE_BYTES) return;
                        out.write(buf, 0, n);
                    }
                }
                if (total == contentLength && total > 0) {
                    if (finalFile.exists() && finalFile.length() == 0) {
                        //noinspection ResultOfMethodCallIgnored
                        finalFile.delete();
                    }
                    if (tmpFile.renameTo(finalFile)) {
                        //noinspection ResultOfMethodCallIgnored
                        finalFile.setLastModified(System.currentTimeMillis());
                        success = true;
                        pruneVideoCache(dir);
                    }
                }
            } catch (Exception ignored) {
            } finally {
                if (conn != null) conn.disconnect();
                if (!success && tmpFile.exists()) {
                    //noinspection ResultOfMethodCallIgnored
                    tmpFile.delete();
                }
                IN_FLIGHT_VIDEO_CACHE.remove(cacheKey);
            }
        }, "ark-video-cache");
        worker.setDaemon(true);
        worker.setPriority(Thread.MIN_PRIORITY);
        worker.start();
    }

    private static synchronized void pruneVideoCache(File dir) {
        if (dir == null || !dir.isDirectory()) return;
        File[] files = dir.listFiles();
        if (files == null || files.length == 0) return;
        long total = 0;
        List<File> cached = new ArrayList<>();
        long now = System.currentTimeMillis();
        for (File f : files) {
            if (!f.isFile()) continue;
            String name = f.getName();
            if (name.endsWith(".tmp")) {
                if (now - f.lastModified() > 10L * 60 * 1000) {
                    //noinspection ResultOfMethodCallIgnored
                    f.delete();
                }
                continue;
            }
            if (name.endsWith(".mp4")) {
                total += f.length();
                cached.add(f);
            }
        }
        if (total <= VIDEO_CACHE_MAX_BYTES) return;
        cached.sort((a, b) -> Long.compare(a.lastModified(), b.lastModified()));
        for (File f : cached) {
            if (total <= VIDEO_CACHE_MAX_BYTES) break;
            long len = f.length();
            if (f.delete()) {
                total -= len;
            }
        }
    }

    private void syncGalleryDots() {
        if (galleryDotsBar == null || !hasGallery()) return;
        galleryDotsBar.setVisibility(chromeVisible && !isVideoMode ? View.VISIBLE : View.GONE);
        for (int i = 0; i < galleryDotsBar.getChildCount(); i++) {
            View dot = galleryDotsBar.getChildAt(i);
            boolean active = i == galleryIndex;
            dot.setBackground(Ui.rounded(active ? Color.WHITE : 0x66FFFFFF, 0, this, 999));
            LinearLayout.LayoutParams lp = (LinearLayout.LayoutParams) dot.getLayoutParams();
            int w = Ui.dp(this, active ? 14 : 6);
            if (lp.width != w) {
                lp.width = w;
                dot.setLayoutParams(lp);
            }
        }
    }

    private void buildTopOverlay(String title, String url) {
        topOverlay = Ui.row(this);
        topOverlay.setGravity(Gravity.CENTER_VERTICAL);
        topOverlay.setBackgroundColor(0xB8090D14);
        topOverlay.setPadding(Ui.dp(this, 6), Ui.dp(this, 8), Ui.dp(this, 6), Ui.dp(this, 8));
        topOverlay.setMinimumHeight(Ui.dp(this, 52));

        topOverlay.addView(overlayIcon(R.drawable.ic_web_back, getString(R.string.back), com.masteryip.arkstudio.ui.Async.finish(this)),
                Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));

        overlayTitleView = Ui.oneLine(Ui.mediumLabel(this, title, 14.5f, Color.WHITE));
        topOverlay.addView(overlayTitleView, Ui.margins(this, 0, Ui.WRAP, 4, 0, 8, 0));
        ((LinearLayout.LayoutParams) overlayTitleView.getLayoutParams()).weight = 1;

        if (hasGallery()) {
            galleryCounterView = Ui.oneLine(Ui.mediumLabel(this,
                    (galleryIndex + 1) + " / " + galleryUrls.size(), 12.5f, 0xE6FFFFFF));
            galleryCounterView.setBackground(Ui.rounded(0x66FFFFFF, 0, this, 999));
            galleryCounterView.setPadding(Ui.dp(this, 8), Ui.dp(this, 3), Ui.dp(this, 8), Ui.dp(this, 3));
            topOverlay.addView(galleryCounterView, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }

        fullscreenBtn = overlayIcon(
                fullscreen ? R.drawable.ic_web_exit_fullscreen : R.drawable.ic_web_fullscreen,
                getString(fullscreen ? R.string.ni_exit_fullscreen : R.string.ni_fullscreen),
                v -> toggleFullscreen());
        topOverlay.addView(fullscreenBtn, Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));

        if (url != null && !url.isEmpty()) {
            topOverlay.addView(overlayIcon(R.drawable.ic_web_download, getString(R.string.media_action_download),
                    v -> MediaDownload.download(this, mediaUrl, mediaCaption, mediaKind, mediaProjectId)),
                    Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));
            topOverlay.addView(overlayIcon(R.drawable.ic_web_more, getString(R.string.media_action_more),
                    v -> openMediaMenu()),
                    Ui.lp(Ui.dp(this, 42), Ui.dp(this, 42)));
        }

        viewerRoot.addView(topOverlay, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.TOP));
    }

    private void openMediaMenu() {
        if (mediaUrl == null || mediaUrl.isEmpty()) return;
        if (viewerRoot != null) viewerRoot.removeCallbacks(hideChrome);
        MediaMenu.show(this, new MediaMenu.Item(
                mediaUrl, mediaCaption, mediaKind, "", false, null, null, mediaProjectId));
    }

    private ImageView overlayIcon(int iconRes, String desc, View.OnClickListener click) {
        ImageView view = new ImageView(this);
        view.setImageResource(iconRes);
        view.setColorFilter(Color.WHITE);
        view.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        int pad = Ui.dp(this, 10);
        view.setPadding(pad, pad, pad, pad);
        view.setContentDescription(desc);
        view.setTooltipText(desc);
        Ui.clickable(view, click);
        return view;
    }

    private void showImage(String url, String caption) {
        if (ProjectMessageImages.vector(caption)) {
            View vector = ProjectMessageImages.vectorView(this, url, true, mediaProjectId);
            vector.setOnLongClickListener(v -> {
                v.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
                openMediaMenu();
                return true;
            });
            mediaStage.addView(vector, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            return;
        }
        ImageView image = new ImageView(this);
        image.setScaleType(ImageView.ScaleType.MATRIX);
        image.setContentDescription(getString(R.string.image));
        mediaStage.addView(image, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        ProjectMessageImages.loadRasterForProject(this, mediaProjectId, url, caption, 2560, image);
        new Zoom(
                image,
                () -> setChromeVisible(!chromeVisible),
                () -> {
                    image.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
                    openMediaMenu();
                },
                hasGallery() ? this::canSwipeGallery : null,
                hasGallery() ? delta -> mediaStage.post(() -> stepGalleryAnimated(delta)) : null);
    }

    private boolean canSwipeGallery(int delta) {
        if (!hasGallery()) return false;
        int next = galleryIndex + delta;
        return next >= 0 && next < galleryUrls.size();
    }

    private void showVideo(String url) {
        video = new VideoView(this);
        final VideoView currentVideo = video;
        FrameLayout.LayoutParams params = new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER);
        mediaStage.addView(video, params);

        final ImageView posterView = new ImageView(this);
        posterView.setScaleType(ImageView.ScaleType.FIT_CENTER);
        posterView.setClickable(false);
        posterView.setFocusable(false);
        mediaStage.addView(posterView, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER));
        String thumbUrl = deriveVideoThumbUrl(url);
        if (thumbUrl != null && api != null && session != null) {
            if (thumbUrl.startsWith("/")) thumbUrl = api.url(thumbUrl);
            Images.loadForProject(this, api, session, mediaProjectId, thumbUrl, 1080, posterView);
        } else {
            posterView.setVisibility(View.GONE);
        }

        loading = new ProgressBar(this);
        loading.setIndeterminateTintList(ColorStateList.valueOf(Color.WHITE));
        mediaStage.addView(loading, new FrameLayout.LayoutParams(Ui.dp(this, 40), Ui.dp(this, 40), Gravity.CENTER));

        buildVideoControls();

        if (hasGallery()) {
            final GestureDetector videoGestures = new GestureDetector(this, new GestureDetector.SimpleOnGestureListener() {
                @Override
                public boolean onSingleTapConfirmed(MotionEvent e) {
                    setChromeVisible(!chromeVisible);
                    if (chromeVisible) scheduleAutoHide();
                    return true;
                }

                @Override
                public void onLongPress(MotionEvent e) {
                    video.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
                    setChromeVisible(true);
                    openMediaMenu();
                }

                @Override
                public boolean onFling(MotionEvent e1, MotionEvent e2, float vx, float vy) {
                    if (e1 == null || e2 == null) return false;
                    float dx = e2.getX() - e1.getX();
                    float dy = e2.getY() - e1.getY();
                    if (Math.abs(dx) > Math.abs(dy) * 1.15f
                            && (Math.abs(dx) > Ui.dp(MediaActivity.this, 56) || Math.abs(vx) > 650f)) {
                        int delta = dx < 0 ? 1 : -1;
                        if (canSwipeGallery(delta)) {
                            mediaStage.post(() -> stepGalleryAnimated(delta));
                            return true;
                        }
                    }
                    return false;
                }
            });
            video.setOnTouchListener((v, event) -> {
                videoGestures.onTouchEvent(event);
                return true;
            });
        } else {
            video.setOnClickListener(v -> {
                setChromeVisible(!chromeVisible);
                if (chromeVisible) scheduleAutoHide();
            });
            video.setOnLongClickListener(v -> {
                v.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
                setChromeVisible(true);
                openMediaMenu();
                return true;
            });
        }

        final boolean sameOrigin = session != null && PairingLink.sameOrigin(session.serverUrl, url);
        Map<String, String> headers = new HashMap<>();
        if (sameOrigin) {
            headers.put(ArkClient.TOKEN_HEADER, session.token);
            headers.put(ArkClient.DEVICE_HEADER, ArkClient.deviceId());
            if (mediaProjectId != null && !mediaProjectId.isEmpty()) {
                headers.put("X-ARK-Project", mediaProjectId);
            }
            headers.put("android-allow-cross-domain-redirect", "0");
        }

        final long videoStartMs = SystemClock.elapsedRealtime();
        final String cacheKey = videoCacheKey(url, mediaProjectId);
        final File cachedFile = videoCacheFile(this, cacheKey);
        final boolean[] playingFromCache = {false};
        final boolean[] cacheScheduled = {false};
        if (cachedFile.isFile() && cachedFile.length() > 0) {
            //noinspection ResultOfMethodCallIgnored
            cachedFile.setLastModified(System.currentTimeMillis());
            playingFromCache[0] = true;
            video.setVideoPath(cachedFile.getAbsolutePath());
        } else {
            // Give 100% bandwidth to VideoView during startup/buffering; defer cache download until playing.
            video.setVideoURI(Uri.parse(url), headers);
        }

        final Runnable scheduleVideoCache = () -> {
            if (cacheScheduled[0] || playingFromCache[0] || !sameOrigin || url == null || url.isEmpty()) return;
            cacheScheduled[0] = true;
            pendingVideoCache = () -> {
                if (video == currentVideo && !isFinishing() && !isDestroyed() && currentVideo.isPlaying()) {
                    prefetchVideoToCache(getApplicationContext(), url, headers, cacheKey);
                }
            };
            currentVideo.postDelayed(pendingVideoCache, 1500);
        };

        video.setOnPreparedListener(player -> {
            if (video != currentVideo || isFinishing() || isDestroyed()) return;
            Log.i("ARK_PERF", "video_prepared_ms="
                    + (SystemClock.elapsedRealtime() - videoStartMs)
                    + " cached=" + playingFromCache[0]);
            final Runnable revealVideo = () -> {
                if (video != currentVideo || isFinishing() || isDestroyed()) return;
                posterView.setVisibility(View.GONE);
                if (loading != null) loading.setVisibility(View.GONE);
                if (currentVideo.isPlaying()) scheduleVideoCache.run();
            };
            pendingPosterHide = revealVideo;
            player.setOnInfoListener((mp, what, extra) -> {
                if (video != currentVideo || isFinishing() || isDestroyed()) return false;
                if (what == MediaPlayer.MEDIA_INFO_VIDEO_RENDERING_START) {
                    currentVideo.removeCallbacks(revealVideo);
                    revealVideo.run();
                    scheduleVideoCache.run();
                    return true;
                } else if (what == MediaPlayer.MEDIA_INFO_BUFFERING_START) {
                    if (loading != null) loading.setVisibility(View.VISIBLE);
                    return true;
                } else if (what == MediaPlayer.MEDIA_INFO_BUFFERING_END) {
                    if (loading != null) loading.setVisibility(View.GONE);
                    return true;
                }
                return false;
            });
            if (loading != null) loading.setVisibility(View.GONE);
            if (position > 0) video.seekTo(position);
            int dur = video.getDuration();
            if (dur > 0) {
                seekBar.setMax(dur);
                timeTotal.setText(formatMs(dur));
            }
            if (!mediaPaused) {
                video.start();
                currentVideo.postDelayed(revealVideo, 150);
                video.removeCallbacks(progressTick);
                video.post(progressTick);
                scheduleAutoHide();
            }
            syncPlayIcon();
        });
        video.setOnCompletionListener(player -> {
            if (isFinishing() || isDestroyed()) return;
            syncPlayIcon();
            setChromeVisible(true);
        });
        video.setOnErrorListener((player, what, extra) -> {
            if (video != currentVideo || isFinishing() || isDestroyed()) return true;
            if (playingFromCache[0]) {
                playingFromCache[0] = false;
                //noinspection ResultOfMethodCallIgnored
                cachedFile.delete();
                if (loading != null) loading.setVisibility(View.VISIBLE);
                video.setVideoURI(Uri.parse(url), headers);
                return true;
            }
            if (loading != null) loading.setVisibility(View.GONE);
            posterView.setVisibility(View.GONE);
            TextView error = Ui.label(this, getString(R.string.video_failed), 14, Color.WHITE, false);
            error.setGravity(Gravity.CENTER);
            error.setPadding(Ui.dp(this, 16), Ui.dp(this, 12), Ui.dp(this, 16), Ui.dp(this, 12));
            mediaStage.addView(error, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.CENTER));
            setChromeVisible(true);
            return true;
        });
    }

    private void buildVideoControls() {
        videoControls = Ui.row(this);
        videoControls.setGravity(Gravity.CENTER_VERTICAL);
        videoControls.setBackgroundColor(0xC8090D14);
        videoControls.setPadding(Ui.dp(this, 8), Ui.dp(this, 8), Ui.dp(this, 8), Ui.dp(this, 12));

        playPauseBtn = overlayIcon(R.drawable.ic_web_pause, getString(R.string.video), v -> {
            if (video == null) return;
            if (video.isPlaying()) {
                video.pause();
                viewerRoot.removeCallbacks(hideChrome);
            } else {
                video.start();
                video.removeCallbacks(progressTick);
                video.post(progressTick);
                scheduleAutoHide();
            }
            syncPlayIcon();
        });
        videoControls.addView(playPauseBtn, Ui.lp(Ui.dp(this, 40), Ui.dp(this, 40)));

        timeNow = Ui.label(this, "00:00", 11.5f, Color.WHITE, false);
        timeNow.setTypeface(Typeface.MONOSPACE);
        videoControls.addView(timeNow, Ui.margins(this, Ui.WRAP, Ui.WRAP, 2, 0, 6, 0));

        seekBar = new SeekBar(this);
        seekBar.setProgressTintList(ColorStateList.valueOf(Ui.accent(this)));
        seekBar.setThumbTintList(ColorStateList.valueOf(Color.WHITE));
        seekBar.setProgressBackgroundTintList(ColorStateList.valueOf(0x66FFFFFF));
        seekBar.setOnSeekBarChangeListener(new SeekBar.OnSeekBarChangeListener() {
            @Override
            public void onProgressChanged(SeekBar bar, int progress, boolean fromUser) {
                if (fromUser) timeNow.setText(formatMs(progress));
            }

            @Override
            public void onStartTrackingTouch(SeekBar bar) {
                scrubbing = true;
                viewerRoot.removeCallbacks(hideChrome);
            }

            @Override
            public void onStopTrackingTouch(SeekBar bar) {
                scrubbing = false;
                if (video != null) video.seekTo(bar.getProgress());
                scheduleAutoHide();
            }
        });
        videoControls.addView(seekBar, Ui.lp(0, Ui.WRAP, 1));

        timeTotal = Ui.label(this, "00:00", 11.5f, 0xCCFFFFFF, false);
        timeTotal.setTypeface(Typeface.MONOSPACE);
        videoControls.addView(timeTotal, Ui.margins(this, Ui.WRAP, Ui.WRAP, 6, 0, 4, 0));

        videoFullscreenBtn = overlayIcon(
                fullscreen ? R.drawable.ic_web_exit_fullscreen : R.drawable.ic_web_fullscreen,
                getString(fullscreen ? R.string.ni_exit_fullscreen : R.string.ni_fullscreen),
                v -> toggleFullscreen());
        videoControls.addView(videoFullscreenBtn, Ui.lp(Ui.dp(this, 40), Ui.dp(this, 40)));

        mediaStage.addView(videoControls, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.BOTTOM));
    }

    private void syncPlayIcon() {
        if (playPauseBtn == null || video == null) return;
        playPauseBtn.setImageResource(video.isPlaying() ? R.drawable.ic_web_pause : R.drawable.ic_web_play);
    }

    private void toggleFullscreen() {
        fullscreen = !fullscreen;
        if (isVideoMode) {
            setRequestedOrientation(fullscreen
                    ? ActivityInfo.SCREEN_ORIENTATION_SENSOR_LANDSCAPE
                    : ActivityInfo.SCREEN_ORIENTATION_UNSPECIFIED);
        } else {
            setChromeVisible(!fullscreen);
        }
        applyFullscreenState();
    }

    private void applyFullscreenState() {
        int icon = fullscreen ? R.drawable.ic_web_exit_fullscreen : R.drawable.ic_web_fullscreen;
        String desc = getString(fullscreen ? R.string.ni_exit_fullscreen : R.string.ni_fullscreen);
        if (fullscreenBtn != null) {
            fullscreenBtn.setImageResource(icon);
            fullscreenBtn.setContentDescription(desc);
            fullscreenBtn.setTooltipText(desc);
        }
        if (videoFullscreenBtn != null) {
            videoFullscreenBtn.setImageResource(icon);
            videoFullscreenBtn.setContentDescription(desc);
            videoFullscreenBtn.setTooltipText(desc);
        }
        setSystemBarsHidden(fullscreen || !chromeVisible);
    }

    private void setChromeVisible(boolean visible) {
        chromeVisible = visible;
        int vis = visible ? View.VISIBLE : View.GONE;
        if (topOverlay != null) topOverlay.setVisibility(vis);
        if (videoControls != null) videoControls.setVisibility(vis);
        syncGalleryDots();
        setSystemBarsHidden(fullscreen || !visible);
    }

    private void scheduleAutoHide() {
        if (viewerRoot == null) return;
        viewerRoot.removeCallbacks(hideChrome);
        if (isVideoMode && video != null && video.isPlaying()) {
            viewerRoot.postDelayed(hideChrome, 3500);
        }
    }

    private void setSystemBarsHidden(boolean hide) {
        Window window = getWindow();
        WindowInsetsControllerCompat controller = WindowCompat.getInsetsController(window, window.getDecorView());
        if (controller == null) return;
        controller.setSystemBarsBehavior(WindowInsetsControllerCompat.BEHAVIOR_SHOW_TRANSIENT_BARS_BY_SWIPE);
        if (hide) controller.hide(WindowInsetsCompat.Type.systemBars());
        else controller.show(WindowInsetsCompat.Type.systemBars());
    }

    @Override
    public void onBackPressed() {
        if (fullscreen) {
            toggleFullscreen();
            return;
        }
        super.onBackPressed();
    }

    private boolean mediaPaused = false;

    @Override
    protected void onResume() {
        super.onResume();
        mediaPaused = false;
    }

    @Override
    protected void onPause() {
        super.onPause();
        mediaPaused = true;
        if (viewerRoot != null) {
            viewerRoot.removeCallbacks(hideChrome);
            viewerRoot.removeCallbacks(preloadAdjacent);
        }
        if (video != null) {
            video.removeCallbacks(progressTick);
            if (pendingPosterHide != null) video.removeCallbacks(pendingPosterHide);
            if (pendingVideoCache != null) video.removeCallbacks(pendingVideoCache);
            position = video.getCurrentPosition();
            video.pause();
            syncPlayIcon();
        }
    }

    @Override
    protected void onDestroy() {
        mediaPaused = true;
        if (viewerRoot != null) {
            viewerRoot.removeCallbacks(hideChrome);
            viewerRoot.removeCallbacks(preloadAdjacent);
        }
        if (video != null) {
            video.removeCallbacks(progressTick);
            if (pendingPosterHide != null) video.removeCallbacks(pendingPosterHide);
            if (pendingVideoCache != null) video.removeCallbacks(pendingVideoCache);
            try { video.stopPlayback(); } catch (Exception ignored) {}
            video = null;
        }
        super.onDestroy();
    }

    @Override
    protected void onSaveInstanceState(Bundle outState) {
        super.onSaveInstanceState(outState);
        outState.putInt("position", video == null ? position : video.getCurrentPosition());
        outState.putBoolean("fullscreen", fullscreen);
        outState.putInt("gallery_index", galleryIndex);
    }

    @Override
    protected void reload() {
        doneRefreshing();
    }

    /** Fit-to-screen, pinch zoom (1x-5x), pan, double-tap zoom toggle, long-press menu, and smooth horizontal swipe gallery switching. */
    private static final class Zoom {
        interface CanSwipe {
            boolean can(int delta);
        }

        interface OnSwipe {
            void swipe(int delta);
        }

        private final ImageView view;
        private final Matrix matrix = new Matrix();
        private final ScaleGestureDetector scaler;
        private final GestureDetector gestures;
        private final CanSwipe canSwipe;
        private final OnSwipe onSwipe;
        private final int touchSlop;
        private float currentScale = 1f;
        private float downRawX, downRawY, lastX, lastY;
        private long downTimeMs;
        private boolean swipingGallery;
        private boolean swipeCommitted;

        Zoom(ImageView view, Runnable onSingleTap, Runnable onLongPress,
             CanSwipe canSwipe, OnSwipe onSwipe) {
            this.view = view;
            this.canSwipe = canSwipe;
            this.onSwipe = onSwipe;
            this.touchSlop = Math.max(8, android.view.ViewConfiguration.get(view.getContext()).getScaledTouchSlop());
            scaler = new ScaleGestureDetector(view.getContext(), new ScaleGestureDetector.SimpleOnScaleGestureListener() {
                @Override
                public boolean onScale(ScaleGestureDetector detector) {
                    swipingGallery = false;
                    view.setTranslationX(0f);
                    float factor = detector.getScaleFactor();
                    float next = Math.max(0.8f, Math.min(5f, currentScale * factor));
                    float applied = next / currentScale;
                    currentScale = next;
                    matrix.postScale(applied, applied, detector.getFocusX(), detector.getFocusY());
                    view.setImageMatrix(matrix);
                    return true;
                }
            });
            gestures = new GestureDetector(view.getContext(), new GestureDetector.SimpleOnGestureListener() {
                @Override
                public boolean onSingleTapConfirmed(MotionEvent e) {
                    if (onSingleTap != null) onSingleTap.run();
                    return true;
                }

                @Override
                public void onLongPress(MotionEvent e) {
                    if (!scaler.isInProgress() && !swipingGallery && onLongPress != null) onLongPress.run();
                }

                @Override
                public boolean onDoubleTap(MotionEvent e) {
                    if (currentScale > 1.25f) {
                        fit();
                    } else {
                        float applied = 2.5f / currentScale;
                        currentScale = 2.5f;
                        matrix.postScale(applied, applied, e.getX(), e.getY());
                        view.setImageMatrix(matrix);
                    }
                    return true;
                }
            });
            view.addOnLayoutChangeListener((v, l, t, r, b, ol, ot, or, ob) -> {
                if (currentScale <= 1.05f) fit();
            });
            view.setOnTouchListener((v, event) -> {
                scaler.onTouchEvent(event);
                gestures.onTouchEvent(event);
                switch (event.getActionMasked()) {
                    case MotionEvent.ACTION_DOWN:
                        downRawX = event.getRawX();
                        downRawY = event.getRawY();
                        downTimeMs = event.getEventTime();
                        lastX = event.getX();
                        lastY = event.getY();
                        swipingGallery = false;
                        swipeCommitted = false;
                        view.animate().cancel();
                        break;
                    case MotionEvent.ACTION_MOVE:
                        if (!scaler.isInProgress() && event.getPointerCount() == 1) {
                            if (currentScale > 1.03f) {
                                matrix.postTranslate(event.getX() - lastX, event.getY() - lastY);
                                view.setImageMatrix(matrix);
                            } else if (onSwipe != null && canSwipe != null) {
                                float totalDx = event.getRawX() - downRawX;
                                float totalDy = event.getRawY() - downRawY;
                                if (!swipingGallery && Math.abs(totalDx) > touchSlop
                                        && Math.abs(totalDx) > Math.abs(totalDy) * 1.1f) {
                                    swipingGallery = true;
                                }
                                if (swipingGallery) {
                                    int delta = totalDx < 0 ? 1 : -1;
                                    float visualDx = canSwipe.can(delta) ? totalDx : totalDx * 0.25f;
                                    view.setTranslationX(visualDx);
                                }
                            }
                        }
                        lastX = event.getX();
                        lastY = event.getY();
                        break;
                    case MotionEvent.ACTION_UP:
                    case MotionEvent.ACTION_CANCEL:
                        if (currentScale < 1f) fit();
                        if (event.getActionMasked() == MotionEvent.ACTION_UP
                                && swipingGallery && !swipeCommitted && onSwipe != null && canSwipe != null) {
                            float totalDx = event.getRawX() - downRawX;
                            long dt = Math.max(1L, event.getEventTime() - downTimeMs);
                            float velocityPxPerSec = Math.abs(totalDx) * 1000f / dt;
                            float distThreshold = Math.max(Ui.dp(view.getContext(), 56), view.getWidth() * 0.16f);
                            float flingMinDist = Ui.dp(view.getContext(), 32);
                            int delta = totalDx < 0 ? 1 : -1;
                            boolean commit = (Math.abs(totalDx) >= distThreshold
                                    || (Math.abs(totalDx) >= flingMinDist && velocityPxPerSec >= 320f))
                                    && canSwipe.can(delta);
                            if (commit) {
                                swipeCommitted = true;
                                onSwipe.swipe(delta);
                            } else {
                                view.animate().translationX(0f).setDuration(160).start();
                            }
                        } else if (!swipeCommitted && view.getTranslationX() != 0f) {
                            view.animate().translationX(0f).setDuration(140).start();
                        }
                        swipingGallery = false;
                        break;
                    default:
                        break;
                }
                return true;
            });
        }

        void fit() {
            Drawable d = view.getDrawable();
            if (d == null || view.getWidth() == 0) return;
            currentScale = 1f;
            matrix.setRectToRect(new RectF(0, 0, d.getIntrinsicWidth(), d.getIntrinsicHeight()),
                    new RectF(0, 0, view.getWidth(), view.getHeight()), Matrix.ScaleToFit.CENTER);
            view.setImageMatrix(matrix);
        }
    }
}
