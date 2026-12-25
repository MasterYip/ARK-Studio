/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Ui;

/** Floating +/-/fit zoom controls for the phone Roadmap canvas (T-0844, D-0722). */
final class RoadmapZoomBar {
    private RoadmapZoomBar() {}

    static LinearLayout build(BaseActivity owner, View.OnClickListener listener) {
        LinearLayout bar = Ui.column(owner);
        int bg = RoadmapCanvasView.withAlpha(Ui.cardColor(owner), Ui.isDark(owner) ? 228 : 238);
        bar.setBackground(Ui.rounded(bg, Ui.border(owner), owner, 12));
        bar.setElevation(Ui.dp(owner, 3));
        add(owner, bar, "＋", owner.getString(R.string.graph_zoom_in), "zoom_in", listener);
        bar.addView(Ui.divider(owner), Ui.lp(Ui.MATCH, Ui.hairline(owner)));
        add(owner, bar, "−", owner.getString(R.string.graph_zoom_out), "zoom_out", listener);
        bar.addView(Ui.divider(owner), Ui.lp(Ui.MATCH, Ui.hairline(owner)));
        add(owner, bar, "⤢", owner.getString(R.string.roadmap_zoom_fit), "zoom_fit", listener);
        return bar;
    }

    private static void add(BaseActivity owner, LinearLayout bar, String label, String desc,
                            String tag, View.OnClickListener listener) {
        TextView tv = Ui.label(owner, label, 15.5f, Ui.text(owner), true);
        tv.setGravity(Gravity.CENTER);
        tv.setContentDescription(desc);
        tv.setTag(tag);
        LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(Ui.dp(owner, 34), Ui.dp(owner, 32));
        bar.addView(tv, lp);
        Ui.clickable(tv, listener);
    }
}
