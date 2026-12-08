/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Intent;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDelegate;

import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

/** Account, web workspaces, notifications, switch server and sign-out. */
final class MorePage extends ShellActivity.Page {
    private View assistantRowDot;

    MorePage(ShellActivity activity) {
        super(activity);
    }

    @Override
    CharSequence title() {
        return a.getString(R.string.nav_more);
    }

    @Override
    void load(boolean user) {
        render();
    }

    private void render() {
        content.removeAllViews();
        AccountSession s = a.session;
        LinearLayout account = Ui.card(a);
        account.addView(Ui.label(a, MainActivity.displayUser(s), 18, Ui.text(a), true));
        account.addView(Ui.small(a, s.serverUrl));
        LinearLayout chips = Ui.row(a);
        chips.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 4));
        chips.addView(Ui.chip(a, a.getString(s.isReadOnly() ? R.string.perm_read_only : R.string.perm_full),
                s.isReadOnly() ? Ui.warn(a) : Ui.ok(a), s.isReadOnly() ? Ui.warnSoft(a) : Ui.okSoft(a)));
        chips.addView(Ui.chip(a, a.getString(AccountSession.SOURCE_PASSWORD.equals(s.source)
                ? R.string.via_password : R.string.via_qr), Ui.muted(a), Ui.codeBg(a)));
        if (!PairingLink.isHttps(s.serverUrl)) {
            boolean lan = PairingLink.isPrivateHost(s.serverUrl);
            chips.addView(Ui.chip(a, a.getString(lan ? R.string.chip_http_lan : R.string.chip_unencrypted),
                    lan ? Ui.muted(a) : Ui.danger(a), lan ? Ui.codeBg(a) : Ui.dangerSoft(a)));
        }
        account.addView(chips);
        account.addView(Ui.small(a, a.getString(R.string.project_line, s.projectName)));
        Ui.clickable(account, v -> AccountSwitcher.show(a));
        content.addView(account);

        content.addView(Ui.heading(a, a.getString(R.string.native_workspaces)));
        addRow(a.getString(R.string.web_map), "",
                v -> WorkspaceMenu.open(a, WebRoutes.MAP));
        addRow(a.getString(R.string.web_editor), "",
                v -> WorkspaceMenu.open(a, WebRoutes.EDITOR));
        addRow(a.getString(R.string.web_ideas), "",
                v -> WorkspaceMenu.open(a, WebRoutes.IDEAS));
        addRow(a.getString(R.string.web_plan), "",
                v -> WorkspaceMenu.open(a, WebRoutes.PLAN));
        addRow(a.getString(R.string.web_output), "",
                v -> WorkspaceMenu.open(a, WebRoutes.OUTPUT));
        addAssistantRow();
        addRow(a.getString(R.string.web_files), "", v -> a.startActivity(WorkspaceFilesActivity.intent(a)));
        addRow(a.getString(R.string.web_settings), "", v -> a.startActivity(WorkspaceSettingsActivity.intent(a, "#/settings")));

        content.addView(Ui.heading(a, a.getString(R.string.notifications)));
        boolean on = Accounts.notificationsEnabled(a) && Notifications.permitted(a);
        addRow(a.getString(R.string.web_settings_notify_title), "",
                v -> a.startActivity(WorkspaceSettingsActivity.intent(a, "#/settings/notifications")));
        addRow(a.getString(R.string.notify_settings), a.getString(on ? R.string.notify_state_on : R.string.notify_state_off),
                v -> a.startActivity(NotifySettingsActivity.intent(a)));
        String pendingUpdate = com.masteryip.arkstudio.update.Updater.pendingVersionLabel(a);
        addRow(a.getString(R.string.update_title),
                pendingUpdate.isEmpty()
                        ? a.getString(R.string.version_short, BuildConfig.VERSION_NAME)
                        : a.getString(R.string.update_badge_new, pendingUpdate),
                v -> a.startActivity(new Intent(a, com.masteryip.arkstudio.update.UpdateActivity.class)));

        content.addView(Ui.heading(a, a.getString(R.string.app_mode_heading)));
        addRow(a.getString(R.string.ui_mode_label),
                UiModeStore.experienceModeLabel(a, UiModeStore.getExperienceMode(a, a.session)),
                v -> UiModeStore.showExperienceModePicker(a));
        addRow(a.getString(R.string.simple_me_appearance),
                currentThemeLabel(),
                v -> AppSettingsActivity.showLocalThemePicker(a));
        addRow(a.getString(R.string.font_size_label),
                UiModeStore.fontSizeLabel(a, UiModeStore.getFontSize(a)),
                v -> UiModeStore.showFontSizePicker(a));
        addRow(a.getString(R.string.web_settings_tab_display), "",
                v -> a.startActivity(WorkspaceSettingsActivity.intent(a, "#/settings/appearance")));

        content.addView(Ui.heading(a, a.getString(R.string.account)));
        LinearLayout buttons = Ui.column(a);
        android.widget.Button switchAccount = Ui.button(a, a.getString(R.string.switch_account), false, false);
        switchAccount.setOnClickListener(v -> AccountSwitcher.show(a));
        buttons.addView(switchAccount, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        android.widget.Button servers = Ui.button(a, a.getString(R.string.switch_server), false, false);
        servers.setOnClickListener(v -> {
            Intent intent = new Intent(a, MainActivity.class).setAction(MainActivity.ACTION_SETUP);
            a.startActivity(intent);
        });
        buttons.addView(servers, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        android.widget.Button out = Ui.button(a, a.getString(R.string.sign_out), false, true);
        out.setOnClickListener(v -> confirmSignOut());
        buttons.addView(out, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        content.addView(buttons);
        TextView version = Ui.small(a, a.getString(R.string.version_line, BuildConfig.VERSION_NAME,
                BuildConfig.VERSION_CODE));
        version.setPadding(0, Ui.dp(a, 16), 0, 0);
        content.addView(version);
        rendered();
    }

    private void addAssistantRow() {
        LinearLayout row = Ui.row(a);
        row.setGravity(android.view.Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 4), Ui.dp(a, 12), Ui.dp(a, 4), Ui.dp(a, 12));
        row.addView(Ui.body(a, a.getString(R.string.web_assistant)), Ui.lp(0, Ui.WRAP, 1));
        View dot = Ui.unreadDot(a, Ui.semUnreadSolid(a), false);
        row.addView(dot, Ui.margins(a, Ui.dp(a, 8), Ui.dp(a, 8), 0, 0, 6, 0));
        assistantRowDot = dot;
        syncAssistantDot(BadgeStore.get().assistant());
        row.addView(Ui.label(a, "  ›", 20, Ui.faint(a), false));
        Ui.clickable(row, v -> a.startActivity(new Intent(a, AssistantActivity.class)));
        content.addView(row);
        content.addView(Ui.divider(a));
    }

    void syncAssistantDot(UnreadBadges.AssistantBadge badge) {
        if (assistantRowDot == null) return;
        if (badge == null || !badge.hasDot()) {
            assistantRowDot.setVisibility(View.GONE);
            return;
        }
        android.graphics.drawable.GradientDrawable bg = new android.graphics.drawable.GradientDrawable();
        bg.setShape(android.graphics.drawable.GradientDrawable.OVAL);
        bg.setColor(badge.isError() ? Ui.semErrorSolid(a) : Ui.semUnreadSolid(a));
        assistantRowDot.setBackground(bg);
        assistantRowDot.setContentDescription(a.getString(
                badge.isError() ? R.string.assistant_badge_error : R.string.assistant_badge_unread));
        assistantRowDot.setVisibility(View.VISIBLE);
    }

    private void addRow(String label, String value, View.OnClickListener open) {
        LinearLayout row = Ui.row(a);
        row.setPadding(Ui.dp(a, 4), Ui.dp(a, 12), Ui.dp(a, 4), Ui.dp(a, 12));
        row.addView(Ui.body(a, label), Ui.lp(0, Ui.WRAP, 1));
        row.addView(Ui.small(a, value));
        row.addView(Ui.label(a, "  ›", 20, Ui.faint(a), false));
        Ui.clickable(row, open);
        content.addView(row);
        content.addView(Ui.divider(a));
    }

    private String currentThemeLabel() {
        int mode = ThemeGuard.savedNightMode(a);
        if (mode == AppCompatDelegate.MODE_NIGHT_NO) return a.getString(R.string.prefs_light);
        if (mode == AppCompatDelegate.MODE_NIGHT_YES) return a.getString(R.string.prefs_dark);
        return a.getString(R.string.prefs_system);
    }

    static void chooseUiMode(BaseActivity a) {
        UiModeStore.showExperienceModePicker(a);
    }

    static void chooseAppMode(BaseActivity a, Runnable refresh) {
        UiModeStore.showExperienceModePicker(a);
    }

    private void confirmSignOut() {
        new ArkDialogs.Platform(a)
                .setTitle(R.string.sign_out)
                .setMessage(a.getString(R.string.sign_out_confirm, a.session.serverUrl))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.sign_out, (d, w) -> signOut())
                .show();
    }

    /** Revokes this device token on the server, then forgets only this account locally. */
    private void signOut() {
        AccountSwitcher.revokeAndRemoveAccount(a, a.session);
    }
}
