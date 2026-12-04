package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.data.AccountSession;
import com.masteryip.arkstudio.model.UnreadBadges;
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

    private static final long TTL_MS = 20_000L;
    private static final BadgeStore INSTANCE = new BadgeStore();
    private static final ExecutorService POOL = Executors.newFixedThreadPool(4);

    static BadgeStore get() {
        return INSTANCE;
    }

    private final CopyOnWriteArrayList<Listener> listeners = new CopyOnWriteArrayList<>();

    private String scope = "";
    private long fetchedAt;
    private boolean fetching;
    private int generation;
    private boolean hasLiveNeeds;

    private volatile UnreadBadges.NeedsBadge needs = UnreadBadges.NeedsBadge.EMPTY;
    private volatile UnreadBadges.SessionBadge sessions = UnreadBadges.SessionBadge.EMPTY;
    private volatile UnreadBadges.InboxBadge inbox = UnreadBadges.InboxBadge.EMPTY;
    private volatile UnreadBadges.BoardBadge board = UnreadBadges.BoardBadge.EMPTY;
    private volatile int otherProjectsNew;

    private final Set<String> openedKeys = Collections.synchronizedSet(new HashSet<>());

    private BadgeStore() {}

    static String scopeKey(AccountSession session) {
        if (session == null) return "";
        return session.serverUrl + "\n" + session.user + "\n" + session.projectId;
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
    int otherProjectsNew() { return otherProjectsNew; }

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

    private synchronized boolean ensureScope(AccountSession session) {
        String key = scopeKey(session);
        if (key.equals(scope)) return false;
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

    /** Refreshes all 4 badge endpoints in parallel when TTL expired or {@code force == true}. */
    void refresh(AccountSession session, ArkClient api, boolean force) {
        if (session == null || api == null) return;
        final String targetScope;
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
        }
        if (scopeReset) notifyListeners();

        final String projectId = session.projectId;
        final ArkClient boundedApi = api.copyWithTimeouts(6000, 12000);
        CompletableFuture<JSONObject> fNotices = bestEffort(boundedApi, "/api/agent-sessions/notices", force);
        CompletableFuture<JSONObject> fInbox = bestEffort(boundedApi, "/api/inbox/count", force);
        CompletableFuture<JSONObject> fBoard = bestEffort(boundedApi, "/api/me/board" + (force ? "?fresh=1" : ""), force);
        CompletableFuture<JSONObject> fProjects = bestEffort(boundedApi, "/api/projects", force);

        CompletableFuture.allOf(fNotices, fInbox, fBoard, fProjects).whenComplete((ignored, err) -> {
            JSONObject noticesResp = fNotices.getNow(null);
            JSONObject inboxResp = fInbox.getNow(null);
            JSONObject boardResp = fBoard.getNow(null);
            JSONObject projectsResp = fProjects.getNow(null);

            boolean changed = false;
            synchronized (this) {
                if (!targetScope.equals(scope) || ticket != generation) return;
                fetching = false;
                fetchedAt = System.currentTimeMillis();
                if (noticesResp != null) {
                    UnreadBadges.SessionBadge next = UnreadBadges.SessionBadge.fromNotices(noticesResp);
                    if (!next.equals(sessions)) { sessions = next; changed = true; }
                }
                if (inboxResp != null) {
                    UnreadBadges.InboxBadge next = UnreadBadges.InboxBadge.fromCount(inboxResp);
                    if (!next.equals(inbox)) { inbox = next; changed = true; }
                }
                if (boardResp != null) {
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
            }
            if (changed) notifyListeners();
        });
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

    /** Optimistically marks {@code id} seen and syncs {@code POST /api/agent-sessions/notices}. */
    void markSessionSeen(AccountSession session, ArkClient api, String id) {
        if (session == null || api == null || id == null || id.isEmpty()) return;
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
        if (session == null || api == null || key == null || key.isEmpty()) return;
        final String normKey = key.contains(":") ? key : ("u:" + key);
        final String targetScope = scopeKey(session);
        synchronized (this) {
            if (!targetScope.equals(scope)) ensureScope(session);
            if (!openedKeys.add(normKey)) return;
        }
        POOL.execute(() -> {
            try {
                JSONArray arr = new JSONArray().put(normKey);
                JSONObject resp = api.postNoInvalidate("/api/needs/seen",
                        new JSONObject().put("items", arr).put("opened", arr));
                boolean changed = false;
                synchronized (this) {
                    if (targetScope.equals(scope)) {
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
                    if (unread) openedKeys.remove(key);
                    else openedKeys.add(key);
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

    private void notifyListeners() {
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
