/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.Activity;
import android.content.Context;
import android.content.Intent;

import com.masteryip.arkstudio.model.RoadmapProposal;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Collections;
import java.util.List;

/**
 * Scope a simple-mode map opened from another page starts in: a topic and/or research line,
 * plus units to locate. It rides on the {@link ShellActivity} intent and {@link SimpleMapPage}
 * takes it once. The map opens as a new shell above the caller, so Back closes that shell and
 * the caller shows again as it was.
 */
final class MapScopeRequest {
    private static final String EXTRA_TOPIC = "map_scope_topic";
    private static final String EXTRA_LINE = "map_scope_line";
    private static final String EXTRA_LOCATE = "map_scope_locate";
    private static final String EXTRA_RETURN = "map_scope_return";
    private static final String EXTRA_PROPOSAL = "map_scope_proposal";

    final String topic;
    final String line;
    final List<String> locate;
    final String proposal;

    private MapScopeRequest(String topic, String line, List<String> locate, String proposal) {
        this.topic = topic;
        this.line = line;
        this.locate = locate;
        this.proposal = safe(proposal);
    }

    static Intent intent(Context c, String topic, String line, List<String> locate) {
        // Deliberately without ShellActivity's CLEAR_TOP flags: they would finish the caller.
        return new Intent(c, ShellActivity.class)
                .putExtra(ShellActivity.EXTRA_TAB, ShellActivity.SIMPLE_TAB_MAP)
                .putExtra(EXTRA_TOPIC, safe(topic))
                .putExtra(EXTRA_LINE, safe(line))
                .putStringArrayListExtra(EXTRA_LOCATE, new ArrayList<>(locate == null ? Collections.emptyList() : locate))
                .putExtra(EXTRA_PROPOSAL, "")
                .putExtra(EXTRA_RETURN, true);
    }

    /** Opens the map in Roadmap mode with a pending scheduled roadmap proposal selected (T-0822). */
    static Intent intentProposal(Context c, String run) {
        return new Intent(c, ShellActivity.class)
                .putExtra(ShellActivity.EXTRA_TAB, ShellActivity.SIMPLE_TAB_MAP)
                .putExtra(EXTRA_TOPIC, "")
                .putExtra(EXTRA_LINE, "")
                .putExtra(EXTRA_PROPOSAL, safe(run))
                .putExtra(EXTRA_RETURN, true);
    }

    /** Home/Needs roadmap proposal cards jump to Map &gt; Roadmap instead of the normal detail page. */
    static boolean openRoadmapProposal(BaseActivity a, JSONObject source, String projectId, String projectName) {
        if (a == null || a.session == null) return false;
        String run = RoadmapProposal.runOf(source);
        if (run.isEmpty()) return false;
        String pid = safe(projectId).isEmpty() ? a.session.projectId : safe(projectId);
        String pname = safe(projectName).isEmpty() ? a.session.projectName : projectName.trim();
        Intent destination = UiModeStore.isSimpleMode(a, a.session)
                ? intentProposal(a, run)
                : GraphActivity.map(a).putExtra("roadmap_scope", "").putExtra("roadmap_proposal", run);
        a.openProjectDestination(pid, pname, destination);
        return true;
    }

    /** The pending request, removed from the intent so it applies once; {@code null} when there is none. */
    static MapScopeRequest take(Activity a) {
        Intent in = a == null ? null : a.getIntent();
        if (in == null || (!in.hasExtra(EXTRA_TOPIC) && !in.hasExtra(EXTRA_LINE) && !in.hasExtra(EXTRA_PROPOSAL))) return null;
        List<String> locate = in.getStringArrayListExtra(EXTRA_LOCATE);
        MapScopeRequest req = new MapScopeRequest(safe(in.getStringExtra(EXTRA_TOPIC)),
                safe(in.getStringExtra(EXTRA_LINE)), locate == null ? Collections.emptyList() : locate,
                safe(in.getStringExtra(EXTRA_PROPOSAL)));
        in.removeExtra(EXTRA_TOPIC);
        in.removeExtra(EXTRA_LINE);
        in.removeExtra(EXTRA_LOCATE);
        in.removeExtra(EXTRA_PROPOSAL);
        return req;
    }

    /** Back on a map opened through {@link #intent}: close it to reveal the caller. */
    static boolean returnToCaller(Activity a) {
        Intent in = a == null ? null : a.getIntent();
        if (in == null || !in.getBooleanExtra(EXTRA_RETURN, false) || a.isFinishing()) return false;
        a.finish();
        return true;
    }

    /** The intent a map layer takes on relaunch: it keeps closing to its caller on Back. */
    static Intent keepReturn(Intent current, Intent next) {
        if (current != null && next != null && current.getBooleanExtra(EXTRA_RETURN, false)) {
            next.putExtra(EXTRA_RETURN, true);
        }
        if (current != null && next != null && !next.hasExtra(EXTRA_PROPOSAL)) {
            next.putExtra(EXTRA_PROPOSAL, safe(current.getStringExtra(EXTRA_PROPOSAL)));
        }
        return next;
    }

    private static String safe(String s) {
        return s == null ? "" : s.trim();
    }
}