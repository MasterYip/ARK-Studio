/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * Unit, Review Group, and AutoGroup batch accept/approve/send-back/decide/comment action dialogs
 * and sticky capsule button builders for {@link SimpleFeedDetailActivity} (extracted in T-0454).
 */
final class SimpleDetailReviewActions {
    private SimpleDetailReviewActions() {}

    static View zhihuCapsule(
            SimpleFeedDetailActivity host,
            int iconRes,
            String label,
            int fg,
            int bg,
            boolean bold,
            Runnable onClick) {
        LinearLayout pill = Ui.row(host);
        pill.setGravity(Gravity.CENTER);
        pill.setBackground(Ui.rounded(bg, 0, host, 999));
        pill.setPadding(Ui.dp(host, 10), 0, Ui.dp(host, 11), 0);
        if (iconRes != 0) {
            ImageView iv = new ImageView(host);
            iv.setImageResource(iconRes);
            iv.setColorFilter(fg);
            pill.addView(iv, Ui.margins(host, Ui.dp(host, 17), Ui.dp(host, 17), 0, 0, 5, 0));
        }
        TextView tv = Ui.oneLine(Ui.label(host, label, 13.5f, fg, bold));
        pill.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
        Ui.clickable(pill, v -> onClick.run());
        return pill;
    }

    static void showUnitActionDialog(
            SimpleFeedDetailActivity host,
            int titleRes,
            int hintRes,
            boolean optional,
            String commentKind,
            String nextStatus,
            List<String> quickOptions,
            String prefillText) {
        LinearLayout body = Ui.column(host);
        body.setPadding(Ui.dp(host, 20), Ui.dp(host, 10), Ui.dp(host, 20), 0);
        EditText input = Ui.multiline(host, host.getString(hintRes));
        if (prefillText != null && !prefillText.isEmpty()) {
            input.setText(prefillText);
            input.setSelection(prefillText.length());
        }

        if (quickOptions != null && !quickOptions.isEmpty()) {
            for (String opt : quickOptions) {
                Button pick = Ui.segment(host, opt, false);
                pick.setSingleLine(false);
                pick.setMaxLines(2);
                pick.setEllipsize(TextUtils.TruncateAt.END);
                pick.setOnClickListener(v -> {
                    input.setText(opt);
                    input.setSelection(opt.length());
                });
                body.addView(pick, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
            }
        }
        body.addView(input);
        LinearLayout mentionHost = Ui.column(host);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(host, input, host.effectiveProjectId(), mentionHost);

        AlertDialog dialog = new ArkDialogs.Platform(host)
                .setTitle(titleRes)
                .setView(body)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button positive = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            positive.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                if (text.isEmpty() && !optional) {
                    input.setError(host.getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                positive.setEnabled(false);
                input.setEnabled(false);
                Async.run(host, () -> {
                    ArkClient scoped = host.api.forProject(host.effectiveProjectId());
                    String path = "/api/units/" + ArkClient.enc(host.unitUid);
                    if (!text.isEmpty()) {
                        scoped.post(path + "/comments", new JSONObject()
                                .put("body", text)
                                .put("kind", commentKind));
                    }
                    if (nextStatus != null) {
                        scoped.patch(path, new JSONObject().put("status", nextStatus));
                    }
                    return Boolean.TRUE;
                }, ok -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    if (nextStatus != null) {
                        SimpleFeedCache.removeFeedItem(host.session, host.effectiveProjectId(), host.unitUid, "");
                    } else {
                        SimpleFeedCache.markStale();
                    }
                    BadgeStore.get().invalidate();
                    SimpleFeedDetailActivity.mutationVersion++;
                    int toastRes = "accepted".equals(commentKind)
                            ? ("active".equals(nextStatus) ? R.string.simple_approved_toast : R.string.needs_accepted)
                            : "sent_back".equals(commentKind) ? R.string.needs_sent_back
                            : "decided".equals(commentKind) ? R.string.needs_decided
                            : R.string.needs_commented;
                    host.toast(host.getString(toastRes, host.unitUid));
                    host.reload();
                }, error -> {
                    positive.setEnabled(true);
                    input.setEnabled(true);
                    host.toastError(error);
                });
            });
        });
        dialog.show();
    }

    static void showReviewGroupDialog(
            SimpleFeedDetailActivity host,
            boolean accept,
            boolean approval) {
        int titleRes = accept
                ? (approval ? R.string.simple_action_approve : R.string.simple_action_accept)
                : R.string.simple_action_send_back;
        int hintRes = accept ? R.string.needs_accept_note : R.string.needs_send_back_reason;

        List<JSONObject> pendingMembers = new ArrayList<>();
        JSONArray ms = host.loadedReviewGroup != null
                ? host.loadedReviewGroup.optJSONArray("members")
                : (host.initialRawItem != null ? host.initialRawItem.optJSONArray("members") : null);
        for (int i = 0; ms != null && i < ms.length(); i++) {
            JSONObject m = ms.optJSONObject(i);
            if (m != null && ReviewUi.str(m, "outcome").isEmpty()) pendingMembers.add(m);
        }

        LinearLayout body = Ui.column(host);
        body.setPadding(Ui.dp(host, 20), Ui.dp(host, 10), Ui.dp(host, 20), 0);

        final List<CheckBox> boxes = new ArrayList<>();
        if (accept && pendingMembers.size() > 1) {
            TextView hint = Ui.label(host, host.getString(R.string.review_group_accept_hint),
                    12.5f, ZhihuReviewCardView.zhihuMuted(host), false);
            body.addView(hint, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            for (JSONObject m : pendingMembers) {
                CheckBox cb = new CheckBox(host);
                String mUid = SimpleFeedModel.extractUnitUid(m);
                String mTitle = ReviewUi.str(m, "title");
                cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
                cb.setTextSize(13.5f);
                cb.setTextColor(ZhihuReviewCardView.zhihuTitle(host));
                cb.setChecked(true);
                boxes.add(cb);
                body.addView(cb, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
            }
        }

        EditText input = Ui.multiline(host, host.getString(hintRes));
        body.addView(input, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, boxes.isEmpty() ? 0 : 8, 0, 0));
        LinearLayout mentionHost = Ui.column(host);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(host, input, host.effectiveProjectId(), mentionHost);

        ScrollView scroller = new ScrollView(host);
        scroller.addView(body);

        AlertDialog dialog = new ArkDialogs.Platform(host)
                .setTitle(titleRes)
                .setView(scroller)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                String text = input.getText().toString().trim();
                JSONObject memberDecisions = new JSONObject();
                boolean hasSendBack = !accept;
                if (!boxes.isEmpty()) {
                    for (int i = 0; i < pendingMembers.size() && i < boxes.size(); i++) {
                        if (!boxes.get(i).isChecked()) {
                            String mUid = SimpleFeedModel.extractUnitUid(pendingMembers.get(i));
                            if (!mUid.isEmpty()) {
                                try { memberDecisions.put(mUid, "send_back"); } catch (JSONException ignored) {}
                                hasSendBack = true;
                            }
                        }
                    }
                }
                if (hasSendBack && text.isEmpty()) {
                    input.setError(host.getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                Async.run(host, () -> {
                    ArkClient scoped = host.api.forProject(host.effectiveProjectId());
                    return scoped.post("/api/reviews/" + ArkClient.enc(host.reviewGroupId) + "/decide",
                            new JSONObject()
                                    .put("action", accept ? "accept" : "send_back")
                                    .put("note", text)
                                    .put("members", memberDecisions));
                }, ok -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    SimpleFeedCache.removeFeedItem(
                            host.session, host.effectiveProjectId(), host.unitUid, host.reviewGroupId);
                    BadgeStore.get().invalidate();
                    SimpleFeedDetailActivity.mutationVersion++;
                    String title = host.loadedReviewGroup != null && !ReviewUi.str(host.loadedReviewGroup, "title").isEmpty()
                            ? ReviewUi.str(host.loadedReviewGroup, "title")
                            : (host.initialTitle.isEmpty() ? host.reviewGroupId : host.initialTitle);
                    boolean closed = ok != null && ok.optBoolean("closed", false);
                    host.toast(host.getString(closed ? R.string.review_group_closed : R.string.review_group_decided, title));
                    host.finish();
                }, err -> {
                    pos.setEnabled(true);
                    input.setEnabled(true);
                    host.toastError(err);
                });
            });
        });
        dialog.show();
    }

    /** Batch accept / approve / send-back checklist dialog for an AutoGroup (同批提交). */
    static void showAutoGroupBatchDialog(
            SimpleFeedDetailActivity host,
            boolean accept,
            boolean approval) {
        final List<JSONObject> pending = host.pendingAutoGroupMembers();
        if (pending.isEmpty()) {
            host.toast(host.getString(R.string.simple_autogroup_all_resolved));
            return;
        }
        int titleRes = accept
                ? (approval ? R.string.simple_action_approve_all : R.string.review_accept_all)
                : R.string.simple_action_send_back;
        int hintTopRes = accept
                ? (approval ? R.string.simple_action_approve_all_hint : R.string.review_accept_all_hint)
                : R.string.review_send_back_hint;
        int inputHintRes = accept ? R.string.needs_bulk_note : R.string.needs_send_back_reason;

        LinearLayout body = Ui.column(host);
        body.setPadding(Ui.dp(host, 20), Ui.dp(host, 10), Ui.dp(host, 20), 0);
        TextView hint = Ui.label(host, host.getString(hintTopRes),
                12.5f, ZhihuReviewCardView.zhihuMuted(host), false);
        body.addView(hint, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        final List<CheckBox> boxes = new ArrayList<>(pending.size());
        for (JSONObject m : pending) {
            CheckBox cb = new CheckBox(host);
            String mUid = SimpleFeedModel.extractUnitUid(m);
            String mTitle = ReviewUi.str(m, "title");
            cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
            cb.setTextSize(13.5f);
            cb.setTextColor(ZhihuReviewCardView.zhihuTitle(host));
            cb.setMaxLines(2);
            cb.setChecked(true);
            boxes.add(cb);
            body.addView(cb, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        }

        EditText input = Ui.multiline(host, host.getString(inputHintRes));
        body.addView(input, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        LinearLayout mentionHost = Ui.column(host);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(host, input, host.effectiveProjectId(), mentionHost);

        ScrollView scroller = new ScrollView(host);
        scroller.addView(body);

        AlertDialog dialog = new ArkDialogs.Platform(host)
                .setTitle(titleRes)
                .setView(scroller)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(titleRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                List<JSONObject> checked = new ArrayList<>();
                for (int i = 0; i < pending.size() && i < boxes.size(); i++) {
                    if (boxes.get(i).isChecked()) checked.add(pending.get(i));
                }
                if (checked.isEmpty()) {
                    host.toast(host.getString(R.string.needs_none_selected));
                    return;
                }
                String text = input.getText().toString().trim();
                if (!accept && text.isEmpty()) {
                    input.setError(host.getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                for (CheckBox cb : boxes) cb.setEnabled(false);
                final boolean allResolved = checked.size() >= pending.size();
                Async.run(host, () -> {
                    ArkClient scoped = host.api.forProject(host.effectiveProjectId());
                    List<String> handledUids = new ArrayList<>(checked.size());
                    for (JSONObject m : checked) {
                        String mUid = SimpleFeedModel.extractUnitUid(m);
                        if (mUid.isEmpty()) continue;
                        boolean mApproval = "approval".equalsIgnoreCase(ReviewUi.str(m, "review_kind")) || approval;
                        String nextStatus = accept
                                ? (mApproval ? "active" : "done")
                                : (mApproval ? "open" : "active");
                        String path = "/api/units/" + ArkClient.enc(mUid);
                        if (!text.isEmpty()) {
                            scoped.post(path + "/comments", new JSONObject()
                                    .put("body", text)
                                    .put("kind", accept ? "accepted" : "sent_back"));
                        }
                        scoped.patch(path, new JSONObject().put("status", nextStatus));
                        handledUids.add(mUid);
                    }
                    return handledUids;
                }, handledUids -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    BadgeStore.get().invalidate();
                    SimpleFeedDetailActivity.mutationVersion++;
                    host.seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
                    int toastRes = accept
                            ? (approval ? R.string.simple_autogroup_approved_n : R.string.needs_accepted_n)
                            : R.string.needs_sent_back_n;
                    host.toast(host.getString(toastRes, handledUids.size()));
                    if (allResolved) {
                        List<String> toRemove = new ArrayList<>(host.autoGroupMemberUids);
                        toRemove.addAll(handledUids);
                        if (!host.unitUid.isEmpty()) toRemove.add(host.unitUid);
                        SimpleFeedCache.removeFeedItems(host.session, host.effectiveProjectId(), toRemove);
                        host.finish();
                    } else {
                        SimpleFeedCache.markStale();
                        host.reload();
                    }
                }, err -> {
                    pos.setEnabled(true);
                    input.setEnabled(true);
                    for (CheckBox cb : boxes) cb.setEnabled(true);
                    host.toastError(err);
                });
            });
        });
        dialog.show();
    }

    /** Posts the same comment to all checked members of an AutoGroup batch. */
    static void showAutoGroupBatchCommentDialog(SimpleFeedDetailActivity host) {
        final List<JSONObject> members = !host.loadedAutoGroupMembers.isEmpty()
                ? host.loadedAutoGroupMembers : host.initialAutoGroupMembersFallback();
        if (members.isEmpty()) return;

        LinearLayout body = Ui.column(host);
        body.setPadding(Ui.dp(host, 20), Ui.dp(host, 10), Ui.dp(host, 20), 0);
        TextView hint = Ui.label(host, host.getString(R.string.simple_autogroup_batch_comment_hint),
                12.5f, ZhihuReviewCardView.zhihuMuted(host), false);
        body.addView(hint, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        final List<CheckBox> boxes = new ArrayList<>(members.size());
        for (JSONObject m : members) {
            CheckBox cb = new CheckBox(host);
            String mUid = SimpleFeedModel.extractUnitUid(m);
            String mTitle = ReviewUi.str(m, "title");
            cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
            cb.setTextSize(13.5f);
            cb.setTextColor(ZhihuReviewCardView.zhihuTitle(host));
            cb.setMaxLines(2);
            cb.setChecked(true);
            boxes.add(cb);
            body.addView(cb, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        }

        EditText input = Ui.multiline(host, host.getString(R.string.needs_comment_label));
        body.addView(input, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        LinearLayout mentionHost = Ui.column(host);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(host, input, host.effectiveProjectId(), mentionHost);

        ScrollView scroller = new ScrollView(host);
        scroller.addView(body);

        AlertDialog dialog = new ArkDialogs.Platform(host)
                .setTitle(R.string.simple_autogroup_batch_comment)
                .setView(scroller)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(R.string.needs_add_comment, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> {
                List<String> targetUids = new ArrayList<>();
                for (int i = 0; i < members.size() && i < boxes.size(); i++) {
                    if (boxes.get(i).isChecked()) {
                        String mUid = SimpleFeedModel.extractUnitUid(members.get(i));
                        if (!mUid.isEmpty()) targetUids.add(mUid);
                    }
                }
                if (targetUids.isEmpty()) {
                    host.toast(host.getString(R.string.needs_none_selected));
                    return;
                }
                String text = input.getText().toString().trim();
                if (text.isEmpty()) {
                    input.setError(host.getString(R.string.needs_reason_required));
                    input.requestFocus();
                    return;
                }
                pos.setEnabled(false);
                input.setEnabled(false);
                for (CheckBox cb : boxes) cb.setEnabled(false);
                Async.run(host, () -> {
                    ArkClient scoped = host.api.forProject(host.effectiveProjectId());
                    for (String mUid : targetUids) {
                        scoped.post("/api/units/" + ArkClient.enc(mUid) + "/comments", new JSONObject()
                                .put("body", text)
                                .put("kind", "comment"));
                    }
                    return targetUids.size();
                }, count -> {
                    dialog.dismiss();
                    ArkClient.clearReadCache();
                    SimpleFeedCache.markStale();
                    BadgeStore.get().invalidate();
                    SimpleFeedDetailActivity.mutationVersion++;
                    host.seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
                    host.toast(host.getString(R.string.simple_autogroup_commented_n, count));
                    host.reload();
                }, err -> {
                    pos.setEnabled(true);
                    input.setEnabled(true);
                    for (CheckBox cb : boxes) cb.setEnabled(true);
                    host.toastError(err);
                });
            });
        });
        dialog.show();
    }
}
