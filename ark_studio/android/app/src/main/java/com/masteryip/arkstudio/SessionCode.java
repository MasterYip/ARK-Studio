/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.graphics.Typeface;
import android.text.SpannableString;
import android.text.SpannableStringBuilder;
import android.text.Spanned;
import android.text.style.BackgroundColorSpan;
import android.text.style.ForegroundColorSpan;
import android.text.style.StyleSpan;

import com.masteryip.arkstudio.ui.Ui;

import java.util.Arrays;
import java.util.HashSet;
import java.util.Set;

/** Theme-aware inert spans for syntax-highlighted code and unified diffs in Session threads. */
public final class SessionCode {
    private static final Set<String> LANGUAGES =
            words(
                    "bash bat c cpp csharp css go html ini java javascript json jsonl jsx markdown"
                        + " powershell python ruby rust sh sql toml tsx typescript xml yaml");
    private static final Set<String> C_STYLE =
            words("c cpp csharp java go rust javascript jsx typescript tsx");
    private static final Set<String> HASH = words("python bash sh powershell ruby yaml toml ini");
    private static final Set<String> JS =
            words(
                    "async await break case catch class const continue debugger default delete do"
                        + " else export extends false finally for from function if import in"
                        + " instanceof let new null of return static super switch this throw true"
                        + " try typeof undefined var void while yield");
    private static final Set<String> TS =
            words(
                    "abstract any as async await boolean break case catch class const continue"
                        + " declare default delete do else enum export extends false finally for"
                        + " from function if implements import in instanceof interface let"
                        + " namespace never new null number of private protected public readonly"
                        + " return static string super switch this throw true try type typeof"
                        + " undefined var void while yield");
    private static final Set<String> PYTHON =
            words(
                    "and as assert async await break class continue def del elif else except False"
                        + " finally for from global if import in is lambda None nonlocal not or"
                        + " pass raise return True try while with yield self print");
    private static final Set<String> SHELL =
            words(
                    "case do done elif else esac fi for function if in select then until while time"
                        + " export local readonly return echo cd set unset");
    private static final Set<String> SQL =
            words(
                    "select from where insert into update delete create table drop alter join left"
                        + " right inner outer on group by order having limit offset as and or not"
                        + " null values union distinct");
    private static final Set<String> YAML = words("true false null yes no on off");
    private static final Set<String> LITERAL = words("true false null True False None undefined");

    // Dark theme palette (VS Code Dark+ style)
    private static final int DARK_STRING = 0xffce9178,
            DARK_KEYWORD = 0xffc586c0,
            DARK_COMMENT = 0xff6a9955,
            DARK_NUMBER = 0xffb5cea8,
            DARK_LIT = 0xff569cd6;

    // Light theme palette (high-contrast legible tones on light code surfaces)
    private static final int LIGHT_STRING = 0xff047857,
            LIGHT_KEYWORD = 0xff7c3aed,
            LIGHT_COMMENT = 0xff64748b,
            LIGHT_NUMBER = 0xffb45309,
            LIGHT_LIT = 0xff2563eb;

    private static Set<String> words(String words) {
        return new HashSet<>(Arrays.asList(words.split(" ")));
    }

    private static Set<String> keywords(String lang) {
        switch (lang) {
            case "python":
                return PYTHON;
            case "typescript":
            case "tsx":
                return TS;
            case "bash":
            case "sh":
                return SHELL;
            case "sql":
                return SQL;
            case "ini":
            case "yaml":
            case "toml":
                return YAML;
            case "markdown":
            case "json":
            case "jsonl":
                return java.util.Collections.emptySet();
            default:
                return JS;
        }
    }

    public static CharSequence highlight(Context c, String text, String language) {
        return highlight(text, language, c != null && Ui.isDark(c));
    }

    public static CharSequence highlight(String text, String language) {
        return highlight(text, language, true);
    }

    public static CharSequence highlight(String text, String language, boolean dark) {
        if (text == null || text.length() > 80000 || language == null || !LANGUAGES.contains(language)) {
            return text == null ? "" : text;
        }
        int cString = dark ? DARK_STRING : LIGHT_STRING;
        int cKeyword = dark ? DARK_KEYWORD : LIGHT_KEYWORD;
        int cComment = dark ? DARK_COMMENT : LIGHT_COMMENT;
        int cNumber = dark ? DARK_NUMBER : LIGHT_NUMBER;
        int cLit = dark ? DARK_LIT : LIGHT_LIT;
        Set<String> keys = keywords(language);
        SpannableString result = new SpannableString(text);
        for (int i = 0, n = text.length(); i < n; ) {
            int start = i, color = 0;
            char ch = text.charAt(i++);
            String end = null;
            if (C_STYLE.contains(language) && text.startsWith("//", start)
                    || HASH.contains(language) && ch == '#'
                    || "sql".equals(language) && text.startsWith("--", start)
                    || "bat".equals(language) && text.startsWith("::", start)) end = "\n";
            else if ((C_STYLE.contains(language) || "css".equals(language))
                    && text.startsWith("/*", start)) end = "*/";
            else if (("html".equals(language) || "xml".equals(language))
                    && text.startsWith("<!--", start)) end = "-->";
            if (end != null) {
                int matched = text.indexOf(end, i);
                i = matched < 0 ? n : matched + ("\n".equals(end) ? 0 : end.length());
                color = cComment;
            } else if (ch == '"' || ch == '\'' || ch == 96) {
                while (i < n) {
                    char next = text.charAt(i++);
                    if (next == '\\' && i < n) {
                        i++;
                        continue;
                    }
                    if (next == ch) {
                        color = cString;
                        break;
                    }
                    if (next == '\n' && ch != 96) break;
                }
            } else if (ch >= '0' && ch <= '9') {
                while (i < n && Character.isDigit(text.charAt(i))) i++;
                if (i + 1 < n && text.charAt(i) == '.' && Character.isDigit(text.charAt(i + 1))) {
                    i++;
                    while (i < n && Character.isDigit(text.charAt(i))) i++;
                }
                color = cNumber;
            } else if (Character.isLetter(ch) || ch == '_' || ch == '$') {
                while (i < n
                        && (Character.isLetterOrDigit(text.charAt(i))
                                || text.charAt(i) == '_'
                                || text.charAt(i) == '$')) i++;
                String token = text.substring(start, i);
                if (LITERAL.contains(token)) color = cLit;
                else if (keys.contains(token)) color = cKeyword;
            }
            if (color != 0)
                result.setSpan(
                        new ForegroundColorSpan(color), start, i, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            if (color == cComment)
                result.setSpan(
                        new StyleSpan(Typeface.ITALIC), start, i, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
        }
        return result;
    }

    /** Classifies one line of a unified or apply_patch diff for coloring. */
    static String diffLineKind(String line) {
        if (line == null) return "";
        if (line.startsWith("@@") || line.startsWith("*** ") || line.startsWith("+++ ") || line.startsWith("--- ")) {
            return "hunk";
        }
        if (line.startsWith("+")) return "add";
        if (line.startsWith("-")) return "del";
        return "";
    }

    static boolean looksLikeDiff(String text) {
        if (text == null || text.isEmpty()) return false;
        int markers = 0;
        String[] lines = text.split("\n", 24);
        for (String line : lines) {
            String kind = diffLineKind(line);
            if ("hunk".equals(kind)) return true;
            if ("add".equals(kind) || "del".equals(kind)) markers++;
        }
        return markers >= 3;
    }

    public static CharSequence highlightDiff(Context c, String text) {
        if (text == null || text.isEmpty()) return "";
        SpannableStringBuilder sb = new SpannableStringBuilder();
        String[] lines = text.split("\n", -1);
        int okFg = Ui.ok(c), okBg = Ui.okSoft(c);
        int delFg = Ui.danger(c), delBg = Ui.dangerSoft(c);
        int hunkFg = Ui.color(c, R.color.ark_link);
        for (int i = 0; i < lines.length; i++) {
            int start = sb.length();
            sb.append(lines[i]);
            int end = sb.length();
            if (i + 1 < lines.length) sb.append('\n');
            if (end <= start) continue;
            String kind = diffLineKind(lines[i]);
            if ("add".equals(kind)) {
                sb.setSpan(new ForegroundColorSpan(okFg), start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                sb.setSpan(new BackgroundColorSpan(okBg), start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            } else if ("del".equals(kind)) {
                sb.setSpan(new ForegroundColorSpan(delFg), start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                sb.setSpan(new BackgroundColorSpan(delBg), start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            } else if ("hunk".equals(kind)) {
                sb.setSpan(new ForegroundColorSpan(hunkFg), start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
                sb.setSpan(new StyleSpan(Typeface.BOLD), start, end, Spanned.SPAN_EXCLUSIVE_EXCLUSIVE);
            }
        }
        return sb;
    }

    private SessionCode() {}
}
