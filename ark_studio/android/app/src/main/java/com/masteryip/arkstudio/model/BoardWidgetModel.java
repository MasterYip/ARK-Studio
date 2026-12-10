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
import java.util.IdentityHashMap;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;

/**
 * Pure-Java responsive layout selector, snapshot model, interaction state machine, and
 * Fritsch-Carlson monotone Hermite cubic spline helper for the Android Home Screen Board AppWidget
 * (R3 spec: V1 Telemetry ⇄ V5 Dense ⇄ V7 Action Queue + 3-state Tap-to-Cycle sub-modules).
 */
public final class BoardWidgetModel {
    public static final int SWIMLANE_CELLS = 15;
    public static final int MAX_WIDGET_AGENTS = 20;
    public static final int MAX_WIDGET_GPU_SERVERS = 16;
    public static final int MAX_WIDGET_GPU_SLOTS_PER_SERVER = 8;
    public static final int MAX_WIDGET_DEVICES = 16;
    public static final int MAX_WIDGET_ACTIONS = 15;
    public static final int PAGE_V1_TELEMETRY = 0;
    public static final int PAGE_V5_DENSE = 1;
    public static final int PAGE_V7_ACTIONS = 2;
    public static final int PAGE_COUNT = 3;

    public static final int LEFT_MODE_CURVE = 0;
    public static final int LEFT_MODE_SWIMLANE = 1;
    public static final int LEFT_MODE_SESSIONS = 2;
    public static final int LEFT_MODE_COUNT = 3;

    public static final int RIGHT_MODE_SLOTS = 0;
    public static final int RIGHT_MODE_BARS = 1;
    public static final int RIGHT_MODE_DEVICES = 2;
    public static final int RIGHT_MODE_COUNT = 3;

    public enum LayoutMode {
        STRIP,        // 4x1 / 3x1 / 2x1 horizontal strip (2-page toggle)
        COLUMN,       // 1x4 / 1x3 / 1x2 narrow vertical stack + sparkline
        COMPACT_2X2,  // 2x2 / 2x3 compact 3-page carousel
        MEDIUM_4X2,   // 4x2 / 3x2 V1 ⇄ V5 ⇄ V7 3-page carousel + Tap-to-Cycle
        LARGE_FULL    // 4x3 / 4x4+ panoramic fusion (V1 Telemetry + V7 Action Queue)
    }

    public static int nextMode(int current, int count) {
        if (count <= 0) return 0;
        return Math.floorMod(current + 1, count);
    }

    public static int clampMode(int value, int count) {
        if (count <= 0) return 0;
        return Math.floorMod(value, count);
    }

    /** Formats a compact widget unread badge label ({@code ""} when {@code <= 0}, {@code "99+"} above 99). */
    public static String formatUnreadBadge(int unread) {
        if (unread <= 0) return "";
        if (unread > 99) return "99+";
        return String.valueOf(unread);
    }

    public static final class AgentRow {
        public final String id;
        public final String title;
        public final String state;
        public final String provider;
        public final long tokens;
        public final int colorIndex;
        public final long[] buckets;

        public AgentRow(String id, String title, String state, long tokens) {
            this(id, title, state, "", tokens, 0, new long[0]);
        }

        public AgentRow(
                String id, String title, String state, String provider,
                long tokens, int colorIndex, long[] buckets) {
            this.id = id == null ? "" : id.trim();
            this.title = title == null ? "" : title.trim();
            this.state = state == null ? "" : state.trim();
            this.provider = provider == null ? "" : provider.trim();
            this.tokens = Math.max(0L, tokens);
            this.colorIndex = Math.floorMod(colorIndex, HomePulseModel.SERIES_COUNT);
            this.buckets = buckets == null ? new long[0] : buckets.clone();
        }
    }

    public static final class GpuSlotRow {
        public final int index;
        public final int utilPct;
        public final int memPct;
        public final boolean ours;
        public final boolean free;

        public GpuSlotRow(int index, int utilPct, int memPct, boolean ours, boolean free) {
            this.index = Math.max(0, index);
            this.utilPct = Math.max(0, Math.min(100, utilPct));
            this.memPct = Math.max(0, Math.min(100, memPct));
            this.ours = ours;
            this.free = free;
        }
    }

    public static final class GpuServerRow {
        public final String name;
        public final boolean occupiedByUs;
        public final int oursGpus;
        public final int freeGpus;
        public final int totalGpus;
        public final int utilPct;
        public final int memPct;
        public final int ownUtilPct;
        public final int ownMemPct;
        public final List<GpuSlotRow> slots;

        public GpuServerRow(
                String name,
                boolean occupiedByUs,
                int oursGpus,
                int freeGpus,
                int totalGpus,
                int utilPct,
                int memPct,
                List<GpuSlotRow> slots) {
            this(name, occupiedByUs, oursGpus, freeGpus, totalGpus, utilPct, memPct, 0, 0, slots);
        }

        public GpuServerRow(
                String name,
                boolean occupiedByUs,
                int oursGpus,
                int freeGpus,
                int totalGpus,
                int utilPct,
                int memPct,
                int ownUtilPct,
                int ownMemPct,
                List<GpuSlotRow> slots) {
            this.name = (name == null || name.trim().isEmpty()) ? "GPU" : name.trim();
            this.occupiedByUs = occupiedByUs;
            this.oursGpus = Math.max(0, oursGpus);
            this.freeGpus = Math.max(0, freeGpus);
            this.totalGpus = Math.max(0, totalGpus);
            this.utilPct = Math.max(0, Math.min(100, utilPct));
            this.memPct = Math.max(0, Math.min(100, memPct));
            this.ownUtilPct = Math.max(0, Math.min(100, ownUtilPct));
            this.ownMemPct = Math.max(0, Math.min(100, ownMemPct));
            this.slots = slots == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(slots));
        }

        /** True when this server is currently occupied by our active tasks (mirrors HomeBoardCompactFormat). */
        public boolean isOccupiedByCurrentTasks() {
            if (occupiedByUs || oursGpus > 0 || ownUtilPct > 0 || ownMemPct > 0) {
                return true;
            }
            for (GpuSlotRow slot : slots) {
                if (slot != null && slot.ours) {
                    return true;
                }
            }
            return false;
        }
    }

    public static final class DeviceRow {
        public final String label;
        public final String state;
        public final String kind;
        public final int runningJobs;

        public DeviceRow(String label, String state, String kind, int runningJobs) {
            this.label = label == null ? "" : label.trim();
            this.state = state == null ? "unknown" : state.trim();
            this.kind = kind == null ? "" : kind.trim();
            this.runningJobs = Math.max(0, runningJobs);
        }
    }

    public static final class ActionRow {
        /** One of: {@code acceptance | approval | decision | reply | session | assigned}. */
        public final String kind;
        public final String uid;
        public final String title;
        public final String subtitle;
        public final String timeLabel;
        public final boolean unread;
        public final String projectId;
        public final String projectName;
        /** One of: {@code unit | review_group | session | ""}. */
        public final String targetType;
        public final String unitType;

        public ActionRow(String kind, String uid, String title, String subtitle, String timeLabel, boolean unread) {
            this(kind, uid, title, subtitle, timeLabel, unread, "", "",
                    inferTargetType(kind, uid), "");
        }

        public ActionRow(
                String kind, String uid, String title, String subtitle, String timeLabel, boolean unread,
                String projectId, String projectName, String targetType, String unitType) {
            this.kind = (kind == null || kind.trim().isEmpty()) ? "acceptance" : kind.trim();
            this.uid = uid == null ? "" : uid.trim();
            this.title = title == null ? "" : title.trim();
            this.subtitle = subtitle == null ? "" : subtitle.trim();
            this.timeLabel = timeLabel == null ? "" : timeLabel.trim();
            this.unread = unread;
            this.projectId = projectId == null ? "" : projectId.trim();
            this.projectName = projectName == null ? "" : projectName.trim();
            this.targetType = (targetType == null || targetType.trim().isEmpty())
                    ? inferTargetType(this.kind, this.uid) : targetType.trim();
            this.unitType = unitType == null ? "" : unitType.trim();
        }

        private static String inferTargetType(String kind, String uid) {
            String u = uid == null ? "" : uid.trim();
            if ("session".equals(kind)) return u.isEmpty() ? "" : "session";
            if (u.startsWith("RG-") || u.startsWith("rg-")) return "review_group";
            return u.isEmpty() ? "" : "unit";
        }
    }

    public static final class Snapshot {
        public final boolean signedIn;
        public final String scopeLabel;
        public final String health; // ok | attention | alert | idle
        public final int needsTotal;
        public final int needsUnread;
        public final int needsApproval;
        public final int needsAcceptance;
        public final int needsDecision;
        public final int needsReplies;
        public final int needsAgent;
        public final int agentsRunning;
        public final int agentsWaiting;
        public final int agentsErrored;
        public final int agentsTotal;
        public final String gpuValue;
        public final String gpuServerName;
        public final int gpuOurs;
        public final int gpuFree;
        public final int gpuTotal;
        public final int gpuUtilPct;
        public final int gpuMemPct;
        public final int gpuOwnUtilPct;
        public final int gpuOwnMemPct;
        public final int gpuRunning;
        public final int gpuQueued;
        public final int gpuFailed;
        public final int devicesOnline;
        public final int devicesTotal;
        public final long tokenTotal1h;
        public final long tokenPeakBucket;
        public final long[] tokenBuckets;
        public final long updatedAtMs;
        public final List<AgentRow> topAgents;
        public final List<GpuSlotRow> gpuSlots;
        public final List<GpuServerRow> gpuServers;
        public final List<DeviceRow> topDevices;
        public final List<ActionRow> topActions;

        public Snapshot(
                boolean signedIn,
                String scopeLabel,
                String health,
                int needsTotal,
                int needsUnread,
                int agentsRunning,
                int agentsWaiting,
                int agentsErrored,
                int agentsTotal,
                String gpuValue,
                int gpuRunning,
                int gpuQueued,
                int gpuFailed,
                int devicesOnline,
                int devicesTotal,
                long updatedAtMs,
                List<AgentRow> topAgents) {
            this(signedIn, scopeLabel, health,
                    needsTotal, needsUnread, 0, 0, 0, 0, 0,
                    agentsRunning, agentsWaiting, agentsErrored, agentsTotal,
                    gpuValue, "", 0, 0, 0, 0, 0, gpuRunning, gpuQueued, gpuFailed,
                    devicesOnline, devicesTotal,
                    0L, 0L, new long[0], updatedAtMs,
                    topAgents, Collections.emptyList(), Collections.emptyList(),
                    Collections.emptyList(), Collections.emptyList());
        }

        public Snapshot(
                boolean signedIn,
                String scopeLabel,
                String health,
                int needsTotal,
                int needsUnread,
                int needsApproval,
                int needsAcceptance,
                int needsDecision,
                int needsReplies,
                int needsAgent,
                int agentsRunning,
                int agentsWaiting,
                int agentsErrored,
                int agentsTotal,
                String gpuValue,
                String gpuServerName,
                int gpuOurs,
                int gpuFree,
                int gpuTotal,
                int gpuUtilPct,
                int gpuMemPct,
                int gpuRunning,
                int gpuQueued,
                int gpuFailed,
                int devicesOnline,
                int devicesTotal,
                long tokenTotal1h,
                long tokenPeakBucket,
                long[] tokenBuckets,
                long updatedAtMs,
                List<AgentRow> topAgents,
                List<GpuSlotRow> gpuSlots,
                List<DeviceRow> topDevices,
                List<ActionRow> topActions) {
            this(signedIn, scopeLabel, health,
                    needsTotal, needsUnread, needsApproval, needsAcceptance, needsDecision, needsReplies, needsAgent,
                    agentsRunning, agentsWaiting, agentsErrored, agentsTotal,
                    gpuValue, gpuServerName, gpuOurs, gpuFree, gpuTotal, gpuUtilPct, gpuMemPct, 0, 0,
                    gpuRunning, gpuQueued, gpuFailed, devicesOnline, devicesTotal,
                    tokenTotal1h, tokenPeakBucket, tokenBuckets, updatedAtMs,
                    topAgents, gpuSlots, Collections.emptyList(), topDevices, topActions);
        }

        public Snapshot(
                boolean signedIn,
                String scopeLabel,
                String health,
                int needsTotal,
                int needsUnread,
                int needsApproval,
                int needsAcceptance,
                int needsDecision,
                int needsReplies,
                int needsAgent,
                int agentsRunning,
                int agentsWaiting,
                int agentsErrored,
                int agentsTotal,
                String gpuValue,
                String gpuServerName,
                int gpuOurs,
                int gpuFree,
                int gpuTotal,
                int gpuUtilPct,
                int gpuMemPct,
                int gpuRunning,
                int gpuQueued,
                int gpuFailed,
                int devicesOnline,
                int devicesTotal,
                long tokenTotal1h,
                long tokenPeakBucket,
                long[] tokenBuckets,
                long updatedAtMs,
                List<AgentRow> topAgents,
                List<GpuSlotRow> gpuSlots,
                List<GpuServerRow> gpuServers,
                List<DeviceRow> topDevices,
                List<ActionRow> topActions) {
            this(signedIn, scopeLabel, health,
                    needsTotal, needsUnread, needsApproval, needsAcceptance, needsDecision, needsReplies, needsAgent,
                    agentsRunning, agentsWaiting, agentsErrored, agentsTotal,
                    gpuValue, gpuServerName, gpuOurs, gpuFree, gpuTotal, gpuUtilPct, gpuMemPct, 0, 0,
                    gpuRunning, gpuQueued, gpuFailed, devicesOnline, devicesTotal,
                    tokenTotal1h, tokenPeakBucket, tokenBuckets, updatedAtMs,
                    topAgents, gpuSlots, gpuServers, topDevices, topActions);
        }

        public Snapshot(
                boolean signedIn,
                String scopeLabel,
                String health,
                int needsTotal,
                int needsUnread,
                int needsApproval,
                int needsAcceptance,
                int needsDecision,
                int needsReplies,
                int needsAgent,
                int agentsRunning,
                int agentsWaiting,
                int agentsErrored,
                int agentsTotal,
                String gpuValue,
                String gpuServerName,
                int gpuOurs,
                int gpuFree,
                int gpuTotal,
                int gpuUtilPct,
                int gpuMemPct,
                int gpuOwnUtilPct,
                int gpuOwnMemPct,
                int gpuRunning,
                int gpuQueued,
                int gpuFailed,
                int devicesOnline,
                int devicesTotal,
                long tokenTotal1h,
                long tokenPeakBucket,
                long[] tokenBuckets,
                long updatedAtMs,
                List<AgentRow> topAgents,
                List<GpuSlotRow> gpuSlots,
                List<GpuServerRow> gpuServers,
                List<DeviceRow> topDevices,
                List<ActionRow> topActions) {
            this.signedIn = signedIn;
            this.scopeLabel = scopeLabel == null ? "" : scopeLabel.trim();
            this.health = health == null ? "idle" : health.trim();
            this.needsTotal = Math.max(0, needsTotal);
            this.needsUnread = Math.max(0, needsUnread);
            this.needsApproval = Math.max(0, needsApproval);
            this.needsAcceptance = Math.max(0, needsAcceptance);
            this.needsDecision = Math.max(0, needsDecision);
            this.needsReplies = Math.max(0, needsReplies);
            this.needsAgent = Math.max(0, needsAgent);
            this.agentsRunning = Math.max(0, agentsRunning);
            this.agentsWaiting = Math.max(0, agentsWaiting);
            this.agentsErrored = Math.max(0, agentsErrored);
            this.agentsTotal = Math.max(0, agentsTotal);
            this.gpuValue = (gpuValue == null || gpuValue.trim().isEmpty()) ? "—" : gpuValue.trim();
            this.gpuServerName = gpuServerName == null ? "" : gpuServerName.trim();
            this.gpuOurs = Math.max(0, gpuOurs);
            this.gpuFree = Math.max(0, gpuFree);
            this.gpuTotal = Math.max(0, gpuTotal);
            this.gpuUtilPct = Math.max(0, Math.min(100, gpuUtilPct));
            this.gpuMemPct = Math.max(0, Math.min(100, gpuMemPct));
            this.gpuOwnUtilPct = Math.max(0, Math.min(100, gpuOwnUtilPct));
            this.gpuOwnMemPct = Math.max(0, Math.min(100, gpuOwnMemPct));
            this.gpuRunning = Math.max(0, gpuRunning);
            this.gpuQueued = Math.max(0, gpuQueued);
            this.gpuFailed = Math.max(0, gpuFailed);
            this.devicesOnline = Math.max(0, devicesOnline);
            this.devicesTotal = Math.max(0, devicesTotal);
            this.tokenTotal1h = Math.max(0L, tokenTotal1h);
            this.tokenPeakBucket = Math.max(0L, tokenPeakBucket);
            this.tokenBuckets = tokenBuckets == null ? new long[0] : tokenBuckets.clone();
            this.updatedAtMs = Math.max(0L, updatedAtMs);
            this.topAgents = topAgents == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(topAgents));
            this.gpuSlots = gpuSlots == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(gpuSlots));
            if (gpuServers != null && !gpuServers.isEmpty()) {
                this.gpuServers = Collections.unmodifiableList(new ArrayList<>(gpuServers));
            } else if (!this.gpuSlots.isEmpty() || !this.gpuServerName.isEmpty()) {
                this.gpuServers = Collections.singletonList(new GpuServerRow(
                        this.gpuServerName.isEmpty() ? "GPU" : this.gpuServerName,
                        this.gpuOurs > 0, this.gpuOurs, this.gpuFree,
                        Math.max(this.gpuTotal, this.gpuSlots.size()),
                        this.gpuUtilPct, this.gpuMemPct,
                        this.gpuOwnUtilPct, this.gpuOwnMemPct, this.gpuSlots));
            } else {
                this.gpuServers = Collections.emptyList();
            }
            this.topDevices = topDevices == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(topDevices));
            this.topActions = topActions == null
                    ? Collections.emptyList()
                    : Collections.unmodifiableList(new ArrayList<>(topActions));
        }

        public static Snapshot signedOut() {
            return new Snapshot(false, "", "idle", 0, 0, 0, 0, 0, 0, "—", 0, 0, 0, 0, 0, 0L,
                    Collections.emptyList());
        }

        public static Snapshot fromPulse(HomePulseModel pulse, String scopeLabel, long nowMs) {
            return fromPulse(pulse, null, scopeLabel, nowMs);
        }

        public static Snapshot fromPulse(
                HomePulseModel pulse, JSONObject boardJson, String scopeLabel, long nowMs) {
            List<ActionRow> actions = extractTopActions(boardJson, pulse);
            if (pulse == null) {
                return new Snapshot(true, scopeLabel, "idle",
                        0, 0, 0, 0, 0, 0, 0,
                        0, 0, 0, 0,
                        "—", "", 0, 0, 0, 0, 0, 0, 0, 0,
                        0, 0,
                        0L, 0L, new long[0], nowMs,
                        Collections.emptyList(), Collections.emptyList(),
                        Collections.emptyList(), actions);
            }
            String healthStr;
            switch (pulse.health) {
                case ALERT: healthStr = "alert"; break;
                case ATTENTION: healthStr = "attention"; break;
                case HEALTHY: healthStr = "ok"; break;
                default: healthStr = "idle"; break;
            }
            int gpuFree = pulse.gpu.freeGpus != null ? Math.max(0, pulse.gpu.freeGpus) : 0;
            int gpuTotal = pulse.gpu.totalGpus != null ? Math.max(0, pulse.gpu.totalGpus) : 0;
            String gpuVal;
            if (gpuTotal > 0) {
                gpuVal = gpuFree + "/" + gpuTotal;
            } else if (pulse.gpu.running > 0 || pulse.gpu.queued > 0) {
                gpuVal = String.valueOf(pulse.gpu.running + pulse.gpu.queued);
            } else {
                gpuVal = pulse.gpu.configured ? "0" : "—";
            }

            // Align occupancy strictly with Me > Board > GPU > Load (HomeBoardCompactFormat)
            Set<HomePulseModel.GpuServer> occupiedSet = Collections.newSetFromMap(new IdentityHashMap<>());
            occupiedSet.addAll(HomeBoardCompactFormat.filterOccupiedGpuServers(pulse.gpu));

            // Collect up to MAX_WIDGET_GPU_SERVERS GPU servers (occupied-by-us & busiest first)
            List<HomePulseModel.GpuServer> sortedSrvs = new ArrayList<>();
            for (HomePulseModel.GpuServer srv : pulse.gpu.servers) {
                if (srv != null) sortedSrvs.add(srv);
            }
            sortedSrvs.sort((a, b) -> {
                boolean occA = a.occupiedByUs || occupiedSet.contains(a);
                boolean occB = b.occupiedByUs || occupiedSet.contains(b);
                if (occA != occB) return occA ? -1 : 1;
                int busyA = Math.max(0, a.totalGpus - a.freeGpus);
                int busyB = Math.max(0, b.totalGpus - b.freeGpus);
                if (busyA != busyB) return Integer.compare(busyB, busyA);
                if (a.slots.size() != b.slots.size()) return Integer.compare(b.slots.size(), a.slots.size());
                return a.name.compareToIgnoreCase(b.name);
            });

            double weightedOwnUtilSum = 0.0;
            double weightedOwnMemSum = 0.0;
            int totalWeight = 0;
            for (HomePulseModel.GpuServer srv : sortedSrvs) {
                int w = Math.max(1, Math.max(srv.totalGpus, srv.slots.size()));
                weightedOwnUtilSum += Math.max(0.0, srv.ownUtilPct) * w;
                weightedOwnMemSum += Math.max(0.0, srv.ownMemPct) * w;
                totalWeight += w;
            }

            List<GpuServerRow> serverRows = new ArrayList<>();
            for (HomePulseModel.GpuServer srv : sortedSrvs) {
                List<GpuSlotRow> srvSlots = new ArrayList<>();
                for (HomePulseModel.GpuSlot s : srv.slots) {
                    if (s == null) continue;
                    srvSlots.add(new GpuSlotRow(s.index, (int) Math.round(s.utilPct),
                            (int) Math.round(s.memPct), s.ours, s.free));
                    if (srvSlots.size() >= MAX_WIDGET_GPU_SLOTS_PER_SERVER) break;
                }
                boolean occupied = srv.occupiedByUs || occupiedSet.contains(srv);
                serverRows.add(new GpuServerRow(
                        srv.name,
                        occupied,
                        srv.oursGpus,
                        srv.freeGpus,
                        Math.max(srv.totalGpus, srvSlots.size()),
                        (int) Math.round(srv.avgUtilPct),
                        (int) Math.round(srv.avgMemPct),
                        (int) Math.round(srv.ownUtilPct),
                        (int) Math.round(srv.ownMemPct),
                        srvSlots));
                if (serverRows.size() >= MAX_WIDGET_GPU_SERVERS) break;
            }

            String serverName = "";
            List<GpuSlotRow> slots = new ArrayList<>();
            HomePulseModel.GpuServer primarySrv = sortedSrvs.isEmpty() ? null : sortedSrvs.get(0);
            if (!serverRows.isEmpty()) {
                GpuServerRow first = serverRows.get(0);
                serverName = first.name;
                for (int i = 0; i < Math.min(4, first.slots.size()); i++) {
                    slots.add(first.slots.get(i));
                }
            }
            int gpuUtil = (int) Math.round(pulse.gpu.avgUtilPct > 0 ? pulse.gpu.avgUtilPct
                    : (primarySrv != null ? primarySrv.avgUtilPct : 0.0));
            int gpuMem = (int) Math.round(pulse.gpu.avgMemPct > 0 ? pulse.gpu.avgMemPct
                    : (primarySrv != null ? primarySrv.avgMemPct : 0.0));
            int gpuOwnUtil = totalWeight > 0
                    ? Math.min(gpuUtil, (int) Math.round(weightedOwnUtilSum / totalWeight))
                    : 0;
            int gpuOwnMem = totalWeight > 0
                    ? Math.min(gpuMem, (int) Math.round(weightedOwnMemSum / totalWeight))
                    : 0;

            // Downsample total token series & match per-session series
            long[] totalBuckets = HomePulseModel.downsampleBuckets(pulse.tokenSeries.buckets, SWIMLANE_CELLS);
            long tokenTotal = pulse.tokenSeries.totalInWindow();
            long peakBucket = 0L;
            for (long v : totalBuckets) if (v > peakBucket) peakBucket = v;
            if (peakBucket == 0L) peakBucket = pulse.tokenSeries.peakBucket();

            List<AgentRow> rows = new ArrayList<>();
            for (HomePulseModel.AgentItem item : pulse.agents.items) {
                if (item == null || !HomeBoardCompactFormat.isRunningAgentState(item.state)) continue;
                long[] sBuckets = findSessionBuckets(pulse.tokenSeries, item.id, item.title);
                rows.add(new AgentRow(item.id, item.title, item.state, item.provider,
                        item.tokens, item.colorIndex, sBuckets));
                if (rows.size() >= MAX_WIDGET_AGENTS) break;
            }
            // Fallback to tokenSeries.sessions when agents.items has no running agents
            if (rows.isEmpty()) {
                for (HomePulseModel.TokenSessionSeries s : pulse.tokenSeries.sessions) {
                    if (s == null || !HomeBoardCompactFormat.isRunningAgentState(s.state)) continue;
                    rows.add(new AgentRow(s.id, s.title, s.state, "",
                            s.tokens1h > 0 ? s.tokens1h : s.totalTokens,
                            s.colorIndex,
                            HomePulseModel.downsampleBuckets(s.buckets, SWIMLANE_CELLS)));
                    if (rows.size() >= MAX_WIDGET_AGENTS) break;
                }
            }

            List<DeviceRow> devs = new ArrayList<>();
            for (HomePulseModel.DeviceItem d : pulse.devices.items) {
                if (d == null) continue;
                devs.add(new DeviceRow(d.label, d.state, d.kind, d.runningJobs));
                if (devs.size() >= MAX_WIDGET_DEVICES) break;
            }

            return new Snapshot(
                    true,
                    scopeLabel,
                    healthStr,
                    pulse.needs.total,
                    pulse.needs.unread,
                    pulse.needs.approval,
                    pulse.needs.acceptance,
                    pulse.needs.decision,
                    pulse.needs.repliesTotal,
                    pulse.needs.agent,
                    pulse.agents.running,
                    pulse.agents.waiting,
                    pulse.agents.errored,
                    pulse.agents.total,
                    gpuVal,
                    serverName,
                    pulse.gpu.oursGpus,
                    gpuFree,
                    gpuTotal,
                    gpuUtil,
                    gpuMem,
                    gpuOwnUtil,
                    gpuOwnMem,
                    pulse.gpu.running,
                    pulse.gpu.queued,
                    pulse.gpu.failed,
                    pulse.devices.online,
                    pulse.devices.total,
                    tokenTotal,
                    peakBucket,
                    totalBuckets,
                    nowMs,
                    rows,
                    slots,
                    serverRows,
                    devs,
                    actions);
        }

        public Snapshot withTopActions(List<ActionRow> actions) {
            return new Snapshot(
                    signedIn, scopeLabel, health,
                    needsTotal, needsUnread, needsApproval, needsAcceptance, needsDecision, needsReplies, needsAgent,
                    agentsRunning, agentsWaiting, agentsErrored, agentsTotal,
                    gpuValue, gpuServerName, gpuOurs, gpuFree, gpuTotal, gpuUtilPct, gpuMemPct,
                    gpuOwnUtilPct, gpuOwnMemPct,
                    gpuRunning, gpuQueued, gpuFailed,
                    devicesOnline, devicesTotal,
                    tokenTotal1h, tokenPeakBucket, tokenBuckets, updatedAtMs,
                    topAgents, gpuSlots, gpuServers, topDevices, actions);
        }

        public Snapshot withNeedsUnread(int nextUnread) {
            int safeUnread = Math.max(0, nextUnread);
            int safeTotal = Math.max(needsTotal, safeUnread);
            return new Snapshot(
                    signedIn, scopeLabel, health,
                    safeTotal, safeUnread, needsApproval, needsAcceptance, needsDecision, needsReplies, needsAgent,
                    agentsRunning, agentsWaiting, agentsErrored, agentsTotal,
                    gpuValue, gpuServerName, gpuOurs, gpuFree, gpuTotal, gpuUtilPct, gpuMemPct,
                    gpuOwnUtilPct, gpuOwnMemPct,
                    gpuRunning, gpuQueued, gpuFailed,
                    devicesOnline, devicesTotal,
                    tokenTotal1h, tokenPeakBucket, tokenBuckets, updatedAtMs,
                    topAgents, gpuSlots, gpuServers, topDevices, topActions);
        }

        public String toJson() {
            JSONObject o = new JSONObject();
            try {
                o.put("signed_in", signedIn)
                        .put("scope", scopeLabel)
                        .put("health", health)
                        .put("needs_total", needsTotal)
                        .put("needs_unread", needsUnread)
                        .put("needs_approval", needsApproval)
                        .put("needs_acceptance", needsAcceptance)
                        .put("needs_decision", needsDecision)
                        .put("needs_replies", needsReplies)
                        .put("needs_agent", needsAgent)
                        .put("agents_running", agentsRunning)
                        .put("agents_waiting", agentsWaiting)
                        .put("agents_errored", agentsErrored)
                        .put("agents_total", agentsTotal)
                        .put("gpu_value", gpuValue)
                        .put("gpu_server", gpuServerName)
                        .put("gpu_ours", gpuOurs)
                        .put("gpu_free", gpuFree)
                        .put("gpu_total", gpuTotal)
                        .put("gpu_util", gpuUtilPct)
                        .put("gpu_mem", gpuMemPct)
                        .put("gpu_own_util", gpuOwnUtilPct)
                        .put("gpu_own_mem", gpuOwnMemPct)
                        .put("gpu_running", gpuRunning)
                        .put("gpu_queued", gpuQueued)
                        .put("gpu_failed", gpuFailed)
                        .put("devices_online", devicesOnline)
                        .put("devices_total", devicesTotal)
                        .put("token_total_1h", tokenTotal1h)
                        .put("token_peak", tokenPeakBucket)
                        .put("token_buckets", toLongJsonArray(tokenBuckets))
                        .put("updated_at_ms", updatedAtMs);
                JSONArray arr = new JSONArray();
                for (AgentRow r : topAgents) {
                    arr.put(new JSONObject()
                            .put("id", r.id)
                            .put("title", r.title)
                            .put("state", r.state)
                            .put("provider", r.provider)
                            .put("tokens", r.tokens)
                            .put("color_index", r.colorIndex)
                            .put("buckets", toLongJsonArray(r.buckets)));
                }
                o.put("top_agents", arr);
                JSONArray sArr = new JSONArray();
                for (GpuSlotRow s : gpuSlots) {
                    sArr.put(new JSONObject()
                            .put("index", s.index)
                            .put("util", s.utilPct)
                            .put("mem", s.memPct)
                            .put("ours", s.ours)
                            .put("free", s.free));
                }
                o.put("gpu_slots", sArr);
                JSONArray srvArr = new JSONArray();
                for (GpuServerRow srv : gpuServers) {
                    JSONArray subSlots = new JSONArray();
                    for (GpuSlotRow s : srv.slots) {
                        subSlots.put(new JSONObject()
                                .put("index", s.index)
                                .put("util", s.utilPct)
                                .put("mem", s.memPct)
                                .put("ours", s.ours)
                                .put("free", s.free));
                    }
                    srvArr.put(new JSONObject()
                            .put("name", srv.name)
                            .put("ours_flag", srv.occupiedByUs)
                            .put("ours_gpus", srv.oursGpus)
                            .put("free_gpus", srv.freeGpus)
                            .put("total_gpus", srv.totalGpus)
                            .put("util", srv.utilPct)
                            .put("mem", srv.memPct)
                            .put("own_util", srv.ownUtilPct)
                            .put("own_mem", srv.ownMemPct)
                            .put("slots", subSlots));
                }
                o.put("gpu_servers", srvArr);
                JSONArray dArr = new JSONArray();
                for (DeviceRow d : topDevices) {
                    dArr.put(new JSONObject()
                            .put("label", d.label)
                            .put("state", d.state)
                            .put("kind", d.kind)
                            .put("jobs", d.runningJobs));
                }
                o.put("top_devices", dArr);
                JSONArray aArr = new JSONArray();
                for (ActionRow a : topActions) {
                    aArr.put(new JSONObject()
                            .put("kind", a.kind)
                            .put("uid", a.uid)
                            .put("title", a.title)
                            .put("subtitle", a.subtitle)
                            .put("time", a.timeLabel)
                            .put("unread", a.unread)
                            .put("project_id", a.projectId)
                            .put("project_name", a.projectName)
                            .put("target_type", a.targetType)
                            .put("unit_type", a.unitType));
                }
                o.put("top_actions", aArr);
            } catch (JSONException ignored) {}
            return o.toString();
        }

        public static Snapshot fromJson(String raw) {
            if (raw == null || raw.trim().isEmpty()) return null;
            try {
                JSONObject o = new JSONObject(raw);
                List<AgentRow> rows = new ArrayList<>();
                JSONArray arr = o.optJSONArray("top_agents");
                for (int i = 0; arr != null && i < arr.length(); i++) {
                    JSONObject item = arr.optJSONObject(i);
                    if (item == null) continue;
                    rows.add(new AgentRow(
                            item.optString("id", ""),
                            item.optString("title", ""),
                            item.optString("state", ""),
                            item.optString("provider", ""),
                            item.optLong("tokens", 0L),
                            item.optInt("color_index", i),
                            parseLongArray(item.optJSONArray("buckets"))));
                }
                List<GpuSlotRow> slots = new ArrayList<>();
                JSONArray sArr = o.optJSONArray("gpu_slots");
                for (int i = 0; sArr != null && i < sArr.length(); i++) {
                    JSONObject item = sArr.optJSONObject(i);
                    if (item == null) continue;
                    slots.add(new GpuSlotRow(
                            item.optInt("index", i),
                            item.optInt("util", 0),
                            item.optInt("mem", 0),
                            item.optBoolean("ours", false),
                            item.optBoolean("free", false)));
                }
                List<GpuServerRow> serverRows = new ArrayList<>();
                JSONArray srvArr = o.optJSONArray("gpu_servers");
                for (int i = 0; srvArr != null && i < srvArr.length(); i++) {
                    JSONObject srvObj = srvArr.optJSONObject(i);
                    if (srvObj == null) continue;
                    List<GpuSlotRow> subSlots = new ArrayList<>();
                    JSONArray subArr = srvObj.optJSONArray("slots");
                    for (int j = 0; subArr != null && j < subArr.length(); j++) {
                        JSONObject item = subArr.optJSONObject(j);
                        if (item == null) continue;
                        subSlots.add(new GpuSlotRow(
                                item.optInt("index", j),
                                item.optInt("util", 0),
                                item.optInt("mem", 0),
                                item.optBoolean("ours", false),
                                item.optBoolean("free", false)));
                    }
                    serverRows.add(new GpuServerRow(
                            srvObj.optString("name", "GPU"),
                            srvObj.optBoolean("ours_flag", false),
                            srvObj.optInt("ours_gpus", 0),
                            srvObj.optInt("free_gpus", 0),
                            srvObj.optInt("total_gpus", subSlots.size()),
                            srvObj.optInt("util", 0),
                            srvObj.optInt("mem", 0),
                            srvObj.optInt("own_util", 0),
                            srvObj.optInt("own_mem", 0),
                            subSlots));
                }
                List<DeviceRow> devs = new ArrayList<>();
                JSONArray dArr = o.optJSONArray("top_devices");
                for (int i = 0; dArr != null && i < dArr.length(); i++) {
                    JSONObject item = dArr.optJSONObject(i);
                    if (item == null) continue;
                    devs.add(new DeviceRow(
                            item.optString("label", ""),
                            item.optString("state", "unknown"),
                            item.optString("kind", ""),
                            item.optInt("jobs", 0)));
                }
                List<ActionRow> actions = new ArrayList<>();
                JSONArray aArr = o.optJSONArray("top_actions");
                for (int i = 0; aArr != null && i < aArr.length(); i++) {
                    JSONObject item = aArr.optJSONObject(i);
                    if (item == null) continue;
                    actions.add(new ActionRow(
                            item.optString("kind", "acceptance"),
                            item.optString("uid", ""),
                            item.optString("title", ""),
                            item.optString("subtitle", ""),
                            item.optString("time", ""),
                            item.optBoolean("unread", false),
                            item.optString("project_id", ""),
                            item.optString("project_name", ""),
                            item.optString("target_type", ""),
                            item.optString("unit_type", "")));
                }
                return new Snapshot(
                        o.optBoolean("signed_in", true),
                        o.optString("scope", ""),
                        o.optString("health", "idle"),
                        o.optInt("needs_total", 0),
                        o.optInt("needs_unread", 0),
                        o.optInt("needs_approval", 0),
                        o.optInt("needs_acceptance", 0),
                        o.optInt("needs_decision", 0),
                        o.optInt("needs_replies", 0),
                        o.optInt("needs_agent", 0),
                        o.optInt("agents_running", 0),
                        o.optInt("agents_waiting", 0),
                        o.optInt("agents_errored", 0),
                        o.optInt("agents_total", 0),
                        o.optString("gpu_value", "—"),
                        o.optString("gpu_server", ""),
                        o.optInt("gpu_ours", 0),
                        o.optInt("gpu_free", 0),
                        o.optInt("gpu_total", 0),
                        o.optInt("gpu_util", 0),
                        o.optInt("gpu_mem", 0),
                        o.optInt("gpu_own_util", 0),
                        o.optInt("gpu_own_mem", 0),
                        o.optInt("gpu_running", 0),
                        o.optInt("gpu_queued", 0),
                        o.optInt("gpu_failed", 0),
                        o.optInt("devices_online", 0),
                        o.optInt("devices_total", 0),
                        o.optLong("token_total_1h", 0L),
                        o.optLong("token_peak", 0L),
                        parseLongArray(o.optJSONArray("token_buckets")),
                        o.optLong("updated_at_ms", 0L),
                        rows,
                        slots,
                        serverRows,
                        devs,
                        actions);
            } catch (JSONException ignored) {
                return null;
            }
        }
    }

    /**
     * Pure-Java Fritsch-Carlson monotone cubic Hermite spline tangent calculator.
     * Guarantees zero vertical overshoot between consecutive samples when plotting curves on
     * compact widget canvases.
     */
    public static float[] computeMonotoneTangents(float[] xs, float[] ys) {
        int n = Math.min(xs == null ? 0 : xs.length, ys == null ? 0 : ys.length);
        float[] t = new float[n];
        if (n <= 1) return t;
        float[] dx = new float[n - 1];
        float[] m = new float[n - 1];
        for (int i = 0; i < n - 1; i++) {
            dx[i] = xs[i + 1] - xs[i];
            float d = dx[i] == 0f ? 1f : dx[i];
            m[i] = (ys[i + 1] - ys[i]) / d;
        }
        t[0] = m[0];
        t[n - 1] = m[n - 2];
        for (int i = 1; i < n - 1; i++) {
            t[i] = (m[i - 1] * m[i] <= 0f) ? 0f : (m[i - 1] + m[i]) * 0.5f;
        }
        for (int i = 0; i < n - 1; i++) {
            if (Math.abs(m[i]) < 1e-6f) {
                t[i] = 0f;
                t[i + 1] = 0f;
            } else {
                float a = t[i] / m[i];
                float b = t[i + 1] / m[i];
                float h = (float) Math.hypot(a, b);
                if (h > 3f) {
                    float s = 3f / h;
                    t[i] = s * a * m[i];
                    t[i + 1] = s * b * m[i];
                }
            }
        }
        return t;
    }

    /**
     * Filters GPU server rows to only those currently occupied by our active tasks,
     * aligning the widget Compute Load panel 1:1 with {@code Me > Board > GPU > Load}.
     */
    public static List<GpuServerRow> occupiedGpuServers(List<GpuServerRow> servers) {
        if (servers == null || servers.isEmpty()) {
            return Collections.emptyList();
        }
        List<GpuServerRow> out = new ArrayList<>();
        for (GpuServerRow srv : servers) {
            if (srv != null && srv.isOccupiedByCurrentTasks()) {
                out.add(srv);
            }
        }
        return Collections.unmodifiableList(out);
    }

    /** Short uppercase provider tag matching the R3 Demo Board (`AGY`, `CLD`, `CDX`, etc.). */
    public static String shortProviderTag(String provider) {
        if (provider == null || provider.trim().isEmpty()) return "";
        String p = provider.trim().toLowerCase(Locale.ROOT);
        if (p.contains("antigravity") || p.contains("agy")) return "AGY";
        if (p.contains("claude")) return "CLD";
        if (p.contains("codex") || p.contains("openai")) return "CDX";
        if (p.contains("gemini")) return "GEM";
        return p.length() > 3 ? p.substring(0, 3).toUpperCase(Locale.ROOT) : p.toUpperCase(Locale.ROOT);
    }

    private static long[] findSessionBuckets(HomePulseModel.TokenSeries ts, String id, String title) {
        if (ts == null || ts.sessions.isEmpty()) return new long[0];
        for (HomePulseModel.TokenSessionSeries s : ts.sessions) {
            if (s == null) continue;
            if ((!id.isEmpty() && id.equals(s.id)) || (!title.isEmpty() && title.equals(s.title))) {
                return HomePulseModel.downsampleBuckets(s.buckets, SWIMLANE_CELLS);
            }
        }
        return new long[0];
    }

    /**
     * Extracts up to {@link #MAX_WIDGET_ACTIONS} deduplicated actionable items (unread first)
     * from {@code /api/me/board} and/or waiting agents, preserving project/target routing metadata
     * for direct deep-link jumps from the Home Screen widget.
     */
    public static List<ActionRow> extractTopActions(JSONObject boardJson, HomePulseModel pulse) {
        Map<String, ActionRow> dedup = new LinkedHashMap<>();
        if (boardJson != null) {
            JSONArray projects = boardJson.optJSONArray("projects");
            for (int i = 0; projects != null && i < projects.length(); i++) {
                JSONObject proj = projects.optJSONObject(i);
                if (proj == null) continue;
                String projId = proj.optString("id", "").trim();
                String projName = proj.optString("name", "").trim();
                if (projName.isEmpty()) projName = projId;
                JSONObject groups = proj.optJSONObject("groups");
                if (groups == null) continue;
                collectGroupActions(groups.optJSONArray("review"), "review", projId, projName, dedup);
                collectGroupActions(groups.optJSONArray("decision"), "decision", projId, projName, dedup);
                collectGroupActions(groups.optJSONArray("session"), "session", projId, projName, dedup);
                collectGroupActions(groups.optJSONArray("reply"), "reply", projId, projName, dedup);
                collectGroupActions(groups.optJSONArray("assigned"), "assigned", projId, projName, dedup);
            }
        }
        List<ActionRow> out = new ArrayList<>();
        for (ActionRow r : dedup.values()) {
            if (r.unread) {
                out.add(r);
                if (out.size() >= MAX_WIDGET_ACTIONS) return out;
            }
        }
        for (ActionRow r : dedup.values()) {
            if (!r.unread) {
                out.add(r);
                if (out.size() >= MAX_WIDGET_ACTIONS) return out;
            }
        }
        if (out.isEmpty() && pulse != null) {
            for (HomePulseModel.AgentItem a : pulse.agents.items) {
                if (a == null) continue;
                if ("waiting".equals(a.state)) {
                    String sub = (a.provider.isEmpty() ? "" : a.provider + " · ")
                            + (a.tokens > 0 ? HomePulseModel.fmtTokens(a.tokens) : a.state);
                    String ref = !a.id.isEmpty() ? a.id : a.taskRef;
                    out.add(new ActionRow("session", ref, a.title, sub, "", true,
                            "", "", ref.isEmpty() ? "" : "session", "session"));
                    if (out.size() >= MAX_WIDGET_ACTIONS) break;
                }
            }
        }
        return out;
    }

    private static void collectGroupActions(
            JSONArray arr, String groupKey, String projId, String projName,
            Map<String, ActionRow> dedup) {
        if (arr == null) return;
        for (int i = 0; i < arr.length(); i++) {
            JSONObject o = arr.optJSONObject(i);
            if (o == null) continue;
            String kind = groupKey;
            if ("review".equals(groupKey)) {
                kind = "approval".equalsIgnoreCase(o.optString("review_kind", ""))
                        ? "approval" : "acceptance";
            }
            String itemKind = o.optString("kind", "").trim().toLowerCase(Locale.ROOT);
            String unitType = o.optString("type", "").trim();
            boolean isSession = "session".equals(groupKey) || "session".equals(itemKind);
            String uid;
            String targetType;
            if (isSession) {
                if (HomeBoardCompactFormat.isFailedState(o.optString("state", ""))
                        || HomeBoardCompactFormat.isFailedState(o.optString("status", ""))) continue;
                uid = firstNonEmpty(o.optString("session_id", ""), o.optString("run_id", ""),
                        o.optString("id", ""), o.optString("uid", ""));
                targetType = uid.isEmpty() ? "" : "session";
            } else {
                String rawUid = firstNonEmpty(o.optString("uid", ""), o.optString("unit_uid", ""),
                        o.optString("group_id", ""), o.optString("id", ""));
                boolean isRg = "review_group".equals(itemKind)
                        || rawUid.startsWith("RG-") || rawUid.startsWith("rg-")
                        || ("review".equals(groupKey) && o.optJSONArray("members") != null && o.optString("uid", "").trim().isEmpty());
                uid = rawUid;
                targetType = uid.isEmpty() ? "" : (isRg ? "review_group" : "unit");
            }
            String title = o.optString("title", "").trim();
            if (title.isEmpty()) title = uid;
            if (title.isEmpty()) continue;
            String displayTitle = (!uid.isEmpty() && !title.startsWith(uid) && !"session".equals(kind))
                    ? (uid + " " + title) : title;
            String note = o.optString("note", o.optString("review_note", "")).trim();
            String subtitle = projName;
            if (!note.isEmpty()) {
                subtitle = projName.isEmpty() ? note : (projName + " · " + note);
            }
            boolean isNew = o.optBoolean("new", false) || o.optBoolean("unread", false);
            ActionRow row = new ActionRow(kind, uid, displayTitle, subtitle, "", isNew,
                    projId, projName, targetType, unitType);
            String dedupKey = projId + "|" + targetType + "|" + (uid.isEmpty() ? displayTitle : uid);
            ActionRow prev = dedup.get(dedupKey);
            if (prev == null) {
                dedup.put(dedupKey, row);
            } else if (row.unread && !prev.unread) {
                // Promote unread status onto the higher-priority existing entry (or switch to reply if unread)
                dedup.put(dedupKey, new ActionRow(
                        row.kind, prev.uid, prev.title,
                        prev.subtitle.isEmpty() ? row.subtitle : prev.subtitle,
                        prev.timeLabel, true,
                        prev.projectId, prev.projectName, prev.targetType,
                        prev.unitType.isEmpty() ? row.unitType : prev.unitType));
            }
        }
    }

    private static String firstNonEmpty(String... values) {
        if (values == null) return "";
        for (String v : values) {
            if (v != null && !v.trim().isEmpty()) return v.trim();
        }
        return "";
    }

    private static JSONArray toLongJsonArray(long[] arr) {
        JSONArray out = new JSONArray();
        if (arr != null) {
            for (long v : arr) out.put(Math.max(0L, v));
        }
        return out;
    }

    private static long[] parseLongArray(JSONArray arr) {
        if (arr == null || arr.length() == 0) return new long[0];
        long[] out = new long[arr.length()];
        for (int i = 0; i < arr.length(); i++) out[i] = Math.max(0L, arr.optLong(i, 0L));
        return out;
    }

    private BoardWidgetModel() {}

    /**
     * Picks the best responsive widget layout for any launcher size (dp):
     * <ul>
     *   <li>{@code minHeightDp < 100}: {@link LayoutMode#STRIP} (4x1, 3x1, 2x1)</li>
     *   <li>{@code minWidthDp < 130}: {@link LayoutMode#COLUMN} (1x4, 1x3, 1x2)</li>
     *   <li>{@code minWidthDp < 220}: {@link LayoutMode#COMPACT_2X2} (2x2, 2x3)</li>
     *   <li>{@code minHeightDp >= 210}: {@link LayoutMode#LARGE_FULL} (4x3, 4x4+)</li>
     *   <li>Otherwise: {@link LayoutMode#MEDIUM_4X2} (4x2, 3x2)</li>
     * </ul>
     */
    public static LayoutMode chooseLayout(int minWidthDp, int minHeightDp) {
        if (minWidthDp <= 0 && minHeightDp <= 0) return LayoutMode.MEDIUM_4X2;
        if (minHeightDp > 0 && minHeightDp < 100) return LayoutMode.STRIP;
        if (minWidthDp > 0 && minWidthDp < 130) return LayoutMode.COLUMN;
        if (minWidthDp > 0 && minWidthDp < 220) return LayoutMode.COMPACT_2X2;
        if (minHeightDp >= 210) return LayoutMode.LARGE_FULL;
        return LayoutMode.MEDIUM_4X2;
    }

    /**
     * Computes exact bitmap dimensions (in dp) for the adaptive 1h curve canvas so its aspect ratio
     * matches the real widget container reported by the launcher (preventing vertical stretching of
     * dots/strokes on tall HarmonyOS / HyperOS / Pixel home-screen grids).
     *
     * @param minWidthDp  {@code OPTION_APPWIDGET_MIN_WIDTH} (portrait width)
     * @param minHeightDp {@code OPTION_APPWIDGET_MIN_HEIGHT} (landscape height)
     * @param maxHeightDp {@code OPTION_APPWIDGET_MAX_HEIGHT} (portrait height; preferred when &gt; 0)
     * @param mode        resolved {@link LayoutMode}
     * @return {@code [widthDp, heightDp]}
     */
    public static int[] computeCurveCanvasDp(
            int minWidthDp, int minHeightDp, int maxHeightDp, LayoutMode mode) {
        int effW = minWidthDp > 0 ? minWidthDp : 340;
        int effH = maxHeightDp > 0 ? maxHeightDp : (minHeightDp > 0 ? minHeightDp : 196);
        if (mode == LayoutMode.COLUMN) {
            return new int[]{72, 26};
        }
        if (mode == LayoutMode.COMPACT_2X2) {
            int w = Math.max(118, Math.min(180, effW - 28));
            int h = Math.max(46, Math.min(86, effH - 102));
            return new int[]{w, h};
        }
        if (mode == LayoutMode.LARGE_FULL) {
            int w = Math.max(132, Math.min(220, (effW - 30) / 2 - 14));
            int h = Math.max(66, Math.min(126, (int) Math.round((effH - 180) * 0.56)));
            return new int[]{w, h};
        }
        // MEDIUM_4X2 (default): 2-column 50/50 telemetry deck below header + 2-line KPI strip + footer
        int w = Math.max(130, Math.min(220, (effW - 28) / 2 - 14));
        int h = Math.max(62, Math.min(138, effH - 122));
        return new int[]{w, h};
    }
}
