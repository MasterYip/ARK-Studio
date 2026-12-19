/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.annotation.SuppressLint;
import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
import android.graphics.text.LineBreaker;
import android.os.Build;
import android.text.Layout;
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

/**
 * Authentic Xiaohongshu Mobile App 2-column staggered waterfall card (T-0273).
 *
 * <ul>
 *   <li>Full-bleed rounded 10dp top cover clamped between 4:3 (landscape) and 3:4 (portrait,
 *       max 240dp), or clean pastel gradient quote-poster cover (120–150dp) for text-only items.</li>
 *   <li>Top-right translucent {@code #99000000} media badge ({@code ▶} video / {@code 1/N}
 *       multi-image) and top-left actionable status badge only for actionable items.</li>
 *   <li>Body: 14sp bold title (max 2 lines) + footer with 16dp circular monogram avatar, author /
 *       project name, and compact comment count or relative time.</li>
 * </ul>
 */
final class XiaohongshuCardView {
    private XiaohongshuCardView() {}

    static int xhsCanvas(Context c) {
        return Ui.isDark(c) ? Ui.bg(c) : 0xFFF7F7F7;
    }

    static int xhsSurface(Context c) {
        return Ui.isDark(c) ? Ui.cardColor(c) : 0xFFFFFFFF;
    }

    static int xhsTitle(Context c) {
        return Ui.isDark(c) ? Ui.text(c) : 0xFF222222;
    }

    static int xhsAuthor(Context c) {
        return Ui.isDark(c) ? Ui.muted(c) : 0xFF666666;
    }

    static int xhsMeta(Context c) {
        return Ui.isDark(c) ? Ui.faint(c) : 0xFF888888;
    }

    static View create(BaseActivity a, SimpleFeedModel.FeedItem item, Runnable onClick) {
        LinearLayout card = Ui.column(a);
        card.setBackground(Ui.rounded(xhsSurface(a), Ui.border(a), a, 10));
        card.setClipToOutline(true);
        card.setElevation(Ui.dp(a, 1f));
        card.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        if (item.hasMedia()) {
            card.addView(buildMediaCover(a, item), Ui.lp(Ui.MATCH, Ui.WRAP));
        } else {
            card.addView(buildPosterCover(a, item), Ui.lp(Ui.MATCH, Ui.WRAP));
        }

        // Card body below cover: compact 9dp sides, 8dp top, 9dp bottom
        LinearLayout body = Ui.column(a);
        body.setPadding(Ui.dp(a, 9), Ui.dp(a, 8), Ui.dp(a, 9), Ui.dp(a, 9));

        // 13.5sp Bold title with balanced wrapping so ASCII/snake_case names don't strand 1 char
        TextView title = Ui.label(a, item.title, 13.5f, xhsTitle(a), true);
        title.setMaxLines(2);
        title.setEllipsize(TextUtils.TruncateAt.END);
        title.setLineSpacing(Ui.dp(a, 2), 1f);
        applyBalancedWrapping(title);
        body.addView(title, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Footer row (marginTop 7dp): clickable 18dp AI avatar + author -> opens dialog | right comment/time
        LinearLayout footer = Ui.row(a);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        boolean byAssistant = com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item);
        String source = byAssistant ? AssistantNoticesUi.assistantName(a)
                : (!item.authorLabel.isEmpty() ? item.authorLabel : item.projectName);
        if (source.isEmpty()) source = "ARK";

        LinearLayout authorTap = Ui.row(a);
        authorTap.setGravity(Gravity.CENTER_VERTICAL);
        authorTap.setPadding(0, Ui.dp(a, 2), Ui.dp(a, 4), Ui.dp(a, 2));
        authorTap.setBackground(Ui.rounded(Color.TRANSPARENT, 0, a, 6));
        authorTap.addView(ZhihuReviewCardView.monogramAvatar(a, source, 17),
                Ui.margins(a, Ui.dp(a, 17), Ui.dp(a, 17), 0, 0, 5, 0));
        TextView authorView = Ui.oneLine(Ui.label(a, source, 11f, xhsAuthor(a), false));
        authorTap.addView(authorView, Ui.lp(0, Ui.WRAP, 1));
        authorTap.setContentDescription(a.getString(R.string.simple_open_author_dialog, source));
        Ui.clickable(authorTap, v -> SimpleFeedPage.openAuthorDialog(a, item));
        footer.addView(authorTap, Ui.lp(0, Ui.WRAP, 1));

        String ago = Fmt.ago(a, item.updatedAt);
        if (item.commentCount > 0) {
            LinearLayout commentMeta = Ui.row(a);
            commentMeta.setGravity(Gravity.CENTER_VERTICAL);
            ImageView bubble = new ImageView(a);
            bubble.setImageResource(R.drawable.ic_zhihu_comment);
            bubble.setColorFilter(xhsMeta(a));
            commentMeta.addView(bubble, Ui.margins(a, Ui.dp(a, 12.5f), Ui.dp(a, 12.5f), 0, 0, 3, 0));
            commentMeta.addView(Ui.oneLine(Ui.label(a, String.valueOf(item.commentCount), 10.5f, xhsMeta(a), false)),
                    Ui.lp(Ui.WRAP, Ui.WRAP));
            footer.addView(commentMeta, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        }
        if (!ago.isEmpty()) {
            TextView metaView = Ui.oneLine(Ui.label(a, ago, 10.5f, xhsMeta(a), false));
            footer.addView(metaView, Ui.margins(a, Ui.WRAP, Ui.WRAP, item.commentCount > 0 ? 5 : 4, 0, 0, 0));
        }
        body.addView(footer, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 7, 0, 0));
        if (byAssistant) AssistantNoticesUi.bindCompactCard(a, card, body, item);
        else AutoApprovalUi.attachCompactFeedCard(a, card, body, item, onClick);

        card.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));
        Ui.clickable(card, com.masteryip.arkstudio.ui.Async.click(onClick));
        NodeMenu.attachFeedItem(a, card, item, onClick, null);
        return card;
    }

    /** Full-bleed staggered media cover clamped between 4:3 and 3:4 (max 240dp). */
    private static View buildMediaCover(BaseActivity a, SimpleFeedModel.FeedItem item) {
        SimpleFeedModel.MediaRef cover = item.coverMedia();
        float aspectHeightOverWidth;
        if (cover != null && cover.isVideo) {
            aspectHeightOverWidth = 0.78f;
        } else {
            int bucket = Math.abs(item.stableKey().hashCode()) % 3;
            aspectHeightOverWidth = bucket == 0 ? 1.30f : bucket == 1 ? 1.02f : 0.78f;
        }
        StaggeredCoverFrame frame = new StaggeredCoverFrame(a, aspectHeightOverWidth);
        frame.setBackground(pastelGradient(a, item.kind));

        // Rich poster fallback underneath so loading or non-decodable URLs NEVER show a dead grey slab
        View posterFallback = buildPosterBody(a, item, true);
        frame.addView(posterFallback, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        ImageView image = new ImageView(a);
        image.setScaleType(ImageView.ScaleType.CENTER_CROP);
        image.setContentDescription(item.title);
        frame.addView(image, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        Runnable hideFallback = () -> {
            posterFallback.setVisibility(View.GONE);
            frame.setBackgroundColor(ZhihuReviewCardView.zhihuPillBg(a));
        };

        if (cover != null && !cover.url.isEmpty()) {
            if (cover.isVideo) {
                if (!cover.posterUrl.isEmpty()) {
                    String absPoster = Links.absolute(a, cover.posterUrl);
                    Images.loadForProject(a, a.api, a.session, item.projectId, absPoster, 520, image, hideFallback);
                } else {
                    posterFallback.setVisibility(View.GONE);
                    image.setBackground(ZhihuReviewCardView.videoTileGradient(a));
                    String fallbackPoster = Images.videoThumbUrl(cover.url);
                    if (!fallbackPoster.isEmpty()) {
                        Images.loadForProject(a, a.api, a.session, item.projectId,
                                Links.absolute(a, fallbackPoster), 520, image);
                    }
                }
            } else {
                String abs = Links.absolute(a, cover.url);
                Images.loadForProject(a, a.api, a.session, item.projectId, abs, 520, image, hideFallback);
            }
        }

        // Top-left actionable status pill (ONLY when actionable)
        if (isActionableBadge(item.kind) || item.unread) {
            frame.addView(buildActionableOverlayBadge(a, item), topStartLp(a));
        }

        // Video cover: centered circular ▶ play badge (tapping plays directly in MediaActivity) + corner VIDEO tag
        if (cover != null && cover.isVideo) {
            TextView centerPlay = Ui.label(a, "▶", 16f, Color.WHITE, true);
            centerPlay.setGravity(Gravity.CENTER);
            GradientDrawable circle = new GradientDrawable();
            circle.setShape(GradientDrawable.OVAL);
            circle.setColor(0xA60F172A);
            circle.setStroke(Math.max(1, Ui.dp(a, 1)), 0x99FFFFFF);
            centerPlay.setBackground(circle);
            Ui.clickable(centerPlay, v -> ZhihuReviewCardView.openMediaPreview(
                    a, item.mediaUrls, 0, item.title, item.projectId));
            frame.addView(centerPlay, new FrameLayout.LayoutParams(
                    Ui.dp(a, 38), Ui.dp(a, 38), Gravity.CENTER));

            TextView videoPill = Ui.label(a, "▶ " + a.getString(R.string.simple_video_tag),
                    9.5f, Color.WHITE, true);
            videoPill.setGravity(Gravity.CENTER);
            videoPill.setBackground(Ui.rounded(0xA6000000, 0, a, 999));
            videoPill.setPadding(Ui.dp(a, 6.5f), Ui.dp(a, 2.5f), Ui.dp(a, 6.5f), Ui.dp(a, 2.5f));
            frame.addView(videoPill, topEndLp(a));
        }

        // Multi-media counter pill (1/N)
        if (item.mediaCount() > 1) {
            TextView count = Ui.label(a, "1/" + item.mediaCount(), 10.5f, Color.WHITE, true);
            count.setBackground(Ui.rounded(0x99000000, 0, a, 999));
            count.setPadding(Ui.dp(a, 7), Ui.dp(a, 2.5f), Ui.dp(a, 7), Ui.dp(a, 2.5f));
            if (cover != null && cover.isVideo) {
                FrameLayout.LayoutParams bLp = new FrameLayout.LayoutParams(
                        Ui.WRAP, Ui.WRAP, Gravity.BOTTOM | Gravity.END);
                bLp.setMargins(0, 0, Ui.dp(a, 7), Ui.dp(a, 7));
                frame.addView(count, bLp);
            } else {
                frame.addView(count, topEndLp(a));
            }
        }
        return frame;
    }

    /** Xiaohongshu 大字报 / text-note pastel poster cover (124–156dp compact height). */
    private static View buildPosterCover(BaseActivity a, SimpleFeedModel.FeedItem item) {
        FrameLayout frame = new FrameLayout(a);
        frame.setBackground(pastelGradient(a, item.kind));
        boolean hasTopBadge = isActionableBadge(item.kind) || item.unread;
        int heightDp = item.excerpt.length() > 70 ? 148 : item.excerpt.length() > 30 ? 136 : 124;
        if (hasTopBadge) heightDp += 8;
        frame.setMinimumHeight(Ui.dp(a, heightDp));

        frame.addView(buildPosterBody(a, item, false),
                new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.CENTER));

        if (hasTopBadge) {
            frame.addView(buildActionableOverlayBadge(a, item), topStartLp(a));
        }
        return frame;
    }

    private static View buildPosterBody(BaseActivity a, SimpleFeedModel.FeedItem item, boolean compact) {
        LinearLayout center = Ui.column(a);
        center.setGravity(Gravity.CENTER);
        boolean hasTopBadge = isActionableBadge(item.kind) || item.unread;
        int topPad = hasTopBadge ? 38 : 16;
        center.setPadding(Ui.dp(a, 12), Ui.dp(a, topPad), Ui.dp(a, 12), Ui.dp(a, 16));

        String eyebrow = !item.projectName.isEmpty() ? item.projectName : item.uid;
        if (!eyebrow.isEmpty()) {
            TextView proj = Ui.oneLine(Ui.mediumLabel(a, eyebrow, 10.5f,
                    ZhihuReviewCardView.kindColor(a, item.kind)));
            proj.setGravity(Gravity.CENTER);
            center.addView(proj, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }

        String quoteText = !item.excerpt.isEmpty() ? item.excerpt : item.title;
        if (quoteText.equals(item.title) && !item.uid.isEmpty() && !item.uid.equals(item.title)) {
            quoteText = item.uid + " · " + ZhihuReviewCardView.kindLabel(a, item);
        }
        TextView quote = Ui.label(a, quoteText, compact ? 12.5f : 13f, xhsTitle(a), true);
        quote.setGravity(Gravity.CENTER);
        quote.setMaxLines(4);
        quote.setEllipsize(TextUtils.TruncateAt.END);
        quote.setLineSpacing(Ui.dp(a, 2.5f), 1f);
        applyBalancedWrapping(quote);
        center.addView(quote, Ui.lp(Ui.MATCH, Ui.WRAP));
        return center;
    }

    @SuppressLint("WrongConstant")
    private static void applyBalancedWrapping(TextView tv) {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) {
            tv.setBreakStrategy(LineBreaker.BREAK_STRATEGY_HIGH_QUALITY);
        } else {
            tv.setBreakStrategy(Layout.BREAK_STRATEGY_HIGH_QUALITY);
        }
        tv.setHyphenationFrequency(Layout.HYPHENATION_FREQUENCY_NONE);
    }

    private static boolean isActionableBadge(String kind) {
        return SimpleFeedModel.KIND_ACCEPTANCE.equals(kind)
                || SimpleFeedModel.KIND_APPROVAL.equals(kind)
                || SimpleFeedModel.KIND_DECISION.equals(kind)
                || SimpleFeedModel.KIND_ASSIGNED.equals(kind)
                || SimpleFeedModel.KIND_QUESTION.equals(kind)
                || SimpleFeedModel.KIND_DELIVERY.equals(kind);
    }

    private static View buildActionableOverlayBadge(Context c, SimpleFeedModel.FeedItem item) {
        LinearLayout pill = Ui.row(c);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        boolean dark = Ui.isDark(c);
        boolean actionable = isActionableBadge(item.kind);
        int fg = actionable
                ? ZhihuReviewCardView.kindColor(c, item.kind)
                : (dark ? 0xFFFCA5A5 : 0xFFDC2626);
        int base = dark ? 0xFF0E131D : 0xFFFFFFFF;
        int blended = ColorUtils.blendARGB(base, fg, dark ? 0.24f : 0.14f);
        int bg = ColorUtils.setAlphaComponent(blended, dark ? 238 : 244);
        int stroke = ColorUtils.setAlphaComponent(fg, dark ? 96 : 64);
        pill.setBackground(Ui.rounded(bg, stroke, c, 999));
        pill.setPadding(Ui.dp(c, 7.5f), Ui.dp(c, 2.5f), Ui.dp(c, 7.5f), Ui.dp(c, 2.5f));
        if (item.unread) {
            View dot = Ui.unreadDot(c, actionable ? Ui.unreadBadge(c) : fg, false);
            LinearLayout.LayoutParams dotLp = (LinearLayout.LayoutParams) dot.getLayoutParams();
            dotLp.setMargins(0, 0, Ui.dp(c, 4), 0);
            pill.addView(dot, dotLp);
        }
        String text = com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item)
                ? AssistantNoticesUi.badgeLabel(c, item.unread)
                : (actionable
                ? ZhihuReviewCardView.kindLabel(c, item)
                : c.getString(R.string.simple_unread_badge));
        TextView lbl = Ui.oneLine(Ui.label(c, text, 10.5f, fg, true));
        pill.addView(lbl);
        return pill;
    }

    private static FrameLayout.LayoutParams topStartLp(Context c) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.START);
        lp.setMargins(Ui.dp(c, 7), Ui.dp(c, 7), 0, 0);
        return lp;
    }

    private static FrameLayout.LayoutParams topEndLp(Context c) {
        FrameLayout.LayoutParams lp = new FrameLayout.LayoutParams(
                Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.END);
        lp.setMargins(0, Ui.dp(c, 7), Ui.dp(c, 7), 0);
        return lp;
    }

    private static GradientDrawable pastelGradient(Context c, String kind) {
        boolean dark = Ui.isDark(c);
        int tint = ZhihuReviewCardView.kindColor(c, kind);
        int top = ColorUtils.blendARGB(xhsSurface(c), tint, dark ? 0.24f : 0.14f);
        int bottom = ColorUtils.blendARGB(xhsSurface(c), tint, dark ? 0.10f : 0.05f);
        return new GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, new int[]{top, bottom});
    }

    /** Measures height from column width, clamped strictly between 4:3 and 3:4 (max 240dp). */
    private static final class StaggeredCoverFrame extends FrameLayout {
        private final float ratio;

        StaggeredCoverFrame(Context c, float heightOverWidth) {
            super(c);
            this.ratio = Math.max(0.75f, Math.min(1.33f, heightOverWidth));
        }

        @Override
        protected void onMeasure(int widthMeasureSpec, int heightMeasureSpec) {
            int width = MeasureSpec.getSize(widthMeasureSpec);
            if (width > 0) {
                int targetH = Math.round(width * ratio);
                int minH = Ui.dp(getContext(), 116);
                int maxH = Ui.dp(getContext(), 240);
                int clamped = Math.max(minH, Math.min(maxH, targetH));
                super.onMeasure(widthMeasureSpec, MeasureSpec.makeMeasureSpec(clamped, MeasureSpec.EXACTLY));
            } else {
                super.onMeasure(widthMeasureSpec, heightMeasureSpec);
            }
        }
    }
}
