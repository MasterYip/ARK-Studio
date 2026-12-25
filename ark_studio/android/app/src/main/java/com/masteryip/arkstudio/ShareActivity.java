/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Intent;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Color;
import android.net.Uri;
import android.os.Bundle;
import android.text.Editable;
import android.text.TextWatcher;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.TaskHandoffModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.InputStream;
import java.util.Arrays;
import java.util.List;

/**
 * Share-to-ARK: text, a link, or an image shared from another app becomes an
 * idea/task/question/note unit and can be handed off in one step to an existing
 * or new Agent session via {@link HandoffTargetRail} (D-0770 Option A, T-0923).
 *
 * <p>Image shares targeting an existing session create the unit, upload the
 * attachment first ({@link UnitImageUpload}), and only then call
 * {@code POST /api/task-handoff} so the Agent sees the attached image immediately.
 */
public class ShareActivity extends BaseActivity {
    private static final String[] SHARE_TYPES = {"idea", "task", "question", "note"};
    private static final int[] SHARE_TYPE_LABELS = {
            R.string.type_idea, R.string.task,
            R.string.label_question, R.string.type_note
    };

    private Uri image;
    private String imageMime;
    private String targetProjectId = "";
    private String targetProjectName = "";
    private ArkClient targetClient;
    private String selectedType = "idea";

    private TextView projectChip;
    private final TextView[] typeChips = new TextView[4];
    private EditText title;
    private EditText body;
    private HandoffTargetRail rail;
    private Button save;
    private TextView where;
    private boolean submitting;

    @Override
    protected void onCreate(Bundle savedInstanceState) {
        super.onCreate(savedInstanceState);
        if (!ready()) return;
        targetProjectId = session.projectId;
        targetProjectName = session.projectName;
        targetClient = api;
        buildFrame(getString(R.string.share_label), true);
        setSubtitle(targetProjectName + " · " + MainActivity.displayUser(session));
        Intent intent = getIntent();
        String text = intent.getStringExtra(Intent.EXTRA_TEXT);
        String subject = intent.getStringExtra(Intent.EXTRA_SUBJECT);
        if (Intent.ACTION_SEND.equals(intent.getAction()) && intent.getType() != null
                && intent.getType().startsWith("image/")) {
            image = intent.getParcelableExtra(Intent.EXTRA_STREAM);
            imageMime = intent.getType();
        }
        render(subject, text);
    }

    @Override
    protected void onDestroy() {
        if (rail != null) rail.cancelPending();
        super.onDestroy();
    }

    private void render(String subject, String text) {
        content.removeAllViews();
        if (session.isReadOnly()) {
            content.addView(Ui.body(this, getString(R.string.share_read_only)));
            return;
        }

        // Top project selector + unit type pills
        LinearLayout topRow = Ui.row(this);
        topRow.setGravity(Gravity.CENTER_VERTICAL);
        projectChip = Ui.oneLine(Ui.mediumLabel(this, "#" + targetProjectName + " ▾",
                12.5f, ZhihuReviewCardView.zhihuTitle(this)));
        projectChip.setPadding(Ui.dp(this, 10), Ui.dp(this, 5), Ui.dp(this, 10), Ui.dp(this, 5));
        projectChip.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        Ui.clickable(projectChip, v -> pickProject());
        topRow.addView(projectChip, Ui.lp(Ui.WRAP, Ui.WRAP));
        content.addView(topRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        LinearLayout kindRow = Ui.row(this);
        kindRow.setGravity(Gravity.CENTER_VERTICAL);
        for (int i = 0; i < SHARE_TYPES.length; i++) {
            final String t = SHARE_TYPES[i];
            TextView pill = Ui.oneLine(Ui.label(this, getString(SHARE_TYPE_LABELS[i]), 12.5f, Ui.muted(this), false));
            pill.setPadding(Ui.dp(this, 11), Ui.dp(this, 5), Ui.dp(this, 11), Ui.dp(this, 5));
            Ui.clickable(pill, v -> {
                selectedType = t;
                syncTypePills();
                syncRailVisibility();
                syncSaveButton();
                if (TaskHandoffModel.isDispatchableUnit(selectedType, "open")) reloadRail(true);
            });
            typeChips[i] = pill;
            kindRow.addView(pill, Ui.margins(this, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        }
        content.addView(kindRow, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 0, 0, 10));
        syncTypePills();

        content.addView(Ui.small(this, getString(R.string.share_title_label)));
        title = Ui.input(this, getString(R.string.share_title_label),
                android.text.InputType.TYPE_CLASS_TEXT | android.text.InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        title.setText(defaultTitle(subject, text));
        title.addTextChangedListener(new TextWatcher() {
            @Override public void beforeTextChanged(CharSequence s, int start, int count, int after) {}
            @Override public void onTextChanged(CharSequence s, int start, int before, int count) {}
            @Override public void afterTextChanged(Editable s) { reloadRail(true); }
        });
        content.addView(title);
        content.addView(Ui.small(this, getString(R.string.share_body_label)));
        body = Ui.multiline(this, getString(R.string.share_body_label));
        body.setMaxLines(8);
        body.setText(text == null ? "" : text);
        content.addView(body);
        if (image != null) {
            ImageView preview = new ImageView(this);
            preview.setAdjustViewBounds(true);
            preview.setMaxHeight(Ui.dp(this, 220));
            preview.setContentDescription(getString(R.string.image));
            try (InputStream in = getContentResolver().openInputStream(image)) {
                BitmapFactory.Options options = new BitmapFactory.Options();
                options.inSampleSize = 4;
                Bitmap bitmap = BitmapFactory.decodeStream(in, null, options);
                preview.setImageBitmap(bitmap);
            } catch (Exception unreadable) {
                preview.setImageResource(R.drawable.ic_ark_prism);
            }
            content.addView(preview, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 6, 0, 8));
        }

        rail = new HandoffTargetRail(this, true, this::syncSaveButton);
        rail.setClient(targetClient);
        content.addView(rail, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 4));
        syncRailVisibility();

        save = Ui.button(this, getString(R.string.share_save), true, false);
        save.setOnClickListener(v -> submit());
        content.addView(save, Ui.margins(this, Ui.MATCH, Ui.WRAP, 0, 8, 0, 4));
        where = Ui.small(this, getString(R.string.share_where, targetProjectName, session.serverUrl));
        content.addView(where);
        syncSaveButton();
        reloadRail(false);
    }

    private void pickProject() {
        new ProjectPicker(this, proj -> {
            String nextId = proj.optString("id", "").trim();
            String nextName = proj.optString("name", nextId).trim();
            if (nextId.isEmpty() || nextId.equals(targetProjectId)) return;
            targetProjectId = nextId;
            targetProjectName = nextName.isEmpty() ? nextId : nextName;
            AccountSession scoped = session.withProject(
                    targetProjectId, targetProjectName, proj.optString("permission", session.permission));
            targetClient = Accounts.client(scoped);
            setSubtitle(targetProjectName + " · " + MainActivity.displayUser(session));
            if (projectChip != null) projectChip.setText("#" + targetProjectName + " ▾");
            if (where != null) where.setText(getString(R.string.share_where, targetProjectName, session.serverUrl));
            if (rail != null) {
                rail.setClient(targetClient);
                reloadRail(false);
            }
        }).forTargetSelection(R.string.picker_choose_target).show(false);
    }

    private void syncTypePills() {
        int blue = ZhihuReviewCardView.zhihuBlue(this);
        for (int i = 0; i < SHARE_TYPES.length; i++) {
            boolean active = SHARE_TYPES[i].equals(selectedType);
            TextView tv = typeChips[i];
            if (tv == null) continue;
            tv.setTextColor(active ? Color.WHITE : ZhihuReviewCardView.zhihuTitle(this));
            tv.setTypeface(active ? Ui.bold(this) : Ui.medium(this));
            tv.setBackground(Ui.rounded(active ? blue : ZhihuReviewCardView.zhihuPillBg(this), 0, this, 999));
        }
    }

    private void syncRailVisibility() {
        if (rail == null) return;
        rail.setVisibility(TaskHandoffModel.isDispatchableUnit(selectedType, "open") ? View.VISIBLE : View.GONE);
    }

    private void syncSaveButton() {
        if (save == null) return;
        if (submitting) {
            save.setEnabled(false);
            save.setText(R.string.sl_launching);
            return;
        }
        save.setEnabled(true);
        if (rail == null || rail.getVisibility() != View.VISIBLE) {
            save.setText(R.string.share_save);
            return;
        }
        TaskHandoffModel.TargetChoice t = rail.selectedTarget();
        if (t.isSaveOnly()) save.setText(R.string.share_save);
        else if (t.isSession()) save.setText(R.string.quick_capture_create_and_dispatch);
        else save.setText(R.string.dispatch_btn_create_start);
    }

    private void reloadRail(boolean debounced) {
        if (rail == null || !TaskHandoffModel.isDispatchableUnit(selectedType, "open")) return;
        String q = title == null ? "" : title.getText().toString().trim();
        List<String> tags = Arrays.asList("mobile", "shared");
        if (debounced) rail.scheduleReload("", tags, q, selectedType);
        else rail.load("", tags, q, selectedType);
    }

    static String defaultTitle(String subject, String text) {
        if (subject != null && !subject.trim().isEmpty()) return subject.trim();
        if (text == null || text.trim().isEmpty()) return "";
        String first = text.trim().split("\n", 2)[0];
        return first.length() > 80 ? first.substring(0, 77) + "…" : first;
    }

    private void submit() {
        if (submitting) return;
        String name = title.getText().toString().trim();
        String text = body.getText().toString().trim();
        if (name.isEmpty()) name = image != null ? getString(R.string.shared_image) : defaultTitle(null, text);
        if (name.isEmpty()) {
            title.setError(getString(R.string.required));
            return;
        }
        final String finalName = name;
        final String type = selectedType;
        final boolean dispatchable = TaskHandoffModel.isDispatchableUnit(type, "open") && rail != null;
        final TaskHandoffModel.TargetChoice target = dispatchable
                ? rail.selectedTarget()
                : new TaskHandoffModel.TargetChoice(TaskHandoffModel.KIND_SAVE_ONLY, "", null);
        final String mode = dispatchable ? rail.selectedMode() : TaskHandoffModel.MODE_AUTO;
        final ArkClient clientRef = targetClient == null ? api : targetClient;
        final List<String> tags = Arrays.asList("mobile", "shared");

        submitting = true;
        syncSaveButton();

        // Text-only share targeting an existing session -> atomic POST /api/task-handoff {create, ...}
        if (target.isSession() && !TaskHandoffModel.requiresCreateUploadThenHandoff(image != null, target)) {
            Async.run(this, () -> {
                JSONObject atomic = TaskHandoffModel.buildAtomicCreatePayload(
                        type, finalName, text, tags, target.sessionId, "", mode);
                try {
                    return clientRef.post("/api/task-handoff", atomic);
                } catch (ApiException err) {
                    if (!TaskHandoffModel.isLegacyServerFallbackStatus(err.getStatus())) throw err;
                    JSONObject created = clientRef.post("/api/units", unitPayload(type, finalName, text));
                    String uid = created.getJSONObject("unit").getString("uid");
                    try {
                        return clientRef.post("/api/task-handoff",
                                TaskHandoffModel.buildExistingUnitPayload(uid, target.sessionId, "", mode));
                    } catch (ApiException ignored) {
                        return created;
                    }
                }
            }, res -> {
                submitting = false;
                SimpleFeedDetailActivity.mutationVersion++;
                if (res != null && res.optJSONObject("handoff") != null) {
                    String fallback = target.session == null ? target.sessionId : target.session.title;
                    toast(HandoffTargetRail.formatHandoffToast(this, res, fallback));
                } else {
                    String uid = res == null || res.optJSONObject("unit") == null
                            ? "" : res.optJSONObject("unit").optString("uid", "");
                    toast(getString(R.string.share_saved, uid));
                }
                finish();
            }, this::handleError);
            return;
        }

        // Image share (upload BEFORE handoff so Agent reads the attached image) or save/new-session paths
        Async.run(this, () -> {
            JSONObject created = clientRef.post("/api/units", unitPayload(type, finalName, text));
            JSONObject unit = created.getJSONObject("unit");
            String uid = unit.getString("uid");
            if (image != null) {
                UnitImageUpload.upload(this, clientRef, uid, image, imageMime, "");
            }
            if (target.isSession()) {
                try {
                    return clientRef.post("/api/task-handoff",
                            TaskHandoffModel.buildExistingUnitPayload(uid, target.sessionId, "", mode));
                } catch (ApiException err) {
                    if (!TaskHandoffModel.isLegacyServerFallbackStatus(err.getStatus())) throw err;
                    return created;
                }
            }
            return created;
        }, res -> {
            submitting = false;
            SimpleFeedDetailActivity.mutationVersion++;
            JSONObject unit = res == null ? null : res.optJSONObject("unit");
            String uid = unit == null ? "" : unit.optString("uid", "");
            if (target.isSession()) {
                if (res != null && res.optJSONObject("handoff") != null) {
                    String fallback = target.session == null ? target.sessionId : target.session.title;
                    toast(HandoffTargetRail.formatHandoffToast(this, res, fallback));
                } else {
                    toast(getString(R.string.share_saved, uid));
                }
                finish();
            } else if (target.isNewDefault() && !uid.isEmpty()) {
                HandoffTargetRail.launchDefaultSession(
                        this, clientRef, targetProjectId, targetProjectName,
                        rail.defaultLaunch(), uid, finalName, text,
                        this::finish,
                        () -> openAfterCreate(uid, true));
            } else if (target.isNewCustom() && !uid.isEmpty()) {
                openAfterCreate(uid, true);
            } else {
                toast(getString(R.string.share_saved, uid));
                openAfterCreate(uid, false);
            }
        }, this::handleError);
    }

    private JSONObject unitPayload(String type, String finalName, String text) throws Exception {
        return new JSONObject()
                .put("type", type)
                .put("title", finalName)
                .put("body", text)
                .put("tags", new JSONArray().put("mobile").put("shared"));
    }

    private void openAfterCreate(String uid, boolean launchCustom) {
        if (uid == null || uid.isEmpty()) {
            finish();
            return;
        }
        boolean sameProj = targetProjectId.equals(session.projectId);
        if (launchCustom) {
            if (sameProj) {
                new SessionDialogs(this).launch(uid);
            } else {
                openProjectDestination(targetProjectId, targetProjectName, TaskActivity.intent(this, uid));
                finish();
            }
        } else {
            if (sameProj) {
                startActivity(NodeActivity.intent(this, uid));
            } else {
                openProjectDestination(targetProjectId, targetProjectName, NodeActivity.intent(this, uid));
            }
            finish();
        }
    }

    private void handleError(ApiException err) {
        submitting = false;
        syncSaveButton();
        if (err.isSignedOut()) signedOut();
        else toastError(err);
    }

    @Override
    protected void reload() {
        doneRefreshing();
    }
}
