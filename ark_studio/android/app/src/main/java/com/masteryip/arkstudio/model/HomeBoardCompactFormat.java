/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * Pure-Java compact telemetry formatting, occupied-GPU filtering & grid-column helpers
 * shared by the embedded "Me > Board" card ({@code HomeCommandStrip} + {@code HomeMonitorDeck},
 * T-0362 / T-0380).
 */
public final class HomeBoardCompactFormat {
    private HomeBoardCompactFormat() {}

    /** Returns 3 columns for compact phone board cards and wide tablets, 2 columns otherwise. */
    public static int needsColumns(boolean compact, int screenWidthDp) {
        return (compact || screenWidthDp > 760) ? 3 : 2;
    }

    /** Formats a Needs counter pill as {@code "0"}, {@code "unread/total"}, or {@code "total"}. */
    public static String formatRatio(int unread, int total) {
        if (total <= 0) return "0";
        if (unread > 0 && unread < total) return unread + "/" + total;
        return String.valueOf(total);
    }

    /** Strips placeholder strings like {@code "None"} or {@code "null"} from task references. */
    public static String cleanTaskRef(String raw) {
        if (raw == null) return "";
        String trimmed = raw.trim();
        if (trimmed.isEmpty()) return "";
        String lower = trimmed.toLowerCase(Locale.ROOT);
        if ("none".equals(lower) || "null".equals(lower) || "n/a".equals(lower)) {
            return "";
        }
        return trimmed;
    }

    /**
     * Filters GPU servers down to those currently occupied by active ARK tasks (T-0380).
     * A server is kept if it is flagged {@code occupiedByUs}, has {@code oursGpus > 0},
     * has positive {@code ownUtilPct}/{@code ownMemPct}, has any slot marked {@code ours}
     * or carrying task refs, or matches an active/queued job in {@code gp.items}.
     */
    public static List<HomePulseModel.GpuServer> filterOccupiedGpuServers(HomePulseModel.GpuSummary gp) {
        if (gp == null || gp.servers.isEmpty()) {
            return Collections.emptyList();
        }
        Set<String> activeJobServers = new HashSet<>();
        for (HomePulseModel.GpuJob job : gp.items) {
            if (job == null || job.serverName == null) continue;
            if (!isActiveGpuJobState(job.state)) continue;
            String key = job.serverName.trim().toLowerCase(Locale.ROOT);
            if (!key.isEmpty()) activeJobServers.add(key);
        }
        List<HomePulseModel.GpuServer> out = new ArrayList<>();
        for (HomePulseModel.GpuServer srv : gp.servers) {
            if (srv == null) continue;
            if (isServerOccupiedByCurrentTasks(srv, activeJobServers)) {
                out.add(srv);
            }
        }
        return out;
    }

    private static boolean isActiveGpuJobState(String state) {
        if (state == null) return false;
        String s = state.trim().toLowerCase(Locale.ROOT);
        return "running".equals(s)
                || "queued".equals(s)
                || "pending".equals(s)
                || "starting".equals(s)
                || "active".equals(s);
    }

    /** Returns {@code true} only for actively executing GPU job states (excludes queued/failed/finished). */
    public static boolean isRunningGpuJobState(String state) {
        if (state == null) return false;
        String s = state.trim().toLowerCase(Locale.ROOT);
        return "running".equals(s)
                || "starting".equals(s)
                || "active".equals(s)
                || "in_progress".equals(s);
    }

    /** Filters GPU jobs down to only currently running jobs. */
    public static List<HomePulseModel.GpuJob> filterRunningGpuJobs(HomePulseModel.GpuSummary gp) {
        if (gp == null || gp.items.isEmpty()) {
            return Collections.emptyList();
        }
        List<HomePulseModel.GpuJob> out = new ArrayList<>();
        for (HomePulseModel.GpuJob job : gp.items) {
            if (job != null && isRunningGpuJobState(job.state)) {
                out.add(job);
            }
        }
        return out;
    }

    /** Returns {@code true} only for actively running agent states (excludes failed/idle/waiting/finished). */
    public static boolean isRunningAgentState(String state) {
        if (state == null) return false;
        String s = state.trim().toLowerCase(Locale.ROOT);
        return "running".equals(s)
                || "working".equals(s)
                || "starting".equals(s)
                || "active".equals(s)
                || "in_progress".equals(s);
    }

    /** Filters agent items down to only currently running agents. */
    public static List<HomePulseModel.AgentItem> filterRunningAgents(HomePulseModel.AgentsSummary ag) {
        if (ag == null || ag.items.isEmpty()) {
            return Collections.emptyList();
        }
        List<HomePulseModel.AgentItem> out = new ArrayList<>();
        for (HomePulseModel.AgentItem item : ag.items) {
            if (item != null && isRunningAgentState(item.state)) {
                out.add(item);
            }
        }
        return out;
    }

    /** Filters token-series sessions down to only currently running agent sessions. */
    public static List<HomePulseModel.TokenSessionSeries> filterRunningTokenSessions(
            HomePulseModel.TokenSeries ts) {
        if (ts == null || ts.sessions.isEmpty()) {
            return Collections.emptyList();
        }
        List<HomePulseModel.TokenSessionSeries> out = new ArrayList<>();
        for (HomePulseModel.TokenSessionSeries s : ts.sessions) {
            if (s != null && isRunningAgentState(s.state)) {
                out.add(s);
            }
        }
        return out;
    }

    /** Returns a filtered {@link HomePulseModel.TokenSeries} retaining only running agent sessions. */
    public static HomePulseModel.TokenSeries filterRunningTokenSeries(HomePulseModel.TokenSeries ts) {
        if (ts == null) return new HomePulseModel.TokenSeries(60, 5, new long[0], Collections.emptyList());
        List<HomePulseModel.TokenSessionSeries> running = filterRunningTokenSessions(ts);
        if (running.size() == ts.sessions.size()) return ts;
        int len = ts.buckets.length;
        for (HomePulseModel.TokenSessionSeries s : running) {
            if (s.buckets.length > len) len = s.buckets.length;
        }
        long[] sum = new long[len];
        for (HomePulseModel.TokenSessionSeries s : running) {
            for (int i = 0; i < s.buckets.length; i++) sum[i] += s.buckets[i];
        }
        return new HomePulseModel.TokenSeries(ts.windowMin, ts.bucketMin, sum, running);
    }

    /** Returns {@code true} for terminal error/failure states. */
    public static boolean isFailedState(String state) {
        if (state == null) return false;
        String s = state.trim().toLowerCase(Locale.ROOT);
        return "error".equals(s)
                || "errored".equals(s)
                || "failed".equals(s)
                || "timeout".equals(s)
                || "killed".equals(s)
                || "aborted".equals(s);
    }

    private static boolean isServerOccupiedByCurrentTasks(
            HomePulseModel.GpuServer srv,
            Set<String> activeJobServers) {
        if (srv.occupiedByUs || srv.oursGpus > 0 || srv.ownUtilPct > 0.0 || srv.ownMemPct > 0.0) {
            return true;
        }
        for (HomePulseModel.GpuSlot slot : srv.slots) {
            if (slot != null && (slot.ours || !slot.tasks.isEmpty())) {
                return true;
            }
        }
        String key = srv.name == null ? "" : srv.name.trim().toLowerCase(Locale.ROOT);
        return !key.isEmpty() && activeJobServers.contains(key);
    }

    /** Compact single-line KPI readout for the Agents monitor header (e.g. {@code "3 跑 · 26.8M"}). */
    public static String agentsKpi(
            HomePulseModel.AgentsSummary ag,
            HomePulseModel.TokenSeries ts,
            boolean zh) {
        StringBuilder sb = new StringBuilder();
        if (ag != null) {
            if (ag.running > 0) {
                sb.append(ag.running).append(zh ? " 跑" : " run");
            }
            if (ag.waiting > 0) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(ag.waiting).append(zh ? " 待" : " wait");
            }
            if (ag.stalled > 0) {
                if (sb.length() > 0) sb.append(" · ");
                sb.append(ag.stalled).append(zh ? " 滞" : " stall");
            }
        }
        long totalTokens = ts == null ? 0L : ts.totalInWindow();
        if (totalTokens > 0L) {
            if (sb.length() > 0) sb.append(" · ");
            sb.append(HomePulseModel.fmtTokens(totalTokens));
        }
        if (sb.length() == 0) {
            return zh ? "0 运行中" : "0 running";
        }
        return sb.toString();
    }

    /** Compact single-line KPI readout for the GPU monitor header (e.g. {@code "跑 6 · 空 99/256"}). */
    public static String gpuKpi(HomePulseModel.GpuSummary gp, boolean zh) {
        if (gp == null) return "";
        StringBuilder sb = new StringBuilder();
        sb.append(zh ? "跑 " : "Run ").append(gp.running);
        if (gp.queued > 0) {
            sb.append(zh ? " · 排 " : " · Q ").append(gp.queued);
        }
        if (gp.freeGpus != null && gp.totalGpus != null && gp.totalGpus > 0) {
            sb.append(zh ? " · 空 " : " · Free ").append(gp.freeGpus).append('/').append(gp.totalGpus);
        }
        return sb.toString();
    }

    /** Compact single-line KPI readout for the Devices monitor header (e.g. {@code "4/39 在线"}). */
    public static String devicesKpi(HomePulseModel.DevicesSummary dev, boolean zh) {
        if (dev == null) return "";
        StringBuilder sb = new StringBuilder();
        sb.append(dev.online).append('/').append(dev.total).append(zh ? " 在线" : " online");
        if (dev.offline > 0) {
            sb.append(" · ").append(dev.offline).append(zh ? " 离" : " off");
        } else if (dev.stale > 0) {
            sb.append(" · ").append(dev.stale).append(zh ? " 滞" : " stale");
        }
        return sb.toString();
    }
}
