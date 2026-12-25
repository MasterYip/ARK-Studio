/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.view.Gravity;
import android.view.HapticFeedbackConstants;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import java.util.Locale;

/**
 * Modern bottom action sheet for ARK media & attachments (images, videos, audio, documents/APKs),
 * matching {@link NodeMenu}'s flush phone sheet styling and supporting long-press + overflow entry.
 */
final class MediaMenu {
    private MediaMenu() {}

    static final class Item {
        final String url;
        final String caption;
        final String kind;
        final String mediaRef;
        final boolean offerOpen;
        final Runnable onOpen;
        final Runnable onRemove;
        final String projectId;

        Item(String url, String caption, String kind, String mediaRef,
             boolean offerOpen, Runnable onOpen, Runnable onRemove) {
            this(url, caption, kind, mediaRef, offerOpen, onOpen, onRemove, null);
        }

        Item(String url, String caption, String kind, String mediaRef,
             boolean offerOpen, Runnable onOpen, Runnable onRemove, String projectId) {
            this.url = url == null ? "" : url;
            this.caption = caption == null ? "" : caption;
            this.kind = kind == null ? "" : kind;
            this.mediaRef = mediaRef == null ? "" : mediaRef;
            this.offerOpen = offerOpen;
            this.onOpen = onOpen;
            this.onRemove = onRemove;
            this.projectId = projectId == null ? "" : projectId.trim();
        }
    }

    /** Attaches a long-press listener to any thumbnail, attachment row, or inline media figure. */
    static void attach(BaseActivity a, View view, String url, String caption, String kind) {
        attach(a, view, url, caption, kind, "", true, null, null, null);
    }

    static void attach(BaseActivity a, View view, String url, String caption, String kind,
                       String mediaRef, boolean offerOpen, Runnable onOpen, Runnable onRemove) {
        attach(a, view, url, caption, kind, mediaRef, offerOpen, onOpen, onRemove, null);
    }

    static void attach(BaseActivity a, View view, String url, String caption, String kind,
                       String mediaRef, boolean offerOpen, Runnable onOpen, Runnable onRemove, String projectId) {
        if (view == null || url == null || url.trim().isEmpty()) return;
        view.setLongClickable(true);
        view.setOnLongClickListener(v -> {
            v.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS);
            show(a, new Item(url, caption, kind, mediaRef, offerOpen, onOpen, onRemove, projectId));
            return true;
        });
    }

    static void show(BaseActivity a, Item item) {
        if (a == null || a.isFinishing() || item == null || item.url.trim().isEmpty()) return;
        String projScope = item.projectId.isEmpty() ? a.activeMediaProjectId() : item.projectId;
        String resolvedUrl = Links.absolute(a, item.url);
        String ref = item.mediaRef.isEmpty() ? MediaDownload.extractMediaRef(item.url) : item.mediaRef;
        if (ref.isEmpty()) ref = MediaDownload.extractMediaRef(resolvedUrl);

        String kindLower = item.kind.toLowerCase(Locale.ROOT);
        boolean isImage = "image".equals(kindLower)
                || resolvedUrl.toLowerCase(Locale.ROOT).matches(".*\\.(png|jpe?g|webp|gif|bmp|svg)([?#].*)?");
        boolean isVideo = !isImage && MediaActivity.isVideo(kindLower, resolvedUrl);
        String kindKey = isImage ? "image" : isVideo ? "video" : (kindLower.isEmpty() ? "file" : kindLower);
        String title = MediaDownload.fallbackTitle(resolvedUrl, item.caption, kindKey);

        AppCompatDialog sheet = new AppCompatDialog(a);
        sheet.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout container = Ui.column(a);
        boolean phoneSheet = a.getResources().getDisplayMetrics().widthPixels < Ui.dp(a, 600);
        if (phoneSheet) {
            android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
            bg.setColor(Ui.color(a, R.color.ark_modal));
            float r = Ui.dp(a, 20);
            bg.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
            bg.setStroke(Math.max(1, Ui.dp(a, 1) / 2), Ui.border(a));
            container.setBackground(bg);
            container.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 18));
        } else {
            container.setBackground(Ui.rounded(Ui.color(a, R.color.ark_modal), Ui.border(a), a, 18));
            container.setPadding(Ui.dp(a, 12), Ui.dp(a, 8), Ui.dp(a, 12), Ui.dp(a, 14));
        }

        // Drag handle
        View grip = new View(a);
        grip.setBackground(Ui.rounded(Ui.border(a), 0, a, 8));
        LinearLayout.LayoutParams gripLp = Ui.lp(Ui.dp(a, 36), Ui.dp(a, 4));
        gripLp.gravity = Gravity.CENTER_HORIZONTAL;
        gripLp.setMargins(0, Ui.dp(a, 2), 0, Ui.dp(a, 10));
        container.addView(grip, gripLp);

        // Media preview header (48x36 thumbnail + kind/ref chips + title)
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        ImageView thumb = new ImageView(a);
        thumb.setBackground(Ui.rounded(isVideo ? Ui.accentSoft(a) : Ui.codeBg(a), Ui.border(a), a, 8));
        thumb.setClipToOutline(true);
        thumb.setContentDescription(title);
        if (isImage && !ProjectMessageImages.vector(title)) {
            thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
            if (!projScope.isEmpty()) {
                Images.loadForProject(a, a.api, a.session, projScope, resolvedUrl, 240, thumb);
            } else {
                Images.load(a, a.api, a.session, resolvedUrl, 240, thumb);
            }
        } else {
            thumb.setScaleType(ImageView.ScaleType.CENTER);
            thumb.setImageResource(isVideo ? R.drawable.ic_web_play : R.drawable.ic_web_overview);
            thumb.setColorFilter(isVideo ? Ui.accent(a) : Ui.muted(a));
        }
        header.addView(thumb, Ui.margins(a, Ui.dp(a, 48), Ui.dp(a, 36), 4, 0, 10, 0));

        LinearLayout meta = Ui.column(a);
        LinearLayout chips = Ui.row(a);
        chips.addView(Ui.chip(a, Labels.of(a, kindKey), Ui.accent(a), Ui.accentSoft(a)));
        if (!ref.isEmpty()) {
            TextView refChip = Ui.chip(a, ref, Ui.muted(a), Ui.codeBg(a));
            refChip.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
            chips.addView(refChip);
        }
        meta.addView(chips);
        TextView titleView = Ui.oneLine(Ui.label(a, title, 14, Ui.text(a), true));
        meta.addView(titleView, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 4, 0));
        header.addView(meta, Ui.lp(0, Ui.WRAP, 1));
        container.addView(header, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        container.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 0, 2, 0, 4));

        ScrollView scroll = new ScrollView(a);
        LinearLayout list = Ui.column(a);
        scroll.addView(list);
        container.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (item.offerOpen) {
            Runnable openAction = item.onOpen != null ? item.onOpen : () -> {
                if (isImage || isVideo) {
                    a.startActivity(MediaActivity.intent(a, resolvedUrl, item.caption,
                            isImage ? "image" : "video", projScope));
                } else {
                    FeedReadStateResolver.openNonMediaAttachment(
                            a, resolvedUrl, title, item.caption, kindKey,
                            com.masteryip.arkstudio.model.PdfRouting.extractExtensionHint(
                                    item.caption, title, resolvedUrl, ""),
                            projScope);
                }
            };
            addRow(a, list, sheet, R.drawable.ic_web_fullscreen,
                    a.getString(isImage || isVideo ? R.string.media_action_view : R.string.media_action_open),
                    false, openAction);
        }

        addRow(a, list, sheet, R.drawable.ic_web_download,
                a.getString(R.string.media_action_download), false,
                () -> MediaDownload.download(a, resolvedUrl, item.caption, kindKey, projScope));

        addRow(a, list, sheet, R.drawable.ic_web_send,
                a.getString(R.string.media_action_share), false,
                () -> MediaDownload.share(a, resolvedUrl, item.caption, kindKey, projScope));

        addRow(a, list, sheet, R.drawable.ic_web_external,
                a.getString(R.string.media_action_open_with), false,
                () -> MediaDownload.openWith(a, resolvedUrl, item.caption, kindKey, projScope));

        list.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 4, 4, 4, 4));

        if (!ref.isEmpty()) {
            final String finalRef = ref;
            addRow(a, list, sheet, R.drawable.ic_web_copy,
                    a.getString(R.string.media_action_copy_ref, finalRef), false,
                    () -> copyText(a, "Media", finalRef, a.getString(R.string.media_copied_ref, finalRef)));
        }

        addRow(a, list, sheet, R.drawable.ic_web_copy,
                a.getString(R.string.media_action_copy_link), false,
                () -> copyText(a, "URL", resolvedUrl, a.getString(R.string.media_copied_link)));

        addRow(a, list, sheet, R.drawable.ic_web_globe,
                a.getString(R.string.media_action_open_browser), false,
                () -> Links.external(a, resolvedUrl));

        if (item.onRemove != null && !a.session.isReadOnly()) {
            list.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.hairline(a), 4, 4, 4, 4));
            addRow(a, list, sheet, R.drawable.ic_web_trash,
                    a.getString(R.string.ni_remove), true, item.onRemove);
        }

        sheet.setContentView(container);
        sheet.setCanceledOnTouchOutside(true);
        if (sheet.getWindow() != null) sheet.getWindow().setWindowAnimations(0);
        sheet.show();
        Window window = sheet.getWindow();
        if (window != null) {
            int width = a.getResources().getDisplayMetrics().widthPixels;
            window.setLayout(Math.min(width, Ui.dp(a, 500)), WindowManager.LayoutParams.WRAP_CONTENT);
            window.setGravity(width < Ui.dp(a, 600) ? Gravity.BOTTOM : Gravity.CENTER);
            window.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
        }
    }

    private static void addRow(BaseActivity a, LinearLayout list, AppCompatDialog sheet,
                               int iconRes, String text, boolean danger, Runnable action) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(Ui.dp(a, 44));
        row.setPadding(Ui.dp(a, 8), Ui.dp(a, 6), Ui.dp(a, 8), Ui.dp(a, 6));
        row.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 8));
        ImageView icon = new ImageView(a);
        icon.setImageResource(iconRes);
        icon.setColorFilter(danger ? Ui.danger(a) : Ui.muted(a));
        row.addView(icon, Ui.margins(a, Ui.dp(a, 18), Ui.dp(a, 18), 0, 0, 12, 0));
        TextView label = Ui.mediumLabel(a, text, 14, danger ? Ui.danger(a) : Ui.text(a));
        row.addView(label, Ui.lp(0, Ui.WRAP, 1));
        Ui.clickable(row, v -> {
            sheet.dismiss();
            action.run();
        });
        list.addView(row);
    }

    private static void copyText(BaseActivity a, String label, String value, String feedback) {
        ClipboardManager clipboard = (ClipboardManager) a.getSystemService(BaseActivity.CLIPBOARD_SERVICE);
        if (clipboard != null) clipboard.setPrimaryClip(ClipData.newPlainText(label, value));
        a.toast(feedback);
    }
}
