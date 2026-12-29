/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.Manifest;
import android.app.Activity;
import android.content.ClipData;
import android.content.ClipDescription;
import android.content.ClipboardManager;
import android.content.ContentResolver;
import android.content.ContentUris;
import android.content.Context;
import android.content.SharedPreferences;
import android.content.pm.PackageManager;
import android.database.ContentObserver;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.os.Handler;
import android.os.Looper;
import android.provider.MediaStore;
import android.util.Size;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.app.ActivityCompat;
import androidx.core.content.ContextCompat;

import com.masteryip.arkstudio.model.RecentImagePolicy;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import java.util.function.Consumer;

/**
 * WeChat-style floating preview bubble for recent screenshots/photos (MediaStore) and clipboard
 * images across chat and comment composers (T-1180). Decodes thumbnails asynchronously, listens to
 * window-focus regain (Android 10+ clipboard rule), auto-hides after {@link RecentImagePolicy#AUTO_HIDE_MS},
 * and reports visibility changes so scroll jump-to-bottom buttons yield cleanly.
 */
final class RecentImagePreviewHelper {
    private static final int REQ_MEDIA_PERMISSION = 4192;
    private static final String PREFS = "ark_recent_image_prefs";
    private static final String KEY_PERM_ASKED = "media_perm_asked";

    private final Activity host;
    private final Consumer<Uri> onAttach;
    private final Consumer<Boolean> onVisibilityChanged;
    private final Handler mainHandler = new Handler(Looper.getMainLooper());
    private final ClipboardManager clipboard;
    private final ClipboardManager.OnPrimaryClipChangedListener clipListener = this::checkNow;
    private final ContentObserver mediaObserver = new ContentObserver(mainHandler) {
        @Override
        public void onChange(boolean selfChange) {
            checkNow();
        }
    };
    private final Runnable hideTask;

    private FrameLayout bubbleView;
    private ImageView thumbView;
    private Uri currentUri;
    private String visibleKey = "";
    private String dismissedKey = "";
    private long decodeToken;
    private boolean attached;
    private boolean observerRegistered;
    private boolean enabled = true;

    RecentImagePreviewHelper(
            Activity host,
            Consumer<Uri> onAttach,
            Consumer<Boolean> onVisibilityChanged) {
        this.host = host;
        this.onAttach = onAttach;
        this.onVisibilityChanged = onVisibilityChanged;
        this.clipboard = (ClipboardManager) host.getSystemService(Context.CLIPBOARD_SERVICE);
        this.hideTask = () -> hide(true);
    }

    /** Creates the floating bubble and mounts it at bottom-end of {@code stage}. */
    void mountInStage(FrameLayout stage, int marginEndDp, int marginBottomDp) {
        if (stage == null) return;
        buildBubble();
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
        lp.setMargins(0, 0, Ui.dp(host, marginEndDp), Ui.dp(host, marginBottomDp));
        stage.addView(bubbleView, lp);
    }

    /** Creates a right-aligned compact overlay row placed above an input card (zero overlap). */
    FrameLayout buildHeaderSlot(int marginBottomDp) {
        buildBubble();
        FrameLayout slot = new FrameLayout(host);
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.END | Gravity.CENTER_VERTICAL);
        lp.setMargins(0, 0, 0, Ui.dp(host, marginBottomDp));
        slot.addView(bubbleView, lp);
        return slot;
    }

    private void buildBubble() {
        int d = Ui.dp(host, 1);
        bubbleView = new FrameLayout(host);
        bubbleView.setVisibility(View.GONE);
        bubbleView.setElevation(Ui.dp(host, 5));

        LinearLayout card = Ui.column(host);
        card.setGravity(Gravity.CENTER_HORIZONTAL);
        card.setBackground(Ui.rounded(Ui.cardColor(host), Ui.accent(host), host, 10));
        card.setPadding(Ui.dp(host, 5), Ui.dp(host, 5), Ui.dp(host, 5), Ui.dp(host, 4));
        card.setContentDescription(host.getString(R.string.recent_image_tap_attach));

        thumbView = new ImageView(host);
        thumbView.setScaleType(ImageView.ScaleType.CENTER_CROP);
        thumbView.setBackground(Ui.rounded(Ui.codeBg(host), 0, host, 6));
        thumbView.setClipToOutline(true);
        card.addView(thumbView, Ui.lp(Ui.dp(host, 54), Ui.dp(host, 64)));

        TextView caption = Ui.oneLine(Ui.label(host,
                host.getString(R.string.recent_image_tap_attach), 9.5f, Ui.accent(host), true));
        caption.setGravity(Gravity.CENTER);
        card.addView(caption, Ui.margins(host, Ui.WRAP, Ui.WRAP, 0, 3, 0, 0));

        Ui.clickable(card, v -> {
            Uri uri = currentUri;
            hide(true);
            if (uri != null && onAttach != null) onAttach.accept(uri);
        });
        bubbleView.addView(card, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));

        TextView closeBtn = Ui.label(host, "×", 11f, Color.WHITE, true);
        closeBtn.setGravity(Gravity.CENTER);
        GradientDrawable closeBg = new GradientDrawable();
        closeBg.setShape(GradientDrawable.OVAL);
        closeBg.setColor(0xC00F172A);
        closeBtn.setBackground(closeBg);
        closeBtn.setContentDescription(host.getString(R.string.recent_image_dismiss));
        Ui.clickable(closeBtn, v -> hide(true));
        FrameLayout.LayoutParams closeLp = new FrameLayout.LayoutParams(
                Ui.dp(host, 18), Ui.dp(host, 18), Gravity.TOP | Gravity.END);
        closeLp.setMargins(0, Math.max(0, d), Math.max(0, d), 0);
        bubbleView.addView(closeBtn, closeLp);
    }

    void setEnabled(boolean next) {
        enabled = next;
        if (!enabled) hide(false);
    }

    void attach() {
        if (attached) {
            registerMediaObserverIfAllowed();
            checkNow();
            return;
        }
        attached = true;
        if (clipboard != null) {
            try { clipboard.addPrimaryClipChangedListener(clipListener); } catch (Exception ignored) {}
        }
        registerMediaObserverIfAllowed();
        checkNow();
    }

    void detach() {
        attached = false;
        mainHandler.removeCallbacks(hideTask);
        if (clipboard != null) {
            try { clipboard.removePrimaryClipChangedListener(clipListener); } catch (Exception ignored) {}
        }
        if (observerRegistered) {
            observerRegistered = false;
            try { host.getContentResolver().unregisterContentObserver(mediaObserver); } catch (Exception ignored) {}
        }
        hide(false);
    }

    void onWindowFocusGained() {
        if (!attached) return;
        registerMediaObserverIfAllowed();
        checkNow();
    }

    void onMessageSent() {
        hide(true);
    }

    void onDialogDismissed() {
        detach();
        bubbleView = null;
        thumbView = null;
    }

    /** Asks for photo read permission once so recent screenshots auto-preview like WeChat. */
    void maybeRequestMediaPermissionOnce() {
        if (hasMediaPermission()) return;
        SharedPreferences prefs = host.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (prefs.getBoolean(KEY_PERM_ASKED, false)) return;
        prefs.edit().putBoolean(KEY_PERM_ASKED, true).apply();
        ActivityCompat.requestPermissions(host, new String[]{mediaPermission()}, REQ_MEDIA_PERMISSION);
    }

    boolean isVisible() {
        return bubbleView != null && bubbleView.getVisibility() == View.VISIBLE;
    }

    void checkNow() {
        if (!enabled || !attached || bubbleView == null || host.isFinishing() || host.isDestroyed()) return;
        final long token = ++decodeToken;
        final long nowMs = System.currentTimeMillis();
        final RecentImagePolicy.Candidate clipCandidate = readClipboardCandidate();
        final boolean canReadMedia = hasMediaPermission();
        Async.run(host, () -> {
            RecentImagePolicy.Candidate mediaCandidate = canReadMedia ? queryLatestMediaCandidate() : null;
            RecentImagePolicy.Candidate chosen = RecentImagePolicy.pickNewest(
                    clipCandidate, mediaCandidate, nowMs, RecentImagePolicy.RECENT_WINDOW_MS);
            if (!RecentImagePolicy.shouldShow(chosen, dismissedKey, visibleKey, enabled)) {
                return null;
            }
            Uri uri = Uri.parse(chosen.uriString);
            Bitmap bmp = decodeThumbnail(uri, Ui.dp(host, 128));
            if (bmp == null) return null;
            return new LoadedPreview(chosen.key, uri, bmp);
        }, loaded -> {
            if (loaded == null || token != decodeToken || !attached || bubbleView == null
                    || thumbView == null || host.isFinishing() || host.isDestroyed()) {
                if (loaded != null && loaded.bitmap != null && !loaded.bitmap.isRecycled()) {
                    loaded.bitmap.recycle();
                }
                return;
            }
            currentUri = loaded.uri;
            visibleKey = loaded.key;
            thumbView.setImageBitmap(loaded.bitmap);
            bubbleView.setVisibility(View.VISIBLE);
            notifyVisibility(true);
            mainHandler.removeCallbacks(hideTask);
            mainHandler.postDelayed(hideTask, RecentImagePolicy.AUTO_HIDE_MS);
        }, err -> { /* Ignore transient clipboard or MediaStore revocation errors. */ });
    }

    private void hide(boolean dismissCurrent) {
        decodeToken++;
        mainHandler.removeCallbacks(hideTask);
        if (dismissCurrent) {
            if (!visibleKey.isEmpty()) dismissedKey = visibleKey;
            else if (currentUri != null) dismissedKey = currentUri.toString();
        }
        visibleKey = "";
        currentUri = null;
        boolean wasVisible = isVisible();
        if (thumbView != null) thumbView.setImageDrawable(null);
        if (bubbleView != null) bubbleView.setVisibility(View.GONE);
        if (wasVisible) notifyVisibility(false);
    }

    private void notifyVisibility(boolean visible) {
        if (onVisibilityChanged != null) {
            onVisibilityChanged.accept(RecentImagePolicy.shouldSuppressJumpButton(visible));
        }
    }

    private void registerMediaObserverIfAllowed() {
        if (observerRegistered || !hasMediaPermission()) return;
        try {
            host.getContentResolver().registerContentObserver(
                    MediaStore.Images.Media.EXTERNAL_CONTENT_URI, true, mediaObserver);
            observerRegistered = true;
        } catch (Exception ignored) {}
    }

    private boolean hasMediaPermission() {
        return ContextCompat.checkSelfPermission(host, mediaPermission())
                == PackageManager.PERMISSION_GRANTED;
    }

    private static String mediaPermission() {
        return Build.VERSION.SDK_INT >= 33
                ? Manifest.permission.READ_MEDIA_IMAGES
                : Manifest.permission.READ_EXTERNAL_STORAGE;
    }

    private RecentImagePolicy.Candidate readClipboardCandidate() {
        if (clipboard == null) return null;
        try {
            ClipDescription desc = clipboard.getPrimaryClipDescription();
            if (desc == null || !desc.hasMimeType("image/*")) return null;
            ClipData clip = clipboard.getPrimaryClip();
            if (clip == null || clip.getItemCount() == 0) return null;
            Uri uri = clip.getItemAt(0).getUri();
            if (uri == null || !"content".equals(uri.getScheme())) return null;
            long ts = Build.VERSION.SDK_INT >= 26 ? desc.getTimestamp() : 0L;
            return new RecentImagePolicy.Candidate("clip:" + uri + ":" + ts, uri.toString(), ts, true);
        } catch (Exception ignored) {
            return null;
        }
    }

    private RecentImagePolicy.Candidate queryLatestMediaCandidate() {
        ContentResolver resolver = host.getContentResolver();
        Uri collection = MediaStore.Images.Media.EXTERNAL_CONTENT_URI;
        boolean hasPending = Build.VERSION.SDK_INT >= 29;
        String[] projection = hasPending
                ? new String[]{
                MediaStore.Images.Media._ID,
                MediaStore.Images.Media.DATE_ADDED,
                MediaStore.Images.Media.DATE_MODIFIED,
                MediaStore.Images.Media.MIME_TYPE,
                MediaStore.Images.Media.IS_PENDING
        }
                : new String[]{
                MediaStore.Images.Media._ID,
                MediaStore.Images.Media.DATE_ADDED,
                MediaStore.Images.Media.DATE_MODIFIED,
                MediaStore.Images.Media.MIME_TYPE
        };
        Cursor cursor = null;
        try {
            if (Build.VERSION.SDK_INT >= 26) {
                Bundle args = new Bundle();
                args.putStringArray(ContentResolver.QUERY_ARG_SORT_COLUMNS,
                        new String[]{MediaStore.Images.Media.DATE_ADDED});
                args.putInt(ContentResolver.QUERY_ARG_SORT_DIRECTION,
                        ContentResolver.QUERY_SORT_DIRECTION_DESCENDING);
                args.putInt(ContentResolver.QUERY_ARG_LIMIT, 3);
                cursor = resolver.query(collection, projection, args, null);
            } else {
                cursor = resolver.query(collection, projection, null, null,
                        MediaStore.Images.Media.DATE_ADDED + " DESC");
            }
            if (cursor == null) return null;
            while (cursor.moveToNext()) {
                if (hasPending) {
                    int pIdx = cursor.getColumnIndex(MediaStore.Images.Media.IS_PENDING);
                    if (pIdx >= 0 && !cursor.isNull(pIdx) && cursor.getInt(pIdx) != 0) continue;
                }
                int mimeIdx = cursor.getColumnIndex(MediaStore.Images.Media.MIME_TYPE);
                String mime = mimeIdx >= 0 && !cursor.isNull(mimeIdx) ? cursor.getString(mimeIdx) : "";
                if (!mime.startsWith("image/")) continue;
                long id = cursor.getLong(0);
                long added = cursor.isNull(1) ? 0L : cursor.getLong(1);
                long modified = cursor.isNull(2) ? 0L : cursor.getLong(2);
                long ts = Math.max(
                        RecentImagePolicy.normalizeEpochMs(added),
                        RecentImagePolicy.normalizeEpochMs(modified));
                Uri uri = ContentUris.withAppendedId(collection, id);
                return new RecentImagePolicy.Candidate("media:" + id + ":" + ts, uri.toString(), ts, false);
            }
        } catch (Exception ignored) {
            return null;
        } finally {
            if (cursor != null) {
                try { cursor.close(); } catch (Exception ignored) {}
            }
        }
        return null;
    }

    private Bitmap decodeThumbnail(Uri uri, int targetPx) {
        int size = Math.max(96, targetPx);
        if (Build.VERSION.SDK_INT >= 29) {
            try {
                return host.getContentResolver().loadThumbnail(uri, new Size(size, size), null);
            } catch (Exception ignored) {
                // Fall back to shared sampled stream decoder for clipboard/document providers.
            }
        }
        return SimpleDetailCommentComposer.decodeComposerThumbnail(host, uri, size);
    }

    private static final class LoadedPreview {
        final String key;
        final Uri uri;
        final Bitmap bitmap;

        LoadedPreview(String key, Uri uri, Bitmap bitmap) {
            this.key = key;
            this.uri = uri;
            this.bitmap = bitmap;
        }
    }
}
