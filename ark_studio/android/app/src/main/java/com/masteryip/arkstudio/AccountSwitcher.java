/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.net.Uri;
import android.text.InputType;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.data.PairingLink;
import com.masteryip.arkstudio.data.ServerUrl;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.Notifications;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.List;
import java.util.Locale;

/**
 * Multi-account switcher bottom sheet shared by Simple Mode ({@link SimpleMePage}) and Full Mode
 * ({@link MorePage}). Supports instant switching across multiple accounts on the same ARK server
 * or across different servers, adding another account by password or QR/setup, and removing
 * individual saved accounts without signing out the rest.
 */
final class AccountSwitcher {
    private AccountSwitcher() {}

    static void show(BaseActivity a) {
        if (a == null || a.isFinishing() || a.isDestroyed()) return;
        AppCompatDialog dialog = new AppCompatDialog(a);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout sheet = Ui.column(a);
        sheet.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 18));
        sheet.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 16), Ui.dp(a, 18));

        // Drag handle
        View handle = new View(a);
        handle.setBackground(Ui.rounded(Ui.border(a), 0, a, 999));
        LinearLayout.LayoutParams hLp = Ui.lp(Ui.dp(a, 36), Ui.dp(a, 4));
        hLp.gravity = Gravity.CENTER_HORIZONTAL;
        hLp.bottomMargin = Ui.dp(a, 12);
        sheet.addView(handle, hLp);

        // Header
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(Ui.label(a, a.getString(R.string.account_switcher_title), 17f,
                ZhihuReviewCardView.zhihuTitle(a), true), Ui.lp(0, Ui.WRAP, 1f));
        List<AccountSession> saved = Accounts.allAccounts(a);
        if (saved.size() > 1) {
            TextView countPill = Ui.oneLine(Ui.mediumLabel(a,
                    a.getString(R.string.account_switcher_count, saved.size()),
                    11.5f, ZhihuReviewCardView.zhihuBlue(a)));
            countPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
            countPill.setPadding(Ui.dp(a, 8), Ui.dp(a, 2.5f), Ui.dp(a, 8), Ui.dp(a, 2.5f));
            header.addView(countPill, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
        sheet.addView(header, Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 4));

        sheet.addView(Ui.label(a, a.getString(R.string.account_switcher_long_press_hint),
                11.5f, ZhihuReviewCardView.zhihuMuted(a), false),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 2, 0, 2, 10));

        // Account list
        ScrollView listScroll = new ScrollView(a);
        listScroll.setVerticalScrollBarEnabled(false);
        LinearLayout listBox = Ui.column(a);
        AccountSession active = a.session != null ? a.session : Accounts.active(a);

        for (int i = 0; i < saved.size(); i++) {
            final AccountSession entry = saved.get(i);
            final boolean isCurrent = sameAccount(active, entry);
            if (i > 0) listBox.addView(Ui.divider(a));
            listBox.addView(buildAccountRow(a, dialog, entry, isCurrent), Ui.lp(Ui.MATCH, Ui.WRAP));
        }
        listScroll.addView(listBox, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        int maxListH = Ui.dp(a, 270);
        sheet.addView(listScroll, saved.size() > 4
                ? Ui.lp(Ui.MATCH, maxListH)
                : Ui.lp(Ui.MATCH, Ui.WRAP));

        sheet.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, 1, 0, 10, 0, 10));

        // Action 1: Sign in to another account by password
        Button addPwd = Ui.button(a, a.getString(R.string.account_switcher_add_password), true, false);
        addPwd.setOnClickListener(v -> {
            dialog.dismiss();
            String defaultServer = active == null ? "" : active.serverUrl;
            showPasswordAddDialog(a, defaultServer, null);
        });
        sheet.addView(addPwd, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Action 2: Add via QR / Server setup screen
        Button addQr = Ui.button(a, a.getString(R.string.account_switcher_add_qr), false, false);
        addQr.setOnClickListener(v -> {
            dialog.dismiss();
            a.startActivity(new Intent(a, MainActivity.class).setAction(MainActivity.ACTION_SETUP));
        });
        sheet.addView(addQr, Ui.lp(Ui.MATCH, Ui.WRAP));

        dialog.setContentView(sheet);
        Window w = dialog.getWindow();
        if (w != null) {
            w.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            w.setGravity(Gravity.BOTTOM);
            w.setLayout(WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.WRAP_CONTENT);
        }
        dialog.show();
    }

    private static View buildAccountRow(
            BaseActivity a, AppCompatDialog dialog, AccountSession entry, boolean isCurrent) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setPadding(Ui.dp(a, 6), Ui.dp(a, 11), Ui.dp(a, 6), Ui.dp(a, 11));
        row.setMinimumHeight(Ui.dp(a, 56));

        String display = MainActivity.displayUser(entry);
        row.addView(ZhihuReviewCardView.monogramAvatar(a, display, 36),
                Ui.margins(a, Ui.dp(a, 36), Ui.dp(a, 36), 0, 0, 11, 0));

        LinearLayout info = Ui.column(a);
        LinearLayout titleLine = Ui.row(a);
        titleLine.setGravity(Gravity.CENTER_VERTICAL);
        TextView nameTv = Ui.oneLine(Ui.label(a, display, 15f,
                ZhihuReviewCardView.zhihuTitle(a), true));
        nameTv.setEllipsize(TextUtils.TruncateAt.END);
        titleLine.addView(nameTv, Ui.lp(0, Ui.WRAP, 1f));

        if (isCurrent) {
            TextView curPill = Ui.oneLine(Ui.mediumLabel(a,
                    a.getString(R.string.account_switcher_current),
                    10.5f, ZhihuReviewCardView.zhihuBlue(a)));
            curPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuBlueSoft(a), 0, a, 999));
            curPill.setPadding(Ui.dp(a, 7), Ui.dp(a, 2), Ui.dp(a, 7), Ui.dp(a, 2));
            titleLine.addView(curPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        } else {
            TextView permPill = Ui.oneLine(Ui.mediumLabel(a,
                    a.getString(entry.isReadOnly() ? R.string.perm_read_only : R.string.perm_full),
                    10.5f, entry.isReadOnly() ? Ui.warn(a) : Ui.ok(a)));
            permPill.setBackground(Ui.rounded(
                    entry.isReadOnly() ? Ui.warnSoft(a) : Ui.okSoft(a), 0, a, 999));
            permPill.setPadding(Ui.dp(a, 6), Ui.dp(a, 1.5f), Ui.dp(a, 6), Ui.dp(a, 1.5f));
            titleLine.addView(permPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        info.addView(titleLine, Ui.lp(Ui.MATCH, Ui.WRAP));

        StringBuilder sub = new StringBuilder();
        String host = compactHost(entry.serverUrl);
        if (!host.isEmpty()) sub.append(host);
        if (!entry.projectName.isEmpty()) {
            if (sub.length() > 0) sub.append(" · ");
            sub.append("#").append(entry.projectName);
        }
        if (sub.length() > 0) {
            TextView subTv = Ui.oneLine(Ui.label(a, sub.toString(), 12f,
                    ZhihuReviewCardView.zhihuMuted(a), false));
            subTv.setEllipsize(TextUtils.TruncateAt.END);
            info.addView(subTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        }
        row.addView(info, Ui.lp(0, Ui.WRAP, 1f));

        if (isCurrent) {
            row.addView(Ui.label(a, "✓", 16f, ZhihuReviewCardView.zhihuBlue(a), true),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        } else {
            row.addView(Ui.label(a, "›", 18f, Ui.faint(a), false),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
        }

        Ui.clickable(row, v -> {
            if (isCurrent) {
                dialog.dismiss();
                return;
            }
            dialog.dismiss();
            switchTo(a, entry);
        });
        ActionSheet.bindLongPress(row, () -> confirmRemoveAccount(a, dialog, entry));
        return row;
    }

    private static void switchTo(BaseActivity a, AccountSession target) {
        try {
            AccountSession activated = Accounts.switchAccount(a, target.serverUrl, target.user);
            if (activated == null) {
                a.toast(a.getString(R.string.not_signed_in));
                return;
            }
            BadgeStore.get().invalidate();
            SimpleFeedCache.invalidate();
            Notifications.sync(a);
            Toast.makeText(a, a.getString(R.string.account_switcher_switched,
                    MainActivity.displayUser(activated)), Toast.LENGTH_SHORT).show();
            relaunchForActiveAccount(a, activated);
        } catch (Exception failed) {
            a.toast(a.getString(R.string.secure_store_failed, failed.getMessage()));
        }
    }

    private static void confirmRemoveAccount(
            BaseActivity a, AppCompatDialog switcherDialog, AccountSession entry) {
        String display = MainActivity.displayUser(entry);
        String host = compactHost(entry.serverUrl);
        new ArkDialogs.Platform(a)
                .setTitle(R.string.account_switcher_remove_title)
                .setMessage(a.getString(R.string.account_switcher_remove_confirm, display, host))
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.sign_out, (d, w) -> {
                    switcherDialog.dismiss();
                    revokeAndRemoveAccount(a, entry);
                })
                .show();
    }

    static void revokeAndRemoveAccount(BaseActivity a, AccountSession target) {
        boolean wasActive = sameAccount(a.session, target);
        String display = MainActivity.displayUser(target);
        Runnable finishLocal = () -> {
            AccountSession next = Accounts.forgetAccount(a, target.serverUrl, target.user);
            BadgeStore.get().invalidate();
            SimpleFeedCache.invalidate();
            if (wasActive) {
                if (next != null) {
                    Notifications.sync(a);
                    Toast.makeText(a, a.getString(R.string.account_switcher_switched,
                            MainActivity.displayUser(next)), Toast.LENGTH_SHORT).show();
                    relaunchForActiveAccount(a, next);
                } else {
                    a.toServers(a.getString(R.string.signed_out));
                }
            } else {
                a.toast(a.getString(R.string.account_switcher_removed, display));
            }
        };
        Async.run(a,
                () -> Accounts.client(target).withTimeouts(5000, 8000).delete("/api/mobile/session"),
                ok -> finishLocal.run(),
                err -> finishLocal.run());
    }

    private static void showPasswordAddDialog(BaseActivity a, String prefillServer, String errorText) {
        LinearLayout form = Ui.column(a);
        form.setPadding(Ui.dp(a, 20), Ui.dp(a, 10), Ui.dp(a, 20), 0);

        if (errorText != null && !errorText.isEmpty()) {
            TextView err = Ui.label(a, errorText, 12.5f, Ui.danger(a), false);
            err.setPadding(0, 0, 0, Ui.dp(a, 8));
            form.addView(err);
        }

        EditText serverInput = Ui.input(a, a.getString(R.string.url_hint),
                InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_URI);
        serverInput.setSingleLine();
        if (prefillServer != null) serverInput.setText(prefillServer);
        form.addView(serverInput, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        EditText userInput = Ui.input(a, a.getString(R.string.username),
                InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_NO_SUGGESTIONS);
        userInput.setSingleLine();
        form.addView(userInput, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        EditText passInput = Ui.input(a, a.getString(R.string.password),
                InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_VARIATION_PASSWORD);
        passInput.setSingleLine();
        form.addView(passInput, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        CheckBox readOnlyBox = new CheckBox(a);
        readOnlyBox.setText(R.string.read_only_device);
        readOnlyBox.setTextColor(Ui.text(a));
        form.addView(readOnlyBox);

        AlertDialog dialog = new ArkDialogs.Platform(a)
                .setTitle(R.string.account_switcher_add_password)
                .setView(form)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.sign_in, null)
                .create();
        dialog.setOnShowListener(d -> dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> {
            String rawServer = serverInput.getText().toString().trim();
            String normalized = ServerUrl.normalize(rawServer);
            if (normalized == null) {
                serverInput.setError(a.getString(R.string.invalid_url));
                return;
            }
            String secret = passInput.getText().toString();
            String username = userInput.getText().toString().trim();
            if (secret.isEmpty()) {
                passInput.setError(a.getString(R.string.required));
                return;
            }
            passInput.setText("");
            dialog.dismiss();
            String finalBase = ArkClient.normalizeBase(normalized);
            Runnable go = () -> performPasswordLogin(a, finalBase, username, secret, readOnlyBox.isChecked());
            if (PairingLink.isInsecurePublic(finalBase)) {
                new ArkDialogs.Platform(a)
                        .setTitle(R.string.cleartext_title)
                        .setMessage(a.getString(R.string.cleartext_message, ServerUrl.displayHost(finalBase)))
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.cleartext_continue, (cd, cw) -> go.run())
                        .show();
            } else {
                go.run();
            }
        }));
        dialog.show();
    }

    private static void performPasswordLogin(
            BaseActivity a, String base, String username, String password, boolean readOnly) {
        Toast.makeText(a, R.string.signing_in, Toast.LENGTH_SHORT).show();
        Async.run(a,
                () -> ArkClient.login(base, username, password, readOnly, Accounts.deviceName()),
                response -> {
                    AccountSession session = AccountSession.fromLogin(
                            base, response, AccountSession.SOURCE_PASSWORD, System.currentTimeMillis());
                    if (!session.isValid()) {
                        Toast.makeText(a, R.string.sign_in_bad_response, Toast.LENGTH_LONG).show();
                        return;
                    }
                    try {
                        Accounts.signIn(a, session, "");
                    } catch (Exception failed) {
                        Toast.makeText(a, a.getString(R.string.secure_store_failed, failed.getMessage()),
                                Toast.LENGTH_LONG).show();
                        return;
                    }
                    BadgeStore.get().invalidate();
                    SimpleFeedCache.invalidate();
                    Notifications.sync(a);
                    Toast.makeText(a, a.getString(R.string.signed_in_toast,
                            MainActivity.displayUser(session),
                            a.getString(session.isReadOnly() ? R.string.perm_read_only : R.string.perm_full)),
                            Toast.LENGTH_SHORT).show();
                    relaunchForActiveAccount(a, session);
                },
                error -> showPasswordAddDialog(a, base, signInErrorText(a, error)));
    }

    private static String signInErrorText(BaseActivity a, ApiException error) {
        if (error == null) return a.getString(R.string.sign_in_unreachable);
        if (error.isUnreachable()) return a.getString(R.string.sign_in_unreachable);
        switch (error.getCode()) {
            case "AUTH_INVALID": return a.getString(R.string.sign_in_invalid);
            case "AUTH_RATE_LIMITED": return a.getString(R.string.sign_in_rate_limited,
                    Math.max(1, error.getRetryAfter()));
            case "AUTH_NOT_CONFIGURED": return a.getString(R.string.sign_in_no_accounts);
            case "HTTP_404": return a.getString(R.string.sign_in_old_server);
            default: return error.getMessage();
        }
    }

    static void relaunchForActiveAccount(BaseActivity a, AccountSession session) {
        Intent dest;
        if (Accounts.MODE_WEB.equals(Accounts.appMode(a))) {
            dest = WebActivity.intent(a, com.masteryip.arkstudio.model.WebRoutes.HOME);
        } else {
            dest = ShellActivity.intent(a, ShellActivity.TAB_HOME);
        }
        dest.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        a.startActivity(dest);
        a.overridePendingTransition(0, 0);
        a.finish();
    }

    static boolean sameAccount(AccountSession a, AccountSession b) {
        if (a == null || b == null) return false;
        String ua = a.user == null ? "" : a.user.trim().toLowerCase(Locale.ROOT);
        String ub = b.user == null ? "" : b.user.trim().toLowerCase(Locale.ROOT);
        return ServerUrl.sameServer(a.serverUrl, b.serverUrl) && ua.equals(ub);
    }

    private static String compactHost(String url) {
        if (url == null || url.trim().isEmpty()) return "";
        try {
            Uri u = Uri.parse(url.trim());
            String auth = u.getAuthority();
            if (auth != null && !auth.isEmpty()) return auth;
        } catch (Exception ignored) {}
        return url.trim();
    }
}
