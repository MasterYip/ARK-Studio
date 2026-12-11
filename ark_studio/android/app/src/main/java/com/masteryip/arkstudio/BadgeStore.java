/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.Context;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.UnreadBadges;
import com.masteryip.arkstudio.platform.LauncherBadges;
import com.masteryip.arkstudio.ui.Async;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Collections;
import java.util.HashSet;
import java.util.Set;
import java.util.concurrent.CompletableFuture;
import java.util.concurrent.CopyOnWriteArrayList;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;

/**
 * Shared badge & seen-state coordinator scoped by {@code (serverUrl, user, projectId)} with ~20s
 * TTL, best-effort parallel background fetch, listener callbacks, and optimistic seen mutations
 * (T-0256).
 */
final class BadgeStore {
    interface Listener {
        void onBadgesChanged();
    }

    private static final long TTL_MS = 12_000L;
    private static final String PREFS_ASSISTANT = "ark_assistant_badge";
    private static final BadgeStore INSTANCE = new BadgeStore();
    private static final ExecutorService POOL = Executors.newFixedThreadPool(4);
    private static final ExecutorService EXTERNAL_SYNC_POOL = Executors.newSingleThreadExecutor();
    private static final java.util.concurrent.atomic.AtomicInteger PENDING_EXTERNAL_UNREAD =
            new java.util.concurrent.atomic.AtomicInteger(-1);
    private static final java.util.concurrent.atomic.AtomicBoolean EXTERNAL_SYNC_SCHEDULED =
            new java.util.concurrent.atomic.AtomicBoolean(false);

    private static volatile Context appContext;

    static BadgeStore get() {
        return INSTANCE;
    }

    static void init(Context context) {
        if (context != null) {
            appContext = context.getApplicationContext();
        }
    }

    private final CopyOnWriteArrayList<Listener> listeners = new CopyOnWriteArrayList<>();

    private String scope = "";
    private String assistantScope = "";
    private long fetchedAt;
    private boolean fetching;
    private int generation;
    private boolean hasLiveNeeds;

    private String assistantSeenKey = "";
    private String assistantKnownServerKey = "";
    private boolean assistantHasBaseline;
    private boolean assistantLocalUnread;
    private String assistantLocalError = "";

    private volatile UnreadBadges.NeedsBadge needs = UnreadBadges.NeedsBadge.EMPTY;
    private volatile UnreadBadges.SessionBadge sessions = UnreadBadges.SessionBadge.EMPTY;
    private volatile UnreadBadges.InboxBadge inbox = UnreadBadges.InboxBadge.EMPTY;
    private volatile UnreadBadges.BoardBadge board = UnreadBadges.BoardBadge.EMPTY;
    private volatile UnreadBadges.AssistantBadge assistant = UnreadBadges.AssistantBadge.EMPTY;
    private volatile int otherProjectsNew;

    private final Set<String> openedKeys = Collections.synchronizedSet(new HashSet<>());

    private BadgeStore() {}

    static String scopeKey(AccountSession session) {
        if (session == null) return "";
        return session.serverUrl + "\n" + session.user + "\n" + session.projectId;
    }

    static String assistantScopeKey(AccountSession session) {
        if (session == null) return "";
        return session.serverUrl + "\n" + session.user;
    }

    private static String prefsSuffix(String scopeKey) {
        try {
            java.security.MessageDigest md = java.security.MessageDigest.getInstance("SHA-256");
            byte[] digest = md.digest(scopeKey.getBytes(java.nio.charset.StandardCharsets.UTF_8));
            StringBuilder sb = new StringBuilder(16);
            for (int i = 0; i < 8 && i < digest.length; i++) {
                sb.append(String.format(java.util.Locale.ROOT, "%02x", digest[i] & 0xff));
            }
            return sb.toString();
        } catch (Exception ignored) {
            return Integer.toHexString(scopeKey.hashCode());
        }
    }

    void addListener(Listener listener) {
        if (listener != null && !listeners.contains(listener)) listeners.add(listener);
    }

    void removeListener(Listener listener) {
        if (listener != null) listeners.remove(listener);
    }

    UnreadBadges.NeedsBadge needs() { return needs; }
    UnreadBadges.SessionBadge sessions() { return sessions; }
    UnreadBadges.InboxBadge inbox() { return inbox; }
    UnreadBadges.BoardBadge board() { return board; }
    UnreadBadges.AssistantBadge assistant() { return assistant; }
    int otherProjectsNew() { return otherProjectsNew; }

    int launcherUnreadCount() {
        return UnreadBadges.launcherBadgeCount(board, needs, sessions, inbox, otherProjectsNew);
    }

    String sessionUnseen(String sessionId) {
        return sessions.outcomeOf(sessionId);
    }

    synchronized void invalidate() {
        fetchedAt = 0L;
        fetching = false;
        generation++;
        hasLiveNeeds = false;
        openedKeys.clear();
    }

    private synchronized boolean ensureAssistantScope(AccountSession session) {
        String aKey = assistantScopeKey(session);
        if (aKey.equals(assistantScope)) return false;
        assistantScope = aKey;
        assistantLocalUnread = false;
        assistantLocalError = "";
        assistantSeenKey = "";
        assistantKnownServerKey = "";
        assistantHasBaseline = false;
        Context ctx = appContext;
        if (ctx != null && !aKey.isEmpty()) {
            String suffix = prefsSuffix(aKey);
            android.content.SharedPreferences sp = ctx.getSharedPreferences(PREFS_ASSISTANT, Context.MODE_PRIVATE);
            assistantSeenKey = sp.getString("seen_" + suffix, "");
            assistantKnownServerKey = assistantSeenKey;
            assistantHasBaseline = sp.getBoolean("base_" + suffix, false);
        }
        assistant = UnreadBadges.AssistantBadge.EMPTY;
        return true;
    }

    private void persistAssistantSeenLocked() {
        Context ctx = appContext;
        if (ctx == null || assistantScope.isEmpty()) return;
        String suffix = prefsSuffix(assistantScope);
        ctx.getSharedPreferences(PREFS_ASSISTANT, Context.MODE_PRIVATE)
                .edit()
                .putString("seen_" + suffix, assistantSeenKey)
                .putBoolean("base_" + suffix, assistantHasBaseline)
                .apply();
    }

    private synchronized boolean ensureScope(AccountSession session) {
        boolean assistantReset = ensureAssistantScope(session);
        String key = scopeKey(session);
        if (key.equals(scope)) return assistantReset;
        scope = key;
        fetchedAt = 0L;
        fetching = false;
        generation++;
        hasLiveNeeds = false;
        openedKeys.clear();
        needs = UnreadBadges.NeedsBadge.EMPTY;
        sessions = UnreadBadges.SessionBadge.EMPTY;
        inbox = UnreadBadges.InboxBadge.EMPTY;
        board = UnreadBadges.BoardBadge.EMPTY;
        otherProjectsNew = 0;
        return true;
    }

    /** Refreshes all badge endpoints in parallel when TTL expired or {@code force == true}. */
    void refresh(AccountSession session, ArkClient api, boolean force) {
        if (session == null || api == null) return;
        final String targetScope;
        final String targetAssistantScope;
        final int ticket;
        boolean scopeReset;
        synchronized (this) {
            scopeReset = ensureScope(session);
            long now = System.currentTimeMillis();
            if (!force && !scopeReset && (fetching || (fetchedAt > 0L && now - fetchedAt < TTL_MS))) {
                return;
            }
            fetching = true;
            ticket = ++generation;
            targetScope = scope;
            targetAssistantScope = assistantScope;
        }
        if (scopeReset) notifyListeners();

        final String projectId = session.projectId;
        final ArkClient boundedApi = api.copyWithTimeouts(6000, 12000);
        CompletableFuture<JSONObject> fNotices = bestEffort(boundedApi, "/api/agent-sessions/notices", force);
        CompletableFuture<JSONObject> fInbox = bestEffort(boundedApi, "/api/inbox/count", force);
        CompletableFuture<JSONObject> fBoard = bestEffort(boundedApi, "/api/me/board" + (force ? "?fresh=1" : ""), force);
        CompletableFuture<JSONObject> fProjects = bestEffort(boundedApi, "/api/projects", force);
        CompletableFuture<JSONObject> fNeedsNew = bestEffort(boundedApi, "/api/needs/new", true);
        CompletableFuture<JSONObject> fChat = bestEffort(boundedApi, "/api/chat?limit=10", true);

        CompletableFuture.allOf(fNotices, fInbox, fBoard, fProjects, fNeedsNew, fChat).whenComplete((ignored, err) -> {
            JSONObject noticesResp = fNotices.getNow(null);
            JSONObject inboxResp = fInbox.getNow(null);
            JSONObject boardResp = fBoard.getNow(null);
            JSONObject projectsResp = fProjects.getNow(null);
            JSONObject needsNewResp = fNeedsNew.getNow(null);
            JSONObject chatResp = fChat.getNow(null);

            boolean changed = false;
            synchronized (this) {
                if (!targetScope.equals(scope) || ticket != generation) return;
                fetching = false;
                fetchedAt = System.currentTimeMillis();
                if (noticesResp != null) {
                    for (String arrKey : new String[]{"items", "unseen"}) {
                        JSONArray arr = noticesResp.optJSONArray(arrKey);
                        if (arr != null && arr.length() > 0) {
                            JSONArray filtered = new JSONArray();
                            for (int i = 0; i < arr.length(); i++) {
                                JSONObject o = arr.optJSONObject(i);
                                String sid = o == null ? "" : o.optString("id", "");
                                if (!SimpleFeedCache.isOptimisticallyReadSession(sid)) {
                                    filtered.put(arr.opt(i));
                                }
                            }
                            try { noticesResp.put(arrKey, filtered); } catch (Exception ignoredErr) {}
                        }
                    }
                    UnreadBadges.SessionBadge next = UnreadBadges.SessionBadge.fromNotices(noticesResp);
                    if (!next.equals(sessions)) { sessions = next; changed = true; }
                }
                if (inboxResp != null) {
                    UnreadBadges.InboxBadge next = UnreadBadges.InboxBadge.fromCount(inboxResp);
                    if (!next.equals(inbox)) { inbox = next; changed = true; }
                }
                if (boardResp != null) {
                    if (needsNewResp != null) {
                        SimpleFeedCache.applyNeedsNewForProject(boardResp, projectId, needsNewResp);
                    }
                    SimpleFeedCache.applyOptimisticReadOverlay(boardResp);
                    UnreadBadges.BoardBadge next = UnreadBadges.BoardBadge.fromBoard(boardResp);
                    if (!next.equals(board)) { board = next; changed = true; }
                }
                if (projectsResp != null) {
                    int nextOther = UnreadBadges.otherProjectsNew(projectsResp, projectId);
                    if (nextOther != otherProjectsNew) { otherProjectsNew = nextOther; changed = true; }
                    if (!hasLiveNeeds) {
                        UnreadBadges.NeedsBadge fallback = UnreadBadges.projectNeedsFromList(projectsResp, projectId);
                        if (fallback != null && !fallback.equals(needs)) {
                            needs = fallback;
                            changed = true;
                        }
                    }
                }
                if (chatResp != null && targetAssistantScope.equals(assistantScope)) {
                    JSONObject latestMsg = UnreadBadges.AssistantBadge.latestAssistantMessage(
                            chatResp.optJSONArray("messages"));
                    String serverKey = UnreadBadges.AssistantBadge.messageKey(latestMsg);
                    assistantKnownServerKey = UnreadBadges.AssistantBadge.pickNewerKey(
                            assistantKnownServerKey, serverKey);
                    if (!assistantHasBaseline) {
                        assistantHasBaseline = true;
                        assistantSeenKey = UnreadBadges.AssistantBadge.pickNewerKey(
                                assistantSeenKey, assistantKnownServerKey);
                        persistAssistantSeenLocked();
                    } else if (AssistantThread.get().isScreenActive()) {
                        String advanced = UnreadBadges.AssistantBadge.pickNewerKey(
                                assistantSeenKey, assistantKnownServerKey);
                        if (!advanced.equals(assistantSeenKey)) {
                            assistantSeenKey = advanced;
                            persistAssistantSeenLocked();
                        }
                    }
                    UnreadBadges.AssistantBadge next = UnreadBadges.AssistantBadge.evaluate(
                            chatResp,
                            assistantSeenKey,
                            assistantHasBaseline,
                            assistantLocalUnread,
                            assistantLocalError);
                    if (!next.equals(assistant)) {
                        assistant = next;
                        changed = true;
                    }
                }
            }
            if (changed) notifyListeners();
        });
    }

    /** Marks the unified ARK Assistant conversation viewed (monotonically advances seen key). */
    void markAssistantViewed(AccountSession session, String latestKey) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureAssistantScope(session);
            assistantLocalUnread = false;
            assistantLocalError = "";
            assistantHasBaseline = true;
            String highest = UnreadBadges.AssistantBadge.pickNewerKey(assistantSeenKey, assistantKnownServerKey);
            highest = UnreadBadges.AssistantBadge.pickNewerKey(highest, assistant.latestKey);
            highest = UnreadBadges.AssistantBadge.pickNewerKey(highest, latestKey);
            assistantSeenKey = highest;
            assistantKnownServerKey = UnreadBadges.AssistantBadge.pickNewerKey(assistantKnownServerKey, highest);
            persistAssistantSeenLocked();
            UnreadBadges.AssistantBadge next = UnreadBadges.AssistantBadge.of(
                    UnreadBadges.AssistantBadge.State.NONE, assistantSeenKey, "");
            changed = !next.equals(assistant);
            assistant = next;
        }
        if (changed) notifyListeners();
    }

    /** Resets assistant seen watermarks after explicit {@code DELETE /api/chat} history clear. */
    void resetAssistantAfterClear(AccountSession session) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureAssistantScope(session);
            assistantLocalUnread = false;
            assistantLocalError = "";
            assistantHasBaseline = true;
            assistantSeenKey = "";
            assistantKnownServerKey = "";
            persistAssistantSeenLocked();
            UnreadBadges.AssistantBadge next = UnreadBadges.AssistantBadge.EMPTY;
            changed = !next.equals(assistant);
            assistant = next;
        }
        if (changed) notifyListeners();
    }

    /** Clears an unread assistant dot from "Mark all read" without dismissing an active API error dot. */
    void markAssistantUnreadRead(AccountSession session) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureAssistantScope(session);
            assistantLocalUnread = false;
            if (!assistant.isError()) {
                assistantHasBaseline = true;
                String highest = UnreadBadges.AssistantBadge.pickNewerKey(assistantSeenKey, assistantKnownServerKey);
                highest = UnreadBadges.AssistantBadge.pickNewerKey(highest, assistant.latestKey);
                assistantSeenKey = highest;
                assistantKnownServerKey = UnreadBadges.AssistantBadge.pickNewerKey(assistantKnownServerKey, highest);
                persistAssistantSeenLocked();
                UnreadBadges.AssistantBadge next = UnreadBadges.AssistantBadge.of(
                        UnreadBadges.AssistantBadge.State.NONE, assistantSeenKey, "");
                changed = !next.equals(assistant);
                assistant = next;
            } else {
                changed = false;
            }
        }
        if (changed) notifyListeners();
    }

    /** Immediately flags a new unseen assistant reply completed in the background. */
    void recordAssistantUnread(AccountSession session, String latestKey) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureAssistantScope(session);
            assistantLocalUnread = true;
            assistantKnownServerKey = UnreadBadges.AssistantBadge.pickNewerKey(assistantKnownServerKey, latestKey);
            String key = UnreadBadges.AssistantBadge.pickNewerKey(assistant.latestKey, assistantKnownServerKey);
            UnreadBadges.AssistantBadge next = !assistantLocalError.isEmpty()
                    ? UnreadBadges.AssistantBadge.of(
                            UnreadBadges.AssistantBadge.State.ERROR, key, assistantLocalError)
                    : UnreadBadges.AssistantBadge.of(
                            UnreadBadges.AssistantBadge.State.UNREAD, key, "");
            changed = !next.equals(assistant);
            assistant = next;
        }
        if (changed) notifyListeners();
    }

    /** Immediately flags an unseen assistant API error (takes priority over unread dot). */
    void recordAssistantError(AccountSession session, String latestKey, String errorSummary) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureAssistantScope(session);
            String summary = errorSummary == null ? "" : errorSummary.trim();
            assistantLocalError = summary.isEmpty() ? "Assistant API error" : summary;
            assistantKnownServerKey = UnreadBadges.AssistantBadge.pickNewerKey(assistantKnownServerKey, latestKey);
            String key = UnreadBadges.AssistantBadge.pickNewerKey(assistant.latestKey, assistantKnownServerKey);
            UnreadBadges.AssistantBadge next = UnreadBadges.AssistantBadge.of(
                    UnreadBadges.AssistantBadge.State.ERROR, key, assistantLocalError);
            changed = !next.equals(assistant);
            assistant = next;
        }
        if (changed) notifyListeners();
    }

    /** Clears local error dot state when a new turn or retry starts. */
    void clearAssistantError(AccountSession session) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureAssistantScope(session);
            if (assistantLocalError.isEmpty() && !assistant.isError()) return;
            assistantLocalError = "";
            UnreadBadges.AssistantBadge next = assistantLocalUnread
                    ? UnreadBadges.AssistantBadge.of(
                            UnreadBadges.AssistantBadge.State.UNREAD, assistant.latestKey, "")
                    : UnreadBadges.AssistantBadge.of(
                            UnreadBadges.AssistantBadge.State.NONE, assistant.latestKey, "");
            changed = !next.equals(assistant);
            assistant = next;
        }
        if (changed) notifyListeners();
    }

    /** Pushes exact live Needs counts computed by {@link NeedsList} / {@link NeedsSection}. */
    void updateNeeds(AccountSession session, int total, int unseen) {
        if (session == null) return;
        boolean changed;
        synchronized (this) {
            ensureScope(session);
            hasLiveNeeds = true;
            UnreadBadges.NeedsBadge next = new UnreadBadges.NeedsBadge(total, unseen);
            changed = !next.equals(needs);
            needs = next;
        }
        if (changed) notifyListeners();
    }

    /** Optimistically clears a finished/errored session notice if viewing clears it. */
    void markSessionSeenIfClears(AccountSession session, ArkClient api, String id) {
        if (session == null || api == null || id == null || id.isEmpty()) return;
        String outcome = sessionUnseen(id);
        if (outcome.isEmpty() || !UnreadBadges.SessionBadge.clearsOnView(outcome)) return;
        markSessionSeen(session, api, id);
    }

    /**
     * Synchronously applies an optimistically mutated {@code /api/me/board} snapshot to {@link BadgeStore}
     * so bottom-bar and header unread bubbles clear on the exact same frame (0ms) while server sync runs async.
     */
    void syncFromBoardOptimistic(AccountSession session, JSONObject boardJson) {
        if (session == null || boardJson == null) return;
        final String targetScope = scopeKey(session);
        boolean changed = false;
        synchronized (this) {
            if (!targetScope.equals(scope)) ensureScope(session);
            UnreadBadges.BoardBadge nextBoard = UnreadBadges.BoardBadge.fromBoard(boardJson);
            if (!nextBoard.equals(board)) {
                board = nextBoard;
                changed = true;
            }
            UnreadBadges.BoardBadge.ProjectCount pc = nextBoard.perProject.get(session.projectId);
            if (pc != null) {
                UnreadBadges.NeedsBadge nextNeeds = new UnreadBadges.NeedsBadge(pc.total, pc.unseen);
                if (!nextNeeds.equals(needs)) {
                    needs = nextNeeds;
                    changed = true;
                }
            }
            int nextOther = 0;
            for (java.util.Map.Entry<String, UnreadBadges.BoardBadge.ProjectCount> e : nextBoard.perProject.entrySet()) {
                if (!e.getKey().equals(session.projectId)) {
                    nextOther += e.getValue().unseen;
                }
            }
            if (nextOther != otherProjectsNew) {
                otherProjectsNew = nextOther;
                changed = true;
            }
        }
        if (changed) notifyListeners();
    }

    /** Optimistically marks {@code id} seen and syncs {@code POST /api/agent-sessions/notices}. */
    void markSessionSeen(AccountSession session, ArkClient api, String id) {
        if (session == null || api == null || id == null || id.isEmpty()) return;
        SimpleFeedCache.recordOptimisticReadSession(id);
        final String targetScope = scopeKey(session);
        boolean changed = false;
        synchronized (this) {
            if (targetScope.equals(scope)) {
                UnreadBadges.SessionBadge next = sessions.withoutSession(id);
                if (!next.equals(sessions)) {
                    sessions = next;
                    changed = true;
                }
            }
        }
        if (changed) notifyListeners();
        POOL.execute(() -> {
            try {
                JSONObject resp = api.postNoInvalidate("/api/agent-sessions/notices",
                        new JSONObject().put("seen", new JSONArray().put(id)));
                if (resp != null) {
                    boolean updated = false;
                    synchronized (this) {
                        if (targetScope.equals(scope)) {
                            UnreadBadges.SessionBadge next = UnreadBadges.SessionBadge.fromNotices(resp);
                            if (!next.equals(sessions)) {
                                sessions = next;
                                updated = true;
                            }
                            fetchedAt = 0L;
                        }
                    }
                    if (updated) notifyListeners();
                }
            } catch (Exception ignored) {
                // Silent on read-only phones, 403, 404 or offline.
            }
        });
    }

    /**
     * Optimistically records that the user opened a unit/review card and posts
     * {@code POST /api/needs/seen {items:[key], opened:[key]}}, gracefully ignoring 403 on
     * read-only phones.
     */
    void markUnitOpened(AccountSession session, ArkClient api, String key) {
        markUnitOpenedForProject(session, api, session == null ? "" : session.projectId, key);
    }

    /**
     * Optimistically records that the user opened a unit/review card in {@code projectId} (which may
     * differ from {@code session.projectId} when browsing another project's card without switching)
     * and syncs {@code POST /api/needs/seen} asynchronously via {@code X-ARK-Project}.
     */
    void markUnitOpenedForProject(AccountSession session, ArkClient api, String projectId, String key) {
        if (session == null || api == null || key == null || key.isEmpty()) return;
        final String normKey = key.contains(":") ? key : ("u:" + key);
        final String targetProj = (projectId == null || projectId.trim().isEmpty())
                ? session.projectId : projectId.trim();
        final boolean sameProject = targetProj.equals(session.projectId);
        SimpleFeedCache.recordOptimisticReadKey(normKey);
        final String targetScope = scopeKey(session);
        final String dedupeKey = targetProj + "|" + normKey;
        boolean optimisticChanged = false;
        synchronized (this) {
            if (!targetScope.equals(scope)) ensureScope(session);
            if (!openedKeys.add(dedupeKey)) return;
            if (sameProject && needs.unseen > 0) {
                needs = new UnreadBadges.NeedsBadge(needs.total, Math.max(0, needs.unseen - 1));
                optimisticChanged = true;
            }
        }
        if (optimisticChanged) notifyListeners();
        final ArkClient scopedApi = sameProject ? api : api.forProject(targetProj);
        POOL.execute(() -> {
            try {
                JSONArray arr = new JSONArray().put(normKey);
                JSONObject resp = scopedApi.post("/api/needs/seen",
                        new JSONObject().put("items", arr).put("opened", arr));
                boolean changed = false;
                synchronized (this) {
                    if (targetScope.equals(scope)) {
                        if (sameProject && resp != null && resp.has("review_new") && resp.has("review_total")) {
                            UnreadBadges.NeedsBadge next = new UnreadBadges.NeedsBadge(
                                    resp.optInt("review_total", needs.total),
                                    resp.optInt("review_new", needs.unseen));
                            if (!next.equals(needs)) {
                                needs = next;
                                changed = true;
                            }
                        }
                        fetchedAt = 0L;
                    }
                }
                if (changed) notifyListeners();
            } catch (Exception ignored) {
                // Gracefully ignore 403 on read-only phones, 404, or offline.
            }
        });
    }

    /** Explicit Mark read / Mark unread toggle from {@link NodeMenu}. */
    void setUnitUnread(BaseActivity a, String uid, boolean unread, Runnable onDone) {
        if (a == null || a.session == null || a.api == null || uid == null || uid.isEmpty()) return;
        final String key = uid.contains(":") ? uid : ("u:" + uid);
        final String targetScope = scopeKey(a.session);
        Async.run(a, () -> {
            JSONObject body = new JSONObject();
            JSONArray arr = new JSONArray().put(key);
            if (unread) {
                body.put("unopened", arr);
            } else {
                body.put("items", arr).put("opened", arr);
            }
            return a.api.post("/api/needs/seen", body);
        }, resp -> {
            boolean changed = false;
            synchronized (this) {
                if (targetScope.equals(scope)) {
                    String dedupeKey = a.session.projectId + "|" + key;
                    if (unread) openedKeys.remove(dedupeKey);
                    else openedKeys.add(dedupeKey);
                    if (resp != null && resp.has("review_new") && resp.has("review_total")) {
                        UnreadBadges.NeedsBadge next = new UnreadBadges.NeedsBadge(
                                resp.optInt("review_total", needs.total),
                                resp.optInt("review_new", needs.unseen));
                        if (!next.equals(needs)) {
                            needs = next;
                            changed = true;
                        }
                    }
                    fetchedAt = 0L;
                }
            }
            if (changed) notifyListeners();
            if (onDone != null) onDone.run();
        }, a::toastError);
    }

    private static CompletableFuture<JSONObject> bestEffort(ArkClient api, String path, boolean fresh) {
        return CompletableFuture.supplyAsync(() -> {
            try {
                return fresh ? api.getFresh(path) : api.get(path);
            } catch (Exception ignored) {
                return null;
            }
        }, POOL);
    }

    static void syncExternalBadgesAsync(Context context, int unread) {
        if (context == null) return;
        final Context app = context.getApplicationContext();
        if (app == null) return;
        PENDING_EXTERNAL_UNREAD.set(Math.max(0, unread));
        if (!EXTERNAL_SYNC_SCHEDULED.compareAndSet(false, true)) return;
        EXTERNAL_SYNC_POOL.execute(() -> {
            try {
                while (true) {
                    int target = PENDING_EXTERNAL_UNREAD.getAndSet(-1);
                    if (target < 0) {
                        EXTERNAL_SYNC_SCHEDULED.set(false);
                        if (PENDING_EXTERNAL_UNREAD.get() < 0
                                || !EXTERNAL_SYNC_SCHEDULED.compareAndSet(false, true)) {
                            return;
                        }
                        continue;
                    }
                    try {
                        LauncherBadges.sync(app, target);
                        BoardWidgetProvider.syncUnread(app, target);
                    } catch (Throwable ignored) {}
                }
            } catch (Throwable ignored) {
                EXTERNAL_SYNC_SCHEDULED.set(false);
            }
        });
    }

    private void notifyListeners() {
        Context ctx = appContext;
        if (ctx != null) {
            syncExternalBadgesAsync(ctx, launcherUnreadCount());
        }
        Async.main().post(() -> {
            for (Listener l : listeners) {
                try {
                    l.onBadgesChanged();
                } catch (RuntimeException ignored) {
                    // Isolate listener errors.
                }
            }
        });
    }
}
