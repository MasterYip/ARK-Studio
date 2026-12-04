package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.content.res.ColorStateList;
import android.graphics.Typeface;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.RippleDrawable;
import android.graphics.drawable.StateListDrawable;
import android.util.StateSet;
import android.text.InputType;
import android.text.TextUtils;
import android.util.TypedValue;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.widget.Button;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.content.ContextCompat;
import androidx.core.content.res.ResourcesCompat;

import com.masteryip.arkstudio.R;

/** Code-built view helpers with day/night colours and HarmonyOS Sans typography. */
public final class Ui {
    public static final int MATCH = ViewGroup.LayoutParams.MATCH_PARENT;
    public static final int WRAP = ViewGroup.LayoutParams.WRAP_CONTENT;
    private static volatile Typeface fontRegular;
    private static volatile Typeface fontMedium;
    private static volatile Typeface fontBold;

    private Ui() {
    }

    public static boolean isDark(Context c) {
        return (c.getResources().getConfiguration().uiMode
                & android.content.res.Configuration.UI_MODE_NIGHT_MASK)
                == android.content.res.Configuration.UI_MODE_NIGHT_YES;
    }

    public static Typeface regular(Context c) {
        Typeface cached = fontRegular;
        if (cached != null) return cached;
        Typeface loaded = loadFont(c, R.font.harmonyos_sans_regular, Typeface.NORMAL);
        fontRegular = loaded;
        return loaded;
    }

    public static Typeface medium(Context c) {
        Typeface cached = fontMedium;
        if (cached != null) return cached;
        Typeface base = regular(c);
        Typeface loaded = deriveWeight(base, 500, Typeface.NORMAL);
        fontMedium = loaded;
        return loaded;
    }

    public static Typeface bold(Context c) {
        Typeface cached = fontBold;
        if (cached != null) return cached;
        Typeface base = regular(c);
        Typeface loaded = deriveWeight(base, 700, Typeface.BOLD);
        fontBold = loaded;
        return loaded;
    }

    private static Typeface deriveWeight(Typeface base, int weight, int fallbackStyle) {
        try {
            if (android.os.Build.VERSION.SDK_INT >= 28 && base != null) {
                return Typeface.create(base, weight, false);
            }
            if (base != null) {
                return Typeface.create(base, fallbackStyle);
            }
        } catch (RuntimeException ignored) {
            // Unit tests without Android framework graphics fall back to default sans-serif.
        }
        return Typeface.create("sans-serif", fallbackStyle);
    }

    private static Typeface loadFont(Context c, int fontRes, int fallbackStyle) {
        try {
            Typeface tf = ResourcesCompat.getFont(c, fontRes);
            if (tf != null) return tf;
        } catch (RuntimeException ignored) {
            // Unit tests without Android resources fall back to system sans-serif.
        }
        return Typeface.create("sans-serif", fallbackStyle);
    }

    public static int color(Context c, int res) {
        return ContextCompat.getColor(c, res);
    }

    public static int bg(Context c) { return color(c, R.color.ark_bg); }
    public static int cardColor(Context c) { return color(c, R.color.ark_card); }
    public static int text(Context c) { return color(c, R.color.ark_text); }
    public static int muted(Context c) { return color(c, R.color.ark_muted); }
    public static int faint(Context c) { return color(c, R.color.ark_faint); }
    public static int border(Context c) { return color(c, R.color.ark_border); }
    public static int accent(Context c) { return color(c, R.color.ark_accent); }
    public static int accentSoft(Context c) { return color(c, R.color.ark_accent_soft); }
    /** Primary filled button/pill color aligned with the ARK prism logo (#2563EB light, #1D4ED8 dark). */
    public static int primaryBtn(Context c) { return color(c, R.color.ark_primary_btn); }
    public static int danger(Context c) { return color(c, R.color.ark_danger); }
    public static int dangerSoft(Context c) { return color(c, R.color.ark_danger_soft); }
    public static int ok(Context c) { return color(c, R.color.ark_ok); }
    public static int okSoft(Context c) { return color(c, R.color.ark_ok_soft); }
    public static int warn(Context c) { return color(c, R.color.ark_warn); }
    public static int warnSoft(Context c) { return color(c, R.color.ark_warn_soft); }
    public static int codeBg(Context c) { return color(c, R.color.ark_code_bg); }

    public static int dp(Context c, float value) {
        return Math.round(TypedValue.applyDimension(TypedValue.COMPLEX_UNIT_DIP, value,
                c.getResources().getDisplayMetrics()));
    }

    /** Crisp Desktop-Web-like hairline stroke width (~0.7dp, at least 1px) so borders never look clunky. */
    public static int hairline(Context c) {
        return Math.max(1, Math.round(c.getResources().getDisplayMetrics().density * 0.65f));
    }

    public static LinearLayout column(Context c) {
        LinearLayout layout = new LinearLayout(c);
        layout.setOrientation(LinearLayout.VERTICAL);
        return layout;
    }

    public static LinearLayout row(Context c) {
        LinearLayout layout = new LinearLayout(c);
        layout.setOrientation(LinearLayout.HORIZONTAL);
        layout.setGravity(Gravity.CENTER_VERTICAL);
        return layout;
    }

    public static LinearLayout.LayoutParams lp(int w, int h) {
        return new LinearLayout.LayoutParams(w, h);
    }

    public static LinearLayout.LayoutParams lp(int w, int h, float weight) {
        return new LinearLayout.LayoutParams(w, h, weight);
    }

    public static LinearLayout.LayoutParams margins(Context c, int w, int h, int l, int t, int r, int b) {
        LinearLayout.LayoutParams params = new LinearLayout.LayoutParams(w, h);
        params.setMargins(dp(c, l), dp(c, t), dp(c, r), dp(c, b));
        return params;
    }

    public static TextView label(Context c, CharSequence value, float sp, int color, boolean bold) {
        TextView view = new TextView(c);
        view.setText(value);
        view.setTextSize(TypedValue.COMPLEX_UNIT_SP, sp);
        view.setTextColor(color);
        view.setTypeface(bold ? bold(c) : regular(c));
        view.setIncludeFontPadding(false);
        view.setLineSpacing(0, 1.2f);
        return view;
    }

    public static TextView mediumLabel(Context c, CharSequence value, float sp, int color) {
        TextView view = label(c, value, sp, color, false);
        view.setTypeface(medium(c));
        return view;
    }

    public static TextView title(Context c, CharSequence value) {
        TextView view = label(c, value, 19, text(c), true);
        view.setLetterSpacing(-0.015f);
        return view;
    }

    public static TextView heading(Context c, CharSequence value) {
        TextView view = label(c, value, 14.5f, text(c), true);
        view.setLetterSpacing(-0.012f);
        view.setPadding(0, dp(c, 10), 0, dp(c, 4));
        return view;
    }

    public static TextView body(Context c, CharSequence value) {
        return label(c, value, 14, text(c), false);
    }

    public static TextView small(Context c, CharSequence value) {
        return label(c, value, 12, muted(c), false);
    }

    public static TextView oneLine(TextView view) {
        view.setSingleLine(true);
        view.setEllipsize(TextUtils.TruncateAt.END);
        return view;
    }

    public static GradientDrawable rounded(int fill, int stroke, Context c, int radiusDp) {
        GradientDrawable drawable = new GradientDrawable();
        drawable.setColor(fill);
        drawable.setCornerRadius(dp(c, radiusDp));
        if (stroke != 0) drawable.setStroke(hairline(c), stroke);
        return drawable;
    }

    public static GradientDrawable roundedCorners(int fill, int stroke, Context c,
                                                  float tlDp, float trDp, float brDp, float blDp) {
        GradientDrawable drawable = new GradientDrawable();
        drawable.setColor(fill);
        float tl = dp(c, tlDp), tr = dp(c, trDp), br = dp(c, brDp), bl = dp(c, blDp);
        drawable.setCornerRadii(new float[]{tl, tl, tr, tr, br, br, bl, bl});
        if (stroke != 0) drawable.setStroke(hairline(c), stroke);
        return drawable;
    }

    /** Rounded card with ripple when clickable. */
    public static LinearLayout card(Context c) {
        LinearLayout card = column(c);
        card.setBackground(rounded(cardColor(c), border(c), c, 10));
        card.setPadding(dp(c, 12), dp(c, 10), dp(c, 12), dp(c, 10));
        LinearLayout.LayoutParams params = lp(MATCH, WRAP);
        params.setMargins(0, dp(c, 4), 0, dp(c, 4));
        card.setLayoutParams(params);
        return card;
    }

    public static void clickable(View view, View.OnClickListener listener) {
        view.setOnClickListener(listener);
        view.setClickable(true);
        view.setFocusable(true);
        if (view.getBackground() != null) {
            view.setForeground(new RippleDrawable(ColorStateList.valueOf(0x282563eb), null,
                    view.getBackground()));
        }
    }

    /** Preserve the hue until its text meets the small-text contrast target. */
    static int legible(int foreground, int surface) {
        if (androidx.core.graphics.ColorUtils.calculateContrast(foreground, surface) >= 4.5) return foreground;
        int toward = androidx.core.graphics.ColorUtils.calculateLuminance(surface) > .179
                ? android.graphics.Color.BLACK : android.graphics.Color.WHITE;
        for (int i = 1; i <= 20; i++) {
            int mixed = androidx.core.graphics.ColorUtils.blendARGB(foreground, toward, i / 20f);
            if (androidx.core.graphics.ColorUtils.calculateContrast(mixed, surface) >= 4.5) return mixed;
        }
        return toward;
    }

    public static TextView chip(Context c, CharSequence value, int textColor, int fill) {
        int surface = androidx.core.graphics.ColorUtils.compositeColors(fill, bg(c));
        TextView view = label(c, value, 11, legible(textColor, surface), false);
        view.setTypeface(medium(c));
        view.setBackground(rounded(fill, 0, c, 999));
        view.setPadding(dp(c, 7), dp(c, 2.5f), dp(c, 7), dp(c, 2.5f));
        view.setSingleLine(true);
        LinearLayout.LayoutParams params = lp(WRAP, WRAP);
        params.setMargins(0, 0, dp(c, 6), 0);
        view.setLayoutParams(params);
        return view;
    }

    public static Button button(Context c, CharSequence value, boolean primary, boolean danger) {
        return control(c, value, primary, danger, false);
    }

    public static Button segment(Context c, CharSequence value, boolean selected) {
        Button button = control(c, value, false, false, selected);
        button.setSelected(selected);
        return button;
    }

    private static Button control(Context c, CharSequence value, boolean primary, boolean danger, boolean selected) {
        Button button = new Button(c);
        button.setText(value);
        styleButton(button, primary, danger, selected);
        return button;
    }

    public static void styleButton(Button button, boolean primary, boolean danger, boolean selected) {
        Context c = button.getContext();
        button.setAllCaps(false);
        button.setTextSize(TypedValue.COMPLEX_UNIT_SP, 13);
        button.setTypeface(medium(c));
        button.setMinHeight(dp(c, 44));
        button.setMinimumHeight(dp(c, 44));
        button.setMinWidth(0);
        button.setMinimumWidth(0);
        button.setIncludeFontPadding(false);
        button.setLetterSpacing(0);
        button.setBackgroundTintList(null);
        button.setStateListAnimator(null);
        int fill = primary ? (danger ? danger(c) : primaryBtn(c)) : selected ? accentSoft(c) : color(c, R.color.ark_modal);
        int stroke = primary ? 0 : selected ? accent(c) : danger ? danger(c) : border(c);
        int textColor = primary ? color(c, R.color.ark_on_accent) : (danger ? danger(c) : selected ? color(c, R.color.ark_link) : muted(c));
        if (primary) fill = legible(fill,textColor);
        else textColor = legible(textColor,fill);
        int[] disabled = {-android.R.attr.state_enabled};
        button.setTextColor(new ColorStateList(new int[][]{disabled, StateSet.WILD_CARD},
                new int[]{muted(c), textColor}));
        StateListDrawable background = new StateListDrawable();
        background.addState(disabled, rounded(codeBg(c), border(c), c, 7));
        background.addState(new int[]{android.R.attr.state_focused}, rounded(fill, accent(c), c, 7));
        background.addState(StateSet.WILD_CARD, new RippleDrawable(ColorStateList.valueOf(0x302563eb),
                rounded(fill, stroke, c, 7), null));
        // Keep the mobile Web's compact visual height inside a 44dp touch target, with comfortable
        // vertical breathing room when narrow screens wrap a button label onto two lines.
        int inset = dp(c, 4);
        button.setBackground(new android.graphics.drawable.InsetDrawable(background, dp(c, 1), inset, dp(c, 1), inset));
        button.setPadding(dp(c, 10), dp(c, 8), dp(c, 10), dp(c, 8));
    }

    /** Compact icon or icon+text button matching {@link #styleButton} across light/dark themes. */
    public static final class IconButton extends LinearLayout {
        private final ImageView icon;
        private final TextView text;
        private boolean primary;
        private boolean selectedState;
        private int minWidthOverrideDp;

        public IconButton(Context c, int iconRes, CharSequence label, CharSequence description,
                          boolean primary, boolean selected) {
            super(c);
            this.primary = primary;
            this.selectedState = selected;
            setOrientation(HORIZONTAL);
            setGravity(Gravity.CENTER);
            setClickable(true);
            setFocusable(true);
            setMinimumHeight(dp(c, 44));
            icon = new ImageView(c);
            icon.setScaleType(ImageView.ScaleType.FIT_CENTER);
            if (iconRes != 0) icon.setImageResource(iconRes);
            addView(icon);
            text = label(c, "", 12.5f, muted(c), false);
            text.setTypeface(medium(c));
            text.setSingleLine(true);
            text.setEllipsize(TextUtils.TruncateAt.END);
            addView(text, margins(c, WRAP, WRAP, 5, 0, 0, 0));
            setLabel(label);
            setDescription(description != null && description.length() > 0 ? description : label);
            super.setSelected(selected);
            applyVisuals();
        }

        public void setIcon(int iconRes) {
            if (iconRes != 0) {
                icon.setImageResource(iconRes);
                icon.setVisibility(VISIBLE);
            } else {
                icon.setVisibility(GONE);
            }
        }

        private boolean hasText;

        public void setLabel(CharSequence label) {
            Context c = getContext();
            hasText = label != null && label.length() > 0;
            text.setText(hasText ? label : "");
            text.setVisibility(hasText ? VISIBLE : GONE);
            int iconSize = dp(c, hasText ? 15 : 17);
            icon.setLayoutParams(lp(iconSize, iconSize));
            applyPadding();
            int minDp = minWidthOverrideDp > 0 ? minWidthOverrideDp : (hasText ? 40 : 38);
            setMinimumWidth(dp(c, minDp));
        }

        private void applyPadding() {
            Context c = getContext();
            int hPad = dp(c, hasText ? 11 : 8);
            int vPad = dp(c, 7);
            setPadding(hPad, vPad, hPad, vPad);
        }

        public void setMinWidthDp(int widthDp) {
            this.minWidthOverrideDp = widthDp;
            setMinimumWidth(dp(getContext(), widthDp));
        }

        public void setDescription(CharSequence description) {
            setContentDescription(description);
            setTooltipText(description);
        }

        @Override
        public void setSelected(boolean selected) {
            this.selectedState = selected;
            super.setSelected(selected);
            applyVisuals();
        }

        @Override
        public void setEnabled(boolean enabled) {
            super.setEnabled(enabled);
            applyVisuals();
        }

        private void applyVisuals() {
            Context c = getContext();
            boolean enabled = isEnabled();
            int fill = primary ? primaryBtn(c) : selectedState ? accentSoft(c) : color(c, R.color.ark_modal);
            int stroke = primary ? 0 : selectedState ? accent(c) : border(c);
            int fg = primary ? color(c, R.color.ark_on_accent)
                    : selectedState ? color(c, R.color.ark_link) : muted(c);
            if (primary) fill = legible(fill, fg);
            else fg = legible(fg, fill);
            int activeFg = enabled ? fg : muted(c);
            icon.setColorFilter(activeFg);
            text.setTextColor(activeFg);
            int[] disabled = {-android.R.attr.state_enabled};
            StateListDrawable bg = new StateListDrawable();
            bg.addState(disabled, rounded(codeBg(c), border(c), c, 7));
            bg.addState(new int[]{android.R.attr.state_focused}, rounded(fill, accent(c), c, 7));
            bg.addState(StateSet.WILD_CARD, new RippleDrawable(ColorStateList.valueOf(0x302563eb),
                    rounded(fill, stroke, c, 7), null));
            int inset = dp(c, 4);
            setBackground(new android.graphics.drawable.InsetDrawable(bg, dp(c, 1), inset, dp(c, 1), inset));
            // InsetDrawable resets View padding to its own insets; re-apply button padding after setBackground.
            applyPadding();
        }
    }

    public static IconButton iconButton(Context c, int iconRes, CharSequence label,
                                        CharSequence description, boolean primary, boolean selected) {
        return new IconButton(c, iconRes, label, description, primary, selected);
    }

    public static View verticalDivider(Context c, int heightDp) {
        View view = new View(c);
        view.setBackgroundColor(border(c));
        LinearLayout.LayoutParams params = lp(Math.max(1, dp(c, 1)), dp(c, heightDp));
        params.setMargins(dp(c, 5), 0, dp(c, 5), 0);
        view.setLayoutParams(params);
        return view;
    }

    public static EditText input(Context c, CharSequence hint, int type) {
        return input(new EditText(c),hint,type);
    }

    public static android.widget.AutoCompleteTextView autoCompleteInput(Context c, CharSequence hint) {
        return input(new android.widget.AutoCompleteTextView(c),hint,android.text.InputType.TYPE_CLASS_TEXT);
    }

    private static <T extends EditText> T input(T edit,CharSequence hint,int type) {
        Context c=edit.getContext();
        edit.setHint(hint);
        edit.setInputType(type);
        edit.setTypeface(regular(c));
        edit.setTextSize(TypedValue.COMPLEX_UNIT_SP, 15);
        edit.setTextColor(text(c));
        edit.setHintTextColor(faint(c));
        StateListDrawable outline = new StateListDrawable();
        int fill = color(c, R.color.ark_input);
        outline.addState(new int[]{android.R.attr.state_focused}, rounded(fill, accent(c), c, 7));
        outline.addState(StateSet.WILD_CARD, rounded(fill, color(c, R.color.ark_input_border), c, 7));
        edit.setBackgroundTintList(null);
        edit.setBackground(outline);
        edit.setPadding(dp(c, 12), dp(c, 10), dp(c, 12), dp(c, 10));
        LinearLayout.LayoutParams params = lp(MATCH, WRAP);
        params.setMargins(0, dp(c, 4), 0, dp(c, 8));
        edit.setLayoutParams(params);
        return edit;
    }

    public static EditText multiline(Context c, CharSequence hint) {
        return multiline(new EditText(c),hint);
    }

    public static EditText multiline(EditText edit,CharSequence hint) {
        input(edit, hint, InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE
                | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        edit.setMinLines(2);
        edit.setMaxLines(6);
        edit.setGravity(Gravity.TOP | Gravity.START);
        return edit;
    }

    /** Horizontal usage bar with an optional highlighted (owned) share. */
    public static View bar(Context c, double totalPct, double ownedPct, int color) {
        FrameLayout frame = new FrameLayout(c);
        frame.setBackground(rounded(color(c, R.color.ark_track), 0, c, 999));
        LinearLayout.LayoutParams frameParams = lp(MATCH, dp(c, 8));
        frameParams.setMargins(0, dp(c, 4), 0, dp(c, 4));
        frame.setLayoutParams(frameParams);
        LinearLayout fill = row(c);
        View used = new View(c);
        used.setBackground(rounded(color, 0, c, 999));
        float total = (float) Math.max(0, Math.min(100, totalPct));
        float owned = (float) Math.max(0, Math.min(total, ownedPct));
        View ownedView = new View(c);
        ownedView.setBackground(rounded(accent(c), 0, c, 999));
        fill.addView(ownedView, lp(0, MATCH, owned));
        fill.addView(used, lp(0, MATCH, total - owned));
        fill.addView(new View(c), lp(0, MATCH, 100 - total));
        frame.addView(fill, new FrameLayout.LayoutParams(MATCH, MATCH));
        return frame;
    }

    public static View divider(Context c) {
        View view = new View(c);
        view.setBackgroundColor(border(c));
        view.setLayoutParams(lp(MATCH, Math.max(1, dp(c, 1) / 2)));
        return view;
    }

    public static View space(Context c, int heightDp) {
        View view = new View(c);
        view.setLayoutParams(lp(1, dp(c, heightDp)));
        return view;
    }

    public static int statusColor(Context c, String status) {
        switch (status == null ? "" : status) {
            case "running": case "active": case "starting": return accent(c);
            case "idle": case "review": case "queued": case "stopping": return warn(c);
            case "errored": case "blocked": case "failed": return danger(c);
            case "done": case "completed": case "stopped": case "succeeded": return ok(c);
            default: return muted(c);
        }
    }

    public static int statusSoft(Context c, String status) {
        switch (status == null ? "" : status) {
            case "running": case "active": case "starting": return accentSoft(c);
            case "idle": case "review": case "queued": case "stopping": return warnSoft(c);
            case "errored": case "blocked": case "failed": return dangerSoft(c);
            case "done": case "completed": case "stopped": case "succeeded": return okSoft(c);
            default: return color(c, R.color.ark_code_bg);
        }
    }

    /** Semantic foreground color per ARK unit type, aligned with Desktop Web dom.js typeColor(). */
    public static int typeColor(Context c, String type) {
        boolean dark = isDark(c);
        switch (type == null ? "" : type.toLowerCase(java.util.Locale.ROOT)) {
            case "task": case "plan": return accent(c);
            case "idea": case "hypothesis": return dark ? 0xFFA78BFA : 0xFF7C3AED;
            case "decision": case "question": return warn(c);
            case "artifact": case "result": case "finding": case "experiment": return ok(c);
            case "note": case "method": case "reference": case "source": return dark ? 0xFF22D3EE : 0xFF0891B2;
            case "topic": case "branch": return dark ? 0xFF818CF8 : 0xFF4F46E5;
            case "issue": case "blocker": case "risk": return danger(c);
            default: return muted(c);
        }
    }

    /** Soft pill background matching {@link #typeColor(Context, String)} in light & dark themes. */
    public static int typeSoft(Context c, String type) {
        boolean dark = isDark(c);
        int fg = typeColor(c, type);
        if (fg == muted(c)) return codeBg(c);
        return androidx.core.graphics.ColorUtils.setAlphaComponent(fg, dark ? 44 : 26);
    }

    /** Semantic color for unit importance/priority badges (critical/high/medium/low). */
    public static int importanceColor(Context c, String importance) {
        switch (importance == null ? "" : importance.toLowerCase(java.util.Locale.ROOT)) {
            case "critical": case "urgent": case "p0": return danger(c);
            case "high": case "p1": return warn(c);
            case "medium": case "normal": case "p2": return accent(c);
            default: return muted(c);
        }
    }

    public static int importanceSoft(Context c, String importance) {
        switch (importance == null ? "" : importance.toLowerCase(java.util.Locale.ROOT)) {
            case "critical": case "urgent": case "p0": return dangerSoft(c);
            case "high": case "p1": return warnSoft(c);
            case "medium": case "normal": case "p2": return accentSoft(c);
            default: return codeBg(c);
        }
    }

    // ------------------------------------------------------ unread badges

    /** Compact 15dp rounded pill (9.5sp bold) for unread/open counts; hidden by default. */
    public static TextView badgePill(Context c) {
        TextView pill = label(c, "", 9.5f, android.graphics.Color.WHITE, true);
        pill.setGravity(Gravity.CENTER);
        pill.setSingleLine(true);
        pill.setIncludeFontPadding(false);
        pill.setMinHeight(dp(c, 15));
        pill.setMinWidth(dp(c, 15));
        pill.setPadding(dp(c, 4), 0, dp(c, 4), 0);
        pill.setVisibility(View.GONE);
        return pill;
    }

    /** Updates a {@link #badgePill(Context)} text, fill, foreground color and visibility. */
    public static void styleBadgePill(TextView pill, CharSequence text, int fillColor, int textColor) {
        if (pill == null) return;
        if (text == null || text.length() == 0) {
            pill.setText("");
            pill.setVisibility(View.GONE);
            return;
        }
        Context c = pill.getContext();
        pill.setText(text);
        pill.setTextColor(textColor);
        pill.setBackground(rounded(fillColor, 0, c, 999));
        pill.setVisibility(View.VISIBLE);
    }

    /** 7dp circle unread dot, or a crisp hollow ring when {@code ring == true} (waiting sessions). */
    public static View unreadDot(Context c, int color, boolean ring) {
        View dot = new View(c);
        GradientDrawable d = new GradientDrawable();
        d.setShape(GradientDrawable.OVAL);
        if (ring) {
            d.setColor(android.graphics.Color.TRANSPARENT);
            d.setStroke(Math.max(2, dp(c, 1.8f)), color);
        } else {
            d.setColor(color);
        }
        dot.setBackground(d);
        int size = dp(c, 7);
        LinearLayout.LayoutParams params = lp(size, size);
        params.setMargins(0, 0, dp(c, 6), 0);
        dot.setLayoutParams(params);
        return dot;
    }

    /** Top-bar or toolbar icon action paired with a live overlay badge pill. */
    public static final class BadgedIcon {
        public final FrameLayout container;
        public final ImageView icon;
        public final TextView badge;

        public BadgedIcon(FrameLayout container, ImageView icon, TextView badge) {
            this.container = container;
            this.icon = icon;
            this.badge = badge;
        }
    }

    /** Builds an icon action wrapped in a {@link FrameLayout} with a top-end {@link #badgePill}. */
    public static BadgedIcon iconActionWithBadge(Context c, int iconRes, CharSequence description,
                                                 boolean compact, View.OnClickListener listener) {
        FrameLayout frame = new FrameLayout(c);
        frame.setClipChildren(false);
        frame.setClipToPadding(false);
        frame.setContentDescription(description);
        frame.setTooltipText(description);

        ImageView icon = new ImageView(c);
        icon.setImageResource(iconRes);
        icon.setColorFilter(compact ? muted(c) : text(c));
        int inset = dp(c, compact ? 7 : 10);
        int vertical = dp(c, compact ? 13 : 10);
        icon.setPadding(inset, vertical, inset, vertical);
        frame.addView(icon, new FrameLayout.LayoutParams(MATCH, MATCH, Gravity.CENTER));

        TextView badge = badgePill(c);
        FrameLayout.LayoutParams badgeLp = new FrameLayout.LayoutParams(WRAP, dp(c, 15), Gravity.TOP | Gravity.END);
        badgeLp.setMargins(0, dp(c, 5), dp(c, 1), 0);
        frame.addView(badge, badgeLp);

        clickable(frame, listener);
        return new BadgedIcon(frame, icon, badge);
    }
}
