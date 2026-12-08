/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model.feed;

import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.cleanAuthorLabel;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.firstNonEmpty;
import static com.masteryip.arkstudio.model.feed.FeedExcerptParser.str;

import com.masteryip.arkstudio.model.AvatarFormat;
import com.masteryip.arkstudio.model.SimpleFeedModel;
import com.masteryip.arkstudio.model.SimpleFeedModel.AuthorInfo;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.Locale;
import java.util.regex.Pattern;

/**
 * Resolves authoritative authoring identities (Agent session vs. human writer) and unit UIDs across
 * {@code /api/me/board}, {@code /api/units/{uid}}, review groups, and comment payloads
 * (extracted from {@link SimpleFeedModel} in T-0454).
 */
public final class FeedAuthorResolver {
    private FeedAuthorResolver() {}

    private static final Pattern UNIT_UID_PATTERN =
            Pattern.compile("^[A-Za-z]{1,8}-\\d{1,10}$");
    private static final Pattern PURE_DIGITS =
            Pattern.compile("^\\d+$");

    /**
     * Returns {@code true} when {@code label} is only a generic Agent fallback (e.g. {@code "Agent"},
     * {@code "MasterYip/Agent"}, or short session id {@code "MasterYip/s_…658bb8"}) rather than a
     * real session title like {@code "MasterYip/ARK_Android_A…"}.
     */
    public static boolean isGenericAgentLabel(String label) {
        String s = label == null ? "" : label.trim();
        if (s.isEmpty()) return true;
        String lower = s.toLowerCase(Locale.ROOT);
        if ("agent".equals(lower) || lower.endsWith("/agent")) return true;
        int slash = lower.indexOf('/');
        if (slash >= 0 && slash + 1 < lower.length()) {
            String tail = lower.substring(slash + 1).trim();
            if (tail.startsWith("s_…") || tail.startsWith("s_...")) return true;
        }
        return false;
    }

    /**
     * Extracts genuine author metadata from a {@code GET /api/units} summary row without ever
     * misinterpreting {@code assignee} / {@code assignee_effective} as the submitting author.
     */
    public static String extractListRowAuthor(JSONObject unit) {
        if (unit == null) return "";
        AuthorInfo agent = extractAgentAuthorFromObject(unit);
        if (agent != null && !agent.label.isEmpty() && !isGenericAgentLabel(agent.label)) {
            return agent.label;
        }
        String lbl = firstNonEmpty(
                str(unit, "author_label"),
                str(unit, "by_label"),
                str(unit, "updated_by_label"),
                str(unit, "created_by_label"),
                str(unit, "author_name"),
                str(unit, "by_name"),
                str(unit, "author"),
                str(unit, "by"),
                str(unit, "created_by"));
        if (lbl.isEmpty()) return "";
        String cleaned = cleanAuthorLabel(lbl);
        return isGenericAgentLabel(cleaned) ? "" : cleaned;
    }

    public static AuthorInfo resolveUnitAuthor(
            JSONObject unit,
            JSONObject reviewGroup,
            JSONObject fallbackRaw,
            String fallbackAuthor,
            String fallbackSessionId,
            boolean allowAssigneeFallback) {
        JSONObject[] sources = {unit, reviewGroup, fallbackRaw};
        String bestSession = "";
        String bestLabel = "";
        String bestRawActor = "";

        // Pass 1: Authoritative Agent identity across sources — never let a generic fallback label
        // like "MasterYip/Agent" (from GET /api/reviews/{id} created_by) shadow a real session label
        // like "MasterYip/ARK_Android_A…" from /api/me/board or a member unit's activity[].
        for (JSONObject src : sources) {
            if (src == null) continue;
            AuthorInfo fromSrc = extractAgentAuthorFromObject(src);
            if (fromSrc != null) {
                if (bestSession.isEmpty() && !fromSrc.sessionId.isEmpty()) bestSession = fromSrc.sessionId;
                if (!fromSrc.label.isEmpty()
                        && (bestLabel.isEmpty()
                        || (isGenericAgentLabel(bestLabel) && !isGenericAgentLabel(fromSrc.label)))) {
                    bestLabel = fromSrc.label;
                }
                if (bestRawActor.isEmpty() && !fromSrc.rawActor.isEmpty()) bestRawActor = fromSrc.rawActor;
                if (!isGenericAgentLabel(bestLabel) && !bestSession.isEmpty()) {
                    return new AuthorInfo(bestLabel, bestRawActor, bestSession, true);
                }
            }
        }
        String fbAuthor = fallbackAuthor == null ? "" : fallbackAuthor.trim();
        String fbSid = fallbackSessionId == null ? "" : fallbackSessionId.trim();
        if (bestSession.isEmpty() && !fbSid.isEmpty()) bestSession = fbSid;
        if (!fbAuthor.isEmpty() && fbAuthor.contains("/") && isGenericAgentLabel(bestLabel) && !isGenericAgentLabel(fbAuthor)) {
            bestLabel = fbAuthor;
        }
        if (!bestLabel.isEmpty() || !bestSession.isEmpty() || bestRawActor.startsWith("agent:")) {
            String label = bestLabel;
            if (label.isEmpty() || (isGenericAgentLabel(label) && !bestSession.isEmpty())) {
                String formatted = AvatarFormat.formatAgentLabel(bestRawActor, isGenericAgentLabel(label) ? "" : label, bestSession);
                if (!formatted.isEmpty()) label = formatted;
            }
            if (!label.contains("/") && (!bestSession.isEmpty() || bestRawActor.startsWith("agent:"))) {
                label = AvatarFormat.formatAgentLabel(
                        bestRawActor.isEmpty() ? label : bestRawActor, label, bestSession);
            }
            return new AuthorInfo(label, bestRawActor, bestSession, true);
        }

        // Pass 2: Genuine human author fallback (never confuses assignee with an Agent writer;
        // during preview frames before GET /api/units/{uid} returns, allowAssigneeFallback=false
        // suppresses assignee fallback so History/Bookmarks never flash the reviewer's human photo).
        for (JSONObject src : sources) {
            if (src == null) continue;
            JSONArray activity = src.optJSONArray("activity");
            if (activity != null) {
                for (int i = 0; i < activity.length(); i++) {
                    JSONObject row = activity.optJSONObject(i);
                    if (row == null) continue;
                    String actor = str(row, "actor");
                    if (actor.isEmpty() || actor.startsWith("agent:") || "human:ui".equalsIgnoreCase(actor)
                            || actor.startsWith("system")) {
                        continue;
                    }
                    String humanName = AvatarFormat.humanUsername(actor, str(row, "actor_label"));
                    if (!humanName.isEmpty()) {
                        return new AuthorInfo(humanName, actor, "", false);
                    }
                }
            }
            String raw = allowAssigneeFallback
                    ? firstNonEmpty(
                            str(src, "author"), str(src, "by"), str(src, "updated_by"),
                            str(src, "created_by"), str(src, "assignee_effective"), str(src, "assignee"))
                    : firstNonEmpty(
                            str(src, "author"), str(src, "by"), str(src, "updated_by"),
                            str(src, "created_by"));
            String lbl = firstNonEmpty(
                    str(src, "author_label"), str(src, "by_label"),
                    str(src, "updated_by_label"), str(src, "created_by_label"),
                    str(src, "author_name"), str(src, "by_name"), raw);
            if (!lbl.isEmpty()) {
                boolean isAg = AvatarFormat.isAgentAuthor(raw, str(src, "author_kind"), "", lbl, "");
                return new AuthorInfo(cleanAuthorLabel(lbl), raw, "", isAg);
            }
        }
        String fb = fallbackAuthor == null ? "" : fallbackAuthor.trim();
        boolean fbAg = AvatarFormat.isAgentAuthor(fb, "", "", fb, "");
        return new AuthorInfo(fb, fb, "", fbAg);
    }

    private static AuthorInfo extractAgentAuthorFromObject(JSONObject src) {
        if (src == null) return null;
        String ownerSid = firstNonEmpty(
                str(src, "owner_session"), str(src, "session"),
                str(src, "session_id"), str(src, "run_id"), str(src, "writer_session"));

        // 1. worked_by[] — prefer entry matching owner_session, else entry with writes > 0 (skip passive readers)
        JSONArray worked = src.optJSONArray("worked_by");
        if (worked != null && worked.length() > 0) {
            JSONObject bestW = pickBestWorkedByEntry(worked, ownerSid);
            if (bestW != null) {
                String wSid = firstNonEmpty(str(bestW, "session"), str(bestW, "session_id"), ownerSid);
                String wActor = str(bestW, "actor");
                String wLabel = str(bestW, "label");
                if (wLabel.isEmpty() && (!wSid.isEmpty() || wActor.startsWith("agent:"))) {
                    wLabel = AvatarFormat.formatAgentLabel(wActor, "", wSid);
                }
                if (!wLabel.isEmpty() || !wSid.isEmpty()) {
                    return new AuthorInfo(wLabel, wActor, wSid, true);
                }
            }
        }

        // 2. activity[] — ALWAYS populated by GET /api/units/{uid} via labelActivity()!
        JSONArray activity = src.optJSONArray("activity");
        if (activity != null && activity.length() > 0) {
            AuthorInfo primary = null;
            AuthorInfo secondary = null;
            for (int i = 0; i < activity.length(); i++) {
                JSONObject row = activity.optJSONObject(i);
                if (row == null) continue;
                String actor = str(row, "actor");
                String actorLabel = str(row, "actor_label");
                String rowSid = extractSessionFromActivityRow(row);
                boolean isAgentRow = actor.startsWith("agent:")
                        || !rowSid.isEmpty()
                        || (!actorLabel.isEmpty() && actorLabel.contains("/"));
                if (!isAgentRow) continue;
                String label = !actorLabel.isEmpty()
                        ? actorLabel
                        : AvatarFormat.formatAgentLabel(actor, "", rowSid);
                AuthorInfo cand = new AuthorInfo(label, actor, rowSid, true);
                String action = str(row, "action").toLowerCase(Locale.ROOT);
                boolean isPrimaryAction = "unit.needs".equals(action)
                        || "unit.update".equals(action)
                        || "unit.create".equals(action)
                        || "review.create".equals(action);
                if (isPrimaryAction) {
                    if (primary == null || (primary.sessionId.isEmpty() && !cand.sessionId.isEmpty())) {
                        primary = cand;
                    }
                    if (!primary.label.isEmpty() && !primary.sessionId.isEmpty()) break;
                } else if (secondary == null || (secondary.sessionId.isEmpty() && !cand.sessionId.isEmpty())) {
                    secondary = cand;
                }
            }
            if (primary != null) {
                if (primary.sessionId.isEmpty() && !ownerSid.isEmpty()) {
                    return new AuthorInfo(primary.label, primary.rawActor, ownerSid, true);
                }
                return primary;
            }
            if (secondary != null) {
                if (secondary.sessionId.isEmpty() && !ownerSid.isEmpty()) {
                    return new AuthorInfo(secondary.label, secondary.rawActor, ownerSid, true);
                }
                return secondary;
            }
        }

        // 3. Explicit top-level Agent fields (e.g. /api/me/board items carrying by/by_label/session)
        String topActor = firstNonEmpty(
                str(src, "author"), str(src, "by"), str(src, "actor"),
                str(src, "updated_by"), str(src, "created_by"));
        String topLabel = firstNonEmpty(
                str(src, "author_label"), str(src, "by_label"),
                str(src, "updated_by_label"), str(src, "created_by_label"));
        String topSid = !ownerSid.isEmpty() ? ownerSid : extractHashSession(topActor);
        boolean topIsAgent = topActor.startsWith("agent:")
                || !topSid.isEmpty()
                || "agent".equalsIgnoreCase(str(src, "author_kind"))
                || (!topLabel.isEmpty() && topLabel.contains("/"));
        if (topIsAgent) {
            String lbl = !topLabel.isEmpty()
                    ? topLabel
                    : AvatarFormat.formatAgentLabel(topActor, "", topSid);
            return new AuthorInfo(lbl, topActor, topSid, true);
        }

        // 4. Agent comments[] (newest first)
        JSONArray comments = src.optJSONArray("comments");
        if (comments != null && comments.length() > 0) {
            for (int i = comments.length() - 1; i >= 0; i--) {
                JSONObject c = comments.optJSONObject(i);
                if (c == null) continue;
                String cActor = str(c, "author");
                String cLabel = str(c, "author_label");
                String cSid = firstNonEmpty(str(c, "session"), str(c, "session_id"));
                boolean cIsAgent = "agent".equalsIgnoreCase(str(c, "author_kind"))
                        || "agent_reply".equalsIgnoreCase(str(c, "kind"))
                        || cActor.startsWith("agent:")
                        || !cSid.isEmpty();
                if (!cIsAgent) continue;
                String lbl = !cLabel.isEmpty() ? cLabel : AvatarFormat.formatAgentLabel(cActor, "", cSid);
                return new AuthorInfo(lbl, cActor, cSid, true);
            }
        }

        // 5. Review-group / AutoGroup members[]
        JSONArray members = src.optJSONArray("members");
        if (members != null && members.length() > 0) {
            for (int i = 0; i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                AuthorInfo sub = extractAgentAuthorFromObject(m);
                if (sub != null) return sub;
            }
        }
        return null;
    }

    private static JSONObject pickBestWorkedByEntry(JSONArray worked, String ownerSession) {
        if (worked == null || worked.length() == 0) return null;
        JSONObject ownerMatch = null;
        JSONObject bestWriter = null;
        int bestWrites = 0;
        JSONObject firstAny = null;
        for (int i = 0; i < worked.length(); i++) {
            JSONObject w = worked.optJSONObject(i);
            if (w == null) continue;
            if (firstAny == null) firstAny = w;
            String wSid = firstNonEmpty(str(w, "session"), str(w, "session_id"));
            if (ownerSession != null && !ownerSession.isEmpty() && ownerSession.equals(wSid)) {
                ownerMatch = w;
            }
            int writes = w.optInt("writes", 0);
            String present = str(w, "present").toLowerCase(Locale.ROOT);
            boolean passiveReader = writes <= 0 && "reading".equals(present);
            if (!passiveReader && (writes > bestWrites || (bestWriter == null && writes > 0))) {
                bestWriter = w;
                bestWrites = writes;
            }
        }
        if (ownerMatch != null) return ownerMatch;
        if (bestWriter != null) return bestWriter;
        return firstAny;
    }

    private static String extractSessionFromActivityRow(JSONObject row) {
        if (row == null) return "";
        String direct = firstNonEmpty(str(row, "session"), str(row, "session_id"));
        if (!direct.isEmpty()) return direct;
        JSONObject detail = row.optJSONObject("detail");
        if (detail != null) {
            String dSid = firstNonEmpty(str(detail, "session"), str(detail, "session_id"));
            if (!dSid.isEmpty()) return dSid;
        }
        return extractHashSession(str(row, "actor"));
    }

    private static String extractHashSession(String actor) {
        if (actor == null || actor.isEmpty()) return "";
        int hash = actor.indexOf('#');
        if (hash >= 0 && hash + 1 < actor.length()) {
            return actor.substring(hash + 1).trim();
        }
        return "";
    }

    /** Extracts the primary writing Agent display label ({@code MasterYip/xxx}) from {@code worked_by[]} or {@code activity[]}. */
    public static String extractWorkedByLabel(JSONObject item) {
        if (item == null) return "";
        String ownerSid = str(item, "owner_session");
        JSONObject best = pickBestWorkedByEntry(item.optJSONArray("worked_by"), ownerSid);
        if (best != null) {
            String lbl = str(best, "label");
            if (!lbl.isEmpty()) return lbl;
        }
        AuthorInfo fromObj = extractAgentAuthorFromObject(item);
        return fromObj != null ? fromObj.label : "";
    }

    /**
     * Extracts the authoring/submitting AI session ID (e.g. {@code s_2026...}) from board, unit,
     * review-group, or comment JSON (T-0386).
     */
    public static String extractAuthorSessionId(JSONObject item) {
        if (item == null) return "";
        String[] directKeys = {"owner_session", "session", "session_id", "run_id", "writer_session"};
        for (String k : directKeys) {
            String v = str(item, k);
            if (!v.isEmpty()) return v;
        }
        JSONObject bestW = pickBestWorkedByEntry(item.optJSONArray("worked_by"), "");
        if (bestW != null) {
            String s = firstNonEmpty(str(bestW, "session"), str(bestW, "session_id"));
            if (!s.isEmpty()) return s;
        }
        JSONArray activity = item.optJSONArray("activity");
        if (activity != null && activity.length() > 0) {
            String fallbackSid = "";
            for (int i = 0; i < activity.length(); i++) {
                JSONObject row = activity.optJSONObject(i);
                if (row == null) continue;
                String s = extractSessionFromActivityRow(row);
                if (s.isEmpty()) continue;
                String action = str(row, "action").toLowerCase(Locale.ROOT);
                if ("unit.needs".equals(action) || "unit.update".equals(action)
                        || "unit.create".equals(action) || "review.create".equals(action)) {
                    return s;
                }
                if (fallbackSid.isEmpty()) fallbackSid = s;
            }
            if (!fallbackSid.isEmpty()) return fallbackSid;
        }
        JSONArray comments = item.optJSONArray("comments");
        if (comments != null && comments.length() > 0) {
            for (int i = comments.length() - 1; i >= 0; i--) {
                JSONObject c = comments.optJSONObject(i);
                if (c == null) continue;
                String s = firstNonEmpty(str(c, "session"), str(c, "session_id"));
                if (!s.isEmpty()) return s;
            }
        }
        String[] actorKeys = {"actor", "by", "author", "writer"};
        for (String k : actorKeys) {
            String tail = extractHashSession(str(item, k));
            if (!tail.isEmpty()) return tail;
        }
        JSONArray members = item.optJSONArray("members");
        if (members != null && members.length() > 0) {
            for (int i = 0; i < members.length(); i++) {
                JSONObject m = members.optJSONObject(i);
                if (m == null) continue;
                String s = extractAuthorSessionId(m);
                if (!s.isEmpty()) return s;
            }
        }
        return "";
    }

    public static String extractUnitUid(JSONObject item) {
        if (item == null) return "";
        String[] explicitFields = {"uid", "unit_uid", "unit_id", "unit", "target_uid"};
        for (String field : explicitFields) {
            String candidate = str(item, field);
            if (!candidate.isEmpty() && !PURE_DIGITS.matcher(candidate).matches()) {
                return candidate;
            }
        }
        String fallbackId = str(item, "id");
        if (!fallbackId.isEmpty() && isLikelyUnitUid(fallbackId)) {
            return fallbackId;
        }
        return "";
    }

    public static boolean isLikelyUnitUid(String value) {
        if (value == null || value.trim().isEmpty()) return false;
        return UNIT_UID_PATTERN.matcher(value.trim()).matches();
    }
}
