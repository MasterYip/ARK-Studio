/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.text.InputType;
import android.widget.EditText;
import android.widget.LinearLayout;

import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

/** Renders the Personal -> Profile & account Linux terminal account linking card. */
final class SettingsTerminalAccountCard {
    private SettingsTerminalAccountCard() {}

    static void render(WorkspaceSettingsActivity a, JSONObject bundle) {
        SettingsContractHelpers.TerminalAccountState st =
                SettingsContractHelpers.parseTerminalAccount(bundle.optJSONObject("env"));
        String pill = null;
        int pillColor = Ui.warn(a);
        int pillFill = Ui.warnSoft(a);
        if (st != null) {
            String kind = st.statusKind();
            if ("linked".equals(kind)) {
                pill = st.account + " · " + a.getString(R.string.setp_env_status_linked);
                pillColor = Ui.ok(a);
                pillFill = Ui.okSoft(a);
            } else if ("pending".equals(kind)) {
                pill = st.account + " · " + a.getString(R.string.setp_env_status_pending);
            } else {
                pill = a.getString(R.string.setp_env_status_none);
            }
        }
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_env_title),
                        a.getString(R.string.setp_env_lead),
                        pill,
                        pillColor,
                        pillFill);
        if (bundle.optBoolean("env_mobile_scope")) {
            SettingsUi.desktopScopeNote(a, card, a.getString(R.string.setp_env_mobile_note));
            return;
        }
        if (bundle.optBoolean("env_local_only")) {
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_env_local_note));
            return;
        }
        if (st == null) {
            SettingsUi.desktopScopeNote(
                    a,
                    card,
                    bundle.optString("env_error", a.getString(R.string.setp_env_mobile_note)));
            return;
        }
        if (!st.supported) {
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_env_unsupported));
            return;
        }
        SettingsUi.factRow(
                a,
                card,
                a.getString(R.string.setp_env_linux_account),
                st.account.isEmpty() ? a.getString(R.string.setp_env_not_selected) : st.account);
        if ("pending".equals(st.statusKind())) {
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_env_pending_hint));
        }
        if (!st.account.isEmpty() && !st.signinAvailable && !st.signinUnavailable.isEmpty()) {
            SettingsUi.infoNote(a, card, st.signinUnavailable);
        }
        if (st.lockedSeconds > 0) {
            int mins = (int) Math.max(1L, (st.lockedSeconds + 59L) / 60L);
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_env_locked, mins));
        }
        if (!st.terminalEnabled) {
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_env_terminal_disabled));
        }
        if (!a.caps.isDeviceReadOnly()) {
            EditText input =
                    Ui.input(
                            a,
                            a.getString(R.string.setp_env_placeholder),
                            InputType.TYPE_CLASS_TEXT);
            input.setSingleLine(true);
            input.setText(st.account);
            card.addView(input);
            LinearLayout actions = Ui.row(a);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_env_link),
                    true,
                    false,
                    () -> {
                        String acct = input.getText().toString().trim();
                        if (!acct.isEmpty()) save(a, acct);
                    });
            if (!st.account.isEmpty()) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_env_unlink),
                        false,
                        true,
                        () -> save(a, ""));
            }
            card.addView(actions);
            SettingsUi.infoNote(a, card, a.getString(R.string.setp_env_password_hint));
        }
    }

    private static void save(WorkspaceSettingsActivity a, String account) {
        a.call(
                () ->
                        a.api.post(
                                "/api/personal/terminal-account",
                                SettingsContractHelpers.buildTerminalAccountBody(account)),
                resp -> {
                    SettingsContractHelpers.TerminalAccountState next =
                            SettingsContractHelpers.parseTerminalAccount(resp);
                    int msg =
                            account.isEmpty()
                                    ? R.string.setp_env_unlinked
                                    : (next != null && "pending".equals(next.statusKind())
                                            ? R.string.setp_env_saved_pending
                                            : R.string.setp_saved);
                    a.toast(a.getString(msg));
                    a.reload();
                });
    }
}
