/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.content.DialogInterface;
import android.text.TextUtils;
import android.view.View;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.AutoApprovalModel;
import com.masteryip.arkstudio.model.AutoApprovalModel.Record;
import com.masteryip.arkstudio.model.AutoApprovalModel.Suggestion;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.FlowLayout;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Context-menu actions and dialogs for T-0602 Assistant Auto-Approval:
 * "Reduce similar pushes (auto-approve)" preference learning, cooldown cancel, and undo.
 */
final class AutoApprovalDialogs {
    private AutoApprovalDialogs() {}

    static final class TargetSpec {
        final String projectId, ref, title, unitType, reviewKind, body;
        final boolean isReviewGroup, isAutoGroup;
        final List<String> memberUids, branches;

        TargetSpec(String projectId, String ref, boolean isReviewGroup, boolean isAutoGroup,
                   List<String> memberUids, String title, String unitType,
                   String reviewKind, String body, List<String> branches) {
            this.projectId = projectId == null ? "" : projectId;
            this.ref = ref == null ? "" : ref;
            this.isReviewGroup = isReviewGroup;
            this.isAutoGroup = isAutoGroup;
            this.memberUids = memberUids == null ? Collections.emptyList() : memberUids;
            this.title = title == null ? "" : title;
            this.unitType = unitType == null ? "" : unitType;
            this.reviewKind = reviewKind == null ? "" : reviewKind;
            this.body = body == null ? "" : body;
            this.branches = branches == null ? Collections.emptyList() : branches;
        }
    }

    private static final class MenuRun implements Runnable {
        final int op; // 0 = open reduce, 1 = copy uids, 2 = reload host
        final BaseActivity a;
        final TargetSpec spec;
        final Runnable onChanged;

        MenuRun(int op, BaseActivity a, TargetSpec spec, Runnable onChanged) {
            this.op = op;
            this.a = a;
            this.spec = spec;
            this.onChanged = onChanged;
        }

        @Override
        public void run() {
            if (op == 0) {
                showReduceSimilarDialog(a, spec, onChanged);
            } else if (op == 1 && spec != null) {
                ActionSheet.copyToClipboard(a, "UID", TextUtils.join(", ", spec.memberUids));
                a.toast(a.getString(R.string.cm_copied_plain));
            } else if (op == 2) {
                a.reload();
            }
        }
    }

    private static final class Op implements View.OnClickListener, DialogInterface.OnShowListener,
            Async.Work<Object>, Async.Done<Object>, Async.Failed {
        static final int SUGGEST = 1;
        static final int SAVE_PREF = 2;
        static final int CANCEL = 3;
        static final int UNDO = 4;
        static final int SHOW_REDUCE = 5;
        static final int SHOW_UNDO = 6;

        final int kind;
        final BaseActivity a;
        final String projectId;
        final TargetSpec spec;
        final Record rec;
        final Runnable onChanged;
        AlertDialog dialog;
        EditText input;
        FlowLayout chipsFlow;
        TextView redlineBanner;
        TextView statusNote;
        Suggestion fallback;
        Suggestion activeSug;
        boolean alsoApprove;
        String textArg;

        Op(int kind, BaseActivity a, String projectId, TargetSpec spec, Record rec, Runnable onChanged) {
            this.kind = kind;
            this.a = a;
            this.projectId = projectId;
            this.spec = spec;
            this.rec = rec;
            this.onChanged = onChanged;
        }

        @Override
        public void onShow(DialogInterface d) {
            if (kind == SHOW_REDUCE) {
                dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setOnClickListener(this);
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(this);
            } else if (kind == SHOW_UNDO) {
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(this);
            }
        }

        @Override
        public void onClick(View v) {
            boolean zh = AutoApprovalUi.isZh(a);
            if (kind == SHOW_REDUCE) {
                String text = input.getText().toString().trim();
                if (text.isEmpty()) {
                    input.setError(AutoApprovalModel.tr(zh, "规则描述不能为空", "Rule text required"));
                    return;
                }
                setReduceEnabled(false);
                Op save = new Op(SAVE_PREF, a, spec.projectId, spec, null, onChanged);
                save.dialog = dialog;
                save.input = input;
                save.activeSug = activeSug != null ? activeSug : fallback;
                save.alsoApprove = (v == dialog.getButton(AlertDialog.BUTTON_POSITIVE));
                save.textArg = text;
                Async.run(a, save, save, save);
            } else if (kind == SHOW_UNDO) {
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(false);
                input.setEnabled(false);
                Op undo = new Op(UNDO, a, projectId, null, rec, onChanged);
                undo.dialog = dialog;
                undo.input = input;
                undo.textArg = input.getText().toString().trim();
                Async.run(a, undo, undo, undo);
            }
        }

        private void setReduceEnabled(boolean en) {
            dialog.getButton(AlertDialog.BUTTON_NEUTRAL).setEnabled(en);
            dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(en);
            input.setEnabled(en);
        }

        @Override
        public Object run() throws Exception {
            boolean zh = AutoApprovalUi.isZh(a);
            if (kind == SUGGEST) {
                ArkClient scoped = a.api.forProject(spec.projectId);
                JSONObject req = new JSONObject();
                if (spec.isReviewGroup) req.put("review_id", spec.ref);
                else req.put("uid", spec.ref);
                return AutoApprovalModel.parseSuggestion(
                        scoped.postNoInvalidate("/api/auto-approval/preferences/suggest", req));
            }
            if (kind == SAVE_PREF) {
                ArkClient scoped = a.api.forProject(spec.projectId);
                Suggestion sug = activeSug;
                JSONObject body = AutoApprovalModel.buildPreferenceBody(
                        "positive", textArg,
                        !sug.sourceUid.isEmpty() ? sug.sourceUid : spec.ref,
                        !sug.unitType.isEmpty() ? sug.unitType : spec.unitType,
                        !sug.reviewKind.isEmpty() ? sug.reviewKind : spec.reviewKind,
                        sug.branches.isEmpty() ? spec.branches : sug.branches,
                        sug.tags, true);
                scoped.post("/api/auto-approval/preferences", body);
                if (alsoApprove) approveTarget(scoped, spec, zh);
                return Boolean.TRUE;
            }
            if (kind == CANCEL) {
                return a.api.forProject(projectId).post(
                        "/api/auto-approval/records/" + ArkClient.enc(rec.id) + "/cancel",
                        new JSONObject());
            }
            return a.api.forProject(projectId).post(
                    "/api/auto-approval/records/" + ArkClient.enc(rec.id) + "/undo",
                    new JSONObject().put("reason", textArg));
        }

        @Override
        public void ok(Object val) {
            boolean zh = AutoApprovalUi.isZh(a);
            if (kind == SUGGEST) {
                if (!dialog.isShowing() || !(val instanceof Suggestion)) return;
                Suggestion sug = (Suggestion) val;
                if (activeSug == null || statusNote != null) activeSug = sug;
                if (fallback != null && !sug.ruleText.isEmpty()
                        && input.getText().toString().equals(fallback.ruleText)) {
                    input.setText(sug.ruleText);
                    input.setSelection(sug.ruleText.length());
                }
                for (String chip : AutoApprovalModel.formatMatchChips(
                        sug.unitType, sug.reviewKind, sug.branches, sug.tags, zh)) {
                    chipsFlow.addView(Ui.chip(a, chip, Ui.accent(a), Ui.accentSoft(a)));
                }
                if (!sug.redlineHits.isEmpty()) {
                    StringBuilder sb = new StringBuilder(AutoApprovalModel.tr(zh,
                            "安全提示：当前卡片命中硬红线（记住偏好也不会绕过）：",
                            "Redline notice (cannot be bypassed): "));
                    for (int i = 0; i < sug.redlineHits.size(); i++) {
                        if (i > 0) sb.append("、");
                        sb.append(AutoApprovalModel.redlineLabel(sug.redlineHits.get(i), zh));
                    }
                    redlineBanner.setText(sb.toString());
                    redlineBanner.setVisibility(View.VISIBLE);
                }
                statusNote.setText(AutoApprovalModel.tr(zh,
                        "硬安全红线（P0、生产部署、不可逆删除、失败门禁等）永不被偏好绕过。",
                        "Hard safety redlines (P0, prod deploy, destructive delete, failed gates) are never bypassed."));
                // Sync activeSug back to dialog's show-listener Op via tag on input
                Object showOp = input.getTag();
                if (showOp instanceof Op) ((Op) showOp).activeSug = sug;
                return;
            }
            if (kind == SAVE_PREF) {
                dialog.dismiss();
                ArkClient.clearReadCache();
                AutoApprovalUi.invalidateProject(a.session, spec.projectId);
                if (alsoApprove) {
                    if (spec.isReviewGroup) {
                        SimpleFeedCache.removeFeedItem(a.session, spec.projectId, "", spec.ref);
                    } else if (spec.isAutoGroup) {
                        for (String mUid : spec.memberUids) {
                            SimpleFeedCache.removeFeedItem(a.session, spec.projectId, mUid, "");
                        }
                    } else {
                        SimpleFeedCache.removeFeedItem(a.session, spec.projectId, spec.ref, "");
                    }
                    BadgeStore.get().invalidate();
                    SimpleFeedDetailActivity.mutationVersion++;
                }
                a.toast(AutoApprovalModel.tr(zh,
                        alsoApprove ? "已记住偏好并批准当前项" : "已记住自动审批偏好",
                        alsoApprove ? "Preference saved and item approved" : "Auto-approval preference saved"));
                if (onChanged != null) onChanged.run();
                return;
            }
            if (kind == CANCEL) {
                AutoApprovalUi.invalidateProject(a.session, projectId);
                SimpleFeedCache.markStale();
                SimpleFeedDetailActivity.mutationVersion++;
                a.toast(AutoApprovalModel.tr(zh,
                        "已叫停 " + rec.targetRef + " 的自动审批，保留人工处理",
                        "Stopped auto-approval for " + rec.targetRef));
                if (onChanged != null) onChanged.run();
                return;
            }
            dialog.dismiss();
            ArkClient.clearReadCache();
            AutoApprovalUi.invalidateProject(a.session, projectId);
            SimpleFeedCache.markStale();
            BadgeStore.get().invalidate();
            SimpleFeedDetailActivity.mutationVersion++;
            a.toast(AutoApprovalModel.tr(zh,
                    "已撤回 " + rec.targetRef + " 并写入负向偏好纠偏",
                    "Undone " + rec.targetRef + " and saved negative preference"));
            if (onChanged != null) onChanged.run();
        }

        @Override
        public void error(ApiException err) {
            if (kind == SUGGEST) {
                if (dialog.isShowing() && statusNote != null) {
                    statusNote.setText(AutoApprovalModel.tr(AutoApprovalUi.isZh(a),
                            "已使用本地预填规则；所有偏好始终服从硬安全红线。",
                            "Using local rule suggestion; hard safety redlines always apply."));
                }
                return;
            }
            if (kind == SAVE_PREF) setReduceEnabled(true);
            else if (kind == UNDO) {
                dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(true);
                input.setEnabled(true);
            }
            a.toastError(err);
        }
    }

    static List<ActionSheet.Item> feedMenuItems(
            BaseActivity a, SimpleFeedModel.FeedItem item, Runnable onChanged) {
        if (a == null || item == null || item.isSession()
                || (a.session != null && a.session.isReadOnly())) {
            return null;
        }
        String ref = !item.unitUid.isEmpty() ? item.unitUid : item.uid;
        if (ref.isEmpty()) return null;
        TargetSpec spec = new TargetSpec(
                AutoApprovalUi.effectivePid(a.session, item.projectId),
                ref, false, false, null, item.title, item.unitType,
                inferReviewKind(item.kind, item.reviewKind, item.unitType),
                item.bodyText, item.branches);
        return Collections.singletonList(buildMenuAction(a, spec, onChanged));
    }

    static void prependMenuItem(
            BaseActivity a, ActionSheet.Builder sheet,
            SimpleFeedModel.FeedItem item, Runnable onChanged) {
        if (a == null || sheet == null || item == null || item.groupMemberUids.isEmpty()
                || (a.session != null && a.session.isReadOnly())) {
            return;
        }
        TargetSpec spec = new TargetSpec(
                AutoApprovalUi.effectivePid(a.session, item.projectId),
                item.groupMemberUids.get(0), false, true, item.groupMemberUids,
                item.title, item.unitType,
                inferReviewKind(item.kind, item.reviewKind, item.unitType),
                item.bodyText, item.branches);
        sheet.add(buildMenuAction(a, spec, onChanged));
    }

    static void prependReviewGroupMenuItem(
            BaseActivity a, List<ActionSheet.Item> hydrated,
            String projectId, JSONObject group, Runnable onChanged) {
        if (a == null || hydrated == null || group == null
                || (a.session != null && a.session.isReadOnly())) {
            return;
        }
        String id = group.optString("id", group.optString("uid", "")).trim();
        if (id.isEmpty()) return;
        TargetSpec spec = new TargetSpec(
                AutoApprovalUi.effectivePid(a.session, projectId),
                id, true, false, null, group.optString("title", id), "review_group",
                group.optString("review_kind", "acceptance"),
                group.optString("summary", ""), Collections.emptyList());
        hydrated.add(0, buildMenuAction(a, spec, onChanged));
    }

    static List<ActionSheet.Item> detailMenuItems(
            BaseActivity a, String projectId, JSONObject unit, Runnable onChanged) {
        if (a == null || unit == null || (a.session != null && a.session.isReadOnly())) return null;
        String uid = unit.optString("uid", "").trim();
        if (uid.isEmpty()) return null;
        String type = unit.optString("type", "");
        String rk = unit.optString("review_kind", "decision".equals(type) ? "decision" : "acceptance");
        List<String> branches = new ArrayList<>();
        JSONArray tags = unit.optJSONArray("tags");
        if (tags != null) {
            for (int i = 0; i < tags.length(); i++) {
                String t = tags.optString(i, "");
                if (t.startsWith("branch:") && t.length() > 7) branches.add(t.substring(7));
            }
        }
        TargetSpec spec = new TargetSpec(
                AutoApprovalUi.effectivePid(a.session, projectId),
                uid, false, false, null, unit.optString("title", uid),
                type, rk, unit.optString("body", ""), branches);
        return Collections.singletonList(buildMenuAction(a, spec, onChanged));
    }

    static void openAutoGroupDetailMenu(SimpleFeedDetailActivity host) {
        if (host == null || host.autoGroupMemberUids.isEmpty()) return;
        ActionSheet.Builder sheet = ActionSheet.with(host).title(host.initialTitle);
        TargetSpec spec = new TargetSpec(
                host.effectiveProjectId(), host.autoGroupMemberUids.get(0), false, true,
                host.autoGroupMemberUids, host.initialTitle, "", "acceptance", "", Collections.emptyList());
        if (host.session == null || !host.session.isReadOnly()) {
            sheet.add(buildMenuAction(host, spec, new MenuRun(2, host, null, null)));
        }
        sheet.add(ActionSheet.Item.of("copy", host.getString(R.string.cm_copy_id),
                R.drawable.ic_web_copy, 2, new MenuRun(1, host, spec, null)));
        sheet.show();
    }

    private static String inferReviewKind(String kind, String reviewKind, String unitType) {
        if (reviewKind != null && !reviewKind.isEmpty()) return reviewKind;
        if (SimpleFeedModel.KIND_APPROVAL.equals(kind)) return "approval";
        if (SimpleFeedModel.KIND_DECISION.equals(kind) || "decision".equalsIgnoreCase(unitType)) {
            return "decision";
        }
        return "acceptance";
    }

    private static ActionSheet.Item buildMenuAction(
            BaseActivity a, TargetSpec spec, Runnable onChanged) {
        return ActionSheet.Item.of("aa_reduce_similar", a.getString(R.string.aa_reduce_similar),
                R.drawable.ic_pulse_check, 0, new MenuRun(0, a, spec, onChanged));
    }

    static void showReduceSimilarDialog(BaseActivity a, TargetSpec spec, Runnable onChanged) {
        boolean zh = AutoApprovalUi.isZh(a);
        ScrollView sv = new ScrollView(a);
        LinearLayout box = Ui.column(a);
        box.setPadding(Ui.dp(a, 18), Ui.dp(a, 10), Ui.dp(a, 18), Ui.dp(a, 4));
        sv.addView(box, Ui.lp(Ui.MATCH, Ui.WRAP));

        box.addView(Ui.small(a, AutoApprovalModel.tr(zh,
                "根据当前卡片提取可编辑的自动审批偏好规则；命中硬安全红线的事项仍始终转交人工。",
                "Save an editable preference rule from this card. Hard safety redlines always defer to humans.")));

        TextView refTv = Ui.label(a, spec.ref + (spec.title.isEmpty() ? "" : " · " + spec.title),
                13f, Ui.text(a), true);
        refTv.setMaxLines(2);
        refTv.setEllipsize(TextUtils.TruncateAt.END);
        box.addView(refTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 4));

        FlowLayout chipsFlow = new FlowLayout(a, Ui.dp(a, 6), Ui.dp(a, 6));
        box.addView(chipsFlow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));

        TextView redlineBanner = Ui.label(a, "", 12f, Ui.warn(a), false);
        redlineBanner.setBackground(Ui.rounded(Ui.warnSoft(a), Ui.warn(a), a, 8));
        redlineBanner.setPadding(Ui.dp(a, 10), Ui.dp(a, 7), Ui.dp(a, 10), Ui.dp(a, 7));
        redlineBanner.setVisibility(View.GONE);
        box.addView(redlineBanner, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        Suggestion fallback = AutoApprovalModel.buildFallback(
                spec.ref, spec.title, spec.unitType, spec.reviewKind, spec.branches, zh);
        EditText ruleInput = Ui.multiline(a, AutoApprovalModel.tr(zh,
                "输入偏好规则说明…", "Describe preference rule…"));
        ruleInput.setText(fallback.ruleText);
        ruleInput.setSelection(fallback.ruleText.length());
        box.addView(ruleInput, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));

        TextView statusNote = Ui.small(a, AutoApprovalModel.tr(zh,
                "正在从服务端提取匹配特征…", "Extracting match scope from server…"));
        box.addView(statusNote, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));

        AlertDialog dialog = new ArkDialogs.Platform(a)
                .setTitle(R.string.aa_reduce_similar)
                .setView(sv)
                .setNegativeButton(R.string.cancel, null)
                .setNeutralButton(AutoApprovalModel.tr(zh, "记住此类偏好", "Remember"), null)
                .setPositiveButton(AutoApprovalModel.tr(zh, "记住并批准当前项", "Remember & approve"), null)
                .create();

        Op showOp = new Op(Op.SHOW_REDUCE, a, spec.projectId, spec, null, onChanged);
        showOp.dialog = dialog;
        showOp.input = ruleInput;
        showOp.fallback = fallback;
        showOp.activeSug = fallback;
        ruleInput.setTag(showOp);
        dialog.setOnShowListener(showOp);
        dialog.show();

        Op sugOp = new Op(Op.SUGGEST, a, spec.projectId, spec, null, null);
        sugOp.dialog = dialog;
        sugOp.input = ruleInput;
        sugOp.chipsFlow = chipsFlow;
        sugOp.redlineBanner = redlineBanner;
        sugOp.statusNote = statusNote;
        sugOp.fallback = fallback;
        Async.run(a, sugOp, sugOp, sugOp);
    }

    private static void approveTarget(ArkClient scoped, TargetSpec spec, boolean zh) throws Exception {
        String note = AutoApprovalModel.tr(zh,
                "已批准，并记住同类事项自动审批偏好。",
                "Approved and saved auto-approval preference for similar items.");
        if (spec.isReviewGroup) {
            scoped.post("/api/reviews/" + ArkClient.enc(spec.ref) + "/decide",
                    new JSONObject().put("action", "accept").put("note", note));
            return;
        }
        if (spec.isAutoGroup && !spec.memberUids.isEmpty()) {
            String nextStatus = "approval".equals(spec.reviewKind) ? "active" : "done";
            for (String mUid : spec.memberUids) {
                String path = "/api/units/" + ArkClient.enc(mUid);
                scoped.post(path + "/comments", new JSONObject().put("body", note).put("kind", "accepted"));
                scoped.patch(path, new JSONObject().put("status", nextStatus));
            }
            return;
        }
        String path = "/api/units/" + ArkClient.enc(spec.ref);
        if ("decision".equals(spec.reviewKind) || "decision".equalsIgnoreCase(spec.unitType)) {
            String recOpt = AutoApprovalModel.extractRecommendedOption(spec.body);
            if (recOpt.isEmpty()) {
                try {
                    JSONObject full = scoped.getFresh(path);
                    JSONObject u = full.optJSONObject("unit");
                    recOpt = AutoApprovalModel.extractRecommendedOption(
                            (u != null ? u : full).optString("body", ""));
                } catch (Exception ignored) {
                }
            }
            scoped.post(path + "/comments",
                    new JSONObject().put("body", recOpt.isEmpty() ? note : recOpt).put("kind", "decided"));
            scoped.patch(path, new JSONObject().put("status", "done"));
            return;
        }
        String nextStatus = "approval".equals(spec.reviewKind) ? "active" : "done";
        scoped.post(path + "/comments", new JSONObject().put("body", note).put("kind", "accepted"));
        scoped.patch(path, new JSONObject().put("status", nextStatus));
    }

    static void cancelCooldown(BaseActivity a, String projectId, Record rec, Runnable onChanged) {
        if (a == null || rec == null || rec.id.isEmpty()) return;
        Op op = new Op(Op.CANCEL, a, AutoApprovalUi.effectivePid(a.session, projectId), null, rec, onChanged);
        Async.run(a, op, op, op);
    }

    static void showUndoDialog(BaseActivity a, String projectId, Record rec, Runnable onChanged) {
        if (a == null || rec == null || rec.id.isEmpty()) return;
        boolean zh = AutoApprovalUi.isZh(a);
        String pid = AutoApprovalUi.effectivePid(a.session, projectId);
        LinearLayout body = Ui.column(a);
        body.setPadding(Ui.dp(a, 18), Ui.dp(a, 10), Ui.dp(a, 18), 0);
        body.addView(Ui.small(a, AutoApprovalModel.tr(zh,
                "撤回 " + rec.targetRef + " 的自动审批并退回待人工审阅，同时写入负向纠偏偏好以防后续误放行。",
                "Undo auto-approval for " + rec.targetRef + ", return it to review, and record a negative preference.")));
        EditText input = Ui.multiline(a, AutoApprovalModel.tr(zh,
                "可选：填写撤回/改判原因…", "Optional reason for undo…"));
        body.addView(input, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

        AlertDialog dialog = new ArkDialogs.Platform(a)
                .setTitle(AutoApprovalModel.tr(zh, "撤回并改判", "Undo auto-approval"))
                .setView(body)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(AutoApprovalModel.tr(zh, "确认撤回", "Confirm undo"), null)
                .create();
        Op showOp = new Op(Op.SHOW_UNDO, a, pid, null, rec, onChanged);
        showOp.dialog = dialog;
        showOp.input = input;
        dialog.setOnShowListener(showOp);
        dialog.show();
    }
}
