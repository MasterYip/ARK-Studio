/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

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

        /**
         * Builds a {@link NeedsBadge} from a server payload containing {@code review_total} and
         * {@code review_new}, subtracting {@code session_unread} (v2.4.0+) so session notices are
         * not double-counted alongside {@link SessionBadge}.
         */
        public static NeedsBadge fromReviewCounts(JSONObject obj, int fallbackTotal, int fallbackUnseen) {
            if (obj == null) return new NeedsBadge(fallbackTotal, fallbackUnseen);
            int sessionUnread = Math.max(0, obj.optInt("session_unread", 0));
            int total = Math.max(0, obj.optInt("review_total", fallbackTotal) - sessionUnread);
            int fresh = Math.max(0, obj.optInt("review_new", fallbackUnseen) - sessionUnread);
            return new NeedsBadge(total, fresh);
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
                return NeedsBadge.fromReviewCounts(p, 0, 0);
            }
        }
        return null;
    }

    // --------------------------------------------------------- AssistantBadge

    /**
     * Dot indicator state for the unified cross-project ARK Assistant (T-0441):
     * {@link State#ERROR} (red dot) takes priority over {@link State#UNREAD} (warm orange dot).
     */
    public static final class AssistantBadge {
        public enum State { NONE, UNREAD, ERROR }

        public static final AssistantBadge EMPTY = new AssistantBadge(State.NONE, "", "");

        public final State state;
        public final String latestKey;
        public final String errorSummary;

        public AssistantBadge(State state, String latestKey, String errorSummary) {
            this.state = state == null ? State.NONE : state;
            this.latestKey = latestKey == null ? "" : latestKey.trim();
            this.errorSummary = errorSummary == null ? "" : errorSummary.trim();
        }

        public static AssistantBadge of(State state, String latestKey, String errorSummary) {
            if (state == null || state == State.NONE) {
                return new AssistantBadge(State.NONE, latestKey, "");
            }
            return new AssistantBadge(state, latestKey, state == State.ERROR ? errorSummary : "");
        }

        public boolean hasDot() {
            return state != State.NONE;
        }

        public boolean isError() {
            return state == State.ERROR;
        }

        public boolean isUnread() {
            return state == State.UNREAD;
        }

        /** Stable identity key for a persisted assistant message ({@code id}, {@code at}, or content hash). */
        public static String messageKey(JSONObject msg) {
            if (msg == null) return "";
            if (!msg.isNull("id")) {
                String id = msg.optString("id", "").trim();
                if (!id.isEmpty() && !"0".equals(id)) return "id:" + id;
            }
            String at = msg.optString("at", "").trim();
            if (!at.isEmpty()) return "at:" + at;
            String content = msg.optString("content", "").trim();
            if (!content.isEmpty()) return "hash:" + content.hashCode();
            return "";
        }

        /** Returns the most recent {@code role == "assistant"} item from a chat history array, or null. */
        public static JSONObject latestAssistantMessage(JSONArray messages) {
            if (messages == null) return null;
            for (int i = messages.length() - 1; i >= 0; i--) {
                JSONObject item = messages.optJSONObject(i);
                if (item != null && "assistant".equals(item.optString("role", ""))) {
                    return item;
                }
            }
            return null;
        }

        /** Extracts any persisted {@code meta.error} summary on an assistant message. */
        public static String messageError(JSONObject msg) {
            if (msg == null) return "";
            JSONObject meta = msg.optJSONObject("meta");
            if (meta == null) return "";
            return meta.optString("error", "").trim();
        }

        /**
         * Monotonic comparison between assistant message keys so older cached snapshots or
         * in-flight polls can never regress the seen watermark or resurrect a cleared unread dot.
         */
        public static boolean isNewerKey(String candidate, String seen) {
            String cand = candidate == null ? "" : candidate.trim();
            String base = seen == null ? "" : seen.trim();
            if (cand.isEmpty()) return false;
            if (base.isEmpty()) return true;
            if (cand.equals(base)) return false;
            if (cand.startsWith("id:") && base.startsWith("id:")) {
                try {
                    long candId = Long.parseLong(cand.substring(3).trim());
                    long baseId = Long.parseLong(base.substring(3).trim());
                    return candId > baseId;
                } catch (NumberFormatException ignored) {
                    return cand.compareTo(base) > 0;
                }
            }
            if (cand.startsWith("at:") && base.startsWith("at:")) {
                return cand.compareTo(base) > 0;
            }
            // Never allow a fallback non-id key (e.g. at:/hash:) to displace a canonical numeric id key.
            if (base.startsWith("id:") && !cand.startsWith("id:")) {
                return false;
            }
            return true;
        }

        /** Returns the monotonically newer of two assistant message keys. */
        public static String pickNewerKey(String a, String b) {
            String left = a == null ? "" : a.trim();
            String right = b == null ? "" : b.trim();
            if (left.isEmpty()) return right;
            if (right.isEmpty() || left.equals(right)) return left;
            return isNewerKey(right, left) ? right : left;
        }

        /**
         * Combines server chat history ({@code GET /api/chat?limit=10}), locally seen baseline key,
         * and live in-process detached-run signals into a single {@link AssistantBadge}.
         *
         * <p>Priority: {@code ERROR > UNREAD > NONE}. Before a baseline is recorded
         * ({@code hasBaseline == false}), historical server messages never trigger false dots.
         */
        public static AssistantBadge evaluate(
                JSONObject chatResp,
                String lastSeenKey,
                boolean hasBaseline,
                boolean localUnread,
                String localError) {
            String seen = lastSeenKey == null ? "" : lastSeenKey.trim();
            String locErr = localError == null ? "" : localError.trim();
            JSONObject latestMsg = chatResp == null ? null : latestAssistantMessage(chatResp.optJSONArray("messages"));
            String serverKey = messageKey(latestMsg);
            String serverErr = messageError(latestMsg);
            String effectiveKey = pickNewerKey(seen, serverKey);

            if (!locErr.isEmpty()) {
                return new AssistantBadge(State.ERROR, effectiveKey, locErr);
            }
            if (hasBaseline && isNewerKey(serverKey, seen)) {
                if (!serverErr.isEmpty()) {
                    return new AssistantBadge(State.ERROR, serverKey, serverErr);
                }
                return new AssistantBadge(State.UNREAD, serverKey, "");
            }
            if (localUnread) {
                return new AssistantBadge(State.UNREAD, effectiveKey, "");
            }
            return new AssistantBadge(State.NONE, effectiveKey, "");
        }

        @Override
        public boolean equals(Object o) {
            if (this == o) return true;
            if (!(o instanceof AssistantBadge)) return false;
            AssistantBadge other = (AssistantBadge) o;
            return state == other.state
                    && latestKey.equals(other.latestKey)
                    && errorSummary.equals(other.errorSummary);
        }

        @Override
        public int hashCode() {
            return Objects.hash(state, latestKey, errorSummary);
        }
    }
}
