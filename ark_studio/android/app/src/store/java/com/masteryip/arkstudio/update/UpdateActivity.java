/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.update;

import android.app.AlertDialog;
import android.os.Bundle;
import android.view.Gravity;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatActivity;

import com.masteryip.arkstudio.BuildConfig;
import com.masteryip.arkstudio.MainActivity;
import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.ThemeGuard;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.PrivacyConsent;
import com.masteryip.arkstudio.ui.Ui;

/**
 * Store-flavor About &amp; Legal screen.
 *
 * <p>Replaces the direct-distribution APK updater with app-store compliant
 * disclosures: version info, MIIT App ICP filing number (when configured),
 * Privacy Policy &amp; Terms of Service links, Personal Information Collection
 * &amp; Third-Party SDK summary, and one-tap local data clearing / privacy
 * consent withdrawal.</p>
 */
public final class UpdateActivity extends AppCompatActivity {
    private static final String MIIT_PORTAL_URL = "https://beian.miit.gov.cn/";

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        ThemeGuard.applySavedNightMode(this);
        super.onCreate(savedInstanceState);

        LinearLayout root = Ui.column(this);
        root.setBackgroundColor(Ui.bg(this));

        // Top bar
        LinearLayout top = Ui.row(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        top.setPadding(Ui.dp(this, 8), Ui.dp(this, 10), Ui.dp(this, 16), Ui.dp(this, 10));
        Button back = Ui.button(this, "←", false, false);
        back.setOnClickListener(v -> finish());
        top.addView(back, Ui.lp(Ui.WRAP, Ui.WRAP));
        TextView title = Ui.heading(this, getString(R.string.update_title));
        title.setPadding(Ui.dp(this, 10), 0, 0, 0);
        top.addView(title, Ui.lp(0, Ui.WRAP, 1f));
        root.addView(top, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(Ui.divider(this));

        ScrollView scroll = new ScrollView(this);
        LinearLayout body = Ui.column(this);
        int pad = Ui.dp(this, 16);
        body.setPadding(pad, pad, pad, Ui.dp(this, 28));

        // 1. Version & Distribution card
        LinearLayout versionCard = Ui.card(this);
        versionCard.addView(Ui.heading(this, getString(R.string.app_name)));
        versionCard.addView(Ui.space(this, 6));
        versionCard.addView(Ui.body(this,
                getString(R.string.version_line, BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE)));
        versionCard.addView(Ui.space(this, 4));
        versionCard.addView(Ui.small(this,
                getString(R.string.about_channel_label) + ": " + getString(R.string.about_channel_store)));
        versionCard.addView(Ui.space(this, 6));
        versionCard.addView(Ui.small(this, getString(R.string.about_store_updates_hint)));
        body.addView(versionCard, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        // 2. Legal & Compliance links card
        LinearLayout legalCard = Ui.card(this);
        legalCard.addView(Ui.heading(this, getString(R.string.privacy_consent_title)));
        legalCard.addView(Ui.space(this, 8));
        addLinkRow(legalCard, getString(R.string.about_privacy_policy), BuildConfig.PRIVACY_POLICY_URL);
        legalCard.addView(Ui.divider(this));
        addLinkRow(legalCard, getString(R.string.about_terms_of_service), BuildConfig.TERMS_URL);
        String icp = BuildConfig.ICP_FILING_NUMBER == null ? "" : BuildConfig.ICP_FILING_NUMBER.trim();
        if (!icp.isEmpty()) {
            legalCard.addView(Ui.divider(this));
            addLinkRow(legalCard, getString(R.string.about_icp_filing) + ": " + icp, MIIT_PORTAL_URL);
        }
        body.addView(legalCard, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        // 3. Personal Information & SDK Disclosure card
        LinearLayout disclosureCard = Ui.card(this);
        disclosureCard.addView(Ui.heading(this, getString(R.string.about_data_summary_title)));
        disclosureCard.addView(Ui.space(this, 8));
        TextView summary = Ui.body(this, getString(R.string.about_data_summary_body));
        summary.setLineSpacing(Ui.dp(this, 3), 1f);
        disclosureCard.addView(summary);
        body.addView(disclosureCard, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        // 4. Local data & consent withdrawal card
        LinearLayout dataCard = Ui.card(this);
        dataCard.addView(Ui.heading(this, getString(R.string.about_data_deletion_title)));
        dataCard.addView(Ui.space(this, 8));
        TextView deletionInfo = Ui.body(this, getString(R.string.about_data_deletion_body));
        deletionInfo.setLineSpacing(Ui.dp(this, 3), 1f);
        dataCard.addView(deletionInfo);
        dataCard.addView(Ui.space(this, 12));
        Button clearBtn = Ui.button(this, getString(R.string.about_clear_local_data), false, true);
        clearBtn.setOnClickListener(v -> confirmClearLocalData());
        dataCard.addView(clearBtn, Ui.lp(Ui.MATCH, Ui.WRAP));
        body.addView(dataCard, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        scroll.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));
        root.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));
        setContentView(root);
    }

    private void addLinkRow(LinearLayout parent, String label, String url) {
        LinearLayout row = Ui.row(this);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(0, Ui.dp(this, 10), 0, Ui.dp(this, 10));
        TextView text = Ui.label(this, label, 14.5f, Ui.text(this), false);
        row.addView(text, Ui.lp(0, Ui.WRAP, 1f));
        TextView arrow = Ui.label(this, "→", 14.5f, Ui.accent(this), true);
        row.addView(arrow, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(row, v -> PrivacyConsent.openUrl(this, url));
        parent.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void confirmClearLocalData() {
        new AlertDialog.Builder(this)
                .setTitle(R.string.about_clear_confirm_title)
                .setMessage(R.string.about_clear_confirm_body)
                .setPositiveButton(R.string.about_clear_confirm_action, (d, which) -> {
                    Accounts.clearAllLocalData(this);
                    PrivacyConsent.revoke(this);
                    Toast.makeText(this, R.string.about_clear_done, Toast.LENGTH_SHORT).show();
                    startActivity(MainActivity.serverList(this));
                    finish();
                })
                .setNegativeButton(android.R.string.cancel, null)
                .show();
    }
}
