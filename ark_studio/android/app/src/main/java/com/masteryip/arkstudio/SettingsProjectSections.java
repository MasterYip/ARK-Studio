/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.app.AlertDialog;
import android.text.Editable;
import android.text.InputType;
import android.text.TextWatcher;
import android.widget.CheckBox;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.TextView;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.HashSet;
import java.util.Iterator;
import java.util.List;
import java.util.Locale;
import java.util.Set;

/** Project scope sections: Lines & Markers, Data & Danger zone, Trash, Members, Setup/Resources. */
final class SettingsProjectSections {
    private static final String[] RESOURCE_KINDS = {
        "repository", "task_space", "compute", "environment", "storage", "command", "secret"
    };

    private final WorkspaceSettingsActivity a;

    SettingsProjectSections(WorkspaceSettingsActivity activity) {
        this.a = activity;
    }

    // ------------------------------------------------------------- Lines & Markers

    void renderLinesAndMarkers() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject branches = a.api.get("/api/project/branches");
                    JSONObject settings = null;
                    try {
                        settings = a.api.get("/api/project/settings");
                    } catch (Exception ignored) {
                    }
                    JSONObject out = new JSONObject();
                    out.put("branches", branches);
                    if (settings != null) out.put("settings", settings);
                    return out;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();
                    JSONObject branches = bundle.optJSONObject("branches");
                    if (branches != null) new LineSettings(a).render(branches);
                    JSONObject sr = bundle.optJSONObject("settings");
                    renderMarkersCard(sr == null ? null : sr.optJSONObject("settings"));
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    void renderMarkersCard(JSONObject settings) {
        boolean admin = !a.session.isReadOnly() && "admin".equals(a.session.projectAccess);
        JSONObject saved = settings == null ? null : settings.optJSONObject("markers");
        JSONArray groups = cloneMarkerGroups(saved);

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.prefs_markers),
                        a.getString(R.string.setp_markers_lead));
        LinearLayout body = Ui.column(a);
        card.addView(body);
        renderMarkersBody(body, groups, admin, saved == null);
    }

    private void renderMarkersBody(
            LinearLayout body, JSONArray groups, boolean admin, boolean isDefault) {
        body.removeAllViews();
        if (isDefault) {
            body.addView(Ui.small(a, a.getString(R.string.prefs_default_markers)));
        }
        for (int gIdx = 0; gIdx < groups.length(); gIdx++) {
            final int gi = gIdx;
            JSONObject group = groups.optJSONObject(gIdx);
            if (group == null) continue;
            String gId = group.optString("id");
            String gName = group.optString("name");
            if (gName.isEmpty()) gName = gId;
            boolean exclusive = group.optBoolean("exclusive", true);

            LinearLayout gBox = Ui.column(a);
            gBox.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
            gBox.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));

            LinearLayout gHead = Ui.row(a);
            gHead.addView(
                    Ui.label(a, gName + (exclusive ? " · 1/node" : ""), 14, Ui.text(a), true),
                    Ui.lp(0, Ui.WRAP, 1));
            if (admin) {
                SettingsUi.actionButton(
                        a,
                        gHead,
                        a.getString(R.string.setp_edit),
                        false,
                        false,
                        () -> editMarkerGroupDialog(groups, gi, () -> renderMarkersBody(body, groups, admin, false)));
                if (groups.length() > 1) {
                    SettingsUi.actionButton(
                            a,
                            gHead,
                            a.getString(R.string.setp_remove),
                            false,
                            true,
                            () -> {
                                groups.remove(gi);
                                renderMarkersBody(body, groups, admin, false);
                            });
                }
            }
            gBox.addView(gHead);

            JSONArray markers = group.optJSONArray("markers");
            if (markers == null) {
                markers = new JSONArray();
                putSafe(group, "markers", markers);
            }
            final JSONArray mArr = markers;
            for (int mIdx = 0; mIdx < mArr.length(); mIdx++) {
                final int mi = mIdx;
                JSONObject m = mArr.optJSONObject(mIdx);
                if (m == null) continue;
                String glyph = m.optString("glyph", "●");
                String color = m.optString("color", "#64748b");
                String label = m.optString("label");
                if (label.isEmpty()) label = m.optString("id");

                LinearLayout mRow = Ui.row(a);
                mRow.setPadding(0, Ui.dp(a, 5), 0, Ui.dp(a, 5));
                mRow.setMinimumHeight(Ui.dp(a, 40));
                mRow.addView(
                        SettingsUi.colorSwatch(a, color),
                        Ui.margins(a, Ui.dp(a, 16), Ui.dp(a, 16), 0, 0, 8, 0));
                mRow.addView(
                        Ui.label(a, glyph + "  " + label, 13, Ui.text(a), false),
                        Ui.lp(0, Ui.WRAP, 1));
                mRow.addView(Ui.small(a, color));
                if (admin) {
                    Ui.clickable(
                            mRow,
                            v ->
                                    editMarkerDialog(
                                            mArr,
                                            mi,
                                            () -> renderMarkersBody(body, groups, admin, false)));
                }
                gBox.addView(mRow);
            }

            if (admin && mArr.length() < 16) {
                SettingsUi.actionButton(
                        a,
                        gBox,
                        a.getString(R.string.setp_markers_add_marker),
                        false,
                        false,
                        () -> {
                            String mid = freeId(gId + "-" + (mArr.length() + 1), allMarkerIds(groups));
                            JSONObject created = new JSONObject();
                            putSafe(created, "id", mid);
                            putSafe(created, "glyph", "●");
                            putSafe(created, "color", "#64748b");
                            putSafe(created, "label", a.getString(R.string.setp_markers_new_marker));
                            mArr.put(created);
                            editMarkerDialog(
                                    mArr,
                                    mArr.length() - 1,
                                    () -> renderMarkersBody(body, groups, admin, false));
                        });
            }
            body.addView(gBox, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
        }

        if (admin) {
            LinearLayout actions = Ui.row(a);
            actions.setPadding(0, Ui.dp(a, 8), 0, 0);
            if (groups.length() < 12) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_markers_add_group),
                        false,
                        false,
                        () -> {
                            String gid = freeId("group", allGroupIds(groups));
                            String mid = freeId(gid + "-1", allMarkerIds(groups));
                            JSONObject m = new JSONObject();
                            putSafe(m, "id", mid);
                            putSafe(m, "glyph", "●");
                            putSafe(m, "color", "#64748b");
                            putSafe(m, "label", a.getString(R.string.setp_markers_new_marker));
                            JSONObject g = new JSONObject();
                            putSafe(g, "id", gid);
                            putSafe(g, "name", a.getString(R.string.setp_markers_new_group));
                            putSafe(g, "exclusive", true);
                            putSafe(g, "markers", new JSONArray().put(m));
                            groups.put(g);
                            renderMarkersBody(body, groups, admin, false);
                        });
            }
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.prefs_save),
                    true,
                    false,
                    () ->
                            a.call(
                                    () ->
                                            a.api.patch(
                                                    "/api/project/settings",
                                                    new JSONObject()
                                                            .put(
                                                                    "markers",
                                                                    new JSONObject()
                                                                            .put(
                                                                                    "groups",
                                                                                    groups))),
                                    ok -> {
                                        a.toast(a.getString(R.string.setp_saved));
                                        a.reload();
                                    }));
            body.addView(actions);

            SettingsUi.actionButton(
                    a,
                    body,
                    a.getString(R.string.setp_reset_defaults),
                    false,
                    true,
                    () ->
                            a.call(
                                    () ->
                                            a.api.patch(
                                                    "/api/project/settings",
                                                    new JSONObject()
                                                            .put("markers", JSONObject.NULL)),
                                    ok -> {
                                        a.toast(a.getString(R.string.setp_saved));
                                        a.reload();
                                    }));
        } else {
            SettingsUi.infoNote(a, body, a.getString(R.string.setp_markers_admin_only));
        }
    }

    private void editMarkerGroupDialog(JSONArray groups, int idx, Runnable refresh) {
        JSONObject group = groups.optJSONObject(idx);
        if (group == null) return;
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);
        form.addView(Ui.small(a, a.getString(R.string.setp_markers_group_name)));
        EditText nameIn = Ui.input(a, group.optString("id"), InputType.TYPE_CLASS_TEXT);
        nameIn.setText(group.optString("name"));
        form.addView(nameIn);
        CheckBox excl = new CheckBox(a);
        excl.setText(R.string.setp_markers_exclusive);
        excl.setTextColor(Ui.text(a));
        excl.setChecked(group.optBoolean("exclusive", true));
        form.addView(excl);
        new ArkDialogs.Platform(a)
                .setTitle(R.string.setp_markers_group_name)
                .setView(form)
                .setNegativeButton(R.string.cancel, null)
                .setPositiveButton(
                        android.R.string.ok,
                        (d, w) -> {
                            putSafe(group, "name", nameIn.getText().toString().trim());
                            putSafe(group, "exclusive", excl.isChecked());
                            refresh.run();
                        })
                .show();
    }

    private void editMarkerDialog(JSONArray markers, int idx, Runnable refresh) {
        JSONObject m = markers.optJSONObject(idx);
        if (m == null) return;
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);
        form.addView(Ui.small(a, a.getString(R.string.setp_markers_glyph)));
        EditText glyphIn = Ui.input(a, "★", InputType.TYPE_CLASS_TEXT);
        glyphIn.setText(m.optString("glyph"));
        form.addView(glyphIn);
        form.addView(Ui.small(a, a.getString(R.string.setp_markers_color)));
        EditText colorIn = Ui.input(a, "#f59e0b", InputType.TYPE_CLASS_TEXT);
        colorIn.setText(m.optString("color"));
        form.addView(colorIn);
        form.addView(Ui.small(a, a.getString(R.string.setp_markers_label)));
        EditText labelIn = Ui.input(a, m.optString("id"), InputType.TYPE_CLASS_TEXT);
        labelIn.setText(m.optString("label"));
        form.addView(labelIn);

        AlertDialog.Builder b =
                new ArkDialogs.Platform(a)
                        .setTitle(m.optString("id"))
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(
                                android.R.string.ok,
                                (d, w) -> {
                                    String g = glyphIn.getText().toString().trim();
                                    String c = colorIn.getText().toString().trim().toLowerCase(Locale.ROOT);
                                    if (!c.startsWith("#")) c = "#" + c;
                                    if (!g.isEmpty() && g.length() <= 3) putSafe(m, "glyph", g);
                                    if (c.matches("^#[0-9a-f]{6}$")) putSafe(m, "color", c);
                                    putSafe(m, "label", labelIn.getText().toString().trim());
                                    refresh.run();
                                });
        if (markers.length() > 1) {
            b.setNeutralButton(
                    R.string.setp_remove,
                    (d, w) -> {
                        markers.remove(idx);
                        refresh.run();
                    });
        }
        b.show();
    }

    private static JSONArray cloneMarkerGroups(JSONObject saved) {
        if (saved != null
                && saved.optJSONArray("groups") != null
                && saved.optJSONArray("groups").length() > 0) {
            try {
                return new JSONArray(saved.optJSONArray("groups").toString());
            } catch (JSONException ignored) {
            }
        }
        JSONArray defaults = new JSONArray();
        defaults.put(
                makeGroup(
                        "star",
                        true,
                        new String[][] {
                            {"star-yellow", "★", "#f59e0b"},
                            {"star-red", "★", "#ef4444"},
                            {"star-blue", "★", "#3b82f6"},
                            {"star-green", "★", "#22c55e"}
                        }));
        defaults.put(
                makeGroup(
                        "flag",
                        true,
                        new String[][] {
                            {"flag-red", "⚑", "#ef4444"},
                            {"flag-orange", "⚑", "#f97316"},
                            {"flag-blue", "⚑", "#3b82f6"},
                            {"flag-green", "⚑", "#22c55e"}
                        }));
        defaults.put(
                makeGroup(
                        "priority",
                        true,
                        new String[][] {
                            {"priority-1", "①", "#ef4444"},
                            {"priority-2", "②", "#f97316"},
                            {"priority-3", "③", "#3b82f6"}
                        }));
        defaults.put(
                makeGroup(
                        "progress",
                        true,
                        new String[][] {
                            {"progress-0", "○", "#64748b"},
                            {"progress-25", "◔", "#0ea5e9"},
                            {"progress-50", "◑", "#0ea5e9"},
                            {"progress-75", "◕", "#0ea5e9"},
                            {"progress-100", "●", "#22c55e"}
                        }));
        defaults.put(
                makeGroup(
                        "symbol",
                        false,
                        new String[][] {
                            {"check-green", "✓", "#22c55e"},
                            {"question", "?", "#38bdf8"},
                            {"priority", "!", "#fb923c"}
                        }));
        return defaults;
    }

    private static JSONObject makeGroup(String id, boolean exclusive, String[][] items) {
        JSONObject g = new JSONObject();
        JSONArray arr = new JSONArray();
        for (String[] item : items) {
            JSONObject m = new JSONObject();
            putSafe(m, "id", item[0]);
            putSafe(m, "glyph", item[1]);
            putSafe(m, "color", item[2]);
            putSafe(m, "label", "");
            arr.put(m);
        }
        putSafe(g, "id", id);
        putSafe(g, "name", "");
        putSafe(g, "exclusive", exclusive);
        putSafe(g, "markers", arr);
        return g;
    }

    private static Set<String> allGroupIds(JSONArray groups) {
        Set<String> ids = new HashSet<>();
        for (int i = 0; i < groups.length(); i++) {
            JSONObject g = groups.optJSONObject(i);
            if (g != null) ids.add(g.optString("id"));
        }
        return ids;
    }

    private static Set<String> allMarkerIds(JSONArray groups) {
        Set<String> ids = new HashSet<>();
        for (int i = 0; i < groups.length(); i++) {
            JSONObject g = groups.optJSONObject(i);
            JSONArray ms = g == null ? null : g.optJSONArray("markers");
            for (int j = 0; ms != null && j < ms.length(); j++) {
                JSONObject m = ms.optJSONObject(j);
                if (m != null) ids.add(m.optString("id"));
            }
        }
        return ids;
    }

    private static String freeId(String base, Set<String> used) {
        String stem = base.toLowerCase(Locale.ROOT).replaceAll("[^a-z0-9-]+", "-");
        if (!used.contains(stem)) return stem;
        for (int n = 2; ; n++) {
            String candidate = stem + "-" + n;
            if (!used.contains(candidate)) return candidate;
        }
    }

    // ------------------------------------------------------------- Data, Session Uploads, Blackbox, Danger Zone

    void renderData() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    try {
                        bundle.put("settings", a.api.get("/api/project/settings"));
                    } catch (Exception ignored) {
                    }
                    try {
                        bundle.put("bootstrap", a.api.get("/api/bootstrap"));
                    } catch (Exception ignored) {
                    }
                    try {
                        bundle.put("blackbox", a.api.get("/api/blackbox"));
                    } catch (ApiException e) {
                        bundle.put("bb_mobile_scope", SettingsUi.isMobileScopeError(e));
                        bundle.put("bb_error", e.getMessage());
                    } catch (Exception e) {
                        bundle.put("bb_error", e.getMessage());
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    // 1. Export & Project info
                    LinearLayout exportCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.setp_data_export_title),
                                    a.getString(R.string.setp_data_export_lead));
                    SettingsUi.factRow(a, exportCard, a.getString(R.string.prefs_project), a.session.projectName);
                    SettingsUi.factRow(a, exportCard, "ID", a.session.projectId);
                    LinearLayout expActions = Ui.row(a);
                    SettingsUi.actionButton(
                            a,
                            expActions,
                            a.getString(R.string.menu_export),
                            true,
                            false,
                            () -> a.startActivity(WorkspaceToolsActivity.intent(a, "#/export")));
                    SettingsUi.actionButton(
                            a,
                            expActions,
                            a.getString(R.string.setp_data_project_info),
                            false,
                            false,
                            () -> a.openSetting("project"));
                    exportCard.addView(expActions);
                    SettingsUi.selectRow(
                            a,
                            exportCard,
                            a.getString(R.string.prefs_trash),
                            a.getString(R.string.web_trash_hint),
                            true,
                            () -> a.show("trash"));

                    // 2. Session uploads consent
                    JSONObject settingsResp = bundle.optJSONObject("settings");
                    JSONObject settings =
                            settingsResp == null ? null : settingsResp.optJSONObject("settings");
                    JSONObject sessions =
                            settings == null ? null : settings.optJSONObject("sessions");
                    boolean accept = sessions != null && sessions.optBoolean("accept_uploads");
                    boolean admin =
                            !a.session.isReadOnly() && "admin".equals(a.session.projectAccess);
                    LinearLayout uploadCard =
                            SettingsUi.sectionCard(a, a.getString(R.string.prefs_uploads), null);
                    SettingsUi.checkRow(
                            a,
                            uploadCard,
                            a.getString(R.string.prefs_uploads),
                            null,
                            accept,
                            admin,
                            next ->
                                    a.call(
                                            () ->
                                                    a.api.patch(
                                                            "/api/project/settings",
                                                            new JSONObject()
                                                                    .put(
                                                                            "sessions",
                                                                            new JSONObject()
                                                                                    .put(
                                                                                            "accept_uploads",
                                                                                            next))),
                                            ok -> {
                                                a.toast(a.getString(R.string.setp_saved));
                                                a.reload();
                                            }));

                    // 3. Blackbox snapshots
                    LinearLayout bbCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.setp_data_blackbox_title),
                                    a.getString(R.string.setp_data_blackbox_lead));
                    JSONObject bb = bundle.optJSONObject("blackbox");
                    if (bb == null) {
                        if (bundle.optBoolean("bb_mobile_scope")) {
                            SettingsUi.desktopScopeNote(
                                    a, bbCard, a.getString(R.string.setp_data_blackbox_mobile_note));
                        } else {
                            SettingsUi.infoNote(
                                    a,
                                    bbCard,
                                    bundle.optString(
                                            "bb_error", a.getString(R.string.prefs_restricted)));
                        }
                    } else {
                        List<JSONObject> snaps =
                                SessionThread.objects(bb.optJSONArray("snapshots"));
                        if (snaps.isEmpty()) {
                            bbCard.addView(Ui.small(a, a.getString(R.string.session_empty)));
                        }
                        for (JSONObject snap : snaps) {
                            String reason = snap.optString("reason", "snapshot");
                            String meta =
                                    snap.optString("created_at")
                                            + " · "
                                            + snap.optInt("unit_count")
                                            + " units · "
                                            + SettingsUi.formatBytes(snap.optLong("snapshot_size"));
                            SettingsUi.selectRow(
                                    a,
                                    bbCard,
                                    reason,
                                    meta,
                                    admin,
                                    () ->
                                            a.dialogs.confirm(
                                                    R.string.setp_data_blackbox_restore,
                                                    reason + " · " + snap.optString("created_at"),
                                                    () ->
                                                            a.call(
                                                                    () ->
                                                                            a.api.post(
                                                                                    "/api/blackbox/"
                                                                                            + ArkClient
                                                                                                    .enc(
                                                                                                            snap.optString(
                                                                                                                    "id"))
                                                                                            + "/restore",
                                                                                    new JSONObject()),
                                                                    ok -> a.reload())));
                        }
                        if (!a.session.isReadOnly()) {
                            SettingsUi.actionButton(
                                    a,
                                    bbCard,
                                    a.getString(R.string.setp_data_blackbox_create),
                                    false,
                                    false,
                                    () ->
                                            a.call(
                                                    () ->
                                                            a.api.post(
                                                                    "/api/blackbox",
                                                                    new JSONObject()
                                                                            .put(
                                                                                    "reason",
                                                                                    "manual")),
                                                    ok -> a.reload()));
                        }
                    }

                    // 4. Archive & Delete Danger Zone
                    if (admin && !"ark-demo".equals(a.session.projectId)) {
                        JSONObject boot = bundle.optJSONObject("bootstrap");
                        JSONObject summary = boot == null ? null : boot.optJSONObject("summary");
                        boolean archived = summary != null && summary.optBoolean("archived");
                        LinearLayout dangerCard =
                                SettingsUi.sectionCard(
                                        a,
                                        a.getString(R.string.setp_data_danger_zone),
                                        null,
                                        a.getString(R.string.setp_data_danger_zone),
                                        Ui.danger(a),
                                        Ui.dangerSoft(a));
                        LinearLayout dActions = Ui.row(a);
                        int archLabel =
                                archived ? R.string.prefs_unarchive : R.string.prefs_archive;
                        SettingsUi.actionButton(
                                a,
                                dActions,
                                a.getString(archLabel),
                                false,
                                false,
                                () -> a.show("archiveProject"));
                        SettingsUi.actionButton(
                                a,
                                dActions,
                                a.getString(R.string.prefs_delete_project),
                                false,
                                true,
                                () -> a.show("deleteProject"));
                        dangerCard.addView(dActions);
                    }
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Searchable Trash

    void renderTrash(JSONArray units) {
        List<JSONObject> all = SessionThread.objects(units);
        if (all.isEmpty()) {
            a.note(a.getString(R.string.session_empty));
            return;
        }
        LinearLayout headerCard =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.web_trash_title),
                        a.getString(R.string.setp_trash_count, all.size()));
        EditText filter =
                Ui.input(
                        a, a.getString(R.string.setp_trash_search_hint), InputType.TYPE_CLASS_TEXT);
        filter.setSingleLine(true);
        headerCard.addView(filter);

        LinearLayout listHost = Ui.column(a);
        a.content.addView(listHost);

        Runnable paintList =
                () -> {
                    listHost.removeAllViews();
                    String q = filter.getText().toString().trim().toLowerCase(Locale.ROOT);
                    int shown = 0;
                    for (JSONObject unit : all) {
                        String uid = unit.optString("uid");
                        String title = unit.optString("title");
                        String type = unit.optString("type");
                        String name = uid + " · " + title;
                        if (!q.isEmpty()
                                && !name.toLowerCase(Locale.ROOT).contains(q)
                                && !type.toLowerCase(Locale.ROOT).contains(q)) continue;
                        shown++;
                        String detail =
                                (type.isEmpty() ? "" : type + " · ") + unit.optString("deleted_at");
                        LinearLayout card = Ui.card(a);
                        card.addView(Ui.label(a, name, 14, Ui.text(a), true));
                        card.addView(Ui.small(a, detail));
                        if (!a.session.isReadOnly()) {
                            LinearLayout actions = Ui.row(a);
                            actions.setPadding(0, Ui.dp(a, 6), 0, 0);
                            SettingsUi.actionButton(
                                    a,
                                    actions,
                                    a.getString(R.string.prefs_restore),
                                    false,
                                    false,
                                    () ->
                                            a.call(
                                                    () ->
                                                            a.api.post(
                                                                    "/api/units/"
                                                                            + ArkClient.enc(uid)
                                                                            + "/restore",
                                                                    new JSONObject()),
                                                    ok -> a.reload()));
                            SettingsUi.actionButton(
                                    a,
                                    actions,
                                    a.getString(R.string.prefs_purge),
                                    false,
                                    true,
                                    () ->
                                            a.dialogs.confirm(
                                                    R.string.prefs_purge,
                                                    name,
                                                    () ->
                                                            a.call(
                                                                    () ->
                                                                            a.api.delete(
                                                                                    "/api/trash/"
                                                                                            + ArkClient
                                                                                                    .enc(
                                                                                                            uid)),
                                                                    ok -> a.reload())));
                            card.addView(actions);
                        }
                        listHost.addView(card);
                    }
                    if (shown == 0) {
                        listHost.addView(Ui.small(a, a.getString(R.string.prefs_no_match)));
                    }
                };
        filter.addTextChangedListener(
                new TextWatcher() {
                    @Override
                    public void beforeTextChanged(CharSequence s, int start, int count, int after) {}

                    @Override
                    public void onTextChanged(CharSequence s, int start, int before, int count) {}

                    @Override
                    public void afterTextChanged(Editable s) {
                        paintList.run();
                    }
                });
        paintList.run();

        if (!a.session.isReadOnly()) {
            a.button(
                    R.string.prefs_empty_trash,
                    () ->
                            a.dialogs.confirm(
                                    R.string.prefs_empty_trash,
                                    a.getString(R.string.prefs_permanent, all.size()),
                                    () ->
                                            a.call(
                                                    () -> a.api.delete("/api/trash"),
                                                    ok -> a.reload())));
        }
    }

    // ------------------------------------------------------------- Members & Invites

    void renderMembers() {
        int current = a.generation;
        Async.run(
                a,
                () -> {
                    JSONObject bundle = new JSONObject();
                    bundle.put("assignees", a.api.get("/api/project/assignees"));
                    if (!a.session.projectId.isEmpty()) {
                        try {
                            bundle.put(
                                    "invites",
                                    a.api.get(
                                            "/api/org/projects/"
                                                    + ArkClient.enc(a.session.projectId)
                                                    + "/invites"));
                        } catch (ApiException e) {
                            bundle.put("invites_mobile_scope", SettingsUi.isMobileScopeError(e));
                            bundle.put("invites_error", e.getMessage());
                        } catch (Exception e) {
                            bundle.put("invites_error", e.getMessage());
                        }
                    }
                    return bundle;
                },
                bundle -> {
                    if (current != a.generation) return;
                    a.content.removeAllViews();
                    a.settingsHeading(a.tab);
                    a.doneRefreshing();

                    JSONObject assignees = bundle.optJSONObject("assignees");
                    List<JSONObject> users =
                            SessionThread.objects(
                                    assignees == null ? null : assignees.optJSONArray("users"));
                    LinearLayout membersCard =
                            SettingsUi.sectionCard(
                                    a,
                                    a.getString(R.string.prefs_members),
                                    null,
                                    String.valueOf(users.size()),
                                    Ui.accent(a),
                                    Ui.accentSoft(a));
                    if (users.isEmpty()) {
                        membersCard.addView(Ui.small(a, a.getString(R.string.session_empty)));
                    }
                    for (JSONObject user : users) {
                        LinearLayout row = Ui.row(a);
                        row.setPadding(0, Ui.dp(a, 6), 0, Ui.dp(a, 6));
                        String username = user.optString("username");
                        UserAvatar av = new UserAvatar(a, username, 32);
                        av.bind(username, user);
                        row.addView(av, Ui.margins(a, Ui.dp(a, 32), Ui.dp(a, 32), 0, 0, 10, 0));
                        LinearLayout copy = Ui.column(a);
                        copy.addView(
                                Ui.label(
                                        a,
                                        user.optString("display_name", username),
                                        14,
                                        Ui.text(a),
                                        true));
                        String sub = "@" + username;
                        String perm = user.optString("permission", user.optString("role", ""));
                        if (!perm.isEmpty()) sub += " · " + perm;
                        copy.addView(Ui.small(a, sub));
                        row.addView(copy, Ui.lp(0, Ui.WRAP, 1));
                        membersCard.addView(row);
                    }

                    LinearLayout invCard =
                            SettingsUi.sectionCard(
                                    a, a.getString(R.string.setp_members_invites_title), null);
                    JSONObject invites = bundle.optJSONObject("invites");
                    if (invites == null) {
                        if (bundle.optBoolean("invites_mobile_scope")) {
                            SettingsUi.desktopScopeNote(
                                    a,
                                    invCard,
                                    a.getString(R.string.setp_members_invites_mobile_note));
                        } else {
                            SettingsUi.infoNote(
                                    a,
                                    invCard,
                                    bundle.optString(
                                            "invites_error",
                                            a.getString(R.string.setp_members_invites_mobile_note)));
                        }
                    } else {
                        List<JSONObject> invList =
                                SessionThread.objects(invites.optJSONArray("invites"));
                        if (invList.isEmpty()) {
                            invCard.addView(Ui.small(a, a.getString(R.string.session_empty)));
                        }
                        for (JSONObject inv : invList) {
                            SettingsUi.factRow(
                                    a,
                                    invCard,
                                    inv.optString("permission", "write"),
                                    inv.optString("state", inv.optString("expires_at")));
                        }
                    }
                },
                err -> {
                    if (current == a.generation) a.showError(err);
                });
    }

    // ------------------------------------------------------------- Setup & Resources

    void renderResources() {
        a.load(
                "/api/skills/setup/state",
                state -> {
                    a.button(
                            R.string.setp_res_open_graph,
                            () ->
                                    a.startActivity(
                                            WorkspaceToolsActivity.intent(
                                                    a, "#/execute/resources")));
                    renderProjectSetupLayer(state);
                    renderMineSetupLayer(state);
                    renderSetupDevices(state);
                    renderSetupOthers(state);
                });
    }

    private void renderProjectSetupLayer(JSONObject state) {
        JSONObject layers = state.optJSONObject("layers");
        JSONObject info = layers == null ? null : layers.optJSONObject("project");
        String layerState = info == null ? "unset" : info.optString("state", "unset");
        boolean canConfirm =
                !a.session.isReadOnly() && info != null && info.optBoolean("can_confirm");
        boolean canEditMine =
                !a.session.isReadOnly()
                        && layers != null
                        && layers.optJSONObject("user") != null
                        && layers.optJSONObject("user").optBoolean("can_edit");

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_res_project_layer),
                        null,
                        layerState,
                        "confirmed".equals(layerState) || "verified".equals(layerState)
                                ? Ui.ok(a)
                                : Ui.warn(a),
                        "confirmed".equals(layerState) || "verified".equals(layerState)
                                ? Ui.okSoft(a)
                                : Ui.warnSoft(a));

        JSONObject projLayer = state.optJSONObject("project_layer");
        JSONObject profile = projLayer == null ? null : projLayer.optJSONObject("profile");
        String objectiveVal = profile == null ? "" : profile.optString("objective");

        EditText objField = a.field(card, R.string.setp_res_objective, objectiveVal, 4000);
        objField.setEnabled(canConfirm);

        if (canConfirm) {
            LinearLayout actions = Ui.row(a);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_res_save_objective),
                    false,
                    false,
                    () ->
                            a.call(
                                    () ->
                                            a.api.post(
                                                    "/api/skills/setup/draft",
                                                    new JSONObject()
                                                            .put("layer", "project")
                                                            .put("merge", true)
                                                            .put(
                                                                    "profile",
                                                                    new JSONObject()
                                                                            .put(
                                                                                    "objective",
                                                                                    objField.getText()
                                                                                            .toString()
                                                                                            .trim()))),
                                    ok -> {
                                        a.toast(a.getString(R.string.setp_saved));
                                        a.reload();
                                    }));
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_res_add_resource),
                    false,
                    false,
                    () -> resourceFormDialog(state, "project", null));
            card.addView(actions);

            LinearLayout confirmRow = Ui.row(a);
            if ("draft".equals(layerState) || "stale".equals(layerState)) {
                SettingsUi.actionButton(
                        a,
                        confirmRow,
                        a.getString(R.string.setp_res_propose),
                        false,
                        false,
                        () ->
                                a.call(
                                        () ->
                                                a.api.post(
                                                        "/api/skills/setup/propose",
                                                        new JSONObject().put("layer", "project")),
                                        ok -> a.reload()));
            }
            String digest = info.optString("digest");
            if (("proposed".equals(layerState)
                            || "draft".equals(layerState)
                            || "stale".equals(layerState))
                    && !digest.isEmpty()) {
                SettingsUi.actionButton(
                        a,
                        confirmRow,
                        a.getString(R.string.setp_res_confirm),
                        true,
                        false,
                        () ->
                                a.call(
                                        () ->
                                                a.api.post(
                                                        "/api/skills/setup/confirm",
                                                        new JSONObject()
                                                                .put(
                                                                        "layers",
                                                                        new JSONArray()
                                                                                .put(
                                                                                        new JSONObject()
                                                                                                .put(
                                                                                                        "layer",
                                                                                                        "project")
                                                                                                .put(
                                                                                                        "digest",
                                                                                                        digest)))),
                                        ok -> a.reload()));
            }
            if (confirmRow.getChildCount() > 0) card.addView(confirmRow);
        }

        // Policies
        JSONObject policies = state.optJSONObject("policies");
        JSONObject effective = policies == null ? null : policies.optJSONObject("effective");
        if (effective != null && effective.length() > 0) {
            card.addView(Ui.heading(a, a.getString(R.string.setp_res_policies)));
            for (Iterator<String> it = effective.keys(); it.hasNext(); ) {
                String k = it.next();
                SettingsUi.factRow(a, card, k.replace('_', ' '), effective.optString(k));
            }
        }

        // Project resources
        List<JSONObject> resources =
                SessionThread.objects(profile == null ? null : profile.optJSONArray("resources"));
        for (JSONObject r : resources) {
            String key = "project/" + r.optString("id");
            renderResourceItem(card, state, r, key, "project", canConfirm, canEditMine);
        }
    }

    private void renderMineSetupLayer(JSONObject state) {
        JSONObject layers = state.optJSONObject("layers");
        JSONObject info = layers == null ? null : layers.optJSONObject("user");
        if (info == null) return;
        String layerState = info.optString("state", "unset");
        boolean canEdit = !a.session.isReadOnly() && info.optBoolean("can_edit");
        String owner = info.optString("owner");

        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_res_mine_layer),
                        null,
                        layerState,
                        "confirmed".equals(layerState) || "verified".equals(layerState)
                                ? Ui.ok(a)
                                : Ui.warn(a),
                        "confirmed".equals(layerState) || "verified".equals(layerState)
                                ? Ui.okSoft(a)
                                : Ui.warnSoft(a));

        JSONObject host = state.optJSONObject("host");
        if (host != null && !host.optString("label").isEmpty()) {
            SettingsUi.factRow(a, card, a.getString(R.string.setp_res_host_label), host.optString("label"));
        }

        JSONObject mine = state.optJSONObject("mine");
        JSONObject profile = mine == null ? null : mine.optJSONObject("profile");
        List<JSONObject> resources =
                SessionThread.objects(profile == null ? null : profile.optJSONArray("resources"));

        if (canEdit) {
            LinearLayout actions = Ui.row(a);
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_res_add_resource),
                    true,
                    false,
                    () -> resourceFormDialog(state, "user", null));
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_res_verify),
                    false,
                    false,
                    () ->
                            a.call(
                                    () -> a.api.post("/api/skills/setup/verify", new JSONObject()),
                                    ok -> {
                                        a.toast(a.getString(R.string.setp_status_ok));
                                        a.reload();
                                    }));
            if (("draft".equals(layerState) || "stale".equals(layerState)) && !resources.isEmpty()) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_res_propose),
                        false,
                        false,
                        () ->
                                a.call(
                                        () ->
                                                a.api.post(
                                                        "/api/skills/setup/propose",
                                                        new JSONObject().put("layer", "user")),
                                        ok -> a.reload()));
            }
            card.addView(actions);
            String digest = info.optString("digest");
            if ("proposed".equals(layerState) && !digest.isEmpty()) {
                SettingsUi.actionButton(
                        a,
                        card,
                        a.getString(R.string.setp_res_confirm),
                        true,
                        false,
                        () ->
                                a.call(
                                        () ->
                                                a.api.post(
                                                        "/api/skills/setup/confirm",
                                                        new JSONObject()
                                                                .put(
                                                                        "layers",
                                                                        new JSONArray()
                                                                                .put(
                                                                                        new JSONObject()
                                                                                                .put(
                                                                                                        "layer",
                                                                                                        "user")
                                                                                                .put(
                                                                                                        "digest",
                                                                                                        digest)))),
                                        ok -> a.reload()));
            }
        }

        if (resources.isEmpty()) {
            card.addView(Ui.small(a, a.getString(R.string.session_empty)));
        }
        for (JSONObject r : resources) {
            String key = "u:" + owner + "/" + r.optString("id");
            renderResourceItem(card, state, r, key, "user", canEdit, canEdit);
        }
    }

    private void renderResourceItem(
            LinearLayout parent,
            JSONObject state,
            JSONObject r,
            String key,
            String layer,
            boolean canEditResource,
            boolean canSetLocation) {
        LinearLayout box = Ui.column(a);
        box.setBackground(Ui.rounded(Ui.codeBg(a), Ui.border(a), a, 8));
        box.setPadding(Ui.dp(a, 10), Ui.dp(a, 8), Ui.dp(a, 10), Ui.dp(a, 8));
        String name = r.optString("name", r.optString("id"));
        String kind = r.optString("kind");
        box.addView(Ui.label(a, name + " · " + kind, 14, Ui.text(a), true));
        if (!r.optString("purpose").isEmpty()) {
            box.addView(Ui.small(a, r.optString("purpose")));
        }
        // Find enriched locations from accessible / known_but_inaccessible
        JSONObject enriched = findResourceByKey(state, key);
        JSONArray locs = enriched == null ? null : enriched.optJSONArray("locations");
        if (locs != null && locs.length() > 0) {
            for (JSONObject loc : SessionThread.objects(locs)) {
                box.addView(
                        Ui.small(
                                a,
                                loc.optString("host_label", loc.optString("host_id"))
                                        + ": "
                                        + loc.optString("path_or_ref")));
            }
        } else if (!"command".equals(kind) && !"secret".equals(kind) && !"environment".equals(kind)) {
            box.addView(Ui.small(a, a.getString(R.string.setp_res_no_location)));
        }
        LinearLayout actions = Ui.row(a);
        if (canSetLocation
                && !"command".equals(kind)
                && !"secret".equals(kind)
                && !"environment".equals(kind)) {
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_res_add_location),
                    false,
                    false,
                    () -> locationFormDialog(state, key, name, null, null));
        }
        if (canEditResource) {
            SettingsUi.actionButton(
                    a,
                    actions,
                    a.getString(R.string.setp_edit),
                    false,
                    false,
                    () -> resourceFormDialog(state, layer, r));
            if ("user".equals(layer)) {
                SettingsUi.actionButton(
                        a,
                        actions,
                        a.getString(R.string.setp_remove),
                        false,
                        true,
                        () ->
                                a.dialogs.confirm(
                                        R.string.setp_remove,
                                        name,
                                        () ->
                                                a.call(
                                                        () ->
                                                                a.api.post(
                                                                        "/api/skills/setup/remove",
                                                                        new JSONObject()
                                                                                .put(
                                                                                        "id",
                                                                                        r.optString(
                                                                                                "id"))),
                                                        ok -> a.reload())));
            }
        }
        if (actions.getChildCount() > 0) box.addView(actions);
        parent.addView(box, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 4, 0, 4));
    }

    private void renderSetupDevices(JSONObject state) {
        List<JSONObject> devices = SessionThread.objects(state.optJSONArray("devices"));
        if (devices.isEmpty()) return;
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_res_devices),
                        null,
                        String.valueOf(devices.size()),
                        Ui.accent(a),
                        Ui.accentSoft(a));
        for (JSONObject dev : devices) {
            String label = dev.optString("label", dev.optString("id"));
            String id = dev.optString("id");
            SettingsUi.factRow(a, card, label, id);
        }
    }

    private void renderSetupOthers(JSONObject state) {
        JSONObject viewer = state.optJSONObject("viewer");
        String me = viewer == null ? "" : viewer.optString("user");
        List<JSONObject> others = new ArrayList<>();
        for (JSONObject r : SessionThread.objects(state.optJSONArray("resources"))) {
            if ("user".equals(r.optString("layer")) && !me.equals(r.optString("owner"))) {
                others.add(r);
            }
        }
        if (others.isEmpty()) return;
        LinearLayout card =
                SettingsUi.sectionCard(
                        a,
                        a.getString(R.string.setp_res_others),
                        null,
                        String.valueOf(others.size()),
                        Ui.muted(a),
                        Ui.codeBg(a));
        for (JSONObject r : others) {
            SettingsUi.factRow(
                    a,
                    card,
                    r.optString("name", r.optString("id")) + " (" + r.optString("kind") + ")",
                    r.optString("owner"));
        }
    }

    private void resourceFormDialog(JSONObject state, String layer, JSONObject existing) {
        boolean editing = existing != null;
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);

        final String[] kindHolder = {editing ? existing.optString("kind", "repository") : "repository"};
        TextView kindText = Ui.label(a, a.getString(R.string.setp_res_kind) + ": " + kindHolder[0], 14, Ui.text(a), true);
        if (!editing) {
            Ui.clickable(
                    kindText,
                    v ->
                            ActionSheet.choose(
                                    a,
                                    R.string.setp_res_kind,
                                    RESOURCE_KINDS,
                                    java.util.Arrays.asList(RESOURCE_KINDS).indexOf(kindHolder[0]),
                                    i -> {
                                        kindHolder[0] = RESOURCE_KINDS[i];
                                        kindText.setText(
                                                a.getString(R.string.setp_res_kind)
                                                        + ": "
                                                        + kindHolder[0]);
                                    }));
        }
        form.addView(kindText);

        form.addView(Ui.small(a, a.getString(R.string.setp_res_id)));
        EditText idIn = Ui.input(a, "main-repo", InputType.TYPE_CLASS_TEXT);
        idIn.setText(editing ? existing.optString("id") : "");
        idIn.setEnabled(!editing);
        form.addView(idIn);

        form.addView(Ui.small(a, a.getString(R.string.prefs_name)));
        EditText nameIn = Ui.input(a, a.getString(R.string.prefs_name), InputType.TYPE_CLASS_TEXT);
        nameIn.setText(editing ? existing.optString("name") : "");
        form.addView(nameIn);

        form.addView(Ui.small(a, a.getString(R.string.setp_res_purpose)));
        EditText purposeIn = Ui.multiline(a, a.getString(R.string.setp_res_purpose));
        purposeIn.setText(editing ? existing.optString("purpose") : "");
        form.addView(purposeIn);

        form.addView(Ui.small(a, a.getString(R.string.setp_res_path)));
        EditText pathIn = Ui.input(a, "/path/to/resource", InputType.TYPE_CLASS_TEXT);
        form.addView(pathIn);

        AlertDialog dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(
                                editing
                                        ? R.string.setp_edit
                                        : R.string.setp_res_add_resource)
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.prefs_save, null)
                        .create();
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE)
                .setOnClickListener(
                        v -> {
                            String id = idIn.getText().toString().trim().toLowerCase(Locale.ROOT);
                            if (id.isEmpty()) {
                                idIn.setError(a.getString(R.string.setp_res_id));
                                return;
                            }
                            dialog.dismiss();
                            a.call(
                                    () -> {
                                        JSONObject res =
                                                new JSONObject()
                                                        .put("id", id)
                                                        .put("kind", kindHolder[0])
                                                        .put("name", nameIn.getText().toString().trim())
                                                        .put(
                                                                "purpose",
                                                                purposeIn.getText()
                                                                        .toString()
                                                                        .trim());
                                        String p = pathIn.getText().toString().trim();
                                        if (!p.isEmpty()) res.put("path_or_ref", p);
                                        return a.api.post(
                                                "/api/skills/setup/resource",
                                                new JSONObject()
                                                        .put("layer", layer)
                                                        .put("resource", res));
                                    },
                                    ok -> a.reload());
                        });
    }

    private void locationFormDialog(
            JSONObject state, String resourceKey, String name, String hostId, String initialPath) {
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);
        JSONObject host = state.optJSONObject("host");
        form.addView(Ui.small(a, a.getString(R.string.setp_res_host_label)));
        EditText labelIn = Ui.input(a, a.getString(R.string.setp_res_host_label), InputType.TYPE_CLASS_TEXT);
        labelIn.setText(host == null ? "" : host.optString("label"));
        form.addView(labelIn);
        form.addView(Ui.small(a, a.getString(R.string.setp_res_path)));
        EditText pathIn = Ui.input(a, "/path/to/folder", InputType.TYPE_CLASS_TEXT);
        if (initialPath != null) pathIn.setText(initialPath);
        form.addView(pathIn);
        AlertDialog dialog =
                new ArkDialogs.Platform(a)
                        .setTitle(name)
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.prefs_save, null)
                        .create();
        dialog.show();
        dialog.getButton(AlertDialog.BUTTON_POSITIVE)
                .setOnClickListener(
                        v -> {
                            String p = pathIn.getText().toString().trim();
                            if (p.isEmpty()) {
                                pathIn.setError(a.getString(R.string.setp_res_path));
                                return;
                            }
                            dialog.dismiss();
                            a.call(
                                    () -> {
                                        JSONObject body =
                                                new JSONObject()
                                                        .put("resource", resourceKey)
                                                        .put("path_or_ref", p)
                                                        .put(
                                                                "host_label",
                                                                labelIn.getText().toString().trim());
                                        if (hostId != null && !hostId.isEmpty()) {
                                            body.put("host_id", hostId);
                                        }
                                        return a.api.post("/api/skills/setup/location", body);
                                    },
                                    ok -> a.reload());
                        });
    }

    private static JSONObject findResourceByKey(JSONObject state, String key) {
        for (String field : new String[] {"accessible", "known_but_inaccessible"}) {
            for (JSONObject item : SessionThread.objects(state.optJSONArray(field))) {
                if (key.equals(item.optString("key"))) return item;
            }
        }
        return null;
    }

    private static void putSafe(JSONObject obj, String k, Object v) {
        try {
            obj.put(k, v);
        } catch (JSONException ignored) {
        }
    }
}
