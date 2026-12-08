/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.widget.Button;
import android.widget.LinearLayout;
import com.masteryip.arkstudio.ui.Labels;
import com.masteryip.arkstudio.ui.Ui;
import org.json.JSONObject;

/** References created by project splits, moves and imports stay in their own project. */
final class NodeProvenance {
    private NodeProvenance() {}

    static void display(BaseActivity a, LinearLayout content, JSONObject meta) {
        if (meta == null) return;
        LinearLayout section = Ui.column(a);
        row(a, section, meta.optJSONObject("moved_from"), R.string.ni_moved_from);
        row(a, section, meta.optJSONObject("moved_to"), R.string.ni_moved_to);
        row(a, section, meta.optJSONObject("imported_from"), R.string.ni_imported_from);
        for (JSONObject link : ResearchModel.rows(meta.optJSONArray("external_links")))
            row(a, section, link, "in".equals(link.optString("direction")) ? R.string.ni_link_in : R.string.ni_link_out);
        if (section.getChildCount() > 0) {
            content.addView(Ui.heading(a, a.getString(R.string.ni_other_projects)));
            content.addView(section);
        }
    }

    private static void row(BaseActivity a, LinearLayout section, JSONObject item, int label) {
        if (item == null) return;
        String project = ResearchModel.text(item,"project"), uid = ResearchModel.text(item,"uid");
        if (project.isEmpty() || !uid.matches("[A-Za-z][A-Za-z0-9]*-[0-9]+")) return;
        String name = ResearchModel.text(item,"project_name");
        String projectName = name.isEmpty() ? project : name;
        String relation = ResearchModel.text(item,"relation");
        if (relation.isEmpty()) relation = "relates_to";
        section.addView(Ui.small(a,a.getString(label,projectName,Labels.of(a,relation))));
        boolean externalLink = label == R.string.ni_link_in || label == R.string.ni_link_out;
        String title = externalLink ? ResearchModel.text(item,"title") : "";
        Button open = Ui.button(a, title.isEmpty() ? uid : uid + " · " + title, false, false);
        open.setOnClickListener(v -> a.openProjectDestination(project,projectName,NodeActivity.intent(a,uid)));
        section.addView(open);
    }
}
