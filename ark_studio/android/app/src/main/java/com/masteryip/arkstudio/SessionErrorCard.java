/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.view.Gravity;
import android.view.View;
import android.widget.LinearLayout;
import android.widget.TextView;

import androidx.core.graphics.ColorUtils;

import com.masteryip.arkstudio.ui.Ui;

/**
 * Renders session error blocks with automatic folding for ultra-long payloads so giant
 * stack traces or JSON dumps never blow up ScrollView layout height or trigger focus jumps.
 */
final class SessionErrorCard {
    static final int MAX_COLLAPSED_LINES = 8;
    static final int MAX_COLLAPSED_CHARS = 500;
    static final int MAX_RENDER_CHARS = 8000;

    static final class Preview {
        final String fullText;
        final String collapsedText;
        final String expandedText;
        final boolean collapsible;
        final boolean expandedTruncated;
        final int totalLines;
        final int totalChars;

        Preview(String fullText, String collapsedText, String expandedText,
                boolean collapsible, boolean expandedTruncated,
                int totalLines, int totalChars) {
            this.fullText = fullText;
            this.collapsedText = collapsedText;
            this.expandedText = expandedText;
            this.collapsible = collapsible;
            this.expandedTruncated = expandedTruncated;
            this.totalLines = totalLines;
            this.totalChars = totalChars;
        }
    }

    private SessionErrorCard() {}

    static String expandKey(String blockKey) {
        return "err:" + (blockKey == null ? "" : blockKey);
    }

    static Preview analyze(String rawText) {
        String full = rawText == null ? "" : rawText;
        int totalChars = full.length();
        int totalLines = countLines(full);
        boolean collapsible = totalLines > MAX_COLLAPSED_LINES || totalChars > MAX_COLLAPSED_CHARS;
        if (!collapsible) {
            return new Preview(full, full, full, false, false, totalLines, totalChars);
        }

        int lineCut = findNthNewline(full, MAX_COLLAPSED_LINES);
        int cut = lineCut >= 0 ? Math.min(lineCut, MAX_COLLAPSED_CHARS) : Math.min(totalChars, MAX_COLLAPSED_CHARS);
        cut = safeCut(full, cut);
        String collapsedHead = trimTrailingWhitespace(full.substring(0, cut));
        String collapsed = collapsedHead + "…";

        boolean expandedTruncated = totalChars > MAX_RENDER_CHARS;
        String expanded;
        if (expandedTruncated) {
            int renderCut = safeCut(full, MAX_RENDER_CHARS);
            expanded = trimTrailingWhitespace(full.substring(0, renderCut)) + "\n…";
        } else {
            expanded = full;
        }
        return new Preview(full, collapsed, expanded, true, expandedTruncated, totalLines, totalChars);
    }

    private static int countLines(String text) {
        if (text.isEmpty()) return 0;
        int lines = 1;
        for (int i = 0; i < text.length(); i++) {
            if (text.charAt(i) == '\n') lines++;
        }
        return lines;
    }

    private static int findNthNewline(String text, int n) {
        int seen = 0;
        for (int i = 0; i < text.length(); i++) {
            if (text.charAt(i) == '\n') {
                seen++;
                if (seen == n) return i;
            }
        }
        return -1;
    }

    private static int safeCut(String text, int index) {
        int cut = Math.max(0, Math.min(index, text.length()));
        if (cut > 0 && cut < text.length() && Character.isHighSurrogate(text.charAt(cut - 1))) {
            cut--;
        }
        return cut;
    }

    private static String trimTrailingWhitespace(String s) {
        int end = s.length();
        while (end > 0 && Character.isWhitespace(s.charAt(end - 1))) {
            end--;
        }
        return s.substring(0, end);
    }

    static View build(RunActivity host, String rawText,
                      boolean expanded, Runnable onToggle) {
        Preview preview = analyze(rawText);
        int danger = Ui.danger(host);
        int dangerSoft = Ui.dangerSoft(host);
        if (!preview.collapsible) {
            TextView error = Ui.body(host, preview.fullText);
            error.setTextColor(danger);
            error.setTextSize(13);
            error.setTextIsSelectable(true);
            error.setBackground(Ui.rounded(dangerSoft, danger, host, 10));
            error.setPadding(Ui.dp(host, 11), Ui.dp(host, 8), Ui.dp(host, 11), Ui.dp(host, 8));
            error.setLayoutParams(Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
            return error;
        }

        LinearLayout card = Ui.column(host);
        card.setBackground(Ui.rounded(dangerSoft, danger, host, 10));
        card.setPadding(Ui.dp(host, 11), Ui.dp(host, 8), Ui.dp(host, 11), Ui.dp(host, 7));
        card.setLayoutParams(Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));

        TextView body = Ui.body(host, expanded ? preview.expandedText : preview.collapsedText);
        body.setTextColor(danger);
        body.setTextSize(13);
        body.setTextIsSelectable(true);
        card.addView(body, Ui.lp(Ui.MATCH, Ui.WRAP));

        if (expanded && preview.expandedTruncated) {
            TextView notice = Ui.label(host,
                    host.getString(R.string.sw_error_truncated, MAX_RENDER_CHARS),
                    11f, Ui.muted(host), false);
            card.addView(notice, Ui.margins(host, Ui.MATCH, Ui.WRAP, 0, 4, 0, 0));
        }

        LinearLayout actions = Ui.row(host);
        actions.setGravity(Gravity.CENTER_VERTICAL);
        actions.setPadding(0, Ui.dp(host, 6), 0, 0);

        int stroke = ColorUtils.setAlphaComponent(danger, Ui.isDark(host) ? 140 : 110);
        int toggleRes = expanded ? R.string.simple_comment_collapse_body : R.string.simple_comment_expand_body;
        TextView toggleBtn = Ui.mediumLabel(host, host.getString(toggleRes), 11.5f, danger);
        toggleBtn.setGravity(Gravity.CENTER);
        toggleBtn.setMinHeight(Ui.dp(host, 36));
        toggleBtn.setBackground(Ui.rounded(Ui.cardColor(host), stroke, host, 999));
        toggleBtn.setPadding(Ui.dp(host, 10), Ui.dp(host, 4), Ui.dp(host, 10), Ui.dp(host, 4));
        Ui.clickable(toggleBtn, com.masteryip.arkstudio.ui.Async.click(onToggle));
        actions.addView(toggleBtn, Ui.margins(host, Ui.WRAP, Ui.WRAP, 0, 0, 8, 0));

        TextView meta = Ui.oneLine(Ui.label(host,
                host.getString(R.string.sw_error_summary, preview.totalLines, preview.totalChars),
                11f, Ui.muted(host), false));
        actions.addView(meta, Ui.lp(0, Ui.WRAP, 1));

        TextView copyBtn = Ui.mediumLabel(host, host.getString(android.R.string.copy), 11.5f, Ui.text(host));
        copyBtn.setGravity(Gravity.CENTER);
        copyBtn.setMinHeight(Ui.dp(host, 36));
        copyBtn.setContentDescription(host.getString(R.string.sw_copy));
        copyBtn.setBackground(Ui.rounded(Ui.cardColor(host), Ui.border(host), host, 999));
        copyBtn.setPadding(Ui.dp(host, 10), Ui.dp(host, 4), Ui.dp(host, 10), Ui.dp(host, 4));
        Ui.clickable(copyBtn, v -> {
            host.copyText(preview.fullText);
            if (preview.fullText.length() <= RunActivity.MAX_CLIPBOARD_CHARS) {
                host.toast(host.getString(android.R.string.copy));
            }
        });
        actions.addView(copyBtn, Ui.margins(host, Ui.WRAP, Ui.WRAP, 8, 0, 0, 0));

        card.addView(actions, Ui.lp(Ui.MATCH, Ui.WRAP));
        return card;
    }
}
