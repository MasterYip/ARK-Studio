/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java Markdown/JSON excerpt folding and text normalization helpers for Simple Feed cards
 * and messages (extracted from {@link com.masteryip.arkstudio.model.SimpleFeedModel} in T-0454).
 */
public final class FeedExcerptParser {
    private FeedExcerptParser() {}

    private static final Pattern MD_IMAGE =
            Pattern.compile("!\\[([^\\]\\n]*)\\]\\(\\s*([^)\\s]+)\\s*\\)");
    private static final Pattern MD_LINK =
            Pattern.compile("\\[([^\\]\\n]+)\\]\\(([^)\\s]+)\\)");
    private static final Pattern CODE_FENCE =
            Pattern.compile("(?s)```[^\\n]*\\n?(.*?)```");
    private static final Pattern UNCLOSED_CODE_FENCE =
            Pattern.compile("(?s)```[^\\n]*\\n?.*$");
    private static final Pattern HTML_TAG =
            Pattern.compile("</?[A-Za-z][A-Za-z0-9-]*(?:\\s[^<>]{0,200})?/?>");
    private static final Pattern LATEX_BLOCK =
            Pattern.compile("(?s)\\$\\$.*?\\$\\$|\\\\\\[.*?\\\\\\]");
    private static final Pattern FILE_URI_OR_ABS_PATH =
            Pattern.compile("(?:file://)?/(?:data|home|usr|var|tmp|etc|opt)/[^\\s)\\]\"'<>]+");
    private static final Pattern HEX_HASH =
            Pattern.compile("\\b[0-9a-fA-F]{24,64}\\b");
    private static final Pattern EXPLICIT_ANCHOR_ID =
            Pattern.compile("\\s*\\{#[A-Za-z0-9_-]+\\}");
    private static final Pattern REVIEW_ANCHOR =
            Pattern.compile("\\b(?:unit:[A-Z]{1,6}-\\d+|media:\\d+(?:@[0-9:.-]+)?)");

    /**
     * Strips markdown headers, code fences, raw JSON objects, HTML tags, shell/code lines, image
     * tags, links, and formatting into crisp readable prose for Feed cards, capped cleanly at
     * {@code maxChars}.
     */
    public static String foldExcerpt(String text, int maxChars) {
        if (text == null || text.trim().isEmpty()) return "";
        if (maxChars <= 0) return "";
        String unwrapped = unwrapStructuredText(text);
        String cleaned = stripMarkdownLines(unwrapped)
                .replaceAll("\\((?:gpu|s|prj|job)_[0-9a-fA-F]{8,}\\)", "")
                .replaceAll("\\b(?:gpu|s|prj|job)_[0-9a-fA-F]{10,}\\b", "")
                .replace('\r', ' ')
                .replace('\n', ' ')
                .replaceAll("\\s+", " ")
                .trim();
        if (cleaned.length() <= maxChars) return cleaned;
        if (maxChars <= 1) return "…";
        int cut = maxChars - 1;
        int lastSpace = cleaned.lastIndexOf(' ', cut);
        if (lastSpace > cut - 14 && lastSpace > maxChars / 2) {
            cut = lastSpace;
        }
        return cleaned.substring(0, cut).trim() + "…";
    }

    /** Extracts human prose from a JSON field that may be a String or nested JSONObject (e.g. {@code preview: {"text":...}}). */
    public static String extractTextField(JSONObject item, String key) {
        if (item == null || key == null || !item.has(key) || item.isNull(key)) return "";
        Object raw = item.opt(key);
        if (raw == null || raw == JSONObject.NULL) return "";
        if (raw instanceof JSONObject) {
            return extractFromTextObject((JSONObject) raw);
        }
        if (raw instanceof JSONArray) {
            JSONArray arr = (JSONArray) raw;
            StringBuilder sb = new StringBuilder();
            for (int i = 0; i < arr.length() && sb.length() < 400; i++) {
                Object el = arr.opt(i);
                String part = (el instanceof JSONObject)
                        ? extractFromTextObject((JSONObject) el)
                        : (el == null ? "" : unwrapStructuredText(el.toString()));
                if (!part.isEmpty()) {
                    if (sb.length() > 0) sb.append('\n');
                    sb.append(part);
                }
            }
            return sb.toString().trim();
        }
        String s = raw.toString().trim();
        if ("null".equals(s)) return "";
        return unwrapStructuredText(s);
    }

    public static String extractFromTextObject(JSONObject obj) {
        if (obj == null) return "";
        String[] keys = {"text", "summary", "excerpt", "body", "message", "content", "reason", "prompt", "title"};
        for (String k : keys) {
            if (!obj.has(k) || obj.isNull(k)) continue;
            Object v = obj.opt(k);
            if (v instanceof JSONObject) {
                String nested = extractFromTextObject((JSONObject) v);
                if (!nested.isEmpty()) return nested;
            } else if (v != null) {
                String s = unwrapStructuredText(v.toString());
                if (!s.isEmpty()) return s;
            }
        }
        return "";
    }

    /** If a string is a serialized JSON payload (e.g. {@code {"text":"..."}}), unwraps its human prose. */
    public static String unwrapStructuredText(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        if (s.isEmpty() || "null".equals(s)) return "";
        if (s.startsWith("{") && s.contains("\"")) {
            try {
                JSONObject parsed = new JSONObject(s);
                String extracted = extractFromTextObject(parsed);
                if (!extracted.isEmpty()) return extracted;
                return "";
            } catch (Exception ignored) {
                // Truncated JSON blob like {"text":"T-0203 ...
                Matcher m = Pattern.compile("\"(?:text|summary|message|content|title|reason|prompt)\"\\s*:\\s*\"((?:[^\"\\\\]|\\\\.)*)").matcher(s);
                if (m.find()) {
                    return m.group(1)
                            .replace("\\n", "\n")
                            .replace("\\r", " ")
                            .replace("\\t", " ")
                            .replace("\\\"", "\"")
                            .replace("\\\\", "\\")
                            .trim();
                }
                if (s.matches("^\\{\\s*\"[A-Za-z0-9_.-]+\"\\s*:.*")) return "";
            }
        }
        return s;
    }

    public static String cleanTitle(String raw) {
        String s = unwrapStructuredText(raw);
        if (s.isEmpty()) return "";
        s = EXPLICIT_ANCHOR_ID.matcher(s).replaceAll("");
        s = HTML_TAG.matcher(s).replaceAll("");
        s = s.replaceAll("\\s+", " ").trim();
        return s;
    }

    public static String cleanAuthorLabel(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        if (s.isEmpty()) return "";
        int hash = s.indexOf('#');
        if (hash > 0) s = s.substring(0, hash);
        if (s.startsWith("agent:") && s.length() > 6) s = s.substring(6);
        else if (s.startsWith("human:") && s.length() > 6) s = s.substring(6);
        if ("ui".equalsIgnoreCase(s)) return "ARK";
        if ("antigravity".equalsIgnoreCase(s)) return "Antigravity";
        if ("codex".equalsIgnoreCase(s)) return "Codex";
        if ("claude".equalsIgnoreCase(s)) return "Claude";
        return s.trim();
    }

    public static String stripMarkdownLines(String raw) {
        if (raw == null || raw.trim().isEmpty()) return "";
        String s = CODE_FENCE.matcher(raw).replaceAll(" ");
        s = UNCLOSED_CODE_FENCE.matcher(s).replaceAll(" ");
        s = LATEX_BLOCK.matcher(s).replaceAll(" ");
        s = MD_IMAGE.matcher(s).replaceAll("");
        s = MD_LINK.matcher(s).replaceAll("$1");
        s = HTML_TAG.matcher(s).replaceAll(" ");
        s = EXPLICIT_ANCHOR_ID.matcher(s).replaceAll("");
        s = REVIEW_ANCHOR.matcher(s).replaceAll("");
        s = FILE_URI_OR_ABS_PATH.matcher(s).replaceAll(" ");
        s = HEX_HASH.matcher(s).replaceAll("");

        StringBuilder out = new StringBuilder();
        for (String rawLine : s.split("\\r?\\n")) {
            String line = rawLine.trim();
            if (line.isEmpty()) continue;
            if (line.matches("^[-*_]{3,}$") || line.matches("^\\|?[\\s:-]+\\|?[\\s|:-]*$")) continue;
            if (looksLikeCodeOrJsonLine(line)) continue;
            line = line.replaceFirst("^#{1,6}\\s+", "");
            line = line.replaceFirst("^>+\\s*", "");
            line = line.replaceFirst("^(?:[-*+]|\\d+[.)])\\s+", "");
            line = line.replaceAll("\\*\\*([^*]+)\\*\\*", "$1")
                    .replaceAll("__([^_]+)__", "$1")
                    .replaceAll("\\*([^*]+)\\*", "$1")
                    .replaceAll("_([^_]+)_", "$1")
                    .replaceAll("~~([^~]+)~~", "$1")
                    .replaceAll("`([^`]+)`", "$1")
                    .replace('|', ' ')
                    .replaceAll("\\s+", " ")
                    .trim();
            if (line.isEmpty() || looksLikeCodeOrJsonLine(line)) continue;
            if (out.length() > 0) out.append('\n');
            out.append(line);
        }
        return out.toString();
    }

    /** Returns true for lines that are raw code, JSON, shell commands, stack traces, or logs. */
    public static boolean looksLikeCodeOrJsonLine(String line) {
        if (line == null || line.isEmpty()) return true;
        String t = line.trim();
        if ((t.startsWith("{") && t.contains("\":")) || (t.startsWith("[{") && t.contains("\":"))) return true;
        if (t.startsWith("```") || t.startsWith("~~~")) return true;
        if (t.matches("^(?:import|package|public|private|protected|class|interface|enum|func|def|const|let|var|return|from|export|typedef|struct|async|await)\\s+.*")) {
            return true;
        }
        if (t.matches("^(?:\\$\\s+|git\\s+|cd\\s+|python3?\\s+|bash\\s+|sh\\s+|adb\\s+|curl\\s+|npm\\s+|gradle\\s+|./gradlew\\s+|go\\s+test\\s+|pytest\\s+).*")) {
            return true;
        }
        if (t.startsWith("at ") && t.contains("(") && t.endsWith(")")) return true;
        if (t.startsWith("Traceback (most recent call last)")) return true;
        if (t.endsWith(";") && (t.contains("(") || t.contains("="))) return true;
        // High code-punctuation density on non-CJK lines (e.g. "foo.bar(baz, qux) => { ... }")
        boolean hasCjk = false;
        int codePunct = 0;
        for (int i = 0; i < t.length(); i++) {
            char ch = t.charAt(i);
            if (ch >= 0x4E00 && ch <= 0x9FFF) { hasCjk = true; break; }
            if (ch == '{' || ch == '}' || ch == ';' || ch == '<' || ch == '>' || ch == '=' || ch == '[' || ch == ']') {
                codePunct++;
            }
        }
        return !hasCjk && t.length() >= 12 && codePunct >= 4 && (codePunct * 100 / t.length()) >= 18;
    }

    public static String str(JSONObject o, String key) {
        if (o == null || o.isNull(key)) return "";
        String v = o.optString(key, "");
        return "null".equals(v) ? "" : v.trim();
    }

    public static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.trim().isEmpty()) return v.trim();
        }
        return "";
    }
}
