/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.app.Activity;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.HapticFeedbackConstants;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;
import android.widget.Toast;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.R;

import java.util.ArrayList;
import java.util.List;
import java.util.function.Consumer;
import java.util.function.IntConsumer;

/**
 * Unified native bottom action sheet (phone bottom-docked 18dp rounded sheet / tablet centered
 * card, maxWidth 420dp) used across all long-press context menus (T-0258).
 *
 * <p>The {@link Item} model and {@link #groupItems(List)} helper are pure Java so menu construction
 * can be unit-tested on the JVM without Android Dialog rendering.
 */
public final class ActionSheet {
    private ActionSheet() {}

    /** Pure-Java menu item descriptor. */
    public static final class Item {
        public final String id;
        public final String label;
        public final String subtitle;
        public final String badge;
        public final int dotColor;
        public final int iconRes;
        public final boolean danger;
        public final int group;
        public final boolean enabled;
        public final Runnable action;

        public Item(
                String id,
                String label,
                int iconRes,
                boolean danger,
                int group,
                boolean enabled,
                Runnable action) {
            this(id, label, "", "", 0, iconRes, danger, group, enabled, action);
        }

        public Item(
                String id,
                String label,
                String subtitle,
                String badge,
                int iconRes,
                boolean danger,
                int group,
                boolean enabled,
                Runnable action) {
            this(id, label, subtitle, badge, 0, iconRes, danger, group, enabled, action);
        }

        public Item(
                String id,
                String label,
                String subtitle,
                String badge,
                int dotColor,
                int iconRes,
                boolean danger,
                int group,
                boolean enabled,
                Runnable action) {
            this.id = id == null ? "" : id;
            this.label = label == null ? "" : label;
            this.subtitle = subtitle == null ? "" : subtitle;
            this.badge = badge == null ? "" : badge;
            this.dotColor = dotColor;
            this.iconRes = iconRes;
            this.danger = danger;
            this.group = group;
            this.enabled = enabled;
            this.action = action;
        }

        public static Item of(String id, String label, int iconRes, int group, Runnable action) {
            return new Item(id, label, "", "", 0, iconRes, false, group, true, action);
        }

        public static Item danger(String id, String label, int iconRes, int group, Runnable action) {
            return new Item(id, label, "", "", 0, iconRes, true, group, true, action);
        }

        public Item withLabel(String nextLabel) {
            return new Item(id, nextLabel, subtitle, badge, dotColor, iconRes, danger, group, enabled, action);
        }

        public Item withSubtitle(String nextSubtitle) {
            return new Item(id, label, nextSubtitle, badge, dotColor, iconRes, danger, group, enabled, action);
        }

        public Item withBadge(String nextBadge) {
            return new Item(id, label, subtitle, nextBadge, dotColor, iconRes, danger, group, enabled, action);
        }

        public Item withDot(int nextDotColor) {
            return new Item(id, label, subtitle, badge, nextDotColor, iconRes, danger, group, enabled, action);
        }

        public Item withIcon(int nextIconRes) {
            return new Item(id, label, subtitle, badge, dotColor, nextIconRes, danger, group, enabled, action);
        }

        public Item withGroup(int nextGroup) {
            return new Item(id, label, subtitle, badge, dotColor, iconRes, danger, nextGroup, enabled, action);
        }

        public Item withEnabled(boolean nextEnabled) {
            return new Item(id, label, subtitle, badge, dotColor, iconRes, danger, group, nextEnabled, action);
        }

        public Item withAction(Runnable nextAction) {
            return new Item(id, label, subtitle, badge, dotColor, iconRes, danger, group, enabled, nextAction);
        }
    }

    /** Optional colored header pill shown above the sheet title. */
    public static final class Pill {
        public final String label;
        public final int fgColor;
        public final int bgColor;
        public final boolean monospace;

        public Pill(String label, int fgColor, int bgColor, boolean monospace) {
            this.label = label == null ? "" : label;
            this.fgColor = fgColor;
            this.bgColor = bgColor;
            this.monospace = monospace;
        }
    }

    /**
     * Partitions items into ordered visual groups separated by hairline dividers whenever an
     * item's {@link Item#group} differs from the previous item's group. Pure Java.
     */
    public static List<List<Item>> groupItems(List<Item> items) {
        List<List<Item>> groups = new ArrayList<>();
        if (items == null || items.isEmpty()) return groups;
        List<Item> current = null;
        int prevGroup = Integer.MIN_VALUE;
        for (Item item : items) {
            if (item == null) continue;
            if (current == null || item.group != prevGroup) {
                current = new ArrayList<>();
                groups.add(current);
                prevGroup = item.group;
            }
            current.add(item);
        }
        return groups;
    }

    /**
     * Binds a consistent long-press gesture with haptic feedback, returning {@code true} so a
     * regular click is never triggered on long-press.
     */
    public static void bindLongPress(View view, Runnable onLongPress) {
        if (view == null || onLongPress == null) return;
        view.setLongClickable(true);
        view.setOnLongClickListener(v -> {
            v.performHapticFeedback(HapticFeedbackConstants.LONG_PRESS);
            onLongPress.run();
            return true;
        });
    }

    /** Copies plain text to the system clipboard safely. */
    public static boolean copyToClipboard(Context c, String label, String value) {
        if (c == null || value == null || value.isEmpty()) return false;
        ClipboardManager clipboard =
                (ClipboardManager) c.getSystemService(Context.CLIPBOARD_SERVICE);
        if (clipboard == null) return false;
        clipboard.setPrimaryClip(ClipData.newPlainText(label == null ? "ARK" : label, value));
        return true;
    }

    private static final class CopyRun implements Runnable, View.OnClickListener {
        private final Context ctx;
        private final String label, value;
        private final CharSequence toast;
        CopyRun(Context c, String l, String v, CharSequence t) { ctx = c; label = l; value = v; toast = t; }
        @Override public void run() {
            if (copyToClipboard(ctx, label, value) && toast != null && toast.length() > 0)
                Toast.makeText(ctx, toast, Toast.LENGTH_SHORT).show();
        }
        @Override public void onClick(View v) { run(); }
    }

    /** Returns a zero-lambda {@link Runnable} that copies {@code value} and optionally shows a toast. */
    public static Runnable copyAction(Context c, String label, String value, CharSequence toast) {
        return new CopyRun(c, label, value, toast);
    }

    public static Builder with(Context context) {
        return new Builder(context);
    }

    /** Zero-boilerplate action sheet picker for a simple list of labels. */
    public static AppCompatDialog pick(
            Context c, CharSequence title, CharSequence[] labels, IntConsumer onPick) {
        return pick(c, title, null, labels, onPick);
    }

    /** Zero-boilerplate action sheet picker using a string resource title. */
    public static AppCompatDialog pick(
            Context c, int titleRes, CharSequence[] labels, IntConsumer onPick) {
        return pick(c, c == null ? null : c.getText(titleRes), null, labels, onPick);
    }

    /** Zero-boilerplate action sheet picker with optional subtitle. */
    public static AppCompatDialog pick(
            Context c,
            CharSequence title,
            CharSequence subtitle,
            CharSequence[] labels,
            IntConsumer onPick) {
        return choose(c, title, subtitle, labels, -1, onPick);
    }

    /** Zero-boilerplate single-choice action sheet highlighting {@code checkedIndex} with a ✓ badge. */
    public static AppCompatDialog choose(
            Context c,
            CharSequence title,
            CharSequence[] labels,
            int checkedIndex,
            IntConsumer onPick) {
        return choose(c, title, null, labels, checkedIndex, onPick);
    }

    /** Zero-boilerplate single-choice action sheet using a string resource title. */
    public static AppCompatDialog choose(
            Context c, int titleRes, CharSequence[] labels, int checkedIndex, IntConsumer onPick) {
        return choose(c, c == null ? null : c.getText(titleRes), null, labels, checkedIndex, onPick);
    }

    /** Zero-boilerplate single-choice action sheet with optional subtitle and ✓ badge. */
    public static AppCompatDialog choose(
            Context c,
            CharSequence title,
            CharSequence subtitle,
            CharSequence[] labels,
            int checkedIndex,
            IntConsumer onPick) {
        if (c == null || labels == null || labels.length == 0) return null;
        Builder b = with(c);
        if (title != null && title.length() > 0) b.title(title.toString());
        if (subtitle != null && subtitle.length() > 0) b.subtitle(subtitle.toString());
        for (int i = 0; i < labels.length; i++) {
            final int index = i;
            CharSequence raw = labels[i];
            String text = raw == null ? "" : raw.toString();
            Item item =
                    Item.of(
                            "opt_" + index,
                            text,
                            0,
                            0,
                            () -> {
                                if (onPick != null) onPick.accept(index);
                            });
            if (index == checkedIndex) {
                item = item.withBadge("✓");
            }
            b.add(item);
        }
        return b.show();
    }

    /** Modern multi-choice action sheet with toggleable ✓ rows and bottom action footer. */
    public static AppCompatDialog multiChoose(
            Context c,
            CharSequence title,
            CharSequence[] labels,
            boolean[] initialChecked,
            CharSequence resetLabel,
            Runnable onReset,
            Consumer<boolean[]> onConfirm) {
        if (c == null || labels == null || labels.length == 0) return null;
        if (c instanceof Activity) {
            Activity act = (Activity) c;
            if (act.isFinishing() || act.isDestroyed()) return null;
        }
        boolean[] state = new boolean[labels.length];
        if (initialChecked != null) {
            System.arraycopy(
                    initialChecked, 0, state, 0, Math.min(initialChecked.length, state.length));
        }

        AppCompatDialog sheet = new AppCompatDialog(c);
        sheet.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        boolean phoneSheet = c.getResources().getDisplayMetrics().widthPixels < Ui.dp(c, 600);
        LinearLayout container = createSheetContainer(c, phoneSheet);

        if (title != null && title.length() > 0) {
            TextView titleView =
                    Ui.oneLine(Ui.label(c, title.toString(), 14.5f, Ui.text(c), true));
            container.addView(titleView, Ui.margins(c, Ui.MATCH, Ui.WRAP, 4, 0, 4, 8));
            container.addView(
                    Ui.divider(c), Ui.margins(c, Ui.MATCH, Ui.hairline(c), 0, 2, 0, 4));
        }

        ScrollView scroll = createCappedScrollView(c, 0.60f);
        LinearLayout list = Ui.column(c);
        scroll.addView(list);
        container.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));

        for (int i = 0; i < labels.length; i++) {
            final int index = i;
            String text = labels[i] == null ? "" : labels[i].toString();
            LinearLayout row = Ui.row(c);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setMinimumHeight(Ui.dp(c, 46));
            row.setPadding(Ui.dp(c, 10), Ui.dp(c, 7), Ui.dp(c, 10), Ui.dp(c, 7));

            TextView labelView = Ui.oneLine(Ui.mediumLabel(c, text, 14, Ui.text(c)));
            row.addView(labelView, Ui.lp(0, Ui.WRAP, 1));

            TextView checkView = Ui.label(c, "✓", 15, Ui.accent(c), true);
            row.addView(checkView, Ui.margins(c, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));

            Runnable applyVisual =
                    () -> {
                        boolean on = state[index];
                        row.setBackground(
                                Ui.rounded(
                                        on ? Ui.accentSoft(c) : Color.TRANSPARENT, 0, c, 10));
                        labelView.setTextColor(on ? Ui.accent(c) : Ui.text(c));
                        checkView.setVisibility(on ? View.VISIBLE : View.INVISIBLE);
                    };
            applyVisual.run();
            Ui.clickable(
                    row,
                    v -> {
                        state[index] = !state[index];
                        applyVisual.run();
                    });
            list.addView(row, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 1, 0, 1));
        }

        container.addView(Ui.divider(c), Ui.margins(c, Ui.MATCH, Ui.hairline(c), 0, 6, 0, 8));
        LinearLayout footer = Ui.row(c);
        footer.setGravity(Gravity.END | Gravity.CENTER_VERTICAL);
        if (resetLabel != null && resetLabel.length() > 0 && onReset != null) {
            TextView resetBtn = Ui.button(c, resetLabel, false, false);
            resetBtn.setOnClickListener(
                    v -> {
                        sheet.dismiss();
                        onReset.run();
                    });
            footer.addView(resetBtn, Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
            View spacer = new View(c);
            footer.addView(spacer, Ui.lp(0, 1, 1));
        }
        TextView cancelBtn = Ui.button(c, c.getString(android.R.string.cancel), false, false);
        cancelBtn.setOnClickListener(Async.dismiss(sheet));
        footer.addView(cancelBtn, Ui.margins(c, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        TextView okBtn = Ui.button(c, c.getString(android.R.string.ok), true, false);
        okBtn.setOnClickListener(
                v -> {
                    sheet.dismiss();
                    if (onConfirm != null) onConfirm.accept(state);
                });
        footer.addView(okBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        container.addView(footer, Ui.margins(c, Ui.MATCH, Ui.WRAP, 4, 0, 4, 0));

        presentSheet(c, sheet, container, phoneSheet);
        return sheet;
    }

    private static LinearLayout createSheetContainer(Context context, boolean phoneSheet) {
        LinearLayout container = Ui.column(context);
        if (phoneSheet) {
            GradientDrawable bg = new GradientDrawable();
            bg.setColor(Ui.color(context, R.color.ark_modal));
            float r = Ui.dp(context, 18);
            bg.setCornerRadii(new float[] {r, r, r, r, 0, 0, 0, 0});
            bg.setStroke(Ui.hairline(context), Ui.border(context));
            container.setBackground(bg);
            container.setPadding(
                    Ui.dp(context, 12), Ui.dp(context, 8), Ui.dp(context, 12), Ui.dp(context, 18));
        } else {
            container.setBackground(
                    Ui.rounded(
                            Ui.color(context, R.color.ark_modal), Ui.border(context), context, 18));
            container.setPadding(
                    Ui.dp(context, 12), Ui.dp(context, 8), Ui.dp(context, 12), Ui.dp(context, 14));
        }

        // Drag handle bar
        View grip = new View(context);
        grip.setBackground(Ui.rounded(Ui.border(context), 0, context, 8));
        LinearLayout.LayoutParams gripLp = Ui.lp(Ui.dp(context, 36), Ui.dp(context, 4));
        gripLp.gravity = Gravity.CENTER_HORIZONTAL;
        gripLp.setMargins(0, Ui.dp(context, 2), 0, Ui.dp(context, 10));
        container.addView(grip, gripLp);
        return container;
    }

    private static ScrollView createCappedScrollView(Context context, float maxHeightRatio) {
        return new ScrollView(context) {
            @Override
            protected void onMeasure(int widthSpec, int heightSpec) {
                int maxH =
                        Math.round(
                                context.getResources().getDisplayMetrics().heightPixels
                                        * maxHeightRatio);
                if (MeasureSpec.getMode(heightSpec) != MeasureSpec.UNSPECIFIED) {
                    maxH = Math.min(maxH, MeasureSpec.getSize(heightSpec));
                }
                super.onMeasure(
                        widthSpec, MeasureSpec.makeMeasureSpec(maxH, MeasureSpec.AT_MOST));
            }
        };
    }

    private static void presentSheet(
            Context context, AppCompatDialog sheet, View container, boolean phoneSheet) {
        sheet.setContentView(container);
        sheet.setCanceledOnTouchOutside(true);
        sheet.setCancelable(true);
        if (sheet.getWindow() != null) sheet.getWindow().setWindowAnimations(0);
        sheet.show();
        Window window = sheet.getWindow();
        if (window != null) {
            int width = context.getResources().getDisplayMetrics().widthPixels;
            int sheetWidth =
                    phoneSheet ? width : Math.min(width - Ui.dp(context, 32), Ui.dp(context, 420));
            window.setLayout(sheetWidth, WindowManager.LayoutParams.WRAP_CONTENT);
            window.setGravity(phoneSheet ? Gravity.BOTTOM : Gravity.CENTER);
            window.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
        }
    }

    public static final class Builder {
        private final Context context;
        private String title = "";
        private String subtitle = "";
        private final List<Pill> pills = new ArrayList<>();
        private final List<Item> items = new ArrayList<>();

        private Builder(Context context) {
            this.context = context;
        }

        public Builder title(String title) {
            this.title = title == null ? "" : title;
            return this;
        }

        public Builder title(int titleRes) {
            this.title = context == null ? "" : context.getString(titleRes);
            return this;
        }

        public Builder subtitle(String subtitle) {
            this.subtitle = subtitle == null ? "" : subtitle;
            return this;
        }

        public Builder pill(String label, int fgColor, int bgColor, boolean monospace) {
            if (label != null && !label.isEmpty()) {
                pills.add(new Pill(label, fgColor, bgColor, monospace));
            }
            return this;
        }

        public Builder add(Item item) {
            if (item != null) items.add(item);
            return this;
        }

        public Builder addAll(List<Item> list) {
            if (list != null) {
                for (Item item : list) {
                    if (item != null) items.add(item);
                }
            }
            return this;
        }

        public AppCompatDialog show() {
            if (context == null || items.isEmpty()) return null;
            if (context instanceof Activity) {
                Activity act = (Activity) context;
                if (act.isFinishing() || act.isDestroyed()) return null;
            }
            List<List<Item>> groups = groupItems(items);
            if (groups.isEmpty()) return null;

            AppCompatDialog sheet = new AppCompatDialog(context);
            sheet.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

            boolean phoneSheet =
                    context.getResources().getDisplayMetrics().widthPixels < Ui.dp(context, 600);
            LinearLayout container = createSheetContainer(context, phoneSheet);

            // Optional header (pills, title, subtitle)
            boolean hasHeader = !pills.isEmpty() || !title.isEmpty() || !subtitle.isEmpty();
            if (!pills.isEmpty()) {
                LinearLayout pillRow = Ui.row(context);
                for (Pill p : pills) {
                    TextView chip = Ui.chip(context, p.label, p.fgColor, p.bgColor);
                    if (p.monospace) chip.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
                    pillRow.addView(chip);
                }
                container.addView(pillRow, Ui.margins(context, Ui.MATCH, Ui.WRAP, 4, 0, 4, 4));
            }
            if (!title.isEmpty()) {
                TextView titleView = Ui.oneLine(Ui.label(context, title, 14.5f, Ui.text(context), true));
                container.addView(
                        titleView,
                        Ui.margins(context, Ui.MATCH, Ui.WRAP, 4, 0, 4, subtitle.isEmpty() ? 8 : 2));
            }
            if (!subtitle.isEmpty()) {
                TextView subView = Ui.oneLine(Ui.small(context, subtitle));
                container.addView(subView, Ui.margins(context, Ui.MATCH, Ui.WRAP, 4, 0, 4, 8));
            }
            if (hasHeader) {
                container.addView(
                        Ui.divider(context),
                        Ui.margins(context, Ui.MATCH, Ui.hairline(context), 0, 2, 0, 4));
            }

            // Scrollable grouped item list capped at ~72% of viewport height
            ScrollView scroll = createCappedScrollView(context, 0.72f);
            LinearLayout list = Ui.column(context);
            scroll.addView(list);
            container.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));

            for (int g = 0; g < groups.size(); g++) {
                if (g > 0) {
                    list.addView(
                            Ui.divider(context),
                            Ui.margins(context, Ui.MATCH, Ui.hairline(context), 4, 4, 4, 4));
                }
                for (Item item : groups.get(g)) {
                    list.addView(buildRow(context, sheet, item), Ui.margins(context, Ui.MATCH, Ui.WRAP, 0, 1, 0, 1));
                }
            }

            presentSheet(context, sheet, container, phoneSheet);
            return sheet;
        }

        private static View buildRow(Context c, AppCompatDialog sheet, Item item) {
            LinearLayout row = Ui.row(c);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setMinimumHeight(Ui.dp(c, 46));
            row.setPadding(Ui.dp(c, 10), Ui.dp(c, 7), Ui.dp(c, 10), Ui.dp(c, 7));

            boolean active = "✓".equals(item.badge);
            row.setBackground(
                    Ui.rounded(active ? Ui.accentSoft(c) : Color.TRANSPARENT, 0, c, 10));

            int fgColor = item.danger ? Ui.danger(c) : (active ? Ui.accent(c) : Ui.text(c));
            int iconTint = item.danger ? Ui.danger(c) : (active ? Ui.accent(c) : Ui.muted(c));

            if (item.iconRes != 0) {
                ImageView icon = new ImageView(c);
                icon.setImageResource(item.iconRes);
                icon.setColorFilter(iconTint);
                row.addView(icon, Ui.margins(c, Ui.dp(c, 18), Ui.dp(c, 18), 0, 0, 12, 0));
            }

            LinearLayout textCol = Ui.column(c);
            TextView label = Ui.oneLine(Ui.mediumLabel(c, item.label, 14, fgColor));
            textCol.addView(label);
            if (!item.subtitle.isEmpty()) {
                TextView sub = Ui.oneLine(Ui.label(c, item.subtitle, 11.5f, Ui.muted(c), false));
                textCol.addView(sub, Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
            }
            row.addView(textCol, Ui.lp(0, Ui.WRAP, 1));

            if (item.dotColor != 0) {
                View dot = new View(c);
                GradientDrawable dotBg = new GradientDrawable();
                dotBg.setShape(GradientDrawable.OVAL);
                dotBg.setColor(item.dotColor);
                dot.setBackground(dotBg);
                row.addView(dot, Ui.margins(c, Ui.dp(c, 8), Ui.dp(c, 8), 8, 0, 2, 0));
            }
            if (!item.badge.isEmpty()) {
                if (active) {
                    TextView check = Ui.label(c, "✓", 15, Ui.accent(c), true);
                    row.addView(check, Ui.margins(c, Ui.WRAP, Ui.WRAP, 8, 0, 2, 0));
                } else {
                    TextView badge =
                            Ui.chip(
                                    c,
                                    item.badge,
                                    item.danger ? Ui.danger(c) : Ui.muted(c),
                                    item.danger ? Ui.dangerSoft(c) : Ui.codeBg(c));
                    row.addView(badge, Ui.margins(c, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
                }
            }

            if (item.enabled) {
                Ui.clickable(
                        row,
                        v -> {
                            sheet.dismiss();
                            if (item.action != null) item.action.run();
                        });
            } else {
                row.setAlpha(0.42f);
                row.setEnabled(false);
            }
            return row;
        }
    }
}
