/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.Intent;
import android.view.View;
import android.widget.RemoteViews;
import android.widget.RemoteViewsService;

import androidx.core.content.ContextCompat;

import com.masteryip.arkstudio.model.BoardWidgetModel;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.ui.Ui;

import java.util.List;
import java.util.Locale;

/**
 * {@link RemoteViewsService} supplying vertically scrollable lists inside the Home Screen Board
 * AppWidget so users can scroll through all GPU servers, active Agent sessions, segmented
 * swimlanes, online devices, and pending Action Queue items directly from the launcher.
 */
public class BoardWidgetListService extends RemoteViewsService {
    public static final String EXTRA_LIST_KIND = "list_kind";
    public static final String KIND_GPU_SERVERS = "gpu_servers";
    public static final String KIND_GPU_BARS = "gpu_bars";
    public static final String KIND_AGENTS = "agents";
    public static final String KIND_SWIMLANES = "swimlanes";
    public static final String KIND_DEVICES = "devices";
    public static final String KIND_ACTIONS = "actions";

    @Override
    public RemoteViewsFactory onGetViewFactory(Intent intent) {
        String kind = intent == null ? "" : intent.getStringExtra(EXTRA_LIST_KIND);
        return new WidgetListFactory(getApplicationContext(), kind == null ? KIND_GPU_SERVERS : kind);
    }

    private static final class WidgetListFactory implements RemoteViewsFactory {
        private final Context appCtx;
        private final String kind;
        private BoardWidgetModel.Snapshot snap;

        WidgetListFactory(Context appCtx, String kind) {
            this.appCtx = appCtx;
            this.kind = kind;
        }

        @Override
        public void onCreate() {
            reload();
        }

        @Override
        public void onDataSetChanged() {
            reload();
        }

        private void reload() {
            BoardWidgetModel.Snapshot loaded = BoardWidgetProvider.loadCachedSnapshot(appCtx);
            this.snap = loaded != null ? loaded : BoardWidgetModel.Snapshot.signedOut();
        }

        @Override
        public void onDestroy() {
            this.snap = null;
        }

        @Override
        public int getCount() {
            if (snap == null || !snap.signedIn) return 0;
            switch (kind) {
                case KIND_GPU_SERVERS:
                    return snap.gpuServers.size();
                case KIND_GPU_BARS:
                    return BoardWidgetModel.occupiedGpuServers(snap.gpuServers).size();
                case KIND_AGENTS:
                    return snap.topAgents.size();
                case KIND_SWIMLANES:
                    return Math.max(snap.topAgents.size(), snap.tokenTotal1h > 0 ? 1 : 0);
                case KIND_DEVICES:
                    return snap.topDevices.size();
                case KIND_ACTIONS:
                    return snap.topActions.size();
                default:
                    return 0;
            }
        }

        @Override
        public RemoteViews getViewAt(int position) {
            Context c = AppLanguage.localizedContext(appCtx);
            if (snap == null || !snap.signedIn || position < 0) return getLoadingView();
            switch (kind) {
                case KIND_GPU_SERVERS:
                    return bindGpuServerItem(c, position);
                case KIND_GPU_BARS:
                    return bindGpuBarItem(c, position);
                case KIND_AGENTS:
                    return bindAgentItem(c, position);
                case KIND_SWIMLANES:
                    return bindSwimlaneItem(c, position);
                case KIND_DEVICES:
                    return bindDeviceItem(c, position);
                case KIND_ACTIONS:
                    return bindActionItem(c, position);
                default:
                    return getLoadingView();
            }
        }

        private RemoteViews bindGpuServerItem(Context c, int position) {
            RemoteViews rv = new RemoteViews(appCtx.getPackageName(), R.layout.widget_item_gpu_server);
            List<BoardWidgetModel.GpuServerRow> list = snap.gpuServers;
            if (position >= list.size()) return rv;
            BoardWidgetModel.GpuServerRow srv = list.get(position);
            rv.setTextViewText(R.id.widget_srv_name, srv.name);

            String freeText = srv.freeGpus > 0
                    ? c.getString(R.string.widget_gpu_free_ratio, srv.freeGpus, Math.max(srv.totalGpus, srv.freeGpus))
                    : c.getString(R.string.widget_gpu_server_full);
            rv.setTextViewText(R.id.widget_srv_free, freeText);
            rv.setTextColor(R.id.widget_srv_free, ContextCompat.getColor(c,
                    srv.freeGpus > 0 ? R.color.widget_ok_fg : R.color.widget_warn_fg));
            rv.setTextViewText(R.id.widget_srv_util,
                    String.format(Locale.US, "U%d%% M%d%%", srv.utilPct, srv.memPct));

            int[] row1Boxes = {R.id.widget_sg0, R.id.widget_sg1, R.id.widget_sg2, R.id.widget_sg3};
            int[] row1Lbls = {R.id.widget_sg0_lbl, R.id.widget_sg1_lbl, R.id.widget_sg2_lbl, R.id.widget_sg3_lbl};
            int[] row1Pcts = {R.id.widget_sg0_pct, R.id.widget_sg1_pct, R.id.widget_sg2_pct, R.id.widget_sg3_pct};
            bindSlotQuad(c, rv, srv.slots, 0, row1Boxes, row1Lbls, row1Pcts);

            if (srv.slots.size() > 4) {
                rv.setViewVisibility(R.id.widget_srv_row2, View.VISIBLE);
                int[] row2Boxes = {R.id.widget_sg4, R.id.widget_sg5, R.id.widget_sg6, R.id.widget_sg7};
                int[] row2Lbls = {R.id.widget_sg4_lbl, R.id.widget_sg5_lbl, R.id.widget_sg6_lbl, R.id.widget_sg7_lbl};
                int[] row2Pcts = {R.id.widget_sg4_pct, R.id.widget_sg5_pct, R.id.widget_sg6_pct, R.id.widget_sg7_pct};
                bindSlotQuad(c, rv, srv.slots, 4, row2Boxes, row2Lbls, row2Pcts);
            } else {
                rv.setViewVisibility(R.id.widget_srv_row2, View.GONE);
            }

            rv.setOnClickFillInIntent(R.id.widget_item_root, fillInTabIntent(ShellActivity.SIMPLE_TAB_ME));
            return rv;
        }

        private RemoteViews bindGpuBarItem(Context c, int position) {
            RemoteViews rv = new RemoteViews(appCtx.getPackageName(), R.layout.widget_item_gpu_bar);
            List<BoardWidgetModel.GpuServerRow> list = BoardWidgetModel.occupiedGpuServers(snap.gpuServers);
            if (position >= list.size()) return rv;
            BoardWidgetModel.GpuServerRow srv = list.get(position);
            rv.setTextViewText(R.id.widget_gbar_name, srv.name);
            rv.setTextViewText(R.id.widget_gbar_stat,
                    String.format(Locale.US, "U %d%% · M %d%%", srv.utilPct, srv.memPct));
            rv.setImageViewBitmap(R.id.widget_gbar_util_img,
                    BoardWidgetRenderer.renderOwnedProgressBar(c, srv.utilPct, srv.ownUtilPct, Ui.ok(c), 120, 5));
            rv.setImageViewBitmap(R.id.widget_gbar_mem_img,
                    BoardWidgetRenderer.renderOwnedProgressBar(c, srv.memPct, srv.ownMemPct, Ui.warn(c), 120, 5));
            rv.setOnClickFillInIntent(R.id.widget_item_root, fillInTabIntent(ShellActivity.SIMPLE_TAB_ME));
            return rv;
        }

        private void bindSlotQuad(
                Context c, RemoteViews rv, List<BoardWidgetModel.GpuSlotRow> slots, int offset,
                int[] boxIds, int[] lblIds, int[] pctIds) {
            for (int i = 0; i < 4; i++) {
                int idx = offset + i;
                if (idx < slots.size()) {
                    BoardWidgetModel.GpuSlotRow s = slots.get(idx);
                    rv.setViewVisibility(boxIds[i], View.VISIBLE);
                    rv.setTextViewText(lblIds[i], "G" + s.index);
                    int bg = s.ours ? R.drawable.widget_gslot_ours
                            : s.free ? R.drawable.widget_gslot_free
                            : R.drawable.widget_gslot_other;
                    int fg = ContextCompat.getColor(c, s.ours ? R.color.widget_gslot_ours_fg
                            : s.free ? R.color.widget_gslot_free_fg
                            : R.color.widget_gslot_other_fg);
                    rv.setInt(boxIds[i], "setBackgroundResource", bg);
                    rv.setTextColor(pctIds[i], fg);
                    rv.setTextViewText(pctIds[i],
                            s.free ? c.getString(R.string.widget_gpu_free_word) : (s.utilPct + "%"));
                } else if (offset == 0 && slots.isEmpty()) {
                    rv.setViewVisibility(boxIds[i], View.VISIBLE);
                    rv.setTextViewText(lblIds[i], "G" + idx);
                    rv.setInt(boxIds[i], "setBackgroundResource", R.drawable.widget_gslot_idle);
                    rv.setTextColor(pctIds[i], ContextCompat.getColor(c, R.color.widget_ink_muted));
                    rv.setTextViewText(pctIds[i], "—");
                } else {
                    rv.setViewVisibility(boxIds[i], View.INVISIBLE);
                }
            }
        }

        private RemoteViews bindAgentItem(Context c, int position) {
            RemoteViews rv = new RemoteViews(appCtx.getPackageName(), R.layout.widget_item_agent_row);
            List<BoardWidgetModel.AgentRow> list = snap.topAgents;
            if (position >= list.size()) return rv;
            BoardWidgetModel.AgentRow a = list.get(position);
            rv.setImageViewResource(R.id.widget_row_dot, BoardWidgetProvider.agentDotRes(a.state));
            rv.setTextViewText(R.id.widget_row_name, a.title.isEmpty() ? a.id : a.title);
            String tag = BoardWidgetModel.shortProviderTag(a.provider);
            rv.setViewVisibility(R.id.widget_row_tag, tag.isEmpty() ? View.GONE : View.VISIBLE);
            rv.setTextViewText(R.id.widget_row_tag, tag);
            rv.setTextViewText(R.id.widget_row_tok,
                    a.tokens > 0 ? HomePulseModel.fmtTokens(a.tokens) : a.state);
            rv.setOnClickFillInIntent(R.id.widget_item_root, fillInTabIntent(ShellActivity.SIMPLE_TAB_SESSIONS));
            return rv;
        }

        private RemoteViews bindSwimlaneItem(Context c, int position) {
            RemoteViews rv = new RemoteViews(appCtx.getPackageName(), R.layout.widget_item_swimlane_row);
            boolean dark = BoardWidgetRenderer.isDarkMode(appCtx);
            List<BoardWidgetModel.AgentRow> list = snap.topAgents;
            if (position < list.size()) {
                BoardWidgetModel.AgentRow a = list.get(position);
                rv.setImageViewResource(R.id.widget_row_dot, BoardWidgetProvider.agentDotRes(a.state));
                rv.setTextViewText(R.id.widget_row_name, a.title.isEmpty() ? a.id : a.title);
                rv.setTextViewText(R.id.widget_row_tok,
                        a.tokens > 0 ? HomePulseModel.fmtTokens(a.tokens) : "—");
                long[] buckets = a.buckets.length > 0 ? a.buckets
                        : (position == 0 ? snap.tokenBuckets : new long[0]);
                rv.setImageViewBitmap(R.id.widget_row_swim,
                        BoardWidgetRenderer.renderSwimlane(
                                appCtx, buckets, BoardWidgetRenderer.swimlaneColor(dark, position), 146, 7));
            } else {
                rv.setImageViewResource(R.id.widget_row_dot, R.drawable.widget_dot_idle);
                rv.setTextViewText(R.id.widget_row_name, c.getString(R.string.widget_total_pulse));
                rv.setTextViewText(R.id.widget_row_tok,
                        snap.tokenTotal1h > 0 ? HomePulseModel.fmtTokens(snap.tokenTotal1h) : "0");
                rv.setImageViewBitmap(R.id.widget_row_swim,
                        BoardWidgetRenderer.renderSwimlane(
                                appCtx, snap.tokenBuckets, BoardWidgetRenderer.swimlaneColor(dark, 0), 146, 7));
            }
            rv.setOnClickFillInIntent(R.id.widget_item_root, fillInTabIntent(ShellActivity.SIMPLE_TAB_SESSIONS));
            return rv;
        }

        private RemoteViews bindDeviceItem(Context c, int position) {
            RemoteViews rv = new RemoteViews(appCtx.getPackageName(), R.layout.widget_item_device_row);
            List<BoardWidgetModel.DeviceRow> list = snap.topDevices;
            if (position >= list.size()) return rv;
            BoardWidgetModel.DeviceRow d = list.get(position);
            rv.setImageViewResource(R.id.widget_row_dot,
                    "online".equalsIgnoreCase(d.state) ? R.drawable.widget_dot_ok : R.drawable.widget_dot_idle);
            rv.setTextViewText(R.id.widget_row_name, d.label);
            String meta = d.runningJobs > 0
                    ? c.getString(R.string.widget_dev_jobs, d.runningJobs)
                    : ("online".equalsIgnoreCase(d.state) ? c.getString(R.string.widget_dev_idle) : d.state);
            rv.setTextViewText(R.id.widget_row_meta, meta);
            rv.setOnClickFillInIntent(R.id.widget_item_root, fillInTabIntent(ShellActivity.SIMPLE_TAB_ME));
            return rv;
        }

        private RemoteViews bindActionItem(Context c, int position) {
            RemoteViews rv = new RemoteViews(appCtx.getPackageName(), R.layout.widget_item_action_row);
            List<BoardWidgetModel.ActionRow> list = snap.topActions;
            if (position >= list.size()) return rv;
            BoardWidgetModel.ActionRow a = list.get(position);
            rv.setTextViewText(R.id.widget_act_pill, BoardWidgetProvider.actionKindLabel(c, a.kind));
            rv.setInt(R.id.widget_act_pill, "setBackgroundResource", BoardWidgetProvider.actionBadgeBg(a.kind));
            rv.setTextColor(R.id.widget_act_pill, ContextCompat.getColor(c, BoardWidgetProvider.actionBadgeColor(a.kind)));
            rv.setTextViewText(R.id.widget_act_title, a.title);
            rv.setTextViewText(R.id.widget_act_sub,
                    a.subtitle.isEmpty() ? BoardWidgetProvider.resolveScopeTitle(c, snap) : a.subtitle);
            rv.setViewVisibility(R.id.widget_act_unread, a.unread ? View.VISIBLE : View.GONE);
            rv.setTextViewText(R.id.widget_act_unread, c.getString(R.string.widget_unread_pill));

            // Deep-link fill-in intent routed via NotifyOpenActivity directly to unit / review group / session
            Intent fill = new Intent()
                    .putExtra(NotifyOpenActivity.EXTRA_PROJECT, a.projectId)
                    .putExtra(NotifyOpenActivity.EXTRA_PROJECT_NAME, a.projectName)
                    .putExtra(NotifyOpenActivity.EXTRA_TYPE, a.targetType)
                    .putExtra(NotifyOpenActivity.EXTRA_REF, a.uid)
                    .putExtra(NotifyOpenActivity.EXTRA_UNIT_TYPE, a.unitType)
                    .putExtra(NotifyOpenActivity.EXTRA_TITLE, a.title)
                    .putExtra(NotifyOpenActivity.EXTRA_SCROLL_TO_COMMENTS, "reply".equals(a.kind));
            rv.setOnClickFillInIntent(R.id.widget_item_root, fill);
            return rv;
        }

        private static Intent fillInTabIntent(int tab) {
            return new Intent().putExtra(ShellActivity.EXTRA_TAB, tab);
        }

        @Override
        public RemoteViews getLoadingView() {
            return null;
        }

        @Override
        public int getViewTypeCount() {
            return 1;
        }

        @Override
        public long getItemId(int position) {
            return position;
        }

        @Override
        public boolean hasStableIds() {
            return true;
        }
    }
}
