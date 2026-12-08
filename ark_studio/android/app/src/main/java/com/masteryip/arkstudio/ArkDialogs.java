/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Activity;
import android.app.Dialog;
import android.content.Context;
import android.content.ContextWrapper;
import android.graphics.Rect;
import android.graphics.Typeface;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.ui.Ui;

/** The mobile Web modal's header, margins and actions, shared by both native dialog implementations. */
public final class ArkDialogs {
    private ArkDialogs() {}

    public static final class Platform extends android.app.AlertDialog.Builder {
        private CharSequence heading;
        private boolean dismissable = true;
        public Platform(Context c) { super(c); }
        @Override public Platform setTitle(int id) { return setTitle(getContext().getText(id)); }
        @Override public Platform setTitle(CharSequence title) { heading = title; super.setTitle(title); return this; }
        @Override public Platform setCancelable(boolean value) { dismissable = value; super.setCancelable(value); return this; }
        @Override public Platform setView(View v) { super.setView(scrollForm(getContext(), v)); return this; }
        @Override public android.app.AlertDialog create() {
            Header header = heading == null ? null : new Header(getContext(), heading, dismissable);
            if (header != null) super.setCustomTitle(header);
            android.app.AlertDialog dialog = super.create();
            present(dialog, header);
            return dialog;
        }
    }

    static final class Compat extends androidx.appcompat.app.AlertDialog.Builder {
        private CharSequence heading;
        private boolean dismissable = true;
        Compat(Context c) { super(c); }
        @Override public Compat setTitle(int id) { return setTitle(getContext().getText(id)); }
        @Override public Compat setTitle(CharSequence title) { heading = title; super.setTitle(title); return this; }
        @Override public Compat setCancelable(boolean value) { dismissable = value; super.setCancelable(value); return this; }
        @Override public Compat setView(View v) { super.setView(scrollForm(getContext(), v)); return this; }
        @Override public androidx.appcompat.app.AlertDialog create() {
            Header header = heading == null ? null : new Header(getContext(), heading, dismissable);
            if (header != null) super.setCustomTitle(header);
            androidx.appcompat.app.AlertDialog dialog = super.create();
            present(dialog, header);
            return dialog;
        }
    }

    private static final class Header extends LinearLayout {
        final TextView close;
        Header(Context c, CharSequence title, boolean dismissable) {
            super(c);
            setOrientation(VERTICAL);
            LinearLayout row = Ui.row(c);
            row.setPadding(Ui.dp(c,15), Ui.dp(c,2), Ui.dp(c,5), Ui.dp(c,2));
            TextView label = Ui.label(c, title, 15, Ui.text(c), true);
            label.setMaxLines(3);
            row.addView(label, Ui.lp(0, Ui.WRAP, 1));
            close = Ui.label(c, "×", 22, Ui.muted(c), false);
            close.setGravity(Gravity.CENTER);
            close.setContentDescription(c.getString(R.string.ark_dialog_close));
            if (dismissable) row.addView(close, Ui.lp(Ui.dp(c,44), Ui.dp(c,44)));
            row.setMinimumHeight(Ui.dp(c,44));
            addView(row);
            addView(Ui.divider(c));
        }
    }

    private static Activity activity(Context c) {
        while (c instanceof ContextWrapper) {
            if (c instanceof Activity) return (Activity)c;
            Context next = ((ContextWrapper)c).getBaseContext();
            if (next == c) break;
            c = next;
        }
        return null;
    }

    private static void present(Dialog dialog, Header header) {
        if (header != null) Ui.clickable(header.close, v -> dialog.onBackPressed());
        Window window = dialog.getWindow();
        if (window == null) return;
        Context c = dialog.getContext();
        window.setBackgroundDrawable(Ui.rounded(Ui.color(c, R.color.ark_modal), Ui.border(c), c, 13));
        window.setDimAmount(.62f);
        window.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        View decor = window.getDecorView();
        decor.setClipToOutline(true);
        // Both AlertControllers install their title, list and action views during show().
        decor.addOnAttachStateChangeListener(new View.OnAttachStateChangeListener() {
            @Override public void onViewAttachedToWindow(View v) {
                decor.removeOnAttachStateChangeListener(this);
                Activity owner = activity(c);
                int available = owner == null ? 0 : owner.getWindow().getDecorView().getWidth();
                if (available == 0) available = c.getResources().getDisplayMetrics().widthPixels;
                window.setLayout(Math.min(Ui.dp(c,640), available - Ui.dp(c,20)), Ui.WRAP);
                TextView message = dialog.findViewById(android.R.id.message);
                if (message != null) {
                    message.setTextSize(14);
                    message.setTextColor(Ui.text(c));
                    message.setTextIsSelectable(true);
                }
                Button positive = dialog.findViewById(android.R.id.button1);
                Button negative = dialog.findViewById(android.R.id.button2);
                styleFooter(positive != null ? positive : negative);
                styleButton(positive, true);
                styleButton(negative, false);
                styleButton(dialog.findViewById(android.R.id.button3), false);
            }
            @Override public void onViewDetachedFromWindow(View v) {}
        });
    }

    private static void styleFooter(Button button) {
        if (button == null || !(button.getParent() instanceof LinearLayout)) return;
        LinearLayout row = (LinearLayout) button.getParent();
        if (row.getOrientation() != LinearLayout.HORIZONTAL) return;
        Context c = row.getContext();
        row.setGravity(Gravity.END | Gravity.CENTER_VERTICAL);
        ViewGroup.LayoutParams params = row.getLayoutParams();
        params.width = ViewGroup.LayoutParams.MATCH_PARENT;
        row.setLayoutParams(params);
        for (int i = 0; i < row.getChildCount(); i++) {
            View child = row.getChildAt(i);
            if (!(child instanceof Button) && child.getLayoutParams() instanceof LinearLayout.LayoutParams
                    && ((LinearLayout.LayoutParams)child.getLayoutParams()).weight > 0)
                child.setVisibility(View.INVISIBLE);
        }
        android.graphics.drawable.LayerDrawable background = new android.graphics.drawable.LayerDrawable(
                new android.graphics.drawable.Drawable[]{new android.graphics.drawable.ColorDrawable(Ui.border(c)),
                        new android.graphics.drawable.ColorDrawable(Ui.color(c, R.color.ark_modal))});
        background.setLayerInset(1, 0, Ui.dp(c,1), 0, 0);
        row.setBackground(background);
        row.setPadding(Ui.dp(c,10), Ui.dp(c,7), Ui.dp(c,10), Ui.dp(c,7));
    }

    private static void styleButton(Button button, boolean primary) {
        if (button == null || button.getVisibility() == View.GONE) return;
        Context c = button.getContext();
        boolean danger = c.getString(R.string.delete).contentEquals(button.getText());
        Ui.styleButton(button, primary, danger, false);
        ViewGroup.LayoutParams lp = button.getLayoutParams();
        if (lp instanceof ViewGroup.MarginLayoutParams) {
            ((ViewGroup.MarginLayoutParams)lp).setMarginStart(Ui.dp(c,4));
            button.setLayoutParams(lp);
        }
    }

    private static View scrollForm(Context c, View content) {
        if (content instanceof android.widget.EditText || content instanceof android.widget.Spinner) {
            LinearLayout body = Ui.column(c);
            body.setPadding(Ui.dp(c,15), Ui.dp(c,10), Ui.dp(c,15), Ui.dp(c,8));
            body.addView(content, Ui.lp(Ui.MATCH, Ui.WRAP));
            return body;
        }
        if (!(content instanceof LinearLayout) || hasScrollableChild(content)) return content;
        if (content.getPaddingLeft() == 0 && content.getPaddingRight() == 0)
            content.setPadding(Ui.dp(c,15), Math.max(Ui.dp(c,9),content.getPaddingTop()),
                    Ui.dp(c,15), Math.max(Ui.dp(c,8), content.getPaddingBottom()));
        ScrollView scroll = new ScrollView(c) {
            final Rect visible = new Rect();
            @Override protected void onMeasure(int width, int height) {
                getWindowVisibleDisplayFrame(visible);
                int limit = visible.height() - Ui.dp(c,120);
                if (limit > Ui.dp(c,100)) {
                    int max = MeasureSpec.getMode(height) == MeasureSpec.UNSPECIFIED ? limit
                            : Math.min(limit, MeasureSpec.getSize(height));
                    height = MeasureSpec.makeMeasureSpec(max, MeasureSpec.AT_MOST);
                }
                super.onMeasure(width,height);
            }
        };
        scroll.addView(content);
        return scroll;
    }

    private static boolean hasScrollableChild(View v) {
        if (v instanceof ScrollView || v instanceof android.widget.AbsListView
                || v instanceof androidx.core.widget.NestedScrollView) return true;
        if (v instanceof ViewGroup) {
            ViewGroup group = (ViewGroup)v;
            for (int i = 0; i < group.getChildCount(); i++)
                if (hasScrollableChild(group.getChildAt(i))) return true;
        }
        return false;
    }
}
