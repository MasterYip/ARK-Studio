/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.DialogInterface;
import android.graphics.Color;
import android.os.Bundle;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatActivity;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

/** Lightweight interactive offline demo review stream opened before desktop pairing. */
public class OfflineDemoActivity extends AppCompatActivity
        implements View.OnClickListener, DialogInterface.OnClickListener, Runnable {
    private static final String[] UIDS = {"E-0104", "T-0208", "D-0019"};
    private static final int[] CARDS = {R.string.offline_demo_card1, R.string.offline_demo_card2, R.string.offline_demo_card3};
    private static final int[] ACTS = {R.string.simple_action_accept, R.string.simple_action_approve, R.string.simple_action_decide};
    private static final int[] DONES = {R.string.needs_outcome_accepted, R.string.needs_approved, R.string.needs_outcome_decided};

    private final String[][] parts = new String[3][4];
    private final int[] state = new int[3];
    private final TextView[] pills = new TextView[3];
    private final View[] rows = new View[3];
    private TextView summaryView, undoMsg;
    private LinearLayout undoBar;
    private int last = -1, preview = -1;

    @Override protected void attachBaseContext(Context b) { super.attachBaseContext(UiModeStore.wrapFontScale(b)); }

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        ThemeGuard.applySavedNightMode(this);
        super.onCreate(savedInstanceState);
        int chrome = ZhihuReviewCardView.zhihuChrome(this), titleFg = ZhihuReviewCardView.zhihuTitle(this),
                muted = ZhihuReviewCardView.zhihuMuted(this), blue = ZhihuReviewCardView.zhihuBlue(this),
                blueSoft = ZhihuReviewCardView.zhihuBlueSoft(this);
        getWindow().setStatusBarColor(chrome);

        for (int i = 0; i < 3; i++) {
            String raw = getString(CARDS[i]);
            int s = 0;
            for (int k = 0; k < 3; k++) {
                int sep = raw.indexOf('|', s);
                parts[i][k] = sep < 0 ? raw.substring(s) : raw.substring(s, sep);
                s = sep < 0 ? raw.length() : sep + 1;
            }
            parts[i][3] = s <= raw.length() ? raw.substring(s) : "";
        }

        FrameLayout root = new FrameLayout(this);
        LinearLayout page = Ui.column(this);
        page.setBackgroundColor(ZhihuReviewCardView.zhihuCanvas(this));

        LinearLayout top = Ui.row(this);
        top.setGravity(Gravity.CENTER_VERTICAL);
        top.setBackgroundColor(chrome);
        top.setPadding(Ui.dp(this, 4), Ui.dp(this, 4), Ui.dp(this, 12), Ui.dp(this, 4));
        ImageView back = new ImageView(this);
        back.setImageResource(R.drawable.ic_web_back);
        back.setColorFilter(titleFg);
        back.setScaleType(ImageView.ScaleType.CENTER_INSIDE);
        back.setTag(-1);
        Ui.clickable(back, this);
        top.addView(back, Ui.lp(Ui.dp(this, 40), Ui.dp(this, 40)));
        top.addView(Ui.oneLine(Ui.label(this, getString(R.string.offline_demo_title), 17f, titleFg, true)), Ui.lp(0, Ui.WRAP, 1f));
        page.addView(top);
        page.addView(Ui.divider(this));

        LinearLayout banner = Ui.row(this);
        banner.setGravity(Gravity.CENTER_VERTICAL);
        banner.setBackgroundColor(blueSoft);
        banner.setPadding(Ui.dp(this, 14), Ui.dp(this, 10), Ui.dp(this, 12), Ui.dp(this, 10));
        banner.addView(Ui.label(this, getString(R.string.offline_demo_banner), 12.5f, blue, false), Ui.lp(0, Ui.WRAP, 1f));
        banner.addView(pill(getString(R.string.offline_demo_pair_now), Color.WHITE, Ui.primaryBtn(this), true, 12, 6, -1));
        page.addView(banner);

        ScrollView scroll = new ScrollView(this);
        LinearLayout list = Ui.column(this);
        list.setPadding(Ui.dp(this, 14), Ui.dp(this, 12), Ui.dp(this, 14), Ui.dp(this, 78));
        summaryView = Ui.mediumLabel(this, "", 13f, muted);
        summaryView.setTag(-3);
        Ui.clickable(summaryView, this);
        list.addView(summaryView, Ui.margins(this, Ui.MATCH, Ui.WRAP, 2, 0, 2, 10));

        for (int i = 0; i < 3; i++) {
            String[] p = parts[i];
            LinearLayout card = Ui.column(this);
            card.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(this), Ui.border(this), this, 14));
            card.setPadding(Ui.dp(this, 15), Ui.dp(this, 14), Ui.dp(this, 15), Ui.dp(this, 14));
            card.setTag(30 + i);
            Ui.clickable(card, this);

            LinearLayout meta = Ui.row(this);
            meta.setGravity(Gravity.CENTER_VERTICAL);
            meta.addView(Ui.oneLine(Ui.mediumLabel(this, p[0] + " · " + UIDS[i], 12f, muted)), Ui.lp(0, Ui.WRAP, 1f));
            pills[i] = pill(p[1], Ui.semUnread(this), Ui.semUnreadBg(this), false, 9, 3, 0);
            meta.addView(pills[i]);
            card.addView(meta);
            card.addView(Ui.label(this, p[2], 16f, titleFg, true), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
            card.addView(Ui.label(this, p[3], 13.5f, muted, false), Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));

            LinearLayout row = Ui.row(this);
            row.addView(pill(getString(ACTS[i]), blue, blueSoft, true, 14, 0, 10 + i),
                    Ui.margins(this, Ui.WRAP, Ui.dp(this, 36), 0, 0, 8, 0));
            row.addView(pill(getString(R.string.simple_action_send_back), muted, ZhihuReviewCardView.zhihuPillBg(this), false, 14, 0, 20 + i),
                    Ui.lp(Ui.WRAP, Ui.dp(this, 36)));
            rows[i] = row;
            card.addView(row, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 12, 0, 0));
            list.addView(card, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
        }
        scroll.addView(list);
        page.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));
        root.addView(page);

        undoBar = Ui.row(this);
        undoBar.setGravity(Gravity.CENTER_VERTICAL);
        undoBar.setBackground(Ui.rounded(0xFF1E293B, 0xFF334155, this, 14));
        undoBar.setElevation(Ui.dp(this, 8));
        undoBar.setPadding(Ui.dp(this, 14), Ui.dp(this, 10), Ui.dp(this, 10), Ui.dp(this, 10));
        undoBar.setVisibility(View.GONE);
        undoMsg = Ui.oneLine(Ui.mediumLabel(this, "", 13.5f, Color.WHITE));
        undoBar.addView(undoMsg, Ui.lp(0, Ui.WRAP, 1f));
        undoBar.addView(pill(getString(R.string.undo_action), 0xFF93C5FD, 0xFF28374E, true, 12, 6, -2));
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.BOTTOM);
        lp.setMargins(Ui.dp(this, 14), 0, Ui.dp(this, 14), Ui.dp(this, 16));
        root.addView(undoBar, lp);

        setContentView(root);
        refreshSummary();
    }

    private TextView pill(String label, int fg, int bg, boolean bold, int ph, int pv, int code) {
        TextView tv = Ui.oneLine(Ui.label(this, label, 12.5f, fg, bold));
        tv.setGravity(Gravity.CENTER);
        tv.setBackground(Ui.rounded(bg, 0, this, 999));
        tv.setPadding(Ui.dp(this, ph), Ui.dp(this, pv), Ui.dp(this, ph), Ui.dp(this, pv));
        if (code != 0) { tv.setTag(code); Ui.clickable(tv, this); }
        return tv;
    }

    @Override
    public void onClick(View v) {
        int code = (Integer) v.getTag();
        if (code == -1) finish();
        else if (code == -2 && last >= 0) {
            Async.main().removeCallbacks(this);
            undoBar.setVisibility(View.GONE);
            state[last] = 0; syncCard(last); last = -1; refreshSummary();
        } else if (code == -3 && state[0] != 0 && state[1] != 0 && state[2] != 0) {
            Async.main().removeCallbacks(this);
            undoBar.setVisibility(View.GONE); last = -1;
            for (int i = 0; i < 3; i++) { state[i] = 0; syncCard(i); }
            refreshSummary();
        } else if (code >= 10 && code < 13) act(code - 10, DONES[code - 10]);
        else if (code >= 20 && code < 23) act(code - 20, R.string.needs_outcome_sent_back);
        else if (code >= 30 && code < 33) {
            preview = code - 30;
            String[] p = parts[preview];
            android.app.AlertDialog.Builder b = new ArkDialogs.Platform(this)
                    .setTitle(p[2]).setMessage(p[0] + " · " + UIDS[preview] + "\n\n" + p[3])
                    .setNegativeButton(R.string.cancel, null);
            if (state[preview] == 0) b.setPositiveButton(ACTS[preview], this).setNeutralButton(R.string.simple_action_send_back, this);
            b.show();
        }
    }

    @Override
    public void onClick(DialogInterface d, int w) {
        if (preview >= 0) act(preview, w == DialogInterface.BUTTON_POSITIVE ? DONES[preview] : R.string.needs_outcome_sent_back);
    }

    @Override public void run() { undoBar.setVisibility(View.GONE); }

    private void act(int idx, int res) {
        state[idx] = res; last = idx; syncCard(idx); refreshSummary();
        Async.main().removeCallbacks(this);
        undoMsg.setText(getString(res) + " · " + UIDS[idx]);
        undoBar.setVisibility(View.VISIBLE); undoBar.bringToFront();
        Async.main().postDelayed(this, 5000L);
    }

    private void syncCard(int idx) {
        int res = state[idx];
        boolean done = res != 0, back = res == R.string.needs_outcome_sent_back;
        pills[idx].setText(done ? getString(res) : parts[idx][1]);
        pills[idx].setTextColor(!done ? Ui.semUnread(this) : back ? Ui.semWarn(this) : Ui.semOk(this));
        pills[idx].setBackground(Ui.rounded(!done ? Ui.semUnreadBg(this) : back ? Ui.semWarnBg(this) : Ui.semOkBg(this), 0, this, 999));
        rows[idx].setVisibility(done ? View.GONE : View.VISIBLE);
    }

    private void refreshSummary() {
        int n = (state[0] == 0 ? 1 : 0) + (state[1] == 0 ? 1 : 0) + (state[2] == 0 ? 1 : 0);
        summaryView.setText(n > 0 ? getString(R.string.offline_demo_status, n) : getString(R.string.offline_demo_done));
    }

    @Override protected void onDestroy() { Async.main().removeCallbacks(this); super.onDestroy(); }
}
