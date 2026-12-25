/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import static com.masteryip.arkstudio.SessionIcons.Shape.COPY;
import static com.masteryip.arkstudio.SessionIcons.Shape.EDIT;
import static com.masteryip.arkstudio.SessionIcons.Shape.FILE;
import static com.masteryip.arkstudio.SessionIcons.Shape.IMAGE;
import static com.masteryip.arkstudio.SessionIcons.Shape.SPARKLES;
import static com.masteryip.arkstudio.SessionIcons.Shape.X;

import android.graphics.drawable.GradientDrawable;
import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.model.AssistantAttachments;
import com.masteryip.arkstudio.model.AssistantWindowPolicy;
import com.masteryip.arkstudio.ui.Fmt;
import com.masteryip.arkstudio.ui.Images;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.List;
import java.util.Set;

/**
 * Pure native message, error, and welcome view builders for {@link AssistantActivity} (T-0575).
 *
 * <p>Always renders historical assistant Markdown via single-pass {@link MarkdownView#renderNative}
 * (zero inline WebViews inside the chat {@code ScrollView}) and offers an on-demand
 * {@link RichDocumentView#showMarkdownSheet} entry only when genuine Mermaid diagrams or display
 * math blocks are detected.
 */
final class AssistantMessageViews {
    interface Host {
        void onDismissTurnError();
        void onRetryTurnError();
        void onDismissSteerError();
        void onCopyError(String text);
        void onCopyMessage(String body);
        void onSubmitPrompt(String prompt);
        void onRefillPrompt(String text);
        boolean canRefillPrompt();
    }

    private AssistantMessageViews() {}

    private static int dp(BaseActivity a, int value) {
        return Ui.dp(a, value);
    }

    private static ImageView icon(BaseActivity a, SessionIcons.Shape shape, String label, int size, Runnable click) {
        ImageView view = new ImageView(a);
        view.setImageDrawable(new SessionIcons(a, shape, Ui.muted(a), size));
        view.setScaleType(ImageView.ScaleType.CENTER);
        view.setContentDescription(label);
        Ui.clickable(view, com.masteryip.arkstudio.ui.Async.click(click));
        return view;
    }

    static LinearLayout buildTurnErrorCard(BaseActivity a, AssistantThread.ErrorNotice err, Host host) {
        LinearLayout card = Ui.column(a);
        int border = ColorUtils.setAlphaComponent(Ui.semErrorSolid(a), Ui.isDark(a) ? 160 : 120);
        card.setBackground(Ui.roundedCorners(Ui.semErrorBg(a), border, a, 4, 12, 12, 12));
        card.setPadding(dp(a, 11), dp(a, 9), dp(a, 11), dp(a, 10));

        LinearLayout head = Ui.row(a);
        head.setGravity(Gravity.CENTER_VERTICAL);

        TextView bang = Ui.label(a, "!", 12f, Ui.semOnError(a), true);
        bang.setGravity(Gravity.CENTER);
        GradientDrawable badgeBg = new GradientDrawable();
        badgeBg.setShape(GradientDrawable.OVAL);
        badgeBg.setColor(Ui.semErrorSolid(a));
        bang.setBackground(badgeBg);
        head.addView(bang, Ui.margins(a, dp(a, 20), dp(a, 20), 0, 0, 7, 0));

        String codeTag = err.codeLabel();
        String title = codeTag.isEmpty()
                ? a.getString(R.string.assistant_error_title)
                : a.getString(R.string.assistant_error_title_code, codeTag);
        head.addView(Ui.oneLine(Ui.label(a, title, 12.5f, Ui.semError(a), true)),
                Ui.lp(0, Ui.WRAP, 1));

        ImageView dismiss = icon(a, X, a.getString(R.string.assistant_error_dismiss), 13, host::onDismissTurnError);
        dismiss.setColorFilter(Ui.semError(a));
        head.addView(dismiss, Ui.lp(dp(a, 26), dp(a, 26)));
        card.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView detail = Ui.label(a, err.message, 13f, Ui.semError(a), false);
        detail.setTextIsSelectable(true);
        detail.setLineSpacing(0, 1.3f);
        card.addView(detail, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));

        LinearLayout actionsRow = Ui.row(a);
        actionsRow.setGravity(Gravity.CENTER_VERTICAL);
        if (!a.session.isReadOnly() || err.retryReload) {
            TextView retryChip = Ui.label(a, a.getString(R.string.retry),
                    12f, Ui.semOnError(a), true);
            retryChip.setBackground(Ui.rounded(Ui.semErrorSolid(a), 0, a, 999));
            retryChip.setPadding(dp(a, 11), dp(a, 4), dp(a, 11), dp(a, 4));
            Ui.clickable(retryChip, v -> host.onRetryTurnError());
            actionsRow.addView(retryChip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));
        }
        TextView copyChip = Ui.label(a, a.getString(R.string.assistant_error_copy),
                12f, Ui.semError(a), true);
        copyChip.setBackground(Ui.rounded(Ui.cardColor(a), border, a, 999));
        copyChip.setPadding(dp(a, 10), dp(a, 4), dp(a, 10), dp(a, 4));
        Ui.clickable(copyChip, v -> host.onCopyError(err.copyableText()));
        actionsRow.addView(copyChip, Ui.lp(Ui.WRAP, Ui.WRAP));
        card.addView(actionsRow, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }

    static View buildSteerErrorBanner(BaseActivity a, AssistantThread.ErrorNotice err, Host host) {
        LinearLayout box = Ui.row(a);
        box.setGravity(Gravity.CENTER_VERTICAL);
        int border = ColorUtils.setAlphaComponent(Ui.semErrorSolid(a), Ui.isDark(a) ? 150 : 115);
        box.setBackground(Ui.rounded(Ui.semErrorBg(a), border, a, 8));
        box.setPadding(dp(a, 9), dp(a, 6), dp(a, 6), dp(a, 6));

        TextView msg = Ui.label(a,
                a.getString(R.string.assistant_error_steer_prefix, err.summary()),
                12f, Ui.semError(a), false);
        msg.setTextIsSelectable(true);
        box.addView(msg, Ui.lp(0, Ui.WRAP, 1));

        ImageView copy = icon(a, COPY, a.getString(R.string.assistant_error_copy), 13,
                () -> host.onCopyError(err.copyableText()));
        copy.setColorFilter(Ui.semError(a));
        box.addView(copy, Ui.lp(dp(a, 26), dp(a, 26)));

        ImageView dismiss = icon(a, X, a.getString(R.string.assistant_error_dismiss), 13, host::onDismissSteerError);
        dismiss.setColorFilter(Ui.semError(a));
        box.addView(dismiss, Ui.lp(dp(a, 26), dp(a, 26)));
        return box;
    }

    static LinearLayout buildEmptyWelcome(BaseActivity a, int[] prompts, boolean showPrompts, Host host) {
        LinearLayout box = Ui.column(a);
        box.setGravity(Gravity.CENTER_HORIZONTAL);
        box.setPadding(dp(a, 16), dp(a, 28), dp(a, 16), dp(a, 16));

        ImageView badge = new ImageView(a);
        badge.setImageDrawable(new SessionIcons(a, SPARKLES, Ui.accent(a), 22));
        badge.setScaleType(ImageView.ScaleType.CENTER);
        badge.setBackground(Ui.rounded(Ui.accentSoft(a), 0, a, 16));
        box.addView(badge, Ui.margins(a, dp(a, 44), dp(a, 44), 0, 0, 0, 12));

        TextView heading = Ui.label(a, a.getString(R.string.assistant_empty_title), 17f, Ui.text(a), true);
        heading.setGravity(Gravity.CENTER);
        box.addView(heading, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));

        TextView hint = Ui.label(a, a.getString(R.string.assistant_empty_hint), 13f, Ui.muted(a), false);
        hint.setGravity(Gravity.CENTER);
        hint.setLineSpacing(0, 1.3f);
        box.addView(hint, Ui.margins(a, Ui.MATCH, Ui.WRAP, 8, 0, 8, 16));

        if (showPrompts && prompts != null) {
            for (int id : prompts) {
                final String prompt = a.getString(id);
                LinearLayout chip = Ui.row(a);
                chip.setGravity(Gravity.CENTER_VERTICAL);
                chip.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 12));
                chip.setPadding(dp(a, 12), dp(a, 10), dp(a, 12), dp(a, 10));
                TextView tv = Ui.label(a, prompt, 13f, Ui.text(a), false);
                chip.addView(tv, Ui.lp(0, Ui.WRAP, 1));
                chip.addView(Ui.label(a, "›", 15f, Ui.faint(a), false),
                        Ui.margins(a, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));
                Ui.clickable(chip, v -> host.onSubmitPrompt(prompt));
                box.addView(chip, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 8));
            }
        }
        return box;
    }

    /** Full-width assistant card shell with compact header copy icon. */
    static LinearLayout buildAssistantCardShell(
            BaseActivity a, String speaker, String when, String copyPayload, boolean live, Host host) {
        LinearLayout card = Ui.column(a);
        int border = live
                ? ColorUtils.setAlphaComponent(Ui.accent(a), Ui.isDark(a) ? 115 : 85)
                : Ui.border(a);
        card.setBackground(Ui.roundedCorners(Ui.cardColor(a), border, a, 4, 12, 12, 12));
        card.setPadding(dp(a, 11), dp(a, 8), dp(a, 11), dp(a, 10));

        LinearLayout head = Ui.row(a);
        head.setGravity(Gravity.CENTER_VERTICAL);
        ImageView avatar = new ImageView(a);
        avatar.setImageDrawable(new SessionIcons(a, SPARKLES, Ui.accent(a), 12));
        avatar.setScaleType(ImageView.ScaleType.CENTER);
        avatar.setBackground(Ui.rounded(Ui.accentSoft(a), 0, a, 6));
        head.addView(avatar, Ui.margins(a, dp(a, 20), dp(a, 20), 0, 0, 6, 0));

        head.addView(Ui.oneLine(Ui.label(a, speaker, 12f, Ui.text(a), true)));
        head.addView(new View(a), Ui.lp(0, 1, 1));

        if (when != null && !when.isEmpty()) {
            TextView whenTv = Ui.label(a, when, 10.5f, live ? Ui.accent(a) : Ui.faint(a), live);
            head.addView(whenTv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 2, 0));
        }
        if (copyPayload != null && !copyPayload.isEmpty()) {
            head.addView(icon(a, COPY, a.getString(R.string.sw_copy), 13, () -> host.onCopyMessage(copyPayload)),
                    Ui.lp(dp(a, 28), dp(a, 26)));
        }
        card.addView(head, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 0, 0, 6));
        return card;
    }

    static View buildMessageView(
            BaseActivity a,
            JSONObject item,
            int index,
            AssistantLiveUi liveUi,
            Set<String> expandedHistorySections,
            Host host) {
        boolean assistant = "assistant".equals(item.optString("role"));
        String body = item.optString("content");
        String when = Fmt.ago(a, item.optString("at"));
        JSONObject meta = item.optJSONObject("meta");
        if (!assistant) {
            return buildUserBubbleView(a, body, when, meta, host);
        }
        LinearLayout group = Ui.column(a);
        group.setLayoutParams(Ui.lp(Ui.MATCH, Ui.WRAP));
        String rawId = item.isNull("id") ? "" : item.optString("id", "").trim();
        String msgId = (!rawId.isEmpty() && !"0".equals(rawId))
                ? rawId
                : (item.optString("at", "") + "#" + index);
        String reasoning = meta == null ? "" : meta.optString("reasoning");
        JSONArray tools = item.optJSONArray("tools");
        boolean hasReasoning = !reasoning.trim().isEmpty();
        boolean hasTools = tools != null && tools.length() > 0;
        boolean interrupted = meta != null && meta.optBoolean("interrupted", false);
        String error = meta == null ? "" : meta.optString("error");

        if (liveUi != null && hasReasoning) {
            liveUi.addCompletedReasoningSection(group, reasoning, msgId + ":reasoning", expandedHistorySections);
        }
        if (liveUi != null && hasTools) {
            liveUi.addCompletedToolsSection(group, tools, a.session.projectId, msgId + ":tools", expandedHistorySections);
        }

        boolean needCard = !body.isEmpty() || interrupted || !error.isEmpty() || (!hasReasoning && !hasTools);
        if (!needCard) return group;

        String who = a.getString(R.string.web_assistant);
        String speaker = meta != null && !meta.optString("harness").isEmpty() ? meta.optString("harness") : who;
        AssistantWindowPolicy.SanitizedBody safeBody = AssistantWindowPolicy.sanitizeForDisplay(body, false);
        LinearLayout card = buildAssistantCardShell(a, speaker, when, safeBody.text, false, host);

        if (!safeBody.text.isEmpty()) {
            final String normalized = SimpleSearchActivity.normalizeAiMarkdown(safeBody.text);
            // Single-pass native Markdown in chat timeline (zero inline WebView inflation during entry/scroll).
            card.addView(MarkdownView.renderNative(a, normalized, Links.opener(a)));
            if (safeBody.wasGuarded()) {
                boolean zh = AutoApprovalUi.isZh(a);
                int kb = Math.max(1, (safeBody.originalChars + 511) / 1024);
                String note = safeBody.collapsedRepeats > 0
                        ? (zh ? ("已自动折叠 " + safeBody.collapsedRepeats + " 处重复内容（原文约 " + kb + "K 字符）以防止卡顿")
                                : ("Collapsed " + safeBody.collapsedRepeats + " repeated lines (" + kb + "K chars) to prevent UI freeze"))
                        : (zh ? ("消息过长（原文约 " + kb + "K 字符），已安全节选展示以防止卡顿")
                                : ("Message truncated from " + kb + "K chars to keep chat responsive"));
                TextView guardTv = Ui.label(a, note, 11.5f, Ui.warn(a), false);
                guardTv.setBackground(Ui.rounded(Ui.warnSoft(a), Ui.warn(a), a, 8));
                guardTv.setPadding(dp(a, 9), dp(a, 5), dp(a, 9), dp(a, 5));
                card.addView(guardTv, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
            }
            if (AssistantWindowPolicy.hasRichDiagramOrDisplayMath(normalized)) {
                TextView richBtn = Ui.mediumLabel(a, a.getString(R.string.assistant_view_rich_preview),
                        11.5f, Ui.accent(a));
                richBtn.setBackground(Ui.rounded(Ui.accentSoft(a),
                        ColorUtils.setAlphaComponent(Ui.accent(a), 72), a, 999));
                richBtn.setPadding(dp(a, 11), dp(a, 4), dp(a, 11), dp(a, 4));
                Ui.clickable(richBtn, v -> RichDocumentView.showMarkdownSheet(
                        a, normalized, Links.opener(a)));
                card.addView(richBtn, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 7, 0, 0));
            }
        }
        if (interrupted) {
            TextView stopped = Ui.label(a, a.getString(R.string.assistant_stopped_badge), 11f, Ui.muted(a), true);
            stopped.setBackground(Ui.rounded(Ui.color(a, R.color.ark_secondary_bg), Ui.border(a), a, 999));
            stopped.setPadding(dp(a, 9), dp(a, 3), dp(a, 9), dp(a, 3));
            card.addView(stopped, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 7, 0, 0));
        }
        if (!error.isEmpty()) {
            TextView err = Ui.body(a, error);
            err.setTextColor(Ui.danger(a));
            err.setTextSize(12.5f);
            err.setBackground(Ui.rounded(Ui.dangerSoft(a), Ui.danger(a), a, 8));
            err.setPadding(dp(a, 9), dp(a, 6), dp(a, 9), dp(a, 6));
            card.addView(err, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 0));
        }
        group.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 3, 0, 6));
        return group;
    }

    private static LinearLayout buildUserBubbleView(
            BaseActivity a, String text, String when, JSONObject meta, Host host) {
        LinearLayout article = Ui.column(a);
        article.setGravity(Gravity.END);
        article.setLayoutParams(Ui.margins(a, Ui.MATCH, Ui.WRAP, 28, 3, 0, 4));

        int accentStroke = ColorUtils.setAlphaComponent(Ui.accent(a), 64);
        LinearLayout bubble = Ui.column(a);
        bubble.setBackground(Ui.roundedCorners(Ui.accentSoft(a), accentStroke, a, 14, 4, 14, 14));
        bubble.setPadding(dp(a, 11), dp(a, 8), dp(a, 11), dp(a, 8));

        if (meta != null && meta.optBoolean("steer", false)) {
            TextView steerBadge = Ui.label(a, a.getString(R.string.assistant_steer_badge), 10.5f, Ui.accent(a), true);
            steerBadge.setBackground(Ui.rounded(ColorUtils.setAlphaComponent(Ui.accent(a), 38), 0, a, 6));
            steerBadge.setPadding(dp(a, 6), dp(a, 2), dp(a, 6), dp(a, 2));
            bubble.addView(steerBadge, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 0, 5));
        }

        List<AssistantAttachments.MetaItem> atts = AssistantAttachments.parseMeta(meta);
        if (!atts.isEmpty()) {
            renderMessageAttachments(a, bubble, atts);
        }

        if (text != null && !text.isEmpty()) {
            TextView body = Ui.label(a, text, 13.5f, Ui.text(a), false);
            body.setTextIsSelectable(true);
            body.setLineSpacing(0, 1.3f);
            bubble.addView(body);
        }
        article.addView(bubble, Ui.lp(Ui.WRAP, Ui.WRAP));

        LinearLayout footer = Ui.row(a);
        footer.setGravity(Gravity.CENTER_VERTICAL);
        if (when != null && !when.isEmpty()) {
            footer.addView(Ui.label(a, when, 10.5f, Ui.faint(a), false),
                    Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 2, 0));
        }
        if (text != null && !text.isEmpty()) {
            footer.addView(icon(a, COPY, a.getString(R.string.sw_copy), 13, () -> host.onCopyMessage(text)),
                    Ui.lp(dp(a, 30), dp(a, 28)));
            if (host.canRefillPrompt()) {
                footer.addView(icon(a, EDIT, a.getString(R.string.sw_refill), 13, () -> host.onRefillPrompt(text)),
                        Ui.lp(dp(a, 30), dp(a, 28)));
            }
        }
        article.addView(footer, Ui.lp(Ui.WRAP, Ui.WRAP));
        return article;
    }

    private static void renderMessageAttachments(
            BaseActivity a, LinearLayout bubble, List<AssistantAttachments.MetaItem> atts) {
        HorizontalScrollView hsv = new HorizontalScrollView(a);
        hsv.setHorizontalScrollBarEnabled(false);
        LinearLayout row = Ui.row(a);
        row.setGravity(Gravity.CENTER_VERTICAL);
        for (AssistantAttachments.MetaItem item : atts) {
            if (item.isImage() && !item.rawUrl.isEmpty()) {
                final String fullUrl = Links.absolute(a, item.rawUrl);
                ImageView thumb = new ImageView(a);
                thumb.setScaleType(ImageView.ScaleType.CENTER_CROP);
                thumb.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
                thumb.setClipToOutline(true);
                thumb.setContentDescription(item.name);
                Images.load(a, a.api, a.session, fullUrl, dp(a, 160), thumb);
                Ui.clickable(thumb, com.masteryip.arkstudio.ui.Async.startClick(a, MediaActivity.intent(a, fullUrl, item.name, "image")));
                row.addView(thumb, Ui.margins(a, dp(a, 84), dp(a, 60), 0, 0, 6, 0));
            } else {
                LinearLayout chip = Ui.row(a);
                chip.setGravity(Gravity.CENTER_VERTICAL);
                chip.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 8));
                chip.setPadding(dp(a, 7), dp(a, 4), dp(a, 8), dp(a, 4));
                ImageView glyph = new ImageView(a);
                glyph.setImageDrawable(new SessionIcons(a, item.isImage() ? IMAGE : FILE, Ui.muted(a), 13));
                chip.addView(glyph, Ui.margins(a, dp(a, 15), dp(a, 15), 0, 0, 5, 0));
                String lbl = item.size > 0
                        ? (item.name + " · " + AssistantAttachments.formatSize(item.size))
                        : item.name;
                TextView tv = Ui.oneLine(Ui.label(a, lbl, 11f, Ui.text(a), false));
                tv.setMaxWidth(dp(a, 160));
                chip.addView(tv, Ui.lp(Ui.WRAP, Ui.WRAP));
                if (!item.rawUrl.isEmpty()) {
                    final String fullUrl = Links.absolute(a, item.rawUrl);
                    final String ext = com.masteryip.arkstudio.model.PdfRouting.extractExtensionHint(
                            item.name, item.name, item.rawUrl, item.mime);
                    final String resolvedKind = com.masteryip.arkstudio.model.MediaFormat.isPdfHint(
                            item.mime, item.name, ext) ? "pdf" : item.kind;
                    final String projScope = a.activeMediaProjectId();
                    Runnable openDoc = () -> FeedReadStateResolver.openNonMediaAttachment(
                            a, fullUrl, item.name, item.name, resolvedKind, ext, projScope);
                    Ui.clickable(chip, com.masteryip.arkstudio.ui.Async.click(openDoc));
                    MediaMenu.attach(a, chip, fullUrl, item.name, resolvedKind,
                            MediaDownload.extractMediaRef(fullUrl), true, openDoc, null, projScope);
                }
                row.addView(chip, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 6, 0));
            }
        }
        hsv.addView(row, Ui.lp(Ui.WRAP, Ui.WRAP));
        bubble.addView(hsv, Ui.margins(a, Ui.WRAP, Ui.WRAP, 0, 0, 0, 6));
    }
}
