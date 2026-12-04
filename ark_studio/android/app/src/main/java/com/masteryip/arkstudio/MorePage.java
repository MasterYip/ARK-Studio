package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Intent;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.model.WebRoutes;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

/** Account, web workspaces, notifications, switch server and sign-out. */
final class MorePage extends ShellActivity.Page {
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
        addRow(a.getString(R.string.web_assistant), "", v -> a.startActivity(new Intent(a, AssistantActivity.class)));
        addRow(a.getString(R.string.web_files), "", v -> a.startActivity(WorkspaceFilesActivity.intent(a)));
        addRow(a.getString(R.string.web_settings), "", v -> a.startActivity(WorkspaceSettingsActivity.intent(a, "#/settings")));

        content.addView(Ui.heading(a, a.getString(R.string.notifications)));
        boolean on = Accounts.notificationsEnabled(a) && Notifications.permitted(a);
        addRow(a.getString(R.string.notify_settings), a.getString(on ? R.string.notify_state_on : R.string.notify_state_off),
                v -> a.startActivity(NotifySettingsActivity.intent(a)));
        addRow(a.getString(R.string.update_title), a.getString(R.string.version_short, BuildConfig.VERSION_NAME),
                v -> a.startActivity(new Intent(a, com.masteryip.arkstudio.update.UpdateActivity.class)));

        content.addView(Ui.heading(a, a.getString(R.string.app_mode_heading)));
        addRow(a.getString(R.string.ui_mode_label),
                UiModeStore.isSimpleMode(a, a.session)
                        ? a.getString(R.string.ui_mode_simple)
                        : a.getString(R.string.ui_mode_full),
                v -> chooseUiMode(a));
        addRow(a.getString(R.string.app_mode_label),
                Accounts.MODE_NATIVE.equals(Accounts.appMode(a))
                        ? a.getString(R.string.app_mode_native)
                        : a.getString(R.string.app_mode_web),
                v -> chooseAppMode(a,this::render));

        content.addView(Ui.heading(a, a.getString(R.string.account)));
        LinearLayout buttons = Ui.column(a);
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

    static void chooseUiMode(BaseActivity a) {
        String[] labels = {a.getString(R.string.ui_mode_simple), a.getString(R.string.ui_mode_full)};
        int checked = UiModeStore.isSimpleMode(a, a.session) ? 0 : 1;
        new ArkDialogs.Platform(a)
                .setTitle(R.string.ui_mode_label)
                .setSingleChoiceItems(labels, checked, (dialog, which) -> {
                    dialog.dismiss();
                    UiModeStore.applyModeChange(a, which == 0);
                })
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    static void chooseAppMode(BaseActivity a, Runnable refresh) {
        String[] labels = {a.getString(R.string.app_mode_web), a.getString(R.string.app_mode_native)};
        int checked = Accounts.MODE_NATIVE.equals(Accounts.appMode(a)) ? 1 : 0;
        new ArkDialogs.Platform(a)
                .setTitle(R.string.app_mode_label)
                .setSingleChoiceItems(labels, checked, (dialog, which) -> {
                    String mode = which == 1 ? Accounts.MODE_NATIVE : Accounts.MODE_WEB;
                    Accounts.setAppMode(a, mode);
                    dialog.dismiss();
                    if (Accounts.MODE_WEB.equals(mode)) {
                        a.startActivity(WebActivity.intent(a, WebRoutes.HOME));
                        a.finish();
                    } else {
                        refresh.run();
                    }
                })
                .setNegativeButton(R.string.cancel, null)
                .show();
    }

    private void confirmSignOut() {
        new ArkDialogs.Platform(a)
                .setTitle(R.string.sign_out)
                .setMessage(a.getString(R.string.sign_out_confirm, a.session.serverUrl))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.sign_out, (d, w) -> signOut())
                .show();
    }

    /** Revokes this device token on the server, then forgets it locally. */
    private void signOut() {
        AccountSession s = a.session;
        Async.run(a, () -> Accounts.client(s).withTimeouts(5000, 8000).delete("/api/mobile/session"),
                ok -> {
                    Accounts.forget(a, s.serverUrl);
                    a.toServers(a.getString(R.string.signed_out));
                },
                error -> {
                    Accounts.forget(a, s.serverUrl);
                    a.toServers(a.getString(error.isUnreachable() ? R.string.signed_out_offline : R.string.signed_out));
                });
    }
}
