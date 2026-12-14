/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.ui.Ui;

/** Shared mobile navigation sheet, sized against the visible activity window. */
final class WorkspaceSheet extends AppCompatDialog {
    final LinearLayout body;

    WorkspaceSheet(BaseActivity a, int title) {
        super(a);
        supportRequestWindowFeature(Window.FEATURE_NO_TITLE);
        body =
                new LinearLayout(a) {
                    @Override
                    protected void onMeasure(int w, int h) {
                        int available = a.getWindow().getDecorView().getHeight();
                        if (available <= 0)
                            available = getResources().getDisplayMetrics().heightPixels;
                        if (MeasureSpec.getMode(h) != MeasureSpec.UNSPECIFIED)
                            available = Math.min(available, MeasureSpec.getSize(h));
                        super.onMeasure(
                                w,
                                MeasureSpec.makeMeasureSpec(
                                        (int) (available * .82f), MeasureSpec.AT_MOST));
                    }
                };
        body.setOrientation(LinearLayout.VERTICAL);
        int pad = Ui.dp(a, 10);
        body.setPadding(pad, pad, pad, pad);
        body.setBackground(Ui.rounded(Ui.color(a, R.color.ark_modal), Ui.border(a), a, 18));
        View grab = new View(a);
        grab.setBackground(Ui.rounded(Ui.border(a), 0, a, 8));
        android.widget.FrameLayout grip = new android.widget.FrameLayout(a);
        android.widget.FrameLayout.LayoutParams bar =
                new android.widget.FrameLayout.LayoutParams(
                        Ui.dp(a, 38), Ui.dp(a, 4), Gravity.CENTER);
        grip.addView(grab, bar);
        body.addView(grip, Ui.lp(Ui.MATCH, Ui.dp(a, 22)));
        grip.setOnTouchListener(
                new View.OnTouchListener() {
                    private float startY;

                    @Override
                    public boolean onTouch(View v, android.view.MotionEvent event) {
                        switch (event.getActionMasked()) {
                            case android.view.MotionEvent.ACTION_DOWN:
                                startY = event.getRawY();
                                return true;
                            case android.view.MotionEvent.ACTION_UP:
                                if (event.getRawY() - startY >= Ui.dp(a, 48)) dismiss();
                                else v.performClick();
                                return true;
                            default:
                                return true;
                        }
                    }
                });
        LinearLayout head = Ui.row(a);
        if (title == R.string.workspace_menu_heading) {
            android.widget.ImageView icon = new android.widget.ImageView(a);
            icon.setImageResource(R.drawable.ic_web_overview);
            icon.setColorFilter(Ui.text(a));
            head.addView(icon, Ui.margins(a, Ui.dp(a,14), Ui.dp(a,14), 4, 0, 7, 0));
        }
        TextView label = Ui.label(a, a.getString(title), 14, Ui.text(a), true);
        head.addView(label, Ui.lp(0, Ui.WRAP, 1));
        TextView close = Ui.label(a, "×", 24, Ui.muted(a), false);
        close.setGravity(Gravity.CENTER);
        close.setContentDescription(a.getString(android.R.string.cancel));
        Ui.clickable(close, com.masteryip.arkstudio.ui.Async.dismiss(this));
        head.addView(close, Ui.lp(Ui.dp(a, 44), Ui.dp(a, 44)));
        body.addView(head);
        setContentView(body);
        setCanceledOnTouchOutside(true);
    }

    @Override
    public void show() {
        if (getWindow() != null) getWindow().setWindowAnimations(0);
        super.show();
        Window window = getWindow();
        if (window == null) return;
        Context c = body.getContext();
        int width = c.getResources().getDisplayMetrics().widthPixels;
        window.setLayout(Math.min(width, Ui.dp(c, 540)), WindowManager.LayoutParams.WRAP_CONTENT);
        window.setGravity(width < Ui.dp(c, 600) ? Gravity.BOTTOM : Gravity.CENTER);
        window.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
        window.setSoftInputMode(
                WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE
                        | WindowManager.LayoutParams.SOFT_INPUT_STATE_ALWAYS_HIDDEN);
    }
}
