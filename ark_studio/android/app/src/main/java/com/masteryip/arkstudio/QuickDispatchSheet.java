/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.GradientDrawable;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.view.Window;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AppCompatDialog;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.ResearchLineScope;
import com.masteryip.arkstudio.model.TaskHandoffModel;
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Single keyboard-adaptive "Quick Record & Dispatch" Bottom Sheet launched from the
 * center {@code +} button on the bottom navigation bar (D-0770 Option A, T-0922).
 */
final class QuickDispatchSheet {
    private static final String[] TYPES = {"idea", "task", "question"};
    private static final int[] TYPE_LABELS = {
            R.string.type_idea, R.string.task, R.string.label_question
    };

    private final BaseActivity a;
    private final Runnable onDone;
    private AppCompatDialog dialog;

    private String targetProjectId;
    private String targetProjectName;
    private boolean targetReadOnly;
    private ArkClient targetClient;
    private String selectedType = "idea";
    private String selectedLineTag = "";
    private String linePrefix = "branch";
    private List<String> availableLines = Collections.emptyList();

    private TextView projectChip;
    private TextView lineChip;
    private final TextView[] typeChips = new TextView[3];
    private EditText titleInput;
    private EditText bodyInput;
    private HandoffTargetRail rail;
    private Button submitBtn;
    private boolean submitting;

    private QuickDispatchSheet(BaseActivity owner, Runnable onDone) {
        this.a = owner;
        this.onDone = onDone;
        this.targetProjectId = owner.session == null ? "" : owner.session.projectId;
        this.targetProjectName = owner.session == null ? "" : owner.session.projectName;
        this.targetReadOnly = owner.session != null && owner.session.isReadOnly();
        this.targetClient = owner.api;
    }

    static void show(BaseActivity owner) {
        if (owner == null || owner.session == null || owner.isFinishing() || owner.isDestroyed()) return;
        new QuickDispatchSheet(owner, Links.refreshRun(owner)).open();
    }

    private void open() {
        dialog = new AppCompatDialog(a);
        dialog.supportRequestWindowFeature(Window.FEATURE_NO_TITLE);

        LinearLayout sheet = Ui.column(a);
        GradientDrawable bg = new GradientDrawable();
        bg.setColor(Ui.cardColor(a));
        float r = Ui.dp(a, 20);
        bg.setCornerRadii(new float[]{r, r, r, r, 0, 0, 0, 0});
        sheet.setBackground(bg);

        // Grabber pill
        View grab = new View(a);
        grab.setBackground(Ui.rounded(Ui.border(a), 0, a, 999));
        LinearLayout.LayoutParams grabLp = Ui.margins(a, Ui.dp(a, 36), Ui.dp(a, 4), 0, 8, 0, 4);
        grabLp.gravity = Gravity.CENTER_HORIZONTAL;
        sheet.addView(grab, grabLp);

        // Top bar: Project switcher chip + ARK Assistant quick pill + close button
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(Ui.dp(a, 14), Ui.dp(a, 4), Ui.dp(a, 10), Ui.dp(a, 8));

        projectChip = Ui.oneLine(Ui.mediumLabel(a, "#" + targetProjectName + " ▾",
                13f, ZhihuReviewCardView.zhihuTitle(a)));
        projectChip.setPadding(Ui.dp(a, 10), Ui.dp(a, 5), Ui.dp(a, 10), Ui.dp(a, 5));
        projectChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        Ui.clickable(projectChip, v -> pickProject());
        header.addView(projectChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        header.addView(new View(a), Ui.lp(0, 1, 1f));
        header.addView(buildAssistantShortcut(), Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

        TextView closeBtn = Ui.label(a, "×", 20f, Ui.muted(a), false);
        closeBtn.setGravity(Gravity.CENTER);
        closeBtn.setContentDescription(a.getString(R.string.cancel));
        closeBtn.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        Ui.clickable(closeBtn, v -> dialog.dismiss());
        header.addView(closeBtn, Ui.lp(Ui.dp(a, 30), Ui.dp(a, 30)));
        sheet.addView(header, Ui.lp(Ui.MATCH, Ui.WRAP));
        sheet.addView(Ui.divider(a));

        ScrollView scroll = new ScrollView(a);
        LinearLayout body = Ui.column(a);
        body.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 10));

        if (targetReadOnly) {
            body.addView(Ui.body(a, a.getString(R.string.share_read_only)),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 12, 0, 18));
        } else {
            // Row: unit type pills (Idea / Task / Question) + optional research-line chip
            LinearLayout typeRow = Ui.row(a);
            typeRow.setGravity(Gravity.CENTER_VERTICAL);
            for (int i = 0; i < TYPES.length; i++) {
                final String t = TYPES[i];
                TextView pill = Ui.oneLine(Ui.label(a, a.getString(TYPE_LABELS[i]), 12.5f, Ui.muted(a), false));
                pill.setPadding(Ui.dp(a, 11), Ui.dp(a, 5), Ui.dp(a, 11), Ui.dp(a, 5));
                Ui.clickable(pill, v -> {
                    selectedType = t;
                    syncTypePills();
                    reloadRail(true);
                });
                typeChips[i] = pill;
                typeRow.addView(pill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            }
            typeRow.addView(new View(a), Ui.lp(0, 1, 1f));
            lineChip = Ui.oneLine(Ui.mediumLabel(a, a.getString(R.string.simple_map_all_lines) + " ▾",
                    11.5f, Ui.muted(a)));
            lineChip.setPadding(Ui.dp(a, 9), Ui.dp(a, 5), Ui.dp(a, 9), Ui.dp(a, 5));
            lineChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
            lineChip.setVisibility(View.GONE);
            Ui.clickable(lineChip, v -> pickLine());
            typeRow.addView(lineChip, Ui.lp(Ui.WRAP, Ui.WRAP));
            body.addView(typeRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
            syncTypePills();

            titleInput = Ui.input(a, a.getString(R.string.share_title_label),
                    InputType.TYPE_CLASS_TEXT | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
            titleInput.setSingleLine(true);
            titleInput.addTextChangedListener(new TextWatcher() {
                @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
                @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
                @Override public void afterTextChanged(Editable s) { reloadRail(true); }
            });
            body.addView(titleInput, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

            bodyInput = Ui.multiline(a, a.getString(R.string.dispatch_body_hint));
            bodyInput.setMinLines(2);
            bodyInput.setMaxLines(5);
            body.addView(bodyInput, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));

            rail = new HandoffTargetRail(a, true, this::syncSubmitButton);
            rail.setClient(targetClient);
            body.addView(rail, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }
        scroll.addView(body);
        sheet.addView(scroll, Ui.lp(Ui.MATCH, 0, 1f));

        if (!targetReadOnly) {
            sheet.addView(Ui.divider(a));
            LinearLayout footer = Ui.row(a);
            footer.setPadding(Ui.dp(a, 14), Ui.dp(a, 10), Ui.dp(a, 14), Ui.dp(a, 12));
            submitBtn = Ui.button(a, a.getString(R.string.quick_capture_create_and_dispatch), true, false);
            submitBtn.setOnClickListener(v -> submit());
            footer.addView(submitBtn, Ui.lp(Ui.MATCH, Ui.WRAP));
            sheet.addView(footer, Ui.lp(Ui.MATCH, Ui.WRAP));
            syncSubmitButton();
        }

        dialog.setContentView(sheet);
        dialog.setOnDismissListener(d -> { if (rail != null) rail.cancelPending(); });
        Window win = dialog.getWindow();
        if (win != null) {
            win.setBackgroundDrawable(new ColorDrawable(Color.TRANSPARENT));
            win.setLayout(WindowManager.LayoutParams.MATCH_PARENT, WindowManager.LayoutParams.WRAP_CONTENT);
            win.setGravity(Gravity.BOTTOM);
            win.setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE
                    | WindowManager.LayoutParams.SOFT_INPUT_STATE_VISIBLE);
        }
        dialog.show();

        if (!targetReadOnly) {
            if (titleInput != null) titleInput.requestFocus();
            loadBranches();
            reloadRail(false);
        }
    }

    private View buildAssistantShortcut() {
        LinearLayout pill = Ui.row(a);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        pill.setPadding(Ui.dp(a, 9), Ui.dp(a, 5), Ui.dp(a, 9), Ui.dp(a, 5));
        pill.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        ImageView ic = new ImageView(a);
        ic.setImageResource(R.drawable.ic_web_message);
        ic.setColorFilter(ZhihuReviewCardView.zhihuBlue(a));
        pill.addView(ic, Ui.margins(a, Ui.dp(a, 14), Ui.dp(a, 14), 0, 0, 5, 0));
        pill.addView(Ui.oneLine(Ui.mediumLabel(a, a.getString(R.string.simple_add_assistant),
                11.5f, ZhihuReviewCardView.zhihuTitle(a))), Ui.lp(Ui.WRAP, Ui.WRAP));
        UnreadBadges.AssistantBadge badge = BadgeStore.get().assistant();
        int dotColor = badge.isError() ? Ui.semErrorSolid(a)
                : (badge.isUnread() ? Ui.semUnreadSolid(a) : 0);
        if (dotColor != 0) {
            View dot = Ui.unreadDot(a, dotColor, false);
            pill.addView(dot, Ui.margins(a, Ui.dp(a, 6), Ui.dp(a, 6), 5, 0, 0, 0));
        }
        Ui.clickable(pill, v -> {
            dialog.dismiss();
            a.startActivity(new Intent(a, AssistantActivity.class));
        });
        return pill;
    }

    private void syncTypePills() {
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        for (int i = 0; i < TYPES.length; i++) {
            boolean active = TYPES[i].equals(selectedType);
            TextView tv = typeChips[i];
            if (tv == null) continue;
            tv.setTextColor(active ? Color.WHITE : ZhihuReviewCardView.zhihuTitle(a));
            tv.setTypeface(active ? Ui.bold(a) : Ui.medium(a));
            tv.setBackground(Ui.rounded(active ? blue : ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
        }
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
        if (t.isSaveOnly()) submitBtn.setText(R.string.dispatch_save_only);
        else if (t.isSession()) submitBtn.setText(R.string.quick_capture_create_and_dispatch);
        else submitBtn.setText(R.string.dispatch_btn_create_start);
    }

    private void pickProject() {
        new ProjectPicker(a, proj -> {
            String nextId = proj.optString("id", "").trim();
            String nextName = proj.optString("name", nextId).trim();
            if (nextId.isEmpty() || nextId.equals(targetProjectId)) return;
            targetProjectId = nextId;
            targetProjectName = nextName.isEmpty() ? nextId : nextName;
            AccountSession targetSess = a.session.withProject(
                    targetProjectId, targetProjectName, proj.optString("permission", a.session.permission));
            targetClient = Accounts.client(targetSess);
            selectedLineTag = "";
            if (projectChip != null) projectChip.setText("#" + targetProjectName + " ▾");
            if (lineChip != null) lineChip.setVisibility(View.GONE);
            if (rail != null) {
                rail.setClient(targetClient);
                reloadRail(false);
            }
            loadBranches();
        }).forTargetSelection(R.string.picker_choose_target).show(false);
    }

    private void loadBranches() {
        if (targetClient == null || lineChip == null) return;
        final String projId = targetProjectId;
        final ArkClient clientRef = targetClient;
        Async.run(a, () -> clientRef.get("/api/project/branches"), res -> {
            if (!projId.equals(targetProjectId) || a.isFinishing() || a.isDestroyed()) return;
            linePrefix = ResearchLineScope.effectivePrefix(res, "branch");
            List<String> lines = new ArrayList<>();
            JSONArray items = res == null ? null : res.optJSONArray("items");
            if (items != null) {
                for (int i = 0; i < items.length(); i++) {
                    JSONObject item = items.optJSONObject(i);
                    String name = item == null ? "" : item.optString("name", "").trim();
                    if (!name.isEmpty()) lines.add(name);
                }
            }
            availableLines = lines;
            lineChip.setVisibility(lines.isEmpty() ? View.GONE : View.VISIBLE);
            syncLineChip();
        }, err -> {});
    }

    private void pickLine() {
        ActionSheet.Builder sheet = ActionSheet.with(a).title(a.getString(R.string.rs_lines));
        sheet.add(ActionSheet.Item.of("none", a.getString(R.string.simple_map_all_lines), 0, 0, () -> {
            selectedLineTag = "";
            syncLineChip();
            reloadRail(false);
        }).withBadge(selectedLineTag.isEmpty() ? "✓" : ""));
        for (String line : availableLines) {
            final String tag = linePrefix + ":" + line;
            sheet.add(ActionSheet.Item.of(tag, line, R.drawable.ic_web_branch, 1, () -> {
                selectedLineTag = tag;
                syncLineChip();
                reloadRail(false);
            }).withBadge(tag.equals(selectedLineTag) ? "✓" : ""));
        }
        sheet.show();
    }

    private void syncLineChip() {
        if (lineChip == null) return;
        boolean has = !selectedLineTag.isEmpty();
        String label = has ? ResearchLineScope.normalizeLine(selectedLineTag, linePrefix)
                : a.getString(R.string.simple_map_all_lines);
        int blue = ZhihuReviewCardView.zhihuBlue(a);
        lineChip.setText(label + " ▾");
        lineChip.setTextColor(has ? blue : Ui.muted(a));
        lineChip.setBackground(Ui.rounded(
                has ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a), 0, a, 999));
    }

    private List<String> activeTags() {
        List<String> tags = new ArrayList<>();
        tags.add("mobile");
        if (!selectedLineTag.isEmpty()) tags.add(selectedLineTag);
        return tags;
    }

    private void reloadRail(boolean debounced) {
        if (rail == null) return;
        String q = titleInput == null ? "" : titleInput.getText().toString().trim();
        if (debounced) rail.scheduleReload("", activeTags(), q, selectedType);
        else rail.load("", activeTags(), q, selectedType);
    }

    private void submit() {
        if (submitting || titleInput == null || rail == null) return;
        String title = titleInput.getText().toString().trim();
        if (title.isEmpty()) {
            titleInput.setError(a.getString(R.string.required));
            titleInput.requestFocus();
            return;
        }
        String bodyText = bodyInput == null ? "" : bodyInput.getText().toString().trim();
        final TaskHandoffModel.TargetChoice target = rail.selectedTarget();
        final String mode = rail.selectedMode();
        final List<String> tags = activeTags();
        final ArkClient clientRef = targetClient;
        submitting = true;
        syncSubmitButton();

        if (target.isSession()) {
            Async.run(a, () -> {
                JSONObject atomic = TaskHandoffModel.buildAtomicCreatePayload(
                        selectedType, title, bodyText, tags, target.sessionId, "", mode);
                try {
                    return clientRef.post("/api/task-handoff", atomic);
                } catch (ApiException err) {
                    if (!TaskHandoffModel.isLegacyServerFallbackStatus(err.getStatus())) throw err;
                    // Fallback for older servers: create unit first, then hand off by UID
                    JSONObject created = clientRef.post("/api/units", buildUnitBody(title, bodyText, tags));
                    String uid = created.getJSONObject("unit").getString("uid");
                    try {
                        return clientRef.post("/api/task-handoff",
                                TaskHandoffModel.buildExistingUnitPayload(uid, target.sessionId, "", mode));
                    } catch (ApiException handoffErr) {
                        return created;
                    }
                }
            }, res -> {
                finishSuccess();
                if (res != null && res.optJSONObject("handoff") != null) {
                    String fallback = target.session == null ? target.sessionId : target.session.title;
                    a.toast(HandoffTargetRail.formatHandoffToast(a, res, fallback));
                } else {
                    String uid = res == null || res.optJSONObject("unit") == null
                            ? "" : res.optJSONObject("unit").optString("uid", "");
                    a.toast(a.getString(R.string.share_saved, uid));
                }
            }, this::handleSubmitError);
            return;
        }

        // Save-only, default new session, or custom new session: create unit first
        Async.run(a, () -> clientRef.post("/api/units", buildUnitBody(title, bodyText, tags)), res -> {
            JSONObject unit = res == null ? null : res.optJSONObject("unit");
            String uid = unit == null ? "" : unit.optString("uid", "");
            if (target.isSaveOnly() || uid.isEmpty()) {
                finishSuccess();
                a.toast(a.getString(R.string.share_saved, uid));
            } else if (target.isNewDefault()) {
                HandoffTargetRail.launchDefaultSession(
                        a, clientRef, targetProjectId, targetProjectName,
                        rail.defaultLaunch(), uid, title, bodyText,
                        this::finishSuccess,
                        () -> openCustomLaunch(uid));
            } else {
                openCustomLaunch(uid);
            }
        }, this::handleSubmitError);
    }

    private JSONObject buildUnitBody(String title, String bodyText, List<String> tags) throws Exception {
        JSONArray tagArr = new JSONArray();
        for (String tg : tags) tagArr.put(tg);
        return new JSONObject()
                .put("type", selectedType)
                .put("title", title)
                .put("body", bodyText)
                .put("status", "open")
                .put("importance", "p2")
                .put("tags", tagArr);
    }

    private void openCustomLaunch(String uid) {
        finishSuccess();
        boolean sameProj = a.session != null && targetProjectId.equals(a.session.projectId);
        if (sameProj) {
            new SessionDialogs(a).launch(uid);
        } else {
            a.openProjectDestination(targetProjectId, targetProjectName, TaskActivity.intent(a, uid));
        }
    }

    private void finishSuccess() {
        submitting = false;
        SimpleFeedDetailActivity.mutationVersion++;
        ArkClient.clearReadCache();
        if (dialog != null && dialog.isShowing()) dialog.dismiss();
        if (onDone != null) onDone.run();
    }

    private void handleSubmitError(ApiException err) {
        submitting = false;
        syncSubmitButton();
        if (err.isSignedOut()) {
            if (dialog != null) dialog.dismiss();
            a.signedOut();
        } else {
            a.toastError(err);
        }
    }
}
