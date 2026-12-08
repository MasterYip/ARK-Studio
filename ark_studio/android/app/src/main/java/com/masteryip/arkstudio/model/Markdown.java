/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Small, dependency-free Markdown reader for phone rendering.
 *
 * Covers what ARK bodies and agent replies mostly use: ATX headings, fenced
 * code, lists (nested by indent), quotes, rules, tables (kept as monospace
 * text) and inline code/bold/italic/strike/links. Mermaid, math and raw HTML
 * are detected by {@link #needsWebRender} so the UI can offer the web view.
 */
public final class Markdown {
    private Markdown() {
    }

    public enum Kind { HEADING, PARAGRAPH, CODE, LIST_ITEM, QUOTE, RULE, TABLE, IMAGE }

    public static final class Block {
        public final Kind kind;
        public final int level;      // heading level, or list depth
        public final String marker;  // list marker ("•", "1.", "☐", "☑")
        public final String lang;    // code language
        public final Inline inline;  // formatted text (not for CODE/TABLE/RULE)
        public final String raw;     // code/table text
        public final String source;  // raw GFM table source (preserves alignment row & escapes)

        Block(Kind kind, int level, String marker, String lang, Inline inline, String raw) {
            this(kind, level, marker, lang, inline, raw, null);
        }

        Block(Kind kind, int level, String marker, String lang, Inline inline, String raw, String source) {
            this.kind = kind;
            this.level = level;
            this.marker = marker;
            this.lang = lang;
            this.inline = inline;
            this.raw = raw;
            this.source = source;
        }
    }

    public static final class Span {
        public static final int BOLD = 1;
        public static final int ITALIC = 2;
        public static final int CODE = 3;
        public static final int STRIKE = 4;
        public static final int LINK = 5;

        public final int start;
        public final int end;
        public final int type;
        public final String href;

        Span(int start, int end, int type, String href) {
            this.start = start;
            this.end = end;
            this.type = type;
            this.href = href;
        }
    }

    public static final class Inline {
        public final String text;
        public final List<Span> spans;

        Inline(String text, List<Span> spans) {
            this.text = text;
            this.spans = spans;
        }
    }

    private static final Pattern HEADING = Pattern.compile("^(#{1,6})\\s+(.*?)\\s*#*\\s*$");
    private static final Pattern FENCE = Pattern.compile("^\\s*(```+|~~~+)\\s*([\\w+#.-]*).*$");
    private static final Pattern BULLET = Pattern.compile("^(\\s*)[-*+]\\s+(.*)$");
    private static final Pattern ORDERED = Pattern.compile("^(\\s*)(\\d{1,9})[.)]\\s+(.*)$");
    private static final Pattern TASK = Pattern.compile("^\\[( |x|X)\\]\\s+(.*)$");
    private static final Pattern RULE = Pattern.compile("^\\s{0,3}([-*_])(\\s*\\1){2,}\\s*$");
    private static final Pattern TABLE_ROW = Pattern.compile("^\\s*\\|.*\\|\\s*$");
    private static final Pattern STANDALONE_IMAGE = Pattern.compile(
            "^\\s*!\\[([^\\]]*)\\]\\(\\s*<?([^)\\s>]+)>?(?:\\s+[\"'][^\"']*[\"'])?\\s*\\)\\s*$");

    public static List<Block> parse(String source) {
        List<Block> blocks = new ArrayList<>();
        if (source == null) return blocks;
        String[] lines = source.replace("\r\n", "\n").replace('\r', '\n').split("\n", -1);
        StringBuilder paragraph = new StringBuilder();
        StringBuilder quote = new StringBuilder();
        int i = 0;
        while (i < lines.length) {
            String line = lines[i];
            Matcher fence = FENCE.matcher(line);
            if (fence.matches()) {
                flush(blocks, paragraph, quote);
                String marker = fence.group(1);
                String lang = fence.group(2).toLowerCase(Locale.ROOT);
                StringBuilder code = new StringBuilder();
                i++;
                while (i < lines.length && !isClosingFence(lines[i], marker)) {
                    if (code.length() > 0) code.append('\n');
                    code.append(lines[i]);
                    i++;
                }
                i++; // closing fence (or EOF)
                blocks.add(new Block(Kind.CODE, 0, null, lang, null, code.toString()));
                continue;
            }
            if (line.trim().isEmpty()) {
                flush(blocks, paragraph, quote);
                i++;
                continue;
            }
            Matcher heading = HEADING.matcher(line);
            if (heading.matches()) {
                flush(blocks, paragraph, quote);
                blocks.add(new Block(Kind.HEADING, heading.group(1).length(), null, null,
                        inline(heading.group(2)), null));
                i++;
                continue;
            }
            if (RULE.matcher(line).matches() && paragraph.length() == 0) {
                flush(blocks, paragraph, quote);
                blocks.add(new Block(Kind.RULE, 0, null, null, null, null));
                i++;
                continue;
            }
            Matcher standaloneImg = STANDALONE_IMAGE.matcher(line);
            if (standaloneImg.matches()) {
                flush(blocks, paragraph, quote);
                blocks.add(new Block(Kind.IMAGE, 0, standaloneImg.group(1).trim(), null, null, standaloneImg.group(2).trim()));
                i++;
                continue;
            }
            if (TABLE_ROW.matcher(line).matches() || isGfmTableStart(lines, i)) {
                flush(blocks, paragraph, quote);
                StringBuilder table = new StringBuilder();
                StringBuilder rawSource = new StringBuilder();
                boolean outerPipeLess = !TABLE_ROW.matcher(line).matches();
                boolean hasDelimiterRow = false;
                int tableLineIndex = 0;
                while (i < lines.length) {
                    String candidate = lines[i];
                    if (tableLineIndex == 0) {
                        // First line already verified above.
                    } else if (tableLineIndex == 1 && isTableDelimiterRow(candidate)) {
                        // Delimiter row belongs to rawSource for alignment parsing.
                        hasDelimiterRow = true;
                    } else if (TABLE_ROW.matcher(candidate).matches()) {
                        // Standard pipe-wrapped row.
                    } else if ((outerPipeLess || hasDelimiterRow) && isTableBodyLine(candidate)) {
                        // Outer-pipe-less GFM body row inside a table with a valid delimiter row.
                    } else {
                        break;
                    }
                    String trimmed = candidate.trim();
                    if (rawSource.length() > 0) rawSource.append('\n');
                    rawSource.append(trimmed);
                    boolean skipDelimiter = tableLineIndex == 1 && isTableDelimiterRow(trimmed);
                    if (!skipDelimiter) {
                        if (table.length() > 0) table.append('\n');
                        table.append(formatTableRow(trimmed));
                    }
                    tableLineIndex++;
                    i++;
                }
                blocks.add(new Block(Kind.TABLE, 0, null, null, null, table.toString(), rawSource.toString()));
                continue;
            }
            if (line.trim().startsWith(">")) {
                if (paragraph.length() > 0) flush(blocks, paragraph, null);
                String body = line.trim().substring(1);
                if (body.startsWith(" ")) body = body.substring(1);
                if (quote.length() > 0) quote.append(' ');
                quote.append(body);
                i++;
                continue;
            }
            Matcher bullet = BULLET.matcher(line);
            Matcher ordered = ORDERED.matcher(line);
            if (bullet.matches() || ordered.matches()) {
                flush(blocks, paragraph, quote);
                boolean isBullet = bullet.matches();
                String indent = isBullet ? bullet.group(1) : ordered.group(1);
                String text = isBullet ? bullet.group(2) : ordered.group(3);
                String marker = isBullet ? "•" : ordered.group(2) + ".";
                Matcher task = TASK.matcher(text);
                if (task.matches()) {
                    marker = task.group(1).trim().isEmpty() ? "☐" : "☑";
                    text = task.group(2);
                }
                int depth = Math.min(4, indent.replace("\t", "    ").length() / 2);
                StringBuilder item = new StringBuilder(text);
                i++;
                // Lazy continuation lines belong to the item.
                while (i < lines.length && !lines[i].trim().isEmpty()
                        && Character.isWhitespace(lines[i].isEmpty() ? 'x' : lines[i].charAt(0))
                        && !BULLET.matcher(lines[i]).matches() && !ORDERED.matcher(lines[i]).matches()
                        && !FENCE.matcher(lines[i]).matches()) {
                    item.append(' ').append(lines[i].trim());
                    i++;
                }
                blocks.add(new Block(Kind.LIST_ITEM, depth, marker, null, inline(item.toString()), null));
                continue;
            }
            if (quote.length() > 0) flush(blocks, null, quote);
            if (paragraph.length() > 0) {
                // A trailing double space or backslash is a hard break.
                boolean hard = paragraph.toString().endsWith("  ") || paragraph.toString().endsWith("\\");
                if (paragraph.toString().endsWith("\\")) paragraph.setLength(paragraph.length() - 1);
                paragraph.append(hard ? "\n" : " ");
            }
            paragraph.append(line.trim());
            i++;
        }
        flush(blocks, paragraph, quote);
        return blocks;
    }

    private static boolean isGfmTableStart(String[] lines, int index) {
        if (index + 1 >= lines.length) return false;
        String header = lines[index];
        String delimiter = lines[index + 1];
        if (!isTableBodyLine(header) || !isTableDelimiterRow(delimiter)) return false;
        String[] headerCells = splitTableCells(header);
        String[] delimCells = splitTableCells(delimiter);
        return headerCells.length >= 2 && delimCells.length >= 2;
    }

    private static boolean isTableBodyLine(String line) {
        if (line == null) return false;
        String trimmed = line.trim();
        if (trimmed.isEmpty()) return false;
        if (trimmed.startsWith(">")) return false;
        if (FENCE.matcher(line).matches()
                || HEADING.matcher(line).matches()
                || RULE.matcher(line).matches()
                || STANDALONE_IMAGE.matcher(line).matches()
                || BULLET.matcher(line).matches()
                || ORDERED.matcher(line).matches()) {
            return false;
        }
        return hasUnescapedPipeOutsideCode(trimmed);
    }

    private static String formatTableRow(String row) {
        String[] cells = splitTableCells(row);
        StringBuilder out = new StringBuilder();
        for (int c = 0; c < cells.length; c++) {
            if (c > 0) out.append("  │  ");
            out.append(cells[c]);
        }
        return out.toString();
    }

    /** Returns true when {@code line} is a valid GFM table delimiter row (e.g. {@code | :--- | :---: | ---: |}). */
    public static boolean isTableDelimiterRow(String line) {
        if (line == null) return false;
        String trimmed = line.trim();
        if (trimmed.isEmpty()) return false;
        if (trimmed.indexOf('|') < 0 || trimmed.indexOf('-') < 0) return false;
        String[] cells = splitTableCells(trimmed);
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

    /**
     * Splits a single Markdown table row into trimmed cell strings.
     * Supports both GFM {@code |} rows (with or without outer pipes, respecting {@code \|} escapes
     * and backtick code spans) and legacy {@code │}-joined rows from {@link Block#raw}.
     */
    public static String[] splitTableCells(String line) {
        if (line == null) return new String[0];
        String trimmed = line.trim();
        if (trimmed.isEmpty()) return new String[0];
        boolean hasPipe = hasUnescapedPipeOutsideCode(trimmed);
        boolean legacyUnicode = trimmed.indexOf('│') >= 0
                && (!hasPipe || (!trimmed.startsWith("|") && trimmed.contains("  │  ")));
        if (legacyUnicode) {
            return splitByDelimiter(trimmed, '│', false);
        }
        if (!hasPipe) {
            return new String[]{unescapePipes(trimmed)};
        }
        return splitByDelimiter(trimmed, '|', true);
    }

    private static boolean hasUnescapedPipeOutsideCode(String s) {
        int len = s.length();
        int i = 0;
        while (i < len) {
            char c = s.charAt(i);
            if (c == '`') {
                int ticks = countRun(s, i, len, '`');
                int close = findClosingTicks(s, i + ticks, len, ticks);
                if (close >= 0) {
                    i = close + ticks;
                    continue;
                }
                i += ticks;
                continue;
            }
            if (c == '\\' && i + 1 < len) {
                i += 2;
                continue;
            }
            if (c == '|') return true;
            i++;
        }
        return false;
    }

    private static String[] splitByDelimiter(String trimmed, char delimiter, boolean stripOuter) {
        int start = 0;
        int end = trimmed.length();
        if (stripOuter) {
            if (start < end && trimmed.charAt(start) == delimiter) start++;
            if (end > start && trimmed.charAt(end - 1) == delimiter && !isEscaped(trimmed, end - 1)) {
                end--;
            }
            if (start >= end && trimmed.equals(String.valueOf(delimiter))) {
                return new String[0];
            }
        }
        List<String> cells = new ArrayList<>();
        StringBuilder cell = new StringBuilder();
        int i = start;
        while (i < end) {
            char c = trimmed.charAt(i);
            if (c == '`') {
                int ticks = countRun(trimmed, i, end, '`');
                int close = findClosingTicks(trimmed, i + ticks, end, ticks);
                if (close >= 0) {
                    String span = trimmed.substring(i, close + ticks);
                    cell.append(delimiter == '|' ? span.replace("\\|", "|") : span);
                    i = close + ticks;
                    continue;
                }
                cell.append(trimmed, i, i + ticks);
                i += ticks;
                continue;
            }
            if (delimiter == '|' && c == '\\' && i + 1 < end) {
                char next = trimmed.charAt(i + 1);
                if (next == '|') {
                    cell.append('|');
                    i += 2;
                    continue;
                }
                if (next == '\\') {
                    cell.append("\\\\");
                    i += 2;
                    continue;
                }
            }
            if (c == delimiter) {
                cells.add(cell.toString().trim());
                cell.setLength(0);
                i++;
                continue;
            }
            cell.append(c);
            i++;
        }
        cells.add(cell.toString().trim());
        return cells.toArray(new String[0]);
    }

    private static int countRun(String s, int from, int end, char ch) {
        int i = from;
        while (i < end && s.charAt(i) == ch) i++;
        return i - from;
    }

    private static int findClosingTicks(String s, int from, int end, int ticks) {
        int i = from;
        while (i < end) {
            if (s.charAt(i) == '`') {
                int run = countRun(s, i, end, '`');
                if (run == ticks) return i;
                i += run;
            } else {
                i++;
            }
        }
        return -1;
    }

    private static boolean isEscaped(String s, int index) {
        int backslashes = 0;
        for (int i = index - 1; i >= 0 && s.charAt(i) == '\\'; i--) {
            backslashes++;
        }
        return (backslashes & 1) == 1;
    }

    private static String unescapePipes(String s) {
        return s.replace("\\|", "|");
    }

    private static void flush(List<Block> blocks, StringBuilder paragraph, StringBuilder quote) {
        if (paragraph != null && paragraph.length() > 0) {
            blocks.add(new Block(Kind.PARAGRAPH, 0, null, null, inline(paragraph.toString().trim()), null));
            paragraph.setLength(0);
        }
        if (quote != null && quote.length() > 0) {
            blocks.add(new Block(Kind.QUOTE, 0, null, null, inline(quote.toString().trim()), null));
            quote.setLength(0);
        }
    }

    // ---------------------------------------------------------------- inline

    // A bare URL stops at CJK characters and full-width punctuation ("https://example.com（点击）").
    private static final String CJK_STOP_CLASS = "\u2018-\u201F\u2026\u3000-\u303F\u3400-\u4DBF\u4E00-\u9FFF\uFF00-\uFFEF";
    private static final Pattern CJK_STOP = Pattern.compile("[" + CJK_STOP_CLASS + "]");
    private static final String URL_BODY_STOP = "[^\\s<>\"'`" + CJK_STOP_CLASS + "]";
    // Public web TLDs recognised for scheme-less bare URLs (aligned with Desktop rich-model.js T-0301).
    private static final String BARE_TLD_ALL =
            "(?:com|org|net|edu|gov|cn|io|dev|ai|app|co|me|gg|xyz|top|tech|cloud|site|info|tv|cc|"
                    + "hk|tw|jp|uk|de|fr|ca|au|ru|kr|sg|eu|so|im|wiki|page|link|work|pro|live|news|"
                    + "blog|shop|store|online|icu|run|fun|pub|club|design|studio|space|world|today|"
                    + "tools|network|digital|media|art|ch|es|fi|in|it|nl|no|nz|pl|se|us)";
    private static final Pattern BARE_TLD_ALL_RE = Pattern.compile("^" + BARE_TLD_ALL + "$", Pattern.CASE_INSENSITIVE);
    private static final Pattern BARE_TLD_HOST_ONLY = Pattern.compile(
            "^(?:com|org|net|edu|gov|cn|hk|tw|jp|uk|de|fr|ca|au|kr|sg|eu|wiki|xyz|top|site|online|cloud|tech)$",
            Pattern.CASE_INSENSITIVE);
    private static final Pattern HTTP_SCHEME_RE = Pattern.compile("^https?://", Pattern.CASE_INSENSITIVE);
    private static final Pattern HTTP_VALID_HOST_RE = Pattern.compile("^https?://[^\\s<>\"'`/]+", Pattern.CASE_INSENSITIVE);
    private static final Pattern WWW_URL_RE = Pattern.compile(
            "^www\\.[A-Za-z0-9-]+(?:\\.[A-Za-z0-9-]+)+(?::(\\d{1,5}))?(?:[/?#].*)?$",
            Pattern.CASE_INSENSITIVE);
    private static final Pattern LOCAL_URL_RE = Pattern.compile(
            "^(localhost|(?:\\d{1,3}\\.){3}\\d{1,3}):(\\d{1,5})(?:[/?#].*)?$",
            Pattern.CASE_INSENSITIVE);
    private static final Pattern DOMAIN_URL_RE = Pattern.compile(
            "^((?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\\.)+)([A-Za-z]{2,12})(?::(\\d{1,5}))?([/?#].*)?$");
    private static final Pattern ALL_CAPS_HOST_RE = Pattern.compile("^[A-Z0-9_-]+\\.[A-Z]+$");
    private static final Pattern TRAILING_URL_PUNCT_RE = Pattern.compile("[.,;:!?\"'*_~]+$");
    private static final Pattern BARE_WEB_URL_RE = Pattern.compile(
            "(^|[^\\w/.#@\\-])("
                    + "https?://" + URL_BODY_STOP + "+|"
                    + "www\\.[A-Za-z0-9-]+(?:\\.[A-Za-z0-9-]+)+(?::\\d{1,5})?(?:[/?#]" + URL_BODY_STOP + "*)?|"
                    + "(?:localhost|(?:\\d{1,3}\\.){3}\\d{1,3}):\\d{1,5}(?:[/?#]" + URL_BODY_STOP + "*)?|"
                    + "(?:[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?\\.)+" + BARE_TLD_ALL
                    + "(?::\\d{1,5})?(?:[/?#]" + URL_BODY_STOP + "*)?"
                    + ")",
            Pattern.CASE_INSENSITIVE);

    private static final String WIKILINK_TARGET_EXPR =
            "(?:(?:prj_[A-Za-z0-9]+/)?[A-Z]{1,6}-\\d{1,8}(?:#[^\\]|\\s]+)?"
                    + "|media:\\d{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?"
                    + "|session:s_\\d{14}[0-9a-f]{6})";
    private static final Pattern WIKILINK_AT_RE = Pattern.compile(
            "\\[\\[\\s*(" + WIKILINK_TARGET_EXPR + ")(?:\\s*\\|\\s*([^\\]\\n]+?))?\\s*\\]\\]");
    private static final Pattern WIKILINK_EXACT_RE = Pattern.compile(
            "^\\[\\[\\s*(" + WIKILINK_TARGET_EXPR + ")(?:\\s*\\|\\s*([^\\]\\n]+?))?\\s*\\]\\]$");
    private static final Pattern BARE_UNIT_OR_MEDIA = Pattern.compile(
            "(?<![A-Za-z0-9_/-])("
                    + "(?:unit:)?(?:prj_[A-Za-z0-9]+/)?(?:RUN|SRC|RW|TP|MS|RG|[IQCESMXTFRAHPODNKLWBJG])-\\d{2,8}(?:#[A-Za-z0-9_.-]+)?"
                    + "|media:\\d{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?"
                    + "|/api/(?:agent/v1/)?media/\\d{1,18}/raw\\b"
                    + "|session:s_\\d{14}[0-9a-f]{6}\\b"
                    + ")(?![A-Za-z0-9_/-])");
    private static final Pattern COMPACT_REF_TOKEN_RE = Pattern.compile(
            "\\[\\[\\s*(" + WIKILINK_TARGET_EXPR + ")(?:\\s*\\|\\s*([^\\]\\n]+?))?\\s*\\]\\]"
                    + "|(?<![A-Za-z0-9_/-])("
                    + "(?:prj_[A-Za-z0-9]+/)?(?:RUN|SRC|RW|TP|MS|RG|[IQCESMXTFRAHPODNKLWBJG])-\\d{2,8}(?:#[A-Za-z0-9_.-]+)?"
                    + "|media:\\d{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?"
                    + "|/api/(?:agent/v1/)?media/\\d{1,18}/raw\\b"
                    + "|session:s_\\d{14}[0-9a-f]{6}\\b"
                    + ")(?![A-Za-z0-9_/-])");
    private static final Pattern UNIT_HREF = Pattern.compile(
            "^(?:unit:)?(?:prj_[A-Za-z0-9]+/)?[A-Z]{1,6}-\\d{1,8}(?:#.*)?$");
    private static final Pattern UNIT_API_HREF = Pattern.compile(
            "(?:^|/)api/(?:agent/v1/)?units/(?:prj_[A-Za-z0-9]+/)?[A-Z]{1,6}-\\d{1,8}(?:[/?#].*)?$");
    private static final Pattern MEDIA_HREF = Pattern.compile(
            "^(?:media:\\d{1,18}(?:@[0-9:.]+(?:-[0-9:.]+)?)?|/api/(?:agent/v1/)?media/\\d{1,18}/raw(?:[?#].*)?)$");
    private static final Pattern SESSION_HREF = Pattern.compile(
            "^(?:session:)?s_\\d{14}[0-9a-f]{6}$");
    private static final Pattern TASK_PATH_EXACT_RE = Pattern.compile(
            "^task:[^\\s<>()\\[\\]`\"']+$", Pattern.CASE_INSENSITIVE);
    private static final Pattern BARE_TASK_PATH_RE = Pattern.compile(
            "(^|[^\\w/.:-])(task:[^\\s<>()\\[\\]`\"']+)", Pattern.CASE_INSENSITIVE);
    private static final Pattern COMPACT_REF_LIST_SEP = Pattern.compile(
            "^[\\s,，、/·•;；.~–—\\-()]*$");
    private static final Pattern MERMAID_FENCE_RE = Pattern.compile(
            "(?im)^\\s*(?:>\\s*)*(?:```+|~~~+)\\s*(?:mermaid|mmd)(?:\\s|$)");

    private static boolean isClosingFence(String line, String openMarker) {
        if (line == null || openMarker == null || openMarker.isEmpty()) return false;
        String trimmed = line.trim();
        if (trimmed.length() < openMarker.length()) return false;
        char ch = openMarker.charAt(0);
        for (int idx = 0; idx < trimmed.length(); idx++) {
            if (trimmed.charAt(idx) != ch) return false;
        }
        return true;
    }

    /** Returns {@code true} when {@code codeText} is a standalone unit, media, or session reference. */
    public static boolean isStandaloneUnitOrMediaRef(String raw) {
        if (raw == null) return false;
        String text = raw.trim();
        if (text.isEmpty()) return false;
        return UNIT_HREF.matcher(text).matches()
                || MEDIA_HREF.matcher(text).matches()
                || SESSION_HREF.matcher(text).matches();
    }

    /**
     * Returns {@code true} when an inline code span contains ONLY unit/media/wikilink references joined by
     * compact list/range punctuation (e.g. {@code `T-0367..T-0370`}, {@code `[[T-0152]] / [[T-0154]]`}).
     */
    private static boolean isCompactUnitOrMediaRefList(String raw) {
        if (raw == null || raw.isEmpty()) return false;
        Matcher m = COMPACT_REF_TOKEN_RE.matcher(raw);
        int count = 0;
        int lastEnd = 0;
        while (m.find()) {
            if (!COMPACT_REF_LIST_SEP.matcher(raw.substring(lastEnd, m.start())).matches()) {
                return false;
            }
            count++;
            lastEnd = m.end();
        }
        return count > 0 && COMPACT_REF_LIST_SEP.matcher(raw.substring(lastEnd)).matches();
    }

    private static boolean isValidPort(String port) {
        if (port == null || port.isEmpty()) return false;
        try {
            int n = Integer.parseInt(port);
            return n >= 1 && n <= 65535;
        } catch (NumberFormatException ignored) {
            return false;
        }
    }

    private static boolean isValidIpv4(String host) {
        if (host == null || host.isEmpty()) return false;
        String[] parts = host.split("\\.", -1);
        if (parts.length != 4) return false;
        for (String p : parts) {
            if (p.isEmpty() || p.length() > 3) return false;
            try {
                int v = Integer.parseInt(p);
                if (v < 0 || v > 255) return false;
            } catch (NumberFormatException ignored) {
                return false;
            }
        }
        return true;
    }

    /** Trims a candidate bare URL at CJK/full-width boundaries, trailing punctuation, and unmatched closing brackets. */
    public static String bareUrlEnd(String candidate) {
        if (candidate == null || candidate.isEmpty()) return "";
        Matcher cjk = CJK_STOP.matcher(candidate);
        String url = cjk.find() ? candidate.substring(0, cjk.start()) : candidate;
        String prev = "";
        while (!url.equals(prev)) {
            prev = url;
            url = TRAILING_URL_PUNCT_RE.matcher(url).replaceAll("");
            url = stripUnmatchedTrailingBracket(url, '(', ')');
            url = stripUnmatchedTrailingBracket(url, '[', ']');
            url = stripUnmatchedTrailingBracket(url, '{', '}');
        }
        return url;
    }

    private static String stripUnmatchedTrailingBracket(String url, char open, char close) {
        while (!url.isEmpty() && url.charAt(url.length() - 1) == close) {
            int opens = 0;
            int closes = 0;
            for (int i = 0; i < url.length(); i++) {
                char ch = url.charAt(i);
                if (ch == open) opens++;
                else if (ch == close) closes++;
            }
            if (closes > opens) {
                url = url.substring(0, url.length() - 1);
            } else {
                break;
            }
        }
        return url;
    }

    /** Normalizes a bare web URL into {@code https://} or {@code http://}, or {@code ""} if not a web URL. */
    public static String normalizeBareWebUrl(String candidate) {
        if (candidate == null) return "";
        String url = candidate.trim();
        if (url.isEmpty()) return "";
        if (HTTP_SCHEME_RE.matcher(url).find()) {
            return HTTP_VALID_HOST_RE.matcher(url).find() ? url : "";
        }
        Matcher www = WWW_URL_RE.matcher(url);
        if (www.matches()) {
            String port = www.group(1);
            if (port != null && !isValidPort(port)) return "";
            return "https://" + url;
        }
        Matcher local = LOCAL_URL_RE.matcher(url);
        if (local.matches()) {
            String host = local.group(1);
            String port = local.group(2);
            if (!"localhost".equalsIgnoreCase(host) && !isValidIpv4(host)) return "";
            if (!isValidPort(port)) return "";
            return "http://" + url;
        }
        Matcher dom = DOMAIN_URL_RE.matcher(url);
        if (dom.matches()) {
            String prefix = dom.group(1);
            String tld = dom.group(2);
            String port = dom.group(3);
            String rest = dom.group(4) == null ? "" : dom.group(4);
            if (!BARE_TLD_ALL_RE.matcher(tld).matches()) return "";
            if (port != null && !isValidPort(port)) return "";
            String host = prefix + tld;
            boolean hasPath = rest.startsWith("/");
            if (port == null && !hasPath) {
                if (!BARE_TLD_HOST_ONLY.matcher(tld).matches()) return "";
                if (ALL_CAPS_HOST_RE.matcher(host).matches()) return "";
            }
            return "https://" + url;
        }
        return "";
    }

    /** Returns a normalized web href when {@code raw} is a standalone web URL (e.g. in inline backticks), else {@code ""}. */
    public static String standaloneWebUrl(String raw) {
        if (raw == null) return "";
        String text = raw.trim();
        if (text.isEmpty() || CJK_STOP.matcher(text).find()) return "";
        for (int i = 0; i < text.length(); i++) {
            char ch = text.charAt(i);
            if (Character.isWhitespace(ch) || ch == '<' || ch == '>' || ch == '"' || ch == '\'' || ch == '`') {
                return "";
            }
        }
        return normalizeBareWebUrl(text);
    }

    /** Classifies a Markdown link target for pill/bubble vs hyperlink styling. */
    public static String linkKind(String href) {
        if (href == null) return "url";
        String value = href.trim();
        if (value.isEmpty()) return "url";
        if (UNIT_HREF.matcher(value).matches()
                || UNIT_API_HREF.matcher(value).find()
                || value.matches(".*[?&]unit=(?:prj_[A-Za-z0-9]+/)?[A-Z]{1,6}-\\d{1,8}(?:[&#].*)?")) {
            return "unit";
        }
        if (MEDIA_HREF.matcher(value).matches()) return "media";
        if (SESSION_HREF.matcher(value).matches()) return "session";
        if (value.startsWith("#") && !value.startsWith("#/")) return "anchor";
        String lower = value.toLowerCase(Locale.ROOT);
        if (lower.startsWith("file:") || lower.startsWith("task:")) return "file";
        return "url";
    }

    public static Inline inline(String source) {
        StringBuilder out = new StringBuilder();
        List<Span> spans = new ArrayList<>();
        List<int[]> literalRanges = new ArrayList<>();
        parseInline(source == null ? "" : source, out, spans, literalRanges);
        linkifyBare(out, spans, literalRanges);
        linkifyTaskPaths(out, spans, literalRanges);
        linkifyUnitAndMediaRefs(out, spans, literalRanges);
        return new Inline(out.toString(), spans);
    }

    private static void parseInline(String s, StringBuilder out, List<Span> spans, List<int[]> literalRanges) {
        int i = 0;
        while (i < s.length()) {
            char c = s.charAt(i);
            if (c == '\\' && i + 2 < s.length() && s.charAt(i + 1) == '[' && s.charAt(i + 2) == '[') {
                Matcher esc = WIKILINK_AT_RE.matcher(s).region(i + 1, s.length());
                if (esc.lookingAt()) {
                    int litStart = out.length();
                    out.append(esc.group(0));
                    literalRanges.add(new int[]{litStart, out.length()});
                    i = esc.end();
                    continue;
                }
            }
            if (c == '\\' && i + 1 < s.length() && "\\`*_{}[]()#+-.!~|<>".indexOf(s.charAt(i + 1)) >= 0) {
                out.append(s.charAt(i + 1));
                i += 2;
                continue;
            }
            if (c == '`') {
                int ticks = 1;
                while (i + ticks < s.length() && s.charAt(i + ticks) == '`') ticks++;
                String fence = s.substring(i, i + ticks);
                int close = s.indexOf(fence, i + ticks);
                if (close > 0) {
                    int start = out.length();
                    String codeText = s.substring(i + ticks, close).trim();
                    Matcher wikiExact = WIKILINK_EXACT_RE.matcher(codeText);
                    if (wikiExact.matches()) {
                        String target = wikiExact.group(1).trim();
                        String alias = wikiExact.group(2) == null ? "" : wikiExact.group(2).trim();
                        out.append(!alias.isEmpty() ? alias : target);
                        spans.add(new Span(start, out.length(), Span.LINK, target));
                    } else if (isStandaloneUnitOrMediaRef(codeText)) {
                        out.append(codeText);
                        spans.add(new Span(start, out.length(), Span.LINK, codeText));
                    } else if (TASK_PATH_EXACT_RE.matcher(codeText).matches() && codeText.length() > 5) {
                        out.append(codeText);
                        spans.add(new Span(start, out.length(), Span.LINK, codeText));
                    } else if (isCompactUnitOrMediaRefList(codeText)) {
                        Matcher refM = COMPACT_REF_TOKEN_RE.matcher(codeText);
                        int lastPos = 0;
                        while (refM.find()) {
                            if (refM.start() > lastPos) {
                                out.append(codeText, lastPos, refM.start());
                            }
                            String refTarget = refM.group(1) != null ? refM.group(1).trim() : refM.group(3).trim();
                            String refAlias = refM.group(2) == null ? "" : refM.group(2).trim();
                            String refLabel = !refAlias.isEmpty() ? refAlias : refTarget;
                            int segStart = out.length();
                            out.append(refLabel);
                            spans.add(new Span(segStart, out.length(), Span.LINK, refTarget));
                            lastPos = refM.end();
                        }
                        if (lastPos < codeText.length()) {
                            out.append(codeText, lastPos, codeText.length());
                        }
                    } else {
                        out.append(codeText);
                        spans.add(new Span(start, out.length(), Span.CODE, null));
                        String codeWebHref = standaloneWebUrl(codeText);
                        if (!codeWebHref.isEmpty()) {
                            spans.add(new Span(start, out.length(), Span.LINK, codeWebHref));
                        }
                    }
                    i = close + ticks;
                    continue;
                }
            }
            if (c == '[' && i + 1 < s.length() && s.charAt(i + 1) == '[') {
                Matcher wiki = WIKILINK_AT_RE.matcher(s).region(i, s.length());
                if (wiki.lookingAt()) {
                    String target = wiki.group(1).trim();
                    String alias = wiki.group(2) == null ? "" : wiki.group(2).trim();
                    String label = !alias.isEmpty() ? alias : target;
                    int start = out.length();
                    out.append(label);
                    spans.add(new Span(start, out.length(), Span.LINK, target));
                    i = wiki.end();
                    continue;
                }
            }
            if ((c == '!' && i + 1 < s.length() && s.charAt(i + 1) == '[') || c == '[') {
                boolean image = c == '!';
                int open = image ? i + 1 : i;
                int closeText = matching(s, open, '[', ']');
                if (closeText > 0 && closeText + 1 < s.length() && s.charAt(closeText + 1) == '(') {
                    int closeUrl = matching(s, closeText + 1, '(', ')');
                    if (closeUrl > 0) {
                        String label = s.substring(open + 1, closeText);
                        String href = s.substring(closeText + 2, closeUrl).trim();
                        int space = href.indexOf(' ');
                        if (space > 0) href = href.substring(0, space);
                        if (href.startsWith("<") && href.endsWith(">")) href = href.substring(1, href.length() - 1);
                        if (!image && !href.startsWith("/") && !href.startsWith("#") && !href.startsWith("?")) {
                            String normalizedWeb = standaloneWebUrl(href);
                            if (!normalizedWeb.isEmpty()) href = normalizedWeb;
                        }
                        int start = out.length();
                        if (image) {
                            out.append("[").append(label.isEmpty() ? "image" : label).append("]");
                        } else {
                            parseInline(label, out, spans, literalRanges);
                        }
                        spans.add(new Span(start, out.length(), Span.LINK, href));
                        i = closeUrl + 1;
                        continue;
                    }
                }
            }
            if (c == '<') {
                int close = s.indexOf('>', i);
                if (close > 0) {
                    String inner = s.substring(i + 1, close);
                    if (inner.matches("(?i)(https?://|mailto:)[^\\s]+")) {
                        int start = out.length();
                        out.append(inner);
                        spans.add(new Span(start, out.length(), Span.LINK, inner));
                        i = close + 1;
                        continue;
                    }
                }
            }
            if ((c == '*' || c == '_' || c == '~') && i + 1 < s.length()) {
                boolean doubled = s.charAt(i + 1) == c;
                if (c == '~' && !doubled) {
                    out.append(c);
                    i++;
                    continue;
                }
                String marker = doubled ? "" + c + c : "" + c;
                int from = i + marker.length();
                // Intraword underscores (snake_case) are literal.
                boolean leftOk = c != '_' || i == 0 || !Character.isLetterOrDigit(s.charAt(i - 1));
                if (leftOk && from < s.length() && !Character.isWhitespace(s.charAt(from))) {
                    int close = findClose(s, marker, from);
                    if (close > from) {
                        int start = out.length();
                        parseInline(s.substring(from, close), out, spans, literalRanges);
                        int type = c == '~' ? Span.STRIKE : doubled ? Span.BOLD : Span.ITALIC;
                        spans.add(new Span(start, out.length(), type, null));
                        i = close + marker.length();
                        continue;
                    }
                }
            }
            out.append(c);
            i++;
        }
    }

    private static int findClose(String s, String marker, int from) {
        int at = from;
        while (true) {
            int close = s.indexOf(marker, at);
            if (close < 0) return -1;
            boolean beforeOk = !Character.isWhitespace(s.charAt(close - 1));
            boolean afterOk = marker.charAt(0) != '_' || close + marker.length() >= s.length()
                    || !Character.isLetterOrDigit(s.charAt(close + marker.length()));
            // "**" must not close a single "*" run and vice versa.
            boolean exact = marker.length() == 2
                    || close + 1 >= s.length() || s.charAt(close + 1) != marker.charAt(0);
            if (beforeOk && afterOk && exact) return close;
            at = close + marker.length();
        }
    }

    private static int matching(String s, int open, char left, char right) {
        int depth = 0;
        for (int i = open; i < s.length(); i++) {
            char c = s.charAt(i);
            if (c == '\\') {
                i++;
                continue;
            }
            if (c == left) depth++;
            else if (c == right && --depth == 0) return i;
        }
        return -1;
    }

    private static boolean isRangeCovered(int start, int end, List<Span> spans, List<int[]> literalRanges) {
        for (Span span : spans) {
            if ((span.type == Span.LINK || span.type == Span.CODE)
                    && start < span.end && end > span.start) {
                return true;
            }
        }
        for (int[] lit : literalRanges) {
            if (start < lit[1] && end > lit[0]) return true;
        }
        return false;
    }

    private static void linkifyBare(StringBuilder out, List<Span> spans, List<int[]> literalRanges) {
        String source = out.toString();
        Matcher m = BARE_WEB_URL_RE.matcher(source);
        int cursor = 0;
        while (cursor < source.length() && m.find(cursor)) {
            String lead = m.group(1);
            int start = m.start() + (lead == null ? 0 : lead.length());
            String raw = m.group(2);
            if (":".equals(lead) && !HTTP_SCHEME_RE.matcher(raw).find()) {
                cursor = start + 1;
                continue;
            }
            String url = bareUrlEnd(raw);
            String href = url.isEmpty() ? "" : normalizeBareWebUrl(url);
            int end = start + url.length();
            if (href.isEmpty() || (end < source.length() && source.charAt(end) == '@')) {
                cursor = start + 1;
                continue;
            }
            if (!isRangeCovered(start, end, spans, literalRanges)) {
                spans.add(new Span(start, end, Span.LINK, href));
            }
            cursor = Math.max(end, start + 1);
        }
    }

    private static void linkifyTaskPaths(StringBuilder out, List<Span> spans, List<int[]> literalRanges) {
        String source = out.toString();
        Matcher m = BARE_TASK_PATH_RE.matcher(source);
        int cursor = 0;
        while (cursor < source.length() && m.find(cursor)) {
            String lead = m.group(1);
            int start = m.start() + (lead == null ? 0 : lead.length());
            String trimmed = bareUrlEnd(m.group(2));
            int end = start + trimmed.length();
            if (trimmed.length() > 5 && !isRangeCovered(start, end, spans, literalRanges)) {
                spans.add(new Span(start, end, Span.LINK, trimmed));
            }
            cursor = Math.max(end, start + 1);
        }
    }

    private static void linkifyUnitAndMediaRefs(StringBuilder out, List<Span> spans, List<int[]> literalRanges) {
        Matcher m = BARE_UNIT_OR_MEDIA.matcher(out);
        while (m.find()) {
            if (!isRangeCovered(m.start(), m.end(), spans, literalRanges)) {
                spans.add(new Span(m.start(), m.end(), Span.LINK, m.group(1)));
            }
        }
    }

    // ---------------------------------------------------------- web fallback

    private static final Pattern HTML_BLOCK = Pattern.compile(
            "(?im)^\\s*<(div|table|iframe|details|svg|img|video|audio|section|figure|p|span|br|style|script)\\b");
    private static final Pattern MATH = Pattern.compile("(?s)\\$\\$.+?\\$\\$|\\\\\\[.+?\\\\\\]|\\\\\\(.+?\\\\\\)");
    private static final Pattern INLINE_MATH = Pattern.compile(
            "(?<!\\\\)\\$(?!\\s)((?:[^$\\n\\\\]|\\\\.)+?)(?<!\\s)\\$(?!\\d)");
    private static final Pattern CURRENCY_INNER = Pattern.compile("^\\d[\\d,.]*(?:\\s+.*)?$");

    /** True when the body has Mermaid, LaTeX math (display or inline) or raw HTML for rich rendering. */
    public static boolean needsWebRender(String body) {
        if (body == null || body.isEmpty()) return false;
        if (MERMAID_FENCE_RE.matcher(body).find()) return true;
        for (Block block : parse(body)) {
            if (block.kind == Kind.CODE && (block.lang.equals("mermaid") || block.lang.equals("mmd")
                    || block.lang.equals("math") || block.lang.equals("latex") || block.lang.equals("katex"))) {
                return true;
            }
        }
        String withoutCode = body.replaceAll("(?s)```.*?```", "")
                .replaceAll("(?s)~~~.*?~~~", "")
                .replaceAll("`[^`\\n]+`", "");
        if (MATH.matcher(withoutCode).find() || HTML_BLOCK.matcher(withoutCode).find()) return true;
        Matcher inline = INLINE_MATH.matcher(withoutCode);
        while (inline.find()) {
            String inner = inline.group(1);
            if (inner != null && !inner.isEmpty() && !inner.endsWith("-")
                    && !CURRENCY_INNER.matcher(inner).matches()) {
                return true;
            }
        }
        return false;
    }

    /**
     * Stabilizes an in-flight streaming Markdown buffer so incomplete fenced code blocks,
     * inline code spans, and bold markers render cleanly as formatted Markdown instead of
     * flashing raw syntax tokens mid-stream (T-0425).
     */
    public static String prepareStreamingMarkdown(String raw) {
        if (raw == null || raw.isEmpty()) return "";
        String text = raw.replace("\r\n", "\n").replace('\r', '\n');
        String[] lines = text.split("\n", -1);
        String openFence = null;
        for (String line : lines) {
            if (openFence == null) {
                Matcher fm = FENCE.matcher(line);
                if (fm.matches()) {
                    openFence = fm.group(1);
                }
            } else if (isClosingFence(line, openFence)) {
                openFence = null;
            }
        }
        if (openFence != null) {
            return text.endsWith("\n") ? (text + openFence) : (text + "\n" + openFence);
        }

        // Inspect only the trailing line outside code fences for unclosed inline code / bold.
        int lastNl = text.lastIndexOf('\n');
        String tail = lastNl >= 0 ? text.substring(lastNl + 1) : text;
        if (tail.isEmpty()) return text;

        boolean inCode = false;
        int codeStart = -1;
        int boldOpens = 0;
        int lastBoldPos = -1;
        for (int i = 0; i < tail.length(); i++) {
            char ch = tail.charAt(i);
            if (ch == '\\' && i + 1 < tail.length()) {
                i++;
                continue;
            }
            if (ch == '`') {
                if (inCode) {
                    inCode = false;
                    codeStart = -1;
                } else {
                    inCode = true;
                    codeStart = i;
                }
                continue;
            }
            if (!inCode && ch == '*' && i + 1 < tail.length() && tail.charAt(i + 1) == '*') {
                boldOpens++;
                lastBoldPos = i;
                i++;
            }
        }

        StringBuilder out = new StringBuilder(text);
        if (inCode) {
            if (codeStart == tail.length() - 1) {
                out.setLength(out.length() - 1);
            } else {
                out.append('`');
            }
        }
        if ((boldOpens & 1) == 1) {
            if (!inCode && lastBoldPos == tail.length() - 2) {
                out.setLength(out.length() - 2);
            } else {
                out.append("**");
            }
        }
        return out.toString();
    }
}
