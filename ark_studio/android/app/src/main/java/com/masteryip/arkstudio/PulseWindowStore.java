/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;
import android.content.SharedPreferences;
import android.view.View;
import android.widget.CheckBox;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.HomePulseModel;
import com.masteryip.arkstudio.model.TokenCurveScale;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Collections;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;

/**
 * Manages persisted mobile Token curve scope ({@code 6h/24h/3d/7d}), per-window RAM caching,
 * silent multi-window prefetching via {@code GET /api/runtime/token-series}, per-server capability
 * caching, and fast legacy-server {@code 7d → 3d} slicing fallback (T-0584 / T-0588).
 */
final class PulseWindowStore {
    static final String PREFS = "home_pulse_prefs";
    static final String KEY_CURVE_WINDOW = "curve_window";
    private static final String KEY_CURVE_PREFS = "curve_prefs_json";
    private static final String KEY_SYNCED_DEFAULT_WIN = "curve_synced_default_win";
    private static volatile TokenCurveScale.CurvePrefs cachedCurvePrefs;

    private static final long CACHE_TTL_MS = 300_000L;
    private static final long CACHE_FRESH_SHORT_MS = 45_000L;
    private static final long CACHE_FRESH_MEDIUM_MS = 90_000L;
    private static final long CACHE_FRESH_LONG_MS = 120_000L;
    private static final long CAPS_NEGATIVE_RETRY_MS = 10 * 60_000L;
    private static final int MAX_CACHE_ENTRIES = 24;

    private static long freshWindowMs(String scope) {
        String norm = TokenCurveScale.normalizeMobileScope(scope);
        if ("7d".equals(norm) || "3d".equals(norm)) return CACHE_FRESH_LONG_MS;
        if ("24h".equals(norm)) return CACHE_FRESH_MEDIUM_MS;
        return CACHE_FRESH_SHORT_MS;
    }

    private static final AtomicInteger THREAD_SEQ = new AtomicInteger(1);
    private static final ExecutorService PULSE_POOL = Executors.newFixedThreadPool(2, r -> {
        Thread t = new Thread(r, "ark-pulse-win-" + THREAD_SEQ.getAndIncrement());
        t.setDaemon(true);
        return t;
    });

    private static final class SeriesEntry {
        final HomePulseModel.TokenSeries series;
        final long fetchedAtMs;

        SeriesEntry(HomePulseModel.TokenSeries series, long fetchedAtMs) {
            this.series = series;
            this.fetchedAtMs = fetchedAtMs;
        }
    }

    private static final class ServerCaps {
        volatile Boolean tokenSeriesApi;
        volatile long tokenSeriesCheckedMs;
        volatile Boolean native3d;
        volatile long native3dCheckedMs;

        boolean canTryTokenSeriesApi(long now) {
            Boolean v = tokenSeriesApi;
            return v == null || v || (now - tokenSeriesCheckedMs) >= CAPS_NEGATIVE_RETRY_MS;
        }

        void markTokenSeriesSupported(long now) {
            tokenSeriesApi = Boolean.TRUE;
            tokenSeriesCheckedMs = now;
            native3d = Boolean.TRUE;
            native3dCheckedMs = now;
        }

        void markTokenSeriesUnsupported(long now) {
            tokenSeriesApi = Boolean.FALSE;
            tokenSeriesCheckedMs = now;
        }

        boolean isNative3dKnownUnsupported(long now) {
            return Boolean.FALSE.equals(native3d) && (now - native3dCheckedMs) < CAPS_NEGATIVE_RETRY_MS;
        }

        boolean isNative3dKnownSupported() {
            return Boolean.TRUE.equals(native3d);
        }

        void markNative3d(boolean supported, long now) {
            native3d = supported;
            native3dCheckedMs = now;
        }
    }

    private static final Map<String, SeriesEntry> SERIES_CACHE =
            new LinkedHashMap<String, SeriesEntry>(24, 0.75f, true) {
                @Override
                protected boolean removeEldestEntry(Map.Entry<String, SeriesEntry> eldest) {
                    return size() > MAX_CACHE_ENTRIES;
                }
            };

    private static final ConcurrentHashMap<String, ServerCaps> SERVER_CAPS = new ConcurrentHashMap<>();
    private static final Set<String> INFLIGHT_PREFETCH = Collections.synchronizedSet(new HashSet<>());

    private static volatile String cachedScope;
    private static volatile long lastInteractionMs;

    private PulseWindowStore() {}

    static void markCurveInteraction() {
        lastInteractionMs = System.currentTimeMillis();
    }

    static boolean isCurveInteractionRecent() {
        return (System.currentTimeMillis() - lastInteractionMs) < 3000L;
    }

    static void init(Context ctx) {
        if (ctx == null) return;
        SharedPreferences prefs = ctx.getApplicationContext().getSharedPreferences(PREFS, 0);
        cachedScope = TokenCurveScale.normalizeMobileScope(
                prefs.getString(KEY_CURVE_WINDOW, TokenCurveScale.DEFAULT_MOBILE_SCOPE));
    }

    static String currentScope(Context ctx) {
        String s = cachedScope;
        if (s != null) return s;
        if (ctx != null) {
            init(ctx);
            s = cachedScope;
            if (s != null) return s;
        }
        return TokenCurveScale.DEFAULT_MOBILE_SCOPE;
    }

    static String setScope(Context ctx, String scope) {
        String norm = TokenCurveScale.normalizeMobileScope(scope);
        cachedScope = norm;
        if (ctx != null) {
            ctx.getApplicationContext()
                    .getSharedPreferences(PREFS, 0)
                    .edit()
                    .putString(KEY_CURVE_WINDOW, norm)
                    .apply();
        }
        return norm;
    }

    static String cycleScope(Context ctx) {
        return setScope(ctx, TokenCurveScale.nextMobileScope(currentScope(ctx)));
    }

    static String boardPath(boolean forceFresh, String scope) {
        String win = TokenCurveScale.normalizeMobileScope(scope);
        return forceFresh
                ? "/api/me/board?fresh=1&pulse_window=" + win
                : "/api/me/board?pulse_window=" + win;
    }

    static String overviewPath(int graphLimit, String scope) {
        String win = TokenCurveScale.normalizeMobileScope(scope);
        int lim = graphLimit > 0 ? graphLimit : 32;
        return "/api/project/overview?graph_limit=" + lim + "&pulse_window=" + win;
    }

    private static ServerCaps capsFor(AccountSession session) {
        String key = session == null || session.serverUrl == null ? "" : session.serverUrl.trim();
        return SERVER_CAPS.computeIfAbsent(key, k -> new ServerCaps());
    }

    private static String scopeGroupKey(AccountSession session, boolean allProjects) {
        if (session == null) return "";
        String srv = session.serverUrl == null ? "" : session.serverUrl;
        String usr = session.user == null ? "" : session.user;
        String pid = allProjects ? "*" : (session.projectId == null ? "" : session.projectId);
        return srv + "\n" + usr + "\n" + pid;
    }

    private static String cacheKey(AccountSession session, boolean allProjects, String scope) {
        String grp = scopeGroupKey(session, allProjects);
        if (grp.isEmpty()) return "";
        return grp + "\n" + TokenCurveScale.normalizeMobileScope(scope);
    }

    static HomePulseModel.TokenSeries peekCachedSeries(
            AccountSession session, boolean allProjects, String scope) {
        String norm = TokenCurveScale.normalizeMobileScope(scope);
        HomePulseModel.TokenSeries direct = peekExactSeries(session, allProjects, norm);
        if (direct != null) return direct;
        if ("3d".equals(norm) && !capsFor(session).isNative3dKnownSupported()) {
            HomePulseModel.TokenSeries seven = peekExactSeries(session, allProjects, "7d");
            if (seven != null) {
                HomePulseModel.TokenSeries sliced = TokenCurveScale.slice7dTo3d(seven);
                rememberSeries(session, allProjects, "3d", sliced);
                return sliced;
            }
        }
        return null;
    }

    private static HomePulseModel.TokenSeries peekExactSeries(
            AccountSession session, boolean allProjects, String normScope) {
        String key = cacheKey(session, allProjects, normScope);
        if (key.isEmpty()) return null;
        long now = System.currentTimeMillis();
        synchronized (SERIES_CACHE) {
            SeriesEntry entry = SERIES_CACHE.get(key);
            if (entry == null) return null;
            if (now - entry.fetchedAtMs > CACHE_TTL_MS) {
                SERIES_CACHE.remove(key);
                return null;
            }
            return entry.series;
        }
    }

    static boolean isFresh(AccountSession session, boolean allProjects, String scope) {
        String key = cacheKey(session, allProjects, scope);
        if (key.isEmpty()) return false;
        long now = System.currentTimeMillis();
        long freshMs = freshWindowMs(scope);
        synchronized (SERIES_CACHE) {
            SeriesEntry entry = SERIES_CACHE.get(key);
            return entry != null && (now - entry.fetchedAtMs) <= freshMs;
        }
    }

    static boolean allScopesFresh(AccountSession session, boolean allProjects) {
        for (String sc : TokenCurveScale.MOBILE_SCOPES) {
            if (!isFresh(session, allProjects, sc)) return false;
        }
        return true;
    }

    static void rememberSeries(
            AccountSession session, boolean allProjects, String scope, HomePulseModel.TokenSeries ts) {
        if (session == null || ts == null) return;
        String norm = TokenCurveScale.normalizeMobileScope(scope);
        if (!TokenCurveScale.isExpectedWindow(ts, norm)) return;
        String key = cacheKey(session, allProjects, norm);
        if (key.isEmpty()) return;
        long now = System.currentTimeMillis();
        synchronized (SERIES_CACHE) {
            SERIES_CACHE.put(key, new SeriesEntry(ts, now));
        }
        if ("7d".equals(norm) && !capsFor(session).isNative3dKnownSupported()) {
            String key3d = cacheKey(session, allProjects, "3d");
            long fresh3d = freshWindowMs("3d");
            synchronized (SERIES_CACHE) {
                SeriesEntry e3 = SERIES_CACHE.get(key3d);
                if (e3 == null || (now - e3.fetchedAtMs) > fresh3d) {
                    SERIES_CACHE.put(key3d, new SeriesEntry(TokenCurveScale.slice7dTo3d(ts), now));
                }
            }
        }
    }

    static void remember(AccountSession session, boolean allProjects, String scope, HomePulseModel pulse) {
        if (pulse != null) {
            rememberSeries(session, allProjects, scope, pulse.tokenSeries);
        }
    }

    static boolean isAllProjects(ShellActivity a, boolean embedded) {
        return embedded && a != null && a.session != null && UiModeStore.isBoardAllProjects(a, a.session);
    }

    /**
     * Remembers {@code incoming}'s token series when it matches {@code scope}, or overlays a warm
     * cached series for {@code scope} so periodic reloads never snap {@code 3d} back to {@code 1h}
     * on older servers.
     */
    static HomePulseModel reconcileIncoming(
            ShellActivity a, HomePulseModel current, HomePulseModel incoming, boolean embedded, String scope) {
        HomePulseModel adopted = adoptOrRemember(a, incoming, embedded, scope);
        if (current != null && !TokenCurveScale.isExpectedWindow(adopted.tokenSeries, scope)) {
            return adopted.withTokenSeries(current.tokenSeries);
        }
        return adopted;
    }

    static HomePulseModel adoptOrRemember(
            ShellActivity a, HomePulseModel pulse, boolean embedded, String scope) {
        if (pulse == null || a == null || a.session == null) return pulse;
        boolean allProj = isAllProjects(a, embedded);
        String norm = TokenCurveScale.normalizeMobileScope(scope);
        if (TokenCurveScale.isExpectedWindow(pulse.tokenSeries, norm)) {
            rememberSeries(a.session, allProj, norm, pulse.tokenSeries);
            return pulse;
        }
        HomePulseModel.TokenSeries warm = peekCachedSeries(a.session, allProj, norm);
        if (warm != null) {
            return pulse.withTokenSeries(warm);
        }
        return pulse;
    }

    /**
     * Silently prefetches all 4 mobile scopes ({@code 6h/24h/3d/7d}) in the background. On upgraded
     * servers this makes a single lightweight {@code GET /api/runtime/token-series?windows=...}
     * call; on legacy servers it warms {@code 7d} (which also populates {@code 3d} via local slice).
     */
    static void prefetchScopesAsync(ShellActivity a, boolean embedded, String currentScope) {
        if (a == null || a.api == null || a.session == null) return;
        final AccountSession snapSession = a.session;
        final boolean allProjects = isAllProjects(a, embedded);
        if (allScopesFresh(snapSession, allProjects)) return;
        final String groupKey = scopeGroupKey(snapSession, allProjects);
        if (groupKey.isEmpty() || !INFLIGHT_PREFETCH.add(groupKey)) return;
        final ArkClient bounded = a.api.copyWithTimeouts(6000, 15000);
        final String curNorm = TokenCurveScale.normalizeMobileScope(currentScope);

        PULSE_POOL.execute(() -> {
            try {
                ServerCaps caps = capsFor(snapSession);
                long now = System.currentTimeMillis();
                if (caps.canTryTokenSeriesApi(now)) {
                    Map<String, HomePulseModel.TokenSeries> batch =
                            tryFetchTokenSeriesBatch(bounded, snapSession, allProjects, false);
                    if (batch != null && !batch.isEmpty()) {
                        for (Map.Entry<String, HomePulseModel.TokenSeries> e : batch.entrySet()) {
                            rememberSeries(snapSession, allProjects, e.getKey(), e.getValue());
                        }
                        return;
                    }
                }
                // Legacy server fallback: warm 7d first (simultaneously populates 3d via slice7dTo3d).
                if (!isFresh(snapSession, allProjects, "7d")) {
                    HomePulseModel.TokenSeries ts7d =
                            fetchLegacyWindowSeries(bounded, snapSession, allProjects, "7d", false);
                    if (ts7d != null && TokenCurveScale.isExpectedWindow(ts7d, "7d")) {
                        rememberSeries(snapSession, allProjects, "7d", ts7d);
                    }
                }
                if ("6h".equals(curNorm) && !isFresh(snapSession, allProjects, "24h")) {
                    HomePulseModel.TokenSeries ts24 =
                            fetchLegacyWindowSeries(bounded, snapSession, allProjects, "24h", false);
                    if (ts24 != null && TokenCurveScale.isExpectedWindow(ts24, "24h")) {
                        rememberSeries(snapSession, allProjects, "24h", ts24);
                    }
                }
            } catch (Throwable ignored) {
                // Silent background prefetch never surfaces errors.
            } finally {
                INFLIGHT_PREFETCH.remove(groupKey);
            }
        });
    }

    /**
     * Fetches the requested curve window asynchronously without contending with
     * {@code SimpleFeedCache.POOL}. Prefers lightweight {@code GET /api/runtime/token-series}
     * (batch-warming all 4 scopes in 1 RTT) and seamlessly falls back to legacy endpoints with
     * zero-probe {@code 7d → 3d} dual caching when talking to an un-upgraded server.
     */
    static void fetchScopeAsync(
            ShellActivity a,
            boolean embedded,
            String scope,
            boolean forceFresh,
            Consumer<HomePulseModel.TokenSeries> onResult) {
        if (a == null || a.api == null || a.session == null) {
            if (onResult != null) Async.main().post(() -> onResult.accept(null));
            return;
        }
        final ArkClient bounded = a.api.copyWithTimeouts(8000, 20000);
        final AccountSession snapSession = a.session;
        final boolean allProjects = isAllProjects(a, embedded);
        final String targetScope = TokenCurveScale.normalizeMobileScope(scope);
        markCurveInteraction();

        PULSE_POOL.execute(() -> {
            HomePulseModel.TokenSeries fetched = null;
            try {
                fetched = fetchScopeBlocking(bounded, snapSession, allProjects, targetScope, forceFresh);
                if (fetched != null) {
                    rememberSeries(snapSession, allProjects, targetScope, fetched);
                }
            } catch (Throwable ignored) {
                fetched = null;
            }
            final HomePulseModel.TokenSeries result = fetched;
            if (onResult != null) {
                Async.main().post(() -> onResult.accept(result));
            }
        });
    }

    private static HomePulseModel.TokenSeries fetchScopeBlocking(
            ArkClient client,
            AccountSession session,
            boolean allProjects,
            String scope,
            boolean forceFresh) throws Exception {
        ServerCaps caps = capsFor(session);
        long now = System.currentTimeMillis();

        // 1. Upgraded server fast path: single lightweight batch request warms all 4 windows.
        if (caps.canTryTokenSeriesApi(now)) {
            Map<String, HomePulseModel.TokenSeries> batch =
                    tryFetchTokenSeriesBatch(client, session, allProjects, forceFresh);
            if (batch != null && !batch.isEmpty()) {
                for (Map.Entry<String, HomePulseModel.TokenSeries> e : batch.entrySet()) {
                    rememberSeries(session, allProjects, e.getKey(), e.getValue());
                }
                HomePulseModel.TokenSeries hit = batch.get(scope);
                if (hit != null) return hit;
            }
        }

        // 2. Legacy server path: avoid wasted 3d→1h probe once server is known to lack native 3d.
        if ("3d".equals(scope) && caps.isNative3dKnownUnsupported(now)) {
            HomePulseModel.TokenSeries sevenDay =
                    fetchLegacyWindowSeries(client, session, allProjects, "7d", forceFresh);
            if (sevenDay != null && TokenCurveScale.isExpectedWindow(sevenDay, "7d")) {
                rememberSeries(session, allProjects, "7d", sevenDay);
                HomePulseModel.TokenSeries sliced = TokenCurveScale.slice7dTo3d(sevenDay);
                rememberSeries(session, allProjects, "3d", sliced);
                return sliced;
            }
            return sevenDay;
        }

        HomePulseModel.TokenSeries direct =
                fetchLegacyWindowSeries(client, session, allProjects, scope, forceFresh);
        if (direct != null && TokenCurveScale.isExpectedWindow(direct, scope)) {
            if ("3d".equals(scope)) caps.markNative3d(true, System.currentTimeMillis());
            return direct;
        }
        if ("3d".equals(scope)) {
            caps.markNative3d(false, System.currentTimeMillis());
            HomePulseModel.TokenSeries cached7d = peekExactSeries(session, allProjects, "7d");
            HomePulseModel.TokenSeries sevenDay = cached7d != null
                    ? cached7d
                    : fetchLegacyWindowSeries(client, session, allProjects, "7d", forceFresh);
            if (sevenDay != null && TokenCurveScale.isExpectedWindow(sevenDay, "7d")) {
                rememberSeries(session, allProjects, "7d", sevenDay);
                HomePulseModel.TokenSeries sliced = TokenCurveScale.slice7dTo3d(sevenDay);
                rememberSeries(session, allProjects, "3d", sliced);
                return sliced;
            }
        }
        return direct;
    }

    private static Map<String, HomePulseModel.TokenSeries> tryFetchTokenSeriesBatch(
            ArkClient client,
            AccountSession session,
            boolean allProjects,
            boolean forceFresh) {
        String path = TokenCurveScale.tokenSeriesBatchPath(session.projectId, allProjects);
        ServerCaps caps = capsFor(session);
        long now = System.currentTimeMillis();
        try {
            JSONObject resp = forceFresh ? client.getFresh(path) : client.get(path);
            Map<String, HomePulseModel.TokenSeries> parsed =
                    TokenCurveScale.parseTokenSeriesResponse(resp, null);
            if (!parsed.isEmpty()) {
                caps.markTokenSeriesSupported(now);
                return parsed;
            }
        } catch (ApiException e) {
            if (TokenCurveScale.isTokenSeriesUnsupportedStatus(e.getStatus(), e.getCode())) {
                caps.markTokenSeriesUnsupported(now);
            }
        } catch (Throwable ignored) {
            // Fall through to legacy path on transient errors.
        }
        return null;
    }

    private static HomePulseModel.TokenSeries fetchLegacyWindowSeries(
            ArkClient client,
            AccountSession session,
            boolean allProjects,
            String scope,
            boolean forceFresh) throws Exception {
        if (allProjects) {
            String p = boardPath(forceFresh, scope);
            JSONObject board = forceFresh ? client.getFresh(p) : client.get(p);
            HomePulseModel agg = HomePulseModel.aggregateAll(board, null, session.projectId);
            return agg == null ? null : agg.tokenSeries;
        }
        try {
            String op = overviewPath(32, scope);
            JSONObject ov = forceFresh ? client.getFresh(op) : client.get(op);
            HomePulseModel parsed = HomePulseModel.fromOverview(ov);
            if (parsed != null) return parsed.tokenSeries;
        } catch (Throwable ignored) {
            // Fall through to board per-project pulse if overview failed transiently.
        }
        String bp = boardPath(forceFresh, scope);
        JSONObject board = forceFresh ? client.getFresh(bp) : client.get(bp);
        HomePulseModel projPulse = extractProjectPulseFromBoard(board, session.projectId);
        return projPulse == null ? null : projPulse.tokenSeries;
    }

    private static HomePulseModel extractProjectPulseFromBoard(JSONObject board, String projectId) {
        if (board == null || projectId == null || projectId.isEmpty()) return null;
        JSONArray projects = board.optJSONArray("projects");
        for (int i = 0; projects != null && i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p != null && projectId.equals(p.optString("id", ""))) {
                JSONObject pulseObj = p.optJSONObject("pulse");
                if (pulseObj != null) return HomePulseModel.parse(pulseObj);
                break;
            }
        }
        return null;
    }

    // --------------------------------------------------- T-1059 Token Curve Prefs Sync & UI

    static TokenCurveScale.CurvePrefs curvePrefs(Context ctx) {
        TokenCurveScale.CurvePrefs cur = cachedCurvePrefs;
        if (cur != null) return cur;
        if (ctx != null) {
            String raw = ctx.getApplicationContext().getSharedPreferences(PREFS, 0).getString(KEY_CURVE_PREFS, "");
            if (raw != null && !raw.isEmpty()) {
                try {
                    cur = TokenCurveScale.CurvePrefs.parse(new JSONObject(raw));
                    cachedCurvePrefs = cur;
                    return cur;
                } catch (Exception ignored) {}
            }
        }
        return TokenCurveScale.CurvePrefs.DEFAULT;
    }

    static void setCurvePrefs(Context ctx, TokenCurveScale.CurvePrefs prefs, boolean applyWindow) {
        TokenCurveScale.CurvePrefs next = prefs == null ? TokenCurveScale.CurvePrefs.DEFAULT : prefs;
        cachedCurvePrefs = next;
        if (ctx == null) return;
        SharedPreferences.Editor ed = ctx.getApplicationContext().getSharedPreferences(PREFS, 0).edit()
                .putString(KEY_CURVE_PREFS, next.toJson().toString());
        if (applyWindow) {
            cachedScope = next.defaultWindow;
            ed.putString(KEY_CURVE_WINDOW, next.defaultWindow).putString(KEY_SYNCED_DEFAULT_WIN, next.defaultWindow);
        }
        ed.apply();
    }

    static void applyFromMe(Context ctx, JSONObject me) {
        if (me == null) return;
        JSONObject prof = me.optJSONObject("profile");
        JSONObject prefs = prof == null ? null : prof.optJSONObject("prefs");
        if (prefs == null) return;
        JSONObject tc = prefs.optJSONObject("token_curve");
        TokenCurveScale.CurvePrefs parsed = TokenCurveScale.CurvePrefs.parse(tc);
        cachedCurvePrefs = parsed;
        if (ctx == null) return;
        SharedPreferences sp = ctx.getApplicationContext().getSharedPreferences(PREFS, 0);
        String prevSynced = sp.getString(KEY_SYNCED_DEFAULT_WIN, "");
        boolean noLocalWin = !sp.contains(KEY_CURVE_WINDOW);
        boolean winChanged = !parsed.defaultWindow.equals(prevSynced);
        SharedPreferences.Editor ed = sp.edit().putString(KEY_CURVE_PREFS, parsed.toJson().toString());
        if (winChanged || noLocalWin) {
            cachedScope = parsed.defaultWindow;
            ed.putString(KEY_CURVE_WINDOW, parsed.defaultWindow).putString(KEY_SYNCED_DEFAULT_WIN, parsed.defaultWindow);
        }
        ed.apply();
    }

    static String curvePrefsSummary(Context ctx) {
        boolean zh = AutoApprovalUi.isZh(ctx);
        TokenCurveScale.CurvePrefs p = curvePrefs(ctx);
        String ys = TokenCurveScale.Y_SQRT.equals(p.yScale) ? (zh ? "平方根" : "Sqrt")
                : (TokenCurveScale.Y_LOG.equals(p.yScale) ? (zh ? "对数" : "Log") : (zh ? "线性" : "Linear"));
        String sm = "";
        if (p.smoothing > 0.001) {
            String n = String.format(java.util.Locale.US, "%.2f", p.smoothing);
            while (n.endsWith("0")) n = n.substring(0, n.length() - 1);
            if (n.endsWith(".")) n = n.substring(0, n.length() - 1);
            sm = " · " + (zh ? "平滑 " : "EMA ") + n;
        }
        return ys + sm + " · " + p.defaultWindow;
    }

    private static final class CurveDlg implements View.OnClickListener, android.content.DialogInterface.OnClickListener {
        private static final double[] SMOOTH_OPTS = {0.0, 0.25, 0.5, 0.7, 0.85};
        private static final String[] Y_VALS = {TokenCurveScale.Y_LINEAR, TokenCurveScale.Y_SQRT, TokenCurveScale.Y_LOG};
        private static final String[] STYLE_VALS = {TokenCurveScale.STYLE_MONOTONE, TokenCurveScale.STYLE_LINEAR};
        private static final int[] MAX_OPTS = {4, 6, 8, 10, 12};

        final BaseActivity a;
        final Runnable onApplied;
        final boolean ro;
        final TextView[][] groups = new TextView[5][];
        final CheckBox totalBox;
        double smooth;
        String yScale, style, win;
        int maxLines;

        CurveDlg(BaseActivity a, Runnable onApplied) {
            this.a = a; this.onApplied = onApplied;
            this.ro = a.session != null && a.session.isReadOnly();
            TokenCurveScale.CurvePrefs init = curvePrefs(a);
            this.smooth = init.smoothing; this.yScale = init.yScale;
            this.style = init.curveStyle; this.win = init.defaultWindow; this.maxLines = init.maxLines;
            boolean zh = AutoApprovalUi.isZh(a);
            LinearLayout body = Ui.column(a);
            body.setPadding(Ui.dp(a, 18), Ui.dp(a, 8), Ui.dp(a, 18), Ui.dp(a, 4));
            int smIdx = 0; double best = 9.0;
            for (int i = 0; i < SMOOTH_OPTS.length; i++) {
                double d = Math.abs(SMOOTH_OPTS[i] - smooth);
                if (d < best) { best = d; smIdx = i; }
            }
            groups[0] = addCurveChipRow(a, body, zh ? "平滑指数 (EMA)" : "Smoothing (EMA)",
                    new String[]{zh ? "关" : "Off", "0.25", "0.5", "0.7", "0.85"}, smIdx, 0, this);
            groups[1] = addCurveChipRow(a, body, zh ? "纵轴缩放" : "Y-axis scale",
                    new String[]{zh ? "线性" : "Linear", zh ? "平方根" : "Sqrt", zh ? "对数" : "Log"},
                    TokenCurveScale.Y_SQRT.equals(yScale) ? 1 : (TokenCurveScale.Y_LOG.equals(yScale) ? 2 : 0), 1, this);
            groups[2] = addCurveChipRow(a, body, zh ? "曲线样式" : "Curve style",
                    new String[]{zh ? "平滑曲线" : "Monotone", zh ? "折线" : "Linear"},
                    TokenCurveScale.STYLE_LINEAR.equals(style) ? 1 : 0, 2, this);
            int mIdx = 2;
            for (int i = 0; i < MAX_OPTS.length; i++) if (MAX_OPTS[i] == maxLines) mIdx = i;
            groups[3] = addCurveChipRow(a, body, zh ? "最多显示曲线数" : "Max lines",
                    new String[]{"4", "6", "8", "10", "12"}, mIdx, 3, this);
            groups[4] = addCurveChipRow(a, body, zh ? "默认时间窗口" : "Default window",
                    TokenCurveScale.MOBILE_SCOPES, TokenCurveScale.mobileScopeIndex(win), 4, this);

            totalBox = new CheckBox(a);
            totalBox.setText(zh ? "多会话时显示总计虚线" : "Show aggregate total line");
            totalBox.setTextColor(Ui.text(a));
            totalBox.setChecked(init.showTotal);
            totalBox.setEnabled(!ro);
            body.addView(totalBox, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 10, 0, 2));

            ScrollView scroll = new ScrollView(a);
            scroll.addView(body);
            android.app.AlertDialog.Builder dlg = new ArkDialogs.Platform(a)
                    .setTitle(zh ? "Token 曲线设置" : "Token curve settings")
                    .setView(scroll)
                    .setNegativeButton(R.string.cancel, null);
            if (!ro) {
                dlg.setNeutralButton(zh ? "恢复默认" : "Reset", this);
                dlg.setPositiveButton(zh ? "保存" : "Save", this);
            }
            dlg.show();
        }

        @Override
        public void onClick(View v) {
            if (ro) return;
            int tag = (Integer) v.getTag(), g = tag >> 4, idx = tag & 0xF;
            if (g == 0) smooth = SMOOTH_OPTS[idx];
            else if (g == 1) yScale = Y_VALS[idx];
            else if (g == 2) style = STYLE_VALS[idx];
            else if (g == 3) maxLines = MAX_OPTS[idx];
            else if (g == 4) win = TokenCurveScale.MOBILE_SCOPES[idx];
            for (int i = 0; i < groups[g].length; i++) styleCurveChip(a, groups[g][i], i == idx);
        }

        @Override
        public void onClick(android.content.DialogInterface d, int which) {
            TokenCurveScale.CurvePrefs next = which == android.content.DialogInterface.BUTTON_NEUTRAL
                    ? null : new TokenCurveScale.CurvePrefs(smooth, yScale, style, totalBox.isChecked(), maxLines, win);
            saveCurvePrefsToServer(a, next, onApplied);
        }
    }

    static void showCurveSettingsDialog(BaseActivity a, Runnable onApplied) {
        if (a == null || a.isFinishing()) return;
        new CurveDlg(a, onApplied);
    }

    private static TextView[] addCurveChipRow(
            BaseActivity a, LinearLayout host, String title, String[] labels,
            int activeIdx, int groupId, View.OnClickListener click) {
        host.addView(Ui.label(a, title, 12.5f, Ui.muted(a), true), Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 8, 0, 4));
        LinearLayout row = Ui.row(a);
        TextView[] chips = new TextView[labels.length];
        for (int i = 0; i < labels.length; i++) {
            TextView tv = Ui.oneLine(Ui.label(a, labels[i], 12.5f, Ui.text(a), i == activeIdx));
            tv.setGravity(android.view.Gravity.CENTER);
            tv.setPadding(Ui.dp(a, 10), Ui.dp(a, 6), Ui.dp(a, 10), Ui.dp(a, 6));
            tv.setTag((groupId << 4) | i);
            styleCurveChip(a, tv, i == activeIdx);
            Ui.clickable(tv, click);
            row.addView(tv, Ui.margins(a, 0, Ui.WRAP, i == 0 ? 0 : 6, 0, 0, 0));
            ((LinearLayout.LayoutParams) tv.getLayoutParams()).weight = 1f;
            chips[i] = tv;
        }
        host.addView(row, Ui.lp(Ui.MATCH, Ui.WRAP));
        return chips;
    }

    private static void styleCurveChip(Context c, TextView tv, boolean active) {
        tv.setTextColor(active ? Ui.accent(c) : Ui.text(c));
        tv.setBackground(Ui.rounded(active ? Ui.accentSoft(c) : Ui.codeBg(c), active ? Ui.accent(c) : Ui.border(c), c, 8));
    }

    private static void saveCurvePrefsToServer(
            BaseActivity a, TokenCurveScale.CurvePrefs next, Runnable onApplied) {
        TokenCurveScale.CurvePrefs effective = next == null ? TokenCurveScale.CurvePrefs.DEFAULT : next;
        if (a.api == null || a.session == null || a.session.isReadOnly()) {
            setCurvePrefs(a, effective, true);
            if (onApplied != null) onApplied.run();
            return;
        }
        a.call(() -> a.api.patch("/api/me", new JSONObject().put("prefs",
                new JSONObject().put("token_curve", next == null ? JSONObject.NULL : next.toJson()))),
                ok -> {
                    setCurvePrefs(a, effective, true);
                    if (ok != null) SimpleFeedCache.saveMe(a.session, ok);
                    a.toast(a.getString(R.string.setp_saved));
                    if (onApplied != null) onApplied.run();
                });
    }
}
