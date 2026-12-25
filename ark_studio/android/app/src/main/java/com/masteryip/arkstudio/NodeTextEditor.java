/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.InputType;
import android.view.WindowManager;
import android.widget.Button;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONObject;

/** Text fields use the same Markdown source as the web editor. */
final class NodeTextEditor {
    static final class Draft {
        final String titleBase, bodyBase, title, body;
        Draft(String titleBase, String bodyBase, String title, String body) {
            this.titleBase = titleBase;
            this.bodyBase = bodyBase;
            this.title = title;
            this.body = body;
        }

        boolean dirty() {
            return !titleBase.equals(title) || !bodyBase.equals(body);
        }
    }

    private final NodeActivity activity;
    private final AlertDialog dialog;
    private final EditText titleField, bodyField;
    private String titleBase, bodyBase;

    NodeTextEditor(NodeActivity a, Draft restored) {
        activity = a;
        titleBase = restored == null ? a.unit.optString("title") : restored.titleBase;
        bodyBase = restored == null ? a.unit.optString("body") : restored.bodyBase;
        LinearLayout form = Ui.column(a);
        form.setPadding(Ui.dp(a, 18), Ui.dp(a, 8), Ui.dp(a, 18), Ui.dp(a, 8));
        form.addView(Ui.small(a, a.getString(R.string.share_title_label)));
        titleField = Ui.input(a, a.getString(R.string.share_title_label), InputType.TYPE_CLASS_TEXT
                | InputType.TYPE_TEXT_FLAG_CAP_SENTENCES);
        titleField.setText(restored == null ? titleBase : restored.title);
        form.addView(titleField);
        form.addView(Ui.small(a, a.getString(R.string.body)));
        bodyField = Ui.multiline(a, a.getString(R.string.body));
        bodyField.setMinLines(5);
        bodyField.setMaxLines(Integer.MAX_VALUE);
        bodyField.setText(restored == null ? bodyBase : restored.body);
        form.addView(bodyField);
        ScrollView scroll = new ScrollView(a);
        scroll.addView(form);
        dialog = new ArkDialogs.Platform(a).setTitle(R.string.node_edit).setView(scroll)
                .setNegativeButton(R.string.cancel, null).setPositiveButton(R.string.share_save, null).create();
        dialog.setOnDismissListener(d -> a.editor = null);
        dialog.setCanceledOnTouchOutside(false);
        dialog.setOnKeyListener((d, code, ev) -> {
            if (code != android.view.KeyEvent.KEYCODE_BACK) return false;
            if (ev.getAction() == android.view.KeyEvent.ACTION_UP && titleField.isEnabled()) cancel();
            return true;
        });
        dialog.show();
        dialog.getWindow().setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE);
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setOnClickListener(v -> cancel());
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setOnClickListener(v -> save(false));
    }

    Draft draft() {
        return new Draft(titleBase, bodyBase, titleField.getText().toString(), bodyField.getText().toString());
    }

    private void cancel() {
        if (!draft().dirty()) {
            dialog.dismiss();
            return;
        }
        new ArkDialogs.Platform(activity).setMessage(R.string.node_discard_question)
                .setNegativeButton(R.string.node_keep_editing, null)
                .setPositiveButton(R.string.node_discard, (d, w) -> dialog.dismiss()).show();
    }

    private void busy(boolean value) {
        titleField.setEnabled(!value);
        bodyField.setEnabled(!value);
        dialog.getButton(AlertDialog.BUTTON_POSITIVE).setEnabled(!value);
        dialog.getButton(AlertDialog.BUTTON_NEGATIVE).setEnabled(!value);
    }

    private void save(boolean replace) {
        Draft draft = draft();
        if (draft.title.trim().isEmpty()) {
            titleField.setError(activity.getString(R.string.required));
            return;
        }
        if (!draft.dirty()) {
            dialog.dismiss();
            return;
        }
        busy(true);
        String path = "/api/units/" + ArkClient.enc(activity.uid);
        Async.run(activity, () -> {
            JSONObject current = activity.api.getFresh(path).getJSONObject("unit");
            JSONObject patch = new JSONObject();
            patchField(patch, current, "title", draft.titleBase, draft.title, replace);
            patchField(patch, current, "body", draft.bodyBase, draft.body, replace);
            if (patch.length() > 0) activity.api.patch(path, patch);
            return true;
        }, ok -> {
            dialog.dismiss();
            activity.toast(activity.getString(R.string.node_saved));
            activity.changed();
        }, error -> {
            busy(false);
            if ("UNIT_TEXT_CONFLICT".equals(error.getCode())) {
                new ArkDialogs.Platform(activity).setMessage(R.string.node_conflict)
                        .setNegativeButton(R.string.node_keep_editing, null)
                        .setNeutralButton(R.string.node_reload, (d, w) -> {
                            dialog.dismiss();
                            activity.reload();
                        })
                        .setPositiveButton(R.string.node_replace, (d, w) -> save(true)).show();
            } else activity.toastError(error);
        });
    }

    /** Independently patch edited fields. Equal current values make retries idempotent. */
    private static void patchField(JSONObject patch, JSONObject current, String field, String base,
                                   String value, boolean replace) throws Exception {
        String now = current.getString(field);
        if (value.equals(base) || value.equals(now)) return;
        if (!replace && !now.equals(base)) throw new ApiException(409, "UNIT_TEXT_CONFLICT", field);
        patch.put("expected_" + field, now).put(field, value);
    }
}
