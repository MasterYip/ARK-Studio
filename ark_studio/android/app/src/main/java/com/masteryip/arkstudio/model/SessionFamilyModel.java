/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.HashMap;
import java.util.HashSet;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.function.Function;

/**
 * Pure JVM model that folds child sessions ({@code parent_id}, {@code side_chat_of},
 * {@code forked_from}) beneath their top-most existing root session, aligned with Web
 * {@code session-model.js#foldChildSessions()} and Go {@code runtime_pulse.go} rollup (T-1119).
 */
public final class SessionFamilyModel {
    private SessionFamilyModel() {}

    public static final int REL_NONE = 0;
    public static final int REL_SUBAGENT = 1;
    public static final int REL_SIDE_CHAT = 2;
    public static final int REL_FORK = 3;

    public static final int ALERT_PENDING = 0;
    public static final int ALERT_ERRORED = 1;
    public static final int ALERT_WAITING = 2;
    public static final int ALERT_UNREAD = 3;

    public static final class Family implements Comparable<Family> {
        public final JSONObject root;
        public final String rootId;
        public final List<JSONObject> children;
        public final int[] childDepths;
        public final int runningChildCount;
        public final int totalRunningCount;
        public final int pendingChildApprovals;
        public final boolean hasErroredChild;
        public final boolean hasWaitingChild;
        public final boolean isOrphanChildRoot;
        public final int rootRelation;
        public final int effectiveSortRank;
        public final String effectiveLastActivityAt;

        Family(
                JSONObject root,
                String rootId,
                List<JSONObject> children,
                int[] childDepths,
                int runningChildCount,
                int totalRunningCount,
                int pendingChildApprovals,
                boolean hasErroredChild,
                boolean hasWaitingChild,
                boolean isOrphanChildRoot,
                int rootRelation,
                int effectiveSortRank,
                String effectiveLastActivityAt) {
            this.root = root;
            this.rootId = rootId;
            this.children = children;
            this.childDepths = childDepths;
            this.runningChildCount = runningChildCount;
            this.totalRunningCount = totalRunningCount;
            this.pendingChildApprovals = pendingChildApprovals;
            this.hasErroredChild = hasErroredChild;
            this.hasWaitingChild = hasWaitingChild;
            this.isOrphanChildRoot = isOrphanChildRoot;
            this.rootRelation = rootRelation;
            this.effectiveSortRank = effectiveSortRank;
            this.effectiveLastActivityAt = effectiveLastActivityAt == null ? "" : effectiveLastActivityAt;
        }

        public boolean hasChildren() {
            return !children.isEmpty();
        }

        @Override
        public int compareTo(Family other) {
            int rankCmp = Integer.compare(this.effectiveSortRank, other.effectiveSortRank);
            if (rankCmp != 0) return rankCmp;
            int atCmp = other.effectiveLastActivityAt.compareTo(this.effectiveLastActivityAt);
            if (atCmp != 0) return atCmp;
            return this.rootId.compareTo(other.rootId);
        }
    }

    public static final class FoldResult {
        public final List<Family> families;
        public final int totalSessionCount;
        public final int totalRunningCount;
        public final int totalChildCount;

        FoldResult(List<Family> families, int totalSessionCount, int totalRunningCount, int totalChildCount) {
            this.families = families;
            this.totalSessionCount = totalSessionCount;
            this.totalRunningCount = totalRunningCount;
            this.totalChildCount = totalChildCount;
        }
    }

    /** Returns the parent session id for folding: parent_id -> side_chat_of -> forked_from. */
    public static String parentKey(JSONObject session) {
        if (session == null) return "";
        String p = clean(session.optString("parent_id", ""));
        if (!p.isEmpty()) return p;
        String sc = clean(session.optString("side_chat_of", ""));
        if (!sc.isEmpty()) return sc;
        return clean(session.optString("forked_from", ""));
    }

    /** Classifies why a session is a child/branch session, or {@link #REL_NONE} for a main session. */
    public static int relationOf(JSONObject session) {
        if (session == null) return REL_NONE;
        String rel = clean(session.optString("relation", ""));
        if ("fork".equalsIgnoreCase(rel)) return REL_FORK;
        if ("side_chat".equalsIgnoreCase(rel)) return REL_SIDE_CHAT;
        if ("subagent".equalsIgnoreCase(rel)) return REL_SUBAGENT;
        if (!clean(session.optString("side_chat_of", "")).isEmpty()) return REL_SIDE_CHAT;
        if (!clean(session.optString("forked_from", "")).isEmpty()) return REL_FORK;
        if (!clean(session.optString("parent_id", "")).isEmpty()) return REL_SUBAGENT;
        return REL_NONE;
    }

    /** Child relation guaranteed non-zero (falls back to {@link #REL_SUBAGENT}). */
    public static int childRelation(JSONObject session) {
        int r = relationOf(session);
        return r == REL_NONE ? REL_SUBAGENT : r;
    }

    /**
     * Folds child/side-chat/fork sessions beneath their top-most existing root session.
     * Cycle-safe, orphan-safe, and transitively sorted by family status rank + latest activity.
     */
    public static FoldResult fold(List<JSONObject> visibleSessions) {
        if (visibleSessions == null || visibleSessions.isEmpty()) {
            return new FoldResult(Collections.emptyList(), 0, 0, 0);
        }

        List<JSONObject> cleanList = new ArrayList<>(visibleSessions.size());
        Map<String, JSONObject> byId = new LinkedHashMap<>();
        Map<JSONObject, String> assignedIds = new HashMap<>();
        int anonCounter = 0;
        for (JSONObject s : visibleSessions) {
            if (s == null) continue;
            String id = clean(s.optString("id", ""));
            if (id.isEmpty()) id = "__anon_" + (++anonCounter);
            if (byId.containsKey(id)) continue;
            byId.put(id, s);
            assignedIds.put(s, id);
            cleanList.add(s);
        }
        if (cleanList.isEmpty()) {
            return new FoldResult(Collections.emptyList(), 0, 0, 0);
        }

        Map<String, String> rootIdOf = new HashMap<>(cleanList.size());
        Map<String, Integer> depthOf = new HashMap<>(cleanList.size());
        for (JSONObject s : cleanList) {
            String sid = assignedIds.get(s);
            List<String> path = new ArrayList<>();
            Map<String, Integer> visitedIdx = new HashMap<>();
            String cur = sid;
            String resolvedRoot = sid;
            int depth = 0;
            while (true) {
                visitedIdx.put(cur, path.size());
                path.add(cur);
                String p = parentKey(byId.get(cur));
                if (p.isEmpty() || !byId.containsKey(p)) {
                    resolvedRoot = cur;
                    depth = path.size() - 1;
                    break;
                }
                Integer cycleStart = visitedIdx.get(p);
                if (cycleStart != null) {
                    String best = path.get(cycleStart);
                    for (int i = cycleStart + 1; i < path.size(); i++) {
                        if (path.get(i).compareTo(best) < 0) best = path.get(i);
                    }
                    resolvedRoot = best;
                    depth = sid.equals(best) ? 0 : Math.max(1, path.size() - 1);
                    break;
                }
                cur = p;
            }
            rootIdOf.put(sid, resolvedRoot);
            int declaredDepth = Math.max(0, s.optInt("depth", 0));
            depthOf.put(sid, sid.equals(resolvedRoot) ? 0 : Math.max(1, Math.max(depth, declaredDepth)));
        }

        Map<String, List<JSONObject>> childrenByRoot = new LinkedHashMap<>();
        List<String> rootIds = new ArrayList<>();
        Set<String> rootIdSet = new HashSet<>();
        for (JSONObject s : cleanList) {
            String sid = assignedIds.get(s);
            String rid = rootIdOf.get(sid);
            if (rid == null || rid.equals(sid)) {
                if (rootIdSet.add(sid)) rootIds.add(sid);
            } else {
                if (rootIdSet.add(rid)) rootIds.add(rid);
                List<JSONObject> list = childrenByRoot.get(rid);
                if (list == null) {
                    list = new ArrayList<>();
                    childrenByRoot.put(rid, list);
                }
                list.add(s);
            }
        }

        List<Family> families = new ArrayList<>(rootIds.size());
        int totalRunning = 0;
        int totalChildren = 0;
        for (String rid : rootIds) {
            JSONObject root = byId.get(rid);
            if (root == null) continue;
            List<JSONObject> kids = childrenByRoot.get(rid);
            int[] depths;
            if (kids == null || kids.isEmpty()) {
                kids = Collections.emptyList();
                depths = new int[0];
            } else {
                kids.sort((a, b) -> compareSessions(a, assignedIds.get(a), b, assignedIds.get(b)));
                depths = new int[kids.size()];
                for (int i = 0; i < kids.size(); i++) {
                    depths[i] = depthOf.getOrDefault(assignedIds.get(kids.get(i)), 1);
                }
                kids = Collections.unmodifiableList(kids);
            }

            boolean rootActive = Transcript.isActive(root);
            int runningKids = 0;
            int pendingKids = 0;
            boolean erroredKid = false;
            boolean waitingKid = false;
            int bestRank = effectiveStatusRank(root);
            String latestAt = activityTimestamp(root);

            for (JSONObject kid : kids) {
                String st = Transcript.shownStatus(kid);
                int r = effectiveStatusRank(kid);
                if (r < bestRank) bestRank = r;
                String kidAt = activityTimestamp(kid);
                if (kidAt.compareTo(latestAt) > 0) latestAt = kidAt;
                if (Transcript.isActive(kid)) runningKids++;
                int pa = pendingApprovals(kid);
                pendingKids += pa;
                if ("errored".equals(st) || "failed".equals(st)) erroredKid = true;
                if ("waiting".equals(st) || pa > 0) waitingKid = true;
            }

            int familyRunning = (rootActive ? 1 : 0) + runningKids;
            totalRunning += familyRunning;
            totalChildren += kids.size();

            String rootParentKey = parentKey(root);
            int rootRel = relationOf(root);
            boolean orphanRoot = rootRel != REL_NONE && (rootParentKey.isEmpty() || !byId.containsKey(rootParentKey));

            families.add(new Family(
                    root, rid, kids, depths, runningKids, familyRunning,
                    pendingKids, erroredKid, waitingKid, orphanRoot, rootRel, bestRank, latestAt));
        }

        Collections.sort(families);

        return new FoldResult(Collections.unmodifiableList(families), cleanList.size(), totalRunning, totalChildren);
    }

    /**
     * Computes aggregated alert counts across all folded children of a family:
     * {@code [pendingApprovals, erroredCount, waitingCount, unreadCount]}.
     */
    public static int[] summarizeChildBadges(
            Family family,
            Function<String, String> unseenLookup,
            Map<String, String> boardStateById,
            Set<String> doneUnreadIds) {
        int[] out = new int[4];
        if (family == null || family.children.isEmpty()) return out;
        for (JSONObject child : family.children) {
            String cid = clean(child.optString("id", ""));
            int pa = pendingApprovals(child);
            out[ALERT_PENDING] += pa;
            String status = Transcript.shownStatus(child);
            String unseen = unseenLookup != null ? clean(unseenLookup.apply(cid)) : "";
            String board = boardStateById != null ? clean(boardStateById.get(cid)) : "";
            boolean doneUnread = doneUnreadIds != null && doneUnreadIds.contains(cid);
            boolean isErr = "errored".equals(status) || "failed".equals(status)
                    || "error".equals(unseen) || "error".equals(board);
            boolean isWait = !isErr && (pa > 0 || "waiting".equals(status)
                    || "waiting".equals(unseen) || "waiting".equals(board));
            if (isErr) {
                out[ALERT_ERRORED]++;
            } else if (isWait) {
                out[ALERT_WAITING]++;
            } else if (!unseen.isEmpty() || doneUnread) {
                out[ALERT_UNREAD]++;
            }
        }
        return out;
    }

    public static boolean hasAnyAlert(int[] alerts) {
        return alerts != null && alerts.length >= 4
                && (alerts[ALERT_PENDING] > 0 || alerts[ALERT_ERRORED] > 0
                || alerts[ALERT_WAITING] > 0 || alerts[ALERT_UNREAD] > 0);
    }

    public static int pendingApprovals(JSONObject s) {
        if (s == null) return 0;
        JSONObject approvals = s.optJSONObject("approvals");
        if (approvals != null) return Math.max(0, approvals.optInt("pending", 0));
        return Math.max(0, s.optInt("approvals_pending", 0));
    }

    private static int effectiveStatusRank(JSONObject s) {
        int r = Transcript.sortRank(Transcript.shownStatus(s));
        if (pendingApprovals(s) > 0) {
            int waitRank = Transcript.sortRank("waiting");
            if (waitRank < r) r = waitRank;
        }
        return r;
    }

    private static int compareSessions(JSONObject a, String idA, JSONObject b, String idB) {
        int rank = Integer.compare(effectiveStatusRank(a), effectiveStatusRank(b));
        if (rank != 0) return rank;
        int at = activityTimestamp(b).compareTo(activityTimestamp(a));
        if (at != 0) return at;
        return (idA == null ? "" : idA).compareTo(idB == null ? "" : idB);
    }

    private static String activityTimestamp(JSONObject s) {
        if (s == null) return "";
        String at = clean(s.optString("last_activity_at", ""));
        if (!at.isEmpty()) return at;
        at = clean(s.optString("updated_at", ""));
        if (!at.isEmpty()) return at;
        return clean(s.optString("created_at", ""));
    }

    private static String clean(String raw) {
        if (raw == null) return "";
        String s = raw.trim();
        return "null".equalsIgnoreCase(s) ? "" : s;
    }
}
