package com.masteryip.arkstudio;

import android.app.PendingIntent;
import android.appwidget.AppWidgetManager;
import android.appwidget.AppWidgetProvider;
import android.content.ComponentName;
import android.content.Context;
import android.content.Intent;
import android.content.SharedPreferences;
import android.net.Uri;
import android.os.Build;
import android.os.Bundle;
import android.view.View;
import android.widget.RemoteViews;

import androidx.core.content.ContextCompat;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.BoardWidgetModel;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.platform.Accounts;
import com.masteryip.arkstudio.platform.LauncherBadges;
import com.masteryip.arkstudio.ui.Fmt;

import org.json.JSONObject;

import java.util.List;
import java.util.Locale;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Responsive Android home-screen Board Widget ("桌面看板小控件", R3 design):
 * <ul>
 *   <li>Adapts across {@code 4×1 / 1×4 / 2×2 / 4×2 / 4×4+} with Light ARK Porcelain and
 *       60%-desaturated lowered-luminance Dark V8 sapphire-obsidian glass ({@code D-0145}).</li>
 *   <li>Supports per-widget {@code V1 遥测 ⇄ V5 极密 ⇄ V7 行动} 3-page carousel switching and
 *       sub-module 3-state Tap-to-Cycle ({@code <10ms} instant redraw from cached snapshot).</li>
 *   <li>Provides one-tap portrait QR scan ({@link MainActivity#ACTION_SCAN_QR}) and refresh.</li>
 * </ul>
 */
public class BoardWidgetProvider extends AppWidgetProvider {
    public static final String ACTION_REFRESH = "com.masteryip.arkstudio.action.WIDGET_BOARD_REFRESH";
    public static final String ACTION_SET_PAGE = "com.masteryip.arkstudio.action.WIDGET_BOARD_SET_PAGE";
    public static final String ACTION_NEXT_PAGE = "com.masteryip.arkstudio.action.WIDGET_BOARD_NEXT_PAGE";
    public static final String ACTION_CYCLE_LEFT = "com.masteryip.arkstudio.action.WIDGET_BOARD_CYCLE_LEFT";
    public static final String ACTION_CYCLE_RIGHT = "com.masteryip.arkstudio.action.WIDGET_BOARD_CYCLE_RIGHT";

    private static final String EXTRA_PAGE = "page";
    private static final String EXTRA_PAGE_COUNT = "page_count";
    private static final String PREFS = "ark_board_widget";
    private static final String KEY_SNAPSHOT = "snapshot_json";
    private static final int[] LIST_VIEW_IDS = {
            R.id.widget_gpu_list,
            R.id.widget_sess_list,
            R.id.widget_swim_list,
            R.id.widget_dev_list,
            R.id.widget_act_list
    };
    private static final ExecutorService POOL = Executors.newSingleThreadExecutor(r -> {
        Thread t = new Thread(r, "ark-board-widget");
        t.setDaemon(true);
        return t;
    });

    @Override
    public void onUpdate(Context context, AppWidgetManager mgr, int[] appWidgetIds) {
        if (context == null || mgr == null || appWidgetIds == null || appWidgetIds.length == 0) return;
        renderCached(context, mgr, appWidgetIds);
        refreshAsync(context, mgr, appWidgetIds, goAsync());
    }

    @Override
    public void onAppWidgetOptionsChanged(Context context, AppWidgetManager mgr, int appWidgetId, Bundle newOptions) {
        super.onAppWidgetOptionsChanged(context, mgr, appWidgetId, newOptions);
        if (context == null || mgr == null) return;
        BoardWidgetModel.Snapshot snap = loadCached(context);
        if (snap == null) snap = fallbackSnapshot(context);
        mgr.updateAppWidget(appWidgetId, buildViews(context, appWidgetId, snap, newOptions));
        notifyAllLists(mgr, new int[]{appWidgetId});
    }

    @Override
    public void onDeleted(Context context, int[] appWidgetIds) {
        super.onDeleted(context, appWidgetIds);
        if (context == null || appWidgetIds == null) return;
        SharedPreferences.Editor ed = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit();
        for (int id : appWidgetIds) {
            ed.remove("page_" + id).remove("left_" + id).remove("right_" + id);
        }
        ed.apply();
    }

    @Override
    public void onReceive(Context context, Intent intent) {
        super.onReceive(context, intent);
        if (context == null || intent == null) return;
        String action = intent.getAction();
        if (action == null) return;

        AppWidgetManager mgr = AppWidgetManager.getInstance(context);
        if (ACTION_REFRESH.equals(action)) {
            int[] ids = activeWidgetIds(context, mgr);
            if (ids.length == 0) return;
            refreshAsync(context, mgr, ids, goAsync());
            return;
        }

        int widgetId = intent.getIntExtra(AppWidgetManager.EXTRA_APPWIDGET_ID,
                AppWidgetManager.INVALID_APPWIDGET_ID);
        if (widgetId == AppWidgetManager.INVALID_APPWIDGET_ID) return;

        SharedPreferences p = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        if (ACTION_SET_PAGE.equals(action)) {
            int target = BoardWidgetModel.clampMode(
                    intent.getIntExtra(EXTRA_PAGE, 0), BoardWidgetModel.PAGE_COUNT);
            p.edit().putInt("page_" + widgetId, target).apply();
        } else if (ACTION_NEXT_PAGE.equals(action)) {
            int count = Math.max(2, intent.getIntExtra(EXTRA_PAGE_COUNT, BoardWidgetModel.PAGE_COUNT));
            int cur = p.getInt("page_" + widgetId, 0);
            p.edit().putInt("page_" + widgetId, BoardWidgetModel.nextMode(cur, count)).apply();
        } else if (ACTION_CYCLE_LEFT.equals(action)) {
            int cur = p.getInt("left_" + widgetId, 0);
            p.edit().putInt("left_" + widgetId,
                    BoardWidgetModel.nextMode(cur, BoardWidgetModel.LEFT_MODE_COUNT)).apply();
        } else if (ACTION_CYCLE_RIGHT.equals(action)) {
            int cur = p.getInt("right_" + widgetId, 0);
            p.edit().putInt("right_" + widgetId,
                    BoardWidgetModel.nextMode(cur, BoardWidgetModel.RIGHT_MODE_COUNT)).apply();
        } else {
            return;
        }

        BoardWidgetModel.Snapshot snap = loadCached(context);
        if (snap == null) snap = fallbackSnapshot(context);
        mgr.updateAppWidget(widgetId, buildViews(context, widgetId, snap, mgr.getAppWidgetOptions(widgetId)));
        notifyAllLists(mgr, new int[]{widgetId});
    }

    /** Pushes a live {@link HomePulseModel} from in-app views directly to all placed widgets (0 network). */
    public static void pushPulse(Context context, HomePulseModel pulse, String scopeLabel) {
        if (context == null || pulse == null) return;
        Context app = context.getApplicationContext();
        AppWidgetManager mgr = AppWidgetManager.getInstance(app);
        int[] ids = activeWidgetIds(app, mgr);
        BoardWidgetModel.Snapshot prev = loadCached(app);
        BoardWidgetModel.Snapshot snap = BoardWidgetModel.Snapshot.fromPulse(
                pulse, null, scopeLabel, System.currentTimeMillis());
        if (snap.topActions.isEmpty() && prev != null && !prev.topActions.isEmpty()) {
            snap = snap.withTopActions(prev.topActions);
        }
        int storeUnread = BadgeStore.get().launcherUnreadCount();
        if (storeUnread > snap.needsUnread) {
            snap = snap.withNeedsUnread(storeUnread);
        }
        saveCached(app, snap);
        if (ids.length == 0) return;
        for (int id : ids) {
            mgr.updateAppWidget(id, buildViews(app, id, snap, mgr.getAppWidgetOptions(id)));
        }
        notifyAllLists(mgr, ids);
    }

    /** Triggers a background refresh if at least one widget is placed on the home screen. */
    public static void requestRefresh(Context context) {
        if (context == null) return;
        Context app = context.getApplicationContext();
        AppWidgetManager mgr = AppWidgetManager.getInstance(app);
        int[] ids = activeWidgetIds(app, mgr);
        if (ids.length == 0) return;
        refreshAsync(app, mgr, ids, null);
    }

    /**
     * Immediately updates the unread badge count on all placed widgets from live in-app
     * {@link BadgeStore} updates without waiting for a network round-trip.
     */
    public static void syncUnread(Context context, int unreadCount) {
        if (context == null) return;
        Context app = context.getApplicationContext();
        AppWidgetManager mgr = AppWidgetManager.getInstance(app);
        int[] ids = activeWidgetIds(app, mgr);
        if (ids.length == 0) return;
        BoardWidgetModel.Snapshot cached = loadCached(app);
        if (cached == null || !cached.signedIn) return;
        int safe = Math.max(0, unreadCount);
        if (cached.needsUnread == safe) return;
        BoardWidgetModel.Snapshot updated = cached.withNeedsUnread(safe);
        saveCached(app, updated);
        for (int id : ids) {
            mgr.updateAppWidget(id, buildViews(app, id, updated, mgr.getAppWidgetOptions(id)));
        }
    }

    private static int[] activeWidgetIds(Context context, AppWidgetManager mgr) {
        if (context == null || mgr == null) return new int[0];
        try {
            int[] ids = mgr.getAppWidgetIds(new ComponentName(context, BoardWidgetProvider.class));
            return ids == null ? new int[0] : ids;
        } catch (Throwable ignored) {
            return new int[0];
        }
    }

    private static void renderCached(Context context, AppWidgetManager mgr, int[] ids) {
        BoardWidgetModel.Snapshot snap = loadCached(context);
        if (snap == null) snap = fallbackSnapshot(context);
        for (int id : ids) {
            mgr.updateAppWidget(id, buildViews(context, id, snap, mgr.getAppWidgetOptions(id)));
        }
        notifyAllLists(mgr, ids);
    }

    private static void notifyAllLists(AppWidgetManager mgr, int[] ids) {
        if (mgr == null || ids == null || ids.length == 0) return;
        for (int listId : LIST_VIEW_IDS) {
            try {
                mgr.notifyAppWidgetViewDataChanged(ids, listId);
            } catch (Throwable ignored) {}
        }
    }

    private static void refreshAsync(
            Context context, AppWidgetManager mgr, int[] ids, PendingResult pendingResult) {
        final Context app = context.getApplicationContext();
        POOL.execute(() -> {
            try {
                BoardWidgetModel.Snapshot snap = fetchLiveSnapshot(app);
                saveCached(app, snap);
                for (int id : ids) {
                    mgr.updateAppWidget(id, buildViews(app, id, snap, mgr.getAppWidgetOptions(id)));
                }
                notifyAllLists(mgr, ids);
                if (snap.signedIn) {
                    LauncherBadges.syncFromPoll(app, snap.needsUnread);
                }
            } catch (Throwable ignored) {
                // Keep cached snapshot visible when offline or unreachable.
            } finally {
                if (pendingResult != null) {
                    try { pendingResult.finish(); } catch (Throwable ignored) {}
                }
            }
        });
    }

    private static BoardWidgetModel.Snapshot fetchLiveSnapshot(Context app) {
        AccountSession session = Accounts.active(app);
        if (session == null) return BoardWidgetModel.Snapshot.signedOut();
        boolean allProjects = UiModeStore.isBoardAllProjects(app, session);
        Context lc = AppLanguage.localizedContext(app);
        String scopeLabel = allProjects
                ? lc.getString(R.string.picker_all_projects)
                : (session.projectName.isEmpty() ? lc.getString(R.string.simple_me_simple_board) : "#" + session.projectName);
        ArkClient client = Accounts.client(session).copyWithTimeouts(5000, 10000);
        JSONObject board = null;
        JSONObject overview = null;
        JSONObject needsNew = null;
        HomePulseModel pulse = null;
        try { board = client.getFresh("/api/me/board"); } catch (Throwable ignored) {}
        try { overview = client.getFresh("/api/project/overview"); } catch (Throwable ignored) {}
        try { needsNew = client.getFresh("/api/needs/new"); } catch (Throwable ignored) {}
        if (board != null) {
            if (needsNew != null) {
                SimpleFeedCache.applyNeedsNewForProject(board, session.projectId, needsNew);
            }
            SimpleFeedCache.applyOptimisticReadOverlay(board);
        }

        if (allProjects && board != null) {
            pulse = HomePulseModel.aggregateAll(board, overview, session.projectId);
        }
        if (pulse == null && overview != null) {
            JSONObject rp = overview.optJSONObject("runtime_pulse");
            if (rp != null) {
                pulse = HomePulseModel.parse(rp);
                if (pulse != null && board != null) {
                    pulse = HomePulseModel.reconcileWithBoardProject(pulse, board, session.projectId);
                }
            }
        }
        if (pulse == null && board != null) {
            pulse = HomePulseModel.aggregateAll(board, null, session.projectId);
        }
        if (pulse == null) {
            BoardWidgetModel.Snapshot cached = loadCached(app);
            if (cached != null && cached.signedIn) return cached;
        }
        return BoardWidgetModel.Snapshot.fromPulse(pulse, board, scopeLabel, System.currentTimeMillis());
    }

    private static BoardWidgetModel.Snapshot fallbackSnapshot(Context c) {
        AccountSession s = Accounts.active(c);
        if (s == null) return BoardWidgetModel.Snapshot.signedOut();
        Context lc = AppLanguage.localizedContext(c);
        String scope = UiModeStore.isBoardAllProjects(c, s)
                ? lc.getString(R.string.picker_all_projects)
                : (s.projectName.isEmpty() ? lc.getString(R.string.simple_me_simple_board) : "#" + s.projectName);
        return BoardWidgetModel.Snapshot.fromPulse(null, null, scope, 0L);
    }

    private static RemoteViews buildViews(
            Context rawCtx, int widgetId, BoardWidgetModel.Snapshot snap, Bundle opts) {
        Context c = AppLanguage.localizedContext(rawCtx);
        int minW = opts == null ? 0 : opts.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_WIDTH, 0);
        int minH = opts == null ? 0 : opts.getInt(AppWidgetManager.OPTION_APPWIDGET_MIN_HEIGHT, 0);
        int maxH = opts == null ? 0 : opts.getInt(AppWidgetManager.OPTION_APPWIDGET_MAX_HEIGHT, 0);
        BoardWidgetModel.LayoutMode mode = BoardWidgetModel.chooseLayout(minW, minH);
        int[] curveDims = BoardWidgetModel.computeCurveCanvasDp(minW, minH, maxH, mode);

        SharedPreferences p = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        int page = BoardWidgetModel.clampMode(p.getInt("page_" + widgetId, 0), BoardWidgetModel.PAGE_COUNT);
        int leftMode = BoardWidgetModel.clampMode(p.getInt("left_" + widgetId, 0), BoardWidgetModel.LEFT_MODE_COUNT);
        int rightMode = BoardWidgetModel.clampMode(p.getInt("right_" + widgetId, 0), BoardWidgetModel.RIGHT_MODE_COUNT);

        switch (mode) {
            case STRIP:
                return buildStrip(c, widgetId, snap, page % 2, minW);
            case COLUMN:
                return buildColumn(c, widgetId, snap);
            case COMPACT_2X2:
                return buildCompact2x2(c, widgetId, snap, page, leftMode, curveDims[0], curveDims[1]);
            case LARGE_FULL:
                return buildLarge4x4(c, widgetId, snap, leftMode, rightMode, curveDims[0], curveDims[1]);
            default:
                return buildMedium4x2(c, widgetId, snap, page, leftMode, rightMode, curveDims[0], curveDims[1]);
        }
    }

    // ------------------------------------------------------------------ 4x2 Medium (V1 ⇄ V5 ⇄ V7)

    private static RemoteViews buildMedium4x2(
            Context c, int widgetId, BoardWidgetModel.Snapshot snap,
            int page, int leftMode, int rightMode, int curveW, int curveH) {
        RemoteViews rv = new RemoteViews(c.getPackageName(), R.layout.widget_board_medium);
        bindCommonHeader(c, rv, widgetId, snap, true, page);
        bindUnreadBadge(c, rv, widgetId, snap);
        bindKpiStrip(c, rv, snap);

        rv.setViewVisibility(R.id.widget_page_v1,
                page == BoardWidgetModel.PAGE_V1_TELEMETRY ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_page_v5,
                page == BoardWidgetModel.PAGE_V5_DENSE ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_page_v7,
                page == BoardWidgetModel.PAGE_V7_ACTIONS ? View.VISIBLE : View.GONE);

        if (page == BoardWidgetModel.PAGE_V1_TELEMETRY) {
            bindLeftTelemetry(c, rv, widgetId, snap, leftMode, curveW, curveH);
            bindRightTelemetry(c, rv, widgetId, snap, rightMode);
            rv.setTextViewText(R.id.widget_footer, buildPrimaryFooter(c, snap));
        } else if (page == BoardWidgetModel.PAGE_V5_DENSE) {
            bindV5DenseRows(c, rv, widgetId, snap, leftMode);
            rv.setTextViewText(R.id.widget_footer, c.getString(R.string.widget_v5_hint));
        } else {
            bindActionQueueList(c, rv, widgetId, snap);
            rv.setTextViewText(R.id.widget_footer, buildCompactGpuFooter(c, snap));
        }

        bindCarouselDots(rv, page, 3);
        rv.setOnClickPendingIntent(R.id.widget_dots_wrap,
                widgetActionIntent(c, widgetId, ACTION_NEXT_PAGE, 3, 20));
        rv.setImageViewResource(R.id.widget_health_dot, healthDotRes(snap.health));
        rv.setTextViewText(R.id.widget_updated, shortClock(snap.updatedAtMs));
        rv.setOnClickPendingIntent(R.id.widget_root,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, widgetId * 32 + 1));
        return rv;
    }

    // ------------------------------------------------------------------ 4x4 Large Panoramic Fusion

    private static RemoteViews buildLarge4x4(
            Context c, int widgetId, BoardWidgetModel.Snapshot snap,
            int leftMode, int rightMode, int curveW, int curveH) {
        RemoteViews rv = new RemoteViews(c.getPackageName(), R.layout.widget_board_large);
        String scope = resolveScopeTitle(c, snap);
        rv.setTextViewText(R.id.widget_scope, scope);
        bindUnreadBadge(c, rv, widgetId, snap);
        rv.setTextViewText(R.id.widget_health_pill, healthPillText(c, snap));
        rv.setTextViewText(R.id.widget_updated, shortClock(snap.updatedAtMs));
        rv.setOnClickPendingIntent(R.id.widget_qr_btn, scanQrIntent(c, widgetId * 32 + 2));
        rv.setOnClickPendingIntent(R.id.widget_refresh, refreshIntent(c));

        bindKpiStrip(c, rv, snap);
        bindLeftTelemetry(c, rv, widgetId, snap, leftMode, curveW, curveH);
        bindRightTelemetry(c, rv, widgetId, snap, rightMode);
        bindActionQueueList(c, rv, widgetId, snap);

        int shown = snap.topActions.size();
        rv.setTextViewText(R.id.widget_queue_title,
                c.getString(R.string.widget_queue_header, shown, Math.max(shown, snap.needsTotal)));
        rv.setImageViewResource(R.id.widget_health_dot, healthDotRes(snap.health));
        rv.setTextViewText(R.id.widget_footer, buildPrimaryFooter(c, snap));
        rv.setOnClickPendingIntent(R.id.widget_root,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, widgetId * 32 + 1));
        return rv;
    }

    // ------------------------------------------------------------------ 2x2 Compact 3-Page Carousel

    private static RemoteViews buildCompact2x2(
            Context c, int widgetId, BoardWidgetModel.Snapshot snap,
            int page, int leftMode, int curveW, int curveH) {
        RemoteViews rv = new RemoteViews(c.getPackageName(), R.layout.widget_board_compact);
        String title = page == 0 ? resolveScopeTitle(c, snap)
                : page == 1 ? c.getString(R.string.widget_2x2_telemetry)
                : c.getString(R.string.widget_tab_actions);
        rv.setTextViewText(R.id.widget_scope, title);
        bindUnreadBadge(c, rv, widgetId, snap);
        bindCarouselDots(rv, page, 3);
        rv.setOnClickPendingIntent(R.id.widget_header,
                widgetActionIntent(c, widgetId, ACTION_NEXT_PAGE, 3, 21));
        rv.setOnClickPendingIntent(R.id.widget_refresh, refreshIntent(c));
        rv.setOnClickPendingIntent(R.id.widget_qr_btn, scanQrIntent(c, widgetId * 32 + 2));

        rv.setViewVisibility(R.id.widget_2x2_p0, page == 0 ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_2x2_p1, page == 1 ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_2x2_p2, page == 2 ? View.VISIBLE : View.GONE);

        if (page == 0) {
            bindKpiStrip(c, rv, snap);
            String tok = snap.tokenTotal1h > 0 ? HomePulseModel.fmtTokens(snap.tokenTotal1h) : shortClock(snap.updatedAtMs);
            rv.setTextViewText(R.id.widget_footer, c.getString(R.string.widget_2x2_foot_p0, tok));
        } else if (page == 1) {
            boolean showSwim = (leftMode % 2) == 1;
            rv.setTextViewText(R.id.widget_2x2_chart_title,
                    c.getString(showSwim ? R.string.widget_mod_swimlane : R.string.widget_mod_curve));
            rv.setTextViewText(R.id.widget_2x2_chart_val,
                    snap.tokenTotal1h > 0 ? HomePulseModel.fmtTokens(snap.tokenTotal1h) : "0");
            if (showSwim) {
                boolean dark = BoardWidgetRenderer.isDarkMode(c);
                rv.setImageViewBitmap(R.id.widget_2x2_chart_img,
                        BoardWidgetRenderer.renderSwimlane(c, snap.tokenBuckets,
                                BoardWidgetRenderer.swimlaneColor(dark, 0), curveW, 18));
            } else {
                rv.setImageViewBitmap(R.id.widget_2x2_chart_img,
                        BoardWidgetRenderer.renderAdaptiveCurve(c, snap, curveW, curveH, true, true));
            }
            rv.setOnClickPendingIntent(R.id.widget_2x2_chart_box,
                    widgetActionIntent(c, widgetId, ACTION_CYCLE_LEFT, 3, 22));
            bindGpuSlotsInto(c, rv, snap,
                    new int[]{R.id.widget_2x2_g0, R.id.widget_2x2_g1, R.id.widget_2x2_g2, R.id.widget_2x2_g3},
                    new int[]{R.id.widget_2x2_g0_pct, R.id.widget_2x2_g1_pct, R.id.widget_2x2_g2_pct, R.id.widget_2x2_g3_pct});
            rv.setTextViewText(R.id.widget_footer, c.getString(R.string.widget_2x2_foot_p1));
        } else {
            bindCompact2x2Actions(c, rv, snap);
            rv.setTextViewText(R.id.widget_footer, c.getString(R.string.widget_2x2_foot_p2));
        }

        rv.setImageViewResource(R.id.widget_health_dot, healthDotRes(snap.health));
        rv.setOnClickPendingIntent(R.id.widget_root,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, widgetId * 32 + 1));
        return rv;
    }

    // ------------------------------------------------------------------ 4x1 Strip (2-Page Toggle)

    private static RemoteViews buildStrip(
            Context c, int widgetId, BoardWidgetModel.Snapshot snap, int page, int minW) {
        RemoteViews rv = new RemoteViews(c.getPackageName(), R.layout.widget_board_strip);
        bindUnreadBadge(c, rv, widgetId, snap);
        rv.setViewVisibility(R.id.widget_strip_p0, page == 0 ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_strip_p1, page == 1 ? View.VISIBLE : View.GONE);

        rv.setTextViewText(R.id.widget_needs_val, snap.signedIn ? String.valueOf(snap.needsTotal) : "—");
        rv.setTextViewText(R.id.widget_agents_val, snap.signedIn
                ? (snap.agentsRunning > 0 ? snap.agentsRunning + c.getString(R.string.widget_run_suffix) : String.valueOf(snap.agentsTotal))
                : "—");
        rv.setTextViewText(R.id.widget_gpu_val, snap.signedIn ? snap.gpuValue : "—");
        rv.setTextViewText(R.id.widget_devices_val, snap.signedIn ? formatDevices(snap) : "—");

        boolean narrow = minW > 0 && minW < 210;
        rv.setViewVisibility(R.id.widget_tile_devices, narrow ? View.GONE : View.VISIBLE);
        if (minW > 0 && minW < 170) {
            rv.setViewVisibility(R.id.widget_tile_gpu, View.GONE);
        } else {
            rv.setViewVisibility(R.id.widget_tile_gpu, View.VISIBLE);
        }

        if (!snap.topActions.isEmpty()) {
            BoardWidgetModel.ActionRow first = snap.topActions.get(0);
            rv.setTextViewText(R.id.widget_strip_badge, actionKindLabel(c, first.kind));
            rv.setInt(R.id.widget_strip_badge, "setBackgroundResource", actionBadgeBg(first.kind));
            rv.setTextColor(R.id.widget_strip_badge, ContextCompat.getColor(c, actionBadgeColor(first.kind)));
            rv.setTextViewText(R.id.widget_strip_action_title,
                    (first.unread ? "[" + c.getString(R.string.widget_unread_pill) + "] " : "") + first.title);
            rv.setTextViewText(R.id.widget_strip_action_cnt, "1/" + Math.max(1, snap.needsTotal));
            rv.setOnClickPendingIntent(R.id.widget_strip_p1, actionDirectIntent(c, first, widgetId * 32 + 6));
        } else {
            rv.setTextViewText(R.id.widget_strip_badge, c.getString(R.string.widget_kpi_needs_short));
            rv.setTextViewText(R.id.widget_strip_action_title,
                    snap.signedIn ? c.getString(R.string.simple_me_board_empty) : c.getString(R.string.widget_tap_sign_in));
            rv.setTextViewText(R.id.widget_strip_action_cnt, "");
        }

        rv.setImageViewResource(R.id.widget_dot_0, page == 0 ? R.drawable.widget_carousel_dot_on : R.drawable.widget_carousel_dot_off);
        rv.setImageViewResource(R.id.widget_dot_1, page == 1 ? R.drawable.widget_carousel_dot_on : R.drawable.widget_carousel_dot_off);
        rv.setOnClickPendingIntent(R.id.widget_dots_wrap,
                widgetActionIntent(c, widgetId, ACTION_NEXT_PAGE, 2, 23));
        rv.setOnClickPendingIntent(R.id.widget_qr_btn, scanQrIntent(c, widgetId * 32 + 2));
        rv.setOnClickPendingIntent(R.id.widget_root,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, widgetId * 32 + 1));
        rv.setOnClickPendingIntent(R.id.widget_tile_needs,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_FEED : -1, widgetId * 32 + 3));
        rv.setOnClickPendingIntent(R.id.widget_tile_agents,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_SESSIONS : -1, widgetId * 32 + 4));
        return rv;
    }

    // ------------------------------------------------------------------ 1x4 Column + Sparkline

    private static RemoteViews buildColumn(Context c, int widgetId, BoardWidgetModel.Snapshot snap) {
        RemoteViews rv = new RemoteViews(c.getPackageName(), R.layout.widget_board_column);
        rv.setImageViewResource(R.id.widget_health_dot, healthDotRes(snap.health));
        bindUnreadBadge(c, rv, widgetId, snap);
        rv.setTextViewText(R.id.widget_needs_val, snap.signedIn ? String.valueOf(snap.needsTotal) : "—");
        rv.setTextViewText(R.id.widget_needs_sub, snap.needsUnread > 0
                ? c.getString(R.string.widget_kpi_needs_short) + "·" + snap.needsUnread + c.getString(R.string.widget_new_suffix)
                : c.getString(R.string.widget_kpi_needs_short));
        rv.setTextViewText(R.id.widget_agents_val, snap.signedIn
                ? (snap.agentsRunning > 0 ? String.valueOf(snap.agentsRunning) : String.valueOf(snap.agentsTotal))
                : "—");
        rv.setTextViewText(R.id.widget_gpu_val, snap.signedIn ? snap.gpuValue : "—");
        rv.setTextViewText(R.id.widget_devices_val, snap.signedIn ? formatDevices(snap) : "—");
        rv.setImageViewBitmap(R.id.widget_col_spark,
                BoardWidgetRenderer.renderAdaptiveCurve(c, snap, 72, 28, false, false));

        rv.setOnClickPendingIntent(R.id.widget_refresh, refreshIntent(c));
        rv.setOnClickPendingIntent(R.id.widget_qr_btn, scanQrIntent(c, widgetId * 32 + 2));
        rv.setOnClickPendingIntent(R.id.widget_root,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, widgetId * 32 + 1));
        rv.setOnClickPendingIntent(R.id.widget_tile_needs,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_FEED : -1, widgetId * 32 + 3));
        rv.setOnClickPendingIntent(R.id.widget_tile_agents,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_SESSIONS : -1, widgetId * 32 + 4));
        return rv;
    }

    // ------------------------------------------------------------------ Shared Binding Helpers

    private static void bindUnreadBadge(
            Context c, RemoteViews rv, int widgetId, BoardWidgetModel.Snapshot snap) {
        String label = snap.signedIn ? BoardWidgetModel.formatUnreadBadge(snap.needsUnread) : "";
        if (!label.isEmpty()) {
            rv.setViewVisibility(R.id.widget_unread_badge, View.VISIBLE);
            rv.setTextViewText(R.id.widget_unread_badge, label);
            rv.setOnClickPendingIntent(R.id.widget_unread_badge,
                    openAppIntent(c, ShellActivity.SIMPLE_TAB_FEED, widgetId * 32 + 5));
        } else {
            rv.setViewVisibility(R.id.widget_unread_badge, View.GONE);
        }
    }

    private static void bindCommonHeader(
            Context c, RemoteViews rv, int widgetId, BoardWidgetModel.Snapshot snap,
            boolean withTabs, int activePage) {
        rv.setTextViewText(R.id.widget_scope, resolveScopeTitle(c, snap));
        rv.setOnClickPendingIntent(R.id.widget_qr_btn, scanQrIntent(c, widgetId * 32 + 2));
        rv.setOnClickPendingIntent(R.id.widget_refresh, refreshIntent(c));
        if (!withTabs) return;

        int[] tabIds = {R.id.widget_tab_v1, R.id.widget_tab_v5, R.id.widget_tab_v7};
        int[] tabLabels = {R.string.widget_tab_v1, R.string.widget_tab_v5, R.string.widget_tab_v7};
        int onText = ContextCompat.getColor(c, R.color.widget_tab_on_text);
        int offText = ContextCompat.getColor(c, R.color.widget_tab_off_text);
        for (int i = 0; i < 3; i++) {
            boolean on = (i == activePage);
            rv.setTextViewText(tabIds[i], c.getString(tabLabels[i]));
            rv.setInt(tabIds[i], "setBackgroundResource",
                    on ? R.drawable.widget_seg_tab_on : android.R.color.transparent);
            rv.setTextColor(tabIds[i], on ? onText : offText);
            Intent in = new Intent(c, BoardWidgetProvider.class)
                    .setAction(ACTION_SET_PAGE)
                    .putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId)
                    .putExtra(EXTRA_PAGE, i);
            PendingIntent pi = PendingIntent.getBroadcast(c, widgetId * 32 + 10 + i, in,
                    PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
            rv.setOnClickPendingIntent(tabIds[i], pi);
        }
    }

    private static void bindKpiStrip(Context c, RemoteViews rv, BoardWidgetModel.Snapshot snap) {
        String needsVal = snap.signedIn ? String.valueOf(snap.needsTotal) : "—";
        String agentsVal = snap.signedIn
                ? (snap.agentsRunning > 0 ? String.valueOf(snap.agentsRunning) : String.valueOf(snap.agentsTotal))
                : "—";
        String gpuVal = snap.signedIn ? snap.gpuValue : "—";
        String devicesVal = snap.signedIn ? formatDevices(snap) : "—";

        rv.setTextViewText(R.id.widget_needs_val, needsVal);
        rv.setTextViewText(R.id.widget_agents_val, agentsVal);
        rv.setTextViewText(R.id.widget_gpu_val, gpuVal);
        rv.setTextViewText(R.id.widget_devices_val, devicesVal);

        String needsSub = snap.needsUnread > 0
                ? c.getString(R.string.widget_kpi_needs_short) + "·" + snap.needsUnread + c.getString(R.string.widget_new_suffix)
                : c.getString(R.string.widget_kpi_needs);
        String agentsSub = snap.agentsWaiting > 0
                ? c.getString(R.string.widget_kpi_agents_running_short) + "·" + snap.agentsWaiting + c.getString(R.string.widget_wait_suffix)
                : (snap.agentsRunning > 0 ? c.getString(R.string.widget_kpi_agents_running) : c.getString(R.string.widget_kpi_agents));
        rv.setTextViewText(R.id.widget_needs_sub, needsSub);
        rv.setTextViewText(R.id.widget_agents_sub, agentsSub);
        rv.setTextViewText(R.id.widget_gpu_sub, c.getString(R.string.widget_kpi_gpu_free));
        rv.setTextViewText(R.id.widget_devices_sub, c.getString(R.string.widget_kpi_devices_online));

        rv.setOnClickPendingIntent(R.id.widget_tile_needs,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_FEED : -1, 11));
        rv.setOnClickPendingIntent(R.id.widget_tile_agents,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_SESSIONS : -1, 12));
        rv.setOnClickPendingIntent(R.id.widget_tile_gpu,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, 13));
        rv.setOnClickPendingIntent(R.id.widget_tile_devices,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, 14));
    }

    private static void bindLeftTelemetry(
            Context c, RemoteViews rv, int widgetId, BoardWidgetModel.Snapshot snap,
            int leftMode, int curveW, int curveH) {
        PendingIntent cycleLeft = widgetActionIntent(c, widgetId, ACTION_CYCLE_LEFT, 3, 24);
        rv.setOnClickPendingIntent(R.id.widget_left_header, cycleLeft);
        rv.setOnClickPendingIntent(R.id.widget_left_curve_wrap, cycleLeft);
        bindModeDots(rv, leftMode, R.id.widget_l_dot0, R.id.widget_l_dot1, R.id.widget_l_dot2);

        rv.setViewVisibility(R.id.widget_left_curve_wrap,
                leftMode == BoardWidgetModel.LEFT_MODE_CURVE ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_left_swim_wrap,
                leftMode == BoardWidgetModel.LEFT_MODE_SWIMLANE ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_left_sess_wrap,
                leftMode == BoardWidgetModel.LEFT_MODE_SESSIONS ? View.VISIBLE : View.GONE);

        if (leftMode == BoardWidgetModel.LEFT_MODE_CURVE) {
            rv.setTextViewText(R.id.widget_left_title, c.getString(R.string.widget_mod_curve));
            String meta = snap.tokenTotal1h > 0
                    ? c.getString(R.string.widget_peak_total,
                    HomePulseModel.fmtTokens(snap.tokenPeakBucket),
                    HomePulseModel.fmtTokens(snap.tokenTotal1h))
                    : "0";
            rv.setTextViewText(R.id.widget_left_meta, meta);
            rv.setImageViewBitmap(R.id.widget_curve_img,
                    BoardWidgetRenderer.renderAdaptiveCurve(c, snap, curveW, curveH, true, true));
        } else if (leftMode == BoardWidgetModel.LEFT_MODE_SWIMLANE) {
            rv.setTextViewText(R.id.widget_left_title, c.getString(R.string.widget_mod_swimlane));
            rv.setTextViewText(R.id.widget_left_meta, c.getString(R.string.widget_swimlane_meta));
            bindScrollList(c, rv, widgetId, R.id.widget_swim_list, R.id.widget_swim_empty,
                    BoardWidgetListService.KIND_SWIMLANES,
                    snap.signedIn ? c.getString(R.string.widget_agents_idle) : c.getString(R.string.widget_tap_sign_in),
                    71);
        } else {
            rv.setTextViewText(R.id.widget_left_title, c.getString(R.string.widget_mod_sessions));
            rv.setTextViewText(R.id.widget_left_meta,
                    c.getString(R.string.widget_sessions_meta, snap.agentsRunning, snap.agentsWaiting));
            bindScrollList(c, rv, widgetId, R.id.widget_sess_list, R.id.widget_sess_empty,
                    BoardWidgetListService.KIND_AGENTS,
                    snap.signedIn ? c.getString(R.string.widget_agents_idle) : c.getString(R.string.widget_tap_sign_in),
                    72);
        }
    }

    private static void bindRightTelemetry(
            Context c, RemoteViews rv, int widgetId, BoardWidgetModel.Snapshot snap, int rightMode) {
        PendingIntent cycleRight = widgetActionIntent(c, widgetId, ACTION_CYCLE_RIGHT, 3, 25);
        rv.setOnClickPendingIntent(R.id.widget_right_header, cycleRight);
        rv.setOnClickPendingIntent(R.id.widget_right_bars_wrap, cycleRight);
        bindModeDots(rv, rightMode, R.id.widget_r_dot0, R.id.widget_r_dot1, R.id.widget_r_dot2);

        rv.setViewVisibility(R.id.widget_right_slots_wrap,
                rightMode == BoardWidgetModel.RIGHT_MODE_SLOTS ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_right_bars_wrap,
                rightMode == BoardWidgetModel.RIGHT_MODE_BARS ? View.VISIBLE : View.GONE);
        rv.setViewVisibility(R.id.widget_right_devs_wrap,
                rightMode == BoardWidgetModel.RIGHT_MODE_DEVICES ? View.VISIBLE : View.GONE);

        boolean dark = BoardWidgetRenderer.isDarkMode(c);
        int greenFill = dark ? 0xFF34D399 : 0xFF15803D;
        int amberFill = dark ? 0xFFFBBF24 : 0xFFD97706;

        if (rightMode == BoardWidgetModel.RIGHT_MODE_SLOTS) {
            rv.setTextViewText(R.id.widget_right_title, c.getString(R.string.widget_mod_gpu_slots));
            String rightMeta = snap.gpuServers.size() > 1
                    ? c.getString(R.string.widget_gpu_servers_meta, snap.gpuServers.size(), snap.gpuValue)
                    : (snap.gpuServerName.isEmpty() ? snap.gpuValue : snap.gpuServerName);
            rv.setTextViewText(R.id.widget_right_meta, rightMeta);
            bindScrollList(c, rv, widgetId, R.id.widget_gpu_list, R.id.widget_gpu_empty,
                    BoardWidgetListService.KIND_GPU_SERVERS,
                    snap.signedIn ? c.getString(R.string.widget_gpu_empty) : c.getString(R.string.widget_tap_sign_in),
                    73);
        } else if (rightMode == BoardWidgetModel.RIGHT_MODE_BARS) {
            rv.setTextViewText(R.id.widget_right_title, c.getString(R.string.widget_mod_compute));
            rv.setTextViewText(R.id.widget_right_meta,
                    snap.gpuTotal > 0 ? c.getString(R.string.widget_gpu_free_ratio, snap.gpuFree, snap.gpuTotal) : snap.gpuValue);
            rv.setTextViewText(R.id.widget_bar_util_val, snap.gpuUtilPct + "%");
            rv.setTextViewText(R.id.widget_bar_mem_val, snap.gpuMemPct + "%");
            rv.setImageViewBitmap(R.id.widget_bar_util_img,
                    BoardWidgetRenderer.renderProgressBar(c, snap.gpuUtilPct, greenFill, 82, 6));
            rv.setImageViewBitmap(R.id.widget_bar_mem_img,
                    BoardWidgetRenderer.renderProgressBar(c, snap.gpuMemPct, amberFill, 82, 6));
            rv.setTextViewText(R.id.widget_bars_sub_l,
                    c.getString(R.string.widget_gpu_jobs_short, snap.gpuRunning, snap.gpuQueued));
            rv.setTextViewText(R.id.widget_bars_sub_r,
                    c.getString(R.string.widget_gpu_ours_short, snap.gpuOurs));
        } else {
            rv.setTextViewText(R.id.widget_right_title, c.getString(R.string.widget_mod_devs_needs));
            rv.setTextViewText(R.id.widget_right_meta,
                    c.getString(R.string.widget_devs_online_short, formatDevices(snap)));
            bindScrollList(c, rv, widgetId, R.id.widget_dev_list, R.id.widget_devs_empty,
                    BoardWidgetListService.KIND_DEVICES,
                    snap.signedIn ? c.getString(R.string.widget_devs_empty) : c.getString(R.string.widget_tap_sign_in),
                    74);
            rv.setTextViewText(R.id.widget_chip_app, c.getString(R.string.widget_chip_approval, snap.needsApproval));
            rv.setTextViewText(R.id.widget_chip_acc, c.getString(R.string.widget_chip_acceptance, snap.needsAcceptance));
            rv.setTextViewText(R.id.widget_chip_dec, c.getString(R.string.widget_chip_decision, snap.needsDecision));
        }
    }

    private static void bindActionQueueList(
            Context c, RemoteViews rv, int widgetId, BoardWidgetModel.Snapshot snap) {
        Intent svc = new Intent(c, BoardWidgetListService.class);
        svc.putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId);
        svc.putExtra(BoardWidgetListService.EXTRA_LIST_KIND, BoardWidgetListService.KIND_ACTIONS);
        svc.setData(Uri.parse("arkwidget://list/" + widgetId + "/" + BoardWidgetListService.KIND_ACTIONS));
        rv.setRemoteAdapter(R.id.widget_act_list, svc);
        rv.setEmptyView(R.id.widget_act_list, R.id.widget_act_empty);
        rv.setTextViewText(R.id.widget_act_empty,
                snap.signedIn ? c.getString(R.string.simple_me_board_empty) : c.getString(R.string.widget_tap_sign_in));
        // Route Action Queue clicks through NotifyOpenActivity to jump directly to unit / review group / session
        rv.setPendingIntentTemplate(R.id.widget_act_list, actionClickTemplate(c, widgetId * 32 + 75));
    }

    private static PendingIntent actionClickTemplate(Context c, int reqCode) {
        Intent template = new Intent(c, NotifyOpenActivity.class);
        template.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        int flags = PendingIntent.FLAG_UPDATE_CURRENT;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            flags |= PendingIntent.FLAG_MUTABLE;
        }
        return PendingIntent.getActivity(c, reqCode, template, flags);
    }

    private static PendingIntent actionDirectIntent(Context c, BoardWidgetModel.ActionRow a, int reqCode) {
        if (a == null || a.uid.isEmpty() || a.targetType.isEmpty()) {
            return openAppIntent(c, ShellActivity.SIMPLE_TAB_FEED, reqCode);
        }
        Intent in = new Intent(c, NotifyOpenActivity.class)
                .putExtra(NotifyOpenActivity.EXTRA_PROJECT, a.projectId)
                .putExtra(NotifyOpenActivity.EXTRA_PROJECT_NAME, a.projectName)
                .putExtra(NotifyOpenActivity.EXTRA_TYPE, a.targetType)
                .putExtra(NotifyOpenActivity.EXTRA_REF, a.uid)
                .putExtra(NotifyOpenActivity.EXTRA_UNIT_TYPE, a.unitType)
                .putExtra(NotifyOpenActivity.EXTRA_TITLE, a.title)
                .putExtra(NotifyOpenActivity.EXTRA_SCROLL_TO_COMMENTS, "reply".equals(a.kind))
                .addFlags(Intent.FLAG_ACTIVITY_NEW_TASK);
        return PendingIntent.getActivity(c, reqCode, in,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private static void bindScrollList(
            Context c, RemoteViews rv, int widgetId, int listViewId, int emptyViewId,
            String listKind, String emptyText, int reqSlot) {
        Intent svc = new Intent(c, BoardWidgetListService.class);
        svc.putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId);
        svc.putExtra(BoardWidgetListService.EXTRA_LIST_KIND, listKind);
        // Unique URI ensures RemoteViewsService maintains an independent factory per (widgetId, listKind)
        svc.setData(Uri.parse("arkwidget://list/" + widgetId + "/" + listKind));
        rv.setRemoteAdapter(listViewId, svc);
        rv.setEmptyView(listViewId, emptyViewId);
        rv.setTextViewText(emptyViewId, emptyText);
        rv.setPendingIntentTemplate(listViewId, listClickTemplate(c, widgetId * 32 + reqSlot));
    }

    private static PendingIntent listClickTemplate(Context c, int reqCode) {
        Intent template = new Intent(c, ShellActivity.class);
        template.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        int flags = PendingIntent.FLAG_UPDATE_CURRENT;
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.S) {
            flags |= PendingIntent.FLAG_MUTABLE;
        }
        return PendingIntent.getActivity(c, reqCode, template, flags);
    }

    private static void bindGpuSlotsInto(
            Context c, RemoteViews rv, BoardWidgetModel.Snapshot snap,
            int[] boxIds, int[] pctIds) {
        for (int i = 0; i < 4; i++) {
            if (i < snap.gpuSlots.size()) {
                BoardWidgetModel.GpuSlotRow s = snap.gpuSlots.get(i);
                rv.setViewVisibility(boxIds[i], View.VISIBLE);
                int bg = s.ours ? R.drawable.widget_gslot_ours
                        : s.free ? R.drawable.widget_gslot_free
                        : R.drawable.widget_gslot_other;
                int fg = ContextCompat.getColor(c, s.ours ? R.color.widget_gslot_ours_fg
                        : s.free ? R.color.widget_gslot_free_fg
                        : R.color.widget_gslot_other_fg);
                rv.setInt(boxIds[i], "setBackgroundResource", bg);
                rv.setTextColor(pctIds[i], fg);
                rv.setTextViewText(pctIds[i], s.free ? c.getString(R.string.widget_gpu_free_word) : (s.utilPct + "%"));
            } else {
                rv.setViewVisibility(boxIds[i], View.VISIBLE);
                rv.setInt(boxIds[i], "setBackgroundResource", R.drawable.widget_gslot_idle);
                rv.setTextColor(pctIds[i], ContextCompat.getColor(c, R.color.widget_ink_muted));
                rv.setTextViewText(pctIds[i], "—");
            }
        }
    }

    private static void bindV5DenseRows(
            Context c, RemoteViews rv, int widgetId, BoardWidgetModel.Snapshot snap, int leftMode) {
        boolean dark = BoardWidgetRenderer.isDarkMode(c);
        int greenFill = dark ? 0xFF34D399 : 0xFF15803D;

        // Row 1: Needs total / unread + 4 micro breakdown chips
        rv.setTextViewText(R.id.widget_v5_lbl_needs, c.getString(R.string.widget_kpi_needs_short));
        String needsHeadline = snap.needsTotal + " " + c.getString(R.string.widget_kpi_needs_short)
                + (snap.needsUnread > 0 ? " · " + snap.needsUnread + c.getString(R.string.widget_new_suffix) : "");
        rv.setTextViewText(R.id.widget_v5_needs, needsHeadline);
        rv.setTextViewText(R.id.widget_v5_chip_app, c.getString(R.string.widget_chip_approval, snap.needsApproval));
        rv.setTextViewText(R.id.widget_v5_chip_acc, c.getString(R.string.widget_chip_acceptance, snap.needsAcceptance));
        rv.setTextViewText(R.id.widget_v5_chip_dec, c.getString(R.string.widget_chip_decision, snap.needsDecision));
        rv.setTextViewText(R.id.widget_v5_chip_rep, c.getString(R.string.widget_v5_chip_reply, snap.needsReplies));
        rv.setOnClickPendingIntent(R.id.widget_v5_row_needs,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_FEED : -1, widgetId * 32 + 27));

        // Row 2: Agent state summary + top agent
        rv.setTextViewText(R.id.widget_v5_lbl_agents, c.getString(R.string.widget_kpi_agents_short));
        String agStats = c.getString(R.string.widget_sessions_meta, snap.agentsRunning, snap.agentsWaiting)
                + (snap.agentsErrored > 0 ? " · " + snap.agentsErrored + "!" : "")
                + " / " + Math.max(snap.agentsTotal, snap.agentsRunning + snap.agentsWaiting);
        rv.setTextViewText(R.id.widget_v5_agents, agStats);
        if (!snap.topAgents.isEmpty()) {
            BoardWidgetModel.AgentRow a0 = snap.topAgents.get(0);
            String nm = a0.title.length() > 14 ? a0.title.substring(0, 14) : a0.title;
            rv.setTextViewText(R.id.widget_v5_agents_r,
                    nm + (a0.tokens > 0 ? " " + HomePulseModel.fmtTokens(a0.tokens) : ""));
        } else {
            rv.setTextViewText(R.id.widget_v5_agents_r, c.getString(R.string.widget_dev_idle));
        }
        rv.setOnClickPendingIntent(R.id.widget_v5_row_agents,
                openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_SESSIONS : -1, widgetId * 32 + 28));

        // Row 3: Active sessions inline digest (up to 4 sessions)
        rv.setTextViewText(R.id.widget_v5_lbl_sess, c.getString(R.string.widget_v5_lbl_sess));
        if (!snap.topAgents.isEmpty()) {
            StringBuilder sb = new StringBuilder();
            int lim = Math.min(4, snap.topAgents.size());
            for (int i = 0; i < lim; i++) {
                BoardWidgetModel.AgentRow a = snap.topAgents.get(i);
                if (i > 0) sb.append(" · ");
                String dot = ("running".equals(a.state) || "working".equals(a.state)) ? "●"
                        : ("waiting".equals(a.state) ? "◐" : "○");
                String nm = a.title.isEmpty() ? a.id : a.title;
                if (nm.length() > 10) nm = nm.substring(0, 10);
                sb.append(dot).append(nm);
                if (a.tokens > 0) sb.append("(").append(HomePulseModel.fmtTokens(a.tokens)).append(")");
            }
            rv.setTextViewText(R.id.widget_v5_sess_line, sb.toString());
        } else {
            rv.setTextViewText(R.id.widget_v5_sess_line, c.getString(R.string.widget_agents_idle));
        }

        // Row 4: GPU totals + inline util bar + jobs/ours
        rv.setTextViewText(R.id.widget_v5_lbl_gpu, c.getString(R.string.widget_kpi_gpu_short));
        rv.setTextViewText(R.id.widget_v5_gpu,
                String.format(Locale.US, "%s U%d%% M%d%%", snap.gpuValue, snap.gpuUtilPct, snap.gpuMemPct));
        rv.setImageViewBitmap(R.id.widget_v5_gpu_bar,
                BoardWidgetRenderer.renderProgressBar(c, snap.gpuUtilPct, greenFill, 52, 5));
        rv.setTextViewText(R.id.widget_v5_gpu_r,
                c.getString(R.string.widget_gpu_jobs_short, snap.gpuRunning, snap.gpuQueued)
                        + " · " + c.getString(R.string.widget_gpu_ours_short, snap.gpuOurs));

        // Row 5: Multi-node GPU cluster digest (top 4 servers)
        rv.setTextViewText(R.id.widget_v5_lbl_nodes, c.getString(R.string.widget_v5_lbl_nodes));
        if (!snap.gpuServers.isEmpty()) {
            StringBuilder ns = new StringBuilder();
            int lim = Math.min(4, snap.gpuServers.size());
            for (int i = 0; i < lim; i++) {
                BoardWidgetModel.GpuServerRow s = snap.gpuServers.get(i);
                if (i > 0) ns.append(" · ");
                ns.append(s.name).append(" ");
                if (s.freeGpus > 0) {
                    ns.append(s.freeGpus).append("/").append(Math.max(s.totalGpus, s.freeGpus));
                } else {
                    ns.append(c.getString(R.string.widget_gpu_server_full));
                }
            }
            if (snap.gpuServers.size() > lim) {
                ns.append(" +").append(snap.gpuServers.size() - lim);
            }
            rv.setTextViewText(R.id.widget_v5_nodes, ns.toString());
        } else {
            rv.setTextViewText(R.id.widget_v5_nodes, c.getString(R.string.widget_gpu_empty));
        }

        // Row 6: Devices online + top urgent action (tapping jumps directly to that unit!)
        rv.setTextViewText(R.id.widget_v5_lbl_dev, c.getString(R.string.widget_v5_lbl_dev));
        rv.setTextViewText(R.id.widget_v5_dev, formatDevices(snap));
        if (!snap.topActions.isEmpty()) {
            BoardWidgetModel.ActionRow topAct = snap.topActions.get(0);
            rv.setViewVisibility(R.id.widget_v5_top_badge, topAct.unread ? View.VISIBLE : View.GONE);
            rv.setTextViewText(R.id.widget_v5_top_badge, c.getString(R.string.widget_unread_pill));
            rv.setTextViewText(R.id.widget_v5_top_action,
                    actionKindLabel(c, topAct.kind) + " · " + topAct.title);
            rv.setOnClickPendingIntent(R.id.widget_v5_top_row,
                    actionDirectIntent(c, topAct, widgetId * 32 + 29));
        } else {
            rv.setViewVisibility(R.id.widget_v5_top_badge, View.GONE);
            String hostSummary = !snap.topDevices.isEmpty()
                    ? snap.topDevices.get(0).label : c.getString(R.string.simple_me_board_empty);
            rv.setTextViewText(R.id.widget_v5_top_action, hostSummary);
            rv.setOnClickPendingIntent(R.id.widget_v5_top_row,
                    openAppIntent(c, snap.signedIn ? ShellActivity.SIMPLE_TAB_ME : -1, widgetId * 32 + 29));
        }

        // Row 7: Full-width 1h Pulse sparkline / 15-cell swimlane + peak/total
        rv.setTextViewText(R.id.widget_v5_lbl_pulse, c.getString(R.string.widget_v5_pulse));
        boolean showSwim = (leftMode % 2) == 1;
        if (showSwim) {
            rv.setImageViewBitmap(R.id.widget_v5_spark,
                    BoardWidgetRenderer.renderSwimlane(c, snap.tokenBuckets,
                            BoardWidgetRenderer.swimlaneColor(dark, 0), 186, 10));
        } else {
            rv.setImageViewBitmap(R.id.widget_v5_spark,
                    BoardWidgetRenderer.renderAdaptiveCurve(c, snap, 186, 20, false, false));
        }
        String pulseTxt = snap.tokenTotal1h > 0
                ? c.getString(R.string.widget_peak_total,
                HomePulseModel.fmtTokens(snap.tokenPeakBucket),
                HomePulseModel.fmtTokens(snap.tokenTotal1h))
                : "0";
        rv.setTextViewText(R.id.widget_v5_tok, pulseTxt);
        rv.setOnClickPendingIntent(R.id.widget_v5_pulse_row,
                widgetActionIntent(c, widgetId, ACTION_CYCLE_LEFT, 3, 26));
    }

    private static void bindCompact2x2Actions(Context c, RemoteViews rv, BoardWidgetModel.Snapshot snap) {
        int[] rowIds = {R.id.widget_2x2_a0, R.id.widget_2x2_a1, R.id.widget_2x2_a2};
        int[] pillIds = {R.id.widget_2x2_p0_pill, R.id.widget_2x2_p1_pill, R.id.widget_2x2_p2_pill};
        int[] titleIds = {R.id.widget_2x2_p0_txt, R.id.widget_2x2_p1_txt, R.id.widget_2x2_p2_txt};
        int count = snap.signedIn ? Math.min(3, snap.topActions.size()) : 0;
        for (int i = 0; i < 3; i++) {
            if (i < count) {
                BoardWidgetModel.ActionRow a = snap.topActions.get(i);
                rv.setViewVisibility(rowIds[i], View.VISIBLE);
                rv.setTextViewText(pillIds[i], actionKindShort(c, a.kind));
                rv.setInt(pillIds[i], "setBackgroundResource", actionBadgeBg(a.kind));
                rv.setTextColor(pillIds[i], ContextCompat.getColor(c, actionBadgeColor(a.kind)));
                rv.setTextViewText(titleIds[i],
                        (a.unread ? "[" + c.getString(R.string.widget_unread_pill) + "] " : "") + a.title);
                rv.setOnClickPendingIntent(rowIds[i], actionDirectIntent(c, a, 60 + i));
            } else {
                rv.setViewVisibility(rowIds[i], View.GONE);
            }
        }
        rv.setViewVisibility(R.id.widget_2x2_act_empty, count == 0 ? View.VISIBLE : View.GONE);
    }

    private static void bindCarouselDots(RemoteViews rv, int active, int count) {
        int[] ids = {R.id.widget_dot_0, R.id.widget_dot_1, R.id.widget_dot_2};
        for (int i = 0; i < Math.min(count, ids.length); i++) {
            rv.setImageViewResource(ids[i],
                    i == active ? R.drawable.widget_carousel_dot_on : R.drawable.widget_carousel_dot_off);
        }
    }

    private static void bindModeDots(RemoteViews rv, int active, int d0, int d1, int d2) {
        int[] ids = {d0, d1, d2};
        for (int i = 0; i < 3; i++) {
            rv.setImageViewResource(ids[i],
                    i == active ? R.drawable.widget_mode_dot_on : R.drawable.widget_mode_dot_off);
        }
    }

    // ------------------------------------------------------------------ Text & Resource Helpers

    static String resolveScopeTitle(Context c, BoardWidgetModel.Snapshot snap) {
        if (!snap.signedIn) return c.getString(R.string.not_signed_in);
        return snap.scopeLabel.isEmpty() ? c.getString(R.string.simple_me_simple_board) : snap.scopeLabel;
    }

    private static String formatDevices(BoardWidgetModel.Snapshot snap) {
        return snap.devicesTotal > 0
                ? (snap.devicesOnline + "/" + snap.devicesTotal)
                : String.valueOf(snap.devicesOnline);
    }

    private static String shortClock(long updatedAtMs) {
        return updatedAtMs > 0L ? Fmt.shortDateTime(updatedAtMs, System.currentTimeMillis()) : "";
    }

    private static String buildPrimaryFooter(Context c, BoardWidgetModel.Snapshot snap) {
        if (!snap.signedIn) return c.getString(R.string.widget_tap_sign_in);
        if (!snap.topAgents.isEmpty()) {
            BoardWidgetModel.AgentRow top = snap.topAgents.get(0);
            String tok = top.tokens > 0 ? " · " + HomePulseModel.fmtTokens(top.tokens) : "";
            return (top.title.isEmpty() ? top.id : top.title) + tok;
        }
        return c.getString(R.string.widget_footer_agents,
                snap.agentsRunning, snap.agentsWaiting, snap.agentsErrored);
    }

    private static String buildCompactGpuFooter(Context c, BoardWidgetModel.Snapshot snap) {
        if (!snap.signedIn) return c.getString(R.string.widget_tap_sign_in);
        String srv = snap.gpuServerName.isEmpty() ? "GPU" : snap.gpuServerName;
        return c.getString(R.string.widget_sessions_meta, snap.agentsRunning, snap.agentsWaiting)
                + " · " + srv + " " + snap.gpuValue + " · " + formatDevices(snap);
    }

    private static String healthPillText(Context c, BoardWidgetModel.Snapshot snap) {
        switch (snap.health) {
            case "alert": return c.getString(R.string.widget_health_alert);
            case "attention": return c.getString(R.string.widget_health_attention);
            case "ok": return c.getString(R.string.widget_health_ok);
            default: return c.getString(R.string.widget_health_idle);
        }
    }

    private static int healthDotRes(String health) {
        switch (health) {
            case "alert": return R.drawable.widget_dot_alert;
            case "attention": return R.drawable.widget_dot_warn;
            case "ok": return R.drawable.widget_dot_ok;
            default: return R.drawable.widget_dot_idle;
        }
    }

    static int agentDotRes(String state) {
        if ("error".equals(state) || "errored".equals(state)) return R.drawable.widget_dot_alert;
        if ("waiting".equals(state) || "approval".equals(state)) return R.drawable.widget_dot_warn;
        if ("running".equals(state) || "working".equals(state)) return R.drawable.widget_dot_ok;
        return R.drawable.widget_dot_idle;
    }

    static String actionKindLabel(Context c, String kind) {
        switch (kind) {
            case "approval": return c.getString(R.string.widget_kind_approval);
            case "decision": return c.getString(R.string.widget_kind_decision);
            case "reply":
            case "session": return c.getString(R.string.widget_kind_reply);
            default: return c.getString(R.string.widget_kind_acceptance);
        }
    }

    private static String actionKindShort(Context c, String kind) {
        String full = actionKindLabel(c, kind);
        return full.isEmpty() ? "" : full.substring(0, 1);
    }

    static int actionBadgeBg(String kind) {
        switch (kind) {
            case "approval":
            case "decision": return R.drawable.widget_pill_violet;
            case "reply":
            case "session": return R.drawable.widget_pill_warn;
            default: return R.drawable.widget_pill_coral;
        }
    }

    static int actionBadgeColor(String kind) {
        switch (kind) {
            case "approval":
            case "decision": return R.color.widget_violet_fg;
            case "reply":
            case "session": return R.color.widget_warn_fg;
            default: return R.color.widget_coral_fg;
        }
    }

    // ------------------------------------------------------------------ PendingIntents & Prefs

    private static PendingIntent widgetActionIntent(
            Context c, int widgetId, String action, int pageCount, int slot) {
        Intent in = new Intent(c, BoardWidgetProvider.class)
                .setAction(action)
                .putExtra(AppWidgetManager.EXTRA_APPWIDGET_ID, widgetId)
                .putExtra(EXTRA_PAGE_COUNT, pageCount);
        return PendingIntent.getBroadcast(c, widgetId * 32 + slot, in,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private static PendingIntent refreshIntent(Context c) {
        Intent in = new Intent(c, BoardWidgetProvider.class).setAction(ACTION_REFRESH);
        return PendingIntent.getBroadcast(c, 99, in,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private static PendingIntent scanQrIntent(Context c, int reqCode) {
        Intent in = new Intent(c, MainActivity.class).setAction(MainActivity.ACTION_SCAN_QR);
        in.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        return PendingIntent.getActivity(c, reqCode, in,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private static PendingIntent openAppIntent(Context c, int tab, int reqCode) {
        Intent in = tab >= 0
                ? ShellActivity.intent(c, tab)
                : new Intent(c, MainActivity.class);
        in.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TOP);
        return PendingIntent.getActivity(c, reqCode, in,
                PendingIntent.FLAG_IMMUTABLE | PendingIntent.FLAG_UPDATE_CURRENT);
    }

    private static void saveCached(Context c, BoardWidgetModel.Snapshot snap) {
        if (c == null || snap == null) return;
        SharedPreferences p = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        p.edit().putString(KEY_SNAPSHOT, snap.toJson()).apply();
    }

    static BoardWidgetModel.Snapshot loadCachedSnapshot(Context c) {
        return loadCached(c);
    }

    private static BoardWidgetModel.Snapshot loadCached(Context c) {
        if (c == null) return null;
        SharedPreferences p = c.getSharedPreferences(PREFS, Context.MODE_PRIVATE);
        return BoardWidgetModel.Snapshot.fromJson(p.getString(KEY_SNAPSHOT, ""));
    }
}
