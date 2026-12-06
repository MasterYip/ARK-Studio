package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Collections;
import java.util.Iterator;
import java.util.LinkedHashMap;
import java.util.Map;
import java.util.Objects;

/**
 * Pure badge state models for unread bubbles and seen-state sync across all 7 native surfaces
 * (T-0256), matching the Web app's Needs, Session Notices, Inbox, My Board and Project Switcher
 * semantics.
 */
public final class UnreadBadges {
    private UnreadBadges() {}

    /** Formats a positive badge count capped at {@code "99+"}, or empty string when {@code <= 0}. */
    public static String cap(int n) {
        if (n <= 0) return "";
        return n > 99 ? "99+" : String.valueOf(n);
    }

    /**
     * Computes the total unread count to display on the Android home-screen app icon badge
     * ("桌面应用消息气泡"), preferring cross-project {@link BoardBadge} when populated and falling
     * back to the sum of current-project needs, sessions, inbox, and other projects.
     */
    public static int launcherBadgeCount(
            BoardBadge board,
            NeedsBadge needs,
            SessionBadge sessions,
            InboxBadge inbox,
            int otherProjectsNew) {
        int inboxUnseen = inbox == null ? 0 : Math.max(0, inbox.unseen);
        if (board != null && !board.perProject.isEmpty()) {
            return Math.min(999, Math.max(0, board.totalNew) + inboxUnseen);
        }
        int n = needs == null ? 0 : Math.max(0, needs.unseen);
        int s = sessions == null ? 0 : Math.max(0, sessions.count);
        int o = Math.max(0, otherProjectsNew);
        return Math.min(999, n + s + inboxUnseen + o);
    }

    // ------------------------------------------------------------- NeedsBadge

    public static final class NeedsBadge {
        public enum State { NONE, NEW, SEEN }

        public static final NeedsBadge EMPTY = new NeedsBadge(0, 0);

        public final int total;
        public final int unseen;
        public final State state;
        public final String label;

        public NeedsBadge(int total, int unseen) {
            this(total, unseen, false);
        }

        private NeedsBadge(int total, int unseen, boolean labelUsesTotal) {
            this.total = Math.max(0, total);
            this.unseen = Math.max(0, Math.min(this.total, unseen));
            if (this.unseen > 0) {
                this.state = State.NEW;
                this.label = cap(labelUsesTotal ? this.total : this.unseen);
            } else if (this.total > 0) {
                this.state = State.SEEN;
                this.label = cap(this.total);
            } else {
                this.state = State.NONE;
                this.label = "";
            }
        }

        /**
         * Home-tab badge variant whose pill number always reflects total pending items across the
         * filtered scope, highlighted amber ({@link State#NEW}) whenever any item is unread and
         * grey ({@link State#SEEN}) once all pending items have been read.
         */
        public static NeedsBadge withTotalLabel(int total, int unseen) {
            return new NeedsBadge(total, unseen, true);
        }

        public NeedsBadge decrementUnseen() {
            if (unseen <= 0) return this;
            return new NeedsBadge(total, unseen - 1);
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof NeedsBadge)) return false;
            NeedsBadge other = (NeedsBadge) o;
            return total == other.total && unseen == other.unseen && state == other.state;
        }

        @Override
        public int hashCode() {
            return Objects.hash(total, unseen, state);
        }
    }

    // ----------------------------------------------------------- SessionBadge

    public static final class SessionBadge {
        public enum State { NONE, NEW, ERROR }

        public static final SessionBadge EMPTY = new SessionBadge(
                0, 0, 0, 0, Collections.emptyMap());

        /** Lightweight aggregate badge for Simple Mode Messages tab (replies + mentions + waiting + unseen sessions). */
        public static SessionBadge ofCount(int totalCount, boolean hasError) {
            int n = Math.max(0, totalCount);
            if (n == 0) return EMPTY;
            return new SessionBadge(n, hasError ? 0 : n, hasError ? 1 : 0, 0, Collections.emptyMap());
        }

        public final int count;
        public final int done;
        public final int errors;
        public final int waiting;
        public final State state;
        public final String label;
        public final Map<String, String> unseenById;

        private SessionBadge(int count, int done, int errors, int waiting, Map<String, String> unseenById) {
            this.count = Math.max(0, count);
            this.done = Math.max(0, done);
            this.errors = Math.max(0, errors);
            this.waiting = Math.max(0, waiting);
            this.unseenById = Collections.unmodifiableMap(new LinkedHashMap<>(unseenById));
            if (this.errors > 0) {
                this.state = State.ERROR;
            } else if (this.count > 0) {
                this.state = State.NEW;
            } else {
                this.state = State.NONE;
            }
            this.label = cap(this.count);
        }

        /**
         * Parses {@code GET/POST /api/agent-sessions/notices}.
         * Respects Desktop {@code prefs.done_unread} (T-0300): when {@code prefs} explicitly
         * sets {@code done_unread=false}, cleanly finished ({@code outcome=="done"}) sessions
         * are excluded from unread badge counts and {@link #unseenById}.
         */
        public static SessionBadge fromNotices(JSONObject resp) {
            if (resp == null) return EMPTY;
            JSONObject prefs = resp.optJSONObject("prefs");
            boolean allowDone = prefs == null || !prefs.has("done_unread")
                    || prefs.optBoolean("done_unread", false);
            Map<String, String> byId = new LinkedHashMap<>();
            int done = 0;
            int errors = 0;
            int waiting = 0;
            JSONArray items = resp.optJSONArray("items");
            if (items != null) {
                for (int i = 0; i < items.length(); i++) {
                    JSONObject item = items.optJSONObject(i);
                    if (item == null) continue;
                    String id = item.optString("id", "").trim();
                    if (id.isEmpty()) continue;
                    String outcome = item.optString("outcome", "").trim();
                    if (outcome.isEmpty()) outcome = "done";
                    if (!allowDone && "done".equals(outcome)) continue;
                    byId.put(id, outcome);
                    if ("error".equals(outcome)) errors++;
                    else if ("waiting".equals(outcome)) waiting++;
                    else done++;
                }
            }
            if (items == null && byId.isEmpty()) {
                done = allowDone ? Math.max(0, resp.optInt("done", 0)) : 0;
                errors = Math.max(0, resp.optInt("errors", 0));
                waiting = Math.max(0, resp.optInt("waiting", 0));
                int total = done + errors + waiting;
                return new SessionBadge(total, done, errors, waiting, byId);
            }
            int total = byId.size();
            return new SessionBadge(total, done, errors, waiting, byId);
        }

        /**
         * Returns {@code true} when viewing a session should automatically mark its notice seen.
         * Finished ({@code "done"}) and failed ({@code "error"}) turns clear on view;
         * {@code "waiting"} turns stay until the person replies or explicitly marks them handled.
         */
        public static boolean clearsOnView(String outcome) {
            return !"waiting".equals(outcome);
        }

        public String outcomeOf(String sessionId) {
            if (sessionId == null || sessionId.isEmpty()) return "";
            String out = unseenById.get(sessionId);
            return out == null ? "" : out;
        }

        /** Returns an updated badge after optimistically marking {@code sessionId} seen. */
        public SessionBadge withoutSession(String sessionId) {
            if (sessionId == null || !unseenById.containsKey(sessionId)) return this;
            Map<String, String> next = new LinkedHashMap<>(unseenById);
            String removed = next.remove(sessionId);
            int nextDone = done;
            int nextErrors = errors;
            int nextWaiting = waiting;
            if ("error".equals(removed)) nextErrors = Math.max(0, nextErrors - 1);
            else if ("waiting".equals(removed)) nextWaiting = Math.max(0, nextWaiting - 1);
            else nextDone = Math.max(0, nextDone - 1);
            return new SessionBadge(next.size(), nextDone, nextErrors, nextWaiting, next);
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof SessionBadge)) return false;
            SessionBadge other = (SessionBadge) o;
            return count == other.count && done == other.done && errors == other.errors
                    && waiting == other.waiting && unseenById.equals(other.unseenById);
        }

        @Override
        public int hashCode() {
            return Objects.hash(count, done, errors, waiting, unseenById);
        }
    }

    // ------------------------------------------------------------- InboxBadge

    public static final class InboxBadge {
        public enum State { NONE, NEW, SEEN }

        public static final InboxBadge EMPTY = new InboxBadge(0, 0);

        public final int unseen;
        public final int open;
        public final State state;
        public final String label;

        public InboxBadge(int unseen, int open) {
            this.unseen = Math.max(0, unseen);
            this.open = Math.max(0, open);
            if (this.unseen > 0) {
                this.state = State.NEW;
                this.label = cap(this.unseen);
            } else if (this.open > 0) {
                this.state = State.SEEN;
                this.label = cap(this.open);
            } else {
                this.state = State.NONE;
                this.label = "";
            }
        }

        /** Parses {@code GET /api/inbox/count} ({@code {open, unseen}}). */
        public static InboxBadge fromCount(JSONObject resp) {
            if (resp == null) return EMPTY;
            return new InboxBadge(resp.optInt("unseen", 0), resp.optInt("open", 0));
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof InboxBadge)) return false;
            InboxBadge other = (InboxBadge) o;
            return unseen == other.unseen && open == other.open && state == other.state;
        }

        @Override
        public int hashCode() {
            return Objects.hash(unseen, open, state);
        }
    }

    // ------------------------------------------------------------- BoardBadge

    public static final class BoardBadge {
        public static final class ProjectCount {
            public final int unseen;
            public final int total;

            public ProjectCount(int unseen, int total) {
                this.unseen = Math.max(0, unseen);
                this.total = Math.max(0, total);
            }

            @Override
            public boolean equals(Object o) {
                if (this == o) return true;
                if (!(o instanceof ProjectCount)) return false;
                ProjectCount other = (ProjectCount) o;
                return unseen == other.unseen && total == other.total;
            }

            @Override
            public int hashCode() {
                return Objects.hash(unseen, total);
            }
        }

        public static final BoardBadge EMPTY = new BoardBadge(0, Collections.emptyMap());

        public final int totalNew;
        public final String label;
        public final Map<String, ProjectCount> perProject;

        private BoardBadge(int totalNew, Map<String, ProjectCount> perProject) {
            this.totalNew = Math.max(0, totalNew);
            this.label = cap(this.totalNew);
            this.perProject = Collections.unmodifiableMap(new LinkedHashMap<>(perProject));
        }

        /**
         * Parses {@code GET /api/me/board} into cross-project unread count and per-project counts,
         * aligned with Desktop T-0300 ({@code session_prefs.done_unread}) and Review Group batch
         * reply deduplication so Full Mode and Simple Mode counts never diverge.
         */
        public static BoardBadge fromBoard(JSONObject resp) {
            if (resp == null) return EMPTY;
            JSONArray projects = resp.optJSONArray("projects");
            if (projects == null) return EMPTY;
            boolean allowDoneUnread = SimpleFeedModel.isBoardDoneUnreadEnabled(resp);
            Map<String, ProjectCount> byProject = new LinkedHashMap<>();
            int grandNew = 0;
            for (int i = 0; i < projects.length(); i++) {
                JSONObject proj = projects.optJSONObject(i);
                if (proj == null) continue;
                String id = proj.optString("id", "").trim();
                JSONObject groups = proj.optJSONObject("groups");
                int projNew = 0;
                int projTotal = 0;
                if (groups != null) {
                    Iterator<String> keys = groups.keys();
                    while (keys.hasNext()) {
                        String kind = keys.next();
                        JSONArray items = groups.optJSONArray(kind);
                        if (items == null) continue;
                        java.util.Set<String> seenRgReplies = "reply".equals(kind)
                                ? new java.util.LinkedHashSet<>() : null;
                        for (int j = 0; j < items.length(); j++) {
                            JSONObject item = items.optJSONObject(j);
                            if (item == null) continue;
                            if ("session".equals(kind) && !allowDoneUnread) {
                                String st = item.optString("state", item.optString("status", ""))
                                        .trim().toLowerCase(java.util.Locale.ROOT);
                                if ("done".equals(st)) continue;
                            }
                            if (seenRgReplies != null) {
                                String dedupKey = SimpleFeedModel.reviewGroupReplyDedupKeyForJson(id, item);
                                if (!dedupKey.isEmpty() && !seenRgReplies.add(dedupKey)) {
                                    continue;
                                }
                            }
                            projTotal++;
                            if (item.optBoolean("new", false)) projNew++;
                        }
                    }
                }
                grandNew += projNew;
                if (!id.isEmpty()) {
                    byProject.put(id, new ProjectCount(projNew, projTotal));
                }
            }
            return new BoardBadge(grandNew, byProject);
        }

        public ProjectCount ofProject(String projectId) {
            if (projectId == null) return new ProjectCount(0, 0);
            ProjectCount c = perProject.get(projectId);
            return c == null ? new ProjectCount(0, 0) : c;
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof BoardBadge)) return false;
            BoardBadge other = (BoardBadge) o;
            return totalNew == other.totalNew && perProject.equals(other.perProject);
        }

        @Override
        public int hashCode() {
            return Objects.hash(totalNew, perProject);
        }
    }

    // --------------------------------------------------- Other projects badge

    /**
     * Sums {@code review_new} across all non-archived projects other than {@code currentProjectId}
     * from {@code GET /api/projects}.
     */
    public static int otherProjectsNew(JSONObject projectsResp, String currentProjectId) {
        if (projectsResp == null) return 0;
        JSONArray projects = projectsResp.optJSONArray("projects");
        if (projects == null) return 0;
        String current = currentProjectId == null ? "" : currentProjectId;
        int sum = 0;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p == null || p.optBoolean("archived", false)) continue;
            String id = p.optString("id", "");
            if (id.isEmpty() || id.equals(current)) continue;
            sum += Math.max(0, p.optInt("review_new", 0));
        }
        return sum;
    }

    /** Extracts {@link NeedsBadge} fallback from {@code GET /api/projects} for {@code currentProjectId}. */
    public static NeedsBadge projectNeedsFromList(JSONObject projectsResp, String currentProjectId) {
        if (projectsResp == null || currentProjectId == null || currentProjectId.isEmpty()) return null;
        JSONArray projects = projectsResp.optJSONArray("projects");
        if (projects == null) return null;
        for (int i = 0; i < projects.length(); i++) {
            JSONObject p = projects.optJSONObject(i);
            if (p != null && currentProjectId.equals(p.optString("id", ""))) {
                return new NeedsBadge(p.optInt("review_total", 0), p.optInt("review_new", 0));
            }
        }
        return null;
    }
}
