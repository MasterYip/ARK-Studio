/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.ui;

import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.Context;
import android.graphics.Canvas;
import android.graphics.Paint;
import android.graphics.RectF;
import android.graphics.Typeface;
import android.text.SpannableString;
import android.text.Spanned;
import android.text.TextPaint;
import android.text.method.LinkMovementMethod;
import android.text.style.BackgroundColorSpan;
import android.text.style.ClickableSpan;
import android.text.style.ForegroundColorSpan;
import android.text.style.RelativeSizeSpan;
import android.text.style.ReplacementSpan;
import android.text.style.StrikethroughSpan;
import android.text.style.StyleSpan;
import android.text.style.TypefaceSpan;
import android.view.Gravity;
import android.view.View;
import android.widget.HorizontalScrollView;
import android.widget.ImageView;
import android.widget.LinearLayout;
import android.widget.TextView;
import android.widget.Toast;

import com.masteryip.arkstudio.R;
import com.masteryip.arkstudio.SessionCode;
import com.masteryip.arkstudio.model.Markdown;
import com.masteryip.arkstudio.model.ReviewNote;

import java.util.List;
import java.util.Locale;
import java.util.Map;

/**
 * Renders {@link Markdown} blocks as native views aligned with the desktop Web rich renderer:
 * rounded unit/media/anchor pill bubbles, inline image figures, true multi-column tables,
 * theme-aware syntax-highlighted code blocks, accented quotes/lists, and review anchors.
 */
public final class MarkdownView {
    /** Resolves relative links (e.g. {@code /api/media/3/raw}) and decides where they open. */
    public interface LinkHandler {
        void open(String href);
    }

    /** Optional loader for standalone inline Markdown images ({@code ![caption](media:123)}). */
    public interface ImageHandler {
        void load(String href, String caption, ImageView target);
    }

    /** Optional inline WebView renderer for Markdown containing LaTeX math or Mermaid diagrams. */
    public interface RichRenderer {
        View render(Context c, String source, LinkHandler links);
    }

    private static volatile RichRenderer richRenderer;

    public static void setRichRenderer(RichRenderer renderer) {
        richRenderer = renderer;
    }

    /** Returns an inline rich KaTeX/Mermaid view when available and needed, or {@code null}. */
    public static View renderRich(Context c, String source, LinkHandler links) {
        RichRenderer renderer = richRenderer;
        if (renderer == null || !Markdown.needsWebRender(source)) return null;
        return renderer.render(c, source, links);
    }

    private MarkdownView() {
    }

    /** Tag prefix of anchorable blocks (headings, "{#id}" paragraphs): {@code findViewWithTag(ANCHOR_TAG + id)}. */
    public static final String ANCHOR_TAG = "anchor:";

    public static LinearLayout render(Context c, String source, LinkHandler links) {
        return render(c, source, links, null);
    }

    public static LinearLayout render(Context c, String source, LinkHandler links, ImageHandler images) {
        LinearLayout column = Ui.column(c);
        View rich = renderRich(c, source, links);
        if (rich != null) {
            column.addView(rich, Ui.lp(Ui.MATCH, Ui.WRAP));
            return column;
        }
        return renderNative(c, source, links, images);
    }

    /**
     * Renders Markdown strictly with native Android views (skipping WebView rich rendering),
     * ideal for high-frequency streaming assistant output where recreating WebViews would flicker.
     */
    public static LinearLayout renderNative(Context c, String source, LinkHandler links) {
        return renderNative(c, source, links, null);
    }

    public static LinearLayout renderNative(Context c, String source, LinkHandler links, ImageHandler images) {
        LinearLayout column = Ui.column(c);
        List<Markdown.Block> blocks = Markdown.parse(source);
        Map<Integer, String> ids = ReviewNote.blockIds(blocks);
        for (int i = 0; i < blocks.size(); i++) {
            Markdown.Block block = blocks.get(i);
            View view = blockView(c, block, links, images, i == 0);
            String id = ids.get(i);
            if (id != null) {
                view.setTag(ANCHOR_TAG + id);
                // The "{#id}" marker is for anchors only; the web hides it too.
                if (block.inline != null && !ReviewNote.explicitId(block.inline.text).isEmpty()) {
                    TextView text = findPrimaryText(view);
                    if (text != null) {
                        CharSequence value = text.getText();
                        String plain = value.toString();
                        String kept = ReviewNote.withoutExplicitId(plain);
                        text.setText(value.subSequence(0, Math.min(kept.length(), value.length())));
                    }
                }
            }
            column.addView(view);
        }
        return column;
    }

    private static TextView findPrimaryText(View view) {
        if (view instanceof TextView) return (TextView) view;
        if (view instanceof LinearLayout && ((LinearLayout) view).getChildCount() > 0) {
            View first = ((LinearLayout) view).getChildAt(0);
            if (first instanceof TextView) return (TextView) first;
        }
        return null;
    }

    public static CharSequence spanned(Context c, Markdown.Inline inline, LinkHandler links) {
        SpannableString text = new SpannableString(inline.text);
        for (Markdown.Span span : inline.spans) {
            if (span.start < 0 || span.end > inline.text.length() || span.start >= span.end) continue;
            int flags = Spanned.SPAN_EXCLUSIVE_EXCLUSIVE;
            switch (span.type) {
                case Markdown.Span.BOLD:
                    text.setSpan(new StyleSpan(Typeface.BOLD), span.start, span.end, flags);
                    break;
                case Markdown.Span.ITALIC:
                    text.setSpan(new StyleSpan(Typeface.ITALIC), span.start, span.end, flags);
                    break;
                case Markdown.Span.STRIKE:
                    text.setSpan(new StrikethroughSpan(), span.start, span.end, flags);
                    break;
                case Markdown.Span.CODE:
                    text.setSpan(new TypefaceSpan("monospace"), span.start, span.end, flags);
                    text.setSpan(new ForegroundColorSpan(Ui.color(c, R.color.ark_link)), span.start, span.end, flags);
                    text.setSpan(new BackgroundColorSpan(Ui.codeBg(c)), span.start, span.end, flags);
                    text.setSpan(new RelativeSizeSpan(0.90f), span.start, span.end, flags);
                    break;
                case Markdown.Span.LINK: {
                    final String href = span.href;
                    String kind = Markdown.linkKind(href);
                    boolean pillKind = "unit".equals(kind) || "media".equals(kind)
                            || "anchor".equals(kind) || "session".equals(kind) || "file".equals(kind);
                    // Guard against very long link labels clipping off-screen inside non-wrapping ReplacementSpan
                    boolean pill = pillKind && (span.end - span.start) <= 26;
                    if (links != null) {
                        text.setSpan(new ClickableSpan() {
                            @Override
                            public void onClick(View widget) {
                                links.open(href);
                            }

                            @Override
                            public void updateDrawState(TextPaint ds) {
                                if (!pill) {
                                    ds.setColor(Ui.color(c, R.color.ark_link));
                                    ds.setUnderlineText(true);
                                } else {
                                    ds.setUnderlineText(false);
                                }
                            }
                        }, span.start, span.end, flags);
                    } else if (!pill) {
                        text.setSpan(new ForegroundColorSpan(Ui.color(c, R.color.ark_link)),
                                span.start, span.end, flags);
                    }
                    if (pill) {
                        int fill;
                        int fg;
                        int stroke;
                        boolean boldPill;
                        if ("unit".equals(kind)) {
                            fill = Ui.color(c, R.color.ark_btn);
                            fg = Ui.color(c, R.color.ark_btn_text);
                            stroke = androidx.core.graphics.ColorUtils.setAlphaComponent(Ui.accent(c), 50);
                            boldPill = true;
                        } else if ("media".equals(kind) || "anchor".equals(kind) || "session".equals(kind)) {
                            fill = Ui.accentSoft(c);
                            fg = Ui.color(c, R.color.ark_link);
                            stroke = androidx.core.graphics.ColorUtils.setAlphaComponent(Ui.accent(c), 42);
                            boldPill = false;
                        } else {
                            fill = Ui.codeBg(c);
                            fg = Ui.color(c, R.color.ark_link);
                            stroke = Ui.border(c);
                            boldPill = false;
                        }
                        String pillLabel = inline.text.substring(span.start, span.end);
                        if ("unit".equals(kind) && pillLabel.startsWith("unit:") && pillLabel.length() > 5) {
                            pillLabel = pillLabel.substring(5);
                        }
                        text.setSpan(new PillSpan(c, pillLabel, fill, stroke, fg, boldPill, "file".equals(kind)),
                                span.start, span.end, flags);
                    }
                    break;
                }
                default:
                    break;
            }
        }
        return text;
    }

    /**
     * Renders compact inline Markdown (bold, italic, strikethrough, inline code, unit/media pills,
     * and links) as a non-interactive {@link CharSequence} suitable for preview rows and folded
     * excerpts without swallowing parent click events.
     */
    public static CharSequence spannedPreview(Context c, String source) {
        if (source == null || source.trim().isEmpty()) return "";
        String normalized = normalizePreviewMarkdown(source);
        if (normalized.isEmpty()) return "";
        return spanned(c, Markdown.inline(normalized), null);
    }

    /** Single-line inline Markdown preview (collapses newlines to spaces for compact banners). */
    public static CharSequence spannedSingleLinePreview(Context c, String source) {
        if (source == null || source.trim().isEmpty()) return "";
        String normalized = normalizePreviewMarkdown(source).replace('\n', ' ').replaceAll("\\s{2,}", " ").trim();
        if (normalized.isEmpty()) return "";
        return spanned(c, Markdown.inline(normalized), null);
    }

    private static String normalizePreviewMarkdown(String source) {
        String[] rawLines = source.replace("\r\n", "\n").replace('\r', '\n').split("\n");
        StringBuilder out = new StringBuilder(source.length());
        boolean inFence = false;
        for (String raw : rawLines) {
            String trimmed = raw.trim();
            if (trimmed.startsWith("```") || trimmed.startsWith("~~~")) {
                inFence = !inFence;
                continue;
            }
            if (trimmed.isEmpty()) continue;
            String line = trimmed;
            if (!inFence) {
                line = line.replaceFirst("^#{1,6}\\s+", "");
                line = line.replaceFirst("^>+\\s*", "");
                line = line.replaceFirst("^[-*+]\\s+", "• ");
            }
            if (line.isEmpty()) continue;
            if (out.length() > 0) out.append('\n');
            out.append(line);
        }
        return out.toString().trim();
    }

    /**
     * Desktop-style rounded pill bubble for inline unit/media/anchor/file references.
     * Stores its own {@link #label} so Android's {@code SingleLineTransformationMethod} /
     * {@code TextUtils.ellipsize()} replacing spanned buffer chars with {@code \uFFFC} ([OBJ])
     * never corrupts the rendered pill text.
     */
    private static final class PillSpan extends ReplacementSpan {
        private final String label;
        private final int fill;
        private final int stroke;
        private final int textColor;
        private final float radiusPx;
        private final float padHPx;
        private final float padVPx;
        private final float marginHPx;
        private final float strokePx;
        private final Typeface typeface;
        private final float scale;

        PillSpan(Context c, String label, int fill, int stroke, int textColor, boolean bold, boolean mono) {
            this.label = label == null ? "" : label;
            this.fill = fill;
            this.stroke = stroke;
            this.textColor = textColor;
            this.radiusPx = Ui.dp(c, 999);
            this.padHPx = Ui.dp(c, 6);
            this.padVPx = Ui.dp(c, 1);
            this.marginHPx = Ui.dp(c, 2);
            this.strokePx = Math.max(1f, Ui.dp(c, 1) * 0.75f);
            this.typeface = mono ? Typeface.MONOSPACE : (bold ? Ui.bold(c) : Ui.medium(c));
            this.scale = mono ? 0.88f : 0.92f;
        }

        private Paint configure(Paint source) {
            Paint p = new Paint(source);
            p.setAntiAlias(true);
            p.setTextSize(source.getTextSize() * scale);
            p.setTypeface(typeface);
            p.setUnderlineText(false);
            return p;
        }

        private String drawLabel(CharSequence text, int start, int end) {
            if (!label.isEmpty()) return label;
            if (text == null || start < 0 || end > text.length() || start >= end) return "";
            return text.subSequence(start, end).toString().replace("\uFFFC", "");
        }

        @Override
        public int getSize(Paint paint, CharSequence text, int start, int end, Paint.FontMetricsInt fm) {
            Paint p = configure(paint);
            String s = drawLabel(text, start, end);
            return Math.round(p.measureText(s) + padHPx * 2 + marginHPx * 2);
        }

        @Override
        public void draw(Canvas canvas, CharSequence text, int start, int end,
                         float x, int top, int y, int bottom, Paint paint) {
            Paint tp = configure(paint);
            Paint.FontMetrics fm = tp.getFontMetrics();
            String s = drawLabel(text, start, end);
            float textWidth = tp.measureText(s);
            float left = x + marginHPx;
            float right = left + textWidth + padHPx * 2;
            float rectTop = Math.max(top, y + fm.ascent - padVPx);
            float rectBottom = Math.min(bottom, y + fm.descent + padVPx);
            float radius = Math.min(radiusPx, (rectBottom - rectTop) / 2f);
            RectF rect = new RectF(left, rectTop, right, rectBottom);

            Paint bg = new Paint(Paint.ANTI_ALIAS_FLAG);
            bg.setStyle(Paint.Style.FILL);
            bg.setColor(fill);
            canvas.drawRoundRect(rect, radius, radius, bg);

            if (stroke != 0) {
                Paint st = new Paint(Paint.ANTI_ALIAS_FLAG);
                st.setStyle(Paint.Style.STROKE);
                st.setStrokeWidth(strokePx);
                st.setColor(stroke);
                canvas.drawRoundRect(rect, radius, radius, st);
            }

            tp.setColor(textColor);
            canvas.drawText(s, left + padHPx, y, tp);
        }
    }

    private static View blockView(Context c, Markdown.Block block, LinkHandler links,
                                  ImageHandler images, boolean first) {
        switch (block.kind) {
            case HEADING: {
                float size = block.level <= 1 ? 18.5f : block.level == 2 ? 16f : block.level == 3 ? 14.5f : 13.5f;
                LinearLayout wrap = Ui.column(c);
                TextView view = Ui.label(c, spanned(c, block.inline, links), size, Ui.text(c), true);
                view.setLetterSpacing(-0.012f);
                view.setTextIsSelectable(true);
                wrap.addView(hasLinks(block.inline) ? linkify(view) : view);
                if (block.level <= 2) {
                    wrap.addView(Ui.divider(c), Ui.margins(c, Ui.MATCH, Math.max(1, Ui.dp(c, 1) / 2), 0, 4, 0, 0));
                }
                wrap.setLayoutParams(Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, first ? 0 : 10, 0, 5));
                return wrap;
            }
            case CODE:
                return codeView(c, block);
            case TABLE:
                return tableView(c, block.source != null ? block.source : block.raw, links);
            case IMAGE:
                return imageView(c, block, links, images);
            case LIST_ITEM: {
                LinearLayout row = Ui.row(c);
                row.setGravity(Gravity.TOP);
                row.setPadding(Ui.dp(c, 2 + 14 * block.level), Ui.dp(c, 2), 0, Ui.dp(c, 2));
                int markerColor = "☑".equals(block.marker)
                        ? Ui.ok(c)
                        : "•".equals(block.marker) ? Ui.accent(c) : Ui.muted(c);
                boolean boldMarker = "•".equals(block.marker) || "☑".equals(block.marker);
                TextView marker = Ui.label(c, block.marker, 14, markerColor, boldMarker);
                if (!boldMarker) marker.setTypeface(Ui.medium(c));
                row.addView(marker, Ui.lp(Ui.dp(c, 18), Ui.WRAP));
                TextView body = Ui.label(c, spanned(c, block.inline, links), 14, Ui.text(c), false);
                body.setLineSpacing(0, 1.25f);
                body.setTextIsSelectable(true);
                if (hasLinks(block.inline)) linkify(body);
                row.addView(body, Ui.lp(0, Ui.WRAP, 1));
                return row;
            }
            case QUOTE: {
                LinearLayout row = Ui.row(c);
                row.setBackground(Ui.rounded(Ui.color(c, R.color.ark_secondary_bg), 0, c, 8));
                row.setPadding(Ui.dp(c, 8), Ui.dp(c, 6), Ui.dp(c, 10), Ui.dp(c, 6));
                View bar = new View(c);
                bar.setBackground(Ui.rounded(Ui.accent(c), 0, c, 2));
                row.addView(bar, Ui.lp(Ui.dp(c, 3), Ui.MATCH));
                TextView body = Ui.label(c, spanned(c, block.inline, links), 13.5f, Ui.muted(c), false);
                body.setLineSpacing(0, 1.25f);
                body.setTextIsSelectable(true);
                if (hasLinks(block.inline)) linkify(body);
                row.addView(body, Ui.margins(c, 0, Ui.WRAP, 8, 0, 0, 0));
                ((LinearLayout.LayoutParams) body.getLayoutParams()).weight = 1;
                row.setLayoutParams(Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 4, 0, 6));
                return row;
            }
            case RULE: {
                View rule = Ui.divider(c);
                rule.setLayoutParams(Ui.margins(c, Ui.MATCH, Math.max(1, Ui.dp(c, 1)), 0, 8, 0, 8));
                return rule;
            }
            case PARAGRAPH:
            default: {
                TextView view = Ui.label(c, spanned(c, block.inline, links), 14, Ui.text(c), false);
                view.setLineSpacing(0, 1.25f);
                view.setTextIsSelectable(true);
                if (hasLinks(block.inline)) linkify(view);
                view.setPadding(0, Ui.dp(c, 1), 0, Ui.dp(c, 4));
                return view;
            }
        }
    }

    private static View codeView(Context c, Markdown.Block block) {
        LinearLayout box = Ui.column(c);
        box.setBackground(Ui.rounded(Ui.codeBg(c), Ui.border(c), c, 10));
        box.setLayoutParams(Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));
        LinearLayout header = Ui.row(c);
        header.setGravity(Gravity.CENTER_VERTICAL);
        header.setPadding(Ui.dp(c, 10), Ui.dp(c, 2), Ui.dp(c, 6), Ui.dp(c, 2));
        boolean hasLang = block.lang != null && !block.lang.isEmpty();
        TextView lang = Ui.label(c,
                hasLang ? block.lang.toUpperCase(Locale.ROOT) : c.getString(R.string.sw_code),
                10.5f, hasLang ? Ui.color(c, R.color.ark_link) : Ui.muted(c), true);
        lang.setTypeface(Typeface.MONOSPACE, Typeface.BOLD);
        header.addView(lang, Ui.lp(0, Ui.WRAP, 1));
        TextView copy = Ui.mediumLabel(c, c.getString(android.R.string.copy), 10.5f, Ui.muted(c));
        copy.setGravity(Gravity.CENTER);
        copy.setBackground(Ui.rounded(Ui.cardColor(c), Ui.border(c), c, 5));
        copy.setPadding(Ui.dp(c, 8), Ui.dp(c, 2), Ui.dp(c, 8), Ui.dp(c, 2));
        Ui.clickable(copy, v -> {
            ClipboardManager clip = (ClipboardManager) c.getSystemService(Context.CLIPBOARD_SERVICE);
            if (clip != null) clip.setPrimaryClip(ClipData.newPlainText("code", block.raw));
            Toast.makeText(c, c.getString(android.R.string.copy), Toast.LENGTH_SHORT).show();
        });
        header.addView(copy, Ui.margins(c, Ui.WRAP, Ui.dp(c, 24), 0, 3, 0, 3));
        box.addView(header);
        box.addView(Ui.divider(c));
        HorizontalScrollView scroll = new HorizontalScrollView(c);
        scroll.setHorizontalScrollBarEnabled(false);
        boolean isDiff = "diff".equals(block.lang) || "patch".equals(block.lang);
        CharSequence highlighted = isDiff
                ? SessionCode.highlightDiff(c, block.raw)
                : SessionCode.highlight(c, block.raw, block.lang);
        TextView code = Ui.label(c, highlighted, 12f, Ui.text(c), false);
        code.setTypeface(Typeface.MONOSPACE);
        code.setTextIsSelectable(true);
        code.setLineSpacing(0, 1.22f);
        code.setPadding(Ui.dp(c, 11), Ui.dp(c, 8), Ui.dp(c, 11), Ui.dp(c, 9));
        scroll.addView(code);
        box.addView(scroll);
        return box;
    }

    /** Splits one parsed table row into cells (supports both {@code │} from Markdown.parse and raw {@code |}). */
    public static String[] tableCells(String line) {
        return MarkdownTables.splitCells(line);
    }

    private static View tableView(Context c, String raw, LinkHandler links) {
        View table = MarkdownTables.build(
                c,
                raw,
                cell -> spanned(c, Markdown.inline(cell), links),
                MarkdownView::linkify);
        table.setLayoutParams(Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 4, 0, 8));
        return table;
    }

    private static View imageView(Context c, Markdown.Block block, LinkHandler links, ImageHandler images) {
        String caption = block.marker == null ? "" : block.marker;
        String href = block.raw == null ? "" : block.raw;
        if (images == null) {
            TextView fallback = linkify(Ui.label(c,
                    spanned(c, Markdown.inline("[" + (caption.isEmpty() ? c.getString(R.string.image) : caption) + "](" + href + ")"), links),
                    13.5f, Ui.text(c), false));
            fallback.setPadding(0, Ui.dp(c, 3), 0, Ui.dp(c, 5));
            return fallback;
        }
        LinearLayout figure = Ui.column(c);
        figure.setBackground(Ui.rounded(Ui.codeBg(c), Ui.border(c), c, 8));
        figure.setPadding(Ui.dp(c, 6), Ui.dp(c, 6), Ui.dp(c, 6), Ui.dp(c, 6));
        figure.setLayoutParams(Ui.margins(c, Ui.MATCH, Ui.WRAP, 0, 4, 0, 6));
        android.widget.FrameLayout mediaBox = new android.widget.FrameLayout(c);
        ImageView preview = new ImageView(c);
        preview.setAdjustViewBounds(true);
        preview.setMaxHeight(Ui.dp(c, 210));
        preview.setScaleType(ImageView.ScaleType.FIT_CENTER);
        preview.setContentDescription(caption.isEmpty() ? c.getString(R.string.image) : caption);
        mediaBox.addView(preview, new android.widget.FrameLayout.LayoutParams(Ui.MATCH, Ui.WRAP));
        figure.addView(mediaBox, Ui.lp(Ui.MATCH, Ui.WRAP));
        if (!caption.isEmpty()) {
            TextView cap = Ui.small(c, caption);
            cap.setPadding(Ui.dp(c, 2), Ui.dp(c, 4), Ui.dp(c, 2), 0);
            figure.addView(cap);
        }
        images.load(href, caption, preview);
        if (links != null) Ui.clickable(figure, v -> links.open(href));
        return figure;
    }

    private static boolean hasLinks(Markdown.Inline inline) {
        if (inline == null || inline.spans == null) return false;
        for (Markdown.Span s : inline.spans) {
            if (s.type == Markdown.Span.LINK) return true;
        }
        return false;
    }

    private static TextView linkify(TextView view) {
        view.setMovementMethod(LinkMovementMethod.getInstance());
        view.setLinksClickable(true);
        return view;
    }
}
