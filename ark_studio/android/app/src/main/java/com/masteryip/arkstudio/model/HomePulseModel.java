/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;
import java.util.Locale;

/**
 * Pure model for {@code overview.runtime_pulse} and {@code project.pulse} (T-0257 Phases 2 & 3),
 * aligned with Web {@code home-widgets-model.js} and {@code views/overview.js}.
 */
public final class HomePulseModel {
    public static final int SERIES_COUNT = 8;

    /**
     * 8-color ARK series palette matching Web {@code --hw-series-0..7} (explicitly NO red so red
     * stays reserved for error/alert states).
     */
    private static final int[] SERIES_LIGHT = {
            0xFF2563EB, // 0: accent blue
            0xFF057958, // 1: green
            0xFF7C3AED, // 2: violet
            0xFFD97706, // 3: amber
            0xFF0284C7, // 4: sky
            0xFFDB2777, // 5: pink
            0xFF0D9488, // 6: teal
            0xFFEA580C, // 7: orange
    };

    private static final int[] SERIES_DARK = {
            0xFF3B82F6, // 0: accent blue
            0xFF34D399, // 1: green
            0xFFA78BFA, // 2: violet
            0xFFF59E0B, // 3: amber
            0xFF38BDF8, // 4: sky
            0xFFF472B6, // 5: pink
            0xFF2DD4BF, // 6: teal
            0xFFFB923C, // 7: orange
    };

    public static int seriesColor(int index, boolean dark) {
        int i = Math.floorMod(index, SERIES_COUNT);
        return dark ? SERIES_DARK[i] : SERIES_LIGHT[i];
    }

    /** Compact human token formatter matching Web {@code fmtTokens(n)}: 12450 -> "12.5k", 1420000 -> "1.4M". */
    public static String fmtTokens(long n) {
        long v = Math.max(0L, n);
        if (v >= 1_000_000L) return String.format(Locale.US, "%.1fM", v / 1_000_000.0);
        if (v >= 1_000L) return String.format(Locale.US, "%.1fk", v / 1_000.0);
        return String.valueOf(v);
    }

    /** Returns {@code true} when the server's overview response includes {@code runtime_pulse}. */
    public static boolean hasRuntimePulse(JSONObject overview) {
        return overview != null && overview.optJSONObject("runtime_pulse") != null;
    }

    public enum Health {
        HEALTHY("healthy"),
        ATTENTION("attention"),
        ALERT("alert"),
        IDLE("idle");

        public final String id;

        Health(String id) {
            this.id = id;
        }

        public static Health from(String raw) {
            if (raw == null) return IDLE;
            switch (raw.trim().toLowerCase(Locale.ROOT)) {
                case "alert": return ALERT;
                case "attention": return ATTENTION;
                case "healthy": return HEALTHY;
                default: return IDLE;
            }
        }
    }

    // -------------------------------------------------------- NeedsBreakdown

    public static final class NeedsBreakdown {
        public final int approval, approvalUnread;
        public final int acceptance, acceptanceUnread;
        public final int decision, decisionUnread;
        public final int replies, repliesUnread, repliesTotal;
        public final int agent, agentUnread;
        public final int assigned, assignedUnread;
        public final int blocked, overdue;
        public final int unread, total;

        public NeedsBreakdown(
                int approval, int approvalUnread,
                int acceptance, int acceptanceUnread,
                int decision, int decisionUnread,
                int replies, int repliesUnread, int repliesTotal,
                int agent, int agentUnread,
                int assigned, int assignedUnread,
                int blocked, int overdue,
                int unread, int total) {
            this.approval = Math.max(0, approval);
            this.approvalUnread = Math.max(0, approvalUnread);
            this.acceptance = Math.max(0, acceptance);
            this.acceptanceUnread = Math.max(0, acceptanceUnread);
            this.decision = Math.max(0, decision);
            this.decisionUnread = Math.max(0, decisionUnread);
            this.replies = Math.max(0, replies);
            this.repliesUnread = Math.max(0, repliesUnread);
            this.repliesTotal = Math.max(0, repliesTotal);
            this.agent = Math.max(0, agent);
            this.agentUnread = Math.max(0, agentUnread);
            this.assigned = Math.max(0, assigned);
            this.assignedUnread = Math.max(0, assignedUnread);
            this.blocked = Math.max(0, blocked);
            this.overdue = Math.max(0, overdue);
            this.unread = Math.max(0, unread);
            this.total = Math.max(0, total);
        }

        public static NeedsBreakdown parse(JSONObject nb) {
            if (nb == null) {
                return new NeedsBreakdown(0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0);
            }
            int approval = nb.optInt("approval", 0);
            int approvalU = nb.has("approval_unread") ? nb.optInt("approval_unread", approval) : approval;
            int acceptance = nb.optInt("acceptance", 0);
            int acceptanceU = nb.has("acceptance_unread") ? nb.optInt("acceptance_unread", acceptance) : acceptance;
            int decision = nb.optInt("decision", 0);
            int decisionU = nb.has("decision_unread") ? nb.optInt("decision_unread", decision) : decision;
            int replies = nb.optInt("replies", 0);
            int repliesU = nb.has("replies_unread") ? nb.optInt("replies_unread", replies) : replies;
            int repliesT = nb.has("replies_total") ? nb.optInt("replies_total", replies) : replies;
            int agent = nb.optInt("agent", 0);
            int agentU = nb.has("agent_unread") ? nb.optInt("agent_unread", agent) : agent;
            int assigned = nb.optInt("assigned", 0);
            int assignedU = nb.has("assigned_unread") ? nb.optInt("assigned_unread", assigned) : assigned;
            int blocked = nb.optInt("blocked", 0);
            int overdue = nb.optInt("overdue", 0);
            int total = nb.has("total") ? nb.optInt("total", 0)
                    : (approval + acceptance + decision + repliesT + assigned + agent);
            int unread = nb.has("unread") ? nb.optInt("unread", total)
                    : (approvalU + acceptanceU + decisionU + repliesU + assignedU + agentU);
            return new NeedsBreakdown(
                    approval, approvalU,
                    acceptance, acceptanceU,
                    decision, decisionU,
                    replies, repliesU, repliesT,
                    agent, agentU,
                    assigned, assignedU,
                    blocked, overdue,
                    unread, total);
        }

        /**
         * Reconciles server breakdown against live client-side merged Needs entries (mirroring Web's
         * {@code syncedRuntimePulse} so the top Command Strip and Needs You section never disagree).
         */
        public NeedsBreakdown reconcile(List<JSONObject> liveEntries, boolean hasLiveSessions) {
            if (liveEntries == null) return this;
            int app = 0, appU = 0;
            int acc = 0, accU = 0;
            int dec = 0, decU = 0;
            int rep = 0, repU = 0;
            int asg = 0, asgU = 0;
            int ag = 0, agU = 0;
            for (JSONObject item : liveEntries) {
                if (item == null) continue;
                boolean isNew = item.optBoolean("new", false);
                String centerKind = item.optString("_center_kind", "");
                if (centerKind.isEmpty()) {
                    centerKind = "decision".equals(NeedsCards.kind(item)) ? "decision" : "review";
                }
                switch (centerKind) {
                    case "decision":
                        dec++;
                        if (isNew) decU++;
                        break;
                    case "review":
                        if ("approval".equalsIgnoreCase(item.optString("review_kind", ""))) {
                            app++;
                            if (isNew) appU++;
                        } else {
                            acc++;
                            if (isNew) accU++;
                        }
                        break;
                    case "reply":
                        rep++;
                        if (isNew) repU++;
                        break;
                    case "assigned":
                        asg++;
                        if (isNew) asgU++;
                        break;
                    case "session":
                        ag++;
                        if (isNew || "waiting".equals(item.optString("state"))
                                || "approval".equals(item.optString("state"))) {
                            agU++;
                        }
                        break;
                    default:
                        break;
                }
            }
            if (!hasLiveSessions) {
                ag = this.agent;
                agU = this.agentUnread;
            }
            int nextTotal = app + acc + dec + rep + asg + ag;
            int nextUnread = appU + accU + decU + repU + asgU + agU;
            return new NeedsBreakdown(
                    app, appU,
                    acc, accU,
                    dec, decU,
                    repU, repU, rep,
                    ag, agU,
                    asg, asgU,
                    blocked, overdue,
                    nextUnread, nextTotal);
        }

        public JSONObject toJson() throws JSONException {
            return new JSONObject()
                    .put("approval", approval).put("approval_unread", approvalUnread)
                    .put("acceptance", acceptance).put("acceptance_unread", acceptanceUnread)
                    .put("decision", decision).put("decision_unread", decisionUnread)
                    .put("replies", replies).put("replies_unread", repliesUnread).put("replies_total", repliesTotal)
                    .put("agent", agent).put("agent_unread", agentUnread)
                    .put("assigned", assigned).put("assigned_unread", assignedUnread)
                    .put("blocked", blocked).put("overdue", overdue)
                    .put("unread", unread).put("total", total);
        }
    }

    // ------------------------------------------------------------- Agents

    public static final class AgentItem {
        public final String id, title, state, provider, model, lastAt, taskRef;
        public String projectId;
        public final boolean stalled;
        public final int subagentsRunning, bgTasksRunning, childSessions, childSessionsRunning;
        public final int colorIndex;
        public final long tokensIn, tokensOut, tokens;

        public AgentItem(String id, String title, String state, String provider, String model,
                String lastAt, String taskRef, boolean stalled, int subagentsRunning, int bgTasksRunning,
                int childSessions, int childSessionsRunning, int colorIndex, long tokensIn, long tokensOut,
                long tokens) {
            this.id = id; this.title = title; this.state = state; this.provider = provider;
            this.model = model; this.lastAt = lastAt; this.taskRef = taskRef;
            this.stalled = stalled;
            this.subagentsRunning = Math.max(0, subagentsRunning);
            this.bgTasksRunning = Math.max(0, bgTasksRunning);
            this.childSessions = Math.max(0, childSessions);
            this.childSessionsRunning = Math.max(0, childSessionsRunning);
            this.colorIndex = Math.floorMod(colorIndex, SERIES_COUNT);
            this.tokensIn = Math.max(0L, tokensIn); this.tokensOut = Math.max(0L, tokensOut);
            this.tokens = Math.max(0L, tokens);
            this.projectId = "";
        }
        public static AgentItem parse(JSONObject o, int fallbackIndex) {
            long total = o.optLong("tokens", 0L);
            long tIn = o.optLong("tokens_in", 0L);
            long tOut = o.optLong("tokens_out", 0L);
            if (total <= 0L) total = tIn + tOut;
            if (tIn <= 0L && total > 0L) tIn = Math.round(total * 0.75);
            if (tOut <= 0L && total > 0L) tOut = Math.max(0L, total - tIn);
            int colorIdx = o.has("color_index") && !o.isNull("color_index")
                    ? o.optInt("color_index", fallbackIndex) : fallbackIndex;
            String id = str(o, "id");
            String title = firstNonEmpty(str(o, "title"), id);
            String state = firstNonEmpty(str(o, "state"), str(o, "status"), "idle");
            String provider = firstNonEmpty(str(o, "provider"), str(o, "platform"), str(o, "agent"));
            String model = str(o, "model");
            String lastAt = firstNonEmpty(str(o, "last_at"), str(o, "last_activity_at"), str(o, "created_at"));
            String taskRef = str(o, "task_ref");
            int sub = o.has("subagents_running") ? o.optInt("subagents_running", 0) : o.optInt("subagents", 0);
            int bg = o.has("bg_tasks_running") ? o.optInt("bg_tasks_running", 0) : o.optInt("bg_tasks", 0);
            return new AgentItem(id, title, state, provider, model, lastAt, taskRef, o.optBoolean("stalled", false),
                    sub, bg, o.optInt("child_sessions", 0), o.optInt("child_sessions_running", 0),
                    colorIdx, tIn, tOut, total);
        }
    }

    public static final class AgentsSummary {
        public final int running, waiting, errored, stalled, total;
        public final List<AgentItem> items;

        public AgentsSummary(int running, int waiting, int errored, int stalled, int total, List<AgentItem> items) {
            this.running = Math.max(0, running);
            this.waiting = Math.max(0, waiting);
            this.errored = Math.max(0, errored);
            this.stalled = Math.max(0, stalled);
            this.items = Collections.unmodifiableList(new ArrayList<>(items));
            this.total = Math.max(this.items.size(), Math.max(0, total));
        }

        public static AgentsSummary parse(JSONObject ag) {
            if (ag == null) return new AgentsSummary(0, 0, 0, 0, 0, Collections.emptyList());
            List<AgentItem> list = new ArrayList<>();
            JSONArray raw = ag.optJSONArray("items");
            for (int i = 0; raw != null && i < raw.length(); i++) {
                JSONObject o = raw.optJSONObject(i);
                if (o != null) list.add(AgentItem.parse(o, i));
            }
            return new AgentsSummary(
                    ag.optInt("running", 0),
                    ag.optInt("waiting", 0),
                    ag.optInt("errored", 0),
                    ag.optInt("stalled", 0),
                    ag.optInt("total", list.size()),
                    list);
        }
    }

    // -------------------------------------------------------- TokenSeries

    public static final class TokenSessionSeries {
        public final String id, title, state;
        public final boolean stalled;
        public final int childSessions, colorIndex;
        public final long totalTokens, tokens1h;
        public final long[] buckets;

        public TokenSessionSeries(
                String id, String title, String state, boolean stalled,
                int childSessions, int colorIndex, long totalTokens, long tokens1h, long[] buckets) {
            this.id = id;
            this.title = title;
            this.state = state;
            this.stalled = stalled;
            this.childSessions = Math.max(0, childSessions);
            this.colorIndex = Math.floorMod(colorIndex, SERIES_COUNT);
            this.totalTokens = Math.max(0L, totalTokens);
            this.tokens1h = Math.max(0L, tokens1h);
            this.buckets = buckets == null ? new long[0] : buckets.clone();
        }

        public static TokenSessionSeries parse(JSONObject s, int fallbackIndex) {
            long[] buckets = parseLongBuckets(s.optJSONArray("buckets"));
            long sum = 0L;
            for (long v : buckets) sum += v;
            long t1h = s.has("tokens_1h") && !s.isNull("tokens_1h") ? Math.max(0L, s.optLong("tokens_1h", sum)) : sum;
            long total = s.has("total_tokens") && !s.isNull("total_tokens") ? Math.max(0L, s.optLong("total_tokens", t1h)) : t1h;
            int colorIdx = s.has("color_index") && !s.isNull("color_index")
                    ? s.optInt("color_index", fallbackIndex) : fallbackIndex;
            String id = str(s, "id");
            return new TokenSessionSeries(
                    id,
                    firstNonEmpty(str(s, "title"), id),
                    firstNonEmpty(str(s, "state"), "idle"),
                    s.optBoolean("stalled", false),
                    s.optInt("child_sessions", 0),
                    colorIdx,
                    total,
                    t1h,
                    buckets);
        }
    }

    public static final class TokenSeries {
        public final int windowMin, bucketMin, sessionCount, runningCount;
        public final long[] buckets;
        public final List<TokenSessionSeries> sessions;

        public TokenSeries(int windowMin, int bucketMin, long[] buckets, List<TokenSessionSeries> sessions) {
            this(windowMin, bucketMin, buckets, sessions, -1, -1);
        }

        public TokenSeries(
                int windowMin, int bucketMin, long[] buckets, List<TokenSessionSeries> sessions,
                int sessionCount, int runningCount) {
            this.windowMin = windowMin > 0 ? windowMin : 60;
            this.bucketMin = bucketMin > 0 ? bucketMin : 5;
            this.buckets = buckets == null ? new long[0] : buckets.clone();
            this.sessions = Collections.unmodifiableList(new ArrayList<>(sessions));
            int runCalc = 0;
            for (TokenSessionSeries s : this.sessions) {
                if (s != null && HomeBoardCompactFormat.isRunningAgentState(s.state)) runCalc++;
            }
            this.sessionCount = Math.max(this.sessions.size(), sessionCount);
            this.runningCount = runningCount >= 0 ? runningCount : runCalc;
        }

        public static TokenSeries parse(JSONObject ts) {
            if (ts == null) return new TokenSeries(60, 5, new long[0], Collections.emptyList());
            long[] totalBuckets = parseLongBuckets(ts.optJSONArray("buckets"));
            List<TokenSessionSeries> sessions = new ArrayList<>();
            JSONArray raw = ts.optJSONArray("sessions");
            for (int i = 0; raw != null && i < raw.length(); i++) {
                JSONObject o = raw.optJSONObject(i);
                if (o != null) sessions.add(TokenSessionSeries.parse(o, i));
            }
            return new TokenSeries(
                    ts.optInt("window_min", ts.optInt("window_minutes", 60)),
                    ts.optInt("bucket_min", 5),
                    totalBuckets,
                    sessions,
                    ts.has("session_count") ? ts.optInt("session_count", sessions.size()) : -1,
                    ts.has("running_count") ? ts.optInt("running_count", -1) : -1);
        }

        public long totalInWindow() {
            long sum = 0L;
            for (long v : buckets) sum += v;
            if (sum > 0L) return sum;
            for (TokenSessionSeries s : sessions) sum += s.tokens1h;
            return sum;
        }

        public long peakBucket() {
            long peak = 0L;
            for (long v : buckets) if (v > peak) peak = v;
            for (TokenSessionSeries s : sessions) {
                for (long v : s.buckets) if (v > peak) peak = v;
            }
            return peak;
        }

        public boolean hasTraffic() {
            return totalInWindow() > 0L;
        }
    }

    /**
     * Downsamples high-resolution token buckets (e.g. T-0332 60/72/84/96/120 buckets) into
     * 12..{@code maxCells} integer-grouped capsule cells by summing each group, preserving exact
     * total tokens while keeping mobile swimlane cells wide and legible.
     */
    public static long[] downsampleBuckets(long[] buckets, int maxCells) {
        if (buckets == null || buckets.length == 0) return new long[0];
        if (maxCells <= 0 || buckets.length <= maxCells) return buckets.clone();
        int minPreferred = Math.min(12, maxCells);
        int cells = maxCells;
        for (int c = maxCells; c >= minPreferred; c--) {
            if (buckets.length % c == 0) {
                cells = c;
                break;
            }
        }
        long[] out = new long[cells];
        for (int c = 0; c < cells; c++) {
            int start = (int) ((long) c * buckets.length / cells);
            int end = (int) ((long) (c + 1) * buckets.length / cells);
            long sum = 0L;
            for (int i = start; i < end; i++) sum += buckets[i];
            out[c] = sum;
        }
        return out;
    }

    // ---------------------------------------------------------------- GPU

    public static final class GpuSlot {
        public final int index;
        public final double utilPct, ownUtilPct, memPct, ownMemPct;
        public final int memUsedMb, memTotalMb, ownMemMb;
        public final boolean ours, free;
        public final List<String> tasks;

        public GpuSlot(
                int index, double utilPct, double ownUtilPct, double memPct, double ownMemPct,
                int memUsedMb, int memTotalMb, int ownMemMb, boolean ours, boolean free, List<String> tasks) {
            this.index = index;
            this.utilPct = Math.max(0.0, utilPct);
            this.ownUtilPct = Math.max(0.0, ownUtilPct);
            this.memPct = Math.max(0.0, memPct);
            this.ownMemPct = Math.max(0.0, ownMemPct);
            this.memUsedMb = Math.max(0, memUsedMb);
            this.memTotalMb = Math.max(0, memTotalMb);
            this.ownMemMb = Math.max(0, ownMemMb);
            this.ours = ours;
            this.free = free;
            this.tasks = Collections.unmodifiableList(new ArrayList<>(tasks));
        }

        public static GpuSlot parse(JSONObject s, int fallbackIndex) {
            double util = firstDouble(s, "util_pct", "utilization_pct", "utilization");
            double ownUtil = Math.max(0.0, s.optDouble("own_util_pct", 0.0));
            double mem = firstDouble(s, "mem_pct", "occupancy_pct", null);
            double ownMem = Math.max(0.0, s.optDouble("own_mem_pct", 0.0));
            boolean ours = s.optBoolean("ours", false) || "ours".equals(str(s, "state"));
            List<String> tasks = new ArrayList<>();
            JSONArray rawTasks = s.optJSONArray("tasks");
            for (int i = 0; rawTasks != null && i < rawTasks.length(); i++) {
                String t = rawTasks.optString(i, "").trim();
                if (!t.isEmpty()) tasks.add(t);
            }
            if (!ours && !tasks.isEmpty()) {
                ours = true;
            }
            // T-0396: On remote/containerized GPU servers where `/proc/$pid/environ` does not expose
            // `ARK_GPU_JOB_ID`, the queue still flags allocated slots with `ours=true` while
            // process-level `own_util_pct`/`own_mem_pct` remain 0. Attribute the occupied slot's
            // measured utilization & VRAM as estimated own share so the blue bar never vanishes.
            if (ours && ownUtil <= 0.0 && ownMem <= 0.0) {
                ownUtil = Math.min(100.0, util);
                ownMem = Math.min(100.0, mem);
            }
            boolean free;
            if (s.has("free") && !s.isNull("free")) {
                free = s.optBoolean("free", false);
            } else {
                String state = str(s, "state");
                free = !ours && (!state.isEmpty() ? "free".equals(state) : (util < 15.0 && mem < 20.0));
            }
            return new GpuSlot(
                    s.has("index") && !s.isNull("index") ? s.optInt("index", fallbackIndex) : fallbackIndex,
                    Math.max(util, ownUtil), ownUtil,
                    Math.max(mem, ownMem), ownMem,
                    s.has("mem_used_mb") ? s.optInt("mem_used_mb", 0) : s.optInt("memory_used_mb", 0),
                    s.has("mem_total_mb") ? s.optInt("mem_total_mb", 0) : s.optInt("memory_total_mb", 0),
                    s.optInt("own_mem_mb", 0),
                    ours, free, tasks);
        }
    }

    public static final class GpuServer {
        public final String name;
        public final boolean occupiedByUs;
        public final int oursGpus, freeGpus, totalGpus;
        public final double avgUtilPct, ownUtilPct, avgMemPct, ownMemPct;
        public final List<GpuSlot> slots;

        public GpuServer(
                String name, boolean occupiedByUs, int oursGpus, int freeGpus, int totalGpus,
                double avgUtilPct, double ownUtilPct, double avgMemPct, double ownMemPct, List<GpuSlot> slots) {
            this.name = name;
            this.occupiedByUs = occupiedByUs;
            this.oursGpus = Math.max(0, oursGpus);
            this.freeGpus = Math.max(0, freeGpus);
            this.totalGpus = Math.max(0, totalGpus);
            this.avgUtilPct = Math.max(0.0, avgUtilPct);
            this.ownUtilPct = Math.max(0.0, ownUtilPct);
            this.avgMemPct = Math.max(0.0, avgMemPct);
            this.ownMemPct = Math.max(0.0, ownMemPct);
            this.slots = Collections.unmodifiableList(new ArrayList<>(slots));
        }

        public static GpuServer parse(JSONObject srv) {
            JSONArray rawSlots = srv.optJSONArray("slots");
            if (rawSlots == null) rawSlots = srv.optJSONArray("gpus");
            List<GpuSlot> slots = new ArrayList<>();
            int freeCount = 0, oursCount = 0;
            double slotUtilSum = 0.0, slotOwnUtilSum = 0.0, slotMemSum = 0.0, slotOwnMemSum = 0.0;
            for (int i = 0; rawSlots != null && i < rawSlots.length(); i++) {
                JSONObject o = rawSlots.optJSONObject(i);
                if (o == null) continue;
                GpuSlot slot = GpuSlot.parse(o, i);
                slots.add(slot);
                if (slot.free) freeCount++;
                if (slot.ours) oursCount++;
                slotUtilSum += slot.utilPct;
                slotOwnUtilSum += slot.ownUtilPct;
                slotMemSum += slot.memPct;
                slotOwnMemSum += slot.ownMemPct;
            }
            int total = srv.has("total_gpus") && !srv.isNull("total_gpus") ? srv.optInt("total_gpus", slots.size()) : slots.size();
            int freeN = srv.has("free_gpus") && !srv.isNull("free_gpus") ? srv.optInt("free_gpus", freeCount) : freeCount;
            int oursN = srv.has("ours_gpus") && !srv.isNull("ours_gpus") ? srv.optInt("ours_gpus", oursCount) : oursCount;
            if (oursCount > oursN) oursN = oursCount;
            double avgUtil = srv.optDouble("avg_util_pct", 0.0);
            double avgMem = srv.optDouble("avg_mem_pct", 0.0);
            if (!slots.isEmpty()) {
                if (avgUtil <= 0.0) avgUtil = slotUtilSum / slots.size();
                if (avgMem <= 0.0) avgMem = slotMemSum / slots.size();
            }
            double ownUtil = Math.max(0.0, srv.optDouble("own_util_pct", 0.0));
            double ownMem = Math.max(0.0, srv.optDouble("own_mem_pct", 0.0));
            if (!slots.isEmpty()) {
                ownUtil = Math.max(ownUtil, slotOwnUtilSum / slots.size());
                ownMem = Math.max(ownMem, slotOwnMemSum / slots.size());
            } else if (oursN > 0 && total > 0 && ownUtil <= 0.0 && ownMem <= 0.0) {
                double ratio = Math.min(1.0, (double) oursN / (double) total);
                ownUtil = avgUtil * ratio;
                ownMem = avgMem * ratio;
            }
            ownUtil = Math.min(Math.max(avgUtil, ownUtil), Math.min(100.0, ownUtil));
            ownMem = Math.min(Math.max(avgMem, ownMem), Math.min(100.0, ownMem));
            return new GpuServer(
                    firstNonEmpty(str(srv, "name"), str(srv, "server"), str(srv, "id"), "GPU"),
                    srv.optBoolean("occupied_by_us", false) || oursN > 0,
                    oursN, freeN, total,
                    Math.max(avgUtil, ownUtil),
                    ownUtil,
                    Math.max(avgMem, ownMem),
                    ownMem,
                    slots);
        }
    }

    public static final class GpuJob {
        public final String id, name, state, taskRef, taskTitle, commandSummary, serverName, updatedAt;
        public final int gpus;

        public GpuJob(
                String id, String name, String state, String taskRef, String taskTitle,
                String commandSummary, String serverName, int gpus, String updatedAt) {
            this.id = id;
            this.name = name;
            this.state = state;
            this.taskRef = taskRef;
            this.taskTitle = taskTitle;
            this.commandSummary = commandSummary;
            this.serverName = serverName;
            this.gpus = Math.max(0, gpus);
            this.updatedAt = updatedAt;
        }

        public static GpuJob parse(JSONObject j) {
            int gpus = j.has("gpus") ? j.optInt("gpus", 0) : j.optInt("gpu_count", 0);
            JSONArray idx = j.optJSONArray("gpu_indices");
            if (gpus <= 0 && idx != null) gpus = idx.length();
            return new GpuJob(
                    str(j, "id"),
                    firstNonEmpty(str(j, "name"), str(j, "job"), str(j, "id")),
                    firstNonEmpty(str(j, "state"), str(j, "status"), "queued"),
                    firstNonEmpty(str(j, "task_ref"), str(j, "task")),
                    str(j, "task_title"),
                    str(j, "command_summary"),
                    firstNonEmpty(str(j, "server_name"), str(j, "server")),
                    gpus,
                    firstNonEmpty(str(j, "updated_at"), str(j, "started_at"), str(j, "created_at")));
        }
    }

    public static final class GpuSummary {
        public final boolean configured, enabled, queueEnabled;
        public final int scopedServers, occupiedServers, oursGpus;
        public final int running, queued, failed;
        public final Integer freeGpus, totalGpus;
        public final double avgUtilPct, ownUtilPct, avgMemPct, ownMemPct;
        public final List<GpuServer> servers;
        public final List<GpuJob> items;

        public GpuSummary(
                boolean configured, boolean enabled, boolean queueEnabled,
                int scopedServers, int occupiedServers, int oursGpus,
                int running, int queued, int failed,
                Integer freeGpus, Integer totalGpus,
                double avgUtilPct, double ownUtilPct, double avgMemPct, double ownMemPct,
                List<GpuServer> servers, List<GpuJob> items) {
            this.configured = configured;
            this.enabled = enabled;
            this.queueEnabled = queueEnabled;
            this.scopedServers = Math.max(0, scopedServers);
            this.occupiedServers = Math.max(0, occupiedServers);
            this.oursGpus = Math.max(0, oursGpus);
            this.running = Math.max(0, running);
            this.queued = Math.max(0, queued);
            this.failed = Math.max(0, failed);
            this.freeGpus = freeGpus;
            this.totalGpus = totalGpus;
            this.avgUtilPct = Math.max(0.0, avgUtilPct);
            this.ownUtilPct = Math.max(0.0, ownUtilPct);
            this.avgMemPct = Math.max(0.0, avgMemPct);
            this.ownMemPct = Math.max(0.0, ownMemPct);
            this.servers = Collections.unmodifiableList(new ArrayList<>(servers));
            this.items = Collections.unmodifiableList(new ArrayList<>(items));
        }

        public static GpuSummary parse(JSONObject gp) {
            if (gp == null) {
                return new GpuSummary(false, false, false, 0, 0, 0, 0, 0, 0, null, null,
                        0, 0, 0, 0, Collections.emptyList(), Collections.emptyList());
            }
            List<GpuServer> servers = new ArrayList<>();
            JSONArray rawSrvs = gp.optJSONArray("servers");
            int occ = 0, ours = 0;
            for (int i = 0; rawSrvs != null && i < rawSrvs.length(); i++) {
                JSONObject o = rawSrvs.optJSONObject(i);
                if (o == null) continue;
                GpuServer srv = GpuServer.parse(o);
                servers.add(srv);
                if (srv.occupiedByUs) occ++;
                ours += srv.oursGpus;
            }
            List<GpuJob> jobs = new ArrayList<>();
            JSONArray rawJobs = gp.optJSONArray("items");
            for (int i = 0; rawJobs != null && i < rawJobs.length(); i++) {
                JSONObject o = rawJobs.optJSONObject(i);
                if (o != null) jobs.add(GpuJob.parse(o));
            }
            Integer freeG = gp.has("free_gpus") && !gp.isNull("free_gpus") ? gp.optInt("free_gpus") : null;
            Integer totalG = gp.has("total_gpus") && !gp.isNull("total_gpus") ? gp.optInt("total_gpus") : null;
            return new GpuSummary(
                    gp.optBoolean("configured", false),
                    gp.optBoolean("enabled", false),
                    gp.optBoolean("queue_enabled", false),
                    gp.has("scoped_servers") ? gp.optInt("scoped_servers", servers.size()) : servers.size(),
                    gp.has("occupied_servers") ? gp.optInt("occupied_servers", occ) : occ,
                    gp.has("ours_gpus") ? gp.optInt("ours_gpus", ours) : ours,
                    gp.optInt("running", 0),
                    gp.optInt("queued", 0),
                    gp.optInt("failed", 0),
                    freeG, totalG,
                    gp.optDouble("avg_util_pct", 0.0),
                    gp.optDouble("own_util_pct", 0.0),
                    gp.optDouble("avg_mem_pct", 0.0),
                    gp.optDouble("own_mem_pct", 0.0),
                    servers, jobs);
        }
    }

    // ------------------------------------------------------------ Devices

    public static final class DeviceItem {
        public final String id, label, kind, state, owner, reason, platform, lastSeenAt;
        public final int runningJobs;
        public final Double cpuPct, ramPct, diskPct, load1;

        public DeviceItem(
                String id, String label, String kind, String state, String owner, String reason,
                String platform, String lastSeenAt, int runningJobs,
                Double cpuPct, Double ramPct, Double diskPct, Double load1) {
            this.id = id;
            this.label = label;
            this.kind = kind;
            this.state = state;
            this.owner = owner;
            this.reason = reason;
            this.platform = platform;
            this.lastSeenAt = lastSeenAt;
            this.runningJobs = Math.max(0, runningJobs);
            this.cpuPct = cpuPct;
            this.ramPct = ramPct;
            this.diskPct = diskPct;
            this.load1 = load1;
        }

        public static DeviceItem parse(JSONObject d) {
            String owner = "";
            Object rawOwner = d.opt("owner");
            if (rawOwner instanceof String) owner = (String) rawOwner;
            else if (rawOwner instanceof JSONObject) {
                JSONObject o = (JSONObject) rawOwner;
                owner = firstNonEmpty(str(o, "display_name"), str(o, "username"));
            }
            String id = str(d, "id");
            return new DeviceItem(
                    id,
                    firstNonEmpty(str(d, "label"), str(d, "name"), id, "Device"),
                    firstNonEmpty(str(d, "kind"), "host"),
                    firstNonEmpty(str(d, "state"), "unknown"),
                    owner,
                    str(d, "reason"),
                    firstNonEmpty(str(d, "platform"), str(d, "os")),
                    str(d, "last_seen_at"),
                    d.optInt("running_jobs", 0),
                    optNullableDouble(d, "cpu_pct"),
                    optNullableDouble(d, "ram_pct"),
                    optNullableDouble(d, "disk_pct"),
                    optNullableDouble(d, "load1"));
        }
    }

    public static final class DevicesSummary {
        public final int online, stale, offline, unknown, workers, total;
        public final List<DeviceItem> items;

        public DevicesSummary(
                int online, int stale, int offline, int unknown, int workers, int total, List<DeviceItem> items) {
            this.online = Math.max(0, online);
            this.stale = Math.max(0, stale);
            this.offline = Math.max(0, offline);
            this.unknown = Math.max(0, unknown);
            this.workers = Math.max(0, workers);
            this.items = Collections.unmodifiableList(new ArrayList<>(items));
            this.total = Math.max(this.items.size(), Math.max(0, total));
        }

        public static DevicesSummary parse(JSONObject dev) {
            if (dev == null) return new DevicesSummary(0, 0, 0, 0, 0, 0, Collections.emptyList());
            List<DeviceItem> items = new ArrayList<>();
            JSONArray raw = dev.optJSONArray("items");
            for (int i = 0; raw != null && i < raw.length(); i++) {
                JSONObject o = raw.optJSONObject(i);
                if (o != null) items.add(DeviceItem.parse(o));
            }
            return new DevicesSummary(
                    dev.optInt("online", 0),
                    dev.optInt("stale", 0),
                    dev.optInt("offline", 0),
                    dev.optInt("unknown", 0),
                    dev.optInt("workers", 0),
                    dev.optInt("total", items.size()),
                    items);
        }
    }

    // ---------------------------------------------------- HomePulseModel root

    public final Health health;
    public final String healthReason;
    public final String generatedAt;
    public final NeedsBreakdown needs;
    public final AgentsSummary agents;
    public final TokenSeries tokenSeries;
    public final GpuSummary gpu;
    public final DevicesSummary devices;

    private HomePulseModel(
            Health health, String healthReason, String generatedAt,
            NeedsBreakdown needs, AgentsSummary agents, TokenSeries tokenSeries,
            GpuSummary gpu, DevicesSummary devices) {
        this.health = health;
        this.healthReason = healthReason;
        this.generatedAt = generatedAt;
        this.needs = needs;
        this.agents = agents;
        this.tokenSeries = tokenSeries;
        this.gpu = gpu;
        this.devices = devices;
    }

    /** Parses a {@code runtime_pulse} or {@code project.pulse} object. Returns {@code null} if {@code pulseObj == null}. */
    public static HomePulseModel parse(JSONObject pulseObj) {
        if (pulseObj == null) return null;
        return new HomePulseModel(
                Health.from(pulseObj.optString("health", "idle")),
                str(pulseObj, "health_reason"),
                str(pulseObj, "generated_at"),
                NeedsBreakdown.parse(pulseObj.optJSONObject("needs_breakdown")),
                AgentsSummary.parse(pulseObj.optJSONObject("agents")),
                TokenSeries.parse(pulseObj.optJSONObject("token_series")),
                GpuSummary.parse(pulseObj.optJSONObject("gpu")),
                DevicesSummary.parse(pulseObj.optJSONObject("devices")));
    }

    /** Parses {@code overview.runtime_pulse}; returns {@code null} on older servers (legacy fallback). */
    public static HomePulseModel fromOverview(JSONObject overview) {
        if (!hasRuntimePulse(overview)) return null;
        return parse(overview.optJSONObject("runtime_pulse"));
    }

    public HomePulseModel withTokenSeries(TokenSeries ts) {
        return new HomePulseModel(health, healthReason, generatedAt, needs, agents, ts == null ? tokenSeries : ts, gpu, devices);
    }

    /**
     * Aggregates full runtime statistics across ALL projects from {@code /api/me/board} (plus
     * the active project's {@code /api/project/overview} if fresher or absent from board):
     * sums pending needs, merges all agent sessions and token curves, and deduplicates shared
     * physical GPU servers and host devices so every monitor panel reflects true global totals.
     */
    public static HomePulseModel aggregateAll(
            JSONObject boardJson,
            JSONObject currentProjectOverview,
            String currentProjectId) {
        List<HomePulseModel> pulses = new ArrayList<>();
        HomePulseModel currentOverviewPulse = fromOverview(currentProjectOverview);
        String curId = currentProjectId == null ? "" : currentProjectId.trim();
        boolean includedCurrent = false;
        JSONObject topTsObj = boardJson == null ? null : boardJson.optJSONObject("token_series");
        TokenSeries topTs = topTsObj != null ? TokenSeries.parse(topTsObj) : null;

        JSONArray projects = boardJson == null ? null : boardJson.optJSONArray("projects");
        for (int i = 0; projects != null && i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            String pid = str(p, "id");
            JSONObject pulseObj = p.optJSONObject("pulse");
            if (!curId.isEmpty() && curId.equals(pid)) {
                includedCurrent = true;
                if (currentOverviewPulse != null) {
                    HomePulseModel base = withAgentProjectScope(currentOverviewPulse, pid);
                    if (topTs == null && pulseObj != null) {
                        HomePulseModel bp = parse(pulseObj);
                        if (bp != null && bp.tokenSeries.windowMin != base.tokenSeries.windowMin) {
                            base = base.withTokenSeries(bp.tokenSeries);
                        }
                    }
                    pulses.add(reconcileProjectNeedsFromBoard(base, p));
                    continue;
                }
            }
            if (pulseObj != null) {
                HomePulseModel parsed = parse(pulseObj);
                if (parsed != null) {
                    pulses.add(reconcileProjectNeedsFromBoard(
                            withAgentProjectScope(parsed, pid), p));
                    continue;
                }
            }
            HomePulseModel synthesized = synthesizeFromBoardProject(p);
            if (synthesized != null) {
                pulses.add(withAgentProjectScope(synthesized, pid));
            }
        }
        if (!includedCurrent && currentOverviewPulse != null) {
            pulses.add(withAgentProjectScope(currentOverviewPulse, curId));
        }
        if (pulses.isEmpty()) {
            if (topTs != null && topTs.hasTraffic()) {
                return new HomePulseModel(Health.IDLE, "", str(boardJson, "generated_at"),
                        NeedsBreakdown.parse(null), AgentsSummary.parse(null), topTs,
                        GpuSummary.parse(null), DevicesSummary.parse(null));
            }
            return null;
        }
        HomePulseModel merged = pulses.size() == 1 ? pulses.get(0) : mergePulses(pulses);
        return topTs != null ? merged.withTokenSeries(topTs) : merged;
    }

    private static HomePulseModel withAgentProjectScope(HomePulseModel pulse, String projectId) {
        if (pulse == null || pulse.agents == null) return pulse;
        String pid = projectId == null ? "" : projectId;
        for (AgentItem item : pulse.agents.items) if (item.projectId.isEmpty()) item.projectId = pid;
        return pulse;
    }

    /**
     * Reconciles a single-project {@link HomePulseModel}'s {@link NeedsBreakdown} against the
     * matching project's live {@code groups} in {@code boardJson} (which carry {@code /api/needs/new}
     * overlay + optimistic read clears) so the Me Board always agrees 1:1 with Home Feed unread counts.
     */
    public static HomePulseModel reconcileWithBoardProject(
            HomePulseModel pulse, JSONObject boardJson, String projectId) {
        if (pulse == null || boardJson == null || projectId == null || projectId.trim().isEmpty()) {
            return pulse;
        }
        String target = projectId.trim();
        JSONArray projects = boardJson.optJSONArray("projects");
        for (int i = 0; projects != null && i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p != null && target.equals(str(p, "id"))) {
                return reconcileProjectNeedsFromBoard(pulse, p);
            }
        }
        return pulse;
    }

    private static HomePulseModel reconcileProjectNeedsFromBoard(HomePulseModel pulse, JSONObject proj) {
        if (pulse == null || proj == null) return pulse;
        JSONObject groups = proj.optJSONObject("groups");
        if (groups == null) return pulse;
        int app = 0, appU = 0, acc = 0, accU = 0, dec = 0, decU = 0;
        int rep = 0, repU = 0, asg = 0, asgU = 0, ag = 0, agU = 0;

        JSONArray reviews = groups.optJSONArray("review");
        for (int i = 0; reviews != null && i < reviews.length(); i++) {
            JSONObject o = reviews.optJSONObject(i);
            if (o == null) continue;
            boolean isNew = o.optBoolean("new", false) || o.optBoolean("unread", false);
            if ("approval".equalsIgnoreCase(str(o, "review_kind"))) {
                app++;
                if (isNew) appU++;
            } else {
                acc++;
                if (isNew) accU++;
            }
        }
        JSONArray decisions = groups.optJSONArray("decision");
        for (int i = 0; decisions != null && i < decisions.length(); i++) {
            JSONObject o = decisions.optJSONObject(i);
            if (o == null) continue;
            dec++;
            if (o.optBoolean("new", false) || o.optBoolean("unread", false)) decU++;
        }
        JSONArray replies = groups.optJSONArray("reply");
        for (int i = 0; replies != null && i < replies.length(); i++) {
            JSONObject o = replies.optJSONObject(i);
            if (o == null) continue;
            rep++;
            if (o.optBoolean("new", false) || o.optBoolean("unread", false)) repU++;
        }
        JSONArray assigned = groups.optJSONArray("assigned");
        for (int i = 0; assigned != null && i < assigned.length(); i++) {
            JSONObject o = assigned.optJSONObject(i);
            if (o == null) continue;
            asg++;
            if (o.optBoolean("new", false) || o.optBoolean("unread", false)) asgU++;
        }
        JSONArray sessions = groups.optJSONArray("session");
        if (sessions != null) {
            for (int i = 0; i < sessions.length(); i++) {
                JSONObject o = sessions.optJSONObject(i);
                if (o == null) continue;
                ag++;
                String st = firstNonEmpty(str(o, "state"), "waiting");
                if (o.optBoolean("new", false) || o.optBoolean("unread", false)
                        || "waiting".equals(st) || "approval".equals(st)) {
                    agU++;
                }
            }
        } else {
            ag = pulse.needs.agent;
            agU = pulse.needs.agentUnread;
        }
        int total = app + acc + dec + rep + asg + ag;
        int unread = appU + accU + decU + repU + asgU + agU;
        return pulse.withNeeds(new NeedsBreakdown(
                app, appU, acc, accU, dec, decU,
                repU, repU, rep,
                ag, agU, asg, asgU,
                pulse.needs.blocked, pulse.needs.overdue,
                unread, total));
    }

    private static HomePulseModel synthesizeFromBoardProject(JSONObject proj) {
        if (proj == null) return null;
        JSONObject groups = proj.optJSONObject("groups");
        if (groups == null) return null;
        int app = 0, appU = 0, acc = 0, accU = 0, dec = 0, decU = 0;
        int rep = 0, repU = 0, asg = 0, asgU = 0, ag = 0, agU = 0;
        int agWaiting = 0, agErrored = 0;
        List<AgentItem> agentItems = new ArrayList<>();

        JSONArray reviews = groups.optJSONArray("review");
        for (int i = 0; reviews != null && i < reviews.length(); i++) {
            JSONObject o = reviews.optJSONObject(i);
            if (o == null) continue;
            boolean isNew = o.optBoolean("new", false);
            if ("approval".equalsIgnoreCase(str(o, "review_kind"))) {
                app++;
                if (isNew) appU++;
            } else {
                acc++;
                if (isNew) accU++;
            }
        }
        JSONArray decisions = groups.optJSONArray("decision");
        for (int i = 0; decisions != null && i < decisions.length(); i++) {
            JSONObject o = decisions.optJSONObject(i);
            if (o == null) continue;
            dec++;
            if (o.optBoolean("new", false)) decU++;
        }
        JSONArray replies = groups.optJSONArray("reply");
        for (int i = 0; replies != null && i < replies.length(); i++) {
            JSONObject o = replies.optJSONObject(i);
            if (o == null) continue;
            rep++;
            if (o.optBoolean("new", false)) repU++;
        }
        JSONArray assigned = groups.optJSONArray("assigned");
        for (int i = 0; assigned != null && i < assigned.length(); i++) {
            JSONObject o = assigned.optJSONObject(i);
            if (o == null) continue;
            asg++;
            if (o.optBoolean("new", false)) asgU++;
        }
        JSONArray sessions = groups.optJSONArray("session");
        for (int i = 0; sessions != null && i < sessions.length(); i++) {
            JSONObject o = sessions.optJSONObject(i);
            if (o == null) continue;
            ag++;
            String st = firstNonEmpty(str(o, "state"), "waiting");
            if (o.optBoolean("new", false) || "waiting".equals(st) || "approval".equals(st)) agU++;
            if ("error".equals(st) || "errored".equals(st)) agErrored++;
            else agWaiting++;
            String sid = str(o, "id");
            agentItems.add(new AgentItem(
                    sid, firstNonEmpty(str(o, "title"), sid), st,
                    str(o, "platform"), str(o, "model"), str(o, "at"), str(o, "task_ref"),
                    false, 0, 0, 0, 0, i, 0L, 0L, 0L));
        }
        int total = app + acc + dec + rep + asg + ag;
        int unread = appU + accU + decU + repU + asgU + agU;
        if (total == 0 && agentItems.isEmpty()) return null;
        Health health = agErrored > 0 ? Health.ALERT : unread > 0 ? Health.ATTENTION : Health.IDLE;
        return new HomePulseModel(
                health, "", "",
                new NeedsBreakdown(app, appU, acc, accU, dec, decU, repU, repU, rep,
                        ag, agU, asg, asgU, 0, 0, unread, total),
                new AgentsSummary(0, agWaiting, agErrored, 0, agentItems.size(), agentItems),
                new TokenSeries(60, 5, new long[0], Collections.emptyList()),
                new GpuSummary(false, false, false, 0, 0, 0, 0, 0, 0, null, null,
                        0, 0, 0, 0, Collections.emptyList(), Collections.emptyList()),
                new DevicesSummary(0, 0, 0, 0, 0, 0, Collections.emptyList()));
    }

    private static HomePulseModel mergePulses(List<HomePulseModel> pulses) {
        // 1. Health (highest severity wins)
        Health bestHealth = Health.IDLE;
        String healthReason = "";
        String generatedAt = "";
        for (HomePulseModel m : pulses) {
            if (healthRank(m.health) > healthRank(bestHealth)) {
                bestHealth = m.health;
                healthReason = m.healthReason;
            }
            if (m.generatedAt.compareTo(generatedAt) > 0) generatedAt = m.generatedAt;
        }

        // 2. NeedsBreakdown (sum across all projects)
        int app = 0, appU = 0, acc = 0, accU = 0, dec = 0, decU = 0;
        int rep = 0, repU = 0, repT = 0, agN = 0, agNU = 0, asg = 0, asgU = 0;
        int blk = 0, ovd = 0, unrd = 0, tot = 0;
        for (HomePulseModel m : pulses) {
            NeedsBreakdown nb = m.needs;
            app += nb.approval; appU += nb.approvalUnread;
            acc += nb.acceptance; accU += nb.acceptanceUnread;
            dec += nb.decision; decU += nb.decisionUnread;
            rep += nb.replies; repU += nb.repliesUnread; repT += nb.repliesTotal;
            agN += nb.agent; agNU += nb.agentUnread;
            asg += nb.assigned; asgU += nb.assignedUnread;
            blk += nb.blocked; ovd += nb.overdue;
            unrd += nb.unread; tot += nb.total;
        }
        NeedsBreakdown mergedNeeds = new NeedsBreakdown(
                app, appU, acc, accU, dec, decU, rep, repU, repT,
                agN, agNU, asg, asgU, blk, ovd, unrd, tot);

        // 3. AgentsSummary (merge & deduplicate sessions by id)
        java.util.LinkedHashMap<String, AgentItem> agentById = new java.util.LinkedHashMap<>();
        int sumRunning = 0, sumWaiting = 0, sumErrored = 0, sumStalled = 0, sumTotal = 0;
        int anonIdx = 0;
        for (HomePulseModel m : pulses) {
            AgentsSummary ag = m.agents;
            if (ag.items.isEmpty()) {
                sumRunning += ag.running;
                sumWaiting += ag.waiting;
                sumErrored += ag.errored;
                sumStalled += ag.stalled;
                sumTotal += ag.total;
            } else {
                for (AgentItem it : ag.items) {
                    String key = it.id.isEmpty() ? ("anon_" + (anonIdx++)) : it.id;
                    if (!agentById.containsKey(key)) {
                        agentById.put(key, it);
                    }
                }
            }
        }
        List<AgentItem> rawAgents = new ArrayList<>(agentById.values());
        rawAgents.sort((a, b) -> {
            int rCmp = Integer.compare(agentStateRank(b), agentStateRank(a));
            if (rCmp != 0) return rCmp;
            int tCmp = b.lastAt.compareTo(a.lastAt);
            if (tCmp != 0) return tCmp;
            return Long.compare(b.tokens, a.tokens);
        });
        List<AgentItem> mergedAgentsList = new ArrayList<>(rawAgents.size());
        java.util.HashMap<String, Integer> colorBySession = new java.util.HashMap<>();
        for (int i = 0; i < rawAgents.size(); i++) {
            AgentItem it = rawAgents.get(i);
            int cIdx = i % SERIES_COUNT;
            if (!it.id.isEmpty()) colorBySession.put(it.id, cIdx);
            AgentItem mergedItem = new AgentItem(
                    it.id, it.title, it.state, it.provider, it.model, it.lastAt, it.taskRef,
                    it.stalled, it.subagentsRunning, it.bgTasksRunning,
                    it.childSessions, it.childSessionsRunning, cIdx,
                    it.tokensIn, it.tokensOut, it.tokens);
            mergedItem.projectId = it.projectId;
            mergedAgentsList.add(mergedItem);
            String st = it.state.toLowerCase(Locale.ROOT);
            if ("running".equals(st) || "active".equals(st)) sumRunning++;
            else if ("error".equals(st) || "errored".equals(st)) sumErrored++;
            else if ("waiting".equals(st) || "approval".equals(st)) sumWaiting++;
            if (it.stalled) sumStalled++;
            sumTotal++;
        }
        AgentsSummary mergedAgents = new AgentsSummary(
                sumRunning, sumWaiting, sumErrored, sumStalled, sumTotal, mergedAgentsList);

        // 4. TokenSeries: align strictly to the dominant windowMin to prevent cross-window aliasing.
        int windowMin = 60, bucketMin = 5, maxBuckets = 0, sumSessCount = 0, sumRunCount = 0;
        for (HomePulseModel m : pulses) {
            TokenSeries ts = m.tokenSeries;
            if (ts.buckets.length > 0 && (maxBuckets == 0 || ts.windowMin > windowMin
                    || (ts.windowMin == windowMin && ts.buckets.length > maxBuckets))) {
                maxBuckets = ts.buckets.length;
                windowMin = ts.windowMin;
                bucketMin = ts.bucketMin;
            }
        }
        long[] mergedBuckets = new long[maxBuckets];
        java.util.LinkedHashMap<String, TokenSessionSeries> seriesById = new java.util.LinkedHashMap<>();
        for (HomePulseModel m : pulses) {
            TokenSeries ts = m.tokenSeries;
            if (ts.buckets.length > 0 && ts.windowMin != windowMin) continue;
            sumSessCount += ts.sessionCount;
            sumRunCount += ts.runningCount;
            int offset = maxBuckets - ts.buckets.length;
            for (int i = 0; i < ts.buckets.length; i++) mergedBuckets[offset + i] += ts.buckets[i];
            for (TokenSessionSeries s : ts.sessions) {
                String key = s.id.isEmpty() ? s.title : s.id;
                if (!seriesById.containsKey(key)) seriesById.put(key, s);
            }
        }
        List<TokenSessionSeries> sortedSeries = new ArrayList<>(seriesById.values());
        sortedSeries.sort(TokenCurveScale::compareWindowSessions);
        List<TokenSessionSeries> mergedSeries = new ArrayList<>(sortedSeries.size());
        for (int i = 0; i < sortedSeries.size(); i++) {
            TokenSessionSeries s = sortedSeries.get(i);
            Integer cIdx = colorBySession.get(s.id);
            int assignedColor = cIdx != null ? cIdx : (i % SERIES_COUNT);
            mergedSeries.add(new TokenSessionSeries(
                    s.id, s.title, s.state, s.stalled, s.childSessions,
                    assignedColor, s.totalTokens, s.tokens1h, s.buckets));
        }
        TokenSeries mergedTokenSeries = new TokenSeries(
                windowMin, bucketMin, mergedBuckets, mergedSeries,
                Math.max(sumSessCount, mergedSeries.size()), sumRunCount);

        // 5. GpuSummary (deduplicate physical servers & slots by name/index, deduplicate jobs)
        boolean gpuConfigured = false, gpuEnabled = false, gpuQueueEnabled = false;
        java.util.LinkedHashMap<String, GpuServer> serverByName = new java.util.LinkedHashMap<>();
        java.util.LinkedHashMap<String, GpuJob> jobByKey = new java.util.LinkedHashMap<>();
        int fallbackRunning = 0, fallbackQueued = 0, fallbackFailed = 0;
        for (HomePulseModel m : pulses) {
            GpuSummary g = m.gpu;
            gpuConfigured |= g.configured;
            gpuEnabled |= g.enabled;
            gpuQueueEnabled |= g.queueEnabled;
            for (GpuServer srv : g.servers) {
                GpuServer existing = serverByName.get(srv.name);
                serverByName.put(srv.name, existing == null ? srv : mergeGpuServer(existing, srv));
            }
            if (g.items.isEmpty()) {
                fallbackRunning += g.running;
                fallbackQueued += g.queued;
                fallbackFailed += g.failed;
            } else {
                for (GpuJob job : g.items) {
                    String key = !job.id.isEmpty() ? job.id : (job.serverName + "|" + job.name);
                    if (!jobByKey.containsKey(key)) jobByKey.put(key, job);
                }
            }
        }
        List<GpuServer> mergedServers = new ArrayList<>(serverByName.values());
        List<GpuJob> mergedJobs = new ArrayList<>(jobByKey.values());
        int gpuRunning = fallbackRunning, gpuQueued = fallbackQueued, gpuFailed = fallbackFailed;
        for (GpuJob job : mergedJobs) {
            String st = job.state.toLowerCase(Locale.ROOT);
            if ("running".equals(st)) gpuRunning++;
            else if ("queued".equals(st) || "pending".equals(st)) gpuQueued++;
            else if ("failed".equals(st) || "error".equals(st)) gpuFailed++;
        }
        int occServers = 0, oursGpus = 0, totalGpusSum = 0, freeGpusSum = 0;
        double utilSum = 0.0, ownUtilSum = 0.0, memSum = 0.0, ownMemSum = 0.0;
        for (GpuServer srv : mergedServers) {
            if (srv.occupiedByUs) occServers++;
            oursGpus += srv.oursGpus;
            totalGpusSum += srv.totalGpus;
            freeGpusSum += srv.freeGpus;
            utilSum += srv.avgUtilPct * Math.max(1, srv.totalGpus);
            ownUtilSum += srv.ownUtilPct * Math.max(1, srv.totalGpus);
            memSum += srv.avgMemPct * Math.max(1, srv.totalGpus);
            ownMemSum += srv.ownMemPct * Math.max(1, srv.totalGpus);
        }
        int denom = Math.max(1, totalGpusSum);
        Integer totalGpusObj = mergedServers.isEmpty() ? null : totalGpusSum;
        Integer freeGpusObj = mergedServers.isEmpty() ? null : freeGpusSum;
        GpuSummary mergedGpu = new GpuSummary(
                gpuConfigured, gpuEnabled, gpuQueueEnabled,
                mergedServers.size(), occServers, oursGpus,
                gpuRunning, gpuQueued, gpuFailed,
                freeGpusObj, totalGpusObj,
                mergedServers.isEmpty() ? 0.0 : utilSum / denom,
                mergedServers.isEmpty() ? 0.0 : Math.min(100.0, ownUtilSum / denom),
                mergedServers.isEmpty() ? 0.0 : memSum / denom,
                mergedServers.isEmpty() ? 0.0 : Math.min(100.0, ownMemSum / denom),
                mergedServers, mergedJobs);

        // 6. DevicesSummary (deduplicate physical devices by id/label)
        java.util.LinkedHashMap<String, DeviceItem> devByKey = new java.util.LinkedHashMap<>();
        int maxWorkers = 0;
        for (HomePulseModel m : pulses) {
            maxWorkers = Math.max(maxWorkers, m.devices.workers);
            for (DeviceItem d : m.devices.items) {
                String key = !d.id.isEmpty() ? d.id : d.label;
                DeviceItem existing = devByKey.get(key);
                devByKey.put(key, existing == null ? d : mergeDeviceItem(existing, d));
            }
        }
        List<DeviceItem> mergedDevicesList = new ArrayList<>(devByKey.values());
        int dOnline = 0, dStale = 0, dOffline = 0, dUnknown = 0, workerItems = 0;
        for (DeviceItem d : mergedDevicesList) {
            String st = d.state.toLowerCase(Locale.ROOT);
            if ("online".equals(st)) dOnline++;
            else if ("stale".equals(st)) dStale++;
            else if ("offline".equals(st)) dOffline++;
            else dUnknown++;
            if ("worker".equalsIgnoreCase(d.kind)) workerItems++;
        }
        DevicesSummary mergedDevices = new DevicesSummary(
                dOnline, dStale, dOffline, dUnknown,
                Math.max(maxWorkers, workerItems), mergedDevicesList.size(), mergedDevicesList);

        if (bestHealth == Health.IDLE) {
            if (mergedAgents.errored > 0 || mergedGpu.failed > 0 || mergedDevices.offline > 0) {
                bestHealth = Health.ALERT;
            } else if (mergedNeeds.unread > 0 || mergedAgents.waiting > 0) {
                bestHealth = Health.ATTENTION;
            } else if (mergedAgents.running > 0 || mergedGpu.running > 0 || mergedDevices.online > 0) {
                bestHealth = Health.HEALTHY;
            }
        }
        return new HomePulseModel(bestHealth, healthReason, generatedAt,
                mergedNeeds, mergedAgents, mergedTokenSeries, mergedGpu, mergedDevices);
    }

    private static int healthRank(Health h) {
        if (h == null) return 0;
        switch (h) {
            case ALERT: return 3;
            case ATTENTION: return 2;
            case HEALTHY: return 1;
            default: return 0;
        }
    }

    private static int agentStateRank(AgentItem it) {
        String st = it.state.toLowerCase(Locale.ROOT);
        if ("error".equals(st) || "errored".equals(st)) return 4;
        if ("waiting".equals(st) || "approval".equals(st)) return 3;
        if ("running".equals(st) || "active".equals(st)) return 2;
        return 1;
    }

    private static GpuServer mergeGpuServer(GpuServer a, GpuServer b) {
        java.util.TreeMap<Integer, GpuSlot> byIndex = new java.util.TreeMap<>();
        for (GpuSlot s : a.slots) byIndex.put(s.index, s);
        for (GpuSlot s : b.slots) {
            GpuSlot prev = byIndex.get(s.index);
            if (prev == null) {
                byIndex.put(s.index, s);
            } else {
                boolean ours = prev.ours || s.ours;
                boolean free = !ours && prev.free && s.free;
                java.util.LinkedHashSet<String> tasks = new java.util.LinkedHashSet<>(prev.tasks);
                tasks.addAll(s.tasks);
                double mergedUtil = Math.max(prev.utilPct, s.utilPct);
                double mergedOwnUtil = Math.min(100.0, prev.ownUtilPct + s.ownUtilPct);
                double mergedMem = Math.max(prev.memPct, s.memPct);
                double mergedOwnMem = Math.min(100.0, prev.ownMemPct + s.ownMemPct);
                if (ours && mergedOwnUtil <= 0.0 && mergedOwnMem <= 0.0) {
                    mergedOwnUtil = Math.min(100.0, mergedUtil);
                    mergedOwnMem = Math.min(100.0, mergedMem);
                }
                byIndex.put(s.index, new GpuSlot(s.index, Math.max(mergedUtil, mergedOwnUtil), mergedOwnUtil,
                        Math.max(mergedMem, mergedOwnMem), mergedOwnMem, Math.max(prev.memUsedMb, s.memUsedMb),
                        Math.max(prev.memTotalMb, s.memTotalMb), prev.ownMemMb + s.ownMemMb,
                        ours, free, new ArrayList<>(tasks)));
            }
        }
        List<GpuSlot> slots = new ArrayList<>(byIndex.values());
        int total = Math.max(slots.size(), Math.max(a.totalGpus, b.totalGpus));
        int oursCount = 0, freeCount = 0;
        double utilSum = 0.0, ownUtilSum = 0.0, memSum = 0.0, ownMemSum = 0.0;
        for (GpuSlot s : slots) {
            if (s.ours) oursCount++;
            if (s.free) freeCount++;
            utilSum += s.utilPct;
            ownUtilSum += s.ownUtilPct;
            memSum += s.memPct;
            ownMemSum += s.ownMemPct;
        }
        int denom = Math.max(1, slots.size());
        double avgUtil = slots.isEmpty() ? Math.max(a.avgUtilPct, b.avgUtilPct) : utilSum / denom;
        double avgMem = slots.isEmpty() ? Math.max(a.avgMemPct, b.avgMemPct) : memSum / denom;
        double mergedOwnUtil, mergedOwnMem;
        int mergedOurs;
        if (slots.isEmpty()) {
            mergedOurs = Math.min(total, a.oursGpus + b.oursGpus);
            mergedOwnUtil = Math.min(100.0, a.ownUtilPct + b.ownUtilPct);
            mergedOwnMem = Math.min(100.0, a.ownMemPct + b.ownMemPct);
            if (mergedOurs > 0 && total > 0 && mergedOwnUtil <= 0.0 && mergedOwnMem <= 0.0) {
                double ratio = Math.min(1.0, (double) mergedOurs / (double) total);
                mergedOwnUtil = avgUtil * ratio;
                mergedOwnMem = avgMem * ratio;
            }
        } else {
            double extraOwnUtil = (a.slots.isEmpty() ? a.ownUtilPct : 0.0) + (b.slots.isEmpty() ? b.ownUtilPct : 0.0);
            double extraOwnMem = (a.slots.isEmpty() ? a.ownMemPct : 0.0) + (b.slots.isEmpty() ? b.ownMemPct : 0.0);
            int extraOurs = (a.slots.isEmpty() ? a.oursGpus : 0) + (b.slots.isEmpty() ? b.oursGpus : 0);
            mergedOurs = Math.min(total, oursCount + extraOurs);
            mergedOwnUtil = Math.min(100.0, ownUtilSum / denom + extraOwnUtil);
            mergedOwnMem = Math.min(100.0, ownMemSum / denom + extraOwnMem);
        }
        mergedOwnUtil = Math.min(Math.max(avgUtil, mergedOwnUtil), mergedOwnUtil);
        mergedOwnMem = Math.min(Math.max(avgMem, mergedOwnMem), mergedOwnMem);
        return new GpuServer(a.name, a.occupiedByUs || b.occupiedByUs || mergedOurs > 0, mergedOurs,
                slots.isEmpty() ? Math.min(a.freeGpus, b.freeGpus) : freeCount, total,
                Math.max(avgUtil, mergedOwnUtil), mergedOwnUtil, Math.max(avgMem, mergedOwnMem), mergedOwnMem, slots);
    }

    private static DeviceItem mergeDeviceItem(DeviceItem a, DeviceItem b) {
        boolean bBetter = deviceStateRank(b.state) > deviceStateRank(a.state);
        DeviceItem primary = bBetter ? b : a;
        DeviceItem secondary = bBetter ? a : b;
        return new DeviceItem(
                primary.id, primary.label, primary.kind, primary.state,
                firstNonEmpty(primary.owner, secondary.owner),
                firstNonEmpty(primary.reason, secondary.reason),
                firstNonEmpty(primary.platform, secondary.platform),
                primary.lastSeenAt.compareTo(secondary.lastSeenAt) >= 0 ? primary.lastSeenAt : secondary.lastSeenAt,
                a.runningJobs + b.runningJobs,
                primary.cpuPct != null ? primary.cpuPct : secondary.cpuPct,
                primary.ramPct != null ? primary.ramPct : secondary.ramPct,
                primary.diskPct != null ? primary.diskPct : secondary.diskPct,
                primary.load1 != null ? primary.load1 : secondary.load1);
    }

    private static int deviceStateRank(String state) {
        if (state == null) return 0;
        switch (state.trim().toLowerCase(Locale.ROOT)) {
            case "online": return 3;
            case "stale": return 2;
            case "offline": return 1;
            default: return 0;
        }
    }

    /** Returns a copy with reconciled {@link NeedsBreakdown}. */
    public HomePulseModel withNeeds(NeedsBreakdown reconciled) {
        if (reconciled == null) return this;
        return new HomePulseModel(health, healthReason, generatedAt, reconciled, agents, tokenSeries, gpu, devices);
    }

    /** True when agents or GPU jobs are currently running (MyBoard retains active projects even with 0 messages). */
    public boolean hasActiveRuntime() {
        return agents.running > 0 || gpu.running > 0;
    }

    /** Compact JSON subset safe for {@code HomePreview} encrypted cache. */
    public JSONObject toCompactCacheJson() throws JSONException {
        JSONObject ag = new JSONObject().put("running", agents.running).put("waiting", agents.waiting)
                .put("errored", agents.errored).put("stalled", agents.stalled).put("total", agents.total);
        JSONObject gp = new JSONObject().put("configured", gpu.configured).put("running", gpu.running)
                .put("queued", gpu.queued).put("failed", gpu.failed);
        if (gpu.freeGpus != null) gp.put("free_gpus", gpu.freeGpus);
        if (gpu.totalGpus != null) gp.put("total_gpus", gpu.totalGpus);
        JSONObject dv = new JSONObject().put("online", devices.online).put("stale", devices.stale)
                .put("offline", devices.offline).put("workers", devices.workers).put("total", devices.total);
        return new JSONObject().put("health", health.id).put("health_reason", healthReason)
                .put("needs_breakdown", needs.toJson()).put("agents", ag).put("gpu", gp).put("devices", dv);
    }

    // ------------------------------------------------------------- helpers

    private static String str(JSONObject o, String key) {
        if (o == null || o.isNull(key)) return "";
        String v = o.optString(key, "");
        return "null".equals(v) ? "" : v.trim();
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.isEmpty()) return v;
        }
        return "";
    }

    private static Double optNullableDouble(JSONObject o, String key) {
        if (o == null || !o.has(key) || o.isNull(key)) return null;
        double v = o.optDouble(key, Double.NaN);
        return Double.isNaN(v) ? null : v;
    }

    private static double firstDouble(JSONObject o, String k1, String k2, String k3) {
        for (String k : new String[]{k1, k2, k3}) {
            if (k != null && o.has(k) && !o.isNull(k)) {
                double v = o.optDouble(k, Double.NaN);
                if (!Double.isNaN(v)) return Math.max(0.0, v);
            }
        }
        return 0.0;
    }

    private static long[] parseLongBuckets(JSONArray raw) {
        if (raw == null) return new long[0];
        long[] out = new long[raw.length()];
        for (int i = 0; i < raw.length(); i++) {
            Object v = raw.opt(i);
            if (v instanceof Number) {
                out[i] = Math.max(0L, ((Number) v).longValue());
            } else if (v instanceof JSONObject) {
                JSONObject o = (JSONObject) v;
                long val = o.optLong("tokens", o.optLong("total", o.optLong("value", 0L)));
                out[i] = Math.max(0L, val);
            }
        }
        return out;
    }
}
