package com.masteryip.arkstudio;

import com.masteryip.arkstudio.api.ArkClient;

import java.util.ArrayList;
import java.util.LinkedHashSet;
import java.util.List;

/** Node menu actions use the same history and Markdown bundle endpoints as the web graph. */
final class GraphNodeActions {
    private GraphNodeActions() {}

    static void history(BaseActivity a, String uid) {
        new NodeHistory(a, uid);
    }

    static String bundlePath(List<String> uids, int depth, String project) {
        if (project == null || project.isEmpty() || uids == null || depth < 0 || depth > 1)
            return "";
        LinkedHashSet<String> selected = new LinkedHashSet<>();
        for (String uid : uids) {
            if (uid == null) return "";
            String trimmed = uid.trim();
            if (trimmed.isEmpty() || trimmed.contains(",") || trimmed.matches(".*\\s.*")) return "";
            selected.add(trimmed);
        }
        if (selected.isEmpty()) return "";
        return "/api/export?format=bundle&depth="
                + depth
                + "&units="
                + ArkClient.enc(String.join(",", selected))
                + "&project="
                + ArkClient.enc(project);
    }

    static void export(BaseActivity a, List<String> uids, int depth) {
        String path = bundlePath(uids, depth, a.session.projectId);
        if (path.isEmpty()) {
            a.toast(a.getString(R.string.graph_empty_selection));
            return;
        }
        a.call(
                () -> a.api.get(path + "&check=1"),
                summary ->
                        a.startActivity(
                                WorkspaceToolsActivity.intent(a, "#/export/bundle")
                                        .putStringArrayListExtra(
                                                "bundle_units",
                                                new ArrayList<>(new LinkedHashSet<>(uids)))
                                        .putExtra("bundle_depth", depth)
                                        .putExtra("bundle_project", a.session.projectId)));
    }
}
