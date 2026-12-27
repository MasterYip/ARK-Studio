/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;

import org.json.JSONArray;
import org.json.JSONObject;

import java.io.ByteArrayOutputStream;
import java.io.File;
import java.io.FileInputStream;
import java.io.FileOutputStream;
import java.nio.charset.StandardCharsets;
import java.security.MessageDigest;
import java.util.Collections;
import java.util.HashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.concurrent.Callable;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.TimeUnit;
import java.util.concurrent.TimeoutException;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;

/**
 * Shared stale-while-revalidate (SWR) memory + persistent disk cache, parallel HTTP fetcher, and
 * background tab preloader for Simple Mode ({@code 首页 / 地图 / 会话 / 我的}) so cold starts,
 * project switches, and tab switches paint instantaneously without blocking on network I/O.
 */
final class SimpleFeedCache {
    private static final long TTL_MS = 12_000L;
    private static final long PRELOAD_COOLDOWN_MS = 25_000L;
    private static final int MAX_NEEDS_NEW_FANOUT = 24;
    private static final int MAX_DISK_BYTES = 6 * 1024 * 1024;
    private static final String CACHE_DIR_NAME = "simple_swr";

    private static final AtomicInteger THREAD_SEQ = new AtomicInteger(1);
    private static final AtomicInteger BG_THREAD_SEQ = new AtomicInteger(1);
    private static final AtomicInteger TMP_SEQ = new AtomicInteger(1);
    private static final ExecutorService POOL = Executors.newFixedThreadPool(8, r -> {
        Thread t = new Thread(r, "ark-simple-net-" + THREAD_SEQ.getAndIncrement());
        t.setDaemon(true);
        return t;
    });
    // Dedicated lower-priority pool for disk writes, preloads, and background fanout so interactive UI fetches never queue behind them.
    private static final ExecutorService BG_POOL = Executors.newFixedThreadPool(4, r -> {
        Thread t = new Thread(r, "ark-simple-bg-" + BG_THREAD_SEQ.getAndIncrement());
        t.setDaemon(true);
        t.setPriority(Math.max(Thread.MIN_PRIORITY, Thread.NORM_PRIORITY - 1));
        return t;
    });

    private static final Map<String, Long> PRELOAD_LAST_MS = new HashMap<>();

    private static volatile Context appContext;

    // User-scoped cache (survives working-project switches so cross-project feed & avatar stay warm)
    private static volatile String userScopeKey = "";
    private static volatile long boardAtMs = 0L, feedBoardAtMs = 0L;
    static volatile long boardVersion = 0L;
    private static volatile JSONObject cachedBoard;
    private static volatile JSONObject cachedMe;
    private static volatile JSONObject cachedAllRuns;
    private static volatile List<SimpleFeedModel.ProjectOption> cachedProjects = Collections.emptyList();
    static volatile long localReadVersion = 0L;

    static long localReadVersion() { return localReadVersion; }
    static long boardVersion() { return boardVersion; }
    private static boolean diskBoardHydrated = false;
    private static boolean diskMeHydrated = false;
    private static boolean diskAllRunsHydrated = false;

    // Project-scoped cache (isolated per serverUrl + user + projectId + signedInAt)
    private static volatile String projectScopeKey = "";
    private static volatile long bootAtMs = 0L;
    private static volatile JSONObject cachedBoot;
    private static volatile JSONObject cachedOverview;
    private static volatile JSONObject cachedRuns;
    private static volatile JSONObject cachedMapGraph;
    private static volatile JSONObject cachedMapTopics;
    private static volatile JSONObject cachedMapBranches;
    private static boolean diskBootHydrated = false;
    private static boolean diskOverviewHydrated = false;
    private static boolean diskRunsHydrated = false;
    private static boolean diskMapGraphHydrated = false;
    private static boolean diskMapTopicsHydrated = false;
    private static boolean diskMapBranchesHydrated = false;

    static final long OPTIMISTIC_READ_GRACE_MS = 20_000L;

    static final class ReadTombstone {
        final long atMs;
        final long seenSinceMs;

        ReadTombstone(long atMs, long seenSinceMs) {
            this.atMs = atMs;
            this.seenSinceMs = seenSinceMs;
        }
    }

    static final java.util.concurrent.ConcurrentHashMap<String, ReadTombstone> optimisticReadKeys =
            new java.util.concurrent.ConcurrentHashMap<>();
    static final java.util.concurrent.ConcurrentHashMap<String, Long> optimisticReadSessions =
            new java.util.concurrent.ConcurrentHashMap<>();
    private static volatile long optimisticAllRepliesReadAtMs = 0L;

    /**
     * Lightweight in-memory cache of authoritative resolved authors keyed by {@code projectId + "\n" + UID}
     * so History, Bookmarks, and Detail preview frames can paint the real Agent identity on frame 0
     * instead of flashing a reviewer/human fallback before {@code GET /api/units/{uid}} returns.
     */
    private static final int MAX_UNIT_AUTHOR_CACHE = 512;
    private static final java.util.concurrent.ConcurrentHashMap<String, SimpleFeedModel.AuthorInfo> unitAuthorCache =
            new java.util.concurrent.ConcurrentHashMap<>();

    private static String unitAuthorCacheKey(String projectId, String uid) {
        if (uid == null) return "";
        String cleanUid = uid.trim().toUpperCase(Locale.ROOT);
        if (cleanUid.isEmpty()) return "";
        String cleanPid = projectId == null ? "" : projectId.trim();
        return cleanPid + "\n" + cleanUid;
    }

    static void rememberUnitAuthor(String projectId, String uid, SimpleFeedModel.AuthorInfo info) {
        if (info == null) return;
        if (info.label.isEmpty() && info.sessionId.isEmpty()) return;
        if (SimpleFeedModel.isGenericAgentLabel(info.label)) return;
        String key = unitAuthorCacheKey(projectId, uid);
        if (key.isEmpty()) return;
        if (unitAuthorCache.size() >= MAX_UNIT_AUTHOR_CACHE && !unitAuthorCache.containsKey(key)) {
            unitAuthorCache.clear();
        }
        unitAuthorCache.put(key, info);
    }

    static SimpleFeedModel.AuthorInfo cachedUnitAuthor(String projectId, String uid) {
        String key = unitAuthorCacheKey(projectId, uid);
        if (key.isEmpty()) return null;
        return unitAuthorCache.get(key);
    }

    static void ingestBoardAuthors(JSONObject board) {
        if (board == null) return;
        JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return;
        String[] groupKeys = {"decision", "review", "reply", "question", "assigned"};
        for (int i = 0; i < projects.length(); i++) {
            JSONObject proj = projects.optJSONObject(i);
            if (proj == null) continue;
            String pid = proj.optString("id", "").trim();
            JSONObject groups = proj.optJSONObject("groups");
            if (groups == null) continue;
            for (String gKey : groupKeys) {
                JSONArray arr = groups.optJSONArray(gKey);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject item = arr.optJSONObject(j);
                    if (item == null) continue;
                    String uid = SimpleFeedModel.extractUnitUid(item);
                    if (uid.isEmpty()) continue;
                    SimpleFeedModel.AuthorInfo info = SimpleFeedModel.resolveUnitAuthor(
                            null, null, item, "", "", false);
                    if (info.isAgent && (!info.label.isEmpty() || !info.sessionId.isEmpty())) {
                        rememberUnitAuthor(pid, uid, info);
                    }
                }
            }
        }
    }

    private SimpleFeedCache() {}

    static void init(Context ctx) {
        if (ctx != null) {
            appContext = ctx.getApplicationContext();
            PulseWindowStore.init(appContext);
        }
    }

    static final class Snapshot {
        final JSONObject board;
        final JSONObject boot;
        final JSONObject me;
        final JSONObject overview;

        Snapshot(JSONObject board, JSONObject boot, JSONObject me, JSONObject overview) {
            this.board = board;
            this.boot = boot;
            this.me = me;
            this.overview = overview;
        }
    }

    static final class MapSnapshot {
        final JSONObject graph;
        final JSONObject topics;
        final JSONObject branches;
        final JSONObject boot;

        MapSnapshot(JSONObject graph, JSONObject topics, JSONObject branches, JSONObject boot) {
            this.graph = graph;
            this.topics = topics;
            this.branches = branches;
            this.boot = boot;
        }
    }

    private static String userKeyOf(AccountSession s) {
        if (s == null) return "";
        return s.serverUrl + "\n" + s.user + "\n" + s.signedInAt;
    }

    private static String projectKeyOf(AccountSession s) {
        if (s == null) return "";
        return s.serverUrl + "\n" + s.user + "\n" + s.projectId + "\n" + s.signedInAt;
    }

    private static String preloadKeyOf(AccountSession s) {
        if (s == null) return "";
        return s.serverUrl + "\n" + s.user + "\n" + s.projectId + "\n" + s.signedInAt;
    }

    static synchronized void invalidate() {
        boardAtMs = 0L; feedBoardAtMs = 0L; boardVersion++; bootAtMs = 0L;
        cachedBoard = null;
        cachedBoot = null;
        cachedMe = null;
        cachedAllRuns = null;
        cachedProjects = Collections.emptyList();
        cachedOverview = null;
        cachedRuns = null;
        optimisticReadKeys.clear();
        optimisticReadSessions.clear();
        optimisticAllRepliesReadAtMs = 0L;
        unitAuthorCache.clear(); FeedMediaHydrator.clearAll();
        cachedMapGraph = null;
        cachedMapTopics = null;
        cachedMapBranches = null;
        diskBoardHydrated = false;
        diskMeHydrated = false;
        diskAllRunsHydrated = false;
        diskBootHydrated = false;
        diskOverviewHydrated = false;
        diskRunsHydrated = false;
        diskMapGraphHydrated = false;
        diskMapTopicsHydrated = false;
        diskMapBranchesHydrated = false;
        synchronized (PRELOAD_LAST_MS) {
            PRELOAD_LAST_MS.clear();
        }
    }

    /**
     * Lock-free, zero-I/O RAM-only peek safe to call on the main UI thread (0.00ms).
     * Never blocks on disk reads or background fetch synchronization.
     */
    static Snapshot peekFast(AccountSession s) {
        if (s == null) return null;
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        JSONObject b = uk.equals(userScopeKey) ? cachedBoard : null;
        JSONObject m = uk.equals(userScopeKey) ? cachedMe : null;
        JSONObject bt = pk.equals(projectScopeKey) ? cachedBoot : null;
        JSONObject ov = pk.equals(projectScopeKey) ? cachedOverview : null;
        if (b == null && bt == null) return null;
        return new Snapshot(b, bt, m, ov);
    }

    /** Hydrates disk cache asynchronously on the background pool so the main thread never touches disk. */
    static void warmDiskAsync(Context ctx, AccountSession s, Runnable onReady) {
        init(ctx);
        if (s == null) return;
        BG_POOL.execute(() -> {
            Snapshot snap = peek(s);
            if (snap != null && onReady != null) {
                com.masteryip.arkstudio.ui.Async.main().post(onReady);
            }
        });
    }

    static Snapshot peek(Context ctx, AccountSession s) {
        init(ctx);
        return peek(s);
    }

    static Snapshot peek(AccountSession s) {
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        if (uk.isEmpty() || pk.isEmpty()) return null;
        boolean needBoard;
        boolean needMe;
        boolean needBoot;
        boolean needOverview;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            ensureProjectScopeLocked(pk, false, false, false);
            needBoard = appContext != null && !diskBoardHydrated && cachedBoard == null;
            needMe = appContext != null && !diskMeHydrated && cachedMe == null;
            needBoot = appContext != null && !diskBootHydrated && cachedBoot == null;
            needOverview = appContext != null && !diskOverviewHydrated && cachedOverview == null;
        }
        // Perform all disk reads & JSON parsing OUTSIDE the monitor so the UI thread never stalls on lock contention.
        JSONObject diskBoard = needBoard ? readJson(userFile(uk, "board.json")) : null;
        List<SimpleFeedModel.ProjectOption> diskProjects = diskBoard != null
                ? SimpleFeedModel.extractPendingProjects(diskBoard, SimpleFeedModel.parseBoard(diskBoard))
                : null;
        JSONObject diskMe = needMe ? readJson(userFile(uk, "me.json")) : null;
        JSONObject diskBoot = needBoot ? readJson(projectFile(pk, "boot.json")) : null;
        JSONObject diskOv = needOverview ? readJson(projectFile(pk, "overview.json")) : null;

        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            ensureProjectScopeLocked(pk, false, false, false);
            if (needBoard) {
                diskBoardHydrated = true;
                if (cachedBoard == null && diskBoard != null) {
                    cachedBoard = diskBoard;
                    ingestBoardAuthors(diskBoard);
                    if (diskProjects != null && !diskProjects.isEmpty()) cachedProjects = diskProjects;
                }
            }
            if (needMe) {
                diskMeHydrated = true;
                if (cachedMe == null && diskMe != null) {
                    cachedMe = diskMe;
                    UserDirectoryCache.ingestMe(s, diskMe); PulseWindowStore.applyFromMe(appContext, diskMe);
                }
            }
            if (needBoot) {
                diskBootHydrated = true;
                if (cachedBoot == null && diskBoot != null) {
                    cachedBoot = diskBoot;
                    UserDirectoryCache.ingestBootstrap(s, diskBoot);
                }
            }
            if (needOverview) {
                diskOverviewHydrated = true;
                if (cachedOverview == null && diskOv != null) cachedOverview = diskOv;
            }
            if (cachedBoard == null && cachedBoot == null) return null;
            return new Snapshot(cachedBoard, cachedBoot, cachedMe, cachedOverview);
        }
    }

    static boolean isFresh(AccountSession s) {
        String uk = userKeyOf(s);
        return !uk.isEmpty() && uk.equals(userScopeKey) && cachedBoard != null && (System.currentTimeMillis() - boardAtMs) < TTL_MS;
    }
    static boolean isFreshForFeed(AccountSession s) {
        String uk = userKeyOf(s);
        return !uk.isEmpty() && uk.equals(userScopeKey) && cachedBoard != null && (System.currentTimeMillis() - feedBoardAtMs) < TTL_MS;
    }

    /** Lock-free RAM-only runs peek safe on the UI thread (0.00ms). */
    static JSONObject peekRunsFast(AccountSession s) {
        if (s == null) return null;
        String pk = projectKeyOf(s);
        if (pk.isEmpty() || !pk.equals(projectScopeKey)) return null;
        return cachedRuns;
    }

    static synchronized JSONObject peekRuns(AccountSession s) {
        String pk = projectKeyOf(s);
        if (pk.isEmpty()) return null;
        ensureProjectScopeLocked(pk, false, true, false);
        return cachedRuns;
    }

    static void saveRuns(AccountSession s, JSONObject runs) {
        if (s == null || runs == null) return;
        String pk = projectKeyOf(s);
        if (pk.isEmpty()) return;
        synchronized (SimpleFeedCache.class) {
            ensureProjectScopeLocked(pk, false, false, false);
            cachedRuns = runs;
            diskRunsHydrated = true;
        }
        writeJsonAsync(projectFile(pk, "runs.json"), runs);
    }

    /** Lock-free RAM-only all-projects runs peek safe on the UI thread (0.00ms). */
    static JSONObject peekAllRunsFast(AccountSession s) {
        if (s == null) return null;
        String uk = userKeyOf(s);
        if (uk.isEmpty() || !uk.equals(userScopeKey)) return null;
        return cachedAllRuns;
    }

    static void saveAllRuns(AccountSession s, JSONObject runs) {
        if (s == null || runs == null) return;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            cachedAllRuns = runs;
            diskAllRunsHydrated = true;
        }
        writeJsonAsync(userFile(uk, "all_runs.json"), runs);
    }

    /** Lock-free RAM-only map snapshot peek safe on the UI thread (0.00ms). */
    static MapSnapshot peekMapFast(AccountSession s) {
        if (s == null) return null;
        String pk = projectKeyOf(s);
        if (pk.isEmpty() || !pk.equals(projectScopeKey)) return null;
        JSONObject g = cachedMapGraph;
        if (g == null) return null;
        return new MapSnapshot(g, cachedMapTopics, cachedMapBranches, cachedBoot);
    }

    /** Hydrates map disk cache asynchronously on the background pool so switching to Map never blocks UI. */
    static void warmMapDiskAsync(Context ctx, AccountSession s, Consumer<MapSnapshot> onReady) {
        init(ctx);
        if (s == null || onReady == null) return;
        BG_POOL.execute(() -> {
            MapSnapshot snap = peekMap(s);
            if (snap != null) {
                Async.main().post(() -> onReady.accept(snap));
            }
        });
    }

    static MapSnapshot peekMap(AccountSession s) {
        String pk = projectKeyOf(s);
        if (pk.isEmpty()) return null;
        boolean needGraph;
        boolean needTopics;
        boolean needBranches;
        boolean needBoot;
        synchronized (SimpleFeedCache.class) {
            ensureProjectScopeLocked(pk, false, false, false);
            needGraph = appContext != null && !diskMapGraphHydrated && cachedMapGraph == null;
            needTopics = appContext != null && !diskMapTopicsHydrated && cachedMapTopics == null;
            needBranches = appContext != null && !diskMapBranchesHydrated && cachedMapBranches == null;
            needBoot = appContext != null && !diskBootHydrated && cachedBoot == null;
        }
        JSONObject dGraph = needGraph ? readJson(projectFile(pk, "map_graph.json")) : null;
        JSONObject dTopics = needTopics ? readJson(projectFile(pk, "map_topics.json")) : null;
        JSONObject dBranches = needBranches ? readJson(projectFile(pk, "map_branches.json")) : null;
        JSONObject dBoot = needBoot ? readJson(projectFile(pk, "boot.json")) : null;
        synchronized (SimpleFeedCache.class) {
            ensureProjectScopeLocked(pk, false, false, false);
            if (needGraph) {
                diskMapGraphHydrated = true;
                if (cachedMapGraph == null && dGraph != null) cachedMapGraph = dGraph;
            }
            if (needTopics) {
                diskMapTopicsHydrated = true;
                if (cachedMapTopics == null && dTopics != null) cachedMapTopics = dTopics;
            }
            if (needBranches) {
                diskMapBranchesHydrated = true;
                if (cachedMapBranches == null && dBranches != null) cachedMapBranches = dBranches;
            }
            if (needBoot) {
                diskBootHydrated = true;
                if (cachedBoot == null && dBoot != null) cachedBoot = dBoot;
            }
            if (cachedMapGraph == null) return null;
            return new MapSnapshot(cachedMapGraph, cachedMapTopics, cachedMapBranches, cachedBoot);
        }
    }

    static void saveMap(AccountSession s, JSONObject graph, JSONObject topics, JSONObject branches) {
        if (s == null) return;
        String pk = projectKeyOf(s);
        if (pk.isEmpty()) return;
        synchronized (SimpleFeedCache.class) {
            ensureProjectScopeLocked(pk, false, false, false);
            if (graph != null) {
                cachedMapGraph = graph;
                diskMapGraphHydrated = true;
            }
            if (topics != null) {
                cachedMapTopics = topics;
                diskMapTopicsHydrated = true;
            }
            if (branches != null) {
                cachedMapBranches = branches;
                diskMapBranchesHydrated = true;
            }
        }
        if (graph != null) writeJsonAsync(projectFile(pk, "map_graph.json"), graph);
        if (topics != null) writeJsonAsync(projectFile(pk, "map_topics.json"), topics);
        if (branches != null) writeJsonAsync(projectFile(pk, "map_branches.json"), branches);
    }

    static void saveMe(AccountSession s, JSONObject me) {
        if (s == null || me == null) return;
        com.masteryip.arkstudio.ui.ArkTheme.applyFromMe(me); PulseWindowStore.applyFromMe(appContext, me);
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            cachedMe = me;
            diskMeHydrated = true;
        }
        UserDirectoryCache.ingestMe(s, me);
        writeJsonAsync(userFile(uk, "me.json"), me);
    }

    /** Lock-free RAM-only profile peek safe on the UI thread (0.00ms). */
    static JSONObject peekMeProfileFast(AccountSession s) {
        if (s == null) return null;
        String uk = userKeyOf(s);
        if (uk.isEmpty() || !uk.equals(userScopeKey)) return null;
        JSONObject m = cachedMe;
        return m == null ? null : m.optJSONObject("profile");
    }

    static JSONObject peekMeProfile(AccountSession s) {
        JSONObject fast = peekMeProfileFast(s);
        if (fast != null) return fast;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return null;
        boolean needMe;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            needMe = appContext != null && !diskMeHydrated && cachedMe == null;
        }
        JSONObject diskMe = needMe ? readJson(userFile(uk, "me.json")) : null;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            if (needMe) {
                diskMeHydrated = true;
                if (cachedMe == null && diskMe != null) cachedMe = diskMe;
            }
            return cachedMe == null ? null : cachedMe.optJSONObject("profile");
        }
    }

    static List<SimpleFeedModel.ProjectOption> knownProjects(AccountSession s) {
        if (s == null) return Collections.emptyList();
        String uk = userKeyOf(s);
        if (!uk.isEmpty() && uk.equals(userScopeKey)) {
            List<SimpleFeedModel.ProjectOption> memo = cachedProjects;
            if (memo != null && !memo.isEmpty()) return memo;
        }
        Snapshot snap = peekFast(s);
        if (snap == null || snap.board == null) return Collections.emptyList();
        List<SimpleFeedModel.ProjectOption> list = SimpleFeedModel.extractPendingProjects(
                snap.board, SimpleFeedModel.parseBoard(snap.board));
        if (list != null && !list.isEmpty() && uk.equals(userScopeKey)) {
            cachedProjects = list;
        }
        return list == null ? Collections.emptyList() : list;
    }

    /**
     * Fetches the multi-project list asynchronously (preferring {@code /api/me/board}, falling back
     * to {@code /api/projects}) so the Quick Menu project filter never collapses to 1 project.
     */
    static List<SimpleFeedModel.ProjectOption> fetchKnownProjects(ArkClient api, AccountSession session) {
        if (api == null || session == null) return Collections.emptyList();
        final String uk = userKeyOf(session);
        final ArkClient bounded = api.copyWithTimeouts(8000, 20000);
        try {
            JSONObject board = bounded.get("/api/me/board");
            if (board != null) {
                overlayNeedsNewFromServer(bounded, board);
                applyOptimisticReadOverlay(board);
                List<SimpleFeedModel.ProjectOption> list = SimpleFeedModel.extractPendingProjects(
                        board, SimpleFeedModel.parseBoard(board));
                synchronized (SimpleFeedCache.class) {
                    ensureUserScopeLocked(uk, false, false);
                    cachedBoard = board;
                    ingestBoardAuthors(board);
                    boardAtMs = System.currentTimeMillis(); boardVersion++;
                    diskBoardHydrated = true;
                    if (list != null && !list.isEmpty()) cachedProjects = list;
                }
                writeJsonAsync(userFile(uk, "board.json"), board);
                if (list != null && !list.isEmpty()) return list;
            }
        } catch (Throwable ignored) {}
        try {
            JSONObject res = bounded.get("/api/projects");
            org.json.JSONArray arr = res == null ? null : res.optJSONArray("projects");
            if (arr != null && arr.length() > 0) {
                List<SimpleFeedModel.ProjectOption> out = new java.util.ArrayList<>(arr.length());
                for (int i = 0; i < arr.length(); i++) {
                    JSONObject p = arr.optJSONObject(i);
                    if (p == null) continue;
                    String id = p.optString("id", "").trim();
                    if (id.isEmpty()) continue;
                    String name = p.optString("name", "").trim();
                    out.add(new SimpleFeedModel.ProjectOption(id, name.isEmpty() ? id : name, 0, 0, 0));
                }
                if (!out.isEmpty()) {
                    synchronized (SimpleFeedCache.class) {
                        if (uk.equals(userScopeKey) && (cachedProjects == null || cachedProjects.size() < out.size())) {
                            cachedProjects = out;
                        }
                    }
                    return out;
                }
            }
        } catch (Throwable ignored) {}
        return knownProjects(session);
    }

    /**
     * Resolves all active (non-archived) projects accessible by the signed-in user as an ordered
     * {@code projectId -> projectName} map, suitable for cross-project "All projects" aggregation.
     */
    static java.util.LinkedHashMap<String, String> resolveActiveProjects(
            ArkClient client, AccountSession session) throws ApiException {
        java.util.LinkedHashMap<String, String> projMap = new java.util.LinkedHashMap<>();
        if (session != null && !session.projectId.isEmpty()) {
            projMap.put(session.projectId,
                    session.projectName.isEmpty() ? session.projectId : session.projectName);
        }
        if (client != null) {
            try {
                JSONObject res = client.copyWithTimeouts(4000, 8000).get("/api/projects");
                org.json.JSONArray arr = res == null ? null : res.optJSONArray("projects");
                for (int i = 0; arr != null && i < arr.length(); i++) {
                    JSONObject p = arr.optJSONObject(i);
                    if (p == null || p.optBoolean("archived", false)) continue;
                    String id = p.optString("id", "").trim();
                    if (id.isEmpty()) continue;
                    String name = p.optString("name", "").trim();
                    projMap.put(id, name.isEmpty() ? id : name);
                }
            } catch (ApiException err) {
                if (err.isSignedOut()) throw err;
            }
        }
        for (SimpleFeedModel.ProjectOption opt : knownProjects(session)) {
            if (opt != null && !opt.id.isEmpty() && !projMap.containsKey(opt.id)) {
                projMap.put(opt.id, opt.name.isEmpty() ? opt.id : opt.name);
            }
        }
        return projMap;
    }

    /** Runs board + bootstrap (+ optional me/overview) concurrently on an 8-thread pool. */
    static Snapshot fetchParallel(ArkClient api, AccountSession session, boolean forceFresh,
                                  boolean includeMe, boolean includeOverview) throws Exception {
        final String uk = userKeyOf(session);
        final String pk = projectKeyOf(session);
        final ArkClient bounded = api.copyWithTimeouts(8000, 25000);
        final String pulseScope = PulseWindowStore.currentScope(appContext);
        final String boardPath = PulseWindowStore.boardPath(forceFresh, pulseScope);
        Future<JSONObject> boardFut = POOL.submit(() -> forceFresh ? bounded.getFresh(boardPath) : bounded.get(boardPath));
        Future<JSONObject> bootFut = POOL.submit(() -> forceFresh ? bounded.getFresh("/api/bootstrap") : bounded.get("/api/bootstrap"));
        Future<JSONObject> meFut = includeMe ? POOL.submit(() -> bounded.get("/api/me")) : null;
        Future<JSONObject> ovFut = includeOverview
                ? POOL.submit(() -> bounded.get(PulseWindowStore.overviewPath(32, pulseScope))) : null;

        ApiException authError = null;
        ApiException firstError = null;
        JSONObject board = null;
        JSONObject boot = null;
        JSONObject me = null;
        JSONObject overview = null;

        final long deadlineNs = System.nanoTime() + TimeUnit.SECONDS.toNanos(30);
        try {
            board = boardFut.get(remainingMs(deadlineNs), TimeUnit.MILLISECONDS);
        } catch (TimeoutException ignored) {
            boardFut.cancel(true);
        } catch (ExecutionException e) {
            ApiException ae = unwrap(e);
            if (ae != null && ae.isSignedOut()) authError = ae;
            else if (firstError == null) firstError = ae;
        }
        try {
            boot = bootFut.get(remainingMs(deadlineNs), TimeUnit.MILLISECONDS);
        } catch (TimeoutException ignored) {
            bootFut.cancel(true);
        } catch (ExecutionException e) {
            ApiException ae = unwrap(e);
            if (ae != null && ae.isSignedOut()) authError = ae;
            else if (firstError == null) firstError = ae;
        }
        if (meFut != null) {
            try {
                me = meFut.get(remainingMs(deadlineNs), TimeUnit.MILLISECONDS);
            } catch (TimeoutException ignored) {
                meFut.cancel(true);
            } catch (ExecutionException e) {
                ApiException ae = unwrap(e);
                if (ae != null && ae.isSignedOut()) authError = ae;
            }
        }
        if (ovFut != null) {
            try {
                overview = ovFut.get(remainingMs(deadlineNs), TimeUnit.MILLISECONDS);
            } catch (TimeoutException ignored) {
                ovFut.cancel(true);
            } catch (ExecutionException e) {
                ApiException ae = unwrap(e);
                if (ae != null && ae.isSignedOut()) authError = ae;
            }
        }

        if (authError != null) throw authError;
        if (forceFresh && board == null && firstError != null) throw firstError;
        if (board == null && boot == null && firstError != null) throw firstError;
        if (board != null) {
            overlayNeedsNewFromServer(bounded, board, forceFresh);
            applyOptimisticReadOverlay(board);
        }
        List<SimpleFeedModel.ProjectOption> extractedProjects = board != null
                ? SimpleFeedModel.extractPendingProjects(board, SimpleFeedModel.parseBoard(board))
                : null;

        Snapshot result;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            ensureProjectScopeLocked(pk, false, false, false);
            long now = System.currentTimeMillis();
            if (board != null) {
                cachedBoard = board;
                ingestBoardAuthors(board);
                boardAtMs = now; feedBoardAtMs = now; boardVersion++;
                diskBoardHydrated = true;
                if (extractedProjects != null && !extractedProjects.isEmpty()) {
                    cachedProjects = extractedProjects;
                }
            }
            if (me != null) {
                cachedMe = me;
                diskMeHydrated = true;
                UserDirectoryCache.ingestMe(session, me); PulseWindowStore.applyFromMe(appContext, me);
            }
            if (boot != null) {
                cachedBoot = boot;
                bootAtMs = now;
                diskBootHydrated = true;
                UserDirectoryCache.ingestBootstrap(session, boot);
            }
            if (overview != null) {
                cachedOverview = overview;
                diskOverviewHydrated = true;
            }
            result = new Snapshot(cachedBoard, cachedBoot, cachedMe, cachedOverview);
        }

        if (board != null) writeJsonAsync(userFile(uk, "board.json"), board);
        if (me != null) writeJsonAsync(userFile(uk, "me.json"), me);
        if (boot != null) writeJsonAsync(projectFile(pk, "boot.json"), boot);
        if (overview != null) writeJsonAsync(projectFile(pk, "overview.json"), overview);
        return result;
    }

    /**
     * Best-effort parallel background preloader for Simple Mode tabs ({@code 我的}, {@code 会话},
     * {@code 地图}), deduplicated by a 25s cooldown per {@code (serverUrl, user, projectId)}.
     */
    static void preloadSimpleTabs(Context ctx, ArkClient api, AccountSession session,
                                  Consumer<JSONObject> onMeProfile) {
        init(ctx);
        if (api == null || session == null) return;
        final String uk = userKeyOf(session);
        final String pk = projectKeyOf(session);
        final String cooldownKey = preloadKeyOf(session);
        if (uk.isEmpty() || pk.isEmpty()) return;

        long now = System.currentTimeMillis();
        synchronized (PRELOAD_LAST_MS) {
            Long last = PRELOAD_LAST_MS.get(cooldownKey);
            if (last != null && (now - last) < PRELOAD_COOLDOWN_MS) {
                return;
            }
            PRELOAD_LAST_MS.put(cooldownKey, now);
        }

        final ArkClient bounded = api.copyWithTimeouts(6000, 12000);

        // 1. User profile (/api/me)
        BG_POOL.execute(() -> {
            try {
                JSONObject me = bounded.get("/api/me");
                if (me == null) return;
                synchronized (SimpleFeedCache.class) {
                    if (userScopeKey.isEmpty() || uk.equals(userScopeKey)) {
                        ensureUserScopeLocked(uk, false, false);
                        cachedMe = me;
                        diskMeHydrated = true;
                    }
                }
                writeJsonAsync(userFile(uk, "me.json"), me); PulseWindowStore.applyFromMe(appContext, me);
                if (onMeProfile != null) {
                    JSONObject profile = me.optJSONObject("profile");
                    if (profile != null) {
                        Async.main().post(() -> onMeProfile.accept(profile));
                    }
                }
            } catch (Throwable ignored) {}
        });

        // 2. Project overview (/api/project/overview?graph_limit=32&pulse_window=...)
        BG_POOL.execute(() -> {
            try {
                JSONObject overview = bounded.get(PulseWindowStore.overviewPath(32, PulseWindowStore.currentScope(appContext)));
                if (overview == null) return;
                synchronized (SimpleFeedCache.class) {
                    if (projectScopeKey.isEmpty() || pk.equals(projectScopeKey)) {
                        ensureProjectScopeLocked(pk, false, false, false);
                        cachedOverview = overview;
                        diskOverviewHydrated = true;
                    }
                }
                writeJsonAsync(projectFile(pk, "overview.json"), overview);
            } catch (Throwable ignored) {}
        });

        // 3. Agent sessions + external conversations
        BG_POOL.execute(() -> {
            try {
                JSONObject runs = bounded.get("/api/agent-sessions");
                if (runs == null) return;
                try {
                    JSONObject conv = bounded.get("/api/agent-conversations");
                    if (conv != null) {
                        runs.put("conversations", conv.optJSONArray("conversations"));
                    }
                } catch (Throwable ignored) {}
                synchronized (SimpleFeedCache.class) {
                    if (projectScopeKey.isEmpty() || pk.equals(projectScopeKey)) {
                        ensureProjectScopeLocked(pk, false, false, false);
                        cachedRuns = runs;
                        diskRunsHydrated = true;
                    }
                }
                writeJsonAsync(projectFile(pk, "runs.json"), runs);
            } catch (Throwable ignored) {}
        });

        // 4. Map graph snapshot + topics + branches
        BG_POOL.execute(() -> {
            try {
                JSONObject graph = bounded.get("/api/graph/snapshot?bodies=0");
                if (graph == null) return;
                JSONObject topics = null;
                JSONObject branches = null;
                try {
                    topics = bounded.get("/api/topics");
                } catch (Throwable ignored) {}
                try {
                    branches = bounded.get("/api/project/branches");
                } catch (Throwable ignored) {}
                synchronized (SimpleFeedCache.class) {
                    if (projectScopeKey.isEmpty() || pk.equals(projectScopeKey)) {
                        ensureProjectScopeLocked(pk, false, false, false);
                        cachedMapGraph = graph;
                        diskMapGraphHydrated = true;
                        if (topics != null) {
                            cachedMapTopics = topics;
                            diskMapTopicsHydrated = true;
                        }
                        if (branches != null) {
                            cachedMapBranches = branches;
                            diskMapBranchesHydrated = true;
                        }
                    }
                }
                writeJsonAsync(projectFile(pk, "map_graph.json"), graph);
                if (topics != null) writeJsonAsync(projectFile(pk, "map_topics.json"), topics);
                if (branches != null) writeJsonAsync(projectFile(pk, "map_branches.json"), branches);
            } catch (Throwable ignored) {}
        });
    }

    /** Optimistically clears unread state for matching reply/mention items in the cached board JSON. */
    static void recordOptimisticReadKey(String key) {
        recordOptimisticReadKey(key, "");
    }

    static void recordOptimisticReadKey(String key, String seenSinceIso) {
        if (key == null) return;
        String k = key.trim();
        if (k.isEmpty()) return;
        long sinceMs = SimpleFeedModel.parseTimestampMs(seenSinceIso);
        optimisticReadKeys.put(k, new ReadTombstone(System.currentTimeMillis(), sinceMs));
    }

    /** Removes any recent optimistic-read tombstone when the user explicitly marks an item unread. */
    static void clearOptimisticReadKey(String key) {
        if (key == null) return;
        String k = key.trim();
        if (k.isEmpty()) return;
        optimisticReadKeys.remove(k);
        if (k.startsWith("u:")) optimisticReadKeys.remove(k.substring(2));
        else if (k.startsWith("rg:")) optimisticReadKeys.remove(k.substring(3));
        else {
            optimisticReadKeys.remove("u:" + k);
            optimisticReadKeys.remove("rg:" + k);
        }
    }

    /**
     * Aligns mobile unread state 1:1 with Desktop Web {@code Needs you} ({@code GET /api/needs/new}):
     * fetches each project's live {@code new_keys} in parallel via {@code X-ARK-Project} and updates
     * {@code review}/{@code decision} items' {@code new} flags using {@code cardUnseen(cardKeys, new_keys)},
     * then recomputes {@code counts.new} and {@code totals.new}.
     */
    static void overlayNeedsNewFromServer(ArkClient api, JSONObject board) {
        overlayNeedsNewFromServer(api, board, false);
    }

    static void overlayNeedsNewFromServer(ArkClient api, JSONObject board, boolean forceFresh) {
        if (api == null || board == null) return;
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null || projects.length() == 0) return;

        ArkClient fast = api.copyWithTimeouts(3000, 5000);
        List<String> pids = new java.util.ArrayList<>();
        // Prioritize projects that actually contain pending review/decision cards so no pending project
        // is skipped when total projects exceed MAX_NEEDS_NEW_FANOUT.
        for (int i = 0; i < projects.length() && pids.size() < MAX_NEEDS_NEW_FANOUT; i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            String pid = p.optString("id", "").trim();
            if (pid.isEmpty()) continue;
            JSONObject groups = p.optJSONObject("groups");
            org.json.JSONArray rev = groups == null ? null : groups.optJSONArray("review");
            org.json.JSONArray dec = groups == null ? null : groups.optJSONArray("decision");
            if ((rev != null && rev.length() > 0) || (dec != null && dec.length() > 0)) {
                pids.add(pid);
            }
        }
        if (pids.isEmpty()) return;

        Map<String, Future<JSONObject>> futures = new HashMap<>(pids.size());
        for (String pid : pids) {
            futures.put(pid, submitBackground(() -> {
                try {
                    ArkClient sc = fast.forProject(pid);
                    return forceFresh ? sc.getFresh("/api/needs/new") : sc.get("/api/needs/new");
                } catch (Exception ignored) {
                    return null;
                }
            }));
        }

        boolean anyApplied = false;
        final long deadlineNs = System.nanoTime() + TimeUnit.SECONDS.toNanos(10);
        for (Map.Entry<String, Future<JSONObject>> e : futures.entrySet()) {
            JSONObject resp = null;
            try {
                resp = e.getValue().get(remainingMs(deadlineNs), TimeUnit.MILLISECONDS);
            } catch (TimeoutException ignored) {
                e.getValue().cancel(true);
            } catch (Exception ignored) {}
            if (resp != null && applyNeedsNewForProject(board, e.getKey(), resp)) {
                anyApplied = true;
            }
        }
        if (anyApplied) {
            recomputeBoardNewCounts(board);
        }
    }

    /** Applies a single project's {@code GET /api/needs/new} response ({@code new_keys}) onto {@code board}. */
    static boolean applyNeedsNewForProject(JSONObject board, String projectId, JSONObject needsNewResp) {
        if (board == null || projectId == null || projectId.isEmpty() || needsNewResp == null) return false;
        org.json.JSONArray rawNewKeys = needsNewResp.optJSONArray("new_keys");
        if (rawNewKeys == null) return false;
        java.util.Set<String> newKeys = new java.util.HashSet<>();
        for (int i = 0; i < rawNewKeys.length(); i++) {
            String k = rawNewKeys.optString(i, "").trim();
            if (!k.isEmpty()) newKeys.add(k);
        }
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return false;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null || !projectId.equals(p.optString("id", "").trim())) continue;
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) return false;
            String[] needsGroups = {"review", "decision"};
            for (String gk : needsGroups) {
                org.json.JSONArray arr = groups.optJSONArray(gk);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject it = arr.optJSONObject(j);
                    if (it == null) continue;
                    boolean unseen = cardMatchesAnyKey(it, newKeys);
                    try {
                        it.put("new", unseen);
                        it.put("unread", unseen);
                    } catch (org.json.JSONException ignored) {}
                }
            }
            return true;
        }
        return false;
    }

    private static boolean cardMatchesAnyKey(JSONObject item, java.util.Set<String> newKeys) {
        if (item == null || newKeys.isEmpty()) return false;
        String k = item.optString("key", "").trim();
        if (!k.isEmpty() && newKeys.contains(k)) return true;
        org.json.JSONArray keysArr = item.optJSONArray("keys");
        for (int i = 0; keysArr != null && i < keysArr.length(); i++) {
            String mk = keysArr.optString(i, "").trim();
            if (!mk.isEmpty() && newKeys.contains(mk)) return true;
        }
        String uid = item.optString("uid", "").trim();
        if (!uid.isEmpty()) {
            if (newKeys.contains("u:" + uid) || newKeys.contains("rg:" + uid)) return true;
        }
        org.json.JSONArray members = item.optJSONArray("members");
        for (int i = 0; members != null && i < members.length(); i++) {
            JSONObject m = members.optJSONObject(i);
            if (m == null) continue;
            String mk = m.optString("key", "").trim();
            if (!mk.isEmpty() && newKeys.contains(mk)) return true;
            String muid = m.optString("uid", "").trim();
            if (!muid.isEmpty() && newKeys.contains("u:" + muid)) return true;
        }
        return false;
    }

    private static void recomputeBoardNewCounts(JSONObject board) {
        if (board == null) return;
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return;
        String[] allGroups = {"review", "decision", "reply", "question", "assigned", "session"};
        int grandNew = 0;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            int projNew = 0;
            for (String g : allGroups) {
                org.json.JSONArray arr = groups.optJSONArray(g);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject it = arr.optJSONObject(j);
                    if (it != null && (it.optBoolean("new", false) || it.optBoolean("unread", false))) {
                        projNew++;
                    }
                }
            }
            grandNew += projNew;
            JSONObject counts = p.optJSONObject("counts");
            if (counts != null) {
                try { counts.put("new", projNew); } catch (org.json.JSONException ignored) {}
            }
        }
        JSONObject totals = board.optJSONObject("totals");
        if (totals != null) {
            try { totals.put("new", grandNew); } catch (org.json.JSONException ignored) {}
        }
    }

    static void recordOptimisticReadSession(String sessionId) {
        if (sessionId == null) return;
        String s = sessionId.trim();
        if (!s.isEmpty()) optimisticReadSessions.put(s, System.currentTimeMillis());
    }

    static boolean isOptimisticallyReadSession(String sessionId) {
        if (sessionId == null || sessionId.trim().isEmpty()) return false;
        Long at = optimisticReadSessions.get(sessionId.trim());
        if (at == null) return false;
        if (System.currentTimeMillis() - at > OPTIMISTIC_READ_GRACE_MS) {
            optimisticReadSessions.remove(sessionId.trim());
            return false;
        }
        return true;
    }

    /**
     * Applies recent local optimistic read tombstones onto a freshly fetched {@code /api/me/board}
     * payload so an in-flight or 4s-cached server response never resurrects a red badge that the
     * user just cleared.
     */
    static void applyOptimisticReadOverlay(JSONObject board) {
        if (board == null) return;
        long now = System.currentTimeMillis();
        boolean allReplies = optimisticAllRepliesReadAtMs > 0L
                && (now - optimisticAllRepliesReadAtMs) < OPTIMISTIC_READ_GRACE_MS;
        Map<String, ReadTombstone> activeKeys = new HashMap<>();
        Map<String, ReadTombstone> activeUids = new HashMap<>();
        for (java.util.Map.Entry<String, ReadTombstone> e : optimisticReadKeys.entrySet()) {
            ReadTombstone ts = e.getValue();
            if (ts == null || now - ts.atMs > OPTIMISTIC_READ_GRACE_MS) {
                optimisticReadKeys.remove(e.getKey());
            } else {
                String k = e.getKey();
                activeKeys.put(k, ts);
                if (k.startsWith("u:") && k.length() > 2) activeUids.put(k.substring(2), ts);
                else if (k.startsWith("a:") && k.length() > 2) activeUids.put(k.substring(2), ts);
                else if (k.startsWith("rg:") && k.length() > 3) activeUids.put(k.substring(3), ts);
            }
        }
        java.util.LinkedHashSet<String> activeSessions = new java.util.LinkedHashSet<>();
        for (java.util.Map.Entry<String, Long> e : optimisticReadSessions.entrySet()) {
            if (now - e.getValue() > OPTIMISTIC_READ_GRACE_MS) {
                optimisticReadSessions.remove(e.getKey());
            } else {
                activeSessions.add(e.getKey());
            }
        }
        if (!allReplies && activeKeys.isEmpty() && activeUids.isEmpty() && activeSessions.isEmpty()) return;

        if (allReplies) {
            mutateBoardRepliesRead(board, "", null, null, true);
        }
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return;
        String[] allGroups = {"review", "decision", "reply", "question", "assigned", "session"};
        boolean anyCleared = false;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            for (String g : allGroups) {
                org.json.JSONArray arr = groups.optJSONArray(g);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject it = arr.optJSONObject(j);
                    if (it == null) continue;
                    if (!it.optBoolean("new", false) && !it.optBoolean("unread", false)) continue;
                    ReadTombstone matched = null;
                    String matchedKey = null;
                    String k = it.optString("key", "").trim();
                    String uid = it.optString("uid", "").trim();
                    String id = it.optString("id", "").trim();
                    if (!k.isEmpty() && activeKeys.containsKey(k)) {
                        matched = activeKeys.get(k);
                        matchedKey = k;
                    } else if (!uid.isEmpty()) {
                        if (activeUids.containsKey(uid)) {
                            matched = activeUids.get(uid);
                            matchedKey = uid.startsWith("RG-") ? ("rg:" + uid) : ("u:" + uid);
                        } else if (activeKeys.containsKey("u:" + uid)) {
                            matched = activeKeys.get("u:" + uid);
                            matchedKey = "u:" + uid;
                        } else if (activeKeys.containsKey("rg:" + uid)) {
                            matched = activeKeys.get("rg:" + uid);
                            matchedKey = "rg:" + uid;
                        }
                    } else if (!id.isEmpty() && ("session".equals(g) ? activeSessions.contains(id)
                            : (activeUids.containsKey(id) || activeKeys.containsKey("rg:" + id)))) {
                        matched = "session".equals(g) ? new ReadTombstone(now, 0L)
                                : (activeUids.containsKey(id) ? activeUids.get(id) : activeKeys.get("rg:" + id));
                        if (!"session".equals(g)) matchedKey = id.startsWith("RG-") ? ("rg:" + id) : ("u:" + id);
                    }
                    if (matched == null) {
                        org.json.JSONArray keysArr = it.optJSONArray("keys");
                        for (int x = 0; keysArr != null && x < keysArr.length(); x++) {
                            String kk = keysArr.optString(x, "").trim();
                            if (activeKeys.containsKey(kk)) {
                                matched = activeKeys.get(kk);
                                matchedKey = kk;
                                break;
                            }
                        }
                    }
                    if (matched != null) {
                        // Never suppress a brand-new review round whose timestamp is newer than what was opened!
                        long itemSinceMs = Math.max(
                                SimpleFeedModel.parseTimestampMs(it.optString("since", "")),
                                SimpleFeedModel.parseTimestampMs(it.optString("review_since", "")));
                        if (itemSinceMs > 0L && matched.seenSinceMs > 0L && itemSinceMs > matched.seenSinceMs + 1000L) {
                            if (matchedKey != null) optimisticReadKeys.remove(matchedKey);
                            continue;
                        }
                        try {
                            it.put("new", false);
                            it.put("unread", false);
                            anyCleared = true;
                        } catch (org.json.JSONException ignored) {}
                    }
                }
            }
        }
        if (anyCleared) {
            recomputeBoardNewCounts(board);
        }
    }

    /** Saves a freshly fetched board payload into memory & disk cache (applying /api/needs/new + optimistic read overlay). */
    static void saveBoard(AccountSession s, JSONObject board) {
        saveBoard(null, s, board);
    }

    static void saveBoard(ArkClient api, AccountSession s, JSONObject board) {
        if (s == null || board == null) return;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        if (api != null) {
            overlayNeedsNewFromServer(api, board);
        }
        applyOptimisticReadOverlay(board);
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            cachedBoard = board;
            ingestBoardAuthors(board);
            boardAtMs = System.currentTimeMillis(); boardVersion++;
            diskBoardHydrated = true;
        }
        BadgeStore.get().syncFromBoardOptimistic(s, board);
        writeJsonAsync(userFile(uk, "board.json"), board);
    }

    static void markBoardRepliesRead(
            AccountSession s,
            String projectId,
            java.util.Collection<String> keys,
            java.util.Collection<String> unitUids) {
        if (keys != null) {
            for (String k : keys) recordOptimisticReadKey(k);
        }
        if (unitUids != null) {
            for (String u : unitUids) {
                if (u != null && !u.trim().isEmpty()) recordOptimisticReadKey("u:" + u.trim());
            }
        }
        if (s == null) return;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        JSONObject toPersist = null;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            if (cachedBoard == null) return;
            if (mutateBoardRepliesRead(cachedBoard, projectId, keys, unitUids, false)) {
                toPersist = cachedBoard;
            }
        }
        localReadVersion++;
        if (toPersist != null) {
            BadgeStore.get().syncFromBoardOptimistic(s, toPersist);
            writeJsonAsync(userFile(uk, "board.json"), toPersist);
        }
    }

    /** Optimistically clears unread state for ALL reply/mention items and done sessions in cached board. */
    static void markAllBoardMessagesRead(AccountSession s) {
        optimisticAllRepliesReadAtMs = System.currentTimeMillis();
        if (s == null) return;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        JSONObject toPersist = null;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            if (cachedBoard == null) return;
            if (mutateBoardRepliesRead(cachedBoard, "", null, null, true)) {
                toPersist = cachedBoard;
            }
        }
        localReadVersion++;
        if (toPersist != null) {
            BadgeStore.get().syncFromBoardOptimistic(s, toPersist);
            writeJsonAsync(userFile(uk, "board.json"), toPersist);
        }
    }

    /** Matches server {@code store.ValidNeedsKey}: {@code c:/m:/am:<int>}, {@code u:/a:<uid>}, or {@code rg:RG-<n>}. */
    static boolean isValidNeedsKey(String key) {
        if (key == null) return false;
        String k = key.trim();
        if (k.isEmpty() || k.length() > 120) return false;
        if (k.startsWith("c:") || k.startsWith("m:") || k.startsWith("am:") || k.startsWith("op:") || k.startsWith("rgm:")) {
            int colon = k.indexOf(':');
            String rest = k.substring(colon + 1);
            if (rest.isEmpty() || rest.length() > 18) return false;
            for (int i = 0; i < rest.length(); i++) {
                if (!Character.isDigit(rest.charAt(i))) return false;
            }
            return true;
        }
        if (k.startsWith("u:") || k.startsWith("a:")) {
            return k.length() > 2;
        }
        if (k.startsWith("rg:RG-")) {
            return k.length() > 6;
        }
        return false;
    }

    /** True for reply/mention/agent-reply keys ({@code c:}, {@code m:}, {@code am:}). */
    static boolean isReplyNeedsKey(String key) {
        return isValidNeedsKey(key)
                && (key.startsWith("c:") || key.startsWith("m:") || key.startsWith("am:") || key.startsWith("op:") || key.startsWith("rgm:"));
    }

    /** Returns the server-valid {@code /api/needs/seen} key for a {@link SimpleFeedModel.MessageItem}, or {@code ""}. */
    static String validMessageSeenKey(SimpleFeedModel.MessageItem item) {
        if (item == null) return "";
        if (item.rawItem != null) {
            String rawKey = item.rawItem.optString("key", "").trim();
            if (isValidNeedsKey(rawKey)) return rawKey;
        }
        String k = item.key == null ? "" : item.key.trim();
        if (isValidNeedsKey(k)) return k;
        return "";
    }

    /**
     * Returns ALL server-valid {@code /api/needs/seen} keys belonging to a {@link SimpleFeedModel.MessageItem},
     * including all merged member keys when identical review-group batch replies were collapsed into one card.
     */
    static List<String> validMessageSeenKeys(SimpleFeedModel.MessageItem item) {
        if (item == null) return Collections.emptyList();
        java.util.LinkedHashSet<String> out = new java.util.LinkedHashSet<>();
        if (item.mergedKeys != null) {
            for (String mk : item.mergedKeys) {
                if (isValidNeedsKey(mk)) out.add(mk.trim());
            }
        }
        String single = validMessageSeenKey(item);
        if (!single.isEmpty()) out.add(single);
        return new java.util.ArrayList<>(out);
    }

    /**
     * Collects the exact server {@code /api/needs/seen} keys for a Home feed item
     * (matching desktop {@code board-ui.js}: {@code item.keys || [item.key]} plus member keys).
     */
    static List<String> collectSeenKeys(SimpleFeedModel.FeedItem item) {
        java.util.LinkedHashSet<String> keys = new java.util.LinkedHashSet<>();
        if (item == null) return new java.util.ArrayList<>();
        JSONObject raw = item.rawItem;
        if (raw != null) {
            org.json.JSONArray arr = raw.optJSONArray("keys");
            for (int i = 0; arr != null && i < arr.length(); i++) {
                String k = arr.optString(i, "").trim();
                if (isValidNeedsKey(k)) keys.add(k);
            }
            String single = raw.optString("key", "").trim();
            if (isValidNeedsKey(single)) keys.add(single);
            org.json.JSONArray members = raw.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String mk = m.optString("key", "").trim();
                if (isValidNeedsKey(mk)) {
                    keys.add(mk);
                } else {
                    String muid = m.optString("uid", "").trim();
                    if (!muid.isEmpty() && isValidNeedsKey("u:" + muid)) keys.add("u:" + muid);
                }
            }
        }
        for (String mUid : item.groupMemberUids) {
            if (mUid != null && !mUid.isEmpty() && isValidNeedsKey("u:" + mUid)) {
                keys.add("u:" + mUid);
            }
        }
        if (item.isReviewGroup() && !item.reviewGroupId.isEmpty() && isValidNeedsKey("rg:" + item.reviewGroupId)) {
            keys.add("rg:" + item.reviewGroupId);
        }
        if (keys.isEmpty() && !item.unitUid.isEmpty() && isValidNeedsKey("u:" + item.unitUid)) {
            keys.add("u:" + item.unitUid);
        }
        return new java.util.ArrayList<>(keys);
    }

    /**
     * Optimistically marks a Home feed item (unit, review group, decision, assigned, or session)
     * as read across both {@code board.json} and {@code boot.json} caches.
     *
     * @return {@code true} if at least one cached unread flag was cleared (prevents duplicate POSTs)
     */
    static boolean markFeedItemRead(AccountSession s, SimpleFeedModel.FeedItem item) {
        if (s == null || item == null) return false;
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        if (uk.isEmpty()) return false;

        java.util.Set<String> targetKeys = new java.util.LinkedHashSet<>(collectSeenKeys(item));
        java.util.Set<String> targetUids = new java.util.LinkedHashSet<>();
        boolean assistantNotice = com.masteryip.arkstudio.model.AssistantNoticesModel.isByAssistant(item);
        if (!assistantNotice && !item.unitUid.isEmpty()) targetUids.add(item.unitUid);
        if (!assistantNotice && !item.uid.isEmpty()) targetUids.add(item.uid);
        if (!item.reviewGroupId.isEmpty()) targetUids.add(item.reviewGroupId);
        for (String mUid : item.groupMemberUids) {
            if (mUid != null && !mUid.isEmpty()) targetUids.add(mUid);
        }
        if (item.rawItem != null) {
            org.json.JSONArray members = item.rawItem.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String muid = m.optString("uid", "").trim();
                if (!muid.isEmpty()) targetUids.add(muid);
            }
        }
        String targetSessionId = item.sessionId;
        String targetProjId = item.projectId;
        String seenSince = item.rawItem != null
                ? item.rawItem.optString("since", item.rawItem.optString("review_since", item.updatedAt))
                : item.updatedAt;
        for (String k : targetKeys) recordOptimisticReadKey(k, seenSince);
        for (String u : targetUids) {
            if (!u.isEmpty()) recordOptimisticReadKey(u.startsWith("RG-") ? ("rg:" + u) : ("u:" + u), seenSince);
        }
        if (targetSessionId != null && !targetSessionId.isEmpty()) {
            recordOptimisticReadSession(targetSessionId);
        }

        JSONObject boardToPersist = null;
        JSONObject bootToPersist = null;
        boolean changed = false;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            if (cachedBoard != null
                    && mutateBoardFeedItemRead(cachedBoard, targetProjId, targetKeys, targetUids, targetSessionId)) {
                boardToPersist = cachedBoard;
                changed = true;
            }
            if (!pk.isEmpty()) {
                ensureProjectScopeLocked(pk, false, false, false);
                if (cachedBoot != null
                        && (targetProjId.isEmpty() || targetProjId.equals(s.projectId))
                        && mutateBootNeedsRead(cachedBoot, targetKeys, targetUids, targetSessionId)) {
                    bootToPersist = cachedBoot;
                    changed = true;
                }
            }
        }
        if (changed) {
            localReadVersion++;
        }
        if (boardToPersist != null) {
            BadgeStore.get().syncFromBoardOptimistic(s, boardToPersist);
            writeJsonAsync(userFile(uk, "board.json"), boardToPersist);
        }
        if (bootToPersist != null) {
            writeJsonAsync(projectFile(pk, "boot.json"), bootToPersist);
        }
        return changed;
    }

    /**
     * Optimistically toggles a Home feed item's read/unread state across {@code board.json} and
     * {@code boot.json}, updates {@link BadgeStore} on the exact same frame, and clears/records
     * optimistic-read tombstones so "标为未读" immediately updates both bottom-bar & launcher badges.
     */
    static boolean setFeedItemUnread(AccountSession s, String projectId, String targetKey, String rawUid, boolean unread) {
        if (s == null) return false;
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        if (uk.isEmpty()) return false;

        java.util.Set<String> targetKeys = new java.util.LinkedHashSet<>();
        java.util.Set<String> targetUids = new java.util.LinkedHashSet<>();
        if (targetKey != null && !targetKey.trim().isEmpty()) {
            String tk = targetKey.trim();
            targetKeys.add(tk);
            if (tk.startsWith("u:")) targetUids.add(tk.substring(2));
            else if (tk.startsWith("rg:")) targetUids.add(tk.substring(3));
            else targetUids.add(tk);
        }
        if (rawUid != null && !rawUid.trim().isEmpty()) {
            String ru = rawUid.trim();
            targetUids.add(ru);
            targetKeys.add(ru.startsWith("RG-") ? ("rg:" + ru) : ("u:" + ru));
        }
        if (targetKeys.isEmpty() && targetUids.isEmpty()) return false;

        if (unread) {
            for (String k : targetKeys) clearOptimisticReadKey(k);
            for (String u : targetUids) clearOptimisticReadKey(u);
        } else {
            for (String k : targetKeys) recordOptimisticReadKey(k);
            for (String u : targetUids) recordOptimisticReadKey(u.startsWith("RG-") ? ("rg:" + u) : ("u:" + u));
        }

        String projFilter = projectId == null ? "" : projectId.trim();
        JSONObject boardToPersist = null;
        JSONObject bootToPersist = null;
        boolean changed = false;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            if (cachedBoard != null) {
                boolean mutated = unread
                        ? mutateBoardFeedItemUnread(cachedBoard, projFilter, targetKeys, targetUids)
                        : mutateBoardFeedItemRead(cachedBoard, projFilter, targetKeys, targetUids, "");
                if (mutated) {
                    boardToPersist = cachedBoard;
                    changed = true;
                }
            }
            if (!pk.isEmpty()) {
                ensureProjectScopeLocked(pk, false, false, false);
                if (cachedBoot != null && (projFilter.isEmpty() || projFilter.equals(s.projectId))) {
                    boolean mutated = unread
                            ? mutateBootNeedsUnread(cachedBoot, targetKeys, targetUids)
                            : mutateBootNeedsRead(cachedBoot, targetKeys, targetUids, "");
                    if (mutated) {
                        bootToPersist = cachedBoot;
                        changed = true;
                    }
                }
            }
        }
        localReadVersion++;
        if (boardToPersist != null) {
            BadgeStore.get().syncFromBoardOptimistic(s, boardToPersist);
            writeJsonAsync(userFile(uk, "board.json"), boardToPersist);
        }
        if (bootToPersist != null) {
            writeJsonAsync(projectFile(pk, "boot.json"), bootToPersist);
        }
        return changed;
    }

    private static boolean mutateBoardFeedItemUnread(
            JSONObject board,
            String projectId,
            java.util.Set<String> targetKeys,
            java.util.Set<String> targetUids) {
        if (board == null) return false;
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return false;
        boolean changed = false;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            if (projectId != null && !projectId.isEmpty()
                    && !projectId.equals(p.optString("id", ""))) {
                continue;
            }
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            int addedInProject = 0;
            java.util.Iterator<String> gKeys = groups.keys();
            while (gKeys.hasNext()) {
                String gName = gKeys.next();
                org.json.JSONArray arr = groups.optJSONArray(gName);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject entry = arr.optJSONObject(j);
                    if (entry == null) continue;
                    if (matchesFeedEntry(entry, targetKeys, targetUids, "")) {
                        if (setUnreadFlags(entry)) {
                            changed = true;
                            addedInProject++;
                        }
                    }
                }
            }
            if (addedInProject > 0 && p.has("review_new")) {
                int prev = p.optInt("review_new", 0);
                try {
                    p.put("review_new", prev + addedInProject);
                } catch (org.json.JSONException ignored) {}
            }
        }
        return changed;
    }

    private static boolean mutateBootNeedsUnread(
            JSONObject boot,
            java.util.Set<String> targetKeys,
            java.util.Set<String> targetUids) {
        if (boot == null) return false;
        org.json.JSONArray needs = boot.optJSONArray("needs_you");
        if (needs == null) return false;
        boolean changed = false;
        for (int i = 0; i < needs.length(); i++) {
            JSONObject entry = needs.optJSONObject(i);
            if (entry == null) continue;
            if (matchesFeedEntry(entry, targetKeys, targetUids, "")) {
                if (setUnreadFlags(entry)) changed = true;
            }
        }
        return changed;
    }

    private static boolean setUnreadFlags(JSONObject obj) {
        if (obj == null) return false;
        if (obj.optBoolean("new", false)) return false;
        try {
            obj.put("new", true);
            obj.put("unread", true);
            return true;
        } catch (org.json.JSONException ignored) {
            return false;
        }
    }

    static boolean mutateBoardFeedItemRead(
            JSONObject board,
            String projectId,
            java.util.Set<String> targetKeys,
            java.util.Set<String> targetUids,
            String targetSessionId) {
        if (board == null) return false;
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return false;
        boolean changed = false;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            if (projectId != null && !projectId.isEmpty()
                    && !projectId.equals(p.optString("id", ""))) {
                continue;
            }
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            int clearedInProject = 0;
            java.util.Iterator<String> gKeys = groups.keys();
            while (gKeys.hasNext()) {
                String gName = gKeys.next();
                org.json.JSONArray arr = groups.optJSONArray(gName);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject entry = arr.optJSONObject(j);
                    if (entry == null) continue;
                    if (matchesFeedEntry(entry, targetKeys, targetUids, targetSessionId)) {
                        if (clearUnreadFlags(entry)) {
                            changed = true;
                            clearedInProject++;
                        }
                        org.json.JSONArray members = entry.optJSONArray("members");
                        if (members != null) {
                            for (int m = 0; m < members.length(); m++) {
                                if (clearUnreadFlags(members.optJSONObject(m))) {
                                    changed = true;
                                }
                            }
                        }
                    }
                }
            }
            if (clearedInProject > 0 && p.has("review_new")) {
                int prev = p.optInt("review_new", 0);
                if (prev > 0) {
                    try {
                        p.put("review_new", Math.max(0, prev - clearedInProject));
                    } catch (org.json.JSONException ignored) {}
                }
            }
        }
        return changed;
    }

    static boolean mutateBootNeedsRead(
            JSONObject boot,
            java.util.Set<String> targetKeys,
            java.util.Set<String> targetUids,
            String targetSessionId) {
        if (boot == null) return false;
        org.json.JSONArray needs = boot.optJSONArray("needs_you");
        if (needs == null) return false;
        boolean changed = false;
        for (int i = 0; i < needs.length(); i++) {
            JSONObject entry = needs.optJSONObject(i);
            if (entry == null) continue;
            if (matchesFeedEntry(entry, targetKeys, targetUids, targetSessionId)) {
                if (clearUnreadFlags(entry)) changed = true;
                org.json.JSONArray members = entry.optJSONArray("members");
                if (members != null) {
                    for (int m = 0; m < members.length(); m++) {
                        if (clearUnreadFlags(members.optJSONObject(m))) changed = true;
                    }
                }
            }
        }
        return changed;
    }

    private static boolean matchesFeedEntry(
            JSONObject entry,
            java.util.Set<String> targetKeys,
            java.util.Set<String> targetUids,
            String targetSessionId) {
        if (entry == null) return false;
        if (targetKeys != null && !targetKeys.isEmpty()) {
            String k = entry.optString("key", "").trim();
            if (!k.isEmpty() && targetKeys.contains(k)) return true;
            org.json.JSONArray arr = entry.optJSONArray("keys");
            for (int i = 0; arr != null && i < arr.length(); i++) {
                String ak = arr.optString(i, "").trim();
                if (!ak.isEmpty() && targetKeys.contains(ak)) return true;
            }
        }
        if (targetSessionId != null && !targetSessionId.isEmpty()) {
            String sid = entry.optString("session_id", entry.optString("id", "")).trim();
            if (targetSessionId.equals(sid)) return true;
        }
        if (targetUids != null && !targetUids.isEmpty()) {
            String u = entry.optString("uid", "").trim();
            if (!u.isEmpty() && targetUids.contains(u)) return true;
            String gid = entry.optString("group_id", entry.optString("id", "")).trim();
            if (!gid.isEmpty() && targetUids.contains(gid)) return true;
            JSONObject parent = entry.optJSONObject("parent");
            if (parent != null) {
                String puid = parent.optString("uid", "").trim();
                if (!puid.isEmpty() && targetUids.contains(puid)) return true;
            }
            org.json.JSONArray keysArr = entry.optJSONArray("keys");
            for (int i = 0; keysArr != null && i < keysArr.length(); i++) {
                String ak = keysArr.optString(i, "").trim();
                if (ak.startsWith("u:") && targetUids.contains(ak.substring(2).trim())) return true;
            }
            org.json.JSONArray members = entry.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String muid = m.optString("uid", "").trim();
                if (!muid.isEmpty() && targetUids.contains(muid)) return true;
                String mk = m.optString("key", "").trim();
                if (!mk.isEmpty() && targetKeys != null && targetKeys.contains(mk)) return true;
            }
        }
        return false;
    }

    private static boolean clearUnreadFlags(JSONObject obj) {
        if (obj == null) return false;
        if (!obj.optBoolean("new", false) && !obj.optBoolean("unread", false)) return false;
        try {
            obj.put("new", false);
            obj.put("unread", false);
            return true;
        } catch (org.json.JSONException ignored) {
            return false;
        }
    }

    static boolean mutateBoardRepliesRead(
            JSONObject board,
            String projectId,
            java.util.Collection<String> keys,
            java.util.Collection<String> unitUids,
            boolean markAll) {
        if (board == null) return false;
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return false;
        boolean changed = false;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            if (!markAll && projectId != null && !projectId.isEmpty()
                    && !projectId.equals(p.optString("id", ""))) {
                continue;
            }
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            int clearedInProject = 0;
            String[] groupKeys = markAll ? new String[]{"reply", "question"} : new String[]{"reply", "question"};
            for (String gk : groupKeys) {
                org.json.JSONArray arr = groups.optJSONArray(gk);
                if (arr == null) continue;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject item = arr.optJSONObject(j);
                    if (item == null) continue;
                    boolean match = markAll;
                    if (!match) {
                        String k = item.optString("key", "");
                        String u = item.optString("uid", "");
                        if (keys != null && !k.isEmpty() && keys.contains(k)) match = true;
                        else if (unitUids != null && !u.isEmpty() && unitUids.contains(u)) match = true;
                    }
                    if (match && (item.optBoolean("new", false) || item.optBoolean("unread", false))) {
                        try {
                            item.put("new", false);
                            item.put("unread", false);
                            changed = true;
                            clearedInProject++;
                        } catch (org.json.JSONException ignored) {}
                    }
                }
            }
            if (markAll) {
                org.json.JSONArray sessions = groups.optJSONArray("session");
                if (sessions != null) {
                    for (int j = 0; j < sessions.length(); j++) {
                        JSONObject item = sessions.optJSONObject(j);
                        if (item == null) continue;
                        String st = item.optString("state", item.optString("status", ""));
                        if ("done".equalsIgnoreCase(st) && item.optBoolean("new", false)) {
                            try {
                                item.put("new", false);
                                changed = true;
                                clearedInProject++;
                            } catch (org.json.JSONException ignored) {}
                        }
                    }
                }
            }
            if (clearedInProject > 0) {
                JSONObject counts = p.optJSONObject("counts");
                if (counts != null) {
                    try {
                        counts.put("new", Math.max(0, counts.optInt("new", 0) - clearedInProject));
                    } catch (org.json.JSONException ignored) {}
                }
                JSONObject totals = board.optJSONObject("totals");
                if (totals != null) {
                    try {
                        totals.put("new", Math.max(0, totals.optInt("new", 0) - clearedInProject));
                    } catch (org.json.JSONException ignored) {}
                }
            }
        }
        return changed;
    }

    /** Marks board/boot freshness stale while preserving cached payloads for instant SWR paint. */
    static synchronized void markStale() {
        boardAtMs = 0L; feedBoardAtMs = 0L;
        bootAtMs = 0L;
    }

    /**
     * Optimistically removes a handled/decided/accepted/sent-back unit or review group from
     * {@code board.json} and {@code boot.json} caches so returning to Home removes it in 0ms.
     */
    static boolean removeFeedItem(
            AccountSession s,
            String projectId,
            String unitUid,
            String reviewGroupId) {
        if (s == null) return false;
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        if (uk.isEmpty()) return false;
        java.util.Set<String> targetUids = new java.util.LinkedHashSet<>();
        if (unitUid != null && !unitUid.trim().isEmpty()) targetUids.add(unitUid.trim());
        if (reviewGroupId != null && !reviewGroupId.trim().isEmpty()) targetUids.add(reviewGroupId.trim());
        return removeFeedItems(s, projectId, targetUids);
    }

    /** Optimistically removes one or more handled unit/group UIDs from cached board & boot snapshots. */
    static boolean removeFeedItems(
            AccountSession s,
            String projectId,
            java.util.Collection<String> rawUids) {
        if (s == null || rawUids == null || rawUids.isEmpty()) return false;
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        if (uk.isEmpty()) return false;
        java.util.Set<String> targetUids = new java.util.LinkedHashSet<>();
        for (String u : rawUids) {
            if (u != null && !u.trim().isEmpty()) targetUids.add(u.trim());
        }
        if (targetUids.isEmpty()) return false;

        JSONObject boardToPersist = null;
        JSONObject bootToPersist = null;
        boolean changed = false;
        synchronized (SimpleFeedCache.class) {
            boardAtMs = 0L; feedBoardAtMs = 0L; boardVersion++;
            bootAtMs = 0L;
            ensureUserScopeLocked(uk, false, false);
            if (cachedBoard != null && removeBoardFeedItem(cachedBoard, projectId, targetUids)) {
                boardToPersist = cachedBoard;
                changed = true;
            }
            if (!pk.isEmpty()) {
                ensureProjectScopeLocked(pk, false, false, false);
                if (cachedBoot != null
                        && (projectId == null || projectId.isEmpty() || projectId.equals(s.projectId))
                        && removeBootNeedsItem(cachedBoot, targetUids)) {
                    bootToPersist = cachedBoot;
                    changed = true;
                }
            }
        }
        if (changed) localReadVersion++;
        if (boardToPersist != null) writeJsonAsync(userFile(uk, "board.json"), boardToPersist);
        if (bootToPersist != null) writeJsonAsync(projectFile(pk, "boot.json"), bootToPersist);
        return changed;
    }

    static boolean removeBoardFeedItem(JSONObject board, String projectId, java.util.Set<String> targetUids) {
        if (board == null || targetUids == null || targetUids.isEmpty()) return false;
        org.json.JSONArray projects = board.optJSONArray("projects");
        if (projects == null) return false;
        boolean changed = false;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null) continue;
            if (projectId != null && !projectId.isEmpty() && !projectId.equals(p.optString("id", ""))) {
                continue;
            }
            JSONObject groups = p.optJSONObject("groups");
            if (groups == null) continue;
            int removedUnread = 0;
            java.util.Iterator<String> gKeys = groups.keys();
            while (gKeys.hasNext()) {
                String gName = gKeys.next();
                if ("reply".equals(gName) || "session".equals(gName)) continue;
                org.json.JSONArray arr = groups.optJSONArray(gName);
                if (arr == null || arr.length() == 0) continue;
                org.json.JSONArray kept = new org.json.JSONArray();
                boolean groupChanged = false;
                for (int j = 0; j < arr.length(); j++) {
                    JSONObject entry = arr.optJSONObject(j);
                    if (entry != null && matchesFeedEntry(entry, null, targetUids, "")) {
                        if (entry.optBoolean("new", false) || entry.optBoolean("unread", false)) {
                            removedUnread++;
                        }
                        groupChanged = true;
                        changed = true;
                    } else if (entry != null) {
                        kept.put(entry);
                    }
                }
                if (groupChanged) {
                    try {
                        groups.put(gName, kept);
                    } catch (org.json.JSONException ignored) {}
                }
            }
            if (removedUnread > 0 && p.has("review_new")) {
                try {
                    p.put("review_new", Math.max(0, p.optInt("review_new", 0) - removedUnread));
                } catch (org.json.JSONException ignored) {}
            }
        }
        return changed;
    }

    static boolean removeBootNeedsItem(JSONObject boot, java.util.Set<String> targetUids) {
        if (boot == null || targetUids == null || targetUids.isEmpty()) return false;
        org.json.JSONArray needs = boot.optJSONArray("needs_you");
        if (needs == null || needs.length() == 0) return false;
        org.json.JSONArray kept = new org.json.JSONArray();
        boolean changed = false;
        for (int i = 0; i < needs.length(); i++) {
            JSONObject entry = needs.optJSONObject(i);
            if (entry != null && matchesFeedEntry(entry, null, targetUids, "")) {
                changed = true;
            } else if (entry != null) {
                kept.put(entry);
            }
        }
        if (changed) {
            try {
                boot.put("needs_you", kept);
            } catch (org.json.JSONException ignored) {}
        }
        return changed;
    }

    /** Runs any callable on the shared parallel pool (used by detail screen & page concurrent fetches). */
    static <T> Future<T> submit(Callable<T> work) {
        return POOL.submit(work);
    }

    /** Runs lower-priority background fanout/parse work without starving foreground UI fetches. */
    static <T> Future<T> submitBackground(Callable<T> work) {
        return BG_POOL.submit(work);
    }

    static void runBackground(Runnable work) {
        BG_POOL.execute(work);
    }

    // --------------------------------------------------- Scope & Disk Helpers

    private static void ensureUserScopeLocked(String uk, boolean hydrateBoard, boolean hydrateMe) {
        if (uk == null || uk.isEmpty()) return;
        if (!uk.equals(userScopeKey)) {
            userScopeKey = uk;
            boardAtMs = 0L; feedBoardAtMs = 0L; boardVersion++;
            cachedBoard = null;
            cachedMe = null;
            cachedAllRuns = null;
            cachedProjects = Collections.emptyList();
            unitAuthorCache.clear();
            diskBoardHydrated = false;
            diskMeHydrated = false;
            diskAllRunsHydrated = false;
        }
        if (appContext == null) return;
        if (hydrateBoard && !diskBoardHydrated) {
            diskBoardHydrated = true;
            if (cachedBoard == null) {
                cachedBoard = readJson(userFile(uk, "board.json"));
                if (cachedBoard != null) {
                    ingestBoardAuthors(cachedBoard);
                    List<SimpleFeedModel.ProjectOption> extracted = SimpleFeedModel.extractPendingProjects(
                            cachedBoard, SimpleFeedModel.parseBoard(cachedBoard));
                    if (extracted != null && !extracted.isEmpty()) {
                        cachedProjects = extracted;
                    }
                }
            }
        }
        if (hydrateMe && !diskMeHydrated) {
            diskMeHydrated = true;
            if (cachedMe == null) {
                cachedMe = readJson(userFile(uk, "me.json"));
            }
        }
    }

    private static void ensureProjectScopeLocked(String pk, boolean hydrateBoot,
                                                 boolean hydrateRuns, boolean hydrateMap) {
        if (pk == null || pk.isEmpty()) return;
        if (!pk.equals(projectScopeKey)) {
            projectScopeKey = pk;
            bootAtMs = 0L;
            cachedBoot = null;
            cachedOverview = null;
            cachedRuns = null;
        optimisticReadKeys.clear();
        optimisticReadSessions.clear();
        optimisticAllRepliesReadAtMs = 0L;
        unitAuthorCache.clear();
            cachedMapGraph = null;
            cachedMapTopics = null;
            cachedMapBranches = null;
            diskBootHydrated = false;
            diskOverviewHydrated = false;
            diskRunsHydrated = false;
            diskMapGraphHydrated = false;
            diskMapTopicsHydrated = false;
            diskMapBranchesHydrated = false;
        }
        if (appContext == null) return;
        if (hydrateBoot) {
            if (!diskBootHydrated) {
                diskBootHydrated = true;
                if (cachedBoot == null) {
                    cachedBoot = readJson(projectFile(pk, "boot.json"));
                }
            }
            if (!diskOverviewHydrated) {
                diskOverviewHydrated = true;
                if (cachedOverview == null) {
                    cachedOverview = readJson(projectFile(pk, "overview.json"));
                }
            }
        }
        if (hydrateRuns && !diskRunsHydrated) {
            diskRunsHydrated = true;
            if (cachedRuns == null) {
                cachedRuns = readJson(projectFile(pk, "runs.json"));
            }
        }
        if (hydrateMap) {
            if (!diskMapGraphHydrated) {
                diskMapGraphHydrated = true;
                if (cachedMapGraph == null) {
                    cachedMapGraph = readJson(projectFile(pk, "map_graph.json"));
                }
            }
            if (!diskMapTopicsHydrated) {
                diskMapTopicsHydrated = true;
                if (cachedMapTopics == null) {
                    cachedMapTopics = readJson(projectFile(pk, "map_topics.json"));
                }
            }
            if (!diskMapBranchesHydrated) {
                diskMapBranchesHydrated = true;
                if (cachedMapBranches == null) {
                    cachedMapBranches = readJson(projectFile(pk, "map_branches.json"));
                }
            }
        }
    }

    private static File cacheRoot() {
        Context ctx = appContext;
        if (ctx == null) return null;
        File dir = ctx.getCacheDir();
        return dir == null ? null : new File(dir, CACHE_DIR_NAME);
    }

    private static File userFile(String uk, String name) {
        File root = cacheRoot();
        if (root == null || uk == null || uk.isEmpty()) return null;
        return new File(new File(root, "u_" + shortSha256(uk)), name);
    }

    private static File projectFile(String pk, String name) {
        File root = cacheRoot();
        if (root == null || pk == null || pk.isEmpty()) return null;
        return new File(new File(root, "p_" + shortSha256(pk)), name);
    }

    private static String shortSha256(String input) {
        try {
            MessageDigest md = MessageDigest.getInstance("SHA-256");
            byte[] digest = md.digest(input.getBytes(StandardCharsets.UTF_8));
            StringBuilder sb = new StringBuilder(24);
            for (int i = 0; i < 12 && i < digest.length; i++) {
                int b = digest[i] & 0xFF;
                if (b < 16) sb.append('0');
                sb.append(Integer.toHexString(b));
            }
            return sb.toString();
        } catch (Exception ignored) {
            return Integer.toHexString(input.hashCode());
        }
    }

    private static long remainingMs(long deadlineNs) {
        long rem = TimeUnit.NANOSECONDS.toMillis(deadlineNs - System.nanoTime());
        return Math.max(1L, rem);
    }

    private static void writeJsonAsync(File target, JSONObject json) {
        if (target == null || json == null) return;
        // Serialize on caller thread (inside SimpleFeedCache lock) so BG_POOL never iterates a
        // mutable JSONObject concurrently with UI-thread optimistic read/remove mutations.
        final byte[] bytes;
        try {
            bytes = json.toString().getBytes(StandardCharsets.UTF_8);
        } catch (Throwable ignored) {
            return;
        }
        if (bytes.length == 0 || bytes.length > MAX_DISK_BYTES) return;
        BG_POOL.execute(() -> {
            File tmp = null;
            try {
                File parent = target.getParentFile();
                if (parent != null && !parent.isDirectory()) {
                    parent.mkdirs();
                }
                tmp = new File(parent, target.getName() + "." + TMP_SEQ.getAndIncrement() + ".tmp");
                try (FileOutputStream out = new FileOutputStream(tmp)) {
                    out.write(bytes);
                    out.flush();
                }
                if (!tmp.renameTo(target)) {
                    // Best-effort overwrite fallback if renameTo failed on target replacement
                    if (target.exists() && target.delete() && tmp.renameTo(target)) {
                        tmp = null;
                    }
                } else {
                    tmp = null;
                }
            } catch (Throwable ignored) {
            } finally {
                if (tmp != null && tmp.exists()) {
                    //noinspection ResultOfMethodCallIgnored
                    tmp.delete();
                }
            }
        });
    }

    private static JSONObject readJson(File file) {
        if (file == null || !file.isFile()) return null;
        long len = file.length();
        if (len <= 0L || len > MAX_DISK_BYTES) return null;
        try (FileInputStream in = new FileInputStream(file)) {
            ByteArrayOutputStream out = new ByteArrayOutputStream((int) len);
            byte[] buf = new byte[8192];
            int n;
            int total = 0;
            while ((n = in.read(buf)) > 0) {
                total += n;
                if (total > MAX_DISK_BYTES) return null;
                out.write(buf, 0, n);
            }
            return new JSONObject(new String(out.toByteArray(), StandardCharsets.UTF_8));
        } catch (Throwable ignored) {
            return null;
        }
    }

    private static ApiException unwrap(ExecutionException e) {
        Throwable c = e.getCause();
        return c instanceof ApiException ? (ApiException) c : null;
    }
}
