/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.content.SharedPreferences;
import android.provider.Settings;
import android.text.InputType;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import java.io.File;

/** This device (App, Device & Cache / Browser) and About ARK Studio sections. */
final class SettingsDeviceSections {
    private static final String WEBSITE = "https://masteryip.github.io/ark-studio-site/";
    private static final String GITHUB = "https://github.com/MasterYip/ARK-Studio";

    private final WorkspaceSettingsActivity a;

    SettingsDeviceSections(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    // ------------------------------------------------------------- App (This device)

    void renderApp() {
        int expMode = UiModeStore.getExperienceMode(a, a.session);
        LinearLayout modeCard =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.prefs_device),
                        a.getString(R.string.setp_tab_app_hint));
        SettingsUi.selectRow(
                a,
                modeCard,
                a.getString(R.string.ui_mode_label),
                UiModeStore.experienceModeLabel(a, expMode),
                true,
                () -> UiModeStore.showExperienceModePicker(a));
        modeCard.addView(Ui.divider(a));
        SettingsUi.factRow(a, modeCard, a.getString(R.string.account), a.session.user);
        SettingsUi.factRow(a, modeCard, a.getString(R.string.setp_account_server), a.session.serverUrl);
        SettingsUi.factRow(
                a,
                modeCard,
                a.getString(R.string.prefs_project),
                a.session.projectName
                        + " · "
                        + a.getString(
                                a.session.isReadOnly()
                                        ? R.string.perm_read_only
                                        : R.string.perm_full));
        SettingsUi.factRow(
                a,
                modeCard,
                a.getString(R.string.setp_mobile_auth_source),
                a.getString(
                        AccountSession.SOURCE_PASSWORD.equals(a.session.source)
                                ? R.string.via_password
                                : R.string.via_qr));

        LinearLayout links = Ui.card(a);
        a.content.addView(links);
        a.settingsLink(
                links,
                R.drawable.ic_web_smartphone,
                a.getString(R.string.prefs_mobile_panel),
                a.session.user,
                () -> a.startActivity(ShellActivity.intent(a, ShellActivity.TAB_MORE)));
        a.settingsLink(
                links,
                R.drawable.ic_web_inbox,
                a.getString(R.string.notify_settings),
                a.getString(
                        Accounts.notificationsEnabled(a) && Notifications.permitted(a)
                                ? R.string.notify_state_on
                                : R.string.notify_state_off),
                () -> a.startActivity(NotifySettingsActivity.intent(a)));
        a.settingsLink(
                links,
                R.drawable.ic_web_sun,
                a.getString(R.string.prefs_display),
                a.getString(R.string.web_settings_tab_display_hint),
                () -> a.show("display"));
        a.settingsLink(
                links,
                R.drawable.ic_web_settings,
                a.getString(R.string.setp_tab_browser),
                a.getString(R.string.setp_tab_browser_hint),
                () -> a.show("browser"));
        a.settingsLink(
                links,
                R.drawable.ic_web_download,
                a.getString(R.string.update_title),
                a.getString(R.string.version_short, BuildConfig.VERSION_NAME),
                () ->
                        a.startActivity(
                                new Intent(
                                        a, com.masteryip.arkstudio.update.UpdateActivity.class)));

        LinearLayout accountActions = Ui.row(a);
        accountActions.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 6));
        SettingsUi.actionButton(
                a,
                accountActions,
                a.getString(R.string.switch_server),
                false,
                false,
                () ->
                        a.startActivity(
                                new Intent(a, MainActivity.class)
                                        .setAction(MainActivity.ACTION_SETUP)));
        SettingsUi.actionButton(
                a,
                accountActions,
                a.getString(R.string.sign_out),
                false,
                true,
                () -> new SettingsPersonalSections(a).confirmSignOut());
        a.content.addView(accountActions);
    }

    // ------------------------------------------------------------- Browser / Device & Cache (notifyPermission, cache, remote)

    void renderBrowser() {
        // 1. Device Notification permission
        boolean enabled = Accounts.notificationsEnabled(a) && Notifications.permitted(a);
        LinearLayout notifyCard =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_browser_notify_title),
                        null,
                        a.getString(enabled ? R.string.notify_state_on : R.string.notify_state_off),
                        enabled ? Ui.ok(a) : Ui.warn(a),
                        enabled ? Ui.okSoft(a) : Ui.warnSoft(a));
        LinearLayout notifyActions = Ui.row(a);
        SettingsUi.actionButton(
                a,
                notifyActions,
                a.getString(R.string.notify_settings),
                true,
                false,
                () -> a.startActivity(NotifySettingsActivity.intent(a)));
        SettingsUi.actionButton(
                a,
                notifyActions,
                a.getString(R.string.setp_browser_notify_system),
                false,
                false,
                () -> {
                    Intent i =
                            new Intent(Settings.ACTION_APP_NOTIFICATION_SETTINGS)
                                    .putExtra(Settings.EXTRA_APP_PACKAGE, a.getPackageName());
                    try {
                        a.startActivity(i);
                    } catch (Exception ignored) {
                    }
                });
        notifyCard.addView(notifyActions);

        // 2. Local Cache
        long cacheBytes = dirSize(a.getCacheDir()) + dirSize(a.getCodeCacheDir());
        LinearLayout cacheCard =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_browser_cache_title),
                        a.getString(R.string.setp_browser_cache_lead));
        TextView sizeLine =
                Ui.label(
                        a,
                        a.getString(
                                R.string.setp_browser_cache_size,
                                SettingsUi.formatBytes(cacheBytes)),
                        14,
                        Ui.text(a),
                        true);
        sizeLine.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 6));
        cacheCard.addView(sizeLine);
        SettingsUi.actionButton(
                a,
                cacheCard,
                a.getString(R.string.setp_browser_cache_clear),
                false,
                true,
                () -> {
                    ArkClient.clearReadCache();
                    deleteChildren(a.getCacheDir());
                    long after = dirSize(a.getCacheDir()) + dirSize(a.getCodeCacheDir());
                    sizeLine.setText(
                            a.getString(
                                    R.string.setp_browser_cache_size,
                                    SettingsUi.formatBytes(after)));
                    a.toast(a.getString(R.string.setp_browser_cache_cleared));
                });

        // 3. Remote connection & SSH helper
        LinearLayout remoteCard =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_browser_remote_title),
                        a.getString(R.string.setp_browser_remote_lead));
        SettingsUi.factRow(a, remoteCard, a.getString(R.string.setp_account_server), a.session.serverUrl);
        TextView testResult = Ui.small(a, "");
        remoteCard.addView(testResult);
        SettingsUi.actionButton(
                a,
                remoteCard,
                a.getString(R.string.setp_browser_test_conn),
                true,
                false,
                () -> {
                    long start = System.currentTimeMillis();
                    Async.run(
                            a,
                            () -> a.api.getFresh("/api/health"),
                            data -> {
                                long ms = Math.max(1L, System.currentTimeMillis() - start);
                                String ver = data.optString("version", "ok");
                                String msg = a.getString(R.string.setp_browser_conn_ok, ms, ver);
                                testResult.setText(msg);
                                a.toast(msg);
                            },
                            err -> {
                                testResult.setText(err.getMessage());
                                a.toastError(err);
                            });
                });

        remoteCard.addView(Ui.divider(a));
        SharedPreferences sshPrefs = a.getSharedPreferences("remote_ssh", 0);
        remoteCard.addView(Ui.small(a, a.getString(R.string.setp_browser_ssh_host)));
        EditText hostIn = Ui.input(a, "ssh.example.com", InputType.TYPE_CLASS_TEXT);
        hostIn.setText(sshPrefs.getString("host", ""));
        remoteCard.addView(hostIn);

        remoteCard.addView(Ui.small(a, a.getString(R.string.setp_browser_ssh_user)));
        EditText userIn = Ui.input(a, "ubuntu", InputType.TYPE_CLASS_TEXT);
        userIn.setText(sshPrefs.getString("user", ""));
        remoteCard.addView(userIn);

        remoteCard.addView(Ui.small(a, a.getString(R.string.setp_browser_ssh_port)));
        EditText sshPortIn = Ui.input(a, "22", InputType.TYPE_CLASS_NUMBER);
        sshPortIn.setText(sshPrefs.getString("ssh_port", "22"));
        remoteCard.addView(sshPortIn);

        remoteCard.addView(Ui.small(a, a.getString(R.string.setp_browser_local_port)));
        EditText localPortIn = Ui.input(a, "8890", InputType.TYPE_CLASS_NUMBER);
        localPortIn.setText(sshPrefs.getString("local_port", "8890"));
        remoteCard.addView(localPortIn);

        LinearLayout sshActions = Ui.row(a);
        SettingsUi.actionButton(
                a,
                sshActions,
                a.getString(R.string.prefs_save),
                false,
                false,
                () -> {
                    sshPrefs.edit()
                            .putString("host", hostIn.getText().toString().trim())
                            .putString("user", userIn.getText().toString().trim())
                            .putString("ssh_port", sshPortIn.getText().toString().trim())
                            .putString("local_port", localPortIn.getText().toString().trim())
                            .apply();
                    a.toast(a.getString(R.string.setp_saved));
                });
        SettingsUi.actionButton(
                a,
                sshActions,
                a.getString(R.string.setp_browser_copy_ssh),
                false,
                false,
                () -> {
                    String host = hostIn.getText().toString().trim();
                    if (host.isEmpty()) host = "<server>";
                    String user = userIn.getText().toString().trim();
                    String sPort = sshPortIn.getText().toString().trim();
                    if (sPort.isEmpty()) sPort = "22";
                    String lPort = localPortIn.getText().toString().trim();
                    if (lPort.isEmpty()) lPort = "8890";
                    String target = user.isEmpty() ? host : user + "@" + host;
                    String cmd =
                            "ssh -N -p " + sPort + " -L " + lPort + ":127.0.0.1:8890 " + target;
                    SettingsUi.copyToClipboard(a, "ARK SSH Tunnel", cmd);
                });
        remoteCard.addView(sshActions);
    }

    // ------------------------------------------------------------- About ARK Studio

    void renderAbout() {
        LinearLayout brandCard =
                SettingsUi.sectionCard(
                        a,
                        "ARK Studio",
                        a.getString(R.string.setp_about_desc),
                        "v" + BuildConfig.VERSION_NAME,
                        Ui.accent(a),
                        Ui.accentSoft(a));
        SettingsUi.factRow(
                a,
                brandCard,
                a.getString(R.string.prefs_about),
                a.getString(
                        R.string.version_line, BuildConfig.VERSION_NAME, BuildConfig.VERSION_CODE));
        SettingsUi.factRow(a, brandCard, a.getString(R.string.setp_about_author), "MasterYip");
        SettingsUi.factRow(a, brandCard, a.getString(R.string.setp_about_license), "AGPL-3.0");
        SettingsUi.factRow(
                a, brandCard, a.getString(R.string.setp_about_website), "masteryip.github.io/ark-studio-site");
        SettingsUi.actionButton(
                a,
                brandCard,
                a.getString(R.string.update_title),
                true,
                false,
                () ->
                        a.startActivity(
                                new Intent(
                                        a, com.masteryip.arkstudio.update.UpdateActivity.class)));

        LinearLayout linksCard =
                SettingsUi.sectionCard(a, a.getString(R.string.setp_about_links), null);
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.setp_about_website),
                WEBSITE,
                true,
                () -> SettingsUi.openExternalUrl(a, WEBSITE));
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.setp_about_repo),
                GITHUB,
                true,
                () -> SettingsUi.openExternalUrl(a, GITHUB));
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.setp_about_release),
                GITHUB + "/releases/latest",
                true,
                () -> SettingsUi.openExternalUrl(a, GITHUB + "/releases/latest"));
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.setp_about_docs),
                GITHUB + "/blob/main/docs/README.md",
                true,
                () -> SettingsUi.openExternalUrl(a, GITHUB + "/blob/main/docs/README.md"));
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.setp_about_issues),
                GITHUB + "/issues",
                true,
                () -> SettingsUi.openExternalUrl(a, GITHUB + "/issues"));
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.about_privacy_policy),
                BuildConfig.PRIVACY_POLICY_URL,
                true,
                () -> SettingsUi.openExternalUrl(a, BuildConfig.PRIVACY_POLICY_URL));
        SettingsUi.selectRow(
                a,
                linksCard,
                a.getString(R.string.about_terms_of_service),
                BuildConfig.TERMS_URL,
                true,
                () -> SettingsUi.openExternalUrl(a, BuildConfig.TERMS_URL));
        if (BuildConfig.ICP_FILING_NUMBER != null && !BuildConfig.ICP_FILING_NUMBER.trim().isEmpty()) {
            String icp = BuildConfig.ICP_FILING_NUMBER.trim();
            SettingsUi.selectRow(
                    a,
                    linksCard,
                    a.getString(R.string.about_icp_filing),
                    icp,
                    true,
                    () -> SettingsUi.openExternalUrl(a, "https://beian.miit.gov.cn/"));
        }

        LinearLayout affilCard =
                SettingsUi.sectionCard(a, a.getString(R.string.setp_about_affiliations), null);
        SettingsUi.selectRow(
                a,
                affilCard,
                "RoboParty",
                "lab.roboparty.com",
                true,
                () -> SettingsUi.openExternalUrl(a, "https://lab.roboparty.com/"));
        SettingsUi.selectRow(
                a,
                affilCard,
                "Harbin Institute of Technology (HIT)",
                "hit.edu.cn",
                true,
                () -> SettingsUi.openExternalUrl(a, "https://www.hit.edu.cn/"));
        SettingsUi.selectRow(
                a,
                affilCard,
                "Shanghai Innovation Institute (SII)",
                "sii.edu.cn",
                true,
                () -> SettingsUi.openExternalUrl(a, "https://www.sii.edu.cn/"));
        affilCard.addView(Ui.small(a, "SFTR"));
    }

    private static long dirSize(File dir) {
        if (dir == null || !dir.exists()) return 0L;
        if (dir.isFile()) return dir.length();
        long sum = 0L;
        File[] children = dir.listFiles();
        if (children != null) {
            for (File f : children) sum += dirSize(f);
        }
        return sum;
    }

    private static void deleteChildren(File dir) {
        if (dir == null || !dir.isDirectory()) return;
        File[] children = dir.listFiles();
        if (children == null) return;
        for (File f : children) deleteRecursive(f);
    }

    private static void deleteRecursive(File f) {
        if (f == null || !f.exists()) return;
        if (f.isDirectory()) {
            File[] children = f.listFiles();
            if (children != null) {
                for (File c : children) deleteRecursive(c);
            }
        }
        //noinspection ResultOfMethodCallIgnored
        f.delete();
    }
}
