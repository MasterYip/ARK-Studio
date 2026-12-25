/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.view.Gravity;
import android.view.View;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.model.AssistantNoticesModel;
import com.masteryip.arkstudio.model.AutoApprovalModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.List;

/**
 * Compact UI helpers and action handlers for personal Assistant handled-item notices (T-0717):
 * badge/author formatting, in-place Mark-read/Unread toggle (stays in place until page switch or
 * refresh), and one-tap Undo via {@link AutoApprovalDialogs#showUndoDialog}.
 */
final class AssistantNoticesUi {
    private static final float READ_ALPHA = 0.62f;

    private AssistantNoticesUi() {}

    static String assistantName(Context c) {
        return AutoApprovalUi.isZh(c) ? "个人助手" : "Your Assistant";
    }

    static String badgeLabel(Context c, boolean unread) {
        boolean zh = AutoApprovalUi.isZh(c);
        return unread ? (zh ? "助手已处理 · 未读" : "Assistant · Unread")
                : (zh ? "助手已处理 · 已读" : "Assistant · Read");
    }

    static String previewTextFor(Context c, SimpleFeedModel.FeedItem item) {
        if (item == null) return "";
        if (!item.excerpt.isEmpty()) return item.excerpt;
        if (!item.bodyText.isEmpty()) return SimpleFeedModel.foldExcerpt(item.bodyText, 220);
        return AssistantNoticesModel.fallbackSummary(
                AssistantNoticesModel.noticeAction(item), item.reviewKind, AutoApprovalUi.isZh(c));
    }

    private static void styleBadge(Context c, TextView badge, boolean unread) {
        if (c == null || badge == null) return;
        badge.setText(badgeLabel(c, unread));
        badge.setTextColor(unread ? Ui.semUnread(c) : ZhihuReviewCardView.zhihuMuted(c));
        badge.setBackground(Ui.rounded(
                unread ? Ui.semUnreadBg(c) : ZhihuReviewCardView.zhihuPillBg(c), 0, c, 999));
    }

    private static String readLabel(boolean zh, boolean unread) {
        return unread ? (zh ? "已读" : "Mark read") : (zh ? "标为未读" : "Mark unread");
    }

    static void bindZhihuFooter(BaseActivity a, LinearLayout card, TextView badge,
            LinearLayout footer, SimpleFeedModel.FeedItem item, boolean canWrite) {
        if (a == null || card == null || footer == null || item == null) return;
        styleBadge(a, badge, item.unread);
        card.setAlpha(item.unread ? 1f : READ_ALPHA);
        String key = AssistantNoticesModel.noticeKey(item);
        String pid = AutoApprovalUi.effectivePid(a.session, item.projectId);
        Op st = new Op(Op.TOGGLE_READ, a, card, badge, pid, item.unitUid, key, item, null, item.unread, null);
        card.setTag(R.id.tag_assistant_notice_state, st);
        addPills(a, footer, st, canWrite, false);
    }

    static void syncLiveCard(Context c, View cardRoot, TextView kindBadge, SimpleFeedModel.FeedItem item) {
        if (c == null || item == null || !AssistantNoticesModel.isByAssistant(item)) return;
        styleBadge(c, kindBadge, item.unread);
        if (cardRoot == null) return;
        cardRoot.setAlpha(item.unread ? 1f : READ_ALPHA);
        Object tag = cardRoot.getTag(R.id.tag_assistant_notice_state);
        if (tag instanceof Op) {
            Op st = (Op) tag;
            st.unread = item.unread;
            st.styleReadPill();
        }
    }

    static void bindCompactCard(BaseActivity a, LinearLayout card, LinearLayout box, SimpleFeedModel.FeedItem item) {
        if (a == null || card == null || box == null || !AssistantNoticesModel.isByAssistant(item)) return;
        card.setAlpha(item.unread ? 1f : READ_ALPHA);
        boolean canWrite = a.session != null && !a.session.isReadOnly();
        String key = AssistantNoticesModel.noticeKey(item);
        String pid = AutoApprovalUi.effectivePid(a.session, item.projectId);
        Op st = new Op(Op.TOGGLE_READ, a, card, null, pid, item.unitUid, key, item, null, item.unread, null);
        card.setTag(R.id.tag_assistant_notice_state, st);
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        addPills(a, row, st, canWrite, true);
        if (row.getChildCount() > 0) box.addView(row, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
    }

    static void renderProNoticeCard(BaseActivity a, LinearLayout card, LinearLayout titleRow,
            JSONObject item, Runnable refresh) {
        boolean zh = AutoApprovalUi.isZh(a), unread = item.optBoolean("new", false);
        boolean canWrite = a.session != null && !a.session.isReadOnly();
        String uid = ReviewUi.str(item, "uid"), key = AssistantNoticesModel.noticeKey(item);
        String pid = a.session == null ? "" : a.session.projectId;
        TextView chip = Ui.chip(a, badgeLabel(a, unread),
                unread ? Ui.semUnread(a) : Ui.muted(a), unread ? Ui.semUnreadBg(a) : Ui.codeBg(a));
        titleRow.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        card.setAlpha(unread ? 1f : READ_ALPHA);
        String body = ReviewUi.str(item, "body");
        if (body.isEmpty()) body = AssistantNoticesModel.fallbackSummary(
                AssistantNoticesModel.noticeAction(item), ReviewUi.str(item, "review_kind"), zh);
        TextView preview = Ui.small(a, assistantName(a) + " · " + body);
        preview.setMaxLines(3);
        preview.setEllipsize(android.text.TextUtils.TruncateAt.END);
        card.addView(preview);
        Op openOp = new Op(Op.OPEN_UNIT, a, card, chip, pid, uid, key, null, item, unread, refresh);
        if (!uid.isEmpty()) Ui.clickable(card, openOp);
        List<ReviewUi.Action> actions = new ArrayList<>();
        if (canWrite && !key.isEmpty()) {
            actions.add(new ReviewUi.Action(R.drawable.ic_pulse_check, readLabel(zh, unread), unread,
                    new Op(Op.TOGGLE_READ_PRO, a, card, chip, pid, uid, key, null, item, unread, refresh)));
        }
        if (canWrite && !uid.isEmpty()) {
            actions.add(new ReviewUi.Action(R.drawable.ic_zhihu_downvote,
                    AutoApprovalModel.tr(zh, "撤回", "Undo"), false,
                    new Op(Op.UNDO_LOOKUP, a, card, chip, pid, uid, key, null, item, unread, refresh)));
        }
        if (!uid.isEmpty()) actions.add(new ReviewUi.Action(R.drawable.ic_web_overview, a.getString(R.string.open), false, openOp));
        if (!actions.isEmpty()) card.addView(ReviewUi.actionBar(a, actions));
    }

    static void attachGlobalBoardActions(BaseActivity a, LinearLayout row, JSONObject project,
            JSONObject item, Runnable refresh) {
        if (a == null || row == null || !AssistantNoticesModel.isByAssistant(item)) return;
        boolean unread = item.optBoolean("new", false);
        row.setAlpha(unread ? 1f : READ_ALPHA);
        if (a.session == null || a.session.isReadOnly()) return;
        String pid = project == null ? "" : project.optString("id", "").trim();
        Op st = new Op(Op.TOGGLE_READ_PRO, a, row, null, pid, item.optString("uid", "").trim(),
                AssistantNoticesModel.noticeKey(item), null, item, unread, refresh);
        LinearLayout bar = Ui.row(a);
        bar.setGravity(Gravity.CENTER_VERTICAL);
        addPills(a, bar, st, true, true);
        if (bar.getChildCount() > 0) row.addView(bar, Ui.margins(a, Ui.MATCH, Ui.WRAP, unread ? 13 : 0, 5, 0, 0));
    }

    static void showContextMenu(BaseActivity a, SimpleFeedModel.FeedItem item, Runnable onOpen, Runnable onChanged) {
        if (a == null || item == null) return;
        boolean zh = AutoApprovalUi.isZh(a), canWrite = a.session != null && !a.session.isReadOnly();
        boolean unread = FeedReadStateResolver.resolveEffectiveUnread(a.session, item);
        String pid = AutoApprovalUi.effectivePid(a.session, item.projectId);
        String key = AssistantNoticesModel.noticeKey(item);
        ActionSheet.Builder sheet = ActionSheet.with(a)
                .pill(badgeLabel(a, unread), unread ? Ui.semUnread(a) : ZhihuReviewCardView.zhihuMuted(a),
                        unread ? Ui.semUnreadBg(a) : ZhihuReviewCardView.zhihuPillBg(a), false)
                .title(item.title)
                .subtitle(assistantName(a) + (item.projectName.isEmpty() ? "" : " · " + item.projectName));
        if (onOpen != null) sheet.add(ActionSheet.Item.of("open", a.getString(R.string.ni_details), R.drawable.ic_web_overview, 1, onOpen));
        if (canWrite && !key.isEmpty()) {
            sheet.add(ActionSheet.Item.of("toggle_read", readLabel(zh, unread), R.drawable.ic_pulse_check, 1,
                    new RunOp(new Op(Op.TOGGLE_READ, a, null, null, pid, item.unitUid, key, item, null, unread, onChanged))));
        }
        if (canWrite && !item.unitUid.isEmpty()) {
            sheet.add(ActionSheet.Item.of("undo", AutoApprovalModel.tr(zh, "撤回自动处理", "Undo auto-action"), R.drawable.ic_zhihu_downvote, 1,
                    new RunOp(new Op(Op.UNDO_LOOKUP, a, null, null, pid, item.unitUid, key, item, null, unread, onChanged))));
        }
        if (!item.unitUid.isEmpty()) {
            sheet.add(ActionSheet.Item.of("copy", a.getString(R.string.cm_copy_id), R.drawable.ic_web_copy, 2,
                    new RunOp(new Op(Op.COPY_UID, a, null, null, pid, item.unitUid, key, item, null, unread, onChanged))));
        }
        sheet.show();
    }

    private static void addPills(BaseActivity a, LinearLayout host, Op readOp, boolean canWrite, boolean compact) {
        if (!canWrite) return;
        boolean zh = AutoApprovalUi.isZh(a);
        if (!readOp.key.isEmpty()) {
            LinearLayout rp = makePill(a, compact ? 0 : R.drawable.ic_pulse_check, readLabel(zh, readOp.unread),
                    readOp.unread ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuMuted(a),
                    readOp.unread ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a), compact);
            readOp.readPill = rp;
            rp.setOnClickListener(readOp);
            host.addView(rp, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, compact ? 6 : 8, 0));
        }
        if (!readOp.uid.isEmpty()) {
            LinearLayout up = makePill(a, compact ? 0 : R.drawable.ic_zhihu_downvote,
                    AutoApprovalModel.tr(zh, "撤回", "Undo"), Ui.warn(a), Ui.warnSoft(a), compact);
            up.setOnClickListener(new Op(Op.UNDO_LOOKUP, a, readOp.card, readOp.badge,
                    readOp.pid, readOp.uid, readOp.key, readOp.feedItem, readOp.rawItem, readOp.unread, readOp.onChanged));
            host.addView(up, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, compact ? 0 : 10, 0));
        }
    }

    private static LinearLayout makePill(Context c, int iconRes, String label, int fg, int bg, boolean compact) {
        LinearLayout row = Ui.row(c);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackground(Ui.rounded(bg, 0, c, 999));
        row.setPadding(Ui.dp(c, compact ? 8 : 10), Ui.dp(c, compact ? 3 : 4.5f),
                Ui.dp(c, compact ? 8 : 11), Ui.dp(c, compact ? 3 : 4.5f));
        if (iconRes != 0) {
            ImageView iv = new ImageView(c);
            iv.setImageResource(iconRes);
            iv.setColorFilter(fg);
            row.addView(iv, Ui.margins(c, Ui.dp(c, 14), Ui.dp(c, 14), 0, 0, 4, 0));
        }
        row.addView(Ui.oneLine(Ui.label(c, label, compact ? 11f : 12.5f, fg, true)), Ui.lp(Ui.WRAP, Ui.WRAP));
        return row;
    }

    private static final class RunOp implements Runnable {
        final Op op;
        RunOp(Op op) { this.op = op; }
        @Override public void run() { op.fire(); }
    }

    private static final class Op implements View.OnClickListener,
            Async.Work<Object>, Async.Done<Object>, Async.Failed {
        static final int TOGGLE_READ = 1, UNDO_LOOKUP = 2, POST_SEEN = 3,
                TOGGLE_READ_PRO = 4, OPEN_UNIT = 5, COPY_UID = 6, AFTER_UNDO = 7;
        final int kind;
        final BaseActivity a;
        final View card;
        final TextView badge;
        final String pid, uid, key;
        final SimpleFeedModel.FeedItem feedItem;
        final JSONObject rawItem;
        final Runnable onChanged;
        LinearLayout readPill;
        boolean unread, markReadArg;

        Op(int kind, BaseActivity a, View card, TextView badge, String pid, String uid, String key,
           SimpleFeedModel.FeedItem feedItem, JSONObject rawItem, boolean unread, Runnable onChanged) {
            this.kind = kind; this.a = a; this.card = card; this.badge = badge;
            this.pid = pid == null ? "" : pid; this.uid = uid == null ? "" : uid;
            this.key = key == null ? "" : key; this.feedItem = feedItem;
            this.rawItem = rawItem; this.unread = unread; this.onChanged = onChanged;
        }

        void styleReadPill() {
            if (readPill == null) return;
            int fg = unread ? ZhihuReviewCardView.zhihuBlue(a) : ZhihuReviewCardView.zhihuMuted(a);
            int bg = unread ? ZhihuReviewCardView.zhihuBlueSoft(a) : ZhihuReviewCardView.zhihuPillBg(a);
            readPill.setBackground(Ui.rounded(bg, 0, a, 999));
            for (int i = 0; i < readPill.getChildCount(); i++) {
                View ch = readPill.getChildAt(i);
                if (ch instanceof TextView) {
                    ((TextView) ch).setText(readLabel(AutoApprovalUi.isZh(a), unread));
                    ((TextView) ch).setTextColor(fg);
                } else if (ch instanceof ImageView) {
                    ((ImageView) ch).setColorFilter(fg);
                }
            }
        }

        @Override public void onClick(View v) { fire(); }

        void fire() {
            if (a == null) return;
            if (kind == COPY_UID) {
                ActionSheet.copyToClipboard(a, "UID", uid);
                a.toast(a.getString(R.string.media_copied_ref, uid));
            } else if (kind == OPEN_UNIT) {
                ReviewUi.openUnit(a, uid, rawItem == null ? "" : rawItem.optString("type", ""));
            } else if (kind == AFTER_UNDO) {
                AssistantNoticesModel.noteRead(pid, key, false);
                if (onChanged != null) onChanged.run(); else a.reload();
            } else if (kind == TOGGLE_READ || kind == TOGGLE_READ_PRO) {
                boolean markRead = unread;
                AssistantNoticesModel.noteRead(pid, key, markRead);
                unread = !markRead;
                if (rawItem != null) { try { rawItem.put("new", unread); } catch (Exception ignored) {} }
                if (a.session != null) {
                    if (markRead && feedItem != null) SimpleFeedCache.markFeedItemRead(a.session, feedItem);
                    else SimpleFeedCache.setFeedItemUnread(a.session, pid, key, "", unread);
                }
                if (card != null) {
                    if (feedItem != null && badge != null) card.setBackground(ZhihuReviewCardView.cardBackground(a, unread));
                    styleBadge(a, badge, unread);
                    card.setAlpha(unread ? 1f : READ_ALPHA);
                }
                styleReadPill();
                if (kind == TOGGLE_READ) {
                    if (a instanceof ShellActivity) ((ShellActivity) a).syncHomeBadgesInPlace();
                    else a.applyBadges();
                }
                Op post = new Op(POST_SEEN, a, card, badge, pid, uid, key, feedItem, rawItem, unread, onChanged);
                post.markReadArg = markRead;
                Async.run(a, post, post, post);
            } else if (kind == UNDO_LOOKUP) {
                Async.run(a, this, this, this);
            }
        }

        @Override public Object run() throws Exception {
            ArkClient scoped = !pid.isEmpty() ? a.api.forProject(pid) : a.api;
            if (kind == POST_SEEN) {
                return scoped.post("/api/needs/seen",
                        new JSONObject().put(markReadArg ? "items" : "unseen", new JSONArray().put(key)));
            }
            return AssistantNoticesModel.findUndoRecord(
                    AutoApprovalModel.parseRecords(scoped.getFresh("/api/auto-approval/records?limit=80")), uid);
        }

        @Override public void ok(Object val) {
            if (kind == POST_SEEN) {
                BadgeStore.get().invalidate();
                if (onChanged != null && feedItem == null) onChanged.run();
                return;
            }
            if (!(val instanceof AutoApprovalModel.Record)) {
                a.toast(AutoApprovalModel.tr(AutoApprovalUi.isZh(a),
                        "这条自动处理已不能撤回。", "This automatic action can no longer be undone."));
                return;
            }
            AutoApprovalDialogs.showUndoDialog(a, pid, (AutoApprovalModel.Record) val,
                    new RunOp(new Op(AFTER_UNDO, a, card, badge, pid, uid, key, feedItem, rawItem, unread, onChanged)));
        }

        @Override public void error(ApiException err) {
            if (kind != POST_SEEN) a.toastError(err);
        }
    }
}
