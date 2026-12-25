/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.graphics.Typeface;
import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.SessionLaunchUiFormat;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Set;

/**
 * External tunnel devices soft-affinity card for {@link SessionLaunch} (T-0929 / T-0953).
 *
 * <p>Allows choosing optional {@code preferred_devices} (online or offline) in standard server
 * sessions and Git worktrees while making clear that agents still discover all authorized devices.
 */
final class SessionDeviceAffinityCard {
    private final BaseActivity a;
    private final LinearLayout card;
    private final TextView countPill;
    private final TextView refreshBtn;
    private final TextView emptyView;
    private final HorizontalScrollView chipScroll;
    private final LinearLayout chipRow;
    private final TextView cmdArrow;
    private final LinearLayout cmdBody;
    private final TextView cmdPre;

    private List<SessionLaunchUiFormat.DeviceInfo> devices = Collections.emptyList();
    private final Set<String> selected = new LinkedHashSet<>();
    private final List<TextView> chipViews = new ArrayList<>();
    private final List<String> chipDeviceIds = new ArrayList<>();
    private boolean cmdExpanded;

    SessionDeviceAffinityCard(BaseActivity a, String savedCsv, Runnable onRefresh) {
        this.a = a;
        if (savedCsv != null && !savedCsv.trim().isEmpty()) {
            for (String part : savedCsv.split(",")) {
                String id = part.trim();
                if (!id.isEmpty()) selected.add(id);
            }
        }

        boolean dark = Ui.isDark(a);
        int accent = Ui.primaryBtn(a);
        int titleColor = ZhihuReviewCardView.zhihuTitle(a);
        int muted = ZhihuReviewCardView.zhihuMuted(a);

        card = Ui.column(a);
        card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 14));
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 10));

        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.addView(
                Ui.oneLine(
                        Ui.label(
                                a,
                                a.getString(R.string.sl_devices_preferred_label),
                                13f,
                                titleColor,
                                true)),
                Ui.lp(0, Ui.WRAP, 1f));

        countPill = Ui.oneLine(Ui.label(a, "", 10.5f, muted, true));
        countPill.setPadding(Ui.dp(a, 7), Ui.dp(a, 2), Ui.dp(a, 7), Ui.dp(a, 2));
        header.addView(countPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));

        refreshBtn = Ui.oneLine(Ui.label(a, a.getString(R.string.refresh), 12f, accent, true));
        refreshBtn.setBackground(
                Ui.rounded(
                        ColorUtils.setAlphaComponent(accent, dark ? 36 : 20),
                        ColorUtils.setAlphaComponent(accent, dark ? 92 : 52),
                        a,
                        999));
        refreshBtn.setPadding(Ui.dp(a, 9), Ui.dp(a, 4), Ui.dp(a, 9), Ui.dp(a, 4));
        Ui.clickable(refreshBtn, v -> { if (onRefresh != null) onRefresh.run(); });
        header.addView(refreshBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView hint = Ui.label(a, a.getString(R.string.sl_devices_preferred_hint), 11.5f, muted, false);
        hint.setLineSpacing(Ui.dp(a, 2), 1f);
        card.addView(hint, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));

        emptyView = Ui.label(a, a.getString(R.string.sl_devices_none_connected), 12f, muted, false);
        card.addView(emptyView, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        chipScroll = new HorizontalScrollView(a);
        chipScroll.setHorizontalScrollBarEnabled(false);
        chipRow = Ui.row(a);
        chipRow.setGravity(Gravity.CENTER_VERTICAL);
        chipScroll.addView(chipRow);
        card.addView(chipScroll, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        card.addView(Ui.divider(a));
        LinearLayout cmdHead = Ui.row(a);
        cmdHead.setGravity(Gravity.CENTER_VERTICAL);
        cmdHead.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 2));
        cmdHead.addView(
                Ui.label(a, a.getString(R.string.sl_tunnel_cmd_toggle), 12f, muted, true),
                Ui.lp(0, Ui.WRAP, 1f));
        cmdArrow = Ui.label(a, "▸", 12f, Ui.faint(a), true);
        cmdHead.addView(cmdArrow, Ui.lp(Ui.WRAP, Ui.WRAP));
        cmdBody = Ui.column(a);
        cmdBody.setVisibility(View.GONE);
        cmdBody.setPadding(0, Ui.dp(a, 4), 0, 0);

        Ui.clickable(
                cmdHead,
                v -> {
                    cmdExpanded = !cmdExpanded;
                    cmdBody.setVisibility(cmdExpanded ? View.VISIBLE : View.GONE);
                    cmdArrow.setText(cmdExpanded ? "▾" : "▸");
                });
        card.addView(cmdHead, Ui.lp(Ui.MATCH, Ui.WRAP));
        cmdPre =
                Ui.label(
                        a,
                        SessionLaunchUiFormat.buildTunnelCommand(
                                a.session == null ? "" : a.session.serverUrl, ""),
                        11.5f,
                        titleColor,
                        false);
        cmdPre.setTypeface(Typeface.MONOSPACE);
        cmdPre.setTextIsSelectable(true);
        cmdPre.setLineSpacing(Ui.dp(a, 2), 1f);
        cmdPre.setBackground(
                Ui.rounded(
                        ZhihuReviewCardView.zhihuPillBg(a),
                        ColorUtils.setAlphaComponent(Ui.border(a), 120),
                        a,
                        8));
        cmdPre.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        cmdBody.addView(cmdPre, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView copyBtn = Ui.oneLine(Ui.label(a, a.getString(R.string.sl_worker_copy_cmd), 12f, titleColor, true));
        copyBtn.setBackground(
                Ui.rounded(
                        ColorUtils.setAlphaComponent(titleColor, dark ? 32 : 16),
                        ColorUtils.setAlphaComponent(titleColor, dark ? 84 : 46),
                        a,
                        999));
        copyBtn.setPadding(Ui.dp(a, 11), Ui.dp(a, 5), Ui.dp(a, 11), Ui.dp(a, 5));
        Ui.clickable(
                copyBtn,
                v -> {
                    ActionSheet.copyToClipboard(a, "ARK Tunnel", cmdPre.getText().toString());
                    a.toast(a.getString(R.string.sl_tunnel_copied));
                });
        cmdBody.addView(copyBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(cmdBody, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    View view() {
        return card;
    }

    void setVisible(boolean visible) {
        card.setVisibility(visible ? View.VISIBLE : View.GONE);
    }

    void setRefreshing(boolean busy) {
        refreshBtn.setEnabled(!busy);
        refreshBtn.setAlpha(busy ? 0.55f : 1f);
    }

    void setDevices(List<SessionLaunchUiFormat.DeviceInfo> next) {
        devices = next == null ? Collections.emptyList() : next;
        Set<String> validIds = new LinkedHashSet<>();
        for (SessionLaunchUiFormat.DeviceInfo d : devices) {
            if (d != null && !d.id.isEmpty()) validIds.add(d.id);
        }
        selected.retainAll(validIds);
        rebuildChips();
        syncHeader();
    }

    List<String> selectedIds() {
        return SessionLaunchUiFormat.normalizePreferredDevices(selected);
    }

    String selectedCsv() {
        List<String> ids = selectedIds();
        StringBuilder sb = new StringBuilder();
        for (int i = 0; i < ids.size(); i++) {
            if (i > 0) sb.append(',');
            sb.append(ids.get(i));
        }
        return sb.toString();
    }

    private void syncHeader() {
        int onlineN = SessionLaunchUiFormat.countOnlineDevices(devices);
        boolean dark = Ui.isDark(a);
        if (onlineN > 0) {
            int ok = Ui.semOk(a);
            countPill.setText(a.getString(R.string.sl_worker_online_n, onlineN));
            countPill.setTextColor(ok);
            countPill.setBackground(
                    Ui.rounded(ColorUtils.setAlphaComponent(ok, dark ? 38 : 22), 0, a, 999));
        } else {
            countPill.setText(a.getString(R.string.sl_worker_none_short));
            countPill.setTextColor(ZhihuReviewCardView.zhihuMuted(a));
            countPill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        }
    }

    private void rebuildChips() {
        int count = chipRow.getChildCount();
        if (count > 0) chipRow.removeViews(0, count);
        chipViews.clear();
        chipDeviceIds.clear();
        if (devices.isEmpty()) {
            emptyView.setVisibility(View.VISIBLE);
            chipScroll.setVisibility(View.GONE);
            return;
        }
        emptyView.setVisibility(View.GONE);
        chipScroll.setVisibility(View.VISIBLE);
        String offlineLbl = a.getString(R.string.sl_worker_state_offline);
        for (int i = 0; i < devices.size(); i++) {
            final SessionLaunchUiFormat.DeviceInfo d = devices.get(i);
            TextView chip =
                    Ui.oneLine(
                            Ui.label(
                                    a,
                                    SessionLaunchUiFormat.formatDeviceChipLabel(d, offlineLbl),
                                    12.5f,
                                    ZhihuReviewCardView.zhihuTitle(a),
                                    false));
            chip.setPadding(Ui.dp(a, 11), Ui.dp(a, 6), Ui.dp(a, 11), Ui.dp(a, 6));
            Ui.clickable(
                    chip,
                    v -> {
                        if (!selected.remove(d.id)) selected.add(d.id);
                        restyleChips();
                    });
            chipRow.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            chipViews.add(chip);
            chipDeviceIds.add(d.id);
        }
        restyleChips();
    }

    private void restyleChips() {
        boolean dark = Ui.isDark(a);
        int accent = Ui.primaryBtn(a);
        int titleColor = ZhihuReviewCardView.zhihuTitle(a);
        int pillBg = ZhihuReviewCardView.zhihuPillBg(a);
        int border = ColorUtils.setAlphaComponent(Ui.border(a), dark ? 160 : 110);
        for (int i = 0; i < chipViews.size(); i++) {
            TextView chip = chipViews.get(i);
            boolean active = selected.contains(chipDeviceIds.get(i));
            chip.setTextColor(active ? Color.WHITE : titleColor);
            chip.setTypeface(null, active ? Typeface.BOLD : Typeface.NORMAL);
            chip.setBackground(
                    active ? Ui.rounded(accent, 0, a, 999) : Ui.rounded(pillBg, border, a, 999));
        }
    }
}
