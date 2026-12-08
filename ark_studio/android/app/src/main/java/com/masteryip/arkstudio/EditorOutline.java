/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import java.util.ArrayDeque;
import java.util.ArrayList;
import java.util.List;
import java.util.Locale;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/** Source positions for the Markdown and code languages supported by the Web outline. */
final class EditorOutline {
    final int level, line, offset, bodyStart;
    final String label;
    private EditorOutline(int level, int line, int offset, String label) {
        this(level, line, offset, label, offset);
    }
    private EditorOutline(int level, int line, int offset, String label, int bodyStart) {
        this.bodyStart = bodyStart;
        this.level = level;
        this.line = line;
        this.offset = offset;
        this.label = label;
    }
    private static final Pattern HEADING = Pattern.compile("^ {0,3}(#{1,6})(?:[ \\t]+(.*?))?(?:[ \\t]+#+)?[ \\t]*$");
    private static final Pattern FENCE = Pattern.compile("^ {0,3}(`{3,}|~{3,})");
    private static final Pattern PYTHON = Pattern.compile("^(?:async\\s+)?(?:def|class)\\s+(\\w+)");
    private static final Pattern GO = Pattern.compile("^(?:func\\s+(?:\\(([^)]+)\\)\\s*)?|type\\s+)(\\w+)");
    private static final Pattern JS = Pattern.compile("^(?:export\\s+)?(?:default\\s+)?(?:async\\s+|abstract\\s+|declare\\s+)?(?:class|interface|type|enum|function\\s*\\*?)\\s*([\\w$]+)");
    private static final Pattern ARROW = Pattern.compile("^(?:export\\s+)?(?:const|let|var)\\s+([\\w$]+)\\s*(?::[^=]+)?=\\s*(?:async\\s+)?(?:function\\b|\\([^)]*\\)\\s*(?::[^=]+)?=>|[\\w$]+\\s*=>)");
    private static final Pattern METHOD = Pattern.compile("^(?:(?:public|private|protected|static|readonly|override|async|get|set)\\s+)*\\*?\\s*(#?[\\w$]+)\\s*(?:<[^>]*>)?\\s*\\([^)]*\\)\\s*(?::[^{]+)?\\{?\\s*$");

    private static String headingText(String raw) {
        if (raw == null) return "";
        return com.masteryip.arkstudio.model.Markdown.inline(raw).text
                .replaceAll("<[^>]+>", "").trim();
    }

    static boolean supports(String path,boolean unit) {
        return unit || path.toLowerCase(Locale.ROOT).matches(".*\\.(?:md|markdown|go|py|js|jsx|ts|tsx|mjs|cjs)$");
    }

    static List<EditorOutline> read(String path,boolean unit,String source) {
        boolean md = unit || path.toLowerCase(Locale.ROOT).matches(".*\\.(md|markdown)$");
        List<EditorOutline> items = new ArrayList<>();
        String[] lines = source.split("\n",-1);
        int offset = 0, paraLine = 0, paraOffset = 0;
        String fence = "";
        StringBuilder paragraph = new StringBuilder();
        boolean front = md && lines.length > 1 && lines[0].trim().equals("---")
                && Pattern.compile("(?m)^(?:---|\\.\\.\\.)\\s*$").matcher(source.substring(source.indexOf('\n')+1)).find();
        boolean inClass = false;
        ArrayDeque<Integer> indents = new ArrayDeque<>();
        for (int i=0; i<lines.length; i++) {
            String raw = lines[i], t = raw.trim();
            int pos = offset;
            offset += raw.length()+1;
            if (md) {
                if (front) {
                    if (i>0 && (t.equals("---") || t.equals("..."))) front=false;
                    continue;
                }
                Matcher marker=FENCE.matcher(raw), heading=HEADING.matcher(raw.replace("\r",""));
                if (!fence.isEmpty()) {
                    if (t.length()>=fence.length() && t.chars().allMatch(ch -> ch==t.charAt(0))
                            && t.charAt(0)==fence.charAt(0)) fence="";
                } else if (marker.find()) { fence=marker.group(1); paragraph.setLength(0); }
                else if (heading.matches()) {
                    items.add(new EditorOutline(heading.group(1).length(),i+1,pos,headingText(heading.group(2)), Math.min(offset, source.length())));
                    paragraph.setLength(0);
                } else if (paragraph.length()>0 && raw.matches("^ {0,3}(?:=+|-+)[ \\t\\r]*$")) {
                    items.add(new EditorOutline(t.startsWith("=")?1:2,paraLine,paraOffset,headingText(paragraph.toString()), Math.min(offset, source.length())));
                    paragraph.setLength(0);
                } else if (t.isEmpty() || raw.startsWith("    ") || raw.startsWith("\t") || t.matches("^(?:[-*+] |\\d+[.)] |[>|]).*")) {
                    paragraph.setLength(0);
                } else {
                    if (paragraph.length()==0) {paraLine=i+1;paraOffset=pos;} else paragraph.append(' ');
                    paragraph.append(t);
                }
                continue;
            }
            int indent=raw.substring(0, raw.length()-raw.replaceFirst("^[ \\t]*","").length()).replace("\t","    ").length();
            Matcher match;
            String ext=path.toLowerCase(Locale.ROOT);
            if (ext.endsWith(".py")) {
                match=PYTHON.matcher(t);
                if (!match.find()) continue;
                while (!indents.isEmpty() && indents.peek()>=indent) indents.pop();
                items.add(new EditorOutline(indents.size()+1,i+1,pos,match.group(1)));
                indents.push(indent);
            } else if (ext.endsWith(".go")) {
                match=GO.matcher(raw);
                if (match.find()) items.add(new EditorOutline(1,i+1,pos,
                        match.group(1)==null?match.group(2):"("+match.group(1)+")."+match.group(2)));
            } else if (indent==0 && !t.isEmpty()) {
                inClass=t.matches("^(?:export )?(?:default )?(?:abstract )?class\\s+.*");
                match=JS.matcher(t);
                if (!match.find()) {match=ARROW.matcher(t); if (!match.find()) continue;}
                items.add(new EditorOutline(1,i+1,pos,match.group(1)));
            } else if (inClass && indent<=4) {
                match=METHOD.matcher(t);
                if (match.find() && !match.group(1).matches("if|for|while|switch|catch|return|with|do|try|new"))
                    items.add(new EditorOutline(2,i+1,pos,match.group(1)));
            }
        }
        return items;
    }
}
