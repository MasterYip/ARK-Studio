package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;

import org.json.JSONArray;
import org.json.JSONObject;

import java.util.*;

final class ResearchModel {
    private ResearchModel() {}

    static List<JSONObject> rows(JSONArray array) {
        List<JSONObject> list = new ArrayList<>();
        for (int i = 0; array != null && i < array.length(); i++) {
            JSONObject item = array.optJSONObject(i);
            if (item != null) list.add(item);
        }
        return list;
    }

    static String text(JSONObject obj, String key) {
        return obj == null || obj.isNull(key) ? "" : obj.optString(key);
    }

    static boolean hasTag(JSONObject row, String tag) {
        JSONArray tags = row.optJSONArray("tags");
        for (int i = 0; tags != null && i < tags.length(); i++) {
            if (tag.equals(tags.optString(i))) return true;
        }
        return false;
    }

    static String detailPath(String ref, boolean exact) {
        if (!ref.contains(":")) return "/api/units/" + ArkClient.enc(ref) + "/members?full=1";
        StringBuilder path = new StringBuilder("/api/project/branch-topic?full=1");
        for (String tag : new LinkedHashSet<>(Arrays.asList(ref.trim().split("\\s+")))) {
            int colon = tag.indexOf(':');
            if (colon >= 0 && colon + 1 < tag.length())
                path.append("&name=").append(ArkClient.enc(tag.substring(colon + 1)));
        }
        return path.append(exact ? "&exact=1" : "").toString();
    }

    static final class Row {
        final String key, label;
        final JSONObject data;
        final int depth;
        boolean children;

        Row(String key, String label, JSONObject data, int depth) {
            this.key = key;
            this.label = label;
            this.data = data;
            this.depth = depth;
        }
    }

    static List<Row> lineTree(JSONObject response) {
        Map<String, JSONObject> byName = new HashMap<>();
        Map<String, SortedSet<String>> children = new HashMap<>();
        for (JSONObject line : rows(response.optJSONArray("items"))) {
            String name = text(line, "name");
            if (name.isEmpty()) continue;
            byName.put(name, line);
            String path = "";
            for (String part : name.split("/")) {
                String parent = path;
                path = parent.isEmpty() ? part : parent + "/" + part;
                children.computeIfAbsent(
                                parent,
                                k ->
                                        new TreeSet<>(
                                                String.CASE_INSENSITIVE_ORDER.thenComparing(
                                                        Comparator.naturalOrder())))
                        .add(path);
            }
        }
        List<Row> out = new ArrayList<>();
        walk("", 0, response.optString("prefix", "branch"), byName, children, out);
        return out;
    }

    /** Collapse only implicit one-child path segments. Every real line keeps a selectable row. */
    static List<Row> compactLineTree(JSONObject response, boolean searching) {
        List<Row> all = lineTree(response);
        if (searching) return all;
        List<Row> out = new ArrayList<>();
        int[] shownDepth = new int[all.size() + 1];
        for (int i = 0; i < all.size(); i++) {
            Row first = all.get(i), last = first;
            String label = first.label;
            while (last.data == null
                    && i + 1 < all.size()
                    && all.get(i + 1).depth == last.depth + 1) {
                Row child = all.get(i + 1);
                int stop = i + 2;
                while (stop < all.size() && all.get(stop).depth > child.depth) stop++;
                if (stop < all.size() && all.get(stop).depth == child.depth) break;
                last = child;
                i++;
                label += "/" + child.label;
            }
            int depth = first.depth == 0 ? 0 : shownDepth[first.depth - 1] + 1;
            for (int level = first.depth; level <= last.depth; level++) shownDepth[level] = depth;
            Row row = new Row(last.key, label, last.data, depth);
            row.children = last.children;
            out.add(row);
        }
        return out;
    }

    static int lineMemberCount(Row row, JSONObject response) {
        if (row.data != null && row.data.has("subtree")) return row.data.optInt("subtree");
        if (row.data != null && row.data.has("subtree_units"))
            return row.data.optInt("subtree_units");
        int total = 0;
        for (JSONObject line : rows(response.optJSONArray("items"))) {
            String key =
                    line.optString(
                            "tag",
                            response.optString("prefix", "branch") + ":" + line.optString("name"));
            if (key.equals(row.key) || key.startsWith(row.key + "/")) total += line.optInt("units");
        }
        return total;
    }

    private static void walk(
            String parent,
            int depth,
            String prefix,
            Map<String, JSONObject> byName,
            Map<String, SortedSet<String>> children,
            List<Row> out) {
        for (String name : children.getOrDefault(parent, Collections.emptySortedSet())) {
            JSONObject line = byName.get(name);
            String tag =
                    line == null ? prefix + ":" + name : line.optString("tag", prefix + ":" + name);
            Row row = new Row(tag, name.substring(name.lastIndexOf('/') + 1), line, depth);
            row.children = children.containsKey(name);
            out.add(row);
            walk(name, depth + 1, prefix, byName, children, out);
        }
    }

    static List<Row> topicTree(JSONArray array) {
        Map<String, JSONObject> byId = new LinkedHashMap<>();
        for (JSONObject topic : rows(array)) byId.put(topic.optString("uid"), topic);
        Map<String, String> parents = new HashMap<>();
        for (String uid : byId.keySet()) {
            for (JSONObject parent : rows(byId.get(uid).optJSONArray("parents"))) {
                String id = parent.optString("uid");
                if (byId.containsKey(id) && !uid.equals(id)) {
                    parents.put(uid, id);
                    break;
                }
            }
        }
        for (String uid : byId.keySet()) {
            Set<String> seen = new HashSet<>();
            for (String id = uid; id != null; id = parents.get(id)) {
                if (!seen.add(id)) {
                    parents.remove(uid);
                    break;
                }
            }
        }
        Map<String, List<String>> children = new HashMap<>();
        for (String uid : byId.keySet())
            children.computeIfAbsent(parents.getOrDefault(uid, ""), k -> new ArrayList<>())
                    .add(uid);
        List<Row> out = new ArrayList<>();
        Deque<Row> stack = new ArrayDeque<>();
        pushTopics("", 0, byId, children, stack);
        while (!stack.isEmpty()) {
            Row row = stack.pop();
            out.add(row);
            row.children = children.containsKey(row.key);
            pushTopics(row.key, row.depth + 1, byId, children, stack);
        }
        return out;
    }

    private static void pushTopics(
            String parent,
            int depth,
            Map<String, JSONObject> byId,
            Map<String, List<String>> children,
            Deque<Row> stack) {
        List<String> ids = children.getOrDefault(parent, Collections.emptyList());
        for (int i = ids.size() - 1; i >= 0; i--) {
            String id = ids.get(i);
            stack.push(new Row(id, byId.get(id).optString("title", id), byId.get(id), depth));
        }
    }

    static String date(JSONObject item, boolean end) {
        String start = text(item, "start_at"), finish = text(item, "end_at");
        if (start.isEmpty() && finish.isEmpty()) {
            start = text(item, "created_at");
            finish = text(item, "updated_at");
        }
        String day = end ? (finish.isEmpty() ? start : finish) : (start.isEmpty() ? finish : start);
        return day.substring(0, Math.min(day.length(), 10));
    }

    static boolean matches(JSONObject row, String needle) {
        if (needle.trim().isEmpty()) return true;
        String haystack =
                text(row, "uid")
                        + " "
                        + text(row, "title")
                        + " "
                        + text(row, "body")
                        + " "
                        + row.optString("tags");
        return haystack.toLowerCase(Locale.ROOT).contains(needle.trim().toLowerCase(Locale.ROOT));
    }
}
