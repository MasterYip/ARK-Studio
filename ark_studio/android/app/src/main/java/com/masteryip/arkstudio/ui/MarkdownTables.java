/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.Context;
import android.view.Gravity;
import android.view.View;
import android.widget.FrameLayout;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.model.Markdown;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.List;
import java.util.function.Consumer;
import java.util.function.Function;

/**
 * Pure-Java GFM table parser, responsive column layout calculator, and native Android renderer.
 *
 * <p>Avoids {@code HorizontalScrollView + TableLayout} measurement bugs by rendering compact tables
 * (&le; 3 columns without excessively wide unbreakable tokens) as full-width proportional
 * {@link LinearLayout} rows with exact weighted column widths, and rendering wide tables
 * (&ge; 4 columns or oversized unbreakable tokens) inside a scrollable container with visible
 * scrollbars, fading edges, and fixed per-column dp widths.
 */
public final class MarkdownTables {
    /** Marker used by prose styling passes to leave table typography untouched. */
    public static final String TABLE_TAG = "ark.markdown.table";

    private static final int UNBREAKABLE_TOKEN_SCROLL_THRESHOLD = 32;
    private static final float FLOOR_2_COLS = 0.24f;
    private static final float FLOOR_3_COLS = 0.20f;
    private static final int WIDE_COL_MIN_DP = 76;
    private static final int WIDE_COL_MAX_DP = 210;

    private MarkdownTables() {
    }

    public enum Align {
        LEFT,
        CENTER,
        RIGHT
    }

    public static final class ParsedTable {
        public final List<String> headers;
        public final List<List<String>> rows;
        public final List<Align> alignments;
        public final int colCount;

        public ParsedTable(List<String> headers, List<List<String>> rows, List<Align> alignments, int colCount) {
            this.headers = Collections.unmodifiableList(headers);
            List<List<String>> frozenRows = new ArrayList<>(rows.size());
            for (List<String> row : rows) {
                frozenRows.add(Collections.unmodifiableList(row));
            }
            this.rows = Collections.unmodifiableList(frozenRows);
            this.alignments = Collections.unmodifiableList(alignments);
            this.colCount = colCount;
        }
    }

    /**
     * Splits a single table row into trimmed cell strings.
     * Supports both GFM {@code |} rows (respecting {@code \|} escapes and backtick spans)
     * and legacy {@code │}-delimited rows.
     */
    public static String[] splitCells(String line) {
        return Markdown.splitTableCells(line);
    }

    /** Returns true when {@code line} is a valid GFM table delimiter row (e.g. {@code | :--- | :---: | ---: |}). */
    public static boolean isDelimiterRow(String line) {
        if (Markdown.isTableDelimiterRow(line)) return true;
        if (line == null) return false;
        String trimmed = line.trim();
        if (trimmed.indexOf('│') < 0 || trimmed.indexOf('-') < 0) return false;
        String[] cells = splitCells(trimmed);
        if (cells.length == 0) return false;
        for (String cell : cells) {
            if (!isDelimiterCell(cell)) return false;
        }
        return true;
    }

    private static boolean isDelimiterCell(String cell) {
        if (cell == null || cell.isEmpty()) return false;
        int start = cell.charAt(0) == ':' ? 1 : 0;
        int end = cell.charAt(cell.length() - 1) == ':' ? cell.length() - 1 : cell.length();
        if (end <= start) return false;
        for (int i = start; i < end; i++) {
            if (cell.charAt(i) != '-') return false;
        }
        return true;
    }

    /** Extracts column alignments from a GFM delimiter row, defaulting to {@link Align#LEFT}. */
    public static Align[] parseAlignments(String line, int cols) {
        int count = Math.max(0, cols);
        Align[] result = new Align[count];
        Arrays.fill(result, Align.LEFT);
        if (count == 0 || !isDelimiterRow(line)) return result;
        String[] cells = splitCells(line);
        int limit = Math.min(count, cells.length);
        for (int i = 0; i < limit; i++) {
            String cell = cells[i];
            boolean left = cell.startsWith(":");
            boolean right = cell.endsWith(":");
            if (left && right) {
                result[i] = Align.CENTER;
            } else if (right) {
                result[i] = Align.RIGHT;
            } else {
                result[i] = Align.LEFT;
            }
        }
        return result;
    }

    /** Parses raw GFM (or legacy {@code │}-joined) table text into a rectangular {@link ParsedTable}. */
    public static ParsedTable parse(String raw) {
        if (raw == null || raw.trim().isEmpty()) {
            return new ParsedTable(Collections.emptyList(), Collections.emptyList(), Collections.emptyList(), 0);
        }
        String[] split = raw.replace("\r\n", "\n").replace('\r', '\n').split("\n", -1);
        List<String> lines = new ArrayList<>();
        for (String line : split) {
            String trimmed = line.trim();
            if (!trimmed.isEmpty()) lines.add(trimmed);
        }
        if (lines.isEmpty()) {
            return new ParsedTable(Collections.emptyList(), Collections.emptyList(), Collections.emptyList(), 0);
        }

        String[] rawHeaders = splitCells(lines.get(0));
        String delimiterLine = null;
        int bodyStart = 1;
        if (lines.size() > 1 && isDelimiterRow(lines.get(1))) {
            delimiterLine = lines.get(1);
            bodyStart = 2;
        }

        List<String[]> rawBodyRows = new ArrayList<>();
        int colCount = rawHeaders.length;
        for (int i = bodyStart; i < lines.size(); i++) {
            String[] cells = splitCells(lines.get(i));
            if (cells.length > colCount) colCount = cells.length;
            rawBodyRows.add(cells);
        }
        if (colCount == 0) {
            return new ParsedTable(Collections.emptyList(), Collections.emptyList(), Collections.emptyList(), 0);
        }

        List<String> headers = padRow(rawHeaders, colCount);
        List<List<String>> rows = new ArrayList<>(rawBodyRows.size());
        for (String[] rawRow : rawBodyRows) {
            rows.add(padRow(rawRow, colCount));
        }
        List<Align> alignments = Arrays.asList(parseAlignments(delimiterLine, colCount));
        return new ParsedTable(headers, rows, alignments, colCount);
    }

    private static List<String> padRow(String[] cells, int colCount) {
        List<String> row = new ArrayList<>(colCount);
        for (int i = 0; i < colCount; i++) {
            row.add(i < cells.length ? cells[i] : "");
        }
        return row;
    }

    /**
     * Returns true when the table should use horizontal scrolling with fixed per-column dp widths
     * instead of fitting to viewport width.
     */
    public static boolean shouldScrollHorizontally(ParsedTable table) {
        if (table == null || table.colCount <= 0) return false;
        if (table.colCount >= 4) return true;
        if (table.colCount == 3) {
            for (String header : table.headers) {
                if (maxUnbreakableRun(visibleText(header)) > UNBREAKABLE_TOKEN_SCROLL_THRESHOLD) {
                    return true;
                }
            }
            for (List<String> row : table.rows) {
                for (String cell : row) {
                    if (maxUnbreakableRun(visibleText(cell)) > UNBREAKABLE_TOKEN_SCROLL_THRESHOLD) {
                        return true;
                    }
                }
            }
        }
        return false;
    }

    /**
     * Computes proportional column weights summing to {@code 1.0f} for compact tables (&le; 3 cols).
     * Uses P90/header visual length (CJK ~1.8x, ASCII 1.0x) with logarithmic dampening and readable
     * minimum floors (&ge; 0.24f for 2 columns, &ge; 0.20f for 3 columns).
     */
    public static float[] compactColumnWeights(ParsedTable table) {
        if (table == null || table.colCount <= 0) return new float[0];
        int n = table.colCount;
        if (n == 1) return new float[]{1.0f};

        double[] scores = new double[n];
        for (int col = 0; col < n; col++) {
            float charLen = columnRepresentativeLength(table, col);
            scores[col] = Math.log1p(charLen);
        }

        float floor = n == 2 ? FLOOR_2_COLS : (n == 3 ? FLOOR_3_COLS : Math.min(FLOOR_3_COLS, 1.0f / n));
        boolean[] locked = new boolean[n];
        float[] weights = new float[n];
        while (true) {
            float remainingBudget = 1.0f;
            double freeScoreSum = 0.0;
            int freeCount = 0;
            for (int i = 0; i < n; i++) {
                if (locked[i]) {
                    remainingBudget -= floor;
                } else {
                    freeScoreSum += scores[i];
                    freeCount++;
                }
            }
            boolean newlyLocked = false;
            for (int i = 0; i < n; i++) {
                if (locked[i]) {
                    weights[i] = floor;
                } else {
                    float w = freeScoreSum > 0.0
                            ? (float) (remainingBudget * (scores[i] / freeScoreSum))
                            : (freeCount > 0 ? remainingBudget / freeCount : 0f);
                    if (w < floor) {
                        locked[i] = true;
                        weights[i] = floor;
                        newlyLocked = true;
                    } else {
                        weights[i] = w;
                    }
                }
            }
            if (!newlyLocked) break;
        }
        return weights;
    }

    /**
     * Computes per-column dp widths clamped to {@code [76, 210]} dp for wide horizontally-scrollable
     * tables so header and body columns stay cleanly aligned without extreme vertical voids.
     */
    public static int[] wideColumnWidthsDp(ParsedTable table) {
        if (table == null || table.colCount <= 0) return new int[0];
        int n = table.colCount;
        int[] widths = new int[n];
        for (int col = 0; col < n; col++) {
            float charLen = columnRepresentativeLength(table, col);
            int estimatedDp = Math.round(22f + charLen * 7.4f);
            widths[col] = Math.max(WIDE_COL_MIN_DP, Math.min(WIDE_COL_MAX_DP, estimatedDp));
        }
        return widths;
    }

    private static float columnRepresentativeLength(ParsedTable table, int col) {
        float headerLen = visualLength(col < table.headers.size() ? table.headers.get(col) : "");
        int rowCount = table.rows.size();
        float bodyP90 = 0f;
        if (rowCount > 0) {
            float[] bodyLengths = new float[rowCount];
            for (int r = 0; r < rowCount; r++) {
                List<String> row = table.rows.get(r);
                bodyLengths[r] = visualLength(col < row.size() ? row.get(col) : "");
            }
            Arrays.sort(bodyLengths);
            int p90Index = Math.max(0, Math.min(rowCount - 1, (int) Math.ceil(0.9 * rowCount) - 1));
            bodyP90 = bodyLengths[p90Index];
        }
        return Math.max(2.0f, Math.max(headerLen, bodyP90));
    }

    private static String visibleText(String cell) {
        if (cell == null || cell.isEmpty()) return "";
        return Markdown.inline(cell).text.trim();
    }

    static float visualLength(String cell) {
        String plain = visibleText(cell);
        float total = 0f;
        int i = 0;
        while (i < plain.length()) {
            int cp = plain.codePointAt(i);
            total += isWideChar(cp) ? 1.8f : 1.0f;
            i += Character.charCount(cp);
        }
        return total;
    }

    private static int maxUnbreakableRun(String text) {
        if (text == null || text.isEmpty()) return 0;
        int maxRun = 0;
        int current = 0;
        int i = 0;
        while (i < text.length()) {
            int cp = text.codePointAt(i);
            if (Character.isWhitespace(cp) || isWideChar(cp)) {
                current = 0;
            } else {
                current++;
                if (current > maxRun) maxRun = current;
            }
            i += Character.charCount(cp);
        }
        return maxRun;
    }

    private static boolean isWideChar(int cp) {
        return (cp >= 0x3000 && cp <= 0x303F)     // CJK symbols & punctuation
                || (cp >= 0x3040 && cp <= 0x30FF) // Hiragana & Katakana
                || (cp >= 0x3400 && cp <= 0x4DBF) // CJK Extension A
                || (cp >= 0x4E00 && cp <= 0x9FFF) // CJK Unified Ideographs
                || (cp >= 0xAC00 && cp <= 0xD7AF) // Hangul Syllables
                || (cp >= 0xF900 && cp <= 0xFAFF) // CJK Compatibility Ideographs
                || (cp >= 0xFF00 && cp <= 0xFFEF) // Fullwidth Forms
                || (cp >= 0x20000 && cp <= 0x2A6DF); // CJK Extension B
    }

    // -------------------------------------------------------------- Android View

    /**
     * Builds a native Android table view for raw GFM (or legacy {@code │}) table text.
     *
     * @param c               Android context
     * @param raw             raw table text (prefer {@link Markdown.Block#source} when present)
     * @param inlineFormatter formats each cell string into styled {@link CharSequence}
     * @param postBind        optional post-processing on each cell {@link TextView} (e.g. linkify)
     */
    public static View build(
            Context c,
            String raw,
            Function<String, CharSequence> inlineFormatter,
            Consumer<TextView> postBind) {
        ParsedTable table = parse(raw);
        if (table.colCount == 0) {
            LinearLayout empty = Ui.column(c);
            empty.setLayoutParams(Ui.lp(Ui.MATCH, 0));
            return empty;
        }

        int borderPx = Ui.hairline(c);
        int borderColor = Ui.border(c);
        int headerBg = Ui.codeBg(c);
        int cardBg = Ui.cardColor(c);
        int stripeBg = Ui.color(c, R.color.ark_secondary_bg);
        int padH = Ui.dp(c, 9);
        int padV = Ui.dp(c, 6);

        boolean wide = shouldScrollHorizontally(table);
        if (!wide) {
            float[] weights = compactColumnWeights(table);
            LinearLayout card = Ui.column(c);
            card.setTag(TABLE_TAG);
            card.setBackground(Ui.rounded(cardBg, borderColor, c, 8));
            card.setClipToOutline(true);
            card.setPadding(borderPx, borderPx, borderPx, borderPx);
            card.setLayoutParams(Ui.lp(Ui.MATCH, Ui.WRAP));

            addCompactRow(c, card, table.headers, table.alignments, weights, true,
                    headerBg, borderColor, borderPx, padH, padV, inlineFormatter, postBind);
            for (int r = 0; r < table.rows.size(); r++) {
                addHorizontalDivider(c, card, borderColor, borderPx);
                int rowBg = (r % 2 == 1) ? stripeBg : cardBg;
                addCompactRow(c, card, table.rows.get(r), table.alignments, weights, false,
                        rowBg, borderColor, borderPx, padH, padV, inlineFormatter, postBind);
            }
            return card;
        }

        int[] colWidthsDp = wideColumnWidthsDp(table);
        int[] colWidthsPx = new int[colWidthsDp.length];
        for (int i = 0; i < colWidthsDp.length; i++) {
            colWidthsPx[i] = Ui.dp(c, colWidthsDp[i]);
        }

        HorizontalScrollView scroller = new HorizontalScrollView(c);
        scroller.setTag(TABLE_TAG);
        scroller.setHorizontalScrollBarEnabled(true);
        scroller.setScrollbarFadingEnabled(false);
        scroller.setHorizontalFadingEdgeEnabled(true);
        scroller.setFadingEdgeLength(Ui.dp(c, 16));
        scroller.setFillViewport(false);
        scroller.setBackground(Ui.rounded(cardBg, borderColor, c, 8));
        scroller.setClipToOutline(true);
        scroller.setPadding(borderPx, borderPx, borderPx, borderPx);
        scroller.setLayoutParams(Ui.lp(Ui.MATCH, Ui.WRAP));

        LinearLayout tableLayout = Ui.column(c);
        scroller.addView(tableLayout, new FrameLayout.LayoutParams(Ui.WRAP, Ui.WRAP));

        addWideRow(c, tableLayout, table.headers, table.alignments, colWidthsPx, true,
                headerBg, borderColor, borderPx, padH, padV, inlineFormatter, postBind);
        for (int r = 0; r < table.rows.size(); r++) {
            addHorizontalDivider(c, tableLayout, borderColor, borderPx);
            int rowBg = (r % 2 == 1) ? stripeBg : cardBg;
            addWideRow(c, tableLayout, table.rows.get(r), table.alignments, colWidthsPx, false,
                    rowBg, borderColor, borderPx, padH, padV, inlineFormatter, postBind);
        }
        return scroller;
    }

    private static void addHorizontalDivider(Context c, LinearLayout parent, int color, int heightPx) {
        View divider = new View(c);
        divider.setBackgroundColor(color);
        parent.addView(divider, Ui.lp(Ui.MATCH, heightPx));
    }

    private static void addCompactRow(
            Context c,
            LinearLayout parent,
            List<String> cells,
            List<Align> alignments,
            float[] weights,
            boolean isHeader,
            int rowBg,
            int borderColor,
            int borderPx,
            int padH,
            int padV,
            Function<String, CharSequence> inlineFormatter,
            Consumer<TextView> postBind) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setBaselineAligned(false);
        row.setGravity(Gravity.TOP);
        row.setBackgroundColor(rowBg);

        for (int col = 0; col < weights.length; col++) {
            if (col > 0) {
                View vDiv = new View(c);
                vDiv.setBackgroundColor(borderColor);
                row.addView(vDiv, new LinearLayout.LayoutParams(borderPx, Ui.MATCH));
            }
            String value = col < cells.size() ? cells.get(col) : "";
            Align align = col < alignments.size() ? alignments.get(col) : Align.LEFT;
            TextView tv = buildCellView(c, value, align, isHeader, true, padH, padV, inlineFormatter, postBind);
            row.addView(tv, new LinearLayout.LayoutParams(0, Ui.WRAP, weights[col]));
        }
        parent.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
    }

    private static void addWideRow(
            Context c,
            LinearLayout parent,
            List<String> cells,
            List<Align> alignments,
            int[] colWidthsPx,
            boolean isHeader,
            int rowBg,
            int borderColor,
            int borderPx,
            int padH,
            int padV,
            Function<String, CharSequence> inlineFormatter,
            Consumer<TextView> postBind) {
        LinearLayout row = new LinearLayout(c);
        row.setOrientation(LinearLayout.HORIZONTAL);
        row.setBaselineAligned(false);
        row.setGravity(Gravity.TOP);
        row.setBackgroundColor(rowBg);

        for (int col = 0; col < colWidthsPx.length; col++) {
            if (col > 0) {
                View vDiv = new View(c);
                vDiv.setBackgroundColor(borderColor);
                row.addView(vDiv, new LinearLayout.LayoutParams(borderPx, Ui.MATCH));
            }
            String value = col < cells.size() ? cells.get(col) : "";
            Align align = col < alignments.size() ? alignments.get(col) : Align.LEFT;
            TextView tv = buildCellView(c, value, align, isHeader, false, padH, padV, inlineFormatter, postBind);
            row.addView(tv, new LinearLayout.LayoutParams(colWidthsPx[col], Ui.WRAP));
        }
        parent.addView(row, Ui.lp(Ui.WRAP, Ui.WRAP));
    }

    private static TextView buildCellView(
            Context c,
            String value,
            Align align,
            boolean isHeader,
            boolean selectable,
            int padH,
            int padV,
            Function<String, CharSequence> inlineFormatter,
            Consumer<TextView> postBind) {
        CharSequence text = inlineFormatter != null ? inlineFormatter.apply(value) : value;
        TextView tv = Ui.label(c, text, 12.5f, Ui.text(c), isHeader);
        tv.setLineSpacing(0, 1.25f);
        tv.setMinWidth(0);
        tv.setPadding(padH, padV, padH, padV);
        tv.setGravity(gravityFor(align));
        tv.setTextIsSelectable(selectable);
        if (postBind != null) postBind.accept(tv);
        return tv;
    }

    private static int gravityFor(Align align) {
        if (align == Align.CENTER) return Gravity.TOP | Gravity.CENTER_HORIZONTAL;
        if (align == Align.RIGHT) return Gravity.TOP | Gravity.END;
        return Gravity.TOP | Gravity.START;
    }
}
