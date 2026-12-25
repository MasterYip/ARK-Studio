/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.model.Transcript;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;

/**
 * Interactive next-turn provider / account / model / reasoning-effort / permission-mode switcher
 * on a session, aligned with the desktop composer controls ({@code session-sidebar.js} /
 * {@code session-workspace.js} / {@code session-stream.js}).
 *
 * <p>Choices can always be changed on writable sessions—whether stopped, idle between turns, or
 * mid-turn. On an idle long-lived stream session, sending a message with pending changes routes
 * through {@code POST /api/agent-sessions/{id}/continue} so the server recycles the parked stream
 * cleanly and preserves native conversation resume when on the same provider.
 */
final class SessionOptions {
    private static final String ACCOUNT_SERVER = "server";

    private final RunActivity a;
    private final SessionDialogs dialogs;
    private final Map<String, String> next = new LinkedHashMap<>();
    private boolean accountExplicit;
    private List<JSONObject> cachedPresets;
    private boolean presetsFetching;

    SessionOptions(RunActivity owner) {
        a = owner;
        dialogs = new SessionDialogs(a);
    }

    /** Pre-warms {@code /api/agent-sessions/presets} in background for 0ms sheet open. */
    void prefetch() {
        if (presetsFetching || cachedPresets != null || a.api == null) return;
        presetsFetching = true;
        Async.run(
                a,
                Async.get(a.api, "/api/agent-sessions/presets"),
                result -> {
                    presetsFetching = false;
                    cachedPresets = SessionThread.objects(result.optJSONArray("presets"));
                },
                err -> presetsFetching = false);
    }

    String value(JSONObject run, String key) {
        if (next.containsKey(key)) return safe(next.get(key));
        if (run == null || run.isNull(key)) return "";
        return safe(run.optString(key));
    }

    boolean hasPendingChanges(JSONObject run) {
        if (run == null || next.isEmpty()) return false;
        String curPlat = optStr(run, "platform");
        String nextPlat = value(run, "platform");
        if (!nextPlat.isEmpty() && !nextPlat.equals(curPlat)) return true;

        if (!value(run, "model").equals(optStr(run, "model"))) return true;
        if (!value(run, "effort").equals(optStr(run, "effort"))) return true;

        String curAccess = optStr(run, "access_mode");
        if (curAccess.isEmpty()) curAccess = "read_only";
        String nextAccess = value(run, "access_mode");
        if (nextAccess.isEmpty()) nextAccess = "read_only";
        if (!nextAccess.equals(curAccess)) return true;

        if (next.containsKey("model_account")) {
            String curAcct = optStr(run, "model_account");
            String nextAcct = safe(next.get("model_account"));
            if (ACCOUNT_SERVER.equals(nextAcct)) {
                if (!curAcct.isEmpty()) return true;
            } else if (!nextAcct.isEmpty() && !nextAcct.equals(curAcct)) {
                return true;
            } else if (nextAcct.isEmpty() && accountExplicit && !curAcct.isEmpty()) {
                return true;
            }
        }
        return false;
    }

    void clearPending() {
        next.clear();
        accountExplicit = false;
    }

    String modelLabel(JSONObject run) {
        String model = value(run, "model");
        String effort = value(run, "effort");
        String base = model.isEmpty() ? a.getString(R.string.sw_default_model) : model;
        if (!effort.isEmpty() && !base.toLowerCase(java.util.Locale.ROOT)
                .endsWith("-" + effort.toLowerCase(java.util.Locale.ROOT))) {
            base = base + " · " + effort;
        }
        if (hasPendingChanges(run)) {
            return base + " · " + a.getString(R.string.sw_next_turn_badge);
        }
        return base;
    }

    void apply(JSONObject run, JSONObject body) throws JSONException {
        for (String key : new String[] {"platform", "model", "effort", "access_mode"}) {
            if ((run != null && !run.isNull(key)) || next.containsKey(key)) {
                body.put(key, value(run, key));
            }
        }
        String curPlat = optStr(run, "platform");
        boolean platformChanged = next.containsKey("platform")
                && !safe(next.get("platform")).isEmpty()
                && !safe(next.get("platform")).equals(curPlat);
        if (accountExplicit || platformChanged) {
            body.put("model_account", value(run, "model_account"));
        }
    }

    void open(JSONObject run, boolean accessOnly) {
        if (run == null) return;
        if (a.session.isReadOnly()) {
            showReadOnlySummary(run, accessOnly);
            return;
        }
        if (cachedPresets != null) {
            if (accessOnly) {
                openAccessPicker(run, findPreset(cachedPresets, value(run, "platform")), null);
            } else {
                showConfigSheet(run, cachedPresets);
            }
            refreshPresetsSilently(null);
            return;
        }
        if (accessOnly) {
            a.call(
                    Async.get(a.api, "/api/agent-sessions/presets"),
                    result -> {
                        cachedPresets = SessionThread.objects(result.optJSONArray("presets"));
                        openAccessPicker(run, findPreset(cachedPresets, value(run, "platform")), null);
                    });
        } else {
            // Open immediately with current values, then populate full preset options once fetched.
            List<JSONObject> empty = new ArrayList<>();
            Runnable[] refreshSheet = new Runnable[1];
            refreshSheet[0] = showConfigSheet(run, empty);
            refreshPresetsSilently(
                    loaded -> {
                        if (refreshSheet[0] != null) refreshSheet[0].run();
                    });
        }
    }

    private void refreshPresetsSilently(java.util.function.Consumer<List<JSONObject>> onLoaded) {
        if (presetsFetching || a.api == null) return;
        presetsFetching = true;
        Async.run(
                a,
                Async.get(a.api, "/api/agent-sessions/presets"),
                result -> {
                    presetsFetching = false;
                    cachedPresets = SessionThread.objects(result.optJSONArray("presets"));
                    if (onLoaded != null) onLoaded.accept(cachedPresets);
                },
                err -> presetsFetching = false);
    }

    private void showReadOnlySummary(JSONObject run, boolean accessOnly) {
        StringBuilder text = new StringBuilder();
        for (String key : new String[] {"platform", "model", "effort", "access_mode"}) {
            String v = value(run, key);
            int label =
                    "platform".equals(key)
                            ? R.string.session_provider
                            : "model".equals(key)
                                    ? R.string.prefs_model
                                    : "effort".equals(key)
                                            ? R.string.sw_effort
                                            : R.string.sw_access;
            text.append(a.getString(label))
                    .append(" · ")
                    .append(v.isEmpty() ? a.getString(R.string.ui_mode_default) : Labels.of(a, v))
                    .append("\n");
        }
        dialogs.message(
                a.getString(accessOnly ? R.string.sw_access : R.string.sw_model),
                text.toString().trim());
    }

    // --------------------------------------------------- Interactive Bottom Sheet

    private Runnable showConfigSheet(JSONObject run, List<JSONObject> initialPresets) {
        AppCompatDialog dialog = new AppCompatDialog(a);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout sheet = Ui.column(a);
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(Ui.cardColor(a));
        float r = Ui.dp(a, 20);
        bg.setCornerRadii(new float[] {r, r, r, r, 0, 0, 0, 0});
        sheet.setBackground(bg);
        sheet.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 16), Ui.dp(a, 20));

        // Drag handle
        View handle = new View(a);
        handle.setBackground(Ui.rounded(Ui.border(a), 0, a, 999));
        LinearLayout.LayoutParams handleLp =
                new LinearLayout.LayoutParams(Ui.dp(a, 36), Ui.dp(a, 4));
        handleLp.gravity = Gravity.CENTER_HORIZONTAL;
        handleLp.bottomMargin = Ui.dp(a, 12);
        sheet.addView(handle, handleLp);

        // Header row: title + optional "Next turn" pill + Reset button + close
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        TextView titleView = Ui.oneLine(Ui.label(a, a.getString(R.string.sw_model), 16.5f, Ui.text(a), true));
        header.addView(titleView, Ui.lp(Ui.WRAP, Ui.WRAP));

        TextView nextBadge = Ui.chip(a, a.getString(R.string.sw_next_turn_badge), Ui.accent(a), Ui.accentSoft(a));
        nextBadge.setVisibility(View.GONE);
        header.addView(nextBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        header.addView(new View(a), Ui.lp(0, 1, 1f));

        TextView resetBtn = Ui.oneLine(Ui.mediumLabel(a, a.getString(R.string.sw_reset_next), 12.5f, Ui.accent(a)));
        resetBtn.setBackground(Ui.rounded(Ui.accentSoft(a), 0, a, 999));
        resetBtn.setPadding(Ui.dp(a, 10), Ui.dp(a, 5), Ui.dp(a, 10), Ui.dp(a, 5));
        resetBtn.setVisibility(View.GONE);
        header.addView(resetBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 6, 0));

        TextView closeBtn = Ui.label(a, "×", 20f, Ui.muted(a), false);
        closeBtn.setGravity(Gravity.CENTER);
        Ui.clickable(closeBtn, Async.dismiss(dialog));
        header.addView(closeBtn, Ui.lp(Ui.dp(a, 32), Ui.dp(a, 32)));
        sheet.addView(header, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));

        ScrollView scroller = new ScrollView(a);
        LinearLayout bodyHost = Ui.column(a);
        scroller.addView(bodyHost, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        sheet.addView(scroller, Ui.lp(Ui.MATCH, Ui.WRAP));

        TextView footerHint = Ui.label(a, "", 12f, Ui.muted(a), false);
        footerHint.setPadding(Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 4), 0);
        sheet.addView(footerHint, Ui.lp(Ui.MATCH, Ui.WRAP));

        Runnable[] repainter = new Runnable[1];
        repainter[0] = () -> {
            if (!dialog.isShowing() && bodyHost.getChildCount() > 0) return;
            List<JSONObject> presets = cachedPresets != null ? cachedPresets : initialPresets;
            JSONObject preset = findPreset(presets, value(run, "platform"));
            boolean pending = hasPendingChanges(run);
            boolean active = Transcript.isActive(run);
            boolean running = a.turnRunning(run);

            nextBadge.setVisibility(pending ? View.VISIBLE : View.GONE);
            resetBtn.setVisibility(pending ? View.VISIBLE : View.GONE);

            bodyHost.removeAllViews();
            LinearLayout card = Ui.column(a);
            card.setBackground(Ui.rounded(
                    Ui.isDark(a) ? Ui.codeBg(a) : ZhihuReviewCardView.zhihuCanvas(a),
                    Ui.border(a), a, 14));

            // 1. Provider (智能体服务)
            String curPlat = value(run, "platform");
            String provLabel = preset != null
                    ? preset.optString("label", Labels.of(a, curPlat))
                    : (!optStr(run, "platform_label").isEmpty()
                            ? optStr(run, "platform_label")
                            : Labels.of(a, curPlat));
            addOptionRow(
                    card,
                    a.getString(R.string.session_provider),
                    provLabel.isEmpty() ? a.getString(R.string.ui_mode_default) : provLabel,
                    !presets.isEmpty(),
                    () -> openProviderPicker(run, presets, repainter[0]),
                    false);

            // 2. Account (模型账号, shown when preset has accounts)
            List<AccountChoice> acctChoices = buildAccountChoices(preset);
            if (!acctChoices.isEmpty()) {
                addOptionRow(
                        card,
                        a.getString(R.string.sw_account),
                        accountLabelFor(acctChoices, value(run, "model_account")),
                        true,
                        () -> openAccountPicker(run, preset, acctChoices, repainter[0]),
                        true);
            }

            // 3. Model (模型)
            String curModel = value(run, "model");
            String modelDisplay = curModel.isEmpty()
                    ? a.getString(R.string.sw_default_model)
                    : findModelLabel(preset, curModel);
            addOptionRow(
                    card,
                    a.getString(R.string.prefs_model),
                    modelDisplay,
                    true,
                    () -> openModelPicker(run, preset, repainter[0]),
                    true);

            // 4. Reasoning effort (推理强度)
            List<String> efforts = resolveEfforts(preset, curModel);
            String curEffort = value(run, "effort");
            String effortDisplay;
            if (efforts.isEmpty() && curEffort.isEmpty()) {
                effortDisplay = a.getString(R.string.sw_effort_unsupported);
            } else if (curEffort.isEmpty()) {
                effortDisplay = a.getString(R.string.ui_mode_default);
            } else {
                effortDisplay = Labels.of(a, curEffort);
            }
            addOptionRow(
                    card,
                    a.getString(R.string.sw_effort),
                    effortDisplay,
                    !efforts.isEmpty() || !curEffort.isEmpty(),
                    () -> openEffortPicker(run, efforts, repainter[0]),
                    true);

            // 5. Permission / Access mode (权限模式)
            List<String> modes = resolveAccessModes(run, preset);
            String curAccess = value(run, "access_mode");
            if (curAccess.isEmpty()) curAccess = modes.isEmpty() ? "read_only" : modes.get(0);
            addOptionRow(
                    card,
                    a.getString(R.string.sw_access),
                    Labels.of(a, curAccess),
                    modes.size() > 1,
                    () -> openAccessPicker(run, preset, repainter[0]),
                    true);

            bodyHost.addView(card, Ui.lp(Ui.MATCH, Ui.WRAP));

            if (pending && active && running) {
                footerHint.setText(R.string.sw_next_turn_running_hint);
                footerHint.setTextColor(Ui.accent(a));
            } else if (pending) {
                footerHint.setText(R.string.sw_next_turn_idle_hint);
                footerHint.setTextColor(Ui.accent(a));
            } else {
                footerHint.setText(R.string.sw_next_turn_default_hint);
                footerHint.setTextColor(Ui.muted(a));
            }
        };

        Ui.clickable(resetBtn, v -> {
            clearPending();
            a.optionsChanged();
            repainter[0].run();
        });

        repainter[0].run();

        dialog.setContentView(sheet);
        Window w = dialog.getWindow();
        if (w != null) {
            w.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            WindowManager.LayoutParams lp = w.getAttributes();
            int screenW = a.getResources().getDisplayMetrics().widthPixels;
            boolean tablet = a.getResources().getConfiguration().smallestScreenWidthDp >= 600;
            lp.width = tablet ? Math.min(Ui.dp(a, 420), screenW - Ui.dp(a, 40)) : WindowManager.LayoutParams.MATCH_PARENT;
            lp.height = WindowManager.LayoutParams.WRAP_CONTENT;
            lp.gravity = tablet ? Gravity.CENTER : Gravity.BOTTOM;
            w.setAttributes(lp);
        }
        dialog.show();
        return repainter[0];
    }

    private void addOptionRow(
            LinearLayout parent,
            String label,
            String valueText,
            boolean enabled,
            Runnable onClick,
            boolean dividerAbove) {
        if (dividerAbove) {
            View div = new View(a);
            div.setBackgroundColor(Ui.border(a));
            parent.addView(div, Ui.margins(a, Ui.MATCH, Math.max(1, Ui.dp(a, 0.7f)), 14, 0, 14, 0));
        }
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setMinimumHeight(Ui.dp(a, 48));
        row.setPadding(Ui.dp(a, 14), Ui.dp(a, 11), Ui.dp(a, 12), Ui.dp(a, 11));

        TextView lbl = Ui.oneLine(Ui.mediumLabel(a, label, 14f, Ui.text(a)));
        row.addView(lbl, Ui.lp(Ui.WRAP, Ui.WRAP));

        TextView val = Ui.oneLine(Ui.label(a, valueText, 13.5f,
                enabled ? Ui.muted(a) : Ui.faint(a), false));
        val.setGravity(Gravity.END);
        val.setEllipsize(TextUtils.TruncateAt.END);
        LinearLayout.LayoutParams valLp = Ui.margins(a, 0, Ui.WRAP, 12, 0, 4, 0);
        valLp.weight = 1f;
        row.addView(val, valLp);

        if (enabled) {
            TextView chev = Ui.label(a, "›", 17f, Ui.faint(a), false);
            row.addView(chev, Ui.lp(Ui.WRAP, Ui.WRAP));
            Ui.clickable(row, Async.click(onClick));
        } else {
            row.setAlpha(0.62f);
        }
        parent.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    // --------------------------------------------------- Sub-pickers (ActionSheet)

    private void openProviderPicker(JSONObject run, List<JSONObject> presets, Runnable onUpdated) {
        String curPlat = value(run, "platform");
        boolean isShellSession = "shell".equals(optStr(run, "platform"));
        ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.session_provider);
        int idx = 0;
        for (JSONObject p : presets) {
            String id = p.optString("id");
            if (id.isEmpty()) continue;
            if (!isShellSession && "shell".equals(id)) continue;
            boolean available = p.optBoolean("available");
            if (!available && !id.equals(curPlat)) continue;
            String label = p.optString("label", Labels.of(a, id));
            boolean active = id.equals(curPlat);
            sheet.add(new ActionSheet.Item(
                    "prov_" + (idx++),
                    label,
                    "",
                    active ? "✓" : "",
                    0,
                    false,
                    0,
                    available,
                    () -> {
                        if (!id.equals(value(run, "platform"))) {
                            next.put("platform", id);
                            next.put("model", "");
                            next.put("effort", "");
                            next.put("model_account", "");
                            accountExplicit = false;
                            List<String> allowed = resolveAccessModes(null, p);
                            String curAccess = value(run, "access_mode");
                            if (!allowed.contains(curAccess)) {
                                next.put("access_mode",
                                        allowed.contains("read_only")
                                                ? "read_only"
                                                : (allowed.isEmpty() ? "read_only" : allowed.get(0)));
                            }
                            a.optionsChanged();
                            if (onUpdated != null) onUpdated.run();
                        }
                    }));
        }
        sheet.show();
    }

    private void openAccountPicker(
            JSONObject run, JSONObject preset, List<AccountChoice> choices, Runnable onUpdated) {
        String curAcct = value(run, "model_account");
        ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.sw_account);
        int idx = 0;
        for (AccountChoice c : choices) {
            boolean active = c.id.equals(curAcct);
            sheet.add(new ActionSheet.Item(
                    "acct_" + (idx++),
                    c.label,
                    c.subtitle,
                    active ? "✓" : "",
                    0,
                    false,
                    0,
                    c.enabled,
                    () -> {
                        next.put("model_account", c.id);
                        accountExplicit = true;
                        a.optionsChanged();
                        if (onUpdated != null) onUpdated.run();
                    }));
        }
        sheet.show();
    }

    private void openModelPicker(JSONObject run, JSONObject preset, Runnable onUpdated) {
        Map<String, String> models = collectModels(run, preset);
        String curModel = value(run, "model");
        if (models.size() > 14) {
            // Searchable list for providers with large model catalogs, plus custom entry
            List<SessionDialogs.Choice> rows = new ArrayList<>();
            for (Map.Entry<String, String> e : models.entrySet()) {
                String id = e.getKey();
                rows.add(new SessionDialogs.Choice(
                        (id.equals(curModel) ? "✓  " : "") + e.getValue(),
                        () -> applyModelChoice(run, preset, id, onUpdated)));
            }
            rows.add(new SessionDialogs.Choice(
                    a.getString(R.string.sw_custom_model),
                    () -> promptCustomModel(run, preset, onUpdated)));
            dialogs.choices(R.string.prefs_model, rows, true);
            return;
        }
        ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.prefs_model);
        int idx = 0;
        for (Map.Entry<String, String> e : models.entrySet()) {
            String id = e.getKey();
            String label = e.getValue();
            boolean active = id.equals(curModel);
            sheet.add(new ActionSheet.Item(
                    "model_" + (idx++),
                    label,
                    (!id.isEmpty() && !id.equals(label)) ? id : "",
                    active ? "✓" : "",
                    0,
                    false,
                    0,
                    true,
                    () -> applyModelChoice(run, preset, id, onUpdated)));
        }
        sheet.add(ActionSheet.Item.of(
                "model_custom",
                a.getString(R.string.sw_custom_model),
                0,
                1,
                () -> promptCustomModel(run, preset, onUpdated)));
        sheet.show();
    }

    private void promptCustomModel(JSONObject run, JSONObject preset, Runnable onUpdated) {
        dialogs.prompt(
                R.string.sw_custom_model_hint,
                value(run, "model"),
                entered -> applyModelChoice(run, preset, entered == null ? "" : entered.trim(), onUpdated));
    }

    private void applyModelChoice(JSONObject run, JSONObject preset, String modelId, Runnable onUpdated) {
        String prev = value(run, "model");
        next.put("model", modelId);
        if (!modelId.equals(prev)) {
            List<String> nextEfforts = resolveEfforts(preset, modelId);
            String curEffort = value(run, "effort");
            if (!curEffort.isEmpty() && !nextEfforts.contains(curEffort)) {
                next.put("effort", "");
            }
        }
        a.optionsChanged();
        if (onUpdated != null) onUpdated.run();
    }

    private void openEffortPicker(JSONObject run, List<String> efforts, Runnable onUpdated) {
        String curEffort = value(run, "effort");
        ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.sw_effort);
        sheet.add(new ActionSheet.Item(
                "eff_default",
                a.getString(R.string.ui_mode_default),
                "",
                curEffort.isEmpty() ? "✓" : "",
                0,
                false,
                0,
                true,
                () -> {
                    next.put("effort", "");
                    a.optionsChanged();
                    if (onUpdated != null) onUpdated.run();
                }));
        int idx = 0;
        for (String lv : efforts) {
            boolean active = lv.equals(curEffort);
            sheet.add(new ActionSheet.Item(
                    "eff_" + (idx++),
                    Labels.of(a, lv),
                    "",
                    active ? "✓" : "",
                    0,
                    false,
                    0,
                    true,
                    () -> {
                        next.put("effort", lv);
                        a.optionsChanged();
                        if (onUpdated != null) onUpdated.run();
                    }));
        }
        sheet.show();
    }

    private void openAccessPicker(JSONObject run, JSONObject preset, Runnable onUpdated) {
        List<String> modes = resolveAccessModes(run, preset);
        String curAccess = value(run, "access_mode");
        if (curAccess.isEmpty()) curAccess = modes.isEmpty() ? "read_only" : modes.get(0);
        ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.sw_access);
        int idx = 0;
        for (String mode : modes) {
            boolean active = mode.equals(curAccess);
            sheet.add(new ActionSheet.Item(
                    "acc_" + (idx++),
                    Labels.of(a, mode),
                    "",
                    active ? "✓" : "",
                    0,
                    false,
                    0,
                    true,
                    () -> {
                        next.put("access_mode", mode);
                        a.optionsChanged();
                        if (onUpdated != null) onUpdated.run();
                    }));
        }
        sheet.show();
    }

    // --------------------------------------------------- Preset helpers

    private static JSONObject findPreset(List<JSONObject> presets, String platformId) {
        if (presets == null || platformId == null) return null;
        for (JSONObject p : presets) {
            if (platformId.equals(p.optString("id"))) return p;
        }
        return null;
    }

    private Map<String, String> collectModels(JSONObject run, JSONObject preset) {
        Map<String, String> models = new LinkedHashMap<>();
        models.put("", a.getString(R.string.sw_default_model));
        if (preset != null) {
            JSONArray configured = preset.optJSONArray("models");
            for (int i = 0; configured != null && i < configured.length(); i++) {
                String id = safe(configured.optString(i));
                if (!id.isEmpty()) models.put(id, id);
            }
            JSONObject caps = preset.optJSONObject("provider_capabilities");
            List<JSONObject> suggested =
                    SessionThread.objects(caps == null ? null : caps.optJSONArray("model_options"));
            for (JSONObject row : suggested) {
                String id = safe(row.optString("id"));
                if (!id.isEmpty()) {
                    models.put(id, row.optString("label", id));
                }
            }
        }
        String cur = value(run, "model");
        if (!cur.isEmpty() && !models.containsKey(cur)) {
            models.put(cur, cur);
        }
        return models;
    }

    private String findModelLabel(JSONObject preset, String modelId) {
        if (preset != null) {
            JSONObject caps = preset.optJSONObject("provider_capabilities");
            List<JSONObject> suggested =
                    SessionThread.objects(caps == null ? null : caps.optJSONArray("model_options"));
            for (JSONObject row : suggested) {
                if (modelId.equals(row.optString("id"))) {
                    return row.optString("label", modelId);
                }
            }
        }
        return modelId;
    }

    private List<String> resolveEfforts(JSONObject preset, String modelId) {
        List<String> out = new ArrayList<>();
        if (preset == null) return out;
        JSONObject caps = preset.optJSONObject("provider_capabilities");
        List<JSONObject> suggested =
                SessionThread.objects(caps == null ? null : caps.optJSONArray("model_options"));
        JSONArray efforts = null;
        for (JSONObject model : suggested) {
            if ((!modelId.isEmpty() && modelId.equals(model.optString("id")))
                    || (modelId.isEmpty() && model.optBoolean("default"))) {
                efforts = model.optJSONArray("efforts");
                if (efforts != null && efforts.length() > 0) break;
            }
        }
        if (efforts == null || efforts.length() == 0) {
            efforts = preset.optJSONArray("efforts");
        }
        if ((efforts == null || efforts.length() == 0) && caps != null) {
            efforts = caps.optJSONArray("efforts");
        }
        for (int i = 0; efforts != null && i < efforts.length(); i++) {
            String lv = safe(efforts.optString(i));
            if (!lv.isEmpty() && !out.contains(lv)) out.add(lv);
        }
        return out;
    }

    private List<String> resolveAccessModes(JSONObject run, JSONObject preset) {
        List<String> out = new ArrayList<>();
        JSONArray modes = null;
        if (preset != null) {
            modes = preset.optJSONArray("permission_modes");
            if (modes == null || modes.length() == 0) modes = preset.optJSONArray("access_modes");
        }
        if ((modes == null || modes.length() == 0) && run != null) {
            modes = run.optJSONArray("permission_modes");
        }
        for (int i = 0; modes != null && i < modes.length(); i++) {
            String m = safe(modes.optString(i));
            if (!m.isEmpty() && !out.contains(m)) out.add(m);
        }
        if (out.isEmpty()) out.add("read_only");
        return out;
    }

    private static final class AccountChoice {
        final String id;
        final String label;
        final String subtitle;
        final boolean enabled;

        AccountChoice(String id, String label, String subtitle, boolean enabled) {
            this.id = id;
            this.label = label;
            this.subtitle = subtitle;
            this.enabled = enabled;
        }
    }

    private List<AccountChoice> buildAccountChoices(JSONObject preset) {
        List<AccountChoice> out = new ArrayList<>();
        if (preset == null) return out;
        List<JSONObject> opts = SessionThread.objects(preset.optJSONArray("account_options"));
        if (opts.isEmpty()) return out;
        out.add(new AccountChoice("", a.getString(R.string.sw_account_policy), "", true));
        for (JSONObject item : opts) {
            String id = safe(item.optString("id"));
            if (id.isEmpty()) continue;
            String label = safe(item.optString("label"));
            if (label.isEmpty()) label = id;
            boolean ready = item.optBoolean("ready", true);
            String note = safe(item.optString("status_text"));
            out.add(new AccountChoice(id, label, note, ready));
        }
        out.add(new AccountChoice(ACCOUNT_SERVER, a.getString(R.string.sw_account_server), "", true));
        return out;
    }

    private String accountLabelFor(List<AccountChoice> choices, String acctId) {
        for (AccountChoice c : choices) {
            if (c.id.equals(acctId)) return c.label;
        }
        return acctId.isEmpty() ? a.getString(R.string.sw_account_policy) : acctId;
    }

    private static String optStr(JSONObject obj, String key) {
        return obj == null || obj.isNull(key) ? "" : safe(obj.optString(key));
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}
