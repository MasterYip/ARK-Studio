/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.ColorDrawable;
import android.graphics.drawable.Drawable;
import android.graphics.drawable.GradientDrawable;
import android.graphics.drawable.LayerDrawable;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.List;

/**
 * Authentic Zhihu Mobile App-style content card and design tokens for Simple Mode (T-0273).
 *
 * <p>Full-width edge-to-edge pure white (or dark surface) card separated by 8dp {@code #F6F6F6}
 * feed bands, 17sp bold headline, 20dp circular author monogram + project row, strictly 3-line
 * folded prose excerpt with Zhihu Blue {@code … 阅读全文} cue, classic right 104×72dp rounded
 * thumbnail (or 3-slot multi-media strip for 2+ images/videos) opening {@link MediaActivity}
 * directly on tap, and muted metadata footer.
 */
public final class ZhihuReviewCardView {
    private static final int[] AVATAR_PALETTE = {
            0xFF2563EB, 0xFF059669, 0xFFD97706, 0xFF7C3AED, 0xFF0891B2, 0xFFDB2777
    };

    private ZhihuReviewCardView() {}

    // ------------------------------------------- Theme-aware Zhihu UI tokens

    public static int zhihuCanvas(Context c) {
        return Ui.isDark(c) ? Ui.bg(c) : 0xFFF6F7F9;
    }

    static int zhihuHairline(Context c) {
        return Ui.isDark(c) ? ColorUtils.setAlphaComponent(0xFFFFFFFF, 18) : 0xFFECEFF4;
    }

    public static int zhihuSurface(Context c) {
        return Ui.isDark(c) ? Ui.cardColor(c) : 0xFFFFFFFF;
    }

    public static int zhihuChrome(Context c) {
        return Ui.isDark(c) ? Ui.color(c, R.color.ark_bar) : 0xFFFFFFFF;
    }

    static int zhihuNestedReplyBg(Context c) {
        return Ui.isDark(c) ? Ui.codeBg(c) : 0xFFF5F7FA;
    }

    static int zhihuBlue(Context c) {
        return Ui.isDark(c) ? Ui.color(c, R.color.ark_link) : Ui.color(c, R.color.ark_blue);
    }

    /** Primary solid button fill aligned with the ARK prism logo (#2563EB light / #1D4ED8 dark). */
    static int zhihuBrandBlue(Context c) {
        return Ui.primaryBtn(c);
    }

    static int zhihuBrandBlue() {
        return 0xFF2563EB;
    }

    static int zhihuBlueSoft(Context c) {
        return Ui.isDark(c) ? Ui.accentSoft(c) : 0xFFE5F1FF;
    }

    static int zhihuCalloutBg(Context c) {
        return Ui.isDark(c) ? ColorUtils.setAlphaComponent(Ui.accent(c), 34) : 0xFFF0F6FF;
    }

    public static int zhihuTitle(Context c) {
        return Ui.isDark(c) ? Ui.text(c) : 0xFF1A1D24;
    }

    static int zhihuBody(Context c) {
        return Ui.isDark(c) ? ColorUtils.blendARGB(Ui.text(c), Ui.muted(c), 0.22f) : 0xFF3E4552;
    }

    public static int zhihuMuted(Context c) {
        return Ui.isDark(c) ? Ui.muted(c) : 0xFF7B8598;
    }

    public static int zhihuPillBg(Context c) {
        return Ui.isDark(c) ? Ui.codeBg(c) : 0xFFF0F2F6;
    }

    /**
     * Unified card/row background shared by Home feed cards, Hot-list rows, and Message category
     * rows (T-0407 / D-0205), driven strictly by ARK's Unified Semantic Color System
     * ({@link Ui#semUnread(Context)} & {@link Ui#semUnreadBg(Context)}, honoring {@link ArkTheme}
     * personal palette overrides): unread rows show a subtle semantic unread tint + crisp 3dp left
     * vertical accent stripe without needing a redundant "Unread" tag pill; read rows use flat
     * {@link #zhihuSurface(Context)}.
     */
    public static Drawable cardBackground(Context c, boolean unread) {
        int surface = zhihuSurface(c);
        if (!unread) {
            return new ColorDrawable(surface);
        }
        int unreadAccent = Ui.semUnread(c);
        int unreadBgToken = Ui.semUnreadBg(c);
        int tinted = Ui.isDark(c)
                ? ColorUtils.blendARGB(surface, unreadBgToken, 0.45f)
                : unreadBgToken;
        LayerDrawable layer = new LayerDrawable(new Drawable[]{
                new ColorDrawable(tinted),
                new ColorDrawable(unreadAccent)
        });
        layer.setLayerWidth(1, Ui.dp(c, 3));
        layer.setLayerGravity(1, Gravity.START | Gravity.FILL_VERTICAL);
        return layer;
    }

    /**
     * In-place live-sync view handle attached via {@link View#setTag(Object)} so background auto-sync
     * updates unread markers, status badges, comment counts, and round/time labels immediately
     * without reordering cards or disturbing scroll position.
     */
    static final class LiveStateHandle {
        final View cardRoot;
        final View unreadDot;
        final TextView unreadPill;
        final View freshBadge;
        final TextView kindBadge;
        final TextView commentLabel;
        final TextView footerMeta;
        final TextView heatView;
        final boolean isHotCommentPill;
        SimpleFeedModel.FeedItem currentItem;
        LiveStateHandle(
                View cardRoot,
                View unreadDot,
                TextView unreadPill,
                View freshBadge,
                TextView kindBadge,
                TextView commentLabel,
                TextView footerMeta,
                TextView heatView,
                boolean isHotCommentPill) {
            this.cardRoot = cardRoot;
            this.unreadDot = unreadDot;
            this.unreadPill = unreadPill;
            this.freshBadge = freshBadge;
            this.kindBadge = kindBadge;
            this.commentLabel = commentLabel;
            this.footerMeta = footerMeta;
            this.heatView = heatView;
            this.isHotCommentPill = isHotCommentPill;
        }
        LiveStateHandle withItem(SimpleFeedModel.FeedItem item) { this.currentItem = item; return this; }
        void updateInPlace(Context c, SimpleFeedModel.FeedItem item, long nowMs) {
            if (c == null || item == null) return; this.currentItem = item;
            int unreadVis = item.unread ? View.VISIBLE : View.GONE;
            if (cardRoot != null) cardRoot.setBackground(cardBackground(c, item.unread));
            if (unreadDot != null) unreadDot.setVisibility(unreadVis);
            if (unreadPill != null) unreadPill.setVisibility(unreadVis);
            if (freshBadge != null) {
                freshBadge.setVisibility(item.unread && item.isFresh(nowMs) ? View.VISIBLE : View.GONE);
            }
            if (kindBadge != null) {
                kindBadge.setText(kindLabel(c, item));
                kindBadge.setTextColor(kindColor(c, item.kind));
                kindBadge.setBackground(Ui.rounded(kindSoft(c, item.kind), 0, c, 999));
            }
            AssistantNoticesUi.syncLiveCard(c, cardRoot, kindBadge, item);
            if (commentLabel != null) {
                if (isHotCommentPill) {
                    if (item.commentCount > 0) {
                        commentLabel.setText(c.getString(R.string.simple_hot_comments, item.commentCount));
                        commentLabel.setVisibility(View.VISIBLE);
                    } else {
                        commentLabel.setVisibility(View.GONE);
                    }
                } else {
                    commentLabel.setText(item.commentCount > 0
                            ? c.getString(R.string.simple_action_comment, item.commentCount)
                            : c.getString(R.string.notify_tag_reply));
                }
            }
            if (footerMeta != null) {
                footerMeta.setText(formatFooterMeta(c, item));
            }
            if (heatView != null) {
                heatView.setText(c.getString(R.string.simple_hot_heat, SimpleFeedModel.hotHeatValue(item, nowMs)));
            }
        }

        void markHandled(Context c) {
            if (c == null) return;
            if (cardRoot != null) cardRoot.setBackground(cardBackground(c, false));
            if (unreadDot != null) unreadDot.setVisibility(View.GONE);
            if (unreadPill != null) unreadPill.setVisibility(View.GONE);
            if (freshBadge != null) freshBadge.setVisibility(View.GONE);
            if (kindBadge != null) {
                kindBadge.setText(c.getString(R.string.simple_card_status_handled));
                kindBadge.setTextColor(zhihuMuted(c));
                kindBadge.setBackground(Ui.rounded(zhihuPillBg(c), 0, c, 999));
            }
        }
    }

    static LiveStateHandle liveHandleOf(View card) {
        if (card == null) return null;
        Object tag = card.getTag();
        return tag instanceof LiveStateHandle ? (LiveStateHandle) tag : null;
    }

    private static String formatFooterMeta(Context c, SimpleFeedModel.FeedItem item) {
        String ago = Fmt.ago(c, item.updatedAt);
        if (!ago.isEmpty()) return ago;
        StringBuilder metaParts = new StringBuilder();
        if (item.round > 0) {
            metaParts.append(c.getString(R.string.review_round, item.round));
        }
        if (metaParts.length() == 0 && !item.uid.isEmpty()) {
            metaParts.append(item.uid);
        }
        return metaParts.toString();
    }

    // --------------------------------------------------- Card renderer

    static View create(BaseActivity a, SimpleFeedModel.FeedItem item, Runnable onClick) {
        return create(a, item, false, System.currentTimeMillis(), onClick);
    }

    static View create(
            BaseActivity a,
            SimpleFeedModel.FeedItem item,
            boolean showRecommendBadges,
            long nowMs,
            Runnable onClick) {
        LinearLayout card = Ui.column(a);
        card.setBackground(cardBackground(a, item.unread));
        boolean dark = Ui.isDark(a);
        card.setPadding(Ui.dp(a, 16), Ui.dp(a, dark ? 14 : 15), Ui.dp(a, 16), Ui.dp(a, dark ? 13 : 14));
        card.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, dark ? 6 : 0));

        // Row 1: 16.5sp Bold title + inline status badge (unread state is highlighted on the card itself, no redundant unread tag)
        LinearLayout titleRow = Ui.row(a);
        titleRow.setGravity(Gravity.TOP);

        TextView title = Ui.label(a, item.title, 16.5f, zhihuTitle(a), true);
        title.setMaxLines(2);
        title.setEllipsize(TextUtils.TruncateAt.END);
        title.setLineSpacing(Ui.dp(a, 2.5f), 1f);
        titleRow.addView(title, Ui.lp(0, Ui.WRAP, 1));

        TextView badge = kindChip(a, item);
        titleRow.addView(badge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 2, 0, 0));
        card.addView(titleRow, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Row 2 (8dp below title): clickable AI author avatar+name -> agent dialog, + · projectName + smart 推荐 pills
        LinearLayout authorRow = Ui.row(a);
        authorRow.setGravity(Gravity.CENTER_VERTICAL);
        boolean byAssistant = com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item);
        String sourceName = byAssistant ? AssistantNoticesUi.assistantName(a) : (!item.authorLabel.isEmpty() ? item.authorLabel : item.projectName);
        if (sourceName.isEmpty()) sourceName = "ARK";

        LinearLayout authorTap = Ui.row(a);
        authorTap.setGravity(Gravity.CENTER_VERTICAL);
        authorTap.setPadding(0, Ui.dp(a, 2), Ui.dp(a, 4), Ui.dp(a, 2));
        authorTap.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 6));
        authorTap.addView(AvatarViews.create(a, sourceName, item.rawAuthor, item.authorIsAgent, 20),
                Ui.margins(a, Ui.dp(a, 20), Ui.dp(a, 20), 0, 0, 7, 0));
        TextView authorView = Ui.oneLine(Ui.mediumLabel(a, sourceName, 13f,
                item.authorIsAgent ? zhihuBlue(a) : zhihuTitle(a)));
        authorTap.addView(authorView, Ui.lp(Ui.WRAP, Ui.WRAP));
        if (item.authorIsAgent) {
            authorTap.addView(AvatarViews.aiBadge(a), Ui.margins(a, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
        }
        authorTap.setContentDescription(a.getString(R.string.simple_open_author_dialog, sourceName));
        Ui.clickable(authorTap, v -> SimpleFeedPage.openAuthorDialog(a, item));
        authorRow.addView(authorTap, Ui.lp(Ui.WRAP, Ui.WRAP));
        TextView linePill = FeedLinePill.card(a, item.branches, onClick); // T-0583: research line before · project
        if (linePill != null) authorRow.addView(linePill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 2, 0));

        StringBuilder authorSuffix = new StringBuilder();
        if (!item.projectName.isEmpty() && !item.projectName.equals(sourceName)) {
            authorSuffix.append("  ·  ").append(item.projectName);
        } else if (!item.uid.isEmpty()) {
            authorSuffix.append("  ·  ").append(item.uid);
        }
        if (item.round > 0) {
            authorSuffix.append("  ·  ").append(a.getString(R.string.review_round, item.round));
        }
        if (authorSuffix.length() > 0) {
            TextView projView = Ui.oneLine(Ui.label(a, authorSuffix.toString(), 12.5f, zhihuMuted(a), false));
            authorRow.addView(projView, Ui.lp(0, Ui.WRAP, 1));
        } else {
            authorRow.addView(new View(a), Ui.lp(0, 1, 1));
        }

        View freshBadgeView = null;
        if (showRecommendBadges) {
            if (item.isCriticalImportance()) {
                String impText = SimpleFeedModel.IMPORTANCE_P0.equals(item.importance)
                        ? SimpleFeedModel.IMPORTANCE_P0
                        : a.getString(R.string.simple_badge_important);
                authorRow.addView(compactPill(a, impText, Ui.semError(a), Ui.semErrorBg(a)),
                        Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
            } else if (item.isHighImportance()) {
                String impText = SimpleFeedModel.IMPORTANCE_P1.equals(item.importance)
                        ? SimpleFeedModel.IMPORTANCE_P1
                        : a.getString(R.string.simple_badge_important);
                authorRow.addView(compactPill(a, impText, Ui.semWarn(a), Ui.semWarnBg(a)),
                        Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
            }
            freshBadgeView = compactPill(a, a.getString(R.string.simple_badge_new),
                    Ui.semUnread(a), Ui.semUnreadBg(a));
            freshBadgeView.setVisibility(item.unread && item.isFresh(nowMs) ? View.VISIBLE : View.GONE);
            authorRow.addView(freshBadgeView, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        }
        card.addView(authorRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

        // Optional compact AutoGroup member strip so grouped submissions are immediately glanceable
        if (item.isAutoGroup() && !item.groupMemberUids.isEmpty()) {
            View strip = buildAutoGroupMembersStrip(a, item);
            if (strip != null) {
                card.addView(strip, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));
            }
        }

        // Row 3 (8dp below author): Strictly 3-line folded prose (15sp, #444444, +4dp spacing)
        // + Zhihu Blue "… 阅读全文"
        // Media rule: 1 item -> classic right 104×72dp thumb; 2+ items -> 3-slot 86dp strip below excerpt.
        String previewText = byAssistant ? AssistantNoticesUi.previewTextFor(a, item) : item.excerpt;
        if (previewText.isEmpty() && !item.reviewNote.isEmpty()) {
            previewText = SimpleFeedModel.foldExcerpt(item.reviewNote, 200);
        }
        int mediaCount = item.mediaCount();
        boolean singleRightThumb = mediaCount == 1;
        boolean multiStrip = mediaCount >= 2;
        if (!previewText.isEmpty() || singleRightThumb) {
            LinearLayout bodyRow = Ui.row(a);
            bodyRow.setGravity(Gravity.TOP);

            LinearLayout textCol = Ui.column(a);
            if (!previewText.isEmpty()) {
                TextView excerptView = Ui.label(a, previewText, 14.5f, zhihuBody(a), false);
                excerptView.setMaxLines(3);
                excerptView.setEllipsize(TextUtils.TruncateAt.END);
                excerptView.setLineSpacing(Ui.dp(a, 2.5f), 1f);
                textCol.addView(excerptView, Ui.lp(Ui.MATCH, Ui.WRAP));
            }
            TextView readMore = Ui.mediumLabel(a, a.getString(R.string.simple_read_more),
                    13f, zhihuBlue(a));
            readMore.setPadding(0, Ui.dp(a, 4), 0, 0);
            textCol.addView(readMore, Ui.lp(Ui.WRAP, Ui.WRAP));

            bodyRow.addView(textCol, Ui.lp(0, Ui.WRAP, 1));

            if (singleRightThumb) {
                View thumb = buildMediaTile(a, item, 0, 0, true);
                bodyRow.addView(thumb, Ui.margins(a, Ui.dp(a, 104), Ui.dp(a, 72), 12, 2, 0, 0));
            }
            card.addView(bodyRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));
        }

        if (multiStrip) {
            card.addView(buildMultiMediaStrip(a, item),
                    Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 0));
        }

        // Row 4 (9dp below body): Authentic Zhihu-style Needs-You action strip (批准/验收/退回/拍板/回复/评论) + muted time
        LinearLayout footer = Ui.row(a);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        boolean canWrite = a.session != null && !a.session.isReadOnly();
        boolean isApproval = SimpleFeedModel.KIND_APPROVAL.equals(item.kind);
        boolean isAccept = SimpleFeedModel.KIND_ACCEPTANCE.equals(item.kind) || SimpleFeedModel.KIND_DELIVERY.equals(item.kind);
        boolean isDecision = SimpleFeedModel.KIND_DECISION.equals(item.kind), isQuestion = SimpleFeedModel.KIND_QUESTION.equals(item.kind);

        View primaryActionPill = null;
        String primaryActionName = "";
        if (byAssistant) AssistantNoticesUi.bindZhihuFooter(a, card, badge, footer, item, canWrite);
        else if (canWrite && !item.isSession() && (isApproval || isAccept)) {
            int primaryLabelRes = item.isAutoGroup()
                    ? (isApproval ? R.string.simple_action_approve_all : R.string.review_accept_all)
                    : (isApproval ? R.string.needs_approve : R.string.simple_action_accept);
            primaryActionPill = iconActionPill(a, R.drawable.ic_zhihu_upvote,
                    a.getString(primaryLabelRes),
                    zhihuBlue(a), zhihuBlueSoft(a), true,
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(
                            a, item, isApproval ? SimpleFeedDetailActivity.ACTION_APPROVE
                                    : SimpleFeedDetailActivity.ACTION_ACCEPT, false)));
            primaryActionName = "accept";
            footer.addView(primaryActionPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
            footer.addView(iconActionFlat(a, R.drawable.ic_zhihu_downvote,
                    a.getString(R.string.simple_action_send_back_short),
                    zhihuMuted(a),
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(
                            a, item, SimpleFeedDetailActivity.ACTION_SEND_BACK, false))),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
        } else if (canWrite && !item.isSession() && isDecision) {
            primaryActionPill = iconActionPill(a, R.drawable.ic_zhihu_upvote,
                    a.getString(R.string.simple_action_decide_short),
                    zhihuBlue(a), zhihuBlueSoft(a), true,
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(
                            a, item, SimpleFeedDetailActivity.ACTION_DECIDE, false)));
            primaryActionName = "decide";
            SimpleDetailReviewActions.addCardDecisionFooter(a, footer, primaryActionPill, item);
        } else if (canWrite && !item.isSession() && isQuestion) {
            footer.addView(iconActionPill(a, R.drawable.ic_zhihu_reply,
                    a.getString(R.string.notify_tag_reply),
                    zhihuBlue(a), zhihuBlueSoft(a), true,
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(
                            a, item, SimpleFeedDetailActivity.ACTION_REPLY, true))),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
        } else if (item.isSession()) {
            footer.addView(iconActionPill(a, R.drawable.ic_zhihu_comment,
                    a.getString(R.string.simple_author_chat_pill),
                    zhihuBlue(a), zhihuBlueSoft(a), true,
                    () -> SimpleFeedPage.openAuthorDialog(a, item)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 10, 0));
        }

        TextView commentCountLabel = null;
        if (!item.isSession()) {
            String commentPillText = item.commentCount > 0
                    ? a.getString(R.string.simple_action_comment, item.commentCount)
                    : a.getString(R.string.notify_tag_reply);
            LinearLayout commentBtn = (LinearLayout) iconActionFlat(a, R.drawable.ic_zhihu_comment,
                    commentPillText, zhihuMuted(a),
                    com.masteryip.arkstudio.ui.Async.start(a, SimpleFeedDetailActivity.intentWithAction(a, item, "", true)));
            if (commentBtn.getChildCount() > 0 && commentBtn.getChildAt(commentBtn.getChildCount() - 1) instanceof TextView) {
                commentCountLabel = (TextView) commentBtn.getChildAt(commentBtn.getChildCount() - 1);
            }
            footer.addView(commentBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));

            if (!item.unitUid.isEmpty()) {
                footer.addView(markerStarButton(a, item.projectId, item.unitUid, item.rawItem),
                        Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            }
        }

        footer.addView(new View(a), Ui.lp(0, 1, 1));
        TextView footerMeta = Ui.oneLine(Ui.label(a, formatFooterMeta(a, item), 11.5f, zhihuMuted(a), false));
        footerMeta.setGravity(Gravity.END);
        footer.addView(footerMeta, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        card.addView(footer, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 9, 0, 0));
        AutoApprovalUi.attachFeedCard(a, card, footer, authorRow, item, onClick,
                primaryActionPill, primaryActionName);

        card.setTag(new LiveStateHandle(
                card, null, null, freshBadgeView, badge, commentCountLabel, footerMeta, null, false).withItem(item));
        Ui.clickable(card, com.masteryip.arkstudio.ui.Async.click(onClick));
        NodeMenu.attachFeedItem(a, card, item, onClick, null);
        return card;
    }

    /**
     * Star/favorite-shaped ARK Node Marker button rendered on Home cards and detail action bars.
     * Displays outline star when unmarked and colored filled star (+ count if 2+) when marked.
     */
    static View markerStarButton(BaseActivity a, String projectId, String unitUid, org.json.JSONObject rawUnit) {
        return markerStarButton(a, projectId, unitUid, rawUnit, 16, 12f);
    }

    static View markerStarButton(BaseActivity a, String projectId, String unitUid,
                                 org.json.JSONObject rawUnit, int iconDp, float textSp) {
        LinearLayout btn = Ui.row(a);
        btn.setGravity(Gravity.CENTER_VERTICAL);
        btn.setPadding(Ui.dp(a, 4), Ui.dp(a, 5), Ui.dp(a, 5), Ui.dp(a, 5));
        btn.setContentDescription(a.getString(R.string.simple_action_mark));

        ImageView starIv = new ImageView(a);
        starIv.setScaleType(ImageView.ScaleType.FIT_CENTER);
        btn.addView(starIv, Ui.lp(Ui.dp(a, iconDp), Ui.dp(a, iconDp)));

        TextView countTv = Ui.oneLine(Ui.mediumLabel(a, "", textSp, zhihuMuted(a)));
        countTv.setVisibility(View.GONE);
        btn.addView(countTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 3, 0, 0, 0));

        Runnable syncVisual = () -> {
            List<com.masteryip.arkstudio.model.NodeMarkers.Marker> active =
                    MarkerPickerSheet.activeFor(a, projectId, unitUid, rawUnit);
            if (active.isEmpty()) {
                starIv.setImageResource(R.drawable.ic_zhihu_star_outline);
                starIv.setColorFilter(zhihuMuted(a));
                countTv.setVisibility(View.GONE);
            } else {
                com.masteryip.arkstudio.model.NodeMarkers.Marker first = active.get(0);
                int tint = com.masteryip.arkstudio.model.NodeMarkers.parseHexColor(first.colorHex, 0xFFF59E0B);
                starIv.setImageResource(R.drawable.ic_zhihu_star_filled);
                starIv.setColorFilter(tint);
                if (active.size() > 1) {
                    countTv.setText(String.valueOf(active.size()));
                    countTv.setTextColor(tint);
                    countTv.setVisibility(View.VISIBLE);
                } else if (com.masteryip.arkstudio.model.NodeMarkers.isCustomFolder(first)) {
                    String folderLabel = first.id.length() > 6 ? (first.id.substring(0, 6) + "…") : first.id;
                    countTv.setText(folderLabel);
                    countTv.setTextColor(tint);
                    countTv.setVisibility(View.VISIBLE);
                } else {
                    countTv.setVisibility(View.GONE);
                }
            }
        };
        syncVisual.run();

        Ui.clickable(btn, v -> MarkerPickerSheet.show(a, projectId, unitUid, null, m -> syncVisual.run()));
        return btn;
    }

    /**
     * Authentic Zhihu Hot-List row for the {@code 热榜} channel:
     * Top 1 red + {@code 热}, Top 2 orange + {@code 热}/{@code 新}, Top 3 gold, 4+ muted gray;
     * 16.5sp bold 2-3 line title + {@code {heat} 热度} + soft-blue {@code +N 批注} + optional
     * {@code 🔥} teaser pill + crisp right 96×68dp rounded thumbnail.
     */
    static View createHotRow(BaseActivity a, int rank, SimpleFeedModel.FeedItem item, Runnable onClick) {
        return createHotRow(a, rank, item, System.currentTimeMillis(), onClick);
    }

    static View createHotRow(
            BaseActivity a,
            int rank,
            SimpleFeedModel.FeedItem item,
            long nowMs,
            Runnable onClick) {
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.TOP);
        row.setBackground(cardBackground(a, item.unread));
        row.setPadding(Ui.dp(a, 12), Ui.dp(a, 13), Ui.dp(a, 16), Ui.dp(a, 13));
        row.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, Ui.isDark(a) ? 1 : 0));

        // Left rank column: bold colored rank + tiny 热 / 新 badge for top 3
        LinearLayout rankCol = Ui.column(a);
        rankCol.setGravity(Gravity.CENTER_HORIZONTAL);
        int rankColor = rank == 1 ? Ui.semRank1(a)
                : rank == 2 ? Ui.semRank2(a)
                : rank == 3 ? Ui.semRank3(a)
                : zhihuMuted(a);
        TextView rankView = Ui.label(a, String.valueOf(rank), rank <= 3 ? 18f : 16f, rankColor, true);
        rankView.setGravity(Gravity.CENTER_HORIZONTAL);
        rankCol.addView(rankView);

        boolean freshHot = item.unread && item.isFresh(nowMs);
        if (rank == 1) {
            rankCol.addView(hotRankTag(a, a.getString(R.string.simple_hot_tag_hot), Ui.semErrorSolid(a)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 3, 0, 0));
        } else if (rank == 2) {
            rankCol.addView(hotRankTag(a,
                            a.getString(freshHot ? R.string.simple_hot_tag_new : R.string.simple_hot_tag_hot),
                            Ui.semUnreadSolid(a)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 3, 0, 0));
        } else if (rank == 3 && freshHot) {
            rankCol.addView(hotRankTag(a, a.getString(R.string.simple_hot_tag_new), Ui.semWarnSolid(a)),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 3, 0, 0));
        }
        row.addView(rankCol, Ui.margins(a, Ui.dp(a, 30), Ui.WRAP, 0, 1, 8, 0));

        // Center content column
        LinearLayout center = Ui.column(a);
        TextView title = Ui.label(a, item.title, 16.5f, zhihuTitle(a), true);
        title.setMaxLines(3);
        title.setEllipsize(TextUtils.TruncateAt.END);
        title.setLineSpacing(Ui.dp(a, 2.5f), 1f);
        center.addView(title, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Metric row: {heat} 热度 + soft-blue +N 批注 + project/kind
        LinearLayout metaRow = Ui.row(a);
        metaRow.setGravity(Gravity.CENTER_VERTICAL);
        int heat = SimpleFeedModel.hotHeatValue(item, nowMs);
        TextView heatView = Ui.oneLine(Ui.mediumLabel(a,
                a.getString(R.string.simple_hot_heat, heat), 12f, zhihuMuted(a)));
        metaRow.addView(heatView, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        TextView hotCommentsPill = compactPill(a,
                a.getString(R.string.simple_hot_comments, Math.max(1, item.commentCount)),
                zhihuBlue(a), zhihuBlueSoft(a));
        hotCommentsPill.setVisibility(item.commentCount > 0 ? View.VISIBLE : View.GONE);
        metaRow.addView(hotCommentsPill, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
        FeedLinePill.attachCard(a, metaRow, item.branches, onClick, 0, 6);
        String tail = item.projectName;
        String ago = Fmt.ago(a, item.updatedAt);
        if (!ago.isEmpty()) tail = tail.isEmpty() ? ago : (tail + " · " + ago);
        if (!tail.isEmpty()) {
            metaRow.addView(Ui.oneLine(Ui.label(a, tail, 11.5f, zhihuMuted(a), false)),
                    Ui.lp(0, Ui.WRAP, 1));
        }
        center.addView(metaRow, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));

        // Optional 1-line hottest review-note / excerpt teaser pill with subtle 🔥 icon
        String teaserSource = !item.reviewNote.isEmpty() ? item.reviewNote : item.excerpt;
        String teaser = SimpleFeedModel.foldExcerpt(teaserSource, 72);
        if (!teaser.isEmpty()) {
            TextView teaserPill = Ui.oneLine(Ui.label(a, "🔥 " + teaser, 12f, zhihuBody(a), false));
            teaserPill.setBackground(Ui.rounded(zhihuNestedReplyBg(a), 0, a, 6));
            teaserPill.setPadding(Ui.dp(a, 8), Ui.dp(a, 4), Ui.dp(a, 8), Ui.dp(a, 4));
            center.addView(teaserPill, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));
        }
        if (com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item)) AssistantNoticesUi.bindCompactCard(a, row, center, item);
        else AutoApprovalUi.attachHotRow(a, row, center, metaRow, item, onClick);
        row.addView(center, Ui.lp(0, Ui.WRAP, 1));

        // Right 96×68dp rounded thumbnail (tapping opens MediaActivity directly)
        if (item.hasMedia()) {
            View thumb = buildMediaTile(a, item, 0, 0, false);
            row.addView(thumb, Ui.margins(a, Ui.dp(a, 96), Ui.dp(a, 68), 10, 2, 0, 0));
        }
        row.setTag(new LiveStateHandle(row, null, null, null, null, hotCommentsPill, null, heatView, true).withItem(item));
        Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(onClick));
        NodeMenu.attachFeedItem(a, row, item, onClick, null);
        return row;
    }

    /** Horizontal 2-slot (118dp) or 3-slot (90dp) rounded thumbnail strip matching Zhihu feed cards. */
    private static View buildMultiMediaStrip(BaseActivity a, SimpleFeedModel.FeedItem item) {
        LinearLayout strip = Ui.row(a);
        int total = item.mediaCount();
        int slots = total == 2 ? 2 : 3;
        int tileHeightDp = total == 2 ? 118 : 90;
        int shown = Math.min(slots, total);
        for (int i = 0; i < slots; i++) {
            LinearLayout.LayoutParams lp = new LinearLayout.LayoutParams(0, Ui.dp(a, tileHeightDp), 1f);
            if (i > 0) lp.setMarginStart(Ui.dp(a, 6));
            if (i < shown) {
                int extraMore = (i == slots - 1 && total > slots) ? (total - slots) : 0;
                strip.addView(buildMediaTile(a, item, i, extraMore, true), lp);
            } else {
                View spacer = new View(a);
                spacer.setVisibility(View.INVISIBLE);
                strip.addView(spacer, lp);
            }
        }
        return strip;
    }

    /** Builds one rounded media thumbnail tile that opens {@link MediaActivity} directly on tap. */
    static View buildMediaTile(
            BaseActivity a,
            SimpleFeedModel.FeedItem item,
            int index,
            int overflowMoreCount,
            boolean showVideoTag) {
        FrameLayout frame = new FrameLayout(a);
        frame.setBackground(Ui.rounded(zhihuPillBg(a), 0, a, 6));
        frame.setClipToOutline(true);

        SimpleFeedModel.MediaRef ref = (index >= 0 && index < item.mediaUrls.size())
                ? item.mediaUrls.get(index) : item.coverMedia();

        ImageView thumb = new ImageView(a);
        thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
        thumb.setContentDescription(ref != null && !ref.caption.isEmpty() ? ref.caption : item.title);
        frame.addView(thumb, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        if (ref != null) {
            if (ref.isVideo) {
                if (!ref.posterUrl.isEmpty()) {
                    String absPoster = Links.absolute(a, ref.posterUrl);
                    Images.loadForProject(a, a.api, a.session, item.projectId, absPoster, 360, thumb);
                } else {
                    thumb.setBackground(videoTileGradient(a));
                    String fallbackPoster = Images.videoThumbUrl(ref.url);
                    if (!fallbackPoster.isEmpty()) {
                        Images.loadForProject(a, a.api, a.session, item.projectId,
                                Links.absolute(a, fallbackPoster), 360, thumb);
                    }
                }
            } else if (!ref.url.isEmpty()) {
                String abs = Links.absolute(a, ref.url);
                Images.loadForProject(a, a.api, a.session, item.projectId, abs, 360, thumb);
            }
        }

        if (ref != null && ref.isVideo && overflowMoreCount <= 0) {
            TextView play = Ui.label(a, "▶", 13f, Color.WHITE, true);
            play.setGravity(Gravity.CENTER);
            GradientDrawable circle = new GradientDrawable();
            circle.setShape(GradientDrawable.OVAL);
            circle.setColor(0xA60F172A);
            play.setBackground(circle);
            frame.addView(play, new FrameLayout.LayoutParams(
                    Ui.dp(a, 30), Ui.dp(a, 30), Gravity.CENTER));

            if (showVideoTag) {
                TextView vTag = Ui.label(a, a.getString(R.string.simple_video_tag), 9f, Color.WHITE, true);
                vTag.setBackground(Ui.rounded(0xB80F172A, 0, a, 4));
                vTag.setPadding(Ui.dp(a, 4.5f), Ui.dp(a, 1.5f), Ui.dp(a, 4.5f), Ui.dp(a, 1.5f));
                FrameLayout.LayoutParams vLp = new FrameLayout.LayoutParams(
                        Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.START);
                vLp.setMargins(Ui.dp(a, 4), 0, 0, Ui.dp(a, 4));
                frame.addView(vTag, vLp);
            }
        }

        if (overflowMoreCount > 0) {
            TextView scrim = Ui.label(a, "+" + overflowMoreCount, 17f, Color.WHITE, true);
            scrim.setGravity(Gravity.CENTER);
            scrim.setBackgroundColor(0x8A0F172A);
            frame.addView(scrim, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
        } else if (!showVideoTag && item.mediaCount() > 1) {
            TextView countBadge = Ui.label(a, "1/" + item.mediaCount(), 10f, Color.WHITE, true);
            countBadge.setBackground(Ui.rounded(0xA60F172A, 0, a, 999));
            countBadge.setPadding(Ui.dp(a, 5), Ui.dp(a, 1.5f), Ui.dp(a, 5), Ui.dp(a, 1.5f));
            FrameLayout.LayoutParams cLp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
            cLp.setMargins(0, 0, Ui.dp(a, 4), Ui.dp(a, 4));
            frame.addView(countBadge, cLp);
        }

        Ui.clickable(frame, v -> openMediaPreview(a, item.mediaUrls, index, item.title, item.projectId));
        return frame;
    }

    /** Opens full-screen zoom/video preview in {@link MediaActivity} with gallery & project context. */
    static void openMediaPreview(
            BaseActivity a,
            List<SimpleFeedModel.MediaRef> media,
            int startIndex,
            String fallbackTitle,
            String projectId) {
        if (a == null || media == null || media.isEmpty()) return;
        ArrayList<String> urls = new ArrayList<>(media.size());
        ArrayList<String> captions = new ArrayList<>(media.size());
        ArrayList<String> kinds = new ArrayList<>(media.size());
        for (SimpleFeedModel.MediaRef ref : media) {
            if (ref == null || ref.url.isEmpty()) continue;
            urls.add(Links.absolute(a, ref.url));
            captions.add(ref.caption.isEmpty() ? (fallbackTitle == null ? "" : fallbackTitle) : ref.caption);
            kinds.add(ref.isVideo ? "video" : "image");
        }
        if (urls.isEmpty()) return;
        int safeIdx = Math.max(0, Math.min(startIndex, urls.size() - 1));
        String scope = (projectId == null || projectId.isEmpty())
                ? (a.session == null ? "" : a.session.projectId)
                : projectId;
        a.startActivity(MediaActivity.intentGallery(a, urls, captions, kinds, safeIdx, scope));
    }

    static GradientDrawable videoTileGradient(Context c) {
        int top = Ui.isDark(c) ? 0xFF1E293B : 0xFF334155;
        int bottom = Ui.isDark(c) ? 0xFF0F172A : 0xFF1E293B;
        return new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[]{top, bottom});
    }

    private static TextView compactPill(Context c, String label, int fg, int bg) {
        TextView tv = Ui.oneLine(Ui.label(c, label, 10.5f, fg, true));
        tv.setBackground(Ui.rounded(bg, 0, c, 4));
        tv.setPadding(Ui.dp(c, 5.5f), Ui.dp(c, 1.5f), Ui.dp(c, 5.5f), Ui.dp(c, 1.5f));
        return tv;
    }

    static View iconActionPill(Context c, int iconRes, String label, int fg, int bg, boolean bold, Runnable onTap) {
        LinearLayout row = Ui.row(c);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackground(Ui.rounded(bg, 0, c, 999));
        row.setPadding(Ui.dp(c, 10), Ui.dp(c, 4.5f), Ui.dp(c, 11), Ui.dp(c, 4.5f));
        if (iconRes != 0) {
            ImageView iv = new ImageView(c);
            iv.setImageResource(iconRes);
            iv.setColorFilter(fg);
            row.addView(iv, Ui.margins(c, Ui.dp(c, 14), Ui.dp(c, 14), 0, 0, 4, 0));
        }
        TextView tv = Ui.oneLine(Ui.label(c, label, 12.5f, fg, bold));
        row.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
        if (onTap != null) Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(onTap));
        return row;
    }

    static View iconActionFlat(Context c, int iconRes, String label, int fg, Runnable onTap) {
        return iconActionFlat(c, iconRes, label, fg, 12.5f, 15, onTap);
    }

    static View iconActionFlat(Context c, int iconRes, String label, int fg, float textSp, int iconDp, Runnable onTap) {
        LinearLayout row = Ui.row(c);
        row.setGravity(Gravity.CENTER_VERTICAL);
        row.setBackground(Ui.rounded(Color.TRANSPARENT, 0, c, 999));
        row.setPadding(Ui.dp(c, 5), Ui.dp(c, 4), Ui.dp(c, 5), Ui.dp(c, 4));
        if (iconRes != 0) {
            ImageView iv = new ImageView(c);
            iv.setImageResource(iconRes);
            iv.setColorFilter(fg);
            row.addView(iv, Ui.margins(c, Ui.dp(c, iconDp), Ui.dp(c, iconDp), 0, 0, 4, 0));
        }
        TextView tv = Ui.oneLine(Ui.label(c, label, textSp, fg, false));
        row.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
        if (onTap != null) Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(onTap));
        return row;
    }

    private static TextView hotRankTag(Context c, String label, int bg) {
        TextView tv = Ui.oneLine(Ui.label(c, label, 9f, Color.WHITE, true));
        tv.setGravity(Gravity.CENTER);
        tv.setBackground(Ui.rounded(bg, 0, c, 3));
        tv.setPadding(Ui.dp(c, 3.5f), Ui.dp(c, 0.5f), Ui.dp(c, 3.5f), Ui.dp(c, 0.5f));
        return tv;
    }

    // --------------------------------------------------- Shared UI helpers

    static TextView monogramAvatar(Context c, String label, int sizeDp) {
        String clean = label == null ? "" : label.trim();
        String initial = clean.isEmpty() ? "A" : clean.substring(0, 1).toUpperCase(java.util.Locale.ROOT);
        int bg = AVATAR_PALETTE[Math.abs(clean.hashCode()) % AVATAR_PALETTE.length];
        TextView view = Ui.label(c, initial, Math.max(9.5f, sizeDp * 0.48f), Color.WHITE, true);
        view.setGravity(Gravity.CENTER);
        GradientDrawable circle = new GradientDrawable();
        circle.setShape(GradientDrawable.OVAL);
        circle.setColor(bg);
        view.setBackground(circle);
        return view;
    }

    private static View buildAutoGroupMembersStrip(Context c, SimpleFeedModel.FeedItem item) {
        if (c == null || item == null || item.groupMemberUids.isEmpty()) return null;
        int total = Math.max(item.batchCount(), item.groupMemberUids.size());
        StringBuilder uids = new StringBuilder();
        int maxShown = 4;
        int shown = Math.min(maxShown, item.groupMemberUids.size());
        for (int i = 0; i < shown; i++) {
            if (i > 0) uids.append(" · ");
            uids.append(item.groupMemberUids.get(i));
        }
        int overflow = Math.max(0, total - shown);
        if (overflow > 0) {
            uids.append(" +").append(overflow);
        }
        LinearLayout strip = Ui.row(c);
        strip.setGravity(Gravity.CENTER_VERTICAL);
        strip.setBackground(Ui.rounded(zhihuNestedReplyBg(c), Ui.border(c), c, 7));
        strip.setPadding(Ui.dp(c, 8), Ui.dp(c, 4.5f), Ui.dp(c, 9), Ui.dp(c, 4.5f));

        ImageView icon = new ImageView(c);
        icon.setImageResource(R.drawable.ic_web_list);
        icon.setColorFilter(kindColor(c, item.kind));
        strip.addView(icon, Ui.margins(c, Ui.dp(c, 13), Ui.dp(c, 13), 0, 0, 6, 0));

        TextView text = Ui.oneLine(Ui.mediumLabel(c,
                c.getString(R.string.simple_autogroup_members_strip, total, uids.toString()),
                11.5f, zhihuBody(c)));
        text.setTypeface(android.graphics.Typeface.MONOSPACE, android.graphics.Typeface.NORMAL);
        strip.addView(text, Ui.lp(0, Ui.WRAP, 1f));
        return strip;
    }

    static String kindLabel(Context c, SimpleFeedModel.FeedItem item) {
        if (item != null && item.isAutoGroup()) {
            int count = Math.max(2, item.batchCount());
            return SimpleFeedModel.KIND_APPROVAL.equals(item.kind)
                    ? c.getString(R.string.simple_kind_autogroup_approval, count)
                    : c.getString(R.string.simple_kind_autogroup_delivery, count);
        }
        return kindLabel(c, item == null ? "" : item.kind);
    }

    static String kindLabel(Context c, String kind) {
        switch (kind == null ? "" : kind) {
            case SimpleFeedModel.KIND_ACCEPTANCE: return c.getString(R.string.simple_kind_acceptance);
            case SimpleFeedModel.KIND_APPROVAL: return c.getString(R.string.simple_kind_approval);
            case SimpleFeedModel.KIND_DECISION: return c.getString(R.string.simple_kind_decision);
            case SimpleFeedModel.KIND_ASSIGNED: return c.getString(R.string.simple_tab_assigned);
            case SimpleFeedModel.KIND_QUESTION: return c.getString(R.string.simple_kind_question);
            case SimpleFeedModel.KIND_REPLY: return c.getString(R.string.simple_kind_reply);
            case SimpleFeedModel.KIND_MENTION: return c.getString(R.string.simple_kind_mention);
            case SimpleFeedModel.KIND_SESSION: return c.getString(R.string.simple_kind_session);
            case SimpleFeedModel.KIND_SESSION_ERROR: return c.getString(R.string.simple_kind_error);
            case SimpleFeedModel.KIND_DELIVERY: return c.getString(R.string.simple_kind_delivery);
            default: return c.getString(R.string.simple_kind_other);
        }
    }

    static int kindColor(Context c, String kind) {
        switch (kind == null ? "" : kind) {
            case SimpleFeedModel.KIND_ACCEPTANCE:
            case SimpleFeedModel.KIND_DELIVERY:
                return Ui.semOk(c);
            case SimpleFeedModel.KIND_APPROVAL:
                return Ui.semInfo(c);
            case SimpleFeedModel.KIND_SESSION:
                return Ui.semRunning(c);
            case SimpleFeedModel.KIND_DECISION:
                return Ui.semWarn(c);
            case SimpleFeedModel.KIND_MENTION:
                return Ui.semUnread(c);
            case SimpleFeedModel.KIND_ASSIGNED:
                return Ui.semAssigned(c);
            case SimpleFeedModel.KIND_SESSION_ERROR:
                return Ui.semError(c);
            case SimpleFeedModel.KIND_REPLY:
            case SimpleFeedModel.KIND_QUESTION:
                return Ui.semComment(c);
            default:
                return zhihuMuted(c);
        }
    }

    static int kindSoft(Context c, String kind) {
        switch (kind == null ? "" : kind) {
            case SimpleFeedModel.KIND_ACCEPTANCE:
            case SimpleFeedModel.KIND_DELIVERY:
                return Ui.semOkBg(c);
            case SimpleFeedModel.KIND_APPROVAL:
                return Ui.semInfoBg(c);
            case SimpleFeedModel.KIND_SESSION:
                return Ui.semRunningBg(c);
            case SimpleFeedModel.KIND_DECISION:
                return Ui.semWarnBg(c);
            case SimpleFeedModel.KIND_MENTION:
                return Ui.semUnreadBg(c);
            case SimpleFeedModel.KIND_ASSIGNED:
                return Ui.semAssignedBg(c);
            case SimpleFeedModel.KIND_SESSION_ERROR:
                return Ui.semErrorBg(c);
            case SimpleFeedModel.KIND_REPLY:
            case SimpleFeedModel.KIND_QUESTION:
                return Ui.semCommentBg(c);
            default:
                return zhihuPillBg(c);
        }
    }

    static TextView kindChip(Context c, SimpleFeedModel.FeedItem item) {
        String kind = item == null ? "" : item.kind;
        return Ui.chip(c, kindLabel(c, item), kindColor(c, kind), kindSoft(c, kind));
    }

    static TextView kindChip(Context c, String kind) {
        return Ui.chip(c, kindLabel(c, kind), kindColor(c, kind), kindSoft(c, kind));
    }
}
