/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.search;

import org.json.JSONObject;

import java.util.Collection;
import java.util.Locale;

/**
 * Pure-Java T-0497 AI Search fast-streaming UX helpers (parity with web {@code feed-view-state.js}):
 * concise search prompt, raw backend phase normalization, elapsed time formatting, and compact
 * collapsible tool-call aggregation.
 */
public final class AiSearchHelper {
    public static final String PHASE_THINKING = "thinking";
    public static final String PHASE_SEARCHING = "searching";
    public static final String PHASE_ANSWERING = "answering";
    public static final String PHASE_WORKING = "working";

    private AiSearchHelper() {
    }

    /**
     * Builds the concise T-0497 AI Search prompt compatible with both upgraded ({@code mode: "search"})
     * and legacy servers.
     */
    public static String buildPrompt(String query, boolean isChinese) {
        String q = query == null ? "" : query.trim();
        if (isChinese) {
            return "请作为 AI 搜索助手，结合 ARK 工作台中的相关节点与进展，简明分点回答：「"
                    + q + "」，引用节点请标注编号（如 T-xxxx）。";
        }
        return "Act as an AI search assistant. Based on relevant ARK workspace nodes and progress, "
                + "give a concise bulleted answer for \"" + q + "\" and cite node IDs (e.g. T-xxxx).";
    }

    /**
     * Maps raw backend AI stream phase tokens (e.g. {@code "thinking"}, {@code "retrieving"},
     * {@code "streaming"}, {@code "tool"}) to one of the canonical phase keys, or returns {@code ""}
     * when the caller should display the raw text verbatim.
     */
    public static String normalizePhaseKey(String rawPhase) {
        if (rawPhase == null) return PHASE_THINKING;
        String raw = rawPhase.trim();
        if (raw.isEmpty()) return PHASE_THINKING;
        String norm = raw.toLowerCase(Locale.ROOT).replaceAll("[.…\\s]+$", "");
        switch (norm) {
            case "thinking":
            case "think":
            case "reasoning":
                return PHASE_THINKING;
            case "searching":
            case "search":
            case "retrieving":
            case "lookup":
            case "indexing":
                return PHASE_SEARCHING;
            case "answering":
            case "answer":
            case "streaming":
            case "writing":
            case "generating":
            case "responding":
                return PHASE_ANSWERING;
            case "working":
            case "running":
            case "processing":
            case "tool":
            case "tools":
                return PHASE_WORKING;
            default:
                return "";
        }
    }

    /** Formats elapsed milliseconds subtly (e.g. {@code 1400} -&gt; {@code "1.4s"}, &lt;100ms -&gt; {@code ""}). */
    public static String formatElapsed(long elapsedMs) {
        if (elapsedMs < 100L) return "";
        return String.format(Locale.US, "%.1fs", elapsedMs / 1000.0);
    }

    /** Human-friendly display label for known AI search tools. */
    public static String toolDisplayName(String rawName, boolean isChinese) {
        String name = rawName == null ? "" : rawName.trim();
        if (name.isEmpty()) return isChinese ? "检索" : "Search";
        switch (name) {
            case "search_units":
                return isChinese ? "检索节点" : "Search units";
            case "get_unit":
                return isChinese ? "读取节点" : "Read unit";
            case "search_ark_docs":
                return isChinese ? "检索文档" : "Search docs";
            case "search_ui_targets":
            case "locate_ui":
                return isChinese ? "定位界面" : "Locate UI";
            default:
                return name;
        }
    }

    /** Compact tool-call aggregation model for the collapsible AI Search footer bar. */
    public static final class ToolSummary {
        public final int total;
        public final int runningCount;
        public final int errorCount;
        public final String activeToolName;

        public ToolSummary(int total, int runningCount, int errorCount, String activeToolName) {
            this.total = total;
            this.runningCount = runningCount;
            this.errorCount = errorCount;
            this.activeToolName = activeToolName == null ? "" : activeToolName;
        }

        public boolean hasRunning() {
            return runningCount > 0;
        }

        public boolean hasError() {
            return errorCount > 0;
        }
    }

    public static ToolSummary summarizeTools(Collection<JSONObject> tools) {
        if (tools == null || tools.isEmpty()) {
            return new ToolSummary(0, 0, 0, "");
        }
        int total = 0;
        int running = 0;
        int errors = 0;
        String latestRunning = "";
        String latestAny = "";
        for (JSONObject t : tools) {
            if (t == null) continue;
            total++;
            String name = t.optString("name", "tool");
            latestAny = name;
            if ("running".equals(t.optString("state"))) {
                running++;
                latestRunning = name;
            } else if (t.has("ok") && !t.optBoolean("ok", true)) {
                errors++;
            }
        }
        return new ToolSummary(total, running, errors, !latestRunning.isEmpty() ? latestRunning : latestAny);
    }
}
