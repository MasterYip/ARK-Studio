/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.ui.Async;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;
import java.util.concurrent.ConcurrentHashMap;
import java.util.concurrent.TimeUnit;

/**
 * Merges {@code /api/me/board} with current-project {@code /api/bootstrap} and lazily hydrates
 * cross-project {@code /api/project} ({@code needs_you}) media off the main thread for delivery
 * review groups ({@code RG-*}) and units so Reading Feed and Waterfall match Web parity (T-1043).
 */
final class FeedMediaHydrator implements Runnable {
    private static final long CACHE_TTL_MS = 60_000L;
    private static final int MAX_HYDRATE_PROJECTS = 12;
    private static final JSONObject EMPTY_PAYLOAD = new JSONObject();

    static volatile String cacheUserKey = "";
    static final ConcurrentHashMap<String, JSONObject> PROJECT_PAYLOADS = new ConcurrentHashMap<>();
    static final ConcurrentHashMap<String, Long> PROJECT_FETCHED_AT = new ConcurrentHashMap<>();

    private final SimpleFeedPage page;
    private final int generation;
    private final ArkClient api;
    private final String userKey;
    private final List<String> projectIds;
    private final List<SimpleFeedModel.FeedItem> items;

    private FeedMediaHydrator(
            SimpleFeedPage page, int generation, ArkClient api, String userKey,
            List<String> projectIds, List<SimpleFeedModel.FeedItem> items) {
        this.page = page;
        this.generation = generation;
        this.api = api;
        this.userKey = userKey;
        this.projectIds = projectIds;
        this.items = items;
    }

    private static String userKeyOf(AccountSession s) {
        return s == null ? "" : (s.serverUrl + "\n" + s.user + "\n" + s.signedInAt);
    }

    static void clearAll() { clearForUser(null); }

    static void clearForUser(AccountSession session) {
        cacheUserKey = userKeyOf(session);
        PROJECT_PAYLOADS.clear();
        PROJECT_FETCHED_AT.clear();
    }

    static Map<String, JSONObject> cachedNeedsSnapshot(AccountSession session) {
        String uk = userKeyOf(session);
        if (uk.isEmpty() || !uk.equals(cacheUserKey) || PROJECT_PAYLOADS.isEmpty()) {
            return Collections.emptyMap();
        }
        // Stale-while-revalidate: keep previously hydrated project payloads across background
        // auto-sync cycles so cross-project delivery cards never regress from N media -> 0 media
        // after CACHE_TTL_MS; manual refresh (clearForUser) or new unhydrated cards re-fetch.
        Map<String, JSONObject> out = new HashMap<>();
        for (Map.Entry<String, JSONObject> e : PROJECT_PAYLOADS.entrySet()) {
            JSONObject payload = e.getValue();
            if (payload != null && payload != EMPTY_PAYLOAD) {
                out.put(e.getKey(), payload);
            }
        }
        return out;
    }

    private static Map<String, SimpleFeedModel.FeedItem> indexPayload(
            JSONObject payload, String projectId, String projectName) {
        Map<String, SimpleFeedModel.FeedItem> idx = new HashMap<>();
        if (payload == null) return idx;
        List<SimpleFeedModel.FeedItem> parsed = SimpleFeedModel.parseBootstrapNeeds(payload, projectId, projectName);
        for (SimpleFeedModel.FeedItem b : parsed) {
            if (b == null) continue;
            if (b.isReviewGroup() && !b.reviewGroupId.isEmpty()) idx.put("rg:" + b.reviewGroupId.trim().toUpperCase(Locale.ROOT), b);
            if (!b.unitUid.isEmpty()) idx.put("u:" + b.unitUid, b);
            if (b.isAutoGroup()) {
                for (String mUid : b.groupMemberUids) {
                    if (mUid != null && !mUid.isEmpty()) idx.putIfAbsent("u:" + mUid, b);
                }
            }
        }
        JSONArray rawNeeds = payload.optJSONArray("needs_you");
        if (rawNeeds != null) {
            JSONObject stub = new JSONObject();
            try { stub.put("id", projectId == null ? "" : projectId).put("name", projectName == null ? "" : projectName); }
            catch (org.json.JSONException ignored) {}
            for (int i = 0; i < rawNeeds.length(); i++) {
                JSONObject raw = rawNeeds.optJSONObject(i);
                if (raw == null) continue;
                String gk = "decision".equalsIgnoreCase(raw.optString("type")) ? "decision" : "review";
                SimpleFeedModel.FeedItem single = SimpleFeedModel.fromBoardItem(stub, raw, gk);
                if (single == null) continue;
                if (single.isReviewGroup() && !single.reviewGroupId.isEmpty()) {
                    idx.putIfAbsent("rg:" + single.reviewGroupId.trim().toUpperCase(Locale.ROOT), single);
                } else if (!single.unitUid.isEmpty()) {
                    idx.putIfAbsent("u:" + single.unitUid, single);
                }
            }
        }
        return idx;
    }

    static List<SimpleFeedModel.FeedItem> mergeBoardAndProjectNeeds(
            JSONObject board, JSONObject curBoot, String curProjId, String curProjName,
            Map<String, JSONObject> extraProjectNeeds) {
        List<SimpleFeedModel.FeedItem> boardItems = SimpleFeedModel.parseBoard(board);
        if (board == null || board.optJSONArray("projects") == null) {
            return SimpleFeedModel.parseBootstrapNeeds(curBoot, curProjId, curProjName);
        }
        if (boardItems.isEmpty()) return boardItems;
        Map<String, JSONObject> combined = new HashMap<>();
        if (extraProjectNeeds != null) combined.putAll(extraProjectNeeds);
        if (curBoot != null && curProjId != null && !curProjId.isEmpty()) combined.put(curProjId, curBoot);
        return enrichItems(boardItems, combined, curProjId, curProjName);
    }

    static List<SimpleFeedModel.FeedItem> enrichItems(
            List<SimpleFeedModel.FeedItem> items, Map<String, JSONObject> extraProjectNeeds) {
        return enrichItems(items, extraProjectNeeds, null, null);
    }

    private static List<SimpleFeedModel.FeedItem> enrichItems(
            List<SimpleFeedModel.FeedItem> items, Map<String, JSONObject> extraProjectNeeds,
            String overridePid, String overridePname) {
        if (items == null || items.isEmpty() || extraProjectNeeds == null || extraProjectNeeds.isEmpty()) return items;
        Map<String, String> names = new HashMap<>();
        for (SimpleFeedModel.FeedItem it : items) {
            if (it != null && !it.projectId.isEmpty()) names.putIfAbsent(it.projectId, it.projectName);
        }
        if (overridePid != null && !overridePid.isEmpty() && overridePname != null && !overridePname.isEmpty()) {
            names.put(overridePid, overridePname);
        }
        Map<String, Map<String, SimpleFeedModel.FeedItem>> byProj = new HashMap<>();
        for (Map.Entry<String, JSONObject> e : extraProjectNeeds.entrySet()) {
            String pid = e.getKey();
            if (pid != null && !pid.isEmpty() && e.getValue() != null) {
                byProj.put(pid, indexPayload(e.getValue(), pid, names.getOrDefault(pid, pid)));
            }
        }
        if (byProj.isEmpty()) return items;
        List<SimpleFeedModel.FeedItem> out = new ArrayList<>(items.size());
        for (SimpleFeedModel.FeedItem item : items) {
            Map<String, SimpleFeedModel.FeedItem> idx = (item == null || item.projectId.isEmpty()) ? null : byProj.get(item.projectId);
            if (idx == null) { out.add(item); continue; }
            SimpleFeedModel.FeedItem enriched = item;
            if (item.isReviewGroup()) {
                SimpleFeedModel.FeedItem rich = idx.get("rg:" + item.reviewGroupId.trim().toUpperCase(Locale.ROOT));
                if (rich != null) enriched = item.enrichFrom(rich);
            } else if (item.isUnit() || item.isAutoGroup()) {
                SimpleFeedModel.FeedItem primary = idx.get("u:" + item.unitUid);
                if (primary != null) enriched = enriched.enrichFrom(primary);
                if (item.isAutoGroup()) {
                    for (String mUid : item.groupMemberUids) {
                        if (mUid == null || mUid.isEmpty() || mUid.equals(item.unitUid)) continue;
                        SimpleFeedModel.FeedItem memberRich = idx.get("u:" + mUid);
                        if (memberRich != null && memberRich != primary) enriched = enriched.enrichFrom(memberRich);
                    }
                }
            }
            out.add(enriched);
        }
        return out;
    }

    static List<String> projectsNeedingHydration(
            List<SimpleFeedModel.FeedItem> items, String curProjId, boolean curBootPresent) {
        if (items == null || items.isEmpty()) return Collections.emptyList();
        Set<String> pids = new LinkedHashSet<>();
        for (SimpleFeedModel.FeedItem it : items) {
            if (pids.size() >= MAX_HYDRATE_PROJECTS) break;
            if (it == null || it.projectId.isEmpty() || it.hasMedia() || !SimpleFeedModel.isActionableHomeItem(it)) continue;
            boolean sameProject = curProjId != null && curProjId.equals(it.projectId);
            int rawMediaCount = it.rawItem == null ? -1 : it.rawItem.optInt("media_count", -1);
            if (it.isReviewGroup()) {
                if (it.rawItem != null && it.rawItem.optJSONArray("members") != null) continue;
                if (rawMediaCount == 0) continue;
                if (!sameProject || !curBootPresent || rawMediaCount > 0) pids.add(it.projectId);
            } else if ((it.isUnit() || it.isAutoGroup()) && (!sameProject || !curBootPresent) && rawMediaCount > 0) {
                pids.add(it.projectId);
            }
        }
        return new ArrayList<>(pids);
    }

    static boolean hasVisibleMediaGain(
            List<SimpleFeedModel.FeedItem> prevVisible, List<SimpleFeedModel.FeedItem> nextVisible) {
        if (nextVisible == null || nextVisible.isEmpty()) return false;
        Map<String, Integer> prevCounts = new HashMap<>();
        if (prevVisible != null) for (SimpleFeedModel.FeedItem it : prevVisible) if (it != null) prevCounts.put(it.stableKey(), it.mediaCount());
        for (SimpleFeedModel.FeedItem it : nextVisible) {
            if (it == null) continue;
            Integer old = prevCounts.get(it.stableKey());
            if (old != null && it.mediaCount() > old) return true;
        }
        return false;
    }

    static void hydrateMissingAsync(
            SimpleFeedPage page, int generation, ArkClient api, AccountSession session,
            List<SimpleFeedModel.FeedItem> items, boolean curBootPresent) {
        if (page == null || api == null || session == null || items == null || items.isEmpty()) return;
        String uk = userKeyOf(session);
        if (uk.isEmpty()) return;
        if (!uk.equals(cacheUserKey)) {
            cacheUserKey = uk;
            PROJECT_PAYLOADS.clear();
            PROJECT_FETCHED_AT.clear();
        }
        List<String> candidates = projectsNeedingHydration(items, session.projectId, curBootPresent);
        if (candidates.isEmpty()) return;
        long now = System.currentTimeMillis();
        List<String> toFetch = new ArrayList<>();
        for (String pid : candidates) {
            Long at = PROJECT_FETCHED_AT.get(pid);
            if (at == null || (now - at) > CACHE_TTL_MS) toFetch.add(pid);
        }
        if (!toFetch.isEmpty()) {
            SimpleFeedCache.runBackground(new FeedMediaHydrator(page, generation, api, uk, toFetch, new ArrayList<>(items)));
        }
    }

    @Override
    public void run() {
        if (api == null) {
            page.onCrossProjectMediaHydrated(generation, items);
            return;
        }
        ArkClient fast = api.copyWithTimeouts(4000, 8000);
        final long deadlineNs = System.nanoTime() + TimeUnit.SECONDS.toNanos(12);
        Map<String, JSONObject> fetched = new HashMap<>();
        long now = System.currentTimeMillis();
        for (String pid : projectIds) {
            if (System.nanoTime() > deadlineNs || !userKey.equals(cacheUserKey)) break;
            JSONObject res = null;
            try { res = fast.forProject(pid).get("/api/project"); }
            catch (Throwable ignored) {}
            if (!userKey.equals(cacheUserKey)) return;
            PROJECT_PAYLOADS.put(pid, res != null ? res : EMPTY_PAYLOAD);
            PROJECT_FETCHED_AT.put(pid, now);
            if (res != null && res.optJSONArray("needs_you") != null) fetched.put(pid, res);
        }
        if (fetched.isEmpty() || !userKey.equals(cacheUserKey)) return;
        List<SimpleFeedModel.FeedItem> enriched = enrichItems(items, fetched);
        if (hasVisibleMediaGain(items, enriched) && userKey.equals(cacheUserKey)) {
            Async.main().post(new FeedMediaHydrator(page, generation, null, null, null, enriched));
        }
    }
}
