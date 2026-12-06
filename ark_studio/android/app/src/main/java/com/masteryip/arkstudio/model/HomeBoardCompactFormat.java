package com.masteryip.arkstudio.model;

/**
 * Pure-Java compact telemetry formatting & grid-column helpers shared by the embedded
 * "Me > Board" card ({@code HomeCommandStrip} + {@code HomeMonitorDeck}, T-0362).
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

    /** Compact single-line KPI readout for the Agents monitor header (e.g. {@code "3 跑 · 26.8M"}). */
    public static String agentsKpi(
            HomePulseModel.AgentsSummary ag,
            HomePulseModel.TokenSeries ts,
            boolean zh) {
        StringBuilder sb = new StringBuilder();
        if (ag != null) {
            if (ag.errored > 0) {
                sb.append(ag.errored).append(zh ? " 错" : " err");
            }
            if (ag.running > 0) {
                if (sb.length() > 0) sb.append(" · ");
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
