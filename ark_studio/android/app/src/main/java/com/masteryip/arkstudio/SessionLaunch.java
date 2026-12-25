/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.SharedPreferences;
import android.graphics.Color;
import android.graphics.Typeface;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.text.Editable;
import android.text.InputFilter;
import android.text.InputType;
import android.text.TextUtils;
import android.text.TextWatcher;
import android.util.DisplayMetrics;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.ArrayAdapter;
import android.widget.AutoCompleteTextView;
import android.widget.Button;
import android.widget.EditText;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;
import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.SessionLaunchUiFormat;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.InputStream;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.Comparator;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Scanner;
import java.util.UUID;

/**
 * ARK-styled New Session bottom sheet (T-0381):
 * <ul>
 *   <li>Bottom-docked 20dp rounded sheet with pinned header, scrollable grouped surface cards,
 *       and sticky bottom launch bar (keyboard-safe {@code ADJUST_RESIZE}).</li>
 *   <li>Session target switcher: Standard Server Session vs Remote Computer (Worker) Session,
 *       with live {@code /api/workers} refresh, status readout, and 1-tap CLI token/command copy.</li>
 *   <li>Horizontal 1-tap provider chips, inline segmented access toggle, compact {@code ▾}
 *       selector rows, clearable task autocomplete, and summary-backed collapsible Advanced card.</li>
 * </ul>
 */
final class SessionLaunch implements View.OnClickListener {
    @Override public void onClick(View v) {
        Object t = v.getTag();
        if ("submit".equals(t)) submit(); else if ("worker".equals(t)) chooseWorker(); else if ("refresh_w".equals(t)) refreshWorkers();
    }
    private final SessionDialogs dialogs;
    private final BaseActivity a;
    private final String parentId;
    private final String suggestedTask;
    private final String requestId = UUID.randomUUID().toString();
    private final SharedPreferences remembered;

    private AppCompatDialog dialog;
    private Button launchButton;

    // Session type & remote computer (worker) state
    private String sessionType = SessionLaunchUiFormat.SESSION_TYPE_STANDARD;
    private List<SessionLaunchUiFormat.WorkerInfo> workers = Collections.emptyList();
    private SessionLaunchUiFormat.WorkerInfo selectedWorker;
    private String mintedWorkerToken = "";
    private boolean workerCmdExpanded;
    private boolean refreshingWorkers;

    private TextView stdTypeTab;
    private LinearLayout remoteTypeTab;
    private TextView remoteTypeLabel;
    private TextView remoteOnlinePill;
    private LinearLayout remoteWorkerCard;
    private SessionDeviceAffinityCard deviceAffinityCard;
    private TextView workerValueView;
    private TextView workerRefreshBtn;
    private TextView workerStatusHint;
    private TextView workerCmdToggleArrow;
    private LinearLayout workerCmdBody;
    private TextView workerCmdPre;

    // Provider, model, access
    private LinearLayout providerChipRow;
    private List<LaunchCatalog.Option> providerOptions = Collections.emptyList();
    private LaunchCatalog.Option selectedProvider = opt("", "");
    private PickerRow account;
    private PickerRow model;
    private EditText customModel;
    private PickerRow effort;
    private LinearLayout accessRowHost;
    private LinearLayout accessSegmentBox;
    private List<LaunchCatalog.Option> accessOptions = Collections.emptyList();
    private LaunchCatalog.Option selectedAccess = opt("read_only", "");

    // Task, start template, prompt
    private AutoCompleteTextView task;
    private TextView taskClearBtn;
    private PickerRow start;
    private TextView preview;
    private EditText prompt;

    // Collapsible advanced card
    private LinearLayout advancedBody;
    private TextView advancedSummaryView;
    private TextView advancedChevron;
    private boolean advancedExpanded;
    private EditText title;
    private LinearLayout treeSection;
    private PickerRow tree;
    private TextView worktreeNote;
    private LinearLayout cwdSection;
    private EditText cwd;
    private PickerRow agent;

    private Map<String, LaunchCatalog.Start> templates;
    private final Map<String, String> taskTitles = new LinkedHashMap<>();
    private boolean selectedStart;
    private int taskRequest;
    private JSONObject facts;
    private JSONObject parent;

    private String s(int id) {
        return a.getString(id);
    }

    SessionLaunch(SessionDialogs dialogs, String task, String parentId) {
        this.dialogs = dialogs;
        this.a = dialogs.a;
        this.suggestedTask = task == null ? "" : task;
        this.parentId = parentId == null ? "" : parentId;
        this.remembered = a.getSharedPreferences(
                "session-launch-" + android.net.Uri.encode(
                        a.session.serverUrl + "|" + a.session.user + "|" + a.session.projectId),
                0);
    }

    private JSONObject optional(String path) throws ApiException {
        try {
            return a.api.get(path);
        } catch (ApiException error) {
            if (error.isSignedOut()) throw error;
            return new JSONObject();
        }
    }

    private JSONObject optionalFresh(String path) throws ApiException {
        try {
            return a.api.getFresh(path);
        } catch (ApiException error) {
            if (error.isSignedOut()) throw error;
            return new JSONObject();
        }
    }

    void open() {
        if (a.session.isReadOnly() || "read".equals(a.session.projectAccess)) return;
        a.call(() -> {
            JSONObject catalog = a.api.getFresh("/api/agent-sessions/presets");
            JSONObject gate = catalog.optJSONObject("launch");
            if (gate != null && !gate.optBoolean("allowed", true)) {
                throw new ApiException(403, gate.optString("code"),
                        gate.optString("message", s(R.string.sl_blocked)));
            }
            if ("ark-demo".equals(a.session.projectId)) {
                throw new ApiException(403, "DEMO_PROJECT", s(R.string.sl_demo));
            }
            JSONObject boot = optional("/api/bootstrap").optJSONObject("project");
            if (boot != null && boot.optBoolean("demo")) {
                throw new ApiException(403, "DEMO_PROJECT", s(R.string.sl_demo));
            }
            try (InputStream in = a.getAssets().open("session-start.json");
                 Scanner reader = new Scanner(in, "UTF-8").useDelimiter("\\A")) {
                catalog.put("builtins", new JSONObject(reader.next()));
            }
            JSONObject devResp = optionalFresh("/api/devices");
            JSONObject workResp = optionalFresh("/api/workers");
            catalog.put("trees", optional("/api/worktrees")).put("library", optional("/api/prompts"))
                    .put("units", optional("/api/units?limit=400&facets=0"))
                    .put("facts", optional("/api/agent-sessions/start?task=" + ArkClient.enc(suggestedTask)))
                    .put("workers_resp", workResp).put("devices_resp", devResp.has("devices") ? devResp : workResp);
            if (!parentId.isEmpty()) {
                catalog.put("parent", optional("/api/agent-sessions/" + ArkClient.enc(parentId))
                        .optJSONObject("session"));
            }
            return catalog;
        }, this::render);
    }

    private static LaunchCatalog.Option opt(String id, String label) {
        return new LaunchCatalog.Option(id, label);
    }

    private static List<LaunchCatalog.Option> rows(JSONArray data, boolean requireAvailable) {
        List<LaunchCatalog.Option> list = new ArrayList<>();
        for (JSONObject row : SessionThread.objects(data)) {
            String id = LaunchCatalog.text(row, "id");
            if (!id.isEmpty() && (!requireAvailable || row.optBoolean("available"))) {
                list.add(new LaunchCatalog.Option(id, row.optString("label", id), true, row));
            }
        }
        return list;
    }

    // --------------------------------------------------- Reusable ARK PickerRow

    private final class PickerRow {
        final LinearLayout host;
        final View topDivider;
        final LinearLayout row;
        final TextView valueView;
        final int nameRes;
        List<LaunchCatalog.Option> options = Collections.emptyList();
        LaunchCatalog.Option selected = opt("", "");
        Runnable change = Async.NOOP;

        PickerRow(LinearLayout container, int nameRes, boolean withTopDivider) {
            this.nameRes = nameRes;
            host = Ui.column(a);
            topDivider = withTopDivider ? Ui.divider(a) : null;
            if (topDivider != null) host.addView(topDivider);

            row = Ui.row(a);
            row.setGravity(Gravity.CENTER_VERTICAL);
            row.setMinimumHeight(Ui.dp(a, 44));
            row.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));

            TextView labelTv = Ui.oneLine(Ui.label(a, s(nameRes), 14f,
                    ZhihuReviewCardView.zhihuTitle(a), false));
            row.addView(labelTv, Ui.lp(Ui.WRAP, Ui.WRAP));

            valueView = Ui.oneLine(Ui.label(a, "", 13.5f, ZhihuReviewCardView.zhihuMuted(a), true));
            valueView.setGravity(Gravity.END);
            valueView.setEllipsize(TextUtils.TruncateAt.END);
            row.addView(valueView, Ui.margins(a, 0, Ui.WRAP, 12, 0, 4, 0));
            ((LinearLayout.LayoutParams) valueView.getLayoutParams()).weight = 1f;

            TextView chevron = Ui.label(a, "▾", 13.5f, Ui.faint(a), true);
            row.addView(chevron, Ui.lp(Ui.WRAP, Ui.WRAP));

            Ui.clickable(row, v -> choose());
            host.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
            container.addView(host, Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        void reset(List<LaunchCatalog.Option> list, String... defaults) {
            options = list == null ? Collections.emptyList() : list;
            host.setVisibility(options.isEmpty() ? View.GONE : View.VISIBLE);
            LaunchCatalog.Option first = null;
            for (LaunchCatalog.Option item : options) {
                if (item.enabled) {
                    first = item;
                    break;
                }
            }
            selected = first == null ? opt("", "") : first;
            outer:
            for (String id : defaults) {
                if (id == null) continue;
                for (LaunchCatalog.Option item : options) {
                    if (item.enabled && item.id.equals(id)) {
                        selected = item;
                        break outer;
                    }
                }
            }
            updateDisplay();
            row.setEnabled(first != null);
        }

        private void updateDisplay() {
            valueView.setText(selected.label);
            boolean isDefault = selected.id.isEmpty();
            valueView.setTextColor(isDefault
                    ? ZhihuReviewCardView.zhihuMuted(a)
                    : ZhihuReviewCardView.zhihuTitle(a));
        }

        void choose() {
            if (options.isEmpty()) return;
            ActionSheet.Builder sheet = ActionSheet.with(a).title(nameRes);
            for (int i = 0; i < options.size(); i++) {
                LaunchCatalog.Option opt = options.get(i);
                String[] parts = opt.label.split(" · ", 2);
                ActionSheet.Item item = ActionSheet.Item.of("opt_" + i, parts[0], 0, 0, () -> {
                    if (!opt.enabled) return;
                    selected = opt;
                    updateDisplay();
                    change.run();
                }).withEnabled(opt.enabled);
                if (parts.length > 1) item = item.withSubtitle(parts[1]);
                if (opt == selected) item = item.withBadge("✓");
                sheet.add(item);
            }
            sheet.show();
        }

        String id() {
            return selected.id;
        }
    }

    // --------------------------------------------------- Main Sheet Render

    private void render(JSONObject catalog) {
        List<LaunchCatalog.Option> providers = rows(catalog.optJSONArray("presets"), true);
        if (providers.isEmpty()) {
            new ArkDialogs.Platform(a)
                    .setTitle(R.string.session_new)
                    .setMessage(R.string.sl_no_providers)
                    .setPositiveButton(android.R.string.ok, null)
                    .show();
            return;
        }
        List<String> order = Arrays.asList(
                "claude", "codex", "gemini", "antigravity", "dsh", "opencode", "cursor", "custom", "shell", "echo");
        providers.sort(Comparator.comparing((LaunchCatalog.Option p) -> p.data.optBoolean("demo"))
                .thenComparing(p -> "unauthenticated".equals(p.data.optString("provider_status")))
                .thenComparingInt(p -> {
                    int rank = order.indexOf(p.id);
                    return rank < 0 ? order.indexOf("custom") : rank;
                }));
        providerOptions = providers;

        JSONObject library = catalog.optJSONObject("library");
        String language = "zh".equals(a.getResources().getConfiguration().getLocales().get(0).getLanguage())
                ? "zh" : "en";
        templates = LaunchCatalog.starts(catalog.optJSONObject("builtins"), library, language, s(R.string.sl_free));
        facts = catalog.optJSONObject("facts");
        parent = catalog.optJSONObject("parent");
        workers = SessionLaunchUiFormat.parseWorkers(catalog.optJSONObject("workers_resp"));
        selectedWorker = SessionLaunchUiFormat.pickOnlineWorker(workers, remembered.getString("worker_id", ""));
        sessionType = SessionLaunchUiFormat.SESSION_TYPE_STANDARD;

        boolean dark = Ui.isDark(a);
        int canvas = ZhihuReviewCardView.zhihuCanvas(a);
        int surface = ZhihuReviewCardView.zhihuSurface(a);
        int titleColor = ZhihuReviewCardView.zhihuTitle(a);
        int muted = ZhihuReviewCardView.zhihuMuted(a);
        int border = Ui.border(a);
        int accent = Ui.primaryBtn(a);

        dialog = new AppCompatDialog(a, androidx.appcompat.R.style.Theme_AppCompat_Dialog);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);
        dialog.setCanceledOnTouchOutside(true);

        LinearLayout sheet = Ui.column(a);
        GradientDrawable sheetBg = new GradientDrawable();
        sheetBg.setColor(canvas);
        float topR = Ui.dp(a, 20);
        sheetBg.setCornerRadii(new float[]{topR, topR, topR, topR, 0, 0, 0, 0});
        sheetBg.setStroke(Ui.dp(a, 1), ColorUtils.setAlphaComponent(border, dark ? 170 : 120));
        sheet.setBackground(sheetBg);

        // 1. Pinned Top Sheet Header (handle + title + project pill + close X)
        LinearLayout headerWrap = Ui.column(a);
        GradientDrawable headerBg = new GradientDrawable();
        headerBg.setColor(surface);
        headerBg.setCornerRadii(new float[]{topR, topR, topR, topR, 0, 0, 0, 0});
        headerWrap.setBackground(headerBg);
        headerWrap.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 10), Ui.dp(a, 10));

        View handle = new View(a);
        handle.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(muted, 90), 0, a, 999));
        LinearLayout.LayoutParams handleLp = new LinearLayout.LayoutParams(Ui.dp(a, 36), Ui.dp(a, 4));
        handleLp.gravity = Gravity.CENTER_HORIZONTAL;
        handleLp.bottomMargin = Ui.dp(a, 10);
        headerWrap.addView(handle, handleLp);

        LinearLayout titleRow = Ui.row(a);
        titleRow.setGravity(Gravity.CENTER_VERTICAL);
        TextView titleTv = Ui.oneLine(Ui.label(a, s(R.string.session_new), 17f, titleColor, true));
        titleRow.addView(titleTv, Ui.lp(Ui.WRAP, Ui.WRAP));

        String projLabel = a.session != null && !a.session.projectName.isEmpty()
                ? a.session.projectName : "";
        if (!projLabel.isEmpty()) {
            TextView projPill = Ui.oneLine(Ui.label(a, projLabel, 11f, accent, true));
            projPill.setEllipsize(TextUtils.TruncateAt.END);
            projPill.setMaxWidth(Ui.dp(a, 150));
            projPill.setBackground(Ui.rounded(
                    ColorUtils.setAlphaComponent(accent, dark ? 36 : 20),
                    ColorUtils.setAlphaComponent(accent, dark ? 90 : 52), a, 999));
            projPill.setPadding(Ui.dp(a, 8), Ui.dp(a, 2.5f), Ui.dp(a, 8), Ui.dp(a, 2.5f));
            titleRow.addView(projPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        }

        titleRow.addView(new View(a), Ui.lp(0, 1, 1f));

        TextView closeBtn = Ui.label(a, "✕", 16f, muted, true);
        closeBtn.setGravity(Gravity.CENTER);
        closeBtn.setContentDescription(s(R.string.cancel));
        Ui.clickable(closeBtn, Async.dismiss(dialog));
        titleRow.addView(closeBtn, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 34)));
        headerWrap.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        sheet.addView(headerWrap, Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.addView(Ui.divider(a));

        // 2. Scrollable Middle Form Body
        ScrollView scroll = new ScrollView(a);
        scroll.setVerticalScrollBarEnabled(true);
        scroll.setOverScrollMode(View.OVER_SCROLL_IF_CONTENT_SCROLLS);
        scroll.setVerticalFadingEdgeEnabled(true);
        scroll.setFadingEdgeLength(Ui.dp(a, 12));

        LinearLayout body = Ui.column(a);
        body.setFocusableInTouchMode(true);
        body.setPadding(Ui.dp(a, 12), Ui.dp(a, 12), Ui.dp(a, 12), Ui.dp(a, 16));

        // Card 0: Session Target Switcher (Server vs Remote PC) + Remote Computer / External Devices Card
        body.addView(buildSessionTypeSwitcher(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        remoteWorkerCard = buildRemoteWorkerCard();
        body.addView(remoteWorkerCard, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        deviceAffinityCard = new SessionDeviceAffinityCard(a, remembered.getString("preferred_devices", ""), this::refreshDevices);
        deviceAffinityCard.setDevices(SessionLaunchUiFormat.parseDevices(catalog.optJSONObject("devices_resp")));
        body.addView(deviceAffinityCard.view(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Card 1: Agent & Access
        body.addView(buildAgentAndAccessCard(), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Card 2: Task & First Message
        body.addView(buildTaskAndMessageCard(catalog), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // Card 3: Collapsible Advanced Options
        body.addView(buildAdvancedCard(catalog), Ui.lp(Ui.MATCH, Ui.WRAP));

        scroll.addView(body, new ScrollView.LayoutParams(Ui.MATCH, Ui.WRAP));
        sheet.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));

        // 3. Sticky Footer Action Bar
        sheet.addView(Ui.divider(a));
        LinearLayout footer = Ui.row(a);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        footer.setBackgroundColor(surface);
        footer.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 14));

        Button cancelBtn = Ui.button(a, s(R.string.cancel), false, false);
        cancelBtn.setOnClickListener(Async.dismiss(dialog));
        footer.addView(cancelBtn, Ui.margins(a, 0, Ui.WRAP, 0, 0, 10, 0));
        ((LinearLayout.LayoutParams) cancelBtn.getLayoutParams()).weight = 1f;

        launchButton = Ui.button(a, s(R.string.sl_launch), true, false); launchButton.setTag("submit"); launchButton.setOnClickListener(this);
        footer.addView(launchButton, Ui.lp(0, Ui.WRAP, 1.5f));
        sheet.addView(footer, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Wire state & listeners
        tree.reset(LaunchCatalog.worktrees(
                catalog.optJSONObject("trees"), s(R.string.sl_private), s(R.string.sl_busy), s(R.string.sl_dirty)),
                remembered.getString("worktree", ""));
        String initialPlatform = LaunchCatalog.text(parent, "platform").isEmpty()
                ? remembered.getString("platform", "")
                : parent.optString("platform");
        selectProviderById(initialPlatform);

        account.change = () -> models("");
        tree.change = () -> {
            treeChanged();
            refreshAdvancedSummary();
        };
        model.change = () -> modelChanged("");
        agent.change = this::refreshAdvancedSummary;
        start.change = () -> {
            selectedStart = true;
            updateStart();
        };
        task.setOnItemClickListener((l, v, i, id) -> refreshFacts());
        task.setOnFocusChangeListener((v, focus) -> {
            if (!focus) refreshFacts();
        });

        providerChanged();
        treeChanged();
        updateStart();
        syncWorkerUi();
        syncSessionTypeUi();
        refreshAdvancedSummary();

        // Constrain sheet height cleanly so ScrollView scrolls smoothly with pinned header & footer
        DisplayMetrics dm = a.getResources().getDisplayMetrics();
        int maxSheetH = Math.round(dm.heightPixels * 0.88f);
        sheet.setLayoutParams(new LinearLayout.LayoutParams(Ui.MATCH, maxSheetH));
        dialog.setContentView(sheet);

        Window win = dialog.getWindow();
        if (win != null) {
            win.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            win.setGravity(Gravity.BOTTOM);
            win.setLayout(WindowManager.LayoutParams.MATCH_PARENT, maxSheetH);
            win.setDimAmount(dark ? 0.62f : 0.42f);
            win.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE
                    | WindowManager.LayoutParams.SOFT_INPUT_STATE_HIDDEN);
        }
        dialog.show();
    }

    // --------------------------------------------------- Card 0: Session Target

    private View buildSessionTypeSwitcher() {
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        bar.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 12));
        int pad = Ui.dp(a, 4);
        bar.setPadding(pad, pad, pad, pad);

        stdTypeTab = Ui.oneLine(Ui.label(a, s(R.string.sl_type_standard), 13f,
                ZhihuReviewCardView.zhihuTitle(a), true));
        stdTypeTab.setGravity(Gravity.CENTER);
        stdTypeTab.setMinimumHeight(Ui.dp(a, 36));
        stdTypeTab.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
        Ui.clickable(stdTypeTab, v -> {
            if (!SessionLaunchUiFormat.SESSION_TYPE_STANDARD.equals(sessionType)) {
                sessionType = SessionLaunchUiFormat.SESSION_TYPE_STANDARD;
                syncSessionTypeUi();
                refreshAdvancedSummary();
            }
        });
        bar.addView(stdTypeTab, Ui.margins(a, 0, Ui.WRAP, 0, 0, 4, 0));
        ((LinearLayout.LayoutParams) stdTypeTab.getLayoutParams()).weight = 1f;

        remoteTypeTab = Ui.row(a);
        remoteTypeTab.setGravity(Gravity.CENTER);
        remoteTypeTab.setMinimumHeight(Ui.dp(a, 36));
        remoteTypeTab.setPadding(Ui.dp(a, 8), Ui.dp(a, 6), Ui.dp(a, 8), Ui.dp(a, 6));

        remoteTypeLabel = Ui.oneLine(Ui.label(a, s(R.string.sl_type_remote), 13f,
                ZhihuReviewCardView.zhihuMuted(a), false));
        remoteTypeTab.addView(remoteTypeLabel, Ui.lp(Ui.WRAP, Ui.WRAP));

        remoteOnlinePill = Ui.oneLine(Ui.label(a, "", 10.5f, ZhihuReviewCardView.zhihuMuted(a), true));
        remoteOnlinePill.setPadding(Ui.dp(a, 6), Ui.dp(a, 1.5f), Ui.dp(a, 6), Ui.dp(a, 1.5f));
        remoteTypeTab.addView(remoteOnlinePill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));

        Ui.clickable(remoteTypeTab, v -> {
            if (!SessionLaunchUiFormat.SESSION_TYPE_REMOTE_WORKER.equals(sessionType)) {
                sessionType = SessionLaunchUiFormat.SESSION_TYPE_REMOTE_WORKER;
                syncSessionTypeUi();
                refreshAdvancedSummary();
            }
        });
        bar.addView(remoteTypeTab, Ui.lp(0, Ui.WRAP, 1.15f));
        return bar;
    }

    private LinearLayout buildRemoteWorkerCard() {
        boolean dark = Ui.isDark(a);
        int accent = Ui.primaryBtn(a);
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 12));

        // Top row: Target Remote PC picker + Refresh button
        LinearLayout topRow = Ui.row(a);
        topRow.setGravity(Gravity.CENTER_VERTICAL);

        LinearLayout pickerArea = Ui.row(a);
        pickerArea.setGravity(Gravity.CENTER_VERTICAL);
        pickerArea.setMinimumHeight(Ui.dp(a, 40));
        pickerArea.addView(Ui.oneLine(Ui.label(a, s(R.string.sl_worker_select), 13.5f,
                ZhihuReviewCardView.zhihuTitle(a), true)), Ui.lp(Ui.WRAP, Ui.WRAP));

        workerValueView = Ui.oneLine(Ui.label(a, "", 13f, ZhihuReviewCardView.zhihuMuted(a), true));
        workerValueView.setGravity(Gravity.END);
        workerValueView.setEllipsize(TextUtils.TruncateAt.END);
        pickerArea.addView(workerValueView, Ui.margins(a, 0, Ui.WRAP, 10, 0, 4, 0));
        ((LinearLayout.LayoutParams) workerValueView.getLayoutParams()).weight = 1f;
        pickerArea.addView(Ui.label(a, "▾", 13f, Ui.faint(a), true), Ui.lp(Ui.WRAP, Ui.WRAP));
        pickerArea.setTag("worker"); Ui.clickable(pickerArea, this);
        topRow.addView(pickerArea, Ui.lp(0, Ui.WRAP, 1f));

        workerRefreshBtn = Ui.oneLine(Ui.label(a, s(R.string.refresh), 12f, accent, true));
        workerRefreshBtn.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(accent, dark ? 36 : 20),
                ColorUtils.setAlphaComponent(accent, dark ? 92 : 52), a, 999));
        workerRefreshBtn.setPadding(Ui.dp(a, 10), Ui.dp(a, 5), Ui.dp(a, 10), Ui.dp(a, 5));
        workerRefreshBtn.setTag("refresh_w");
        Ui.clickable(workerRefreshBtn, this);
        topRow.addView(workerRefreshBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        card.addView(topRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Status hint pill/line
        workerStatusHint = Ui.label(a, "", 12f, ZhihuReviewCardView.zhihuMuted(a), false);
        workerStatusHint.setLineSpacing(Ui.dp(a, 2), 1f);
        card.addView(workerStatusHint, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));

        // Collapsible manual connect CLI command box
        card.addView(Ui.divider(a));
        LinearLayout cmdHeader = Ui.row(a);
        cmdHeader.setGravity(Gravity.CENTER_VERTICAL);
        cmdHeader.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 4));
        cmdHeader.addView(Ui.label(a, s(R.string.sl_worker_cmd_toggle), 12.5f,
                ZhihuReviewCardView.zhihuMuted(a), true), Ui.lp(0, Ui.WRAP, 1f));
        workerCmdToggleArrow = Ui.label(a, "▸", 12.5f, Ui.faint(a), true);
        cmdHeader.addView(workerCmdToggleArrow, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(cmdHeader, v -> {
            workerCmdExpanded = !workerCmdExpanded;
            workerCmdBody.setVisibility(workerCmdExpanded ? View.VISIBLE : View.GONE);
            workerCmdToggleArrow.setText(workerCmdExpanded ? "▾" : "▸");
        });
        card.addView(cmdHeader, Ui.lp(Ui.MATCH, Ui.WRAP));

        workerCmdBody = Ui.column(a);
        workerCmdBody.setVisibility(View.GONE);
        workerCmdBody.setPadding(0, Ui.dp(a, 4), 0, 0);

        workerCmdBody.addView(Ui.label(a, s(R.string.sl_worker_cmd_hint), 11.5f,
                ZhihuReviewCardView.zhihuMuted(a), false),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        workerCmdPre = Ui.label(a, "", 11.5f, ZhihuReviewCardView.zhihuTitle(a), false);
        workerCmdPre.setTypeface(Typeface.MONOSPACE);
        workerCmdPre.setTextIsSelectable(true);
        workerCmdPre.setLineSpacing(Ui.dp(a, 2), 1f);
        workerCmdPre.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuPillBg(a),
                ColorUtils.setAlphaComponent(Ui.border(a), 120), a, 8));
        workerCmdPre.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        workerCmdBody.addView(workerCmdPre, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        LinearLayout cmdActions = Ui.row(a);
        cmdActions.setGravity(Gravity.CENTER_VERTICAL);
        TextView mintBtn = pillActionButton(s(R.string.sl_worker_mint_token), accent, dark);
        Ui.clickable(mintBtn, v -> mintWorkerToken(mintBtn));
        cmdActions.addView(mintBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        TextView copyBtn = pillActionButton(s(R.string.sl_worker_copy_cmd),
                ZhihuReviewCardView.zhihuTitle(a), dark);
        Ui.clickable(copyBtn, v -> {
            String cmd = workerCmdPre.getText().toString();
            ActionSheet.copyToClipboard(a, "ARK Worker", cmd);
            a.toast(s(R.string.sl_worker_copied));
        });
        cmdActions.addView(copyBtn, Ui.lp(Ui.WRAP, Ui.WRAP));
        workerCmdBody.addView(cmdActions, Ui.lp(Ui.MATCH, Ui.WRAP));

        card.addView(workerCmdBody, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    private TextView pillActionButton(String label, int color, boolean dark) {
        TextView tv = Ui.oneLine(Ui.label(a, label, 12f, color, true));
        tv.setBackground(Ui.rounded(
                ColorUtils.setAlphaComponent(color, dark ? 32 : 16),
                ColorUtils.setAlphaComponent(color, dark ? 84 : 46), a, 999));
        tv.setPadding(Ui.dp(a, 11), Ui.dp(a, 5.5f), Ui.dp(a, 11), Ui.dp(a, 5.5f));
        return tv;
    }

    private void syncSessionTypeUi() {
        boolean isRemote = SessionLaunchUiFormat.SESSION_TYPE_REMOTE_WORKER.equals(sessionType);
        boolean dark = Ui.isDark(a);
        int accent = Ui.primaryBtn(a);
        int muted = ZhihuReviewCardView.zhihuMuted(a);

        stdTypeTab.setBackground(!isRemote
                ? Ui.rounded(accent, 0, a, 9)
                : Ui.rounded(Color.TRANSPARENT, 0, a, 9));
        stdTypeTab.setTextColor(!isRemote ? Color.WHITE : muted);
        stdTypeTab.setTypeface(null, !isRemote ? Typeface.BOLD : Typeface.NORMAL);

        remoteTypeTab.setBackground(isRemote
                ? Ui.rounded(accent, 0, a, 9)
                : Ui.rounded(Color.TRANSPARENT, 0, a, 9));
        remoteTypeLabel.setTextColor(isRemote ? Color.WHITE : muted);
        remoteTypeLabel.setTypeface(null, isRemote ? Typeface.BOLD : Typeface.NORMAL);

        int onlineN = SessionLaunchUiFormat.countOnline(workers);
        remoteOnlinePill.setText(onlineN > 0
                ? a.getString(R.string.sl_worker_online_n, onlineN)
                : s(R.string.sl_worker_none_short));
        if (isRemote) {
            remoteOnlinePill.setTextColor(Color.WHITE);
            remoteOnlinePill.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(Color.WHITE, 46), 0, a, 999));
        } else if (onlineN > 0) {
            int ok = Ui.semOk(a);
            remoteOnlinePill.setTextColor(ok);
            remoteOnlinePill.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(ok, dark ? 38 : 22), 0, a, 999));
        } else {
            remoteOnlinePill.setTextColor(muted);
            remoteOnlinePill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        }

        remoteWorkerCard.setVisibility(isRemote ? View.VISIBLE : View.GONE);
        if (deviceAffinityCard != null) deviceAffinityCard.setVisible(!isRemote);
        if (treeSection != null) treeSection.setVisibility(isRemote ? View.GONE : View.VISIBLE);
        if (cwdSection != null) {
            boolean showCwd = !isRemote && tree != null && tree.id().isEmpty();
            cwdSection.setVisibility(showCwd ? View.VISIBLE : View.GONE);
        }
    }

    private void syncWorkerUi() {
        int onlineN = SessionLaunchUiFormat.countOnline(workers);
        if (selectedWorker != null && !selectedWorker.online) {
            selectedWorker = SessionLaunchUiFormat.pickOnlineWorker(workers, "");
        }
        if (selectedWorker != null) {
            workerValueView.setText(selectedWorker.name);
            workerValueView.setTextColor(ZhihuReviewCardView.zhihuTitle(a));
            String execStr = s(selectedWorker.allowExec ? R.string.sl_worker_exec_on : R.string.sl_worker_exec_off);
            workerStatusHint.setText(a.getString(R.string.sl_worker_selected_hint,
                    selectedWorker.syncedFiles, execStr));
            workerStatusHint.setTextColor(Ui.semOk(a));
        } else {
            workerValueView.setText(s(R.string.sl_worker_empty_opt));
            workerValueView.setTextColor(ZhihuReviewCardView.zhihuMuted(a));
            workerStatusHint.setText(workers.isEmpty()
                    ? s(R.string.sl_worker_empty_hint)
                    : s(R.string.sl_worker_all_offline));
            workerStatusHint.setTextColor(Ui.semWarnSolid(a));
            // Auto-expand manual command helper when no remote PC is online yet.
            if (!workerCmdExpanded && onlineN == 0) {
                workerCmdExpanded = true;
                workerCmdBody.setVisibility(View.VISIBLE);
                workerCmdToggleArrow.setText("▾");
            }
        }
        workerCmdPre.setText(SessionLaunchUiFormat.buildWorkerCommand(
                a.session == null ? "" : a.session.serverUrl, mintedWorkerToken));
    }

    private void chooseWorker() {
        if (workers.isEmpty()) {
            a.toast(s(R.string.sl_worker_empty_opt));
            return;
        }
        String onlineLbl = s(R.string.sl_worker_state_online);
        String offlineLbl = s(R.string.sl_worker_state_offline);
        ActionSheet.Builder sheet = ActionSheet.with(a).title(R.string.sl_worker_select);
        for (int i = 0; i < workers.size(); i++) {
            SessionLaunchUiFormat.WorkerInfo w = workers.get(i);
            String full = SessionLaunchUiFormat.formatWorkerOptionLabel(w, onlineLbl, offlineLbl);
            String[] parts = full.split(" · ", 2);
            ActionSheet.Item item = ActionSheet.Item.of("worker_" + i, parts[0], 0, 0, () -> {
                if (!w.online) return;
                selectedWorker = w;
                syncWorkerUi();
            }).withEnabled(w.online);
            if (parts.length > 1) item = item.withSubtitle(parts[1]);
            if (selectedWorker != null && w.id.equals(selectedWorker.id)) item = item.withBadge("✓");
            sheet.add(item);
        }
        sheet.show();
    }

    private void refreshWorkers() {
        if (refreshingWorkers) return;
        refreshingWorkers = true;
        workerRefreshBtn.setEnabled(false);
        workerRefreshBtn.setAlpha(0.55f);
        String keepId = selectedWorker != null ? selectedWorker.id : remembered.getString("worker_id", "");
        Async.run(a, () -> optionalFresh("/api/workers"), res -> {
            refreshingWorkers = false; workerRefreshBtn.setEnabled(true); workerRefreshBtn.setAlpha(1f);
            if (dialog == null || !dialog.isShowing()) return;
            workers = SessionLaunchUiFormat.parseWorkers(res);
            selectedWorker = SessionLaunchUiFormat.pickOnlineWorker(workers, keepId);
            syncWorkerUi(); syncSessionTypeUi();
        }, err -> { refreshingWorkers = false; workerRefreshBtn.setEnabled(true); workerRefreshBtn.setAlpha(1f); a.toastError(err); });
    }

    private void refreshDevices() {
        if (deviceAffinityCard == null) return;
        deviceAffinityCard.setRefreshing(true);
        Async.run(a, () -> { JSONObject r = optionalFresh("/api/devices"); return r.has("devices") ? r : optionalFresh("/api/workers"); }, res -> {
            deviceAffinityCard.setRefreshing(false);
            if (dialog != null && dialog.isShowing()) deviceAffinityCard.setDevices(SessionLaunchUiFormat.parseDevices(res));
        }, err -> { deviceAffinityCard.setRefreshing(false); a.toastError(err); });
    }

    private void mintWorkerToken(TextView btn) {
        btn.setEnabled(false);
        btn.setAlpha(0.55f);
        Async.run(a, Async.postKv(a.api, "/api/workers/token", "name", "cli"), res -> {
            btn.setEnabled(true);
            btn.setAlpha(1f);
            if (dialog == null || !dialog.isShowing()) return;
            String tok = res == null ? "" : res.optString("token", "");
            if (!tok.isEmpty()) {
                mintedWorkerToken = tok;
                syncWorkerUi();
                a.toast(s(R.string.sl_worker_token_ready));
            }
        }, err -> {
            btn.setEnabled(true);
            btn.setAlpha(1f);
            a.toastError(err);
        });
    }

    // --------------------------------------------------- Card 1: Agent & Access

    private View buildAgentAndAccessCard() {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 14), Ui.dp(a, 6));

        card.addView(sectionLabel(R.string.sl_section_agent),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Horizontal 1-tap provider chips
        HorizontalScrollView hscroll = new HorizontalScrollView(a);
        hscroll.setHorizontalScrollBarEnabled(false);
        providerChipRow = Ui.row(a);
        providerChipRow.setGravity(Gravity.CENTER_VERTICAL);
        hscroll.addView(providerChipRow);
        card.addView(hscroll, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Account, Model (+ custom), Effort
        account = new PickerRow(card, R.string.sl_account, true);
        model = new PickerRow(card, R.string.prefs_model, true);
        customModel = styledInput(s(R.string.sl_custom), false);
        customModel.setVisibility(View.GONE);
        card.addView(customModel, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        effort = new PickerRow(card, R.string.sw_effort, true);

        // Inline Segmented Access Mode row (Read-only / Full access)
        accessRowHost = Ui.column(a);
        accessRowHost.addView(Ui.divider(a));
        LinearLayout accRow = Ui.row(a);
        accRow.setGravity(Gravity.CENTER_VERTICAL);
        accRow.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        accRow.addView(Ui.label(a, s(R.string.sw_access), 14f,
                ZhihuReviewCardView.zhihuTitle(a), false), Ui.lp(0, Ui.WRAP, 1f));
        accessSegmentBox = Ui.row(a);
        accessSegmentBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        int pad = Ui.dp(a, 2.5f);
        accessSegmentBox.setPadding(pad, pad, pad, pad);
        accRow.addView(accessSegmentBox, Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
        accessRowHost.addView(accRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        card.addView(accessRowHost, Ui.lp(Ui.MATCH, Ui.WRAP));

        return card;
    }

    private void selectProviderById(String preferredId) {
        LaunchCatalog.Option chosen = providerOptions.get(0);
        if (preferredId != null && !preferredId.isEmpty()) {
            for (LaunchCatalog.Option p : providerOptions) {
                if (p.id.equals(preferredId)) {
                    chosen = p;
                    break;
                }
            }
        }
        selectedProvider = chosen;
        renderProviderChips();
    }

    private void renderProviderChips() {
        providerChipRow.removeAllViews();
        boolean dark = Ui.isDark(a);
        int accent = Ui.primaryBtn(a);
        int border = Ui.border(a);
        for (int i = 0; i < providerOptions.size(); i++) {
            LaunchCatalog.Option p = providerOptions.get(i);
            boolean active = p == selectedProvider;
            boolean unauth = "unauthenticated".equals(p.data.optString("provider_status"));
            LinearLayout chip = Ui.row(a);
            chip.setGravity(Gravity.CENTER_VERTICAL);
            chip.setMinimumHeight(Ui.dp(a, 34));
            chip.setPadding(Ui.dp(a, 11), Ui.dp(a, 6), Ui.dp(a, 11), Ui.dp(a, 6));
            chip.setBackground(active
                    ? Ui.rounded(ColorUtils.setAlphaComponent(accent, dark ? 48 : 26), accent, a, 999)
                    : Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a),
                    ColorUtils.setAlphaComponent(border, dark ? 140 : 110), a, 999));

            View dot = new View(a);
            GradientDrawable dotBg = new GradientDrawable();
            dotBg.setShape(GradientDrawable.OVAL);
            dotBg.setColor(unauth ? Ui.semWarnSolid(a) : (active ? accent : Ui.semOk(a)));
            dot.setBackground(dotBg);
            chip.addView(dot, Ui.margins(a, Ui.dp(a, 6), Ui.dp(a, 6), 0, 0, 6, 0));

            TextView lbl = Ui.oneLine(Ui.label(a, p.label, 12.5f,
                    active ? accent : ZhihuReviewCardView.zhihuTitle(a), active));
            chip.addView(lbl, Ui.lp(Ui.WRAP, Ui.WRAP));

            Ui.clickable(chip, v -> {
                if (selectedProvider != p) {
                    selectedProvider = p;
                    renderProviderChips();
                    providerChanged();
                }
            });
            providerChipRow.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0,
                    i == providerOptions.size() - 1 ? 0 : 7, 0));
        }
    }

    private void renderAccessSegments() {
        accessSegmentBox.removeAllViews();
        accessRowHost.setVisibility(accessOptions.isEmpty() ? View.GONE : View.VISIBLE);
        int accent = Ui.primaryBtn(a);
        int muted = ZhihuReviewCardView.zhihuMuted(a);
        for (LaunchCatalog.Option mode : accessOptions) {
            boolean active = mode == selectedAccess;
            TextView pill = Ui.oneLine(Ui.label(a, mode.label, 12f,
                    active ? Color.WHITE : muted, active));
            pill.setGravity(Gravity.CENTER);
            pill.setPadding(Ui.dp(a, 11), Ui.dp(a, 5), Ui.dp(a, 11), Ui.dp(a, 5));
            pill.setBackground(active ? Ui.rounded(accent, 0, a, 999) : null);
            Ui.clickable(pill, v -> {
                if (selectedAccess != mode) {
                    selectedAccess = mode;
                    renderAccessSegments();
                }
            });
            accessSegmentBox.addView(pill, Ui.lp(Ui.WRAP, Ui.WRAP));
        }
    }

    // --------------------------------------------------- Card 2: Task & Message

    private View buildTaskAndMessageCard(JSONObject catalog) {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 12), Ui.dp(a, 14), Ui.dp(a, 12));

        card.addView(sectionLabel(R.string.sl_section_task),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        // Task input row with inline clear button
        card.addView(fieldLabel(R.string.sl_task), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        LinearLayout taskBox = Ui.row(a);
        taskBox.setGravity(Gravity.CENTER_VERTICAL);
        taskBox.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuPillBg(a),
                ColorUtils.setAlphaComponent(Ui.border(a), 140), a, 10));
        taskBox.setPadding(Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 6), Ui.dp(a, 2));

        task = new AutoCompleteTextView(a);
        task.setHint(s(R.string.sl_task_placeholder));
        task.setSingleLine(true);
        task.setTextSize(13.5f);
        task.setTextColor(ZhihuReviewCardView.zhihuTitle(a));
        task.setHintTextColor(ZhihuReviewCardView.zhihuMuted(a));
        task.setBackground(null);
        task.setPadding(0, Ui.dp(a, 8), 0, Ui.dp(a, 8));
        taskBox.addView(task, Ui.lp(0, Ui.WRAP, 1f));

        taskClearBtn = Ui.label(a, "✕", 13f, ZhihuReviewCardView.zhihuMuted(a), true);
        taskClearBtn.setGravity(Gravity.CENTER);
        taskClearBtn.setContentDescription(s(R.string.simple_search_history_clear));
        taskClearBtn.setVisibility(View.GONE);
        Ui.clickable(taskClearBtn, v -> {
            task.setText("");
            refreshFacts();
        });
        taskBox.addView(taskClearBtn, Ui.lp(Ui.dp(a, 30), Ui.dp(a, 30)));
        card.addView(taskBox, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        JSONObject unitsObj = catalog.optJSONObject("units");
        for (JSONObject unit : SessionThread.objects(unitsObj == null ? null : unitsObj.optJSONArray("items"))) {
            String uid = unit.optString("uid");
            if (!uid.isEmpty() && !unit.optBoolean("archived") && !"agent".equals(unit.optString("type"))) {
                taskTitles.put(uid, unit.optString("title"));
            }
        }
        List<String> suggestions = new ArrayList<>();
        for (Map.Entry<String, String> item : taskTitles.entrySet()) {
            suggestions.add(item.getKey() + " · " + item.getValue());
        }
        task.setAdapter(new ArrayAdapter<>(a, android.R.layout.simple_dropdown_item_1line, suggestions));
        task.setThreshold(1);
        String initialTask = suggestedTask.isEmpty() ? LaunchCatalog.text(parent, "task_ref") : suggestedTask;
        task.setText(initialTask, false);
        taskClearBtn.setVisibility(initialTask.isEmpty() ? View.GONE : View.VISIBLE);
        task.addTextChangedListener(new SimpleWatcher(() ->
                taskClearBtn.setVisibility(task.getText().length() > 0 ? View.VISIBLE : View.GONE)));

        // Start template selector + subtle tinted preview card
        start = new PickerRow(card, R.string.sl_start, true);
        preview = Ui.label(a, "", 12f, ZhihuReviewCardView.zhihuMuted(a), false);
        preview.setLineSpacing(Ui.dp(a, 2), 1f);
        preview.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        card.addView(preview, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        // First message multiline field
        card.addView(fieldLabel(R.string.sl_message), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        prompt = styledInput(s(R.string.sl_prompt_placeholder), true);
        card.addView(prompt, Ui.lp(Ui.MATCH, Ui.WRAP));

        return card;
    }

    // --------------------------------------------------- Card 3: Advanced Card

    private View buildAdvancedCard(JSONObject catalog) {
        LinearLayout card = surfaceCard();
        card.setPadding(Ui.dp(a, 14), Ui.dp(a, 4), Ui.dp(a, 14), Ui.dp(a, 4));

        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setMinimumHeight(Ui.dp(a, 44));
        header.setPadding(Ui.dp(a, 2), Ui.dp(a, 10), Ui.dp(a, 2), Ui.dp(a, 10));
        header.addView(Ui.oneLine(Ui.label(a, s(R.string.sl_advanced), 14f,
                ZhihuReviewCardView.zhihuTitle(a), true)), Ui.lp(Ui.WRAP, Ui.WRAP));

        advancedSummaryView = Ui.oneLine(Ui.label(a, "", 12f, ZhihuReviewCardView.zhihuMuted(a), false));
        advancedSummaryView.setGravity(Gravity.END);
        advancedSummaryView.setEllipsize(TextUtils.TruncateAt.END);
        header.addView(advancedSummaryView, Ui.margins(a, 0, Ui.WRAP, 10, 0, 6, 0));
        ((LinearLayout.LayoutParams) advancedSummaryView.getLayoutParams()).weight = 1f;

        advancedChevron = Ui.label(a, "▸", 13.5f, Ui.faint(a), true);
        header.addView(advancedChevron, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(header, v -> {
            advancedExpanded = !advancedExpanded;
            advancedBody.setVisibility(advancedExpanded ? View.VISIBLE : View.GONE);
            advancedChevron.setText(advancedExpanded ? "▾" : "▸");
        });
        card.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));

        advancedBody = Ui.column(a);
        advancedBody.setVisibility(View.GONE);
        advancedBody.setPadding(0, 0, 0, Ui.dp(a, 8));
        advancedBody.addView(Ui.divider(a));

        // Session title
        advancedBody.addView(fieldLabel(R.string.sl_title), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 4));
        title = styledInput(s(R.string.sl_title_placeholder), false);
        title.setFilters(new InputFilter[]{new InputFilter.LengthFilter(160)});
        if (parent != null) {
            title.setText(a.getString(R.string.sl_child_title, SessionDialogs.title(parent)));
        }
        title.addTextChangedListener(new SimpleWatcher(this::refreshAdvancedSummary));
        advancedBody.addView(title, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        // Worktree (hidden in Remote PC mode)
        treeSection = Ui.column(a);
        tree = new PickerRow(treeSection, R.string.sl_tree, true);
        worktreeNote = Ui.label(a, "", 11.5f, ZhihuReviewCardView.zhihuMuted(a), false);
        worktreeNote.setPadding(Ui.dp(a, 2), 0, Ui.dp(a, 2), Ui.dp(a, 6));
        treeSection.addView(worktreeNote, Ui.lp(Ui.MATCH, Ui.WRAP));
        advancedBody.addView(treeSection, Ui.lp(Ui.MATCH, Ui.WRAP));

        // CWD (hidden when using worktree OR Remote PC mode)
        cwdSection = Ui.column(a);
        cwdSection.addView(fieldLabel(R.string.sl_cwd), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        cwd = styledInput(s(R.string.sl_cwd_placeholder), false);
        String parentCwd = LaunchCatalog.text(parent, "cwd");
        if (!".".equals(parentCwd) && !parentCwd.isEmpty()) cwd.setText(parentCwd);
        cwd.addTextChangedListener(new SimpleWatcher(this::refreshAdvancedSummary));
        cwdSection.addView(cwd, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        advancedBody.addView(cwdSection, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Agent profile
        agent = new PickerRow(advancedBody, R.string.sl_agent, true);

        card.addView(advancedBody, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    private void refreshAdvancedSummary() {
        if (advancedSummaryView == null) return;
        boolean isRemote = SessionLaunchUiFormat.SESSION_TYPE_REMOTE_WORKER.equals(sessionType);
        String summary = SessionLaunchUiFormat.advancedSummary(
                isRemote,
                title == null ? "" : title.getText().toString(),
                tree == null ? "" : tree.id(),
                tree == null ? "" : tree.selected.label,
                cwd == null ? "" : cwd.getText().toString(),
                agent == null ? "" : agent.id(),
                agent == null ? "" : agent.selected.label,
                s(R.string.sl_private),
                s(R.string.sl_remote_mode_short));
        advancedSummaryView.setText(summary);
    }

    // --------------------------------------------------- Form Logic (Preserved)

    private String taskId() {
        return task.getText().toString().split(" · ", 2)[0].trim().toUpperCase(Locale.ROOT);
    }

    private void refreshFacts() {
        int revision = ++taskRequest;
        String uid = taskId();
        Async.run(a, () -> optional("/api/agent-sessions/start?task=" + ArkClient.enc(uid)), res -> {
            if (revision == taskRequest && dialog != null && dialog.isShowing()) {
                facts = res;
                updateStart();
            }
        }, e -> {
            if (e.isSignedOut()) a.toastError(e);
        });
    }

    private void updateStart() {
        String selected = selectedStart
                ? start.id()
                : LaunchCatalog.initialStart(templates, LaunchCatalog.text(facts, "mode"),
                taskId(), remembered.getString("start", ""));
        List<LaunchCatalog.Option> options = new ArrayList<>();
        for (LaunchCatalog.Start row : templates.values()) {
            options.add(opt(row.id, row.title));
        }
        start.reset(options, selected);
        LaunchCatalog.Start selectedTemplate = templates.get(start.id());
        boolean warnMissingUnit = false;
        String text = "";
        if (selectedTemplate != null && selectedTemplate.needsUnit && taskId().isEmpty()) {
            text = s(R.string.sl_need_unit);
            warnMissingUnit = true;
        } else if (start.id().equals(LaunchCatalog.text(facts, "mode"))) {
            text = LaunchCatalog.text(facts, "summary");
        } else if ("free".equals(start.id())) {
            text = s(R.string.sl_free_hint);
        } else if (selectedTemplate != null) {
            try {
                String summary = startBody(selectedTemplate, taskId()).optString("text").trim();
                if (selectedTemplate.custom && summary.indexOf('\n') >= 0) {
                    summary = summary.substring(summary.indexOf('\n') + 1).trim();
                }
                text = summary.length() > 180 ? summary.substring(0, 180) + "…" : summary;
            } catch (JSONException invalid) {
                text = "";
            }
        }
        if (text.isEmpty()) {
            preview.setVisibility(View.GONE);
        } else {
            preview.setVisibility(View.VISIBLE);
            preview.setText(text);
            boolean dark = Ui.isDark(a);
            if (warnMissingUnit) {
                int warn = Ui.semWarnSolid(a);
                preview.setTextColor(warn);
                preview.setBackground(Ui.rounded(
                        ColorUtils.setAlphaComponent(warn, dark ? 32 : 18),
                        ColorUtils.setAlphaComponent(warn, dark ? 90 : 56), a, 8));
            } else {
                preview.setTextColor(ZhihuReviewCardView.zhihuMuted(a));
                preview.setBackground(Ui.rounded(
                        ZhihuReviewCardView.zhihuPillBg(a),
                        ColorUtils.setAlphaComponent(Ui.border(a), 100), a, 8));
            }
        }
    }

    private void providerChanged() {
        JSONObject p = selectedProvider.data;
        boolean same = selectedProvider.id.equals(remembered.getString("platform", ""));
        account.reset(
                LaunchCatalog.accounts(p, s(R.string.sl_server), s(R.string.sl_unavailable)),
                same ? remembered.getString("account", "") : null,
                p.optString("default_account"),
                "server");

        List<LaunchCatalog.Option> modes = new ArrayList<>();
        JSONArray permissions = p.optJSONArray("permission_modes");
        if (permissions == null) permissions = p.optJSONArray("access_modes");
        for (String key : Arrays.asList("read_only", "full_access")) {
            if (permissions == null || LaunchCatalog.strings(permissions).contains(key)) {
                modes.add(opt(key, Labels.of(a, key)));
            }
        }
        if (modes.isEmpty()) modes.add(opt("read_only", Labels.of(a, "read_only")));
        accessOptions = modes;
        String wantedAccess = remembered.getString("access", "read_only");
        selectedAccess = modes.get(0);
        for (LaunchCatalog.Option m : modes) {
            if (m.id.equals(wantedAccess)) {
                selectedAccess = m;
                break;
            }
        }
        renderAccessSegments();

        String parentModel = selectedProvider.id.equals(LaunchCatalog.text(parent, "platform"))
                ? LaunchCatalog.text(parent, "model") : "";
        models(!parentModel.isEmpty() ? parentModel : (same ? remembered.getString("model", "") : ""));
        agents();
    }

    private void models(String wanted) {
        List<LaunchCatalog.Option> list = LaunchCatalog.models(selectedProvider.data, account.selected.data);
        list.add(0, opt("", s(R.string.ui_mode_default)));
        list.add(opt("__custom", s(R.string.sl_custom)));
        boolean known = false;
        for (LaunchCatalog.Option row : list) {
            if (row.id.equals(wanted)) {
                known = true;
                break;
            }
        }
        model.reset(list, known ? wanted : "__custom");
        customModel.setText(known ? "" : wanted);
        modelChanged(selectedProvider.id.equals(remembered.getString("platform", ""))
                ? remembered.getString("effort", "") : "");
    }

    private void modelChanged(String wanted) {
        customModel.setVisibility("__custom".equals(model.id()) ? View.VISIBLE : View.GONE);
        List<LaunchCatalog.Option> choices = new ArrayList<>();
        JSONArray available = model.selected.data.optJSONArray("efforts");
        if (available == null || available.length() == 0) {
            available = selectedProvider.data.optJSONArray("efforts");
        }
        if (available != null && available.length() > 0) {
            choices.add(opt("", s(R.string.ui_mode_default)));
            for (String e : LaunchCatalog.strings(available)) {
                choices.add(opt(e, e));
            }
        }
        effort.reset(choices, wanted);
    }

    private void treeChanged() {
        boolean isRemote = SessionLaunchUiFormat.SESSION_TYPE_REMOTE_WORKER.equals(sessionType);
        boolean privateDir = tree.id().isEmpty();
        cwd.setEnabled(privateDir && !isRemote);
        if (cwdSection != null) {
            cwdSection.setVisibility((privateDir && !isRemote) ? View.VISIBLE : View.GONE);
        }
        worktreeNote.setText(privateDir ? s(R.string.sl_private_hint) : tree.id());
        agents();
    }

    private void agents() {
        List<LaunchCatalog.Option> options = new ArrayList<>();
        for (LaunchCatalog.Option row : rows(selectedProvider.data.optJSONArray("agent_options"), false)) {
            if (!"project".equals(row.data.optString("scope")) || !tree.id().isEmpty()) {
                options.add(row);
            }
        }
        if (!options.isEmpty()) options.add(0, opt("", s(R.string.ui_mode_default)));
        agent.reset(options, selectedProvider.id.equals(remembered.getString("platform", ""))
                ? remembered.getString("agent", "") : "");
        refreshAdvancedSummary();
    }

    private JSONObject startBody(LaunchCatalog.Start start, String uid) throws JSONException {
        return LaunchCatalog.startBody(start, a.session.projectId, a.session.projectName, a.session.user,
                uid.isEmpty() ? s(R.string.sl_unit_hint) : uid);
    }

    private void submit() {
        String uid = taskId();
        String modelName = "__custom".equals(model.id())
                ? customModel.getText().toString().trim() : model.id();
        if ("__custom".equals(model.id()) && modelName.isEmpty()) {
            customModel.setError(s(R.string.sl_required));
            customModel.requestFocus();
            return;
        }
        LaunchCatalog.Start begin = templates.get(start.id());
        if (begin != null && begin.needsUnit && uid.isEmpty()) {
            task.setError(s(R.string.sl_need_unit));
            task.requestFocus();
            return;
        }
        boolean isRemote = SessionLaunchUiFormat.SESSION_TYPE_REMOTE_WORKER.equals(sessionType);
        String workerId = (isRemote && selectedWorker != null && selectedWorker.online)
                ? selectedWorker.id : "";
        if (!SessionLaunchUiFormat.isRemoteTargetValid(isRemote, workerId)) {
            a.toast(s(R.string.sl_worker_required));
            return;
        }

        String message = prompt.getText().toString().trim();
        String sessionTitle = title.getText().toString().trim();
        if (sessionTitle.isEmpty()) {
            sessionTitle = taskTitles.getOrDefault(uid, message.split("\n", 2)[0]);
            if (sessionTitle.length() > 60) sessionTitle = sessionTitle.substring(0, 60);
        }

        String worktreeVal = isRemote ? "" : tree.id();
        String cwdVal = (isRemote || !worktreeVal.isEmpty()) ? "" : cwd.getText().toString().trim();

        List<String> prefDevs = (!isRemote && deviceAffinityCard != null) ? deviceAffinityCard.selectedIds() : Collections.emptyList();
        JSONObject body;
        try {
            body = new JSONObject().put("platform", selectedProvider.id).put("task", uid).put("parent_id", parentId)
                    .put("title", sessionTitle).put("model", modelName).put("effort", effort.id())
                    .put("access_mode", selectedAccess.id).put("worktree", worktreeVal).put("cwd", cwdVal)
                    .put("agent", agent.id()).put("model_account", account.id()).put("prompt", message)
                    .put("session_type", sessionType).put("worker_id", workerId)
                    .put("preferred_devices", new JSONArray(prefDevs))
                    .put("start", startBody(begin, uid)).put("client_request_id", requestId);
        } catch (JSONException invalid) { a.toast(invalid.getMessage()); return; }

        launchButton.setEnabled(false); launchButton.setText(R.string.sl_launching);
        Async.run(a, () -> {
            if (!uid.isEmpty() && !taskTitles.containsKey(uid)) a.api.getFresh("/api/units/" + ArkClient.enc(uid));
            return a.api.post("/api/agent-sessions", body);
        }, result -> {
            SharedPreferences.Editor pref = remembered.edit();
            for (String key : new String[]{"platform", "model", "effort", "worktree", "agent"}) pref.putString(key, body.optString(key));
            pref.putString("account", body.optString("model_account")).putString("access", body.optString("access_mode"))
                    .putString("start", begin != null ? begin.id : "free");
            if (!workerId.isEmpty()) pref.putString("worker_id", workerId);
            if (!isRemote && deviceAffinityCard != null) pref.putString("preferred_devices", deviceAffinityCard.selectedCsv());
            pref.apply();
            if (dialog != null) dialog.dismiss();
            dialogs.open(result.optJSONObject("session"));
        }, error -> { launchButton.setEnabled(true); launchButton.setText(R.string.sl_launch); a.toastError(error); });
    }

    // --------------------------------------------------- UI Helpers

    private LinearLayout surfaceCard() {
        LinearLayout card = Ui.column(a);
        card.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuSurface(a), Ui.border(a), a, 14));
        return card;
    }

    private TextView sectionLabel(int resId) {
        return Ui.label(a, s(resId), 12f, ZhihuReviewCardView.zhihuMuted(a), true);
    }

    private TextView fieldLabel(int resId) {
        return Ui.label(a, s(resId), 12.5f, ZhihuReviewCardView.zhihuMuted(a), false);
    }

    private EditText styledInput(String hint, boolean multiline) {
        EditText et = new EditText(a);
        et.setHint(hint);
        et.setTextSize(13.5f);
        et.setTextColor(ZhihuReviewCardView.zhihuTitle(a));
        et.setHintTextColor(ZhihuReviewCardView.zhihuMuted(a));
        et.setBackground(Ui.rounded(
                ZhihuReviewCardView.zhihuPillBg(a),
                ColorUtils.setAlphaComponent(Ui.border(a), 140), a, 10));
        et.setPadding(Ui.dp(a, 11), Ui.dp(a, 10), Ui.dp(a, 11), Ui.dp(a, 10));
        if (multiline) {
            et.setInputType(InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_MULTI_LINE);
            et.setMinLines(3);
            et.setMaxLines(6);
            et.setGravity(Gravity.TOP | Gravity.START);
        } else {
            et.setInputType(InputType.TYPE_CLASS_TEXT);
            et.setSingleLine(true);
        }
        return et;
    }

    private static final class SimpleWatcher implements TextWatcher {
        private final Runnable onAfter;

        SimpleWatcher(Runnable onAfter) {
            this.onAfter = onAfter;
        }

        @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
        @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
        @Override public void afterTextChanged(Editable s) {
            onAfter.run();
        }
    }
}
