package com.masteryip.arkstudio;

import android.graphics.Typeface;
import android.text.method.LinkMovementMethod;
import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.LinearLayout;
import android.widget.TableLayout;
import android.widget.TableRow;
import android.widget.TextView;

import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.ui.MarkdownView;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;

/**
 * Session-specific native rich typography aligned with the web's {@code .sw-msg-body .rich}:
 * HarmonyOS Sans hierarchy, tinted inline code, theme-aware syntax highlighting, colored diffs,
 * accented quotes/lists, and true multi-column scrollable tables.
 */
final class SessionProse {
    private final RunActivity a;
    private final float baseSizeSp;
    private final int baseColor;

    SessionProse(RunActivity activity) {
        this(activity, 13.5f, Ui.text(activity));
    }

    SessionProse(RunActivity activity, float baseSizeSp, int baseColor) {
        this.a = activity;
        this.baseSizeSp = baseSizeSp;
        this.baseColor = baseColor;
    }

    private int dp(int value) {
        return Ui.dp(a, value);
    }

    private TextView inline(Markdown.Inline text, float size, boolean bold, int color) {
        TextView v =
                Ui.label(
                        a,
                        MarkdownView.spanned(a, text, href -> Links.open(a, href)),
                        size,
                        color,
                        bold);
        v.setTextIsSelectable(true);
        v.setMovementMethod(LinkMovementMethod.getInstance());
        v.setIncludeFontPadding(false);
        v.setLineSpacing(0, 1.32f);
        return v;
    }

    LinearLayout render(String text, boolean streaming) {
        LinearLayout column = Ui.column(a);
        if (!streaming) {
            View rich = MarkdownView.renderRich(a, text, href -> Links.open(a, href));
            if (rich != null) {
                column.addView(rich, Ui.lp(Ui.MATCH, Ui.WRAP));
                return column;
            }
        }
        List<Markdown.Block> blocks = Markdown.parse(text);
        for (int i = 0; i < blocks.size(); i++) {
            Markdown.Block block = blocks.get(i);
            boolean last = i == blocks.size() - 1,
                    previousList = i > 0 && blocks.get(i - 1).kind == Markdown.Kind.LIST_ITEM;
            View view;
            int before = 0, after = 0;
            switch (block.kind) {
                case HEADING: {
                    float size = block.level == 1
                            ? baseSizeSp + 4f
                            : block.level == 2
                                    ? baseSizeSp + 2f
                                    : block.level == 3 ? baseSizeSp + 1f : baseSizeSp;
                    LinearLayout headingWrap = Ui.column(a);
                    TextView h = inline(block.inline, size, true, Ui.text(a));
                    h.setLetterSpacing(-0.012f);
                    headingWrap.addView(h);
                    if (block.level <= 2) {
                        View rule = Ui.divider(a);
                        headingWrap.addView(rule, Ui.margins(a, Ui.MATCH, Math.max(1, dp(1) / 2), 0, 4, 0, 0));
                    }
                    view = headingWrap;
                    before = i == 0 ? 0 : 8;
                    after = 5;
                    break;
                }
                case CODE:
                    view = code(block);
                    before = 4;
                    after = 7;
                    break;
                case TABLE:
                    view = table(block.raw);
                    before = 4;
                    after = 7;
                    break;
                case IMAGE:
                    view = image(block);
                    before = 4;
                    after = 7;
                    break;
                case LIST_ITEM: {
                    LinearLayout row = Ui.row(a);
                    row.setGravity(Gravity.TOP);
                    row.setPadding(dp(2 + 14 * block.level), 0, 0, 0);
                    int markerColor = "☑".equals(block.marker)
                            ? Ui.ok(a)
                            : "•".equals(block.marker) ? Ui.accent(a) : Ui.muted(a);
                    boolean boldMarker = "•".equals(block.marker) || "☑".equals(block.marker);
                    TextView marker = Ui.label(a, block.marker, baseSizeSp, markerColor, boldMarker);
                    if (!boldMarker) marker.setTypeface(Ui.medium(a));
                    row.addView(marker, Ui.lp(dp(18), Ui.WRAP));
                    row.addView(inline(block.inline, baseSizeSp, false, baseColor), Ui.lp(0, Ui.WRAP, 1));
                    view = row;
                    before = previousList ? 2 : 3;
                    after = 2;
                    break;
                }
                case QUOTE: {
                    LinearLayout row = Ui.row(a);
                    row.setBackground(Ui.rounded(Ui.color(a, R.color.ark_secondary_bg), 0, a, 8));
                    row.setPadding(dp(8), dp(6), dp(10), dp(6));
                    View rule = new View(a);
                    rule.setBackground(Ui.rounded(Ui.accent(a), 0, a, 2));
                    row.addView(rule, Ui.lp(dp(3), Ui.MATCH));
                    row.addView(
                            inline(block.inline, baseSizeSp - 0.5f, false, Ui.muted(a)),
                            Ui.margins(a, 0, Ui.WRAP, 8, 0, 0, 0));
                    ((LinearLayout.LayoutParams) row.getChildAt(1).getLayoutParams()).weight = 1;
                    view = row;
                    before = 3;
                    after = 6;
                    break;
                }
                case RULE:
                    view = Ui.divider(a);
                    before = 6;
                    after = 6;
                    break;
                default:
                    view = inline(block.inline, baseSizeSp, false, baseColor);
                    after = 7;
            }
            column.addView(
                    view,
                    Ui.margins(
                            a,
                            Ui.MATCH,
                            block.kind == Markdown.Kind.RULE ? Math.max(1, dp(1)) : Ui.WRAP,
                            0,
                            before,
                            0,
                            last ? 0 : after));
        }
        if (streaming && !blocks.isEmpty()) {
            int last = blocks.size() - 1;
            Markdown.Kind kind = blocks.get(last).kind;
            View view = column.getChildAt(last);
            if (kind == Markdown.Kind.LIST_ITEM) view = ((LinearLayout) view).getChildAt(1);
            if (kind == Markdown.Kind.PARAGRAPH || kind == Markdown.Kind.LIST_ITEM) {
                TextView tail = (TextView) view;
                tail.setContentDescription(
                        tail.getText() + " · " + a.getString(R.string.sw_streaming));
                android.text.SpannableString dot = new android.text.SpannableString("  ●");
                dot.setSpan(
                        new android.text.style.RelativeSizeSpan(.63f),
                        0,
                        dot.length(),
                        android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                dot.setSpan(
                        new android.text.style.ForegroundColorSpan(Ui.accent(a)),
                        0,
                        dot.length(),
                        android.text.Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                tail.append(dot);
            }
        }
        return column;
    }

    private View code(Markdown.Block block) {
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 10));
        LinearLayout header = Ui.row(a);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(dp(10), dp(2), dp(6), dp(2));
        boolean hasLang = block.lang != null && !block.lang.isEmpty();
        TextView lang = Ui.label(
                a,
                hasLang ? block.lang.toUpperCase(java.util.Locale.ROOT) : a.getString(R.string.sw_code),
                10.5f,
                hasLang ? Ui.color(a, R.color.ark_link) : Ui.muted(a),
                true);
        lang.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
        header.addView(lang, Ui.lp(0, Ui.WRAP, 1));
        TextView copy = Ui.mediumLabel(a, a.getString(android.R.string.copy), 10.5f, Ui.muted(a));
        copy.setGravity(Gravity.CENTER);
        copy.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 5));
        copy.setPadding(dp(8), dp(2), dp(8), dp(2));
        copy.setContentDescription(a.getString(R.string.sw_copy_code));
        Ui.clickable(copy, v -> {
            a.copyText(block.raw);
            a.toast(a.getString(android.R.string.copy));
        });
        header.addView(copy, Ui.margins(a, Ui.WRAP, dp(24), 0, 3, 0, 3));
        box.addView(header);
        box.addView(Ui.divider(a));
        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        boolean isDiff = "diff".equals(block.lang) || "patch".equals(block.lang);
        CharSequence highlighted = isDiff
                ? SessionCode.highlightDiff(a, block.raw)
                : SessionCode.highlight(a, block.raw, block.lang);
        TextView code = Ui.label(a, highlighted, 12f, Ui.text(a), false);
        code.setTextIsSelectable(true);
        code.setTypeface(Typeface.MONOSPACE);
        code.setLineSpacing(0, 1.28f);
        code.setPadding(dp(11), dp(8), dp(11), dp(9));
        scroller.addView(code);
        box.addView(scroller);
        return box;
    }

    /** Splits one parsed table row into cells, handling both Markdown.parse's {@code │} and raw {@code |}. */
    static String[] tableCells(String line) {
        if (line == null) return new String[0];
        String trimmed = line.trim();
        if (trimmed.indexOf('│') >= 0 && trimmed.indexOf('|') < 0) {
            String[] cells = trimmed.split("\\s*│\\s*", -1);
            for (int i = 0; i < cells.length; i++) cells[i] = cells[i].trim();
            return cells;
        }
        if (trimmed.startsWith("|")) trimmed = trimmed.substring(1);
        if (trimmed.endsWith("|")) trimmed = trimmed.substring(0, trimmed.length() - 1);
        String[] cells = trimmed.split("(?<!\\\\)\\|", -1);
        for (int i = 0; i < cells.length; i++) cells[i] = cells[i].trim().replace("\\|", "|");
        return cells;
    }

    private View image(Markdown.Block block) {
        String caption = block.marker == null ? "" : block.marker;
        String href = block.raw == null ? "" : block.raw;
        String url = resolveImageUrl(href);
        if (url.isEmpty()) {
            String label = caption.isEmpty() ? a.getString(R.string.image) : caption;
            return inline(Markdown.inline("[" + label + "](" + href + ")"), baseSizeSp, false, baseColor);
        }
        LinearLayout figure = Ui.column(a);
        figure.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
        figure.setPadding(dp(6), dp(6), dp(6), dp(6));
        android.widget.ImageView preview = new android.widget.ImageView(a);
        preview.setAdjustViewBounds(true);
        preview.setMaxHeight(dp(200));
        preview.setScaleType(android.widget.ImageView.ScaleType.FIT_CENTER);
        preview.setContentDescription(caption.isEmpty() ? a.getString(R.string.image) : caption);
        figure.addView(preview, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (!caption.isEmpty()) {
            TextView cap = Ui.small(a, caption);
            cap.setPadding(dp(2), dp(4), dp(2), 0);
            figure.addView(cap);
        }
        com.masteryip.arkstudio.ui.Images.load(a, a.api, a.session, url, 1024, preview);
        Ui.clickable(figure, v -> a.startActivity(MediaActivity.intent(a, url, caption, "image")));
        String ref = href.matches("media:[0-9]{1,18}") ? href : MediaDownload.extractMediaRef(url);
        MediaMenu.attach(a, figure, url, caption, "image", ref, true,
                () -> a.startActivity(MediaActivity.intent(a, url, caption, "image")), null);
        return figure;
    }

    private String resolveImageUrl(String href) {
        if (href == null || href.isEmpty()) return "";
        if (href.matches("media:[0-9]{1,18}")) {
            return Links.absolute(a, "/api/media/" + href.substring(6) + "/raw");
        }
        if (href.startsWith("/") || href.startsWith("http://") || href.startsWith("https://")) {
            return Links.absolute(a, href);
        }
        return "";
    }

    private View table(String raw) {
        HorizontalScrollView scroller = new HorizontalScrollView(a);
        scroller.setHorizontalScrollBarEnabled(false);
        scroller.setFillViewport(true);
        scroller.setBackground(Ui.rounded(Ui.cardColor(a), Ui.border(a), a, 8));
        scroller.setClipToOutline(true);
        TableLayout table = new TableLayout(a);
        table.setStretchAllColumns(true);
        scroller.addView(table, new android.widget.FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        String[] rows = raw.split("\\n");
        int rowIndex = 0;
        int maxCols = 0;
        for (int i = 0; i < rows.length; i++) {
            String line = rows[i].trim();
            if (line.isEmpty()) continue;
            if (i == 1 && line.matches("[\\s|:\\-│]+")) continue;
            TableRow row = new TableRow(a);
            boolean header = rowIndex == 0;
            int bg = header
                    ? Ui.codeBg(a)
                    : (rowIndex % 2 == 0 ? Ui.color(a, R.color.ark_secondary_bg) : Ui.cardColor(a));
            String[] cells = tableCells(line);
            if (cells.length > maxCols) maxCols = cells.length;
            for (String cell : cells) {
                TextView text = inline(Markdown.inline(cell), 12.5f, header, Ui.text(a));
                text.setBackground(Ui.rounded(bg, Ui.border(a), a, 0));
                text.setPadding(dp(9), dp(5), dp(9), dp(5));
                row.addView(text, new TableRow.LayoutParams(Ui.WRAP, Ui.MATCH));
            }
            table.addView(row);
            rowIndex++;
        }
        if (maxCols > 0 && maxCols <= 3) {
            table.setShrinkAllColumns(true);
        }
        return scroller;
    }
}
