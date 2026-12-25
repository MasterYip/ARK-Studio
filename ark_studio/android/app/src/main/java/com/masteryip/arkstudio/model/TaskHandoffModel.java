/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.io.UnsupportedEncodingException;
import java.net.URLEncoder;
import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collections;
import java.util.HashSet;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/**
 * Pure-Java model for unified Quick Record & Dispatch and Task Handoff
 * ({@code GET/POST /api/task-handoff}), aligned with D-0770 Option A,
 * Go {@code routes_taskhandoff.go}, and Web {@code task-handoff-model.js}.
 */
public final class TaskHandoffModel {
    public static final String KIND_SESSION = "session";
    public static final String KIND_NEW_DEFAULT = "new";
    public static final String KIND_NEW_CUSTOM = "new_dialog";
    public static final String KIND_SAVE_ONLY = "none";

    public static final String MODE_QUEUE = "queue";
    public static final String MODE_NOW = "now";
    public static final String MODE_AUTO = "auto";

    public static final String VISIBILITY_HIDDEN = "hidden";
    public static final String VISIBILITY_PRIMARY = "primary";
    public static final String VISIBILITY_REASSIGN = "reassign";

    public static final Set<String> DISPATCHABLE_TYPES = Collections.unmodifiableSet(
            new HashSet<>(Arrays.asList("idea", "question", "task", "claim")));
    private static final Set<String> TERMINAL_DISPATCH_STATUSES = Collections.unmodifiableSet(
            new HashSet<>(Arrays.asList("done", "abandoned", "archived")));
    private static final Set<String> PRIMARY_DISPATCH_STATUSES = Collections.unmodifiableSet(
            new HashSet<>(Arrays.asList("inbox", "open", "blocked")));
    private static final Set<String> LIVE_AGENT_SESSION_STATUSES = Collections.unmodifiableSet(
            new HashSet<>(Arrays.asList("running", "starting", "waiting", "idle", "working")));

    private TaskHandoffModel() {}

    /** Candidate existing session returned by GET /api/task-handoff. */
    public static final class SessionCandidate {
        public final String id;
        public final String title;
        public final String platform;
        public final String platformLabel;
        public final String status;
        public final boolean active;
        public final boolean running;
        public final boolean resumable;
        public final String match;
        public final boolean suggested;

        public SessionCandidate(
                String id, String title, String platform, String platformLabel,
                String status, boolean active, boolean resumable, String match, boolean suggested) {
            this.id = clean(id);
            this.title = clean(title).isEmpty() ? this.id : clean(title);
            this.platform = clean(platform);
            this.platformLabel = clean(platformLabel).isEmpty() ? this.platform : clean(platformLabel);
            this.status = clean(status).toLowerCase(Locale.ROOT);
            this.running = isRunningStatus(this.status, active);
            this.active = active || this.running;
            this.resumable = resumable || !this.active;
            this.match = clean(match).toLowerCase(Locale.ROOT);
            this.suggested = suggested;
        }
    }

    /** Server-advertised quick-launch defaults from GET /api/task-handoff. */
    public static final class DefaultLaunch {
        public final boolean canLaunch;
        public final String provider;
        public final String providerLabel;
        public final String model;
        public final String accessMode;

        public DefaultLaunch(boolean canLaunch, String provider, String providerLabel, String model, String accessMode) {
            this.canLaunch = canLaunch;
            this.provider = clean(provider);
            this.providerLabel = clean(providerLabel).isEmpty() ? this.provider : clean(providerLabel);
            this.model = clean(model);
            this.accessMode = clean(accessMode);
        }

        public static DefaultLaunch empty() {
            return new DefaultLaunch(false, "", "", "", "");
        }
    }

    /** Parsed GET /api/task-handoff response. */
    public static final class HandoffQuery {
        public final String unit;
        public final List<SessionCandidate> sessions;
        public final DefaultLaunch defaultLaunch;

        public HandoffQuery(String unit, List<SessionCandidate> sessions, DefaultLaunch defaultLaunch) {
            this.unit = clean(unit);
            this.sessions = sessions == null ? Collections.emptyList() : Collections.unmodifiableList(sessions);
            this.defaultLaunch = defaultLaunch == null ? DefaultLaunch.empty() : defaultLaunch;
        }
    }

    /** Selected target option in the target-session rail. */
    public static final class TargetChoice {
        public final String kind;
        public final String sessionId;
        public final SessionCandidate session;

        public TargetChoice(String kind, String sessionId, SessionCandidate session) {
            this.kind = clean(kind);
            this.sessionId = clean(sessionId);
            this.session = session;
        }

        public boolean isSession() { return KIND_SESSION.equals(kind) && !sessionId.isEmpty(); }
        public boolean isNewDefault() { return KIND_NEW_DEFAULT.equals(kind); }
        public boolean isNewCustom() { return KIND_NEW_CUSTOM.equals(kind); }
        public boolean isSaveOnly() { return KIND_SAVE_ONLY.equals(kind); }
        public boolean isRunningSession() { return isSession() && session != null && session.running; }
    }

    /** True when a live agent session currently owns, checks out, or actively works on this unit. */
    public static boolean hasActiveAgentOwner(JSONObject unit) {
        if (unit == null) return false;
        JSONObject co = unit.optJSONObject("checkout");
        if (co != null) {
            String coSid = clean(co.optString("session_id", co.optString("session", "")));
            boolean alive = !co.has("session_alive") || co.optBoolean("session_alive", true);
            if (!coSid.isEmpty() && alive) return true;
        }
        if (unit.optBoolean("owner_session_alive", false)) return true;
        String ownerSession = clean(unit.optString("owner_session", ""));
        JSONArray workedBy = unit.optJSONArray("worked_by");
        if (workedBy != null) {
            for (int i = 0; i < workedBy.length(); i++) {
                JSONObject w = workedBy.optJSONObject(i);
                if (w == null) continue;
                String st = clean(w.optString("status", "")).toLowerCase(Locale.ROOT);
                if (!LIVE_AGENT_SESSION_STATUSES.contains(st)) continue;
                int writes = w.optInt("writes", 0);
                String present = clean(w.optString("present", "")).toLowerCase(Locale.ROOT);
                String wSession = clean(w.optString("session", w.optString("session_id", "")));
                if (writes > 0 || "working".equals(present)
                        || (!ownerSession.isEmpty() && ownerSession.equals(wSession))) {
                    return true;
                }
            }
        }
        return false;
    }

    /**
     * Three-tier dispatch visibility (D-0786 Option A), aligned with Web {@code task-handoff-model.js}:
     * - {@link #VISIBILITY_HIDDEN}: non-dispatchable type, archived, or terminal status (done/abandoned/archived).
     * - {@link #VISIBILITY_PRIMARY}: inbox/open/blocked (or empty) with no live owning agent.
     * - {@link #VISIBILITY_REASSIGN}: active/review or live owning agent (overflow menu reassign only).
     */
    public static String dispatchVisibility(String type, String status) {
        String t = clean(type).toLowerCase(Locale.ROOT);
        if (!DISPATCHABLE_TYPES.contains(t)) return VISIBILITY_HIDDEN;
        String st = clean(status).toLowerCase(Locale.ROOT);
        if (TERMINAL_DISPATCH_STATUSES.contains(st)) return VISIBILITY_HIDDEN;
        if ("active".equals(st) || "review".equals(st)) return VISIBILITY_REASSIGN;
        if (st.isEmpty() || PRIMARY_DISPATCH_STATUSES.contains(st)) return VISIBILITY_PRIMARY;
        return VISIBILITY_REASSIGN;
    }

    public static String dispatchVisibility(JSONObject unit) {
        if (unit == null) return VISIBILITY_HIDDEN;
        if (unit.optBoolean("archived", false)) return VISIBILITY_HIDDEN;
        String base = dispatchVisibility(unit.optString("type", ""), unit.optString("status", ""));
        if (VISIBILITY_HIDDEN.equals(base)) return VISIBILITY_HIDDEN;
        if (VISIBILITY_PRIMARY.equals(base) && hasActiveAgentOwner(unit)) return VISIBILITY_REASSIGN;
        return base;
    }

    public static boolean isPrimaryDispatchUnit(JSONObject unit) {
        return VISIBILITY_PRIMARY.equals(dispatchVisibility(unit));
    }

    public static boolean isReassignDispatchUnit(JSONObject unit) {
        return VISIBILITY_REASSIGN.equals(dispatchVisibility(unit));
    }

    /** Whether a unit with the given type and status can be dispatched or reassigned to an Agent session. */
    public static boolean isDispatchableUnit(String type, String status) {
        return !VISIBILITY_HIDDEN.equals(dispatchVisibility(type, status));
    }

    public static boolean isDispatchableUnit(JSONObject unit) {
        return !VISIBILITY_HIDDEN.equals(dispatchVisibility(unit));
    }

    public static boolean isRunningStatus(String status, boolean active) {
        String st = clean(status).toLowerCase(Locale.ROOT);
        if ("running".equals(st) || "starting".equals(st)) return true;
        return active && st.isEmpty();
    }

    /** Builds the GET /api/task-handoff query path with URL-encoded optional parameters. */
    public static String buildQueryPath(
            String unitUid, List<String> tags, String query, String type, boolean includeStopped) {
        StringBuilder sb = new StringBuilder("/api/task-handoff");
        String sep = "?";
        String u = clean(unitUid);
        if (!u.isEmpty()) {
            sb.append(sep).append("unit=").append(enc(u));
            sep = "&";
        }
        if (tags != null && !tags.isEmpty()) {
            StringBuilder joined = new StringBuilder();
            for (String tag : tags) {
                String t = clean(tag);
                if (t.isEmpty()) continue;
                if (joined.length() > 0) joined.append(',');
                joined.append(t);
            }
            if (joined.length() > 0) {
                sb.append(sep).append("tags=").append(enc(joined.toString()));
                sep = "&";
            }
        }
        String q = clean(query);
        if (!q.isEmpty()) {
            sb.append(sep).append("q=").append(enc(q));
            sep = "&";
        }
        String tp = clean(type);
        if (!tp.isEmpty()) {
            sb.append(sep).append("type=").append(enc(tp));
            sep = "&";
        }
        if (includeStopped) {
            sb.append(sep).append("include_stopped=1");
        }
        return sb.toString();
    }

    /** Parses GET /api/task-handoff JSON into typed candidates and default_launch metadata. */
    public static HandoffQuery parseResponse(JSONObject raw) {
        if (raw == null) return new HandoffQuery("", Collections.emptyList(), DefaultLaunch.empty());
        String unit = clean(raw.optString("unit", ""));
        List<SessionCandidate> list = new ArrayList<>();
        JSONArray arr = raw.optJSONArray("sessions");
        if (arr != null) {
            for (int i = 0; i < arr.length(); i++) {
                JSONObject s = arr.optJSONObject(i);
                if (s == null) continue;
                String id = clean(s.optString("id", ""));
                if (id.isEmpty()) continue;
                list.add(new SessionCandidate(
                        id,
                        s.optString("title", ""),
                        s.optString("platform", ""),
                        s.optString("platform_label", ""),
                        s.optString("status", ""),
                        s.optBoolean("active", false),
                        s.optBoolean("resumable", false),
                        s.optString("match", ""),
                        s.optBoolean("suggested", false)));
            }
        }
        JSONObject dl = raw.optJSONObject("default_launch");
        DefaultLaunch launch = DefaultLaunch.empty();
        if (dl != null) {
            boolean can = dl.optBoolean("can_launch", false);
            String prov = clean(dl.optString("provider", dl.optString("platform", "")));
            String provLabel = clean(dl.optString("provider_label", dl.optString("platform_label", prov)));
            String model = clean(dl.optString("model", ""));
            String access = clean(dl.optString("access_mode", ""));
            if (prov.isEmpty()) {
                JSONArray providers = dl.optJSONArray("providers");
                if (providers != null && providers.length() > 0) {
                    JSONObject first = providers.optJSONObject(0);
                    if (first != null) {
                        prov = clean(first.optString("id", ""));
                        provLabel = clean(first.optString("label", prov));
                    } else {
                        prov = clean(providers.optString(0, ""));
                        provLabel = prov;
                    }
                }
            }
            boolean effectiveCan = dl.has("can_launch") ? can : !prov.isEmpty();
            launch = new DefaultLaunch(effectiveCan, prov, provLabel, model, access);
        }
        return new HandoffQuery(unit, list, launch);
    }

    /** Picks the default dispatch target: suggested session (or first valid), else new / new_dialog. */
    public static TargetChoice pickDefaultTarget(List<SessionCandidate> sessions, boolean canQuickStart) {
        if (sessions != null && !sessions.isEmpty()) {
            for (SessionCandidate s : sessions) {
                if (s != null && !s.id.isEmpty() && s.suggested) {
                    return new TargetChoice(KIND_SESSION, s.id, s);
                }
            }
            for (SessionCandidate s : sessions) {
                if (s != null && !s.id.isEmpty()) {
                    return new TargetChoice(KIND_SESSION, s.id, s);
                }
            }
        }
        return new TargetChoice(canQuickStart ? KIND_NEW_DEFAULT : KIND_NEW_CUSTOM, "", null);
    }

    /** Normalizes delivery mode for POST /api/task-handoff. */
    public static String normalizeMode(TargetChoice target, String selectedMode) {
        if (target == null || !target.isRunningSession()) return MODE_AUTO;
        return MODE_NOW.equals(clean(selectedMode)) ? MODE_NOW : MODE_QUEUE;
    }

    /** Builds atomic POST /api/task-handoff payload that creates a unit and dispatches it. */
    public static JSONObject buildAtomicCreatePayload(
            String type, String title, String body, List<String> tags,
            String sessionId, String note, String mode) throws JSONException {
        JSONObject create = new JSONObject()
                .put("type", clean(type).isEmpty() ? "idea" : clean(type))
                .put("title", clean(title))
                .put("body", body == null ? "" : body.trim())
                .put("status", "open")
                .put("importance", "p2");
        if (tags != null && !tags.isEmpty()) {
            JSONArray tagArr = new JSONArray();
            for (String tg : tags) {
                String c = clean(tg);
                if (!c.isEmpty()) tagArr.put(c);
            }
            if (tagArr.length() > 0) create.put("tags", tagArr);
        }
        JSONObject payload = new JSONObject()
                .put("create", create)
                .put("session", clean(sessionId))
                .put("mode", clean(mode).isEmpty() ? MODE_AUTO : clean(mode));
        if (!clean(note).isEmpty()) payload.put("note", clean(note));
        return payload;
    }

    /** Builds POST /api/task-handoff payload for an already-created unit. */
    public static JSONObject buildExistingUnitPayload(
            String unitUid, String sessionId, String note, String mode) throws JSONException {
        JSONObject payload = new JSONObject()
                .put("unit", clean(unitUid))
                .put("session", clean(sessionId))
                .put("mode", clean(mode).isEmpty() ? MODE_AUTO : clean(mode));
        if (!clean(note).isEmpty()) payload.put("note", clean(note));
        return payload;
    }

    /** Whether an HTTP error indicates an older server without extended /api/task-handoff. */
    public static boolean isLegacyServerFallbackStatus(int httpStatus) {
        return httpStatus == 400 || httpStatus == 404 || httpStatus == 405 || httpStatus == 501;
    }

    /** Whether an image-bearing ShareActivity dispatch must upload before calling /api/task-handoff. */
    public static boolean requiresCreateUploadThenHandoff(boolean hasImage, TargetChoice target) {
        return hasImage && target != null && target.isSession();
    }

    /** Formats a compact session summary line ("Title · Provider"). */
    public static String compactSessionLabel(SessionCandidate s) {
        if (s == null) return "";
        if (s.platformLabel.isEmpty()) return s.title;
        return s.title + " · " + s.platformLabel;
    }

    private static String enc(String v) {
        try {
            return URLEncoder.encode(v, "UTF-8").replace("+", "%20");
        } catch (UnsupportedEncodingException impossible) {
            throw new IllegalStateException(impossible);
        }
    }

    private static String clean(String v) {
        return v == null ? "" : v.trim();
    }
}
