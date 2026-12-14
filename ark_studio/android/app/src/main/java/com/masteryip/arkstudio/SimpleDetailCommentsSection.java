/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.animation.Animator;
import android.animation.AnimatorListenerAdapter;
import android.animation.ValueAnimator;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.text.Spanned;
import android.text.TextUtils;
import android.text.method.LinkMovementMethod;
import android.text.style.ClickableSpan;
import android.view.Gravity;
import android.view.View;
import android.view.ViewGroup;
import android.view.ViewParent;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.SimpleCommentModel;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.List;
import org.json.JSONArray;

/**
 * Zhihu-style threaded comments renderer, sort toggle, comment media strip, and long-press
 * action sheet for {@link SimpleFeedDetailActivity} (extracted in T-0454).
 */
final class SimpleDetailCommentsSection {
    static final String COMMENT_ROW_TAG_PREFIX = "comment_row:";

    private SimpleDetailCommentsSection() {}

    /**
     * Ensures the thread and long-body state containing {@code targetCommentId} are expanded and
     * marks the row for a transient focus highlight before painting the comments drawer.
     */
    static void prepareTargetCommentReveal(SimpleFeedDetailActivity host, long targetCommentId) {
        if (host == null || targetCommentId <= 0 || host.latestComments == null) return;
        SimpleCommentModel.GroupedComments grouped =
                SimpleCommentModel.group(host.latestComments, host.commentSortMode);
        SimpleCommentModel.CommentNode target =
                SimpleCommentModel.findCommentNode(grouped, targetCommentId);
        if (target == null) return;
        if (SimpleCommentModel.isInResolvedThreads(grouped, targetCommentId)) {
            host.showResolvedComments = true;
        }
        long rootId = SimpleCommentModel.findRootThreadId(grouped, targetCommentId);
        if (rootId > 0) host.expandedReplyThreads.add(rootId);
        if (target.isLong) host.expandedLongComments.add(target.id);
        host.highlightedCommentId = targetCommentId;
    }

    /** Reveals, expands (including resolved threads), and scrolls to {@code targetCommentId} in {@link NodeActivity}. */
    static void revealTargetCommentInNode(NodeActivity host, long targetCommentId) {
        if (host == null || targetCommentId <= 0 || host.unit == null) return;
        JSONArray raw = host.unit.optJSONArray("comments");
        if (raw != null) {
            SimpleCommentModel.GroupedComments g = SimpleCommentModel.group(raw, host.commentSortMode);
            SimpleCommentModel.CommentNode t = SimpleCommentModel.findCommentNode(g, targetCommentId);
            if (t != null) {
                if (SimpleCommentModel.isInResolvedThreads(g, targetCommentId)) host.showResolvedComments = true;
                long rootId = SimpleCommentModel.findRootThreadId(g, targetCommentId);
                if (rootId > 0) host.expandedReplyThreads.add(rootId);
                if (t.isLong) host.expandedLongComments.add(t.id);
                host.highlightedCommentId = targetCommentId;
            }
        }
        host.openDrawer(0);
        scrollDrawerToComment(host, host.drawerScroll, host.drawerBody, targetCommentId);
    }

    /**
     * Smoothly scrolls the bottom-sheet comments drawer to the exact view tagged with
     * {@code targetCommentId} (retried once after the 220ms drawer entrance animation finishes).
     */
    static void scrollDrawerToComment(SimpleFeedDetailActivity host, long targetCommentId) {
        scrollDrawerToComment(host, host == null ? null : host.drawerScroll,
                host == null ? null : host.drawerBody, targetCommentId);
    }

    static void scrollDrawerToComment(BaseActivity host, ScrollView drawerScroll,
                                      LinearLayout drawerBody, long targetCommentId) {
        if (host == null || targetCommentId <= 0 || drawerScroll == null || drawerBody == null) return;
        final String tag = COMMENT_ROW_TAG_PREFIX + targetCommentId;
        Runnable doScroll = () -> {
            if (host.isFinishing() || host.isDestroyed() || drawerScroll == null || drawerBody == null) return;
            View targetView = findTaggedView(drawerBody, tag);
            if (targetView == null) return;
            int offsetY = computeOffsetInsideAncestor(targetView, drawerBody);
            drawerScroll.smoothScrollTo(0, Math.max(0, offsetY - Ui.dp(host, 24)));
        };
        drawerBody.post(doScroll);
        drawerBody.postDelayed(doScroll, 260L);
    }

    /**
     * Opens the Zhihu comment composer pre-targeted to {@code targetCommentId} when present,
     * falling back to a top-level unit/review-group comment otherwise.
     */
    static void openTargetedReplyComposer(SimpleFeedDetailActivity host, long targetCommentId) {
        if (host == null) return;
        boolean isGroup = host.targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP
                && host.unitUid.isEmpty();
        if (!isGroup && targetCommentId > 0 && host.latestComments != null) {
            SimpleCommentModel.GroupedComments grouped =
                    SimpleCommentModel.group(host.latestComments, host.commentSortMode);
            SimpleCommentModel.CommentNode target =
                    SimpleCommentModel.findCommentNode(grouped, targetCommentId);
            if (target != null) {
                if (SimpleCommentModel.isInResolvedThreads(grouped, targetCommentId)) {
            host.showResolvedComments = true;
        }
        long rootId = SimpleCommentModel.findRootThreadId(grouped, targetCommentId);
                String author = target.authorName.isEmpty()
                        ? host.getString(target.isAgent ? R.string.ni_comment_agent : R.string.oe_unassigned)
                        : target.authorName;
                host.openCommentComposer(false, target.id, rootId, author, target.body);
                return;
            }
        }
        host.openCommentComposer(isGroup, -1L, -1L, "", "");
    }

    private static View findTaggedView(View root, String tag) {
        if (root == null || tag == null) return null;
        if (tag.equals(root.getTag())) return root;
        if (root instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) root;
            for (int i = 0; i < vg.getChildCount(); i++) {
                View found = findTaggedView(vg.getChildAt(i), tag);
                if (found != null) return found;
            }
        }
        return null;
    }

    private static int computeOffsetInsideAncestor(View target, View ancestor) {
        int y = 0;
        View cur = target;
        while (cur != null && cur != ancestor) {
            y += cur.getTop();
            ViewParent parent = cur.getParent();
            cur = (parent instanceof View) ? (View) parent : null;
        }
        return y;
    }

    static void applyFocusHighlight(BaseActivity host, View row, long commentId) {
        int accent = ZhihuReviewCardView.zhihuBlue(host);
        int maxFillAlpha = Ui.isDark(host) ? 64 : 36;
        int maxStrokeAlpha = Ui.isDark(host) ? 155 : 115;
        int strokePx = Math.max(1, Ui.dp(host, 1.5f));
        GradientDrawable overlay = new GradientDrawable();
        overlay.setCornerRadius(Ui.dp(host, 8));
        overlay.setColor(ColorUtils.setAlphaComponent(accent, maxFillAlpha));
        overlay.setStroke(strokePx, ColorUtils.setAlphaComponent(accent, maxStrokeAlpha));
        row.setForeground(overlay);

        ValueAnimator fade = ValueAnimator.ofFloat(1f, 0f);
        fade.setStartDelay(800L);
        fade.setDuration(1200L);
        fade.addUpdateListener(anim -> {
            float frac = (Float) anim.getAnimatedValue();
            overlay.setColor(ColorUtils.setAlphaComponent(accent, Math.round(maxFillAlpha * frac)));
            overlay.setStroke(strokePx, ColorUtils.setAlphaComponent(accent, Math.round(maxStrokeAlpha * frac)));
            row.invalidate();
        });
        fade.addListener(new AnimatorListenerAdapter() {
            @Override
            public void onAnimationEnd(Animator animation) {
                row.setForeground(null);
                if (host instanceof SimpleFeedDetailActivity && ((SimpleFeedDetailActivity) host).highlightedCommentId == commentId) {
                    ((SimpleFeedDetailActivity) host).highlightedCommentId = -1L;
                } else if (host instanceof NodeActivity && ((NodeActivity) host).highlightedCommentId == commentId) {
                    ((NodeActivity) host).highlightedCommentId = -1L;
                }
            }
        });
        fade.start();
    }

    static void paintInto(
            SimpleFeedDetailActivity host,
            LinearLayout container,
            boolean showHeader) {
        if (container == null) return;
        container.removeAllViews();
        container.setBackgroundColor(ZhihuReviewCardView.zhihuSurface(host));
        if (showHeader) {
            container.setPadding(Ui.dp(host, 18), Ui.dp(host, 16), Ui.dp(host, 18), Ui.dp(host, 18));
        } else {
            container.setPadding(Ui.dp(host, 16), Ui.dp(host, 10), Ui.dp(host, 16), Ui.dp(host, 20));
        }

        SimpleCommentModel.GroupedComments grouped =
                SimpleCommentModel.group(host.latestComments, host.commentSortMode);

        if (showHeader) {
            LinearLayout head = Ui.row(host);
            head.setGravity(Gravity.CENTER_VERTICAL);
            head.addView(Ui.label(host, host.getString(R.string.simple_comments_title) + "  " + grouped.totalCount,
                    15.5f, ZhihuReviewCardView.zhihuTitle(host), true), Ui.lp(0, Ui.WRAP, 1));
            if (grouped.totalCount > 1) {
                head.addView(buildSortToggle(host), Ui.lp(Ui.WRAP, Ui.WRAP));
            }
            container.addView(head, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 0, 0, 12));
        }

        if (grouped.isEmpty()) {
            container.addView(Ui.label(host, host.getString(R.string.ni_comment_empty),
                    13.5f, ZhihuReviewCardView.zhihuMuted(host), false));
            return;
        }

        List<SimpleCommentModel.CommentThread> allThreads = new ArrayList<>(
                grouped.activeThreads.size() + grouped.resolvedThreads.size());
        allThreads.addAll(grouped.activeThreads);
        allThreads.addAll(grouped.resolvedThreads);
        for (int i = 0; i < allThreads.size(); i++) {
            SimpleCommentModel.CommentThread thread = allThreads.get(i);
            View tv = buildThread(host, thread);
            if (thread.isResolvedThread()) tv.setAlpha(0.86f);
            container.addView(tv);
            if (i < allThreads.size() - 1) {
                container.addView(Ui.divider(host),
                        Ui.margins(host, Ui.MATCH, Ui.hairline(host), 38, 10, 0, 10));
            }
        }
    }

    /** Zhihu classic {@code 默认 | 最新} global sort toggle pill shared across comments &amp; attachments. */
    static View buildSortToggle(SimpleFeedDetailActivity host) {
        LinearLayout box = Ui.row(host);
        box.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 999));
        box.setPadding(Ui.dp(host, 2.5f), Ui.dp(host, 2.5f), Ui.dp(host, 2.5f), Ui.dp(host, 2.5f));
        box.addView(sortOption(host, R.string.simple_comment_sort_default,
                host.commentSortMode == SimpleCommentModel.SortMode.DEFAULT,
                () -> host.applyGlobalSortMode(SimpleCommentModel.SortMode.DEFAULT)));
        box.addView(sortOption(host, R.string.simple_comment_sort_latest,
                host.commentSortMode == SimpleCommentModel.SortMode.LATEST,
                () -> host.applyGlobalSortMode(SimpleCommentModel.SortMode.LATEST)));
        return box;
    }

    private static View sortOption(
            SimpleFeedDetailActivity host,
            int labelRes,
            boolean active,
            Runnable onTap) {
        TextView btn = Ui.oneLine(Ui.label(host, host.getString(labelRes), 11.5f,
                active ? ZhihuReviewCardView.zhihuTitle(host) : ZhihuReviewCardView.zhihuMuted(host),
                active));
        btn.setGravity(Gravity.CENTER);
        btn.setPadding(Ui.dp(host, 10), Ui.dp(host, 3.5f), Ui.dp(host, 10), Ui.dp(host, 3.5f));
        btn.setBackground(active ? Ui.rounded(ZhihuReviewCardView.zhihuSurface(host), 0, host, 999) : null);
        Ui.clickable(btn, com.masteryip.arkstudio.ui.Async.click(onTap));
        return btn;
    }

    private static View buildThread(
            SimpleFeedDetailActivity host,
            SimpleCommentModel.CommentThread thread) {
        LinearLayout container = Ui.column(host);
        SimpleCommentModel.CommentNode root = thread.root;
        container.addView(buildCommentRow(host, root, false, root.id));

        if (!thread.replies.isEmpty()) {
            boolean collapseByDefault = thread.shouldCollapseRepliesByDefault();
            boolean expanded = host.expandedReplyThreads.contains(root.id);
            List<SimpleCommentModel.CommentNode> shown = thread.visibleReplies(expanded);

            LinearLayout nestedBox = Ui.column(host);
            nestedBox.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuNestedReplyBg(host), 0, host, 8));
            nestedBox.setPadding(Ui.dp(host, 11), Ui.dp(host, 8), Ui.dp(host, 11), Ui.dp(host, 8));

            for (int i = 0; i < shown.size(); i++) {
                nestedBox.addView(buildCommentRow(host, shown.get(i), true, root.id));
                if (i < shown.size() - 1) {
                    nestedBox.addView(Ui.divider(host),
                            Ui.margins(host, Ui.MATCH, Ui.hairline(host), 0, 6, 0, 6));
                }
            }

            int hidden = thread.hiddenReplyCount();
            if (collapseByDefault && hidden > 0) {
                String toggleText = expanded
                        ? host.getString(R.string.simple_comment_collapse_replies)
                        : host.getString(R.string.simple_comment_expand_resolved_replies, hidden);
                TextView toggleReplies = Ui.mediumLabel(host, toggleText,
                        12.5f, ZhihuReviewCardView.zhihuBlue(host));
                toggleReplies.setPadding(0, shown.isEmpty() ? Ui.dp(host, 2) : Ui.dp(host, 8),
                        Ui.dp(host, 8), Ui.dp(host, 2));
                Ui.clickable(toggleReplies, v -> {
                    if (expanded) host.expandedReplyThreads.remove(root.id);
                    else host.expandedReplyThreads.add(root.id);
                    host.paintZhihuComments();
                });
                nestedBox.addView(toggleReplies);
            }
            container.addView(nestedBox, Ui.margins(host, Ui.MATCH, Ui.WRAP, 36, 6, 0, 2));
        }
        return container;
    }

    private static View buildCommentRow(
            SimpleFeedDetailActivity host,
            SimpleCommentModel.CommentNode node,
            boolean isNested,
            long rootThreadId) {
        LinearLayout row = Ui.row(host);
        row.setGravity(Gravity.TOP);
        if (node.id > 0) row.setTag(COMMENT_ROW_TAG_PREFIX + node.id);

        String author = node.authorName.isEmpty()
                ? host.getString(node.isAgent ? R.string.ni_comment_agent : R.string.oe_unassigned)
                : node.authorName;
        boolean canMutateUnit = ((host.targetKind == SimpleFeedModel.TargetKind.UNIT && !host.unitUid.isEmpty())
                || (host.targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP && !host.reviewGroupId.isEmpty()))
                && !host.session.isReadOnly() && node.id > 0;
        Runnable openReply = canMutateUnit
                ? () -> {
                    if (host.targetKind == SimpleFeedModel.TargetKind.REVIEW_GROUP) {
                        host.openCommentComposer(true, -1L, -1L, "", "");
                    } else {
                        host.showReplyDialog(node.id, rootThreadId, author, node.body);
                    }
                } : null;
        Runnable openActionSheet = () -> showCommentActionSheet(
                host, node, isNested, rootThreadId, author, canMutateUnit);

        if (!isNested) {
            row.addView(AvatarViews.create(host, author, node.rawAuthor, node.isAgent, 28),
                    Ui.margins(host, Ui.dp(host, 28), Ui.dp(host, 28), 0, 2, 10, 0));
        }

        LinearLayout col = Ui.column(host);
        LinearLayout meta = Ui.row(host);
        meta.setGravity(Gravity.CENTER_VERTICAL);
        String headerLabel = (isNested && !node.replyToAuthor.isEmpty())
                ? host.getString(R.string.simple_comment_reply_inline, author, node.replyToAuthor)
                : author;
        TextView headerTv = Ui.oneLine(Ui.label(host, headerLabel, isNested ? 12.5f : 13.5f,
                node.isAgent ? ZhihuReviewCardView.zhihuBlue(host) : ZhihuReviewCardView.zhihuTitle(host),
                true));
        if (node.isAgent) {
            meta.addView(headerTv, Ui.lp(Ui.WRAP, Ui.WRAP));
            meta.addView(AvatarViews.aiBadge(host), Ui.margins(host, Ui.WRAP, Ui.WRAP, 5, 0, 0, 0));
            meta.addView(new View(host), Ui.lp(0, 1, 1));
        } else {
            meta.addView(headerTv, Ui.lp(0, Ui.WRAP, 1));
        }

        if (!isNested && node.resolved) {
            meta.addView(Ui.chip(host, host.getString(R.string.simple_comment_resolved_badge),
                    ZhihuReviewCardView.zhihuMuted(host), ZhihuReviewCardView.zhihuPillBg(host)));
        }
        if ("accepted".equals(node.kind) || "sent_back".equals(node.kind) || "decided".equals(node.kind)) {
            int fg = "sent_back".equals(node.kind) ? Ui.warn(host)
                    : "accepted".equals(node.kind) ? Ui.ok(host) : ZhihuReviewCardView.zhihuBlue(host);
            int soft = "sent_back".equals(node.kind) ? Ui.warnSoft(host)
                    : "accepted".equals(node.kind) ? Ui.okSoft(host) : ZhihuReviewCardView.zhihuBlueSoft(host);
            meta.addView(Ui.chip(host, ReviewUi.outcome(host, node.kind), fg, soft));
        }
        col.addView(meta);

        if (!node.body.isEmpty()) {
            boolean bodyExpanded = host.expandedLongComments.contains(node.id);
            if (node.isLong && !bodyExpanded) {
                TextView folded = Ui.label(host, MarkdownView.spannedPreview(host, node.body),
                        isNested ? 13.5f : 14.5f, ZhihuReviewCardView.zhihuBody(host), false);
                folded.setMaxLines(8);
                folded.setEllipsize(TextUtils.TruncateAt.END);
                folded.setLineSpacing(Ui.dp(host, 3), 1f);
                if (openReply != null) Ui.clickable(folded, com.masteryip.arkstudio.ui.Async.click(openReply));
                ActionSheet.bindLongPress(folded, openActionSheet);
                col.addView(folded, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));

                TextView expand = Ui.mediumLabel(host, host.getString(R.string.simple_comment_expand_body),
                        12.5f, ZhihuReviewCardView.zhihuBlue(host));
                expand.setPadding(0, Ui.dp(host, 2), Ui.dp(host, 10), Ui.dp(host, 2));
                Ui.clickable(expand, v -> {
                    host.expandedLongComments.add(node.id);
                    host.paintZhihuComments();
                });
                col.addView(expand, Ui.lp(Ui.WRAP, Ui.WRAP));
            } else {
                LinearLayout md = MarkdownView.render(host, node.body, host::handleSimpleLink,
                        node.hasMedia() ? null : host::loadSimpleMarkdownImage);
                prepareMarkdownInteractions(md, openReply, openActionSheet);
                col.addView(md, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 4, 0, 2));
                if (node.isLong) {
                    TextView collapse = Ui.mediumLabel(host, host.getString(R.string.simple_comment_collapse_body),
                            12.5f, ZhihuReviewCardView.zhihuBlue(host));
                    collapse.setPadding(0, Ui.dp(host, 2), Ui.dp(host, 10), Ui.dp(host, 2));
                    Ui.clickable(collapse, v -> {
                        host.expandedLongComments.remove(node.id);
                        host.paintZhihuComments();
                    });
                    col.addView(collapse, Ui.lp(Ui.WRAP, Ui.WRAP));
                }
            }
        }

        if (node.hasMedia()) {
            col.addView(buildCommentMediaStrip(host, node.media, author),
                    Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
        }

        LinearLayout actions = Ui.row(host);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        String ago = Fmt.ago(host, node.createdAt);
        if (!ago.isEmpty()) {
            actions.addView(Ui.label(host, ago, 11.5f, ZhihuReviewCardView.zhihuMuted(host), false),
                    Ui.margins(host, Ui.WRAP, Ui.WRAP, 0, 0, 14, 0));
        }
        if (canMutateUnit) {
            TextView replyBtn = Ui.mediumLabel(host, host.getString(R.string.simple_comment_reply),
                    12f, ZhihuReviewCardView.zhihuMuted(host));
            replyBtn.setPadding(Ui.dp(host, 2), Ui.dp(host, 3), Ui.dp(host, 12), Ui.dp(host, 3));
            Ui.clickable(replyBtn, com.masteryip.arkstudio.ui.Async.click(openReply));
            actions.addView(replyBtn);

            if (!isNested && !node.isAgent) {
                TextView resolveBtn = Ui.mediumLabel(host,
                        host.getString(node.resolved ? R.string.simple_comment_reopen : R.string.simple_comment_resolve),
                        12f, node.resolved ? ZhihuReviewCardView.zhihuMuted(host) : Ui.ok(host));
                resolveBtn.setPadding(Ui.dp(host, 2), Ui.dp(host, 3), Ui.dp(host, 10), Ui.dp(host, 3));
                Ui.clickable(resolveBtn, v -> host.toggleResolveComment(node.id, !node.resolved));
                actions.addView(resolveBtn);
            }
        }
        col.addView(actions, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));

        row.addView(col, Ui.lp(0, Ui.WRAP, 1));
        if (openReply != null) Ui.clickable(row, com.masteryip.arkstudio.ui.Async.click(openReply));
        ActionSheet.bindLongPress(row, openActionSheet);
        if (node.id > 0 && node.id == host.highlightedCommentId) {
            applyFocusHighlight(host, row, node.id);
        }
        return row;
    }

    private static void prepareMarkdownInteractions(View view, Runnable onTap, Runnable onLongPress) {
        if (view instanceof TextView) {
            TextView tv = (TextView) view;
            tv.setTextIsSelectable(false);
            CharSequence cs = tv.getText();
            boolean hasClickableLinks = cs instanceof Spanned
                    && ((Spanned) cs).getSpans(0, cs.length(), ClickableSpan.class).length > 0;
            if (!hasClickableLinks) {
                tv.setMovementMethod(null);
                if (onTap != null) Ui.clickable(tv, com.masteryip.arkstudio.ui.Async.click(onTap));
            } else {
                tv.setMovementMethod(LinkMovementMethod.getInstance());
                tv.setLinksClickable(true);
            }
            ActionSheet.bindLongPress(tv, onLongPress);
        } else if (view instanceof ViewGroup) {
            ViewGroup vg = (ViewGroup) view;
            for (int i = 0; i < vg.getChildCount(); i++) {
                prepareMarkdownInteractions(vg.getChildAt(i), onTap, onLongPress);
            }
        }
    }

    static View buildCommentMediaStrip(
            SimpleFeedDetailActivity host,
            List<SimpleFeedModel.MediaRef> media,
            String fallbackCaption) {
        HorizontalScrollView scroller = new HorizontalScrollView(host);
        scroller.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(host);
        String projScope = host.effectiveProjectId();
        boolean single = media.size() == 1;
        int w = Ui.dp(host, single ? 104 : 76);
        int h = Ui.dp(host, single ? 74 : 58);

        for (int i = 0; i < media.size(); i++) {
            final int idx = i;
            SimpleFeedModel.MediaRef ref = media.get(i);
            FrameLayout tile = new FrameLayout(host);
            tile.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 6));
            tile.setClipToOutline(true);

            ImageView iv = new ImageView(host);
            iv.setScaleType(ImageView.ScaleType.CENTER_CROP);
            iv.setContentDescription(ref.caption.isEmpty() ? fallbackCaption : ref.caption);
            tile.addView(iv, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

            if (ref.isVideo) {
                if (!ref.posterUrl.isEmpty()) {
                    Images.loadForProject(host, host.api, host.session, projScope,
                            Links.absolute(host, ref.posterUrl), 320, iv);
                } else {
                    iv.setBackground(ZhihuReviewCardView.videoTileGradient(host));
                }
                TextView play = Ui.label(host, "▶", 12f, Color.WHITE, true);
                play.setGravity(Gravity.CENTER);
                GradientDrawable circle = new GradientDrawable();
                circle.setShape(GradientDrawable.OVAL);
                circle.setColor(0xA60F172A);
                play.setBackground(circle);
                tile.addView(play, new FrameLayout.LayoutParams(
                        Ui.dp(host, 26), Ui.dp(host, 26), Gravity.CENTER));
            } else if (!ref.url.isEmpty()) {
                Images.loadForProject(host, host.api, host.session, projScope,
                        Links.absolute(host, ref.url), 320, iv);
            }

            Ui.clickable(tile, v -> ZhihuReviewCardView.openMediaPreview(
                    host, media, idx, fallbackCaption, projScope));
            row.addView(tile, Ui.margins(host, w, h, 0, 0, 6, 0));
        }
        scroller.addView(row);
        return scroller;
    }

    private static void showCommentActionSheet(
            SimpleFeedDetailActivity host,
            SimpleCommentModel.CommentNode node,
            boolean isNested,
            long rootThreadId,
            String author,
            boolean canMutateUnit) {
        ActionSheet.Builder sheet = ActionSheet.with(host).title(author);
        String preview = SimpleFeedModel.foldExcerpt(node.body, 80);
        if (!preview.isEmpty()) sheet.subtitle(preview);

        if (canMutateUnit) {
            sheet.add(ActionSheet.Item.of(
                    "reply",
                    host.getString(R.string.simple_comment_reply_to, author),
                    R.drawable.ic_web_reply,
                    1,
                    () -> host.showReplyDialog(node.id, rootThreadId, author, node.body)));
        }
        if (!node.body.isEmpty()) {
            sheet.add(ActionSheet.Item.of(
                    "copy",
                    host.getString(R.string.simple_comment_copy),
                    R.drawable.ic_web_copy,
                    1,
                    () -> {
                        if (ActionSheet.copyToClipboard(host, "comment", node.body)) {
                            host.toast(host.getString(R.string.simple_comment_copied));
                        }
                    }));
        }
        if (canMutateUnit && !isNested && !node.isAgent) {
            sheet.add(ActionSheet.Item.of(
                    "resolve",
                    host.getString(node.resolved
                            ? R.string.simple_comment_mark_reopen
                            : R.string.simple_comment_mark_resolved),
                    node.resolved ? R.drawable.ic_web_undo : R.drawable.ic_web_decision,
                    2,
                    () -> host.toggleResolveComment(node.id, !node.resolved)));
        }
        sheet.show();
    }
}
