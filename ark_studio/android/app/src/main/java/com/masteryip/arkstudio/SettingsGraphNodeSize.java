/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.graphics.Typeface;
import android.view.Gravity;
import android.widget.LinearLayout;
import android.widget.SeekBar;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONException;
import org.json.JSONObject;

import java.util.Locale;

/**
 * Native Force & 3D circular node-size settings controls & presets (T-0926 / T-0951),
 * matching Web {@code graph-display.js} and {@code graph-display-panel.js}.
 */
final class SettingsGraphNodeSize {
    static final String PRESET_BALANCED = "balanced";
    static final String PRESET_HUBS = "hubs";
    static final String PRESET_UNIFORM = "uniform";

    static final String[] METRICS = {
        "degree", "in_degree", "out_degree", "importance", "uniform"
    };
    static final String[] SCALES = {"sqrt", "linear", "log", "power"};
    static final String DEFAULT_SCALE = "linear";

    static final double MIN_LO = 3.0;
    static final double MIN_HI = 16.0;
    static final double MIN_STEP = 0.5;
    static final double DEFAULT_MIN = 4.0;

    static final double MAX_LO = 14.0;
    static final double MAX_HI = 64.0;
    static final double MAX_STEP = 1.0;
    static final double DEFAULT_MAX = 34.0;

    static final double CONTRAST_LO = 0.5;
    static final double CONTRAST_HI = 2.5;
    static final double CONTRAST_STEP = 0.05;
    static final double DEFAULT_CONTRAST = 0.90;

    static final String[] PRESET_IDS = {PRESET_HUBS, PRESET_BALANCED, PRESET_UNIFORM};

    private SettingsGraphNodeSize() {}

    static String normalizeMetric(String raw) {
        if (raw != null) {
            for (String m : METRICS) {
                if (m.equals(raw)) return m;
            }
        }
        return METRICS[0];
    }

    static String normalizeScale(String raw) {
        if (raw != null) {
            for (String s : SCALES) {
                if (s.equals(raw)) return s;
            }
        }
        return DEFAULT_SCALE;
    }

    static double clamp(double v, double lo, double hi) {
        if (Double.isNaN(v) || Double.isInfinite(v)) return lo;
        return Math.max(lo, Math.min(hi, v));
    }

    private static double round2(double v) {
        return Math.round(v * 100.0) / 100.0;
    }

    private static double readDouble(JSONObject mine, JSONObject proj, String key, double def) {
        if (mine != null && mine.has(key) && !mine.isNull(key)) {
            double v = mine.optDouble(key, Double.NaN);
            if (!Double.isNaN(v)) return v;
        }
        if (proj != null && proj.has(key) && !proj.isNull(key)) {
            double v = proj.optDouble(key, Double.NaN);
            if (!Double.isNaN(v)) return v;
        }
        return def;
    }

    private static String readStr(JSONObject mine, JSONObject proj, String key, String def) {
        if (mine != null && mine.has(key) && !mine.isNull(key)) {
            String s = mine.optString(key, "");
            if (!s.isEmpty()) return s;
        }
        if (proj != null && proj.has(key) && !proj.isNull(key)) {
            String s = proj.optString(key, "");
            if (!s.isEmpty()) return s;
        }
        return def;
    }

    static JSONObject normalizeForceNodeSize(JSONObject mine, JSONObject proj) {
        String metric = normalizeMetric(readStr(mine, proj, "node_size_metric", METRICS[0]));
        String scale = normalizeScale(readStr(mine, proj, "node_size_scale", DEFAULT_SCALE));
        double minR = round2(clamp(readDouble(mine, proj, "node_size_min", DEFAULT_MIN), MIN_LO, MIN_HI));
        double maxR = round2(clamp(readDouble(mine, proj, "node_size_max", DEFAULT_MAX), MAX_LO, MAX_HI));
        if (maxR < minR) maxR = minR;
        double contrast =
                round2(
                        clamp(
                                readDouble(mine, proj, "node_size_contrast", DEFAULT_CONTRAST),
                                CONTRAST_LO,
                                CONTRAST_HI));
        JSONObject out = new JSONObject();
        putSafe(out, "node_size_metric", metric);
        putSafe(out, "node_size_scale", scale);
        putSafe(out, "node_size_min", minR);
        putSafe(out, "node_size_max", maxR);
        putSafe(out, "node_size_contrast", contrast);
        return out;
    }

    static boolean applyPreset(JSONObject target, String presetId) {
        if (target == null || presetId == null) return false;
        if (PRESET_BALANCED.equals(presetId)) {
            putSafe(target, "node_size_metric", "degree");
            putSafe(target, "node_size_scale", "sqrt");
            putSafe(target, "node_size_min", 7.0);
            putSafe(target, "node_size_max", 28.0);
            putSafe(target, "node_size_contrast", 1.0);
            return true;
        }
        if (PRESET_HUBS.equals(presetId)) {
            putSafe(target, "node_size_metric", "degree");
            putSafe(target, "node_size_scale", "linear");
            putSafe(target, "node_size_min", 4.0);
            putSafe(target, "node_size_max", 34.0);
            putSafe(target, "node_size_contrast", 0.90);
            return true;
        }
        if (PRESET_UNIFORM.equals(presetId)) {
            putSafe(target, "node_size_metric", "uniform");
            putSafe(target, "node_size_scale", "sqrt");
            putSafe(target, "node_size_min", 7.0);
            putSafe(target, "node_size_max", 28.0);
            putSafe(target, "node_size_contrast", 1.0);
            return true;
        }
        return false;
    }

    static String matchingPreset(JSONObject values) {
        JSONObject norm = normalizeForceNodeSize(values, null);
        String metric = norm.optString("node_size_metric", "degree");
        String scale = norm.optString("node_size_scale", DEFAULT_SCALE);
        double minR = norm.optDouble("node_size_min", DEFAULT_MIN);
        double maxR = norm.optDouble("node_size_max", DEFAULT_MAX);
        double contrast = norm.optDouble("node_size_contrast", DEFAULT_CONTRAST);
        if ("uniform".equals(metric) && near(minR, 7.0)) return PRESET_UNIFORM;
        if ("degree".equals(metric)
                && "sqrt".equals(scale)
                && near(minR, 7.0)
                && near(maxR, 28.0)
                && near(contrast, 1.0)) {
            return PRESET_BALANCED;
        }
        if ("degree".equals(metric)
                && "linear".equals(scale)
                && near(minR, 4.0)
                && near(maxR, 34.0)
                && near(contrast, 0.90)) {
            return PRESET_HUBS;
        }
        return "";
    }

    static String formatPx(double v) {
        if (Math.abs(v - Math.rint(v)) < 0.01) {
            return String.format(Locale.ROOT, "%.0f px", v);
        }
        return String.format(Locale.ROOT, "%.1f px", v);
    }

    static void render(
            WorkspaceSettingsActivity a,
            LinearLayout card,
            JSONObject mine,
            JSONObject proj,
            JSONObject tabValues,
            boolean editable) {
        JSONObject initial = normalizeForceNodeSize(mine, proj);
        String[] curMetric = {initial.optString("node_size_metric", METRICS[0])};
        String[] curScale = {initial.optString("node_size_scale", DEFAULT_SCALE)};
        double[] curMin = {initial.optDouble("node_size_min", DEFAULT_MIN)};
        double[] curMax = {initial.optDouble("node_size_max", DEFAULT_MAX)};
        double[] curContrast = {initial.optDouble("node_size_contrast", DEFAULT_CONTRAST)};

        card.addView(Ui.divider(a), Ui.margins(a, Ui.MATCH, Ui.dp(a, 1), 0, 10, 0, 8));
        card.addView(
                Ui.label(a, a.getString(R.string.setp_gd_ns_presets), 14, Ui.text(a), true));
        TextView hint =
                Ui.small(a, a.getString(R.string.setp_gd_ns_presets_hint));
        hint.setPadding(0, Ui.dp(a, 2), 0, Ui.dp(a, 6));
        card.addView(hint);

        LinearLayout presetRow = Ui.row(a);
        presetRow.setGravity(Gravity.CENTER_VERTICAL);
        TextView[] presetPills = new TextView[PRESET_IDS.length];

        final TextView[] metricValRef = new TextView[1];
        final TextView[] scaleValRef = new TextView[1];
        final LinearLayout[] scaleRowRef = new LinearLayout[1];
        final TextView[] minLblRef = new TextView[1];
        final SeekBar[] minBarRef = new SeekBar[1];
        final TextView[] maxLblRef = new TextView[1];
        final SeekBar[] maxBarRef = new SeekBar[1];
        final TextView[] contrastLblRef = new TextView[1];
        final SeekBar[] contrastBarRef = new SeekBar[1];

        String[] presetLabels = a.getResources().getStringArray(R.array.setp_gd_ns_presets_items);
        String[] metricLabels = a.getResources().getStringArray(R.array.setp_gd_ns_metric_items);
        String[] scaleLabels = a.getResources().getStringArray(R.array.setp_gd_ns_scale_items);

        Runnable syncUi =
                () -> {
                    boolean uniform = "uniform".equals(curMetric[0]);
                    if (metricValRef[0] != null) {
                        metricValRef[0].setText(metricLabels[indexOf(METRICS, curMetric[0])]);
                    }
                    if (scaleValRef[0] != null) {
                        scaleValRef[0].setText(scaleLabels[indexOf(SCALES, curScale[0])]);
                    }
                    if (scaleRowRef[0] != null) {
                        scaleRowRef[0].setAlpha(uniform ? 0.45f : 1f);
                        scaleRowRef[0].setEnabled(editable && !uniform);
                    }
                    if (minLblRef[0] != null) {
                        minLblRef[0].setText(
                                a.getString(R.string.setp_gd_ns_min, formatPx(curMin[0])));
                    }
                    if (minBarRef[0] != null) {
                        minBarRef[0].setProgress(toSteps(curMin[0], MIN_LO, MIN_HI, MIN_STEP));
                    }
                    if (maxLblRef[0] != null) {
                        maxLblRef[0].setText(
                                a.getString(R.string.setp_gd_ns_max, formatPx(curMax[0])));
                        maxLblRef[0].setAlpha(uniform ? 0.45f : 1f);
                    }
                    if (maxBarRef[0] != null) {
                        maxBarRef[0].setProgress(toSteps(curMax[0], MAX_LO, MAX_HI, MAX_STEP));
                        maxBarRef[0].setEnabled(editable && !uniform);
                        maxBarRef[0].setAlpha(uniform ? 0.45f : 1f);
                    }
                    if (contrastLblRef[0] != null) {
                        contrastLblRef[0].setText(
                                a.getString(
                                        R.string.setp_gd_ns_contrast,
                                        String.format(Locale.ROOT, "%.2f×", curContrast[0])));
                        contrastLblRef[0].setAlpha(uniform ? 0.45f : 1f);
                    }
                    if (contrastBarRef[0] != null) {
                        contrastBarRef[0].setProgress(
                                toSteps(curContrast[0], CONTRAST_LO, CONTRAST_HI, CONTRAST_STEP));
                        contrastBarRef[0].setEnabled(editable && !uniform);
                        contrastBarRef[0].setAlpha(uniform ? 0.45f : 1f);
                    }
                    JSONObject snapshot = new JSONObject();
                    putSafe(snapshot, "node_size_metric", curMetric[0]);
                    putSafe(snapshot, "node_size_scale", curScale[0]);
                    putSafe(snapshot, "node_size_min", curMin[0]);
                    putSafe(snapshot, "node_size_max", curMax[0]);
                    putSafe(snapshot, "node_size_contrast", curContrast[0]);
                    String matched = matchingPreset(snapshot);
                    int accent = Ui.primaryBtn(a);
                    boolean dark = Ui.isDark(a);
                    for (int i = 0; i < PRESET_IDS.length; i++) {
                        TextView pill = presetPills[i];
                        if (pill == null) continue;
                        boolean active = PRESET_IDS[i].equals(matched);
                        pill.setTextColor(active ? Color.WHITE : Ui.text(a));
                        pill.setTypeface(null, active ? Typeface.BOLD : Typeface.NORMAL);
                        pill.setBackground(
                                active
                                        ? Ui.rounded(accent, 0, a, 999)
                                        : Ui.rounded(
                                                Ui.codeBg(a),
                                                ColorUtils.setAlphaComponent(
                                                        Ui.border(a), dark ? 170 : 120),
                                                a,
                                                999));
                    }
                };

        for (int i = 0; i < PRESET_IDS.length; i++) {
            final String presetId = PRESET_IDS[i];
            TextView pill = Ui.oneLine(Ui.label(a, presetLabels[i], 12.5f, Ui.text(a), false));
            pill.setGravity(Gravity.CENTER);
            pill.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
            pill.setEnabled(editable);
            if (editable) {
                Ui.clickable(
                        pill,
                        v -> {
                            applyPreset(tabValues, presetId);
                            JSONObject n = normalizeForceNodeSize(tabValues, proj);
                            curMetric[0] = n.optString("node_size_metric", METRICS[0]);
                            curScale[0] = n.optString("node_size_scale", DEFAULT_SCALE);
                            curMin[0] = n.optDouble("node_size_min", DEFAULT_MIN);
                            curMax[0] = n.optDouble("node_size_max", DEFAULT_MAX);
                            curContrast[0] = n.optDouble("node_size_contrast", DEFAULT_CONTRAST);
                            syncUi.run();
                        });
            }
            presetPills[i] = pill;
            LinearLayout.LayoutParams lp =
                    Ui.margins(a, 0, Ui.WRAP, 0, 0, i < PRESET_IDS.length - 1 ? 6 : 0, 0);
            lp.weight = 1f;
            presetRow.addView(pill, lp);
        }
        card.addView(presetRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        LinearLayout metricRow =
                SettingsUi.selectRow(
                        a,
                        card,
                        a.getString(R.string.setp_gd_ns_metric),
                        metricLabels[indexOf(METRICS, curMetric[0])],
                        editable,
                        () ->
                                ActionSheet.choose(
                                        a,
                                        R.string.setp_gd_ns_metric,
                                        metricLabels,
                                        indexOf(METRICS, curMetric[0]),
                                        idx -> {
                                            curMetric[0] = METRICS[idx];
                                            putSafe(tabValues, "node_size_metric", curMetric[0]);
                                            syncUi.run();
                                        }));
        metricValRef[0] = valueViewOf(metricRow);

        LinearLayout scaleRow =
                SettingsUi.selectRow(
                        a,
                        card,
                        a.getString(R.string.setp_gd_ns_scale),
                        scaleLabels[indexOf(SCALES, curScale[0])],
                        editable,
                        () -> {
                            if ("uniform".equals(curMetric[0])) return;
                            ActionSheet.choose(
                                    a,
                                    R.string.setp_gd_ns_scale,
                                    scaleLabels,
                                    indexOf(SCALES, curScale[0]),
                                    idx -> {
                                        curScale[0] = SCALES[idx];
                                        putSafe(tabValues, "node_size_scale", curScale[0]);
                                        syncUi.run();
                                    });
                        });
        scaleRowRef[0] = scaleRow;
        scaleValRef[0] = valueViewOf(scaleRow);

        minLblRef[0] = Ui.label(a, "", 14, Ui.text(a), false);
        minLblRef[0].setPadding(0, Ui.dp(a, 6), 0, 0);
        card.addView(minLblRef[0]);
        minBarRef[0] = buildBar(a, MIN_LO, MIN_HI, MIN_STEP, editable, val -> {
            curMin[0] = val;
            putSafe(tabValues, "node_size_min", val);
            if (curMax[0] < val) {
                curMax[0] = Math.max(MAX_LO, Math.ceil(val));
                putSafe(tabValues, "node_size_max", curMax[0]);
            }
            syncUi.run();
        });
        card.addView(minBarRef[0]);

        maxLblRef[0] = Ui.label(a, "", 14, Ui.text(a), false);
        maxLblRef[0].setPadding(0, Ui.dp(a, 6), 0, 0);
        card.addView(maxLblRef[0]);
        maxBarRef[0] = buildBar(a, MAX_LO, MAX_HI, MAX_STEP, editable, val -> {
            curMax[0] = val;
            putSafe(tabValues, "node_size_max", val);
            if (curMin[0] > val) {
                curMin[0] = Math.min(MIN_HI, val);
                putSafe(tabValues, "node_size_min", curMin[0]);
            }
            syncUi.run();
        });
        card.addView(maxBarRef[0]);

        contrastLblRef[0] = Ui.label(a, "", 14, Ui.text(a), false);
        contrastLblRef[0].setPadding(0, Ui.dp(a, 6), 0, 0);
        card.addView(contrastLblRef[0]);
        contrastBarRef[0] = buildBar(a, CONTRAST_LO, CONTRAST_HI, CONTRAST_STEP, editable, val -> {
            curContrast[0] = val;
            putSafe(tabValues, "node_size_contrast", val);
            syncUi.run();
        });
        card.addView(contrastBarRef[0]);

        syncUi.run();
    }

    private static SeekBar buildBar(
            BaseActivity a,
            double lo,
            double hi,
            double step,
            boolean editable,
            java.util.function.DoubleConsumer onChanged) {
        int steps = Math.max(1, (int) Math.round((hi - lo) / step));
        SeekBar bar = new SeekBar(a);
        bar.setMax(steps);
        bar.setEnabled(editable);
        bar.setOnSeekBarChangeListener(
                new SeekBar.OnSeekBarChangeListener() {
                    @Override
                    public void onProgressChanged(SeekBar seekBar, int p, boolean fromUser) {
                        if (!fromUser) return;
                        double v = round2(clamp(lo + p * step, lo, hi));
                        onChanged.accept(v);
                    }

                    @Override
                    public void onStartTrackingTouch(SeekBar seekBar) {}

                    @Override
                    public void onStopTrackingTouch(SeekBar seekBar) {}
                });
        return bar;
    }

    private static int toSteps(double v, double lo, double hi, double step) {
        int maxSteps = Math.max(1, (int) Math.round((hi - lo) / step));
        int idx = (int) Math.round((clamp(v, lo, hi) - lo) / step);
        return Math.max(0, Math.min(maxSteps, idx));
    }

    private static TextView valueViewOf(LinearLayout selectRow) {
        if (selectRow != null
                && selectRow.getChildAt(0) instanceof LinearLayout
                && ((LinearLayout) selectRow.getChildAt(0)).getChildCount() > 1) {
            return (TextView) ((LinearLayout) selectRow.getChildAt(0)).getChildAt(1);
        }
        return null;
    }

    private static int indexOf(String[] keys, String val) {
        for (int i = 0; i < keys.length; i++) {
            if (keys[i].equals(val)) return i;
        }
        return 0;
    }

    private static boolean near(double a, double b) {
        return Math.abs(a - b) < 0.015;
    }

    private static void putSafe(JSONObject obj, String k, Object v) {
        try {
            obj.put(k, v);
        } catch (JSONException ignored) {
        }
    }
}
