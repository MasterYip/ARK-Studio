package com.masteryip.arkstudio;

import android.text.InputType;
import android.text.TextUtils;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.SeekBar;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDelegate;
import androidx.core.os.LocaleListCompat;

import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;

/** Personal -> Appearance: Display & reading, Interface theme / palette, and Home filter. */
final class SettingsAppearanceSection {
    private static final String[] PALETTE_KEYS = {
        "accent", "accent2", "accent_soft", "background", "surface", "text", "muted", "line",
        "success", "warning", "danger"
    };
    private static final String[] EDIT_KEYS = {
        "accent", "accent2", "background", "surface", "text", "muted", "line", "success", "warning",
        "danger"
    };
    private static final int[] EDIT_LABELS = {
        R.string.setp_palette_accent,
        R.string.setp_palette_accent2,
        R.string.setp_palette_bg,
        R.string.setp_palette_surface,
        R.string.setp_palette_text,
        R.string.setp_palette_muted,
        R.string.setp_palette_line,
        R.string.setp_palette_success,
        R.string.setp_palette_warning,
        R.string.setp_palette_danger
    };
    private static final String[] LIGHT_PRESETS = {
        "ark-light", "indigo-light", "forest-light", "sunset-light", "mono-light"
    };
    private static final String[] DARK_PRESETS = {"ark", "indigo", "forest", "sunset", "mono"};
    private static final Map<String, String[]> PRESETS = new LinkedHashMap<>();

    static {
        PRESETS.put(
                "ark-light",
                new String[] {
                    "#2563eb", "#1d4ed8", "#eaf1ff", "#f5f6f8", "#ffffff", "#1a2231", "#5b6474",
                    "#d6dce5", "#047857", "#b45309", "#dc2626"
                });
        PRESETS.put(
                "indigo-light",
                new String[] {
                    "#4f46e5", "#6d28d9", "#eeecff", "#f6f5fb", "#ffffff", "#24213b", "#625c7b",
                    "#dcd8eb", "#047857", "#b45309", "#be123c"
                });
        PRESETS.put(
                "forest-light",
                new String[] {
                    "#047857", "#0f766e", "#e1f3ec", "#f3f8f5", "#ffffff", "#172c24", "#536c60",
                    "#d1e0d7", "#047857", "#b45309", "#b91c1c"
                });
        PRESETS.put(
                "sunset-light",
                new String[] {
                    "#c2410c", "#9a3412", "#fff0e5", "#fbf6f3", "#ffffff", "#35251f", "#765e52",
                    "#e6d8cf", "#047857", "#b45309", "#b91c1c"
                });
        PRESETS.put(
                "mono-light",
                new String[] {
                    "#475569", "#334155", "#e8ecf0", "#f6f7f8", "#ffffff", "#20252c", "#59616c",
                    "#d5d9de", "#047857", "#a16207", "#b91c1c"
                });
        PRESETS.put(
                "ark",
                new String[] {
                    "#3b82f6", "#60a5fa", "#172554", "#0f141c", "#1d2532", "#e8eef6", "#93a2b6",
                    "#273243", "#34d399", "#f59e0b", "#ef4444"
                });
        PRESETS.put(
                "indigo",
                new String[] {
                    "#6366f1", "#a78bfa", "#211a4d", "#101222", "#1c1f36", "#ecebff", "#a5a3c4",
                    "#303456", "#34d399", "#fbbf24", "#fb7185"
                });
        PRESETS.put(
                "forest",
                new String[] {
                    "#10b981", "#6ee7b7", "#062e25", "#0d1714", "#172722", "#e7f7ef", "#94b8a8",
                    "#28443a", "#34d399", "#f59e0b", "#f87171"
                });
        PRESETS.put(
                "sunset",
                new String[] {
                    "#f97316", "#fbbf24", "#451a03", "#1a1110", "#2a1b18", "#fff1e8", "#c4a294",
                    "#4a2d24", "#34d399", "#fbbf24", "#ef4444"
                });
        PRESETS.put(
                "mono",
                new String[] {
                    "#94a3b8", "#cbd5e1", "#1e293b", "#0f1216", "#1b2028", "#f1f5f9", "#94a3b8",
                    "#303845", "#a7f3d0", "#fde68a", "#fecaca"
                });
    }

    private final WorkspaceSettingsActivity a;
    private String editMode;

    SettingsAppearanceSection(WorkspaceSettingsActivity activity) {
        this.a = activity;
        boolean dark =
                (a.getResources().getConfiguration().uiMode
                                & android.content.res.Configuration.UI_MODE_NIGHT_MASK)
                        == android.content.res.Configuration.UI_MODE_NIGHT_YES;
        this.editMode = dark ? "dark" : "light";
    }

    void renderAll() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject me = a.api.get("/api/me");
                    JSONObject proj = null;
                    try {
                        proj = a.api.get("/api/project/settings");
                    } catch (Exception ignored) {
                        // project settings optional if no project open
                    }
                    JSONObject bundle = new JSONObject();
                    bundle.put("me", me);
                    if (proj != null) bundle.put("project", proj);
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();
                    JSONObject me = bundle.optJSONObject("me");
                    JSONObject profile = me == null ? null : me.optJSONObject("profile");
                    JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
                    JSONObject proj = bundle.optJSONObject("project");
                    JSONObject projSettings = proj == null ? null : proj.optJSONObject("settings");
                    renderDisplayCard(prefs);
                    renderPaletteCard(prefs, projSettings);
                    if (!a.session.projectId.isEmpty()) {
                        renderHomeFilterCard(prefs);
                    }
                    a.button(R.string.web_map, () -> a.startActivity(WorkspaceMapActivity.open(a)));
                },
                err -> {
                    if (current == a.generation) {
                        a.content.removeAllViews();
                        a.settingsHeading(a.tab);
                        a.doneRefreshing();
                        renderDisplayCard(null);
                        SettingsUi.infoNote(a, a.content, err.getMessage());
                    }
                });
    }

    void renderHomeFilterOnly(JSONObject profile) {
        JSONObject prefs = profile == null ? null : profile.optJSONObject("prefs");
        renderHomeFilterCard(prefs);
    }

    private void renderDisplayCard(JSONObject prefs) {
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_display_title),
                        a.getString(R.string.web_settings_tab_display_hint));

        int[] modes = {
            AppCompatDelegate.MODE_NIGHT_FOLLOW_SYSTEM,
            AppCompatDelegate.MODE_NIGHT_NO,
            AppCompatDelegate.MODE_NIGHT_YES
        };
        String[] vals = {"system", "light", "dark"};
        String[] labels = {
            a.getString(R.string.prefs_system),
            a.getString(R.string.prefs_light),
            a.getString(R.string.prefs_dark)
        };
        int current = a.getSharedPreferences("appearance", 0).getInt("night", modes[0]);
        int checked = current == modes[1] ? 1 : current == modes[2] ? 2 : 0;
        SettingsUi.selectRow(
                a,
                card,
                a.getString(R.string.prefs_theme),
                labels[checked],
                true,
                () ->
                        new ArkDialogs.Platform(a)
                                .setTitle(R.string.prefs_theme)
                                .setSingleChoiceItems(
                                        labels,
                                        checked,
                                        (d, i) -> {
                                            d.dismiss();
                                            a.changePref(
                                                    "theme",
                                                    vals[i],
                                                    () -> {
                                                        a.getSharedPreferences("appearance", 0)
                                                                .edit()
                                                                .putInt("night", modes[i])
                                                                .apply();
                                                        AppCompatDelegate.setDefaultNightMode(
                                                                modes[i]);
                                                        a.reload();
                                                    });
                                        })
                                .show());

        card.addView(Ui.divider(a));
        SettingsUi.selectRow(
                a,
                card,
                a.getString(R.string.language),
                AppLanguage.displayLabel(a),
                true,
                () ->
                        AppLanguage.showPicker(
                                a,
                                mode -> {
                                    String serverLang = AppLanguage.effectiveLanguageTag(a, mode);
                                    AppLanguage.setMode(a, mode);
                                    if (!a.session.isReadOnly()) {
                                        a.changePref("lang", serverLang, a::reload);
                                    } else {
                                        a.reload();
                                    }
                                }));

        card.addView(Ui.divider(a));
        boolean isSimple = UiModeStore.isSimpleMode(a, a.session);
        String[] uiModeLabels = {
            a.getString(R.string.ui_mode_simple),
            a.getString(R.string.ui_mode_full)
        };
        SettingsUi.selectRow(
                a,
                card,
                a.getString(R.string.ui_mode_label),
                a.getString(isSimple ? R.string.ui_mode_simple : R.string.ui_mode_full),
                true,
                () ->
                        new ArkDialogs.Platform(a)
                                .setTitle(R.string.ui_mode_label)
                                .setSingleChoiceItems(
                                        uiModeLabels,
                                        isSimple ? 0 : 1,
                                        (d, which) -> {
                                            d.dismiss();
                                            UiModeStore.applyModeChange(a, which == 0);
                                        })
                                .setNegativeButton(R.string.cancel, null)
                                .show());
        if (isSimple) {
            card.addView(Ui.divider(a));
            boolean isWaterfall = UiModeStore.LAYOUT_WATERFALL.equals(UiModeStore.getFeedLayout(a, a.session));
            String[] layoutLabels = {
                a.getString(R.string.ui_mode_layout_zhihu),
                a.getString(R.string.ui_mode_layout_waterfall)
            };
            SettingsUi.selectRow(
                    a,
                    card,
                    a.getString(R.string.ui_mode_feed_layout),
                    a.getString(isWaterfall ? R.string.ui_mode_layout_waterfall : R.string.ui_mode_layout_zhihu),
                    true,
                    () ->
                            new ArkDialogs.Platform(a)
                                    .setTitle(R.string.ui_mode_feed_layout)
                                    .setSingleChoiceItems(
                                            layoutLabels,
                                            isWaterfall ? 1 : 0,
                                            (d, which) -> {
                                                d.dismiss();
                                                UiModeStore.setFeedLayout(
                                                        a,
                                                        a.session,
                                                        which == 1
                                                                ? UiModeStore.LAYOUT_WATERFALL
                                                                : UiModeStore.LAYOUT_ZHIHU);
                                                a.toast(a.getString(R.string.setp_saved));
                                                a.reload();
                                            })
                                    .setNegativeButton(R.string.cancel, null)
                                    .show());
        }

        card.addView(Ui.divider(a));
        JSONObject display = prefs == null ? null : prefs.optJSONObject("display");
        boolean highContrast = display != null && display.optBoolean("high_contrast", false);
        double fontScale = display == null ? 1.0 : display.optDouble("font_scale", 1.0);
        if (Double.isNaN(fontScale) || fontScale < 1.0) fontScale = 1.0;
        if (fontScale > 1.5) fontScale = 1.5;
        boolean darkSoft = a.getSharedPreferences("appearance", 0).getBoolean("dark_soft", true);

        final double[] scaleHolder = {fontScale};
        final boolean[] hcHolder = {highContrast};

        SettingsUi.checkRow(
                a,
                card,
                a.getString(R.string.setp_display_high_contrast),
                null,
                highContrast,
                !a.session.isReadOnly(),
                on -> {
                    hcHolder[0] = on;
                    saveDisplayPrefs(scaleHolder[0], hcHolder[0]);
                });

        SettingsUi.checkRow(
                a,
                card,
                a.getString(R.string.setp_display_dark_soft),
                a.getString(R.string.setp_display_dark_soft_hint),
                darkSoft,
                true,
                on -> {
                    a.getSharedPreferences("appearance", 0)
                            .edit()
                            .putBoolean("dark_soft", on)
                            .apply();
                    a.toast(a.getString(R.string.setp_saved));
                });

        int initialPct = (int) Math.round(fontScale * 100);
        TextView scaleLabel =
                Ui.label(
                        a,
                        a.getString(R.string.setp_display_font_scale, initialPct),
                        14,
                        Ui.text(a),
                        false);
        scaleLabel.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 2));
        card.addView(scaleLabel);
        SeekBar scaleBar = new SeekBar(a);
        scaleBar.setMax(10); // 100..150 step 5
        scaleBar.setProgress(Math.max(0, Math.min(10, (initialPct - 100) / 5)));
        scaleBar.setEnabled(!a.session.isReadOnly());
        scaleBar.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    @Override
                    public void onProgressChanged(SeekBar bar, int progress, boolean fromUser) {
                        int pct = 100 + progress * 5;
                        scaleLabel.setText(a.getString(R.string.setp_display_font_scale, pct));
                        scaleHolder[0] = pct / 100.0;
                    }

                    @Override
                    public void onStartTrackingTouch(SeekBar bar) {}

                    @Override
                    public void onStopTrackingTouch(SeekBar bar) {
                        saveDisplayPrefs(scaleHolder[0], hcHolder[0]);
                    }
                });
        card.addView(scaleBar);

        if (!a.session.isReadOnly()) {
            LinearLayout actions = Ui.row(a);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_reset),
                    false,
                    false,
                    () -> {
                        a.getSharedPreferences("appearance", 0)
                                .edit()
                                .putBoolean("dark_soft", true)
                                .apply();
                        saveDisplayPrefs(1.0, false);
                    });
            card.addView(actions);
        }
    }

    private void saveDisplayPrefs(double fontScale, boolean highContrast) {
        if (a.session.isReadOnly()) return;
        a.call(
                () ->
                        a.api.patch(
                                "/api/me",
                                new JSONObject()
                                        .put(
                                                "prefs",
                                                new JSONObject()
                                                        .put(
                                                                "display",
                                                                new JSONObject()
                                                                        .put(
                                                                                "font_scale",
                                                                                fontScale)
                                                                        .put(
                                                                                "high_contrast",
                                                                                highContrast)))),
                ok -> {
                    a.toast(a.getString(R.string.setp_saved));
                    a.reload();
                });
    }

    private void renderPaletteCard(JSONObject prefs, JSONObject projSettings) {
        JSONObject appearance = prefs == null ? null : prefs.optJSONObject("appearance");
        JSONObject mine = appearance == null ? null : appearance.optJSONObject("palette");
        JSONObject proj = projSettings == null ? null : projSettings.optJSONObject("palette");
        boolean hasPersonal = mine != null && mine.length() > 0;
        JSONObject draft = buildPaletteDraft(hasPersonal ? mine : proj);

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_palette_title),
                        a.getString(R.string.setp_palette_lead),
                        a.getString(
                                hasPersonal
                                        ? R.string.setp_personal_override
                                        : R.string.setp_project_default),
                        hasPersonal ? Ui.ok(a) : Ui.muted(a),
                        hasPersonal ? Ui.okSoft(a) : Ui.codeBg(a));

        LinearLayout body = Ui.column(a);
        card.addView(body);
        renderPaletteBody(body, draft, hasPersonal);
    }

    private void renderPaletteBody(LinearLayout body, JSONObject draft, boolean hasPersonal) {
        body.removeAllViews();
        boolean editable = !a.session.isReadOnly();
        boolean enabled = draft.optBoolean("enabled", false);

        CheckBox enableBox =
                SettingsUi.checkRow(
                        a,
                        body,
                        a.getString(R.string.setp_palette_enable),
                        null,
                        enabled,
                        editable,
                        on -> {
                            try {
                                draft.put("enabled", on);
                            } catch (JSONException ignored) {
                            }
                        });
        enableBox.setEnabled(editable);

        LinearLayout modeRow = Ui.row(a);
        modeRow.setPadding(0, Ui.dp(a, 4), 0, Ui.dp(a, 6));
        Button lightBtn =
                Ui.segment(a, a.getString(R.string.setp_palette_edit_light), "light".equals(editMode));
        Button darkBtn =
                Ui.segment(a, a.getString(R.string.setp_palette_edit_dark), "dark".equals(editMode));
        lightBtn.setOnClickListener(
                v -> {
                    editMode = "light";
                    renderPaletteBody(body, draft, hasPersonal);
                });
        darkBtn.setOnClickListener(
                v -> {
                    editMode = "dark";
                    renderPaletteBody(body, draft, hasPersonal);
                });
        modeRow.addView(lightBtn, Ui.margins(a, 0, Ui.WRAP, 0, 0, 6, 0));
        ((LinearLayout.LayoutParams) lightBtn.getLayoutParams()).weight = 1;
        modeRow.addView(darkBtn, Ui.lp(0, Ui.WRAP, 1));
        body.addView(modeRow);

        JSONObject colors = draft.optJSONObject(editMode);
        if (colors == null) {
            colors = presetObject("light".equals(editMode) ? "ark-light" : "ark");
            try {
                draft.put(editMode, colors);
            } catch (JSONException ignored) {
            }
        }
        final JSONObject currentColors = colors;
        String currentPreset = currentColors.optString("preset", "custom");
        String displayPreset =
                "custom".equals(currentPreset)
                        ? a.getString(R.string.setp_palette_custom)
                        : currentPreset.replace("-light", "");

        String[] choices = "light".equals(editMode) ? LIGHT_PRESETS : DARK_PRESETS;
        String[] choiceLabels = new String[choices.length];
        for (int i = 0; i < choices.length; i++) {
            choiceLabels[i] = choices[i].replace("-light", "");
        }

        SettingsUi.selectRow(
                a,
                body,
                a.getString(R.string.setp_palette_preset),
                displayPreset,
                editable,
                () ->
                        new ArkDialogs.Platform(a)
                                .setTitle(R.string.setp_palette_preset)
                                .setItems(
                                        choiceLabels,
                                        (d, which) -> {
                                            try {
                                                draft.put(editMode, presetObject(choices[which]));
                                                draft.put("enabled", true);
                                            } catch (JSONException ignored) {
                                            }
                                            renderPaletteBody(body, draft, hasPersonal);
                                        })
                                .show());

        body.addView(Ui.divider(a));
        for (int i = 0; i < EDIT_KEYS.length; i++) {
            final String key = EDIT_KEYS[i];
            final int labelRes = EDIT_LABELS[i];
            final String label = a.getString(labelRes);
            final String hex = currentColors.optString(key, "#2563eb");
            LinearLayout row = Ui.row(a);
            row.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 6));
            row.setMinimumHeight(Ui.dp(a, 40));
            row.addView(
                    SettingsUi.colorSwatch(a, hex),
                    Ui.margins(a, Ui.dp(a, 22), Ui.dp(a, 22), 0, 0, 10, 0));
            row.addView(Ui.label(a, label, 13, Ui.text(a), false), Ui.lp(0, Ui.WRAP, 1));
            row.addView(Ui.small(a, hex));
            if (editable) {
                Ui.clickable(
                        row,
                        v ->
                                a.dialogs.prompt(
                                        labelRes,
                                        hex,
                                        entered -> {
                                            String cleaned = entered.trim().toLowerCase(Locale.ROOT);
                                            if (!cleaned.startsWith("#")) cleaned = "#" + cleaned;
                                            if (!cleaned.matches("^#[0-9a-f]{6}$")) {
                                                a.toast(
                                                        a.getString(
                                                                R.string.setp_palette_invalid_hex));
                                                return;
                                            }
                                            try {
                                                currentColors.put(key, cleaned);
                                                currentColors.put("preset", "custom");
                                                draft.put("enabled", true);
                                            } catch (JSONException ignored) {
                                            }
                                            renderPaletteBody(body, draft, hasPersonal);
                                        }));
            }
            body.addView(row);
        }

        if (editable) {
            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 8), 0, 0);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () -> savePaletteOverride(draft));
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.web_settings_discard),
                    false,
                    false,
                    a::reload);
            if (hasPersonal) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_reset),
                        false,
                        true,
                        () -> savePaletteOverride(null));
            }
            body.addView(actions);
        }
    }

    private void savePaletteOverride(JSONObject paletteOrNull) {
        a.call(
                () -> {
                    JSONObject body = new JSONObject();
                    JSONObject appearance = new JSONObject();
                    appearance.put(
                            "palette", paletteOrNull == null ? JSONObject.NULL : paletteOrNull);
                    body.put("prefs", new JSONObject().put("appearance", appearance));
                    return a.api.patch("/api/me", body);
                },
                ok -> {
                    a.toast(a.getString(R.string.setp_saved));
                    a.reload();
                });
    }

    static JSONObject presetObject(String name) {
        String[] vals = PRESETS.get(name);
        if (vals == null) vals = PRESETS.get("ark-light");
        JSONObject obj = new JSONObject();
        try {
            obj.put("preset", name);
            for (int i = 0; i < PALETTE_KEYS.length && i < vals.length; i++) {
                obj.put(PALETTE_KEYS[i], vals[i]);
            }
        } catch (JSONException ignored) {
        }
        return obj;
    }

    static JSONObject buildPaletteDraft(JSONObject source) {
        JSONObject out = new JSONObject();
        try {
            out.put("enabled", source != null && source.optBoolean("enabled", false));
            for (String mode : new String[] {"light", "dark"}) {
                String defPreset = "light".equals(mode) ? "ark-light" : "ark";
                JSONObject existing = source == null ? null : source.optJSONObject(mode);
                JSONObject merged = presetObject(defPreset);
                if (existing != null) {
                    if (existing.has("preset")) merged.put("preset", existing.optString("preset"));
                    for (String k : PALETTE_KEYS) {
                        String val = existing.optString(k, "");
                        if (val.matches("^#[0-9a-fA-F]{6}$")) merged.put(k, val);
                    }
                }
                out.put(mode, merged);
            }
        } catch (JSONException ignored) {
        }
        return out;
    }

    private void renderHomeFilterCard(JSONObject prefs) {
        JSONObject filter = prefs == null ? null : prefs.optJSONObject("home_filter");
        if (filter == null) filter = new JSONObject();
        JSONObject legacy = filter.optJSONObject(a.session.projectId);
        if (legacy != null) filter = legacy;

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.prefs_home_filter),
                        a.getString(R.string.setp_home_filter_lead));
        EditText limit =
                a.field(card, R.string.prefs_home_limit, filter.optString("limit", "500"), 7);
        EditText days = a.field(card, R.string.prefs_home_days, filter.optString("days", "0"), 4);
        limit.setInputType(InputType.TYPE_CLASS_NUMBER);
        days.setInputType(InputType.TYPE_CLASS_NUMBER);
        EditText types =
                a.field(
                        card,
                        R.string.graph_type,
                        TextUtils.join(", ", stringList(filter.optJSONArray("types"))),
                        2600);
        EditText statuses =
                a.field(
                        card,
                        R.string.graph_status,
                        TextUtils.join(", ", stringList(filter.optJSONArray("statuses"))),
                        2600);
        a.save(
                card,
                "/api/me",
                () -> {
                    String limStr = limit.getText().toString().trim();
                    String daysStr = days.getText().toString().trim();
                    int limVal = limStr.isEmpty() ? 500 : Integer.parseInt(limStr);
                    int daysVal = daysStr.isEmpty() ? 0 : Integer.parseInt(daysStr);
                    return new JSONObject()
                            .put(
                                    "prefs",
                                    new JSONObject()
                                            .put(
                                                    "home_filter",
                                                    new JSONObject()
                                                            .put("limit", limVal)
                                                            .put("days", daysVal)
                                                            .put("types", splitTokens(types))
                                                            .put(
                                                                    "statuses",
                                                                    splitTokens(statuses))));
                });
    }

    private static List<String> stringList(JSONArray arr) {
        List<String> out = new ArrayList<>();
        if (arr != null) {
            for (int i = 0; i < arr.length(); i++) {
                String v = arr.optString(i);
                if (!v.isEmpty()) out.add(v);
            }
        }
        return out;
    }

    private static JSONArray splitTokens(EditText field) {
        JSONArray out = new JSONArray();
        for (String tok : field.getText().toString().trim().split("[,，\\s]+")) {
            if (!tok.isEmpty()) out.put(tok);
        }
        return out;
    }
}
