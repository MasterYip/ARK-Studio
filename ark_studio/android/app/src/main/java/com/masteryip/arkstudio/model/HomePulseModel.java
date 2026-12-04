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
        public final boolean stalled;
        public final int subagentsRunning, bgTasksRunning, childSessions, childSessionsRunning;
        public final int colorIndex;
        public final long tokensIn, tokensOut, tokens;

        public AgentItem(
                String id, String title, String state, String provider, String model,
                String lastAt, String taskRef, boolean stalled,
                int subagentsRunning, int bgTasksRunning, int childSessions, int childSessionsRunning,
                int colorIndex, long tokensIn, long tokensOut, long tokens) {
            this.id = id;
            this.title = title;
            this.state = state;
            this.provider = provider;
            this.model = model;
            this.lastAt = lastAt;
            this.taskRef = taskRef;
            this.stalled = stalled;
            this.subagentsRunning = Math.max(0, subagentsRunning);
            this.bgTasksRunning = Math.max(0, bgTasksRunning);
            this.childSessions = Math.max(0, childSessions);
            this.childSessionsRunning = Math.max(0, childSessionsRunning);
            this.colorIndex = Math.floorMod(colorIndex, SERIES_COUNT);
            this.tokensIn = Math.max(0L, tokensIn);
            this.tokensOut = Math.max(0L, tokensOut);
            this.tokens = Math.max(0L, tokens);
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
            return new AgentItem(
                    id, title, state, provider, model, lastAt, taskRef,
                    o.optBoolean("stalled", false),
                    sub, bg,
                    o.optInt("child_sessions", 0),
                    o.optInt("child_sessions_running", 0),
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
        public final int windowMin, bucketMin;
        public final long[] buckets;
        public final List<TokenSessionSeries> sessions;

        public TokenSeries(int windowMin, int bucketMin, long[] buckets, List<TokenSessionSeries> sessions) {
            this.windowMin = windowMin > 0 ? windowMin : 60;
            this.bucketMin = bucketMin > 0 ? bucketMin : 5;
            this.buckets = buckets == null ? new long[0] : buckets.clone();
            this.sessions = Collections.unmodifiableList(new ArrayList<>(sessions));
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
                    ts.optInt("window_min", 60),
                    ts.optInt("bucket_min", 5),
                    totalBuckets,
                    sessions);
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
            boolean free;
            if (s.has("free") && !s.isNull("free")) {
                free = s.optBoolean("free", false);
            } else {
                String state = str(s, "state");
                free = !ours && (!state.isEmpty() ? "free".equals(state) : (util < 15.0 && mem < 20.0));
            }
            List<String> tasks = new ArrayList<>();
            JSONArray rawTasks = s.optJSONArray("tasks");
            for (int i = 0; rawTasks != null && i < rawTasks.length(); i++) {
                String t = rawTasks.optString(i, "").trim();
                if (!t.isEmpty()) tasks.add(t);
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
            for (int i = 0; rawSlots != null && i < rawSlots.length(); i++) {
                JSONObject o = rawSlots.optJSONObject(i);
                if (o == null) continue;
                GpuSlot slot = GpuSlot.parse(o, i);
                slots.add(slot);
                if (slot.free) freeCount++;
                if (slot.ours) oursCount++;
            }
            int total = srv.has("total_gpus") && !srv.isNull("total_gpus") ? srv.optInt("total_gpus", slots.size()) : slots.size();
            int freeN = srv.has("free_gpus") && !srv.isNull("free_gpus") ? srv.optInt("free_gpus", freeCount) : freeCount;
            int oursN = srv.has("ours_gpus") && !srv.isNull("ours_gpus") ? srv.optInt("ours_gpus", oursCount) : oursCount;
            return new GpuServer(
                    firstNonEmpty(str(srv, "name"), str(srv, "server"), str(srv, "id"), "GPU"),
                    srv.optBoolean("occupied_by_us", false) || oursN > 0,
                    oursN, freeN, total,
                    srv.optDouble("avg_util_pct", 0.0),
                    srv.optDouble("own_util_pct", 0.0),
                    srv.optDouble("avg_mem_pct", 0.0),
                    srv.optDouble("own_mem_pct", 0.0),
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
        JSONObject ag = new JSONObject()
                .put("running", agents.running)
                .put("waiting", agents.waiting)
                .put("errored", agents.errored)
                .put("stalled", agents.stalled)
                .put("total", agents.total);
        JSONObject gp = new JSONObject()
                .put("configured", gpu.configured)
                .put("running", gpu.running)
                .put("queued", gpu.queued)
                .put("failed", gpu.failed);
        if (gpu.freeGpus != null) gp.put("free_gpus", gpu.freeGpus);
        if (gpu.totalGpus != null) gp.put("total_gpus", gpu.totalGpus);
        JSONObject dv = new JSONObject()
                .put("online", devices.online)
                .put("stale", devices.stale)
                .put("offline", devices.offline)
                .put("workers", devices.workers)
                .put("total", devices.total);
        return new JSONObject()
                .put("health", health.id)
                .put("health_reason", healthReason)
                .put("needs_breakdown", needs.toJson())
                .put("agents", ag)
                .put("gpu", gp)
                .put("devices", dv);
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
