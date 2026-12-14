/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.DialogInterface;
import android.text.InputType;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.SeekBar;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.AutoApprovalModel;
import com.masteryip.arkstudio.model.AutoApprovalModel.Config;
import com.masteryip.arkstudio.model.AutoApprovalModel.Preference;
import com.masteryip.arkstudio.model.AutoApprovalModel.Record;
import com.masteryip.arkstudio.model.AutoApprovalModel.Redline;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.FlowLayout;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

import java.util.List;

/**
 * Project -> Agents -> Assistant Auto-Approval native settings section (T-0602 / T-0598).
 * Uses zero-lambda single dispatchers to stay lean on DEX classes and bytes.
 */
final class SettingsAutoApprovalSection implements View.OnClickListener,
        SeekBar.OnSeekBarChangeListener, Runnable {
    private final WorkspaceSettingsActivity a;
    private final boolean zh;
    private Config currentConfig;
    private boolean canEditPolicy;
    private boolean isStandalone;
    private LinearLayout hostContainer;
    private TextView thresholdValueView;

    SettingsAutoApprovalSection(WorkspaceSettingsActivity activity) {
        this.a = activity;
        this.zh = AutoApprovalUi.isZh(activity);
    }

    private String tr(String z, String e) {
        return zh ? z : e;
    }

    private void addSegmentRow(LinearLayout card, String[] labels, String prefix, String[] values, String active) {
        LinearLayout row = Ui.row(a);
        for (int i = 0; i < values.length; i++) {
            Button b = Ui.segment(a, labels[i], values[i].equals(active));
            b.setEnabled(canEditPolicy);
            b.setTag(prefix + values[i]);
            b.setOnClickListener(this);
            row.addView(b, Ui.margins(a, 0, Ui.WRAP, i == 0 ? 0 : 4, 0, 0, 0));
            ((LinearLayout.LayoutParams) b.getLayoutParams()).weight = 1;
        }
        card.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
    }

    void renderStandalone() {
        if (UiModeStore.isSimpleMode(a, a.session)) {
            a.doneRefreshing();
            SettingsUi.infoNote(a, a.content, AutoApprovalModel.tr(zh,
                    "简单模式隐藏此项，请切换高级模式配置。",
                    "Hidden in Simple Mode. Switch to Advanced mode."));
            return;
        }
        isStandalone = true;
        mountSlot();
        runTask(Task.LOAD, a.generation, true, null, null, null);
    }

    void renderCard() {
        isStandalone = false;
        mountSlot();
        runTask(Task.LOAD, a.generation, false, null, null, null);
    }

    private void mountSlot() {
        hostContainer = Ui.column(a);
        a.content.addView(hostContainer, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private void refreshInPlace() {
        if (a.isFinishing() || a.isDestroyed()) return;
        runTask(Task.LOAD, a.generation, isStandalone, null, null, null);
    }

    private LinearLayout sectionCard(
            String title, String lead, String pillText, int pillColor, int pillFill) {
        return SettingsUi.sectionCard(
                a, hostContainer != null ? hostContainer : a.content,
                title, lead, pillText, pillColor, pillFill);
    }

    @Override
    public void run() {
        refreshInPlace();
    }

    private void runTask(int op, int gen, boolean standalone, String path, JSONObject payload, String toastMsg) {
        Task t = new Task(this, op, gen, standalone, path, payload, toastMsg);
        Async.run(a, t, t, t);
    }

    private static final class Task implements Async.Work<JSONObject>, Async.Done<JSONObject>,
            Async.Failed, DialogInterface.OnShowListener, View.OnClickListener {
        static final int LOAD = 1;
        static final int PATCH = 2;
        static final int POST = 3;
        static final int DELETE = 4;
        static final int EVAL = 5;
        static final int DIALOG = 6;

        final SettingsAutoApprovalSection host;
        final int op;
        final int gen;
        final boolean standalone;
        final String path;
        final JSONObject payload;
        final String toastMsg;
        AlertDialog dialog;
        Preference existing;
        CheckBox negBox;
        EditText ruleIn, brIn, tagIn;

        Task(SettingsAutoApprovalSection host, int op, int gen, boolean standalone,
             String path, JSONObject payload, String toastMsg) {
            this.host = host;
            this.op = op;
            this.gen = gen;
            this.standalone = standalone;
            this.path = path;
            this.payload = payload;
            this.toastMsg = toastMsg;
        }

        @Override
        public JSONObject run() throws Exception {
            if (op == LOAD) {
                JSONObject bundle = new JSONObject();
                try {
                    bundle.put("cfg", host.a.api.getFresh("/api/auto-approval/config"));
                } catch (ApiException e) {
                    bundle.put("err_status", e.getStatus());
                    bundle.put("err_code", e.getCode() == null ? "" : e.getCode());
                    bundle.put("err_msg", e.getMessage() == null ? "" : e.getMessage());
                    return bundle;
                }
                try { bundle.put("prefs", host.a.api.getFresh("/api/auto-approval/preferences")); } catch (Exception ignored) {}
                try { bundle.put("recs", host.a.api.getFresh("/api/auto-approval/records?limit=40")); } catch (Exception ignored) {}
                return bundle;
            }
            if (op == PATCH) return host.a.api.patch(path, payload);
            if (op == DELETE) return host.a.api.delete(path);
            return host.a.api.post(path, payload);
        }

        @Override
        public void ok(JSONObject resp) {
            if (op == LOAD) {
                if (gen != host.a.generation || host.a.isFinishing() || host.a.isDestroyed()) return;
                if (standalone) host.a.doneRefreshing();
                host.onLoaded(resp);
                return;
            }
            if (dialog != null && dialog.isShowing()) dialog.dismiss();
            AutoApprovalUi.invalidateProject(host.a.session, AutoApprovalUi.effectivePid(host.a.session, ""));
            if (op == EVAL) {
                int n = resp.optInt("evaluated", 0);
                host.a.toast(AutoApprovalModel.tr(host.zh,
                        "已评估 " + n + " 项待处理事项", "Evaluated " + n + " waiting items"));
            } else if (toastMsg != null && !toastMsg.isEmpty()) {
                host.a.toast(toastMsg);
            }
            if (gen == host.a.generation && !host.a.isFinishing() && !host.a.isDestroyed()) {
                host.refreshInPlace();
            }
        }

        @Override
        public void error(ApiException err) {
            if (op == LOAD) {
                if (gen == host.a.generation && standalone) host.a.showError(err);
                return;
            }
            if (dialog != null && dialog.isShowing()) {
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(true);
            }
            host.a.toastError(err);
        }

        @Override
        public void onShow(DialogInterface d) {
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(this);
        }

        @Override
        public void onClick(View v) {
            String text = ruleIn.getText().toString().trim();
            if (text.isEmpty()) {
                ruleIn.setError(AutoApprovalModel.tr(host.zh, "规则描述不能为空", "Rule text required"));
                return;
            }
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(false);
            try {
                JSONObject body = AutoApprovalModel.buildPreferenceBody(
                        negBox.isChecked() ? "negative" : "positive",
                        text,
                        existing == null ? "" : existing.sourceUid,
                        existing == null ? "" : existing.unitType,
                        existing == null ? "" : existing.reviewKind,
                        AutoApprovalModel.splitCsv(brIn.getText().toString()),
                        AutoApprovalModel.splitCsv(tagIn.getText().toString()),
                        existing == null || existing.enabled);
                String target = existing == null
                        ? "/api/auto-approval/preferences"
                        : "/api/auto-approval/preferences/" + ArkClient.enc(existing.id);
                Task submit = new Task(host, existing == null ? POST : PATCH, host.a.generation, false, target, body, "");
                submit.dialog = dialog;
                Async.run(host.a, submit, submit, submit);
            } catch (Exception e) {
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(true);
            }
        }
    }

    private void onLoaded(JSONObject bundle) {
        LinearLayout prev = hostContainer;
        LinearLayout fresh = Ui.column(a);
        hostContainer = fresh;
        int errStatus = bundle.optInt("err_status", 0);
        if (errStatus != 0) {
            LinearLayout card = sectionCard(a.getString(R.string.prefs_auto_approval), null, null, 0, 0);
            if (AutoApprovalModel.isUnsupportedStatus(errStatus, bundle.optString("err_code", ""))) {
                SettingsUi.desktopScopeNote(a, card, AutoApprovalModel.tr(zh,
                        "当前服务器尚未开放移动端自动审批接口（403 MOBILE_SCOPE / 404），升级并热更服务端后即可使用。",
                        "This server has not enabled mobile auto-approval routes yet (403/404). Update the server to unlock it."));
            } else {
                SettingsUi.infoNote(a, card, bundle.optString("err_msg", a.getString(R.string.prefs_restricted)));
            }
        } else {
            Config cfg = AutoApprovalModel.parseConfigResponse(bundle.optJSONObject("cfg"));
            currentConfig = cfg;
            renderPolicyCard(cfg);
            renderRedlinesCard(cfg);
            renderPreferencesCard(AutoApprovalModel.parsePreferences(bundle.optJSONObject("prefs")));
            renderRecentRecordsCard(AutoApprovalModel.parseRecords(bundle.optJSONObject("recs")));
        }
        int idx = prev != null ? a.content.indexOfChild(prev) : -1;
        if (idx >= 0) {
            a.content.removeViewAt(idx);
            a.content.addView(fresh, idx, Ui.lp(Ui.MATCH, Ui.WRAP));
        } else {
            a.content.addView(fresh, Ui.lp(Ui.MATCH, Ui.WRAP));
        }
    }

    private void renderPolicyCard(Config cfg) {
        String pill = AutoApprovalModel.MODE_AUTO.equals(cfg.mode)
                ? tr("自动生效", "Auto")
                : AutoApprovalModel.MODE_SHADOW.equals(cfg.mode)
                        ? tr("影子试运行", "Shadow")
                        : tr("已关闭", "Off");
        int pillFg = AutoApprovalModel.MODE_AUTO.equals(cfg.mode) ? Ui.ok(a)
                : AutoApprovalModel.MODE_SHADOW.equals(cfg.mode) ? Ui.accent(a) : Ui.muted(a);
        int pillBg = AutoApprovalModel.MODE_AUTO.equals(cfg.mode) ? Ui.okSoft(a)
                : AutoApprovalModel.MODE_SHADOW.equals(cfg.mode) ? Ui.accentSoft(a) : Ui.codeBg(a);

        LinearLayout card = sectionCard(
                a.getString(R.string.prefs_auto_approval),
                AutoApprovalModel.tr(zh,
                        "由助手根据置信阈值与硬安全红线自动处理低风险常规事项，支持 60s 冷静期叫停与一键撤回。",
                        "Let the Assistant triage low-risk items using confidence thresholds, hard redlines, cooldowns, and one-tap undo."),
                pill, pillFg, pillBg);

        canEditPolicy = cfg.canEdit && (a.session == null || !a.session.isReadOnly());
        if (!canEditPolicy) {
            SettingsUi.infoNote(a, card, AutoApprovalModel.tr(zh,
                    "当前账号或只读设备无权修改项目自动审批策略（仍可查看红线与偏好）。",
                    "Read-only policy view: project management permission is required to modify mode or thresholds."));
        }

        card.addView(Ui.small(a, tr("运行模式", "Mode")),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        addSegmentRow(card,
                new String[]{tr("关闭", "Off"), tr("影子模式", "Shadow"), tr("自动生效", "Auto")},
                "mode:",
                new String[]{AutoApprovalModel.MODE_OFF, AutoApprovalModel.MODE_SHADOW, AutoApprovalModel.MODE_AUTO},
                cfg.mode);

        LinearLayout thrHead = Ui.row(a);
        thrHead.addView(Ui.small(a, tr("自动置信阈值", "Confidence threshold")),
                Ui.lp(0, Ui.WRAP, 1));
        thresholdValueView = Ui.label(a, cfg.threshold + " / 100", 13f, Ui.accent(a), true);
        thrHead.addView(thresholdValueView);
        card.addView(thrHead, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));

        SeekBar slider = new SeekBar(a);
        slider.setMax(100);
        slider.setProgress(cfg.threshold);
        slider.setEnabled(canEditPolicy);
        slider.setOnSeekBarChangeListener(this);
        card.addView(slider, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        addSegmentRow(card,
                new String[]{tr("保守 90", "Conservative 90"), tr("均衡 75", "Balanced 75"), tr("高自主 60", "Autonomous 60")},
                "thr:", new String[]{"90", "75", "60"}, String.valueOf(cfg.threshold));

        card.addView(Ui.small(a, tr("冷静倒计时（期间可一键叫停）", "Cooldown window (stop anytime)")),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 4));
        addSegmentRow(card,
                new String[]{tr("0s 即时", "0s instant"), tr("60s 推荐", "60s rec."), tr("5 分钟", "5 min")},
                "cd:", new String[]{"0", "60", "300"}, String.valueOf(cfg.cooldownSec));

        LinearLayout streakRow = Ui.row(a);
        streakRow.setGravity(Gravity.CENTER_VERTICAL);
        streakRow.addView(Ui.small(a, AutoApprovalModel.tr(zh,
                "连续自动熔断上限（当前已连跑 " + cfg.consecutiveAuto + " / " + cfg.maxConsecutiveAuto + "）",
                "Max consecutive auto (streak " + cfg.consecutiveAuto + " / " + cfg.maxConsecutiveAuto + ")")),
                Ui.lp(0, Ui.WRAP, 1));
        EditText maxIn = Ui.input(a, "10", InputType.TYPE_CLASS_NUMBER);
        maxIn.setText(String.valueOf(cfg.maxConsecutiveAuto));
        maxIn.setEnabled(canEditPolicy);
        streakRow.addView(maxIn, Ui.margins(a, Ui.dp(a, 64), Ui.WRAP, 6, 0, 6, 0));
        if (canEditPolicy) {
            Button saveMax = Ui.button(a, a.getString(R.string.node_save), false, false);
            saveMax.setTag(maxIn);
            saveMax.setOnClickListener(this);
            streakRow.addView(saveMax);
        }
        card.addView(streakRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        card.addView(Ui.small(a, tr("允许自动处理的类别", "Allowed auto-approval kinds")),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
        addKindCheck(card, "plan_approval", tr("计划审批（approval）", "Plan approvals"), cfg.planApproval, canEditPolicy);
        addKindCheck(card, "decision_recommended", tr("带推荐选项的开放决策", "Decisions with recommended option"), cfg.decisionRecommended, canEditPolicy);
        addKindCheck(card, "delivery_acceptance", tr("成果验收（acceptance）", "Delivery acceptance"), cfg.deliveryAcceptance, canEditPolicy);

        if (a.session == null || !a.session.isReadOnly()) {
            Button evalBtn = Ui.button(a, tr("立即评估待处理项", "Evaluate waiting items now"), true, false);
            evalBtn.setEnabled(!AutoApprovalModel.MODE_OFF.equals(cfg.mode));
            evalBtn.setTag("eval");
            evalBtn.setOnClickListener(this);
            card.addView(evalBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 8, 0, 2));
        }
    }

    private void addKindCheck(LinearLayout parent, String key, String label, boolean checked, boolean enabled) {
        CheckBox box = new CheckBox(a);
        box.setText(label);
        box.setTextColor(Ui.text(a));
        box.setTextSize(13.5f);
        box.setChecked(checked);
        box.setEnabled(enabled);
        box.setTag("kind:" + key);
        box.setOnClickListener(this);
        parent.addView(box);
    }

    private void renderRedlinesCard(Config cfg) {
        LinearLayout card = sectionCard(
                tr("硬安全红线（永不可绕过）", "Hard safety redlines (immutable)"),
                AutoApprovalModel.tr(zh,
                        "命中任意一条红线时，无论阈值多低或偏好如何匹配，均 100% 转交人工。",
                        "Any redline hit forces human review regardless of threshold or learned preferences."),
                null, 0, 0);
        for (Redline r : cfg.redlines) {
            TextView tv = Ui.label(a, "• " + r.label(zh), 12.5f, Ui.text(a), false);
            tv.setPadding(0, Ui.dp(a, 3), 0, Ui.dp(a, 3));
            card.addView(tv);
        }
    }

    private void renderPreferencesCard(List<Preference> prefs) {
        LinearLayout card = sectionCard(
                tr("已学习双向偏好规则（" + prefs.size() + "）",
                        "Learned preferences (" + prefs.size() + ")"),
                AutoApprovalModel.tr(zh,
                        "正向规则来自首页卡片「减少类似推送」，负向规则来自撤回改判自校正。",
                        "Positive rules come from 'Reduce similar pushes'; negative rules come from undo corrections."),
                null, 0, 0);

        boolean canWrite = a.session == null || !a.session.isReadOnly();
        if (canWrite) {
            Button addBtn = Ui.button(a, tr("+ 新增偏好规则", "+ Add preference"), false, false);
            addBtn.setTag("pref_add");
            addBtn.setOnClickListener(this);
            card.addView(addBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 2, 0, 8));
        }
        if (prefs.isEmpty()) {
            card.addView(Ui.small(a, AutoApprovalModel.tr(zh,
                    "暂无偏好规则；可在首页卡片长按或点 ··· 选择「减少类似推送（自动审批）」快速学习。",
                    "No learned rules yet. Use 'Reduce similar pushes' on any feed card to teach the assistant.")));
            return;
        }
        for (Preference p : prefs) {
            LinearLayout row = Ui.column(a);
            row.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
            row.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));

            LinearLayout head = Ui.row(a);
            head.setGravity(Gravity.CENTER_VERTICAL);
            CheckBox toggle = new CheckBox(a);
            toggle.setChecked(p.enabled);
            toggle.setEnabled(canWrite);
            toggle.setTag(new PrefAction("toggle", p));
            toggle.setOnClickListener(this);
            head.addView(toggle);

            String pol = p.isNegative()
                    ? tr("负向·需人工", "Negative · human")
                    : tr("正向·自动审批", "Positive · auto");
            head.addView(Ui.chip(a, pol,
                    p.isNegative() ? Ui.danger(a) : Ui.ok(a),
                    p.isNegative() ? Ui.dangerSoft(a) : Ui.okSoft(a)));
            head.addView(new View(a), Ui.lp(0, 1, 1));
            String meta = (p.sourceUid.isEmpty() ? "" : p.sourceUid + " · ")
                    + tr("命中 " + p.hits + " 次", p.hits + " hits");
            head.addView(Ui.small(a, meta));
            row.addView(head);

            row.addView(Ui.label(a, p.ruleText, 13f, Ui.text(a), false),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));

            List<String> chips = AutoApprovalModel.formatMatchChips(
                    p.unitType, p.reviewKind, p.branches, p.tags, zh);
            if (!chips.isEmpty()) {
                FlowLayout flow = new FlowLayout(a, Ui.dp(a, 5), Ui.dp(a, 4));
                for (String c : chips) flow.addView(Ui.chip(a, c, Ui.muted(a), Ui.cardColor(a)));
                row.addView(flow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            }
            if (canWrite) {
                LinearLayout acts = Ui.row(a);
                Button editBtn = Ui.button(a, tr("编辑", "Edit"), false, false);
                editBtn.setTag(new PrefAction("edit", p));
                editBtn.setOnClickListener(this);
                acts.addView(editBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

                Button delBtn = Ui.button(a, a.getString(R.string.delete), false, true);
                delBtn.setTag(new PrefAction("delete", p));
                delBtn.setOnClickListener(this);
                acts.addView(delBtn);
                row.addView(acts);
            }
            card.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        }
    }

    private void renderRecentRecordsCard(List<Record> recs) {
        LinearLayout card = sectionCard(
                tr("最近自动审批活动", "Recent auto-approval activity"),
                null, null, 0, 0);
        Button refreshBtn = Ui.button(a, a.getString(R.string.refresh), false, false);
        refreshBtn.setTag("refresh");
        refreshBtn.setOnClickListener(this);
        card.addView(refreshBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 0, 8));

        if (recs.isEmpty()) {
            card.addView(Ui.small(a, tr("暂无自动审批记录。", "No records yet.")));
            return;
        }
        boolean canWrite = a.session == null || !a.session.isReadOnly();
        int cap = Math.min(12, recs.size());
        for (int i = 0; i < cap; i++) {
            Record r = recs.get(i);
            LinearLayout row = Ui.column(a);
            row.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
            row.setPadding(Ui.dp(a, 10), Ui.dp(a, 7), Ui.dp(a, 10), Ui.dp(a, 7));

            LinearLayout head = Ui.row(a);
            head.setGravity(Gravity.CENTER_VERTICAL);
            head.addView(Ui.chip(a, statusLabel(r.status), statusFg(r.status), statusBg(r.status)));
            head.addView(Ui.oneLine(Ui.label(a, " " + r.targetRef + " · " + r.confidence + "%",
                    12.5f, Ui.text(a), true)), Ui.lp(0, Ui.WRAP, 1));
            row.addView(head);

            if (!r.title.isEmpty()) {
                row.addView(Ui.oneLine(Ui.label(a, r.title, 12.5f, Ui.text(a), false)),
                        Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 0));
            }
            if (!r.rationale.isEmpty()) {
                TextView ratTv = Ui.small(a, r.rationale);
                ratTv.setMaxLines(2);
                ratTv.setEllipsize(TextUtils.TruncateAt.END);
                row.addView(ratTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
            }
            if (canWrite && (r.isPendingCooldown() || r.isExecuted())) {
                Button btn = Ui.button(a,
                        r.isPendingCooldown()
                                ? tr("立即叫停", "Stop now")
                                : tr("撤回并改判", "Undo"),
                        false, r.isPendingCooldown());
                btn.setTag(r);
                btn.setOnClickListener(this);
                row.addView(btn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 6, 0, 0));
            }
            card.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 7));
        }
    }

    private static final class PrefAction {
        final String action;
        final Preference pref;

        PrefAction(String action, Preference pref) {
            this.action = action;
            this.pref = pref;
        }
    }

    @Override
    public void onProgressChanged(SeekBar sb, int progress, boolean fromUser) {
        if (thresholdValueView != null) thresholdValueView.setText(progress + " / 100");
    }

    @Override
    public void onStartTrackingTouch(SeekBar sb) {}

    @Override
    public void onStopTrackingTouch(SeekBar sb) {
        if (canEditPolicy) patchConfig("threshold", sb.getProgress());
    }

    @Override
    public void onClick(View v) {
        Object tag = v.getTag();
        if (tag instanceof EditText) {
            try {
                int val = Math.max(1, Math.min(100, Integer.parseInt(((EditText) tag).getText().toString().trim())));
                patchConfig("max_consecutive_auto", val);
            } catch (NumberFormatException ignored) {
                a.toast(tr("请输入 1–100 的整数", "Enter a number between 1 and 100"));
            }
            return;
        }
        if (tag instanceof Record) {
            Record r = (Record) tag;
            String pid = AutoApprovalUi.effectivePid(a.session, "");
            if (r.isPendingCooldown()) AutoApprovalDialogs.cancelCooldown(a, pid, r, this);
            else if (r.isExecuted()) AutoApprovalDialogs.showUndoDialog(a, pid, r, this);
            return;
        }
        if (tag instanceof PrefAction) {
            PrefAction pa = (PrefAction) tag;
            if ("toggle".equals(pa.action) && v instanceof CheckBox) {
                try {
                    runTask(Task.PATCH, a.generation, false,
                            "/api/auto-approval/preferences/" + ArkClient.enc(pa.pref.id),
                            new JSONObject().put("enabled", ((CheckBox) v).isChecked()), "");
                } catch (Exception ignored) {}
            } else if ("edit".equals(pa.action)) {
                showPreferenceDialog(pa.pref);
            } else if ("delete".equals(pa.action)) {
                runTask(Task.DELETE, a.generation, false,
                        "/api/auto-approval/preferences/" + ArkClient.enc(pa.pref.id), null,
                        tr("已删除偏好规则", "Preference deleted"));
            }
            return;
        }
        if (!(tag instanceof String)) return;
        String cmd = (String) tag;
        if ("refresh".equals(cmd)) {
            refreshInPlace();
        } else if ("pref_add".equals(cmd)) {
            showPreferenceDialog(null);
        } else if ("eval".equals(cmd)) {
            runTask(Task.EVAL, a.generation, false, "/api/auto-approval/evaluate", new JSONObject(), "");
        } else if (cmd.startsWith("mode:")) {
            patchConfig("mode", cmd.substring(5));
        } else if (cmd.startsWith("thr:")) {
            patchConfig("threshold", Integer.parseInt(cmd.substring(4)));
        } else if (cmd.startsWith("cd:")) {
            patchConfig("cooldown_sec", Integer.parseInt(cmd.substring(3)));
        } else if (cmd.startsWith("kind:") && v instanceof CheckBox && currentConfig != null) {
            String k = cmd.substring(5);
            boolean checked = ((CheckBox) v).isChecked();
            try {
                JSONObject kinds = new JSONObject()
                        .put("plan_approval", "plan_approval".equals(k) ? checked : currentConfig.planApproval)
                        .put("decision_recommended", "decision_recommended".equals(k) ? checked : currentConfig.decisionRecommended)
                        .put("delivery_acceptance", "delivery_acceptance".equals(k) ? checked : currentConfig.deliveryAcceptance);
                patchConfig("allowed_kinds", kinds);
            } catch (Exception ignored) {}
        }
    }

    private void patchConfig(String key, Object value) {
        try {
            runTask(Task.PATCH, a.generation, false, "/api/auto-approval/config",
                    new JSONObject().put(key, value),
                    tr("自动审批策略已保存", "Auto-approval policy saved"));
        } catch (Exception ignored) {}
    }

    private void showPreferenceDialog(Preference existing) {
        ScrollView sv = new ScrollView(a);
        LinearLayout body = Ui.column(a);
        body.setPadding(Ui.dp(a, 18), Ui.dp(a, 10), Ui.dp(a, 18), 0);
        sv.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));

        CheckBox negBox = new CheckBox(a);
        negBox.setText(tr("负向约束（此类仍需人工确认）", "Negative rule (require human review)"));
        negBox.setTextColor(Ui.text(a));
        negBox.setChecked(existing != null && existing.isNegative());
        body.addView(negBox);

        EditText ruleIn = Ui.multiline(a, tr("偏好规则自然语言描述", "Natural-language preference rule"));
        if (existing != null) ruleIn.setText(existing.ruleText);
        body.addView(ruleIn, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 6));

        EditText brIn = Ui.input(a, tr("研究线（逗号分隔，可选）", "Branches (comma-separated, optional)"),
                InputType.TYPE_CLASS_TEXT);
        if (existing != null) brIn.setText(AutoApprovalModel.joinCsv(existing.branches));
        body.addView(brIn, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        EditText tagIn = Ui.input(a, tr("标签（逗号分隔，可选）", "Tags (comma-separated, optional)"),
                InputType.TYPE_CLASS_TEXT);
        if (existing != null) tagIn.setText(AutoApprovalModel.joinCsv(existing.tags));
        body.addView(tagIn, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        AlertDialog dialog = new ArkDialogs.Platform(a)
                .setTitle(existing == null
                        ? tr("新增偏好规则", "Add preference rule")
                        : tr("编辑偏好规则", "Edit preference rule"))
                .setView(sv)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.node_save, null)
                .create();
        Task dlg = new Task(this, Task.DIALOG, 0, false, null, null, "");
        dlg.dialog = dialog;
        dlg.existing = existing;
        dlg.negBox = negBox;
        dlg.ruleIn = ruleIn;
        dlg.brIn = brIn;
        dlg.tagIn = tagIn;
        dialog.setOnShowListener(dlg);
        dialog.show();
    }

    private String statusLabel(String s) {
        if ("pending_cooldown".equals(s)) return tr("冷静倒计时", "Cooldown");
        if ("executed".equals(s)) return tr("已自动处理", "Executed");
        if ("shadow".equals(s)) return tr("影子建议", "Shadow");
        if ("cancelled".equals(s)) return tr("已叫停", "Stopped");
        if ("undone".equals(s)) return tr("已撤回", "Undone");
        return s;
    }

    private int statusFg(String s) {
        if ("pending_cooldown".equals(s)) return Ui.semWarn(a);
        if ("executed".equals(s)) return Ui.semOk(a);
        if ("shadow".equals(s)) return Ui.semInfo(a);
        return Ui.muted(a);
    }

    private int statusBg(String s) {
        if ("pending_cooldown".equals(s)) return Ui.semWarnBg(a);
        if ("executed".equals(s)) return Ui.semOkBg(a);
        if ("shadow".equals(s)) return Ui.semInfoBg(a);
        return Ui.codeBg(a);
    }
}
