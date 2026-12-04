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
import android.net.Uri;
import android.os.Bundle;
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
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.HashMap;
import java.util.Locale;
import java.util.Map;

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

    private FrameLayout viewerRoot;
    private FrameLayout mediaStage;
    private LinearLayout topOverlay;
    private LinearLayout videoControls;
    private TextView overlayTitleView;
    private TextView galleryCounterView;
    private TextView prevBtn, nextBtn;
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
        buildGalleryNavButtons();
        bindCurrentMedia();
        applyFullscreenState();
    }

    private boolean hasGallery() {
        return galleryUrls != null && galleryUrls.size() > 1;
    }

    private void buildGalleryNavButtons() {
        if (!hasGallery()) return;
        prevBtn = galleryArrowButton("‹", v -> stepGallery(-1));
        FrameLayout.LayoutParams prevLp = new FrameLayout.LayoutParams(
                Ui.dp(this, 42), Ui.dp(this, 42), Gravity.START | Gravity.CENTER_VERTICAL);
        prevLp.setMargins(Ui.dp(this, 10), 0, 0, 0);
        viewerRoot.addView(prevBtn, prevLp);

        nextBtn = galleryArrowButton("›", v -> stepGallery(1));
        FrameLayout.LayoutParams nextLp = new FrameLayout.LayoutParams(
                Ui.dp(this, 42), Ui.dp(this, 42), Gravity.END | Gravity.CENTER_VERTICAL);
        nextLp.setMargins(0, 0, Ui.dp(this, 10), 0);
        viewerRoot.addView(nextBtn, nextLp);
    }

    private TextView galleryArrowButton(String glyph, View.OnClickListener click) {
        TextView btn = Ui.label(this, glyph, 24f, Color.WHITE, true);
        btn.setGravity(Gravity.CENTER);
        btn.setBackground(Ui.rounded(0x99090D14, 0x55FFFFFF, this, 999));
        Ui.clickable(btn, click);
        return btn;
    }

    private void stepGallery(int delta) {
        if (!hasGallery()) return;
        int next = galleryIndex + delta;
        if (next < 0 || next >= galleryUrls.size()) return;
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
    }

    private void bindCurrentMedia() {
        if (viewerRoot != null) viewerRoot.removeCallbacks(hideChrome);
        if (video != null) {
            video.removeCallbacks(progressTick);
            try { video.stopPlayback(); } catch (Exception ignored) {}
            video = null;
        }
        videoControls = null;
        playPauseBtn = null;
        videoFullscreenBtn = null;
        seekBar = null;
        timeNow = null;
        timeTotal = null;
        loading = null;
        mediaStage.removeAllViews();

        if (!isVideoMode) showImage(mediaUrl, mediaCaption);
        else showVideo(mediaUrl);

        if (overlayTitleView != null) {
            overlayTitleView.setText(mediaCaption.isEmpty() ? getString(R.string.media) : mediaCaption);
        }
        if (galleryCounterView != null && hasGallery()) {
            galleryCounterView.setText((galleryIndex + 1) + " / " + galleryUrls.size());
        }
        syncGalleryButtons();
    }

    private void syncGalleryButtons() {
        if (!hasGallery()) return;
        if (prevBtn != null) {
            prevBtn.setVisibility(chromeVisible && galleryIndex > 0 ? View.VISIBLE : View.GONE);
        }
        if (nextBtn != null) {
            nextBtn.setVisibility(chromeVisible && galleryIndex < galleryUrls.size() - 1 ? View.VISIBLE : View.GONE);
        }
    }

    private void buildTopOverlay(String title, String url) {
        topOverlay = Ui.row(this);
        topOverlay.setGravity(Gravity.CENTER_VERTICAL);
        topOverlay.setBackgroundColor(0xB8090D14);
        topOverlay.setPadding(Ui.dp(this, 6), Ui.dp(this, 8), Ui.dp(this, 6), Ui.dp(this, 8));
        topOverlay.setMinimumHeight(Ui.dp(this, 52));

        topOverlay.addView(overlayIcon(R.drawable.ic_web_back, getString(R.string.back), v -> finish()),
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
                    v -> MediaDownload.download(this, mediaUrl, mediaCaption, mediaKind)),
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
                mediaUrl, mediaCaption, mediaKind, "", false, null, null));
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
        new Zoom(image, () -> setChromeVisible(!chromeVisible), () -> {
            image.performHapticFeedback(android.view.HapticFeedbackConstants.LONG_PRESS);
            openMediaMenu();
        });
    }

    private void showVideo(String url) {
        video = new VideoView(this);
        FrameLayout.LayoutParams params = new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH, Gravity.CENTER);
        mediaStage.addView(video, params);

        loading = new ProgressBar(this);
        loading.setIndeterminateTintList(ColorStateList.valueOf(Color.WHITE));
        mediaStage.addView(loading, new FrameLayout.LayoutParams(Ui.dp(this, 40), Ui.dp(this, 40), Gravity.CENTER));

        buildVideoControls();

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

        Map<String, String> headers = new HashMap<>();
        if (PairingLink.sameOrigin(session.serverUrl, url)) {
            headers.put(ArkClient.TOKEN_HEADER, session.token);
            headers.put(ArkClient.DEVICE_HEADER, ArkClient.deviceId());
            if (mediaProjectId != null && !mediaProjectId.isEmpty()) {
                headers.put("X-ARK-Expected-Project", mediaProjectId);
            }
            headers.put("android-allow-cross-domain-redirect", "0");
        }
        video.setVideoURI(Uri.parse(url), headers);
        video.setOnPreparedListener(player -> {
            if (loading != null) loading.setVisibility(View.GONE);
            if (position > 0) video.seekTo(position);
            int dur = video.getDuration();
            if (dur > 0) {
                seekBar.setMax(dur);
                timeTotal.setText(formatMs(dur));
            }
            video.start();
            syncPlayIcon();
            video.removeCallbacks(progressTick);
            video.post(progressTick);
            scheduleAutoHide();
        });
        video.setOnCompletionListener(player -> {
            syncPlayIcon();
            setChromeVisible(true);
        });
        video.setOnErrorListener((player, what, extra) -> {
            if (loading != null) loading.setVisibility(View.GONE);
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
        syncGalleryButtons();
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

    @Override
    protected void onPause() {
        super.onPause();
        if (viewerRoot != null) viewerRoot.removeCallbacks(hideChrome);
        if (video != null) {
            video.removeCallbacks(progressTick);
            position = video.getCurrentPosition();
            video.pause();
            syncPlayIcon();
        }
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

    /** Fit-to-screen, pinch zoom (1x-5x), pan, double-tap zoom toggle, and single-tap chrome toggle. */
    private static final class Zoom {
        private final ImageView view;
        private final Matrix matrix = new Matrix();
        private final ScaleGestureDetector scaler;
        private final GestureDetector gestures;
        private float currentScale = 1f;
        private float lastX, lastY;

        Zoom(ImageView view, Runnable onSingleTap, Runnable onLongPress) {
            this.view = view;
            scaler = new ScaleGestureDetector(view.getContext(), new ScaleGestureDetector.SimpleOnScaleGestureListener() {
                @Override
                public boolean onScale(ScaleGestureDetector detector) {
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
                    if (!scaler.isInProgress() && onLongPress != null) onLongPress.run();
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
                        lastX = event.getX();
                        lastY = event.getY();
                        break;
                    case MotionEvent.ACTION_MOVE:
                        if (!scaler.isInProgress() && event.getPointerCount() == 1 && currentScale > 1.02f) {
                            matrix.postTranslate(event.getX() - lastX, event.getY() - lastY);
                            view.setImageMatrix(matrix);
                        }
                        lastX = event.getX();
                        lastY = event.getY();
                        break;
                    case MotionEvent.ACTION_UP:
                        if (currentScale < 1f) fit();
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
