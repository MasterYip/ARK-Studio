/*
 * Copyright (c) 2026 Raymon Yip (MasterYip).
 * SPDX-License-Identifier: AGPL-3.0-only
 */

package com.masteryip.arkstudio;

import android.content.SharedPreferences;
import android.text.Editable;
import android.text.TextWatcher;
import android.widget.EditText;
import android.widget.LinearLayout;
import android.widget.ScrollView;
import android.widget.TextView;

import androidx.appcompat.app.AlertDialog;

import com.masteryip.arkstudio.api.ApiException;
import com.masteryip.arkstudio.api.ArkClient;
import com.masteryip.arkstudio.ui.ActionSheet;
import com.masteryip.arkstudio.ui.Async;
import com.masteryip.arkstudio.ui.Ui;
import com.masteryip.arkstudio.ui.Fmt;

import org.json.JSONArray;
import org.json.JSONException;
import org.json.JSONObject;

import java.util.ArrayList;
import java.util.Comparator;
import java.util.List;
import java.util.Locale;
import java.util.function.Consumer;

/** Account-scoped projects, ordered using the same personal state as the web picker. */
final class ProjectPicker {
    private final BaseActivity a;
    private final ArkClient client;
    private final Consumer<JSONObject> open;
    private final SharedPreferences local;
    private final List<JSONObject> rows = new ArrayList<>();
    private final List<String> pins = new ArrayList<>(), hidden = new ArrayList<>();
    private LinearLayout list;
    private AlertDialog dialog;
    private boolean canCreate, mine, revealHidden, revealArchived, profile, saving;
    private String filter = "";
    private boolean allProjectsSelected;
    private Runnable onSelectAllProjects;
    private int titleRes = R.string.shell_projects;
    private boolean alwaysInvokeOpen;
    private boolean compactFooter;

    ProjectPicker(BaseActivity activity, Consumer<JSONObject> open) {
        a = activity;
        client = a.api;
        this.open = open;
        local =
                a.getSharedPreferences(
                        "project-picker-"
                                + android.net.Uri.encode(
                                        a.session.serverUrl + "|" + a.session.user),
                        0);
    }

    /** Adds an "All projects" (所有工程) option at the top for full cross-project board & messages. */
    ProjectPicker withAllProjectsOption(boolean selected, Runnable onSelectAll) {
        this.allProjectsSelected = selected;
        this.onSelectAllProjects = onSelectAll;
        this.compactFooter = true;
        return this;
    }

    /** Configures a one-shot target project picker (e.g. for Map or Quick Create in All Projects scope). */
    ProjectPicker forTargetSelection(int customTitleRes) {
        this.titleRes = customTitleRes;
        this.alwaysInvokeOpen = true;
        this.compactFooter = true;
        return this;
    }

    void show(boolean management) {
        Async.run(
                a,
                () -> {
                    JSONObject projects = client.get("/api/projects");
                    try {
                        JSONObject me = client.get("/api/me").optJSONObject("profile");
                        if (me != null && !a.session.isReadOnly()) {
                            JSONObject prefs = me.optJSONObject("prefs");
                            projects.put(
                                    "picker_prefs",
                                    prefs == null || prefs.optJSONObject("projects") == null
                                            ? new JSONObject()
                                            : prefs.optJSONObject("projects"));
                        }
                    } catch (ApiException e) {
                        if (e.isSignedOut()) throw e;
                    }
                    return projects;
                },
                data -> {
                    if (client != a.api) return;
                    canCreate = data.optBoolean("can_create_project");
                    JSONArray array = data.optJSONArray("projects");
                    if (array != null)
                        for (int i = 0; i < array.length(); i++) {
                            JSONObject p = array.optJSONObject(i);
                            if (p != null && !p.optString("id").isEmpty()) rows.add(p);
                        }
                    JSONObject prefs = data.optJSONObject("picker_prefs");
                    profile = prefs != null;
                    if (!profile)
                        try {
                            prefs = new JSONObject(local.getString("prefs", "{}"));
                        } catch (JSONException e) {
                            prefs = new JSONObject();
                        }
                    readPrefs(prefs);
                    if (management) manage();
                    else build();
                },
                a::toastError);
    }

    private void readPrefs(JSONObject prefs) {
        readIds(prefs.optJSONArray("pinned"), pins);
        readIds(prefs.optJSONArray("hidden"), hidden);
        pins.removeAll(hidden);
        mine = prefs.optBoolean("only_mine");
    }

    private static void readIds(JSONArray source, List<String> dest) {
        dest.clear();
        if (source != null)
            for (int i = 0; i < source.length(); i++) {
                String id = source.optString(i);
                if (!id.isEmpty() && !dest.contains(id)) dest.add(id);
            }
    }

    private void build() {
        LinearLayout panel = Ui.column(a);
        int gap = Ui.dp(a, 16);
        panel.setPadding(gap, 0, gap, 0);
        EditText search =
                Ui.input(
                        a,
                        a.getString(R.string.picker_search),
                        android.text.InputType.TYPE_CLASS_TEXT);
        search.setSingleLine();
        panel.setFocusableInTouchMode(true);
        panel.addView(search);
        search.addTextChangedListener(
                new TextWatcher() {
                    public void beforeTextChanged(
                            CharSequence s, int start, int count, int after) {}

                    public void onTextChanged(CharSequence s, int start, int before, int count) {
                        filter = s.toString().trim().toLowerCase(Locale.ROOT);
                        render();
                    }

                    public void afterTextChanged(Editable e) {}
                });
        ScrollView scroll =
                new ScrollView(a) {
                    @Override
                    protected void onMeasure(int width, int height) {
                        android.graphics.Rect available = new android.graphics.Rect();
                        a.getWindow().getDecorView().getWindowVisibleDisplayFrame(available);
                        int limit =
                                Math.max(
                                        Ui.dp(a, 96),
                                        Math.min(
                                                Ui.dp(a, 470), available.height() - Ui.dp(a, 270)));
                        if (MeasureSpec.getMode(height) != MeasureSpec.UNSPECIFIED)
                            limit = Math.min(MeasureSpec.getSize(height), limit);
                        super.onMeasure(
                                width, MeasureSpec.makeMeasureSpec(limit, MeasureSpec.AT_MOST));
                    }
                };
        list = Ui.column(a);
        scroll.addView(list);
        panel.addView(scroll, Ui.lp(Ui.MATCH, Ui.WRAP));
        dialog = new ArkDialogs.Compat(a).setTitle(titleRes).setView(panel).create();
        LinearLayout actions = Ui.row(a);
        if (canCreate && !alwaysInvokeOpen) {
            android.widget.Button create =
                    Ui.button(a, a.getString(R.string.picker_create), true, false);
            create.setOnClickListener(
                    v -> {
                        dialog.dismiss();
                        createProject();
                    });
            actions.addView(create, Ui.lp(0, Ui.WRAP, 1));
        }
        if (!compactFooter) {
            android.widget.Button other = Ui.button(a, a.getString(R.string.picker_open), false, false);
            other.setOnClickListener(
                    v -> {
                        dialog.dismiss();
                        openOther();
                    });
            actions.addView(other, Ui.lp(0, Ui.WRAP, 1));
        }
        if (actions.getChildCount() > 0) {
            panel.addView(actions, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 6, 0, 4));
        }
        render();
        if (dialog.getWindow() != null) dialog.getWindow().setWindowAnimations(0);
        dialog.show();
    }

    private static String field(JSONObject row, String key) {
        return row.isNull(key) ? "" : row.optString(key);
    }

    private static String changed(JSONObject row) {
        for (String key : new String[] {"my_last_active_at", "updated", "created"}) {
            String value = field(row, key);
            if (!value.isEmpty()) return value;
        }
        return "";
    }

    static boolean recentActor(String at, String updated) {
        long last = Fmt.parseIso(at), project = Fmt.parseIso(updated);
        if (last == 0 || project == 0) return false;
        long delta = last - project;
        return delta >= -60000 && delta <= 5000;
    }

    private void render() {
        if (list == null) return;
        list.removeAllViews();
        if (onSelectAllProjects != null && filter.isEmpty()) {
            allProjectsCard();
        }
        rows.sort(
                Comparator.comparingInt(
                                (JSONObject p) -> {
                                    int i = pins.indexOf(p.optString("id"));
                                    return i < 0 ? Integer.MAX_VALUE : i;
                                })
                        .thenComparing(
                                Comparator.comparingDouble(
                                                (JSONObject p) -> p.optDouble("my_activity", 0))
                                        .reversed())
                        .thenComparing(ProjectPicker::changed, Comparator.reverseOrder())
                        .thenComparing(p -> p.optString("name"), String.CASE_INSENSITIVE_ORDER));
        List<JSONObject> concealed = new ArrayList<>(), archived = new ArrayList<>();
        int matches = 0;
        for (JSONObject p : rows) {
            String text =
                    p.optString("name") + " " + p.optString("id") + " " + field(p, "description");
            if (!text.toLowerCase(Locale.ROOT).contains(filter)) continue;
            matches++;
            if (p.optBoolean("archived")) archived.add(p);
            else if (hidden.contains(p.optString("id"))) concealed.add(p);
            else card(p);
        }
        if (matches == 0) list.addView(Ui.small(a, a.getString(R.string.picker_empty)));
        section(concealed, false);
        section(archived, true);
    }

    private void allProjectsCard() {
        LinearLayout card = Ui.card(a);
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 10), Ui.dp(a, 12), Ui.dp(a, 10));
        if (allProjectsSelected) {
            card.setBackground(Ui.rounded(Ui.accentSoft(a),
                    androidx.core.graphics.ColorUtils.blendARGB(Ui.border(a), Ui.accent(a), .45f), a, 10));
        }
        LinearLayout head = Ui.row(a);
        android.view.View dot = new android.view.View(a);
        dot.setBackground(Ui.rounded(Ui.primaryBtn(a), 0, a, 8));
        head.addView(dot, Ui.margins(a, Ui.dp(a, 7), Ui.dp(a, 7), 0, 0, 8, 0));

        TextView title = Ui.oneLine(Ui.label(a, a.getString(R.string.picker_all_projects), 14, Ui.text(a), true));
        head.addView(title, Ui.lp(0, Ui.WRAP, 1));

        if (allProjectsSelected) {
            head.addView(Ui.chip(a, a.getString(R.string.picker_current), Ui.accent(a), Ui.codeBg(a)));
        }
        com.masteryip.arkstudio.model.UnreadBadges.BoardBadge boardBadge = BadgeStore.get().board();
        int grandTotal = 0;
        for (com.masteryip.arkstudio.model.UnreadBadges.BoardBadge.ProjectCount pc : boardBadge.perProject.values()) {
            grandTotal += pc.total;
        }
        if (grandTotal <= 0) {
            for (JSONObject r : rows) grandTotal += r.optInt("review_total");
        }
        if (boardBadge.totalNew > 0) {
            head.addView(Ui.chip(a, a.getString(R.string.badge_new_n, boardBadge.totalNew),
                    android.graphics.Color.WHITE, Ui.unreadBadge(a)));
        } else if (grandTotal > 0) {
            head.addView(Ui.small(a, a.getString(R.string.picker_review_count, grandTotal)));
        }
        card.addView(head);
        card.addView(Ui.oneLine(Ui.small(a, a.getString(R.string.picker_all_projects_sub))),
                Ui.margins(a, Ui.MATCH, Ui.WRAP, 15, 3, 0, 0));
        Ui.clickable(card, v -> {
            dialog.dismiss();
            if (onSelectAllProjects != null) onSelectAllProjects.run();
        });
        list.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 6));
    }

    private void section(List<JSONObject> items, boolean archive) {
        if (items.isEmpty()) return;
        boolean expanded = archive ? revealArchived : revealHidden;
        TextView heading =
                Ui.heading(
                        a,
                        (expanded ? "▾  " : "▸  ")
                                + a.getString(
                                        archive ? R.string.picker_archived : R.string.picker_hidden)
                                + " ("
                                + items.size()
                                + ")");
        Ui.clickable(
                heading,
                v -> {
                    if (archive) revealArchived = !revealArchived;
                    else revealHidden = !revealHidden;
                    render();
                });
        list.addView(heading);
        if (expanded) for (JSONObject item : items) card(item);
    }

    private void card(JSONObject p) {
        String id = p.optString("id"), name = p.optString("name", id);
        LinearLayout card = Ui.card(a);
        LinearLayout head = Ui.row(a);
        boolean current = id.equals(a.session.projectId);
        boolean highlighted = current && !allProjectsSelected && !alwaysInvokeOpen;
        card.setPadding(Ui.dp(a, 12), Ui.dp(a, 5), Ui.dp(a, 6), Ui.dp(a, 5));
        if (highlighted) card.setBackground(Ui.rounded(Ui.accentSoft(a),
                androidx.core.graphics.ColorUtils.blendARGB(Ui.border(a), Ui.accent(a), .45f), a, 10));
        android.view.View dot = new android.view.View(a);
        dot.setBackground(Ui.rounded(p.optBoolean("demo") ? Ui.warn(a) : Ui.ok(a), 0, a, 8));
        head.addView(dot, Ui.margins(a, Ui.dp(a, 7), Ui.dp(a, 7), 0, 0, 8, 0));
        TextView title = Ui.oneLine(Ui.label(a, name, 14, Ui.text(a), true));
        head.addView(title, Ui.lp(0, Ui.WRAP, 1));
        if (highlighted) {
            head.addView(Ui.chip(a, a.getString(R.string.picker_current), Ui.accent(a), Ui.codeBg(a)));
        }
        if (p.optBoolean("demo")) {
            head.addView(Ui.chip(a, a.getString(R.string.picker_demo), Ui.warn(a), Ui.codeBg(a)));
        }
        if (p.optBoolean("archived")) {
            head.addView(Ui.chip(a, a.getString(R.string.picker_archived), Ui.muted(a), Ui.codeBg(a)));
        }
        int total = p.optInt("review_total"), fresh = p.optInt("review_new");
        if (fresh > 0) {
            head.addView(Ui.chip(a, a.getString(R.string.picker_fresh_count, fresh),
                    android.graphics.Color.WHITE, Ui.unreadBadge(a)));
        } else if (total > 0) {
            head.addView(Ui.small(a, a.getString(R.string.picker_review_count, total)));
        }
        if (pins.contains(id)) {
            head.addView(Ui.label(a, "★", 13, Ui.accent(a), true), Ui.margins(a, Ui.WRAP, Ui.WRAP, 4, 0, 0, 0));
        }
        TextView more = Ui.label(a, "⋮", 20, Ui.muted(a), true);
        more.setGravity(android.view.Gravity.CENTER);
        more.setContentDescription(a.getString(R.string.picker_options, name));
        Ui.clickable(more, v -> options(more, p));
        more.setEnabled(!saving);
        head.addView(more, Ui.lp(Ui.dp(a, 34), Ui.dp(a, 36)));
        card.addView(head);
        Ui.clickable(
                card,
                v -> {
                    dialog.dismiss();
                    if (alwaysInvokeOpen || !current || allProjectsSelected) open.accept(p);
                });
        ActionSheet.bindLongPress(card, () -> { if (!saving) options(more, p); });
        list.addView(card, Ui.margins(a, Ui.MATCH, Ui.WRAP, 0, 2, 0, 4));
    }

    private LinearLayout form() {
        LinearLayout form = Ui.column(a);
        int pad = Ui.dp(a, 14);
        form.setPadding(pad, pad, pad, pad);
        form.setFocusableInTouchMode(true);
        return form;
    }

    private EditText address(LinearLayout form) {
        form.addView(Ui.small(a, a.getString(R.string.picker_address)));
        EditText field =
                Ui.input(
                        a,
                        a.getString(R.string.picker_address),
                        android.text.InputType.TYPE_CLASS_TEXT);
        field.setSingleLine();
        form.addView(field);
        return field;
    }

    private void manage() {
        LinearLayout form = form();
        form.addView(Ui.heading(a, a.getString(R.string.picker_recent)));
        list = Ui.column(a);
        form.addView(list);
        CreateFields creation = null;
        if (canCreate) {
            form.addView(Ui.heading(a, a.getString(R.string.picker_create)));
            creation = new CreateFields(form);
        }
        form.addView(Ui.heading(a, a.getString(R.string.picker_open)));
        EditText field = address(form);
        android.widget.Button openAddress =
                Ui.button(a, a.getString(R.string.picker_open), false, false);
        form.addView(openAddress);
        ArkDialogs.Compat builder = new ArkDialogs.Compat(a);
        builder.setTitle(R.string.picker_projects)
                .setView(form)
                .setNegativeButton(R.string.cancel, null);
        if (canCreate) builder.setPositiveButton(R.string.picker_submit, null);
        dialog = builder.create();
        render();
        if (dialog.getWindow() != null) dialog.getWindow().setWindowAnimations(0);
        dialog.show();
        openAddress.setOnClickListener(v -> openAddress(field, dialog));
        if (creation != null) creation.bind(dialog);
    }

    private void openOther() {
        LinearLayout form = form();
        EditText field = address(form);
        AlertDialog choose =
                new ArkDialogs.Compat(a)
                        .setTitle(R.string.picker_open)
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.picker_open, null)
                        .show();
        choose.getButton(-1).setOnClickListener(v -> openAddress(field, choose));
    }

    private void openAddress(EditText field, AlertDialog choose) {
        String value = field.getText().toString().trim();
        if (value.startsWith("https://") || value.startsWith("http://")) {
            android.net.Uri uri = android.net.Uri.parse(value);
            if (com.masteryip.arkstudio.data.LinkPolicy.decide(value, true, a.session.serverUrl)
                    != com.masteryip.arkstudio.data.LinkPolicy.Action.STAY) {
                field.setError(a.getString(R.string.picker_address));
                return;
            }
            if (uri.getEncodedFragment() != null && uri.getEncodedFragment().startsWith("/join/")) {
                choose.dismiss();
                WorkspaceMenu.follow(a, "#" + uri.getEncodedFragment());
                return;
            }
            value = uri.getQueryParameter("project");
            if (value == null) value = "";
        }
        for (JSONObject project : rows) {
            if (value.equals(project.optString("id"))
                    || value.equalsIgnoreCase(project.optString("name"))) {
                choose.dismiss();
                open.accept(project);
                return;
            }
        }
        field.setError(a.getString(R.string.picker_empty));
    }

    private final class CreateFields {
        final EditText name, description;
        final android.widget.Spinner templates;

        CreateFields(LinearLayout form) {
            name =
                    Ui.input(
                            a,
                            a.getString(R.string.field_title),
                            android.text.InputType.TYPE_CLASS_TEXT);
            name.setSingleLine();
            description = Ui.multiline(a, a.getString(R.string.picker_description));
            description.setMinLines(1);
            description.setMaxLines(3);
            form.addView(name);
            form.addView(description);
            templates = new android.widget.Spinner(a);
            templates.setContentDescription(a.getString(R.string.picker_template));
            templates.setMinimumHeight(Ui.dp(a, 44));
            templates.setAdapter(
                    new android.widget.ArrayAdapter<>(
                            a,
                            android.R.layout.simple_spinner_dropdown_item,
                            a.getResources().getStringArray(R.array.project_templates)));
            form.addView(templates);
        }

        void bind(AlertDialog create) {
            create.getButton(-1)
                    .setOnClickListener(
                            v -> {
                                String title = name.getText().toString().trim(),
                                        text = description.getText().toString().trim();
                                if (title.isEmpty()) {
                                    name.setError(a.getString(R.string.field_title));
                                    return;
                                }
                                create.getButton(-1).setEnabled(false);
                                String template =
                                        new String[] {"blank", "paper", "demo"}
                                                [templates.getSelectedItemPosition()];
                                Async.run(
                                        a,
                                        () ->
                                                client.post(
                                                        "/api/mobile/session/projects",
                                                        new JSONObject()
                                                                .put("name", title)
                                                                .put("description", text)
                                                                .put("template", template)),
                                        result -> {
                                            create.dismiss();
                                            if (result.optJSONObject("project") != null)
                                                open.accept(result.optJSONObject("project"));
                                        },
                                        error -> {
                                            create.getButton(-1).setEnabled(true);
                                            a.toastError(error);
                                        });
                            });
        }
    }

    private void createProject() {
        LinearLayout form = form();
        CreateFields fields = new CreateFields(form);
        AlertDialog create =
                new ArkDialogs.Compat(a)
                        .setTitle(R.string.picker_create)
                        .setView(form)
                        .setNegativeButton(R.string.cancel, null)
                        .setPositiveButton(R.string.picker_submit, null)
                        .show();
        fields.bind(create);
    }

    private void options(android.view.View anchor, JSONObject p) {
        String id = p.optString("id");
        String name = p.optString("name", id);
        boolean isPinned = pins.contains(id);
        boolean isHidden = hidden.contains(id);
        ActionSheet.Builder sheet =
                ActionSheet.with(a)
                        .pill(id, Ui.muted(a), Ui.codeBg(a), true)
                        .title(name.equals(id) ? "" : name);
        if (p.optBoolean("demo")) {
            sheet.pill(a.getString(R.string.picker_demo), Ui.warn(a), Ui.warnSoft(a), false);
        }
        if (id.equals(a.session.projectId)) {
            sheet.pill(a.getString(R.string.picker_current), Ui.accent(a), Ui.accentSoft(a), false);
        }
        sheet.add(
                        ActionSheet.Item.of(
                                "open",
                                a.getString(R.string.open),
                                R.drawable.ic_web_external,
                                1,
                                () -> {
                                    dialog.dismiss();
                                    if (!id.equals(a.session.projectId)) open.accept(p);
                                }))
                .add(
                        ActionSheet.Item.of(
                                "pin",
                                a.getString(isPinned ? R.string.picker_unpin : R.string.picker_pin),
                                R.drawable.ic_web_tag,
                                2,
                                () ->
                                        change(
                                                () -> {
                                                    if (!pins.remove(id)) {
                                                        hidden.remove(id);
                                                        pins.add(id);
                                                    }
                                                })))
                .add(
                        ActionSheet.Item.of(
                                "hide",
                                a.getString(isHidden ? R.string.picker_reveal : R.string.picker_hide),
                                isHidden ? R.drawable.ic_web_unfold : R.drawable.ic_web_fold,
                                2,
                                () ->
                                        change(
                                                () -> {
                                                    if (!hidden.remove(id)) {
                                                        pins.remove(id);
                                                        hidden.add(id);
                                                    }
                                                })))
                .add(
                        ActionSheet.Item.of(
                                "copy_id",
                                a.getString(R.string.cm_copy_project_id),
                                R.drawable.ic_web_copy,
                                3,
                                () -> {
                                    ActionSheet.copyToClipboard(a, "Project ID", id);
                                    a.toast(a.getString(R.string.cm_copied, id));
                                }))
                .show();
    }

    private JSONObject prefs() throws JSONException {
        return new JSONObject()
                .put("pinned", new JSONArray(pins))
                .put("hidden", new JSONArray(hidden))
                .put("only_mine", mine);
    }

    private void change(Runnable update) {
        if (saving) return;
        try {
            JSONObject before = prefs();
            update.run();
            JSONObject value = prefs();
            if (!profile) {
                local.edit().putString("prefs", value.toString()).apply();
                render();
                return;
            }
            saving = true;
            render();
            Async.run(
                    a,
                    () ->
                            client.patch(
                                    "/api/me",
                                    new JSONObject()
                                            .put("prefs", new JSONObject().put("projects", value))),
                    result -> {
                        saving = false;
                        local.edit().putString("prefs", value.toString()).apply();
                        render();
                    },
                    error -> {
                        saving = false;
                        readPrefs(before);
                        render();
                        a.toastError(error);
                    });
        } catch (JSONException impossible) {
            throw new IllegalStateException(impossible);
        }
    }
}
