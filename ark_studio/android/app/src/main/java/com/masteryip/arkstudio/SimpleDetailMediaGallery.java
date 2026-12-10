/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.graphics.Color;
import android.text.TextUtils;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.HorizontalStripScrollView;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.Ui;

import java.util.ArrayList;
import java.util.List;

/**
 * Lazy-loaded horizontal snapping media gallery with interactive thumbnail strip and page
 * indicators for {@link SimpleFeedDetailActivity} (extracted in T-0454).
 */
final class SimpleDetailMediaGallery {
    private SimpleDetailMediaGallery() {}

    static View build(
            SimpleFeedDetailActivity host,
            List<SimpleFeedModel.MediaRef> media,
            String fallbackTitle) {
        LinearLayout wrap = Ui.column(host);
        int slideW = Math.max(Ui.dp(host, 240),
                host.getResources().getDisplayMetrics().widthPixels - Ui.dp(host, 36));
        int slideH = Math.min(Ui.dp(host, 280), Math.round(slideW * 0.66f));
        String projScope = host.effectiveProjectId();

        FrameLayout frame = new FrameLayout(host);
        frame.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 10));
        frame.setClipToOutline(true);

        HorizontalStripScrollView pager = new HorizontalStripScrollView(host);
        LinearLayout track = Ui.row(host);
        final ImageView[] slideImages = new ImageView[media.size()];
        final boolean[] loadedSlides = new boolean[media.size()];
        for (int i = 0; i < media.size(); i++) {
            final int slideIdx = i;
            final SimpleFeedModel.MediaRef ref = media.get(i);
            final String cap = ref.caption.isEmpty() ? fallbackTitle : ref.caption;
            FrameLayout slide = new FrameLayout(host);
            slide.setBackgroundColor(ZhihuReviewCardView.zhihuPillBg(host));

            ImageView img = new ImageView(host);
            img.setScaleType(ImageView.ScaleType.CENTER_CROP);
            img.setContentDescription(cap);
            slideImages[i] = img;
            slide.addView(img, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
            if (ref.isNew || ref.isVideo) {
                LinearLayout badgeRow = Ui.row(host);
                badgeRow.setGravity(Gravity.CENTER_VERTICAL);
                if (ref.isNew) {
                    TextView newTag = Ui.label(host, host.getString(R.string.simple_media_new_badge),
                            10f, Color.WHITE, true);
                    newTag.setBackground(Ui.rounded(Ui.ok(host), 0, host, 5));
                    newTag.setPadding(Ui.dp(host, 7), Ui.dp(host, 2.5f), Ui.dp(host, 7), Ui.dp(host, 2.5f));
                    badgeRow.addView(newTag, ref.isVideo
                            ? Ui.margins(host, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0)
                            : Ui.lp(Ui.WRAP, Ui.WRAP));
                }
                if (ref.isVideo) {
                    TextView vTag = Ui.label(host, host.getString(R.string.simple_video_tag),
                            10f, Color.WHITE, true);
                    vTag.setBackground(Ui.rounded(0xB30F172A, 0, host, 5));
                    vTag.setPadding(Ui.dp(host, 7), Ui.dp(host, 2.5f), Ui.dp(host, 7), Ui.dp(host, 2.5f));
                    badgeRow.addView(vTag, Ui.lp(Ui.WRAP, Ui.WRAP));
                }
                FrameLayout.LayoutParams bLp = new FrameLayout.LayoutParams(
                        Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.START);
                bLp.setMargins(Ui.dp(host, 10), Ui.dp(host, 10), 0, 0);
                slide.addView(badgeRow, bLp);
            }
            if (ref.isVideo) {
                img.setBackground(ZhihuReviewCardView.videoTileGradient(host));
                TextView play = Ui.label(host, host.getString(R.string.simple_play_video), 14.5f, Color.WHITE, true);
                play.setGravity(Gravity.CENTER);
                play.setBackground(Ui.rounded(0xB80F172A, 0xCCFFFFFF, host, 999));
                play.setPadding(Ui.dp(host, 18), Ui.dp(host, 10), Ui.dp(host, 18), Ui.dp(host, 10));
                slide.addView(play, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP, Gravity.CENTER));
            }
            Ui.clickable(slide, v -> ZhihuReviewCardView.openMediaPreview(
                    host, media, slideIdx, fallbackTitle, projScope));
            track.addView(slide, new LinearLayout.LayoutParams(slideW, slideH));
        }
        java.util.function.IntConsumer loadOneSlide = idx -> {
            if (idx < 0 || idx >= media.size() || loadedSlides[idx]) return;
            loadedSlides[idx] = true;
            SimpleFeedModel.MediaRef ref = media.get(idx);
            ImageView img = slideImages[idx];
            if (img == null) return;
            if (ref.isVideo) {
                String poster = !ref.posterUrl.isEmpty() ? ref.posterUrl : Images.videoThumbUrl(ref.url);
                if (!poster.isEmpty()) {
                    Images.loadForProject(host, host.api, host.session, projScope,
                            Links.absolute(host, poster), 1080, img);
                }
            } else if (!ref.url.isEmpty()) {
                String absUrl = Links.absolute(host, ref.url);
                if (!absUrl.isEmpty()) {
                    Images.loadForProject(host, host.api, host.session, projScope, absUrl, 1080, img);
                }
            }
        };
        java.util.function.IntConsumer ensureSlideWindow = center -> {
            for (int i = 0; i < loadedSlides.length; i++) {
                if (loadedSlides[i] && Math.abs(i - center) > 2) {
                    if (slideImages[i] != null) slideImages[i].setImageDrawable(null);
                    loadedSlides[i] = false;
                }
            }
            loadOneSlide.accept(center);
            loadOneSlide.accept(center - 1);
            loadOneSlide.accept(center + 1);
        };
        loadOneSlide.accept(0);
        if (media.size() > 1) loadOneSlide.accept(1);

        pager.addView(track);
        frame.addView(pager, new FrameLayout.LayoutParams(Ui.MATCH, slideH));

        final TextView counter = Ui.label(host, "1 / " + media.size(), 11.5f, Color.WHITE, true);
        counter.setBackground(Ui.rounded(0xA60F172A, 0, host, 999));
        counter.setPadding(Ui.dp(host, 10), Ui.dp(host, 3.5f), Ui.dp(host, 10), Ui.dp(host, 3.5f));
        if (media.size() > 1) {
            FrameLayout.LayoutParams cLp = new FrameLayout.LayoutParams(
                    Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.END);
            cLp.setMargins(0, Ui.dp(host, 10), Ui.dp(host, 10), 0);
            frame.addView(counter, cLp);
        }
        wrap.addView(frame, Ui.lp(Ui.MATCH, slideH));

        final TextView captionView = Ui.label(host, "", 12.5f, ZhihuReviewCardView.zhihuMuted(host), false);
        captionView.setMaxLines(2);
        captionView.setEllipsize(TextUtils.TruncateAt.END);
        String firstCap = media.get(0).caption;
        if (!firstCap.isEmpty()) {
            captionView.setText(firstCap);
            captionView.setVisibility(View.VISIBLE);
        } else {
            captionView.setVisibility(View.GONE);
        }
        wrap.addView(captionView, Ui.margins(host, Ui.MATCH, Ui.WRAP, 2, 6, 2, 0));

        if (media.size() > 1) {
            HorizontalStripScrollView thumbScroll = new HorizontalStripScrollView(host);
            LinearLayout thumbRow = Ui.row(host);
            List<FrameLayout> thumbCards = new ArrayList<>();
            final ImageView[] thumbImages = new ImageView[media.size()];
            final boolean[] loadedThumbs = new boolean[media.size()];
            final int thumbSlotPx = Ui.dp(host, 62);
            java.util.function.IntConsumer loadOneThumb = idx -> {
                if (idx < 0 || idx >= media.size() || loadedThumbs[idx]) return;
                loadedThumbs[idx] = true;
                SimpleFeedModel.MediaRef ref = media.get(idx);
                ImageView iv = thumbImages[idx];
                if (iv == null) return;
                if (ref.isVideo) {
                    String poster = !ref.posterUrl.isEmpty() ? ref.posterUrl : Images.videoThumbUrl(ref.url);
                    if (!poster.isEmpty()) {
                        Images.loadForProject(host, host.api, host.session, projScope,
                                Links.absolute(host, poster), 220, iv);
                    }
                } else if (!ref.url.isEmpty()) {
                    Images.loadForProject(host, host.api, host.session, projScope,
                            Links.absolute(host, ref.url), 220, iv);
                }
            };
            java.util.function.IntConsumer ensureThumbWindow = center -> {
                for (int j = Math.max(0, center - 3); j <= Math.min(media.size() - 1, center + 5); j++) {
                    loadOneThumb.accept(j);
                }
            };
            for (int i = 0; i < media.size(); i++) {
                final int idx = i;
                SimpleFeedModel.MediaRef ref = media.get(i);
                FrameLayout thumbWrap = new FrameLayout(host);
                thumbWrap.setPadding(Ui.dp(host, 2), Ui.dp(host, 2), Ui.dp(host, 2), Ui.dp(host, 2));
                thumbWrap.setBackground(Ui.rounded(Color.TRANSPARENT,
                        i == 0 ? ZhihuReviewCardView.zhihuBlue(host)
                                : (ref.isNew ? Ui.ok(host) : Color.TRANSPARENT), host, 7));

                FrameLayout inner = new FrameLayout(host);
                inner.setBackground(Ui.rounded(ZhihuReviewCardView.zhihuPillBg(host), 0, host, 5));
                inner.setClipToOutline(true);
                ImageView iv = new ImageView(host);
                iv.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumbImages[i] = iv;
                inner.addView(iv, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                if (ref.isVideo) {
                    iv.setBackground(ZhihuReviewCardView.videoTileGradient(host));
                    TextView miniPlay = Ui.label(host, "▶", 10f, Color.WHITE, true);
                    miniPlay.setGravity(Gravity.CENTER);
                    inner.addView(miniPlay, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                }
                if (ref.isNew) {
                    TextView miniNew = Ui.label(host, host.getString(R.string.simple_media_new_badge),
                            8.5f, Color.WHITE, true);
                    miniNew.setBackground(Ui.rounded(Ui.ok(host), 0, host, 3));
                    miniNew.setPadding(Ui.dp(host, 3.5f), Ui.dp(host, 0.5f),
                            Ui.dp(host, 3.5f), Ui.dp(host, 0.5f));
                    FrameLayout.LayoutParams nLp = new FrameLayout.LayoutParams(
                            Ui.WRAP, Ui.WRAP, Gravity.TOP | Gravity.START);
                    nLp.setMargins(Ui.dp(host, 2), Ui.dp(host, 2), 0, 0);
                    inner.addView(miniNew, nLp);
                }
                thumbWrap.addView(inner, new FrameLayout.LayoutParams(Ui.MATCH, Ui.MATCH));
                Ui.clickable(thumbWrap, v -> {
                    ensureSlideWindow.accept(idx);
                    ensureThumbWindow.accept(idx);
                    pager.snapToPage(idx, true);
                });
                thumbRow.addView(thumbWrap, Ui.margins(host, Ui.dp(host, 56), Ui.dp(host, 42), 0, 0, 6, 0));
                thumbCards.add(thumbWrap);
            }
            for (int i = 0; i < Math.min(media.size(), 8); i++) {
                loadOneThumb.accept(i);
            }
            thumbScroll.addView(thumbRow, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));
            thumbScroll.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
                int first = Math.max(0, sx / Math.max(1, thumbSlotPx));
                ensureThumbWindow.accept(first + 2);
            });
            wrap.addView(thumbScroll, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 8, 0, 0));

            LinearLayout dots = Ui.row(host);
            dots.setGravity(Gravity.CENTER);
            dots.setPadding(0, Ui.dp(host, 6), 0, 0);
            List<View> dotViews = new ArrayList<>();
            for (int i = 0; i < media.size(); i++) {
                View d = new View(host);
                d.setBackground(Ui.rounded(i == 0 ? ZhihuReviewCardView.zhihuBlue(host) : Ui.border(host), 0, host, 999));
                dots.addView(d, Ui.margins(host, Ui.dp(host, i == 0 ? 14 : 6), Ui.dp(host, 6), 3, 0, 3, 0));
                dotViews.add(d);
            }
            wrap.addView(dots, Ui.lp(Ui.MATCH, Ui.WRAP));

            final int[] lastIdx = {0};
            java.util.function.IntConsumer syncSlideUi = idx -> {
                ensureSlideWindow.accept(idx);
                ensureThumbWindow.accept(idx);
                if (idx == lastIdx[0]) return;
                lastIdx[0] = idx;
                counter.setText((idx + 1) + " / " + media.size());
                String cap = media.get(idx).caption;
                if (!cap.isEmpty()) {
                    captionView.setText(cap);
                    captionView.setVisibility(View.VISIBLE);
                } else {
                    captionView.setVisibility(View.GONE);
                }
                for (int i = 0; i < dotViews.size(); i++) {
                    View d = dotViews.get(i);
                    boolean active = i == idx;
                    d.setBackground(Ui.rounded(active ? ZhihuReviewCardView.zhihuBlue(host) : Ui.border(host), 0, host, 999));
                    LinearLayout.LayoutParams lp = (LinearLayout.LayoutParams) d.getLayoutParams();
                    int w = Ui.dp(host, active ? 14 : 6);
                    if (lp.width != w) {
                        lp.width = w;
                        d.setLayoutParams(lp);
                    }
                    if (i < thumbCards.size()) {
                        thumbCards.get(i).setBackground(Ui.rounded(Color.TRANSPARENT,
                                active ? ZhihuReviewCardView.zhihuBlue(host)
                                        : (media.get(i).isNew ? Ui.ok(host) : Color.TRANSPARENT), host, 7));
                    }
                }
            };
            pager.enablePageSnapping(slideW, media.size(), syncSlideUi);
            pager.setOnScrollChangeListener((v, sx, sy, osx, osy) -> {
                int idx = Math.max(0, Math.min(media.size() - 1, Math.round(sx / (float) slideW)));
                syncSlideUi.accept(idx);
            });
        }
        return wrap;
    }
}
