/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.platform;

import android.app.Activity;
import android.app.AlertDialog;
import android.content.ActivityNotFoundException;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import com.masteryip.arkstudio.BuildConfig;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.ui.Ui;

/**
 * First-launch Privacy Policy &amp; Terms of Service consent gate for app-store
 * distributions ({@link BuildConfig#REQUIRE_PRIVACY_CONSENT}).
 *
 * <p>In {@code store} builds, no network requests, background workers, or device
 * identifiers are accessed until the user explicitly agrees. Users can also
 * withdraw consent and clear local data from About &amp; Legal at any time.</p>
 */
public final class PrivacyConsent {
    public static final int CURRENT_VERSION = 1;
    private static final String PREFS = "ark_privacy_consent";
    private static final String KEY_VERSION = "accepted_version";
    private static final String KEY_ACCEPTED_AT = "accepted_at_ms";

    private PrivacyConsent() {
    }

    /** Pure-Java decision helper covered by JVM unit tests. */
    public static boolean needsConsent(boolean required, int acceptedVersion, int currentVersion) {
        return required && acceptedVersion < currentVersion;
    }

    public static boolean isRequired() {
        return BuildConfig.REQUIRE_PRIVACY_CONSENT;
    }

    public static int acceptedVersion(Context c) {
        SharedPreferences prefs = c.getApplicationContext()
                .getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        return prefs.getInt(KEY_VERSION, 0);
    }

    public static boolean isPending(Context c) {
        return needsConsent(isRequired(), acceptedVersion(c), CURRENT_VERSION);
    }

    public static void accept(Context c) {
        c.getApplicationContext()
                .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                .edit()
                .putInt(KEY_VERSION, CURRENT_VERSION)
                .putLong(KEY_ACCEPTED_AT, System.currentTimeMillis())
                .apply();
    }

    public static void revoke(Context c) {
        AppAnalytics.resetLocalData(c);
        c.getApplicationContext()
                .getSharedPreferences(PREFS, Context.MODE_PRIVATE)
                .edit()
                .remove(KEY_VERSION)
                .remove(KEY_ACCEPTED_AT)
                .apply();
    }

    public static void openUrl(Context c, String url) {
        if (url == null || url.trim().isEmpty()) return;
        try {
            Intent intent = new Intent(Intent.ACTION_VIEW, Uri.parse(url.trim()));
            if (!(c instanceof Activity)) {
                intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
            }
            c.startActivity(intent);
        } catch (ActivityNotFoundException ignored) {
            Toast.makeText(c, url, Toast.LENGTH_LONG).show();
        }
    }

    public static AlertDialog showDialog(Activity activity, Runnable onAccepted, Runnable onDeclined) {
        ScrollView scroll = new ScrollView(activity);
        LinearLayout content = Ui.column(activity);
        int pad = Ui.dp(activity, 20);
        content.setPadding(pad, Ui.dp(activity, 12), pad, Ui.dp(activity, 8));

        TextView body = Ui.body(activity, activity.getString(R.string.privacy_consent_body));
        body.setLineSpacing(Ui.dp(activity, 3), 1f);
        content.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));

        content.addView(Ui.space(activity, 14));

        TextView privacyLink = Ui.label(
                activity,
                activity.getString(R.string.privacy_consent_view_privacy) + "  →",
                14f,
                Ui.accent(activity),
                true);
        privacyLink.setPadding(0, Ui.dp(activity, 8), 0, Ui.dp(activity, 8));
        privacyLink.setOnClickListener(v -> openUrl(activity, BuildConfig.PRIVACY_POLICY_URL));
        content.addView(privacyLink, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView termsLink = Ui.label(
                activity,
                activity.getString(R.string.privacy_consent_view_terms) + "  →",
                14f,
                Ui.accent(activity),
                true);
        termsLink.setPadding(0, Ui.dp(activity, 8), 0, Ui.dp(activity, 4));
        termsLink.setOnClickListener(v -> openUrl(activity, BuildConfig.TERMS_URL));
        content.addView(termsLink, Ui.lp(Ui.MATCH, Ui.WRAP));

        scroll.addView(content);

        AlertDialog dialog = new AlertDialog.Builder(activity)
                .setTitle(R.string.privacy_consent_title)
                .setView(scroll)
                .setCancelable(false)
                .setPositiveButton(R.string.privacy_consent_agree, (d, which) -> {
                    accept(activity);
                    if (onAccepted != null) onAccepted.run();
                })
                .setNegativeButton(R.string.privacy_consent_decline, (d, which) -> {
                    if (onDeclined != null) onDeclined.run();
                })
                .create();
        dialog.setCanceledOnTouchOutside(false);
        dialog.show();
        return dialog;
    }

    /** Gates activity startup behind the privacy dialog in store builds before any network/SDK work runs. */
    public static void gateLaunch(Activity activity, Runnable onReady) {
        if (!isPending(activity)) {
            if (onReady != null) onReady.run();
            return;
        }
        View backdrop = new View(activity);
        backdrop.setBackgroundColor(Ui.bg(activity));
        activity.setContentView(backdrop);
        showDialog(activity, onReady, activity::finishAffinity);
    }
}
