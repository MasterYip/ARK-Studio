/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.content.Intent;
import android.net.Uri;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.ui.Ui;

import java.util.Locale;
import java.util.function.Consumer;

/** Shared visual building blocks for native Settings sections. */
final class SettingsUi {
    private SettingsUi() {}

    static LinearLayout sectionCard(WorkspaceSettingsActivity a, String title, String lead) {
        return sectionCard(a, title, lead, null, 0, 0);
    }

    static LinearLayout sectionCard(
            WorkspaceSettingsActivity a,
            String title,
            String lead,
            String pillText,
            int pillColor,
            int pillFill) {
        LinearLayout card = Ui.card(a);
        LinearLayout head = Ui.row(a);
        head.addView(Ui.label(a, title, 15, Ui.text(a), true), Ui.lp(0, Ui.WRAP, 1));
        if (pillText != null && !pillText.isEmpty()) {
            head.addView(Ui.chip(a, pillText, pillColor, pillFill));
        }
        card.addView(head);
        if (lead != null && !lead.isEmpty()) {
            TextView sub = Ui.small(a, lead);
            sub.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 6));
            card.addView(sub);
        }
        a.content.addView(card);
        return card;
    }

    static void factRow(WorkspaceSettingsActivity a, LinearLayout parent, String key, String value) {
        if (value == null || value.isEmpty()) return;
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 4));
        row.addView(Ui.small(a, key), Ui.lp(0, Ui.WRAP, 1));
        TextView v = Ui.label(a, value, 13, Ui.text(a), false);
        v.setGravity(Gravity.END);
        v.setTextIsSelectable(true);
        row.addView(v, Ui.lp(0, Ui.WRAP, 1.3f));
        parent.addView(row);
    }

    static CheckBox checkRow(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String label,
            String hint,
            boolean checked,
            boolean enabled,
            Consumer<Boolean> onToggle) {
        CheckBox box = new CheckBox(a);
        box.setText(label);
        box.setTextColor(Ui.text(a));
        box.setTextSize(14);
        box.setMinHeight(Ui.dp(a, 44));
        box.setChecked(checked);
        box.setEnabled(enabled);
        parent.addView(box);
        if (hint != null && !hint.isEmpty()) {
            TextView sub = Ui.small(a, hint);
            sub.setPadding(Ui.dp(a, 32), 0, 0, Ui.dp(a, 6));
            parent.addView(sub);
        }
        if (onToggle != null) {
            box.setOnClickListener(v -> onToggle.accept(box.isChecked()));
        }
        return box;
    }

    static LinearLayout selectRow(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String label,
            String value,
            boolean enabled,
            Runnable onClick) {
        LinearLayout row = Ui.row(a);
        row.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 8));
        row.setMinimumHeight(Ui.dp(a, 44));
        LinearLayout copy = Ui.column(a);
        copy.addView(Ui.label(a, label, 14, Ui.text(a), false));
        if (value != null && !value.isEmpty()) {
            copy.addView(Ui.small(a, value));
        }
        row.addView(copy, Ui.lp(0, Ui.WRAP, 1));
        if (enabled && onClick != null) {
            row.addView(Ui.label(a, "›", 19, Ui.muted(a), false));
            Ui.clickable(row, v -> onClick.run());
        }
        parent.addView(row);
        return row;
    }

    static void infoNote(WorkspaceSettingsActivity a, LinearLayout parent, String text) {
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        TextView tv = Ui.small(a, text);
        tv.setTextIsSelectable(true);
        box.addView(tv);
        parent.addView(box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
    }

    static void desktopScopeNote(WorkspaceSettingsActivity a, LinearLayout parent, String detail) {
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.warnSoft(a), Ui.border(a), a, 8));
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        box.addView(Ui.label(a, a.getString(R.string.setp_desktop_only_title), 12, Ui.warn(a), true));
        TextView tv = Ui.small(a, detail);
        tv.setPadding(0, Ui.dp(a, 2), 0, 0);
        box.addView(tv);
        parent.addView(box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
    }

    static boolean isMobileScopeError(ApiException err) {
        return err != null && err.getStatus() == 403 && "MOBILE_SCOPE".equals(err.getCode());
    }

    static Button actionButton(
            WorkspaceSettingsActivity a,
            LinearLayout parent,
            String label,
            boolean primary,
            boolean danger,
            Runnable onClick) {
        Button btn = Ui.button(a, label, primary, danger);
        btn.setOnClickListener(v -> onClick.run());
        parent.addView(btn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 4, 6, 4));
        return btn;
    }

    static void copyToClipboard(WorkspaceSettingsActivity a, String label, String text) {
        ClipboardManager cm = (ClipboardManager) a.getSystemService(Context.CLIPBOARD_SERVICE);
        if (cm != null) {
            cm.setPrimaryClip(ClipData.newPlainText(label, text));
            a.toast(a.getString(R.string.setp_copied));
        }
    }

    static void openExternalUrl(WorkspaceSettingsActivity a, String url) {
        if (url == null || url.isEmpty()) return;
        try {
            a.startActivity(new Intent(Intent.ACTION_VIEW, Uri.parse(url)));
        } catch (Exception ignored) {
            copyToClipboard(a, "URL", url);
        }
    }

    static String formatBytes(long bytes) {
        if (bytes < 1024L) return bytes + " B";
        if (bytes < 1024L * 1024L) return String.format(Locale.ROOT, "%.1f KB", bytes / 1024.0);
        if (bytes < 1024L * 1024L * 1024L)
            return String.format(Locale.ROOT, "%.1f MB", bytes / (1024.0 * 1024.0));
        return String.format(Locale.ROOT, "%.2f GB", bytes / (1024.0 * 1024.0 * 1024.0));
    }

    static View colorSwatch(WorkspaceSettingsActivity a, String hex) {
        View v = new View(a);
        int fill = Ui.accent(a);
        try {
            if (hex != null && hex.matches("^#[0-9a-fA-F]{6}$")) {
                fill = android.graphics.Color.parseColor(hex);
            }
        } catch (IllegalArgumentException ignored) {
            // fallback accent
        }
        v.setBackground(Ui.rounded(fill, Ui.border(a), a, 6));
        return v;
    }
}
