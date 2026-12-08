/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio.model;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Arrays;
import java.util.Collection;
import java.util.Collections;
import java.util.LinkedHashMap;
import java.util.LinkedHashSet;
import java.util.List;
import java.util.Locale;
import java.util.Map;
import java.util.Set;

/**
 * Pure-Java model of ARK Studio's built-in node markers (mirroring
 * {@code ark_studio/server/internal/store/markers/markers.go} and {@code ark_studio/web/js/markers.js}).
 *
 * <p>A marker on a node is stored as the tag {@code "marker:<id>"}. In an exclusive group a node
 * holds at most one marker (adding one replaces the others of that group; tapping an already-set
 * marker removes it).
 */
public final class NodeMarkers {
    public static final String PREFIX = "marker:";
    public static final String CUSTOM_GROUP_ID = "custom";
    public static final String CUSTOM_FOLDER_GLYPH = "📁";
    public static final String CUSTOM_FOLDER_COLOR = "#6366F1";
    public static final int MAX_FOLDER_NAME_LENGTH = 32;

    /** Validation result for a user-supplied custom bookmark folder name. */
    public static final class FolderValidation {
        public enum Error { NONE, EMPTY, CONTAINS_COLON, TOO_LONG, CONFLICTS_BUILTIN }

        public final boolean valid;
        public final String name;
        public final Error error;

        private FolderValidation(boolean valid, String name, Error error) {
            this.valid = valid;
            this.name = name;
            this.error = error;
        }

        public static FolderValidation ok(String name) {
            return new FolderValidation(true, name, Error.NONE);
        }

        public static FolderValidation fail(Error error) {
            return new FolderValidation(false, "", error);
        }
    }

    private NodeMarkers() {}

    public static final class Marker {
        public final String id;
        public final String glyph;
        public final String colorHex;
        public final String customLabel;
        public final String groupId;

        public Marker(String id, String glyph, String colorHex, String customLabel, String groupId) {
            this.id = id == null ? "" : id.trim();
            this.glyph = glyph == null ? "" : glyph.trim();
            this.colorHex = (colorHex == null || colorHex.trim().isEmpty()) ? "#F59E0B" : colorHex.trim();
            this.customLabel = customLabel == null ? "" : customLabel.trim();
            this.groupId = groupId == null ? "" : groupId.trim();
        }

        public String tag() {
            return PREFIX + id;
        }
    }

    public static final class Group {
        public final String id;
        public final String customName;
        public final boolean exclusive;
        public final List<Marker> markers;

        public Group(String id, String customName, boolean exclusive, List<Marker> markers) {
            this.id = id == null ? "" : id.trim();
            this.customName = customName == null ? "" : customName.trim();
            this.exclusive = exclusive;
            this.markers = Collections.unmodifiableList(new ArrayList<>(markers));
        }
    }

    private static final List<Group> DEFAULTS = Collections.unmodifiableList(Arrays.asList(
            new Group("star", "", true, Arrays.asList(
                    new Marker("star-yellow", "★", "#F59E0B", "", "star"),
                    new Marker("star-red", "★", "#EF4444", "", "star"),
                    new Marker("star-blue", "★", "#3B82F6", "", "star"),
                    new Marker("star-green", "★", "#22C55E", "", "star"))),
            new Group("flag", "", true, Arrays.asList(
                    new Marker("flag-red", "⚑", "#EF4444", "", "flag"),
                    new Marker("flag-orange", "⚑", "#F97316", "", "flag"),
                    new Marker("flag-blue", "⚑", "#3B82F6", "", "flag"),
                    new Marker("flag-green", "⚑", "#22C55E", "", "flag"))),
            new Group("priority", "", true, Arrays.asList(
                    new Marker("priority-1", "①", "#EF4444", "", "priority"),
                    new Marker("priority-2", "②", "#F97316", "", "priority"),
                    new Marker("priority-3", "③", "#3B82F6", "", "priority"))),
            new Group("progress", "", true, Arrays.asList(
                    new Marker("progress-0", "○", "#64748B", "", "progress"),
                    new Marker("progress-25", "◔", "#0EA5E9", "", "progress"),
                    new Marker("progress-50", "◑", "#0EA5E9", "", "progress"),
                    new Marker("progress-75", "◕", "#0EA5E9", "", "progress"),
                    new Marker("progress-100", "●", "#22C55E", "", "progress"))),
            new Group("symbol", "", false, Arrays.asList(
                    new Marker("check-green", "✓", "#22C55E", "", "symbol"),
                    new Marker("question", "?", "#38BDF8", "", "symbol"),
                    new Marker("priority", "!", "#FB923C", "", "symbol")))
    ));

    public static List<Group> defaults() {
        return DEFAULTS;
    }

    /** Parses {@code settings.markers} JSON ({@code {"groups": [...]}}) or falls back to {@link #defaults()}. */
    public static List<Group> parseGroups(JSONObject markersSetting) {
        if (markersSetting == null) return DEFAULTS;
        JSONArray arr = markersSetting.optJSONArray("groups");
        if (arr == null || arr.length() == 0) return DEFAULTS;
        List<Group> out = new ArrayList<>();
        for (int i = 0; i < arr.length(); i++) {
            JSONObject g = arr.optJSONObject(i);
            if (g == null) continue;
            String gid = g.optString("id", "").trim();
            if (gid.isEmpty()) continue;
            String name = g.optString("name", "").trim();
            boolean exclusive = g.optBoolean("exclusive", false);
            JSONArray mArr = g.optJSONArray("markers");
            List<Marker> list = new ArrayList<>();
            for (int j = 0; mArr != null && j < mArr.length(); j++) {
                JSONObject mo = mArr.optJSONObject(j);
                if (mo == null) continue;
                String mid = mo.optString("id", "").trim();
                String glyph = mo.optString("glyph", "").trim();
                if (mid.isEmpty() || glyph.isEmpty()) continue;
                list.add(new Marker(mid, glyph, mo.optString("color", "#F59E0B"),
                        mo.optString("label", ""), gid));
            }
            if (!list.isEmpty()) {
                out.add(new Group(gid, name, exclusive, list));
            }
        }
        return out.isEmpty() ? DEFAULTS : Collections.unmodifiableList(out);
    }

    /** Extracts a flat map of {@code markerId -> Marker} for fast badge lookups. */
    public static Map<String, Marker> indexById(List<Group> groups) {
        Map<String, Marker> map = new LinkedHashMap<>();
        List<Group> src = (groups == null || groups.isEmpty()) ? DEFAULTS : groups;
        for (Group g : src) {
            for (Marker m : g.markers) {
                map.put(m.id, m);
            }
        }
        return map;
    }

    /** Extracts all string tags from a unit JSON object's {@code tags} array. */
    public static List<String> tagsFromJson(JSONObject unit) {
        List<String> out = new ArrayList<>();
        if (unit == null) return out;
        JSONArray arr = unit.optJSONArray("tags");
        for (int i = 0; arr != null && i < arr.length(); i++) {
            String t = arr.optString(i, "").trim();
            if (!t.isEmpty()) out.add(t);
        }
        return out;
    }

    /** Returns ordered marker IDs (without {@code "marker:"} prefix) present in {@code tags}. */
    public static List<String> extractMarkerIds(List<String> tags) {
        List<String> out = new ArrayList<>();
        if (tags == null) return out;
        for (String t : tags) {
            if (t != null && t.startsWith(PREFIX) && t.length() > PREFIX.length()) {
                String id = t.substring(PREFIX.length()).trim();
                if (!id.isEmpty() && !out.contains(id)) out.add(id);
            }
        }
        return out;
    }

    /** Returns resolved {@link Marker} descriptors for all marker tags present on a unit. */
    public static List<Marker> activeMarkers(List<String> tags, List<Group> groups) {
        List<String> ids = extractMarkerIds(tags);
        if (ids.isEmpty()) return Collections.emptyList();
        Map<String, Marker> idx = indexById(groups);
        List<Marker> out = new ArrayList<>(ids.size());
        for (String id : ids) {
            Marker found = idx.get(id);
            if (found != null) {
                out.add(found);
            } else {
                out.add(new Marker(id, CUSTOM_FOLDER_GLYPH, CUSTOM_FOLDER_COLOR, id, CUSTOM_GROUP_ID));
            }
        }
        return out;
    }

    /** Returns {@code true} if {@code m} represents a user-defined custom bookmark folder. */
    public static boolean isCustomFolder(Marker m) {
        return m != null && CUSTOM_GROUP_ID.equals(m.groupId);
    }

    /** Returns {@code true} if {@code id} is a non-empty custom folder (not a built-in marker ID). */
    public static boolean isCustomFolderId(String id, List<Group> groups) {
        String clean = id == null ? "" : id.trim();
        if (clean.isEmpty()) return false;
        return !indexById(groups).containsKey(clean);
    }

    /** Strips control characters, collapses consecutive whitespace, and trims a folder name. */
    public static String sanitizeFolderName(String raw) {
        if (raw == null) return "";
        StringBuilder sb = new StringBuilder(raw.length());
        boolean lastSpace = false;
        for (int i = 0; i < raw.length(); i++) {
            char ch = raw.charAt(i);
            if (ch < 0x20 || ch == 0x7F) {
                if (!lastSpace) {
                    sb.append(' ');
                    lastSpace = true;
                }
            } else if (Character.isWhitespace(ch)) {
                if (!lastSpace) {
                    sb.append(' ');
                    lastSpace = true;
                }
            } else {
                sb.append(ch);
                lastSpace = false;
            }
        }
        return sb.toString().trim();
    }

    /**
     * Validates a custom bookmark folder name under the cross-platform {@code marker:<name>}
     * protocol (shared with Web/Desktop T-0359): non-empty, no {@code :}, at most 32 code points,
     * and never colliding with a built-in marker ID.
     */
    public static FolderValidation validateFolderName(String raw, List<Group> groups) {
        String clean = sanitizeFolderName(raw);
        if (clean.isEmpty()) {
            return FolderValidation.fail(FolderValidation.Error.EMPTY);
        }
        if (clean.indexOf(':') >= 0) {
            return FolderValidation.fail(FolderValidation.Error.CONTAINS_COLON);
        }
        if (clean.codePointCount(0, clean.length()) > MAX_FOLDER_NAME_LENGTH) {
            return FolderValidation.fail(FolderValidation.Error.TOO_LONG);
        }
        Map<String, Marker> builtIns = indexById(groups);
        if (builtIns.containsKey(clean) || builtIns.containsKey(clean.toLowerCase(Locale.ROOT))) {
            return FolderValidation.fail(FolderValidation.Error.CONFLICTS_BUILTIN);
        }
        return FolderValidation.ok(clean);
    }

    /** Normalizes a valid custom folder name, or returns {@code ""} if invalid. */
    public static String normalizeFolderName(String raw, List<Group> groups) {
        FolderValidation v = validateFolderName(raw, groups);
        return v.valid ? v.name : "";
    }

    /** Extracts ordered unique custom bookmark folder names from {@code tags}. */
    public static List<String> extractCustomFolders(List<String> tags, List<Group> groups) {
        List<String> ids = extractMarkerIds(tags);
        if (ids.isEmpty()) return Collections.emptyList();
        Map<String, Marker> builtIns = indexById(groups);
        List<String> out = new ArrayList<>();
        for (String id : ids) {
            if (!builtIns.containsKey(id) && !out.contains(id)) {
                out.add(id);
            }
        }
        return out;
    }

    /** Returns {@code true} if {@code tags} belongs to the given custom bookmark folder. */
    public static boolean hasCustomFolder(List<String> tags, String folderName) {
        String clean = folderName == null ? "" : folderName.trim();
        if (clean.isEmpty() || tags == null) return false;
        String target = PREFIX + clean;
        for (String t : tags) {
            if (target.equals(t)) return true;
        }
        return false;
    }

    /** Scans a JSON array of unit objects and collects all unique custom bookmark folder names. */
    public static List<String> collectCustomFoldersFromUnits(JSONArray units, List<Group> groups) {
        if (units == null || units.length() == 0) return Collections.emptyList();
        Map<String, Marker> builtIns = indexById(groups);
        LinkedHashSet<String> seen = new LinkedHashSet<>();
        for (int i = 0; i < units.length(); i++) {
            JSONObject u = units.optJSONObject(i);
            if (u == null) continue;
            for (String id : extractMarkerIds(tagsFromJson(u))) {
                if (!builtIns.containsKey(id)) {
                    seen.add(id);
                }
            }
        }
        return new ArrayList<>(seen);
    }

    /**
     * Merges locally persisted custom folders (MRU order) with server-discovered custom folders
     * while removing duplicates and filtering out any built-in marker IDs.
     */
    public static List<String> mergeCustomFolderCatalog(
            Collection<String> savedLocal,
            Collection<String> discoveredFromUnits,
            List<Group> groups) {
        Map<String, Marker> builtIns = indexById(groups);
        LinkedHashSet<String> merged = new LinkedHashSet<>();
        if (savedLocal != null) {
            for (String raw : savedLocal) {
                String clean = sanitizeFolderName(raw);
                if (!clean.isEmpty() && clean.indexOf(':') < 0 && !builtIns.containsKey(clean)) {
                    merged.add(clean);
                }
            }
        }
        if (discoveredFromUnits != null) {
            for (String raw : discoveredFromUnits) {
                String clean = sanitizeFolderName(raw);
                if (!clean.isEmpty() && clean.indexOf(':') < 0 && !builtIns.containsKey(clean)) {
                    merged.add(clean);
                }
            }
        }
        return new ArrayList<>(merged);
    }

    /** Encodes a custom folder catalog to a compact JSON array string for persistence. */
    public static String encodeFolderCatalog(Collection<String> folders) {
        JSONArray arr = new JSONArray();
        if (folders != null) {
            LinkedHashSet<String> dedup = new LinkedHashSet<>();
            for (String f : folders) {
                String clean = sanitizeFolderName(f);
                if (!clean.isEmpty() && clean.indexOf(':') < 0 && dedup.add(clean)) {
                    arr.put(clean);
                }
            }
        }
        return arr.toString();
    }

    /** Decodes a persisted JSON array string back into an ordered custom folder list. */
    public static List<String> decodeFolderCatalog(String raw) {
        if (raw == null || raw.trim().isEmpty()) return new ArrayList<>();
        try {
            JSONArray arr = new JSONArray(raw);
            LinkedHashSet<String> out = new LinkedHashSet<>();
            for (int i = 0; i < arr.length(); i++) {
                String clean = sanitizeFolderName(arr.optString(i, ""));
                if (!clean.isEmpty() && clean.indexOf(':') < 0) {
                    out.add(clean);
                }
            }
            return new ArrayList<>(out);
        } catch (Exception ignored) {
            return new ArrayList<>();
        }
    }

    /** Returns {@code true} if {@code tags} contains any {@code marker:*} tag. */
    public static boolean hasAnyMarker(List<String> tags) {
        if (tags == null) return false;
        for (String t : tags) {
            if (t != null && t.startsWith(PREFIX) && t.length() > PREFIX.length()) return true;
        }
        return false;
    }

    /** Returns {@code true} if {@code tags} contains any marker belonging to {@code groupId}. */
    public static boolean hasMarkerInGroup(List<String> tags, List<Group> groups, String groupId) {
        if (tags == null || groupId == null || groupId.isEmpty()) return false;
        for (Marker m : activeMarkers(tags, groups)) {
            if (groupId.equals(m.groupId)) return true;
        }
        return false;
    }

    /**
     * Toggles {@code markerId} in {@code currentTags} using ARK's exact marker rules:
     * if already present, removes it; otherwise adds {@code marker:<id>} and removes any sibling
     * markers from the same exclusive group. All non-marker tags are preserved verbatim.
     */
    public static List<String> toggleMarker(List<String> currentTags, List<Group> groups, String markerId) {
        String id = markerId == null ? "" : markerId.trim();
        if (id.isEmpty()) return currentTags == null ? new ArrayList<>() : new ArrayList<>(currentTags);
        String targetTag = PREFIX + id;
        List<Group> src = (groups == null || groups.isEmpty()) ? DEFAULTS : groups;

        boolean alreadyHas = false;
        if (currentTags != null) {
            for (String t : currentTags) {
                if (targetTag.equals(t)) {
                    alreadyHas = true;
                    break;
                }
            }
        }

        Set<String> exclusiveSiblings = new LinkedHashSet<>();
        if (!alreadyHas) {
            for (Group g : src) {
                if (!g.exclusive) continue;
                boolean inGroup = false;
                for (Marker m : g.markers) {
                    if (id.equals(m.id)) {
                        inGroup = true;
                        break;
                    }
                }
                if (inGroup) {
                    for (Marker m : g.markers) {
                        exclusiveSiblings.add(m.tag());
                    }
                    break;
                }
            }
        }

        List<String> next = new ArrayList<>();
        if (currentTags != null) {
            for (String t : currentTags) {
                if (t == null || t.trim().isEmpty()) continue;
                if (alreadyHas && targetTag.equals(t)) continue;
                if (!alreadyHas && exclusiveSiblings.contains(t)) continue;
                if (!next.contains(t)) next.add(t);
            }
        }
        if (!alreadyHas) {
            next.add(targetTag);
        }
        return next;
    }

    /** Parses a {@code #RRGGBB} hex string safely into an ARGB int without android.graphics dependency. */
    public static int parseHexColor(String hex, int fallback) {
        if (hex == null) return fallback;
        String clean = hex.trim();
        if (clean.startsWith("#")) clean = clean.substring(1);
        if (clean.length() == 6) {
            try {
                return (int) (0xFF000000L | Long.parseLong(clean, 16));
            } catch (NumberFormatException ignored) {
                return fallback;
            }
        }
        return fallback;
    }

    /** Localized built-in group title (zh / en). */
    public static String groupDisplayName(Group g, boolean zh) {
        if (g == null) return "";
        if (!g.customName.isEmpty()) return g.customName;
        switch (g.id.toLowerCase(Locale.ROOT)) {
            case "star": return zh ? "星标" : "Stars";
            case "flag": return zh ? "旗标" : "Flags";
            case "priority": return zh ? "优先级" : "Priority";
            case "progress": return zh ? "进度" : "Progress";
            case "symbol": return zh ? "符号" : "Symbols";
            default: return g.id;
        }
    }

    /** Localized built-in marker label (zh / en). */
    public static String markerDisplayName(Marker m, boolean zh) {
        if (m == null) return "";
        if (!m.customLabel.isEmpty()) return m.customLabel;
        switch (m.id.toLowerCase(Locale.ROOT)) {
            case "star-yellow": return zh ? "黄星" : "Yellow star";
            case "star-red": return zh ? "红星" : "Red star";
            case "star-blue": return zh ? "蓝星" : "Blue star";
            case "star-green": return zh ? "绿星" : "Green star";
            case "flag-red": return zh ? "红旗" : "Red flag";
            case "flag-orange": return zh ? "橙旗" : "Orange flag";
            case "flag-blue": return zh ? "蓝旗" : "Blue flag";
            case "flag-green": return zh ? "绿旗" : "Green flag";
            case "priority-1": return zh ? "优先级 1" : "Priority 1";
            case "priority-2": return zh ? "优先级 2" : "Priority 2";
            case "priority-3": return zh ? "优先级 3" : "Priority 3";
            case "progress-0": return zh ? "未开始" : "Not started";
            case "progress-25": return zh ? "25%" : "25%";
            case "progress-50": return zh ? "50%" : "50%";
            case "progress-75": return zh ? "75%" : "75%";
            case "progress-100": return zh ? "已完成" : "Done";
            case "check-green": return zh ? "已确认" : "Check";
            case "question": return zh ? "疑问" : "Question";
            case "priority": return zh ? "重要" : "Important";
            default: return m.id;
        }
    }
}
