/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.app.Activity;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.net.Uri;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatDialog;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.BuildConfig;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.ZhihuReviewCardView;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

/**
 * ARK-styled in-app update prompt bottom sheet (phone bottom-docked 20dp rounded sheet).
 * Shown when automatic check finds a newer version that has not been snoozed or skipped.
 */
public final class UpdatePromptSheet {
    private static boolean showing;

    private UpdatePromptSheet() {
    }

    /** Shows the update sheet if the activity is alive and no sheet is already visible. */
    public static void show(Activity activity, Updater.Check check) {
        if (activity == null || activity.isFinishing() || activity.isDestroyed()) return;
        if (check == null || check.entry == null || !check.entry.usable()) return;
        if (showing) return;

        UpdateModel.Entry entry = check.entry;
        boolean canSelfInstall = UpdatePromptPolicy.canSelfInstallInPlace(
                activity.getPackageName(), entry, Updater.isPreviewBuild());

        AppCompatDialog dialog = new AppCompatDialog(activity, androidx.appcompat.R.style.Theme_AppCompat_Dialog);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);
        dialog.setCanceledOnTouchOutside(true);

        boolean dark = Ui.isDark(activity);
        int surface = ZhihuReviewCardView.zhihuSurface(activity);
        int titleColor = ZhihuReviewCardView.zhihuTitle(activity);
        int muted = ZhihuReviewCardView.zhihuMuted(activity);
        int accent = Ui.primaryBtn(activity);
        int border = Ui.border(activity);

        LinearLayout sheet = Ui.column(activity);
        GradientDrawable sheetBg = new GradientDrawable();
        sheetBg.setColor(surface);
        float topRadius = Ui.dp(activity, 20);
        sheetBg.setCornerRadii(new float[]{topRadius, topRadius, topRadius, topRadius, 0, 0, 0, 0});
        sheetBg.setStroke(Ui.dp(activity, 1), ColorUtils.setAlphaComponent(border, dark ? 170 : 120));
        sheet.setBackground(sheetBg);
        sheet.setPadding(Ui.dp(activity, 18), Ui.dp(activity, 10), Ui.dp(activity, 18), Ui.dp(activity, 20));

        // Drag handle pill
        View handle = new View(activity);
        handle.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(muted, 90), 0, activity, 999));
        LinearLayout.LayoutParams handleLp = new LinearLayout.LayoutParams(Ui.dp(activity, 36), Ui.dp(activity, 4));
        handleLp.gravity = Gravity.CENTER_HORIZONTAL;
        handleLp.bottomMargin = Ui.dp(activity, 14);
        sheet.addView(handle, handleLp);

        // Header row: ARK prism badge + Title + Version pill
        LinearLayout header = Ui.row(activity);
        header.setGravity(Gravity.CENTER_VERTICAL);

        LinearLayout iconBox = Ui.column(activity);
        iconBox.setGravity(Gravity.CENTER);
        iconBox.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(accent, dark ? 36 : 22),
                ColorUtils.setAlphaComponent(accent, dark ? 90 : 50), activity, 12));
        ImageView prism = new ImageView(activity);
        prism.setImageResource(R.drawable.ic_ark_prism);
        prism.setScaleType(ImageView.ScaleType.FIT_CENTER);
        iconBox.addView(prism, Ui.lp(Ui.dp(activity, 24), Ui.dp(activity, 24)));
        header.addView(iconBox, Ui.margins(activity, Ui.dp(activity, 42), Ui.dp(activity, 42), 0, 0, 12, 0));

        LinearLayout titleCol = Ui.column(activity);
        TextView heading = Ui.label(activity, activity.getString(R.string.update_prompt_title),
                17f, titleColor, true);
        titleCol.addView(heading, Ui.lp(Ui.MATCH, Ui.WRAP));

        String currentLabel = "v" + BuildConfig.VERSION_NAME;
        String nextLabel = UpdateModel.label(entry);
        String arrowLine = activity.getString(R.string.update_prompt_version_arrow, currentLabel, nextLabel);
        if (entry.size > 0) {
            arrowLine = arrowLine + " · " + UpdatePromptPolicy.formatBytes(entry.size);
        }
        TextView versionSub = Ui.label(activity, arrowLine, 12.5f, accent, true);
        versionSub.setPadding(0, Ui.dp(activity, 2), 0, 0);
        titleCol.addView(versionSub, Ui.lp(Ui.MATCH, Ui.WRAP));

        header.addView(titleCol, Ui.lp(0, Ui.WRAP, 1f));
        sheet.addView(header, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        // Optional preview cross-channel note
        if (!canSelfInstall && Updater.isPreviewBuild()) {
            TextView note = Ui.label(activity,
                    activity.getString(R.string.update_preview_cross_channel_note),
                    12.5f, muted, false);
            note.setLineSpacing(Ui.dp(activity, 2), 1f);
            note.setBackground(Ui.rounded(
                    ColorUtils.setAlphaComponent(Ui.semWarnSolid(activity), dark ? 34 : 20),
                    ColorUtils.setAlphaComponent(Ui.semWarnSolid(activity), dark ? 90 : 55),
                    activity, 10));
            note.setPadding(Ui.dp(activity, 11), Ui.dp(activity, 9), Ui.dp(activity, 11), Ui.dp(activity, 9));
            sheet.addView(note, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
        }

        // Release notes highlights card (when available)
        List<String> highlights = UpdatePromptPolicy.extractReleaseHighlights(entry.releaseNotes, 5);
        if (!highlights.isEmpty()) {
            LinearLayout notesCard = Ui.column(activity);
            notesCard.setBackground(Ui.rounded(
                    ZhihuReviewCardView.zhihuPillBg(activity),
                    ColorUtils.setAlphaComponent(border, 120), activity, 12));
            notesCard.setPadding(Ui.dp(activity, 12), Ui.dp(activity, 10), Ui.dp(activity, 12), Ui.dp(activity, 10));

            TextView notesTitle = Ui.label(activity,
                    activity.getString(R.string.update_prompt_highlights), 12f, muted, true);
            notesCard.addView(notesTitle, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

            ScrollView notesScroll = new ScrollView(activity);
            LinearLayout list = Ui.column(activity);
            for (String item : highlights) {
                LinearLayout bulletRow = Ui.row(activity);
                bulletRow.setGravity(Gravity.TOP);
                TextView dot = Ui.label(activity, "•", 13f, accent, true);
                dot.setPadding(0, 0, Ui.dp(activity, 6), 0);
                bulletRow.addView(dot, Ui.lp(Ui.WRAP, Ui.WRAP));
                TextView line = Ui.label(activity, item, 13f, titleColor, false);
                line.setLineSpacing(Ui.dp(activity, 2), 1f);
                bulletRow.addView(line, Ui.lp(0, Ui.WRAP, 1f));
                list.addView(bulletRow, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 0, 0, 5));
            }
            notesScroll.addView(list, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
            notesCard.addView(notesScroll, new LinearLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
            sheet.addView(notesCard, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 0, 0, 14));
        }

        // Primary CTA button
        Button primaryBtn = Ui.button(activity,
                activity.getString(canSelfInstall ? R.string.update_prompt_now : R.string.update_prompt_open_release),
                true, false);
        primaryBtn.setOnClickListener(v -> {
            dialog.dismiss();
            if (canSelfInstall) {
                activity.startActivity(UpdateActivity.intent(activity, true));
            } else {
                openUrl(activity, UpdatePromptPolicy.resolveReleaseUrl(entry));
            }
        });
        sheet.addView(primaryBtn, Ui.margins(activity, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Secondary action row: Later (24h snooze) + Skip this version
        LinearLayout secondaryRow = Ui.row(activity);
        secondaryRow.setGravity(Gravity.CENTER_VERTICAL);

        Button laterBtn = Ui.button(activity, activity.getString(R.string.update_prompt_later), false, false);
        laterBtn.setOnClickListener(v -> {
            Updater.snoozePrompt(activity);
            dialog.dismiss();
        });
        secondaryRow.addView(laterBtn, Ui.margins(activity, 0, Ui.WRAP, 0, 0, 8, 0));
        ((LinearLayout.LayoutParams) laterBtn.getLayoutParams()).weight = 1f;

        Button skipBtn = Ui.button(activity, activity.getString(R.string.update_prompt_skip), false, false);
        skipBtn.setOnClickListener(v -> {
            Updater.dismissVersion(activity, entry);
            dialog.dismiss();
        });
        secondaryRow.addView(skipBtn, Ui.lp(0, Ui.WRAP, 1f));

        sheet.addView(secondaryRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        dialog.setContentView(sheet);
        dialog.setOnDismissListener(d -> showing = false);

        Window win = dialog.getWindow();
        if (win != null) {
            win.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            win.setGravity(Gravity.BOTTOM);
            win.setLayout(WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.WRAP_CONTENT);
            win.setDimAmount(dark ? 0.62f : 0.42f);
        }
        showing = true;
        try {
            dialog.show();
        } catch (Exception ignored) {
            showing = false;
        }
    }

    private static void openUrl(Activity activity, String url) {
        try {
            activity.startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
        } catch (Exception e) {
            Toast.makeText(activity, R.string.about_open_failed, Toast.LENGTH_SHORT).show();
        }
    }
}
