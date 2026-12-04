package com.masteryip.arkstudio;

import android.content.Context;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;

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
import java.util.Map;
import java.util.concurrent.Callable;
import java.util.concurrent.ExecutionException;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.concurrent.Future;
import java.util.concurrent.atomic.AtomicInteger;
import java.util.function.Consumer;

/**
 * Shared stale-while-revalidate (SWR) memory + persistent disk cache, parallel HTTP fetcher, and
 * background tab preloader for Simple Mode ({@code 首页 / 地图 / 会话 / 我的}) so cold starts,
 * project switches, and tab switches paint instantaneously without blocking on network I/O.
 */
final class SimpleFeedCache {
    private static final long TTL_MS = 30_000L;
    private static final long PRELOAD_COOLDOWN_MS = 25_000L;
    private static final int MAX_DISK_BYTES = 6 * 1024 * 1024;
    private static final String CACHE_DIR_NAME = "simple_swr";

    private static final AtomicInteger THREAD_SEQ = new AtomicInteger(1);
    private static final AtomicInteger TMP_SEQ = new AtomicInteger(1);
    private static final ExecutorService POOL = Executors.newFixedThreadPool(8, r -> {
        Thread t = new Thread(r, "ark-simple-net-" + THREAD_SEQ.getAndIncrement());
        t.setDaemon(true);
        return t;
    });

    private static final Map<String, Long> PRELOAD_LAST_MS = new HashMap<>();

    private static volatile Context appContext;

    // User-scoped cache (survives working-project switches so cross-project feed & avatar stay warm)
    private static volatile String userScopeKey = "";
    private static volatile long boardAtMs = 0L;
    private static volatile JSONObject cachedBoard;
    private static volatile JSONObject cachedMe;
    private static volatile List<SimpleFeedModel.ProjectOption> cachedProjects = Collections.emptyList();
    static volatile long localReadVersion = 0L;
    private static boolean diskBoardHydrated = false;
    private static boolean diskMeHydrated = false;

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

    private SimpleFeedCache() {}

    static void init(Context ctx) {
        if (ctx != null) {
            appContext = ctx.getApplicationContext();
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
        boardAtMs = 0L;
        bootAtMs = 0L;
        cachedBoard = null;
        cachedBoot = null;
        cachedMe = null;
        cachedProjects = Collections.emptyList();
        cachedOverview = null;
        cachedRuns = null;
        cachedMapGraph = null;
        cachedMapTopics = null;
        cachedMapBranches = null;
        diskBoardHydrated = false;
        diskMeHydrated = false;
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

    /** Hydrates disk cache asynchronously on the shared pool so the main thread never touches disk. */
    static void warmDiskAsync(Context ctx, AccountSession s, Runnable onReady) {
        init(ctx);
        if (s == null) return;
        POOL.execute(() -> {
            Snapshot snap = peek(s);
            if (snap != null && onReady != null) {
                com.masteryip.arkstudio.ui.Async.main().post(onReady);
            }
        });
    }

    static synchronized Snapshot peek(Context ctx, AccountSession s) {
        init(ctx);
        return peek(s);
    }

    static synchronized Snapshot peek(AccountSession s) {
        String uk = userKeyOf(s);
        String pk = projectKeyOf(s);
        if (uk.isEmpty() || pk.isEmpty()) return null;
        ensureUserScopeLocked(uk, true, true);
        ensureProjectScopeLocked(pk, true, false, false);
        if (cachedBoard == null && cachedBoot == null) return null;
        return new Snapshot(cachedBoard, cachedBoot, cachedMe, cachedOverview);
    }

    static boolean isFresh(AccountSession s) {
        String uk = userKeyOf(s);
        if (uk.isEmpty() || !uk.equals(userScopeKey)) return false;
        long now = System.currentTimeMillis();
        return cachedBoard != null && (now - boardAtMs) < TTL_MS;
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

    static synchronized MapSnapshot peekMap(AccountSession s) {
        String pk = projectKeyOf(s);
        if (pk.isEmpty()) return null;
        ensureProjectScopeLocked(pk, true, false, true);
        if (cachedMapGraph == null) return null;
        return new MapSnapshot(cachedMapGraph, cachedMapTopics, cachedMapBranches, cachedBoot);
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

    /** Lock-free RAM-only profile peek safe on the UI thread (0.00ms). */
    static JSONObject peekMeProfileFast(AccountSession s) {
        if (s == null) return null;
        String uk = userKeyOf(s);
        if (uk.isEmpty() || !uk.equals(userScopeKey)) return null;
        JSONObject m = cachedMe;
        return m == null ? null : m.optJSONObject("profile");
    }

    static synchronized JSONObject peekMeProfile(AccountSession s) {
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return null;
        ensureUserScopeLocked(uk, false, true);
        return cachedMe == null ? null : cachedMe.optJSONObject("profile");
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
                List<SimpleFeedModel.ProjectOption> list = SimpleFeedModel.extractPendingProjects(
                        board, SimpleFeedModel.parseBoard(board));
                synchronized (SimpleFeedCache.class) {
                    ensureUserScopeLocked(uk, false, false);
                    cachedBoard = board;
                    boardAtMs = System.currentTimeMillis();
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

    /** Runs board + bootstrap (+ optional me/overview) concurrently on an 8-thread pool. */
    static Snapshot fetchParallel(ArkClient api, AccountSession session, boolean forceFresh,
                                  boolean includeMe, boolean includeOverview) throws Exception {
        final String uk = userKeyOf(session);
        final String pk = projectKeyOf(session);
        final ArkClient bounded = api.copyWithTimeouts(8000, 25000);
        Future<JSONObject> boardFut = POOL.submit(() -> bounded.get(forceFresh ? "/api/me/board?fresh=1" : "/api/me/board"));
        Future<JSONObject> bootFut = POOL.submit(() -> bounded.get("/api/bootstrap"));
        Future<JSONObject> meFut = includeMe ? POOL.submit(() -> bounded.get("/api/me")) : null;
        Future<JSONObject> ovFut = includeOverview
                ? POOL.submit(() -> bounded.get("/api/project/overview?graph_limit=32")) : null;

        ApiException authError = null;
        ApiException firstError = null;
        JSONObject board = null;
        JSONObject boot = null;
        JSONObject me = null;
        JSONObject overview = null;

        try {
            board = boardFut.get();
        } catch (ExecutionException e) {
            ApiException ae = unwrap(e);
            if (ae != null && ae.isSignedOut()) authError = ae;
            else if (firstError == null) firstError = ae;
        }
        try {
            boot = bootFut.get();
        } catch (ExecutionException e) {
            ApiException ae = unwrap(e);
            if (ae != null && ae.isSignedOut()) authError = ae;
            else if (firstError == null) firstError = ae;
        }
        if (meFut != null) {
            try {
                me = meFut.get();
            } catch (ExecutionException e) {
                ApiException ae = unwrap(e);
                if (ae != null && ae.isSignedOut()) authError = ae;
            }
        }
        if (ovFut != null) {
            try {
                overview = ovFut.get();
            } catch (ExecutionException e) {
                ApiException ae = unwrap(e);
                if (ae != null && ae.isSignedOut()) authError = ae;
            }
        }

        if (authError != null) throw authError;
        if (board == null && boot == null && firstError != null) throw firstError;

        Snapshot result;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, false, false);
            ensureProjectScopeLocked(pk, false, false, false);
            long now = System.currentTimeMillis();
            if (board != null) {
                cachedBoard = board;
                boardAtMs = now;
                diskBoardHydrated = true;
                List<SimpleFeedModel.ProjectOption> extracted = SimpleFeedModel.extractPendingProjects(
                        board, SimpleFeedModel.parseBoard(board));
                if (extracted != null && !extracted.isEmpty()) {
                    cachedProjects = extracted;
                }
            }
            if (me != null) {
                cachedMe = me;
                diskMeHydrated = true;
            }
            if (boot != null) {
                cachedBoot = boot;
                bootAtMs = now;
                diskBootHydrated = true;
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
        POOL.execute(() -> {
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
                writeJsonAsync(userFile(uk, "me.json"), me);
                if (onMeProfile != null) {
                    JSONObject profile = me.optJSONObject("profile");
                    if (profile != null) {
                        Async.main().post(() -> onMeProfile.accept(profile));
                    }
                }
            } catch (Throwable ignored) {}
        });

        // 2. Project overview (/api/project/overview?graph_limit=32)
        POOL.execute(() -> {
            try {
                JSONObject overview = bounded.get("/api/project/overview?graph_limit=32");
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
        POOL.execute(() -> {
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
        POOL.execute(() -> {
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
    static void markBoardRepliesRead(
            AccountSession s,
            String projectId,
            java.util.Collection<String> keys,
            java.util.Collection<String> unitUids) {
        if (s == null) return;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        JSONObject toPersist = null;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, true, false);
            if (cachedBoard == null) return;
            if (mutateBoardRepliesRead(cachedBoard, projectId, keys, unitUids, false)) {
                toPersist = cachedBoard;
            }
        }
        if (toPersist != null) {
            localReadVersion++;
            writeJsonAsync(userFile(uk, "board.json"), toPersist);
        }
    }

    /** Optimistically clears unread state for ALL reply/mention items and done sessions in cached board. */
    static void markAllBoardMessagesRead(AccountSession s) {
        if (s == null) return;
        String uk = userKeyOf(s);
        if (uk.isEmpty()) return;
        JSONObject toPersist = null;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, true, false);
            if (cachedBoard == null) return;
            if (mutateBoardRepliesRead(cachedBoard, "", null, null, true)) {
                toPersist = cachedBoard;
            }
        }
        if (toPersist != null) {
            localReadVersion++;
            writeJsonAsync(userFile(uk, "board.json"), toPersist);
        }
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
                if (!k.isEmpty()) keys.add(k);
            }
            String single = raw.optString("key", "").trim();
            if (!single.isEmpty()) keys.add(single);
            org.json.JSONArray members = raw.optJSONArray("members");
            for (int i = 0; members != null && i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String mk = m.optString("key", "").trim();
                if (!mk.isEmpty()) {
                    keys.add(mk);
                } else {
                    String muid = m.optString("uid", "").trim();
                    if (!muid.isEmpty()) keys.add("u:" + muid);
                }
            }
        }
        if (keys.isEmpty() && !item.unitUid.isEmpty()) {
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
        if (!item.unitUid.isEmpty()) targetUids.add(item.unitUid);
        if (!item.uid.isEmpty()) targetUids.add(item.uid);
        if (!item.reviewGroupId.isEmpty()) targetUids.add(item.reviewGroupId);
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

        JSONObject boardToPersist = null;
        JSONObject bootToPersist = null;
        boolean changed = false;
        synchronized (SimpleFeedCache.class) {
            ensureUserScopeLocked(uk, true, false);
            if (cachedBoard != null
                    && mutateBoardFeedItemRead(cachedBoard, targetProjId, targetKeys, targetUids, targetSessionId)) {
                boardToPersist = cachedBoard;
                changed = true;
            }
            if (!pk.isEmpty()) {
                ensureProjectScopeLocked(pk, true, false, false);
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
            writeJsonAsync(userFile(uk, "board.json"), boardToPersist);
        }
        if (bootToPersist != null) {
            writeJsonAsync(projectFile(pk, "boot.json"), bootToPersist);
        }
        return changed;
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
            org.json.JSONArray replies = groups.optJSONArray("reply");
            if (replies != null) {
                for (int j = 0; j < replies.length(); j++) {
                    JSONObject item = replies.optJSONObject(j);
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
                            } catch (org.json.JSONException ignored) {}
                        }
                    }
                }
            }
        }
        return changed;
    }

    /** Marks board/boot freshness stale while preserving cached payloads for instant SWR paint. */
    static synchronized void markStale() {
        boardAtMs = 0L;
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
        if (targetUids.isEmpty()) return false;

        JSONObject boardToPersist = null;
        JSONObject bootToPersist = null;
        boolean changed = false;
        synchronized (SimpleFeedCache.class) {
            boardAtMs = 0L;
            bootAtMs = 0L;
            ensureUserScopeLocked(uk, true, false);
            if (cachedBoard != null && removeBoardFeedItem(cachedBoard, projectId, targetUids)) {
                boardToPersist = cachedBoard;
                changed = true;
            }
            if (!pk.isEmpty()) {
                ensureProjectScopeLocked(pk, true, false, false);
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

    // --------------------------------------------------- Scope & Disk Helpers

    private static void ensureUserScopeLocked(String uk, boolean hydrateBoard, boolean hydrateMe) {
        if (uk == null || uk.isEmpty()) return;
        if (!uk.equals(userScopeKey)) {
            userScopeKey = uk;
            boardAtMs = 0L;
            cachedBoard = null;
            cachedMe = null;
            cachedProjects = Collections.emptyList();
            diskBoardHydrated = false;
            diskMeHydrated = false;
        }
        if (appContext == null) return;
        if (hydrateBoard && !diskBoardHydrated) {
            diskBoardHydrated = true;
            if (cachedBoard == null) {
                cachedBoard = readJson(userFile(uk, "board.json"));
                if (cachedBoard != null) {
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

    private static void writeJsonAsync(File target, JSONObject json) {
        if (target == null || json == null) return;
        POOL.execute(() -> {
            File tmp = null;
            try {
                byte[] bytes = json.toString().getBytes(StandardCharsets.UTF_8);
                if (bytes.length == 0 || bytes.length > MAX_DISK_BYTES) return;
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
