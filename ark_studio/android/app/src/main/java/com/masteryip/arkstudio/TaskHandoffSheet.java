/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.TaskHandoffModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * Target-session picker bottom sheet for dispatching an existing unit
 * ({@code idea}, {@code question}, {@code task}, or {@code claim}) from
 * {@link NodeMenu} or {@link SimpleFeedDetailActivity} (D-0770 Option A, T-0923).
 */
final class TaskHandoffSheet {
    private final BaseActivity a;
    private final String targetProjectId;
    private final String targetProjectName;
    private final ArkClient targetClient;
    private final JSONObject unit;
    private final Runnable onDone;

    private AppCompatDialog dialog;
    private EditText noteInput;
    private HandoffTargetRail rail;
    private Button submitBtn;
    private boolean submitting;

    private TaskHandoffSheet(
            BaseActivity owner, String projectId, String projectName, JSONObject unit, Runnable onDone) {
        this.a = owner;
        String curProj = owner.session == null ? "" : owner.session.projectId;
        this.targetProjectId = (projectId == null || projectId.trim().isEmpty()) ? curProj : projectId.trim();
        this.targetProjectName = (projectName == null || projectName.trim().isEmpty())
                ? (owner.session == null ? "" : owner.session.projectName) : projectName.trim();
        if (owner.session != null && !this.targetProjectId.equals(curProj)) {
            AccountSession scoped = owner.session.withProject(
                    this.targetProjectId, this.targetProjectName, owner.session.permission);
            this.targetClient = Accounts.client(scoped);
        } else {
            this.targetClient = owner.api;
        }
        this.unit = unit;
        this.onDone = onDone;
    }

    static void showForUnit(
            BaseActivity owner, String projectId, String projectName, JSONObject unit, Runnable onDone) {
        if (owner == null || owner.session == null || owner.session.isReadOnly()
                || unit == null || owner.isFinishing() || owner.isDestroyed()) return;
        String uid = ResearchModel.text(unit, "uid");
        if (uid.isEmpty()) return;
        new TaskHandoffSheet(owner, projectId, projectName, unit, onDone).open();
    }

    /** D-0786 Option A: show top-bar primary dispatch button only for unclaimed waiting units. */
    static void bindTopBarAction(
            View btn, BaseActivity owner, boolean unitContext, String projectId,
            String projectName, JSONObject unit, Runnable onDone) {
        if (btn == null) return;
        boolean show = unitContext && owner != null && owner.session != null && !owner.session.isReadOnly()
                && TaskHandoffModel.isPrimaryDispatchUnit(unit);
        btn.setVisibility(show ? View.VISIBLE : View.GONE);
        btn.setOnClickListener(show ? v -> showForUnit(owner, projectId, projectName, unit, onDone) : null);
    }

    private void open() {
        final String uid = ResearchModel.text(unit, "uid");
        final String title = ResearchModel.text(unit, "title");
        final String type = ResearchModel.text(unit, "type");
        List<String> tags = extractTags(unit);

        dialog = new AppCompatDialog(a);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout sheet = Ui.column(a);
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(Ui.cardColor(a));
        float r = Ui.dp(a, 20);
        bg.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
        sheet.setBackground(bg);

        View grab = new View(a);
        grab.setBackground(Ui.rounded(Ui.border(a), 0, a, 999));
        LinearLayout.LayoutParams grabLp = Ui.margins(a, Ui.dp(a, 36), Ui.dp(a, 4), 0, 8, 0, 4);
        grabLp.gravity = Gravity.CENTER_HORIZONTAL;
        sheet.addView(grab, grabLp);

        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(Ui.dp(a, 16), Ui.dp(a, 4), Ui.dp(a, 12), Ui.dp(a, 8));
        LinearLayout titleCol = Ui.column(a);
        titleCol.addView(Ui.label(a, a.getString(R.string.dispatch_menu_item),
                16f, ZhihuReviewCardView.zhihuTitle(a), true));
        String sub = title.isEmpty() ? uid : (uid + " · " + title);
        titleCol.addView(Ui.oneLine(Ui.small(a, sub)), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 0));
        header.addView(titleCol, Ui.lp(0, Ui.WRAP, 1f));

        TextView closeBtn = Ui.label(a, "×", 20f, Ui.muted(a), false);
        closeBtn.setGravity(Gravity.CENTER);
        closeBtn.setContentDescription(a.getString(R.string.cancel));
        closeBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        Ui.clickable(closeBtn, v -> dialog.dismiss());
        header.addView(closeBtn, Ui.margins(a, Ui.dp(a, 30), Ui.dp(a, 30), 8, 0, 0, 0));
        sheet.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.addView(Ui.divider(a));

        ScrollView scroll = new ScrollView(a);
        LinearLayout body = Ui.column(a);
        body.setPadding(Ui.dp(a, 16), Ui.dp(a, 12), Ui.dp(a, 16), Ui.dp(a, 10));

        rail = new HandoffTargetRail(a, false, this::syncSubmitButton);
        rail.setClient(targetClient);
        body.addView(rail, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

        noteInput = Ui.multiline(a, a.getString(R.string.dispatch_body_hint));
        noteInput.setMinLines(2);
        noteInput.setMaxLines(4);
        body.addView(noteInput, Ui.lp(Ui.MATCH, Ui.WRAP));

        scroll.addView(body);
        sheet.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));
        sheet.addView(Ui.divider(a));

        LinearLayout footer = Ui.row(a);
        footer.setPadding(Ui.dp(a, 16), Ui.dp(a, 10), Ui.dp(a, 16), Ui.dp(a, 12));
        submitBtn = Ui.button(a, a.getString(R.string.dispatch_btn_send), true, false);
        submitBtn.setOnClickListener(v -> submit(uid, title));
        footer.addView(submitBtn, Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.addView(footer, Ui.lp(Ui.MATCH, Ui.WRAP));
        syncSubmitButton();

        dialog.setContentView(sheet);
        dialog.setOnDismissListener(d -> { if (rail != null) rail.cancelPending(); });
        Window win = dialog.getWindow();
        if (win != null) {
            win.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            win.setLayout(WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.WRAP_CONTENT);
            win.setGravity(Gravity.BOTTOM);
            win.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        }
        dialog.show();
        rail.load(uid, tags, title, type);
    }

    private void syncSubmitButton() {
        if (submitBtn == null || rail == null) return;
        if (submitting) {
            submitBtn.setText(R.string.sl_launching);
            submitBtn.setEnabled(false);
            return;
        }
        submitBtn.setEnabled(true);
        TaskHandoffModel.TargetChoice t = rail.selectedTarget();
        if (t.isSession()) submitBtn.setText(R.string.dispatch_btn_send);
        else if (t.isNewDefault()) submitBtn.setText(R.string.session_new);
        else submitBtn.setText(R.string.dispatch_new_custom);
    }

    private void submit(String uid, String title) {
        if (submitting || rail == null) return;
        String note = noteInput == null ? "" : noteInput.getText().toString().trim();
        final TaskHandoffModel.TargetChoice target = rail.selectedTarget();
        final String mode = rail.selectedMode();
        submitting = true;
        syncSubmitButton();

        if (target.isSession()) {
            Async.run(a, () -> targetClient.post("/api/task-handoff",
                    TaskHandoffModel.buildExistingUnitPayload(uid, target.sessionId, note, mode)), res -> {
                submitting = false;
                if (dialog != null && dialog.isShowing()) dialog.dismiss();
                String fallback = target.session == null ? target.sessionId : target.session.title;
                a.toast(HandoffTargetRail.formatHandoffToast(a, res, fallback));
                if (onDone != null) onDone.run();
            }, err -> {
                submitting = false;
                syncSubmitButton();
                if (err.isSignedOut()) {
                    if (dialog != null) dialog.dismiss();
                    a.signedOut();
                } else if (err instanceof ApiException
                        && TaskHandoffModel.isLegacyServerFallbackStatus(err.getStatus())) {
                    openCustomLaunch(uid);
                } else {
                    a.toastError(err);
                }
            });
            return;
        }

        if (target.isNewDefault()) {
            HandoffTargetRail.launchDefaultSession(
                    a, targetClient, targetProjectId, targetProjectName,
                    rail.defaultLaunch(), uid, title, note,
                    () -> {
                        submitting = false;
                        if (dialog != null && dialog.isShowing()) dialog.dismiss();
                        if (onDone != null) onDone.run();
                    },
                    () -> openCustomLaunch(uid));
        } else {
            openCustomLaunch(uid);
        }
    }

    private void openCustomLaunch(String uid) {
        submitting = false;
        if (dialog != null && dialog.isShowing()) dialog.dismiss();
        boolean sameProj = a.session != null && targetProjectId.equals(a.session.projectId);
        if (sameProj) {
            new SessionDialogs(a).launch(uid);
        } else {
            a.openProjectDestination(targetProjectId, targetProjectName, TaskActivity.intent(a, uid));
        }
    }

    private static List<String> extractTags(JSONObject unit) {
        List<String> out = new ArrayList<>();
        JSONArray arr = unit == null ? null : unit.optJSONArray("tags");
        if (arr != null) {
            for (int i = 0; i < arr.length(); i++) {
                String t = arr.optString(i, "").trim();
                if (!t.isEmpty()) out.add(t);
            }
        }
        return out;
    }
}
