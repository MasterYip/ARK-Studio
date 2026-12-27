/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.graphics.Color;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.Button;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.AutoApprovalModel;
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
        Ui.clickable(pill, Async.click(onClick));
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
            AutoApprovalModel.Record aaRec = AutoApprovalUi.lookupChecked(
                    host.session, host.effectiveProjectId(), host.unitUid, host.initialKind);
            String matchedOpt = AutoApprovalModel.matchChosenDecisionOption(quickOptions, aaRec);
            boolean zh = AutoApprovalUi.isZh(host);
            for (String opt : quickOptions) {
                boolean isMatched = !matchedOpt.isEmpty() && matchedOpt.equals(opt);
                String btnLabel = isMatched
                        ? opt + "  [" + (aaRec != null && aaRec.isPendingCooldown()
                                ? AutoApprovalModel.tr(zh, "即将自动选择", "Auto-picking")
                                : AutoApprovalModel.tr(zh, "助手预选", "Pre-selected")) + "]"
                        : opt;
                Button pick = Ui.segment(host, btnLabel, isMatched);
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

        showSubmitDialog(host, titleRes, titleRes, body, (dialog, positive) -> {
            String text = input.getText().toString().trim();
            if (text.isEmpty() && !optional) {
                input.setError(host.getString(R.string.needs_reason_required));
                input.requestFocus();
                return;
            }
            final String prevStatus = host.loadedUnit != null
                    ? host.loadedUnit.optString("status", "review")
                    : "review";
            setControlsEnabled(false, positive, input, null);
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
                if (nextStatus != null) {
                    SimpleFeedCache.removeFeedItem(host.session, host.effectiveProjectId(), host.unitUid, "");
                }
                bumpMutation(nextStatus == null);
                String msg = "abandoned".equals(nextStatus)
                        ? host.getString(R.string.needs_abandon) + " " + host.unitUid
                        : host.getString("accepted".equals(commentKind)
                                ? ("active".equals(nextStatus) ? R.string.simple_approved_toast : R.string.needs_accepted)
                                : "sent_back".equals(commentKind) ? R.string.needs_sent_back
                                : "decided".equals(commentKind) ? R.string.needs_decided
                                : R.string.needs_commented, host.unitUid);
                if (nextStatus != null && !nextStatus.equals(prevStatus)) {
                    showUndoBar(host, msg, host.unitUid, host.effectiveProjectId(), prevStatus);
                } else {
                    host.toast(msg);
                }
                host.reload();
            }, reEnableOnFail(host, positive, input, null));
        });
    }

    private static List<CheckBox> addMemberBoxes(
            SimpleFeedDetailActivity host, LinearLayout body, List<JSONObject> members, boolean capLines) {
        List<CheckBox> boxes = new ArrayList<>(members.size());
        int fg = ZhihuReviewCardView.zhihuTitle(host);
        for (JSONObject m : members) {
            CheckBox cb = new CheckBox(host);
            String mUid = SimpleFeedModel.extractUnitUid(m);
            String mTitle = ReviewUi.str(m, "title");
            cb.setText(mTitle.isEmpty() ? mUid : (mUid + " · " + mTitle));
            cb.setTextSize(13.5f);
            cb.setTextColor(fg);
            if (capLines) cb.setMaxLines(2);
            cb.setChecked(true);
            boxes.add(cb);
            body.addView(cb, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 4));
        }
        return boxes;
    }

    private static EditText attachCommentInput(
            SimpleFeedDetailActivity host, LinearLayout body, int hintRes, int topGapDp) {
        EditText input = Ui.multiline(host, host.getString(hintRes));
        body.addView(input, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, topGapDp, 0, 0));
        LinearLayout mentionHost = Ui.column(host);
        mentionHost.setVisibility(View.GONE);
        body.addView(mentionHost, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        MentionPicker.attach(host, input, host.effectiveProjectId(), mentionHost);
        return input;
    }

    private static void bumpMutation(boolean markStale) {
        ArkClient.clearReadCache();
        if (markStale) SimpleFeedCache.markStale();
        BadgeStore.get().invalidate();
        SimpleFeedDetailActivity.mutationVersion++;
    }

    static void showReviewGroupDialog(
            SimpleFeedDetailActivity host,
            boolean accept,
            boolean approval) {
        int titleRes = accept
                ? (approval ? R.string.needs_approve : R.string.simple_action_accept)
                : R.string.needs_send_back;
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

        final List<CheckBox> boxes;
        if (accept && pendingMembers.size() > 1) {
            body.addView(Ui.label(host, host.getString(R.string.review_group_accept_hint),
                    12.5f, ZhihuReviewCardView.zhihuMuted(host), false),
                    Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            boxes = addMemberBoxes(host, body, pendingMembers, false);
        } else {
            boxes = new ArrayList<>();
        }
        EditText input = attachCommentInput(host, body, hintRes, boxes.isEmpty() ? 0 : 8);
        ScrollView scroller = new ScrollView(host);
        scroller.addView(body);

        showSubmitDialog(host, titleRes, titleRes, scroller, (dialog, pos) -> {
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
            setControlsEnabled(false, pos, input, null);
            Async.run(host, () -> {
                ArkClient scoped = host.api.forProject(host.effectiveProjectId());
                return scoped.post("/api/reviews/" + ArkClient.enc(host.reviewGroupId) + "/decide",
                        new JSONObject()
                                .put("action", accept ? "accept" : "send_back")
                                .put("note", text)
                                .put("members", memberDecisions));
            }, ok -> {
                dialog.dismiss();
                SimpleFeedCache.removeFeedItem(
                        host.session, host.effectiveProjectId(), host.unitUid, host.reviewGroupId);
                bumpMutation(false);
                String title = host.loadedReviewGroup != null && !ReviewUi.str(host.loadedReviewGroup, "title").isEmpty()
                        ? ReviewUi.str(host.loadedReviewGroup, "title")
                        : (host.initialTitle.isEmpty() ? host.reviewGroupId : host.initialTitle);
                boolean closed = ok != null && ok.optBoolean("closed", false);
                host.toast(host.getString(closed ? R.string.review_group_closed : R.string.review_group_decided, title));
                host.finish();
            }, reEnableOnFail(host, pos, input, null));
        });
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
                : R.string.needs_send_back;
        int hintTopRes = accept
                ? (approval ? R.string.simple_action_approve_all_hint : R.string.review_accept_all_hint)
                : R.string.review_send_back_hint;
        int inputHintRes = accept ? R.string.needs_bulk_note : R.string.needs_send_back_reason;

        LinearLayout body = Ui.column(host);
        body.setPadding(Ui.dp(host, 20), Ui.dp(host, 10), Ui.dp(host, 20), 0);
        body.addView(Ui.label(host, host.getString(hintTopRes),
                12.5f, ZhihuReviewCardView.zhihuMuted(host), false),
                Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        final List<CheckBox> boxes = addMemberBoxes(host, body, pending, true);
        EditText input = attachCommentInput(host, body, inputHintRes, 8);
        ScrollView scroller = new ScrollView(host);
        scroller.addView(body);

        showSubmitDialog(host, titleRes, titleRes, scroller, (dialog, pos) -> {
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
            setControlsEnabled(false, pos, input, boxes);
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
                bumpMutation(false);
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
            }, reEnableOnFail(host, pos, input, boxes));
        });
    }

    /** Posts the same comment to all checked members of an AutoGroup batch. */
    static void showAutoGroupBatchCommentDialog(SimpleFeedDetailActivity host) {
        final List<JSONObject> members = !host.loadedAutoGroupMembers.isEmpty()
                ? host.loadedAutoGroupMembers : host.initialAutoGroupMembersFallback();
        if (members.isEmpty()) return;

        LinearLayout body = Ui.column(host);
        body.setPadding(Ui.dp(host, 20), Ui.dp(host, 10), Ui.dp(host, 20), 0);
        body.addView(Ui.label(host, host.getString(R.string.simple_autogroup_batch_comment_hint),
                12.5f, ZhihuReviewCardView.zhihuMuted(host), false),
                Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
        final List<CheckBox> boxes = addMemberBoxes(host, body, members, true);
        EditText input = attachCommentInput(host, body, R.string.needs_comment_label, 8);
        ScrollView scroller = new ScrollView(host);
        scroller.addView(body);

        showSubmitDialog(host, R.string.simple_autogroup_batch_comment, R.string.needs_add_comment, scroller, (dialog, pos) -> {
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
            setControlsEnabled(false, pos, input, boxes);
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
                bumpMutation(true);
                host.seenMutationVersion = SimpleFeedDetailActivity.mutationVersion;
                host.toast(host.getString(R.string.simple_autogroup_commented_n, count));
                host.reload();
            }, reEnableOnFail(host, pos, input, boxes));
        });
    }

    private static void showSubmitDialog(
            SimpleFeedDetailActivity host, int titleRes, int positiveRes, View content,
            java.util.function.BiConsumer<AlertDialog, Button> onSubmit) {
        AlertDialog dialog = new ArkDialogs.Platform(host)
                .setTitle(titleRes)
                .setView(content)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(positiveRes, null)
                .create();
        dialog.setOnShowListener(d -> {
            Button pos = dialog.getButton(AlertDialog.BUTTON_POSITIVE);
            pos.setOnClickListener(v -> onSubmit.accept(dialog, pos));
        });
        dialog.show();
    }

    private static void setControlsEnabled(boolean enabled, Button pos, EditText input, List<CheckBox> boxes) {
        pos.setEnabled(enabled);
        input.setEnabled(enabled);
        if (boxes != null) for (CheckBox cb : boxes) cb.setEnabled(enabled);
    }

    private static Async.Failed reEnableOnFail(
            SimpleFeedDetailActivity host, Button pos, EditText input, List<CheckBox> boxes) {
        return err -> {
            setControlsEnabled(true, pos, input, boxes);
            host.toastError(err);
        };
    }

    /** Shows a 5-second floating Undo overlay above the sticky bar without adding inner classes. */
    static void showUndoBar(SimpleFeedDetailActivity host, String message,
                            String uid, String projectId, String prevStatus) {
        if (host.undoBar == null) {
            LinearLayout bar = Ui.row(host);
            bar.setGravity(Gravity.CENTER_VERTICAL);
            bar.setBackground(Ui.rounded(0xFF1E293B, 0xFF334155, host, 14));
            bar.setElevation(Ui.dp(host, 8));
            bar.setPadding(Ui.dp(host, 14), Ui.dp(host, 10), Ui.dp(host, 10), Ui.dp(host, 10));
            TextView msg = Ui.oneLine(Ui.mediumLabel(host, "", 13.5f, Color.WHITE));
            bar.addView(msg, Ui.lp(0, Ui.WRAP, 1f));
            TextView btn = Ui.oneLine(Ui.label(host, host.getString(R.string.undo_action),
                    13.5f, 0xFF93C5FD, true));
            btn.setPadding(Ui.dp(host, 12), Ui.dp(host, 6), Ui.dp(host, 12), Ui.dp(host, 6));
            btn.setBackground(Ui.rounded(0xFF28374E, 0, host, 999));
            bar.addView(btn, Ui.margins(host, Ui.WRAP, Ui.WRAP, 10, 0, 0, 0));
            FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                    Ui.MATCH, Ui.WRAP, Gravity.BOTTOM | Gravity.CENTER_HORIZONTAL);
            lp.setMargins(Ui.dp(host, 14), 0, Ui.dp(host, 14), Ui.dp(host, 12));
            host.stage.addView(bar, lp);
            host.undoBar = bar;
            host.undoHideTask = () -> bar.setVisibility(View.GONE);
        }
        LinearLayout bar = host.undoBar;
        TextView msg = (TextView) bar.getChildAt(0);
        TextView btn = (TextView) bar.getChildAt(1);
        Async.main().removeCallbacks(host.undoHideTask);
        msg.setText(message);
        btn.setEnabled(true);
        Ui.clickable(btn, v -> {
            btn.setEnabled(false);
            Async.main().removeCallbacks(host.undoHideTask);
            Async.run(host, Async.patchKv(host.api.forProject(projectId),
                    "/api/units/" + ArkClient.enc(uid), "status", prevStatus),
                    ok -> {
                        bar.setVisibility(View.GONE);
                        bumpMutation(true);
                        host.toast(host.getString(R.string.simple_action_undone));
                        host.reload();
                    }, Async.enableOnFail(btn, host));
        });
        bar.setVisibility(View.VISIBLE);
        bar.bringToFront();
        Async.main().postDelayed(host.undoHideTask, 5000L);
    }

    static Runnable detailDecisionOp(SimpleFeedDetailActivity a, String body, boolean abandon) {
        return abandon
                ? a.unitActionOp(R.string.needs_abandon, R.string.needs_accept_note, true, "sent_back", "abandoned", null, "")
                : a.unitActionOp(R.string.needs_kind_decision, R.string.needs_decide_answer, false, "decided", "done",
                        InlineReview.options(body == null ? "" : body), "");
    }

    static View detailAbandonCapsule(SimpleFeedDetailActivity a) {
        return zhihuCapsule(a, R.drawable.ic_zhihu_downvote, a.getString(R.string.needs_abandon),
                ZhihuReviewCardView.zhihuMuted(a), ZhihuReviewCardView.zhihuPillBg(a), false,
                detailDecisionOp(a, "", true));
    }

    static void addCardDecisionFooter(BaseActivity a, LinearLayout footer, View primaryActionPill, SimpleFeedModel.FeedItem item) {
        footer.addView(primaryActionPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        footer.addView(ZhihuReviewCardView.iconActionFlat(a, R.drawable.ic_zhihu_downvote,
                a.getString(R.string.needs_abandon), ZhihuReviewCardView.zhihuMuted(a),
                Async.start(a, SimpleFeedDetailActivity.intentWithAction(a, item, SimpleFeedDetailActivity.ACTION_ABANDON, false))),
                Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
    }

    static ReviewUi.Action reviewAbandonAction(NodeActivity a, String uid, EditText box, ReviewUi.Done after) {
        return new ReviewUi.Action(R.drawable.ic_web_undo, a.getString(R.string.needs_abandon), false, v -> {
            if (!a.commentReady()) return;
            ReviewUi.apply(a, uid, box.getText().toString().trim(), "sent_back", "abandoned",
                    a.getString(R.string.needs_abandon) + " " + uid, after);
        });
    }
}
