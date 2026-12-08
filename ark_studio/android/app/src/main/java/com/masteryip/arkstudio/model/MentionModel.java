/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Pure-Java model for the {@code @} member &amp; agent mention picker — exact parity with Desktop
 * Web's {@code mention-model.js} (T-0327) and Go backend {@code routes_mentions.go} /
 * {@code agentwatch.go} ({@code @username}, {@code @agent}, {@code @s_<id>}, {@code @<agent>}).
 */
public final class MentionModel {
    // Supports Unicode/CJK session titles and :/- handles while rejecting email addresses like a@b.
    private static final Pattern QUERY_RE =
            Pattern.compile("(^|[\\s(\\[{,;:'\"，。、；：（【「])@([\\p{L}\\p{N}_.:/+-]{0,64})$");
    // Trailing handle chars after the caret to replace without consuming trailing sentence punctuation.
    private static final Pattern TRAILING_HANDLE_RE =
            Pattern.compile("^(?:[\\p{L}\\p{N}_+:/-]|(?:\\.(?=[\\p{L}\\p{N}_+:/-])))+");
    private static final Pattern VALID_HANDLE_RE =
            Pattern.compile("^[\\p{L}\\p{N}][\\p{L}\\p{N}_.:/+-]{0,63}$");
    private static final Pattern CLOSED_FENCES_RE = Pattern.compile("```[\\s\\S]*?```");

    private MentionModel() {}

    public enum Kind {
        PERSON,
        AGENT
    }

    public static final class Member {
        public final String username;     // handle inserted after "@" (e.g. "alice", "agent", "s_2026...", "coder")
        public final String displayName;  // friendly display label (e.g. "Alice", "ARK_Android_APK", "All agents")
        public final Kind kind;
        public final String agentKind;    // "generic" | "session" | "external" | ""
        public final String platform;     // e.g. "claude", "codex", "antigravity"
        public final String hostName;     // optional host name for external agents
        public final String actor;        // optional raw actor e.g. "agent:MasterYip/coder"
        public final String subtitle;     // optional status / uid / description
        public final boolean online;

        public Member(String username, String displayName) {
            this(username, displayName, Kind.PERSON, "", "", "", "", "", false);
        }

        public Member(String username, String displayName, Kind kind, String subtitle, boolean online) {
            this(username, displayName, kind, kind == Kind.AGENT ? "external" : "", "", "", "", subtitle, online);
        }

        public Member(
                String username,
                String displayName,
                Kind kind,
                String agentKind,
                String platform,
                String hostName,
                String actor,
                String subtitle,
                boolean online) {
            this.username = username == null ? "" : username.trim();
            String dn = displayName == null ? "" : displayName.trim();
            this.displayName = dn.isEmpty() ? this.username : dn;
            this.kind = kind == null ? Kind.PERSON : kind;
            this.agentKind = agentKind == null ? "" : agentKind.trim().toLowerCase(Locale.ROOT);
            this.platform = platform == null ? "" : platform.trim();
            this.hostName = hostName == null ? "" : hostName.trim();
            this.actor = actor == null ? "" : actor.trim();
            this.subtitle = subtitle == null ? "" : subtitle.trim();
            this.online = online;
        }

        public boolean isAgent() {
            return kind == Kind.AGENT;
        }

        public String shortHandle() {
            return shortMentionHandle(username);
        }
    }

    public static final class Query {
        public final int start;
        public final String query;

        public Query(int start, String query) {
            this.start = start;
            this.query = query == null ? "" : query;
        }
    }

    public static final class Insertion {
        public final String text;
        public final int caret;

        public Insertion(String text, int caret) {
            this.text = text;
            this.caret = caret;
        }
    }

    /** Short display hint for a handle ({@code "@s_…a1b2c3"} for long session IDs, else {@code "@handle"}). */
    public static String shortMentionHandle(String handle) {
        String h = handle == null ? "" : handle.trim();
        if (h.isEmpty()) return "";
        if (h.startsWith("s_") && h.length() > 14) {
            return "@s_…" + h.substring(h.length() - 6);
        }
        return "@" + h;
    }

    private static boolean inCodeSpan(String before) {
        if (before == null || before.indexOf('`') < 0) return false;
        int fenceCount = 0;
        int idx = 0;
        while ((idx = before.indexOf("```", idx)) >= 0) {
            fenceCount++;
            idx += 3;
        }
        if ((fenceCount & 1) == 1) return true;
        String withoutFences = CLOSED_FENCES_RE.matcher(before).replaceAll(" ");
        int lastNl = withoutFences.lastIndexOf('\n');
        String line = lastNl >= 0 ? withoutFences.substring(lastNl + 1) : withoutFences;
        int ticks = 0;
        for (int i = 0; i < line.length(); i++) {
            if (line.charAt(i) == '`') ticks++;
        }
        return (ticks & 1) == 1;
    }

    /** Returns {@code {start, query}} when the caret ends an {@code @query} outside code, else {@code null}. */
    public static Query mentionQuery(String text, int caret) {
        String safeText = text == null ? "" : text;
        int end = Math.max(0, Math.min(caret, safeText.length()));
        String before = safeText.substring(0, end);
        if (inCodeSpan(before)) return null;
        Matcher m = QUERY_RE.matcher(before);
        if (!m.find()) return null;
        String q = m.group(2);
        if (q == null) q = "";
        int start = before.length() - q.length() - 1;
        return new Query(Math.max(0, start), q);
    }

    /** Parses {@code users[]} from {@code GET /api/project/mentions} or {@code /api/project/assignees}. */
    public static List<Member> parseMembers(JSONObject resp) {
        if (resp == null) return Collections.emptyList();
        JSONArray users = resp.optJSONArray("users");
        if (users == null || users.length() == 0) return Collections.emptyList();
        List<Member> out = new ArrayList<>(users.length());
        for (int i = 0; i < users.length(); i++) {
            JSONObject u = users.optJSONObject(i);
            if (u == null) continue;
            String username = clean(u.optString("username", ""));
            if (username.isEmpty()) continue;
            String display = clean(u.optString("display_name", ""));
            out.add(new Member(username, display, Kind.PERSON, "", "", "", "", "", u.optBoolean("online", false)));
        }
        return out;
    }

    /**
     * Parses unified {@code GET /api/project/mentions} response ({@code {users, agents, me}} from
     * T-0327 {@code routes_mentions.go}) into deduplicated people + agent candidates.
     */
    public static List<Member> parseProjectMentions(
            JSONObject mentionsResp, String allAgentsDisplay, String allAgentsSub) {
        if (mentionsResp == null) return Collections.emptyList();
        List<Member> people = parseMembers(mentionsResp);
        List<Member> agents = new ArrayList<>();
        JSONArray rawAgents = mentionsResp.optJSONArray("agents");
        boolean hasGeneric = false;
        for (int i = 0; rawAgents != null && i < rawAgents.length(); i++) {
            JSONObject a = rawAgents.optJSONObject(i);
            if (a == null) continue;
            String handle = firstNonEmpty(
                    clean(a.optString("handle", "")),
                    clean(a.optString("session", "")),
                    clean(a.optString("actor", "")));
            if (handle.isEmpty()) continue;
            String agentKind = clean(a.optString("kind", ""));
            if (agentKind.isEmpty()) {
                agentKind = "agent".equalsIgnoreCase(handle) ? "generic"
                        : handle.startsWith("s_") ? "session" : "external";
            }
            boolean isGeneric = "generic".equalsIgnoreCase(agentKind) || "agent".equalsIgnoreCase(handle);
            if (isGeneric) hasGeneric = true;
            String label = clean(a.optString("label", ""));
            if (isGeneric && allAgentsDisplay != null && !allAgentsDisplay.trim().isEmpty()) {
                label = allAgentsDisplay.trim();
            }
            if (label.isEmpty()) label = handle;
            String platform = clean(a.optString("platform", ""));
            String hostName = clean(a.optString("host_name", ""));
            String actor = clean(a.optString("actor", ""));
            String status = clean(a.optString("status", ""));
            String sub = isGeneric
                    ? (allAgentsSub == null ? "" : allAgentsSub.trim())
                    : joinNonEmpty(" · ", hostName, status);
            boolean online = a.optBoolean("online", isGeneric);
            agents.add(new Member(handle, label, Kind.AGENT, agentKind, platform, hostName, actor, sub, online));
        }
        if (!hasGeneric) {
            String allName = (allAgentsDisplay == null || allAgentsDisplay.trim().isEmpty())
                    ? "Agent" : allAgentsDisplay.trim();
            agents.add(0, new Member("agent", allName, Kind.AGENT, "generic", "", "", "",
                    allAgentsSub == null ? "" : allAgentsSub.trim(), true));
        }
        return mergeCandidates(people, agents);
    }

    /**
     * Fallback builder for servers older than T-0327 (without {@code /api/project/mentions}):
     * builds deduplicated {@code @agent} / {@code @s_<id>} / {@code @<external>} candidates from
     * {@code /api/presence}, {@code /api/agent-conversations}, and {@code /api/agent-sessions}.
     */
    public static List<Member> parseAgents(
            JSONObject presenceResp,
            JSONObject conversationsResp,
            JSONObject sessionsResp,
            String allAgentsDisplay,
            String allAgentsSub) {
        Map<String, Member> byHandle = new LinkedHashMap<>();

        // 1. Universal @agent
        String allName = (allAgentsDisplay == null || allAgentsDisplay.trim().isEmpty())
                ? "All agents" : allAgentsDisplay.trim();
        byHandle.put("agent", new Member("agent", allName, Kind.AGENT, "generic", "", "", "",
                allAgentsSub == null ? "" : allAgentsSub.trim(), true));

        // 2. Managed ARK sessions from /api/agent-sessions (use stable session ID s_... as handle!)
        if (sessionsResp != null) {
            JSONArray sessions = sessionsResp.optJSONArray("sessions");
            if (sessions == null) sessions = sessionsResp.optJSONArray("items");
            int added = 0;
            for (int i = 0; sessions != null && i < sessions.length() && added < 16; i++) {
                JSONObject s = sessions.optJSONObject(i);
                if (s == null || s.optBoolean("archived", false) || s.optBoolean("closed", false)) continue;
                String sid = clean(s.optString("id", ""));
                String status = clean(s.optString("status", s.optString("state", "")));
                String platform = firstNonEmpty(clean(s.optString("platform", "")), clean(s.optString("agent", "")));
                String title = clean(s.optString("title", ""));
                String handle = isValidHandle(sid) ? sid
                        : (isValidHandle(title) ? title : (isValidHandle(platform) ? platform : ""));
                if (handle.isEmpty() || "agent".equalsIgnoreCase(handle)) continue;
                boolean active = "running".equalsIgnoreCase(status)
                        || "starting".equalsIgnoreCase(status)
                        || "waiting".equalsIgnoreCase(status);
                String display = !title.isEmpty() ? title : shortMentionHandle(handle);
                if (putAgent(byHandle, new Member(handle, display, Kind.AGENT, "session",
                        platform, "", "", status, active))) {
                    added++;
                }
            }
        }

        // 3. Live / working external agents from /api/presence
        if (presenceResp != null) {
            JSONArray entries = presenceResp.optJSONArray("entries");
            for (int i = 0; entries != null && i < entries.length(); i++) {
                JSONObject e = entries.optJSONObject(i);
                if (e == null) continue;
                String actor = clean(e.optString("actor", ""));
                String label = clean(e.optString("label", ""));
                if (!actor.toLowerCase(Locale.ROOT).startsWith("agent:")) continue;
                String handle = extractAgentHandle(actor, label);
                if (handle.isEmpty() || "agent".equalsIgnoreCase(handle)) continue;
                String display = label.isEmpty() ? handle : label;
                String uid = clean(e.optString("uid", ""));
                String state = clean(e.optString("state", ""));
                String sub = joinNonEmpty(" · ", uid, state);
                putAgent(byHandle, new Member(handle, display, Kind.AGENT, "external", "", "", actor, sub, true));
            }
        }

        // 4. External agents from /api/agent-conversations
        if (conversationsResp != null) {
            JSONArray convs = conversationsResp.optJSONArray("conversations");
            for (int i = 0; convs != null && i < convs.length(); i++) {
                JSONObject c = convs.optJSONObject(i);
                if (c == null) continue;
                boolean online = c.optBoolean("online", false);
                String hostName = clean(c.optString("host_name", ""));
                String target = clean(c.optString("target", ""));
                if (target.startsWith("actor:")) {
                    String actor = target.substring("actor:".length()).trim();
                    String handle = extractAgentHandle(actor, "");
                    if (!handle.isEmpty() && !"agent".equalsIgnoreCase(handle)) {
                        putAgent(byHandle, new Member(handle, handle, Kind.AGENT, "external",
                                "", hostName, actor, clean(c.optString("uid", "")), online));
                    }
                }
                JSONArray agents = c.optJSONArray("agents");
                for (int j = 0; agents != null && j < agents.length(); j++) {
                    String raw = clean(agents.optString(j, ""));
                    if (raw.isEmpty()) continue;
                    String handle = extractAgentHandle(raw, raw);
                    if (!handle.isEmpty() && !"agent".equalsIgnoreCase(handle)) {
                        putAgent(byHandle, new Member(handle, handle, Kind.AGENT, "external",
                                "", hostName, raw, clean(c.optString("uid", "")), online));
                    }
                }
            }
        }

        return new ArrayList<>(byHandle.values());
    }

    /** Combines people and agents without duplicating handles (people keep precedence on collision). */
    public static List<Member> mergeCandidates(List<Member> people, List<Member> agents) {
        Map<String, Member> out = new LinkedHashMap<>();
        if (people != null) {
            for (Member p : people) {
                if (p == null || p.username.isEmpty()) continue;
                out.put(p.username.toLowerCase(Locale.ROOT), p);
            }
        }
        if (agents != null) {
            for (Member ag : agents) {
                if (ag == null || ag.username.isEmpty()) continue;
                String key = ag.username.toLowerCase(Locale.ROOT);
                if (!out.containsKey(key)) out.put(key, ag);
            }
        }
        return new ArrayList<>(out.values());
    }

    /**
     * Filters and ranks candidates into two strictly separated groups:
     * <strong>People first</strong>, followed by <strong>Agents</strong> (never interleaved).
     * Within People: match rank (exact 0 -> handle prefix 1 -> label/word prefix 2 -> contains 3),
     * then alphabetical. Within Agents: match rank, then online before offline, then agent kind
     * ({@code generic} -> {@code session} -> {@code external}), then alphabetical.
     * When both groups match and exceed {@code limit}, reserves a balanced budget so neither group
     * starves the other.
     */
    public static List<Member> filterMembers(
            List<Member> members, String query, int limit, String exclude) {
        if (members == null || members.isEmpty() || limit <= 0) return Collections.emptyList();
        String q = query == null ? "" : query.trim().toLowerCase(Locale.ROOT);
        String skip = exclude == null ? "" : exclude.trim().toLowerCase(Locale.ROOT);
        List<Scored> people = new ArrayList<>();
        List<Scored> agents = new ArrayList<>();
        for (Member m : members) {
            if (m == null || m.username.isEmpty()) continue;
            String h = m.username.toLowerCase(Locale.ROOT);
            if (!m.isAgent() && !skip.isEmpty() && h.equals(skip)) continue;
            String l = m.displayName.toLowerCase(Locale.ROOT);
            String p = m.platform.toLowerCase(Locale.ROOT);
            String hn = m.hostName.toLowerCase(Locale.ROOT);
            String ac = m.actor.toLowerCase(Locale.ROOT);
            String sub = m.subtitle.toLowerCase(Locale.ROOT);
            int rank = -1;
            if (q.isEmpty()) {
                rank = 0;
            } else if (h.equals(q) || l.equals(q)) {
                rank = 0;
            } else if (h.startsWith(q)) {
                rank = 1;
            } else if (l.startsWith(q)
                    || anyWordStartsWith(l, q)
                    || (!p.isEmpty() && p.startsWith(q))
                    || (!hn.isEmpty() && hn.startsWith(q))) {
                rank = 2;
            } else if (h.contains(q)
                    || l.contains(q)
                    || (!p.isEmpty() && p.contains(q))
                    || (!hn.isEmpty() && hn.contains(q))
                    || (!ac.isEmpty() && ac.contains(q))
                    || (!sub.isEmpty() && sub.contains(q))) {
                rank = 3;
            }
            if (rank < 0) continue;
            int group = m.isAgent() ? (m.online ? 0 : 1) : 0;
            int subOrder = m.isAgent() ? agentKindOrder(m.agentKind) : 0;
            String sortKey = m.isAgent() ? (l + "\0" + h) : h;
            Scored item = new Scored(m, rank, group, subOrder, sortKey);
            if (m.isAgent()) {
                agents.add(item);
            } else {
                people.add(item);
            }
        }
        java.util.Comparator<Scored> cmp = (a, b) -> {
            int c = Integer.compare(a.rank, b.rank);
            if (c != 0) return c;
            c = Integer.compare(a.group, b.group);
            if (c != 0) return c;
            c = Integer.compare(a.subOrder, b.subOrder);
            if (c != 0) return c;
            return a.sortKey.compareTo(b.sortKey);
        };
        people.sort(cmp);
        agents.sort(cmp);

        int peopleTake;
        int agentsTake;
        if (people.size() + agents.size() <= limit) {
            peopleTake = people.size();
            agentsTake = agents.size();
        } else if (agents.isEmpty()) {
            peopleTake = Math.min(limit, people.size());
            agentsTake = 0;
        } else if (people.isEmpty()) {
            peopleTake = 0;
            agentsTake = Math.min(limit, agents.size());
        } else {
            int half = Math.max(1, limit / 2);
            peopleTake = Math.min(people.size(), Math.max(half, limit - agents.size()));
            agentsTake = Math.min(agents.size(), limit - peopleTake);
        }

        List<Member> out = new ArrayList<>(peopleTake + agentsTake);
        for (int i = 0; i < peopleTake; i++) out.add(people.get(i).member);
        for (int i = 0; i < agentsTake; i++) out.add(agents.get(i).member);
        return out;
    }

    /**
     * Returns whether there is at least one human member other than {@code currentUser}.
     */
    public static boolean hasOtherMembers(List<Member> members, String currentUser) {
        if (members == null || members.isEmpty()) return false;
        String skip = currentUser == null ? "" : currentUser.trim().toLowerCase(Locale.ROOT);
        for (Member m : members) {
            if (m != null && !m.isAgent() && !m.username.isEmpty()
                    && !m.username.toLowerCase(Locale.ROOT).equals(skip)) {
                return true;
            }
        }
        return false;
    }

    /** Replaces {@code @query} at {@code start..caret} with {@code @handle } and advances caret. */
    public static Insertion insertMention(String text, int start, int caret, String handle) {
        String safeText = text == null ? "" : text;
        int safeStart = Math.max(0, Math.min(start, safeText.length()));
        int safeCaret = Math.max(safeStart, Math.min(caret, safeText.length()));
        String before = safeText.substring(0, safeStart);
        String after = safeText.substring(safeCaret);
        after = TRAILING_HANDLE_RE.matcher(after).replaceFirst("");
        boolean spaced = after.startsWith(" ");
        String piece = "@" + (handle == null ? "" : handle.trim()) + (spaced ? "" : " ");
        int nextCaret = before.length() + piece.length() + (spaced ? 1 : 0);
        return new Insertion(before + piece + after, nextCaret);
    }

    private static int agentKindOrder(String agentKind) {
        if ("generic".equals(agentKind)) return 0;
        if ("session".equals(agentKind)) return 1;
        if ("external".equals(agentKind)) return 2;
        return 3;
    }

    private static boolean putAgent(Map<String, Member> dest, Member candidate) {
        String key = candidate.username.toLowerCase(Locale.ROOT);
        Member existing = dest.get(key);
        if (existing == null) {
            dest.put(key, candidate);
            return true;
        }
        if (!existing.online && candidate.online) {
            dest.put(key, candidate);
        }
        return false;
    }

    private static String extractAgentHandle(String actor, String label) {
        if (isValidHandle(label) && !"agent".equalsIgnoreCase(label)) {
            return label;
        }
        String raw = actor == null ? "" : actor.trim();
        if (raw.toLowerCase(Locale.ROOT).startsWith("agent:")) {
            String rest = raw.substring("agent:".length()).trim();
            int slash = rest.lastIndexOf('/');
            if (slash >= 0 && slash + 1 < rest.length()) {
                String tail = rest.substring(slash + 1).trim();
                if (isValidHandle(tail)) return tail;
            }
            if (isValidHandle(raw)) return raw;
            if (isValidHandle(rest)) return rest;
        }
        return isValidHandle(raw) ? raw : "";
    }

    private static boolean isValidHandle(String s) {
        return s != null && VALID_HANDLE_RE.matcher(s.trim()).matches();
    }

    private static String firstNonEmpty(String... values) {
        for (String v : values) {
            if (v != null && !v.isEmpty()) return v;
        }
        return "";
    }

    private static String clean(String raw) {
        if (raw == null) return "";
        String t = raw.trim();
        return "null".equalsIgnoreCase(t) ? "" : t;
    }

    private static String joinNonEmpty(String sep, String a, String b) {
        if (a.isEmpty()) return b;
        if (b.isEmpty()) return a;
        return a + sep + b;
    }

    private static boolean anyWordStartsWith(String name, String q) {
        if (name.isEmpty()) return false;
        String[] parts = name.split("[\\s/_-]+");
        for (String p : parts) {
            if (p.startsWith(q)) return true;
        }
        return false;
    }

    private static final class Scored {
        final Member member;
        final int rank;
        final int group;
        final int subOrder;
        final String sortKey;

        Scored(Member member, int rank, int group, int subOrder, String sortKey) {
            this.member = member;
            this.rank = rank;
            this.group = group;
            this.subOrder = subOrder;
            this.sortKey = sortKey;
        }
    }
}
