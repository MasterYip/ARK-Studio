package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Color;
import android.graphics.drawable.GradientDrawable;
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

        // Card body below cover: padding 8dp top, 10dp sides & bottom
        LinearLayout body = Ui.column(a);
        body.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 10));

        // 14sp Bold title, maxLines=2, 2dp line spacing
        TextView title = Ui.label(a, item.title, 14f, xhsTitle(a), true);
        title.setMaxLines(2);
        title.setEllipsize(TextUtils.TruncateAt.END);
        title.setLineSpacing(Ui.dp(a, 2), 1f);
        body.addView(title, Ui.lp(Ui.MATCH, Ui.WRAP));

        // Footer row (marginTop 8dp): 16dp avatar + author/project | right comment/time
        LinearLayout footer = Ui.row(a);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        String source = !item.authorLabel.isEmpty() ? item.authorLabel : item.projectName;
        if (source.isEmpty()) source = "ARK";

        footer.addView(ZhihuReviewCardView.monogramAvatar(a, source, 16),
                Ui.margins(a, Ui.dp(a, 16), Ui.dp(a, 16), 0, 0, 5, 0));

        TextView authorView = Ui.oneLine(Ui.label(a, source, 11.5f, xhsAuthor(a), false));
        footer.addView(authorView, Ui.lp(0, Ui.WRAP, 1));

        String rightMeta = item.commentCount > 0
                ? "💬 " + item.commentCount
                : Fmt.ago(a, item.updatedAt);
        if (!rightMeta.isEmpty()) {
            TextView metaView = Ui.oneLine(Ui.label(a, rightMeta, 11f, xhsMeta(a), false));
            footer.addView(metaView, Ui.margins(a, Ui.WRAP, Ui.WRAP, 6, 0, 0, 0));
        }
        body.addView(footer, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

        card.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));
        Ui.clickable(card, v -> {
            if (onClick != null) onClick.run();
        });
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
        frame.setBackgroundColor(ZhihuReviewCardView.zhihuPillBg(a));

        ImageView image = new ImageView(a);
        image.setScaleType(ImageView.ScaleType.CENTER_CROP);
        image.setContentDescription(item.title);
        frame.addView(image, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));

        if (cover != null && !cover.url.isEmpty()) {
            if (cover.isVideo) {
                if (!cover.posterUrl.isEmpty()) {
                    String absPoster = Links.absolute(a, cover.posterUrl);
                    Images.loadForProject(a, a.api, a.session, item.projectId, absPoster, 520, image);
                } else {
                    image.setBackground(ZhihuReviewCardView.videoTileGradient(a));
                }
            } else {
                String abs = Links.absolute(a, cover.url);
                Images.loadForProject(a, a.api, a.session, item.projectId, abs, 520, image);
            }
        }

        // Top-left actionable status pill (ONLY when actionable)
        if (isActionableBadge(item.kind)) {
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

    /** Xiaohongshu 大字报 / text-note pastel poster cover (120–150dp compact height). */
    private static View buildPosterCover(BaseActivity a, SimpleFeedModel.FeedItem item) {
        FrameLayout frame = new FrameLayout(a);
        frame.setBackground(pastelGradient(a, item.kind));
        int heightDp = item.excerpt.length() > 70 ? 148 : item.excerpt.length() > 30 ? 134 : 122;
        frame.setMinimumHeight(Ui.dp(a, heightDp));

        LinearLayout center = Ui.column(a);
        center.setGravity(Gravity.CENTER);
        int topPad = isActionableBadge(item.kind) ? 34 : 16;
        center.setPadding(Ui.dp(a, 12), Ui.dp(a, topPad), Ui.dp(a, 12), Ui.dp(a, 16));

        String eyebrow = !item.projectName.isEmpty() ? item.projectName : item.uid;
        if (!eyebrow.isEmpty()) {
            TextView proj = Ui.oneLine(Ui.mediumLabel(a, eyebrow, 10.5f,
                    ZhihuReviewCardView.kindColor(a, item.kind)));
            proj.setGravity(Gravity.CENTER);
            center.addView(proj, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        }

        String quoteText = !item.excerpt.isEmpty() ? item.excerpt : item.title;
        TextView quote = Ui.label(a, quoteText, 13.5f, xhsTitle(a), true);
        quote.setGravity(Gravity.CENTER);
        quote.setMaxLines(3);
        quote.setEllipsize(TextUtils.TruncateAt.END);
        quote.setLineSpacing(Ui.dp(a, 3), 1f);
        center.addView(quote, Ui.lp(Ui.MATCH, Ui.WRAP));

        frame.addView(center, new FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP, Gravity.CENTER));

        if (isActionableBadge(item.kind)) {
            frame.addView(buildActionableOverlayBadge(a, item), topStartLp(a));
        }
        return frame;
    }

    private static boolean isActionableBadge(String kind) {
        return SimpleFeedModel.KIND_ACCEPTANCE.equals(kind)
                || SimpleFeedModel.KIND_APPROVAL.equals(kind)
                || SimpleFeedModel.KIND_DECISION.equals(kind)
                || SimpleFeedModel.KIND_QUESTION.equals(kind)
                || SimpleFeedModel.KIND_DELIVERY.equals(kind);
    }

    private static View buildActionableOverlayBadge(Context c, SimpleFeedModel.FeedItem item) {
        LinearLayout pill = Ui.row(c);
        pill.setGravity(Gravity.CENTER_VERTICAL);
        int bg = ColorUtils.setAlphaComponent(ZhihuReviewCardView.kindSoft(c, item.kind), Ui.isDark(c) ? 225 : 235);
        pill.setBackground(Ui.rounded(bg, 0, c, 999));
        pill.setPadding(Ui.dp(c, 7), Ui.dp(c, 2.5f), Ui.dp(c, 7), Ui.dp(c, 2.5f));
        if (item.unread) {
            View dot = Ui.unreadDot(c, Ui.warn(c), false);
            LinearLayout.LayoutParams dotLp = (LinearLayout.LayoutParams) dot.getLayoutParams();
            dotLp.setMargins(0, 0, Ui.dp(c, 4), 0);
            pill.addView(dot, dotLp);
        }
        TextView lbl = Ui.oneLine(Ui.label(c, ZhihuReviewCardView.kindLabel(c, item.kind),
                10.5f, ZhihuReviewCardView.kindColor(c, item.kind), true));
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
